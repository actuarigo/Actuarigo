package assets

import (
	"math"
	"testing"
)

// scheduled is c with only bond id, given the expected-principal schedule
// sched(n) for its n months to maturity (nil: the bullet as loaded),
// recalibrated, without defaults or investment expenses.
func scheduled(t *testing.T, c *Config, id string, sched func(n int) []float64) (*Config, *Bond) {
	t.Helper()
	cp := *c
	cp.InvestmentExpense = 0
	cp.Bonds = nil
	for _, b := range c.Bonds {
		if b.ID == id {
			cp.Bonds = append(cp.Bonds, b)
		}
	}
	b := &cp.Bonds[0]
	b.HasDefault, b.DefaultRate = true, 0
	cv, err := cp.curve()
	if err != nil {
		t.Fatal(err)
	}
	if sched != nil {
		b.sch = &schedule{sched: sched(b.MaturityMonth())}
	}
	if err := b.calibrate(cp.ValuationDate, cv); err != nil {
		t.Fatal(err)
	}
	return &cp, b
}

// bulletShares is a bullet as a schedule: nothing until the last month.
func bulletShares(n int) []float64 {
	s := make([]float64, n)
	s[n-1] = 1
	return s
}

func relNear(a, b, tol float64) bool {
	return a == b || math.Abs(a-b) <= tol*math.Max(math.Abs(a), math.Abs(b))
}

// A bullet written as a schedule (zeros, then 1 at maturity) calibrates and
// projects as the bullet does, to rounding: the generic sums are the
// bullet's closed forms. Production keeps the nil path for byte-identity.
func TestScheduleBulletAsVector(t *testing.T) {
	base := load(t)
	cv, err := base.curve()
	if err != nil {
		t.Fatal(err)
	}
	tenors := []int{12, 60, 120}
	for _, id := range []string{"B1", "B3", "F1"} {
		cb, bullet := scheduled(t, base, id, nil)
		cs, vec := scheduled(t, base, id, bulletShares)
		if newEvents(bullet) != nil || newEvents(vec) == nil || newEvents(vec).mode != principalVector {
			t.Fatalf("%s: the steps are not nil and vector", id)
		}
		const tol = 1e-12
		if !relNear(vec.bookYield, bullet.bookYield, tol) || !relNear(vec.mvSpread, bullet.mvSpread, 1e-10) {
			t.Fatalf("%s: book yield %v / %v, spread %v / %v", id, vec.bookYield, bullet.bookYield, vec.mvSpread, bullet.mvSpread)
		}
		n := bullet.MaturityMonth() + 2
		run := func(c *Config) *Result {
			r, err := Project(c, Options{ValuationDate: c.ValuationDate, Months: n, Strategy: NoTrades{}, MarketValues: true, Unscaled: true})
			if err != nil {
				t.Fatal(err)
			}
			return r
		}
		rb, rs := run(cb), run(cs)
		for k := range n {
			// Book value and income at par's scale; market value relative.
			if math.Abs(rb.BookValue[k]-rs.BookValue[k]) > tol*bullet.Par ||
				math.Abs(rb.InterestIncome[k]+rb.Amortization[k]-rs.InterestIncome[k]-rs.Amortization[k]) > tol*bullet.Par ||
				!relNear(rb.MarketValue[k], rs.MarketValue[k], 1e-10) || rb.Par[k] != rs.Par[k] ||
				rb.Coupons[k] != rs.Coupons[k] || rb.Principal[k] != rs.Principal[k] {
				t.Fatalf("%s month %d: book %v / %v, income %v / %v, market %v / %v", id, k+1, rb.BookValue[k], rs.BookValue[k],
					rb.InterestIncome[k]+rb.Amortization[k], rs.InterestIncome[k]+rs.Amortization[k], rb.MarketValue[k], rs.MarketValue[k])
			}
		}
		for _, month := range []int{0, 13} {
			hb := Holding{Bond: bullet, Par: bullet.Par}
			hs := Holding{Bond: vec, Par: vec.Par, AccruedInterest: vec.accrued, ev: newEvents(vec)}
			if month > 0 {
				hs.AccruedInterest = rs.AccruedInterest[month-1]
			}
			ab := Analyse(month, cv, tenors, 1e-4, hb.stream(month, cv))
			as := Analyse(month, cv, tenors, 1e-4, hs.stream(month, cv))
			if !relNear(ab.PV, as.PV, tol) || !relNear(ab.Duration, as.Duration, 1e-9) || !relNear(ab.Convexity, as.Convexity, 1e-6) {
				t.Fatalf("%s at %d: PV %v / %v, duration %v / %v, convexity %v / %v", id, month, ab.PV, as.PV, ab.Duration, as.Duration, ab.Convexity, as.Convexity)
			}
			for i := range ab.KRD {
				if math.Abs(ab.KRD[i]-as.KRD[i]) > 1e-9*math.Max(1, math.Abs(ab.Duration)) {
					t.Fatalf("%s at %d: KRD %d %v / %v", id, month, i, ab.KRD[i], as.KRD[i])
				}
			}
		}
	}
}

