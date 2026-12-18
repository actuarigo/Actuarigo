package aoc

import (
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/compile"
)

// spiaOwnBlock moves the mixed fixture's payout annuity line to a block of
// its own, so the general block holds the term and whole life lines.
func spiaOwnBlock(t *testing.T, dir string) {
	t.Helper()
	replaceIn(t, filepath.Join(dir, "valuations", "ifrs17.yaml"), "settings:\n", "settings:\n  ra_mortality_shock: 0.15\n  ra_longevity_shock: 0.2\n  ra_lapse_up_shock: 0.4\n  ra_lapse_down_shock: 0.3\n  ra_expense_shock: 0.1\n")
	replaceIn(t, filepath.Join(dir, "blocks.yaml"), "lines: [term, wl, spia]}", "lines: [term, wl]}\n  - {name: payout_b, entity: ifrs_co, fungibility: pooled, lines: [spia]}")
}

// cohortMeasure is a cohort's fulfillment cash flows and risk adjustment
// at the first close, and F + R at its initial recognition (x).
type cohortMeasure struct{ f, r, x float64 }

// generalCohorts are the first close's cohorts of the general block, by
// label, with the lines each holds. A cohort of contracts issued before
// the close's fiscal year starts fresh at the close, so its x is F + R at
// the close; one issued in it is recognized in the period, and its x is
// F + R net of the cash before the close, which is minus the margin's new
// item (positive: the loss on onerous contracts).
func generalCohorts(t *testing.T, c *csmChain) (map[string]cohortMeasure, map[string]map[string][]string) {
	t.Helper()
	p := c.ps[0]
	ms, ls := map[string]cohortMeasure{}, map[string]map[string][]string{}
	for u, lines := range units(t, p) {
		if !strings.HasPrefix(u, "general/") {
			continue
		}
		m := cohortMeasure{f: scalar(t, p, "ifrs17/fcf_current/unit="+u), r: scalar(t, p, "ifrs17/ra/unit="+u)}
		it, lrc := csmItems(t, p, u), scalar(t, p, "ifrs17/lrc/unit="+u)
		if strings.Split(u, "/")[2] < csmD1[:4] {
			m.x = m.f + m.r
			if !csmNear(lrc, math.Max(0, m.x)) || it[compile.IFRS17LossComponent] != 0 {
				t.Errorf("%s (fresh start): liability %.6f, loss component %.6f; by hand max(0, %.6f), none", u, lrc, it[compile.IFRS17LossComponent], m.x)
			}
		} else {
			m.x = -it[compile.IFRS17CSMNew]
			if !csmNear(it[compile.IFRS17CSMLossOnOnerous], math.Max(0, m.x)) {
				t.Errorf("%s (recognized in the period): loss on onerous contracts %.6f, by hand max(0, %.6f)", u, it[compile.IFRS17CSMLossOnOnerous], m.x)
			}
		}
		ms[u] = m
		ls[u] = lines
	}
	return ms, ls
}

