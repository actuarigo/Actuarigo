package stress

import (
	"math"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/scenarios"
)

// loadAssets writes an asset portfolio (the test portfolio's settings: a
// portfolio of one class on holdings, read through Actuarigo's own columns,
// held to maturity) and an interest rate scenario file whose layout has the
// rates block given, and loads it on those scenarios.
func loadAssets(t *testing.T, holdings, rates, ratesBlock string) (*assets.Config, error) {
	t.Helper()
	dir := t.TempDir()
	write(t, filepath.Join(dir, "asset_inforce.csv"), holdings)
	write(t, filepath.Join(dir, "rates.csv"), rates)
	write(t, filepath.Join(dir, "rates.yaml"), "name: t\nfile:\n  path: rates.csv\nscenario: {column: scenario}\ntime: {column: time}\ntenors:\n  - {tenor: 3m, column: 3m}\n  - {tenor: 5y, column: 5y}\n  - {tenor: 30y, column: 30y}\n"+ratesBlock)
	write(t, filepath.Join(dir, "portfolio.yaml"), "format_version: 3\ndefaults: {method: haircut}\n")
	write(t, filepath.Join(dir, "class.yaml"), "format_version: 3\ninvestment_expense: 0.0010\ndefaults: {rate: 0.0020}\n")
	r, err := scenarios.LoadInterestRates(filepath.Join(dir, "rates.yaml"))
	if err != nil {
		return nil, err
	}
	val, _ := time.Parse(time.DateOnly, "2026-01-31")
	return assets.LoadPool(assets.PoolSpec{Source: filepath.Join(dir, "projection.yaml"), ValuationDate: val,
		Portfolios: []assets.PortfolioSpec{{Name: "asset_inforce", Assumptions: filepath.Join(dir, "portfolio.yaml"),
			Classes: []assets.ClassSpec{{Name: "asset_inforce", Holdings: assets.FileRef{File: filepath.Join(dir, "asset_inforce.csv"), Layout: assets.BuiltinLegacyHoldings},
				Assumptions: filepath.Join(dir, "class.yaml")}}}}}, assets.LoadOptions{InterestRates: &r})
}

const holdingsHead = "asset_id,coupon_type,par,book_value,market_value,coupon_rate,frequency,maturity_date,index,spread\n"

// W3: the bond solvers never return a spread or yield the price cannot
// reproduce: on rates near -100% and extreme market values, a calibration
// either errors naming the bond or gives finite numbers.
func TestW3BondSolverNaN(t *testing.T) {
	for _, r := range []string{"-0.6", "-0.99", "-0.999999"} {
		for _, mv := range []string{"1", "1000", "999999999"} {
			for _, c := range []string{"0", "0.05"} {
				cfg, err := loadAssets(t, holdingsHead+"Z1,fixed,1000000,1000000,"+mv+","+c+",2,2125-08-31,,\n",
					"scenario,time,3m,5y,30y\n1,0,"+r+","+r+","+r+"\n", "")
				if err != nil {
					if !strings.Contains(err.Error(), "Z1") {
						t.Errorf("rate %s, market value %s: error %v does not name the bond", r, mv, err)
					}
					continue
				}
				b := cfg.Bonds[0]
				if s, y := b.MarketSpread(), b.BookYield(); math.IsNaN(s) || math.IsInf(s, 0) || math.IsNaN(y) || math.IsInf(y, 0) {
					t.Errorf("rate %s, market value %s, coupon %s: spread %v, book yield %v", r, mv, c, s, y)
				}
			}
		}
	}
}

// W4: a par curve whose long end implies a discount factor ≤ 0 is an error
// naming the month, not a NaN spot rate.
func TestW4CurveBootstrap(t *testing.T) {
	_, err := loadAssets(t, holdingsHead+"B1,fixed,1000000,980000,990000,0.05,2,2031-08-31,,\n",
		"scenario,time,3m,5y,30y\n1,0,0.01,0.05,0.60\n", "rates: {type: par, compounding: annual}\n")
	if err == nil || !strings.Contains(err.Error(), "the par curve implies a discount factor ≤ 0 at month") {
		t.Errorf("error %v, want the par curve's discount factor named", err)
	}
}

// E10: a post-level term jump table of one point gives its rate, whatever the
// ratio, NaN included.
func TestE10OnePointJumpTable(t *testing.T) {
	tbl := assumptions.JumpTable{{Ratio: 1.5, Rate: 0.3}}
	for _, ratio := range []float64{0, 1.5, 9, math.NaN()} {
		if got := tbl.At(ratio); got != 0.3 {
			t.Errorf("At(%v) = %v, want 0.3", ratio, got)
		}
	}
}
