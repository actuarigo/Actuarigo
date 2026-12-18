package assumptions

import (
	"strings"
	"testing"
)

// The UL review keys (SPEC_3a), set to their non-default values, load and
// resolve for a policy.
func TestLoadUniversalLifeReviewKeys(t *testing.T) {
	ul := strings.Replace(universalLifeYAML, "  nar_on: start_of_month\n", "  nar_on: After_Premium_And_Charges\n  pct_of_av_on: after_premium_and_coi\n", 1)
	ul = strings.Replace(ul, "    table: coi.csv\n", "    table: coi.csv\n    rate_basis: monthly_per_1000\n", 1)
	ul = strings.Replace(ul, "  corridor: gpt\n", "  corridor: gpt\n  lapse_trigger: net_cash_value\n  grace_period_months: 2\n  surrender_charge_grading: monthly\n", 1)
	ul = strings.Replace(ul, "    pct_of_av_annual: 0.0025\n", "    pct_of_av_annual: 0.0025\n    per_1000_on: greater_of\n", 1)
	ul = strings.Replace(ul, "    premium_load_by_policy_year: [0.06, 0.04]\n",
		"    premium_load_up_to_target_by_policy_year: [0.1125]\n    premium_load_excess_by_policy_year: [0.0725]\n    per_premium_charge: 3\n", 1)
	b, err := LoadBasis(writeULBasis(t, ul))
	if err != nil {
		t.Fatal(err)
	}
	u := b.UniversalLife
	if u.NAROn != NAROnAfterPremiumAndCharges || u.PctOfAVOn != PctOfAVOnAfterPremiumAndCOI || !u.HasLoadSplit || u.COIRateBasis != COIMonthlyPer1000 {
		t.Fatalf("nar_on %q, pct_of_av_on %q, load split %v, COI rate basis %q", u.NAROn, u.PctOfAVOn, u.HasLoadSplit, u.COIRateBasis)
	}
	if u.LapseTrigger != LapseOnNetCashValue || valueOf(u.GracePeriodMonths) != 2 || u.SurrenderChargeGrading != SCGradingMonthly || u.Per1000On != Per1000OnGreaterOf {
		t.Fatalf("lapse_trigger %q, grace_period_months %v, surrender_charge_grading %q, per_1000_on %q", u.LapseTrigger, valueOf(u.GracePeriodMonths), u.SurrenderChargeGrading, u.Per1000On)
	}
	pu, err := u.For(Policy{IssueAge: 35})
	if err != nil {
		t.Fatal(err)
	}
	if pu.PremiumLoadUpToTarget[0] != 0.1125 || pu.PremiumLoadExcess[0] != 0.0725 || pu.PerPremiumCharge != 3 || len(pu.PremiumLoad) != 0 {
		t.Fatalf("resolved %v %v %v %v", pu.PremiumLoadUpToTarget, pu.PremiumLoadExcess, pu.PerPremiumCharge, pu.PremiumLoad)
	}

	// Left out, each takes today's behavior.
	b, err = LoadBasis(writeULBasis(t, universalLifeYAML))
	if err != nil {
		t.Fatal(err)
	}
	if u := b.UniversalLife; u.NAROn != NAROnStartOfMonth || u.PctOfAVOn != PctOfAVOnStartOfMonth || u.HasLoadSplit || u.COIRateBasis != COIAnnualDividedBy12 {
		t.Fatalf("defaults: nar_on %q, pct_of_av_on %q, load split %v, COI rate basis %q", u.NAROn, u.PctOfAVOn, u.HasLoadSplit, u.COIRateBasis)
	} else if u.LapseTrigger != LapseOnAccountValue || valueOf(u.GracePeriodMonths) != 0 || u.SurrenderChargeGrading != SCGradingAnnual || u.Per1000On != Per1000OnCurrentFace {
		t.Fatalf("defaults: lapse_trigger %q, grace_period_months %v, surrender_charge_grading %q, per_1000_on %q", u.LapseTrigger, valueOf(u.GracePeriodMonths), u.SurrenderChargeGrading, u.Per1000On)
	}
}

