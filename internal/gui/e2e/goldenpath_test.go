//go:build e2e

package e2e

import (
	"encoding/csv"
	"maps"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/goccy/go-yaml"
)

// The preneed golden path (SPEC_20): the one route a beta tester must get
// through, from a model with no products to an income statement, every
// input entered through the pages: New product › Preneed and the Sunset
// extract (UI01_6a: the identity fields matched by name, the sex codes
// matched on Policies › In-force file; the face, premium, its mode and its
// codes, paying years on their pages; the policies per record and the
// growth in percent on the In-force file page); a minimum basis on the
// assumptions form, the lapse scale varied by channel (a column not used
// yet, declared as it is picked); the projection page (valuation date, projection years,
// the financials, the line; no Reserves row); an all-lines lapse_up_10
// sensitivity; Check and Run (the outputs a CLI run of the same run file
// writes, byte for byte); the outputs and the statements; then a second
// server on the same folder opens every page on what the first saved.
func TestGoldenPathPreneed(t *testing.T) {
	e := newEnvWith(t, emptyProjection)
	dir := filepath.Dir(e.td)
	run, proj := filepath.Join(e.td, "e2e_run.yaml"), filepath.Join(e.td, "e2e_projection.yaml")
	out := filepath.Join(dir, "out")
	// The very start, the only files written by hand: a run file naming no
	// basis, statements or sensitivities, and no sensitivities file beside
	// it, so each is set through the pages.
	os.WriteFile(run, []byte("projection: e2e_projection.yaml\nnonforfeiture: none\nfinancials: none\nout: "+out+"\n"), 0o644)
	os.Remove(filepath.Join(e.td, "sensitivities.yaml"))
	step := func(name string) {
		t.Helper()
		e.noErrors(name)
		e.screenshot("golden_" + name)
	}

	// 1. New product: Liabilities › Products and assumptions › New product ›
	// Preneed, its file the Sunset extract. It lands on Policies › In-force
	// file, the index listing its sections; every identity field is matched
	// by its header.
	e.newProductWith("preneed", "preneed", "", []string{"inforce"}, "sunset_preneed.txt")
	l := goldenLine(t, proj)
	if l.Product != "preneed" || l.Inforce != "inforce/sunset_preneed.txt" || l.Layout != "inforce/preneed_format.yaml" {
		t.Fatalf("the projection's line: %+v", l)
	}
	if got := e.indexLabels(); !slices.Equal(got, lifeSections) {
		t.Errorf("the preneed page's sections %v, want %v", got, lifeSections)
	}
	step("1_new_product")

	// 2. In-force file: the sex codes matched to words; each in-force field
	// a page reads mapped on its page; the rest on the In-force file page.
	e.wait(`!!document.querySelector("#identity-grid [data-first=issue_age]")`)
	g := e.identityGrid()
	if g["id"].Column != "POLICY_NO" || g["plan_code"].Column != "PLAN_CD" || g["sex"].Column != "INSD_SEX" || g["issue_age"].Column != "ISS_AGE" || g["issue_date"].Column != "ISS_DT" ||
		!strings.Contains(g["sex"].Odd, "2 codes not matched") {
		t.Errorf("the identity grid: %+v", g)
	}
	e.matchCodes("sex", map[string]string{"1": "M", "2": "F"})
	e.wait(`!!document.querySelector('#identity-grid [data-odd=sex] [data-codes][data-unmatched="0"]')`)
	// Each record's values at the valuation date, on Current balances
	// (CB1): the policies per record and the face; the read-back totals
	// them.
	e.toSection("balances")
	e.mapIn("policy_count", "POL_CNT")
	e.waitMapped("policy_count", "POL_CNT")
	e.mapIn("face", "CUR_FACE_AMT")
	e.waitMapped("face", "CUR_FACE_AMT")
	e.wait(`(() => { const r = document.querySelector("[data-balances-readback] .readback"); return !!r && /^1,000 records: [\d,.]+( million)? policies(,| and) [\d,.]+( million| billion)? face/.test(r.textContent); })()`)
	var balances string
	e.js(`document.querySelector("[data-balances-readback] .readback").textContent`, &balances)
	if !strings.HasPrefix(balances, "1,000 records: ") {
		t.Errorf("Current balances' read-back: %q", balances)
	}
	step("2_current_balances")
	e.toSection("premiums")
	e.mapIn("modal_premium", "MODAL_PREM")
	e.waitMapped("modal_premium", "MODAL_PREM")
	e.mapIn("pay_years", "PAY_YRS")
	e.waitMapped("pay_years", "PAY_YRS")
	e.clickSel(`[data-inforce-source="premium_mode"] .src`)
	e.wait(`!!document.querySelector('.kmenu button[data-value="inforce:PREM_MODE"]')`)
	e.clickSel(`.kmenu button[data-value="inforce:PREM_MODE"]`)
	e.wait(`(() => { const r = document.querySelector('[data-inforce-source="premium_mode"] [data-linked]'); return r && r.dataset.linked === "PREM_MODE"; })()`)
	e.toSection("policies/inforce")
	e.wait(`!!document.querySelector('[data-used="premium_mode"] [data-codes]')`)
	e.matchCodes("premium_mode", map[string]string{"00": "single", "01": "annual", "02": "semiannual", "04": "quarterly", "12": "monthly"})
	e.wait(`!!document.querySelector('[data-used="premium_mode"]') && !document.querySelector('[data-used="premium_mode"] [data-unmatched]:not([data-unmatched="0"])')`)
	// The face growth is mapped on the page that uses it (UI02_3a).
	e.toSection("features")
	e.wait(`!!document.querySelector('[data-other-inforce="features"]') && !!document.querySelector('#main [data-inforce="face_growth"]')`)
	e.mapOther("face_growth", "GROWTH_PCT", "0.01")
	e.toSection("policies/inforce")
	e.wait(`!!document.querySelector('[data-used="premium_mode"]')`)
	if used := e.usedRows(); used["face"] != "CUR_FACE_AMT" || used["modal_premium"] != "MODAL_PREM" || used["pay_years"] != "PAY_YRS" || used["premium_mode"] != "PREM_MODE" {
		t.Errorf("the columns used by input pages: %+v", used)
	}
	var readback string
	e.js(`document.querySelector("#inforce-page .readback").textContent`, &readback)
	// No date: the product page reads no projection (PJ1a).
	if !strings.HasPrefix(readback, "1,000 policies from sunset_preneed.txt") || strings.Contains(readback, "as of 2026") {
		t.Errorf("the In-force file's read-back: %q", readback)
	}
	lay, err := projection.LoadInforceLayout(filepath.Join(e.td, l.Layout))
	if err != nil {
		t.Fatal(err)
	}
	if missing := lay.MissingNeeds("preneed", nil); len(missing) > 0 {
		t.Errorf("the format still lacks %v", missing)
	}
	step("2_inforce")

	// 3. Assumptions: a minimum basis through the form, then the lapse
	// scale varied by channel.
	assumptionsPath := filepath.Join(e.td, l.Assumptions)
	e.open("/product/preneed/mortality")
	e.wait(`!!document.querySelector("[id='field-mortality.table'] button") && !!document.getElementById("readiness")`)
	// The blank product (SPEC_38d): its sections, no More options, the
	// readiness list naming the maturity age until it is entered, and the
	// zero note naming the blank mortality table and lapse rates (SPEC_E1b)
	// until they are.
	var more int
	e.js(`[...document.querySelectorAll("#main button, #main a")].filter(b => /More options|Fewer options/.test(b.textContent)).length`, &more)
	if more != 0 {
		t.Errorf("%d More options links", more)
	}
	if got := e.zeroNote(); got != "This product projects no deaths and no lapses: the mortality table and lapse rates are blank." {
		t.Errorf("a blank preneed's zero note: %q", got)
	}
	e.noRequiredTags("a blank preneed")
	if n, names := e.stillNeeded(); n != 0 {
		t.Errorf("a blank preneed: %d still needed: %s", n, names)
	}
	e.chooseTable("[id='field-mortality.table']", filepath.Join(dir, "tables", "USA_Mortality", "2015_preneed_basic_alb.csv"))
	e.wait(`document.querySelector("[id='field-mortality.table'] input[type=text]").title.endsWith("/tables/USA_Mortality/2015_preneed_basic_alb.csv")`)
	e.toSection("features")
	e.typeIn("[id='field-maturity_age'] input[type=text]", "0")
	e.toSection("modeling")
	e.typeIn("#main input[aria-label='Basis name']", "golden_preneed")
	e.typeIn("#main input[aria-label='Discount rate']", "0.045")
	e.toSection("lapse")
	e.pasteList("[id='field-lapse.rates_by_policy_year']", "0.08, 0.05, 0.04, 0.03, 0.02")
	if got := e.zeroNote(); got != "" {
		t.Errorf("a table and lapse rates entered, the zero note says %q", got)
	}
	e.toSection("expenses")
	e.wait(`!!document.querySelector("[data-add-item='expenses.items']")`)
	e.addCostItem("expenses.items", "Maintenance per policy", map[string]string{"charged_on": "per_policy", "rate": "18"})
	// Premium tax is on Premiums (UI01_1).
	e.toSection("premiums")
	e.typeIn("[id='field-expenses.premium_tax'] input[type=text]", "0.02")
	// The commission in policy year 1 only (UI01_4d, EC1).
	e.toSection("commissions")
	e.wait(`!!document.querySelector("[data-add-item='commissions.items']")`)
	e.addCostItem("commissions.items", "First-year commission", map[string]string{"rate": "0.08", "to_policy_year": "1"})
	var rows []string
	// The lapse scale is a varied input (UI01_4a): its source menu's
	// Varies by… picks channel, a value per channel, DIRECT's typed.
	e.toSection("lapse")
	const scale = "[id='field-lapse.scalar']"
	e.clickSel(scale + " .num .src")
	e.wait(`!!document.querySelector(".kmenu button[data-value='more:Varies by…']")`)
	e.clickSel(".kmenu button[data-value='more:Varies by…']")
	// CHANNEL, a column not used yet: picked, it is declared as the
	// attribute channel.
	e.wait(`!!document.querySelector(".kmenu[data-menu=varies-by] button[data-value='col:CHANNEL']")`)
	e.clickSel(".kmenu[data-menu=varies-by] button[data-value='col:CHANNEL']")
	e.wait(`!!document.querySelector("` + scale + ` [data-branch='DIRECT'] input")`)
	e.typeIn(scale+" [data-branch='DIRECT'] input", "1.25")
	// Records with no channel read the fallback.
	e.typeIn(scale+" [data-branch-rest] input", "1")
	e.js(`[...document.querySelectorAll("`+scale+` [data-branch], `+scale+` [data-branch-rest]")].map(r => (r.dataset.branch || "other") + "|" + r.querySelector("input").value)`, &rows)
	if len(rows) < 3 || !slices.Contains(rows, "DIRECT|1.25") || !slices.Contains(rows, "other|1") {
		t.Errorf("the lapse scale by channel: %q", rows)
	}
	var saved bool
	e.js(saveClick, &saved)
	if !saved {
		var text string
		e.js(`document.getElementById("banners").textContent`, &text)
		t.Fatalf("the assumptions did not save: %s", text)
	}
	raw, _ := os.ReadFile(assumptionsPath)
	for _, want := range []string{"basis_name: golden_preneed", "discount_rate: 0.045", "maturity_age: 0", "table: ../tables/USA_Mortality/2015_preneed_basic_alb.csv",
		"rates_by_policy_year: [0.08, 0.05, 0.04, 0.03, 0.02]", "{channel: DIRECT, value: 1.25}", "premium_tax: 0.02"} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("the saved assumptions lack %q:\n%s", want, raw)
		}
	}
	if strings.Contains(string(raw), "issue:") {
		t.Errorf("the saved assumptions give a new business rate, with no new business on the line:\n%s", raw)
	}
	if lay, err := projection.LoadInforceLayout(filepath.Join(e.td, l.Layout)); err != nil {
		t.Error(err)
	} else if !slices.Contains(lay.Attributes(), "channel") {
		t.Errorf("the saved layout's attributes: %v", lay.Attributes())
	}
	if b, err := loadBasis(assumptionsPath); err != nil {
		t.Errorf("the saved assumptions do not load: %v", err)
	} else if x, y := costRate(t, b.ExpenseItems, "Maintenance per policy"), costRate(t, b.CommissionItems, "First-year commission"); x != 18 || y != 0.08 {
		t.Errorf("the saved maintenance expense %v and first-year commission %v, want 18 and 0.08", x, y)
	}
	var left []string
	e.js(`[...document.querySelectorAll("#readiness [data-item=error]")].map(li => li.textContent)`, &left)
	if len(left) > 0 {
		t.Errorf("saved, the readiness still lists %v", left)
	}
	// Emitted again through the GUI's emitter, the file is the same bytes.
	var again struct {
		YAML   string   `json:"yaml"`
		Errors []string `json:"errors"`
	}
	e.js(`(async () => {
		const t = new URLSearchParams(location.search).get("t"), h = { "X-Token": t, "Content-Type": "application/json" };
		const path = `+jsString(assumptionsPath)+`;
		const doc = await (await fetch("/api/doc?" + new URLSearchParams({ kind: "liability", path, product: "preneed" }), { headers: h })).json();
		return await (await fetch("/api/doc/preview", { method: "POST", headers: h, body: JSON.stringify({ kind: "liability", path, product: "preneed", values: doc.values }) })).json();
	})()`, &again)
	if len(again.Errors) > 0 || again.YAML != string(raw) {
		t.Errorf("emitted again, the assumptions differ (%v): %s", again.Errors, firstDiff(raw, []byte(again.YAML)))
	}
	step("3_assumptions")

	// 4. The projection page: the valuation date, 30 projection years, the
	// financials, the line ticked; no Reserves row.
	e.goldenSettings(run, proj, "preneed")
	step("4_settings")

	// 5. Sensitivity: Sensitivities › New sensitivity, every line (the
	// default), the lapse scale × 1.1; then ticked on the projection page.
	e.open("/sensitivities/new")
	e.wait(`!!document.getElementById("sensName")`)
	e.typeIn("#sensName", "lapse_up_10")
	e.click("#main", "Create")
	// The product page's frame over every product (SN2b): its Lapse page.
	e.wait(`location.hash.startsWith("#/sensitivity/lapse_up_10/products/") && !!document.querySelector("#rail nav.list a[data-section=lapse]")`)
	e.clickSel("#rail nav.list a[data-section=lapse]")
	e.wait(`!!document.querySelector("[id='field-lapse.scalar'] .num")`)
	e.sensPick("[id='field-lapse.scalar']", "scale")
	e.wait(`!!document.querySelector("[id='field-lapse.scalar'] input[data-operand]")`)
	e.typeIn("[id='field-lapse.scalar'] input[data-operand]", "1.1")
	e.js(saveClick, &saved)
	if !saved {
		t.Fatal("the sensitivity did not save")
	}
	sens, err := runner.LoadSensitivities(filepath.Join(e.td, "sensitivities.yaml"))
	if err != nil || len(sens) != 1 || sens[0].Name != "lapse_up_10" || sens[0].AllLines == "" || len(sens[0].Lines) != 0 {
		t.Fatalf("sensitivities.yaml (%v): %+v", err, sens)
	}
	if all, _ := os.ReadFile(sens[0].AllLines); !regexp.MustCompile(`(?m)^lapse:\n  scalar: \{times: 1\.1\}$`).Match(all) {
		t.Errorf("the all-lines file:\n%s", all)
	}
	e.projectionSection("e2e_run", "sensitivities")
	e.wait(`!!document.querySelector("input[aria-label='lapse_up_10']")`)
	e.js(`(() => { const b = document.querySelector("input[aria-label='lapse_up_10']"); if (!b.checked) b.click(); return true; })()`, nil)
	e.js(saveClick, &saved)
	rf, err := runner.LoadRunFile(run)
	if err != nil {
		t.Fatal(err)
	}
	// The one sensitivity ticked is every sensitivity, which the run file
	// writes as no list (sensitivities_run: every one).
	if rf.Sensitivities != "sensitivities.yaml" || (len(rf.SensitivitiesRun) > 0 && !slices.Equal(rf.SensitivitiesRun, []string{"lapse_up_10"})) {
		t.Errorf("the run file's sensitivities: %q, run %v", rf.Sensitivities, rf.SensitivitiesRun)
	}
	step("5_sensitivity")

	// 6. Check and run: Projections › Run, with the policy summary on
	// (Advanced); the outputs are a CLI run's, byte for byte.
	e.goldenRun(run, out, "preneed", "1,000", "Projects preneed (in-force) from 2026-01-31 for 30 years", "Runs 1 sensitivity.")
	if _, err := os.Stat(filepath.Join(out, "sensitivities", "lapse_up_10", "preneed")); err != nil {
		t.Errorf("lapse_up_10 did not run: %v", err)
	}
	step("6_run")

	// 7. Outputs: the files list, the policy summary, the statements.
	e.goldenOutputs(out, "preneed", "sensitivity_summary.csv")
	step("7_outputs")

	// 8. Reopen: a second server on the same folder shows on every page what
	// the first saved, with no page errors and nothing refused.
	e2 := newEnvOn(t, dir)
	noBad := e2.noBad
	e2.open("/liabilities/products")
	e2.wait(`!!document.querySelector("[data-line='preneed'] .meta") && document.querySelector("[data-line='preneed'] .meta").textContent !== ""`)
	var feats string
	e2.js(`document.querySelector("[data-line='preneed']").textContent`, &feats)
	if strings.Contains(feats, "incomplete") || strings.Contains(feats, "No mortality") {
		t.Errorf("reopened, the preneed card says %q", feats)
	}
	noBad("reopen products")
	e2.open("/liabilities/inforce")
	e2.wait(`!!document.querySelector('.card.ifile[data-file="sunset_preneed.txt"] [data-records]')`)
	var records string
	e2.js(`document.querySelector('.card.ifile[data-file="sunset_preneed.txt"] [data-records]').textContent`, &records)
	if records != "1,000" {
		t.Errorf("reopened, the in-force card reads %q records", records)
	}
	noBad("reopen in-force files")
	e2.open("/liabilities/formats")
	e2.wait(`!!document.querySelector('.card.fmtcard[data-path$="/preneed_format.yaml"]')`)
	var users []string
	e2.js(`[...document.querySelectorAll('.card.fmtcard[data-path$="/preneed_format.yaml"] .user a')].map(a => a.textContent)`, &users)
	if !slices.Equal(users, []string{"preneed"}) {
		t.Errorf("reopened, the format is used by %v", users)
	}
	noBad("reopen formats")
	e2.reopenInforceFile("preneed", "1,000 policies from sunset_preneed.txt")
	noBad("reopen in-force file")
	// Each section's inputs, read on its page.
	var form struct{ Basis, Discount, Table, Lapse, PerPolicy, Tax, Upfront, Scalar string }
	v := func(id string) string {
		var x string
		e2.js(`(() => { const i = document.querySelector("[id='`+id+`'] input[type=text]"); return i ? i.value : "missing"; })()`, &x)
		return x
	}
	e2.open("/product/preneed/lapse")
	e2.wait(`!!document.querySelector("[id='field-lapse.scalar'] [data-varied-summary], [id='field-lapse.scalar'] [data-varied-chip]")`)
	e2.js(`(() => { const f = document.querySelector("[id='field-lapse.scalar']"); const c = f.querySelector("[data-varied-chip]"); if (c) return c.dataset.variedChip;
		return ((/^(\w+) · /.exec(f.querySelector("[data-varied-summary]").textContent) || [])[1] || "").toLowerCase(); })()`, &form.Scalar)
	e2.js(`document.querySelector("[id='field-lapse.rates_by_policy_year']").textContent.replace(/\s+/g, " ")`, &form.Lapse)
	e2.toSection("modeling")
	form.Basis, form.Discount = v("field-basis_name"), v("field-discount_rate")
	e2.toSection("mortality")
	e2.js(`document.querySelector("[id='field-mortality.table'] input[type=text]").title`, &form.Table)
	e2.toSection("premiums")
	form.Tax = v("field-expenses.premium_tax")
	e2.toSection("expenses")
	e2.wait(`!!document.querySelector("[data-cost-list='expenses.items']")`)
	form.PerPolicy = e2.itemRate("expenses.items", 0)
	e2.toSection("commissions")
	e2.wait(`!!document.querySelector("[data-cost-list='commissions.items']")`)
	form.Upfront = e2.itemRate("commissions.items", 0)
	if form.Basis != "golden_preneed" || form.Discount != "0.045" || form.Table != "../tables/USA_Mortality/2015_preneed_basic_alb.csv" || form.PerPolicy != "18" || form.Tax != "0.02" ||
		form.Upfront != "0.08" || form.Scalar != "channel" {
		t.Errorf("reopened, the product page shows %+v", form)
	}
	noBad("reopen product")
	e2.reopenSettings("preneed", "lapse_up_10")
	e2.open("/sensitivities/all")
	if card := e2.cardText("lapse_up_10"); !strings.Contains(card, "Lapse › Scale × 1.1 on every product") {
		t.Errorf("reopened, the sensitivity's card: %s", card)
	}
	noBad("reopen sensitivities")
	e2.reopenRunAndOutputs(out, "preneed", "Projects preneed (in-force) from 2026-01-31 for 30 years", "Runs 1 sensitivity.")
	e2.screenshot("golden_8_reopen")
}

