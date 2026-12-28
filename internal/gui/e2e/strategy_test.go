//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"
	"github.com/goccy/go-yaml"
)

// fullShot writes the whole page to dir/name.png when E2E_SHOTS names a
// folder.
func (e *env) fullShot(name string) {
	dir := os.Getenv("E2E_SHOTS")
	if dir == "" {
		return
	}
	var buf []byte
	if err := chromedp.Run(e.ctx, chromedp.FullScreenshot(&buf, 80)); err == nil {
		os.MkdirAll(dir, 0o755)
		os.WriteFile(filepath.Join(dir, name+".png"), buf, 0o644)
	}
}

// starterModel is a model with the starter portfolio and strategy.
func starterModel(t *testing.T) *env {
	e := newEnvWith(t, "valuation_date: 2026-01-31\nhorizon_years: 20\ntime_step: monthly\nlines_of_business:\n  - {name: preneed, product: preneed, inforce: modelpoints.csv, inforce_layout: inforce/actuarigo_standard.yaml, assumptions: liability_assumptions.yaml}\n")
	os.RemoveAll(filepath.Join(e.td, "assets"))
	e.open("/assets/portfolios")
	e.wait(`!!document.getElementById("start-starter")`)
	e.clickSel("#start-starter")
	e.dialogNext("starter portfolio")
	// The portfolio page drawn whole (its Classes, the starter's bond
	// class): a test that moves on sooner can have its late render land on
	// the next page.
	e.wait(`location.hash === "#/portfolio/starter" && !!document.querySelector('#portfolio-classes [data-item="Bonds"]')`)
	return e
}

// laterShown is whether the page draws a later-year table or its heading.
const laterShown = `!!document.querySelector(".strategy-page .later") || [...document.querySelectorAll(".strategy-page h3")].some((x) => /^Change the .* later$/.test(x.textContent))`

// visibleInputs counts the inputs a person sees above Advanced: the kind's
// choice once, each table once, every other input or select.
const visibleInputs = `(() => {
  const page = document.querySelector(".strategy-page");
  const seen = (el) => el.offsetParent !== null && !el.closest("#section-Advanced");
  let n = page.querySelector(".kindcards") ? 1 : 0;
  n += [...page.querySelectorAll("table.data.edit")].filter(seen).length;
  n += [...page.querySelectorAll('[role="radiogroup"]')].filter((el) => seen(el) && !el.classList.contains("kindcards")).length;
  for (const f of page.querySelectorAll(".strategy-page > section .field[id^=field-], .strategy-page #borrow > .field")) {
    if (!seen(f) || f.closest("table")) continue;
    const mine = f.querySelectorAll(".mincash input").length;
    n += mine || 1;
  }
  n += [...page.querySelectorAll(".rebalance input, .rebalance select")].filter(seen).length;
  return n;
})()`

