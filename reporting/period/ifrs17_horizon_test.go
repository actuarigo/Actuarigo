package period

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestIFRS17HorizonNotice: an IFRS 17 valuation whose horizon is shorter
// than its business runs says, once per product, that business remains
// at the horizon, as an ordinary projection on the same data says (audit
// 2026-12-10, 18). The close projects each product only in its cohorts:
// the notice adds the cohorts' policies up, so the share is the
// product's. No number moves.
func TestIFRS17HorizonNotice(t *testing.T) {
	model, _, dir := ifrs17Fixture(t, "")
	vpath := filepath.Join(dir, "valuations", "ifrs17.yaml")
	vtext := readText(t, vpath)
	if !strings.Contains(vtext, "horizon_years: 15\n") {
		t.Fatal("the valuation's horizon moved")
	}
	write(t, vpath, strings.Replace(vtext, "horizon_years: 15\n", "horizon_years: 1\n", 1))
	_, p, run := ifrs17Close(t, model)
	if len(run.Open) > 0 || len(run.Failed) > 0 {
		t.Fatalf("open %v failed %v", run.Open, run.Failed)
	}
	re := regexp.MustCompile(`^(\w+): ([0-9.]+)% of policies are still in force at the horizon, 31 Jan 2027`)
	shares := map[string]float64{}
	for _, l := range ifrs17Requirements(t, p).Information {
		if !strings.Contains(l, "still in force at the horizon") {
			continue
		}
		m := re.FindStringSubmatch(l)
		if m == nil {
			t.Errorf("the horizon line %q", l)
			continue
		}
		if _, twice := shares[m[1]]; twice {
			t.Errorf("%s: the horizon said twice", m[1])
		}
		var x float64
		fmt.Sscan(m[2], &x)
		shares[m[1]] = x
	}
	// Whole life and the payout annuity run for decades: most of their
	// policies are in force a year on, whatever their cohorts.
	for _, line := range []string{"wl", "spia"} {
		if s, ok := shares[line]; !ok || s < 50 || s > 100 {
			t.Errorf("%s: share at the horizon %v (said %v), want most of the product's policies", line, s, ok)
		}
	}
}
