package projection

import (
	"fmt"
	"math"
	"reflect"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/reinsurance"
	"github.com/actuarigo/actuarigo/scenarios"
)

// OB2 Part 2: the hedge cash flows (hedge.go). Each test runs on both
// products unless its name says IUL; the indexed universal life basis has
// no charges where the test needs a closed form (hedgeBasis).

// hedgeRates is one level scenario of a one-year rate (three scenarios,
// all the same, for bases whose index scenarios have three).
func hedgeRates(r float64) *scenarios.InterestRates {
	s := func(n int) scenarios.Scenario { return scenarios.Scenario{Number: n, Rates: [][]float64{{r}}} }
	return &scenarios.InterestRates{Tenors: []scenarios.Tenor{{Label: "1y", Months: 12}}, Scenarios: []scenarios.Scenario{s(1), s(2), s(3)}, LayoutFile: "rates.yaml"}
}

// hedgeBasis is a test basis of product holding the strategies, on the
// level one-year rate r, with hedge h: an FIA with no deaths and lapses w
// a year (fiaTestBasis), or an IUL with no deaths, lapses w, and no
// charges, loads or fees, so its account earns only its credits.
func hedgeBasis(t *testing.T, product string, r, w float64, h assumptions.Hedge, strategies ...assumptions.FIAStrategy) *assumptions.Basis {
	t.Helper()
	rates := hedgeRates(r)
	if product == "fia" {
		b := fiaTestBasis(t, 0, w, strategies...)
		b.FixedIndexedAnnuity.InterestRates, b.FixedIndexedAnnuity.Hedge = rates, h
		return b
	}
	u := ulTestBasis(t, 0, w)
	ul := u.UniversalLife
	ul.COIScalar, ul.PremiumLoad, ul.PolicyFeeMonthly, ul.Per1000FaceMonthly = assumptions.Flat(0.0), assumptions.Flat([]float64{0}), assumptions.Flat(0.0), assumptions.Flat([]float64{0})
	ul.CommissionUpToTarget, ul.CommissionExcess = assumptions.Flat([]float64{0}), assumptions.Flat([]float64{0})
	ul.InterestRates = rates
	b := iulFromUL(u, strategies...)
	b.IndexedUniversalLife.Indexed.Hedge = h
	return b
}

// hedgePoint is one contract of product dur months after issue holding
// the strategies with those values (no premium: an FIA's single premium
// paid, an IUL paying none).
func hedgePoint(product string, dur int, names []string, values []float64) ModelPoint {
	mp := fiaPoint("p", dur, names, values)
	if product == "iul" {
		mp = ulPoint(dur, 0)
		mp.ModalPremium = 0
		mp.FIA = FIATerms{Strategies: names, Values: values}
		for _, v := range values {
			mp.AccountValue.Value += v
		}
	}
	mp.PolicyCount = 1
	return mp
}

// hedgeRun projects mp of product on b for months.
func hedgeRun(t *testing.T, product string, b *assumptions.Basis, mp ModelPoint, months int) Result {
	t.Helper()
	r, err := Project(mp, b, renewalConfig(map[string]string{"fia": ProductFIA, "iul": ProductIUL}[product], months))
	if err != nil {
		t.Fatalf("%s: %v", product, err)
	}
	if r.Flows.FIA == nil {
		t.Fatalf("%s: no strategy results", product)
	}
	return r
}

var hedgeOn = assumptions.Hedge{CashFlows: true}

// hedgeNear is a relative comparison at 1e-12.
func hedgeNear(a, b float64) bool { return math.Abs(a-b) <= 1e-12*math.Max(1, math.Abs(b)) }

