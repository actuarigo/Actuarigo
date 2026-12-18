//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"
)

// AM5a: the holdings wizard for the new records on the kit, the portfolio
// page on the kit, the yellow-line banner and the holdings table.

// coverageProjection is almProjection on the scheduled pool's curve, with
// the coverage portfolio: the scheduled pool's files (testdata/
// assets_scheduled: bonds with sinks, a principal schedule and calls,
// mortgage loans with penalties, CMBS, CLO and ABS tranches, W6 a BBB CLO).
var coverageProjection = strings.Replace(almProjection, "interest: assets/interest_scenarios.yaml", "interest: assets_scheduled/interest_scenarios.yaml", 1) + `  - name: coverage
    tags: [coverage]
    assumptions: assets_scheduled/portfolio_assumptions.yaml
    classes:
      - name: coverage_bonds
        file: assets_scheduled/bonds.csv
        layout: assets_scheduled/formats/bonds.yaml
        assumptions: assets_scheduled/class_assumptions.yaml
        companions:
          - {file: assets_scheduled/principal_schedule.csv, layout: assets_scheduled/formats/principal_schedule.yaml}
          - {file: assets_scheduled/call_schedule.csv, layout: assets_scheduled/formats/call_schedule.yaml}
      - name: coverage_mortgages
        file: assets_scheduled/mortgages.csv
        layout: assets_scheduled/formats/mortgages.yaml
        assumptions: assets_scheduled/class_assumptions.yaml
        companions:
          - {file: assets_scheduled/mortgage_penalties.csv, layout: assets_scheduled/formats/mortgage_penalties.yaml}
      - name: coverage_structured
        file: assets_scheduled/structured.csv
        layout: assets_scheduled/formats/structured.yaml
        assumptions: assets_scheduled/class_assumptions.yaml
`

// newCoverageEnv is newALMEnv on coverageProjection.
func newCoverageEnv(t *testing.T) *env {
	t.Helper()
	e := newALMEnv(t)
	os.WriteFile(filepath.Join(e.td, "e2e_projection.yaml"), []byte(coverageProjection), 0o644)
	return e
}

// tableRows waits for a portfolio's holdings table and returns its rows'
// cells by asset ID.
func (e *env) tableRows(portfolio string) map[string][]string {
	e.t.Helper()
	e.wait(`!!document.querySelector('[data-holdings-table="` + portfolio + `"] tbody tr')`)
	var rows map[string][]string
	e.js(`Object.fromEntries([...document.querySelectorAll('[data-holdings-table="`+portfolio+`"] tbody tr')].map((r) => [r.dataset.asset, [...r.cells].map((c) => c.textContent)]))`, &rows)
	return rows
}

// The wizard on an asset file: the steps are the index, one per page; the
// index and Next move between them and the route keeps the step; an old
// step=attributes link lands on step 5.
func TestAssetWizardIndex(t *testing.T) {
	e := newCoverageEnv(t)
	sample := filepath.Join(e.td, "assets_scheduled", "mortgages.csv")
	e.open("/assets/formats/new?record=mortgage_holdings&sample=" + enc(sample))
	e.wait(`!!document.getElementById("w-delim") && document.querySelectorAll('#rail [data-section^="wstep-"]').length === 6`)
	var st struct {
		Shown []string `json:"shown"`
		Title string   `json:"title"`
	}
	shown := `(() => ({ shown: [...document.querySelectorAll(".wstep")].filter((s) => s.offsetParent !== null).map((s) => s.id), title: document.getElementById("page-title").textContent }))()`
	e.js(shown, &st)
	if len(st.Shown) != 1 || st.Shown[0] != "step-1" || st.Title != "Sample file" {
		t.Errorf("opened on %+v, want step-1 alone", st)
	}
	e.clickSel(`#rail [data-section="wstep-3"]`)
	e.wait(`document.getElementById("step-3").offsetParent !== null && /step=3/.test(location.hash)`)
	e.js(shown, &st)
	if len(st.Shown) != 1 || st.Title != "Match the fields" {
		t.Errorf("the index's step 3: %+v", st)
	}
	e.clickSel(`#step-3 [data-next="3"]`)
	e.wait(`document.getElementById("step-4").offsetParent !== null && /step=4/.test(location.hash)`)
	e.open("/assets/formats/new?record=mortgage_holdings&step=attributes&sample=" + enc(sample))
	e.wait(`!!document.getElementById("w-delim") && document.getElementById("step-5").offsetParent !== null`)
	e.js(shown, &st)
	if len(st.Shown) != 1 || st.Shown[0] != "step-5" {
		t.Errorf("step=attributes: %+v", st)
	}
	e.noErrors("wizard index")
}

