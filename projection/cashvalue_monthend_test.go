package projection

import (
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/scenarios"
)

// At each month-end the cash value is the account value of the policies
// staying then, less the surrender charge of the policy month that starts
// then: in the last month of a policy year, the next year's charge. Their
// value in force is the account value in force at the month-end.
func TestMonthEndSurrenderValue(t *testing.T) {
	r := projectCV(t, spda(), fixedOnly(0.04), SurrenderValue{SurrenderCharge: sevenYearSC})
	f := r.AccountValue.Flows
	for m := range r.PaidEnd {
		year := (30+m+1)/12 + 1
		if want := f.Total.AVAtEnd[m] * (1 - sevenYearSC.At(year)); !near(r.PaidEnd[m], want, 1e-9) {
			t.Fatalf("month %d: cash value at the month-end %v, want %v", m, r.PaidEnd[m], want)
		}
		if stay := f.staying(m); !near(stay*f.Total.AVAtEnd[m], f.Total.AVEnd[m], 1e-9*math.Max(1, f.Total.AVEnd[m])) {
			t.Fatalf("month %d: staying × AV per policy %v, AV in force %v", m, stay*f.Total.AVAtEnd[m], f.Total.AVEnd[m])
		}
	}
	// Month 4 ends policy month 34 (year 3, 5%); month 5 ends the year: month
	// 36 starts year 4 (4%).
	if f.PolicyYear[5] != 3 || !near(r.PaidEnd[5], 0.96*f.Total.AVAtEnd[5], 1e-9) || !near(r.PaidEnd[4], 0.95*f.Total.AVAtEnd[4], 1e-9) {
		t.Errorf("months 4 and 5: %v, %v; AV %v, %v", r.PaidEnd[4], r.PaidEnd[5], f.Total.AVAtEnd[4], f.Total.AVAtEnd[5])
	}
	// No flow of the next month: the cash value at τ of month m+1 is the
	// month-end's grown to τ (no premiums, withdrawals or fees here), at that
	// month's charge.
	for _, m := range []int{0, 5, 40} {
		grown := r.PaidEnd[m] / (1 - sevenYearSC.At((30+m+1)/12+1)) * math.Pow(1.04, DefaultAVTiming/12)
		if want := grown * (1 - sevenYearSC.At(f.PolicyYear[m+1])); !near(r.Paid[m+1], want, 1e-6) {
			t.Errorf("month %d: at τ %v, want the month-end's grown %v", m+1, r.Paid[m+1], want)
		}
	}
}

// A GMCV at the month-end is its value at τ grown to the month-end.
func TestMonthEndGuaranteedMinimum(t *testing.T) {
	r := projectCV(t, spda(), fixedOnly(0.01), GuaranteedMinimum{PremiumPct: 0.9, Rate: 0.03})
	for m := range r.PaidEnd {
		if want := r.Paid[m] * math.Pow(1.03, (1-DefaultAVTiming)/12); !near(r.PaidEnd[m], want, 1e-9) {
			t.Fatalf("month %d: GMCV at the month-end %v, want %v", m, r.PaidEnd[m], want)
		}
	}
	if want := 0.9 * 95000 * math.Pow(1.03, 31.0/12); !near(r.PaidEnd[0], want, 1e-6) {
		t.Errorf("month 0: GMCV at the month-end %v, want %v", r.PaidEnd[0], want)
	}
}

