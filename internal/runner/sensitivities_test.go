package runner

import (
	"bytes"
	"context"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// sensOptions runs the shipped test lines (preneed, whole life, term) with
// statements.
func sensOptions(t *testing.T) Options {
	t.Helper()
	return Options{Projection: "../../testdata/projection.yaml",
		Nonforfeiture: "../../testdata/nonforfeiture/preneed_us_snfl.yaml", Financials: "../../testdata/financials.yaml",
		PolicySummary: true, Out: t.TempDir()}
}

func sameFile(t *testing.T, a, b string) {
	t.Helper()
	x, err1 := os.ReadFile(a)
	y, err2 := os.ReadFile(b)
	if err1 != nil || err2 != nil {
		t.Fatal(err1, err2)
	}
	if !bytes.Equal(x, y) {
		xl, yl := strings.Split(string(x), "\n"), strings.Split(string(y), "\n")
		for i := range min(len(xl), len(yl)) {
			if xl[i] != yl[i] {
				t.Errorf("%s and %s differ at line %d:\n%s\n%s", a, b, i+1, xl[i], yl[i])
				return
			}
		}
		t.Errorf("%s and %s differ in length", a, b)
	}
}

func TestRunSensitivities(t *testing.T) {
	plain := sensOptions(t)
	if err := Run(context.Background(), plain); err != nil {
		t.Fatal(err)
	}
	o := sensOptions(t)
	o.Sensitivities = "../../testdata/sensitivities.yaml"
	if err := Check(o); err != nil {
		t.Fatal(err)
	}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	// The base run is the plain run, file for file.
	for _, f := range []string{"aggregate_summary.csv", "aggregate_cashflows.csv", "balance_sheet_annual.csv", "preneed/policy_summary.csv", "whole_life/aggregate_summary.csv"} {
		sameFile(t, filepath.Join(plain.Out, f), filepath.Join(o.Out, f))
	}

	// The base rows of the summary are the plain run's aggregate_summary.csv.
	sum := readCSV(t, filepath.Join(o.Out, "sensitivity_summary.csv"))
	head := sum[0]
	col := func(rows [][]string, name string) int {
		for i, h := range rows[0] {
			if h == name {
				return i
			}
		}
		t.Fatalf("no column %s", name)
		return -1
	}
	agg := readCSV(t, filepath.Join(plain.Out, "aggregate_summary.csv"))
	aggRow := map[string][]string{}
	for _, r := range agg[1:] {
		aggRow[r[0]] = r
	}
	nBase := 0
	for _, r := range sum[1:] {
		if r[0] != "base" {
			continue
		}
		nBase++
		a := aggRow[r[col(sum, "line")]]
		for _, c := range []string{"records", "policies", "pv_premiums", "pv_death_benefits", "pv_surrenders", "pv_expenses", "pv_commissions", "opening_reserve",
			"pv_annuity_payments", "pv_annuitizations", "pv_total_outgo", "end_inforce", "opening_cash_value"} {
			if r[col(sum, c)] != a[col(agg, c)] {
				t.Errorf("base %s %s = %s, plain run %s", r[2], c, r[col(sum, c)], a[col(agg, c)])
			}
		}
		if r[col(sum, "pv_net_after_reinsurance")] != a[col(agg, "pv_net_after_reinsurance")] || r[col(sum, "opening_reserve_net_of_all_reinsurance")] != a[col(agg, "opening_reserve_net_of_all_reinsurance")] {
			t.Errorf("base %s net after reinsurance %s, opening net reserve %s, plain run %s, %s", r[2], r[col(sum, "pv_net_after_reinsurance")],
				r[col(sum, "opening_reserve_net_of_all_reinsurance")], a[col(agg, "pv_net_after_reinsurance")], a[col(agg, "opening_reserve_net_of_all_reinsurance")])
		}
		if r[col(sum, "pv_outgo_less_premiums")] != a[col(agg, "pv_outgo_less_premiums")] {
			t.Errorf("base %s pv_outgo_less_premiums = %s, plain run's pv_outgo_less_premiums %s", r[2], r[col(sum, "pv_outgo_less_premiums")], a[col(agg, "pv_outgo_less_premiums")])
		}
	}
	if nBase != 6 || len(sum) != 1+4*6 || len(head) != 6+26+2*24 {
		t.Fatalf("%d base rows, %d rows, %d columns", nBase, len(sum), len(head))
	}
	// Each ALL row's totals that are kept from the company total are its
	// lines' sums.
	allRows := 0
	for _, all := range sum[1:] {
		if all[col(sum, "line")] != "ALL" {
			continue
		}
		allRows++
		for _, c := range []string{"opening_reserve_net_of_coinsurance", "horizon_inforce", "horizon_account_value", "pv_guarantee_cost", "end_guaranteed_zero_av_inforce"} {
			total, lines := 0.0, 0
			for _, r := range sum[1:] {
				if r[0] == all[0] && r[1] == all[1] && r[col(sum, "line")] != "ALL" {
					total += num(t, r[col(sum, c)])
					lines++
				}
			}
			if got := num(t, all[col(sum, c)]); lines == 0 || math.Abs(got-total) > 1e-6*(1+math.Abs(total)) {
				t.Errorf("%s ALL %s = %v, its %d lines' sum %v", all[0], c, got, lines, total)
			}
		}
		if num(t, all[col(sum, "horizon_inforce")]) <= 0 {
			t.Errorf("%s ALL horizon_inforce %s, want the lines' in force", all[0], all[col(sum, "horizon_inforce")])
		}
	}
	if allRows == 0 {
		t.Error("no ALL rows")
	}

	// A re-projected line's outputs are those of a plain run with the
	// override file put directly in the projection. Both runs read the
	// same files by absolute paths; the projection files differ only in
	// that line, so only their hash (projection_sha256) may differ.
	td, _ := filepath.Abs("../../testdata")
	projection := func(preneed string) string {
		body := strings.Replace(mustReadFile(t, td+"/projection.yaml"), "assumptions: liability_assumptions.yaml", "assumptions: "+preneed, 1)
		for _, k := range []string{"modelpoints", "inforce/", "liability_", "fda_three", "reserves/", "reinsurance_", "interest_scenarios"} {
			body = strings.ReplaceAll(body, ": "+k, ": "+td+"/"+k)
		}
		p := filepath.Join(t.TempDir(), "projection.yaml")
		os.WriteFile(p, []byte(body), 0o644)
		return p
	}
	s := sensOptions(t)
	s.Projection, s.Sensitivities = withFixtureScenarios(t, projection(td+"/liability_assumptions.yaml")), td+"/sensitivities.yaml"
	if err := Run(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	d := sensOptions(t)
	d.Projection = withFixtureScenarios(t, projection(td+"/sens/preneed_mort_up_10.yaml"))
	if err := Run(context.Background(), d); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"aggregate_cashflows.csv", "policy_summary.csv", "income_statement_monthly.csv", "balance_sheet_monthly.csv"} {
		sameFile(t, filepath.Join(d.Out, "preneed", f), filepath.Join(s.Out, "sensitivities/mort_up_10/preneed", f))
	}
	for _, f := range []string{"aggregate_cashflows.csv", "income_statement_annual.csv"} {
		sameFile(t, filepath.Join(d.Out, f), filepath.Join(s.Out, "sensitivities/mort_up_10", f))
	}
	for _, f := range []string{"preneed/aggregate_summary.csv", "aggregate_summary.csv"} {
		x, y := readCSV(t, filepath.Join(d.Out, f)), readCSV(t, filepath.Join(s.Out, "sensitivities/mort_up_10", f))
		c := col(x, "projection_sha256")
		for i := range x {
			x[i][c] = ""
		}
		for i := range y {
			y[i][c] = ""
		}
		if !reflect.DeepEqual(x, y) {
			t.Errorf("%s differs beyond projection_sha256", f)
		}
	}
	for _, missing := range []string{"sensitivities/mort_up_10/whole_life", "sensitivities/lapse_down_20/preneed", "sensitivities/nier_down_100bp/preneed"} {
		if _, err := os.Stat(filepath.Join(o.Out, missing)); err == nil {
			t.Errorf("%s: a line the sensitivity does not change is not re-projected", missing)
		}
	}

	// A financials-only sensitivity re-projects nothing and changes only
	// the statements.
	nier := filepath.Join(o.Out, "sensitivities/nier_down_100bp")
	for _, f := range []string{"aggregate_cashflows.csv", "aggregate_summary.csv"} {
		sameFile(t, filepath.Join(o.Out, f), filepath.Join(nier, f))
	}
	if x, y := mustReadFile(t, filepath.Join(o.Out, "income_statement_monthly.csv")), mustReadFile(t, filepath.Join(nier, "income_statement_monthly.csv")); x == y {
		t.Error("the NIER sensitivity should change the statements")
	}
	for _, r := range sum[1:] {
		if r[0] != "nier_down_100bp" {
			continue
		}
		if r[col(sum, "reprojected")] != "N" || r[col(sum, "pv_outgo_less_premiums_delta")] != "0.000000" || r[col(sum, "end_capital_and_surplus_delta")] == "0.000000" {
			t.Errorf("nier row %v", r)
		}
	}
}

func mustReadFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// With scenarios, each sensitivity runs the run's scenario set.
func TestSensitivitiesWithScenarios(t *testing.T) {
	td, _ := filepath.Abs("../../testdata")
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "fda_lapse.yaml"), []byte("extends: "+td+"/fda_three_scenarios.yaml\nbasis_name: fda lapse_down\nlapse_scalar: 0.8\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "sens.yaml"), []byte("sensitivities:\n  - name: fda_lapse\n    lines: {fda1: fda_lapse.yaml}\n  - name: wl_only\n    lines: {whole_life: "+td+"/sens/whole_life_lapse_down_20.yaml}\n"), 0o644)
	o := Options{Projection: withFixtureScenarios(t, writeScenarioProjection(t, "fda_three_scenarios.yaml")), Nonforfeiture: "none",
		Financials: "../../testdata/financials.yaml", Out: t.TempDir(), Scenarios: "1-3", Sensitivities: filepath.Join(dir, "sens.yaml")}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"scenario_summary.csv", "sensitivity_summary.csv",
		"sensitivities/fda_lapse/scenario_summary.csv", "sensitivities/fda_lapse/scenario_3/fda1/aggregate_summary.csv", "sensitivities/fda_lapse/scenario_2/aggregate_summary.csv",
		"sensitivities/wl_only/whole_life/aggregate_summary.csv", "sensitivities/wl_only/scenario_1/aggregate_summary.csv"} {
		if _, err := os.Stat(filepath.Join(o.Out, p)); err != nil {
			t.Errorf("missing %s", p)
		}
	}
	for _, p := range []string{"sensitivities/fda_lapse/whole_life", "sensitivities/wl_only/scenario_1/fda1"} {
		if _, err := os.Stat(filepath.Join(o.Out, p)); err == nil {
			t.Errorf("%s should not be written", p)
		}
	}
	// A reused line is the base's in every scenario.
	rowsOf := func(path, group string) (out [][]string) {
		for _, r := range readCSV(t, path) {
			if r[0] == group {
				out = append(out, r)
			}
		}
		return out
	}
	for _, sc := range []string{"scenario_1", "scenario_2", "scenario_3"} {
		base, sens := rowsOf(filepath.Join(o.Out, sc, "aggregate_cashflows.csv"), "fda1"), rowsOf(filepath.Join(o.Out, "sensitivities/wl_only", sc, "aggregate_cashflows.csv"), "fda1")
		if len(base) == 0 || !reflect.DeepEqual(base, sens) {
			t.Errorf("%s: the reused fda1 should be the base's", sc)
		}
	}
	sum := readCSV(t, filepath.Join(o.Out, "sensitivity_summary.csv"))
	if len(sum) != 1+3*3*3 {
		t.Fatalf("%d rows, want a header and 3 runs × 3 scenarios × (2 lines + ALL)", len(sum))
	}
	if sum[1][1] != "1" || sum[len(sum)-1][0] != "wl_only" || sum[len(sum)-1][1] != "3" {
		t.Errorf("first row %v, last %v", sum[1], sum[len(sum)-1])
	}
}

