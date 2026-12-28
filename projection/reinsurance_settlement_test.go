package projection

import (
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/reinsurance"
	"github.com/actuarigo/actuarigo/scenarios"
)

// datedTreatyEngine is treatyEngine with a valuation date (2026-01-31, so
// projection month 0 is February 2026), which the treaties' dates need.
func datedTreatyEngine(t *testing.T, months int, ts ...*reinsurance.Treaty) *Engine {
	t.Helper()
	e, err := NewEngine(wlBasis(t), Config{Product: ProductWholeLife, HorizonMonths: months, ValuationDate: date(2026, 1, 31)})
	if err != nil {
		t.Fatal(err)
	}
	e.SetReserveBasis(testReserves{})
	if err := e.SetTreaties(&reinsurance.Treaties{Treaties: ts, SourceFile: "test.yaml"}); err != nil {
		t.Fatal(err)
	}
	return e
}

// recapture_date recaptures every policy in the month containing the date,
// whatever its duration; before it the treaty cedes as with no recapture.
func TestRecaptureDate(t *testing.T) {
	c := coinsurance("c", 0.5, 0.1)
	c.RecaptureDate = date(2026, 11, 15) // in projection month 9 (November 2026)
	plain := datedTreatyEngine(t, 36, coinsurance("c", 0.5, 0.1))
	dated := datedTreatyEngine(t, 36, c)
	for _, dur := range []int{6, 30} {
		mp := wlPoint()
		mp.DurationMonths = dur
		want, got := project(t, plain, mp).Flows, project(t, dated, mp).Flows
		w, g := want.Ceded[0], got.Ceded[0]
		for m := 0; m < 36; m++ {
			switch {
			case m < 8:
				if g.Share[m] != w.Share[m] || g.Premiums[m] != w.Premiums[m] || g.ReserveEOM[m] != w.ReserveEOM[m] ||
					g.NetEffect(m) != w.NetEffect(m) || g.RecapturePayment[m] != 0 {
					t.Fatalf("duration %d month %d: before the date, the ceded flows differ from no recapture", dur, m)
				}
			case m == 8: // the last ceded month: the ceded reserve paid back
				if g.Share[m] != 0.5 || g.Premiums[m] != w.Premiums[m] || g.ReserveEOM[m] != 0 || g.RecapturePayment[m] != w.ReserveEOM[m] || w.ReserveEOM[m] == 0 {
					t.Fatalf("duration %d month 8: share %v, ceded reserve %v, payment %v (want %v)", dur, g.Share[m], g.ReserveEOM[m], g.RecapturePayment[m], w.ReserveEOM[m])
				}
			default:
				if g.Share[m] != 0 || g.Premiums[m] != 0 || g.ReserveBOM[m] != 0 || g.ReserveEOM[m] != 0 || g.RecapturePayment[m] != 0 {
					t.Fatalf("duration %d month %d: still ceded after the recapture date", dur, m)
				}
			}
		}
	}
}

// A recapture fee reduces the coinsurance recapture payment by exactly the
// fee: an amount per policy in force at the recapture, or a share of the
// ceded reserve.
func TestRecaptureFee(t *testing.T) {
	base := coinsurance("c", 0.5, 0.1)
	base.RecaptureAfterPolicyYear = 2
	perPolicy, pct := *base, *base
	perPolicy.RecaptureFee, pct.RecaptureFeePct = 3, 0.1
	r0 := project(t, treatyEngine(t, wlBasis(t), ProductWholeLife, 36, base), wlPoint())
	r1 := project(t, treatyEngine(t, wlBasis(t), ProductWholeLife, 36, &perPolicy), wlPoint())
	r2 := project(t, treatyEngine(t, wlBasis(t), ProductWholeLife, 36, &pct), wlPoint())
	ceded := 0.5 * r0.Flows.Reserves[17] // the last ceded month is 17 (wlPoint is 6 months in force)
	if got := r0.Flows.Ceded[0].RecapturePayment[17]; got != ceded || ceded == 0 {
		t.Fatalf("payment %v, want the ceded reserve %v", got, ceded)
	}
	if got, want := r1.Flows.Ceded[0].RecapturePayment[17], ceded-3*r1.Flows.InForce[18]; got != want {
		t.Errorf("payment with a fee of 3 per policy %v, want %v", got, want)
	}
	if got, want := r2.Flows.Ceded[0].RecapturePayment[17], ceded-0.1*ceded; got != want {
		t.Errorf("payment with a 10%% fee %v, want %v", got, want)
	}
	// The fee is the only difference, in the PVs too (discounted at the
	// end of month 17).
	fee := 3 * r1.Flows.InForce[18] * r1.Flows.DiscountEOM[17]
	if !near(r0.PV.ReinsuranceSettlements-r1.PV.ReinsuranceSettlements, fee, 1e-9) ||
		!near(r1.PV.NetOutgoLessPremiums()-r0.PV.NetOutgoLessPremiums(), fee, 1e-9) {
		t.Errorf("PV settlements %v and %v, want them %v apart", r0.PV.ReinsuranceSettlements, r1.PV.ReinsuranceSettlements, fee)
	}
}

