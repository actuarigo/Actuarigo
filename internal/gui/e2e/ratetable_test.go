//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
)

// Rates from a table file on the product page (SPEC_E2b): the lapse
// rates (imported, lapse_test.go) and the withdrawals read a table chosen
// with From a table file…,
// its columns matched by header or picked, the records without a row in a
// warning box, and Type rates instead brings the typed rates back.

// writeTable writes a table file into the test's model folder.
func (e *env) writeTable(name, body string) string {
	e.t.Helper()
	p := filepath.Join(e.td, name)
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		e.t.Fatal(err)
	}
	return p
}

// pickTable clicks a field's From a table file… and chooses path.
func (e *env) pickTable(tableKey, path string) {
	e.t.Helper()
	e.wait(`!!document.querySelector("[data-table-pick='` + tableKey + `']")`)
	e.clickSel(`[data-table-pick='` + tableKey + `']`)
	e.pickPath(path)
	e.wait(`!!document.querySelector("[data-rate-table='` + tableKey + `'] [data-table-file]")`)
}

// tableHows are the column table's rows, each "header:how".
func (e *env) tableHows(tableKey string) string {
	e.t.Helper()
	var out []string
	e.js(`[...document.querySelectorAll("[data-rate-table='`+tableKey+`'] [data-table-col]")].map(r => r.dataset.tableCol + ":" + r.dataset.how)`, &out)
	return strings.Join(out, " ")
}

// savedKey is a liability file's value at a dotted key (nil when absent).
func savedKey(t *testing.T, path, key string) any {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var v any
	if err := yaml.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	for _, k := range strings.Split(key, ".") {
		m, _ := v.(map[string]any)
		v = m[k]
	}
	return v
}

// importLapseTable makes the UL fixture's lapse rates read the CSV at path
// as its rates table (lapse.rates_table; TB3: the grid's Import CSV is
// gone, a file picked from Table… is read through the rates' own key),
// then opens Lapse, waiting for the row to read it.
func (e *env) importLapseTable(path string) {
	e.t.Helper()
	p := filepath.Join(e.td, "liability_assumptions_ul.yaml")
	raw, _ := os.ReadFile(p)
	y := regexp.MustCompile(`(?m)^  (rates_by_policy_year: \[0\.07|rates_table: ).*\n`).ReplaceAllString(string(raw), "")
	if strings.Contains(y, "\nlapse:\n") {
		y = strings.Replace(y, "\nlapse:\n", "\nlapse:\n  rates_table: "+filepath.Base(path)+"\n", 1)
	} else {
		y = strings.Replace(y, "\npaid_up_lapse:", "\nlapse:\n  rates_table: "+filepath.Base(path)+"\npaid_up_lapse:", 1)
	}
	os.WriteFile(p, []byte(y), 0o644)
	e.open("/") // the product's document read afresh
	e.open("/product/ul/lapse")
	e.wait(`!!document.querySelector("[data-lapse-table='` + filepath.Base(path) + `']")`)
}

