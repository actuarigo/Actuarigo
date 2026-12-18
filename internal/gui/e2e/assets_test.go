//go:build e2e

package e2e

import (
	"bytes"
	"encoding/csv"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assets"
)

// useFinancials points the run at another financials file of testdata/.
func (e *env) useFinancials(name string) {
	e.t.Helper()
	run := filepath.Join(e.td, "e2e_run.yaml")
	raw, _ := os.ReadFile(run)
	os.WriteFile(run, bytes.Replace(raw, []byte("financials: financials.yaml"), []byte("financials: "+name), 1), 0o644)
}

// formSections are the headings of the form's sections on the page.
const formSections = `new Promise(r => setTimeout(() => r([...document.querySelectorAll(".form section.card h2")].map((x) => x.textContent).join("|")), 800))`

// almProjection is a model of two tagged lines on the asset test curve,
// each on present value reserves (reserve_method),
// with one portfolio, treaty_b (the testdata bonds through the legacy
// holdings format), for the Assets pages' tests.
const almProjection = `valuation_date: 2026-01-31
horizon_years: 10
time_step: monthly
scenarios:
  interest: assets/interest_scenarios.yaml
  run: 1
lines_of_business:
  - {name: preneed, product: preneed, tags: [treaty_a], inforce: modelpoints.csv, inforce_layout: inforce/actuarigo_standard.yaml, reserve_method: pv_cash_flows, assumptions: liability_assumptions.yaml}
  - {name: term, product: term, tags: [treaty_b], inforce: modelpoints_term.csv, inforce_layout: inforce/actuarigo_standard.yaml, reserve_method: pv_cash_flows, assumptions: liability_assumptions_term.yaml}
asset_portfolios:
  - name: treaty_b
    tags: [treaty_b]
    assumptions: assets/treaty_b_assumptions.yaml
    classes:
      - {name: treaty_b, file: assets/asset_inforce.csv, layout: builtin:legacy_holdings, assumptions: assets/treaty_b_class.yaml}
`

// newALMEnv is a server on almProjection, its run with no sensitivities
// and rejected rows left out (reject_rows).
func newALMEnv(t *testing.T) *env {
	t.Helper()
	e := newEnvWith(t, almProjection)
	os.WriteFile(filepath.Join(e.td, "assets", "treaty_b_assumptions.yaml"), []byte("format_version: 3\n\nratings: {scheme: letters}\ndefaults:\n  method: par_decrement\n"), 0o644)
	os.WriteFile(filepath.Join(e.td, "assets", "treaty_b_class.yaml"), []byte("format_version: 3\n\ninvestment_expense: 0.0010\ndefaults:\n  rate: 0.0010\n"), 0o644)
	run := filepath.Join(e.td, "e2e_run.yaml")
	raw, _ := os.ReadFile(run)
	raw = bytes.Replace(raw, []byte("sensitivities: sensitivities.yaml\n"), []byte("reject_rows: true\n"), 1)
	os.WriteFile(run, raw, 0o644)
	return e
}

// pickPath chooses a file in the open file browser by typing its path.
func (e *env) pickPath(path string) {
	e.t.Helper()
	e.wait(`!!document.querySelector('dialog input[aria-label="Go to a folder or file"]') && !!document.querySelector("dialog .browser .entry")`)
	// The browser's first listing may land after the typed path's: go
	// again until the file is picked.
	var ok bool
	e.js(`(async () => {
		const sel = 'dialog .browser .entry.sel[data-name=`+jsString(filepath.Base(path))+`]';
		for (let i = 0; i < 20; i++) {
			const box = document.querySelector('dialog input[aria-label="Go to a folder or file"]');
			box.value = `+jsString(path)+`;
			[...document.querySelectorAll("dialog button")].find((b) => b.textContent === "Go").click();
			await new Promise((r) => setTimeout(r, 300));
			if (document.querySelector(sel)) { document.querySelector("dialog .dfoot .primary").click(); return true; }
		}
		return false; })()`, &ok)
	if !ok {
		e.t.Fatalf("could not pick %s", path)
	}
}

// dialogNext clicks the open dialog's primary button once it shows text.
func (e *env) dialogNext(text string) {
	e.t.Helper()
	e.wait(`!!document.querySelector("dialog") && document.querySelector("dialog").textContent.includes(` + jsString(text) + `)`)
	e.js(`document.querySelector("dialog .dfoot .primary").click()`, nil)
}

