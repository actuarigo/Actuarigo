package reserves

import (
	"math"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// UC2e: a market value adjustment under CARVM. The expected values are
// typed here a second time from the formulas, never read from the code.

// mvaTerms is D1's contract with an adjustment over its five-year guarantee
// period (no free withdrawal), bounded at floor and cap when given.
func mvaTerms(floor, capped *float64, limit bool) *assumptions.PolicyAccountValue {
	return &assumptions.PolicyAccountValue{Crediting: assumptions.AVCrediting{GuaranteeMonths: 60},
		SurrenderCharge: assumptions.EndingVector{0.05, 0.04, 0.03, 0.02, 0.01},
		MVA:             &assumptions.AVMarketValueAdjustment{PeriodMonths: 60, Floor: floor, Cap: capped, LimitToSurrenderCharge: limit}}
}

func ptr(x float64) *float64 { return &x }

// mvaPolicy is hookPolicy (Appendix A D1 Part A: no mortality, surrender
// only, 4.25%) with the adjustment read by choice; share is the held share.
func mvaPolicy(choice string, share float64, terms *assumptions.PolicyAccountValue) *carvmPolicy {
	p := hookPolicy()
	p.band.surrenderBand = carvmSurrenderBand{mvaStreams: choice}
	s := newMVASurrender(terms, p.band)
	s.share, s.heldEnd = share, 60
	p.surrender = s
	return p
}

// d1Surrender is the closed form of D1 A's reserve at issue with an
// adjustment adding adj(t) of the fund to a surrender at anniversary t:
// the greatest over t = 0 … 30 of AV_t × (1 − charge_t + adj(t)) / 1.0425^t,
// AV_t = 100,000 × 1.05^t to five years then 1% a year.
func d1Surrender(adj func(t int) float64) (best float64, at int) {
	charges := []float64{0.05, 0.04, 0.03, 0.02, 0.01}
	for t := 0; t <= 30; t++ {
		av := 100000 * math.Pow(1.05, float64(min(t, 5))) * math.Pow(1.01, float64(max(t-5, 0)))
		c := 0.0
		if t < len(charges) {
			c = charges[t]
		}
		if v := max(av*(1-c+adj(t)), 0) / math.Pow(1.0425, float64(t)); v > best {
			best, at = v, t
		}
	}
	return best, at
}

// §3.1: choice none values a contract with an adjustment as the same
// contract with none, to the last digit, and as the closed form.
func TestCARVMMVANoneIsTheContractWithoutOne(t *testing.T) {
	none := hookValue(t, mvaPolicy(mvaNone, 0, mvaTerms(ptr(-0.1), ptr(0.1), false)))
	without := hookValue(t, hookPolicy())
	if none != without {
		t.Errorf("none: %+v, the contract without an adjustment %+v", none, without)
	}
	want, at := d1Surrender(func(int) float64 { return 0 })
	rel(t, "none, closed form", none.reserve, want, 1e-12)
	checkBinding(t, "none", none.binding, none.years, projection.CARVMSurrender, float64(at))

	// Through the engine, on D1's contract with an adjustment against a
	// fixed market rate: every month-end reserve and the opening one equal
	// D1's without an adjustment.
	basis := carvmBasisFile(t, "{fixed: 0.0425}", "{fixed: 0.05}", "issue_year", "")
	plain := mustCarvmRun(t, basis, assumptionsWith(t), d1MP(), 72)
	adj := mustCarvmRun(t, basis, mvaAssumptions(t, "0.06"), d1MP(), 72)
	if plain.Summary.OpeningReserve != adj.Summary.OpeningReserve {
		t.Errorf("opening reserve: %v with the adjustment taken as zero, %v without one", adj.Summary.OpeningReserve, plain.Summary.OpeningReserve)
	}
	for i := range plain.Flows.Reserves {
		if plain.Flows.Reserves[i] != adj.Flows.Reserves[i] {
			t.Fatalf("month %d: %v with the adjustment taken as zero, %v without one", i+1, adj.Flows.Reserves[i], plain.Flows.Reserves[i])
		}
	}
	if !strings.HasSuffix(adj.Summary.ReserveMethod, "band D; market value adjustment taken as zero, Plan Type B; not vetted)") {
		t.Errorf("label with an adjustment: %q", adj.Summary.ReserveMethod)
	}
	if strings.Contains(plain.Summary.ReserveMethod, "market value") {
		t.Errorf("label without an adjustment: %q", plain.Summary.ReserveMethod)
	}
}

// mvaAssumptions is D1's assumptions with an adjustment over the guarantee
// period against a fixed market rate j, between −10% and +10%.
func mvaAssumptions(t *testing.T, j string) *assumptions.Basis {
	t.Helper()
	return assumptionsWith(t, "  contract:\n", "  contract:\n    market_value_adjustment: {period_months: 60, market_rate: {rate: "+j+"}, floor: -0.10, cap: 0.10}\n")
}

// §3.2: held. A negative adjustment lowers the surrender streams, a
// positive one raises them, inside the period; never below the minimum
// cash value.
func TestCARVMMVAHeld(t *testing.T) {
	terms := mvaTerms(ptr(-0.1), ptr(0.1), false)
	base := hookValue(t, hookPolicy())
	for _, share := range []float64{-0.03, 0.03, 0.08} {
		got := hookValue(t, mvaPolicy(mvaHeld, share, terms))
		want, at := d1Surrender(func(t int) float64 {
			if t < 5 {
				return share
			}
			return 0
		})
		rel(t, "held, closed form", got.reserve, want, 1e-12)
		checkBinding(t, "held", got.binding, got.years, projection.CARVMSurrender, float64(at))
		// Each surrender inside the period moves by the share of the fund.
		p, q := mvaPolicy(mvaHeld, share, terms), hookPolicy()
		for _, m := range []int{0, 12, 48} {
			if d := p.cashValue(110000, 0, m) - q.cashValue(110000, 0, m); math.Abs(d-110000*share) > 1e-9 {
				t.Errorf("held share %v at month %d: surrender value moves %v, want %v", share, m, d, 110000*share)
			}
		}
		if p.cashValue(110000, 0, 60) != q.cashValue(110000, 0, 60) {
			t.Errorf("held share %v: an adjustment at the period's end", share)
		}
		if share < 0 && !(got.reserve <= base.reserve) || share > 0 && !(got.reserve >= base.reserve) {
			t.Errorf("held share %v: reserve %v against %v with none", share, got.reserve, base.reserve)
		}
	}
	// A large positive share binds before the period's end: strictly above.
	if got := hookValue(t, mvaPolicy(mvaHeld, 0.08, terms)); !(got.reserve > base.reserve) {
		t.Errorf("held +8%%: %v, want above %v", got.reserve, base.reserve)
	}
	p := mvaPolicy(mvaHeld, -0.09, terms)
	if cv := p.cashValue(100, 97, 12); cv != 97 {
		t.Errorf("held −9%%: cash value %v, want the minimum 97", cv)
	}
	if cv := p.cashValue(100, 0, 12); math.Abs(cv-(100*(1-0.04-0.09))) > 1e-12 {
		t.Errorf("held −9%%: cash value %v, want %v", cv, 100*(1-0.04-0.09))
	}

	// Through the engine: the share is the projection's at the valuation
	// date, ((1 + I) / (1 + J))^N − 1 with I 5%, N five years.
	basis := carvmBasisFile(t, "{fixed: 0.0425}", "{fixed: 0.05}", "issue_year", "market_value_adjustment_in_streams: held")
	none := mustCarvmRun(t, basis, assumptionsWith(t), d1MP(), 12)
	for _, j := range []string{"0.06", "0.04"} {
		r := mustCarvmRun(t, basis, mvaAssumptions(t, j), d1MP(), 12)
		p := carvmPolicyOf(t, basis, &r)
		pb := &usStatPolicyBasis{}
		p.observeProjection(pb, &r.Flows)
		jj := 0.06
		if j == "0.04" {
			jj = 0.04
		}
		rel(t, "held share at J "+j, p.surrender.(*mvaSurrender).share, math.Pow(1.05/(1+jj), 5)-1, 1e-12)
		if !strings.Contains(pb.mva, "held at its share of the fund at the valuation date") {
			t.Errorf("held words: %q", pb.mva)
		}
		// A negative adjustment never raises the reserve (here the surrender
		// at the period's end still binds); a positive one raises it.
		o, n := r.Summary.OpeningReserve, none.Summary.OpeningReserve
		if jj > 0.05 && !(o <= n) || jj < 0.05 && !(o > n) {
			t.Errorf("J %v: opening reserve %v, %v with no adjustment", jj, r.Summary.OpeningReserve, none.Summary.OpeningReserve)
		}
	}
}

// §3.3: bound. The cap, or the charge where the contract limits the
// adjustment to it, whichever is less; with no bound stated, as none.
func TestCARVMMVABound(t *testing.T) {
	got := hookValue(t, mvaPolicy(mvaBound, 0, mvaTerms(ptr(-0.1), ptr(0.02), false)))
	want, _ := d1Surrender(func(t int) float64 {
		if t < 5 { // the period does not renew
			return 0.02
		}
		return 0
	})
	rel(t, "bound at the 2% cap", got.reserve, want, 1e-12)

	charges := []float64{0.05, 0.04, 0.03, 0.02, 0.01}
	got = hookValue(t, mvaPolicy(mvaBound, 0, mvaTerms(nil, ptr(0.035), true)))
	want, _ = d1Surrender(func(t int) float64 {
		if t < 5 {
			return min(0.035, charges[t])
		}
		return 0
	})
	rel(t, "bound at the cap within the charge", got.reserve, want, 1e-12)

	got = hookValue(t, mvaPolicy(mvaBound, 0, mvaTerms(nil, nil, true)))
	want, _ = d1Surrender(func(t int) float64 {
		if t < 5 {
			return charges[t]
		}
		return 0
	})
	rel(t, "bound at the charge", got.reserve, want, 1e-12)

	// With a free withdrawal the adjustment is on the chargeable amount.
	p := mvaPolicy(mvaBound, 0, mvaTerms(nil, ptr(0.02), false))
	p.free = 0.1
	if cv := p.cashValue(100, 0, 12); math.Abs(cv-100*(1-0.04*0.9+0.02*0.9)) > 1e-12 {
		t.Errorf("bound with a free withdrawal: %v", cv)
	}

	for name, terms := range map[string]*assumptions.PolicyAccountValue{"none stated": mvaTerms(nil, nil, false), "a floor only": mvaTerms(ptr(-0.05), nil, false)} {
		p := mvaPolicy(mvaBound, 0, terms)
		if got, none := hookValue(t, p), hookValue(t, hookPolicy()); got != none {
			t.Errorf("bound, %s: %+v, want none's %+v", name, got, none)
		}
		if _, w := p.surrender.(*mvaSurrender).observe(p, &projection.CashFlows{}); !strings.Contains(w, "taken as zero, the contract stating no bound") {
			t.Errorf("bound, %s: words %q", name, w)
		}
	}
}

// §3.4: after the adjustment period ends the three choices agree.
func TestCARVMMVAAfterThePeriod(t *testing.T) {
	terms := mvaTerms(ptr(-0.1), ptr(0.1), false)
	var vals []carvmValue
	for _, c := range []string{mvaNone, mvaHeld, mvaBound} {
		v, err := mvaPolicy(c, 0.05, terms).value(72, 120000, 0, 0.01)
		if err != nil {
			t.Fatal(err)
		}
		vals = append(vals, v)
	}
	if vals[0] != vals[1] || vals[0] != vals[2] {
		t.Errorf("after the period: none %+v, held %+v, bound %+v", vals[0], vals[1], vals[2])
	}
	// Inside it they do not.
	in, _ := mvaPolicy(mvaBound, 0, terms).value(24, 110250, 0, 0.05)
	out, _ := mvaPolicy(mvaNone, 0, terms).value(24, 110250, 0, 0.05)
	if !(in.reserve > out.reserve) {
		t.Errorf("inside the period: bound %v, none %v", in.reserve, out.reserve)
	}
}

// The plan type selects the band's rate: A the Plan A rate, B the
// surrender rate (on the annuity formula with plan B).
func TestCARVMMVAPlanType(t *testing.T) {
	p := hookPolicy()
	p.band.surrender = usStatRate{kind: rateFixed, rate: 0.0425}
	p.band.planA = usStatRate{kind: rateFixed, rate: 0.03}
	terms := mvaTerms(nil, nil, false)
	b := newMVASurrender(terms, p.band)
	if r := b.surrenderRate(p); r.rate != 0.0425 {
		t.Errorf("Plan Type B (blank): %+v", r)
	}
	p.band.surrenderBand.mvaPlanA = true
	if r := newMVASurrender(terms, p.band).surrenderRate(p); r.rate != 0.03 {
		t.Errorf("Plan Type A: %+v", r)
	}
	p.band.surrenderBand.mvaPlanA = false
	p.band.surrender = usStatRate{kind: rateAnnuity, plan: PlanC}
	if r := newMVASurrender(terms, p.band).surrenderRate(p); r.plan != PlanB {
		t.Errorf("Plan Type B on the annuity formula: plan %v", r.plan)
	}

	// The band options: blank B and none; anything else refused.
	opt, errs := parseCARVMSurrenderBand("o", map[string]any{})
	if len(errs) != 0 || opt.mvaPlanA || opt.mvaStreams != mvaNone {
		t.Errorf("blank options: %+v %v", opt, errs)
	}
	opt, errs = parseCARVMSurrenderBand("o", map[string]any{mvaPlanTypeKey: "a", mvaStreamsKey: "bound"})
	if len(errs) != 0 || !opt.mvaPlanA || opt.mvaStreams != mvaBound {
		t.Errorf("A, bound: %+v %v", opt, errs)
	}
	if _, errs = parseCARVMSurrenderBand("o", map[string]any{mvaPlanTypeKey: "C", mvaStreamsKey: "floor"}); len(errs) != 2 {
		t.Errorf("C, floor: %v", errs)
	}
	basis := carvmBasisFile(t, "{fixed: 0.0425}", "{fixed: 0.05}", "issue_year", "market_value_adjustment_plan_type: A, market_value_adjustment_in_streams: bound")
	if _, err := loadUSStatBasis(basis); err != nil {
		t.Errorf("a band with both options: %v", err)
	}
}
