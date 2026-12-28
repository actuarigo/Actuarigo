package gui

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/scenarios"
)

// K01's numbers: the product's lapse multiple by sex, the sensitivity's
// female row changed, then the product's male and other rows. The
// sensitivity projects as a file with the same rates written by hand and
// no link, month by month and through the runner; and not as one still on
// the product's old male rate.
func TestRuleLinksProject(t *testing.T) {
	m := resetFixture(t, "sensitivity", "whole_life", "liability_assumptions_wl", "modelpoints_wl", "actuarigo_standard")
	m.edit(t, m.base, lapseKey, bySex(0.7, 0.5, 1.0))
	m.edit(t, m.path, lapseKey, bySex(1.6, 0.5, 1.0))
	was := m.project(t, m.path)
	m.edit(t, m.base, lapseKey, bySex(0.7, 0.9, 1.2))
	control := func(name, rows string) string {
		p := filepath.Join(m.td, "sens", name+".yaml")
		writeTestFile(t, p, "format_version: 2\nextends: ../liability_assumptions_wl.yaml\nbasis_name: reset_test\nlapse:\n  scalar:\n"+rows)
		return p
	}
	now := control("now", "    - {sex: female, value: 1.6}\n    - {sex: male, value: 0.9}\n    - {value: 1.2}\n")
	old := control("old", "    - {sex: female, value: 1.6}\n    - {sex: male, value: 0.5}\n    - {value: 1.0}\n")
	got := m.project(t, m.path)
	m.project(t, now).check(t, got)
	m.project(t, old).check(t, was)
	if m.project(t, old).difference(got) == nil {
		t.Error("the product's male rate moves nothing: the comparison shows nothing")
	}
	if diff := m.sensDiff(t, m.path, now); diff != "" {
		t.Error(diff)
	}
	// The product's field cleared: the rows left on Base run at its blank
	// (1), as the product does.
	m.edit(t, m.base, lapseKey, []any{})
	if n, err := docNode(readFile(t, m.base), m.base); err != nil || n.At(lapseKey) != nil {
		t.Fatalf("the product is not blank (%v):\n%s", err, readFile(t, m.base))
	}
	blank := control("blank", "    - {sex: female, value: 1.6}\n    - {}\n")
	m.project(t, blank).check(t, m.project(t, m.path))
	if diff := m.sensDiff(t, m.path, blank); diff != "" {
		t.Error(diff)
	}
}

// linkSweep is where a field of the sweep below runs: a product fixture,
// what is merged over it (the keys the field needs beside it), and the
// value typed. only names the fields it is for; none, every field the
// product takes.
type linkSweep struct {
	product, file, points, layout, over string
	only                                map[string]string // field: the value typed
	nonforfeiture                       string
	years                               int // 5 when 0
}

