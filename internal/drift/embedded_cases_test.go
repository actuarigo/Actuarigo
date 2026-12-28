package drift

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/goccy/go-yaml"
)

// operatorCase is a run that reads a number key: the line, two values by
// sex, what the operators do to them, and the keys it needs beside it
// (dotted key: YAML value).
type operatorCase struct {
	run, line string
	male, all float64
	times     float64
	plus      float64
	with      map[string]string
	typed     string                    // a list typed in place of [male]
	records   func(*testing.T, variant) // changes the records first
	item      bool                      // the number is inside a list item
	block     bool                      // the number is inside a block that varies by policy
	whole     bool                      // it is a whole number
}

const (
	mcv       = "contract.minimum_cash_value."
	iam       = "../../../tables/USA_Mortality/2012_iam_period_anb.csv"
	cmtSeries = "op_cmt.csv" // written by TestBlankRuleRunsAsLeftOut
)

// The contract keys an FDA and an FIA share, by key within the contract.
func contractCase(block, run, line, rest string) operatorCase {
	c := operatorCase{run: run, line: line, male: 0.02, all: 0.03, times: 1.5, plus: 0.01}
	k := func(s string) string { return block + "." + s }
	charges := "contract.surrender_charge_by_policy_year"
	single := func() { // the tests a single premium contract takes
		c.run, c.line = "alm", "fda"
		if block == "fixed_indexed_annuity" {
			c.run, c.line = "main", "fia"
		}
	}
	switch rest {
	case "contract.policy_fee":
		c.male, c.all, c.plus = 40, 50, 10
	case "contract.free_withdrawal":
		c.male, c.all = 0.05, 0.08
	case mcv + "premium_pct":
		c.male, c.all, c.times, c.plus = 0.9, 0.95, 1.05, 0.05
		c.with = map[string]string{k(mcv + "rate"): "0.05", k(charges): years(0.5)}
	case mcv + "rate":
		c.male = 0.05
		c.with = map[string]string{k(mcv + "premium_pct"): "0.9", k(charges): years(0.5)}
	case mcv + "annual_fee":
		c.male, c.all, c.plus = 100, 200, 50
		c.with = map[string]string{k(mcv + "premium_pct"): "1", k(mcv + "rate"): "0.05", k(charges): years(0.5)}
	case mcv + "premium_tax_pct":
		c.with = map[string]string{k(mcv + "premium_pct"): "1", k(mcv + "rate"): "0.05", k(charges): years(0.5)}
	case mcv + "redetermination.every_years":
		c.male, c.all, c.times, c.plus = 2, 4, 1.5, 1
		c.with = map[string]string{k(mcv + "premium_pct"): "1", k(charges): years(0.5),
			k(mcv + "rate"): "{model805: {cmt: 0.02, floor: 0.0015}}", k(mcv + "redetermination.cmt_series"): cmtSeries}
	case mcv + "present_value_test.maturity_years":
		single()
		c.male, c.all, c.times, c.plus = 10, 12, 1.5, 3
		c.with = map[string]string{k(charges): years(0.05)}
	case mcv + "present_value_test.max_rate_over_contract":
		single()
		c.male, c.all, c.plus = 0.002, 0.004, 0.003
		c.with = map[string]string{k(mcv + "present_value_test.maturity_years"): "12", k(charges): years(0.03)}
	case mcv + "maturity_income.rate":
		single()
		c.with = map[string]string{k(mcv + "maturity_income.mortality"): iam}
	case mcv + "maturity_income.maturity_years":
		single()
		c.male, c.all, c.times, c.plus = 10, 12, 1.5, 3
		c.with = map[string]string{k(mcv + "maturity_income.mortality"): iam, k(mcv + "maturity_income.rate"): "0.02"}
	case "contract.annuitization_purchase.rate":
		c.run = "us_stat"
		c.line = map[string]string{"account_value": "us_fda", "fixed_indexed_annuity": "us_fia"}[block]
		c.male, c.all = 0.08, 0.1
		c.with = map[string]string{k("contract.annuitization_purchase.mortality"): iam, k(charges): years(0.5)}
		if block == "fixed_indexed_annuity" { // the guaranteed rate alone
			c.with[k("contract.annuitization_purchase.current_rates_if_better")] = "false"
		}
	}
	return c
}

