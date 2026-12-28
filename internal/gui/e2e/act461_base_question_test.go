//go:build e2e

package e2e

import (
	"path/filepath"
	"strings"
	"testing"
)

// Base on a number takes the settings it is held with back too, and Base on
// a setting the numbers given for it (ACT-461). The question names every
// input that loses its value, whichever of them Base is picked on; Cancel
// keeps them all, on a source field and on a choice; taken, each is on Base
// at once, before the save.
func TestSensitivityBaseNamesWhatGoesWithIt(t *testing.T) {
	const row = `.kcostitem [data-row="%s"]`
	const back = " go back to the base's values: what this sensitivity sets for them is dropped."
	const commission = "Renewal commission on account value\n        charged_on: premium\n        rate_by_policy_year: [0.03]\n        from_policy_year: 3\n"
	const expense = "Maintenance share of account value\n        counts_as: maintenance\n        charged_on: premium\n        rate_by_policy_year: [0.03]\n        from_policy_year: 3\n"
	three := []string{"charged_on", "rate_by_policy_year", "from_policy_year"}
	byYear := "        rate_by_policy_year: [0.002, 0.001]\n        from_policy_year: 3\n"
	for _, c := range []struct {
		name, list, route, item, pick string
		rows                          []string
		ask                           string
	}{
		{"rate", "expenses", "expenses/3", "Maintenance share of account value\n        counts_as: maintenance\n        charged_on: account_value\n" + byYear, "rate_by_policy_year", three[1:],
			"Rate and From policy year go back to the base's values: what this sensitivity sets for them is dropped."},
		{"first year", "expenses", "expenses/3", "Maintenance share of account value\n        counts_as: maintenance\n        charged_on: account_value\n" + byYear, "from_policy_year", three[1:],
			"From policy year and Rate by policy year go back to the base's values: what this sensitivity sets for them is dropped."},
		{"choice", "expenses", "expenses/2", "Maintenance per policy\n        counts_as: maintenance\n        charged_on: premium\n        rate: 0.03\n", "charged_on", []string{"charged_on", "rate"},
			"Charged on and Rate go back to the base's values: what this sensitivity sets for them is dropped."},
		{"choice, a first year too", "expenses", "expenses/3", expense, "charged_on", three, "Charged on, Rate by policy year and From policy year" + back},
		{"first year, a choice too", "expenses", "expenses/3", expense, "from_policy_year", three, "From policy year, Charged on and Rate by policy year" + back},
		{"rate, both too", "expenses", "expenses/3", expense, "rate_by_policy_year", three, "Rate, Charged on and From policy year" + back},
		{"a commission's choice, a first year too", "commissions", "commissions/1", commission, "charged_on", three, "Charged on, Rate by policy year and From policy year" + back},
		{"a commission's first year, a choice too", "commissions", "commissions/1", commission, "from_policy_year", three, "From policy year, Charged on and Rate by policy year" + back},
		{"a commission's rate, both too", "commissions", "commissions/1", commission, "rate_by_policy_year", three, "Rate, Charged on and From policy year" + back},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newItemSrcEnv(t)
			path := filepath.Join(e.td, "sens", "is_fia.yaml")
			start := kb8Read(t, path)
			saved := start + c.list + ":\n  items:\n    change_by_name:\n      - name: " + c.item
			writeTo(t, path, saved)
			sel := strings.Replace(row, "%s", c.pick, 1)
			pick := func() {
				t.Helper()
				e.wait(`!!document.querySelector(` + jsString(sel) + `)`)
				if e.has(sel + " .src") {
					e.srcPick(sel, "base")
				} else {
					e.js(`(() => { const s = document.querySelector(`+jsString(sel+" select")+`); s.value = "\u0000base"; s.dispatchEvent(new Event("change", { bubbles: true })); return true; })()`, nil)
				}
				if text := e.dialogText(); !strings.Contains(text, c.ask) {
					t.Errorf("asked %q, want %q", text, c.ask)
				}
			}
			e.coldOpen(sensRoute(itemSrcSens, "fia", c.route))
			pick()
			e.js(`([...document.querySelectorAll("dialog .dfoot button")].find((b) => b.textContent === "Cancel").click(), true)`, nil)
			e.wait(`!document.querySelector("dialog[open]")`)
			if msg := e.saveDocument(path); msg != "" || kb8Read(t, path) != saved {
				t.Errorf("Cancel (%q) changed the file:\n%s", msg, kb8Read(t, path))
			}
			pick()
			e.dialogNext("Back to the base?")
			e.wait(`!document.querySelector("dialog[open]")`)
			for _, k := range c.rows {
				if r := strings.Replace(row, "%s", k, 1); !e.has(r+` [data-sens="base"]`) && !e.has(r+` [data-sens-choice="base"]`) {
					var text string
					e.js(`document.querySelector(`+jsString(r)+`)?.textContent || "no row"`, &text)
					t.Errorf("before the save %s is not on Base: %s", k, text)
				}
			}
			e.saveSens("Base")
			if text := kb8Read(t, path); text != start {
				t.Errorf("Base left the file as:\n%s\nwant\n%s", text, start)
			}
			e.noErrors("Base")
		})
	}
}

