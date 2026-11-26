//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// tb5Shape is a table page's shape as drawn: its rows' and columns'
// indexes, its past-the-rows words, its format and whether its index cells
// are typed in.
type tb5Shape struct {
	Format, Rows, Cols, Past string
	IndexCells, ReadOnly     bool
}

func (e *env) tb5Shape() tb5Shape {
	e.t.Helper()
	var s tb5Shape
	e.js(`(() => { const p = document.querySelector("[data-table-page-of]"); const v = (sel) => { const x = p.querySelector(sel); return x ? (x.value !== undefined && x.tagName === "SELECT" ? x.value : x.textContent) : ""; };
		return { Format: p.dataset.tableFormat || "", Rows: v("[data-shape-rows]"), Cols: v("[data-shape-cols]"), Past: v("[data-shape-past]"),
			IndexCells: !!p.querySelector("input[data-index-cell]"), ReadOnly: p.hasAttribute("data-read-only") }; })()`, &s)
	return s
}

// tb5Cell types a value into the open table page's grid.
func (e *env) tb5Cell(sel, value string) {
	e.t.Helper()
	e.wait(`!!document.querySelector(` + jsString("[data-table-page-of] "+sel) + `)`)
	e.typeIn("[data-table-page-of] "+sel, value)
}

// A reported case (TB5): New table on surrender charges per 1,000 draws
// the generic table page, rows by issue age and columns by policy year,
// both typed in; Save writes a standard table beside the assumptions file
// and points the field at it, a file the loader reads (0 after the last
// year, the input's declared rule).
func TestTB5SurrenderChargeNewTable(t *testing.T) {
	e := newEnv(t)
	yml := filepath.Join(e.td, "liability_assumptions_ul.yaml")
	e.open("/product/ul/features/surrender")
	e.openMenu(`[id="field-universal_life.surrender_charge_per_1000.table"]`)
	e.clickSel(".kmenu button[data-value=drawer]")
	e.wait(`!!document.querySelector(".kdrawer [data-drawer-new]")`)
	e.clickSel(".kdrawer [data-drawer-new]")
	e.wait(`location.hash.endsWith("table:universal_life.surrender_charge_per_1000.table?new=1") && !!document.querySelector("[data-table-page-of] [data-shape-rows]")`)
	e.typeIn("select[data-shape-rows]", "issue_age")
	e.typeIn("select[data-shape-cols]", "policy_year")
	if s := e.tb5Shape(); s.Format != "generic" || s.Rows != "issue_age" || s.Cols != "policy_year" || !s.IndexCells || s.ReadOnly ||
		!strings.Contains(s.Past, "Issue age: outside the rows the run stops") || !strings.Contains(s.Past, "Policy year: 0 outside the rows") {
		t.Fatalf("the new surrender charge table %+v", s)
	}
	e.tb5Cell("input[data-index-cell][data-row='0']", "35")
	e.tb5Cell("input[data-row='0'][data-col='0']", "12")
	e.clickSel("[data-table-page-of] [data-col-add]")
	e.tb5Cell("input[data-row='0'][data-col='1']", "10")
	e.clickSel("[data-table-page-of] [data-row-add]")
	e.tb5Cell("input[data-row='1'][data-col='0']", "13")
	e.tb5Cell("input[data-row='1'][data-col='1']", "11")
	e.save()
	raw, _ := os.ReadFile(yml)
	m := regexp.MustCompile(`(?m)^\s+table: (tables/\S+\.csv)\s*$`).FindSubmatch(raw[strings.Index(string(raw), "surrender_charge_per_1000:"):])
	if m == nil {
		t.Fatalf("the field does not name the new table:\n%s", raw)
	}
	csv := filepath.Join(e.td, string(m[1]))
	body, _ := os.ReadFile(csv)
	if tableBody(t, body) != "issue_age,policy_year,rate\n35,1,12\n35,2,10\n36,1,13\n36,2,11\n" {
		t.Errorf("the table written: %q", body)
	}
	tbl, err := assumptions.LoadSurrenderChargeCSV(csv)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		age, year int
		want      float64
	}{{35, 2, 10}, {36, 1, 13}, {36, 3, 0}} {
		if x, ok := tbl.Per1000(c.age, c.year); !ok || x != c.want {
			t.Errorf("(%d, %d): %v %v, want %v", c.age, c.year, x, ok, c.want)
		}
	}
	e.noErrors("new surrender charge table")
}

