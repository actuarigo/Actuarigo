//go:build e2e && sweep

package e2e

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/gui"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// CL5 item 1, the close walk, as a user makes it, from no model: the
// start screen, New model; a term product whose mortality is a shipped
// table from the library, through the table browser; a projection run; a
// valuation (Bermuda EBS), its inputs typed on its own pages (the block's
// method, the entity's Modified ECR, the three curves as new tables); its
// first close run and signed off; New close, its risk-free curve a new
// table, run; the analysis of change with its two economic steps, the
// risk-free step's inputs opened; the first close re-opened, the second
// needing to run again; Save model as, the app started again and the copy
// opened from the recent list (its inputs the original's; its closes not
// copied, as Save model as copies no run history). Every step is reached
// from the blank model: none needs the EBS fixture.
//
// Along the way (CL5 items 3 and 4): every run folder and close folder the
// walk made carries the same build stamp, which Outputs, the run panel and
// Results show; Results carries the basis's unvetted sentence for every
// chosen close, and the Analysis of change for every close it shows.
func TestCLWalk(t *testing.T) {
	w := walkToFirstClose(t)
	e, srv, native, bin, dir, dirs, model := w.e, w.srv, w.native, w.bin, w.dir, w.dirs, w.model
	panelLine, outLine, first := w.panelLine, w.outLine, w.first

	// 8. Signed off, by name.
	e.clickSel("#results-sign")
	e.wait(`!!document.querySelector("dialog[open] [data-sign-name]")`)
	e.typeIn(`dialog[open] [data-sign-name]`, "Z. Walker")
	e.clickSel("dialog[open] .dfoot button.primary")
	e.wait(`!document.querySelector("dialog[open]") && ` + cells + `[0].startsWith("2026-01-31|Signed off by Z. Walker on ")`)
	e.open("/home")
	e.wait(`document.querySelector('[data-valuation="Bermuda_EBS"] .hfresh')?.textContent === "Signed off" && !!document.querySelector('[data-new-close="Bermuda_EBS"]')`)

	// 9. New close…, its own risk-free and risk margin curves (higher
	// rates), run.
	e.open("/valuation/Bermuda_EBS/results")
	e.wait(`!!document.getElementById("results-new-close")`)
	e.clickSel("#results-new-close")
	e.wait(`!!document.querySelector("dialog[open] [data-close-input]")`)
	e.typeIn(`dialog[open] [data-close-input]`, "2026-04-30")
	e.clickSel("dialog[open] .dfoot button.primary")
	e.wait(`!document.querySelector("dialog[open]") && ` + cells + `.length === 2`)
	for _, c := range []string{"sba_curve", "rm_curve"} {
		e.walkCurve("Bermuda_EBS", c, [][2]string{{"1y", "0.04"}, {"5y", "0.045"}, {"10y", "0.05"}})
	}
	// The standard approach discount curve is left as it was: the new
	// close reads the first close's table.
	e.open("/valuation/Bermuda_EBS/scenarios")
	e.wait(`/2026-01-31[\\/]sa_discount\.csv$/.test(document.querySelector('[data-row="setting:sa_curve"] input')?.title || "")`)
	e.open("/valuation/Bermuda_EBS/results")
	e.wait(`!!document.getElementById("valuation-run")`)
	e.clickSel("#valuation-run")
	e.waitRun(`/^2026-04-30\|Ran 20.*, not signed off\|[0-9,.]+$/.test(` + cells + `[1])`)
	e.afterRun(`!!document.getElementById("results-sign")`)

	// 10. The analysis of change: the steps from the signed close, the
	// economic step in two, adding up; the risk-free step's inputs.
	e.open("/valuation/Bermuda_EBS/change")
	e.wait(`!!document.querySelector("#valuation-change [data-change-view]")`)
	var lines []string
	e.js(changeLines, &lines)
	var names []string
	labels := map[string]string{}
	for _, l := range lines {
		p := strings.Split(l, "|")
		names = append(names, p[0])
		labels[p[0]] = p[1]
	}
	if !slices.Contains(names, "economic_risk_free") || !slices.Contains(names, "economic_spreads") || slices.Contains(names, "economic") ||
		slices.Index(names, "economic_risk_free") > slices.Index(names, "economic_spreads") || names[0] != "opening" || !slices.Contains(names, "closing") {
		t.Fatalf("the analysis of change's lines: %v", lines)
	}
	if labels["opening"] != "2026-01-31 close, as signed off" || labels["economic_risk_free"] != "Risk-free rate update" || labels["economic_spreads"] != "Spread update" {
		t.Errorf("the lines' labels: %v", labels)
	}
	var change struct{ Foot, Subtitle, Opening string }
	e.js(`({Foot: document.querySelector("[data-change-foot]").textContent, Subtitle: document.getElementById("change-subtitle").textContent,
		Opening: document.querySelector('#valuation-change tr[data-name="opening"] td.kr-number:last-child').textContent})`, &change)
	if change.Foot != "The steps add up to the change in technical provisions." || change.Subtitle != "2026-01-31 to 2026-04-30" || change.Opening != first {
		t.Errorf("the analysis of change: %+v (the first close's total %s)", change, first)
	}
	t.Logf("the analysis of change: %q", lines)
	// Only the risk-free and risk margin curves changed, sa_curve carried
	// unchanged: model set-up and the spread update move by 0 (CL6; the
	// standard approach discount curve is a risk-free curve, CL6b, and
	// nothing else in the market changed), and the closing line is the
	// close's own total.
	moved := map[string]string{}
	for _, l := range lines {
		if p := strings.Split(l, "|"); len(p) > 3 {
			moved[p[0]] = p[2]
			if p[0] == "closing" {
				moved["closing_after"] = p[3]
			}
		}
	}
	for _, step := range []string{"model_setup", "economic_spreads"} {
		if moved[step] != "0.00" {
			t.Errorf("%s moved %q, want 0.00: only the risk-free curves changed, sa_curve unchanged (%q)", step, moved[step], lines)
		}
	}
	var second string
	e.js(`document.querySelector('.kr-period[data-close="2026-04-30"] [data-close-total]').textContent`, &second)
	if moved["closing_after"] != second {
		t.Errorf("the closing line %q, the close's total %q", moved["closing_after"], second)
	}
	var riskFree string
	e.js(`document.querySelector('#valuation-change tr[data-name="economic_risk_free"] td.kr-number').textContent`, &riskFree)
	if riskFree == "0.00" || riskFree == "—" {
		t.Errorf("the risk-free rate update (a new risk margin curve) moved nothing: %q", riskFree)
	}
	e.clickSel(`[data-step-inputs="economic_risk_free"]`)
	e.wait(`!!document.querySelector('tr[data-step-list="economic_risk_free"] li[data-input]')`)
	var stepInputs []string
	e.js(`[...document.querySelectorAll('tr[data-step-list="economic_risk_free"] li[data-input]')].map((li) => li.querySelector(".vin-head").textContent)`, &stepInputs)
	t.Logf("the risk-free step's inputs: %q", stepInputs)
	if len(stepInputs) == 0 {
		t.Errorf("the risk-free step lists no input")
	}
	e.clickSel(`[data-step-inputs="model_setup"]`)
	e.wait(`!!document.querySelector('tr[data-step-list="model_setup"]')`)
	var setup string
	e.js(`document.querySelector('tr[data-step-list="model_setup"]').textContent`, &setup)
	t.Logf("the model set-up step's inputs: %q", setup)
	e.ruleCheck("the walk's analysis of change")
	e.unvetted("the Analysis of change, 2026-04-30")
	e.clickSel(`.kr-period[data-close="2026-01-31"]`)
	e.wait(`document.getElementById("change-empty")?.textContent === "This is the valuation's first close, so there is nothing to compare it with."`)
	e.unvetted("the Analysis of change, 2026-01-31")

	// Results, each close chosen: the unvetted sentence and the build.
	for _, date := range []string{"2026-01-31", "2026-04-30"} {
		e.open("/valuation/Bermuda_EBS/results?close=" + date)
		e.wait(`document.querySelector(".kr-period.on strong")?.textContent === "` + date + `" && !!document.querySelector('#valuation-results [data-line="total"]')`)
		e.unvetted("Results, " + date)
		var status string
		e.js(`document.getElementById("valuation-status").textContent`, &status)
		if !strings.Contains(status, " with Actuarigo e2e") {
			t.Errorf("Results' subtitle on %s names no build: %q", date, status)
		}
	}

	// 11. The second close signed off, then the first re-opened: the
	// second needs to run again.
	e.open("/valuation/Bermuda_EBS/results")
	e.wait(`!!document.getElementById("results-sign")`)
	e.clickSel("#results-sign")
	e.wait(`document.querySelector("dialog[open] [data-sign-name]")?.value === "Z. Walker"`)
	e.clickSel("dialog[open] .dfoot button.primary")
	e.wait(`!document.querySelector("dialog[open]") && ` + cells + `[1].startsWith("2026-04-30|Signed off by Z. Walker on ")`)
	e.open("/valuation/Bermuda_EBS/results?close=2026-01-31")
	e.wait(`!!document.getElementById("results-reopen")`)
	e.clickSel("#results-reopen")
	e.wait(`!!document.querySelector("dialog[open] [data-reopen-reason]")`)
	e.typeIn(`dialog[open] [data-reopen-reason]`, "a later in-force file")
	e.clickSel("dialog[open] .dfoot button.primary")
	e.wait(`!document.querySelector("dialog[open]") && ` + cells + `[0].startsWith("2026-01-31|Re-opened on ") && ` + cells + `[1].startsWith("2026-04-30|Needs to run again|")`)
	var states []string
	e.js(cells, &states)
	e.open("/home")
	e.wait(`document.querySelector('[data-valuation="Bermuda_EBS"] .hfresh')?.textContent === "Needs to run again · the 2026-01-31 close was re-opened after this one ran"`)

	// The stamp: every run folder and close folder the walk made, and the
	// pages.
	walkStamps(t, model, "actuarigo e2e (rev unknown)")
	if !strings.HasPrefix(panelLine, "Run with Actuarigo e2e on ") || outLine != panelLine {
		t.Errorf("the run panel's line %q, Outputs' %q", panelLine, outLine)
	}
	e.noErrors("the close walk")

	// 12. Save model as…, the app started again, the copy opened from the
	// recent list.
	srv.SetPicker(native)
	e.reload()
	copies := filepath.Join(dir, "copies")
	os.MkdirAll(copies, 0o755)
	e.open("/home")
	e.wait(modelBtn("Walk"))
	e.modelMenuPick("Save model as…")
	e.fillModelDialog(native, "Walk copy", copies)
	e.wait(`location.hash === "#/home" && ` + modelBtn("Walk copy"))
	r := startServerWithTimeout(t, bin, filepath.Join(dir, "nothing"), dirs, nil, func(s *gui.Server) { s.OpenAtStart("", "", nil) }, valuationSweepBrowserLifetime)
	r.open("/home")
	r.wait(`!!document.getElementById("home-start") && document.querySelector('[data-col="recent"] [data-recent]')?.dataset.recent === "Walk copy"`)
	r.clickSel(`[data-col="recent"] [data-recent="Walk copy"]`)
	r.wait(modelBtn("Walk copy") + ` && !!document.querySelector('[data-valuation="Bermuda_EBS"]')`)
	// The copy's inputs are the original's (its tables, its valuation and
	// both closes' curves inside it), but not its closes: Save model as
	// copies no run history (MF D9), a valuation's closes with it, so the
	// copy's valuation has no close and its row says Not run, where the
	// original's says out of date.
	var row struct{ State, Close string }
	r.js(`(() => { const v = document.querySelector('[data-valuation="Bermuda_EBS"]'); return {State: v.querySelector(".hfresh")?.textContent || "", Close: v.textContent.includes("No close yet") ? "none" : "some"}; })()`, &row)
	if row.State != "Not run" || row.Close != "none" {
		t.Errorf("the copy's valuation row: %+v", row)
	}
	cp := filepath.Join(copies, "Walk copy")
	for _, f := range []string{"tables/USA_Mortality/2017_cso_loaded_anb.csv", "config/valuations/Bermuda_EBS.yaml", "config/valuations/Bermuda_EBS/curves/2026-01-31/risk_free.csv", "config/valuations/Bermuda_EBS/curves/2026-04-30/risk_free.csv"} {
		if _, err := os.Stat(filepath.Join(cp, filepath.FromSlash(f))); err != nil {
			t.Errorf("the copy has no %s: %v", f, err)
		}
	}
	if _, err := os.Stat(filepath.Join(cp, "config", "valuations", "Bermuda_EBS", "closes")); err == nil {
		t.Errorf("the copy holds the original's closes")
	}
	r.open("/valuation/Bermuda_EBS/results")
	r.wait(`!!document.getElementById("valuation-page") && !document.querySelector(".kr-timeline .kr-period")`)
	t.Logf("the original's strip at the end: %q; the copy's: none", states)
	r.noErrors("the copy")
}

