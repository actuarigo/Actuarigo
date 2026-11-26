//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// ulSections are UL's index (UI01_1 §3).
var ulSections = []string{"Policies", "Current balances", "Product features", "Premiums", "Crediting rates", "COI and charges", "Mortality", "Lapse", "Partial withdrawals", "Loans",
	"Commissions", "Expenses", "Riders", "Reinsurance", "Valuation settings", "Modeling"}

// A new UL (SPEC_38f, UI01_1): its sections in order, no More options,
// what is still needed (none of the blank experience assumptions,
// SPEC_E1b), and "How the policy form calculates" last on Modeling, its
// line under its heading and each of its inputs at its default.
func TestULNewProductLayout(t *testing.T) {
	e := newEnvWith(t, emptyProjection)
	e.newProduct("ul", "u1")
	e.wait(`!!document.getElementById("readiness")`)
	if got := e.indexLabels(); !slices.Equal(got, ulSections) {
		t.Errorf("sections %v, want %v", got, ulSections)
	}
	var more int
	e.js(`[...document.querySelectorAll("#main button, #main a")].filter(b => /More options|Fewer options/.test(b.textContent)).length`, &more)
	if more != 0 {
		t.Errorf("%d More options links", more)
	}
	if n, names := e.stillNeeded(); n != 0 {
		t.Errorf("%d still needed: %s", n, names)
	}
	var mech struct {
		Last, Note, NAROn, Trigger, Grace string
	}
	// The lapse mechanics are on Lapse › When a policy lapses (UI01_4a), at
	// their defaults; Modeling ends with the basis.
	sel := `(() => { const heads = [...document.querySelectorAll("#main .kgroup > .gh")];
		const sel = (k) => { const f = document.querySelector("[id='field-universal_life." + k + "']"); if (!f) return "";
			const r = f.querySelector("input[type=radio]:checked"); return r ? r.value : (f.querySelector("select") || f.querySelector("input")).value; };
		return { Last: heads[heads.length - 1].textContent, NAROn: sel("nar_on"), Trigger: sel("lapse_trigger"), Grace: sel("grace_period_months") }; })()`
	e.toSection("modeling")
	e.js(sel, &mech)
	if mech.Trigger != "" || mech.Grace != "" || mech.NAROn != "" {
		t.Errorf("Modeling draws the mechanics: %+v", mech)
	}
	e.toSection("lapse")
	e.js(sel, &mech)
	if mech.Trigger != "account_value" || mech.Grace != "" { // the grace period is empty, its blank meaning muted (UI02_2d)
		t.Errorf("the mechanics on Lapse: %+v", mech)
	}
	// The net amount at risk's basis moved to Product features › Death
	// benefit (UI01_3d), a dropdown there.
	e.toSection("features/death_benefit")
	var nar string
	e.js(`document.querySelector("[id='field-universal_life.nar_on'] select").value`, &nar)
	if nar != "start_of_month" {
		t.Errorf("the net amount at risk's basis on Death benefit: %q", nar)
	}
	var labels struct{ Premium, COI, Lapse string }
	e.toSection("premiums")
	e.js(`document.querySelector("[id='field-premium.type'] label").textContent`, &labels.Premium)
	e.toSection("charges")
	e.js(`document.querySelector("[id='field-universal_life.coi.table'] .fname").textContent`, &labels.COI)
	e.toSection("lapse")
	e.js(`(document.querySelector("[id='field-lapse.rates_by_policy_year'] .ksheet .ttl") || document.querySelector("[id='field-lapse.rates_by_policy_year'] [data-varied] .lbl > span")).textContent`, &labels.Lapse)
	if labels.Premium != "Planned premium" || labels.COI != "Current COI rates" || labels.Lapse != "Lapse rate, by policy year" {
		t.Errorf("labels: %+v", labels)
	}
	e.screenshot("ul_new_layout")
	e.noErrors("new UL layout")
}