// A mortgage loan file: the floating loans' group shows with its count
// when the file has floating rows, and folds into one muted row when it
// has none; unmapped optional fields fold into "Map one ›"; the format
// saves and opens again with its columns.
func TestAssetWizardMortgage(t *testing.T) {
	e := newCoverageEnv(t)
	sample := filepath.Join(e.td, "assets_scheduled", "mortgages.csv")
	e.open("/assets/formats/new?record=mortgage_holdings&sample=" + enc(sample))
	e.wait(`!!document.querySelector('#step-3 [data-group="Floating loans"]')`)
	var g struct {
		Head string `json:"head"`
		Fold int    `json:"fold"`
	}
	e.js(`(() => ({ head: document.querySelector('#step-3 [data-group="Floating loans"] .gh').textContent, fold: document.querySelectorAll("#step-3 [data-map-one]").length }))()`, &g)
	if g.Head != "Floating loans · 1 in the file" {
		t.Errorf("the floating group's heading %q", g.Head)
	}
	e.clickSel(`#rail [data-section="wstep-3"]`)
	e.wait(`document.getElementById("step-3").offsetParent !== null`)
	e.fullShot("am5a_wizard_mortgage")
	if g.Fold == 0 {
		t.Error("no unmapped field is folded")
	}
	// The format saves, and an edit reads its columns back.
	e.js(`(async () => { `+wizJS+`
		await type("#w-name", "Loan tape");
		await settled();
		await until(() => !q("#w-save").disabled, "save");
		await click("#w-save");
		return true; })()`, nil)
	saved := filepath.Join(e.td, "formats", "assets", "loan_tape.yaml")
	e.wait(`!location.hash.startsWith("#/assets/formats/new")`)
	raw, err := os.ReadFile(saved)
	if err != nil || !strings.Contains(string(raw), "record: mortgage_holdings") || !strings.Contains(string(raw), "amortization_months") {
		t.Fatalf("the saved format: %v\n%s", err, raw)
	}
	e.open("/assets/formats/edit?layout=" + enc(saved) + "&sample=" + enc(sample))
	e.wait(`!!document.querySelector('#step-3 [data-from="amortization_months"]')`)
	var col string
	e.js(`document.querySelector('#step-3 [data-from="amortization_months"]').selectedOptions[0].textContent.split("  —  ")[0]`, &col)
	if col != "amortization_months" {
		t.Errorf("amortization_months reads %q", col)
	}

	// A file with no floating loan: the group is one muted row.
	fixed := filepath.Join(e.td, "fixed_loans.csv")
	all, _ := os.ReadFile(sample)
	var keep []string
	for _, l := range strings.Split(strings.TrimRight(string(all), "\n"), "\n") {
		if !strings.Contains(l, ",float,") {
			keep = append(keep, l)
		}
	}
	os.WriteFile(fixed, []byte(strings.Join(keep, "\n")+"\n"), 0o644)
	e.open("/assets/formats/new?record=mortgage_holdings&sample=" + enc(fixed))
	e.wait(`!!document.querySelector('#step-3 [data-fold="Floating loans"]')`)
	var muted string
	e.js(`document.querySelector('#step-3 [data-fold="Floating loans"]').textContent`, &muted)
	if muted != "Floating loans· none in the file" {
		t.Errorf("the folded group %q", muted)
	}
	// Map one opens a group's unmapped fields.
	e.js(`(async () => { `+wizJS+` await click('#step-3 [data-map-one="Credit and labels"]'); return true; })()`, nil)
	e.wait(`!document.querySelector('#step-3 [data-map-one="Credit and labels"]') && !!document.querySelector('#step-3 [data-group="Credit and labels"] [data-from="dscr"]')`)
	e.noErrors("mortgage wizard")
}

