package projection

// A GLWB rider on one contract's guarantees, for a reserve basis that values
// them (the us_stat CARVM income streams, reserves/us_stat_carvm_glwb.go):
// the projection's own rider rules (glwbBase, glwb.go: the opening state,
// an anniversary's roll-up and ratchet, the start of lifetime withdrawals,
// excess withdrawals, the fee) on a contract that is withdrawing or is not,
// never an expected-value mix of the two. Nothing here changes the
// projection.

import (
	"fmt"

	"github.com/actuarigo/actuarigo/assumptions"
)

// GLWBGuarantee is a GLWB rider on one contract (per policy), from the
// record's values at the valuation date. It is a value: copy it to branch a
// stream.
type GLWBGuarantee struct {
	g             *assumptions.PolicyGLWB
	st            glwbBase
	issueAge      int
	paid          int // the record's PaidMonths: an anniversary in a month before it is in the record
	feeUntil      int
	yearGrowth    float64 // credited growth already earned in the current policy year
	exhausted     bool
	anniversaries int // the roll-up anniversaries counted from the valuation date
}

// NewGLWBGuarantee is the rider of record mp (its policy pol) on contract
// terms (the policy's resolved rider g, or the design the record's
// glwb_rider names from terms' list; key names the contract block), at the
// valuation date; nil for no rider. A valuation of a mixed
// cell supplies each share as its own contract.
func NewGLWBGuarantee(mp *ModelPoint, pol assumptions.Policy, g *assumptions.PolicyGLWB, terms *assumptions.ContractTerms, key string) (*GLWBGuarantee, error) {
	t := mp.AccountValue.GLWB
	if len(terms.GLWBDesigns) > 0 {
		d, err := glwbDesign(mp, terms, key)
		if d == nil || err != nil {
			return nil, err
		}
		if g, err = d.For(pol); err != nil {
			return nil, fmt.Errorf("%s: %s.contract.glwb %s: %w", mp.ID, key, d.Name, err)
		}
	}
	if g == nil {
		return nil, nil
	}
	base0 := mp.AccountValue.Value
	if t.BenefitBase != nil {
		base0 = *t.BenefitBase
	}
	startAge := mp.IssueAge + mp.DurationMonths/12
	if t.StartAge != nil {
		startAge = *t.StartAge
	}
	if err := checkRollUpYears(mp, g); err != nil {
		return nil, err
	}
	r := &GLWBGuarantee{g: g, issueAge: mp.IssueAge, paid: mp.PaidMonths, feeUntil: glwbFeeUntil(g), anniversaries: t.RollUpYears}
	r.st.open(g, base0, mp.PaidMonths, t.RollUpBase, t.WithdrawalsStarted, startAge, mp.IssueAge, t.GuaranteedAmount)
	return r, nil
}

// Terms are the rider's terms.
func (r *GLWBGuarantee) Terms() *assumptions.PolicyGLWB { return r.g }

// Anniversary takes the rider through the start of policy month dur when it
// is a policy anniversary the rider steps at (after the record's own): the
// roll-up (credited the policy year's credited rate, at least 0) and the
// ratchet to the account value av then. It reports whether dur was one.
func (r *GLWBGuarantee) Anniversary(dur int, credited, av float64) bool {
	if dur%12 != 0 || dur == 0 || dur < r.paid {
		return false
	}
	r.anniversaries++
	years := dur / 12
	if r.g.RollUp.From == assumptions.RollUpFromValuation {
		years = r.anniversaries
	}
	if r.exhausted {
		r.st.rollUp(r.g, years, 0)
	} else {
		if av > 0 && r.g.RollUp.Type == assumptions.RollUpCreditedInterest {
			if r.yearGrowth > 0 {
				credited = r.yearGrowth*(1+credited) - 1
			}
			credited = max(0, credited)
		}
		r.st.anniversary(r.g, years, credited, av)
	}
	r.yearGrowth = 0
	return true
}

// IncomeAvailable reports whether lifetime withdrawals may start in policy
// month dur (income_available).
func (r *GLWBGuarantee) IncomeAvailable(dur int) bool {
	return dur >= r.g.IncomeAfterYears*12 && r.issueAge+dur/12 >= r.g.IncomeMinAge
}

// Start starts lifetime withdrawals in policy month dur, after its
// anniversary: the amount locks at the withdrawal percentage at the
// attained age and years waited on the base. A contract already
// withdrawing is unchanged.
func (r *GLWBGuarantee) Start(dur int) {
	if r.st.u == 0 {
		r.st.startShare(r.g, 1, r.issueAge+dur/12, dur/12)
	}
}

// Withdrawing reports whether lifetime withdrawals have started.
func (r *GLWBGuarantee) Withdrawing() bool { return r.st.u > 0 }

// Base is the benefit base.
func (r *GLWBGuarantee) Base() float64 { return r.st.base() }

// Amount is the guaranteed annual amount (0 before withdrawals start).
func (r *GLWBGuarantee) Amount() float64 {
	if r.st.u > 0 {
		return r.st.a / r.st.u
	}
	return 0
}

// Excess reduces the base by a partial withdrawal beyond the guaranteed
// amount (all of it before withdrawals start), from an account value av.
func (r *GLWBGuarantee) Excess(av, withdrawal float64) {
	r.st.excess(r.g, av, withdrawal, 0)
}

// Fee is the rider's fee in policy month dur on an account value av at the
// start of the month: none at a zero account value or past fee_years.
func (r *GLWBGuarantee) Fee(dur int, av float64) float64 {
	if !(av > 0) || dur >= r.feeUntil {
		return 0
	}
	return r.st.monthFee(r.g, dur, av)
}
