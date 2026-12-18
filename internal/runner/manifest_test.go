package runner

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/store"
)

// manifestRun runs two lines (preneed, with a treaty and its table; an
// FDA) with the statements and returns the options and the testdata folder.
func manifestRun(t *testing.T) (Options, string) {
	t.Helper()
	td, _ := filepath.Abs("../../testdata")
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	write("projection.yaml", "valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\n"+
		"scenarios:\n  interest: "+td+"/interest_scenarios.yaml\n  run: 1\n"+
		"lines_of_business:\n"+
		"  - name: preneed\n    product: preneed\n    inforce: "+td+"/modelpoints.csv\n    inforce_layout: "+td+"/inforce/actuarigo_standard.yaml\n"+
		"    assumptions: "+td+"/liability_assumptions.yaml\n    reinsurance: "+td+"/reinsurance_preneed.yaml\n    reserve_method: pv_cash_flows\n"+
		"  - name: fda_glwb\n    product: fda\n    inforce: "+td+"/modelpoints_fda_glwb.csv\n    inforce_layout: "+td+"/inforce/actuarigo_fda_glwb.yaml\n"+
		"    assumptions: "+td+"/fda_glwb.yaml\n    nonforfeiture: none\n    reserve_method: pv_cash_flows\n")
	write("sensitivities.yaml", "sensitivities:\n  - name: mort_up_10\n    lines:\n      preneed: "+td+"/sens/preneed_mort_up_10.yaml\n")
	run := write("run.yaml", "projection: projection.yaml\nnonforfeiture: "+td+"/nonforfeiture/preneed_us_snfl.yaml\n"+
		"financials: "+td+"/financials.yaml\nsensitivities: sensitivities.yaml\nout: out\nworkers: 1\n")
	rf, err := LoadRunFile(run)
	if err != nil {
		t.Fatal(err)
	}
	o := rf.Options(run)
	var log bytes.Buffer
	o.Log = &log
	if err := Run(context.Background(), o); err != nil {
		t.Fatalf("%v\n%s", err, log.String())
	}
	return o, td
}

func hashOfFile(t *testing.T, m *Manifest, path string) store.Hash {
	t.Helper()
	abs, _ := filepath.Abs(path)
	for _, in := range m.Inputs {
		if in.File == abs {
			return in.Hash
		}
	}
	t.Fatalf("%s is not an input of the manifest", path)
	return ""
}

func resultByID(t *testing.T, m *Manifest, id string) ManifestResult {
	t.Helper()
	for _, r := range m.Results {
		if r.ID == id {
			return r
		}
	}
	t.Fatalf("no result %s in %v", id, m.Results)
	return ManifestResult{}
}

// The manifest's inputs are run_inputs.csv's files and hashes; each line
// reads its own files and not another line's; the company result uses
// every line; Invalidated follows reads and uses.
func TestRunManifest(t *testing.T) {
	o, td := manifestRun(t)
	m, err := ReadManifest(o.Out)
	if err != nil {
		t.Fatal(err)
	}
	rows, _ := readInputs(t, o.Out)
	csvInputs := map[string]string{}
	for _, r := range rows[3:] { // after the program, started and finished rows
		csvInputs[r[1]] = r[4]
	}
	if len(m.Inputs) != len(csvInputs) {
		t.Errorf("manifest lists %d inputs, run_inputs.csv %d", len(m.Inputs), len(csvInputs))
	}
	for _, in := range m.Inputs {
		if csvInputs[in.File] != string(in.Hash) {
			t.Errorf("%s: manifest hash %s, run_inputs.csv %s", in.File, in.Hash, csvInputs[in.File])
		}
	}

	pre, fda := resultByID(t, m, "line/preneed/scenario/1"), resultByID(t, m, "line/fda_glwb/scenario/1")
	co := resultByID(t, m, "company/scenario/1")
	has := func(r ManifestResult, file string) bool {
		return slices.Contains(r.Reads, hashOfFile(t, m, filepath.Join(td, file)))
	}
	for _, f := range []string{"modelpoints.csv", "inforce/actuarigo_standard.yaml", "liability_assumptions.yaml", "yrt_rates_made_up.csv", "../tables/USA_Mortality/2015_preneed_basic_alb.csv"} {
		if !has(pre, f) {
			t.Errorf("preneed does not read %s", f)
		}
		if has(fda, f) && f != "liability_assumptions.yaml" && f != "../tables/USA_Mortality/2015_preneed_basic_alb.csv" {
			t.Errorf("fda_glwb reads %s", f)
		}
	}
	if has(pre, "modelpoints_fda_glwb.csv") || has(pre, "fda_glwb.yaml") || !has(fda, "modelpoints_fda_glwb.csv") || !has(fda, "fda_glwb.yaml") {
		t.Errorf("lines read each other's files: preneed %v, fda %v", pre.Reads, fda.Reads)
	}
	if !slices.Contains(co.Uses, pre.ID) || !slices.Contains(co.Uses, fda.ID) {
		t.Errorf("company uses %v, want both lines", co.Uses)
	}
	if !has(co, "financials.yaml") || has(pre, "financials.yaml") {
		t.Error("financials.yaml should be read by the company result only")
	}

	// A table only the preneed line reads: that line, the company, and what
	// uses them (the sensitivity's company and its preneed line read it too).
	got := m.Invalidated(map[store.Hash]bool{hashOfFile(t, m, filepath.Join(td, "yrt_rates_made_up.csv")): true})
	for _, id := range []string{"line/preneed/scenario/1", "company/scenario/1"} {
		if !slices.Contains(got, id) {
			t.Errorf("a changed treaty table does not invalidate %s: %v", id, got)
		}
	}
	if slices.Contains(got, "line/fda_glwb/scenario/1") {
		t.Errorf("a changed preneed table invalidates the fda line: %v", got)
	}
	// The financials file: the company result only.
	got = m.Invalidated(map[store.Hash]bool{hashOfFile(t, m, filepath.Join(td, "financials.yaml")): true})
	if !slices.Contains(got, "company/scenario/1") || slices.Contains(got, "line/preneed/scenario/1") || slices.Contains(got, "line/fda_glwb/scenario/1") {
		t.Errorf("a changed financials file invalidates %v", got)
	}
	// A sensitivity's override: that sensitivity's preneed line and company only.
	got = m.Invalidated(map[store.Hash]bool{hashOfFile(t, m, filepath.Join(td, "sens/preneed_mort_up_10.yaml")): true})
	want := []string{"sensitivity/mort_up_10/line/preneed/scenario/1", "sensitivity/mort_up_10/company/scenario/1"}
	if !slices.Equal(got, want) {
		t.Errorf("a changed override invalidates %v, want %v", got, want)
	}
	if got := m.Invalidated(nil); len(got) != 0 {
		t.Errorf("nothing changed, yet %v", got)
	}
}

// An asset holdings file is read by the company build only.
func TestRunManifestHoldings(t *testing.T) {
	dir := poolModel(t)
	o := poolOptions(t, dir)
	o.Out = t.TempDir()
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	m, err := ReadManifest(o.Out)
	if err != nil {
		t.Fatal(err)
	}
	got := m.Invalidated(map[store.Hash]bool{hashOfFile(t, m, filepath.Join(dir, "a.csv")): true})
	if len(got) != 1 || !strings.HasPrefix(got[0], "company/") {
		t.Errorf("a changed holdings file invalidates %v, want the company result only", got)
	}
}