// A structured file of CMBS, CLO and ABS tranches: the Structure control
// counts each and shows its own fields; the rating row counts the
// tranches below the yellow line.
func TestAssetWizardStructured(t *testing.T) {
	e := newCoverageEnv(t)
	sample := filepath.Join(e.td, "assets_scheduled", "structured.csv")
	e.open("/assets/formats/new?record=structured_holdings&sample=" + enc(sample))
	e.wait(`!!document.querySelector("#w-structure")`)
	var st struct {
		Labels []string `json:"labels"`
		CLO    bool     `json:"clo"`
		ABS    bool     `json:"abs"`
	}
	read := `(() => ({ labels: [...document.querySelectorAll("#w-structure label")].map((l) => l.textContent), clo: !!document.querySelector('#step-3 [data-group="CLO"]'), abs: !!document.querySelector('#step-3 [data-group="ABS"]') }))()`
	e.js(read, &st)
	if strings.Join(st.Labels, "|") != "CMBS · 2|CLO · 2|ABS · 2" || st.CLO || st.ABS {
		t.Errorf("the Structure control on CMBS: %+v", st)
	}
	e.clickSel(`#w-structure label[data-structure="clo"]`)
	e.wait(`!!document.querySelector('#step-3 [data-group="CLO"] [data-from="reinvestment_end_date"]')`)
	e.clickSel(`#rail [data-section="wstep-3"]`)
	e.wait(`document.getElementById("step-3").offsetParent !== null`)
	e.fullShot("am5a_wizard_structured_clo")
	e.js(read, &st)
	if !st.CLO || st.ABS {
		t.Errorf("the Structure control on CLO: %+v", st)
	}
	e.js(`(async () => { `+wizJS+` await settled(); return true; })()`, nil)
	e.wait(`!!document.querySelector("#step-3 [data-yellow-rows]")`)
	var below string
	e.js(`document.querySelector("#step-3 [data-yellow-rows]").textContent`, &below)
	if !strings.HasPrefix(below, "1 rated below A: ") {
		t.Errorf("the rating row: %q", below)
	}
	e.noErrors("structured wizard")
}

// What the file holds, from Assets › File formats: the holdings records,
// the files read beside one and the purchase universe in groups, the red
// line under the holdings and on External asset holdings' row; opened for
// a record (Holdings › Add, New file format…), the step is the record as
// text.
func TestAssetWizardRecordChoice(t *testing.T) {
	e := newCoverageEnv(t)
	e.open("/assets/formats")
	e.wait(`!!document.getElementById("new-asset-format")`)
	e.js(`document.getElementById("new-asset-format").click()`, nil)
	e.wait(`!!document.querySelector("dialog [data-record-group]")`)
	var d struct {
		Groups   []string `json:"groups"`
		Holdings []string `json:"holdings"`
		Red      []string `json:"red"`
	}
	e.js(`(() => ({ groups: [...document.querySelectorAll("dialog [data-record-group]")].map((g) => g.dataset.recordGroup),
		holdings: [...document.querySelectorAll('dialog [data-record-group="Holdings"] input[type=radio]')].map((r) => r.value),
		red: [...document.querySelectorAll("dialog [data-red-line]")].map((r) => r.dataset.redLine) }))()`, &d)
	e.fullShot("am5a_record_choice")
	if strings.Join(d.Groups, "|") != "Holdings|Files read beside a holdings file|For a strategy" {
		t.Errorf("groups %v", d.Groups)
	}
	if strings.Join(d.Holdings, "|") != "bond_holdings|mortgage_holdings|structured_holdings|external_holdings" {
		t.Errorf("holdings records %v", d.Holdings)
	}
	if strings.Join(d.Red, "|") != "external|holdings" {
		t.Errorf("red-line notes %v", d.Red)
	}
	e.js(`(() => { document.querySelector('dialog input[value="structured_holdings"]').click(); document.querySelector("dialog .dfoot .primary").click(); return true; })()`, nil)
	e.wait(`location.hash.startsWith("#/assets/formats/new?record=structured_holdings") && !!document.querySelector("#step-1 button.primary")`)
	e.noErrors("record choice")
}