// A review, end to end on a fresh portfolio: New portfolio; a
// bond holdings file through a new format (the wizard, back to the
// portfolio's files); external holdings through a saved format and their
// cash flows through a new one, the cross-file check saying what does not
// agree; the default rate by rating on the portfolio page; a fixed
// allocation strategy with a universe and its weights; on Settings, the
// investment income on the portfolios, a portfolio unticked by tag, the
// strategy chosen; the run; the portfolio in asset_holdings_eoy.csv.
func TestAssetsOwnerReview(t *testing.T) {
	e := newALMEnv(t)
	vendor := filepath.Join(e.td, "assets", "vendor_like")
	os.MkdirAll(filepath.Join(e.td, "formats", "assets"), 0o755)
	os.WriteFile(filepath.Join(e.td, "formats", "assets", "pools.yaml"), []byte("name: Pools\nrecord: external_holdings\nfile: {type: delimited, delimiter: \",\", header: true}\nfields:\n  asset_id: {column: CUSIP}\n  par: {column: Par}\n  book_value: {column: Book Value}\n  market_value: {column: Market Value}\n"), 0o644)

	// 1. New portfolio: listed at once, its page opened at its classes
	// with New asset class (AC4: the portfolio page holds no files; its
	// files are its classes', and Assets › Holdings files').
	e.open("/assets/portfolios")
	e.wait(`!!document.getElementById("new-portfolio") && !!document.querySelector('.pcard[data-portfolio="treaty_b"]')`)
	e.clickSel("#new-portfolio")
	e.wait(`!!document.getElementById("portfolio-name")`)
	e.typeIn("#portfolio-name", "treaty_a")
	e.typeIn(`dialog input[aria-label="Tags"]`, "treaty_a")
	e.dialogNext("Assumptions")
	e.wait(`location.hash.startsWith("#/portfolio/treaty_a") && !!document.getElementById("portfolio-classes") && document.querySelectorAll('dialog .kind-opt[data-kind]').length === 7`)
	var chosen string
	e.js(`document.querySelector('dialog select[aria-label="Portfolio"]').value`, &chosen)
	if chosen != "treaty_a" {
		t.Errorf("New asset class from the new portfolio chose %q", chosen)
	}
	e.screenshot("assets_new_portfolio")
	e.js(`[...document.querySelectorAll("dialog .dfoot button")].find((b) => b.textContent === "Cancel").click()`, nil)

	// 2. A bond holdings file through a new format, on Holdings files.
	e.open("/assets/holdings?portfolio=treaty_a")
	e.wait(`!!document.querySelector('[data-add="treaty_a"][data-add-record="bond_holdings"]')`)
	e.clickSel(`[data-add="treaty_a"][data-add-record="bond_holdings"]`)
	e.pickPath(filepath.Join(vendor, "bonds_sp.csv"))
	e.wait(`!!document.getElementById("add-format")`)
	e.js(`(() => { const s = document.getElementById("add-format"); s.value = "new"; s.dispatchEvent(new Event("change")); return true; })()`, nil)
	e.dialogNext("Its format")
	e.wait(`location.hash.startsWith("#/assets/formats/new?record=bond_holdings") && !!document.getElementById("w-delim")`)
	// What the file holds was asked once, by the Add button: the wizard
	// shows it as text, and names the format after the file.
	var asked struct {
		Radios int    `json:"radios"`
		Fixed  bool   `json:"fixed"`
		Name   string `json:"name"`
	}
	e.js(`(() => ({ radios: document.querySelectorAll('#step-2 input[type=radio]').length, fixed: !!document.querySelector('#step-2 [data-record-fixed="bond_holdings"]'),
		name: document.getElementById("w-name") ? document.getElementById("w-name").value : "" }))()`, &asked)
	if asked.Radios != 0 || !asked.Fixed || asked.Name != "bonds sp" {
		t.Errorf("the wizard from Holdings: %+v", asked)
	}
	e.js(`(async () => { `+wizJS+`
		while (q("#step-3 .tag.suggested")) await click("#step-3 .tag.suggested");
		await choose('[data-scale="spread"]', "0.0001");
		await click('[data-attr="Issuer Type"]');
		await type("#w-name", "Custodian bonds");
		await settled();
		await until(() => !q("#w-save").disabled, "save");
		await click("#w-save");
		return true; })()`, nil)
	e.wait(`location.hash === "#/assets/holdings?portfolio=treaty_a" && !!document.querySelector('#holdings-treaty_a [data-record="bond_holdings"]')`)
	if l, err := assets.LoadLayout(filepath.Join(e.td, "formats", "assets", "custodian_bonds.yaml")); err != nil || l.Catalog().Record != assets.RecordBondHoldings {
		t.Errorf("the saved layout: %v", err)
	}

	// 3. External holdings through the saved format, then their cash
	// flows through a new one; the check names the orphan.
	e.clickSel(`[data-add="treaty_a"][data-add-record="external_holdings"]`)
	e.pickPath(filepath.Join(vendor, "external_holdings.csv"))
	var first string
	e.wait(`!!document.getElementById("add-format")`)
	e.js(`document.getElementById("add-format").value`, &first)
	if !strings.HasSuffix(first, "pools.yaml") {
		t.Errorf("the saved format offered first is %q", first)
	}
	e.dialogNext("Its format")
	e.wait(`!!document.querySelector('#holdings-treaty_a [data-record="external_holdings"]')`)
	// A bond principal schedule file is offered among the holdings files (AM1a).
	var sched bool
	e.js(`!!document.querySelector('[data-add="treaty_a"][data-add-record="bond_principal_schedule"]')`, &sched)
	if !sched {
		t.Error("the portfolio does not offer a bond principal schedule file")
	}
	e.clickSel(`[data-add="treaty_a"][data-add-record="external_cashflows"]`)
	e.pickPath(filepath.Join(vendor, "cashflows_long.csv"))
	e.wait(`!!document.getElementById("add-format")`)
	e.js(`(() => { const s = document.getElementById("add-format"); s.value = "new"; s.dispatchEvent(new Event("change")); return true; })()`, nil)
	e.dialogNext("Its format")
	e.wait(`location.hash.startsWith("#/assets/formats/new?record=external_cashflows") && !!document.getElementById("w-split")`)
	e.js(`(async () => { `+wizJS+`
		while (q("#step-3 .tag.suggested")) await click("#step-3 .tag.suggested");
		while (q("[data-flip]")) await click("[data-flip]");
		await type("#w-name", "Vendor cash flows");
		await settled();
		await until(() => !q("#w-save").disabled, "save");
		await click("#w-save");
		return true; })()`, nil)
	e.wait(`!!document.querySelector('#holdings-treaty_a [data-record="external_cashflows"]') && !!document.querySelector("#holdings-treaty_a .problems")`)
	var problems string
	e.js(`document.querySelector("#holdings-treaty_a .problems").textContent`, &problems)
	if !strings.Contains(problems, "1 cash flow assets have no holding") {
		t.Errorf("cross-file problems: %s", problems)
	}
	e.clickSel(`#holdings-treaty_a .problems button`)
	e.js(`document.querySelector("#holdings-treaty_a .problems .ids").textContent`, &problems)
	if problems != "XTRA1" {
		t.Errorf("the orphan's ID: %q", problems)
	}
	e.screenshot("assets_holdings_files")

	// 4. The default rate by rating, in a class's assumptions file (AC1:
	// the class pages are AC2a's; the file opens on its own here).
	classFile := filepath.Join(e.td, "assets", "treaty_a_class.yaml")
	os.WriteFile(classFile, []byte("format_version: 3\n\ndefaults:\n  rate: 0.0010\n"), 0o644)
	e.open("/doc/asset_class/" + enc(classFile))
	e.wait(`!!document.querySelector('[id="field-defaults.rate"] .vary-by')`)
	e.js(tickDim+`('[id="field-defaults.rate"]', "rating")`, nil)
	e.js(`(async () => { `+wizJS+`
		await type('[id="field-defaults.rate"] table.rules input[aria-label="Rating"]', "AAA");
		const nums = document.querySelectorAll('[id="field-defaults.rate"] table.rules input[aria-label="Default rate"]');
		nums[0].value = "0.0001"; nums[0].dispatchEvent(new Event("input")); nums[0].dispatchEvent(new Event("change"));
		nums[1].value = "0.002"; nums[1].dispatchEvent(new Event("input")); nums[1].dispatchEvent(new Event("change"));
		await sleep(100);
		return true; })()`, nil)
	var saved bool
	e.js(saveClick, &saved)
	if !saved {
		t.Fatal("the portfolio's assumptions were not saved")
	}
	text, _ := os.ReadFile(classFile)
	if !strings.Contains(string(text), "rating: AAA") || !strings.Contains(string(text), "0.002") {
		t.Errorf("default rate by rating:\n%s", text)
	}

	// 5. A invest-new-money strategy, its universe and its weights.
	uni := filepath.Join(e.td, "universe_core.csv")
	os.WriteFile(uni, []byte("name,term_years,frequency,rating,spread\nust_5y,5,2,AAA,0.002\ncorp_a_10y,10,2,A,0.012\n"), 0o644)
	e.open("/assets/strategies")
	e.wait(`!!document.getElementById("new-strategy")`)
	e.clickSel("#new-strategy")
	e.wait(`!!document.getElementById("strategy-name")`)
	e.typeIn("#strategy-name", "core")
	e.dialogNext("Kind")
	e.wait(`location.hash === "#/strategy/core" && !!document.getElementById("universe-choose")`)
	e.clickSel("#advanced-toggle")
	e.clickSel("#universe-choose")
	e.pickPath(uni)
	var ok bool
	e.js(saveClick, &ok)
	e.wait(`!!document.querySelector('#buys-table tr[data-row="ust_5y"] input')`)
	e.js(`(async () => { `+wizJS+`
		await type('#buys-table input[aria-label="Share of ust_5y"]', "0.4");
		await type('#buys-table input[aria-label="Share of corp_a_10y"]', "0.6");
		return true; })()`, nil)
	var total string
	e.js(`document.getElementById("weights-total").textContent`, &total)
	if total != "Shares add up to 100%" {
		t.Errorf("total %q", total)
	}
	e.js(saveClick, &ok)
	if !ok {
		t.Fatal("the strategy was not saved")
	}
	st, _ := os.ReadFile(filepath.Join(e.td, "strategies", "core.yaml"))
	if !strings.Contains(string(st), "ust_5y: 0.4") || !strings.Contains(string(st), "file: ../universe_core.csv") {
		t.Errorf("strategy:\n%s", st)
	}
	e.screenshot("assets_strategy")

	// 6. The projection page: Portfolio, treaty_b unticked by its tag, the
	// strategy.
	e.open("/projection?s=assets")
	e.wait(`!!document.querySelector('[data-income="asset_portfolio"]')`)
	e.clickSel(`[data-income="asset_portfolio"]`)
	e.wait(`!!document.querySelector('#portfolio-tags [data-tag="treaty_b"]') && !!document.getElementById("strategy-select")`)
	e.clickSel(`#portfolio-tags [data-tag="treaty_b"]`)
	e.pick(`[id="field-opening_assets.scale_to"]`, "To reserves plus surplus")
	e.js(`(() => { const s = document.getElementById("strategy-select"); s.value = "core"; s.dispatchEvent(new Event("change")); return true; })()`, nil)
	e.screenshot("settings_includes")
	e.js(saveClick, &ok)
	run, _ := os.ReadFile(filepath.Join(e.td, "e2e_run.yaml"))
	if !strings.Contains(string(run), "portfolios: [treaty_a]") && !strings.Contains(string(run), "portfolios:\n  - treaty_a") || !strings.Contains(string(run), "strategy: core") {
		t.Errorf("run file:\n%s", run)
	}
	fin, _ := os.ReadFile(filepath.Join(e.td, "financials.yaml"))
	if !strings.Contains(string(fin), "investment_income: asset_portfolio") || strings.Contains(string(fin), "nier:") {
		t.Errorf("financials:\n%s", fin)
	}

	// 7, 8. The run; the portfolio in the year-end holdings.
	out := filepath.Join(filepath.Dir(e.td), "out")
	e.runFromPage(out)
	f, err := os.Open(filepath.Join(out, "asset_holdings_eoy.csv"))
	if err != nil {
		t.Fatal(err)
	}
	rows, _ := csv.NewReader(f).ReadAll()
	f.Close()
	col := slices.Index(rows[0], "portfolio")
	var held []string
	for _, r := range rows[1:] {
		if col >= 0 && !slices.Contains(held, r[col]) {
			held = append(held, r[col])
		}
	}
	if col < 0 || !slices.Contains(held, "treaty_a") || slices.Contains(held, "treaty_b") {
		t.Errorf("asset_holdings_eoy.csv portfolios %v (header %v)", held, rows[0])
	}
	e.noErrors("assets review")
}

