package drift

import (
	"bytes"
	"cmp"
	"encoding/csv"
	"errors"
	"fmt"
	"maps"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/goccy/go-yaml"
)

// readCase is a run that shows a number: the line, a value that moves an
// output, and the keys set beside it (dotted, a list's item by its name:
// strategies[FIXED].floor; from the block on with a leading dot) to a YAML
// value, "" to leave the key out.
type readCase struct {
	run, line string
	item      string // the list's item holding the number
	n         float64
	set       map[string]string
	level     bool // on faces that do not grow, as a face schedule asks
	// records changes the line's in-force file: old, new, ...
	records []string
	// long is how many years a list the number is in runs to, one that does
	// not repeat its last (rates by age); 0 for a few.
	long int
	// keys are the line's keys in the projection file set for the case
	// (reserve_method, ...).
	keys map[string]string
	// sells is a sales plan for the line of contracts like its first record,
	// for a number a new contract alone reads.
	sells bool
	// other is the value a typed n is compared with to show that it moves an
	// output, where the file is refused with the number left out.
	other float64
	// log, when set, picks the run log's lines that show the number, for one
	// that moves no output file.
	log string
	// cells, when set, makes the line's records twins: each record once for
	// each cell, alike but for the id and the column's cell ("" for blank).
	cells []string
	// prepare changes the inputs first (a copy of the case's own).
	prepare func(*testing.T, variant)
	// value is what is typed for a number that is no plain number or list
	// (pairs): the rule forms alone are compared.
	value any
	// label is a column that names what the file gives, not a result: not compared.
	label string
	// bySex are the keys that change with a rule that gives one sex n and
	// the rest other.
	bySex func(sex string) with
	// otherSet are the keys that change with other, where the file asks it.
	otherSet with
	// whole: the key is a rate source (or a list) whose parts have cases of
	// their own, given here as one number (or a list of them).
	whole bool
	// rising: the list may not fall from year to year.
	rising bool
	// years is the heading of a table's years; "" for policy_year.
	years string
}

// blockReads are the runs of a block's numbers (assumptions.BlockNumbers):
// what they share, and each number's own (its value, and what differs).
type blockReads struct {
	readCase
	numbers map[string]readCase
}

type with = map[string]string

// shown is a number shown at n with the block as the line's file has it.
func shown(n float64) readCase { return readCase{n: n} }

// sourceReads are a rate source's: a number beside a tenor, or the rate in its place.
func sourceReads(prefix string) map[string]readCase {
	p := "." + prefix
	tenor := with{p + "rate": "", p + "tenor": "5y"}
	return map[string]readCase{
		prefix + "rate":   {n: 0.06, set: with{p + "tenor": "", p + "scalar": "", p + "spread": ""}},
		prefix + "scalar": {n: 1.5, set: tenor},
		prefix + "spread": {n: 0.02, set: tenor},
	}
}

func joined(ms ...map[string]readCase) map[string]readCase {
	out := map[string]readCase{}
	for _, m := range ms {
		for k, c := range m {
			out[k] = c
		}
	}
	return out
}

func creditingReads() map[string]readCase {
	issue := sourceReads("issue.")
	for k, c := range issue {
		c.sells = true
		issue[k] = c
	}
	return joined(sourceReads("stub."), issue, sourceReads("renewal."),
		map[string]readCase{"guarantee_months": shown(36), "floor": shown(0.045), "ceiling": shown(0.03)})
}

// mvaReads are a market value adjustment's; crediting is the block whose
// guarantee period its own must be.
func mvaReads(crediting string) map[string]readCase {
	return joined(sourceReads("market_rate."),
		map[string]readCase{"period_months": {n: 60, set: with{crediting + ".guarantee_months": "60"}}, "floor": shown(-0.001), "cap": {n: 0.001, set: with{".market_rate": "{rate: 0}"}}})
}

func flooredReads() map[string]readCase {
	return joined(sourceReads(""), map[string]readCase{"floor": shown(0.08)})
}

// The parts of a strategy, a guarantee, a design and a rider.
func strategyReads() map[string]readCase {
	return map[string]readCase{
		"term_months":          shown(24),
		"index.dividend_yield": {n: 0.03, set: with{".index": "{name: SP500}"}},
		"index.fixed_growth":   {n: 0.04, other: 0.02, set: with{".index": "{}"}},
		"floor":                shown(0.03),
		"ceiling":              {n: 0.02, item: "FIXED"},
		"trigger_level":        {n: 0.05, item: "SP500_TRIGGER", records: []string{"SP500_CAP|FIXED,", "SP500_TRIGGER|FIXED,"}},
	}
}

func guaranteeReads() map[string]readCase {
	return map[string]readCase{
		"to_policy_year":           {n: 3, set: with{".to_age": ""}},
		"to_age":                   shown(62),
		"interest_bonus_from_year": {n: 2, other: 4, set: with{".interest_bonus": "0.02"}},
		"interest_bonus":           {n: 0.03, other: 0.01, set: with{".interest_bonus_from_year": "2"}},
		"negative_balance_rate":    {n: 0.08, set: with{".policy_fee_monthly": "900"}},
		"interest_rate":            {n: 0.09, item: "min85", set: with{"..secondary_guarantees": "[{name: min85, kind: cumulative_premium, to_age: 85, minimum_premium_annual: {table: ulsg_min_prem.csv}, accrual: monthly, catch_up: allowed}]"}},
	}
}

func glwbReads() map[string]readCase {
	return map[string]readCase{
		"roll_up.rate":                        shown(0.09),
		"roll_up.years":                       shown(3),
		"roll_up.multiplier":                  {n: 1.5, set: with{".roll_up": "{type: credited_interest_multiple, years: 5}"}},
		"efficiency":                          shown(0.5),
		"fee_pct":                             {n: 0.03, set: with{".fee_pct_of_benefit_base": ""}},
		"fee_years":                           shown(4),
		"income_available.after_policy_years": {n: 9, records: notStarted},
		"income_available.min_age":            {n: 72, records: notStarted},
	}
}

// notStarted takes the records' withdrawals back to not started: one that
// has started before income is available is refused.
var notStarted = []string{",Y,68", ",N,", ",Y,75", ",N,", ",Y,66", ",N,", ",Y,\n", ",N,\n"}

// premiumBonus shows the bonus on a new contract's premiums on a flexible
// premium line, given a rider.
func premiumBonus(m map[string]readCase, run, line string) map[string]readCase {
	const rider = "{roll_up: {rate: 0.05, type: compound, years: 5, from: valuation}, withdrawal_pct_by_age: [{age: 50, value: 0.05}], utilization_by_policy_year: [0, 0.1, 0.5], fee_pct: 0.01, %s}"
	m["benefit_base_bonus_pct"] = readCase{run: run, line: line, n: 0.2, set: with{"..glwb": fmt.Sprintf(rider, "benefit_base_bonus_months: 24")}}
	m["benefit_base_bonus_months"] = readCase{run: run, line: line, n: 24, set: with{"..glwb": fmt.Sprintf(rider, "benefit_base_bonus_pct: 0.2")}}
	return m
}

const (
	adbRider = "[{name: ADB, kind: accidental_death, claim_rate: {table: riders/adb_q.csv}, premium_per_1000: {table: riders/adb_prem_per_1000.csv}}, {name: WP, kind: claim_cost, claim_cost_per_1000: {table: riders/wp_cost_per_1000.csv}, benefit_basis: annual_premium, premium_pct_of_base_premium: 0.06}]"
	ciRider  = "[{name: ADB, kind: accelerated_ci, incidence: {table: riders/ci_incidence.csv}, premium_per_1000: {table: riders/ci_prem_per_1000.csv}, to_age: 75}, {name: WP, kind: claim_cost, claim_cost_per_1000: {table: riders/wp_cost_per_1000.csv}, benefit_basis: annual_premium, premium_pct_of_base_premium: 0.06}]"
	trRider  = "[{name: ADB, kind: term, premium_per_1000: {table: riders/term_prem_per_1000.csv}, term_years: 20}, {name: WP, kind: claim_cost, claim_cost_per_1000: {table: riders/wp_cost_per_1000.csv}, benefit_basis: annual_premium, premium_pct_of_base_premium: 0.06}]"
)

func riders(kind string, numbers map[string]readCase) blockReads {
	return blockReads{readCase{run: "main", line: "preneed", item: "ADB", set: with{"riders": kind}}, numbers}
}

func scalarRead() map[string]readCase { return map[string]readCase{"scalar": shown(1.5)} }

func modalReads() map[string]readCase {
	return map[string]readCase{"annual": shown(1.1), "semiannual": {n: 0.6, records: []string{",annual,", ",semiannual,"}},
		"quarterly": {n: 0.3, records: []string{",annual,", ",quarterly,"}}, "monthly": shown(0.1)}
}

// agesRising is rates for 121 ages from start, x more at each.
func agesRising(start int, x float64) string {
	rates := make([]string, 121)
	for i := range rates {
		rates[i] = strconv.FormatFloat(x*float64(i+1), 'g', 6, 64)
	}
	return fmt.Sprintf("{start_age: %d, rates: [%s]}", start, strings.Join(rates, ", "))
}

func ratesByAge(n float64) map[string]readCase {
	return map[string]readCase{"start_age": shown(1), "rates": {n: n, long: 121}}
}

func itemReads(key, item string) blockReads {
	return blockReads{readCase{run: "main", line: "endowment", item: "X", set: with{key: "[" + item + "]"}},
		map[string]readCase{"from_policy_year": shown(8), "to_policy_year": shown(9)}}
}

func coiByAge() blockReads {
	return blockReads{readCase{item: "nlg", set: with{"..coi": "", "..coi_by_attained_age": agesRising(0, 0.0002)}}, ratesByAge(0.03)}
}

// On the line that shows them.
func (b blockReads) on(run, line string) blockReads {
	b.run, b.line = run, line
	return b
}

