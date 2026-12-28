package assumptions

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fdaWithMinimum is the FDA test fixture with its minimum_cash_value block
// replaced by block (indented under contract:), written to a temp folder
// with the fixture's relative paths made absolute.
func fdaWithMinimum(t *testing.T, block string) string {
	t.Helper()
	raw, err := os.ReadFile("../testdata/liability_assumptions_fda.yaml")
	if err != nil {
		t.Fatal(err)
	}
	td, _ := filepath.Abs("../testdata")
	s := string(raw)
	s = strings.ReplaceAll(s, "../tables/", filepath.Join(filepath.Dir(td), "tables")+"/")
	s = strings.Replace(s, "interest_scenarios: interest_scenarios.yaml", "interest_scenarios: "+filepath.Join(td, "interest_scenarios.yaml"), 1)
	old := "    minimum_cash_value:                              # standard nonforfeiture law minimum\n      premium_pct: 0.875\n      rate: 0.01\n      annual_fee: 0.00\n"
	if !strings.Contains(s, old) {
		t.Fatal("the fixture's minimum_cash_value block moved")
	}
	s = strings.Replace(s, old, block, 1)
	p := filepath.Join(t.TempDir(), "fda.yaml")
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// The Model 805 keys load; a plain decimal rate stays allowed.
func TestLoadModel805Minimum(t *testing.T) {
	p := fdaWithMinimum(t, `    minimum_cash_value:
      premium_pct: 0.875
      rate: {model805: {cmt: {series: cmt.csv, months_before_issue: 3}, floor: 0.0015, indexed_extra_reduction: 0.01}}
      annual_fee: 50
      fee_timing: start_of_year
      premium_tax_pct: 0.01
      redetermination: {every_years: 5, cmt_series: cmt.csv}
      present_value_test: {maturity_years: 10}
      maturity_income: {mortality: `+strings.TrimSuffix(mustAbs(t, "../tables/USA_Mortality/2012_iam_period_anb.csv"), string(filepath.Separator))+`, rate: 0.015}
`)
	b, err := loadFixture(t, p)
	if err != nil {
		t.Fatal(err)
	}
	m := b.AccountValue.MinimumCashValue
	r := m.Model805
	if r == nil || r.CMT != nil || filepath.Base(r.CMTSeries) != "cmt.csv" || !filepath.IsAbs(r.CMTSeries) || r.MonthsBeforeIssue != 3 ||
		r.Floor != 0.0015 || r.IndexedExtra != 0.01 || r.Redetermination == nil || flatOf(r.Redetermination.EveryYears) != 5 || r.Resolved() {
		t.Errorf("model805 %+v", r)
	}
	if m.FeeTiming != FeeStartOfYear || flatOf(m.PremiumTaxPct) != 0.01 || m.PresentValueTest == nil || flatOf(m.PresentValueTest.MaxRateOverContract) != 0.01 ||
		m.MaturityIncome == nil || m.MaturityIncome.Mortality == nil || flatOf(m.AnnualFee) != 50 {
		t.Errorf("minimum %+v", m)
	}
	if len(b.Model805Rates()) != 1 {
		t.Errorf("Model805Rates: %d", len(b.Model805Rates()))
	}

	b, err = loadFixture(t, fdaWithMinimum(t, "    minimum_cash_value: {premium_pct: 0.875, rate: 0.02, annual_fee: 0}\n"))
	if err != nil || flatOf(b.AccountValue.MinimumCashValue.Rate) != 0.02 || b.AccountValue.MinimumCashValue.Model805 != nil ||
		b.AccountValue.MinimumCashValue.FeeTiming != "" {
		t.Errorf("a plain rate: %v %+v", err, b.AccountValue.MinimumCashValue)
	}
}

// model805 without floor is an error naming the key (the floor has no
// default), and the other refusals name theirs.
func TestLoadModel805Refusals(t *testing.T) {
	const mcv = "    minimum_cash_value:\n      premium_pct: 0.875\n"
	for _, tc := range []struct{ body, want string }{
		{mcv + "      rate: {model805: {cmt: 0.04, floor: 0.00155}}\n", "not a whole number of basis points"},
		{mcv + "      rate: {model805: {cmt: 0.04, floor: 0.0015, cap: 0.03}}\n", "cap"},
		{mcv + "      rate: 0.02\n      fee_timing: yearly\n", "fee_timing"},
		{mcv + "      rate: 0.02\n      redetermination: {every_years: 5, cmt_series: c.csv}\n", "needs rate: {model805"},
		{mcv + "      rate: 0.02\n      present_value_test: {maturity_years: 0, max_rate_over_contract: 0.01}\n", "present_value_test.maturity_years = 0 must be at least 1"},
		{"    minimum_cash_value:\n      rate: {model805: {cmt: 0.04, floor: 0.0015}}\n", "need premium_pct above 0"},
		{mcv + "      rate: 0.02\n      present_value_test: {maturity_years: 10, max_rate_over_contract: 0.015}\n", "present_value_test.max_rate_over_contract = 0.015 is above 0.01"},
		{mcv + "      rate: 0.02\n      present_value_test: {maturity_years: 10, max_rate_over_contract: -0.01}\n", "present_value_test.max_rate_over_contract"},
	} {
		_, err := LoadBasis(fdaWithMinimum(t, tc.body))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%q: error %v, want one naming %q", tc.body, err, tc.want)
		}
	}
}

