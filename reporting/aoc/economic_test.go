package aoc

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/reporting/plan"
	"github.com/actuarigo/actuarigo/scenarios"
)

// splitPlan is a one-block plan valued on two curves of the market
// snapshot, the risk-free one (rf_curve: flat_test) and another
// (upward_test), with the economic change in two steps (CL1c).
const splitPlan = `format_version: 1
regime: t
settings:
  - {name: rf_curve, kind: text, values_from: market.curves, label: Risk-free curve}
steps:
  - {id: market, kind: snapshot, source: market}
  - {id: base, kind: run}
  - {id: pv, kind: derived, per: block, fn: pv_at_curve, of: [base], args: {curve: market.setting.rf_curve}}
  - {id: pv_spread, kind: derived, per: block, fn: pv_at_curve, of: [base], args: {curve: market.upward_test}}
  - {id: total, kind: compose, fn: sum, level: entity, of: [pv, pv_spread]}
movements:
  - {name: Expected roll-forward, row: expected_movement}
  - {name: Risk-free rate update, row: economic_risk_free, curves: [setting.rf_curve]}
  - {name: Spread update, row: economic_spreads}
`

// onePlan is splitPlan with the economic change in one step, as before.
var onePlan = strings.Replace(splitPlan, "  - {name: Risk-free rate update, row: economic_risk_free, curves: [setting.rf_curve]}\n  - {name: Spread update, row: economic_spreads}\n", "  - {name: Economic, row: economic}\n", 1)

const splitSettings = "settings:\n  rf_curve: flat_test\n"

func totalsOf(t *testing.T, c *chain) (map[string]float64, []RungGraph, *Movements) {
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
	if len(m.Defects) != 0 {
		t.Fatalf("defects %+v", m.Defects)
	}
	out := map[string]float64{}
	for _, r := range rungs {
		out[r.Rung.Name] = total(t, r, rep)
	}
	return out, rungs, m
}

// The economic change in two steps adds up to the one step: the spread
// update's inputs are the one-step economic rung's, so its value is the
// economic rung's to the bit; every other rung, and every other row of
// movements.csv, is the one-step ladder's; the two rows add up to the
// economic row for every component, entity and block.
func TestEconomicTwoSteps(t *testing.T) {
	market := func(s string) string {
		s = strings.Replace(s, "values: {1y: 0.04, 10y: 0.04}", "values: {1y: 0.045, 10y: 0.045}", 1)
		return strings.Replace(s, "values: {1y: 0.02, 5y: 0.03, 10y: 0.04}", "values: {1y: 0.025, 5y: 0.035, 10y: 0.05}", 1)
	}
	split, srungs, sm := totalsOf(t, newChainWith(t, chainOpts{plan: splitPlan, settings: splitSettings, market: market}))
	one, orungs, om := totalsOf(t, newChainWith(t, chainOpts{plan: onePlan, settings: splitSettings, market: market}))
	var names []string
	for _, r := range srungs {
		names = append(names, r.Rung.Name)
	}
	if got := strings.Join(names, ","); got != "opening,model_setup,expected,new_business,experience_liability,experience_asset,non_economic,economic_risk_free,economic_spreads,closing" {
		t.Fatalf("order %s", got)
	}
	// The two chains differ in their plan file only.
	if d := Differs(rung(t, srungs, EconomicSpreads).Inputs, rung(t, orungs, Economic).Inputs); len(d) != 1 || d[0] != "plan" {
		t.Errorf("the spread update's inputs differ from the economic rung's in %v", d)
	}
	if split[EconomicSpreads] != one[Economic] {
		t.Errorf("after the spread update %.17g, after economic %.17g", split[EconomicSpreads], one[Economic])
	}
	for name, v := range one {
		if name != Economic && split[name] != v {
			t.Errorf("%s: %.17g split, %.17g in one step", name, split[name], v)
		}
	}
	if split[EconomicRiskFree] == split[NonEconomic] || split[EconomicRiskFree] == split[EconomicSpreads] {
		t.Errorf("both curves moved, yet a step moved nothing: %v", split)
	}
	// The risk-free rate update moves the risk-free curve only.
	if n := strings.Join(rung(t, srungs, EconomicRiskFree).Notes, "; "); !strings.Contains(n, "the risk-free entries of model/market/snapshot.yaml (curve flat_test) from the period's; kept until the spread update: curve upward_test") {
		t.Errorf("risk-free notes %q", n)
	}
	type key struct{ entity, block, comp string }
	oneRows := map[key]map[string]MovementRow{}
	for _, r := range om.Rows {
		k := key{r.Entity, r.Block, r.Component}
		if oneRows[k] == nil {
			oneRows[k] = map[string]MovementRow{}
		}
		oneRows[k][r.Row] = r
	}
	seen := map[key]map[string]MovementRow{}
	for _, r := range sm.Rows {
		k := key{r.Entity, r.Block, r.Component}
		if seen[k] == nil {
			seen[k] = map[string]MovementRow{}
		}
		seen[k][r.Row] = r
		if r.Row == EconomicRiskFree || r.Row == EconomicSpreads {
			continue
		}
		if o, ok := oneRows[k][r.Row]; !ok || o != r {
			t.Errorf("%v %s: %+v split, %+v in one step", k, r.Row, r, o)
		}
	}
	if len(seen) != len(oneRows) || len(sm.Rows) != len(om.Rows)+len(oneRows) {
		t.Errorf("%d rows over %d components split, %d over %d in one step", len(sm.Rows), len(seen), len(om.Rows), len(oneRows))
	}
	for k, rows := range seen {
		rf, sp, eco := rows[EconomicRiskFree], rows[EconomicSpreads], oneRows[k][Economic]
		if rf.Name != "Risk-free rate update" || sp.Name != "Spread update" {
			t.Errorf("%v: names %q, %q", k, rf.Name, sp.Name)
		}
		if math.Abs(rf.Value+sp.Value-eco.Value) > 1e-9*math.Max(1, math.Abs(eco.Value)) {
			t.Errorf("%v: %.17g + %.17g is not the economic step's %.17g", k, rf.Value, sp.Value, eco.Value)
		}
	}
	if !strings.Contains(string(sm.Bytes()), ",total,economic_risk_free,Risk-free rate update,") || strings.Contains(string(sm.Bytes()), ",economic,") {
		t.Errorf("movements.csv:\n%s", sm.Bytes())
	}
}