func linkSweeps() []linkSweep {
	const std = "actuarigo_standard"
	const deaths = "../tables/USA_Mortality/2012_iam_period_anb.csv"
	income := "contract: {annuitization_purchase: {rate: 0.02}, minimum_cash_value: {maturity_income: {rate: 0.02, maturity_years: 10}}}"
	const redetermined = "premium_pct: 0.875, rate: {model805: {cmt: 0.04, floor: 0.0015}}, redetermination: {every_years: 5, cmt_series: us_stat/ag41_cmt.csv}"
	split := map[string]string{"charges.premium_load_up_to_target_by_policy_year": "[0.1]", "charges.premium_load_excess_by_policy_year": "[0.05]"}
	of := func(block string, m map[string]string) map[string]string {
		out := map[string]string{}
		for k, v := range m {
			out[block+"."+k] = v
		}
		return out
	}
	return []linkSweep{
		{product: "preneed", file: "liability_assumptions", points: "modelpoints", layout: std},
		{product: "whole_life", file: "liability_assumptions_wl", points: "modelpoints_wl", layout: std},
		{product: "whole_life", file: "bonus_wl", points: "modelpoints_bonus_wl", layout: "actuarigo_par"},
		{product: "term", file: "liability_assumptions_term", points: "modelpoints_term", layout: std},
		{product: "term", file: "liability_assumptions_term_plt", points: "modelpoints_term_plt", layout: "actuarigo_term_plt", years: 20},
		{product: "endowment", file: "liability_assumptions_endowment", points: "modelpoints_endowment", layout: std},
		{product: "spia", file: "liability_assumptions_spia", points: "modelpoints_spia", layout: "actuarigo_spia"},
		{product: "fda", file: "liability_assumptions_fda", points: "modelpoints_fda", layout: "actuarigo_fda"},
		{product: "fia", file: "liability_assumptions_fia", points: "modelpoints_fia", layout: "actuarigo_fia"},
		{product: "ul", file: "liability_assumptions_ul", points: "modelpoints_ul", layout: "actuarigo_ul"},
		{product: "ul", file: "liability_assumptions_ulsg", points: "modelpoints_ulsg", layout: "actuarigo_ulsg"},
		{product: "iul", file: "liability_assumptions_iul", points: "modelpoints_iul", layout: "actuarigo_iul"},
		{product: "iswl", file: "liability_assumptions_iswl", points: "modelpoints_iswl", layout: "actuarigo_iswl"},
		{product: "preneed", file: "riders_preneed", points: "modelpoints_riders_preneed", layout: "actuarigo_riders"},
		{product: "whole_life", file: "liability_assumptions_wl_par", points: "modelpoints_wl_par", layout: "actuarigo_par", years: 15},
		{product: "whole_life", file: "wl_loans", points: "modelpoints_wl_loans", layout: "actuarigo_loans"},
		{product: "term", file: "liability_assumptions_term_rates", points: "modelpoints_term_rates", layout: std},
		{product: "term", file: "chargebacks_term", points: "modelpoints_term", layout: std},
		{product: "endowment", file: "endowment_par", points: "modelpoints_endowment_par", layout: "actuarigo_par", years: 15},
		{product: "endowment", file: "bonus_money_back", points: "modelpoints_bonus_money_back", layout: "actuarigo_par", years: 25},
		{product: "fda", file: "chargebacks_fda", points: "modelpoints_fda_chargebacks", layout: "actuarigo_fda_chargebacks"},
		{product: "ul", file: "ul_loans", points: "modelpoints_ul_loans", layout: "actuarigo_ul_loans"},
		{product: "ul", file: "chargebacks_ul", points: "modelpoints_ul", layout: "actuarigo_ul"},
		{product: "ul", file: "liability_assumptions_ul_guaranteed", points: "modelpoints_ul", layout: "actuarigo_ul"},
		{product: "iul", file: "iul_guaranteed", points: "modelpoints_iul", layout: "actuarigo_iul"},
		{product: "iswl", file: "iswl_credited_to_fund", points: "modelpoints_iswl", layout: "actuarigo_iswl"},
		{product: "iswl", file: "iswl_mva", points: "modelpoints_iswl_mva", layout: "actuarigo_iswl_mva"},
		// The fields that need another key beside them.
		{product: "preneed", file: "liability_assumptions", points: "modelpoints", layout: std, over: "limited_death_benefit: {periods: [{to_month: 60, face_share: 0.1}], accidental_deaths: full_face}", only: map[string]string{"accidental_death_share": "[{share: 1}]"}},
		{product: "term", file: "liability_assumptions_term_plt", points: "modelpoints_term_plt", layout: "actuarigo_term_plt", years: 20, over: "post_level_term: {shock_lapse_by_jump_ratio: ~, shock_lapse_basis: ~, shock_lapse_max: 0.9, shock_lapse_per_jump_ratio: 0.05}",
			only: map[string]string{"post_level_term.shock_lapse_max": "0.3", "post_level_term.shock_lapse_per_jump_ratio": "0.2"}},
		{product: "fda", file: "liability_assumptions_fda", points: "modelpoints_fda", layout: "actuarigo_fda", over: "account_value: {contract: {minimum_cash_value: {" + redetermined + "}}}", only: map[string]string{"account_value.contract.minimum_cash_value.redetermination.every_years": "2"}},
		{product: "fia", file: "liability_assumptions_fia", points: "modelpoints_fia", layout: "actuarigo_fia", over: "fixed_indexed_annuity: {contract: {minimum_cash_value: {" + redetermined + "}}}", only: map[string]string{"fixed_indexed_annuity.contract.minimum_cash_value.redetermination.every_years": "2"}},
		{product: "fda", file: "liability_assumptions_fda", points: "modelpoints_fda", layout: "actuarigo_fda", over: "premium: {bonus_by_policy_year: [0.01]}", only: map[string]string{"premium.front_end_load_by_policy_year": "[0.05]"}},
		{product: "fda", file: "liability_assumptions_fda", points: "modelpoints_fda", layout: "actuarigo_fda", over: "account_value: {contract: {minimum_cash_value: {present_value_test: {maturity_years: 10, max_rate_over_contract: 0.005}}}}",
			only: map[string]string{"account_value.contract.minimum_cash_value.present_value_test.maturity_years": "20", "account_value.contract.minimum_cash_value.present_value_test.max_rate_over_contract": "0.002"}},
		{product: "whole_life", file: "liability_assumptions_wl", points: "modelpoints_wl", layout: std, nonforfeiture: "preneed_us_snfl", only: map[string]string{"eti_election": "1"}},
		{product: "spia", file: "liability_assumptions_spia", points: "modelpoints_spia", layout: "actuarigo_spia", over: "mortality: {rated_age_grade_off: {start_age: 70, end_age: 90}}",
			only: map[string]string{"mortality.rated_age_grade_off.start_age": "65", "mortality.rated_age_grade_off.end_age": "95"}},
		{product: "whole_life", file: "liability_assumptions_wl_par", points: "modelpoints_wl_par", layout: std, only: map[string]string{"dividends.scale.table": "par/div_scale_wl.csv", "dividends.pua_scale.table": "par/div_scale_pua.csv",
			"dividends.pua_purchase_rate.table": "par/pua_purchase_rate.csv", "dividends.pua_cash_value_rate.table": "par/pua_cash_value_rate.csv"}},
		{product: "whole_life", file: "bonus_wl", points: "modelpoints_bonus_wl", layout: "actuarigo_par", over: "dividends: {terminal_bonus: {pct_of_total_by_policy_year: ~}}", only: map[string]string{"dividends.terminal_bonus.per_1000_of_sa_by_policy_year": "[0, 10]"}},
		{product: "term", file: "liability_assumptions_term_rates", points: "modelpoints_term_rates", layout: std,
			only: map[string]string{"premium.rate_table": "term_premium_rates.csv", "premium.policy_fee_annual": "80", "premium.modal_factors": "{annual: 1, semiannual: 0.51, quarterly: 0.26, monthly: 0.09}"}},
		{product: "term", file: "liability_assumptions_term", points: "modelpoints_term_rates", layout: std, over: "premium: {type: fixed_pct, pct_of: face, pct_by_policy_year: [0.01]}", only: map[string]string{"premium.pct_by_policy_year": "[0.02]"}},
		{product: "term", file: "liability_assumptions_term_plt", points: "modelpoints_term_plt", layout: "actuarigo_term_plt", years: 20, over: "post_level_term: {guaranteed_art_premium_per_1000: {start_age: 45, rates: [5, 6, 7, 8, 9, 200]}}", only: map[string]string{"post_level_term.guaranteed_art_policy_fee_annual": "70"}},
		{product: "term", file: "liability_assumptions_term_plt", points: "modelpoints_term_plt", layout: "actuarigo_term_plt", years: 20, over: "post_level_term: {deterioration_method: flat_multiple, flat_multiple: [1.5], excess_lapse_reference: ~, deterioration_effectiveness: ~}", only: map[string]string{"post_level_term.flat_multiple": "[2, 1.5]"}},
		{product: "fda", file: "liability_assumptions_fda", points: "modelpoints_fda", layout: "actuarigo_fda", over: "account_value: {" + income + "}",
			only: map[string]string{"account_value.contract.minimum_cash_value.maturity_income.mortality": deaths, "account_value.contract.annuitization_purchase.mortality": deaths}},
		{product: "fia", file: "liability_assumptions_fia", points: "modelpoints_fia", layout: "actuarigo_fia", over: "fixed_indexed_annuity: {" + income + "}",
			only: map[string]string{"fixed_indexed_annuity.contract.minimum_cash_value.maturity_income.mortality": deaths, "fixed_indexed_annuity.contract.annuitization_purchase.mortality": deaths}},
		{product: "ul", file: "liability_assumptions_ul_guaranteed", points: "modelpoints_ul", layout: "actuarigo_ul", only: map[string]string{"universal_life.coi.guaranteed_table": "ul_guaranteed_coi.csv", "universal_life.maturity_age": "110"}},
		{product: "iul", file: "iul_guaranteed", points: "modelpoints_iul", layout: "actuarigo_iul", only: map[string]string{"indexed_universal_life.coi.guaranteed_table": "ul_guaranteed_coi.csv"}},
		{product: "ul", file: "liability_assumptions_ul", points: "modelpoints_ul", layout: "actuarigo_ul", over: "universal_life: {charges: {premium_load_by_policy_year: ~}}", only: of("universal_life", split)},
		{product: "iul", file: "liability_assumptions_iul", points: "modelpoints_iul", layout: "actuarigo_iul", over: "indexed_universal_life: {charges: {premium_load_by_policy_year: ~}}", only: of("indexed_universal_life", split)},
		{product: "ul", file: "ulsg_deficit", points: "modelpoints_ulsg_deficit", layout: "actuarigo_ulsg", only: map[string]string{"universal_life.deficit_interest_rate": "0.05"}},
		{product: "iul", file: "liability_assumptions_iul", points: "modelpoints_iul", layout: "actuarigo_iul", over: "indexed_universal_life: {zero_av_charges: deficit}", only: map[string]string{"indexed_universal_life.deficit_interest_rate": "0.05"}},
		{product: "iswl", file: "iswl_per_1000", points: "modelpoints_iswl", layout: "actuarigo_iswl", only: map[string]string{"interest_sensitive_whole_life.surrender_charge_per_1000.table": "ul_sc_per_1000.csv"}},
		{product: "iswl", file: "liability_assumptions_iswl", points: "modelpoints_iswl", layout: "actuarigo_iswl",
			only: map[string]string{"interest_sensitive_whole_life.accumulation_rate": "{guarantee_months: 60, stub: {rate: 0.030}, issue: {tenor: 10y, scalar: 1.0, spread: -0.015}, renewal: {tenor: 10y, scalar: 1.0, spread: -0.015}, floor: 0.015}"}},
	}
}

