//go:build e2e

package e2e

import (
	"strings"
	"testing"
)

// ACT-461: an index strategy's page on a sensitivity offers Base, as every
// other list's item page does. A value the sensitivity holds stays its own
// while the product says the same, so Base is the one way to let go of it:
// picked, the field and what it is held with go back, and the save leaves the
// file as it was before. The product's own page has no Base.
func TestStrategyFieldsOfferBase(t *testing.T) {
	for _, c := range []struct{ line, file, block, route, item string }{
		{"fia", "liability_assumptions_fia.yaml", "fixed_indexed_annuity", "strategies/0", "SP500_CAP"},
		{"iul", "liability_assumptions_iul.yaml", "indexed_universal_life", "strategies/0", "SP500_CAP"},
	} {
		t.Run(c.line, func(t *testing.T) {
			e := newItemSrcEnvOr(t, c.line)
			path := e.sensFile("strategy", c.file)
			e.addSens("strategy", c.line, path)
			start, product := kb8Read(t, path), e.readFile(c.file)
			box := "[data-strategy=" + c.item + "]"
			row := func(k string) string { return box + ` [data-row="` + k + `"]` }
			open := func() {
				t.Helper()
				e.coldOpen(sensRoute("strategy", c.line, c.route))
				e.wait(`!!document.querySelector(` + jsString(row("term_months")+" .src") + `)`)
			}
			choose := func(sel, value string) {
				t.Helper()
				e.js(`(() => { const s = document.querySelector(`+jsString(sel+" select")+`); s.value = `+jsString(value)+`; s.dispatchEvent(new Event("change", { bubbles: true })); return true; })()`, nil)
			}
			whole := func(what string) {
				t.Helper()
				e.saveSens(what)
				if got := kb8Read(t, path); got != start {
					t.Errorf("%s: Base left\n%s", what, got)
				}
				if e.readFile(c.file) != product {
					t.Fatalf("%s: the save wrote the product", what)
				}
			}

			// A cap and the term it is given for: Base on the cap names both.
			open()
			for _, k := range []string{"term_months", "cap_by_policy_year", "participation", "floor", "credit_multiplier_by_policy_year", "index.dividend_yield"} {
				if src, text := e.srcShown(row(k)); src != "Base" {
					t.Errorf("%s opens on %s %q, want Base", k, src, text)
				}
			}
			e.srcValueFirst(row("term_months"), "24")
			e.saveSens("a term")
			term := kb8Read(t, path)
			if !strings.Contains(term, "term_months: 24") {
				t.Fatalf("saved\n%s", term)
			}
			// (The cap typed on its table page, one rate for every year.)
			writeTo(t, path, start+c.block+":\n  strategies:\n    change_by_name:\n      - name: "+c.item+"\n        method: cap\n        term_months: 24\n        cap_by_policy_year: [0.05]\n")
			open()
			e.srcPick(row("cap_by_policy_year"), "base")
			if ask := e.dialogText(); !strings.Contains(ask, "Crediting term") || !strings.Contains(ask, "go back to the base's values") {
				t.Errorf("the question does not name the term: %q", ask)
			}
			e.dialogNext("Back to the base?")
			e.wait(`!document.querySelector("dialog[open]")`)
			for _, k := range []string{"term_months", "cap_by_policy_year"} {
				if src, text := e.srcShown(row(k)); src != "Base" {
					t.Errorf("Base picked on the cap, %s shows %s %q", k, src, text)
				}
			}
			whole("a cap and its term")

			// The product's own values, held: they run as the product's, stay
			// the sensitivity's own on the page, and Base lets go of each.
			writeTo(t, path, start+c.block+":\n  strategies:\n    change_by_name:\n      - name: "+c.item+"\n        method: cap\n        term_months: 12\n        floor: ~\n        participation: 1\n")
			run := func(file string) map[string]string {
				if c.line == "iul" {
					return e.kb8Run(c.line, file)
				}
				return nil // (the FIA model's lines are the replay's, not the run's)
			}
			if d := kb8Differ(run(""), run(path)); len(d) > 0 {
				t.Errorf("the product's own values, held, run otherwise: %v", d)
			}
			open()
			if src, _ := e.srcShown(row("term_months")); src != "Value" {
				t.Errorf("a held term shows %s, want Value", src)
			}
			for _, k := range []string{"term_months", "participation", "floor"} {
				if src, _ := e.srcShown(row(k)); src == "Base" {
					continue // gone back with the one before
				}
				e.srcPick(row(k), "base")
				e.js(`(async () => { for (let i = 0; i < 10; i++) { const b = document.querySelector("dialog .dfoot .primary"); if (b) { b.click(); return true; } await new Promise((r) => setTimeout(r, 50)); } return false; })()`, nil)
				e.wait(fieldBox(row(k)) + `?.querySelector(".src").textContent.startsWith("Base")`)
			}
			whole("the product's values held")

			// The choices: another index, the return measured, the method.
			open()
			choose(row("index"), "NDX")
			e.segIn(box, "Index return", "Monthly average")
			e.saveSens("another index")
			if got := kb8Read(t, path); !strings.Contains(got, "NDX") || !strings.Contains(got, "monthly_average") {
				t.Errorf("the index saved as\n%s", got)
			}
			open()
			choose(row("index"), "\x00base")
			e.dialogNext("Back to the base?") // (its return goes back with it)
			e.wait(`!document.querySelector("dialog[open]")`)
			whole("another index")
			open()
			choose(row("method"), "trigger")
			e.wait(`!!document.querySelector(` + jsString(row("trigger_level")) + `)`)
			e.saveSens("another method")
			open()
			choose(row("method"), "\x00base")
			e.js(`(async () => { for (let i = 0; i < 10; i++) { const b = document.querySelector("dialog .dfoot .primary"); if (b) { b.click(); return true; } await new Promise((r) => setTimeout(r, 50)); } return false; })()`, nil)
			e.wait(`!!document.querySelector(` + jsString(row("cap_by_policy_year")) + `)`)
			whole("another method")

			// The product's page offers none.
			e.coldOpen("/product/" + c.line + "/" + c.route)
			e.wait(`!!document.querySelector(` + jsString(row("term_months")+" .src") + `)`)
			for _, x := range e.sensMenu(row("term_months")) {
				if strings.HasPrefix(x, "Base") {
					t.Error("the product's own page offers Base")
				}
			}
			if e.has(box + " [data-seg-base]") {
				t.Error("the product's own page offers Base on a choice")
			}
			e.noErrors("a strategy")
		})
	}
}
