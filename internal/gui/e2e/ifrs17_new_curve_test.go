//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// Walk 17 and 18 on the two-entity IFRS 17 model with its valuations
// removed: New valuation says the chosen basis's unvetted sentence (EBS
// as it opens, IFRS 17's with its own sentence once picked) and, with no
// name typed, the toast names the valuation as its pages do ("Added IFRS
// 17", never IFRS_17); on Scenarios and rates, Table… › New table… for
// the current discount curve opens with its rows by tenor and For "IFRS
// 17", and once saved its Used by names the valuation, the close by its
// date and the row in the page's words.
func TestIFRS17NewValuationAndCurveTable(t *testing.T) {
	e := newModelEnv(t, "e2e_run.yaml", "projection: "+ifrs17TwoDir+"/projection.yaml\nnonforfeiture: none\nfinancials: none\nout: out\n", func(td string) {
		dir := filepath.Join(td, ifrs17TwoDir)
		base := filepath.Join(td, "reporting/ifrs17")
		for _, rel := range []string{"assumptions/term.yaml", "assumptions/wl.yaml", "assumptions/spia.yaml", "inforce/life_layout.yaml", "inforce/spia_layout.yaml",
			"reinsurance/coins_50.yaml"} {
			copyInto(t, filepath.Join(base, rel), filepath.Join(dir, rel))
		}
		proj := strings.Replace(ifrs17TwoProjection, "valuations:\n  - {name: dec_ifrs17, file: valuations/dec.yaml}\n  - {name: mar_ifrs17, file: valuations/mar.yaml}\n", "", 1)
		if proj == ifrs17TwoProjection {
			t.Fatal("the two-entity model's file changed")
		}
		if err := os.WriteFile(filepath.Join(dir, "projection.yaml"), []byte(proj), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.RemoveAll(filepath.Join(dir, "valuations")); err != nil {
			t.Fatal(err)
		}
	})

	// New valuation: the basis's unvetted sentence, the one quiet line.
	e.open("/home")
	e.wait(`!!document.getElementById("home-new-valuation")`)
	e.clickSel("#home-new-valuation")
	e.wait(`!!document.querySelector('dialog[aria-label="New valuation"] #new-valuation-name')`)
	note := func() string {
		var s string
		e.js(`(() => { const n = document.getElementById("new-valuation-note"); return n && !n.hidden ? n.textContent : ""; })()`, &s)
		return s
	}
	if got := note(); got != yamlx.UnvettedNote {
		t.Errorf("the dialog's note on Bermuda EBS %q", got)
	}
	e.pick(`dialog[aria-label="New valuation"]`, "IFRS 17")
	e.wait(`document.getElementById("new-valuation-name").placeholder === "IFRS 17"`)
	if got, want := note(), yamlx.UnvettedNote+" These are not IFRS 17 financial statements."; got != want {
		t.Errorf("the dialog's note on IFRS 17 %q, want %q", got, want)
	}
	e.ruleCheck("New valuation on IFRS 17")
	e.typeIn("#new-valuation-date", "2026-03-31")
	e.click("dialog", "Create")
	e.wait(`location.hash.startsWith("#/valuation/IFRS_17/") && !!document.querySelector("#valuation-page")`)
	var toasts []string
	e.js(`[...document.querySelectorAll(".toast")].map((x) => x.textContent)`, &toasts)
	if len(toasts) == 0 || toasts[len(toasts)-1] != "Added IFRS 17" {
		t.Errorf("the toast after Create %q", toasts)
	}
	e.noErrors("New valuation")

	// Scenarios and rates › the current discount curve › New table….
	e.open("/valuation/IFRS_17/scenarios")
	e.wait(`!!document.querySelector('[data-row="setting:current_curve"] input')`)
	e.openMenu(`[data-row="setting:current_curve"]`)
	e.clickSel(".kmenu button[data-value=drawer]")
	e.wait(`!!document.querySelector(".kbrowser [data-browser-new]")`)
	e.clickSel(".kbrowser [data-browser-new]")
	e.wait(`location.hash === "#/valuation/IFRS_17/scenarios/table:current_curve?new=1" && !!document.querySelector("[data-table-page-of] [data-shape-rows]")`)
	var opened struct {
		Rows, For, Kind, First string
	}
	e.js(`(() => ({Rows: document.querySelector("select[data-shape-rows]").value, For: document.querySelector("[data-table-for]").value,
		Kind: document.querySelector("select[data-table-kind]").value,
		First: document.querySelector("[data-table-page-of] input[data-index-cell][data-row='0']")?.value ?? ""}))()`, &opened)
	if opened.Rows != "tenor" || opened.For != "IFRS 17" || opened.First == "" {
		t.Errorf("the new curve table as it opens: %+v", opened)
	}
	rates := [][2]string{{"1y", "0.033"}, {"5y", "0.037"}, {"10y", "0.041"}}
	for range rates[1:] {
		e.clickSel("[data-row-add]")
	}
	for i, tr := range rates {
		n := string(rune('0' + i))
		e.typeIn("[data-table-page-of] input[data-index-cell][data-row='"+n+"']", tr[0])
		e.typeIn("[data-table-page-of] input[data-row='"+n+"'][data-col='0']", tr[1])
	}
	e.save()
	e.wait(`location.hash === "#/valuation/IFRS_17/scenarios/table:current_curve" && document.getElementById("unsaved").classList.contains("hidden")`)
	// The line is kept as the wait sees it: a redraw starts it empty and fills it later.
	e.wait(`/^Used by /.test(window.usedBySeen = document.querySelector("[data-used-by]")?.textContent || "")`)
	var used string
	e.js(`window.usedBySeen`, &used)
	if used != "Used by IFRS 17 › the 2026-03-31 close › Current discount curve" {
		t.Errorf("the curve table's Used by %q", used)
	}
	csv := filepath.Join(e.td, ifrs17TwoDir, "valuations", "IFRS_17", "curves", "2026-03-31", "current_discount.csv")
	if raw, err := os.ReadFile(csv); err != nil || !strings.Contains(string(raw), "# for: IFRS 17\n") || !strings.HasSuffix(string(raw), "tenor,rate\n1y,0.033\n5y,0.037\n10y,0.041\n") {
		t.Errorf("the curve table written (%v):\n%s", err, raw)
	}
	e.noErrors("the new curve table")
}
