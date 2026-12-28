//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// bonusProjection is the e2e model with the endowment line on the
// reversionary bonus basis (cash_value_rate: {table: par/bonus_cv_years.csv})
// and its in-force file.
var bonusProjection = strings.Replace(e2eProjection,
	"inforce: modelpoints_endowment.csv, inforce_layout: inforce/actuarigo_standard.yaml, assumptions: liability_assumptions_endowment.yaml",
	"inforce: modelpoints_bonus_endowment.csv, inforce_layout: inforce/actuarigo_par.yaml, assumptions: bonus_endowment_uk.yaml", 1)

const bonusCVField = "[id='field-dividends.bonus.cash_value_rate.table']"

// bonusMenu is a source menu's entries (the menu open), checked ✓.
func (e *env) bonusMenu() []string {
	e.t.Helper()
	var out []string
	e.js(`[...document.querySelector(".kmenu .kmitems").children].map((b) => b.tagName === "HR" ? "—" : b.tagName === "BUTTON" ? b.querySelector(".kml").textContent + (b.classList.contains("on") ? "✓" : "") : "")`, &out)
	e.js(`(document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" })), true)`, nil)
	return out
}

// bonusDirect writes the bonus basis itself (no sensitivity) with its bonus
// cash value table set to table (as the base names it, "" for none), beside
// the base, and gives its path: the direct configuration a sensitivity's
// run is compared with.
func (e *env) bonusDirect(name, table string) string {
	e.t.Helper()
	base := readText(e.t, filepath.Join(e.td, "bonus_endowment_uk.yaml"))
	const line = "cash_value_rate: {table: par/bonus_cv_years.csv}"
	if !strings.Contains(base, line) {
		e.t.Fatalf("set-up: the bonus basis has no %q", line)
	}
	with := "cash_value_rate: {table: " + table + "}"
	if table == "" {
		with = "cash_value_rate: ~"
	}
	p := filepath.Join(e.td, name+".yaml")
	writeTo(e.t, p, strings.Replace(base, line, with, 1))
	return p
}

// K56 (ACT-160): the endowment sensitivity's Bonus cash value table takes
// only table files, the one contract its loader reads. Its menu offers no
// Value (here or in a Varies by… row); a rate typed in its place is said
// at the field and not taken; a table picked (named relative to the
// sensitivity's folder) saves, reopens as that table, still editable, and
// runs exactly as the same table configured directly; Reset to Base and
// Default write the base's table and none, each run against its direct
// control. The base file never changes.
func TestBonusCashValueTableSources(t *testing.T) {
	e := newEnvWith(t, bonusProjection)
	basePath := filepath.Join(e.td, "bonus_endowment_uk.yaml")
	base0 := readText(t, basePath)
	file := e.sensFile("bonuscv", "bonus_endowment_uk.yaml")
	route := sensRoute("bonuscv", "endowment", "dividends")
	e.openSens("bonuscv", "endowment", file, "dividends")
	run := func(p string) map[string][]byte { return e.resetRun("endowment", p, false) }
	baseRun := run(e.sensFile("bonuscvctl", "bonus_endowment_uk.yaml"))

	// The existing table: shown, with the menu of the supported sources.
	if got := e.bonusFieldText(); !strings.Contains(got, "bonus_cv_years.csv") {
		t.Fatalf("the base's table is not shown: %s", got)
	}
	e.clickSel(bonusCVField + " .src")
	e.wait(`!!document.querySelector(".kmenu")`)
	if got, want := e.bonusMenu(), []string{"Base✓", "—", "Default", "In-force column", "Table…", "—", "Varies by…"}; !slices.Equal(got, want) {
		t.Errorf("menu %q, want %q", got, want)
	}

	// Default's box, where typing starts a Value elsewhere: a rate typed
	// is said at the field and not taken.
	e.sensPick(bonusCVField, "default")
	e.typeIn(bonusCVField+" input:not([type=radio])", "0.04")
	e.wait(`(document.querySelector("` + bonusCVField + ` .errtext[data-num-err]")?.textContent || "").includes("not a single rate")`)
	var mode string
	e.js(`document.querySelector("`+bonusCVField+` [data-table-mode]")?.dataset.tableMode || ""`, &mode)
	if mode == "value" {
		t.Error("a typed rate turned the field to Value")
	}
	if got := readText(t, file); strings.Contains(got, "cash_value_rate") {
		t.Errorf("the file changed:\n%s", got)
	}

	// Varies by…: each row a table, its menu with no Value.
	e.bonusColdOpen(route)
	e.clickSel(bonusCVField + " .src")
	e.clickSel(".kmenu button[data-value='more:Varies by…']")
	e.wait(`!!document.querySelector(".kmenu[data-menu=varies-by] button[data-value='dim:sex']")`)
	e.clickSel(".kmenu[data-menu=varies-by] button[data-value='dim:sex']")
	e.wait(`!!document.querySelector("` + bonusCVField + ` table.rules tr:nth-child(2) .src")`)
	e.clickSel(bonusCVField + " table.rules tr:nth-child(2) .src")
	e.wait(`!!document.querySelector(".kmenu")`)
	if got := e.bonusMenu(); slices.Contains(got, "Value") || !slices.Contains(got, "Table…") {
		t.Errorf("a Varies by… row's menu %q: want tables only", got)
	}

	// Another table: saved relative to the sensitivity, reopened as it,
	// and run as the same table configured directly.
	e.bonusColdOpen(route)
	e.chooseTable(bonusCVField, filepath.Join(e.td, "par", "bonus_cv_attained.csv"))
	e.saveSens("another table")
	if got := readText(t, file); !strings.Contains(got, "table: ../par/bonus_cv_attained.csv") {
		t.Fatalf("saved:\n%s", got)
	}
	e.bonusColdOpen(route)
	if got := e.bonusFieldText(); !strings.Contains(got, "bonus_cv_attained.csv") {
		t.Errorf("reopened: %s", got)
	}
	e.clickSel(bonusCVField + " .src")
	e.wait(`!!document.querySelector(".kmenu")`)
	if got := e.bonusMenu(); !slices.Contains(got, "Table…") || slices.Contains(got, "Value") || slices.Contains(got, "Base✓") {
		t.Errorf("reopened menu %q: want the sensitivity's own table, Table… and no Value", got)
	}
	var reopened string
	e.js(`document.querySelector("`+bonusCVField+` [data-table-mode]")?.dataset.tableMode || ""`, &reopened)
	if reopened != "table" {
		t.Errorf("reopened as %q, want an editable table", reopened)
	}
	picked := run(file)
	samePreneedRun(t, "the picked table against it configured directly", picked, run(e.bonusDirect("bonus_direct_attained", "par/bonus_cv_attained.csv")))
	if len(differing(picked, baseRun)) == 0 {
		t.Error("the picked table runs as the base's: it is not read")
	}

	// Reset to Base: the key leaves the file, the base's table is read.
	e.clickSel("#reset-base")
	e.saveSens("reset to base")
	if got := readText(t, file); strings.Contains(got, "cash_value_rate") {
		t.Errorf("Reset to Base still writes the key:\n%s", got)
	}
	samePreneedRun(t, "Reset to Base against the base", run(file), baseRun)

	// Default: no bonus cash value, as configured directly.
	e.bonusColdOpen(route)
	e.sensPick(bonusCVField, "default")
	e.saveSens("default")
	samePreneedRun(t, "Default against no table configured directly", run(file), run(e.bonusDirect("bonus_direct_none", "")))

	if readText(t, basePath) != base0 {
		t.Error("the base file changed")
	}
}

