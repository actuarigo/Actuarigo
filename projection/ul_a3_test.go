package projection

// Tests of the A3 fixes to UL and IUL: the COI additive on every rate
// basis and the COI floor, fixed_first with the account value bonus and
// with a guarantee deficit, dynamic lapse on several fixed strategies, and
// the net cash value trigger (its no-lapse period, the deficit in it, and
// the early lapse count behind the run's warning).

import (
	"math"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/scenarios"
)

// The COI additive is annual per 1 of NAR on every rate basis: 0.0004 adds
// 0.4 per 1,000 a year, so the first month of a new policy (NAR the face,
// the select rate 2 per 1,000 a year) charges 2.4 per 1,000 a year,
// whether the table is annual or the same table entered as monthly rates.
func TestULCOIAdditiveAnnualOnEveryBasis(t *testing.T) {
	annual := 100000 * 2.4 / 1000 / 12
	for _, c := range []struct {
		name  string
		basis assumptions.COIRateBasis
		k     float64 // the table's rates × k
		want  float64 // per policy
	}{
		{"annual ÷ 12", assumptions.COIAnnualDividedBy12, 1, annual},
		{"monthly table", assumptions.COIMonthlyPer1000, 1.0 / 12, annual},
		{"monthly, the annual table as monthly", assumptions.COIMonthlyPer1000, 1, 100000 * (2 + 0.4/12) / 1000},
		{"constant force", assumptions.COIAnnualConstantForce, 1, 100000 * (1 - math.Pow(1-0.0024, 1.0/12))},
	} {
		b := ulTestBasis(t, 0, 0)
		b.UniversalLife.COITable = assumptions.Flat(ulCOITableScaled(t, c.k))
		b.UniversalLife.COIRateBasis, b.UniversalLife.COIAdditive = c.basis, assumptions.Flat(0.0004)
		f := projectUL(t, ulPoint(0, 0), b, 1).Flows
		if got := f.COICharges[0] / 10; !near(got, c.want, 1e-9) {
			t.Errorf("%s: COI per policy %v, want %v", c.name, got, c.want)
		}
	}
}

// The total COI rate is never below 0: a negative additive larger than the
// table's rate charges no COI, on every basis, in every month (UL), and
// the shared COI the shadow accounts and ISWL use is floored too.
func TestCOIFlooredAtZero(t *testing.T) {
	bases := []assumptions.COIRateBasis{"", assumptions.COIAnnualDividedBy12, assumptions.COIMonthlyPer1000, assumptions.COIAnnualConstantForce}
	for _, basis := range bases {
		b := ulTestBasis(t, 0, 0)
		b.UniversalLife.COIRateBasis, b.UniversalLife.COIAdditive = basis, assumptions.Flat(-1.0)
		f := projectUL(t, ulPoint(0, 0), b, 120).Flows
		for m, x := range f.COICharges {
			if x != 0 {
				t.Fatalf("%q month %d: COI %v, want 0", basis, m+1, x)
			}
		}
		c := &COITable{Table: ulCOITable(t), Scalar: 1, Additive: -1, RateBasis: basis}
		if r, m := c.Rate(45, 1), c.monthly(100000, 45, 1); r != 0 || m != 0 {
			t.Fatalf("%q: rate %v, month's COI %v, want 0", basis, r, m)
		}
	}
}

// fixed_first with an account value bonus: each strategy earns its own
// bonus, and restored deductions carry the fixed donor's growth. There
// are no premiums or index term credits in policy months 30 to 34.
func TestIULFixedFirstAVBonus(t *testing.T) {
	const bonus = 0.0025
	b := iulFromUL(ulTestBasis(t, 0.002, 0.03), fixedStrategy("FIX", 0.04), specifiedStrategy("IDX", 12, 0.06))
	b.IndexedUniversalLife.UL.AVBonus = assumptions.Flat([]float64{0, 0, bonus})
	mp := ulPoint(30, 9000)
	mp.FIA = FIATerms{Strategies: []string{"FIX", "IDX"}, Values: []float64{6000, 3000}}
	pro := projectIUL(t, mp, b, 6)
	b.IndexedUniversalLife.ChargeSource = assumptions.ChargeFixedFirst
	first := projectIUL(t, mp, b, 6)
	idx := first.Flows.FIA.Strategies[1]
	preF, preI := 6000.0, 3000.0
	for m := range 5 {
		growI := math.Pow(1+bonus, 1.0/12)
		want := repairFixedFirstIndexMonth(t, &first.Flows, m, preF, preI, math.Pow(1.04, 1.0/12)*growI, growI)
		if got := idx.AV[m] / first.Flows.InForce[m+1]; !near(got, want, 1e-9) {
			t.Fatalf("month %d: index strategy %v per policy, want %v including bonus and donor growth", m+1, got, want)
		}
		preF, preI = first.Flows.FIA.Strategies[0].AV[m]/first.Flows.InForce[m+1], idx.AV[m]/first.Flows.InForce[m+1]
	}
	if !near(first.Flows.AccountValue[0], pro.Flows.AccountValue[0], 1e-9*pro.Flows.AccountValue[0]) {
		t.Fatalf("month 1 account value %v, pro rata %v", first.Flows.AccountValue[0], pro.Flows.AccountValue[0])
	}
}

