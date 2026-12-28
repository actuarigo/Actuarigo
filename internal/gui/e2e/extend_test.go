//go:build e2e

package e2e

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/projection"
)

// ownKeys are a YAML file's lines that are not blank or comments.
func ownKeys(t *testing.T, path string) []string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var keys []string
	for _, l := range strings.Split(string(raw), "\n") {
		if strings.TrimSpace(l) != "" && !strings.HasPrefix(strings.TrimSpace(l), "#") {
			keys = append(keys, l)
		}
	}
	return keys
}

// aggregates reads each line's aggregate_cashflows.csv in a run's output
// folder, by the line's folder.
func aggregates(t *testing.T, out string) map[string][]byte {
	t.Helper()
	got := map[string][]byte{}
	filepath.WalkDir(out, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.Name() != "aggregate_cashflows.csv" {
			return err
		}
		rel, _ := filepath.Rel(out, filepath.Dir(path))
		got[rel], _ = os.ReadFile(path)
		return nil
	})
	return got
}

// sameRun runs term and term_x into out and checks their aggregate cash
// flows are byte-identical; it returns term's.
func (e *env) sameRun(proj, out string) []byte {
	e.t.Helper()
	e.runLine(proj, "term,term_x", out)
	got := aggregates(e.t, out)
	var a, b []byte
	for rel, x := range got {
		switch filepath.Base(rel) {
		case "term":
			a = x
		case "term_x":
			b = x
		}
	}
	if len(a) < 1000 || !bytes.Equal(a, b) {
		e.t.Fatalf("term_x's aggregate cash flows are not term's (folders %v)", keysOf(got))
	}
	return a
}

func keysOf(m map[string][]byte) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}

