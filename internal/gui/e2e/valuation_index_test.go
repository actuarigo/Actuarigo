//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"

	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/reporting/period"
)

// indexRow is the Index scenarios row of a valuation's Scenarios and rates
// page as the page shows it: the closed field's words and value, its look
// (purple once chosen, the placeholder's muted look while blank), the line
// under its label and the entries of its menu.
type indexRow struct {
	Value, Text, Small string
	Linked, Blank      bool
	Options            []string
}

// indexField is the row's field: the app's dropdown (kit.js menuField).
const indexField = `document.querySelector('[data-choice-menu="close:index_scenarios"] button.ddmenu')`

func (e *env) indexRow() indexRow {
	e.t.Helper()
	var r indexRow
	e.js(`(() => { const f = `+indexField+`; const row = f.closest("[data-choice-menu]");
		return {Value: f.dataset.value || "", Text: f.textContent, Small: (row.querySelector(".lbl small") || {}).textContent || "",
			Linked: f.classList.contains("set"), Blank: f.classList.contains("blank"), Options: []}; })()`, &r)
	e.js(`(document.querySelectorAll(".kmenu").forEach((m) => m.remove()), true)`, nil)
	e.clickSel(`[data-choice-menu="close:index_scenarios"] button.ddmenu`)
	e.wait(`!!document.querySelector(".kmenu")`)
	e.js(`[...document.querySelectorAll(".kmenu button[data-value]")].map((b) => b.querySelector(".kml").textContent)`, &r.Options)
	e.js(`(document.querySelectorAll(".kmenu").forEach((m) => m.remove()), true)`, nil)
	return r
}

// indexPick chooses the menu's entry labeled label.
func (e *env) indexPick(label string) {
	e.t.Helper()
	e.js(`(document.querySelectorAll(".kmenu").forEach((m) => m.remove()), true)`, nil)
	e.clickSel(`[data-choice-menu="close:index_scenarios"] button.ddmenu`)
	pick := `[...document.querySelectorAll(".kmenu button[data-value]")].find((b) => b.querySelector(".kml").textContent === ` + jsString(label) + `)`
	e.wait(`!!` + pick)
	e.act(`(() => { ` + pick + `.click(); return true; })()`)
}

// indexShot saves the page at twice its pixels into INDEX_SHOTS, when set.
func (e *env) indexShot(name string) {
	dir := os.Getenv("INDEX_SHOTS")
	if dir == "" {
		return
	}
	e.js(`(() => { document.activeElement && document.activeElement.blur(); document.querySelectorAll(".toasts, .toast").forEach((t) => t.remove());
		document.querySelector('[data-choice-menu="close:index_scenarios"]').scrollIntoView({block: "center"}); return true; })()`, nil)
	var buf []byte
	if err := chromedp.Run(e.ctx, chromedp.EmulateViewport(1400, 1000, chromedp.EmulateScale(2)), chromedp.Sleep(200_000_000), chromedp.CaptureScreenshot(&buf)); err == nil {
		os.MkdirAll(dir, 0o755)
		os.WriteFile(filepath.Join(dir, name+".png"), buf, 0o644)
	}
}

// indexSaved is the index scenario set the valuation's file names for its
// 2026-01-31 close, as the command line's close reads it
// (compile.ValuationIndex).
func indexSaved(t *testing.T, model, valuation string) string {
	t.Helper()
	set, err := compile.ModelSettings(model)
	if err != nil {
		t.Fatal(err)
	}
	setup, err := period.LoadValuation(set, valuation)
	if err != nil {
		t.Fatal(err)
	}
	return compile.ValuationIndex(setup, "2026-01-31").File
}

