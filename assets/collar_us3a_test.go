package assets

import (
	"math"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/scenarios"
)

// US3a §3, §5.5: two blocks in one subgroup (VM-20 5.B.2). Each block holds
// the zero-coupon bond of 1,000 at month 12 (worth its par every month on
// a zero curve), cash at 0% (borrowing at 0%), discounted at a flat 0%
// curve, so a block's value is V(t) = A_b − d_b(t), its accumulated
// deficiency d_b(t) built by hand from its flows:
//
//	block a: −100 at month 2, +10 at month 3, +90 at month 5:
//	         d_a = 100 (month 2), 90 (months 3–4), 0 after
//	block b: −90 at month 3, −10 at month 6, +100 at month 7:
//	         d_b = 90 (months 3–5), 100 (month 6), 0 after
//
// Alone, each block's GPVAD is 100 − A_b (block a at month 2, block b at
// month 6), so each stand-alone reserve is 100 and their sum 200. Summed,
// d_a + d_b is 100, 180, 180, 90, 100 at months 2 to 6: the greatest is 180,
// first at month 3, a month neither block binds at alone, and the
// subgroup's reserve is A + 180 − A = 180, below 200. The collar is on the
// total: A within 2% of 180.
func TestCollarAcrossTwoBlocks(t *testing.T) {
	c := solveFixture(t, zero12, "", "strategy: none\ncash: {rate: 0, borrowing_rate: 0}\n")
	zero, err := CurveDiscount(flatSnapshotCurve("zero", 0), 12)
	if err != nil {
		t.Fatal(err)
	}
	la := flowAt(12, map[int]float64{2: -100, 3: 10, 5: 90})
	lb := flowAt(12, map[int]float64{3: -90, 6: -10, 7: 100})
	collar := func() *Collar { return &Collar{Width: 0.02, Statistic: Statistic{Kind: StatisticNone}, Discount: zero} }

	alone := func(liab []float64) SetResult {
		res, err := SolveSet([]*Config{c}, setOpts(c, liab), collar())
		if err != nil || !res.Settled {
			t.Fatalf("alone: %v %s", err, res.Reason)
		}
		return res
	}
	ra, rb := alone(la), alone(lb)
	if math.Abs(ra.Reserve-100) > 1e-9 || math.Abs(rb.Reserve-100) > 1e-9 {
		t.Fatalf("stand-alone reserves %v, %v; want 100 each", ra.Reserve, rb.Reserve)
	}
	if m := ra.ScenarioReserves[0].Month; m != 2 {
		t.Errorf("block a alone binds at month %d, want 2", m)
	}
	if m := rb.ScenarioReserves[0].Month; m != 6 {
		t.Errorf("block b alone binds at month %d, want 6", m)
	}

	segs := []Segment{{Configs: []*Config{c}, Options: setOpts(c, la)}, {Configs: []*Config{c}, Options: setOpts(c, lb)}}
	keep := collar()
	keep.KeepResults = true // each segment's projection is read below
	res, err := SolveSegments(segs, keep)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Settled {
		t.Fatalf("not settled: %s", res.Reason)
	}
	if math.Abs(res.Reserve-180) > 1e-9 {
		t.Errorf("subgroup reserve %v, want 180", res.Reserve)
	}
	if !(res.Reserve < ra.Reserve+rb.Reserve) {
		t.Errorf("subgroup reserve %v not below the stand-alone sum %v", res.Reserve, ra.Reserve+rb.Reserve)
	}
	a := res.StartValue
	if !(a >= 0.98*180-1e-9 && a <= 1.02*180+1e-9) {
		t.Errorf("total starting assets %v not within the collar of 180", a)
	}
	// One scale for both blocks: each block's starting assets are half.
	if len(res.Segments) != 2 || math.Abs(c0(res.Segments[0])-c0(res.Segments[1])) > 1e-9 || math.Abs(c0(res.Segments[0])+c0(res.Segments[1])-a) > 1e-9 {
		t.Errorf("segments' starting assets %v and %v, total %v", c0(res.Segments[0]), c0(res.Segments[1]), a)
	}
	sr := res.ScenarioReserves
	if len(sr) != 1 || sr[0].Month != 3 || math.Abs(sr[0].GPVAD-(180-a)) > 1e-9 || sr[0].Reserve != sr[0].Unfloored {
		t.Errorf("subgroup scenario values %+v (A %v)", sr, a)
	}
	// Each block's own scenario reserve at the subgroup's answer.
	own := res.SegmentReserves
	if len(own) != 2 || math.Abs(own[0][0].Reserve-100) > 1e-9 || own[0][0].Month != 2 || math.Abs(own[1][0].Reserve-100) > 1e-9 || own[1][0].Month != 6 {
		t.Errorf("blocks' own values %+v", own)
	}
	// A target other than the collar is not taken across blocks.
	if _, err := SolveSegments(segs, RunOffSet{}); err == nil || !strings.Contains(err.Error(), "collar target only") {
		t.Errorf("run-off across blocks: %v", err)
	}
}

