//go:build e2e

package e2e

import (
	"path/filepath"
	"strings"
	"testing"
)

// ACT-461: an index strategy's list by policy year that the product leaves
// blank, varied by sex on a sensitivity. The save leaves every other policy
// on the product ({from_base: true}), which gives no value; the page
// reopened it as raw rules, with no table page and no Default for the
// field. It reopens as its rows by sex, as the other lists' fields do, its
// table page edits it and keeps the link, and Default takes the field out of the
// file.
func TestSensitivityListOverBlankReopens(t *testing.T) {
	const key = "credit_multiplier_by_policy_year"
	for _, c := range []struct{ line, item, method, block string }{
		{"fia", "SPEC_3Y", "specified", "fixed_indexed_annuity"},
		{"iul", "SP500_CAP", "cap", "indexed_universal_life"},
	} {
		t.Run(c.line, func(t *testing.T) {
			var e *env
			var route, path string
			if c.line == "fia" {
				e = newItemSrcEnv(t)
				path, route = filepath.Join(e.td, "sens", "is_fia.yaml"), sensRoute(itemSrcSens, "fia", "strategies/7")
			} else {
				e = newEnv(t)
				path, route = e.sensFile("lists", "liability_assumptions_iul.yaml"), sensRoute("lists", "iul", "strategies/0")
				e.addSens("lists", "iul", path)
			}
			sel := `[data-strategy=` + c.item + `] [data-row="` + key + `"]`
			reopen := func(want string) {
				t.Helper()
				e.coldOpen(route)
				e.wait(fieldBox(sel) + `?.dataset.view !== undefined`)
				if src, text := e.srcShown(sel); src+" "+text != want {
					t.Fatalf("reopened as %s %q, want %s\n%s", src, text, want, kb8Read(t, path))
				}
			}
			const table = "Varies by Sex · 3 rules"
			start := kb8Read(t, path)
			reopen("Base 1")
			// Each sex typed, every other policy left on the product.
			e.srcPick(sel, "more:Varies by…")
			e.wait(`!!document.querySelector('.kmenu button[data-value="dim:sex"]')`)
			e.clickSel(`.kmenu button[data-value="dim:sex"]`)
			for sex, x := range map[string]string{"female": "1.1", "male": "1.3"} {
				row := sel + ` [data-branch="` + sex + `"]`
				e.wait(`!!document.querySelector(` + jsString(row) + `)`)
				e.sensPick(row, "value")
				e.wait(`!!document.querySelector(` + jsString(row+" input:not([readonly])") + `)`)
				e.typeIn(row+" input", x)
			}
			e.saveSens("varied by sex")
			if text := kb8Read(t, path); !strings.Contains(text, "- {from_base: true}") {
				t.Fatalf("every other policy is not left on the product:\n%s", text)
			}
			reopen(table)
			// Reopened, it is the field it was before the save: Table… has
			// Choose a file…, and a save with nothing changed keeps every
			// byte.
			saved := kb8Read(t, path)
			e.srcPick(sel, "drawer")
			e.wait(`!!document.querySelector(".kbrowser [data-browser-browse]")`)
			reopen(table)
			if msg := e.saveDocument(path); msg != "" || kb8Read(t, path) != saved {
				t.Fatalf("a save with nothing changed (%q) rewrote the file:\n%s", msg, kb8Read(t, path))
			}
			// Default leaves nothing behind: the file is its bytes before the
			// first save.
			reopen(table)
			e.srcPick(sel, "default")
			e.saveSens("Default, nothing typed")
			if text := kb8Read(t, path); text != start {
				t.Fatalf("on Default the file is not what it was:\n%s\nwant\n%s", text, start)
			}
			reopen("Base 1")

			const lists = "{sex: female, value: [1.1, 1.2]}"
			writeTo(t, path, start+c.block+":\n  strategies:\n    change_by_name:\n      - name: "+c.item+"\n        method: "+c.method+"\n        "+key+
				":\n          - "+lists+"\n          - {sex: male, value: [1.3]}\n          - {from_base: true}\n")
			reopen(table)
			e.clickSel(sel + " [data-varied-toggle]")
			e.wait(`!!document.querySelector(` + jsString(sel+" [data-table-open]") + `)`)
			e.clickSel(sel + " [data-table-open]")
			const cell = `[data-table-page-of] input[data-row='0'][data-col='0']`
			e.wait(`document.querySelector("` + cell + `")?.value === "1.1"`)
			e.typeIn(cell, "1.4")
			e.saveSens("the table page")
			if text := kb8Read(t, path); !strings.Contains(text, "{sex: female, value: [1.4, 1.2]}") || !strings.Contains(text, "{sex: male, value: [1.3]}") || !strings.Contains(text, "- {from_base: true}") {
				t.Fatalf("the table page's save changed more than its cell:\n%s", text)
			}
			reopen(table)
			e.srcPick(sel, "default")
			e.saveSens("Default")
			if text := kb8Read(t, path); strings.Contains(text, key) || strings.Contains(text, "strategies") {
				t.Errorf("on Default the file still changes the strategy:\n%s", text)
			}
			// Base, on the lists again, does the same.
			writeTo(t, path, saved)
			reopen(table)
			e.srcPick(sel, "base")
			e.dialogNext("Back to the base?")
			e.wait(`!document.querySelector("dialog[open]")`)
			e.saveSens("Base")
			if text := kb8Read(t, path); text != start {
				t.Errorf("on Base the file is not what it was:\n%s\nwant\n%s", text, start)
			}
			reopen("Base 1")
			e.noErrors("the strategy")
		})
	}
}