// Modco and YRT recaptures transfer no reserve: a fee on them is paid by the
// cedant, and the modco ceded reserve runs as with no fee. The YRT treaty
// is on the NAR the modco leaves (on the whole NAR, beside the modco, it
// would cede the band above its retention at 150%).
func TestModcoAndYRTRecaptureFee(t *testing.T) {
	m := modco("m", 0.5, scenarios.RateSource{Rate: 0.04})
	y := retainedYRT(yrt(t, "y", 100000, reinsurance.NARDeathBenefit, 0))
	for _, tr := range []*reinsurance.Treaty{m, y} {
		tr.RecaptureAfterPolicyYear = 2
		tr.RecaptureFee = 2
	}
	r := project(t, treatyEngine(t, wlBasis(t), ProductWholeLife, 36, m, y), wlPoint())
	f := r.Flows
	for k, c := range f.Ceded {
		for t2 := 0; t2 < 36; t2++ {
			want := 0.0
			if t2 == 17 {
				want = -2 * f.InForce[18]
			}
			if c.RecapturePayment[t2] != want {
				t.Fatalf("treaty %d month %d: payment %v, want %v", k, t2, c.RecapturePayment[t2], want)
			}
		}
	}
	if mc := f.Ceded[0]; mc.ReserveEOM[17] != 0.5*f.Reserves[17] {
		t.Errorf("modco ceded reserve at the recapture %v, want %v", mc.ReserveEOM[17], 0.5*f.Reserves[17])
	}
}

// A treaty date with no valuation date to place it is an error. A date
// before the valuation date is not (ACT-175): reinsurance_standalone_test.go.
func TestTreatyDatesChecked(t *testing.T) {
	c := coinsurance("c", 0.5)
	undated, err := NewEngine(wlBasis(t), Config{Product: ProductWholeLife, HorizonMonths: 12})
	if err != nil {
		t.Fatal(err)
	}
	undated.SetReserveBasis(testReserves{})
	c.RecaptureDate = date(2026, 6, 30)
	if err := undated.SetTreaties(&reinsurance.Treaties{Treaties: []*reinsurance.Treaty{c}, SourceFile: "test.yaml"}); err == nil {
		t.Error("a recapture_date loads with no valuation date")
	}
}

// A coinsurance treaty taking effect at the valuation date: the cedant pays
// the ceded reserve (the initial premium) in month 1, and is otherwise
// ceded as always in force; the opening position is gross. So the cedant's
// PV of net flows plus the initial premium is the always-in-force run's.
// A ceding commission adds exactly its amount.
func TestEffectiveValuationDate(t *testing.T) {
	always := coinsurance("c", 0.4, 0.2)
	eff := coinsurance("c", 0.4, 0.2)
	eff.Effective = &reinsurance.Effective{ValuationDate: true}
	withComm := *eff
	withComm.InitialCedingCommission = 7
	ra := project(t, datedTreatyEngine(t, 36, always), wlPoint())
	re := project(t, datedTreatyEngine(t, 36, eff), wlPoint())
	rc := project(t, datedTreatyEngine(t, 36, &withComm), wlPoint())
	a, e := ra.Flows.Ceded[0], re.Flows.Ceded[0]
	initial := 0.4 * ra.Summary.OpeningReserve
	if e.InitialPremium[0] != initial || initial == 0 || e.ReserveBOM[0] != 0 || a.ReserveBOM[0] != initial {
		t.Fatalf("initial premium %v (want %v), ceded reserve BOM %v (want 0: gross at the opening)", e.InitialPremium[0], initial, e.ReserveBOM[0])
	}
	for m := 0; m < 36; m++ {
		if e.Share[m] != a.Share[m] || e.Premiums[m] != a.Premiums[m] || e.ReserveEOM[m] != a.ReserveEOM[m] ||
			e.NetEffect(m) != a.NetEffect(m)-e.InitialPremium[m] || (m > 0 && e.InitialPremium[m] != 0) {
			t.Fatalf("month %d: the initial premium is not the only difference", m)
		}
	}
	if got := re.PV.NetOutgoLessPremiums() - ra.PV.NetOutgoLessPremiums(); !near(got, initial, 1e-9) {
		t.Errorf("PV net outgo moves by %v, want the initial premium %v", got, initial)
	}
	comm := 7 * rc.Flows.InForce[0]
	if c := rc.Flows.Ceded[0]; c.CedingCommission[0] != comm || c.Settlement(0) != comm-initial {
		t.Errorf("ceding commission %v, want %v", c.CedingCommission[0], comm)
	}
	if got := re.PV.NetOutgoLessPremiums() - rc.PV.NetOutgoLessPremiums(); !near(got, comm, 1e-9) {
		t.Errorf("the commission moves the PV net outgo by %v, want %v", got, comm)
	}
}