func TestSensitivityErrors(t *testing.T) {
	td, _ := filepath.Abs("../../testdata")
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "plain.yaml"), []byte(mustReadFile(t, td+"/liability_assumptions.yaml")), 0o644)
	for _, c := range []struct{ file, want string }{
		{"sensitivities:\n  - name: a\n    lines: {nope: " + td + "/sens/preneed_mort_up_10.yaml}\n", "line nope is not in this run"},
		{"sensitivities:\n  - name: a\n    lines: {preneed: plain.yaml}\n", "sensitivity a, line preneed: plain.yaml does not extend a base file"},
		{"sensitivities:\n  - name: a\n    financials: " + td + "/sens/financials_nier_down_100bp.yaml\n  - name: a\n    financials: " + td + "/sens/financials_nier_down_100bp.yaml\n", "the name is used twice"},
		{"sensitivities:\n  - name: a b\n    financials: x.yaml\n", "only letters, digits"},
		{"sensitivities:\n  - name: a\n", "give lines, all_lines, financials, portfolios, all_portfolios, strategy or a mix"},
		{"sensitivities:\n  - name: a\n    financials: missing.yaml\n", "sensitivity a, financials"},
		{"sensitivities:\n  - name: a\n    line: {}\n", `unknown field "line"`},
	} {
		p := filepath.Join(dir, "sens.yaml")
		os.WriteFile(p, []byte(c.file), 0o644)
		o := sensOptions(t)
		o.Sensitivities = p
		for name, err := range map[string]error{"Check": Check(o), "Run": Run(context.Background(), o)} {
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("%s: %v, want %q\n%s", name, err, c.want, c.file)
			}
		}
		if entries, _ := os.ReadDir(o.Out); len(entries) != 0 {
			t.Errorf("wrote %d entries before failing:\n%s", len(entries), c.file)
		}
	}
}

