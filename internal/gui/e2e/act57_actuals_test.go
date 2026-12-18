//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ACT-5/7 group D on the mixed IFRS 17 fixture with spia out of scope:
// Save a template… into a folder with a long path keeps the row's label
// readable, its line beneath the row (walk 22); an actuals file with a
// comment line, a row for spia, a cohort column naming a cohort that is
// not one of the close: the table has a Cohort column, one line per
// product with no heading over a block of one (walk 24, walk 12), and one
// quiet line beneath says spia's row is not used (walk 11); after the
// run, the same line also names the unknown cohort by its line in the file
// (walk 12, owner decision 13).
func TestACT57Actuals(t *testing.T) {
	e := newModelEnv(t, "e2e_run.yaml", "projection: reporting/ifrs17/projection.yaml\nnonforfeiture: none\nfinancials: none\nout: out\n", func(td string) {
		file := filepath.Join(td, "reporting", "ifrs17", "valuations", "ifrs17.yaml")
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(strings.TrimRight(string(raw), "\n")+"\n    spia: {in_scope: false}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	})
	dir := filepath.Join(e.td, "reporting", "ifrs17")

	// Save a template… into a folder with a long path.
	e.open("/valuation/ifrs17/actuals")
	e.wait(`!!document.querySelector('[data-save-file="text:actuals_template"]')`)
	out := filepath.Join(filepath.Dir(e.td), "a_folder_with_a_long_name_for_the_saved_template", "and_another_folder_inside_it_with_a_long_name_too")
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	var before float64
	e.js(`document.querySelector("[data-saved-file]").closest(".formula").getBoundingClientRect().height`, &before)
	if before != 0 {
		t.Errorf("the saved line takes room before any save: %v", before)
	}
	e.clickSel(`[data-save-file="text:actuals_template"]`)
	e.wait(`!!document.querySelector("dialog [data-pick-name]")`)
	e.pickFolder(out)
	e.wait(`(document.querySelector("[data-saved-file]") || {}).textContent?.includes("Saved actuals_2026-01-31.csv")`)
	var layout struct {
		LabelWidth, LabelHeight float64
		SavedInRow, Visible     bool
	}
	e.js(`(() => { const b = document.querySelector('[data-save-file="text:actuals_template"]'); const row = b.closest(".row"); const lbl = row.querySelector(".lbl");
		const said = document.querySelector("[data-saved-file]"); const r = lbl.getBoundingClientRect();
		return { LabelWidth: r.width, LabelHeight: r.height, SavedInRow: row.contains(said), Visible: !said.closest("[hidden]") && said.getBoundingClientRect().height > 0 }; })()`, &layout)
	if layout.LabelWidth < 250 || layout.LabelHeight > 60 || layout.SavedInRow || !layout.Visible {
		t.Errorf("the template row after the save: %+v", layout)
	}
	e.vpShot("act57_template_saved")
	e.noErrors("the template saved")

	// An actuals file: a comment line, spia's row, a cohort not of the close.
	actuals := filepath.Join(dir, "actuals_act57.csv")
	body := "# Actuals for the quarter.\nline,cohort,item,amount\nterm,,premiums,1000\nwl,,premiums,2000\nwl,Whole life 2031,claims,70\nspia,,premiums,500000\nterm_coins,,premiums,400\n"
	if err := os.WriteFile(actuals, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	e.clickSel(`[data-file-row="close:actuals"]`)
	e.wait(`!!document.querySelector('[data-menu="file"] button[data-value=pick]')`)
	e.clickSel(`[data-menu="file"] button[data-value=pick]`)
	e.pickPath(actuals)
	e.wait(`document.querySelector('[data-file-row="close:actuals"]').textContent.includes("actuals_act57.csv")`)
	e.save()
	e.wait(`document.getElementById("unsaved").classList.contains("hidden") && !!document.querySelector("[data-amounts]")`)
	var table struct {
		Head  []string
		Lines [][]string
		Foot  string
	}
	readTable := func() {
		e.js(`(() => { const t = document.querySelector("[data-amounts]"); const f = document.querySelector("[data-amounts-foot]");
			return { Head: [...t.querySelectorAll("thead th")].map((x) => x.textContent),
				Lines: [...t.querySelectorAll("tbody tr")].map((r) => [...r.children].map((c) => c.textContent)),
				Foot: f ? f.textContent : "" }; })()`, &table)
	}
	readTable()
	if len(table.Head) < 3 || table.Head[1] != "Product" || table.Head[2] != "Cohort" {
		t.Errorf("the cohort column: %q", table.Head)
	}
	var said []string
	for _, l := range table.Lines {
		if len(l) == 1 {
			said = append(said, l[0])
		} else {
			said = append(said, l[1]+"/"+l[2])
		}
	}
	// term_coins (block deal_t, one line) first with no heading; general
	// (term, wl as a whole, wl's cohort) under its heading; spia not shown.
	if strings.Join(said, "|") != "term_coins/|general|term/|wl/|wl/Whole life 2031" {
		t.Errorf("the lines: %q", said)
	}
	const notUsed = "The row for spia is not used: spia is not valued under IFRS 17."
	if table.Foot != notUsed {
		t.Errorf("the line beneath before the run: %q", table.Foot)
	}
	var red int
	e.js(`document.querySelectorAll("[data-file-error], .errtext:not(:empty)").length`, &red)
	if red != 0 {
		t.Errorf("%d red lines on Actuals", red)
	}
	e.vpShot("act57_actuals_saved")
	e.noErrors("Actuals, the file saved")

	// The run: the line beneath now names the unknown cohort by its line.
	if log, failed := ip2cRun(e); failed != "" || !strings.Contains(log, "Actuals: cohort Whole life 2031 of product wl (line 5) is not a cohort of this close") {
		t.Errorf("the run (%s):\n%s", failed, log)
	}
	e.open("/valuation/ifrs17/actuals")
	e.wait(`!!document.querySelector("[data-amounts-foot]") && document.querySelector("[data-amounts-foot]").textContent.includes("Cohort ")`)
	readTable()
	if want := notUsed + " Cohort Whole life 2031 of wl (line 5) is not a cohort of this close; its amounts are kept against wl as a whole."; table.Foot != want {
		t.Errorf("the line beneath after the run: %q, want %q", table.Foot, want)
	}
	e.vpShot("act57_actuals_after_run")
	e.noErrors("Actuals after the run")
}