// linkRefused are the fields whose loader refuses every value: a link has
// nothing to sit beside. Each is checked to be refused.
var linkRefused = map[string]string{
	"rpu_min_premium_years":                   "reduced paid-up is not supported",
	"policy_loans.utilization_by_policy_year": "new loans are not modeled",
	"policy_loans.max_loan_pct_of_available":  "new loans are not modeled",
}

// linkTyped are values that tell where the sweep's others do not: a maximum
// below the charge it caps, an age or a year within the projection.
var linkTyped = map[string][]string{
	"charges.guaranteed.premium_load_by_policy_year":              {"[0.001]"},
	"charges.guaranteed.premium_load_up_to_target_by_policy_year": {"[0.001]"},
	"charges.guaranteed.premium_load_excess_by_policy_year":       {"[0.001]"},
	"charges.guaranteed.per_premium_charge":                       {"0.01"},
	"charges.guaranteed.pct_of_av_annual":                         {"0.0001"},
	"charges.guaranteed.per_1000_face_monthly_by_policy_year":     {"[0.0001]"},
	"maturity_age":     {"70", "75", "95"},
	"premium_stop_age": {"50", "60"},
	"net_cash_value_trigger_from_policy_year": {"30"},
	"first_dividend_year":                     {"30"},
	"from_year":                               {"30"},
	"terminal_dividend_from_year":             {"30"},
	"surrender_charge_by_policy_year":         {"[0.5]"},
	"crediting":                               {"{guarantee_months: 12, stub: {rate: 0.09}, issue: {rate: 0.09}, renewal: {rate: 0.09}, floor: 0.08}"},
	"premium_pct":                             {"1"},
	"market_value_adjustment":                 {"{market_rate: {tenor: 10y}, floor: -0.20, cap: 0.20}", "{market_rate: {tenor: 5y}}", "{market_rate: {tenor: 5y}, period_months: 60}"},
	"guaranteed_rate":                         {"0.06"},
	"rates_by_policy_year":                    {"[0.3]"},
}

// linkOneValue are the fields that take one value, their blank: nothing
// tells it from the blank.
var linkOneValue = map[string]string{
	"rpu_election": "0: reduced paid-up is not supported",
}

// linkEach are the words of a stop a file and one policy share.
var linkEach = map[string]string{
	"mortality.rated_age_grade_off.start_age": "mortality.rated_age_grade_off needs both start_age and end_age",
	"mortality.rated_age_grade_off.end_age":   "mortality.rated_age_grade_off needs both start_age and end_age",
}

// linkSample are the fields the default run sweeps beside those a fixture is
// named for: one of each kind of value, and those whose blank is not a plain
// number (another setting, none, or a stop).
var linkSample = []string{
	"lapse.scalar", "lapse.rates_by_policy_year", "lapse.dynamic", "lapse.scalar_while_guaranteed", "mortality.table", "mortality.improvement", "premium.mode",
	"cash_values", "death_benefit", "limited_death_benefit", "post_level_term.shock_lapse_by_jump_ratio", "post_level_term.level_policy_fee_annual", "post_level_term.guaranteed_art_premium_per_1000",
	"dividends.terminal_dividend_scalar", "account_value.crediting", "universal_life.charges.guaranteed.policy_fee_monthly", "policy_loans.charged_rate", "policy_loans.credited_rate_on_collateral",
	"rpu_election", "rpu_min_premium_years",
}

