package compile

// The exclusion tests (US3b; US_overview P7, P12): a run step's scenario
// set crossed with an assumption set (assumption_cells:), one solve per
// cell, block and scenario; the stochastic exclusion ratio test
// (exclusion_ratio: VM-20 6.A.2, VM-22 7.C); the deterministic exclusion
// test's net premium test (det_net_premium_test: VM-20 6.B); the exclusion
// test groups as units (exclusion_groups: US2b §4, blank each category
// within each block), each group with its own gate. These calculations
// have not been vetted. Do not rely on them for valuation reporting.
// Simplifications: stochastic certification is an election. The engine
// does not check which route under VM-20 6.A.1.a.iii the election uses.

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// ScenarioReserve is one solve of an exclusion test's run (US3b): the
// assumption cell, block and scenario it solved, the scenario's published
// number (App1.F's for a GOES exclusion set; the set's own number else),
// the solve's value (a collar's reserve R: VM-20 6.A.2.b.i's adjusted DR,
// VM-22 7.C.2.a's adjusted scenario reserve) and the present value of the
// block's benefits net of ceded benefits on the solve's discount path
// (HasPV when the solve gives one: a collar), and of its benefits before
// what is ceded (PVGrossBenefits).
type ScenarioReserve struct {
	Cell       string
	Block      string
	Scenario   int
	Published  int
	Reserve    float64
	PVBenefits float64
	HasPV      bool

	PVGrossBenefits float64
}

// cellNodes builds a run step with assumption cells (plan.RunStep.
// AssumptionCells): the stress fan-out's members (each cell but base the
// plan's stress of that name, its sensitivity file on the liability
// overlay path, LineRun.Sensitivity; base the step's own assumptions),
// inside the step's member m (none, a block or a unit), each cell's nodes
// as the step's own (runNodes with fstep.cell set: its LCF nodes shared by
// key, so a line a cell does not change is the base cell's node; with a
// solve, one solve per block and scenario). The member's node collects the
// cells' solves (Result.ScenarioReserves) and scalars; a step reads one
// cell's lines as <step>.<cell> (cellPart). A declared stress reads its
// shock at the member (a unit's: its entity's).
func (c *compiler) cellNodes(fs *fstep, m string, u *unitCtx, emit emitter) (string, error) {
	id := nodeID(fs, m)
	var ids []string
	shockMember := m
	if u != nil {
		shockMember = c.unitEntityMember(u)
	}
	for _, cell := range fs.s.Run.AssumptionCells {
		local := *fs
		local.cell = cell
		local.shockMember = shockMember
		if why := c.cellWhy(fs, cell); why != "" {
			cid := nodeID(&local, m)
			if u == nil {
				c.req.Inputs = append(c.req.Inputs, MissingInput{Basis: fs.b.name, What: why + " (" + fs.id + ")", Kind: "stress", Ref: cell, Member: m, Nodes: []string{cid}})
			}
			eid, err := emit(missingNode(cid, why))
			if err != nil {
				return "", err
			}
			ids = append(ids, eid)
			continue
		}
		cid, err := c.runNodes(&local, m, u, emit)
		if err != nil {
			return "", err
		}
		ids = append(ids, cid)
	}
	return emit(rungraph.Node{ID: id, Deps: ids, Keep: keepForRequirements, Run: func(_ context.Context, in rungraph.Inputs) (rungraph.Output, error) {
		return collectReserves(in, ids), nil
	}})
}

// unitEntityMember is entity=<name> of the unit's lines' entity, "" when
// they are in none or in several.
func (c *compiler) unitEntityMember(u *unitCtx) string {
	st := c.model.Structure()
	if st == nil {
		return ""
	}
	entity := ""
	for line := range u.set {
		b := st.BlockOf(line)
		if b == nil || entity != "" && b.Entity != entity {
			return ""
		}
		entity = b.Entity
	}
	if entity == "" {
		return ""
	}
	return "entity=" + entity
}

// cellPart reports whether t is a run step with assumption cells and part
// one of its cells: a read <step>.<cell> is that cell's node in the member
// (its lines, or its solves).
func cellPart(t *fstep, part string) bool {
	return t != nil && t.s.Run != nil && part != "" && slices.Contains(t.s.Run.AssumptionCells, part)
}

// cellWhy is why an assumption cell cannot be projected, "" when it can:
// a cell other than base names a stress of the plan (a file in its
// stresses/ folder, or a stress declared by its change); its stress and the
// step's own overlay would be two sensitivity files on one projection.
func (c *compiler) cellWhy(fs *fstep, cell string) string {
	if cell == plan.CellBase {
		return ""
	}
	if stressChange(fs, cell) == nil && c.stressFiles(fs)[cell] == "" {
		return fmt.Sprintf("the assumption cell %s is not a stress of %s (stresses/%s.yaml, or a stress declared by its change)", cell, fs.p.Regime, cell)
	}
	base := *fs
	if c.sensitivityOf(&base, "") != "" {
		return fmt.Sprintf("the assumption cell %s and the step's own overlay are two sensitivity files on one projection: give the cell's stress over the overlay (extends: the overlay)", cell)
	}
	return ""
}

// onScenario are a block's runs of scenario sc (and those of a line that
// reads no scenario, scenario 0): its LCF nodes and runs other than the
// coupled lines', every run and their keys.
func onScenario(sc int, bIDs []string, bRuns, bAll []lcfRun) (ids []string, runs, all []lcfRun, keys []string) {
	for i, lr := range bRuns {
		if lr.r.Scenario == 0 || lr.r.Scenario == sc {
			ids, runs = append(ids, bIDs[i]), append(runs, lr)
		}
	}
	for _, lr := range bAll {
		if lr.r.Scenario == 0 || lr.r.Scenario == sc {
			all, keys = append(all, lr), append(keys, string(lr.key))
		}
	}
	return ids, runs, all, keys
}