var blockReadCases = map[string]blockReads{
	"expenses.items[]":    itemReads("expenses.items", "{name: X, charged_on: per_policy, rate: 40}"),
	"commissions.items[]": itemReads("commissions.items", "{name: X, charged_on: premium, rate: 0.04}"),
	"lapse.dynamic": {readCase{run: "main", line: "fia_flex"}, joined(sourceReads("market_rate."),
		map[string]readCase{"sensitivity": shown(20), "floor": {n: 0.95, set: with{".market_rate": "{rate: 0}"}}, "cap": shown(1.02)})},
	"mortality.improvement": {readCase{run: "wl", line: "wl", set: with{"mortality.improvement": "{rate: 0.02, type: generational, base_year: 2015}"}},
		map[string]readCase{"rate": shown(0.03), "base_year": shown(2005), "last_year": shown(2030),
			"years": {n: 5}}},
	"post_level_term.art_premium_per_1000": {readCase{run: "plt", line: "term_plt", set: with{"post_level_term.art_premium_per_1000": agesRising(0, 4)}}, ratesByAge(9)},
	"post_level_term.guaranteed_art_premium_per_1000": {readCase{run: "plt", line: "term_plt", set: with{"post_level_term.guaranteed_art_premium_per_1000": agesRising(0, 4)},
		records: statutoryTermDates, keys: statutoryTerm}, ratesByAge(9)},
	"post_level_term.art_modal_factors": {readCase{run: "plt", line: "term_plt"}, modalReads()},
	"premium.modal_factors":             {readCase{run: "rates", line: "term_rates"}, modalReads()},
	"cash_values":                       {readCase{run: "wl", line: "wl"}, map[string]readCase{"pct_of_face.by_policy_year": shown(0.3)}},
	"death_benefit": {readCase{run: "main", line: "preneed"}, map[string]readCase{"face_growth.to_policy_year": shown(8), "face_growth.max_multiple": shown(1.15),
		"face_by_policy_year": {n: 0.9, other: 0.5, level: true, set: with{".face_growth": ""}}}},
	"account_value.crediting":                                            {readCase{run: "alm", line: "fda"}, creditingReads()},
	"account_value.contract.market_value_adjustment":                     {readCase{run: "av", line: "fda_flex"}, mvaReads("account_value.crediting")},
	"account_value.contract.glwb":                                        {readCase{run: "main", line: "fda"}, premiumBonus(glwbReads(), "av", "fda_flex")},
	"universal_life.crediting":                                           {readCase{run: "main", line: "ulsg"}, creditingReads()},
	"universal_life.secondary_guarantees[]":                              {readCase{run: "main", line: "ulsg", item: "nlg"}, guaranteeReads()},
	"universal_life.secondary_guarantees[].credited_rate_by_policy_year": {readCase{run: "main", line: "ulsg", item: "nlg", set: with{"..credited_rate_by_policy_year": "{tenor: 5y}"}}, sourceReads("")},
	"universal_life.secondary_guarantees[].coi_by_attained_age":          coiByAge().on("main", "ulsg"),
	"fixed_indexed_annuity.strategies[]":                                 {readCase{run: "main", line: "fia", item: "SP500_CAP"}, strategyReads()},
	"fixed_indexed_annuity.strategies[].declared_rate_by_policy_year": {readCase{run: "main", line: "fia", item: "FIXED_MKT",
		records: []string{"|FIXED,", "|FIXED_MKT,"}}, sourceReads("")},
	"fixed_indexed_annuity.contract.market_value_adjustment": {readCase{run: "main", line: "fia",
		set: with{"fixed_indexed_annuity.contract.market_value_adjustment": "{period_months: 120, market_rate: {tenor: 5y}, reference_rate: 0.03, floor: -0.2, cap: 0.2}"}},
		joined(mvaReads("fixed_indexed_annuity"), map[string]readCase{"reference_rate": shown(0.02), "period_months": shown(36)})},
	"fixed_indexed_annuity.contract.glwb":         {readCase{run: "main", line: "fia"}, premiumBonus(glwbReads(), "main", "fia_flex")},
	"dividends.accumulation_rate":                 {readCase{run: "par", line: "wl_par", set: with{"dividends.accumulation_rate": "{tenor: 5y}"}}, flooredReads()},
	"dividends.interest_adjustment.dividend_rate": {readCase{run: "par", line: "wl_par", set: with{"dividends.interest_adjustment": "{scale_rate: 0.03, dividend_rate: {tenor: 5y}}"}}, flooredReads()},
	"interest_sensitive_whole_life.accumulation_rate": {readCase{run: "main", line: "iswl"}, joined(creditingReads(),
		map[string]readCase{"floor": {n: 0.03, set: with{"interest_sensitive_whole_life.increase": "credited_to_fund"}}, "ceiling": shown(0.016)})},
	"interest_sensitive_whole_life.market_value_adjustment": {readCase{run: "main", line: "iswl",
		set: with{"interest_sensitive_whole_life.market_value_adjustment": "{market_rate: {tenor: 10y}, floor: -0.2, cap: 0.2}"}}, mvaReads("interest_sensitive_whole_life.accumulation_rate")},
	"indexed_universal_life.secondary_guarantees[]":                              {readCase{run: "av", line: "iul", item: "nlg"}, guaranteeReads()},
	"indexed_universal_life.secondary_guarantees[].credited_rate_by_policy_year": {readCase{run: "av", line: "iul", item: "nlg", set: with{"..credited_rate_by_policy_year": "{tenor: 5y}"}}, sourceReads("")},
	"indexed_universal_life.secondary_guarantees[].coi_by_attained_age":          coiByAge().on("av", "iul"),
	"indexed_universal_life.strategies[]":                                        {readCase{run: "main", line: "iul", item: "SP500_CAP"}, strategyReads()},
	"indexed_universal_life.strategies[].declared_rate_by_policy_year":           {readCase{run: "main", line: "iul", item: "FIXED_MKT"}, sourceReads("")},
	"riders[]":                     riders(adbRider, map[string]readCase{"to_age": shown(60), "term_years": {n: 8, set: with{"riders": trRider}}, "premium_years": shown(5)}),
	"riders[].claim_rate":          riders(adbRider, scalarRead()),
	"riders[].premium_per_1000":    riders(adbRider, scalarRead()),
	"riders[].claim_cost_per_1000": func() blockReads { b := riders(adbRider, scalarRead()); b.item = "WP"; return b }(),
	"riders[].incidence":           riders(ciRider, map[string]readCase{"scalar": {n: 1.5, records: []string{"ADB=10000", "ADB=0.5", "ADB=5000", "ADB=0.5", "ADB=7000", "ADB=0.5"}}}),
	"riders[].mortality":           riders(trRider, map[string]readCase{"scalar": {n: 1.5, set: with{"..life": "secondary", "..mortality": "{table: riders/adb_q.csv}"}, records: []string{"ADB=10000|WP,,", "ADB=10000|WP,F,45", "ADB=5000|WP,,", "ADB=5000|WP,F,45", "ADB=7000,,", "ADB=7000,F,45"}}}),
	"policy_loans.charged_rate":    {readCase{run: "main", line: "ulsg", set: with{"policy_loans.charged_rate": "{tenor: 5y}"}}, flooredReads()},
}