// Every field a link can sit on, through the runner. Over a product that
// leaves the field blank, the sensitivity types the female policies' value
// and leaves the rest on Base: every other policy runs as the product's,
// whether the link is the last rule or has a typed rule after it, or stops
// with the product's words where the product stops. Over a
// product whose rules take every policy with no rule for any other, a
// sensitivity that types a rule no policy takes runs as the product. No field is
// skipped: one that does not run fails the test, by name.
//
// The default run is a sample (linkSample, and the fields a fixture is named
// for). LINK_SWEEP_ALL=1 runs every field on every fixture that takes it:
// seven minutes on four cores. Run it for a change of the links, of how a
// blank resolves, or of a varying field's loader.
func TestRuleLinksOverABlank(t *testing.T) {
	td := copyTree(t)
	var fields []assumptionField
	for _, f := range liabilitySchema().Fields {
		if isVarying(f.Kind) {
			fields = append(fields, f)
		}
	}
	every := os.Getenv("LINK_SWEEP_ALL") != ""
	if !every {
		named := slices.Clone(linkSample)
		for _, c := range linkSweeps() {
			named = append(named, slices.Collect(maps.Keys(c.only))...)
		}
		for _, k := range named {
			if !slices.ContainsFunc(fields, func(f assumptionField) bool { return f.Key == k }) {
				t.Errorf("%s is no field a link can sit on", k)
			}
		}
		fields = slices.DeleteFunc(fields, func(f assumptionField) bool { return !slices.Contains(named, f.Key) })
	}
	t.Logf("%d fields, every one: %v", len(fields), every)
	for n, f := range fields {
		t.Run(f.Key, func(t *testing.T) {
			t.Parallel()
			var why, still []string
			ran, moved, resolved := 0, 0, 0
			var given []string // the values named for the field
			for key, v := range linkTyped {
				if strings.HasSuffix(f.Key, "."+key) || f.Key == key {
					given = append(given, v...)
				}
			}
			for _, c := range linkSweeps() {
				if v := c.only[f.Key]; v != "" {
					given = append(given, v)
				}
			}
			for i, c := range linkSweeps() {
				if !f.appliesTo(c.product) || c.only != nil && c.only[f.Key] == "" {
					continue
				}
				if !every && c.only == nil && (moved > 0 || slices.ContainsFunc(linkSweeps(), func(c linkSweep) bool { return c.only[f.Key] != "" })) {
					continue // the default run: the fixture named for it, or the first that tells
				}
				did, err := c.run(t, td, fmt.Sprintf("sweep_%03d_%02d", n, i), f, given)
				switch {
				case err != nil:
					why = append(why, c.file+": "+err.Error())
				case did:
					ran, moved = ran+1, moved+1
				default:
					ran, still = ran+1, append(still, c.file)
				}
			}
			// No results moved: each policy's assumptions, resolved.
			for i, c := range linkSweeps() {
				if moved == 0 && ran > 0 && f.appliesTo(c.product) && c.resolves(t, td, fmt.Sprintf("sweep_%03d_%02d", n, i), f, given) {
					resolved++
				}
			}
			said := strings.Join(why, "\n")
			switch want := linkRefused[f.Key]; {
			case want != "":
				if ran > 0 || !strings.Contains(said, want) {
					t.Errorf("not refused: take it out of linkRefused\n%s", said)
				}
			case ran == 0:
				t.Errorf("did not run: give it a fixture in linkSweeps\n%s", said)
			case (moved == 0 && resolved == 0) != (linkOneValue[f.Key] != ""):
				t.Errorf("nothing tells its values apart on %v: STILL", still)
			}
		})
	}
}

// typedFor are the values the sweep tries on a field.
func (c linkSweep) typedFor(td string, f assumptionField, given []string, own *yamlx.Node) []string {
	if v := c.only[f.Key]; v != "" {
		return []string{v}
	}
	out := slices.Clone(given)
	if own != nil && !yamlx.IsRuleList(own) {
		out = append(out, own.Flow())
	}
	for _, v := range linkFamily(f) {
		if n, err := valueNode(f, roundTripRule(v), td); err == nil && !yamlx.IsRuleList(n) {
			out = append(out, n.Flow())
		}
	}
	if f.Kind == kindVNumber {
		out = append(out, "1", "2", "65", "0.005")
	}
	return out
}

// without is the fixture with the field left out, and the value it had.
func (c linkSweep) without(t *testing.T, td string, f assumptionField) (doc, own *yamlx.Node) {
	t.Helper()
	doc, _, _, err := yamlx.LoadMergedWith(filepath.Join(td, c.file+".yaml"), assumptions.Options(nil))
	if err != nil {
		t.Fatal(err)
	}
	if c.over != "" {
		over, err := yamlx.ParseText([]byte(c.over+"\n"), "")
		if err != nil {
			t.Fatal(err)
		}
		doc = yamlx.Merge(doc, over)
	}
	if own = doc.At(f.Key); own != nil {
		in, last := doc, f.Key
		if i := strings.LastIndex(f.Key, "."); i >= 0 {
			in, last = doc.At(f.Key[:i]), f.Key[i+1:]
		}
		in.Delete(last)
	}
	return doc, own
}

// resolves compares, for a field no fixture's results tell apart, what a
// policy's assumptions resolve to: left on Base over the blank as with the
// field left out, where the value typed resolves to something else. False
// where the product does not take the field, or lacks its feature (typing
// the field turns it on).
func (c linkSweep) resolves(t *testing.T, td, id string, f assumptionField, given []string) bool {
	t.Helper()
	rates, err1 := scenarios.LoadInterestRates(filepath.Join(td, "interest_scenarios_3.yaml"))
	index, err2 := scenarios.LoadIndexLevels(filepath.Join(td, "index_scenarios.yaml"))
	if err1 != nil || err2 != nil {
		t.Fatal(err1, err2)
	}
	male := assumptions.Policy{Sex: assumptions.Male, PlanCode: "T10", IssueAge: 45, UWClass: "standard", Smoker: "nonsmoker", LevelMonths: 120}
	of := func(name, text string) (any, bool) {
		p := filepath.Join(td, id+"_"+name+".yaml")
		writeTestFile(t, p, text)
		b, err := assumptions.LoadBasisWith(p, assumptions.LoadOptions{InterestRates: &rates, IndexLevels: &index})
		if err != nil {
			return nil, false
		}
		pb, err := b.For(male)
		return pb, err == nil
	}
	doc, own := c.without(t, td, f)
	if i := strings.LastIndex(f.Key, "."); i >= 0 && doc.At(f.Key[:i]) == nil {
		return false
	}
	blank, ok := of("base", doc.Flow()+"\n")
	if !ok {
		return false
	}
	for _, v := range c.typedFor(td, f, given, own) {
		over := func(rules string) (any, bool) {
			n, err := yamlx.ParseText([]byte("v: "+rules+"\n"), "")
			if err != nil {
				t.Fatal(err)
			}
			return of("resolved", "extends: "+id+"_base.yaml\n"+strings.TrimSuffix(strings.TrimPrefix(keyed(f.Key, n.Get("v")).Flow(), "{"), "}")+"\n")
		}
		whole, ok := over(v)
		if !ok {
			continue
		}
		var typed, linked []string
		linkResolvedDiff("", reflect.ValueOf(blank), reflect.ValueOf(whole), &typed)
		if len(typed) == 0 {
			continue
		}
		got, ok := over("[{sex: female, value: " + v + "}, {from_base: true}]")
		if !ok {
			t.Errorf("%s: %s over a blank does not resolve", c.file, v)
			return true
		}
		if linkResolvedDiff("", reflect.ValueOf(blank), reflect.ValueOf(got), &linked); len(linked) > 0 {
			t.Errorf("%s: %s over a blank resolves otherwise than the field left out: %v", c.file, v, linked)
		}
		return true
	}
	return false
}

