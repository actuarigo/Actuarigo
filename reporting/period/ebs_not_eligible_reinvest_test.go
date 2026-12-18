package period

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestEBSNotEligibleReinvestmentHeldInCash (LIM-EBS-004, owner 2026-12-02
// group 28): when every purchase template is marked not eligible, the SBA
// projection buys nothing, the requirement moves, and the close's
// information says once that the reinvestment is held in cash.
func TestEBSNotEligibleReinvestmentHeldInCash(t *testing.T) {
	ref := givenRun(t, nil)
	p, run := sbaAuditPeriod(t, func(dir string) {
		f := filepath.Join(dir, "assets/strategy.yaml")
		raw := readText(t, f)
		if strings.Count(raw, "rating: A}") != 3 {
			t.Fatal("expected exactly three purchase templates")
		}
		write(t, f, strings.ReplaceAll(raw, "rating: A}", "rating: A, sba_category: not_eligible}"))
	})
	r := reportResult(t, run.Report, givenSBA)
	if r.Solve == nil || r.Solve.Result == nil {
		t.Fatal("asset path unavailable")
	}
	for m, par := range r.Solve.Result.Purchases {
		if par != 0 {
			t.Fatalf("month %d buys %.2f of assets marked not eligible", m+1, par)
		}
	}
	probe := readGivenClose(t, p, run)
	if slices.Equal(ref.values, probe.values) {
		t.Errorf("holding the reinvestment in cash leaves the BEL unchanged at %.2f", ref.bel)
	}
	if n := strings.Count(probe.info, "reinvestment is held in cash where the strategy buys assets marked not eligible"); n != 1 {
		t.Errorf("want the held-in-cash note once in the requirements file, found %d:\n%s", n, probe.info)
	}
}