// Every list that has a value by policy year, with the same rules over a
// product that leaves it blank: the page's link opens the table page, which
// shows each sex's list, edits one, and keeps the others and the link.
// (Riders have no list by policy year; a guarantee's, varied, is its rules
// editor on a product too: TestSensitivityGuaranteeListOverBlank.)
func TestSensitivityListOverBlankTablePages(t *testing.T) {
	const rules = "\n%s- {sex: female, value: [0.05, 0.04]}\n%s- {sex: male, value: [0.03, 0.02]}\n%s- {from_base: true}\n"
	at := func(indent string) string { return strings.ReplaceAll(rules, "%s", indent) }
	for _, c := range []struct{ name, line, base, blank, route, key, over string }{
		{"commission", "iul", "liability_assumptions_iul.yaml", "      rate_by_policy_year: [0.90, 0.05, 0.05, 0.05, 0.05, 0.02]\n", "commissions/1", "commissions.items[1].rate_by_policy_year",
			"commissions:\n  items:\n    change_by_name:\n      - name: Commission up to target\n        charged_on: premium_up_to_target\n        rate_by_policy_year:" + at("          ") + "        from_policy_year: ~\n"},
		{"expense", "iul", "liability_assumptions_iul.yaml", "      rate: 300.00\n", "expenses/0", "expenses.items[0].rate_by_policy_year",
			"expenses:\n  items:\n    change_by_name:\n      - name: Acquisition per policy\n        counts_as: acquisition\n        charged_on: per_policy\n        rate_by_policy_year:" + at("          ") + "        from_policy_year: ~\n"},
		{"income rider", "fiag", "fia_glwb.yaml", "      utilization_by_age: [{age: 60, value: 0.10}, {age: 65, value: 0.50}, {age: 70, value: 0.80}, {age: 75, value: 0.95}]\n", "riders/0", "fixed_indexed_annuity.contract.glwb.utilization_by_policy_year",
			"fixed_indexed_annuity:\n  contract:\n    glwb:\n      utilization_by_policy_year:" + strings.ReplaceAll(strings.ReplaceAll(at("        "), "0.04]", "0.06]"), "0.02]", "0.04]")},
		{"fixed account", "fia", "liability_assumptions_fia.yaml", "      declared_rate_by_policy_year: [0.030, 0.0275, 0.025]\n", "fixed/11", "fixed_indexed_annuity.strategies[11].declared_rate_by_policy_year",
			"fixed_indexed_annuity:\n  strategies:\n    change_by_name:\n      - name: FIXED\n        method: fixed\n        declared_rate_by_policy_year:" + at("          ")},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newItemSrcEnvOr(t, c.line)
			base := filepath.Join(e.td, c.base)
			text := kb8Read(t, base)
			if !strings.Contains(text, c.blank) {
				t.Fatalf("the product does not give %q", c.blank)
			}
			writeTo(t, base, strings.Replace(text, c.blank, "", 1))
			path := e.sensFile("blank", c.base)
			start := kb8Read(t, path)
			writeTo(t, path, start+c.over)
			e.addSens("blank", c.line, path)
			e.coldOpen(sensRoute("blank", c.line, c.route))
			link := `#main a[data-table-open][href*="` + c.key + `"]`
			// (Rows by sex are folded until opened.)
			toggle := `#main [data-row="` + c.key[strings.LastIndex(c.key, ".")+1:] + `"] [data-varied-toggle]`
			e.wait(`!!document.querySelector(` + jsString(link+", "+toggle) + `)`)
			if e.has(toggle) {
				e.clickSel(toggle)
				e.wait(`!!document.querySelector(` + jsString(link) + `)`)
			}
			e.clickSel(link)
			const cell = `[data-table-page-of] input[data-row='0'][data-col='0']`
			e.wait(`document.querySelector("` + cell + `")?.value === "0.05"`)
			e.typeIn(cell, "0.045")
			e.saveSens("the table page")
			if got, want := kb8Read(t, path), start+strings.Replace(c.over, "[0.05, ", "[0.045, ", 1); got != want {
				t.Errorf("the table page's save changed more than its cell:\n%s\nwant\n%s", got, want)
			}
			e.noErrors("the table page")
		})
	}
}

