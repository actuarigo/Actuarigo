package assets

import (
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// AM2a: mortgage prepayment (CPR by loan year, lockout, penalties).

// ioRow is the spec's benchmark loan: interest only, fixed 6% monthly, par
// 1,000,000 at book and market, originated at the valuation date,
// maturing in 60 months; set overrides fields.
func ioRow(set map[string]string) func(string) string {
	row := map[string]string{"amortization_months": "0", "maturity_date": addMonths(poolVal, 60).Format("2006-01-02")}
	for k, v := range set {
		row[k] = v
	}
	return mortgageRow(row)
}

// prepaying parses a row, gives it the CPR (as the pool resolves
// prepayment.cpr) and calibrates it on cv, without defaults.
func prepaying(t *testing.T, get func(string) string, cpr assumptions.YearList, cv Curve) *Bond {
	t.Helper()
	b, err := parseMortgage(get, func(string) {})
	if err != nil {
		t.Fatal(err)
	}
	b.HasDefault = true
	b.Mortgage.CPR = cpr
	if err := b.calibrate(poolVal, cv); err != nil {
		t.Fatal(err)
	}
	return &b
}

// projectOn projects b alone for 60 months on the scenario flat at rate,
// held to maturity, without expenses.
func projectOn(t *testing.T, b *Bond, rate float64) *Result {
	t.Helper()
	c := &Config{ValuationDate: poolVal, Bonds: []Bond{*b}, Scenario: 1, ScaleTo: ScaleNone, InterestRates: flatRates(rate)}
	r, err := Project(c, Options{ValuationDate: poolVal, Months: 60, Strategy: NoTrades{}, Unscaled: true})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// smm is the monthly prepaid share at annual CPR c.
func smm(c float64) float64 { return 1 - math.Pow(1-c, 1.0/12) }

// The closed-form benchmark: an interest-only fixed 6% monthly loan, par
// 1,000,000, 60 months, no lockout, penalty none, CPR 10%: the balance
// after k months is B(1 − p)^k with p = 1 − 0.9^(1/12), each month prepays
// p × the balance, the book yield at book = par is 0.005, and at a flat 6%
// curve, with the market value the PV of the expected flows, the market
// spread is 0.
func TestMortgagePrepaymentBenchmark(t *testing.T) {
	flat := flatCurve{r: 0.06, tenors: []int{12, 60}}
	b := prepaying(t, ioRow(nil), assumptions.YearList{0.1}, flat)
	const par, n = 1e6, 60
	p := smm(0.1)
	bal := func(k int) float64 { return par * math.Pow(1-p, float64(k)) }
	if math.Abs(b.bookYield-0.005) > 1e-12 {
		t.Fatalf("book yield %v, want 0.005", b.bookYield)
	}
	// The PV of the expected flows at the curve, in closed form.
	pv := 0.0
	for k := 1; k <= n; k++ {
		cf := bal(k-1) * (0.005 + p)
		if k == n {
			cf = bal(k-1) * 1.005
		}
		pv += cf * math.Pow(1.06, -float64(k)/12)
	}
	if v := b.dirtyValueSched(b.sch, 0, 0, par, b.accrued, flat); math.Abs(v-pv) > 1e-6 {
		t.Fatalf("PV of the expected flows %v, want %v", v, pv)
	}
	b2 := prepaying(t, ioRow(map[string]string{"market_value": strconv.FormatFloat(pv, 'f', -1, 64)}), assumptions.YearList{0.1}, flat)
	if math.Abs(b2.mvSpread) > 1e-9 {
		t.Fatalf("market spread %v, want 0", b2.mvSpread)
	}

	r := projectOne(t, b, n)
	if r.Prepayment == nil || r.PrepaymentPenalties != nil {
		t.Fatalf("series: prepayment allocated %v, penalties allocated %v", r.Prepayment != nil, r.PrepaymentPenalties != nil)
	}
	const tol = 1e-6
	for k := 1; k < n; k++ {
		if math.Abs(r.Par[k-1]-bal(k)) > tol || math.Abs(r.BookValue[k-1]-bal(k)) > tol ||
			math.Abs(r.Prepayment[k-1]-p*bal(k-1)) > tol || math.Abs(r.Principal[k-1]-p*bal(k-1)) > tol ||
			math.Abs(r.Coupons[k-1]-0.005*bal(k-1)) > tol {
			t.Fatalf("month %d: par %v (want %v), prepaid %v principal %v (want %v), coupon %v", k, r.Par[k-1], bal(k), r.Prepayment[k-1], r.Principal[k-1], p*bal(k-1), r.Coupons[k-1])
		}
		if r.NetInvestmentIncome[k-1] != r.InterestIncome[k-1]+r.Amortization[k-1] {
			t.Fatalf("month %d: NII %v moved without a penalty", k, r.NetInvestmentIncome[k-1])
		}
	}
	if r.Prepayment[n-1] != 0 || math.Abs(r.Principal[n-1]-bal(n-1)) > tol || r.Par[n-1] != 0 {
		t.Fatalf("maturity: prepaid %v, principal %v (want %v), par %v", r.Prepayment[n-1], r.Principal[n-1], bal(n-1), r.Par[n-1])
	}
}

// Yield maintenance in closed form: the IO loan with CPR [0, 0.5] (prepays
// from loan year 2), the curve flat at 4%: at month 13 the prepaid par Q
// pays Q · Σ_{u=1..47} (0.06 − 0.04)/12 · 1.04^(−u/12), as income and cash;
// with the curve at 7%, 0 (the floor).
func TestMortgageYieldMaintenance(t *testing.T) {
	const par = 1e6
	q := par * smm(0.5)
	want := 0.0
	for u := 1; u <= 47; u++ {
		want += q * 0.02 / 12 * math.Pow(1.04, -float64(u)/12)
	}
	for _, c := range []struct {
		rate, want float64
	}{{0.04, want}, {0.07, 0}} {
		flat := flatCurve{r: c.rate, tenors: []int{12, 60}}
		ym := projectOn(t, prepaying(t, ioRow(map[string]string{"penalty_type": "yield_maintenance"}), assumptions.YearList{0, 0.5}, flat), c.rate)
		open := projectOn(t, prepaying(t, ioRow(nil), assumptions.YearList{0, 0.5}, flat), c.rate)
		for k := range 12 {
			if ym.Prepayment[k] != 0 || ym.PrepaymentPenalties[k] != 0 {
				t.Fatalf("rate %v month %d: prepaid %v in loan year 1", c.rate, k+1, ym.Prepayment[k])
			}
		}
		if math.Abs(ym.Prepayment[12]-q) > 1e-6 || math.Abs(ym.PrepaymentPenalties[12]-c.want) > 1e-6 {
			t.Fatalf("rate %v month 13: prepaid %v (want %v), penalty %v (want %v)", c.rate, ym.Prepayment[12], q, ym.PrepaymentPenalties[12], c.want)
		}
		// The penalty is income and cash; nothing else moves.
		if d := ym.NetInvestmentIncome[12] - open.NetInvestmentIncome[12]; math.Abs(d-c.want) > 1e-6 {
			t.Fatalf("rate %v: NII moved %v, want %v", c.rate, d, c.want)
		}
		if d := ym.Cash[12] - open.Cash[12]; math.Abs(d-c.want) > 1e-6 || ym.Principal[12] != open.Principal[12] || ym.BookValue[12] != open.BookValue[12] {
			t.Fatalf("rate %v: cash moved %v, want %v", c.rate, d, c.want)
		}
		if c.want > 0 && !(ym.PrepaymentPenalties[24] > 0 && ym.PrepaymentPenalties[24] < ym.PrepaymentPenalties[12]) {
			t.Fatalf("month 25 penalty %v, month 13 %v", ym.PrepaymentPenalties[24], ym.PrepaymentPenalties[12])
		}
	}
	// Under the haircut, the penalty received is cut with the payments.
	flat := flatCurve{r: 0.04, tenors: []int{12, 60}}
	b := prepaying(t, ioRow(map[string]string{"penalty_type": "yield_maintenance"}), assumptions.YearList{0, 0.5}, flat)
	b.DefaultRate = 0.01
	c := &Config{ValuationDate: poolVal, Bonds: []Bond{*b}, Scenario: 1, ScaleTo: ScaleNone, DefaultMethod: DefaultHaircut, InterestRates: flatRates(0.04)}
	r, err := Project(c, Options{ValuationDate: poolVal, Months: 60, Strategy: NoTrades{}, Unscaled: true})
	if err != nil {
		t.Fatal(err)
	}
	surv := math.Pow(1-c.monthlyDefault(b), 13)
	if math.Abs(r.PrepaymentPenalties[12]-want*surv) > 1e-6 || math.Abs(r.Prepayment[12]-q*surv) > 1e-6 {
		t.Fatalf("haircut: penalty %v (want %v), prepaid %v", r.PrepaymentPenalties[12], want*surv, r.Prepayment[12])
	}
}

// CPR by loan year: the list's values in years 1–4, the last carrying
// forward; a lockout: none on or before lockout_end_date, the CPR after;
// defeasance: none ever.
func TestMortgageCPRByLoanYear(t *testing.T) {
	flat := flatCurve{r: 0.05, tenors: []int{12, 60}}
	cpr := assumptions.YearList{0.01, 0.02, 0.03, 0.04}
	b := prepaying(t, ioRow(nil), cpr, flat)
	for k, p := range b.sch.prepay {
		want := smm(cpr.At(k/12 + 1))
		if k == 59 {
			want = 0 // maturity: nothing left to prepay
		}
		if math.Abs(p-want) > 1e-15 {
			t.Fatalf("month %d: share %v, want %v", k+1, p, want)
		}
	}
	lock := addMonths(poolVal, 24).Format("2006-01-02")
	b = prepaying(t, ioRow(map[string]string{"lockout_end_date": lock}), assumptions.YearList{0.06}, flat)
	for k, p := range b.sch.prepay {
		if (p > 0) != (k >= 24 && k < 59) {
			t.Fatalf("lockout to month 24: month %d share %v", k+1, p)
		}
	}
	b = prepaying(t, ioRow(map[string]string{"penalty_type": "defeasance"}), assumptions.YearList{0.06}, flat)
	if b.sch.prepay != nil || newEvents(b).penalty != nil {
		t.Fatal("a defeased loan prepays")
	}
	// A loan that never prepays (CPR 0, or locked out to maturity) has no
	// prepayment vector: it projects as before, with no series allocated.
	b = prepaying(t, ioRow(map[string]string{"lockout_end_date": addMonths(poolVal, 60).Format("2006-01-02")}), assumptions.YearList{0.06}, flat)
	if b.sch.prepay != nil || projectOne(t, b, 60).Prepayment != nil {
		t.Fatal("a loan locked out to maturity has a prepayment vector")
	}

	// Quarterly payments: the period share 1 − (1 − CPR)^(3/12), on payment
	// months only.
	b = prepaying(t, ioRow(map[string]string{"payment_frequency": "4"}), assumptions.YearList{0.1}, flat)
	for k, p := range b.sch.prepay {
		want := 0.0
		if (k+1)%3 == 0 && k < 59 {
			want = 1 - math.Pow(0.9, 0.25)
		}
		if math.Abs(p-want) > 1e-15 {
			t.Fatalf("quarterly month %d: share %v, want %v", k+1, p, want)
		}
	}
	// An amortizing loan: the scheduled share first, the prepaid share of
	// what is left; the level payment's shares carry (D4).
	b = prepaying(t, mortgageRow(nil), assumptions.YearList{0.1}, flat)
	r := projectOne(t, b, 120)
	par := 1e6
	for k := range 119 {
		sched := b.sch.sched[k] * par
		if math.Abs(r.Prepayment[k]-smm(0.1)*(par-sched)) > 1e-6 || math.Abs(r.Principal[k]-sched-r.Prepayment[k]) > 1e-6 {
			t.Fatalf("month %d: prepaid %v, want %v", k+1, r.Prepayment[k], smm(0.1)*(par-sched))
		}
		par = r.Par[k]
	}
}

const penaltyHead = "asset_id,start_date,penalty\n"

// The pool: prepayment.cpr rules reach the loans by rule; a step-down
// 5-4-3-2-1 penalty file gives the rate by date (a 0 row opens the loan);
// defeasance gets a load-report line; the errors.
func TestMortgagePrepaymentPool(t *testing.T) {
	d := newPoolDir(t)
	head := strings.TrimSuffix(mortgageHead, "\n") + ",penalty_type,lockout_end_date\n"
	orig, mat := poolVal.Format("2006-01-02"), addMonths(poolVal, 72).Format("2006-01-02")
	row := func(id, penalty string) string {
		return id + ",fixed,1000000,1000000,1000000,0.06,12," + orig + "," + mat + ",0,,CM2,office,0.6," + penalty + ",\n"
	}
	var steps strings.Builder
	steps.WriteString(penaltyHead)
	for y, rate := range []string{"0.05", "0.04", "0.03", "0.02", "0.01", "0"} {
		steps.WriteString("S1," + addMonths(poolVal, 12*y).Format("2006-01-02") + "," + rate + "\n")
	}
	base := "investment_expense: 0\ndefaults: {method: haircut, rate: 0}\n"
	load := func(assume, loans, penalties string) (*Config, error) {
		hold := []FileRef{d.holdings("bonds", RecordBondHoldings, bondHead+bondA), d.holdings("loans", RecordMortgageHoldings, head+loans)}
		if penalties != "" {
			hold = append(hold, d.holdings("penalties", RecordMortgagePenalties, penalties))
		}
		p := oldSpec(oldPortfolio{Name: "a", Assumptions: d.write("a.yaml", "ratings: {scheme: letters}\n"+base+assume), Holdings: hold})
		return LoadPool(d.spec(p), LoadOptions{InterestRates: tradingRates(t)})
	}
	cpr := "prepayment:\n  cpr:\n    - {kind: mortgages, rating: CM2, value: 0.1}\n"
	c, err := load(cpr, row("S1", "step_down")+row("N1", "")+row("D1", "defeasance"), steps.String())
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]*Bond{}
	for i := range c.Bonds {
		got[c.Bonds[i].ID] = &c.Bonds[i]
	}
	if got["A1"].sch != nil || got["N1"].sch.prepay == nil || got["D1"].sch.prepay != nil {
		t.Fatal("the CPR reached the wrong holdings")
	}
	note := "portfolio a: 1 mortgage loan gives penalty_type defeasance; defeasance is treated as no prepayment (locked out to maturity)"
	if !strings.Contains(strings.Join(c.Warnings, "\n"), note) {
		t.Fatalf("warnings %q", c.Warnings)
	}
	s1 := got["S1"]
	rates := []float64{0.05, 0.04, 0.03, 0.02, 0.01, 0}
	for k := range 71 {
		// The row dated month m's anniversary applies from that payment.
		if want := rates[min((k+1)/12, 5)]; s1.sch.penalty[k] != want {
			t.Fatalf("month %d: penalty rate %v, want %v", k+1, s1.sch.penalty[k], want)
		}
	}
	solo := &Config{ValuationDate: poolVal, Bonds: []Bond{*s1}, Scenario: 1, ScaleTo: ScaleNone, InterestRates: c.InterestRates}
	r, err := Project(solo, Options{ValuationDate: poolVal, Months: 72, Strategy: NoTrades{}, Unscaled: true})
	if err != nil {
		t.Fatal(err)
	}
	for k := range 71 {
		if want := r.Prepayment[k] * s1.sch.penalty[k]; math.Abs(r.PrepaymentPenalties[k]-want) > 1e-9 || !(r.Prepayment[k] > 0) {
			t.Fatalf("month %d: penalty %v, want %v (prepaid %v)", k+1, r.PrepaymentPenalties[k], want, r.Prepayment[k])
		}
	}
	if r.PrepaymentPenalties[65] != 0 || !(r.Prepayment[65] > 0) {
		t.Fatal("the 0 row does not open the loan")
	}

	for _, x := range []struct{ assume, loans, penalties, want string }{
		{cpr, row("S1", "step_down"), "", "asset S1: has penalty_type step_down and no rows in a mortgage penalties file"},
		{cpr, row("N1", "none"), penaltyHead + "N1," + orig + ",0.02\n", "asset N1: has penalty_type none, and the mortgage penalties file gives it rows"},
		{cpr, row("N1", ""), penaltyHead + "Z9," + orig + ",0.02\n", "mortgage penalty rows of Z9 are for no holding of the portfolio"},
		{cpr, row("S1", "step_down"), penaltyHead + "S1," + orig + ",1\n", "penalty = 1 must be at least 0 and below 1"},
		{"prepayment:\n  cpr: 0.05\n", row("N1", ""), "", "prepayment.cpr applies to mortgage holdings: a rule gives A1 (kind bonds) a CPR of [0.05]"},
		{"prepayment:\n  cpr: [{kind: mortgages, value: 1}]\n", row("N1", ""), "", "prepayment.cpr = 1 looks wrong"},
		{"prepayment:\n  cpr: [{value: [0, 0.02, 1.5]}]\n", row("N1", ""), "", "prepayment.cpr = 1.5 in loan year 3 looks wrong"},
	} {
		if _, err := load(x.assume, x.loans, x.penalties); err == nil || !strings.Contains(err.Error(), x.want) {
			t.Errorf("%q: %v, want %q", x.want, err, x.want)
		}
	}
	// A blank rate is held to maturity, as with no prepayment block.
	for _, blank := range []string{"prepayment: {}\n", "prepayment: {cpr: ~}\n", ""} {
		c, err := load(blank, row("N1", ""), "")
		if err != nil {
			t.Fatalf("%q: %v", blank, err)
		}
		for i := range c.Bonds {
			if b := &c.Bonds[i]; b.sch != nil && b.sch.prepay != nil {
				t.Errorf("%q: %s prepays", blank, b.ID)
			}
		}
	}
	// A rule giving a bond 0 is fine; a loan no rule names holds to maturity.
	c, err = load("prepayment:\n  cpr: [{kind: bonds, value: 0}, {rating: CM1, value: 0.2}]\n", row("N1", ""), "")
	if err != nil {
		t.Fatal(err)
	}
	for i := range c.Bonds {
		if b := &c.Bonds[i]; b.sch != nil && b.sch.prepay != nil {
			t.Fatalf("%s prepays", b.ID)
		}
	}
}

// A prepaying loan whose balloon extends (AM2b) goes on prepaying over the
// extended months at its CPR: the benchmark loan of TestBalloonExtensionBenchmark
// at CPR 10%. Its balance after 59 months is B(1 − p)^59; at month 60 half
// of it extends (none of it prepays: it is the balloon month); months 61
// to 83 each prepay p of the extended balance; month 84 pays the rest.
func TestMortgagePrepaymentOverExtension(t *testing.T) {
	// The row's market value is the PV without prepayment, so its
	// calibrated spread is a little below 0: a trigger of 0.009 is met.
	ext := strings.Replace(benchExtension, "trigger: 0.01", "trigger: 0.009", 1)
	c, err := loadExt(t, extAssumptions+ext+"prepayment: {cpr: 0.1}\n", dropRates(1, 0.06), ioLoan("M1"), "")
	if err != nil {
		t.Fatal(err)
	}
	if s := c.Bonds[0].mvSpread; !(s < 0 && s > -0.001) {
		t.Fatalf("calibrated spread %v", s)
	}
	r := projectExt(t, c, 96, nil)
	p := smm(0.1)
	bal := 1e6 * math.Pow(1-p, 59)
	if !near(r.Par[58], bal, 1e-12) || r.Prepayment[59] != 0 || !near(r.ExtendedPrincipal[59], bal/2, 1e-12) || !near(r.Par[59], bal/2, 1e-12) {
		t.Fatalf("month 60: par %v (want %v), prepaid %v, extended %v", r.Par[59], bal/2, r.Prepayment[59], r.ExtendedPrincipal[59])
	}
	for k := 60; k < 83; k++ {
		if want := p * r.Par[k-1]; !near(r.Prepayment[k], want, 1e-12) || !near(r.Par[k], r.Par[k-1]-want, 1e-12) {
			t.Fatalf("month %d: prepaid %v, want %v", k+1, r.Prepayment[k], want)
		}
	}
	if r.Prepayment[83] != 0 || !near(r.Principal[83], r.Par[82], 1e-12) || r.Par[83] != 0 {
		t.Fatalf("month 84: prepaid %v, principal %v (want %v), par %v", r.Prepayment[83], r.Principal[83], r.Par[82], r.Par[83])
	}
}

// A loan that may prepay only once its balloon extends (the asset review's
// finding H1): TestMortgagePrepaymentOverExtension's loan locked out to its
// maturity, so no payment before the balloon prepays, at CPR 10% with a
// step-down penalty of 3% throughout. Months 1 to 60 as without
// prepayment (its market value is that PV: spread 0, so the 0.01 trigger
// is met at 6%); half of the balloon extends at month 60; months 61 to 83
// each prepay p of the extended balance, out of the lockout, and pay 3% of
// it as a penalty; month 84 pays the rest. At 5.5% it does not extend: no
// prepayment, the series there all the same.
func TestMortgagePrepaymentOnlyInExtension(t *testing.T) {
	mat := addMonths(poolVal, 60).Format("2006-01-02")
	head := strings.TrimSuffix(mortgageHead, "\n") + ",penalty_type,lockout_end_date\n"
	row := strings.TrimSuffix(ioLoan("M1"), "\n") + ",step_down," + mat + "\n"
	steps := penaltyHead + "M1," + poolVal.Format("2006-01-02") + ",0.03\n"
	load := func(rate float64) *Result {
		d := newPoolDir(t)
		p := oldSpec(oldPortfolio{Name: "a", Assumptions: d.write("a.yaml", extAssumptions+benchExtension+"prepayment: {cpr: 0.1}\n"),
			Holdings: []FileRef{d.holdings("loans", RecordMortgageHoldings, head+row), d.holdings("penalties", RecordMortgagePenalties, steps)}})
		c, err := LoadPool(d.spec(p), LoadOptions{InterestRates: dropRates(1, rate)})
		if err != nil {
			t.Fatal(err)
		}
		if b := &c.Bonds[0]; b.sch.prepay != nil || math.Abs(b.mvSpread) > 1e-10 {
			t.Fatalf("prepay vector %v, spread %v", b.sch.prepay, b.mvSpread)
		}
		r := projectExt(t, c, 96, nil)
		if r.Prepayment == nil || r.PrepaymentPenalties == nil || !r.LoanPrepayment {
			t.Fatalf("at %v: series prepayment %v, penalties %v, loan prepayment %v", rate, r.Prepayment != nil, r.PrepaymentPenalties != nil, r.LoanPrepayment)
		}
		return r
	}
	const par, half = 1e6, 5e5
	r := load(0.06)
	for k := range 60 {
		if r.Prepayment[k] != 0 || r.PrepaymentPenalties[k] != 0 {
			t.Fatalf("month %d (locked out): prepaid %v, penalty %v", k+1, r.Prepayment[k], r.PrepaymentPenalties[k])
		}
	}
	if !near(r.ExtendedPrincipal[59], half, 1e-12) || !near(r.Par[59], half, 1e-12) || !near(r.Principal[59], half, 1e-12) {
		t.Fatalf("month 60: extended %v, par %v, principal %v", r.ExtendedPrincipal[59], r.Par[59], r.Principal[59])
	}
	p := smm(0.1)
	for k := 60; k < 83; k++ {
		want := p * r.Par[k-1]
		if !near(r.Prepayment[k], want, 1e-12) || !near(r.Principal[k], want, 1e-12) || !near(r.Par[k], r.Par[k-1]-want, 1e-12) ||
			!near(r.PrepaymentPenalties[k], 0.03*want, 1e-12) || !near(r.Coupons[k], r.Par[k-1]*0.05/12, 1e-12) || r.BookValue[k] != r.Par[k] {
			t.Fatalf("month %d: prepaid %v (want %v), penalty %v, par %v, book %v, coupons %v", k+1, r.Prepayment[k], want,
				r.PrepaymentPenalties[k], r.Par[k], r.BookValue[k], r.Coupons[k])
		}
	}
	if !near(r.Par[82], half*math.Pow(1-p, 23), 1e-12) || r.Prepayment[83] != 0 || !near(r.Principal[83], r.Par[82], 1e-12) || r.Par[83] != 0 {
		t.Fatalf("month 84: prepaid %v, principal %v (want %v), par %v", r.Prepayment[83], r.Principal[83], r.Par[82], r.Par[83])
	}

	rl := load(0.055)
	if !near(rl.Principal[59], par, 1e-12) || rl.Par[59] != 0 {
		t.Fatalf("5.5%%: principal %v par %v", rl.Principal[59], rl.Par[59])
	}
	for k := range rl.Prepayment {
		if rl.Prepayment[k] != 0 || rl.PrepaymentPenalties[k] != 0 {
			t.Fatalf("5.5%%: month %d prepaid %v penalty %v", k+1, rl.Prepayment[k], rl.PrepaymentPenalties[k])
		}
	}
}