func TestLoadUniversalLifeReviewKeysRejected(t *testing.T) {
	ul := universalLifeYAML
	split := "    premium_load_up_to_target_by_policy_year: [0.1]\n    premium_load_excess_by_policy_year: [0.05]\n"
	for name, c := range map[string]struct{ body, want string }{
		"nar_on":       {strings.Replace(ul, "  nar_on: start_of_month\n", "  nar_on: end_of_month\n", 1), `universal_life.nar_on "end_of_month" must be start_of_month, after_premium or after_premium_and_charges`},
		"pct_of_av_on": {strings.Replace(ul, "  corridor: gpt\n", "  corridor: gpt\n  pct_of_av_on: after_premium_and_charges\n", 1), `universal_life.pct_of_av_on "after_premium_and_charges" must be`},
		"rate basis":   {strings.Replace(ul, "    table: coi.csv\n", "    table: coi.csv\n    rate_basis: daily\n", 1), `universal_life.coi.rate_basis "daily" must be annual_divided_by_12, monthly_per_1000 or annual_constant_force`},
		"trigger":      {strings.Replace(ul, "  corridor: gpt\n", "  corridor: gpt\n  lapse_trigger: cash_value\n", 1), `universal_life.lapse_trigger "cash_value" must be account_value or net_cash_value`},
		"grace":        {strings.Replace(ul, "  corridor: gpt\n", "  corridor: gpt\n  grace_period_months: -1\n", 1), "universal_life.grace_period_months = -1 must not be negative"},
		"per 1000 on":  {strings.Replace(ul, "    pct_of_av_annual: 0.0025\n", "    pct_of_av_annual: 0.0025\n    per_1000_on: face\n", 1), `universal_life.charges.per_1000_on "face" must be current_face, initial_face or greater_of`},
		"grading":      {strings.Replace(ul, "  corridor: gpt\n", "  corridor: gpt\n  surrender_charge_grading: daily\n", 1), `universal_life.surrender_charge_grading "daily" must be annual or monthly`},
		"split alone":  {strings.Replace(ul, "    policy_fee_monthly: 10\n", "    premium_load_excess_by_policy_year: [0.05]\n    policy_fee_monthly: 10\n", 1), "give premium_load_by_policy_year or the load split at target"},
		"split and load": {strings.Replace(ul, "    policy_fee_monthly: 10\n", split+"    policy_fee_monthly: 10\n", 1),
			"give premium_load_by_policy_year or the load split at target"},
		"split rate": {strings.Replace(strings.Replace(ul, "    premium_load_by_policy_year: [0.06, 0.04]\n", "", 1), "    policy_fee_monthly: 10\n", strings.Replace(split, "[0.1]", "[1.5]", 1)+"    policy_fee_monthly: 10\n", 1),
			"premium_load_up_to_target_by_policy_year[0] = 1.5 is outside [0, 1]"},
		"per premium": {strings.Replace(ul, "    policy_fee_monthly: 10\n", "    per_premium_charge: -3\n    policy_fee_monthly: 10\n", 1),
			"charges.per_premium_charge = -3 must not be negative"},
	} {
		if _, err := LoadBasis(writeULBasis(t, c.body)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want %q", name, err, c.want)
		}
	}
	// The split with an empty single load (as the form writes it) loads.
	body := strings.Replace(ul, "[0.06, 0.04]", "[]", 1)
	body = strings.Replace(body, "    policy_fee_monthly: 10\n", split+"    policy_fee_monthly: 10\n", 1)
	if _, err := LoadBasis(writeULBasis(t, body)); err != nil {
		t.Fatalf("split with premium_load_by_policy_year: []: %v", err)
	}
}
