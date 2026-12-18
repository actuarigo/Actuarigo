//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// dateLine is a line of a projection file setting one of the four dates.
var dateLine = regexp.MustCompile(`(?m)^(valuation_date|horizon_years|time_step|cash_flow_timing):`)

// Each projection's dates are its own, in its own file: a model whose file
// holds no date, two projections with their own. Changing p2's valuation
// date and saving writes p2's own file only: e2e_run keeps its date on
// Home and in its file, and the model's file still holds no date. A new
// projection made while p2 is current starts with p2's dates. The Dates
// card names no other projection.
func TestProjectionOwnDates(t *testing.T) {
	model := regexp.MustCompile(`(?m)^(valuation_date|horizon_years|time_step):.*\n`).ReplaceAllString(e2eProjection, "")
	e := newEnvWith(t, model)
	td := e.td
	out := filepath.Join(filepath.Dir(td), "out")
	write := func(rel, text string) {
		p := filepath.Join(td, rel)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("e2e_run.yaml", "projection: e2e_run.projection.yaml\nnonforfeiture: none\nfinancials: financials.yaml\nout: "+out+"\nlines: [preneed]\n")
	write("e2e_run.projection.yaml", "extends: e2e_projection.yaml\nvaluation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\n")
	write("projections/p2.yaml", "projection: p2.projection.yaml\nnonforfeiture: none\nfinancials: ../financials.yaml\nout: "+filepath.Join(out, "p2")+"\nlines: [term]\n")
	write("projections/p2.projection.yaml", "extends: ../e2e_projection.yaml\nvaluation_date: 2026-06-30\nhorizon_years: 40\ntime_step: monthly\n")
	runOwn, _ := os.ReadFile(filepath.Join(td, "e2e_run.projection.yaml"))

	// p2's page: its own dates, plain fields, no other projection named.
	e.open("/home")
	e.wait(`!!document.querySelector("article[data-projection='p2']")`)
	e.open("/projection/p2/dates")
	e.wait(`document.getElementById("crumbs").textContent.startsWith("Home›p2") && document.querySelector("#field-valuation_date input")?.value === "2026-06-30"`)
	var dates string
	e.js(`document.getElementById("dates-card").textContent`, &dates)
	if regexp.MustCompile(`(?i)inherit|only this projection`).MatchString(dates) || strings.Contains(dates, "e2e_run") {
		t.Errorf("the Dates card: %q", dates)
	}

	// Change p2's date and save.
	e.typeIn("#field-valuation_date input", "2026-09-30")
	var saved bool
	e.js(saveClick, &saved)
	if !saved {
		t.Fatal("p2's page did not save")
	}
	own, _ := os.ReadFile(filepath.Join(td, "projections", "p2.projection.yaml"))
	if !regexp.MustCompile(`(?m)^valuation_date: "?2026-09-30"?$`).Match(own) || !regexp.MustCompile(`(?m)^horizon_years: 40$`).Match(own) ||
		!regexp.MustCompile(`(?m)^time_step: monthly$`).Match(own) || !strings.Contains(string(own), "extends: ../e2e_projection.yaml") {
		t.Errorf("p2's own file after the save:\n%s", own)
	}
	if now, _ := os.ReadFile(filepath.Join(td, "e2e_run.projection.yaml")); string(now) != string(runOwn) {
		t.Errorf("saving p2 changed e2e_run's own file:\n%s", now)
	}
	if m, _ := os.ReadFile(filepath.Join(td, "e2e_projection.yaml")); dateLine.Match(m) {
		t.Errorf("the model's file holds a date after the save:\n%s", m)
	}

	// Home: each row its own date.
	e.open("/home")
	e.wait(`/Valued 2026-09-30/.test(document.querySelector("article[data-projection='p2']")?.textContent || "")`)
	var runRow string
	e.js(`document.querySelector("article[data-projection='e2e_run']").textContent`, &runRow)
	if !strings.Contains(runRow, "Valued 2026-01-31") {
		t.Errorf("e2e_run's row after p2's save: %q", runRow)
	}

	// New projection p3, made while p2 is current: p2's dates.
	e.clickSel("#home-new-projection")
	e.wait(`!!document.querySelector("dialog #new-lines")`)
	e.typeIn(`dialog input[aria-label='Name']`, "p3")
	e.click("dialog .dfoot", "Create")
	e.wait(`location.hash === "#/projection/p3" && !!document.getElementById("proj-readback")`)
	e.projGo("dates")
	rf, err := runner.LoadRunFile(filepath.Join(td, "projections", "p3.yaml"))
	if err != nil || rf.Projection != "p3.projection.yaml" {
		t.Fatalf("p3's run file: %+v %v", rf, err)
	}
	p3, _ := os.ReadFile(filepath.Join(td, "projections", "p3.projection.yaml"))
	if !regexp.MustCompile(`(?m)^valuation_date: "?2026-09-30"?$`).Match(p3) || !regexp.MustCompile(`(?m)^horizon_years: 40$`).Match(p3) {
		t.Errorf("p3's own file:\n%s", p3)
	}
	e.wait(`document.querySelector("#field-valuation_date input").value === "2026-09-30"`)
	if m, _ := os.ReadFile(filepath.Join(td, "e2e_projection.yaml")); dateLine.Match(m) {
		t.Errorf("the model's file holds a date after New projection:\n%s", m)
	}
	e.noErrors("own dates")
}

// Recent issues count back from the newest issue date in the in-force file,
// whatever a projection's valuation date: on a model valued years after its
// newest issue, the window still ends at that issue (PJ1a §5).
func TestRecentIssuesFromTheFile(t *testing.T) {
	e := newEnvWith(t, strings.Replace(e2eProjection, "valuation_date: 2026-01-31", "valuation_date: 2030-12-31", 1))
	e.open("/home")
	e.wait(`!!document.querySelector("article[data-projection='e2e_run']")`)
	var got struct {
		Newest    string
		HasRecent bool `json:"has_recent"`
		Records   int
	}
	e.js(`fetch("/api/newsales/recent?line=preneed&months=12", { headers: { "X-Token": new URLSearchParams(location.search).get("t") || "" } }).then((r) => r.json()).then((x) => ({Newest: x.newest || "", has_recent: !!x.has_recent, Records: x.records || 0}))`, &got)
	if !strings.HasPrefix(got.Newest, "2026-01") || !got.HasRecent || got.Records == 0 {
		t.Errorf("recent issues on a model valued 2030-12-31: %+v", got)
	}
}

// ownProjectionFile is the own projection file of the projection whose run
// file is run: <name>.projection.yaml beside it.
func ownProjectionFile(run string) string {
	return filepath.Join(filepath.Dir(run), strings.TrimSuffix(filepath.Base(run), ".yaml")+".projection.yaml")
}