func embeddedCase(key string) operatorCase {
	block, rest, _ := strings.Cut(key, ".")
	switch block {
	case "account_value":
		return contractCase(block, "av", "fda_flex", rest)
	case "fixed_indexed_annuity":
		return contractCase(block, "main", "fia_flex", rest)
	}
	c := operatorCase{run: "av", line: "iul", male: 0.02, all: 0.03, times: 1.5, plus: 0.01}
	switch rest {
	case "coi.scalar", "coi.rating":
		c.male, c.all = 0.8, 0.9
	case "charges.policy_fee_monthly", "charges.per_premium_charge", "charges.per_1000_face_monthly_by_policy_year":
		c.male, c.all, c.plus = 4, 5, 1
	case "premium_persistency_by_policy_year":
		c.male, c.all, c.times, c.plus = 0.5, 0.6, 1.2, 0.1
	case "charges.premium_load_up_to_target_by_policy_year", "charges.premium_load_excess_by_policy_year",
		"charges.guaranteed.premium_load_up_to_target_by_policy_year", "charges.guaranteed.premium_load_excess_by_policy_year":
		c.with = map[string]string{"indexed_universal_life.charges.premium_load_by_policy_year": "null"}
		for _, part := range []string{"up_to_target", "excess"} {
			if k := "charges.premium_load_" + part + "_by_policy_year"; k != rest {
				c.with["indexed_universal_life."+k] = "[0.05]"
			}
		}
	case "premium_stop_age":
		c.male, c.all, c.times, c.plus = 64, 60, 1.25, 4
	case "maturity_age":
		c.male, c.all, c.times, c.plus = 88, 64, 1.25, 4
	case "deficit_interest_rate":
		c.with = map[string]string{"indexed_universal_life.zero_av_charges": "deficit", "indexed_universal_life.charges.policy_fee_monthly": "900"}
	case "grace_period_months":
		c.male, c.all, c.times, c.plus = 2, 4, 1.5, 1
		c.with = map[string]string{"indexed_universal_life.charges.policy_fee_monthly": "900", "indexed_universal_life.secondary_guarantees": "null"}
	case "net_cash_value_trigger_from_policy_year":
		c.male, c.all, c.times, c.plus = 2, 8, 1.5, 4
		c.with = map[string]string{"indexed_universal_life.lapse_trigger": "net_cash_value", "indexed_universal_life.charges.policy_fee_monthly": "400", "indexed_universal_life.secondary_guarantees": "null"}
	}
	return c
}

// runLineOn runs one line of r on the assumptions file name: its output
// folder, with the run log's Section 6 lines (that test's only result)
// beside the outputs. raw is the projection file as it was.
func runLineOn(t *testing.T, v variant, r goldenRun, raw, line, name string) (string, error) {
	t.Helper()
	v.write(t, r.projection, raw)
	v.setLineKey(t, r.projection, line, "assumptions", name)
	var log bytes.Buffer
	dir, err := v.tryRun(t, r, func(o *runner.Options) { o.Lines, o.Sensitivities, o.Log = line, "", &log })
	if err != nil {
		return "", err
	}
	var section6 []string
	for _, line := range strings.Split(log.String(), "\n") {
		if strings.Contains(line, "Section 6") {
			section6 = append(section6, strings.ReplaceAll(line, name, ""))
		}
	}
	return dir, os.WriteFile(filepath.Join(dir, "section6.csv"), []byte("line\n"+strings.ReplaceAll(strings.Join(section6, "\n"), ",", ";")+"\n"), 0o644)
}

// nestKeys is dotted keys and their YAML values as one nested block.
func nestKeys(t *testing.T, keys map[string]string) string {
	t.Helper()
	m := map[string]any{}
	for k, text := range keys {
		var x any
		if err := yaml.Unmarshal([]byte(text), &x); err != nil {
			t.Fatal(err)
		}
		setDotted(m, k, x)
	}
	out, err := yaml.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// years is a charge held for 20 policy years (a schedule ends at 0).
func years(x float64) string {
	return "[" + strings.TrimSuffix(strings.Repeat(fmt.Sprint(x)+", ", 20), ", ") + "]"
}