// A fully amortising fixed loan at par, level monthly payment P: the book
// yield is the loan rate, the book value is the outstanding balance, income
// is the interest on it, and the market value at a flat curve is the
// annuity of P.
func TestScheduleLevelPaymentClosedForm(t *testing.T) {
	c := load(t)
	c.InterestRates = nil // a zero curve in the projection
	const par, coupon, n = 1e6, 0.06, 120
	i := coupon / 12
	pay := par * i / (1 - math.Pow(1+i, -n))
	bal := make([]float64, n+1) // bal[k] after k payments
	bal[0] = par
	sched := make([]float64, n)
	for k := 1; k <= n; k++ {
		sched[k-1] = (pay - i*bal[k-1]) / bal[k-1]
		bal[k] = bal[k-1] - (pay - i*bal[k-1])
	}
	sched[n-1] = 1
	const y = 0.045
	ym := math.Pow(1+y, 1.0/12) - 1
	mv := pay * (1 - math.Pow(1+ym, -n)) / ym
	b := Bond{ID: "L1", Par: par, BookValue: par, MarketValue: mv, CouponRate: coupon, Frequency: 12,
		Maturity: addMonths(c.ValuationDate, n), HasDefault: true, sch: &schedule{sched: sched}}
	flat := flatCurve{r: y, tenors: []int{12, 60, 120}}
	if err := b.calibrate(c.ValuationDate, flat); err != nil {
		t.Fatal(err)
	}
	if b.MaturityMonth() != n || math.Abs(b.bookYield-i) > 1e-12 || math.Abs(b.mvSpread) > 1e-12 {
		t.Fatalf("maturity %d, book yield %v (want %v), spread %v", b.MaturityMonth(), b.bookYield, i, b.mvSpread)
	}
	if v := b.value(0, 0, par, flat); !relNear(v, mv, 1e-12) {
		t.Fatalf("market value %v, want %v", v, mv)
	}
	c.Bonds = []Bond{b}
	c.InvestmentExpense = 0
	r, err := Project(c, Options{ValuationDate: c.ValuationDate, Months: n, Strategy: NoTrades{}, Unscaled: true})
	if err != nil {
		t.Fatal(err)
	}
	for k := range n {
		// To 1e-12 of par: the bisected book yield is i to about 1e-15.
		const tol = 1e-12 * par
		if math.Abs(r.BookValue[k]-bal[k+1]) > tol || math.Abs(r.Par[k]-bal[k+1]) > tol ||
			math.Abs(r.InterestIncome[k]+r.Amortization[k]-i*bal[k]) > tol ||
			math.Abs(r.Coupons[k]+r.Principal[k]-pay) > tol {
			t.Fatalf("month %d: book %v par %v (balance %v), income %v (want %v), paid %v (want %v)", k+1, r.BookValue[k], r.Par[k], bal[k+1],
				r.InterestIncome[k]+r.Amortization[k], i*bal[k], r.Coupons[k]+r.Principal[k], pay)
		}
	}
	if r.BookValue[n-1] != 0 || r.Par[n-1] != 0 {
		t.Fatalf("not retired: book %v par %v", r.BookValue[n-1], r.Par[n-1])
	}
}

