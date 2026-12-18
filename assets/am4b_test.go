package assets

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/scenarios"
)

// AM4b: the strategies and the new holdings: target-mix buckets of cm
// ratings, the remaining term to the current final principal month,
// partial sales of scheduled holdings, call and prepayment cash, and the
// solve's scale.

// am4bAssumptions: letters for the bonds, no defaults, no expenses.
const am4bAssumptions = "ratings: {scheme: letters}\n" + extAssumptions

// cmLoan is an interest-only fixed 5% monthly loan of par p rated rating,
// originated at the valuation date with its balloon at month n, at book =
// par and its value on a flat 5% curve.
func cmLoan(id string, p float64, rating string, n int) string {
	return fmt.Sprintf("%s,fixed,%v,%v,%.17g,0.05,12,%s,%s,0,,%s,,\n", id, p, p, p*ioValue(n, 0.05, 0.05),
		poolVal.Format("2006-01-02"), addMonths(poolVal, n).Format("2006-01-02"), rating)
}

// loadAM4b loads one portfolio of mortgage rows and bond rows (bondHead's
// columns) on rates, with the assumptions body and a strategy file body
// ("": none).
func loadAM4b(t *testing.T, body string, rates *scenarios.InterestRates, mortgages, bonds, strategy string) (*Config, error) {
	t.Helper()
	d := newPoolDir(t)
	var files []FileRef
	if mortgages != "" {
		files = append(files, d.holdings("loans", RecordMortgageHoldings, mortgageHead+mortgages))
	}
	if bonds != "" {
		files = append(files, d.holdings("bonds", RecordBondHoldings, bondHead+bonds))
	}
	spec := d.spec(oldSpec(oldPortfolio{Name: "a", Assumptions: d.write("a.yaml", body), Holdings: files}))
	if strategy != "" {
		spec.Strategy = &StrategyRef{Name: "s", File: d.write("s.yaml", strategy)}
	}
	return LoadPool(spec, LoadOptions{InterestRates: rates})
}

// mixState is a mortgage M (CM1) worth m and a bond B (A) worth b, par =
// book = market value, both maturing at month 60, with no cash; M in tier
// mTier.
func mixState(m, b float64, mTier saleTier) *State {
	s := &State{Holdings: make([]Holding, 2)}
	for i, x := range []struct {
		id, rating string
		v          float64
		tier       saleTier
	}{{"M", "CM1", m, mTier}, {"B", "A", b, 1}} {
		bd := &Bond{ID: x.id, Rating: x.rating, couponMonths: []int{60}, assumed: &holdingAssumptions{tier: x.tier}}
		s.Holdings[i] = Holding{Bond: bd, Par: x.v, BookValue: x.v, MarketValue: x.v, AccruedInterest: 0}
	}
	return s
}

// cmMix is a target mix rebalancing every 12 months with no tolerance: a
// bucket of CM1 and CM2 (no templates) at 30% and a bucket of A bonds at
// 70%.
func cmMix() *TargetMix {
	return &TargetMix{NewMoney{Spec: &StrategySpec{Kind: StrategyTargetMix, Shortfall: ShortfallSellProRata, RebalanceMonths: 12,
		Buckets: []Bucket{
			{Name: "cm", Ratings: []string{"CM1", "CM2"}, TermHi: 10, Target: 0.3},
			{Name: "bonds", Ratings: []string{"A"}, TermHi: 30, Templates: []int{0}, Target: 0.7}}}}}
}

