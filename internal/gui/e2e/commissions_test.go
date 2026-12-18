//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// rowsIn are a range editor's rows within sel, each "years|values".
func (e *env) rowsIn(sel string) []string {
	e.t.Helper()
	var rows []string
	e.js(`[...document.querySelectorAll(`+jsString(sel+" .rangetable .rrow:not(.rhead)")+`)].map(r => {
		const y = r.querySelector(".ryears"); const yt = y ? [...y.childNodes].map(n => n.value ?? n.textContent).join("") : "";
		return yt + "|" + [...r.querySelectorAll(".rval")].map(td => { const i = td.querySelector("input"); return i ? i.value : td.textContent; }).join("/"); })`, &rows)
	return rows
}

// headIn is a range editor's column heads within sel.
func (e *env) headIn(sel string) []string {
	e.t.Helper()
	var head []string
	e.js(`[...document.querySelectorAll(`+jsString(sel+" .rangetable .rhead .rc")+`)].map(c => c.textContent)`, &head)
	return head
}

// fileHas fails unless the file holds every line.
func fileHas(t *testing.T, path string, lines ...string) {
	t.Helper()
	raw, _ := os.ReadFile(path)
	for _, l := range lines {
		if !strings.Contains(string(raw), l) {
			t.Errorf("%s lacks %q:\n%s", filepath.Base(path), l, raw)
		}
	}
}

// cellsIn are a list field's values within sel, as its table page holds
// them (TB3: a list by year is a Table), a comma list; none for a field
// not on Table.
func (e *env) cellsIn(sel string) []string {
	e.t.Helper()
	var on bool
	e.js(`!!document.querySelector(`+jsString(sel+" .num[data-source=table] a[data-table-open]")+`)`, &on)
	if !on {
		return nil
	}
	return []string{e.listOf(sel)}
}

// costSection is a cost list's page (EC2b): expenses.items' Expenses,
// commissions.items' Commissions.
func costSection(list string) string { return strings.TrimSuffix(list, ".items") }

// costPage is a cost list's item's sub-page, open now.
func costPage(list string) string { return ".kcostitem[data-list='" + list + "']" }

// costRow is a row of the open item's sub-page by its key.
func costRow(list, key string) string { return costPage(list) + " [data-row='" + key + "']" }

// chooseIn picks a drop-down's option by its value.
func (e *env) chooseIn(sel, value string) {
	e.t.Helper()
	if !e.act(`(() => { const s = document.querySelector(` + jsString(sel) + `); if (!s || ![...s.options].some((o) => o.value === ` + jsString(value) + `)) return false;
		s.value = ` + jsString(value) + `; s.dispatchEvent(new Event("change")); return true; })()`) {
		e.t.Fatalf("no option %q in %s", value, sel)
	}
}

// optionsIn are a drop-down's options' values (Choose… left out).
func (e *env) optionsIn(sel string) []string {
	e.t.Helper()
	var out []string
	e.js(`[...(document.querySelector(`+jsString(sel)+`) || {options: []}).options].filter((o) => o.value && !o.disabled && !o.value.startsWith("\u0000")).map((o) => o.value)`, &out)
	return out
}

// basesInOrder are the bases a product takes (want), in the order the
// pages offer them: the loader's list's (all, the overview's order).
func basesInOrder(all []assumptions.CostBase, want ...string) []string {
	var out []string
	for _, b := range all {
		if slices.Contains(want, string(b)) {
			out = append(out, string(b))
		}
	}
	if len(out) != len(want) {
		return want // a base the list lacks: compared as given, to fail
	}
	return out
}