// The FDA golden path (SPEC_22): the preneed path's route for the one beta
// product with a product document. New product › Fixed deferred annuity,
// named fda, its file inforce/fda_e2e.csv (UI01_6a): the identity fields
// matched by name; the account value mapped on Crediting rates, the premiums
// paid to date on Premiums (UI02_3c), the cohort on the In-force file page; the count and
// mode left to their defaults, none rejected; the blank
// product's assumptions page (SPEC_38a): its readiness list counts every
// required input until each is entered (the rate's answer, the
// guarantees, the contract terms, the current and renewal rates), its
// zero note the blank mortality table and surrender rates (SPEC_E1b)
// until they are, then a per-policy
// expense and the discount rate; Settings; Check and Run (a CLI run's
// outputs, byte for byte); the outputs and statements; then a second server
// on the same folder opens every page on what the first saved.
func TestGoldenPathFDA(t *testing.T) {
	e := newEnvWith(t, emptyProjection)
	dir := filepath.Dir(e.td)
	run, proj := filepath.Join(e.td, "e2e_run.yaml"), filepath.Join(e.td, "e2e_projection.yaml")
	out := filepath.Join(dir, "out")
	os.WriteFile(run, []byte("projection: e2e_projection.yaml\nnonforfeiture: none\nfinancials: none\nout: "+out+"\n"), 0o644)
	os.Remove(filepath.Join(e.td, "sensitivities.yaml"))
	// The fixture basis of that name would be opened as the new product's:
	// the basis here is entered through the form.
	os.Remove(filepath.Join(e.td, "liability_assumptions_fda.yaml"))
	step := func(name string) {
		t.Helper()
		e.noErrors(name)
		e.screenshot("golden_fda_" + name)
	}

	// 1. New product › Fixed deferred annuity, its file the extract.
	e.newProductWith("fda", "fda", "", []string{"inforce"}, "fda_e2e.csv")
	l := goldenLine(t, proj)
	if l.Product != "fda" || l.Inforce != "inforce/fda_e2e.csv" || l.Layout != "inforce/fda_format.yaml" {
		t.Fatalf("the projection's line: %+v", l)
	}
	step("1_new_product")

	// 2. In-force file: the identity fields matched by name; the account
	// value and the premiums paid to date on Current balances (CB1), the
	// cohort here; the count and mode left to their defaults (1 per record,
	// single), pay years and face not an FDA's.
	e.wait(`!!document.querySelector("#identity-grid [data-first=issue_age]")`)
	g := e.identityGrid()
	if g["id"].Column != "id" || g["sex"].Column != "sex" || g["issue_age"].Column != "issue_age" || g["issue_date"].Column != "issue_date" || g["plan_code"].Column != "plan_code" {
		t.Errorf("the identity grid: %+v", g)
	}
	if used := e.usedRows(); slices.Contains(slices.Collect(maps.Keys(used)), "pay_years") || slices.Contains(slices.Collect(maps.Keys(used)), "face") {
		t.Errorf("an FDA's columns used by input pages: %+v (pay_years and face are not an FDA's)", used)
	}
	e.toSection("balances")
	e.mapIn("account_value", "account_value")
	e.waitMapped("account_value", "account_value")
	// A single premium contract in force has paid its premium (UI02_3c):
	// the file's premium column is its premiums paid to date.
	e.mapIn("premiums_paid", "modal_premium")
	e.waitMapped("premiums_paid", "modal_premium")
	e.toSection("policies/inforce")
	e.mapOther("cohort", "cohort", "")
	if saved, _ := os.ReadFile(filepath.Join(e.td, l.Layout)); regexp.MustCompile(`\n  (policy_count|premium_mode|pay_years):`).Match(saved) {
		t.Errorf("the saved format maps a field left to its default:\n%s", saved)
	}
	lay, err := projection.LoadInforceLayout(filepath.Join(e.td, l.Layout))
	if err != nil {
		t.Fatal(err)
	}
	if missing := lay.MissingNeeds("fda", nil); len(missing) > 0 {
		t.Errorf("the format still lacks %v", missing)
	}
	step("2_inforce")

	// 3. Assumptions: every required input of the blank product, through
	// the form; the banner counts down to none.
	assumptionsPath := filepath.Join(e.td, l.Assumptions)
	e.open("/product/fda/mortality")
	e.wait(`!!document.querySelector("[id='field-mortality.table'] button") && !!document.getElementById("readiness")`)
	if got := e.zeroNote(); got != "This product projects no deaths and no surrenders: the mortality table and surrender rates are blank." {
		t.Errorf("a blank FDA's zero note: %q", got)
	}
	e.noRequiredTags("a blank FDA")
	if n, names := e.stillNeeded(); n != 0 {
		t.Errorf("a blank FDA: %d still needed: %s", n, names)
	}
	// The rate declared each year: its period, 12 months, on Crediting rates.
	e.toSection("crediting")
	e.typeIn("[id='field-account_value.crediting'] [data-part='guarantee_months'] .num input", "12")
	if n, names := e.stillNeeded(); n != 0 {
		t.Errorf("the period entered, %d still needed, want 8: %s", n, names)
	}
	e.typeIn("[id='field-account_value.crediting'] [data-part='floor'] input[type=text]", "0.01")
	// The current (stub) and renewal rates at a flat 3.5%; no new business
	// on the line, so no new business rate (it is the renewal rate).
	e.js(`(() => { for (const i of document.querySelectorAll("[id='field-account_value.crediting'] [data-part='stub'] .num input, [id='field-account_value.crediting'] [data-rate-of='renewal'] .num input")) { i.value = "0.035"; i.dispatchEvent(new Event("input")); i.dispatchEvent(new Event("change")); } return true; })()`, nil)
	e.toSection("modeling")
	e.typeIn("#main input[aria-label='Basis name']", "golden_fda")
	e.typeIn("#main input[aria-label='Discount rate']", "0.045")
	e.toSection("features/surrender")
	e.pasteList("[id='field-account_value.contract.surrender_charge_by_policy_year']", "0.06, 0.05, 0.04, 0.03, 0.02")
	e.typeIn("[id='field-account_value.contract.free_withdrawal'] input[type=text]", "0.1")
	e.pick("[id='field-account_value.contract.free_withdrawal_on_full_surrender']", "Yes")
	e.toSection("charges")
	e.typeIn("[id='field-account_value.contract.policy_fee'] input[type=text]", "0")
	e.typeIn("[id='field-maturity_age'] input[type=text]", "0")
	// The crediting's rates are in already: only the experience inputs
	// (blank: none) are left.
	if n, names := e.stillNeeded(); n != 0 {
		t.Errorf("the contract terms entered: %d still needed: %s", n, names)
	}
	e.toSection("mortality")
	e.chooseTable("[id='field-mortality.table']", filepath.Join(dir, "tables", "USA_Mortality", "2012_iam_period_anb.csv"))
	e.wait(`document.querySelector("[id='field-mortality.table'] input[type=text]").title.endsWith("/tables/USA_Mortality/2012_iam_period_anb.csv")`)
	e.toSection("lapse")
	e.pasteList("[id='field-lapse.rates_by_policy_year']", "0.02, 0.03, 0.04, 0.05, 0.06, 0.15, 0.08")
	if n, names := e.stillNeeded(); n != 0 {
		t.Fatalf("every required input entered, %d still needed: %s", n, names)
	}
	if got := e.zeroNote(); got != "" {
		t.Errorf("a table and surrender rates entered, the zero note says %q", got)
	}
	e.toSection("expenses")
	e.wait(`!!document.querySelector("[data-add-item='expenses.items']")`)
	e.addCostItem("expenses.items", "Maintenance per policy", map[string]string{"charged_on": "per_policy", "rate": "75"})
	var saved bool
	e.js(saveClick, &saved)
	if !saved {
		var text string
		e.js(`document.getElementById("banners").textContent`, &text)
		t.Fatalf("the assumptions did not save: %s", text)
	}
	raw, _ := os.ReadFile(assumptionsPath)
	for _, want := range []string{"basis_name: golden_fda", "discount_rate: 0.045", "table: ../tables/USA_Mortality/2012_iam_period_anb.csv",
		"rates_by_policy_year: [0.02, 0.03, 0.04, 0.05, 0.06, 0.15, 0.08]", "stub: {rate: 0.035}", "renewal: {rate: 0.035}", "guarantee_months: 12", "floor: 0.01",
		"surrender_charge_by_policy_year: [0.06, 0.05, 0.04, 0.03, 0.02]", "free_withdrawal: 0.1", `free_withdrawal_on_full_surrender: "true"`, "policy_fee: 0",
		"maturity_age: 0"} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("the saved assumptions lack %q:\n%s", want, raw)
		}
	}
	if b, err := loadBasis(assumptionsPath); err != nil {
		t.Errorf("the saved assumptions do not load: %v", err)
	} else if x := costRate(t, b.ExpenseItems, "Maintenance per policy"); x != 75 {
		t.Errorf("the saved maintenance expense %v, want 75", x)
	}
	var again struct {
		YAML   string   `json:"yaml"`
		Errors []string `json:"errors"`
	}
	e.js(`(async () => {
		const t = new URLSearchParams(location.search).get("t"), h = { "X-Token": t, "Content-Type": "application/json" };
		const path = `+jsString(assumptionsPath)+`;
		const doc = await (await fetch("/api/doc?" + new URLSearchParams({ kind: "liability", path, product: "fda" }), { headers: h })).json();
		return await (await fetch("/api/doc/preview", { method: "POST", headers: h, body: JSON.stringify({ kind: "liability", path, product: "fda", values: doc.values }) })).json();
	})()`, &again)
	if len(again.Errors) > 0 || again.YAML != string(raw) {
		t.Errorf("emitted again, the assumptions differ (%v): %s", again.Errors, firstDiff(raw, []byte(again.YAML)))
	}
	step("3_assumptions")

	// 4. The projection page.
	e.goldenSettings(run, proj, "fda")
	step("4_settings")

	// 5. Check and run.
	e.goldenRun(run, out, "fda", "20", "Projects fda (in-force) from 2026-01-31 for 30 years")
	step("5_run")

	// 6. Outputs.
	e.goldenOutputs(out, "fda")
	step("6_outputs")

	// 7. Reopen.
	e2 := newEnvOn(t, dir)
	e2.open("/liabilities/products")
	e2.wait(`!!document.querySelector("[data-line='fda'] .meta") && document.querySelector("[data-line='fda'] .meta").textContent !== ""`)
	var feats string
	e2.js(`document.querySelector("[data-line='fda']").textContent`, &feats)
	if strings.Contains(feats, "incomplete") || strings.Contains(feats, "No mortality") {
		t.Errorf("reopened, the fda card says %q", feats)
	}
	e2.noBad("reopen products")
	e2.open("/liabilities/inforce")
	e2.wait(`!!document.querySelector('.card.ifile[data-file="fda_e2e.csv"] [data-records]')`)
	var records string
	e2.js(`document.querySelector('.card.ifile[data-file="fda_e2e.csv"] [data-records]').textContent`, &records)
	if records != "20" {
		t.Errorf("reopened, the in-force card reads %q records", records)
	}
	e2.noBad("reopen in-force files")
	e2.open("/liabilities/formats")
	e2.wait(`!!document.querySelector('.card.fmtcard[data-path$="/fda_format.yaml"]')`)
	var users []string
	e2.js(`[...document.querySelectorAll('.card.fmtcard[data-path$="/fda_format.yaml"] .user a')].map(a => a.textContent)`, &users)
	if !slices.Equal(users, []string{"fda"}) {
		t.Errorf("reopened, the format is used by %v", users)
	}
	e2.noBad("reopen formats")
	e2.reopenInforceFile("fda", "20 policies from fda_e2e.csv")
	e2.noBad("reopen in-force file")
	// Each section's inputs, read on its page.
	var form struct{ Basis, Discount, Table, Lapse, Charge, PerPolicy, Rates string }
	v := func(id string) string {
		var x string
		e2.js(`(() => { const i = document.querySelector("[id='`+id+`'] input[type=text]"); return i ? i.value : "missing"; })()`, &x)
		return x
	}
	e2.open("/product/fda/crediting")
	e2.wait(`!!document.querySelector("[id='field-account_value.crediting'] [data-part='stub'] .num input, [id='field-account_value.crediting'] [data-rate-of='renewal'] .num input")`)
	e2.js(`[...document.querySelectorAll("[id='field-account_value.crediting'] [data-part='stub'] .num input, [id='field-account_value.crediting'] [data-rate-of='renewal'] .num input")].map(i => i.value).join(",")`, &form.Rates)
	e2.toSection("modeling")
	form.Basis, form.Discount = v("field-basis_name"), v("field-discount_rate")
	e2.toSection("mortality")
	e2.js(`document.querySelector("[id='field-mortality.table'] input[type=text]").title`, &form.Table)
	e2.toSection("lapse")
	form.Lapse = e2.listOf("[id='field-lapse.rates_by_policy_year']")
	e2.toSection("features/surrender")
	form.Charge = e2.listOf("[id='field-account_value.contract.surrender_charge_by_policy_year']")
	e2.toSection("expenses")
	e2.wait(`!!document.querySelector("[data-cost-list='expenses.items']")`)
	form.PerPolicy = e2.itemRate("expenses.items", 0)
	if form.Basis != "golden_fda" || form.Discount != "0.045" || form.Table != "../tables/USA_Mortality/2012_iam_period_anb.csv" || form.PerPolicy != "75" ||
		form.Rates != "0.035,0.035" || !strings.HasPrefix(form.Lapse, "0.02, 0.03, 0.04") || !strings.HasPrefix(form.Charge, "0.06, 0.05") {
		t.Errorf("reopened, the product page shows %+v", form)
	}
	e2.noBad("reopen product")
	e2.reopenSettings("fda")
	e2.reopenRunAndOutputs(out, "fda", "Projects fda (in-force) from 2026-01-31 for 30 years")
	e2.screenshot("golden_fda_7_reopen")
}