// cellReserve marks a cell's per-scenario solve's scalar with its scenario
// and cell (the scalar's name <step>.<cell>) and records the solve
// (Result.ScenarioReserves).
func cellReserve(res *Result, fs *fstep, block string, out runner.SolveOutcome) {
	sc := fs.scenario
	pub := sc
	if fs.set != nil && sc >= 1 && sc <= len(fs.set.published) {
		pub = fs.set.published[sc-1]
	}
	s := &res.Scalars[0]
	s.Name, s.Scenario = fs.id+"."+fs.cell, sc
	// Its kept scenario values (keep: scenarios, US3a) carry the cell too:
	// <step>.<cell>.scenario_reserve, and so on.
	for i := range res.ScenarioScalars {
		k := &res.ScenarioScalars[i]
		if rest, ok := strings.CutPrefix(k.Name, fs.id+"."); ok {
			k.Name = fs.id + "." + fs.cell + "." + rest
		}
	}
	r := ScenarioReserve{Cell: fs.cell, Block: block, Scenario: sc, Published: pub, Reserve: s.Value}
	if len(out.PVBenefits) == 1 {
		r.PVBenefits, r.HasPV = out.PVBenefits[0], true
	}
	if len(out.PVGrossBenefits) == 1 {
		r.PVGrossBenefits = out.PVGrossBenefits[0]
	}
	res.ScenarioReserves = []ScenarioReserve{r}
}

// collectReserves is collect with the inputs' exclusion test solves.
func collectReserves(in rungraph.Inputs, ids []string) *Result {
	out := collect(in, ids)
	if out.NotComputed != "" {
		return out
	}
	for _, d := range resolveIDs(in, ids) {
		if r, _ := result(in[d]); r != nil {
			out.ScenarioReserves = append(out.ScenarioReserves, r.ScenarioReserves...)
		}
	}
	return out
}

// groupingFn reports whether a derived function gives units a step may be
// per (per: unit:<name>): a rule set's (group) or the exclusion test
// groups' (exclusion_groups, US3b).
func groupingFn(fn string) bool { return fn == "group" || fn == "exclusion_groups" }

// unitsName is the name a step per a grouping step's units gives
// (per: unit:<name>): a rule set's file stem, the exclusion test groups'
// step id.
func unitsName(fs *fstep) string {
	if fs.s.Derived.Fn == "exclusion_groups" {
		return fs.s.ID
	}
	return rulesName(fs)
}

// unitGate reports whether fs is a step per unit whose dynamic when reads
// steps per the same units only: its gate is one per unit, built in each
// unit's expansion (unitGated), so each exclusion test group has its own
// gate value (US3b §5).
func (c *compiler) unitGate(fs *fstep) bool {
	if fs.s.WhenExpr == nil || !strings.HasPrefix(fs.s.Per, "unit:") {
		return false
	}
	_, steps := fs.s.WhenExpr.Refs()
	if len(steps) == 0 {
		return false
	}
	for _, ref := range steps {
		t, part := c.refStep(fs, ref)
		if t == nil || part != "" || t.s.Per != fs.s.Per || t.ns != fs.ns || t == fs {
			return false
		}
	}
	return true
}

// unitGated is fs in unit u's expansion: fs itself, or for a step whose
// gate is one per unit (unitGate) a copy gated by its unit's own gate
// node, emitted here over the unit's nodes of the steps its when reads.
func (c *compiler) unitGated(fs *fstep, u string, emit emitter) (*fstep, error) {
	if !c.unitGate(fs) {
		return fs, nil
	}
	e := fs.s.WhenExpr
	_, steps := e.Refs()
	refs := map[string][]string{}
	var deps []string
	for _, ref := range steps {
		t, _ := c.refStep(fs, ref)
		if t.dropped {
			continue // undecided: whenGate reads no value for it
		}
		refs[ref] = []string{nodeID(t, "unit="+u)}
		deps = append(deps, refs[ref]...)
	}
	unresolved := map[string]bool{}
	for _, ref := range steps {
		if _, ok := refs[ref]; !ok {
			unresolved[ref] = true
		}
	}
	gid, err := emit(rungraph.Node{ID: nodeID(fs, "unit="+u+"/gate"), Deps: append(deps, fs.gates...), Run: whenGate(e, fs.settings, fs.s.When, refs, unresolved)})
	if err != nil {
		return nil, err
	}
	local := *fs
	local.gates = append(slices.Clone(fs.gates), gid)
	return &local, nil
}

// unitGroupOf is, for a collar step per an exclusion_groups step's units,
// its unit's blocks when they are two or more (an elected exclusion test
// group over several blocks): each block's subgroup, the unit, so the
// group is solved as one, the collar on the total (US3a's solve across
// blocks; US3b). Nil otherwise: each block is solved on its own.
func (c *compiler) unitGroupOf(fs *fstep, u *unitCtx, runs []lcfRun) map[string]reporting.BlockGroup {
	if u == nil || fs.s.Run.Solve == nil || fs.s.Run.Solve.Target != "collar" {
		return nil
	}
	e := c.expanders[expanderKey(fs)]
	if e == nil || e.groupStep == nil || e.groupStep.s.Derived.Fn != "exclusion_groups" {
		return nil
	}
	st := c.model.Structure()
	if st == nil {
		return nil
	}
	g := reporting.BlockGroup{Name: u.name}
	for _, b := range st.Blocks {
		if slices.ContainsFunc(runs, func(lr lcfRun) bool { return slices.Contains(b.Lines, lr.r.Line) }) {
			g.Blocks = append(g.Blocks, b.Name)
		}
	}
	if len(g.Blocks) < 2 {
		return nil
	}
	out := map[string]reporting.BlockGroup{}
	for _, b := range g.Blocks {
		out[b] = g
	}
	return out
}

// groupLines are the lines of block b a solve of an exclusion test group
// is over (US3b): for a step per an exclusion_groups step's units, the
// block's lines its unit holds records of, when every line it leaves out
// is one the step's scope keeps, holds none of the group's records and
// reads no asset pool, and no line read is a filtered coupled line; nil
// otherwise (the block is solved whole, partialBlock).
func (c *compiler) groupLines(fs *fstep, b projection.Block, all []lcfRun, u *unitCtx) []string {
	if u == nil {
		return nil
	}
	e := c.expanders[expanderKey(fs)]
	if e == nil || e.groupStep == nil || e.groupStep.s.Derived.Fn != "exclusion_groups" {
		return nil
	}
	kept := map[string]bool{}
	for _, lr := range all {
		if lr.coupled && lr.r.Filter != nil {
			return nil
		}
		kept[lr.r.Line] = true
	}
	var lines []string
	for _, l := range c.model.Lines() {
		if !slices.Contains(b.Lines, l.Name) {
			continue
		}
		if kept[l.Name] {
			lines = append(lines, l.Name)
			continue
		}
		if c.leftOutOf(fs, l.Name) {
			continue // left out of the chapter (UC1a): as if not in the block
		}
		if !fs.scope.keepsLine(l) || len(u.set[l.Name]) > 0 {
			return nil
		}
		if pool, err := c.model.ReadsPool(runner.LineRun{Line: l.Name}); err != nil || pool {
			return nil
		}
	}
	if len(lines) == 0 || len(lines) == len(b.Lines) {
		return nil
	}
	return lines
}