// addCostItem adds an item to a cost list (expenses.items,
// commissions.items) from its page, Add expense or Add commission, and
// fills in its sub-page, which Add opens: its name, the choices given
// (part: value) and its numbers; then goes back to the list's page.
func (e *env) addCostItem(list, name string, parts map[string]string) {
	e.t.Helper()
	sec := costSection(list)
	e.wait(`!!document.querySelector("[data-add-item='` + list + `']")`)
	e.clickSel("[data-add-item='" + list + "']")
	e.wait(`/\/` + sec + `\/\d+$/.test(location.hash.split("?")[0]) && !!document.querySelector("` + costRow(list, "name") + ` input")`)
	e.typeIn(costRow(list, "name")+" input", name)
	if v, ok := parts["counts_as"]; ok {
		e.clickSel(costRow(list, "counts_as") + " label[data-value='" + v + "']")
	}
	if v, ok := parts["charged_on"]; ok {
		e.chooseIn(costRow(list, "charged_on")+" select", v)
	}
	for _, part := range []string{"rate", "inflation", "from_policy_year", "to_policy_year"} {
		if v, ok := parts[part]; ok {
			e.wait(`!!document.querySelector("` + costRow(list, part) + ` input")`)
			e.typeIn(costRow(list, part)+" input", v)
		}
	}
	e.toSection(sec)
	e.wait(`!!document.querySelector(` + jsString("[data-cost-list='"+list+"'] a.row[data-item='"+name+"']") + `)`)
}

// openCostItem opens item i's sub-page of a cost list (from the product
// page open now); false for no item there.
func (e *env) openCostItem(list string, i int) bool {
	e.t.Helper()
	e.toSection(costSection(list) + "/" + strconv.Itoa(i))
	var open bool
	e.js(`!!document.querySelector("`+costPage(list)+`")`, &open)
	return open
}

// itemRate is a cost list's item's rate as its sub-page shows it (the
// sub-page opened); "missing" for no item there.
func (e *env) itemRate(list string, i int) string {
	e.t.Helper()
	if !e.openCostItem(list, i) {
		return "missing"
	}
	in := costRow(list, "rate") + " input"
	e.wait(`!!document.querySelector("` + in + `")`)
	var x string
	e.js(`document.querySelector("`+in+`").value`, &x)
	return x
}

// costRate is the rate of a basis' item by its name, for every policy
// (-1 for no such item).
func costRate(t *testing.T, items []assumptions.CostItem, name string) float64 {
	t.Helper()
	for _, it := range items {
		if it.Name == name {
			x, err := it.Rate.For(assumptions.Policy{})
			if err != nil {
				t.Errorf("%s: %v", name, err)
			}
			return x
		}
	}
	return -1
}

// itemNames are a cost list's items' names, in the order its page lists
// them (an expense's Acquisition first, then Maintenance).
func (e *env) itemNames(list string) []string {
	e.t.Helper()
	var names []string
	e.js(`[...document.querySelectorAll("[data-cost-list='`+list+`'] a.row:not([data-crumb])")].map(r => r.dataset.item)`, &names)
	return names
}

// costGroups are the open page's groups' headings, in order.
func (e *env) costGroups() []string {
	e.t.Helper()
	var out []string
	e.js(`[...document.querySelectorAll("#main .kpage section.kgroup > .gh")].map(x => (x.querySelector("span") || x).textContent)`, &out)
	return out
}

