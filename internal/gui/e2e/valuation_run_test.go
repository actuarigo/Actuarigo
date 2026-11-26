//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/gui"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting/period"
	"github.com/actuarigo/actuarigo/reporting/session"
)

// Running a valuation (VP3a) on the EBS fixture, its first close made but
// not run: Run on Home's row shows the run in the run panel by the
// valuation's name, the row says Running and every Run waits; Stop (the
// panel's cancel) ends it stopped. Run again ends done with Open results,
// and Home's row says Up to date with the headline. A saved edit of the
// cost of capital rate puts it out of date naming that input; Run from
// Results with an unsaved edit asks first (Save), then runs on the saved
// value. A blank curve ends done "with <n> things not calculated", not
// red; a scenario file that cannot be found is the red stop naming it.
func TestValuationRun(t *testing.T) {
	serial(t) // HoldRunsForTest holds every server's runs in the process
	release, restore := gui.HoldRunsForTest()
	defer restore()
	defer release()
	e := newReportingFixtureEnv(t, "ebs")
	dir := filepath.Join(e.td, "reporting/ebs")
	model := filepath.Join(dir, "projection.yaml")
	st, err := projection.LoadSettings(model)
	if err != nil {
		t.Fatal(err)
	}
	setup, err := period.LoadValuation(st, "ebs")
	if err != nil {
		t.Fatal(err)
	}
	f, err := period.Open(setup, model, session.Options("e2e", nil, nil))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.New(period.Model{Projection: model, Files: map[string][]string{"market": {filepath.Join(dir, "reporting/market.yaml")}}}, "2026-01-31", "none"); err != nil {
		t.Fatal(err)
	}
	row := `document.querySelector('[data-valuation="ebs"]')`
	status := row + `.querySelector(".hfresh").textContent`
	e.open("/home")
	e.wait(status + ` === "Not run"`)

	// Run on Home's row, held: the panel runs it by name; the row says
	// Running; Run waits while it goes on.
	e.clickSel(`[data-valuation="ebs"] [data-run-valuation]`)
	e.wait(`document.getElementById("runpanel-bar")?.dataset.running === "yes" && document.querySelector("#runpanel .rprun").textContent === "Running Bermuda EBS"`)
	e.wait(status + ` === "Running"`)
	var waits struct {
		Disabled bool
		Title    string
	}
	e.js(`(() => { const b = document.querySelector('[data-valuation="ebs"] [data-run-valuation]'); return {Disabled: b.disabled, Title: b.title}; })()`, &waits)
	if !waits.Disabled || waits.Title != "Another run is in progress" {
		t.Fatalf("Run while a run goes on: %+v", waits)
	}
	e.ruleCheck("Home with a valuation running")
	e.vpShot("val_home_running")
	// Stop: the run ends stopped, not failed.
	e.clickSel("#runpanel-stop")
	e.wait(`!!document.querySelector('#runpanel [data-state="stopped"]')`)
	e.wait(status + ` === "Not run"`)
	release()

	// Run again: done, Open results; the row up to date with its headline.
	e.clickSel(`[data-valuation="ebs"] [data-run-valuation]`)
	e.wait(`!!document.querySelector('#runpanel [data-state="done"]')`)
	var panel struct{ Text, Href string }
	e.js(`(() => ({Text: document.querySelector('#runpanel [data-state="done"]').textContent, Href: document.getElementById("runpanel-results").getAttribute("href")}))()`, &panel)
	if !strings.HasPrefix(panel.Text, "Bermuda EBS done in ") || strings.Contains(panel.Text, "not calculated") || panel.Href != "#/valuation/ebs/results" {
		t.Fatalf("the panel at the end: %+v", panel)
	}
	e.wait(`(` + status + `).startsWith("Up to date · ran 20") && !!` + row + `.querySelector("[data-headline]")`)
	e.ruleCheck("Home after a valuation's run")
	e.vpShot("val_home_after_run")
	// During a rerun, delay the browser's first status response. The
	// old Done must disappear as soon as the server accepts the request,
	// then only the new sequence can report success.
	rerunClose, err := f.Get("2026-01-31")
	if err != nil {
		t.Fatal(err)
	}
	requirements := filepath.Join(rerunClose.Dir, period.RequirementsFile)
	before, err := os.Stat(requirements)
	if err != nil {
		t.Fatal(err)
	}
	var completed string
	e.js(`document.getElementById("runpanel-bar").dataset.seq`, &completed)
	e.js(`(() => {
		const fetchStatus = window.fetch;
		const gate = new Promise((resolve) => { window.releaseRunStatus = resolve; });
		window.fetch = async (...args) => {
			if (new URL(args[0], location.href).pathname === "/api/run/status") {
				window.runStatusWaiting = true;
				await gate;
			}
			return fetchStatus(...args);
		};
		return true;
	})()`, nil)
	e.clickSel(`[data-valuation="ebs"] [data-run-valuation]`)
	e.wait(`window.runStatusWaiting === true`)
	var stale bool
	e.js(`!!document.querySelector('#runpanel [data-state="done"]')`, &stale)
	e.js(`(window.releaseRunStatus(), true)`, nil)
	if stale {
		t.Error("the panel still shows the completed run while the rerun's status is in flight")
	}
	e.waitRun(`document.getElementById("runpanel-bar").dataset.seq !== ` + jsString(completed) + ` && !!document.querySelector('#runpanel [data-state="done"]')`)
	if complete, err := os.Stat(requirements); err != nil || !complete.ModTime().After(before.ModTime()) {
		t.Fatalf("Done appeared before the rerun wrote the requirements: %v", err)
	}
	// The log: the engine's information lines in words, no node names.
	e.clickSel("#runpanel-toggle")
	e.wait(`document.getElementById("runpanel-log").textContent.includes("Calculating the 2026-01-31 close")`)
	var log string
	e.js(`document.getElementById("runpanel-log").textContent`, &log)
	if strings.Contains(log, "ebs/") || strings.Contains(log, "bel_sba") || !strings.Contains(log, "still in force at the horizon") {
		t.Fatalf("the run's log:\n%s", log)
	}
	e.vpShot("run_panel_log")
	e.clickSel("#runpanel-toggle")

	// Open results: Results says the status, with Run.
	e.clickSel("#runpanel-results")
	e.wait(`location.hash === "#/valuation/ebs/results" && /^Valuation date 2026-01-31 · ran 20.* · up to date$/.test(document.querySelector("#valuation-status")?.textContent || "")`)
	e.ruleCheck("Results after a run")

	// A saved edit: out of date, naming the input.
	e.open("/valuation/ebs/capital")
	e.wait(`!!document.querySelector('[data-row="setting:coc_rate"] input')`)
	e.typeIn(`[data-row="setting:coc_rate"] input`, "0.05")
	e.save()
	e.wait(`document.getElementById("unsaved").classList.contains("hidden")`)
	e.open("/home")
	e.wait(status + ` === "Out of date · cost of capital rate changed"`)
	e.vpShot("val_home_out_of_date")

	// Run from Results with an unsaved edit: asked first; Save, then run on
	// the saved value.
	e.open("/valuation/ebs/capital")
	e.wait(`!!document.querySelector('[data-row="setting:coc_rate"] input')`)
	e.typeIn(`[data-row="setting:coc_rate"] input`, "0.04")
	e.wait(`!document.getElementById("unsaved").classList.contains("hidden")`)
	e.act(`(() => { location.hash = "#/valuation/ebs/results"; return true; })()`)
	e.wait(`!!document.getElementById("valuation-run") && !document.getElementById("unsaved").classList.contains("hidden")`)
	e.clickSel("#valuation-run")
	e.wait(`!!document.querySelector('dialog[open]') && [...document.querySelectorAll("dialog[open] button")].some((b) => b.textContent === "Save")`)
	e.click("dialog[open]", "Save")
	e.wait(`document.getElementById("runpanel-bar")?.dataset.seq !== undefined && !!document.querySelector('#runpanel [data-state="done"]') && document.getElementById("unsaved").classList.contains("hidden")`)
	raw, _ := os.ReadFile(filepath.Join(dir, "reporting/setup.yaml"))
	if !strings.Contains(string(raw), "coc_rate: 0.04") {
		t.Fatalf("the edit was not saved before the run:\n%s", raw)
	}
	e.wait(`/^Valuation date 2026-01-31 · ran 20.* · up to date$/.test(document.querySelector("#valuation-status")?.textContent || "")`)
	e.vpShot("val_results_status")
	// Discard: the edit dropped, the saved value run, the file as it was.
	e.open("/valuation/ebs/capital")
	e.wait(`document.querySelector('[data-row="setting:coc_rate"] input')?.value === "0.04"`)
	e.typeIn(`[data-row="setting:coc_rate"] input`, "0.03")
	e.act(`(() => { location.hash = "#/valuation/ebs/results"; return true; })()`)
	e.wait(`!!document.getElementById("valuation-run") && !document.getElementById("unsaved").classList.contains("hidden")`)
	var seq string
	e.js(`document.getElementById("runpanel-bar")?.dataset.seq || ""`, &seq)
	e.clickSel("#valuation-run")
	e.wait(`!!document.querySelector('dialog[open]')`)
	e.click("dialog[open]", "Discard")
	e.wait(`document.getElementById("runpanel-bar")?.dataset.seq !== ` + jsString(seq) + ` && !!document.querySelector('#runpanel [data-state="done"]') && document.getElementById("unsaved").classList.contains("hidden")`)
	if after, _ := os.ReadFile(filepath.Join(dir, "reporting/setup.yaml")); string(after) != string(raw) {
		t.Fatalf("Discard changed the valuation's file:\n%s", after)
	}

	// A blank curve: done, with what it could not calculate; not red.
	setupFile := filepath.Join(dir, "reporting/setup.yaml")
	raw, _ = os.ReadFile(setupFile)
	os.WriteFile(setupFile, []byte(strings.Replace(string(raw), "  sba_curve: rf\n", "", 1)), 0o644)
	e.open("/valuation/ebs/results")
	e.wait(`!!document.getElementById("valuation-run") && !document.getElementById("valuation-run").disabled`)
	e.clickSel("#valuation-run")
	e.wait(`!!document.querySelector('#runpanel [data-done-note]')`)
	var end struct {
		Note string
		Red  bool
	}
	e.js(`(() => ({Note: document.querySelector('#runpanel [data-done-note]').textContent, Red: !!document.querySelector("#runpanel .rpbad")}))()`, &end)
	if !strings.HasPrefix(end.Note, ", with ") || !strings.HasSuffix(end.Note, " not calculated") || end.Red {
		t.Fatalf("a blank curve's end: %+v", end)
	}
	// Results' status follows the run's end: it ran on its inputs.
	e.wait(`/^Valuation date 2026-01-31 · ran 20.* · up to date$/.test(document.querySelector("#valuation-status")?.textContent || "")`)
	e.ruleCheck("a run with things not calculated")
	e.vpShot("run_panel_not_calculated")

	// A scenario file that cannot be found: the red stop, naming it.
	withCurve := raw
	market := filepath.Join(dir, "reporting/market.yaml")
	raw, _ = os.ReadFile(market)
	os.WriteFile(market, append(raw, []byte("shock_sets:\n  bma_sba: {file: scenarios/gone.yaml}\n")...), 0o644)
	e.clickSel("#valuation-run")
	e.wait(`!!document.querySelector('#runpanel .rpbad[data-file-error]')`)
	var stop string
	e.js(`document.querySelector('#runpanel .rpbad[data-file-error]').textContent`, &stop)
	if stop != "Bermuda EBS didn't run: The file reporting/scenarios/gone.yaml cannot be found" {
		t.Fatalf("the missing file's stop: %q", stop)
	}
	// The close kept its last results; its curves file changed since.
	e.wait(`/^Valuation date 2026-01-31 · ran 20.* · out of date · reporting\/market.yaml changed$/.test(document.querySelector("#valuation-status")?.textContent || "")`)
	e.vpShot("run_panel_missing_file")

	// A signed close (signed outside the app: sign-off is not on the
	// pages): Run says so quietly, with the way to a new close; not red.
	os.WriteFile(market, raw, 0o644)
	os.WriteFile(setupFile, withCurve, 0o644)
	e.clickSel("#valuation-run")
	e.wait(`!!document.querySelector('#runpanel [data-state="done"]') && !document.querySelector('#runpanel [data-done-note]')`)
	st, err = projection.LoadSettings(model)
	if err != nil {
		t.Fatal(err)
	}
	if setup, err = period.LoadValuation(st, "ebs"); err != nil {
		t.Fatal(err)
	}
	if f, err = period.Open(setup, model, session.Options("e2e", nil, nil)); err != nil {
		t.Fatal(err)
	}
	p, err := f.Get("2026-01-31")
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Sign("tester"); err != nil {
		t.Fatal(err)
	}
	e.open("/valuation/ebs/results")
	e.wait(`!!document.getElementById("valuation-run") && !document.getElementById("valuation-run").disabled`)
	e.clickSel("#valuation-run")
	e.wait(`!!document.querySelector('#runpanel [data-state="quiet"]')`)
	var quiet struct {
		Text, Href string
		Red        bool
	}
	e.js(`(() => ({Text: document.querySelector('#runpanel [data-state="quiet"]').textContent, Href: document.getElementById("runpanel-quiet-link").getAttribute("href"), Red: !!document.querySelector("#runpanel .rpbad")}))()`, &quiet)
	if quiet.Red || quiet.Href != "#/valuation/ebs/methodology" || quiet.Text != "Bermuda EBS · The 2026-01-31 close is signed off, so its results stay as they are. Make a new close on Methodology to run again" {
		t.Fatalf("Run on a signed close: %+v", quiet)
	}
	e.ruleCheck("Run on a signed close")
	e.vpShot("run_panel_signed_close")
	e.noErrors("a valuation's run")
}

