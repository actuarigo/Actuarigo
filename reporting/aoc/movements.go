package aoc

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"math/big"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/reporting/period"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// The movements table (VB01_9a; handoff 01 §9): the ladder's rung values
// turned into movements. Each component (a scalar of a basis's step, per
// owner) has an opening level, one movement per rung (rung i's value less
// rung i-1's), and a closing level; a component valued only at the
// period's ends (one that reads a stress fan-out, unless the setup's
// aoc_full_components is on) has an unwind and "all other changes"
// instead. The table reconciles: opening plus the movements is closing,
// and closing is the period's own value. A table that does not is a
// defect, a requirement that blocks sign-off, never a row.

// The movements table's rows that are not rungs.
const (
	RowUnwind        = "unwind"
	RowOtherEndpoint = "other_endpoint"
)

// Rows are the canonical rows, in the table's order.
// A basis values the economic change as economic or, in its place, as
// economic_risk_free then economic_spreads (CL1c).
var Rows = []string{Opening, ModelSetup, Expected, NewBusiness, ExperienceLiability, ExperienceAsset, NonEconomic, Economic, EconomicRiskFree, EconomicSpreads, RowUnwind, RowOtherEndpoint, Closing}

// MovementsFile is the movements table's file name (the period's).
const MovementsFile = period.MovementsFile

// MovementsHeader is movements.csv's header.
var MovementsHeader = []string{"basis", "entity", "block", "unit", "component", "row", "name", "value", "binding", "note"}

// OtherEndpointLabel is the other_endpoint row's name for a component valued
// at the period's ends only, when the plan maps no name to the row.
const OtherEndpointLabel = "all other changes (this component is valued at the period's ends only; turn on the full ladder to split it)"

// MovementRow is one row of movements.csv. Block is blank on an entity's
// rows; Unit is the reporting unit's label for a unit's rows. Value is the
// movement, or the level on opening and closing. Binding is the binding
// scenario at the row's rung, "" when the component has none.
type MovementRow struct {
	Basis, Entity, Block, Unit string
	Component, Row, Name       string
	Value                      float64
	Binding                    string
	Note                       string
}

// Movements are a basis's movements table and what does not reconcile.
type Movements struct {
	// Levels are the same component values used by the table, for display only.
	Levels []period.LadderLevel `yaml:"-" json:"-"`
	Rows   []MovementRow
	// Defects are the components whose table does not reconcile (opening
	// plus the movements is not closing, closing is not the period's own
	// value, an entity's rung is not its blocks' compose) or that a rung
	// did not compute: requirements that block sign-off (AddTo).
	Defects []compile.MissingInput
	// Notices are the bases' notices ("<basis>: <note>"), said once each as
	// movements.csv's first lines, # lines a reader skips: the US stat
	// basis's unvetted notice (P10), as its balances.csv carries it.
	Notices []string
}

// AddTo puts the defects in a period's requirements, so sign-off waits.
func (m *Movements) AddTo(req *compile.Requirements) {
	req.Inputs = append(req.Inputs, m.Defects...)
}

// Bytes is movements.csv.
func (m *Movements) Bytes() []byte {
	var b bytes.Buffer
	for _, n := range m.Notices {
		b.WriteString("# " + n + "\n")
	}
	w := csv.NewWriter(&b)
	_ = w.Write(MovementsHeader)
	for _, r := range m.Rows {
		_ = w.Write([]string{r.Basis, r.Entity, r.Block, r.Unit, r.Component, r.Row, r.Name,
			strconv.FormatFloat(r.Value, 'g', -1, 64), r.Binding, r.Note})
	}
	w.Flush()
	return b.Bytes()
}

// Write writes movements.csv into dir, atomically.
func (m *Movements) Write(dir string) error {
	return yamlx.WriteFileAtomic(filepath.Join(dir, MovementsFile), m.Bytes(), 0o644)
}

// rowOf maps a plan's movement row onto a canonical row: a rung's (or its
// handoff name, rowRung), unwind or other_endpoint.
func rowOf(row string) (string, bool) {
	if row == RowUnwind || row == RowOtherEndpoint {
		return row, true
	}
	return rowRung(row)
}

// mapping is the plan's movements: per canonical row, the regime's names
// mapped to it, in the plan's order; and per name, its rows.
type mapping struct {
	names map[string][]string
	rows  map[string][]string
	order []string // the names in the plan's order
}

// mappingOf is the plan's movements mapping; a row that is not canonical
// is an error naming the rows (a regime row with no canonical home maps to
// other_endpoint with its own name).
func mappingOf(p *plan.Plan) (mapping, error) {
	m := mapping{names: map[string][]string{}, rows: map[string][]string{}}
	var bad []string
	for _, mv := range p.Movements {
		for _, r := range mv.Rows {
			row, ok := rowOf(r)
			if !ok {
				bad = append(bad, fmt.Sprintf("%s: %q is not a canonical row", mv.Name, r))
				continue
			}
			if !slices.Contains(m.names[row], mv.Name) {
				m.names[row] = append(m.names[row], mv.Name)
			}
			if !slices.Contains(m.rows[mv.Name], row) {
				m.rows[mv.Name] = append(m.rows[mv.Name], row)
			}
		}
		m.order = append(m.order, mv.Name)
	}
	if len(bad) > 0 {
		return mapping{}, fmt.Errorf("%s: movements: %s (the rows: %s; a row with no canonical home maps to %s)", p.File, strings.Join(bad, "; "), strings.Join(Rows, ", "), RowOtherEndpoint)
	}
	return m, nil
}

