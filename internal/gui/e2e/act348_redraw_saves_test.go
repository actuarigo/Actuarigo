//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// redraws are what draws a page's form again while an edit waits for Save:
// the rail's search (its results still showing, or ended again) and the
// Advanced switch.
var redraws = []struct {
	name string
	run  func(e *env)
}{
	{"search", func(e *env) { e.railSearch("discount") }},
	{"search ended", func(e *env) { e.railSearch("discount"); e.railSearch("") }},
	{"Advanced", func(e *env) { e.advanced(true); e.quietPage(); e.advanced(false); e.quietPage() }},
}

// railSearch types words in the rail's search and waits for the page they
// draw.
func (e *env) railSearch(words string) {
	e.t.Helper()
	e.typeIn("#search", words)
	if words == "" {
		e.wait(`document.getElementById("page-title").textContent !== "Search results"`)
	} else {
		e.wait(`document.getElementById("page-title").textContent === "Search results"`)
	}
	e.quietPage()
}

// saveNow presses Save and waits for the page to be clean.
func (e *env) saveNow(where string) {
	e.t.Helper()
	var saved bool
	e.js(saveClick, &saved)
	if !saved {
		e.t.Fatalf("%s: not saved: %s", where, e.banners())
	}
}

const act348Cell = "[data-table-page-of] input[data-row='0'][data-col='0']"

// termLapseCSV is a model whose term lapse rates are read from lapse.csv.
func termLapseCSV(t *testing.T) *env {
	t.Helper()
	e := newEnv(t)
	basis := filepath.Join(e.td, "liability_assumptions_term.yaml")
	raw := e.readFile("liability_assumptions_term.yaml")
	i := strings.Index(raw, "  rates_by_policy_year:")
	j := strings.Index(raw, "paid_up_lapse:")
	if i < 0 || j < i {
		t.Fatal("the fixture's lapse rates moved")
	}
	raw = raw[:i] + "  rates_by_policy_year: {from_table: lapse.csv}\n" + raw[j:]
	for file, body := range map[string]string{basis: raw, filepath.Join(e.td, "lapse.csv"): "policy_year,rate\n1,0.1\n2,0.08\n3,0.05\n",
		filepath.Join(e.td, "lapse_other.csv"): "policy_year,rate\n1,0.2\n2,0.18\n"} {
		if err := os.WriteFile(file, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return e
}

const lapsePage = "/product/term/lapse/table:lapse.rates_by_policy_year"

// ACT-348: a cell typed on a table page is in its file after Save, however
// the page was drawn again in between: a table file (the CSV), a list in
// the product's own file, a treaty's list in the treaty's file.
func TestTableCellSurvivesRedraw(t *testing.T) {
	for _, c := range []struct{ name, route, file, before, after string }{
		{"table file", lapsePage, "lapse.csv", "1,", "\n"},
		{"list", "/product/ul/lapse/table:lapse.rates_by_policy_year", "liability_assumptions_ul.yaml", "[", ","},
		{"treaty list", "/product/preneed_re/reinsurance/0/table:allowance_pct_of_premium_by_policy_year", "reinsurance_preneed.yaml", "[", ","},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := termLapseCSV(t)
			for i, r := range redraws {
				value := "0.12" + itoa(i+1)
				e.open(c.route)
				e.wait(`!!document.querySelector("` + act348Cell + `")`)
				e.typeIn(act348Cell, value)
				r.run(e)
				e.saveNow(r.name)
				if got := e.readFile(c.file); !strings.Contains(got, c.before+value+c.after) {
					t.Errorf("%s, then Save: %s is not in %s:\n%s", r.name, value, c.file, got)
				}
				e.open("/")
				e.open(c.route)
				e.wait(`(document.querySelector("` + act348Cell + `") || {}).value === "` + value + `"`)
			}
			e.noErrors(c.name)
		})
	}
}

