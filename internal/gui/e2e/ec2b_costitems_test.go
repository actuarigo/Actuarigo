//go:build e2e

package e2e

// EC2b: the Expenses and Commissions pages, a list row per item and a
// sub-page each (web/costitems.js).

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// An expense on FIA: the page's groups (Acquisition, Maintenance ending in
// the premium tax and Add expense); Add expense opens a new item's
// sub-page (named Expense, maintenance, per policy: a rate in $ a year);
// its base, rate and years set, and its name, read back on its page and in
// its row; saved and reopened, the same; Duplicate and Remove from the ⋯
// menu; By policy year in the rate's menu opens its table page.
func TestEC2bExpenseItem(t *testing.T) {
	e := newEnv(t)
	p := filepath.Join(e.td, "liability_assumptions_fia.yaml")
	const list = "expenses.items"
	e.open("/product/fia/expenses")
	e.wait(`!!document.querySelector("[data-add-item='` + list + `']")`)
	if groups := e.costGroups(); !slices.Equal(groups, []string{"Acquisition", "Maintenance", "All expenses", "Read-back"}) {
		t.Errorf("the groups %v", groups)
	}
	var lists struct{ Acq, Mnt []string }
	e.js(`({ Acq: [...document.querySelectorAll("[data-list='expenses.items/acquisition'] a.row:not([data-crumb])")].map(r => r.dataset.item),
		Mnt: [...document.querySelectorAll("[data-list='expenses.items/maintenance'] a.row:not([data-crumb])")].map(r => r.dataset.item) })`, &lists)
	if !slices.Equal(lists.Acq, []string{"Acquisition per policy", "Acquisition share of first-year premium"}) ||
		!slices.Equal(lists.Mnt, []string{"Maintenance per policy", "Maintenance share of account value"}) {
		t.Errorf("the rows %+v", lists)
	}
	e.wait(`[...document.querySelectorAll("[data-cost-list='expenses.items'] a.row .lbl small")].length === 4`)

	// Add expense: the new item's page.
	e.clickSel("[data-add-item='" + list + "']")
	e.wait(`/\/expenses\/4$/.test(location.hash.split("?")[0]) && !!document.querySelector("` + costRow(list, "rate") + `")`)
	var page struct {
		Name, Counts, On, Unit string
		Groups                 []string
	}
	read := func() {
		e.js(`(() => { const p = document.querySelector("`+costPage(list)+`"); const ch = p.querySelector("[data-row=counts_as] input:checked");
			return { Name: p.querySelector("[data-row=name] input").value, Counts: ch ? p.querySelector("label[for='" + ch.id + "']").textContent : "",
				On: p.querySelector("[data-row=charged_on] select").value, Unit: p.querySelector("[data-row=rate]").textContent,
				Groups: [...p.querySelectorAll("section.kgroup")].map(g => g.dataset.group) }; })()`, &page)
	}
	read()
	if page.Name != "Expense" || page.Counts != "Maintenance" || page.On != "per_policy" || !strings.Contains(page.Unit, "$ / yr") ||
		!slices.Equal(page.Groups, []string{"", "Amount", "When", "Read-back"}) {
		t.Errorf("a new expense's page %+v", page)
	}
	// FIA's bases: EC2a's indexed and fixed account value among them.
	if bases := e.optionsIn(costRow(list, "charged_on") + " select"); !slices.Contains(bases, "indexed_account_value") || !slices.Contains(bases, "fixed_account_value") || !slices.Contains(bases, "premiums_paid_to_date") {
		t.Errorf("FIA's expense bases %v", bases)
	}
	// The blanks in the page's words: no inflation, from issue, for life.
	var blanks []string
	e.js(`["inflation", "from_policy_year", "to_policy_year"].map(k => { const r = document.querySelector("`+costPage(list)+` [data-row='" + k + "']");
		return (r.querySelector("input[data-default]") || {}).placeholder + " | " + (r.querySelector(".unit") || {}).textContent; })`, &blanks)
	if !slices.Equal(blanks, []string{"none | rate / yr", "from issue | year", "for life | year"}) {
		t.Errorf("the blanks %q", blanks)
	}
	e.typeIn(costRow(list, "name")+" input", "Home office")
	e.chooseIn(costRow(list, "charged_on")+" select", "account_value")
	e.wait(`document.querySelector("` + costRow(list, "rate") + `").textContent.includes("rate / yr")`)
	e.typeIn(costRow(list, "rate")+" input", "0.002")
	e.typeIn(costRow(list, "from_policy_year")+" input", "3")
	e.typeIn(costRow(list, "to_policy_year")+" input", "10")
	const words = "0.2% a year of the account value at the start of each month, paid monthly, in policy years 3–10"
	// The read-back is asked again after each change (150 ms after the
	// last): wait for the words of the last one, To included.
	e.wait(`!document.querySelector("[data-readback=expense]").classList.contains("pending") && document.querySelector("[data-readback=expense]").textContent.includes("` + words + `")`)
	var said string
	e.js(`document.querySelector("[data-readback=expense]").textContent`, &said)
	if !strings.Contains(said, words) {
		t.Errorf("the item's read-back %q", said)
	}
	e.vpShot("ec2b_fia_expense_item")
	// The rate by policy year: its table page.
	e.pickSource(costRow(list, "rate"), "more:By policy year")
	e.wait(`location.hash.includes("table:expenses.items[4].rate_by_policy_year")`)
	e.js(`(history.back(), true)`, nil)
	e.wait(`/\/expenses\/4$/.test(location.hash.split("?")[0]) && !!document.querySelector("` + costRow(list, "rate_by_policy_year") + `")`)
	e.pickSource(costRow(list, "rate_by_policy_year"), "more:One rate")
	e.wait(`!!document.querySelector("` + costRow(list, "rate") + ` input")`)
	e.typeIn(costRow(list, "rate")+" input", "0.002")

	// Its row.
	e.toSection("expenses")
	row := "[data-list='expenses.items/maintenance'] a.row[data-item='Home office']"
	e.wait(`(document.querySelector("` + row + ` .lbl small") || {}).textContent === "0.2% of the account value a year in policy years 3–10"`)
	// All expenses › Scale: every item times it, in the read-back.
	scale := "[id='field-expenses.scale']"
	e.wait(`!!document.querySelector("` + scale + ` input")`)
	var note string
	e.js(`(document.querySelector("`+scale+` .lbl small") || {}).textContent || ""`, &note)
	if note != "Multiplies every expense above, not premium tax" {
		t.Errorf("the scale's note %q", note)
	}
	e.typeIn(scale+" input", "1.1")
	e.wait(`document.querySelector('[data-readback-for="expenses"]').textContent.endsWith("Every expense item is multiplied by 1.1; premium tax and commissions are not.")`)
	e.save()
	fileHas(t, p, "scale: 1.1", "- name: Home office", "charged_on: account_value", "rate: 0.002", "from_policy_year: 3", "to_policy_year: 10")
	// Reopened: the same.
	e.open("/product/fia/expenses/4")
	e.wait(`!!document.querySelector("` + costRow(list, "rate") + ` input")`)
	read()
	var nums struct{ Rate, From, To string }
	e.js(`({ Rate: document.querySelector("`+costRow(list, "rate")+` input").value, From: document.querySelector("`+costRow(list, "from_policy_year")+` input").value,
		To: document.querySelector("`+costRow(list, "to_policy_year")+` input").value })`, &nums)
	if page.Name != "Home office" || page.On != "account_value" || nums != (struct{ Rate, From, To string }{"0.002", "3", "10"}) {
		t.Errorf("reopened %+v %+v", page, nums)
	}

	// Duplicate: the copy after it, opened; Remove asks, then takes it out.
	e.frameMenuPick("Duplicate")
	e.wait(`/\/expenses\/5$/.test(location.hash.split("?")[0]) && document.querySelector("` + costRow(list, "name") + ` input").value === "Home office_COPY"`)
	e.frameMenuPick("Remove expense")
	e.wait(`!!document.querySelector("dialog")`)
	e.click("dialog", "Remove")
	e.wait(`/\/expenses$/.test(location.hash.split("?")[0]) && !document.querySelector("[data-cost-list='expenses.items'] a.row[data-item='Home office_COPY']")`)
	if got := e.itemNames(list); len(got) != 5 || got[4] != "Home office" {
		t.Errorf("after Remove %v", got)
	}
	// Remove the first: the file's list one shorter.
	e.open("/product/fia/expenses/0")
	e.wait(`!!document.querySelector("[data-page-more]")`)
	e.frameMenuPick("Remove expense")
	e.wait(`!!document.querySelector("dialog")`)
	e.click("dialog", "Remove")
	e.wait(`/\/expenses$/.test(location.hash.split("?")[0]) && !document.querySelector("[data-cost-list='expenses.items'] a.row[data-item='Acquisition per policy']")`)
	e.save()
	b, err := loadBasis(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(b.ExpenseItems) != 4 || b.ExpenseItems[0].Name != "Acquisition share of first-year premium" || b.ExpenseItems[3].Name != "Home office" {
		t.Errorf("saved %+v", b.ExpenseItems)
	}
	e.noErrors("expense item")
}

// A commission's sub-page on UL: Name, Amount (Charged on, Rate), When;
// Treatment: Heaped or renewal, and Charged back while chargebacks are
// on, each saved; the row's tag and the page's read-back follow, naming
// an item not charged back.
func TestEC2bCommissionTreatment(t *testing.T) {
	e := newEnv(t)
	p := filepath.Join(e.td, "liability_assumptions_ul.yaml")
	const list = "commissions.items"
	e.open("/product/ul/commissions")
	e.wait(`!!document.querySelector("[data-add-item='` + list + `']")`)
	// Add commission: a UL takes no premium, so premium up to target.
	e.clickSel("[data-add-item='" + list + "']")
	e.wait(`/\/commissions\/3$/.test(location.hash.split("?")[0]) && !!document.querySelector("` + costRow(list, "charged_on") + ` select")`)
	var on string
	e.js(`document.querySelector("`+costRow(list, "charged_on")+` select").value`, &on)
	if on != "premium_up_to_target" {
		t.Errorf("a new UL commission is charged on %q", on)
	}
	e.frameMenuPick("Remove commission")
	e.wait(`!!document.querySelector("dialog")`)
	e.click("dialog", "Remove")
	e.wait(`/\/commissions$/.test(location.hash.split("?")[0]) && !!document.querySelector("[data-add-item='` + list + `']")`)
	if !e.has("#feature-chargebacks .switch input:checked") {
		e.clickSel("#feature-chargebacks .switch input")
		e.wait(`!!document.querySelector('[id="field-commissions.chargebacks.base"]')`)
	}
	e.vpShot("ec2b_ul_commissions_chargebacks")
	e.openCostItem(list, 2)
	var groups []string
	e.js(`[...document.querySelectorAll("`+costPage(list)+` section.kgroup")].map(g => g.dataset.group)`, &groups)
	if !slices.Equal(groups, []string{"", "Amount", "When", "Treatment", "Read-back"}) {
		t.Errorf("the groups %v", groups)
	}
	var opts []string
	e.js(`[...document.querySelectorAll("`+costRow(list, "heaped")+` select option")].map(o => o.textContent)`, &opts)
	if !slices.Equal(opts, []string{"Default — heaped in policy year 1", "Heaped", "Renewal"}) {
		t.Errorf("Heaped or renewal offers %v", opts)
	}
	e.chooseIn(costRow(list, "heaped")+" select", "heaped")
	e.segIn(costRow(list, "charged_back"), "Charged back", "No")
	e.vpShot("ec2b_ul_commission_item")
	e.toSection("commissions")
	e.wait(`(document.querySelector("[data-cost-list='commissions.items'] a.row[data-item='Commission in excess of target'] [data-tag]") || {}).textContent === "Heaped"`)
	e.wait(`document.querySelector('[data-readback-for="commissions"]').textContent.includes("Commission in excess of target is not charged back.")`)
	e.save()
	b, err := loadBasis(p)
	if err != nil {
		t.Fatal(err)
	}
	if it := b.CommissionItems[2]; it.Heaped != assumptions.HeapedYes || !it.NoChargeback {
		t.Errorf("saved: heaped %v, not charged back %v", it.Heaped, it.NoChargeback)
	}
	fileHas(t, p, `heaped: "yes"`, `charged_back: "no"`)
	// Default and Yes are the blanks: saved, neither key is written.
	e.openCostItem(list, 2)
	e.chooseIn(costRow(list, "heaped")+" select", "default")
	e.segIn(costRow(list, "charged_back"), "Charged back", "Yes")
	e.toSection("commissions")
	e.wait(`(document.querySelector("[data-cost-list='commissions.items'] a.row[data-item='Commission in excess of target'] [data-tag]") || {}).textContent === "Year 1 heaped"`)
	e.save()
	if raw, _ := os.ReadFile(p); strings.Contains(string(raw), "heaped:") || strings.Contains(string(raw), "charged_back:") {
		t.Errorf("the blanks written:\n%s", raw)
	}
	// Chargebacks off: no Charged back on the commission's page.
	e.clickSel("#feature-chargebacks .switch input")
	e.wait(`!document.querySelector('[id="field-commissions.chargebacks.base"]')`)
	e.openCostItem(list, 2)
	if e.has(costRow(list, "charged_back")) || !e.has(costRow(list, "heaped")) {
		t.Error("chargebacks off: Charged back shown, or Heaped or renewal gone")
	}
	e.noErrors("commission treatment")
}

// A sensitivity's expenses (SN2b on EC2b's pages): a base item's rate
// changed on its sub-page saves the sensitivity's list, the base's file
// untouched; the list's page says the list is the sensitivity's own, and
// Reset to Base takes it out.
func TestEC2bSensitivityExpenses(t *testing.T) {
	e := newEnv(t)
	base := filepath.Join(e.td, "liability_assumptions_fia.yaml")
	baseBefore, _ := os.ReadFile(base)
	p := filepath.Join(e.td, "sens", "fia_s.yaml")
	os.MkdirAll(filepath.Dir(p), 0o755)
	os.WriteFile(p, []byte("format_version: 2\n\nextends: ../liability_assumptions_fia.yaml\n"), 0o644)
	const list = "expenses.items"
	e.openSens("fia_s", "fia", p, "expenses")
	e.open(sensRoute("fia_s", "fia", "expenses/2"))
	rate := costRow(list, "rate")
	e.wait(`!!document.querySelector("` + rate + ` .num[data-source=base]")`)
	e.clickSel(rate + " .num .src")
	e.wait(`!!document.querySelector(".kmenu button[data-value=value]")`)
	e.clickSel(".kmenu button[data-value=value]")
	e.wait(`!!document.querySelector("` + rate + ` .num[data-source=value] input")`)
	e.typeIn(rate+" .num[data-source=value] input", "90")
	e.vpShot("ec2b_sensitivity_expense_item")
	var saved bool
	if e.js(saveClick, &saved); !saved {
		t.Fatal("not saved")
	}
	raw, _ := os.ReadFile(p)
	if !strings.Contains(string(raw), "expenses:") || !strings.Contains(string(raw), "rate: 90") || !strings.Contains(string(raw), "Maintenance per policy") {
		t.Errorf("the sensitivity's file:\n%s", raw)
	}
	if after, _ := os.ReadFile(base); string(after) != string(baseBefore) {
		t.Error("the base's file changed")
	}
	// The list: the sensitivity's own; Reset to Base takes it out.
	e.open(sensRoute("fia_s", "fia", "expenses"))
	e.wait(`!!document.querySelector("[data-sens-list]") && !!document.getElementById("reset-base")`)
	e.vpShot("ec2b_sensitivity_expenses")
	e.clickSel("#reset-base")
	e.wait(`!document.querySelector("[data-sens-list]")`)
	if e.js(saveClick, &saved); !saved {
		t.Fatal("not saved")
	}
	if raw, _ := os.ReadFile(p); strings.Contains(string(raw), "expenses:") {
		t.Errorf("Reset to Base left the expenses in the file:\n%s", raw)
	}
	e.noErrors("sensitivity expenses")
}

// Each page and an item's sub-page on FIA, UL (the target splits) and
// term (face, a rate varying by plan): drawn with no page error, no
// engine key name, no Required tag; with VP_SHOTS set, each captured at
// 1400×1100.
func TestEC2bPages(t *testing.T) {
	e := newEnv(t)
	keys := regexp.MustCompile(`\b(charged_on|counts_as|per_policy|per_1000_face|account_value|premium_up_to_target|premium_excess_of_target|rate_by_policy_year|from_policy_year|to_policy_year|charged_back)\b`)
	for _, at := range []struct{ line, route, shot string }{
		{"fia", "expenses", "ec2b_fia_expenses"}, {"fia", "expenses/2", "ec2b_fia_expense_maintenance"},
		{"fia", "commissions", "ec2b_fia_commissions"}, {"fia", "commissions/0", "ec2b_fia_commission_item"},
		{"ul", "expenses", "ec2b_ul_expenses"}, {"ul", "expenses/5", "ec2b_ul_expense_item"},
		{"ul", "commissions", "ec2b_ul_commissions"}, {"ul", "commissions/1", "ec2b_ul_commission_target"},
		{"term", "expenses", "ec2b_term_expenses"}, {"term", "expenses/1", "ec2b_term_expense_face"},
		{"term", "commissions", "ec2b_term_commissions"}, {"term", "commissions/0", "ec2b_term_commission_by_plan"},
	} {
		e.open("/product/" + at.line + "/" + at.route)
		if strings.Contains(at.route, "/") {
			e.wait(`!!document.querySelector(".kcostitem [data-readback]") && !document.querySelector(".kcostitem [data-readback]").classList.contains("pending")`)
		} else {
			e.wait(`!!document.querySelector("[data-cost-list] a.row .lbl small") && !!document.querySelector("[data-readback-for]") && !document.querySelector("[data-readback-for]").classList.contains("pending")`)
		}
		var text string
		e.js(`document.querySelector("#main .kpage").innerText`, &text)
		if k := keys.FindString(text); k != "" {
			t.Errorf("%s/%s shows the key %s:\n%s", at.line, at.route, k, text)
		}
		e.noRequiredTags(at.line + "/" + at.route)
		e.vpShot(at.shot)
	}
	e.noErrors("EC2b pages")
}

// A SPIA's Expenses: the premium tax its own row at the end of Maintenance
// (no Premiums page holds it), saved from there.
func TestEC2bSpiaPremiumTax(t *testing.T) {
	e := newEnv(t)
	e.open("/product/spia/expenses")
	tax := "[data-list='expenses.items/maintenance'] [id='field-expenses.premium_tax']"
	e.wait(`!!document.querySelector("` + tax + ` input") && !document.querySelector("a[data-crumb=premiums]")`)
	e.typeIn(tax+" input", "0.015")
	e.wait(`document.querySelector('[data-readback-for="expenses"]').textContent.includes("Premium tax: 1.5% of each premium.")`)
	e.save()
	fileHas(t, filepath.Join(e.td, "liability_assumptions_spia.yaml"), "premium_tax: 0.015")
	e.noErrors("SPIA premium tax")
}

// An Every product save must keep both source selections when the
// sensitivity is opened again from disk.
func TestEveryProductCostSources(t *testing.T) {
	e, model := sn2aEnv(t)
	layout := filepath.Join(model, "inforce_layout.yaml")
	raw, err := os.ReadFile(layout)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(layout, append(raw, []byte("\nattributes:\n  start: {column: pay_years}\n")...), 0644); err != nil {
		t.Fatal(err)
	}
	table := filepath.Join(model, "cost.csv")
	if err := os.WriteFile(table, []byte("plan_code,value\nSPDA7,37\n"), 0644); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(model, "sens", "all_lapse_all.yaml")
	if err := os.WriteFile(path, []byte("format_version: 2\nexpenses:\n  items: [{name: Probe, charged_on: per_policy, rate: 12}]\n"), 0644); err != nil {
		t.Fatal(err)
	}
	route := sensRoute("lapse_all", "", "expenses/0")
	rate := costRow("expenses.items", "rate")
	year := costRow("expenses.items", "from_policy_year")
	e.open(route)
	e.srcTable(rate, table)
	e.srcColumn(year, "pay_years")
	if msg := e.isSave(); msg != "" {
		t.Fatal(msg)
	}
	e.open("/sensitivities/all")
	e.open(route)
	e.wait(`!!document.querySelector("` + rate + ` .src")`)
	if src, txt := e.srcShown(rate); src != "Table" || !strings.Contains(txt, "cost.csv") {
		t.Errorf("rate reopened as %s %q", src, txt)
	}
	if src, txt := e.srcShown(year); src != "In-force" || !strings.Contains(txt, "pay_years") {
		t.Errorf("start year reopened as %s %q", src, txt)
	}
	e.noErrors("Every product expense sources")
}
