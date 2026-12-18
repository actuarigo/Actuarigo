//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

// Index strategies and the Fixed account on the kit (UI01_3b): the
// strategies list with a sub-page each, the new premium allocation, the
// Fixed account section under its own switch.

// kitStrategyLines are the products with the two sections: line, basis.
var kitStrategyLines = []struct{ line, basis, prefix string }{
	{"fia", "liability_assumptions_fia.yaml", "fixed_indexed_annuity."},
	{"iul", "liability_assumptions_iul.yaml", "indexed_universal_life."},
}

// strategyRows are the Index strategies list's rows: name and line.
func (e *env) strategyRows() [][2]string {
	e.t.Helper()
	var out [][2]string
	e.js(`[...document.querySelectorAll('[data-index-strategies] .klist a.row')].map(a => [a.dataset.item, (a.querySelector("small") || {}).textContent || ""])`, &out)
	return out
}

// shotDir is where the spec's screenshots go (mockups/UI/screens) when
// UI_SCREENS is set; E2E_SHOTS otherwise.
// The page is drawn 1040 wide (the mockups' width), the bar not sticking.
func (e *env) kitShot(name string) {
	dir := os.Getenv("UI_SCREENS")
	if dir == "" {
		dir = os.Getenv("E2E_SHOTS")
	}
	if dir == "" {
		return
	}
	e.js(`(() => { document.activeElement && document.activeElement.blur(); document.querySelectorAll(".toasts").forEach((t) => t.remove()); for (const el of document.querySelectorAll(".topbar, #strip, .strip, #rail")) el.style.position = "static"; return true; })()`, nil)
	var buf []byte
	if err := chromedp.Run(e.ctx, chromedp.EmulateViewport(1040, 900), chromedp.Sleep(150*time.Millisecond), chromedp.FullScreenshot(&buf, 90)); err == nil {
		os.MkdirAll(dir, 0o755)
		os.WriteFile(filepath.Join(dir, name+".png"), buf, 0o644)
	}
	chromedp.Run(e.ctx, chromedp.EmulateViewport(1280, 900))
}

// strategyScenarios is the projection the add-and-solve test opens: the
// e2e projection's FIA line on interest and index scenarios, so the page
// offers the index columns and the tenors.
const strategyScenarios = `valuation_date: 2026-01-31
horizon_years: 50
time_step: monthly
scenarios:
  interest: interest_scenarios_3.yaml
  index: index_scenarios.yaml
  run: 1
lines_of_business:
  - {name: fia, product: fia, inforce: modelpoints_fia.csv, inforce_layout: inforce/actuarigo_fia.yaml, assumptions: liability_assumptions_fia.yaml}
`

