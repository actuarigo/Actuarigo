package reserves

import (
	"testing"
)

// A Plan A annuity with cash settlement (a market value adjustment of Plan
// Type A) on the issue-year basis with a guarantee over 10 years takes the
// life formula on the lesser of the 12- and 36-month averages; its death and
// annuitization streams have no cash settlement and keep the annuity
// formula. Expected values are typed here from the formulas, never read from
// the code under test.

// planAQuarter is the formula rate rounded to the nearest 0.25%, ties down,
// as a decimal: W in thousandths, the averages in basis points; life says
// the life formula, 3% + W × (min(R, 9%) − 3%) + W/2 × (max(R, 9%) − 9%) on
// R = min(R12, R36), otherwise the annuity formula 3% + W × (R12 − 3%).
// Held in units of 1/2000 of a basis point, so every term is a whole number.
func planAQuarter(w, r12, r36 int64, life bool) float64 {
	raw := 2*300*1000 + 2*w*(r12-300)
	if life {
		r := min(r12, r36)
		raw = 2*300*1000 + 2*w*(min(r, 900)-300) + w*(max(r, 900)-900)
	}
	const quarter = 2 * 25 * 1000
	q, rem := raw/quarter, raw%quarter
	if 2*rem > quarter {
		q++
	}
	return float64(q*25) / 10000
}

// planAPolicy is a contract issued in 2023 with a guarantee of years, both
// band rates on the annuity formula on R12 5.5% and R36 4.8%, ties down; its
// surrender value carries a market value adjustment of Plan Type A (planA)
// or B.
func planAPolicy(years int, planA, futureGuarantee bool) *carvmPolicy {
	p := hookPolicy()
	av := map[int]RateAverages{2023: {M12: 550, M36: 480}}
	p.band.surrender = usStatRate{kind: rateAnnuity, plan: PlanC, tie: TieHalfDown, averages: av, seriesName: "test"}
	p.band.planA = usStatRate{kind: rateAnnuity, plan: PlanA, tie: TieHalfDown, averages: av, seriesName: "test"}
	p.band.surrenderBand.mvaPlanA = planA
	p.table = &usStatBand{name: "PA"}
	p.issueYear, p.guaranteeMonths, p.futureGuarantee = 2023, 12*years, futureGuarantee
	terms := mvaTerms(nil, nil, false)
	terms.Crediting.GuaranteeMonths = 12 * years
	p.surrender = newMVASurrender(terms, p.band)
	return p
}

func planARates(t *testing.T, p *carvmPolicy) (iC, iA float64) {
	t.Helper()
	iC, iA, err := yearBenefitRates(p, p.issueYear, IssueYearBasis)
	if err != nil {
		t.Fatal(err)
	}
	return iC, iA
}

// The reproduction: a 15-year guarantee, Plan A W 0.65. The life formula
// gives 3% + 0.65 × 1.8% = 4.17%, 4.25%; the annuity formula 4.625%, 4.50%.
func TestCARVMPlanACashSettlementLifeFormula(t *testing.T) {
	iC, _ := planARates(t, planAPolicy(15, true, true))
	if want := planAQuarter(650, 550, 480, true); iC != want {
		t.Errorf("surrender rate %v, want the life formula's %v (the annuity formula gives %v)", iC, want, planAQuarter(650, 550, 480, false))
	}
	if iC != 0.0425 {
		t.Errorf("surrender rate %v, want 4.25%%", iC)
	}
}

// A 7-year guarantee is below the 10-year band: the annuity formula, W 0.75,
// 4.875% tied down to 4.75%.
func TestCARVMPlanACashSettlementShortGuarantee(t *testing.T) {
	iC, _ := planARates(t, planAPolicy(7, true, true))
	if want := planAQuarter(750, 550, 480, false); iC != want || iC != 0.0475 {
		t.Errorf("surrender rate %v, want the annuity formula's %v", iC, want)
	}
}

// The death stream (band 5 years or less, W 0.80) and an annuitization 15
// years after issue (W 0.65) have no cash settlement: the annuity formula.
func TestCARVMPlanADeathAndAnnuitizationUnchanged(t *testing.T) {
	p := planAPolicy(15, true, true)
	if _, iA := planARates(t, p); iA != planAQuarter(800, 550, 480, false) || iA != 0.05 {
		t.Errorf("death rate %v, want 5.00%%", iA)
	}
	ann, err := yearAnnuitizationRate(p, 15, 2023, IssueYearBasis)
	if err != nil {
		t.Fatal(err)
	}
	if want := planAQuarter(650, 550, 480, false); ann != want || ann != 0.045 {
		t.Errorf("annuitization rate %v, want the annuity formula's %v", ann, want)
	}
}

// Plan Type B: the surrender rate on plan B, cash settlement, W 0.50 on the
// 10-to-20 band: the life formula, 3% + 0.5 × 1.8% = 3.90%, 4.00%, as before.
func TestCARVMPlanBCashSettlementUnchanged(t *testing.T) {
	iC, _ := planARates(t, planAPolicy(15, false, true))
	if want := planAQuarter(500, 550, 480, true); iC != want || iC != 0.04 {
		t.Errorf("Plan Type B surrender rate %v, want %v", iC, want)
	}
}

// With no guarantee on future premiums the weight's +0.05 applies only with
// cash settlement: Plan A on the 10-to-20 band is 0.65 + 0.05 = 0.70 on a
// market value adjusted surrender, 0.65 on its death and annuitization
// streams; Plan B there is 0.50 + 0.05 = 0.55.
func TestCARVMNoFutureGuaranteeAddOnNeedsCashSettlement(t *testing.T) {
	in := AnnuityRateInput{Plan: PlanA, Band: AnnuityBand10To20, Basis: IssueYearBasis, Tie: TieHalfDown}
	if w := in.weight(); w != 650 {
		t.Errorf("Plan A, no cash settlement, no future guarantee: W %d, want 650", w)
	}
	in.CashSettlement = true
	if w := in.weight(); w != 700 {
		t.Errorf("Plan A with cash settlement, no future guarantee: W %d, want 700", w)
	}
	in.FuturePremiumGuarantee = true
	if w := in.weight(); w != 650 {
		t.Errorf("Plan A with cash settlement and the future guarantee: W %d, want 650", w)
	}

	p := planAPolicy(15, true, false)
	iC, iA := planARates(t, p)
	// Life formula, W 0.70: 3% + 0.70 × 1.8% = 4.26%, 4.25%.
	if want := planAQuarter(700, 550, 480, true); iC != want {
		t.Errorf("surrender rate %v, want %v", iC, want)
	}
	// Death, W 0.80 (no add-on): 5.00%.
	if want := planAQuarter(800, 550, 480, false); iA != want || iA != 0.05 {
		t.Errorf("death rate %v, want %v", iA, want)
	}
	// Annuitization at 15 years, W 0.65 (no add-on): 4.625%, 4.50%; with
	// the add-on it would have been 0.70: 4.75%.
	ann, err := yearAnnuitizationRate(p, 15, 2023, IssueYearBasis)
	if err != nil {
		t.Fatal(err)
	}
	if want := planAQuarter(650, 550, 480, false); ann != want || ann != 0.045 {
		t.Errorf("annuitization rate %v, want %v", ann, want)
	}
	// Plan Type B: W 0.55, life formula: 3% + 0.55 × 1.8% = 3.99%, 4.00%.
	if iC, _ := planARates(t, planAPolicy(15, false, false)); iC != planAQuarter(550, 550, 480, true) {
		t.Errorf("Plan Type B surrender rate %v, want %v", iC, planAQuarter(550, 550, 480, true))
	}
}
