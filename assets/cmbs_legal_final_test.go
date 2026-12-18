package assets

import (
	"fmt"
	"strings"
	"testing"
)

// A CMBS tranche's balloon extension ends on or before its legal final
// date: a legal final after the extended maturity leaves the extension as
// it is; one inside the extension pays as scheduled up to it and the rest
// on it, on a payment date or between them; one on the window end leaves
// no room to extend.
func TestCMBSLegalFinalCapsExtension(t *testing.T) {
	for _, tc := range []struct {
		name   string
		months int             // extension.months
		legal  int             // months after the valuation date; 0 blank
		want   map[int]float64 // principal by month (from 1) after the window end
	}{
		{"blank", 6, 0, map[int]float64{15: 125000, 18: 125000}},
		{"after the extended maturity", 6, 24, map[int]float64{15: 125000, 18: 125000}},
		{"at the first extended payment", 6, 15, map[int]float64{15: 250000}},
		{"on a later payment date", 12, 18, map[int]float64{15: 62500, 18: 187500}},
		{"between payment dates", 12, 17, map[int]float64{15: 62500, 17: 187500}},
		{"on the window end", 6, 12, map[int]float64{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			row := strings.Split(strings.TrimSpace(cmbsTranche("S1", "cmbs", "fixed")), ",")
			if tc.legal > 0 {
				row[12] = addMonths(poolVal, tc.legal).Format("2006-01-02")
			}
			c, err := loadCMBS(t, fmt.Sprintf("extension: {trigger: 0, share: 1, months: %d}\n", tc.months), stepRates(0.05), strings.Join(row, ",")+"\n")
			if err != nil {
				t.Fatal(err)
			}
			r := projectExt(t, c, 24, nil)
			total := 0.
			for k, p := range r.Principal {
				total += p
				if month := k + 1; month > 12 && !near(p, tc.want[month], 1e-9) {
					t.Errorf("month %d principal %v, want %v", month, p, tc.want[month])
				}
			}
			if !near(total, 1e6, 1e-10) {
				t.Errorf("principal paid %v, want the par 1000000", total)
			}
		})
	}
}