// readRefused are the declared numbers no policy can read its own value of:
// one from a column is refused when the file is loaded (TestReadRefused, with
// the words of the refusal). Beside them, the numbers inside a nested cash
// value (nestedCashValue).
var readRefused = map[string]refusedRead{
	"indexed_universal_life.crediting.guarantee_months": {"main", "iul", with{"indexed_universal_life.crediting.guarantee_months": "{from_inforce: every_cell}"}, "an IUL credits each account by its strategy"},
	"indexed_universal_life.crediting.stub.rate":        {"main", "iul", with{"indexed_universal_life.crediting.stub.rate": "{from_inforce: every_cell}"}, "an IUL credits each account by its strategy"},
	"indexed_universal_life.crediting.stub.scalar":      {"main", "iul", with{"indexed_universal_life.crediting.stub.scalar": "{from_inforce: every_cell}"}, "an IUL credits each account by its strategy"},
	"indexed_universal_life.crediting.stub.spread":      {"main", "iul", with{"indexed_universal_life.crediting.stub.spread": "{from_inforce: every_cell}"}, "an IUL credits each account by its strategy"},
	"indexed_universal_life.crediting.issue.rate":       {"main", "iul", with{"indexed_universal_life.crediting.issue.rate": "{from_inforce: every_cell}"}, "an IUL credits each account by its strategy"},
	"indexed_universal_life.crediting.issue.scalar":     {"main", "iul", with{"indexed_universal_life.crediting.issue.scalar": "{from_inforce: every_cell}"}, "an IUL credits each account by its strategy"},
	"indexed_universal_life.crediting.issue.spread":     {"main", "iul", with{"indexed_universal_life.crediting.issue.spread": "{from_inforce: every_cell}"}, "an IUL credits each account by its strategy"},
	"indexed_universal_life.crediting.renewal.rate":     {"main", "iul", with{"indexed_universal_life.crediting.renewal.rate": "{from_inforce: every_cell}"}, "an IUL credits each account by its strategy"},
	"indexed_universal_life.crediting.renewal.scalar":   {"main", "iul", with{"indexed_universal_life.crediting.renewal.scalar": "{from_inforce: every_cell}"}, "an IUL credits each account by its strategy"},
	"indexed_universal_life.crediting.renewal.spread":   {"main", "iul", with{"indexed_universal_life.crediting.renewal.spread": "{from_inforce: every_cell}"}, "an IUL credits each account by its strategy"},
	"indexed_universal_life.crediting.floor":            {"main", "iul", with{"indexed_universal_life.crediting.floor": "{from_inforce: every_cell}"}, "an IUL credits each account by its strategy"},
	"indexed_universal_life.crediting.ceiling":          {"main", "iul", with{"indexed_universal_life.crediting.ceiling": "{from_inforce: every_cell}"}, "an IUL credits each account by its strategy"},
	"rpu_election":          {"main", "preneed", with{"rpu_election": "{from_inforce: every_cell}"}, "reduced paid-up is not supported"},
	"rpu_min_premium_years": {"main", "preneed", with{"rpu_min_premium_years": "{from_inforce: every_cell}"}, "reduced paid-up is not supported"},
	"fixed_indexed_annuity.contract.minimum_cash_value.present_value_test.maturity_years":         {"main", "fia", with{"fixed_indexed_annuity.contract.minimum_cash_value.present_value_test.maturity_years": "{from_inforce: every_cell}"}, "so it is an FDA's (account_value) only"},
	"fixed_indexed_annuity.contract.minimum_cash_value.present_value_test.max_rate_over_contract": {"main", "fia", with{"fixed_indexed_annuity.contract.minimum_cash_value.present_value_test.max_rate_over_contract": "{from_inforce: every_cell}"}, "so it is an FDA's (account_value) only"},
	"policy_loans.max_loan_pct_of_available":                                                      {"main", "ulsg", with{"policy_loans.max_loan_pct_of_available": "{from_inforce: every_cell}"}, "new loans are not modeled"},
	"policy_loans.utilization_by_policy_year":                                                     {"main", "ulsg", with{"policy_loans.utilization_by_policy_year": "{from_inforce: every_cell}"}, "new loans are not modeled"},
	"accidental_death_share[].share":                                                              {"main", "preneed", with{"accidental_death_share": "[{to_age: 70, share: {from_inforce: every_cell}}, {share: 0.02}]"}, "accidental_death_share.share takes a"},
	"accidental_death_share[].to_age":                                                             {"main", "preneed", with{"accidental_death_share": "[{to_age: {from_inforce: every_cell}, share: 0.05}, {share: 0.02}]"}, "accidental_death_share.to_age takes a"},
	"account_value.contract.minimum_cash_value.rate.model805.cmt.months_before_issue":             {"av", "fda_flex", with{"account_value.contract.minimum_cash_value.rate": "{model805: {cmt: {series: op_cmt.csv, months_before_issue: {from_inforce: every_cell}}}}"}, "account_value.contract.minimum_cash_value.rate.model805.cmt.months_before_issue takes a"},
	"account_value.contract.minimum_cash_value.rate.model805.floor":                               {"av", "fda_flex", with{"account_value.contract.minimum_cash_value.rate": "{model805: {cmt: 0.02, floor: {from_inforce: every_cell}}}"}, "account_value.contract.minimum_cash_value.rate.model805.floor takes a"},
	"account_value.contract.minimum_cash_value.rate.model805.indexed_extra_reduction":             {"av", "fda_flex", with{"account_value.contract.minimum_cash_value.rate": "{model805: {cmt: 0.02, floor: 0.0015, indexed_extra_reduction: {from_inforce: every_cell}}}"}, "account_value.contract.minimum_cash_value.rate.model805.indexed_extra_reduction takes a"},
	"fixed_indexed_annuity.contract.minimum_cash_value.rate.model805.cmt.months_before_issue":     {"main", "fia", with{"fixed_indexed_annuity.contract.minimum_cash_value.rate": "{model805: {cmt: {series: op_cmt.csv, months_before_issue: {from_inforce: every_cell}}}}"}, "fixed_indexed_annuity.contract.minimum_cash_value.rate.model805.cmt.months_before_issue takes a"},
	"fixed_indexed_annuity.contract.minimum_cash_value.rate.model805.floor":                       {"main", "fia", with{"fixed_indexed_annuity.contract.minimum_cash_value.rate": "{model805: {cmt: 0.02, floor: {from_inforce: every_cell}}}"}, "fixed_indexed_annuity.contract.minimum_cash_value.rate.model805.floor takes a"},
	"fixed_indexed_annuity.contract.minimum_cash_value.rate.model805.indexed_extra_reduction":     {"main", "fia", with{"fixed_indexed_annuity.contract.minimum_cash_value.rate": "{model805: {cmt: 0.02, floor: 0.0015, indexed_extra_reduction: {from_inforce: every_cell}}}"}, "fixed_indexed_annuity.contract.minimum_cash_value.rate.model805.indexed_extra_reduction takes a"},
	"discount_rate": {"main", "preneed", with{"discount_rate": "{from_inforce: every_cell}"}, "discount_rate takes a"},
	"dividends.bonus.rate_by_declaration[].rate":                       {"par", "wl_bonus", with{"dividends.bonus.rate_by_declaration": "[{from: 2026-01-01, rate: {from_inforce: every_cell}, rate_on_bonuses: 0.01}]"}, "dividends.bonus.rate_by_declaration.rate takes a"},
	"dividends.bonus.rate_by_declaration[].rate_on_bonuses":            {"par", "wl_bonus", with{"dividends.bonus.rate_by_declaration": "[{from: 2026-01-01, rate: 0.01, rate_on_bonuses: {from_inforce: every_cell}}]"}, "dividends.bonus.rate_by_declaration.rate_on_bonuses takes a"},
	"dividends.terminal_bonus.pct_by_declaration[].pct":                {"par", "wl_bonus", with{"dividends.terminal_bonus.pct_by_declaration": "[{from: 2026-01-01, pct: {from_inforce: every_cell}}]"}, "dividends.terminal_bonus.pct_by_declaration.pct takes a"},
	"dividends.terminal_bonus.pct_by_declaration[].per_1000":           {"par", "wl_bonus", with{"dividends.terminal_bonus.pct_by_declaration": "[{from: 2026-01-01, per_1000: {from_inforce: every_cell}}]"}, "dividends.terminal_bonus.pct_by_declaration.per_1000 takes a"},
	"dividends.terminal_bonus.per_1000_by_declaration[].pct":           {"par", "wl_bonus", with{"dividends.terminal_bonus.per_1000_by_declaration": "[{from: 2026-01-01, pct: {from_inforce: every_cell}}]"}, "dividends.terminal_bonus.per_1000_by_declaration.pct takes a"},
	"dividends.terminal_bonus.per_1000_by_declaration[].per_1000":      {"par", "wl_bonus", with{"dividends.terminal_bonus.per_1000_by_declaration": "[{from: 2026-01-01, per_1000: {from_inforce: every_cell}}]"}, "dividends.terminal_bonus.per_1000_by_declaration.per_1000 takes a"},
	"dividends.scale_scalar_by_calendar_year":                          {"par", "wl_par", with{"dividends.scale_scalar_by_calendar_year": "{from_inforce: every_cell}"}, "dividends.scale_scalar_by_calendar_year.from_inforce takes a number"},
	"fixed_indexed_annuity.strategies[].renewal.budget.target_spread":  {"main", "fia", with{"fixed_indexed_annuity.strategies[SP500_CAP].renewal": "{solve: cap, guaranteed: 0.01, budget: {target_spread: {from_inforce: every_cell}}, pricing: {volatility: 0.17, risk_free: {tenor: 5y}}}"}, "fixed_indexed_annuity.strategies.renewal.budget.target_spread takes a"},
	"indexed_universal_life.strategies[].renewal.budget.target_spread": {"main", "iul", with{"indexed_universal_life.strategies[SP500_CAP].renewal": "{solve: cap, guaranteed: 0.01, budget: {target_spread: {from_inforce: every_cell}}, pricing: {volatility: 0.17, risk_free: {tenor: 5y}}}"}, "indexed_universal_life.strategies.renewal.budget.target_spread takes a"},
	"limited_death_benefit.periods[].face_share":                       {"main", "preneed", with{"limited_death_benefit": "{periods: [{to_month: 12, face_share: {from_inforce: every_cell}}]}"}, "limited_death_benefit.periods.face_share takes a"},
	"limited_death_benefit.periods[].premiums_multiple":                {"main", "preneed", with{"limited_death_benefit": "{periods: [{to_month: 12, face_share: 0.3, premiums_multiple: {from_inforce: every_cell}}]}"}, "limited_death_benefit.periods.premiums_multiple takes a"},
	"limited_death_benefit.periods[].to_month":                         {"main", "preneed", with{"limited_death_benefit": "{periods: [{to_month: {from_inforce: every_cell}, face_share: 0.3}]}"}, "limited_death_benefit.periods.to_month takes a"},
	"mortality.toward.claims_duration":                                 {"wl", "wl", with{"mortality.toward.claims_duration": "{from_inforce: every_cell}"}, "mortality.toward.claims_duration takes a"},
	"mortality.toward.company_to":                                      {"wl", "wl", with{"mortality.toward.company_to": "{from_inforce: every_cell}"}, "mortality.toward.company_to takes a"},
	"mortality.toward.credibility":                                     {"wl", "wl", with{"mortality.toward.credibility": "{from_inforce: every_cell}"}, "mortality.toward.credibility takes a"},
	"mortality.toward.grade_to":                                        {"wl", "wl", with{"mortality.toward.grade_to": "{from_inforce: every_cell}"}, "mortality.toward.grade_to takes a"},
	"policy_loans.charged_rate_by_policy_year":                         {"main", "ulsg", with{"policy_loans.charged_rate_by_policy_year": "{from_inforce: every_cell}"}, "policy_loans.charged_rate_by_policy_year takes a"},
	"policy_loans.credited_rate_on_collateral_by_policy_year":          {"main", "ulsg", with{"policy_loans.credited_rate_on_collateral_by_policy_year": "{from_inforce: every_cell}"}, "policy_loans.credited_rate_on_collateral_by_policy_year takes a"},
	"policy_loans.charged_rate.floor":                                  {"main", "ulsg", with{"policy_loans.charged_rate": "{tenor: 5y, floor: {from_inforce: every_cell}}"}, "this rate takes no floor"},
	"cash_values.greatest_of[].pct_of_face.by_policy_year":             {"wl", "wl", with{"cash_values": "{greatest_of: [{pct_of_face: {by_policy_year: {from_inforce: every_cell}}}, {nonforfeiture_minimum: {}}]}"}, "cash_values.greatest_of.pct_of_face.by_policy_year takes a"},
	"cash_values.least_of[].pct_of_face.by_policy_year":                {"wl", "wl", with{"cash_values": "{least_of: [{pct_of_face: {by_policy_year: {from_inforce: every_cell}}}, {nonforfeiture_minimum: {}}]}"}, "cash_values.least_of.pct_of_face.by_policy_year takes a"},
}

type refusedRead struct {
	run, line string
	set       with
	want      string
}

// readElsewhere are the numbers whose reads a case of another key makes.
var readElsewhere = map[string]string{
	"fixed_indexed_annuity.default_premium_allocation":  "default_premium_allocation.SP500_CAP",
	"indexed_universal_life.default_premium_allocation": "default_premium_allocation.SP500_CAP",
}

