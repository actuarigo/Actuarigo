package period

import "testing"

func TestRequirementBasis(t *testing.T) {
	for _, tc := range []struct{ text, want string }{{"ebs: missing sigma", "ebs"}, {"aoc/economic/ebs/bel/block=one: failed", "ebs"}, {"notebs: missing ebs input", ""}, {"shared/input: ebs is mentioned here", ""}, {"no basis, file ebs.yaml missing", ""}, {"ebs_other: missing", "ebs_other"}} {
		if got := RequirementBasis(tc.text, []string{"ebs", "ebs_other"}); got != tc.want {
			t.Fatalf("%q: %q want %q", tc.text, got, tc.want)
		}
	}
}
