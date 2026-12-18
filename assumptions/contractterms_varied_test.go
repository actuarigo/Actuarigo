package assumptions

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// flatOf is a number assumption's one value for every policy; NaN when it
// varies.
func flatOf(v Varying[float64]) float64 {
	if xs := v.Values(); v.IsFlat() && len(xs) == 1 {
		return xs[0]
	}
	return math.NaN()
}

// The deferred annuity contract's numbers (policy fee, annuitization rate,
// the minimum cash value's, the annuity purchase rate) vary by policy like
// any number: by a rule, or read from an in-force attribute, each policy
// resolving its own (PolicyAccountValue.Terms); whole-number years refuse
// a fraction, and a record's value fails the key's check.
func TestFDAContractTermsVaryByPolicy(t *testing.T) {
	iam, _ := filepath.Abs("../tables/USA_Mortality/2012_iam_period_anb.csv")
	p := fdaWithMinimum(t, `    minimum_cash_value:
      premium_pct: {from_inforce: mcv_pct, default: 0.875}
      rate:
        - {sex: F, value: 0.02}
        - {value: 0.01}
      annual_fee: {from_inforce: mcv_fee, default: 30}
      premium_tax_pct: {from_inforce: tax, default: 0}
      present_value_test: {maturity_years: {from_inforce: mat, default: 10}, max_rate_over_contract: {from_inforce: margin, default: 0.01}}
      maturity_income: {mortality: `+iam+`, rate: {from_inforce: mi_rate, default: 0.015}, maturity_years: {from_inforce: mi_years, default: 0}}
    annuitization_purchase: {mortality: `+iam+`, rate: {from_inforce: ap_rate, default: 0.015}}
`)
	raw, _ := os.ReadFile(p)
	s := strings.Replace(string(raw), "    policy_fee: 0.00\n", "    policy_fee:\n      - {plan: SPDA5, value: 25}\n      - {value: 0}\n    annuitization_rate: {from_inforce: ann, default: 0.01}\n", 1)
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
	b, err := loadFixture(t, p)
	if err != nil {
		t.Fatal(err)
	}
	male := Policy{Sex: Male, IssueAge: 60, PlanCode: "SPDA5", Attrs: map[string]string{"mcv_pct": "0.9", "ann": "0.02", "mat": "8", "mi_years": "12", "ap_rate": "0.02"}}
	pb, err := b.For(male)
	if err != nil {
		t.Fatal(err)
	}
	c := pb.AccountValue.Terms
	m := c.MinimumCashValue
	if c.PolicyFee != 25 || c.AnnuitizationRate != 0.02 || m.PremiumPct != 0.9 || m.Rate != 0.01 || m.AnnualFee != 30 || m.PremiumTaxPct != 0 ||
		m.PresentValueTest == nil || m.PresentValueTest.MaturityYears != 8 || m.PresentValueTest.MaxRateOverContract != 0.01 ||
		m.MaturityIncome == nil || m.MaturityIncome.MaturityYears != 12 || m.MaturityIncome.Rate != 0.015 || m.MaturityIncome.Mortality == nil ||
		pb.AccountValue.Terms.AnnuitizationPurchase == nil || pb.AccountValue.Terms.AnnuitizationPurchase.Rate != 0.02 || pb.AccountValue.Terms.AnnuitizationPurchase.Mortality == nil {
		t.Fatalf("male SPDA5: %+v, purchase %+v", c, pb.AccountValue.Terms.AnnuitizationPurchase)
	}
	female := Policy{Sex: Female, IssueAge: 60, PlanCode: "SPDA7", Attrs: map[string]string{"mcv_fee": "10"}}
	if pb, err = b.For(female); err != nil {
		t.Fatal(err)
	}
	c = pb.AccountValue.Terms
	if c.PolicyFee != 0 || c.AnnuitizationRate != 0.01 || c.MinimumCashValue.PremiumPct != 0.875 || c.MinimumCashValue.Rate != 0.02 || c.MinimumCashValue.AnnualFee != 10 ||
		c.MinimumCashValue.PresentValueTest.MaturityYears != 10 || pb.AccountValue.Terms.AnnuitizationPurchase.Rate != 0.015 {
		t.Fatalf("female SPDA7: %+v", c)
	}
	// A record's value fails the key's check, naming it.
	for _, tc := range []struct{ attr, value, want string }{
		{"mcv_pct", "1.5", "account_value.contract.minimum_cash_value.premium_pct"},
		{"mcv_pct", "0", "need premium_pct above 0"},
		{"mcv_fee", "-1", "account_value.contract.minimum_cash_value.annual_fee"},
		{"ann", "2", "account_value.contract.annuitization_rate"},
		{"mat", "7.5", "present_value_test.maturity_years = 7.5 must be a whole number"},
		{"mat", "0", "present_value_test.maturity_years = 0 must be at least 1"},
		{"margin", "0.02", "max_rate_over_contract = 0.02 is above 0.01"},
		{"mi_years", "-1", "maturity_income.maturity_years = -1 must be at least 0"},
		{"ap_rate", "-1", "account_value.contract.annuitization_purchase.rate"},
	} {
		p := Policy{Sex: Male, IssueAge: 60, PlanCode: "SPDA5", Attrs: map[string]string{tc.attr: tc.value}}
		if _, err := b.For(p); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s = %s: error %v, want one naming %q", tc.attr, tc.value, err, tc.want)
		}
	}
	// In the file, a fraction of a year is refused, and a negative fee.
	for _, tc := range []struct{ body, want string }{
		{"    minimum_cash_value:\n      premium_pct: 0.875\n      rate: {model805: {cmt: 0.04, floor: 0.0015}}\n      redetermination: {every_years: 2.5, cmt_series: c.csv}\n",
			"redetermination.every_years = 2.5 must be a whole number"},
		{"    minimum_cash_value:\n      premium_pct: 0.875\n      rate: 0.02\n      present_value_test: {maturity_years: [{sex: M, value: 10}, {value: 0.5}]}\n",
			"present_value_test.maturity_years = 0.5 must be a whole number"},
		{"    minimum_cash_value:\n      premium_pct: 0.875\n      rate: [{sex: M, value: 0.02}, {value: -2}]\n", "account_value.contract.minimum_cash_value.rate"},
	} {
		if _, err := loadFixture(t, fdaWithMinimum(t, tc.body)); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%q: error %v, want one naming %q", tc.body, err, tc.want)
		}
	}
}

