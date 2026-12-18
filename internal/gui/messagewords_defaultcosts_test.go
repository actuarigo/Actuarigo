package gui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assets"
)

// TestDefaultCostMessagesPlain: the default cost tables' load error for an
// annualized table by WAL (EB1b), through the one translator, names no
// engine key: its key is the field's label, its table a file name.
func TestDefaultCostMessagesPlain(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("holdings.csv", "asset_id,coupon_type,par,book_value,market_value,coupon_rate,frequency,maturity_date,index,spread,rating,default_rate\nB1,fixed,1000,1000,1000,0.05,1,2036-12-31,,,BBB,\n")
	write("wal.csv", "rating,wal_at_valuation,rate\nBBB,0,0.001\n")
	// The holdings' pool, on a par write-off; the cost tables are an asset
	// overlay's, the one file that reads them.
	write("portfolio.yaml", "ratings: {scheme: letters}\ndefaults: {method: par_decrement}\n")
	write("class.yaml", "investment_expense: 0\ndefaults: {rate: 0}\n")
	pool, err := assets.LoadPool(assets.PoolSpec{Source: filepath.Join(dir, "projection.yaml"), ValuationDate: time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC),
		Portfolios: []assets.PortfolioSpec{{Name: "holdings", Assumptions: filepath.Join(dir, "portfolio.yaml"),
			Classes: []assets.ClassSpec{{Name: "holdings", Holdings: assets.FileRef{File: filepath.Join(dir, "holdings.csv"), Layout: assets.BuiltinLegacyHoldings},
				Assumptions: filepath.Join(dir, "class.yaml")}}}}}, assets.LoadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"expected_loss", "downgrade"} {
		write("costs.asset.yaml", "format_version: 1\nasset_overlay: costs\nreplace:\n  defaults: {method: nominal_by_year, "+k+"_table: wal.csv, "+k+"_annualized: true}\n")
		o, err := assets.LoadOverlay(filepath.Join(dir, "costs.asset.yaml"))
		if err == nil {
			_, err = o.Apply(pool)
		}
		if err == nil {
			t.Fatalf("%s: an annualized table by WAL loaded", k)
		}
		text := uiMessage(err).Text
		t.Logf("%s: %s", k, text)
		for _, key := range []string{"defaults.", "_table", "_annualized", dir} {
			if strings.Contains(text, key) {
				t.Errorf("%s: %q names %q", k, text, key)
			}
		}
		if !strings.Contains(text, "table is annualized") || !strings.Contains(text, "wal.csv") {
			t.Errorf("%s: %q, want the field's label and the file name", k, text)
		}
	}
}
