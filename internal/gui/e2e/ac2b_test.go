//go:build e2e

package e2e

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// AC2b: the three sections every asset class has. Holdings is the
// In-force file page's analogue (its file, the identity grid, the
// companion files, a "Columns used by input pages" row for every field
// mapped to a column and homed on another section, each leading to its
// row); Current balances and Classification draw each field as the
// standard source field, with their read-backs. A Value typed for Book
// value writes a constant in the class's format and the example still
// runs; a Schedule BA class's statement schedule is shown fixed at BA.
// The UI02 rule holds on the three pages.

// columnFields are a format's fields read from a column, by field, from
// its YAML (one field per line: "  name: {column: col}").
func columnFields(t *testing.T, path string) map[string]string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, m := range regexp.MustCompile(`(?m)^  (\w+): \{column: (\w+)\}`).FindAllStringSubmatch(string(raw), -1) {
		out[m[1]] = m[2]
	}
	return out
}

// holdingsHomed are the identity fields Holdings maps itself (not listed
// under Columns used by input pages).
var holdingsHomed = []string{"asset_id", "origination_date"}

func TestAssetClassHoldings(t *testing.T) {
	e, model := newClassesEnv(t)
	type usedRow struct {
		Key, Column, Href string
	}
	classes := []struct {
		name, format string
		companions   map[string]string // record → its file's name ("None": no file)
		identity     []string
	}{
		{"Bonds", "coverage_bonds.yaml", map[string]string{"bond_principal_schedule": "principal_schedule.csv", "bond_call_schedule": "None"}, []string{"asset_id", "purchase_date"}},
		{"Commercial mortgage loans", "coverage_mortgages.yaml", map[string]string{"mortgage_penalties": "mortgage_penalties.csv"}, []string{"asset_id", "origination_date", "purchase_date"}},
		{"CMBS tranches", "coverage_cmbs.yaml", map[string]string{}, []string{"asset_id", "purchase_date"}},
		{"CLO tranches", "coverage_clo.yaml", map[string]string{}, []string{"asset_id", "purchase_date"}},
		{"ABS tranches", "coverage_abs.yaml", map[string]string{}, []string{"asset_id", "purchase_date"}},
	}
	for _, c := range classes {
		e.open("/asset/" + url.PathEscape(c.name) + "/holdings")
		e.wait(`!!document.getElementById("class-identity") && !!document.querySelector("#holdings-page [data-group='Read-back'] .readback")`)
		var page struct {
			File       string            `json:"file"`
			Identity   []string          `json:"identity"`
			Companions map[string]string `json:"companions"`
			Used       []usedRow         `json:"used"`
			Readback   string            `json:"readback"`
			Reread     bool              `json:"reread"`
		}
		e.js(`(() => ({ file: document.getElementById("class-file").textContent,
			identity: [...document.querySelectorAll("#class-identity tr[data-identity]")].map((r) => r.dataset.identity),
			companions: Object.fromEntries([...document.querySelectorAll("#holdings-page [data-companion]")].map((r) => [r.dataset.companion, r.querySelector(".val").textContent])),
			used: [...document.querySelectorAll("#holdings-page [data-used]")].map((r) => ({ Key: r.dataset.used, Column: r.dataset.column, Href: (r.querySelector("a.chev") || r).getAttribute("href") })),
			readback: document.querySelector("#holdings-page [data-group='Read-back'] .readback").textContent,
			reread: !!document.getElementById("reread-file") }))()`, &page)
		if !slices.Equal(page.Identity, c.identity) {
			t.Errorf("%s: identity grid %v, want %v", c.name, page.Identity, c.identity)
		}
		for rec, file := range c.companions {
			if page.Companions[rec] != file {
				t.Errorf("%s: companion %s reads %q, want %q (%v)", c.name, rec, page.Companions[rec], file, page.Companions)
			}
		}
		if len(page.Companions) != len(c.companions) {
			t.Errorf("%s: companions %v, want %v", c.name, page.Companions, c.companions)
		}
		cols := columnFields(t, filepath.Join(model, "formats", "assets", c.format))
		// The fields the class type's pages draw (a structured format may
		// read a CLO's or an ABS's field on a CMBS class: no page of the
		// CMBS's draws it).
		var drawn []string
		e.js(`(async () => { const { model } = await import("./model.js"); const m = await model(); const c = (await (await import("./api.js")).api.portfolios()).portfolios.flatMap((p) => p.classes).find((x) => x.name === `+jsString(c.name)+`);
			const out = []; const walk = (items) => (items || []).forEach((it) => { if (it.kind === "inforce") out.push(it.key); walk(it.items); });
			for (const sec of m.schema.class_layouts[c.type].sections) for (const b of sec.blocks || []) walk(b.items); return out; })()`, &drawn)
		for f := range cols {
			if !slices.Contains(drawn, f) {
				delete(cols, f)
			}
		}
		got := map[string]usedRow{}
		for _, u := range page.Used {
			got[u.Key] = u
		}
		for f, col := range cols {
			if slices.Contains(holdingsHomed, f) {
				if _, ok := got[f]; ok {
					t.Errorf("%s: %s is Holdings' own, listed under Columns used", c.name, f)
				}
				continue
			}
			u, ok := got[f]
			if !ok || u.Column != col {
				t.Errorf("%s: no Columns used row for %s reading %s (%+v)", c.name, f, col, u)
				continue
			}
			if !regexp.MustCompile(`^#/asset/` + regexp.QuoteMeta(url.PathEscape(c.name)) + `/(balances|classification|principal|coupon|calls|prepayments|credit)\?s=inforce-` + f + `$`).MatchString(u.Href) {
				t.Errorf("%s: %s's row leads to %q", c.name, f, u.Href)
			}
		}
		if !strings.Contains(page.Readback, "from ") || !strings.Contains(page.Readback, "feed input pages") && !strings.Contains(page.Readback, "feeds input pages") {
			t.Errorf("%s: read-back %q", c.name, page.Readback)
		}
		if !page.Reread {
			t.Errorf("%s: no Re-read file in the footer", c.name)
		}
		e.ruleCheck(c.name + " holdings")
		if c.name == "Commercial mortgage loans" {
			e.fullShot("ac2b_cml_holdings")
		}
		if c.name == "CLO tranches" {
			e.fullShot("ac2b_clo_holdings")
		}
	}

	// A Columns used row leads to its row on its section, the row
	// outlined.
	e.open("/asset/Commercial%20mortgage%20loans/holdings")
	e.wait(`!!document.querySelector('#holdings-page [data-used="book_value"] a.chev')`)
	e.clickSel(`#holdings-page [data-used="book_value"] a.chev`)
	e.wait(`location.hash.startsWith("#/asset/Commercial%20mortgage%20loans/balances") && !!document.getElementById("inforce-book_value")`)

	// A companion's own page: its file, format and records.
	e.open("/asset/Commercial%20mortgage%20loans/holdings/penalties")
	e.wait(`!!document.getElementById("companion-file") && document.getElementById("page-title").textContent === "Prepayment penalties"`)
	var comp string
	e.js(`document.getElementById("companion-page").textContent`, &comp)
	if !strings.Contains(comp, "mortgage_penalties.csv") || !strings.Contains(comp, "coverage_mortgage_penalties.yaml") || !strings.Contains(comp, "4 records") {
		t.Errorf("the penalty file's page: %q", comp)
	}

	// Current balances and Classification: the source fields, the small
	// lines, the read-backs.
	for _, sec := range []struct{ class, section, shot string }{
		{"Commercial mortgage loans", "balances", "ac2b_cml_balances"}, {"Commercial mortgage loans", "classification", "ac2b_cml_classification"},
		{"CLO tranches", "balances", "ac2b_clo_balances"}, {"CLO tranches", "classification", "ac2b_clo_classification"},
	} {
		e.open("/asset/" + url.PathEscape(sec.class) + "/" + sec.section)
		e.wait(`!!document.querySelector("#` + sec.section + `-foot .readback")`)
		var rb string
		e.js(`document.querySelector("#`+sec.section+`-foot .readback").textContent`, &rb)
		if sec.section == "balances" && !strings.Contains(rb, "market spread is solved") {
			t.Errorf("%s balances read-back %q", sec.class, rb)
		}
		e.ruleCheck(sec.class + " " + sec.section)
		e.fullShot(sec.shot)
	}
	var cml struct {
		Par, Market, Rating, Ltv string
	}
	e.open("/asset/Commercial%20mortgage%20loans/balances")
	e.wait(`!!document.getElementById("inforce-par")`)
	e.js(`(() => ({ Par: document.querySelector("#inforce-par .fname").textContent, Market: document.querySelector("#inforce-market_value small").textContent }))()`, &cml)
	e.open("/asset/Commercial%20mortgage%20loans/classification")
	e.wait(`!!document.getElementById("inforce-rating")`)
	e.js(`(() => ({ Rating: document.querySelector("#inforce-rating small").textContent, Ltv: document.querySelector("#inforce-ltv small").textContent }))()`, &cml)
	if cml.Rating != "CM1 to CM5" || cml.Ltv != "Information only: does not change defaults" {
		t.Errorf("CML Classification's small lines: %+v", cml)
	}
	e.open("/asset/Commercial%20mortgage%20loans/balances")
	e.wait(`!!document.getElementById("inforce-par")`)
	e.js(`(() => ({ Par: document.querySelector("#inforce-par .fname").textContent, Market: document.querySelector("#inforce-market_value small").textContent }))()`, &cml)
	if cml.Par != "Outstanding balance" || cml.Market != "Each holding's spread is solved to match it" {
		t.Errorf("CML Current balances: %+v", cml)
	}
	// A bond class's rating scale is the portfolio's, set there.
	e.open("/asset/Bonds/classification")
	e.wait(`!!document.querySelector("#inforce-rating [data-scale-link]")`)
	var scale string
	e.js(`document.querySelector("#inforce-rating small").textContent + " " + document.querySelector("#inforce-rating [data-scale-link]").getAttribute("href")`, &scale)
	if scale != "letters · set on the portfolio #/portfolio/coverage/ratings" {
		t.Errorf("the bonds' rating scale %q", scale)
	}

	// Book value: Value typed writes a constant in the class's format, and
	// the example still runs.
	e.open("/asset/Commercial%20mortgage%20loans/balances")
	e.openMenu("#inforce-book_value")
	e.clickSel(`.kmenu button[data-value="value"]`)
	e.wait(`!!document.querySelector('#inforce-book_value .num[data-source="value"] input')`)
	e.js(`(() => { const i = document.querySelector('#inforce-book_value .num input'); i.value = "1100000"; i.dispatchEvent(new Event("input")); i.dispatchEvent(new Event("change")); return true; })()`, nil)
	format := filepath.Join(model, "formats", "assets", "coverage_mortgages.yaml")
	e.wait(`/Saved coverage_mortgages.yaml/.test(document.body.textContent)`)
	raw, _ := os.ReadFile(format)
	if !regexp.MustCompile(`book_value:\s*\{?\s*value:\s*"?1100000`).Match(raw) {
		t.Fatalf("the format after Book value's Value:\n%s", raw)
	}
	run := filepath.Join(model, "e2e_run.yaml")
	rf, err := runner.LoadRunFile(run)
	if err != nil {
		t.Fatal(err)
	}
	o := rf.Options(run)
	o.Out = filepath.Join(t.TempDir(), "out")
	if err := runner.Run(context.Background(), o); err != nil {
		t.Fatalf("the example after Book value's Value: %v", err)
	}

	// A Schedule BA class: its statement schedule is fixed at BA, shown,
	// not set.
	e.open("/assets/classes")
	var r struct {
		OK     bool     `json:"ok"`
		Errors []string `json:"errors"`
	}
	e.js(`(async () => { const { api } = await import("./api.js");
		return await api.changeAssetClasses({ action: "create", name: "BA debt", type: "schedule_ba", portfolio: "coverage", start: "blank", file: `+jsString(filepath.Join(model, "assets", "bonds.csv"))+` }); })()`, &r)
	if !r.OK {
		t.Fatalf("the Schedule BA class: %v", r.Errors)
	}
	e.open("/asset/BA%20debt/classification")
	e.wait(`!!document.getElementById("inforce-statement_schedule")`)
	var ba struct {
		Text string `json:"text"`
		Menu bool   `json:"menu"`
	}
	e.js(`(() => ({ text: document.querySelector("#inforce-statement_schedule [data-readonly-value]").textContent, menu: !!document.querySelector("#inforce-statement_schedule .src") }))()`, &ba)
	if ba.Text != "BA · set by the class type" || ba.Menu {
		t.Errorf("Schedule BA's statement schedule: %+v", ba)
	}
	e.ruleCheck("BA debt classification")
	e.noErrors("asset class holdings")
}