// Fair hedge: one contract, no decrements, a 12-month term, the one-year
// rate level at 0.0400, the budget the one-year rate less 0.0100 (0.0300,
// credited grown: 0.0312), 100,000 in the strategy at a term start. The
// cost is 3,000 in the month the term starts, the payoff 3,120 in the month
// it ends (when the next starts: cost 0.0300 × 103,120 = 3,093.60 then);
// discounted at 0.0400 each term's cost and payoff have equal PVs. The
// option budget column is the cost; the third term ends past the 36th month
// and has neither.
func TestHedgeFair(t *testing.T) {
	for _, product := range ob2Products {
		b := hedgeBasis(t, product, 0.04, 0, hedgeOn, budgetStrategy(t, budgetOneYear))
		b.DiscountRate = 0.04
		r := hedgeRun(t, product, b, hedgePoint(product, 12, []string{"BUDGET"}, []float64{100000}), 36)
		f, sf := r.Flows.FIA, &r.Flows.FIA.Strategies[0]
		h := f.Hedge
		want := map[int][2]float64{0: {3000, 0}, 12: {3093.60, 3120}, 24: {0, 0.0312 * 103120}}
		for m := range 36 {
			w := want[m]
			if !hedgeNear(h.Cost[m], w[0]) || !hedgeNear(h.Payoff[m], w[1]) {
				t.Errorf("%s month %d: cost %v, payoff %v; want %v, %v", product, m, h.Cost[m], h.Payoff[m], w[0], w[1])
			}
			if sf.Hedge.Cost[m] != h.Cost[m] || sf.Hedge.Payoff[m] != h.Payoff[m] {
				t.Errorf("%s month %d: the strategy's hedge %v, %v is not the contract's", product, m, sf.Hedge.Cost[m], sf.Hedge.Payoff[m])
			}
		}
		if h.Cost[0] != sf.OptionBudget[0] || h.Cost[12] != sf.OptionBudget[12] || sf.OptionBudget[24] == 0 {
			t.Errorf("%s: the cost %v, %v is not the option budget %v, %v (and %v at the third term)", product, h.Cost[0], h.Cost[12], sf.OptionBudget[0], sf.OptionBudget[12], sf.OptionBudget[24])
		}
		d := r.Flows.discountAt(r.Flows.Timing.Premiums)
		for _, s := range []int{0, 12} {
			if c, p := h.Cost[s]*d[s], h.Payoff[s+12]*d[s+12]; !hedgeNear(c, p) {
				t.Errorf("%s: the term starting in month %d: PV cost %v, PV payoff %v", product, s, c, p)
			}
		}
		pvc, pvp := h.Cost[0]*d[0]+h.Cost[12]*d[12], h.Payoff[12]*d[12]+h.Payoff[24]*d[24]
		if !hedgeNear(f.PVHedgeCost, pvc) || !hedgeNear(f.PVHedgePayoff, pvp) || !hedgeNear(f.PVHedgeCost, f.PVHedgePayoff) || !near(r.PV.Hedge, pvc-pvp, 1e-9) {
			t.Errorf("%s: PV hedge cost %v (want %v), payoff %v (want %v), net %v", product, f.PVHedgeCost, pvc, f.PVHedgePayoff, pvp, r.PV.Hedge)
		}
	}
}

