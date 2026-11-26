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
	"github.com/actuarigo/actuarigo/projection"
	"github.com/chromedp/chromedp"
)

// withMaximums writes the UL fixture with one COI scale for every policy,
// the guaranteed COI table (95% of the current rates from attained age 75)
// and guaranteed charges: the per 1,000 charge's maximum 0.10 every year
// and the policy fee's 12.
func withMaximums(t *testing.T, e *env) string {
	t.Helper()
	p := filepath.Join(e.td, "liability_assumptions_ul.yaml")
	src, _ := os.ReadFile(p)
	s := strings.Replace(string(src), "    scalar:\n      - {uw_class: preferred, value: 0.85}\n      - {smoker: smoker, value: 1.75}\n      - {sex: female, value: 0.90}\n      - {value: 1.00}\n",
		"    scalar: 1.00\n    guaranteed_table: ul_guaranteed_coi.csv\n", 1)
	s = strings.Replace(s, "    pct_of_av_annual: 0.0015\n",
		"    pct_of_av_annual: 0.0015\n    guaranteed:\n      per_1000_face_monthly_by_policy_year: [0.10]\n      policy_fee_monthly: 12\n", 1)
	if s == string(src) || !strings.Contains(s, "guaranteed_table") || !strings.Contains(s, "guaranteed:\n") {
		t.Fatal("the UL fixture's coi or charges block moved")
	}
	os.WriteFile(p, []byte(s), 0o644)
	return p
}

// overMax counts the current COI table's cells above the guaranteed
// maximum by the engine's comparison (projection.COIAgainstMaximum): each
// select cell at its issue age and duration, the ultimate cell in the
// year after the select period; scale 1, no addition, rating or extra.
func overMax(t *testing.T, cur, max string) int {
	t.Helper()
	c, err := assumptions.LoadCOITableCSV(cur)
	if err != nil {
		t.Fatal(err)
	}
	g, err := assumptions.LoadCOITableCSV(max)
	if err != nil {
		t.Fatal(err)
	}
	ul := &assumptions.PolicyUniversalLife{UniversalLife: &assumptions.UniversalLife{}, COIScalar: 1, COIRating: 1}
	ul.COIRateBasis, ul.GuaranteedCOIRateBasis = assumptions.COIAnnualDividedBy12, assumptions.COIAnnualDividedBy12
	ul.COITable, ul.GuaranteedCOITable = c, g
	s := c.Shape()
	n := 0
	for ia := s.FirstAge; ia <= s.MaxAge; ia++ {
		for col := 0; col <= s.SelectPeriod; col++ {
			if up, _ := projection.COIAgainstMaximum(ul, ia, col+1); up {
				n++
			}
		}
	}
	return n
}

// chargesShot writes the page, 1040 wide and whole, to
// the mockups when E2E_KIT_SHOTS is
// set (the spec's screenshots, beside the mockups).
func (e *env) chargesShot(name string) {
	e.t.Helper()
	if os.Getenv("E2E_KIT_SHOTS") == "" {
		return
	}
	var buf []byte
	if err := chromedp.Run(e.ctx, chromedp.EmulateViewport(1040, 900), chromedp.FullScreenshot(&buf, 100)); err != nil {
		e.t.Logf("screenshot %s: %v", name, err)
		return
	}
	dir := filepath.Join("..", "..", "..", "docs", "specs", "active", "mockups", "UI", "screens")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, name+".png"), buf, 0o644)
}

// ulCharges opens UL › COI and charges and waits for its pieces.
func (e *env) ulCharges() {
	e.t.Helper()
	e.open("/product/ul/charges")
	e.wait(`!!document.querySelector("[data-paired='universal_life.charges.policy_fee_monthly']") && !!document.querySelector("[data-coi-max]")`)
}

