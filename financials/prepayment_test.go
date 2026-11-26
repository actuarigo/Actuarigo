package financials

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/scenarios"
)

// A mortgage portfolio's prepayment penalties (AM2a) are net investment
// income, so the statements' investment income carries them with no
// change here: a yield-maintenance loan prepaying from loan year 2 earns,
// in month 13, its penalty more than the same loan with none.
func TestMortgagePenaltyInStatements(t *testing.T) {
	rates, err := scenarios.LoadInterestRates("../testdata/assets/interest_scenarios_trading.yaml")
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
	head := "asset_id,coupon_type,par,book_value,market_value,coupon_rate,payment_frequency,origination_date,maturity_date,amortization_months,penalty_type\n"
	var lay string
	for _, f := range []string{"asset_id", "coupon_type", "par", "book_value", "market_value", "coupon_rate", "payment_frequency", "origination_date", "maturity_date", "amortization_months", "penalty_type"} {
		lay += "  " + f + ": {column: " + f + "}\n"
	}
	layout := write("loans_layout.yaml", "name: loans\nrecord: mortgage_holdings\nfile: {type: delimited, header: true}\nfields:\n"+lay)
	assume := write("a.yaml", "defaults: {method: haircut}\n")
	loanAssume := write("loans.yaml", "prepayment:\n  cpr: [0, 0.5]\n")
	build := func(penalty string) (*Statement, *assets.Result) {
		cfg, err := LoadConfig("../testdata/financials_assets.yaml")
		if err != nil {
			t.Fatal(err)
		}
		loans := write("loans_"+penalty+".csv", head+"M1,fixed,2000000,2000000,2000000,0.08,12,2026-01-31,2031-01-31,0,"+penalty+"\n")
		spec := assets.PoolSpec{Source: filepath.Join(dir, "projection.yaml"), ValuationDate: cfg.Assets.ValuationDate,
			Portfolios: []assets.PortfolioSpec{{Name: "loans", Assumptions: assume, Classes: []assets.ClassSpec{{Name: "loans", Holdings: assets.FileRef{File: loans, Layout: layout}, Assumptions: loanAssume}}}}}
		if cfg.Assets, err = assets.LoadPool(spec, assets.LoadOptions{InterestRates: &rates}); err != nil {
			t.Fatal(err)
		}
		a, starts := sample()
		a.OpeningReserve = 2.5e6
		for k := range a.Reserves {
			a.Reserves[k] = 2.5e6
		}
		s := mustBuild(t, projection.TotalGroup, a, starts, cfg, cfg.InitialSurplus)
		return s, s.Portfolio
	}
	ym, p := build("yield_maintenance")
	open, _ := build("none")
	pen := p.PrepaymentPenalties[12]
	if !(pen > 0) || p.PrepaymentPenalties[11] != 0 {
		t.Fatalf("penalties %v", p.PrepaymentPenalties[10:14])
	}
	for k := range ym.Len() {
		if ym.InvestmentIncome[k] != p.NetInvestmentIncome[k] {
			t.Fatalf("month %d: statement income %v, portfolio %v", k+1, ym.InvestmentIncome[k], p.NetInvestmentIncome[k])
		}
	}
	if d := ym.InvestmentIncome[12] - open.InvestmentIncome[12]; !near(d, pen, 1e-9) {
		t.Fatalf("month 13: income moved %v, penalty %v", d, pen)
	}
	for k := range 12 {
		if ym.InvestmentIncome[k] != open.InvestmentIncome[k] {
			t.Fatalf("month %d moved before any prepayment", k+1)
		}
	}
}