// A close whose curves differ from the earlier close's in the risk-free
// curve only has a zero spread update, and the reverse a zero risk-free
// rate update (the expected rung keeps the earlier close's curves, CL6).
func TestEconomicStepZero(t *testing.T) {
	for _, tc := range []struct {
		name, was, values, zero, moves string
	}{
		{"risk-free only", "{1y: 0.04, 10y: 0.04}", "{1y: 0.05, 10y: 0.05}", EconomicSpreads, EconomicRiskFree},
		{"spread only", "{1y: 0.02, 5y: 0.03, 10y: 0.04}", "{1y: 0.03, 5y: 0.04, 10y: 0.05}", EconomicRiskFree, EconomicSpreads},
	} {
		t.Run(tc.name, func(t *testing.T) {
			market := func(s string) string { return strings.Replace(s, "values: "+tc.was, "values: "+tc.values, 1) }
			v, rungs, m := totalsOf(t, newChainWith(t, chainOpts{plan: splitPlan, settings: splitSettings, market: market}))
			before := map[string]string{EconomicRiskFree: NonEconomic, EconomicSpreads: EconomicRiskFree}
			if v[tc.zero] != v[before[tc.zero]] {
				t.Errorf("%s moved %.17g", tc.zero, v[tc.zero]-v[before[tc.zero]])
			}
			if v[tc.moves] == v[before[tc.moves]] {
				t.Errorf("%s moved nothing", tc.moves)
			}
			if v[EconomicSpreads] != v[Closing] {
				t.Errorf("spread update %.17g, closing %.17g", v[EconomicSpreads], v[Closing])
			}
			for _, r := range m.Rows {
				if r.Row == tc.zero && r.Value != 0 {
					t.Errorf("%s/%s row %s: %.17g", r.Block, r.Component, r.Row, r.Value)
				}
			}
			if u := Unassigned(rungs); len(u) != 0 {
				t.Errorf("unassigned roles %v", u)
			}
		})
	}
}

