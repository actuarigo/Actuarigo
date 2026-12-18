package runner

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/financials"
	"github.com/actuarigo/actuarigo/projection"
)

// A portfolio whose external cash flows map the principal split, recovery
// and balances gets prepayment and recovery columns in asset_cashflows.csv,
// external_reconciliation.csv, and the run log's line for an asset more
// than 0.1% apart; without them, neither.
func TestAssetOutputsSplitAndReconciliation(t *testing.T) {
	n := 2
	f := func(v ...float64) []float64 { return v }
	r := &assets.Result{Par: f(100, 0), BookValue: f(99, 0), AccruedInterest: f(0, 0), MarketValue: f(98, 0), Cash: f(1, 101),
		Coupons: f(1, 1), Principal: f(0, 90), Prepayment: f(0, 30), Recovery: f(0, 10), InterestIncome: f(1, 1), Amortization: make([]float64, n),
		InvestmentExpenses: make([]float64, n), DefaultLosses: make([]float64, n), CashInterest: make([]float64, n), BorrowingCost: make([]float64, n),
		NetInvestmentIncome: f(1, 1), LiabilityCashFlow: make([]float64, n), Purchases: make([]float64, n), SalesProceeds: make([]float64, n),
		RealizedGains: make([]float64, n), RecognizedGains: make([]float64, n), TransactionCosts: make([]float64, n),
		Reconciliation: []assets.ReconciliationRow{{AssetID: "X1", Scenario: 1, Month: 1, File: [3]float64{100, 0, 97}, Engine: [3]float64{100, 99, 98},
			Given: [3]bool{true, false, true}, OpeningPar: 100}, {AssetID: "X1", Scenario: 1, Month: 2, File: [3]float64{1}, Given: [3]bool{true}, OpeningPar: 100}}}
	st := &financials.Statement{Group: projection.TotalGroup, Portfolio: r,
		PeriodStart: []time.Time{time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)}}
	cfg := &financials.Config{Assets: &assets.Config{Pool: &assets.PoolInfo{}}} // a pool, as every run's assets are
	dir := t.TempDir()
	var log bytes.Buffer
	if err := writeAssetOutputs(dir, []*financials.Statement{st}, cfg, &log); err != nil {
		t.Fatal(err)
	}
	read := func(name string) string {
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	lines := strings.Split(read("asset_cashflows.csv"), "\n")
	if !strings.HasPrefix(lines[0], "month,as_of,par_eom,book_value_eom,accrued_eom,market_value_eom,cash_eom,coupons,principal,prepayment,recovery,default_losses,") ||
		!strings.HasPrefix(lines[3], "2,2026-03-31,0.000000,0.000000,0.000000,0.000000,101.000000,1.000000,90.000000,30.000000,10.000000,0.000000,") ||
		strings.Count(lines[1], ",") != strings.Count(lines[0], ",") {
		t.Fatalf("asset_cashflows.csv:\n%s", strings.Join(lines[:4], "\n"))
	}
	want := "asset_id,scenario,month,as_of,par_file,par_engine,par_difference,par_relative_difference,book_value_file,book_value_engine,book_value_difference,book_value_relative_difference,market_value_file,market_value_engine,market_value_difference,market_value_relative_difference\n" +
		"X1,1,1,2026-02-28,100.000000,100.000000,0.000000,0.0000000000,,,,,97.000000,98.000000,1.000000,0.0103092784\n" +
		"X1,1,2,2026-03-31,1.000000,0.000000,-1.000000,-1.0000000000,,,,,,,,\n"
	if got := read("external_reconciliation.csv"); got != want {
		t.Fatalf("external_reconciliation.csv:\n%s\nwant\n%s", got, want)
	}
	if got := log.String(); strings.Count(got, "\n") != 1 || !strings.Contains(got, "warning     assets: external asset X1: the engine's balances differ from its cash flow file's, par by up to 100% (month 2)") {
		t.Fatalf("log %q", got)
	}

	r.Prepayment, r.Recovery, r.Reconciliation = nil, nil, nil
	dir = t.TempDir()
	log.Reset()
	if err := writeAssetOutputs(dir, []*financials.Statement{st}, cfg, &log); err != nil {
		t.Fatal(err)
	}
	if head := strings.SplitN(read("asset_cashflows.csv"), "\n", 2)[0]; strings.Contains(head, "prepayment") || strings.Contains(head, "recovery") || log.Len() != 0 {
		t.Fatalf("head %s, log %q", head, log.String())
	}
	if _, err := os.Stat(filepath.Join(dir, "external_reconciliation.csv")); err == nil {
		t.Fatal("external_reconciliation.csv without balances")
	}
}