// Duplicate › Assumptions: extend writes a file of two keys over the
// line's; the new line projects as the source does, its page says what it
// is based on (Open goes to the source line) and names each inherited
// value's file; the source's page says the change reaches the new line,
// and a change to the source's mortality scalar moves both lines.
func TestDuplicateExtend(t *testing.T) {
	e := newEnv(t)
	e.open("/liabilities/products")
	e.wait(`!!document.querySelector("[data-line='term'] .acts")`)
	e.js(`[...document.querySelectorAll("[data-line='term'] .acts button")].find(b => b.textContent === "Duplicate").click()`, nil)
	e.wait(`!!document.querySelector("dialog select[aria-label='Assumptions']")`)
	var help string
	e.js(`document.querySelector("dialog .help").textContent`, &help)
	if !strings.Contains(help, "Extend: a file of its own that starts empty and inherits every value from this product's file") {
		t.Errorf("the help: %q", help)
	}
	e.js(`(() => {
		const d = document.querySelector("dialog");
		const n = d.querySelector("input[aria-label='Name']"); n.value = "term_x";
		const s = d.querySelector("select[aria-label='Assumptions']"); s.value = "extend"; s.dispatchEvent(new Event("change"));
		[...d.querySelectorAll(".dfoot button")].find(b => b.textContent === "Duplicate").click();
		return true; })()`, nil)
	e.wait(`!!document.querySelector("[data-line='term_x']")`)
	file := filepath.Join(e.td, "liability_assumptions_term_x.yaml")
	if got, want := strings.Join(ownKeys(t, file), "|"), "format_version: 2|extends: liability_assumptions_term.yaml|basis_name: term_x"; got != want {
		t.Errorf("the new file holds %q, want %q", got, want)
	}
	proj := filepath.Join(e.td, "e2e_projection.yaml")
	raw, _ := os.ReadFile(proj)
	if !regexp.MustCompile(`(?m)^  - \{name: term_x, .*assumptions: liability_assumptions_term_x\.yaml`).Match(raw) {
		t.Errorf("the projection does not point term_x at its file:\n%s", raw)
	}
	before := e.sameRun(proj, filepath.Join(t.TempDir(), "before"))

	// The new line's page: Based on, Open to term, tooltips naming the file.
	e.open("/product/term_x/mortality")
	e.wait(`!!document.getElementById("based-on") && !!document.querySelector("[id='field-mortality.scalar']")`)
	var based struct{ Text, Href, From, Title string }
	e.js(`({ Text: document.getElementById("based-on").textContent, Href: document.querySelector("#based-on a").getAttribute("href"),
		From: document.querySelector("[id='field-mortality.scalar']").dataset.from || "",
		Title: document.querySelector("[id='field-mortality.scalar'] .lbl").title })`, &based)
	if !strings.HasPrefix(based.Text, "Based on liability_assumptions_term.yaml") || based.Href != "#/product/term" {
		t.Errorf("the header: %q, Open %q", based.Text, based.Href)
	}
	if based.From != "liability_assumptions_term.yaml" || based.Title != "from liability_assumptions_term.yaml" {
		t.Errorf("mortality.scalar's source %q, tooltip %q", based.From, based.Title)
	}
	e.screenshot("extend_based_on")

	// The source's page: the banner, then a heavier mortality scalar.
	e.open("/product/term/mortality")
	e.wait(`!!document.getElementById("extended-by") && !!document.querySelector("[id='field-mortality.scalar'] [data-varied]")`)
	// Varied by one field: its values shown.
	e.js(`(() => { const b = document.querySelector("[id='field-mortality.scalar'] [data-varied-toggle][aria-expanded=false]"); if (b) b.click(); return true; })()`, nil)
	e.wait(`!!document.querySelector("[id='field-mortality.scalar'] input")`)
	var banner string
	e.js(`document.getElementById("extended-by").textContent`, &banner)
	if banner != "Changes here also apply to term_x." {
		t.Errorf("the banner: %q", banner)
	}
	var n int
	e.js(`(() => { const ins = [...document.querySelectorAll("[id='field-mortality.scalar'] input[type=text]")].filter(i => i.value === "0.2");
		ins.forEach(i => { i.value = "0.4"; i.dispatchEvent(new Event("input")); i.dispatchEvent(new Event("change")); }); return ins.length; })()`, &n)
	if n != 1 {
		t.Fatalf("found %d inputs holding the scalar 0.2", n)
	}
	e.save()
	if src, _ := os.ReadFile(filepath.Join(e.td, "liability_assumptions_term.yaml")); !regexp.MustCompile(`value: 0\.4\b`).Match(src) {
		t.Fatalf("the scalar was not saved:\n%s", src)
	}
	if after := e.sameRun(proj, filepath.Join(t.TempDir(), "after")); bytes.Equal(before, after) {
		t.Error("the source's heavier mortality did not move the lines")
	}
	e.noErrors("duplicate extend")
}

// New product › Assumptions: based on… another line's, for another product
// type: the file extends that line's and loads for the new product.
func TestNewProductBasedOn(t *testing.T) {
	e := newEnv(t)
	e.open("/liabilities/products")
	e.js(`[...document.querySelectorAll("button")].find(b => b.textContent === "New product…").click()`, nil)
	e.wait(`!!document.querySelector("dialog select[aria-label='Product type']")`)
	e.js(fmt.Sprintf(`(() => {
		const d = document.querySelector("dialog");
		const pick = (label, v) => { const s = d.querySelector("select[aria-label='" + label + "']"); s.value = v; s.dispatchEvent(new Event("change")); };
		pick("Product type", "whole_life");
		d.querySelector("input[aria-label='Name']").value = %q;
		pick("Assumptions", "based on…");
		pick("From product", "term");
		[...d.querySelectorAll(".dfoot button")].find(b => b.textContent === "Create").click();
		return true; })()`, "wl_on_term"), nil)
	e.noInforceFile()
	e.wait(`location.hash === "#/product/wl_on_term/policies/inforce" && !!document.getElementById("based-on")`)
	file := filepath.Join(e.td, "liability_assumptions_wl_on_term.yaml")
	if got, want := strings.Join(ownKeys(t, file), "|"), "format_version: 2|extends: liability_assumptions_term.yaml|basis_name: wl_on_term"; got != want {
		t.Errorf("the new file holds %q, want %q", got, want)
	}
	b, err := loadBasis(file)
	if err != nil {
		t.Fatalf("the file does not load: %v", err)
	}
	if err := projection.CheckBasis("whole_life", b); err != nil {
		t.Errorf("the file does not load as whole life: %v", err)
	}
	// Nothing wrong but what whole life's page requires and a term file
	// does not give: its maturity age.
	var bad []string
	e.js(`[...document.querySelectorAll(".banner.finish, .banner.bad, #readiness [data-item=error]")].map(x => x.textContent).filter(t => !/^Maturity age/.test(t))`, &bad)
	if len(bad) != 0 {
		t.Errorf("the page lists problems: %q", bad)
	}
	e.noErrors("new product based on")
}