// stillNeeded saves the product page and reads what its readiness list
// ("Before this product can run") names as an input to enter: the count,
// and the inputs' names joined by |. Nothing is required (UI02_2a), so
// every caller wants 0. The Required tags and the Still needed banner are
// gone (SPEC_E1b).
func (e *env) stillNeeded() (int, string) {
	e.t.Helper()
	e.save()
	var names []string
	e.js(`(async () => { await new Promise(r => setTimeout(r, 200));
		return [...document.querySelectorAll("#readiness [data-item='error']")].map(li => li.textContent)
			.filter(t => /: (enter a value|choose a table file)$/.test(t)).map(t => t.replace(/: (enter a value|choose a table file)$/, "")); })()`, &names)
	return len(names), strings.Join(names, "|")
}

// goldenSettings fills in the projection's page, opened from its name on
// Home, as both golden paths do: the valuation date, 30 projection years,
// a fixed earned rate (which adds the statements file) and the one line
// ticked; then checks the run file and projection it saved. The page has
// no Reserves row: the reserve method is set on each product
// (reserve_method).
func (e *env) goldenSettings(run, proj, line string) {
	t := e.t
	t.Helper()
	e.open("/home")
	e.wait(`!!document.querySelector("[data-projection='e2e_run'] a.hname")`)
	e.clickSel("[data-projection='e2e_run'] a.hname")
	e.wait(`location.hash === "#/projection/e2e_run" && !!document.getElementById("proj-readback")`)
	e.projGo("dates")
	e.typeIn("#main input[aria-label='Valuation date']", "2026-01-31")
	e.typeIn("#main input[aria-label='Projection horizon']", "30")
	e.projGo("statements")
	e.wait(`!!document.getElementById("statement-settings")`)
	var reservesRow bool
	e.js(`!!document.querySelector("#field-reserves, select[aria-label='Reserves']") || [...document.querySelectorAll("#main .label")].some(l => l.textContent.trim().startsWith("Reserves"))`, &reservesRow)
	if reservesRow {
		t.Error("the projection page has a Reserves row")
	}
	e.projGo("assets")
	e.clickSel(`[data-income="nier"]`)
	e.wait(`!!document.querySelector("#field-nier input")`)
	// Everything in the model runs the one line (ST3b: no tick box under
	// Everything; a tick list under Custom…).
	e.projGo("liabilities")
	e.wait(runsLine(line))
	e.js(`(() => { const b = document.querySelector("input[aria-label='Include `+line+`']"); if (b && !b.checked) b.click(); return true; })()`, nil)
	var saved bool
	e.js(saveClick, &saved)
	if !saved {
		t.Fatal("the projection page did not save")
	}
	rf, err := runner.LoadRunFile(run)
	if err != nil {
		t.Fatal(err)
	}
	if rf.Reserves != nil || rf.Financials != "financials.yaml" || (len(rf.Lines) > 0 && !slices.Equal(rf.Lines, []string{line})) {
		t.Errorf("the run file after the projection page: reserves %v, financials %q, lines %v", rf.Reserves, rf.Financials, rf.Lines)
	}
	// The dates are the projection's own, in its own file (PJ1a), not the
	// model's (proj).
	p, _ := os.ReadFile(ownProjectionFile(run))
	if !regexp.MustCompile(`(?m)^horizon_years: 30$`).Match(p) || !regexp.MustCompile(`(?m)^valuation_date: "?2026-01-31"?$`).Match(p) {
		t.Errorf("the projection's own file after the projection page:\n%s", p)
	}
}