func c0(rs []*Result) float64 { return rs[0].TotalAssets(-1) }

// US3a §1.2, §5.3: stated starting assets (VM-22 4.D.1): one projection
// from the amount, no iteration. The bond of 1,000 maturing at month 6 into
// a liability of 100 the same month; cash borrows at 5%; a flat 2% curve.
// From A = 50 the debt of 50 at month 6 grows to 50 × 1.05^(1/2) at month
// 12, the greatest discounted deficiency: GPVAD = 50 × 1.05^(1/2) / 1.02,
// and R = 50 + GPVAD (hand-computed; TestCollarDiscounts' path).
func TestCollarStatedAmount(t *testing.T) {
	c := solveFixture(t, "Z1,,fixed,1000,1000,1000,0,1,2026-07-31,,,,,,,\n", "", "strategy: none\ncash: {borrowing_rate: 0.05}\n")
	liab := flowAt(12, map[int]float64{6: -100})
	cd, err := CurveDiscount(flatSnapshotCurve("flat2", 0.02), 12)
	if err != nil {
		t.Fatal(err)
	}
	amount := 50.0
	col := &Collar{Statistic: Statistic{Kind: StatisticNone}, Discount: cd, Amount: &amount}
	res, err := SolveSet([]*Config{c}, setOpts(c, liab), col)
	if err != nil {
		t.Fatal(err)
	}
	g := 50 * math.Sqrt(1.05) / 1.02
	if !res.Settled || res.Iterations != 0 {
		t.Fatalf("settled %v (%s), %d iterations: want one projection", res.Settled, res.Reason, res.Iterations)
	}
	if math.Abs(res.StartValue-50) > 1e-9 || math.Abs(res.Reserve-(50+g)) > 1e-9 {
		t.Errorf("A %v, R %v; want 50 and %v", res.StartValue, res.Reserve, 50+g)
	}
	if sr := res.ScenarioReserves; len(sr) != 1 || math.Abs(sr[0].GPVAD-g) > 1e-9 || sr[0].Month != 12 {
		t.Errorf("scenario values %+v", sr)
	}
	neg := -10.0
	res, err = SolveSet([]*Config{c}, setOpts(c, liab), &Collar{Statistic: Statistic{Kind: StatisticNone}, Discount: cd, Amount: &neg})
	if err != nil || res.Settled || !strings.Contains(res.Reason, "below 0") {
		t.Errorf("a negative amount: %v, %+v", err, res.SolveResult)
	}
}

