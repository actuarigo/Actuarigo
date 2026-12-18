//go:build e2e

package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"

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
// A close signed outside the app while its page is open: the page's Run
// says so quietly; read again, Results and Home offer no Run on it.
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
	// The build the close recorded, after the time it ran (CL2a).
	var subtitle string
	e.js(`document.querySelector("#valuation-status").textContent`, &subtitle)
	if !regexp.MustCompile(`^Valuation date 2026-01-31 · ran \d{4}-\d\d-\d\d \d\d:\d\d with Actuarigo \S+ · up to date$`).MatchString(subtitle) {
		t.Errorf("Results' subtitle: %q", subtitle)
	}
	e.vpShot("cl2a_results_subtitle")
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

	// A close signed outside the app (from the command line) while its
	// page is open: the page's Run, as drawn before the sign-off, says so
	// quietly, with the way to a new close; not red. The page's own read
	// after the run ends is waited for first (its status line up to date),
	// so that the sign-off comes after it: a read landing after the
	// sign-off draws the signed close, which has no Run (release item 3:
	// the wait for Run timed out in the full tier when it did).
	os.WriteFile(market, raw, 0o644)
	os.WriteFile(setupFile, withCurve, 0o644)
	e.clickSel("#valuation-run")
	e.wait(`!!document.querySelector('#runpanel [data-state="done"]') && !document.querySelector('#runpanel [data-done-note]')`)
	e.waitCapturing(`/^Valuation date 2026-01-31 · ran 20.* · up to date$/.test(document.querySelector("#valuation-status")?.textContent || "") && !!document.getElementById("valuation-run") && !document.getElementById("valuation-run").disabled`,
		"valuation_run_before_sign_off", runCapture("ebs"))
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
	// Read again, the page draws the signed close: no Run, the sentence in
	// its place and New close…; Home's row offers New close… where Run was.
	e.reload()
	e.waitCapturing(`document.getElementById("results-foot-sentence")?.textContent === "The 2026-01-31 close is signed off, so its results stay as they are." && !document.querySelector("[data-run-valuation]") && !!document.getElementById("results-new-close")`,
		"valuation_run_signed_close", runCapture("ebs"))
	e.open("/home")
	e.wait(`!!document.querySelector('[data-valuation="ebs"] [data-new-close]') && !document.querySelector('[data-valuation="ebs"] [data-run-valuation]')`)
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

// runCapture is what a wait on a valuation's Run button captures when it
// times out: where the page is, its status line and foot sentence, every
// Run button (disabled, its title), the run panel, and what the server
// reports for the run and for the valuation (GET /api/run/status, GET
// /api/valuation), read through the page's own api.js.
func runCapture(name string) string {
	return `(async () => {
	const {api} = await import('/api.js');
	const text = (sel) => document.querySelector(sel)?.textContent ?? null;
	const run = await api.runStatus(0).catch((e) => ({error: String(e)}));
	if (run && run.log) run.log = run.log.slice(-600);
	const val = await api.valuation(` + "`" + name + "`" + `).catch((e) => ({error: String(e)}));
	return JSON.stringify({
		hash: location.hash,
		status: text("#valuation-status"),
		foot_sentence: text("#results-foot-sentence"),
		buttons: [...document.querySelectorAll("[data-run-valuation]")].map((b) => ({id: b.id, in_foot: !!b.closest("#page-foot"), disabled: b.disabled, title: b.title})),
		panel: {running: document.getElementById("runpanel-bar")?.dataset.running ?? null, state: document.querySelector("#runpanel [data-state]")?.dataset.state ?? null, text: text("#runpanel")},
		api_run: run,
		api_valuation: val && {status: val.status, foot: val.closes && val.closes.foot, current: val.closes && val.closes.current, error: val.error},
	}, null, 1);
})()`
}

