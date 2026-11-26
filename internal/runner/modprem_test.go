package runner

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// A whole life line with a modified premium: refused with the SNFL
// nonforfeiture basis when its cash value is the SNFL minimum, run with a
// cash value table, and only then with the premium_scale_pattern column.
func TestModifiedPremiumLine(t *testing.T) {
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	run := func(assumptions string) (string, error) {
		proj := write("projection.yaml", "valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\nlines_of_business:\n"+
			"  - {name: wl, product: whole_life, inforce: "+td+"/modelpoints_wl.csv, inforce_layout: "+td+"/inforce/actuarigo_standard.yaml, assumptions: "+
			assumptions+"}\n")
		out := filepath.Join(dir, "out")
		os.RemoveAll(out)
		return out, Run(context.Background(), Options{Projection: proj, Reserves: td + "/reserves/reserves.yaml",
			Nonforfeiture: td + "/nonforfeiture/preneed_us_snfl.yaml", Financials: td + "/financials.yaml", PolicySummary: true, Workers: 1, Out: out})
	}
	scaled := "extends: " + td + "/liability_assumptions_wl.yaml\npremium:\n  scale_by_policy_year: [1, 1, 1.5]\n"
	if _, err := run(write("scaled.yaml", scaled)); err == nil || !strings.Contains(err.Error(), "the SNFL nonforfeiture basis does not take modified premiums") {
		t.Fatalf("SNFL minimum: error %v", err)
	}
	nfBody, err := os.ReadFile(td + "/nonforfeiture/preneed_us_snfl.yaml")
	if err != nil {
		t.Fatal(err)
	}
	uniform := write("uniform.yaml", strings.Replace(string(nfBody), "../../tables/", td+"/../tables/", 1)+"premium_pattern: uniform_percentage\n")
	if err := Check(Options{Projection: write("projection.yaml", "valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\nlines_of_business:\n"+
		"  - {name: wl, product: whole_life, inforce: "+td+"/modelpoints_wl.csv, inforce_layout: "+td+"/inforce/actuarigo_standard.yaml, assumptions: "+
		write("scaled.yaml", scaled)+", nonforfeiture: "+uniform+"}\n"), Reserves: "none", Nonforfeiture: "none", Financials: "none"}); err != nil {
		t.Fatalf("SNFL minimum with premium_pattern: uniform_percentage: %v", err)
	}
	out, err := run(write("scaled_cv.yaml", scaled+"cash_values:\n  pct_of_face: {by_policy_year: [0, 0.02, 0.05, 0.1]}\n"))
	if err != nil {
		t.Fatal(err)
	}
	ps := readCSV(t, filepath.Join(out, "wl", "policy_summary.csv"))
	c := slices.Index(ps[0], "premium_scale_pattern")
	if c < 0 {
		t.Fatalf("no premium_scale_pattern column in %v", ps[0])
	}
	for _, r := range ps[1:] {
		want := "scaled"
		if r[slices.Index(ps[0], "premium_mode")] == "single" || r[slices.Index(ps[0], "pay_years")] == "1" {
			want = "level"
		}
		if r[c] != want {
			t.Errorf("%s: premium_scale_pattern %q, want %q", r[0], r[c], want)
		}
	}
	out, err = run(td + "/liability_assumptions_wl.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if ps := readCSV(t, filepath.Join(out, "wl", "policy_summary.csv")); slices.Contains(ps[0], "premium_scale_pattern") {
		t.Fatal("a level line has the premium_scale_pattern column")
	}
}
