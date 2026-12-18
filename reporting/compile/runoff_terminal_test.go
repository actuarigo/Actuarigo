package compile

import (
	"math"
	"reflect"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
)

// The run-off driver from a settled solve: a positive residual at the last
// liability month is never drawn and is taken out (withoutUndrawnSurplus).
// A terminal deficit is kept only when the funded solve certifies it.
func TestActualRunOffCertificationFeedsCapital(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "holdings.csv", "asset_id,source,coupon_type,par,book_value,market_value,coupon_rate,frequency,maturity_date,index,spread,rating,default_rate,accrued_interest,apply_defaults,cashflow_id\nZ1,,fixed,1000,1000,1000,0,1,2027-01-31,,,,,,,\n")
	cfg, err := assets.LoadPool(assets.PoolSpec{Source: dir, ValuationDate: time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC), Portfolios: []assets.PortfolioSpec{{Name: "holdings", Assumptions: write(t, dir, "portfolio.yaml", "defaults: {method: haircut}\n"), Classes: []assets.ClassSpec{{Name: "holdings", Holdings: assets.FileRef{File: dir + "/holdings.csv", Layout: assets.BuiltinLegacyHoldings}, Assumptions: write(t, dir, "class.yaml", "investment_expense: 0\ndefaults: {rate: 0}\n")}}}}, Strategy: &assets.StrategyRef{Name: "none", File: write(t, dir, "strategy.yaml", "kind: none\ncash: {rate: 0.02}\n")}}, assets.LoadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, payout := range []float64{500, 501.13, 1001.17, 333.33, 731.19, 990.01} {
		cf := make([]float64, 24)
		cf[23] = -payout
		solved, err := assets.Solve(assets.SolveInput{Config: cfg, Options: assets.Options{ValuationDate: cfg.ValuationDate, Months: 24, LiabilityCashFlow: cf}, Target: assets.RunOff{}})
		if err != nil || !solved.Settled {
			t.Fatalf("actual solve %v %+v", err, solved)
		}
		raw := solved.Result.MarketValue[23] + solved.Result.AccruedInterest[23] + solved.Result.Cash[23]
		driver := &Result{}
		setSolveMonthlyPath(driver, runner.SolveOutcome{SetResult: assets.SetResult{SolveResult: solved}}, "block=actual")
		if raw > 0 {
			// A positive residual is never drawn: the driver runs off to zero.
			if driver.MonthlyPath[24] != 0 {
				t.Fatalf("positive residual %g kept in the driver: %+v", raw, driver)
			}
		} else if !certifiedRunOffTerminal(driver) || driver.MonthlyPath[24] != raw {
			// A nonpositive residual is kept and certified.
			t.Fatalf("nonpositive residual not certified: %+v", driver)
		}
		rm, err := timedCostOfCapital(driver, .06, 20, []float64{.05}, nil, true)
		if err != nil {
			t.Fatal(err)
		}
		if driver.MonthlyPath[0] != solved.StartMarketValue || !reflect.DeepEqual(rm.CostOfCapitalReadback.PaymentMonths, []int{12, 24}) {
			t.Fatalf("BEL changed or phantom future fee %+v %+v", driver, rm)
		}
		// A real surplus beyond the tolerance at the end is undrawn: the driver
		// still runs off to zero, so the risk margin is computed.
		solved.Result.Cash[23] += 1
		surplus := &Result{}
		setSolveMonthlyPath(surplus, runner.SolveOutcome{SetResult: assets.SetResult{SolveResult: solved}}, "block=actual")
		if surplus.MonthlyPath[24] != 0 || surplus.MonthlyPath[0] != solved.StartMarketValue {
			t.Fatalf("undrawn surplus kept in the driver: %+v", surplus)
		}
		if _, err := timedCostOfCapital(surplus, .06, 20, []float64{.05}, nil, true); err != nil {
			t.Fatalf("undrawn surplus refused the risk margin: %v", err)
		}
	}
}

func TestCertifiedTerminalCompositionIsConservative(t *testing.T) {
	// Controlled settled final-pass observations. The existing assets helper,
	// rather than a plan flag or newly chosen tolerance, certifies each.
	part := func(source string) *Result {
		r := &assets.Result{Par: make([]float64, 24), MarketValue: make([]float64, 24), AccruedInterest: make([]float64, 24), Cash: make([]float64, 24), LiabilityCashFlow: make([]float64, 24)}
		for i := 0; i < 5; i++ {
			r.Cash[i] = 100
		}
		r.Cash[5] = -.004
		r.LiabilityCashFlow[5] = -100
		solved := assets.SolveResult{Settled: true, StartMarketValue: 100, Result: r}
		out := &Result{}
		setSolveMonthlyPath(out, runner.SolveOutcome{SetResult: assets.SetResult{SolveResult: solved}}, source)
		return out
	}
	a, b := part("block=a"), part("block=b")
	out := &Result{}
	composePaths(out, rungraph.Inputs{"a": a, "b": b}, []string{"a", "b"})
	if !certifiedRunOffTerminal(out) || out.MonthlyPath[6] != -.008 || len(out.RunOffTerminals) != 2 {
		t.Fatalf("individual certificates lost: %+v", out)
	}
	if _, err := timedCostOfCapital(out, .06, 20, []float64{.05}, nil, true); err != nil {
		t.Fatal(err)
	}
	// A certificate at6m proves zero required risk AFTER6 through the
	// actual observed24m CF coverage. Preserve the raw6m observation.
	longer := &Result{}
	monthly := make([]float64, 25)
	monthly[0] = 100
	monthly[12] = 50
	setMonthlyPath(longer, monthly)
	composePaths(out, rungraph.Inputs{"a": a, "long": longer}, []string{"a", "long"})
	if out.PathNotComputed != "" || !reflect.DeepEqual(out.PathMonths, []int{0, 12, 24}) || out.MonthlyPath[6] != a.MonthlyPath[6] || out.MonthlyPath[12] != 50 || out.MonthlyPath[24] != 0 || len(out.RunOffTerminals) != 0 || len(out.Notes) == 0 || !out.NotesPortable {
		t.Fatalf("certified covered risk extension lost raw observation or invented fees: %+v", out)
	}
	if _, err := timedCostOfCapital(out, .06, 20, []float64{.05}, nil, true); err != nil {
		t.Fatal(err)
	}
	beyond := &Result{}
	setMonthlyPath(beyond, make([]float64, 37))
	beyond.MonthlyPath[0] = 100
	beyond.Path[0] = 100
	composePaths(out, rungraph.Inputs{"a": a, "beyond": beyond}, []string{"a", "beyond"})
	if out.PathNotComputed == "" || out.MonthlyPath != nil || out.RunOffTerminals != nil {
		t.Fatalf("extension beyond observedcoverage invented: %+v", out)
	}
	// Duplicated provenance cannot manufacture twice the actual proof.
	composePaths(out, rungraph.Inputs{"a": a, "again": a}, []string{"a", "again"})
	if len(out.RunOffTerminals) != 0 || certifiedRunOffTerminal(out) {
		t.Fatal("duplicate actual source accepted")
	}
	if _, err := timedCostOfCapital(out, .06, 20, []float64{.05}, nil, true); err == nil {
		t.Fatal("duplicate provenance supplied closure")
	}
	if math.Abs(a.MonthlyPath[6] - -.004) > 0 {
		t.Fatal("raw constituent endpoint changed")
	}
}
