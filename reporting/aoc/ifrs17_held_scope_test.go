package aoc

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/actuarigo/actuarigo/reporting/compile"
)

// Reinsurance held under a treaty with a start date that covers only the
// in-force or only new business (ACT-269). The held group's records are
// the ones the projection cedes, by issue date against the treaty's: the
// coinsured term deal's treaty takes effect May 15, 2025, so C09, issued
// May 1, is existing business. The present values, the risk adjustment, the
// CSM and its release are worked by hand from the projections' ceded
// columns (heldSum), and the two scopes' recoveries and units add to the
// quota share of every policy's.
func TestIFRS17HeldDatedScope(t *testing.T) {
	const hu = "held/coins_term_50/2025/ifrs_co"
	added := [2]map[string]float64{{}, {}} // both scopes' held values
	gross := [2]map[string]float64{{}, {}} // the policies' own, each scope's chain
	for _, scope := range []string{"inforce_only", "new_business_only"} {
		c := newCSMChain(t, false, func(t *testing.T, dir string) {
			f := filepath.Join(dir, "reinsurance", "coins_50.yaml")
			raw, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			write(t, f, string(raw)+"    effective: 2025-05-15\n    applies_to: "+scope+"\n")
		})
		var want []string
		for _, r := range csvRows(t, filepath.Join(c.dir, "inforce", "term_coins.csv")) {
			if (r["issue_date"] < "2025-05-15") == (scope == "inforce_only") {
				want = append(want, r["id"]+"@"+coinsTreaty)
			}
		}
		if c09 := slices.Contains(want, "C09@"+coinsTreaty); len(want) == 0 || c09 != (scope == "inforce_only") {
			t.Fatalf("%s: %v does not exercise a policy issued in the start month before the start date", scope, want)
		}
		slices.Sort(want)
		c.closes(t, csmClose{date: csmD1}, csmClose{date: csmD2, edit: rolledInforce(3)})
		lockedAtIR := marketCurve(t, c, csmD1)
		for k, p := range c.ps {
			u, lines := heldUnit(t, p)
			ids := slices.Sorted(slices.Values(lines[heldLine]))
			if u != hu || len(lines) != 1 || !slices.Equal(ids, want) {
				t.Fatalf("%s %s: held group %s of %v, want %s of %v", scope, p.Date, u, lines, hu, want)
			}
			cur := marketCurve(t, c, p.Date)
			var locked handDiscounts = handFlat(lockedAtIR)
			if k > 0 {
				locked = handRolled(lockedAtIR, 3)
			}
			hc, by := heldSum(t, c, k, "base", handFlat(cur).d, 0)
			hl, _ := heldSum(t, c, k, "base", locked.d, 0)
			// The 2025 group holds policies of both scopes, so its units are
			// each covered policy's (dated cover), not the recoveries' share
			// of the group's: taken from the close here and checked below,
			// the two scopes adding to half of every policy's.
			hc["cu_future"] = scalar(t, p, "ifrs17/held_fcf_current/unit="+hu+"/cu_future")
			hl["cu_future"] = scalar(t, p, "ifrs17/held_fcf_locked/unit="+hu+"/cu_future")
			for _, part := range []string{"claims", "premiums", "expenses", "cu_future"} {
				if hc[part] <= 0 {
					t.Fatalf("%s %s: %s %.6f: the test does not exercise it", scope, p.Date, part, hc[part])
				}
			}
			checkHeldFCF(t, p, "ifrs17/held_fcf_current/unit="+hu, hc)
			checkHeldFCF(t, p, "ifrs17/held_fcf_locked/unit="+hu, hl)
			ra, _ := heldRAHand(t, c, k, handFlat(cur).d)
			if v := scalar(t, p, "ifrs17/held_ra/unit="+hu); !nearRel(v, ra) {
				t.Errorf("%s %s: risk adjustment %.6f, by hand %.6f", scope, p.Date, v, ra)
			}
			for _, part := range []string{"claims", "cu_future"} {
				added[k][part] += hc[part]
				gross[k][part] = 0
				for _, g := range underlyingOf(t, p, heldLine) {
					gross[k][part] += scalar(t, p, "ifrs17/fcf_current/unit="+g+"/"+part)
				}
			}
			it := heldItems(t, p, hu)
			if k == 0 {
				// Initial recognition: −(F + R) plus the loss recovered.
				recovered := 0.0
				for g, h := range by {
					recovered += h.share * csmItems(t, p, g)["loss_on_onerous"]
				}
				if w := -(hl["fcf_pv"] + ra) + recovered; csmNear(w, 0) || !csmNear(it[compile.IFRS17CSMPart], w) {
					t.Errorf("%s: initial held CSM %.6f, by hand %.6f", scope, it[compile.IFRS17CSMPart], w)
				}
				continue
			}
			// The release (B119): the prior close's units of the three
			// months over those and the units still to come.
			provided := sumPath(path(t, c.ps[0], "ifrs17/held_fcf_locked/unit="+hu+"/cu_future"), 3)
			before := it[compile.IFRS17CSMPart] + it["release"]
			w := before * provided / (provided + hl["cu_future"])
			if provided <= 0 || csmNear(w, 0) || !csmNear(it["release"], w) {
				t.Errorf("%s: held release %.6f, by hand %.6f (provided %.6f of %.6f)", scope, it["release"], w, provided, provided+hl["cu_future"])
			}
		}
	}
	for k := range 2 {
		for part, sum := range added[k] {
			if w := 0.5 * gross[k][part]; !nearRel(sum, w) {
				t.Errorf("close %d %s: the two scopes add to %.6f, want %.6f, half of every policy's", k+1, part, sum, w)
			}
		}
	}
}
