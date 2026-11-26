package assets

import (
	"math"
	"strconv"
	"strings"
	"testing"
)

// AM1c: commercial mortgage loans, the mortgage_holdings record and shape
// level_payment.

// mortgageRow is a fixed monthly loan's row at the valuation date poolVal:
// par 1,000,000 at book and market, 6%, a 360-month amortisation,
// originated at the valuation date, maturing in 120 months; set overrides
// fields.
func mortgageRow(set map[string]string) func(string) string {
	row := map[string]string{"asset_id": "M1", "coupon_type": "fixed", "par": "1000000", "book_value": "1000000", "market_value": "1000000",
		"coupon_rate": "0.06", "payment_frequency": "12", "origination_date": poolVal.Format("2006-01-02"),
		"maturity_date": addMonths(poolVal, 120).Format("2006-01-02"), "amortization_months": "360"}
	for k, v := range set {
		row[k] = v
	}
	return func(k string) string { return row[k] }
}

// mortgage parses a row and calibrates it on cv, without defaults.
func mortgage(t *testing.T, get func(string) string, cv Curve) *Bond {
	t.Helper()
	b, err := parseMortgage(get, func(string) {})
	if err != nil {
		t.Fatal(err)
	}
	b.HasDefault = true
	if err := b.calibrate(poolVal, cv); err != nil {
		t.Fatal(err)
	}
	return &b
}

