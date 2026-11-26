//go:build e2e

package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// The Lapse section on the kit (UI01_4a): the base rates as the standard
// field (a list by policy year a Table, varied by plan a Table that varies
// by plan, edited on its table page: TB3), the rates table's row, the
// shock lapse's share by policy year with each plan's surrender charge
// length under its label, When a policy lapses (moved from Modeling),
// dynamic lapse on a sub-page, the read-back.

const (
	ratesGrid = "[id='field-lapse.rates_by_policy_year']"
	skewGrid  = "[id='field-lapse.skew_by_policy_year']"
)

// varyBy picks a field from a standard field's Varies by… (TB3: a list by
// policy year becomes a Table that varies by it).
func (e *env) varyBy(sel, dim string) {
	e.t.Helper()
	e.openMenu(sel)
	e.clickSel(".kmenu button[data-value='more:Varies by…']")
	e.wait(`!!document.querySelector(".kmenu[data-menu=varies-by] button[data-value='dim:` + dim + `']")`)
	e.clickSel(".kmenu[data-menu=varies-by] button[data-value='dim:" + dim + "']")
	e.wait(`document.querySelector(` + jsString(sel+" [data-varied]") + `)?.dataset.view === "pivot"`)
}

// lapseReadBack is the Lapse (Surrenders) section's read-back, once it
// holds want.
func (e *env) lapseReadBack(want string) string {
	e.t.Helper()
	e.wait(`(() => { const r = document.getElementById("readback-lapse.rates_by_policy_year"); return !!r && r.textContent.includes(` + strconv.Quote(want) + `); })()`)
	var text string
	e.js(`document.getElementById("readback-lapse.rates_by_policy_year").textContent`, &text)
	return text
}

// sliceRows types rows (index, value) into the table page's slice for
// value (its switch), in place of the rows it holds.
func (e *env) sliceRows(dim, value string, rows [][2]string) {
	e.t.Helper()
	e.pick("[data-values-switch]", value)
	e.wait(`document.querySelector("[data-grid-title]").textContent.endsWith(` + jsString(value) + `)`)
	for {
		var n int
		e.js(`document.querySelectorAll("[data-table-page-of] [data-index-cell]").length`, &n)
		if n >= len(rows) {
			break
		}
		e.clickSel("[data-row-add]")
		e.wait(fmt.Sprintf(`document.querySelectorAll("[data-table-page-of] [data-index-cell]").length === %d`, n+1))
	}
	for i, r := range rows {
		e.typeIn(fmt.Sprintf(`[data-table-page-of] input[data-index-cell][data-row='%d']`, i), r[0])
		e.typeIn(fmt.Sprintf(`[data-table-page-of] input[data-row='%d'][data-col='0']`, i), r[1])
	}
}

// savedRules are a saved key's rules, each "plan=value" ("" for the
// fallback's plan).
func savedRules(t *testing.T, path, key string) []string {
	t.Helper()
	list, _ := savedKey(t, path, key).([]any)
	var out []string
	for _, r := range list {
		m, _ := r.(map[string]any)
		plan := ""
		if p, ok := m["plan"]; ok {
			plan = strings.Trim(strings.ReplaceAll(strings.TrimSpace(strings.Trim(fmtAny(p), "[]")), " ", ","), ",")
		}
		out = append(out, plan+"="+fmtAny(m["value"]))
	}
	return out
}

// scByPlan makes the UL fixture's surrender charge vary by plan: ULP's a
// 15-year table, the others' the fixture's 10-year one.
func scByPlan(e *env) {
	e.t.Helper()
	p := filepath.Join(e.td, "liability_assumptions_ul.yaml")
	raw, _ := os.ReadFile(p)
	const sc = "  surrender_charge_per_1000:\n    table: ul_sc_per_1000.csv\n"
	if !strings.Contains(string(raw), sc) {
		e.t.Fatal("not the UL fixture this test knows")
	}
	var b strings.Builder
	b.WriteString("issue_age,policy_year,rate\n")
	for age := 0; age <= 120; age++ {
		for y := 1; y <= 15; y++ {
			fmt.Fprintf(&b, "%d,%d,%d\n", age, y, 16-y)
		}
	}
	e.writeTable("ul_sc_15.csv", b.String())
	os.WriteFile(p, []byte(strings.Replace(string(raw), sc, "  surrender_charge_per_1000:\n    table:\n      - {plan: ULP, value: ul_sc_15.csv}\n      - {value: ul_sc_per_1000.csv}\n", 1)), 0o644)
}

