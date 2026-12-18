//go:build e2e

package e2e

import (
	"bytes"
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/gui"
	"github.com/actuarigo/actuarigo/internal/runner"
)

// marked is the menu and item the bar marks.
func (e *env) marked() string {
	var s string
	e.js(`[...document.querySelectorAll(".menubar .menu.full.active")].map(w => w.dataset.menu).join(",") + " " + ([...document.querySelectorAll(".menubar [role=menuitem][aria-current=page]")].map(a => a.dataset.item)[0] || "")`, &s)
	return s
}

// The projection page: Save with no edit leaves both files as they were;
// the projection years write projection.yaml; the reserves dropdown writes
// the run file's reserves; a line with its own basis is named under it;
// the financial statements document, under the page, marks no menu.
func TestSettingsPage(t *testing.T) {
	e := newEnv(t)
	run, proj := filepath.Join(e.td, "e2e_run.yaml"), filepath.Join(e.td, "e2e_projection.yaml")
	runBefore, _ := os.ReadFile(run)
	projBefore, _ := os.ReadFile(proj)

	e.open("/projections/settings?s=statements")
	e.screenshot("settings")
	var saved bool
	e.js(saveClick, &saved)
	if after, _ := os.ReadFile(run); !bytes.Equal(runBefore, after) {
		t.Errorf("Save with no edit changed the run file:\n%s", after)
	}
	if after, _ := os.ReadFile(proj); !bytes.Equal(projBefore, after) {
		t.Error("Save with no edit changed the projection")
	}

	// Each product's reserve method is set on the product (PJ1b): the
	// projection's settings offer no reserves.
	e.projGo("statements")
	e.wait(`!!document.getElementById("statement-settings")`)
	var reserves bool
	e.js(`!!document.querySelector("select[aria-label='Reserves'], #field-reserves")`, &reserves)
	if reserves {
		t.Error("the projection's settings still offer reserves")
	}
	e.projGo("dates")
	e.typeIn(`#main input[aria-label='Projection horizon']`, "40")
	e.js(saveClick, &saved)
	if !saved {
		t.Fatal("Save did not finish")
	}
	if p, _ := os.ReadFile(ownProjectionFile(run)); !regexp.MustCompile(`(?m)^horizon_years: 40$`).Match(p) {
		t.Errorf("the horizon is not in the projection's own file:\n%s", p)
	}
	if rf, err := runner.LoadRunFile(run); err != nil || rf.Reserves != nil {
		t.Errorf("the run file has reserves: %v (%v)", rf.Reserves, err)
	}

	e.open("/doc/financials/" + enc(filepath.Join(e.td, "financials.yaml")))
	e.wait(`location.hash.startsWith("#/doc/financials/") && !/^Opening/.test(document.getElementById("main").textContent)`)
	if m := e.marked(); m != " " {
		t.Errorf("on the financial statements the bar marks %q", m)
	}
	e.noErrors("settings")
}

// Leaving the projection page with changes asks to save them; Cancel
// stays.
func TestLeavingSettings(t *testing.T) {
	e := newEnv(t)
	e.open("/projections/settings?s=dates")
	e.typeIn(`#main input[aria-label='Projection horizon']`, "45")
	e.js(`document.querySelector(".menubar .menu.full [data-item='outputs/runs']").click()`, nil)
	e.wait(`!!document.querySelector("dialog") && /Save changes to e2e_run\?/.test(document.querySelector("dialog").textContent)`)
	e.click("dialog .dfoot", "Cancel")
	e.wait(`location.hash === "#/projection?s=dates" && !document.querySelector("dialog")`)
	e.noErrors("leaving settings")
}

