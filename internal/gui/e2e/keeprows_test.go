//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// keepLine is an FDA line on the keep_records fixture: seven rows, status
// ACT (3), SUR, PND, DTH and blank, read through a layout declaring status
// as an attribute.
const keepLine = "  - {name: spda_a, product: fda, inforce: inforce/keep_records.csv, inforce_layout: inforce/keep_records.yaml, assumptions: liability_assumptions_fda.yaml}\n"

// keepDialog waits for the rule editor and its rows preview.
func (e *env) keepDialog() {
	e.t.Helper()
	e.wait(`!!document.querySelector("dialog.keeprows [data-keep-rule-row]")`)
}

// keepPick sets a rule's field (or test) select, as choosing it does.
func (e *env) keepPick(attr, value string) {
	e.t.Helper()
	var ok bool
	e.js(`(() => { const s = document.querySelector('dialog.keeprows [`+attr+`]'); if (!s) return false; s.value = `+jsString(value)+`; s.dispatchEvent(new Event("change")); return true; })()`, &ok)
	if !ok {
		e.t.Fatalf("no %s in the editor", attr)
	}
}

// keepTick ticks a value's checkbox in the editor.
func (e *env) keepTick(value string) {
	e.t.Helper()
	e.clickSel(`dialog.keeprows [data-keep-value=` + jsString(value) + `] input`)
}

// Policies › In-force file › Load filter: Choose rows… → status, tick ACT → the undecided box lists
// the rest and Save waits → I've checked these → Save: the projection file
// holds the rules, the section shows them as chips, and In-force files
// counts the rows they keep.
func TestKeepRowsProductPage(t *testing.T) {
	e := newEnvWith(t, e2eProjection+keepLine)
	e.open("/product/spda_a/policies/filter")
	e.wait(`!!document.querySelector("#rows-used [data-keep-every]")`)
	e.clickSel("#keep-rows")
	e.keepDialog()
	e.keepPick(`data-keep-field="0"`, "status")
	e.wait(`!!document.querySelector('dialog.keeprows [data-keep-value="ACT"]')`)
	var test string
	e.js(`document.querySelector('dialog.keeprows [data-keep-test="0"]').value`, &test)
	if test != "in" {
		t.Errorf("a status field starts on %q, want in", test)
	}
	e.keepTick("ACT")
	e.wait(`!!document.querySelector('dialog.keeprows [data-keep-undecided="0"]')`)
	var box string
	var disabled bool
	e.js(`document.querySelector('dialog.keeprows [data-keep-undecided="0"]').textContent`, &box)
	e.js(`document.querySelector("dialog.keeprows [data-keep-save]").disabled`, &disabled)
	for _, want := range []string{"would stop the run", "SUR (1 row)", "PND (1 row)", "DTH (1 row)", "(blank) (1 row)"} {
		if !strings.Contains(box, want) {
			t.Errorf("the undecided box says %q, want %q", box, want)
		}
	}
	if !disabled {
		t.Error("Save is enabled while values are undecided")
	}
	e.screenshot("keeprows_undecided")
	e.clickSel(`dialog.keeprows [data-keep-confirm="0"]`)
	e.wait(`!document.querySelector('dialog.keeprows [data-keep-undecided]') && !document.querySelector("dialog.keeprows [data-keep-save]").disabled`)
	e.wait(`(document.querySelector("dialog.keeprows [data-keep-kept]") || {}).textContent === "Kept3"`)
	var totals string
	e.js(`document.querySelector('dialog.keeprows [data-keep-total="account_value"]').textContent`, &totals)
	if !strings.Contains(totals, "4,290") || !strings.Contains(totals, "3,250") {
		t.Errorf("account value, file vs kept: %q", totals)
	}
	e.screenshot("keeprows_ready")
	e.clickSel("dialog.keeprows [data-keep-save]")
	e.wait(`!document.querySelector("dialog.keeprows") && !!document.querySelector("#rows-used [data-keep-rule]")`)
	var chips string
	e.js(`[...document.querySelectorAll("#rows-used [data-keep-rule]")].map(x => x.textContent).join("|")`, &chips)
	if chips != "status in ACT" {
		t.Errorf("chips %q", chips)
	}
	raw, _ := os.ReadFile(filepath.Join(e.td, "e2e_projection.yaml"))
	for _, want := range []string{"keep_records:", "field: status", "in: [ACT]", `left_out: [DTH, PND, SUR, ""]`} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("the projection file has no %q:\n%s", want, raw)
		}
	}
	e.open("/liabilities/inforce")
	e.wait(`/of 7 rows/.test((document.querySelector('[data-rows-used="spda_a"]') || {}).textContent || "")`)
	var used string
	e.js(`document.querySelector('[data-rows-used="spda_a"]').textContent`, &used)
	if used != "1 rule: 3 of 7 rows" {
		t.Errorf("In-force files says %q", used)
	}
	var every string
	e.js(`document.querySelector('[data-rows-used="fda"]').textContent`, &every)
	if every != "every row" {
		t.Errorf("a line without rules: %q", every)
	}
	e.noErrors("rows used on the product page")
}


