package reserves

import (
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// dueDateFlows projects a whole life policy issued at 45 a year ago (face
// 1,000, annual premium 25 for life) for 120 months on the shipped SNFL test basis,
// with 5% lapses a year at the given skew and lapse.on_due_date before or
// after the premium.
func dueDateFlows(t *testing.T, skew float64, before bool) projection.CashFlows {
	t.Helper()
	tbl, err := assumptions.LoadSelectUltimateCSV("../testdata/tables/2015_preneed_basic_male_alb.csv")
	if err != nil {
		t.Fatal(err)
	}
	skews := make([]float64, 20) // every policy year projected
	for i := range skews {
		skews[i] = skew
	}
	b := &assumptions.Basis{
		MortalityTable:     assumptions.Flat(tbl),
		MortalityScalar:    assumptions.Flat(0.4),
		Improvement:        assumptions.Flat(assumptions.MortalityImprovement{Type: assumptions.Generational, BaseYear: 2000}),
		LapseByPolicyYear:  assumptions.Flat([]float64{0.05}),
		LapseSkew:          assumptions.Flat(skews),
		LapseBeforePremium: before,
		DiscountRate:       0.05,
	}
	val := time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)
	e, err := projection.NewEngine(b, projection.Config{Product: projection.ProductWholeLife, HorizonMonths: 120, ValuationDate: val})
	if err != nil {
		t.Fatal(err)
	}
	e.SetNonforfeitureBasis(loadNF(t))
	// A year in force: anniversaries at projection months 0, 12, ...
	mp := projection.ModelPoint{ID: "wl45", IssueAge: 45, IssueDate: val.AddDate(-1, 0, 1), Face: 1000, PolicyCount: 1,
		PremiumMode: projection.Annual, PayYears: 55, ModalPremium: 25}
	r, err := e.Project(mp)
	if err != nil {
		t.Fatal(err)
	}
	return r.Flows
}

// lapse.on_due_date: before_premium: a premium month's lapses pay none of
// it, so premiums fall by exactly what they paid, and they are paid the
// cash value at the start of the month.
func TestLapseBeforePremium(t *testing.T) {
	after, before := dueDateFlows(t, 1, false), dueDateFlows(t, 1, true)
	paidByLapses, totalAfter, totalBefore := 0.0, 0.0, 0.0
	for m := range 120 {
		totalAfter += after.Premiums[m]
		totalBefore += before.Premiums[m]
		if after.InForce[m] != before.InForce[m] || after.Lapses[m] != before.Lapses[m] {
			t.Fatalf("month %d: decrements differ", m)
		}
		if !after.PremiumDue[m] {
			if before.Premiums[m] != after.Premiums[m] || before.Surrenders[m] != after.Surrenders[m] {
				t.Fatalf("month %d (no premium due) moved", m)
			}
			continue
		}
		paidByLapses += after.Lapses[m] * 25
		// After the premium, the lapses paid 5% of it (of the lives left
		// after the month's deaths: skew 1 puts the year's lapses here).
		if share, want := after.Lapses[m]*25/after.Premiums[m], 0.05*(1-after.QxMonthly[m]); !near(share, want, 1e-12) {
			t.Fatalf("month %d: lapses paid %v of the premium income after the premium, want %v", m, share, want)
		}
		if want := (before.InForce[m] - before.Lapses[m]) * 25; !near(before.Premiums[m], want, 1e-9) {
			t.Fatalf("month %d: premiums %v, want (lives − lapses) × 25 = %v", m, before.Premiums[m], want)
		}
		cvStart := 0.0 // the value at the start of the month: last month's end
		if m > 0 {
			cvStart = before.CashValue[m-1]
		}
		if want := before.Lapses[m] * cvStart; !near(before.Surrenders[m], want, 1e-9) {
			t.Fatalf("month %d: surrenders %v, want lapses × CV(start) = %v", m, before.Surrenders[m], want)
		}
	}
	if !near(totalAfter-totalBefore, paidByLapses, 1e-9) || paidByLapses <= 0 {
		t.Fatalf("premiums fell by %v, the lapses paid %v", totalAfter-totalBefore, paidByLapses)
	}
	// With no skew only the anniversary months' lapses move.
	after, before = dueDateFlows(t, 0, false), dueDateFlows(t, 0, true)
	for m := range 120 {
		moved := before.Premiums[m] != after.Premiums[m] || before.Surrenders[m] != after.Surrenders[m]
		if moved != (m%12 == 0) {
			t.Fatalf("skew 0, month %d: moved %v", m, moved)
		}
	}
}
