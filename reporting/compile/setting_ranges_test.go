package compile

import (
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

func ebsPlan(t *testing.T) *plan.Plan {
	t.Helper()
	plans, err := LoadPlans(reporting.Setup{Bases: []string{"ebs"}}, StoreBuiltins(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	return plans[0]
}

// IV1b: the EBS plan's rate and number settings declare their ranges; the
// bound itself is accepted, a value just outside is refused with a message
// naming the setting (and the block or entity it was given for). Findings
// A4 (coc_rate, lapse_sigma), B3 (lapse_shock_down), C4 (ecr).
func TestEBSSettingRanges(t *testing.T) {
	p := ebsPlan(t)
	block := func(name string, v any) map[string]any {
		return map[string]any{name: map[string]any{"blocks": map[string]any{"sba": v}}}
	}
	entity := func(name string, v any) map[string]any {
		return map[string]any{name: map[string]any{"entities": map[string]any{"bermuda": v}}}
	}
	for _, tc := range []struct {
		name  string
		given map[string]any
		ok    bool
		want  string
	}{
		{"coc 0", map[string]any{"coc_rate": 0.0}, true, ""},
		{"coc 1", map[string]any{"coc_rate": 1.0}, true, ""},
		{"coc 0.06", map[string]any{"coc_rate": 0.06}, true, ""},
		{"coc negative (A4)", map[string]any{"coc_rate": -0.06}, false, "coc_rate = -0.06 is outside [0, 1]"},
		{"coc 600 (A4)", map[string]any{"coc_rate": 600}, false, "coc_rate = 600 is outside [0, 1]"},
		{"coc just above 1", map[string]any{"coc_rate": 1.0001}, false, "coc_rate = 1.0001 is outside [0, 1]"},
		{"sigma 0", block("lapse_sigma", 0.0), true, ""},
		{"sigma negative (A4)", block("lapse_sigma", -0.08), false, "lapse_sigma.blocks.sba = -0.08 must be at least 0"},
		{"up 0", block("lapse_shock_up", 0.0), true, ""},
		{"up 5", block("lapse_shock_up", 5.0), true, ""},
		{"up negative", block("lapse_shock_up", -0.01), false, "lapse_shock_up.blocks.sba = -0.01 must be at least 0"},
		{"down 1", block("lapse_shock_down", 1.0), true, ""},
		{"down 2 (B3)", block("lapse_shock_down", 2), false, "lapse_shock_down.blocks.sba = 2 is outside [0, 1]"},
		{"down negative", block("lapse_shock_down", -0.01), false, "lapse_shock_down.blocks.sba = -0.01 is outside [0, 1]"},
		{"share 1", block("dd_downgrade_share", 1.0), true, ""},
		{"share 1.5", block("dd_downgrade_share", 1.5), false, "dd_downgrade_share.blocks.sba = 1.5 is outside [0, 1]"},
		{"share negative", block("dd_downgrade_share", -0.5), false, "dd_downgrade_share.blocks.sba = -0.5 is outside [0, 1]"},
		{"ecr 0", entity("ecr", 0.0), true, ""},
		{"ecr negative (C4)", entity("ecr", -30000000), false, "ecr.entities.bermuda = -3e+07 must be at least 0"},
		{"tolerance left alone (D6)", map[string]any{"solve_tolerance": 1e12}, true, ""},
	} {
		_, err := resolveSettings(p, tc.given, nil, nil)
		switch {
		case tc.ok && err != nil:
			t.Errorf("%s: %v", tc.name, err)
		case !tc.ok && (err == nil || !strings.Contains(err.Error(), tc.want)):
			t.Errorf("%s: %v, want %q", tc.name, err, tc.want)
		}
	}
}

// A range refusal names the setting once, as the valuation file writes it,
// with the entity or block after it; no generated or repeated prefix.
func TestEBSSettingRangeMessage(t *testing.T) {
	p := ebsPlan(t)
	for _, tc := range []struct {
		given map[string]any
		want  string
	}{
		{map[string]any{"coc_rate": 600}, "reporting setup: settings: ebs: coc_rate = 600 is outside [0, 1]"},
		{map[string]any{"ecr": map[string]any{"entities": map[string]any{"bermuda": -30000000}}}, "reporting setup: settings: ebs: ecr.entities.bermuda = -3e+07 must be at least 0"},
		{map[string]any{"lapse_shock_down": map[string]any{"blocks": map[string]any{"sba": 2}}}, "reporting setup: settings: ebs: lapse_shock_down.blocks.sba = 2 is outside [0, 1]"},
	} {
		if _, err := resolveSettings(p, tc.given, nil, nil); err == nil || err.Error() != tc.want {
			t.Errorf("%v, want %q", err, tc.want)
		}
	}
}
