//go:build audit

package assets

import (
	"fmt"
	"testing"
)

func TestAuditIVExternalPrincipal(t *testing.T) {
	for _, tc := range []struct {
		name        string
		split       bool
		first, last string
	}{
		{"control", true, "10000,0", "75000,0"},
		{"negative prepayment", true, "15000,-5000", "75000,0"},
		{"negative scheduled", true, "-5000,15000", "75000,0"},
		{"rounding overage", false, "10000,0", "75009,0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fields := []string{"asset_id", "month", "interest"}
			if tc.split {
				fields = append(fields, "scheduled_principal", "prepayment")
			} else {
				fields = append(fields, "principal", "default_loss")
			}
			f := filesFixture{
				external:   "asset_id,par,book_value,market_value\nEXT1,100000,100000,100000\n",
				flowFields: fields,
				flows:      fmt.Sprintf("EXT1,1,0,%s\nEXT1,2,0,15000,0\nEXT1,3,0,%s\n", tc.first, tc.last),
			}
			c, err := f.load(t, nil)
			if err != nil {
				if tc.split && tc.name != "control" {
					t.Logf("invalid split rejected: %v", err)
					return
				}
				t.Fatal(err)
			}
			r, err := Project(c, Options{ValuationDate: c.ValuationDate, Months: 3, Strategy: NoTrades{}})
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("principal %v, prepayment %v, default losses %v", r.Principal, r.Prepayment, r.DefaultLosses)
			if tc.split && (r.Prepayment[0] < 0 || r.Prepayment[0] > r.Principal[0]) {
				t.Errorf("invalid split published")
			}
			if r.DefaultLosses[2] < 0 {
				t.Errorf("principal rounding overage published as a negative credit loss")
			}
		})
	}
}
