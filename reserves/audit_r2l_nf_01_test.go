//go:build audit

package reserves

import (
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// Audit (round 2, nf): a single premium preneed policy issued on the valuation date (d0 = 0), on
// the shipped SNFL test basis. Its cash value at policy month 0 before the single premium
// (index 0: the opening cash value, and what a before_premium lapse in month 0 is paid) is the
// net single premium, as if the premium had been paid; docs/actuarial/products/preneed.md 5.6.2
// values it before that month's premium: max(0, A - AP x PV of future premium payments) =
// max(0, A - AP x 1) = 0.
func auditSingleIssued(t *testing.T, before bool, mode projection.PremiumMode, pay int, prem float64) (projection.Result, projection.NonforfeitureSchedule) {
	t.Helper()
	tbl, err := assumptions.LoadSelectUltimateCSV("../testdata/tables/2015_preneed_basic_male_alb.csv")
	if err != nil {
		t.Fatal(err)
	}
	b := &assumptions.Basis{
		MortalityTable:     assumptions.Flat(tbl),
		MortalityScalar:    assumptions.Flat(1.0),
		LapseByPolicyYear:  assumptions.Flat([]float64{0.08}),
		DiscountRate:       0.05,
		LapseBeforePremium: before,
	}
	val := time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)
	e, err := projection.NewEngine(b, projection.Config{Product: projection.ProductPreneed, HorizonMonths: 24, ValuationDate: val})
	if err != nil {
		t.Fatal(err)
	}
	nf := loadNF(t)
	e.SetNonforfeitureBasis(nf)
	mp := projection.ModelPoint{ID: "sp", IssueAge: 60, IssueDate: val, Face: 1000, PolicyCount: 1,
		PremiumMode: mode, PayYears: pay, ModalPremium: prem}
	r, err := e.Project(mp)
	if err != nil {
		t.Fatal(err)
	}
	s := projection.NonforfeitureSchedule{CashValue: make([]float64, 25)}
	if err := nf.PolicyValues(&mp, &s); err != nil {
		t.Fatal(err)
	}
	return r, s
}

func TestAuditSingleIssuedOnValuationDate(t *testing.T) {
	for _, before := range []bool{false, true} {
		r, s := auditSingleIssued(t, before, projection.Single, 1, 820)
		f := r.Flows
		t.Logf("single, before_premium=%v: CV[0] before premium %.6f, after %.6f, CV end m0 %.6f; opening cash value %.6f; month 0 lapses %.6f premiums %.6f surrenders %.6f",
			before, s.CashValue[0], s.CashValueAfterPremium[0], s.CashValue[1], r.Summary.OpeningCashValue, f.Lapses[0], f.Premiums[0], f.Surrenders[0])
		if s.CashValue[0] > 1e-9 {
			t.Errorf("single premium, policy month 0 before its premium: cash value %.6f, want max(0, A - AP) = 0", s.CashValue[0])
		}
		if before && f.Surrenders[0] > 1e-9 {
			t.Errorf("before_premium: month 0 lapses %.6f paid no premium (premiums %.6f) yet surrenders %.6f", f.Lapses[0], f.Premiums[0], f.Surrenders[0])
		}
	}
	r, s := auditSingleIssued(t, true, projection.Monthly, 5, 15)
	t.Logf("dur %d paid %d", r.Summary.ModelPoint.DurationMonths, r.Summary.ModelPoint.PaidMonths)
	t.Logf("5-pay monthly, before_premium: CV[0] before premium %.6f, after %.6f; month 0 surrenders %.6f; opening CV %.6f", s.CashValue[0], s.CashValueAfterPremium[0], r.Flows.Surrenders[0], r.Summary.OpeningCashValue)
}

// The same through a sales plan's path: a single premium new issue on the 1st of projection
// month 3 (policy month 0 in projection month 3), lapse.on_due_date: before_premium.
func TestAuditSingleNewIssueBeforePremium(t *testing.T) {
	tbl, err := assumptions.LoadSelectUltimateCSV("../testdata/tables/2015_preneed_basic_male_alb.csv")
	if err != nil {
		t.Fatal(err)
	}
	for _, before := range []bool{false, true} {
		b := &assumptions.Basis{
			MortalityTable:     assumptions.Flat(tbl),
			MortalityScalar:    assumptions.Flat(1.0),
			LapseByPolicyYear:  assumptions.Flat([]float64{0.08}),
			DiscountRate:       0.05,
			LapseBeforePremium: before,
		}
		val := time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)
		e, err := projection.NewEngine(b, projection.Config{Product: projection.ProductPreneed, HorizonMonths: 24, ValuationDate: val})
		if err != nil {
			t.Fatal(err)
		}
		e.SetNonforfeitureBasis(loadNF(t))
		e.SetAllowFutureIssue(true)
		mp := projection.ModelPoint{ID: "nb", IssueAge: 60, IssueDate: time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC), Face: 1000, PolicyCount: 1,
			PremiumMode: projection.Single, PayYears: 1, ModalPremium: 820}
		r, err := e.Project(mp)
		if err != nil {
			t.Fatal(err)
		}
		f := r.Flows
		m := 3
		t.Logf("before_premium=%v: month %d: in force %.6f lapses %.6f premiums %.6f surrenders %.6f; CV per policy eom %.6f; reserve opening %.4f",
			before, m+1, f.InForce[m], f.Lapses[m], f.Premiums[m], f.Surrenders[m], f.CashValue[m], r.Summary.OpeningReserve)
		if before && f.Surrenders[m] > 1e-9 {
			t.Errorf("before_premium: the issue month's %.6f lapses paid no premium (month premiums %.6f, %.6f in force paying) yet are paid surrenders %.6f (%.4f each)",
				f.Lapses[m], f.Premiums[m], f.InForce[m]-f.Lapses[m], f.Surrenders[m], f.Surrenders[m]/f.Lapses[m])
		}
	}
}