// Both products: the index lists Fixed account between Premiums and Index
// strategies; Index strategies' groups in order, a list row per index
// strategy with its line, Add strategy; the allocation grid lists every
// strategy, the fixed ones included; the IUL's account value bonus; a
// strategy's sub-page has its crumb, title, method's groups and the ⋯
// menu; Fixed account lists the fixture's two fixed strategies.
func TestIndexStrategiesPage(t *testing.T) {
	e := newEnv(t)
	for _, l := range kitStrategyLines {
		e.open("/product/" + l.line + "/strategies")
		e.wait(`!!document.querySelector("[data-index-strategies] .klist") && !!document.querySelector("[data-index-strategies] [data-readback] [data-words]")`)
		labels := e.indexLabels()
		i := slices.Index(labels, "Fixed account")
		if i < 1 || labels[i-1] != "Premiums" || labels[i+1] != "Index strategies" {
			t.Errorf("%s: the index %v", l.line, labels)
		}
		want := []string{"Strategies", "Allocation", "Hedging", "Balances", "Read-back"}
		if l.line == "iul" {
			want = []string{"Strategies", "Allocation", "Account value bonus", "Hedging", "Balances", "Read-back"}
		}
		if got := e.groupHeads(); !slices.Equal(got, want) {
			t.Errorf("%s: groups %v, want %v", l.line, got, want)
		}
		rows := e.strategyRows()
		var names []string
		for _, r := range rows {
			names = append(names, r[0])
		}
		if slices.Contains(names, "FIXED") || !slices.Contains(names, "SP500_CAP") || rows[0][1] != map[string]string{"fia": "Cap · SP500 · 12 months · cap 0.08 · Held", "iul": "Cap · SP500 · 12 months · cap 0.095 · Held"}[l.line] {
			t.Errorf("%s: rows %v", l.line, rows)
		}
		var keys []string
		e.js(`[...document.querySelectorAll('[data-row^="default_premium_allocation."]')].map(r => r.dataset.row.slice(27))`, &keys)
		if !slices.Contains(keys, "FIXED") || !slices.Contains(keys, "SP500_CAP") || len(keys) != len(rows)+2 {
			t.Errorf("%s: allocation keys %v", l.line, keys)
		}
		e.kitShot("UI01_3b_" + l.line + "_index_strategies")

		// A strategy's sub-page.
		e.clickSel(`[data-index-strategies] .klist a.row[data-item="SP500_CAP"]`)
		e.wait(`/\/strategies\/0$/.test(location.hash) && !!document.querySelector("[data-strategy=SP500_CAP]")`)
		var sub struct {
			Title, Crumb, Method string
			Groups               []string
			More                 bool
		}
		e.js(`({ Title: document.getElementById("page-title").textContent, Crumb: document.getElementById("page-crumb").textContent,
			Method: document.querySelector('select[aria-label=Method]').value, Groups: [...document.querySelectorAll("#main .kgroup > .gh")].map(g => g.textContent),
			More: !!document.querySelector("[data-page-more]") })`, &sub)
		if sub.Title != "SP500_CAP" || sub.Crumb != l.line+" › Index strategies › SP500_CAP" || sub.Method != "cap" || !sub.More ||
			!slices.Equal(sub.Groups, []string{"Crediting method", "Cap", "Participation", "Spread", "Floor and multiplier", "At renewal", "Balance", "Read-back"}) {
			t.Errorf("%s: the sub-page %+v", l.line, sub)
		}
		e.kitShot("UI01_3b_" + l.line + "_index_strategy")

		// Fixed account: on, the two fixed strategies listed.
		e.toSection("fixed")
		e.wait(`!!document.querySelector("[data-fixed-account] .klist")`)
		var fixed []string
		e.js(`[...document.querySelectorAll("[data-fixed-account] .klist a.row")].map(a => a.dataset.item)`, &fixed)
		var on bool
		e.js(`document.querySelector("[data-master=fixed_account] input").checked`, &on)
		if !on || !slices.Equal(fixed, []string{"FIXED", "FIXED_MKT"}) {
			t.Errorf("%s: fixed account on %v, %v", l.line, on, fixed)
		}
		e.noErrors("index strategies " + l.line)
	}
}