// owner is a component's owner in the table.
type owner struct{ basis, entity, block, unit string }

func (o owner) text() string {
	switch {
	case o.unit != "":
		return "unit " + o.unit
	case o.block != "":
		return "block " + o.block
	case o.entity != "":
		return "entity " + o.entity
	}
	return "basis " + o.basis
}

// component is one scalar of a base node through the ladder's rungs.
type component struct {
	node                               string // the base node ID
	own                                owner
	name                               string // the component's name in the table (the scalar's, #scenario when not 0)
	scal                               runner.Scalar
	step                               string // the plan step id it is a scalar of
	end                                bool   // valued at the period's ends only
	sum                                bool   // an additive compose, eligible for exact endpoint reconstruction
	mixed, recomposed, carriedEndpoint bool
	endpointUnwind                     *float64
	closingCarried                     *float64 // closing live parts with endpoint parts still at opening
	closingProof                       *closingChangeProof
	closingLiveChange                  *float64
	residual                           *float64
	recompositionNote                  string
	closingOff                         string // a step the closing's gate turns off: why it closes at 0
	drv                                string // its unwind driver's step id ("" for none)
	fn                                 string // the compose function of an entity's sum or sum_no_offset of blocks
	vals                               []float64
	has                                []bool
	emptySumProof                      []bool // actual empty-by-gate note and scalar observed at each rung
	bind                               []int  // binding scenario per rung, -1 for none
	solve                              bool   // a solve's scalar: it has a binding scenario
	prov                               [][]string
	base                               float64 // the period's own value, read from the base node
	notes                              []string
}

// ladderValues are a basis's components through its rungs: the input of the
// table (movements builds it from them; tests build them by hand).
type ladderValues struct {
	basis           string
	rungs           []string
	unassigned      []InputRole
	mapping         mapping
	comps           []*component
	resolveDeficits func()
}

// levelHook is a test hook: it may change a rung's value of a node's
// scalar as the table reads it (a deliberately broken rung).
var levelHook func(rung, node string, v float64) float64