// The benchmark (closed form): a mortgage worth 40% of T at month 12, its
// bucket's target 30%: the rebalance sells (0.40 − 0.30) / 0.40 = 0.25 of
// it, nothing of the bond (its bucket is under target), proceeds 0.25 of
// its market value. With the mortgage in sale_priority's never tier: no
// sale; it counts in T and in no bucket.
func TestMixCMBucketBenchmark(t *testing.T) {
	x := &Context{Month: 12}
	s := mixState(400, 600, 1)
	m := cmMix()
	v, of, total := m.values(s, x)
	if total != 1000 || of[0] != 0 || of[1] != 1 || v[0] != 400 || v[1] != 600 {
		t.Fatalf("buckets %v of %v, T %v", v, of, total)
	}
	sales := m.Sales(12, s, x)
	if len(sales) != 1 || sales[0].Holding != 0 || !near(sales[0].Fraction, (0.40-0.30)/0.40, 1e-15) || sales[0].Reason != ReasonRebalance {
		t.Fatalf("sales %+v, want 0.25 of M", sales)
	}
	if got := SaleProceeds(&s.Holdings[0], sales[0].Fraction, 0); !near(got, 0.25*400, 1e-15) {
		t.Fatalf("proceeds %v, want %v", got, 0.25*400)
	}
	// Not a rebalance month: nothing.
	if got := m.Sales(11, s, &Context{Month: 11}); len(got) != 0 {
		t.Fatalf("month 11: %+v", got)
	}

	never := mixState(400, 600, saleNever)
	v, of, total = m.values(never, x)
	if total != 1000 || of[0] != -1 || v[0] != 0 {
		t.Fatalf("never: buckets %v of %v, T %v", v, of, total)
	}
	if got := m.Sales(12, never, x); len(got) != 0 {
		t.Fatalf("never: sales %+v", got)
	}

	// A mortgage whose rating no bucket lists is in T and in no bucket, as a
	// bond in no bucket is: CM3 against a CM1, CM2 bucket.
	off := mixState(400, 600, 1)
	off.Holdings[0].Bond.Rating = "CM3"
	if v, of, total = m.values(off, x); total != 1000 || of[0] != -1 || v[0] != 0 || len(m.Sales(12, off, x)) != 0 {
		t.Fatalf("CM3: buckets %v of %v, T %v", v, of, total)
	}
}

// A bucket of cm ratings only takes no templates and buys nothing: under
// target, it leaves the investable cash to the buckets that buy.
func TestMixCMBucketBuysNothing(t *testing.T) {
	m := cmMix()
	m.Spec.Buckets[0].Target, m.Spec.Buckets[1].Target = 0.5, 0.5
	if !m.Spec.Buckets[0].heldOnly() || m.Spec.Buckets[1].heldOnly() || (&Bucket{}).heldOnly() || (&Bucket{Ratings: []string{"CM1", "A"}}).heldOnly() {
		t.Fatal("heldOnly")
	}
	// M 100, B 300, cash 600: T 1000. The cm bucket needs 400, the bonds 200:
	// only the bonds' 200 is bought, unscaled by the cm bucket's need.
	s := mixState(100, 300, 1)
	s.Cash = 600
	sp := 0.01
	x := &Context{Month: 12, Curve: zeroCurve{}, Templates: []Template{{Name: "a10", TermYears: 10, TermMonths: 120, Frequency: 2, Rating: "A", Spread: &sp}}}
	got := m.Purchases(12, s, x)
	if len(got) != 1 || got[0].Bond.Par != 200 {
		t.Fatalf("purchases %+v", got)
	}
}

const am4bTemplates = "templates:\n  - {name: a10, term_years: 10, frequency: 2, rating: A, spread: 0.01}\ncash: {rate: 0.02}\n"

// Loading: a bucket's ratings take cm keys (in any case) beside the
// scheme's; a cm-only bucket needs no templates; a template that cannot land
// in it, a cm key out of the scale, and a bucket of scheme ratings without
// templates are errors.
func TestMixCMBucketLoad(t *testing.T) {
	strat := func(buckets string) string {
		return "kind: target_mix\nweights: {a10: 1}\nshortfall: sell_pro_rata\nrebalance_months: 12\ntolerance: 0\n" + am4bTemplates +
			"buckets:\n" + buckets + "targets: {cm: 0.3, bonds: 0.7}\n"
	}
	loans := cmLoan("M1", 400000, "CM1", 60)
	bonds := "B1,fixed,600000,600000,600000,0.05,2,2036-01-31,A\n"
	ok := strat("  - {name: cm, ratings: [cm1, CM2], term_band: [0, 10]}\n  - {name: bonds, ratings: [a], term_band: [0, 30], templates: [a10]}\n")
	c, err := loadAM4b(t, am4bAssumptions, dropRates(-1, 0), loans, bonds, ok)
	if err != nil {
		t.Fatal(err)
	}
	if got := c.Strategy.Buckets; strings.Join(got[0].Ratings, ",") != "CM1,CM2" || got[0].Templates != nil || got[1].Ratings[0] != "A" {
		t.Fatalf("buckets %+v", got)
	}
	for _, x := range []struct{ buckets, want string }{
		{"  - {name: cm, ratings: [CM1], term_band: [0, 10], templates: [a10]}\n  - {name: bonds, ratings: [A], term_band: [0, 30], templates: [a10]}\n",
			"bucket cm buys a10 (rating A, 10 years), which lands in bucket bonds when bought"},
		{"  - {name: cm, ratings: [CM9], term_band: [0, 10]}\n  - {name: bonds, ratings: [A], term_band: [0, 30], templates: [a10]}\n",
			"bucket cm: rating CM9 is in neither"},
		{"  - {name: cm, ratings: [CM1, A], term_band: [0, 10]}\n  - {name: bonds, ratings: [A], term_band: [0, 30], templates: [a10]}\n",
			"bucket cm: give the templates it buys"},
	} {
		_, err := loadAM4b(t, am4bAssumptions, dropRates(-1, 0), loans, bonds, strat(x.buckets))
		if err == nil || !strings.Contains(err.Error(), x.want) {
			t.Errorf("%s: got %v, want %q", strings.TrimSpace(x.buckets), err, x.want)
		}
	}

	// Projected: the loaded strategy's month-12 rebalance sells the
	// mortgage's excess over 30% of T, at its market value, and buys no
	// mortgage.
	spy := &mixSpy{TargetMix: c.NewStrategy().(*TargetMix), at: 12}
	r := projectExt(t, c, 13, spy)
	if !(spy.want > 0 && spy.want < 1) {
		t.Fatalf("the mortgage's excess share %v", spy.want)
	}
	var sold *Trade
	for i := range r.Trades {
		tr := &r.Trades[i]
		if tr.Kind == KindSell && tr.Holding == "M1" {
			sold = tr
		}
		if tr.Kind == KindBuy && tr.Template == "" {
			t.Fatalf("bought a holding: %+v", tr)
		}
	}
	if sold == nil || sold.Month != 12 || !near(sold.Par, spy.want*spy.par, 1e-12) || !near(sold.Proceeds, spy.want*(spy.mv+spy.ai), 1e-12) || sold.Reason != ReasonRebalance {
		t.Fatalf("sale %+v, want %v of par %v at mv %v", sold, spy.want, spy.par, spy.mv)
	}
}

