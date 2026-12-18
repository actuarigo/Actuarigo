package compile

import (
	"math"
	"slices"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// TestIFRS17ZeroPremiumsEntered: a premiums row of zero entered for a line
// is zero, not blank (owner, 2026-12-10). The line spia has a cohort "new"
// of contracts issued in the period that paid 61,200.00 before the close,
// and a cohort "old" recognized before; the actuals give claims 53,350.00
// and expenses 540.00.
//
// Worked by hand:
//   - premiums 0 entered: the new cohort's cash before the close is
//     P0 = 0 (no premium received; no share of the other rows), and the old
//     cohort's actual premiums are the row less what the new contracts took
//     of it: 0 - min(61,200, 0) = 0. Neither row shows a premium.
//   - premiums blank: the new cohort takes the premiums its records paid,
//     P0 = 61,200.00, said once for the line (unchanged).
//   - premiums 100,000.00: share = 61,200 / 100,000 = 0.612;
//     P0 = 0.612 x 100,000 - 0.612 x 53,350 - 0.612 x 540
//     = 61,200.00 - 32,650.20 - 330.48 = 28,219.32; the old cohort's
//     actual premiums 100,000 - 61,200 = 38,800.00 (unchanged).
func TestIFRS17ZeroPremiumsEntered(t *testing.T) {
	row := func(item string, v float64) runner.Scalar {
		return runner.Scalar{Name: "actuals." + item, Level: runner.LevelLine, Owner: "spia", Value: v}
	}
	in := func(unit string, paid float64, rows ...runner.Scalar) csmInputs {
		return csmInputs{
			unit:      unit,
			lines:     []string{"spia"},
			unitLines: map[string][]string{"spia": {"old", "new"}},
			reads:     map[string]*Result{"actuals": {Scalars: rows}},
			recs:      csmRecords{paid: map[string]float64{"spia": paid}, linePaid: map[string]float64{"spia": 61200}},
		}
	}
	other := []runner.Scalar{row("claims", 53350), row("expenses", 540)}
	near := func(a, b float64) bool { return math.Abs(a-b) < 0.005 }
	cases := []struct {
		name     string
		rows     []runner.Scalar
		p0       float64
		paid     []string
		oldPrem  float64
		premRows bool
	}{
		{"zero entered", append([]runner.Scalar{row("premiums", 0)}, other...), 0, nil, 0, true},
		{"blank", other, 61200, []string{"spia"}, 0, false},
		{"positive", append([]runner.Scalar{row("premiums", 100000)}, other...), 28219.32, nil, 38800, true},
	}
	// Entered zero premiums with an acquisition row: the zero is about
	// premiums only, so the acquisition row is shared as for a blank row
	// (noPremiumRowShare), the premiums paid and expected serving only as
	// weights. Worked by hand:
	//   (a) First close, acquisition 800; the line's new contracts paid
	//       1,000 (cohort "a") and 3,000 (cohort "b"), 4,000 in all, and no
	//       cohort was recognized before. a: 0 - 800 x 1,000 / 4,000 = -200;
	//       b: 0 - 800 x 3,000 / 4,000 = -600; together -800, the block's
	//       whole acquisition paid. No premium (0).
	//   (b) Later close, acquisition 300; cohort "old" expects 50 a month
	//       for 3 months = 150 of premiums; the new contracts paid 450.
	//       Share 450 / (450 + 150) = 0.75: "new" takes 0.75 x 300 = 225
	//       (cash before the close 0 - 225 = -225), "old" the rest,
	//       300 - 225 = 75. Premiums: new 0, old 0 - min(450, 0) = 0.
	acqRows := func(acq float64) []runner.Scalar {
		return []runner.Scalar{row("premiums", 0), row("acquisition", acq)}
	}
	first := func(unit string, paid float64) csmInputs {
		return csmInputs{
			unit:      unit,
			lines:     []string{"spia"},
			unitLines: map[string][]string{"spia": {"a", "b"}},
			reads:     map[string]*Result{"actuals": {Scalars: acqRows(800)}},
			recs:      csmRecords{paid: map[string]float64{"spia": paid}, linePaid: map[string]float64{"spia": 4000}},
			period:    1,
		}
	}
	block := 0.0
	for _, c := range []struct {
		unit       string
		paid, want float64
	}{{"a", 1000, -200}, {"b", 3000, -600}} {
		terms, paidLines := first(c.unit, c.paid).cashBeforeTerms(false)
		p0, prem, acq := 0.0, 0.0, 0.0
		for _, t := range terms {
			p0 += t.value
			switch t.item {
			case "premiums":
				prem += t.value
			case "acquisition":
				acq += t.value
			}
		}
		block += acq
		if !near(p0, c.want) || prem != 0 || len(paidLines) != 0 {
			t.Errorf("(a) cohort %s: cash before the close %.2f, premiums %.2f (lines %v), want %.2f, 0.00", c.unit, p0, prem, paidLines, c.want)
		}
	}
	if !near(block, -800) {
		t.Errorf("(a) block acquisition paid %.2f, want -800.00", block)
	}
	later := func(unit string, paid float64) csmInputs {
		return csmInputs{
			unit:      unit,
			lines:     []string{"spia"},
			unitLines: map[string][]string{"spia": {"old", "new"}},
			reads:     map[string]*Result{"actuals": {Scalars: acqRows(300)}},
			opening:   map[string]map[string][]float64{"old": {IFRS17Premiums: {0, 50, 50, 50}}},
			recs:      csmRecords{paid: map[string]float64{"spia": paid}, linePaid: map[string]float64{"spia": 450}},
			period:    3,
		}
	}
	if p0, paidLines := later("new", 450).cashBefore(false); !near(p0, -225) || len(paidLines) != 0 {
		t.Errorf("(b) new cohort's cash before the close %.2f (lines %v), want -225.00", p0, paidLines)
	}
	// Seen from the earlier cohort (the statement's side): its own
	// expected premiums come from its opening read.
	old := later("old", 0)
	old.opening = nil
	old.reads["."+IFRS17Premiums+"@opening"] = &Result{MonthlyPath: []float64{0, 50, 50, 50}}
	newShare, acqShare := old.joinerShares()
	if got := 300 - acqShare["spia"]*300; !near(got, 75) || newShare["spia"] != 0 {
		t.Errorf("(b) earlier cohort takes %.2f of the acquisition row (claims share %v), want 75.00 (0)", got, newShare["spia"])
	}
	if got := old.lessJoinersPaid("spia", 0); got != 0 {
		t.Errorf("(b) earlier cohort's premiums %.2f, want 0.00", got)
	}
	for _, c := range cases {
		p0, paidLines := in("new", 61200, c.rows...).cashBefore(false)
		if !near(p0, c.p0) {
			t.Errorf("%s: new cohort's cash before the close %.2f, want %.2f", c.name, p0, c.p0)
		}
		if !slices.Equal(paidLines, c.paid) {
			t.Errorf("%s: lines taking the records' premiums %v, want %v", c.name, paidLines, c.paid)
		}
		if !c.premRows {
			continue
		}
		old := in("old", 0, c.rows...)
		_, _, prem := old.actual("premiums")
		if got := old.lessJoinersPaid("spia", prem["spia"]); !near(got, c.oldPrem) {
			t.Errorf("%s: old cohort's actual premiums %.2f, want %.2f", c.name, got, c.oldPrem)
		}
	}
}
