package compile

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// TestSolveKeyHoldsAssetInputs: a block solve's key moves with every file its
// segment is loaded from, not the holdings alone (ACT-481): the class's and
// the portfolio's assumptions, a base they extend, the strategy, the tables
// they and the holdings' format read, and a stress's own files. Put back,
// the key is the first again, so the stored solve is used.
func TestSolveKeyHoldsAssetInputs(t *testing.T) {
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	ep := filepath.Join(td, "earned_portfolio")
	o := fixtureOptions(t, filepath.Join(td, "modelpoints_term.csv"), false, "")
	o.Financials = filepath.Join(ep, "financials.yaml") // a stress on assets needs statements
	dir := filepath.Dir(o.Projection)
	read := func(path string) string {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	const byRating = "rating,value\nAA,0.001\nA,0.001\n"
	files := map[string]string{
		"holdings.csv": "asset_id,coupon_type,par,book_value,market_value,coupon_rate,frequency,maturity_date,index,spread,rating,default_rate\n" +
			"a,fixed,10000,10000,10000,0.04,2,2030-01-31,,,AA,\n",
		"format.yaml":     strings.Replace(read(filepath.Join(ep, "formats/assets/starter_bonds.yaml")), "{column: default_rate}", "{from_table: format.csv}", 1),
		"format.csv":      byRating,
		"class_base.yaml": "format_version: 3\ndefaults: {rate: 0.001}\n",
		"class.yaml":      "extends: class_base.yaml\ninvestment_expense: {from_table: class.csv}\n",
		"class.csv":       byRating,
		"portfolio.yaml":  read(filepath.Join(ep, "assets/portfolio_assumptions.yaml")),
		"strategy.yaml":   "extends: " + filepath.Join(ep, "strategies/starter_fixed.yaml") + "\nbought_assets: {investment_expense: {from_table: strategy.csv}}\n",
		"strategy.csv":    byRating,
		"blocks.yaml":     "format_version: 1\nblocks:\n  - {name: trad, entity: re_bm, fungibility: pooled, segment: trust, strategy: fixed, lines: [term]}\n",
		"segments.yaml":   "format_version: 1\nsegments:\n  - {name: trust, entity: re_bm, portfolios: [bonds]}\n",
		"stress.yaml":     "sensitivities:\n  - {name: up, portfolios: {bonds: up.yaml}}\n",
		"up.yaml":         "extends: portfolio.yaml\ninvestment_expense: [{rating: AA, from_table: up.csv}, {from_base: true}]\n",
		"up.csv":          byRating,
		"projection.yaml": fmt.Sprintf("valuation_date: 2026-01-31\nhorizon_years: 10\ntime_step: monthly\n"+
			"lines_of_business:\n  - {name: term, product: term, inforce: %[1]s/modelpoints_term.csv, inforce_layout: %[1]s/inforce/actuarigo_standard.yaml, assumptions: %[1]s/liability_assumptions_term.yaml, reserve_method: pv_cash_flows}\n"+
			"structure: {entities: entities.yaml, blocks: blocks.yaml, segments: segments.yaml}\nscenarios: {interest: %[2]s/assets/interest_scenarios.yaml, run: 1}\n"+
			"asset_portfolios:\n  - {name: bonds, assumptions: portfolio.yaml, classes: [{name: bonds, file: holdings.csv, layout: format.yaml, assumptions: class.yaml}]}\n"+
			"asset_strategies:\n  - {name: fixed, file: strategy.yaml}\n", td, ep),
	}
	for name, body := range files {
		write(t, dir, name, body)
	}
	p := load(t, registry(t), write(t, dir, "plan.yaml", `format_version: 1
regime: held
steps:
  - {id: holdings, kind: snapshot, source: holdings, per: block}
  - {id: bel, kind: run, per: block, assets: holdings, solve: {target: run_off}}
`))
	keys := func() (solve, stressed string) {
		t.Helper()
		m, err := runner.LoadModel(o)
		if err != nil {
			t.Fatal(err)
		}
		g, req, err := Compile(reporting.Setup{}, []*plan.Plan{p}, m, Inputs{})
		if err != nil || !req.Empty() {
			t.Fatalf("%v %v", err, req.Sentences())
		}
		n, ok := nodeByID(g, "held/bel/block=trad")
		if !ok || n.Key == "" {
			t.Fatal("no keyed solve")
		}
		if stressed, err = m.AssetInputsKey("trad", filepath.Join(dir, "stress.yaml")); err != nil {
			t.Fatal(err)
		}
		return string(n.Key), stressed
	}
	solve, stressed := keys()
	for name, edit := range map[string][2]string{
		"holdings.csv":    {"0.04", "0.05"},
		"format.csv":      {"AA,0.001", "AA,0.002"},
		"class_base.yaml": {"0.001", "0.002"},
		"class.yaml":      {"extends", "# a note\nextends"},
		"class.csv":       {"AA,0.001", "AA,0.002"},
		"portfolio.yaml":  {"format_version", "# a note\nformat_version"},
		"strategy.yaml":   {"bought", "transaction_costs_bps: 7\nbought"},
		"strategy.csv":    {"AA,0.001", "AA,0.002"},
		"up.yaml":         {"\ninvestment", "\ndefaults: {rate: 0.003}\ninvestment"},
		"up.csv":          {"AA,0.001", "AA,0.002"},
	} {
		body := strings.Replace(files[name], edit[0], edit[1], 1)
		if body == files[name] {
			t.Fatalf("%s: nothing to edit", name)
		}
		write(t, dir, name, body)
		s, st := keys()
		if st == stressed { // the class's own table too: the stress keeps the base's rule for the other ratings
			t.Errorf("%s changed: the stressed segment's key did not", name)
		}
		if own := strings.HasPrefix(name, "up."); own != (s == solve) {
			t.Errorf("%s changed: the base solve's key moved %v, want %v", name, s != solve, !own)
		}
		write(t, dir, name, files[name])
	}
	if s, st := keys(); s != solve || st != stressed {
		t.Error("every file as it was: another key")
	}
}