// The shipped surrender charge table opens on the generic page (the old
// read only fixed shape is gone) and a cell edited is saved to the file in
// the standard form, every other row kept as written.
func TestTB5SurrenderChargeEditSave(t *testing.T) {
	e := newEnv(t)
	csv := filepath.Join(e.td, "ul_sc_per_1000.csv")
	before, _ := os.ReadFile(csv)
	e.open("/product/ul/features/table:universal_life.surrender_charge_per_1000.table")
	e.wait(`!!document.querySelector("[data-table-page-of] input[data-index-cell]") && !!document.querySelector("[data-table-page-of] [data-col-index]")`)
	if s := e.tb5Shape(); s.Format != "generic" || s.Rows != "issue_age" || s.Cols != "policy_year" || s.ReadOnly {
		t.Fatalf("the surrender charge table %+v", s)
	}
	var first string
	e.js(`document.querySelector("[data-table-page-of] input[data-row='0'][data-col='0']").value`, &first)
	if first != "15.00" {
		t.Fatalf("issue age 0, year 1 reads %q", first)
	}
	e.tb5Cell("input[data-row='0'][data-col='0']", "16.00")
	e.save()
	after, _ := os.ReadFile(csv)
	want := strings.Replace(string(before), "issue_age,policy_year,rate\n0,1,15.00\n", "issue_age,policy_year,rate\n0,1,16.00\n", 1)
	if tableBody(t, after) != tableBody(t, []byte(want)) {
		t.Errorf("the file written differs from the one edit:\n%.200s", after)
	}
	if tbl, err := assumptions.LoadSurrenderChargeCSV(csv); err != nil {
		t.Error(err)
	} else if x, _ := tbl.Per1000(0, 1); x != 16 {
		t.Errorf("issue age 0, year 1 loads as %v", x)
	}
	e.noErrors("surrender charge edit")
}

// tb5RatePremium sets the term line's premium to a rate per 1,000 from the
// shipped premium rate table (a standard table: sex, smoker, issue age).
func tb5RatePremium(e *env) string {
	e.t.Helper()
	file := filepath.Join(e.td, "liability_assumptions_term.yaml")
	raw, _ := os.ReadFile(file)
	os.WriteFile(file, append(raw, []byte("premium:\n  type: rate_per_1000\n  rate_table: term_premium_rates.csv\n  policy_fee_annual: 60\n")...), 0o644)
	return file
}

// A second moved input, premium rates per 1,000: its table opens on the
// generic page (Varies by its key columns, a switch per value), an edit is
// saved to the file; New table starts by issue age × policy year and is
// saved as a standard table the field then names.
func TestTB5PremiumRatesEditAndNew(t *testing.T) {
	e := newEnv(t)
	yml := tb5RatePremium(e)
	csv := filepath.Join(e.td, "term_premium_rates.csv")
	before, _ := os.ReadFile(csv)
	e.open("/product/term/premiums/table:premium.rate_table")
	e.wait(`!!document.querySelector("[data-table-page-of] input[data-index-cell]") && !!document.querySelector("[data-table-page-of] [data-values-switch]")`)
	var keys []string
	e.js(`[...document.querySelectorAll("[data-table-page-of] [data-varies-key]")].map(x => x.dataset.variesKey)`, &keys)
	if s := e.tb5Shape(); s.Format != "generic" || s.Rows != "issue_age" || s.Cols != "" || strings.Join(keys, ",") != "sex,smoker" ||
		!strings.Contains(s.Past, "Issue age: outside the rows the run stops") {
		t.Fatalf("the premium rate table %+v, varies by %v", s, keys)
	}
	var cell string
	e.js(`document.querySelector("[data-table-page-of] input[data-row='0'][data-col='0']").value`, &cell)
	e.tb5Cell("input[data-row='0'][data-col='0']", "9.99")
	e.save()
	after, _ := os.ReadFile(csv)
	if strings.Count(tableBody(t, after), "\n") != strings.Count(tableBody(t, before), "\n") || !strings.Contains(string(after), ",9.99\n") || string(after) == string(before) {
		t.Errorf("the edit was not saved to the file (%q, now 9.99):\n%.300s", cell, after)
	}
	if _, err := assumptions.LoadPremiumRateCSV(csv); err != nil {
		t.Error(err)
	}

	e.open("/product/term/premiums/table:premium.rate_table?new=1")
	e.wait(`!!document.querySelector("[data-table-page-of] [data-shape-rows]")`)
	e.typeIn("select[data-shape-rows]", "issue_age")
	e.typeIn("select[data-shape-cols]", "policy_year")
	if s := e.tb5Shape(); s.Rows != "issue_age" || s.Cols != "policy_year" {
		t.Fatalf("a new premium rate table %+v", s)
	}
	e.tb5Cell("input[data-index-cell][data-row='0']", "30")
	e.tb5Cell("input[data-row='0'][data-col='0']", "1.5")
	e.save()
	raw, _ := os.ReadFile(yml)
	m := regexp.MustCompile(`(?m)^\s+rate_table: (tables/\S+\.csv)\s*$`).FindSubmatch(raw)
	if m == nil {
		t.Fatalf("the field does not name the new table:\n%s", raw)
	}
	body, _ := os.ReadFile(filepath.Join(e.td, string(m[1])))
	if tableBody(t, body) != "issue_age,policy_year,rate\n30,1,1.5\n" {
		t.Errorf("the new table: %q", body)
	}
	if _, err := assumptions.LoadPremiumRateCSV(filepath.Join(e.td, string(m[1]))); err != nil {
		t.Error(err)
	}
	e.noErrors("premium rates")
}