// A plan names the economic change as one step or as two, never both; the
// risk-free step names its curves; aoc_order takes the plan's form.
func TestEconomicSplitRefused(t *testing.T) {
	rf := plan.Movement{Name: "Risk-free rate update", Rows: []string{EconomicRiskFree}, Curves: []string{"rf_curve"}}
	sp := plan.Movement{Name: "Spread update", Rows: []string{EconomicSpreads}}
	eco := plan.Movement{Name: "Economic", Rows: []string{Economic}}
	for _, c := range []struct {
		moves    []plan.Movement
		settings map[string]any
		want     string
	}{
		{[]plan.Movement{eco, rf}, nil, "the economic change is one step (economic) or two (economic_risk_free, then economic_spreads), not both"},
		{[]plan.Movement{{Name: "Market", Rows: []string{Economic, EconomicSpreads}}}, nil, "not both"},
		{[]plan.Movement{{Name: "Risk-free rate update", Rows: []string{EconomicRiskFree}}, sp}, nil, "economic_risk_free: name the settings of the risk-free curves"},
		{[]plan.Movement{{Name: "Economic", Rows: []string{Economic}, Curves: []string{"rf_curve"}}}, nil, `movement "Economic": curves: names the risk-free curves of the economic_risk_free row only`},
		{[]plan.Movement{sp, rf}, nil, "economic_risk_free must come before economic_spreads"},
		{[]plan.Movement{rf, sp}, map[string]any{SettingOrder: []any{"opening", "model_setup", "expected", "new_business", "experience_liability", "experience_asset", "non_economic", "economic", "closing"}}, "this basis values the economic change in two steps: name economic_risk_free and economic_spreads in place of economic"},
		{nil, map[string]any{SettingOrder: []any{"opening", "model_setup", "expected", "new_business", "experience_liability", "experience_asset", "non_economic", "economic_risk_free", "economic_spreads", "closing"}}, "this basis values the economic change in one step: name economic in place of economic_risk_free and economic_spreads"},
		{nil, map[string]any{SettingOrder: []any{"opening", "model_setup", "expected", "new_business", "experience_liability", "experience_asset", "non_economic", "economic", "economic_spreads", "closing"}}, "not both"},
	} {
		p := &plan.Plan{Regime: "t", File: "plan.yaml", Movements: c.moves}
		if _, err := LadderOf(p, c.settings); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v %v: err = %v, want %q", c.moves, c.settings, err, c.want)
		}
	}
	// Either step named alone puts the other in its canonical place, and
	// aoc_order may move the two, the risk-free update first.
	p := &plan.Plan{Regime: "t", File: "plan.yaml", Movements: []plan.Movement{rf}}
	order := []any{"opening", "model_setup", "expected", "new_business", "experience_liability", "experience_asset", "economic_risk_free", "economic_spreads", "non_economic", "closing"}
	for _, settings := range []map[string]any{nil, {SettingOrder: order}} {
		l, err := LadderOf(p, settings)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, r := range l.Rungs {
			names = append(names, r.Name)
		}
		want := "opening,model_setup,expected,new_business,experience_liability,experience_asset,non_economic,economic_risk_free,economic_spreads,closing"
		if settings != nil {
			want = "opening,model_setup,expected,new_business,experience_liability,experience_asset,economic_risk_free,economic_spreads,non_economic,closing"
		}
		if got := strings.Join(names, ","); got != want || strings.Join(l.RiskFree, ",") != "rf_curve" {
			t.Errorf("order %s, risk-free %v", got, l.RiskFree)
		}
	}
}

// The shipped plans: EBS values the economic change in two steps, its
// risk-free curves the SBA's, the risk margin's and the standard
// approach's discount curve (CL6b); US statutory in one.
func TestShippedEconomicSteps(t *testing.T) {
	for _, c := range []struct{ file, want, rf string }{
		{"../../regimes/ebs/plan.yaml", "economic_risk_free,economic_spreads", "sba_curve,rm_curve,sa_curve"},
		{"../../regimes/us_stat/plan.yaml", "economic", ""},
	} {
		if _, err := os.Stat(c.file); err != nil {
			t.Fatal(err)
		}
		p, err := plan.Load(c.file)
		if err != nil {
			t.Fatal(err)
		}
		l, err := LadderOf(p, nil)
		if err != nil {
			t.Fatal(err)
		}
		var eco []string
		for _, r := range l.Rungs {
			if strings.HasPrefix(r.Name, Economic) {
				eco = append(eco, r.Name)
			}
		}
		if strings.Join(eco, ",") != c.want || strings.Join(l.RiskFree, ",") != c.rf {
			t.Errorf("%s: %v, risk-free %v", c.file, eco, l.RiskFree)
		}
	}
}

