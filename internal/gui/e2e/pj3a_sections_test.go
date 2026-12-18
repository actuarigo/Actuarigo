//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// PJ3a: the projection page's Liabilities, Dates and Scenarios, drawn in
// kit rows.

// pj3aProjection is newSalesProjection with tags: term "life", spia and
// fda "annuities".
var pj3aProjection = strings.NewReplacer(
	"new_business: nb_term.yaml}", "new_business: nb_term.yaml, tags: [life]}",
	"assumptions: liability_assumptions_spia.yaml, reserve_method: pv_cash_flows}", "assumptions: liability_assumptions_spia.yaml, reserve_method: pv_cash_flows, tags: [annuities]}",
	"assumptions: liability_assumptions_fda.yaml, reserve_method: pv_cash_flows}", "assumptions: liability_assumptions_fda.yaml, reserve_method: pv_cash_flows, tags: [annuities]}",
).Replace(newSalesProjection)

// customRow is what Custom's row for a product shows.
type customRow struct {
	Switch, On, Disabled bool
	Modes                string // the new-sales dropdown's value ("" for none)
	ModesOff             bool
}

func (e *env) customRow(line string) customRow {
	e.t.Helper()
	var r customRow
	e.js(`(() => { const r = document.querySelector("#scope-lines .row[data-row='`+line+`']");
		const sw = r.querySelector("label.switch input[type=checkbox]"), dd = r.querySelector("select.dd[data-modes]");
		return { Switch: !!sw, On: !!sw && sw.checked, Disabled: !!sw && sw.disabled, Modes: dd ? dd.value : "", ModesOff: !!dd && dd.disabled }; })()`, &r)
	return r
}

// Under Custom each product is a row with the kit's switch, which writes
// the run file's lines; a product with linked new sales has the kit's
// dropdown (In-force · New sales · Both) before its count, enabled while
// its switch is on; a tag's link ticks every product carrying it.
func TestPJ3aLiabilitiesCustom(t *testing.T) {
	e := newEnvWith(t, pj3aProjection)
	run := filepath.Join(e.td, "e2e_run.yaml")
	e.open("/projection?s=liabilities")
	e.pickRuns("custom")
	e.wait(`!!document.querySelector("#scope-lines .row[data-row='spia'] label.switch") && !!document.querySelector("#line-tags [data-tag='annuities']") && ` + quiet)
	e.shotOf("#main", "pj3a_liabilities_custom")
	if r := e.customRow("spia"); !r.Switch || !r.On || r.Modes != "" {
		t.Errorf("spia's row: %+v", r)
	}
	if r := e.customRow("fda"); !r.Switch || !r.On || r.Modes != "both" || r.ModesOff {
		t.Errorf("fda's row: %+v", r)
	}
	var own int
	e.js(`document.querySelectorAll("#scope-lines .row[data-row='fda_new_sales']").length`, &own)
	if own != 0 {
		t.Error("the linked new-sales line has a row of its own")
	}

	// spia's switch off: lines lists every product but spia.
	e.clickSel(`#scope-lines .row[data-row='spia'] label.switch input`)
	rf := e.savedScope(run)
	if slices.Contains(rf.Lines, "spia") || !slices.Contains(rf.Lines, "term") || !slices.Contains(rf.Lines, "fda") || !slices.Contains(rf.Lines, "fda_new_sales") {
		t.Errorf("after spia's switch off: lines %v", rf.Lines)
	}

	// fda's dropdown on In-force: fda runs, its new sales do not.
	e.js(`(() => { const s = document.querySelector("select[data-modes='fda']"); s.value = "inforce"; s.dispatchEvent(new Event("change")); return true; })()`, nil)
	rf = e.savedScope(run)
	if !slices.Contains(rf.Lines, "fda") || slices.Contains(rf.Lines, "fda_new_sales") {
		t.Errorf("fda on In-force: lines %v", rf.Lines)
	}
	// fda's switch off: its dropdown disabled, neither runs.
	e.clickSel(`#scope-lines .row[data-row='fda'] label.switch input`)
	e.wait(`document.querySelector("select[data-modes='fda']").disabled`)
	rf = e.savedScope(run)
	if slices.Contains(rf.Lines, "fda") || slices.Contains(rf.Lines, "fda_new_sales") {
		t.Errorf("fda off: lines %v", rf.Lines)
	}

	// Tick by tag: annuities (spia and fda, both off) ticks both.
	var link string
	e.js(`document.querySelector("#line-tags [data-tag='annuities']").textContent`, &link)
	if link != "tick annuities" {
		t.Errorf("the tag's link reads %q", link)
	}
	e.clickSel(`#line-tags [data-tag='annuities']`)
	e.wait(`document.querySelector("#line-tags [data-tag='annuities']").textContent === "untick annuities"`)
	if r := e.customRow("spia"); !r.On {
		t.Errorf("spia after tick annuities: %+v", r)
	}
	rf = e.savedScope(run)
	if !slices.Contains(rf.Lines, "spia") || !slices.Contains(rf.Lines, "fda") {
		t.Errorf("after tick annuities: lines %v", rf.Lines)
	}
	e.ruleCheck("Liabilities on Custom")
	e.noErrors("Liabilities on Custom")
}

