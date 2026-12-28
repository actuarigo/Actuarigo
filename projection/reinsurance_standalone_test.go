package projection

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/reinsurance"
	"github.com/actuarigo/actuarigo/scenarios"
)

// ACT-175 (K70): a standalone projection dated after a treaty's start or
// full recapture runs with the ACT-71 treatment a close gives the same
// dates. The engines here are standalone (Treaties.AtClose false) and
// valued at 2026-01-31, so projection month 0 is February 2026.

// standaloneEngine is datedTreatyEngine returning SetTreaties' error.
func standaloneEngine(t *testing.T, valuation time.Time, months int, ts ...*reinsurance.Treaty) (*Engine, error) {
	t.Helper()
	e, err := NewEngine(wlBasis(t), Config{Product: ProductWholeLife, HorizonMonths: months, ValuationDate: valuation})
	if err != nil {
		t.Fatal(err)
	}
	e.SetReserveBasis(testReserves{})
	return e, e.SetTreaties(&reinsurance.Treaties{Treaties: ts, SourceFile: "test.yaml"})
}

// cededColumns are the ceded quantities compared month by month: shares,
// premiums, allowances, recoveries, reserves, settlements and the net.
func cededColumns(c *CededFlows, m int) []float64 {
	return []float64{c.Share[m], c.Premiums[m], c.Allowances[m], c.DeathBenefits[m], c.Surrenders[m], c.Maturities[m],
		c.ReserveBOM[m], c.ReserveEOM[m], c.ModcoAdjustment[m], c.NAR[m], c.YRTPremiums[m],
		c.InitialPremium[m], c.CedingCommission[m], c.RecapturePayment[m], c.Settlement(m), c.NetEffect(m)}
}

var cededColumnNames = []string{"share", "premiums", "allowances", "death benefits", "surrenders", "maturities",
	"reserve BOM", "reserve EOM", "modco adjustment", "NAR", "YRT premiums",
	"initial premium", "ceding commission", "recapture payment", "settlement", "net effect"}

// datedForms are one treaty of each form, with every settlement a date can
// trigger: an initial commission (amount and share of reserve) and a
// recapture fee.
func datedForms(t *testing.T) []*reinsurance.Treaty {
	c := coinsurance("c", 0.5, 0.2)
	m := modco("m", 0.5, scenarios.RateSource{Rate: 0.04})
	y := yrt(t, "y", 50000, reinsurance.NARDeathBenefit, 12)
	for _, tr := range []*reinsurance.Treaty{c, m} {
		tr.InitialCedingCommission, tr.InitialCedingCommissionPct = 25, 0.05
	}
	return []*reinsurance.Treaty{c, m, y}
}

func withDates(tr *reinsurance.Treaty, effective, recapture time.Time) *reinsurance.Treaty {
	x := *tr
	if !effective.IsZero() {
		x.Effective = &reinsurance.Effective{Date: effective}
	}
	x.RecaptureDate = recapture
	if !recapture.IsZero() {
		x.RecaptureFee = 10
	}
	return &x
}