// Secondary guarantees (Product features' sub-page, its master switch):
// on, the guarantees list and the two lapse inputs, under Policyholder
// behaviour; the sub-page's row says On. Loans (a switchable section): on,
// the loans' inputs, as whole life's; off takes them away again.
func TestULFeatureSwitches(t *testing.T) {
	e := newEnvWith(t, emptyProjection)
	e.newProduct("ul", "u1")
	e.toSection("features/secondary_guarantees")
	e.clickSel("[data-master=secondary_guarantees] .switch")
	e.wait(`!!document.querySelector("[id='field-lapse.scalar_while_guaranteed'], [data-guarantees]")`)
	e.toSection("features")
	var state string
	e.js(`document.querySelector("a[data-sub=secondary_guarantees] .val").textContent`, &state)
	if state != "On" {
		t.Errorf("the secondary guarantees' row says %q", state)
	}
	e.toSection("loans")
	e.clickSel("[data-master=policy_loans] .switch")
	e.wait(`!!document.querySelector("[id='field-policy_loans.charged_rate'] [data-loans]")`)
	e.clickSel("[data-master=policy_loans] .switch")
	e.wait(`!document.querySelector("[id='field-policy_loans.charged_rate']")`)
	if s := e.indexState("loans"); s != "Off" {
		t.Errorf("Loans off, the index says %q, want Off", s)
	}
	e.noErrors("UL feature switches")
}

// A guaranteed maximum by policy year cleared in its paired grid's Guaranteed
// max column (the premium load and the charge per 1,000) is left out of the
// saved file: no maximum, never [] (a maximum of 0). Reloaded, the columns
// are empty and the file loads with neither maximum.
func TestULClearGuaranteedMaximums(t *testing.T) {
	e := newEnv(t)
	p := filepath.Join(e.td, "liability_assumptions_ul.yaml")
	src, _ := os.ReadFile(p)
	with := strings.Replace(string(src), "    pct_of_av_annual: 0.0015\n",
		"    pct_of_av_annual: 0.0015\n    guaranteed:\n      premium_load_by_policy_year: [0.10]\n      per_1000_face_monthly_by_policy_year: [0.12, 0.08]\n      policy_fee_monthly: 12\n", 1)
	if with == string(src) {
		t.Fatal("the UL fixture's charges block moved")
	}
	os.WriteFile(p, []byte(with), 0o644)
	// UI03: each maximum is its own standard field: Default clears it.
	max := func(k string) string { return "[data-paired='universal_life.charges." + k + "'] [data-pair='max']" }
	e.ulCharges()
	for _, k := range []string{"premium_load_by_policy_year", "per_1000_face_monthly_by_policy_year"} {
		e.clickSel(max(k) + " .num .src")
		e.wait(`!!document.querySelector(".kmenu button[data-value=default]")`)
		e.clickSel(".kmenu button[data-value=default]")
		e.wait(`document.querySelector(` + jsString(max(k)) + `).dataset.view === "default"`)
	}
	e.save()
	saved, _ := os.ReadFile(p)
	for _, k := range []string{"premium_load_by_policy_year: []", "per_1000_face_monthly_by_policy_year: []", "per_1000_face_monthly_by_policy_year: [0.12"} {
		if strings.Contains(string(saved), k) {
			t.Errorf("the saved file has %q:\n%s", k, saved)
		}
	}
	if !strings.Contains(string(saved), "policy_fee_monthly: 12") {
		t.Errorf("the guaranteed policy fee went with the cleared rows:\n%s", saved)
	}
	b, err := assumptions.LoadBasis(p)
	if err != nil {
		t.Fatalf("the saved file does not load: %v", err)
	}
	if g := b.UniversalLife.Guaranteed; g.PremiumLoad.IsSet() || g.Per1000FaceMonthly.IsSet() || !g.PolicyFeeMonthly.IsSet() {
		t.Errorf("loaded maximums: premium load set %v, per 1,000 set %v, policy fee set %v; want the fee alone", g.PremiumLoad.IsSet(), g.Per1000FaceMonthly.IsSet(), g.PolicyFeeMonthly.IsSet())
	}
	e.ulCharges()
	var cells []string
	e.js(`[...document.querySelectorAll("[data-paired$='_by_policy_year'] [data-pair='max']")].filter(m => m.dataset.view !== "default").map(m => m.dataset.view)`, &cells)
	if len(cells) != 0 {
		t.Errorf("reloaded, the maximums read %v, want none", cells)
	}
	e.noErrors("UL clear guaranteed maximums")
}