// TestValuationIndexRow: every basis's Scenarios and rates page has the
// Index scenarios row (owner, 2026-12-13), the app's dropdown: blank, the
// closed field says "Flat index, 0% returns" whole in the placeholder's
// muted look, with its help under the label; its menu lists the blank and
// the index scenario sets under Economics, each by its name, paths and
// indices; chosen, the field is purple and reads the set's name, and the
// line under the label is the set's words. The choice
// saves into the close's entry, reopens as chosen and clears; the command
// line's close reads what the page saved. On US statutory the row says
// VM-20's prescribed sets keep their own index paths.
func TestValuationIndexRow(t *testing.T) {
	e := newModelEnv(t, "e2e_run.yaml", "projection: reporting/index_scenarios/projection.yaml\nnonforfeiture: none\nfinancials: none\nout: out\n", nil)
	dir := filepath.Join(e.td, "reporting", "index_scenarios")
	model := filepath.Join(dir, "projection.yaml")
	e.open("/home")
	e.wait(`!!document.getElementById("home-new-valuation")`)
	for _, basis := range []string{"ifrs17", "ebs", "us_stat"} {
		e.valuationClose(basis, "2026-01-31")
		open := func() {
			e.open("/valuation/" + basis + "/scenarios")
			e.wait(`!!` + indexField)
		}
		open()
		r := e.indexRow()
		if r.Value != "" || r.Text != "Flat index, 0% returns" || !r.Blank || r.Linked || r.Options[0] != "Flat index, 0% returns" ||
			r.Small != "The index paths this valuation's indexed products credit from. Blank: a flat index, 0% returns." {
			t.Errorf("%s: the blank row %+v", basis, r)
		}
		if !slicesHas(r.Options, "index_up · 1 path · SP500, NDX") || !slicesHas(r.Options, "index_three · 3 paths · SP500, NDX") || !slicesHas(r.Options, "index_sp_only · 1 path · SP500") {
			t.Errorf("%s: the choices %v", basis, r.Options)
		}
		var note string
		e.js(`(() => { const row = document.querySelector('[data-choice-menu="close:index_scenarios"]'); const n = row.nextElementSibling; return n && n.classList.contains("formula") ? n.textContent : ""; })()`, &note)
		if want := map[string]string{"us_stat": "VM-20's prescribed scenario sets credit from their own index paths."}[basis]; note != want {
			t.Errorf("%s: the line beneath the row %q, want %q", basis, note, want)
		}
		e.indexShot(basis + "_index_blank")
		e.indexPick("index_up · 1 path · SP500, NDX")
		e.wait(indexField + `.classList.contains("set")`)
		if r := e.indexRow(); r.Text != "index_up" || r.Small != "index_up · 1 path · SP500, NDX" || r.Blank {
			t.Errorf("%s: chosen, the row %+v", basis, r)
		}
		e.save()
		e.wait(`document.getElementById("unsaved").classList.contains("hidden")`)
		if got := indexSaved(t, model, basis); got != filepath.Join(dir, "index_up.yaml") {
			t.Errorf("%s: the close reads %q", basis, got)
		}
		open()
		if r := e.indexRow(); !r.Linked || r.Text != "index_up" || r.Small != "index_up · 1 path · SP500, NDX" || !strings.HasSuffix(r.Value, "index_up.yaml") {
			t.Errorf("%s: reopened, the row %+v", basis, r)
		}
		e.indexShot(basis + "_index_chosen")
		e.indexPick("Flat index, 0% returns")
		e.wait(indexField + `.classList.contains("blank")`)
		e.save()
		e.wait(`document.getElementById("unsaved").classList.contains("hidden")`)
		if got := indexSaved(t, model, basis); got != "" {
			t.Errorf("%s: cleared, the close reads %q", basis, got)
		}
		if raw, _ := os.ReadFile(filepath.Join(dir, "valuations", basis+".yaml")); strings.Contains(string(raw), "index_scenarios") {
			t.Errorf("%s: cleared, the file still names a set:\n%s", basis, raw)
		}
		e.noErrors(basis + " Scenarios and rates")
	}
}

// TestValuationIndexMissingSaid: on every basis, a set chosen without an
// index a strategy credits from (index_sp_only has no NDX) is said once
// in the run's log and on Results: under This run, or US statutory's page
// note (owner, 2026-12-13).
func TestValuationIndexMissingSaid(t *testing.T) {
	e := newModelEnv(t, "e2e_run.yaml", "projection: reporting/index_scenarios/projection.yaml\nnonforfeiture: none\nfinancials: none\nout: out\n", func(td string) {
		for _, basis := range []string{"ifrs17", "ebs", "us_stat"} {
			p := filepath.Join(td, "reporting", "index_scenarios", "valuations", basis+".yaml")
			raw, err := os.ReadFile(p)
			if err != nil {
				t.Fatal(err)
			}
			s := string(raw)
			if strings.Contains(s, "at_close:") {
				s = strings.Replace(s, "  2026-01-31: {", "  2026-01-31: {index_scenarios: ../index_sp_only.yaml, ", 1)
			} else {
				s += "at_close:\n  2026-01-31: {index_scenarios: ../index_sp_only.yaml}\n"
			}
			if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	})
	want := compile.IndexMissingText("index_sp_only", []string{"NDX"})
	e.open("/home")
	e.wait(`!!document.getElementById("home-new-valuation")`)
	for _, basis := range []string{"ifrs17", "ebs", "us_stat"} {
		e.valuationClose(basis, "2026-01-31")
		e.open("/valuation/" + basis + "/results")
		e.wait(`!!document.getElementById("valuation-run") && !document.getElementById("valuation-run").disabled`)
		var previous int
		e.js(`Number(document.getElementById("runpanel-bar")?.dataset.seq || "0")`, &previous)
		e.clickSel("#valuation-run")
		e.waitRun(`Number(document.getElementById("runpanel-bar")?.dataset.seq) > ` + strconv.Itoa(previous) + ` && !!document.querySelector('#runpanel [data-state="done"]')`)
		e.clickSel("#runpanel-toggle")
		e.wait(`!!document.getElementById("runpanel-log")`)
		var logText string
		e.js(`document.getElementById("runpanel-log").textContent`, &logText)
		if n := strings.Count(logText, want); n != 1 {
			t.Errorf("%s: the run's log says it %d times, want once:\n%s", basis, n, logText)
		}
		// This run on Results; US statutory's Results say the close's
		// information in the page's one note instead.
		where := `document.getElementById("results-this-run")`
		if basis == "us_stat" {
			where = `document.getElementById("valuation-page")`
		}
		e.open("/valuation/" + basis + "/results")
		e.wait(`!!` + where + ` && !!document.getElementById("valuation-run")`)
		var thisRun string
		e.js(where+`.textContent`, &thisRun)
		if n := strings.Count(thisRun, want); n != 1 {
			t.Errorf("%s: Results say it %d times, want once: %q", basis, n, thisRun)
		}
		e.clickSel("#runpanel-toggle")
	}
}

func slicesHas(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

// valuationClose makes the valuation's close of date (POST
// /api/valuation/close).
func (e *env) valuationClose(name, date string) {
	e.t.Helper()
	var made string
	e.js(`(async () => { const t = new URLSearchParams(location.search).get("t") || "";
		const r = await fetch("/api/valuation/close?name=`+name+`", {method: "POST", headers: {"X-Token": t, "Content-Type": "application/json"}, body: JSON.stringify({date: "`+date+`"})});
		return r.ok ? "" : await r.text(); })()`, &made)
	if made != "" {
		e.t.Fatalf("the %s close of %s: %s", name, date, made)
	}
}
