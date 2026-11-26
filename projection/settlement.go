package projection

import (
	"fmt"

	"github.com/actuarigo/actuarigo/assumptions"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// checkSettlementTerms validates the independent benefit stream's inputs.
// It does not combine records sharing a policy number.
func (mp *ModelPoint) checkSettlementTerms() error {
	a := &mp.Annuity
	if a.RatedYears < 0 || a.RatedYears > maxIssueAge-mp.IssueAge {
		return fieldErr(fmt.Errorf("%s: rated_years must be between 0 and %d (true issue_age plus rated_years must not exceed %d)", mp.ID, max(0, maxIssueAge-mp.IssueAge), maxIssueAge), "rated_years", "issue_age")
	}
	if a.DeferralGiven {
		if a.DeferralMonths < 0 || a.DeferralMonths > yamlx.MaxMonths {
			return fieldErr(fmt.Errorf("%s: deferral_months must be between 0 and %d", mp.ID, yamlx.MaxMonths), "deferral_months")
		}
		if !a.FirstPaymentDate.IsZero() {
			return fieldErr(fmt.Errorf("%s: give deferral_months or first_payment_date, not both", mp.ID), "deferral_months", "first_payment_date")
		}
	}
	if a.BenefitType == BenefitAnnuity {
		return nil
	}
	if a.BenefitType != BenefitLumpSum {
		return fieldErr(yamlx.ChoiceError(mp.ID+": benefit_type", string(a.BenefitType), annuityBenefitTypes...), "benefit_type")
	}
	if a.Form != AnnuityCertain && a.Form != AnnuityLife {
		return fieldErr(fmt.Errorf("%s: a lump_sum benefit needs annuity_form certain (guaranteed) or life (life-contingent)", mp.ID), "benefit_type", "annuity_form")
	}
	if a.CertainYears != 0 || a.TemporaryYears != 0 {
		return fieldErr(fmt.Errorf("%s: a lump_sum benefit takes no certain_years or temporary_years: it pays once", mp.ID), "benefit_type", "certain_years", "temporary_years")
	}
	if a.HasLumpSums() || a.Refund != RefundNone || a.DeferralDeathBenefit != DeferralNone || a.COLARate != 0 || a.PaymentBasis != PaymentOriginal {
		return fieldErr(fmt.Errorf("%s: a lump_sum benefit takes no additional lump_sums, refund, deferral death benefit, COLA or current payment basis", mp.ID), "benefit_type", "lump_sums", "refund_type", "deferral_death_benefit", "cola_rate", "payment_basis")
	}
	return nil
}

// checkRatedMortality prevents the table's permissive lookup from clamping
// a rated issue age to an unrelated select row.
func (mp *ModelPoint) checkRatedMortality(m *assumptions.ExperienceMortality) error {
	if err := m.CheckRatedIssueAge(mp.IssueAge, mp.Annuity.RatedYears); err != nil {
		return fieldErr(fmt.Errorf("%s: rated_years: %w", mp.ID, err), "rated_years", "issue_age")
	}
	return nil
}
