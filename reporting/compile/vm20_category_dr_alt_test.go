package compile

import (
	"math"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/reporting"
)

// VF1b's test 4 (VM-20 4.C with 7.E.1.g): a two-category group whose
// alternative strategy binds in one category's own deterministic reserve
// (ULSG: 1,000 company, 4,000 alternative) and not in the other's (whole
// life: 500 company, 200 alternative). Each category's own DR is the
// larger of its two (dr_category_max), and the group's DR (3,000, the
// company's binding) is allocated to them in proportion to those.
func TestVM20CategoryDRAlternative(t *testing.T) {
	type key struct {
		lines string
		alt   bool
	}
	dr := map[key]float64{
		{"vm20_ulsg,vm20_wl_u", false}: 3000, {"vm20_ulsg,vm20_wl_u", true}: 2000,
		{"vm20_ulsg", false}: 1000, {"vm20_ulsg", true}: 4000,
		{"vm20_wl_u", false}: 500, {"vm20_wl_u", true}: 200,
	}
	solveHook(t, func(c solveCall) float64 {
		k := vm20CallOf(t, c)
		switch {
		case k.set == "sert" && k.lines == "vm20_ulsg,vm20_wl_u":
			return 1000 + 50000*float64(k.scenario) // fails the SET: the SR runs too
		case k.set == "dr":
			if v, ok := dr[key{k.lines, k.alt}]; ok {
				return v
			}
		}
		return 100
	})
	setup := vm20Setup(t, func(c *reporting.ChapterChoices) {
		c.ExclusionGroups = []reporting.BlockGroup{{Name: "g_ub", Blocks: []string{"ub"}}}
	})
	_, req, rep := vm20Run(t, setup, vm20Model(t))
	if !req.Empty() {
		t.Fatalf("requirements %v", req.Sentences())
	}
	own := map[string]float64{
		"ulsg":      math.Max(dr[key{"vm20_ulsg", false}], dr[key{"vm20_ulsg", true}]),
		"all_other": math.Max(dr[key{"vm20_wl_u", false}], dr[key{"vm20_wl_u", true}]),
	}
	group := math.Max(dr[key{"vm20_ulsg,vm20_wl_u", false}], dr[key{"vm20_ulsg,vm20_wl_u", true}])
	if got := vm20Value(t, rep, "us_stat/vm20.dr_max/unit=g_ub"); got != group {
		t.Fatalf("group DR %v, want %v", got, group)
	}
	binding := map[string]string{"ulsg": "Deterministic reserve by category (alternative strategy)", "all_other": "Deterministic reserve by category "}
	for cat, want := range own {
		id := "us_stat/vm20.dr_category_max/unit=g_ub/" + cat
		if got := vm20Value(t, rep, id); got != want {
			t.Errorf("%s: %v, want %v", id, got, want)
		}
		if r := vm20Out(t, rep, id); len(r.Notes) == 0 || !strings.Contains(r.Notes[0], "binding variant: "+binding[cat]) {
			t.Errorf("%s notes %q", id, r.Notes)
		}
	}
	total := own["ulsg"] + own["all_other"]
	for _, step := range []string{"minimum", "minimum_gross"} {
		_, parts := vm20GroupOf(t, rep, step, "g_ub")
		if len(parts) != 2 {
			t.Fatalf("%s parts %+v", step, parts)
		}
		for _, p := range parts {
			want := group * own[p.Category] / total
			if !p.HasDR || math.Abs(p.DR-want) > 1e-9*want {
				t.Errorf("%s %s: DR %v, want %v × %v / %v = %v", step, p.Category, p.DR, group, own[p.Category], total, want)
			}
		}
	}
}
