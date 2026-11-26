//go:build e2e

package e2e

import "testing"

// UL's single-number inputs are each the one full source field (Value /
// In-force column / Varies by…): the net amount at risk discount rate and
// the maturity age on Product features › Death benefit, the grace period
// and the net cash value's policy year on Lapse, the premium stop age on
// Premiums' paying period, and the deficit interest rate on the secondary
// guarantees. Each one's source menu lists the in-force file's columns and
// offers Varies by….
func TestULSingleSourceFields(t *testing.T) {
	e := newEnv(t)
	check := func(sel string) {
		t.Helper()
		e.openMenu(sel)
		if cols := e.menuColumns(); len(cols) == 0 {
			t.Errorf("%s: the source menu lists no in-force columns", sel)
		}
		if !e.has(".kmenu button[data-value='more:Varies by…']") {
			t.Errorf("%s: the source menu has no Varies by…", sel)
		}
		e.js(`(document.querySelectorAll(".kmenu").forEach(m => m.remove()), true)`, nil)
	}
	field := func(key string) string { return "[id='field-universal_life." + key + "']" }

	e.open("/product/ul/features/death_benefit")
	check(field("nar_discount_rate"))
	check(field("maturity_age"))

	e.open("/product/ul/lapse")
	check(field("grace_period_months"))
	e.wait(`!!document.querySelector("[id='field-universal_life.lapse_trigger'] .seg")`)
	e.pick(field("lapse_trigger"), "Net cash value")
	check(field("net_cash_value_trigger_from_policy_year"))

	// Lapse's trigger was changed and not saved: a fresh model for the
	// rest, so leaving does not ask to save.
	e = newEnv(t)
	e.open("/product/ul/premiums")
	e.wait(`!!document.querySelector("[data-paying-period] [data-stop-age]")`)
	check("[data-paying-period] [data-stop-age]")

	e.open("/product/ulsg?s=field-universal_life.deficit_interest_rate")
	e.wait(`!!document.querySelector(` + jsString(sgBlock) + `)`)
	e.segIn(sgBlock, "While the account value is zero", "Run a deficit")
	check(field("deficit_interest_rate"))
}
