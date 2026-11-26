package projection

import (
	"math"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

func TestPriceOnlyIndexCap(t *testing.T) {
	const monthlyPriceReturn, capRate = .006, .07
	levels := make([]float64, 13)
	for m := range levels {
		levels[m] = math.Pow(1+monthlyPriceReturn, float64(m))
	}
	l := writeIndex(t, levels)
	l.PriceReturns = true
	cap := assumptions.FIAStrategy{Name: "EQ_CAP", Method: assumptions.FIACap, TermMonths: 12, IndexName: "EQ",
		IndexDividendYield: .03, Cap: assumptions.Flat([]float64{capRate})}
	b := fiaTestBasis(t, 0, 0, cap)
	b.FixedIndexedAnnuity.IndexLevels = l
	e, err := NewEngine(b, Config{Product: ProductFIA, HorizonMonths: 12})
	if err != nil {
		t.Fatal(err)
	}
	mp := fiaPoint("one", 12, []string{"EQ_CAP"}, []float64{1000})
	r, err := e.Project(mp)
	if err != nil {
		t.Fatal(err)
	}
	wantReturn := math.Pow(1+monthlyPriceReturn, 12) - 1
	if got := r.Flows.FIA.Strategies[0].TermReturn[11]; !near(got, wantReturn, 1e-12) {
		t.Errorf("price return = %.12f, want %.12f", got, wantReturn)
	}
	wantCredit := min(capRate, wantReturn)
	if got := r.Flows.CreditedRate[11]; !near(got, wantCredit, 1e-12) {
		t.Errorf("credited rate = %.12f, want %.12f", got, wantCredit)
	}
}
