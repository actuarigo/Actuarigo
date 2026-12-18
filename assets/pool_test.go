package assets

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/layout"
	"github.com/actuarigo/actuarigo/scenarios"
)

// poolDir is a folder of pool inputs: files written by name, layouts for
// a record mapping each column of a header to the field of its name.
type poolDir struct {
	t   *testing.T
	dir string
}

func newPoolDir(t *testing.T) *poolDir { return &poolDir{t: t, dir: t.TempDir()} }

func (d *poolDir) write(name, body string) string {
	d.t.Helper()
	p := filepath.Join(d.dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		d.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		d.t.Fatal(err)
	}
	return p
}

// layout writes a layout of record mapping every column of the CSV body's
// header to the field of its name (attrs: columns that are declared
// attributes).
func (d *poolDir) layout(name, record, body string, attrs ...string) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "name: %s\nrecord: %s\nfile: {type: delimited, header: true}\nfields:\n", name, record)
	for _, f := range strings.Split(strings.SplitN(body, "\n", 2)[0], ",") {
		if !contains(attrs, f) {
			fmt.Fprintf(&sb, "  %s: {column: %s}\n", f, f)
		}
	}
	if len(attrs) > 0 {
		sb.WriteString("attributes:\n")
		for _, a := range attrs {
			fmt.Fprintf(&sb, "  %s: {column: %s}\n", a, a)
		}
	}
	return d.write(name+"_layout.yaml", sb.String())
}

// holdings writes a holdings CSV and its layout.
func (d *poolDir) holdings(name, record, body string, attrs ...string) FileRef {
	return FileRef{File: d.write(name+".csv", body), Layout: d.layout(name, record, body, attrs...)}
}

// poolVal is the valuation date of the pool tests.
var poolVal = time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)

// tradingRates are the trading curves.
func tradingRates(t *testing.T) *scenarios.InterestRates {
	t.Helper()
	r, err := scenarios.LoadInterestRates("../testdata/assets/interest_scenarios_trading.yaml")
	if err != nil {
		t.Fatal(err)
	}
	return &r
}

const (
	flatAssumptions = "ratings: {scheme: letters}\ninvestment_expense: 0.001\ndefaults: {method: par_decrement, rate: 0.002}\n"
	bondHead        = "asset_id,coupon_type,par,book_value,market_value,coupon_rate,frequency,maturity_date,rating\n"
	bondA           = "A1,fixed,1000000,980000,990000,0.05,2,2031-08-31,A\n"
	bondB           = "B1,fixed,500000,520000,515000,0.06,2,2036-03-15,BBB\n"
	extHead         = "asset_id,par,book_value,market_value,rating\n"
	flowHead        = "asset_id,month,interest,principal\n"
)

// extFlows are a two-year amortizing external asset's flows.
func extFlows(id string) string {
	var sb strings.Builder
	for m := 6; m <= 24; m += 6 {
		fmt.Fprintf(&sb, "%s,%d,2500,25000\n", id, m)
	}
	return sb.String()
}

func (d *poolDir) spec(ports ...PortfolioSpec) PoolSpec {
	return PoolSpec{Source: filepath.Join(d.dir, "projection.yaml"), ValuationDate: poolVal, Portfolios: ports}
}

