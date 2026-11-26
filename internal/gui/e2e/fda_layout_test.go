//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// lifeSections are a traditional life product's index (preneed, whole
// life), fdaSections an FDA's.
var lifeSections = []string{"Policies", "Current balances", "Product features", "Premiums", "Dividends", "Mortality", "Lapse", "Loans", "Commissions", "Expenses", "Riders", "Reinsurance", "Valuation settings", "Modeling"}
var fdaSections = []string{"Policies", "Current balances", "Product features", "Premiums", "Crediting rates", "Fees", "Mortality", "Surrenders", "Partial withdrawals", "Annuitization", "Commissions", "Expenses", "Riders", "Reinsurance", "Valuation settings", "Modeling"}

// groupTitles are the open page's group cards' titles, in page order.
func (e *env) groupTitles() []string {
	e.t.Helper()
	var titles []string
	e.js(`[...document.querySelectorAll("section.card.group > header h2")].map(h => h.textContent)`, &titles)
	return titles
}

// A new FDA (SPEC_38a, UI01_1): its sections in the index, no More
// options anywhere, no Required tag (SPEC_E1b), and the required inputs
// still needed (not the blank mortality table and surrender rates),
// holding nothing (no 7% to 1% surrender charges, no 3% rates).
func TestFDANewProductLayout(t *testing.T) {
	e := newEnvWith(t, emptyProjection)
	e.newProduct("fda", "f1")
	e.wait(`!!document.getElementById("readiness")`)
	if got := e.indexLabels(); !slices.Equal(got, fdaSections) {
		t.Errorf("sections %v, want %v", got, fdaSections)
	}
	var more int
	e.js(`[...document.querySelectorAll("#main button, #main a")].filter(b => /More options|Fewer options/.test(b.textContent)).length`, &more)
	if more != 0 {
		t.Errorf("%d More options links", more)
	}
	e.noRequiredTags("a new FDA")
	if n, names := e.stillNeeded(); n != 0 {
		t.Errorf("%d still needed: %s", n, names)
	}
	var blank struct{ Charges, Rates, Free string }
	e.toSection("features/surrender")
	e.js(`(() => ({ Charges: document.querySelector("[id='field-account_value.contract.surrender_charge_by_policy_year']").textContent,
		Free: document.querySelector("[id='field-account_value.contract.free_withdrawal'] input[type=text]").value }))()`, &blank)
	e.toSection("crediting")
	e.js(`[...document.querySelectorAll("[id='field-account_value.crediting'] .num input")].map(i => i.value).join(",")`, &blank.Rates)
	// The free amount is empty, its blank meaning (0, decided
	// 2026-11-05) muted inside it (UI02_2d).
	if strings.Contains(blank.Charges, "0.07") || strings.Trim(blank.Rates, ",") != "" || blank.Free != "" {
		t.Errorf("a new FDA holds values: %+v", blank)
	}
	var labels struct{ Stub, Premium, Lapse string }
	e.js(`document.querySelector("[id='field-account_value.crediting'] [data-part='stub'] .lbl > span").textContent`, &labels.Stub)
	// A single premium contract in force: its premiums paid to date on
	// Current balances (CB1), no single premium row on Premiums (UI02_3c).
	e.toSection("balances")
	e.js(`document.querySelector("[data-inforce=premiums_paid] .fname").textContent`, &labels.Premium)
	e.toSection("premiums")
	var single bool
	e.js(`!!document.querySelector("[data-inforce=modal_premium]") || !!document.querySelector("#main [data-inforce=premiums_paid]")`, &single)
	if single {
		labels.Premium += " + a premium row on Premiums"
	}
	e.toSection("lapse")
	e.js(`(document.querySelector("[id='field-lapse.rates_by_policy_year'] .ksheet .ttl") || document.querySelector("[id='field-lapse.rates_by_policy_year'] [data-varied] .lbl > span")).textContent`, &labels.Lapse)
	if labels.Stub != "Current credited rate" || labels.Premium != "Premiums paid to date" || labels.Lapse != "Surrender rate, by policy year" {
		t.Errorf("labels: %+v", labels)
	}
	e.screenshot("fda_new_layout")
	e.noErrors("new FDA layout")
}