// Removal and the rest of that review: a cash flows file removed
// (it stays on disk) and
// a portfolio removed (gone from the projection page); Duplicate with extend; a
// strategy sensitivity and an every-portfolio × 1.5 default rate
// sensitivity, run.
func TestAssetsRemoval(t *testing.T) {
	e := newALMEnv(t)
	model := filepath.Join(e.td, "e2e_projection.yaml")
	raw, _ := os.ReadFile(model)
	os.WriteFile(model, bytes.Replace(raw, []byte("asset_portfolios:"), []byte(`asset_portfolios:
  - name: ext
    assumptions: assets/treaty_b_assumptions.yaml
    classes:
      - name: ext
        type: external
        file: assets/asset_inforce_external.csv
        layout: builtin:legacy_holdings
        assumptions: assets/treaty_b_class.yaml
        cashflows:
          - {file: assets/external_cashflows.csv, layout: builtin:legacy_external_cashflows}`), 1), 0o644)
	os.WriteFile(filepath.Join(e.td, "sens_assets.yaml"), []byte("format_version: 2\n\nsensitivities: []\n"), 0o644)
	run := filepath.Join(e.td, "e2e_run.yaml")
	raw, _ = os.ReadFile(run)
	os.WriteFile(run, append(raw, []byte("sensitivities: sens_assets.yaml\n")...), 0o644)

	os.WriteFile(filepath.Join(e.td, "fin_alm.yaml"), []byte("format_version: 3\n\ninvestment_income: asset_portfolio\nopening_assets: {scale_to: liabilities_plus_surplus}\ninitial_surplus: 100000\n"), 0o644)
	e.useFinancials("fin_alm.yaml")

	// The cash flows file out of ext: kept on disk.
	flows := filepath.Join(e.td, "assets", "external_cashflows.csv")
	e.open("/assets/holdings")
	e.wait(`!!document.querySelector('#holdings-ext [data-role="cashflows"] [data-remove-file]')`)
	e.clickSel(`#holdings-ext [data-role="cashflows"] [data-remove-file]`)
	if text := e.dialogText(); !strings.Contains(text, "stays on disk") {
		t.Errorf("dialog: %s", text)
	}
	e.js(`document.querySelector("dialog .dfoot .primary").click()`, nil)
	e.wait(`!document.querySelector('#holdings-ext [data-role="cashflows"]')`)
	if _, err := os.Stat(flows); err != nil {
		t.Error("the cash flows file was deleted")
	}

	// ext removed: gone from the projection page.
	e.open("/assets/portfolios")
	e.wait(`!!document.querySelector('[data-remove="ext"]')`)
	e.clickSel(`[data-remove="ext"]`)
	if text := e.dialogText(); !strings.Contains(text, "never deleted") {
		t.Errorf("dialog: %s", text)
	}
	e.js(`document.querySelector("dialog .dfoot .primary").click()`, nil)
	e.wait(`!document.querySelector('.pcard[data-portfolio="ext"]')`)
	e.open("/projection?s=assets")
	e.wait(`!!document.querySelector('input:checked + [data-income="asset_portfolio"]') && !!document.querySelector('#field-portfolios [data-portfolio="treaty_b"]')`)
	var gone bool
	e.js(`!document.querySelector('#field-portfolios [data-portfolio="ext"]')`, &gone)
	if !gone {
		t.Error("ext is on the projection page")
	}

	// Duplicate with extend: based on treaty_b.
	e.open("/assets/portfolios")
	e.wait(`!!document.querySelector('[data-duplicate="treaty_b"]')`)
	e.clickSel(`[data-duplicate="treaty_b"]`)
	e.wait(`!!document.getElementById("portfolio-name")`)
	e.typeIn("#portfolio-name", "treaty_b2")
	e.js(`(() => { const s = document.querySelector('dialog select[aria-label="Assumptions"]'); s.value = "extend"; s.dispatchEvent(new Event("change")); return true; })()`, nil)
	e.dialogNext("not copied")
	e.wait(`!!document.querySelector('.pcard[data-portfolio="treaty_b2"]')`)
	e.open("/portfolio/treaty_b2")
	e.wait(`!!document.getElementById("based-on-portfolio")`)
	e.open("/portfolio/treaty_b2/ratings")
	e.wait(`/This file changes another/.test(document.getElementById("main").textContent)`)

	// A strategy sensitivity and an every-portfolio one, × 1.5 on the
	// default rate.
	e.open("/sensitivities/new")
	e.wait(`!!document.getElementById("sensName")`)
	e.typeIn("#sensName", "hold")
	e.pick("#main", "Asset portfolios")
	e.pick("#main", "Strategy")
	// This projection runs no strategy, which is none (SN3a): None is the
	// base's, so not offered; the model has no other strategy, so the
	// sensitivity is made changing nothing yet, on its page (SN3b §3.4).
	var offered []string
	e.js(`[...document.getElementById("sensStrategy").options].map((o) => o.value).filter(Boolean)`, &offered)
	if len(offered) != 0 {
		t.Errorf("strategies offered over a projection running none: %v", offered)
	}
	e.click("#main", "Create")
	e.wait(`location.hash === "#/sensitivity/hold"`)
	e.open("/sensitivities/new")
	e.wait(`!!document.getElementById("sensName")`)
	e.typeIn("#sensName", "defaults_up")
	e.pick("#main", "Asset portfolios")
	e.click("#main", "Create")
	e.wait(`location.hash.startsWith("#/sensitivity/defaults_up/portfolios/")`)
	e.openStress("defaults_up", "", "class/bonds/credit")
	e.wait(`!!document.querySelector('[id="field-defaults.rate"] .num[data-source=base]')`)
	e.sensPick(`[id="field-defaults.rate"]`, "scale")
	e.wait(`!!document.querySelector('[id="field-defaults.rate"] .num input')`)
	e.typeIn(`[id="field-defaults.rate"] .num input`, "1.5")
	var ok bool
	e.js(saveClick, &ok)
	all, _ := os.ReadFile(filepath.Join(e.td, "sens", "all_portfolios_defaults_up.yaml"))
	if !strings.Contains(string(all), "times: 1.5") {
		t.Errorf("all-portfolios file:\n%s", all)
	}
	e.open("/sensitivities/all")
	if text := e.cardText("defaults_up"); !strings.Contains(text, "on every portfolio") || !strings.Contains(text, "Asset") {
		t.Errorf("card: %s", text)
	}
	if text := e.cardText("hold"); !strings.Contains(text, "changes nothing yet") {
		t.Errorf("card: %s", text)
	}
	out := filepath.Join(filepath.Dir(e.td), "out")
	e.runFromPage(out)
	summary, err := os.ReadFile(filepath.Join(out, "sensitivity_summary.csv"))
	if err != nil || !strings.Contains(string(summary), "defaults_up") || !strings.Contains(string(summary), "hold") {
		t.Errorf("sensitivity_summary.csv: %v\n%s", err, summary)
	}
	e.noErrors("assets removal")
}

