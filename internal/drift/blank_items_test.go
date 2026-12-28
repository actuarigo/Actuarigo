package drift

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/goccy/go-yaml"
)

// itemCase is a run that shows a number inside a list item: the item, by
// name in the list the file gives ("" for a block that is no list), and
// the item's other keys it needs (operatorCase.with: the file's).
type itemCase struct {
	operatorCase
	file, name string
	beside     map[string]string
}

const (
	strategyList  = "fixed_indexed_annuity.strategies"
	guaranteeList = "universal_life.secondary_guarantees"
	fdaGLWB       = "account_value.contract.glwb"
)

func strategyCase(item string, x float64, beside map[string]string) itemCase {
	return itemCase{operatorCase{run: "main", line: "fia", male: x}, "liability_assumptions_fia.yaml", item, beside}
}

// guaranteeCase is a guarantee alone on the line, whose charges use up the
// account value, so that it decides what stays in force.
func guaranteeCase(kind string, x float64, beside map[string]string) itemCase {
	all := map[string]string{"kind": kind, "lifetime": "true"}
	if kind == "shadow_account" {
		all["credited_rate_by_policy_year"], all["coi"] = "[0.04]", "{table: ulsg_coi.csv}"
	}
	for k, v := range beside {
		all[k] = v
	}
	return itemCase{operatorCase{run: "main", line: "ulsg", male: x, with: map[string]string{"universal_life.charges.policy_fee_monthly": "900"},
		records: rewrite("modelpoints_ulsg_loans.csv", ",minimum,", ",,")}, "", "sg", all}
}

func riderCase(item string, x float64, beside map[string]string) itemCase {
	return itemCase{operatorCase{run: "main", line: "preneed", male: x}, "riders_preneed.yaml", item, beside}
}

// rewrite is a case's records: file with each match of the pattern replaced.
func rewrite(file, pattern, with string) func(*testing.T, variant) {
	return func(t *testing.T, v variant) {
		was := v.read(t, file)
		now := regexp.MustCompile(pattern).ReplaceAllString(was, with)
		if now == was {
			t.Fatalf("%s: nothing matches %s", file, pattern)
		}
		v.write(t, file, now)
	}
}

func (c itemCase) on(records func(*testing.T, variant)) itemCase {
	c.records = records
	return c
}

func costCase(item string, x float64) itemCase {
	return itemCase{operatorCase{run: "items", line: "term_items", male: x}, "term_items.yaml", item, nil}
}

func glwbCase(x float64, beside map[string]string) itemCase {
	return itemCase{operatorCase{run: "av", line: "fda_flex", male: x}, "fda_glwb.yaml", "", beside}
}