// A strategy added (cap, the first index column, 12 months), its cap
// schedule set, solved at renewal on an earned rate less a spread, saved
// and reopened: the file holds it, the page shows it. A monthly sum
// strategy's Solved is disabled, with its reason. Shares that don't add
// to 1 show the row's validation.
func TestIndexStrategyAddSolve(t *testing.T) {
	e := newEnvWith(t, strategyScenarios)
	l := kitStrategyLines[0]
	e.open("/product/fia/strategies")
	e.wait(`!!document.querySelector("[data-add-strategy]")`)
	e.clickSel("[data-add-strategy]")
	e.wait(`!!document.querySelector(".kstrat[data-strategy='']")`)
	var start struct{ Method, Index, First, Term, Title, Name string }
	e.js(`({ Name: document.querySelector("[data-field=Name] input").value, Method: document.querySelector("select[aria-label=Method]").value, Index: document.querySelector("select[aria-label=Index]").value,
		First: [...document.querySelector("select[aria-label=Index]").options].filter(o => !o.disabled && o.value !== "__fixed_growth").map(o => o.value)[0] || "",
		Term: document.querySelector("[data-field='Crediting term'] input").value, Title: document.getElementById("page-title").textContent })`, &start)
	// Nothing filled in but the kind: the term on its Default (12 months),
	// no index chosen, its blank said.
	var blank struct {
		Source, Default, IndexNote string
	}
	e.js(`({ Source: document.querySelector("[data-field='Crediting term']").dataset.source, Default: document.querySelector("[data-field='Crediting term'] input").placeholder,
		IndexNote: (document.querySelector('[data-row="index"] .lbl small') || {}).textContent || "" })`, &blank)
	if start.Method != "cap" || start.Index != "" || start.First == "" || start.Term != "" || !strings.HasPrefix(start.Title, "Strategy ") || start.Name != "" ||
		blank.Source != "default" || !strings.Contains(blank.Default, "12") || blank.IndexNote != "Blank: an index that never moves" {
		t.Errorf("a new strategy: %+v, %+v", start, blank)
	}
	var solveBlank struct{ Note, Checked string }
	e.typeIn("[data-field=Name] input", "NEW_CAP")
	e.pasteList("[data-row=cap_by_policy_year]", "0.07, 0.06")
	e.clickSel(`[data-row="renewal.solve"] label[data-value=cap]`)
	e.wait(`!!document.querySelector('[data-row="renewal.budget"]')`)
	e.js(`({ Note: (document.querySelector('[data-row="renewal.budget"] .lbl small') || {}).textContent || "", Checked: (document.querySelector('[data-row="renewal.budget"] input:checked') || {}).value || "" })`, &solveBlank)
	if solveBlank.Checked != "" || solveBlank.Note != "Blank: a budget of 0" {
		t.Errorf("solved with no budget typed: %+v, want none chosen and its blank said", solveBlank)
	}
	e.clickSel(`[data-row="renewal.budget"] label[data-value=earned]`)
	e.wait(`!!document.querySelector('[data-row="renewal.budget.target_spread"]')`)
	e.clickSel(`[data-row="renewal.budget.earned_rate"] label[data-value=net]`)
	e.wait(`!document.querySelector('select[aria-label="Earned rate tenor"]')`)
	e.typeIn(`[data-row="renewal.budget.target_spread"] input`, "0.02")
	e.typeIn(`[data-varied="renewal.guaranteed"] input`, "0.01")
	e.typeIn(`[data-varied="renewal.pricing.volatility"] input`, "0.17")
	var tenor string
	e.js(`(() => { const s = document.querySelector('select[aria-label="Risk-free rate"]'); s.value = [...s.options].find(o => !o.disabled && o.value && o.value !== "__rate").value; s.dispatchEvent(new Event("change")); return s.value; })()`, &tenor)
	e.wait(`document.getElementById("page-title").textContent === "NEW_CAP"`)
	e.kitShot("UI01_3b_fia_strategy_solved")
	e.save()
	txt := strategyText(t, filepath.Join(e.td, l.basis), "NEW_CAP")
	if strings.Contains(txt, "term_months") || strings.Contains(txt, "index:") {
		t.Errorf("the saved strategy fills in a blank:\n%s", txt)
	}
	for _, want := range []string{"method: cap", "cap_by_policy_year: [0.07, 0.06]", "solve: cap", "guaranteed: 0.01",
		"budget: {earned_rate: portfolio, target_spread: 0.02}", "volatility: 0.17", "risk_free: {tenor: " + tenor + "}"} {
		if !strings.Contains(txt, want) {
			t.Errorf("the saved strategy has no %q:\n%s", want, txt)
		}
	}
	// Reopened: the list row, then the sub-page as saved.
	e.open("/product/fia/strategies")
	e.wait(`!!document.querySelector('[data-index-strategies] a.row[data-item=NEW_CAP]')`)
	var line string
	e.js(`document.querySelector('[data-index-strategies] a.row[data-item=NEW_CAP] small').textContent`, &line)
	if line != "Cap · 12 months · cap 0.07 · Solved" {
		t.Errorf("NEW_CAP's line %q", line)
	}
	e.clickSel(`[data-index-strategies] a.row[data-item=NEW_CAP]`)
	e.wait(`!!document.querySelector("[data-strategy=NEW_CAP]") && document.querySelector('[data-row="renewal.solve"] input:checked').value === "cap"`)

	// A monthly sum: Solved is disabled, with its reason.
	e.open("/product/fia/strategies")
	e.wait(`!!document.querySelector('[data-index-strategies] a.row[data-item=SP500_SUM]')`)
	e.clickSel(`[data-index-strategies] a.row[data-item=SP500_SUM]`)
	e.wait(`!!document.querySelector("[data-strategy=SP500_SUM]")`)
	var sum struct {
		Disabled bool
		Why      string
	}
	e.js(`({ Disabled: document.querySelector('[data-row="renewal.solve"] input[value=cap]').disabled, Why: document.querySelector('[data-row="renewal.solve"] .lbl small').textContent })`, &sum)
	if !sum.Disabled || !strings.Contains(sum.Why, "monthly cap is held") {
		t.Errorf("monthly sum's Solved: %+v", sum)
	}

	// The allocation adding to 0.9.
	e.open("/product/fia/strategies")
	e.wait(`!!document.querySelector('[data-row^="default_premium_allocation."]')`)
	var shares []string
	e.js(`[...document.querySelectorAll('[data-row^="default_premium_allocation."]')].map(r => r.dataset.row.slice(27))`, &shares)
	e.typeIn(`[data-row="default_premium_allocation.`+shares[0]+`"] input`, "0.6")
	e.typeIn(`[data-row="default_premium_allocation.`+shares[1]+`"] input`, "0.3")
	var msg string
	e.js(`document.querySelector("[data-alloc-err]").textContent`, &msg)
	if msg != "Shares add up to 90% — they must add up to 100%" {
		t.Errorf("the allocation at 0.9: %q", msg)
	}
	e.kitShot("UI01_3b_fia_allocation_error")
	e.noErrors("index strategy add and solve")
}

