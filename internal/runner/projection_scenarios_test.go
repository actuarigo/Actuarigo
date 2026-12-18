package runner

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// movedFDA writes an FDA basis in the new shape: fda_three_scenarios.yaml,
// extended (the projection names its scenario files).
func movedFDA(t *testing.T) string {
	t.Helper()
	td, _ := filepath.Abs("../../testdata")
	body := "extends: " + filepath.ToSlash(filepath.Join(td, "fda_three_scenarios.yaml")) + "\n"
	p := filepath.Join(t.TempDir(), "fda_moved.yaml")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// withScenarios appends a scenarios block to a projection file, in a new
// file.
func withScenarios(t *testing.T, proj, block string) string {
	t.Helper()
	raw, err := os.ReadFile(proj)
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "projection_scenarios.yaml")
	if err := os.WriteFile(p, append(raw, []byte(block)...), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// sameSummary compares two aggregate_summary.csv files but for the columns
// that name the files read: the bases are different files with the same
// content, and so are the projections, and the company total names the
// projection's scenario files only when it has some.
func sameSummary(t *testing.T, a, b string) {
	t.Helper()
	x, y := readCSV(t, a), readCSV(t, b)
	if len(x) != len(y) || !slices.Equal(x[0], y[0]) {
		t.Fatalf("%s and %s have different rows or columns:\n%v\n%v", a, b, x[0], y[0])
	}
	skip := map[string]bool{"basis_sha256": true, "projection_sha256": true, "basis_sources": true,
		"scenario_interest_file": true, "scenario_index_file": true, "basis_format_version": true}
	for i := range x {
		for j, col := range x[0] {
			if !skip[col] && x[i][j] != y[i][j] {
				t.Errorf("%s row %d %s: %q vs %q", filepath.Base(a), i, col, x[i][j], y[i][j])
			}
		}
	}
}

func scenarioBlock(t *testing.T, interest, run string) string {
	td, _ := filepath.Abs("../../testdata")
	b := "scenarios:\n  interest: " + filepath.ToSlash(filepath.Join(td, interest)) + "\n"
	if run != "" {
		b += "  run: " + run + "\n"
	}
	return b
}

// A product file with its scenario keys moved to the projection gives the
// same results, scenario by scenario, as the file on its own keys did,
// which no run reads now (TD1b): its run's outputs saved from the code
// before (run_scenarios/legacy_outputs.sha256, fda_three/).
func TestProjectionScenariosMatchLegacy(t *testing.T) {
	opts := func(proj string) Options {
		return Options{Projection: proj, Nonforfeiture: "none", Financials: "../../testdata/financials.yaml",
			Detail: "SP7_M60_A", PolicySummary: true, Out: t.TempDir()}
	}
	sums := savedSums(t, "../../testdata/run_scenarios/legacy_outputs.sha256")
	moved := opts(withScenarios(t, writeScenarioProjection(t, movedFDA(t)), scenarioBlock(t, "interest_scenarios_3.yaml", "all")))
	var movedLog bytes.Buffer
	moved.Log = &movedLog
	if err := Check(moved); err != nil {
		t.Fatal(err)
	}
	if err := Run(context.Background(), moved); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(movedLog.String(), "scenarios is deprecated") || strings.Contains(movedLog.String(), "scenario is deprecated") {
		t.Errorf("moved log has a scenario deprecation warning:\n%s", movedLog.String())
	}
	if !strings.Contains(movedLog.String(), "scenarios   interest ") {
		t.Errorf("moved log does not name the projection's scenarios:\n%s", movedLog.String())
	}

	for sc := 1; sc <= 3; sc++ {
		dir := fmt.Sprintf("scenario_%d", sc)
		for _, name := range []string{"aggregate_cashflows.csv", "income_statement_annual.csv", "balance_sheet_monthly.csv",
			"fda1/aggregate_cashflows.csv", "fda1/policy_summary.csv", "fda1/SP7_M60_A_cashflows.csv", "fda1/income_statement_monthly.csv"} {
			sameSum(t, sums, "fda_three/"+dir+"/"+name, fileSum(t, filepath.Join(moved.Out, dir, name)))
		}
		for _, name := range []string{"aggregate_summary.csv", "fda1/aggregate_summary.csv"} {
			sameSum(t, sums, "fda_three/"+dir+"/"+name+" (but the columns naming the files read)", summaryDigest(t, filepath.Join(moved.Out, dir, name)))
		}
	}
	for _, name := range []string{"scenario_summary.csv", "whole_life/aggregate_cashflows.csv"} {
		sameSum(t, sums, "fda_three/"+name, fileSum(t, filepath.Join(moved.Out, name)))
	}
	if _, err := os.Stat(filepath.Join(moved.Out, "scenario_1/whole_life")); err == nil {
		t.Error("the whole life line reads no scenario but was projected per scenario")
	}

	// The new columns: the files each group reads, by basename.
	rows := readCSV(t, filepath.Join(moved.Out, "scenario_2", "aggregate_summary.csv"))
	head := rows[0]
	if head[len(head)-3] != "scenario_interest_file" || head[len(head)-2] != "scenario_index_file" || head[len(head)-1] != "basis_format_version" {
		t.Fatalf("last columns %v", head[len(head)-3:])
	}
	got := map[string]string{}
	for _, r := range rows[1:] {
		got[r[0]] = r[len(r)-3] + "|" + r[len(r)-2]
	}
	if want := map[string]string{"ALL": "interest_scenarios_3.yaml|", "fda1": "interest_scenarios_3.yaml|", "whole_life": "|"}; !mapsEqual(got, want) {
		t.Errorf("scenario file columns %v, want %v", got, want)
	}
}

func mapsEqual(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

// The projection's run is the default; -scenarios overrides it, and a run
// of one number is a single run's layout on that scenario.
func TestProjectionScenarioRun(t *testing.T) {
	moved := movedFDA(t)
	opts := func(run, override string) Options {
		proj := withScenarios(t, writeScenarioProjection(t, moved), scenarioBlock(t, "interest_scenarios_3.yaml", run))
		return Options{Projection: withFixtureScenarios(t, proj), Nonforfeiture: "none", Financials: "none", Out: t.TempDir(), Scenarios: override}
	}

	all := opts("all", "")
	if err := Run(context.Background(), all); err != nil {
		t.Fatal(err)
	}
	over := opts("all", "2")
	if err := Run(context.Background(), over); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(over.Out, "scenario_2")); err != nil {
		t.Fatalf("-scenarios 2 over run: all wrote no scenario_2: %v", err)
	}
	for _, missing := range []string{"scenario_1", "scenario_3"} {
		if _, err := os.Stat(filepath.Join(over.Out, missing)); err == nil {
			t.Errorf("-scenarios 2 wrote %s", missing)
		}
	}
	sameFile(t, filepath.Join(all.Out, "scenario_2/fda1/aggregate_cashflows.csv"), filepath.Join(over.Out, "scenario_2/fda1/aggregate_cashflows.csv"))

	// run: 2 is one scenario: a single run's layout, on scenario 2.
	two := opts("2", "")
	if err := Run(context.Background(), two); err != nil {
		t.Fatal(err)
	}
	for _, missing := range []string{"scenario_2", "scenario_summary.csv"} {
		if _, err := os.Stat(filepath.Join(two.Out, missing)); err == nil {
			t.Errorf("run: 2 wrote %s", missing)
		}
	}
	sameFile(t, filepath.Join(all.Out, "scenario_2/fda1/aggregate_cashflows.csv"), filepath.Join(two.Out, "fda1/aggregate_cashflows.csv"))

	// The default run is scenario 1, as a line on its own scenario: 1.
	one := opts("", "")
	if err := Run(context.Background(), one); err != nil {
		t.Fatal(err)
	}
	sameFile(t, filepath.Join(all.Out, "scenario_1/fda1/aggregate_cashflows.csv"), filepath.Join(one.Out, "fda1/aggregate_cashflows.csv"))
}

// A projection that no line reads warns, and a scenario not in its file
// is an error.
func TestProjectionScenarioErrors(t *testing.T) {
	for _, run := range []string{"all", "1"} {
		quiet := withScenarios(t, writeScenarioProjection(t), scenarioBlock(t, "interest_scenarios_3.yaml", run))
		var log bytes.Buffer
		if err := Run(context.Background(), Options{Projection: withFixtureScenarios(t, quiet), Nonforfeiture: "none", Financials: "none", Log: &log}); err != nil {
			t.Fatalf("run %s: %v", run, err)
		}
		if !strings.Contains(log.String(), "warning") || !strings.Contains(log.String(), "reads them") && !strings.Contains(log.String(), "no line reads the projection's scenarios") {
			t.Errorf("run %s: no warning that nothing reads the scenarios:\n%s", run, log.String())
		}
	}

	bad := withScenarios(t, writeScenarioProjection(t, movedFDA(t)), scenarioBlock(t, "interest_scenarios_3.yaml", "all"))
	if err := Check(Options{Projection: withFixtureScenarios(t, bad), Nonforfeiture: "none", Financials: "none", Scenarios: "4"}); err == nil ||
		!strings.Contains(err.Error(), "scenarios: scenario 4 is not in") {
		t.Fatalf("-scenarios 4 on a 3-scenario projection: %v", err)
	}
}

// writeLadder writes an interest rate scenario file of n level scenarios,
// scenario k at 2% + k × 0.25%.
func writeLadder(t *testing.T, dir string, n int) string {
	t.Helper()
	var csv strings.Builder
	csv.WriteString("scenario,time,3m,5y,10y\n")
	for k := 1; k <= n; k++ {
		r := 0.02 + 0.0025*float64(k)
		fmt.Fprintf(&csv, "%d,0,%v,%v,%v\n", k, r, r, r)
	}
	name := fmt.Sprintf("ladder_%d", n)
	if err := os.WriteFile(filepath.Join(dir, name+".csv"), []byte(csv.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	layout := "name: ladder\nfile:\n  path: " + name + ".csv\nscenario: {column: scenario}\ntime: {column: time}\ntenors:\n" +
		"  - {tenor: 3m, column: 3m}\n  - {tenor: 5y, column: 5y}\n  - {tenor: 10y, column: 10y}\n"
	p := filepath.Join(dir, name+".yaml")
	if err := os.WriteFile(p, []byte(layout), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// One product file, unchanged, runs under three projection files over one
// base, on scenario sets of different sizes.
func TestOneProductThreeWorlds(t *testing.T) {
	dir := t.TempDir()
	base := writeScenarioProjection(t, movedFDA(t))
	for _, n := range []int{7, 9, 20} {
		ladder := writeLadder(t, dir, n)
		world := filepath.Join(dir, fmt.Sprintf("world_%d.yaml", n))
		body := "extends: " + filepath.ToSlash(base) + "\nvaluation_date: 2026-01-31\nhorizon_years: 30\ntime_step: monthly\nscenarios:\n  interest: " + filepath.ToSlash(ladder) + "\n  run: all\n"
		if err := os.WriteFile(world, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		o := Options{Projection: withFixtureScenarios(t, world), Nonforfeiture: "none", Financials: "none", Out: t.TempDir()}
		if err := Run(context.Background(), o); err != nil {
			t.Fatalf("%d scenarios: %v", n, err)
		}
		rows := readCSV(t, filepath.Join(o.Out, "scenario_summary.csv"))
		if len(rows) != 1+3*n { // fda1, whole_life and ALL in each scenario
			t.Fatalf("%d scenarios: %d summary rows", n, len(rows))
		}
		// A higher rate credits more: the scenarios really differ.
		first, last := readCSV(t, filepath.Join(o.Out, "scenario_1", "aggregate_summary.csv")), readCSV(t, filepath.Join(o.Out, fmt.Sprintf("scenario_%d", n), "aggregate_summary.csv"))
		if slices.Equal(first[1], last[1]) {
			t.Errorf("%d scenarios: scenario 1 and %d give the same results", n, n)
		}
	}
}

// An FIA reading both files: index strategies by name, the files named in
// the projection, the same results in every scenario as the file on its
// own keys gave (saved from the code before, run_scenarios/legacy_outputs.sha256, fia/).
func TestProjectionScenariosFIA(t *testing.T) {
	td, _ := filepath.Abs("../../testdata")
	dir := t.TempDir()
	raw, err := os.ReadFile(filepath.Join(td, "liability_assumptions_fia.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	// The new shape: no scenario keys, index: NAME.
	var kept []string
	for _, l := range strings.Split(string(raw), "\n") {
		k := strings.TrimSpace(l)
		if strings.HasPrefix(k, "interest_scenarios:") || strings.HasPrefix(k, "index_scenarios:") || strings.HasPrefix(k, "scenario: ") {
			continue
		}
		kept = append(kept, l)
	}
	text := strings.Join(kept, "\n")
	text = strings.ReplaceAll(strings.ReplaceAll(text, "index: {scenario: SP500}", "index: SP500"), "index: {scenario: NDX}", "index: NDX")
	text = strings.ReplaceAll(text, "../tables/", filepath.ToSlash(filepath.Join(td, "../tables"))+"/")
	moved := filepath.Join(dir, "fia_moved.yaml")
	if err := os.WriteFile(moved, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	line := func(basis string) string {
		return "valuation_date: 2026-01-31\nhorizon_years: 30\ntime_step: monthly\nlines_of_business:\n" +
			"  - {name: fia, product: fia, inforce: " + filepath.Join(td, "modelpoints_fia.csv") + ", inforce_layout: " + filepath.Join(td, "inforce/actuarigo_fia.yaml") +
			", assumptions: " + basis + "}\n"
	}
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	sums := savedSums(t, "../../testdata/run_scenarios/legacy_outputs.sha256")
	proj := write("moved.yaml", line(moved)+"scenarios:\n  interest: "+filepath.Join(td, "interest_scenarios_3.yaml")+"\n  index: "+filepath.Join(td, "index_scenarios.yaml")+"\n  run: all\n")
	now := Options{Projection: proj, Nonforfeiture: "none", Financials: "none", Out: t.TempDir(), PolicySummary: true}
	var log bytes.Buffer
	now.Log = &log
	if err := Run(context.Background(), now); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(log.String(), "deprecated") {
		t.Errorf("moved log has a deprecation warning:\n%s", log.String())
	}
	for sc := 1; sc <= 3; sc++ {
		d := fmt.Sprintf("scenario_%d", sc)
		for _, name := range []string{"aggregate_cashflows.csv", "fia/aggregate_cashflows.csv", "fia/policy_summary.csv"} {
			sameSum(t, sums, "fia/"+d+"/"+name, fileSum(t, filepath.Join(now.Out, d, name)))
		}
		sameSum(t, sums, "fia/"+d+"/fia/aggregate_summary.csv (but the columns naming the files read)", summaryDigest(t, filepath.Join(now.Out, d, "fia/aggregate_summary.csv")))
	}
	rows := readCSV(t, filepath.Join(now.Out, "scenario_1", "fia", "aggregate_summary.csv"))
	if r := rows[1]; r[len(r)-3] != "interest_scenarios_3.yaml" || r[len(r)-2] != "index_scenarios.yaml" {
		t.Errorf("scenario file columns %v", r[len(r)-3:])
	}
}

// The FIA adjustment is the line's only scenario-dependent assumption.
func TestRunFIAMVAScenarios(t *testing.T) {
	td, _ := filepath.Abs("../../testdata")
	dir := t.TempDir()
	write := func(name, text string) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	base := write("basis.yaml", fmt.Sprintf(`format_version: 2
extends: %s
fixed_indexed_annuity:
  strategies:
    - {name: SP500_CAP, method: specified, term_months: 12, credit_by_policy_year: [0.02]}
  contract:
    minimum_cash_value: ~
    market_value_adjustment: {period_months: 120, reference_rate: 0.05, market_rate: {tenor: 5y}}
`, filepath.ToSlash(filepath.Join(td, "liability_assumptions_fia.yaml"))))
	data, err := os.ReadFile(filepath.Join(td, "modelpoints_fia.csv"))
	if err != nil {
		t.Fatal(err)
	}
	firstRecord := strings.SplitN(string(data), "\n", 3)
	inforce := write("inforce.csv", firstRecord[0]+"\n"+firstRecord[1]+"\n")
	p := write("projection.yaml", fmt.Sprintf(`valuation_date: 2026-01-31
horizon_years: 2
time_step: monthly
scenarios:
  interest: %s
  run: 2,3
lines_of_business:
  - {name: fia_mva, product: fia, inforce: %s, inforce_layout: %s, assumptions: %s}
`, filepath.ToSlash(filepath.Join(td, "interest_scenarios_3.yaml")), inforce,
		filepath.ToSlash(filepath.Join(td, "inforce/actuarigo_fia.yaml")), base))
	out := t.TempDir()
	if err := Run(context.Background(), Options{Projection: withFixtureScenarios(t, p), Nonforfeiture: "none", Financials: "none", Out: out, Detail: "all"}); err != nil {
		t.Fatal(err)
	}
	for _, sc := range []int{2, 3} {
		rows := readCSV(t, filepath.Join(out, fmt.Sprintf("scenario_%d", sc), "fia_mva", "ONE_M60_cashflows.csv"))
		mva := slices.Index(rows[0], "mva")
		if mva < 0 || len(rows) < 14 {
			t.Fatalf("scenario %d has no month 13 MVA", sc)
		}
		value, err := strconv.ParseFloat(rows[13][mva], 64)
		if err != nil || (sc == 2 && value >= 0) || (sc == 3 && value <= 0) {
			t.Errorf("scenario %d month 13 MVA = %v (%v), want negative at 7%% and positive at 3%%", sc, value, err)
		}
	}
}