// On a legal entity the products are read-only rows, Runs' small print
// says it follows Structure › Mapping, and Cash values holds the
// Nonforfeiture basis row (the thin slice runs term and whole life).
func TestPJ3aLiabilitiesEntity(t *testing.T) {
	e, _, _ := scopeThinSlice(t)
	e.open("/projection?s=liabilities")
	e.waitScope(everythingSentence)
	var small string
	e.js(`document.querySelector("#field-runs .lbl small")?.textContent || ""`, &small)
	if small != "" {
		t.Errorf("Runs' small print under Everything: %q", small)
	}
	e.pickRuns("entity:bermuda")
	e.waitScope(bermudaSentence)
	e.shotOf("#main", "pj3a_liabilities")
	var got struct {
		Small, Group, Text string
		Rows               []string
		Links, Switches    int
	}
	e.js(`({ Small: document.querySelector("#field-runs .lbl small").textContent,
		Rows: [...document.querySelectorAll("#scope-lines .row[data-scope-line]")].map((r) => r.querySelector(".lbl > span").textContent),
		Links: document.querySelectorAll("#scope-lines .row[data-scope-line] a[href^='#/product/']").length,
		Switches: document.querySelectorAll("#scope-lines label.switch").length,
		Group: document.getElementById("field-nonforfeiture").closest("[data-group]").dataset.group,
		Text: document.getElementById("field-nonforfeiture").textContent })`, &got)
	if got.Small != "Follows Structure › Mapping" || strings.Join(got.Rows, "|") != "termTerm life|wlWhole life" || got.Links != 4 || got.Switches != 0 {
		t.Errorf("Liabilities on an entity: %+v", got)
	}
	if got.Group != "Cash values" || !strings.HasPrefix(got.Text, "Nonforfeiture basisFor traditional life products that set none of their own") || !strings.Contains(got.Text, "None") {
		t.Errorf("the Nonforfeiture basis row: %+v", got)
	}
	e.ruleCheck("Liabilities on an entity")
	e.noErrors("Liabilities on an entity")
}

