//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// AC3d: an external cash flows class. Its index is Holdings, Current
// balances, Classification, Credit and Investment expenses (no Principal,
// Coupon, Calls or Prepayments: the vendor's files carry the flows).
// Holdings' Cash flows group lists each cash flows file (to its own page:
// file, format, scenarios found, records), Add file and the switch Cash
// flows for every scenario; Credit's rows are Apply defaults first, with
// the formula line and the read-back in basis points.
func TestExternalClassPages(t *testing.T) {
	e, model := newExternalEnv(t)
	assumptions := filepath.Join(model, "assets", "vendor_assumptions.yaml")

	e.open("/asset/vendor/holdings")
	e.wait(`!!document.getElementById("class-identity") && !!document.querySelector("#holdings-page [data-group='Cash flows']")`)
	if got, want := e.railNames(), []string{"Holdings", "Current balances", "Classification", "Credit", "Investment expenses"}; !slices.Equal(got, want) {
		t.Fatalf("the index %v, want %v", got, want)
	}

	// Holdings: the Cash flows group, one row per file, Add file, the switch.
	type flows struct {
		Heading  string   `json:"heading"`
		Files    []string `json:"files"`
		Add      bool     `json:"add"`
		Every    bool     `json:"every"`
		Other    bool     `json:"other"`
		Readback string   `json:"readback"`
	}
	read := func() flows {
		var f flows
		e.js(`(() => { const g = document.querySelector("#holdings-page [data-group='Cash flows']");
			return { heading: g ? g.querySelector(".gh").textContent : "",
			files: [...document.querySelectorAll("#holdings-page [data-companion='external_cashflows']")].map((r) => r.querySelector(".val").textContent),
			add: !!document.getElementById("add-cashflows"), every: !!document.querySelector("#field-require_scenario_cashflows .sw, #field-require_scenario_cashflows input"),
			other: !!document.querySelector("#holdings-page [data-group='Companion files']"),
			readback: document.querySelector("#holdings-page [data-group='Read-back'] .readback").textContent }; })()`, &f)
		return f
	}
	f := read()
	if f.Heading != "Cash flows" || !slices.Equal(f.Files, []string{"vendor_flows.csv"}) || !f.Add || !f.Every || f.Other {
		t.Errorf("the Cash flows group: %+v", f)
	}
	if !strings.Contains(f.Readback, "hold 2 scenarios; 1 holding has one set only") {
		t.Errorf("the read-back %q", f.Readback)
	}
	e.ruleCheck("external holdings")
	e.fullShot("ac3d_holdings")

	// A second file added: under the class's cashflows:, its flows counted.
	e.clickSel("#add-cashflows")
	e.pickPath(filepath.Join(model, "assets", "vendor_flows_2.csv"))
	e.wait(`document.querySelectorAll("#holdings-page [data-companion='external_cashflows']").length === 2`)
	f = read()
	if !slices.Equal(f.Files, []string{"vendor_flows.csv", "vendor_flows_2.csv"}) {
		t.Errorf("the files after Add file: %+v", f)
	}
	raw, _ := os.ReadFile(filepath.Join(model, "projection.yaml"))
	if m := regexp.MustCompile(`(?s)- name: vendor\n.*?cashflows:\n\s+- file: [^\n]*vendor_flows\.csv\n[^\n]*\n\s+- file: [^\n]*vendor_flows_2\.csv`).Find(raw); m == nil {
		t.Errorf("the class's cashflows: after Add file:\n%s", raw)
	}

	// A file's own page: file, format, scenarios found, records, Re-read.
	e.open("/asset/vendor/holdings/cashflows_2")
	e.wait(`!!document.getElementById("companion-scenarios")`)
	var page struct {
		Title, Text string
		Reread      bool
	}
	e.js(`({ title: document.getElementById("page-title").textContent, text: document.getElementById("companion-page").textContent, reread: !!document.getElementById("reread-file") })`, &page)
	for _, want := range []string{"vendor_flows_2.csv", "vendor_cashflows_2.yaml", "2 scenarios", "4 records", "1 holding with flows"} {
		if !strings.Contains(page.Text, want) {
			t.Errorf("the second file's page lacks %q: %q", want, page.Text)
		}
	}
	if page.Title != "Cash flows" || !page.Reread {
		t.Errorf("the second file's page: %+v", page)
	}
	e.open("/asset/vendor/holdings/cashflows")
	e.wait(`!!document.getElementById("companion-scenarios")`)
	e.js(`document.getElementById("companion-scenarios").textContent`, &page.Text)
	if !strings.Contains(page.Text, "2 scenarios · 1 holding with one set only") {
		t.Errorf("the first file's scenarios row: %q", page.Text)
	}
	e.ruleCheck("external cash flows file")

	// The switch writes require_scenario_cashflows in the class file, and
	// off removes it.
	e.open("/asset/vendor/holdings")
	e.wait(`!!document.querySelector("#field-require_scenario_cashflows input")`)
	e.clickSel("#field-require_scenario_cashflows input")
	e.save()
	raw, _ = os.ReadFile(assumptions)
	if !regexp.MustCompile(`(?m)^require_scenario_cashflows: true`).Match(raw) {
		t.Errorf("the class file after the switch on:\n%s", raw)
	}
	e.wait(`!!document.querySelector("#field-require_scenario_cashflows input")`)
	e.clickSel("#field-require_scenario_cashflows input")
	e.save()
	raw, _ = os.ReadFile(assumptions)
	if strings.Contains(string(raw), "require_scenario_cashflows") {
		t.Errorf("the class file after the switch off:\n%s", raw)
	}

	// Credit: Apply defaults leads, then the net rate, the holding's own
	// rate, the portfolio's default method (AC3a's shared row), Default survival and the multiplier; each row's small line;
	// the formula line and the read-back in basis points.
	e.open("/asset/vendor/credit")
	e.wait(`!!document.getElementById("inforce-apply_defaults") && !!document.querySelector("main .readback")`)
	var credit struct {
		Rows     []string          `json:"rows"`
		Small    map[string]string `json:"small"`
		Formula  string            `json:"formula"`
		Readback string            `json:"readback"`
	}
	e.js(`(() => ({ rows: [...document.querySelectorAll("#field-defaults\\.rate, #field-default_rate, #field-defaults\\.scalar_by_projection_year, [id^='inforce-'], [id^='readonly-'], [data-elsewhere]")].map((r) => r.id),
		small: Object.fromEntries([...document.querySelectorAll("[id^='inforce-'], #field-defaults\\.rate")].map((r) => [r.id, (r.querySelector("small") || {}).textContent || ""])),
		formula: document.querySelector("main .formula").textContent, readback: document.querySelector("main .readback").textContent }))()`, &credit)
	if want := []string{"inforce-apply_defaults", "field-defaults.rate", "inforce-default_rate", "elsewhere-defaults-method", "inforce-default_survival", "field-defaults.scalar_by_projection_year"}; !slices.Equal(credit.Rows, want) {
		t.Errorf("Credit's rows %v, want %v", credit.Rows, want)
	}
	for id, want := range map[string]string{
		"inforce-apply_defaults":   "No: the vendor's flows are already net of defaults",
		"field-defaults.rate":      "Used only where Apply defaults is Yes",
		"inforce-default_rate":     "where Apply defaults is Yes",
		"inforce-default_survival": "With Apply defaults: share of each payment still expected. Blank: 1",
	} {
		if !strings.Contains(credit.Small[id], want) {
			t.Errorf("%s's small line %q, want %q", id, credit.Small[id], want)
		}
	}
	if !strings.Contains(credit.Formula, "Where Apply defaults is Yes, the default rate × the year's multiplier cuts each projected payment") {
		t.Errorf("the formula line %q", credit.Formula)
	}
	for _, want := range []string{"2 of 3 holdings", "40 bps a year", "20 bps a year"} {
		if !strings.Contains(credit.Readback, want) {
			t.Errorf("the read-back %q lacks %q", credit.Readback, want)
		}
	}
	e.ruleCheck("external credit")
	e.fullShot("ac3d_credit")

	// Apply defaults' Value picks Yes or No, written to the class's format.
	e.openMenu("#inforce-apply_defaults")
	e.clickSel(`.kmenu button[data-value="value"]`)
	var opts []string
	e.js(`[...document.querySelectorAll("#inforce-apply_defaults select option")].map((o) => o.textContent)`, &opts)
	if !slices.Equal(opts, []string{"No", "Yes", "No"}) {
		t.Errorf("Apply defaults' Value offers %v", opts)
	}
	e.js(`(() => { const s = document.querySelector("#inforce-apply_defaults select"); s.value = "Y"; s.dispatchEvent(new Event("change")); return true; })()`, nil)
	e.wait(`/Saved vendor\.yaml/.test(document.body.textContent)`)
	raw, _ = os.ReadFile(filepath.Join(model, "formats", "assets", "vendor.yaml"))
	if !regexp.MustCompile(`apply_defaults:\s*\{?\s*value:\s*"?Y`).Match(raw) {
		t.Errorf("the format after Apply defaults' Value:\n%s", raw)
	}
	e.wait(`document.querySelector("main .readback") && document.querySelector("main .readback").textContent.includes("every holding")`)

	// Investment expenses: the one row.
	e.open("/asset/vendor/expenses")
	e.wait(`!!document.getElementById("field-investment_expense")`)
	e.ruleCheck("external investment expenses")
	e.noErrors("external class")
}

