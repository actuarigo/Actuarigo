package reserves

import (
	"math"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// A record's premiums paid (premiums_paid) move the benefits the statutory
// stream values from the valuation month on exactly as they move the
// projected death benefit: a return of premium with interest and a limited
// death benefit's refund, valued at a month-end and partway through a
// policy month (the month in progress paid before the start). The issue-date
// net premiums stay on the premium schedule.
func TestUSStatPremiumHistoryMatchesProjection(t *testing.T) {
	tbl, err := assumptions.LoadSelectUltimateCSV(cso80)
	if err != nil {
		t.Fatal(err)
	}
	limit := &assumptions.LimitedDeathBenefit{Periods: []assumptions.LimitPeriod{{ToMonth: 36, FaceShare: 0, PremiumsMultiple: 1.1}}}
	b, err := loadUSStatBasis(lifeBasisFile(t, projection.ProductPreneed, cso80, "0.035", "crvm", "timing: terminal_interpolated"))
	if err != nil {
		t.Fatal(err)
	}
	rop := projection.TraditionalTerms{ROP: true, ROPYears: 3, ROPInterest: .03, ROPPaidOn: projection.ROPOnDeath}
	for _, c := range []struct {
		name  string
		issue string
		trad  projection.TraditionalTerms
		limit *assumptions.LimitedDeathBenefit
	}{
		{"return of premium with interest, month-end", "2025-02-01", rop, nil},
		{"return of premium with interest, mid-month", "2025-02-15", rop, nil},
		{"limited death benefit, month-end", "2025-02-01", projection.TraditionalTerms{}, limit},
		{"limited death benefit, mid-month", "2025-02-15", projection.TraditionalTerms{}, limit},
	} {
		t.Run(c.name, func(t *testing.T) {
			lb := &assumptions.Basis{MortalityTable: assumptions.Flat(tbl), MortalityScalar: assumptions.Flat(1.0), LapseByPolicyYear: assumptions.Flat([]float64{0}), DiscountRate: .035}
			if c.limit != nil {
				lb.LimitedDeathBenefit = assumptions.Flat(c.limit)
			}
			var kappa []float64
			for _, paid := range []*float64{nil, ptr(300.)} {
				mp := projection.ModelPoint{ID: "history", IssueAge: 60, Sex: assumptions.Male, IssueDate: date(t, c.issue), Face: 1000, PolicyCount: 1,
					PremiumMode: projection.Monthly, PayYears: 5, ModalPremium: 10, Traditional: c.trad, PremiumsPaid: paid}
				e, err := projection.NewEngine(lb, projection.Config{Product: projection.ProductPreneed, HorizonMonths: 30, ValuationDate: date(t, "2026-01-31")})
				if err != nil {
					t.Fatal(err)
				}
				r, err := e.Project(mp)
				if err != nil {
					t.Fatal(err)
				}
				p := r.ModelPoint
				pb, err := b.resolve(projection.ProductPreneed, &p)
				if err != nil {
					t.Fatal(err)
				}
				st, _, err := lifeStream(&p, pb, nil)
				if err != nil {
					t.Fatal(err)
				}
				for k := range r.Flows.DeathBenefit {
					if got, want := st.db[p.DurationMonths+k], r.Flows.DeathBenefit[k]; math.Abs(got-want) > 1e-9 {
						t.Fatalf("premiums paid given %t, projection month %d: stream death benefit %.9f, projected %.9f", paid != nil, k, got, want)
					}
				}
				lv, _, err := lifeValuation(&p, pb, nil)
				if err != nil {
					t.Fatal(err)
				}
				kappa = append(kappa, lv.kappa, lv.allow)
			}
			if kappa[0] != kappa[2] || kappa[1] != kappa[3] {
				t.Errorf("issue net premium and allowance moved with the premiums paid: %v", kappa)
			}
		})
	}
}