// Settings › Lines in this projection: unticking a line writes the run
// file's lines; the row links to the product; the scenarios note links to
// Economics › Scenarios. The old Lines route lands on Settings.
func TestSettingsLines(t *testing.T) {
	e := newEnv(t)
	run := filepath.Join(e.td, "e2e_run.yaml")
	e.open("/projections/lines")
	e.wait(`location.hash === "#/projection"`)
	e.projGo("liabilities")
	e.pickRuns("custom") // the tick list is Custom…'s (ST3b)
	e.wait(`!!document.querySelector("input[aria-label='Include term']")`)
	e.screenshot("settings_lines")
	var linked bool
	e.js(`!!document.querySelector("input[aria-label='Include term']").closest("[data-row]").querySelector("a[href='#/product/term']")`, &linked)
	if !linked {
		t.Error("the term row does not link to its product page")
	}
	var text string
	e.js(`(() => { document.querySelector("input[aria-label='Include term']").click(); return true; })()`, nil)
	e.projGo("summary")
	e.wait(`!/\bterm \(/.test(document.getElementById("proj-readback").textContent)`)
	e.js(`document.getElementById("proj-readback").textContent`, &text)
	if !strings.Contains(text, "preneed (in-force)") {
		t.Errorf("the read-back says %q", text)
	}
	e.projGo("liabilities")
	var saved bool
	e.js(saveClick, &saved)
	rf, err := runner.LoadRunFile(run)
	if err != nil || len(rf.Lines) != 10 || slices.Contains(rf.Lines, "term") {
		t.Errorf("the run file's lines: %v (%v)", rf.Lines, err)
	}

	e.projGo("scenarios")
	e.js(`document.querySelector("#field-scenarios input").placeholder`, &text)
	if text != "1" {
		t.Errorf("the scenarios to run's placeholder: %q", text)
	}
	e.js(`document.querySelector("#scenarios-card a[href='#/economics/sets']").click()`, nil)
	e.wait(`location.hash === "#/economics/sets"`)
	e.noErrors("settings lines")
}

// checkRun presses Check on the projection page and fails unless the run
// panel reports that the run checks.
func (e *env) checkRun() {
	e.t.Helper()
	var ok bool
	e.js(`(async () => {
		document.getElementById("proj-check").click();
		for (let i = 0; i < 120; i++) {
			await new Promise(r => setTimeout(r, 250));
			if (document.getElementById("check-ok")) return /The run checks/.test(document.getElementById("check-ok").textContent);
			if (document.querySelector("#runpanel-notice.bad")) return false;
		}
		return false;
	})()`, &ok)
	if !ok {
		var text string
		e.js(`document.getElementById("runpanel").textContent`, &text)
		e.t.Fatalf("Check did not report that the run checks: %.600s", text)
	}
}

// panelSeq is the run panel's run (its status' seq), -1 for none.
func (e *env) panelSeq() int {
	var n int
	e.js(`(() => { const b = document.getElementById("runpanel-bar"); return b ? Number(b.dataset.seq) : -1; })()`, &n)
	return n
}

// startRun presses Run on the projection page and waits until the run
// panel follows a new run (seq after the one before), returning its seq.
func (e *env) startRun() int {
	e.t.Helper()
	before := e.panelSeq()
	e.projOn("summary", "proj-run")
	e.wait(`!!document.getElementById("proj-run") && !document.getElementById("proj-run").disabled`)
	// The page can draw again after it opens (on a loaded machine): Run is
	// pressed once it is there and the page quiet, for at most 20 s more,
	// so the click does not land on a page being replaced.
	e.js(`(async () => {
		await new Promise(r => setTimeout(r, 300));
		const run = () => { const b = document.getElementById("proj-run"); return b && !b.disabled ? b : null; };
		for (let i = 0; i < 200 && !(`+quiet+` && run()); i++) await new Promise(r => setTimeout(r, 100));
		if (!run()) return false;
		run().click();
		return true;
	})()`, nil)
	e.wait(fmt.Sprintf(`(() => { const b = document.getElementById("runpanel-bar"); return !!b && Number(b.dataset.seq) > %d; })() || !!document.querySelector("#runpanel-notice.bad")`, before))
	var refused string
	e.js(`(() => { const n = document.querySelector("#runpanel-notice.bad"); return n ? n.textContent : ""; })()`, &refused)
	if refused != "" {
		e.t.Fatalf("Run refused: %s", refused)
	}
	return e.panelSeq()
}

