package assets

import (
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// The asset portfolio's months (monthOf, addMonths) are the liability
// projection's period starts, for every valuation date in a year: assets
// can't import projection, so the two calendars are kept apart and checked
// here (SPEC_F2c).
func TestAssetMonthsMatchPeriodStarts(t *testing.T) {
	const n = 30
	for val := date("2027-01-01"); val.Year() == 2027; val = val.AddDate(0, 0, 1) {
		e, err := projection.NewEngine(&assumptions.Basis{}, projection.Config{Product: projection.ProductWholeLife, HorizonMonths: n, ValuationDate: val})
		if err != nil {
			t.Fatal(err)
		}
		starts := e.PeriodStarts()
		start := val.AddDate(0, 0, 1)
		for k, s := range starts {
			if got := addMonths(start, k); !got.Equal(s) {
				t.Fatalf("valuation %s: addMonths(start, %d) = %s, period start %s", val.Format(yamlx.DateLayout), k, got.Format(yamlx.DateLayout), s.Format(yamlx.DateLayout))
			}
			if got := monthOf(val, s); got != k+1 {
				t.Fatalf("valuation %s: monthOf(%s) = %d, want %d", val.Format(yamlx.DateLayout), s.Format(yamlx.DateLayout), got, k+1)
			}
			if k > 0 {
				if last := s.AddDate(0, 0, -1); monthOf(val, last) != k {
					t.Fatalf("valuation %s: monthOf(%s) = %d, want %d", val.Format(yamlx.DateLayout), last.Format(yamlx.DateLayout), monthOf(val, last), k)
				}
			}
		}
	}
}
