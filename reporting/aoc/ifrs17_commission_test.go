package aoc

import (
	"encoding/csv"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting/compile"
)

// The mixed fixture's whole life commission rates (assumptions/wl.yaml):
// the upfront share of premium paid in policy year 1, and the trail's
// element 0, paid in policy year 2.
const (
	wlUpfront = 0.90
	wlTrail2  = 0.05
)

// monthlyWL puts the mixed fixture's whole life records on monthly
// premiums (a twelfth of the annual premium, made up for the test), so
// policy year 1 commission is paid after the first close.
func monthlyWL(t *testing.T, dir string) {
	t.Helper()
	for _, path := range []string{filepath.Join(dir, "inforce", "wl.csv"), filepath.Join(dir, "inforce", "2026-04-30", "wl.csv")} {
		f, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		rows, err := csv.NewReader(f).ReadAll()
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
		mode, prem := col(t, rows[0], "premium_mode"), col(t, rows[0], "modal_premium")
		var b strings.Builder
		b.WriteString(strings.Join(rows[0], ",") + "\n")
		for _, r := range rows[1:] {
			annual, err := strconv.ParseFloat(r[prem], 64)
			if err != nil {
				t.Fatal(err)
			}
			r[mode], r[prem] = "monthly", fmt.Sprintf("%.2f", annual/12)
			b.WriteString(strings.Join(r, ",") + "\n")
		}
		write(t, path, b.String())
	}
}

// col is a header's column index.
func col(t *testing.T, header []string, name string) int {
	t.Helper()
	for i, h := range header {
		if h == name {
			return i
		}
	}
	t.Fatalf("no column %s", name)
	return -1
}

// issueDates are an in-force file's issue dates by record.
func issueDates(t *testing.T, path string) map[string]time.Time {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	id, at := col(t, rows[0], "id"), col(t, rows[0], "issue_date")
	out := map[string]time.Time{}
	for _, r := range rows[1:] {
		d, err := time.Parse("2006-01-02", r[at])
		if err != nil {
			t.Fatal(err)
		}
		out[r[id]] = d
	}
	return out
}