// pressRun presses Run on the projection page and waits for the run
// panel's "<projection> done in … · Open results".
func (e *env) pressRun() {
	e.t.Helper()
	e.startRun()
	var ok bool
	e.js(`(async () => {
		for (let i = 0; i < 600; i++) {
			const b = document.getElementById("runpanel-bar");
			if (b && b.dataset.running === "no") return !!b.querySelector("[data-state=done]") && !!document.getElementById("runpanel-results");
			await new Promise(r => setTimeout(r, 500));
		}
		return false;
	})()`, &ok)
	if !ok {
		var text, log string
		e.js(`document.getElementById("runpanel").textContent`, &text)
		e.js(`document.getElementById("runpanel-log").textContent`, &log)
		e.t.Fatalf("the run did not finish: %s\n%s", text, log)
	}
	var done string
	e.js(`document.getElementById("runpanel-bar").textContent`, &done)
	// After Open results, the run line: the build that made the run and
	// when (CL2a).
	if !regexp.MustCompile(`^.+ done in .+Open resultsRun with Actuarigo .+ on \d{4}-\d\d-\d\d \d\d:\d\d\.Show log ▴✕$`).MatchString(done) {
		e.t.Errorf("when done: %q", done)
	}
}

// sameAsCLI runs the run file outside the GUI and fails on every output
// file of the page's run (but its run_log.txt) that differs byte for byte;
// it returns the page's output folder and how many files it compared.
func (e *env) sameAsCLI(run string) (string, int) {
	e.t.Helper()
	rf, err := runner.LoadRunFile(run)
	if err != nil {
		e.t.Fatal(err)
	}
	o := rf.Options(run)
	pageOut := o.Out
	// The server's build version is in the statements workbook's notes.
	o.Out, o.Version = filepath.Join(e.t.TempDir(), "cli"), "e2e"
	if err := runner.Run(context.Background(), o); err != nil {
		e.t.Fatal(err)
	}
	n := 0
	filepath.WalkDir(pageOut, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Base(p) == "run_log.txt" || filepath.Base(p) == "run_inputs.csv" || filepath.Base(p) == "run_manifest.yaml" {
			return err
		}
		rel, _ := filepath.Rel(pageOut, p)
		a, _ := os.ReadFile(p)
		b, err := os.ReadFile(filepath.Join(o.Out, rel))
		if err != nil || !bytes.Equal(a, b) {
			e.t.Errorf("%s differs from the run outside the GUI", rel)
		}
		n++
		return nil
	})
	return pageOut, n
}