// The grid itself stays as typed while the page is drawn again, and leaving
// it from the search's results asks, as it does from the page; Leave drops
// its changes for good.
func TestTableCellDrawnAgain(t *testing.T) {
	e := termLapseCSV(t)
	before := e.readFile("lapse.csv")
	e.open(lapsePage)
	e.wait(`!!document.querySelector("` + act348Cell + `")`)
	e.typeIn(act348Cell, "0.33")
	for _, r := range redraws[1:] {
		r.run(e)
		e.wait(`(document.querySelector("` + act348Cell + `") || {}).value === "0.33"`)
	}
	e.railSearch("discount")
	e.clickSel(".search-section h2 a")
	if text := e.dialogText(); !strings.Contains(text, "Leave the table?") {
		t.Errorf("leaving from the results asks %q", text)
	}
	e.click("dialog .dfoot", "Leave")
	e.wait(`!document.querySelector("dialog") && !document.querySelector("[data-table-page-of]")`)
	e.quietPage()
	e.save()
	if got := e.readFile("lapse.csv"); got != before {
		t.Errorf("the changes left behind were written:\n%s", got)
	}
	e.noErrors("the table drawn again")
}

// A table page's input given another value from the results while a cell
// waits: the cell has nowhere to go, so Save is refused once, in words, and
// the choice made is what the next Save writes.
func TestTableCellInputChanged(t *testing.T) {
	e := termLapseCSV(t)
	before := e.readFile("lapse.csv")
	e.open(lapsePage)
	e.wait(`!!document.querySelector("` + act348Cell + `")`)
	e.typeIn(act348Cell, "0.33")
	e.railSearch("lapse")
	e.openMenu(`[id="field-lapse.rates_by_policy_year"]`)
	e.clickSel(".kmenu button[data-value=drawer]")
	e.wait(`!!document.querySelector(".kbrowser [data-col=table] button[data-table$='/lapse_other.csv']")`)
	e.clickSel(".kbrowser [data-col=table] button[data-table$='/lapse_other.csv']")
	e.wait(`!!document.querySelector("[data-browser-use]") && !document.querySelector("[data-browser-use]").disabled`)
	e.clickSel("[data-browser-use]")
	e.quietPage()
	e.save()
	if b := e.banners(); !strings.Contains(b, "Not saved") {
		t.Errorf("the first Save says %q", b)
	}
	var unsaved bool
	e.js(`!document.getElementById("unsaved").classList.contains("hidden")`, &unsaved)
	if !unsaved {
		t.Error("a refused Save cleared the unsaved mark")
	}
	e.saveNow("the second Save")
	if got := e.readFile("lapse.csv"); got != before {
		t.Errorf("the table no longer used was written:\n%s", got)
	}
	if got := e.readFile("liability_assumptions_term.yaml"); !strings.Contains(got, "lapse_other.csv") {
		t.Error("the table chosen is not in the product's file")
	}
	e.noErrors("the table's input changed")
}

// New sales switched on and its start typed: the line and its plan are
// written after a redraw.
func TestNewSalesSurviveRedraw(t *testing.T) {
	for _, r := range redraws {
		t.Run(r.name, func(t *testing.T) {
			e := newEnvWith(t, salesProjection)
			e.open("/product/fda/policies/new_sales")
			e.wait(`!!document.querySelector("#feature-new_sales")`)
			e.clickSel("#feature-new_sales input")
			e.wait(`!!document.querySelector("#ns-sales")`)
			e.typeCell("#ns-sales", 0, 0, "1000") // and Starts, 2026-02
			r.run(e)
			e.saveNow(r.name)
			if got := e.readFile("e2e_projection.yaml"); !strings.Contains(got, "new_sales_of: fda") {
				t.Fatalf("no sales line in the model:\n%s", got)
			}
			e.open("/")
			e.open("/product/fda/policies/new_sales")
			e.wait(`(document.querySelector("#ns-sales [data-field='Starts'] input") || {}).value === "2026-02"`)
			e.noErrors("new sales, " + r.name)
		})
	}
}

