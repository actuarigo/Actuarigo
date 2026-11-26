package runner

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"testing"
)

// SPEC_28's benchmark, a hand figure, not the engine's: T10_M55_A (60
// policies, 640 annual, 10-pay) issued 2017-01-15, effective 2017-01-01
// (SPEC_39), paid its last premium on 2026-01-01, before the 2026-01-31
// valuation date, so on the term fixture basis at 4% its PV of premiums is
// 0 and its opening pv_cash_flows reserve, over the 11 months of cover left,
// is 27,663.50 (30,042.30 over 12 months before the snap: the same hand
// calculation, deaths at τ, the expense inflated by 1.02^(t/12) from the
// start). A payout annuity issued in the valuation month before the
// valuation date (ISS_0102, effective 2026-01-01) projects no premium, as
// one issued the month before (ISS_1231, effective 2025-12-01) does not:
// their months agree up to ISS_1231's first anniversary (projection month
// 11), where ISS_0102 is a month behind.
func TestPremiumsPaidBenchmark(t *testing.T) {
	td, _ := filepath.Abs("../../testdata")
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	term := write("term.csv", "id,plan_code,sex,issue_age,issue_date,face,face_growth,policy_count,premium_mode,pay_years,modal_premium,rop,rop_years,rop_interest,graded,graded_pcts,coverage_years,coverage_to_age,uw_class,smoker,cohort\n"+
		"T10_M55_A,T10,M,55,2017-01-15,100000,0.00,60,annual,10,640.00,N,,,N,,10,,standard,nonsmoker,test\n")
	spia := write("spia.csv", "id,plan_code,sex,issue_age,issue_date,policy_count,single_premium,annuity_form,annuity_payment,annuity_frequency,certain_years,temporary_years,cohort,joint_sex,joint_issue_age,survivor_pct,reduce_on,annuitant_status,payment_timing,first_payment_date,cola_rate,cola_type,refund_type,deferral_death_benefit,rop_interest,payments_to_date,payment_basis\n"+
		"ISS_0102,SPIA_L,F,70,2026-01-02,1,150000.00,life,1000.00,monthly,,,test,,,,,,immediate,,,,,,,,\n"+
		"ISS_1231,SPIA_L,F,70,2025-12-31,1,150000.00,life,1000.00,monthly,,,test,,,,,,immediate,,,,,,,,\n")
	proj := write("projection.yaml", "valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\ncash_flow_timing: 0.5\nlines_of_business:\n"+
		"  - {name: term, product: term, inforce: "+term+", inforce_layout: "+filepath.Join(td, "inforce/actuarigo_standard.yaml")+", assumptions: "+basisAt(t, filepath.Join(td, "liability_assumptions_term.yaml"), 0.04)+"}\n"+
		"  - {name: spia, product: spia, inforce: "+spia+", inforce_layout: "+filepath.Join(td, "inforce/actuarigo_spia.yaml")+", assumptions: "+filepath.Join(td, "liability_assumptions_spia.yaml")+"}\n")
	out := filepath.Join(dir, "out")
	o := Options{Projection: proj, Reserves: filepath.Join(td, "reserves/reserves.yaml"), Nonforfeiture: "none", Financials: "none", Out: out, Detail: "all", PolicySummary: true}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	summary := func(line string) map[string]map[string]float64 {
		rows := readCSV(t, filepath.Join(out, line, "policy_summary.csv"))
		got := map[string]map[string]float64{}
		for _, r := range rows[1:] {
			got[r[0]] = map[string]float64{}
			for _, c := range []string{"pv_premiums", "opening_reserve"} {
				got[r[0]][c] = fnum(t, r[colOf(t, rows[0], c)])
			}
		}
		return got
	}
	tm := summary("term")["T10_M55_A"]
	if tm["pv_premiums"] != 0 || math.Abs(tm["opening_reserve"]-27663.50) >= 0.005 {
		t.Errorf("T10_M55_A: PV premiums %v, opening reserve %.2f; want 0 and 27,663.50", tm["pv_premiums"], tm["opening_reserve"])
	}
	for id, s := range summary("spia") {
		if s["pv_premiums"] != 0 {
			t.Errorf("%s: PV premiums %v, want 0", id, s["pv_premiums"])
		}
	}
	a, b := readCSV(t, filepath.Join(out, "spia", "ISS_0102_cashflows.csv")), readCSV(t, filepath.Join(out, "spia", "ISS_1231_cashflows.csv"))
	for _, c := range []string{"inforce_bom", "deaths", "annuity_payments", "premiums", "expenses", "net_cash_flow"} {
		ia, ib := colOf(t, a[0], c), colOf(t, b[0], c)
		for m := 1; m <= 10; m++ { // rows 1..10: projection months 1 to 10
			if a[m][ia] != b[m][ib] {
				t.Errorf("month %d %s: ISS_0102 %s, ISS_1231 %s", m, c, a[m][ia], b[m][ib])
			}
		}
	}
}