// linkResolvedDiff lists where two resolved assumptions differ, the rules they
// came from (Varying) aside.
func linkResolvedDiff(at string, a, b reflect.Value, out *[]string) {
	if strings.HasPrefix(a.Type().Name(), "Varying[") {
		return
	}
	switch a.Kind() {
	case reflect.Pointer, reflect.Interface:
		switch {
		case a.IsNil() && b.IsNil() || a.Kind() == reflect.Pointer && a.Pointer() == b.Pointer():
		case a.IsNil():
			*out = append(*out, at)
		case b.IsNil() || a.Elem().Type() != b.Elem().Type():
			*out = append(*out, at)
		default:
			linkResolvedDiff(at, a.Elem(), b.Elem(), out)
		}
	case reflect.Struct:
		for i := range a.NumField() {
			switch a.Type().Field(i).Name {
			case "ContractTerms", // the block's own terms, before the policy's are resolved
				"Redetermination": // the block's: the policy's is its period, RedeterminedEvery (0: none)
				continue
			}
			linkResolvedDiff(at+"."+a.Type().Field(i).Name, a.Field(i), b.Field(i), out)
		}
	case reflect.Slice, reflect.Array:
		if a.Len() != b.Len() {
			*out = append(*out, at)
			return
		}
		for i := range a.Len() {
			linkResolvedDiff(fmt.Sprintf("%s[%d]", at, i), a.Index(i), b.Index(i), out)
		}
	case reflect.Map, reflect.Func, reflect.Chan:
	default:
		if !a.Equal(b) {
			*out = append(*out, at)
		}
	}
}

// run compares a field's links on one product, its files in td named id:
// whether the value typed, for every policy, moves the policies the links
// leave on Base; an error when the product does not take the field.
func (c linkSweep) run(t *testing.T, td, id string, f assumptionField, given []string) (moved bool, err error) {
	years := c.years
	if years == 0 {
		years = 5
	}
	at := func(name string) string { return filepath.Join(td, id+"_"+name+".yaml") }
	writeTestFile(t, at("projection"), "valuation_date: 2026-01-31\nhorizon_years: "+strconv.Itoa(years)+"\nscenarios: {interest: interest_scenarios_3.yaml, index: index_scenarios.yaml, run: 1}\nlines_of_business:\n  - {name: line, product: "+c.product+
		", reserve_method: pv_cash_flows, inforce: "+c.points+".csv, inforce_layout: inforce/"+c.layout+".yaml, assumptions: "+id+"_base.yaml}\n")
	nf := "none"
	if c.nonforfeiture != "" {
		nf = filepath.Join(td, "nonforfeiture", c.nonforfeiture+".yaml")
	}
	// project gives each policy's results on the product and on each
	// sensitivity.
	project := func(sens map[string]string) (map[string]linkResults, error) {
		list := "format_version: 2\nsensitivities:\n"
		for name, text := range sens {
			writeTestFile(t, at(name), "extends: "+id+"_base.yaml\n"+text+"\n")
			list += "  - {name: " + name + ", lines: {line: " + id + "_" + name + ".yaml}}\n"
		}
		o := runner.Options{Projection: at("projection"), Out: t.TempDir(), Nonforfeiture: nf, Financials: "none", Workers: 1, PolicySummary: true, Seriatim: true, Log: io.Discard}
		if len(sens) > 0 {
			writeTestFile(t, at("sens"), list)
			o.Sensitivities = at("sens")
		}
		if err := runner.Run(context.Background(), o); err != nil {
			return nil, err
		}
		out := map[string]linkResults{"": readLinkResults(t, filepath.Join(o.Out, "line"))}
		for name := range sens {
			out[name] = readLinkResults(t, filepath.Join(o.Out, "sensitivities", name, "line"))
		}
		return out, nil
	}
	node := func(v string) *yamlx.Node {
		n, err := yamlx.ParseText([]byte("v: "+v+"\n"), "")
		if err != nil {
			t.Fatal(err)
		}
		return keyed(f.Key, n.Get("v"))
	}
	text := func(v string) string { // the key in a file that extends
		return strings.TrimSuffix(strings.TrimPrefix(node(v).Flow(), "{"), "}")
	}
	doc, own := c.without(t, td, f)
	typed := c.typedFor(td, f, given, own)
	writeTestFile(t, at("base"), doc.Flow()+"\n")
	blank, blankErr := project(nil)
	// alone gives a file's own results as the line's, with no product run
	// before it, or what stops it.
	alone := func(rules string) (linkResults, string) {
		writeTestFile(t, at("alone"), "extends: "+id+"_base.yaml\n"+rules+"\n")
		raw := string(readFile(t, at("projection")))
		writeTestFile(t, at("projection_alone"), strings.Replace(raw, id+"_base.yaml", id+"_alone.yaml", 1))
		o := runner.Options{Projection: at("projection_alone"), Out: t.TempDir(), Nonforfeiture: nf, Financials: "none", Workers: 1, PolicySummary: true, Seriatim: true, Log: io.Discard}
		if err := runner.Run(context.Background(), o); err != nil {
			said := strings.NewReplacer(filepath.Dir(at("alone"))+string(filepath.Separator), "", id+"_alone.yaml", "FILE", id+"_base.yaml", "FILE").Replace(err.Error())
			return nil, regexp.MustCompile(`FILE:\d+`).ReplaceAllString(said, "FILE")
		}
		return readLinkResults(t, filepath.Join(o.Out, "line")), ""
	}
	onBase := func(p map[string]string) bool {
		return p["sex"] == "M" && !strings.Contains("|Y|true|1|yes|", "|"+p["joint"]+"|")
	}
	// words are a stop's lines, each once. A list of bad in-force rows is the
	// rows of the policies left on Base, without its count: the link's own
	// rows are not bad.
	words := func(said string, policies linkResults) []string {
		lines := strings.Split(said, "\n")
		lines = slices.DeleteFunc(lines, func(l string) bool {
			if strings.Contains(l, " bad in-force row") {
				return true
			}
			m := regexp.MustCompile(`^in-force line \d+: ([^:]+): `).FindStringSubmatch(l)
			return m != nil && policies[m[1]] != nil && !onBase(policies[m[1]])
		})
		slices.Sort(lines)
		return slices.Compact(lines)
	}
	// same reports how two files run alone differ: other results, or another
	// stop. policies are the fixture's, nil when no list of rows is compared.
	// The grade-off ages are refused for a file and for a policy: the second
	// says whose and that one is blank.
	same := func(product, linked string, policies linkResults) string {
		a, stopA := alone(product)
		b, stopB := alone(linked)
		each := linkEach[f.Key]
		switch {
		case each != "" && strings.Contains(stopA, each) && strings.Contains(stopB, each+" (one is blank for this policy)"):
		case !slices.Equal(words(stopA, policies), words(stopB, policies)):
			return fmt.Sprintf("stops with %q, the product with %q", stopB, stopA)
		case stopA == "":
			return a.diff(b, func(map[string]string) bool { return true })
		}
		return ""
	}
	var refused error
	var policies linkResults
	v, taken := "", 0
	for _, x := range typed {
		if blankErr != nil {
			got, stop := alone(text(x))
			if stop != "" {
				refused = errors.New(stop)
				continue
			}
			v, policies = x, got
			break
		}
		whole, err := project(map[string]string{"whole": text(x)})
		if err != nil {
			refused = err
			continue // not a value this product takes
		}
		if moved = blank[""].diff(whole["whole"], onBase) != ""; moved || v == "" {
			v = x
		}
		if taken++; moved || taken == 4+len(given) {
			break
		}
	}
	if v == "" {
		return false, refused
	}
	last, first := text("[{sex: female, value: "+v+"}, {from_base: true}]"), text("[{sex: male, from_base: true}, {value: "+v+"}]")
	if blankErr != nil { // the product stops: so do its links, with its words
		t.Logf("STOPS %s: %.200s", c.file, blankErr)
		moved = true
		for _, rules := range []string{last, first} {
			if diff := same("", rules, policies); diff != "" {
				t.Errorf("%s: %s over a blank the product stops on: %s", c.file, rules, diff)
			}
		}
	} else {
		got, err := project(map[string]string{"last": last, "first": first})
		if err != nil {
			t.Errorf("%s: %s over a blank: %v", c.file, v, err)
			return moved, nil
		}
		for _, name := range []string{"last", "first"} {
			if diff := got[""].diff(got[name], onBase); diff != "" {
				t.Errorf("%s: %s over a blank, the link %s: %s", c.file, v, name, diff)
			}
		}
	}
	// The product has a rule for the female policies only: the others stop
	// it, or run at its blank, and so with a link.
	writeTestFile(t, at("base"), yamlx.Merge(doc, node("[{sex: female, value: "+v+"}]")).Flow()+"\n")
	for _, rules := range []string{text("[{plan: NO_SUCH_PLAN, value: " + v + "}, {from_base: true}]"), text("[{sex: male, from_base: true}, {value: " + v + "}]")} {
		if diff := same("", rules, policies); diff != "" {
			t.Errorf("%s: %s over a product with rules for female only: %s", c.file, rules, diff)
		}
	}
	// The product's rules take every policy, though not every policy
	// there could be (an age over 200): nothing is blank.
	writeTestFile(t, at("base"), yamlx.Merge(doc, node("[{sex: male, value: "+v+"}, {issue_age: [0, 200], value: "+v+"}]")).Flow()+"\n")
	got, err := project(map[string]string{"split": text("[{plan: NO_SUCH_PLAN, value: " + v + "}, {from_base: true}]")})
	if err != nil {
		t.Errorf("%s: %s over a split product: %v", c.file, v, err)
	} else if diff := got[""].diff(got["split"], func(map[string]string) bool { return true }); diff != "" {
		t.Errorf("%s: %s over a split product: %s", c.file, v, diff)
	}
	return moved, nil
}

