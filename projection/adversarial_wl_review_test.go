//go:build audit

package projection

import (
	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/reinsurance"
	"math"
	"testing"
)

func TestAdversarialWLBeforePremiumPar(t *testing.T) {
	b := parBasis(t)
	b.Improvement = assumptions.Flat(assumptions.MortalityImprovement{})
	b.MortalityTable = assumptions.Flat(flatTable(t, 0))
	b.MortalityScalar = assumptions.Flat(1.0)
	b.LapseByPolicyYear = assumptions.Flat([]float64{1})
	b.LapseBeforePremium = true
	e, err := NewEngine(b, Config{Product: ProductWholeLife, HorizonMonths: 1})
	if err != nil {
		t.Fatal(err)
	}
	e.SetNonforfeitureBasis(risingNF{})
	mp := ModelPoint{ID: "timing", IssueAge: 50, Face: 100000, PolicyCount: 1, DurationMonths: 24, PremiumMode: Annual, PayYears: 20, ModalPremium: 1500,
		Participating: ParTerms{DividendOption: DividendAccumulate, PUAFace: 10000, DividendAccumulations: 2000}}
	r := project(t, e, mp)
	p := r.Flows.Par
	pd, err := b.Dividends.For(mp.Policy())
	if err != nil {
		t.Fatal(err)
	}
	cv, _ := pd.PUACashValueRate.Rate(52)
	t.Logf("lapses=%.9f premium=%.9f PUA paid=%.9f BOM=%.9f accumulation paid=%.9f BOM=2000.000000000", r.Flows.Lapses[0], r.Flows.Premiums[0], p.PUASurrenders[0], 10000*cv, p.AccumulationPayouts[0])
	if math.Abs(p.PUASurrenders[0]-10000*cv) > 1e-7 || math.Abs(p.AccumulationPayouts[0]-2000) > 1e-7 {
		t.Errorf("before-premium lapse must take opening participating values")
	}
}

func TestAdversarialWLPremiumReductionRetention(t *testing.T) {
	b, _ := scaleAndBonus(t, 0.02, false)
	b.Dividends.ReductionWithoutPremiums = "pua"
	b.Improvement = assumptions.Flat(assumptions.MortalityImprovement{})
	b.MortalityTable = assumptions.Flat(flatTable(t, 0.02))
	b.MortalityScalar = assumptions.Flat(1.0)
	b.LapseByPolicyYear = assumptions.Flat([]float64{0})
	e := treatyEngine(t, b, ProductWholeLife, 60, yrt(t, "retention", 500, reinsurance.NARDeathBenefit, 0))
	mp := ModelPoint{ID: "fallback", IssueAge: 50, Face: 1000, PolicyCount: 1, PremiumMode: Annual, PayYears: 2, ModalPremium: 100, Participating: ParTerms{DividendOption: DividendPremiumReduction}}
	r := project(t, e, mp)
	for _, m := range []int{0, 24, 36} {
		db := narDeathBenefit(&r.Flows, m)
		t.Logf("month=%d DB=%.9f cededNAR/policy=%.9f expected_constant_retention=%.9f", m+1, db, r.Flows.Ceded[0].NAR[m]/r.Flows.InForce[m], db-500)
		if math.Abs(r.Flows.Ceded[0].NAR[m]/r.Flows.InForce[m]-(db-500)) > 1e-7 {
			t.Errorf("month %d: default retention changed from a fixed amount", m+1)
		}
	}
}

func TestAdversarialWLCashBonusCoins(t *testing.T) {
	_, b := scaleAndBonus(t, 0.02, true)
	b.Improvement = assumptions.Flat(assumptions.MortalityImprovement{})
	b.MortalityTable = assumptions.Flat(flatTable(t, 0))
	b.LapseByPolicyYear = assumptions.Flat([]float64{0})
	e := treatyEngine(t, b, ProductWholeLife, 12, coinsurance("coins", 0.5))
	mp := ModelPoint{ID: "cashbonus", IssueAge: 50, Face: 1000, PolicyCount: 1, PremiumMode: Annual, PayYears: 20, ModalPremium: 100}
	r := project(t, e, mp)
	c := r.Flows.Ceded[0]
	t.Logf("gross_cash_bonus=%.9f ceded_benefits=%.9f expected_share_of_bonus=%.9f", r.Flows.Par.DividendsCash[11], c.CededBenefits(11), 0.5*r.Flows.Par.DividendsCash[11])
	if CheckTreatyDividends(&reinsurance.Treaties{Treaties: []*reinsurance.Treaty{coinsurance("coins", 0.5)}}, b) == nil {
		t.Errorf("cash-bonus coinsurance accepted despite no dividend cession support")
	}
}

func TestAdversarialWLRecaptureAtHorizon(t *testing.T) {
	for _, par := range []bool{false, true} {
		b := wlBasis(t)
		if par {
			_, b = scaleAndBonus(t, 0.02, false)
			b.Improvement = assumptions.Flat(assumptions.MortalityImprovement{})
		}
		mp := ModelPoint{ID: "recapture", IssueAge: 50, Face: 1000, PolicyCount: 1, PremiumMode: Annual, PayYears: 20, ModalPremium: 100}
		for _, n := range []int{12, 13} {
			tr := coinsurance("coins", 0.5)
			tr.RecaptureAfterPolicyYear = 1
			e := treatyEngine(t, b, ProductWholeLife, n, tr)
			r := project(t, e, mp)
			c := r.Flows.Ceded[0]
			t.Logf("par=%v horizon=%d month12_reserve_credit=%.9f month12_recapture=%.9f", par, n, c.ReserveEOM[11], c.RecapturePayment[11])
			if n == 12 && c.RecapturePayment[11] == 0 {
				t.Errorf("recapture settlement omitted at final month")
			}
		}
	}
}

func TestAuditWLReserveNARSeparateStates(t *testing.T) {
	// One base policy with 1,000 death benefit and 100 reserve, and
	// 20 more reserve for a different, non-ceded insured state in its cell.
	f := CashFlows{DeathBenefitBOM: []float64{1000}, InForce: []float64{1}}
	const base, separate = 100., 20.
	actual := fullNAR(&f, 0, reinsurance.NARLessReserve, base+separate, 0, false)
	if actual != 1000-base {
		t.Fatalf("cedable base-policy NAR = %g after non-ceded reserve was included, want %g", actual, 1000-base)
	}
}

func TestAuditWLBonusCashValueMaturityAge(t *testing.T) {
	_, b := scaleAndBonus(t, .02, false)
	b.MaturityAge = assumptions.Flat(100.0)
	b.Improvement = assumptions.Flat(assumptions.MortalityImprovement{})
	b.Dividends.Bonus.CashValueRate = assumptions.Flat(&assumptions.BonusCashValues{Name: "audit-years-to-maturity", By: "years_to_maturity", Rates: []float64{1}})
	e, err := NewEngine(b, Config{Product: ProductWholeLife, HorizonMonths: 12})
	if err != nil {
		t.Fatal(err)
	}
	mp := ModelPoint{ID: "wl-maturity", IssueAge: 50, Face: 1000, PolicyCount: 1, PremiumMode: Annual, PayYears: 20, ModalPremium: 100, Traditional: TraditionalTerms{MaturityAge: 100}}
	if _, err := e.Project(mp); err != nil {
		t.Fatalf("contract has maturity age 100, but years-to-maturity bonus cash-value table is not supported: %v", err)
	}
}