// Before, on and after inception and full recapture, for each form, the
// standalone projection runs and matches an independent control built from
// treaties the engine already projected before ACT-175: an undated treaty
// (in force from month 0, no settlement), no treaty at all (all ceded
// columns 0), or the same dates on a close.
func TestStandaloneTreatyDates(t *testing.T) {
	const n = 36
	val := date(2026, 1, 31)
	var zero time.Time
	for _, base := range datedForms(t) {
		undated := withDates(base, zero, zero)
		undated.InitialCedingCommission, undated.InitialCedingCommissionPct = 0, 0
		cases := []struct {
			name                 string
			effective, recapture time.Time
			// control: "undated", "none" (no cover), or "close" (the same
			// treaty with AtClose), or "undatedRecapture" (no start, the
			// same recapture date).
			control string
		}{
			{"inception a year before", date(2025, 1, 31), zero, "undated"},
			{"inception the day before", date(2026, 1, 30), zero, "undated"},
			{"recapture a month before", zero, date(2025, 12, 31), "none"},
			{"recapture on the valuation date", zero, val, "none"},
			{"both before", date(2024, 6, 30), date(2025, 12, 31), "none"},
			{"inception before, recapture during", date(2025, 6, 30), date(2026, 11, 15), "undatedRecapture"},
		}
		for _, tc := range cases {
			t.Run(string(base.Form)+"/"+tc.name, func(t *testing.T) {
				tr := withDates(base, tc.effective, tc.recapture)
				e, err := standaloneEngine(t, val, n, tr)
				if err != nil {
					t.Fatalf("the standalone projection refuses: %v", err)
				}
				got := project(t, e, wlPoint())
				// The same file on a close: ACT-71's treatment, reused.
				ce, err := NewEngine(wlBasis(t), Config{Product: ProductWholeLife, HorizonMonths: n, ValuationDate: val})
				if err != nil {
					t.Fatal(err)
				}
				ce.SetReserveBasis(testReserves{})
				if err := ce.SetTreaties(&reinsurance.Treaties{AtClose: true, Treaties: []*reinsurance.Treaty{tr}}); err != nil {
					t.Fatal(err)
				}
				atClose := project(t, ce, wlPoint())
				var want *CededFlows
				switch tc.control {
				case "undated":
					want = &project(t, datedTreatyEngine(t, n, undated), wlPoint()).Flows.Ceded[0]
				case "undatedRecapture":
					u := withDates(undated, zero, tc.recapture)
					want = &project(t, datedTreatyEngine(t, n, u), wlPoint()).Flows.Ceded[0]
				}
				c, cc := &got.Flows.Ceded[0], &atClose.Flows.Ceded[0]
				settlements := 0
				for m := 0; m < n; m++ {
					g, gc := cededColumns(c, m), cededColumns(cc, m)
					for k := range g {
						w := 0.0
						if want != nil {
							w = cededColumns(want, m)[k]
						}
						if g[k] != w || g[k] != gc[k] {
							t.Fatalf("month %d %s: %v, control %v, close %v", m, cededColumnNames[k], g[k], w, gc[k])
						}
					}
					if c.InitialPremium[m] != 0 || c.CedingCommission[m] != 0 {
						t.Fatalf("month %d: the past inception is paid again", m)
					}
					if c.RecapturePayment[m] != 0 {
						settlements++
					}
				}
				// A recapture inside the projection settles exactly once;
				// a past one never.
				if wantN := map[bool]int{true: 1, false: 0}[tc.control == "undatedRecapture"]; settlements != wantN {
					t.Errorf("%d recapture settlements, want %d", settlements, wantN)
				}
				if got.PV.NetOutgoLessPremiums() != atClose.PV.NetOutgoLessPremiums() {
					t.Errorf("PV net outgo %v, close %v", got.PV.NetOutgoLessPremiums(), atClose.PV.NetOutgoLessPremiums())
				}
			})
		}
	}
}

// The boundaries that already ran keep their meaning: an inception on the
// valuation date or after it settles once, in its month; a recapture the
// day after the valuation date settles once, at the start of month 0; a
// treaty with neither date is unchanged.
func TestStandaloneTreatyDateBoundaries(t *testing.T) {
	const n = 24
	val := date(2026, 1, 31)
	var zero time.Time
	c := coinsurance("c", 0.5, 0.2)
	c.InitialCedingCommission = 25
	for _, tc := range []struct {
		name                 string
		effective, recapture time.Time
		incMonth, recMonth   int // the settling month, -1 for none
	}{
		{"inception on the valuation date", val, zero, 0, -1},
		{"inception the day after", date(2026, 2, 1), zero, 0, -1},
		{"inception during", date(2026, 7, 15), zero, 5, -1},
		{"recapture the day after", zero, date(2026, 2, 1), -1, 0},
		{"recapture during", zero, date(2026, 11, 15), -1, 8},
		{"neither", zero, zero, -1, -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, err := standaloneEngine(t, val, n, withDates(c, tc.effective, tc.recapture))
			if err != nil {
				t.Fatal(err)
			}
			f := project(t, e, wlPoint()).Flows.Ceded[0]
			for m := 0; m < n; m++ {
				if inc := f.InitialPremium[m] != 0 && f.CedingCommission[m] != 0; inc != (m == tc.incMonth) {
					t.Errorf("month %d: inception settlement %v %v, want it only in month %d", m, f.InitialPremium[m], f.CedingCommission[m], tc.incMonth)
				}
				if rec := f.RecapturePayment[m] != 0; rec != (m == tc.recMonth) {
					t.Errorf("month %d: recapture payment %v, want one only in month %d", m, f.RecapturePayment[m], tc.recMonth)
				}
			}
		})
	}
}