// projectOne projects b alone for n months on a zero curve, held to
// maturity, without expenses.
func projectOne(t *testing.T, b *Bond, n int) *Result {
	t.Helper()
	c := &Config{ValuationDate: poolVal, Bonds: []Bond{*b}, Scenario: 1, ScaleTo: ScaleNone}
	r, err := Project(c, Options{ValuationDate: poolVal, Months: n, Strategy: NoTrades{}, Unscaled: true})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// level is the level payment on bal over n payments at period rate i.
func level(bal, i float64, n int) float64 { return bal * i / (1 - math.Pow(1+i, -float64(n))) }

// The closed-form benchmark: a fixed 6% monthly loan, par 1,000,000, a
// 360-month amortisation, originated at the valuation date with no IO,
// maturing in 120 months, at book = par. The balance after k months is
// B(1+i)^k − P((1+i)^k − 1)/i each month, the balloon at month 120 is that
// formula at 120, the book yield is i and the book value the balance.
func TestMortgageLevelPaymentBenchmark(t *testing.T) {
	flat := flatCurve{r: 0.06, tenors: []int{12, 60, 120}}
	b := mortgage(t, mortgageRow(nil), flat)
	const par, i, n = 1e6, 0.005, 120
	pay := level(par, i, 360)
	bal := func(k int) float64 { g := math.Pow(1+i, float64(k)); return par*g - pay*(g-1)/i }
	if math.Abs(b.bookYield-i) > 1e-12 {
		t.Fatalf("book yield %v, want %v", b.bookYield, i)
	}
	if b.Kind() != KindMortgages || b.StatementSchedule != "B" || b.AssetClass != "mortgage" || b.MaturityMonth() != n {
		t.Fatalf("kind %s schedule %s class %s maturity %d", b.Kind(), b.StatementSchedule, b.AssetClass, b.MaturityMonth())
	}
	r := projectOne(t, b, n)
	const tol = 1e-8 * par
	for k := 1; k < n; k++ {
		if math.Abs(r.Par[k-1]-bal(k)) > tol || math.Abs(r.BookValue[k-1]-r.Par[k-1]) > tol ||
			math.Abs(r.Coupons[k-1]+r.Principal[k-1]-pay) > tol {
			t.Fatalf("month %d: par %v (balance %v), book %v, paid %v (want %v)", k, r.Par[k-1], bal(k), r.BookValue[k-1], r.Coupons[k-1]+r.Principal[k-1], pay)
		}
	}
	// Month 120: the level payment, and the balloon on top of it.
	if balloon := r.Coupons[n-1] + r.Principal[n-1] - pay; math.Abs(balloon-bal(n)) > tol {
		t.Fatalf("balloon %v, want %v", balloon, bal(n))
	}
	if r.Par[n-1] != 0 || r.BookValue[n-1] != 0 {
		t.Fatalf("not retired: par %v book %v", r.Par[n-1], r.BookValue[n-1])
	}
}

// Twenty-four interest-only months, then the level payment on the
// amortisation term, which runs from the end of the interest-only period
// (amortization_months: 360 payments from month 25). The spec's test line
// says 336 (360 less the 24 IO months); its field definition and N_k say
// the term starts at the end of IO, which this follows. An amortisation of
// 336 gives the 336-month payment.
func TestMortgageInterestOnly(t *testing.T) {
	flat := flatCurve{r: 0.06, tenors: []int{12, 60, 120}}
	for _, amort := range []int{360, 336} {
		b := mortgage(t, mortgageRow(map[string]string{"io_months": "24", "amortization_months": strconv.Itoa(amort)}), flat)
		interestOnly(t, b, amort)
	}
}

func interestOnly(t *testing.T, b *Bond, amort int) {
	t.Helper()
	const par, i, n = 1e6, 0.005, 120
	r := projectOne(t, b, n)
	pay := level(par, i, amort)
	for k := 1; k < n; k++ {
		want, wantPrin := pay, true
		if k <= 24 {
			want, wantPrin = par*i, false
		}
		if math.Abs(r.Coupons[k-1]+r.Principal[k-1]-want) > 1e-8*par || (r.Principal[k-1] > 0) != wantPrin {
			t.Fatalf("month %d: paid %v principal %v, want %v", k, r.Coupons[k-1]+r.Principal[k-1], r.Principal[k-1], want)
		}
	}
}

// An amortisation as long as the loan: the balance is 0 at month 120, the
// last share 1, every payment level.
func TestMortgageFullyAmortising(t *testing.T) {
	flat := flatCurve{r: 0.06, tenors: []int{12, 60, 120}}
	b := mortgage(t, mortgageRow(map[string]string{"amortization_months": "120"}), flat)
	const par, i, n = 1e6, 0.005, 120
	if s := b.sch.sched; s[n-1] != 1 || s[n-2] >= 1 {
		t.Fatalf("last shares %v %v", s[n-2], s[n-1])
	}
	r := projectOne(t, b, n)
	pay := level(par, i, n)
	for k := range n {
		if math.Abs(r.Coupons[k]+r.Principal[k]-pay) > 1e-8*par {
			t.Fatalf("month %d: paid %v, want %v", k+1, r.Coupons[k]+r.Principal[k], pay)
		}
	}
	if r.Par[n-1] != 0 || math.Abs(r.Par[n-2]-pay/(1+i)) > 1e-8*par {
		t.Fatalf("par at 119 %v (want %v), at 120 %v", r.Par[n-2], pay/(1+i), r.Par[n-1])
	}

	// A shorter amortisation pays the loan off early: its last payment is
	// the step's final principal month.
	b = mortgage(t, mortgageRow(map[string]string{"amortization_months": "60"}), flat)
	if e := newEvents(b); e.final != 60 {
		t.Fatalf("final %d, want 60", e.final)
	}
	r = projectOne(t, b, n)
	if r.Par[59] != 0 || r.BookValue[59] != 0 || math.Abs(r.Par[58]-level(par, i, 60)/(1+i)) > 1e-8*par {
		t.Fatalf("paid off at 60: par %v, %v", r.Par[58], r.Par[59])
	}
}

// Seasoned: originated 36 months before the valuation date, its current
// par below the original schedule's: the payment is level on the 324
// amortising months left, from the current par.
func TestMortgageSeasoned(t *testing.T) {
	flat := flatCurve{r: 0.06, tenors: []int{12, 60, 120}}
	orig := addMonths(poolVal, -36)
	b := mortgage(t, mortgageRow(map[string]string{"par": "900000", "book_value": "900000", "market_value": "900000",
		"origination_date": orig.Format("2006-01-02"), "maturity_date": addMonths(orig, 120).Format("2006-01-02")}), flat)
	if b.levelN[0] != 324 || b.MaturityMonth() != 84 {
		t.Fatalf("payments left %d, maturity %d", b.levelN[0], b.MaturityMonth())
	}
	const i = 0.005
	r := projectOne(t, b, 83)
	pay := level(9e5, i, 324)
	for k := range 83 {
		if math.Abs(r.Coupons[k]+r.Principal[k]-pay) > 1e-8*9e5 {
			t.Fatalf("month %d: paid %v, want %v", k+1, r.Coupons[k]+r.Principal[k], pay)
		}
	}
}

// stepCurve is a flat curve at lo until month 12 and hi from it.
type stepCurve struct{ lo, hi float64 }

func (c stepCurve) Rate(t, _ int) float64 {
	if t < 12 {
		return c.lo
	}
	return c.hi
}
func (stepCurve) Tenors() []int { return []int{12, 60, 120} }

// Floating: on a flat scenario equal to the note rate, the loan projects as
// the fixed one; on a scenario that steps up, the payment re-solves at the
// reset on the remaining term, and the schedule the holding is valued on is
// rebuilt at it.
func TestMortgageFloating(t *testing.T) {
	flat := flatCurve{r: 0.06, tenors: []int{12, 60, 120}}
	float := map[string]string{"coupon_type": "float", "index": "1m", "spread": "0"}
	fix := mortgage(t, mortgageRow(nil), flat)
	fl := mortgage(t, mortgageRow(float), flat)
	const par, n = 1e6, 120
	for k := range n {
		if math.Abs(fl.sch.run[k]-fix.sch.sched[k]) > 1e-10 || math.Abs(fl.sch.sched[k]-fix.sch.sched[k]) > 1e-10 {
			t.Fatalf("month %d: shares %v %v, fixed %v", k+1, fl.sch.run[k], fl.sch.sched[k], fix.sch.sched[k])
		}
	}
	rf, rl := projectOne(t, fix, n), projectOne(t, fl, n)
	for k := range n {
		if math.Abs(rf.Par[k]-rl.Par[k]) > 1e-10*par || math.Abs(rf.Coupons[k]-rl.Coupons[k]) > 1e-10*par ||
			math.Abs(rf.Principal[k]-rl.Principal[k]) > 1e-10*par || math.Abs(rf.BookValue[k]-rl.BookValue[k]) > 1e-10*par {
			t.Fatalf("month %d: par %v / %v, coupon %v / %v", k+1, rf.Par[k], rl.Par[k], rf.Coupons[k], rl.Coupons[k])
		}
	}

	// A step up from 5% to 7% at month 12: the rate of the period paid at
	// month 13 resets to 7%, and its payment re-solves on 348 months.
	step := stepCurve{lo: 0.05, hi: 0.07}
	fl = mortgage(t, mortgageRow(map[string]string{"coupon_type": "float", "index": "1m", "spread": "0", "coupon_rate": "0.05"}), step)
	r := projectOne(t, fl, n)
	i0, i1 := 0.05/12, 0.07/12
	if p := r.Coupons[0] + r.Principal[0]; math.Abs(p-level(par, i0, 360)) > 1e-8*par {
		t.Fatalf("month 1 paid %v, want %v", p, level(par, i0, 360))
	}
	if p, want := r.Coupons[12]+r.Principal[12], level(r.Par[11], i1, 348); math.Abs(p-want) > 1e-8*par {
		t.Fatalf("month 13 paid %v, want %v", p, want)
	}
	// Valued at calibration on the payment at 5% held to maturity; the
	// step's copy re-solved at the reset of month 12 at 7%.
	e := newEvents(fl)
	if e.val == nil || &e.val.sched[0] == &fl.sch.sched[0] {
		t.Fatal("the floating loan's step keeps no schedule of its own")
	}
	if want := fl.levelShare(12, 0.05); fl.sch.sched[12] != want || e.val.sched[12] != want {
		t.Fatalf("valued share at 13 %v / %v, want %v", fl.sch.sched[12], e.val.sched[12], want)
	}
	h := &Holding{Bond: fl, Par: par, ev: e, next: 12}
	e.resolve(h, 12)
	for k := 12; k < n; k++ {
		if want := fl.levelShare(k, 0.07); e.val.sched[k] != want {
			t.Fatalf("re-solved share at %d %v, want %v", k+1, e.val.sched[k], want)
		}
	}
	if e.val.balSum[n-1] != 1 || !(e.val.balSum[12] > 1) || fl.sch.sched[12] == e.val.sched[12] {
		t.Fatalf("balSum %v %v, bond's schedule changed %v", e.val.balSum[12], e.val.balSum[n-1], fl.sch.sched[12] == e.val.sched[12])
	}
}

// Row and load errors: the amortisation not a multiple of the payment
// period, IO past maturity, origination after the valuation date, a value
// in a prepayment field that is not one, a bad label.
func TestMortgageRowErrors(t *testing.T) {
	for _, c := range []struct {
		set  map[string]string
		want string
	}{
		{map[string]string{"payment_frequency": "4", "amortization_months": "301"}, "amortization_months 301 is not a multiple of the 3 months between payments"},
		{map[string]string{"io_months": "121"}, "io_months 121 runs past maturity_date"},
		{map[string]string{"lockout_end_date": "2030-31-01"}, `lockout_end_date "2030-31-01" must be YYYY-MM-DD`},
		{map[string]string{"penalty_type": "make_whole"}, "penalty_type"},
		{map[string]string{"penalty_type": "yield_maintenance", "coupon_type": "float", "index": "1m", "spread": "0.02"}, "yield maintenance on a floating loan is not modelled; give step_down or none"},
		{map[string]string{"payment_frequency": "6"}, `payment_frequency "6" must be 1, 2, 4 or 12`},
		{map[string]string{"amortization_months": ""}, "amortization_months is blank"},
		{map[string]string{"property_type": "farm"}, "property_type"},
		{map[string]string{"ltv": "0"}, "ltv = 0 must be above 0"},
		{map[string]string{"origination_date": addMonths(poolVal, 121).Format("2006-01-02")}, "origination_date"},
	} {
		if _, err := parseMortgage(mortgageRow(c.set), func(string) {}); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v: %v, want %q", c.set, err, c.want)
		}
	}
	b, err := parseMortgage(mortgageRow(map[string]string{"origination_date": poolVal.AddDate(0, 0, 1).Format("2006-01-02")}), func(string) {})
	if err != nil {
		t.Fatal(err)
	}
	if err := b.calibrate(poolVal, flatCurve{r: 0.06}); err == nil || !strings.Contains(err.Error(), "is after the valuation date") {
		t.Fatalf("origination after the valuation date: %v", err)
	}
	// Labels reach the bond; a blank asset_class and statement_schedule
	// are mortgage and B; given ones are kept.
	b, err = parseMortgage(mortgageRow(map[string]string{"property_type": "Office", "ltv": "0.65", "dscr": "1.4", "asset_class": "private", "statement_schedule": "ba"}), func(string) {})
	if err != nil {
		t.Fatal(err)
	}
	if m := b.Mortgage; m.PropertyType != "office" || m.LTV != 0.65 || m.DSCR != 1.4 || b.AssetClass != "private" || b.StatementSchedule != "BA" {
		t.Fatalf("labels %+v class %s schedule %s", *m, b.AssetClass, b.StatementSchedule)
	}
}

