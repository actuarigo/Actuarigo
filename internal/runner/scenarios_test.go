package runner

import (
	"bytes"
	"context"
	"encoding/csv"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func TestParseScenarios(t *testing.T) {
	for _, c := range []struct {
		spec string
		all  bool
		want []int
		err  string
	}{
		{"1", false, []int{1}, ""},
		{" 1-3, 7 ", false, []int{1, 2, 3, 7}, ""},
		{"3,1-3", false, []int{3, 1, 2}, ""},
		{"ALL", true, nil, ""},
		{"0", false, nil, "must be a scenario number"},
		{"1-", false, nil, "must be a scenario number"},
		{"x", false, nil, "must be a scenario number"},
		{"3-1", false, nil, "runs backwards"},
		{"1,,2", false, nil, "must be a scenario number"},
	} {
		all, got, err := parseScenarios(c.spec)
		switch {
		case c.err != "":
			if err == nil || !strings.Contains(err.Error(), c.err) {
				t.Errorf("%q: got error %v, want %q", c.spec, err, c.err)
			}
		case err != nil:
			t.Errorf("%q: %v", c.spec, err)
		case all != c.all || !reflect.DeepEqual(got, c.want):
			t.Errorf("%q: got %v %v, want %v %v", c.spec, all, got, c.all, c.want)
		}
	}
}

// writeScenarioProjection writes a projection YAML with a whole life line
// (which reads no scenario; its basis elects reduced paid-up, so it has the
// SNFL nonforfeiture basis of its own) and FDA lines on the given
// assumptions files.
func writeScenarioProjection(t *testing.T, fda ...string) string {
	t.Helper()
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	body := `valuation_date: 2026-01-31
horizon_years: 30
time_step: monthly
lines_of_business:
  - name: whole_life
    product: whole_life
    inforce: ` + filepath.Join(td, "modelpoints_wl.csv") + `
    inforce_layout: ` + filepath.Join(td, "inforce/actuarigo_standard.yaml") + `
    assumptions: ` + filepath.Join(td, "liability_assumptions_wl.yaml") + `
    nonforfeiture: ` + filepath.Join(td, "nonforfeiture/preneed_us_snfl.yaml") + `
`
	for i, basis := range fda {
		if !filepath.IsAbs(basis) {
			basis = filepath.Join(td, basis)
		}
		body += `  - name: fda` + string(rune('1'+i)) + `
    product: fda
    inforce: ` + filepath.Join(td, "modelpoints_fda.csv") + `
    inforce_layout: ` + filepath.Join(td, "inforce/actuarigo_fda.yaml") + `
    assumptions: ` + basis + `
`
	}
	p := filepath.Join(t.TempDir(), "projection.yaml")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// writeAssetProjection is writeScenarioProjection on an asset model of
// testdata/asset_models (extendAssetModel).
func writeAssetProjection(t *testing.T, model string, fda ...string) string {
	t.Helper()
	return withFixtureScenarios(t, extendAssetModel(t, writeScenarioProjection(t, fda...), model))
}

// extendAssetModel makes the projection file p extend an asset model of
// testdata/asset_models (model: trading or scaled), so it reads that
// model's interest rate scenarios and lists its asset portfolios and
// strategies, actuarigo upgrade's conversion of the old single asset files
// (TD1c). It returns p.
func extendAssetModel(t *testing.T, p, model string) string {
	t.Helper()
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	td, _ := filepath.Abs("../../testdata")
	body := strings.Replace(string(raw), "time_step: monthly\n", "time_step: monthly\nextends: "+filepath.Join(td, "asset_models", model+".yaml")+"\n", 1)
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func readCSV(t *testing.T, path string) [][]string {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

// A multi-scenario run writes each scenario's results, projects a line that
// reads no scenario once, and gives scenario 1 exactly the results of a
// single run on the basis' own scenario (1).
func TestRunScenarios(t *testing.T) {
	proj := writeScenarioProjection(t, "fda_three_scenarios.yaml")
	base := Options{Projection: withFixtureScenarios(t, proj), Nonforfeiture: "none", Financials: "../../testdata/financials.yaml",
		Detail: "SP7_M60_A", PolicySummary: true}

	single := base
	single.Out = t.TempDir()
	if err := Run(context.Background(), single); err != nil {
		t.Fatal(err)
	}
	multi := base
	multi.Out, multi.Scenarios = t.TempDir(), "all"
	if err := Check(multi); err != nil {
		t.Fatal(err)
	}
	if err := Run(context.Background(), multi); err != nil {
		t.Fatal(err)
	}

	same := func(a, b string) {
		t.Helper()
		x, err1 := os.ReadFile(a)
		y, err2 := os.ReadFile(b)
		if err1 != nil || err2 != nil {
			t.Fatal(err1, err2)
		}
		if !bytes.Equal(x, y) {
			t.Errorf("%s and %s differ", a, b)
		}
	}
	for _, name := range []string{"aggregate_cashflows.csv", "aggregate_summary.csv", "income_statement_annual.csv", "balance_sheet_monthly.csv",
		"fda1/aggregate_cashflows.csv", "fda1/policy_summary.csv", "fda1/SP7_M60_A_cashflows.csv", "fda1/income_statement_monthly.csv"} {
		same(filepath.Join(single.Out, name), filepath.Join(multi.Out, "scenario_1", name))
	}
	for _, name := range []string{"aggregate_cashflows.csv", "policy_summary.csv"} {
		same(filepath.Join(single.Out, "whole_life", name), filepath.Join(multi.Out, "whole_life", name))
	}
	for _, missing := range []string{"scenario_1/whole_life", "scenario_4", "fda1"} {
		if _, err := os.Stat(filepath.Join(multi.Out, missing)); err == nil {
			t.Errorf("%s should not be written", missing)
		}
	}

	rows := readCSV(t, filepath.Join(multi.Out, "scenario_summary.csv"))
	if len(rows) != 1+3*3 {
		t.Fatalf("%d rows in scenario_summary.csv, want a header and 3 scenarios × (2 lines + ALL)", len(rows))
	}
	col := func(name string) int {
		for i, h := range rows[0] {
			if h == name {
				return i
			}
		}
		t.Fatalf("no column %s", name)
		return 0
	}
	sc, group, reads, pv := col("scenario"), col("group"), col("reads_scenario"), col("pv_outgo_less_premiums")
	byKey := map[string][]string{}
	for _, r := range rows[1:] {
		byKey[r[sc]+"/"+r[group]] = r
	}
	if r := byKey["1/whole_life"]; r == nil || r[reads] != "N" || r[pv] != byKey["3/whole_life"][pv] {
		t.Errorf("whole_life should read no scenario and be the same in each: %v / %v", r, byKey["3/whole_life"])
	}
	// Scenario 2 rises to 7% and 3 falls to 3%: more is credited, and so
	// more paid out, in 2.
	fdaPV := func(sc string) float64 {
		x, err := strconv.ParseFloat(byKey[sc+"/fda1"][pv], 64)
		if err != nil {
			t.Fatal(err)
		}
		return x
	}
	if byKey["2/fda1"][reads] != "Y" || !(fdaPV("2") > fdaPV("1") && fdaPV("1") > fdaPV("3")) {
		t.Errorf("fda1 PV outgo less premiums by scenario: %s, %s, %s", byKey["1/fda1"][pv], byKey["2/fda1"][pv], byKey["3/fda1"][pv])
	}
	if byKey["1/ALL"][col("end_capital_and_surplus")] == "" {
		t.Error("statements are on, so the total's end surplus should be given")
	}
}

func TestScenarioErrors(t *testing.T) {
	for _, c := range []struct {
		fda       []string
		scenarios string
		want      string
	}{
		{nil, "1", "no line in this run reads the interest rate scenarios"},
		{[]string{"fda_three_scenarios.yaml"}, "1-x", "must be a scenario number"},
	} {
		o := Options{Projection: withFixtureScenarios(t, writeScenarioProjection(t, c.fda...)), Nonforfeiture: "none", Financials: "none",
			Out: t.TempDir(), Scenarios: c.scenarios}
		for name, err := range map[string]error{"Check": Check(o), "Run": Run(context.Background(), o)} {
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("%s %s on %v: got %v, want %q", name, c.scenarios, c.fda, err, c.want)
			}
		}
		if entries, _ := os.ReadDir(o.Out); len(entries) != 0 {
			t.Errorf("%s on %v: wrote %d entries before failing", c.scenarios, c.fda, len(entries))
		}
	}
}

// A run file keeps its scenarios, and leaves the key out when blank.
func TestRunFileScenarios(t *testing.T) {
	path := filepath.Join(t.TempDir(), "run.yaml")
	rf := DefaultRunFile()
	if err := SaveRunFile(path, rf); err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(path); bytes.Contains(raw, []byte("scenarios")) {
		t.Errorf("a blank scenarios key was written:\n%s", raw)
	}
	rf.Scenarios = "1-3,7"
	if err := SaveRunFile(path, rf); err != nil {
		t.Fatal(err)
	}
	got, err := LoadRunFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.Scenarios != "1-3,7" || got.Options(path).Scenarios != "1-3,7" {
		t.Errorf("got %q, options %q", got.Scenarios, got.Options(path).Scenarios)
	}
}

// Check reports a scenario list it cannot read even when other inputs fail
// to load too.
func TestCheckParsesScenariosFirst(t *testing.T) {
	err := Check(Options{Projection: filepath.Join(t.TempDir(), "missing.yaml"), Scenarios: "1-x"})
	if err == nil || !strings.Contains(err.Error(), "must be a scenario number") || !strings.Contains(err.Error(), "missing.yaml") {
		t.Fatalf("Check = %v, want the scenario error and the missing projection", err)
	}
}
