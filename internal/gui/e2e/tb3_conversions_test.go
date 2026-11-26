//go:build e2e

package e2e

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// TB3 (TB3_standard_field_conversions): the grid
// entries left the source menu (D1) and every list by year on a standard
// field is a Table, its shape the field's text, opening its table page
// (D5). Opened there and saved with no edit, the file is byte-identical
// (D6); edited, the list key is written in its own form.

// listField is a list field's state: its source, its text, the page it
// opens and whether it is purple (D11).
type listField struct {
	Source, Text, Href string
	Linked, Grid       bool
}

func (e *env) listField(sel string) listField {
	e.t.Helper()
	e.wait(`!!document.querySelector(` + jsString(sel+" .num[data-source]") + `)`)
	var f listField
	e.js(`(() => { const s = document.querySelector(`+jsString(sel)+`); const n = s.querySelector(".num[data-source]"); const a = n.querySelector("a[data-table-open]");
		return { Source: n.dataset.source, Text: (n.querySelector(".txt") || {}).textContent || "", Href: a ? a.getAttribute("href") : "", Linked: n.classList.contains("linked"),
			Grid: !!s.querySelector(".ksheet, [data-by-year], [data-grid-of]") }; })()`, &f)
	return f
}

// menuTop is the source menu's own entries (not a flyout's), as menuText
// gives them.
func (e *env) menuTop(sel string) string {
	e.t.Helper()
	e.openMenu(sel)
	var text string
	e.js(`[...document.querySelectorAll(".kmenu:not(.kflyout) > .kmitems > button .kml")].map((x) => x.textContent).join("|")`, &text)
	e.js(`(document.querySelectorAll(".kmenu").forEach((m) => m.remove()), true)`, nil)
	return text
}

// untouched opens the field's table page from the field itself, saves it
// with no edit and reports whether file is byte-identical.
func (e *env) untouched(sel, file string) bool {
	e.t.Helper()
	before, _ := os.ReadFile(file)
	e.clickSel(sel + " a[data-table-open]")
	e.wait(`!!document.querySelector("[data-table-page-of] [data-index-cell]")`)
	e.save()
	after, _ := os.ReadFile(file)
	return bytes.Equal(before, after)
}

// A lapse product's base rates, a list by policy year per plan (the pivot
// by plan, D9): a Table that varies by plan, opening its table page; there
// a switch per plan and Any other plan, the shape kept; saved with no edit
// the file is byte-identical; a value edited, rates_by_policy_year keeps
// its form, the other plan's list as it was.
func TestLapseRatesOnTablePage(t *testing.T) {
	e := newEnv(t)
	file := filepath.Join(e.td, "liability_assumptions_term.yaml")
	sel := "[id='field-lapse.rates_by_policy_year']"
	e.open("/product/term/lapse")
	f := e.listField(sel)
	if f.Source != "table" || f.Text != "By policy year · varies by plan" || !f.Linked || f.Grid || f.Href != "#/product/term/lapse/table:lapse.rates_by_policy_year" {
		t.Errorf("the lapse rates: %+v", f)
	}
	if got := e.menuTop(sel); got != "Default|Value|In-force column|Table…|Varies by…" {
		t.Errorf("the menu %q", got)
	}
	e.screenshot("tb3_term_lapse")
	if !e.untouched(sel, file) {
		t.Error("the table page saved with no edit changed the file")
	}
	e.wait(`!!document.querySelector("[data-shape-keys]") && !!document.querySelector("[data-values-switch]")`)
	var page struct {
		Switch []string
		Keys   string
		Rows   []string
	}
	e.js(`({ Switch: [...document.querySelectorAll("[data-values-switch] .seg label")].map(l => l.textContent), Keys: document.querySelector("[data-shape-keys]").textContent,
		Rows: [...document.querySelectorAll("[data-index-cell]")].map(i => i.value) })`, &page)
	if strings.Join(page.Switch, "|") != "T10|Any other plan" || !strings.HasPrefix(page.Keys, "plan") || strings.Join(page.Rows, ",") != "1,2,3,4" {
		t.Errorf("the table page: %+v", page)
	}
	e.screenshot("tb3_term_lapse_table")
	// T10's year 2 edited: only its list moves.
	e.typeIn("[data-table-page-of] input[data-row='1'][data-col='0']", "0.09")
	e.save()
	raw, _ := os.ReadFile(file)
	if !strings.Contains(string(raw), "{plan: T10, value: [0.1, 0.09, 0.06, 0.05]}") || !strings.Contains(string(raw), "{value: [0.08, 0.06, 0.05, 0.04, 0.035, 0.03]}") {
		t.Errorf("saved:\n%s", raw)
	}
	if _, err := assumptions.LoadBasis(file); err != nil {
		t.Errorf("the saved file does not load: %v", err)
	}
	e.noErrors("lapse rates on the table page")
}