// A GLWB withdrawal table opens on the generic page: rows by attained age,
// columns by years waited, both typed in (TB5: no more read only fixed
// shape), each index holding past its rows.
func TestTB5GLWBTableGeneric(t *testing.T) {
	e := newEnv(t)
	os.WriteFile(filepath.Join(e.td, "glwb_wd.csv"), []byte("attained_age,years_waited,rate\n65,0,0.05\n65,1,0.055\n66,0,0.05\n66,1,0.055\n"), 0o644)
	e.open("/product/fda/mortality/table:account_value.contract.glwb.withdrawal_pct_table?file=glwb_wd.csv")
	e.wait(`!!document.querySelector("[data-table-page-of] input[data-index-cell]")`)
	if s := e.tb5Shape(); s.Format != "generic" || s.Rows != "attained_age" || s.Cols != "years_waited" || s.ReadOnly || s.Past != "Holds the last row" {
		t.Errorf("the GLWB table %+v", s)
	}
	e.noErrors("GLWB table")
}

// New table on the mortality table (select and ultimate, which keeps its
// own layout): the page asks for the issue ages and the select years and
// draws the blank grid, issue ages × durations, then ultimate; Save writes
// it through the format's writer as a new file beside the assumptions
// file, the field then naming it, and the loader reads it.
func TestTB5MortalityNewTable(t *testing.T) {
	e := newEnv(t)
	yml := filepath.Join(e.td, "liability_assumptions_term.yaml")
	e.open("/product/term/mortality")
	e.openMenu(`[id="field-mortality.table"]`)
	e.clickSel(".kmenu button[data-value=drawer]")
	e.wait(`!!document.querySelector(".kdrawer [data-drawer-new]")`)
	e.clickSel(".kdrawer [data-drawer-new]")
	e.wait(`location.hash.endsWith("table:mortality.table?new=1") && !!document.querySelector("[data-shape-rows]")`)
	tgSelectUltimate(t, e)
	e.save()
	raw, _ := os.ReadFile(yml)
	m := regexp.MustCompile(`(tables/[^,}\s]+\.csv)`).FindSubmatch(raw[strings.Index(string(raw), "mortality:"):])
	if m == nil {
		t.Fatalf("the field does not name the new table:\n%s", raw)
	}
	csv := filepath.Join(e.td, string(m[1]))
	body, _ := os.ReadFile(csv)
	if tableBody(t, body) != "issue_age,policy_year,rate\n40,1,0.001\n40,2,0.002\n40,3,0.003\n41,1,0.0011\n41,2,0.0021\n41,3,0.0031\n" {
		t.Errorf("the table written: %q", body)
	}
	tbl, err := assumptions.LoadSelectUltimateCSV(csv)
	if err != nil {
		t.Fatal(err)
	}
	if q := tbl.Qx(41, 2); q != 0.0021 {
		t.Errorf("q(41, duration 2) = %v", q)
	}
	e.noErrors("new mortality table")
}

