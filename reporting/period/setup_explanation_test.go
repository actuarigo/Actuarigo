package period

import (
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/reporting/compile"
)

func TestSetupExplanationKeepsAllBasisNoticesWhenConsequencesChange(t *testing.T) {
	first, second := "First basis is unvetted", "Second basis is unvetted"
	out := &SetupReadback{
		Bases: []SetupBasisReadback{
			{Regime: "first", Label: "First method", Unvetted: true, Note: first},
			{Regime: "second", Label: "Second method", Unvetted: true, Note: second},
		},
		Catalog: []SetupBasisReadback{{Regime: "disabled", Unvetted: true, Note: "Disabled basis notice"}},
	}
	out.SetConsequences(compile.Requirements{Inputs: []compile.MissingInput{{Kind: "setting", What: "Synthetic unavailable input"}}})
	material := out.QuietNote
	if material == "" || !strings.Contains(out.Explanation, material) || !strings.Contains(out.Explanation, first) || !strings.Contains(out.Explanation, second) || strings.Contains(out.Explanation, "Disabled basis notice") {
		t.Fatalf("combined explanation lost active evidence or included an inactive basis: %q", out.Explanation)
	}
	out.SetConsequences(compile.Requirements{})
	if strings.Contains(out.Explanation, material) || !strings.Contains(out.Explanation, first) || !strings.Contains(out.Explanation, second) || out.Bases[0].Note != first || out.Bases[1].Note != second {
		t.Fatalf("clearing a consequence changed or hid reliability notices: %+v", out)
	}
}
