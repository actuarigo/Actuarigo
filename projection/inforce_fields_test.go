package projection

import (
	"regexp"
	"strings"
	"testing"
	"unicode"
)

// Every field number names its catalog entry: the f* constants and
// inforceFields are in step. (This was a check of 18 of them in init(),
// which panicked.)
func TestInforceFieldNumbers(t *testing.T) {
	want := map[int]string{
		fID: "id", fPlan: "plan_code", fSex: "sex", fAge: "issue_age", fDate: "issue_date", fFace: "face",
		fGrowth: "face_growth", fCount: "policy_count", fMode: "premium_mode", fPay: "pay_years",
		fPrem: "modal_premium", fROP: "rop", fROPYears: "rop_years", fROPInt: "rop_interest", fGraded: "graded",
		fPcts: "graded_pcts", fCovYears: "coverage_years", fCovAge: "coverage_to_age", fClass: "uw_class",
		fSmoker: "smoker", fCohort: "cohort", fPLTAge: "plt_to_age", fAnnForm: "annuity_form",
		fAnnPay: "annuity_payment", fPaymentBasis: "payment_basis", fAnnFreq: "annuity_frequency", fCertYears: "certain_years",
		fTempYears: "temporary_years", fAV: "account_value", fMinCV: "minimum_cash_value",
		fCredRate: "credited_rate", fDBOption: "db_option",
		fTargetPrem: "target_premium", fSCFace: "surrender_charge_face", fInitialFace: "initial_face", fJointSex: "joint_sex",
		fJointAge: "joint_issue_age", fSurvivorPct: "survivor_pct", fReduceOn: "reduce_on",
		fAnnStatus: "annuitant_status", fPayTiming: "payment_timing", fFirstPay: "first_payment_date",
		fCOLARate: "cola_rate", fCOLAType: "cola_type", fRefund: "refund_type",
		fDeferralDB: "deferral_death_benefit", fPaidToDate: "payments_to_date", fTreaty: "treaty",
		fStrategies: "strategies", fStratValues: "strategy_values", fStratRates: "strategy_current_rates",
		fTermElapsed: "term_months_elapsed", fStratToDate: "strategy_term_returns_to_date",
		fDivOption: "dividend_option", fPUAFace: "pua_face", fDivAcc: "dividend_accumulations",
		fPremCredit: "premium_credit", fSGStatus: "sg_status", fShadowValues: "shadow_account_value",
		fSGPaid: "sg_premiums_paid", fSGDue: "sg_minimum_due", fSGSpecified: "sg_specified_premium",
		fSGDeficit: "sg_deficit", fPremPattern: "premium_pattern", fStratAlloc: "strategy_premium_allocation",
		fGLWBBase: "glwb_benefit_base", fGLWBStarted: "glwb_withdrawals_started", fGLWBStartAge: "glwb_start_age", fGLWBRider: "glwb_rider",
		fGuaranteedFund: "guaranteed_fund", fIncreasedFace: "increased_face", fRiders: "riders", fRiderAmounts: "rider_amounts",
		fRiderLifeSex: "rider_life_sex", fRiderLifeAge: "rider_life_issue_age",
		fPremSchedule: "modal_premium_by_policy_year", fLoanBalance: "loan_balance", fLoanRate: "loan_rate",
		fCommissionPaid: "commission_paid", fROPPaidOn: "rop_paid_on", fROPPct: "rop_pct",
		fPremiumsPaid: "premiums_paid", fFaceChangeYear: "face_change_policy_year", fFaceBeforeChange: "face_before_change",
		fImpairment: "impairment_basis", fUnderwrittenLE: "underwritten_life_expectancy", fMedicalLEReduction: "medical_le_reduction",
		fBenefitType: "benefit_type", fDeferralMonths: "deferral_months", fRatedYears: "rated_years",
		fLumpSums:  "lump_sums",
		fBlock:     "block",
		fETIAmount: "eti_amount", fETIExpiry: "eti_expiry_month", fETIEndowment: "eti_endowment", fPremCreditHeld: "premium_credit_held",
		fGLWBRollUpYears: "glwb_roll_up_years", fLoanCollateral: "loan_collateral", fSGLost: "sg_lost_guarantees", fSGFailed: "sg_failed_last_test",
		fGraceMonths: "grace_months_in_default", fGraceFees: "grace_arrears_fees", fGraceCOI: "grace_arrears_coi",
		fGLWBAmount: "glwb_guaranteed_amount", fGLWBUtilized: "glwb_utilization_reached", fGLWBRollUpBase: "glwb_roll_up_base", fPremiumFace: "premium_face",
		fAvgSum: "strategy_average_sum", fAvgMonths: "strategy_average_months", fAvgStart: "strategy_average_start",
		fGLWBWPolicies: "glwb_withdrawing_policies", fGLWBWValues: "glwb_withdrawing_values", fGLWBWBase: "glwb_withdrawing_base",
		fGLWBWAmount: "glwb_withdrawing_amount", fGLWBWRollUpBase: "glwb_withdrawing_roll_up_base", fGLWBWMinimum: "glwb_withdrawing_minimum_cash_value",
	}
	if len(want) != nFields || len(inforceFields) != nFields {
		t.Fatalf("%d field numbers listed here, %d constants, %d catalog entries: list every f* constant", len(want), nFields, len(inforceFields))
	}
	for num, name := range want {
		if f := inforceFields[num]; f.name != name || f.num != num {
			t.Errorf("field number %d is %q (num %d) in inforceFields, want %q", num, f.name, f.num, name)
		}
	}
}