// ownReadCases are the numbers that are a whole assumption and that
// declaredCase has no run for, or not one that shows a policy's read.
var ownReadCases = map[string]readCase{
	"universal_life.charges.guaranteed.premium_load_excess_by_policy_year": {run: "av", line: "ul", n: 0.02, other: 0.2, set: with{"universal_life.charges.premium_load_by_policy_year": "",
		"universal_life.charges.premium_load_up_to_target_by_policy_year": "[0.05]", "universal_life.charges.premium_load_excess_by_policy_year": "[0.3]", "universal_life.charges.guaranteed.premium_load_up_to_target_by_policy_year": "[0.05]"}},
	"dividends.accumulation_rate":                                                {run: "par", line: "wl_par", n: 0.06, whole: true},
	"policy_loans.charged_rate":                                                  {run: "main", line: "ulsg", n: 0.013, whole: true},
	"universal_life.secondary_guarantees[].credited_rate_by_policy_year":         {run: "main", line: "ulsg", item: "nlg", n: 0.09, whole: true},
	"indexed_universal_life.secondary_guarantees[].credited_rate_by_policy_year": {run: "av", line: "iul", item: "nlg", n: 0.09, whole: true},
	"post_level_term.guaranteed_art_policy_fee_annual":                           {run: "plt", line: "term_plt", n: 900, set: with{"post_level_term.guaranteed_art_premium_per_1000": agesRising(0, 4)}, records: statutoryTermDates, keys: statutoryTerm},
	"post_level_term.excess_lapse_reference":                                     {run: "plt", line: "term_plt", n: 0.01, years: assumptions.IndexPostLevelYear},
	"post_level_term.flat_multiple":                                              {run: "plt", line: "term_plt", n: 2, set: with{"post_level_term.deterioration_method": "flat_multiple", "post_level_term.excess_lapse_reference": ""}, other: 1.5, years: assumptions.IndexPostLevelYear},
	"post_level_term.shock_lapse_by_jump_ratio":                                  {run: "plt", line: "term_plt", value: []any{[]any{1.5, 0.3}, []any{4.5, 0.7}}},
	"lapse.skew_by_policy_year":                                                  {run: "main", line: "endowment", n: 0.8},
	"mortality.rated_age_grade_off.start_age":                                    {run: "structured_settlements", line: "structured_settlements", n: 70, other: 85},
	"mortality.rated_age_grade_off.end_age":                                      {run: "structured_settlements", line: "structured_settlements", n: 110, other: 85},
	"premium.pct_by_policy_year":                                                 {run: "wl", line: "wl", n: 0.02, set: with{"premium.type": "fixed_pct", "premium.pct_of": "face", "cash_values": "{pct_of_face: {by_policy_year: [0.1]}}"}, other: 0.01},
	"premium.scale_by_policy_year":                                               {run: "wl", line: "wl", n: 1.2, set: with{"cash_values": "{pct_of_face: {by_policy_year: [0.1]}}"}, label: "premium_scale_pattern"},
	"universal_life.charges.premium_load_excess_by_policy_year":                  {run: "av", line: "ul", n: 0.3, set: with{"universal_life.charges.premium_load_by_policy_year": "", "universal_life.charges.premium_load_up_to_target_by_policy_year": "[0.05]"}},
	"fixed_indexed_annuity.contract.minimum_cash_value.premium_pct":              {run: "main", line: "fia", n: 0.95, other: 0.7},
	"fixed_indexed_annuity.default_premium_allocation.SP500_CAP": {run: "main", line: "fia_flex", n: 0.4, records: []string{"2025-07-15,30", "2026-01-31,30", "3500.00|1700.00", "0|0"}, set: with{"fixed_indexed_annuity.default_premium_allocation": "{SP500_CAP: 0.4, FIXED: 0.6}"},
		other: 0.7, otherSet: with{"fixed_indexed_annuity.default_premium_allocation": "{SP500_CAP: 0.7, FIXED: 0.3}"},
		bySex: func(sex string) with {
			return with{"fixed_indexed_annuity.default_premium_allocation": "{SP500_CAP: 0.4, FIXED: [{sex: " + sex + ", value: 0.6}, {value: 0.3}]}"}
		}},
	"indexed_universal_life.default_premium_allocation.SP500_CAP": {run: "main", line: "iul", n: 0.4, set: with{"indexed_universal_life.default_premium_allocation": "{SP500_CAP: 0.4, FIXED: 0.6}"},
		other: 0.7, otherSet: with{"indexed_universal_life.default_premium_allocation": "{SP500_CAP: 0.7, FIXED: 0.3}"},
		bySex: func(sex string) with {
			return with{"indexed_universal_life.default_premium_allocation": "{SP500_CAP: 0.4, FIXED: [{sex: " + sex + ", value: 0.6}, {value: 0.3}]}"}
		}},
}

// readOther is another value the file takes for a number, one its line's
// outputs tell from the case's, where half the case's is not: by key, or by
// the end of one.
var readOther = map[string]float64{
	".charges.guaranteed.policy_fee_monthly": 100, ".charges.guaranteed.per_premium_charge": 100, ".charges.guaranteed.pct_of_av_annual": 0.04,
	".renewal.limit": 0.09,
	".net_cash_value_trigger_from_policy_year": 1, ".premium_stop_age": 70, "universal_life.maturity_age": 95, "indexed_universal_life.maturity_age": 95, "maturity_age": 110,
	".present_value_test.max_rate_over_contract": 0.002, "post_level_term.shock_lapse_max": 0.05, "eti_election": 0,
	"paid_up_lapse.additive": 0.3, "paid_up_lapse.scalar": 5,
	".income_available.after_policy_years": 4, ".roll_up.years": 1, "riders[].premium_years": 2, ".start_age": 0,
	".secondary_guarantees[].to_policy_year": 5, "indexed_universal_life.strategies[].ceiling": 0.03, "fixed_indexed_annuity.strategies[].ceiling": 0.03,
	"universal_life.crediting.ceiling": 0.025, "interest_sensitive_whole_life.accumulation_rate.ceiling": 0.05,
	"mortality.improvement.last_year": 2060, "mortality.improvement.years": 2, "mortality.improvement.base_year": 2015,
	"death_benefit.face_growth.max_multiple": 1.3, ".items[].to_policy_year": 3,
}

// readValue is the value given in place of declaredCase's, where that is 0 or
// runs as 0 does: a read lost, and run at 0, would not be seen.
var readValue = map[string]float64{
	".charges.guaranteed.policy_fee_monthly": 2, ".charges.guaranteed.per_premium_charge": 1, ".charges.guaranteed.pct_of_av_annual": 0.0002,
	"account_value.contract.minimum_cash_value.present_value_test.max_rate_over_contract": 0.009,
}

// otherOf is the other value for the number: the case's own, readOther's, or
// half the case's.
func otherOf(name string, c readCase) float64 {
	if c.other != 0 {
		return c.other
	}
	if x, ok := readOther[name]; ok {
		return x
	}
	for end, x := range readOther {
		if strings.HasPrefix(end, ".") && strings.HasSuffix(name, end) {
			return x
		}
	}
	return c.n / 2
}

// statutoryTerm values the post-level term line on the US statutory reserve,
// with issue dates in the band of a fixed valuation rate.
var (
	statutoryTerm      = map[string]string{"reserve_method": "us_stat", "statutory_basis": "us_stat/fixture_basis.yaml"}
	statutoryTermDates = []string{",2018-", ",2021-", ",2019-", ",2021-", ",2010-", ",2020-", ",2009-", ",2020-", ",2014-", ",2021-"}
)

// itemReadCase is the run of a number that is an assumption of its own
// inside a list's item (or a GLWB design): blankItemCases', the IUL's lists
// being the FIA's strategies and the UL's guarantees. records is its change
// to the inputs.
func itemReadCase(key string) (itemCase, bool) {
	const iul = "indexed_universal_life."
	pair := func(beside string) itemCase {
		return guaranteeCase("shadow_account", 0.9, map[string]string{beside: "[0.1]"})
	}
	of, isIUL := key, strings.HasPrefix(key, iul)
	if rest, ok := strings.CutPrefix(key, iul+"strategies"); ok {
		of = strategyList + rest
	} else if rest, ok := strings.CutPrefix(key, iul+"secondary_guarantees"); ok {
		of = guaranteeList + rest
	}
	c, ok := blankItemCases[of]
	switch of {
	case fiaGLWB + ".utilization_by_policy_year":
		c, ok = blankItemCases[fdaGLWB+".utilization_by_policy_year"], true
		c.run, c.line, c.file, c.beside = "main", "fia", "fia_glwb.yaml", map[string]string{"utilization_by_age": "null"}
	case guaranteeList + "[].premium_load_up_to_target_by_policy_year":
		c, ok = pair("premium_load_excess_by_policy_year"), true
	case guaranteeList + "[].premium_load_excess_by_policy_year":
		c, ok = pair("premium_load_up_to_target_by_policy_year"), true
		was, target := c.records, rewrite("modelpoints_ulsg_loans.csv", `,A,\d+,`, ",A,500,") // premiums above the target
		c.records = func(t *testing.T, v variant) { was(t, v); target(t, v) }
	case guaranteeList + "[].specified_premium_annual":
		c, ok = guaranteeCase("specified_premium", 90000, nil), true
	case strategyList + "[].index.specified_by_policy_year":
		c, ok = strategyCase("SP500_CAP", 0.05, map[string]string{"index": "{}"}), true
	}
	if ok && isIUL {
		c.line, c.records = "iul", nil
		if strings.HasPrefix(of, strategyList) {
			c.file = "liability_assumptions_iul.yaml"
		} else {
			c.run, c.with = "av", map[string]string{iul + "charges.policy_fee_monthly": "900"}
		}
	}
	return c, ok
}

const fiaGLWB = "fixed_indexed_annuity.contract.glwb"

// nestedCashValue is a number of a cash value inside a greatest_of or a
// least_of: the block varies by policy, a number of its parts does not.
func nestedCashValue(key string) bool {
	return strings.HasPrefix(key, "cash_values.") && strings.Contains(key, "_of[]")
}

// readInLog are the numbers whose only result is in the run log: its lines
// with the text given are compared too.
var readInLog = map[string]string{
	"account_value.contract.minimum_cash_value.present_value_test.maturity_years":         "Section 6",
	"account_value.contract.minimum_cash_value.present_value_test.max_rate_over_contract": "Section 6",
}

// readNotTested are the numbers a run reads and no output can show: a run
// takes each in every form, but the forms are not told apart by a result.
var readNotTested = map[string]string{
	"interest_sensitive_whole_life.market_value_adjustment.period_months": mustBePeriod,
	"account_value.contract.market_value_adjustment.period_months":        mustBePeriod,
}

const mustBePeriod = "not tested by a run's results: any value but the crediting's guarantee period is refused (TestPeriodCheckedPerPolicy)"

// readsOf is the case of a number inside a block: the block's, with the
// number's own over it.
func readsOf(b assumptions.BlockNumber) (readCase, bool) {
	bc, ok := blockReadCases[b.Block]
	own, has := bc.numbers[b.Key]
	if !ok || !has {
		return readCase{}, false
	}
	c := bc.readCase
	c.n, c.level, c.long = own.n, own.level, own.long
	if own.records != nil {
		c.records = own.records
	}
	if own.keys != nil {
		c.keys = own.keys
	}
	c.sells, c.other, c.log, c.cells = own.sells, own.other, own.log, own.cells
	if own.line != "" {
		c.run, c.line = own.run, own.line
	}
	if own.item != "" {
		c.item = own.item
	}
	c.set = with{}
	for _, m := range []with{bc.set, own.set} {
		for k, x := range m {
			c.set[k] = x
		}
	}
	return c, true
}

// setAt sets key in m (a list's item by its name: strategies[FIXED].floor),
// making the blocks on the way; nil takes the key out.
func setAt(t *testing.T, m map[string]any, key string, v any) {
	t.Helper()
	parts := strings.Split(key, ".")
	for i, p := range parts {
		name, item, list := strings.Cut(strings.TrimSuffix(p, "]"), "[")
		if list {
			xs, _ := m[name].([]any)
			j := slices.IndexFunc(xs, func(x any) bool { b, _ := x.(map[string]any); return b["name"] == item })
			if j < 0 {
				t.Fatalf("%s: no %s in the file's %s", key, item, name)
			}
			m = xs[j].(map[string]any)
			continue
		}
		if i == len(parts)-1 {
			if v == nil {
				delete(m, name)
			} else {
				m[name] = v
			}
			return
		}
		next, ok := m[name].(map[string]any)
		if !ok {
			if v == nil {
				return
			}
			next = map[string]any{}
			m[name] = next
		}
		m = next
	}
}