// New sales the run could not read, saved from the search's results, are
// refused where the user is looking.
func TestNewSalesRefusedFromResults(t *testing.T) {
	e := newEnvWith(t, salesProjection)
	before := e.readFile("e2e_projection.yaml")
	e.open("/product/fda/policies/new_sales")
	e.wait(`!!document.querySelector("#feature-new_sales")`)
	e.clickSel("#feature-new_sales input")
	e.wait(`!!document.querySelector("#ns-sales")`)
	e.typeCell("#ns-sales", 0, 0, "1000")
	e.clickSel("[data-summary-row='Model points']")
	e.wait(`!!document.querySelector(".ns-split[data-split='sex']")`)
	e.typeCell(".ns-split[data-split='sex']", 0, 1, "0.9")
	e.railSearch("discount")
	e.save()
	if b := e.banners(); !strings.Contains(b, "Not saved yet") {
		t.Errorf("the results page says %q", b)
	}
	if e.readFile("e2e_projection.yaml") != before {
		t.Error("refused sales changed the model")
	}
	e.noErrors("new sales refused")
}

// A treaty's own page: its name typed is in the treaty's file.
func TestTreatySurvivesRedraw(t *testing.T) {
	e := newEnv(t)
	for i, r := range redraws {
		value := "Reinsurer " + itoa(i+1)
		e.open("/")
		e.open("/product/preneed_re/reinsurance/0")
		e.wait(`!!document.querySelector("#treaty-page [data-row=reinsurer] input")`)
		e.typeIn("#treaty-page [data-row=reinsurer] input", value)
		r.run(e)
		e.saveNow(r.name)
		if got := e.readFile("reinsurance_preneed.yaml"); !strings.Contains(got, "reinsurer: "+value) {
			t.Errorf("%s, then Save: %q is not in the treaty's file:\n%s", r.name, value, got)
		}
	}
	// Left for the list, its changes are dropped: Save says so once.
	before := e.readFile("reinsurance_preneed.yaml")
	e.open("/")
	e.open("/product/preneed_re/reinsurance/0")
	e.wait(`!!document.querySelector("#treaty-page [data-row=reinsurer] input")`)
	e.typeIn("#treaty-page [data-row=reinsurer] input", "Left Re")
	e.clickSel("#page-back")
	e.wait(`!!document.querySelector("#reinsurance [data-list=treaties]")`)
	e.save()
	if b := e.banners(); !strings.Contains(b, "The changes to coins_mp5_50 were dropped") {
		t.Errorf("Save after leaving the treaty says %q", b)
	}
	e.saveNow("the second Save")
	if got := e.readFile("reinsurance_preneed.yaml"); got != before {
		t.Errorf("the changes left behind were written:\n%s", got)
	}
	e.noErrors("a treaty")
}

