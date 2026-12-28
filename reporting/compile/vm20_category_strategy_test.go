package compile

import (
	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/reporting"
	"math"
	"strings"
	"testing"
)

func TestVM20CategoryAlternative(t *testing.T) {
	calls := solveHook(t, func(c solveCall) float64 {
		k := vm20CallOf(t, c)
		if k.set == "sr" {
			n := 1.0
			if k.lines == "vm20_ulsg,vm20_wl_u" {
				n = 2
			}
			if k.alt {
				return 5000000 * n
			}
			return 2000000 * n
		}
		return 100
	})
	run := func(mixed bool) float64 {
		setup := vm20Setup(t, func(c *reporting.ChapterChoices) {
			c.Tests = map[string]bool{"run_set": false}
			if mixed {
				c.ExclusionGroups = []reporting.BlockGroup{{Name: "auditmix", Blocks: []string{"ub"}}}
			}
		})
		_, req, rep := vm20Run(t, setup, vm20Model(t))
		if !req.Empty() {
			t.Fatalf("requirements: %v", req.Sentences())
		}
		total := 0.0
		if mixed {
			total, parts := vm20GroupOf(t, rep, "minimum", "auditmix")
			for _, p := range parts {
				if p.SR != 5000000 || p.Reserve != 5000000 {
					t.Errorf("category reserve: %+v", p)
				}
				t.Logf("mixed category=%s NPR=%.9f DPA=%.9f DR=%.9f SR=%.9f reserve=%.9f", p.Category, p.NPR, p.DPA, p.DR, p.SR, p.Reserve)
			}
			t.Logf("mixed group companySR=%.9f alternativeSR=%.9f selectedSR=%.9f", vm20Value(t, rep, "us_stat/vm20.sr/unit=auditmix"), vm20Value(t, rep, "us_stat/vm20.sr_alt/unit=auditmix"), vm20Value(t, rep, "us_stat/vm20.sr_max/unit=auditmix"))
			for _, cat := range []string{"ulsg", "all_other"} {
				r := vm20Out(t, rep, "us_stat/vm20.sr_category_max/unit=auditmix/"+cat)
				if len(r.Notes) != 1 || !strings.Contains(r.Notes[0], "binding variant: Stochastic reserve by category (alternative strategy)") {
					t.Errorf("category readback: %+v", r)
				}
				for _, step := range []string{"minimum", "minimum_gross"} {
					_, ps := vm20GroupOf(t, rep, step, "auditmix")
					for _, p := range ps {
						if p.SR != 5000000 || p.Reserve != 5000000 {
							t.Errorf("%s: %+v", step, p)
						}
					}
				}
			}
			return total
		}
		for _, u := range []string{"ub/ulsg", "ub/all_other"} {
			v, parts := vm20GroupOf(t, rep, "minimum", u)
			total += v
			for _, p := range parts {
				t.Logf("separate category=%s NPR=%.9f DPA=%.9f DR=%.9f SR=%.9f reserve=%.9f", p.Category, p.NPR, p.DPA, p.DR, p.SR, p.Reserve)
			}
		}
		return total
	}
	alone := run(false)
	before := len(*calls)
	singleAlternative := 0
	for _, c := range *calls {
		k := vm20CallOf(t, c)
		if k.set == "sr" && k.alt && (k.lines == "vm20_ulsg" || k.lines == "vm20_wl_u") {
			singleAlternative++
		}
	}
	// Original probe: two categories, net/gross, exactly four alternative
	// calls; the category expansion must not add another solve for these groups.
	if singleAlternative != 4 {
		t.Errorf("single-category alternative calls=%d want=4", singleAlternative)
	}
	for _, c := range *calls {
		if vm20CallOf(t, c).set == "sr" && strings.Contains(vm20CallOf(t, c).lines, "vm20_ulsg") && len(c.lines) > 0 && strings.Contains(vm20CallOf(t, c).lines, ",") {
			t.Error("one-category layout has a category solve")
		}
	}
	mixed := run(true)
	t.Logf("solver calls separate=%d mixed=%d", before, len(*calls)-before)
	if alone != 2*5000000 || mixed != 2*5000000 {
		t.Errorf("minimums separate=%v mixed=%v, want 10000000", alone, mixed)
	}
	count := 0
	for _, c := range *calls {
		k := vm20CallOf(t, c)
		if k.set == "sr" && k.alt && (k.lines == "vm20_ulsg" || k.lines == "vm20_wl_u") {
			count++
		}
	}
	t.Logf("same category standalone economics: separate=%.9f mixed=%.9f shortfall=%.9f alternative_single_category_solve_calls_across_both_runs=%d", alone, mixed, alone-mixed, count)
	if math.Abs(alone-mixed) > 1e-7 {
		t.Errorf("putting categories in one exclusion group must not discard their alternative strategy SRs")
	}
}