// The sensitivity page on a UL line (a COI scale) draws the product page's
// sections in sensitivity mode (SN2b).
func TestULSensitivityLayout(t *testing.T) {
	e := newEnv(t)
	dir := filepath.Join(e.td, "sens")
	os.MkdirAll(dir, 0o755)
	p := filepath.Join(dir, "ul_coi_up.yaml")
	os.WriteFile(p, []byte("format_version: 2\nextends: ../liability_assumptions_ul.yaml\nbasis_name: ul coi up\nuniversal_life:\n  coi:\n    scalar: 1.1\n"), 0o644)
	e.openSens("ul_coi_up", "ul", p, "charges")
	// The product page in sensitivity mode (SN2b): its sections but
	// Policies, Current balances and Reinsurance, by name in the index; the value the file
	// holds tinted; the rest on Base.
	if got, want := e.railSections(), append(slices.Clone(ulSections[2:len(ulSections)-3]), "Modeling"); !slices.Equal(got, want) {
		t.Errorf("the sensitivity's sections %v, want %v", got, want)
	}
	var marked bool
	e.js(`!!document.querySelector("[id='field-universal_life.coi.scalar'] .num[data-source=value].linked") && !!document.querySelector(".kpage .num[data-source=base]") && !document.querySelector(".kpage [data-inherited], .kpage .opmode, .kpage .unset")`, &marked)
	if !marked {
		t.Error("the sensitivity page is not in sensitivity mode: its own value tinted, the others on Base")
	}
	e.noErrors("UL sensitivity layout")
}

// ulPremiumGroups are UL › Premiums' groups in order (UI01_2,
// ul_premiums_page_v4; PP_1: Premium paid after the scheduled premium).
var ulPremiumGroups = []string{"Premium type", "Scheduled premium", "Premium paid", "Bonus and load", "Read-back"}

// ulPremiumPaidRows are the Premium paid group's rows' labels in order
// (PP_1): the change to the scheduled premium, then the share paying.
var ulPremiumPaidRows = []string{"Change to the scheduled premium, by policy year", "Share of policies paying, by policy year"}

