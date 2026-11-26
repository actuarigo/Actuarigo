package assets

import (
	"reflect"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// AC1's asset classes: each class's holdings resolve their per-holding
// assumptions from the class's own file; the portfolio's file holds the
// portfolio-wide keys.

const portfolioWide = "ratings: {scheme: letters}\ndefaults: {method: par_decrement}\n"

// runClasses projects a pool for five years, held to maturity.
func runClasses(t *testing.T, spec PoolSpec) *Result {
	t.Helper()
	c, err := LoadPool(spec, LoadOptions{InterestRates: tradingRates(t)})
	if err != nil {
		t.Fatal(err)
	}
	r, err := Project(c, Options{ValuationDate: poolVal, Months: 60, Strategy: NoTrades{}, MarketValues: true})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// Two classes of one portfolio with different default rates and investment
// expenses project as two portfolios each holding one class would, and each
// class's holdings take its own file's values.
func TestClassesProjectAsTheirOwnPortfolios(t *testing.T) {
	d := newPoolDir(t)
	port := d.write("p.yaml", portfolioWide)
	ca := d.write("a.yaml", "investment_expense: 0.001\ndefaults: {rate: 0.002}\n")
	cb := d.write("b.yaml", "investment_expense: 0.003\ndefaults: {rate: [{rating: BBB, value: 0.01}, {value: 0.004}]}\n")
	ha, hb := d.holdings("a", RecordBondHoldings, bondHead+bondA), d.holdings("b", RecordBondHoldings, bondHead+bondB)
	one := d.spec(PortfolioSpec{Name: "p", Assumptions: port, Classes: []ClassSpec{
		{Name: "class_a", Holdings: ha, Assumptions: ca}, {Name: "class_b", Holdings: hb, Assumptions: cb}}})
	c, err := LoadPool(one, LoadOptions{InterestRates: tradingRates(t)})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string][2]float64{}
	for _, b := range c.Bonds {
		got[b.ID] = [2]float64{b.assumed.expense, b.assumed.defaultRate}
	}
	if got["A1"] != [2]float64{0.001, 0.002} || got["B1"] != [2]float64{0.003, 0.01} {
		t.Fatalf("each class's values: %v", got)
	}
	info := c.Pool.Portfolios[0].Classes
	if len(info) != 2 || info[0].Name != "class_a" || info[0].Type != ClassBonds || info[0].Holdings != 1 || info[1].Assumptions.SourceFile != cb {
		t.Fatalf("classes %+v", info)
	}
	// The same holdings as two portfolios, a class each.
	two := d.spec(PortfolioSpec{Name: "p", Assumptions: port, Classes: []ClassSpec{{Name: "class_a", Holdings: ha, Assumptions: ca}}},
		PortfolioSpec{Name: "q", Assumptions: port, Classes: []ClassSpec{{Name: "class_b", Holdings: hb, Assumptions: cb}}})
	r1, r2 := runClasses(t, one), runClasses(t, two)
	r2.ByPortfolio, r2.OpeningByPortfolio = nil, nil
	if !reflect.DeepEqual(r1, r2) {
		t.Fatal("two classes of one portfolio differ from two portfolios of a class each")
	}
}

// A class file may extend another and change one key; two classes may
// share one file, each evaluating it on its own holdings; a class with no
// file has every key blank (0).
func TestClassFilesExtendAndShare(t *testing.T) {
	d := newPoolDir(t)
	port := d.write("p.yaml", portfolioWide)
	base := d.write("base.yaml", "investment_expense: 0.001\ndefaults: {rate: [{rating: A, value: 0.0005}, {value: 0.002}]}\n")
	up := d.write("up.yaml", "extends: base.yaml\ninvestment_expense: {times: 2}\n")
	spec := d.spec(PortfolioSpec{Name: "p", Assumptions: port, Classes: []ClassSpec{
		{Name: "shared_a", Holdings: d.holdings("a", RecordBondHoldings, bondHead+bondA), Assumptions: base},
		{Name: "shared_b", Holdings: d.holdings("b", RecordBondHoldings, bondHead+bondB), Assumptions: base},
		{Name: "extends", Holdings: d.holdings("c", RecordBondHoldings, bondHead+"C1,fixed,700000,700000,700000,0.05,2,2032-08-31,A\n"), Assumptions: up},
		{Name: "blank", Holdings: d.holdings("e", RecordBondHoldings, bondHead+"E1,fixed,300000,300000,300000,0.05,2,2032-08-31,A\n")},
	}})
	c, err := LoadPool(spec, LoadOptions{InterestRates: tradingRates(t)})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][2]float64{"A1": {0.001, 0.0005}, "B1": {0.001, 0.002}, "C1": {0.002, 0.0005}, "E1": {0, 0}}
	for _, b := range c.Bonds {
		if got := [2]float64{b.assumed.expense, b.assumed.defaultRate}; got != want[b.ID] {
			t.Errorf("%s: expense and default rate %v, want %v", b.ID, got, want[b.ID])
		}
	}
	cls := c.Pool.Portfolios[0].Classes
	if len(cls[2].Assumptions.SourceFiles) != 2 || len(cls[2].Assumptions.Operators) != 1 || cls[3].Assumptions.SourceFile != "" {
		t.Fatalf("extends: %+v %+v", cls[2].Assumptions, cls[3].Assumptions)
	}
}