// Net cash flow: with the hedge on, net cash flow = the hedge-off net cash
// flow − hedge cost + hedge payoff, every month; its PV moves by the PV of
// the payoff less the cost, and the PV of outgo by the cost less the payoff;
// the net outgo the pv_cash_flows reserve values moves by the cost less the
// payoff; the net PVs (after reinsurance) keep the hedge, as no treaty
// cedes it.
func TestHedgeNetCashFlow(t *testing.T) {
	for _, product := range ob2Products {
		mp := hedgePoint(product, 12, []string{"BUDGET"}, []float64{100000})
		off := hedgeRun(t, product, hedgeBasis(t, product, 0.04, 0.05, assumptions.Hedge{}, budgetStrategy(t, budgetOneYear)), mp, 60)
		on := hedgeRun(t, product, hedgeBasis(t, product, 0.04, 0.05, hedgeOn, budgetStrategy(t, budgetOneYear)), mp, 60)
		if off.Flows.FIA.Hedge != nil || off.Flows.FIA.Strategies[0].Hedge != nil || off.PV.Hedge != 0 {
			t.Fatalf("%s: the hedge off writes hedge columns", product)
		}
		h := on.Flows.FIA.Hedge
		pv := 0.0
		for m := range 60 {
			if want := off.Flows.Net(m) - h.Cost[m] + h.Payoff[m]; !hedgeNear(on.Flows.Net(m), want) {
				t.Errorf("%s month %d: net %v, want %v", product, m, on.Flows.Net(m), want)
			}
			if !hedgeNear(on.Flows.PVNet(m), off.Flows.PVNet(m)+h.cash(m)*on.Flows.Discount[m]) {
				t.Errorf("%s month %d: PV net %v", product, m, on.Flows.PVNet(m))
			}
			pv += on.Flows.PVNet(m) - off.Flows.PVNet(m)
			// The pv_cash_flows reserve values each month's net outgo
			// through ValueNetOutgo (reserves/pv_cash_flows.go): it moves by
			// the cost less the payoff, at the cash flow timing.
			v := math.Pow(1.04, -1.0/12)
			if want := off.Flows.ValueNetOutgo(m, v) - h.cash(m)*math.Pow(v, on.Flows.Timing.Premiums); !near(on.Flows.ValueNetOutgo(m, v), want, 1e-9) {
				t.Errorf("%s month %d: net outgo valued %v, want %v", product, m, on.Flows.ValueNetOutgo(m, v), want)
			}
		}
		f := on.Flows.FIA
		tol := 1e-12 * f.PVHedgeCost // the two PVs are equal at the 4% discount rate: their difference is rounding
		if !near(on.PV.Total()-off.PV.Total(), f.PVHedgeCost-f.PVHedgePayoff, tol) || !near(pv, f.PVHedgePayoff-f.PVHedgeCost, tol) || !near(on.PV.Hedge, f.PVHedgeCost-f.PVHedgePayoff, tol) {
			t.Errorf("%s: PV outgo moves %v, PV net %v; hedge cost %v, payoff %v", product, on.PV.Total()-off.PV.Total(), pv, f.PVHedgeCost, f.PVHedgePayoff)
		}
		if on.PV.Net().Hedge != on.PV.Hedge {
			t.Errorf("%s: the hedge is ceded", product)
		}
	}
}

// Contracts that leave: lapses during the term (10% a year). The payoff is
// still 3,120 per 100,000 hedged at the term's start; the index credit at
// the term's end is paid only on the contracts that stayed (0.0312 of their
// value before it), and is less.
func TestHedgeLeavers(t *testing.T) {
	for _, product := range ob2Products {
		r := hedgeRun(t, product, hedgeBasis(t, product, 0.04, 0.10, hedgeOn, budgetStrategy(t, budgetOneYear)), hedgePoint(product, 12, []string{"BUDGET"}, []float64{100000}), 24)
		sf := &r.Flows.FIA.Strategies[0]
		if p := r.Flows.FIA.Hedge.Payoff[12]; !hedgeNear(p, 3120) {
			t.Errorf("%s: payoff %v, want 3120", product, p)
		}
		credit := sf.IndexCredit[11]
		if !hedgeNear(credit, 0.0312/1.0312*sf.AV[11]) || credit >= 3120*0.95 {
			t.Errorf("%s: the index credit %v, want 0.0312 of the stayers' value (%v) and below the payoff", product, credit, 0.0312/1.0312*sf.AV[11])
		}
	}
}

// hedgeFixtureBasis is the fixture basis of product (ob2Basis) on scenario
// n with the hedge h and strategies added.
func hedgeFixtureBasis(t *testing.T, product string, n int, h assumptions.Hedge, strategies string) *assumptions.Basis {
	t.Helper()
	b := ob2Basis(t, product, n, "", strategies)
	if product == "fia" {
		b.FixedIndexedAnnuity.Hedge = h
	} else {
		b.IndexedUniversalLife.Indexed.Hedge = h
	}
	return b
}