// BuildMovements is the ladder's movements table for its basis: the
// components are the scalars (block, entity and unit level) of the basis's
// derived, compose and solve steps in the period's own graph; each rung's
// value is read from the report (opening from the prior's results), with
// the binding scenario of a solve's rung.
func BuildMovements(base *Compiled, ladder Ladder, rungs []RungGraph, rep *rungraph.Report) (*Movements, error) {
	var p *plan.Plan
	for _, q := range base.val.plans {
		if q.Regime == ladder.Basis {
			p = q
		}
	}
	if p == nil {
		return nil, fmt.Errorf("basis %s is not on in this period's reporting setup", ladder.Basis)
	}
	if len(rungs) != len(ladder.Rungs) {
		return nil, fmt.Errorf("the ladder of %s has %d rungs, %d compiled", ladder.Basis, len(ladder.Rungs), len(rungs))
	}

	if len(rungs) > 1 && !slices.Equal(rungs[0].financialOwners, rungs[len(rungs)-1].financialOwners) {
		return &Movements{Defects: []compile.MissingInput{{Basis: ladder.Basis, What: fmt.Sprintf("The analysis of change is unavailable because financial owner identities changed: prior %v; current %v. No opening zero or transfer between owners is assumed.", rungs[0].financialOwners, rungs[len(rungs)-1].financialOwners)}}}, nil
	}
	mp, err := mappingOf(p)
	if err != nil {
		return nil, err
	}
	settings := base.val.setup.Settings[ladder.Basis]
	full, _ := settings[SettingFullComponents].(bool)
	if v, ok := settings[SettingFullComponents]; ok {
		if _, isBool := v.(bool); !isBool {
			return nil, fmt.Errorf("reporting setup: settings: %s: %s: true or false", ladder.Basis, SettingFullComponents)
		}
	}
	steps := flatSteps(p, "")
	entityOf := map[string]string{}
	if st := base.val.model.Structure(); st != nil {
		for _, b := range st.Blocks {
			entityOf[b.Name] = b.Entity
		}
	}
	lv := &ladderValues{basis: ladder.Basis, mapping: mp, unassigned: Unassigned(rungs)}
	for _, r := range rungs {
		lv.rungs = append(lv.rungs, r.Rung.Name)
	}

	var ids []string
	for _, n := range base.Graph.Nodes() {
		if strings.HasPrefix(n.ID, ladder.Basis+"/") {
			ids = append(ids, n.ID)
		}
	}
	sort.Strings(ids)
	for _, id := range ids {
		stepID, _, _ := strings.Cut(strings.TrimPrefix(id, ladder.Basis+"/"), "/")
		s := steps[stepID]
		if s == nil || !(s.Kind == "derived" || s.Kind == "compose" || (s.Kind == "run" && s.Run != nil && s.Run.Solve != nil)) {
			continue
		}
		if s.Derived != nil && slices.Contains(compile.InformationFunctions, s.Derived.Fn) {
			continue // a test's figures or a split's shares, not an amount that moves (US4)
		}
		out, ok := rep.Output(id)
		if !ok {
			continue
		}
		res, ok := out.(*compile.Result)
		if !ok || res.NotComputed != "" || res.Balances != nil {
			continue
		}
		for _, sc := range res.Scalars {
			if sc.Level == runner.LevelLine {
				continue
			}
			c := &component{node: id, scal: sc, step: stepID, base: sc.Value, name: sc.Name}
			if sc.Scenario != 0 {
				c.name += "#" + strconv.Itoa(sc.Scenario)
			}
			c.own = owner{basis: ladder.Basis}
			switch {
			case sc.Owner != "" && compile.NodeOfMember(id, "unit="+sc.Owner):
				c.own.unit = sc.Owner
				if sc.Level == runner.LevelEntity {
					c.own.entity = sc.Owner
				}
			case sc.Level == runner.LevelBlock:
				c.own.block, c.own.entity = sc.Owner, entityOf[sc.Owner]
			default:
				c.own.entity = sc.Owner
			}
			if endpointOnly(steps, stepID, full) {
				c.end = true
				c.drv = driverOf(s, settings)
			}
			c.sum = s.Compose != nil && s.Compose.Fn == "sum"
			if s.Compose != nil && sc.Level == runner.LevelEntity && (s.Compose.Fn == "sum" || s.Compose.Fn == "sum_no_offset") {
				c.fn = s.Compose.Fn
			}
			if err := c.read(rungs, rep); err != nil {
				return nil, err
			}
			// Ordinary ladders need no closing-key walk. Only actual changed
			// live observations at a deferred transition require this proof.
			if last := len(rungs) - 1; len(lv.unassigned) > 0 && last > 0 && c.has[last-1] && c.has[last] && math.Float64bits(c.vals[last-1]) != math.Float64bits(c.vals[last]) {
				c.closingProof = closingProof(base.Graph, rungs[last-1], rungs[last], c.node)
			}
			lv.comps = append(lv.comps, c)
		}
	}
	if err := lv.addSwitchedOff(base.Requirements.Inactive, steps, settings, rungs); err != nil {
		return nil, err
	}
	lv.resolveDeficits = func() { lv.resolveStandaloneDeficits(steps, rungs) }
	return lv.table(), nil
}

// addSwitchedOff adds a component for each scalar the prior close signed on
// a step the closing's own gate turns off (its when is false under the
// closing's settings: the lapse cost after a block moves from the
// scenario-based to the standard approach). The closing does not value it,
// so it is 0 there; its opening is the signed amount, carried through the
// rungs as an endpoint component, so the opening sums still reproduce and
// its release is a movement.
func (lv *ladderValues) addSwitchedOff(inactive []compile.InactiveStep, steps map[string]*plan.Step, settings map[string]any, rungs []RungGraph) error {
	n := len(rungs)
	if n < 2 {
		return nil
	}
	have := map[string]bool{}
	for _, c := range lv.comps {
		have[c.scal.ID()] = true
	}
	for _, in := range inactive {
		if in.Basis != lv.basis {
			continue
		}
		s := steps[in.Step]
		if s == nil || !(s.Kind == "derived" || s.Kind == "compose" || (s.Kind == "run" && s.Run != nil && s.Run.Solve != nil)) {
			continue
		}
		if s.Derived != nil && slices.Contains(compile.InformationFunctions, s.Derived.Fn) {
			continue
		}
		o, err := rungraph.ReadScalars(rungs[0].Results, in.Node)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return fmt.Errorf("opening: %w", err)
		}
		for _, os := range o.Scalars {
			sc := runner.Scalar{Name: os.Name, Level: levelOf(os.Level), Owner: os.Owner, Value: 0, Scenario: os.Scenario}
			if sc.Level == runner.LevelLine || have[sc.ID()] {
				continue
			}
			c := &component{node: in.Node, scal: sc, step: in.Step, name: sc.Name, own: owner{basis: lv.basis}}
			if sc.Scenario != 0 {
				c.name += "#" + strconv.Itoa(sc.Scenario)
			}
			if sc.Level == runner.LevelBlock {
				c.own.block = sc.Owner
				for _, other := range lv.comps {
					if other.own.block == sc.Owner && other.own.entity != "" {
						c.own.entity = other.own.entity
					}
				}
			} else {
				c.own.entity = sc.Owner
			}
			c.end, c.drv = true, driverOf(s, settings)
			c.sum = s.Compose != nil && s.Compose.Fn == "sum"
			c.vals, c.has, c.bind, c.prov, c.emptySumProof = make([]float64, n), make([]bool, n), make([]int, n), make([][]string, n), make([]bool, n)
			for i := range c.bind {
				c.bind[i] = -1
			}
			c.vals[0], c.has[0], c.prov[0] = os.Value, true, os.Provenance
			c.has[n-1] = true // not valued at the closing: 0
			c.closingOff = "not valued at the closing (" + in.Reason + "): its signed opening is released"
			have[sc.ID()] = true
			lv.comps = append(lv.comps, c)
		}
	}
	return nil
}