// The strategy page (spec 20b): New strategy › Invest new money by weight › the simple
// ladder writes five bonds and their shares with cash, nothing outside the
// page; no later-year table (spec 23); shares at 95% refused beside the
// total; Rebalance to a target mix and back keeps the values; Borrow shows three
// more inputs; each kind shows only its own sections.
func TestStrategyPage(t *testing.T) {
	e := starterModel(t)
	e.open("/assets/strategies")
	e.wait(`!!document.getElementById("strategy-name") || (document.getElementById("new-strategy") && !document.querySelector("dialog") && document.getElementById("new-strategy").click(), false)`)
	e.typeIn("#strategy-name", "ladder")
	e.dialogNext("simple corporate ladder")
	e.wait(`location.hash === "#/strategy/ladder" && !!document.querySelector('#buys-table tr[data-row="corp_a_20y"]')`)
	var total string
	e.js(`document.getElementById("weights-total").textContent`, &total)
	if total != "Shares add up to 100%" {
		t.Errorf("total %q", total)
	}
	var secs string
	e.js(`[...document.querySelectorAll(".strategy-page > section.card h2")].map((x) => x.textContent).join("|")`, &secs)
	if secs != "Kind|What it buys|Cash|When cash runs short" {
		t.Errorf("fixed mix sections %q", secs)
	}
	var n int
	e.js(visibleInputs, &n)
	t.Logf("Invest new money by weight: %d inputs before Advanced", n)
	if n > 12 {
		t.Errorf("fixed mix shows %d inputs before Advanced", n)
	}
	e.fullShot("strategy_fixed_mix")
	file := filepath.Join(e.td, "strategies", "ladder.yaml")
	var m map[string]any
	read := func() string {
		raw, _ := os.ReadFile(file)
		m = map[string]any{}
		if err := yaml.Unmarshal(raw, &m); err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	text := read()
	if ts, _ := m["templates"].([]any); len(ts) != 5 {
		t.Errorf("templates:\n%s", text)
	}
	if w, _ := m["weights"].(map[string]any); len(w) != 6 || w["cash"] == nil {
		t.Errorf("weights:\n%s", text)
	}
	for k := range m {
		if !strings.Contains("format_version kind templates weights shortfall cash spreads", k) {
			t.Errorf("key %s is not on the page:\n%s", k, text)
		}
	}
	e.js(saveClick, nil)
	e.wait(`!document.querySelector(".banner.bad")`)

	// Shares at 95%: refused, the message beside the total.
	e.typeIn(`input[aria-label="Share of corp_a_2y"]`, "0.15")
	var ok bool
	e.js(saveClick, &ok)
	if ok {
		t.Error("saved at 95%")
	}
	var msg string
	e.js(`document.getElementById("weights-total").textContent`, &msg)
	if !strings.Contains(msg, "Shares add up to 95%: 5% short") || !strings.Contains(msg, "must add up to 100%") {
		t.Errorf("total at 95%%: %q", msg)
	}
	e.typeIn(`input[aria-label="Share of corp_a_2y"]`, "0.2")

	// No later-year table, and no way to start one: Edit as text writes it.
	var later bool
	e.js(laterShown, &later)
	if later {
		t.Error("a fresh fixed mix shows a later-year table")
	}
	e.typeIn(`input[aria-label="Share of corp_a_2y"]`, "0.25")
	e.typeIn(`input[aria-label="Share of corp_a_20y"]`, "0.15")

	// Rebalance to a target mix, then back: the values come back.
	e.clickSel(`.kindcard[data-kind="target_mix"] input`)
	e.wait(`!!document.getElementById("buckets-table")`)
	e.js(`[...document.querySelectorAll(".strategy-page > section.card h2")].map((x) => x.textContent).join("|")`, &secs)
	if secs != "Kind|What it buys|Target mix|Rebalancing|Cash|When cash runs short" {
		t.Errorf("target mix sections %q", secs)
	}
	e.js(visibleInputs, &n)
	t.Logf("Rebalance to a target mix: %d inputs before Advanced", n)
	if n > 15 {
		t.Errorf("target mix shows %d inputs before Advanced", n)
	}
	e.fullShot("strategy_target_mix")
	e.clickSel(`.kindcard[data-kind="none"] input`)
	e.wait(`!document.getElementById("buys-table")`)
	e.js(`[...document.querySelectorAll(".strategy-page > section.card h2")].map((x) => x.textContent).join("|")`, &secs)
	if secs != "Kind|Cash" {
		t.Errorf("hold sections %q", secs)
	}
	e.js(visibleInputs, &n)
	t.Logf("Hold to maturity: %d inputs", n)
	e.fullShot("strategy_hold")
	e.clickSel(`.kindcard[data-kind="invest_new_money"] input`)
	e.wait(`!!document.querySelector('#buys-table tr[data-row="corp_a_20y"]')`)
	var shares string
	e.js(`document.querySelector('input[aria-label="Share of corp_a_2y"]').value + "|" + document.querySelector('input[aria-label="Share of corp_a_20y"]').value`, &shares)
	if shares != "0.25|0.15" {
		t.Errorf("the shares after switching back: %q", shares)
	}

	// Borrow: three more inputs.
	var before, after int
	e.js(visibleInputs, &before)
	e.clickSel(`input[name=shortfall][value=borrow]`)
	e.wait(`!!document.getElementById("borrow")`)
	e.js(visibleInputs, &after)
	e.js(`document.querySelectorAll("#borrow > .field").length`, &n)
	if n != 3 {
		t.Errorf("borrow shows %d inputs", n)
	}
	t.Logf("borrow: %d → %d inputs", before, after)
	e.js(saveClick, &ok)
	if !ok || !strings.Contains(read(), "shortfall: borrow") {
		t.Error("Borrow did not save with a blank borrowing rate")
	}
	e.noErrors("strategy page")
}

// The starter strategy opens on the page with every value it holds shown,
// and Save with nothing changed leaves the file's bytes as they were.
func TestStrategyStarterRoundTrip(t *testing.T) {
	e := starterModel(t)
	file := filepath.Join(e.td, "strategies", "starter_fixed.yaml")
	before, _ := os.ReadFile(file)
	e.open("/strategy/starter_fixed")
	e.wait(`!!document.querySelector('#buys-table tr[data-row="corp_a_10y"]')`)
	var extra bool
	e.js(`!!document.getElementById("yaml-only")`, &extra)
	if extra {
		t.Error("the starter sets a key the page does not show")
	}
	e.clickSel("#advanced-toggle")
	e.wait(`!!document.querySelector('[id="field-bought_assets.defaults.rate"]') && !!document.getElementById("costs-note")`)
	var note string
	e.js(`document.getElementById("costs-note").textContent`, &note)
	if !strings.Contains(note, "starter's holdings cost: investment expense 0.1%") {
		t.Errorf("costs note %q", note)
	}
	e.js(`document.getElementById("advanced-body").scrollIntoView()`, nil)
	e.screenshot("strategy_advanced")
	e.js(`document.getElementById("btnSave").click()`, nil)
	e.wait(`document.getElementById("unsaved").classList.contains("hidden")`)
	if after, _ := os.ReadFile(file); string(after) != string(before) {
		t.Errorf("saved unchanged, the file changed:\n%s", after)
	}
	e.noErrors("starter strategy")
}

// strategyModel is the starter model with one more strategy, name, whose
// file holds text; it gives the file's path.
func strategyModel(t *testing.T, name, text string) (*env, string) {
	e := starterModel(t)
	file := filepath.Join(e.td, "strategies", name+".yaml")
	os.WriteFile(file, []byte(text), 0o644)
	proj := filepath.Join(e.td, "e2e_projection.yaml")
	raw, _ := os.ReadFile(proj)
	i := strings.Index(string(raw), "asset_strategies:\n")
	if i < 0 {
		t.Fatalf("projection:\n%s", raw)
	}
	rest := string(raw[i+len("asset_strategies:\n"):])
	indent := rest[:len(rest)-len(strings.TrimLeft(rest, " "))]
	os.WriteFile(proj, []byte(string(raw[:i])+"asset_strategies:\n"+indent+"- {name: "+name+", file: strategies/"+name+".yaml}\n"+rest), 0o644)
	return e, file
}

// mixStrategy is the target mix actuarigo upgrade writes from
// testdata/assets/assets_mix.yaml, on the starter's spread table.
const mixStrategy = `format_version: 3

kind: target_mix
weights: {corp_a_10y: 0.4, corp_bbb_5y: 0.3, corp_aa_30y: 0.3}
shortfall: sell_shortest
min_trade: 1000
targets: {short: 0.3, medium: 0.4, long: 0.3}
buckets:
  - {name: short,  term_band: [0, 5],   templates: [corp_bbb_5y]}
  - {name: medium, term_band: [5, 12],  templates: [corp_a_10y]}
  - {name: long,   term_band: [12, 100], templates: [corp_aa_30y]}
tolerance: 0.05
rebalance_months: 12
measure: market

templates:
  - {name: corp_a_10y,  term_years: 10, frequency: 2, rating: A}
  - {name: corp_bbb_5y, term_years: 5,  frequency: 2, rating: BBB}
  - {name: float_3m_5y, term_years: 5,  frequency: 4, rating: A, floating: {index: 3m}}
  - {name: corp_aa_30y, term_years: 30, frequency: 2, rating: AA}

spreads: {table: ../assets/spreads.csv}

cash: {rate: {tenor: 3m, scalar: 1.0, spread: -0.0025}, minimum: 50000, minimum_pct: 0.01, maximum_pct: 0.02}

transaction_costs_bps: 10

bought_assets:
  investment_expense: 0.0010
  defaults:
    rate:
      - {rating: AAA, value: 0.0001}
      - {value: 0.0020}
`

// A target mix with buckets, a floater, minimum cash both ways, trading
// costs and a cash cap opens with every value on the page and saves
// unchanged when nothing is edited.
func TestStrategyMixRoundTrip(t *testing.T) {
	e, file := strategyModel(t, "mix", mixStrategy)
	e.open("/strategy/mix")
	e.wait(`!!document.querySelector('#buckets-table tr[data-bucket="long"]')`)
	var got string
	e.js(`[document.querySelector('input[aria-label="Target of medium"]').value, document.querySelector('input[aria-label="Share of corp_aa_30y"]').value,
		document.querySelector('select[aria-label="Tenor of float_3m_5y"]').value, document.querySelector('input[aria-label="Tolerance"]').value,
		document.querySelector('input[aria-label="Minimum cash amount"]').value, document.querySelector('input[aria-label="Minimum cash share"]').value,
		document.querySelector('input[aria-label="medium buys corp_a_10y"]').checked, !!document.getElementById("yaml-only")].join("|")`, &got)
	if got != "0.4|0.3|3m|0.05|50000|0.01|true|false" {
		t.Errorf("the page shows %q", got)
	}
	// Spec 23: Target mix and Rebalancing, the row controls still say
	// bucket, no later-year table for a file without one.
	var secs, add, help, rebal string
	e.js(`[...document.querySelectorAll(".strategy-page > section.card h2")].map((x) => x.textContent).join("|")`, &secs)
	if secs != "Kind|What it buys|Target mix|Rebalancing|Cash|When cash runs short" {
		t.Errorf("sections %q", secs)
	}
	e.js(`document.getElementById("add-bucket").textContent`, &add)
	if add != "+ Add a bucket" {
		t.Errorf("the add button reads %q", add)
	}
	e.js(`document.querySelector("#section-Target-mix > .help").textContent`, &help)
	if !strings.HasPrefix(help, "Each row is a bucket: the portfolio's bonds") || strings.Contains(help, "slice") {
		t.Errorf("Target mix help %q", help)
	}
	e.js(`document.querySelector("#section-Rebalancing .help").textContent`, &rebal)
	if !strings.HasSuffix(rebal, "Only Rebalance to a target mix rebalances.") {
		t.Errorf("Rebalancing help %q", rebal)
	}
	var later, note bool
	e.js(laterShown, &later)
	e.js(`!document.getElementById("mix-note").classList.contains("hidden")`, &note)
	if later || note {
		t.Errorf("later-year table %v, disagreement note %v", later, note)
	}
	var kindHelp string
	e.js(`document.querySelector('.kindcard[data-kind="target_mix"] .khelp').textContent`, &kindHelp)
	if kindHelp != "Invest new money by weight, and every so often sell and buy to bring the whole portfolio, what it already holds included, back to the Target mix below." {
		t.Errorf("Rebalance to a target mix help %q", kindHelp)
	}
	e.fullShot("strategy_target_mix_buckets")
	e.js(`document.getElementById("btnSave").click()`, nil)
	e.wait(`document.getElementById("unsaved").classList.contains("hidden")`)
	if after, _ := os.ReadFile(file); string(after) != mixStrategy {
		t.Errorf("saved unchanged, the file changed:\n%s", after)
	}
	e.noErrors("mix strategy")
}

// laterStrategy is mixStrategy with a two-step mix and two-step targets,
// as a person writes them through Edit as text.
var laterStrategy = strings.NewReplacer(
	"weights: {corp_a_10y: 0.4, corp_bbb_5y: 0.3, corp_aa_30y: 0.3}\n",
	"weights_by_projection_year:\n  - {from_year: 1, weights: {corp_a_10y: 0.4, corp_bbb_5y: 0.3, corp_aa_30y: 0.3}}\n  - {from_year: 6, weights: {corp_a_10y: 0.5, corp_bbb_5y: 0.2, corp_aa_30y: 0.3}}\n",
	"targets: {short: 0.3, medium: 0.4, long: 0.3}\n",
	"targets_by_projection_year:\n  - {from_year: 1, targets: {short: 0.3, medium: 0.4, long: 0.3}}\n  - {from_year: 4, targets: {short: 0.2, medium: 0.5, long: 0.3}}\n",
).Replace(mixStrategy)

// A file with later-year schedules keeps them (spec 23): both tables drawn
// with their rows and the note; Save unchanged is byte-identical; removing
// every row of the targets' drops that key only, and the file still loads
// (the save checks it).
func TestStrategyLaterYearsKept(t *testing.T) {
	e, file := strategyModel(t, "later", laterStrategy)
	e.open("/strategy/later")
	e.wait(`!!document.querySelector('#buckets-table tr[data-bucket="long"]')`)
	var got string
	e.js(`[...document.querySelectorAll(".strategy-page div.later")].map((b) => b.querySelector("h3").textContent + ":" +
		[...b.querySelectorAll("tbody tr")].map((r) => r.dataset.from).join(",") + ":" + b.querySelector("p.help").textContent).join(" / ")`, &got)
	want := "Change the mix later:6:This file changes the shares from year 6. Remove every row to drop the schedule. / " +
		"Change the targets later:4:This file changes the targets from year 4. Remove every row to drop the schedule."
	if got != want {
		t.Errorf("later tables:\n%s\nwant\n%s", got, want)
	}
	var cells string
	e.js(`[document.querySelector('input[aria-label="corp_a_10y from change 1"]').value, document.querySelector('input[aria-label="medium from change 1"]').value].join("|")`, &cells)
	if cells != "0.5|0.5" {
		t.Errorf("later rows %q", cells)
	}
	var shortcut bool
	e.js(`!!document.getElementById("per-bond")`, &shortcut)
	if shortcut {
		t.Error("One bucket per bond is offered with a targets schedule")
	}
	e.js(`document.getElementById("btnSave").click()`, nil)
	e.wait(`document.getElementById("unsaved").classList.contains("hidden")`)
	if after, _ := os.ReadFile(file); string(after) != laterStrategy {
		t.Errorf("saved unchanged, the file changed:\n%s", after)
	}

	e.clickSel(`#field-targets_by_projection_year button[aria-label="Remove change 1"]`)
	e.wait(`!document.getElementById("field-targets_by_projection_year") && !!document.getElementById("field-weights_by_projection_year")`)
	var ok bool
	e.js(saveClick, &ok)
	if !ok {
		var at string
		e.js(`[...document.querySelectorAll(".errtext, .banner.bad")].map((x) => x.textContent).join(" / ")`, &at)
		t.Fatalf("not saved: %s", at)
	}
	e.wait(`!document.querySelector(".banner.bad")`)
	raw, _ := os.ReadFile(file)
	m := map[string]any{}
	if err := yaml.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	if m["targets_by_projection_year"] != nil || m["targets"] == nil || m["weights"] != nil {
		t.Errorf("after removing the targets' rows:\n%s", raw)
	}
	if steps, _ := m["weights_by_projection_year"].([]any); len(steps) != 2 {
		t.Errorf("the mix schedule changed:\n%s", raw)
	}
	if tg, _ := m["targets"].(map[string]any); len(tg) != 3 || tg["medium"] != 0.4 {
		t.Errorf("targets:\n%s", raw)
	}
	e.noErrors("later-year schedules")
}

// One bucket per bond builds the Target mix from What it buys: a bucket per
// bond, shortest first, its rating, a band from 0 to its term, its share as
// the target; the file saves (and so loads). A target 10 points from its
// bond's share shows the disagreement note.
func TestStrategyPerBond(t *testing.T) {
	e, file := strategyModel(t, "mix", mixStrategy)
	e.open("/strategy/mix")
	e.wait(`!!document.getElementById("per-bond")`)
	var label string
	e.js(`document.getElementById("per-bond").textContent`, &label)
	if label != "One bucket per bond, targets as in What it buys" {
		t.Errorf("the shortcut reads %q", label)
	}
	e.clickSel("#per-bond")
	e.dialogNext("one per bond")
	e.wait(`!!document.querySelector('#buckets-table tr[data-bucket="corp_aa_30y"]')`)
	var rows, total string
	e.js(`[...document.querySelectorAll("#buckets-table tbody tr")].map((r) => [r.dataset.bucket, r.querySelector('input[aria-label^="Ratings of"]').value,
		r.querySelector('input[aria-label^="Term to of"]').value, r.querySelector('input[aria-label^="Target of"]').value].join(" ")).join(", ")`, &rows)
	if rows != "corp_bbb_5y BBB 5 0.3, float_3m_5y A 5 0, corp_a_10y A 10 0.4, corp_aa_30y AA 30 0.3" {
		t.Errorf("buckets %q", rows)
	}
	e.js(`document.getElementById("targets-total").textContent`, &total)
	if total != "Targets add up to 100%" {
		t.Errorf("total %q", total)
	}
	var ok bool
	e.js(saveClick, &ok)
	if !ok {
		var at string
		e.js(`[...document.querySelectorAll(".errtext, .banner.bad")].map((x) => x.textContent).join(" / ")`, &at)
		t.Fatalf("not saved: %s", at)
	}
	e.wait(`!document.querySelector(".banner.bad")`)
	raw, _ := os.ReadFile(file)
	m := map[string]any{}
	yaml.Unmarshal(raw, &m)
	if bs, _ := m["buckets"].([]any); len(bs) != 4 {
		t.Errorf("buckets:\n%s", raw)
	}
	var note bool
	e.js(`!document.getElementById("mix-note").classList.contains("hidden")`, &note)
	if note {
		t.Error("the note shows with targets equal to the shares")
	}
	e.typeIn(`input[aria-label="Target of corp_aa_30y"]`, "0.4")
	e.js(`!document.getElementById("mix-note").classList.contains("hidden")`, &note)
	if !note {
		t.Error("no note with a target 10 points from its share")
	}
	var text string
	e.js(`document.getElementById("mix-note").textContent`, &text)
	if text != "New money and the target mix disagree: in other months the portfolio drifts toward What it buys, and each rebalancing brings it back." {
		t.Errorf("note %q", text)
	}
	e.noErrors("one bucket per bond")
}

func TestStrategySBACategoryReportingGate(t *testing.T) {
	e := starterModel(t)
	projection := filepath.Join(e.td, "e2e_projection.yaml")
	original, err := os.ReadFile(projection)
	if err != nil {
		t.Fatal(err)
	}
	open := func() {
		e.open("/home")
		e.open("/strategy/starter_fixed")
		e.wait(`!!document.querySelector('#buys-table tr[data-row="corp_a_10y"]')`)
	}
	assertOff := func() {
		t.Helper()
		var headers []string
		e.js(`[...document.querySelectorAll('#buys-table thead th')].map(x=>x.textContent)`, &headers)
		if strings.Join(headers, "|") != "Name|Term (years)|Rating|Coupons a year|Coupon|Spread|Sector|Share|" {
			t.Fatalf("reporting-off table changed: %v", headers)
		}
		var unchanged bool
		e.js(`document.querySelectorAll('select[aria-label^="SBA category of "]').length===0 && !document.querySelector('.strategy-page').textContent.includes('SBA category') && document.querySelector('#buys-table tr[data-row="corp_a_10y"]').children.length===9 && document.querySelector('#buys-table .cashrow td[colspan]').colSpan===6`, &unchanged)
		if !unchanged {
			t.Fatal("SBA reporting controls or empty columns leaked while off")
		}
		var hiddenSearch bool
		e.js(`(async()=>{const {api}=await import('/api.js');const index=await api.searchIndex();return !index.entries.some(x=>x.kind==='field'&&x.title==='What it buys'&&x.haystack.includes('sba category'))})()`, &hiddenSearch)
		if !hiddenSearch {
			t.Fatal("gated purchase category leaked through global search")
		}
	}
	open()
	assertOff()
	// A genuine reporting flag, with an empty setup, enables the optional UI.
	// It supplies no eligibility assumptions or financial inputs.
	if err := os.WriteFile(filepath.Join(e.td, "reporting_gate_setup.yaml"), []byte("format_version: 1\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(projection, append(append([]byte{}, original...), []byte("\nvaluations: [{name: v, file: reporting_gate_setup.yaml}]\n")...), 0644); err != nil {
		t.Fatal(err)
	}
	open()
	e.wait(`document.querySelectorAll('#buys-table thead th').length===10 && !!document.querySelector('select[aria-label="SBA category of corp_a_10y"]')`)
	var blank bool
	e.js(`[...document.querySelectorAll('select[aria-label^="SBA category of "]')].every(x=>x.value==='')`, &blank)
	if !blank {
		t.Fatal("purchase category was inferred when reporting enabled")
	}
	e.act(`(()=>{const x=document.querySelector('select[aria-label="SBA category of corp_a_10y"]');x.value='approval';x.dispatchEvent(new Event('change',{bubbles:true}));return true})()`)
	e.clickSel("#btnSave")
	e.wait(`document.getElementById('unsaved').classList.contains('hidden')`)
	open()
	e.wait(`document.querySelector('select[aria-label="SBA category of corp_a_10y"]')?.value==='approval'`)
	// Existing tagged data never overrides reporting OFF, and an unrelated
	// edit must preserve that hidden explicit value.
	if err := os.WriteFile(projection, original, 0644); err != nil {
		t.Fatal(err)
	}
	open()
	assertOff()
	e.act(`(()=>{const x=document.querySelector('input[aria-label="Term of corp_a_10y"]');x.value='11';x.dispatchEvent(new Event('input',{bubbles:true}));return true})()`)
	e.clickSel("#btnSave")
	e.wait(`document.getElementById('unsaved').classList.contains('hidden')`)
	raw, err := os.ReadFile(filepath.Join(e.td, "strategies/starter_fixed.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var saved struct {
		Templates []struct {
			Name     string  `yaml:"name"`
			Category *string `yaml:"sba_category"`
			Term     float64 `yaml:"term_years"`
		} `yaml:"templates"`
	}
	if err := yaml.Unmarshal(raw, &saved); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, template := range saved.Templates {
		if template.Name == "corp_a_10y" {
			found = true
			if template.Category == nil || *template.Category != "approval" || template.Term != 11 {
				t.Fatalf("hidden tag lost on unrelated save: %+v", template)
			}
		} else if template.Category != nil {
			t.Fatalf("tag inferred for another purchase: %+v", template)
		}
	}
	if !found {
		t.Fatal("purchase template disappeared")
	}
	open()
	assertOff()
	e.noErrors("SBA purchase category reporting gate")
}

// Clearing a share and the cash minimum writes removals in the child
// without changing the base. The removed share is not included in the
// total on reopen.
func TestStrategyInheritedValuesCleared(t *testing.T) {
	e, child := strategyModel(t, "edited", "format_version: 3\nextends: base.yaml\n")
	base := filepath.Join(filepath.Dir(child), "base.yaml")
	const fixed = `format_version: 3
kind: invest_new_money
shortfall: sell_shortest
weights: {corp_a_10y: 0.6, corp_bbb_5y: 0.4}
templates:
  - {name: corp_a_10y, term_years: 10, frequency: 2, rating: A, spread: 0.01}
  - {name: corp_bbb_5y, term_years: 5, frequency: 2, rating: BBB, spread: 0.02}
cash: {rate: {rate: 0.02}, minimum_pct: 0.01}
`
	if err := os.WriteFile(base, []byte(fixed), 0o644); err != nil {
		t.Fatal(err)
	}
	e.open("/strategy/edited")
	e.wait(`document.querySelector('input[aria-label="Share of corp_bbb_5y"]')?.value === "0.4"`)
	e.typeIn(`input[aria-label="Minimum cash share"]`, "")
	e.typeIn(`input[aria-label="Share of corp_bbb_5y"]`, "")
	e.typeIn(`input[aria-label="Share of corp_a_10y"]`, "1")
	if msg := e.saveDocument(child); msg != "" {
		t.Fatal(msg)
	}
	e.open("/assets/strategies")
	e.open("/strategy/edited")
	e.wait(`document.querySelector('input[aria-label="Share of corp_a_10y"]')?.value === "1"`)
	e.wait(`document.querySelector('input[aria-label="Share of corp_bbb_5y"]')?.value === "" &&
		document.querySelector('input[aria-label="Minimum cash share"]')?.value === ""`)
	if got, err := os.ReadFile(base); err != nil || string(got) != fixed {
		t.Fatalf("base file changed: %s (%v)", got, err)
	}
	e.noErrors("inherited strategy after clearing values")
}

func TestStrategyLaterYearsKeepTheirDigits(t *testing.T) {
	e, path := strategyModel(t, "wide_years", laterStrategy)
	e.open("/strategy/wide_years")
	const input = "#field-weights_by_projection_year input[aria-label='From year of change "
	e.typeIn(input+"1']", "9007199254740993")
	e.clickSel("#later-mix-add")
	e.wait(`document.querySelector("#field-weights_by_projection_year input[aria-label='From year of change 2']")?.value === "9007199254740994"`)
	e.save()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Steps []struct {
			Year int64 `yaml:"from_year"`
		} `yaml:"weights_by_projection_year"`
	}
	if err := yaml.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	if len(file.Steps) != 3 || file.Steps[1].Year != 9007199254740993 || file.Steps[2].Year != 9007199254740994 {
		t.Fatalf("wrong years saved:\n%s", raw)
	}
	e.open("/assets/strategies")
	e.open("/strategy/wide_years")
	e.wait(`document.querySelector("#field-weights_by_projection_year input[aria-label='From year of change 1']")?.value === "9007199254740993"`)
	e.noErrors("exact strategy years")
}