// mixSpy records, at month at, the mortgage's (holding 0's) excess share
// (V_cm − 0.3 T) / V_cm, its par, market value and accrued interest.
type mixSpy struct {
	*TargetMix
	at                int
	want, par, mv, ai float64
}

func (m *mixSpy) Sales(month int, s *State, x *Context) []Sale {
	if month == m.at {
		v, _, total := m.values(s, x)
		h := &s.Holdings[0]
		m.want, m.par, m.mv, m.ai = (v[0]-0.3*total)/v[0], h.Par, h.MarketValue, h.AccruedInterest
	}
	return m.TargetMix.Sales(month, s, x)
}

// sell_shortest through the strategy (cash kept, a liability outgo beyond
// it): a shortfall at month 58 sells
// the mortgage (balloon at month 60) before the bond maturing at month 72;
// at month 62, after the mortgage's extension to month 84, the bond first.
func TestSellShortestExtendedMortgage(t *testing.T) {
	bond := fmt.Sprintf("B1,fixed,1000000,1000000,1000000,0.05,12,%s,\n", addMonths(poolVal, 72).Format("2006-01-02"))
	body := extAssumptions + "extension: {trigger: [{kind: mortgages, value: 0.01}], share: [{kind: mortgages, value: 0.5}], months: [{kind: mortgages, value: 24}]}\n"
	c, err := loadExt(t, body, dropRates(1, 0.06), ioLoan("M1"), bond)
	if err != nil {
		t.Fatal(err)
	}
	sells := func(month int, out float64) string {
		strat := &NewMoney{Spec: &StrategySpec{Kind: StrategyNewMoney, Shortfall: ShortfallSellShortest, Weights: []Weight{{Template: -1, Weight: 1}}}}
		liab := make([]float64, month)
		liab[month-1] = -out
		r, err := Project(c, Options{ValuationDate: poolVal, Months: month, Strategy: strat, MarketValues: true, LiabilityCashFlow: liab})
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, tr := range r.Trades {
			if tr.Kind == KindSell {
				ids = append(ids, tr.Holding)
			}
		}
		return strings.Join(ids, ",")
	}
	if got := sells(58, 1e6); got != "M1" {
		t.Fatalf("month 58 sold %q, want M1", got)
	}
	if got := sells(62, 1.5e6); got != "B1" {
		t.Fatalf("month 62 sold %q, want B1 (M1 extended to month 84)", got)
	}
}

// sellAt sells a fraction of holding 0 at month at.
type sellAt struct {
	NoTrades
	at int
	f  float64
}

func (s sellAt) Sales(month int, _ *State, _ *Context) []Sale {
	if month == s.at {
		return []Sale{{Holding: 0, Fraction: s.f, Reason: ReasonRebalance}}
	}
	return nil
}