// levelOf is a scalar's level from its word (runner.Level.String).
func levelOf(word string) runner.Level {
	for _, l := range []runner.Level{runner.LevelRecord, runner.LevelLine, runner.LevelBlock, runner.LevelEntity, runner.LevelConsolidation} {
		if l.String() == word {
			return l
		}
	}
	return runner.LevelEntity
}

// emptySumNote reports whether a note says its sum is empty: no member uses
// what it sums (EmptySumNotePrefix), or no group is in its member
// (NoUnitNotePrefix: a block, line or portfolio whose groups have all
// gone).
func emptySumNote(note string) bool {
	return strings.HasPrefix(note, compile.EmptySumNotePrefix) || strings.HasPrefix(note, compile.NoUnitNotePrefix)
}

// read reads the component's value at every rung.
func (c *component) read(rungs []RungGraph, rep *rungraph.Report) error {
	n := len(rungs)
	c.vals, c.has, c.bind, c.prov = make([]float64, n), make([]bool, n), make([]int, n), make([][]string, n)
	c.emptySumProof = make([]bool, n)
	match := func(s rungraph.Scalar) bool {
		return s.Name == c.scal.Name && s.Level == c.scal.Level.String() && s.Owner == c.scal.Owner && s.Scenario == c.scal.Scenario
	}
	valued := false // a rung so far has the component
	for i, r := range rungs {
		c.bind[i] = -1
		if slices.Contains(r.Omitted, c.step) {
			continue // valued at the period's ends only: not on this rung
		}
		var scs []rungraph.Scalar
		emptyProof := false
		if r.Rung.Name == Opening {
			o, err := rungraph.ReadScalars(r.Results, c.node)
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			if err != nil {
				return fmt.Errorf("opening: %w", err)
			}
			scs = o.Scalars
			emptyProof = slices.ContainsFunc(o.Notes, emptySumNote)
			if b, ok := bindingNote(o.Notes); ok {
				c.bind[i], c.solve = b, true
			}
		} else {
			out, ok := rep.Output(r.ID(c.node))
			if !ok {
				if !valued {
					// Not in the prior's results nor on a rung yet: a member
					// first there at a later rung (a group recognized in the
					// period, such as a treaty's held group from the rung
					// its treaty reaches) is 0 until then.
					continue
				}
				c.notes = append(c.notes, fmt.Sprintf("%s: node %s has no output", r.Rung.Name, r.ID(c.node)))
				continue
			}
			res, ok := out.(*compile.Result)
			if !ok {
				return fmt.Errorf("%s: node %s is not a valuation result", r.Rung.Name, r.ID(c.node))
			}
			if res.NotComputed != "" {
				c.notes = append(c.notes, fmt.Sprintf("%s: %s", r.Rung.Name, res.NotComputed))
				continue
			}
			emptyProof = slices.ContainsFunc(res.Notes, emptySumNote)
			if res.Solve != nil {
				c.solve = true
				if b := res.Solve.Binding.Scenario; b >= 0 && b < len(res.Solve.Scenarios) {
					c.bind[i] = res.Solve.Scenarios[b]
				}
			}
			for _, s := range res.Scalars {
				scs = append(scs, rungraph.Scalar{Name: s.Name, Level: s.Level.String(), Owner: s.Owner, Value: s.Value, Scenario: s.Scenario, Provenance: s.Provenance})
			}
		}
		for _, s := range scs {
			if match(s) {
				valued = true
				c.vals[i], c.has[i], c.prov[i] = s.Value, true, s.Provenance
				c.emptySumProof[i] = c.sum && emptyProof && s.Value == 0 && len(s.Provenance) == 0
				if levelHook != nil {
					c.vals[i] = levelHook(r.Rung.Name, c.node, c.vals[i])
				}
			}
		}
	}
	return nil
}

// bindingNote is the binding scenario a node output's notes read back (a
// solve's "Solve: on · 7 iterations · binding scenario 4 · …", which a
// period's results write in the node's notes, VB01_11b). A prior signed
// before that has no such note: its opening binding is not recorded.
func bindingNote(notes []string) (int, bool) {
	for _, n := range notes {
		_, rest, ok := strings.Cut(n, "binding scenario ")
		if !ok {
			continue
		}
		end := 0
		for end < len(rest) && rest[end] >= '0' && rest[end] <= '9' {
			end++
		}
		if end == 0 {
			continue
		}
		if k, err := strconv.Atoi(rest[:end]); err == nil {
			return k, true
		}
	}
	return 0, false
}