// A UL's lapse rates imported as a table (UI01_4a): the read-back from the
// table with the records' coverage, the zero note quiet; its page lists
// the columns matched, no warning.
func TestLapseRateTable(t *testing.T) {
	e := newEnv(t)
	table := e.writeTable("lapse_ul.csv", "plan_code,policy_year,rate\nUL1,1,0.06\nUL1,2,0.05\nULP,1,0.04\nULPW,1,0.03\n")
	e.open("/product/ul/lapse")
	e.importLapseTable(table)
	rb := e.lapseReadBack("All 12 records find their rows.")
	if !strings.Contains(rb, "Lapse rates come from lapse_ul.csv by plan code, by policy year; after its last year a policy keeps its last year's rate. Then × 1, + 0%.") {
		t.Errorf("read-back: %q", rb)
	}
	var zero, warn string
	e.js(`document.getElementById("zero-note").textContent`, &zero)
	if strings.Contains(zero, "no lapses") {
		t.Errorf("the zero note claims no lapses while a table is read: %q", zero)
	}
	e.js(`document.querySelector("[data-lapse-rates] [data-table-warn]").textContent`, &warn)
	if warn != "" {
		t.Errorf("a warning while every record finds its row: %q", warn)
	}
	e.toSection("lapse/rates_table")
	e.wait(`!!document.querySelector("[data-table-col='plan_code'][data-how='matched']")`)
	if got := e.tableHows("lapse.rates_table"); got != "plan_code:matched policy_year:year rate:rate" {
		t.Errorf("columns: %s", got)
	}
	var reads string
	var hidden bool
	e.js(`document.querySelector("[data-table-col='plan_code']").textContent`, &reads)
	e.js(`document.querySelector("[data-rate-table='lapse.rates_table'] [data-table-warn]").classList.contains("hidden")`, &hidden)
	if !strings.Contains(reads, "plan_code (plan_code)") || !strings.Contains(reads, "matched") || !hidden {
		t.Errorf("plan_code row: %q; warning hidden %v", reads, hidden)
	}
	e.noErrors("lapse rate table")
}

// A header that names no in-force field gets a picker on the table's page;
// a choice reads "you picked" and the coverage follows; a table missing a
// plan warns on the Lapse row and on its page.
func TestRateTableMapAndMissing(t *testing.T) {
	e := newEnv(t)
	seg := e.writeTable("lapse_seg.csv", "SEG,policy_year,rate\nUL1,1,0.06\nULP,1,0.04\nULPW,1,0.03\n")
	short := e.writeTable("lapse_short.csv", "plan_code,policy_year,rate\nUL1,1,0.06\n")
	e.open("/product/ul/lapse")
	e.importLapseTable(seg)
	e.toSection("lapse/rates_table")
	e.wait(`!!document.querySelector("[data-table-col='SEG'][data-how='unknown'] select")`)
	e.js(`(() => { const s = document.querySelector("[data-table-map='SEG']"); s.value = "plan_code"; s.dispatchEvent(new Event("change")); return true; })()`, nil)
	e.wait(`!!document.querySelector("[data-table-col='SEG'][data-how='mapped']")`)
	var row string
	e.js(`document.querySelector("[data-table-col='SEG']").textContent`, &row)
	if !strings.Contains(row, "you picked") {
		t.Errorf("SEG row: %q", row)
	}
	e.toSection("lapse")
	e.lapseReadBack("All 12 records find their rows.")
	var saved bool
	e.js(saveClick, &saved)
	if !saved {
		t.Fatal("the save did not complete")
	}
	p := filepath.Join(e.td, "liability_assumptions_ul.yaml")
	if m, _ := savedKey(t, p, "lapse.rates_table").(map[string]any); m == nil || m["file"] != "lapse_seg.csv" || savedKey(t, p, "lapse.rates_table.columns.SEG") != "plan_code" {
		t.Errorf("saved rates_table %v", savedKey(t, p, "lapse.rates_table"))
	}

	e.clickSel("[data-lapse-rates] .num .src")
	e.wait(`!!document.querySelector(".kmenu button[data-value='typed']")`)
	e.clickSel(".kmenu button[data-value='typed']")
	e.js(saveClick, &saved)
	e.importLapseTable(short)
	e.wait(`document.querySelector("[data-lapse-rates] [data-table-warn]").textContent !== ""`)
	var warn string
	e.js(`document.querySelector("[data-lapse-rates] [data-table-warn]").textContent`, &warn)
	if warn != "2 of 12 records find no row: they run at the default, no lapses." {
		t.Errorf("the row's warning: %q", warn)
	}
	e.toSection("lapse/rates_table")
	e.wait(`(() => { const w = document.querySelector("[data-rate-table='lapse.rates_table'] [data-table-warn]"); return !!w && !w.classList.contains("hidden"); })()`)
	e.js(`document.querySelector("[data-rate-table='lapse.rates_table'] [data-table-warn]").textContent`, &warn)
	if warn != "2 of 12 records find no row (plan code ULP; plan code ULPW). They run at this input's default, no lapses." {
		t.Errorf("warning: %q", warn)
	}
	e.noErrors("rate table missing")
}

