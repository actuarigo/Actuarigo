//go:build e2e

package e2e

// The app walk of 2026-12-10,
// findings 46, 48, 50, 57, 105, 109 and 117: on a named item's page a number
// set from a table, an in-force column or Varies by rules was taken for a
// blank and left out of the save; the page said Saved and the field
// reopened as Default. Each test replays its finding's steps on a fresh
// copy of the item-source model (item_sources_helpers_test.go): the
// finding's item set up as the walk had it, each source chosen through the
// page's source menu, the table drawer or the rules typed in, saved with
// the page's Save, reopened; then the field put back (its value, its
// Default, or Base on a sensitivity) and saved, the file its starting
// bytes, a sensitivity's base never written (fieldTrip).

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// seed replaces old with new in the model's file name (the walk's set-up
// of an item, before the page opens it).
func (e *env) seed(name, old, new string) {
	e.t.Helper()
	text := e.readFile(name)
	if !strings.Contains(text, old) {
		e.t.Fatalf("%s has no %q", name, old)
	}
	if err := os.WriteFile(filepath.Join(e.td, name), []byte(strings.Replace(text, old, new, 1)), 0o644); err != nil {
		e.t.Fatal(err)
	}
}

// trips runs fieldTrip for each field and its sources on page p.
func (e *env) trips(p isPage, sens bool, fields map[string][]string, order ...string) {
	e.t.Helper()
	where := map[bool]string{false: "", true: "sensitivity › "}[sens] + p.name + " " + p.line + "/" + p.route
	for _, key := range order {
		e.fieldTrip(p, sens, key, fields[key], strictTrip(e.t, where+" › "+key))
	}
}

var srcEvery = []string{"table", "column", "rules3", "rules5"}

// Finding 46: a commission's and an expense's From and To policy year.
func TestWalk46CommissionAndExpenseYears(t *testing.T) {
	e := newItemSrcEnv(t)
	// The Endowment's named premium commission from year 1 through 6 at
	// 0.15; its maintenance expense with both years set.
	e.seed("liability_assumptions_endowment.yaml", "      rate:\n        - {plan: ESP10, value: 0.04}\n        - {value: 0.40}\n      to_policy_year: 1\n",
		"      rate: 0.15\n      from_policy_year: 1\n      to_policy_year: 6\n")
	e.seed("liability_assumptions_endowment.yaml", "      rate: 60.00\n      inflation: 0.02\n", "      rate: 60.00\n      inflation: 0.02\n      from_policy_year: 2\n      to_policy_year: 10\n")
	// The fixed indexed annuity's commission and expense from year 3 to 14.
	e.seed("liability_assumptions_fia.yaml", "      rate_by_policy_year: [0.0025]\n      from_policy_year: 2\n", "      rate_by_policy_year: [0.0025]\n      from_policy_year: 3\n      to_policy_year: 14\n")
	e.seed("liability_assumptions_fia.yaml", "      rate: 75.00\n      inflation: 0.02\n", "      rate: 75.00\n      inflation: 0.02\n      from_policy_year: 3\n      to_policy_year: 14\n")

	// The Endowment sensitivity's commission: a table on each year, rules
	// on From policy year.
	e.trips(isPage{"commission item", "endowment", "commissions/0", ".kcostitem", "liability_assumptions_endowment.yaml"}, true,
		map[string][]string{"from_policy_year": {"table", "rules3"}, "to_policy_year": {"table"}}, "from_policy_year", "to_policy_year")
	// The fixed indexed annuity's commission and expense: every source on
	// From policy year and on To policy year.
	e.trips(isPage{"commission item", "fia", "commissions/1", ".kcostitem", "liability_assumptions_fia.yaml"}, false,
		map[string][]string{"from_policy_year": srcEvery, "to_policy_year": srcEvery}, "from_policy_year", "to_policy_year")
	e.trips(isPage{"expense item", "fia", "expenses/2", ".kcostitem", "liability_assumptions_fia.yaml"}, false,
		map[string][]string{"from_policy_year": srcEvery, "to_policy_year": srcEvery}, "from_policy_year", "to_policy_year")
	// The Endowment sensitivity's maintenance expense: either year.
	e.trips(isPage{"expense item", "endowment", "expenses/3", ".kcostitem", "liability_assumptions_endowment.yaml"}, true,
		map[string][]string{"from_policy_year": {"column", "table", "rules3", "rules5"}, "to_policy_year": {"rules5"}}, "from_policy_year", "to_policy_year")
	e.noErrors("finding 46")
}