// A rule of the loan rate with no value is a rate of 0, as it always was
// (owner, 2026-12-22: "a blank loan rate should run as 0"), not a stop.
func TestBlankLoanRateRuleRunsAtZero(t *testing.T) {
	td := copyTree(t)
	run := func(rate string) (linkResults, error) {
		writeTestFile(t, filepath.Join(td, "loan_rate.yaml"), "extends: ul_loans.yaml\npolicy_loans:\n  charged_rate: "+rate+"\n")
		writeTestFile(t, filepath.Join(td, "loan_run.yaml"), "valuation_date: 2026-01-31\nhorizon_years: 5\nscenarios: {interest: interest_scenarios_3.yaml, run: 1}\nlines_of_business:\n  - {name: line, product: ul, reserve_method: pv_cash_flows, inforce: modelpoints_ul_loans.csv, inforce_layout: inforce/actuarigo_ul_loans.yaml, assumptions: loan_rate.yaml}\n")
		o := runner.Options{Projection: filepath.Join(td, "loan_run.yaml"), Out: t.TempDir(), Nonforfeiture: "none", Financials: "none", Workers: 1, PolicySummary: true, Seriatim: true, Log: io.Discard}
		if err := runner.Run(context.Background(), o); err != nil {
			return nil, err
		}
		return readLinkResults(t, filepath.Join(o.Out, "line")), nil
	}
	all := func(map[string]string) bool { return true }
	blank, err1 := run("[{sex: female, value: 0.06}, {}]")
	zero, err2 := run("[{sex: female, value: 0.06}, {value: 0}]")
	six, err3 := run("0.06")
	if err := errors.Join(err1, err2, err3); err != nil {
		t.Fatal(err)
	}
	if diff := zero.diff(blank, all); diff != "" {
		t.Errorf("a rule with no value is not a rate of 0: %s", diff)
	}
	if zero.diff(six, all) == "" {
		t.Error("the rate moves nothing: the comparison shows nothing")
	}
}