// A 50% sale of a sinker at month 6 halves every later sink (the schedule
// is shares of the current par); a 50% sale of a mortgage in extension
// halves its extended balance, which stays in extension and pays at its
// new date.
func TestPartialSaleScalesSchedule(t *testing.T) {
	d := newPoolDir(t)
	c, err := loadSinks(t, d, flatSix(t, d), "", "S1,fixed,1000000,1000000,1000000,0.06,1,2031-01-31,2027-01-31,200000,1,,\n", "", false)
	if err != nil {
		t.Fatal(err)
	}
	base := projectSinks(t, c, 60)
	half, err := Project(c, Options{ValuationDate: c.ValuationDate, Months: 60, Strategy: sellAt{at: 6, f: 0.5}, MarketValues: true})
	if err != nil {
		t.Fatal(err)
	}
	for k := 6; k < 60; k++ {
		if !near(half.Principal[k], 0.5*base.Principal[k], 1e-12) || !near(half.Par[k], 0.5*base.Par[k], 1e-12) {
			t.Fatalf("month %d: principal %v par %v, unsold %v %v", k+1, half.Principal[k], half.Par[k], base.Principal[k], base.Par[k])
		}
	}
	if half.Principal[11] != 100000 || half.Par[59] != 0 {
		t.Fatalf("first sink %v, par at maturity %v", half.Principal[11], half.Par[59])
	}

	m, err := loadExt(t, extAssumptions+benchExtension, dropRates(1, 0.06), ioLoan("M1"), "")
	if err != nil {
		t.Fatal(err)
	}
	r := projectExt(t, m, 96, sellAt{at: 70, f: 0.5})
	for k := 70; k < 83; k++ {
		if !near(r.Par[k], 250000, 1e-12) || r.ExtendedBalance[k] != r.Par[k] {
			t.Fatalf("month %d: par %v extended %v", k+1, r.Par[k], r.ExtendedBalance[k])
		}
	}
	if !near(r.Principal[83], 250000, 1e-12) || r.Par[83] != 0 || r.ExtendedBalance[83] != 0 {
		t.Fatalf("month 84: principal %v par %v extended %v", r.Principal[83], r.Par[83], r.ExtendedBalance[83])
	}
}

// Call and prepayment cash goes to cash like any principal and the strategy
// reinvests it: a callable bond called at month 36 and a prepaying mortgage
// under invest_new_money into one template leave no cash at any month end,
// and the called principal is bought back in the call month.
func TestCallAndPrepaymentCashReinvested(t *testing.T) {
	d := newPoolDir(t)
	strat := d.write("s.yaml", "kind: invest_new_money\nweights: {a10: 1}\nshortfall: sell_pro_rata\n"+am4bTemplates)
	call := d.holdings("bonds", RecordBondHoldings, callHead+callBond("C1", "2029-01-31", "1.00"))
	loans := d.holdings("loans", RecordMortgageHoldings, mortgageHead+cmLoan("M1", 1e6, "CM1", 60))
	spec := d.spec(oldSpec(oldPortfolio{Name: "a", Assumptions: d.write("a.yaml", am4bAssumptions+"prepayment: {cpr: [{kind: mortgages, value: 0.1}]}\n"), Holdings: []FileRef{call, loans}}))
	spec.Strategy = &StrategyRef{Name: "s", File: strat}
	c, err := LoadPool(spec, LoadOptions{InterestRates: dropRates(30, 0.03)})
	if err != nil {
		t.Fatal(err)
	}
	r, err := Project(c, Options{ValuationDate: poolVal, Months: 48, MarketValues: true})
	if err != nil {
		t.Fatal(err)
	}
	if r.CalledPrincipal == nil || r.CalledPrincipal[35] != 1000 || r.Prepayment == nil || !(r.Prepayment[0] > 0) {
		t.Fatalf("called %v, prepaid %v", r.CalledPrincipal, r.Prepayment)
	}
	for k := range 48 {
		if math.Abs(r.Cash[k]) > 1e-6 {
			t.Fatalf("month %d: cash %v left uninvested", k+1, r.Cash[k])
		}
		if r.Prepayment[k] > 0 && !(r.Purchases[k] > 0) {
			t.Fatalf("month %d: prepayment %v, nothing bought", k+1, r.Prepayment[k])
		}
	}
	if !(r.Purchases[35] > r.Purchases[34]+500) {
		t.Fatalf("call month purchases %v, month before %v", r.Purchases[35], r.Purchases[34])
	}
}