// The model's own scenario file missing: Home keeps the valuation's row
// with the file as its one red, and Run on it is the panel's red stop
// naming the file.
func TestValuationRunModelFileMissing(t *testing.T) {
	e := newReportingFixtureEnv(t, "ebs")
	if err := os.Remove(filepath.Join(e.td, "reporting/ebs/assets/interest_scenarios.csv")); err != nil {
		t.Fatal(err)
	}
	e.open("/home")
	e.wait(`!!document.querySelector('[data-valuation="ebs"] [data-file-error]')`)
	var note string
	e.js(`document.querySelector('[data-valuation="ebs"] [data-file-error]').textContent`, &note)
	if !strings.Contains(note, "The file assets/interest_scenarios.csv cannot be found") {
		t.Fatalf("the row's file note: %q", note)
	}
	// The row as its own file and closes say it (this fixture has no close
	// yet); no status it cannot know.
	var row struct {
		Text   string
		Status bool
		Note   string
	}
	e.js(`(() => { const r = document.querySelector('[data-valuation="ebs"]'); return {Text: r.textContent, Status: !!r.querySelector(".hfresh"),
		Note: (document.getElementById("home-valuation-note") || {}).textContent || ""}; })()`, &row)
	if !strings.Contains(row.Text, "No close yet") || !strings.Contains(row.Text, "Bermuda EBS · reinsurer_a · 2 blocks") || row.Status || !strings.HasPrefix(row.Note, "Bermuda EBS: "+yamlx.UnvettedNote) {
		t.Fatalf("the row with the model's file missing: %+v", row)
	}
	e.clickSel(`[data-valuation="ebs"] [data-run-valuation]`)
	e.wait(`!!document.querySelector('#runpanel .rpbad[data-file-error]')`)
	var stop string
	e.js(`document.querySelector('#runpanel .rpbad[data-file-error]').textContent`, &stop)
	if stop != "Bermuda EBS didn't run: The file assets/interest_scenarios.csv cannot be found" {
		t.Fatalf("the stop: %q", stop)
	}
	e.vpShot("val_home_model_file_missing")
	// The valuation's page, where Results' Run is: the one red, naming
	// only the file.
	e.open("/valuation/ebs/results")
	e.wait(`!!document.querySelector("[data-file-error]")`)
	var page string
	e.js(`document.querySelector("[data-file-error]").textContent`, &page)
	if !strings.Contains(page, "The file assets/interest_scenarios.csv cannot be found") || strings.Contains(page, "projection") || strings.Contains(page, "/tmp") {
		t.Fatalf("the valuation's page with the model's file missing: %q", page)
	}
}