// Finding 48: a coinsurance treaty's recapture year, ceding commissions
// and recapture fees; a banded treaty's share and band; a YRT treaty's
// fee per policy.
func TestWalk48TreatyNumbers(t *testing.T) {
	e := newItemSrcEnv(t)
	// A coinsurance treaty ceding 28% of the band from 120,000 to 390,000.
	e.seed("reinsurance_preneed.yaml", "  - name: yrt_xs_600\n",
		"  - name: band_28\n    form: coinsurance\n    quota_share: 0.28\n    excess_of_retention: 120000\n    layer_limit: 390000\n    allowance_pct_of_premium_by_policy_year: []\n  - name: yrt_xs_600\n")
	coins := isPage{"treaty", "rpre", "treaty:coins_mp5_50", "#treaty-page", "reinsurance_preneed.yaml"}
	e.trips(coins, false, map[string][]string{
		"recapture_after_policy_year":                    {"column", "rules3"},
		"initial_ceding_commission":                      {"column", "table", "rules3"},
		"initial_ceding_commission_pct_of_ceded_reserve": {"column", "table", "rules3"},
		"recapture_fee":                                  srcEvery,
		"recapture_fee_pct_of_ceded_reserve":             {"column", "table", "rules3"},
	}, "recapture_after_policy_year", "initial_ceding_commission", "initial_ceding_commission_pct_of_ceded_reserve", "recapture_fee", "recapture_fee_pct_of_ceded_reserve")
	band := isPage{"treaty", "rpre", "treaty:band_28", "#treaty-page", "reinsurance_preneed.yaml"}
	e.trips(band, false, map[string][]string{"quota_share": {"column", "table", "rules5"}, "excess_of_retention": {"column"}, "layer_limit": {"column"}},
		"quota_share", "excess_of_retention", "layer_limit")
	// The share from a column: the band does not read as ceded whole.
	e.isOpen(band, false)
	e.srcColumn(`#treaty-page [data-row="quota_share"]`, srcRate)
	if msg := e.treatySave(); msg != "" {
		t.Fatalf("not saved: %s", msg)
	}
	if blk := treatyBlock(e.readFile("reinsurance_preneed.yaml"), "band_28"); !strings.Contains(blk, "quota_share: {from_inforce: "+srcRate+"}") {
		t.Errorf("the share from a column is not saved:\n%s", blk)
	}
	e.isOpen(band, false)
	var text string
	e.js(`document.getElementById("treaty-page").textContent`, &text)
	if strings.Contains(text, "100% ceded") {
		t.Errorf("the band reads as ceded whole after the share was saved from a column: %s", text)
	}
	yrt := isPage{"treaty", "rpre", "treaty:yrt_xs_600", "#treaty-page", "reinsurance_preneed.yaml"}
	e.trips(yrt, false, map[string][]string{"per_policy_annual": {"column", "table", "rules3", "rules5"}}, "per_policy_annual")
	e.noErrors("finding 48")
}

// Finding 50: an index strategy's floor, crediting term, renewal terms,
// participation and trigger level, and the fixed strategy's floor and
// ceiling, on the sensitivity and on the product.
func TestWalk50StrategyNumbers(t *testing.T) {
	e := newItemSrcEnv(t)
	cap0 := isPage{"index strategy", "fia", "strategies/0", "[data-strategy=SP500_CAP]", "liability_assumptions_fia.yaml"}
	e.trips(cap0, true, map[string][]string{
		"floor": {"table", "rules3"}, "term_months": {"table", "rules3"},
		"renewal.limit": {"table"}, "renewal.pricing.dividend_yield": {"table"}, "renewal.guaranteed": {"table"}, "renewal.pricing.volatility": {"table", "column"},
		"participation": {"table", "rules3"},
	}, "floor", "term_months", "renewal.limit", "renewal.pricing.dividend_yield", "renewal.guaranteed", "renewal.pricing.volatility", "participation")
	e.trips(cap0, false, map[string][]string{"term_months": srcEvery, "floor": {"column", "table", "rules3", "rules5"}, "renewal.pricing.volatility": srcEvery},
		"term_months", "floor", "renewal.pricing.volatility")
	trigger := isPage{"index strategy", "fia", "strategies/3", "[data-strategy=SP500_TRIGGER]", "liability_assumptions_fia.yaml"}
	e.trips(trigger, true, map[string][]string{"trigger_level": {"table", "rules3"}}, "trigger_level")
	fixed := isPage{"fixed strategy", "fia", "fixed", "[data-fixed-account] [data-strategy]", "liability_assumptions_fia.yaml"}
	e.trips(fixed, true, map[string][]string{"floor": srcEvery, "ceiling": srcEvery}, "floor", "ceiling")
	e.trips(fixed, false, map[string][]string{"ceiling": srcEvery}, "ceiling")
	e.noErrors("finding 50")
}

