package gui

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// A product page reads its assumptions as the run does: on the projection's
// scenarios. An FDA whose renewal rate follows a tenor of the interest rate
// scenario loads with no error when the projection names the scenarios, and
// says it needs them only when the projection does not.
func TestLiabilityDocReadsProjectionScenarios(t *testing.T) {
	starter, _ := filepath.Abs("../../testdata/examples_legacy/alm")
	tables, _ := filepath.Abs("../../tables")
	dir := t.TempDir()
	raw, err := os.ReadFile(filepath.Join(starter, "liability_assumptions.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(raw, []byte("renewal: {tenor: 5y")) {
		t.Fatalf("the starter FDA no longer reads a tenor; pick another basis that does:\n%s", raw)
	}
	basis := filepath.Join(dir, "fda.yaml")
	os.WriteFile(basis, bytes.ReplaceAll(raw, []byte("../../../tables/"), []byte(tables+"/")), 0o644)

	model := func(scenarios string) *Server {
		proj := "valuation_date: 2026-01-31\nhorizon_years: 10\ntime_step: monthly\n" + scenarios +
			"lines_of_business:\n  - {name: fda, product: fda, inforce: mp.csv, inforce_layout: layout.yaml, assumptions: fda.yaml}\n"
		os.WriteFile(filepath.Join(dir, "projection.yaml"), []byte(proj), 0o644)
		run := filepath.Join(dir, "run.yaml")
		if err := runner.SaveRunFile(run, runner.RunFile{Projection: "projection.yaml", Out: "out"}); err != nil {
			t.Fatal(err)
		}
		return &Server{prefs: prefs{RunFile: run}}
	}
	errorsOn := func(s *Server) []string {
		rec := httptest.NewRecorder()
		handle(s.getDoc)(rec, httptest.NewRequest("GET", "/api/doc?kind=liability&product=fda&path="+basis, nil))
		var d docResp
		if err := json.Unmarshal(rec.Body.Bytes(), &d); err != nil {
			t.Fatalf("%v: %s", err, rec.Body.String())
		}
		return d.Errors
	}

	scen := filepath.Join(starter, "assets", "interest_scenarios.yaml")
	// The starter leaves some of the page's inputs blank (still needed): only
	// the tenor error is this test's.
	if errs := errorsOn(model("scenarios:\n  interest: " + scen + "\n  run: 1\n")); strings.Contains(strings.Join(errs, "\n"), "reads a scenario rate") {
		t.Errorf("with the projection's scenarios, the page still says the renewal rate needs them: %q", errs)
	}
	if errs := errorsOn(model("")); !strings.Contains(strings.Join(errs, "\n"), "Renewal rate reads a scenario rate: choose interest rate scenarios on the projection's Scenarios card") {
		t.Errorf("with no scenarios, the page should say the renewal rate needs them: %q", errs)
	}
}