// policyReader runs a line of a golden run with a number given in one form
// after another, all on one copy of the inputs: every run writes files of
// its own.
type policyReader struct {
	v    variant
	r    goldenRun
	line projection.Line
	tag  string
	dir  string // the folder of the line's assumptions file in the inputs
	c    readCase
	key  string
	log  *bytes.Buffer         // the run log, when a case reads it
	opts func(*runner.Options) // more of the run's options; nil for none
}

func newPolicyReader(t *testing.T, v variant, tag, key string, c readCase) policyReader {
	t.Helper()
	runs := append(slices.Clone(goldenRuns), goldenRun{name: "structured_settlements", projection: "projection_structured_settlement.yaml", financials: "none"})
	i := slices.IndexFunc(runs, func(r goldenRun) bool { return r.name == c.run })
	if i < 0 {
		t.Fatalf("%s: no run for it: add one", key)
	}
	p := policyReader{v: v, r: runs[i], tag: tag, c: c, key: key}
	for _, l := range goldenLines(t, v.dir, p.r) {
		if l.Name == c.line {
			p.line = l
		}
	}
	if p.line.Name == "" {
		t.Fatalf("no line %s in %s", c.line, c.run)
	}
	dir, err := filepath.Rel(v.dir, filepath.Dir(p.line.Assumptions))
	if err != nil {
		t.Fatal(err)
	}
	p.dir = dir // whose paths the file's keys keep
	// The line's records with a column that holds the number in every cell.
	raw, err := os.ReadFile(p.line.Inforce)
	if err != nil {
		t.Fatal(err)
	}
	rd := csv.NewReader(strings.NewReader(strings.NewReplacer(c.records...).Replace(string(raw))))
	rd.Comment = '#'
	rows, err := rd.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	// some_cells holds it in every other cell and is blank in the rest.
	grows, id := slices.Index(rows[0], "face_growth"), slices.Index(rows[0], "id")
	out := [][]string{append(rows[0], "every_cell", "some_cells")}
	for i, row := range rows[1:] {
		if c.level && grows >= 0 {
			row[grows] = "0"
		}
		cell := strconv.FormatFloat(c.n, 'g', -1, 64)
		if c.cells == nil {
			some := cell
			if i%2 == 1 {
				some = ""
			}
			out = append(out, append(row, cell, some))
		}
		for j, cell := range c.cells {
			twin := append(slices.Clone(row), cell, cell)
			twin[id] = fmt.Sprintf("%s_%d", row[id], j)
			out = append(out, twin)
		}
	}
	writeRows := func(name string, rows [][]string) {
		t.Helper()
		var sb strings.Builder
		if err := csv.NewWriter(&sb).WriteAll(rows); err != nil {
			t.Fatal(err)
		}
		v.write(t, name, sb.String())
	}
	writeRows(tag+".csv", out)
	if c.sells {
		writeRows(tag+"_cells.csv", salesCells(out))
		v.write(t, tag+"_sales.yaml", "cells: "+tag+"_cells.csv\nissues:\n  - {from: 2026-02, to: 2026-12, policies_per_month: 10}\n")
	}
	layout, err := os.ReadFile(p.line.InforceLayout)
	if err != nil {
		t.Fatal(err)
	}
	v.write(t, "inforce/"+tag+".yaml", string(layout)+"\nattributes:\n  every_cell: {column: every_cell}\n  some_cells: {column: some_cells}\n")
	return p
}

// salesCells is a sales plan's cells from an in-force file's rows: its
// first record as a new contract, without what the plan or the engine sets.
func salesCells(rows [][]string) [][]string {
	keep := []string{"plan_code", "sex", "issue_age", "face", "premium_mode", "pay_years", "modal_premium", "db_option",
		"target_premium", "surrender_charge_face", "sg_specified_premium", "premium_pattern", "uw_class", "smoker", "cohort", "every_cell", "some_cells"}
	cells := make([][]string, 2)
	for j, name := range rows[0] {
		if slices.Contains(keep, name) {
			cells[0], cells[1] = append(cells[0], name), append(cells[1], rows[1][j])
		}
	}
	cells[0], cells[1] = append(cells[0], "weight"), append(cells[1], "1")
	return cells
}

// addLineKey is setLineKey for a key the line may not have.
func (v variant) addLineKey(t *testing.T, projectionFile, line, key, value string) {
	t.Helper()
	text := v.read(t, projectionFile)
	at := regexp.MustCompile(`(?m)^  - name: ` + regexp.QuoteMeta(line) + `( .*)?$`).FindStringIndex(text)
	if at == nil {
		t.Fatalf("%s: no line %s", projectionFile, line)
	}
	rest, next := text[at[1]:], ""
	if i := strings.Index(rest, "\n  - name: "); i >= 0 {
		rest, next = rest[:i], rest[i:]
	}
	rest = regexp.MustCompile(`(?m)^    `+regexp.QuoteMeta(key)+`: .*\n?`).ReplaceAllString(rest, "")
	v.write(t, projectionFile, text[:at[1]]+"\n    "+key+": "+value+rest+next)
}

// file writes the line's assumptions with the number's value x (nil: not
// given) to a file of the form's own, and gives its name in the inputs.
func (p policyReader) file(t *testing.T, form string, x any) string {
	t.Helper()
	doc, _, _, err := yamlx.LoadMergedWith(p.line.Assumptions, yamlx.Options{PathKeys: assumptions.PathKeys, Moves: assumptions.Moves})
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := doc.Decode(&m); err != nil {
		t.Fatal(err)
	}
	for _, k := range setOrder(p.c.set) {
		var y any
		if err := yamlx.Unmarshal([]byte(p.c.set[k]), &y); p.c.set[k] != "" && err != nil {
			t.Fatal(err)
		}
		setAt(t, m, p.at(k), y)
	}
	if x != nil {
		setAt(t, m, p.at(p.key), x)
	}
	body, err := yaml.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(p.dir, p.tag+"_"+form+".yaml")
	p.v.write(t, name, string(body))
	return name
}

// run runs the line with the number's value x (nil: not given).
func (p policyReader) run(t *testing.T, form string, x any) (string, error) {
	t.Helper()
	name := p.file(t, form, x)
	r := p.r
	r.projection = "projection_" + filepath.Base(name)
	text := p.v.read(t, p.r.projection)
	if !strings.Contains(text, "\nscenarios:") { // for a rate that reads a tenor
		text += "\nscenarios:\n  interest: interest_scenarios_3.yaml\n  run: 1\n"
	}
	p.v.write(t, r.projection, text)
	p.v.setLineKey(t, r.projection, p.line.Name, "assumptions", name)
	p.v.setLineKey(t, r.projection, p.line.Name, "inforce", p.tag+".csv")
	p.v.setLineKey(t, r.projection, p.line.Name, "inforce_layout", "inforce/"+p.tag+".yaml")
	keys := maps.Clone(p.c.keys)
	if p.c.sells {
		keys = map[string]string{"new_business": p.tag + "_sales.yaml"}
	}
	for k, x := range keys {
		p.v.addLineKey(t, r.projection, p.line.Name, k, x)
	}
	return p.v.tryRun(t, r, func(o *runner.Options) {
		o.Lines, o.Sensitivities, o.Detail = p.line.Name, "", "all"
		if p.c.sells { // the plan runs as a line of its own
			o.Lines += "," + p.line.Name + "_nb"
		}
		if p.log != nil {
			o.Log = p.log
		}
		if p.opts != nil {
			p.opts(o)
		}
	})
}

// at is a case's key as the file's: with the list's item, and from the
// number's block on after a dot (from the block's holder after two).
func (p policyReader) at(key string) string {
	if rest, ok := strings.CutPrefix(key, "."); ok {
		block := p.key[:strings.LastIndex(p.key, "|")]
		if up, ok := strings.CutPrefix(rest, "."); ok {
			block, rest = block[:strings.LastIndex(block, ".")], up
		}
		key = block + "." + rest
	}
	return strings.TrimPrefix(strings.ReplaceAll(strings.ReplaceAll(key, "|", "."), "[]", "["+p.c.item+"]"), ".")
}

// setOrder is a case's keys, the whole blocks before the keys in them.
func setOrder(m with) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	rank := func(k string) int { return (3 - (len(k) - len(strings.TrimLeft(k, ".")))) % 3 } // none, two, one dot
	slices.SortFunc(out, func(a, b string) int { return cmp.Or(rank(a)-rank(b), strings.Compare(a, b)) })
	return out
}

// policyNumber is a number a policy can read its own value of, with the case
// that shows it.
type policyNumber struct {
	key  string // block|key in it
	list bool
	rule bool // takes a rule list
	own  bool // a whole assumption, not in a block
	c    readCase
	// items is the list the number is in, as YAML, for the case's run.
	items func(*testing.T, variant) string
}

// reader is the number's policyReader on the inputs v (a copy of its own,
// when its case changes them).
func (n *policyNumber) reader(t *testing.T, v variant, tag string) policyReader {
	t.Helper()
	if n.c.prepare != nil {
		v = newVariant(t)
		n.c.prepare(t, v)
	}
	if n.items != nil {
		list, _, _ := strings.Cut(n.key, "[]|")
		list, _, _ = strings.Cut(list, "|")
		n.c.set[list] = n.items(t, v)
	}
	return newPolicyReader(t, v, tag, n.key, n.c)
}

