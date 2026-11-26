package runner

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// writeIULProjection writes a projection YAML with the IUL test lines:
// deductions pro rata and fixed first, holding the account value as the
// reserve.
func writeIULProjection(t *testing.T) string {
	t.Helper()
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	p := filepath.Join(dir, "projection.yaml")
	os.WriteFile(filepath.Join(dir, "reserves_av.yaml"), []byte("method: account_value\n"), 0o644)
	line := func(name, basis string) string {
		return "  - name: " + name + "\n    product: iul\n    inforce: " + filepath.Join(td, "modelpoints_iul.csv") +
			"\n    inforce_layout: " + filepath.Join(td, "inforce/actuarigo_iul.yaml") + "\n    assumptions: " + filepath.Join(td, basis) +
			"\n    reserves: reserves_av.yaml\n"
	}
	body := "valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\nlines_of_business:\n" +
		line("iul", "liability_assumptions_iul.yaml") + line("iul_fixed_first", "iul_fixed_first.yaml")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// The IUL lines run end to end with statements in every scenario, and
// their files have the UL, FIA (strategy) and secondary guarantee columns
// with no output code of their own.
func TestRunIULLines(t *testing.T) {
	out := t.TempDir()
	o := Options{Projection: writeIULProjection(t), Reserves: "none", Nonforfeiture: "none",
		Financials: "../../testdata/financials.yaml", Out: out, Detail: "SIX_M50_A", PolicySummary: true, Scenarios: "1-3"}
	if err := Check(o); err != nil {
		t.Fatal(err)
	}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	for _, sc := range []string{"scenario_1", "scenario_2", "scenario_3"} {
		dir := filepath.Join(out, sc, "iul")
		detail := readCSV(t, filepath.Join(dir, "SIX_M50_A_cashflows.csv"))
		for _, c := range []string{"coi_charges", "net_amount_at_risk", "corridor_binding", "maturities", "index_credits", "option_budget",
			"av_SP500_CAP", "av_FIXED", "index_credit_NDX_CAP", "shadow_nlg_value_eom", "reserve_eom"} {
			column(t, detail, c)
		}
		pol := readCSV(t, filepath.Join(dir, "policy_summary.csv"))
		column(t, pol, "pv_guarantee_cost")
		strat := column(t, pol, "strategies")
		six := false
		for _, r := range pol[1:] {
			six = six || strings.Count(r[strat], "|") == 5
		}
		if !six {
			t.Fatalf("%s: no 6-strategy cell in the policy summary", sc)
		}
		sum := readCSV(t, filepath.Join(dir, "aggregate_summary.csv"))
		if pv, _ := strconv.ParseFloat(sum[len(sum)-1][column(t, sum, "pv_option_budget")], 64); pv <= 0 {
			t.Fatalf("%s: pv_option_budget %v", sc, pv)
		}
		if _, err := os.Stat(filepath.Join(dir, "income_statement_annual.csv")); err != nil {
			t.Fatal(err)
		}
	}
	// The scenarios read different index paths, so the results differ.
	a := readCSV(t, filepath.Join(out, "scenario_1", "iul", "aggregate_summary.csv"))
	b := readCSV(t, filepath.Join(out, "scenario_3", "iul", "aggregate_summary.csv"))
	if col := column(t, a, "pv_option_budget"); a[len(a)-1][col] == b[len(b)-1][col] {
		t.Fatal("scenarios 1 and 3 give the same option budget")
	}
}

// An IUL line takes coinsurance and YRT, as UL does: YRT on the death
// benefit less the account value cedes its share of the net amount at risk
// the coinsurance leaves (applies_to_retained, which a YRT treaty beside
// coinsurance takes), coinsurance its share of the death benefits and of
// the reserve, and the line's ceded totals are its treaties'.
func TestRunIULReinsurance(t *testing.T) {
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	write("reserves_av.yaml", "method: account_value\n")
	write("treaties.yaml", "treaties:\n"+
		"  - {name: coins_40, form: coinsurance, quota_share: 0.40, allowance_pct_of_premium_by_policy_year: [0.80, 0.10]}\n"+
		"  - name: yrt_50\n    form: yrt\n    quota_share: 0.50\n    applies_to_retained: true\n    nar_basis: death_benefit_less_account_value\n"+
		"    rates: {table: "+filepath.Join(td, "yrt_rates_made_up.csv")+", scalar: 1.0}\n")
	proj := write("projection.yaml", "valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\nlines_of_business:\n"+
		"  - {name: iul_re, product: iul, inforce: "+filepath.Join(td, "modelpoints_iul.csv")+", inforce_layout: "+filepath.Join(td, "inforce/actuarigo_iul.yaml")+
		", assumptions: "+filepath.Join(td, "liability_assumptions_iul.yaml")+", reserves: reserves_av.yaml, reinsurance: treaties.yaml}\n")
	out := t.TempDir()
	o := Options{Projection: proj, Reserves: "none", Nonforfeiture: "none", Financials: "../../testdata/financials.yaml", Out: out,
		Detail: "SIX_M50_A,THREE_F40_B", PolicySummary: true}
	if err := Check(o); err != nil {
		t.Fatal(err)
	}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	near := func(a, b float64) bool { return mathAbs(a-b) <= 1e-6*max(1, mathAbs(b)) }
	for _, id := range []string{"SIX_M50_A", "THREE_F40_B"} {
		tb := readTable(t, filepath.Join(out, "iul_re", id+"_cashflows.csv"))
		yrt := 0.0
		for i, r := range tb.rows {
			if !near(tb.num(t, r, "coins_40_ceded_death_benefits"), 0.4*tb.num(t, r, "death_benefits")) ||
				!near(tb.num(t, r, "coins_40_ceded_reserve_eom"), 0.4*tb.num(t, r, "reserve_eom")) {
				t.Fatalf("%s month %d: coinsurance does not cede 40%% of death benefits and reserve", id, i+1)
			}
			// YRT cedes half the NAR the coinsurance leaves (applies_to_retained,
			// 1 − 0.4 of it): the death benefit per policy less the account
			// value per policy, both at the start of the month.
			n, db := tb.num(t, r, "inforce_bom"), tb.num(t, r, "death_benefit_per_policy_bom")
			want := 0.0
			if n > 0 {
				want = 0.5 * 0.6 * n * max(db-tb.num(t, r, "account_value_bom")/n, 0)
			}
			// to the files' rounding of the death benefit and account value
			if got := tb.num(t, r, "yrt_50_ceded_nar_bom"); mathAbs(got-want) > 1e-6*max(1, n*db) {
				t.Fatalf("%s month %d: YRT ceded NAR %v, want %v", id, i+1, got, want)
			}
			yrt += tb.num(t, r, "yrt_50_yrt_premiums")
		}
		if yrt <= 0 {
			t.Fatalf("%s: no YRT premiums", id)
		}
	}
	// The treaties add up to the line's ceded totals.
	re := readTable(t, filepath.Join(out, "iul_re", "reinsurance_cashflows.csv"))
	agg := readTable(t, filepath.Join(out, "iul_re", "aggregate_cashflows.csv"))
	ceded := map[string]float64{}
	for _, r := range re.rows {
		ceded[r[re.head["group"]]+"|"+r[re.head["month"]]] += re.num(t, r, "ceded_death_benefits")
	}
	for _, r := range agg.rows {
		if k := r[agg.head["group"]] + "|" + r[agg.head["month"]]; !near(ceded[k], agg.num(t, r, "ceded_death_benefits")) {
			t.Fatalf("%s: treaties cede %v, the line %v", k, ceded[k], agg.num(t, r, "ceded_death_benefits"))
		}
	}
}