// A column not used yet: declared from the editor as an attribute, then
// used in a rule, which the projection file holds.
func TestKeepRowsDeclareColumn(t *testing.T) {
	e := newEnvWith(t, e2eProjection+"  - {name: spda_b, product: fda, inforce: keep_region.csv, inforce_layout: keep_region.yaml, assumptions: liability_assumptions_fda.yaml}\n")
	raw, err := os.ReadFile(filepath.Join(e.td, "inforce", "keep_records.csv"))
	if err != nil {
		t.Fatal(err)
	}
	var rows []string
	for i, l := range strings.Split(strings.TrimRight(string(raw), "\n"), "\n") {
		if i == 0 {
			rows = append(rows, l+",Region")
		} else if i%2 == 1 {
			rows = append(rows, l+",EAST")
		} else {
			rows = append(rows, l+",WEST")
		}
	}
	os.WriteFile(filepath.Join(e.td, "keep_region.csv"), []byte(strings.Join(rows, "\n")+"\n"), 0o644)
	lay, _ := os.ReadFile(filepath.Join(e.td, "inforce", "keep_records.yaml"))
	os.WriteFile(filepath.Join(e.td, "keep_region.yaml"), lay, 0o644)

	e.open("/product/spda_b/policies/filter")
	e.wait(`!!document.querySelector("#rows-used [data-keep-every]")`)
	e.clickSel("#keep-rows")
	e.keepDialog()
	var offered bool
	e.js(`[...document.querySelectorAll('dialog.keeprows [data-keep-field="0"] option')].some(o => o.textContent === "A column not used yet…")`, &offered)
	if !offered {
		t.Fatal("the field picker offers no column not used yet")
	}
	e.keepPick(`data-keep-field="0"`, "\u0000declare")
	e.wait(`!!document.querySelector("dialog [data-declare-name]")`)
	var name string
	e.js(`document.querySelector("dialog [data-declare-name]").value`, &name)
	if name != "region" {
		t.Errorf("the column is named %q", name)
	}
	e.click("dialog:not(.keeprows)", "Use it")
	e.wait(`!!document.querySelector('dialog.keeprows [data-keep-value="EAST"]')`)
	var field string
	e.js(`document.querySelector('dialog.keeprows [data-keep-field="0"]').value`, &field)
	if field != "region" {
		t.Errorf("the rule's field is %q after declaring the column", field)
	}
	e.keepTick("EAST")
	e.clickSel(`dialog.keeprows [data-keep-confirm="0"]`)
	e.wait(`!document.querySelector("dialog.keeprows [data-keep-save]").disabled`)
	e.clickSel("dialog.keeprows [data-keep-save]")
	e.wait(`!document.querySelector("dialog.keeprows") && !!document.querySelector("#rows-used [data-keep-rule]")`)
	proj, _ := os.ReadFile(filepath.Join(e.td, "e2e_projection.yaml"))
	if !strings.Contains(string(proj), "field: region") || !strings.Contains(string(proj), "in: [EAST]") || !strings.Contains(string(proj), "left_out: [WEST]") {
		t.Errorf("the projection file:\n%s", proj)
	}
	if after, _ := os.ReadFile(filepath.Join(e.td, "keep_region.yaml")); !strings.Contains(string(after), "region: {column: Region}") {
		t.Errorf("the layout:\n%s", after)
	}
	e.noErrors("a column declared from the editor")
}

// A hand-written not_in rule opens with every value it does not list
// ticked; a rule with two tests (beyond what the editor draws) is refused,
// pointing to the projection file.
func TestKeepRowsNotInAndRefused(t *testing.T) {
	e := newEnvWith(t, e2eProjection+
		"  - {name: spda_a, product: fda, inforce: inforce/keep_records.csv, inforce_layout: inforce/keep_records.yaml, assumptions: liability_assumptions_fda.yaml, keep_records: [{field: status, not_in: [SUR, DTH]}]}\n"+
		"  - {name: spda_c, product: fda, inforce: inforce/keep_records.csv, inforce_layout: inforce/keep_records.yaml, assumptions: liability_assumptions_fda.yaml, keep_records: [{field: issue_age, above: 1, below: 90}]}\n")
	e.open("/product/spda_a/policies/filter")
	e.wait(`!!document.querySelector("#rows-used [data-keep-rule]")`)
	var chip string
	e.js(`document.querySelector("#rows-used [data-keep-rule]").textContent`, &chip)
	if chip != "status not in SUR, DTH" {
		t.Errorf("chip %q", chip)
	}
	e.clickSel("#keep-rows")
	e.keepDialog()
	e.wait(`!!document.querySelector('dialog.keeprows [data-keep-value="ACT"]')`)
	var ticked string
	e.js(`[...document.querySelectorAll("dialog.keeprows [data-keep-value]")].filter(l => l.querySelector("input").checked).map(l => l.dataset.keepValue || "(blank)").join(",")`, &ticked)
	if ticked != "ACT,PND,(blank)" {
		t.Errorf("ticked %q, want every value but SUR and DTH", ticked)
	}
	e.wait(`(document.querySelector("dialog.keeprows [data-keep-kept]") || {}).textContent === "Kept5"`)
	e.click("dialog.keeprows", "Cancel")

	e.open("/product/spda_c/policies/filter")
	e.wait(`!!document.querySelector("#load-filter-rules #keep-rows")`)
	e.clickSel("#keep-rows")
	if text := e.dialogText(); !strings.Contains(text, "Edit keep_records in the projection file") || !strings.Contains(text, "Open the projection file") {
		t.Errorf("the refusal says %q", text)
	}
	e.noErrors("not_in and a refused rule")
}