// The Fixed account on a product whose strategies hold none: off, only
// its switch; on, a fixed strategy with its declared rate and allocation
// set and saved (the file holds a method: fixed strategy and the
// allocation); off again (the dialog, as the allocation gives it a
// share), saved: the strategy and its share are gone.
func TestFixedAccountSwitch(t *testing.T) {
	e := newEnv(t)
	l := kitStrategyLines[1] // the IUL: its allocation names FIXED
	p := filepath.Join(e.td, l.basis)
	raw, _ := os.ReadFile(p)
	s := regexp.MustCompile(`(?s)\n    - name: FIXED  .*?\n  # A record`).ReplaceAllString(string(raw), "\n  # A record")
	s = strings.Replace(s, "default_premium_allocation: {FIXED: 0.25, SP500_CAP: 0.75}", "default_premium_allocation: {SP500_CAP: 1}", 1)
	if strings.Contains(s, "method: fixed") {
		t.Fatalf("the fixed strategies were not taken out:\n%s", s)
	}
	os.WriteFile(p, []byte(s), 0o644)
	e.open("/product/iul/fixed")
	e.wait(`!!document.querySelector("[data-master=fixed_account]")`)
	var off struct {
		On     bool
		Groups int
	}
	e.js(`({ On: document.querySelector("[data-master=fixed_account] input").checked, Groups: document.querySelectorAll("#main .kgroup").length })`, &off)
	// Off: the switch alone (the account value is on Current balances, CB1).
	if off.On || off.Groups != 1 {
		t.Errorf("off: %+v", off)
	}
	e.kitShot("UI01_3b_iul_fixed_account_off")
	e.clickSel("[data-master=fixed_account] input")
	e.wait(`!!document.querySelector("[data-fixed-account][data-strategy=FIXED]")`)
	// Added with its declared rate on its Default (0), nothing filled in.
	var declared struct{ Source, Default string }
	e.js(`(() => { const n = document.querySelector(".krowset[data-row=declared_rate_by_policy_year] [data-field]"); return { Source: n.dataset.source, Default: n.querySelector("input").placeholder }; })()`, &declared)
	if declared.Source != "default" || declared.Default != "blank — runs as 0" {
		t.Errorf("a new fixed account's declared rate: %+v", declared)
	}
	e.pasteList(".krowset[data-row=declared_rate_by_policy_year]", "0.03, 0.025")
	e.typeIn(`[data-row=floor] input`, "0.01")
	e.typeIn(`[data-row=default_premium_allocation] input`, "0.2")
	// The index strategy's share: 0.8, on Index strategies.
	e.toSection("strategies")
	e.wait(`!!document.querySelector('[data-row^="default_premium_allocation."]')`)
	var keys []string
	e.js(`[...document.querySelectorAll('[data-row^="default_premium_allocation."]')].map(r => r.dataset.row.slice(27))`, &keys)
	i := slices.Index(keys, "SP500_CAP")
	if i < 0 || !slices.Contains(keys, "FIXED") {
		t.Fatalf("allocation keys %v", keys)
	}
	e.typeIn(`[data-row="default_premium_allocation.`+keys[i]+`"] input`, "0.8")
	e.toSection("fixed")
	e.wait(`!!document.querySelector("[data-fixed-account] [data-alloc-words]")`)
	e.kitShot("UI01_3b_iul_fixed_account")
	e.save()
	// The allocation is written as the GUI writes a mapping (JSON flow).
	plain := func(s string) string { return strings.NewReplacer(`"`, "", " ", "").Replace(s) }
	txt := e.readFile(l.basis)
	fixed := strategyText(t, p, "FIXED")
	if !strings.Contains(fixed, "method: fixed") || !strings.Contains(fixed, "declared_rate_by_policy_year: [0.03, 0.025]") || !strings.Contains(fixed, "floor: 0.01") ||
		!regexp.MustCompile(`default_premium_allocation:\{(SP500_CAP:0.8,FIXED:0.2|FIXED:0.2,SP500_CAP:0.8)\}`).MatchString(plain(txt)) {
		t.Errorf("on, saved:\n%s\n%s", fixed, txt)
	}

	// Off: the dialog names the share; the strategy and its share go.
	e.clickSel("[data-master=fixed_account] input")
	e.wait(`!!document.querySelector("dialog #turn-off")`)
	var held string
	e.js(`document.querySelector("dialog #turn-off .held").textContent`, &held)
	if held != "FIXED: 0.2" {
		t.Errorf("the dialog holds %q", held)
	}
	e.js(`[...document.querySelectorAll("dialog button")].find(b => b.textContent === "Turn off").click()`, nil)
	e.wait(`!document.querySelector("dialog") && !document.querySelector("[data-fixed-account]")`)
	e.save()
	txt = e.readFile(l.basis)
	if strings.Contains(txt, "method: fixed") || strings.Contains(txt, "FIXED:") || !strings.Contains(plain(txt), "default_premium_allocation:{SP500_CAP:0.8}") {
		t.Errorf("off, saved:\n%s", txt)
	}
	e.noErrors("fixed account switch")
}

