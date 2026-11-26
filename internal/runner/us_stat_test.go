package runner

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// A whole life and a term line on us_stat (USL01_2a) run, and the run log
// names the method as unvetted, a band's age-basis conversion and term
// valued without XXX.
func TestUSStatLinesRunLog(t *testing.T) {
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	tables, err := filepath.Abs("../../tables/USA_Mortality")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	basis := `label: {valuation_basis: "test", regulatory_regime: "US statutory (NAIC), unvetted"}
products:
  whole_life:
    bands:
      - {name: A, issued_from: 1900-01-01, issued_to: 2099-12-31, mortality: ` + tables + `/1980_cso_ultimate_alb.csv,
         valuation_rate: {fixed: 0.045}, nonforfeiture_rate: {fixed: 0.0575},
         options: {method: crvm, table_age_basis: alb, policy_age_basis: anb}}
  term:
    bands:
      - {name: T, issued_from: 1900-01-01, issued_to: 2099-12-31, mortality: ` + tables + `/1980_cso_ultimate_alb.csv,
         valuation_rate: {fixed: 0.0375}, nonforfeiture_rate: {fixed: 0.0475},
         options: {method: net_level, table_age_basis: alb, policy_age_basis: alb}}
`
	for name, body := range map[string]string{"basis.yaml": basis, "reserves.yaml": "method: us_stat\nvaluation_basis: basis.yaml\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	proj := filepath.Join(dir, "projection.yaml")
	if err := os.WriteFile(proj, []byte("valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\nlines_of_business:\n"+
		"  - {name: wl, product: whole_life, inforce: "+td+"/modelpoints_wl.csv, inforce_layout: "+td+"/inforce/actuarigo_standard.yaml, assumptions: "+td+"/liability_assumptions_wl.yaml}\n"+
		"  - {name: term, product: term, inforce: "+td+"/modelpoints_term.csv, inforce_layout: "+td+"/inforce/actuarigo_standard.yaml, assumptions: "+td+"/liability_assumptions_term.yaml}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	out := filepath.Join(dir, "out")
	o := Options{Projection: proj, Out: out, Reserves: filepath.Join(dir, "reserves.yaml"), Nonforfeiture: "none", Financials: "none", PolicySummary: true, Log: &log}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"line wl: reserves on method us_stat (",
		yamlx.UnvettedNote,
		"line wl: reserves on method us_stat: band A (whole_life): table 1980_cso_ultimate_alb.csv is ALB and the policies' ages ANB: its rates are converted by averaging adjacent ages (ALB to ANB)",
	} {
		if !strings.Contains(log.String(), want) {
			t.Errorf("the run log has no %q:\n%s", want, log.String())
		}
	}
	if strings.Contains(log.String(), "segmentation is deferred") { // Model 830 is in (USL02_1 Phase 3)
		t.Errorf("the run log still says XXX is deferred:\n%s", log.String())
	}
	ps, err := os.ReadFile(filepath.Join(out, "wl", "policy_summary.csv"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(ps), "US statutory CRVM (band A)") {
		t.Errorf("policy_summary.csv has no reserve_method US statutory CRVM (band A)")
	}
}
