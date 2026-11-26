package projection

import (
	"testing"

	"github.com/actuarigo/actuarigo/scenarios"
)

// SPEC_G3 (audit round 2, reins-01): a treaty in force at the valuation
// date and recaptured in projection month 0 opens with its reserve credit,
// the ceded reserve at the valuation date, which the month-0 settlement
// replaces at the start of the month.
//
// Closed form, on SPEC_F2d's fixture (wlPoint, 10 policies, opening gross
// reserve 1,000; recapture_date 2026-02-01, in month 0):
//   - coinsurance, share 50%: opening ceded reserve = reserve credit =
//     0.5 × 1,000 = 500; recapture payment 500 in month 0, settled at its
//     start (OpeningRecapturePayments 500, discounted at DiscountBOM[0] = 1);
//     share 0 and ceded reserve 0 at every month-end and from month 1 on;
//     opening net reserve 1,000 − 500 = 500.
//   - modco, share 50%, fee 2 per policy: opening ceded reserve 500 (the
//     modco reserve held, which the balance sheet does not deduct: reserve
//     credit 0); recapture payment −2 × 10 = −20 at the start of month 0;
//     modco adjustment 0 in every month; nothing else.
func TestRecaptureMonth0OpeningCreditClosedForm(t *testing.T) {
	c := coinsurance("c", 0.5, 0.1)
	c.RecaptureDate = date(2026, 2, 1)
	m := modco("m", 0.5, scenarios.RateSource{Rate: 0.04})
	m.RecaptureDate = date(2026, 2, 1)
	m.RecaptureFee = 2
	for _, tc := range []struct {
		name                            string
		e                               *Engine
		credit, ceded, payment, netOpen float64
	}{
		{"coinsurance", datedTreatyEngine(t, 36, c), 500, 500, 500, 500},
		{"modco", datedTreatyEngine(t, 36, m), 0, 500, -20, 1000},
	} {
		r := project(t, tc.e, wlPoint())
		if r.Summary.OpeningReserve != 1000 {
			t.Fatalf("%s: opening reserve %v, want 1000", tc.name, r.Summary.OpeningReserve)
		}
		g := r.Flows.Ceded[0]
		if g.ReserveBOM[0] != tc.ceded || g.RecapturePayment[0] != tc.payment {
			t.Errorf("%s: month 0 ceded reserve %v, payment %v; want %v, %v", tc.name, g.ReserveBOM[0], g.RecapturePayment[0], tc.ceded, tc.payment)
		}
		for k := range g.Share {
			if g.Share[k] != 0 || g.ReserveEOM[k] != 0 || (k > 0 && (g.ReserveBOM[k] != 0 || g.RecapturePayment[k] != 0)) ||
				g.ModcoAdjustment[k] != 0 || g.Premiums[k] != 0 || g.DeathBenefits[k] != 0 || g.InitialPremium[k] != 0 {
				t.Fatalf("%s month %d: ceded after the recapture (share %v, reserve %v/%v, modco %v, payment %v)",
					tc.name, k, g.Share[k], g.ReserveBOM[k], g.ReserveEOM[k], g.ModcoAdjustment[k], g.RecapturePayment[k])
			}
		}
		if s := r.Summary.PV.ReinsuranceSettlements; s != tc.payment {
			t.Errorf("%s: PV of settlements %v, want %v (paid at the start of month 0)", tc.name, s, tc.payment)
		}
		a := NewAggregate(len(g.Share))
		a.AddPolicy(&r.Flows, r.Summary)
		if a.OpeningCededReserve != tc.ceded || a.OpeningReserveCredit != tc.credit || a.OpeningRecapturePayments != tc.payment ||
			a.RecapturePayments[0] != tc.payment || a.OpeningReserveNetOfCoinsurance() != tc.netOpen {
			t.Errorf("%s: aggregate opening ceded reserve %v, credit %v, payment at start %v (month 0 %v), net opening %v; want %v, %v, %v, %v",
				tc.name, a.OpeningCededReserve, a.OpeningReserveCredit, a.OpeningRecapturePayments, a.RecapturePayments[0],
				a.OpeningReserveNetOfCoinsurance(), tc.ceded, tc.credit, tc.payment, tc.netOpen)
		}
	}

	// A recapture in month 1 (the control) is paid at the end of month 0
	// against the reserve ceded through it, as before: no payment at the start.
	late := coinsurance("c", 0.5, 0.1)
	late.RecaptureDate = date(2026, 3, 1)
	r := project(t, datedTreatyEngine(t, 36, late), wlPoint())
	a := NewAggregate(36)
	a.AddPolicy(&r.Flows, r.Summary)
	if a.OpeningRecapturePayments != 0 || a.RecapturePayments[0] == 0 || a.OpeningReserveCredit != 500 {
		t.Errorf("recaptured in month 1: payment at the start %v, month 0 %v, opening credit %v", a.OpeningRecapturePayments, a.RecapturePayments[0], a.OpeningReserveCredit)
	}
}
