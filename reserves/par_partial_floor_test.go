package reserves

import (
	"math"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

func TestStatParPartiallyBindingFloor(t *testing.T) {
	// The base reserve is the audit's frozen CRVM control; the addition's
	// single premium is independently summed from raw mortality in this test.
	core := 15834.727908205 + 10000*handPUANSP(t, 55, 0, 0, .045)
	cash := 10000 * .313893
	const deposit = 30000.
	if !(cash < core && core < cash+deposit) {
		t.Fatal("control does not partially bind the deposit-inclusive floor")
	}
	for _, policies := range []float64{1, 3} {
		e := parEngine(t, parStat(t, projection.ProductWholeLife, methodCRVM, "timing: terminal_interpolated, cash_value_floor: true"), 12)
		if err := e.SetTreaties(parReserveYRT(t)); err != nil {
			t.Fatal(err)
		}
		mp := parRecord(t)
		mp.PolicyCount = policies
		mp.Participating.PUAFace = 10000
		mp.Participating.DividendAccumulations = deposit
		r, err := e.Project(mp)
		if err != nil {
			t.Fatal(err)
		}
		st := parStatement(t, r)
		reserve := policies * math.Max(core, cash)
		assertFloorCash(t, "partial floor reserve", r.Summary.OpeningReserve, reserve)
		assertFloorCash(t, "partial floor liabilities", st.OpeningLiabilities(), reserve+policies*deposit)
		assertFloorCash(t, "partial floor opening risk", r.Flows.Ceded[0].NAR[0], policies*110000-reserve)
		previousTotal := policies * math.Max(15834.727908205, cash+deposit)
		gain := st.OpeningLiabilities() - previousTotal
		if !(gain > 0 && gain < policies*deposit) {
			t.Fatal("partial floor must produce a smaller gain than the whole deposit versus pre-AF")
		}
		for m, got := range r.Flows.Ceded[0].NAR {
			before := r.Summary.OpeningReserve
			if m > 0 {
				before = r.Flows.Reserves[m-1]
			}
			assertFloorCash(t, "partial floor monthly risk", got, r.Flows.InForce[m]*110000-before)
			assertFloorCash(t, "partial floor monthly liabilities", st.Liabilities(m), r.Flows.Reserves[m]+r.Flows.Par.Accumulations[m])
		}
		t.Logf("policies%g reserve %.12f liabilities %.12f preAF %.12f gain %.12f NAR %.12f", policies, r.Summary.OpeningReserve, st.OpeningLiabilities(), previousTotal, gain, r.Flows.Ceded[0].NAR[0])
	}
}
