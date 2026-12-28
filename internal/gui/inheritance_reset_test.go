package gui

import (
	"path/filepath"
	"reflect"
	"slices"
	"testing"
)

func resetFDA(t *testing.T, mode string) resetModel {
	return resetFixture(t, mode, "fda", "fda_three_scenarios", "modelpoints_fda", "actuarigo_fda")
}

func resetFees(first, other float64) []any {
	return []any{map[string]any{"when": map[string]any{"sex": "female"}, "value": first}, rules(other)[0]}
}

func TestACT89ResetEquivalence(t *testing.T) {
	const mva = fdaContract + "market_value_adjustment"
	// The FDA fixture renews its guaranteed rate every twelve months.
	terms := func(rate float64) []any {
		return rules(map[string]any{
			"period_months": 12, "renews": true,
			"market_rate": map[string]any{"rate": rate},
			"floor":       -0.10, "cap": 0.10,
		})
	}
	for _, tc := range []struct {
		name, key   string
		edit, later any
	}{
		{"scalar", "lapse.scalar", rules(1.2), rules(0.8)},
		{"rules", fdaContract + "policy_fee", resetFees(24, 48), resetFees(36, 60)},
		{"switch", mva, terms(0.06), terms(0.03)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			direct := resetFDA(t, "direct")
			original := direct.project(t, direct.base)
			direct.edit(t, direct.base, tc.key, tc.edit)
			changed := direct.project(t, direct.base)
			direct.edit(t, direct.base, tc.key, tc.later)
			later := direct.project(t, direct.base)
			if original.difference(changed) == nil || later.difference(original) == nil || later.difference(changed) == nil {
				t.Fatal("controls must give three distinct projections")
			}
			for _, mode := range []string{"child", "sensitivity"} {
				t.Run(mode, func(t *testing.T) {
					m := resetFDA(t, mode)
					defer m.protect(t, "modelpoints_fda.csv", "inforce/actuarigo_fda.yaml",
						"interest_scenarios_3.yaml", "interest_scenarios_3.csv",
						"../tables/USA_Mortality/2012_iam_period_anb.csv", "../tables/USA_Improvements/scale_g2_anb.csv")()
					baseUnchanged := m.protect(t, filepath.Base(m.base))
					own := ownOf(t, m.path)
					// Through the runner too: the sensitivity against a
					// control file that inherits everything.
					var control string
					if mode == "sensitivity" {
						control = filepath.Join(m.td, "sens", "control.yaml")
						writeTestFile(t, control, string(readFile(t, m.path)))
					}
					viaRunner := func(when string, same bool) {
						t.Helper()
						if control == "" {
							return
						}
						if diff := m.sensDiff(t, m.path, control); (diff == "") != same {
							t.Errorf("runner %s: want same as inherited %v, differs in %q", when, same, diff)
						}
					}
					original.check(t, m.project(t, m.path))
					d := m.edit(t, m.path, tc.key, tc.edit)
					if !slices.Contains(d.Overrides, tc.key) {
						t.Fatal("override missing on reopen", d.Overrides)
					}
					changed.check(t, m.project(t, m.path))
					viaRunner("after the edit", false)
					baseUnchanged()
					// Keep an actual pre-reset file beside the child so its relative paths still resolve.
					stale := filepath.Join(m.td, "sens", "stale.yaml")
					writeTestFile(t, stale, string(readFile(t, m.path)))
					d = m.edit(t, m.path, tc.key, nil)
					if got := ownOf(t, m.path); !reflect.DeepEqual(got, own) || slices.Contains(d.Overrides, tc.key) {
						t.Errorf("reset left own keys %v, want %v", got, own)
					}
					original.check(t, m.project(t, m.path))
					viaRunner("after the reset", true)
					baseUnchanged()
					m.edit(t, m.base, tc.key, tc.later)
					later.check(t, m.project(t, m.path))
					viaRunner("after the later base edit", true)
					if control != "" && m.sensDiff(t, stale, control) == "" {
						t.Error("runner: stale override went undetected")
					}
					pinned := m.project(t, stale)
					changed.check(t, pinned)
					if err := later.difference(pinned); err == nil {
						t.Fatal("stale override went undetected")
					} else {
						t.Log("stale override detected:", err)
					}
				})
			}
		})
	}
}
