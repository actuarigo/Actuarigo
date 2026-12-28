//go:build e2e

package e2e

import (
	"strings"
	"testing"
)

// A list by policy year varied by a field is a row per value on a
// sensitivity's page, and each row's link opens the table page on that row's
// own list: typed there, no other row changes. A row of one year is a number
// typed in place; its menu's By policy year opens its list.
func TestVariedRowLinksToItsOwnList(t *testing.T) {
	const rows = "\n%s- {sex: female, value: [0.05, 0.04]}\n%s- {sex: male, value: [0.03, 0.02]}\n%s- {value: [0.025]}\n"
	over := strings.ReplaceAll(rows, "%s", "          ")
	const file = "liability_assumptions_iul.yaml"
	for _, c := range []struct{ name, route, key, over string }{
		{"commission", "commissions/1", "rate_by_policy_year", "commissions:\n  items:\n    change_by_name:\n      - name: Commission up to target\n        charged_on: premium_up_to_target\n        rate_by_policy_year:" + over + "        from_policy_year: ~\n"},
		{"expense", "expenses/0", "rate_by_policy_year", "expenses:\n  items:\n    change_by_name:\n      - name: Acquisition per policy\n        counts_as: acquisition\n        charged_on: per_policy\n        rate: ~\n        rate_by_policy_year:" + over + "        from_policy_year: ~\n"},
		{"strategy", "strategies/0", "cap_by_policy_year", "indexed_universal_life:\n  strategies:\n    change_by_name:\n      - name: SP500_CAP\n        method: cap\n        term_months: 12\n        cap_by_policy_year:" + over},
		{"fixed account", "fixed/6", "declared_rate_by_policy_year", "indexed_universal_life:\n  strategies:\n    change_by_name:\n      - name: FIXED\n        method: fixed\n        declared_rate_by_policy_year:" + over},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			path := e.sensFile("rows", file)
			saved := kb8Read(t, path) + c.over
			writeTo(t, path, saved)
			e.addSens("rows", "iul", path)
			sel := `#main [data-row="` + c.key + `"]`
			open := func() {
				t.Helper()
				e.coldOpen(sensRoute("rows", "iul", c.route))
				e.wait(`!!document.querySelector(` + jsString(sel+" [data-varied-toggle]") + `)`)
				if !e.has(sel + ` [data-branch="male"]`) {
					e.clickSel(sel + " [data-varied-toggle]")
				}
				e.wait(`!!document.querySelector(` + jsString(sel+` [data-branch="male"]`) + `)`)
			}
			const cell = `[data-table-page-of] input[data-row='0'][data-col='0']`
			edit := func(what, shown, typed, from, to string) {
				t.Helper()
				e.wait(`!!document.querySelector("` + cell + `")`)
				var got string
				e.js(`document.querySelector("`+cell+`").value`, &got)
				if got != shown {
					t.Errorf("%s opens the table page on the list starting %q, want %q", what, got, shown)
				}
				e.typeIn(cell, typed)
				e.saveSens(what)
				want := strings.Replace(saved, from, to, 1)
				if text := kb8Read(t, path); text != want {
					t.Fatalf("%s changed\n%s\nwant\n%s", what, text, want)
				}
				saved = want
			}
			open()
			e.clickSel(sel + ` [data-branch="male"] a[data-table-open]`)
			edit("Male's link", "0.03", "0.035", "[0.03, ", "[0.035, ")
			open()
			e.clickSel(sel + ` [data-branch="female"] a[data-table-open]`)
			edit("Female's link", "0.05", "0.045", "[0.05, ", "[0.045, ")
			open()
			if e.has(sel + ` [data-branch-rest] a[data-table-open]`) {
				t.Error("one year is a link, want a number typed in place")
			}
			e.sensPick(sel+` [data-branch-rest]`, "more:By policy year")
			edit("Any other's By policy year", "0.025", "0.015", "value: [0.025]", "value: [0.015]")
			e.noErrors("the rows' table pages")
		})
	}
}
