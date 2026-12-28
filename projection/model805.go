package projection

// Model 805's checks and outputs on a deferred annuity's guaranteed minimum
// cash value (GuaranteedMinimum, cashvalue.go), each from its key under
// minimum_cash_value (assumptions/model805.go):
//
//   - present_value_test (Section 6, an FDA's): the minimum cash value at
//     each anniversary t before the maturity n is the greater of the minimum
//     nonforfeiture amount and the present value of the guaranteed maturity
//     value at the contract's accumulation rate g (the fixed account's
//     crediting floor) plus at most max_rate_over_contract:
//
//     minimum(t) = max(MNA(t), P × (1 + g)^n ÷ (1 + g + δ)^(n − t))
//
//     It is a check, not a change to the contract's values: the contract's
//     guaranteed cash value, P × (1 + g)^t × (1 − SC(t + 1) × (1 − free)),
//     below it at some anniversary is a run-log warning naming the record
//     and the policy month (Summary.Section6Shortfall).
//     MNA(t) is the minimum from the single premium P at issue, with no
//     withdrawals, at the start of policy month 12t.
//   - maturity_income (Sections 5 and 8): the minimum annual paid-up income
//     at the deemed maturity, the minimum cash value then over a whole life
//     annual annuity-due on the contract's purchase basis (maturity_income's
//     mortality and rate): Summary.MaturityIncome, the policy summary's
//     maturity_paid_up_income. The minimum at the maturity is the one at the
//     valuation date carried forward with the premiums still due and no
//     withdrawals.
//
// Model805Section6Minimum is also the floor a CARVM reads (USL01_3d).

import (
	"fmt"
	"math"

	"github.com/actuarigo/actuarigo/assumptions"
)

// Model805Section6Minimum is the Section 6 minimum cash value t years from
// issue of a contract with maturity value maturityValue n years from issue:
// the greater of the minimum nonforfeiture amount mna and the maturity value
// discounted at rate over n − t years.
func Model805Section6Minimum(mna, maturityValue, rate float64, n, t int) float64 {
	return math.Max(mna, maturityValue/math.Pow(1+rate, float64(n-t)))
}

// minimumOf is the policy's terms' guaranteed minimum cash value.
func minimumOf(terms *assumptions.PolicyContractTerms) GuaranteedMinimum {
	m := &terms.MinimumCashValue
	return GuaranteedMinimum{Label: fdaMinimum, PremiumPct: m.PremiumPct, Rate: m.Rate, AnnualFee: m.AnnualFee,
		Model805: m.Model805, RedeterminedEvery: m.RedeterminedEvery, FeeTiming: m.FeeTiming, PremiumTaxPct: m.PremiumTaxPct}
}

// forward steps v, the minimum at the start of policy month from, to the
// start of policy month to, with premium(m) per policy in month m and no
// withdrawals.
func (s *gmcvStep) forward(v float64, from, to int, premium func(int) float64) float64 {
	for m := from; m < to; m++ {
		_, v = s.close(s.open(v, premium(m), m), m)
	}
	return v
}

// model805Results fills the summary's Section 6 check and maturity income
// for contract c on terms (the policy's), at timing tau.
func model805Results(c *CashValueContract, pb *assumptions.PolicyBasis, terms *assumptions.PolicyContractTerms, tau float64, sum *Summary) error {
	mp := &c.ModelPoint
	g := minimumOf(terms)
	m := &terms.MinimumCashValue
	if t := m.PresentValueTest; t != nil && pb.AccountValue != nil {
		var s gmcvStep
		if err := g.initStep(&s, tau, mp); err != nil {
			return err
		}
		av := pb.AccountValue
		free := av.FreeWithdrawal
		if terms.FreeWithdrawalPartialOnly {
			free = 0
		}
		if t.MaturityYears == 0 { // none given
			deemed := *t
			deemed.MaturityYears = assumptions.DeemedMaturityYears(mp.IssueAge)
			t = &deemed
		}
		if month, short := section6Shortfall(&s, section6Premium(mp), g.PremiumPct-g.PremiumTaxPct, av.Crediting.Floor, t, av.SurrenderCharge, free); short {
			sum.Section6Shortfall, sum.Section6Month = mp.PolicyCount, month
		}
	}
	if mi := m.MaturityIncome; mi != nil {
		n := mi.MaturityYears
		if n == 0 {
			n = assumptions.DeemedMaturityYears(mp.IssueAge)
		}
		if 12*n <= mp.DurationMonths { // matured before the valuation date
			return nil
		}
		var s gmcvStep
		if err := g.initStep(&s, tau, mp); err != nil {
			return err
		}
		opening, err := g.startValue(&s, c) // at τ, as the projection steps it
		if err != nil {
			return err
		}
		v := s.forward(opening, mp.DurationMonths, 12*n, func(pm int) float64 {
			if pm < mp.PaidMonths { // paid before the start: in the opening value
				return 0
			}
			return mp.PremiumAt(pm, 0)
		})
		a, err := mi.AnnuityDue(mp.IssueAge+n, mp.Sex)
		if err != nil {
			return fmt.Errorf("%s: minimum_cash_value.maturity_income: %w", mp.ID, err)
		}
		if a > 0 {
			sum.MaturityIncome, sum.HasMaturityIncome = v/a, true
		}
	}
	return nil
}

// section6Premium is a single premium contract's premium per policy: its
// modal premium, else the premiums paid before the valuation date.
func section6Premium(mp *ModelPoint) float64 {
	if mp.ModalPremium > 0 {
		return mp.ModalPremium
	}
	return mp.PremiumsPaidBefore()
}

// section6Shortfall reports the first policy month (12t) at which the
// guaranteed cash value schedule of single premium p, accumulated at the
// guaranteed rate g and less the surrender charge sc (free of it on the
// share free), falls below the Section 6 minimum of test; s steps the
// minimum nonforfeiture amount, which takes pct of the premium.
func section6Shortfall(s *gmcvStep, p, pct, g float64, test *assumptions.Model805PVTest, sc assumptions.EndingVector, free float64) (month int, short bool) {
	n := test.MaturityYears
	mv := p * math.Pow(1+g, float64(n))
	mna := pct * p
	for t := 0; t < n; t++ {
		if t > 0 {
			mna = s.forward(mna, 12*(t-1), 12*t, func(int) float64 { return 0 })
		}
		min := Model805Section6Minimum(mna, mv, g+test.MaxRateOverContract, n, t)
		csv := p * math.Pow(1+g, float64(t)) * (1 - sc.At(t+1)*(1-free))
		if csv < min-1e-9*math.Max(1, min) {
			return 12 * t, true
		}
	}
	return 0, false
}