// The Nonforfeiture basis row is drawn only while a traditional life
// product runs; Browse writes the run file's nonforfeiture, Clear sets it
// back to none.
func TestPJ3aNonforfeitureRow(t *testing.T) {
	e := newEnv(t)
	run := filepath.Join(e.td, "e2e_run.yaml")
	basis := filepath.Join(e.td, "nf_basis.yaml")
	if err := os.WriteFile(basis, []byte("# a nonforfeiture basis\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	e.open("/projection?s=liabilities")
	e.wait(`!!document.getElementById("field-nonforfeiture") && ` + quiet)

	// No traditional life product runs: no Cash values group.
	e.pickRuns("custom")
	e.wait(`!!document.querySelector("input[aria-label='Include term']") && ` + quiet)
	e.js(`(() => { for (const n of ["preneed", "term", "endowment", "preneed_re"]) { const b = document.querySelector("input[aria-label='Include " + n + "']"); if (b && b.checked && !b.disabled) b.click(); } return true; })()`, nil)
	e.wait(`!document.getElementById("field-nonforfeiture") && !document.querySelector("[data-group='Cash values']")`)
	e.clickSel("input[aria-label='Include term']")
	e.wait(`!!document.getElementById("field-nonforfeiture")`)

	// Browse: the run file's key.
	e.clickSel("[data-browse='nonforfeiture']")
	e.pickPath(basis)
	e.wait(`document.querySelector("#field-nonforfeiture [data-file-name]").textContent === "nf_basis.yaml"`)
	if rf := e.savedScope(run); rf.Nonforfeiture != "nf_basis.yaml" {
		t.Errorf("the run file's nonforfeiture after Browse: %q", rf.Nonforfeiture)
	}
	e.clickSel("[data-clear='nonforfeiture']")
	e.wait(`document.querySelector("#field-nonforfeiture [data-file-name]").textContent === "None"`)
	if rf := e.savedScope(run); rf.Nonforfeiture != "none" {
		t.Errorf("the run file's nonforfeiture after Clear: %q", rf.Nonforfeiture)
	}
	e.noErrors("the Nonforfeiture basis row")
}

// Dates: three plain kit rows, no other projection's words; Scenarios:
// the sets' file rows say "the model's", never another projection.
func TestPJ3aDatesAndScenariosRows(t *testing.T) {
	e, _, _ := scenarioSetsEnv(t)
	e.onSettings("plan")
	e.shotOf("#main", "pj3a_scenarios")
	var sc struct {
		Interest, Index, Name string
		Browse                bool
	}
	e.js(`({ Interest: document.getElementById("field-scenarios.interest").textContent, Index: document.getElementById("field-scenarios.index").textContent,
		Name: document.querySelector("[id='field-scenarios.interest'] [data-file-name]").textContent,
		Browse: !!document.querySelector("[id='field-scenarios.interest'].kfilerow [data-browse='scenarios.interest']") })`, &sc)
	if sc.Name != "interest_scenarios_3" || !sc.Browse || !strings.Contains(sc.Interest, "· the model's") || strings.Contains(sc.Interest, "e2e_run") || strings.Contains(sc.Interest, "Inherited") {
		t.Errorf("plan's interest rate row: %+v", sc)
	}
	if !strings.Contains(sc.Index, "None needed: no indexed products run") {
		t.Errorf("plan's index row: %q", sc.Index)
	}

	e.projGo("dates")
	e.wait(`!!document.querySelector("#dates-card [data-group='Dates'] #field-valuation_date input")`)
	e.shotOf("#main", "pj3a_dates")
	var d struct {
		Rows []string
		Text string
	}
	e.js(`({ Rows: [...document.querySelectorAll("#dates-card .row[data-row]")].map((r) => r.querySelector(".lbl > span").textContent),
		Text: document.getElementById("dates-card").textContent })`, &d)
	if strings.Join(d.Rows, "|") != "Valuation date|Projection horizon|Cash flow timing" {
		t.Errorf("the Dates rows: %v", d.Rows)
	}
	for _, w := range []string{"nherit", "only this projection", "e2e_run", "sba", "Use "} {
		if strings.Contains(d.Text, w) {
			t.Errorf("Dates says %q: %q", w, d.Text)
		}
	}
	// With Advanced on, Time step, read only: Monthly.
	e.js(`document.querySelector("#advSwitch input").click()`, nil)
	e.wait(`!!document.querySelector("#field-time_step")`)
	var step string
	e.js(`document.querySelector("#field-time_step .val").textContent`, &step)
	if step != "Monthly" {
		t.Errorf("Time step: %q", step)
	}
	e.js(`document.querySelector("#advSwitch input").click()`, nil)
	e.noErrors("Dates and Scenarios rows")
}