// checkPayoffs checks that each term starting in the projection and ending
// in it pays (credited rate − floor, not below 0) × its value at its start,
// read as the option budget ÷ the budget, and returns how many paid
// nothing.
func checkPayoffs(t *testing.T, what string, sf *FIAStrategyFlows, budget, floor float64, months int) (zero int) {
	t.Helper()
	for s := 0; s+12 < months; s += 12 {
		v := sf.OptionBudget[s] / budget
		want := math.Max(0, sf.CreditedRate[s+11]-floor) * v
		if got := sf.Hedge.Payoff[s+12]; !hedgeNear(got, want) || got < 0 {
			t.Errorf("%s: the term starting in month %d pays %v, want %v (credited %v on %v)", what, s, got, want, sf.CreditedRate[s+11], v)
		}
		if sf.Hedge.Payoff[s+12] == 0 {
			zero++
		}
	}
	return zero
}

// An index strategy: a cap strategy on the index path, floor 0, on the
// falling scenario 3: each term's payoff is its credited rate × the
// strategy's value at its start; a term whose index return is negative
// pays 0.
func TestHedgeIndexStrategy(t *testing.T) {
	cap := "    - name: RENEW\n      method: cap\n      term_months: 12\n      index: SP500\n      cap_by_policy_year: [0.08]\n      option_budget_pct_by_policy_year: [0.035]\n"
	for _, product := range ob2Products {
		r := hedgeRun(t, product, hedgeFixtureBasis(t, product, 3, hedgeOn, cap), renewalPoint(product, 12, nil), 120)
		sf := &r.Flows.FIA.Strategies[0]
		negative := 0
		for s := 0; s+12 < 120; s += 12 {
			if sf.TermReturn[s+11] < 0 {
				negative++
				if sf.Hedge.Payoff[s+12] != 0 {
					t.Errorf("%s: the term starting in month %d returned %v and pays %v", product, s, sf.TermReturn[s+11], sf.Hedge.Payoff[s+12])
				}
			}
		}
		if zero := checkPayoffs(t, product, sf, 0.035, 0, 120); negative == 0 || zero < negative {
			t.Errorf("%s: %d terms with a negative return, %d paying nothing", product, negative, zero)
		}
	}
}

// Floor above 0: the payoff rate is the credited rate less the floor
// (0.0100 here), not below 0.
func TestHedgeFloor(t *testing.T) {
	cap := "    - name: RENEW\n      method: cap\n      term_months: 12\n      index: SP500\n      cap_by_policy_year: [0.08]\n      floor: 0.0100\n      option_budget_pct_by_policy_year: [0.035]\n"
	for _, product := range ob2Products {
		r := hedgeRun(t, product, hedgeFixtureBasis(t, product, 1, hedgeOn, cap), renewalPoint(product, 12, nil), 120)
		sf := &r.Flows.FIA.Strategies[0]
		checkPayoffs(t, product, sf, 0.035, 0.01, 120)
		if sf.CreditedRate[11] < 0.01 {
			t.Errorf("%s: credited %v below the floor", product, sf.CreditedRate[11])
		}
	}
}

