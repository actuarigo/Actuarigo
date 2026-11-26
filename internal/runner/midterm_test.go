package runner

import (
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// The review's mid-term cell (an index strategy six months into its term,
// no return to date) is warned of, with the count and the first record; a
// monthly_average strategy is named as taking none; with a return to date
// given, nothing; a product without strategies has no tally.
func TestMidTermWarning(t *testing.T) {
	cap := assumptions.FIAStrategy{Name: "CAP", Method: assumptions.FIACap, TermMonths: 12, IndexName: "SP500", IndexMeasure: assumptions.MeasurePointToPoint}
	avg := cap
	avg.Name, avg.IndexMeasure = "AVG", assumptions.MeasureMonthlyAverage
	b := &assumptions.Basis{FixedIndexedAnnuity: &assumptions.FixedIndexedAnnuity{Strategies: []assumptions.FIAStrategy{cap, avg}}}
	val := time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)
	rec := func(id string, names ...string) *projection.ModelPoint {
		return &projection.ModelPoint{ID: id, DurationMonths: 30, FIA: projection.FIATerms{Strategies: names, Values: make([]float64, len(names))}}
	}
	m := newMidTermTally(projection.ProductFIA, b, val)
	starts := rec("STARTS", "CAP")
	starts.DurationMonths = 36 // its term starts at the projection start
	m.see(starts)
	m.see(rec("MID1", "CAP"))
	m.see(rec("MID2", "AVG"))
	given := rec("GIVEN", "CAP")
	given.FIA.ReturnsToDate = []*float64{new(float64)}
	m.see(given)
	w := m.warning("fia")
	for _, s := range []string{"warning     fia: 2 records (the first MID1) hold an index strategy whose term is in progress at the projection start and give no strategy_term_returns_to_date",
		"1 of them hold a monthly_average strategy, which takes no return to date"} {
		if !strings.Contains(w, s) {
			t.Errorf("warning %q\nwant mention of %q", w, s)
		}
	}
	none := newMidTermTally(projection.ProductFIA, b, val)
	none.see(given)
	if w := none.warning("fia"); w != "" {
		t.Errorf("a return to date given: warning %q", w)
	}
	if newMidTermTally(projection.ProductUL, b, val) != nil {
		t.Error("a UL line has a tally")
	}
}
