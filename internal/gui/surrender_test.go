package gui

import (
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// surrenderValues are What a surrender pays as the page holds them, for the
// contract block c.
func surrenderValues(c string, mva bool) map[string]any {
	v := map[string]any{
		c + "surrender_charge_by_policy_year":   rules([]any{0.07, 0.06, 0.05, 0.04, 0.03, 0.02, 0.01}),
		c + "free_withdrawal":                   rules(0.1),
		c + "free_withdrawal_on_full_surrender": true,
		c + "minimum_cash_value.premium_pct":    rules(0.875),
		c + "minimum_cash_value.rate":           rules(0.01),
		c + "minimum_cash_value.annual_fee":     rules(0.0),
	}
	if mva {
		v[c+"market_value_adjustment"] = rules(map[string]any{"formula": "linear", "limit_to_surrender_charge": true, "period_months": 60.0, "renews": true,
			"market_rate": map[string]any{"tenor": "5y", "scalar": 1.0, "spread": 0.005}, "floor": -0.1, "cap": 0.1})
	}
	return v
}

// The block's read-back is built through the contract loader: the spec's
// sentence and any MVA terms; a loader error
// comes back on its inner key; the minimum cash value's own sentence.
func TestDescribeSurrender(t *testing.T) {
	key := fdaContract + "surrender_charge_by_policy_year"
	d, err := describeValue(describeRequest{Product: "fda", Key: key, Value: surrenderValues(fdaContract, true)})
	if err != nil {
		t.Fatal(err)
	}
	want := "A surrender pays the account value less a charge of 7% in year 1 down to 1% in year 7, then none, with 10% of the account value free of the charge, " +
		"adjusted by the MVA, and never less than 87.5% of premiums, less withdrawals, growing at 1% per year. " +
		"The MVA is linear, over the guarantee period of 5 years, against the 5y scenario rate plus 0.5%, between −10% and 10%, never more than the year's surrender charge; a new period starts after each."
	if len(d.Errors) > 0 || d.Text != want {
		t.Errorf("FDA:\n got %q %v\nwant %q", d.Text, d.Errors, want)
	}

	fia := surrenderValues(fiaContract, false)
	fia[fiaContract+"free_withdrawal_on_full_surrender"] = false
	fia[fiaContract+"surrender_charge_by_policy_year"] = rules([]any{0.05, 0.05, 0.05})
	fia[fiaContract+"minimum_cash_value.premium_pct"] = rules(0.0)
	d, err = describeValue(describeRequest{Product: "fia", Key: fiaContract + "surrender_charge_by_policy_year", Value: fia})
	if err != nil {
		t.Fatal(err)
	}
	want = "A surrender pays the account value less a charge of 5% in policy years 1 to 3, then none, charged on the whole account value (10% of it is free of the charge as a withdrawal only)."
	if len(d.Errors) > 0 || d.Text != want {
		t.Errorf("FIA:\n got %q %v\nwant %q", d.Text, d.Errors, want)
	}

	bad := surrenderValues(fdaContract, false)
	bad[fdaContract+"free_withdrawal"] = rules(1.5)
	d, _ = describeValue(describeRequest{Product: "fda", Key: key, Value: bad})
	if d.Text != "" || len(d.Errors) != 1 || d.Errors[0].Key != fdaContract+"free_withdrawal" {
		t.Errorf("a free amount above 1: %+v", d)
	}

	d, _ = describeValue(describeRequest{Product: "fda", Key: fdaContract + "minimum_cash_value.premium_pct", Value: rules(0.9)})
	if !strings.HasPrefix(d.Text, "A surrender pays never less than 90% of premiums") {
		t.Errorf("the minimum cash value alone: %+v", d)
	}

	// Varied by policy, a number reads back as varying.
	varied := surrenderValues(fdaContract, false)
	varied[fdaContract+"minimum_cash_value.rate"] = []any{map[string]any{"when": map[string]any{"sex": "male"}, "value": 0.01}, map[string]any{"when": map[string]any{}, "value": 0.02}}
	varied[fdaContract+"minimum_cash_value.annual_fee"] = []any{map[string]any{"when": map[string]any{}, "raw": map[string]any{"from_inforce": "mcv_fee", "default": 30.0}}}
	d, _ = describeValue(describeRequest{Product: "fda", Key: key, Value: varied})
	if len(d.Errors) > 0 || !strings.Contains(d.Text, "never less than 87.5% of premiums, less withdrawals, growing at a rate that varies by policy per year, less a fee that varies by policy") {
		t.Errorf("varied minimum: %+v", d)
	}
}

// ReadContractTerms reads an FDA's and an FIA's contract block without a scenario file.
func TestReadContractTerms(t *testing.T) {
	raw := "surrender_charge_by_policy_year: [0.05]\nmarket_value_adjustment: {period_months: 60, market_rate: {tenor: 5y}}\n"
	c, err := assumptions.ReadContractTerms([]byte(raw), "account_value")
	if err != nil || len(c.MVA.Values()) != 1 || c.MVA.Values()[0].PeriodMonths != 60 {
		t.Errorf("FDA: %v %+v", err, c)
	}
	c, err = assumptions.ReadContractTerms([]byte(raw), "fixed_indexed_annuity")
	if err != nil || len(c.MVA.Values()) != 1 || c.MVA.Values()[0].PeriodMonths != 60 {
		t.Errorf("FIA: %v %+v", err, c)
	}
}

// Product features' rows on an FDA (UI02_3e): each row's summary is its
// own feature's words only, given the whole page's values: the surrender
// charge with the free amount, the MVA's formula and market rate, the
// minimum cash value's sentence; the MVA's none while off.
func TestDeferredFeatureSummaries(t *testing.T) {
	vals := surrenderValues(fdaContract, true)
	for sub, want := range map[string]string{
		"surrender":          "A surrender pays the account value less a charge of 7% in year 1 down to 1% in year 7, then none, with 10% of the account value free of the charge",
		"mva":                "Linear, against the 5y scenario rate plus 0.5%",
		"minimum_cash_value": "Never less than 87.5% of premiums, less withdrawals, growing at 1% per year",
	} {
		d := describers[featureSummaryKey(fdaContract, sub)].Block(describeRequest{Product: "fda", Value: vals})
		if len(d.Errors) > 0 || d.Text != want {
			t.Errorf("%s:\n got %q %v\nwant %q", sub, d.Text, d.Errors, want)
		}
	}
	if d := describers[featureSummaryKey(fdaContract, "mva")].Block(describeRequest{Product: "fda", Value: surrenderValues(fdaContract, false)}); d.Text != "" {
		t.Errorf("the MVA off: %q", d.Text)
	}
	indexed := describers[featureSummaryKey(fiaContract, "mva")]
	if d := indexed.Block(describeRequest{Product: "fia", Value: surrenderValues(fiaContract, true)}); d.Text != "Linear, against the 5y scenario rate plus 0.5%" || len(d.Errors) > 0 {
		t.Errorf("the FIA’s MVA summary: %q %v", d.Text, d.Errors)
	}
}