// blankItemCases are the numbers inside list items, by key.
var blankItemCases = map[string]itemCase{
	"expenses.items[].rate":                   costCase("Maintenance per policy", 90),
	"expenses.items[].rate_by_policy_year":    costCase("Per 1,000 of face", 0.5),
	"expenses.items[].inflation":              costCase("Maintenance per policy", 0.1),
	"expenses.items[].from_policy_year":       costCase("Premiums paid to date", 9),
	"expenses.items[].to_policy_year":         costCase("Per 1,000 of face", 9),
	"commissions.items[].rate":                costCase("First-year commission", 0.3),
	"commissions.items[].rate_by_policy_year": costCase("Renewal commission", 0.2),
	"commissions.items[].inflation":           costCase("Renewal commission", 0.1),
	"commissions.items[].from_policy_year":    costCase("Renewal commission", 9),
	"commissions.items[].to_policy_year":      costCase("First-year commission", 3),

	"riders[].claim_rate.scalar":           riderCase("ADB", 0.5, nil),
	"riders[].claim_cost_per_1000.scalar":  riderCase("WP", 0.5, nil),
	"riders[].incidence.scalar":            riderCase("ADB", 0.5, map[string]string{"kind": "accelerated_ci", "claim_rate": "null", "incidence.table": "riders/ci_incidence.csv"}).on(rewrite("modelpoints_riders_preneed.csv", `ADB=\d+`, "ADB=0.5")),
	"riders[].mortality.scalar":            riderCase("ADB", 0.5, map[string]string{"kind": "term", "life": "secondary", "claim_rate": "null", "mortality.table": "riders/ci_incidence.csv"}).on(rewrite("modelpoints_riders_preneed.csv", `(?m)(ADB=[^,]*),,$`, "$1,F,50")),
	"riders[].premium_per_1000.scalar":     riderCase("ADB", 0.5, nil),
	"riders[].premium_pct_of_base_premium": riderCase("WP", 0.2, nil),
	"riders[].commission_pct_of_premium":   riderCase("WP", 0.7, nil),
	"riders[].expense_pct_of_premium":      riderCase("WP", 0.7, nil),
	"riders[].to_age":                      riderCase("ADB", 60, nil),
	"riders[].term_years":                  riderCase("ADB", 4, nil),
	"riders[].premium_years":               riderCase("ADB", 4, nil),

	guaranteeList + "[].premium_load_by_policy_year":          guaranteeCase("shadow_account", 0.9, nil),
	guaranteeList + "[].negative_balance_rate":                guaranteeCase("shadow_account", 0.3, nil),
	guaranteeList + "[].per_1000_face_monthly_by_policy_year": guaranteeCase("shadow_account", 2, nil),
	guaranteeList + "[].policy_fee_monthly":                   guaranteeCase("shadow_account", 500, nil),
	guaranteeList + "[].pct_of_av_annual":                     guaranteeCase("shadow_account", 0.5, nil),
	guaranteeList + "[].coi.scalar":                           guaranteeCase("shadow_account", 9, nil),
	guaranteeList + "[].coi.additive":                         guaranteeCase("shadow_account", 0.05, nil),
	guaranteeList + "[].interest_rate":                        guaranteeCase("cumulative_premium", 0.2, map[string]string{"minimum_premium_annual": "2000", "premiums_paid": "9000", "minimum_due": "10000"}),
	guaranteeList + "[].opening_value":                        guaranteeCase("shadow_account", 90000, nil),
	guaranteeList + "[].premiums_paid":                        guaranteeCase("cumulative_premium", 90000, map[string]string{"minimum_premium_annual": "9000"}),
	guaranteeList + "[].minimum_due":                          guaranteeCase("cumulative_premium", 90000, map[string]string{"minimum_premium_annual": "2000"}),

	strategyList + "[].cap_by_policy_year":               strategyCase("SP500_CAP", 0.01, nil),
	strategyList + "[].participation":                    strategyCase("SP500_CAP", 0.1, nil),
	strategyList + "[].participation_by_policy_year":     strategyCase("SP500_CAP", 0.1, map[string]string{"participation": "null"}),
	strategyList + "[].spread":                           strategyCase("SP500_CAP", 0.05, map[string]string{"spread_applies": "before_participation"}),
	strategyList + "[].spread_by_policy_year":            strategyCase("SP500_CAP", 0.05, map[string]string{"spread_applies": "before_participation"}),
	strategyList + "[].floor":                            strategyCase("SP500_CAP", 0.02, nil),
	strategyList + "[].ceiling":                          strategyCase("FIXED", 0.01, nil),
	strategyList + "[].trigger_rate_by_policy_year":      strategyCase("SP500_CAP", 0.01, map[string]string{"method": "trigger", "cap_by_policy_year": "null", "participation": "null"}),
	strategyList + "[].trigger_level":                    strategyCase("SP500_CAP", 0.5, map[string]string{"method": "trigger", "cap_by_policy_year": "null", "participation": "null", "trigger_rate_by_policy_year": "[0.05]"}),
	strategyList + "[].credit_by_policy_year":            strategyCase("SP500_CAP", 0.05, map[string]string{"method": "specified", "cap_by_policy_year": "null", "participation": "null", "index": "null"}),
	strategyList + "[].monthly_cap_by_policy_year":       strategyCase("SP500_CAP", 0.01, map[string]string{"method": "monthly_sum", "cap_by_policy_year": "null", "participation": "null"}),
	strategyList + "[].credit_multiplier_by_policy_year": strategyCase("SP500_CAP", 3, nil),
	strategyList + "[].option_budget_pct_by_policy_year": strategyCase("SP500_CAP", 0.01, nil),
	strategyList + "[].index.dividend_yield":             strategyCase("SP500_CAP", 0.05, map[string]string{"index.scenario": "null", "index.name": "SP500"}),
	strategyList + "[].term_months":                      strategyCase("SP500_CAP", 24, nil),
	strategyList + "[].renewal.guaranteed":               strategyCase("SP500_CAP", 0.2, map[string]string{"renewal": renewal}),
	strategyList + "[].renewal.limit":                    strategyCase("SP500_CAP", 0.011, map[string]string{"renewal": renewal}),
	strategyList + "[].renewal.pricing.volatility":       strategyCase("SP500_CAP", 0.4, map[string]string{"renewal": renewal}),
	strategyList + "[].renewal.pricing.dividend_yield":   strategyCase("SP500_CAP", 0.05, map[string]string{"renewal": renewal}),

	// A rider design's keys, which its own decoder reads.
	fdaGLWB + ".efficiency":                 glwbCase(0.3, nil),
	fdaGLWB + ".fee_pct":                    glwbCase(0.03, map[string]string{"fee_pct_of_benefit_base": "null"}),
	fdaGLWB + ".fee_years":                  glwbCase(3, nil),
	fdaGLWB + ".benefit_base_bonus_pct":     glwbCase(0.4, map[string]string{"benefit_base_bonus_months": "300"}),
	fdaGLWB + ".benefit_base_bonus_months":  glwbCase(300, map[string]string{"benefit_base_bonus_pct": "0.4"}),
	fdaGLWB + ".utilization_by_policy_year": glwbCase(0.9, nil),
}

// blankItemNumberRefused is why the number an item's blank stands for is
// refused typed.
var blankItemNumberRefused = map[string]string{
	strategyList + "[].renewal.pricing.volatility": "a volatility given must be above 0; left out, options are priced at their intrinsic value",
}

const renewal = "{solve: cap, guaranteed: 0.01, budget: specified, pricing: {volatility: 0.17, risk_free: {tenor: 5y}}}"