// The premium multiple by policy year, withdrawals by policy year and an
// asset class's CPR by loan year: each a Table, opening its table page,
// saved there with no edit byte-identical.
func TestListsOnTablePage(t *testing.T) {
	e := newEnv(t)
	term := filepath.Join(e.td, "liability_assumptions_term.yaml")
	raw, _ := os.ReadFile(term)
	os.WriteFile(term, []byte(string(raw)+"\npremium:\n  scale_by_policy_year: [1, 1, 1, 1, 1, 1.6]\n"), 0o644)
	e.open("/product/term/premiums")
	sel := "[id='field-premium.scale_by_policy_year']"
	if f := e.listField(sel); f.Source != "table" || f.Text != "By policy year · 2 steps" || !f.Linked || f.Grid {
		t.Errorf("the premium multiple: %+v", f)
	}
	e.screenshot("tb3_term_premiums")
	if !e.untouched(sel, term) {
		t.Error("the premium multiple's page saved with no edit changed the file")
	}

	fda := filepath.Join(e.td, "liability_assumptions_fda.yaml")
	e.open("/product/fda/withdrawals")
	sel = "[data-withdrawals=grid]"
	if f := e.listField(sel); f.Source != "table" || f.Text != "By policy year · 2 years" || !f.Linked || f.Grid ||
		f.Href != "#/product/fda/withdrawals/table:account_value.contract.partial_withdrawal_by_policy_year" {
		t.Errorf("the withdrawals: %+v", f)
	}
	e.screenshot("tb3_fda_withdrawals")
	if !e.untouched(sel, fda) {
		t.Error("the withdrawals' page saved with no edit changed the file")
	}
	e.noErrors("lists on the table page")

	c, model := newClassesEnv(t)
	cml := filepath.Join(model, "assets", "mortgage_assumptions.yaml")
	c.classPageReady("Commercial mortgage loans", "prepayments")
	sel = `[id="field-prepayment.cpr"]`
	if f := c.listField(sel); f.Source != "table" || f.Text != "By loan year · 3 years" || !f.Linked || f.Grid {
		t.Errorf("the CPR: %+v", f)
	}
	if got := c.menuTop(sel); got != "Default|Value|In-force column|Table…|Varies by…" {
		t.Errorf("the CPR's menu %q", got)
	}
	c.screenshot("tb3_cml_prepayments")
	if !c.untouched(sel, cml) {
		t.Error("the CPR's page saved with no edit changed the file")
	}
	var rows []string
	// The page is drawn again after Save: its cells once there.
	c.wait(`document.querySelectorAll("[data-index-cell]").length > 0`)
	c.js(`[...document.querySelectorAll("[data-index-cell]")].map(i => i.value)`, &rows)
	if strings.Join(rows, ",") != "0,1,2" {
		t.Errorf("the CPR's loan ages %v", rows)
	}
	c.screenshot("tb3_cml_cpr_table")
	c.noErrors("CPR on the table page")
}

// An asset class's default multiplier by projection year: the five
// entries (In-force column and Varies by… disabled, saying why; Table…
// its own list only: a file picked cannot be used); a list is a Table.
func TestMultiplierFiveEntries(t *testing.T) {
	e, model := newClassesEnv(t)
	bonds := filepath.Join(model, "assets", "bonds_assumptions.yaml")
	if raw, err := os.ReadFile(bonds); err == nil && !strings.Contains(string(raw), "scalar_by_projection_year") {
		os.WriteFile(bonds, []byte(strings.Replace(string(raw), "defaults:\n", "defaults:\n  scalar_by_projection_year: [1, 1.2, 1.1]\n", 1)), 0o644)
	}
	e.classPageReady("Bonds", "credit")
	sel := `[id="field-defaults.scalar_by_projection_year"]`
	if got := e.menuTop(sel); got != "Default|Value|In-force column|Table…|Varies by…" {
		t.Errorf("the multiplier's menu %q", got)
	}
	e.screenshot("tb3_bonds_credit")
	if f := e.listField(sel); f.Source != "table" || f.Text != "By projection year · 3 years" || !f.Linked || f.Grid {
		t.Errorf("the multiplier: %+v", f)
	}
	e.noErrors("multiplier")
}

