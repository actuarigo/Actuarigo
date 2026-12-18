package assets

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// writeOverlay writes an asset overlay file in dir and returns its path.
func writeOverlay(t *testing.T, dir, body string) string {
	t.Helper()
	p := filepath.Join(dir, "prescribed.asset.yaml")
	if err := os.WriteFile(p, []byte("format_version: 1\nasset_overlay: prescribed\n"+body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// overlayBase is the trading fixture: invest-new-money, shortfalls sold pro
// rata, par_decrement defaults.
func overlayBase(t *testing.T) *Config {
	t.Helper()
	c, err := fixturePool("trading", "asset_inforce_rated", "assets_trading")
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// projectOverlay projects c under a run-off of liabilities: 10,000 a month
// out for 20 years.
func projectOverlay(t *testing.T, c *Config) *Result {
	t.Helper()
	liab := make([]float64, 240)
	for k := range liab {
		liab[k] = -10000
	}
	r, err := Project(c, Options{ValuationDate: c.ValuationDate, Months: len(liab), LiabilityCashFlow: liab, MarketValues: true})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

const prescribedOverlay = `label: prescribed rules (test values)
replace:
  defaults: {method: par_decrement, rate: 0.0100, by_rating: {AAA: 0.0010, AA: 0.0040, A: 0.0100, BBB: 0.0250, BB: 0.0600}}
  strategy:
    kind: invest_new_money
    weights: {corp_a_10y: 0.6, corp_bbb_5y: 0.3, cash: 0.1}
    shortfall: borrow
    beyond_limit: sell_shortest
cash:
  borrowing_limit_pct: 0
forbid: [borrowing]
`

// An overlay replacing the strategy and defaults and setting a borrowing
// limit of 0: the copy has them, the original is unchanged, and the
// higher default costs leave less at the end of a run-off (so a solve needs
// more starting assets).
func TestOverlayApply(t *testing.T) {
	c := overlayBase(t)
	before := projectOverlay(t, c)
	o, err := LoadOverlay(writeOverlay(t, t.TempDir(), prescribedOverlay))
	if err != nil {
		t.Fatal(err)
	}
	if o.Name != "prescribed" || o.Label != "prescribed rules (test values)" || len(o.SHA256()) != 64 {
		t.Fatalf("overlay %+v", o)
	}
	cp, err := o.Apply(c)
	if err != nil {
		t.Fatal(err)
	}
	if cp.Strategy.Shortfall != ShortfallBorrow || cp.Strategy.BeyondLimit != ShortfallSellShortest || len(cp.Strategy.Weights) != 3 {
		t.Errorf("copy strategy %+v", cp.Strategy)
	}
	if cp.DefaultsByRating["A"] != 0.0100 || cp.DefaultRate != 0.0100 {
		t.Errorf("copy defaults %v %v", cp.DefaultRate, cp.DefaultsByRating)
	}
	if !cp.Cash.HasBorrowingLimit || cp.Cash.BorrowingLimitPct != 0 || cp.Cash.MinimumPct != 0.005 || !cp.Cash.HasMaximum {
		t.Errorf("copy cash %+v (the cash keys the overlay does not name are the segment's)", cp.Cash)
	}
	if len(cp.Templates) != 4 || cp.Spreads == nil || cp.TransactionCostsBps != 10 {
		t.Errorf("copy kept parts: %d templates, spreads %v, costs %v", len(cp.Templates), cp.Spreads != nil, cp.TransactionCostsBps)
	}
	if c.Strategy.Shortfall != ShortfallSellProRata || c.annualDefault(&c.Bonds[1]) != 0.0005 || c.Cash.HasBorrowingLimit || len(c.Strategy.Weights) != 5 { // C1, rated A
		t.Errorf("the original changed: %+v %v %+v", c.Strategy, c.annualDefault(&c.Bonds[1]), c.Cash)
	}
	after := projectOverlay(t, cp)
	again := projectOverlay(t, c)
	if !reflect.DeepEqual(before, again) {
		t.Error("projecting the original after the overlay differs from before it")
	}
	if sum(after.DefaultLosses) <= sum(before.DefaultLosses) {
		t.Errorf("default losses %v with the overlay, %v without", sum(after.DefaultLosses), sum(before.DefaultLosses))
	}
	n := len(after.Cash) - 1
	if after.TotalAssets(n) >= before.TotalAssets(n) {
		t.Errorf("assets at the end %v with the overlay, %v without: higher defaults must leave less", after.TotalAssets(n), before.TotalAssets(n))
	}
}

// An overlay that replaces nothing the projection reads (a forbid: check
// the config passes) rebuilds the strategy to the same projection.
func TestOverlayRebuildIdentical(t *testing.T) {
	c := overlayBase(t)
	o, err := LoadOverlay(writeOverlay(t, t.TempDir(), "forbid: [borrowing]\n"))
	if err != nil {
		t.Fatal(err)
	}
	cp, err := o.Apply(c)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(projectOverlay(t, c), projectOverlay(t, cp)) {
		t.Error("an overlay replacing nothing moved the projection")
	}
	if !reflect.DeepEqual(c.Strategy, cp.Strategy) || !reflect.DeepEqual(c.Templates, cp.Templates) || !reflect.DeepEqual(c.Cash, cp.Cash) {
		t.Error("an overlay replacing nothing changed the strategy, templates or cash")
	}
}

// Every key an overlay may not override is refused with its reason, and so
// is an unknown key.
func TestOverlayRefusedKeys(t *testing.T) {
	dir := t.TempDir()
	for key, reason := range overlayFixed {
		for _, body := range []string{"replace:\n  " + key + ": x\n", key + ": x\n"} {
			if key == "cash" && !strings.HasPrefix(body, "replace") {
				continue
			}
			_, err := LoadOverlay(writeOverlay(t, dir, body))
			if err == nil || !strings.Contains(err.Error(), "cannot be overridden") || !strings.Contains(err.Error(), reason) {
				t.Errorf("%q: %v", body, err)
			}
		}
	}
	for _, body := range []string{"replace:\n  wibble: 1\n", "wibble: 1\n", "cash:\n  wibble: 1\n", "forbid: [lending]\n", "label: nothing\n"} {
		if _, err := LoadOverlay(writeOverlay(t, dir, body)); err == nil {
			t.Errorf("%q loaded", body)
		}
	}
	p := filepath.Join(dir, "v2.asset.yaml")
	if err := os.WriteFile(p, []byte("format_version: 2\nasset_overlay: x\nforbid: [borrowing]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadOverlay(p); err == nil || !strings.Contains(err.Error(), "format version 1") {
		t.Errorf("format_version 2: %v", err)
	}
}

// forbid: [borrowing] refuses a config whose strategy borrows after the
// overlay. forbid: [external_sales] (VB01_12d) refuses a sale of an
// external, vendor-projected asset only: TestOverlayForbidExternalSales.
func TestOverlayForbid(t *testing.T) {
	c := overlayBase(t)
	dir := t.TempDir()
	o, err := LoadOverlay(writeOverlay(t, dir, `replace:
  strategy: {kind: invest_new_money, weights: {corp_a_10y: 0.9, cash: 0.1}, shortfall: borrow}
forbid: [borrowing]
`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := o.Apply(c); err == nil || !strings.Contains(err.Error(), "forbid: borrowing") {
		t.Errorf("borrowing strategy: %v", err)
	}
}

// sellAsset is a Go strategy that sells holding ID in full at month 1 and
// trades nothing else.
type sellAsset struct{ id string }

func (a sellAsset) Sales(month int, s *State, _ *Context) []Sale {
	if month != 1 {
		return nil
	}
	for i := range s.Holdings {
		if s.Holdings[i].Bond.ID == a.id && !s.Holdings[i].Matured {
			return []Sale{{Holding: i, Fraction: 1, Reason: ReasonShortfall}}
		}
	}
	return nil
}
func (sellAsset) Purchases(int, *State, *Context) []Purchase { return nil }
func (sellAsset) Reinvest(int, *State, *Context) []Purchase  { return nil }

// forbid: [external_sales] forbids selling an external, vendor-projected
// asset only (VB01_12d, Q34). The trading fixture's strategy sells bonds
// pro rata: allowed, and it sells. On a portfolio of a bond and an
// external asset, a strategy that sells the bond is allowed; one that would
// sell the external is refused by the check's name (without the overlay,
// the external cannot be sold either, with the engine's own message).
func TestOverlayForbidExternalSales(t *testing.T) {
	dir := t.TempDir()
	o, err := LoadOverlay(writeOverlay(t, dir, "forbid: [external_sales]\n"))
	if err != nil {
		t.Fatal(err)
	}
	c, err := o.Apply(overlayBase(t))
	if err != nil {
		t.Fatalf("a strategy that sells bonds: %v", err)
	}
	sold := 0.0
	for _, p := range projectOverlay(t, c).SalesProceeds {
		sold += p
	}
	if !(sold > 0) {
		t.Errorf("the trading fixture sold %v: want bond sales", sold)
	}

	mixed := solveFixture(t, "B1,,fixed,500,500,500,0,1,2027-01-31,,,,,,,\nX1,external,,1000,1000,1000,,,,,,,,0,,\n", "X1,12,1000,0\n", "strategy: none\n")
	over, err := o.Apply(mixed)
	if err != nil {
		t.Fatal(err)
	}
	project := func(c *Config, id string) error {
		_, err := Project(c, Options{ValuationDate: c.ValuationDate, Months: 12, Strategy: sellAsset{id}})
		return err
	}
	if err := project(over, "B1"); err != nil {
		t.Errorf("selling the bond under forbid: external_sales: %v", err)
	}
	if err := project(over, "X1"); err == nil || !strings.Contains(err.Error(), "forbid: external_sales") || !strings.Contains(err.Error(), "external asset X1") {
		t.Errorf("selling the external under forbid: external_sales: %v", err)
	}
	if err := project(mixed, "X1"); err == nil || strings.Contains(err.Error(), "forbid") || !strings.Contains(err.Error(), "cannot be sold") {
		t.Errorf("selling the external without the overlay: %v", err)
	}
}

// An overlay strategy whose weights do not sum to 1 fails with the asset
// loader's own message; so does a by_rating rating the scheme does not know.
func TestOverlayLoaderMessages(t *testing.T) {
	c := overlayBase(t)
	dir := t.TempDir()
	for body, want := range map[string]string{
		"replace:\n  strategy: {kind: invest_new_money, weights: {corp_a_10y: 0.5, cash: 0.1}, shortfall: sell_pro_rata}\n": "weights sum to 0.6, not 1",
		"replace:\n  defaults: {method: par_decrement, rate: 0.01, by_rating: {Q: 0.01}}\n":                                 "defaults.by_rating",
		"replace:\n  investment_expense: 0.5\n":                                         "investment_expense = 0.5 looks wrong",
		"replace:\n  templates: [{name: t1, term_years: 5, frequency: 2, rating: A}]\n": "no template of that name",
	} {
		o, err := LoadOverlay(writeOverlay(t, dir, body))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := o.Apply(c); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", body, err, want)
		}
	}
}

// The overlay's hash covers the file and the tables it names.
func TestOverlaySHA256(t *testing.T) {
	dir := t.TempDir()
	table, err := os.ReadFile("../testdata/assets/spreads_by_rating_term.csv")
	if err != nil {
		t.Fatal(err)
	}
	tp := filepath.Join(dir, "spreads.csv")
	if err := os.WriteFile(tp, table, 0o644); err != nil {
		t.Fatal(err)
	}
	p := writeOverlay(t, dir, "replace:\n  spreads: {table: spreads.csv}\n")
	a, err := LoadOverlay(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tp, append(table, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	b, err := LoadOverlay(p)
	if err != nil {
		t.Fatal(err)
	}
	if a.SHA256() == b.SHA256() {
		t.Error("changing the spread table left the overlay's hash unchanged")
	}
	cp, err := b.Apply(overlayBase(t))
	if err != nil {
		t.Fatal(err)
	}
	if cp.Spreads == nil || cp.Spreads.File != tp {
		t.Errorf("spreads read from %v, want %s (relative to the overlay)", cp.Spreads, tp)
	}
}

// On a pool (portfolio holding rules, a strategy with a purchase universe
// and bought_assets), an overlay replacing nothing rebuilds the same
// projection, and replaced defaults reach the holdings and templates that
// carry their own.
func TestOverlayPool(t *testing.T) {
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
	run := func(c *Config) *Result {
		t.Helper()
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
	o, err := LoadOverlay(writeOverlay(t, t.TempDir(), "forbid: [borrowing]\n"))
	if err != nil {
		t.Fatal(err)
	}
	same, err := o.Apply(c)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(run(c), run(same)) || !reflect.DeepEqual(c.Templates, same.Templates) {
		t.Error("an overlay replacing nothing moved the pool's projection")
	}
	o, err = LoadOverlay(writeOverlay(t, t.TempDir(), "replace:\n  defaults: {method: par_decrement, rate: 0.03}\n  investment_expense: 0.002\n"))
	if err != nil {
		t.Fatal(err)
	}
	cp, err := o.Apply(c)
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range []*holdingAssumptions{cp.Bonds[0].assumed, cp.Templates[0].assumed} {
		if x == nil || x.defaultRate != 0.03 || x.expense != 0.002 {
			t.Errorf("assumed %+v, want the overlay's defaults and expense", x)
		}
	}
	if x := c.Templates[0].assumed; x.defaultRate != 0.002 {
		t.Errorf("the original's template changed: %+v", x)
	}
	if sum(run(cp).DefaultLosses) <= sum(run(c).DefaultLosses) {
		t.Error("higher overlay defaults did not raise the pool's default losses")
	}
}

// US4 (VM-20 7.E.1.g): a reinvestment mix file (the built-in VM-20
// alternative, regimes/us_stat/vm20/alternative.yaml: 50% A, 50% AA)
// replaces the reinvestment templates and strategy at the weighted average
// life of the company strategy's templates by its weights (the trading
// fixture's: 10 years at 0.5, 5 at 0.2, 5 at 0.1, 30 at 0.1, cash 0.1 not a
// template, so (5 + 1 + 0.5 + 3) / 0.9 = 10.5556 years, 10.5 in whole half
// years), its hash its own; a segment with no strategy is left as it is; a
// file with no mix is refused as the alternative.
func TestOverlayAlternativeStrategy(t *testing.T) {
	c := overlayBase(t)
	o, err := LoadOverlay(writeOverlay(t, t.TempDir(), "replace:\n  investment_expense: 0.001\n"))
	if err != nil {
		t.Fatal(err)
	}
	mix, err := LoadOverlay("../regimes/us_stat/vm20/alternative.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := o.WithReinvestmentOf(o); err == nil {
		t.Error("a file with no mix taken as the alternative")
	}
	alt, err := o.WithReinvestmentOf(mix)
	if err != nil {
		t.Fatal(err)
	}
	if alt.SHA256() == o.SHA256() || !alt.HasNotes() {
		t.Fatal("the alternative's hash is the company overlay's, or it has no notes")
	}
	cp, err := alt.Apply(c)
	if err != nil {
		t.Fatal(err)
	}
	if len(cp.Templates) != 2 {
		t.Fatalf("templates %+v", cp.Templates)
	}
	for i, want := range []string{"A", "AA"} {
		if tp := cp.Templates[i]; tp.Rating != want || tp.TermMonths != 126 || tp.TermYears != 10.5 {
			t.Errorf("template %d: %+v, want rated %s of 126 months", i, tp, want)
		}
	}
	if cp.Strategy.Kind != StrategyNewMoney || len(cp.Strategy.Weights) != 2 || cp.Strategy.Weights[0] != (Weight{0, 0.5}) || cp.Strategy.Weights[1] != (Weight{1, 0.5}) ||
		cp.Strategy.Shortfall != ShortfallSellProRata {
		t.Errorf("strategy %+v", cp.Strategy)
	}
	if n := cp.Notes(); len(n) != 1 || !strings.Contains(n[0], "7.E.1.g") || !strings.Contains(n[0], "10.5") {
		t.Errorf("notes %v", n)
	}
	if plain, err := o.Apply(c); err != nil || len(plain.Templates) != 4 {
		t.Fatalf("the company overlay changed: %v %v", plain, err)
	}
	held, err := LoadOverlay(writeOverlay(t, t.TempDir(), "replace:\n  strategy: none\n"))
	if err != nil {
		t.Fatal(err)
	}
	ha, err := held.WithReinvestmentOf(mix)
	if err != nil {
		t.Fatal(err)
	}
	cpn, err := ha.Apply(overlayBase(t))
	if err != nil {
		t.Fatal(err)
	}
	if cpn.Strategy.Kind != StrategyNone || !strings.Contains(strings.Join(cpn.Notes(), " "), "reinvests nothing") {
		t.Errorf("a segment reinvesting nothing: %+v %v", cpn.Strategy, cpn.Notes())
	}
}