// A number of a list item given no value for a policy, by a rule or by a
// table with no row for it, runs as the item without it
// (TestBlankRuleRunsAsLeftOut, inside the lists).
func TestBlankItemNumberRunsAsLeftOut(t *testing.T) {
	t.Parallel()
	declared := map[string]assumptions.VariedNumber{}
	for _, n := range yamlx.NumericFields(assumptions.FileShape()) {
		if strings.Contains(n.Key, "[]") {
			declared[n.Key] = assumptions.VariedNumber{Key: n.Key, List: n.List, BlankDefault: n.BlankDefault}
		}
	}
	for key := range declared {
		if _, ok := blankItemCases[key]; !ok && blankItemNotShown(key) == "" {
			t.Errorf("%s: no run for it: add one to blankItemCases, or say why in blankItemNotShown", key)
		}
	}
	for key, c := range blankItemCases {
		d, ok := declared[key]
		if !ok && !strings.HasPrefix(key, fdaGLWB) {
			t.Errorf("%s is no declared number: take it off blankItemCases", key)
			continue
		}
		d.List = d.List || strings.HasSuffix(key, "_by_policy_year")
		c.item, d.Key = true, key
		t.Run(key, func(t *testing.T) {
			t.Parallel()
			list, leaf, ok := strings.Cut(key, "[].")
			if !ok {
				list, leaf = fdaGLWB, strings.TrimPrefix(key, fdaGLWB+".")
			}
			blankForms(t, c.operatorCase, d, "null", func(v variant, value string) map[string]string {
				keys := map[string]string{list: c.with1(t, v, list, leaf, value)}
				for k, x := range c.with {
					keys[k] = x
				}
				return keys
			})
		})
	}
}

// with1 is the list (or block) with the item's leaf at value.
func (c itemCase) with1(t *testing.T, v variant, list, leaf, value string) string {
	t.Helper()
	var at any = []any{map[string]any{"name": c.name}}
	if c.file != "" {
		if err := yaml.Unmarshal([]byte(v.read(t, c.file)), &at); err != nil {
			t.Fatal(err)
		}
		for _, k := range strings.Split(list, ".") {
			at = at.(map[string]any)[k]
		}
	}
	set := func(m map[string]any) {
		for _, kv := range append(sortedPairs(c.beside), [2]string{leaf, value}) {
			var x any
			if err := yaml.Unmarshal([]byte(kv[1]), &x); err != nil {
				t.Fatal(err)
			}
			setDotted(m, kv[0], x)
		}
	}
	if m, ok := at.(map[string]any); ok {
		set(m)
	} else {
		n := 0
		for _, it := range at.([]any) {
			if m := it.(map[string]any); fmt.Sprint(m["name"]) == c.name {
				set(m)
				n++
			}
		}
		if n != 1 {
			t.Fatalf("%d items named %q in %s of %s", n, c.name, list, c.file)
		}
	}
	out, err := yaml.Marshal(at)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func sortedPairs(m map[string]string) [][2]string {
	var out [][2]string
	for _, k := range slices.Sorted(maps.Keys(m)) {
		out = append(out, [2]string{k, m[k]})
	}
	return out
}

// blankItemNotShown is why a declared number inside a list is in no case.
func blankItemNotShown(key string) string {
	switch {
	case strings.HasPrefix(key, "indexed_universal_life.strategies[]"):
		return "the FIA's strategies are the same block"
	case strings.HasPrefix(key, "indexed_universal_life.secondary_guarantees[]"):
		return "the UL's guarantees are the same block"
	case strings.HasSuffix(key, ".interest_bonus"), strings.HasSuffix(key, ".interest_bonus_from_year"),
		strings.HasSuffix(key, "].premium_load_up_to_target_by_policy_year"), strings.HasSuffix(key, "].premium_load_excess_by_policy_year"):
		return "one of a pair: left out alone, the file is refused"
	case strings.HasPrefix(key, guaranteeList+"[].to_"):
		return "left out, the line has no guarantee and none of its columns; a policy given no end has no guarantee: TestSecondaryGuaranteeEndPerPolicy (assumptions)"
	case strings.HasSuffix(key, ".specified_premium_annual"):
		return "left out, a record with none of its own is refused, and its own replaces a typed one: TestSpecifiedPremiumLeftOutIsRecords (assumptions)"
	case strings.HasSuffix(key, ".index.specified_by_policy_year"), strings.HasSuffix(key, ".index.fixed_growth"):
		return "the strategy's only index: left out, the file is refused"
	case strings.HasSuffix(key, ".renewal.budget.target_spread"):
		return "one value for every policy: rules are refused"
	case strings.HasPrefix(key, "cash_values."), strings.HasPrefix(key, "accidental_death_share[]"),
		strings.HasPrefix(key, "limited_death_benefit.periods[]"), strings.Contains(key, "_by_declaration[]"):
		return "a step of a schedule: the schedule varies by policy, a number in it does not"
	case strings.Contains(key, ".coi_by_attained_age."):
		return "a rate scale: the scale varies by policy, a number in it does not"
	}
	return ""
}