// Finding 57: a waiver rider's commission, a lifetime income rider's
// fee, roll-up years, waiting years and its other numbers; the preneed
// riders' end age, term, premium years and premium expense.
func TestWalk57RiderNumbers(t *testing.T) {
	e := newItemSrcEnv(t)
	waiver := isPage{"rider", "rpre", "riders/1", ".krider", "riders_preneed.yaml"}
	adb := isPage{"rider", "rpre", "riders/0", ".krider", "riders_preneed.yaml"}
	income := isPage{"income rider", "fiag", "riders/0", ".kincome", "fia_glwb.yaml"}
	e.trips(waiver, false, map[string][]string{"commission_pct_of_premium": {"table", "rules3"}, "premium_years": {"rules3", "rules5"}, "premium_pct_of_base_premium": {"column", "rules5"}},
		"commission_pct_of_premium", "premium_years", "premium_pct_of_base_premium")
	e.trips(income, false, map[string][]string{
		"fee_pct": {"table", "rules3"}, "benefit_base_bonus_pct": {"rules3", "rules5"}, "benefit_base_bonus_months": {"rules3", "rules5"},
		"fee_years": {"rules3", "rules5"}, "income_available.after_policy_years": {"rules3", "rules5"}, "income_available.min_age": {"rules5"},
		"roll_up.rate": {"rules5"}, "roll_up.years": {"rules5"}, "efficiency": {"rules5"},
	}, "fee_pct", "benefit_base_bonus_pct", "benefit_base_bonus_months", "fee_years", "income_available.after_policy_years", "income_available.min_age", "roll_up.rate", "roll_up.years", "efficiency")
	e.trips(income, true, map[string][]string{"fee_pct": {"rules3", "rules5"}, "roll_up.years": {"rules5"}, "income_available.after_policy_years": {"rules3", "rules5"}, "fee_years": {"column", "table", "rules3"}},
		"fee_pct", "roll_up.years", "income_available.after_policy_years", "fee_years")
	e.trips(waiver, true, map[string][]string{"commission_pct_of_premium": {"column", "table"}, "premium_years": {"column"}, "premium_pct_of_base_premium": {"column"}},
		"commission_pct_of_premium", "premium_years", "premium_pct_of_base_premium")
	e.trips(adb, true, map[string][]string{"to_age": {"column"}, "expense_pct_of_premium": {"column"}}, "to_age", "expense_pct_of_premium")
	e.trips(adb, false, map[string][]string{"to_age": {"rules3", "rules5"}, "term_years": {"rules3", "rules5"}, "expense_pct_of_premium": {"rules3", "rules5"}},
		"to_age", "term_years", "expense_pct_of_premium")
	e.noErrors("finding 57")
}

// Finding 105: the fixed account's floor.
func TestWalk105FixedAccountFloor(t *testing.T) {
	e := newItemSrcEnv(t)
	fixed := isPage{"fixed strategy", "fia", "fixed", "[data-fixed-account] [data-strategy]", "liability_assumptions_fia.yaml"}
	e.trips(fixed, false, map[string][]string{"floor": srcEvery}, "floor")
	e.noErrors("finding 105")
}

// Finding 109: a renewal commission's flat Rate, and the Endowment
// sensitivity's first-year commission Rate.
func TestWalk109CommissionRate(t *testing.T) {
	e := newItemSrcEnv(t)
	// The renewal commission at a flat 2.4% of premium from policy year 2.
	e.seed("liability_assumptions_fia.yaml", "      charged_on: account_value\n      rate_by_policy_year: [0.0025]\n", "      charged_on: premium\n      rate: 0.024\n")
	e.trips(isPage{"commission item", "fia", "commissions/1", ".kcostitem", "liability_assumptions_fia.yaml"}, false, map[string][]string{"rate": srcEvery}, "rate")
	e.trips(isPage{"commission item", "endowment", "commissions/0", ".kcostitem", "liability_assumptions_endowment.yaml"}, true, map[string][]string{"rate": {"column", "table"}}, "rate")
	e.noErrors("finding 109")
}

// Finding 117: a maintenance expense's Inflation and Rate, on the
// Endowment sensitivity and on the fixed indexed annuity.
func TestWalk117ExpenseInflationAndRate(t *testing.T) {
	e := newItemSrcEnv(t)
	e.seed("liability_assumptions_endowment.yaml", "      rate: 60.00\n      inflation: 0.02\n", "      rate: 28.00\n      inflation: 0.015\n")
	maint := isPage{"expense item", "endowment", "expenses/3", ".kcostitem", "liability_assumptions_endowment.yaml"}
	e.trips(maint, true, map[string][]string{"inflation": srcEvery, "rate": {"column", "table"}}, "inflation", "rate")
	e.trips(isPage{"expense item", "fia", "expenses/2", ".kcostitem", "liability_assumptions_fia.yaml"}, false, map[string][]string{"inflation": srcEvery, "rate": srcEvery}, "inflation", "rate")
	e.noErrors("finding 117")
}