// US3a §1.3, §5.4: a floor on each scenario reserve (VM-22 4.B.1). Twenty
// scenarios, the bond of 1,000 at month 12 and cash at 0%, scenario k's
// liability 10k at month 12: R_k = 10k whatever A (TestCollarCTE), from a
// stated A of 50 (no collar). Floored at 185: 200, 190, then 185 for the
// rest. Hand: CTE 70 of 20 is the mean of the 6 largest, CTE 65 of the 7
// largest:
//
//	unfloored: CTE 70 = (200+190+180+170+160+150)/6 = 175
//	           CTE 65 = (1050+140)/7 = 170
//	floored:   CTE 70 = (200+190+4×185)/6 = 1130/6
//	           CTE 65 = (200+190+5×185)/7 = 1315/7
func TestCollarFloor(t *testing.T) {
	c := solveFixture(t, zero12, "", "strategy: none\n")
	var liabs [][]float64
	for k := 1; k <= 20; k++ {
		liabs = append(liabs, flowAt(12, map[int]float64{12: -10 * float64(k)}))
	}
	zero, err := CurveDiscount(flatSnapshotCurve("zero", 0), 12)
	if err != nil {
		t.Fatal(err)
	}
	amount, floor := 50.0, 185.0
	for _, tc := range []struct {
		level float64
		floor *float64
		want  float64
	}{
		{0.70, nil, 175}, {0.65, nil, 170}, {0.70, &floor, 1130.0 / 6}, {0.65, &floor, 1315.0 / 7},
	} {
		col := &Collar{Statistic: Statistic{Kind: StatisticCTE, Level: tc.level}, Discount: zero, Amount: &amount, Floor: tc.floor}
		res, err := SolveSet(repeatConfig(c, 20), setOpts(c, liabs...), col)
		if err != nil || !res.Settled {
			t.Fatalf("%v %v: %v %s", tc.level, tc.floor, err, res.Reason)
		}
		if math.Abs(res.Reserve-tc.want) > 1e-9 {
			t.Errorf("CTE %v floor %v: %v, want %v", tc.level, tc.floor, res.Reserve, tc.want)
		}
		for k, sr := range res.ScenarioReserves {
			u := 10 * float64(k+1)
			f := u
			if tc.floor != nil {
				f = max(u, floor)
			}
			if math.Abs(sr.Unfloored-u) > 1e-9 || math.Abs(sr.Reserve-f) > 1e-9 {
				t.Errorf("scenario %d: floored %v unfloored %v, want %v and %v", k+1, sr.Reserve, sr.Unfloored, f, u)
			}
		}
	}
}

// US3a §1.1, §5.2: the SR's discount, the one-year Treasury × 1.05 (VM-20
// 7.H.4), as scenario_column {tenor: 1y, factor: 1.05} on a flat 4% file:
// 4.2% a year, so the greatest deficiency at month 12, the debt 50 ×
// 1.05^(1/2), is discounted by a hand-built 1/1.042 (monthly factors
// (1.042)^(−1/12) compounded twelve times).
func TestCollarTreasuryDiscount(t *testing.T) {
	c := solveFixture(t, "Z1,,fixed,1000,1000,1000,0,1,2026-07-31,,,,,,,\n", "", "strategy: none\ncash: {borrowing_rate: 0.05}\n")
	liab := flowAt(12, map[int]float64{6: -100})
	withRates := *c
	withRates.InterestRates, withRates.Scenario = flatRates(0.04), 1
	col := &Collar{Width: 0.02, Statistic: Statistic{Kind: StatisticNone}, Discount: Discount{Kind: DiscountScenarioColumn, Column: scenarios.RateSource{Tenor: "1y", Scalar: 1.05}}}
	if err := col.prepare([]*Config{&withRates}, setOpts(c, liab)); err != nil {
		t.Fatal(err)
	}
	d := 1.0
	for range 12 {
		d /= math.Pow(1.042, 1.0/12)
	}
	g, err := col.GPVAD(0, projectAt(t, c, 0.05, liab))
	if want := 50 * math.Sqrt(1.05) * d; err != nil || math.Abs(g-want) > 1e-9 {
		t.Errorf("GPVAD %v (%v), want %v", g, err, want)
	}
}
