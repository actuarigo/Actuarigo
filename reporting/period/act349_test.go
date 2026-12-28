package period

import (
	"context"
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"testing"
)

// cededWholeLife is entity a's first close at the 3-year horizon
// (shortened) with the whole life block a_wl coinsured by one treaty per
// quota share, every treaty on the same allowances; no share, no treaty.
func cededWholeLife(t *testing.T, shares ...string) (*Period, *RunResult) {
	t.Helper()
	return cededWholeLifeElecting(t, "", shares...)
}

// cededWholeLifeElecting is cededWholeLife with the VM-20 elections given
// (a YAML map; "" none).
func cededWholeLifeElecting(t *testing.T, elections string, shares ...string) (*Period, *RunResult) {
	t.Helper()
	m, dir := twoEntities(t)
	shortened(t, dir)
	if len(shares) > 0 {
		treaties := "format_version: 2\ntreaties:\n"
		for i, q := range shares {
			treaties += fmt.Sprintf("  - {name: coins_%d, form: coinsurance, quota_share: %s, allowance_pct_of_premium_by_policy_year: [0.50, 0.08]}\n", i+1, q)
		}
		write(t, filepath.Join(dir, "wl_reinsurance.yaml"), treaties)
		path := filepath.Join(dir, "projection.yaml")
		raw := readText(t, path)
		const line = "    assumptions: ../../liability_assumptions_wl.yaml\n"
		if strings.Count(raw, line) != 1 {
			t.Fatal("the fixture's projection no longer has one whole life line")
		}
		write(t, path, strings.Replace(raw, line, line+"    reserve_method: us_stat\n    statutory_basis: ../../us_stat/fixture_basis.yaml\n    reinsurance: wl_reinsurance.yaml\n", 1))
	}
	if elections != "" {
		path := filepath.Join(dir, "a", "valuation.yaml")
		raw := readText(t, path)
		if strings.Count(raw, "  vm20:\n") != 1 {
			t.Fatal("the fixture's valuation no longer has one vm20 chapter")
		}
		write(t, path, strings.Replace(raw, "  vm20:\n", "  vm20:\n    elections: "+elections+"\n", 1))
	}
	f := folderOf(t, m, "a_stat")
	p, err := f.New(m, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	res, err := p.Run(context.Background())
	if err != nil || len(res.Failed) > 0 {
		t.Fatalf("failed %v %v", res.Failed, err)
	}
	return p, res
}

// ratioOf is the exclusion ratio a stochastic exclusion test step gives
// the whole life group.
func ratioOf(t *testing.T, p *Period, step string) float64 {
	t.Helper()
	for _, s := range nodeOut(t, p.Dir, "us_stat/vm20."+step+"/unit=a_wl/all_other").Scalars {
		if s.Name == "vm20."+step {
			return s.Value
		}
	}
	t.Fatalf("%s gives no ratio", step)
	return 0
}

// ACT-349: a block ceded in full leaves a present value of benefits after
// reinsurance of rounding alone (1.7e-12, −6.5e-13 and −5.0e-13 on the
// three splits below, of about 57,700 before reinsurance), whose sign
// decided the stochastic exclusion test: reserves of 9,540.05, 0 and 0.
// However the cession is split the test is now not computed, as it already
// was for one treaty of 100% (exactly zero), and never a pass. What that
// does to the close is held here too: no VM-20 reserve for the block, or
// for the entity's other VM-20 blocks, and the close is not complete.
func TestStochasticExclusionFullyCeded(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	const (
		why   = "not computed: the benefits of block a_wl, All Other are ceded in full, or all but a rounding amount, so its stochastic exclusion ratio test cannot be computed"
		waits = "not computed: waits for the stochastic exclusion test of block a_wl, All Other, whose benefits are ceded in full"
	)
	for _, shares := range [][]string{{"0.41", "0.47", "0.12"}, {"0.01", "0.09", "0.90"}, {"0.90", "0.09", "0.01"}, {"1.00"}} {
		t.Run(strings.Join(shares, "_"), func(t *testing.T) {
			t.Parallel()
			p, res := cededWholeLife(t, shares...)
			set := nodeOut(t, p.Dir, "us_stat/vm20.set_ok/unit=a_wl/all_other")
			if set.NotComputed != why || len(set.Scalars) != 0 {
				t.Errorf("stochastic exclusion test %q %+v, want %q", set.NotComputed, set.Scalars, why)
			}
			for _, block := range []string{"a_wl", "a_ulsg", "a_term"} {
				if o := nodeOut(t, p.Dir, "us_stat/reserve/block="+block); o.NotComputed != waits || len(o.Scalars) != 0 {
					t.Errorf("%s: reserve %q %+v, want not computed", block, o.NotComputed, o.Scalars)
				}
			}
			// Two lines are open: the cause, and one for everything that
			// waits on it, the other blocks and the entity's total too.
			if len(res.Open) != 2 || !strings.HasPrefix(res.Open[0], "run: "+why+" (") || !strings.HasPrefix(res.Open[1], "run: "+waits+" (") {
				t.Fatalf("open: %q", res.Open)
			}
			for _, id := range []string{"us_stat/reserve/block=a_ulsg", "us_stat/reserve/block=a_term", "us_stat/reserve_entity/entity=a"} {
				if !strings.Contains(res.Open[1], id) {
					t.Errorf("the waiting line does not name %s: %s", id, res.Open[1])
				}
			}
			// Before reinsurance the test has its benefits and still passes.
			if v := ratioOf(t, p, "set_ok_gross"); !(v > 0 && v < 0.06) {
				t.Errorf("ratio before reinsurance %v", v)
			}
		})
	}
}

// A block ceded 99% and one not ceded keep their ratios and reserves: the
// values are those of the program before ACT-349.
func TestStochasticExclusionPartlyCeded(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	for _, c := range []struct {
		name           string
		shares         []string
		ratio, reserve float64
	}{{"99%", []string{"0.99"}, 0.120805, 7797.03}, {"0%", nil, 0.0000916753, 292693.20}} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			p, res := cededWholeLife(t, c.shares...)
			if len(res.Open) > 0 {
				t.Errorf("open: %v", res.Open)
			}
			if v := ratioOf(t, p, "set_ok"); math.Abs(v-c.ratio) > 1e-5*c.ratio {
				t.Errorf("ratio %v, want %v", v, c.ratio)
			}
			if v := scalar(t, p.Dir, "us_stat/reserve/block=a_wl"); math.Abs(v-c.reserve) > 0.01 {
				t.Errorf("reserve %v, want %v", v, c.reserve)
			}
		})
	}
}

// The two elections that let such a close complete do different things.
// Turning the test off calculates the block's deterministic and stochastic
// reserves, and every other uncertified group's. Certifying the block says
// it passes: neither is calculated, and its reserve is its net premium
// reserve after reinsurance, 0.
func TestStochasticExclusionFullyCededElections(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	for _, c := range []struct {
		name, elections string
		wl, term        float64
	}{{"not run", "{run_set: false}", 9540.05, 146366.31}, {"certified", "{set_certified: [a_wl/all_other]}", 0, 145535.54}} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			p, res := cededWholeLifeElecting(t, c.elections, "0.41", "0.47", "0.12")
			if len(res.Open) > 0 {
				t.Errorf("open: %v", res.Open)
			}
			for block, want := range map[string]float64{"a_wl": c.wl, "a_term": c.term} {
				if v := scalar(t, p.Dir, "us_stat/reserve/block="+block); math.Abs(v-want) > 0.01 {
					t.Errorf("%s: reserve %v, want %v", block, v, want)
				}
			}
		})
	}
}
