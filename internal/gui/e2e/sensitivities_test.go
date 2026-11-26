//go:build e2e

package e2e

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// useAssetPortfolio points the e2e run's financials at the ones with an
// asset portfolio (testdata/financials_assets.yaml).
func (e *env) useAssetPortfolio() {
	run := filepath.Join(e.td, "e2e_run.yaml")
	raw, _ := os.ReadFile(run)
	os.WriteFile(run, bytes.Replace(raw, []byte("financials: financials.yaml"), []byte("financials: financials_assets.yaml"), 1), 0o644)
}

// cardText is the text of sensitivity name's row on All sensitivities
// (SN3b: a kit list row, its name, its changes in the server's words and
// its kind), once drawn.
func (e *env) cardText(name string) string {
	e.t.Helper()
	e.wait(`!!document.querySelector(` + jsString("[data-list=sensitivities] [data-item='"+name+"']") + `)`)
	var text string
	e.js(`(() => { const a = document.querySelector(`+jsString("[data-list=sensitivities] [data-item='"+name+"']")+`); return [...a.querySelectorAll(".lbl span, .lbl small, .val")].map((x) => x.textContent).join(" · "); })()`, &text)
	return text
}

// visibleCards are the names of the rows the filter shows.
func (e *env) visibleCards() []string {
	var names []string
	e.js(`[...document.querySelectorAll("[data-list=sensitivities] [data-item]")].filter(c => !c.classList.contains("hidden")).map(c => c.dataset.item)`, &names)
	return names
}

// All sensitivities tags each sensitivity with what it changes: a
// liability stress Liability, with its change in words; an asset stress
// Asset, with its asset file's differences from the base's; one that
// changes both gets both tags and the one-thing warning. The filter shows
// only the chosen kind, and keeps the choice.
func TestSensitivityTagsAndFilter(t *testing.T) {
	e := newEnv(t)
	e.useAssetPortfolio()
	sens := filepath.Join(e.td, "sensitivities.yaml")
	e.open("/sensitivities/all")
	var ok bool
	e.js(`(async () => {
		const { api } = await import("./api.js");
		const a = await api.createSensitivity({ path: `+jsString(sens)+`, name: "spread_up", lines: [], financials: true });
		const b = await api.createSensitivity({ path: `+jsString(sens)+`, name: "both", lines: ["preneed"], financials: true });
		return a.ok && b.ok;
	})()`, &ok)
	if !ok {
		t.Fatal("create failed")
	}
	// A legacy asset stress (a financials override naming a copy of the
	// asset file) still reads as its differences from the base's.
	cp := filepath.Join(e.td, "assets", "assets_spread_up.yaml")
	raw, _ := os.ReadFile(filepath.Join(e.td, "assets", "assets.yaml"))
	os.WriteFile(cp, bytes.Replace(raw, []byte("investment_expense: 0.0010"), []byte("investment_expense: 0.0020"), 1), 0o644)
	sfin := filepath.Join(e.td, "sens", "financials_spread_up.yaml")
	raw, _ = os.ReadFile(sfin)
	os.WriteFile(sfin, append(raw, []byte("assets: ../assets/assets_spread_up.yaml\n")...), 0o644)
	over := filepath.Join(e.td, "sens", "preneed_both.yaml")
	raw, _ = os.ReadFile(over)
	os.WriteFile(over, append(raw, []byte("mortality:\n  scalar: 1.2\n")...), 0o644)
	fin := filepath.Join(e.td, "sens", "financials_both.yaml")
	raw, _ = os.ReadFile(fin)
	os.WriteFile(fin, append(raw, []byte("initial_surplus: 200000\n")...), 0o644)

	e.open("/liabilities/products")
	e.open("/sensitivities/all")
	for _, c := range []struct {
		name string
		want []string
		not  []string
	}{
		{"mort_up_10", []string{"Liability", "Mortality scal", "1.1 on preneed"}, []string{"Asset", "should differ"}},
		{"nier_down_100bp", []string{"Asset", "Net investment earned rate", "on the financials"}, []string{"Liability"}},
		{"spread_up", []string{"Asset", "Asset portfolio assets_spread_up.yaml"}, []string{"Liability", "changes nothing yet"}},
		{"both", []string{"Liability and asset", "1 input on preneed, 1 on the financials"}, []string{"should differ"}},
	} {
		text := e.cardText(c.name)
		for _, w := range c.want {
			if !strings.Contains(text, w) {
				t.Errorf("%s lacks %q: %s", c.name, w, text)
			}
		}
		for _, w := range c.not {
			if strings.Contains(text, w) {
				t.Errorf("%s has %q: %s", c.name, w, text)
			}
		}
	}
	// What a sensitivity changing both says is its page's one note (SN3b
	// §1.4), not a banner on the list.
	if p := e.sensPage("both"); p.Note != "Changes both liabilities and assets." {
		t.Errorf("both's note: %q", p.Note)
	}
	e.open("/sensitivities/all")
	e.screenshot("sensitivities_tags")

	var chips []string
	e.js(`[...document.querySelectorAll("#main .seg[aria-label=Show] label")].map(b => b.textContent)`, &chips)
	if strings.Join(chips, ",") != "All 5,Liability 3,Asset 3" {
		t.Errorf("chips %v", chips)
	}
	e.pick("#main", "Liability 3")
	if got := strings.Join(e.visibleCards(), ","); got != "mort_up_10,lapse_down_20,both" {
		t.Errorf("Liability shows %s", got)
	}
	e.open("/liabilities/products")
	e.open("/sensitivities/all")
	e.wait(`!!document.querySelector("#main .seg[aria-label=Show] input:checked")`)
	if got := strings.Join(e.visibleCards(), ","); got != "mort_up_10,lapse_down_20,both" {
		t.Errorf("the choice is not kept: %s", got)
	}
	e.pick("#main", "Asset 3")
	if got := strings.Join(e.visibleCards(), ","); got != "nier_down_100bp,spread_up,both" {
		t.Errorf("Asset shows %s", got)
	}
	e.pick("#main", "All 5")
	e.noErrors("tags")
}