// goldenRun is Run on the projection page as both golden paths do it: the
// read-back holds each of readback, the policy summary on (Advanced, the
// Output section), Check and Run in the strip, followed in the run panel;
// the outputs are a CLI run's byte for byte, and the line read its
// records with none rejected.
func (e *env) goldenRun(run, out, line, records string, readback ...string) {
	t := e.t
	t.Helper()
	e.open("/projection")
	e.waitReadback(readback)
	e.js(`document.querySelector("#advSwitch input").click()`, nil)
	e.projGo("output")
	e.wait(`!!document.querySelector("#output-card [id='field-policy_summary']")`)
	e.js(`(() => { const b = document.querySelector("[id='field-policy_summary'] input[type=checkbox]"); if (!b.checked) b.click(); return true; })()`, nil)
	e.projGo("summary")
	e.checkRun()
	e.pressRun()
	e.js(`document.querySelector("#advSwitch input").click()`, nil)
	if rf, err := runner.LoadRunFile(run); err != nil || !rf.PolicySummary {
		t.Errorf("the run file's policy_summary after Run: %v (%v)", rf.PolicySummary, err)
	}
	pageOut, n := e.sameAsCLI(run)
	if pageOut != out || n < 10 {
		t.Errorf("the run wrote %d files to %s, want 10 or more to %s", n, pageOut, out)
	}
	report, _ := os.ReadFile(filepath.Join(out, line, "load_report.csv"))
	if !strings.Contains(string(report), "records,read,"+strings.ReplaceAll(records, ",", "")+"\n") || !strings.Contains(string(report), "records,rejected,0\n") {
		t.Errorf("load_report.csv:\n%s", report)
	}
	if b, err := os.ReadFile(filepath.Join(out, line, "rejected_records.csv")); err == nil && len(b) > 0 {
		t.Errorf("rejected_records.csv:\n%s", b)
	}
}