// A pool reads portfolios of mixed kinds and several files each, in model
// order, each holding with its portfolio, and counts its rows by file.
func TestPoolMixedKinds(t *testing.T) {
	d := newPoolDir(t)
	a := oldSpec(oldPortfolio{Name: "treaty_a", Tags: []string{"treaty_a"}, Assumptions: d.write("a.yaml", flatAssumptions),
		Holdings: []FileRef{d.holdings("a_bonds", RecordBondHoldings, bondHead+bondA),
			d.holdings("a_ext", RecordExternalHoldings, extHead+"X1,100000,100000,99000,AA\n")},
		Cashflows: []FileRef{{File: d.write("a_flows.csv", flowHead+extFlows("X1")), Layout: d.layout("a_flows", RecordExternalCashflows, flowHead)}}})
	b := oldSpec(oldPortfolio{Name: "treaty_b", Assumptions: d.write("b.yaml", flatAssumptions), Holdings: []FileRef{d.holdings("b_bonds", RecordBondHoldings, bondHead+bondB)}})
	c, err := LoadPool(d.spec(a, b), LoadOptions{InterestRates: tradingRates(t)})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, h := range c.Bonds {
		got = append(got, h.ID+"@"+h.Portfolio)
	}
	if want := []string{"A1@treaty_a", "X1@treaty_a", "B1@treaty_b"}; !reflect.DeepEqual(got, want) || !reflect.DeepEqual(c.Portfolios, []string{"treaty_a", "treaty_b"}) {
		t.Fatalf("holdings %v, portfolios %v", got, c.Portfolios)
	}
	pa := c.Pool.Portfolios[0]
	if pa.Bonds != 1 || pa.External != 1 || len(pa.Files) != 3 || pa.Files[1].Record != RecordExternalHoldings || pa.Files[2].Stats.Read != 4 || pa.Files[2].Stats.Accepted != 4 {
		t.Fatalf("portfolio info %+v", pa)
	}
	if c.External == nil || c.Strategy.Kind != StrategyNone || c.Pool.Strategy != nil {
		t.Fatalf("external %v, strategy %v", c.External, c.Strategy.Kind)
	}
	r, err := Project(c, Options{ValuationDate: poolVal, Months: 24})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.ByPortfolio) != 3 || r.ByPortfolio[2].Class != PortfolioReinvestment || !near(r.OpeningByPortfolio[1].BookValue[0], 520000, 1e-12) {
		t.Fatalf("by portfolio %+v", r.ByPortfolio)
	}
	for k := range 24 {
		if s := r.ByPortfolio[0].BookValue[k] + r.ByPortfolio[1].BookValue[k] + r.ByPortfolio[2].BookValue[k]; !near(s, r.BookValue[k], 1e-12) {
			t.Fatalf("month %d: by portfolio %v, total %v", k+1, s, r.BookValue[k])
		}
	}
}

