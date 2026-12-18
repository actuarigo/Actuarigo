//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A list of items on the kit (SPEC_V0b, UI01_4c: the riders): Add asks the
// kind first and opens the new item's page; Duplicate (the ⋯ menu) keeps
// every value under a new name; Remove asks first; a key the item's page
// does not draw is listed under "Also set in the file".

// ridersProjection is the e2e projection with a preneed line on a basis
// with riders: ADB, and WP holding a key of another kind (benefit_basis is
// a claim cost's; WP here is a term rider).
const ridersProjection = `valuation_date: 2026-01-31
horizon_years: 50
time_step: monthly
lines_of_business:
  - {name: rid, product: preneed, inforce: modelpoints.csv, inforce_layout: inforce/actuarigo_standard.yaml, assumptions: liability_assumptions_v0b_riders.yaml}
`

const ridersBlock = `
riders:
  - name: ADB
    kind: accidental_death
    claim_rate: {table: riders/adb_q.csv}
    premium_per_1000: {table: riders/adb_prem_per_1000.csv}
    to_age: 70
  - name: WP
    kind: term
    premium_per_1000: {table: riders/term_prem_per_1000.csv}
    benefit_basis: annual_premium
    to_age: 65
`

func TestListItemEditor(t *testing.T) {
	e := newEnvWith(t, ridersProjection)
	base, err := os.ReadFile(filepath.Join(e.td, "liability_assumptions.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(base), "\nriders:") {
		t.Fatal("the preneed fixture already has riders")
	}
	if err := os.WriteFile(filepath.Join(e.td, "liability_assumptions_v0b_riders.yaml"), append(base, ridersBlock...), 0o644); err != nil {
		t.Fatal(err)
	}
	e.open("/product/rid/riders")
	rows := func() []string {
		var out []string
		e.js(`[...document.querySelectorAll("[data-list='riders'] a.row")].map((r) => r.dataset.item)`, &out)
		return out
	}
	e.wait(`!!document.querySelector("[data-list='riders'] a.row[data-item='WP']")`)
	if got := rows(); strings.Join(got, ",") != "ADB,WP" {
		t.Errorf("rows %v", got)
	}
	// WP's page: its kind's rows, the other kind's key under Also set.
	e.js(`(() => { document.querySelector("[data-list='riders'] a.row[data-item='WP']").click(); return true; })()`, nil)
	e.wait(`!!document.querySelector(".krider[data-rider='WP']")`)
	var wp struct{ Kind, Also, AlsoText string }
	e.js(`(() => { const a = document.querySelector(".krider [data-also]"); return { Kind: document.querySelector(".krider [data-row='kind'] select").value, Also: a ? a.dataset.also : "", AlsoText: a ? a.textContent : "" }; })()`, &wp)
	if wp.Kind != "term" {
		t.Errorf("WP's kind %q", wp.Kind)
	}
	if wp.Also != "benefit_basis" || !strings.Contains(wp.AlsoText, "Also set in the file") || !strings.Contains(wp.AlsoText, "Annual premium") || strings.Contains(wp.AlsoText, "benefit_basis") {
		t.Errorf("Also set in the file: %+v", wp)
	}
	// Duplicate, from the ⋯ menu: the copy after it, opened.
	e.clickSel("[data-page-more]")
	e.wait(`!!document.querySelector(".kmenu[data-menu=page-more]")`)
	e.js(`(() => { [...document.querySelectorAll(".kmenu[data-menu=page-more] button")].find((b) => b.textContent === "Duplicate").click(); return true; })()`, nil)
	e.wait(`!!document.querySelector(".krider[data-rider='WP_COPY'][data-kind='term']")`)
	e.toSection("riders")
	if got := rows(); strings.Join(got, ",") != "ADB,WP,WP_COPY" {
		t.Errorf("after Duplicate %v", got)
	}
	// Remove asks first.
	e.js(`(() => { document.querySelector("[data-list='riders'] a.row[data-item='WP_COPY']").click(); return true; })()`, nil)
	e.wait(`!!document.querySelector(".krider[data-rider='WP_COPY']")`)
	e.clickSel("[data-page-more]")
	e.wait(`!!document.querySelector(".kmenu[data-menu=page-more]")`)
	e.js(`(() => { [...document.querySelectorAll(".kmenu[data-menu=page-more] button")].find((b) => b.textContent === "Remove rider").click(); return true; })()`, nil)
	e.wait(`!!document.querySelector("dialog")`)
	e.click("dialog", "Remove")
	e.wait(`/\/riders$/.test(location.hash) && !document.querySelector("[data-list='riders'] a.row[data-item='WP_COPY']")`)
	// Add: Cancel adds nothing; the kinds, each with its line; Term opens
	// a term rider's page.
	e.clickSel("[data-list='riders'] .addrow")
	e.wait(`!!document.querySelector("dialog .kind-opt")`)
	e.click("dialog", "Cancel")
	if got := rows(); strings.Join(got, ",") != "ADB,WP" {
		t.Errorf("Cancel added an item: %v", got)
	}
	e.clickSel("[data-list='riders'] .addrow")
	e.wait(`!!document.querySelector("dialog .kind-opt")`)
	var kinds, lines []string
	e.js(`[...document.querySelectorAll("dialog .kind-opt .kind-name")].map((x) => x.textContent)`, &kinds)
	e.js(`[...document.querySelectorAll("dialog .kind-opt .kind-desc")].map((x) => x.textContent)`, &lines)
	if strings.Join(kinds, "|") != "Accidental death|Term|Claim cost|Accelerated critical illness" || len(lines) != 4 || lines[0] == "" {
		t.Errorf("the kind dialog: %v %v", kinds, lines)
	}
	// Each kind its own row, its line under its name, no sentence above
	// them (UI04).
	var laid bool
	e.js(`(() => { const o = [...document.querySelectorAll("dialog .kind-opt")].map(l => [l.getBoundingClientRect(), l.querySelector(".kind-name").getBoundingClientRect(), l.querySelector(".kind-desc").getBoundingClientRect()]);
		return o.every(([r, n, d], i) => d.top >= n.bottom - 1 && (i === 0 || r.top >= o[i - 1][0].bottom - 1)) && !document.querySelector("dialog .kind-pick p"); })()`, &laid)
	if !laid {
		t.Error("the kind dialog's kinds are not one row each, name over line")
	}
	e.js(`(() => { document.querySelector("dialog .kind-opt[data-kind='term'] input").click(); return true; })()`, nil)
	e.click("dialog", "Add")
	e.wait(`!!document.querySelector(".krider[data-rider='TERM'][data-kind='term'] [data-row='life']")`)
	e.noErrors("list item editor")
}