// A Varies by rule left blank is that number's blank for its policies
// (owner, 2026-12-13): a commission's To policy year varied by sex, 4 for
// women and left blank for men (for life), saves as a rule with no value,
// reopens as typed and the file loads; the same on an income rider's Fee
// for and a treaty's Up to.
func TestItemBlankRuleSaves(t *testing.T) {
	e := newItemSrcEnv(t)
	for _, c := range []struct {
		p        isPage
		key, val string
		saved    []string
	}{
		{isPage{"commission item", "fia", "commissions/0", ".kcostitem", "liability_assumptions_fia.yaml"}, "to_policy_year", "4", []string{"- {sex: female, value: 4}", "- {sex: male}"}},
		{isPage{"income rider", "fiag", "riders/0", ".kincome", "fia_glwb.yaml"}, "fee_years", "7", []string{"- {sex: female, value: 7}", "- {sex: male}"}},
		{isPage{"treaty", "rpre", "treaty:yrt_xs_600", "#treaty-page", "reinsurance_preneed.yaml"}, "layer_limit", "5000", []string{"- {sex: female, value: 5000}", "- {sex: male}"}},
	} {
		sel := c.p.scope + ` [data-row="` + c.key + `"]`
		e.isOpen(c.p, false)
		e.srcPick(sel, "more:Varies by…")
		e.clickSel(`.kmenu button[data-value="dim:sex"]`)
		e.wait(fieldBox(sel) + `?.dataset.view === "expanded"`)
		e.typeIn(sel+` [data-branch="female"] input`, c.val)
		e.typeIn(sel+` [data-branch="male"] input`, "")
		if msg := e.isSave(); msg != "" {
			t.Fatalf("%s: not saved: %s", c.key, msg)
		}
		text := e.readFile(c.p.file)
		for _, want := range c.saved {
			// The rule as written, in a block list or a flow one (an item's
			// save keeps the form of the value it replaces).
			if want = strings.TrimPrefix(want, "- "); !strings.Contains(text, want) {
				t.Errorf("%s: the file has no %q", c.key, want)
			}
		}
		if strings.Contains(text, `"value":`) || !strings.Contains(text, "TEST FIXTURE") {
			t.Errorf("%s: the save rewrote the whole file:\n%s", c.key, text)
		}
		e.isOpen(c.p, false)
		if src, txt := e.srcShown(sel); src != "Varies by" || !strings.Contains(txt, "Sex") {
			t.Errorf("%s: reopened as %s %q", c.key, src, txt)
		}
		var errs string
		e.js(`(document.querySelector(".banner.bad") || {}).textContent || ""`, &errs)
		if errs != "" {
			t.Errorf("%s: the file does not load: %s", c.key, errs)
		}
	}
	e.noErrors("blank rule")
}

// A table chosen on a sensitivity's item is saved by a relative path, as
// the product page saves it: the same file, named from the sensitivity's
// own folder (../is_year_by_sex.csv), never a full folder path (owner,
// 2026-12-13).
func TestSensitivityItemTableRelative(t *testing.T) {
	e := newItemSrcEnv(t)
	p := isPage{"commission item", "endowment", "commissions/0", ".kcostitem", "liability_assumptions_endowment.yaml"}
	sel := p.scope + ` [data-row="from_policy_year"]`
	e.isOpen(p, false)
	e.srcTable(sel, filepath.Join(e.td, srcOfYear.table))
	if msg := e.isSave(); msg != "" {
		t.Fatalf("product: not saved: %s", msg)
	}
	if text := e.readFile(p.file); !strings.Contains(text, "from_policy_year: {from_table: is_year_by_sex.csv}") {
		t.Fatalf("the product page saved:\n%s", text)
	}
	e.isOpen(p, true)
	sel = p.scope + ` [data-row="to_policy_year"]`
	e.srcTable(sel, filepath.Join(e.td, srcOfYear.table))
	if msg := e.isSave(); msg != "" {
		t.Fatalf("sensitivity: not saved: %s", msg)
	}
	text := e.readFile("sens/is_endowment.yaml")
	if !strings.Contains(text, "to_policy_year: {from_table: ../is_year_by_sex.csv}") || strings.Contains(text, e.td) {
		t.Errorf("the sensitivity saved:\n%s", text)
	}
	e.noErrors("table path")
}
