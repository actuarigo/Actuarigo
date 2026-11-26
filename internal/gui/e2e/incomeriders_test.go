//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Lifetime income riders (SPEC_V10): an FDA's GLWB block on the product
// page as a list of designs, each held by the policies whose glwb_rider
// code is matched to it, with a None row; the benefit base switches; the
// fee's base and years; the withdrawal share's age table.

const incomeProjection = `valuation_date: 2026-01-31
horizon_years: 50
time_step: monthly
lines_of_business:
  - {name: fdatwo, product: fda, inforce: e2e_glwb_codes.csv, inforce_layout: inforce/e2e_glwb_codes.yaml, assumptions: e2e_glwb_two.yaml}
  - {name: fdaone, product: fda, inforce: modelpoints_fda_glwb.csv, inforce_layout: inforce/actuarigo_fda_glwb.yaml, assumptions: fda_glwb.yaml}
`

// incomeCodes are the admin codes of the fixture's five records: two
// INC7, one INC5, one blank, one matched to none.
var incomeCodes = []string{"G7", "G5", "", "NO", "G7"}

// incomeEnv writes two designs over the FDA fixture, its records with an
// admin rider code each and a layout matching the codes.
func incomeEnv(t *testing.T) *env {
	e := newEnvWith(t, incomeProjection)
	write := func(name, text string) {
		if err := os.WriteFile(filepath.Join(e.td, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("e2e_glwb_two.yaml", `format_version: 3
extends: liability_assumptions_fda.yaml
basis_name: fda_glwb_two
account_value:
  contract:
    glwb:
      - name: INC5
        withdrawal_pct_by_age: [{age: 50, value: 0.035}, {age: 60, value: 0.045}]
        utilisation_by_policy_year: [0.0, 0.10, 0.20]
        fee_pct: 0.0100
      - name: INC7
        roll_up: {rate: 0.07, type: compound, years: 10}
        withdrawal_pct_by_age: [{age: 50, value: 0.04}, {age: 65, value: 0.05}]
        utilisation_by_age: [{age: 65, value: 0.5}, {age: 70, value: 1}]
        fee_pct: 0.0120
`)
	raw, err := os.ReadFile(filepath.Join(e.td, "modelpoints_fda_glwb.csv"))
	if err != nil {
		t.Fatal(err)
	}
	rows := strings.Split(strings.TrimSpace(string(raw)), "\n")
	var b strings.Builder
	b.WriteString(rows[0] + ",rider\n")
	for i, r := range rows[1:] {
		// The fixture's started records give glwb_ values: a blank or none
		// code holds no rider, and may give none.
		code := incomeCodes[i%len(incomeCodes)]
		if code == "" || code == "NO" {
			cells := strings.Split(r, ",")
			n := len(cells)
			cells[n-3], cells[n-2], cells[n-1] = "", "N", ""
			r = strings.Join(cells, ",")
		}
		b.WriteString(r + "," + code + "\n")
	}
	write("e2e_glwb_codes.csv", b.String())
	lay, err := os.ReadFile(filepath.Join(e.td, "inforce/actuarigo_fda_glwb.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	write("inforce/e2e_glwb_codes.yaml", string(lay)+"  glwb_rider: {column: rider, values: {G5: INC5, G7: INC7, NO: none}}\n")
	return e
}

const irBlock = `[data-income-riders='account_value.contract.glwb']`

// TestIncomeRiders: an FDA's Riders page (UI01_4c) lists its designs, each
// with the policies whose glwb_rider code is matched to it, and the
// read-back; a design's sub-page draws its keys as kit rows in Benefit
// base, Income, Fee and Policyholder behavior; an edit is saved.
func TestIncomeRiders(t *testing.T) {
	e := incomeEnv(t)
	e.open("/product/fdatwo/riders")
	e.wait(`(() => { const r = document.querySelector("` + irBlock + ` a.row[data-item='INC7'] small"); return r && r.textContent !== ""; })()`)
	var got struct {
		Master bool
		Items  []string
		States []string
		Line   string
	}
	e.js(`(() => ({ Master: !!document.querySelector("[data-master='glwb']"),
		Items: [...document.querySelectorAll("`+irBlock+` a.row")].map((r) => r.dataset.item),
		States: [...document.querySelectorAll("`+irBlock+` a.row .val")].map((r) => r.textContent),
		Line: document.querySelector("`+irBlock+` a.row[data-item='INC7'] small").textContent }))()`, &got)
	if !got.Master {
		t.Error("no master switch on Riders")
	}
	if strings.Join(got.Items, ",") != "INC5,INC7" {
		t.Errorf("designs %v", got.Items)
	}
	if strings.Join(got.States, ",") != "1 policy,2 policies" {
		t.Errorf("held by %v", got.States)
	}
	if !strings.Contains(got.Line, "roll-up 7%") {
		t.Errorf("INC7's line %q", got.Line)
	}
	e.screenshot("UI01_4c_fda_income_riders")

	e.open("/product/fdatwo/riders/1")
	e.wait(`!!document.querySelector(".kincome[data-design='INC7'] [data-row='fee_pct'] input")`)
	var sub struct {
		Groups []string
		Rows   []string
	}
	e.js(`(() => ({ Groups: [...document.querySelectorAll(".kincome .kgroup .gh")].map((g) => g.textContent), Rows: [...document.querySelectorAll(".kincome [data-row]")].map((r) => r.dataset.row) }))()`, &sub)
	if strings.Join(sub.Groups, "|") != "Benefit base|Income|Fee|Policyholder behavior|Read-back" {
		t.Errorf("groups %v", sub.Groups)
	}
	for _, k := range []string{"name", "roll_up.rate", "withdrawal_pct", "withdrawal_pct_by_age", "fee_pct", "fee_base", "utilisation", "utilisation_by_age", "lapse_factor_by_moneyness"} {
		if !strings.Contains(","+strings.Join(sub.Rows, ",")+",", ","+k+",") {
			t.Errorf("no %s row: %v", k, sub.Rows)
		}
	}
	e.typeIn(".kincome [data-row='fee_pct'] input", "0.0150")
	e.save()
	if raw := e.readFile("e2e_glwb_two.yaml"); !strings.Contains(raw, "fee_pct: 0.015") || !strings.Contains(raw, "fee_pct: 0.01\n") {
		t.Errorf("the saved designs:\n%s", raw)
	}
	e.noErrors("income riders")
}

// TestIncomeRiderFIA: an FIA with no lifetime income rider: the master
// switch on gives one rider every policy holds; its page; Save writes the
// GLWB block.
func TestIncomeRiderFIA(t *testing.T) {
	e := newEnv(t)
	e.open("/product/fia/riders")
	e.wait(`!!document.querySelector("[data-master='glwb'] input")`)
	e.js(`(() => { const i = document.querySelector("[data-master='glwb'] input"); if (!i.checked) i.click(); return true; })()`, nil)
	// On, the product has one rider every policy holds; its page.
	e.wait(`!!document.querySelector("[data-income-riders='fixed_indexed_annuity.contract.glwb'] a.row[data-item='Every policy']")`)
	e.js(`(() => { document.querySelector("[data-income-riders='fixed_indexed_annuity.contract.glwb'] a.row[data-item='Every policy']").click(); return true; })()`, nil)
	e.wait(`/\/riders\/0$/.test(location.hash) && !!document.querySelector(".kincome [data-row='fee_pct'] input")`)
	e.typeIn(".kincome [data-row='fee_pct'] input", "0.01")
	e.screenshot("UI01_4c_fia_income_rider")
	e.save()
	raw := e.readFile("liability_assumptions_fia.yaml")
	if !strings.Contains(raw, "glwb:") || !strings.Contains(raw, "fee_pct: 0.01") || !strings.Contains(raw, "withdrawal_pct_by_age") {
		t.Errorf("the saved FIA:\n%s", raw)
	}
	e.open("/product/fia/riders")
	e.wait(`!!document.querySelector("[data-income-riders='fixed_indexed_annuity.contract.glwb'] a.row[data-item='Every policy']")`)
	e.screenshot("UI01_4c_fia_riders")
	e.noErrors("FIA income rider")
}

// An income rider's tables by age are the standard field with a By
// attained age source (UI04): the menu says the age is the attained age,
// not the issue age; on Table, opening its table page (TB3); Value one share at
// every age, saved as [{age: 0, value}].
func TestIncomeRiderByAttainedAge(t *testing.T) {
	e := newEnv(t)
	e.open("/product/fia/riders")
	e.wait(`!!document.querySelector("[data-master='glwb'] input")`)
	e.js(`(() => { const i = document.querySelector("[data-master='glwb'] input"); if (!i.checked) i.click(); return true; })()`, nil)
	e.wait(`!!document.querySelector("[data-income-riders='fixed_indexed_annuity.contract.glwb'] a.row[data-item='Every policy']")`)
	e.js(`(() => { document.querySelector("[data-income-riders='fixed_indexed_annuity.contract.glwb'] a.row[data-item='Every policy']").click(); return true; })()`, nil)
	const fld = `.kincome [data-row='withdrawal_pct_by_age'] .num[data-source]`
	e.wait(`!!document.querySelector(` + jsString(fld) + `)`)
	// TB3: the steps by age are a Table, its index the attained age in its
	// words, the field opening its table page.
	var f struct{ Source, Text, Href string }
	e.js(`(() => { const n = document.querySelector(`+jsString(fld)+`); const a = n.querySelector("a[data-table-open]"); return { Source: n.dataset.source, Text: n.querySelector(".txt").textContent, Href: a ? a.getAttribute("href") : "" }; })()`, &f)
	if f.Source != "table" || !strings.HasPrefix(f.Text, "By attained age at the first withdrawal · 1 step from 65") || f.Href != "#/product/fia/riders/table:fixed_indexed_annuity.contract.glwb.withdrawal_pct_by_age" {
		t.Errorf("the withdrawal %% by age: %+v", f)
	}
	e.clickSel(fld + " .src")
	e.wait(`!!document.querySelector(".kmenu button[data-value='value']")`)
	if e.has(".kmenu button[data-value='grid']") {
		t.Error("a grid entry in the menu")
	}
	e.clickSel(".kmenu button[data-value='value']")
	e.wait(`document.querySelector(` + jsString(fld) + `).dataset.source === "value"`)
	e.save()
	raw := e.readFile("liability_assumptions_fia.yaml")
	if !strings.Contains(raw, "withdrawal_pct_by_age: [{age: 0, value: 0.05}]") && !strings.Contains(raw, "- {age: 0, value: 0.05}") && !strings.Contains(raw, "age: 0") {
		t.Errorf("the saved withdrawal %% by age:\n%s", raw)
	}
	e.noErrors("by attained age")
}