// fmtAny is a saved value as text.
func fmtAny(v any) string { return fmt.Sprint(v) }

// UL › Lapse: the groups in the mockup's order; the rates a Table by
// policy year, varied by plan a Table that varies by plan, its table page a
// slice per plan, saved as rules by plan; the scale and addition as source
// fields.
func TestLapsePageVariesByPlan(t *testing.T) {
	e := newEnv(t)
	p := filepath.Join(e.td, "liability_assumptions_ul.yaml")
	e.open("/product/ul/lapse")
	e.wait(`!!document.querySelector("` + ratesGrid + ` .num[data-source=table][data-list]")`)
	if got := strings.Join(e.groupHeads(), "|"); got != "Base rates|Shock lapse|When a policy lapses|Dynamic lapse|Read-back" {
		t.Errorf("the groups: %s", got)
	}
	var labels []string
	e.js(`[...document.querySelectorAll("#main .kgroup .group .lbl > span:first-child, #main .kgroup .group .fname, #main .kgroup .feature .fhead .name")].map(x => x.textContent)`, &labels)
	for _, want := range []string{"Lapse rate, by policy year", "Scale", "Addition", "Shock lapse at an anniversary", "Lapse when this runs out", "Grace period", "Lapses within the year", "Dynamic lapse"} {
		if !strings.Contains(strings.Join(labels, "|"), want) {
			t.Errorf("no row %q in %q", want, labels)
		}
	}
	var dupKeys int
	e.js(`document.querySelectorAll("[id='field-lapse.rates_table']").length`, &dupKeys)
	if dupKeys != 0 {
		t.Error("the rates table is drawn beside the rates")
	}
	e.varyBy(ratesGrid, "plan")
	if f := e.listField(ratesGrid); f.Text != "By policy year · varies by plan" || f.Grid {
		t.Errorf("varied by plan: %+v", f)
	}
	e.clickSel(ratesGrid + " a[data-table-open]")
	e.wait(`!!document.querySelector("[data-table-page-of] [data-values-switch]")`)
	var plans []string
	e.js(`[...document.querySelectorAll("[data-values-switch] .seg label")].map(l => l.textContent)`, &plans)
	if strings.Join(plans, "|") != "UL1|ULP|ULPW" {
		t.Errorf("the table page's plans: %q", plans)
	}
	e.pick("[data-values-switch]", "ULP")
	e.typeIn("[data-table-page-of] input[data-row='0'][data-col='0']", "0.09")
	e.save()
	b, err := assumptions.LoadBasis(p)
	if err != nil {
		t.Fatal(err)
	}
	for plan, want := range map[string]float64{"UL1": 0.07, "ULP": 0.09} {
		w, err := b.LapseByPolicyYear.For(assumptions.Policy{PlanCode: plan})
		if err != nil || len(w) == 0 || w[0] != want {
			t.Errorf("%s: year 1 rate %v (%v), want %v", plan, w, err, want)
		}
	}
	if rules := savedRules(t, p, "lapse.rates_by_policy_year"); len(rules) < 3 {
		t.Errorf("saved rates by plan: %q", rules)
	}
	e.open("/product/ul/lapse")
	e.lapseReadBack("For plan ULP")
	e.noErrors("lapse by plan")
}