// policyNumbers are the numbers TestNumberRunsAlikeHoweverRead walks.
func policyNumbers(t *testing.T) []policyNumber {
	t.Helper()
	var numbers []policyNumber
	declared := map[string]bool{}
	var items []string // the numbers that are an assumption of their own inside a list's item or a design
	for _, b := range assumptions.BlockNumbers() {
		name := b.Block + "." + b.Key
		if b.Own {
			items = append(items, name)
			continue
		}
		declared[name] = true
		declared[b.Block] = true
		if _, ok := readRefused[name]; ok {
			continue
		}
		c, ok := readsOf(b)
		if !ok {
			t.Errorf("%s is a number a policy can read its own value of, and no run shows it: add it to blockReadCases", name)
			continue
		}
		numbers = append(numbers, policyNumber{key: b.Block + "|" + b.Key, list: b.Vector, rule: !b.Vector, c: c})
	}
	for _, d := range assumptions.VariedNumbers() {
		declared[d.Key] = true
		if _, ok := readRefused[d.Key]; ok {
			continue
		}
		i := strings.LastIndex("."+d.Key, ".")
		if c, ok := ownReadCases[d.Key]; ok {
			numbers = append(numbers, policyNumber{key: strings.TrimSuffix(d.Key[:i], ".") + "|" + d.Key[i:], list: d.List, rule: true, own: true, c: c})
			continue
		}
		if why, ok := blankNotShown[d.Key]; ok {
			t.Errorf("%s: no run for it (%s): add one to ownReadCases", d.Key, why)
			continue
		}
		o := declaredCase(d.Key)
		for end, x := range readValue {
			if strings.HasSuffix(d.Key, end) {
				o.male = x
			}
		}
		if block, _, _ := strings.Cut(d.Key, "."); o.with[block+".secondary_guarantees"] == "null" {
			o.with["lapse.when_guaranteed_zero_av_by_policy_year"], o.with["lapse.scalar_while_guaranteed"] = "null", "null"
		}
		numbers = append(numbers, policyNumber{key: strings.TrimSuffix(d.Key[:i], ".") + "|" + d.Key[i:], list: d.List, rule: true, own: true, c: readCase{run: o.run, line: o.line, n: o.male, set: o.with, log: readInLog[d.Key]}})
	}
	// Those, and what else the loader declares: each has a run, or is refused.
	for _, d := range yamlx.NumericFields(assumptions.FileShape()) {
		if !nestedCashValue(d.Key) {
			items = append(items, d.Key)
		}
	}
	slices.Sort(items)
	for _, key := range slices.Compact(items) {
		if declared[key] {
			continue
		}
		declared[key] = true
		if _, ok := readRefused[key]; ok || readElsewhere[key] != "" {
			continue
		}
		c, ok := itemReadCase(key)
		if _, own := ownReadCases[key]; own {
			continue
		}
		if !ok {
			t.Errorf("%s: no run shows a policy's own value of it: add one to itemReadCase or ownReadCases, or to readRefused", key)
			continue
		}
		list, leaf, inList := strings.Cut(key, "[].")
		block := list + "[]"
		if !inList {
			i := strings.LastIndex(key, ".")
			block, leaf, list = key[:i], key[i+1:], key[:i]
		}
		rc := readCase{run: c.run, line: c.line, item: c.name, n: c.male, other: c.male * 0.7, set: maps.Clone(c.with), prepare: c.records}
		if rc.set == nil {
			rc.set = with{}
		}
		if leaf == "renewal.limit" {
			rc.other = 0 // readOther's: less is below the guarantee
		}
		rc.rising = leaf == "utilization_by_policy_year"
		rc.set[list] = "" // written from the item's case, in its run
		numbers = append(numbers, policyNumber{key: block + "|" + leaf, list: strings.HasSuffix(leaf, "_by_policy_year"), rule: true, own: true, c: rc,
			items: func(t *testing.T, v variant) string { return c.with1(t, v, list, leaf, "null") }})
	}
	for key, c := range ownReadCases {
		block, leaf := key[:strings.LastIndex(key, ".")], key[strings.LastIndex(key, ".")+1:]
		if !declared[key] && readElsewhere[block] != "" {
			numbers = append(numbers, policyNumber{key: block + "|" + leaf, rule: true, own: true, c: c})
		} else if c.value != nil || c.whole {
			numbers = append(numbers, policyNumber{key: block + "|" + leaf, list: c.whole && strings.HasSuffix(leaf, "_by_policy_year"), rule: true, own: true, c: c})
		} else if !declared[key] {
			t.Errorf("%s is no declared number: take it off ownReadCases", key)
		}
	}
	for _, k := range slices.Concat(slices.Collect(maps.Keys(readRefused)), slices.Collect(maps.Keys(readNotTested)), slices.Collect(maps.Keys(readElsewhere))) {
		if !declared[k] && !nestedCashValue(k) {
			t.Errorf("%s is no declared number: take it off the lists of what is not shown", k)
		}
	}
	return numbers
}

// A number runs the same however a policy comes to it: typed, as a rule
// list of one rule, from an in-force column whose every cell holds it, and
// from a table whose every row does. Every number a liability file can vary
// (assumptions.VariedNumbers) and every number inside a block or a list
// item that is made anew for a policy that reads one (BlockNumbers): where
// the engine looks the block up as the file's own, the policy's is not
// found and the block is ignored without a word (ACT-420, face growth). A
// list by policy year is compared with its column at one number for every
// year, and with its table and rule at numbers that step.
func TestNumberRunsAlikeHoweverRead(t *testing.T) {
	t.Parallel()
	numbers := policyNumbers(t)
	v := newVariant(t)
	v.write(t, cmtSeries, "year,cmt_5y\n2015,0.02\n2024,0.03\n2027,0.04\n2029,0.05\n2031,0.03\n")
	for i, n := range numbers {
		name := strings.TrimPrefix(strings.ReplaceAll(n.key, "|", "."), ".")
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			tag := fmt.Sprintf("read%d", i)
			p := n.reader(t, v, tag)
			v := p.v
			// try runs p with x, and gives the log's lines the case reads.
			try := func(p policyReader, form string, x any) (readRun, error) {
				t.Helper()
				p.log = &bytes.Buffer{}
				dir, err := p.run(t, form, x)
				out := readRun{dir: dir}
				for _, l := range strings.Split(p.log.String(), "\n") {
					if n.c.log != "" && strings.Contains(l, n.c.log) {
						out.log = append(out.log, l)
					}
				}
				return out, err
			}
			same := func(what, form string, typed readRun, x any) {
				t.Helper()
				got, err := try(p, form, x)
				if err != nil {
					t.Errorf("%s: refused: %v", what, err)
					return
				}
				ignore := func(f, col string) bool {
					return provenance(f, col) || col == "every_cell" || col == "some_cells" || n.c.label != "" && col == n.c.label
				}
				if d, err := treeDiff(typed.dir, got.dir, comparison{tol: tolerance(), ignore: ignore, paths: true}); err != nil || d != "" {
					t.Errorf("%s is not the number typed: %.900s %v", what, d, err)
				}
				if !slices.Equal(typed.log, got.log) {
					t.Errorf("%s: the run log says %q, and typed %q", what, got.log, typed.log)
				}
			}
			run := func(form string, x any) readRun {
				t.Helper()
				out, err := try(p, form, x)
				if err != nil {
					t.Fatalf("%s: %v", form, err)
				}
				return out
			}
			if n.c.value != nil {
				typed := run("typed", n.c.value)
				if other := run("without", nil); !movesOutput(t, other.dir, typed.dir) {
					t.Errorf("typed %v moves no output", n.c.value)
				}
				same("a rule list of one rule", "rule", typed, []any{map[string]any{"value": n.c.value}})
				return
			}
			var value any = n.c.n
			table := fmt.Sprintf("sex,value\nM,%v\nF,%v\n", n.c.n, n.c.n)
			if n.list {
				steps := []any{n.c.n, n.c.n * 0.75, n.c.n * 0.5, n.c.n * 0.25}
				for len(steps) < n.c.long {
					steps = append(steps, n.c.n*0.25)
				}
				if n.c.rising {
					slices.Reverse(steps[:4])
				}
				value, table = steps, cmp.Or(n.c.years, "policy_year")+",rate\n"
				for j, x := range steps {
					table += fmt.Sprintf("%d,%v\n", j+1, x)
				}
			}
			v.write(t, filepath.Join(p.dir, tag+"_table.csv"), table)
			typed := run("typed", value)
			base := p
			if n.own { // the key left out, not the file's own value
				base.c.set = maps.Clone(p.c.set)
				if base.c.set == nil {
					base.c.set = with{}
				}
				if base.c.set[name] == "" {
					base.c.set[name] = ""
				}
			}
			// The number moves an output, from the run without it (where that
			// is not refused) and from the run with another number.
			moved := func(what string, from readRun) {
				t.Helper()
				if d := movesOutput(t, from.dir, typed.dir) || !slices.Equal(from.log, typed.log); d == (readNotTested[name] != "") {
					t.Errorf("a typed %v moves no output of %s/%s from the run with %s, or it does and readNotTested says not", value, n.c.run, n.c.line, what)
				}
			}
			if without, err := try(base, "without", nil); err == nil {
				moved("it left out", without)
			}
			var other any = otherOf(name, n.c)
			if n.list {
				years := []any{other}
				for len(years) < n.c.long {
					years = append(years, other)
				}
				other = years
			}
			var otherRun readRun
			if readNotTested[name] == "" {
				q := p
				q.c.set = joinedSets(p.c.set, n.c.otherSet)
				var err error
				if otherRun, err = try(q, "other", other); err != nil {
					t.Fatalf("other: %v", err)
				}
				moved(fmt.Sprint(other), otherRun)
			}
			if n.rule {
				same("a rule list of one rule", "rule", typed, []any{map[string]any{"value": value}})
			}
			same("a table whose every row holds it", "table", typed, map[string]any{"from_table": tag + "_table.csv"})
			if n.rule {
				byRule := func(file string) any {
					return []any{map[string]any{"from_table": file}}
				}
				// A rule for one sex and another number for the rest: each
				// record's own cash flows are those of the run with its number
				// typed, so a rule skipped, or one run at 0, is seen.
				if readNotTested[name] == "" {
					shown := 0
					for _, sex := range []string{"male", "female"} {
						for from, read := range map[string]any{"from_table": tag + "_table.csv", "from_inforce": "every_cell"} {
							if n.list && from == "from_inforce" {
								continue // one number for every year: the form below
							}
							q := p
							if n.c.bySex != nil {
								q.c.set = joinedSets(p.c.set, n.c.bySex(sex))
							}
							what := fmt.Sprintf("a rule for the %ss that gives %s, and %v for the rest", sex, from, other)
							got, err := try(q, "rule_"+sex+"_"+from, []any{map[string]any{"sex": sex, from: read}, map[string]any{"value": other}})
							if err != nil {
								t.Errorf("%s: refused: %v", what, err)
								continue
							}
							if n.c.log != "" { // in the log, by record: against the numbers typed by sex
								want, err := try(q, "rule_"+sex+"_typed", []any{map[string]any{"sex": sex, "value": value}, map[string]any{"value": other}})
								if err != nil {
									t.Fatal(err)
								}
								if !slices.Equal(want.log, got.log) {
									t.Errorf("%s: the run log says %q, and typed %q", what, got.log, want.log)
								}
								if !slices.Equal(want.log, otherRun.log) {
									shown++
								}
								continue
							}
							shown += p.eachItsOwn(t, what, got.dir, map[bool]string{true: typed.dir, false: otherRun.dir}, sex)
						}
					}
					if shown == 0 {
						t.Errorf("no record's own cash flows tell %v from %v: a rule skipped would not be seen", value, other)
					}
				}
				missing := tag + "_missing.csv"
				if _, err := p.run(t, "rule_missing", byRule(missing)); err == nil || !strings.Contains(err.Error(), missing) {
					t.Errorf("a rule that names a table that isn't there: %v, want a refusal that names %s", err, missing)
				}
			}
			if n.list {
				var err error
				if typed, err = try(p, "typed_flat", []any{n.c.n}); err != nil { // one number does not do for it
					if _, col := try(p, "column", map[string]any{"from_inforce": "every_cell"}); col == nil {
						t.Errorf("one number typed is refused (%v), and from a column is not", err)
					}
					return
				}
			}
			same("a column whose every cell holds it", "column", typed, map[string]any{"from_inforce": "every_cell"})
			if n.rule { // for a list, what a read in its first place is
				same("a rule list of one column", "rule_one_column", typed, []any{map[string]any{"from_inforce": "every_cell"}})
			}
			same("a column that holds it in some cells, and by default in the rest", "column_default", typed, map[string]any{"from_inforce": "some_cells", "default": map[bool]any{false: n.c.n, true: []any{n.c.n}}[n.list && n.own]})
		})
	}
}

