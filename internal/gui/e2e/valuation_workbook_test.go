//go:build e2e

package e2e

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/internal/xlsx"
	"github.com/actuarigo/actuarigo/reporting/period"
)

// workbookButtons are the ids of the foot's workbook buttons that are drawn.
const workbookButtons = `[...document.querySelectorAll("#results-open-workbook, #results-show-workbook")].map((b) => b.id + "=" + b.textContent).join(" ")`

// VX3 on the EBS fixture: before a close has run, Results has no workbook
// buttons; once it has, Results and the Analysis of change offer Open in
// Excel and Show in folder, and Open in Excel asks the server to open the
// close's workbook (the stub opener records it).
func TestValuationWorkbookButtons(t *testing.T) {
	e := newReportingFixtureEnv(t, "ebs")
	f, _ := signOffFolder(t, e)
	e.open("/valuation/ebs/results")
	e.wait(`!!document.getElementById("valuation-run")`)
	var none string
	e.js(workbookButtons, &none)
	if none != "" {
		t.Errorf("workbook buttons before a run: %q", none)
	}
	e.clickSel("#valuation-run")
	e.waitRun(`!!document.getElementById("results-open-workbook")`)
	e.afterRun(`!!document.getElementById("results-show-workbook")`)
	want := "results-open-workbook=Open in Excel results-show-workbook=Show in folder"
	e.wait(workbookButtons + ` === "` + want + `"`)
	e.vpShot("vx3_workbook_buttons")
	e.clickSel("#results-open-workbook")
	p, err := f.Get("2026-01-31")
	if err != nil {
		t.Fatal(err)
	}
	path, _ := filepath.EvalSymlinks(p.WorkbookPath())
	select {
	case got := <-e.opened:
		if filepath.Base(got) != period.WorkbookName("ebs", "2026-01-31") || (path != "" && got != path) {
			t.Errorf("opened %s, want %s", got, path)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Open in Excel did not ask the server to open the workbook")
	}
	e.open("/valuation/ebs/change")
	e.wait(workbookButtons + ` === "` + want + `"`)
	e.noErrors("valuation workbook")
}

// The results workbook of an IFRS 17 close (walk 3, audit 17): the close
// run from Results, Open in Excel opens its workbook, whose Results,
// Cohorts and disclosure tabs of amounts each carry the line that rows
// and totals are rounded separately; the risk adjustment's tab, all
// words, does not.
func TestValuationWorkbookRoundedLine(t *testing.T) {
	e := newModelEnvWithTimeout(t, valuationSweepBrowserLifetime, "e2e_run.yaml", usWalkRun("ifrs17"), nil)
	e.open("/home")
	e.wait(`!!document.getElementById("home-new-valuation")`)
	e.ifrs17Close("2026-01-31")
	e.ifrs17Run()
	e.wait(`!!document.getElementById("results-open-workbook")`)
	e.clickSel("#results-open-workbook")
	var path string
	select {
	case path = <-e.opened:
	case <-time.After(10 * time.Second):
		t.Fatal("Open in Excel did not ask the server to open the workbook")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	c, err := xlsx.ReadContents(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}
	const rounded = "Rows and totals are rounded separately, so the rows may not add to the total to the cent."
	on := map[string]bool{}
	for _, sh := range c.Sheets {
		on[sh.Name] = slices.ContainsFunc(sh.Cells, func(x xlsx.CellContents) bool { return x.Text == rounded })
	}
	for _, name := range []string{"Result of the period", "Roll-forward", "Cohorts", "Disc - Reconciliation", "Disc - Revenue", "Disc - New contracts", "Disc - CSM recognition"} {
		if !on[name] {
			t.Errorf("%s: no rounded line (tabs %v)", name, on)
		}
	}
	if on["Disc - Risk adjustment"] || on["Cover"] {
		t.Errorf("a rounded line on a tab of words: %v", on)
	}
	e.noErrors("IFRS 17 workbook")
}
