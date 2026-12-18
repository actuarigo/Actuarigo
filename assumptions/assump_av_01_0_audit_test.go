//go:build audit

package assumptions

import (
	"strings"
	"testing"
)

// assump-av-01: a free_withdrawal read from the in-force file is not
// checked against [0, 1], while a rule value is (TestLoadFreeWithdrawalByPlan).
func TestAuditFreeWithdrawalFromInforceUnchecked(t *testing.T) {
	contract := strings.Replace(accountValueYAML, "  surrender_charge_by_policy_year:\n    - {plan: SP5, value: [0.06, 0.05]}\n    - {value: [0.07]}\n",
		"  contract:\n    free_withdrawal: {from_inforce: free_wd, default: 0.10}\n    surrender_charge_by_policy_year: [0.07]\n", 1)
	b, err := LoadBasis(writeBasis(t, validYAML+contract))
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	// Control: a COI-like checked number read per record does fail; here the
	// record gives 5 (5% written as a percent).
	pb, err := b.For(Policy{Sex: Male, IssueAge: 60, PlanCode: "SP7", Attrs: map[string]string{"free_wd": "5"}})
	if err == nil {
		t.Errorf("free_withdrawal 5 from the in-force file accepted: resolved %v (want an error: outside [0, 1])", pb.AccountValue.FreeWithdrawal)
	}
	pb, err = b.For(Policy{Sex: Male, IssueAge: 60, PlanCode: "SP7", Attrs: map[string]string{"free_wd": "-0.5"}})
	if err == nil {
		t.Errorf("free_withdrawal -0.5 from the in-force file accepted: resolved %v", pb.AccountValue.FreeWithdrawal)
	}
}

// assump-av-02 (a): a participation rate read from the in-force file with a
// spread, and no spread_applies: the loader's check reads only the file's
// values, so the order is silently after_participation.
func TestAuditSpreadAppliesFromInforce(t *testing.T) {
	text := renewalFixture(t, "liability_assumptions_fia.yaml")
	s := `    - name: PART
      method: participation
      term_months: 12
      index: SP500
      participation: {from_inforce: part_rate, default: 1}
      spread: 0.02
      option_budget_pct_by_policy_year: [0.03]
`
	b, err := loadWithStrategy(t, text, s)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	pb, err := b.For(Policy{Sex: Female, IssueAge: 60, Attrs: map[string]string{"part_rate": "0.8"}})
	if err == nil {
		r, _ := pb.FixedIndexedAnnuity.Strategy("PART")
		t.Errorf("participation %v with spread %v and no spread_applies accepted (SpreadFirst %v, given %v); the same rates in the file are refused",
			r.Participation, r.Spread, r.SpreadFirst, r.SpreadOrderGiven)
	}
	// Control: the same rates written in the file are refused.
	_, err = loadWithStrategy(t, text, strings.Replace(s, "{from_inforce: part_rate, default: 1}", "0.8", 1))
	if err == nil || !strings.Contains(err.Error(), "spread_applies") {
		t.Errorf("control: %v", err)
	}
}

// assump-av-02 (b): a renewal solving the participation rate on a strategy
// with a spread (participation schedule 1) needs no spread_applies, though
// the solved rate is not 1.
func TestAuditSpreadAppliesRenewalSolve(t *testing.T) {
	text := renewalFixture(t, "liability_assumptions_fia.yaml")
	s := `    - name: RENEWP
      method: participation
      term_months: 12
      index: SP500
      participation: 1
      spread: 0.02
      option_budget_pct_by_policy_year: [0.03]
      renewal:
        solve: participation
        guaranteed: 0.10
        budget: specified
        pricing: {volatility: 0.17, risk_free: {tenor: 5y}}
`
	if _, err := loadWithStrategy(t, text, s); err == nil {
		t.Errorf("solve participation with a 2%% spread and no spread_applies loads; the solved participation is not 1, so the order matters")
	}
	s2 := `    - name: RENEWS
      method: spread
      term_months: 12
      index: SP500
      participation: 0.8
      spread: 0
      option_budget_pct_by_policy_year: [0.03]
      renewal:
        solve: spread
        guaranteed: 0.10
        budget: specified
        pricing: {volatility: 0.17, risk_free: {tenor: 5y}}
`
	if _, err := loadWithStrategy(t, text, s2); err == nil {
		t.Errorf("solve spread with participation 0.8 and no spread_applies loads; the solved spread is not 0, so the order matters")
	}
}
