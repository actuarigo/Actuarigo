//go:build audit

package aoc

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAuditIFRS17NoCoinsuranceServiceBeforeEffectiveDate(t *testing.T) {
	c := newCSMChainWith(t, false, 1, func(t *testing.T, dir string) {
		f := filepath.Join(dir, "reinsurance", "coins_50.yaml")
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		write(t, f, string(raw)+"    effective: 2026-05-01\n")
	})
	p1 := c.close(t, csmClose{date: csmD1})
	p2 := c.close(t, csmClose{date: csmD2, edit: rolledInforce(3)})
	hu, _ := heldUnit(t, p1)
	id := "ifrs17/held_fcf_locked/unit=" + hu
	units := path(t, p1, id+"/cu_future")
	claims := path(t, p1, id+"/claims")
	if len(units) <= 4 || len(claims) <= 4 || claims[4] <= 0 {
		t.Fatal("the fixture must provide recoveries starting in May")
	}
	// February, March and April precede the treaty's May 1 effective
	// date. For each month the covered quantity is 0 times the gross
	// face still in force. Therefore the three months' total is 0,
	// and margin recognized for these months is margin × 0/(0+future
	// units) = 0 (IFRS 17 66(e) and B119).
	for m := 1; m <= 3; m++ {
		if claims[m] != 0 {
			t.Fatalf("month %d: recoveries before coverage = %.6f, want 0", m, claims[m])
		}
		if units[m] != 0 {
			t.Errorf("month %d: coverage units before coverage = %.6f, want 0", m, units[m])
		}
	}
	if got := heldItems(t, p2, hu)["release"]; !csmNear(got, 0) {
		t.Errorf("margin recognized in February–April = %.6f, want 0", got)
	}
}

func TestAuditIFRS17CloseAfterTreatyDate(t *testing.T) {
	for _, event := range []string{"effective", "recapture_date"} {
		t.Run(event, func(t *testing.T) {
			c := newCSMChainWith(t, false, 1, func(t *testing.T, dir string) {
				f := filepath.Join(dir, "reinsurance", "coins_50.yaml")
				raw, err := os.ReadFile(f)
				if err != nil {
					t.Fatal(err)
				}
				write(t, f, string(raw)+"    "+event+": 2026-03-01\n")
			})
			c.close(t, csmClose{date: csmD1})
			// At April 30 every future projection month is after March 1.
			// The original 50% share therefore applies in every covered
			// month if March 1 is the start, or 0% applies in every
			// future month if it is the recapture. The historic date
			// fixes the share instead of preventing its calculation.
			p := c.close(t, csmClose{date: csmD2, edit: rolledInforce(3)})
			hu, _ := heldUnit(t, p)
			want := 0.0
			if event == "effective" {
				for _, u := range underlyingOf(t, p, heldLine) {
					want += 0.5 * scalar(t, p, "ifrs17/fcf_current/unit="+u+"/claims")
				}
			}
			if got := scalar(t, p, "ifrs17/held_fcf_current/unit="+hu+"/claims"); !csmNear(got, want) {
				t.Errorf("present value of death recoveries = %.6f, want %.6f", got, want)
			}
		})
	}
}