// The shock lapse: the switch shows the share; varied by plan, the field
// the surrender charge varies by, its small line each plan's surrender
// charge length; its table page a slice per plan; saved as
// lapse.skew_by_policy_year rules.
func TestLapseShockByPlan(t *testing.T) {
	e := newEnv(t)
	p := filepath.Join(e.td, "liability_assumptions_ul.yaml")
	scByPlan(e)
	e.open("/product/ul/lapse")
	e.wait(`!!document.querySelector("#feature-skew .switch input")`)
	var desc int
	e.js(`document.querySelectorAll("#feature-skew .desc").length`, &desc)
	if desc != 0 {
		t.Error("the shock switch has a line under its label")
	}
	e.clickSel("#feature-skew .switch input")
	e.wait(`!!document.querySelector("` + skewGrid + ` .num[data-source]")`)
	var title string
	e.js(`document.querySelector("`+skewGrid+` .lbl > span").textContent`, &title)
	if title != "Share of the year's lapses in its first month, by policy year" {
		t.Errorf("the share's label %q", title)
	}
	e.varyBy(skewGrid, "plan")
	e.wait(`(document.querySelector("` + skewGrid + ` [data-note]") || {}).textContent === "UL1 · 10-year SC, ULP · 15-year SC, ULPW · 10-year SC"`)
	e.clickSel(skewGrid + " a[data-table-open]")
	e.wait(`!!document.querySelector("[data-table-page-of] [data-values-switch]")`)
	e.sliceRows("plan", "UL1", [][2]string{{"1", "0"}, {"11", "0.4"}, {"12", "0"}})
	e.sliceRows("plan", "ULP", [][2]string{{"1", "0"}, {"16", "0.4"}, {"17", "0"}})
	e.sliceRows("plan", "ULPW", [][2]string{{"1", "0"}})
	e.save()
	if rules := savedRules(t, p, "lapse.skew_by_policy_year"); len(rules) != 3 || !strings.HasPrefix(rules[1], "ULP=") {
		t.Errorf("saved skew rules: %q", rules)
	}
	b, err := assumptions.LoadBasis(p)
	if err != nil {
		t.Fatal(err)
	}
	for plan, year := range map[string]int{"UL1": 11, "ULP": 16} {
		s, err := b.LapseSkew.For(assumptions.Policy{PlanCode: plan})
		if err != nil || assumptions.EndingVector(s).At(year) != 0.4 {
			t.Errorf("%s: skew %v (%v), want 0.4 in year %d", plan, s, err, year)
		}
	}
	e.open("/product/ul/lapse")
	if rb := e.lapseReadBack("40% of year 11's lapses fall in its first month"); !strings.Contains(rb, "For plan ULP, 40% of year 16's lapses fall in its first month.") {
		t.Errorf("the read-back: %q", rb)
	}
	e.noErrors("shock by plan")
}

