package assumptions

import (
	"strings"
	"testing"
)

// ReadSecondaryGuarantee reads one guarantee through the loader's checks:
// a shadow account's tables relative to the folder given, a tenor not
// checked against scenarios, and a key of another kind an error.
func TestReadSecondaryGuarantee(t *testing.T) {
	const key = "universal_life.secondary_guarantees[0]"
	g, err := ReadSecondaryGuarantee([]byte(`{name: nlg, kind: shadow_account, to_age: 100, credited_rate_by_policy_year: {tenor: 5y, spread: 0.01}, coi: {table: ulsg_coi.csv, scalar: 1.0}}`), key, "../testdata")
	if err != nil {
		t.Fatal(err)
	}
	if g.Name != "nlg" || g.Kind != SGShadowAccount || g.ToAge != 100 || !g.HasCOITable {
		t.Errorf("the shadow account: %s %s %d", g.Name, g.Kind, g.ToAge)
	}
	_, err = ReadSecondaryGuarantee([]byte(`{name: m, kind: cumulative_premium, lifetime: true, minimum_premium_annual: 1000, policy_fee_monthly: 5}`), key, "../testdata")
	if err == nil || !strings.Contains(err.Error(), "policy_fee_monthly") {
		t.Errorf("a shadow key on a minimum premium guarantee: %v", err)
	}
}

// ReadGuarantees reads the list and the keys every guarantee shares; a
// deficit rate with charges waived is the loader's error.
func TestReadGuarantees(t *testing.T) {
	u, err := ReadGuarantees([]byte(`{secondary_guarantees: [{name: s, kind: specified_premium, lifetime: true}], test_frequency: annual, zero_av_charges: deficit, deficit_interest_rate: 0.03, scalar_while_guaranteed: 0.8}`), "../testdata")
	if err != nil {
		t.Fatal(err)
	}
	if len(u.SecondaryGuarantees) != 1 || u.SGTestFrequency != SGTestAnnual || u.ZeroAVCharges != SGDeficit || valueOf(u.DeficitInterestRate) != 0.03 {
		t.Errorf("read: %d guarantees, %s, %s, %v", len(u.SecondaryGuarantees), u.SGTestFrequency, u.ZeroAVCharges, valueOf(u.DeficitInterestRate))
	}
	if _, err := ReadGuarantees([]byte(`{secondary_guarantees: [{name: s, kind: specified_premium, lifetime: true}], deficit_interest_rate: 0.03}`), "../testdata"); err == nil {
		t.Error("a deficit rate with charges waived: no error")
	}
}