// A treaty effective on a later date cedes nothing before the month
// containing it; at it, coinsurance takes the initial premium (the ceded
// reserve at the start of that month) and modco transfers nothing, its
// modco reserve starting there; a commission as a share of the ceded
// reserve is paid under both.
func TestEffectiveDate(t *testing.T) {
	const E = 5 // 2026-07-15 is in projection month 5 (July 2026)
	c := coinsurance("c", 0.5)
	m := modco("m", 0.5, scenarios.RateSource{Rate: 0.04})
	for _, tr := range []*reinsurance.Treaty{c, m} {
		tr.Effective = &reinsurance.Effective{Date: date(2026, 7, 15)}
		tr.InitialCedingCommissionPct = 0.1
	}
	for _, tr := range []*reinsurance.Treaty{c, m} {
		always := *tr
		always.Effective, always.InitialCedingCommissionPct = nil, 0
		r := project(t, datedTreatyEngine(t, 36, tr), wlPoint())
		ra := project(t, datedTreatyEngine(t, 36, &always), wlPoint())
		f, x, a := r.Flows, r.Flows.Ceded[0], ra.Flows.Ceded[0]
		ceded := 0.5 * f.Reserves[E-1]
		for k := 0; k < 36; k++ {
			switch {
			case k < E:
				if x.Share[k] != 0 || x.Premiums[k] != 0 || x.ReserveEOM[k] != 0 || x.NetEffect(k) != 0 {
					t.Fatalf("%s month %d: ceded before the effective date", tr.Form, k)
				}
			case k == E:
				wantIP, wantBOM := 0.0, ceded
				if tr.Form == reinsurance.Coinsurance {
					wantIP, wantBOM = ceded, 0
				}
				if x.InitialPremium[k] != wantIP || x.ReserveBOM[k] != wantBOM || x.CedingCommission[k] != 0.1*ceded || x.ModcoAdjustment[k] != a.ModcoAdjustment[k] {
					t.Fatalf("%s month %d: initial premium %v (want %v), ceded reserve BOM %v (want %v), commission %v (want %v)", tr.Form, k,
						x.InitialPremium[k], wantIP, x.ReserveBOM[k], wantBOM, x.CedingCommission[k], 0.1*ceded)
				}
			default:
				if x.Share[k] != a.Share[k] || x.Premiums[k] != a.Premiums[k] || x.NetEffect(k) != a.NetEffect(k) || x.Settlement(k) != 0 {
					t.Fatalf("%s month %d: differs from always in force after the effective date", tr.Form, k)
				}
			}
		}
	}
}

// New issues and an effective date: a policy issued before the date is in
// force at it and settles in its month, also one issued earlier in that
// month (a new issue is issued on the 1st: July 1 is before July 15, so it
// is in the block taken on at inception, ACT-175); one issued on the date
// or later is ceded from issue, with no settlement. A treaty effective on
// the 1st takes a new issue of that day from issue.
func TestEffectiveDateNewIssues(t *testing.T) {
	for _, tc := range []struct {
		effective      time.Time
		issue          time.Time
		issued, settle int // projection months; settle −1 for none
	}{
		{date(2026, 7, 15), date(2026, 4, 1), 2, 5}, {date(2026, 7, 15), date(2026, 7, 1), 5, 5}, {date(2026, 7, 15), date(2026, 9, 1), 7, -1},
		{date(2026, 7, 1), date(2026, 6, 1), 4, 5}, {date(2026, 7, 1), date(2026, 7, 1), 5, -1},
	} {
		c := coinsurance("c", 0.5)
		c.Effective = &reinsurance.Effective{Date: tc.effective} // projection month 5
		c.InitialCedingCommission = 3
		e := datedTreatyEngine(t, 36, c)
		e.SetAllowFutureIssue(true)
		mp := wlPoint()
		mp.IssueDate, mp.DurationMonths = tc.issue, 0
		f := project(t, e, mp).Flows
		x := f.Ceded[0]
		for k := 0; k < 36; k++ {
			wantShare := 0.0
			if k >= 5 && k >= tc.issued {
				wantShare = 0.5
			}
			wantComm := 0.0
			if k == tc.settle {
				wantComm = 3 * f.InForce[k]
			}
			if x.Share[k] != wantShare || x.CedingCommission[k] != wantComm || (k != tc.settle && x.InitialPremium[k] != 0) {
				t.Fatalf("issued in month %d, month %d: share %v (want %v), commission %v (want %v), initial premium %v", tc.issued, k,
					x.Share[k], wantShare, x.CedingCommission[k], wantComm, x.InitialPremium[k])
			}
		}
	}
}