// TestIFRS17CommissionYear1 (IP1 §3, D3): on the mixed fixture's whole life
// line on monthly premiums, the commission paid on policies in policy year
// 1 is in a cohort's acquisition component and the rest in its expenses.
// For each whole life cohort whose records share their duration at the
// first close, by hand from the commission rates and the premiums: policy
// year 1 commission is the upfront share of the premiums of the months
// before the first anniversary (the first 12 months checked one by one
// against the projection's commissions, the trail after); the acquisition
// component's present value is the acquisition expenses' plus that
// commission's, the expenses component the maintenance, premium tax and
// the later commission's; their sum is the old split's (the fulfillment
// cash flows' total, and so the margin at initial recognition, do not
// move). The first close's monthly paths, which the second close's
// expected amounts read, carry the commission the same way, so the second
// close's insurance revenue takes the period's expected expenses without
// policy year 1 commission and recovers the acquisition cash flows by
// coverage units: its acquisition not yet recovered at the first close is
// the acquisition component, policy year 1 commission in it, and the
// second close recovers it by hand in the ratio of the period's coverage
// units (the first close's path) to those of the period and those still to
// come at the second close; for a cohort with the same records at both
// closes and no loss component, the second close's insurance revenue is,
// by hand, the period's expected claims and expenses, the risk adjustment
// released, the margin released and that recovery.
func TestIFRS17CommissionYear1(t *testing.T) {
	c := newCSMChainWith(t, false, 1, monthlyWL)
	c.closes(t, csmClose{date: csmD1}, csmClose{date: csmD2})
	p1, p2 := c.ps[0], c.ps[1]
	valuation, err := time.Parse("2006-01-02", csmD1)
	if err != nil {
		t.Fatal(err)
	}
	issued := issueDates(t, filepath.Join(c.dir, "inforce", "wl.csv"))
	D := handFlat(marketCurve(t, c, csmD1))
	at := func(m int, tau float64) float64 { return D(m) * math.Pow(D(m+1)/D(m), tau) }
	near := func(a, b float64) bool { return math.Abs(a-b) <= 1e-6*math.Max(1, math.Abs(b)) }
	checked, revenueChecked, moved := 0, 0, 0.0
	for _, u := range sortedUnits(units(t, p1)) {
		lines := units(t, p1)[u]
		ids := lines["wl"]
		if len(ids) == 0 || len(lines) != 1 {
			continue
		}
		d := -1
		for _, id := range ids {
			dur := projection.ValuationDuration(issued[id], valuation)
			if d >= 0 && dur != d {
				d = -2
				break
			}
			d = dur
		}
		if d < 0 {
			continue // records of several durations: not split by hand from the cohort's totals
		}
		a := closingAggregate(t, c, 0, "ifrs17/base/unit="+u, "wl")
		tm := a.Timing
		year1 := make([]float64, a.Len())
		var acq, exp, oldSplit float64
		for m := range a.Len() {
			if d+m < 12 {
				year1[m] = wlUpfront * a.Premiums[m]
			}
			if m < 12 {
				want := year1[m]
				if d+m >= 12 {
					want = wlTrail2 * a.Premiums[m]
				}
				if !near(a.Commissions[m], want) || !near(a.NetCommissionsYear1(m), year1[m]) {
					t.Errorf("%s month %d (duration %d): commissions %.6f, policy year 1 %.6f; by hand %.6f, %.6f", u, m, d, a.Commissions[m], a.NetCommissionsYear1(m), want, year1[m])
				}
			}
			maint := a.Expenses[m] - a.AcqExpenses[m] - a.PremiumTax[m]
			acq += a.AcqExpenses[m]*at(m, tm.Acquisition) + year1[m]*at(m, tm.Commissions)
			exp += maint*at(m, tm.Maintenance) + a.PremiumTax[m]*at(m, tm.PremiumTax) + (a.NetCommissions(m)-year1[m])*at(m, tm.Commissions)
			oldSplit += maint*at(m, tm.Maintenance) + a.PremiumTax[m]*at(m, tm.PremiumTax) + a.NetCommissions(m)*at(m, tm.Commissions) + a.AcqExpenses[m]*at(m, tm.Acquisition)
		}
		gotAcq, gotExp := scalar(t, p1, "ifrs17/fcf_current/unit="+u+"/acquisition"), scalar(t, p1, "ifrs17/fcf_current/unit="+u+"/expenses")
		if !csmNear(gotAcq, acq) || !csmNear(gotExp, exp) {
			t.Errorf("%s: acquisition %.6f, expenses %.6f; by hand %.6f, %.6f", u, gotAcq, gotExp, acq, exp)
		}
		if !csmNear(gotAcq+gotExp, oldSplit) {
			t.Errorf("%s: acquisition and expenses %.6f, all commission in expenses %.6f", u, gotAcq+gotExp, oldSplit)
		}
		// The paths the second close's expected amounts read (month i the
		// i-th month after the close).
		pa, pe, pc := path(t, p1, "ifrs17/fcf_locked/unit="+u+"/acquisition"), path(t, p1, "ifrs17/fcf_locked/unit="+u+"/expenses"), path(t, p1, "ifrs17/fcf_locked/unit="+u+"/claims")
		for m := range min(12, a.Len()) {
			maint := a.Expenses[m] - a.AcqExpenses[m] - a.PremiumTax[m]
			if !near(pa[m+1], a.AcqExpenses[m]+year1[m]) || !near(pe[m+1], maint+a.PremiumTax[m]+a.NetCommissions(m)-year1[m]) {
				t.Errorf("%s month %d: paths acquisition %.6f expenses %.6f; by hand %.6f, %.6f", u, m, pa[m+1], pe[m+1], a.AcqExpenses[m]+year1[m], maint+a.PremiumTax[m]+a.NetCommissions(m)-year1[m])
			}
		}
		for m := range 3 {
			moved += year1[m]
		}
		// The recovery at the second close, by hand from the cohort's
		// acquisition not yet recovered at the first close (the
		// acquisition component: no acquisition cash before it) and its
		// coverage units: those of the period, the first close's path over
		// its months, against those still to come at the second close.
		it1, it2 := csmItems(t, p1, u), csmItems(t, p2, u)
		if !csmNear(it1["acquisition_unrecovered"], gotAcq) {
			t.Errorf("%s: acquisition not yet recovered %.6f, the acquisition component %.6f", u, it1["acquisition_unrecovered"], gotAcq)
		}
		if !slices.Equal(slices.Sorted(slices.Values(units(t, p2)[u]["wl"])), slices.Sorted(slices.Values(ids))) || it1["loss_component"] != 0 || it2["loss_component"] != 0 {
			checked++
			continue // contracts joining, or a loss component: not this hand calculation
		}
		n := monthsBetween(t, csmD1, csmD2)
		cuPeriod := sumPath(path(t, p1, "ifrs17/fcf_locked/unit="+u+"/"+compile.IFRS17CoverageUnitsFuture), n)
		cuLeft := scalar(t, p2, "ifrs17/fcf_locked/unit="+u+"/"+compile.IFRS17CoverageUnitsFuture)
		recovery := gotAcq * cuPeriod / (cuPeriod + cuLeft)
		if !csmNear(it2["acquisition_recovery"], recovery) || recovery <= 0 {
			t.Errorf("%s: the second close recovers %.6f; by hand %.6f × %.6f / (%.6f + %.6f) = %.6f", u, it2["acquisition_recovery"], gotAcq, cuPeriod, cuPeriod, cuLeft, recovery)
		}
		// The second close's insurance revenue: the period's expected
		// claims and expenses (the expenses without policy year 1
		// commission, which is in the acquisition component, by hand
		// above), the risk adjustment released, the margin released and
		// the recovery by hand.
		var eClaims, eExpenses, year1Period float64
		for m := range n {
			maint := a.Expenses[m] - a.AcqExpenses[m] - a.PremiumTax[m]
			eClaims += pc[m+1]
			eExpenses += maint + a.PremiumTax[m] + a.NetCommissions(m) - year1[m]
			year1Period += year1[m]
		}
		if !csmNear(eExpenses, sumPath(pe, n)) {
			t.Errorf("%s: the period's expected expenses %.6f, by hand without policy year 1 commission %.6f", u, sumPath(pe, n), eExpenses)
		}
		mv := moves(t, p2)
		raReleased := -mv[u+"|ra|expected"] - mv[u+"|ra|experience_asset"] - mv[u+"|ra|economic"]
		want := eClaims + eExpenses + raReleased + it2["release"] + recovery
		got := math.NaN()
		for _, r := range csvRows(t, filepath.Join(p2.Dir, compile.IFRS17GroupsFile)) {
			if groupsRowUnit(r) == u {
				if why := cohortColumnWrong(r); why != "" {
					t.Errorf("%s: %s", u, why)
				}
				got = num(t, r["insurance_revenue"])
			}
		}
		if !csmNear(got, want) {
			t.Errorf("%s at %s: insurance revenue %.6f, by hand %.6f (claims %.6f, expenses %.6f, risk adjustment released %.6f, margin released %.6f, acquisition recovered %.6f; policy year 1 commission of the period, not in it, %.6f)",
				u, csmD2, got, want, eClaims, eExpenses, raReleased, it2["release"], recovery, year1Period)
		}
		revenueChecked++
		checked++
	}
	if checked == 0 {
		t.Fatal("no whole life cohort of one duration")
	}
	if revenueChecked == 0 {
		t.Fatal("no whole life cohort with the same records at both closes and no loss component: the second close's revenue is not checked")
	}
	if moved == 0 {
		t.Fatal("no policy year 1 commission in the second close's period: the move is not exercised")
	}
}