// Base on a choice that sets several inputs at once names those the
// sensitivity gives otherwise: a rate's scale and spread, an index's dividend
// yield and return, what a renewal is solved with. Cancel keeps them, and
// taken, the save leaves the file as it was before.
func TestSensitivityBaseNamesPartsOfAChoice(t *testing.T) {
	const back = " go back to the base's values: what this sensitivity sets for them is dropped."
	declared := func(rate string) string {
		return "      - name: FIXED_MKT\n        method: fixed\n        declared_rate_by_policy_year: {" + rate + "}\n"
	}
	const capped = "      - name: SP500_CAP\n        method: cap\n        term_months: 12\n"
	for _, c := range []struct{ name, line, route, item, row, ask string }{
		{"a spread", "fia", "fixed/12", declared("tenor: 5y, scalar: 1.0, spread: -0.01"), "declared_rate_by_policy_year", "Declared rate and Spread" + back},
		{"a spread, IUL", "iul", "fixed/7", declared("tenor: 5y, scalar: 1.0, spread: -0.02"), "declared_rate_by_policy_year", "Declared rate and Spread" + back},
		{"a scale and a spread", "fia", "fixed/12", declared("tenor: 5y, scalar: 1.1, spread: -0.01"), "declared_rate_by_policy_year", "Declared rate, Scale and Spread" + back},
		{"an earned rate", "fia", "fixed/12", declared("tenor: ~, scalar: ~, spread: ~, earned_rate: portfolio, target_spread: 0.01"), "declared_rate_by_policy_year", "Declared rate, Earned rate and Target spread" + back},
		{"an index", "fia", "strategies/0", "      - name: SP500_CAP\n        index: {scenario: ~, name: NDX, measure: monthly_average, dividend_yield: 0.01}\n", "index", "Index, Dividend yield and Index return" + back},
		{"a renewal", "fia", "strategies/0", capped + "        renewal:\n          solve: cap\n          guaranteed: 0.02\n          pricing: {volatility: 0.2, risk_free: {tenor: ~, rate: 0.03}}\n", "renewal.solve", "Solved at renewal, Guaranteed, Volatility and Risk-free rate" + back},
		{"a budget credited", "fia", "strategies/7", "      - name: SPEC_3Y\n        method: specified\n        term_months: 36\n        credit_by_policy_year: ~\n        renewal:\n          budget: specified\n", "renewal", "Credit is, Credit by policy year and Option budget at renewal" + back},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newItemSrcEnvOr(t, c.line)
			file, block := "liability_assumptions_fia.yaml", "fixed_indexed_annuity"
			if c.line == "iul" {
				file, block = "liability_assumptions_iul.yaml", "indexed_universal_life"
			}
			path := e.sensFile("parts", file)
			start := kb8Read(t, path)
			saved := start + block + ":\n  strategies:\n    change_by_name:\n" + c.item
			writeTo(t, path, saved)
			e.addSens("parts", c.line, path)
			e.coldOpen(sensRoute("parts", c.line, c.route))
			sel := `[data-strategy] [data-row="` + c.row + `"]`
			pick := func() {
				t.Helper()
				e.wait(`!!document.querySelector(` + jsString(sel+" [data-seg-base]") + `)`)
				if e.has(sel + " select") {
					e.js(`(() => { const s = document.querySelector(`+jsString(sel+" select")+`); s.value = "\u0000base"; s.dispatchEvent(new Event("change", { bubbles: true })); return true; })()`, nil)
				} else {
					e.clickSel(sel + " [data-seg-base]")
				}
				if text := e.dialogText(); !strings.Contains(text, c.ask) {
					t.Errorf("asked %q, want %q", text, c.ask)
				}
			}
			pick()
			e.js(`([...document.querySelectorAll("dialog .dfoot button")].find((b) => b.textContent === "Cancel").click(), true)`, nil)
			e.wait(`!document.querySelector("dialog[open]")`)
			if msg := e.saveDocument(path); msg != "" || kb8Read(t, path) != saved {
				t.Errorf("Cancel (%q) changed the file:\n%s", msg, kb8Read(t, path))
			}
			pick()
			e.dialogNext("Back to the base?")
			e.wait(`!document.querySelector("dialog[open]")`)
			e.saveSens("Base")
			if text := kb8Read(t, path); text != start {
				t.Errorf("Base left the file as:\n%s\nwant\n%s", text, start)
			}
			e.noErrors("Base")
		})
	}
}