// A secondary guarantee's premium load, the same: its rules editor changes
// the one row typed in, and every other policy stays on the product.
func TestSensitivityGuaranteeListOverBlank(t *testing.T) {
	e := newEnv(t)
	const name, load = "liability_assumptions_iul.yaml", "      premium_load_by_policy_year: [0.10, 0.05]\n"
	base := filepath.Join(e.td, name)
	text := kb8Read(t, base)
	if !strings.Contains(text, load) {
		t.Fatal("the guarantee has no premium load")
	}
	writeTo(t, base, strings.Replace(text, load, "", 1))
	path := e.sensFile("blank", name)
	saved := kb8Read(t, path) + "indexed_universal_life:\n  secondary_guarantees:\n    change_by_name:\n      - name: nlg\n        kind: shadow_account\n        premium_load_by_policy_year:\n" +
		"          - {sex: female, value: [0.05, 0.04]}\n          - {sex: male, value: [0.03]}\n          - {from_base: true}\n"
	writeTo(t, path, saved)
	e.addSens("blank", "iul", path)
	e.coldOpen(sensRoute("blank", "iul", "features/secondary_guarantees"))
	const item, row = `#main .item[data-item='nlg']`, `#main .item[data-item="nlg"] [data-group-row="premium_load"]`
	e.wait(`!!document.querySelector(` + jsString(item) + `)`)
	if !e.has(row) {
		e.clickSel(item + " .ihead")
	}
	e.wait(`!!document.querySelector(` + jsString(row) + `)`)
	const box = `[...document.querySelector('` + row + `').querySelectorAll("input")].find((i) => i.value === "0.03")`
	e.js(`(document.querySelector('`+row+`').querySelector("[data-edit]")?.click(), true)`, nil)
	e.wait(`!!(` + box + `)`)
	e.js(`(() => { const i = `+box+`; i.focus(); i.value = "0.035"; i.dispatchEvent(new Event("input", { bubbles: true })); i.dispatchEvent(new Event("change", { bubbles: true })); i.blur(); return true; })()`, nil)
	e.saveSens("the guarantee")
	if got, want := kb8Read(t, path), strings.Replace(saved, "[0.03]", "[0.035]", 1); got != want {
		t.Errorf("the save changed more than its row:\n%s\nwant\n%s", got, want)
	}
	e.noErrors("the guarantee")
}

// newItemSrcEnvOr is the item-source model, or for the IUL (not in it) the
// standard one.
func newItemSrcEnvOr(t *testing.T, line string) *env {
	if line == "iul" {
		return newEnv(t)
	}
	return newItemSrcEnv(t)
}
