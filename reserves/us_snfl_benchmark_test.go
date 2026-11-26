package reserves

import (
	"math"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// TestSNFLBenchmarkFigures checks the basis against figures recomputed
// outside the engine (a direct-sum recalculation on the fixture basis:
// 1980 CSO ALB male, 4.5%, UDD, mid-month deaths, modal annuity, the
// fixture's expense allowance), to the cent.
func TestSNFLBenchmarkFigures(t *testing.T) {
	const tol = 0.01
	r := loadNF(t)
	noGrowth := *r
	noGrowth.includeFaceGrowth = false

	t.Run("10-pay 20-year term", func(t *testing.T) { // not exempt: premiums stop before the cover does
		mp := termPolicy(45, 20, 10)
		mp.Face = 500000
		s := nfSchedule(t, r, mp, 240)
		if !near(s.AdjustedPremium, 9690.11, tol) || !near(s.CashValue[144], 56189.75, tol) {
			t.Errorf("adjusted premium %.2f, cash value at month 144 %.2f, want 9690.11 and 56189.75", s.AdjustedPremium, s.CashValue[144])
		}
	})
	t.Run("single-premium 10-year term", func(t *testing.T) {
		mp := termPolicy(50, 10, 1)
		mp.PremiumMode, mp.Face = projection.Single, 200000
		s := nfSchedule(t, r, mp, 120)
		if !near(s.CashValue[48], 12753.39, tol) {
			t.Errorf("cash value at month 48 %.2f, want 12753.39", s.CashValue[48])
		}
	})
	t.Run("growing face without growth", func(t *testing.T) { // the same values whatever the valuation date
		for _, dur := range []int{0, 60, 120} {
			mp := termPolicy(50, 0, 10)
			mp.FaceGrowth, mp.DurationMonths = 0.03, dur
			mp.Face = 10000 * math.Pow(1.03, float64(dur)/12)
			s := nfSchedule(t, &noGrowth, mp, 120)
			if !near(s.AdjustedPremium, 542.81, tol) || !near(s.CashValue[120-dur], 5051.54, tol) {
				t.Errorf("duration %d: adjusted premium %.2f, cash value at month 120 %.2f, want 542.81 and 5051.54", dur, s.AdjustedPremium, s.CashValue[120-dur])
			}
		}
	})
	t.Run("decreasing term without growth", func(t *testing.T) { // the schedule is contractual: always valued
		mp := termPolicy(40, 30, 30)
		sched := make([]float64, 30)
		for y := range sched {
			sched[y] = float64(30-y) / 30
		}
		mp.Traditional.FacePattern = &projection.FacePattern{ByPolicyYear: sched}
		mp.DurationMonths, mp.Face = 120, 500000*sched[10]
		s := nfSchedule(t, &noGrowth, mp, 240)
		if !near(s.AdjustedPremium, 2568.31, tol) || !near(s.CashValue[0], 0, tol) {
			t.Errorf("adjusted premium %.2f, cash value %.2f, want 2568.31 and 0", s.AdjustedPremium, s.CashValue[0])
		}
	})
}