// The portfolio page on the kit: three sections in its index (AC2a:
// Classes, Ratings and defaults, Sales), one per page; sale priority by
// kind on Sales; the CPR by loan year, a class's (its file opened on its
// own in the generic editor), saved as a list.
func TestPortfolioKitSections(t *testing.T) {
	e := newCoverageEnv(t)
	// Sale priority by kind: mortgage loans last, the rest first.
	assumptions := filepath.Join(e.td, "assets_scheduled", "portfolio_assumptions.yaml")
	raw, _ := os.ReadFile(assumptions)
	os.WriteFile(assumptions, append(raw, []byte("sale_priority:\n  - {kind: mortgages, value: 3}\n  - {value: 1}\n")...), 0o644)
	e.open("/portfolio/coverage")
	e.wait(`!!document.getElementById("portfolio-classes") && document.querySelectorAll("#rail [data-section]").length === 3`)
	var secs []string
	e.js(`[...document.querySelectorAll("#rail [data-section]")].map((a) => a.firstChild.textContent)`, &secs)
	if strings.Join(secs, "|") != "Classes|Ratings and defaults|Sales" {
		t.Errorf("the index %v", secs)
	}
	e.clickSel(`#rail [data-section="sales"]`)
	e.wait(`location.hash === "#/portfolio/coverage/sales" && !!document.querySelector('[data-list=sale_priority] a.row')`)
	var page struct {
		Title    string   `json:"title"`
		Defaults bool     `json:"defaults"`
		Kinds    []string `json:"kinds"`
		Tiers    []string `json:"tiers"`
	}
	e.js(`(() => ({ title: document.getElementById("page-title").textContent, defaults: !!document.querySelector('[id="field-defaults.rate"]'),
		kinds: [...document.querySelectorAll('[data-list=sale_priority] a.row .lbl > span')].map((i) => i.textContent),
		tiers: [...document.querySelectorAll('[data-list=sale_priority] a.row .val')].map((i) => i.textContent) }))()`, &page)
	if page.Title != "Sales" || page.Defaults {
		t.Errorf("Sales: %+v", page)
	}
	e.fullShot("am5a_portfolio_sales")
	// The rules as a list on the kit (SN3a): each its holdings and tier.
	if strings.Join(page.Kinds, "|") != "Kind mortgages|Every other holding" || strings.Join(page.Tiers, "|") != "Tier 3|Tier 1" {
		t.Errorf("sale priority by kind: %v %v", page.Kinds, page.Tiers)
	}
	// The CPR by loan year: m5's first loan year typed, saved as a list.
	assumptions = filepath.Join(e.td, "assets_scheduled", "class_assumptions.yaml")
	e.open("/doc/asset_class/" + enc(assumptions))
	e.wait(`!!document.querySelector('[id="field-prepayment.cpr"] [data-ranges]')`)
	var ok bool
	e.js(`(async () => { `+wizJS+`
		const row = [...document.querySelectorAll('[id="field-prepayment.cpr"] table.rules tr')].find((r) => { const i = r.querySelector('input[aria-label="check group"]'); return i && i.value === "m5"; });
		const first = row.querySelector('input[aria-label$="loan year 1"]');
		first.value = "0.01"; first.dispatchEvent(new Event("input")); first.dispatchEvent(new Event("change"));
		await sleep(100);
		return true; })()`, nil)
	// m6's one rate reads as one range, every loan year on.
	var m6 string
	e.js(`(() => { const row = [...document.querySelectorAll('[id="field-prepayment.cpr"] table.rules tr')].find((r) => { const i = r.querySelector('input[aria-label="check group"]'); return i && i.value === "m6"; });
		return [...row.querySelectorAll("input.rv")].map((i) => i.value).join("|"); })()`, &m6)
	if m6 != "0.06" {
		t.Errorf("m6's constant CPR reads %q", m6)
	}
	e.js(saveClick, &ok)
	raw, err := os.ReadFile(assumptions)
	if !ok {
		var banners string
		e.js(`document.getElementById("banners").textContent + " | " + (document.querySelector(".errtext:not(:empty)") || {}).textContent`, &banners)
		t.Logf("not saved: %s (%v)", banners, err)
	}
	if !ok || !strings.Contains(string(raw), "0.01, 0.02, 0.05") || !strings.Contains(string(raw), "{check_group: m6, value: 0.06}") {
		t.Errorf("the CPR by loan year (saved %v):\n%s", ok, raw)
	}
	e.noErrors("portfolio sections")
}