// flatSteps are the plan's steps by flattened id (a nested plan's steps
// "<nest>.<id>").
func flatSteps(p *plan.Plan, ns string) map[string]*plan.Step {
	out := map[string]*plan.Step{}
	for i := range p.Steps {
		s := &p.Steps[i]
		out[ns+s.ID] = s
		if s.Nested != nil && s.Nested.Loaded != nil {
			for k, v := range flatSteps(s.Nested.Loaded, ns+s.ID+".") {
				out[k] = v
			}
		}
	}
	return out
}

// endpointOnly reports whether a step's components are valued at the
// period's ends only: it reads a stress fan-out and the full ladder is off,
// or it reads the analysis of change (<step>@<rung>, IF1b), which no rung
// values (whatever aoc_full_components says).
func endpointOnly(steps map[string]*plan.Step, id string, full bool) bool {
	return readsLadder(steps, id, map[string]bool{}) || !full && readsStress(steps, id, map[string]bool{})
}

// readsLadder reports whether the step reads a rung of the analysis of
// change (plan.ReadRung), or reads a step that does, directly or through
// the steps it reads (every other read kind; a nested plan's step reads
// what its result reads).
func readsLadder(steps map[string]*plan.Step, id string, seen map[string]bool) bool {
	s := steps[id]
	if s == nil || seen[id] {
		return false
	}
	seen[id] = true
	if len(s.RungReads()) > 0 {
		return true
	}
	if r := nestedResult(id, s); r != "" && readsLadder(steps, r, seen) {
		return true
	}
	ns := ""
	if i := strings.LastIndex(id, "."); i >= 0 {
		ns = id[:i+1]
	}
	for _, r := range s.Reads() {
		if r.Kind != plan.ReadRung && readsLadder(steps, refID(steps, ns, r.Ref), seen) {
			return true
		}
	}
	return false
}

// readOn are the steps (flattened ids) a rung values although endpointOnly
// marks them: each step some step reads on that rung (<step>@<rung>), and
// what it reads, directly or through the steps it reads (IF1b).
func readOn(steps map[string]*plan.Step, rung string) map[string]bool {
	keep := map[string]bool{}
	var add func(id string)
	add = func(id string) {
		s := steps[id]
		if s == nil || keep[id] {
			return
		}
		keep[id] = true
		if r := nestedResult(id, s); r != "" {
			add(r)
		}
		ns := ""
		if i := strings.LastIndex(id, "."); i >= 0 {
			ns = id[:i+1]
		}
		for _, r := range s.Reads() {
			if r.Kind != plan.ReadRung {
				add(refID(steps, ns, r.Ref))
			}
		}
	}
	for id, s := range steps {
		ns := ""
		if i := strings.LastIndex(id, "."); i >= 0 {
			ns = id[:i+1]
		}
		for _, ref := range s.RungReads() {
			step, on, _ := plan.SplitRungRef(ref)
			if on == rung {
				add(refID(steps, ns, step))
			}
		}
	}
	return keep
}

// readsStress reports whether the step is a stress fan-out (per: stress)
// or reads one, directly or through the steps it reads (every read kind,
// plan.Step.Reads: of, uses, reads, by, a when's refs, from, a balances
// write's names): a component that would need the fan-out on every rung
// (EBS RM and LapC). A nested plan's step reads what its result reads.
func readsStress(steps map[string]*plan.Step, id string, seen map[string]bool) bool {
	s := steps[id]
	if s == nil || seen[id] {
		return false
	}
	seen[id] = true
	if s.Per == "stress" {
		return true
	}
	if r := nestedResult(id, s); r != "" && readsStress(steps, r, seen) {
		return true
	}
	ns := ""
	if i := strings.LastIndex(id, "."); i >= 0 {
		ns = id[:i+1]
	}
	for _, r := range s.Reads() {
		if readsStress(steps, refID(steps, ns, r.Ref), seen) {
			return true
		}
	}
	return false
}

// refID is the flattened step id a read names from the namespace ns: the
// step (id.part of a nested plan's step is that plan's step part).
func refID(steps map[string]*plan.Step, ns, ref string) string {
	id, part, _ := strings.Cut(ref, ".")
	if _, ok := steps[ns+id]; ok {
		id = ns + id
	}
	if t := steps[id]; t != nil && t.Kind == plan.KindPlan && part != "" {
		return id + "." + part
	}
	return id
}

// nestedResult is a nested plan step's result (the compiler's refStep):
// its plan's last step that is not a balances, pack or plan step, "" for
// another step.
func nestedResult(id string, s *plan.Step) string {
	if s.Kind != plan.KindPlan || s.Nested == nil || s.Nested.Loaded == nil {
		return ""
	}
	n := s.Nested.Loaded
	for i := len(n.Steps) - 1; i >= 0; i-- {
		if k := n.Steps[i].Kind; k != plan.KindBalances && k != plan.KindPack && k != plan.KindPlan {
			return id + "." + n.Steps[i].ID
		}
	}
	return ""
}