// sensitivities_run runs exactly the sensitivities it names, with the rows
// a run of all of them gives; a name the file lacks is an error.
func TestSensitivitiesRunPicks(t *testing.T) {
	all := sensOptions(t)
	all.Sensitivities = "../../testdata/sensitivities.yaml"
	if err := Run(context.Background(), all); err != nil {
		t.Fatal(err)
	}
	o := sensOptions(t)
	o.Sensitivities, o.SensitivitiesRun = all.Sensitivities, []string{"nier_down_100bp", "mort_up_10"}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{}
	for _, r := range readCSV(t, filepath.Join(all.Out, "sensitivity_summary.csv"))[1:] {
		if r[0] != "lapse_down_20" {
			want[strings.Join(r, ",")] = true
		}
	}
	got := readCSV(t, filepath.Join(o.Out, "sensitivity_summary.csv"))[1:]
	names := map[string]bool{}
	for _, r := range got {
		names[r[0]] = true
		if !want[strings.Join(r, ",")] {
			t.Errorf("row not in the full run: %v", r)
		}
	}
	if len(got) != len(want) || !reflect.DeepEqual(names, map[string]bool{"base": true, "mort_up_10": true, "nier_down_100bp": true}) {
		t.Errorf("%d rows (want %d), sensitivities %v", len(got), len(want), names)
	}
	o.SensitivitiesRun = []string{"mort_up_10", "nope"}
	if err := Check(o); err == nil || !strings.Contains(err.Error(), "nope") {
		t.Errorf("unknown name: %v", err)
	}
}