// goldenOutputs opens the outputs from the run panel's Open results: the files list holds
// the statements, the line's policy summary and the extra files named;
// the policy summary opens; the statements' totals are numbers.
func (e *env) goldenOutputs(out, line string, extra ...string) {
	t := e.t
	t.Helper()
	e.clickSel("#runpanel-results")
	e.wait(`location.hash === "#/outputs/run/" + encodeURIComponent(` + jsString(out) + `) && !!document.querySelector(".outgroup")`)
	var listed []string
	e.js(`[...document.querySelectorAll("#main a")].map(a => a.firstChild.textContent)`, &listed)
	summary := line + "/policy_summary.csv"
	for _, f := range append([]string{"Financial statements (Excel)", "income_statement_annual.csv", "balance_sheet_annual.csv", summary}, extra...) {
		if !slices.Contains(listed, f) {
			t.Errorf("the outputs list lacks %s: %v", f, listed)
		}
	}
	e.js(`[...document.querySelectorAll("#main a")].find(a => a.firstChild.textContent === `+jsString(summary)+`).click()`, nil)
	e.wait(`[...document.querySelectorAll("#main .card h2")].some(h => h.textContent === ` + jsString(summary) + ` && h.closest(".card").querySelectorAll("table tr").length > 10)`)
	statementTotals(t, filepath.Join(out, "income_statement_annual.csv"))
	statementTotals(t, filepath.Join(out, "balance_sheet_annual.csv"))
}

