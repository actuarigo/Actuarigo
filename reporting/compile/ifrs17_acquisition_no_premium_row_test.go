package compile

import (
	"math"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// TestIFRS17AcquisitionWithoutPremiumRow: with no actual premiums row for
// a line, the line's acquisition row is still read (IFRS 17 105(a)(ii)).
// The records issued in the period take it in proportion to their premiums
// paid over the line's premiums as taken (their premiums paid plus the
// expected premiums of the groups recognized before); the groups
// recognized before take the rest.
//
// Worked by hand:
//
//   - First close. The line's records paid 1,000 + 3,000 = 4,000 before
//     the close; no group was recognized before. Acquisition row 800.
//     Group "a" (paid 1,000): premiums +1,000, acquisition
//     -800 * 1,000 / 4,000 = -200, P0 = 800. Group "b" (3,000) takes
//     -600; together -800, the whole row.
//   - Later close. Group "old", recognized before, expects 50 a month for
//     3 months = 150 of premiums; the records issued in the period paid
//     450. Acquisition row 300. The joiners take 300 * 450 / (450 + 150)
//     = 225, so group "new" (all 450) has P0 = 450 - 225 = 225, and "old"
//     takes 300 - 225 = 75 of the row through lessNewAcq.
func TestIFRS17AcquisitionWithoutPremiumRow(t *testing.T) {
	acq := func(v float64) runner.Scalar {
		return runner.Scalar{Name: "actuals.acquisition", Level: runner.LevelLine, Owner: "spia", Value: v}
	}
	first := csmInputs{
		unit:      "a",
		lines:     []string{"spia"},
		unitLines: map[string][]string{"spia": {"a", "b"}},
		reads:     map[string]*Result{"actuals": {Scalars: []runner.Scalar{acq(800)}}},
		recs:      csmRecords{paid: map[string]float64{"spia": 1000}, linePaid: map[string]float64{"spia": 4000}},
		period:    1,
	}
	if p0, _ := first.cashBefore(false); math.Abs(p0-800) > 1e-9 {
		t.Errorf("first close P0 of a: %v, want 800", p0)
	}
	b := first
	b.unit, b.recs.paid = "b", map[string]float64{"spia": 3000}
	if p0, _ := b.cashBefore(false); math.Abs(p0-2400) > 1e-9 {
		t.Errorf("first close P0 of b: %v, want 2,400 (3,000 - 600)", p0)
	}

	later := csmInputs{
		unit:      "new",
		lines:     []string{"spia"},
		unitLines: map[string][]string{"spia": {"old", "new"}},
		reads:     map[string]*Result{"actuals": {Scalars: []runner.Scalar{acq(300)}}},
		opening:   map[string]map[string][]float64{"old": {IFRS17Premiums: {0, 50, 50, 50}}},
		recs:      csmRecords{paid: map[string]float64{"spia": 450}, linePaid: map[string]float64{"spia": 450}},
		period:    3,
	}
	if p0, _ := later.cashBefore(false); math.Abs(p0-225) > 1e-9 {
		t.Errorf("later close P0 of new: %v, want 225", p0)
	}
	if s := later.noPremiumRowShare("spia", 450); math.Abs(300*(1-s)-75) > 1e-9 {
		t.Errorf("later close row left to old: %v, want 75", 300*(1-s))
	}
}
