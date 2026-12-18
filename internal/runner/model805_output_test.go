package runner

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// A line setting a Model 805 option gets one note that the options are
// unvetted, pointing to the Simplifications; a line setting none, none.
func TestModel805Note(t *testing.T) {
	line := projection.Line{Name: "fda", Product: projection.ProductFDA}
	b := &assumptions.Basis{AccountValue: &assumptions.AccountValue{}}
	b.AccountValue.MinimumCashValue.PremiumPct = assumptions.Flat(0.875)
	if n := model805Note(line, b); n != "" {
		t.Errorf("no Model 805 option: %q", n)
	}
	b.AccountValue.MinimumCashValue.FeeTiming = assumptions.FeeStartOfYear
	if n := model805Note(line, b); !strings.Contains(n, "fda: the minimum cash value's Model 805 options: "+yamlx.UnvettedNote) {
		t.Errorf("note %q", n)
	}
}

// Model 805 Section 6: the run log warns once per line when a deferred
// annuity's guaranteed cash value schedule falls below the minimum, naming
// the record and the policy month; nothing without.
func TestSection6Warning(t *testing.T) {
	line := projection.Line{Name: "fda", Product: projection.ProductFDA}
	if w := section6Warning(line, &projection.Aggregate{}); w != "" {
		t.Errorf("none short: %q", w)
	}
	total := &projection.Aggregate{Section6Shortfall: &projection.CellTally{Cells: 1, FirstCells: []string{"SP7 at policy month 36"}, Policies: 50}}
	want := "warning     fda: 50.00 policies in 1 record (SP7 at policy month 36) have a guaranteed cash value below the Model 805 Section 6 minimum"
	if w := section6Warning(line, total); !strings.Contains(w, want) {
		t.Errorf("warning %q, want %q", w, want)
	}
}

// A line whose basis extends a base in another folder, the base naming a
// Model 805 CMT series and redetermination series relative to itself: the
// run reads the base's series, lists both in run_inputs.csv as tables, and
// the line's run log has the Model 805 note.
func TestModel805RunInputs(t *testing.T) {
	td, _ := filepath.Abs("../../testdata")
	tables, _ := filepath.Abs("../../tables")
	raw, err := os.ReadFile(filepath.Join(td, "liability_assumptions_fda.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	s := strings.ReplaceAll(string(raw), "../tables/", tables+"/")
	s = strings.Replace(s, "interest_scenarios: interest_scenarios.yaml", "interest_scenarios: "+filepath.Join(td, "interest_scenarios.yaml"), 1)
	old := "      premium_pct: 0.875\n      rate: 0.01\n"
	if !strings.Contains(s, old) {
		t.Fatal("the fixture's minimum rate moved")
	}
	s = strings.Replace(s, old, "      premium_pct: 0.875\n      rate: {model805: {cmt: {series: cmt.csv}, floor: 0.0015}}\n      redetermination: {every_years: 5, cmt_series: red.csv}\n", 1)
	baseDir, childDir := filepath.Join(t.TempDir(), "base"), filepath.Join(t.TempDir(), "child")
	series := "year,cmt_5y\n2018,0.0300\n2019,0.0250\n2020,0.0100\n2021,0.0100\n2022,0.0300\n2023,0.0400\n2024,0.0420\n2025,0.0400\n2026,0.0380\n"
	for p, body := range map[string]string{filepath.Join(baseDir, "fda.yaml"): s, filepath.Join(baseDir, "cmt.csv"): series, filepath.Join(baseDir, "red.csv"): series,
		filepath.Join(childDir, "fda.yaml"): "extends: ../base/fda.yaml\n"} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// The child names the base relative to itself: both folders under one temp dir.
	if err := os.Rename(baseDir, filepath.Join(filepath.Dir(childDir), "base")); err != nil {
		t.Fatal(err)
	}
	baseDir = filepath.Join(filepath.Dir(childDir), "base")
	proj := filepath.Join(childDir, "projection.yaml")
	if err := os.WriteFile(proj, []byte("valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\nlines_of_business:\n"+
		"  - name: fda\n    product: fda\n    inforce: "+td+"/modelpoints_fda.csv\n    inforce_layout: "+td+"/inforce/actuarigo_fda.yaml\n"+
		"    assumptions: "+filepath.Join(childDir, "fda.yaml")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	o := Options{Projection: withFixtureScenarios(t, proj), Nonforfeiture: "none", Financials: "none", Workers: 1, Out: t.TempDir(), Log: &log}
	if err := Run(context.Background(), o); err != nil {
		t.Fatalf("%v\n%s", err, log.String())
	}
	_, roles := readInputs(t, o.Out)
	wantRoles(t, roles, baseDir, map[string]string{"cmt.csv": "table", "red.csv": "table", "fda.yaml": "assumptions"})
	if !strings.Contains(log.String(), "fda: the minimum cash value's Model 805 options: "+yamlx.UnvettedNote) {
		t.Errorf("no Model 805 note in the log:\n%s", log.String())
	}
}
