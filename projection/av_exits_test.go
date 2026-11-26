package projection

import (
	"math"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// SPEC_41: account value exits and withdrawals.

// UL E2: maturity pays the account value net of the guarantee deficit, as a
// surrender's cash value is, never below 0, and the deficit repaid at
// maturity is in DeficitRepaid. The deficit grows at 0% and no premium is
// paid before maturity, so the same record without a deficit has the same
// account value: its maturity value less the deficit is what the record
// with one is paid. With a deficit above the account value, maturity pays 0
// and the account value repays what it can.
func TestULMaturityNetsDeficit(t *testing.T) {
	b := deficitBasis(t, assumptions.SGDeficit, 0, 0)
	b.UniversalLife.MaturityAge = assumptions.Flat(46.0)
	mp := ulPoint(6, 50000)
	mp.ModalPremium = 0
	base := projectUL(t, mp, b, 12)
	m := 5 // policy month 11, the last before the anniversary at 46
	if base.Flows.MaturityCount[m] <= 0 {
		t.Fatalf("test setup: no maturity in month %d", m+1)
	}
	gross := base.Flows.Maturities[m] / base.Flows.MaturityCount[m]
	for _, deficit := range []float64{30000, 80000} {
		mp.UniversalLife.SGDeficit = &deficit
		r := projectUL(t, mp, b, 12)
		f := &r.Flows
		if !near(f.MaturityCount[m], base.Flows.MaturityCount[m], 1e-12) {
			t.Fatalf("deficit %v: %v maturing, %v without a deficit", deficit, f.MaturityCount[m], base.Flows.MaturityCount[m])
		}
		paid, repaid := f.Maturities[m]/f.MaturityCount[m], math.Min(deficit, gross)
		if want := math.Max(gross-deficit, 0); math.Abs(paid-want) > 1e-6 {
			t.Fatalf("deficit %v: maturity pays %v per policy, want %v (account value %v less the deficit)", deficit, paid, want, gross)
		}
		if want := f.MaturityCount[m] * repaid; math.Abs(f.SG.DeficitRepaid[m]-want) > 1e-6*want {
			t.Fatalf("deficit %v: deficit repaid at maturity %v, want %v", deficit, f.SG.DeficitRepaid[m], want)
		}
		if want := f.MaturityCount[m] * repaid; math.Abs(f.AVDeficitRepaid[m]-want) > 1e-6*want {
			t.Fatalf("deficit %v: av_deficit_repaid %v, want %v", deficit, f.AVDeficitRepaid[m], want)
		}
		if f.MaturityAV[m] != f.Maturities[m] {
			t.Fatalf("deficit %v: account value released at maturity %v, paid %v", deficit, f.MaturityAV[m], f.Maturities[m])
		}
	}
}

// UL E8: a basis partial withdrawal takes at most the cash value at the
// start of the month. A new UL policy whose surrender charge takes its
// whole account value in years 1 and 2 withdraws nothing then, and 1% of
// its account value a month once the cash value covers it.
func TestPartialWithdrawalCappedAtCashValue(t *testing.T) {
	b := ulTestBasis(t, 0.002, 0.03)
	b.UniversalLife.PartialWithdrawal = assumptions.Flat([]float64{0.12})
	r := projectUL(t, ulPoint(0, 0), b, 120)
	f := &r.Flows
	zero, paid := 0, 0
	for m := range f.InForce {
		lives := f.InForce[m]
		cv, av := f.CashValueBOM[m], f.AccountValueBOM[m]/lives
		w := f.PartialWithdrawals[m] / lives
		want := math.Min(av*0.01, cv)
		if math.Abs(w-want) > 1e-9*math.Max(1, want) {
			t.Fatalf("month %d: withdrawal %v per policy, want %v (account value %v, cash value %v at the start of the month)", m+1, w, want, av, cv)
		}
		if cv == 0 && av > 0 {
			zero++
		}
		if w > 0 && w == av*0.01 {
			paid++
		}
	}
	if zero == 0 || paid == 0 {
		t.Fatalf("test setup: %d months capped at a zero cash value, %d withdrawing 1%%", zero, paid)
	}
}

// The cap is on the basis' withdrawal alone: a GLWB's withdrawals and its
// payments after exhaustion are not capped. On the flexible started FIA
// cell, with no minimum cash value and a surrender charge of the whole
// account value (a cash value of 0 throughout), a basis withdrawal of 12% a
// year withdraws nothing, and the cell projects exactly as with none: the
// rider withdraws, runs the account value out and pays its guaranteed
// amount in full.
func TestWithdrawalCapLeavesGLWB(t *testing.T) {
	cell := func(pw []float64) Result {
		b := fiaTestBasis(t, 0.01, 0.05, fixedStrategy("FIX", 0.03))
		b.FixedIndexedAnnuity.PremiumType = assumptions.FlexiblePremium
		b.FixedIndexedAnnuity.SurrenderCharge = assumptions.Flat([]float64{1, 1, 1, 1, 1, 1, 1, 1, 1, 1})
		b.FixedIndexedAnnuity.PartialWithdrawal = assumptions.Flat(pw)
		b.FixedIndexedAnnuity.GLWB = &assumptions.GLWB{Ratchet: assumptions.RatchetNone, Efficiency: 1, ExcessTreatment: assumptions.ExcessProRata,
			FeePct: 0.01, ByPolicyYear: true, UtilisationByPolicyYear: assumptions.Flat([]float64{0}),
			WithdrawalPct: assumptions.Flat([]assumptions.Step{{At: 0, Value: 0.06}})}
		mp := fiaPoint("FLEX", 60, []string{"FIX"}, []float64{20000})
		mp.PremiumMode, mp.PayYears, mp.ModalPremium = Annual, 20, 1000
		base := 200000.0
		mp.AccountValue.GLWB.BenefitBase, mp.AccountValue.GLWB.WithdrawalsStarted = &base, true
		return projectFIAPoint(t, b, mp, 120)
	}
	capped, none := cell([]float64{0.12}), cell(nil)
	f, g := &capped.Flows, capped.Flows.GLWB
	if g.ExhaustedMonth == 0 {
		t.Fatal("test setup: the account value never runs out")
	}
	for m := range f.InForce {
		for _, c := range []struct {
			name      string
			got, want float64
		}{
			{"partial withdrawals", f.PartialWithdrawals[m], none.Flows.PartialWithdrawals[m]},
			{"GLWB withdrawals", g.Withdrawals[m], none.Flows.GLWB.Withdrawals[m]},
			{"GLWB payments", g.Payments[m], none.Flows.GLWB.Payments[m]},
			{"account value", f.AccountValue[m], none.Flows.AccountValue[m]},
		} {
			if c.got != c.want {
				t.Fatalf("month %d: %s %v with a capped basis withdrawal, %v with none", m+1, c.name, c.got, c.want)
			}
		}
		if m >= g.ExhaustedMonth {
			if want := f.InForce[m] * g.GuaranteedAmount[m] / 12; math.Abs(g.Payments[m]-want) > 1e-9*want {
				t.Fatalf("month %d: GLWB payments %v, want the guaranteed amount %v", m+1, g.Payments[m], want)
			}
		}
	}
}

// FDA E5–E7: every exit of an FDA pays at least its guaranteed minimum cash
// value. Credited at 1%, with a minimum of 87.5% of the premium at 3%, the
// minimum overtakes the account value in year 7: a new contract's single
// premium of 1,000 is at τ of month m 1,000 × 1.01^(m/12) in the account
// and 875 × 1.03^(m/12) in the minimum. Deaths, annuitizations and the
// maturity at 70 (month 120) are paid the greater, the top-up over the
// account value is in mcv_top_up and in the roll-forward, and surrender
// charges are never negative.
func TestFDAExitsPayTheMinimum(t *testing.T) {
	b := fdaTestBasis(t, 0.01, 0.05, 0.01, []float64{0.07, 0.06, 0.05}, assumptions.AVMinimumCashValue{PremiumPct: 0.875, Rate: 0.03})
	b.AccountValue.AnnuitizationRate = assumptions.Flat(0.02)
	b.MaturityAge = assumptions.Flat(70.0)
	r, err := Project(fdaPoint(0, 0), b, Config{Product: ProductFDA, HorizonMonths: 130})
	if err != nil {
		t.Fatal(err)
	}
	f := r.Flows
	above := 0
	for m := 0; m < 120; m++ {
		av, minimum := 1000*math.Pow(1.01, float64(m)/12), 875*math.Pow(1.03, float64(m)/12)
		paid := math.Max(av, minimum)
		if minimum > av {
			above++
		}
		if !near(f.DeathBenefits[m], f.Deaths[m]*paid, 1e-9) || !near(f.DeathAV[m], f.DeathBenefits[m], 1e-9) {
			t.Fatalf("month %d: death benefits %v (released %v) for %v deaths, want each paid %v", m+1, f.DeathBenefits[m], f.DeathAV[m], f.Deaths[m], paid)
		}
		if !near(f.AnnuitizationAV[m], f.Annuitizations[m]*paid, 1e-9) {
			t.Fatalf("month %d: annuitization benefits %v for %v, want each paid %v", m+1, f.AnnuitizationAV[m], f.Annuitizations[m], paid)
		}
		if f.SurrenderCharges[m] < -1e-12 {
			t.Fatalf("month %d: surrender charges %v", m+1, f.SurrenderCharges[m])
		}
		top := (f.Deaths[m] + f.Annuitizations[m] + f.Lapses[m] + f.MaturityCount[m]) * math.Max(minimum-av, 0)
		if !near(f.MCVTopUp[m], top, 1e-9) {
			t.Fatalf("month %d: top-up %v, want %v", m+1, f.MCVTopUp[m], top)
		}
		bom := 0.0
		if m > 0 {
			bom = f.AccountValue[m-1]
		}
		if want := bom + f.AVPremiums[m] + f.InterestCredited[m] - f.PolicyFees[m] - f.AVPartialWithdrawals[m] + f.MCVTopUp[m] -
			f.DeathAV[m] - f.SurrenderAV[m] - f.MaturityAV[m] - f.AnnuitizationAV[m] - f.LapseAV[m]; !near(f.AccountValue[m], want, 1e-8) {
			t.Fatalf("month %d: account value %v, roll-forward %v", m+1, f.AccountValue[m], want)
		}
	}
	if above < 30 || f.Deaths[83] <= 0 {
		t.Fatalf("test setup: the minimum above the account value in %d months", above)
	}
	m := 119 // the last month before the anniversary at 70
	paid := 875 * math.Pow(1.03, float64(m)/12)
	if f.MaturityCount[m] <= 0 || !near(f.Maturities[m], f.MaturityCount[m]*paid, 1e-9) || !near(f.MaturityAV[m], f.Maturities[m], 1e-9) {
		t.Fatalf("maturity: %v paid %v (released %v), want each paid the minimum %v", f.MaturityCount[m], f.Maturities[m], f.MaturityAV[m], paid)
	}
	if f.InForce[m+1] != 0 {
		t.Fatalf("%v in force after maturity", f.InForce[m+1])
	}
}

// FDA E7: a contract whose account value is 0 while its minimum cash value
// is positive is paid the minimum and leaves, in month 1: a single premium
// of 1,000 paid two years before the valuation date rebuilds a minimum of
// 875 × 1.03^2, grown to τ.
func TestFDAZeroAccountValuePaysTheMinimum(t *testing.T) {
	b := fdaTestBasis(t, 0.01, 0.05, 0.01, nil, assumptions.AVMinimumCashValue{PremiumPct: 0.875, Rate: 0.03})
	mp := fdaPoint(24, 0)
	mp.PaidMonths = 1
	r, err := Project(mp, b, Config{Product: ProductFDA, HorizonMonths: 12})
	if err != nil {
		t.Fatal(err)
	}
	f := r.Flows
	minimum := 875 * math.Pow(1.03, 2+DefaultCashFlowTiming/12)
	gone := f.InForce[0] - f.Deaths[0]
	if !near(f.Lapses[0], gone, 1e-12) || f.InForce[1] != 0 {
		t.Fatalf("month 1: %v lapses of %v, %v in force after", f.Lapses[0], gone, f.InForce[1])
	}
	if !near(f.Surrenders[0], gone*minimum, 1e-9) || !near(f.MCVTopUp[0], f.InForce[0]*minimum, 1e-9) {
		t.Fatalf("month 1: surrenders %v, top-up %v, want %v paid %v each", f.Surrenders[0], f.MCVTopUp[0], gone, minimum)
	}
}

// A contract whose account value stays above its minimum is not touched:
// no top-up, death benefits the account value, the same cash flows as with
// no minimum at all but the cash value.
func TestFDAAboveTheMinimumUnchanged(t *testing.T) {
	sc := []float64{0.07, 0.06, 0.05}
	with := fdaTestBasis(t, 0.01, 0.05, 0.04, sc, assumptions.AVMinimumCashValue{PremiumPct: 0.875, Rate: 0.01})
	without := fdaTestBasis(t, 0.01, 0.05, 0.04, sc, assumptions.AVMinimumCashValue{})
	a, err := Project(fdaPoint(0, 0), with, Config{Product: ProductFDA, HorizonMonths: 240})
	if err != nil {
		t.Fatal(err)
	}
	n, err := Project(fdaPoint(0, 0), without, Config{Product: ProductFDA, HorizonMonths: 240})
	if err != nil {
		t.Fatal(err)
	}
	for m := range a.Flows.InForce {
		if a.Flows.MCVTopUp[m] != 0 || a.Flows.DeathBenefits[m] != n.Flows.DeathBenefits[m] || a.Flows.AnnuitizationAV[m] != n.Flows.AnnuitizationAV[m] ||
			a.Flows.AccountValue[m] != n.Flows.AccountValue[m] || a.Flows.DeathAV[m] != n.Flows.DeathAV[m] || a.Flows.SurrenderAV[m] != n.Flows.SurrenderAV[m] {
			t.Fatalf("month %d: top-up %v, death benefits %v against %v without a minimum", m+1, a.Flows.MCVTopUp[m], a.Flows.DeathBenefits[m], n.Flows.DeathBenefits[m])
		}
	}
}

// Decided 2026-10-25: an FIA's exits pay at least its minimum cash value
// too. A new contract's single premium of 1,000 in a fixed strategy at 0%
// stays 1,000; its minimum, 87.5% at 3%, is 875 × 1.03^(m/12) at τ of
// month m and overtakes it in year 5. Deaths are paid the greater, the
// top-up is in mcv_top_up, and surrender charges are never negative.
func TestFIAExitsPayTheMinimum(t *testing.T) {
	b := fiaTestBasis(t, 0.01, 0.05, fixedStrategy("FIX", 0))
	b.FixedIndexedAnnuity.MinimumCashValue = *assumptions.MinimumTerms(assumptions.AVMinimumCashValue{PremiumPct: 0.875, Rate: 0.03})
	r := projectFIAPoint(t, b, fiaPoint("N", 0, []string{"FIX"}, []float64{0}), 120)
	f := r.Flows
	above := 0
	for m := range f.InForce {
		minimum := 875 * math.Pow(1.03, float64(m)/12)
		if minimum > 1000 {
			above++
		}
		if !near(f.DeathBenefits[m], f.Deaths[m]*math.Max(1000, minimum), 1e-9) {
			t.Fatalf("month %d: death benefits %v for %v deaths, want each paid %v", m+1, f.DeathBenefits[m], f.Deaths[m], math.Max(1000, minimum))
		}
		if f.SurrenderCharges[m] < -1e-12 {
			t.Fatalf("month %d: surrender charges %v", m+1, f.SurrenderCharges[m])
		}
		if want := (f.Deaths[m] + f.Lapses[m]) * math.Max(minimum-1000, 0); !near(f.MCVTopUp[m], want, 1e-9) {
			t.Fatalf("month %d: top-up %v, want %v", m+1, f.MCVTopUp[m], want)
		}
	}
	if above < 12 {
		t.Fatalf("test setup: the minimum above the account value in %d months", above)
	}
}

// Decided 2026-10-25: the cap is the cash value net of the policy loan.
// A UL policy whose loan balance is most of its cash value withdraws at
// most what is left of the cash value after the balance, never below 0. A
// participating loan, so the loaned value stays in the account the
// withdrawal comes from (a standard loan's collateral cannot be withdrawn:
// the earning account runs out first).
func TestPartialWithdrawalCappedNetOfLoan(t *testing.T) {
	b := participating(withLoans(ulTestBasis(t, 0.002, 0.03), []float64{0.05}, 0.9, 0.06, ptr(0.04)))
	b.UniversalLife.PartialWithdrawal = assumptions.Flat([]float64{0.12})
	mp := ulPoint(120, 20000) // past the surrender charge
	mp.Loans.Balance = 19000
	r := projectUL(t, mp, b, 60)
	f, l := &r.Flows, r.Flows.Loans
	capped, net := 0, 0
	for m := range f.InForce {
		lives := f.InForce[m]
		cv, av, bal := f.CashValueBOM[m], f.AccountValueBOM[m]/lives, l.BalanceBOM[m]/lives
		w := f.PartialWithdrawals[m] / lives
		want := math.Min(av*0.01, math.Max(cv-bal, 0))
		if math.Abs(w-want) > 1e-6*math.Max(1, want) {
			t.Fatalf("month %d: withdrawal %v per policy, want %v (account value %v, cash value %v, loan %v)", m+1, w, want, av, cv, bal)
		}
		if want < av*0.01 {
			capped++
		}
		if av*0.01 < cv && want < av*0.01 {
			net++
		}
	}
	if capped == 0 || net == 0 {
		t.Fatalf("test setup: %d months capped, %d of them by the loan", capped, net)
	}
}
