package projection

import (
	"testing"

	"github.com/actuarigo/actuarigo/reinsurance"
	"github.com/actuarigo/actuarigo/scenarios"
)

// SPEC_F2d (audit reins-01): a coinsurance treaty in force at the valuation
// date (no effective) recaptured at a recapture_date in the first
// projection month. The cedant holds the reserve credit s × V0 at the
// valuation date; on recapture the reinsurer pays it back under coinsurance,
// and the cedant pays the recapture fee under modco. With no ceded month
// before the recapture, both settle in month 0 against the ceded reserve
// at the valuation date: 0.5 × 1,000 = 500 for coinsurance, −2 × 10
// policies = −20 for modco. A YRT treaty charges its fee only on policies
// it ceded in a projected month ("a policy ceded before the valuation date
// but not since then pays no recapture fee", reinsurance.md), so its fee
// stays 0.
func TestAuditRecaptureDateFirstMonth(t *testing.T) {
	c := coinsurance("c", 0.5, 0.1)
	c.RecaptureDate = date(2026, 2, 15) // valuation 2026-01-31: month 0 is Feb 2026
	c.RecaptureFee = 0                  // coinsurance: the payment is the ceded reserve
	e := datedTreatyEngine(t, 36, c)
	mp := wlPoint()
	r := project(t, e, mp)
	f := r.Flows
	opening := r.Summary.OpeningReserve
	paid := 0.0
	for m := range f.InForce {
		paid += f.Ceded[0].RecapturePayment[m]
	}
	if want := 0.5 * opening; !near(paid, want, 0.005) {
		t.Errorf("coinsurance recaptured in month 1: recapture payments %v, want the ceded reserve %v", paid, want)
	}

	m := modco("m", 0.5, scenarios.RateSource{Rate: 0.04})
	y := retainedYRT(yrt(t, "y", 100000, reinsurance.NARDeathBenefit, 0))
	for _, tr := range []*reinsurance.Treaty{m, y} {
		tr.RecaptureDate = date(2026, 2, 15)
		tr.RecaptureFee = 2
	}
	r2 := project(t, datedTreatyEngine(t, 36, m, y), wlPoint())
	for k, cf := range r2.Flows.Ceded {
		fee := 0.0
		for mm := range cf.RecapturePayment {
			fee += cf.RecapturePayment[mm]
		}
		want := -2 * mp.PolicyCount // modco
		if k == 1 {
			want = 0 // YRT: no policy ceded in a projected month
		}
		if !near(fee, want, 0.005) {
			t.Errorf("treaty %d recaptured in month 1: fee paid %v, want %v", k, fee, want)
		}
	}
}

// Closed form: coinsurance, share 50%, opening reserve 1,000 (wlPoint, 10
// policies), recaptured in month 0. The recapture payment is
// 0.5 × 1,000 = 500 in month 0 and nothing after; the share is 0 from
// month 0 and the ceded reserve 0 at every month-end, so nothing else is
// ceded. The ceded reserve at the start of month 0 is the 500 the payment
// replaces (SPEC_G3).
func TestRecaptureFirstMonthClosedForm(t *testing.T) {
	c := coinsurance("c", 0.5, 0.1)
	c.RecaptureDate = date(2026, 2, 1)
	r := project(t, datedTreatyEngine(t, 36, c), wlPoint())
	if r.Summary.OpeningReserve != 1000 {
		t.Fatalf("opening reserve %v, want 1000", r.Summary.OpeningReserve)
	}
	g := r.Flows.Ceded[0]
	if g.RecapturePayment[0] != 500 {
		t.Errorf("month 0 recapture payment %v, want 500", g.RecapturePayment[0])
	}
	for m := range g.Share {
		if m > 0 && g.RecapturePayment[m] != 0 {
			t.Errorf("month %d recapture payment %v, want 0", m, g.RecapturePayment[m])
		}
		wantBOM := 0.0
		if m == 0 {
			wantBOM = 500
		}
		if g.Share[m] != 0 || g.ReserveBOM[m] != wantBOM || g.ReserveEOM[m] != 0 || g.Premiums[m] != 0 ||
			g.DeathBenefits[m] != 0 || g.Allowances[m] != 0 || g.InitialPremium[m] != 0 {
			t.Fatalf("month %d: still ceded after the recapture (share %v, reserve %v/%v, premium %v)",
				m, g.Share[m], g.ReserveBOM[m], g.ReserveEOM[m], g.Premiums[m])
		}
	}

	// The same treaty effective on the valuation date, or a new issue, held
	// no reserve credit at the valuation date: nothing to settle.
	eff := coinsurance("c", 0.5, 0.1)
	eff.RecaptureDate = date(2026, 2, 1)
	eff.Effective = &reinsurance.Effective{ValuationDate: true}
	if p := project(t, datedTreatyEngine(t, 36, eff), wlPoint()).Flows.Ceded[0].RecapturePayment[0]; p != 0 {
		t.Errorf("effective on the valuation date and recaptured in month 0: payment %v, want 0", p)
	}
}