// A row typed is never dropped beside a row left on Base: where the loader
// refuses the value in a file with no link, it refuses it with one, in the
// same words, in a run and on the page's save.
func TestRuleLinksKeepTypedRows(t *testing.T) {
	td := copyTree(t)
	for n, c := range []struct{ key, base, value, says string }{
		{"post_level_term.flat_multiple", "extends: liability_assumptions_term_plt.yaml\npost_level_term: {deterioration_method: static, excess_lapse_reference: ~}\n", "[2, 1.5]", "flat_multiple goes with deterioration_method: flat_multiple only"},
		{"premium.pct_by_policy_year", "extends: liability_assumptions_term_plt.yaml\npremium: {type: fixed_amount}\n", "[0.02]", "pct_by_policy_year applies to type fixed_pct only"},
	} {
		t.Run(c.key, func(t *testing.T) {
			at := func(name string) string { return fmt.Sprintf("kept_%d_%s.yaml", n, name) }
			write := func(name, text string) { writeTestFile(t, filepath.Join(td, at(name)), text) }
			block, last, _ := strings.Cut(c.key, ".")
			rules := func(rest string) string {
				return "format_version: 2\nextends: " + at("base") + "\n" + block + ":\n  " + last + ":\n    - {sex: female, value: " + c.value + "}\n    - " + rest + "\n"
			}
			write("base", "format_version: 2\n"+c.base)
			write("projection", "format_version: 2\nvaluation_date: 2026-01-31\nhorizon_years: 1\nscenarios: {interest: interest_scenarios_3.yaml, run: 1}\nlines_of_business:\n  - {name: line, product: term, reserve_method: pv_cash_flows, inforce: modelpoints_term_plt.csv, inforce_layout: inforce/actuarigo_term_plt.yaml, assumptions: "+at("base")+"}\n")
			write("sens", "format_version: 2\nsensitivities:\n  - {name: s, lines: {line: "+at("child")+"}}\n")
			write("run", "projection: "+at("projection")+"\nsensitivities: "+at("sens")+"\n")
			run := func(sens string) string {
				o := runner.Options{Projection: filepath.Join(td, at("projection")), Sensitivities: sens, Out: t.TempDir(), Nonforfeiture: "none", Financials: "none", Workers: 1, Log: io.Discard}
				if err := runner.Run(context.Background(), o); err != nil {
					return err.Error()
				}
				return ""
			}
			if said := run(""); said != "" {
				t.Fatalf("the product does not run: %s", said)
			}
			for _, rest := range []string{"{value: " + c.value + "}", "{from_base: true}"} {
				write("child", rules(rest))
				if said := run(filepath.Join(td, at("sens"))); !strings.Contains(said, c.says) {
					t.Errorf("beside %s the row typed is not refused: %q", rest, said)
				}
			}
			// The page refuses the save: the file is as it was.
			s, path := &Server{prefs: prefs{RunFile: filepath.Join(td, at("run"))}}, filepath.Join(td, at("child"))
			write("child", "format_version: 2\nextends: "+at("base")+"\n")
			was := string(readFile(t, path))
			req := reqFrom(apiGetDoc(t, s, docLiability, path, "term"), "term")
			req.Values[c.key] = []any{map[string]any{"when": map[string]any{"sex": "female"}, "value": []any{0.02}}, map[string]any{"when": map[string]any{}, "value": nil}}
			req.Overrides = append(req.Overrides, c.key)
			if out := apiSaveDoc(t, s, req); out["saved"] != false || len(out["errors"].([]any)) == 0 || string(readFile(t, path)) != was {
				t.Errorf("the page's save: %v\n%s", out, readFile(t, path))
			}
		})
	}
}

// Fields whose blank is another setting, on a product where that setting
// matters, the sensitivity saved by its page: the policies left on Base run
// as in a sensitivity that does not touch the field.
func TestRuleLinksOverAnotherSetting(t *testing.T) {
	td := copyTree(t)
	layout := string(readFile(t, filepath.Join(td, "inforce", "actuarigo_spia.yaml")))
	writeTestFile(t, filepath.Join(td, "inforce", "rated.yaml"), strings.Replace(layout, "\nfields:\n", "\nfields:\n  rated_years: {value: 5}\n", 1))
	male := func(v any) any { // the other policies on Base, as the page sends them
		return []any{map[string]any{"when": map[string]any{"sex": "male"}, "value": v}, map[string]any{"when": map[string]any{}, "value": nil}}
	}
	for n, c := range []struct {
		name, product, file, points, layout, over string
		typed                                     map[string]any
	}{
		{"level_policy_fee_annual", "term", "liability_assumptions_term_plt", "modelpoints_term_plt", "actuarigo_term_plt", "", map[string]any{"post_level_term.level_policy_fee_annual": male(10.0)}},
		{"rated_age_grade_off", "spia", "liability_assumptions_spia", "modelpoints_spia", "rated", "", map[string]any{"mortality.rated_age_grade_off.start_age": male(70.0), "mortality.rated_age_grade_off.end_age": male(90.0)}},
	} {
		t.Run(c.name, func(t *testing.T) {
			at := func(name string) string { return fmt.Sprintf("other_%d_%s.yaml", n, name) }
			write := func(name, text string) { writeTestFile(t, filepath.Join(td, at(name)), text) }
			for _, name := range []string{"untouched", "linked"} {
				write(name, "format_version: 2\nextends: "+c.file+".yaml\n"+c.over+"\n")
			}
			write("projection", "format_version: 2\nvaluation_date: 2026-01-31\nhorizon_years: 25\nscenarios: {interest: interest_scenarios_3.yaml, run: 1}\nlines_of_business:\n  - {name: line, product: "+c.product+
				", reserve_method: pv_cash_flows, inforce: "+c.points+".csv, inforce_layout: inforce/"+c.layout+".yaml, assumptions: "+c.file+".yaml}\n")
			write("sens", "format_version: 2\nsensitivities:\n  - {name: untouched, lines: {line: "+at("untouched")+"}}\n  - {name: linked, lines: {line: "+at("linked")+"}}\n")
			write("run", "projection: "+at("projection")+"\nsensitivities: "+at("sens")+"\n")
			s, path := &Server{prefs: prefs{RunFile: filepath.Join(td, at("run"))}}, filepath.Join(td, at("linked"))
			req := reqFrom(apiGetDoc(t, s, docLiability, path, c.product), c.product)
			for key, v := range c.typed {
				req.Values[key] = v
				if !slices.Contains(req.Overrides, key) {
					req.Overrides = append(req.Overrides, key)
				}
			}
			if out := apiSaveDoc(t, s, req); out["saved"] != true {
				t.Fatal(out)
			}
			if text := string(readFile(t, path)); strings.Count(text, "from_base: true") != len(c.typed) {
				t.Fatalf("the rows left on Base are not saved so:\n%s", text)
			}
			o := runner.Options{Projection: filepath.Join(td, at("projection")), Sensitivities: filepath.Join(td, at("sens")), Out: t.TempDir(), Nonforfeiture: "none", Financials: "none", Workers: 1, PolicySummary: true, Seriatim: true, Log: io.Discard}
			if err := runner.Run(context.Background(), o); err != nil {
				t.Fatal(err)
			}
			read := func(name string) linkResults {
				return readLinkResults(t, filepath.Join(o.Out, "sensitivities", name, "line"))
			}
			untouched, linked := read("untouched"), read("linked")
			of := func(sex string) func(map[string]string) bool {
				return func(p map[string]string) bool { return p["sex"] == sex }
			}
			if diff := untouched.diff(linked, of("F")); diff != "" {
				t.Errorf("left on Base: %s", diff)
			}
			if untouched.diff(linked, of("M")) == "" {
				t.Error("the value typed moves nothing: the comparison shows nothing")
			}
		})
	}
}