// What still stops: dates with no valuation date, and a treaty starting on
// the valuation date but recaptured by then.
func TestStandaloneTreatyDatesRefused(t *testing.T) {
	val := date(2026, 1, 31)
	var zero time.Time
	onVal := coinsurance("c", 0.5)
	onVal.Effective = &reinsurance.Effective{ValuationDate: true}
	onVal.RecaptureDate = val
	if _, err := standaloneEngine(t, val, 12, onVal); err == nil || !strings.Contains(err.Error(), "takes effect on the valuation date 2026-01-31, but its recapture date 2026-01-31 is not after it") {
		t.Errorf("valuation_date start, recaptured by then: %v", err)
	}
	if _, err := standaloneEngine(t, time.Time{}, 12, withDates(coinsurance("c", 0.5), date(2025, 6, 30), zero)); err == nil ||
		!strings.Contains(err.Error(), "need the projection's valuation date") {
		t.Errorf("dates with no valuation date: %v", err)
	}
}

// Eligibility of an in-force-only or new-business-only treaty with a dated
// effective is judged by the policy's issue date against that date (the
// owner's decision, ACT-175; reinsurance.Treaty.CoversIssued): in force at
// inception is issued before it, even in the same month; new business is
// issued on it or later. Nothing is backdated and nothing is rounded to a
// month. The same rule holds for in-force records and new issues of the
// projection, for a start before or after the valuation date, standalone
// or at a close. A treaty with no date or effective: valuation_date keeps
// the valuation date's convention. Each covered case cedes exactly as the
// same treaty covering every policy (its inception settlement included),
// and each one left out cedes nothing.
func TestScopedTreatyEligibilityAtInception(t *testing.T) {
	const n = 36
	val := date(2026, 1, 31) // projection month 0 is February 2026
	var zero time.Time
	type pol struct {
		name   string
		mp     func() ModelPoint
		issued time.Time
		month  int // issue month in projection months
	}
	byDuration := func(dur int) func() ModelPoint { // a record with no issue date: the 1st of its issue month
		return func() ModelPoint { mp := wlPoint(); mp.DurationMonths = dur; return mp }
	}
	byDate := func(d time.Time) func() ModelPoint {
		return func() ModelPoint { mp := wlPoint(); mp.IssueDate, mp.DurationMonths = d, 0; return mp }
	}
	pols := []pol{
		{"in force, issued May 2025 (no date)", byDuration(9), date(2025, 5, 1), -9},
		{"in force, issued 2025-06-01 (no date)", byDuration(8), date(2025, 6, 1), -8},
		{"in force, issued 2025-06-08", byDate(date(2025, 6, 8)), date(2025, 6, 8), -8},
		{"in force, issued 2025-06-15", byDate(date(2025, 6, 15)), date(2025, 6, 15), -8},
		{"in force, issued 2025-06-25", byDate(date(2025, 6, 25)), date(2025, 6, 25), -8},
		{"in force, issued July 2025 (no date)", byDuration(7), date(2025, 7, 1), -7},
		{"new issue 2026-04-01", byDate(date(2026, 4, 1)), date(2026, 4, 1), 2},
		{"new issue 2026-07-01", byDate(date(2026, 7, 1)), date(2026, 7, 1), 5},
		{"new issue 2026-09-01", byDate(date(2026, 9, 1)), date(2026, 9, 1), 7},
	}
	for _, effective := range []time.Time{
		date(2025, 6, 15), // past, mid-month: June 8 is in force at it, June 25 new business
		date(2025, 6, 1),  // past, on a 1st: a record issued that day is new business
		date(2026, 7, 15), // future, mid-month: the July 1 new issue is in force at it
		date(2026, 7, 1),  // future, on a 1st: the July 1 new issue is new business
	} {
		for _, scope := range []reinsurance.Scope{reinsurance.ScopeInforceOnly, reinsurance.ScopeNewBusinessOnly} {
			for _, atClose := range []bool{false, true} {
				tr := withDates(coinsurance("c", 0.5, 0.2), effective, zero)
				tr.InitialCedingCommission, tr.AppliesTo = 3, scope
				all := withDates(coinsurance("c", 0.5, 0.2), effective, zero)
				all.InitialCedingCommission = 3
				e := scopeEngine(t, val, n, atClose, tr)
				ea := scopeEngine(t, val, n, atClose, all)
				for _, p := range pols {
					covered := p.issued.Before(effective) == (scope == reinsurance.ScopeInforceOnly)
					if tr.CoversIssued(p.issued, p.month > 0) != covered {
						t.Fatalf("CoversIssued disagrees for %s", p.name)
					}
					got := project(t, e, p.mp()).Flows.Ceded[0]
					want := project(t, ea, p.mp()).Flows.Ceded[0]
					for m := range n {
						g := cededColumns(&got, m)
						for k := range g {
							w := 0.0
							if covered {
								w = cededColumns(&want, m)[k]
							}
							if g[k] != w {
								t.Fatalf("effective %s, %s, close %v, %s (covered %v), month %d %s: %v, want %v",
									effective.Format("2006-01-02"), scope, atClose, p.name, covered, m, cededColumnNames[k], g[k], w)
							}
						}
					}
				}
			}
		}
	}
	// No date, and effective: valuation_date: the valuation date's
	// convention (in-force only: the in-force file; new business only: the
	// projection's new issues), as before.
	for _, eff := range []*reinsurance.Effective{nil, {ValuationDate: true}} {
		for _, scope := range []reinsurance.Scope{reinsurance.ScopeInforceOnly, reinsurance.ScopeNewBusinessOnly} {
			tr := coinsurance("c", 0.5, 0.2)
			tr.Effective, tr.AppliesTo = eff, scope
			e := scopeEngine(t, val, n, false, tr)
			for _, p := range pols {
				covered := (p.month < 0) == (scope == reinsurance.ScopeInforceOnly)
				if c := project(t, e, p.mp()).Flows.Ceded[0]; (c.Share[max(p.month, 0)] != 0) != covered {
					t.Errorf("effective %v, %s, %s: share %v, covered want %v", eff, scope, p.name, c.Share[max(p.month, 0)], covered)
				}
			}
		}
	}
}