// New sensitivity → Liability assumptions → one line → Create lands on the
// line's override in overrides mode, Sensitivities marked; a scale saved
// there shows on the card.
func TestNewLiabilitySensitivity(t *testing.T) {
	e := newEnv(t)
	e.open("/sensitivities/new")
	e.wait(`!!document.getElementById("sensName")`)
	var help string
	e.js(`[...document.querySelectorAll("#main .lbl")].map((l) => l.title).join("|")`, &help)
	if !strings.Contains(help, "Scenarios are set for the whole projection on Economics › Scenarios") {
		t.Errorf("no scenarios help in a tooltip: %s", help)
	}
	e.typeIn("#sensName", "mort_up_e2e")
	e.pick("#main", "Choose products")
	e.js(`(() => { const i = document.querySelector("#main input[type=checkbox][aria-label=preneed]"); i.click(); return true; })()`, nil)
	e.click("#main", "Create")
	// The product page in sensitivity mode (SN2b), at its first section.
	e.wait(`location.hash.startsWith("#/sensitivity/mort_up_e2e/product/preneed/") && !!document.getElementById("page-title") && !/This file changes another/.test(document.getElementById("main").textContent)`)
	var marked []string
	e.js(`[...document.querySelectorAll(".menubar .menu.full.active")].map(w => w.dataset.menu)`, &marked)
	if len(marked) != 1 || marked[0] != "sensitivities" {
		t.Errorf("marked %v", marked)
	}
	e.screenshot("new_sensitivity_override")
	e.open(sensRoute("mort_up_e2e", "preneed", "mortality"))
	e.wait(`!!document.querySelector("[id='field-mortality.scalar'] .num[data-source=base]")`)
	e.sensPick("[id='field-mortality.scalar']", "value")
	e.wait(`!!document.querySelector("[id='field-mortality.scalar'] .num input")`)
	e.typeIn("[id='field-mortality.scalar'] .num input", "1.1")
	var saved bool
	e.js(saveClick, &saved)
	if !saved {
		t.Fatal("not saved")
	}
	if text, _ := os.ReadFile(filepath.Join(e.td, "sens", "preneed_mort_up_e2e.yaml")); !strings.Contains(string(text), "1.1") {
		t.Errorf("override:\n%s", text)
	}
	e.open("/sensitivities/all")
	if text := e.cardText("mort_up_e2e"); !strings.Contains(text, "1.1") || !strings.Contains(text, "Liability") {
		t.Errorf("card: %s", text)
	}
	e.noErrors("new liability sensitivity")
}

