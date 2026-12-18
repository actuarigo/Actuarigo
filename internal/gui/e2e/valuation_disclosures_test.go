//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// menuLabels are the entries' labels of the dropdown sel, opened and
// closed again.
func (e *env) menuLabels(sel string) []string {
	e.t.Helper()
	e.js(`(document.querySelectorAll(".kmenu").forEach(m => m.remove()), true)`, nil)
	e.clickSel(sel)
	e.wait(`!!document.querySelector(".kmenu")`)
	var got []string
	e.js(`[...document.querySelectorAll(".kmenu button[data-value] .kml")].map(x => x.textContent.trim())`, &got)
	e.js(`(document.querySelectorAll(".kmenu").forEach(m => m.remove()), true)`, nil)
	return got
}

// The mixed fixture with a block empty_b whose one product is out of
// scope, one close run: the For chooser on Results and on Disclosures
// lists only the blocks the close measured, as Cohorts' Show does (walk
// 9); on Disclosures the margin table's sentence is the quiet line under
// the table, not in its Total line (walk 25), and the risk adjustment
// table names "paragraph 81" (walk 20).
func TestValuationDisclosuresCoveredBlocks(t *testing.T) {
	e := newModelEnvWithTimeout(t, valuationSweepBrowserLifetime, "e2e_run.yaml", usWalkRun("ifrs17"), func(td string) {
		dir := filepath.Join(td, "reporting", "ifrs17")
		edit := func(rel, from, to string) {
			file := filepath.Join(dir, rel)
			raw, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			next := strings.Replace(string(raw), from, to, 1)
			if next == string(raw) {
				t.Fatalf("the fixture's %s changed", rel)
			}
			if err := os.WriteFile(file, []byte(next), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		edit("blocks.yaml", "lines: [term_coins]}\n", "lines: [term_coins]}\n  - {name: empty_b, entity: ifrs_co, fungibility: pooled, lines: [wl_x]}\n")
		edit("projection.yaml", "  - name: term_coins\n", "  - name: wl_x\n    product: whole_life\n    inforce: inforce/wl.csv\n    inforce_layout: inforce/life_layout.yaml\n    assumptions: assumptions/wl.yaml\n  - name: term_coins\n")
		edit("valuations/ifrs17.yaml", "  lines:\n", "  lines:\n    wl_x: {in_scope: false}\n")
	})
	e.open("/home")
	e.wait(`!!document.getElementById("home-new-valuation")`)
	e.ifrs17Close("2026-01-31")
	e.ifrs17Run()

	// Results' For: the entity, its measured blocks, the treaty; no empty_b.
	if got := e.menuLabels("#results-for"); slices.Contains(got, "empty_b") || !slices.Contains(got, "general") || !slices.Contains(got, "coins_term_50") {
		t.Errorf("Results' For: %v", got)
	}
	// Cohorts' Show leaves it out too.
	e.openAnswered("/valuation/ifrs17/cohorts")
	e.waitAnswered(`!!document.querySelector("#valuation-cohorts [data-cohorts] tr[data-name]")`)
	if got := e.menuLabels("#cohorts-block"); slices.Contains(got, "empty_b") || !slices.Contains(got, "general") {
		t.Errorf("Cohorts' Show: %v", got)
	}
	// Disclosures' For: the same blocks as Results'.
	e.openAnswered("/valuation/ifrs17/disclosures")
	e.waitAnswered(`document.querySelector("#valuation-disclosures")?.dataset.for === "entity=ifrs_co"`)
	if got := e.menuLabels("#disclosures-for"); slices.Contains(got, "empty_b") || !slices.Contains(got, "general") || !slices.Contains(got, "coins_term_50") {
		t.Errorf("Disclosures' For: %v", got)
	}

	// The margin table: its sentence under the table, none in the Total line.
	const sentence = "by each band's share of the cohort's discounted future coverage units"
	var margin struct{ Total, Line string }
	e.js(`(() => { const t = document.querySelector('[data-results-table="disclosure-2"]');
		const l = document.querySelector('[data-results-line="disclosure-2"]');
		const tot = t ? [...t.querySelectorAll("tr")].find(r => r.dataset.line === "total") : null;
		return {Total: tot ? tot.textContent : "", Line: l ? l.textContent : ""}; })()`, &margin)
	if !strings.Contains(margin.Line, sentence) || strings.Contains(margin.Total, sentence) || margin.Total == "" {
		t.Errorf("the margin table: Total line %q, the line under it %q", margin.Total, margin.Line)
	}
	// The risk adjustment table: "paragraph 81".
	var ra string
	e.js(`document.querySelector('[data-results-table="disclosure-3"]')?.textContent || ""`, &ra)
	if !strings.Contains(ra, "insurance finance part (paragraph 81) is not offered") {
		t.Errorf("the risk adjustment table: %.400s", ra)
	}
	e.ruleCheck("Disclosures")
	e.noErrors("Disclosures")
}
