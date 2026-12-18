package reserves

import (
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// The Model 585 guaranteed basis on a premium load split at the record's
// target premium (review of walk finding 43): a 6% current load with
// maximums of 8% up to the target and 7% above it charges the guaranteed
// fund 8% on the premium up to the target and 7% on the rest (the
// engine's split, projection.TargetCommissions), never 0. A part with no
// maximum counts at its current rate; a split current load with no
// maximum, at its own parts.
func TestUSStatULGuaranteedSplitLoad(t *testing.T) {
	abs, err := filepath.Abs("../testdata/us_stat/fixture_ulsg.yaml")
	if err != nil {
		t.Fatal(err)
	}
	mp := ulsgPoint(t) // target premium 2,400
	const prem = 3000.0
	for name, c := range map[string]struct {
		charges string
		want    float64 // the load on the year's premium of 3,000
	}{
		"split maximums over a 6% load": {"    premium_load_by_policy_year: [0.06]\n    guaranteed:\n      premium_load_by_policy_year: ~\n" +
			"      premium_load_up_to_target_by_policy_year: [0.08]\n      premium_load_excess_by_policy_year: [0.07]\n", 2400*0.08 + 600*0.07},
		"one part's maximum, the other at its current rate": {"    premium_load_by_policy_year: [0.06]\n    guaranteed:\n      premium_load_by_policy_year: ~\n" +
			"      premium_load_excess_by_policy_year: [0.07]\n", 2400*0.06 + 600*0.07},
		"split maximums over a split load": {"    premium_load_by_policy_year: ~\n    premium_load_up_to_target_by_policy_year: [0.05]\n    premium_load_excess_by_policy_year: [0.03]\n" +
			"    guaranteed:\n      premium_load_by_policy_year: ~\n      premium_load_up_to_target_by_policy_year: [0.08]\n      premium_load_excess_by_policy_year: [0.07]\n", 2400*0.08 + 600*0.07},
		"a split load, no load maximum": {"    premium_load_by_policy_year: ~\n    premium_load_up_to_target_by_policy_year: [0.05]\n    premium_load_excess_by_policy_year: [0.03]\n" +
			"    guaranteed:\n      premium_load_by_policy_year: ~\n", 2400*0.05 + 600*0.03},
		"a single maximum": {"    premium_load_by_policy_year: [0.06]\n    guaranteed:\n      premium_load_by_policy_year: [0.09]\n", prem * 0.09},
	} {
		p := filepath.Join(t.TempDir(), "split.yaml")
		body := "format_version: 2\n\nextends: " + abs + "\nuniversal_life:\n  charges:\n" + c.charges
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		b, err := loadFixture(t, p)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		pb, err := b.For(mp.Policy())
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		g, err := ulGuaranteedBasis(pb.UniversalLife, &mp, 3, mp.Face)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		// The fund over year 1 from 0, against the same roll with the load
		// given as one rate on the whole premium.
		flat := *g
		flat.split, flat.load = nil, []float64{c.want / prem}
		got, want := g.roll(0, prem, 0), flat.roll(0, prem, 0)
		if c.want == 0 || math.Abs(got-want) > 1e-9*math.Max(1, math.Abs(want)) {
			t.Errorf("%s: the guaranteed fund after year 1 %v, want %v (a load of %v)", name, got, want, c.want)
		}
		if g.split == nil && name != "a single maximum" {
			t.Errorf("%s: the load is not split", name)
		}
	}
	// The engine's split on an annual premium: up to the target, then above.
	s := projection.TargetCommissions{Target: 2400, UpToTarget: []float64{0.08}, Excess: []float64{0.07}}
	if got := s.YearAmount(1, prem); math.Abs(got-234) > 1e-9 {
		t.Errorf("YearAmount %v, want 234", got)
	}
	if got := s.YearAmount(2, 1000); math.Abs(got-80) > 1e-9 {
		t.Errorf("YearAmount below the target %v, want 80", got)
	}
}