// fixed_first with a guarantee deficit: a premium that only repays the
// deficit reaches no strategy. Only restored deductions and their donor
// growth reach the indexed strategy that month. The record
// holds 9,000 with a deficit of 50,000 carried in; its anniversary premium
// (policy month 36) goes to the deficit, and the index strategy's value
// (credited at the end of policy month 35) receives no premium.
func TestIULFixedFirstDeficit(t *testing.T) {
	ul := deficitBasis(t, assumptions.SGDeficit, 0, 0)
	b := iulFromUL(ul, fixedStrategy("FIX", 0.04), specifiedStrategy("IDX", 12, 0.06))
	b.IndexedUniversalLife.ChargeSource = assumptions.ChargeFixedFirst
	mp := ulPoint(30, 9000)
	deficit := 50000.0
	mp.UniversalLife.SGDeficit = &deficit
	mp.FIA = FIATerms{Strategies: []string{"FIX", "IDX"}, Values: []float64{6000, 3000}}
	mp.FIA.PremiumAllocation = []float64{0.5, 0.5}
	r := projectIUL(t, mp, b, 8)
	sg, idx := r.Flows.SG, r.Flows.FIA.Strategies[1]
	if sg.DeficitRepaid[6] <= 0 || r.Flows.Premiums[6] <= 0 || sg.Deficit[6] <= 0 {
		t.Fatalf("test setup: premium %v, deficit repaid %v, left %v in the premium month", r.Flows.Premiums[6], sg.DeficitRepaid[6], sg.Deficit[6])
	}
	before, after := idx.AV[5]/r.Flows.InForce[6], idx.AV[6]/r.Flows.InForce[7]
	want := repairFixedFirstIndexMonth(t, &r.Flows, 6, r.Flows.FIA.Strategies[0].AV[5]/r.Flows.InForce[6], before, math.Pow(1.04, 1.0/12), 1)
	if before <= 3000 || !near(after, want, 1e-9) {
		t.Fatalf("index strategy %v before the premium month, %v after: want %v without a premium", before, after, want)
	}
}

// Dynamic lapse compares the fixed strategies' declared rate weighted by
// value, whatever order the record lists them in: 6,000 at 4% and 3,000 at
// 7% declare 5%, the market rate, so the first month's rate is the base
// rate; the same holdings in the other order project the same, on an IUL
// and on an FIA.
func TestDynamicLapseFixedStrategiesInAnyOrder(t *testing.T) {
	dyn := assumptions.Flat(&assumptions.DynamicLapse{Market: scenarios.RateSource{Rate: 0.05}, Sensitivity: 10, Floor: 0.5, Cap: 3})
	strategies := []assumptions.FIAStrategy{fixedStrategy("FIX", 0.04), fixedStrategy("FIX_MKT", 0.07), specifiedStrategy("IDX", 12, 0.06)}
	same := func(name string, a, b *CashFlows) {
		t.Helper()
		if !near(a.WxAnnual[0], 0.03, 1e-12) {
			t.Fatalf("%s: first month's lapse rate %v, want the base 0.03 (declared 5%% = market)", name, a.WxAnnual[0])
		}
		for m := range a.InForce {
			if !near(a.WxAnnual[m], b.WxAnnual[m], 1e-12) || !near(a.AccountValue[m], b.AccountValue[m], 1e-9*math.Max(1, a.AccountValue[m])) {
				t.Fatalf("%s month %d: lapse %v vs %v, account value %v vs %v", name, m+1, a.WxAnnual[m], b.WxAnnual[m], a.AccountValue[m], b.AccountValue[m])
			}
		}
	}

	b := iulFromUL(ulTestBasis(t, 0.002, 0.03), strategies...)
	b.DynamicLapse = dyn
	mp := ulPoint(30, 12000)
	mp.FIA = FIATerms{Strategies: []string{"FIX", "FIX_MKT", "IDX"}, Values: []float64{6000, 3000, 3000}}
	rev := mp
	rev.FIA = FIATerms{Strategies: []string{"FIX_MKT", "FIX", "IDX"}, Values: []float64{3000, 6000, 3000}}
	x, y := projectIUL(t, mp, b, 60), projectIUL(t, rev, b, 60)
	same("iul", &x.Flows, &y.Flows)

	f := fiaTestBasis(t, 0.002, 0.03, strategies...)
	f.DynamicLapse = dyn
	e, err := NewEngine(f, Config{Product: ProductFIA, HorizonMonths: 60})
	if err != nil {
		t.Fatal(err)
	}
	a, err := e.Project(fiaPoint("a", 30, []string{"FIX", "FIX_MKT", "IDX"}, []float64{6000, 3000, 3000}))
	if err != nil {
		t.Fatal(err)
	}
	z, err := e.Project(fiaPoint("z", 30, []string{"IDX", "FIX_MKT", "FIX"}, []float64{3000, 3000, 6000}))
	if err != nil {
		t.Fatal(err)
	}
	same("fia", &a.Flows, &z.Flows)
}