// A field on a moved table some policies find no row in (D10, D12): a
// premium rate table with male rows only turns the field amber, its "!"
// and tooltip saying how many policies miss and what they run at; the
// table's page has its one quiet coverage line.
func TestTB5PremiumRatesAmber(t *testing.T) {
	e := newEnv(t)
	src, _ := os.ReadFile(filepath.Join(e.td, "term_premium_rates.csv"))
	var male []string
	for i, l := range strings.Split(strings.TrimRight(string(src), "\n"), "\n") {
		if i == 0 || strings.HasPrefix(l, "M,") {
			male = append(male, l)
		}
	}
	os.WriteFile(filepath.Join(e.td, "tb5_rates_m.csv"), []byte(strings.Join(male, "\n")+"\n"), 0o644)
	file := filepath.Join(e.td, "liability_assumptions_term.yaml")
	raw, _ := os.ReadFile(file)
	os.WriteFile(file, append(raw, []byte("premium:\n  type: rate_per_1000\n  rate_table: tb5_rates_m.csv\n  policy_fee_annual: 60\n")...), 0o644)
	// The term line's records: 4 of its 12 are female.
	e.open("/product/term/premiums")
	e.wait(`!!document.querySelector("[id='field-premium.rate_table'] .num.warn")`)
	var st struct{ Warn, Words string }
	e.js(`(() => { const n = document.querySelector("[id='field-premium.rate_table'] .num.warn"); return { Warn: n.dataset.warn, Words: n.querySelector("[data-warn-words]").textContent }; })()`, &st)
	if st.Warn != "4" || !strings.Contains(st.Words, "4 of 12 policies find no row in tb5_rates_m.csv") || !strings.Contains(st.Words, "They run at this input's default") {
		t.Errorf("the amber field %+v", st)
	}
	e.open("/product/term/premiums/table:premium.rate_table")
	e.wait(`(() => { const q = document.querySelector("[data-table-coverage]"); return !!q && !q.hidden; })()`)
	var line string
	e.js(`document.querySelector("[data-table-coverage]").textContent`, &line)
	if !strings.Contains(line, "4 of 12 policies find no row in this table") {
		t.Errorf("the coverage line %q", line)
	}
	e.noErrors("amber premium rates")
}

// Interpolate on a moved table (TB5, D8): the surrender charge's page
// offers it (its issue age), Save writes the key as {file, between:
// interpolate}, and the field and page read it back.
func TestTB5SurrenderChargeInterpolate(t *testing.T) {
	e := newEnv(t)
	yml := filepath.Join(e.td, "liability_assumptions_ul.yaml")
	e.open("/product/ul/features/table:universal_life.surrender_charge_per_1000.table")
	e.wait(`!!document.querySelector("[data-table-page-of] [data-shape-between]")`)
	e.typeIn("[data-shape-between]", "interpolate")
	e.save()
	raw, _ := os.ReadFile(yml)
	if !regexp.MustCompile(`(?m)^\s+table: \{file: "?ul_sc_per_1000\.csv"?, between: "?interpolate"?\}\s*$`).Match(raw) {
		t.Fatalf("the key is not {file, between}:\n%s", raw[strings.Index(string(raw), "surrender_charge_per_1000"):][:120])
	}
	if _, err := assumptions.LoadBasis(yml); err != nil {
		t.Errorf("the saved file does not load: %v", err)
	}
	e.open("/product/ul/features/table:universal_life.surrender_charge_per_1000.table")
	e.wait(`!!document.querySelector("[data-table-page-of] [data-shape-between]")`)
	var got string
	e.js(`document.querySelector("[data-shape-between]").value`, &got)
	if got != "interpolate" {
		t.Errorf("read back between %q", got)
	}
	e.open("/product/ul/features/surrender")
	e.wait(`!!document.querySelector("[id='field-universal_life.surrender_charge_per_1000.table'] .num")`)
	var shown string
	e.js(`(() => { const n = document.querySelector("[id='field-universal_life.surrender_charge_per_1000.table'] .num"); const i = n.querySelector("input"); return i ? i.value : n.textContent; })()`, &shown)
	if !strings.Contains(shown, "ul_sc_per_1000") || strings.Contains(shown, "object") {
		t.Errorf("the field shows %q", shown)
	}
	e.save()
	if after, _ := os.ReadFile(yml); string(after) != string(raw) {
		t.Errorf("Save with no edit moved the file:\n%s", after[strings.Index(string(after), "surrender_charge_per_1000"):][:120])
	}
	e.noErrors("interpolate")
}
