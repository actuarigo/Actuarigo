//go:build audit

package reserves

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

func TestAuditOpenULMixedGuaranteeValuation(t *testing.T) {
	shadow := readText(t, "../testdata/us_stat/ag38_shadow.yaml")
	shadow = shadow[strings.Index(shadow, "    - name: shadow"):]
	shadow = strings.Replace(shadow, "../ulsg_coi.csv", mustAbs(t, "../testdata/ulsg_coi.csv"), 1)
	premium := "    - {name: premium, kind: specified_premium, to_age: 90, specified_premium_annual: 2400, catch_up: not_allowed}\n"
	run := func(legs, method string) (projection.Result, error) {
		path := filepath.Join(t.TempDir(), "mixed.yaml")
		raw := "format_version: 2\nextends: " + mustAbs(t, "../testdata/us_stat/fixture_ulsg.yaml") + "\nuniversal_life:\n  secondary_guarantees:\n" + legs
		if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		exp, err := loadFixture(t, path)
		if err != nil {
			t.Fatal(err)
		}
		b, err := loadUSStatBasis("../testdata/us_stat/fixture_basis.yaml")
		if err != nil {
			t.Fatal(err)
		}
		b.products[projection.ProductUL][0].life.ag38.method = method
		e, err := projection.NewEngine(exp, projection.Config{Product: projection.ProductUL, HorizonMonths: 24, ValuationDate: date(t, "2026-01-31")})
		if err != nil {
			t.Fatal(err)
		}
		e.SetReserveBasis(&USStat{basis: b, product: projection.ProductUL})
		return e.Project(ulsgPoint(t))
	}

	// The original audit establishes that each leg separately can be valued.
	// Test the refusal here without proposing how to combine the two reserves.
	var refusals []error
	for _, design := range []string{"method_i_design_1", "method_i_design_2"} {
		both, err := run(shadow+premium, design)
		if err == nil && both.Summary.OpeningReserve > 0 {
			return
		}
		refusals = append(refusals, err)
	}
	t.Fatalf("neither supported filed design valued a mixed guarantee policy: %v", refusals)
}

func TestAuditOpenPreneedActualHistoryReserve(t *testing.T) {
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

	// Twelve more $10 premiums were already paid at the first anniversary.
	// In policy year two a death refunds 110% of the paid premiums and later
	// benefits do not change. Issue net premiums are independent of actual
	// history, so only this prospective death benefit changes the reserve.
	if benefit := rows[1].Flows.DeathBenefit[0] - rows[0].Flows.DeathBenefit[0]; math.Abs(benefit-132) > 1e-8 {
		t.Fatalf("cash-flow control: refund difference %.9f, want 132", benefit)
	}
	if delta := rows[1].Summary.OpeningReserve - rows[0].Summary.OpeningReserve; math.Abs(delta-extra) > 1e-8 {
		t.Errorf("first-anniversary reserve difference %.9f, want %.9f for the additional death benefit", delta, extra)
	}
}