// With no portfolio the page offers New portfolio and the starter, and
// says the projection earns a fixed rate; the starter adds a portfolio
// and a strategy and opens its page.
func TestAssetsEmptyAndStarter(t *testing.T) {
	e := newEnvWith(t, "valuation_date: 2026-01-31\nhorizon_years: 20\ntime_step: monthly\nlines_of_business:\n  - {name: preneed, product: preneed, inforce: modelpoints.csv, inforce_layout: inforce/actuarigo_standard.yaml, assumptions: liability_assumptions.yaml}\n")
	os.RemoveAll(filepath.Join(e.td, "assets")) // the fixtures' asset files, where the starter's go
	e.open("/assets/portfolios")
	e.wait(`!!document.getElementById("no-portfolios") && !!document.getElementById("fixed-rate-note")`)
	var note string
	e.js(`document.getElementById("fixed-rate-note").textContent`, &note)
	if !strings.HasPrefix(note, "This projection's investment income is a fixed rate on reserves, so a run does not read the asset portfolios or strategies.") {
		t.Errorf("note: %s", note)
	}
	e.clickSel("#start-starter")
	e.dialogNext("starter portfolio")
	e.wait(`location.hash === "#/portfolio/starter" && !!document.querySelector('#portfolio-classes [data-item="Bonds"]')`)
	e.open("/portfolio/starter/ratings")
	e.wait(`!!document.querySelector('[id="field-defaults.method"]')`)
	var secs string
	e.js(`document.getElementById("page-title").textContent`, &secs)
	if secs != "Ratings and defaults" {
		t.Errorf("sections %q", secs)
	}
	e.open("/assets/strategies")
	e.wait(`!!document.querySelector('.pcard[data-strategy="starter_fixed"]')`)
	var kind string
	e.js(`document.querySelector('.pcard[data-strategy="starter_fixed"] .kindtext').textContent`, &kind)
	if kind != "Invest new money by weight in 2 bonds" {
		t.Errorf("kind %q", kind)
	}
	e.open("/strategy/starter_fixed")
	e.wait(`!!document.querySelector(".strategy-page > section.card")`)
	e.js(`[...document.querySelectorAll(".strategy-page > section.card h2")].map((x) => x.textContent).join("|")`, &secs)
	if secs != "Kind|What it buys|Cash|When cash runs short" {
		t.Errorf("strategy sections %q", secs)
	}
	e.noErrors("starter")
}