// testChoices are the chapter's exclusion test elections a test step reads
// (the valuation file's us_stat: <chapter>: key, US2b §4): the step's
// chapter: argument, else the chapter its scope keeps; none outside a
// chapter (every test runs, nothing certified).
func (c *compiler) testChoices(fs *fstep) reporting.ChapterChoices {
	ch, _ := fs.s.Derived.Args["chapter"].(string)
	if ch == "" {
		ch = fs.scope.chapter
	}
	return c.setup.USStat.Chapters[ch]
}

// exclusionSkippedNode is exclusion_skipped (US4), per exclusion test
// group, args {test: set | det}: true when the group's test result is the
// valuation's election, not a calculation (certified, set_certified or
// det_certified; or the test elected not to run, run_set or run_det: off),
// so the test's own runs are not needed (a gate: when: "not <step>"); the
// test step itself still says the election (exclusion_ratio,
// det_net_premium_test).
func (c *compiler) exclusionSkippedNode(fs *fstep, m string, u *unitCtx, id string, deps []string, emit emitter) (string, error) {
	test, _ := fs.s.Derived.Args["test"].(string)
	if test != "set" && test != "det" && test != "both" {
		if u == nil {
			c.requireInput(fs, "exclusion_skipped's test is set, det or both")
		}
		return emit(missingNode(id, "exclusion_skipped's test is set, det or both"))
	}
	choices, group := c.testChoices(fs), memberGroup(m, u)
	grouping, category := "", ""
	if e := c.expanders[expanderKey(fs)]; e != nil && e.groupStep != nil && e.groupStep.s.Derived.Args["split"] == SplitByCategory {
		// A unit of a group's category (split: category) is its group's.
		if i := strings.LastIndex(group, "/"); i > 0 {
			group, category, grouping = group[:i], group[i+1:], e.group
		}
	}
	set := choices.Certified("set_certified", group)
	det := choices.Certified("det_certified", group)
	nonMaterial := choices.Certified("non_material_sg", group)
	var restrictions map[string]detCertificationRestriction
	if det && (test == "det" || test == "both" && set) {
		restrictions = c.detCertificationRestrictions(nonMaterial)
		if grouping != "" && !slices.Contains(deps, grouping) {
			deps = append(slices.Clone(deps), grouping)
		}
	}
	return emit(rungraph.Node{ID: id, Deps: deps, Run: func(_ context.Context, in rungraph.Inputs) (rungraph.Output, error) {
		detAccepted := det
		if restrictions != nil {
			barred := func(line string) bool {
				restriction := restrictions[line]
				return restriction != detCertificationAllowed && (grouping == "" || restriction != detCertificationTerm)
			}
			if grouping != "" {
				// Every category uses the eligibility of its whole group,
				// including when the barred business is in another category.
				if r, _ := result(in[grouping]); r != nil {
					for unit, lines := range r.Units {
						i := strings.LastIndex(unit, "/")
						if i >= 0 && unit[:i] == group && slices.ContainsFunc(slices.Collect(maps.Keys(lines)), barred) {
							detAccepted = false
							break
						}
					}
				}
			} else if u != nil {
				detAccepted = !slices.ContainsFunc(slices.Collect(maps.Keys(u.set)), barred)
			}
		}
		var skipped bool
		switch test {
		case "both":
			// Category reserves are skipped only when both tests pass by election.
			// Preserve the existing refusal for the term category.
			skipped = set && detAccepted && category != "term"
		case "set":
			skipped = set || grouping == "" && !choices.Runs("run_set")
		case "det":
			skipped = detAccepted || grouping == "" && !choices.Runs("run_det")
		}
		return &Result{Bool: &skipped}, nil
	}})
}

