package gui

import (
	"maps"
	"slices"
	"strings"
	"testing"
)

// SN1a §2.2 (SN1a_what_a_sensitivity_writes): a
// table-file input (the mortality table, COI rates, a dividend scale) takes
// no operator of its own; a sensitivity scales it through its decrement's
// scale and addition keys where it has them (role scale|additive). The
// ones with no scale key can only be replaced by another table in a
// sensitivity: sensitivityNoOperator lists them, each with why, for the
// review (a scale key where one is wanted is a spec of its own).
// It lists too the numbers a sensitivity sets by value only (ValueOnly,
// UP1b: prudent-estimate mortality's credibility and policy years), whose
// rows offer no Scale or Add though the loader reads them as numbers.
var sensitivityNoOperator = map[string]string{
	"premium.rate_table":               "the premium rates by issue age; no premium scale key",
	"mortality.toward.table":           "the industry table prudent-estimate mortality grades toward; no scale key, replaced in a sensitivity",
	"mortality.toward.credibility":     "value only: a typed credibility, never scaled",
	"mortality.toward.claims_duration": "value only: a policy duration",
	"mortality.toward.company_to":      "value only: a policy year",
	"mortality.toward.grade_to":        "value only: a policy year",
	"account_value.contract.minimum_cash_value.maturity_income.mortality":         "the nonforfeiture maturity income table: a regulatory basis, replaced whole",
	"account_value.contract.annuitization_purchase.mortality":                     "the annuitization purchase table: no scale key",
	"universal_life.coi.guaranteed_table":                                         "the guaranteed maximum COI: a contract term, replaced whole",
	"universal_life.surrender_charge_per_1000.table":                              "the surrender charge per 1,000: no scale key",
	"fixed_indexed_annuity.contract.annuitization_purchase.mortality":             "the annuitization purchase table: no scale key",
	"fixed_indexed_annuity.contract.minimum_cash_value.maturity_income.mortality": "the nonforfeiture maturity income table: a regulatory basis, replaced whole",
	"dividends.scale.table":                                                       "the dividend scale: no scale key",
	"dividends.pua_scale.table":                                                   "the PUA dividend scale: no scale key",
	"dividends.pua_purchase_rate.table":                                           "the PUA purchase rates: no scale key",
	"dividends.pua_cash_value_rate.table":                                         "the PUA cash value rates: no scale key",
	"dividends.interest_adjustment.base.table":                                    "the interest adjustment's base table: no scale key",
	"dividends.interest_adjustment.base.net_premium.table":                        "the interest adjustment's net premiums: no scale key",
	"dividends.bonus.cash_value_rate.table":                                       "the terminal bonus cash value rates: no scale key",
	"interest_sensitive_whole_life.pua_purchase_rate.table":                       "the PUA purchase rates: no scale key",
	"interest_sensitive_whole_life.pua_cash_value_rate.table":                     "the PUA cash value rates: no scale key",
	"interest_sensitive_whole_life.surrender_charge_per_1000.table":               "the surrender charge per 1,000: no scale key",
	"indexed_universal_life.coi.guaranteed_table":                                 "the guaranteed maximum COI: a contract term, replaced whole",
	"indexed_universal_life.surrender_charge_per_1000.table":                      "the surrender charge per 1,000: no scale key",
}

// tableFileInput is a field whose value is a table file: a v_path, or a
// path key that names a table.
func tableFileInput(f assumptionField) bool {
	return f.Kind == kindVPath || f.Kind == kindPath && strings.HasSuffix(f.Key, "table")
}

func TestSensitivityNoOperator(t *testing.T) {
	scaled := map[string]bool{} // the composites with a scale or addition key
	for _, f := range assumptionFields {
		if f.Composite != "" && (f.Role == roleScale || f.Role == roleAdditive) {
			scaled[f.Composite] = true
		}
	}
	listed := map[string]bool{}
	for _, f := range assumptionFields {
		if f.ValueOnly {
			_, inList := sensitivityNoOperator[f.Key]
			listed[f.Key] = true
			if f.Operator || !inList {
				t.Errorf("%s is value only: operator %v, listed in sensitivityNoOperator %v; want no operator, listed", f.Key, f.Operator, inList)
			}
			continue
		}
		if !tableFileInput(f) {
			continue
		}
		if f.Operator {
			t.Errorf("%s is a table file and takes an operator: its row would offer Scale and Add", f.Key)
		}
		_, inList := sensitivityNoOperator[f.Key]
		listed[f.Key] = true
		switch {
		case scaled[f.Composite] && inList:
			t.Errorf("%s is scaled through its %s scale key: take it off sensitivityNoOperator", f.Key, f.Composite)
		case !scaled[f.Composite] && !inList:
			t.Errorf("%s is a table file with no scale key: list it in sensitivityNoOperator, with why", f.Key)
		}
	}
	for _, k := range slices.Sorted(maps.Keys(sensitivityNoOperator)) {
		if !listed[k] {
			t.Errorf("%s is not a table-file input or a value-only number: take it off sensitivityNoOperator", k)
		}
	}
}