// The balloon extension under its switch, now on a CML class's Principal
// (AC1 moved the extension keys to the class files; AC3a's "Extend
// balloons when rates are high"): on while the class file sets it; off
// removes the keys on Save, keeping the prepayment; on again shows the
// rows blank, the examples as hints, not filled in. A bond class has no
// balloon extension.
func TestPortfolioExtensionSwitch(t *testing.T) {
	e, model := newClassesEnv(t)
	const sw = "#feature-balloon_extension .fhead input"
	e.open("/asset/Commercial%20mortgage%20loans/principal")
	e.wait(`!!document.querySelector('` + sw + `') && !!document.querySelector('[id="field-extension.trigger"]')`)
	var on bool
	e.js(`document.querySelector('`+sw+`').checked && document.querySelector('[id="field-extension.trigger"]').offsetParent !== null`, &on)
	if !on {
		t.Fatal("the switch is off, or the extension rows hidden, on a file that sets extension")
	}
	e.clickSel(sw)
	e.wait(`!!document.querySelector("dialog[open] #turn-off")`)
	e.clickSel("dialog[open] button.primary")
	e.wait(`!document.querySelector('[id="field-extension.trigger"]')`)
	var saved bool
	e.js(saveClick, &saved)
	raw, _ := os.ReadFile(filepath.Join(model, "assets", "mortgage_assumptions.yaml"))
	if !saved || strings.Contains(string(raw), "\nextension:") || !strings.Contains(string(raw), "prepayment:") {
		t.Errorf("switched off and saved (%v):\n%s", saved, raw)
	}
	if err := chromedp.Run(e.ctx, chromedp.Reload(), chromedp.WaitReady("#main")); err != nil {
		t.Fatal(err)
	}
	e.wait(`!!document.querySelector('` + sw + `') && !document.querySelector('` + sw + `').checked`)
	e.clickSel(sw)
	e.wait(`!!document.querySelector('[id="field-extension.trigger"] input')`)
	e.fullShot("am5a_class_extension")
	var hint string
	e.js(`(() => { const i = document.querySelector('[id="field-extension.trigger"] input'); return i.value + "|" + i.placeholder; })()`, &hint)
	if hint != "|e.g. 0.01" {
		t.Errorf("the trigger reads %q: blank, the example as its hint", hint)
	}
	// A bond class: no balloon extension.
	e.js(saveClick, &saved)
	e.open("/asset/Bonds/principal")
	e.wait(`!!document.querySelector('.kpage[data-section="principal"]')`)
	var bonds bool
	e.js(`!!document.getElementById("feature-balloon_extension")`, &bonds)
	if bonds {
		t.Error("a bond class shows the balloon extension")
	}
	e.noErrors("extension switch")
}

// The strategy page's bought assets' sale priority.
func TestStrategySalePriority(t *testing.T) {
	e := starterModel(t)
	e.open("/strategy/starter_fixed")
	e.wait(`!!document.getElementById("buys-table")`)
	e.clickSel("#advanced-toggle")
	e.wait(`!!document.querySelector('[id="field-bought_assets.sale_priority"]')`)
	e.noErrors("strategy sale priority")
}

