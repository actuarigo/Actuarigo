package assets

import (
	"reflect"
	"strings"
	"testing"
)

// tierState is a state of holdings with market value mv[i] (par, book and
// market value equal unless gain gives market − book per par), maturing in
// month 60 + i, holding i in tier tiers[i] (saleNever for never).
func tierState(mv []float64, tiers []saleTier, gain []float64) *State {
	s := &State{Holdings: make([]Holding, len(mv))}
	for i := range mv {
		b := &Bond{ID: string(rune('A' + i)), couponMonths: []int{60 + i}, assumed: &holdingAssumptions{tier: tiers[i]}}
		book := mv[i]
		if gain != nil {
			book = mv[i] - gain[i]*mv[i]
		}
		s.Holdings[i] = Holding{Bond: b, Par: mv[i], BookValue: book, MarketValue: mv[i]}
	}
	return s
}

// fractions are the sales' fractions by holding.
func fractions(n int, sales []Sale) []float64 {
	out := make([]float64, n)
	for _, s := range sales {
		out[s.Holding] += s.Fraction
	}
	return out
}

func checkFractions(t *testing.T, got, want []float64) {
	t.Helper()
	for i := range want {
		if !near(got[i], want[i], 1e-12) {
			t.Fatalf("sold fractions %v, want %v", got, want)
		}
	}
}

// Benchmark (closed form): A in tier 1, B and C in tier 2, sell_pro_rata.
// A shortfall of 60% of A's proceeds sells 0.6 of A only; a shortfall of
// A's proceeds plus half of B's and C's sells A whole and half of B and C.
func TestSalePriorityProRataByTier(t *testing.T) {
	a := &NewMoney{Spec: &StrategySpec{Shortfall: ShortfallSellProRata}}
	s := tierState([]float64{100, 200, 300}, []saleTier{1, 2, 2}, nil)
	x := &Context{Month: 1}
	checkFractions(t, fractions(3, a.cover(s, x, 60, nil)), []float64{0.6, 0, 0})
	checkFractions(t, fractions(3, a.cover(s, x, 100+0.5*(200+300), nil)), []float64{1, 0.5, 0.5})
	// One tier: every holding by the same fraction, as without the key.
	one := tierState([]float64{100, 200, 300}, []saleTier{1, 1, 1}, nil)
	checkFractions(t, fractions(3, a.cover(one, x, 60, nil)), []float64{0.1, 0.1, 0.1})
	// Tiers need not be consecutive, nor in holding order.
	gap := tierState([]float64{100, 200, 300}, []saleTier{7, 3, 7}, nil)
	checkFractions(t, fractions(3, a.cover(gap, x, 300, nil)), []float64{0.25, 1, 0.25})
}

// sell_losses_first orders the holdings within a tier; equal losses in two
// tiers do not pool.
func TestSalePriorityLossesFirstByTier(t *testing.T) {
	a := &NewMoney{Spec: &StrategySpec{Shortfall: ShortfallSellLossesFirst}}
	// A (tier 1) and B (tier 2) lose 10% of par, C (tier 1) none.
	s := tierState([]float64{100, 100, 100}, []saleTier{1, 2, 1}, []float64{-0.1, -0.1, 0})
	x := &Context{Month: 1}
	checkFractions(t, fractions(3, a.cover(s, x, 50, nil)), []float64{0.5, 0, 0})
	checkFractions(t, fractions(3, a.cover(s, x, 150, nil)), []float64{1, 0, 0.5})
	checkFractions(t, fractions(3, a.cover(s, x, 250, nil)), []float64{1, 0.5, 1})
}