// Check and Run on the projection page: Check reports in the run panel
// that the run checks; a run (with the sensitivities ticked on the page)
// gives the outputs a run of the same run file outside the GUI gives, file
// for file, with exactly the sensitivities ticked; the panel goes from
// Running to "done in" and Open results lands on the run's folder under the
// Outputs menu. With Advanced on, the worker count is on the Advanced section
// and Policy summary, Detail for policies, Load report and Seriatim on the
// Output section. The old Run route lands on the page with the log open.
func TestRunPage(t *testing.T) {
	e := newEnv(t)
	run := filepath.Join(e.td, "e2e_run.yaml")
	os.WriteFile(filepath.Join(e.td, "sens_e2e.yaml"), []byte("format_version: 2\nsensitivities:\n  - name: mort_a\n    lines:\n      preneed: sens/preneed_mort_up_10.yaml\n  - name: mort_b\n    lines:\n      preneed: sens/preneed_mort_up_10.yaml\n"), 0o644)
	raw, _ := os.ReadFile(run)
	raw = bytes.Replace(raw, []byte("sensitivities: sensitivities.yaml"), []byte("sensitivities: sens_e2e.yaml"), 1)
	raw = append(raw, []byte("lines: [preneed, term]\n")...)
	os.WriteFile(run, raw, 0o644)

	// No run yet: no panel.
	e.open("/projection")
	e.waitReadback([]string{"Projects "})
	var hidden bool
	e.js(`document.getElementById("runpanel").classList.contains("hidden")`, &hidden)
	if !hidden {
		t.Error("the run panel shows before any run")
	}
	// Check and Run are Summary's footer (PJ2a), no Save; a section's
	// footer Reset and Save.
	footer := `[...document.querySelectorAll("#page-foot button")].filter(b => b.offsetParent).map(b => b.textContent).join(",")`
	var strip string
	e.js(footer, &strip)
	if strip != "Check,Run" {
		t.Errorf("Summary's footer buttons: %q, want Check,Run", strip)
	}
	e.projGo("sensitivities")
	e.wait(`!!document.querySelector('input[aria-label="mort_b"]')`)
	e.js(footer, &strip)
	if strip != "Reset,Save" {
		t.Errorf("Sensitivities' footer buttons: %q, want Reset,Save", strip)
	}
	// The sensitivities to run are picked on the page; Run saves them.
	e.js(`document.querySelector('input[aria-label="mort_b"]').click()`, nil)
	e.projGo("summary")
	e.checkRun()
	if got, _ := os.ReadFile(run); !strings.Contains(string(got), "sensitivities_run:") || !strings.Contains(string(got), "mort_a") || strings.Contains(string(got), "mort_b") {
		t.Errorf("Check did not save sensitivities_run:\n%s", got)
	}
	e.screenshot("run_check_ok")
	e.startRun()
	var running string
	e.js(`(() => { const b = document.getElementById("runpanel-bar"); return b.dataset.running === "yes" ? b.textContent : "ended"; })()`, &running)
	if running != "ended" && !strings.HasPrefix(running, "Running e2e_run") {
		t.Errorf("while running, the panel reads %q", running)
	}
	e.wait(`document.getElementById("runpanel-bar").dataset.running === "no"`)
	var done string
	e.js(`document.getElementById("runpanel-bar").textContent`, &done)
	if !regexp.MustCompile(`^e2e_run done in .+Open results`).MatchString(done) {
		t.Fatalf("when done: %q", done)
	}
	// The run line (CL2a): the build that made the run and when, the
	// server's words; the same on Outputs below.
	var ranWith string
	e.js(`(document.getElementById("runpanel-ran-with") || {}).textContent || ""`, &ranWith)
	if !runLine.MatchString(ranWith) {
		t.Errorf("the panel's run line: %q", ranWith)
	}
	e.screenshot("run_finished")
	pageOut, n := e.sameAsCLI(run)
	if n < 10 {
		t.Errorf("only %d output files", n)
	}
	if _, err := os.Stat(filepath.Join(pageOut, "sensitivities", "mort_a")); err != nil {
		t.Error("mort_a did not run")
	}
	if _, err := os.Stat(filepath.Join(pageOut, "sensitivities", "mort_b")); err == nil {
		t.Error("mort_b ran, unticked")
	}

	// Show log opens the whole log; Esc in it closes it.
	e.clickSel("#runpanel-toggle")
	e.wait(`!!document.getElementById("runpanel-log") && document.activeElement === document.getElementById("runpanel-log")`)
	var log string
	e.js(`document.getElementById("runpanel-log").textContent`, &log)
	if !strings.Contains(log, "run file") || !regexp.MustCompile(`^actuarigo e2e \(rev unknown\), started \d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ\nrun file `).MatchString(log) {
		t.Errorf("the log: %.300s", log)
	}
	e.screenshot("run_log_open")
	e.js(`document.getElementById("runpanel-log").dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }))`, nil)
	e.wait(`!document.getElementById("runpanel-log") && document.getElementById("runpanel-toggle").textContent === "Show log ▴"`)

	// Open results: the summaries are listed, under Outputs.
	e.clickSel("#runpanel-results")
	e.wait(`location.hash === "#/outputs/run/" + encodeURIComponent(` + jsString(pageOut) + `) && !!document.querySelector(".outgroup")`)
	if m := e.marked(); !strings.HasPrefix(m, "outputs ") {
		t.Errorf("on the outputs the bar marks %q", m)
	}
	var text string
	e.js(`document.getElementById("main").textContent`, &text)
	if !strings.Contains(text, "sensitivity_summary.csv") || !strings.Contains(text, "aggregate_summary.csv") {
		t.Errorf("results page: %.400s", text)
	}
	var outLine string
	e.js(`(document.getElementById("outputs-ran-with") || {}).textContent || ""`, &outLine)
	if outLine != ranWith {
		t.Errorf("Outputs' run line %q, the panel's %q", outLine, ranWith)
	}
	e.screenshot("results")
	// The shot shows the run line under the folder's: the page's preview
	// scrolls itself into view first, then the page goes back to its top.
	e.wait(`!!document.querySelector("[data-file] table")`)
	e.js(`new Promise((r) => setTimeout(() => { document.getElementById("outputs-ran-with")?.scrollIntoView({ block: "center", behavior: "instant" }); r(true); }, 800))`, nil)
	e.vpShot("cl2a_outputs_run_line")
	// The sensitivity summary shows, with the summary measures' names.
	e.js(`[...document.querySelectorAll("#main a")].find((a) => a.firstChild && a.firstChild.textContent === "sensitivity_summary.csv").click()`, nil)
	e.wait(`!!document.querySelector("[data-file='sensitivity_summary.csv'] table")`)
	var cols []string
	e.js(`[...document.querySelector("[data-file='sensitivity_summary.csv'] table tr").children].map((c) => c.textContent)`, &cols)
	for _, c := range []string{"pv_outgo_less_premiums", "pv_annuitizations", "end_capital_and_surplus", "pv_outgo_less_premiums_delta"} {
		if !slices.Contains(cols, c) {
			t.Errorf("the sensitivity summary on the results page has no %s: %v", c, cols)
		}
	}

	// The old route: the projection page, the last run's log open.
	for _, old := range []string{"/projections/run", "/run"} {
		e.open(old)
		e.wait(`location.hash === "#/projection?run=1" && !!document.getElementById("proj-run") && !!document.getElementById("runpanel-log")`)
		e.clickSel("#runpanel-toggle")
	}

	// Advanced: the worker count on the Advanced section, what the run
	// writes on the Output section.
	e.open("/projection")
	e.waitReadback([]string{"Projects "})
	e.js(`document.querySelector("#advSwitch input").click()`, nil)
	e.projGo("advanced")
	e.wait(`!!document.querySelector("#advanced-card #field-workers")`)
	e.projGo("output")
	var outKeys []string
	e.js(`[...document.querySelectorAll("#output-card .row[id^='field-']")].map(f => f.id)`, &outKeys)
	if strings.Join(outKeys, ",") != "field-out,field-policy_summary,field-detail,field-load_report,field-seriatim" {
		t.Errorf("the Output section's fields: %v", outKeys)
	}
	var note bool
	e.js(`/Projections › Run/.test(document.getElementById("main").textContent)`, &note)
	if note {
		t.Error("the page still names Projections › Run")
	}
	e.js(`document.querySelector("#advSwitch input").click()`, nil)
	e.noErrors("run")
}

