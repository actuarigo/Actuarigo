//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting/period"
	"github.com/actuarigo/actuarigo/reporting/session"
)

// signOffFolder is the EBS fixture's closes, its first close made (as the
// command line's period new does) and not run.
func signOffFolder(t *testing.T, e *env) (*period.Folder, string) {
	t.Helper()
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
	return f, dir
}

// cells are the strip's cells as the page draws them: "date|state|total".
const cells = `[...document.querySelectorAll(".kr-timeline .kr-period")].map((c) => [c.querySelector("strong").textContent, c.querySelector("[data-close-state]").textContent, c.querySelector("[data-close-total]").textContent].join("|"))`

// foot is the ids of Results' foot buttons, in their order, and its
// sentence.
const foot = `[...document.querySelectorAll("#results-new-close, #valuation-run, #results-check, #results-reopen, #results-sign")].map((b) => b.id).join(" ") + "|" + (document.getElementById("results-foot-sentence")?.textContent || "")`

// CL1a on the EBS fixture: run a close from Results and sign it off in its
// foot (the dialog's name blank at first); its cell and Home say so. New
// close, run: two cells, the unsigned line gone from Results' note. Choose
// the earlier cell: its results, Check and Re-open… and no Run; Check says
// it is as it was signed. Sign the current close: its dated values are
// read only and another input still saves. Re-open the earlier close with
// a reason: the dialog named the later close, which then needs to run
// again, on its cell and on Home. Back returns to the close chosen before.
func TestValuationSignOff(t *testing.T) {
	e := newReportingFixtureEnv(t, "ebs")
	_, dir := signOffFolder(t, e)
	e.open("/valuation/ebs/results")
	e.wait(`!!document.getElementById("valuation-run")`)
	e.wait(cells + `.join("/") === "2026-01-31|Not run|—"`)
	e.clickSel("#valuation-run")
	e.waitRun(`/^2026-01-31\|Ran 20.*, not signed off\|[0-9,.]+$/.test(` + cells + `.join("/"))`)
	e.afterRun(`!!document.getElementById("results-sign")`)
	e.wait(foot + ` === "results-new-close valuation-run results-sign|"`)
	e.vpShot("cl1a_one_close")
	e.ruleCheck("Results with one close run")

	// Sign off…: the name blank (none used yet), a sentence on what it does.
	e.clickSel("#results-sign")
	e.wait(`!!document.querySelector("dialog[open] [data-sign-name]")`)
	var dlg struct{ Title, Name, Sentence string }
	e.js(`(() => ({Title: document.querySelector("dialog[open] h2").textContent, Name: document.querySelector("dialog[open] [data-sign-name]").value, Sentence: document.querySelector("dialog[open] [data-close-sentence]").textContent}))()`, &dlg)
	if dlg.Title != "Sign off · 2026-01-31 close" || dlg.Name != "" || !strings.HasPrefix(dlg.Sentence, "Signing off keeps this close's results") {
		t.Fatalf("Sign off…: %+v", dlg)
	}
	e.typeIn(`dialog[open] [data-sign-name]`, "Z. Tester")
	e.clickSel("dialog[open] .dfoot button.primary")
	e.wait(`!document.querySelector("dialog[open]") && ` + cells + `[0].startsWith("2026-01-31|Signed off by Z. Tester on ")`)
	e.wait(foot + ` === "results-new-close results-check results-reopen|The 2026-01-31 close is signed off, so its results stay as they are."`)
	e.open("/home")
	e.wait(`document.querySelector('[data-valuation="ebs"] .hfresh')?.textContent === "Signed off" && !!document.querySelector('[data-new-close="ebs"]') && !document.querySelector('[data-valuation="ebs"] [data-run-valuation]')`)

	// New close… from Home: the valuation's dialog; make it and run it.
	e.clickSel(`[data-new-close="ebs"]`)
	e.wait(`!!document.querySelector("dialog[open] [data-close-input]")`)
	e.typeIn(`dialog[open] [data-close-input]`, "2026-04-30")
	e.clickSel("dialog[open] .dfoot button.primary")
	e.wait(`!document.querySelector("dialog[open]") && ` + cells + `.length === 2`)
	e.clickSel("#valuation-run")
	e.waitRun(`/^2026-04-30\|Ran /.test(` + cells + `[1])`)
	e.afterRun(`!!document.getElementById("results-sign")`)
	var note string
	e.js(`document.querySelector("[data-unsigned]") ? "unsigned line" : ""`, &note)
	if note != "" {
		t.Fatal("Results still says the earlier close is not signed off")
	}
	e.wait(`document.querySelector(".kr-period.on strong").textContent === "2026-04-30"`)

	// Choose the earlier close: its results and its foot.
	e.clickSel(`.kr-period[data-close="2026-01-31"]`)
	e.wait(`location.hash === "#/valuation/ebs/results?close=2026-01-31" && document.querySelector(".kr-period.on strong").textContent === "2026-01-31"`)
	e.wait(foot + ` === "results-check results-reopen|"`)
	e.wait(`/^Valuation date 2026-01-31 · ran 20.* · signed off$/.test(document.querySelector("#valuation-status")?.textContent || "") && !!document.querySelector('#valuation-results [data-line="total"]')`)
	var rail string
	e.js(`document.querySelector(".product span")?.textContent || ""`, &rail)
	if rail != "Bermuda EBS valuation · close 2026-04-30" {
		t.Errorf("the rail's line moved to the earlier close: %q", rail)
	}
	e.ruleCheck("Results on an earlier close")
	// Check: the line under the strip.
	e.clickSel("#results-check")
	e.waitRun(`document.getElementById("valuation-check")?.textContent === "The 2026-01-31 close is as it was signed."`)

	// Back to the current close (Back), sign it: the inputs' line, the dated
	// values read only, another input saved.
	e.act(`(() => { history.back(); return true; })()`)
	e.wait(`location.hash === "#/valuation/ebs/results" && document.querySelector(".kr-period.on strong").textContent === "2026-04-30"`)
	e.clickSel("#results-sign")
	e.wait(`document.querySelector("dialog[open] [data-sign-name]")?.value === "Z. Tester"`)
	e.clickSel("dialog[open] .dfoot button.primary")
	e.wait(`!document.querySelector("dialog[open]") && ` + cells + `[1].startsWith("2026-04-30|Signed off by Z. Tester")`)
	e.open("/valuation/ebs/capital")
	e.wait(`document.querySelector("[data-signed-note]")?.textContent === "The 2026-04-30 close is signed off. Changes here apply from the next close."`)
	var ro struct{ Dated, Other bool }
	e.js(`(() => ({Dated: document.querySelector('.kgroup[data-group="Modified ECR at 2026-04-30"]')?.inert === true, Other: !document.querySelector('[data-row="setting:coc_rate"]').closest(".kgroup").inert}))()`, &ro)
	if !ro.Dated || !ro.Other {
		t.Fatalf("read only on a signed close: %+v", ro)
	}
	e.typeIn(`[data-row="setting:coc_rate"] input`, "0.07")
	e.save()
	e.wait(`document.getElementById("unsaved").classList.contains("hidden")`)
	if raw, err := os.ReadFile(filepath.Join(dir, "reporting/setup.yaml")); err != nil || !strings.Contains(string(raw), "coc_rate: 0.07") {
		t.Fatalf("a save on a signed close: %v\n%s", err, raw)
	}

	// Re-open the earlier close with a reason.
	e.open("/valuation/ebs/results?close=2026-01-31")
	e.wait(`!!document.getElementById("results-reopen")`)
	e.clickSel("#results-reopen")
	e.wait(`!!document.querySelector("dialog[open] [data-reopen-reason]")`)
	var said string
	e.js(`document.querySelector("dialog[open] [data-close-sentence]").textContent`, &said)
	if said != "The 2026-01-31 close can be run again, and it will need signing off again. The 2026-04-30 close was measured from it, so it will need to run again." {
		t.Fatalf("Re-open…: %q", said)
	}
	e.typeIn(`dialog[open] [data-reopen-reason]`, "corrected in-force file")
	e.clickSel("dialog[open] .dfoot button.primary")
	e.wait(`!document.querySelector("dialog[open]") && ` + cells + `[0].startsWith("2026-01-31|Re-opened on ") && ` + cells + `[0].includes(": corrected in-force file|") && ` + cells + `[1].startsWith("2026-04-30|Needs to run again|")`)
	// The re-opened close: Run, and, run before, Sign off… again.
	e.wait(foot + ` === "valuation-run results-sign|"`)
	// The earlier Check spoke for the signature re-opening removed
	// (group 98): no line under the strip until the close is checked again.
	e.wait(`!document.getElementById("valuation-check")?.textContent`)
	e.open("/home")
	e.wait(`document.querySelector('[data-valuation="ebs"] .hfresh')?.textContent === "Needs to run again · the 2026-01-31 close was re-opened after this one ran"`)
	e.noErrors("sign-off")
}

