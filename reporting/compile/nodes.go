package compile

// Nodes by step kind, gates, the unit fan-out and the built-in functions.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// Register registers the compiler's built-ins in reg: the derived functions
// group, pv_at_curve, scale, difference, ratio, gate and formula_reserve; the
// compose functions runner.Compose knows and allocate; the solve targets
// run_off, collar and sufficiency (VB01_2e, VB01_3b); the capability
// solve_loop; the setting collar_earned_base_share (VB01_12d, default
// assets.CollarEarnedBaseShareDefault). Called explicitly by the reporting
// entry point, never init().
func Register(reg *plan.Registry) error {
	derived := []plan.FuncSpec{
		{Name: "cost_of_capital", Use: plan.UseDerived, Args: []plan.ArgSpec{{Name: "rate", Kind: plan.ArgNumber}, {Name: "capital", Kind: plan.ArgAny}, {Name: "curve", Kind: plan.ArgString}, {Name: "driver", Kind: plan.ArgString}, {Name: "floor", Kind: plan.ArgNumber}, {Name: "positive_driver", Kind: plan.ArgBool}, {Name: "path_timing", Kind: plan.ArgString}}},
		{Name: "group", Use: plan.UseDerived, Args: []plan.ArgSpec{{Name: "rules", Kind: plan.ArgString, Required: true}}},
		{Name: "pv_at_curve", Use: plan.UseDerived, Args: []plan.ArgSpec{{Name: "curve", Kind: plan.ArgString, Required: true}, {Name: "spread", Kind: plan.ArgNumber}, {Name: "cashflow_sign", Kind: plan.ArgNumber}, {Name: "path_timing", Kind: plan.ArgString}}},
		{Name: "scale", Use: plan.UseDerived, Args: []plan.ArgSpec{{Name: "by", Kind: plan.ArgNumber, Required: true}, {Name: "divide_by", Kind: plan.ArgNumber}}},
		{Name: "difference", Use: plan.UseDerived, Args: []plan.ArgSpec{{Name: "floor", Kind: plan.ArgNumber}}},
		{Name: "select_max", Use: plan.UseDerived, Args: []plan.ArgSpec{{Name: "take", Kind: plan.ArgList, Required: true}, {Name: "driver", Kind: plan.ArgString}}},
		{Name: "ratio", Use: plan.UseDerived},
		{Name: "gate", Use: plan.UseDerived, Args: []plan.ArgSpec{{Name: "op", Kind: plan.ArgString, Required: true}, {Name: "than", Kind: plan.ArgNumber, Required: true}}},
		{Name: "formula_reserve", Use: plan.UseDerived, Args: []plan.ArgSpec{{Name: "method", Kind: plan.ArgString, Required: true}, {Name: "records", Kind: plan.ArgBool}, {Name: "basis", Kind: plan.ArgString}, {Name: indexedGuaranteeArg, Kind: plan.ArgString}}},
		{Name: "asset_split", Use: plan.UseDerived},
		// The exclusion tests (US3b): exclusion.go.
		{Name: "exclusion_groups", Use: plan.UseDerived, Args: []plan.ArgSpec{{Name: "chapter", Kind: plan.ArgString}, {Name: "split", Kind: plan.ArgString}}},
		{Name: "exclusion_ratio", Use: plan.UseDerived, Args: []plan.ArgSpec{{Name: "baseline", Kind: plan.ArgNumber}, {Name: "threshold", Kind: plan.ArgAny},
			{Name: "benefits", Kind: plan.ArgString}, {Name: "chapter", Kind: plan.ArgString}}},
		{Name: "det_net_premium_test", Use: plan.UseDerived, Args: []plan.ArgSpec{{Name: "chapter", Kind: plan.ArgString}}},
		{Name: "exclusion_skipped", Use: plan.UseDerived, Args: []plan.ArgSpec{{Name: "test", Kind: plan.ArgString, Required: true}, {Name: "chapter", Kind: plan.ArgString}}},
		// The VM-20 chapter's composition (US4): vm20.go.
		{Name: "vm20_minimum_reserve", Use: plan.UseDerived, Args: []plan.ArgSpec{{Name: "basis", Kind: plan.ArgString}}},
		{Name: vm20NPRHeldFn, Use: plan.UseDerived},
		{Name: "vm20_allocation", Use: plan.UseDerived, Args: []plan.ArgSpec{{Name: "npr", Kind: plan.ArgString, Required: true}}},
		{Name: "vm20_block_reserve", Use: plan.UseDerived, Args: []plan.ArgSpec{{Name: "basis", Kind: plan.ArgString}}},
		// IFRS 17 (IF1a): ifrs17.go.
		{Name: "ifrs17_scope", Use: plan.UseDerived},
		{Name: "ifrs17_fcf", Use: plan.UseDerived, Args: []plan.ArgSpec{{Name: "curve", Kind: plan.ArgString, Required: true}, {Name: "spread", Kind: plan.ArgAny}, {Name: "side", Kind: plan.ArgString}}},
		// IF2c: ifrs17_ra.go.
		{Name: "ifrs17_ra", Use: plan.UseDerived, Args: []plan.ArgSpec{{Name: "curve", Kind: plan.ArgString, Required: true}, {Name: "spread", Kind: plan.ArgAny}, {Name: "held", Kind: plan.ArgBool}}},
		// IF6a: ifrs17_held.go.
		{Name: IFRS17CededFn, Use: plan.UseDerived},
		{Name: "ifrs17_ra_ratio", Use: plan.UseDerived},
		{Name: "ifrs17_ra_amount", Use: plan.UseDerived},
	}
	for _, f := range derived {
		if err := reg.RegisterFunction(f); err != nil {
			return err
		}
	}
	for _, fn := range append(slices.Clone(runner.ComposeFunctions), "allocate", "allocate_nonnegative", "allocate_positive", "standalone_deficits") {
		if err := reg.RegisterFunction(plan.FuncSpec{Name: fn, Use: plan.UseCompose, Args: ComposeArgSpecs[fn]}); err != nil {
			return err
		}
	}
	for _, fn := range ModeledComposeFunctions {
		if err := reg.RegisterFunction(plan.FuncSpec{Name: fn, Use: plan.UseCompose, Args: ComposeArgSpecs[fn]}); err != nil {
			return err
		}
	}
	// Compose functions over a step's reads one by one, registered beside
	// the built-ins (RegisterReadsFunction; IF1b).
	for _, f := range registeredReadsFunctions() {
		if err := reg.RegisterFunction(f); err != nil {
			return err
		}
	}
	for _, t := range []string{"run_off", "collar", "sufficiency"} {
		if err := reg.RegisterSolveTarget(t); err != nil {
			return err
		}
	}
	if err := reg.RegisterSetting(plan.SettingDecl{Name: SettingCollarEarnedBaseShare, Kind: "rate", Label: "Collar: least earned-rate base (share of starting assets)",
		Default: assets.CollarEarnedBaseShareDefault}); err != nil {
		return err
	}
	return reg.RegisterCapability("solve_loop")
}

// emitter adds a node: to the graph at compile time, to an expansion at
// run time. It returns the node's ID.
type emitter func(rungraph.Node) (string, error)

func (c *compiler) emitStatic(n rungraph.Node) (string, error) { return c.g.Add(c.failRefused(n)) }

// unitCtx is a unit's records in an expansion: line → record ids kept.
type unitCtx struct {
	name string
	set  map[string]map[string]bool
	// lineUnits are, for each line, the units holding its records, in
	// order (this unit among them): a step sharing a line's amount between
	// its units reads the others' nodes.
	lineUnits map[string][]string
	// leftUnits are, for each line, the IFRS 17 groups with none of its
	// records left that are valued once more (vanishedUnits).
	leftUnits map[string][]string
	// all is every unit of the expansion, for a solve that pools the
	// records of several (an elected stochastic reserve subgroup,
	// sr_pool.go); nil outside an expansion.
	all *unitSet
}

