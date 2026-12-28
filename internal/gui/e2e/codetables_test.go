//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/gui"
)

// In-force code tables (SPEC_V0c): coded fields and lists read from
// columns.

// A coded field's codes: the SPIA file writes its monthly frequency as
// MTH, a code the engine does not read. Its row on Policies › In-force file
// (Other in-force fields) says the code is not matched, the page's To
// confirm lists it, and Run refuses,
// opening the row's picker. Its picker's
// code table gives each code with its policies and the value it reads as,
// MTH red with monthly suggested; saving writes the format's values: and
// the row reads every code matched.
func TestCodedFieldCodes(t *testing.T) {
	e := newEnv(t)
	csv := filepath.Join(e.td, "modelpoints_spia.csv")
	raw, err := os.ReadFile(csv)
	if err != nil {
		t.Fatal(err)
	}
	monthly := strings.Count(string(raw), ",monthly,")
	if monthly == 0 {
		t.Fatal("no monthly payments in the SPIA file")
	}
	os.WriteFile(csv, []byte(strings.ReplaceAll(string(raw), ",monthly,", ",MTH,")), 0o644)
	e.open("/product/spia/policies/inforce")
	e.wait(`!!document.querySelector('[data-codes="annuity_frequency"]')`)
	var got struct {
		Unmatched, Status string
	}
	read := func() {
		e.js(`(() => { const c = document.querySelector('[data-codes="annuity_frequency"]'); return {
			Unmatched: c.dataset.unmatched, Status: c.textContent,
			}; })()`, &got)
	}
	read()
	if got.Unmatched != "1" || !strings.Contains(got.Status, "1 code not matched: MTH") {
		t.Errorf("row: %+v", got)
	}

	// Run refuses, opening the row's picker.
	e.open("/projection")
	e.wait(`[...document.querySelectorAll("button")].some((b) => b.textContent === "Run")`)
	e.js(`(async () => { await new Promise((r) => setTimeout(r, 500)); [...document.querySelectorAll("button")].find((b) => b.textContent === "Run").click(); return true; })()`, nil)
	e.wait(`location.hash.startsWith("#/product/spia/policies/inforce?src=annuity_frequency") && !!document.querySelector("dialog.srcpicker[data-picker=annuity_frequency] #code-table")`)

	// The code table.
	type codeRow struct {
		Unmatched, Policies, Value string
		Suggested                  bool
	}
	var rows map[string]codeRow
	e.js(`Object.fromEntries([...document.querySelectorAll("#code-table [data-code-row]")].map((r) => [r.dataset.codeRow, {
		Unmatched: r.dataset.unmatched || "", Policies: r.children[1].textContent, Value: r.querySelector("select").value,
		Suggested: !!r.querySelector("[data-suggested]") && !r.querySelector("[data-suggested]").classList.contains("off") }]))`, &rows)
	if r := rows["MTH"]; r.Unmatched != "1" || r.Value != "monthly" || !r.Suggested || r.Policies == "—" {
		t.Errorf("MTH: %+v", r)
	}
	if r := rows["annual"]; r.Unmatched != "0" || r.Value != "annual" || r.Suggested {
		t.Errorf("annual: %+v", r)
	}
	if _, ok := rows[""]; !ok {
		t.Errorf("no blank row: %v", rows)
	}
	e.screenshot("coded_field_codes")
	e.clickSel("#picker-save")
	e.wait(`!document.querySelector("dialog.srcpicker") && document.querySelector('[data-codes="annuity_frequency"]') && document.querySelector('[data-codes="annuity_frequency"]').dataset.unmatched === "0"`)
	lay, _ := os.ReadFile(filepath.Join(e.td, "inforce", "actuarigo_spia.yaml"))
	// (A code is in quotes only where it would read as something else.)
	if !specIs(lay, "annuity_frequency", "{column: annuity_frequency, values: {MTH: monthly, annual: annual, quarterly: quarterly}}") {
		t.Errorf("the code table is not in the format:\n%s", lay)
	}
	if held := jsonText(t, savedKey(t, filepath.Join(e.td, "inforce", "actuarigo_spia.yaml"), "fields.annuity_frequency")); held != `{"column":"annuity_frequency","values":{"MTH":"monthly","annual":"annual","quarterly":"quarterly"}}` {
		t.Errorf("the format holds %s", held)
	}
	read()
	if got.Unmatched != "0" {
		t.Errorf("codes still not matched: %+v", got)
	}
	e.noErrors("coded field codes")
}