// The switches drive the page: MVA on (Product features › Market value
// adjustment, its own row, UI02_3e) adds its inputs, GLWB on (Riders) the GLWB's, its
// utilisation on its page, under Policyholder behavior; the premium type
// is a pick on Premiums, and with flexible premiums the premium's source
// replaces the single premium's line.
func TestFDAFeatureSwitches(t *testing.T) {
	e := newEnvWith(t, emptyProjection)
	e.newProduct("fda", "f1")
	// The MVA is its own row of Product features (UI02_3e): its period is
	// the crediting's guarantee period, written from it.
	if n, _ := e.stillNeeded(); n != 0 {
		e.t.Errorf("%d inputs listed as still needed, want none (UI02_2a)", n)
	}
	e.toSection("features/mva")
	if e.featureIsOn("mva") {
		t.Error("a new FDA's MVA is on")
	}
	e.clickSel("#feature-mva .switch")
	e.wait(`!!document.querySelector("#feature-mva.on") && !!document.querySelector(".kpage[data-sub=mva] [id='field-account_value.contract.market_value_adjustment']")`)
	if n, names := e.stillNeeded(); n != 0 {
		t.Errorf("the MVA on: %d still needed, want none: %s", n, names)
	}
	e.toSection("riders")
	e.clickSel("#feature-glwb .switch")
	e.wait(`!!document.querySelector("#feature-glwb.on") && !!document.querySelector("[data-income-riders] a.row")`)
	// The rider's page: its utilisation under Policyholder behavior.
	e.toSection("riders/0")
	e.wait(`!!document.querySelector(".kincome [data-row='utilisation_by_age']")`)
	var tag string
	e.js(`document.querySelector(".kincome [data-row='utilisation_by_age']").closest(".kgroup").dataset.group`, &tag)
	if tag != "Policyholder behavior" {
		t.Errorf("the GLWB's utilisation is under %q", tag)
	}
	e.toSection("premiums")
	e.wait(`!!document.querySelector("[id='field-account_value.premium_type'] [role=radiogroup]")`)
	e.pick("[id='field-account_value.premium_type']", "Flexible")
	// The scheduled premium and its mode (UI01_4e); the premiums paid to
	// date are on Current balances (CB1).
	e.wait(`!!document.querySelector("[data-scheduled-premium] .num.linked") && !!document.querySelector("[id='field-premium.mode'] [data-varied]") && !document.querySelector("[data-inforce=modal_premium]")`)
	var text string
	e.js(`document.querySelector("[data-scheduled-premium] .num.linked .txt").textContent`, &text)
	// A new product with no in-force file: the premium's column is not
	// mapped yet (UI01_6a: its In-force pick maps it); it shows its blank
	// meaning, muted (UI02_2d), not "not mapped".
	if text == "not mapped" || text == "" {
		t.Errorf("with flexible premiums the premium reads %q", text)
	}
	e.noErrors("feature switches")
}

// Minimum cash value on: its three fields appear blank, and the count
// still needed rises by 3; saved blank, it stays on and its fields are listed;
// dynamic lapse on: its fields appear under Surrenders, nothing above it
// moves.
func TestFDASwitches(t *testing.T) {
	e := newEnvWith(t, emptyProjection)
	e.newProduct("fda", "f1")
	if n, _ := e.stillNeeded(); n != 0 {
		e.t.Errorf("%d inputs listed as still needed, want none (UI02_2a)", n)
	}
	e.toSection("features/minimum_cash_value")
	e.clickSel("#feature-minimum_cash_value .switch input")
	e.wait(`!!document.querySelector("[id='field-account_value.contract.minimum_cash_value.rate'] [data-varied] .num")`)
	// Three source fields, each at none.
	var cv []string
	e.js(`["premium_pct", "rate", "annual_fee"].map(k => "account_value.contract.minimum_cash_value." + k).map(k => document.querySelector("[id='field-" + k + "'] [data-varied] .num[data-source=value] input").value).map(v => v === "0" ? "" : v)`, &cv)
	if !slices.Equal(cv, []string{"", "", ""}) {
		t.Errorf("the minimum cash value's fields: %v", cv)
	}
	if n, _ := e.stillNeeded(); n != 0 {
		t.Errorf("minimum cash value on: %d still needed, want none", n)
	}
	e.save()
	raw, _ := os.ReadFile(filepath.Join(e.td, "liability_assumptions_f1.yaml"))
	if !strings.Contains(string(raw), "minimum_cash_value: {}") {
		t.Errorf("saved with its fields blank, the minimum cash value is not kept on:\n%s", raw)
	}
	e.open("/product/f1/features/minimum_cash_value")
	e.wait(`!!document.querySelector("#feature-minimum_cash_value.on")`)
	if n, _ := e.stillNeeded(); n != 0 {
		t.Errorf("reopened: %d still needed, want none", n)
	}

	// Dynamic lapse: a sub-page of Surrenders (UI01_4a), its row under
	// the Dynamic lapse heading; its master switch there.
	e.toSection("lapse")
	var under string
	e.js(`(() => { const g = document.querySelector("[data-sub='dynamic']").closest(".kgroup"); return g ? g.dataset.block : ""; })()`, &under)
	if under != "Dynamic lapse" {
		t.Errorf("dynamic lapse's row is in %q", under)
	}
	e.toSection("lapse/dynamic")
	e.clickSel("#feature-dynamic_lapse .switch input")
	e.wait(`!!document.querySelector("[data-dynamic-lapse]")`)
	e.noErrors("switches")
}