// A renewing MVA at a month-end reads J and I at the start of the next
// month, over the years left from the policy month starting then: a period
// that starts then compares its newly declared rate with J over the whole
// period. The last month-end reads the rate declared at the end of the
// projection.
func TestMonthEndMarketValueAdjusted(t *testing.T) {
	avb := declaredRate(12, rate(0.03), scenarios.RateSource{Tenor: "5y", Scalar: 1, Spread: -0.01})
	avb.InterestRates, avb.Scenario = testRates(), 1
	r := projectCV(t, spda(), avb, MarketValueAdjusted{PeriodMonths: 12, Renews: true, Credited: "fixed", Market: scenarios.RateSource{Tenor: "5y", Scalar: 1}})
	f := r.AccountValue.Flows
	j := func(m int) float64 { return 0.02 + 0.001*float64(min(m, 47)) }
	// Month 0 ends at policy month 31, 5 months before the period that
	// starts at 36 (I = 3%); month 5 ends at 36, which starts one declared
	// at J(6) − 1%; month 10 ends at 41, 7 months before the next.
	for _, tc := range []struct {
		m       int
		ref, nm float64
	}{{0, 0.03, 5}, {4, 0.03, 1}, {5, j(6) - 0.01, 12}, {10, j(6) - 0.01, 7}, {29, j(30) - 0.01, 12}} {
		want := f.Total.AVAtEnd[tc.m] * math.Pow((1+tc.ref)/(1+j(tc.m+1)), tc.nm/12)
		if !near(r.PaidEnd[tc.m], want, 1e-6) {
			t.Errorf("month %d: CV at the month-end %v, want %v", tc.m, r.PaidEnd[tc.m], want)
		}
	}
	// From policy month 36, the horizon (240 months) ends at 276, which
	// starts a period: its rate is the one declared at the end.
	c := spda()
	c.DurationMonths = 36
	r = projectCV(t, c, avb, MarketValueAdjusted{PeriodMonths: 12, Renews: true, Credited: "fixed", Market: scenarios.RateSource{Tenor: "5y", Scalar: 1}})
	last := len(r.PaidEnd) - 1
	if want := r.AccountValue.Flows.Total.AVAtEnd[last] * math.Pow((1+j(last+1)-0.01)/(1+j(last+1)), 1); !near(r.PaidEnd[last], want, 1e-6) {
		t.Errorf("last month-end: CV %v, want %v", r.PaidEnd[last], want)
	}
}

// A charge per 1,000 at a month-end is the next policy month's, graded
// monthly to the next year's.
func TestMonthEndSurrenderChargePer1000(t *testing.T) {
	c := spda()
	c.IssueAge = 45
	c.DurationMonths = 6
	sc := SurrenderChargePer1000{Table: ulSCTable(t), Face: 100000, Monthly: true}
	r := projectCV(t, c, fixedOnly(0.04), sc)
	f := r.AccountValue.Flows
	for _, m := range []int{0, 5, 6, 17, 29, 40} {
		dur := 6 + m + 1 // the policy month starting at the month-end
		if want := math.Max(f.Total.AVAtEnd[m]-sc.charge(45, dur), 0); !near(r.PaidEnd[m], want, 1e-9) {
			t.Errorf("month %d: CV at the month-end %v, want %v (charge %v)", m, r.PaidEnd[m], want, sc.charge(45, dur))
		}
	}
	// Month 5 ends at policy month 12: year 2's charge, 20 per 1,000.
	if want := f.Total.AVAtEnd[5] - 2000; !near(r.PaidEnd[5], want, 1e-9) {
		t.Errorf("month 5: CV at the month-end %v, want %v", r.PaidEnd[5], want)
	}
}

// The low-surrender-value factor applies at a month-end when the policy
// month starting then is in the premium-paying period.
func TestMonthEndScaledWhilePaying(t *testing.T) {
	c := spda()
	c.DurationMonths = 10
	paid := ScaledWhilePaying{Of: SurrenderValue{}, Factor: 0.7, PayMonths: 24}
	r := projectCV(t, c, fixedOnly(0.04), paid)
	f := r.AccountValue.Flows
	for m := 0; m < 20; m++ {
		want := f.Total.AVAtEnd[m]
		if 10+m+1 < 24 {
			want *= 0.7
		}
		if !near(r.PaidEnd[m], want, 1e-9) {
			t.Errorf("month %d: CV at the month-end %v, want %v", m, r.PaidEnd[m], want)
		}
	}
}

