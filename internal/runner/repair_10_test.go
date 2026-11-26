package runner

import (
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func repairISWLFixture(t *testing.T, guaranteed, account, premium, increase string) (*preparedLine, shared) {
	t.Helper()
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	tables, err := filepath.Abs("../../tables")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	basis := fmt.Sprintf(`discount_rate: 0.04
expenses: {per_policy_annual: 0, pct_of_premium: 0, pct_of_av: 0, inflation: 0, acquisition: {per_policy: 0, per_1000_face: 0, pct_of_first_year_premium: 0}}
commissions: {upfront_pct_of_premium: 0, trail_pct_of_premium_by_policy_year: []}
mortality: {table: %s/USA_Mortality/2015_preneed_basic_alb.csv, scalar: 0}
lapse: {rates_by_policy_year: [0]}
interest_sensitive_whole_life:
  accumulation_rate: {guarantee_months: 12, stub: {rate: 0.04}, issue: {rate: 0.04}, renewal: {rate: 0.04}, floor: 0.015}
  guaranteed_rate: 0.015
  coi: {table: %s/ul_coi_select_ultimate.csv, scalar: 1}
  premium_load_by_policy_year: [0.05]
  policy_fee_monthly: 3
  pct_of_fund_annual: 0.001
  increase: %s
  conversion: annual
  pua_purchase_rate: {table: %s/par/pua_purchase_rate.csv}
  pua_cash_value_rate: {table: %s/par/pua_cash_value_rate.csv}
  death_benefit_fund_factor: 1
  surrender_charge_by_policy_year: []
`, tables, td, increase, td, td)
	bp := filepath.Join(dir, "basis.yaml")
	if err := os.WriteFile(bp, []byte(basis), 0o644); err != nil {
		t.Fatal(err)
	}
	csv := "id,plan_code,sex,issue_age,issue_date,face,policy_count,premium_mode,pay_years,modal_premium,account_value,guaranteed_fund,increased_face,credited_rate,db_option,cohort\n" +
		fmt.Sprintf("signed,ISWL1,M,45,2025-01-01,100000,1,monthly,20,%s,%s,%s,0,0.04,A,test\n", premium, account, guaranteed)
	ip := filepath.Join(dir, "inforce.csv")
	if err := os.WriteFile(ip, []byte(csv), 0o644); err != nil {
		t.Fatal(err)
	}
	proj := fmt.Sprintf("valuation_date: 2025-12-31\nhorizon_years: 4\ntime_step: monthly\ncash_flow_timing: 0.5\nlines_of_business:\n  - name: repair\n    product: iswl\n    inforce: %s\n    inforce_layout: %s/inforce/actuarigo_iswl.yaml\n    assumptions: %s\n", ip, td, bp)
	pp := filepath.Join(dir, "projection.yaml")
	if err := os.WriteFile(pp, []byte(proj), 0o644); err != nil {
		t.Fatal(err)
	}
	sh, lines, err := load(Options{Projection: pp, Reserves: "none", Nonforfeiture: "none", Financials: "none", Workers: 1, Batch: 100, Log: io.Discard}, newRunInputs())
	if err != nil {
		t.Fatal(err)
	}
	pl, err := prepareLine(lines[0], sh)
	if err != nil {
		t.Fatal(err)
	}
	return pl, sh
}

func TestRepair10SignedFundRestart(t *testing.T) {
	for _, increase := range []string{"credited_to_fund", "paid_up_additions"} {
		for _, opening := range []string{"-80.90005720567683", "0", "100"} {
			t.Run(increase+"/"+opening, func(t *testing.T) {
				pl, sh := repairISWLFixture(t, opening, "10000", "1000", increase)
				steps := repairRestart(t, pl, sh, 1, 12, 24)
				first := steps[0].Records[0].ISWL.GuaranteedFund
				if first == nil {
					t.Fatal("opening notional fund missing")
				}
				if strings.HasPrefix(opening, "-") && *first != -80.90005720567683 {
					t.Fatalf("signed opening %.17g", *first)
				}
				if strings.HasPrefix(opening, "-") && steps[0].Detail[0].Flows.ISWL.GuaranteedFund[0] <= 0 {
					t.Fatal("fixture did not recover through zero")
				}
				if increase == "paid_up_additions" && steps[0].Detail[0].Flows.Par.PUAPurchased[11] <= 0 {
					t.Fatal("negative-opening continuation never purchases increased face")
				}
			})
		}
	}
}

func TestRepair10NegativeFundSuccessiveRolls(t *testing.T) {
	pl, sh := repairISWLFixture(t, "0", "10000", "0", "credited_to_fund")
	steps := repairRestart(t, pl, sh, 1, 12, 24)
	for _, s := range steps[1:] {
		for _, mp := range s.Records {
			if g := mp.ISWL.GuaranteedFund; g == nil || !(*g < 0) {
				t.Fatalf("roll %d did not carry a signed negative fund: %v", s.Months, g)
			}
			if mp.AccountValue.Value <= 0 {
				t.Fatalf("roll %d lost real funds", s.Months)
			}
		}
	}
}

func TestRepair10InputDomain(t *testing.T) {
	for _, tc := range []struct{ g, av string }{{"NaN", "10000"}, {"+Inf", "10000"}, {"-Inf", "10000"}, {"0", "-1"}} {
		pl, sh := repairISWLFixture(t, tc.g, tc.av, "1000", "paid_up_additions")
		src, f, err := pl.openInforce(sh)
		if err != nil {
			t.Fatal(err)
		}
		_, err = src.Next()
		f.Close()
		field := "guaranteed_fund"
		if tc.av == "-1" {
			field = "account_value"
		}
		if err == nil || !strings.Contains(err.Error(), field) {
			t.Errorf("guaranteed %s real %s: invalid row accepted or unexpected error %v", tc.g, tc.av, err)
		}
	}
	// The direct API must retain finite validation after relaxing its sign.
	for _, g := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		pl, sh := repairISWLFixture(t, "0", "10000", "1000", "paid_up_additions")
		src, f, err := pl.openInforce(sh)
		if err != nil {
			t.Fatal(err)
		}
		mp, err := src.Next()
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
		mp.ISWL.GuaranteedFund = &g
		if _, err := pl.engine.Project(mp); err == nil {
			t.Errorf("direct API accepted guaranteed_fund %v", g)
		}
	}
}