// A never holding is not sold, even for a shortfall beyond everything else;
// the shortfall left over stays in cash (borrowed), as when everything has
// been sold.
func TestSalePriorityNever(t *testing.T) {
	a := &NewMoney{Spec: &StrategySpec{Shortfall: ShortfallSellShortest}}
	s := tierState([]float64{100, 200, 300}, []saleTier{saleNever, 1, 2}, nil)
	if s.Sellable(0) || !s.Sellable(1) {
		t.Fatal("a never holding is sellable")
	}
	if tier, never := s.SaleTier(0); !never || tier != 0 {
		t.Fatalf("SaleTier(never) = %d, %v", tier, never)
	}
	if tier, never := s.SaleTier(2); never || tier != 2 {
		t.Fatalf("SaleTier(2) = %d, %v", tier, never)
	}
	got := fractions(3, a.cover(s, &Context{Month: 1}, 10000, nil))
	checkFractions(t, got, []float64{0, 1, 1})
	// sell_shortest tier by tier: B (tier 1) whole, then 60 of C's 300
	// (tier 2).
	checkFractions(t, fractions(3, a.cover(s, &Context{Month: 1}, 260, nil)), []float64{0, 1, 0.2})
}

// A target mix's overweight bucket sells its tier 1 holdings first; a
// never holding is in T and in no bucket.
func TestSalePriorityRebalance(t *testing.T) {
	mix := func() *TargetMix {
		return &TargetMix{NewMoney{Spec: &StrategySpec{Shortfall: ShortfallSellProRata, RebalanceMonths: 1,
			Buckets: []Bucket{{Name: "all", TermLo: 0, TermHi: 100, Target: 0.5}}}}}
	}
	x := &Context{Month: 12}
	// T = 300 (C, never, counted), the bucket A + B = 200 against a target of
	// 150: the excess 50 is half of A (tier 1); B (tier 2) is not sold.
	s := tierState([]float64{100, 100, 100}, []saleTier{1, 2, saleNever}, nil)
	checkFractions(t, fractions(3, mix().Sales(12, s, x)), []float64{0.5, 0, 0})
	// An excess beyond tier 1: A whole, the rest from B. Target 0.1 of 300:
	// excess 170, A's 100 then 70 of B.
	m := mix()
	m.Spec.Buckets[0].Target = 0.1
	checkFractions(t, fractions(3, m.Sales(12, s, x)), []float64{1, 0.7, 0})
	// One tier: the bucket's holdings by the same fraction.
	one := tierState([]float64{100, 100, 100}, []saleTier{1, 1, saleNever}, nil)
	checkFractions(t, fractions(3, mix().Sales(12, one, x)), []float64{0.25, 0.25, 0})
}

func TestSaleTierValues(t *testing.T) {
	for _, c := range []struct {
		in   any
		want saleTier
		err  string
	}{
		{uint64(1), 1, ""}, {int64(3), 3, ""}, {float64(2), 2, ""}, {"never", saleNever, ""}, {"4", 4, ""},
		{uint64(0), 0, "sale_priority 0 is not a sale tier"}, {int64(-1), 0, "sale_priority -1 is not a sale tier"},
		{1.5, 0, "sale_priority 1.5 is not a sale tier"}, {"sometimes", 0, `sale_priority "sometimes" is not a sale tier`},
		{true, 0, "is not a sale tier"},
	} {
		var got saleTier
		err := got.UnmarshalYAML(func(v any) error { reflect.ValueOf(v).Elem().Set(reflect.ValueOf(c.in)); return nil })
		if c.err == "" && (err != nil || got != c.want) || c.err != "" && (err == nil || !strings.Contains(err.Error(), c.err)) {
			t.Errorf("%v: got %v, %v; want %v, %q", c.in, got, err, c.want, c.err)
		}
	}
	if _, err := (saleTier(0)).FromNumber(0); err == nil {
		t.Error("FromNumber(0) accepted")
	}
	if got, err := (saleTier(0)).FromNumber(2); err != nil || got != 2 {
		t.Errorf("FromNumber(2) = %v, %v", got, err)
	}
}

