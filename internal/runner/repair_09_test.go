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

// The opening values include collateral. Charges exhaust the earning portion
// in month one; an independent shadow guarantee keeps the policy alive.
func repairCollateralFixture(t *testing.T, values, loan, collateral, allocation string, futurePremium bool) (*preparedLine, shared) {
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
premium: {scale_by_policy_year: [0, 0, 1]}
expenses: {per_policy_annual: 0, pct_of_premium: 0, pct_of_av: 0, inflation: 0, acquisition: {per_policy: 0, per_1000_face: 0, pct_of_first_year_premium: 0}}
commissions: {upfront_pct_of_premium: 0, trail_pct_of_premium_by_policy_year: []}
mortality: {table: %s/USA_Mortality/2015_preneed_basic_alb.csv, scalar: 0}
lapse: {rates_by_policy_year: [0], when_guaranteed_zero_av_by_policy_year: [0], scalar_while_guaranteed: 1}
policy_loans: {type: standard, charged_rate: 0.03, credited_rate_on_collateral: 0.04, loan_basis: account_value, overloan_lapse: false, collateral_from: pro_rata}
indexed_universal_life:
  index_scenarios: %s/index_scenarios.yaml
  scenario: 1
  coi: {table: %s/ul_coi_select_ultimate.csv, scalar: 0}
  nar_discount_rate: 0
  nar_on: start_of_month
  charges: {premium_load_by_policy_year: [0], policy_fee_monthly: 1000, per_1000_face_monthly_by_policy_year: [], pct_of_av_annual: 0}
  surrender_charge_per_1000: {table: %s/ul_sc_per_1000.csv}
  partial_withdrawal_by_policy_year: []
  premium_persistency_by_policy_year: [1]
  premium_stop_age: 100
  corridor: gpt
  maturity_age: 121
  commissions_on_premium: {up_to_target_by_policy_year: [0], excess_by_policy_year: [0]}
  secondary_guarantees:
    - name: hold
      kind: shadow_account
      to_age: 100
      credited_rate_by_policy_year: [0]
      premium_load_by_policy_year: [0]
      policy_fee_monthly: 0
      per_1000_face_monthly_by_policy_year: []
      pct_of_av_annual: 0
      coi: {table: %s/ulsg_coi.csv, scalar: 0}
      catch_up: allowed
      loans: ignore
  strategies:
    - {name: INDEX, method: cap, term_months: 12, index: {scenario: SP500}, cap_by_policy_year: [0.08], option_budget_pct_by_policy_year: [0]}
    - {name: FIXED, method: fixed, declared_rate_by_policy_year: [0], floor: 0}
  charge_source: pro_rata
`, tables, td, td, td, td)
	bp := filepath.Join(dir, "basis.yaml")
	if err := os.WriteFile(bp, []byte(basis), 0644); err != nil {
		t.Fatal(err)
	}
	layout, err := os.ReadFile(filepath.Join(td, "inforce", "actuarigo_iul.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	layout = append(layout, []byte("\n  loan_balance: {column: loan_balance}\n  loan_collateral: {column: loan_collateral}\n")...)
	lp := filepath.Join(dir, "layout.yaml")
	if err := os.WriteFile(lp, layout, 0644); err != nil {
		t.Fatal(err)
	}
	names := "INDEX|FIXED"
	if !strings.Contains(values, "|") {
		names = "INDEX"
	}
	premium := "0"
	if futurePremium {
		premium = "50000"
	}
	// Both strategies are retained even when one or both have zero balances.
	csv := "id,plan_code,sex,issue_age,issue_date,face,policy_count,premium_mode,pay_years,modal_premium,account_value,db_option,target_premium,strategies,strategy_values,strategy_premium_allocation,sg_status,shadow_account_value,loan_balance,loan_collateral,uw_class,smoker,cohort,surrender_charge_face,strategy_current_rates,term_months_elapsed,sg_premiums_paid,sg_minimum_due,sg_specified_premium,premium_pattern\n" +
		fmt.Sprintf("collateral,IUL1,M,45,2025-01-01,100000,1,annual,50,%s,,A,0,%s,%s,%s,active,1000000,%s,%s,standard,nonsmoker,test,,,,,,,\n", premium, names, values, allocation, loan, collateral)
	ip := filepath.Join(dir, "inforce.csv")
	if err := os.WriteFile(ip, []byte(csv), 0644); err != nil {
		t.Fatal(err)
	}
	pp := filepath.Join(dir, "projection.yaml")
	proj := fmt.Sprintf("valuation_date: 2025-12-31\nhorizon_years: 4\ntime_step: monthly\ncash_flow_timing: 0.5\nlines_of_business:\n  - name: repair\n    product: iul\n    inforce: %s\n    inforce_layout: %s\n    assumptions: %s\n", ip, lp, bp)
	if err := os.WriteFile(pp, []byte(proj), 0644); err != nil {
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

func repair09Near(t *testing.T, name string, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > 1e-8+1e-10*math.Abs(want) {
		t.Errorf("%s: got %.12f want %.12f", name, got, want)
	}
}

func TestRepair09ZeroEarningCollateralRestart(t *testing.T) {
	for _, allocation := range []string{"", "0.25|0.75"} {
		t.Run("allocation="+allocation, func(t *testing.T) {
			pl, sh := repairCollateralFixture(t, "1400|500", "950", "950", allocation, true)
			steps := repairRestart(t, pl, sh)
			wantAllocation := .25
			if allocation == "" {
				wantAllocation = 1400.0 / 1900
			}
			repair09Near(t, "future premium INDEX", steps[0].Detail[0].Flows.FIA.Strategies[0].AV[12], 49000*wantAllocation)
			repair09Near(t, "future premium FIXED", steps[0].Detail[0].Flows.FIA.Strategies[1].AV[12], 49000*(1-wantAllocation))
			repair09Economics(t, steps, allocation)
			repair09Economics(t, repairRestart(t, pl, sh, 1, 2, 13), allocation)
			// Future positive premium makes the otherwise invisible allocation
			// economically observable after exhaustion, through separate strategies.
			if steps[0].Detail[0].Flows.Premiums[12] != 50000 {
				t.Fatal("fixture has no later positive premium")
			}
		})
	}
}

func TestRepair09CollateralControls(t *testing.T) {
	for _, tc := range []struct{ name, values, loan, collateral string }{
		{"no loan", "1400|500", "0", "0"},
		{"zero collateral", "100000|100000", "950", "0"},
		{"positive earning and collateral", "100000|100000", "950", "950"},
		{"loan equals available", "700|250", "950", "950"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pl, sh := repairCollateralFixture(t, tc.values, tc.loan, tc.collateral, "0.25|0.75", false)
			repairRestart(t, pl, sh, 1, 2)
		})
	}
	pl, sh := repairCollateralFixture(t, "700|250", "951", "950", "", false)
	src, f, err := pl.openInforce(sh)
	if err != nil {
		t.Fatal(err)
	}
	mp, err := src.Next()
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	_, err = pl.engine.Project(mp)
	if err == nil || !strings.Contains(err.Error(), "loan_balance") {
		t.Fatalf("truly overloaned input must remain invalid: %v", err)
	}
}

func repair09Economics(t *testing.T, steps []repairRestartStep, allocation string) {
	t.Helper()
	for _, step := range steps {
		cf := &step.Detail[0].Flows
		for j := 0; j < min(12-step.Months, len(cf.InForce)); j++ {
			month := step.Months + j
			// No premiums, mortality, lapses, new loans or repayments in these
			// months. Collateral and loan therefore follow distinct exact rates.
			beforeC := 950 * math.Pow(1.04, float64(month)/12)
			afterC := 950 * math.Pow(1.04, float64(month+1)/12)
			beforeL := 950 * math.Pow(1.03, float64(month)/12)
			afterL := 950 * math.Pow(1.03, float64(month+1)/12)
			repair09Near(t, "collateral", cf.Loans.CollateralValue[j], afterC)
			repair09Near(t, "collateral interest", cf.Loans.CollateralInterest[j], afterC-beforeC)
			repair09Near(t, "loan opening", cf.Loans.BalanceBOM[j], beforeL)
			repair09Near(t, "loan ending", cf.Loans.BalanceEOM[j], afterL)
			repair09Near(t, "loan accrued interest", cf.Loans.InterestAccrued[j], afterL-beforeL)
			repair09Near(t, "surviving policies", cf.InForce[j], 1)
			for _, strategy := range cf.FIA.Strategies {
				repair09Near(t, "zero earning "+strategy.Name, strategy.AV[j], 0)
			}
			if cf.SG.Holding[j] != "hold" || cf.SG.Guarantees[0].Pass[j] != 1 {
				t.Fatalf("month %d lost guarantee", month)
			}
			repair09Near(t, "shadow account", cf.SG.Guarantees[0].Shadow[j], 1000000)
		}
		if step.Months > 0 {
			mp := step.Records[0]
			repair09Near(t, "serialized loan", mp.Loans.Balance, 950*math.Pow(1.03, float64(step.Months)/12))
			if mp.Loans.Collateral == nil {
				t.Fatal("collateral omitted")
			}
			repair09Near(t, "serialized collateral", *mp.Loans.Collateral, 950*math.Pow(1.04, float64(step.Months)/12))
			if len(mp.FIA.PremiumAllocation) != 2 {
				t.Fatal("resolved premium allocation omitted")
			}
			want := .25
			if allocation == "" {
				want = 1400.0 / 1900
			}
			repair09Near(t, "resolved allocation INDEX", mp.FIA.PremiumAllocation[0], want)
		}
	}
}

func TestRepair09SingleStrategyCollateralRestart(t *testing.T) {
	pl, sh := repairCollateralFixture(t, "1900", "950", "950", "", false)
	steps := repairRestart(t, pl, sh, 1, 2)
	for _, step := range steps {
		for _, strategy := range step.Detail[0].Flows.FIA.Strategies {
			for j := 0; j < 12-step.Months; j++ {
				repair09Near(t, "single zero earning", strategy.AV[j], 0)
			}
		}
	}
}