// New sensitivity → Asset portfolios → Choose portfolios → one → Create
// opens its stress on the portfolio and class pages (SN3a), on its first
// section; an investment expense saved on its class type's Investment
// expenses shows on the card.
func TestNewAssetSensitivity(t *testing.T) {
	e := newALMEnv(t)
	e.open("/sensitivities/new")
	e.wait(`!!document.getElementById("sensName")`)
	e.typeIn("#sensName", "expense_up")
	e.pick("#main", "Asset portfolios")
	var hidden bool
	e.js(`!document.querySelector("#main input[type=checkbox][aria-label=preneed]").offsetParent`, &hidden)
	if !hidden {
		t.Error("the lines show for an asset stress")
	}
	e.pick("#main", "Choose portfolios")
	e.js(`(() => { document.querySelector("#portfolioTicks input[aria-label=treaty_b]").click(); return true; })()`, nil)
	e.click("#main", "Create")
	e.wait(`location.hash.startsWith("#/sensitivity/expense_up/portfolio/treaty_b/") && !!document.getElementById("page-title") && !/This file changes another/.test(document.getElementById("main").textContent)`)
	var crumbs string
	e.js(`document.getElementById("page-crumb").textContent`, &crumbs)
	if crumbs != "Sensitivities › expense_up › treaty_b › Ratings and defaults" {
		t.Errorf("crumbs %q", crumbs)
	}
	e.screenshot("new_sensitivity_assets")
	e.open(stressRoute("expense_up", "treaty_b", "class/bonds/expenses"))
	e.wait(`!!document.querySelector("#field-investment_expense .num[data-source=base]")`)
	e.sensPick("#field-investment_expense", "value")
	e.wait(`!!document.querySelector("#field-investment_expense .num input")`)
	e.typeIn("#field-investment_expense .num input", "0.002")
	var saved bool
	e.js(saveClick, &saved)
	if !saved {
		t.Fatal("not saved")
	}
	if text, _ := os.ReadFile(filepath.Join(e.td, "sens", "treaty_b_expense_up.yaml")); !strings.Contains(string(text), "investment_expense: 0.002") || strings.Contains(string(text), "defaults") {
		t.Errorf("override:\n%s", text)
	}
	e.open("/sensitivities/all")
	if text := e.cardText("expense_up"); !strings.Contains(text, "Investment expense") || !strings.Contains(text, "0.2%") || !strings.Contains(text, "Asset") || !strings.Contains(text, "treaty_b") {
		t.Errorf("card: %s", text)
	}
	e.noErrors("new asset sensitivity")
}

// An asset stress on a model with no asset portfolio: Asset portfolios
// says so before Create, muted, with a link to Assets; Create is not
// refused (SN3b §3.5) and writes no asset file.
func TestNewAssetSensitivityNoPortfolio(t *testing.T) {
	e := newEnv(t)
	e.open("/sensitivities/new")
	e.wait(`!!document.getElementById("sensName")`)
	e.typeIn("#sensName", "no_assets")
	e.pick("#main", "Asset portfolios")
	e.wait(`!!document.querySelector("#main [data-row=no-portfolio] a[href='#/assets/portfolios']")`)
	var text string
	e.js(`document.querySelector("#main [data-row=no-portfolio]").textContent`, &text)
	if !strings.Contains(text, "This model has no asset portfolio yet") {
		t.Errorf("says: %s", text)
	}
	e.screenshot("new_sensitivity_no_portfolio")
	e.click("#main", "Create")
	e.wait(`location.hash === "#/sensitivity/no_assets"`)
	if _, err := os.Stat(filepath.Join(e.td, "sens", "all_portfolios_no_assets.yaml")); err == nil {
		t.Error("an asset file was written")
	}
	e.noErrors("no portfolio")
}