// specIs reports whether a layout's text gives the field the spec, however
// its keys are aligned.
func specIs(raw []byte, field, spec string) bool {
	return regexp.MustCompile(`(?m)^\s*` + regexp.QuoteMeta(field) + `:\s+` + regexp.QuoteMeta(spec) + `\s*$`).Match(raw)
}

// riderProjection is the e2e projection with a UL line with riders
// (riders_ul.yaml) on a file holding them in code and amount pairs.
const riderProjection = e2eProjection + `  - {name: rul, product: ul, inforce: rul.csv, inforce_layout: inforce/rul.yaml, assumptions: riders_ul.yaml}
`

// A list group beyond the strategies, through the general row: a test-only
// group (riders, their amounts in a catalog list) on a UL line whose
// file holds them in pairs, RDR_CD_n and RDR_AMT_n. The row finds the
// pairs from the headers and saves them; each code is matched to a rider
// (WPX by its suggestion), CHILD ignored, the policies holding it kept;
// then one column per rider.
func TestListRowGenericGroup(t *testing.T) {
	serial(t) // RegisterListGroup changes what every server in the process draws
	remove := gui.RegisterListGroup(gui.ListGroupSpec{Names: "riders", Values: []gui.ListValue{{Field: "shadow_account_value", Role: "amount", Label: "Amount column", None: "None: holds nothing"}},
		Label: "Riders", Item: "rider", Items: "riders", Products: []string{"ul"}, Defined: []string{"ADB", "WP"}, Ignorable: true})
	defer remove()
	e := newEnvWith(t, riderProjection)
	src, err := os.ReadFile(filepath.Join(e.td, "modelpoints_riders_ul.csv"))
	if err != nil {
		t.Fatal(err)
	}
	codes := map[string]string{"RU_A_M35_NEW": "ADB,250000,CHILD,5", "RU_B_F40": "WPX,1,,", "RU_A_M55_PREF": "ADB,500000,,", "RU_A_M45_NONE": ",,,"}
	var b strings.Builder
	for i, l := range strings.Split(strings.TrimSpace(string(src)), "\n") {
		cells := strings.Split(l, ",")
		cells = cells[:18] // up to cohort: the riders and the rider life after
		if i == 0 {
			b.WriteString(strings.Join(cells, ",") + ",RDR_CD_1,RDR_AMT_1,RDR_CD_2,RDR_AMT_2\n")
			continue
		}
		b.WriteString(strings.Join(cells, ",") + "," + codes[cells[0]] + "\n")
	}
	os.WriteFile(filepath.Join(e.td, "rul.csv"), []byte(b.String()), 0o644)
	lay, err := os.ReadFile(filepath.Join(e.td, "inforce", "actuarigo_ul_riders.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var keep []string
	for _, l := range strings.Split(string(lay), "\n") {
		if !strings.HasPrefix(strings.TrimSpace(l), "rider") {
			keep = append(keep, l)
		}
	}
	layPath := filepath.Join(e.td, "inforce", "rul.yaml")
	os.WriteFile(layPath, []byte(strings.Join(keep, "\n")), 0o644)

	e.open("/product/rul/riders")
	e.wait(`!!document.querySelector('[data-other="riders"]')`)
	var from string
	e.js(`document.querySelector('[data-other="riders"] .val').textContent`, &from)
	if from != "Not in file" {
		t.Errorf("riders read as %q", from)
	}
	e.clickSel(`[data-chip="riders"]`)
	e.wait(`!!document.querySelector("dialog#list-columns #list-riders-body")`)
	var det struct {
		Form, Text, How string
		Pairs           []string
	}
	e.js(`({ Form: document.getElementById("list-riders-detected").dataset.detected, Text: document.getElementById("list-riders-detected").textContent,
		How: (document.querySelector("dialog#list-columns input[type=radio]:checked") || {}).value,
		Pairs: [...document.querySelectorAll("#list-riders-pairs select")].map((s) => s.value) })`, &det)
	if det.Form != "pairs" || det.How != "pairs" || strings.Join(det.Pairs, ",") != "RDR_CD_1,RDR_AMT_1,RDR_CD_2,RDR_AMT_2" {
		t.Errorf("detected %+v", det)
	}
	e.clickSel("#list-riders-save-columns")
	e.wait(`!!document.querySelector('dialog#list-columns [data-desc-row="WPX"]')`)
	raw, _ := os.ReadFile(layPath)
	if !specIs(raw, "riders", "{columns: [RDR_CD_1, RDR_CD_2]}") || !specIs(raw, "shadow_account_value", "{columns: [RDR_AMT_1, RDR_AMT_2]}") {
		t.Errorf("pairs not saved:\n%s", raw)
	}
	type code struct {
		Pending, Suggest, Item string
	}
	readCodes := func() map[string]code {
		var out map[string]code
		e.js(`Object.fromEntries([...document.querySelectorAll("dialog#list-columns [data-desc-row]")].map((n) => [n.dataset.descRow, {
			Pending: n.dataset.pending, Suggest: (document.querySelector('dialog#list-columns [data-suggest="' + n.dataset.descRow + '"]') || {}).textContent || "",
			Item: document.querySelector('dialog#list-columns select[data-desc="' + n.dataset.descRow + '"]').value }]))`, &out)
		return out
	}
	c := readCodes()
	if c["ADB"].Item != "ADB" || c["ADB"].Pending != "0" || c["WPX"].Pending != "1" || !strings.HasPrefix(c["WPX"].Suggest, "Suggested: WP (its name)") || c["CHILD"].Pending != "1" {
		t.Errorf("codes %+v", c)
	}
	// WPX is WP; CHILD ignored: its entries dropped, the policy kept.
	e.clickSel(`dialog#list-columns [data-use="WPX"]`)
	e.wait(`document.querySelector('dialog#list-columns select[data-desc="WPX"]') && document.querySelector('dialog#list-columns select[data-desc="WPX"]').value === "WP"`)
	e.js(`(() => { const s = document.querySelector('dialog#list-columns select[data-desc="CHILD"]'); s.value = "__ignore"; s.dispatchEvent(new Event("change")); return true; })()`, nil)
	e.wait(`document.querySelector('dialog#list-columns select[data-desc="CHILD"]') && document.querySelector('dialog#list-columns select[data-desc="CHILD"]').value === "__ignore" && !!document.querySelector('dialog#list-columns [data-list-check="ignored"]')`)
	raw, _ = os.ReadFile(layPath)
	if !specIs(raw, "riders", `{columns: [RDR_CD_1, RDR_CD_2], values: {ADB: ADB, WPX: WP}, ignore: [CHILD]}`) {
		t.Errorf("code table not saved:\n%s", raw)
	}
	if held := jsonText(t, savedKey(t, layPath, "fields.riders")); held != `{"columns":["RDR_CD_1","RDR_CD_2"],"ignore":["CHILD"],"values":{"ADB":"ADB","WPX":"WP"}}` {
		t.Errorf("the format holds %s", held)
	}
	var ignored string
	e.js(`(document.querySelector('dialog#list-columns [data-list-check="ignored"]') || {}).textContent || ""`, &ignored)
	if !strings.HasPrefix(ignored, "1 entry ignored") {
		t.Errorf("ignored check %q", ignored)
	}
	e.screenshot("list_row_pairs")

	// One column per rider: ADB's amount column.
	e.clickSel(`dialog#list-columns input[data-list-riders-how="columns"]`)
	e.wait(`!!document.getElementById("list-riders-per-item")`)
	var items []string
	e.js(`[...document.querySelectorAll("#list-riders-per-item .mono")].map((n) => n.textContent)`, &items)
	if strings.Join(items, ",") != "ADB,WP" {
		t.Errorf("per item %v", items)
	}
	e.js(`(() => { const s = document.querySelector('#list-riders-per-item select[data-per="0"][data-role="amount"]'); s.value = "RDR_AMT_1"; s.dispatchEvent(new Event("change")); return true; })()`, nil)
	e.clickSel("#list-riders-save-columns")
	e.wait(`document.querySelector('[data-other="riders"] .val') && document.querySelector('[data-other="riders"] .val').textContent === "Columns"`)
	raw, _ = os.ReadFile(layPath)
	if !specIs(raw, "riders", "{value: [ADB]}") || !specIs(raw, "shadow_account_value", "{columns: [RDR_AMT_1]}") {
		t.Errorf("columns not saved:\n%s", raw)
	}
	e.noErrors("list row generic group")
}