// Every Assets page says when the projection will not read the assets
// (spec 23): with the fixed rate, the banner and its link to the
// projection page; with no financials, the same banner saying so; after
// Portfolio is chosen on the projection page and saved, none.
func TestAssetsInertBanner(t *testing.T) {
	e := starterModel(t) // the starter sets investment_income: asset_portfolio
	fin := filepath.Join(e.td, "financials.yaml")
	os.WriteFile(fin, []byte("format_version: 2\n\nnier: 0.05\ninitial_surplus: 0\n"), 0o644)
	routes := []struct{ route, ready string }{
		{"/assets/portfolios", `!!document.querySelector('.pcard[data-portfolio="starter"]')`},
		{"/portfolio/starter", `!!document.getElementById("portfolio-classes")`},
		{"/assets/holdings", `!!document.getElementById("holdings-note")`},
		{"/assets/formats", `document.querySelectorAll(".fmtcard").length > 0`},
		{"/assets/strategies", `!!document.querySelector('.pcard[data-strategy="starter_fixed"]')`},
		{"/strategy/starter_fixed", `!!document.getElementById("buys-table")`},
	}
	banners := func(want string) {
		t.Helper()
		for _, r := range routes {
			e.open(r.route)
			e.wait(r.ready)
			var got string
			e.js(`new Promise((ok) => setTimeout(() => ok([...document.querySelectorAll("#fixed-rate-note")].map((x) => x.className + ": " + x.textContent).join(" / ")), 300))`, &got)
			if !strings.HasPrefix(got, want) || (want != "" && strings.Count(got, "banner warn") != 1) {
				t.Errorf("%s: %q, want %q", r.route, got, want)
			}
		}
	}
	banners("banner warn: This projection's investment income is a fixed rate on reserves, so a run does not read the asset portfolios or strategies. To project investment income from the assets, choose Portfolio under Asset portfolio on the projection's page.")
	e.clickSel("#fixed-rate-note a")
	e.wait(`location.hash.startsWith("#/projection?") && !!document.querySelector('[data-income="asset_portfolio"]')`)

	run := filepath.Join(e.td, "e2e_run.yaml")
	raw, _ := os.ReadFile(run)
	os.WriteFile(run, bytes.Replace(raw, []byte("financials: financials.yaml"), []byte("financials: none"), 1), 0o644)
	banners("banner warn: This projection has no financial statements, so a run does not read the asset portfolios or strategies.")
	os.WriteFile(run, raw, 0o644)

	e.open("/projections/settings?s=assets")
	e.wait(`!!document.querySelector('[data-income="asset_portfolio"]')`)
	e.clickSel(`[data-income="asset_portfolio"]`)
	e.wait(`!!document.querySelector('[id="field-opening_assets.scale_to"] .seg')`)
	e.pick(`[id="field-opening_assets.scale_to"]`, "To reserves plus surplus")
	var ok bool
	e.js(saveClick, &ok)
	if b, _ := os.ReadFile(fin); !ok || !strings.Contains(string(b), "investment_income: asset_portfolio") {
		t.Fatalf("the projection page saved %v:\n%s", ok, b)
	}
	banners("")
	e.noErrors("inert assets banner")
}