// The summary's treaties and ceded shares are the first projection month's
// actual cession: a treaty effective after the valuation date, or recaptured
// in the first month, is left out, though a late one cedes from its
// effective month; one in force from the start is listed with its share.
func TestSummaryFirstMonthCession(t *testing.T) {
	const late = 6 // 2026-08-15 is in projection month 6 (August 2026)
	for _, form := range []reinsurance.Form{reinsurance.Coinsurance, reinsurance.YRT} {
		treaty := func() *reinsurance.Treaty {
			if form == reinsurance.YRT {
				return yrt(t, "x", 50000, reinsurance.NARDeathBenefit, 10)
			}
			return coinsurance("x", 0.5, 0.1)
		}
		want := 0.5
		if form == reinsurance.YRT {
			want = 0.75 // 1 less the retention of 50,000 on a face of 200,000
		}
		shares := func(s Summary) float64 { return s.CededShareCoins + s.CededShareYRT }

		always := project(t, datedTreatyEngine(t, 36, treaty()), wlPoint())
		if s := always.Summary; s.Treaties != "x" || shares(s) != want || always.Flows.Ceded[0].Share[0] != want {
			t.Errorf("%s in force from month 1: treaties %q, shares %v and %v, want x at %v", form, s.Treaties, s.CededShareCoins, s.CededShareYRT, want)
		}

		eff := treaty()
		eff.Effective = &reinsurance.Effective{Date: date(2026, 8, 15)}
		r := project(t, datedTreatyEngine(t, 36, eff), wlPoint())
		if s := r.Summary; s.Treaties != "" || s.CededShareCoins != 0 || s.CededShareYRT != 0 {
			t.Errorf("%s effective in month %d: treaties %q, shares %v and %v, want none", form, late+1, s.Treaties, s.CededShareCoins, s.CededShareYRT)
		}
		if c := r.Flows.Ceded[0]; c.Share[late-1] != 0 || c.Share[late] != want || r.PV.Ceded == (FlowPVs{}) {
			t.Errorf("%s effective in month %d: shares %v then %v, ceded PVs %+v: the flows should cede from it", form, late+1, c.Share[late-1], c.Share[late], r.PV.Ceded)
		}

		rec := treaty()
		rec.RecaptureDate = date(2026, 2, 15) // in projection month 0 (February 2026)
		r = project(t, datedTreatyEngine(t, 36, rec), wlPoint())
		if s := r.Summary; s.Treaties != "" || s.CededShareCoins != 0 || s.CededShareYRT != 0 {
			t.Errorf("%s recaptured in month 1: treaties %q, shares %v and %v, want none", form, s.Treaties, s.CededShareCoins, s.CededShareYRT)
		}
		for m, s := range r.Flows.Ceded[0].Share {
			if s != 0 {
				t.Fatalf("%s recaptured in month 1: share %v in month %d", form, s, m+1)
			}
		}
	}
}

// Past treaty events determine opening cover without paying them again.
func TestTreatyDatesAtClose(t *testing.T) {
	for _, recaptured := range []bool{false, true} {
		tr := coinsurance("c", 0.5)
		tr.Effective = &reinsurance.Effective{Date: date(2025, 12, 1)}
		tr.InitialCedingCommission = 25
		want := 0.5
		if recaptured {
			tr.RecaptureDate = date(2026, 1, 31)
			tr.RecaptureFee = 10
			want = 0
		}
		e := datedTreatyEngine(t, 12)
		if err := e.SetTreaties(&reinsurance.Treaties{AtClose: true, Treaties: []*reinsurance.Treaty{tr}}); err != nil {
			t.Fatal(err)
		}
		c := project(t, e, wlPoint()).Flows.Ceded[0]
		for m, share := range c.Share {
			if share != want || c.InitialPremium[m] != 0 || c.CedingCommission[m] != 0 || c.RecapturePayment[m] != 0 {
				t.Fatalf("recaptured %v, month %d: share %v, want %v, settlement %v, want 0", recaptured, m, share, want, c.Settlement(m))
			}
		}
	}
}