// A traditional product's face multiple by policy year (the death
// benefit's Set by policy year): a Table opening its table page; saved
// there with no edit byte-identical; one value edited, the list written
// back in place in the death benefit.
func TestFaceMultipleOnTablePage(t *testing.T) {
	e := newEnv(t)
	file := filepath.Join(e.td, "liability_assumptions_term.yaml")
	raw, _ := os.ReadFile(file)
	os.WriteFile(file, append(raw, []byte("\ndeath_benefit: {face_by_policy_year: [1, 0.9, 0.8]}\n")...), 0o644)
	e.open("/product/term?s=field-death_benefit")
	sel := `[id="field-death_benefit"] [data-part="face_by_policy_year"]`
	if f := e.listField(sel); f.Source != "table" || f.Text != "By policy year · 3 years" || !f.Linked || f.Href != "#/product/term/features/table:death_benefit.face_by_policy_year" || e.has(sel+" [data-ranges]") {
		t.Errorf("the face multiple: %+v", f)
	}
	e.screenshot("tb3_term_face")
	if !e.untouched(sel, file) {
		t.Error("the face multiple's page saved with no edit changed the file")
	}
	e.typeIn("[data-table-page-of] input[data-row='1'][data-col='0']", "0.85")
	e.save()
	text, _ := os.ReadFile(file)
	if !strings.Contains(string(text), "face_by_policy_year: [1, 0.85, 0.8]") {
		t.Errorf("saved:\n%s", text)
	}
	if _, err := assumptions.LoadBasis(file); err != nil {
		t.Errorf("the saved file does not load: %v", err)
	}
	e.noErrors("face multiple")
}

// A secondary guarantee's shadow-account charges by policy year and its
// COI rates by attained age: each a Table opening its table page by the
// guarantee's place; saved there with no edit byte-identical; one value
// edited, written back inline in the key's own form.
func TestGuaranteeListsOnTablePage(t *testing.T) {
	e := newEnv(t)
	p := filepath.Join(e.td, "liability_assumptions_ulsg.yaml")
	raw, _ := os.ReadFile(p)
	const coi = "      coi: {table: ulsg_coi.csv, scalar: 1.0}\n"
	if !strings.Contains(string(raw), coi) {
		t.Fatal("not the ULSG fixture this test knows")
	}
	os.WriteFile(p, []byte(strings.Replace(string(raw), coi, "      coi_by_attained_age: {start_age: 40, rates: [1, 1.2, 1.5]}\n", 1)), 0o644)
	e.open("/product/ulsg/features/secondary_guarantees")
	e.wait(`!!document.querySelector(` + jsString(sgItem("nlg")) + `)`)
	e.openGuarantee("nlg")
	load := sgItem("nlg") + " [data-group-row='premium_load']"
	if f := e.listField(load); f.Source != "table" || f.Text != "By policy year · 2 years" || !f.Linked || f.Grid ||
		f.Href != "#/product/ulsg/features/table:universal_life.secondary_guarantees[0].premium_load_by_policy_year" {
		t.Errorf("the shadow premium load: %+v", f)
	}
	e.screenshot("tb3_ulsg_guarantee")
	if !e.untouched(load, p) {
		t.Error("the shadow premium load's page saved with no edit changed the file")
	}
	e.typeIn("[data-table-page-of] input[data-row='1'][data-col='0']", "0.04")
	e.save()
	if text, _ := os.ReadFile(p); !strings.Contains(string(text), "premium_load_by_policy_year: [0.1, 0.04]") {
		t.Errorf("saved:\n%s", text)
	}

	e.open("/product/ulsg/features/secondary_guarantees")
	e.wait(`!!document.querySelector(` + jsString(sgItem("nlg")) + `)`)
	e.openGuarantee("nlg")
	e.clickSel(sgItem("nlg") + ` [data-sg-charges] [data-edit='coi']`)
	ages := sgItem("nlg") + " [data-panel='coi'] [data-table-key]"
	if f := e.listField(ages); f.Source != "table" || f.Text != "By attained age · 3 ages from 40" || !f.Linked ||
		f.Href != "#/product/ulsg/features/table:universal_life.secondary_guarantees[0].coi_by_attained_age" || e.has(sgItem("nlg")+" [data-panel='coi'] [data-ranges]") {
		t.Errorf("the shadow COI by age: %+v", f)
	}
	e.screenshot("tb3_ulsg_guarantee_coi")
	if !e.untouched(ages, p) {
		t.Error("the shadow COI's page saved with no edit changed the file")
	}
	var rows []string
	e.wait(`document.querySelectorAll("[data-table-page-of] [data-index-cell]").length >= 3`) // the table page's cells, drawn after its read-back
	e.js(`[...document.querySelectorAll("[data-index-cell]")].map(i => i.value)`, &rows)
	if strings.Join(rows, ",") != "40,41,42" {
		t.Errorf("the COI's ages %v", rows)
	}
	e.typeIn("[data-table-page-of] input[data-row='2'][data-col='0']", "1.6")
	e.save()
	text, _ := os.ReadFile(p)
	// Its own form, {start_age, rates} (the emitter orders a map's keys).
	if !strings.Contains(string(text), "coi_by_attained_age: {rates: [1, 1.2, 1.6], start_age: 40}") && !strings.Contains(string(text), "coi_by_attained_age: {start_age: 40, rates: [1, 1.2, 1.6]}") {
		t.Errorf("saved:\n%s", text)
	}
	if _, err := assumptions.LoadBasis(p); err != nil {
		t.Errorf("the saved file does not load: %v", err)
	}
	e.noErrors("guarantee lists")
}

