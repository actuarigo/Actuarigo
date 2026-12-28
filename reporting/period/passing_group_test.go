package period

import (
	"context"
	"math"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// ACT-417: an elected exclusion test group of two whole blocks is solved as
// one, each block's own reserve read from the group's solve. When a step's
// gate turns that solve off (the group passes the stochastic exclusion
// test, or the test is not run or is certified), the blocks' own are not
// needed either: nothing is open, and the close runs, runs again, signs
// and verifies. A group that passes holds no stochastic reserve: its
// minimum reserve is the net premium reserve plus the excess of the
// deterministic reserve (VM-20 2.A.1.a, 2.A.2.b, 2.A.3.b), the
// deterministic reserve run because the group holds term (6.B.1.b). With
// the test not run, the greater of the two is taken (2.A.1.b).
//
// A category over two of the group's blocks, holding only some of one
// block's lines (ub's whole life line beside its ULSG line), is solved on
// the group's part of each block: the fixture's two blocks hold the same
// whole life policies, so each one's own deterministic reserve is the same.
//
// A line VM-20 has no method for (universal life with death benefit option
// C, in wb) is left out of the solve across the blocks, as it is when its
// block is solved alone: the reserves are those without it, and the close
// says its record is not valued.
func TestPassingExclusionGroupSigns(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	for _, tc := range []struct {
		name, blocks, elections string
		off                     []string           // the steps the group does not need
		on                      []string           // the steps it runs
		reserve                 map[string]float64 // block → its reserve
		excess                  float64            // the term category's, the DR's over the NPR
		shared                  float64            // each of ub's and wb's own DR in All Other, 0: not over both
		leftOut                 bool               // a line VM-20 has no method for added to wb
	}{
		{name: "term and whole life pass", blocks: "tb, wb",
			off: []string{"sr", "sr_alt", "sr_gross", "sr_alt_gross"}, on: []string{"dr", "dr_alt", "dr_gross", "dr_alt_gross"},
			reserve: map[string]float64{"tb": 40866.340053, "ub": 1724836.821413, "wb": 292693.199271}, excess: 31554.284100},
		{name: "term and universal life pass", blocks: "tb, ub",
			off: []string{"sr", "sr_alt", "sr_gross", "sr_alt_gross"}, on: []string{"dr", "dr_alt", "dr_gross", "dr_alt_gross"},
			reserve: map[string]float64{"tb": 40951.861979, "ub": 1724836.821413, "wb": 292693.199271}, excess: 31639.806031},
		{name: "a category over part of a block", blocks: "ub, wb",
			off: []string{"sr", "sr_alt", "sr_gross", "sr_alt_gross"}, on: []string{"dr", "dr_alt", "dr_gross", "dr_alt_gross"},
			reserve: map[string]float64{"tb": 41101.971488, "ub": 1724836.821413, "wb": 292693.199271}, shared: -515631.004349},
		{name: "every block", blocks: "tb, ub, wb",
			off: []string{"sr", "sr_alt", "sr_gross", "sr_alt_gross"}, on: []string{"dr", "dr_alt", "dr_gross", "dr_alt_gross"},
			reserve: map[string]float64{"tb": 41093.361734, "ub": 1724836.821413, "wb": 292693.199271}, excess: 31781.306281, shared: -515631.004349},
		{name: "a line left out of VM-20", blocks: "tb, wb", leftOut: true,
			off: []string{"sr", "sr_alt", "sr_gross", "sr_alt_gross"}, on: []string{"dr", "dr_alt", "dr_gross", "dr_alt_gross"},
			reserve: map[string]float64{"tb": 40866.340053, "ub": 1724836.821413, "wb": 292693.199271}, excess: 31554.284100},
		{name: "certified", blocks: "tb, wb", elections: "{set_certified: [pair]}",
			off: []string{"sert", "sert_gross", "sr", "sr_alt", "sr_gross", "sr_alt_gross"}, on: []string{"dr", "dr_alt"},
			reserve: map[string]float64{"tb": 40866.340053, "ub": 1724836.821413, "wb": 292693.199271}, excess: 31554.284100},
		{name: "test not run", blocks: "tb, wb", elections: "{run_set: false}",
			off: []string{"sert", "sert_gross"}, on: []string{"dr", "dr_alt", "sr", "sr_alt"},
			reserve: map[string]float64{"tb": 55858.008582, "ub": 1724836.821413, "wb": 292693.199271}, excess: 46545.952628},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			body := `format_version: 1
basis: us_stat
horizon_years: 15
closes: closes
us_stat:
  vm20:
    npr_rates: {series: ../../us_stat/moodys_june30.csv, seed: {year: 2020, le10: 0.035, 10to20: 0.035, gt20: 0.0325}}
    prudent_estimate: pe.yaml
    asset_rules: vm20_rules.yaml
    exclusion_groups: [{name: pair, blocks: [` + tc.blocks + `]}]
`
			if tc.elections != "" {
				body += "    elections: " + tc.elections + "\n"
			}
			model, dir := vm20Fixture(t, body)
			if tc.leftOut {
				for from, to := range map[string]string{"refused/ul_option_c.csv": "ul_option_c.csv", "ul.yaml": "ul.yaml"} {
					copyFile(t, filepath.Join("../../testdata/reporting/us_stat_all_products", from), filepath.Join(dir, to))
				}
				write(t, model.Projection, strings.Replace(readText(t, model.Projection), "asset_portfolios:", `  - name: ul_option_c
    product: ul
    inforce: ul_option_c.csv
    inforce_layout: ../../inforce/actuarigo_ul.yaml
    assumptions: ul.yaml
asset_portfolios:`, 1))
				blocks := filepath.Join(dir, "blocks.yaml")
				write(t, blocks, strings.Replace(readText(t, blocks), "lines: [vm20_wl]", "lines: [vm20_wl, ul_option_c]", 1))
			}
			settings, err := projection.LoadSettings(model.Projection)
			if err != nil {
				t.Fatal(err)
			}
			setup, err := LoadValuation(settings, "")
			if err != nil {
				t.Fatal(err)
			}
			f := open(t, setup, model)
			p, err := f.New(model, "2026-01-31", "")
			if err != nil {
				t.Fatal(err)
			}
			for _, pass := range []string{"run", "rerun"} {
				run, err := p.Run(ctx)
				if err != nil || len(run.Failed) > 0 || len(run.Open) > 0 {
					t.Fatalf("%s: open %v failed %v %v", pass, run.Open, run.Failed, err)
				}
			}
			req := readText(t, filepath.Join(p.Dir, RequirementsFile))
			if !strings.Contains(req, yamlx.UnvettedNote) {
				t.Error("the close carries no unvetted note")
			}
			const notValued = "1 universal life record issued 2021-03-01 is not valued: Actuarigo does not project death benefit option C."
			if strings.Contains(req, notValued) != tc.leftOut {
				t.Errorf("the close says the record is not valued: %t, want %t", !tc.leftOut, tc.leftOut)
			}
			// Each block's own part, and the group's, by step.
			for _, block := range strings.Split(tc.blocks, ", ") {
				for _, step := range tc.off {
					id := "us_stat/vm20." + step + "/unit=pair/block=" + block
					if strings.HasPrefix(step, "sert") {
						id = "us_stat/vm20." + step + "/stress=base/unit=pair/block=" + block + "/scenario=9"
					}
					if !strings.Contains(req, "- \""+id+": gate: ") {
						t.Errorf("%s is not listed as not needed, with its gate's reason", id)
					}
					if o, err := readNode(p.Dir, id); err == nil && len(o.Scalars) > 0 {
						t.Errorf("%s has a value: %+v", id, o.Scalars)
					}
				}
				for _, step := range tc.on {
					if o := nodeOut(t, p.Dir, "us_stat/vm20."+step+"/unit=pair/block="+block); len(o.Scalars) != 1 {
						t.Errorf("%s of %s: %+v, want one value", step, block, o.Scalars)
					}
				}
			}
			excess := 0.0
			for _, r := range vm20Rows(t, p) {
				if r["group"] == "pair" && r["category"] == "term" {
					excess += number(t, r["allocated_excess"])
				}
			}
			agrees := func(what string, got, want float64) {
				if math.Abs(got-want) > 1e-6*math.Abs(want) {
					t.Errorf("%s %.6f, want %.6f", what, got, want)
				}
			}
			for block, want := range tc.reserve {
				agrees("reserve of "+block, scalar(t, p.Dir, "us_stat/vm20.reserve/block="+block), want)
			}
			agrees("the term category's excess", excess, tc.excess)
			if tc.shared != 0 {
				for _, block := range []string{"ub", "wb"} {
					agrees("the All Other deterministic reserve of "+block, scalar(t, p.Dir, "us_stat/vm20.dr_category/unit=pair/all_other/block="+block), tc.shared)
				}
			}
			if err := p.Sign("A. Actuary"); err != nil {
				t.Fatalf("the close does not sign: %v", err)
			}
			v, err := f.Verify(ctx, "2026-01-31")
			if err != nil || len(v.Differ) > 0 {
				t.Fatalf("the signed close does not verify: %+v %v", v, err)
			}
		})
	}
}