// eachItsOwn compares every record's cash flow file of a run in which sex has
// the number of the run in want[true] and the rest that of want[false], and
// a sales plan's line whole (its one cell is one sex's). It gives how many
// records of that sex the two runs tell apart.
func (p policyReader) eachItsOwn(t *testing.T, what, got string, want map[bool]string, sex string) (shown int) {
	t.Helper()
	rows, err := readCSV([]byte(p.v.read(t, p.tag+".csv")))
	if err != nil {
		t.Fatal(err)
	}
	id, col := slices.Index(rows[0], "id"), slices.Index(rows[0], "sex")
	is := func(row []string) bool { return strings.HasPrefix(sex, strings.ToLower(row[col][:1])) }
	files := map[string]bool{} // by the file's name: whether its record is of the sex
	for _, row := range rows[1:] {
		files[row[id]+"_cashflows.csv"] = is(row)
	}
	same := func(a, b string) bool {
		x, errX := os.ReadFile(a)
		y, errY := os.ReadFile(b)
		if err := errors.Join(errX, errY); err != nil {
			t.Fatal(err)
		}
		if bytes.Equal(x, y) || tolerance() == 0 {
			return bytes.Equal(x, y)
		}
		rx, errX := readCSV(x)
		ry, errY := readCSV(y)
		if errX != nil || errY != nil || len(rx) != len(ry) {
			return false
		}
		for i := range rx {
			for j := range rx[i] {
				u, err1 := yamlx.ParseFinite(rx[i][j])
				v, err2 := yamlx.ParseFinite(ry[i][j])
				if rx[i][j] != ry[i][j] && (err1 != nil || err2 != nil || math.Abs(u-v) > tolerance()*max(1, math.Abs(u))) {
					return false
				}
			}
		}
		return true
	}
	seen := 0
	err = filepath.WalkDir(got, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		of, ok := files[d.Name()]
		if d.Name() == "aggregate_cashflows.csv" && filepath.Base(filepath.Dir(path)) == p.line.Name+"_nb" {
			of, ok = is(rows[1]), true
		}
		if !ok {
			return nil
		}
		seen++
		rel, _ := filepath.Rel(got, path)
		if !same(path, filepath.Join(want[of], rel)) {
			t.Errorf("%s: %s is not that of the run with its own number typed", what, rel)
		}
		if of && !same(filepath.Join(want[true], rel), filepath.Join(want[false], rel)) {
			shown++
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// Each record's row of the summary, but for the columns that name inputs.
	summary := func(dir string) [][]string {
		var out [][]string
		_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
			if err == nil && d.Name() == "policy_summary.csv" && filepath.Base(filepath.Dir(path)) == p.line.Name {
				out = append(out, csvRows(t, filepath.Dir(path), d.Name())...)
			}
			return err
		})
		return out
	}
	g, w := summary(got), map[bool][][]string{true: summary(want[true]), false: summary(want[false])}
	for i, row := range g {
		if row[0] == g[0][0] { // a header: one for each scenario
			continue
		}
		of, ok := files[row[slices.Index(g[0], "id")]+"_cashflows.csv"]
		if !ok {
			continue
		}
		differ := false
		for j, cell := range row {
			if name := g[0][j]; name == "every_cell" || name == "some_cells" || name == p.c.label || provenance("", name) {
				continue
			}
			if cell != w[of][i][j] {
				u, err1 := yamlx.ParseFinite(cell)
				v, err2 := yamlx.ParseFinite(w[of][i][j])
				if err1 != nil || err2 != nil || math.Abs(u-v) > tolerance()*max(1, math.Abs(u)) {
					t.Errorf("%s: %s, %s of the summary: %s, and %s with its own number typed", what, row[slices.Index(g[0], "id")], g[0][j], cell, w[of][i][j])
					break
				}
			}
			differ = differ || w[true][i][j] != w[false][i][j]
		}
		if of && differ {
			shown++
		}
	}
	if seen < len(files) {
		t.Errorf("%s: %d cash flow files for %d records", what, seen, len(files))
	}
	return shown
}

// movesOutput reports whether two runs' outputs differ.
func movesOutput(t *testing.T, a, b string) bool {
	t.Helper()
	d, err := treeDiff(a, b, comparison{tol: relTol, ignore: provenance, paths: true})
	if err != nil {
		t.Fatal(err)
	}
	return d != ""
}

// readRun is a run's output folder and the log lines its case reads.
type readRun struct {
	dir string
	log []string
}

// joinedSets is a's keys and b's over them.
func joinedSets(a, b with) with {
	out := maps.Clone(a)
	if out == nil {
		out = with{}
	}
	maps.Copy(out, b)
	return out
}

// columnSum is the total of a column of a run's CSV file, over every month.
func columnSum(t *testing.T, dir, file, column string) float64 {
	t.Helper()
	rows := csvRows(t, dir, file)
	j := slices.Index(rows[0], column)
	if j < 0 {
		t.Fatalf("%s has no column %s: %v", file, column, rows[0])
	}
	sum := 0.0
	for _, r := range rows[1:] {
		x, err := yamlx.ParseFinite(r[j])
		if err != nil {
			t.Fatal(err)
		}
		sum += x
	}
	return sum
}

// The death benefits, reserves and statements of golden preneed with a face
// growth number read per policy, by their figures (ACT-420: 591,014.83 of
// death benefits, those of no growth pattern, in 0.3.0), and the cash value
// of golden whole life read from a column with a default.
func TestPolicyReadFigures(t *testing.T) {
	t.Parallel()
	v := newVariant(t)
	v.write(t, "figure_schedule.csv", "policy_year,rate\n1,1\n2,0.95\n3,0.9\n4,0.85\n5,0.8\n6,0.75\n7,0.7\n8,0.65\n9,0.6\n10,0.55\n11,0.5\n")
	type figure struct {
		file, column string
		want         float64
	}
	for i, c := range []struct {
		name, key string
		c         readCase
		x         any
		figures   []figure
	}{
		{"face growth's last year", "death_benefit|face_growth.to_policy_year", readCase{run: "main", line: "preneed", n: 10}, []any{map[string]any{"value": 10}},
			[]figure{{"preneed/aggregate_cashflows.csv", "death_benefits", 584174.25}, {"preneed/aggregate_cashflows.csv", "reserve_eom", 23596573.51}, {"preneed/income_statement_monthly.csv", "death_benefits", 584174.25}, {"preneed/income_statement_monthly.csv", "increase_in_reserves", 411430.99}, {"preneed/income_statement_monthly.csv", "pretax_income", 72725.44}}},
		{"face growth's cap", "death_benefit|face_growth.max_multiple", readCase{run: "main", line: "preneed", n: 1.15}, map[string]any{"from_inforce": "every_cell"},
			[]figure{{"preneed/aggregate_cashflows.csv", "death_benefits", 581695.47}, {"preneed/aggregate_cashflows.csv", "reserve_eom", 23373254.65}}},
		{"a face schedule from a table", "death_benefit|face_by_policy_year", readCase{run: "main", line: "preneed", level: true, set: with{".face_growth": ""}}, map[string]any{"from_table": "figure_schedule.csv"},
			[]figure{{"preneed/aggregate_cashflows.csv", "death_benefits", 407454.99}, {"preneed/aggregate_cashflows.csv", "reserve_eom", 8312651.54}}},
		{"an endowment's cash value from a column", "cash_values|pct_of_face.by_policy_year", readCase{run: "main", line: "endowment", n: 0.3, set: with{"cash_values": "{}"}}, map[string]any{"from_inforce": "every_cell"},
			[]figure{{"endowment/aggregate_cashflows.csv", "surrenders", 26513923.56}}},
		{"cash value from a column with a default", "cash_values|pct_of_face.by_policy_year", readCase{run: "wl", line: "wl", n: 0.3}, map[string]any{"from_inforce": "every_cell", "default": 0.3},
			[]figure{{"wl/aggregate_cashflows.csv", "surrenders", 1858590.99}, {"wl/aggregate_cashflows.csv", "reserve_eom", 99917973.96}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			p := newPolicyReader(t, v, fmt.Sprintf("figure%d", i), c.key, c.c)
			dir, err := p.run(t, "read", c.x)
			if err != nil {
				t.Fatal(err)
			}
			for _, f := range c.figures {
				if got := columnSum(t, dir, f.file, f.column); math.Abs(got-f.want) > 0.005 {
					t.Errorf("%s of %s: %.2f, want %.2f", f.column, f.file, got, f.want)
				}
			}
		})
	}
}

