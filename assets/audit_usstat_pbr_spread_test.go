//go:build audit

package assets

import (
	"math"
	"os"
	"path/filepath"
	"testing"
)

func TestAuditVM20PBRAlternativeOwnWALGrid(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "spreads.csv")
	const spreads = "rating,wal_at_valuation,spread\nPBR3,2,0.006\nPBR3,9,0.0068\nPBR3,10,0.0075\nPBR6,2,0.010\nPBR6,10,0.012\nPBR9,2,0.015\nPBR9,10,0.018\n"
	if err := os.WriteFile(p, []byte(spreads), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, _, _ := altPool(t, RatingsNAIC, "")
	company, err := LoadOverlay(writeOverlay(t, dir, "replace:\n  spreads: {method: vm20, table: spreads.csv}\n"))
	if err != nil {
		t.Fatal(err)
	}
	mix, err := LoadOverlay("../regimes/us_stat/vm20/alternative.yaml")
	if err != nil {
		t.Fatal(err)
	}
	alternate, err := company.WithReinvestmentOf(mix)
	if err != nil {
		t.Fatal(err)
	}
	altCfg, err := alternate.Apply(cfg)
	if err != nil {
		t.Fatal(err)
	}
	// The 25% five-year and 75% ten-year allocations in altPool give a
	// weighted term of 8.75 years, rounded to 9 in the alternative's
	// half-year coupon periods. Its PBR 3 template must take the exact
	// 9-year PBR 3 row (0.68%), not the nearest other rating's WAL (10).
	if len(altCfg.Templates) != 2 || altCfg.Templates[1].Rating != "PBR3" || altCfg.Templates[1].TermYears != 9 {
		t.Fatalf("expected a 9-year PBR3 alternative template, got %+v", altCfg.Templates)
	}
	tp := altCfg.Templates[1]
	if got := tp.spread(altCfg.Spreads, 1); got != 0.0068 {
		t.Errorf("9-year PBR 3 spread = %v, want exact 9-year PBR 3 row 0.0068", got)
	}
	b := tp.Bond(1, flatCurve{r: 0.04}, altCfg.Spreads)
	// On a flat 4% Treasury curve plus the 0.68% spread, the par
	// semiannual coupon as an annual nominal rate is 2*(sqrt(1.0468)-1).
	want := 2 * (math.Sqrt(1.0468) - 1)
	if math.Abs(b.CouponRate-want) > 1e-12 {
		t.Errorf("PBR3 coupon rate = %.12f; want %.12f", b.CouponRate, want)
	}
}