// driverOf is an endpoint component's unwind driver: the step its args'
// driver names (setting.<name> read from the basis's settings), "" when it
// names none.
func driverOf(s *plan.Step, settings map[string]any) string {
	if s.Derived == nil {
		return ""
	}
	d, _ := s.Derived.Args["driver"].(string)
	if name, ok := strings.CutPrefix(d, "setting."); ok {
		d, _ = settings[name].(string)
	}
	return d
}

// table builds the movements table and its defects.
func (lv *ladderValues) table() *Movements {
	m := &Movements{}
	n := len(lv.rungs)
	if n < 2 {
		return m
	}
	lv.resolveEndpointSums()
	if lv.resolveDeficits != nil {
		lv.resolveDeficits()
	}
	byScalar := map[string][]*component{}
	for _, c := range lv.comps {
		byScalar[c.scal.ID()] = append(byScalar[c.scal.ID()], c)
	}
	exp := slices.Index(lv.rungs, Expected)
	defect := func(c *component, what string) {
		m.Defects = append(m.Defects, compile.MissingInput{Basis: lv.basis, What: fmt.Sprintf("the analysis of change for %s, %s, %s: this is a defect, report it", c.name, c.own.text(), what), Nodes: []string{c.node}})
	}
	for _, c := range lv.comps {
		for _, why := range c.notes {
			m.Defects = append(m.Defects, compile.MissingInput{Basis: lv.basis, What: fmt.Sprintf("the analysis of change for %s, %s, has no value at a rung (%s)", c.name, c.own.text(), why), Nodes: []string{c.node}})
		}
		var rows []MovementRow
		var moves []move
		add := func(row string, v float64, bind int, note string) {
			r := MovementRow{Basis: c.own.basis, Entity: c.own.entity, Block: c.own.block, Unit: c.own.unit, Component: c.name, Row: row, Value: v, Note: note}
			if bind >= 0 {
				r.Binding = strconv.Itoa(bind)
			}
			rows = append(rows, r)
		}
		// addMove adds a movement row: its value, the exact quantity it
		// rounds (the sum of terms) and the rung transitions it spans.
		addMove := func(row string, terms []float64, from, to, bind int, note string) {
			v := 0.0
			for _, t := range terms {
				v += t
			}
			add(row, v, bind, note)
			moves = append(moves, move{row: row, value: v, terms: terms, from: from, to: to})
		}
		zero := func(i int) string {
			if c.has[i] {
				return ""
			}
			if i == 0 {
				return "not in the prior's results: opening taken as zero"
			}
			return "no value at " + lv.rungs[i] + ": taken as zero"
		}
		switched := func(i, j int) string {
			if c.bind[i] >= 0 && c.bind[j] >= 0 && c.bind[i] != c.bind[j] {
				return fmt.Sprintf("binding scenario changed from %d to %d", c.bind[i], c.bind[j])
			}
			return ""
		}
		open, close := c.vals[0], c.vals[n-1]
		openNote := zero(0)
		if c.solve && c.bind[0] < 0 {
			openNote = joinNotes(openNote, "opening binding not recorded")
		}
		add(Opening, open, c.bind[0], openNote)
		if c.end {
			unwind, note := 0.0, ""
			d := lv.driver(c, exp)
			switch {
			case c.endpointUnwind != nil:
				unwind = *c.endpointUnwind
				note = "sum of the endpoint components' genuine unwind"
			case d == nil:
				note = "no unwind: the step names no driver (args: driver) valued on every rung"
			case d[0] == 0:
				note = fmt.Sprintf("no unwind: the driver %s is zero at opening", c.drv)
			default:
				unwind = open*(d[1]/d[0]) - open
				note = fmt.Sprintf("the opening's run-off to the period's date by %s: opening × %s at expected / %s at opening, less opening", c.drv, c.drv, c.drv)
			}
			add(RowUnwind, unwind, -1, note)
			// The unwind and the rest span opening to closing together: the
			// unwind is a given; the rest is (closing − opening) − unwind,
			// rounded twice.
			moves = append(moves, move{row: RowUnwind, value: unwind, terms: []float64{unwind}, from: 0, to: 0})
			cmo := close - open
			other := cmo - unwind
			add(RowOtherEndpoint, other, -1, joinNotes(switched(0, n-1)))
			moves = append(moves, move{row: RowOtherEndpoint, value: other, terms: []float64{close, -open, -unwind}, from: 0, to: n - 1, inner: cmo})
		} else {
			for i := 1; i < n-1; i++ {
				addMove(lv.rungs[i], []float64{c.vals[i], -c.vals[i-1]}, i-1, i, c.bind[i], joinNotes(zero(i), switched(i-1, i), c.recompositionNote))
			}
			if c.mixed {
				unwind := 0.0
				if c.endpointUnwind != nil {
					unwind = *c.endpointUnwind
				}
				add(RowUnwind, unwind, -1, "carried endpoint components' unwind under the reconstruction policy")
				moves = append(moves, move{row: RowUnwind, value: unwind, terms: []float64{unwind}, from: 0, to: 0})
				delta := close - c.vals[n-2]
				other := delta - unwind
				note := c.recompositionNote + "; actual closing endpoint changes, with reconstruction rounding"
				if c.closingLiveChange != nil {
					note = fmt.Sprintf("%s; actual live closing change %.17g from deferred inputs %s; remaining actual endpoint changes, unwind and reconstruction rounding", c.recompositionNote, *c.closingLiveChange, strings.Join(c.closingProof.paths, "; "))
				}
				add(RowOtherEndpoint, other, -1, note)
				moves = append(moves, move{row: RowOtherEndpoint, value: other, terms: []float64{close, -c.vals[n-2], -unwind}, from: n - 2, to: n - 1, inner: delta})
			} else if len(lv.unassigned) > 0 {
				roles := make([]string, len(lv.unassigned))
				for i, r := range lv.unassigned {
					roles[i] = string(r)
				}
				addMove(RowOtherEndpoint, []float64{c.vals[n-1], -c.vals[n-2]}, n-2, n-1, -1, joinNotes("changes no rung makes: "+strings.Join(roles, ", "), switched(n-2, n-1)))
			}
		}
		add(Closing, close, c.bind[n-1], joinNotes(zero(n-1), c.closingOff))
		lv.name(c, rows)
		m.Rows = append(m.Rows, rows...)

		// The rows cover every rung transition, in order; opening plus the
		// movements less each movement's own rounding is closing, exactly;
		// and closing is the period's own value, to the bit.
		for _, gap := range lv.uncovered(moves) {
			defect(c, "has no row for the rung transition "+gap)
		}
		for _, mv := range moves {
			if !mv.rounded() {
				defect(c, fmt.Sprintf("row %s is %s, not its movement rounded", mv.row, strconv.FormatFloat(mv.value, 'g', -1, 64)))
			}
		}
		res := residual(open, moves, close)
		c.residual = &res
		if res != 0 {
			defect(c, "does not reconcile by "+strconv.FormatFloat(res, 'g', -1, 64))
		}
		if math.Float64bits(close) != math.Float64bits(c.base) {
			defect(c, fmt.Sprintf("does not reconcile with the period's own value by %s (closes at %s, not %s)", strconv.FormatFloat(close-c.base, 'g', -1, 64), strconv.FormatFloat(close, 'g', -1, 64), strconv.FormatFloat(c.base, 'g', -1, 64)))
		}
		// An entity's rung is its blocks' compose on that rung.
		if c.fn != "" {
			for i := range lv.rungs {
				if !c.has[i] || len(c.prov[i]) == 0 {
					continue
				}
				members, ok := lv.members(c, c.prov[i], i, byScalar)
				if !ok {
					continue
				}
				want, err := runner.Compose(c.fn, runner.ComposeArgs{Name: c.scal.Name, Level: c.scal.Level, Owner: c.scal.Owner, Scenario: c.scal.Scenario}, members)
				if err != nil || math.Float64bits(want.Value) != math.Float64bits(c.vals[i]) {
					defect(c, fmt.Sprintf("at %s is %s, not the %s of its blocks %s", lv.rungs[i], strconv.FormatFloat(c.vals[i], 'g', -1, 64), c.fn, strconv.FormatFloat(want.Value, 'g', -1, 64)))
				}
			}
		}
	}
	rowIndex := func(r string) int { return slices.Index(Rows, r) }
	sort.SliceStable(m.Rows, func(i, j int) bool {
		a, b := m.Rows[i], m.Rows[j]
		for _, p := range [][2]string{{a.Basis, b.Basis}, {a.Entity, b.Entity}, {a.Block, b.Block}, {a.Unit, b.Unit}, {a.Component, b.Component}} {
			if p[0] != p[1] {
				return p[0] < p[1]
			}
		}
		return rowIndex(a.Row) < rowIndex(b.Row)
	})
	m.Levels = componentLevelReadback(lv)
	return m
}

