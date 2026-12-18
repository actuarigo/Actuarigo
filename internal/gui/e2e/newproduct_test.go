//go:build e2e

package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

// emptyProjection is a model with no products yet.
const emptyProjection = `valuation_date: 2026-01-31
horizon_years: 50
time_step: monthly
lines_of_business: []
`

// newProduct fills in + New product (product type id, name, blank) and
// creates it, choosing no in-force file when the file picker asks next,
// waiting for its page, which lands on Policies › In-force file (UI01_6a).
func (e *env) newProduct(typ, name string) {
	e.t.Helper()
	e.newProductWith(typ, name, "", nil, "")
}

// newProductWith is newProduct with the assumptions started as start
// ("copy of…", "based on…"; "" blank, from the product from) and, when
// file is set, the in-force file picked in the folders dirs below the
// model's: its identity fields then matched by name.
func (e *env) newProductWith(typ, name, start string, dirs []string, file string, from ...string) {
	e.t.Helper()
	e.open("/liabilities/products")
	e.js(`[...document.querySelectorAll("button")].find(b => b.textContent === "New product…").click()`, nil)
	e.wait(`!!document.querySelector("dialog select[aria-label='Product type']")`)
	src := ""
	if len(from) > 0 {
		src = from[0]
	}
	e.js(fmt.Sprintf(`(async () => {
		const d = document.querySelector("dialog");
		const sel = d.querySelector("select[aria-label='Product type']"); sel.value = %q; sel.dispatchEvent(new Event("change"));
		if (%q) {
			const st = d.querySelector("select[aria-label='Assumptions']"); st.value = %q; st.dispatchEvent(new Event("change"));
			await new Promise((r) => setTimeout(r, 30));
			const f = d.querySelector("select[aria-label='From product']"); if (f && %q) { f.value = %q; f.dispatchEvent(new Event("change")); }
		}
		const n = d.querySelector("input[aria-label='Name']"); n.value = %q;
		[...d.querySelectorAll(".dfoot button")].find(b => b.textContent === "Create").click();
		return true; })()`, typ, start, start, src, src, name), nil)
	// The file picker, next.
	if file == "" {
		e.noInforceFile()
	} else {
		e.wait(`!!document.querySelector("dialog .browser")`)
		e.pickSample(dirs, file)
	}
	e.wait(fmt.Sprintf(`location.hash.split("?")[0] === "#/product/%s/policies/inforce" && !!document.getElementById("page-title") && !!document.querySelector("#rail nav.list a")`, name))
	e.quietPage()
}

// noInforceFile answers New product's file picker, asked after Create,
// with Cancel: no in-force file yet.
func (e *env) noInforceFile() {
	e.t.Helper()
	e.wait(`!!document.querySelector("dialog .browser")`)
	e.js(`[...document.querySelectorAll("dialog .dfoot button")].find(b => b.textContent === "Cancel").click()`, nil)
}

// The product picker shows the products by their full names, grouped, and
// creating one writes its id to the projection.
func TestNewProductPicker(t *testing.T) {
	e := newEnv(t)
	e.open("/liabilities/products")
	e.js(`[...document.querySelectorAll("button")].find(b => b.textContent === "New product…").click()`, nil)
	e.wait(`!!document.querySelector("dialog select[aria-label='Product type']")`)
	var groups map[string][]string
	e.js(`Object.fromEntries([...document.querySelectorAll("dialog select[aria-label='Product type'] optgroup")].map(g => [g.label, [...g.children].map(o => o.textContent)]))`, &groups)
	found := false
	for _, o := range groups["Annuities"] {
		found = found || o == "Fixed deferred annuity (FDA / MYGA)"
	}
	if !found || len(groups["Life insurance"]) == 0 || groups["Life insurance"][0] != "Term life" {
		t.Errorf("the picker's groups: %v", groups)
	}
	var help string
	e.js(`(() => { const s = document.querySelector("dialog select[aria-label='Product type']"); s.value = "fda"; s.dispatchEvent(new Event("change")); return document.getElementById("product-type-help").textContent; })()`, &help)
	if !regexp.MustCompile(`declared rate`).MatchString(help) {
		t.Errorf("the FDA's description: %q", help)
	}
	e.js(`document.querySelector("dialog .dhead .x").click()`, nil)

	e.newProduct("fda", "f1")
	proj, _ := os.ReadFile(filepath.Join(e.td, "e2e_projection.yaml"))
	if !regexp.MustCompile(`name: f1\b[^\n]*\n?[^\n]*product: fda`).Match(proj) {
		t.Errorf("the projection does not hold f1 as product: fda:\n%s", proj)
	}
	var crumb string
	e.js(`document.getElementById("crumbs") ? document.getElementById("crumbs").textContent : document.body.textContent`, &crumb)
	if !regexp.MustCompile(`Fixed deferred annuity`).MatchString(crumb) {
		t.Errorf("the product page does not name the product type: %q", crumb)
	}
	e.noErrors("new product picker")
}