// A product based on another with an MVA: its MVA switch (Product
// features › Market value adjustment) is on from the base; off asks first, naming the base's file and saying the
// change is this product's only; saved, the new file holds the override
// and loads, and the base is unchanged.
func TestBasedOnMVA(t *testing.T) {
	e := newEnvWith(t, emptyProjection[:len(emptyProjection)-len("lines_of_business: []\n")]+
		"scenarios: {interest: interest_scenarios.yaml, run: 1}\nlines_of_business:\n  - {name: fda_mva, product: fda, inforce: modelpoints_fda.csv, inforce_layout: inforce/actuarigo_fda.yaml, assumptions: fda_mva_base.yaml}\n")
	base := filepath.Join(e.td, "fda_mva_base.yaml")
	os.WriteFile(base, []byte(`format_version: 2
extends: liability_assumptions_fda.yaml
basis_name: fda_mva_base
account_value:
  contract:
    market_value_adjustment:
      formula: standard
      limit_to_surrender_charge: false
      period_months: 12
      renews: false
      market_rate: {tenor: 5y, scalar: 1.0, spread: 0.0}
`), 0o644)
	if b, err := loadBasis(base); err != nil || b.AccountValue == nil || !b.AccountValue.MVA.IsSet() {
		t.Fatalf("the base does not load with an MVA: %v", err)
	}
	before, _ := os.ReadFile(base)
	e.open("/liabilities/products")
	e.js(`[...document.querySelectorAll("button")].find(b => b.textContent === "New product…").click()`, nil)
	e.wait(`!!document.querySelector("dialog select[aria-label='Product type']")`)
	e.js(`(() => {
		const d = document.querySelector("dialog");
		const pick = (label, v) => { const s = d.querySelector("select[aria-label='" + label + "']"); s.value = v; s.dispatchEvent(new Event("change")); };
		pick("Product type", "fda");
		d.querySelector("input[aria-label='Name']").value = "fda_child";
		pick("Assumptions", "based on…");
		pick("From product", "fda_mva");
		[...d.querySelectorAll(".dfoot button")].find(b => b.textContent === "Create").click();
		return true; })()`, nil)
	// Loading projection settings (including the renewal curve) requires
	// an in-force file and layout on the new line too.
	e.pickPath(filepath.Join(e.td, "modelpoints_fda.csv"))
	e.wait(`location.hash === "#/product/fda_child/policies/inforce?attached=1" && !!document.getElementById("based-on")`)
	e.toSection("features/mva")
	e.wait(`!!document.querySelector("#feature-mva.on")`)
	e.clickSel("#feature-mva .switch")
	text := e.dialogText()
	if !strings.Contains(text, "They come from fda_mva_base.yaml") || !strings.Contains(text, "changes this product only") {
		t.Errorf("the confirmation does not name the base: %q", text)
	}
	e.click("dialog .dfoot", "Turn off")
	e.wait(`!document.querySelector("#feature-mva.on")`)
	child := filepath.Join(e.td, "liability_assumptions_fda_child.yaml")
	if msg := e.saveDocument(child); msg != "" {
		t.Fatal(msg)
	}

	own := strings.Join(ownKeys(t, child), "\n")
	if !strings.Contains(own, "extends: fda_mva_base.yaml") || !strings.Contains(own, "market_value_adjustment") {
		t.Errorf("the new file does not override the MVA:\n%s", own)
	}
	b, err := loadBasis(child)
	if err != nil {
		t.Fatalf("the new file does not load: %v", err)
	}
	if b.AccountValue.MVA.IsSet() {
		t.Error("the new file still has the base's MVA")
	}
	if after, _ := os.ReadFile(base); !bytes.Equal(before, after) {
		t.Errorf("the base changed:\n%s", after)
	}
	e.reload()
	e.wait(`!!document.querySelector("#feature-mva:not(.on)")`)
	e.noErrors("based on MVA")
}

