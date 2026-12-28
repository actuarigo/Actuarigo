//go:build e2e

package e2e

import (
	"net/url"
	"path/filepath"
	"strings"
	"testing"
)

// A list a file over another holds as its own, touched and put back on its
// page (an item added and removed, duplicated and removed, moved and moved
// back, renamed and named again), is saved as the file held it, byte for byte.
// A file of one product lost it: the list was written as ~ (ACT-484).
func TestOwnListPutBack(t *testing.T) {
	e, model := newStarterEnv(t, "assets_coverage")
	at := func(f string) string { return filepath.Join(model, f) }
	treaty := func(name string) string {
		return "  - {name: " + name + ", form: coinsurance, quota_share: 0.4, allowance_pct_of_premium_by_policy_year: [0.1]} # " + name + "'s note\n"
	}
	writeTo(t, at("treaties.yaml"), "format_version: 2\ntreaties:\n"+treaty("base"))
	product := func(name string) string {
		return "  - {name: " + name + ", product: fda, inforce: inforce.csv, inforce_layout: inforce_layout.yaml, assumptions: liability_assumptions.yaml} # " + name + "'s note\n"
	}
	portfolio := func(name string) string {
		return "  - {name: " + name + ", assumptions: assets/portfolio_assumptions.yaml, classes: [{name: " + name + "_bonds, type: bonds, file: assets/bonds.csv, layout: formats/assets/coverage_bonds.yaml, assumptions: assets/bonds_assumptions.yaml}]} # " + name + "'s note\n"
	}
	strategy := func(name string) string {
		return "  - {name: " + name + ", file: strategies/coverage_fixed.yaml} # " + name + "'s note\n"
	}
	template := func(name string) string {
		return "  - {name: " + name + ", term_years: 10, frequency: 2, rating: A} # " + name + "'s note\n"
	}
	segment := func(name string) string {
		return "  - {name: " + name + ", entity: a, portfolios: [" + name + "]} # " + name + "'s note\n"
	}
	writeTo(t, at("segments.yaml"), "segments:\n"+segment("base"))
	fixed := kb8Read(t, at("strategies/coverage_fixed.yaml"))
	fixed = strings.NewReplacer("{corp_a_10y: 0.6, corp_bbb_5y: 0.4}", "{mine: 1}", "corp_a_10y", "mine", "corp_bbb_5y", "other").Replace(fixed)
	writeTo(t, at("strategies/base.yaml"), fixed)
	for _, c := range []struct {
		kind, base, key string
		item            func(string) string
	}{
		{"projection", "projection.yaml", "lines_of_business", product},
		{"projection", "projection.yaml", "asset_portfolios", portfolio},
		{"projection", "projection.yaml", "asset_strategies", strategy},
		{"reinsurance", "treaties.yaml", "treaties", treaty},
		{"segments", "segments.yaml", "segments", segment},
		{"strategy", "strategies/base.yaml", "templates", template},
	} {
		list := `[data-list="` + c.key + `"]`
		row := func(i string) string { return list + ` > .item[data-index="` + i + `"]` }
		press := func(sel string) {
			t.Helper()
			if !e.act(`(() => { const b = document.querySelector(` + jsString(sel) + `); if (!b) return false; b.click(); return true; })()`) {
				t.Fatalf("%s: no %s", c.key, sel)
			}
		}
		items := func(n string) {
			t.Helper()
			e.wait(`document.querySelectorAll(` + jsString(list+" > .item") + `).length === ` + n)
		}
		remove := func(i string) {
			t.Helper()
			e.click(row(i)+" > .ihead", "Remove")
			e.wait(`!!document.querySelector("dialog")`)
			e.click("dialog", "Remove")
		}
		name := row("0") + ` [data-part="name"] input`
		version := "2"
		switch c.kind {
		case "segments":
			version = "1"
		case "strategy":
			version = "3"
		}
		one, two := c.item("mine"), c.item("mine")+c.item("other")
		for _, s := range []struct {
			what, rows string
			do         func()
		}{
			{"added and removed", one, func() { press(`[data-add="` + c.key + `"]`); items("2"); remove("1"); items("1") }},
			{"duplicated and removed", one, func() { e.click(row("0")+" > .ihead", "Duplicate"); items("2"); remove("1"); items("1") }},
			{"renamed and named again", one, func() { press(row("0") + " > .ihead .name"); e.typeIn(name, "x"); e.typeIn(name, "mine") }},
			{"moved and moved back", two, func() {
				press(row("0") + ` [aria-label="move mine down"]`)
				press(row("1") + ` [aria-label="move mine up"]`)
			}},
		} {
			if c.kind == "segments" && s.what == "added and removed" {
				continue // Add draws no row there: a page error of its own (summaryOf, lists.js)
			}
			file := filepath.Join(filepath.Dir(at(c.base)), "own_"+c.key+".yaml")
			text := "format_version: " + version + "\nextends: " + filepath.Base(c.base) + " # the base\n" + c.key + ":\n" + s.rows
			writeTo(t, file, text)
			e.coldOpen("/doc/" + c.kind + "/" + url.PathEscape(file))
			s.do()
			e.saveSens(c.key + ", " + s.what)
			if got := kb8Read(t, file); got != text {
				t.Errorf("%s, %s:\n%s\nwas\n%s", c.key, s.what, got, text)
			}
		}
	}
	// One of two products removed: the other stays the file's own.
	file := at("own_lines_of_business.yaml")
	writeTo(t, file, "format_version: 2\nextends: projection.yaml\nlines_of_business:\n"+product("mine")+product("other"))
	e.coldOpen("/doc/projection/" + url.PathEscape(file))
	e.click(`[data-list="lines_of_business"] > .item[data-index="1"] > .ihead`, "Remove")
	e.wait(`!!document.querySelector("dialog")`)
	e.click("dialog", "Remove")
	e.wait(`document.querySelectorAll('[data-list="lines_of_business"] > .item').length === 1`)
	e.saveSens("one of two products removed")
	if got := kb8Read(t, file); !strings.Contains(got, "mine") || strings.Contains(got, "other") {
		t.Errorf("one of two products removed:\n%s", got)
	}
	e.noErrors("a file's own lists put back")
}
