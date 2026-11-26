package gui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assets"
)

// TestDefaultCostMessagesPlain: the default cost tables' load error for an
// annualised table by WAL (EB1b), through the one translator, names no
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
	for _, k := range []string{"expected_loss", "downgrade"} {
		write("assets.yaml", "inforce: holdings.csv\nvaluation_date: \"2026-12-31\"\ninvestment_expense: 0\nratings: {scheme: letters}\nstrategy: none\n"+
			"defaults: {method: nominal_by_year, "+k+"_table: wal.csv, "+k+"_annualised: true}\n")
		_, err := assets.LoadConfig(filepath.Join(dir, "assets.yaml"))
		if err == nil {
			t.Fatalf("%s: an annualised table by WAL loaded", k)
		}
		text := uiMessage(err).Text
		t.Logf("%s: %s", k, text)
		for _, key := range []string{"defaults.", "_table", "_annualised", dir} {
			if strings.Contains(text, key) {
				t.Errorf("%s: %q names %q", k, text, key)
			}
		}
		if !strings.Contains(text, "table is annualised") || !strings.Contains(text, "wal.csv") {
			t.Errorf("%s: %q, want the field's label and the file name", k, text)
		}
	}
}
