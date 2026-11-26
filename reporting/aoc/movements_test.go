package aoc

import (
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// blockPlan is ladderPlan with the PV per block, so the entity's total is
// the sum of its blocks' rows.
var blockPlan = strings.Replace(ladderPlan, "{id: pv, kind: derived,", "{id: pv, kind: derived, per: block,", 1)

// movementsPinned is movements.csv on VB01_8a's fixture (blockPlan). The
// values are compared to 1e-9 relative (an arm64 build may fuse a product
// into the PV); every other column exactly.
const movementsPinned = `basis,entity,block,unit,component,row,name,value,binding,note
t,re_bm,,,total,opening,opening,-2.4199095412583426e+06,,
t,re_bm,,,total,model_setup,model_setup,0,,
t,re_bm,,,total,expected,Expected roll-forward,33192.05478386581,,
t,re_bm,,,total,new_business,new_business,-69586.39383311477,,
t,re_bm,,,total,experience_liability,experience_liability,-27848.36105250381,,
t,re_bm,,,total,experience_asset,experience_asset,0,,
t,re_bm,,,total,non_economic,non_economic,-104857.29746008012,,
t,re_bm,,,total,economic,economic,46285.20607213769,,
t,re_bm,,,total,closing,closing,-2.5427243327480378e+06,,
t,re_bm,general,,pv,opening,opening,-2.4199095412583426e+06,,
t,re_bm,general,,pv,model_setup,model_setup,0,,
t,re_bm,general,,pv,expected,Expected roll-forward,33192.05478386581,,
t,re_bm,general,,pv,new_business,new_business,-69586.39383311477,,
t,re_bm,general,,pv,experience_liability,experience_liability,-27848.36105250381,,
t,re_bm,general,,pv,experience_asset,experience_asset,0,,
t,re_bm,general,,pv,non_economic,non_economic,-104857.29746008012,,
t,re_bm,general,,pv,economic,economic,46285.20607213769,,
t,re_bm,general,,pv,closing,closing,-2.5427243327480378e+06,,
`

func readCSV(t *testing.T, b []byte) [][]string {
	t.Helper()
	rows, err := yamlx.NewCSVReader(strings.NewReader(string(b))).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func movementsOf(t *testing.T, c *chain) *Movements {
	t.Helper()
	base, rungs, rep := c.ladder(t)
	l, err := base.Ladder("t")
	if err != nil {
		t.Fatal(err)
	}
	m, err := BuildMovements(base, l, rungs, rep)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// movements.csv on VB01_8a's fixture: pinned; every component reconciles
// (no defect); the entity's rows are its block's.
func TestMovements(t *testing.T) {
	m := movementsOf(t, newChain(t, blockPlan, ""))
	if len(m.Defects) != 0 {
		t.Fatalf("defects %+v", m.Defects)
	}
	got, want := readCSV(t, m.Bytes()), readCSV(t, []byte(movementsPinned))
	if len(got) != len(want) {
		t.Fatalf("%d rows, want %d:\n%s", len(got), len(want), m.Bytes())
	}
	for i := range want {
		for j := range want[i] {
			if j == 7 && i > 0 {
				g, _ := yamlx.ParseFinite(got[i][j])
				w, _ := yamlx.ParseFinite(want[i][j])
				if math.Abs(g-w) > 1e-9*math.Max(1, math.Abs(w)) {
					t.Errorf("row %d value %s, want %s", i, got[i][j], want[i][j])
				}
			} else if got[i][j] != want[i][j] {
				t.Errorf("row %d column %s %q, want %q", i, want[0][j], got[i][j], want[i][j])
			}
		}
	}
	// Opening plus the movements is closing, exactly, per component; the
	// entity's movement on each row is its block's.
	sums := map[string]float64{}
	byRow := map[string]map[string]float64{}
	for _, r := range m.Rows {
		k := r.Entity + "/" + r.Block + "/" + r.Component
		if byRow[r.Row] == nil {
			byRow[r.Row] = map[string]float64{}
		}
		byRow[r.Row][k] = r.Value
		if r.Row != Closing {
			sums[k] += r.Value
		}
	}
	for k, s := range sums {
		if c := byRow[Closing][k]; s != c {
			t.Errorf("%s: opening + movements %v, closing %v", k, s, c)
		}
	}
	for row, vs := range byRow {
		if vs["re_bm//total"] != vs["re_bm/general/pv"] {
			t.Errorf("%s: entity %v, its block %v", row, vs["re_bm//total"], vs["re_bm/general/pv"])
		}
	}
	dir := t.TempDir()
	if err := m.Write(dir); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(dir, MovementsFile)); err != nil || string(b) != string(m.Bytes()) {
		t.Errorf("movements.csv %q, %v", b, err)
	}
}

// A deliberately broken rung blocks sign-off: a block's closing read 0.01
// off the period's own value, and a block's non_economic value 0.01 off the
// one its entity's sum was built from.
func TestMovementsBrokenRung(t *testing.T) {
	c := newChain(t, blockPlan, "")
	for _, k := range []struct{ rung, want string }{
		{Closing, "the analysis of change for pv, block general, does not reconcile with the period's own value by 0.00999"},
		{NonEconomic, "the analysis of change for total, entity re_bm, at non_economic is"},
	} {
		levelHook = func(rung, node string, v float64) float64 {
			if rung == k.rung && node == "t/pv/block=general" {
				return v + 0.01
			}
			return v
		}
		m := movementsOf(t, c)
		levelHook = nil
		var req compile.Requirements
		m.AddTo(&req)
		if req.Empty() {
			t.Fatalf("%s broken: no requirement, sign-off would not wait", k.rung)
		}
		text := strings.Join(req.Sentences(), "\n")
		if !strings.Contains(text, k.want) || !strings.Contains(text, "this is a defect, report it") {
			t.Errorf("%s broken: requirements %s", k.rung, text)
		}
	}
}

// rungsAll is the canonical order's names.
func rungsAll() []string {
	var out []string
	for _, r := range Canonical {
		out = append(out, r.Name)
	}
	return out
}

// comp is a block component through the canonical rungs by hand.
func comp(name, block string, vals []float64) *component {
	c := &component{node: "x/" + name + "/block=" + block, own: owner{basis: "x", entity: "e", block: block}, name: name, step: name,
		scal: runner.Scalar{Name: name, Level: runner.LevelBlock, Owner: block}, vals: vals, base: vals[len(vals)-1]}
	for range vals {
		c.has, c.bind, c.prov = append(c.has, true), append(c.bind, -1), append(c.prov, nil)
	}
	return c
}

func rowsOf(m *Movements, component string) map[string]MovementRow {
	out := map[string]MovementRow{}
	for _, r := range m.Rows {
		if r.Component == component {
			out[r.Row] = r
		}
	}
	return out
}

// A component valued at the period's ends only: its unwind is the
// opening's run-off by its driver, the rest "all other changes"; with the
// full ladder it has a row per rung and no other_endpoint.
func TestMovementsEndpointUnwind(t *testing.T) {
	//                 opening model  expected nb   exp_l exp_a  non_e  econ   closing
	bel := comp("bel", "b1", []float64{1000, 1000, 900, 950, 960, 960, 990, 1010, 1010})
	rm := comp("rm", "b1", []float64{100, 101, 95, 99, 98, 98, 120, 130, 130})
	rm.end, rm.drv = true, "bel"
	lv := &ladderValues{basis: "x", rungs: rungsAll(), comps: []*component{bel, rm}}
	m := lv.table()
	if len(m.Defects) != 0 {
		t.Fatalf("defects %+v", m.Defects)
	}
	r := rowsOf(m, "rm")
	var rows []string
	for _, x := range m.Rows {
		if x.Component == "rm" {
			rows = append(rows, x.Row)
		}
	}
	if got := strings.Join(rows, ","); got != "opening,unwind,other_endpoint,closing" {
		t.Fatalf("rm rows %s", got)
	}
	// By hand: 100 × 900 / 1000 − 100 = −10; the rest 130 − 100 + 10 = 40.
	if r[RowUnwind].Value != -10 || r[RowOtherEndpoint].Value != 40 {
		t.Errorf("unwind %v, other %v; want -10, 40", r[RowUnwind].Value, r[RowOtherEndpoint].Value)
	}
	if r[RowOtherEndpoint].Name != OtherEndpointLabel {
		t.Errorf("other_endpoint named %q", r[RowOtherEndpoint].Name)
	}
	if len(rowsOf(m, "bel")) != 9 {
		t.Errorf("bel rows %v", rowsOf(m, "bel"))
	}

	// The full ladder: rm a component like any other.
	rm.end = false
	m = lv.table()
	r = rowsOf(m, "rm")
	if _, ok := r[RowOtherEndpoint]; ok || len(r) != 9 || r[NonEconomic].Value != 22 {
		t.Errorf("full ladder rows %+v", r)
	}

	// Which steps are valued at the ends only: those reading a stress
	// fan-out, unless the full ladder is on.
	steps := map[string]*plan.Step{
		"bel":      {ID: "bel", Kind: "derived"},
		"stresses": {ID: "stresses", Kind: "run", Per: "stress"},
		"lapc":     {ID: "lapc", Kind: "derived", Of: []string{"stresses.lapse_up"}},
		"bscr":     {ID: "bscr", Kind: "compose", Of: []string{"stresses"}, Compose: &plan.ComposeStep{Fn: "correlation"}},
		"rm":       {ID: "rm", Kind: "derived", Of: []string{"bscr"}, Derived: &plan.DerivedStep{Fn: "cost_of_capital", Args: map[string]any{"driver": "setting.rm_driver"}}},
		"tp":       {ID: "tp", Kind: "compose", Of: []string{"bel", "rm"}, Compose: &plan.ComposeStep{Fn: "sum"}},
	}
	for id, want := range map[string]bool{"bel": false, "lapc": true, "bscr": true, "rm": true, "tp": true} {
		if got := endpointOnly(steps, id, false); got != want {
			t.Errorf("%s endpoint only %v, want %v", id, got, want)
		}
		if endpointOnly(steps, id, true) {
			t.Errorf("%s endpoint only with the full ladder", id)
		}
	}
	if d := driverOf(steps["rm"], map[string]any{"rm_driver": "bel"}); d != "bel" {
		t.Errorf("driver %q", d)
	}
}

// An LDTI-shaped mapping: one name on two rows shows its total and split;
// several names on one row; a regime row with no canonical home on
// other_endpoint with its own name.
func TestMovementsMapping(t *testing.T) {
	p := &plan.Plan{File: "plan.yaml", Movements: []plan.Movement{
		{Name: "Expected", Rows: []string{"expected_movement"}},
		{Name: "Retrospective unlock", Rows: []string{"experience_liability", "non_economic"}},
		{Name: "Effect of changes in discount rate", Rows: []string{"economic"}},
		{Name: "Interest accretion", Rows: []string{"economic"}},
		{Name: "DAC amortisation", Rows: []string{"other_endpoint"}},
	}}
	mp, err := mappingOf(p)
	if err != nil {
		t.Fatal(err)
	}
	lfpb := comp("lfpb", "b1", []float64{1000, 1000, 900, 950, 960, 960, 990, 1010, 1010})
	dac := comp("dac", "b1", []float64{50, 50, 48, 49, 49, 49, 47, 47, 60})
	dac.end = true
	m := (&ladderValues{basis: "x", rungs: rungsAll(), mapping: mp, comps: []*component{lfpb, dac}}).table()
	if len(m.Defects) != 0 {
		t.Fatalf("defects %+v", m.Defects)
	}
	r := rowsOf(m, "lfpb")
	if r[Expected].Name != "Expected" || r[ExperienceLiability].Name != "Retrospective unlock" || r[NonEconomic].Name != "Retrospective unlock" {
		t.Errorf("names %+v", r)
	}
	if n := r[ExperienceLiability].Note; n != "Retrospective unlock: total 40 (experience_liability + non_economic)" {
		t.Errorf("split note %q", n)
	}
	if r[NonEconomic].Note != "" {
		t.Errorf("the total is said once: %q", r[NonEconomic].Note)
	}
	if r[Economic].Name != "Effect of changes in discount rate; Interest accretion" {
		t.Errorf("economic named %q", r[Economic].Name)
	}
	if d := rowsOf(m, "dac"); d[RowOtherEndpoint].Name != "DAC amortisation" || d[RowOtherEndpoint].Value != 10 {
		t.Errorf("dac %+v", d[RowOtherEndpoint])
	}
	p.Movements = append(p.Movements, plan.Movement{Name: "FX", Rows: []string{"currency"}})
	if _, err := mappingOf(p); err == nil || !strings.Contains(err.Error(), `FX: "currency" is not a canonical row`) {
		t.Errorf("unknown row: %v", err)
	}
}

// The binding scenario per rung; a switch noted on the row where it happens.
func TestMovementsBindingSwitch(t *testing.T) {
	bel := comp("bel_sba", "b1", []float64{1000, 1000, 900, 950, 960, 970, 990, 1010, 1010})
	bel.bind = []int{4, 4, 4, 4, 4, 4, 4, 7, 7}
	m := (&ladderValues{basis: "x", rungs: rungsAll(), comps: []*component{bel}}).table()
	r := rowsOf(m, "bel_sba")
	if r[Expected].Binding != "4" || r[Economic].Binding != "7" || r[Closing].Binding != "7" {
		t.Errorf("binding %+v", r)
	}
	if r[Economic].Note != "binding scenario changed from 4 to 7" {
		t.Errorf("economic note %q", r[Economic].Note)
	}
	for _, x := range m.Rows {
		if x.Row != Economic && strings.Contains(x.Note, "binding") {
			t.Errorf("%s noted %q", x.Row, x.Note)
		}
	}
}

// The residual is exact: each movement's own rounding is taken out, so a
// one-ulp gap is a defect (QA's cases: closing one ulp off the last rung,
// where Σ ulp/2 would have hidden it).
func TestMovementsResidual(t *testing.T) {
	v := 1048575.5
	for name, vals := range map[string][]float64{
		"one ulp above": {0, 0, 0, 1048576.5, v, v, v, v, math.Nextafter(v, math.Inf(1))},
		"one ulp below": {0, 0, 0, 2.5e6, 1.5e6, 1.5e6, 1.5e6, 1.525e6, math.Nextafter(1.525e6, 0)},
	} {
		c := comp("bel", "b1", vals) // its base is its closing: only the residual can catch it
		m := (&ladderValues{basis: "x", rungs: rungsAll(), comps: []*component{c}}).table()
		if len(m.Defects) != 1 || !strings.Contains(m.Defects[0].What, "the analysis of change for bel, block b1, does not reconcile by") {
			t.Errorf("%s: defects %+v", name, m.Defects)
		}
	}
	// Values whose differences round: no defect, every row its own rounding.
	c := comp("bel", "b1", []float64{-2.4199095412583426e+06, 0.1 + 0.2, 1e-300, 3.3e6, -7.1, 1e16 + 2, 1e16 + 4, 0.3, 0.3})
	end := comp("rm", "b1", []float64{0.1, 1, 1, 1, 1, 1, 1, 1e17 + 0.7, 1e17 + 0.7})
	end.end = true
	m := (&ladderValues{basis: "x", rungs: rungsAll(), comps: []*component{c, end}}).table()
	if len(m.Defects) != 0 {
		t.Errorf("rounding differences: defects %+v", m.Defects)
	}
	// A movement 0.01 off is not its movement rounded (the residual takes
	// each row's own rounding out, so the row check catches it); a row
	// missing is a gap.
	if (move{value: 1.01, terms: []float64{2, -1}}).rounded() {
		t.Error("a value 0.01 off counts as rounded")
	}
	lv := &ladderValues{rungs: rungsAll()}
	gap := []move{{from: 0, to: 1}, {from: 2, to: 3}}
	if u := lv.uncovered(gap); len(u) == 0 || !strings.Contains(u[0], "model_setup → expected") {
		t.Errorf("uncovered %v", u)
	}
	// In the table: a closing that is not the base's.
	c = comp("bel", "b1", []float64{1, 1, 2, 2, 2, 2, 2, 3, 3})
	c.base = 3.01
	m = (&ladderValues{basis: "x", rungs: rungsAll(), comps: []*component{c}}).table()
	if len(m.Defects) != 1 || !strings.Contains(m.Defects[0].What, "does not reconcile with the period's own value") {
		t.Errorf("defects %+v", m.Defects)
	}
	if !slices.Equal(m.Defects[0].Nodes, []string{c.node}) {
		t.Errorf("nodes %v", m.Defects[0].Nodes)
	}
}

// The opening's binding scenario is read from the prior's notes when they
// carry it, and a switch at model_setup is noted there; a solve whose
// opening carries none says so.
func TestMovementsOpeningBinding(t *testing.T) {
	dir := t.TempDir()
	node := "x/bel_sba/block=b1"
	out := &rungraph.NodeOutput{Engine: "test", Scalars: []rungraph.Scalar{{Name: "bel_sba", Level: "block", Owner: "b1", Value: 1000}},
		Notes: []string{"Solve: on · 7 iterations · binding scenario 4 · coupled lines re-projected 0 times"}}
	if err := rungraph.WriteOutput(dir, node, out); err != nil {
		t.Fatal(err)
	}
	c := &component{node: node, scal: runner.Scalar{Name: "bel_sba", Level: runner.LevelBlock, Owner: "b1"}}
	if err := c.read([]RungGraph{{Rung: Rung{Name: Opening}, Results: dir}}, nil); err != nil {
		t.Fatal(err)
	}
	if !c.has[0] || c.vals[0] != 1000 || c.bind[0] != 4 || !c.solve {
		t.Fatalf("opening read %+v", c)
	}
	bel := comp("bel_sba", "b1", []float64{1000, 1000, 900, 950, 960, 970, 990, 1010, 1010})
	bel.bind, bel.solve = []int{4, 7, 7, 7, 7, 7, 7, 7, 7}, true
	r := rowsOf((&ladderValues{basis: "x", rungs: rungsAll(), comps: []*component{bel}}).table(), "bel_sba")
	if r[Opening].Binding != "4" || r[ModelSetup].Binding != "7" || r[ModelSetup].Note != "binding scenario changed from 4 to 7" {
		t.Errorf("rows %+v", r)
	}
	bel.bind[0] = -1
	r = rowsOf((&ladderValues{basis: "x", rungs: rungsAll(), comps: []*component{bel}}).table(), "bel_sba")
	if r[Opening].Binding != "" || r[Opening].Note != "opening binding not recorded" || r[ModelSetup].Note != "" {
		t.Errorf("unrecorded opening %+v", r)
	}
}

// entity is an entity component composed by fn of its blocks' pv on each
// rung, as runner.Compose builds it.
func entity(t *testing.T, fn string, blocks ...*component) *component {
	t.Helper()
	n := len(blocks[0].vals)
	e := &component{node: "x/total", own: owner{basis: "x", entity: "e"}, name: "total", step: "total", fn: fn,
		scal: runner.Scalar{Name: "total", Level: runner.LevelEntity, Owner: "e"}}
	for i := 0; i < n; i++ {
		var members []runner.Scalar
		for _, b := range blocks {
			s := b.scal
			s.Value = b.vals[i]
			members = append(members, s)
		}
		out, err := runner.Compose(fn, runner.ComposeArgs{Name: "total", Level: runner.LevelEntity, Owner: "e"}, members)
		if err != nil {
			t.Fatal(err)
		}
		e.vals, e.has, e.bind, e.prov = append(e.vals, out.Value), append(e.has, true), append(e.bind, -1), append(e.prov, out.Provenance)
	}
	e.base = e.vals[n-1]
	return e
}

// A two-block entity under sum and under sum_no_offset: recomposed to the
// bit on every rung; the entity's movement is its blocks' (sum) or their
// floored values' (sum_no_offset); a broken member is a defect.
func TestMovementsEntityOfBlocks(t *testing.T) {
	for _, fn := range []string{"sum", "sum_no_offset"} {
		b1 := comp("pv", "b1", []float64{0.1, 0.1, 0.2, 0.3, 0.35, 0.35, 0.4, 0.45, 0.45})
		b2 := comp("pv", "b2", []float64{1e6 / 3, 1e6 / 3, -5, -3, 2, 2, 7.7, 1e6 / 7, 1e6 / 7}) // a surplus on some rungs
		e := entity(t, fn, b1, b2)
		lv := &ladderValues{basis: "x", rungs: rungsAll(), comps: []*component{b1, b2, e}}
		m := lv.table()
		if len(m.Defects) != 0 {
			t.Fatalf("%s: defects %+v", fn, m.Defects)
		}
		floor := func(v float64) float64 {
			if fn == "sum_no_offset" {
				return max(v, 0)
			}
			return v
		}
		var er, r1, r2 map[string]float64 = map[string]float64{}, map[string]float64{}, map[string]float64{}
		for _, r := range m.Rows {
			switch {
			case r.Block == "" && r.Component == "total":
				er[r.Row] = r.Value
			case r.Block == "b1":
				r1[r.Row] = r.Value
			case r.Block == "b2":
				r2[r.Row] = r.Value
			}
		}
		for i := 1; i < len(lv.rungs)-1; i++ {
			row := lv.rungs[i]
			want := (floor(b1.vals[i]) - floor(b1.vals[i-1])) + (floor(b2.vals[i]) - floor(b2.vals[i-1]))
			if math.Abs(er[row]-want) > 1e-9 {
				t.Errorf("%s %s: entity %v, blocks %v", fn, row, er[row], want)
			}
			if fn == "sum" && math.Abs(er[row]-(r1[row]+r2[row])) > 1e-9 {
				t.Errorf("sum %s: entity %v, block rows %v + %v", row, er[row], r1[row], r2[row])
			}
		}
		// A broken member: b2's non_economic 0.01 off what the entity was
		// composed from.
		b2.vals[6] += 0.01
		m = lv.table()
		found := false
		for _, d := range m.Defects {
			if strings.Contains(d.What, "the analysis of change for total, entity e, at non_economic is") && strings.Contains(d.What, "not the "+fn+" of its blocks") {
				found = true
			}
		}
		if !found {
			t.Errorf("%s broken member: defects %+v", fn, m.Defects)
		}
	}
}