func TestCOIPageDefersDatedMaximum(t *testing.T) {
	e := newEnv(t)
	withMaximums(t, e)
	file := filepath.Join(e.td, "ul_guaranteed_coi.csv")
	if err := os.WriteFile(file, []byte("calendar_year,rate\n2026,5\n2027,6\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	e.open("/product/ul/charges/table:universal_life.coi.table")
	e.wait(`document.querySelector("[data-coi-check]")?.textContent.includes("rates by calendar or projection year depend on each policy's dates")`)
	if e.act(`!!document.querySelector("td[data-over]")`) {
		t.Fatal("the current table marks rates above a maximum that depends on dates")
	}
}

// UL › COI and charges (UI01_3c): the groups in the mockup's order; the
// COI tables as table source fields (#name, their shape under the label, a
// chevron to their page); the tag counting the cells above the guaranteed
// maximum as the engine compares them, with Show leading to the current
// table's page; the policy fee as Value and Max side by side; the charge
// per 1,000 as one grid with a Current and a Guaranteed max column; the
// charges' bases as dropdown sub-rows; the read-back.
func TestCOIAndChargesPage(t *testing.T) {
	e := newEnv(t)
	withMaximums(t, e)
	e.ulCharges()
	var shape struct {
		Groups, Tables, Summaries, Pages []string
		Fee                              []string
		FeeTabs                          []string
		GridCols                         []string
		Bases                            []string
		Modeling                         bool
	}
	e.js(`(() => ({ Groups: [...document.querySelectorAll(".kpage > .kgroup > .gh > span:first-child")].map(x => x.textContent),
		Tables: [...document.querySelectorAll("[data-table-source] .num input")].map(i => i.value),
		Summaries: [...document.querySelectorAll("[data-table-summary]")].map(x => x.textContent),
		Pages: [...document.querySelectorAll("[data-table-page]")].map(a => a.getAttribute("href")),
		Fee: [...document.querySelectorAll("[data-paired='universal_life.charges.policy_fee_monthly'] .num input")].map(i => i.value),
		FeeTabs: [...document.querySelectorAll("[data-paired='universal_life.charges.policy_fee_monthly'] .row .lbl > span")].map(x => x.textContent),
		GridCols: [...document.querySelectorAll("[data-paired='universal_life.charges.per_1000_face_monthly_by_policy_year'] .num[data-source]")].map(x => x.dataset.source + ":" + (x.querySelector(".txt") || x.querySelector("input") || {}).textContent),
		Bases: ["universal_life.charges.per_1000_on", "universal_life.pct_of_av_on"].filter(k => document.querySelector('[id="field-' + k + '"].sub select')),
		Modeling: !!document.querySelector('[id="field-universal_life.coi.rate_basis"]') }))()`, &shape)
	if want := []string{"Cost of insurance", "Premium load", "Monthly charges", "Read-back"}; !slices.Equal(shape.Groups, want) {
		t.Errorf("groups %v, want %v", shape.Groups, want)
	}
	e.wait(`document.querySelectorAll("[data-table-summary]").length === 2`)
	e.js(`[...document.querySelectorAll("[data-table-summary]")].map(x => x.textContent)`, &shape.Summaries)
	if !slices.Equal(shape.Tables, []string{"#ul_coi_select_ultimate", "#ul_guaranteed_coi"}) || len(shape.Summaries) != 2 || !strings.Contains(shape.Summaries[0], "issue age · 118") {
		t.Errorf("the COI tables %v, shapes %v", shape.Tables, shape.Summaries)
	}
	if !slices.Equal(shape.Pages, []string{"#/product/ul/charges/coi_table", "#/product/ul/charges/guaranteed_coi_table"}) {
		t.Errorf("the tables' pages %v", shape.Pages)
	}
	// UI03: the charge and its guaranteed maximum, each the standard field,
	// the maximum a sub-row named so.
	if !slices.Equal(shape.Fee, []string{"9", "12"}) || len(shape.FeeTabs) != 2 || shape.FeeTabs[1] != "Guaranteed maximum" {
		t.Errorf("the policy fee %v, tabs %v", shape.Fee, shape.FeeTabs)
	}
	// TB3: the charge per 1,000 by policy year and its maximum, each a
	// standard field (a list a Table, opening its table page).
	if len(shape.GridCols) != 2 || !strings.HasPrefix(shape.GridCols[0], "table:By policy year · ") {
		t.Errorf("the per 1,000 charge and its maximum %v", shape.GridCols)
	}
	if len(shape.Bases) != 2 || shape.Modeling {
		t.Errorf("the bases as dropdown sub-rows %v; a rate basis on the section page %v", shape.Bases, shape.Modeling)
	}

	// The over-maximum tag: the engine's count.
	want := overMax(t, filepath.Join(e.td, "ul_coi_select_ultimate.csv"), filepath.Join(e.td, "ul_guaranteed_coi.csv"))
	if want == 0 {
		t.Fatal("the fixture's current COI is nowhere above its maximum")
	}
	e.wait(`!!document.querySelector("[data-over-count]")`)
	var tag struct {
		Count, Text, Show string
	}
	e.js(`(() => { const t = document.querySelector("[data-over-count]"); return { Count: t.dataset.overCount, Text: t.textContent, Show: document.querySelector("[data-over-show]").getAttribute("href") }; })()`, &tag)
	if tag.Count != itoa(want) || tag.Text != itoa(want)+" cells above guaranteed max — capped at guaranteed when run" || !strings.HasPrefix(tag.Show, "#/product/ul/charges/coi_table?cell=") {
		t.Errorf("the tag %+v, want %d cells", tag, want)
	}
	e.wait(`document.querySelector('[data-readback-for="universal_life.coi.guaranteed_table"]').textContent.includes("the cost of insurance at ages")`)
	e.chargesShot("UI01_3c_ul_coi_charges")

	// Show: the current table's page, the cells above tinted.
	e.clickSel("[data-over-show]")
	e.wait(`location.hash.startsWith("#/product/ul/charges/coi_table") && document.querySelectorAll("[data-table-page-of] td[data-over]").length > 0`)
	var page struct {
		Title, Back, Name, Used string
		Basis                   bool
		Over                    int
		Read                    string
	}
	e.wait(`document.querySelector("[data-used-by]").textContent !== "" && document.querySelector("[data-table-readback]").textContent.includes("cells across the table")`)
	e.js(`(() => ({ Title: document.getElementById("page-title").textContent, Back: (document.getElementById("page-back") || {}).textContent,
		Name: document.querySelector("[data-table-name]").textContent, Used: document.querySelector("[data-used-by]").textContent,
		Basis: !!document.querySelector('[id="field-universal_life.coi.rate_basis"] .seg'),
		Over: document.querySelectorAll("[data-table-page-of] td[data-over]").length, Read: document.querySelector("[data-table-readback]").textContent }))()`, &page)
	if page.Title != "Current COI rates" || page.Back != "‹ Back to COI and charges" || page.Name != "ul_coi_select_ultimate.csv" || !strings.Contains(page.Used, "Current COI rates · ul") || !page.Basis {
		t.Errorf("the table page %+v", page)
	}
	if !strings.Contains(page.Read, itoa(want)+" cells across the table exceed the guaranteed maximum") {
		t.Errorf("the table page's read-back %q", page.Read)
	}
	e.chargesShot("UI01_3c_ul_coi_table")
	e.toSection("charges/guaranteed_coi_table")
	e.wait(`!!document.querySelector("[data-table-page-of='universal_life.coi.guaranteed_table'] table.tsheet") && !!document.querySelector('[id="field-universal_life.coi.guaranteed_rate_basis"]')`)
	var tinted int
	e.js(`document.querySelectorAll("td[data-over]").length`, &tinted)
	if tinted != 0 {
		t.Errorf("%d cells tinted on the guaranteed table's page", tinted)
	}
	e.chargesShot("UI01_3c_ul_guaranteed_coi_table")
	e.noErrors("COI and charges")
}

func itoa(n int) string { return strconv.Itoa(n) }

// A COI table picked through the Table tab's menu, its page opened by the
// chevron, a cell changed and Saved: the CSV holds the cell.
func TestCOITablePageSave(t *testing.T) {
	e := newEnv(t)
	e.ulCharges()
	src := "[data-table-source='universal_life.coi.table']"
	e.clickSel(src + " .num .src")
	e.drawerPick("ul_coi_to_age_39.csv")
	e.wait(`document.querySelector(` + jsString(src+" .num input") + `).value === "#ul_coi_to_age_39"`)
	e.clickSel(src + " a.chev")
	e.wait(`location.hash === "#/product/ul/charges/coi_table" && !!document.querySelector("[data-table-page-of] input.cell")`)
	var name string
	e.js(`document.querySelector("[data-table-name]").textContent`, &name)
	if name != "ul_coi_to_age_39.csv" {
		t.Fatalf("the table page shows %q", name)
	}
	e.setIn("[data-table-page-of] tr[data-table-row='0']", "input.cell[data-col='0']", "0.0250")
	e.save()
	b, _ := os.ReadFile(filepath.Join(e.td, "ul_coi_to_age_39.csv"))
	if !strings.Contains(string(b), "\n0,1,0.0250\n0,2,0.0277") {
		t.Errorf("the saved table: %.120q", b)
	}
	y, _ := os.ReadFile(filepath.Join(e.td, "liability_assumptions_ul.yaml"))
	if !strings.Contains(string(y), "table: ul_coi_to_age_39.csv") {
		t.Errorf("the COI table picked is not saved")
	}
	e.noErrors("COI table page")
}

// A table over the GUI's CSV preview limit opens read only, too large to
// edit here.
func TestCOITablePageTooLarge(t *testing.T) {
	e := newEnv(t)
	var b strings.Builder
	b.WriteString("issue_age,dur1,dur2,dur3,ultimate\n")
	for b.Len() < 1<<20+1000 {
		b.WriteString("0,0.0200000000000000000000,0.0277,0.0367,0.0469\n")
	}
	os.WriteFile(filepath.Join(e.td, "ul_coi_big.csv"), []byte(b.String()), 0o644)
	p := filepath.Join(e.td, "liability_assumptions_ul.yaml")
	src, _ := os.ReadFile(p)
	os.WriteFile(p, []byte(strings.Replace(string(src), "table: ul_coi_select_ultimate.csv", "table: ul_coi_big.csv", 1)), 0o644)
	e.open("/product/ul/charges/coi_table")
	e.wait(`!!document.querySelector("[data-too-large]")`)
	var ro bool
	e.js(`[...document.querySelectorAll("[data-table-page-of] input.cell")].every(i => i.readOnly)`, &ro)
	if !ro {
		t.Error("a table too large to edit has editable cells")
	}
	e.noErrors("too large table")
}

// A paired charge's maximum set by policy year and Saved: the YAML holds both keys;
// the premium load switch on draws the two parts' grids, off the one.
func TestPairedGridSave(t *testing.T) {
	e := newEnv(t)
	p := filepath.Join(e.td, "liability_assumptions_ul.yaml")
	e.ulCharges()
	load := "[data-paired='universal_life.charges.premium_load_by_policy_year'] [data-pair='max']"
	// TB3: a new table on the maximum's own table page.
	e.pasteList(load, "0.10, 0.06")
	e.wait(`!!document.querySelector("[data-paired='universal_life.charges.policy_fee_monthly']")`)
	// Max blank: no guaranteed maximum, as the loader reads it.
	e.setIn("[data-paired='universal_life.charges.policy_fee_monthly'] [data-pair='max']", ".num input", "")
	e.chargesShot("UI01_3c_ul_premium_load_max")
	e.save()
	b, err := assumptions.LoadBasis(p)
	if err != nil {
		t.Fatalf("the saved file does not load: %v", err)
	}
	if cur, max := b.UniversalLife.PremiumLoad.Values(), b.UniversalLife.Guaranteed.PremiumLoad.Values(); len(cur) != 1 || len(cur[0]) != 11 || len(max) != 1 || !slices.Equal(max[0], []float64{0.10, 0.06}) {
		t.Errorf("the premium load %v, its maximum %v", cur, max)
	}
	y, _ := os.ReadFile(p)
	if !strings.Contains(string(y), "guaranteed:\n      premium_load_by_policy_year: [0.1, 0.06]") && !strings.Contains(string(y), "premium_load_by_policy_year: [0.10, 0.06]") {
		t.Errorf("the YAML: %s", y)
	}

	// The switch: up to and above target, each a paired charge (UI03: the
	// charge and its maximum, each the standard field).
	grids := func() []string {
		var g []string
		e.js(`[...document.querySelectorAll("[data-paired]")].map(x => x.dataset.paired.replace("universal_life.charges.", ""))`, &g)
		return g
	}
	if got := grids(); !slices.Contains(got, "premium_load_by_policy_year") || slices.Contains(got, "premium_load_up_to_target_by_policy_year") {
		t.Errorf("switch off: %v", got)
	}
	e.clickSel("#feature-premium_load_at_target .switch input")
	e.wait(`!!document.querySelector("[data-paired='universal_life.charges.premium_load_excess_by_policy_year']")`)
	if got := grids(); slices.Contains(got, "premium_load_by_policy_year") || !slices.Contains(got, "premium_load_up_to_target_by_policy_year") {
		t.Errorf("switch on: %v", got)
	}
	e.chargesShot("UI01_3c_ul_premium_load_split")
	e.clickSel("#feature-premium_load_at_target .switch input")
	e.wait(`!!document.querySelector("[data-paired='universal_life.charges.premium_load_by_policy_year']")`)
	e.noErrors("paired grid")
}

// IUL's COI and charges is UL's on its prefix, with the charge source
// (moved from Modeling); ISWL's its COI table and charges; FIA's Fees its
// three source fields.
func TestChargesOtherProducts(t *testing.T) {
	e := newEnv(t)
	e.open("/product/iul/charges")
	e.wait(`!!document.querySelector("[data-paired='indexed_universal_life.charges.policy_fee_monthly']") && !!document.querySelector('[id="field-indexed_universal_life.charge_source"]')`)
	e.chargesShot("UI01_3c_iul_coi_charges")
	e.open("/product/iswl/charges")
	e.wait(`!!document.querySelector("[data-table-source='interest_sensitive_whole_life.coi.table'] a.chev")`)
	var href string
	e.js(`document.querySelector("[data-table-page]").getAttribute("href")`, &href)
	if href != "#/product/iswl/charges/coi_table" {
		t.Errorf("ISWL's COI table page %q", href)
	}
	e.chargesShot("UI01_3c_iswl_coi_charges")
	e.open("/product/fia/charges")
	e.wait(`document.getElementById("page-title").textContent === "Fees"`)
	var rows []string
	e.js(`[...document.querySelectorAll(".kpage .num[data-source]")].map(n => n.dataset.field)`, &rows)
	if !slices.Equal(rows, []string{"Policy fee", "Rider fee", "Maturity age"}) {
		t.Errorf("FIA's Fees: %v", rows)
	}
	e.chargesShot("UI01_3c_fia_fees")
	e.noErrors("other products' charges")
}

// UL's and IUL's Addition to the rate is entered as ISWL's (DC2h item 3):
// an annual decimal rate per 1 of net amount at risk, never per 1,000, and
// saved and reopened as typed; the flat extra stays per 1,000.
func TestULCOIAnnualDecimalRateRoundTrip(t *testing.T) {
	e := newEnv(t)
	for _, c := range []struct{ line, prefix string }{{"ul", "universal_life."}, {"iul", "indexed_universal_life."}} {
		sel := "[id='field-" + c.prefix + "coi.additive']"
		flat := "[id='field-" + c.prefix + "coi.flat_extra']"
		for _, rate := range []string{"0.0005", "0.5", "0.0005"} {
			e.open("/product/" + c.line + "/charges")
			e.wait(`!!document.querySelector("` + sel + ` input")`)
			var words, flatWords string
			e.js(`document.querySelector("`+sel+`").innerText`, &words)
			if !strings.Contains(words, "annual decimal rate") || strings.Contains(words, "per 1,000 / yr") {
				t.Errorf("%s COI addition: %s", c.line, words)
			}
			e.js(`document.querySelector("`+flat+`").innerText`, &flatWords)
			if !strings.Contains(flatWords, "per 1,000 / yr") {
				t.Errorf("%s flat extra: %s", c.line, flatWords)
			}
			e.setIn(sel, "input", rate)
			e.save()
			e.open("/product/" + c.line + "/charges")
			e.wait(`!!document.querySelector("` + sel + ` input")`)
			var got string
			e.js(`document.querySelector("`+sel+` input").value`, &got)
			if got != rate {
				t.Errorf("%s: saved %s, reopened %s", c.line, rate, got)
			}
		}
	}
	e.noErrors("UL and IUL annual decimal COI rate")
}
