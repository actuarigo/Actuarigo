package period

import (
	"context"
	"math"
	"path/filepath"
	"strings"
	"testing"
)

// An EBS close whose asset rules also trade at the valuation date
// (first_trade: valuation) completes, with and without opening cash and
// with and without a cash floor, and its best-estimate liability is near
// the default first trade's: the valuation date's trades move a small part
// of the portfolio one month earlier.
func TestEBSFirstTradeAtValuation(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	const id = "ebs/bel_sba/block=deal_7"
	bel := func(t *testing.T, first, floor, cash string) float64 {
		t.Helper()
		model, setup, dir := ebsFixture(t)
		edit := func(file, old, next string) {
			t.Helper()
			raw := readText(t, file)
			if strings.Count(raw, old) != 1 {
				t.Fatalf("%s: %q is not there once", file, old)
			}
			write(t, file, strings.Replace(raw, old, next, 1))
		}
		rules := filepath.Join(dir, "reporting/sba_asset_rules.yaml")
		edit(rules, "min_trade: 0.000001}", "min_trade: 0.000001, first_trade: "+first+"}")
		edit(rules, "minimum_pct: 0.01", "minimum_pct: "+floor)
		if cash != "" {
			edit(filepath.Join(dir, "segments.yaml"), "portfolios: [fw_7]}", "portfolios: [fw_7], opening_cash: "+cash+"}")
		}
		p, err := open(t, setup, model).New(model, "2026-01-31", "")
		if err != nil {
			t.Fatal(err)
		}
		run, err := p.Run(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if len(run.Open) > 0 || len(run.Failed) > 0 {
			line, _, _ := strings.Cut(strings.Join(append(run.Open, run.Failed...), "; "), "\n")
			t.Fatalf("%d open, %d failed: %s", len(run.Open), len(run.Failed), line)
		}
		if s := reportResult(t, run.Report, id).Solve; s == nil || !s.Settled || s.Tolerance != 1000 {
			t.Fatalf("the solve: %+v", s)
		}
		return scalar(t, p.Dir, id)
	}
	for _, tc := range []struct{ name, floor, cash string }{
		{"a cash floor, no opening cash", "0.01", ""},
		{"a cash floor and opening cash", "0.01", "3000000"},
		{"opening cash, no cash floor", "0", "3000000"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			at := bel(t, "valuation", tc.floor, tc.cash)
			def := bel(t, "month_1", tc.floor, tc.cash)
			t.Logf("BEL %.2f, default first trade %.2f", at, def)
			if at == def || math.Abs(at/def-1) > 0.001 {
				t.Errorf("BEL %.2f, want near and not equal to the default first trade's %.2f", at, def)
			}
		})
	}
}
