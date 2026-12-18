package reserves

import (
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

func TestAuditModel830TabularCostYearBalance(t *testing.T) {
	// §6C and A-830 ¶¶12,23: with a $12 annual tabular cost and one
	// month elapsed, the remaining 11/12 of the annual cost is $11.
	// At eleven months, the remaining 1/12 is $1.
	mp := xxxPoint(t, []float64{0, 100})
	value := &xxxValues{st: &stream{K: 12}, cost: []float64{0, 12}}
	held := make([]float64, 13)
	value.floor(&mp, usStatTiming{convention: timingMean}, held)
	check(t, "month 1 mean floor", held[1], 11, 1e-12)
	check(t, "month 11 mean floor", held[11], 1, 1e-12)
}

func TestAuditModel830TabularCostUltimateMortality(t *testing.T) {
	mp := xxxPoint(t, []float64{0, 1, 10, 10})
	mp.IssueDate = date(t, "2004-01-01")
	file := lifeBasisFile(t, projection.ProductTerm, "../tables/USA_Mortality/2001_cso_anb.csv", "0", "crvm", "")
	b, err := loadUSStatBasis(file)
	if err != nil {
		t.Fatal(err)
	}
	pb, err := b.resolve(projection.ProductTerm, &mp)
	if err != nil {
		t.Fatal(err)
	}
	v, err := xxxValuation(&mp, pb, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	// Model 830 §6C and A-830 ¶¶12 and 23, as amended from 2004.
	// 2001 CSO ANB M/NS at attained age 40 is .00146 ultimate,
	// so $1,000 times .00146 at 0% is a tabular cost of $1.46.
	// The year-1 select q of .00073 is not the tabular-floor rate.
	check(t, "issue-year tabular cost", v.cost[1], 1.46, 1e-9)
}

func TestModel830MinimumKeepsSection7Scope(t *testing.T) {
	mp := xxxPoint(t, []float64{0, 100})
	v := &xxxValues{st: &stream{K: 12}, cost: []float64{0, 12}, section7: true}
	held := make([]float64, 13)
	v.floor(&mp, usStatTiming{convention: timingMean}, held)
	check(t, "existing Section 7 mean floor, month 1", held[1], 6, 1e-12)
	check(t, "existing Section 7 mean floor, month 11", held[11], 6, 1e-12)
}

func TestModel830FloorRecognizesPaidOpeningInstallment(t *testing.T) {
	// January 1 issue, quarterly premium, $120 first-year tabular
	// cost. At the end of June the July 1 installment is still due.
	// After it is paid the policy covers the next three monthly
	// periods: $120 × 3/12 = $30. October's future due date is
	// still valued before its premium. Use the model's monthly grid.
	mp := xxxPoint(t, []float64{0, 100, 100})
	mp.IssueDate, mp.PremiumMode = date(t, "2004-01-01"), projection.Quarterly
	v := &xxxValues{st: &stream{K: 24}, cost: []float64{0, 120, 240}}
	for _, tc := range []struct {
		close       string
		month, paid int
		want        float64
	}{
		{"2004-06-30", 6, 6, 0},
		{"2004-07-15", 6, 7, 30},
		{"2005-01-15", 12, 13, 60},
	} {
		close := date(t, tc.close)
		mp.DurationMonths = projection.ValuationDuration(mp.IssueDate, close)
		mp.PaidMonths = projection.ValuationPaidMonths(mp.IssueDate, close)
		if mp.DurationMonths != tc.month || mp.PaidMonths != tc.paid {
			t.Fatalf("%s: duration %d, paid months %d", tc.close, mp.DurationMonths, mp.PaidMonths)
		}
		held := make([]float64, 25)
		v.floor(&mp, usStatTiming{convention: timingInterpolated}, held)
		check(t, tc.close, held[tc.month], tc.want, 1e-12)
		check(t, "future quarterly date still before premium", held[15], 0, 1e-12)
	}
}

func TestModel830PaidToDateThroughEngine(t *testing.T) {
	// Male nonsmoker, age 40 in the 2017 CSO table at issue:
	// q = .00020. At 0% the $100,000 death benefit costs $20
	// over policy year 1. The same quarterly contract holds
	// $20/12 with one month left, zero immediately before the
	// next installment, and $20 × 3/12 after paying it.
	mp := term40(2)
	mp.ID, mp.IssueDate, mp.Face, mp.PremiumMode = "paid-quarter", date(t, "2000-01-01"), 100_000, projection.Quarterly
	mp.Sex, mp.PolicyCount, mp.ModalPremium = assumptions.Male, 1, 500
	for _, tc := range []struct {
		date          string
		elapsed, paid int
		want          float64
	}{
		{"2000-05-31", 5, 5, 20.0 / 12},
		{"2000-06-30", 6, 6, 0},
		{"2000-07-15", 6, 7, 5},
	} {
		r := statEngineHorizonAt(t, projection.ProductTerm, "0", methodCRVM, "timing: terminal_interpolated", "", 2, date(t, tc.date), mp)
		got := r.Summary.ModelPoint
		if got.DurationMonths != tc.elapsed || got.PaidMonths != tc.paid {
			t.Fatalf("%s: duration %d, paid %d", tc.date, got.DurationMonths, got.PaidMonths)
		}
		check(t, tc.date+" opening reserve", r.Summary.OpeningReserve, tc.want, 1e-9)
	}
}