// Twin records that differ only in the cell a number reads each run on
// their own cell, in either order: every policy's results are its results
// with that number typed, and the line's are the sum of the typed runs'
// (each twin typed alike, so over the number of twins).
func TestTwinsReadTheirOwn(t *testing.T) {
	t.Parallel()
	v := newVariant(t)
	column := map[string]any{"from_inforce": "every_cell"}
	withDefault := map[string]any{"from_inforce": "every_cell", "default": 0.1}
	for i, c := range []struct {
		name, key string
		c         readCase
		x         any
		typed     []any // each twin's number, typed
		list      bool
	}{
		{"face growth's last year", "death_benefit|face_growth.to_policy_year", readCase{run: "main", line: "preneed", cells: []string{"10", "5"}}, column, []any{10, 5}, false},
		{"the other order", "death_benefit|face_growth.to_policy_year", readCase{run: "main", line: "preneed", cells: []string{"5", "10"}}, column, []any{5, 10}, false},
		{"face growth's cap", "death_benefit|face_growth.max_multiple", readCase{run: "main", line: "preneed", cells: []string{"1.05", "1.15"}}, column, []any{1.05, 1.15}, false},
		{"cash value", "cash_values|pct_of_face.by_policy_year", readCase{run: "wl", line: "wl", cells: []string{"0.3", "0.6"}}, column, []any{0.3, 0.6}, true},
		{"cash value, the other order", "cash_values|pct_of_face.by_policy_year", readCase{run: "wl", line: "wl", cells: []string{"0.6", "0.3"}}, column, []any{0.6, 0.3}, true},
		{"cash value with a default", "cash_values|pct_of_face.by_policy_year", readCase{run: "wl", line: "wl", cells: []string{"0.3", "0.6", ""}}, withDefault, []any{0.3, 0.6, 0.1}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			p := newPolicyReader(t, v, fmt.Sprintf("twins%d", i), c.key, c.c)
			run := func(form string, x any) string {
				t.Helper()
				dir, err := p.run(t, form, x)
				if err != nil {
					t.Fatalf("%s: %v", form, err)
				}
				return dir
			}
			policies, totals := c.c.line+"/policy_summary.csv", c.c.line+"/aggregate_cashflows.csv"
			read := run("read", c.x)
			got, total := csvRows(t, read, policies), csvRows(t, read, totals)
			sum := make([][]float64, len(total))
			for i := range sum {
				sum[i] = make([]float64, len(total[i]))
			}
			var typed [][][]string
			for j, x := range c.typed {
				if c.list {
					x = []any{x}
				}
				dir := run(fmt.Sprintf("typed%d", j), x)
				typed = append(typed, csvRows(t, dir, policies))
				for i, row := range csvRows(t, dir, totals) {
					for k := range row {
						n, _ := yamlx.ParseFinite(row[k]) // 0 for text
						sum[i][k] += n / float64(len(c.typed))
					}
				}
			}
			n, moved := len(c.typed), false
			for i, row := range got[1:] {
				own, other := typed[i%n][i+1], typed[(i+1)%n][i+1]
				moved = moved || !slices.Equal(own, other)
				for k, cell := range row {
					if name := got[0][k]; cell != own[k] && name != "every_cell" && name != "some_cells" {
						t.Fatalf("%s, %s: %s read, %s typed", row[0], name, cell, own[k])
					}
				}
			}
			if !moved {
				t.Error("no policy's results move with the number")
			}
			for i, row := range total[1:] {
				for k, cell := range row {
					n, err := yamlx.ParseFinite(cell)
					if err == nil && math.Abs(n-sum[i+1][k]) > 0.02+1e-9*math.Abs(n) {
						t.Fatalf("month %d, %s: %s read, %v the sum of the typed runs", i, total[0][k], cell, sum[i+1][k])
					}
				}
			}
		})
	}
}

// csvRows is a run's CSV file.
func csvRows(t *testing.T, dir, file string) [][]string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, file))
	if err != nil {
		t.Fatal(err)
	}
	rows, err := readCSV(b)
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

// Policies whose numbers differ each run on their own: a last growth year
// by sex inside the block is the whole block by sex, and a face schedule
// from a table moves a rate book's premiums (on the face at issue) as the
// schedule typed does.
func TestPoliciesReadTheirOwn(t *testing.T) {
	t.Parallel()
	v := newVariant(t)
	schedule := []any{1, 0.95, 0.9, 0.85, 0.8, 0.75, 0.7, 0.65, 0.6}
	table := "policy_year,rate\n"
	for i, x := range schedule {
		table += fmt.Sprintf("%d,%v\n", i+1, x)
	}
	v.write(t, "own_schedule.csv", table)
	bySex := "[{sex: female, value: {face_growth: {basis: simple, step: annual, max_multiple: 1.5, to_policy_year: 9}}}, {value: {face_growth: {basis: simple, step: annual, max_multiple: 1.5, to_policy_year: 6}}}]"
	for i, c := range []struct {
		name, key, column string
		c, whole          readCase
		x, typed          any
	}{
		{"a rule by sex", "death_benefit|face_growth.to_policy_year", "death_benefits",
			readCase{run: "main", line: "preneed", records: []string{",0.00,", ",0.03,"}},
			readCase{run: "main", line: "preneed", records: []string{",0.00,", ",0.03,"}, set: with{"death_benefit": bySex}},
			[]any{map[string]any{"sex": "female", "value": 9}, map[string]any{"value": 6}}, nil},
		{"a rate book's premium", "death_benefit|face_by_policy_year", "premiums",
			readCase{run: "rates", line: "term_rates", level: true}, readCase{run: "rates", line: "term_rates", level: true},
			map[string]any{"from_table": "own_schedule.csv"}, schedule},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			run := func(form string, rc readCase, x any) string {
				t.Helper()
				dir, err := newPolicyReader(t, v, fmt.Sprintf("own%d%s", i, form), c.key, rc).run(t, form, x)
				if err != nil {
					t.Fatalf("%s: %v", form, err)
				}
				return dir
			}
			read, whole, file := run("read", c.c, c.x), run("whole", c.whole, c.typed), c.c.line+"/aggregate_cashflows.csv"
			if d, err := treeDiff(whole, read, comparison{tol: tolerance(), ignore: provenance, paths: true, skip: func(f string) bool { return filepath.Base(f) == "load_report.csv" }}); err != nil || d != "" {
				t.Errorf("%.900s %v", d, err)
			}
			without := c.c
			without.set = with{"death_benefit": ""}
			if a, b := columnSum(t, run("without", without, nil), file, c.column), columnSum(t, read, file, c.column); math.Abs(a-b) < 1 {
				t.Errorf("%s of %.2f with the block and without it: nothing is shown", c.column, a)
			}
		})
	}
}

// A face schedule read from a table is the schedule typed on an endowment
// and on a whole life with reversionary bonuses; and beside a record's own
// face growth a schedule read is refused by record, as one typed is.
func TestFaceScheduleRead(t *testing.T) {
	t.Parallel()
	v := newVariant(t)
	schedule, rows := []any{1, 1, 1, 1, 1, 1, 1, 0.8, 0.5, 0.4}, "policy_year,rate\n"
	for i, x := range schedule {
		rows += fmt.Sprintf("%d,%v\n", i+1, x)
	}
	v.write(t, "schedule_read.csv", rows)
	table := map[string]any{"from_table": "schedule_read.csv"}
	const key = "death_benefit|face_by_policy_year"
	for i, c := range []readCase{{run: "main", line: "endowment"}, {run: "par", line: "wl_bonus"}} {
		t.Run(c.line, func(t *testing.T) {
			t.Parallel()
			tag := fmt.Sprintf("schedule%d", i)
			run := func(form string, c readCase, x any) (string, error) {
				return newPolicyReader(t, v, tag, key, c).run(t, form, x)
			}
			none, err1 := run("none", c, nil)
			typed, err2 := run("typed", c, schedule)
			read, err3 := run("read", c, table)
			if err := errors.Join(err1, err2, err3); err != nil {
				t.Fatal(err)
			}
			if d, err := treeDiff(typed, read, comparison{tol: tolerance(), ignore: provenance, paths: true}); err != nil || d != "" {
				t.Errorf("%.900s %v", d, err)
			}
			if !movesOutput(t, none, read) {
				t.Error("the schedule moves no output")
			}
			c.records = []string{",0.00,", ",0.03,"}
			for form, x := range map[string]any{"typed": schedule, "table": table, "column": map[string]any{"from_inforce": "every_cell"}} {
				c.n = 0.9
				if _, err := run("growth_"+form, c, x); err == nil || !strings.Contains(err.Error(), "so face_growth must be 0") {
					t.Errorf("%s, beside a record's face growth: %v, want a refusal", form, err)
				}
			}
		})
	}
}

// The run log says that a nonforfeiture basis' include_face_growth: false
// still values a face schedule, for a schedule read from a table as for one
// typed.
func TestFaceScheduleNoteFromTable(t *testing.T) {
	t.Parallel()
	v := newVariant(t)
	basis := v.read(t, "nonforfeiture/preneed_us_snfl.yaml")
	off := regexp.MustCompile(`(?m)^include_face_growth: true`).ReplaceAllString(basis, "include_face_growth: false")
	if off == basis {
		t.Fatal("test setup: the nonforfeiture basis has no include_face_growth: true")
	}
	v.write(t, "nonforfeiture/no_growth.yaml", off)
	v.write(t, "note_schedule.csv", "policy_year,rate\n1,1\n2,0.9\n3,0.8\n")
	for form, x := range map[string]any{"typed": []any{1, 0.9, 0.8}, "table": map[string]any{"from_table": "note_schedule.csv"}, "without": nil} {
		c := readCase{run: "main", line: "preneed", level: true, set: with{".face_growth": ""}}
		if x == nil {
			c.set = with{"death_benefit": ""}
		}
		p := newPolicyReader(t, v, "note_"+form, "death_benefit|face_by_policy_year", c)
		var log bytes.Buffer
		p.opts = func(o *runner.Options) { o.Nonforfeiture, o.Log = v.path("nonforfeiture/no_growth.yaml"), &log }
		if _, err := p.run(t, form, x); err != nil {
			t.Fatalf("%s: %v", form, err)
		}
		if got := strings.Contains(log.String(), "is contractual and is always valued"); got != (x != nil) {
			t.Errorf("%s: the note is in the run log: %v, want %v", form, got, x != nil)
		}
	}
}

// A period read from a record's cell is checked for that record, as one
// typed is at loading: a guarantee period of 0 months, and a market value
// adjustment's period that is not the crediting's guarantee period, are
// refused.
func TestPeriodCheckedPerPolicy(t *testing.T) {
	t.Parallel()
	v := newVariant(t)
	column := map[string]any{"from_inforce": "every_cell"}
	const mva = "period_months is 48 but"
	for i, c := range []struct {
		key  string
		c    readCase
		want string
	}{
		{"interest_sensitive_whole_life.accumulation_rate|guarantee_months", readCase{run: "main", line: "iswl"}, "guarantee_months"},
		{"interest_sensitive_whole_life.market_value_adjustment|period_months", readCase{run: "main", line: "iswl", n: 48,
			set: with{"interest_sensitive_whole_life.market_value_adjustment": "{market_rate: {tenor: 10y}, floor: -0.2, cap: 0.2}"}}, mva},
		{"account_value.contract.market_value_adjustment|period_months", readCase{run: "av", line: "fda_flex", n: 48}, mva},
	} {
		t.Run(c.key, func(t *testing.T) {
			t.Parallel()
			if _, err := newPolicyReader(t, v, fmt.Sprintf("months%d", i), c.key, c.c).run(t, "column", column); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("%v months from a column: %v, want a refusal that says %q", c.c.n, err, c.want)
			}
		})
	}
}

// A number listed in readRefused, given from a column, is refused at
// loading, with the file's words.
func TestReadRefused(t *testing.T) {
	t.Parallel()
	v := newVariant(t)
	v.write(t, cmtSeries, "year,cmt_5y\n2015,0.02\n2024,0.03\n2027,0.04\n2029,0.05\n2031,0.03\n")
	for i, key := range slices.Sorted(maps.Keys(readRefused)) {
		t.Run(key, func(t *testing.T) {
			t.Parallel()
			c := readRefused[key]
			p := newPolicyReader(t, v, fmt.Sprintf("refused%d", i), key, readCase{run: c.run, line: c.line, n: 0.02, set: c.set})
			if _, err := p.run(t, "column", nil); err == nil || c.want == "" || !strings.Contains(err.Error(), c.want) {
				t.Errorf("read from a column: %v, want a refusal that says %q", err, c.want)
			}
		})
	}
}