// runLine is the run line's words (CL2a): the build, with its short commit
// when one is recorded, and when the run finished.
var runLine = regexp.MustCompile(`^Run with Actuarigo \S+( \([0-9a-f]{1,12}(\+modified)?\))? on \d{4}-\d\d-\d\d \d\d:\d\d\.$`)

// Check with problems: the run panel lists them, in the error color; ✕
// dismisses them.
func TestCheckFinds(t *testing.T) {
	e := newEnv(t)
	run := filepath.Join(e.td, "e2e_run.yaml")
	raw, _ := os.ReadFile(run)
	raw = bytes.Replace(raw, []byte("nonforfeiture: none"), []byte("nonforfeiture: nonforfeiture/missing.yaml"), 1)
	raw = append(raw, []byte("lines: [preneed]\n")...)
	os.WriteFile(run, raw, 0o644)
	e.open("/projection")
	e.wait(`!!document.getElementById("proj-check")`)
	e.js(`(async () => { await new Promise(r => setTimeout(r, 300)); document.getElementById("proj-check").click(); return true; })()`, nil)
	e.wait(`!!document.getElementById("check-errors")`)
	var text string
	e.js(`document.getElementById("runpanel-notice").textContent`, &text)
	if !strings.Contains(text, "Check found:") || !strings.Contains(text, "missing.yaml") {
		t.Errorf("Check's problems: %q", text)
	}
	var bar bool
	e.js(`!!document.getElementById("runpanel-bar")`, &bar)
	if bar {
		t.Error("a run bar after Check, with no run")
	}
	e.screenshot("run_check_found")
	e.clickSel("#runpanel-notice button.x")
	e.wait(`document.getElementById("runpanel").classList.contains("hidden")`)
	e.noErrors("check finds")
}