// A rates table (lapse.rates_table): the row a table source field, its
// shape under the label, a chevron (and the field itself) to its page,
// the rates not in the file; the table's page; Value (Type rates instead)
// leaves the table for the rates; a long CSV picked from Table… is read
// through the rates' own key (TB3: no Import CSV).
func TestLapseImportCSV(t *testing.T) {
	e := newEnv(t)
	p := filepath.Join(e.td, "liability_assumptions_ul.yaml")
	e.writeTable("lapse_ul.csv", "plan_code,policy_year,rate\nUL1,1,0.06\nUL1,2,0.05\nULP,1,0.04\nULPW,1,0.03\n")
	raw, _ := os.ReadFile(p)
	os.WriteFile(p, []byte(regexp.MustCompile(`(?m)^  rates_by_policy_year: \[0\.07.*$`).ReplaceAllString(string(raw), "  rates_table: lapse_ul.csv")), 0o644)
	e.open("/product/ul/lapse")
	e.wait(`!!document.querySelector("[data-lapse-table='lapse_ul.csv']")`)
	e.wait(`document.querySelector("[data-table-shape]").textContent !== ""`)
	var row struct{ Shape, Linked, Href, Open string }
	e.js(`({ Shape: document.querySelector("[data-table-shape]").textContent, Linked: document.querySelector("[data-lapse-rates] .num.linked [data-linked]").textContent,
		Href: document.querySelector("[data-table-chev]").getAttribute("href"), Open: (document.querySelector("[data-lapse-rates] .num a[data-table-open]") || { getAttribute: () => "" }).getAttribute("href") })`, &row)
	if row.Shape != "plan code × policy year · 3 × 2" || row.Linked != "#lapse_ul" || !strings.HasSuffix(row.Href, "/product/ul/lapse/rates_table") || row.Open != row.Href {
		t.Errorf("the table row: %+v", row)
	}
	rb := e.lapseReadBack("Lapse rates come from lapse_ul.csv")
	if !strings.Contains(rb, "by plan code, by policy year") {
		t.Errorf("the read-back: %q", rb)
	}
	e.kitShot("UI01_4a_ul_lapse_table")

	// The table's page: its key column Varies by, a switch per value
	// (TB2b), the rows by policy year, its columns as the engine reads them.
	e.clickSel("[data-table-chev]")
	e.wait(`!!document.querySelector("[data-table-page-of='lapse.rates_table'] [data-varies-key='plan_code']") && !!document.querySelector("[data-table-page-of] [data-values-switch]") && !!document.querySelector("[data-table-col='plan_code'][data-how='matched']")`)
	var head string
	e.js(`document.querySelector("[data-table-page-of] table.tsheet th.k").textContent`, &head)
	if head != "Policy year" {
		t.Errorf("the table page's key column %q", head)
	}
	e.kitShot("UI01_4a_ul_lapse_table_page")

	e.open("/product/ul/lapse")
	e.wait(`!!document.querySelector("[data-lapse-rates] .num .src")`)
	e.clickSel("[data-lapse-rates] .num .src")
	e.wait(`!!document.querySelector(".kmenu button[data-value='typed']")`)
	if e.has(".kmenu button[data-value='grid']") {
		t.Error("a grid entry in the table row's menu")
	}
	e.clickSel(".kmenu button[data-value='typed']")
	e.wait(`!document.querySelector("[data-lapse-table]") && !!document.querySelector("` + ratesGrid + ` [data-varied]")`)
	var saved bool
	e.js(saveClick, &saved)
	if got := savedKey(t, p, "lapse.rates_table"); got != nil {
		t.Errorf("the table kept after Type rates instead: %v", got)
	}
	e.noErrors("rates table")
}

// When a policy lapses (moved from Modeling): Net cash value shows its
// sub-row, the grace period is set here and saved; Modeling no longer
// draws them.
func TestLapseWhenAPolicyLapses(t *testing.T) {
	e := newEnv(t)
	p := filepath.Join(e.td, "liability_assumptions_ul.yaml")
	e.open("/product/ul/lapse")
	const ncv = "[id='field-universal_life.net_cash_value_trigger_from_policy_year']"
	e.wait(`!!document.querySelector("[id='field-universal_life.lapse_trigger'] .seg")`)
	var shown bool
	e.js(`!!document.querySelector("`+ncv+`")`, &shown)
	if shown {
		t.Error("the net cash value's policy year shows on Account value")
	}
	e.pick("[id='field-universal_life.lapse_trigger']", "Net cash value")
	// A sub-row: a varied field's first row is indented (form.js fieldBox).
	e.wait(`!!document.querySelector("` + ncv + ` .row.sub")`)
	e.typeIn("[id='field-universal_life.grace_period_months'] input", "2")
	rb := e.lapseReadBack("A policy lapses 2 months after its net cash value runs out.")
	_ = rb
	e.kitShot("UI01_4a_ul_lapse_net_cash_value")
	var saved bool
	e.js(saveClick, &saved)
	if !saved {
		t.Fatal("the save did not complete")
	}
	if got := savedKey(t, p, "universal_life.grace_period_months"); got != uint64(2) && got != 2 && got != float64(2) {
		t.Errorf("saved grace period %v (%T)", got, got)
	}
	if got := savedKey(t, p, "universal_life.lapse_trigger"); got != "net_cash_value" {
		t.Errorf("saved lapse trigger %v", got)
	}
	e.toSection("modeling")
	var on struct{ Grace, Trigger, Monthly bool }
	e.js(`({ Grace: !!document.querySelector("[id='field-universal_life.grace_period_months']"), Trigger: !!document.querySelector("[id='field-universal_life.lapse_trigger']"),
		Monthly: !!document.querySelector("[id='field-lapse.monthly_conversion']") })`, &on)
	if on.Grace || on.Trigger || on.Monthly {
		t.Errorf("Modeling still draws the lapse mechanics: %+v", on)
	}
	e.noErrors("when a policy lapses")
}