// newExternalEnv is the coverage starter with an external cash flows class
// added (vendor): three holdings, two with a path per scenario (two
// scenarios), one with a single path; one cash flows file.
func newExternalEnv(t *testing.T) (*env, string) {
	e, model := newClassesEnv(t)
	write := func(name, body string) string {
		p := filepath.Join(model, "assets", name)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	hold := write("vendor.csv", "asset_id,par,book_value,market_value,vendor_duration,apply_defaults,default_rate,rating\n"+
		"X1,1000,1000,1010,2.5,N,,A\nX2,2000,2000,1990,3.1,Y,0.004,BBB\nX3,3000,3000,3020,4.0,Y,,A\n")
	flows := write("vendor_flows.csv", "asset_id,month,scenario,interest,principal\n"+
		"X1,1,1,5,500\nX1,2,1,3,500\nX1,1,2,5,400\nX1,2,2,3,600\n"+
		"X2,1,,10,1000\nX2,2,,6,1000\n")
	write("vendor_flows_2.csv", "asset_id,month,scenario,interest,principal\n"+
		"X3,1,1,15,1500\nX3,2,1,9,1500\nX3,1,2,15,1500\nX3,2,2,9,1500\n")
	e.open("/assets/classes")
	var r struct {
		OK     bool     `json:"ok"`
		Errors []string `json:"errors"`
	}
	e.js(`(async () => { const { api } = await import("./api.js");
		return await api.changeAssetClasses({ action: "create", name: "vendor", type: "external", portfolio: "coverage", start: "blank", file: `+jsString(hold)+` }); })()`, &r)
	if !r.OK {
		t.Fatalf("the external class: %v", r.Errors)
	}
	write("vendor_assumptions.yaml", "format_version: 3\n\ninvestment_expense: 0.0010\ndefaults:\n  rate: 0.0020\n  scalar_by_projection_year: [1.5, 1.25, 1]\n")
	e.js(`(async () => { const { api } = await import("./api.js");
		return await api.changeAssetClasses({ action: "attach_companion", name: "vendor", record: "external_cashflows", file: `+jsString(flows)+`, at: "" }); })()`, &r)
	if !r.OK {
		t.Fatalf("the cash flows file: %v", r.Errors)
	}
	return e, model
}
