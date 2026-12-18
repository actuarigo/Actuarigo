//go:build audit

package reserves

import (
	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"

	"math"
	"path/filepath"
	"testing"
)

func TestAudit02PreneedRefundHistory(t *testing.T) {
	tbl, err := assumptions.LoadSelectUltimateCSV(cso80)
	if err != nil {
		t.Fatal(err)
	}
	lim := &assumptions.LimitedDeathBenefit{Periods: []assumptions.LimitPeriod{{ToMonth: 24, FaceShare: 0, PremiumsMultiple: 1.1}}}
	b := &assumptions.Basis{MortalityTable: assumptions.Flat(tbl), MortalityScalar: assumptions.Flat(1.0), LapseByPolicyYear: assumptions.Flat([]float64{0}), LimitedDeathBenefit: assumptions.Flat(lim), DiscountRate: .035}
	rf := filepath.Join(t.TempDir(), "reserve.yaml")
	rf = lifeBasisFile(t, projection.ProductPreneed, cso80, "0.035", "crvm", "timing: terminal_interpolated")
	rb, err := NewStatutory(rf, false)
	if err != nil {
		t.Fatal(err)
	}
	mp := projection.ModelPoint{ID: "history", IssueAge: 60, IssueDate: date(t, "2025-02-01"), Face: 1000, PolicyCount: 1, PremiumMode: projection.Monthly, PayYears: 5, ModalPremium: 10}
	var rows []projection.Result
	for _, paid := range []float64{120, 240} {
		mp.PremiumsPaid = &paid
		e, er := projection.NewEngine(b, projection.Config{Product: projection.ProductPreneed, HorizonMonths: 12, ValuationDate: date(t, "2026-01-31")})
		if er != nil {
			t.Fatal(er)
		}
		e.SetReserveBasis(rb.ForProduct(projection.ProductPreneed).ReserveBasis)
		r, er := e.Project(mp)
		if er != nil {
			t.Fatal(er)
		}
		rows = append(rows, r)
		t.Logf("premiums_paid=%.2f refundAtMonth1=%.9f openingReserve=%.9f month1Reserve=%.9f deathOutgo=%.9f", paid, r.Flows.DeathBenefit[0], r.Summary.OpeningReserve, r.Flows.Reserves[0], r.Flows.DeathBenefits[0])
	}
	tr, er := loadValuationTable(cso80)
	if er != nil {
		t.Fatal(er)
	}
	q := maleBlock(t, tr).Qx(61, 1)
	extra := 132 * q / 1.035
	t.Logf("independent missing year-2 refund component: q61=%.9f extraPV=%.9f expectedBasePlusExtra=%.9f", q, extra, rows[0].Summary.OpeningReserve+extra)
	// Twelve more $10 premiums paid by the first anniversary raise the
	// year-two death refund (110% of premiums paid) by 132. Issue net
	// premiums stay on the premium schedule, so the opening reserve rises
	// by that benefit's PV alone.
	if benefit := rows[1].Flows.DeathBenefit[0] - rows[0].Flows.DeathBenefit[0]; math.Abs(benefit-132) > 1e-8 {
		t.Fatalf("cash-flow control: refund difference %.9f, want 132", benefit)
	}
	if delta := rows[1].Summary.OpeningReserve - rows[0].Summary.OpeningReserve; math.Abs(delta-extra) > 1e-8 {
		t.Errorf("stat reserve ignores accepted in-force refund obligation history: opening reserve difference %.9f, want %.9f", delta, extra)
	}
}