// UL › Premiums on the kit (UI01_2): its groups in order, the index's
// Premiums the pill with no state, the Mode row's value and chevron, the
// Scheduled premium linked to the in-force premium column, the paying
// period To age with its age, the persistency grid pivoted by plan (the
// fixture's rules) under Premium paid after the change to the scheduled
// premium, the formula's lines and the page's read-back (two read-backs).
// Then the Scheduled premium's source
// switched to a value, typed, saved and reopened: the value is there, and
// the file holds it as a share of the face; a row added to the
// persistency grid is saved as entered.
func TestULPremiumsPage(t *testing.T) {
	e := newEnv(t)
	e.open("/product/ul/premiums")
	e.wait(`!!document.querySelector("[data-scheduled-premium] .num")`)
	if got := e.groupHeads(); !slices.Equal(got, ulPremiumGroups) {
		t.Errorf("groups %v, want %v", got, ulPremiumGroups)
	}
	var active string
	e.js(`document.querySelector("#rail nav.list a.on").dataset.section`, &active)
	if active != "premiums" || e.indexState("premiums") != "" {
		t.Errorf("the index: active %q, Premiums says %q", active, e.indexState("premiums"))
	}
	var page struct {
		Type, Mode, Linked, Source, Paying, Age, Pivot, Cols, Readbacks, PaidRows, Lines string
		Chev                                                                             bool
	}
	e.wait(`document.querySelector("[id='field-universal_life.premium_persistency_by_policy_year'] [data-varied]")?.dataset.view === "pivot"`)
	e.wait(`[...document.querySelectorAll("#main .readback")].some(r => r.textContent.includes("Premium loads are set in COI and charges."))`)
	e.js(`(() => { const q = (s) => document.querySelector(s); const pers = "[id='field-universal_life.premium_persistency_by_policy_year']";
		return { Type: q("[id='field-premium.type'] input[type=radio]:checked").value,
			Mode: q("[id='field-premium.mode'] [data-varied]").dataset.view + ":" + q("[id='field-premium.mode'] .num.linked .txt").textContent, Chev: !q("#feature-premium_scale"),
			Linked: q("[data-scheduled-premium] .num.linked .txt").textContent, Source: q("[data-scheduled-premium] .num").dataset.source,
			Paying: q("[data-paying-period] input[type=radio]:checked").value, Age: q("[data-stop-age] input").value,
			Pivot: q(pers + " [data-varied]").dataset.view, Cols: q(pers + " .num .txt").textContent,
			Readbacks: String(document.querySelectorAll("#main .readback").length),
			PaidRows: [...[...document.querySelectorAll("#main .kgroup")].find(g => g.querySelector(":scope > .gh")?.textContent === "Premium paid").querySelectorAll(".field[id]")]
				.map(x => x.querySelector(".lbl > span")?.textContent).filter(Boolean).join("|"),
			Lines: document.querySelector("[data-readback-for='premium_paid']")?.textContent || "" }; })()`, &page)
	if page.Type != "fixed_amount" || page.Mode != "inforce:premium_mode" || !page.Chev || page.Linked != "modal_premium" || page.Source != "inforce" ||
		page.Paying != "age" || page.Age != "95" || page.Pivot != "pivot" || page.Cols != "By policy year · varies by plan" || page.Readbacks != "2" ||
		page.PaidRows != strings.Join(ulPremiumPaidRows, "|") || !strings.HasPrefix(page.Lines, "Scheduled premium: in-force column modal_premium") {
		t.Errorf("the page: %+v", page)
	}
	e.fullShot("ul_premiums_page")

	// The Scheduled premium's source to Value: a share, typed.
	e.clickSel("[data-scheduled-premium] .num .src")
	e.wait(`!!document.querySelector(".kmenu button[data-value=value]")`)
	e.clickSel(".kmenu button[data-value=value]")
	e.wait(`!!document.querySelector("[data-scheduled-premium='fixed_pct'] .num[data-source=value] input")`)
	var typ string
	e.js(`document.querySelector("[id='field-premium.type'] input[type=radio]:checked").value`, &typ)
	if typ != "fixed_pct" {
		t.Errorf("the source Value: premium type %q", typ)
	}
	e.typeIn("[data-scheduled-premium] .num input", "1.3")
	var msg string
	e.js(`document.querySelector("[data-scheduled-row] .errtext").textContent`, &msg)
	if msg != "Must be between 0 and 1 — you typed 1.3" {
		t.Errorf("a share of 1.3 says %q", msg)
	}
	e.typeIn("[data-scheduled-premium] .num input", "0.02")
	// A row added to the persistency's table, plan ULP (TB3: its table
	// page; Save there saves the page).
	e.clickSel("[id='field-universal_life.premium_persistency_by_policy_year'] a[data-table-open]")
	e.wait(`!!document.querySelector("[data-table-page-of] [data-values-switch]")`)
	e.pick("[data-values-switch]", "ULP")
	e.clickSel("[data-row-add]")
	e.wait(`document.querySelectorAll("[data-table-page-of] [data-index-cell]").length === 5`)
	e.typeIn(`[data-table-page-of] input[data-row='4'][data-col='0']`, "0.75")
	var saved bool
	e.js(saveClick, &saved)
	if !saved {
		t.Fatal("not saved")
	}
	raw := e.readFile("liability_assumptions_ul.yaml")
	for _, want := range []string{"type: fixed_pct", "pct_of: face", "pct_by_policy_year: [0.02]", "{plan: ULP, value: [1, 0.9, 0.85, 0.8, 0.75]}"} {
		if !strings.Contains(raw, want) {
			t.Errorf("the saved file has no %q:\n%s", want, raw)
		}
	}
	e.open("/product/ul/premiums")
	e.wait(`document.querySelector("[data-scheduled-premium='fixed_pct'] .num[data-source=value] input")?.value === "0.02"`)
	e.noErrors("UL premiums")
}