// A funded new sale (1,200 a year, a surrender charge of 30 per 1,000 in
// year 1) on the net cash value trigger: from issue it is in default at
// once and lapses after the 2 months' grace with its account value above
// 0, which the summary counts for the run's warning; with
// net_cash_value_trigger_from_policy_year 11 nothing lapses in years 1 to
// 10 while the account value is above 0, and nothing is counted.
func TestULNetCashValueTriggerFromPolicyYear(t *testing.T) {
	mp := ulPoint(0, 0)
	b := graceBasis(t, 0, 2, assumptions.LapseOnNetCashValue)
	now := projectUL(t, mp, b, 240)
	if now.Flows.Lapses[2] != 10 || now.Flows.InForce[3] != 0 || !(now.Summary.EarlyNCVLapses == 10) {
		t.Fatalf("from issue: lapses %v, early net cash value lapses %v", now.Flows.Lapses[:4], now.Summary.EarlyNCVLapses)
	}
	b.UniversalLife.NetCashValueTriggerFromPolicyYear = assumptions.Flat(11.0)
	later := projectUL(t, mp, b, 240)
	for m := range 120 {
		if later.Flows.Lapses[m] != 0 && later.Flows.AccountValue[m] > 0 {
			t.Fatalf("month %d: %v lapses with an account value of %v", m+1, later.Flows.Lapses[m], later.Flows.AccountValue[m])
		}
	}
	if later.Flows.InForce[119] != 10 || later.Summary.EarlyNCVLapses != 0 {
		t.Fatalf("from year 11: in force %v at month 120, early lapses %v", later.Flows.InForce[119], later.Summary.EarlyNCVLapses)
	}
	b.UniversalLife.NetCashValueTriggerFromPolicyYear = assumptions.Flat(1.0)
	one := projectUL(t, mp, b, 240) // 1 is from issue
	sameColumns(t, &now.Flows, &one.Flows)
	// The aggregate keeps the count, the cells and their first IDs.
	a := NewAggregate(240)
	a.AddPolicy(&now.Flows, now.Summary)
	a.Merge(a.Clone())
	if e := a.EarlyNCV; e == nil || e.Cells != 2 || e.Policies != 20 || len(e.FirstCells) != 2 || e.FirstCells[0] != "ul" {
		t.Fatalf("aggregate %+v", a.EarlyNCV)
	}
}

// The net cash value trigger takes off a guarantee deficit: 2,990 of
// account value in year 4 (no surrender charge) less a deficit of 5,000
// carried in is in default, and with no grace period lapses at once; a
// passing guarantee still holds it.
func TestULNetCashValueTriggerWithDeficit(t *testing.T) {
	mp := ulPoint(40, 3000)
	deficit := 5000.0
	mp.UniversalLife.SGDeficit = &deficit
	for _, c := range []struct {
		specified float64
		lapses    float64
	}{{100000, 10}, {0, 0}} { // failing, and passing
		b := deficitBasis(t, assumptions.SGDeficit, 0, 0)
		b.UniversalLife.SecondaryGuarantees[0].SpecifiedPremium = assumptions.Flat(c.specified)
		b.UniversalLife.LapseTrigger = assumptions.LapseOnNetCashValue
		f := projectUL(t, mp, b, 12).Flows
		if f.Lapses[0] != c.lapses {
			t.Fatalf("specified premium %v: lapses %v in month 1, want %v", c.specified, f.Lapses[0], c.lapses)
		}
	}
}