// A per-holding key in the portfolio's file is an error saying where it
// moved; a portfolio-wide key in a class file is unknown there.
func TestPerHoldingKeyInPortfolioFile(t *testing.T) {
	d := newPoolDir(t)
	for key, body := range map[string]string{
		"investment_expense":         "investment_expense: 0.001\n",
		"defaults.rate":              "defaults: {method: haircut, rate: 0.002}\n",
		"calls":                      "defaults: {method: haircut}\ncalls: {threshold: 0.01}\n",
		"prepayment":                 "defaults: {method: haircut}\nprepayment: {cpr: 0.02}\n",
		"extension":                  "defaults: {method: haircut}\nextension: {trigger: 0.01, share: 0.5, months: 24}\n",
		"require_scenario_cashflows": "defaults: {method: haircut}\nrequire_scenario_cashflows: true\n",
	} {
		_, err := LoadPortfolioAssumptions(d.write(strings.ReplaceAll(key, ".", "_")+".yaml", body), nil)
		if want := key + " is set per asset class now: move it to each class's assumptions file"; err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", key, err, want)
		}
	}
	if _, err := LoadClassAssumptions(d.write("c.yaml", "sale_priority: 1\n"), nil); err == nil || !strings.Contains(err.Error(), "sale_priority") {
		t.Errorf("sale_priority in a class file: %v", err)
	}
}