// A policy in force at inception that a projection valued before it sees as
// a new issue of the inception month (issued 2026-07-01, treaty effective
// 2026-07-15) is in the block the treaty takes on: in-force only covers it
// and pays its inception settlement (the initial premium on its ceded
// reserve and the commission per policy) in July, as for the in-force
// records. Issued on the effective date it is new business: new business
// only cedes it from issue, with no settlement.
func TestInceptionSettlementStartMonthIssue(t *testing.T) {
	val := date(2026, 1, 31)
	var zero time.Time
	for _, tc := range []struct {
		effective time.Time
		scope     reinsurance.Scope
		settles   bool
	}{
		{date(2026, 7, 15), reinsurance.ScopeInforceOnly, true},
		{date(2026, 7, 1), reinsurance.ScopeNewBusinessOnly, false},
	} {
		tr := withDates(coinsurance("c", 0.5, 0.2), tc.effective, zero)
		tr.InitialCedingCommission, tr.AppliesTo = 3, tc.scope
		mp := wlPoint()
		mp.IssueDate, mp.DurationMonths = date(2026, 7, 1), 0
		r := project(t, scopeEngine(t, val, 24, false, tr), mp)
		c := r.Flows.Ceded[0]
		if c.Share[5] != 0.5 {
			t.Fatalf("%s from %s: July share %v, want 0.5", tc.scope, tc.effective.Format("2006-01-02"), c.Share[5])
		}
		for m := range 24 {
			if wantComm := 3 * r.Flows.InForce[m]; (m == 5 && tc.settles) != (c.CedingCommission[m] != 0) || (m == 5 && tc.settles && c.CedingCommission[m] != wantComm) {
				t.Fatalf("%s from %s, month %d: ceding commission %v, settles %v", tc.scope, tc.effective.Format("2006-01-02"), m, c.CedingCommission[m], tc.settles)
			}
		}
	}
}