// Commissions (UI01_4d, EC1, EC2b; preneed): the commissions, one row
// each (none in the fixture), each added from Add commission on its own
// sub-page with its name, rate and the years it is paid in; Chargebacks, a
// switch, its base (Upfront / All) and its lists on lapse and on death
// under it; the page's read-back after each change; saved, the items in
// the file and on the page reopened.
func TestCommissionsSchedule(t *testing.T) {
	e := newEnv(t)
	p := filepath.Join(e.td, "liability_assumptions.yaml")
	if raw, _ := os.ReadFile(p); !strings.Contains(string(raw), "commissions:\n  items: []\n") {
		t.Fatal("the preneed fixture's commissions are not the ones this test knows")
	}
	e.open("/product/preneed/commissions")
	const list = "commissions.items"
	e.wait(`!!document.querySelector("[data-add-item='` + list + `']")`)
	if groups := e.costGroups(); !slices.Equal(groups, []string{"Commissions", "Chargebacks", "Read-back"}) {
		t.Errorf("the groups %v", groups)
	}
	if got := e.itemNames(list); len(got) != 0 {
		t.Errorf("the fixture's rows %v", got)
	}
	var picks int
	e.js(`document.querySelectorAll("#picks-commissions, .picks").length`, &picks)
	if picks != 0 {
		t.Errorf("%d tick lists on Commissions", picks)
	}
	if rb := e.readBackFor("commissions"); rb != "No commissions are paid. There are no chargebacks." {
		t.Errorf("the read-back: %q", rb)
	}
	e.addCostItem(list, "First-year commission", map[string]string{"rate": "0.55", "to_policy_year": "1"})
	e.openCostItem(list, 0)
	if bases := e.optionsIn(costRow(list, "charged_on") + " select"); !slices.Equal(bases, basesInOrder(assumptions.CommissionBases, "premium", "per_policy", "per_1000_face", "premiums_paid_to_date")) {
		t.Errorf("preneed's commission bases %v", bases)
	}
	e.toSection("commissions")
	e.addCostItem(list, "Renewal commission", map[string]string{"rate": "0.05", "from_policy_year": "2"})
	const words = "Heaped: First-year commission 55% of premium in policy year 1. Renewal: Renewal commission 5% of premium from policy year 2."
	e.wait(`document.querySelector('[data-readback-for="commissions"]').textContent === "` + words + ` There are no chargebacks."`)
	e.chargesShot("UI01_4d_preneed_commissions")

	// Chargebacks on: a share of every commission paid so far; all back
	// on a lapse or death in year 1, half on a lapse in year 2.
	base := `[id="field-commissions.chargebacks.base"]`
	var shown bool
	if e.js(`!!document.querySelector('`+base+`')`, &shown); shown {
		t.Error("chargebacks off, their base is shown")
	}
	e.clickSel("#feature-chargebacks .switch input")
	e.wait(`!!document.querySelector('` + base + `')`)
	if got := e.segChosen(base, "Chargeback base"); got != "Upfront" {
		t.Errorf("the base shown: %q", got)
	}
	e.segIn(base, "Chargeback base", "All")
	e.pasteList(`[id="field-commissions.chargebacks.lapse_by_policy_year"]`, "1, 0.5")
	e.pasteList(`[id="field-commissions.chargebacks.death_by_policy_year"]`, "1")
	want := words + " A lapse in year 1 pays back all of the commissions paid so far, in year 2 half of it; a death in year 1 pays back all of the commissions paid so far."
	e.wait(`document.querySelector('[data-readback-for="commissions"]').textContent === ` + jsString(want))
	e.chargesShot("UI01_4d_preneed_commissions_chargebacks")
	var saved bool
	if e.js(saveClick, &saved); !saved {
		t.Fatal("not saved")
	}
	b, err := loadBasis(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(b.CommissionItems) != 2 || b.CommissionItems[0].Name != "First-year commission" || b.CommissionItems[0].To != 1 ||
		b.CommissionItems[1].Name != "Renewal commission" || b.CommissionItems[1].From != 2 || b.CommissionItems[1].On != assumptions.OnPremium {
		t.Errorf("saved commissions %+v", b.CommissionItems)
	}
	fileHas(t, p, "base: all", "lapse_by_policy_year: [1, 0.5]", "death_by_policy_year: [1]")
	// Reopened, the same.
	e.open("/product/preneed/commissions")
	e.wait(`!!document.querySelector('` + base + `')`)
	if got := e.itemNames(list); !slices.Equal(got, []string{"First-year commission", "Renewal commission"}) {
		t.Errorf("reopened, the items %v", got)
	}
	if got := e.cellsIn(`[id="field-commissions.chargebacks.lapse_by_policy_year"]`); len(got) != 1 || got[0] != "1, 0.5" {
		t.Errorf("reopened, the lapse chargebacks: %q", got)
	}
	if got := e.segChosen(base, "Chargeback base"); got != "All" {
		t.Errorf("reopened, the base: %q", got)
	}
	e.noErrors("commissions")
}

// UL's commissions (UI01_4d, EC1, EC2b): the fixture's items, each row's
// summary and tag; an item's base a choice of the bases UL takes (premium
// up to and in excess of target, account value: not premium); the page's
// read-back the items by treatment. Renaming an item on its sub-page
// writes its name only.
func TestCommissionsAtTarget(t *testing.T) {
	e := newEnv(t)
	p := filepath.Join(e.td, "liability_assumptions_ul.yaml")
	before, _ := os.ReadFile(p)
	e.open("/product/ul/commissions")
	const list = "commissions.items"
	e.wait(`!!document.querySelector("[data-cost-list='` + list + `'] a.row[data-item='Commission up to target'] .lbl small")`)
	if got := e.itemNames(list); !slices.Equal(got, []string{"Renewal commission on account value", "Commission up to target", "Commission in excess of target"}) {
		t.Errorf("the items %v", got)
	}
	var rows []string
	e.wait(`[...document.querySelectorAll("[data-cost-list='` + list + `'] a.row")].every(r => r.querySelector(".lbl small") && r.querySelector("[data-tag]"))`)
	e.js(`[...document.querySelectorAll("[data-cost-list='`+list+`'] a.row")].map(r => r.querySelector(".lbl small").textContent + " | " + r.querySelector("[data-tag]").textContent)`, &rows)
	if len(rows) != 3 || !strings.HasSuffix(rows[0], "| Renewal") || rows[1] != "85% of premium up to target in policy year 1, 5% in policy years 2–5, then 2% | Year 1 heaped" {
		t.Errorf("UL's rows %q", rows)
	}
	rb := e.readBackFor("commissions")
	if !strings.Contains(rb, "Heaped in policy year 1, renewal after: Commission up to target 85% of premium up to target in policy year 1") || !strings.Contains(rb, "Renewal: Renewal commission on account value ") {
		t.Errorf("UL's read-back %q", rb)
	}
	e.openCostItem(list, 1)
	if bases := e.optionsIn(costRow(list, "charged_on") + " select"); !slices.Equal(bases, basesInOrder(assumptions.CommissionBases, "account_value", "premium_up_to_target", "premium_excess_of_target", "per_policy", "per_1000_face", "premiums_paid_to_date")) {
		t.Errorf("UL's commission bases %v", bases)
	}
	e.typeIn(costRow(list, "name")+" input", "Target commission")
	e.chargesShot("UI01_4d_ul_commissions")
	e.save()
	after, _ := os.ReadFile(p)
	b, err := loadBasis(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(b.CommissionItems) != 3 || b.CommissionItems[1].Name != "Target commission" || b.CommissionItems[1].On != assumptions.OnPremiumUpToTarget {
		t.Errorf("saved commissions %+v", b.CommissionItems)
	}
	// (The first item's line comment, on its flow list, is not kept by the
	// save.)
	if d := lineDiff(before, after); !slices.Contains(d, "+    - name: Target commission") || !slices.Contains(d, "-    - name: Commission up to target") || len(d) > 4 {
		t.Errorf("saving changed %q", d)
	}
	// A new commission starts on premium up to target: UL takes no
	// commission on premium, the list's blank base.
	e.open("/product/ul/commissions")
	e.addCostItem(list, "Bonus commission", map[string]string{"rate": "0.01"})
	e.save()
	if b, err = loadBasis(p); err != nil {
		t.Fatal(err)
	}
	if len(b.CommissionItems) != 4 || b.CommissionItems[3].Name != "Bonus commission" || b.CommissionItems[3].On != assumptions.OnPremiumUpToTarget {
		t.Errorf("the new commission %+v", b.CommissionItems)
	}
	e.noErrors("commissions at target")
}

// Expenses (UI01_4d, EC1, EC2b; a new FDA's): no items yet, Maintenance
// ending in the premium tax (a muted crumb to Premiums, where it is set)
// and Add expense; an item's base a choice of the bases the FDA takes (no
// per 1,000 of face); the items added save as the list, an acquisition
// expense under Acquisition with no When, and the read-back names them by
// what they count as, a per-policy amount growing with its inflation.
func TestExpensesTable(t *testing.T) {
	e := newEnvWith(t, emptyProjection)
	e.newProduct("fda", "f1")
	e.toSection("expenses")
	const list = "expenses.items"
	e.wait(`!!document.querySelector("[data-add-item='` + list + `']")`)
	var page struct {
		Crumb string
		Picks int
		InMnt bool
	}
	e.js(`(() => ({ Crumb: (document.querySelector("a[data-crumb=premiums]") || {}).textContent || "",
		InMnt: !!document.querySelector("[data-group=Maintenance] [data-list='expenses.items/maintenance'] a[data-crumb=premiums]"),
		Picks: document.querySelectorAll(".picks, [data-add-expense]").length }))()`, &page)
	if groups := e.costGroups(); !slices.Equal(groups, []string{"Maintenance", "All expenses", "Read-back"}) {
		t.Errorf("the groups %v", groups)
	}
	if page.Crumb != "Premium taxSet on Premiums ›" || !page.InMnt || page.Picks != 0 {
		t.Errorf("the crumb %q (in Maintenance %v), %d tick lists", page.Crumb, page.InMnt, page.Picks)
	}
	if rb := e.readBackFor("expenses"); rb != "No expenses." {
		t.Errorf("no expenses read back %q", rb)
	}
	p := filepath.Join(e.td, "liability_assumptions_f1.yaml")
	e.addCostItem(list, "Acquisition per policy", map[string]string{"counts_as": "acquisition", "charged_on": "per_policy", "rate": "250"})
	e.openCostItem(list, 0)
	if bases := e.optionsIn(costRow(list, "charged_on") + " select"); !slices.Equal(bases, basesInOrder(assumptions.ExpenseBases, "per_policy", "premium", "account_value", "premiums_paid_to_date")) {
		t.Errorf("the FDA's expense bases %v", bases)
	}
	var when bool
	if e.js(`!!document.querySelector("`+costPage(list)+` [data-group=When]")`, &when); when {
		t.Error("an acquisition expense shows When")
	}
	e.toSection("expenses")
	e.addCostItem(list, "Acquisition share of first-year premium", map[string]string{"counts_as": "acquisition", "charged_on": "premium", "rate": "0.1"})
	if groups := e.costGroups(); !slices.Equal(groups, []string{"Acquisition", "Maintenance", "All expenses", "Read-back"}) {
		t.Errorf("the groups %v", groups)
	}
	e.wait(`document.querySelector('[data-readback-for="expenses"]').textContent === "Acquisition: Acquisition per policy $250 per policy; Acquisition share of first-year premium 10% of first-year premium."`)
	e.save()
	b, err := loadBasis(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(b.ExpenseItems) != 2 || b.ExpenseItems[0].Name != "Acquisition per policy" || !b.ExpenseItems[0].Acquisition ||
		b.ExpenseItems[1].On != assumptions.OnPremium {
		t.Errorf("saved expenses %+v", b.ExpenseItems)
	}
	// Inflation grows the per-policy amount.
	e.openCostItem(list, 0)
	e.typeIn(costRow(list, "inflation")+" input", "0.025")
	e.toSection("expenses")
	e.wait(`document.querySelector('[data-readback-for="expenses"]').textContent === "Acquisition: Acquisition per policy $250 per policy, growing 2.5% a year; Acquisition share of first-year premium 10% of first-year premium."`)
	e.chargesShot("UI01_4d_fda_expenses")
	// The crumb leads to Premiums, where the premium tax is set.
	e.clickSel("a[data-crumb=premiums]")
	e.wait(`location.hash.startsWith("#/product/f1/premiums") && !!document.querySelector("[id='field-expenses.premium_tax']")`)
	e.save()
	if b, err = loadBasis(p); err != nil || len(b.ExpenseItems) != 2 {
		t.Fatalf("saved: %v %+v", err, b)
	}
	if x, _ := b.ExpenseItems[0].Inflation.For(assumptions.Policy{}); x != 0.025 {
		t.Errorf("saved inflation %v", x)
	}
	e.noErrors("expenses")
}