// The Section 6 test on a flexible premium FDA is refused, naming the key:
// its maturity value is a single premium's.
func TestLoadModel805FlexibleRefused(t *testing.T) {
	raw, err := os.ReadFile("../testdata/liability_assumptions_fda_flex.yaml")
	if err != nil {
		t.Fatal(err)
	}
	td, _ := filepath.Abs("../testdata")
	s := strings.ReplaceAll(string(raw), "../tables/", filepath.Join(filepath.Dir(td), "tables")+"/")
	s = strings.Replace(s, "interest_scenarios: interest_scenarios.yaml", "interest_scenarios: "+filepath.Join(td, "interest_scenarios.yaml"), 1)
	old := "      premium_pct: 0.875\n      rate: 0.01\n"
	if !strings.Contains(s, old) {
		t.Fatal("the flexible fixture's minimum rate moved")
	}
	s = strings.Replace(s, old, old+"      present_value_test: {maturity_years: 10}\n", 1)
	p := filepath.Join(t.TempDir(), "flex.yaml")
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := loadFixture(t, p); err == nil || !strings.Contains(err.Error(), "account_value.contract.minimum_cash_value.present_value_test: the Section 6 test is for a single premium contract") {
		t.Errorf("present_value_test on a flexible premium FDA: %v", err)
	}
	// 0.01 is allowed, and is the default.
	if b, err := loadFixture(t, fdaWithMinimum(t, "    minimum_cash_value:\n      premium_pct: 0.875\n      rate: 0.02\n      present_value_test: {maturity_years: 10, max_rate_over_contract: 0.01}\n")); err != nil ||
		flatOf(b.AccountValue.MinimumCashValue.PresentValueTest.MaxRateOverContract) != 0.01 {
		t.Errorf("max_rate_over_contract 0.01: %v", err)
	}
}

// A base's CMT series path is rewritten through extends (assumptions.PathKeys),
// so a child in another folder reads the base's series, and the series is
// among the basis' input files.
func TestModel805SeriesThroughExtends(t *testing.T) {
	base := fdaWithMinimum(t, "    minimum_cash_value:\n      premium_pct: 0.875\n      rate: {model805: {cmt: {series: cmt.csv}, floor: 0.0015}}\n"+
		"      redetermination: {every_years: 5, cmt_series: red.csv}\n")
	dir := filepath.Dir(base)
	for _, f := range []string{"cmt.csv", "red.csv"} {
		if err := os.WriteFile(filepath.Join(dir, f), []byte("year,cmt_5y\n2025,0.04\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	child := filepath.Join(t.TempDir(), "child", "fda.yaml")
	if err := os.MkdirAll(filepath.Dir(child), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(child, []byte("extends: "+base+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	b, err := loadFixture(t, child)
	if err != nil {
		t.Fatal(err)
	}
	r := b.AccountValue.MinimumCashValue.Model805
	if want := filepath.Join(dir, "cmt.csv"); r.CMTSeries != want {
		t.Errorf("issue series %s, want the base's %s", r.CMTSeries, want)
	}
	if want := filepath.Join(dir, "red.csv"); r.Redetermination.CMTSeries != want {
		t.Errorf("redetermination series %s, want %s", r.Redetermination.CMTSeries, want)
	}
	listed := map[string]bool{}
	for _, f := range b.InputFiles {
		listed[f.Path] = true
	}
	for _, f := range []string{"cmt.csv", "red.csv"} {
		if !listed[filepath.Join(dir, f)] {
			t.Errorf("%s is not among the input files %v", f, b.InputFiles)
		}
	}
}

// The Section 6 test with no maturity given (left out, ~, or a rule with
// no value) loads as the deemed maturity, 0 on the policy's terms.
func TestLoadPresentValueTestBlankMaturity(t *testing.T) {
	const mcv = "    minimum_cash_value:\n      premium_pct: 0.875\n      rate: 0.02\n      present_value_test: "
	for body, female := range map[string]int{
		"{max_rate_over_contract: 0.008}":                                                    0,
		"{maturity_years: ~, max_rate_over_contract: 0.008}":                                 0,
		"{maturity_years: [{sex: M, value: ~}, {value: 12}], max_rate_over_contract: 0.008}": 12,
	} {
		b, err := loadFixture(t, fdaWithMinimum(t, mcv+body+"\n"))
		if err != nil {
			t.Errorf("%s: %v", body, err)
			continue
		}
		for sex, want := range map[Sex]int{Male: 0, Female: female} {
			pb, err := b.For(Policy{Sex: sex, IssueAge: 60, PlanCode: "SPDA5"})
			if err != nil {
				t.Fatalf("%s: %v", body, err)
			}
			if v := pb.AccountValue.Terms.MinimumCashValue.PresentValueTest; v == nil || v.MaturityYears != want || v.MaxRateOverContract != 0.008 {
				t.Errorf("%s: sex %v: %+v, want %d years at 0.008", body, sex, v, want)
			}
		}
	}
}