// The initial premium is the share of the gross reserve at the start of the
// treaty's first month, the reserve of the month-end before. A policy issued
// on July 1 has none then, so under a treaty effective July 15 it pays the
// commission and no initial premium. One issued on June 1 pays its share.
func TestInitialPremiumStartMonthIssue(t *testing.T) {
	var zero time.Time
	for _, issue := range []time.Time{date(2026, 6, 1), date(2026, 7, 1)} {
		tr := withDates(coinsurance("c", 0.5, 0.2), date(2026, 7, 15), zero)
		tr.InitialCedingCommission, tr.AppliesTo = 3, reinsurance.ScopeInforceOnly
		mp := wlPoint()
		mp.IssueDate, mp.DurationMonths = issue, 0
		f := project(t, scopeEngine(t, date(2026, 1, 31), 24, false, tr), mp).Flows
		c, before := f.Ceded[0], f.Reserves[4] // June 30; July is projection month 5
		if carried := issue.Month() == time.June; carried != (before != 0) || f.Reserves[5] == 0 || c.CedingCommission[5] == 0 {
			t.Fatalf("issued %s: reserve %v on June 30 and %v on July 31, commission %v: the case tests nothing",
				issue.Format("2006-01-02"), before, f.Reserves[5], c.CedingCommission[5])
		}
		for m, got := range c.InitialPremium {
			want := 0.0
			if m == 5 {
				want = 0.5 * before
			}
			if math.Abs(got-want) > 1e-9*math.Max(1, math.Abs(want)) {
				t.Errorf("issued %s, month %d: initial premium %v, want %v", issue.Format("2006-01-02"), m, got, want)
			}
		}
	}
}

// scopeEngine is a dated engine allowing new issues, standalone or a close.
func scopeEngine(t *testing.T, val time.Time, n int, atClose bool, ts ...*reinsurance.Treaty) *Engine {
	t.Helper()
	e, err := NewEngine(wlBasis(t), Config{Product: ProductWholeLife, HorizonMonths: n, ValuationDate: val})
	if err != nil {
		t.Fatal(err)
	}
	e.SetReserveBasis(testReserves{})
	e.SetAllowFutureIssue(true)
	if err := e.SetTreaties(&reinsurance.Treaties{AtClose: atClose, Treaties: ts, SourceFile: "test.yaml"}); err != nil {
		t.Fatal(err)
	}
	return e
}

// A treaty taking effect and recaptured in the same projection month never
// cedes (monthly, the month is recaptured before it is covered): it is
// refused, standalone and at a close, rather than run with no cover. In
// consecutive months it cedes for one month and settles the recapture in
// it. Both dates before the valuation date: nothing to cede or refuse.
func TestSameMonthInceptionAndRecapture(t *testing.T) {
	val := date(2026, 1, 31)
	for _, atClose := range []bool{false, true} {
		e, err := NewEngine(wlBasis(t), Config{Product: ProductWholeLife, HorizonMonths: 24, ValuationDate: val})
		if err != nil {
			t.Fatal(err)
		}
		e.SetReserveBasis(testReserves{})
		same := withDates(coinsurance("c", 0.5), date(2026, 3, 1), date(2026, 3, 20))
		if err := e.SetTreaties(&reinsurance.Treaties{AtClose: atClose, Treaties: []*reinsurance.Treaty{same}}); err == nil ||
			!strings.Contains(err.Error(), "treaty c takes effect 2026-03-01 and is recaptured 2026-03-20, in the same projection month: monthly, it would never cede") {
			t.Errorf("close %v, same month: %v", atClose, err)
		}
		next := withDates(coinsurance("c", 0.5), date(2026, 3, 1), date(2026, 4, 1))
		if err := e.SetTreaties(&reinsurance.Treaties{AtClose: atClose, Treaties: []*reinsurance.Treaty{next}}); err != nil {
			t.Fatal(err)
		}
		c := project(t, e, wlPoint()).Flows.Ceded[0]
		for m := range 24 {
			if (c.Share[m] != 0) != (m == 1) || (c.InitialPremium[m] != 0) != (m == 1) || (c.RecapturePayment[m] != 0) != (m == 1) {
				t.Fatalf("close %v, March to April, month %d: share %v, initial premium %v, recapture %v", atClose, m, c.Share[m], c.InitialPremium[m], c.RecapturePayment[m])
			}
		}
		past := withDates(coinsurance("c", 0.5), date(2025, 3, 1), date(2025, 3, 20))
		if err := e.SetTreaties(&reinsurance.Treaties{AtClose: atClose, Treaties: []*reinsurance.Treaty{past}}); err != nil {
			t.Errorf("close %v, both in a past month: %v", atClose, err)
		}
	}
}