// Metamorphic: with no surrender charge, MVA or minimum cash value, the
// cash value is the account value, so the cash_value reserve is the
// account_value reserve at every month-end and at the opening, on an FDA in
// force, an FDA issued on the valuation date (no reserve before its
// premium) and a UL policy.
func TestCashValueReserveIsAccountValueWithoutCharges(t *testing.T) {
	ulBasis := ulTestBasis(t, 0.01, 0.05)
	ulBasis.UniversalLife.SurrenderCharge = assumptions.Flat(zeroSCTable(t))
	for _, c := range []struct {
		name    string
		product string
		b       *assumptions.Basis
		mp      ModelPoint
	}{
		{"fda in force", ProductFDA, fdaTestBasis(t, 0.01, 0.05, 0.04, nil, assumptions.AVMinimumCashValue{}), fdaPoint(12, 1050)},
		{"fda new", ProductFDA, fdaTestBasis(t, 0.01, 0.05, 0.04, nil, assumptions.AVMinimumCashValue{}), fdaPoint(0, 0)},
		{"ul", ProductUL, ulBasis, ulPoint(24, 8000)},
	} {
		e, err := NewEngine(c.b, Config{Product: c.product, HorizonMonths: 60})
		if err != nil {
			t.Fatal(err)
		}
		e.SetReserveBasis(cashValueReserve{})
		r, err := e.Project(c.mp)
		if err != nil {
			t.Fatal(err)
		}
		f := r.Flows
		if want := c.mp.PolicyCount * c.mp.AccountValue.Value; !near(r.Summary.OpeningReserve, want, 1e-9) {
			t.Errorf("%s: opening reserve %v, want the opening account value %v", c.name, r.Summary.OpeningReserve, want)
		}
		for m := range f.Reserves {
			if !near(f.Reserves[m], f.AccountValue[m], 1e-9*math.Max(1, f.AccountValue[m])) {
				t.Fatalf("%s month %d: cash value reserve %v, account value %v", c.name, m, f.Reserves[m], f.AccountValue[m])
			}
		}
	}
}

// zeroSCTable is a surrender charge per 1,000 table of zeros.
func zeroSCTable(t *testing.T) *assumptions.SurrenderChargeTable {
	t.Helper()
	var sb strings.Builder
	sb.WriteString("issue_age,policy_year,rate\n")
	for a := 0; a <= 99; a++ {
		sb.WriteString(strconv.Itoa(a) + ",1,0\n")
	}
	p := t.TempDir() + "/sc.csv"
	writeFile(t, p, sb.String())
	tbl, err := assumptions.LoadSurrenderChargeCSV(p)
	if err != nil {
		t.Fatal(err)
	}
	return tbl
}

// On an annual premium, the cash value reserve at an anniversary month-end
// holds none of the next premium: from one month-end to the next, it moves
// by the in-force change, not by a whole net premium. And the opening
// reserve of a contract that has paid nothing is 0, not its first premium.
func TestCashValueReserveHoldsNoNextPremium(t *testing.T) {
	b := fdaTestBasis(t, 0, 0, 0.04, nil, assumptions.AVMinimumCashValue{})
	b.AccountValue.PremiumType = assumptions.FlexiblePremium
	e, err := NewEngine(b, Config{Product: ProductFDA, HorizonMonths: 36})
	if err != nil {
		t.Fatal(err)
	}
	e.SetReserveBasis(cashValueReserve{})
	mp := fdaPoint(0, 0)
	mp.PremiumMode, mp.PayYears, mp.ModalPremium = Annual, 10, 1000
	r, err := e.Project(mp)
	if err != nil {
		t.Fatal(err)
	}
	f := r.Flows
	if r.Summary.OpeningReserve != 0 {
		t.Errorf("opening reserve %v, want 0 before the first premium", r.Summary.OpeningReserve)
	}
	// The premium is paid at τ of month 1. Month 12 ends year 1 at
	// 10 × 1,000 × 1.04^(11.5/12), without the next premium; month 13 adds
	// it, at τ.
	for _, m := range []int{0, 10, 11} {
		if want := 10 * 1000 * math.Pow(1.04, (float64(m)+1-DefaultAVTiming)/12); !near(f.Reserves[m], want, 1e-6) {
			t.Errorf("month %d: reserve %v, want %v", m+1, f.Reserves[m], want)
		}
	}
	if want := f.Reserves[11]*math.Pow(1.04, 1.0/12) + 10*1000*math.Pow(1.04, (1-DefaultAVTiming)/12); !near(f.Reserves[12], want, 1e-6) {
		t.Errorf("month 13: reserve %v, want %v", f.Reserves[12], want)
	}
}