// A run in progress: the panel follows it on every page (a product page
// here), Run waits while Check does not, Stop stops it, and ✕ hides the
// bar until the next run.
func TestRunPanelSwitchesServerInstance(t *testing.T) {
	e := newEnv(t)
	e.open("/home")
	e.js(`(async () => {
		const { api } = await import("./api.js");
		const { runPanel } = await import("./shell.js");
		await runPanel.status();
		window.testRunStatus = { instance: "old", seq: 5, name: "Old", text: "old server log" };
		api.runStatus = async (since) => {
			const { text, ...state } = window.testRunStatus;
			return { ...state, started: true, running: false, out: "output", log: text.slice(since), next: text.length };
		};
		runPanel.open(true);
		runPanel.follow();
	})()`, nil)
	e.wait(`document.querySelector("#runpanel-bar")?.dataset.seq === "5" && document.querySelector("#runpanel-log")?.textContent.includes("old server log")`)
	e.js(`(async () => {
		window.testRunStatus = { instance: "new", seq: 1, name: "New", text: "new server log" };
		(await import("./shell.js")).runPanel.follow();
	})()`, nil)
	e.wait(`document.querySelector("#runpanel-bar")?.dataset.seq === "1" && document.querySelector("#runpanel-log")?.textContent.trim() === "new server log"`)
	e.noErrors("run panel on a new server instance")
}

