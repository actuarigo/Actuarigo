package projection

import (
	"github.com/actuarigo/actuarigo/assumptions"
	"strings"
	"testing"
)

func TestISWLPurchaseCoverageConversionDates(t *testing.T) {
	for _, tc := range []struct {
		name               string
		months, start, end int
		monthly            bool
		want               string
	}{
		{"before anniversary no purchase", 10, 47, 120, false, ""},
		{"at anniversary", 11, 46, 120, false, ""},
		{"after anniversary", 12, 46, 120, false, ""},
		{"missing purchase age", 11, 47, 120, false, "PUA purchase rate table"},
		{"monthly missing current age", 1, 46, 120, true, "PUA purchase rate table"},
		{"monthly covered", 12, 45, 120, true, ""},
		{"later purchase age missing", 23, 46, 46, false, "PUA purchase rate table"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := iswlTestBasis(t, 0, 0, 0.04)
			if tc.monthly {
				b.ISWL.Conversion = assumptions.ISWLConvertMonthly
			}
			table := iswlPUATable(0.01)
			table.Rates = table.Rates[tc.start : tc.end+1]
			table.StartAge = tc.start
			b.ISWL.PUAPurchaseRate = assumptions.Flat(table)
			mp := iswlPoint(1, 5000)
			_, err := Project(mp, b, Config{Product: ProductISWL, HorizonMonths: tc.months})
			if tc.want == "" && err != nil {
				t.Fatal(err)
			}
			if tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
				t.Fatalf("got %v, want %s", err, tc.want)
			}
		})
	}
}
func TestISWLCashValueCoverageIndependentOfPurchases(t *testing.T) {
	b := iswlTestBasis(t, 0, 0, 0.04)
	b.ISWL.Increase = assumptions.ISWLCreditedToFund
	b.ISWL.PUAPurchaseRate = assumptions.Flat[*assumptions.AgeRates](nil)
	table := iswlPUATable(0.01)
	table.Rates = table.Rates[46:]
	table.StartAge = 46
	b.ISWL.PUACashValueRate = assumptions.Flat(table)
	mp := iswlPoint(1, 5000)
	mp.ISWL.IncreasedFace = 1000
	_, err := Project(mp, b, Config{Product: ProductISWL, HorizonMonths: 10})
	if err == nil || !strings.Contains(err.Error(), "PUA cash value rate table") {
		t.Fatalf("got %v, want missing cash value age 45", err)
	}
	b.ISWL.PUACashValueRate = assumptions.Flat(iswlPUATable(0.01))
	projectISWLTest(t, mp, b, 10)
}

// Past terminal age, the rate lookup uses that last attainable age.
func TestISWLPurchaseCoverageLastAgeClamp(t *testing.T) {
	mp := iswlPoint(11, 5000)
	mp.IssueAge = 119
	w := &assumptions.PolicyISWL{InterestSensitiveWholeLife: &assumptions.InterestSensitiveWholeLife{Increase: assumptions.ISWLPaidUpAdditions},
		PUAPurchaseRate:  &assumptions.AgeRates{Name: "terminal purchase", StartAge: 119, Rates: []float64{1}},
		PUACashValueRate: &assumptions.AgeRates{Name: "terminal cash value", StartAge: 119, Rates: []float64{1}}}
	e := &Engine{n: 24}
	if err := e.checkISWLTables(&mp, w, 119); err != nil {
		t.Fatal(err)
	}
	if got := rateUpTo(w.PUAPurchaseRate, 121, 119); got != 1 {
		t.Errorf("terminal rate %v, want 1", got)
	}
}
