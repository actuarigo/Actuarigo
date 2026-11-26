package reserves

import (
	"fmt"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// AF1a keeps the statutory base at today's unscheduled grown face. The
// normalized unit paid-up addition must retain D2's basis and unit face.
func TestStatGrownBaseWithPUA(t *testing.T) {
	for _, policies := range []float64{1, 3} {
		t.Run(fmt.Sprintf("count%g", policies), func(t *testing.T) {
			b, err := assumptions.LoadBasis("../testdata/liability_assumptions_wl_par.yaml")
			if err != nil {
				t.Fatal(err)
			}
			e, err := projection.NewEngine(b, projection.Config{Product: projection.ProductPreneed, HorizonMonths: 12, ValuationDate: date(t, "2026-01-31")})
			if err != nil {
				t.Fatal(err)
			}
			e.SetReserveBasis(parStat(t, projection.ProductPreneed, methodCRVM, "timing: terminal_interpolated"))
			mp := parRecord(t)
			mp.PolicyCount = policies
			mp.Participating.DividendAccumulations = 2000
			base, err := e.Project(mp)
			if err != nil {
				t.Fatal(err)
			}
			mp.Participating.PUAFace = 10000
			level, err := e.Project(mp)
			if err != nil {
				t.Fatal(err)
			}
			mp.FaceGrowth = .04
			grown, err := e.Project(mp)
			if err != nil {
				t.Fatal(err)
			}
			if grown.Summary.ModelPoint.FaceAt(0) >= mp.Face || grown.Flows.Face[11] <= level.Flows.Face[11] {
				t.Fatal("control must have both past and future unscheduled face growth")
			}
			wantBase := policies * 15834.727908205
			wantPUA := policies * 10000 * handPUANSP(t, 55, 0, 0, .045)
			assertFloorCash(t, "current-face base", base.Summary.OpeningReserve, wantBase)
			assertFloorCash(t, "grown-base PUA", grown.Flows.PUAReserve.Opening, wantPUA)
			assertFloorCash(t, "grown-base total", grown.Summary.OpeningReserve, wantBase+wantPUA)
			if grown.Summary.OpeningReserve != level.Summary.OpeningReserve {
				t.Fatal("past growth leaks back into statutory base or unit addition")
			}
			for m, v := range grown.Flows.Reserves {
				if v != level.Flows.Reserves[m] || grown.Flows.PUAReserve.Reserve[m] != level.Flows.PUAReserve.Reserve[m] {
					t.Fatalf("month%d statutory base/addition differs from current-face control", m+1)
				}
			}
			t.Logf("policies%g issue face %.12f current face %.12f base %.12f PUA %.12f total %.12f", policies, grown.Summary.ModelPoint.FaceAt(0), mp.Face, base.Summary.OpeningReserve, grown.Flows.PUAReserve.Opening, grown.Summary.OpeningReserve)
		})
	}
}