// Dynamic lapse is a sub-page under its master switch: off, the row says
// Off; on, Market rate and Response, the formula and its example follow
// the inputs; saved; the row's small line is the formula in words.
func TestDynamicLapseSubPage(t *testing.T) {
	e := newEnv(t)
	p := filepath.Join(e.td, "liability_assumptions_fda.yaml")
	e.open("/product/fda/lapse")
	e.wait(`!!document.querySelector("[data-sub='dynamic']")`)
	var state string
	e.js(`document.querySelector("[data-sub='dynamic'] [data-state]").textContent`, &state)
	if state != "Off" {
		t.Errorf("the dynamic lapse row reads %q", state)
	}
	e.toSection("lapse/dynamic")
	e.wait(`!!document.querySelector("#feature-dynamic_lapse .switch input")`)
	e.clickSel("#feature-dynamic_lapse .switch input")
	e.wait(`!!document.querySelector("[data-dynamic-lapse]")`)
	if got := strings.Join(e.groupHeads(), "|"); got != "Market rate|Response" {
		t.Errorf("the sub-page's groups: %s", got)
	}
	var labels []string
	e.js(`[...document.querySelectorAll("[data-dynamic-lapse] .row .lbl")].map(l => l.firstChild.textContent)`, &labels)
	if strings.Join(labels, "|") != "Scenario tenor|× the tenor's rate|Spread|Sensitivity|Minimum multiple|Maximum multiple" {
		t.Errorf("the rows: %q", labels)
	}
	example := func() string {
		var s string
		e.js(`document.querySelector("[data-dynamic-lapse] [data-formula-example]").textContent`, &s)
		return s
	}
	if ex := example(); !strings.HasSuffix(ex, "dynamic multiple = 1 + 10 × 2% = 1.20; 8% becomes 8% × 1.20 = 9.6%.") {
		t.Errorf("the example: %q", ex)
	}
	e.typeIn(`[data-dynamic-lapse] [data-dyn='sensitivity'] input`, "12")
	e.typeIn(`[data-dynamic-lapse] [data-dyn='floor'] input`, "0.4")
	e.typeIn(`[data-dynamic-lapse] [data-dyn='cap'] input`, "1.1")
	if ex := example(); !strings.HasSuffix(ex, "dynamic multiple = 1 + 12 × 2% = 1.24, kept at 1.10; 8% becomes 8% × 1.10 = 8.8%.") {
		t.Errorf("the example after the inputs: %q", ex)
	}
	var small string
	e.js(`document.querySelector("[data-dyn-small='sensitivity']").textContent`, &small)
	if small != "12 adds 12% to the rate for each 1% gap" {
		t.Errorf("the sensitivity's line %q", small)
	}
	e.kitShot("UI01_4a_fda_dynamic_lapse")
	var saved bool
	e.js(saveClick, &saved)
	if !saved {
		t.Fatal("the save did not complete")
	}
	b, err := assumptions.LoadBasis(p)
	if err != nil {
		t.Fatal(err)
	}
	d, err := b.DynamicLapse.For(assumptions.Policy{PlanCode: "SPDA5"})
	if err != nil || d == nil || d.Sensitivity != 12 || d.Floor != 0.4 || d.Cap != 1.1 || d.Market.Tenor == "" {
		t.Errorf("saved dynamic lapse %+v (%v)", d, err)
	}
	e.toSection("lapse")
	e.wait(`document.querySelector("[data-sub='dynamic'] small").textContent !== ""`)
	e.js(`document.querySelector("[data-sub='dynamic'] small").textContent`, &small)
	e.js(`document.querySelector("[data-sub='dynamic'] [data-state]").textContent`, &state)
	if state != "On" || !strings.HasPrefix(small, "1 + 12 × (") || !strings.HasSuffix(small, "− credited rate), kept between 0.4 and 1.1") {
		t.Errorf("the dynamic lapse row: %q, %q", state, small)
	}
	if rb := e.lapseReadBack("Dynamic lapse is on"); !strings.Contains(rb, "between 0.4 and 1.1") {
		t.Errorf("the read-back: %q", rb)
	}
	e.noErrors("dynamic lapse")
}