// Every field the aliases name is a catalog field.
func TestInforceAliasesNameFields(t *testing.T) {
	for _, m := range []map[string][]string{inforceAliases, inforceFallbacks} {
		for name := range m {
			if inforceCatalog.Field(name) < 0 {
				t.Errorf("aliases for %q, not a catalog field", name)
			}
		}
	}
}

// No header suggests two fields: every alias is written as the wizard
// compares headers (upper case, letters and digits), and no alias is
// another field's name, alias or fallback, so a column's suggestion is never
// ambiguous. The one exception is two catalog fields that are one
// product field (layoutProductField): a graded schedule column gives both
// graded (filled in: Y) and graded_pcts.
func TestInforceAliasesUnambiguous(t *testing.T) {
	norm := func(s string) string {
		return strings.Map(func(r rune) rune {
			if r >= 'a' && r <= 'z' {
				return r - 'a' + 'A'
			}
			if r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
				return r
			}
			return -1
		}, s)
	}
	oneField := func(a, b string) bool {
		for _, p := range ProductTypes {
			if layoutProductField(a, p) == layoutProductField(b, p) {
				return true
			}
		}
		return false
	}
	owner := map[string]string{}
	claim := func(h, field string) {
		if o, ok := owner[h]; ok && !oneField(o, field) {
			t.Errorf("header %s suggests both %s and %s", h, o, field)
		}
		owner[h] = field
	}
	for _, f := range inforceFields {
		claim(norm(f.name), f.name)
	}
	for field, as := range inforceAliases {
		for _, a := range as {
			if norm(a) != a {
				t.Errorf("%s: alias %q is not normalized (want %q)", field, a, norm(a))
			}
			claim(a, field)
		}
	}
	for field, as := range inforceFallbacks {
		for _, a := range as {
			if norm(a) != a {
				t.Errorf("%s: fallback %q is not normalized (want %q)", field, a, norm(a))
			}
			claim(a, field)
		}
	}
}

// Every in-force field has a label, unique in the catalog: the wizard
// and the File formats page show it as the field's name.
func TestInforceFieldsHaveLabels(t *testing.T) {
	seen := map[string]string{}
	for _, f := range Catalog() {
		switch {
		case f.Label == "":
			t.Errorf("%s has no label", f.Name)
		case seen[f.Label] != "":
			t.Errorf("%s and %s are both labeled %q", seen[f.Label], f.Name, f.Label)
		}
		seen[f.Label] = f.Name
	}
}

// The in-force help is written to the GUI writing standard: what to enter
// first, 30 words at most, no product tag or engine id, no other field's
// key, and "Blank: …" as its last sentence.
func TestInforceHelpWriting(t *testing.T) {
	bad := regexp.MustCompile(`(?i)\b(fda|fia|spia|ul|iul|iswl)\b|the basis|the engine|after any values map|blank =|not yet supported`)
	key := regexp.MustCompile(`\b[a-z0-9]+(_[a-z0-9]+)+\b`)
	for _, f := range Catalog() {
		h := f.Help
		if n := len(strings.Fields(h)); n > 30 {
			t.Errorf("%s: help is %d words, over 30: %q", f.Name, n, h)
		}
		if m := bad.FindString(h); m != "" {
			t.Errorf("%s: help says %q: %q", f.Name, m, h)
		}
		for _, k := range key.FindAllString(h, -1) {
			if k != f.Name {
				t.Errorf("%s: help names the key %s: %q", f.Name, k, h)
			}
		}
		if h == "" || !unicode.IsUpper([]rune(h)[0]) || !strings.HasSuffix(h, ".") {
			t.Errorf("%s: help does not start with a capital and end with a full stop: %q", f.Name, h)
		}
		if _, rest, ok := strings.Cut(h, "Blank: "); ok && strings.Contains(rest, ". ") {
			t.Errorf("%s: \"Blank: …\" is not the last sentence: %q", f.Name, h)
		}
	}
}