// groupsOf are the units sharing a line's actual amounts: those holding
// its records and those whose records in it have all left, in order.
func (u *unitCtx) groupsOf(line string) []string {
	out := slices.Clone(u.lineUnits[line])
	for _, v := range u.leftUnits[line] {
		if !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	slices.Sort(out)
	return out
}

// memberNodes adds fs's nodes for member m (in unit u when set) and returns
// the member's node ID.
func (c *compiler) memberNodes(fs *fstep, m string, u *unitCtx, emit emitter) (string, error) {
	if emit == nil {
		emit = c.emitStatic
	}
	unit := ""
	if u != nil {
		unit = u.name
		m = "unit=" + u.name
	}
	id := nodeID(fs, m)
	if fs.missing != "" {
		if fs.s.Kind == plan.KindDerived && fs.s.Derived.Fn == "cost_of_capital" {
			return emit(unavailableCapitalNode(id, fs.missing))
		}
		return emit(missingNode(id, fs.missing))
	}
	switch fs.s.Kind {
	case plan.KindSnapshot:
		if fs.s.Snapshot.Source == "rolled" {
			return c.rolledNode(fs, id, emit)
		}
		if fs.s.Snapshot.Source == ActualsRole {
			return c.actualsNode(fs, m, u, emit)
		}
		return c.snapshotNode(fs, id, emit)
	case plan.KindRun:
		if fs.s.Run.Discount != nil {
			// A run step with discount: is read only by a unit rule's record
			// measure (IF2a), which projects its records itself: the step
			// projects nothing of its own.
			return emit(rungraph.Node{ID: id, Key: gated(fs, hashText("measured run", id)), Run: func(context.Context, rungraph.Inputs) (rungraph.Output, error) {
				return &Result{Notes: []string{MeasuredRunNote}}, nil
			}})
		}
		return c.runNodes(fs, m, u, emit)
	case plan.KindDerived:
		return c.derivedNode(fs, m, u, emit)
	case plan.KindCompose:
		if fs.s.Compose.Fn == IFRS17CSMFn {
			return c.ifrs17CSMNode(fs, m, u, emit)
		}
		return c.composeNode(fs, m, unit, emit)
	case plan.KindBalances:
		return c.balancesNode(fs, m, u, emit)
	}
	return emit(missingNode(id, "step kind "+fs.s.Kind+" is not available"))
}

// snapshotNode: key the input's hash, output the reference.
func (c *compiler) snapshotNode(fs *fstep, id string, emit emitter) (string, error) {
	src := fs.s.Snapshot.Source
	files := SnapshotFiles(c.model, src, c.in.Files, fs.scope.keepsLine)
	var holdingBlocks map[string][]string
	if src == "holdings" && fs.b.name == "us_stat" && c.in.Files[src] == nil {
		holdingBlocks = c.holdingBlocks()
		files = c.holdingsForValuedBlocks(files, holdingBlocks)
	}
	if len(files) == 0 && src == "assumptions" && fs.scope.chapter != "" {
		// A chapter's assumptions snapshot with none given is its lines'
		// own assumptions (US4: VM-20's prudent estimate is an overlay on
		// them); the user names nothing the model already has.
		for _, l := range c.model.Lines() {
			if l.Assumptions != "" && fs.scope.keepsLine(l) && !slices.Contains(files, l.Assumptions) {
				files = append(files, l.Assumptions)
			}
		}
	}
	if len(files) == 0 {
		if why := c.withheldChapter(fs); why != "" {
			c.requireWithheld(fs, why, id)
			return emit(missingNode(id, why))
		}
		c.requireInput(fs, fmt.Sprintf("no %s snapshot is named", src))
		c.affects(fs, []string{id})
		return emit(missingNode(id, fs.missing))
	}
	parts := []string{"snapshot " + src}
	var info []string
	overlay, blank, missing := c.snapshotOverlayOf(fs)
	if missing != "" {
		info = append(info, missing)
	}
	if overlay != "" {
		files = append(slices.Clone(files), overlay)
		if line := c.overlayLeavesOut(fs, overlay); line != "" {
			info = append(info, line) // lines the overlay gives nothing: their own assumptions, once (US5)
		}
	} else if blank != "" {
		info = append(info, blank) // the overlay's setting left blank: its meaning, once (US4)
	}
	sorted := slices.Clone(files)
	sort.Strings(sorted)
	for _, f := range sorted {
		h, err := fileHash(f)
		if err != nil {
			if c.prefix == "" {
				for _, block := range holdingBlocks[f] {
					c.model.RecordBlockFailure(block, fmt.Errorf("holdings file %s cannot be read: %w", filepath.Base(f), err))
				}
			}
			f, _ = runner.SplitSensitivity(f) // the file, not the sensitivity of it (UP2b)
			c.requireInputRef(fs, "file", f, "", fmt.Sprintf("%s snapshot file %s cannot be read", src, f))
			return emit(missingNode(id, fs.missing))
		}
		parts = append(parts, h)
	}
	member := ""
	if _, suffix, ok := strings.Cut(id, "/block="); ok {
		member = "block=" + suffix
	}
	if fs.s.Snapshot.Filter != nil {
		filter, why := c.holdingsFilter(fs)
		if why == "" {
			info, why = c.holdingsInformation(fs, filter, member)
		}
		if why != "" {
			c.requireInput(fs, why)
			c.affects(fs, []string{id})
			return emit(missingNode(id, fs.missing))
		}
		parts = append(parts, filterText(filter), member)
	}
	key := hashText(parts...)
	return emit(rungraph.Node{ID: id, Key: gated(fs, key), Deps: c.deps(fs, member, ""), Run: func(context.Context, rungraph.Inputs) (rungraph.Output, error) {
		return &Result{Snapshot: key, Information: info}, nil
	}})
}

// overlayLeavesOut is the information line of an assumptions snapshot whose
// liability overlay changes none of some of the snapshot's lines (US5: a
// prudent-estimate overlay that gives a product no margins): those lines'
// projections under it are on their own assumptions. "" when the overlay
// changes every line, or the snapshot is not of assumptions. A line the
// overlay cannot be read for is left to the run's requirement.
func (c *compiler) overlayLeavesOut(fs *fstep, overlay string) string {
	if fs.s.Snapshot.Source != "assumptions" {
		return ""
	}
	var out []string
	for _, l := range c.model.Lines() {
		if l.Assumptions == "" || !fs.scope.keepsLine(l) {
			continue
		}
		if changes, err := c.model.Changes(overlay, l.Name); err == nil && !changes {
			out = append(out, l.Name)
		}
	}
	if len(out) == 0 {
		return ""
	}
	label := fs.s.Label
	if label == "" {
		label = "Assumptions"
	}
	// One sensitivity of a file of several (UP2b): said by its name.
	said := filepath.Base(overlay)
	if file, name := runner.SplitSensitivity(overlay); name != "" {
		said = name + " (" + filepath.Base(file) + ")"
	}
	return fmt.Sprintf("%s: %s gives nothing for %s, so those projections use the product's own assumptions.", label, said, strings.Join(out, ", "))
}

// lcfRun is one (line × scenario) projection of a run member.
type lcfRun struct {
	r   runner.LineRun
	id  string
	key store.Hash
	// coupled is set for a line reading the asset pool's earned rate
	// (runner.Model.ReadsPool), on the base or under a stress: its value is
	// its block's solve (VB01_12a), never a line run; key is its LineKey,
	// with no earned path, which the solve's key holds.
	coupled bool
	// refusalFilter is the whole line with only refused records removed.
	refusalFilter bool
}

// lines are the model's lines a run member projects: kept by the scope, in
// the block for a block member, in the unit for a unit.
func (c *compiler) runLines(fs *fstep, m string, u *unitCtx) []projection.Line {
	var block *projection.Block
	if b, ok := strings.CutPrefix(m, "block="); ok && c.model.Structure() != nil {
		for i, x := range c.model.Structure().Blocks {
			if x.Name == b {
				block = &c.model.Structure().Blocks[i]
			}
		}
	}
	var out []projection.Line
	for _, l := range c.model.Lines() {
		if !fs.scope.keepsLine(l) || block != nil && !slices.Contains(block.Lines, l.Name) {
			continue
		}
		if u != nil && len(u.set[l.Name]) == 0 {
			continue
		}
		out = append(out, l)
	}
	return out
}

// scopeTakes reports whether a line of fs's scope is of a product that
// takes one of the assumption keys (projection.TakesKey).
func (c *compiler) scopeTakes(fs *fstep, keys []string) bool {
	for _, l := range c.model.Lines() {
		if fs.scope.keepsLine(l) && slices.ContainsFunc(keys, func(key string) bool { return projection.TakesKey(l.Product, key) }) {
			return true
		}
	}
	return false
}

// sensitivityOf is the sensitivity file a run member is projected under: a
// stress member's file, the step's liability_overlay, or the overlay of
// the assumptions snapshot it names; "" for none.
func (c *compiler) sensitivityOf(fs *fstep, m string) string {
	ru := fs.s.Run
	if ru == nil {
		return ""
	}
	if fs.cell != "" && fs.cell != plan.CellBase {
		m = "stress=" + fs.cell // an assumption cell's stress (US3b)
	}
	if s, ok := strings.CutPrefix(m, "stress="); ok {
		if d := stressChange(fs, s); d != nil {
			if !c.scopeTakes(fs, d.Change.Keys()) {
				// No line of the member takes the key the stress changes
				// (a block of payout annuities has no lapse rate): the
				// stress changes nothing, so the member runs as the base
				// does and its loss is zero (EB3).
				return ""
			}
			// The engine's file for this member's shock (EB1a); a member
			// with no shock has none (runNodes leaves it not computed).
			file, _, _ := c.stressChangeFile(fs, d)
			return file
		}
		if file := c.stressFiles(fs)[s]; file != "" {
			return file
		}
		if blockStressRun(fs) {
			// The legacy run syntax names files by their stem. Explicit metadata
			// supplies the actual path where available, including an absent file.
			for _, decl := range fs.p.Stresses {
				base := filepath.Base(decl.File)
				if strings.TrimSuffix(base, filepath.Ext(base)) == s {
					return decl.File
				}
			}
			return filepath.Join(fs.b.plan.Dir, "stresses", s+".yaml")
		}
		return ""
	}
	if ru.LiabilityOverlay != "" && ru.LiabilityOverlay != "none" {
		return yamlx.Resolve(fs.p.Dir, ru.LiabilityOverlay)
	}
	if ru.Assumptions != "" {
		if t, _ := c.refStep(fs, ru.Assumptions); t != nil && t.s.Snapshot != nil && t.s.Snapshot.Source == "assumptions" && t.s.Snapshot.Overlay != "" {
			if strings.HasPrefix(t.s.Snapshot.Overlay, "setting.") {
				path, _, _ := c.snapshotOverlayOf(t) // a file setting's (US4): resolved against the setup
				return path
			}
			return yamlx.Resolve(t.p.Dir, t.s.Snapshot.Overlay)
		}
	}
	return ""
}

// scenariosOf are the scenario numbers fs's lines are projected on: its
// named set's, else the model's (the projection's scenarios.run). On the
// model's, a formula_reserve step and a run only formula reserves read take
// the first alone: the reserve is deterministic, and projecting the others
// would give the same reserve again.
func (c *compiler) scenariosOf(fs *fstep) []int {
	switch {
	case fs.set != nil:
		return fs.set.scenarios
	case len(c.scenarios) > 1 && (isFormulaReserve(fs) || c.formulaReservesOnly(fs)):
		return c.scenarios[:1]
	}
	return c.scenarios
}

func isFormulaReserve(fs *fstep) bool {
	return fs.s.Derived != nil && fs.s.Derived.Fn == "formula_reserve"
}

// formulaReservesOnly reports whether run step fs is read by formula_reserve
// steps and nothing else. A step grouping by a rule set beside it may read a
// record's result from it (resultSources), so it counts as another reader.
func (c *compiler) formulaReservesOnly(fs *fstep) bool {
	if fs.s.Run == nil || fs.s.Run.Solve != nil {
		return false
	}
	read := false
	for _, s := range c.steps {
		if s.b != fs.b || s.dropped {
			continue
		}
		if s.ns == fs.ns && s.s.Derived != nil && s.s.Derived.Fn == "group" {
			return false
		}
		for _, r := range s.s.Reads() {
			ref := r.Ref
			if id, _, rung := plan.SplitRungRef(ref); rung {
				ref = id
			}
			if t, _ := c.refStep(s, ref); t != fs {
				continue
			}
			if r.Kind != plan.ReadOf || !isFormulaReserve(s) {
				return false
			}
			read = true
		}
	}
	return read
}

// firstRunPerLine are runs with each line's first alone, in order: a line's
// deterministic value is the same on every scenario, so one is read.
func firstRunPerLine(runs []lcfRun) []lcfRun {
	var out []lcfRun
	seen := map[string]bool{}
	for _, lr := range runs {
		if !seen[lr.r.Line] {
			seen[lr.r.Line] = true
			out = append(out, lr)
		}
	}
	return out
}

// lcfRuns are the member's LCF projections, keyed: one per (line ×
// scenario), each keyed by the runner's LCF key, so every basis needing the
// base run of line X in scenario 3 shares one node, and a stress shares
// the command line's sensitivity run of its file. A line a stress does not
// change is the base run's line. reserve is a reserve basis override
// (formula_reserve), "" for none.
func (c *compiler) lcfRuns(fs *fstep, m string, u *unitCtx, reserve string) ([]lcfRun, error) {
	sens := c.sensitivityOf(fs, m)
	var sensID string
	if sens != "" {
		h, err := fileHash(sens)
		if err != nil {
			return nil, err
		}
		sensID = "/overlay=" + h[:12]
	}
	var out []lcfRun
	gross := c.grossRun(fs, m, u)
	for _, l := range c.runLines(fs, m, u) {
		if reserve != "" {
			if rerr := c.model.ReserveRefusal(l.Name, reserve); rerr != nil {
				return nil, reserveRefused{ReserveRefusedText(l.Name, rerr)}
			}
		}
		r := runner.LineRun{Line: l.Name, Gross: gross, ReserveBasis: reserve}
		r.RejectRows = len(c.rejectedLeftOut[l.Name]) > 0 // its rejected records left out (rejectsLeftOut)
		suffix := ""
		refusalFilter := false
		switch {
		case u != nil:
			set := u.set[l.Name]
			ids := make([]string, 0, len(set))
			for id := range set {
				ids = append(ids, id)
			}
			sort.Strings(ids)
			h := string(hashText(append([]string{"unit " + fs.unit + " " + u.name}, ids...)...))
			r.Filter = func(mp *projection.ModelPoint) bool { return set[mp.ID] }
			r.FilterHash = h
			suffix += "/unit=" + u.name
		case fs.scope.cuts():
			sc := fs.scope
			line := l
			r.Filter = func(mp *projection.ModelPoint) bool { return sc.keeps(&line, mp) }
			r.FilterHash = sc.hash()
			if h := sc.out.lineHash(l.Name); h != "" {
				r.FilterHash = string(hashText(r.FilterHash, h)) // records left out (UC1a): this line's runs only
			}
			suffix += "/scope=" + r.FilterHash[:12]
		case fs.scope.out.lineHash(l.Name) != "":
			// Records left out of the step (UC1a: a reserve method refuses
			// them), the rest of the line projected.
			out, name := fs.scope.out, l.Name
			r.Filter = func(mp *projection.ModelPoint) bool { return !out.leaves(name, mp.ID) }
			r.FilterHash = out.lineHash(l.Name)
			suffix += "/left_out=" + r.FilterHash[:12]
			refusalFilter = fs.b.name == "us_stat"
		}
		if r.Gross {
			suffix += "/gross"
		}
		if sens != "" {
			changes, err := c.model.Changes(sens, l.Name)
			if err != nil {
				return nil, err
			}
			if changes {
				r.Sensitivity = sens
				suffix += sensID
			}
		}
		if reserve != "" {
			suffix += "/reserve=" + strings.TrimSuffix(filepath.Base(reserve), filepath.Ext(reserve))
		}
		reads, err := c.model.ReadsScenarios(l.Name)
		if err != nil {
			return nil, err
		}
		setID := ""
		if fs.set != nil && reads {
			// On the named set's file; a line that reads no scenario is the
			// base run's line (scenario 0, the same key).
			r.Interest, r.Index = fs.set.layout, fs.set.index
			setID = "/set=" + fs.set.name
		}
		for _, sc := range c.scenariosOf(fs) {
			r := r
			if reads {
				r.Scenario = sc
			}
			id := c.prefix + fmt.Sprintf("lcf/%s/scenario=%d%s%s", l.Name, r.Scenario, setID, suffix)
			key, _, err := c.model.LineKey(r)
			if err != nil {
				return nil, err
			}
			coupled, err := c.model.ReadsPool(r)
			if err != nil {
				return nil, err
			}
			out = append(out, lcfRun{r: r, id: id, key: key, coupled: coupled, refusalFilter: refusalFilter})
		}
	}
	return out, nil
}

// grossRun reports whether fs's run in member m is projected before
// reinsurance (reinsurance: gross): only where a line of its group (the
// unit's lines, else the member's) has a treaty. A group none of whose
// lines cedes takes its run after reinsurance as its run before (US3b
// question 5): the same lines' runs, so the same nodes, projected once.
func (c *compiler) grossRun(fs *fstep, m string, u *unitCtx) bool {
	if ru := fs.s.Run; ru == nil || ru.Reinsurance != "gross" {
		return false
	}
	lines := c.runLines(fs, m, u)
	if u != nil {
		// The whole group, over every block it spans (a member per block).
		lines = lines[:0:0]
		for _, l := range c.model.Lines() {
			if fs.scope.keepsLine(l) && len(u.set[l.Name]) > 0 {
				lines = append(lines, l)
			}
		}
	}
	return slices.ContainsFunc(lines, func(l projection.Line) bool { return c.model.Cedes(l.Name) })
}

// coupledReserve is the reason a formula_reserve's line reading the asset
// pool's earned rate is not computed: its value is a block solve, which a
// reserve basis override does not run.
const coupledReserve = "a reserve basis override (formula_reserve) of a line reading the asset pool's earned rate"

// keepForRequirements marks the nodes whose outputs a run's requirements
// read (RunRequirements: an LCF node's rejected records, through the run
// collectors that carry its lines, and a coupled line's value from its
// block's solve; noUnitCauses: a grouping's records with no unit): never
// pruned under a cached reader (rungraph.Node.Keep, VB01_13a), so a
// requirement never goes missing from a run that found its readers in the
// cache. Only derived and solve-side nodes are pruned. A kept LCF node
// behind gates that all turn out closed is not needed and not projected
// (emitLCF): the requirements read no rejections from it, and nothing they
// list waits on it.
const keepForRequirements = true

// emitLCF adds one line projection's node. Made for a gated step, it waits
// on the step's gates and is not projected when they close, with the
// gate's reason (not needed); shared by key with other steps, it is
// projected when any of them is open or has no gate (rungraph.Node.Gates).
// Its key carries no gate, so the LCF store serves it as before.
func (c *compiler) emitLCF(fs *fstep, lr lcfRun, emit emitter) (string, error) {
	if lr.coupled {
		// Only a run step's block solve values it (runNodes, coupledLCF).
		c.requireEngine(fs, coupledReserve, lr.id)
		n := missingNode(lr.id, coupledReserve+" is not built")
		n.Key, n.Keep = hashText("not computed", string(lr.key), lr.id), keepForRequirements
		return emit(n)
	}
	model, r := c.model, lr.r
	leftOut := c.rejectedLeftOut[r.Line]
	if !c.built {
		// The graph's Lookup sees the static nodes (expansions run on the
		// executor's goroutines and are never looked up).
		c.lcfByKey[lr.key] = r
	}
	// It waits on the step's gates (none for a step with no gate), and
	// every other step reading it adds its own (one node per key): it is
	// projected unless every step reading it is turned off (Node.Gates).
	gates := [][]string{slices.Clone(fs.gates)}
	return emit(rungraph.Node{ID: lr.id, Key: lr.key, Keep: keepForRequirements, Gates: gates, Run: func(ctx context.Context, _ rungraph.Inputs) (rungraph.Output, error) {
		v, err := model.ProjectLine(ctx, r)
		if err != nil {
			return nil, err
		}
		return &Result{Line: v, Scenarios: []int{r.Scenario}, LeftOutRejected: leftOut}, nil
	}})
}

// requireEngine lists node id in the step's engine requirement name (one
// per step and name).
func (c *compiler) requireEngine(fs *fstep, name, id string) {
	if c.built {
		return
	}
	for i := range c.req.Missing {
		if m := &c.req.Missing[i]; m.Basis == fs.b.name && m.Step == fs.id && m.Kind == "engine" && m.Name == name {
			m.Nodes = append(m.Nodes, id)
			return
		}
	}
	c.req.Missing = append(c.req.Missing, Missing{Basis: fs.b.name, Step: fs.id, Kind: "engine", Name: name, Nodes: []string{id}})
}

// runNodes: the LCF part, then the solve per block (when solve: is set) or
// a collector of the member's line values. A step the compile knows it
// cannot compute (a named scenario set not built, a solve target whose args
// the plan does not give) still has its LCF nodes, shared with the steps
// that read them, and its own nodes are missing nodes over them.
//
// A line reading the asset pool's earned rate (lcfRun.coupled), on the base
// or under a stress, is valued by its block's solve (VB01_12a): the step's
// own solve per block when solve: is set, else a solve of no starting
// assets (the segment as held) that settles the earned path, node
// <member>/solve/block=<b>. Either is keyed over the block's lines' keys,
// plus the stress file's hash under a stress; the other lines of the block
// are their LCF nodes (shared by key), and each coupled line's node reads
// the solve's final pass (coupledLCF). A block solve needs the whole
// block, each coupled line unfiltered: a step whose scope keeps some of a
// block's lines, or filters a coupled line's records, leaves the block's
// solve not computed with a requirement naming them (partialBlock).
func (c *compiler) runNodes(fs *fstep, m string, u *unitCtx, emit emitter) (string, error) {
	if n, omitted := c.vm20IndexRunNode(fs, m, u); omitted {
		return emit(n)
	}
	if blockStressRun(fs) && fs.memberContext == "" {
		return c.stressBlockNodes(fs, m, u, emit)
	}
	if len(fs.s.Run.AssumptionCells) > 0 && fs.cell == "" {
		return c.cellNodes(fs, m, u, emit) // one cell at a time (US3b)
	}
	id := nodeID(fs, m)
	ru := fs.s.Run
	if s, ok := strings.CutPrefix(m, "stress="); ok {
		if d := stressChange(fs, s); d != nil {
			_, why, err := c.stressChangeFile(fs, d)
			if err != nil {
				return "", err
			}
			if why != "" {
				// No shock for this member: its stress is not computed, on
				// the shock setting's own requirement (shared with the other
				// readers of the setting, as prepareMember's are).
				c.requireMemberSetting(fs, d.ShockSetting, fs.memberContext, why, id)
				c.affects(fs, []string{id})
				return emit(missingNode(id, why))
			}
		}
	}
	sens := c.sensitivityOf(fs, m)
	if sens != "" {
		if missing := StressTemplateRequirement(sens); missing != nil {
			what := missing.What
			c.requireInputRef(fs, "stress", strings.TrimSuffix(filepath.Base(sens), ".yaml"), fs.memberContext, what).File = missing.File
			c.affects(fs, []string{id})
			return emit(missingNode(id, what))
		}
		if missing := DeclaredStressRequirement(sens, fs.p.Stresses); missing != nil {
			c.requireInputRef(fs, missing.Kind, missing.Ref, fs.memberContext, missing.What).File = missing.File
			c.affects(fs, []string{id})
			return emit(missingNode(id, missing.What))
		}
		if _, err := c.model.Changes(sens, ""); err != nil {
			what := c.sensitivityFailure(fs, m, sens, err)
			if u == nil {
				c.req.Inputs = append(c.req.Inputs, MissingInput{Basis: fs.b.name, What: what + " (" + fs.id + ")", Kind: "stress", Ref: sens, Member: m, Nodes: []string{id}})
			}
			return emit(missingNode(id, what))
		}
	}
	runs, err := c.lcfRuns(fs, m, u, "")
	if err != nil {
		return "", err
	}
	hole := fs.hole // why the step's own nodes are not computed
	whats := []string{hole}
	// marks lists the step's own nodes in its requirements.
	marks := func(nid string) {
		if hole == "" || u != nil {
			return
		}
		for i := range c.req.Inputs {
			if x := &c.req.Inputs[i]; x.Basis == fs.b.name && slices.Contains(whats, x.What) {
				x.Nodes = append(x.Nodes, nid)
			}
		}
		c.markHoleNode(fs, nid)
	}
	// The LCF nodes in the runs' order; a coupled line's after its block's
	// solve, which reads the others.
	lcfIDs := make([]string, len(runs))
	keys := make([]string, len(runs))
	coupled := false
	// An elected subgroup's blocks are solved in their pools (sr_pool.go),
	// which emit their own runs.
	pooled := c.electedPools(fs, u)
	inPool := func(line string) bool {
		if b := c.model.Structure().BlockOf(line); b != nil {
			_, ok := pooled[b.Name]
			return ok
		}
		return false
	}
	for i, lr := range runs {
		if lr.coupled {
			coupled = true
			continue
		}
		if pooled != nil && inPool(lr.r.Line) {
			continue
		}
		lid, err := c.emitLCF(fs, lr, emit)
		if err != nil {
			return "", err
		}
		lcfIDs[i], keys[i] = lid, string(lr.key)
	}
	var setDeps []string
	if fs.set != nil {
		setDeps = []string{fs.set.node}
	}
	var st *projection.Structure
	var ov *assets.Overlay
	var list []*assets.Overlay // the overlays ov merges
	ovHash := "none"
	if ru.Solve != nil || coupled {
		if st = c.model.Structure(); st == nil {
			c.requireInput(fs, "the model has no structure: a solve is per block")
			return emit(missingNode(id, fs.missing))
		}
		// The overlays applied in order, merged (EB2b §1.1).
		list = nil
		loaded := true
		for _, p := range c.assetOverlaysOf(fs) {
			one, err := assets.LoadOverlay(p)
			if err != nil {
				// The solve cannot run; its LCF nodes still do, for the steps
				// sharing them.
				what := fmt.Sprintf("asset overlay %s does not load: %v", filepath.Base(p), err)
				if u == nil && !slices.ContainsFunc(c.req.Inputs, func(x MissingInput) bool { return x.Basis == fs.b.name && x.What == what }) {
					c.req.Inputs = append(c.req.Inputs, MissingInput{Basis: fs.b.name, What: what, Kind: "file", Ref: p, File: p, Source: "asset_overlay", Member: m, Nodes: []string{id}})
				}
				if hole == "" {
					hole = what
				}
				whats = append(whats, what)
				loaded = false
				continue
			}
			list = append(list, one)
		}
		if loaded && len(list) > 0 {
			ov = assets.MergeOverlays(list...)
			if fs.modeled != nil && fs.modeled.strategy != "" {
				// Another set of rules' reinvestment mix (US4: VM-20
				// 7.E.1.g's alternative investment strategy), over the
				// merged rules.
				alt, aerr := assets.LoadOverlay(fs.modeled.strategy)
				if aerr == nil {
					ov, aerr = ov.WithReinvestmentOf(alt)
				}
				if aerr != nil {
					what := fmt.Sprintf("the reinvestment strategy %s does not load: %v", filepath.Base(fs.modeled.strategy), aerr)
					if u == nil {
						c.requireInput(fs, what)
					}
					if hole == "" {
						hole = what
					}
					whats = append(whats, what)
					ov = nil
				}
			}
			if ov != nil {
				ovHash = ov.SHA256()
			}
		}
	}
	var stressHash string
	if coupled && sens != "" {
		if stressHash, err = fileHash(sens); err != nil {
			return "", err
		}
	}
	// The solves: one per block, the step's own (solve:) or, for a block
	// with a coupled line under the stress, the earned path's on the
	// segment as held.
	var solveIDs []string
	solveOf := map[string]rungraph.Node{} // block → its solve node (ID as emitted)
	// A collar with aggregate: subgroups solves each subgroup of two or
	// more blocks as one (US3a; VM-20 5.B.2); every other block alone.
	groupOf := c.subgroupsOf(fs)
	if g := c.unitGroupOf(fs, u, runs); g != nil {
		groupOf = g // an exclusion test group over several blocks, solved as one (US3b)
	}
	if pooled != nil {
		// The unit's blocks no elected subgroup lists, solved as one when
		// two or more; the others are in their subgroups' pools.
		groupOf = nil
		if g := c.unitGroupOf(fs, u, runs); g != nil {
			var rest reporting.BlockGroup
			for _, gb := range g {
				rest.Name = gb.Name
				rest.Blocks = slices.DeleteFunc(slices.Clone(gb.Blocks), func(b string) bool { _, ok := pooled[b]; return ok })
				break
			}
			if len(rest.Blocks) > 1 {
				groupOf = map[string]reporting.BlockGroup{}
				for _, b := range rest.Blocks {
					groupOf[b] = rest
				}
			}
		}
	}
	var subgroupIDs []string // each subgroup's solve and each other block's
	// assetsHead are a block's held holdings' parts of its solve's key.
	assetsHead := func(block string) []string {
		var head []string
		ids, _ := c.depsOne(fs, "block="+block, ru.Assets, "")
		for _, aid := range ids {
			target := aid
			if alias, ok := c.g.Aliases()[target]; ok {
				target = alias
			}
			for _, node := range c.g.Nodes() {
				if node.ID == target {
					head = append(head, "assets "+string(node.Key))
				}
			}
		}
		return head
	}
	scenarios := c.scenariosOf(fs)
	perScenario := fs.cell != "" && ru.Solve != nil
	// emitSolve emits block b's solve node sid for the step sfs over the
	// block's runs (bAll; bIDs, bRuns its lines' LCF nodes other than the
	// coupled ones, bKeys every run's key), with its asset notes nodes and,
	// in a subgroup, its own node; solveOf[solveKey] is the node as
	// emitted.
	emitSolve := func(b projection.Block, sid, solveKey string, sfs *fstep, bIDs []string, bRuns, bAll []lcfRun, bKeys []string, withCoupled bool) error {
		var extra []string
		if ru.Solve != nil {
			extra = c.deps(fs, m, unitName(u))
		}
		holes := c.linesHoles(bAll, sid)
		brun := c.choiceReads(fs, b.Name, u)
		brun.lcfIDs, brun.runs = bIDs, bRuns
		brun.coupledRefusals = coupledRefusals(bAll)
		deps := append(append(append(slices.Clone(bIDs), extra...), holes...), setDeps...)
		for _, r := range brun.reads() {
			if !slices.Contains(deps, r) {
				deps = append(deps, r)
			}
		}
		// The block's own downgrade share on the merged overlay (EB2b
		// §1.4), in the solve's key through the overlay's hash.
		bov, bHash, share, shareWhy := ov, ovHash, 1.0, ""
		if ov != nil {
			var given bool
			if share, given, shareWhy = c.downgradeShare(fs, b.Name); shareWhy == "" && given && ov.DefaultCostTables() {
				bov = ov.WithDowngradeShare(share)
				bHash = bov.SHA256()
			}
		}
		var n rungraph.Node
		var own *rungraph.Node // a subgrouped block's own node, reading n
		if lines := c.groupLines(fs, b, bAll, u); lines != nil {
			// An exclusion test group's part of the block (US3b).
			cp := *sfs
			cp.solveLines, sfs = lines, &cp
		} else if lines := c.leftOutLines(fs, b, bAll); lines != nil {
			// The block less the lines left out of the step's chapter
			// (UC1a): solved as if they were not in it.
			cp := *sfs
			cp.solveLines, sfs = lines, &cp
		}
		if why := c.partialBlock(fs, b, bAll); why != "" && sfs.solveLines == nil {
			// Never solved on part of the block, nor a coupled line
			// unfiltered under a filtered key.
			if u == nil {
				c.req.Inputs = append(c.req.Inputs, MissingInput{Basis: fs.b.name, What: why + " (" + fs.id + ")", Nodes: []string{sid}})
			}
			n = rungraph.Node{ID: sid, Deps: deps, Run: notComputed(sid, why)}
		} else if hole != "" {
			marks(sid)
			n = rungraph.Node{ID: sid, Deps: deps, Run: notComputed(sid, hole)}
		} else if shareWhy != "" {
			if u == nil {
				c.req.Inputs = append(c.req.Inputs, MissingInput{Basis: fs.b.name, What: shareWhy, Nodes: []string{sid}})
			}
			n = rungraph.Node{ID: sid, Deps: deps, Run: notComputed(sid, shareWhy)}
		} else {
			head := []string{heldText(bHash)}
			if ru.Solve != nil {
				head = []string{solveText(ru.Solve, bHash)}
				// The tolerance a run-off or sufficiency solve stops at
				// (PF3): the setting's value, not its name, is the key's.
				tol, given, err := runOffTolerance(fs, ru.Solve)
				if err != nil {
					return fmt.Errorf("%s:%d: step %s: %w", fs.s.File, fs.s.Line, fs.s.ID, err)
				}
				if given {
					head[0] += "\nsolve tolerance " + strconv.FormatFloat(tol, 'g', -1, 64)
				}
				if ru.Solve.Target == "collar" {
					// The earned-rate base floor moves the collar's answer.
					share, err := collarShare(fs)
					if err != nil {
						return fmt.Errorf("%s:%d: step %s: %w", fs.s.File, fs.s.Line, fs.s.ID, err)
					}
					head[0] += "\nsetting " + SettingCollarEarnedBaseShare + " " + strconv.FormatFloat(share, 'g', -1, 64)
					if k := c.upperKey(fs); k != "" {
						head[0] += "\n" + k
					}
					if k := c.pimrKey(fs, u); k != "" {
						head[0] += "\n" + k
					}
				}
			}
			if fs.set != nil {
				// The asset side reads the set's file, whatever lines read it.
				head = append(head, "scenario set "+string(fs.set.key))
			}
			if sfs.scenario != 0 {
				// An exclusion test's solve of one scenario (US3b).
				head = append(head, "scenario "+strconv.Itoa(sfs.scenario))
			}
			if g := fs.gateText(); g != "" {
				// A gated solve is never the ungated one's alias (as the
				// collector): its gate is its own dependency.
				head = append(head, "gate "+g)
			}
			stress := ""
			if withCoupled && sens != "" {
				// The base solve's key plus the stress's (VB01_12a).
				head = append(head, "stress "+stressHash)
				stress = sens
			}
			baseHead := slices.Clone(head)
			if ru.Assets != "" {
				head = append(head, assetsHead(b.Name)...)
			}
			inputs, assetsRead := c.assetInputs(b.Name, stress)
			head = append(head, inputs)
			var kept []string // the subgroup's blocks solved as one (subgroupNode)
			if g, grouped := groupOf[b.Name]; grouped {
				gid := nodeID(fs, "") + "/subgroup=" + g.Name
				if sfs.scenario != 0 {
					gid += "/scenario=" + strconv.Itoa(sfs.scenario) // an exclusion test's (US3b)
				}
				gn, k, why, err := c.subgroupNodeAt(sfs, gid, u, g, b.Name, brun, bKeys, baseHead, extra, setDeps, assetsHead, ov, stress, emit)
				if err != nil {
					return err
				}
				kept = k
				switch {
				case why != "":
					n = rungraph.Node{ID: sid, Deps: deps, Run: notComputed(sid, why)}
				case len(kept) > 1:
					n = gn
					g.Blocks = kept
					// On the step's gates too: a solve they turn off leaves
					// the block's own not needed, never without a value.
					own = &rungraph.Node{ID: sid, Deps: append([]string{gn.ID}, fs.gates...), Run: c.ownOfSubgroup(fs, g, b.Name, gn.ID)}
				}
			}
			if n.Run == nil {
				reads, complete := c.readKeys(deps, heldKeys(head), bIDs, holes, setDeps, fs.gates)
				key := hashText(append(append(head, bKeys...), reads...)...)
				if !assetsRead {
					key, complete = "", false
				}
				n = rungraph.Node{ID: sid, Key: key, Deps: deps, Run: c.solveRun(sfs, []solveBlockRun{brun}, extra, holes, bov, stress)}
				if key != "" {
					c.keyedSolve(key, complete)
				}
			}
		}
		if ru.Solve != nil && ru.Solve.Target == "run_off" || sfs.scenario != 0 {
			n.Keep = true
		}
		eid, err := emit(n)
		if err != nil {
			return err
		}
		n.ID = eid
		if ru.Assets != "" {
			filter, _ := c.runHoldingsFilter(fs, b.Name)
			if err := c.excludedAssetsNode(fs, sid, eid, b.Name, filter, emit); err != nil {
				return err
			}
		}
		if ov != nil && ru.Solve != nil {
			if err := c.overlayInformationNode(fs, sid, eid, b.Name, list, ov, share, emit); err != nil {
				return err
			}
		}
		solveOf[solveKey] = n
		if own != nil {
			// The block's member is its own node (its own reserve at the
			// subgroup's answer, US3a §3.3); <step>.subgroup reads the
			// subgroup's.
			oid, err := emit(*own)
			if err != nil {
				return err
			}
			c.subgroupRead[oid] = []string{eid}
			if !slices.Contains(subgroupIDs, eid) {
				subgroupIDs = append(subgroupIDs, eid)
			}
			eid = oid
		} else if ru.Solve != nil {
			subgroupIDs = append(subgroupIDs, eid)
		}
		if ru.Solve != nil {
			solveIDs = append(solveIDs, eid)
		}
		return nil
	}
	if st != nil {
		for _, b := range st.Blocks {
			if bm, ok := strings.CutPrefix(m, "block="); ok && bm != b.Name {
				continue
			}
			if g, ok := pooled[b.Name]; ok {
				if !slices.ContainsFunc(runs, func(lr lcfRun) bool { return slices.Contains(b.Lines, lr.r.Line) }) {
					continue
				}
				// The block's part of each of its subgroup's pools, one per
				// category its records in the unit are in (sr_pool.go).
				for _, cat := range u.all.categories(u, &b) {
					pid, parts, err := c.poolNode(fs, u, g, cat, hole, setDeps, ov, sens, emit)
					if err != nil {
						return "", err
					}
					at := slices.IndexFunc(parts, func(p poolPart) bool { return p.unit == u.name && p.block == b.Name })
					if at < 0 {
						continue
					}
					sid := strings.TrimPrefix(pid, nodeID(fs, ""))
					eid, err := emit(c.poolShareNode(fs, g.Name, pid, parts, at, id+sid+"/block="+b.Name, fs.gates))
					if err != nil {
						return "", err
					}
					solveIDs = append(solveIDs, eid)
				}
				continue
			}
			var bIDs, bKeys []string
			var bRuns, bAll []lcfRun
			withCoupled := false
			for i, lr := range runs {
				if !slices.Contains(b.Lines, lr.r.Line) {
					continue
				}
				bKeys, bAll = append(bKeys, string(lr.key)), append(bAll, lr)
				if lr.coupled {
					withCoupled = true
					continue
				}
				bIDs, bRuns = append(bIDs, lcfIDs[i]), append(bRuns, lr)
			}
			if len(bKeys) == 0 || ru.Solve == nil && !withCoupled {
				continue
			}
			sid := id
			switch {
			case ru.Solve == nil:
				sid = id + "/solve/block=" + b.Name
			case !strings.HasPrefix(m, "block=") && fs.memberContext == "":
				sid = id + "/block=" + b.Name
			}
			if perScenario {
				// An exclusion test's solves: one per scenario, each on its
				// own (US3b; VM-20 6.A.2.b.i's adjusted DR per scenario).
				for _, sc := range scenarios {
					sfs := *fs
					sfs.scenario = sc
					sIDs, sRuns, sAll, sKeys := onScenario(sc, bIDs, bRuns, bAll)
					if err := emitSolve(b, sid+"/scenario="+strconv.Itoa(sc), b.Name+"#"+strconv.Itoa(sc), &sfs, sIDs, sRuns, sAll, sKeys, withCoupled); err != nil {
						return "", err
					}
				}
				continue
			}
			if err := emitSolve(b, sid, b.Name, fs, bIDs, bRuns, bAll, bKeys, withCoupled); err != nil {
				return "", err
			}
		}
	}
	// The coupled lines' nodes, each over its block's solve.
	emitted := map[string]bool{}
	for i, lr := range runs {
		if !lr.coupled || pooled != nil && inPool(lr.r.Line) {
			continue // a pooled block's coupled lines are its pool's
		}
		var lid string
		var key store.Hash
		solveKey, scs := "", scenarios
		if b := st.BlockOf(lr.r.Line); b != nil {
			solveKey = b.Name
			if perScenario {
				sc := lr.r.Scenario
				if sc == 0 && len(scenarios) > 0 {
					sc = scenarios[0]
				}
				solveKey, scs = b.Name+"#"+strconv.Itoa(sc), []int{sc}
			}
		}
		if solveKey != "" && solveOf[solveKey].ID != "" {
			lid, key, err = c.coupledLCF(lr, solveOf[solveKey], scs, emitted, emit)
		} else {
			what := "line " + lr.r.Line + " reads the asset pool's earned rate and is in no block: under a stress its value is its block's solve"
			c.requireEngine(fs, what, lr.id)
			n := missingNode(lr.id, what)
			n.Key = hashText("not computed", string(lr.key), lr.id)
			key = n.Key
			lid, err = emit(n)
		}
		if err != nil {
			return "", err
		}
		lcfIDs[i], keys[i] = lid, string(key)
	}
	if ru.Solve == nil {
		holes := c.linesHoles(runs, id)
		ids := append(append(append(slices.Clone(lcfIDs), c.deps(fs, m, unitName(u))...), holes...), setDeps...)
		if hole != "" {
			marks(id)
			return emit(rungraph.Node{ID: id, Deps: ids, Keep: keepForRequirements, Run: notComputed(id, hole)})
		}
		head := []string{"run"}
		if g := fs.gateText(); g != "" {
			// A gated collector is never the ungated one's alias: its gate
			// is its own dependency (the LCF nodes are still shared).
			head = append(head, "gate "+g)
		}
		key := hashText(append(head, keys...)...)
		if len(holes) == 0 && !c.built && !coupled {
			stored := make([]runner.LineRun, 0, len(runs))
			for _, lr := range runs {
				stored = append(stored, lr.r)
			}
			c.runByKey[key] = stored
		}
		return emit(rungraph.Node{ID: id, Key: key, Deps: ids, Keep: keepForRequirements, Run: func(_ context.Context, in rungraph.Inputs) (rungraph.Output, error) {
			if r := collect(in, holes); r.NotComputed != "" {
				return r, nil
			}
			out := &Result{Lines: map[string][]*runner.LineValue{}}
			for _, d := range lcfIDs {
				r, why := result(in[d])
				if why != "" {
					return &Result{NotComputed: why}, nil
				}
				out.Lines[r.Line.Line] = append(out.Lines[r.Line.Line], r.Line)
			}
			return out, nil
		}})
	}
	if (strings.HasPrefix(m, "block=") || fs.memberContext != "") && len(solveIDs) == 1 {
		return solveIDs[0], nil
	}
	if len(groupOf) > 0 {
		c.subgroupRead[id] = subgroupIDs
	}
	if fs.cell != "" {
		// A cell's solves: each block's, a group's over several blocks
		// once (its blocks' own nodes carry no scenario reserve).
		return emit(rungraph.Node{ID: id, Deps: subgroupIDs, Run: func(_ context.Context, in rungraph.Inputs) (rungraph.Output, error) {
			return collectReserves(in, subgroupIDs), nil
		}})
	}
	return emit(rungraph.Node{ID: id, Deps: solveIDs, Run: func(_ context.Context, in rungraph.Inputs) (rungraph.Output, error) {
		return collect(in, solveIDs), nil
	}})
}

// SettingCollarEarnedBaseShare is the registered setting the collar's
// earned-rate base floor reads (assets.Collar.EarnedBaseShare).
const SettingCollarEarnedBaseShare = "collar_earned_base_share"

// coupledRefusals takes the existing LCF filters, one per coupled line
// for which the solve projects the remaining records on each scenario.
func coupledRefusals(runs []lcfRun) map[string]runner.LineRun {
	var out map[string]runner.LineRun
	for _, lr := range runs {
		if lr.coupled && lr.refusalFilter {
			if out == nil {
				out = map[string]runner.LineRun{}
			}
			out[lr.r.Line] = lr.r
		}
	}
	return out
}

// partialBlock is why block b's solve cannot be computed over the step's
// runs of it (all, the runs of b's lines), "" when it can: a solve sums
// the whole block, so a scope keeping some of its lines leaves it not
// computed, and a coupled line is projected by the solve on all its
// records, so a record filter on one (an issue-date or field scope, a
// unit) does too (VB01_12a). Refused records are omitted from the
// otherwise unfiltered statutory line on every pass of the solve.
func (c *compiler) partialBlock(fs *fstep, b projection.Block, all []lcfRun) string {
	kept := map[string]bool{}
	var filtered []string
	for _, lr := range all {
		kept[lr.r.Line] = true
		if lr.coupled && lr.r.Filter != nil && !lr.refusalFilter && !slices.Contains(filtered, lr.r.Line) {
			filtered = append(filtered, lr.r.Line)
		}
	}
	var dropped []string
	for _, l := range c.model.Lines() {
		// A line left out of the step's chapter (its reserve method
		// refuses it, UC1a) is valued as if it were not in the block.
		if slices.Contains(b.Lines, l.Name) && !kept[l.Name] && !c.leftOutOf(fs, l.Name) {
			dropped = append(dropped, l.Name)
		}
	}
	switch {
	case len(dropped) > 0:
		return fmt.Sprintf("block %s is solved whole, and the step's scope keeps only some of its lines (drops %s)", b.Name, strings.Join(dropped, ", "))
	case len(filtered) > 0:
		return fmt.Sprintf("block %s's solve projects %s (reading the asset pool's earned rate) on every record, and the step's scope filters its records", b.Name, strings.Join(filtered, ", "))
	}
	return ""
}

// assetInputs is a block solve's key part for the files its segment is
// loaded from, under stress ("" for none): the assumptions, strategy and
// tables behind the holdings, which the holdings snapshot does not name
// (runner.Model.AssetInputsKey), worked out once a compile. ok is false for
// a segment that does not load: its solve has no key, so no stored result
// answers it, and running it says why.
func (c *compiler) assetInputs(block, stress string) (part string, ok bool) {
	at := [2]string{block, stress}
	if part, ok = c.assetKeys[at]; !ok {
		if key, err := c.model.AssetInputsKey(block, stress); err == nil {
			part = "asset_inputs " + key
		}
		if c.assetKeys == nil {
			c.assetKeys = map[[2]string]string{}
		}
		c.assetKeys[at] = part
	}
	return part, part != ""
}

// heldText is the key text of a block solve of no starting assets: the
// segment as held, the coupled lines' earned path settled on it
// (VB01_12a), with the asset overlay's hash.
func heldText(overlay string) string {
	return "solve none: the segment as held, the earned path settled\nasset_overlay " + overlay
}

// coupledLCF is a coupled line's node (lcfRun.coupled): its value in its
// scenario from the final pass of its block's solve, under the step's
// stress if any (runner.SolveOutcome.Lines). Its ID is the line's LCF ID plus the
// solve's key (its ID's hash for a solve not computed, which has none), so
// the same stressed line under two solves (a step's run_off, another's
// none) is two nodes; its key is the solve's key and the line's, none
// under a solve with none. A line reading no scenario (scenario 0) takes
// the first scenario's value.
func (c *compiler) coupledLCF(lr lcfRun, solve rungraph.Node, scenarios []int, emitted map[string]bool, emit emitter) (string, store.Hash, error) {
	var key store.Hash
	tag := hashText("solve node", solve.ID)
	if solve.Key != "" {
		key, tag = hashText("solved line", string(solve.Key), string(lr.key)), solve.Key
	}
	id := lr.id + "/solved=" + string(tag)[:12]
	if key == "" {
		// A line reading no scenario is one run per scenario, each this node:
		// keyless, it is emitted once. The step's own calls share emitted, so
		// it holds in a unit's expansion, whose nodes the graph has not got yet.
		if emitted[id] {
			return id, key, nil
		}
		emitted[id] = true
	}
	idx := 0
	if sc := lr.r.Scenario; sc != 0 {
		idx = slices.Index(scenarios, sc)
	}
	line, sc, sid := lr.r.Line, lr.r.Scenario, solve.ID
	eid, err := emit(rungraph.Node{ID: id, Key: key, Deps: []string{sid}, Keep: keepForRequirements, Run: func(_ context.Context, in rungraph.Inputs) (rungraph.Output, error) {
		r, why := result(in[sid])
		if why != "" {
			return &Result{NotComputed: why}, nil
		}
		if r == nil {
			return rungraph.NotNeededOutput{}, nil
		}
		if r.Solve == nil || idx < 0 || idx >= len(r.Solve.Lines) || r.Solve.Lines[idx][line] == nil {
			return &Result{NotComputed: fmt.Sprintf("not computed: the block solve gave no value for line %s in scenario %d", line, sc)}, nil
		}
		v := *r.Solve.Lines[idx][line]
		v.Key = key
		return &Result{Line: &v, Scenarios: []int{sc}}, nil
	}})
	return eid, key, err
}

// collarArgs is why a collar solve cannot be computed from the plan's
// args, "" when it can: a width, or starting assets (its two ends or a
// stated amount, US3a), and a value of book (the default) or market. The
// discount and the other choices are solveChoices'.
func collarArgs(sv *plan.Solve) string {
	_, width := yamlx.YAMLNumber(sv.Args["width"])
	if _, starting := sv.Args[plan.SolveStartingAssets]; !width && !starting {
		return "a collar needs width: <number> in the plan's solve args"
	}
	if _, why := collarBasis(sv); why != "" {
		return why
	}
	return ""
}

// targetStatistics are the statistics each solve target takes over its
// scenarios (setTarget; the loader's closed list is wider): run_off always
// takes the max, a sufficiency the max or a CTE, a collar a CTE.
var targetStatistics = map[string][]string{
	"run_off":     {assets.StatisticMax},
	"sufficiency": {assets.StatisticMax, assets.StatisticCTE},
	"collar":      {assets.StatisticCTE},
}

// statisticFits is why a solve's statistic is not one its target takes, ""
// when it is (or none is given): a statistic is never silently ignored or
// replaced (VB01_13b).
func statisticFits(sv *plan.Solve) string {
	ok, known := targetStatistics[sv.Target]
	if sv.Statistic == "" || !known || slices.Contains(ok, sv.Statistic) {
		return ""
	}
	return fmt.Sprintf("statistic: %s on %s (a %s solve takes %s)", sv.Statistic, sv.Target, sv.Target, strings.Join(ok, " or "))
}

// collarBasis is the collar's value basis from the plan's solve args
// (value: book, the default, or market), or why it is not one.
func collarBasis(sv *plan.Solve) (string, string) {
	v, ok := sv.Args["value"]
	if !ok {
		return assets.ValueBook, ""
	}
	if s, _ := v.(string); s == assets.ValueBook || s == assets.ValueMarket {
		return s, ""
	}
	return "", fmt.Sprintf("a collar's value is %s (statement value, the default) or %s, not %v", assets.ValueBook, assets.ValueMarket, v)
}

// collarShare is the step's collar_earned_base_share: the setting's value,
// else the registered default.
func collarShare(fs *fstep) (float64, error) {
	v, ok := fs.settings[SettingCollarEarnedBaseShare]
	if !ok {
		d, reg := fs.p.RegisteredSetting(SettingCollarEarnedBaseShare)
		if !reg {
			return assets.CollarEarnedBaseShareDefault, nil
		}
		v = d.Default
	}
	x, ok := yamlx.YAMLNumber(v)
	if !ok {
		return 0, fmt.Errorf("setting %s: %v is not a number", SettingCollarEarnedBaseShare, v)
	}
	return x, nil
}

func unitName(u *unitCtx) string {
	if u == nil {
		return ""
	}
	return u.name
}

// solveText is the solve's part of its node's key: target, statistic, args
// and the asset overlay's hash. Never in an LCF key.
func solveText(s *plan.Solve, overlay string) string {
	recovery, why := solveRecovery(s)
	keys := make([]string, 0, len(s.Args))
	for k := range s.Args {
		if k == "earned_recovery" && why == "" && recovery == runner.EarnedRecoveryNone {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var args []string
	for _, k := range keys {
		args = append(args, fmt.Sprintf("%s=%v", k, s.Args[k]))
	}
	identity := ""
	if why != "" {
		identity = "\nearned_recovery invalid: " + why
	} else if recovery != runner.EarnedRecoveryNone {
		identity = "\nearned_recovery " + runner.RecoveryIdentity(recovery)
	}
	return fmt.Sprintf("solve %s statistic %s %s args %s%s\nasset_overlay %s", s.Target, s.Statistic, strconv.FormatFloat(s.StatisticValue, 'g', -1, 64), strings.Join(args, ","), identity, overlay)
}

// solveBlockRun is one block of a solve node: the block, its lines' LCF
// nodes and their runs (in the same order).
type solveBlockRun struct {
	block           string
	lcfIDs          []string
	runs            []lcfRun
	coupledRefusals map[string]runner.LineRun
	// The block's reads for the solve's choices (US3a): its nodes of the
	// stated starting assets' and the floor's steps, and its asset split
	// node with the chapter's share scalar's name ("" when not split).
	amountIDs, floorIDs []string
	upperIDs            []string // the collar's upper_at_least step's (OT1a)
	shareID, shareName  string
	// lines are the block's lines the solve is over (a pool's part of
	// the block, groupLines), nil for every line; records its records the
	// collar's upper end reads (line → record), nil for every record of
	// the upper step's nodes.
	lines   []string
	records map[string]map[string]bool
	// pimr is the block's read of the collar's allocated PIMR
	// (pimr_collar.go).
	pimr pimrRead
}

// blockLines are each block's lines a solve is over (SolveBlocksOn), nil
// when every block is solved on every line.
func blockLines(blocks []solveBlockRun) [][]string {
	if !slices.ContainsFunc(blocks, func(b solveBlockRun) bool { return b.lines != nil }) {
		return nil
	}
	out := make([][]string, len(blocks))
	for i, b := range blocks {
		out[i] = b.lines
	}
	return out
}

// solveRun solves the blocks at run time, under one scale (one block: the
// block's solve): the target from the plan's solve (a sufficiency's held
// amount from its reads when no held arg is given).
//
// stress is the stress file the blocks are solved under, "" for none: with
// a coupled line under it the solve is the stressed block solve (VB01_12a).
// With no solve: the solve finds no starting assets (the segment as held).
// A solve that does not settle is not computed with its reason ("not
// settled: …"), on the base as under a stress.
func (c *compiler) solveRun(fs *fstep, blocks []solveBlockRun, extra, holes []string, ov *assets.Overlay, stress string) func(context.Context, rungraph.Inputs) (rungraph.Output, error) {
	sv, model, scenarios := fs.s.Run.Solve, c.model, c.scenariosOf(fs)
	interest := ""
	var index runner.ScenarioIndex
	if fs.set != nil {
		interest, index = fs.set.layout, fs.set.index
	}
	if fs.scenario != 0 {
		scenarios = []int{fs.scenario} // an exclusion test's scenario on its own (US3b)
	}
	name := fs.id
	names := make([]string, len(blocks))
	filters := make([]*assets.HoldingsFilter, len(blocks))
	filterWhys := make([]string, len(blocks))
	assetDeps := make([][]string, len(blocks))
	var coupledFilters map[string]runner.LineRun
	for i, b := range blocks {
		if len(b.coupledRefusals) > 0 {
			if coupledFilters == nil {
				coupledFilters = map[string]runner.LineRun{}
			}
			maps.Copy(coupledFilters, b.coupledRefusals)
		}
		names[i] = b.block
		filters[i], filterWhys[i] = c.runHoldingsFilter(fs, b.block)
		if sv != nil && fs.s.Run.Assets != "" {
			c.recordHeldSource(fs.b.name, b.block, filters[i], filterWhys[i])
		}
		assetDeps[i], _ = c.depsOne(fs, "block="+b.block, fs.s.Run.Assets, "")
	}
	block := strings.Join(names, ", ")
	// Across several blocks (a subgroup) the solve's scalar is its
	// entity's: the subgroup lies within one entity (US2b §4).
	level, owner := runner.LevelBlock, block
	if len(blocks) > 1 {
		level, owner = runner.LevelEntity, c.entityOf(blocks[0].block)
	}
	mc := fs.modeled
	share, shareErr := collarShare(fs)
	tol, _, tolErr := runOffTolerance(fs, sv) // checked at compile time, in the solve's key
	// The NPR the collar's upper end reads is the step's (before
	// reinsurance under reinsurance: gross); the blocks are solved before
	// reinsurance only where their lines' runs are (grossRun).
	gross := fs.s.Run.Reinsurance == "gross"
	solveGross := slices.ContainsFunc(blocks, func(b solveBlockRun) bool {
		return slices.ContainsFunc(b.runs, func(r lcfRun) bool { return r.r.Gross })
	})
	// A failure in the held base can invalidate the block itself. A
	// failed scenario or sensitivity leaves its own graph node open.
	baseHeld := c.prefix == "" && sv == nil && fs.set == nil && fs.cell == "" && fs.scenario == 0 && stress == "" && !gross
	recovery, recoveryWhy := solveRecovery(sv)
	return func(ctx context.Context, in rungraph.Inputs) (rungraph.Output, error) {
		if recoveryWhy != "" {
			return &Result{NotComputed: "not computed: " + recoveryWhy}, nil
		}
		if r := collect(in, holes); r.NotComputed != "" {
			return r, nil
		}
		if fs.s.Run.Assets != "" {
			for i := range blocks {
				if len(assetDeps[i]) == 0 {
					return &Result{NotComputed: "holdings snapshot is unavailable"}, nil
				}
				if r := collect(in, assetDeps[i]); r.NotComputed != "" {
					return r, nil
				}
			}
		}

		for _, why := range filterWhys {
			if why != "" {
				return &Result{NotComputed: why}, nil
			}
		}
		var target assets.SetTarget // nil: no starting assets solved (the segment as held)
		if sv != nil {
			var nc *Result
			if sv.Target == "collar" && shareErr != nil {
				return nil, shareErr
			}
			if tolErr != nil {
				return nil, tolErr
			}
			var amount, floor, upper *float64
			pimr := 0.0
			if mc != nil {
				var amountIDs, floorIDs, upperIDs []string
				var kept map[string]map[string]bool // a pool's records (sr_pool.go)
				for _, b := range blocks {
					amountIDs, floorIDs = append(amountIDs, b.amountIDs...), append(floorIDs, b.floorIDs...)
					upperIDs = append(upperIDs, b.upperIDs...)
					for line, ids := range b.records {
						if kept == nil {
							kept = map[string]map[string]bool{}
						}
						if kept[line] == nil {
							kept[line] = map[string]bool{}
						}
						maps.Copy(kept[line], ids)
					}
				}
				var why string
				if amount, why = mc.amount.value(in, amountIDs); why != "" {
					return &Result{NotComputed: why}, nil
				}
				if floor, why = mc.floor.value(in, floorIDs); why != "" {
					return &Result{NotComputed: why}, nil
				}
				if upper, why = mc.upper.upperValueOf(in, upperIDs, gross, kept); why != "" {
					return &Result{NotComputed: why}, nil
				}
				if pimr, why = allocatedPIMR(in, blocks, gross); why != "" {
					return &Result{NotComputed: why}, nil
				}
			}
			if target, nc = setTarget(sv, scenarios, in, extra, share, tol, mc, amount, floor, upper, pimr); nc != nil {
				return nc, nil
			}
		}
		shares, why := splitShares(in, blocks)
		if why != "" {
			return &Result{NotComputed: why}, nil
		}
		bss := make([]runner.BlockSolve, len(blocks))
		for bi, b := range blocks {
			// Each scenario's line values, by line.
			byScen := map[int]map[string]*runner.LineValue{}
			for i, d := range b.lcfIDs {
				r, why := result(in[d])
				if why != "" {
					return &Result{NotComputed: why}, nil
				}
				sc := b.runs[i].r.Scenario
				for _, s := range scenarios {
					if sc == 0 || sc == s {
						if byScen[s] == nil {
							byScen[s] = map[string]*runner.LineValue{}
						}
						byScen[s][b.runs[i].r.Line] = r.Line
					}
				}
			}
			bs := runner.BlockSolve{Block: b.block, Scenarios: scenarios, Target: target, Overlay: ov, Interest: interest, Index: index, Sensitivity: stress, Gross: solveGross, Recovery: recovery, HoldingsFilter: filters[bi],
				PVBenefits: fs.cell != ""}
			for _, s := range scenarios {
				bs.Results = append(bs.Results, byScen[s])
			}
			bss[bi] = bs
		}
		var out runner.SolveOutcome
		var err error
		switch {
		case coupledFilters != nil:
			var lines [][]string
			if fs.solveLines != nil {
				lines = [][]string{fs.solveLines}
			} else {
				lines = blockLines(blocks)
			}
			out, err = model.SolveBlocksWithRefusals(ctx, bss, shares, lines, coupledFilters)
		case fs.solveLines != nil:
			// An exclusion test group's lines of its block (US3b), from the
			// block's split share when split.
			out, err = solveBlocksOnHook(ctx, model, bss, shares, [][]string{fs.solveLines})
		case blockLines(blocks) != nil:
			// A pool's part of each block (sr_pool.go).
			out, err = solveBlocksOnHook(ctx, model, bss, shares, blockLines(blocks))
		case len(bss) == 1 && shares == nil:
			out, err = solveBlockHook(ctx, model, bss[0])
		default:
			out, err = solveBlocksHook(ctx, model, bss, shares)
		}
		if err != nil {
			if baseHeld {
				recordFailedSolve(model, blocks, err)
			}
			return nil, err
		}
		var recoveredReadback *SolverReadback
		if out.Recovery != nil {
			recoveredReadback = &SolverReadback{Iterations: out.Iterations, Passes: out.Passes, CoupledProjections: out.Reprojected, Recovery: actualRecoveryReadback(out.Recovery)}
		}
		if !out.Settled {
			if stress != "" {
				return &Result{NotComputed: fmt.Sprintf("not settled: block %s under stress %s: %s", block, filepath.Base(stress), out.Reason), SolverReadback: recoveredReadback}, nil
			}
			return &Result{NotComputed: fmt.Sprintf("not settled: block %s: %s", block, out.Reason), SolverReadback: recoveredReadback}, nil
		}
		// The solve's notes are its own computation's, keyed with it.
		res := &Result{Solve: &out, SolverReadback: recoveredReadback, NotesPortable: true}
		if res.SolverReadback == nil {
			res.SolverReadback = &SolverReadback{Iterations: out.Iterations, Passes: out.Passes, CoupledProjections: out.Reprojected}
		}
		if binding := out.Binding.Scenario; binding >= 0 && binding < len(out.Scenarios) {
			scenario := out.Scenarios[binding]
			res.SolverReadback.Binding = &scenario
		}
		if sv != nil && sv.Target == "run_off" {
			if out.Reason != "" {
				res.Notes = append(res.Notes, out.Reason)
			}
			if actual, why := actualPathTiming(sv.Args); why != "" {
				unavailablePath(res, "the solve "+why)
			} else if actual {
				setSolveMonthlyPath(res, out, "block="+block)
			} else {
				res.Path = solveBELPath(out)
			}
		}
		if fs.set != nil && fs.scenario != 0 {
			if k := fs.scenario - 1; k >= 0 && k < len(fs.set.names) {
				res.ScenarioNames = []string{fs.set.names[k]}
			}
		} else if fs.set != nil {
			res.ScenarioNames = slices.Clone(fs.set.names)
			if binding := out.Binding.Scenario; binding >= 0 && binding < len(fs.set.names) {
				res.Notes = append(res.Notes, fmt.Sprintf("binding scenario %d: %s", fs.set.scenarios[binding], fs.set.names[binding]))
			}
		}
		if sv == nil {
			return res, nil // no scalar of its own: its coupled lines' values are read
		}
		res.Scalars = []runner.Scalar{{Name: name, Level: level, Owner: owner, Value: solveValue(target, out.SetResult)}}
		if mc != nil && mc.keep {
			res.ScenarioScalars = keptScenarios(name, level, owner, out.Scenarios, out.ScenarioReserves, out.PerScenario)
		}
		if len(blocks) > 1 {
			res.Notes = append(res.Notes, fmt.Sprintf("subgroup of blocks %s, solved as one (VM-20 5.B.2)", block))
		}
		if fs.cell != "" {
			cellReserve(res, fs, block, out)
		}
		if h, ok := heldOf(sv.Target, out); ok && len(blocks) == 1 {
			res.Held = map[string]float64{block: h}
		}
		return res, nil
	}
}

// solveBlockHook is the block solve a solve node runs (runner.Model's
// SolveBlock); tests replace it to give the node a solve result without an
// asset segment in the fixture.
var solveBlockHook = func(ctx context.Context, m *runner.Model, bs runner.BlockSolve) (runner.SolveOutcome, error) {
	return m.SolveBlock(ctx, bs)
}

// solveBlocksHook is the solve across several blocks (a subgroup, or a
// block from its asset split share) a solve node runs (runner.Model's
// SolveBlocks); tests replace it as solveBlockHook.
var solveBlocksHook = func(ctx context.Context, m *runner.Model, bss []runner.BlockSolve, shares []float64) (runner.SolveOutcome, error) {
	return m.SolveBlocks(ctx, bss, shares)
}

// solveBlocksOnHook is the solve over some of the blocks' lines
// (runner.Model's SolveBlocksOn: an exclusion test group's, groupLines);
// tests replace it as solveBlockHook.
var solveBlocksOnHook = func(ctx context.Context, m *runner.Model, bss []runner.BlockSolve, shares []float64, lines [][]string) (runner.SolveOutcome, error) {
	return m.SolveBlocksOn(ctx, bss, shares, lines)
}

// solveValue is a solve step's one scalar: a collar's reserve R on its
// value basis (SetResult.Reserve, VB01_12d), every other target's starting
// assets. The starting assets on the collar's basis (StartValue) and at
// market (StartMarketValue) stay on the result's Solve, not as scalars:
// a reader of the step reads every scalar of its result as its value.
func solveValue(t assets.SetTarget, r assets.SetResult) float64 {
	if _, ok := t.(*assets.Collar); ok {
		return r.Reserve
	}
	return r.StartMarketValue
}

// setTarget is the plan's solve as a set target over scenarios; a result
// (not computed) when it cannot be built: a sufficiency's held amount not
// computed, a target not available. tol is a run-off or sufficiency solve's
// tolerance (runOffTolerance; 0 the solve's own half a cent).
func setTarget(sv *plan.Solve, scenarios []int, in rungraph.Inputs, extra []string, share, tol float64, mc *modeled, amount, floor, upper *float64, pimr float64) (assets.SetTarget, *Result) {
	stat := assets.Statistic{Kind: assets.StatisticNone}
	if sv.Statistic != "" {
		stat = assets.Statistic{Kind: sv.Statistic, Level: sv.StatisticValue}
	} else if len(scenarios) > 1 {
		stat.Kind = assets.StatisticMax
	}
	var target assets.SetTarget
	switch sv.Target {
	case "run_off":
		target = assets.RunOffSet{Tolerance: tol}
	case "sufficiency":
		held, ok := yamlx.YAMLNumber(sv.Args["held"])
		if !ok {
			var why string
			held, why = sumOf(in, extra)
			if why != "" {
				return nil, &Result{NotComputed: why}
			}
		}
		target = assets.Sufficiency{Held: held, Statistic: stat, Tolerance: tol}
	case "collar":
		w, _ := yamlx.YAMLNumber(sv.Args["width"]) // checked at compile time (collarArgs)
		basis, _ := collarBasis(sv)                // checked at compile time (collarArgs)
		col := &assets.Collar{Width: w, Statistic: stat, Discount: assets.Discount{Kind: assets.DiscountEarnedRate}, Basis: basis, EarnedBaseShare: share}
		collarWithChoices(col, mc, amount, floor, upper) // the plan's choices (US3a, OT1a)
		col.PIMR = pimr                                  // the allocated PIMR (pimr_collar.go)
		target = col
	default:
		return nil, &Result{NotComputed: "not computed: solve target " + sv.Target + " is not available"}
	}
	return target, nil
}

// result reads a dependency's output: the Result, or why it is not there.
func result(o rungraph.Output) (*Result, string) {
	switch r := o.(type) {
	case *Result:
		if r.NotComputed != "" {
			return nil, r.NotComputed
		}
		return r, ""
	case rungraph.NotNeededOutput:
		return nil, ""
	}
	return nil, "not computed: an input has no result"
}

// collect is the scalars of ids' results; not computed when one is not.
func collect(in rungraph.Inputs, ids []string) *Result {
	out := &Result{}
	for _, d := range resolveIDs(in, ids) {
		if _, ok := in[d].(rungraph.NotNeededOutput); ok {
			continue
		}
		r, why := result(in[d])
		if why != "" {
			return &Result{NotComputed: why}
		}
		out.Scalars = append(out.Scalars, r.Scalars...)
		for k, v := range r.Held {
			if out.Held == nil {
				out.Held = map[string]float64{}
			}
			out.Held[k] = v
		}
	}
	return out
}

func sumOf(in rungraph.Inputs, ids []string) (float64, string) {
	r := collect(in, ids)
	if r.NotComputed != "" {
		return 0, r.NotComputed
	}
	if len(r.Scalars) == 0 {
		return 0, "not computed: no scalar to read"
	}
	sum := 0.0
	for _, s := range r.Scalars {
		sum += s.Value
	}
	return sum, ""
}

// derivedNode: a built-in over its reads.
func (c *compiler) derivedNode(fs *fstep, m string, u *unitCtx, emit emitter) (string, error) {
	id := nodeID(fs, m)
	unit := unitName(u)
	de := fs.s.Derived
	groups := make([][]string, 0, len(fs.s.Of))
	for _, r := range fs.s.Of {
		ids, _ := c.depsOne(fs, m, r, unit)
		groups = append(groups, ids)
	}
	deps := c.deps(fs, m, unit)
	name := fs.id
	switch de.Fn {
	case "select_max":
		return c.selectMaxNode(fs, m, u, emit)
	case "cost_of_capital":
		return c.costOfCapitalNode(fs, m, u, emit)
	case "difference", "ratio":
		if len(groups) != 2 {
			c.requireInput(fs, de.Fn+" reads two steps (of: [a, b])")
			return emit(missingNode(id, fs.missing))
		}
		rawFloor, hasFloor := de.Args["floor"]
		floor, floorValid := c.number(fs, rawFloor)
		if hasFloor && !floorValid {
			ref := argumentSetting(c, fs, "floor")
			c.requireInputRef(fs, "setting", ref, m, "difference: floor "+ref+" is not a number (a setting that is not set?): not computed")
			return emit(missingNode(id, fs.missing))
		}
		fn := de.Fn
		level, owner := runner.LevelEntity, m
		if fn == "difference" && hasFloor {
			level, owner = MemberOwner(m)
		}
		return emit(rungraph.Node{ID: id, Deps: deps, Run: func(_ context.Context, in rungraph.Inputs) (rungraph.Output, error) {
			a, why := sumOf(in, groups[0])
			if why == "" {
				var b float64
				b, why = sumOf(in, groups[1])
				if why == "" {
					v := a - b
					if fn == "difference" && hasFloor {
						v = max(v, floor)
					}
					if fn == "ratio" {
						if b == 0 {
							return &Result{NotComputed: "not computed: ratio over zero"}, nil
						}
						v = a / b
					}
					return &Result{Scalars: []runner.Scalar{{Name: name, Level: level, Owner: owner, Value: v}}}, nil
				}
			}
			return &Result{NotComputed: why}, nil
		}})
	case "gate":
		op, _ := de.Args["op"].(string)
		than, ok := yamlx.YAMLNumber(de.Args["than"])
		if !ok || !slices.Contains([]string{">", ">=", "<", "<=", "=="}, op) {
			c.requireInput(fs, "gate needs op: (>, >=, <, <=, ==) and than: <number>")
			return emit(missingNode(id, fs.missing))
		}
		return emit(rungraph.Node{ID: id, Deps: deps, Run: func(_ context.Context, in rungraph.Inputs) (rungraph.Output, error) {
			var ids []string
			for _, g := range groups {
				ids = append(ids, g...)
			}
			v, why := sumOf(in, ids)
			if why != "" {
				return &Result{NotComputed: why}, nil
			}
			b := compare(v, op, than)
			return &Result{Bool: &b}, nil
		}})
	case "ifrs17_fcf":
		return c.ifrs17FCFNode(fs, m, u, id, groups, deps, emit)
	case "ifrs17_ra":
		if held, _ := de.Args["held"].(bool); held {
			return c.ifrs17HeldRANode(fs, m, u, id, deps, emit)
		}
		return c.ifrs17RANode(fs, m, u, id, deps, emit)
	case IFRS17CededFn:
		return c.ifrs17CededNode(fs, id, groups, deps, emit)
	case "ifrs17_ra_ratio":
		return c.ifrs17RALineNode(fs, id, groups, deps, emit, raRatio)
	case "ifrs17_ra_amount":
		return c.ifrs17RALineNode(fs, id, groups, deps, emit, raAmount)
	case "pv_at_curve":
		curve, _ := de.Args["curve"].(string)
		spots, why := c.curve(fs, curve)
		if why != "" {
			c.requireCurveInput(fs, curve, why)
			return emit(missingNode(id, fs.missing))
		}
		if len(groups) == 0 {
			c.requireInput(fs, "pv_at_curve reads a run (of: [step])")
			return emit(missingNode(id, fs.missing))
		}
		spread := 0.0
		if raw, set := de.Args["spread"]; set {
			var ok bool
			if spread, ok = c.number(fs, raw); !ok {
				c.requireInput(fs, fmt.Sprintf("pv_at_curve: spread %v is not a number (a setting that is not set?)", raw))
				return emit(missingNode(id, fs.missing))
			}
		}
		actualTiming, timingWhy := actualPathTiming(de.Args)
		timing := ""
		if actualTiming {
			timing = "actual"
		}
		if timingWhy != "" {
			c.requireInput(fs, "pv_at_curve: "+timingWhy)
			return emit(missingNode(id, fs.missing))
		}
		cashflowSign := 1.0
		if raw, specified := de.Args["cashflow_sign"]; specified {
			var ok bool
			cashflowSign, ok = c.number(fs, raw)
			if !ok || (cashflowSign != 1 && cashflowSign != -1) {
				c.requireInput(fs, "pv_at_curve: cashflow_sign must be 1 or -1")
				return emit(missingNode(id, fs.missing))
			}
		}
		level, owner := MemberOwner(m)
		curveKey, _ := json.Marshal(struct {
			Spots        []float64
			Spread       float64
			CashflowSign float64
			Timing       string
		}{spots, spread, cashflowSign, timing})
		pathKey := hashText("pv_at_curve annual path", string(curveKey))
		if fs.memberContext == "" {
			emit = c.resultEmitter(fs, m, emit)
		}
		var lines []string
		if st, blk := c.model.Structure(), owner; st != nil && level == runner.LevelBlock && blk != "" {
			for _, b := range st.Blocks {
				if b.Name == blk {
					lines = b.Lines
				}
			}
		}
		// Scenario 0 is the shared LCF of a scenario-independent line.
		// With exactly one referenced economic scenario and run member,
		// 0 and that scenario are components of one valuation, not rival paths.
		oneEconomicScenario := -1
		if len(fs.s.Of) == 1 && len(groups) == 1 && len(groups[0]) == 1 {
			if source, _ := c.refStep(fs, fs.s.Of[0]); source != nil && source.s.Run != nil && source.set != nil && len(source.set.scenarios) == 1 {
				oneEconomicScenario = source.set.scenarios[0]
			}
		}
		return emit(rungraph.Node{ID: id, Key: pathKey, Deps: deps, Keep: true, Run: func(_ context.Context, in rungraph.Inputs) (rungraph.Output, error) {
			out := &Result{}
			byScen := map[int]float64{}
			paths := map[int][]float64{}
			timedParts := map[int][]*Result{}
			for _, d := range resolveIDs(in, groups[0]) {
				r, why := result(in[d])
				if why != "" {
					return &Result{NotComputed: why}, nil
				}
				if r == nil {
					continue
				}
				for line, vs := range r.Lines {
					if lines != nil && !slices.Contains(lines, line) {
						continue
					}
					for _, v := range vs {
						cf := signedCashFlows(v.NetCashFlows(), cashflowSign)
						pv, err := PVAtCurveSpread(cf, spots, spread)
						if err != nil {
							return nil, err
						}
						byScen[v.Scenario] += pv
						if timing == "actual" {
							monthly, err := pvMonthlyPath(cf, spots, spread, pv)
							if err != nil {
								return nil, err
							}
							part := &Result{}
							setMonthlyPath(part, monthly)
							timedParts[v.Scenario] = append(timedParts[v.Scenario], part)
						}
						path, err := pvBELPath(cf, spots, spread, pv)
						if err != nil {
							return nil, err
						}
						paths[v.Scenario] = addPaths(paths[v.Scenario], path)
					}
				}
			}
			scen := make([]int, 0, len(byScen))
			for s := range byScen {
				scen = append(scen, s)
			}
			sort.Ints(scen)
			uniquePath := len(scen) == 1
			if len(scen) > 1 && oneEconomicScenario >= 0 {
				uniquePath = true
				for _, scenario := range scen {
					if scenario != 0 && scenario != oneEconomicScenario {
						uniquePath = false
					}
				}
			}
			for _, s := range scen {
				out.Scalars = append(out.Scalars, runner.Scalar{Name: name, Level: level, Owner: owner, Value: byScen[s], Scenario: s})
				if uniquePath {
					out.Path = addPaths(out.Path, paths[s])
				}
			}
			if timing == "actual" && uniquePath {
				inputs := rungraph.Inputs{}
				var ids []string
				for _, scenario := range scen {
					for _, part := range timedParts[scenario] {
						id := fmt.Sprint(len(ids))
						ids = append(ids, id)
						inputs[id] = part
					}
				}
				composePaths(out, inputs, ids)
			}
			if out.Path != nil {
				out.Path[0] = out.Scalars[0].Value
				for _, scalar := range out.Scalars[1:] {
					out.Path[0] += scalar.Value
				}
			}
			if out.MonthlyPath != nil {
				out.MonthlyPath[0] = out.Path[0]
			}
			return out, nil
		}})
	case "scale":
		by, ok := c.number(fs, de.Args["by"])
		if !ok {
			c.requireInput(fs, fmt.Sprintf("scale: by %v is not a number (a setting that is not set?)", de.Args["by"]))
			return emit(missingNode(id, fs.missing))
		}
		// The member's level and owner (MemberOwner, VB01_13b): a block's
		// at block level, an entity's at entity level (VB01_12e), a
		// stress member's at entity level with no owner.
		divisor := 1.0
		level, blk := MemberOwner(m)
		if raw, present := de.Args["divide_by"]; present {
			var valid bool
			divisor, valid = c.number(fs, raw)
			ref := argumentSetting(c, fs, "divide_by")
			if valid && divisor == 0 && ref != "divide_by" {
				// A shock setting of zero switches its direction off: the
				// cost is zero and never blocks sign-off (owner, 2026-12-02).
				return emit(rungraph.Node{ID: id, Deps: deps, Run: func(_ context.Context, _ rungraph.Inputs) (rungraph.Output, error) {
					return &Result{Scalars: []runner.Scalar{{Name: name, Level: level, Owner: blk}}, Notes: []string{DirectionOffNotePrefix + ref + " is 0"}}, nil
				}})
			}
			if !valid || divisor == 0 {
				c.requireInputRef(fs, "setting", ref, m, "scale: divide_by "+ref+" must be a nonzero number: not computed")
				return emit(missingNode(id, fs.missing))
			}
		}

		return emit(rungraph.Node{ID: id, Deps: deps, Run: func(_ context.Context, in rungraph.Inputs) (rungraph.Output, error) {
			v := by / divisor
			if len(fs.s.Of) > 0 {
				var ids []string
				for _, g := range groups {
					ids = append(ids, g...)
				}
				x, why := sumOf(in, ids)
				if why != "" {
					return &Result{NotComputed: why}, nil
				}
				v = x * by / divisor
			}
			return &Result{Scalars: []runner.Scalar{{Name: name, Level: level, Owner: blk, Value: v}}}, nil
		}})
	case "group":
		return c.groupNode(fs, id, emit)
	case "formula_reserve":
		return c.formulaReserve(fs, m, u, id, deps, emit)
	case "asset_split":
		return c.assetSplitNode(fs, m, id, deps, emit)
	case "exclusion_ratio":
		return c.exclusionRatioNode(fs, m, u, id, groups, deps, emit)
	case "det_net_premium_test":
		return c.detNode(fs, m, u, id, groups, deps, emit)
	case "exclusion_groups":
		return c.exclusionGroupsNode(fs, id, emit)
	case "exclusion_skipped":
		return c.exclusionSkippedNode(fs, m, u, id, deps, emit)
	case "vm20_minimum_reserve":
		return c.vm20MinimumNode(fs, m, u, id, groups, deps, emit)
	case "vm20_allocation":
		return c.vm20AllocationNode(fs, m, id, groups, deps, emit)
	case vm20NPRHeldFn:
		return c.vm20NPRHeldNode(fs, id, groups, deps, emit)
	case "vm20_block_reserve":
		return c.vm20BlockNode(fs, m, id, groups, deps, emit)
	case "ifrs17_scope":
		return c.ifrs17ScopeNode(fs, id, deps, emit)
	}
	return emit(missingNode(id, "function "+de.Fn+" is not available"))
}

// number is a derived step's numeric argument: a number, or "setting.<name>"
// read from the step's settings.
func (c *compiler) number(fs *fstep, v any) (float64, bool) {
	if s, ok := v.(string); ok {
		name, isSetting := strings.CutPrefix(s, "setting.")
		if !isSetting {
			return 0, false
		}
		v = fs.settings[name]
	}
	return yamlx.YAMLNumber(v)
}

// curve is a pv_at_curve curve's spots by month term: the inputs' curve
// of that name, else "<snapshot step>.<curve>" read from the market
// snapshot that step names (scenarios.LoadSnapshot, NamedCurve.SpotsTo) to
// the model's horizon; why is the requirement when it is not there.
func (c *compiler) curve(fs *fstep, name string) (spots []float64, why string) {
	resolved, missing := resolveCurveSetting(name, fs.settings)
	if missing != "" {
		return nil, missing
	}
	name = resolved
	if s, ok := c.in.Curves[name]; ok {
		return s, ""
	}
	step, cname, ok := strings.Cut(name, ".")
	t, _ := c.refStep(fs, step)
	if !ok || t == nil || t.s.Snapshot == nil || t.s.Snapshot.Source != "market" {
		return nil, fmt.Sprintf("curve %s names no market snapshot step (<step>.<curve>)", name)
	}
	snap, file, why := c.snapshot("curve " + name)
	if why != "" {
		return nil, why
	}
	nc, err := snap.Curve(cname)
	if err != nil {
		return nil, fmt.Sprintf("curve %s is not in the market snapshot %s", name, filepath.Base(file))
	}
	spots, err = nc.SpotsTo(c.model.Settings().HorizonYears * 12)
	if err != nil {
		return nil, fmt.Sprintf("curve %s: %v", name, err)
	}
	return spots, ""
}

// ReserveRefusedText is the requirement of a formula_reserve whose reserve
// basis override has no method for a line's product (refusal, the basis's
// own message): the line is not valued.
func ReserveRefusedText(line string, refusal error) string {
	return fmt.Sprintf("line %s is not valued on the formula reserve: %v", line, refusal)
}

// reserveRefused is lcfRuns' error for a line the reserve basis override
// refuses: formulaReserve makes it a requirement (ReserveRefusedText).
type reserveRefused struct{ text string }

func (e reserveRefused) Error() string { return e.text }

// FormulaReserveLine is formula_reserve's method naming each line's own
// reserve basis, no override (US2b: the US stat basis's legacy chapter).
const FormulaReserveLine = "line"

// BasisCredit is formula_reserve's basis naming the credit for
// reinsurance ceded (OT2a); its other bases are VM20Pre (the blank: the
// reserve before reinsurance) and VM20Post (after it).
const BasisCredit = "credit"

// recordsKey is a per-record formula_reserve node's key: the step, its
// method, the option market its VM-20 NPR's note reads, its gates, each
// line's run (its LCF key: the records' values are that projection's,
// seriatim; a unit's runs' filters are its records, so its grouping step's
// node is held) and the keys of the nodes it reads (readKeys). "" when one of
// them has none: the node then runs every time. A unit's (an expansion's)
// is servable.
func (c *compiler) recordsKey(fs *fstep, method string, vm20NPR bool, pricing reporting.OptionPricing, runs []lcfRun, deps, holes, units []string) store.Hash {
	parts := []string{"formula_reserve records", "step " + fs.id, "method " + method}
	if vm20NPR {
		b, err := json.Marshal(pricing)
		if err != nil {
			return ""
		}
		parts = append(parts, "option pricing "+string(b))
	}
	if g := fs.gateText(); g != "" {
		parts = append(parts, "gate "+g)
	}
	for _, lr := range runs {
		if lr.key == "" {
			return ""
		}
		parts = append(parts, "run "+lr.r.Line+" "+string(lr.key))
	}
	reads, complete := c.readKeys(deps, nil, holes, units, fs.gates)
	if !complete {
		return ""
	}
	key := hashText(append(parts, reads...)...)
	if c.built {
		c.servable(key)
	}
	return key
}

// reserveOnBasis is a line's opening reserve on a formula_reserve basis
// (OT2a, D5): pre (blank) the reserve before reinsurance; credit the
// credit for reinsurance ceded at the valuation date, the coinsurance
// treaties' ceded reserve (OpeningReserveCredit; a modco treaty none, as
// funds withheld, modeled as modco) and the YRT treaties' one year term
// reserve (OpeningYRTCredit); post the reserve less the credit.
func reserveOnBasis(a *projection.Aggregate, basis string) float64 {
	credit := a.OpeningReserveCredit + a.OpeningYRTCredit
	switch basis {
	case BasisCredit:
		return credit
	case VM20Post:
		return a.OpeningReserve - credit
	}
	return a.OpeningReserve
}

// formulaReserve: the reserve column of the of run's lines projected on a
// named reserves/ method as a reserve basis override (a key change: its
// own LCF nodes), as each line's opening reserve, once whatever scenarios
// the model runs; with
// method: line, on each line's own basis; with basis: credit or post its
// credit for reinsurance ceded or the reserve after it (reserveOnBasis).
func (c *compiler) formulaReserve(fs *fstep, m string, u *unitCtx, id string, deps []string, emit emitter) (string, error) {
	unit := unitName(u)
	method, _ := fs.s.Derived.Args["method"].(string)
	basis, _ := fs.s.Derived.Args["basis"].(string)
	records, _ := fs.s.Derived.Args["records"].(bool)
	if basis != "" && basis != VM20Pre && basis != VM20Post && basis != BasisCredit || basis != "" && records {
		c.requireInput(fs, "formula_reserve's basis is pre, credit or post, and is not read with records: true")
		return emit(missingNode(id, fs.missing))
	}
	// method: line is each line's own reserve basis (in a US statutory
	// valuation, the legacy method on its statutory_basis): the legacy
	// formula reserves a line is set up with, on the step's records (US2b);
	// its LCF nodes are the of run's own. Any other method is a legacy US
	// statutory settings file the lines are projected on: a template
	// filled for the chapter, or reserves/<method>.yaml in the package.
	file := ""
	if tmpl := nprTemplate(fs, method); tmpl != "" && method != FormulaReserveLine {
		// A method shipped as a template, filled for the chapter (US4: the
		// VM-20 net premium reserve's basis).
		var why string
		var err error
		var input CloseInput
		if file, why, input, err = c.nprBasisWithInput(fs, method, tmpl); err != nil {
			return "", err
		}
		if why != "" {
			if u == nil {
				c.requireInput(fs, why)
			} // per unit: the step's requirement is made when it is built (build)
			node := missingNode(id, why)
			run := node.Run
			node.Run = func(ctx context.Context, in rungraph.Inputs) (rungraph.Output, error) {
				out, err := run(ctx, in)
				out.(*Result).CloseInput = input
				return out, err
			}
			return emit(node)
		}
	} else if method != FormulaReserveLine {
		file = filepath.Join(fs.p.Dir, "reserves", method+".yaml")
		if _, err := fileHash(file); err != nil {
			c.requireInput(fs, fmt.Sprintf("reserve method %s is not in the package (reserves/%s.yaml)", method, method))
			return emit(missingNode(id, fs.missing))
		}
	}
	// The run whose lines it reserves: the of run step's, or, per unit of
	// a grouping step, the unit's records on this step's scope.
	var t *fstep
	if len(fs.s.Of) == 1 {
		t, _ = c.refStep(fs, fs.s.Of[0])
	}
	var runs []lcfRun
	var err error
	ofUnits := false // of: the grouping step, per unit: the unit's records are its runs' filters
	switch {
	case t != nil && !t.dropped && t.s.Kind == plan.KindRun && t.unit == "":
		tm := ""
		if t.s.Per == fs.s.Per {
			tm = m
		}
		if sens := c.sensitivityOf(t, tm); sens != "" {
			if _, err := c.model.Changes(sens, ""); err != nil {
				what := c.sensitivityFailure(t, tm, sens, err)
				if u == nil {
					c.requireInput(fs, what)
				}
				return emit(missingNode(id, what))
			}
		}
		runs, err = c.lcfRuns(t, tm, nil, file)
	case t != nil && u != nil && t.s.Derived != nil && groupingFn(t.s.Derived.Fn):
		runs, err = c.lcfRuns(fs, m, u, file)
		ofUnits = true
	default:
		c.requireInput(fs, "formula_reserve reads one run step that is not per unit, or per unit the grouping step (of: [step])")
		return emit(missingNode(id, fs.missing))
	}
	if g, _ := fs.s.Derived.Args[indexedGuaranteeArg].(string); g != "" && err == nil {
		// indexed_guarantee: only the lines of an indexed product whose
		// secondary guarantee takes 3.B.5 are valued again (vm20_npr_held).
		runs = c.indexedGuaranteeRuns(runs)
		if len(runs) == 0 {
			return emit(rungraph.Node{ID: id, Deps: deps, Run: func(context.Context, rungraph.Inputs) (rungraph.Output, error) {
				return &Result{}, nil
			}})
		}
	}
	if rr := (reserveRefused{}); errors.As(err, &rr) {
		// A line whose product the override has no method for (US4
		// question 10: indexed UL and ISWL on the VM-20 chapter's NPR) is a
		// requirement naming it, never a failed run.
		if u == nil {
			c.requireInput(fs, rr.text)
		} // per unit: the step's requirement is made when it is built (build)
		return emit(missingNode(id, rr.text))
	}
	if err != nil {
		return "", err
	}
	// A line's formula reserve is deterministic: one value, whatever
	// scenarios the of run's lines are projected on (ACT-275). That holds
	// too for an of run on a named set of several scenarios (no shipped plan
	// has one): the reserve is the set's first scenario's, never a sum or a
	// mean over it, and the run still projects the others.
	runs = firstRunPerLine(runs)
	var of []string
	for _, r := range fs.s.Of {
		ids, _ := c.depsOne(fs, m, r, unit)
		of = append(of, ids...)
	}
	holes := c.linesHoles(runs, id)
	name := fs.id
	if records {
		// Per record (US4: the VM-20 NPR), each line projected once,
		// seriatim, its records' values kept (runner.Model.RecordValues).
		model := c.model
		vm20NPR := method == "vm20_npr" && fs.scope.chapter == "vm20"
		pricing := c.setup.USStat.Chapters["vm20"].OptionPricing
		all := dedup(append(slices.Clone(deps), holes...))
		var units []string // the grouping step read per unit: its records are its runs' filters (in their keys)
		if ofUnits {
			units = of
		}
		key := c.recordsKey(fs, method, vm20NPR, pricing, runs, all, holes, units)
		return emit(rungraph.Node{ID: id, Key: key, Deps: all, Run: func(ctx context.Context, in rungraph.Inputs) (rungraph.Output, error) {
			if r := collect(in, append(slices.Clone(holes), of...)); r.NotComputed != "" {
				return r, nil
			}
			out := &Result{}
			byLine := map[string]float64{}
			var lines []string
			for _, lr := range runs {
				line := lr.r.Line
				err := model.RecordValues(ctx, lr.r, func(res projection.RecordValues) error {
					if vm20NPR && len(out.Information) == 0 && iulOptionMarketBlank(&res.Summary, pricing) {
						out.Information = []string{VM20OptionFloorNote}
					}
					v := RecordValue{Line: line, ID: res.ModelPointID, Gross: res.Summary.OpeningReserve}
					v.Value = v.Gross
					if res.NPR {
						v.Value -= res.OpeningCredit
						v.DETDeathsPE, v.DETDeathsCSO = res.DETDeathsPE, res.DETDeathsCSO
						v.HasDET, v.DETNet, v.DETGross = res.DET, res.DETNet, res.DETGross
					}
					if res.DeferredPremium {
						v.DPA = res.DeferredPremiumOpening
					}
					out.Records = append(out.Records, v)
					if _, seen := byLine[line]; !seen {
						lines = append(lines, line)
					}
					byLine[line] += v.Gross
					return nil
				})
				if err != nil {
					return &Result{NotComputed: fmt.Sprintf("not computed: %s: %v", line, err)}, nil
				}
			}
			for _, line := range lines {
				out.Scalars = append(out.Scalars, runner.Scalar{Name: name, Level: runner.LevelLine, Owner: line, Value: byLine[line]})
			}
			return out, nil
		}})
	}
	var lcfIDs []string
	for _, lr := range runs {
		lid, err := c.emitLCF(fs, lr, emit)
		if err != nil {
			return "", err
		}
		lcfIDs = append(lcfIDs, lid)
	}
	all := dedup(append(append(slices.Clone(lcfIDs), deps...), holes...))
	return emit(rungraph.Node{ID: id, Deps: all, Run: func(_ context.Context, in rungraph.Inputs) (rungraph.Output, error) {
		// The of run not computed (a scenario set not built, a hole) is
		// this step's reason too.
		if r := collect(in, append(slices.Clone(holes), of...)); r.NotComputed != "" {
			return r, nil
		}
		out := &Result{Lines: map[string][]*runner.LineValue{}}
		for _, d := range lcfIDs {
			r, why := result(in[d])
			if why != "" {
				return &Result{NotComputed: why}, nil
			}
			v := r.Line
			out.Lines[v.Line] = append(out.Lines[v.Line], v)
			out.Scalars = append(out.Scalars, runner.Scalar{Name: name, Level: runner.LevelLine, Owner: v.Line, Value: reserveOnBasis(v.Total(), basis), Scenario: v.Scenario})
		}
		return out, nil
	}})
}

func compare(v float64, op string, than float64) bool {
	switch op {
	case ">":
		return v > than
	case ">=":
		return v >= than
	case "<":
		return v < than
	case "<=":
		return v <= than
	}
	return v == than
}

// PVAtCurve is the present value of monthly cash flows cf (cf[t] at the
// end of month t+1) at a curve's annual effective spot rates by term in
// months (spots[m] the spot of term m months, as NamedCurve.SpotsTo gives
// them): month t's factor is (1 + s)^-((t+1)/12) with s = spots[t+1], the
// last spot beyond the curve's end (a curve of one spot is flat).
func PVAtCurve(cf, spots []float64) (float64, error) { return PVAtCurveSpread(cf, spots, 0) }

// PVAtCurveSpread is PVAtCurve with spread added to every spot before
// discounting (the EBS standard approach's curve plus spread).
func PVAtCurveSpread(cf, spots []float64, spread float64) (float64, error) {
	if len(spots) == 0 {
		return 0, fmt.Errorf("pv_at_curve: the curve has no spots")
	}
	pv := 0.0
	for t, x := range cf {
		i := min(t+1, len(spots)-1)
		s := spots[i]
		if spread != 0 {
			s += spread
		}
		if s <= -1 {
			return 0, fmt.Errorf("pv_at_curve: spot %v at %d months is -100%% or less", s, i)
		}
		pv += x * math.Pow(1+s, -float64(t+1)/12)
	}
	return pv, nil
}

// DirectionOffNotePrefix opens the note of a scale step whose divide_by
// setting is 0: a lapse stress of zero switches that direction off. Its
// value is zero, and select_max leaves it out of the choice.
const DirectionOffNotePrefix = "direction off: "

// EmptySumNotePrefix identifies an actually computed empty aggregate whose
// members were all explicitly dropped by their gates. It is persisted with
// the result so signed endpoint readers can distinguish it from missing data.
const EmptySumNotePrefix = "no member uses "

// NoUnitNotePrefix opens the note of a sum of per-unit steps for a member
// with no unit (block=, entity=, line=): its value is zero (NoUnitNote).
// Only IFRS 17's plan sums per-unit steps: a unit is a cohort.
const NoUnitNotePrefix = "No cohort is in "

// NoUnitNote is that note for member m, in words: "No cohort is in the
// product short.", "… in the legal entity ifrs_co.".
func NoUnitNote(m string) string {
	kind, name, ok := strings.Cut(m, "=")
	if !ok {
		return NoUnitNotePrefix + "it."
	}
	words := map[string]string{"line": "product", "entity": "legal entity"}[kind]
	if words == "" {
		words = kind
	}
	return NoUnitNotePrefix + "the " + words + " " + name + "."
}

// composeNode: runner.Compose or Allocate at the step's level.
func (c *compiler) composeNode(fs *fstep, m, unit string, emit emitter) (string, error) {
	id := nodeID(fs, m)
	co := fs.s.Compose
	if f, ok := readsFunction(co.Fn); ok {
		return c.readsFunctionNode(fs, m, unit, f, emit)
	}
	var of []string
	for _, r := range fs.s.Of {
		ids, _ := c.depsOne(fs, m, r, unit)
		of = append(of, ids...)
	}
	deps := c.deps(fs, m, unit)
	level, owner := c.composeLevelOwner(fs, m)
	if why := c.withheldFrom(fs, m); why != "" {
		c.requireWithheld(fs, why, id)
		return emit(missingNode(id, why))
	}
	if fs.b.name == "us_stat" && fs.ns == "" {
		switch fs.id {
		case "reserve", "reserve_pre":
			if why := c.failedBlocks[owner]; why != "" {
				if !c.built {
					c.req.Inputs = append(c.req.Inputs, MissingInput{Basis: fs.b.name, What: why, Nodes: []string{id}})
				}
				return emit(missingNode(id, why))
			}
		case "reserve_entity", "reserve_pre_entity":
			if kept, omitted := c.valuedBlockDependencies(of); len(omitted) > 0 {
				return emit(entityReserveNode(id, kept, omitted, runner.ComposeArgs{Name: fs.id, Level: level, Owner: owner}))
			}
		}
	}
	args := runner.ComposeArgs{Name: fs.id, Level: level, Owner: owner}
	if co.Fn == "cte" {
		args.CTELevel, _ = c.numberOr(fs, co.Args["level"], 0) // US3a: blank 0, as before
	}
	if co.Matrix != "" {
		mx, err := readMatrix(co.Matrix)
		if err != nil {
			c.requireInput(fs, fmt.Sprintf("matrix %s: %v", co.Matrix, err))
			return emit(missingNode(id, fs.missing))
		}
		args.Correlation = mx
	}
	fn := co.Fn
	if fn == "standalone_deficits" {
		return c.standaloneDeficitsNode(fs, id, owner, of, deps, emit)
	}
	if slices.Contains(ModeledComposeFunctions, fn) || fn == "cte" {
		// The statistics over a solve's kept scenarios and the variants'
		// maximum (US3a); cte over members that kept none is as before.
		if nid, done, err := c.scenarioComposeNode(fs, m, unit, id, level, owner, deps, emit); done {
			return nid, err
		}
	}
	if fn == "allocate" && runner.StepDriver(co.By) {
		// A step's per-record values as the driver (US4, P8): the total
		// to every record of the step, pro rata to its value.
		by, _ := c.depsOne(fs, m, strings.TrimPrefix(co.By, runner.StepDriverPrefix), unit)
		return emit(rungraph.Node{ID: id, Deps: deps, Run: func(_ context.Context, in rungraph.Inputs) (rungraph.Output, error) {
			tot := collect(in, of)
			if tot.NotComputed != "" {
				return tot, nil
			}
			total := runner.Scalar{Name: fs.id, Level: level, Owner: owner}
			for _, s := range tot.Scalars {
				total.Value += s.Value
			}
			var members []string
			values := map[string]float64{}
			for _, d := range resolveIDs(in, by) {
				r, why := result(in[d])
				if why != "" {
					return &Result{NotComputed: why}, nil
				}
				if r == nil {
					continue
				}
				for _, v := range r.Records {
					k := v.Line + "/" + v.ID
					members = append(members, k)
					values[k] = v.Value
				}
			}
			if len(members) == 0 {
				return &Result{NotComputed: "not computed: " + strings.TrimPrefix(co.By, runner.StepDriverPrefix) + " has no per-record values to allocate by"}, nil
			}
			parts, err := runner.Allocate(total, members, co.By, values)
			if err != nil {
				return &Result{NotComputed: "not computed: " + err.Error()}, nil
			}
			return &Result{Scalars: parts}, nil
		}})
	}
	if fn == "allocate" || fn == "allocate_nonnegative" || fn == "allocate_positive" {
		var by []string
		if co.By != "" {
			by, _ = c.depsOne(fs, m, co.By, unit)
		}
		// An entity's total goes to its own blocks (VB01_12e); a total
		// owned by no entity of the structure, to every block of an entity
		// (a block in no entity is never valued, ST1a).
		var blocks []string
		if st := c.model.Structure(); st != nil {
			ofEntity := slices.ContainsFunc(st.Entities, func(e projection.Entity) bool { return e.Name == owner })
			for _, b := range st.Blocks {
				if b.InNoEntity() {
					continue
				}
				if !ofEntity || b.Entity == owner {
					blocks = append(blocks, b.Name)
				}
			}
		}
		return emit(rungraph.Node{ID: id, Deps: deps, Run: func(_ context.Context, in rungraph.Inputs) (rungraph.Output, error) {
			tot := collect(in, of)
			if tot.NotComputed != "" {
				return tot, nil
			}
			drv := collect(in, by)
			if drv.NotComputed != "" {
				return drv, nil
			}
			if len(tot.Scalars) == 0 {
				return &Result{NotComputed: "not computed: nothing to allocate"}, nil
			}
			values := map[string]float64{}
			for _, s := range drv.Scalars {
				values[s.Owner] += s.Value
			}
			if fn == "allocate_positive" {
				weights, why := positiveAllocationWeights(blocks, values, co.By)
				if why != "" {
					return &Result{NotComputed: why}, nil
				}
				values = weights
			}
			if fn == "allocate_nonnegative" {
				if why := nonnegativeAllocationDriver(blocks, values, co.By); why != "" {
					return &Result{NotComputed: why}, nil
				}
			}
			total := tot.Scalars[0]
			total.Level = level
			parts, err := runner.Allocate(total, blocks, "bel", values)
			if err != nil {
				if fn == "allocate_nonnegative" || fn == "allocate_positive" {
					return &Result{NotComputed: err.Error()}, nil
				}
				return nil, err
			}
			return &Result{Scalars: parts}, nil
		}})
	}
	if fn == "sum_no_offset" {
		if _, err := c.deficitNode(fs, id, of, deps, emit); err != nil {
			return "", err
		}
	}
	emptyByGate := len(of) == 0 && c.allMembersDropped(fs, m)
	// A sum of per-unit steps, for a member none of whose units is fed (a
	// block, line or portfolio with no group now): zero, said.
	unitsOnly := (fn == "sum" || fn == "sum_no_offset") && slices.ContainsFunc(of, func(x string) bool { _, _, ok := cutToken(x); return ok })
	payoutNotValued := c.missingLegacyPayoutNote(fs, m)
	leftOut, without := c.leftOutNote(fs, m, id), ""
	if len(of) > 0 || emptyByGate {
		// Valued on its members' other records; the count is listed with it.
		leftOut, without = "", strings.Replace(leftOut, LeftOutNotePrefix, ValuedWithoutNotePrefix, 1)
	}
	return emit(rungraph.Node{ID: id, Deps: deps, Keep: c.pathOutputStep(fs, m, unit, map[*fstep]bool{}), Run: func(_ context.Context, in rungraph.Inputs) (rungraph.Output, error) {
		r := collect(in, of)
		if r.NotComputed != "" {
			return r, nil
		}
		if payoutNotValued != "" {
			return &Result{Notes: []string{payoutNotValued}, NotesPortable: true}, nil
		}
		if blk, ok := strings.CutPrefix(m, "block="); ok {
			// A block's member reading an allocation (its entity's split to
			// every block of the entity) takes its own block's part
			// (VB01_12e).
			r.Scalars = slices.DeleteFunc(r.Scalars, func(s runner.Scalar) bool { return s.Level == runner.LevelBlock && s.Owner != blk })
		}
		if len(r.Scalars) == 0 {
			if emptyByGate {
				return &Result{Scalars: []runner.Scalar{{Name: fs.id, Level: level, Owner: owner}}, Notes: []string{EmptySumNotePrefix + strings.Join(fs.s.Of, ", ")}}, nil
			}
			if unitsOnly && m != "" {
				return &Result{Scalars: []runner.Scalar{{Name: fs.id, Level: level, Owner: owner}}, Notes: append([]string{NoUnitNote(m)}, spanningNotes(in, id)...)}, nil
			}
			if leftOut != "" {
				// Every record of the member is left out of the reserve
				// that refuses it (UC1a): its reserve is zero, and says so.
				return &Result{Scalars: []runner.Scalar{{Name: fs.id, Level: level, Owner: owner}}, Notes: []string{leftOut}}, nil
			}
			return &Result{NotComputed: "not computed: no member has a result"}, nil
		}
		s, err := runner.Compose(fn, args, r.Scalars)
		if err != nil {
			return nil, err
		}
		out := &Result{Scalars: []runner.Scalar{s}, Held: r.Held}
		if fn == "sum" || fn == "sum_no_offset" {
			composePaths(out, in, of)
		}
		if without != "" {
			out.Notes = append(out.Notes, without)
		}
		if unitsOnly {
			out.Notes = append(out.Notes, spanningNotes(in, id)...)
		}
		return out, nil
	}})
}

// spanningNotes is SpanningNote once when the node id was fed its
// spanning node (a line's or block's sum leaving out a group over
// several), else none.
func spanningNotes(in rungraph.Inputs, id string) []string {
	if r, _ := result(in[id+"/"+spanningNode]); r != nil && slices.Contains(r.Notes, SpanningNote) {
		return []string{SpanningNote}
	}
	return nil
}

// composeLevelOwner is a compose step's level (level:, entity when blank)
// and its member m's owner: the member's, else the basis (the one entity
// of a structure that has one, at entity level).
func (c *compiler) composeLevelOwner(fs *fstep, m string) (runner.Level, string) {
	level := runner.LevelEntity
	switch fs.s.Compose.Level {
	case "product":
		level = runner.LevelLine
	case "block":
		level = runner.LevelBlock
	case "consolidation":
		level = runner.LevelConsolidation
	}
	_, owner := MemberOwner(m) // the level is the step's (level:)
	if owner == "" {
		owner = fs.b.name
		if st := c.model.Structure(); st != nil && len(st.Entities) == 1 && level == runner.LevelEntity {
			owner = st.Entities[0].Name
		}
	}
	return level, owner
}

// readMatrix reads a correlation matrix CSV: numbers, with an optional
// header row and first column of names.
func readMatrix(path string) ([][]float64, error) {
	m, err := readLabeledMatrix(path)
	if err != nil {
		return nil, err
	}
	return m.Vals, nil
}

// labeledMatrix is a correlation matrix CSV as read: its rows of numbers,
// the names its header row gives (Cols) and the name in the first column
// of each row of numbers (Rows, "" where none).
type labeledMatrix struct {
	Cols, Rows []string
	Vals       [][]float64
}

// readLabeledMatrix reads a correlation matrix CSV with its names: a cell
// of the header row or the first column that is not a number is a name.
func readLabeledMatrix(path string) (labeledMatrix, error) {
	var out labeledMatrix
	f, err := yamlx.Open(path)
	if err != nil {
		return out, err
	}
	defer f.Close()
	rows, err := yamlx.NewCSVReader(f).ReadAll()
	if err != nil {
		return out, err
	}
	for i, row := range rows {
		var vals []float64
		name := ""
		for j, cell := range row {
			x, err := yamlx.ParseFinite(strings.TrimSpace(cell))
			if err != nil {
				if i == 0 || j == 0 {
					if j == 0 {
						name = strings.TrimSpace(cell)
					} else {
						out.Cols = append(out.Cols, strings.TrimSpace(cell))
					}
					continue // a name
				}
				return labeledMatrix{}, fmt.Errorf("row %d column %d: %q is not a finite number", i+1, j+1, cell)
			}
			vals = append(vals, x)
		}
		if len(vals) > 0 {
			out.Vals = append(out.Vals, vals)
			out.Rows = append(out.Rows, name)
		}
	}
	return out, nil
}

// gateNode compiles a dynamic when: a node over the derived booleans it
// reads that returns a rungraph.Gate. A boolean not computed, or a ref the
// graph does not compute (a step turned off, or not compiled; a
// requirement naming it waits for sign-off), is never taken as true or
// false: the gate is undecided, so the gated step is not run and each of
// its nodes is not computed with the gate's reason (VB01_13b, Q73).
func (c *compiler) gateNode(fs *fstep) error {
	e := fs.s.WhenExpr
	_, steps := e.Refs()
	refs := map[string][]string{}
	unresolved := map[string]bool{}
	var deps []string
	gateMember := "gate"
	if fs.memberContext != "" {
		gateMember = fs.memberContext + "/gate"
	}
	id := nodeID(fs, gateMember)
	for _, s := range steps {
		ids, ok := c.depsOne(fs, fs.memberContext, s, "")
		if !ok {
			unresolved[s] = true
			if !c.built {
				c.req.Inputs = append(c.req.Inputs, MissingInput{Basis: fs.b.name,
					What:  fmt.Sprintf("the when of step %s reads %s, which this plan does not compute: the gate is undecided (%s)", fs.id, s, fs.id),
					Nodes: []string{id}})
			}
			continue
		}
		if _, _, rung := plan.SplitRungRef(s); rung && len(ids) == 0 {
			unresolved[s] = true // an absent rung read: named by checkRungReads
			continue
		}
		refs[s] = ids
		deps = append(deps, ids...)
	}
	gid, err := c.g.Add(rungraph.Node{ID: id, Deps: dedup(deps), Run: whenGate(e, fs.settings, fs.s.When, refs, unresolved)})
	fs.gate = gid
	return err
}

// whenGate is a gate node's run: the when e over the booleans of the
// nodes refs names by step, a step in unresolved not computed by the plan
// (undecided). An undecided gate's dependants say what it waits for: the
// tests in plain words when each gives them (Result.Awaited), else the
// gate and its steps.
func whenGate(e *plan.Expr, settings map[string]any, when string, refs map[string][]string, unresolved map[string]bool) func(context.Context, rungraph.Inputs) (rungraph.Output, error) {
	return func(_ context.Context, in rungraph.Inputs) (rungraph.Output, error) {
		var undecided, awaited []string
		var said []string
		val := func(step string) (bool, bool) {
			if unresolved[step] {
				undecided = append(undecided, step)
				return false, false
			}
			all := true
			for _, d := range refs[step] {
				r, _ := result(in[d])
				if r == nil || r.Bool == nil {
					undecided = append(undecided, step)
					if test, _ := in[d].(*Result); test != nil && test.Awaited != "" {
						awaited = append(awaited, test.Awaited)
					}
					return false, false
				}
				all = all && *r.Bool
			}
			said = append(said, fmt.Sprintf("%s is %v", step, all))
			return all, true
		}
		v, ok := evalWhen(e, settings, val)
		if !ok {
			why := fmt.Sprintf("%s: %s is not computed, so the step is not run", when, strings.Join(undecided, ", "))
			not := "not computed: the gate " + why
			if len(awaited) > 0 && len(awaited) == len(undecided) {
				// Each test it reads names its group and cause: said in
				// those words, the same from every gate waiting on them.
				not = "not computed: waits for " + strings.Join(dedup(awaited), " and ")
			}
			return rungraph.Gate{Reason: why, Undecided: &Result{NotComputed: not}}, nil
		}
		return rungraph.Gate{Open: v, Reason: strings.Join(said, ", ")}, nil
	}
}

// expander is one rule set's fan-out in a basis's namespace: the grouping
// node, the steps per unit, and the static nodes fed each unit's nodes.
type expander struct {
	id        string
	group     string // the grouping node
	cats      string // the reserving categories' grouping node an exclusion_groups grouping reads, "" for none
	groupStep *fstep
	steps     []*fstep
	mu        sync.Mutex
	feeds     []feed
}

type feed struct {
	step   *fstep // the unit step read
	node   string // the static node reading it
	member string // the static node's member: only the units it holds are fed ("" every unit)
	part   string // the step's part read (<step>.<part>: each unit's part node), "" for its nodes
}

func (e *expander) feed(t *fstep, node, member string) { e.feedPart(t, node, member, "") }

// feedPart feeds node (of member) each unit's part node of t (<id>/<part>).
func (e *expander) feedPart(t *fstep, node, member, part string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, f := range e.feeds {
		if f.step == t && f.node == node && f.part == part {
			return
		}
	}
	e.feeds = append(e.feeds, feed{step: t, node: node, member: member, part: part})
}

// unitHolds reports whether the static member (block=, entity=, line=;
// any other, or none, holds every unit) holds a unit of the lines given. A
// line or block holds only a unit whose lines are all in it; a unit over
// several lines (IFRS 17's cohorts are never over several blocks) is held
// by none of them, only by its block and entity (spans: it has a line in
// the member). An entity holds a unit with a line in it.
func unitHolds(member string, lines []string, blockOf map[string]string, entityOf map[string]string) (holds, spans bool) {
	kind, name, ok := strings.Cut(member, "=")
	if !ok {
		return true, false
	}
	in := 0
	for _, l := range lines {
		switch kind {
		case "block":
			if blockOf[l] == name {
				in++
			}
		case "entity":
			if entityOf[blockOf[l]] == name {
				return true, false
			}
		case "line":
			if l == name {
				in++
			}
		default:
			return true, false
		}
	}
	return in > 0 && in == len(lines), in > 0 && in < len(lines)
}

// SpanningNote is the note of a line's sum of per-unit steps that leaves
// out a cohort over several lines (unitHolds).
const SpanningNote = "Cohorts over several products are in the block and legal entity totals only."

// spanningNode names the node under a static node that carries SpanningNote.
const spanningNode = "spanning_groups"

func expanderKey(fs *fstep) string { return fs.b.name + "/" + fs.ns + fs.unit }

// unitStep compiles a per: unit:<rules> step: its rule set's expander (made
// on the first such step, after the grouping step that names the rules),
// which adds the step's nodes for each unit when it runs.
func (c *compiler) unitStep(fs *fstep) error {
	k := expanderKey(fs)
	e := c.expanders[k]
	if e == nil {
		var group *fstep
		for _, t := range c.steps {
			if t.b == fs.b && t.ns == fs.ns && t.s.Derived != nil && groupingFn(t.s.Derived.Fn) && unitsName(t) == fs.unit && len(t.members) == 1 {
				group = t
			}
		}
		if group == nil || group.missing != "" {
			if group != nil {
				c.ifrs17Grouping(group, nodeID(group, ""), true)
			}
			c.requireInput(fs, fmt.Sprintf("no grouping step (fn: group) computes the units of %s", fs.unit))
			id, err := c.g.Add(c.failRefused(missingNode(nodeID(fs, ""), fs.missing)))
			fs.members = []member{{name: "", id: id}}
			c.affects(fs, []string{id})
			return err
		}
		e = &expander{id: fs.b.prefix + fs.b.name + "/" + fs.ns + "units=" + fs.unit, group: group.members[0].id, groupStep: group}
		deps := []string{e.group}
		if c.poolsCategories(group) {
			// The records' reserving categories, for a pool of an elected
			// subgroup's records solved by category (sr_pool.go).
			if t, _ := c.refStep(group, group.s.Of[0]); t != nil && len(t.members) == 1 {
				e.cats = t.members[0].id
				deps = append(deps, e.cats)
			}
		}
		c.expanders[k] = e
		if _, err := c.g.Add(rungraph.Node{ID: e.id, Deps: deps, Run: c.expandRun(e)}); err != nil {
			return err
		}
	}
	e.steps = append(e.steps, fs)
	if fs.missing != "" {
		c.affects(fs, []string{nodeID(fs, "unit=*")})
	}
	return nil
}

// rulesFile is a grouping step's rule set: as written, and its path (the
// step's rules: or args: rules:, resolved by the plan loader, VB01_13b).
func rulesFile(fs *fstep) (given, path string) {
	d := fs.s.Derived
	if d.Rules != "" {
		return d.RulesGiven, d.Rules
	}
	r, _ := d.Args["rules"].(string)
	return r, yamlx.Resolve(fs.p.Dir, r)
}

func rulesName(fs *fstep) string {
	r, _ := rulesFile(fs)
	return strings.TrimSuffix(filepath.Base(r), filepath.Ext(r))
}

// expandRun adds, for each unit of the grouping node's result, every unit
// step's nodes, and feeds the static nodes that read them.
func (c *compiler) expandRun(e *expander) func(context.Context, rungraph.Inputs) (rungraph.Output, error) {
	return func(_ context.Context, in rungraph.Inputs) (rungraph.Output, error) {
		g, why := result(in[e.group])
		if why != "" || g == nil {
			return rungraph.Expansion{Output: &Result{NotComputed: why}}, nil
		}
		units := make([]string, 0, len(g.Units))
		for u := range g.Units {
			units = append(units, u)
		}
		// IFRS 17: a group whose records have all left and that opens with
		// a CSM or loss component is valued once more, with no records
		// (vanishedUnits).
		vanished, why := c.vanishedUnits(e, g)
		if why != "" {
			return rungraph.Expansion{Output: &Result{NotComputed: "not computed: " + why}}, nil
		}
		leftUnits := map[string][]string{}
		for u, lines := range vanished {
			units = append(units, u)
			for _, l := range lines {
				leftUnits[l] = append(leftUnits[l], u)
			}
		}
		sort.Strings(units)
		if len(units) > yamlx.MaxUnits {
			return nil, yamlx.OverLimit("units of "+e.id, len(units), yamlx.MaxUnits, "each unit is a node per step")
		}
		lineUnits := map[string][]string{}
		for _, u := range units {
			for _, line := range slices.Sorted(maps.Keys(g.Units[u])) {
				if len(g.Units[u][line]) > 0 {
					lineUnits[line] = append(lineUnits[line], u)
				}
			}
		}
		// Where each line is, for the members the static nodes are of.
		blockOf, entityOf := map[string]string{}, map[string]string{}
		if st := c.model.Structure(); st != nil {
			for _, b := range st.Blocks {
				entityOf[b.Name] = b.Entity
				for _, l := range b.Lines {
					blockOf[l] = b.Name
				}
			}
		}
		var x rungraph.Expansion
		x.Output = &Result{}
		x.Feed = map[string][]string{}
		spanning := map[string]bool{} // the static nodes told of a group they leave out
		emit := func(n rungraph.Node) (string, error) {
			x.Nodes = append(x.Nodes, c.failRefused(n))
			if n.Key != "" {
				c.cacheMu.Lock()
				if c.pending == nil {
					c.pending = map[string]store.Hash{}
				}
				c.pending[n.ID] = n.Key // nodeKey's until the graph holds it
				c.cacheMu.Unlock()
			}
			return n.ID, nil
		}
		all := &unitSet{}
		if e.cats != "" {
			if r, _ := result(in[e.cats]); r != nil {
				all.catOf = recordCategories(r)
			}
		}
		for _, u := range units {
			uc := &unitCtx{name: u, set: map[string]map[string]bool{}, lineUnits: lineUnits, leftUnits: leftUnits, all: all}
			for _, line := range vanished[u] {
				uc.set[line] = map[string]bool{} // its lines, none of its records left
			}
			for line, ids := range g.Units[u] {
				uc.set[line] = map[string]bool{}
				for _, id := range ids {
					uc.set[line][id] = true
				}
			}
			all.units = append(all.units, uc)
		}
		for _, uc := range all.units {
			u := uc.name
			for _, fs := range e.steps {
				if fs.dropped {
					continue
				}
				fs, err := c.unitGated(fs, uc.name, emit) // its group's own gate (US3b)
				if err != nil {
					return nil, err
				}
				if done, err := c.unitRungReads(fs, uc.name, emit); err != nil {
					return nil, err
				} else if done {
					continue
				}
				if _, err := c.memberNodes(fs, "", uc, c.rungKeyed(fs, "unit="+uc.name, uc.name, emit)); err != nil {
					return nil, err
				}
			}
			e.mu.Lock()
			unitLines := slices.Sorted(maps.Keys(uc.set))
			for _, f := range e.feeds {
				holds, spans := unitHolds(f.member, unitLines, blockOf, entityOf)
				if spans && !spanning[f.node] {
					// One node per member saying it leaves the group out.
					spanning[f.node] = true
					id := f.node + "/" + spanningNode
					x.Nodes = append(x.Nodes, rungraph.Node{ID: id, Key: hashText("spanning", id), Run: func(context.Context, rungraph.Inputs) (rungraph.Output, error) {
						return &Result{Notes: []string{SpanningNote}, NotesPortable: true}, nil
					}})
					x.Feed[f.node] = append(x.Feed[f.node], id)
				}
				if !holds {
					continue
				}
				id := nodeID(f.step, "unit="+u)
				if f.part != "" {
					id += "/" + f.part
				}
				x.Feed[f.node] = append(x.Feed[f.node], id)
			}
			e.mu.Unlock()
		}
		if e.groupStep.b.plan.Ladder == plan.LadderInClose {
			foldUnitKeys(x.Nodes) // IF1b: a unit's node keyed on its own unit's reads
		}
		x.Nodes = append(x.Nodes, c.horizonUnitNodes(e, x.Nodes)...)
		return x, nil
	}
}

// vanishedUnits are the IFRS 17 groups of e's rule set whose records have
// all left the in-force (in the carried rows, g.Groups, with no record
// now) and that open with a CSM or loss component (the period's opening
// balances), each with its lines. Valued with no records (F = R = 0, no
// coverage units left), such a group's CSM is released and its loss
// component allocated in full, and it closes at 0, so the next close does
// not value it again. The close and each rung of its analysis of change
// value the same groups.
func (c *compiler) vanishedUnits(e *expander, g *Result) (map[string][]string, string) {
	if e.groupStep.b.plan.Regime != reporting.IFRS17Regime || c.in.Balances == nil {
		return nil, ""
	}
	rules, err := c.loadUnitRules(e.groupStep)
	if err != nil {
		return nil, "the groups' rules cannot be read: " + err.Error()
	}
	out, closed := map[string][]string{}, map[string]bool{}
	for _, r := range g.Groups {
		if r.Rules != rules.Name || g.Units[r.Unit] != nil || closed[r.Unit] || slices.Contains(out[r.Unit], r.Line) {
			continue
		}
		if _, seen := out[r.Unit]; !seen {
			open, why := c.opensWithMargin(e.groupStep.b.name, r.Unit, heldRules(rules))
			if why != "" {
				return nil, why
			}
			if !open {
				closed[r.Unit] = true
				continue
			}
		}
		out[r.Unit] = append(out[r.Unit], r.Line)
	}
	return out, ""
}

// opensWithMargin reports whether the group unit opens with a CSM, a loss
// component, outstanding claims or a liability for remaining coverage
// that are not 0 in basis (the opening balances: a group whose contracts
// have all left keeps its outstanding claims until they are paid, and a
// fresh start's cohort opens with a liability and no CSM, IP1 §1); why
// says what kept the opening from being read.
func (c *compiler) opensWithMargin(basis, unit string, held bool) (bool, string) {
	names := []string{IFRS17CSMPart, IFRS17LossComponent, IFRS17OutstandingClaims, IFRS17LRCBalance}
	if held {
		names = []string{IFRS17HeldCSMBalance, IFRS17LossRecovery} // a held group's (IF6a)
	}
	opening := map[string]string{}
	for _, n := range names {
		opening[n] = plan.OpeningZeroIfAbsent
	}
	_, run, why := c.in.Balances.Read(BalancesRead{Basis: basis, Member: "unit=" + unit, Names: names, Opening: opening})
	if why != "" {
		return false, why
	}
	if run == nil {
		return false, "the opening balances of the " + GroupLabelWords(unit) + " cannot be read"
	}
	o, err := run(context.Background(), nil)
	if err != nil {
		return false, "the opening balances of the " + GroupLabelWords(unit) + ": " + err.Error()
	}
	r, _ := o.(*Result)
	if r == nil {
		return false, "the opening balances of the " + GroupLabelWords(unit) + " cannot be read"
	}
	if r.NotComputed != "" {
		return false, r.NotComputed
	}
	for _, s := range r.Scalars {
		if s.Value != 0 {
			return true, ""
		}
	}
	return false, ""
}

// groupNode: the units of a rule set, from the in-force records the step's
// scope keeps. A rule set reading run results ({result, from} parts,
// VB01_12c) depends on the run steps it names (resultSources): their nodes
// are its dependencies and their keys are in its key, and when it runs it
// reads each new record's value from the run's per-record policy_summary
// (runner.Model.RecordResults). Under sticky: true a carried record keeps
// its unit and reads no result.
func (c *compiler) groupNode(fs *fstep, id string, emit emitter) (string, error) {
	rules, srcs, err := c.rules(fs)
	c.ifrs17Grouping(fs, id, err != nil)
	if err != nil {
		return emit(missingNode(id, c.groupingFailure(fs, err)))
	}
	key, err := c.groupKey(fs, rules)
	if err != nil {
		// A file the key reads cannot be read: the node runs every time,
		// and Records says why.
		key = ""
	}
	deps := c.deps(fs, "", "")
	if len(srcs) > 0 {
		keyParts := []string{string(key)}
		for _, src := range srcs {
			deps = append(deps, src.ids...)
			keyParts = append(keyParts, "result "+src.step.id+src.scenarioText()+" "+strings.Join(src.cols, ","))
			keyParts = append(keyParts, src.keys...)
			if src.measure != nil {
				keyParts = append(keyParts, "measure "+src.measure.key)
			}
		}
		deps = dedup(deps)
		if key != "" {
			key = hashText(keyParts...)
		}
	}
	model, sc, carried, period := c.model, fs.scope, c.carried, c.period()
	yearEnd := c.yearEnd
	// IFRS 17 (IF2a, IP1 §4): a line's cohort block and product for the
	// rules' line parts (unitLineFacts, in the key: a block's cohorts_by
	// changes the product part of the contracts recognized from now on),
	// the calendar year for a line whose entity states no year end (P5),
	// and the grouping's lines in the close, each said once.
	views := c.unitLineFacts(fs, rules)
	if key != "" && views != nil {
		key = hashText(string(key), "held "+views.keyText())
	}
	if key != "" && fs.b.plan.Regime == reporting.IFRS17Regime {
		key = hashText(string(key), "cohorts "+c.cohortPartsText(fs))
	}
	var info []string
	if fs.b.plan.Regime == reporting.IFRS17Regime {
		if rules.Fiscal() {
			if lines := c.fiscalLines(fs); len(lines) > 0 {
				info = append(info, IFRS17NoYearEndText(lines))
			}
		}
		if !heldRules(rules) {
			more, ierr := c.ifrs17GroupInformation(fs)
			if ierr != nil {
				return "", ierr
			}
			info = append(info, more...)
		}
	}
	basisName, holeID, prefix := fs.b.name, nodeID(fs, "no_unit"), c.prefix
	gid, err := emit(rungraph.Node{ID: id, Key: gated(fs, key), Deps: deps, Keep: keepForRequirements, Run: func(ctx context.Context, in rungraph.Inputs) (rungraph.Output, error) {
		for _, src := range srcs {
			for _, d := range src.ids {
				if _, why := result(in[d]); why != "" {
					return &Result{NotComputed: why}, nil
				}
			}
		}
		units := map[string]map[string][]string{}
		// The rule set's carried rows stay (a record that left keeps its
		// unit); the records assigned now are put over them.
		table := projection.NewUnitTable()
		for _, r := range carried.Rows() {
			if r.Rules == rules.Name {
				if err := table.Put(r); err != nil {
					return nil, err
				}
			}
		}
		var noUnits []NoUnitCount
		measured, onPaths := 0, 0
		for _, l := range model.Lines() {
			if !sc.keepsLine(l) || l.Inforce == "" {
				continue
			}
			line := l
			// A rule's basis part reads the line's basis (US2b).
			if line.SecondaryGuarantees, err = model.SecondaryGuarantees(l.Name); err != nil {
				return nil, err
			}
			results, err := lineResults(ctx, model, rules, srcs, &line, sc, carried)
			if err != nil {
				return nil, err
			}
			n, k := measuredRecords(srcs, line.Name, results)
			measured, onPaths = measured+n, onPaths+k
			var putErr error
			noUnit := 0
			if _, err := model.Records(l.Name, func(mp *projection.ModelPoint) error {
				if !sc.keeps(&line, mp) {
					return nil
				}
				var ye projection.MonthDay
				if rules.Fiscal() {
					ye, _ = yearEnd(line.Name) // checked at compile time (rules)
				}
				for _, mb := range views.members(rules, line.Name, mp) {
					u, formed, err := mb.rules.AssignAs(mb.id, mp, &line, carried, period, ye, results)
					if err != nil {
						noUnit++
						continue // no unit: not valued, a requirement (records)
					}
					if units[u] == nil {
						units[u] = map[string][]string{}
					}
					units[u][line.Name] = append(units[u][line.Name], mp.ID)
					if mb.id != "" && putErr == nil {
						putErr = table.Put(projection.UnitRow{Rules: rules.Name, Line: line.Name, ID: mb.id, Unit: u, Formed: formed, Basis: rules.Basis()})
					}
				}
				return nil
			}); err != nil {
				return nil, err
			}
			if putErr != nil {
				return nil, putErr
			}
			if noUnit > 0 && len(srcs) > 0 {
				// Counted at compile time for rules over fields (records);
				// a run result is known only now.
				noUnits = append(noUnits, NoUnitCount{Basis: basisName, Rules: rules.Name, Line: line.Name, Count: noUnit, Hole: holeID, Prefix: prefix})
			}
		}
		var notes []string
		lines := slices.Clone(info)
		if slices.ContainsFunc(srcs, func(src resultSource) bool { return src.measure != nil }) {
			cost := RecognitionCostScenariosText(measured, onPaths, measurePaths(srcs))
			notes = append(notes, cost)
			if measured > 0 {
				lines = append(lines, cost)
			}
		}
		return &Result{Units: units, Groups: table.Rows(), NoUnit: noUnits, Information: lines, Notes: notes}, nil
	}})
	if err != nil || len(srcs) == 0 {
		return gid, err
	}
	return gid, c.noUnitHole(fs, gid)
}

// cohortPartsText is each line's cohort block and product parts
// (IFRS17LineFacts), in the model's line order, for a grouping node's key.
func (c *compiler) cohortPartsText(fs *fstep) string {
	facts, err := c.ifrs17LineFacts(fs.b.plan.Dir)
	if err != nil {
		return "unread"
	}
	var b strings.Builder
	for _, l := range c.model.Lines() {
		if f, ok := facts[l.Name]; ok {
			fmt.Fprintf(&b, "%s %s %s;", l.Name, f.Block, f.CohortProduct)
		}
	}
	return b.String()
}

// unitLineFacts gives a grouping step's rules what its line parts read:
// each line's entity, and under IFRS 17 each line's cohort block and
// product parts (IP1 §4.1: IFRS17LineFacts' Block and CohortProduct) or,
// for the cohorts of reinsurance held (IF6a), the label's first part held,
// and the views a record is assigned by: one per treaty of its line, each
// giving the treaty and its cohort (heldViews; nil for any other rule
// set).
func (c *compiler) unitLineFacts(fs *fstep, rules *projection.UnitRules) unitViews {
	blocks, products, entities := map[string]string{}, map[string]string{}, map[string]string{}
	for _, l := range c.model.Lines() {
		entities[l.Name] = c.lineEntity(l.Name) // a line: entity part
	}
	rules.SetEntities(entities)
	if fs.b.plan.Regime != reporting.IFRS17Regime {
		return nil
	}
	if facts, ferr := c.ifrs17LineFacts(fs.b.plan.Dir); ferr == nil {
		for line, f := range facts {
			blocks[line], products[line] = f.Block, f.CohortProduct
		}
	}
	if !heldRules(rules) {
		rules.SetLineValues("block", blocks)
		rules.SetLineValues("cohort_product", products)
		return nil
	}
	for line := range blocks {
		blocks[line] = IFRS17HeldPrefix
	}
	rules.SetLineValues("block", blocks) // before the views: each is a copy
	return c.heldViews(rules)
}

// noUnitHole adds the hole of the records a grouping step reading run
// results leaves with no unit (VB01_12c): a node after the grouping node,
// not computed with the requirement's sentence when the grouping node
// counted any (Result.NoUnit), else an empty result. The steps per unit of
// its rule set read it, as they read the compile-time holes of rules over
// fields (unitHoles), so their results show the records not valued.
func (c *compiler) noUnitHole(fs *fstep, group string) error {
	id := nodeID(fs, "no_unit")
	if _, err := c.g.Add(rungraph.Node{ID: id, Deps: []string{group}, Run: func(_ context.Context, in rungraph.Inputs) (rungraph.Output, error) {
		g, _ := result(in[group])
		if g == nil || len(g.NoUnit) == 0 {
			return &Result{}, nil // not computed or not needed: its readers say so through the grouping node
		}
		whats := make([]string, 0, len(g.NoUnit))
		for _, n := range g.NoUnit {
			whats = append(whats, n.What())
		}
		return &Result{Scalars: []runner.Scalar{{Name: id}}, NotComputed: "not computed: " + strings.Join(whats, "; ")}, nil
	}}); err != nil {
		return err
	}
	c.unitHoles[fs] = append(c.unitHoles[fs], &hole{id: id, req: -1})
	return nil
}

// resultSource is a run step a rule set's result parts read, on one
// scenario: its member nodes and their keys, the columns read from it,
// and per line the projection whose policy_summary gives the values (the
// scenario the parts name, or the step's one projection; OT2d). A record
// measure naming no scenario on a step over several reads every one
// (mean): its line's runs are each scenario's.
type resultSource struct {
	step     *fstep
	scenario int // the scenario the parts name, 0 for none
	mean     bool
	cols     []string
	ids      []string
	keys     []string
	runs     map[string][]runner.LineRun
	// measure, for a source whose parts read a record measure
	// (recordMeasures) in place of policy_summary columns, computes them
	// after the projection; nil for none.
	measure *recordMeasure
}

// scenarioText is the scenario a source reads, for its node key ("" for
// none, so a key without one is as before).
func (src resultSource) scenarioText() string {
	if src.mean {
		return " mean of scenarios"
	}
	if src.scenario == 0 {
		return ""
	}
	return " scenario " + strconv.Itoa(src.scenario)
}

// stepScenarios are the scenario numbers a run step's lines that read
// scenarios project, in order (none when no line reads one: the step's
// one projection).
func stepScenarios(runs []lcfRun, reads map[string]bool) []int {
	var out []int
	for _, lr := range runs {
		if reads[lr.r.Line] && !slices.Contains(out, lr.r.Scenario) {
			out = append(out, lr.r.Scenario)
		}
	}
	return out
}

// scenarioWhy is the requirement's reason when a result part's scenario
// does not fit the step's: a step over several scenarios needs the part
// to name one of them (VB01_12c's question: not its first, OT2d); a named
// scenario must be one the step runs. "" when it fits.
func scenarioWhy(step string, named int, nums []int) string {
	list := func() string {
		parts := make([]string, len(nums))
		for i, n := range nums {
			parts[i] = strconv.Itoa(n)
		}
		return strings.Join(parts, ", ")
	}
	switch {
	case named == 0 && len(nums) > 1:
		return fmt.Sprintf("reads step %s, which runs %d scenarios (%s): name the one to read with scenario:, or read a run step with one scenario", step, len(nums), list())
	case named != 0 && len(nums) > 0 && !slices.Contains(nums, named):
		return fmt.Sprintf("names scenario %d, which step %s does not run (it runs %s)", named, step, list())
	}
	return ""
}

// lineResults are the run results line's records read (nil when the rule
// set reads none, or under sticky: true when every record the scope keeps
// is carried).
func lineResults(ctx context.Context, model *runner.Model, rules *projection.UnitRules, srcs []resultSource, line *projection.Line, sc scope, carried *projection.UnitTable) (projection.UnitResults, error) {
	if len(srcs) == 0 {
		return nil, nil
	}
	if rules.Sticky() {
		need := false
		if _, err := model.Records(line.Name, func(mp *projection.ModelPoint) error {
			if !need && sc.keeps(line, mp) {
				_, carriedRow := carried.Get(rules.Name, line.Name, mp.ID)
				need = !carriedRow
			}
			return nil
		}); err != nil {
			return nil, err
		}
		if !need {
			return nil, nil
		}
	}
	out := projection.UnitResults{}
	for _, src := range srcs {
		rs := src.runs[line.Name]
		if len(rs) == 0 {
			continue // the run does not project the line: its records have no result
		}
		var vals map[string]map[string]string
		var err error
		if src.measure != nil {
			vals, err = measureResults(ctx, model, rs, src)
		} else {
			vals, err = model.RecordResults(ctx, rs[0], src.cols)
		}
		if err != nil {
			return nil, fmt.Errorf("unit rules %s: result from %s on line %s: %w", rules.Name, src.step.id, line.Name, err)
		}
		for _, col := range src.cols {
			out[projection.ResultRef{Name: col, From: src.step.id, Scenario: src.scenario}] = vals[col]
		}
	}
	return out, nil
}

// resultSources resolves the run steps a rule set's result parts read
// (from: a step id, in the grouping step's plan). Each must be a run step
// the plan lists before the grouping step, giving one value per record: no
// solve, not per stress or unit, and one projection per line: a step over
// several scenarios is read on the scenario the part names (scenario:,
// one the step runs; OT2d), except that a record measure naming none
// reads every scenario and is measured on the mean over them
// (measureResults: IFRS 17's recognition ratio on a stochastic close).
// Anything else is a requirement naming the part (a block scalar is not
// per record).
func (c *compiler) resultSources(fs *fstep, u *projection.UnitRules) ([]resultSource, error) {
	var out []resultSource
	byStep := map[string]int{}
	for _, need := range u.Needs() {
		part := fmt.Sprintf("{result: %s, from: %s}", need.Name, need.From)
		t, sub := c.refStep(fs, need.From)
		var why string
		switch {
		case t == nil:
			why = "names no step of the plan"
		case t.dropped:
			why = "reads step " + need.From + ", which its when drops"
		case sub != "":
			why = "reads " + need.From + ", one member of a step: name the run step"
		case t.s.Kind != plan.KindRun:
			why = "reads step " + need.From + " (kind " + t.s.Kind + "), which gives no per-record value (a block scalar): a result part reads a run step's policy_summary column"
		case t.s.Run != nil && t.s.Run.Solve != nil:
			why = "reads step " + need.From + ", a block solve, which gives no per-record value: a result part reads a run step with no solve"
		case t.unit != "" || t.s.Per == "stress":
			why = "reads step " + need.From + " (per " + t.s.Per + "), which gives a value per " + strings.TrimSuffix(t.s.Per, ":"+t.unit) + ", not one per record"
		case !t.built:
			why = "reads step " + need.From + ", which the plan lists after grouping step " + fs.s.ID + ": list it before"
		}
		if why != "" {
			c.requireInput(fs, fmt.Sprintf("unit rules %s: the result part %s %s", u.Name, part, why))
			return nil, errors.New(why)
		}
		var measure *recordMeasure
		if recordMeasures[need.Name] {
			m, why := c.recognitionMeasure(t)
			if why != "" {
				c.requireInput(fs, fmt.Sprintf("unit rules %s: the result part %s %s", u.Name, part, why))
				return nil, errors.New(why)
			}
			measure = m
		}
		at := fmt.Sprintf("%s#%d", t.id, need.Scenario)
		if measure != nil {
			at += " measure " + need.Name
		}
		i, ok := byStep[at]
		if !ok {
			runs, err := c.lcfRuns(t, "", nil, "")
			if err != nil {
				return nil, err
			}
			reads := map[string]bool{}
			for _, lr := range runs {
				if _, seen := reads[lr.r.Line]; !seen {
					if reads[lr.r.Line], err = c.model.ReadsScenarios(lr.r.Line); err != nil {
						return nil, err
					}
				}
			}
			nums := stepScenarios(runs, reads)
			mean := measure != nil && need.Scenario == 0 && len(nums) > 1
			if why := scenarioWhy(need.From, need.Scenario, nums); why != "" && !mean {
				c.requireInput(fs, fmt.Sprintf("unit rules %s: the result part %s %s", u.Name, part, why))
				return nil, errors.New(why)
			}
			src := resultSource{step: t, scenario: need.Scenario, mean: mean, runs: map[string][]runner.LineRun{}, measure: measure}
			if measure == nil {
				keys := map[string]string{}
				for _, n := range c.g.Nodes() {
					keys[n.ID] = string(n.Key)
				}
				for _, m := range t.members {
					src.ids = append(src.ids, m.id)
					k := keys[m.id]
					if k == "" {
						k = "node " + m.id
					}
					src.keys = append(src.keys, k)
				}
			}
			for _, lr := range runs {
				// A line reading the asset pool's earned rate is valued by its
				// block's solve (VB01_12a), never a seriatim line run: its
				// records get no result part. A line reading scenarios is
				// read on the part's scenario (the step's one when it names
				// none; each of them for a mean); one reading none has its
				// one projection.
				if lr.coupled {
					continue
				}
				if prev, seen := src.runs[lr.r.Line]; seen && (!mean || !reads[lr.r.Line] || slices.ContainsFunc(prev, func(r runner.LineRun) bool { return r.Scenario == lr.r.Scenario })) {
					continue
				}
				if reads[lr.r.Line] && need.Scenario != 0 && lr.r.Scenario != need.Scenario {
					continue
				}
				src.runs[lr.r.Line] = append(src.runs[lr.r.Line], lr.r)
				if measure != nil {
					// The measure projects the run itself (no run node is read):
					// the run's projection key stands for it.
					src.keys = append(src.keys, "run "+lr.r.Line+" "+string(lr.key))
				}
			}
			out = append(out, src)
			i = len(out) - 1
			byStep[at] = i
		}
		out[i].cols = append(out[i].cols, need.Name)
	}
	return out, nil
}

// rules loads a grouping step's rule set (relative to its plan).
func (c *compiler) rules(fs *fstep) (*projection.UnitRules, []resultSource, error) {
	r, _ := rulesFile(fs)
	u, err := c.loadUnitRules(fs)
	if err != nil {
		c.requireInput(fs, fmt.Sprintf("unit rules %s: %v", r, err))
		return nil, nil, err
	}
	if u.Fiscal() && fs.b.plan.Regime != reporting.IFRS17Regime { // IFRS 17 reads the calendar year, said once (P5: groupNode)
		if lines := c.fiscalLines(fs); len(lines) > 0 {
			c.requireInput(fs, fmt.Sprintf("unit rules %s read the fiscal year (issue_year: fiscal), and line %s has no entity year end: give its block's entity year_end in the entities file", u.Name, strings.Join(lines, ", ")))
			return nil, nil, fmt.Errorf("no year end")
		}
	}
	srcs, err := c.resultSources(fs, u)
	if err != nil {
		return nil, nil, err
	}
	return u, srcs, nil
}
