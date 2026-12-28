package assumptions

import (
	"fmt"
	"strings"
	"testing"
)

// A post-level term policy fee left blank in a rule is the fee left out,
// for that rule's policies: the level premium's is the ART policy fee, the
// guaranteed maximum's is 0.
func TestBlankPostLevelFees(t *testing.T) {
	fees := func(key, value string) (level, guaranteed float64) {
		t.Helper()
		plt := pltYAML
		for _, k := range []string{"art_policy_fee_annual", "level_policy_fee_annual", "guaranteed_art_policy_fee_annual", "guaranteed_art_premium_per_1000"} {
			if strings.Contains(plt, "\n  "+k+":") {
				t.Fatalf("the fixture gives %s now", k)
			}
		}
		plt = strings.Replace(plt, "post_level_term:\n", "post_level_term:\n  art_policy_fee_annual: 65\n  guaranteed_art_premium_per_1000: {start_age: 40, rates: [1]}\n"+
			fmt.Sprintf("  %s: %s\n", key, value), 1)
		b, err := LoadBasis(writeBasis(t, validYAML+plt))
		if err != nil {
			t.Fatal(err)
		}
		out, _, err := b.PostLevelTerm.For(Policy{Sex: Female, IssueAge: 40})
		if err != nil {
			t.Fatal(err)
		}
		return out.LevelFee, out.GuaranteedFee
	}
	for key, want := range map[string][2]float64{"level_policy_fee_annual": {65, 0}, "guaranteed_art_policy_fee_annual": {65, 0}} {
		for _, value := range []string{"~", "[{sex: male, value: 60}, {value: ~}]"} {
			if level, guaranteed := fees(key, value); level != want[0] || guaranteed != want[1] {
				t.Errorf("%s: %s: level fee %v, guaranteed %v, want %v", key, value, level, guaranteed, want)
			}
		}
		if level, guaranteed := fees(key, "[{sex: male, value: 60}, {value: 20}]"); level+guaranteed == want[0]+want[1] {
			t.Errorf("%s: a typed fee changes nothing", key)
		}
	}
}