// Holdings: the yellow line's banner (W6, a BBB CLO), its count and
// message; Show the 1 narrows the holdings table to it; merged with the
// fixed-rate note when both apply; the portfolio's card counts it.
func TestHoldingsYellowLineBanner(t *testing.T) {
	e := newCoverageEnv(t)
	e.open("/assets/holdings?portfolio=coverage")
	e.wait(`!!document.querySelector('[data-yellow-line="coverage"]')`)
	var note string
	e.js(`document.querySelector('[data-yellow-line="coverage"]').textContent`, &note)
	if !strings.Contains(note, "1 structured holding") || !strings.Contains(note, "rated below A: this approximation can misstate cash flows under severe credit stress; externally projected cash flows are recommended") {
		t.Errorf("the banner: %q", note)
	}
	e.tableRows("coverage")
	e.fullShot("am5a_holdings_banner")
	e.clickSel(`[data-show-below="coverage"]`)
	e.wait(`document.querySelectorAll('[data-holdings-table="coverage"] tbody tr').length === 1`)
	e.fullShot("am5a_holdings_below")
	if rows := e.tableRows("coverage"); rows["W6"] == nil {
		t.Errorf("below the line: %v", rows)
	}
	// With the fixed rate on reserves: one note, the fixed rate first.
	os.WriteFile(filepath.Join(e.td, "financials.yaml"), []byte("format_version: 2\n\nnier: 0.05\ninitial_surplus: 0\n"), 0o644)
	e.open("/assets/holdings?portfolio=coverage")
	e.wait(`!!document.querySelector("#assets-note #fixed-rate-note") && !!document.querySelector('#assets-note [data-yellow-line="coverage"]')`)
	var order []string
	e.js(`[...document.querySelectorAll("#assets-note > p")].map((p) => p.id || p.dataset.yellowLine)`, &order)
	e.fullShot("am5a_portfolio_holdings_merged")
	if strings.Join(order, "|") != "fixed-rate-note|coverage" {
		t.Errorf("the merged note %v", order)
	}
	// AC3c: the portfolio's own page carries the fixed-rate note only; the
	// yellow line is on the structured class's page.
	e.open("/portfolio/coverage")
	e.wait(`!!document.querySelector("#fixed-rate-note")`)
	var onPortfolio int
	e.js(`document.querySelectorAll("[data-yellow-line]").length`, &onPortfolio)
	if onPortfolio != 0 {
		t.Errorf("the portfolio's page has the yellow-line note")
	}
	e.open("/assets/portfolios")
	e.wait(`!!document.querySelector('[data-yellow-count="coverage"]')`)
	var count string
	e.js(`document.querySelector('[data-yellow-count="coverage"]').textContent`, &count)
	if count != "1 below A" {
		t.Errorf("the card's count %q", count)
	}
	e.noErrors("yellow line")
}

// The holdings table: one holding of each record with its shape (a
// schedule from the file, "schedule · file") and its maturity as the file
// gives it (WAL, final principal and extensions are a run's: PJ1a §5); the
// Show filter.
func TestHoldingsTable(t *testing.T) {
	e := newCoverageEnv(t)
	e.open("/assets/holdings?portfolio=coverage")
	rows := e.tableRows("coverage")
	// Asset, Record, Shape, Rating, Par, Maturity, Block (the Block column is
	// always shown, ST3a).
	for id, want := range map[string][2]string{"S1": {"Bond", "schedule"}, "S3": {"Bond", "schedule · file"}, "M1": {"Mortgage loan", "level payment"},
		"W1": {"Structured · CMBS", "window"}, "W3": {"Structured · CLO", "window"}} {
		r := rows[id]
		if len(r) != 7 || r[6] != "general" || r[1] != want[0] || r[2] != want[1] || !regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`).MatchString(r[5]) {
			t.Errorf("%s: %v, want %v", id, r, want)
		}
	}
	e.js(`(() => { const s = document.querySelector('[data-holdings-show="coverage"]'); s.value = "mortgages"; s.dispatchEvent(new Event("change")); return true; })()`, nil)
	for id := range e.tableRows("coverage") {
		if !strings.HasPrefix(id, "M") {
			t.Errorf("Show mortgage loans lists %s", id)
		}
	}
	// The schedule file is a sub-row under the bonds file.
	var sub bool
	e.js(`!!document.querySelector('#holdings-coverage .assetfile.sub[data-file$="principal_schedule.csv"]')`, &sub)
	if !sub {
		t.Error("the principal schedule file is not a sub-row")
	}
	e.noErrors("holdings table")
}
