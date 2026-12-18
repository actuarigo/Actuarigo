package runner

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/internal/layout"
)

// A run whose in-force file lacks columns its format names records each
// once in its log (the command line's output; the app's run_log.txt) and in
// its run_manifest.yaml: read from the column headed with the
// input's own name, the format's value for a blank with the value, or
// blank. The run goes on.
func TestRunLogAbsentColumns(t *testing.T) {
	td, _ := filepath.Abs("../../testdata")
	dir := t.TempDir()
	raw, err := os.ReadFile(filepath.Join(td, "inforce", "actuarigo_fda.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	lay := string(raw)
	for _, r := range [][2]string{
		{"modal_premium:      {column: modal_premium}", "modal_premium:      {column: single_premium}"},
		{"cohort:             {column: cohort}", "cohort:             {column: cohort}\n  smoker:             {column: SMK, blank: nonsmoker}\n  uw_class:           {column: CLS}"},
	} {
		if !strings.Contains(lay, r[0]) {
			t.Fatalf("not the FDA format the test knows: %s", r[0])
		}
		lay = strings.Replace(lay, r[0], r[1], 1)
	}
	layPath := filepath.Join(dir, "fda_kept.yaml")
	os.WriteFile(layPath, []byte(lay), 0o644)
	proj := "valuation_date: 2026-01-31\nhorizon_years: 10\ntime_step: monthly\nlines_of_business:\n" +
		"  - {name: fda, product: fda, inforce: " + td + "/modelpoints_fda.csv, inforce_layout: " + layPath + ", assumptions: " + td + "/liability_assumptions_fda.yaml}\n"
	p := filepath.Join(dir, "projection.yaml")
	os.WriteFile(p, []byte(proj), 0o644)
	var log strings.Builder
	out := filepath.Join(dir, "out")
	o := Options{Projection: withFixtureScenarios(t, p), Nonforfeiture: "none", Financials: "none", Out: out, Workers: 2, Log: &log}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"note        fda: the in-force file has no column \"single_premium\" (Premium): read from its column \"modal_premium\"\n",
		"warning     fda: the in-force file has no column \"SMK\" (Smoker status): every record reads the format's value for a blank, nonsmoker\n",
		"warning     fda: the in-force file has no column \"CLS\" (Underwriting class): read blank\n",
	} {
		if n := strings.Count(log.String(), want); n != 1 {
			t.Errorf("%q in the run log %d times, want once:\n%s", want, n, log.String())
		}
	}
	// The run's own output folder keeps the record: run_manifest.yaml.
	m, err := ReadManifest(out)
	if err != nil {
		t.Fatal(err)
	}
	inforce := td + "/modelpoints_fda.csv"
	want := []ManifestAbsent{
		{Of: "fda", File: inforce, Input: "modal_premium", Column: "single_premium", Reads: "column modal_premium"},
		{Of: "fda", File: inforce, Input: "smoker", Column: "SMK", Reads: "the format's value for a blank, nonsmoker"},
		{Of: "fda", File: inforce, Input: "uw_class", Column: "CLS", Reads: "blank"},
	}
	if !slices.Equal(m.AbsentColumns, want) {
		t.Errorf("the manifest's absent columns:\n%+v\nwant\n%+v", m.AbsentColumns, want)
	}
}

// A run whose files have every column writes no absent_columns key: its
// manifest is as before.
func TestManifestNoAbsentColumns(t *testing.T) {
	out := t.TempDir()
	o := Options{Projection: withFixtureScenarios(t, writeProjection(t, "fda", "liability_assumptions_fda.yaml")), Nonforfeiture: "none", Financials: "none", Out: out}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(out, ManifestFile))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "absent_columns") {
		t.Errorf("a run with every column records absent columns:\n%s", raw)
	}
}

// The strategy's universe file: once, under the strategy, in the run log.
func TestPrintPoolUniverseAbsent(t *testing.T) {
	a := &assets.Config{Pool: &assets.PoolInfo{Strategy: &assets.StrategyInfo{Name: "mix", SourceFiles: []string{"mix.yaml"},
		Universe: &assets.FileInfo{Role: "universe", File: "/m/u.csv", Layout: "u_format.yaml", Absent: []layout.AbsentColumn{{Name: "spread", Heading: "SPRD_Q4", ReadFrom: "spread"}}}}}}
	var b strings.Builder
	printPool(&b, a, nil)
	want := "note        strategy mix: the universe file u.csv has no column \"SPRD_Q4\" (Spread): read from its column \"spread\"\n"
	if strings.Count(b.String(), want) != 1 {
		t.Errorf("want %q once in:\n%s", want, b.String())
	}
	if got := poolAbsent(a); len(got) != 1 || got[0].File != "/m/u.csv" {
		t.Errorf("the pool's records %+v", got)
	}
}