// The Lapse page on each product: its groups (UI01_4a's table), and the
// spec's screenshots of UL, FIA, whole life and ISWL.
func TestLapsePagePerProduct(t *testing.T) {
	e := newEnv(t)
	scByPlan(e)
	for _, c := range []struct{ line, title, groups string }{
		{"ul", "Lapse", "Base rates|Shock lapse|When a policy lapses|Dynamic lapse|Read-back"},
		{"iul", "Lapse", "Base rates|Shock lapse|When a policy lapses|Dynamic lapse|Read-back"},
		{"fia", "Surrenders", "Base rates|Shock surrender|When a policy surrenders|Dynamic lapse|Read-back"},
		{"fda", "Surrenders", "Base rates|Shock surrender|When a policy surrenders|Dynamic lapse|Read-back"},
		{"iswl", "Lapse", "Base rates|Shock lapse|When a policy lapses|Read-back"},
		{"preneed", "Lapse", "Base rates|Shock lapse|When a policy lapses|Read-back"},
		{"endowment", "Lapse", "Base rates|Shock lapse|When a policy lapses|Read-back"},
	} {
		e.open("/product/" + c.line + "/lapse")
		e.wait(`!!document.getElementById("readback-lapse.rates_by_policy_year")`)
		var title string
		e.js(`document.getElementById("page-title").textContent`, &title)
		if got := strings.Join(e.groupHeads(), "|"); got != c.groups || title != c.title {
			t.Errorf("%s: %q, groups %s", c.line, title, got)
		}
		var dueDate bool
		e.js(`!!document.querySelector("[id='field-lapse.on_due_date']")`, &dueDate)
		if want := c.line == "preneed" || c.line == "endowment"; dueDate != want {
			t.Errorf("%s: lapses in a premium month drawn %v", c.line, dueDate)
		}
		switch c.line {
		case "ul":
			// Shock on, varied by plan; Net cash value; dynamic lapse on.
			e.clickSel("#feature-skew .switch input")
			e.wait(`!!document.querySelector("` + skewGrid + ` .num[data-source]")`)
			e.varyBy(skewGrid, "plan")
			e.wait(`(document.querySelector("` + skewGrid + ` [data-note]") || {}).textContent.includes("10-year SC")`)
			e.pick("[id='field-universal_life.lapse_trigger']", "Net cash value")
			e.wait(`!!document.querySelector("[id='field-universal_life.net_cash_value_trigger_from_policy_year']")`)
			e.kitShot("UI01_4a_ul_lapse")
			e.toSection("lapse/dynamic")
			e.wait(`!!document.querySelector("#feature-dynamic_lapse .switch input")`)
			e.kitShot("UI01_4a_ul_dynamic_lapse_off")
			e.clickSel("#feature-dynamic_lapse .switch input")
			e.wait(`!!document.querySelector("[data-dynamic-lapse]")`)
			e.kitShot("UI01_4a_ul_dynamic_lapse")
			var saved bool
			e.js(saveClick, &saved)
			if !saved {
				t.Fatal("the save did not complete")
			}
		case "fia", "iswl":
			e.kitShot("UI01_4a_" + c.line + "_lapse")
		}
	}
	// Whole life: Extended term while the election elects it.
	e.newProduct("whole_life", "w1")
	e.toSection("lapse")
	e.wait(`!!document.getElementById("readback-lapse.rates_by_policy_year")`)
	if got := strings.Join(e.groupHeads(), "|"); got != "Base rates|Shock lapse|When a policy lapses|Read-back" {
		t.Errorf("whole life taking the cash value: groups %s", got)
	}
	e.toSection("features")
	e.pick("[id='field-eti_election']", "Extended term")
	e.toSection("lapse")
	e.wait(`!!document.querySelector("[id='field-paid_up_lapse.rates_by_policy_year'] [data-varied]")`)
	if got := strings.Join(e.groupHeads(), "|"); got != "Base rates|Shock lapse|When a policy lapses|Extended term|Read-back" {
		t.Errorf("whole life on extended term: groups %s", got)
	}
	e.kitShot("UI01_4a_wl_lapse")
	e.noErrors("lapse per product")
}