// The pool's checks: an ID twice, an external holding with no flows, flows
// of no holding, and portfolios that disagree on the rating scheme or the
// default method.
func TestPoolErrors(t *testing.T) {
	d := newPoolDir(t)
	assume := d.write("a.yaml", flatAssumptions)
	bonds := d.holdings("bonds", RecordBondHoldings, bondHead+bondA)
	flowLayout := d.layout("flows", RecordExternalCashflows, flowHead)
	ext := d.holdings("ext", RecordExternalHoldings, extHead+"X1,100000,100000,99000,AA\nX2,100000,100000,99000,AA\n")
	cases := map[string]struct {
		ports []PortfolioSpec
		want  []string
	}{
		"id twice": {[]PortfolioSpec{oldSpec(oldPortfolio{Name: "a", Assumptions: assume, Holdings: []FileRef{bonds}}),
			oldSpec(oldPortfolio{Name: "b", Assumptions: assume, Holdings: []FileRef{d.holdings("again", RecordBondHoldings, bondHead+bondA)}})},
			[]string{`asset_id "A1" is in`, "bonds.csv and in", "again.csv"}},
		"missing flows": {[]PortfolioSpec{oldSpec(oldPortfolio{Name: "a", Assumptions: assume, Holdings: []FileRef{ext},
			Cashflows: []FileRef{{File: d.write("f1.csv", flowHead+extFlows("X1")), Layout: flowLayout}}})},
			[]string{"external holdings X2 have no cash flows in"}},
		"orphan flows": {[]PortfolioSpec{oldSpec(oldPortfolio{Name: "a", Assumptions: assume, Holdings: []FileRef{ext},
			Cashflows: []FileRef{{File: d.write("f2.csv", flowHead+extFlows("X1")+extFlows("X2")+extFlows("Y9")), Layout: flowLayout}}})},
			[]string{"cash flows of Y9 in", "are for no holding of the portfolio"}},
		"scheme": {[]PortfolioSpec{oldSpec(oldPortfolio{Name: "a", Assumptions: assume, Holdings: []FileRef{bonds}}),
			oldSpec(oldPortfolio{Name: "b", Assumptions: d.write("b.yaml", "ratings: {scheme: naic}\ninvestment_expense: 0.001\ndefaults: {method: par_decrement, rate: 0.002}\n"),
				Holdings: []FileRef{d.holdings("b", RecordBondHoldings, bondHead+bondB)}})},
			[]string{"portfolios a and b are one pool, and their ratings.scheme differ (letters in", "naic in"}},
		"method": {[]PortfolioSpec{oldSpec(oldPortfolio{Name: "a", Assumptions: assume, Holdings: []FileRef{bonds}}),
			oldSpec(oldPortfolio{Name: "b", Assumptions: d.write("c.yaml", "ratings: {scheme: letters}\ninvestment_expense: 0.001\ndefaults: {method: haircut, rate: 0.002}\n"),
				Holdings: []FileRef{d.holdings("c", RecordBondHoldings, bondHead+bondB)}})},
			[]string{"their defaults.method differ (par_decrement in", "haircut in"}},
		"layout record": {[]PortfolioSpec{oldSpec(oldPortfolio{Name: "a", Assumptions: assume, Holdings: []FileRef{{File: bonds.File, Layout: flowLayout}}})},
			[]string{"its format's record is external_cashflows, not a holdings record"}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := LoadPool(d.spec(c.ports...), LoadOptions{InterestRates: tradingRates(t)})
			for _, w := range c.want {
				if err == nil || !strings.Contains(err.Error(), w) {
					t.Fatalf("got %v, want %q", err, w)
				}
			}
		})
	}
	// With reject_rows: the holding with no flows is rejected, the orphan
	// flows are left out and listed.
	spec := d.spec(oldSpec(oldPortfolio{Name: "a", Assumptions: assume, Holdings: []FileRef{ext},
		Cashflows: []FileRef{{File: d.write("f3.csv", flowHead+extFlows("X1")+extFlows("Y9")), Layout: flowLayout}}}))
	spec.RejectRows = true
	c, err := LoadPool(spec, LoadOptions{InterestRates: tradingRates(t)})
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Bonds) != 1 || len(c.Pool.Rejected) != 1 || !strings.Contains(c.Pool.Rejected[0].Reason, "X2: no cash flows") ||
		!reflect.DeepEqual(c.Pool.Portfolios[0].Files[1].Orphans, []string{"Y9"}) {
		t.Fatalf("bonds %d, rejected %+v, files %+v", len(c.Bonds), c.Pool.Rejected, c.Pool.Portfolios[0].Files)
	}
}