// The crediting rules are one block with one rule set (SPEC_V15): the
// Declared renewal rate's "Varies by…" (UI01_3a) varies the block by a
// policy characteristic, drawn by the rules editor, each rule's rows the
// guarantee period and minimum with the rates.
func TestFDACreditingOneRuleSet(t *testing.T) {
	e := newEnv(t)
	e.open("/product/fda/crediting")
	rates := `document.getElementById("field-account_value.crediting")`
	e.wait(`!!` + rates + `?.querySelector("[data-crediting]")`)
	e.pickIn(creditingRow("renewal"), "Declared")
	e.clickSel(`[data-crediting="account_value.crediting"] [data-rate-of="renewal"] .num .src`)
	e.wait(`!!document.querySelector(".kmenu button[data-value='more:Varies by…']")`)
	e.clickSel(".kmenu button[data-value='more:Varies by…']")
	e.wait(`!!document.querySelector(".kmenu[data-menu=varies-by]")`)
	var dim string
	e.js(`(() => { const b = [...document.querySelectorAll(".kmenu[data-menu=varies-by] button[data-value^='dim:']")].find(x => !x.disabled && x.dataset.value !== "dim:issue_age"); if (!b) return ""; b.click(); return b.dataset.value.slice(4); })()`, &dim)
	if dim == "" {
		t.Fatal("no characteristic to vary the crediting by")
	}
	e.wait(`!!document.querySelector('[data-crediting="account_value.crediting"][data-view="rules"]')`)
	var rows struct{ Rules, Blocks, Floors int }
	e.js(`(() => ({ Rules: `+rates+`.querySelectorAll("table.rules tr").length, Blocks: `+rates+`.querySelectorAll(".crediting[data-crediting]").length,
		Floors: `+rates+`.querySelectorAll('.crediting[data-crediting] [data-part="floor"]').length }))()`, &rows)
	if rows.Rules < 2 || rows.Blocks < 2 || rows.Floors != rows.Blocks {
		t.Errorf("varied by %s: %+v; want a rule's rows, its minimum with them, in each rule", dim, rows)
	}
	e.noErrors("one rule set")
}

// The sensitivity page on an FDA line draws the product page's sections in
// sensitivity mode (SN2b).
func TestFDASensitivityLayout(t *testing.T) {
	e := newEnv(t)
	dir := filepath.Join(e.td, "sens")
	os.MkdirAll(dir, 0o755)
	p := filepath.Join(dir, "fda_up.yaml")
	os.WriteFile(p, []byte("format_version: 2\nextends: ../liability_assumptions_fda.yaml\nbasis_name: fda up\nlapse:\n  scalar: 1.1\n"), 0o644)
	e.openSens("fda_up", "fda", p, "lapse")
	// The product page in sensitivity mode (SN2b): its sections but
	// Policies, Current balances and Reinsurance, by name in the index; the value the file
	// holds tinted; the rest on Base.
	if got, want := e.railSections(), append(slices.Clone(fdaSections[2:len(fdaSections)-3]), "Valuation settings", "Modeling"); !slices.Equal(got, want) {
		t.Errorf("the sensitivity's sections %v, want %v", got, want)
	}
	var marked bool
	e.js(`!!document.querySelector("[id='field-lapse.scalar'] .num[data-source=value].linked") && !!document.querySelector(".kpage .num[data-source=base]") && !document.querySelector(".kpage [data-inherited], .kpage .opmode, .kpage .unset")`, &marked)
	if !marked {
		t.Error("the sensitivity page is not in sensitivity mode: its own value tinted, the others on Base")
	}
	e.noErrors("sensitivity layout")
}