// K56 (ACT-160): a save with a rate where only a table file loads (sent
// as the page's own save request, as an older page or a hand-made request
// would) is refused before anything is written: the page says "Not saved"
// with the field's label, the file stays byte for byte and the draft stays
// for another try.
func TestBonusCashValueRefusedSave(t *testing.T) {
	e := newEnvWith(t, bonusProjection)
	file := e.sensFile("bonusbad", "bonus_endowment_uk.yaml")
	e.openSens("bonusbad", "endowment", file, "dividends")
	before := readText(t, file)
	var msg string
	e.js(`(async () => {
		const { api } = await import("./api.js");
		const d = await api.doc("liability", `+jsString(file)+`, "endowment");
		const values = { ...d.values, "dividends.bonus.cash_value_rate.table": [{ when: {}, value: 0.04 }] };
		const r = await api.saveDoc({ kind: "liability", path: `+jsString(file)+`, product: "endowment", values, extends: d.extends_path,
			overrides: [...(d.overrides || []), "dividends.bonus.cash_value_rate.table"] });
		return (r.saved ? "saved " : "not saved ") + (r.errors || []).join(" | ");
	})()`, &msg)
	if !strings.HasPrefix(msg, "not saved ") || !strings.Contains(msg, "Bonus cash value table") || !strings.Contains(msg, "single rate (0.04)") {
		t.Errorf("save answered %q", msg)
	}
	if got := readText(t, file); got != before {
		t.Errorf("the file changed:\n%s", got)
	}
	if _, err := os.Stat(file + ".tmp"); err == nil {
		t.Error("a partial file was left")
	}
}

// bonusFieldText is the bonus cash value field's text and its inputs' values.
func (e *env) bonusFieldText() string {
	e.t.Helper()
	var s string
	e.js(`(() => { const f = document.querySelector("`+bonusCVField+`"); if (!f) return "<absent>"; return f.textContent.replace(/\s+/g, " ") + " | " + [...f.querySelectorAll("input")].map((i) => i.value).join(", "); })()`, &s)
	return s
}

// bonusColdOpen drops the page's unsaved mark (so leaving asks nothing)
// and opens route on a page loaded afresh.
func (e *env) bonusColdOpen(route string) {
	e.t.Helper()
	e.js(`(async () => { try { (await import("/shell.js")).shell.setDirty(false); } catch (e) {} return true; })()`, nil)
	e.coldOpen(route)
	e.wait(`!!document.querySelector("` + bonusCVField + `")`)
}
