package aoc

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestExpectedRollsPortfoliosWithSharedLayout(t *testing.T) {
	f, model, dir := productOracleInputs(t)
	proj := ebsRead(t, model.Projection)
	write(t, model.Projection, strings.Replace(proj, "asset_strategies:", "  - {name: second_pool, assumptions: assets/assumptions.yaml, classes: [{name: second_pool, file: assets/second_pool.csv, layout: assets/layout.yaml}]}\nasset_strategies:", 1))
	path := filepath.Join(dir, "segments.yaml")
	write(t, path, strings.Replace(ebsRead(t, path), "portfolios: [fw_7]", "portfolios: [fw_7, second_pool]", 1))
	write(t, filepath.Join(dir, "assets/second_pool.csv"), "asset_id,coupon_type,par,book_value,market_value,coupon_rate,frequency,maturity_date,index,spread,rating,default_rate,sba_category\nother,fixed,100,100,100,0,1,2030-01-31,,,A,0,\n")
	p := runExpectedSegmentClose(t, f, model, dir)
	got := expectedHoldings(t, f, p)
	if !strings.Contains(got["holdings.csv"], "sba_category\n") || !strings.Contains(got["second_pool.csv"], "\nother,") {
		t.Fatalf("shared original layout did not preserve each portfolio's rows: %v", got)
	}
}