// waitCapturing is e.wait (20 s), and on a timeout first captures the
// page: a screenshot (in E2E_SHOTS, else a folder of its own under the
// system's temporary folder, kept after the test) and capture's text (a
// JavaScript expression giving a string), both in the failure.
func (e *env) waitCapturing(expr, shot, capture string) {
	e.t.Helper()
	guarded := `(async () => { try { return !!(await (` + expr + `)); } catch (err) { return false; } })()`
	start := time.Now()
	err := chromedp.Run(e.ctx, chromedp.Poll(guarded, nil, chromedp.WithPollingTimeout(20*time.Second)))
	if err == nil {
		return
	}
	waited := time.Since(start).Round(time.Millisecond)
	var page string
	e.js(capture, &page)
	dir := os.Getenv("E2E_SHOTS")
	if dir == "" {
		dir, _ = os.MkdirTemp("", "e2e-capture-")
	}
	var png []byte
	where := "no screenshot"
	if chromedp.Run(e.ctx, chromedp.CaptureScreenshot(&png)) == nil && dir != "" {
		f := filepath.Join(dir, shot+"_timeout.png")
		if os.MkdirAll(dir, 0o755) == nil && os.WriteFile(f, png, 0o644) == nil {
			where = "screenshot " + f
		}
	}
	// A second look 10 s later: does the page come right on its own?
	later := "not enabled 10 s later either"
	if chromedp.Run(e.ctx, chromedp.Poll(guarded, nil, chromedp.WithPollingTimeout(10*time.Second))) == nil {
		later = "enabled within 10 s more (slow, not stuck)"
	}
	var pretty map[string]any
	if json.Unmarshal([]byte(page), &pretty) == nil {
		if b, err := json.MarshalIndent(pretty, "", "  "); err == nil {
			page = string(b)
		}
	}
	e.t.Fatalf("waiting for %s: %v after %s; %s; %s; the page and the server:\n%s", expr, err, waited, later, where, page)
}

// ACT-5, ACT-7 E2 in the browser, on the mixed IFRS 17 fixture with no
// curves file for its first close and its coinsured term product (the
// block the one treaty is on) marked out of scope: the run panel's count
// of things not calculated is the count of the notes Results shows, and
// no note or line of This run speaks of reinsurance held or a rule's
// engine words.
func TestIFRS17RunCountMatchesNotes(t *testing.T) {
	e := newModelEnvWithTimeout(t, valuationSweepBrowserLifetime, "e2e_run.yaml", usWalkRun("ifrs17"), func(td string) {
		file := filepath.Join(td, "reporting", "ifrs17", "valuations", "ifrs17.yaml")
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		// The coinsured term product (the one treaty's block) out of scope.
		next := strings.Replace(strings.Replace(string(raw), "  2026-01-31: {market: ../market/2026-01-31.yaml}\n", "", 1),
			"  lines:\n", "  lines:\n    term_coins: {in_scope: false}\n", 1)
		if strings.Contains(next, "2026-01-31: {market") || !strings.Contains(next, "term_coins: {in_scope: false}") {
			t.Fatal("the fixture's valuation file changed")
		}
		if err := os.WriteFile(file, []byte(next), 0o644); err != nil {
			t.Fatal(err)
		}
	})
	e.open("/home")
	e.wait(`!!document.getElementById("home-new-valuation")`)
	e.ifrs17Close("2026-01-31")
	e.open("/valuation/ifrs17/results")
	e.wait(`!!document.getElementById("valuation-run") && !document.getElementById("valuation-run").disabled`)
	e.clickSel("#valuation-run")
	e.waitRun(`!!document.querySelector('#runpanel [data-done-note]') && !!document.querySelector("[data-requirement]")`)
	e.wait(`!!document.getElementById("valuation-run")`)
	var got struct {
		Note  string
		Notes []string
		Run   string
		Main  string
	}
	e.js(`(() => ({Note: document.querySelector('#runpanel [data-done-note]').textContent,
		Notes: [...document.querySelectorAll("[data-requirement]")].map((x) => x.textContent),
		Run: document.getElementById("results-this-run")?.textContent || "",
		Main: document.getElementById("main")?.textContent || ""}))()`, &got)
	m := regexp.MustCompile(`with (\d+) things? not calculated`).FindStringSubmatch(got.Note)
	if m == nil || m[1] != strconv.Itoa(len(got.Notes)) {
		t.Fatalf("the run ends %q with %d notes: %q", got.Note, len(got.Notes), got.Notes)
	}
	// No second line on what was not calculated (the foot's) beside the
	// one note.
	if strings.Contains(got.Main, "not calculated:") || strings.Contains(got.Main, "Some results were not calculated") {
		t.Errorf("a second line on what was not calculated: %q", got.Main)
	}
	for _, l := range append(got.Notes, got.Run) {
		for _, bad := range []string{"reinsurance held", "ifrs17_groups", "{result"} {
			if strings.Contains(l, bad) {
				t.Errorf("%q says %q", l, bad)
			}
		}
	}
	valuationRuleCheck(e, "IFRS 17 Results, a run with no curves")
}
