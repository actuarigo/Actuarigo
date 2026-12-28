//go:build e2e

package e2e

import (
	"path/filepath"
	"strings"
	"testing"
)

// A number of a block read from a table with its columns named is kept
// whole when another number of the block is typed on its page and saved,
// and opens again as the same table (ACT-458).
func TestSiblingEditKeepsTableColumns(t *testing.T) {
	const read = "{from_table: act458.csv, columns: {gender: sex}}"
	for _, c := range []struct {
		name, line, file, was, now string // the block put in the line's file
		route, kept, typed         string // the page, the number read and the one typed
		text, saved                string
	}{
		{"crediting", "fda", "liability_assumptions_fda.yaml", "    floor: 0.01  ", "    floor: " + read + "  ",
			"crediting", `[data-crediting="account_value.crediting"] [data-part="floor"] .num`, `[data-crediting="account_value.crediting"] [data-part="ceiling"]`, "0.19", "ceiling: 0.19"},
		{"market value adjustment", "fda", "liability_assumptions_fda.yaml", "\n  contract:\n", "\n  contract:\n    market_value_adjustment: {period_months: 12, market_rate: {tenor: 5y}, floor: -0.1, cap: " + read + "}\n",
			"features/mva", `[data-mva] [data-part="floor"] [data-field="MVA cap"]`, `[data-mva] [data-part="floor"]`, "-0.2", "floor: -0.2"},
		{"dynamic lapse", "fia", "liability_assumptions_fia.yaml", "\nlapse:\n", "\nlapse:\n  dynamic: {market_rate: {tenor: 5y}, sensitivity: 10, floor: 0.5, cap: " + read + "}\n",
			"lapse/dynamic", `[data-dyn="cap"] .num`, `[data-dyn="sensitivity"]`, "9", "sensitivity: 9"},
		{"loans", "endowment", "liability_assumptions_endowment.yaml", "\nlapse:\n", "\npolicy_loans:\n  loan_basis: cash_value\n  charged_rate: {tenor: 5y, scalar: 1.1, spread: " + read + "}\n\nlapse:\n",
			"loans", `[id="field-policy_loans.charged_rate"] [data-part="spread"] .num`, `[id="field-policy_loans.charged_rate"] [data-part="scalar"]`, "1.2", "scalar: 1.2"},
		{"income rider", "fia", "liability_assumptions_fia.yaml", "\n  contract:\n", "\n  contract:\n    glwb: {roll_up: {rate: 0.05, type: compound, years: 5}, ratchet: annual, withdrawal_pct_by_age: [{age: 50, value: 0.035}], utilization_by_age: [{age: 50, value: 0.5}], efficiency: 0.9, excess_treatment: dollar_for_dollar, fee_pct: " + read + "}\n",
			"riders/0", `[data-row="fee_pct"] .num`, `[data-row="efficiency"]`, "0.8", "efficiency: 0.8"},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			text := strings.Replace(e.readFile(c.file), c.was, c.now, 1)
			if !strings.Contains(text, read) {
				t.Fatalf("%s is not as the test expects", c.file)
			}
			writeTo(t, filepath.Join(e.td, c.file), text)
			writeTo(t, filepath.Join(e.td, "act458.csv"), "gender,value\nfemale,0.02\nmale,0.09\n")
			page := "/product/" + c.line + "/" + c.route
			shown := `document.querySelector(` + jsString(c.kept) + `)?.dataset.source === "table"`
			typed := `document.querySelector(` + jsString(c.typed) + `)`
			open := func() {
				t.Helper()
				e.open(page)
				e.wait(`!!` + typed + ` || !!document.querySelector("[data-mva-edit]")`)
				// The market value adjustment's terms may be folded.
				e.js(`(() => { const b = document.querySelector("[data-mva-edit]"); if (b && b.textContent === "Edit") b.click(); return true; })()`, nil)
				e.wait(`!!` + typed + ` && ` + shown)
			}
			open()
			e.typeAt(typed, "input", c.text)
			var saved bool
			e.js(saveClick, &saved)
			if got := e.readFile(c.file); !saved || strings.Count(got, read) != 1 || !strings.Contains(got, c.saved) {
				t.Errorf("saved %v: the file does not hold %s as it was and %s (%s):\n%s", saved, read, c.saved, e.banners(), got)
			}
			e.open("/product/" + c.line + "/mortality")
			open()
			e.noErrors(c.name)
		})
	}
}