// strategyText is one strategy's lines in a saved basis, from its name to
// the next strategy or the end of the list.
func strategyText(t *testing.T, path, name string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	// The item's own note after its name stays (a save keeps the file's text).
	m := regexp.MustCompile(`(?s)\n    - name: ` + name + `( +#[^\n]*)?\n(.*?)\n(    - |  [a-z#])`).FindStringSubmatch(string(raw))
	if m == nil {
		t.Fatalf("%s has no strategy %s:\n%s", path, name, raw)
	}
	return "    - name: " + name + "\n" + m[2]
}

func TestSpreadOrderChoice(t *testing.T) {
	e := newEnv(t)
	for _, line := range kitStrategyLines {
		p := isPage{"index strategy", line.line, "strategies/2", "[data-strategy=SP500_SPREAD]", line.basis}
		e.isOpen(p, false)
		if got := e.segChosen(p.scope, "Spread applies"); got != "" {
			t.Fatalf("%s shows %q without a saved order", line.line, got)
		}
		for _, label := range []string{"After participation", "Before participation"} {
			e.segIn(p.scope, "Spread applies", label)
			if msg := e.saveDocument(filepath.Join(e.td, p.file)); msg != "" {
				t.Fatal(msg)
			}
			e.isOpen(p, false)
			if got := e.segChosen(p.scope, "Spread applies"); got != label {
				t.Fatalf("%s reopened with %q, want %q", line.line, got, label)
			}
		}
	}
}