// Shared templates: with no shared/ folder New product offers no
// Templates group; New template writes shared/<name>.yaml, whose page draws
// only fields every product takes; its mortality table, saved, is
// inherited by an FDA based on it (Templates above Products in the
// picker); a change to the template's table, confirmed, reaches the
// product's page with the product's file unchanged.
func TestSharedTemplate(t *testing.T) {
	e := newEnv(t)
	e.open("/liabilities/products")
	e.wait(`!!document.getElementById("templates")`)
	newProduct := func() {
		e.js(`[...document.querySelectorAll("button")].find(b => b.textContent === "New product…").click()`, nil)
		e.wait(`!!document.querySelector("dialog select[aria-label='Assumptions']")`)
		e.js(`(() => { const s = document.querySelector("dialog select[aria-label='Assumptions']"); s.value = "based on…"; s.dispatchEvent(new Event("change")); return true; })()`, nil)
	}
	groups := func() string {
		var g string
		e.js(`[...document.querySelectorAll("dialog select[aria-label='From product'] optgroup")].map(o => o.label).join(",")`, &g)
		return g
	}
	newProduct()
	if g := groups(); g != "" {
		t.Errorf("with no templates, From product has groups %q", g)
	}
	e.click("dialog .dfoot", "Cancel")

	// New template.
	e.click("#templates", "New template…")
	e.wait(`!!document.querySelector("dialog input[aria-label='Name']")`)
	e.typeIn("dialog input[aria-label='Name']", "std_mort")
	e.click("dialog .dfoot", "Create")
	e.wait(`location.hash.includes("template=1") && !!document.getElementById("template") && !!document.querySelector("[id='field-mortality.table']")`)
	file := filepath.Join(e.td, "shared", "std_mort.yaml")
	if got, want := strings.Join(ownKeys(t, file), "|"), "format_version: 2|basis_name: std_mort"; got != want {
		t.Errorf("the new template holds %q, want %q", got, want)
	}
	var fdaOnly bool
	e.js(`!!document.querySelector("[id='field-account_value.premium_type']")`, &fdaOnly)
	if fdaOnly {
		t.Error("the template's page draws an FDA-only field")
	}
	// A template's field is on Base, each product's own (SN2b P14); Value
	// types the table's file.
	e.wait(`!!document.querySelector("[id='field-mortality.table'] .num[data-source=base]")`)
	e.sensPick("[id='field-mortality.table']", "value")
	e.wait(`!!document.querySelector("[id='field-mortality.table'] input[type=text]")`)
	e.typeIn("[id='field-mortality.table'] input[type=text]", "../../tables/USA_Mortality/2012_iam_period_anb.csv")
	e.save()
	if raw, _ := os.ReadFile(file); !strings.Contains(string(raw), "table: ../../tables/USA_Mortality/2012_iam_period_anb.csv") || strings.Contains(string(raw), "extends") {
		t.Fatalf("the template:\n%s", raw)
	}
	e.screenshot("template_page")

	// The card, then an FDA based on it.
	e.open("/liabilities/products")
	e.wait(`!!document.querySelector("[data-template='std_mort']")`)
	var card string
	e.js(`document.querySelector("[data-template='std_mort']").textContent`, &card)
	e.screenshot("products_templates")
	if !strings.Contains(card, "Sets Mortality table") || !strings.Contains(card, "Not used by a product yet") {
		t.Errorf("the card: %q", card)
	}
	newProduct()
	if g := groups(); g != "Templates,Products" {
		t.Errorf("From product's groups: %q", g)
	}
	e.js(`(() => {
		const d = document.querySelector("dialog");
		const pick = (label, v) => { const s = d.querySelector("select[aria-label='" + label + "']"); s.value = v; s.dispatchEvent(new Event("change")); };
		pick("Product type", "fda");
		d.querySelector("input[aria-label='Name']").value = "fda_t";
		const from = d.querySelector("select[aria-label='From product']");
		pick("From product", [...from.options].find(o => o.textContent === "std_mort").value);
		[...d.querySelectorAll(".dfoot button")].find(b => b.textContent === "Create").click();
		return true; })()`, nil)
	e.noInforceFile()
	e.wait(`location.hash === "#/product/fda_t/policies/inforce" && !!document.getElementById("based-on")`)
	e.toSection("mortality")
	e.wait(`!!document.querySelector("[id='field-mortality.table'] input[type=text]")`)
	product := filepath.Join(e.td, "liability_assumptions_fda_t.yaml")
	if got, want := strings.Join(ownKeys(t, product), "|"), "format_version: 2|extends: shared/std_mort.yaml|basis_name: fda_t"; got != want {
		t.Errorf("the product's file holds %q, want %q", got, want)
	}
	productBefore, _ := os.ReadFile(product)
	var mort struct{ From, Value, Href string }
	read := func() {
		e.js(`({ From: document.querySelector("[id='field-mortality.table']").dataset.from || "",
			Value: document.querySelector("[id='field-mortality.table'] input[type=text]").title,
			Href: document.querySelector("#based-on a").getAttribute("href") })`, &mort)
	}
	read()
	if mort.From != "std_mort.yaml" || !strings.HasSuffix(mort.Value, "2012_iam_period_anb.csv") || !strings.Contains(mort.Href, "template=1") {
		t.Errorf("the product's mortality: %+v", mort)
	}

	// The template again: the banner, a new table, the confirmation.
	e.open(strings.TrimPrefix(mort.Href, "#"))
	e.wait(`!!document.getElementById("extended-by") && !!document.querySelector("[id='field-mortality.table'] input[type=text]")`)
	var banner string
	e.js(`document.getElementById("extended-by").textContent`, &banner)
	if banner != "Changes here also apply to fda_t." {
		t.Errorf("the banner: %q", banner)
	}
	e.typeIn("[id='field-mortality.table'] input[type=text]", "../../tables/USA_Mortality/2015_preneed_basic_alb.csv")
	e.js(`document.getElementById("btnSave").click()`, nil)
	if text := e.dialogText(); !strings.Contains(text, "This changes 1 product: fda_t.") {
		t.Errorf("the confirmation: %q", text)
	}
	e.click("dialog .dfoot", "Save")
	var raw []byte
	for i := 0; i < 50 && !strings.Contains(string(raw), "2015_preneed_basic_alb.csv"); i++ {
		time.Sleep(100 * time.Millisecond)
		raw, _ = os.ReadFile(file)
	}
	if !strings.Contains(string(raw), "2015_preneed_basic_alb.csv") {
		t.Fatalf("the template was not saved:\n%s", raw)
	}
	e.open("/product/fda_t/mortality")
	e.wait(`!!document.querySelector("[id='field-mortality.table'] input[type=text]")`)
	read()
	if mort.From != "std_mort.yaml" || !strings.HasSuffix(mort.Value, "2015_preneed_basic_alb.csv") {
		t.Errorf("after the template's change, the product's mortality: %+v", mort)
	}
	if after, _ := os.ReadFile(product); !bytes.Equal(after, productBefore) {
		t.Errorf("the product's file changed:\n%s", after)
	}
	e.open("/liabilities/products")
	e.wait(`!!document.querySelector("[data-template='std_mort'] .used-by")`)
	e.js(`document.querySelector("[data-template='std_mort'] .used-by").textContent`, &card)
	if card != "Used by: fda_t" {
		t.Errorf("the card's users: %q", card)
	}
	e.noErrors("shared template")
}