// A linked new-sales line reads its parent's in-force file for the values
// its cells inherit, through the parent's format: a column the file lacks
// is recorded under the linked line too, once, in the run log and the
// manifest.
func TestRunLogAbsentColumnsInherited(t *testing.T) {
	td, _ := filepath.Abs("../../testdata")
	dir := t.TempDir()
	raw, err := os.ReadFile(filepath.Join(td, "inforce", "actuarigo_fda.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	lay := strings.Replace(string(raw), "plan_code:          {column: plan_code}", "plan_code:          {column: PLAN_Q4}", 1)
	if lay == string(raw) {
		t.Fatal("not the FDA format the test knows")
	}
	layPath := filepath.Join(dir, "fda_kept.yaml")
	os.WriteFile(layPath, []byte(lay), 0o644)
	plan := "issues: [{from: 2026-02, to: 2026-04, policies_per_month: 1000}]\nmix:\n  splits:\n    modal_premium: {40000: 1}\n"
	os.WriteFile(filepath.Join(dir, "sales_fda_nb.yaml"), []byte(plan), 0o644)
	proj := "valuation_date: 2026-01-31\nhorizon_years: 10\ntime_step: monthly\nlines_of_business:\n" +
		"  - {name: fda, product: fda, inforce: " + td + "/modelpoints_fda.csv, inforce_layout: " + layPath + ", assumptions: " + td + "/liability_assumptions_fda.yaml}\n" +
		"  - {name: fda_nb, new_sales_of: fda, new_business: sales_fda_nb.yaml}\n"
	p := filepath.Join(dir, "projection.yaml")
	os.WriteFile(p, []byte(proj), 0o644)
	var log strings.Builder
	out := filepath.Join(dir, "out")
	o := Options{Projection: withFixtureScenarios(t, p), Nonforfeiture: "none", Financials: "none", Out: out, Log: &log}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"note        fda: the in-force file has no column \"PLAN_Q4\" (Plan code): read from its column \"plan_code\"\n",
		"note        fda_nb: the in-force file of fda (its new sales take what they do not give from it) has no column \"PLAN_Q4\" (Plan code): read from its column \"plan_code\"\n",
	} {
		if n := strings.Count(log.String(), want); n != 1 {
			t.Errorf("%q in the run log %d times, want once:\n%s", want, n, log.String())
		}
	}
	m, err := ReadManifest(out)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.AbsentColumns) != 2 || m.AbsentColumns[1].Of != "fda_nb" {
		t.Errorf("the manifest's absent columns: %+v", m.AbsentColumns)
	}
}

// A holdings file that lacks a column its format names is recorded once
// in the run log, under its portfolio and class, with what the field read.
func TestRunLogAbsentHoldingsColumn(t *testing.T) {
	root := t.TempDir()
	model := filepath.Join(root, "testdata", "examples_legacy", "assets_coverage")
	os.MkdirAll(filepath.Dir(model), 0o755)
	if out, err := exec.Command("cp", "-R", "../../testdata/examples_legacy/assets_coverage", filepath.Dir(model)).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	tables, _ := filepath.Abs("../../tables")
	if err := os.Symlink(tables, filepath.Join(root, "tables")); err != nil {
		t.Fatal(err)
	}
	lay := filepath.Join(model, "formats", "assets", "coverage_mortgages.yaml")
	raw, err := os.ReadFile(lay)
	if err != nil || !strings.Contains(string(raw), "ltv: {column: ltv}") {
		t.Fatalf("not the coverage format the test knows (%v)", err)
	}
	os.WriteFile(lay, []byte(strings.Replace(string(raw), "ltv: {column: ltv}", "ltv: {column: ltv_q4}", 1)), 0o644)
	// The file heads the column LTV_PCT: no column is headed ltv either.
	csvPath := filepath.Join(model, "assets", "mortgages.csv")
	body, _ := os.ReadFile(csvPath)
	head, rest, _ := strings.Cut(string(body), "\n")
	os.WriteFile(csvPath, []byte(strings.Replace(head, ",ltv,", ",LTV_PCT,", 1)+"\n"+rest), 0o644)
	run := filepath.Join(model, "run.yaml")
	rf, err := LoadRunFile(run)
	if err != nil {
		t.Fatal(err)
	}
	o := rf.Options(run)
	var log strings.Builder
	o.Out, o.Log = filepath.Join(root, "out"), &log
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	want := "warning     coverage Commercial mortgage loans: the holdings file mortgages.csv has no column \"ltv_q4\" (Loan to value): read blank\n"
	if n := strings.Count(log.String(), want); n != 1 {
		t.Errorf("%q in the run log %d times, want once:\n%s", want, n, log.String())
	}
	m, err := ReadManifest(o.Out)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.AbsentColumns) != 1 || m.AbsentColumns[0] != (ManifestAbsent{Of: "coverage Commercial mortgage loans", File: csvPath, Input: "ltv", Column: "ltv_q4", Reads: "blank"}) {
		t.Errorf("the manifest's absent columns: %+v", m.AbsentColumns)
	}
}

