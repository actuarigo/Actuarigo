//go:build e2e

package e2e

import (
	"testing"
)

// fullSource checks the source field matched by sel is the one full source
// field: its menu offers the in-force file's columns (under In-force
// column, at least one a pick) and Varies by…, as every number that can
// vary by policy does.
func (e *env) fullSource(sel string) {
	e.t.Helper()
	e.js(`(document.querySelector(`+jsString(sel)+`)?.scrollIntoView({block: "center"}), true)`, nil)
	e.openMenu(sel)
	cols := e.menuColumns()
	var varies bool
	e.js(`!!document.querySelector(".kmenu button[data-value='more:Varies by…']")`, &varies)
	picks := 0
	for _, c := range cols {
		if !c.Disabled {
			picks++
		}
	}
	if picks == 0 || !varies {
		e.t.Errorf("%s: %d in-force columns to pick (%v), Varies by… %v; want the full source field", sel, picks, cols, varies)
	}
	e.js(`(document.querySelectorAll(".kmenu").forEach(m => m.remove()), true)`, nil)
}

// The life keys that were one value for the line (dividend years, the
// interest adjustment's scale rate, the reversionary bonus' years, ISWL's
// guaranteed fund rate and death benefit floor, the loan collateral's rate,
// expense inflation) are each the full source field on its page: Value,
// an in-force column, or Varies by….
func TestLifeKeysFullSourceField(t *testing.T) {
	t.Run("dividends", func(t *testing.T) {
		e := newParEnv(t)
		e.open("/product/wl/dividends")
		e.fullSource("[id='field-dividends.first_dividend_year'] [data-varied]")
		e.open("/product/wl/dividends/terminal")
		e.fullSource("[id='field-dividends.terminal_dividend_from_year'] [data-varied]")
		e.open("/product/wl/dividends/interest_adjustment")
		e.wait(`!!document.querySelector("[data-master=dividend_interest_adjustment]")`)
		if !e.has("[data-master=dividend_interest_adjustment].on") {
			e.clickSel("[data-master=dividend_interest_adjustment] .switch")
		}
		e.fullSource("[id='field-dividends.interest_adjustment.scale_rate'] [data-varied]")
		// Reversionary bonuses: the bonus' first year, then its terminal
		// bonus' first year on Terminal dividend.
		e.open("/product/wl/dividends")
		e.wait(`!!document.querySelector("[id='field-dividends.method'] label[data-value='reversionary_bonus']")`)
		e.clickSel(`[id='field-dividends.method'] label[data-value='reversionary_bonus']`)
		e.fullSource("[id='field-dividends.bonus.first_bonus_year'] [data-varied]")
		e.clickSel("a[data-sub=terminal]")
		e.wait(`location.hash.includes("/dividends/terminal")`)
		e.fullSource("[id='field-dividends.terminal_bonus.from_year'] [data-varied]")
		e.noErrors("dividends' source fields")
	})
	t.Run("iswl", func(t *testing.T) {
		e := newEnv(t)
		e.open("/product/iswl/features/death_benefit")
		e.fullSource("[id='field-interest_sensitive_whole_life.death_benefit_fund_factor'] [data-varied]")
		e.open("/product/iswl/crediting")
		e.fullSource(`[data-crediting="interest_sensitive_whole_life.accumulation_rate"] [data-part="guaranteed_rate"] [data-varied]`)
		e.noErrors("ISWL's source fields")
	})
	t.Run("loans and expenses", func(t *testing.T) {
		e := newEnv(t)
		e.open("/product/ul/loans")
		e.wait(`!!document.querySelector("[data-master=policy_loans] .switch input")`)
		if !e.has("[id='field-policy_loans.credited_rate_on_collateral']") {
			e.clickSel("[data-master=policy_loans] .switch input")
		}
		e.fullSource("[id='field-policy_loans.credited_rate_on_collateral'] [data-varied]")
		e.open("/product/ul/premiums")
		e.fullSource("[id='field-expenses.premium_tax'] [data-varied]")
		e.noErrors("loans' and expenses' source fields")
	})
}