// salePool is a pool of one portfolio of bonds A1 (A) and B1 (BBB) and the
// external X1, on assumptions with extra appended, and a strategy file
// body (none: no strategy).
func salePool(t *testing.T, d *poolDir, extra, strategy string) (*Config, error) {
	t.Helper()
	flowLayout := d.layout("flows", RecordExternalCashflows, flowHead)
	spec := d.spec(oldSpec(oldPortfolio{Name: "a", Assumptions: d.write("a.yaml", flatAssumptions+extra),
		Holdings: []FileRef{d.holdings("bonds", RecordBondHoldings, "asset_id,coupon_type,par,book_value,market_value,coupon_rate,frequency,maturity_date,rating,liq\n"+
			strings.TrimSuffix(bondA, "\n")+",3\n"+strings.TrimSuffix(bondB, "\n")+",\n", "liq"),
			d.holdings("ext", RecordExternalHoldings, extHead+"X1,100000,100000,99000,AA\n")},
		Cashflows: []FileRef{{File: d.write("flows.csv", flowHead+extFlows("X1")), Layout: flowLayout}}}))
	if strategy != "" {
		spec.Strategy = &StrategyRef{Name: "s", File: d.write("s.yaml", strategy)}
	}
	return LoadPool(spec, LoadOptions{InterestRates: tradingRates(t)})
}

const saleStrategy = "kind: invest_new_money\nweights: {t5: 0.9, cash: 0.1}\nshortfall: sell_pro_rata\ncash: {rate: 0.02}\n" +
	"templates:\n  - {name: t5, term_years: 5, frequency: 2, rating: A, spread: 0.01}\n"

func TestSalePriorityLoad(t *testing.T) {
	d := newPoolDir(t)
	rules := "sale_priority:\n  - {kind: external, value: never}\n  - {rating: BBB, value: 2}\n  - {from_holdings: liq, default: 1}\n"
	c, err := salePool(t, d, rules, saleStrategy+"bought_assets: {sale_priority: [{rating: A, value: 2}, {value: 1}]}\n")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]saleTier{}
	for i := range c.Bonds {
		got[c.Bonds[i].ID] = c.Bonds[i].saleTier()
	}
	if !reflect.DeepEqual(got, map[string]saleTier{"A1": 3, "B1": 2, "X1": saleNever}) {
		t.Fatalf("tiers %v", got)
	}
	if c.Templates[0].assumed.tier != 2 {
		t.Fatalf("bought tier %v", c.Templates[0].assumed.tier)
	}
	if st := c.Pool.Portfolios[0].SaleTiers; st == nil || st.String() != "tiers 2, 3; never 1" {
		t.Fatalf("load report summary %v", st)
	}
	// Absent: tier 1 everywhere, no summary.
	c, err = salePool(t, newPoolDir(t), "", saleStrategy)
	if err != nil {
		t.Fatal(err)
	}
	for i := range c.Bonds {
		if c.Bonds[i].saleTier() != 1 {
			t.Fatalf("%s: tier %v without sale_priority", c.Bonds[i].ID, c.Bonds[i].saleTier())
		}
	}
	if c.Pool.Portfolios[0].SaleTiers != nil {
		t.Fatal("a summary without sale_priority")
	}
	// codes on a holdings attribute (a blank cell, X1's and B1's, the default).
	if c, err = salePool(t, newPoolDir(t), "sale_priority: {from_holdings: liq, codes: {'3': 2}, default: never}\n", ""); err != nil {
		t.Fatal(err)
	} else if c.Bonds[0].saleTier() != 2 || c.Bonds[1].saleTier() != saleNever || c.Bonds[2].saleTier() != saleNever {
		t.Fatalf("codes: %v, %v, %v", c.Bonds[0].saleTier(), c.Bonds[1].saleTier(), c.Bonds[2].saleTier())
	}
}

