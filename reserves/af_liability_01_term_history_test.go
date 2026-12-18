//go:build audit

package reserves

import (
	"math"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// At the last month of an accepted ROP term, the cash-flow model honors
// premiums_paid while the guaranteed statutory stream always rebuilds schedule.
func TestAudit01TermROPPaidHistory(t *testing.T) {
	mp := projection.ModelPoint{ID: "rop-history", IssueAge: 40, Face: 1000, PolicyCount: 1,
		DurationMonths: 239, PaidMonths: 239, PremiumMode: projection.Annual, PayYears: 20, ModalPremium: 5,
		Traditional: projection.TraditionalTerms{CoverageYears: 20, ROP: true, ROPYears: 20, ROPPaidOn: projection.ROPAtExpiry}}
	mp.IssueDate = date(t, "1990-01-01")
	b, err := loadUSStatBasis(lifeBasisFile(t, projection.ProductTerm, cso80, "0.04", "net_level", "timing: terminal_interpolated, model_830: false"))
	if err != nil {
		t.Fatal(err)
	}
	tbl, err := assumptions.LoadSelectUltimateCSV(cso80)
	if err != nil {
		t.Fatal(err)
	}
	lb := &assumptions.Basis{MortalityTable: assumptions.Flat(tbl), MortalityScalar: assumptions.Flat(1.0), DiscountRate: 0.04}
	for _, paid := range []float64{100, 200} {
		p := mp
		p.PremiumsPaid = &paid
		pb, err := b.resolve(projection.ProductTerm, &p)
		if err != nil {
			t.Fatal(err)
		}
		st, _, err := lifeStream(&p, pb, nil)
		if err != nil {
			t.Fatal(err)
		}
		v, err := usStatLife{}.policyValues(&p, pb, 241, nil)
		if err != nil {
			t.Fatal(err)
		}
		e, err := projection.NewEngine(lb, projection.Config{Product: projection.ProductTerm, HorizonMonths: 1, ValuationDate: date(t, "2009-11-30")})
		if err != nil {
			t.Fatal(err)
		}
		e.SetReserveBasis(&USStat{basis: b, product: projection.ProductTerm})
		result, err := e.Project(p)
		if err != nil {
			t.Fatal(err)
		}
		actualROP := result.Flows.Maturities[0] / result.Flows.Expiries[0]
		t.Logf("integrated: duration=%d opening_reserve=%.9f projected_ROP_per_survivor=%.9f", result.ModelPoint.DurationMonths, result.Summary.OpeningReserve, actualROP)
		if math.Abs(actualROP-paid) > 1e-9 {
			t.Fatalf("cash flow did not honor actual premium history")
		}
		// Direct surviving-policy contractual amount: all premiums are already
		// paid and interest is zero, so the next-month ROP is exactly paid.
		t.Logf("premiums_paid=%.2f guaranteed_stream_expiry=%.9f statutory_reserve_month239=%.9f required_contract_ROP=%.9f", paid, st.ropEndow, v[239], p.ROPExpiryAmount(p.PremiumsPaidBefore()))
		if math.Abs(st.ropEndow-paid) > 1e-9 {
			t.Errorf("accepted ROP policy history omitted from guaranteed obligation: stream %.9f, contract %.9f", st.ropEndow, paid)
		}
	}
}

// VM20 3.B.7 requires cash surrender benefits in PVFB as well as the
// separate reserve floor. Isolate a future year-15 surrender value: the
// current year-10 cash value remains zero and cannot activate that floor.