// A two-portfolio pool is the one portfolio holding the union, to the bit,
// when their assumptions are the same.
func TestPoolOfTwoIsTheUnion(t *testing.T) {
	d := newPoolDir(t)
	strat := d.write("s.yaml", "kind: invest_new_money\nweights: {t5: 0.9, cash: 0.1}\nshortfall: sell_pro_rata\n"+
		"templates: [{name: t5, term_years: 5, frequency: 2, rating: A, spread: 0.01}]\ncash: {rate: 0.02}\n"+
		"bought_assets: {investment_expense: 0.001, defaults: {rate: 0.002}}\n")
	assume := d.write("a.yaml", flatAssumptions)
	two := d.spec(oldSpec(oldPortfolio{Name: "a", Assumptions: assume, Holdings: []FileRef{d.holdings("a", RecordBondHoldings, bondHead+bondA)}}),
		oldSpec(oldPortfolio{Name: "b", Assumptions: assume, Holdings: []FileRef{d.holdings("b", RecordBondHoldings, bondHead+bondB)}}))
	one := d.spec(oldSpec(oldPortfolio{Name: "u", Assumptions: assume, Holdings: []FileRef{d.holdings("u", RecordBondHoldings, bondHead+bondA+bondB)}}))
	two.Strategy = &StrategyRef{Name: "s", File: strat}
	one.Strategy = two.Strategy
	run := func(spec PoolSpec) *Result {
		c, err := LoadPool(spec, LoadOptions{InterestRates: tradingRates(t)})
		if err != nil {
			t.Fatal(err)
		}
		liab := make([]float64, 60)
		for k := range liab {
			liab[k] = -20000
		}
		r, err := Project(c, Options{ValuationDate: poolVal, Months: 60, LiabilityCashFlow: liab, OpeningCash: 100000, MarketValues: true})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	a, b := run(two), run(one)
	if len(a.ByPortfolio) != 3 || b.ByPortfolio != nil {
		t.Fatalf("by portfolio %d, %d", len(a.ByPortfolio), len(b.ByPortfolio))
	}
	a.ByPortfolio, a.OpeningByPortfolio = nil, nil
	if !reflect.DeepEqual(a, b) {
		t.Fatalf("the two-portfolio pool differs from the union")
	}
}

// Investment expense and default rates by holding rules: each holding's
// month 1 expense is its own rate on its book value, as a hand calculation.
func TestPerHoldingExpenseByRating(t *testing.T) {
	d := newPoolDir(t)
	assume := d.write("a.yaml", "ratings: {scheme: letters}\n"+
		"investment_expense:\n  - {rating: [A], value: 0.0012}\n  - {sector: corporate, value: 0.0030}\n  - {value: 0.0020}\n"+
		"defaults:\n  method: par_decrement\n  rate: [{rating: a, value: 0.001}, {value: 0.004}]\n")
	head := strings.TrimSuffix(bondHead, "\n") + ",asset_class\n"
	c, err := LoadPool(d.spec(oldSpec(oldPortfolio{Name: "a", Assumptions: assume,
		Holdings: []FileRef{d.holdings("a", RecordBondHoldings, head+strings.TrimSuffix(bondA, "\n")+",\n"+strings.TrimSuffix(bondB, "\n")+",corporate\n")}})),
		LoadOptions{InterestRates: tradingRates(t)})
	if err != nil {
		t.Fatal(err)
	}
	r, err := Project(c, Options{ValuationDate: poolVal, Months: 1})
	if err != nil {
		t.Fatal(err)
	}
	qa, qb := 1-math.Pow(1-0.001, 1.0/12), 1-math.Pow(1-0.004, 1.0/12)
	want := 0.0012/12*980000 + 0.0030/12*520000
	if !near(r.InvestmentExpenses[0], want, 1e-12) {
		t.Fatalf("expense %v, want %v", r.InvestmentExpenses[0], want)
	}
	if got, want := r.DefaultLosses[0], qa*(980000+c.Bonds[0].accrued)+qb*(520000+c.Bonds[1].accrued); !near(got, want, 1e-12) {
		t.Fatalf("default losses %v, want %v", got, want)
	}
	// A rule naming an attribute no layout declares, a rating not in the
	// scheme: errors.
	bad := d.write("bad.yaml", "ratings: {scheme: letters}\ninvestment_expense: [{issuer: x, value: 0.001}, {value: 0.002}]\n"+
		"defaults: {method: par_decrement, rate: [{rating: ZZZ, value: 0.001}, {value: 0.002}]}\n")
	_, err = LoadPool(d.spec(oldSpec(oldPortfolio{Name: "a", Assumptions: bad, Holdings: []FileRef{d.holdings("b", RecordBondHoldings, bondHead+bondA)}})), LoadOptions{})
	if err == nil || !strings.Contains(err.Error(), `rating "ZZZ"`) {
		t.Fatalf("got %v", err)
	}
	bad2 := d.write("bad2.yaml", "investment_expense: [{issuer: x, value: 0.001}, {value: 0.002}]\ndefaults: {method: par_decrement, rate: 0.002}\n")
	_, err = LoadPool(d.spec(oldSpec(oldPortfolio{Name: "a", Assumptions: bad2, Holdings: []FileRef{d.holdings("c", RecordBondHoldings, strings.Replace(bondHead, ",rating", "", 1)+"A1,fixed,1000000,980000,990000,0.05,2,2031-08-31\n")}})), LoadOptions{})
	if err == nil || !strings.Contains(err.Error(), "name the attribute issuer, which no holdings layout of the portfolio declares") {
		t.Fatalf("got %v", err)
	}
}

// defaults.by_rating, the old sugar, is an error in a class file and in
// a portfolio file (AC1); operators over a base scale the rules.
func TestPortfolioAssumptionsFile(t *testing.T) {
	d := newPoolDir(t)
	if _, err := LoadClassAssumptions(d.write("old.yaml", "defaults: {rate: 0.002, by_rating: {A: 0.0005}}\n"), nil); err == nil || !strings.Contains(err.Error(), "defaults.by_rating is not read: give defaults.rate a rule by rating") {
		t.Fatalf("by_rating in a class file: %v", err)
	}
	if _, err := LoadPortfolioAssumptions(d.write("oldp.yaml", "defaults: {method: haircut, by_rating: {A: 0.0005}}\n"), nil); err == nil || !strings.Contains(err.Error(), "defaults.by_rating is set per asset class now") {
		t.Fatalf("by_rating in a portfolio file: %v", err)
	}
	base := d.write("base.yaml", "ratings: {scheme: letters}\ninvestment_expense: 0.001\ndefaults: {method: haircut, rate: [{rating: A, value: 0.0005}, {value: 0.002}]}\n")
	a, err := loadOldAssumptions(base, nil)
	if err != nil {
		t.Fatal(err)
	}
	if x, _ := a.forHolding(holding("A"), a.Class, nil); x.defaultRate != 0.0005 {
		t.Fatalf("A %v", x)
	}
	if x, _ := a.forHolding(holding("BBB"), a.Class, nil); x.defaultRate != 0.002 {
		t.Fatalf("BBB %v", x)
	}
	up := d.write("up.yaml", "extends: base.yaml\ndefaults: {rate: {times: 1.5}}\ninvestment_expense: {plus: 0.0005}\n")
	b, err := loadOldAssumptions(up, nil)
	if err != nil {
		t.Fatal(err)
	}
	if x, _ := b.forHolding(holding("BBB"), b.Class, nil); !near(x.defaultRate, 0.003, 1e-15) || !near(x.expense, 0.0015, 1e-15) || len(b.Class.SourceFiles) != 2 || len(b.Class.Operators) != 2 {
		t.Fatalf("BBB %v, sources %v, operators %v", x, b.Class.SourceFiles, b.Class.Operators)
	}
	// An operator with nothing below it, and one in a file that extends
	// none, are errors.
	if _, err := loadOldAssumptions(d.write("alone.yaml", "investment_expense: {times: 2}\ndefaults: {method: haircut, rate: 0.002}\n"), nil); err == nil {
		t.Fatal("an operator with no base")
	}
}

// The strategy file: extends a base, a universe through the built-in
// layout or a user's, weights in the column or the file (not both for a
// row), none with no universe, bought_assets' costs the portfolio's when
// it gives none.
func TestStrategyFile(t *testing.T) {
	d := newPoolDir(t)
	assume := d.write("a.yaml", flatAssumptions)
	spec := d.spec(oldSpec(oldPortfolio{Name: "a", Assumptions: assume, Holdings: []FileRef{d.holdings("a", RecordBondHoldings, bondHead+bondA+bondB)}}))
	load := func(file string) (*Config, error) {
		s := spec
		s.Strategy = &StrategyRef{Name: "s", File: file}
		return LoadPool(s, LoadOptions{InterestRates: tradingRates(t)})
	}
	d.write("universe.csv", "name,term_years,frequency,rating,spread,weight,class_tag\nc5,5,2,A,0.01,0.6,x\nc10,10,2,BBB,0.015,,y\n")
	bought := "bought_assets:\n  investment_expense: [{class_tag: x, value: 0.0005}, {value: 0.001}]\n  defaults: {rate: 0.002}\n"
	head := "name,term_years,frequency,rating,spread,weight,class_tag\n"
	ul := d.layout("ulayout", RecordPurchaseUniverse, head, "class_tag")
	base := d.write("base.yaml", "kind: invest_new_money\nuniverse: {file: universe.csv, layout: "+filepath.Base(ul)+"}\n"+
		"weights: {c10: 0.3, cash: 0.1}\nshortfall: sell_pro_rata\ncash: {rate: 0.02}\ntransaction_costs_bps: 10\n"+bought)
	c, err := load(base)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Templates) != 2 || c.Templates[0].assumed.expense != 0.0005 || c.Templates[1].assumed.expense != 0.001 || c.Pool.Strategy.Universe == nil ||
		c.Strategy.Weights[0].Weight != 0.6 || c.TransactionCostsBps != 10 {
		t.Fatalf("templates %+v, weights %+v", c.Templates, c.Strategy.Weights)
	}
	variant := d.write("variant.yaml", "extends: base.yaml\ntransaction_costs_bps: {times: 2}\n")
	if c, err := load(variant); err != nil || c.TransactionCostsBps != 20 || len(c.Pool.Strategy.SourceFiles) != 2 {
		t.Fatalf("variant: %v", err)
	}
	both := d.write("both.yaml", "extends: base.yaml\nweights: {c5: 0.6, c10: 0.3, cash: 0.1}\n")
	if _, err := load(both); err == nil || !strings.Contains(err.Error(), "weights.c5 is given in the strategy file and in") {
		t.Fatalf("weights twice: %v", err)
	}
	noBought := d.write("nobought.yaml", "kind: invest_new_money\ntemplates: [{name: t5, term_years: 5, frequency: 2, rating: A, spread: 0.01}]\n"+
		"weights: {t5: 1}\nshortfall: sell_pro_rata\ncash: {rate: 0.02}\n")
	if c, err := load(noBought); err != nil || c.Templates[0].assumed.expense != 0.001 || c.Templates[0].assumed.defaultRate != 0.002 {
		t.Fatalf("no bought_assets: %v", err)
	}
	none := d.write("none.yaml", "kind: none\ncash: {rate: 0.02}\n")
	if c, err := load(none); err != nil || c.Strategy.Kind != StrategyNone || c.Cash.Rate == nil {
		t.Fatalf("none: %v", err)
	}
	noneU := d.write("noneu.yaml", "kind: none\nuniverse: {file: universe.csv, layout: "+BuiltinPurchaseUniverse+"}\n")
	if _, err := load(noneU); err == nil || !strings.Contains(err.Error(), "universe is not used by kind none") {
		t.Fatalf("none with a universe: %v", err)
	}
	// The built-in layout reads the engine's column names, the optional
	// ones left out.
	d.write("plain.csv", "name,term_years,frequency,rating,spread,weight\nc5,5,2,A,0.01,0.9\n")
	plain := d.write("plain.yaml", "kind: invest_new_money\nuniverse: {file: plain.csv, layout: "+BuiltinPurchaseUniverse+"}\n"+
		"weights: {cash: 0.1}\nshortfall: sell_pro_rata\ncash: {rate: 0.02}\nbought_assets: {investment_expense: 0.001, defaults: {rate: 0.002}}\n")
	if c, err := load(plain); err != nil || len(c.Templates) != 1 || c.Pool.Strategy.Universe.Layout != BuiltinPurchaseUniverse {
		t.Fatalf("built-in universe: %v", err)
	}
	// Its header matches without regard to case, and a column it does not
	// read (a misspelled weight) loads with a warning naming it.
	d.write("plain.csv", "Name,TERM_YEARS,frequency,rating,spread,weight,wieght\nc5,5,2,A,0.01,0.9,0.5\n")
	c, err = load(plain)
	if err != nil || len(c.Templates) != 1 || c.Strategy.Weights[0].Weight != 0.9 {
		t.Fatalf("built-in universe, mixed case: %v", err)
	}
	if u := c.Pool.Strategy.Universe; !slices.Equal(u.Unread, []string{"wieght"}) ||
		!slices.ContainsFunc(c.Warnings, func(w string) bool { return strings.Contains(w, `column "wieght" is not a purchase universe field`) }) {
		t.Fatalf("unread %v, warnings %q", u.Unread, c.Warnings)
	}
}