func TestRunPanelStop(t *testing.T) {
	serial(t) // HoldRunsForTest holds every server's runs in the process
	release, restore := gui.HoldRunsForTest()
	defer restore()
	defer release()
	e := newEnv(t)
	// One product, no sensitivities: Stop stops the run as it starts.
	os.WriteFile(filepath.Join(e.td, "e2e_run.yaml"), []byte("projection: e2e_projection.yaml\nnonforfeiture: none\nfinancials: none\nlines: [preneed]\nout: "+filepath.Join(filepath.Dir(e.td), "out")+"\n"), 0o644)
	e.open("/projection")
	seq := e.startRun()
	var run struct {
		Disabled  bool
		Title     string
		Check     bool
		Bar, Stop string
	}
	e.js(`({ Disabled: document.getElementById("proj-run").disabled, Title: document.getElementById("proj-run").title, Check: !document.getElementById("proj-check").disabled,
		Bar: document.querySelector("#runpanel-bar .rprun").textContent, Stop: document.getElementById("runpanel-stop").textContent })`, &run)
	if !run.Disabled || run.Title != "Another run is in progress" || !run.Check || run.Bar != "Running e2e_run" || run.Stop != "Stop" {
		t.Errorf("during a run: %+v", run)
	}
	e.screenshot("run_running")

	// On a product page, the panel still follows it, collapsed.
	e.open("/product/term")
	e.wait(`document.getElementById("runpanel-bar") && document.getElementById("runpanel-bar").dataset.running === "yes" && /^Running e2e_run/.test(document.getElementById("runpanel-bar").textContent)`)
	// The run is held before the runner starts, so its log is still empty:
	// the run file follows the runner's first line, the build's stamp
	// (CL2a). The progress is the elapsed time alone, and a log line it
	// shows is at most 80 characters.
	var progress string
	e.js(`document.querySelector("#runpanel-bar .rpprogress").textContent`, &progress)
	if parts := strings.Split(progress, " · "); progress == "" || len(parts) > 1 && len([]rune(parts[0])) > 80 {
		t.Errorf("the progress: %q", progress)
	}
	// The panel sits under the page: the main area's end is above it.
	var under bool
	e.js(`(() => { window.scrollTo(0, document.body.scrollHeight); const p = document.getElementById("runpanel").getBoundingClientRect(), m = document.getElementById("main").getBoundingClientRect(); return m.bottom <= p.top + 1 && p.bottom <= innerHeight + 1; })()`, &under)
	if !under {
		t.Error("the run panel hides the page's end")
	}
	e.clickSel("#runpanel-toggle")
	e.wait(`!!document.getElementById("runpanel-log")`)
	e.screenshot("run_running_log")
	// Open stays open on another page.
	e.open("/liabilities/products")
	e.wait(`!!document.getElementById("runpanel-log") && document.getElementById("runpanel-toggle").textContent === "Hide log ▾"`)

	e.clickSel("#runpanel-stop")
	e.wait(`document.getElementById("runpanel-bar").dataset.running === "no"`)
	var stopped string
	e.js(`document.querySelector("#runpanel-bar [data-state]").textContent`, &stopped)
	if !strings.HasPrefix(stopped, "e2e_run stopped: stopped by the user") {
		t.Errorf("after Stop: %q", stopped)
	}
	e.screenshot("run_stopped")
	e.clickSel("#runpanel-close")
	e.wait(`document.getElementById("runpanel").classList.contains("hidden")`)
	// Hidden until the next run, on every page.
	e.open("/projection")
	e.wait(`!!document.getElementById("proj-run") && !document.getElementById("proj-run").disabled`)
	e.js(`document.getElementById("runpanel").classList.contains("hidden")`, &under)
	if !under {
		t.Error("the run panel came back before the next run")
	}
	release()
	if next := e.startRun(); next <= seq {
		t.Errorf("the next run's seq %d, after %d", next, seq)
	}
	e.wait(`document.getElementById("runpanel-bar").dataset.running === "no" && !!document.getElementById("runpanel-results")`)
	e.noErrors("run panel stop")
}