// noBad fails on a refusing or unfinished banner, or a page error.
func (e *env) noBad(where string) {
	e.t.Helper()
	var bad string
	e.js(`[...document.querySelectorAll(".banner.bad, .banner.finish, #readiness [data-item=error]")].map(b => b.textContent).join(" / ")`, &bad)
	if bad != "" {
		e.t.Errorf("%s: %s", where, bad)
	}
	e.noErrors(where)
}

// reopenSettings checks, on a reopened server, that the projection page
// shows what goldenSettings saved, with the sensitivities named ticked.
func (e *env) reopenSettings(line string, sens ...string) {
	t := e.t
	t.Helper()
	e.projectionSection("e2e_run", "liabilities")
	e.wait(runsLine(line))
	var lineShown bool
	e.js(runsLine(line), &lineShown)
	e.projGo("sensitivities")
	for _, s := range sens {
		e.wait(`!!document.querySelector("input[aria-label='` + s + `']")`)
		var on bool
		e.js(`document.querySelector("input[aria-label='`+s+`']").checked`, &on)
		if !on {
			t.Errorf("reopened, the projection page has %s unticked", s)
		}
	}
	var set struct {
		Date, Horizon string
		Line, Fin     bool
	}
	e.projGo("assets")
	e.wait(`!!document.querySelector("#field-investment_income input:checked")`)
	e.js(`[...document.querySelectorAll("#field-investment_income .seg label")].some(b => b.textContent === "A fixed rate" && b.control.checked)`, &set.Fin)
	e.projGo("dates")
	e.js(`document.querySelector("#main input[aria-label='Valuation date']").value`, &set.Date)
	e.js(`document.querySelector("#main input[aria-label='Projection horizon']").value`, &set.Horizon)
	set.Line = lineShown
	if set.Date != "2026-01-31" || set.Horizon != "30" || !set.Line || !set.Fin {
		t.Errorf("reopened, the projection page shows %+v", set)
	}
	e.noBad("reopen settings")
}