// linkResults are a run's per-policy results, by policy.
type linkResults map[string]map[string]string

func readLinkResults(t *testing.T, dir string) linkResults {
	t.Helper()
	rows, err := csv.NewReader(bytes.NewReader(readFile(t, filepath.Join(dir, "policy_summary.csv")))).ReadAll()
	if err != nil || len(rows) < 3 {
		t.Fatalf("%s: %d rows (%v)", dir, len(rows), err)
	}
	out := linkResults{}
	for _, r := range rows[1:] {
		m := map[string]string{}
		for i, k := range rows[0] {
			m[k] = r[i]
		}
		out[m["id"]] = m
	}
	return out
}

// diff is the first result of the policies take gives that differs, over
// the columns both runs have: a feature's own columns are there once some
// policy has it, and what it moves is in the others. dividend_option names
// the option of every policy once the product has dividends at all.
func (r linkResults) diff(got linkResults, take func(map[string]string) bool) string {
	n := 0
	for id, want := range r {
		if !take(want) {
			continue
		}
		n++
		if got[id] == nil {
			return id + " has no results"
		}
		for k, a := range want {
			if b, ok := got[id][k]; ok && a != b && k != "dividend_option" {
				return fmt.Sprintf("%s: %s is %q, the product's %q", id, k, b, a)
			}
		}
	}
	if n == 0 {
		return "no policy compared"
	}
	return ""
}

// A list's items follow the product, whatever it changes: a sensitivity
// changes one row of an item, then the product changes that item's other
// row and another item, adds an item, removes one and reorders them. The
// sensitivity projects as the product with that one row typed in.
func TestRuleLinksItemsFollow(t *testing.T) {
	byPlan := func(first, rest any) any {
		return []any{map[string]any{"when": map[string]any{"plan": []any{"WLGD"}}, "value": first}, map[string]any{"when": map[string]any{}, "value": rest}}
	}
	list := func(value any) any { return []any{value} }
	for _, c := range []struct {
		key, item, field, other string
		value                   func(x any) any
		was, now, mine          [2]float64 // the item's rates: plan, rest
		otherField              string
		otherValue              any
	}{
		{"commissions.items", "Renewal commission", "rate_by_policy_year", "First-year commission", list, [2]float64{0.03, 0.05}, [2]float64{0.03, 0.09}, [2]float64{0.04, 0}, "to_policy_year", roundTripRule(3.0)},
		{expenseListKey, "Maintenance per policy", "rate", "Maintenance share of premium", func(x any) any { return x }, [2]float64{150, 200}, [2]float64{150, 300}, [2]float64{400, 0}, "rate", roundTripRule(0.04)},
	} {
		t.Run(c.key, func(t *testing.T) {
			t.Parallel()
			m := resetFixture(t, "sensitivity", "whole_life", "liability_assumptions_wl", "modelpoints_wl", "actuarigo_standard")
			items := func(path string) []any {
				t.Helper()
				v, _ := apiGetDoc(t, m.server, docLiability, path, m.product).Values[c.key].([]any)
				if len(v) < 2 {
					t.Fatal("the fixture has not two items")
				}
				return v
			}
			set := func(v []any, item, field string, x any) []any { setItem(t, v, itemEdit{item, field, x}); return v }
			rows := func(first, rest float64) any { return byPlan(c.value(first), c.value(rest)) }
			m.edit(t, m.base, c.key, set(items(m.base), c.item, c.field, rows(c.was[0], c.was[1])))
			m.edit(t, m.path, c.key, set(items(m.path), c.item, c.field, rows(c.mine[0], c.was[1])))
			saved := string(readFile(t, m.path))
			if !strings.Contains(saved, yamlx.FromBaseKey) || strings.Contains(saved, c.other) {
				t.Fatalf("not one row and a link:\n%s", saved)
			}
			rest := c.was[1]
			last := m.project(t, m.path)
			check := func(what string, moves bool, v []any) {
				t.Helper()
				m.edit(t, m.base, c.key, v)
				got := m.project(t, m.path)
				if string(readFile(t, m.path)) != saved {
					t.Fatalf("%s: the product's save wrote the sensitivity", what)
				}
				product := readFile(t, m.base)
				m.edit(t, m.base, c.key, set(items(m.base), c.item, c.field, rows(c.mine[0], rest)))
				want := m.project(t, m.base)
				writeTestFile(t, m.base, string(product))
				if err := want.difference(got); err != nil {
					t.Errorf("%s: the sensitivity runs otherwise than by hand: %v", what, err)
				}
				if moves && last.difference(got) == nil {
					t.Errorf("%s moves nothing: the comparison shows nothing", what)
				}
				last = got
			}
			rest = c.now[1]
			check("the item's other row", true, set(items(m.base), c.item, c.field, rows(c.now[0], rest)))
			check("another item", true, set(items(m.base), c.other, c.otherField, c.otherValue))
			check("an item added first", true, append([]any{map[string]any{"name": "Bonus", "counts_as": "maintenance", "charged_on": "per_policy", "rate": roundTripRule(25.0)}}, items(m.base)...))
			v := items(m.base)
			slices.Reverse(v)
			check("reordered", false, v)
			check("another item removed", true, slices.DeleteFunc(items(m.base), func(x any) bool { return expenseName(x) == c.other }))
		})
	}
}