// The risk-free rate update's market snapshot, entry by entry: the
// risk-free curve, the shocks on it, the shock sets on it or on no curve
// (a scenario file the close gives) are the period's; the other curve,
// its shocks and shock sets, the parameters and the date are the rung
// before's. The file it writes loads as a market snapshot.
func TestRiskFreeMarketEntries(t *testing.T) {
	dir := t.TempDir()
	const before = `format_version: 1
valuation_date: 2026-04-30
curves:
  - {name: rf, values: {1y: 0.03, 10y: 0.04}}
  - {name: sa, values: {1y: 0.04, 10y: 0.05}}
parameters:
  - {name: lp, value: 0.001}
shocks:
  - {name: up, base: rf, kind: parallel, shift: 0.01}
  - {name: sa_up, base: sa, kind: parallel, shift: 0.01}
shock_sets:
  on_rf: {curve: rf, shocks: [up]}
  on_sa: {curve: sa, shocks: [sa_up]}
  given: {file: scenarios/january.yaml}
`
	const now = `format_version: 1
valuation_date: 2026-04-30
curves:
  - {name: sa, values: {1y: 0.045, 10y: 0.055}}
  - {name: rf, values: {1y: 0.035, 10y: 0.045}}
  - {name: rf_new, values: {1y: 0.01}}
  - {name: sa_new, values: {1y: 0.02}}
parameters:
  - {name: lp, value: 0.002}
shocks:
  - {name: up, base: rf, kind: parallel, shift: 0.02}
  - {name: sa_up, base: sa, kind: parallel, shift: 0.02}
shock_sets:
  on_rf: {curve: rf, shocks: [up]}
  on_sa: {curve: sa, shocks: [sa_up]}
  given: {file: scenarios/april.yaml}
`
	parse := func(name, body string) *yamlx.Node {
		n, _, err := yamlx.ParseFile(write(t, filepath.Join(dir, name), body))
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	h, moved, kept := riskFreeMarket(parse("before.yaml", before), parse("now.yaml", now), []string{"rf", "rf_new"})
	if got := strings.Join(moved, ", "); got != "curve rf, curve rf_new, shock up, shock set on_rf, shock set given" {
		t.Errorf("moved %s", got)
	}
	if got := strings.Join(kept, ", "); got != "curve sa, shock sa_up, shock set on_sa" {
		t.Errorf("kept %s", got)
	}
	text, _ := h.Canonical()
	for _, s := range []string{"scenarios/january.yaml", "scenarios/april.yaml"} {
		write(t, filepath.Join(dir, s), "name: s\nfile: {path: s.csv}\n")
	}
	snap, err := scenarios.LoadSnapshot(write(t, filepath.Join(dir, "hybrid.yaml"), string(text)))
	if err != nil {
		t.Fatalf("%v\n%s", err, text)
	}
	rate := func(curve string) float64 {
		c, err := snap.Curve(curve)
		if err != nil {
			t.Fatal(err)
		}
		return c.Values[0]
	}
	if rate("rf") != 0.035 || rate("sa") != 0.04 || rate("rf_new") != 0.01 || len(snap.Curves) != 3 {
		t.Errorf("curves %+v", snap.Curves)
	}
	if snap.Parameters[0].Value != 0.001 || snap.Shocks[0].Params["shift"] != 0.02 || snap.Shocks[1].Params["shift"] != 0.01 {
		t.Errorf("parameters %+v, shocks %+v", snap.Parameters, snap.Shocks)
	}
	if set, ok := snap.ShockSet("given"); !ok || !strings.HasSuffix(set.File, "april.yaml") {
		t.Errorf("given %+v", set)
	}
}

// The files the risk-free entries name are read in the period's folder: a
// path written with \ names the file in its folder, unless a file there has
// the name as written (ACT-386). A path out of the folder names none.
func TestRiskFreeFilesBackslash(t *testing.T) {
	if filepath.Separator == '\\' {
		t.Skip(`\ separates folders on Windows: nothing to read twice`)
	}
	dir := t.TempDir()
	const doc = `curves:
  - {name: rf, file: csv\rf.csv}
  - {name: other, file: csv\other.csv}
shock_sets:
  given: {file: ..\sets\given.yaml}
  outside: {file: ..\..\..\outside.yaml}
`
	path := filepath.Join("market", "now.yaml")
	n, _, err := yamlx.ParseFile(write(t, filepath.Join(dir, path), doc))
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "sets", "given.yaml"), "name: s\nfile: {path: data\\s.csv}\n")
	files := func() string { return strings.Join(riskFreeFiles(n, []string{"rf"}, path, dir), " ") }
	if got, want := files(), "market/csv/rf.csv sets/given.yaml sets/data/s.csv"; got != want {
		t.Errorf("files %s, want %s", got, want)
	}
	write(t, filepath.Join(dir, "market", `csv\rf.csv`), "")
	write(t, filepath.Join(dir, "sets", `data\s.csv`), "")
	if got, want := files(), `market/csv\rf.csv sets/given.yaml sets/data\s.csv`; got != want {
		t.Errorf("with files of those names: %s, want %s", got, want)
	}
}
