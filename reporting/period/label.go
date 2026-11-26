package period

import (
	"fmt"
	"time"

	"github.com/actuarigo/actuarigo/projection"
)

// Label is a valuation date's quarter on a fiscal calendar ending on
// yearEnd (MM-DD): "2026 Q3" on a calendar year (12-31), else
// "FY<year the fiscal year ends in> Q<n>" ("FY2027 Q2" for 2026-09-30 with
// a 03-31 year end: FY2027 runs Apr 2026 to Mar 2027, VB01_12e). The year
// is named by projection.FiscalYear, the function unit issue_year: fiscal
// labels use. The quarter is the one the date's month falls in, counted
// from the month after the year end's.
func Label(date time.Time, yearEnd string) (string, error) {
	ye, err := time.Parse("01-02", yearEnd)
	if err != nil {
		return "", fmt.Errorf("year end %q: MM-DD", yearEnd)
	}
	end := int(ye.Month())
	m := int(date.Month())
	into := (m-end-1+12)%12 + 1 // 1..12: months into the fiscal year
	q := (into + 2) / 3
	if end == 12 {
		return fmt.Sprintf("%d Q%d", date.Year(), q), nil
	}
	// The year end's month belongs wholly to the year it ends, as the
	// quarter does: the first of the date's month is named.
	first := time.Date(date.Year(), date.Month(), 1, 0, 0, 0, 0, time.UTC)
	fy := projection.FiscalYear(first, projection.MonthDay{Month: ye.Month(), Day: ye.Day()})
	return fmt.Sprintf("FY%d Q%d", fy, q), nil
}
