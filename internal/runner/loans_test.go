package runner

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// writeLoanProjection writes a projection YAML with the whole life and
// universal life loan test lines; wlBasis and wlInforce, when not "", replace
// the whole life line's basis and in-force file (with the standard layout).
func writeLoanProjection(t *testing.T, wlBasis, wlInforce string) string {
	t.Helper()
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	basis, inforce, layout := filepath.Join(td, "wl_loans.yaml"), filepath.Join(td, "modelpoints_wl_loans.csv"), filepath.Join(td, "inforce/actuarigo_loans.yaml")
	if wlBasis != "" {
		basis, inforce, layout = wlBasis, wlInforce, filepath.Join(td, "inforce/actuarigo_standard.yaml")
	}
	body := "valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\nlines_of_business:\n" +
		"  - {name: wl_loans, product: whole_life, inforce: " + inforce + ", inforce_layout: " + layout + ", assumptions: " + basis + "}\n"
	if wlBasis == "" {
		body += "  - {name: ul_loans, product: ul, inforce: " + filepath.Join(td, "modelpoints_ul_loans.csv") + ", inforce_layout: " +
			filepath.Join(td, "inforce/actuarigo_ul_loans.yaml") + ", assumptions: " + filepath.Join(td, "ul_loans.yaml") + ", reserve_method: account_value}\n"
	}
	p := filepath.Join(dir, "projection.yaml")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return withFixtureScenarios(t, p)
}

func runLoans(t *testing.T, projection, financials string) string {
	t.Helper()
	out := t.TempDir()
	o := Options{Projection: withReserveKeys(t, withFixtureScenarios(t, projection), "reserve_method: cash_value"), Nonforfeiture: "../../testdata/nonforfeiture/preneed_us_snfl.yaml",
		Financials: financials, Out: out, Detail: "all"}
	if err := Check(o); err != nil {
		t.Fatal(err)
	}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	return out
}

// The loan lines run end to end under both treatments: their files have the
// loan columns, the statements give the same surplus, and the asset
// treatment's loan interest is the interest accrued.
func TestRunLoanLines(t *testing.T) {
	p := writeLoanProjection(t, "", "")
	offset := runLoans(t, p, "../../testdata/financials.yaml")
	asset := runLoans(t, p, "../../testdata/financials_loans_asset.yaml")
	agg := readCSV(t, filepath.Join(offset, "aggregate_cashflows.csv"))
	for _, c := range []string{"new_loans", "loan_interest_accrued", "loan_balance_eom", "loan_netting", "overloan_lapses", "loan_paid_up_conversion"} {
		column(t, agg, c)
	}
	sum := readCSV(t, filepath.Join(offset, "aggregate_summary.csv"))
	for _, c := range []string{"pv_new_loans", "pv_loan_netting", "opening_loan_balance"} {
		column(t, sum, c)
	}
	num := func(s string) float64 { x, _ := strconv.ParseFloat(s, 64); return x }
	bo, ba := readCSV(t, filepath.Join(offset, "balance_sheet_monthly.csv")), readCSV(t, filepath.Join(asset, "balance_sheet_monthly.csv"))
	so, sa := column(t, bo, "capital_and_surplus"), column(t, ba, "capital_and_surplus")
	for i := 1; i < len(bo); i++ {
		if d := num(bo[i][so]) - num(ba[i][sa]); mathAbs(d) > 1e-4 {
			t.Fatalf("row %d: surplus %v (offset) vs %v (asset)", i, bo[i][so], ba[i][sa])
		}
	}
	is := readCSV(t, filepath.Join(asset, "income_statement_monthly.csv"))
	interest := column(t, is, "policy_loan_interest")
	accrued, group := column(t, agg, "loan_interest_accrued"), column(t, agg, "group")
	n := 0
	for i := 1; i < len(agg); i++ {
		if agg[i][group] == "ALL" {
			n++
			for _, r := range is[1:] {
				if r[0] == "ALL" && r[1] == agg[i][column(t, agg, "month")] && r[interest] != agg[i][accrued] {
					t.Fatalf("month %s: loan interest %s, accrued %s", r[1], r[interest], agg[i][accrued])
				}
			}
			if n > 24 {
				break
			}
		}
	}
	if _, err := os.Stat(filepath.Join(offset, "ul_loans", "UL_A_F60_SMOKER_cashflows.csv")); err != nil {
		t.Fatal(err)
	}
	d := readCSV(t, filepath.Join(offset, "ul_loans", "UL_A_F60_SMOKER_cashflows.csv"))
	for _, c := range []string{"loan_balance_bom", "collateral_value_eom", "collateral_interest", "loan_paid_up_conversion"} {
		column(t, d, c)
	}
}