// UL › Premiums' multiple by policy year (UI01_4e): no switch above it,
// the standard field at Default; a value typed in it is saved as the key.
func TestULPremiumScaleGrid(t *testing.T) {
	e := newEnv(t)
	e.open("/product/ul/premiums")
	grid := "[id='field-premium.scale_by_policy_year']"
	e.wait(`!!document.querySelector("` + grid + ` .num[data-source=default] input")`)
	if e.has("#feature-premium_scale") || strings.Contains(e.readFile("liability_assumptions_ul.yaml"), "scale_by_policy_year") {
		t.Fatal("an excess premium switch, or the key in the file already")
	}
	e.typeIn(grid+` .num input`, "1.1")
	var saved bool
	e.js(saveClick, &saved)
	if raw := e.readFile("liability_assumptions_ul.yaml"); !saved || !strings.Contains(raw, "scale_by_policy_year: [1.1]") {
		t.Errorf("saved %v:\n%s", saved, raw)
	}
	e.noErrors("UL premium scale")
}

// UL › Premiums' premium tax, a varied input (UI01_2; varies_by_pick,
// varies_by_c_and_rule): "Varies by…" under a rule in its source menu
// opens the field picker, the file's fields with their counts; picking
// Sex expands it in place, a branch per value at the value it had and
// "Any other sex" last, blank; a branch changed and the chevron closes it
// to one row saying what it varies by; saved, the file holds the rules;
// reopened, the row at rest; the chip asks which branch to keep and
// collapses it back to one value.
func TestULPremiumTaxVaried(t *testing.T) {
	e := newEnv(t)
	e.open("/product/ul/premiums")
	tax := "[id='field-expenses.premium_tax']"
	e.wait(`!!document.querySelector("` + tax + ` [data-varied] .num[data-source=value] input")`)
	e.clickSel(tax + " .num .src")
	e.wait(`!!document.querySelector(".kmenu hr.kmr + button[data-value='more:Varies by…']")`)
	e.clickSel(".kmenu button[data-value='more:Varies by…']")
	e.wait(`!!document.querySelector(".kmenu[data-menu=varies-by] .kmsearch")`)
	var picker struct{ Heads, Sex, More string }
	e.js(`(() => { const m = document.querySelector(".kmenu[data-menu=varies-by]");
		const b = m.querySelector("button[data-value='dim:sex']");
		return { Heads: [...m.querySelectorAll(".kmh")].map(x => x.textContent).join("|"), Sex: b ? b.textContent : "",
			More: (m.querySelector("button[data-value=more]") || {}).textContent || "" }; })()`, &picker)
	if !strings.HasPrefix(picker.Heads, "In-force fields") || !strings.HasPrefix(picker.Sex, "Sex2 values") || !strings.HasPrefix(picker.More, "More than one field…") {
		t.Errorf("the field picker: %+v", picker)
	}
	e.clickSel(".kmenu button[data-value='dim:sex']")
	e.wait(`document.querySelector("` + tax + ` [data-varied]").dataset.view === "expanded"`)
	var branches []string
	e.js(`[...document.querySelectorAll("`+tax+` [data-branch]")].map(r => r.dataset.branch + "=" + r.querySelector("input").value)`, &branches)
	if strings.Join(branches, "|") != "female=0.0225|male=0.0225" {
		t.Errorf("the branches %q", branches)
	}
	var rest string
	e.js(`document.querySelector("`+tax+` [data-branch-rest] input").placeholder + "|" + document.querySelector("`+tax+` [data-branch-rest] small").textContent`, &rest)
	if rest != "blank: none|None in the file today" {
		t.Errorf("the fallback %q", rest)
	}
	e.screenshot("ul_premium_tax_expanded")
	e.typeIn(tax+" [data-branch=male] input", "0.03")
	e.clickSel(tax + " [data-varied-toggle]")
	e.wait(`document.querySelector("` + tax + ` [data-varied]").dataset.view === "collapsed"`)
	var sum string
	e.js(`document.querySelector("`+tax+` [data-varied-summary]").textContent`, &sum)
	if sum != "Sex · 2 rules" {
		t.Errorf("the summary %q", sum)
	}
	var saved bool
	e.js(saveClick, &saved)
	if !saved {
		t.Fatal("not saved")
	}
	raw := e.readFile("liability_assumptions_ul.yaml")
	if !strings.Contains(raw, "{sex: female, value: 0.0225}") || !strings.Contains(raw, "{sex: male, value: 0.03}") {
		t.Errorf("the saved file:\n%s", raw)
	}
	e.open("/product/ul/premiums")
	e.wait(`document.querySelector("` + tax + ` [data-varied]")?.dataset.view === "collapsed"`)
	e.clickSel(tax + " [data-varied-toggle]")
	e.wait(`!!document.querySelector("` + tax + ` [data-varied-collapse]")`)
	e.clickSel(tax + " [data-varied-collapse]")
	e.wait(`!!document.querySelector("dialog [data-keep-branch]")`)
	e.js(`(() => { const s = document.querySelector("dialog [data-keep-branch]"); s.value = [...s.options].find(o => o.text === "male").value; return true; })()`, &saved)
	e.click("dialog", "Keep it")
	e.wait(`document.querySelector("` + tax + ` [data-varied]")?.dataset.view === "one" && document.querySelector("` + tax + ` .num input").value === "0.03"`)
	e.noErrors("premium tax varied")
}