// A strategy without bought_assets' costs projects as one that copies the
// portfolio's (rules by rating, by sector, a multiplier by year), to the
// bit; one that gives a key keeps its own for that key.
func TestBoughtCostsFromPortfolio(t *testing.T) {
	d := newPoolDir(t)
	rules := "investment_expense:\n  - {rating: A, value: 0.0012}\n  - {sector: treasury, value: 0.0004}\n  - {value: 0.0020}\n"
	rate := "  rate: [{rating: A, value: 0.0010}, {value: 0.0040}]\n  scalar_by_projection_year: [1.0, 1.5, 2.0]\n"
	assume := d.write("a.yaml", "ratings: {scheme: letters}\n"+rules+"defaults:\n  method: par_decrement\n"+rate)
	spec := d.spec(oldSpec(oldPortfolio{Name: "a", Assumptions: assume, Holdings: []FileRef{d.holdings("a", RecordBondHoldings, bondHead+bondA+bondB)}}))
	body := "kind: invest_new_money\nweights: {t5: 0.5, g10: 0.2, b7: 0.2, cash: 0.1}\nshortfall: sell_pro_rata\ncash: {rate: 0.02}\n" +
		"templates:\n  - {name: t5, term_years: 5, frequency: 2, rating: A, spread: 0.01}\n" +
		"  - {name: g10, term_years: 10, frequency: 2, rating: AA, spread: 0.002, asset_class: treasury}\n" +
		"  - {name: b7, term_years: 7, frequency: 2, rating: BBB, spread: 0.015}\n"
	run := func(file string) *Result {
		t.Helper()
		s := spec
		s.Strategy = &StrategyRef{Name: "s", File: file}
		c, err := LoadPool(s, LoadOptions{InterestRates: tradingRates(t)})
		if err != nil {
			t.Fatal(err)
		}
		liab := make([]float64, 48)
		for k := range liab {
			liab[k] = 15000
		}
		r, err := Project(c, Options{ValuationDate: poolVal, Months: 48, LiabilityCashFlow: liab, OpeningCash: 100000, MarketValues: true})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	copied := run(d.write("copied.yaml", body+"bought_assets:\n  "+strings.ReplaceAll(rules, "\n", "\n  ")+"defaults:\n  "+strings.ReplaceAll(rate, "\n  ", "\n    ")))
	absent := run(d.write("absent.yaml", body))
	empty := run(d.write("empty.yaml", body+"bought_assets: {}\n"))
	if !reflect.DeepEqual(copied, absent) || !reflect.DeepEqual(copied, empty) {
		t.Fatal("a strategy without bought_assets' costs projects differently from one that copies the portfolio's")
	}
	if copied.InvestmentExpenses[47] == 0 || copied.DefaultLosses[47] == 0 {
		t.Fatalf("nothing charged: expense %v, defaults %v", copied.InvestmentExpenses[47], copied.DefaultLosses[47])
	}
	// The strategy's own expense: its own, the defaults still the portfolio's.
	s := spec
	s.Strategy = &StrategyRef{Name: "s", File: d.write("own.yaml", body+"bought_assets: {investment_expense: 0.0050}\n")}
	c, err := LoadPool(s, LoadOptions{InterestRates: tradingRates(t)})
	if err != nil {
		t.Fatal(err)
	}
	if x := c.Templates[1].assumed; x.expense != 0.005 || x.defaultRate != 0.004 || !reflect.DeepEqual(x.scalars, []float64{1, 1.5, 2}) {
		t.Fatalf("own expense: %+v", x)
	}
}

// A target mix's buckets take their templates from the universe's bucket
// column.
func TestUniverseBuckets(t *testing.T) {
	d := newPoolDir(t)
	spec := d.spec(oldSpec(oldPortfolio{Name: "a", Assumptions: d.write("a.yaml", flatAssumptions), Holdings: []FileRef{d.holdings("a", RecordBondHoldings, bondHead+bondA)}}))
	d.write("u.csv", "name,term_years,frequency,rating,spread,weight,bucket\ns5,5,2,BBB,0.01,0.5,short\nl30,30,2,AA,0.01,0.5,long\n")
	file := d.write("mix.yaml", "kind: target_mix\nuniverse: {file: u.csv, layout: "+BuiltinPurchaseUniverse+"}\nshortfall: sell_shortest\n"+
		"targets: {short: 0.5, long: 0.5}\nbuckets: [{name: short, term_band: [0, 5]}, {name: long, term_band: [12, 100]}]\ntolerance: 0.05\n"+
		"cash: {rate: 0.02}\nbought_assets: {investment_expense: 0.001, defaults: {rate: 0.002}}\n")
	spec.Strategy = &StrategyRef{Name: "mix", File: file}
	c, err := LoadPool(spec, LoadOptions{InterestRates: tradingRates(t)})
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Strategy.Buckets) != 2 || !reflect.DeepEqual(c.Strategy.Buckets[0].Templates, []int{0}) || !reflect.DeepEqual(c.Strategy.Buckets[1].Templates, []int{1}) {
		t.Fatalf("buckets %+v", c.Strategy.Buckets)
	}
}