// A list that is a rule's value among several (the face multiple of plan
// T10's rule, the cash value's share of face of each rule): a Table
// opening its table page by the rule's place (death_benefit[0]...); saved
// there with no edit byte-identical; one value edited, written back in
// that rule's own form, the other rule as it was.
func TestRuleListsOnTablePage(t *testing.T) {
	e := newEnv(t)
	file := filepath.Join(e.td, "liability_assumptions_term.yaml")
	raw, _ := os.ReadFile(file)
	os.WriteFile(file, append(raw, []byte("\ndeath_benefit:\n  - {plan: T10, value: {face_by_policy_year: [1, 0.9, 0.8]}}\n  - {value: {face_growth: {basis: simple}}}\n"+
		"cash_values:\n  - {plan: T10, value: {pct_of_face: {by_policy_year: [0, 0.1, 0.2]}}}\n  - {value: {pct_of_face: {by_policy_year: [0, 0.05]}}}\n")...), 0o644)
	e.open("/product/term?s=field-death_benefit")
	face := `[id="field-death_benefit"] [data-face] [data-part="face_by_policy_year"]`
	f := e.listField(face)
	if f.Source != "table" || f.Text != "By policy year · 3 years" || !strings.HasSuffix(f.Href, "/table:death_benefit[0].face_by_policy_year") || e.has(face+" [data-ranges]") {
		t.Errorf("T10's face multiple: %+v", f)
	}
	e.screenshot("tb3_term_face_rule")
	if !e.untouched(face, file) {
		t.Error("the rule's face multiple's page saved with no edit changed the file")
	}
	e.typeIn("[data-table-page-of] input[data-row='1'][data-col='0']", "0.85")
	e.save()
	text, _ := os.ReadFile(file)
	if !strings.Contains(string(text), "  - {plan: T10, value: {face_by_policy_year: [1, 0.85, 0.8]}}\n  - {value: {face_growth: {basis: simple}}}\n") {
		t.Errorf("saved:\n%s", text)
	}
	if _, err := assumptions.LoadBasis(file); err != nil {
		t.Errorf("the saved file does not load: %v", err)
	}

	e.open("/")
	e.open("/product/term?s=field-cash_values")
	share := `[id="field-cash_values"] [data-table-key="cash_values[1].pct_of_face.by_policy_year"]`
	if f := e.listField(share); f.Source != "table" || f.Text != "By policy year · 2 years" || !strings.HasSuffix(f.Href, "/table:cash_values[1].pct_of_face.by_policy_year") {
		t.Errorf("the other rule's share of face: %+v", f)
	}
	if e.has(`[id="field-cash_values"] [data-ranges]`) {
		t.Error("a range editor in the cash value's rules")
	}
	if !e.untouched(share, file) {
		t.Error("the rule's share of face page saved with no edit changed the file")
	}
	e.typeIn("[data-table-page-of] input[data-row='1'][data-col='0']", "0.06")
	e.save()
	text, _ = os.ReadFile(file)
	if !strings.Contains(string(text), "{value: {pct_of_face: {by_policy_year: [0, 0.06]}}}") || !strings.Contains(string(text), "{plan: T10, value: {pct_of_face: {by_policy_year: [0, 0.1, 0.2]}}}") {
		t.Errorf("saved:\n%s", text)
	}
	if _, err := assumptions.LoadBasis(file); err != nil {
		t.Errorf("the saved file does not load: %v", err)
	}
	e.noErrors("rule lists")
}