// An FIA's rider fee and contract numbers vary by policy; a plain number
// loads for every policy as before.
func TestFIAContractTermsVaryByPolicy(t *testing.T) {
	raw, err := os.ReadFile("../testdata/liability_assumptions_fia.yaml")
	if err != nil {
		t.Fatal(err)
	}
	td, _ := filepath.Abs("../testdata")
	tables, _ := filepath.Abs("../tables")
	text := strings.NewReplacer("../tables/", tables+"/", "interest_scenarios_3.yaml", filepath.Join(td, "interest_scenarios_3.yaml"),
		"index_scenarios.yaml", filepath.Join(td, "index_scenarios.yaml"),
		"  rider_fee_pct_of_av: 0.0\n", "  rider_fee_pct_of_av: {from_inforce: rider, default: 0.0025}\n",
		"    policy_fee: 0.0\n", "    policy_fee: [{sex: F, value: 40}, {value: 30}]\n",
		"    minimum_cash_value: {premium_pct: 0.875, rate: 0.01, annual_fee: 0.0}\n", "    minimum_cash_value: {premium_pct: 0.875, rate: {from_inforce: mcv_rate, default: 0.01}, annual_fee: 0.0}\n").Replace(string(raw))
	path := filepath.Join(t.TempDir(), "fia.yaml")
	os.WriteFile(path, []byte(text), 0o644)
	b, err := loadFixture(t, path)
	if err != nil {
		t.Fatal(err)
	}
	pb, err := b.For(Policy{Sex: Female, IssueAge: 60, PlanCode: "FIA7", Attrs: map[string]string{"rider": "0.005", "mcv_rate": "0.02"}})
	if err != nil {
		t.Fatal(err)
	}
	f := pb.FixedIndexedAnnuity
	if f.RiderFee != 0.005 || f.Terms.PolicyFee != 40 || f.Terms.MinimumCashValue.Rate != 0.02 || f.Terms.AnnuitizationRate != 0.005 {
		t.Fatalf("female: rider fee %v, terms %+v", f.RiderFee, f.Terms)
	}
	if pb, err = b.For(Policy{Sex: Male, IssueAge: 60, PlanCode: "FIA7"}); err != nil || pb.FixedIndexedAnnuity.RiderFee != 0.0025 || pb.FixedIndexedAnnuity.Terms.PolicyFee != 30 {
		t.Fatalf("male: %v %+v", err, pb.FixedIndexedAnnuity)
	}
	if _, err := b.For(Policy{Sex: Male, IssueAge: 60, PlanCode: "FIA7", Attrs: map[string]string{"rider": "1.5"}}); err == nil || !strings.Contains(err.Error(), "fixed_indexed_annuity.rider_fee_pct_of_av") {
		t.Errorf("a rider fee of 1.5: %v", err)
	}
}