// A stress's layer: its defaults.rate reaches every class of the portfolio
// (each class's file, then the layer), its portfolio-wide keys the
// portfolio's file; a key neither takes is an error.
func TestStressLayerReachesEveryClass(t *testing.T) {
	d := newPoolDir(t)
	port := d.write("p.yaml", portfolioWide)
	ca := d.write("a.yaml", "investment_expense: 0.001\ndefaults: {rate: 0.002}\n")
	cb := d.write("b.yaml", "defaults: {rate: 0.004}\n")
	layer := d.write("up.yaml", "defaults: {method: haircut, rate: {times: 1.5}}\ninvestment_expense: 0.002\n")
	spec := d.spec(PortfolioSpec{Name: "p", Assumptions: port, Layers: []yamlx.Layer{{Path: layer}}, Classes: []ClassSpec{
		{Name: "class_a", Holdings: d.holdings("a", RecordBondHoldings, bondHead+bondA), Assumptions: ca},
		{Name: "class_b", Holdings: d.holdings("b", RecordBondHoldings, bondHead+bondB), Assumptions: cb}}})
	c, err := LoadPool(spec, LoadOptions{InterestRates: tradingRates(t)})
	if err != nil {
		t.Fatal(err)
	}
	if c.DefaultMethod != DefaultHaircut {
		t.Errorf("the layer's defaults.method: %s", c.DefaultMethod)
	}
	want := map[string][2]float64{"A1": {0.002, 0.003}, "B1": {0.002, 0.006}}
	for _, b := range c.Bonds {
		if got := [2]float64{b.assumed.expense, b.assumed.defaultRate}; !near(got[0], want[b.ID][0], 1e-15) || !near(got[1], want[b.ID][1], 1e-15) {
			t.Errorf("%s: %v, want %v", b.ID, got, want[b.ID])
		}
	}
	// A class without a file takes the layer's values; an operator has
	// nothing to scale there.
	spec.Portfolios[0].Classes[1].Assumptions = ""
	if _, err := LoadPool(spec, LoadOptions{InterestRates: tradingRates(t)}); err == nil || !strings.Contains(err.Error(), "the asset class has no assumptions file to give one") {
		t.Errorf("an operator over a class without a file: %v", err)
	}
	spec.Portfolios[0].Layers = []yamlx.Layer{{Path: d.write("set.yaml", "defaults: {rate: 0.01}\n")}}
	if c, err = LoadPool(spec, LoadOptions{InterestRates: tradingRates(t)}); err != nil {
		t.Fatal(err)
	}
	for _, b := range c.Bonds {
		if b.assumed.defaultRate != 0.01 {
			t.Errorf("%s: a set value over a class without a file: %v", b.ID, b.assumed.defaultRate)
		}
	}
	spec.Portfolios[0].Layers = []yamlx.Layer{{Path: d.write("bad.yaml", "default_rate: 0.01\n")}}
	if _, err := LoadPool(spec, LoadOptions{InterestRates: tradingRates(t)}); err == nil || !strings.Contains(err.Error(), "default_rate") {
		t.Errorf("a key neither file takes: %v", err)
	}
}