// A close's header pass (Model.AbsentLines) records the strategy's
// purchase universe file, once under the strategy, as it records the
// class files: a close served from its caches never loads the pool.
func TestModelAbsentLinesUniverse(t *testing.T) {
	root := t.TempDir()
	model := filepath.Join(root, "testdata", "examples_legacy", "assets_coverage")
	os.MkdirAll(filepath.Dir(model), 0o755)
	if out, err := exec.Command("cp", "-R", "../../testdata/examples_legacy/assets_coverage", filepath.Dir(model)).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	tables, _ := filepath.Abs("../../tables")
	if err := os.Symlink(tables, filepath.Join(root, "tables")); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(model, "strategies")
	strat := filepath.Join(dir, "coverage_fixed.yaml")
	raw, err := os.ReadFile(strat)
	if err != nil {
		t.Fatal(err)
	}
	s := string(raw)
	i, j := strings.Index(s, "weights: {corp_a_10y"), strings.Index(s, "spreads: {table:")
	if i < 0 || j < i {
		t.Fatal("not the coverage strategy the test knows")
	}
	s = s[:i] + "shortfall: sell_shortest\nuniverse: {file: universe.csv, layout: universe_format.yaml}\n\n" + s[j:]
	os.WriteFile(strat, []byte(s), 0o644)
	os.WriteFile(filepath.Join(dir, "universe.csv"), []byte("name,term_years,frequency,rating,spread,weight\ncorp_a_10y,10,2,A,0.01,0.6\ncorp_bbb_5y,5,2,BBB,0.015,0.4\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "universe_format.yaml"), []byte("name: universe\nrecord: purchase_universe\nfile: {type: delimited, delimiter: \",\", header: true}\nfields:\n"+
		"  name: {column: name}\n  term_years: {column: term_years}\n  frequency: {column: frequency}\n  rating: {column: rating}\n  spread: {column: SPRD_Q4}\n  weight: {column: weight}\n"), 0o644)
	run := filepath.Join(model, "run.yaml")
	rf, err := LoadRunFile(run)
	if err != nil {
		t.Fatal(err)
	}
	o := rf.Options(run)
	o.Out = filepath.Join(root, "out")
	m, err := LoadModel(o)
	if err != nil {
		t.Fatal(err)
	}
	want := "note        strategy coverage_fixed: the universe file universe.csv has no column \"SPRD_Q4\" (Spread): read from its column \"spread\""
	if got := m.AbsentLines(); slices.Index(got, want) < 0 || len(got) != 1 {
		t.Errorf("the close's lines %q, want %q once", got, want)
	}
}

// A list field's entry whose column the file lacks reads the list's value
// for a blank: the run log and the manifest say that value, not blank.
func TestAbsentRecordListEntryBlank(t *testing.T) {
	r := absentOf("fia", "in-force file", "/m/fia.csv", []layout.AbsentColumn{{Name: "strategy_values", Heading: "SV2", Blank: "7"}})[0]
	if want := "warning     fia: the in-force file has no column \"SV2\" (Strategy values): every record reads the format's value for a blank, 7"; r.line() != want {
		t.Errorf("the log line %q, want %q", r.line(), want)
	}
	in := &runInputs{}
	in.noteAbsent(r)
	m := in.buildManifest(runRecord{}, nil, 1)
	if want := []ManifestAbsent{{Of: "fia", File: "/m/fia.csv", Input: "strategy_values", Column: "SV2", Reads: "the format's value for a blank, 7"}}; !slices.Equal(m.AbsentColumns, want) {
		t.Errorf("the manifest's absent columns %+v, want %+v", m.AbsentColumns, want)
	}
}