// A guarantee added: the column of the in-force file its opening is read
// from is chosen as the page is saved.
func TestGuaranteeOpeningSurvivesRedraw(t *testing.T) {
	e := newEnvWith(t, emptyProjection)
	e.freshUL("g348", "id,sex,issue_age,issue_date,face,policy_count,premium_mode,pay_years,modal_premium,account_value,shadow_account_value",
		"P1,M,45,2016-03-01,250000,1,annual,30,2400,6000,1234.5")
	e.sgOn()
	e.addGuarantee("Shadow account")
	e.railSearch("discount")
	e.saveNow("search")
	b, err := loadBasis(filepath.Join(e.td, "liability_assumptions_g348.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if g := b.UniversalLife.SecondaryGuarantees; len(g) != 1 || !g[0].OpeningValue.ReadsInforce() {
		t.Errorf("the guarantee's opening does not read the file: %+v", g)
	}
	e.noErrors("a guarantee")
}

// A valuation's table page, on the valuation's own search and Reset.
func TestValuationCellSurvivesRedraw(t *testing.T) {
	e := newModelEnv(t, "e2e_run.yaml", ebsRunFile, ownTableFixture)
	csv := filepath.Join("reporting", "ebs", "reporting", "ebs", "curves", "2026-01-31", "risk_free.csv")
	cell := "[data-table-page-of] input[data-row='1'][data-col='0']"
	for i, r := range redraws {
		value := "0.031" + itoa(i+1)
		openOwnTable(e)
		e.typeIn(cell, value)
		r.run(e)
		e.saveNow(r.name)
		if got := e.readFile(csv); !strings.Contains(got, "1y,"+value) {
			t.Errorf("%s, then Save: %s is not in the curve's file:\n%s", r.name, value, got)
		}
		e.open("/")
	}
	before := e.readFile(csv)
	openOwnTable(e)
	e.typeIn(cell, "0.09")
	e.railSearch("discount")
	e.clickSel("#valuation-reset")
	e.save()
	if got := e.readFile(csv); got != before {
		t.Errorf("Reset, then Save, wrote the cell:\n%s", got)
	}
	e.noErrors("a valuation's table")
}

// Two cells typed, one on each side of a redraw, are both saved.
func TestTableCellsAroundRedraw(t *testing.T) {
	for _, r := range redraws[1:] {
		t.Run(r.name, func(t *testing.T) {
			e := termLapseCSV(t)
			e.open(lapsePage)
			e.wait(`!!document.querySelector("` + act348Cell + `")`)
			e.typeIn(act348Cell, "0.31")
			r.run(e)
			e.typeIn("[data-table-page-of] input[data-row='1'][data-col='0']", "0.21")
			e.saveNow(r.name)
			if got := e.readFile("lapse.csv"); !strings.Contains(got, "1,0.31\n2,0.21\n3,0.05\n") {
				t.Errorf("the table saved:\n%s", got)
			}
			e.noErrors("two cells")
		})
	}
}

// A cell typed, then a column of the same file given the in-force field it
// reads: Save writes both, the cell in the file and the field picked.
func TestTableCellAndColumnPicked(t *testing.T) {
	e := newEnv(t)
	e.open("/product/ul/lapse")
	e.importLapseTable(e.writeTable("lapse_seg.csv", "SEG,policy_year,rate\nUL1,1,0.06\nULP,1,0.04\nULPW,1,0.03\n"))
	e.toSection("lapse/rates_table")
	e.wait(`!!document.querySelector("[data-table-map='SEG']") && !!document.querySelector("[data-table-page-of] input[data-col='0']")`)
	e.typeIn("[data-table-page-of] input[data-col='0']", "0.077")
	e.typeIn("[data-table-map='SEG']", "plan_code")
	e.wait(`!!document.querySelector("[data-table-col='SEG'][data-how='mapped']")`)
	e.saveNow("a cell and a column")
	if got := e.readFile("lapse_seg.csv"); !strings.Contains(got, "UL1,1,0.077") {
		t.Errorf("the cell is not in the table:\n%s", got)
	}
	p := filepath.Join(e.td, "liability_assumptions_ul.yaml")
	if got := savedKey(t, p, "lapse.rates_table.columns.SEG"); got != "plan_code" {
		t.Errorf("the column reads %v, want plan_code", got)
	}
	e.noErrors("a column picked")
}

// A treaty left with an edit for another section, by the rail or by a
// search result, keeps it: Save there writes it, and that section has no
// treaty's menu.
func TestTreatySavedFromAnotherSection(t *testing.T) {
	for i, leave := range []struct {
		name string
		run  func(e *env)
	}{
		{"rail", func(e *env) { e.clickSel("#rail nav a[data-section=lapse]") }},
		{"search result", func(e *env) { e.railSearch("lapse"); e.clickSel(".search-section[data-section=lapse] h2 a") }},
	} {
		t.Run(leave.name, func(t *testing.T) {
			e := newEnv(t)
			value := "Kept Re " + itoa(i)
			e.open("/product/preneed_re/reinsurance/0")
			e.wait(`!!document.querySelector("#treaty-page [data-row=reinsurer] input")`)
			e.typeIn("#treaty-page [data-row=reinsurer] input", value)
			leave.run(e)
			e.wait(`location.hash === "#/product/preneed_re/lapse" && document.getElementById("page-title").textContent === "Lapse"`)
			e.quietPage()
			e.saveNow(leave.name)
			e.quietPage()
			if got := e.readFile("reinsurance_preneed.yaml"); !strings.Contains(got, "reinsurer: "+value) {
				t.Errorf("%q is not in the treaty's file:\n%s", value, got)
			}
			if e.has("[data-page-more]") {
				t.Error("Lapse has the treaty's menu")
			}
			e.open("/product/preneed_re/reinsurance/0")
			e.wait(`(document.querySelector("#treaty-page [data-row=reinsurer] input") || {}).value === "` + value + `" && !!document.querySelector("[data-page-more]")`)
			e.noErrors("a treaty saved from Lapse")
		})
	}
}

// Save refused for a value elsewhere in the product draws the page again:
// the edits typed with it are not lost, and are in their files once the
// value is put right. A part with a file of its own is written before the
// product is refused, and the page says so: it is not "Not saved".
func TestEditsSurviveRefusedSave(t *testing.T) {
	proj := strings.Replace(salesProjection, "assumptions: liability_assumptions_fda.yaml,", "assumptions: liability_assumptions_fda.yaml, reinsurance: reinsurance_fda.yaml,", 1)
	e := newEnvWith(t, proj)
	basis := e.readFile("liability_assumptions_fda.yaml")
	i := strings.Index(basis, "  rates_by_policy_year:")
	j := strings.Index(basis, "paid_up_lapse:")
	if i < 0 || j < i {
		t.Fatal("the fixture's lapse rates moved")
	}
	for file, body := range map[string]string{
		"reinsurance_fda.yaml":           "format_version: 2\ntreaties:\n  - {name: coins, form: coinsurance, quota_share: 0.2}\n",
		"lapse.csv":                      "policy_year,rate\n1,0.1\n2,0.08\n",
		"liability_assumptions_fda.yaml": basis[:i] + "  rates_by_policy_year: {from_table: lapse.csv}\n" + basis[j:],
	} {
		if err := os.WriteFile(filepath.Join(e.td, file), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	rate := `[id="field-` + g2FDARate + `"] input`
	setRate := func(v string) {
		e.toSection("annuitization")
		e.wait(`!!document.querySelector('` + rate + `')`)
		e.typeIn(rate, v)
	}
	const other = ". The page's other changes still need saving."
	for _, c := range []struct {
		what, section, file, want, said string
		edit                            func()
	}{
		{"a table's cell", "lapse/table:lapse.rates_by_policy_year", "lapse.csv", "1,0.0123", "the table lapse.csv", func() {
			e.wait(`!!document.querySelector("` + act348Cell + `")`)
			e.typeIn(act348Cell, "0.0123")
		}},
		{"a treaty", "reinsurance/0", "reinsurance_fda.yaml", "reinsurer: Typed Re", "the treaty coins", func() {
			e.wait(`!!document.querySelector("#treaty-page [data-row=reinsurer] input")`)
			e.typeIn("#treaty-page [data-row=reinsurer] input", "Typed Re")
		}},
		{"a new treaty", "reinsurance", "reinsurance_fda.yaml", "name: brand_new", "the treaty brand_new", func() {
			e.fillPreset()
			e.typeIn("#treaty-page [data-row=name] input", "brand_new")
		}},
		{"new sales", "policies/new_sales", "e2e_projection.yaml", "new_sales_of: fda", "the new sales fda", func() {
			e.wait(`!!document.querySelector("#feature-new_sales")`)
			e.clickSel("#feature-new_sales input")
			e.wait(`!!document.querySelector("#ns-sales")`)
			e.typeCell("#ns-sales", 0, 0, "1000")
		}},
	} {
		before := e.readFile("liability_assumptions_fda.yaml")
		e.open("/product/fda")
		setRate("5")
		e.toSection(c.section)
		c.edit()
		e.js(`document.getElementById("banners").replaceChildren()`, nil)
		var saved bool
		e.js(saveClick, &saved)
		if saved {
			t.Fatalf("%s: a rate of 5 was saved", c.what)
		}
		if got := e.readFile(c.file); strings.Count(got, c.want) != 1 {
			t.Errorf("%s: %q is not in %s after the refused Save:\n%s", c.what, c.want, c.file, got)
		}
		if b := e.banners(); !strings.Contains(b, "Saved all the same:"+c.said) || !strings.Contains(b, other) {
			t.Errorf("%s: the refused Save says %q", c.what, b)
		}
		if e.readFile("liability_assumptions_fda.yaml") != before {
			t.Errorf("%s: the refused Save changed the product's file", c.what)
		}
		setRate("0.5")
		e.saveNow(c.what)
		if b := e.banners(); strings.Contains(b, "Saved all the same") {
			t.Errorf("%s: saved, the page still says %q", c.what, b)
		}
		if got := e.readFile(c.file); strings.Count(got, c.want) != 1 {
			t.Errorf("%s: %s after the second Save:\n%s", c.what, c.file, got)
		}
		e.open("/")
	}
	e.noErrors("a refused save")
}

// A sensitivity's table with cells typed, its input put back to Base from
// the search's results: Save writes neither.
func TestSensitivityCellPutBackToBase(t *testing.T) {
	e := newEnv(t)
	child := filepath.Join(e.td, "sens", "act348.yaml")
	for file, body := range map[string]string{child: "format_version: 2\nextends: ../liability_assumptions_ul.yaml\nlapse:\n  rates_by_policy_year: [0.2, 0.1]\n",
		filepath.Join(e.td, "sensitivities.yaml"): e.readFile("sensitivities.yaml") + "  - name: act348\n    lines:\n      ul: sens/act348.yaml\n"} {
		if err := os.WriteFile(file, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	base := e.readFile("liability_assumptions_ul.yaml")
	e.open("/sensitivities/all")
	e.reload()
	e.open("/sensitivity/act348/product/ul/lapse/table:lapse.rates_by_policy_year")
	e.wait(`(document.querySelector("` + act348Cell + `") || {}).value === "0.2"`)
	e.typeIn(act348Cell, "0.33")
	e.railSearch("lapse")
	e.openMenu(`[id="field-lapse.rates_by_policy_year"]`)
	e.clickSel(".kmenu button[data-value=base]")
	e.click("dialog .dfoot", "Use the base")
	e.wait(`!document.querySelector("dialog")`)
	e.quietPage()
	e.saveNow("put back to Base")
	if got := e.readFile("sens/act348.yaml"); strings.Contains(got, "rates_by_policy_year") {
		t.Errorf("the sensitivity still sets the rates:\n%s", got)
	}
	if e.readFile("liability_assumptions_ul.yaml") != base {
		t.Error("the base's file changed")
	}
	e.noErrors("a sensitivity's cell")
}

// New treaties entered, each page left for the list before Save: the page
// holds one at a time, so Save is refused once, naming every one dropped,
// and the one still open is saved by the next.
func TestNewTreatiesLeftAreNamed(t *testing.T) {
	e := newEnv(t)
	before := e.readFile("reinsurance_preneed.yaml")
	const name = "#treaty-page [data-row='name'] input"
	e.open("/product/preneed_re/reinsurance")
	for i, x := range []string{"third_new", "fourth_new", "fifth_new"} {
		if i > 0 {
			e.clickSel("#page-back")
		}
		e.wait(`!!document.querySelector("#reinsurance #add-treaty")`)
		e.pickPreset("other")
		e.wait(`!!document.querySelector("` + name + `")`)
		e.typeIn(name, x)
		e.pick("#treaty-page", "Coinsurance")
		e.typeIn("#treaty-page [data-row='quota_share'] input", "0.2")
	}
	e.save()
	if b := e.banners(); !strings.Contains(b, "The changes to third_new, fourth_new were dropped when their pages were left. To keep third_new, fourth_new, add them again.") {
		t.Errorf("the first Save says %q", b)
	}
	if got := e.readFile("reinsurance_preneed.yaml"); got != before {
		t.Errorf("a refused Save wrote the treaties:\n%s", got)
	}
	e.saveNow("the second Save")
	got := e.readFile("reinsurance_preneed.yaml")
	if strings.Count(got, "fifth_new") != 1 || strings.Contains(got, "third_new") || strings.Contains(got, "fourth_new") || !strings.Contains(got, "yrt_xs_600") {
		t.Errorf("the treaties saved:\n%s", got)
	}
	e.noErrors("new treaties left")
}

// A treaty made from a preset's terms and left for the list as it opened,
// nothing typed on its page, is a treaty Save would have written: it is
// named as dropped, not passed over.
func TestPresetTreatyLeftUntouchedIsNamed(t *testing.T) {
	e := newEnv(t)
	before := e.readFile("reinsurance_preneed.yaml")
	e.open("/product/preneed_re/reinsurance")
	e.fillPreset()
	if !e.unsaved() {
		t.Error("a new treaty's terms entered leave the page saved: a reload would lose it without asking")
	}
	var name string
	e.js(`document.querySelector("#treaty-page [data-row=name] input").value`, &name)
	e.clickSel("#page-back")
	e.wait(`!!document.querySelector("#reinsurance #add-treaty")`)
	e.save()
	if b := e.banners(); name == "" || !strings.Contains(b, "The changes to "+name+" were dropped when its page was left. To keep "+name+", add it again.") {
		t.Errorf("Save says %q, want %q named", b, name)
	}
	e.saveNow("the second Save")
	if got := e.readFile("reinsurance_preneed.yaml"); got != before {
		t.Errorf("the treaty dropped was written:\n%s", got)
	}
	e.noErrors("a preset's treaty left")
}

// Treaties left with no name are counted.
func TestUnnamedTreatiesLeftAreCounted(t *testing.T) {
	e := newEnv(t)
	e.open("/product/preneed_re/reinsurance")
	for range 2 {
		e.wait(`!!document.querySelector("#reinsurance #add-treaty")`)
		e.pickPreset("other")
		e.wait(`!!document.querySelector("#treaty-page [data-row=reinsurer] input")`)
		e.typeIn("#treaty-page [data-row=reinsurer] input", "Typed Re")
		e.typeIn("#treaty-page [data-row=name] input", "")
		e.clickSel("#page-back")
	}
	e.wait(`!!document.querySelector("#reinsurance #add-treaty")`)
	e.save()
	if b := e.banners(); !strings.Contains(b, "The changes to 2 new treaties were dropped when their pages were left. To keep 2 new treaties, add them again.") {
		t.Errorf("Save says %q", b)
	}
	e.noErrors("unnamed treaties left")
}

// fillPreset adds a treaty from a preset with its share entered, opened on
// its page by Change.
func (e *env) fillPreset() {
	e.t.Helper()
	e.wait(`!!document.querySelector("#reinsurance #add-treaty")`)
	e.pickPreset("coins_qs")
	e.typeIn(`dialog input[aria-label="Share ceded"]`, "0.25")
	e.clickSel("#preset-change")
	e.wait(`!!document.querySelector("#treaty-page")`)
}

// offeredTiles are the presets Add treaty offers the product, under every
// answer, Something else among them.
func (e *env) offeredTiles() []string {
	e.t.Helper()
	e.wait(`!!document.querySelector("#reinsurance #add-treaty")`)
	e.clickSel("#reinsurance #add-treaty")
	e.wait(`!!document.querySelector("dialog.presets #preset-tiles")`)
	var out []string
	e.js(`(() => {
		const ids = new Set();
		for (const id of [...document.querySelectorAll("dialog.presets input[id^='reins-take-']")].map((x) => x.id)) {
			document.querySelector("dialog.presets label[for='" + id + "']").click();
			for (const b of document.querySelectorAll("dialog.presets [data-preset]")) if (b.dataset.preset !== "join") ids.add(b.dataset.preset);
		}
		return [...ids];
	})()`, &out)
	e.click("dialog.presets", "Cancel")
	e.wait(`!document.querySelector("dialog.presets")`)
	return out
}

// answerAll types text in every text box of the open preset's terms and
// reports how many there were (an answer can redraw its own).
func (e *env) answerAll(text string) int {
	e.t.Helper()
	var n int
	e.js(`((text) => {
		const boxes = [...document.querySelectorAll("dialog.presets .fields input[type=text]")];
		for (const x of boxes) {
			if (!x.isConnected) continue;
			x.value = text;
			for (const ev of ["input", "change"]) x.dispatchEvent(new Event(ev, { bubbles: true }));
		}
		return boxes.length;
	})(`+strconv.Quote(text)+`)`, &n)
	return n
}

// A new treaty's page opened and left with nothing entered was never a
// treaty: Save refuses nothing, from any tile of a life product or an
// annuity, its answers never touched or typed and cleared. With an answer
// entered, Save names it.
func TestBlankTreatyLeftIsSilent(t *testing.T) {
	e := newEnv(t)
	for _, p := range []struct {
		line string
		want []string
	}{
		{"preneed_re", []string{"qs_yrt", "yrt_excess", "pool", "cap", "coins_qs", "coins_yrt", "coins_block", "fw_block", "other"}},
		{"fda", []string{"coins_qs", "coins_block", "fw_block", "other"}},
	} {
		before := e.readFile("reinsurance_preneed.yaml")
		e.open("/product/" + p.line + "/reinsurance")
		if p.line == "fda" {
			e.reinsOn()
		}
		tiles := e.offeredTiles()
		got, want := slices.Sorted(slices.Values(tiles)), slices.Sorted(slices.Values(p.want))
		if !slices.Equal(got, want) {
			t.Fatalf("%s offers %v, want %v", p.line, got, want)
		}
		for _, id := range tiles {
			for _, how := range []string{"untouched", "typed and cleared", "entered"} {
				what := p.line + ", " + id + ", " + how
				e.wait(`!!document.querySelector("#reinsurance #add-treaty")`)
				e.pickPreset(id)
				if id == "other" {
					if how != "untouched" {
						e.wait(`!!document.querySelector("#treaty-page [data-row=reinsurer] input")`)
						e.typeIn("#treaty-page [data-row=reinsurer] input", "Typed Re")
						if how != "entered" {
							e.typeIn("#treaty-page [data-row=reinsurer] input", "")
						}
					}
				} else {
					if how != "untouched" && e.answerAll("0.5") == 0 {
						t.Fatalf("%s: no answers to type", what)
					}
					if how == "typed and cleared" {
						e.answerAll("")
					}
					e.clickSel("#preset-change")
				}
				e.wait(`!!document.querySelector("#treaty-page")`)
				e.quietPage()
				e.clickSel("#page-back")
				e.wait(`!!document.querySelector("#reinsurance #add-treaty")`)
				if how == "entered" {
					if !e.unsaved() {
						t.Errorf("%s: left, the page is not unsaved", what)
					}
					e.save()
					if b := e.banners(); !strings.Contains(b, "were dropped") || !strings.Contains(b, "add it again") {
						t.Errorf("%s: Save says %q", what, b)
					}
				} else if id != "other" && e.unsaved() {
					t.Errorf("%s: left blank, the page is unsaved", what)
				}
				e.saveNow(what)
				if b := e.banners(); b != "" {
					t.Errorf("%s: Save says %q", what, b)
				}
			}
		}
		if got := e.readFile("reinsurance_preneed.yaml"); got != before {
			t.Errorf("%s: a treaty left was written:\n%s", p.line, got)
		}
	}
	e.noErrors("a blank treaty left")
}

// The browser's Back to a new treaty left for the list finds it as it was
// entered, and Save writes it, refusing nothing.
func TestNewTreatyBackIsSaved(t *testing.T) {
	e := newEnv(t)
	e.open("/product/preneed_re/reinsurance")
	e.fillPreset()
	e.typeIn("#treaty-page [data-row=name] input", "came_back")
	for range 2 {
		e.clickSel("#page-back")
		e.wait(`!!document.querySelector("#reinsurance #add-treaty")`)
		e.js(`history.back()`, nil)
		e.wait(`(document.querySelector("#treaty-page [data-row=name] input") || {}).value === "came_back"`)
	}
	e.saveNow("back on the new treaty")
	if got := e.readFile("reinsurance_preneed.yaml"); strings.Count(got, "came_back") != 1 {
		t.Errorf("the treaty saved:\n%s", got)
	}
	e.noErrors("back to a new treaty")
}