// Partial withdrawals (UI01_4d): one editor, the standard field, no "By
// policy year / A table" choice; read from a table file (the table key),
// the row is the table key's row (its columns matched, the read-back from
// the table with the records' coverage), saved as the table key with no
// shares; Value (Type rates instead) brings the field back, and the table
// key goes.
func TestWithdrawalRateTable(t *testing.T) {
	e := newEnv(t)
	e.open("/product/ul/withdrawals")
	e.withdrawalsOn()
	e.wait(`!!document.querySelector("[data-withdrawals=grid] [data-varied]")`)
	var choice bool
	e.js(`!!document.querySelector("#main [data-table-pick]") || [...document.querySelectorAll("#main .seg label")].some(l => l.textContent === "A table")`, &choice)
	if choice {
		t.Error("a By policy year / A table choice on Partial withdrawals")
	}
	e.wait(`document.querySelector('[data-readback-for="universal_life.partial_withdrawal_by_policy_year"]').textContent !== ""`)
	e.chargesShot("UI01_4d_ul_withdrawals")

	table := e.writeTable("pw_fda.csv", "plan_code,policy_year,rate\nSPDA5,1,0\nSPDA5,2,0.02\nSPDA7,1,0\nSPDA7,2,0.03\n")
	const key = "account_value.contract.partial_withdrawal_table"
	p := filepath.Join(e.td, "liability_assumptions_fda.yaml")
	raw, _ := os.ReadFile(p)
	os.WriteFile(p, []byte(regexp.MustCompile(`(?m)^    partial_withdrawal_by_policy_year: .*$`).ReplaceAllString(string(raw), "    partial_withdrawal_table: "+filepath.Base(table))), 0o644)
	e.open("/product/fda/withdrawals")
	e.withdrawalsOn()
	e.wait(`!!document.querySelector("[data-withdrawals=table][data-rate-table='` + key + `'] [data-table-file]")`)
	e.wait(`!!document.querySelector("[data-table-col='plan_code'][data-how='matched']")`)
	var grid bool
	if e.js(`!!document.querySelector("[data-withdrawals] table.sheet")`, &grid); grid {
		t.Error("the grid beside the table")
	}
	sel := `[data-readback-for="account_value.contract.partial_withdrawal_by_policy_year"]`
	e.wait(`(() => { const r = document.querySelector('` + sel + `'); return !!r && r.textContent.includes("records find their rows"); })()`)
	var rb string
	e.js(`document.querySelector('`+sel+`').textContent`, &rb)
	if rb != "Withdrawals come from pw_fda.csv by plan code, by policy year; after its last year, its last year's share. All 4 records find their rows." {
		t.Errorf("read-back: %q", rb)
	}
	e.chargesShot("UI01_4d_fda_withdrawals_table")
	var saved bool
	e.js(saveClick, &saved)
	if !saved {
		t.Fatal("the save did not complete")
	}
	if got := savedKey(t, p, key); got != "pw_fda.csv" {
		t.Errorf("saved table %v", got)
	}
	if got := savedKey(t, p, "account_value.contract.partial_withdrawal_by_policy_year"); got != nil {
		t.Errorf("saved shares beside the table: %v", got)
	}
	// Value (Type rates instead): the table key goes, the section stays on.
	e.clickSel("[data-withdrawals=table] .num .src")
	e.wait(`!!document.querySelector(".kmenu button[data-value='typed']")`)
	e.clickSel(".kmenu button[data-value='typed']")
	e.wait(`!!document.querySelector("[data-withdrawals=grid] [data-varied]")`)
	e.js(saveClick, &saved)
	if !saved {
		t.Fatal("the save did not complete")
	}
	if got := savedKey(t, p, key); got != nil {
		t.Errorf("back to the rates, the table is still saved: %v", got)
	}
	e.noErrors("withdrawal rate table")
}