// A class's type is read from its format (a constant structure or
// statement schedule), and a type its format's record does not read, a
// companion its type does not take, or cash flows on a class that is not
// external, is an error naming the class.
func TestClassTypes(t *testing.T) {
	d := newPoolDir(t)
	port := d.write("p.yaml", portfolioWide)
	bonds := d.holdings("bonds", RecordBondHoldings, bondHead+bondA)
	load := func(k ...ClassSpec) (*Config, error) {
		return LoadPool(d.spec(PortfolioSpec{Name: "p", Assumptions: port, Classes: k}), LoadOptions{InterestRates: tradingRates(t)})
	}
	if _, err := load(ClassSpec{Name: "loans", Type: ClassCML, Holdings: bonds}); err == nil ||
		!strings.Contains(err.Error(), "asset class loans: ") || !strings.Contains(err.Error(), "type cml reads a mortgage_holdings format, and its format's record is bond_holdings") {
		t.Errorf("type and record: %v", err)
	}
	sched := d.holdings("sched", RecordPrincipalSchedule, schedHead+"A1,2030-06-30,100000\n")
	if _, err := load(ClassSpec{Name: "b", Holdings: bonds, Companions: []FileRef{sched}}); err != nil {
		t.Errorf("a bond class's principal schedule: %v", err)
	}
	pens := d.holdings("pens", RecordMortgagePenalties, penaltyHead+"A1,2027-01-31,0.02\n")
	if _, err := load(ClassSpec{Name: "b", Holdings: bonds, Companions: []FileRef{pens}}); err == nil ||
		!strings.Contains(err.Error(), "asset class b: ") || !strings.Contains(err.Error(), "a bonds class takes bond_principal_schedule and bond_call_schedule files") {
		t.Errorf("a companion the type does not take: %v", err)
	}
	flows := FileRef{File: d.write("f.csv", flowHead+extFlows("X1")), Layout: d.layout("f", RecordExternalCashflows, flowHead)}
	if _, err := load(ClassSpec{Name: "b", Holdings: bonds, Cashflows: []FileRef{flows}}); err == nil || !strings.Contains(err.Error(), "cash flow files are for an external class") {
		t.Errorf("cash flows on a bond class: %v", err)
	}
	// Types from the format.
	sh := "asset_id,coupon_type,par,book_value,market_value,coupon_rate,frequency,window_start_date,window_end_date,legal_final_date,rating\n"
	row := "S1,fixed,800000,796000,792000,0.047,4,2030-10-31,2031-07-31,2050-07-31,AA\n"
	lay := d.layout("clo", RecordStructuredHoldings, sh)
	body := strings.Replace(mustRead(t, lay), "fields:\n", "fields:\n  structure: {value: clo}\n", 1)
	clo := FileRef{File: d.write("clo.csv", sh+row), Layout: d.write("clo_fixed.yaml", body)}
	ba := d.layout("ba", RecordBondHoldings, bondHead)
	baRef := FileRef{File: d.write("ba.csv", bondHead+"Q1,fixed,1000000,980000,990000,0.05,2,2031-08-31,A\n"),
		Layout: d.write("ba_fixed.yaml", strings.Replace(mustRead(t, ba), "fields:\n", "fields:\n  statement_schedule: {value: BA}\n", 1))}
	c, err := load(ClassSpec{Name: "b", Holdings: bonds}, ClassSpec{Name: "c", Holdings: clo}, ClassSpec{Name: "q", Holdings: baRef})
	if err != nil {
		t.Fatal(err)
	}
	var types []string
	for _, k := range c.Pool.Portfolios[0].Classes {
		types = append(types, k.Type)
	}
	if strings.Join(types, " ") != "bonds clo schedule_ba" {
		t.Errorf("types from the formats: %v", types)
	}
	if _, err := load(ClassSpec{Name: "c", Type: ClassCMBS, Holdings: clo}); err == nil || !strings.Contains(err.Error(), "type cmbs, and its format gives every row structure clo") {
		t.Errorf("a cmbs class on a clo format: %v", err)
	}
}

func mustRead(t *testing.T, path string) string {
	t.Helper()
	b, err := yamlx.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// A class file with no keys (empty, comments only, or format_version
// alone, as New asset class writes it) loads as every key blank, as a
// class with no file does; a portfolio file of that shape asks for its
// default method, not "EOF" (AC1c).
func TestBlankClassFiles(t *testing.T) {
	d := newPoolDir(t)
	port := d.write("p.yaml", portfolioWide)
	for name, body := range map[string]string{"empty": "", "comments": "# Asset class assumptions\n# nothing set yet\n", "version": "# saved by the GUI\n\nformat_version: 1\n"} {
		f := d.write(name+".yaml", body)
		a, err := LoadClassAssumptions(f, nil)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if a.expense.IsSet() || a.rate.IsSet() || a.scalars != nil || a.RequireScenarioCashflows {
			t.Errorf("%s: not blank: %+v", name, a)
		}
		c, err := LoadPool(d.spec(PortfolioSpec{Name: "p", Assumptions: port, Classes: []ClassSpec{
			{Name: "c", Holdings: d.holdings("h_"+name, RecordBondHoldings, bondHead+bondA), Assumptions: f}}}), LoadOptions{InterestRates: tradingRates(t)})
		if err != nil {
			t.Errorf("%s: the pool: %v", name, err)
		} else if b := c.Bonds[0]; b.assumed.expense != 0 || b.assumed.defaultRate != 0 {
			t.Errorf("%s: %+v", name, b.assumed)
		}
		if _, err := LoadPortfolioAssumptions(f, nil); err == nil || !strings.Contains(err.Error(), "defaults.method") {
			t.Errorf("%s as a portfolio file: %v", name, err)
		}
	}
}