// holding is a bond holding of a rating, as the rules see it.
func holding(rating string) assumptions.Holding {
	return assumptions.Holding{ID: "H", Kind: "bonds", Rating: rating}
}

// A strategy's universe file read through its own format, which names a
// column the file lacks: the field reads the column headed with its own
// name, and the load's universe file info says so (FileInfo.Absent), for
// the run log.
func TestUniverseAbsentColumn(t *testing.T) {
	d := newPoolDir(t)
	spec := d.spec(oldSpec(oldPortfolio{Name: "a", Assumptions: d.write("a.yaml", flatAssumptions), Holdings: []FileRef{d.holdings("a", RecordBondHoldings, bondHead+bondA)}}))
	d.write("u.csv", "name,term_years,frequency,rating,spread,weight\ns5,5,2,BBB,0.01,0.5\nl30,30,2,AA,0.01,0.5\n")
	lay := d.write("u_format.yaml", "name: universe\nrecord: purchase_universe\nfile: {type: delimited, delimiter: \",\", header: true}\nfields:\n"+
		"  name: {column: name}\n  term_years: {column: term_years}\n  frequency: {column: frequency}\n  rating: {column: rating}\n  spread: {column: SPRD_Q4}\n  weight: {column: weight}\n")
	file := d.write("mix.yaml", "kind: invest_new_money\nshortfall: sell_pro_rata\nuniverse: {file: u.csv, layout: "+filepath.Base(lay)+"}\ncash: {rate: 0.02}\nbought_assets: {investment_expense: 0.001, defaults: {rate: 0.002}}\n")
	spec.Strategy = &StrategyRef{Name: "mix", File: file}
	c, err := LoadPool(spec, LoadOptions{InterestRates: tradingRates(t)})
	if err != nil {
		t.Fatal(err)
	}
	u := c.Pool.Strategy.Universe
	if u == nil || len(u.Absent) != 1 || u.Absent[0] != (layout.AbsentColumn{Name: "spread", Heading: "SPRD_Q4", ReadFrom: "spread"}) {
		t.Errorf("the universe's absent columns: %+v", u)
	}
}
