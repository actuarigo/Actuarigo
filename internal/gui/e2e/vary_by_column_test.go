//go:build e2e

package e2e

import (
	"context"
	"encoding/csv"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// Varying by any column of the in-force file (SPEC_I3b).

// withColumns adds three columns no layout reads to the FIA line's file:
// QNQ, a number 1 to 9 (then 1, 2 again), Region, text, and Const, one
// value. It answers each policy's QNQ, by id.
func withColumns(t *testing.T, td string) map[string]string {
	t.Helper()
	p := filepath.Join(td, "modelpoints_fia.csv")
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	qnq := map[string]string{}
	var rows []string
	for i, l := range strings.Split(strings.TrimRight(string(raw), "\n"), "\n") {
		if i == 0 {
			rows = append(rows, l+",QNQ,Region,Const")
			continue
		}
		q := fmt.Sprint((i-1)%9 + 1)
		qnq[strings.Split(l, ",")[0]] = q
		rows = append(rows, l+","+q+","+[]string{"north", "south"}[i%2]+",A")
	}
	if err := os.WriteFile(p, []byte(strings.Join(rows, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return qnq
}

// otherCols are a field's Varies by list's other columns in the file:
// each one's text, a ! before it when greyed.
const otherCols = `((sel) => [...document.querySelectorAll(sel + " .vpanel .othercols label")].map(l => (l.querySelector("input").disabled ? "!" : "") + l.textContent))`

// setRow sets a table row's From, To and value (i from 1: the first rule).
const setRow = `(async (sel, i, from, to, value) => { const tr = document.querySelector(sel + " table.rules").rows[i];
  const put = (el, v) => { el.value = v; el.dispatchEvent(new Event("input")); el.dispatchEvent(new Event("change")); };
  if (from !== null) put(tr.querySelector("[data-from]"), from);
  if (to !== null) put(tr.querySelector("[data-to]"), to);
  if (value !== null) put(tr.cells[1].querySelector("input"), value);
  await new Promise(r => setTimeout(r, 100)); return true; })`

// overlapMarks are the table rows' overlap notes shown, by row.
const overlapMarks = `((sel) => [...document.querySelectorAll(sel + " table.rules tr")].slice(1).map(tr => { const m = tr.querySelector("[data-overlap]"); return !!m && !m.classList.contains("hidden"); }))`

// On the FIA line, every column the file has and nothing reads is offered
// under Other columns in the file, with its number of values; a column of
// one value is greyed with why. Picking QNQ declares it in the layout as a
// number attribute, with no dialog, and varies the mortality scalar by it:
// rows 1–3, 4–7, 8 and above and everyone else write between, at_least and
// a catch-all; a row overlapping one above is marked. The first index
// strategy's cap varies by it from 3 to 7. The column then shows as used
// by both under the columns this product doesn't use, and the run applies
// the scalar's rules policy by policy.
func TestVaryByColumn(t *testing.T) {
	e := newEnv(t)
	qnq := withColumns(t, e.td)
	const sel = `#field-mortality\\.scalar`
	e.open("/product/fia/mortality")
	e.toRulesEditor(sel)
	e.wait(`!!document.querySelector('` + sel + ` .vary-by')`)
	e.js(`(document.querySelector('`+sel+` .vary-by button.varyby').click(), true)`, nil)
	var cols []string
	e.js(otherCols+`('`+sel+`')`, &cols)
	if strings.Join(cols, "|") != "QNQ · 9 values|Region · 2 values|!Const · one value only (A)" {
		t.Errorf("other columns: %q", cols)
	}
	e.js(`(document.querySelector('`+sel+`').scrollIntoView({block: "center"}), true)`, nil)
	e.screenshot("vary_by_other_columns")

	// Pick QNQ: declared at once, a number attribute named qnq.
	e.js(`(document.querySelector('`+sel+` .othercols input[data-col="QNQ"]').click(), true)`, nil)
	// The rules editor opened on every rule (the kit's More than one
	// field…): the first rule on qnq 1..3, its simpler view is the table by
	// qnq.
	e.wait(`!!document.querySelector('` + sel + ` .vary-by .chip[data-dim="qnq"]') && !!document.querySelector('` + sel + ` table.rules input[aria-label="qnq"]')`)
	e.js(`(() => { const i = document.querySelector('`+sel+` table.rules input[aria-label="qnq"]'); i.value = "1..3"; i.dispatchEvent(new Event("input")); return true; })()`, nil)
	e.settleKeys()
	e.js(`(() => { const b = [...document.querySelectorAll('`+sel+` button')].find(b => b.textContent === "simpler view"); if (b) b.click(); return true; })()`, nil)
	e.wait(`!!document.querySelector('` + sel + ` .vary-by .chip[data-dim="qnq"]') && !!document.querySelector('` + sel + ` table.rules [data-from]')`)
	var dialog bool
	e.js(`!!document.querySelector("dialog")`, &dialog)
	if dialog {
		t.Error("picking a column opened a dialog")
	}
	layout, _ := os.ReadFile(filepath.Join(e.td, "inforce", "actuarigo_fia.yaml"))
	if !strings.Contains(string(layout), "qnq: {column: QNQ, kind: number}") {
		t.Errorf("layout:\n%s", layout)
	}

	// Rows 1–3, 4–7, 8 and above, everyone else.
	e.js(setRow+`('`+sel+`', 1, "1", "3", "0.9")`, nil)
	for _, r := range [][3]string{{"4", "7", "0.8"}, {"8", "", "0.7"}} {
		e.js(`(async () => { [...document.querySelectorAll('`+sel+` button')].find(b => b.textContent === "+ row").click(); await new Promise(r => setTimeout(r, 200)); return true; })()`, nil)
		var n int
		e.js(`document.querySelectorAll('`+sel+` table.rules tr').length`, &n)
		e.js(setRow+fmt.Sprintf(`('%s', %d, %q, %q, %q)`, sel, n-2, r[0], r[1], r[2]), nil)
	}
	e.js(`(async () => { const b = [...document.querySelectorAll('`+sel+` button')].find(b => b.textContent === "+ a value for everyone else"); if (b) b.click(); await new Promise(r => setTimeout(r, 200)); return true; })()`, nil)
	e.js(setRow+`('`+sel+`', 4, null, null, "1")`, nil)
	var marks []bool
	e.js(overlapMarks+`('`+sel+`')`, &marks)
	if fmt.Sprint(marks) != "[false false false false]" {
		t.Errorf("overlaps before: %v", marks)
	}
	e.js(setRow+`('`+sel+`', 2, "3", null, null)`, nil)
	e.js(overlapMarks+`('`+sel+`')`, &marks)
	if fmt.Sprint(marks) != "[false true false false]" {
		t.Errorf("overlaps with 3–7: %v", marks)
	}
	e.js(`(document.querySelector('`+sel+`').scrollIntoView({block: "center"}), true)`, nil)
	e.screenshot("vary_by_ranges_overlap")
	e.js(setRow+`('`+sel+`', 2, "4", null, null)`, nil)
	e.js(overlapMarks+`('`+sel+`')`, &marks)
	if fmt.Sprint(marks) != "[false false false false]" {
		t.Errorf("overlaps after: %v", marks)
	}
	// The cap of the first index strategy, from 3 to 7: QNQ is offered
	// there now, a number attribute like any other.
	// On its sub-page: the cap's Varies by… picks QNQ, a number field,
	// and the rules editor takes the field's place, varying by it.
	e.toSection("strategies/0")
	const capSel = `[data-row=cap_by_policy_year]`
	e.openMenu(capSel)
	e.clickSel(".kmenu button[data-value='more:Varies by…']")
	e.wait(`!!document.querySelector('.kmenu[data-menu=varies-by] button[data-value="dim:qnq"]')`)
	e.clickSel(`.kmenu[data-menu=varies-by] button[data-value="dim:qnq"]`)
	e.wait(`!!document.querySelector('` + capSel + ` table.rules [data-from]')`)
	e.js(setRow+`('`+capSel+`', 1, "3", "7", null)`, nil)
	e.js(`(document.querySelector('`+capSel+`').scrollIntoView({block: "center"}), true)`, nil)
	e.screenshot("vary_by_cap")
	// The rule's cap by policy year: a Table, its table page by the rule's
	// place (TB3), saved there.
	e.pasteList(`[data-table-key$="strategies[0].cap_by_policy_year[0]"]`, "0.05, 0.07, 0.06")
	var saved bool
	e.js(saveClick, &saved)
	if !saved {
		t.Fatal("not saved")
	}
	basis, _ := os.ReadFile(filepath.Join(e.td, "liability_assumptions_fia.yaml"))
	for _, want := range []string{"{qnq: {between: [3, 7]}, value: [0.05, 0.07, 0.06]}", "{qnq: {between: [1, 3]}, value: 0.9}", "{qnq: {between: [4, 7]}, value: 0.8}", "{qnq: {at_least: 8}, value: 0.7}", "{value: 1}"} {
		if !strings.Contains(string(basis), want) {
			t.Errorf("the basis lacks %q:\n%s", want, basis)
		}
	}

	// The column is used: it leaves the columns not used.
	e.open("/product/fia/mortality")
	e.toRulesEditor(sel)
	e.wait(`!!document.querySelector('` + sel + ` table.rules [data-from]')`)
	e.toSection("policies/inforce")
	e.wait(`!!document.querySelector('[data-attr-column="QNQ"]')`)
	var box struct {
		Unused []string `json:"unused"`
		QNQ    string   `json:"qnq"`
		From   []string `json:"from"`
	}
	e.js(`({ unused: [...document.querySelectorAll("[data-unused]")].map(n => n.dataset.unused), qnq: document.querySelector('[data-attr-column="QNQ"]').textContent })`, &box)
	e.toSection("mortality")
	e.toRulesEditor(sel)
	e.wait(`!!document.querySelector('` + sel + ` table.rules [data-from]')`)
	e.js(`[...document.querySelectorAll('`+sel+` table.rules tr')].slice(1, -1).map(tr => tr.querySelector("[data-from]").value + "–" + tr.querySelector("[data-to]").value)`, &box.From)
	if strings.Join(box.Unused, ",") != "Region,Const" || !strings.Contains(box.QNQ, "used by: Mortality scale, Cap by policy year") {
		t.Errorf("columns: %+v", box)
	}
	if strings.Join(box.From, ",") != "1–3,4–7,8–" {
		t.Errorf("reopened rows: %v", box.From)
	}
	e.noErrors("vary by a column")

	// The run applies the rules, policy by policy.
	out := filepath.Join(filepath.Dir(e.td), "out_qnq")
	rf, err := runner.LoadRunFile(filepath.Join(e.td, "e2e_run.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	o := rf.Options(filepath.Join(e.td, "e2e_run.yaml"))
	o.Projection, o.Lines, o.Out, o.Sensitivities, o.PolicySummary = filepath.Join(e.td, "e2e_projection.yaml"), "fia", out, "", true
	if err := runner.Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	var found []string
	filepath.WalkDir(out, func(path string, d fs.DirEntry, err error) error {
		if err == nil && d.Name() == "policy_summary.csv" {
			found = append(found, path)
		}
		return err
	})
	if len(found) != 1 {
		t.Fatalf("policy summaries %v", found)
	}
	f, err := os.Open(found[0])
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	recs, err := csv.NewReader(f).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	col := map[string]int{}
	for i, h := range recs[0] {
		col[h] = i
	}
	want := func(q string) string {
		switch q {
		case "1", "2", "3":
			return "0.9"
		case "4", "5", "6", "7":
			return "0.8"
		}
		return "0.7"
	}
	if len(recs) < 2 {
		t.Fatal("no policies")
	}
	for _, r := range recs[1:] {
		id := r[col["id"]]
		if got := r[col["mortality_scalar"]]; got != want(qnq[id]) || r[col["attr_qnq"]] != qnq[id] {
			t.Errorf("%s (QNQ %s): mortality scalar %s, attr_qnq %s", id, qnq[id], got, r[col["attr_qnq"]])
		}
	}
}

// A format another line reads: picking a column asks first, and Copy it
// for this product only declares it in a copy the line then reads.
func TestVaryByColumnSharedFormat(t *testing.T) {
	e := newEnvWith(t, e2eProjection+"  - {name: fia2, product: fia, inforce: modelpoints_fia.csv, inforce_layout: inforce/actuarigo_fia.yaml, assumptions: liability_assumptions_fia.yaml}\n")
	withColumns(t, e.td)
	before, _ := os.ReadFile(filepath.Join(e.td, "inforce", "actuarigo_fia.yaml"))
	const sel = `#field-mortality\\.scalar`
	e.open("/product/fia/mortality")
	e.toRulesEditor(sel)
	e.wait(`!!document.querySelector('` + sel + ` .vary-by')`)
	e.js(`(document.querySelector('`+sel+` .vary-by button.varyby').click(), document.querySelector('`+sel+` .othercols input[data-col="Region"]').click(), true)`, nil)
	e.wait(`!!document.querySelector("dialog #shared-format")`)
	var text string
	e.js(`document.querySelector("dialog #shared-format").textContent`, &text)
	if text != "Also used by fia2." {
		t.Errorf("the question: %q", text)
	}
	e.js(`([...document.querySelectorAll("dialog button")].find(b => b.textContent === "Copy it for this product only").click(), true)`, nil)
	e.wait(`!document.querySelector("dialog") && !!document.querySelector('` + sel + ` .vary-by .chip[data-dim="region"]')`)
	if after, _ := os.ReadFile(filepath.Join(e.td, "inforce", "actuarigo_fia.yaml")); string(after) != string(before) {
		t.Error("the shared format changed")
	}
	copied, err := os.ReadFile(filepath.Join(e.td, "inforce", "fia_format.yaml"))
	if err != nil || !strings.Contains(string(copied), "region: {column: Region}") {
		t.Errorf("the copy (%v):\n%s", err, copied)
	}
	proj, _ := os.ReadFile(filepath.Join(e.td, "e2e_projection.yaml"))
	if !strings.Contains(string(proj), "inforce/fia_format.yaml") || strings.Count(string(proj), "inforce/actuarigo_fia.yaml") != 1 {
		t.Errorf("the projection:\n%s", proj)
	}
	e.noErrors("vary by a column of a shared format")
}