// A fixed strategy: a contract split between the fixed strategy FIXED and
// an index strategy: only the index strategy's value is hedged, and the
// contract's hedge is the index strategy's.
func TestHedgeFixedStrategy(t *testing.T) {
	for _, product := range ob2Products {
		b := hedgeFixtureBasis(t, product, 1, hedgeOn, fmt.Sprintf(ob2TypedBudget, 12))
		mp := renewalPoint(product, 12, nil)
		mp.FIA.Strategies, mp.FIA.Values, mp.FIA.PremiumAllocation = []string{"RENEW", "FIXED"}, []float64{600, 400}, []float64{0.5, 0.5}
		mp.AccountValue.Value = 1000
		r := hedgeRun(t, product, b, mp, 36)
		idx, fix, h := &r.Flows.FIA.Strategies[0], &r.Flows.FIA.Strategies[1], r.Flows.FIA.Hedge
		if fix.Hedge != nil || idx.Hedge == nil {
			t.Fatalf("%s: fixed strategy hedged %v, index strategy %v", product, fix.Hedge != nil, idx.Hedge != nil)
		}
		for m := range 36 {
			if h.Cost[m] != idx.Hedge.Cost[m] || h.Payoff[m] != idx.Hedge.Payoff[m] {
				t.Fatalf("%s month %d: the contract's hedge %v, %v is not the index strategy's", product, m, h.Cost[m], h.Payoff[m])
			}
		}
		if v := idx.OptionBudget[0] / 0.03; h.Cost[0] <= 0 || !hedgeNear(h.Payoff[12], idx.CreditedRate[11]*v) || v >= 0.9*(idx.AV[0]+fix.AV[0]) {
			t.Errorf("%s: hedged %v at the start (the index strategy's value), cost %v, payoff %v", product, v, h.Cost[0], h.Payoff[12])
		}
	}
}

// The term in progress at the projection start (six months into a term,
// 100,000 at the valuation date): no cost for it; its payoff, 0.0312 ×
// 100,000 = 3,120 when the term ends (month 6), with Included and not
// without; the next term has both, cost 0.0300 × 103,120 = 3,093.60 in
// month 6 and payoff 0.0312 × 103,120 in month 18.
func TestHedgeTermInProgress(t *testing.T) {
	for _, product := range ob2Products {
		for _, included := range []bool{false, true} {
			h := assumptions.Hedge{CashFlows: true, TermInProgressPayoff: included}
			r := hedgeRun(t, product, hedgeBasis(t, product, 0.04, 0, h, budgetStrategy(t, budgetOneYear)), hedgePoint(product, 18, []string{"BUDGET"}, []float64{100000}), 24)
			f := r.Flows.FIA.Hedge
			payoff := 0.0
			if included {
				payoff = 3120
			}
			if f.Cost[0] != 0 || !hedgeNear(f.Payoff[6], payoff) {
				t.Errorf("%s included %v: the term in progress: cost %v, payoff %v; want 0, %v", product, included, f.Cost[0], f.Payoff[6], payoff)
			}
			if !hedgeNear(f.Cost[6], 3093.60) || !hedgeNear(f.Payoff[18], 0.0312*103120) {
				t.Errorf("%s included %v: the next term: cost %v, payoff %v", product, included, f.Cost[6], f.Payoff[18])
			}
		}
	}
}

// Horizon: on a 24-month projection the term starting in month 12 ends
// after the last projected month: neither its cost (its option budget
// still reported) nor its payoff; the first term has both.
func TestHedgeHorizon(t *testing.T) {
	for _, product := range ob2Products {
		r := hedgeRun(t, product, hedgeBasis(t, product, 0.04, 0, hedgeOn, budgetStrategy(t, budgetOneYear)), hedgePoint(product, 12, []string{"BUDGET"}, []float64{100000}), 24)
		f, sf := r.Flows.FIA.Hedge, &r.Flows.FIA.Strategies[0]
		if !hedgeNear(f.Cost[0], 3000) || !hedgeNear(f.Payoff[12], 3120) {
			t.Errorf("%s: the first term: %v, %v", product, f.Cost[0], f.Payoff[12])
		}
		if f.Cost[12] != 0 || sf.OptionBudget[12] == 0 {
			t.Errorf("%s: the last term: cost %v (option budget %v)", product, f.Cost[12], sf.OptionBudget[12])
		}
		for m := 13; m < 24; m++ {
			if f.Payoff[m] != 0 || f.Cost[m] != 0 {
				t.Errorf("%s month %d: cost %v, payoff %v", product, m, f.Cost[m], f.Payoff[m])
			}
		}
	}
}