// groupHeads are the page's group headings, in order.
func (e *env) groupHeads() []string {
	var out []string
	e.js(`[...document.querySelectorAll("#main .kgroup > .gh")].filter(g => !g.closest("[data-other-inforce]")).map(g => g.textContent)`, &out)
	return out
}

// UL › Premiums' persistency (UI01_2; TB3): by plan a Table that varies
// by plan; Value collapses the plan rules to one list (asking which to
// keep); Varies by… opens the field picker, and Sex makes it a Table that
// varies by sex, each sex starting at the values it had, its table page a
// slice per sex.
func TestULPersistencyGrid(t *testing.T) {
	e := newEnv(t)
	e.open("/product/ul/premiums")
	grid := "[id='field-universal_life.premium_persistency_by_policy_year']"
	if f := e.listField(grid); f.Text != "By policy year · varies by plan" || f.Grid {
		t.Errorf("the persistency by plan: %+v", f)
	}
	e.openMenu(grid)
	e.clickSel(".kmenu button[data-value=value]")
	e.wait(`!!document.querySelector("dialog [data-keep-branch]")`)
	e.click("dialog", "Keep it")
	e.wait(`document.querySelector("` + grid + ` [data-varied]")?.dataset.view === "list"`)
	e.varyBy(grid, "sex")
	if f := e.listField(grid); f.Text != "By policy year · varies by sex" {
		t.Errorf("varied by sex: %+v", f)
	}
	e.clickSel(grid + " a[data-table-open]")
	e.wait(`!!document.querySelector("[data-table-page-of] [data-values-switch]")`)
	var page struct{ Switch, Values []string }
	e.js(`({ Switch: [...document.querySelectorAll("[data-values-switch] .seg label")].map(l => l.textContent), Values: [...document.querySelectorAll("[data-table-page-of] input[data-col='0']")].map(i => i.value) })`, &page)
	if strings.Join(page.Switch, "|") != "Female|Male" || strings.Join(page.Values, ",") != "1,0.9,0.85,0.8" {
		t.Errorf("the table page: %+v", page)
	}
	e.noErrors("persistency")
}