// capital is s with its first letter upper case.
func capital(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// GroupWords is an exclusion test group (or a group's category, split:
// category) in plain labels, for any chapter: a group the valuation names
// by its name ("group g_ub"), a blank one by its block and category
// ("block ub, All Other"), each category by its chapter's labels (cats,
// the categories rule set's labels:; CategoryWords) or, unknown, its value
// with spaces. elected are the valuation's group names (nil for none: a
// "<x>/<category>" is then read as block x).
func GroupWords(g string, elected []string, cats map[string]string) string {
	word := func(c string) string {
		if w, ok := cats[c]; ok {
			return w
		}
		return strings.ReplaceAll(c, "_", " ")
	}
	if slices.Contains(elected, g) || !strings.Contains(g, "/") {
		return "group " + g
	}
	i := strings.LastIndex(g, "/")
	head, cat := g[:i], word(g[i+1:])
	switch {
	case slices.Contains(elected, head):
		return "group " + head + ", " + cat
	case strings.Contains(head, "/"):
		j := strings.LastIndex(head, "/") // a blank group's category: block, its category, this one
		return "block " + head[:j] + ", " + word(head[j+1:]) + ", " + cat
	}
	return "block " + head + ", " + cat
}

// CategoryWords are the reserving categories of plans' chapters in words:
// each grouping step's rule set's labels (fn: group, its rules: file), the
// plans' nested plans' included.
func CategoryWords(plans ...*plan.Plan) map[string]string {
	out := map[string]string{}
	var walk func(p *plan.Plan)
	walk = func(p *plan.Plan) {
		if p == nil {
			return
		}
		for i := range p.Steps {
			s := &p.Steps[i]
			if s.Derived != nil && s.Derived.Fn == "group" {
				if _, path := rulesFile(&fstep{s: s, p: p}); path != "" {
					if u, err := projection.LoadUnitRules(path); err == nil {
						for k, v := range u.Labels() {
							if _, ok := out[k]; !ok {
								out[k] = v
							}
						}
					}
				}
			}
			if s.Nested != nil {
				walk(s.Nested.Loaded)
			}
		}
	}
	for _, p := range plans {
		walk(p)
	}
	return out
}

// groupWords is GroupWords over the valuation's exclusion test groups of
// fs's chapter and its plan's categories.
func (c *compiler) groupWords(fs *fstep) func(string) string {
	var elected []string
	for _, g := range c.setup.USStat.Chapters[fs.scope.chapter].ExclusionGroups {
		elected = append(elected, g.Name)
	}
	cats := CategoryWords(fs.p)
	return func(g string) string { return GroupWords(g, elected, cats) }
}

// categoryWords is fs's chapter's category labels (CategoryWords).
func (c *compiler) categoryWords(fs *fstep) func(string) string {
	cats := CategoryWords(fs.p)
	return func(cat string) string {
		if w, ok := cats[cat]; ok {
			return w
		}
		return strings.ReplaceAll(cat, "_", " ")
	}
}

// memberGroup is the exclusion test group a member values: its unit (an
// exclusion_groups unit is a group), else its block, else "".
func memberGroup(m string, u *unitCtx) string {
	if u != nil {
		return u.name
	}
	if b, ok := strings.CutPrefix(m, "block="); ok {
		return b
	}
	return ""
}

// exclusionThreshold is exclusion_ratio's threshold: a number, a setting
// (setting.<name>), or {min: [..]} the least of numbers and settings
// (VM-22 7.C.1: the lesser of 6% and the materiality trigger); why is the
// reason it is not one.
func (c *compiler) exclusionThreshold(fs *fstep, v any) (float64, string) {
	if mm, ok := v.(map[string]any); ok {
		list, _ := mm["min"].([]any)
		if len(mm) != 1 || len(list) == 0 {
			return 0, "exclusion_ratio: threshold is a number, a setting or {min: [numbers or settings]}"
		}
		lo := math.Inf(1)
		for _, x := range list {
			f, why := c.thresholdPart(fs, x)
			if why != "" {
				return 0, why
			}
			lo = math.Min(lo, f)
		}
		return lo, ""
	}
	return c.thresholdPart(fs, v)
}

// thresholdPart is one number of a threshold: a number, or a setting's
// value (setting.<name>); why when it is not one.
func (c *compiler) thresholdPart(fs *fstep, v any) (float64, string) {
	f, ok := c.number(fs, v)
	if ok {
		return f, ""
	}
	if s, _ := v.(string); strings.HasPrefix(s, "setting.") {
		name := strings.TrimPrefix(s, "setting.")
		if _, set := fs.settings[name]; !set {
			return 0, fmt.Sprintf("setting %s of %s is not set: the stochastic exclusion ratio's threshold reads it", name, fs.p.Regime)
		}
	}
	return 0, fmt.Sprintf("exclusion_ratio: threshold %v is not a number", v)
}

// DefaultThreshold is exclusion_ratio's threshold left blank: VM-20
// 6.A.2.a's 6%.
const DefaultThreshold = 0.06

// DefaultBaseline is exclusion_ratio's baseline scenario left blank: the
// published number of VM-20 App1.F's baseline economic scenario, 9.
const DefaultBaseline = 9

// ExclusionZeroBenefits is the share of the present value of benefits
// before reinsurance at or below which the exclusion ratio's c, the same
// after reinsurance, is zero: what is left is the rounding of a block
// ceded in full, whose size and sign turn on how the treaties split it.
// Sums over a projection's months leave about 1e-16 to 1e-13 of the gross
// amount; a share really retained, even one part in a million, is far
// above 1e-9.
const ExclusionZeroBenefits = 1e-9

// noRatio is the stochastic exclusion ratio test of the group who (in
// words) not computed for want of a denominator: why the whole cause, short
// its clause in the line of the steps waiting for the test.
func noRatio(who, why, short string) *Result {
	return &Result{NotComputed: "not computed: " + why + ", so its stochastic exclusion ratio test cannot be computed",
		Awaited: "the stochastic exclusion test of " + who + ", " + short}
}

// exclusionRatioNode is the stochastic exclusion ratio test (VM-20 6.A.2;
// VM-22 7.C) of its member's group over the run step of: reads (assumption
// cells and a solve): a = the baseline scenario's (args baseline, the
// published number; blank 9) solve in the base cell; b = the largest solve
// of every other scenario and cell (VM-20's 15, VM-22's 47); c = the
// baseline's PV of benefits net of ceded benefits on a's discount path
// (benefits: pv_benefits, the one there is; blank the same). The ratio
// (b − a)/c passes below threshold (blank 6%, VM-20 6.A.2.a). With c zero
// (ExclusionZeroBenefits: a group ceded in full) or negative the ratio
// says nothing, and the test is not computed, never a pass. A group over
// several blocks is one solve (unitGroupOf). Its boolean is the gate's value: true
// when the test passes or the group is certified (elections.set_certified,
// 6.A.1.a.iii), false when it fails or the election says not to run it
// (run_set: false). Its scalars, for the PBR report and the pages: the
// ratio (the step's name), and <step>.a, .b, .c, .threshold, .pass (1 or
// 0), .b_scenario (b's published number) and .b_cell (b's cell's position
// in assumption_cells, from 1); b's scenario and cell in its notes.
func (c *compiler) exclusionRatioNode(fs *fstep, m string, u *unitCtx, id string, groups [][]string, deps []string, emit emitter) (string, error) {
	de := fs.s.Derived
	fail := func(why string) (string, error) {
		if u == nil {
			c.requireInput(fs, why)
		}
		return emit(missingNode(id, why))
	}
	var t *fstep
	if len(fs.s.Of) == 1 {
		t, _ = c.refStep(fs, fs.s.Of[0])
	}
	if t == nil || t.s.Run == nil || len(t.s.Run.AssumptionCells) == 0 || t.s.Run.Solve == nil {
		return fail("exclusion_ratio reads one run step with assumption_cells: and a solve: (of: [step])")
	}
	cells := t.s.Run.AssumptionCells
	if !slices.Contains(cells, plan.CellBase) {
		return fail(fmt.Sprintf("exclusion_ratio: the run %s has no base cell (assumption_cells: [base, ...]), whose baseline scenario is a", t.id))
	}
	baseline := DefaultBaseline
	if raw, given := de.Args["baseline"]; given {
		f, ok := c.number(fs, raw)
		if !ok || f != math.Trunc(f) || f < 1 {
			return fail(fmt.Sprintf("exclusion_ratio: baseline %v is not a scenario number", raw))
		}
		baseline = int(f)
	}
	threshold := DefaultThreshold
	if raw, given := de.Args["threshold"]; given {
		var why string
		if threshold, why = c.exclusionThreshold(fs, raw); why != "" {
			return fail(why)
		}
	}
	if b, _ := de.Args["benefits"].(string); b != "" && b != "pv_benefits" {
		return fail(fmt.Sprintf("exclusion_ratio: benefits %s: the run gives pv_benefits (the PV of benefits on the solve's discount)", b))
	}
	choices, group := c.testChoices(fs), memberGroup(m, u)
	runs, certified := choices.Runs("run_set"), choices.Certified("set_certified", group)
	words := c.groupWords(fs)
	name := fs.id
	level, owner := MemberOwner(m)
	var of []string
	for _, g := range groups {
		of = append(of, g...)
	}
	return emit(rungraph.Node{ID: id, Deps: deps, Run: func(_ context.Context, in rungraph.Inputs) (rungraph.Output, error) {
		pass := false
		switch {
		case certified:
			pass = true
			return &Result{Bool: &pass, Exclusion: ExclusionCertified, Notes: []string{fmt.Sprintf("%s: certified as passing the stochastic exclusion test (VM-20 6.A.1.a.iii); not tested", capital(words(group)))}}, nil
		case !runs:
			return &Result{Bool: &pass, Exclusion: ExclusionNotRun, Notes: []string{"The valuation elects not to run the stochastic exclusion test (Run the stochastic exclusion test: off): the stochastic reserve is calculated."}}, nil
		}
		r := collectReserves(in, of)
		if vm20IndexOmission(r.NotComputed) {
			// An unavailable exclusion test cannot exempt this group
			// from its deterministic and stochastic reserves.
			return &Result{Bool: &pass, Notes: []string{r.NotComputed}}, nil
		}
		if r.NotComputed != "" {
			return r, nil
		}
		type key struct {
			cell string
			pub  int
		}
		sum, pv, gross, hasPV := map[key]float64{}, map[key]float64{}, map[key]float64{}, map[key]bool{}
		for _, s := range r.ScenarioReserves {
			k := key{s.Cell, s.Published}
			sum[k] += s.Reserve
			pv[k] += s.PVBenefits
			gross[k] += s.PVGrossBenefits
			if _, seen := hasPV[k]; !seen {
				hasPV[k] = true
			}
			hasPV[k] = hasPV[k] && s.HasPV
		}
		ak := key{plan.CellBase, baseline}
		a, ok := sum[ak]
		if !ok {
			return &Result{NotComputed: fmt.Sprintf("not computed: the baseline scenario %d is not in the run's scenario set", baseline)}, nil
		}
		if !hasPV[ak] {
			return &Result{NotComputed: "not computed: the run's solve gives no present value of benefits on its discount (a collar does)"}, nil
		}
		cv := pv[ak]
		switch who := words(group); {
		case gross[ak] == 0 && cv == 0:
			return noRatio(who, fmt.Sprintf("%s has no benefits on the baseline scenario %d", who, baseline), "which has no benefits"), nil
		case math.Abs(cv) <= ExclusionZeroBenefits*math.Abs(gross[ak]):
			return noRatio(who, fmt.Sprintf("the benefits of %s are ceded in full, or all but a rounding amount", who), "whose benefits are ceded in full"), nil
		case cv < 0:
			return noRatio(who, fmt.Sprintf("the benefits of %s after reinsurance have a negative present value on the baseline scenario %d", who, baseline), "whose benefits after reinsurance are negative"), nil
		}
		keys := make([]key, 0, len(sum))
		for k := range sum {
			if k != ak {
				keys = append(keys, k)
			}
		}
		if len(keys) == 0 {
			return &Result{NotComputed: "not computed: the run has no scenario or cell other than the baseline's"}, nil
		}
		// In the cells' order, then by published number: the first of equals.
		sort.Slice(keys, func(i, j int) bool {
			ci, cj := slices.Index(cells, keys[i].cell), slices.Index(cells, keys[j].cell)
			if ci != cj {
				return ci < cj
			}
			return keys[i].pub < keys[j].pub
		})
		bk := keys[0]
		for _, k := range keys[1:] {
			if sum[k] > sum[bk] {
				bk = k
			}
		}
		b := sum[bk]
		ratio := (b - a) / cv
		pass = ratio < threshold
		passed := 0.0
		if pass {
			passed = 1
		}
		sc := func(part string, v float64) runner.Scalar {
			n := name
			if part != "" {
				n += "." + part
			}
			return runner.Scalar{Name: n, Level: level, Owner: owner, Value: v}
		}
		verdict := "passes"
		if !pass {
			verdict = "fails"
		}
		return &Result{Bool: &pass, Exclusion: exclusionOutcome(pass), Scalars: []runner.Scalar{sc("", ratio), sc("a", a), sc("b", b), sc("c", cv), sc("threshold", threshold), sc("pass", passed),
			sc("b_scenario", float64(bk.pub)), sc("b_cell", float64(slices.Index(cells, bk.cell)+1))},
			Notes: []string{fmt.Sprintf("stochastic exclusion ratio %.6f %s against %.6f: a %.2f (scenario %d), b %.2f (scenario %d, cell %s), c %.2f", ratio, verdict, threshold, a, baseline, b, bk.pub, bk.cell, cv)}}, nil
	}})
}

// detTermRefused is the deterministic exclusion test's word on a group
// holding term insurance (VM-20 6.B.1.b): not a requirement; the group's
// deterministic reserve is calculated.
const detTermRefused = "The deterministic exclusion test may not be used for term insurance (VM-20 6.B.1.b): the deterministic reserve is calculated."

// The order preserves the reason for a DET refusal when more than one
// restriction applies. Indexed life is barred only from certification.
type detCertificationRestriction int

const (
	detCertificationAllowed detCertificationRestriction = iota
	detCertificationIndexed
	detCertificationMaterial
	detCertificationTerm
)

func (c *compiler) detCertificationRestrictions(nonMaterial bool) map[string]detCertificationRestriction {
	restrictions := map[string]detCertificationRestriction{}
	for _, l := range c.model.Lines() {
		var material bool
		if !nonMaterial && (l.Product == projection.ProductUL || l.Product == projection.ProductIUL) {
			material, _ = c.model.SecondaryGuarantees(l.Name)
		}
		switch {
		case l.Product == projection.ProductTerm:
			restrictions[l.Name] = detCertificationTerm
		case material:
			restrictions[l.Name] = detCertificationMaterial
		case l.Product == projection.ProductIUL:
			restrictions[l.Name] = detCertificationIndexed
		}
	}
	return restrictions
}

// detNode is the deterministic exclusion test's net premium test (VM-20
// 6.B.2.a) of its member's group over the NPR the step of: reads (a run
// or formula_reserve on a vm20_npr basis, its lines' values): the sum of
// the valuation net premiums of all future years (6.B.5, the NPR's: the
// reserves' DET columns, projection.NPRFlows) against the sum of the
// guaranteed gross premiums (6.B.6). Its boolean is the gate's value: true
// when the sum of net premiums is at most the gross premiums' or the group
// is certified (elections.det_certified, 6.B.2.b); false when it fails,
// when the election says not to run it (run_det: false), for a group
// holding term (6.B.1.b: refused with its line, never a requirement) and for
// a group holding universal life with a secondary guarantee not elected
// non-material (elections.non_material_sg, 6.B.1.a). Indexed life can
// pass the net premium test but cannot use certification (6.B.2.b).
// Scalars: the net premiums' sum (the step's name), <step>.gross and <step>.pass.
func (c *compiler) detNode(fs *fstep, m string, u *unitCtx, id string, groups [][]string, deps []string, emit emitter) (string, error) {
	if len(fs.s.Of) != 1 {
		if u == nil {
			c.requireInput(fs, "det_net_premium_test reads one step valuing the NPR (of: [step])")
		}
		return emit(missingNode(id, "det_net_premium_test reads one step valuing the NPR (of: [step])"))
	}
	choices, group := c.testChoices(fs), memberGroup(m, u)
	runs, certified, nonMaterial := choices.Runs("run_det"), choices.Certified("det_certified", group), choices.Certified("non_material_sg", group)
	words := c.groupWords(fs)
	restrictions := c.detCertificationRestrictions(nonMaterial)
	name := fs.id
	level, owner := MemberOwner(m)
	var of []string
	for _, g := range groups {
		of = append(of, g...)
	}
	return emit(rungraph.Node{ID: id, Deps: deps, Run: func(_ context.Context, in rungraph.Inputs) (rungraph.Output, error) {
		pass := false
		bar := detCertificationAllowed
		checkLine := func(line string) {
			bar = max(bar, restrictions[line])
		}
		ids := resolveIDs(in, of)
		if certified && u != nil {
			// The election applies to all records assigned to the group.
			for line := range u.set {
				checkLine(line)
			}
		}
		for _, d := range ids {
			r, _ := result(in[d])
			if r == nil {
				continue
			}
			for line := range r.Lines {
				checkLine(line)
			}
			if r.Line != nil {
				checkLine(r.Line.Line)
			}
			for _, v := range r.Records {
				checkLine(v.Line)
			}
		}
		if bar == detCertificationTerm {
			out := &Result{Bool: &pass, Exclusion: ExclusionTerm, Notes: []string{detTermRefused}}
			if certified || !runs {
				out.Information = []string{"VM-20 does not exclude Term from the deterministic reserve (6.B.1.b): the deterministic exclusion test's election is not taken for a group holding term, and its deterministic reserve is calculated."}
			}
			return out, nil
		}
		materialRefusal := func() *Result {
			return &Result{Bool: &pass, Exclusion: ExclusionMaterialGuarantee, Notes: []string{fmt.Sprintf("%s holds universal life with a secondary guarantee not elected non-material (VM-20 6.B.1.a): it does not pass the deterministic exclusion test, and the deterministic reserve is calculated.", capital(words(group)))}}
		}
		if certified && bar == detCertificationMaterial {
			out := materialRefusal()
			out.Information = []string{"VM-20 does not exclude universal life with a material secondary guarantee from the deterministic reserve (6.B.1.a): the deterministic exclusion test's certification is not taken for a group holding this business, and its deterministic reserve is calculated."}
			return out, nil
		}
		if certified && bar == detCertificationAllowed {
			pass = true
			return &Result{Bool: &pass, Exclusion: ExclusionCertified, Notes: []string{fmt.Sprintf("%s: certified as passing the deterministic exclusion test (VM-20 6.B.2.b); not tested", capital(words(group)))}}, nil
		}
		const indexedElection = "VM-20 does not allow certification of the deterministic exclusion test for indexed life (6.B.2.b): the certification is not taken for a group holding indexed life"
		var information []string
		if certified && bar == detCertificationIndexed {
			information = []string{indexedElection + ", and the deterministic reserve is calculated if the group does not pass the net premium test."}
		}
		if !runs {
			if len(information) > 0 {
				information[0] = indexedElection + ", and its deterministic reserve is calculated."
			}
			return &Result{Bool: &pass, Exclusion: ExclusionNotRun, Notes: []string{"The valuation elects not to run the deterministic exclusion test (Run the deterministic exclusion test: off): the deterministic reserve is calculated."}, Information: information}, nil
		}
		net, gross, deathsPE, deathsCSO := 0.0, 0.0, 0.0, 0.0
		var lines []string
		for _, d := range ids {
			r, why := result(in[d])
			if why != "" {
				return &Result{NotComputed: why, Information: information}, nil
			}
			if r == nil {
				continue
			}
			if len(r.Records) > 0 {
				// The NPR's per-record values (US4): their DET sums.
				for _, v := range r.Records {
					if restrictions[v.Line] == detCertificationMaterial {
						return materialRefusal(), nil
					}
					if !v.HasDET {
						return &Result{NotComputed: fmt.Sprintf("not computed: line %s is not valued on the VM-20 net premium reserve, whose valuation net premiums the deterministic exclusion test sums", v.Line), Information: information}, nil
					}
					if !slices.Contains(lines, v.Line) {
						lines = append(lines, v.Line)
					}
					net += v.DETNet
					gross += v.DETGross
					deathsPE += v.DETDeathsPE
					deathsCSO += v.DETDeathsCSO
				}
				continue
			}
			vals := r.Lines
			if r.Line != nil {
				vals = map[string][]*runner.LineValue{r.Line.Line: {r.Line}}
			}
			for line, vs := range vals {
				if restrictions[line] == detCertificationMaterial {
					return materialRefusal(), nil
				}
				if !slices.Contains(lines, line) {
					lines = append(lines, line)
				}
				for _, v := range vs {
					if v.Scenario > 1 {
						continue // the test is deterministic: its first scenario
					}
					a := v.Total()
					if a == nil || a.NPR == nil || len(a.NPR.DETNetPremiums) != len(a.NPR.MinimumNPR) {
						return &Result{NotComputed: fmt.Sprintf("not computed: line %s is not valued on the VM-20 net premium reserve, whose valuation net premiums the deterministic exclusion test sums", line), Information: information}, nil
					}
					for t := range a.NPR.DETNetPremiums {
						net += a.NPR.DETNetPremiums[t]
						gross += a.NPR.DETGrossPremiums[t]
					}
					deathsPE += a.NPR.DETDeathsPE
					deathsCSO += a.NPR.DETDeathsCSO
				}
			}
		}
		if len(lines) == 0 {
			return &Result{NotComputed: "not computed: the group has no line valued", Information: information}, nil
		}
		pass = net <= gross
		// 6.B.5.d's interim rule (OT2b, P5): the valuation net premiums are
		// on the CSO, so a group whose prudent-estimate mortality is above
		// it (its death claims' present value at the NPR's rate the higher)
		// would rely on 6.B.5.d's mortality and does not pass.
		if pass && deathsPE > deathsCSO {
			pass = false
			information = append(information, DETMortalityText(capital(words(group)), deathsPE, deathsCSO))
		}
		if !pass && certified && bar == detCertificationIndexed {
			information[0] = indexedElection + ", and its deterministic reserve is calculated."
		}
		passed := 0.0
		if pass {
			passed = 1
		}
		note := fmt.Sprintf("deterministic exclusion test: future valuation net premiums %.2f, guaranteed gross premiums %.2f (%s). "+yamlx.UnvettedNote+" VM-20 6.B.5.d's anticipated mortality with margins is not applied", net, gross, strings.Join(lines, ", "))
		return &Result{Bool: &pass, Exclusion: exclusionOutcome(pass), Scalars: []runner.Scalar{{Name: name, Level: level, Owner: owner, Value: net}, {Name: name + ".gross", Level: level, Owner: owner, Value: gross},
			{Name: name + ".pass", Level: level, Owner: owner, Value: passed}}, Notes: []string{note}, Information: information}, nil
	}})
}

// DETMortalityText is the information line of a group the interim
// 6.B.5.d rule fails (OT2b, P5): its prudent-estimate mortality's present
// value of future death claims pe is above the CSO's cso.
func DETMortalityText(group string, pe, cso float64) string {
	return fmt.Sprintf("%s does not pass the deterministic exclusion test: its prudent-estimate mortality is above the CSO (present value of future death claims at the net premium reserve's valuation rate, no lapse: %.2f against %.2f), and the test's valuation net premiums are on the CSO, as VM-20 6.B.5.d's anticipated mortality with margins is not yet applied; the deterministic reserve is calculated.", group, pe, cso)
}

// exclusionGroupsNode is the exclusion test groups (US2b §4, D5) as units
// a step may be per (per: unit:<this step's id>): of: reads the chapter's
// reserving categories (a grouping step, fn: group); each record's group is
// the valuation file's exclusion test group listing its block
// (compile.GroupsOf, us_stat: <chapter>: exclusion_groups), else, blank,
// its category within its block ("<block>/<category>"; a line in no block,
// "<line>/<category>").
func (c *compiler) exclusionGroupsNode(fs *fstep, id string, emit emitter) (string, error) {
	var t *fstep
	if len(fs.s.Of) == 1 {
		t, _ = c.refStep(fs, fs.s.Of[0])
	}
	if t == nil || t.s.Derived == nil || t.s.Derived.Fn != "group" || len(t.members) != 1 {
		c.requireInput(fs, "exclusion_groups reads the reserving categories' grouping step (of: [step], fn: group)")
		return emit(missingNode(id, fs.missing))
	}
	ch, _ := fs.s.Derived.Args["chapter"].(string)
	if ch == "" {
		ch = fs.scope.chapter
	}
	st := c.model.Structure()
	elected := map[string]string{} // block → group
	groups, _ := GroupsOf(c.setup, st, ch, "exclusion_groups")
	for _, g := range groups {
		for _, b := range g.Blocks {
			elected[b] = g.Name
		}
	}
	blockOf := map[string]string{}
	if st != nil {
		for _, b := range st.Blocks {
			for _, l := range b.Lines {
				blockOf[l] = b.Name
			}
		}
	}
	src := t.members[0].id
	split, _ := fs.s.Derived.Args["split"].(string)
	return emit(rungraph.Node{ID: id, Deps: append([]string{src}, fs.gates...), Keep: keepForRequirements, Run: func(_ context.Context, in rungraph.Inputs) (rungraph.Output, error) {
		g, why := result(in[src])
		if why != "" || g == nil {
			return &Result{NotComputed: why}, nil
		}
		out := &Result{Units: map[string]map[string][]string{}}
		cats := map[string]map[string]bool{} // group → its categories
		own := map[string]string{}           // "<block>/<category>" → the block (or line) it is the own group of
		for cat, byLine := range g.Units {
			for line, ids := range byLine {
				name := elected[blockOf[line]]
				if name == "" {
					owner := blockOf[line]
					if owner == "" {
						owner = line
					}
					name = owner + "/" + cat
					own[name] = owner
				}
				if cats[name] == nil {
					cats[name] = map[string]bool{}
				}
				cats[name][cat] = true
				if split == SplitByCategory {
					name += "/" + cat // the group's category (VM-20 4.C, 5.G; US4)
				}
				if out.Units[name] == nil {
					out.Units[name] = map[string][]string{}
				}
				out.Units[name][line] = append(out.Units[name][line], ids...)
			}
		}
		if err := ownGroupNameTaken(groups, own); err != nil && !c.setup.AsRun {
			return nil, fmt.Errorf("%s: %w", filepath.Base(c.setup.File), err)
		}
		if split == SplitByCategory {
			// Only a group of two or more categories has its categories
			// valued on their own: a group of one is its own category.
			for name, n := range cats {
				if len(n) < 2 {
					for cat := range n {
						delete(out.Units, name+"/"+cat)
					}
				}
			}
		}
		for _, byLine := range out.Units {
			for line := range byLine {
				sort.Strings(byLine[line])
			}
		}
		if split == "" { // the groups themselves, before any test or reserve can fail
			if line := groupsNotFormed(c.setup.USStat.Chapters[ch], func(g string) bool { return out.Units[g] != nil }, c.groupWords(fs)); line != "" {
				out.Information = []string{line}
			}
		}
		return out, nil
	}})
}

// ownGroupNameTaken is an error when a named group has the name, or the
// result files' name (rungraph.FileName), of the group a block no group
// lists has of its own (own: "<block>/<category>" → the block): the two
// would be tested as one, or one's files written over the other's. Only
// the close knows the blocks' own groups; the names in the valuation's
// file are checked against each other where it is read (reporting
// sharedGroupNames).
func ownGroupNameTaken(groups []reporting.BlockGroup, own map[string]string) error {
	byFile := map[string]string{}
	for name := range own {
		byFile[rungraph.FileName(name)] = name
	}
	var errs []error
	for _, g := range groups {
		if name, taken := byFile[rungraph.FileName(g.Name)]; taken && len(g.Blocks) > 0 {
			errs = append(errs, fmt.Errorf("Exclusion test groups: group %q has the name the program gives %s's own group (%s). Give the group another name.", g.Name, own[name], name))
		}
	}
	return errors.Join(errs...)
}

// groupsNotFormed names, in one line, the groups the valuation's file gives
// an amount or a certification for that no record of the chapter is in at
// this close (a block renamed in the file by hand or gone, or its business
// all on other methods or run off): what is given for them is left out. ""
// for none. words is a group in plain labels (GroupWords).
func groupsNotFormed(ch reporting.ChapterChoices, formed func(string) bool, words func(string) string) string {
	given := map[string][]string{}
	for g, a := range ch.Amounts {
		if a.PIMR != 0 {
			given[g] = append(given[g], "allocated PIMR "+thousands(a.PIMR))
		}
		if a.Additional != 0 {
			given[g] = append(given[g], "additional amount for the stochastic reserve "+thousands(a.Additional))
		}
	}
	for _, x := range []struct {
		names []string
		what  string
	}{
		{ch.SetCertified, "certified for the stochastic exclusion test"},
		{ch.DetCertified, "certified for the deterministic exclusion test"},
		{ch.NonMaterialSG, "secondary guarantee marked not material"},
	} {
		for _, g := range x.names {
			if !slices.Contains(given[g], x.what) {
				given[g] = append(given[g], x.what)
			}
		}
	}
	var out []string
	for _, g := range slices.Sorted(maps.Keys(given)) {
		if !formed(g) {
			out = append(out, fmt.Sprintf("%s (%s)", words(g), strings.Join(given[g], ", ")))
		}
	}
	if len(out) == 0 {
		return ""
	}
	return "Left out, because no VM-20 business is in these exclusion test groups at this date: " + strings.Join(out, "; ") + "."
}

// SplitByCategory is exclusion_groups' split: category (US4): each group
// of two or more reserving categories gives a unit per category,
// "<group>/<category>" (VM-20 4.C's deterministic reserve and 5.G's
// stochastic reserve of each category on its own); a group of one category
// gives none.
const SplitByCategory = "category"

// ExclusionGroupNames are, by chapter, the names of the exclusion test
// groups a valuation's records fall in (US3b), for the setup page to offer
// as the groups its elections name (set_certified, det_certified,
// non_material_sg): the valuation file's groups (GroupsOf), then, for each
// block no group lists, each reserving category of its lines the rule
// table may send to the chapter, "<block>/<category>" (the blank groups,
// exclusion_groups). The categories are the chapter plan's grouping step
// over the in-force (its rule set read on each line: a part reading a
// record is left out). Nil for a basis with no rule table.
func ExclusionGroupNames(setup reporting.Setup, plans []*plan.Plan, model *runner.Model) map[string][]string {
	st := model.Structure()
	if st == nil {
		return nil
	}
	var out map[string][]string
	for _, p := range plans {
		if p.Methods == nil {
			continue
		}
		settings, err := resolveSettings(p, setup.Settings[p.Regime], nil, nil)
		if err != nil {
			continue
		}
		members, err := EffectiveScope(setup, p, st, model.Lines())
		if err != nil {
			continue
		}
		c := &compiler{setup: setup, model: model}
		t, err := c.methods(&basis{name: p.Regime, plan: p, settings: settings})
		if err != nil || t == nil {
			continue
		}
		for _, s := range p.Steps {
			ch, _ := s.Scope["chapter"].(string)
			if s.Nested == nil || s.Nested.Loaded == nil || ch == "" {
				continue
			}
			var rules *projection.UnitRules
			for _, n := range s.Nested.Loaded.Steps {
				if n.Derived != nil && n.Derived.Fn == "group" {
					fs := &fstep{s: &n, p: s.Nested.Loaded}
					if _, path := rulesFile(fs); path != "" {
						rules, _ = projection.LoadUnitRules(path)
					}
					break
				}
			}
			groups, _ := GroupsOf(setup, st, ch, "exclusion_groups")
			var names []string
			elected := map[string]bool{}
			for _, g := range groups {
				if !slices.ContainsFunc(g.Blocks, func(b string) bool { return slices.Contains(members.Blocks, b) }) {
					continue
				}
				names = append(names, g.Name)
				for _, b := range g.Blocks {
					elected[b] = true
				}
			}
			for _, b := range st.Blocks {
				if elected[b.Name] || rules == nil || !slices.Contains(members.Blocks, b.Name) {
					continue
				}
				for _, l := range model.Lines() {
					if !slices.Contains(b.Lines, l.Name) || !slices.Contains(t.chapters(l), ch) {
						continue
					}
					l.SecondaryGuarantees, _ = model.SecondaryGuarantees(l.Name)
					cat, err := rules.Label(&projection.ModelPoint{}, &l, projection.MonthDay{})
					if name := b.Name + "/" + cat; err == nil && !slices.Contains(names, name) {
						names = append(names, name)
					}
				}
			}
			if out == nil {
				out = map[string][]string{}
			}
			out[ch] = names
		}
	}
	return out
}
