package runner

import (
	"bytes"
	"context"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// writeCapsProjection is writeULProjection with its line's basis extending
// the UL fixture with the universal_life keys given (indented under it).
func writeCapsProjection(t *testing.T, keys string) string {
	t.Helper()
	proj := writeULProjection(t, false)
	dir := filepath.Dir(proj)
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	keys = strings.ReplaceAll(keys, "TD/", td+"/")
	if err := os.WriteFile(filepath.Join(dir, "caps.yaml"), []byte("format_version: 2\nextends: basis.yaml\nbasis_name: caps\nuniversal_life:\n"+keys), 0o644); err != nil {
		t.Fatal(err)
	}
	src, err := os.ReadFile(proj)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(proj, []byte(strings.Replace(string(src), "assumptions: basis.yaml", "assumptions: caps.yaml", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	return withFixtureScenarios(t, proj)
}

// runCaps runs a projection with every record's detail, and returns the
// output folder of its line and the run log.
func runCaps(t *testing.T, proj string) (string, string) {
	t.Helper()
	out := t.TempDir()
	var log bytes.Buffer
	if err := Run(context.Background(), Options{Projection: withFixtureScenarios(t, proj), Nonforfeiture: "none", Financials: "none", Out: out, Detail: "all", Log: &log}); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(out, "ul"), log.String()
}

// header is a CSV file's first row.
func header(t *testing.T, path string) []string {
	t.Helper()
	return readCSV(t, path)[0]
}

// capColumnNames are the guaranteed maximum columns of a header.
func capColumnNames(h []string) []string {
	var out []string
	for _, c := range h {
		if strings.HasSuffix(c, "_guaranteed") || strings.HasPrefix(c, "charges_capped") {
			out = append(out, c)
		}
	}
	return out
}

// A line without maximums has none of the columns; with them, the
// aggregate and each policy's detail have the columns of the charges with a
// maximum only, then charges_capped_inforce and charges_capped.
func TestCapColumns(t *testing.T) {
	dir, _ := runCaps(t, writeULProjection(t, false))
	if got := capColumnNames(header(t, filepath.Join(dir, "aggregate_cashflows.csv"))); got != nil {
		t.Fatalf("no maximums: columns %v", got)
	}
	if got := capColumnNames(header(t, filepath.Join(dir, "UL_A_M35_NEW_cashflows.csv"))); got != nil {
		t.Fatalf("no maximums: detail columns %v", got)
	}
	dir, _ = runCaps(t, writeCapsProjection(t, "  coi:\n    guaranteed_table: TD/ul_guaranteed_coi.csv\n"))
	if got := capColumnNames(header(t, filepath.Join(dir, "aggregate_cashflows.csv"))); !slices.Equal(got, []string{"coi_charges_guaranteed", "charges_capped_inforce"}) {
		t.Fatalf("COI maximum: columns %v", got)
	}
	dir, _ = runCaps(t, writeCapsProjection(t, "  coi:\n    guaranteed_table: TD/ul_guaranteed_coi.csv\n  charges:\n    guaranteed:\n"+
		"      premium_load_by_policy_year: [0.1]\n      policy_fee_monthly: 12\n      per_1000_face_monthly_by_policy_year: [0.05]\n      pct_of_av_annual: 0.002\n"))
	all := []string{"coi_charges_guaranteed", "policy_fees_guaranteed", "per_1000_charges_guaranteed", "me_fees_guaranteed", "front_end_loads_guaranteed"}
	if got := capColumnNames(header(t, filepath.Join(dir, "aggregate_cashflows.csv"))); !slices.Equal(got, append(slices.Clone(all), "charges_capped_inforce")) {
		t.Fatalf("every maximum: columns %v", got)
	}
	rows := readCSV(t, filepath.Join(dir, "UL_A_M55_PREF_cashflows.csv"))
	if got := capColumnNames(rows[0]); !slices.Equal(got, append(slices.Clone(all), "charges_capped")) {
		t.Fatalf("every maximum: detail columns %v", got)
	}
	// The per 1,000 maximum (0.05) is below the current 0.07 in years 6 to
	// 10: charges_capped is 1 then, 0 or 1 as text.
	k := slices.Index(rows[0], "charges_capped")
	if rows[1][k] != "1" || !slices.ContainsFunc(rows[1:], func(r []string) bool { return r[k] == "0" }) {
		t.Fatalf("charges_capped: month 1 %q", rows[1][k])
	}
}

// A current charge above its maximum warns, once for the line, naming each
// charge cut with its cells and where it was first cut; maximums above the
// current charges do not.
func TestCappedWarning(t *testing.T) {
	_, log := runCaps(t, writeCapsProjection(t, "  charges:\n    guaranteed:\n      policy_fee_monthly: 20\n"))
	if strings.Contains(log, "above their guaranteed maximum") {
		t.Fatalf("maximums above current warn:\n%s", log)
	}
	_, log = runCaps(t, writeCapsProjection(t, "  coi:\n    guaranteed_table: TD/ul_guaranteed_coi.csv\n  charges:\n    guaranteed:\n"+
		"      premium_load_by_policy_year: [0.01]\n      policy_fee_monthly: 1\n      per_1000_face_monthly_by_policy_year: [0.01]\n      pct_of_av_annual: 0.0001\n"))
	if n := strings.Count(log, "above their guaranteed maximum"); n != 1 {
		t.Fatalf("%d warnings, want 1:\n%s", n, log)
	}
	for _, want := range []string{"warning     ul: current charges above their guaranteed maximum, charged at the maximum: COI (",
		"; premium load (", "; policy fee (", "; per 1,000 charge (", "; % of account value charge (", "policies in 12 cells; first at issue age 35 in policy year 1)"} {
		if !strings.Contains(log, want) {
			t.Errorf("log lacks %q:\n%s", want, log)
		}
	}
}

// A maximum on one plan only (the by-plan fixture): the other plans' policies
// have no columns and add nothing to the aggregate's, which is the sum of
// the plan's details.
func TestCapsByPlan(t *testing.T) {
	dir, _ := runCaps(t, writeCapsProjection(t, "  coi:\n    guaranteed_table:\n      - {plan: UL1, value: TD/ul_guaranteed_coi.csv}\n      - {value: \"\"}\n"))
	agg := readCSV(t, filepath.Join(dir, "aggregate_cashflows.csv"))
	col := slices.Index(agg[0], "coi_charges_guaranteed")
	group := slices.Index(agg[0], "group")
	if col < 0 {
		t.Fatalf("no coi_charges_guaranteed in %v", agg[0])
	}
	sums := make([]float64, len(agg)-1)
	cells := 0
	for _, mp := range readCSV(t, "../../testdata/modelpoints_ul.csv")[1:] {
		rows := readCSV(t, filepath.Join(dir, mp[0]+"_cashflows.csv"))
		k := slices.Index(rows[0], "coi_charges_guaranteed")
		if (k >= 0) != (mp[1] == "UL1") {
			t.Fatalf("%s (plan %s): the column %v", mp[0], mp[1], k >= 0)
		}
		if k < 0 {
			continue
		}
		cells++
		for m, r := range rows[1:] {
			x, _ := strconv.ParseFloat(r[k], 64)
			sums[m] += x
		}
	}
	if cells < 2 {
		t.Fatalf("%d plan UL1 cells", cells)
	}
	month := slices.Index(agg[0], "month")
	seen := map[string]int{}
	for _, r := range agg[1:] {
		m, _ := strconv.Atoi(r[month])
		x, _ := strconv.ParseFloat(r[col], 64)
		seen[r[group]]++
		switch r[group] {
		case "ALL", "UL1":
			if math.Abs(x-sums[m-1]) > 1e-5*math.Max(1, x) {
				t.Fatalf("%s month %d: aggregate %v, sum of the plan's details %v", r[group], m, x, sums[m-1])
			}
		default: // the plans without a maximum
			if x != 0 {
				t.Fatalf("%s month %d: %v, want 0", r[group], m, x)
			}
		}
	}
	if seen["ALL"] == 0 || seen["UL1"] == 0 || seen["ULP"] == 0 {
		t.Fatalf("groups %v", seen)
	}
}