// Home's queue in the panel: "Queue: e2e_run, then p2" while it runs; when
// it ends the line counts the runs and names each that didn't run.
func TestRunPanelQueue(t *testing.T) {
	serial(t) // HoldRunsForTest holds every server's runs in the process
	release, restore := gui.HoldRunsForTest()
	defer restore()
	defer release()
	e := newEnvWith(t, homeProjection)
	run := filepath.Join(e.td, "e2e_run.yaml")
	os.WriteFile(run, []byte("projection: e2e_projection.yaml\nnonforfeiture: none\nfinancials: none\nlines: [preneed]\nout: "+filepath.Join(filepath.Dir(e.td), "out")+"\n"), 0o644)
	os.MkdirAll(filepath.Join(e.td, "projections"), 0o755)
	// p2 names no output folder: its run fails.
	os.WriteFile(filepath.Join(e.td, "projections", "p2.yaml"), []byte("projection: ../e2e_projection.yaml\nnonforfeiture: none\nfinancials: none\nlines: [preneed]\n"), 0o644)

	e.open("")
	e.wait(`document.querySelectorAll("article.hrow").length === 2 && !document.getElementById("home-run-queue").disabled && /\(2\)/.test(document.getElementById("home-run-queue").textContent)`)
	e.clickSel("#home-run-queue")
	e.wait(`!!document.getElementById("runpanel-queue")`)
	var text string
	e.js(`document.getElementById("runpanel-queue").textContent + " | " + document.querySelector("#runpanel-bar .rprun").textContent`, &text)
	if text != "Queue: e2e_run, then p2 | Running e2e_run" {
		t.Errorf("the queue in the panel: %q", text)
	}
	var marks string
	e.js(`(document.querySelector("[data-stop='e2e_run']") ? "stop" : "") + "," + (document.querySelector("[data-waiting='p2']") ? "waiting" : "")`, &marks)
	if marks != "stop,waiting" {
		t.Errorf("Home's rows while the queue runs: %q", marks)
	}
	e.screenshot("run_queue")
	release()
	e.wait(`document.getElementById("runpanel-bar") && document.getElementById("runpanel-bar").dataset.running === "no" && !!document.querySelector("#runpanel [data-failed]")`)
	var end struct{ Line, Failed string }
	e.js(`({ Line: document.querySelector("#runpanel-bar [data-state]").textContent, Failed: [...document.querySelectorAll("#runpanel [data-failed]")].map(f => f.textContent).join(" / ") })`, &end)
	// The panel says p2 didn't run and leads to its card, which says why
	// (each message once, EM_1).
	if end.Line != "Queue done: 1 of 2 ran" || end.Failed != "Didn't run: p2 · See why" {
		t.Errorf("when the queue ended: %+v", end)
	}
	e.wait(`!!document.querySelector("article[data-projection='p2'] .tag.warn")`)
	var why struct{ Card, Href string }
	e.js(`({ Card: document.querySelector("article[data-projection='p2'] .tag.warn").textContent, Href: document.querySelector("#runpanel [data-why-run='p2']").getAttribute("href") })`, &why)
	if why.Card != "Didn't run: choose an output folder" || why.Href != "#/home?s=home-row-p2" || strings.Contains(e.textOfSel("#runpanel"), "output folder") {
		t.Errorf("the failure's one place: %+v", why)
	}
	e.screenshot("run_queue_failed")
	e.noErrors("run panel queue")
}

// The run file's Result store (the LCF store, VB01_2a) is on the
// projection page's Advanced section, with its help, and saves as the run
// file's store:.
func TestRunPageResultStore(t *testing.T) {
	e := newEnv(t)
	run := filepath.Join(e.td, "e2e_run.yaml")
	e.open("/projection")
	e.waitReadback([]string{"Projects "})
	e.js(`document.querySelector("#advSwitch input").click()`, nil)
	e.projGo("advanced")
	e.wait(`!!document.querySelector("#advanced-card #field-store [data-browse]")`)
	var text string
	e.js(`document.querySelector("#advanced-card #field-store").textContent`, &text)
	if !strings.Contains(text, "Result store") || !strings.Contains(text, "reporting setup") {
		t.Errorf("the Result store field reads %q", text)
	}
	os.MkdirAll(filepath.Join(e.td, "my_store"), 0o755)
	e.clickSel("#advanced-card #field-store [data-browse]")
	e.pickFolder(filepath.Join(e.td, "my_store"))
	e.wait(`document.querySelector("#advanced-card #field-store [data-file-name]").textContent === "my_store"`)
	var saved bool
	e.js(saveClick, &saved)
	if !saved {
		t.Fatal("the projection page did not save")
	}
	rf, err := runner.LoadRunFile(run)
	if err != nil {
		t.Fatal(err)
	}
	if rf.Store != "my_store" {
		raw, _ := os.ReadFile(run)
		t.Errorf("the run file's store after saving: %q\n%s", rf.Store, raw)
	}
	e.js(`document.querySelector("#advSwitch input").click()`, nil)
	e.noErrors("result store")
}

// textOfSel is the text of the first element sel matches ("" for none).
func (e *env) textOfSel(sel string) string {
	var s string
	e.js(`(document.querySelector(`+strconv.Quote(sel)+`) || {}).textContent || ""`, &s)
	return s
}