// A later start against the continuous projection: one projection from
// 2026-01-31 with the treaty starting 2026-03-15 (month 1), and one from
// 2026-04-30 (three months on) of the same policy rolled forward. The
// later one's opening ceded reserve is the continuous run's ceded reserve
// at the end of month 2, and every later ceded flow is the continuous
// one's, scaled by the policies still in force; the inception settlement
// in month 1 happened before it starts and is not paid again. The same
// with a recapture 2026-03-15: the continuous run settles it in month 0
// (the last ceded month), the later run has nothing to settle or cede.
func TestStandaloneLaterStartMatchesContinuous(t *testing.T) {
	const n, k = 48, 3
	var zero time.Time
	for _, tc := range []struct {
		name                 string
		effective, recapture time.Time
	}{
		{"inception", date(2026, 3, 15), zero},
		{"recapture", zero, date(2026, 3, 15)},
		{"inception then recapture", date(2026, 3, 15), date(2027, 6, 15)},
	} {
		for _, base := range datedForms(t)[:2] {
			t.Run(tc.name+"/"+string(base.Form), func(t *testing.T) {
				tr := withDates(base, tc.effective, tc.recapture)
				ce, err := standaloneEngine(t, date(2026, 1, 31), n, tr)
				if err != nil {
					t.Fatal(err)
				}
				le, err := standaloneEngine(t, date(2026, 4, 30), n-k, tr)
				if err != nil {
					t.Fatalf("the later start refuses: %v", err)
				}
				mp := wlPoint()
				cont := project(t, ce, mp)
				mp.DurationMonths += k
				later := project(t, le, mp)
				scale := later.Flows.InForce[0] / cont.Flows.InForce[k]
				cc, lc := &cont.Flows.Ceded[0], &later.Flows.Ceded[0]
				if !tc.effective.IsZero() {
					if cc.CedingCommission[1] == 0 || (base.Form == reinsurance.Coinsurance) == (cc.InitialPremium[1] == 0) {
						t.Fatal("the continuous run has no inception settlement in month 1")
					}
				}
				if !tc.recapture.IsZero() && tc.effective.IsZero() && cc.RecapturePayment[0] == 0 {
					t.Fatal("the continuous run has no recapture settlement in month 0")
				}
				// Opening state: the reserve the reinsurer holds at 2026-04-30.
				if w := scale * cc.ReserveEOM[k-1]; !relNear(lc.ReserveBOM[0], w, 1e-9) {
					t.Errorf("opening ceded reserve %v, want the continuous month-%d end %v", lc.ReserveBOM[0], k-1, w)
				}
				for m := 0; m < n-k; m++ {
					g, w := cededColumns(lc, m), cededColumns(cc, m+k)
					for j := range g {
						f := scale
						if j == 0 { // the share is per policy
							f = 1
						}
						if !relNear(g[j], f*w[j], 1e-9) {
							t.Fatalf("later month %d %s: %v, continuous month %d × %v = %v", m, cededColumnNames[j], g[j], m+k, f, f*w[j])
						}
					}
				}
			})
		}
	}
}