// Two contracts of one cell merge in proportion to their values: a cell of
// twice the value has twice the hedge, every month (the group key keeps
// the term clock: duration, term elapsed and strategy shares; no key of
// the hedge's own).
func TestHedgeLinearInValue(t *testing.T) {
	for _, product := range ob2Products {
		b := hedgeBasis(t, product, 0.04, 0.05, assumptions.Hedge{CashFlows: true, TermInProgressPayoff: true}, budgetStrategy(t, budgetOneYear))
		one := hedgeRun(t, product, b, hedgePoint(product, 18, []string{"BUDGET"}, []float64{50000}), 36).Flows.FIA.Hedge
		two := hedgeRun(t, product, b, hedgePoint(product, 18, []string{"BUDGET"}, []float64{100000}), 36).Flows.FIA.Hedge
		for m := range 36 {
			if !hedgeNear(two.Cost[m], 2*one.Cost[m]) || !hedgeNear(two.Payoff[m], 2*one.Payoff[m]) {
				t.Errorf("%s month %d: %v, %v against %v, %v", product, m, two.Cost[m], two.Payoff[m], one.Cost[m], one.Payoff[m])
			}
		}
	}
}

// IUL: monthly charges (COI, the policy fee, the charge per 1,000) come out
// of the strategy during the term; the hedged amount is its value at the
// term's start, so the payoff is 0.0312 × 100,000 = 3,120 though the value
// credited at the term's end is smaller, and the credit less than it.
func TestHedgeIULCharges(t *testing.T) {
	u := ulTestBasis(t, 0.002, 0)
	u.UniversalLife.InterestRates = hedgeRates(0.04)
	b := iulFromUL(u, budgetStrategy(t, budgetOneYear))
	b.IndexedUniversalLife.Indexed.Hedge = hedgeOn
	r := hedgeRun(t, "iul", b, hedgePoint("iul", 12, []string{"BUDGET"}, []float64{100000}), 24)
	charges := 0.0
	for m := range 12 {
		charges += r.Flows.COICharges[m] + r.Flows.PolicyFees[m] + r.Flows.Per1000Charges[m]
	}
	sf := &r.Flows.FIA.Strategies[0]
	if p := r.Flows.FIA.Hedge.Payoff[12]; !hedgeNear(p, 3120) || charges <= 0 || sf.IndexCredit[11] >= p {
		t.Errorf("payoff %v (want 3120), charges %v, credit %v", p, charges, sf.IndexCredit[11])
	}
}

// IUL: a premium paid during a term earns the term's credit and is not
// hedged. Paying 200 a month in place of 100 adds 100 × (1 − the load,
// here 0) at the term's start, so 0.0312 × 100 = 3.12 to the payoff, and
// the eleven later premiums' extra credit besides to the credits.
func TestHedgeIULPremiums(t *testing.T) {
	b := hedgeBasis(t, "iul", 0.04, 0, hedgeOn, budgetStrategy(t, budgetOneYear))
	run := func(p float64) (payoff, credit float64) {
		mp := hedgePoint("iul", 12, []string{"BUDGET"}, []float64{100000})
		mp.PremiumMode, mp.ModalPremium = Monthly, p
		r := hedgeRun(t, "iul", b, mp, 24)
		return r.Flows.FIA.Hedge.Payoff[12], r.Flows.FIA.Strategies[0].IndexCredit[11]
	}
	p1, c1 := run(100)
	p2, c2 := run(200)
	if !hedgeNear(p2-p1, 3.12) || c2-c1 <= 3.12*11 {
		t.Errorf("the payoff rises %v (want 3.12), the credits %v (want above 12 × 3.12)", p2-p1, c2-c1)
	}
	if c1 <= p1 {
		t.Errorf("on a premium-paying policy the payoff %v is less than the credits %v", p1, c1)
	}
}