// The solve: RunOff on a portfolio of a sinker and a mortgage finds the
// scale (par in thousands, as the solve's tolerances expect), and the
// scaled projection's flows are the unscaled ones times it.
func TestSolveSinkerAndMortgage(t *testing.T) {
	d := newPoolDir(t)
	sinker := d.holdings("bonds", RecordBondHoldings, sinkHead+"S1,fixed,1000,1000,1000,0.06,1,2031-01-31,2027-01-31,200,1,,\n")
	loans := d.holdings("loans", RecordMortgageHoldings, mortgageHead+cmLoan("M1", 500, "CM1", 48))
	spec := d.spec(oldSpec(oldPortfolio{Name: "a", Assumptions: d.write("a.yaml", sinkAssume), Holdings: []FileRef{sinker, loans}}))
	c, err := LoadPool(spec, LoadOptions{InterestRates: flatSix(t, d)})
	if err != nil {
		t.Fatal(err)
	}
	liab := flowAt(60, map[int]float64{12: -300, 36: -400, 48: -500, 60: -300})
	res, err := Solve(SolveInput{Config: c, Options: Options{ValuationDate: poolVal, Months: 60, LiabilityCashFlow: liab}, Target: RunOff{}})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Settled || !(res.Scale > 0 && res.Scale < 2) {
		t.Fatalf("s = %v (settled %v: %s)", res.Scale, res.Settled, res.Reason)
	}
	// The hold-only portfolio produces cumulative cash at unit scale of
	// 285, 819, 1,568 and 1,780 in months 12, 36, 48 and 60. Cumulative
	// liability outgo is 300, 700, 1,200 and 1,500 at those dates. There
	// are no liability withdrawals between them. Month 12 needs the
	// largest scale: (300 - 0.01)/285. At this scale, month 60 necessarily
	// leaves 1,780 × scale - 1,500 in cash, rather than exhausting assets.
	const wantScale = (300 - 0.01) / 285
	const wantSurplus = 1780*wantScale - 1500
	if math.Abs(res.Scale-wantScale) > 1e-10 || !strings.Contains(res.Reason, "month 12") {
		t.Errorf("scale %.15g, reason %q, want %.15g and month 12", res.Scale, res.Reason, wantScale)
	}
	for month, cash := range res.Result.Cash {
		if cash < -0.01 {
			t.Errorf("month %d has unfunded cash %.15g", month+1, cash)
		}
	}
	if got := res.Result.Cash[59]; math.Abs(got-wantSurplus) > 1e-8 || res.Result.MarketValue[59] != 0 || res.Result.AccruedInterest[59] != 0 {
		t.Errorf("terminal cash %.15g, market %.15g and accrued %.15g, want %.15g in cash only",
			got, res.Result.MarketValue[59], res.Result.AccruedInterest[59], wantSurplus)
	}
	if _, _, _, ok := RunOffTerminal(res); ok {
		t.Error("liquidity-bound surplus was certified as terminal exhaustion")
	}
	// At scale 1.0525, month 12 instead closes at 285 × 1.0525 - 300
	// = -0.0375, which is beyond the one-cent funding allowance.
	lower, err := Project(c.Scale(1.0525), Options{
		ValuationDate: poolVal, Months: 60, LiabilityCashFlow: liab, Unscaled: true, MarketValues: true,
	})
	if err != nil || math.Abs(lower.Cash[11]-(-0.0375)) > 1e-9 {
		t.Fatalf("control at lower scale: result %v, error %v", lower, err)
	}
	one, err := Project(c, Options{ValuationDate: poolVal, Months: 60, Unscaled: true, MarketValues: true})
	if err != nil {
		t.Fatal(err)
	}
	s := res.Scale
	scaled, err := Project(c.Scale(s), Options{ValuationDate: poolVal, Months: 60, Unscaled: true, MarketValues: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range []struct {
		name     string
		got, one []float64
	}{{"principal", scaled.Principal, one.Principal}, {"coupons", scaled.Coupons, one.Coupons}, {"par", scaled.Par, one.Par},
		{"book value", scaled.BookValue, one.BookValue}, {"market value", scaled.MarketValue, one.MarketValue}} {
		for k := range x.one {
			if !near(x.got[k], s*x.one[k], 1e-12) {
				t.Fatalf("%s at month %d: %v, want %v × %v", x.name, k+1, x.got[k], s, x.one[k])
			}
		}
	}
	if scaled.Principal[11] == 0 || scaled.Principal[47] == 0 {
		t.Fatal("no sink or balloon")
	}
}