// Successive valuation dates, one treaty file: 50% coinsurance taking
// effect 2026-03-15 and recaptured 2027-06-15, in force only, new business
// only or every policy. Valued 2026-01-31, 2026-04-30 and 2026-07-31, over
// horizons ending together. Policies issued June 2025, February 2026,
// 2026-03-01 (before the date, in its month: in force at inception) and
// May 2026 are in force or new issues according to the valuation date. A policy's cover never changes
// with the valuation date: each later run's ceded flows are the earliest
// run's in the same calendar months, scaled by the policies in force
// (new issues of the first run are records of the later ones); the
// inception settles once, in the run before it, and the recapture once,
// in the run containing it.
func TestScopedTreatySuccessiveValuations(t *testing.T) {
	end := date(2029, 1, 31)
	vals := []time.Time{date(2026, 1, 31), date(2026, 4, 30), date(2026, 7, 31)}
	months := func(a, b time.Time) int { return (b.Year()-a.Year())*12 + int(b.Month()) - int(a.Month()) }
	issues := []time.Time{date(2025, 6, 1), date(2026, 2, 1), date(2026, 3, 1), date(2026, 5, 1)}
	for _, scope := range []reinsurance.Scope{reinsurance.ScopeAll, reinsurance.ScopeInforceOnly, reinsurance.ScopeNewBusinessOnly} {
		tr := withDates(coinsurance("c", 0.5, 0.2), date(2026, 3, 15), date(2027, 6, 15))
		tr.AppliesTo, tr.InitialCedingCommission = scope, 3
		for _, issue := range issues {
			var first *Result
			var firstVal time.Time
			inceptions, recaptures := 0, 0
			for _, val := range vals {
				n := months(val, end)
				e := scopeEngine(t, val, n, false, tr)
				mp := wlPoint()
				mp.IssueDate, mp.DurationMonths = issue, 0
				if !issue.After(val) {
					mp.PolicyCount = 10 // the record as the valuation date's in-force file gives it
				}
				r := project(t, e, mp)
				c := &r.Flows.Ceded[0]
				for m := range n {
					if c.InitialPremium[m] != 0 || c.CedingCommission[m] != 0 {
						inceptions++
					}
					if c.RecapturePayment[m] != 0 {
						recaptures++
					}
				}
				if first == nil {
					first, firstVal = &r, val
					continue
				}
				k := months(firstVal, val)
				fc := &first.Flows.Ceded[0]
				// The later run starts with the policies in force then.
				lm := max(0, months(val, issue))
				scale := r.Flows.InForce[lm] / first.Flows.InForce[lm+k]
				for m := lm; m < n; m++ {
					g, w := cededColumns(c, m), cededColumns(fc, m+k)
					for j := range g {
						f := scale
						if j == 0 {
							f = 1
						}
						if j == 11 || j == 12 || j == 14 { // settlements at inception: in the first run only, checked below
							continue
						}
						if !relNear(g[j], f*w[j], 1e-9) {
							t.Fatalf("%s, issued %s, valued %s month %d %s: %v, first run month %d × %v = %v",
								scope, issue.Format("2006-01"), val.Format("2006-01-02"), m, cededColumnNames[j], g[j], m+k, f, f*w[j])
						}
					}
				}
			}
			start := date(2026, 3, 15)
			covered := map[reinsurance.Scope]bool{reinsurance.ScopeAll: true,
				reinsurance.ScopeInforceOnly: issue.Before(start), reinsurance.ScopeNewBusinessOnly: !issue.Before(start)}[scope]
			wantInception, wantRecapture := 0, 0
			if covered {
				wantRecapture = len(vals) // each run reaches June 2027
				if issue.Before(start) {
					wantInception = 1 // in force at inception: only the run valued before it pays it
				}
			}
			if inceptions != wantInception || recaptures != wantRecapture {
				t.Errorf("%s, issued %s: %d inception settlements over the runs, want %d; %d runs settle the recapture, want %d",
					scope, issue.Format("2006-01"), inceptions, wantInception, recaptures, wantRecapture)
			}
		}
	}
}
