package projection

import (
	"fmt"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// validateBenefits checks premium and benefit inputs.
func (mp *ModelPoint) validateBenefits() error {
	if mp.PremiumMode == "" {
		// Built in code with no premium details: treated as fully paid up,
		// with no ROP or grading.
		if mp.ModalPremium != 0 || mp.PayYears != 0 || mp.Traditional.ROP || mp.Traditional.Graded {
			return fieldErr(fmt.Errorf("%s: premium_mode is required when premiums, ROP or grading are set", mp.ID), "premium_mode")
		}
		return nil
	}
	// Each key is built only for its error (keyed).
	payYears := keyed(atLeastOne, mp.ID, "pay_years", mp.PayYears)
	premium := keyed(yamlx.NonNegative, mp.ID, "modal_premium", mp.ModalPremium)
	var ropYears error // only with rop on
	if mp.Traditional.ROP {
		ropYears = yamlx.Hint(keyed(atLeastOne, mp.ID, "rop_years", mp.Traditional.ROPYears), "rop is on")
	}
	ropInterest := keyed(yamlx.AboveMinusOne, mp.ID, "rop_interest", mp.Traditional.ROPInterest)
	switch {
	case mp.PremiumMode == Single && mp.PayYears != 1:
		return fieldErr(fmt.Errorf("%s: single premium requires pay_years = 1", mp.ID), "premium_mode", "pay_years")
	case payYears != nil:
		return fieldErr(payYears, "pay_years")
	case premium != nil:
		return fieldErr(premium, "modal_premium")
	case ropYears != nil:
		return fieldErr(ropYears, "rop_years", "rop")
	case !mp.Traditional.ROP && (mp.Traditional.ROPYears != 0 || mp.Traditional.ROPInterest != 0):
		return fieldErr(fmt.Errorf("%s: rop is off, so rop_years and rop_interest must be blank or 0", mp.ID), "rop", "rop_years", "rop_interest")
	case ropInterest != nil:
		return fieldErr(ropInterest, "rop_interest")
	case mp.Traditional.Graded && len(mp.Traditional.GradedPcts) == 0:
		return fieldErr(fmt.Errorf("%s: graded is on, so graded_pcts is required", mp.ID), "graded", "graded_pcts")
	case !mp.Traditional.Graded && len(mp.Traditional.GradedPcts) != 0:
		return fieldErr(fmt.Errorf("%s: graded is off, so graded_pcts must be blank", mp.ID), "graded", "graded_pcts")
	}
	if len(mp.Traditional.GradedPcts) == 0 {
		return nil
	}
	return fieldErr(yamlx.Units(mp.ID+": graded_pcts", mp.Traditional.GradedPcts), "graded_pcts")
}

// atLeastOne is yamlx.AtLeastInt with a minimum of 1.
func atLeastOne(key string, n int) error { return yamlx.AtLeastInt(key, n, 1) }
