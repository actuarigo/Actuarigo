package projection

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

func TestRepair04AverageClock(t *testing.T) {
	for _, product := range []string{"fia", "iul"} {
		for _, c := range []struct {
			name             string
			dur, term, count int
			elapsed          *int
			fail             bool
		}{
			{"fresh", 0, 12, 6, nil, true}, {"coherent", 6, 12, 6, nil, false}, {"too many", 6, 12, 7, nil, true},
			{"rollover", 12, 12, 6, nil, true}, {"explicit boundary", 24, 24, 6, repair04Int(0), true},
			{"explicit nonzero start", 30, 24, 18, repair04Int(18), false}, {"explicit too many", 30, 24, 19, repair04Int(18), true},
		} {
			t.Run(product+"/"+c.name, func(t *testing.T) {
				strategy := renewalStrategy("cap", fmt.Sprintf("term_months: %d\ncap_by_policy_year: [0.05]\noption_budget_pct_by_policy_year: [0.035]", c.term), "solve: cap"+benchmarkRenewal)
				strategy = strings.Replace(strategy, "index: SP500", "index: {fixed_growth: 0, measure: monthly_average}", 1)
				b := renewalBasis(t, product, 1, strategy)
				mp := renewalPoint(product, c.dur, nil)
				mp.ID = "CLOCK"
				mp.FIA.TermMonthsElapsed = c.elapsed
				sum, count, start := float64(c.count)*1.1, float64(c.count), 1.0
				mp.FIA.AverageSum, mp.FIA.AverageMonths, mp.FIA.AverageStart = []*float64{&sum}, []*float64{&count}, []*float64{&start}
				_, err := Project(mp, b, renewalConfig(map[string]string{"fia": ProductFIA, "iul": ProductIUL}[product], 36))
				if c.fail {
					if err == nil || !strings.Contains(err.Error(), "CLOCK") || !strings.Contains(err.Error(), "RENEW") || !strings.Contains(err.Error(), "strategy_average_months") || !strings.Contains(err.Error(), "elapsed") {
						t.Fatalf("want contextual elapsed-clock error, got %v", err)
					}
				} else if err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}
func repair04Int(v int) *int { return &v }

func TestRepair04ReturnBounds(t *testing.T) {
	for _, product := range []string{"fia", "iul"} {
		for _, method := range []assumptions.FIAMethod{assumptions.FIACap, assumptions.FIAMonthlySum} {
			s := assumptions.FIAStrategy{Name: "HISTORY", Method: method, TermMonths: 12, IndexFixedGrowth: paidPtr(0), IndexMeasure: assumptions.MeasurePointToPoint, Cap: assumptions.Flat([]float64{0.05}), MonthlyCap: assumptions.Flat([]float64{0.02}), Participation: assumptions.Flat([]float64{1}), Spread: assumptions.Flat([]float64{0}), OptionBudget: assumptions.Flat([]float64{0.01})}
			b := fiaTestBasis(t, 0, 0, s)
			if product == "iul" {
				b = renewalBasis(t, "iul", 1, "")
				b.IndexedUniversalLife.Indexed.Strategies = []assumptions.FIAStrategy{s}
			}
			for _, r := range []float64{-1.2, -1, -0.2, math.NaN(), math.Inf(1)} {
				mp := renewalPoint(product, 18, nil)
				mp.ID = "BOUNDS"
				mp.FIA.Strategies = []string{"HISTORY"}
				mp.FIA.Values = []float64{1000}
				mp.AccountValue.Value = 1000
				mp.FIA.ReturnsToDate = []*float64{&r}
				_, err := Project(mp, b, renewalConfig(map[string]string{"fia": ProductFIA, "iul": ProductIUL}[product], 18))
				fail := math.IsNaN(r) || math.IsInf(r, 0) || (method != assumptions.FIAMonthlySum && r <= -1)
				if fail && err == nil {
					t.Errorf("%s %s history %v accepted", product, method, r)
				}
				if !fail && err != nil {
					t.Errorf("%s %s history %v: %v", product, method, r, err)
				}
			}
		}
	}
}

func TestRepair04IndependentClocks(t *testing.T) {
	for _, product := range []string{"fia", "iul"} {
		first := renewalStrategy("cap", "term_months: 12\ncap_by_policy_year: [0.05]\noption_budget_pct_by_policy_year: [0.035]", "solve: cap"+benchmarkRenewal)
		first = strings.Replace(first, "index: SP500", "index: {fixed_growth: 0, measure: monthly_average}", 1)
		second := strings.ReplaceAll(strings.Replace(first, "term_months: 12", "term_months: 24", 1), "RENEW", "SECOND")
		b := renewalBasis(t, product, 1, first+second)
		for _, count := range []float64{6, 7} {
			mp := renewalPoint(product, 18, nil)
			mp.ID = "TWO-CLOCKS"
			mp.FIA.Strategies = []string{"RENEW", "SECOND"}
			mp.FIA.Values = []float64{2500, 2500}
			mp.AccountValue.Value = 5000
			mp.FIA.PremiumAllocation = []float64{0.5, 0.5}
			sum1, sum2, n2, start := count, 18.0, 18.0, 1.0
			mp.FIA.AverageSum = []*float64{&sum1, &sum2}
			mp.FIA.AverageMonths = []*float64{&count, &n2}
			mp.FIA.AverageStart = []*float64{&start, &start}
			_, err := Project(mp, b, renewalConfig(map[string]string{"fia": ProductFIA, "iul": ProductIUL}[product], 36))
			if count == 6 && err != nil {
				t.Fatal(err)
			}
			if count == 7 && (err == nil || !strings.Contains(err.Error(), "RENEW") || !strings.Contains(err.Error(), "elapsed term months 6")) {
				t.Fatalf("independent annual clock: %v", err)
			}
		}
	}
}