// unvetted fails unless the page shows the basis's unvetted sentence.
func (e *env) unvetted(where string) {
	e.t.Helper()
	var text string
	e.js(`document.getElementById("main").innerText`, &text)
	if !strings.Contains(text, yamlx.UnvettedNote) {
		e.t.Errorf("%s: no unvetted sentence", where)
	}
}

// walkStamps checks that every run folder (run_manifest.yaml,
// run_inputs.csv, run_log.txt) and every close folder (period.yaml,
// run_log.txt) under model carries stamp, and that there are some of each.
func walkStamps(t *testing.T, model, stamp string) {
	t.Helper()
	runs, closes := 0, 0
	read := func(p string) string {
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Errorf("%s: %v", p, err)
		}
		return string(raw)
	}
	firstLine := func(p string) string {
		line, _, _ := strings.Cut(read(p), "\n")
		return line
	}
	filepath.WalkDir(model, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(model, p)
		folder := filepath.Dir(p)
		switch d.Name() {
		case "run_manifest.yaml":
			runs++
			text := read(p)
			if !strings.Contains(text, "\nprogram: "+stamp+"\n") || !strings.Contains(text, "\nstarted: ") || !strings.Contains(text, "\nfinished: ") {
				t.Errorf("%s: no program %q, started and finished:\n%.300s", rel, stamp, text)
			}
			if !strings.Contains(read(filepath.Join(folder, "run_inputs.csv")), "program,"+stamp+",") {
				t.Errorf("%s: run_inputs.csv has no program row %q", rel, stamp)
			}
			if l := firstLine(filepath.Join(folder, "run_log.txt")); !strings.HasPrefix(l, stamp+", started ") {
				t.Errorf("%s: the log's first line %q", rel, l)
			}
		case "period.yaml":
			closes++
			if text := read(p); !strings.Contains(text, "\nengine: "+stamp+"\n") {
				t.Errorf("%s: no engine %q:\n%s", rel, stamp, text)
			}
			if l := firstLine(filepath.Join(folder, "run_log.txt")); !strings.HasPrefix(l, stamp+", started ") {
				t.Errorf("%s: the close's log's first line %q", rel, l)
			}
		}
		return nil
	})
	if runs == 0 || closes < 2 {
		t.Errorf("the walk's folders: %d runs, %d closes", runs, closes)
	}
	t.Logf("the stamp %q in %d run folders and %d close folders", stamp, runs, closes)
}