// waitReadback waits for the projection page's read-back to hold each of
// parts.
func (e *env) waitReadback(parts []string) {
	e.t.Helper()
	for _, s := range parts {
		e.wait(`!!document.getElementById("proj-readback") && document.getElementById("proj-readback").textContent.includes(` + jsString(s) + `)`)
	}
}

// reopenRunAndOutputs checks, on a reopened server, the projection page's
// read-back and that Latest run is the golden path's run.
func (e *env) reopenRunAndOutputs(out, line string, readback ...string) {
	t := e.t
	t.Helper()
	e.open("/projection")
	e.waitReadback(readback)
	e.noBad("reopen run")
	e.open("/outputs/latest")
	e.wait(`!!document.querySelector(".outgroup")`)
	var text string
	e.js(`document.getElementById("main").textContent`, &text)
	if !strings.Contains(text, out) || !strings.Contains(text, line+"/policy_summary.csv") {
		t.Errorf("reopened, Latest run: %.300s", text)
	}
	e.noBad("reopen outputs")
}

// goldenLine is the projection's one line.
type goldenLineForm struct {
	Name, Product, Inforce, Assumptions string
	Layout                              string `yaml:"inforce_layout"`
}

func goldenLine(t *testing.T, proj string) goldenLineForm {
	t.Helper()
	raw, _ := os.ReadFile(proj)
	var p struct {
		Lines []goldenLineForm `yaml:"lines_of_business"`
	}
	if err := yaml.Unmarshal(raw, &p); err != nil || len(p.Lines) != 1 {
		t.Fatalf("the projection (%v):\n%s", err, raw)
	}
	return p.Lines[0]
}

// statementTotals fails unless the ALL rows of a statement CSV are there
// and every cell of them is a finite number.
func statementTotals(t *testing.T, path string) {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	recs, err := csv.NewReader(f).ReadAll()
	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	n := 0
	for _, r := range recs[1:] {
		if r[0] != projection.TotalLabel {
			continue
		}
		n++
		for i, c := range r[2:] {
			if strings.Count(c, "-") == 2 { // a date column
				continue
			}
			v, err := strconv.ParseFloat(c, 64)
			if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
				t.Errorf("%s: the totals row %v has %q in %s", filepath.Base(path), r[:2], c, recs[0][i+2])
			}
		}
	}
	if n == 0 {
		t.Errorf("%s has no totals rows", filepath.Base(path))
	}
}
