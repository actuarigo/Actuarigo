package projection

import (
	"fmt"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// BenchmarkSPIAProjection measures the payout projection itself, with a
// reused cash-flow buffer. The unrated case exercises the ordinary SPIA path.
func BenchmarkSPIAProjection(b *testing.B) {
	var csv strings.Builder
	csv.WriteString("attained_age,rate\n")
	for age := 0; age <= 120; age++ {
		fmt.Fprintf(&csv, "%d,%g\n", age, float64(age)/1000)
	}
	table, err := assumptions.ReadSelectUltimateCSV("benchmark", strings.NewReader(csv.String()))
	if err != nil {
		b.Fatal(err)
	}
	defer SetVerifyWrittenSets(verifyWritten.Load())
	SetVerifyWrittenSets(false)
	for _, method := range []assumptions.MonthlyMethod{assumptions.Exponential, assumptions.UDD} {
		for _, rating := range []string{"unrated", "fixed", "graded"} {
			b.Run(string(method)+"/"+rating, func(b *testing.B) {
				basis := basisWith(table)
				basis.MortalityMonthly = method
				mp := spia(AnnuityLife, 0, 0)
				mp.IssueAge = 70
				if rating != "unrated" {
					mp.Annuity.RatedYears = 5
				}
				if rating == "graded" {
					basis.MortalityRatedAgeGradeOff = assumptions.FlatRatedAgeGradeOff(&assumptions.RatedAgeGradeOff{StartAge: 80, EndAge: 90})
				}
				e, err := NewEngine(basis, Config{Product: ProductSPIA, HorizonMonths: 600})
				if err != nil {
					b.Fatal(err)
				}
				cf := e.NewCashFlows()
				if _, err := e.ProjectInto(mp, cf); err != nil {
					b.Fatal(err)
				}
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					if _, err := e.ProjectInto(mp, cf); err != nil {
						b.Fatal(err)
					}
				}
				b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N*e.Months()), "ns/policy-month")
			})
		}
	}
}
