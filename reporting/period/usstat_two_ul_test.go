package period

import (
	"path/filepath"
	"strings"
	"testing"
)

// UC1b §3.6: a first close of the two-entity fixture with a block of
// universal life with no secondary guarantee (the US1c fixture's UL
// records' line, testdata/us_stat/fixture_vm20_ul.csv, issued 2020 to
// 2022, so VM-20's, in the All Other category). The block's NPR is the
// sum of the records' All Other NPR (Model 585 on the VM-20 table at the
// standard valuation rate, reserves/us_stat_vm20_fund.go) as the reserve
// method gives it on the fixture's own VM-20 basis (the same table, series
// and seed as the chapter's), the block's VM-20 reserve is computed, and
// the deterministic and stochastic reserves run for its All Other group
// (the exclusion tests elected off). On the 3-year shortened valuation.
func TestUSStatTwoEntitiesULAllOther(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	m, dir := twoEntities(t)
	shortened(t, dir)
	write(t, filepath.Join(dir, "ul_no_guarantee.yaml"), `# TEST FIXTURE (UC1b): the UL fixture's guaranteed basis, no secondary guarantee, on the run's
# interest rate scenarios. Made up.
format_version: 2
extends: ../../liability_assumptions_ul_guaranteed.yaml
basis_name: vm20_ul_fixture
universal_life:
  interest_scenarios: ~
  scenario: ~
`)
	// The block's assets: a copy of the ULSG block's holdings under their own IDs.
	write(t, filepath.Join(dir, "assets/holdings_a_ul.csv"), strings.ReplaceAll(readText(t, filepath.Join(dir, "assets/holdings_a_ulsg.csv")), "a_ulsg_", "a_ul_"))
	edit := func(file, at, add string) {
		t.Helper()
		path := filepath.Join(dir, file)
		raw := readText(t, path)
		if !strings.Contains(raw, at) {
			t.Fatalf("%s holds no %q", file, at)
		}
		write(t, path, strings.Replace(raw, at, add+at, 1))
	}
	edit("projection.yaml", "  - name: b_term\n", `  - name: a_ul
    product: ul
    inforce: ../../us_stat/fixture_vm20_ul.csv
    inforce_layout: ../../inforce/actuarigo_ul.yaml
    assumptions: ul_no_guarantee.yaml
`)
	edit("projection.yaml", "  - name: p_b_term\n", `  - name: p_a_ul
    assumptions: ../ebs/assets/assumptions.yaml
    classes:
      - {name: p_a_ul, file: assets/holdings_a_ul.csv, layout: ../ebs/assets/layout.yaml, assumptions: ../ebs/assets/class_assumptions.yaml}
`)
	edit("blocks.yaml", "  - {name: b_term,", "  - {name: a_ul, entity: a, fungibility: pooled, segment: s_a_ul, strategy: synthetic_strategy, lines: [a_ul]}\n")
	edit("segments.yaml", "  - {name: s_b_term,", "  - {name: s_a_ul, entity: a, portfolios: [p_a_ul]}\n")
	edit("a/valuation.yaml", "at_close:\n", "    elections: {run_set: false, run_det: false}\n")

	_, p, res := firstClose(t, m, "a_stat")
	if len(res.Open) > 0 {
		t.Errorf("open %v", res.Open)
	}
	unit := "unit=a_ul/all_other"
	npr := 0.0
	for _, sc := range nodeOut(t, p.Dir, "us_stat/vm20.npr/"+unit).Scalars {
		if sc.Name == "vm20.npr" && sc.Owner == "a_ul" {
			npr += sc.Value
		}
	}
	repo, err := filepath.Abs("../../testdata/us_stat/fixture_vm20_ul.yaml")
	if err != nil {
		t.Fatal(err)
	}
	want := todaysTotal(t, repo, "us_vm20_ul", nil).OpeningReserve
	if !near(npr, want) || !(want > 0) {
		t.Errorf("a_ul's NPR %v, the records' All Other NPR summed %v", npr, want)
	}
	// Each record is in the All Other category on vm20_reserves.csv.
	policies := 0
	for _, r := range vm20Rows(t, p) {
		if r["line"] == "a_ul" {
			policies++
			if c := r["category"]; c != "all_other" && c != "All Other" {
				t.Errorf("%s: category %q", r["policy"], c)
			}
		}
	}
	if policies != 4 {
		t.Errorf("a_ul: %d policies on vm20_reserves.csv, want 4", policies)
	}
	block := scalar(t, p.Dir, "us_stat/vm20_reserve/block=a_ul")
	if !(block >= npr*(1-1e-12)) {
		t.Errorf("a_ul's VM-20 reserve %v below its NPR %v", block, npr)
	}
	ran := map[string]float64{}
	for _, s := range []string{"dr", "sr"} {
		o := nodeOut(t, p.Dir, "us_stat/vm20."+s+"/"+unit)
		if o.NotComputed != "" || len(o.Scalars) == 0 {
			t.Errorf("the All Other group's %s did not run: %+v", s, o)
			continue
		}
		for _, sc := range o.Scalars {
			ran[s] += sc.Value
		}
	}
	// At the 3-year horizon both modelled reserves are below the NPR: the
	// block's VM-20 reserve is its records' All Other NPR summed.
	if !(ran["dr"] < npr) || !(ran["sr"] < npr) {
		t.Errorf("a_ul: DR %v and SR %v, want both below the NPR %v at the 3-year horizon", ran["dr"], ran["sr"], npr)
	}
	if !near(block, npr) {
		t.Errorf("a_ul's VM-20 reserve %v, its NPR %v (DR %v, SR %v)", block, npr, ran["dr"], ran["sr"])
	}
	t.Logf("a_ul: NPR %.2f, DR %.2f, SR %.2f, VM-20 reserve %.2f", npr, ran["dr"], ran["sr"], block)
}
