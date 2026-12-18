package assets

import (
	"math"

	"testing"
)

func TestALMMixedHorizon(t *testing.T) {
	c := solveFixture(t, zero12, "", "strategy: none\ncash: {rate: 0, borrowing_rate: 0}\n")
	zero, err := CurveDiscount(flatSnapshotCurve("zero", 0), 24)
	if err != nil {
		t.Fatal(err)
	}
	run := func(short int) SetResult {
		la := flowAt(short, map[int]float64{12: -100})
		lb := flowAt(24, map[int]float64{24: -1000})
		out, er := SolveSegments([]Segment{{Configs: []*Config{c}, Options: setOpts(c, la)}, {Configs: []*Config{c}, Options: setOpts(c, lb)}}, &Collar{Width: .02, Statistic: Statistic{Kind: StatisticNone}, Discount: zero, KeepResults: true})
		if short == 12 {
			if er == nil {
				t.Fatal("different horizons must be refused")
			}
			t.Logf("mixed horizons refused: %v", er)
			return SetResult{}
		}
		if er != nil {
			t.Fatal(er)
		}
		if !out.Settled {
			t.Fatalf("not settled: %s", out.Reason)
		}
		t.Logf("segmentA_months=%d reserve=%.9f start=%.9f bindingmonth=%d segmentB_finalcash=%.9f", short, out.Reserve, out.StartValue, out.ScenarioReserves[0].Month, out.Segments[1][0].Cash[23])
		return out
	}
	run(12)
	b := run(24)
	want := 100.0 + 1000.0
	if math.Abs(b.Reserve-want) > 1e-7 {
		t.Fatalf("zero-padded control must equal full flow amount1100, got %.9f", b.Reserve)
	}
}