// Identity 1: a basis with a policy_loans block but no utilization, on
// records with no balance, projects as one without: every column the two
// runs share is the same, byte for byte.
func TestRunLoansZeroIsNoLoans(t *testing.T) {
	td, _ := filepath.Abs("../../testdata")
	dir := t.TempDir()
	zero := filepath.Join(dir, "wl_zero.yaml")
	os.WriteFile(zero, []byte("extends: "+filepath.Join(td, "liability_assumptions_wl.yaml")+
		"\npolicy_loans: {utilization_by_policy_year: [0], charged_rate: 0.06}\n"), 0o644)
	wl := filepath.Join(td, "modelpoints_wl.csv")
	base := runLoans(t, writeLoanProjection(t, filepath.Join(td, "liability_assumptions_wl.yaml"), wl), "../../testdata/financials.yaml")
	loans := runLoans(t, writeLoanProjection(t, zero, wl), "../../testdata/financials.yaml")
	for _, f := range []string{"aggregate_cashflows.csv", "aggregate_summary.csv", "income_statement_monthly.csv", "balance_sheet_monthly.csv",
		filepath.Join("wl_loans", "WL20_M35_A_cashflows.csv")} {
		a, b := readCSV(t, filepath.Join(base, f)), readCSV(t, filepath.Join(loans, f))
		for _, h := range a[0] {
			if h == "basis_name" || h == "basis_sha256" || h == "basis_sources" || h == "projection_sha256" || h == "basis_format_version" {
				continue
			}
			i, j := slices.Index(a[0], h), slices.Index(b[0], h)
			for r := 1; r < len(a); r++ {
				if a[r][i] != b[r][j] {
					t.Fatalf("%s row %d %s: %s without loans, %s with", f, r, h, a[r][i], b[r][j])
				}
			}
		}
		if len(b[0]) <= len(a[0]) && !strings.Contains(f, "summary") {
			t.Errorf("%s: no loan columns", f)
		}
	}
}

// Loans with an asset portfolio are not yet supported.
func TestLoansRefuseAssetPortfolio(t *testing.T) {
	o := Options{Projection: withReserveKeys(t, withFixtureScenarios(t, extendAssetModel(t, writeLoanProjection(t, "", ""), "scaled")), "reserve_method: cash_value"), Strategy: "assets",
		Nonforfeiture: "../../testdata/nonforfeiture/preneed_us_snfl.yaml", Financials: "../../testdata/financials_assets.yaml", Out: t.TempDir()}
	err := Check(o)
	if err == nil {
		err = Run(context.Background(), o)
	}
	if err == nil || !strings.Contains(err.Error(), "policy loans are not yet supported with investment_income: asset_portfolio") {
		t.Fatalf("got %v", err)
	}
}

// Reinsurance cedes the gross benefits: the reinsurer is not party to the
// loan, so a coinsurance treaty's ceded death benefits and surrenders are
// its share of the gross columns, whatever the netting.
func TestLoansCedeGrossBenefits(t *testing.T) {
	td, _ := filepath.Abs("../../testdata")
	dir := t.TempDir()
	p := filepath.Join(dir, "projection.yaml")
	os.WriteFile(p, []byte("valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\nlines_of_business:\n"+
		"  - {name: wl_loans_re, product: whole_life, inforce: "+filepath.Join(td, "modelpoints_wl_loans.csv")+", inforce_layout: "+
		filepath.Join(td, "inforce/actuarigo_loans.yaml")+", assumptions: "+filepath.Join(td, "wl_loans.yaml")+", reinsurance: "+
		filepath.Join(td, "reinsurance_loans.yaml")+"}\n"), 0o644)
	out := runLoans(t, p, "../../testdata/financials.yaml")
	num := func(s string) float64 { x, _ := strconv.ParseFloat(s, 64); return x }
	agg := readCSV(t, filepath.Join(out, "wl_loans_re", "aggregate_cashflows.csv"))
	re := readCSV(t, filepath.Join(out, "wl_loans_re", "reinsurance_cashflows.csv"))
	ag, am, ad, as, an := column(t, agg, "group"), column(t, agg, "month"), column(t, agg, "death_benefits"), column(t, agg, "surrenders"), column(t, agg, "loan_netting")
	gross := map[string][2]float64{}
	netting := 0.0
	for _, r := range agg[1:] {
		if r[ag] == "ALL" {
			gross[r[am]] = [2]float64{num(r[ad]), num(r[as])}
			netting += num(r[an])
		}
	}
	tr, rg, rm, rd, rs := column(t, re, "treaty"), column(t, re, "group"), column(t, re, "month"), column(t, re, "ceded_death_benefits"), column(t, re, "ceded_surrenders")
	n := 0
	for _, r := range re[1:] {
		if r[tr] != "coins_40" || r[rg] != "ALL" {
			continue
		}
		g := gross[r[rm]]
		if mathAbs(num(r[rd])-0.4*g[0]) > 1e-4 || mathAbs(num(r[rs])-0.4*g[1]) > 1e-4 {
			t.Fatalf("month %s: ceded %s, %s; gross %v, %v", r[rm], r[rd], r[rs], g[0], g[1])
		}
		n++
	}
	if n == 0 || netting <= 0 {
		t.Fatalf("%d months compared, netting %v", n, netting)
	}
}
