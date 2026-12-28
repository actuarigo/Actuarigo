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
	// The April close projects the first three months of service. Check
	// B119 against the gross benefits, independent of held recoveries.
	provided := 0.0
	may := path(t, p2, id+"/cu_future")
	for m := 1; m <= 3; m++ {
		want := 0.0
		for _, u := range underlyingOf(t, p2, heldLine) {
			want += 0.5 * path(t, p2, "ifrs17/fcf_locked/unit="+u+"/cu_future")[m]
		}
		if want <= 0 || !csmNear(may[m], want) {
			t.Errorf("service month %d: units %.6f, want %.6f", m, may[m], want)
		}
		provided += want
	}
	p3 := c.close(t, csmClose{date: csmD3, edit: rolledInforce(3)})
	future := 0.0
	for _, u := range underlyingOf(t, p3, heldLine) {
		future += 0.5 * scalar(t, p3, "ifrs17/fcf_locked/unit="+u+"/cu_future")
	}
	if got := scalar(t, p3, id+"/cu_future"); !csmNear(got, future) {
		t.Errorf("July future units %.6f, want %.6f", got, future)
	}
	it := heldItems(t, p3, hu)
	before := heldItems(t, p2, hu)["csm"] + it["accretion"] + it["new"] + it["model_setup"] +
		it["experience"] + it["non_economic"] + it["loss_on_onerous"] - it["lc_reversal"]
	want := before * provided / (provided + future)
	t.Logf("May–July provided %.6f, future %.6f, before release %.6f, release %.6f", provided, future, before, it["release"])
	if csmNear(want, 0) || !csmNear(it["release"], want) {
		t.Errorf("May–July margin recognized %.6f, want %.6f", it["release"], want)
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
			jan := c.close(t, csmClose{date: csmD1})
			group, _ := heldUnit(t, jan)
			held := path(t, jan, "ifrs17/held_fcf_locked/unit="+group+"/cu_future")
			for m := 1; m <= 3; m++ {
				want := 0.0
				if (event == "effective") == (m >= 2) {
					for _, u := range underlyingOf(t, jan, heldLine) {
						want += 0.5 * path(t, jan, "ifrs17/fcf_locked/unit="+u+"/cu_future")[m]
					}
				}
				if !csmNear(held[m], want) {
					t.Errorf("January projection month %d: units %.6f, want %.6f", m, held[m], want)
				}
			}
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