// A floater bought at a discount, half its par repaid at month 12 and the
// rest at 24: its amortisation is weighted by the expected balance,
// (Par − BV) / balSum, and its book value reaches 0 with the last payment.
func TestScheduleBalanceWeightedFloater(t *testing.T) {
	c := load(t)
	const n = 24
	sched := make([]float64, n)
	sched[11], sched[n-1] = 0.5, 1
	b := Bond{ID: "FL", Floating: true, Par: 1e6, BookValue: 0.97e6, MarketValue: 0.975e6, CouponRate: 0.05, Frequency: 4,
		Maturity: addMonths(c.ValuationDate, n), Index: "3m", IndexMonths: 3, Spread: 0.01, HasDefault: true, sch: &schedule{sched: sched}}
	cv, err := c.curve()
	if err != nil {
		t.Fatal(err)
	}
	if err := b.calibrate(c.ValuationDate, cv); err != nil {
		t.Fatal(err)
	}
	if b.sch.balSum[0] != 18 || b.sch.balSum[12] != 12 || b.sch.balSum[11] != 1+0.5*12 || b.sch.balSum[n-1] != 1 {
		t.Fatalf("balSum %v", b.sch.balSum)
	}
	c.Bonds = []Bond{b}
	c.InvestmentExpense = 0
	r, err := Project(c, Options{ValuationDate: c.ValuationDate, Months: n + 1, Strategy: NoTrades{}, MarketValues: true, Unscaled: true})
	if err != nil {
		t.Fatal(err)
	}
	par, bv := b.Par, b.BookValue
	for k := range n {
		want := (par - bv) / b.sch.balSum[k]
		if k == n-1 {
			want = par - bv
		}
		if !relNear(r.Amortization[k], want, 1e-12) {
			t.Fatalf("month %d: amortisation %v, want %v", k+1, r.Amortization[k], want)
		}
		par, bv = r.Par[k], r.BookValue[k]
	}
	if r.Par[11] != 0.5e6 || !relNear(r.Principal[11], 0.5e6, 1e-15) || r.BookValue[n-1] != 0 || r.Par[n-1] != 0 || r.Principal[n-1] != 0.5e6 || r.BookValue[n] != 0 {
		t.Fatalf("par %v, principal %v / %v, book at the end %v", r.Par[11], r.Principal[11], r.Principal[n-1], r.BookValue[n-1])
	}
	if math.Abs(r.OpeningBookValue+sumOf(r.Amortization)-1e6) > 1e-6 {
		t.Fatalf("the discount accreted %v, want %v", sumOf(r.Amortization), 1e6-r.OpeningBookValue)
	}
}

func sumOf(xs []float64) float64 {
	s := 0.0
	for _, x := range xs {
		s += x
	}
	return s
}

// The step is built only for a feature: nil for a bullet without hooks,
// hook mode for a Go CallRule alone, vector for a schedule (which a
// PrincipalSchedule becomes at calibration, AM1a).
func TestEventsBuilder(t *testing.T) {
	c := load(t)
	for i := range c.Bonds {
		if ev := newEvents(&c.Bonds[i]); ev != nil {
			t.Fatalf("%s: a bullet has a step", c.Bonds[i].ID)
		}
	}
	b := c.Bonds[0]
	b.PrincipalSchedule = func(int) float64 { return 0 }
	if ev := newEvents(&b); ev != nil {
		t.Fatal("a sinking fund hook that never repays has a step")
	}
	b.PrincipalSchedule = func(m int) float64 { return float64(m%12/11) / 2 }
	if err := b.calibrate(c.ValuationDate, configCurve(c)); err != nil {
		t.Fatal(err)
	}
	if ev := newEvents(&b); ev == nil || ev.mode != principalVector {
		t.Fatal("a sinking fund hook is not on the schedule")
	}
	b.PrincipalSchedule, b.sch = nil, nil
	b.CallRule = func(int, Curve, *Holding) (bool, float64) { return false, 1 }
	if ev := newEvents(&b); ev == nil || ev.mode != principalHook {
		t.Fatal("a call hook has no hook step")
	}
	r, err := Project(c, Options{ValuationDate: c.ValuationDate, Months: 1, Strategy: NoTrades{}, Unscaled: true})
	if err != nil || r == nil {
		t.Fatal(err)
	}

	// Schedules that do not fit the bond are refused at calibration.
	cv, _ := c.curve()
	for name, s := range map[string][]float64{"short": {1}, "last not 1": make([]float64, c.Bonds[0].MaturityMonth()), "negative": append([]float64{-0.1}, bulletShares(c.Bonds[0].MaturityMonth()-1)...)} {
		x := c.Bonds[0]
		x.sch = &schedule{sched: s}
		if err := x.calibrate(c.ValuationDate, cv); err == nil {
			t.Fatalf("%s: a schedule that does not fit was accepted", name)
		}
	}
}