// members are the block-level scalars an entity's compose at rung i read
// (its provenance), with their values at that rung; false when one is not
// a block's component here.
func (lv *ladderValues) members(c *component, prov []string, i int, byScalar map[string][]*component) ([]runner.Scalar, bool) {
	out := make([]runner.Scalar, 0, len(prov))
	for _, id := range prov {
		cs := byScalar[id]
		if len(cs) != 1 || cs[0].scal.Level != runner.LevelBlock || !cs[0].has[i] {
			return nil, false
		}
		s := cs[0].scal
		s.Value = cs[0].vals[i]
		out = append(out, s)
	}
	return out, true
}

// driver is an endpoint component's driver at opening and at expected: the
// driver step's component of the same owner, or for an entity the sum of
// its blocks'; nil when there is none valued on both rungs.
func (lv *ladderValues) driver(c *component, exp int) []float64 {
	if c.drv == "" || exp < 0 {
		return nil
	}
	var d []float64
	var blocks [2]float64
	found := false
	for _, x := range lv.comps {
		if x.step != c.drv || x.end || x.scal.Scenario != c.scal.Scenario || !x.has[0] || !x.has[exp] {
			continue
		}
		if x.own == c.own {
			d = []float64{x.vals[0], x.vals[exp]}
		}
		if c.own.block == "" && c.own.unit == "" && x.own.entity == c.own.entity && x.own.block != "" && x.own.unit == "" {
			blocks[0] += x.vals[0]
			blocks[1] += x.vals[exp]
			found = true
		}
	}
	if d == nil && found {
		d = blocks[:]
	}
	return d
}