const mortgageHead = "asset_id,coupon_type,par,book_value,market_value,coupon_rate,payment_frequency,origination_date,maturity_date,amortization_months,io_months,rating,property_type,ltv\n"

// A portfolio reads a mortgage holdings file: the loans are kind mortgages
// (rules on kind and on a CM rating reach them), counted apart; a letters
// rating on a mortgage row is an error naming the cm scale; the rolled
// snapshot refuses a mortgage until AM4a.
func TestMortgagePool(t *testing.T) {
	d := newPoolDir(t)
	assume := d.write("a.yaml", "ratings: {scheme: letters}\ninvestment_expense: [{kind: mortgages, value: 0.003}, {value: 0.001}]\n"+
		"defaults: {method: haircut, rate: [{rating: CM2, value: 0.004}, {value: 0.002}]}\n")
	load := func(rows string) (*Config, error) {
		p := oldSpec(oldPortfolio{Name: "a", Assumptions: assume, Holdings: []FileRef{d.holdings("bonds", RecordBondHoldings, bondHead+bondA),
			d.holdings("loans", RecordMortgageHoldings, mortgageHead+rows)}})
		return LoadPool(d.spec(p), LoadOptions{InterestRates: tradingRates(t)})
	}
	c, err := load("M1,fixed,1000000,990000,980000,0.055,12,2024-06-30,2034-06-30,360,24,cm2,office,0.6\n" +
		"M2,fixed,500000,500000,500000,0.07,4,2025-12-31,2031-12-31,0,,,,\n")
	if err != nil {
		t.Fatal(err)
	}
	if p := c.Pool.Portfolios[0]; p.Bonds != 1 || p.Mortgages != 2 || p.External != 0 {
		t.Fatalf("counts bonds %d mortgages %d external %d", p.Bonds, p.Mortgages, p.External)
	}
	got := map[string]*Bond{}
	for i := range c.Bonds {
		got[c.Bonds[i].ID] = &c.Bonds[i]
	}
	m1, m2 := got["M1"], got["M2"]
	if m1.Rating != "CM2" || c.expenseRate(m1) != 0.003 || c.expenseRate(got["A1"]) != 0.001 || m1.assumed.defaultRate != 0.004 || m2.assumed.defaultRate != 0.002 {
		t.Fatalf("M1 rating %s expense %v default %v; M2 default %v", m1.Rating, c.expenseRate(m1), m1.assumed.defaultRate, m2.assumed.defaultRate)
	}
	// M2 is interest only (amortisation 0) to its balloon.
	for k, s := range m2.sch.sched[:len(m2.sch.sched)-1] {
		if s != 0 {
			t.Fatalf("interest-only loan repays %v at month %d", s, k+1)
		}
	}
	if _, err := load("M1,fixed,1000000,990000,980000,0.055,12,2024-06-30,2034-06-30,360,24,BBB,office,0.6\n"); err == nil ||
		!strings.Contains(err.Error(), `rating "BBB" is not in the commercial mortgage scale (CM1 … CM5)`) {
		t.Fatalf("letters rating on a mortgage: %v", err)
	}
	if _, err := load("M1,fixed,1000000,990000,980000,0.055,12,2026-06-30,2034-06-30,360,24,CM2,office,0.6\n"); err == nil ||
		!strings.Contains(err.Error(), "asset M1: origination_date 2026-06-30 is after the valuation date 2026-01-31") {
		t.Fatalf("origination after valuation: %v", err)
	}

	// A principal schedule or a call schedule naming a loan is an error:
	// its principal is its level-payment schedule.
	row := "M1,fixed,1000000,990000,980000,0.055,12,2024-06-30,2034-06-30,360,24,CM2,office,0.6\n"
	for _, x := range []struct{ record, body, want string }{
		{RecordPrincipalSchedule, schedHead + "M1,2030-06-30,100000\n", "asset M1: it is a mortgage loan, whose principal is its level-payment schedule"},
		{RecordBondCallSchedule, "asset_id,call_date,call_price\nM1,2030-06-30,1.00\n", "asset M1: is a mortgage loan, and the call schedule gives it rows"},
	} {
		// A mortgage class takes neither (AC1): the bond class's
		// companion names the loan.
		p := oldSpec(oldPortfolio{Name: "a", Assumptions: assume, Holdings: []FileRef{d.holdings("loans", RecordMortgageHoldings, mortgageHead+row)}})
		p.Classes = append(p.Classes, ClassSpec{Holdings: d.holdings("bonds", RecordBondHoldings, bondHead+bondA), Assumptions: p.Classes[0].Assumptions,
			Companions: []FileRef{d.holdings("extra", x.record, x.body)}})
		if _, err := LoadPool(d.spec(p), LoadOptions{InterestRates: tradingRates(t)}); err == nil || !strings.Contains(err.Error(), x.want) {
			t.Errorf("%s naming a mortgage: %v", x.record, err)
		}
	}

	// A projection with a snapshot: the market values move along the
	// schedule, and the rolled snapshot writes the loans back (AM4a).
	const m = 12
	opts := Options{ValuationDate: poolVal, Months: 96, Strategy: NoTrades{}, SnapshotMonths: []int{m}, MarketValues: true, Unscaled: true}
	r, err := Project(c, opts)
	if err != nil {
		t.Fatal(err)
	}
	var snap *HoldingRow
	for i := range r.Snapshots[0].Holdings {
		if r.Snapshots[0].Holdings[i].ID == "M1" {
			snap = &r.Snapshots[0].Holdings[i]
		}
	}
	if snap == nil || !snap.Mortgage || snap.PropertyType != "office" || snap.LTV != 0.6 || !(snap.MarketValue > 0) || !(snap.Par < 1e6) {
		t.Fatalf("snapshot row %+v", snap)
	}
	rollTrip(t, r, opts, m, "a", assume, tradingRates(t), 1, 1e-10)
}

// The book yield, market spread and first month of a loan load from the
// valuation date: a discount amortises to the balance on the effective
// yield, and its market value reproduces at calibration.
func TestMortgageCalibration(t *testing.T) {
	flat := flatCurve{r: 0.05, tenors: []int{12, 60, 120}}
	b := mortgage(t, mortgageRow(map[string]string{"book_value": "980000", "market_value": "1010000"}), flat)
	if !(b.bookYield > 0.005) {
		t.Fatalf("a discount's book yield %v is not above the note rate", b.bookYield)
	}
	h := Holding{Bond: b, Par: b.Par, ev: newEvents(b)}
	if v := h.value(0, b.mvSpread, flat); math.Abs(v-1010000-b.accrued) > 1e-6 {
		t.Fatalf("market value %v, want %v", v, 1010000+b.accrued)
	}
	r := projectOne(t, b, 120)
	if r.BookValue[119] != 0 || math.Abs(r.BookValue[118]-r.Par[118]) > 1e-3*b.Par || r.BookValue[0] >= r.Par[0] {
		t.Fatalf("book %v %v par %v", r.BookValue[0], r.BookValue[118], r.Par[118])
	}
}