// VM-20 2.A and 5.G, with amounts chosen independently of the fixture:
// NPR + positive excess of the larger DR/SR over NPR net of DPA.
func TestVM20CategoryMinimumClosedForm(t *testing.T) {
	scalar := func(v float64) *Result { return &Result{Scalars: []runner.Scalar{{Value: v}}} }
	in := rungraph.Inputs{
		"npr": &Result{Records: []RecordValue{{Line: "u", Value: 100, Gross: 100, DPA: 20}, {Line: "w", Value: 200, Gross: 200, DPA: 30}}},
		"dr":  scalar(300), "sr": scalar(1300),
		"dr/unit=g/ulsg": scalar(100), "dr/unit=g/all_other": scalar(200),
		"sr/unit=g/ulsg": scalar(600), "sr/unit=g/all_other": scalar(700),
	}
	parts, _, _, why := vm20Group(in, func(s string) string { return s }, func(s string) string { return s }, "g", VM20Post, map[string]string{"u": "ulsg", "w": "all_other"}, []string{"npr"}, []string{"dr"}, []string{"sr"}, []string{"dr/unit=g/ulsg", "dr/unit=g/all_other"}, []string{"sr/unit=g/ulsg", "sr/unit=g/all_other"}, reporting.GroupAmounts{}, nil)
	if why != "" {
		t.Fatal(why)
	}
	// Company/alternative stand-alone SRs are (400,600) and (700,500).
	// The supplied maxima therefore bind opposite strategies in the categories.
	want := map[string]float64{
		"ulsg":      100 + math.Max(0, math.Max(100, math.Max(400, 600))-(100-20)),
		"all_other": 200 + math.Max(0, math.Max(200, math.Max(700, 500))-(200-30)),
	}
	for _, p := range parts {
		if p.Reserve != want[p.Category] {
			t.Errorf("%s reserve=%v want=%v", p.Category, p.Reserve, want[p.Category])
		}
	}
	if len(parts) != 2 {
		t.Fatalf("parts=%+v", parts)
	}
}

func TestVM20CategoryCompanyOnly(t *testing.T) {
	calls := solveHook(t, func(c solveCall) float64 {
		if vm20CallOf(t, c).set == "sr" {
			return 2000000
		}
		return 100
	})
	_, req, rep := vm20Run(t, vm20Setup(t, func(c *reporting.ChapterChoices) {
		c.Tests = map[string]bool{"run_set": false}
		c.AltDemonstrated = true
		c.ExclusionGroups = []reporting.BlockGroup{{Name: "mixed", Blocks: []string{"ub"}}}
	}), vm20Model(t))
	if !req.Empty() {
		t.Fatal(req.Sentences())
	}
	for _, c := range *calls {
		if vm20CallOf(t, c).alt {
			t.Error("alternative solved despite company-only demonstration")
		}
	}
	for _, step := range []string{"minimum", "minimum_gross"} {
		total, parts := vm20GroupOf(t, rep, step, "mixed")
		if total != 4000000 {
			t.Errorf("%s=%v", step, total)
		}
		for _, p := range parts {
			if p.SR != 2000000 {
				t.Errorf("%s: %+v", step, p)
			}
		}
	}
}
