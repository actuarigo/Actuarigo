package projection

import (
	"math"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// fixedGrowthStrategies are the closed-form benchmarks of a fixed index
// (index: {fixed_growth: g}), with the credit each term pays: point to
// point over one and two years, a monthly average, a monthly sum capped
// below the monthly move, and a trigger the index misses.
func fixedGrowthStrategies() ([]assumptions.FIAStrategy, []float64) {
	par := func(name string, months int, measure string, g float64) assumptions.FIAStrategy {
		return assumptions.FIAStrategy{Name: name, Method: assumptions.FIAParticipation, TermMonths: months, IndexFixedGrowth: &g, IndexMeasure: measure,
			Participation: assumptions.Flat([]float64{1}), Spread: assumptions.Flat([]float64{0})}
	}
	sum, down := 0.30, -0.03
	return []assumptions.FIAStrategy{
			par("P2P_1Y", 12, assumptions.MeasurePointToPoint, 0.06),
			par("P2P_2Y", 24, assumptions.MeasurePointToPoint, 0.06),
			par("AVG_1Y", 12, assumptions.MeasureMonthlyAverage, 0.06),
			{Name: "SUM", Method: assumptions.FIAMonthlySum, TermMonths: 12, IndexFixedGrowth: &sum, MonthlyCap: assumptions.Flat([]float64{0.02})},
			{Name: "TRIGGER", Method: assumptions.FIATrigger, TermMonths: 12, IndexFixedGrowth: &down, TriggerRate: assumptions.Flat([]float64{0.05})},
		},
		// 6%; 1.06² − 1; the mean of 1.06^(k/12), k = 1…12, less 1; 12 × 2%
		// (each move 1.3^(1/12) − 1 = 2.210445%); −3% misses the trigger
		// at 0, so the floor.
		[]float64{0.06, 0.1236, 0.0322106952, 0.24, 0}
}

// A fixed index credits its closed forms on an FIA and on an IUL, with no
// index scenarios: each strategy's credit at its first term end (policy
// month 24, so every term is whole), the next term the same.
func TestFixedGrowthClosedForms(t *testing.T) {
	strategies, want := fixedGrowthStrategies()
	var names []string
	var values []float64
	for _, s := range strategies {
		names, values = append(names, s.Name), append(values, 1000)
	}
	fia := projectFIAPoint(t, fiaTestBasis(t, 0, 0, strategies...), fiaPoint("fia", 24, names, values), 48).Flows.FIA
	mp := ulPoint(24, 5000)
	mp.FIA = FIATerms{Strategies: names, Values: values}
	iul := projectIUL(t, mp, iulFromUL(ulTestBasis(t, 0, 0), strategies...), 48).Flows.FIA
	for _, c := range []struct {
		product string
		flows   *FIAFlows
	}{{"fia", fia}, {"iul", iul}} {
		for k, s := range c.flows.Strategies {
			end := strategies[k].TermMonths - 1 // the projection month the first term ends in
			for _, m := range []int{end, end + strategies[k].TermMonths} {
				if !near(s.CreditedRate[m], want[k], 1e-10) {
					t.Errorf("%s %s: credited %.8f%% in month %d, want %.6f%%", c.product, s.Name, 100*s.CreditedRate[m], m, 100*want[k])
				}
			}
			if s.Name != "TRIGGER" && !near(s.TermReturn[end], want[k], 1e-10) {
				t.Errorf("%s %s: term return %v, want %v", c.product, s.Name, s.TermReturn[end], want[k])
			}
		}
	}
	if r := fia.Strategies[4].TermReturn[11]; !near(r, -0.03, 1e-12) {
		t.Errorf("trigger term return %v, want −3%%", r)
	}
}

// The term in progress at the projection start takes the return to date: a
// point-to-point term six months in with 2% earned returns 1.02 × 1.06^(1/2)
// − 1; a monthly sum adds its 1.5% to date to six capped months. The next
// term is whole.
func TestFixedGrowthReturnToDate(t *testing.T) {
	g, sum := 0.06, 0.30
	strategies := []assumptions.FIAStrategy{
		{Name: "P2P", Method: assumptions.FIAParticipation, TermMonths: 12, IndexFixedGrowth: &g, IndexMeasure: assumptions.MeasurePointToPoint,
			Participation: assumptions.Flat([]float64{1}), Spread: assumptions.Flat([]float64{0})},
		{Name: "SUM", Method: assumptions.FIAMonthlySum, TermMonths: 12, IndexFixedGrowth: &sum, MonthlyCap: assumptions.Flat([]float64{0.02})},
	}
	toDate := []float64{0.02, 0.015}
	want := []float64{1.02*math.Sqrt(1.06) - 1, 0.015 + 6*0.02}
	next := []float64{0.06, 0.24}
	names, values := []string{"P2P", "SUM"}, []float64{1000, 1000}
	fiaMP := fiaPoint("fia", 18, names, values)
	iulMP := ulPoint(18, 5000)
	iulMP.FIA = FIATerms{Strategies: names, Values: values}
	for i := range toDate {
		fiaMP.FIA.ReturnsToDate = append(fiaMP.FIA.ReturnsToDate, &toDate[i])
	}
	iulMP.FIA.ReturnsToDate = fiaMP.FIA.ReturnsToDate
	fia := projectFIAPoint(t, fiaTestBasis(t, 0, 0, strategies...), fiaMP, 24).Flows.FIA
	iul := projectIUL(t, iulMP, iulFromUL(ulTestBasis(t, 0, 0), strategies...), 24).Flows.FIA
	for _, c := range []struct {
		product string
		flows   *FIAFlows
	}{{"fia", fia}, {"iul", iul}} {
		for k, s := range c.flows.Strategies {
			if !near(s.CreditedRate[5], want[k], 1e-12) || !near(s.CreditedRate[17], next[k], 1e-12) {
				t.Errorf("%s %s: credited %v and %v, want %v and %v", c.product, s.Name, s.CreditedRate[5], s.CreditedRate[17], want[k], next[k])
			}
		}
	}
	// A record without one counts as mid-term without a return to date.
	b := fiaTestBasis(t, 0, 0, strategies...)
	none := fiaPoint("none", 18, names, values)
	if n, _ := none.MidTermWithoutReturn(b, 18); n != 2 {
		t.Errorf("mid-term without a return to date: %d strategies, want 2", n)
	}
}
