//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// An asset stress and a strategy variant with one rating's rate typed: the
// other ratings are on Base in the file and, reopened after the base changes,
// on the page, showing its rates; a rate the base comes to give too is still
// the stress's own until Base is picked for it.
func TestAssetStressRowsFollowBase(t *testing.T) {
	for _, c := range []struct{ name, req, route, field, base, file string }{
		{"portfolio", `{name: "up", portfolios: ["starter"]}`, stressRoute("up", "starter", "class/bonds/credit"), "defaults.rate", "assets/bonds_assumptions.yaml", "sens/starter_up.yaml"},
		{"strategy", `{name: "hold", strategy_variant: true}`, "/sensitivity/hold/strategy/costs", "bought_assets.defaults.rate", "strategies/starter_fixed.yaml", "sens/strategy_hold.yaml"},
	} {
		t.Run(c.name, func(t *testing.T) {
			e, model := sn3aEnv(t, "alm", c.req)
			file, base := filepath.Join(model, c.file), filepath.Join(model, c.base)
			read := func(p string) string { raw, _ := os.ReadFile(p); return string(raw) }
			sel := `[id="field-` + c.field + `"]`
			row := func(r string) string { return sel + ` [data-branch="` + r + `"]` }
			open := func() {
				t.Helper()
				e.open(c.route)
				e.reload()
				e.wait(`!!document.querySelector(` + jsString(sel+" .num") + `)`)
			}
			expand := func() {
				t.Helper()
				if !e.has(row("A")) {
					e.clickSel(sel + " [data-varied-toggle]")
				}
				e.wait(`!!document.querySelector(` + jsString(row("A")) + `)`)
			}
			shown := func(when string, want map[string]string) {
				t.Helper()
				expand()
				for r, state := range want {
					s := row(r)
					if r == "" {
						s = sel + " [data-branch-rest]"
					}
					var got string
					e.js(`document.querySelector(`+jsString(s+" .num")+`)?.dataset.sens || ""`, &got)
					if got != state {
						t.Errorf("%s: row %q shows %q, want %q", when, r, got, state)
					}
				}
			}
			before := read(base)
			open()
			e.srcPick(sel, "more:Varies by…")
			expand()
			e.sensPick(row("A"), "value")
			e.wait(`!!document.querySelector(` + jsString(row("A")+" input:not([readonly])") + `)`)
			e.typeIn(row("A")+" input", "0.03")
			e.mouseSave()
			saved := read(file)
			if !strings.Contains(saved, "value: 0.03}") || !strings.Contains(saved, "from_base: true}") || strings.Count(saved, "rating:") != 1 {
				t.Errorf("the rows left on Base are not saved so:\n%s", saved)
			}
			own := map[string]string{"A": "value", "BBB": "base", "AAA": "base", "": "base"}
			shown("saved", own)
			if read(base) != before {
				t.Error("the save changed the base's file")
			}
			e.screenshot("asset_rows_" + c.name)
			// The base: BBB's rate changes, and A's comes to be the one typed.
			after := strings.Replace(strings.Replace(before, "BBB, value: 0.0015", "BBB, value: 0.05", 1), "{rating: A, value: 0.0005}", "{rating: A, value: 0.03}", 1)
			if after == before || strings.Count(after, "0.03}") != 1 {
				t.Fatal("the fixture has not the rates")
			}
			writeTo(t, base, after)
			open()
			shown("reopened", own)
			var bbb string
			e.js(`document.querySelector(`+jsString(row("BBB"))+`).textContent`, &bbb)
			if !strings.Contains(bbb, "0.05") && !strings.Contains(bbb, "5%") {
				t.Errorf("BBB reads %q", bbb)
			}
			if read(file) != saved {
				t.Error("opening the page changed the file")
			}
			// Base picked for A: nothing is the stress's own.
			e.sensPick(row("A"), "base")
			if e.has("dialog[open]") {
				e.dialogNext("Back to the base?")
			}
			e.mouseSave()
			if got := read(file); strings.Contains(got, "rate:") {
				t.Errorf("every row on Base:\n%s", got)
			}
			e.noErrors("asset rows on Base")
		})
	}
}