// New sensitivity → Liability assumptions → Every line (the default) →
// Create opens the all-lines file in the liability form: a value reads
// "each line's own" until set; Lapse's are on Base (SN2a). Scale × on the Lapse scale (the
// stress one thing path, 16b): × 1.1 saved is the file's only key,
// {times: 1.1}; the card says Every line, the change, and where it does
// not apply; a run has a row for every line and ALL, and its log says what
// the operator resolved to on each line.
func TestNewAllLinesSensitivity(t *testing.T) {
	e := newEnv(t)
	run := filepath.Join(e.td, "e2e_run.yaml")
	raw, _ := os.ReadFile(run)
	os.WriteFile(run, append(raw, []byte("lines: [preneed, term, spia]\n")...), 0o644)
	proj := filepath.Join(e.td, "e2e_projection.yaml")
	os.WriteFile(proj, []byte(strings.Join(slicesFilter(strings.Split(e2eProjection, "\n"), func(l string) bool {
		return !strings.HasPrefix(l, "  - {name:") || strings.Contains(l, "name: preneed,") || strings.Contains(l, "name: term,") || strings.Contains(l, "name: spia,")
	}), "\n")), 0o644)
	e.open("/sensitivities/new")
	e.wait(`!!document.getElementById("sensName")`)
	var every bool
	e.js(`document.querySelector("#main .seg[aria-label='Which products'] input:checked + label").textContent === "Every product" && !document.querySelector("#main input[type=checkbox][aria-label=preneed]").offsetParent`, &every)
	if !every {
		t.Error("Every line is not the default, or the line boxes show")
	}
	e.typeIn("#sensName", "lapse_up_e2e")
	e.click("#main", "Create")
	// The product page's frame over every product (SN2b), no banner.
	e.wait(`location.hash.startsWith("#/sensitivity/lapse_up_e2e/products/") && !/Changes every product/.test(document.getElementById("main").textContent)`)
	e.open(sensRoute("lapse_up_e2e", "", "lapse"))
	e.wait(`!!document.querySelector("[id='field-lapse.scalar'] .num")`)
	// Lapse is in sensitivity mode (SN2a): a field the file does not set
	// is on Base; Scale × in its menu scales each product's own.
	var unset string
	e.js(`document.querySelector("[id='field-lapse.scalar'] .num").dataset.source`, &unset)
	if unset != "base" {
		t.Errorf("an unset field is on %q, want base", unset)
	}
	e.screenshot("all_lines_new")
	e.sensPick("[id='field-lapse.scalar']", "scale")
	e.wait(`!!document.querySelector("[id='field-lapse.scalar'] input[data-operand]")`)
	var says string
	e.typeIn("[id='field-lapse.scalar'] input[data-operand]", "1.1")
	e.wait(`(document.querySelector("[id='field-lapse.scalar'] [data-sens-result]") || {}).textContent === "each product's own × 1.1"`)
	e.js(`document.querySelector("[id='field-lapse.scalar'] [data-sens-result]").textContent`, &says)
	if says != "each product's own × 1.1" {
		t.Errorf("the operator says %q", says)
	}
	var saved bool
	e.js(saveClick, &saved)
	if !saved {
		t.Fatal("not saved")
	}
	file := filepath.Join(e.td, "sens", "all_lapse_up_e2e.yaml")
	text, _ := os.ReadFile(file)
	var keys []string
	for _, l := range strings.Split(string(text), "\n") {
		if l != "" && !strings.HasPrefix(l, "#") {
			keys = append(keys, strings.TrimSpace(l))
		}
	}
	if strings.Join(keys, "|") != "format_version: 2|lapse:|scalar: {times: 1.1}" {
		t.Errorf("the all-lines file:\n%s", text)
	}
	var shown bool
	e.js(`(document.querySelector("[id='field-lapse.scalar']").scrollIntoView({ block: "center" }), true)`, &shown)
	e.screenshot("all_lines_set")
	e.open("/sensitivities/all")
	if card := e.cardText("lapse_up_e2e"); !strings.Contains(card, "Lapse scalar × 1.1 on every product") || !strings.Contains(card, "Liability") {
		t.Errorf("row: %s", card)
	}
	// Where it does not apply: its page, under the change (SN3b §1.2).
	p := e.sensPage("lapse_up_e2e")
	if !strings.Contains(strings.Join(p.Effects, "|"), "spia (Payout annuity (SPIA / DIA)) does not take Lapse inputs") {
		t.Errorf("effects: %v", p.Effects)
	}
	e.screenshot("all_lines_card")

	rf, err := runner.LoadRunFile(run)
	if err != nil {
		t.Fatal(err)
	}
	o := rf.Options(run)
	var log bytes.Buffer
	o.Out, o.SensitivitiesRun, o.Log = t.TempDir(), []string{"lapse_up_e2e"}, &log
	if err := runner.Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`(?m)^operators   term  lapse\.scalar \S+ × 1\.1 = \S+`).MatchString(log.String()) {
		t.Errorf("the run log should say what × 1.1 made of term's lapse scale:\n%s", log.String())
	}
	sum, _ := os.ReadFile(filepath.Join(o.Out, "sensitivity_summary.csv"))
	for _, l := range []string{"preneed", "term", "ALL"} {
		if !strings.Contains(string(sum), "lapse_up_e2e,,"+l+",Y,") {
			t.Errorf("no re-projected row for %s:\n%s", l, sum)
		}
	}
	// spia takes no lapse scale ("not applied to spia"), so its key is the base run's and its
	// result is reused from the base, not re-projected (VB01_3a: decide by key).
	if !strings.Contains(string(sum), "lapse_up_e2e,,spia,N,") {
		t.Errorf("spia should reuse the base result (not applied to it):\n%s", sum)
	}
	// The help page on operators (the list's ⋯ Open the help page) opens in Help.
	e.open("/help/operators")
	e.wait(`/Replace, scale or add to the base/.test((document.querySelector("#main h1") || {}).textContent || "") && /0\.65 × 1\.2/.test(document.getElementById("main").textContent)`)
	e.noErrors("all-lines sensitivity")
}

func slicesFilter(xs []string, keep func(string) bool) []string {
	var out []string
	for _, x := range xs {
		if keep(x) {
			out = append(out, x)
		}
	}
	return out
}
