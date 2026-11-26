package projection

import (
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// A record's index strategies reading the index scenarios whose term is in
// progress at the projection start, with no return to date, are counted
// (those measured by monthly average apart); a term starting at the
// projection start, a return to date given, a fixed or specified strategy
// are not.
func TestMidTermWithoutReturn(t *testing.T) {
	cap := assumptions.FIAStrategy{Name: "CAP", Method: assumptions.FIACap, TermMonths: 12, IndexName: "SP500", IndexMeasure: assumptions.MeasurePointToPoint}
	avg := cap
	avg.Name, avg.IndexMeasure = "AVG", assumptions.MeasureMonthlyAverage
	two := cap
	two.Name, two.TermMonths = "TWO", 24
	b := fiaTestBasis(t, 0, 0, cap, avg, two, specifiedStrategy("SPEC", 12, 0.05), fixedStrategy("FIX", 0.03))
	names := []string{"CAP", "AVG", "TWO", "SPEC", "FIX"}
	zero := 0
	for _, c := range []struct {
		name        string
		dur         int
		elapsed     *int
		toDate      []*float64
		n, averaged int
	}{
		{"mid-term", 30, nil, nil, 3, 1},
		{"at a policy anniversary, the two-year term mid-term", 36, nil, nil, 1, 0},
		{"every term starting", 48, nil, nil, 0, 0},
		{"a return to date for CAP", 30, nil, []*float64{ptr(0.02), nil, nil, nil, nil}, 2, 1},
		{"term_months_elapsed 0: the two-year term starting", 36, &zero, nil, 0, 0},
		{"a new issue", 0, nil, nil, 0, 0},
	} {
		mp := fiaPoint("R", c.dur, names, []float64{1, 1, 1, 1, 1})
		mp.FIA.TermMonthsElapsed, mp.FIA.ReturnsToDate = c.elapsed, c.toDate
		if n, a := mp.MidTermWithoutReturn(b, c.dur); n != c.n || a != c.averaged {
			t.Errorf("%s: %d strategies (%d averaged), want %d (%d)", c.name, n, a, c.n, c.averaged)
		}
	}
	none := fiaPoint("R", 30, nil, nil)
	if n, _ := none.MidTermWithoutReturn(b, 30); n != 0 {
		t.Errorf("no strategies: %d", n)
	}
}