// IUL: an account value bonus (1% a year, credited monthly) is not an index
// credit: the payoff rate is the credited rate less the floor, 0.0312, on
// the value at the term's start, though the bonus is credited.
func TestHedgeIULBonus(t *testing.T) {
	b := hedgeBasis(t, "iul", 0.04, 0, hedgeOn, budgetStrategy(t, budgetOneYear))
	b.IndexedUniversalLife.UL.AVBonus = assumptions.Flat([]float64{0.01})
	r := hedgeRun(t, "iul", b, hedgePoint("iul", 12, []string{"BUDGET"}, []float64{100000}), 24)
	bonus := 0.0
	if r.Flows.Bonus != nil {
		for _, x := range r.Flows.Bonus.AVBonus[:12] {
			bonus += x
		}
	}
	sf := &r.Flows.FIA.Strategies[0]
	if p := r.Flows.FIA.Hedge.Payoff[12]; !hedgeNear(p, 3120) || bonus <= 0 || !hedgeNear(sf.CreditedRate[11], 0.0312) {
		t.Errorf("payoff %v (want 3120), bonus %v, credited %v", p, bonus, sf.CreditedRate[11])
	}
}

// IUL: policy loan collateral sits outside the strategies and is not
// hedged: of an account value of 100,000 a loan of 20,000 moves to the
// collateral, and the hedged amount is the strategy's own value, 80,000
// (cost 2,400, payoff 2,496).
func TestHedgeIULLoans(t *testing.T) {
	b := withLoans(hedgeBasis(t, "iul", 0.04, 0, hedgeOn, budgetStrategy(t, budgetOneYear)), []float64{0}, 0.9, 0.06, ptr(0.04))
	mp := hedgePoint("iul", 12, []string{"BUDGET"}, []float64{100000})
	mp.Loans.Balance = 20000
	r := hedgeRun(t, "iul", b, mp, 24)
	h := r.Flows.FIA.Hedge
	if r.Flows.Loans == nil || r.Flows.Loans.CollateralValue[0] <= 0 {
		t.Fatalf("no collateral: %+v", r.Flows.Loans)
	}
	if !hedgeNear(h.Cost[0], 2400) || !hedgeNear(h.Payoff[12], 2496) {
		t.Errorf("cost %v, payoff %v; want 2400 and 2496 (the strategy's 80,000, not the collateral %v)", h.Cost[0], h.Payoff[12], r.Flows.Loans.CollateralValue[0])
	}
}

// The hedge stays with the company: under coinsurance (30%), modco (30%)
// and, on the IUL, YRT, every ceded column is the same with the hedge on as
// off, and the ceded PVs too.
func TestHedgeNotCeded(t *testing.T) {
	for _, product := range ob2Products {
		treaties := []*reinsurance.Treaty{coinsurance("CO", 0.3), modco("MO", 0.3, scenarios.RateSource{Rate: 0.04, Scalar: 1})}
		if product == "iul" {
			treaties = append(treaties, retainedYRT(yrt(t, "YRT", 50000, reinsurance.NARLessAccountValue, 0)))
		}
		mp := hedgePoint(product, 12, []string{"BUDGET"}, []float64{100000})
		var ceded [2][][][]float64
		var pvs [2]FlowPVs
		for i, h := range []assumptions.Hedge{{}, hedgeOn} {
			e := treatyEngine(t, hedgeBasis(t, product, 0.04, 0.05, h, budgetStrategy(t, budgetOneYear)), map[string]string{"fia": ProductFIA, "iul": ProductIUL}[product], 36, treaties...)
			r, err := e.Project(mp)
			if err != nil {
				t.Fatalf("%s: %v", product, err)
			}
			for k := range r.Flows.Ceded {
				ceded[i] = append(ceded[i], columnsOf(cededCols, &r.Flows.Ceded[k]))
			}
			pvs[i] = r.PV.Ceded
		}
		if !reflect.DeepEqual(ceded[0], ceded[1]) || pvs[0] != pvs[1] || len(ceded[1]) != len(treaties) {
			t.Errorf("%s: the hedge moves the ceded flows: PVs %+v against %+v", product, pvs[1], pvs[0])
		}
	}
}
