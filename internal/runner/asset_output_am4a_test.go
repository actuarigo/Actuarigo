package runner

import (
	"context"
	"encoding/csv"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assets"
)

// readCSVFile reads a CSV output: its header and rows as maps.
func readCSVFile(t *testing.T, path string) ([]string, []map[string]string) {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	recs, err := csv.NewReader(f).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	var rows []map[string]string
	for _, r := range recs[1:] {
		m := map[string]string{}
		for i, h := range recs[0] {
			m[h] = r[i]
		}
		rows = append(rows, m)
	}
	return recs[0], rows
}

// TestAssetOutputsPrincipalSplit (AM4a): the scheduled model of AM2d's
// check (sinkers, par calls, level-payment mortgages) writes the principal
// split in asset_cashflows.csv, scheduled_principal + called_principal =
// principal each month (no prepayment in it), and the trace columns in
// asset_holdings_eoy.csv.
func TestAssetOutputsPrincipalSplit(t *testing.T) {
	td, err := filepath.Abs(filepath.Join("..", "..", "testdata"))
	if err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	// AM2d's model, frozen in am2d/ (AM4d since added prepaying and
	// extending loans to the shared files).
	am2d := filepath.Join(td, "assets_scheduled", "am2d")
	o := Options{Projection: filepath.Join(am2d, "projection.yaml"), Reserves: filepath.Join(td, "reserves", "reserves.yaml"),
		Nonforfeiture: "none", Financials: filepath.Join(am2d, "financials.yaml"), Portfolios: "scheduled", Strategy: "none",
		Out: out, Workers: 1, Log: io.Discard}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob(filepath.Join(out, "*", "asset_cashflows.csv"))
	if err != nil || len(files) != 3 {
		t.Fatalf("asset_cashflows.csv files %v (%v)", files, err)
	}
	called := 0.0
	for _, file := range files {
		head, rows := readCSVFile(t, file)
		i := slices.Index(head, "principal")
		if want := []string{"principal", "scheduled_principal", "called_principal", "call_gains", "default_losses"}; !slices.Equal(head[i:i+5], want) {
			t.Fatalf("%s: columns %v, want %v", file, head[i:i+5], want)
		}
		for _, k := range []string{"prepayment", "prepayment_penalties", "extended_principal", "extended_balance_eom"} {
			if slices.Contains(head, k) {
				t.Errorf("%s has %s", file, k)
			}
		}
		for _, r := range rows {
			num := func(k string) float64 {
				v, err := strconv.ParseFloat(r[k], 64)
				if err != nil {
					t.Fatalf("%s month %s %s: %v", file, r["month"], k, err)
				}
				return v
			}
			if d := num("scheduled_principal") + num("called_principal") - num("principal"); math.Abs(d) > 2e-6 {
				t.Errorf("%s month %s: scheduled + called − principal = %v", file, r["month"], d)
			}
			called += num("called_principal")
		}
		head, hold := readCSVFile(t, filepath.Join(filepath.Dir(file), "asset_holdings_eoy.csv"))
		j := slices.Index(head, "record")
		if want := []string{"record", "shape", "rating_scale", "structure", "collateral", "property_type", "ltv", "dscr", "final_principal_date", "wal_years", "extended", "callable", "portfolio"}; j < 0 || !slices.Equal(head[j:], want) {
			t.Fatalf("holdings columns %v", head)
		}
		seen := map[string]bool{}
		for _, h := range hold {
			if h["month"] != "0" {
				continue
			}
			got := h["record"] + " " + h["shape"] + " " + h["rating_scale"] + " " + h["callable"]
			want := map[string]string{"S1": "bonds schedule letters 0", "C2": "bonds schedule letters 1", "B1": "bonds bullet letters 0",
				"M1": "mortgages level_payment cm 0", "C1": "bonds bullet letters 1"}[h["asset_id"]]
			if want != "" && got != want {
				t.Errorf("%s %s: %q, want %q", file, h["asset_id"], got, want)
			}
			if h["asset_id"] == "M1" && (h["property_type"] != "office" || h["ltv"] == "" || h["final_principal_date"] != "2036-01-31" || h["wal_years"] == "") {
				t.Errorf("M1: %v", h)
			}
			seen[h["asset_id"]] = true
		}
		if !seen["S1"] || !seen["M1"] || !seen["C1"] {
			t.Errorf("%s: holdings at month 0 %v", file, seen)
		}
	}
	if !(called > 0) {
		t.Error("no principal called in any scenario")
	}
}

// The split's other columns, in order, and the month-0 row's extended
// balance (a balance: the par already in extension at the valuation date).
func TestAssetCashflowsSplitColumns(t *testing.T) {
	f := func(xs ...float64) []float64 { return xs }
	r := &assets.Result{Par: f(10), BookValue: f(10), AccruedInterest: f(0), MarketValue: f(10), Cash: f(5), Coupons: f(1), Principal: f(9),
		Prepayment: f(2), CalledPrincipal: f(3), CallGains: f(0.5), PrepaymentPenalties: f(0.25), ExtendedPrincipal: f(4), ExtendedBalance: f(6),
		InterestIncome: f(1), Amortization: f(0), InvestmentExpenses: f(0), DefaultLosses: f(0), CashInterest: f(0), BorrowingCost: f(0),
		NetInvestmentIncome: f(1), LiabilityCashFlow: f(0), Purchases: f(0), SalesProceeds: f(0), RealisedGains: f(0.5), RecognisedGains: f(0.5),
		TransactionCosts: f(0), OpeningExtendedBalance: 7, OpeningPar: 20, OpeningBookValue: 20, OpeningMarketValue: 20, LoanPrepayment: true}
	dir := t.TempDir()
	if err := writeAssetFiles(dir, []time.Time{time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)}, r, assetShape{}, io.Discard); err != nil {
		t.Fatal(err)
	}
	head, rows := readCSVFile(t, filepath.Join(dir, "asset_cashflows.csv"))
	i := slices.Index(head, "principal")
	want := []string{"principal", "scheduled_principal", "prepayment", "called_principal", "prepayment_penalties", "call_gains", "extended_principal", "extended_balance_eom", "default_losses"}
	if !slices.Equal(head[i:i+len(want)], want) {
		t.Fatalf("columns %v", head)
	}
	if rows[0]["extended_balance_eom"] != "7.000000" || rows[0]["extended_principal"] != "0.000000" || rows[0]["unrealised_gains"] != "0.000000" {
		t.Errorf("month 0: %v", rows[0])
	}
	if m := rows[1]; m["scheduled_principal"] != "4.000000" || m["extended_balance_eom"] != "6.000000" || m["prepayment_penalties"] != "0.250000" {
		t.Errorf("month 1: %v", m)
	}
}