// TestIFRS17CohortsByWholeBlock (IP1 §4, test b): the general block holds
// a term and a whole life line (the payout annuity moved to a block of
// its own), with the risk adjustment's shocks on. By product type each
// cohort holds one product's records; by whole block there is one cohort
// per issue year and profitability, holding both. At initial recognition
// (a fresh start at the first close, or recognition in its period) a
// cohort's liability for remaining coverage is, by hand, max(0, x), x its
// F + R then: the margin takes up a negative x, and a positive one is the
// loss (a fresh start's, not onerous, is left in the liability without a
// margin). The fulfillment cash flows and the cash before the close add up
// over the products of an issue year and profitability exactly (each is
// measured contract by contract); the risk adjustment does not, as it
// diversifies over the products a cohort holds (never above their sum).
// So the block's total liability at initial recognition by whole block
// less its total by product type is, key by key, max(0, sum of x) less
// the sum of max(0, x) (what netting one product's loss against another's
// margin explains) plus max(0, x by whole block) less max(0, sum of x)
// (what the risk adjustment's diversification explains).
func TestIFRS17CohortsByWholeBlock(t *testing.T) {
	byProduct := newCSMChainWith(t, false, 1, spiaOwnBlock)
	byProduct.closes(t, csmClose{date: csmD1})
	whole := newCSMChainWith(t, false, 1, func(t *testing.T, dir string) {
		spiaOwnBlock(t, dir)
		replaceIn(t, filepath.Join(dir, "valuations", "ifrs17.yaml"), "ifrs17:\n", "ifrs17:\n  blocks:\n    general: {cohorts_by: whole_block}\n")
	})
	whole.closes(t, csmClose{date: csmD1})
	pm, pl := generalCohorts(t, byProduct)
	wm, wl := generalCohorts(t, whole)
	product := map[string]string{"term": "term", "wl": "whole_life"}

	// key is a cohort's issue year and profitability.
	key := func(u string) string {
		parts := strings.Split(u, "/")
		if len(parts) != 5 {
			t.Fatalf("%s: not block/product/issue year/profitability/entity", u)
		}
		return parts[2] + "/" + parts[3]
	}
	type sums struct{ f, r, x, initial float64 }
	pt := map[string]*sums{}
	products := map[string]map[string]bool{}
	for u, lines := range pl {
		if len(lines) != 1 {
			t.Errorf("by product type, %s holds lines %v", u, slices.Sorted(maps.Keys(lines)))
			continue
		}
		for l := range lines {
			if want := "general/" + product[l] + "/"; !strings.HasPrefix(u, want) {
				t.Errorf("by product type, %s holds line %s: want %s…", u, l, want)
			}
		}
		k, m := key(u), pm[u]
		if pt[k] == nil {
			pt[k], products[k] = &sums{}, map[string]bool{}
		}
		pt[k].f, pt[k].r, pt[k].x, pt[k].initial = pt[k].f+m.f, pt[k].r+m.r, pt[k].x+m.x, pt[k].initial+math.Max(0, m.x)
		products[k][strings.Split(u, "/")[1]] = true
	}
	if len(wm) != len(pt) {
		t.Errorf("by whole block %d cohorts, issue years and profitabilities by product type %d", len(wm), len(pt))
	}
	var ptTotal, wbTotal, netting, diversification float64
	mixed, diversified := 0, 0
	for _, u := range slices.Sorted(maps.Keys(wm)) {
		if !strings.HasPrefix(u, "general/"+reporting.IFRS17WholeBlock+"/") {
			t.Errorf("by whole block, %s is not labeled the whole block's", u)
		}
		k, m := key(u), wm[u]
		s := pt[k]
		if s == nil {
			t.Errorf("%s: no cohort of its issue year and profitability by product type", u)
			continue
		}
		// The risk adjustment's diversification over the products: the
		// one difference in x that is not a sum of the products'.
		div := m.r - s.r
		if !csmNear(m.f, s.f) || !csmNear(m.x, s.x+div) || div > 1e-6 {
			t.Errorf("%s: F %.6f R %.6f x %.6f; the product cohorts' sums %.6f, %.6f, %.6f (diversification %.6f, never above zero)", u, m.f, m.r, m.x, s.f, s.r, s.x, div)
		}
		if div < -1e-6 {
			diversified++
		}
		net := math.Max(0, s.x) - s.initial
		if len(products[k]) > 1 && net != 0 {
			mixed++
		}
		netting += net
		diversification += math.Max(0, m.x) - math.Max(0, s.x)
		ptTotal += s.initial
		wbTotal += math.Max(0, m.x)
		for l := range wl[u] {
			if _, ok := product[l]; !ok {
				t.Errorf("%s holds line %s, not the general block's", u, l)
			}
		}
	}
	if !csmNear(wbTotal-ptTotal, netting+diversification) {
		t.Errorf("whole block %.6f less by product type %.6f: %.6f; by hand netting %.6f and diversification %.6f", wbTotal, ptTotal, wbTotal-ptTotal, netting, diversification)
	}
	if mixed == 0 {
		t.Fatal("no issue year and profitability nets one product's loss against another's margin: the netting is not exercised")
	}
	if diversified == 0 {
		t.Fatal("the risk adjustment does not diversify over the products: the shocks are not exercised")
	}
	t.Logf("at initial recognition: whole block %.2f, by product type %.2f; netting %.2f over %d issue years and profitabilities, the risk adjustment's diversification %.2f", wbTotal, ptTotal, netting, mixed, diversification)
}

// TestIFRS17TwoLinesShareCohorts (IP1 §4, test c): a second whole life
// line in the general block, on a copy of the first's records (ids
// renamed, ids being per line), shares the first's cohorts: by product
// type a cohort is the block's, the product's, the issue year's and the
// profitability's, whichever line its records are on.
func TestIFRS17TwoLinesShareCohorts(t *testing.T) {
	c := newCSMChainWith(t, false, 1, func(t *testing.T, dir string) {
		raw, err := os.ReadFile(filepath.Join(dir, "inforce", "wl.csv"))
		if err != nil {
			t.Fatal(err)
		}
		var b strings.Builder
		for i, ln := range strings.Split(strings.TrimRight(string(raw), "\n"), "\n") {
			if i > 0 && !strings.HasPrefix(ln, "#") {
				ln = "X" + ln
			}
			b.WriteString(ln + "\n")
		}
		write(t, filepath.Join(dir, "inforce", "wl2.csv"), b.String())
		replaceIn(t, filepath.Join(dir, "projection.yaml"), "  - name: spia\n", "  - name: wl2\n    product: whole_life\n    inforce: inforce/wl2.csv\n    inforce_layout: inforce/life_layout.yaml\n    assumptions: assumptions/wl.yaml\n  - name: spia\n")
		replaceIn(t, filepath.Join(dir, "blocks.yaml"), "lines: [term, wl, spia]}", "lines: [term, wl, wl2, spia]}")
	})
	c.closes(t, csmClose{date: csmD1})
	shared := 0
	us := units(t, c.ps[0])
	for _, u := range sortedUnits(us) {
		lines := us[u]
		w1, w2 := lines["wl"], lines["wl2"]
		if len(w1) == 0 && len(w2) == 0 {
			continue
		}
		renamed := make([]string, len(w1))
		for i, id := range w1 {
			renamed[i] = "X" + id
		}
		if !slices.Equal(slices.Sorted(slices.Values(renamed)), slices.Sorted(slices.Values(w2))) || len(lines) != 2 {
			t.Errorf("%s: whole life records %v, the second line's %v (lines %v)", u, w1, w2, slices.Sorted(maps.Keys(lines)))
			continue
		}
		shared++
	}
	if shared == 0 {
		t.Fatal("no whole life cohort")
	}
}
