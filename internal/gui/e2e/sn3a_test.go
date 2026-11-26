//go:build e2e

package e2e

import (
	"bytes"
	"context"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// SN3a: an asset stress on the class and portfolio pages, a strategy in a
// sensitivity and a financials override.

// sn3aEnv is a starter example (testdata/examples_legacy/<folder>) whose run names
// its sensitivities file, with the sensitivities reqs (createSensitivity's
// requests, JSON) made through the API.
func sn3aEnv(t *testing.T, folder string, reqs ...string) (*env, string) {
	t.Helper()
	e, model := newStarterEnv(t, folder)
	run := filepath.Join(model, "e2e_run.yaml")
	raw, _ := os.ReadFile(run)
	os.WriteFile(run, append(raw, []byte("sensitivities: sensitivities.yaml\n")...), 0o644)
	e.open("/sensitivities/all")
	for _, r := range reqs {
		var ok bool
		e.js(`(async () => { const { api } = await import("./api.js"); const r = await api.createSensitivity(`+r+`); return r.ok; })()`, &ok)
		if !ok {
			t.Fatalf("create %s failed", r)
		}
	}
	return e, model
}

// stressRoute is a stress's page: portfolio "" every portfolio; section
// a portfolio section's id or "class/<type>/<section>".
func stressRoute(name, portfolio, section string) string {
	r := "/sensitivity/" + url.PathEscape(name)
	if portfolio == "" {
		r += "/portfolios"
	} else {
		r += "/portfolio/" + url.PathEscape(portfolio)
	}
	if section != "" {
		r += "/" + section
	}
	return r
}

// openStress opens a stress's page and waits for it drawn.
func (e *env) openStress(name, portfolio, section string) {
	e.t.Helper()
	e.open(stressRoute(name, portfolio, section))
	e.wait(`!!document.getElementById("page-title") && !!document.querySelector("#sens-head") && !!document.querySelector(".kpage")`)
}

// tinted are the page's tinted fields (the sensitivity changes them).
func (e *env) tinted() []string {
	var out []string
	e.js(`[...document.querySelectorAll(".kpage .num.linked")].map((n) => n.dataset.field || n.textContent)`, &out)
	return out
}

// The ALM starter: an every-portfolio stress with Default rate Scale ×
// 1.5 saves {times: 1.5} and nothing else; the page is the class page's
// frame and index (crumb, index head, class types), nothing tinted while
// untouched, no holdings section; Base reads the classes' value.
func TestSN3aEveryPortfolioScale(t *testing.T) {
	e, model := sn3aEnv(t, "alm", `{name: "spreads_up", all_portfolios: true}`)
	file := filepath.Join(model, "sens", "all_portfolios_spreads_up.yaml")
	before, _ := os.ReadFile(file)
	e.openStress("spreads_up", "", "class/bonds/credit")
	const rate = "[id='field-defaults.rate']"
	e.wait(`!!document.querySelector("` + rate + ` .num[data-source=base]")`)
	var p struct {
		Crumb, Head, Base, Title string
		Rail                     []string
		Old                      int
	}
	e.js(`({ Crumb: document.getElementById("page-crumb").textContent, Head: document.getElementById("sens-head").textContent,
		Base: document.querySelector("`+rate+` .num").textContent, Title: document.getElementById("page-title").textContent,
		Rail: [...document.querySelectorAll("#rail nav.list a")].map((a) => a.textContent),
		Old: document.querySelectorAll(".kpage .opmode, .kpage .unset, .kpage .operand, .kpage textarea, .kpage .banner").length })`, &p)
	if p.Crumb != "Sensitivities › spreads_up › Every portfolio › Bonds › Credit" || p.Title != "Credit" || !strings.Contains(p.Head, "Every portfolio") {
		t.Errorf("frame: crumb %q, title %q, head %q", p.Crumb, p.Title, p.Head)
	}
	if strings.Join(p.Rail, "|") != "Ratings and defaults|Sales|Bonds|Calls|Credit|Investment expenses" {
		t.Errorf("index %v", p.Rail)
	}
	if !strings.Contains(p.Base, "varies by rating") || p.Old != 0 || len(e.tinted()) != 0 {
		t.Errorf("Base %q, old controls %d, tinted %v", p.Base, p.Old, e.tinted())
	}
	e.screenshot("sn3a_every_credit")
	// Untouched: Save leaves the file as it was.
	var saved bool
	e.js(saveClick, &saved)
	if after, _ := os.ReadFile(file); string(after) != string(before) {
		t.Errorf("an untouched save wrote:\n%s", after)
	}
	e.sensPick(rate, "scale")
	e.wait(`!!document.querySelector("` + rate + ` .num input")`)
	e.typeIn(rate+" .num input", "1.5")
	e.js(saveClick, &saved)
	if !saved {
		t.Fatal("not saved")
	}
	if got := sensKeys(t, file); got != "format_version: 3|defaults:|rate: {times: 1.5}" {
		t.Errorf("the file: %s", got)
	}
	if got := e.tinted(); len(got) != 1 {
		t.Errorf("tinted %v", got)
	}
	// Base again (asked first: the scale is dropped): back as it was.
	e.sensPick(rate, "base")
	e.wait(`!!document.querySelector("dialog .dfoot .primary")`)
	e.js(`document.querySelector("dialog .dfoot .primary").click()`, nil)
	e.wait(`!!document.querySelector("` + rate + ` .num[data-source=base]")`)
	e.js(saveClick, &saved)
	if got := sensKeys(t, file); got != "format_version: 3" {
		t.Errorf("Base wrote: %s", got)
	}
	e.noErrors("SN3a every portfolio")
}

// The coverage starter, a stress on its one portfolio (five class types):
// the index lists each type, no holdings section; a key one type takes is
// left alone on the others, the row's tooltip naming them as the run log
// does; Base reads each class's own where they differ; a class feature
// switched Off; the multiplier by projection year on Base.
func TestSN3aPortfolioTypes(t *testing.T) {
	e, model := sn3aEnv(t, "assets_coverage", `{name: "up", portfolios: ["coverage"]}`)
	file := filepath.Join(model, "sens", "coverage_up.yaml")
	e.openStress("up", "coverage", "")
	var rail []string
	e.js(`[...document.querySelectorAll("#rail nav.list a")].map((a) => a.textContent)`, &rail)
	if strings.Join(rail, "|") != "Ratings and defaults|Sales|Bonds|Commercial mortgage loans|CMBS|CLO|ABS" {
		t.Errorf("index %v", rail)
	}
	// Each type's sections: no Holdings, Current balances or
	// Classification, no holdings row.
	for _, typ := range []string{"bonds", "cml", "cmbs", "clo", "abs"} {
		e.openStress("up", "coverage", "class/"+typ+"/credit")
		var p struct {
			Rail     []string
			Holdings int
			Tinted   []string
		}
		e.js(`({ Rail: [...document.querySelectorAll("#rail nav.list a.sub")].map((a) => a.textContent), Holdings: document.querySelectorAll(".kpage [data-inforce], .kpage [data-crumb]").length })`, &p)
		if slices.Contains(p.Rail, "Holdings") || slices.Contains(p.Rail, "Current balances") || slices.Contains(p.Rail, "Classification") || p.Holdings != 0 {
			t.Errorf("%s: sections %v, holdings rows %d", typ, p.Rail, p.Holdings)
		}
		if got := e.tinted(); len(got) != 0 {
			t.Errorf("%s: tinted while untouched %v", typ, got)
		}
		e.screenshot("sn3a_" + typ + "_credit")
	}
	// The net default rate differs by class: each class's own, its
	// tooltip naming each one; on the later types a row leading to it.
	e.openStress("up", "coverage", "class/bonds/credit")
	var base, title string
	e.js(`document.querySelector("[id='field-defaults.rate'] .num").textContent`, &base)
	e.js(`(document.querySelector("[id='field-defaults.rate'] .num .sbase, [id='field-defaults.rate'] .num [title]") || {}).title || ""`, &title)
	if !strings.Contains(base, "each class's own") || !strings.Contains(title, "Commercial mortgage loans") {
		t.Errorf("Base %q, tooltip %q", base, title)
	}
	// The portfolio's default method, read only, as the portfolio has it
	// (P3), before any save.
	var method string
	e.js(`document.querySelector("[data-elsewhere='defaults.method']").textContent`, &method)
	if !strings.Contains(method, "Comes off the balance") {
		t.Errorf("Defaulted principal %q", method)
	}
	e.openStress("up", "coverage", "class/cml/credit")
	var moved string
	e.js(`(document.querySelector("[data-elsewhere='defaults.rate']") || {}).textContent || ""`, &moved)
	if !strings.Contains(moved, "Bonds › Credit") {
		t.Errorf("CML's default rate row: %q", moved)
	}
	// The prepayment rate: mortgage loans only, the tooltip says so.
	e.openStress("up", "coverage", "class/cml/prepayments")
	const cpr = "[id='field-prepayment.cpr']"
	e.wait(`!!document.querySelector("` + cpr + ` .num[data-source=base]")`)
	var takers string
	e.js(`(document.querySelector("`+cpr+` [data-takers]") || {}).dataset?.takers || ""`, &takers)
	if takers != "Commercial mortgage loans; not Bonds, CMBS tranches, CLO tranches, ABS tranches" {
		t.Errorf("takers %q", takers)
	}
	e.screenshot("sn3a_cml_prepayments")
	e.sensPick(cpr, "scale")
	e.wait(`!!document.querySelector("` + cpr + ` .num input")`)
	e.typeIn(cpr+" .num input", "1.2")
	var saved bool
	e.js(saveClick, &saved)
	if got := sensKeys(t, file); !strings.Contains(got, "prepayment:|cpr: {times: 1.2}") {
		t.Errorf("the file: %s", got)
	}
	var note string
	e.js(`(document.getElementById("sens-note") || {}).textContent || ""`, &note)
	if !strings.HasPrefix(note, "A class that does not take an input is left alone (") || !strings.Contains(note, takers) {
		t.Errorf("note %q", note)
	}
	// The run leaves the other classes alone and says so, class by class,
	// as the tooltip does.
	run := filepath.Join(model, "e2e_run.yaml")
	rf, err := runner.LoadRunFile(run)
	if err != nil {
		t.Fatal(err)
	}
	o := rf.Options(run)
	var logBuf bytes.Buffer
	o.Out, o.SensitivitiesRun, o.Log = t.TempDir(), []string{"up"}, &logBuf
	if err := runner.Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	log := logBuf.String()
	not := strings.Split(strings.SplitN(takers, "; not ", 2)[1], ", ")
	for _, c := range not {
		if !strings.Contains(log, "portfolio coverage class "+c+": prepayment not applied") {
			t.Errorf("the run log does not leave %s alone:\n%s", c, log)
		}
	}
	if strings.Contains(log, "class Commercial mortgage loans: prepayment not applied") {
		t.Error("the run log leaves the mortgage loans alone")
	}
	// The balloon extension (on for the mortgage loans, off for the CMBS):
	// Base says so; Off is not offered, saying why (a stress cannot remove
	// a class's extension: the loader takes no blank extension).
	e.openStress("up", "coverage", "class/cml/principal")
	e.wait(`!!document.querySelector(".kpage [data-sens-switch]")`)
	var sw struct {
		Text, Off string
		Disabled  bool
	}
	e.js(`(() => { const b = document.querySelector(".kpage [data-sens-switch]"), off = b.querySelector("label[data-switch=off]");
		return { Text: b.textContent, Off: off.title, Disabled: off.previousElementSibling.disabled }; })()`, &sw)
	if !strings.Contains(sw.Text, "Base · on for 1 of 2") || !sw.Disabled || !strings.HasPrefix(sw.Off, "A stress cannot turn the balloon extension off") {
		t.Errorf("switch %+v", sw)
	}
	e.screenshot("sn3a_cml_principal")
	e.noErrors("SN3a portfolio types")
}

// A table on a class input opens read only from a stress; "Change it in
// this sensitivity" copies it into the sensitivity's folder and the stress
// reads the copy (P9).
func TestSN3aClassTableCopied(t *testing.T) {
	e, model := sn3aEnv(t, "alm", `{name: "up", portfolios: ["starter"]}`)
	os.WriteFile(filepath.Join(model, "assets", "expense.csv"), []byte("rating,value\nA,0.001\nBBB,0.002\nAA,0.001\nAAA,0.001\nBB,0.003\n"), 0o644)
	class := filepath.Join(model, "assets", "bonds_assumptions.yaml")
	raw, _ := os.ReadFile(class)
	os.WriteFile(class, []byte(strings.Replace(string(raw), "investment_expense: 0.0010", "investment_expense: {from_table: expense.csv}", 1)), 0o644)
	before := baseSums(t, model)
	file := filepath.Join(model, "sens", "starter_up.yaml")
	e.openStress("up", "starter", "class/bonds/expenses")
	e.wait(`!!document.querySelector("[id='field-investment_expense'] .num[data-source=base]")`)
	e.open(stressRoute("up", "starter", "class/bonds/expenses/table:investment_expense"))
	e.wait(`!!document.querySelector("[data-sens-base-table]")`)
	e.screenshot("sn3a_base_table")
	e.clickSel("[data-sens-copy]")
	e.wait(`!document.querySelector("[data-sens-base-table]") && !!document.querySelector(".ktablepage")`)
	var saved bool
	e.js(saveClick, &saved)
	if got := sensKeys(t, file); !strings.Contains(got, "tables/") {
		t.Errorf("the stress does not read the copy: %s", got)
	}
	if copies, _ := filepath.Glob(filepath.Join(model, "sens", "tables", "*.csv")); len(copies) != 1 {
		t.Errorf("copies %v", copies)
	}
	after := baseSums(t, model)
	for k, v := range before {
		if after[k] != v {
			t.Errorf("a base file changed: %s", k)
		}
	}
	e.noErrors("SN3a class table")
}

// A strategy in a sensitivity: the row's dropdown (another of the model's
// strategies, none, a variant, Base), and a variant in sensitivity mode
// on the strategy's sections: source fields on Base, a number changed,
// a bond of its list changed making the list the variant's own; no
// banner, back link, plain box or text area.
func TestSN3aStrategy(t *testing.T) {
	e, model := sn3aEnv(t, "alm", `{name: "hold", strategy: "none"}`)
	sp := filepath.Join(model, "sensitivities.yaml")
	e.open("/sensitivity/hold/strategy")
	e.wait(`!!document.getElementById("sens-strategy")`)
	var small string
	e.js(`document.querySelector("#sens-strategy [data-strategy-change]").textContent`, &small)
	if small != "starter_fixed → None (hold, keep cash in cash)" {
		t.Errorf("row %q", small)
	}
	e.screenshot("sn3a_strategy_row")
	// A variant of the projection's: its file, and its sections.
	e.js(`(() => { const s = document.querySelector("#sens-strategy select"); s.value = "*variant"; s.dispatchEvent(new Event("change")); return true; })()`, nil)
	e.wait(`location.hash.startsWith("#/sensitivity/hold/strategy/") && !!document.querySelector(".kpage") && !!document.querySelector("#sens-strategy") && document.querySelector("#sens-strategy").dataset.strategy === "*variant"`)
	if raw, _ := os.ReadFile(sp); !strings.Contains(string(raw), "strategy: sens/strategy_hold.yaml") {
		t.Errorf("sensitivities:\n%s", raw)
	}
	variant := filepath.Join(model, "sens", "strategy_hold.yaml")
	before, _ := os.ReadFile(variant)
	old := `document.querySelectorAll(".kpage textarea, .kpage .help, #main .banner, #main a.back, .kpage input:not([type=radio]):not(.num input)").length`
	for _, sec := range []string{"kind", "buys", "cash", "short", "file", "trading", "spreads", "costs", "sales"} {
		e.open("/sensitivity/hold/strategy/" + sec)
		e.wait(`!!document.querySelector(".kpage") && document.getElementById("page-title").textContent !== ""`)
		var n int
		e.js(old, &n)
		if n != 0 || len(e.tinted()) != 0 {
			t.Errorf("%s: %d old controls, tinted %v", sec, n, e.tinted())
		}
		// The strategy page's words, never the engine's values (P10).
		var text string
		e.js(`document.querySelector(".kpage").textContent + [...document.querySelectorAll(".kpage option")].map((o) => o.textContent).join("|")`, &text)
		for _, raw := range []string{"invest_new_money", "target_mix", "Invest_new_money", "Target_mix", "invest new money by", "sell shortest", "sell pro rata", "Mbs", "Cmbs"} {
			if strings.Contains(text, raw) {
				t.Errorf("%s reads the engine's %q", sec, raw)
			}
		}
		if want := map[string]string{"kind": "Invest new money by weight", "short": "Sell the shortest first", "buys": "Corporate"}[sec]; want != "" && !strings.Contains(text, want) {
			t.Errorf("%s lacks %q", sec, want)
		}
	}
	var saved bool
	e.js(saveClick, &saved)
	if after, _ := os.ReadFile(variant); string(after) != string(before) {
		t.Errorf("an untouched save wrote:\n%s", after)
	}
	// A number: Value, typed, saved alone.
	e.open("/sensitivity/hold/strategy/trading")
	const minTrade = "[id='field-min_trade']"
	e.wait(`!!document.querySelector("` + minTrade + ` .num[data-source=base]")`)
	e.sensPick(minTrade, "value")
	e.wait(`!!document.querySelector("` + minTrade + ` .num input")`)
	e.typeIn(minTrade+" .num input", "5000")
	e.js(saveClick, &saved)
	if got := sensKeys(t, variant); !strings.HasSuffix(got, "min_trade: 5000") || strings.Contains(got, "templates") {
		t.Errorf("variant: %s", got)
	}
	e.screenshot("sn3a_strategy_variant")
	// A bond's term: the list becomes the variant's own, said once.
	e.open("/sensitivity/hold/strategy/buys")
	const term = "[data-item-groups=templates] [data-row='term_years']"
	e.wait(`!!document.querySelector("` + term + ` .num[data-source=base]")`)
	e.sensPick(term, "value")
	e.wait(`!!document.querySelector("` + term + ` .num input")`)
	e.typeIn(term+" .num input", "7")
	e.js(saveClick, &saved)
	if got := sensKeys(t, variant); !strings.Contains(got, "templates:") || !strings.Contains(got, "term_years: 7") {
		t.Errorf("variant: %s", got)
	}
	e.open("/sensitivity/hold/strategy/buys")
	e.wait(`!!document.querySelector("[data-sens-list]")`)
	// Base on the row: the key left out, never the projection's own name
	// or none (P6); naming nothing else, the sensitivity keeps an
	// every-product file of its format version only.
	e.js(`(() => { const s = document.querySelector("#sens-strategy select"); s.value = "\u0000base"; s.dispatchEvent(new Event("change")); return true; })()`, nil)
	e.wait(`!!document.querySelector("#sens-strategy") && document.querySelector("#sens-strategy").dataset.strategy === "base"`)
	if raw, _ := os.ReadFile(sp); strings.Contains(string(raw), "strategy:") || !strings.Contains(string(raw), "all_lines: sens/all_hold.yaml") {
		t.Errorf("Base wrote:\n%s", raw)
	}
	e.noErrors("SN3a strategy")
}

// A financials override: its sections on the product page's frame, the
// earned rate's Add + −0.01 saved as {plus: -0.01}.
func TestSN3aFinancialsAdd(t *testing.T) {
	e, model := sn3aEnv(t, "alm", `{name: "nier_down", financials: true}`)
	file := filepath.Join(model, "sens", "financials_nier_down.yaml")
	// The base on a fixed rate, 4.5%.
	fin := filepath.Join(model, "financials.yaml")
	raw, _ := os.ReadFile(fin)
	os.WriteFile(fin, []byte(strings.Replace(string(raw), "investment_income: asset_portfolio", "investment_income: nier\nnier: 0.045", 1)), 0o644)
	e.open("/sensitivity/nier_down/financials")
	e.wait(`!!document.querySelector("[id='field-nier'] .num[data-source=base]")`)
	var crumb string
	e.js(`document.getElementById("page-crumb").textContent`, &crumb)
	if crumb != "Sensitivities › nier_down › Financial statements › Investment income" {
		t.Errorf("crumb %q", crumb)
	}
	e.sensPick("[id='field-nier']", "add")
	e.wait(`!!document.querySelector("[id='field-nier'] .num input")`)
	e.typeIn("[id='field-nier'] .num input", "-0.01")
	var saved bool
	e.js(saveClick, &saved)
	if got := sensKeys(t, file); !strings.Contains(got, "nier: {plus: -0.01}") {
		t.Errorf("the override: %s", got)
	}
	e.screenshot("sn3a_financials_add")
	// The earned rate by product: a row per line, each on Base; a Value
	// typed on one writes that line only.
	const fda = "[data-by-line] [data-part='fda']"
	e.wait(`!!document.querySelector("` + fda + ` .num[data-source=base]")`)
	var label string
	e.js(`/Earned rate by product/.test(document.querySelector(".kpage").textContent) ? "ok" : ""`, &label)
	if label != "ok" {
		t.Error("no Earned rate by product group")
	}
	e.sensPick(fda, "value")
	e.wait(`!!document.querySelector("` + fda + ` .num input")`)
	e.typeIn(fda+" .num input", "0.03")
	e.js(saveClick, &saved)
	if got := sensKeys(t, file); !strings.Contains(got, "nier_by_line: {fda: 0.03}") {
		t.Errorf("the override: %s", got)
	}
	// The list's link (#/doc/financials/<file>) lands here.
	e.open("/doc/financials/" + enc(file))
	e.wait(`location.hash.startsWith("#/sensitivity/nier_down/financials")`)
	e.noErrors("SN3a financials")
}

// A stress's pages never write a file the base reads (P9), and an
// untouched save writes nothing: every section of a portfolio's stress and
// of the every-portfolio file walked, each pick-one control clicked, each
// saved.
func TestSN3aNoBaseFileWritten(t *testing.T) {
	e, model := sn3aEnv(t, "assets_coverage", `{name: "every", all_portfolios: true}`, `{name: "up", portfolios: ["coverage"]}`, `{name: "variant", strategy_variant: true}`, `{name: "fin", financials: true}`)
	before := baseSums(t, model)
	for _, c := range []struct{ name, portfolio string }{{"every", ""}, {"up", "coverage"}, {"variant", "*strategy"}, {"fin", "*financials"}} {
		var secs []string
		route := func(sec string) string { return stressRoute(c.name, c.portfolio, sec) }
		switch c.portfolio {
		case "*strategy", "*financials":
			kind := c.portfolio[1:]
			route = func(sec string) string { return "/sensitivity/" + c.name + "/" + kind + "/" + sec }
			e.js(`(async () => { const { api } = await import("./api.js"); const r = await api.`+kind+`Layout(); return r.layout.sections.map((s) => s.id); })()`, &secs)
		default:
			e.js(`(async () => { const { api } = await import("./api.js"); const r = await api.stressLayout(`+jsString(c.name)+`, `+jsString(c.portfolio)+`, ""); return r.layout.sections.map((s) => s.id.includes(".") ? "class/" + s.id.replace(".", "/") : s.id); })()`, &secs)
		}
		for _, sec := range secs {
			e.open(route(sec))
			e.wait(`!!document.getElementById("page-title") && !!document.querySelector("#sens-head") && !!document.querySelector(".kpage")`)
			if got := e.tinted(); len(got) != 0 {
				t.Errorf("%s %s: tinted while untouched %v", c.name, sec, got)
			}
			e.js(`(async () => {
				const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
				const labels = [...document.querySelectorAll(".kpage .seg label")].filter((l) => !l.dataset.segBase && !(l.previousElementSibling || {}).checked);
				for (const l of labels.slice(0, 12)) {
					if (!l.isConnected) continue;
					l.click();
					await sleep(80);
					const d = document.querySelector("dialog");
					if (d) { const c = [...d.querySelectorAll("button")].find((b) => b.textContent === "Cancel"); if (c) c.click(); await sleep(50); }
				}
				return true; })()`, nil)
			var saved bool
			e.js(saveClick, &saved)
		}
	}
	after := baseSums(t, model)
	for k, v := range before {
		if after[k] != v {
			t.Errorf("a base file changed: %s", k)
		}
	}
	e.noErrors("SN3a no base file written")
}

// Sale priority on the kit (§2.2), alike on the portfolio page and a
// stress's: its rules a list, each rule a sub-page of source fields; on a
// stress each on Base until changed, a changed rule making the list the
// stress's own; no rules editor, text area or help paragraph.
func TestSN3aSalePriority(t *testing.T) {
	e, model := sn3aEnv(t, "assets_coverage", `{name: "up", portfolios: ["coverage"]}`)
	file := filepath.Join(model, "sens", "coverage_up.yaml")
	before, _ := os.ReadFile(file)
	old := `document.querySelectorAll(".kpage textarea, .kpage .vary-by, .kpage .help, .kpage select[aria-label^='Varies by']").length`
	for _, r := range []string{"/portfolio/coverage/sales", stressRoute("up", "coverage", "sales")} {
		e.open(r)
		e.wait(`document.querySelectorAll(".kpage [data-list=sale_priority] a.row").length === 3`)
		var p struct {
			Rows []string
			Old  int
		}
		e.js(`({ Rows: [...document.querySelectorAll(".kpage [data-list=sale_priority] a.row")].map((a) => a.textContent), Old: `+old+` })`, &p)
		if strings.Join(p.Rows, "|") != "Kind mortgagesTier 3›|Kind structuredTier 2›|Every other holdingTier 1›" || p.Old != 0 {
			t.Errorf("%s: rows %q, old controls %d", r, p.Rows, p.Old)
		}
	}
	e.screenshot("sn3a_sales")
	// A rule's page on the stress: each row on Base, nothing tinted.
	e.openStress("up", "coverage", "sales/0")
	const tier = "[data-row='value']"
	e.wait(`!!document.querySelector("` + tier + ` .num[data-source=base]")`)
	var kind string
	e.js(`document.querySelector("[data-row='kind'] .num").textContent`, &kind)
	if !strings.Contains(kind, "mortgages") || len(e.tinted()) != 0 {
		t.Errorf("kind %q, tinted %v", kind, e.tinted())
	}
	var saved bool
	e.js(saveClick, &saved)
	if after, _ := os.ReadFile(file); string(after) != string(before) {
		t.Errorf("an untouched save wrote:\n%s", after)
	}
	e.sensPick(tier, "value")
	e.wait(`!!document.querySelector("` + tier + ` .num input")`)
	e.typeIn(tier+" .num input", "4")
	e.js(saveClick, &saved)
	if got := sensKeys(t, file); !strings.Contains(got, "sale_priority:") || !strings.Contains(got, "mortgages") || !strings.Contains(got, "4") {
		t.Errorf("the stress: %s", got)
	}
	e.openStress("up", "coverage", "sales")
	e.wait(`!!document.querySelector("[data-sens-list]")`)
	e.screenshot("sn3a_sales_own")
	e.noErrors("SN3a sale priority")
}

// The ALM starter as it ships earns the asset portfolios' income and sets
// no earned rate: the financials override's NIER offers no Scale or Add
// (nothing to apply them to, P8), and Save with nothing typed is clean.
func TestSN3aFinancialsNoScaleOnBlank(t *testing.T) {
	e, model := sn3aEnv(t, "alm", `{name: "fin", financials: true}`)
	file := filepath.Join(model, "sens", "financials_fin.yaml")
	before, _ := os.ReadFile(file)
	e.open("/sensitivity/fin/financials/income")
	const nier = "[id='field-nier']"
	e.wait(`!!document.querySelector("` + nier + ` .num[data-source=base]")`)
	e.clickSel(nier + " .src")
	e.wait(`!!document.querySelector(".kmenu button[data-value='base']")`)
	var items []string
	e.js(`[...document.querySelectorAll(".kmenu button[data-value]")].map((b) => b.dataset.value)`, &items)
	for _, v := range items {
		if v == "scale" || v == "add" {
			t.Errorf("the menu offers %s over a blank base: %v", v, items)
		}
	}
	e.js(`(document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" })), true)`, nil)
	var saved bool
	e.js(saveClick, &saved)
	if after, _ := os.ReadFile(file); string(after) != string(before) {
		t.Errorf("an untouched save wrote:\n%s", after)
	}
	e.noErrors("SN3a financials blank base")
}

// The strategy row on a sensitivity that names no strategy (§3.2, P6): the
// kit's dropdown on Base, its choices the model's other strategies, none
// and a variant (never the projection's own, which Base is), no number
// box; the projection's own picked writes nothing.
func TestSN3aStrategyRowOnBase(t *testing.T) {
	e, model := sn3aEnv(t, "alm", `{name: "s", all_portfolios: true}`)
	sp := filepath.Join(model, "sensitivities.yaml")
	before, _ := os.ReadFile(sp)
	e.open("/sensitivity/s/strategy")
	e.wait(`!!document.querySelector("#sens-strategy select")`)
	var p struct {
		Options []string
		Base    bool
		Inputs  int
	}
	e.js(`({ Options: [...document.querySelectorAll("#sens-strategy select option")].map((o) => o.value), Base: document.querySelector("#sens-strategy select").dataset.sensChoice === "base",
		Inputs: document.querySelectorAll("#sens-strategy input").length })`, &p)
	if strings.Join(p.Options, "|") != "\u0000base|none|*variant" || !p.Base || p.Inputs != 0 {
		t.Errorf("row %+v", p)
	}
	e.screenshot("sn3a_strategy_row_base")
	// The projection's own strategy, asked for through the API, is Base.
	var ok bool
	e.js(`(async () => { const { api } = await import("./api.js"); const r = await api.sensStrategy({ name: "s", strategy: "starter_fixed" }); return r.ok; })()`, &ok)
	if after, _ := os.ReadFile(sp); !ok || strings.Contains(string(after), "strategy:") || string(after) != string(before) {
		t.Errorf("the projection's own wrote:\n%s", after)
	}
	e.noErrors("SN3a strategy row on Base")
}

// A variant's cash rate (§3.1, P5, P6): the scenario tenor is the kit's
// choice with Base first; a tenor picked writes the tenor alone (the
// file merges it over the base's rate), and on reopening it is tinted,
// the scale and spread still on Base.
func TestSN3aStrategyCashTenor(t *testing.T) {
	e, model := sn3aEnv(t, "alm", `{name: "v", strategy_variant: true}`)
	variant := filepath.Join(model, "sens", "strategy_v.yaml")
	e.open("/sensitivity/v/strategy/cash")
	const tenor = "[id='field-cash.rate'] [data-rate-part='tenor'] select"
	e.wait(`!!document.querySelector("` + tenor + `") && document.querySelector("` + tenor + `").dataset.sensChoice === "base"`)
	if got := e.tinted(); len(got) != 0 {
		t.Errorf("tinted while untouched %v", got)
	}
	e.js(`(() => { const s = document.querySelector("`+tenor+`"); s.value = [...s.options].map((o) => o.value).find((x) => x !== "3m" && !x.startsWith("\u0000")); s.dispatchEvent(new Event("change")); return true; })()`, nil)
	var saved bool
	e.js(saveClick, &saved)
	got := sensKeys(t, variant)
	if !saved || !strings.Contains(got, "cash:|rate: {tenor:") || strings.Contains(got, "scalar") || strings.Contains(got, "spread") {
		t.Errorf("saved %v: %s", saved, got)
	}
	e.open("/sensitivity/v/strategy/cash")
	e.wait(`!!document.querySelector("` + tenor + `")`)
	var p struct {
		Tenor  string
		Scalar string
	}
	e.js(`({ Tenor: document.querySelector("`+tenor+`").dataset.sensChoice, Scalar: document.querySelector("[id='field-cash.rate'] [data-rate-part='scalar'] .num").dataset.source })`, &p)
	if p.Tenor != "" || p.Scalar != "base" {
		t.Errorf("reopened: tenor %q (want changed), scale %q (want base)", p.Tenor, p.Scalar)
	}
	e.screenshot("sn3a_strategy_cash_tenor")
	e.noErrors("SN3a cash tenor")
}