// A payout annuity started blank loads as it stands, with no mortality
// table: no deaths (SPEC_E1b). Its page's one muted note says so; the card
// and the projection's line list carry no chip (UI02_2b).
func TestNewBlankProduct(t *testing.T) {
	e := newEnvWith(t, emptyProjection)
	e.newProduct("spia", "t1")
	raw, err := os.ReadFile(filepath.Join(e.td, "liability_assumptions_t1.yaml"))
	if err != nil {
		t.Fatalf("no assumptions file: %v", err)
	}
	if regexp.MustCompile(`no_mortality|\n  table:`).Match(raw) {
		t.Errorf("the file names a mortality table:\n%s", raw)
	}
	var left int
	e.js(`document.querySelectorAll(".banner.finish, .banner.bad, #readiness [data-item=error]").length`, &left)
	if left != 0 {
		var text string
		e.js(`document.getElementById("banners").textContent + " " + document.getElementById("readiness").textContent`, &text)
		t.Errorf("a blank payout annuity does not load: %s", text)
	}
	if got := e.zeroNote(); got != "This product projects no deaths: the mortality table is blank." {
		t.Errorf("the zero note: %q", got)
	}
	e.screenshot("new_blank_product")

	// The card carries no status chip (UI02_2b): its name, the type, the
	// records and file, and the buttons.
	cardTag := func() string {
		e.open("/liabilities/products")
		e.wait(`!!document.querySelector("[data-line='t1'] .meta") && document.querySelector("[data-line='t1'] .meta").textContent !== ""`)
		var tag string
		e.js(`document.querySelector("[data-line='t1']").textContent`, &tag)
		return tag
	}
	if tag := cardTag(); regexp.MustCompile(`No mortality|incomplete|No lapses|optional features`).MatchString(tag) {
		t.Errorf("the card says %q, want no status chip", tag)
	}
	// The projection page's Liabilities (PJ3a): the product's row, no chip.
	e.open("/projections/settings?s=liabilities")
	e.wait(`!!document.querySelector("#products-card [data-row='t1']") && ` + quiet)
	var chips int
	e.js(`document.querySelectorAll("#products-card [data-row='t1'] :is(.nomort, .nolapse, .tag.warn, .tag.kwarn)").length`, &chips)
	if chips != 0 {
		t.Errorf("the projection's line list has %d status chips", chips)
	}

	// Choosing a table takes no deaths out of the note at once, and the
	// label off the card once saved.
	e.open("/product/t1/mortality")
	e.wait(`!!document.getElementById("field-mortality.table")`)
	e.js(`(() => { const i = document.getElementById("field-mortality.table").querySelector("input[type=text]"); i.focus(); i.value = "../tables/USA_Mortality/2015_preneed_basic_alb.csv"; i.dispatchEvent(new Event("input")); i.dispatchEvent(new Event("change")); return true; })()`, nil)
	if got := e.zeroNote(); got != "" {
		t.Errorf("a table chosen, the zero note says %q", got)
	}
	e.save()
	e.noErrors("new blank product")
}

// A blank UL (its COI and surrender charge tables, its mortality table
// blank) is not incomplete: nothing is required (UI02_2a). Its page lists
// no input to enter, its card no warning, and Settings' line can be
// ticked.
func TestNewBlankProductIncomplete(t *testing.T) {
	e := newEnvWith(t, emptyProjection)
	e.newProduct("ul", "u1")
	e.save()
	var todo []string
	e.js(`(async () => { await new Promise(r => setTimeout(r, 400)); return [...document.querySelectorAll("#readiness [data-item=error]")].map(li => li.textContent); })()`, &todo)
	if len(todo) != 0 {
		t.Fatalf("a blank UL lists %v to finish", todo)
	}
	e.open("/liabilities/products")
	e.wait(`!!document.querySelector("[data-line='u1']")`)
	var warn int
	e.js(`(async () => { await new Promise(r => setTimeout(r, 600)); return document.querySelectorAll("[data-line='u1'] .tag.warn").length; })()`, &warn)
	if warn != 0 {
		t.Errorf("the blank UL's card is tagged incomplete")
	}
	e.noErrors("new blank UL")
}