func TestSalePriorityErrors(t *testing.T) {
	ext := "  - {kind: external, value: never}\n"
	for name, c := range map[string]struct{ extra, strategy, want string }{
		"zero":      {"sale_priority:\n" + ext + "  - {value: 0}\n", "", "sale_priority 0 is not a sale tier: give an integer from 1 (sold first), or never"},
		"fraction":  {"sale_priority:\n" + ext + "  - {value: 1.5}\n", "", "sale_priority 1.5 is not a sale tier"},
		"text":      {"sale_priority:\n" + ext + "  - {value: sometimes}\n", "", `sale_priority "sometimes" is not a sale tier`},
		"negative":  {"sale_priority: -2\n", "", "sale_priority -2 is not a sale tier"},
		"external":  {"sale_priority: 1\n", "", "X1 (" /* the file */},
		"uncovered": {"sale_priority:\n" + ext + "  - {rating: A, value: 1}\n", "", "no rule matches"},
		"attribute": {"sale_priority: {from_holdings: liq}\n", "", "holdings attribute liq is blank"},
		"read 0":    {"sale_priority:\n" + ext + "  - {from_holdings: liq, default: 0}\n", "", "sale_priority 0 is not a sale tier"},
		"bought missing": {"sale_priority:\n" + ext + "  - {value: 1}\n", saleStrategy,
			`missing required key "bought_assets.sale_priority"`},
		"bought alone": {"", saleStrategy + "bought_assets: {sale_priority: 1}\n",
			"bought_assets.sale_priority is given, but the pool's portfolios give no sale_priority"},
		"bought zero": {"sale_priority:\n" + ext + "  - {value: 1}\n", saleStrategy + "bought_assets: {sale_priority: 0}\n",
			"sale_priority 0 is not a sale tier"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := salePool(t, newPoolDir(t), c.extra, c.strategy)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got %v, want %q", err, c.want)
			}
			if name == "external" && !strings.Contains(err.Error(), "external assets are hold-only") {
				t.Fatalf("got %v", err)
			}
		})
	}
	// One portfolio of two gives the key.
	d := newPoolDir(t)
	spec := d.spec(oldSpec(oldPortfolio{Name: "p", Assumptions: d.write("p.yaml", flatAssumptions+"sale_priority: 1\n"), Holdings: []FileRef{d.holdings("p", RecordBondHoldings, bondHead+bondA)}}),
		oldSpec(oldPortfolio{Name: "q", Assumptions: d.write("q.yaml", flatAssumptions), Holdings: []FileRef{d.holdings("q", RecordBondHoldings, bondHead+bondB)}}))
	_, err := LoadPool(spec, LoadOptions{InterestRates: tradingRates(t)})
	if err == nil || !strings.Contains(err.Error(), "portfolio q gives no sale_priority") || !strings.Contains(err.Error(), "but portfolio p does") {
		t.Fatalf("got %v", err)
	}
}

// Every holding in tier 1 projects exactly as no sale_priority, to the bit;
// a tier that changes what is sold first projects differently.
func TestSalePriorityOneTierIsAbsent(t *testing.T) {
	run := func(extra, bought string) *Result {
		t.Helper()
		strategy := saleStrategy
		if bought != "" {
			strategy += "bought_assets: {sale_priority: " + bought + "}\n"
		}
		c, err := salePool(t, newPoolDir(t), extra, strategy)
		if err != nil {
			t.Fatal(err)
		}
		liab := make([]float64, 48)
		for k := range liab {
			liab[k] = 2000
			if k >= 24 {
				liab[k] = -60000 // net outgo: shortfall sales
			}
		}
		r, err := Project(c, Options{ValuationDate: poolVal, Months: 48, LiabilityCashFlow: liab, OpeningCash: 100000, MarketValues: true})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	absent := run("", "")
	one := run("sale_priority: [{kind: external, value: never}, {value: 1}]\n", "1")
	if !reflect.DeepEqual(absent, one) {
		t.Fatal("every holding in tier 1 projects differently from no sale_priority")
	}
	sales := 0
	for _, tr := range absent.Trades {
		if tr.Kind == KindSell {
			sales++
		}
	}
	if sales == 0 {
		t.Fatal("no sales: the test does not exercise the sale rule")
	}
	tiered := run("sale_priority: [{kind: external, value: never}, {rating: BBB, value: 2}, {value: 1}]\n", "1")
	if reflect.DeepEqual(absent, tiered) {
		t.Fatal("selling B1 last projects as selling it pro rata")
	}
}