// A portfolio whose classes' rates differ: one rating typed, and the rows
// left alone say each class's own, saved as such and reopened so.
func TestAssetStressRowsEachClassesOwn(t *testing.T) {
	e, model := sn3aEnv(t, "assets_coverage", `{name: "up", portfolios: ["coverage"]}`)
	files, _ := filepath.Glob(filepath.Join(model, "sens", "*up.yaml"))
	if len(files) != 1 {
		t.Fatalf("stress files %v", files)
	}
	const sel = `[id="field-defaults.rate"]`
	e.openStress("up", "coverage", "class/bonds/credit")
	e.wait(`!!document.querySelector(` + jsString(sel+" .num") + `)`)
	e.srcPick(sel, "more:Varies by…")
	e.wait(`!!document.querySelector(".kmenu button[data-value='dim:rating']")`)
	e.clickSel(".kmenu button[data-value='dim:rating']")
	row := func(r string) string { return sel + ` [data-branch="` + r + `"]` }
	e.wait(`!!document.querySelector(` + jsString(row("AA")) + `)`)
	e.sensPick(row("AA"), "value")
	e.wait(`!!document.querySelector(` + jsString(row("AA")+" input:not([readonly])") + `)`)
	e.typeIn(row("AA")+" input", "0.03")
	e.mouseSave()
	raw, _ := os.ReadFile(files[0])
	if saved := string(raw); !strings.Contains(saved, "value: 0.03}") || !strings.Contains(saved, "from_base: true}") || strings.Count(saved, "value:") != 1 {
		t.Errorf("the rows left alone are not each class's own:\n%s", saved)
	}
	shown := func(when string) {
		t.Helper()
		if !e.has(row("AA")) {
			e.clickSel(sel + " [data-varied-toggle]")
			e.wait(`!!document.querySelector(` + jsString(row("AA")) + `)`)
		}
		var rest struct{ State, Text string }
		e.js(`(() => { const n = document.querySelector(`+jsString(sel+" [data-branch-rest] .num")+`); return { State: n.dataset.sens, Text: n.textContent }; })()`, &rest)
		if rest.State != "base" || !strings.Contains(rest.Text, "each class's own") {
			t.Errorf("%s: any other rating shows %+v", when, rest)
		}
	}
	shown("saved")
	e.screenshot("asset_rows_spread")
	e.reload()
	e.wait(`!!document.querySelector(` + jsString(sel+" .num") + `)`)
	shown("reopened")
	if b := e.banners(); strings.TrimSpace(b) != "" {
		t.Errorf("the page says %q", b)
	}
	e.noErrors("each class's own")
}

// A class whose rates are a table by rating: one rating typed, the others
// left on Base, are the table's, in the file, on the page and in the check.
func TestAssetStressRowsOverTable(t *testing.T) {
	e, model := sn3aEnv(t, "alm", `{name: "up", portfolios: ["starter"]}`)
	file, base := filepath.Join(model, "sens", "starter_up.yaml"), filepath.Join(model, "assets", "bonds_assumptions.yaml")
	writeTo(t, filepath.Join(model, "assets", "rates.csv"), "rating,value\nAAA,0.0001\nAA,0.0002\nA,0.0005\nBBB,0.0015\nBB,0.006\n")
	writeTo(t, base, "format_version: 3\ninvestment_expense: 0.001\ndefaults: {rate: {from_table: rates.csv}}\n")
	const sel = `[id="field-defaults.rate"]`
	row := func(r string) string { return sel + ` [data-branch="` + r + `"]` }
	e.openStress("up", "starter", "class/bonds/credit")
	e.reload()
	e.wait(`!!document.querySelector(` + jsString(sel+" .num") + `)`)
	e.srcPick(sel, "more:Varies by…")
	e.quietPage()
	if e.has(".kmenu button[data-value='dim:rating']") {
		e.clickSel(".kmenu button[data-value='dim:rating']")
	}
	e.wait(`!!document.querySelector(` + jsString(row("A")) + `)`)
	e.sensPick(row("A"), "value")
	e.wait(`!!document.querySelector(` + jsString(row("A")+" input:not([readonly])") + `)`)
	e.typeIn(row("A")+" input", "0.03")
	e.mouseSave()
	raw, _ := os.ReadFile(file)
	if saved := string(raw); !strings.Contains(saved, "value: 0.03") || !strings.Contains(saved, "from_base: true}") || strings.Contains(saved, "rates.csv") {
		t.Errorf("the rows left on Base are not saved so:\n%s", saved)
	}
	e.reload()
	e.wait(`!!document.querySelector(` + jsString(sel+" .num") + `)`)
	if !e.has(row("A")) {
		e.clickSel(sel + " [data-varied-toggle]")
		e.wait(`!!document.querySelector(` + jsString(row("A")) + `)`)
	}
	var got string
	e.js(`["A", "BBB"].map((r) => { const n = document.querySelector('`+sel+` [data-branch="' + r + '"] .num'); return n.dataset.sens + " " + (n.querySelector("input")?.value || n.textContent); }).join("|")`, &got)
	if !strings.HasPrefix(got, "value 0.03|base ") || !strings.Contains(got, "rates.csv") {
		t.Errorf("reopened: %s", got)
	}
	if b := e.banners(); strings.TrimSpace(b) != "" {
		t.Errorf("the page says %q", b)
	}
	e.screenshot("asset_rows_table")
	e.noErrors("rows over a table")
}