// name gives a component's rows their basis names: the names the plan maps
// to each row ("; " between several), else the row's own word; a name
// mapped to several rows says its total and its split on its first row.
func (lv *ladderValues) name(c *component, rows []MovementRow) {
	for i := range rows {
		r := &rows[i]
		if ns := lv.mapping.names[r.Row]; len(ns) > 0 {
			r.Name = strings.Join(ns, "; ")
		} else if r.Row == RowOtherEndpoint && c.end {
			r.Name = OtherEndpointLabel
		} else if r.Row == RowOtherEndpoint {
			r.Name = "changes no rung makes"
		} else {
			r.Name = r.Row
		}
	}
	for _, name := range lv.mapping.order {
		split := lv.mapping.rows[name]
		if len(split) < 2 {
			continue
		}
		total, first, got := 0.0, -1, []string{}
		for i, r := range rows {
			if r.Row != Opening && r.Row != Closing && slices.Contains(split, r.Row) {
				total += r.Value
				got = append(got, r.Row)
				if first < 0 {
					first = i
				}
			}
		}
		if first >= 0 {
			rows[first].Note = joinNotes(fmt.Sprintf("%s: total %s (%s)", name, strconv.FormatFloat(total, 'g', -1, 64), strings.Join(got, " + ")), rows[first].Note)
		}
	}
}

func joinNotes(notes ...string) string {
	var out []string
	for _, n := range notes {
		if n != "" {
			out = append(out, n)
		}
	}
	return strings.Join(out, "; ")
}

// move is one movement row as the residual check sees it: its value, the
// exact quantity it is the float64 rounding of (the sum of terms), and the
// rung transitions it spans (from → to; an unwind spans none). inner is
// other_endpoint's first rounding (closing − opening), 0 for the others.
type move struct {
	row      string
	value    float64
	terms    []float64
	from, to int
	inner    float64
}

// rounding is the movement's own rounding error, exactly: its value less
// the exact quantity it rounds.
func (m move) rounding() *big.Float {
	e := compile.ExactSum(m.value)
	return e.Sub(e, compile.ExactSum(m.terms...))
}

// rounded reports whether the value is the quantity rounded as computed:
// within half an ulp of it, or for other_endpoint of each of its two
// roundings.
func (m move) rounded() bool {
	bound := ulp(m.value) / 2
	if m.inner != 0 {
		bound += ulp(m.inner) / 2
	}
	e, _ := m.rounding().Float64()
	return math.Abs(e) <= bound
}

// uncovered are the rung transitions the movements leave out or repeat:
// the spans must chain from opening (0) to closing (the last rung), except
// the last transition (the last rung to closing, the same valuation by
// dedup) when no role is unassigned; a gap there is the residual's.
func (lv *ladderValues) uncovered(moves []move) []string {
	n := len(lv.rungs)
	at := 0
	var out []string
	for _, m := range moves {
		if m.from == m.to {
			continue
		}
		if m.from != at {
			out = append(out, fmt.Sprintf("%s → %s (the row %s starts at %s)", lv.rungs[at], lv.rungs[min(at+1, n-1)], m.row, lv.rungs[m.from]))
		}
		at = m.to
	}
	end := n - 1
	if len(lv.unassigned) == 0 && at == n-2 {
		end = n - 2
	}
	if at != end {
		out = append(out, fmt.Sprintf("%s → %s", lv.rungs[at], lv.rungs[n-1]))
	}
	return out
}

// residual is opening + Σ movements − Σ their own roundings − closing,
// exactly: zero when the rows are the rungs' differences, each rounded
// once (twice for other_endpoint), and chain to closing.
func residual(open float64, moves []move, close float64) float64 {
	sum := compile.ExactSum(open, -close)
	for _, m := range moves {
		sum.Add(sum, compile.ExactSum(m.value))
		sum.Sub(sum, m.rounding())
	}
	res, _ := sum.Float64()
	if res == 0 && sum.Sign() != 0 {
		res = math.Copysign(math.SmallestNonzeroFloat64, float64(sum.Sign()))
	}
	return res
}

func ulp(x float64) float64 {
	x = math.Abs(x)
	return math.Nextafter(x, math.Inf(1)) - x
}