// The screenshots beside the mockups (VP_SHOTS): four closes, three signed
// and the current one run, with the current chosen and with an earlier one
// chosen, the two dialogs; then a fifth close, more than four.
func TestValuationClosesShots(t *testing.T) {
	if os.Getenv("VP_SHOTS") == "" {
		t.Skip("VP_SHOTS names no folder")
	}
	e := newReportingFixtureEnv(t, "ebs")
	signOffFolder(t, e)
	dates := []string{"2026-01-31", "2026-03-31", "2026-05-31", "2026-07-31", "2026-09-30"}
	e.open("/valuation/ebs/results")
	e.wait(`!!document.getElementById("valuation-run")`)
	// Each close made, run and signed as the page does, through its calls.
	runClose := func(i int) {
		e.js(`(async () => {
			const {api} = await import('/api.js');
			if (`+jsString(dates[i])+` !== "2026-01-31") await api.newClose("ebs", {date: `+jsString(dates[i])+`});
			await api.runValuation("ebs");
			for (;;) { await new Promise((r) => setTimeout(r, 200)); const st = await api.runStatus(); if (st.started && !st.running) return st.error || ""; }
		})()`, nil)
	}
	sign := func(i int) {
		e.js(`(async () => { const {api} = await import('/api.js'); await api.signClose("ebs", `+jsString(dates[i])+`, "Z. Stenberg"); return true; })()`, nil)
	}
	for i := 0; i < 4; i++ {
		runClose(i)
		if i < 3 {
			sign(i)
		}
	}
	e.open("/home")
	e.open("/valuation/ebs/results")
	e.wait(cells + `.length === 4 && !!document.getElementById("results-sign")`)
	e.vpShot("cl1a_four_closes_current")
	e.clickSel("#results-sign")
	e.wait(`!!document.querySelector("dialog[open] [data-sign-name]")`)
	e.typeIn(`dialog[open] [data-sign-name]`, "Z. Stenberg")
	e.vpShot("cl1a_sign_off_dialog")
	e.clickSel("dialog[open] .dhead button.x")
	e.clickSel(`.kr-period[data-close="2026-03-31"]`)
	e.wait(`document.querySelector(".kr-period.on strong").textContent === "2026-03-31" && !!document.getElementById("results-reopen")`)
	e.vpShot("cl1a_earlier_chosen")
	e.clickSel("#results-reopen")
	e.wait(`!!document.querySelector("dialog[open] [data-reopen-reason]")`)
	e.vpShot("cl1a_re_open_dialog")
	e.clickSel("dialog[open] .dhead button.x")
	sign(3)
	runClose(4)
	e.open("/home")
	e.open("/valuation/ebs/results")
	e.wait(cells + `.length === 4 && !!document.querySelector('.kr-timeline [data-step="earlier"]') && !document.querySelector('.kr-timeline [data-step="later"]')`)
	e.vpShot("cl1a_more_than_four")
	e.clickSel(`.kr-timeline [data-step="earlier"]`)
	e.wait(cells + `[0].startsWith("2026-01-31|") && !!document.querySelector('.kr-timeline [data-step="later"]') && !document.querySelector('.kr-timeline [data-step="earlier"]')`)
}
