package gui

import (
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// A save that sets a charge and its guaranteed maximum, for two charges
// (the premium load split at target: both currents and both maximums),
// writes the charges block and its guaranteed block once each: the field
// list alternates current and maximum, and a block opened twice would not
// load (walk finding 43). Each prefix (UL, IUL), every-product file and a
// file over a base.
func TestEmitChargesAndMaximumsOnce(t *testing.T) {
	for _, p := range []string{ulPrefix, iulPrefix} {
		up, ex := p+chargeOf(rowUpToTarget).Current, p+chargeOf(rowExcess).Current
		upMax, exMax := p+chargeOf(rowUpToTarget).Max, p+chargeOf(rowExcess).Max
		values := map[string]any{
			up: []any{map[string]any{"when": map[string]any{}, "value": []any{0.046}}}, ex: []any{map[string]any{"when": map[string]any{}, "value": []any{0.079}}},
			upMax: []any{map[string]any{"when": map[string]any{}, "value": []any{0.061}}}, exMax: []any{map[string]any{"when": map[string]any{}, "value": []any{0.091}}},
		}
		set := map[string]bool{up: true, ex: true, upMax: true, exMax: true}
		out, err := emitAllLines(values, set, nil, t.TempDir(), rulesKept(nil))
		if err != nil {
			t.Fatal(err)
		}
		block := strings.TrimSuffix(p, ".")
		if n := strings.Count(string(out), "\n  charges:\n"); n != 1 {
			t.Errorf("%s: charges written %d times:\n%s", block, n, out)
		}
		if n := strings.Count(string(out), "\n    guaranteed:\n"); n != 1 {
			t.Errorf("%s: guaranteed written %d times:\n%s", block, n, out)
		}
		if _, err := yamlx.ParseText(out, "all.yaml"); err != nil {
			t.Errorf("%s: the file written does not load: %v\n%s", block, err, out)
		}
		for _, w := range []string{"premium_load_up_to_target_by_policy_year: [0.046]", "premium_load_excess_by_policy_year: [0.079]",
			"premium_load_up_to_target_by_policy_year: [0.061]", "premium_load_excess_by_policy_year: [0.091]"} {
			if !strings.Contains(string(out), w) {
				t.Errorf("%s: %q not written:\n%s", block, w, out)
			}
		}
	}
}
