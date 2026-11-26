package reserves

import (
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// auditROPTerm projects a 20-year return of premium at expiry term, one
// year in force, on the shipped SNFL test basis: with no cash_values block
// (explicit false) or with cash_values: nonforfeiture_minimum.
func auditROPTerm(t *testing.T, explicit bool) projection.CashFlows {
	t.Helper()
	tbl, err := assumptions.LoadSelectUltimateCSV("../testdata/tables/2015_preneed_basic_male_alb.csv")
	if err != nil {
		t.Fatal(err)
	}
	b := &assumptions.Basis{
		MortalityTable:    assumptions.Flat(tbl),
		MortalityScalar:   assumptions.Flat(0.4),
		Improvement:       assumptions.Flat(assumptions.MortalityImprovement{Type: assumptions.Generational, BaseYear: 2000}),
		LapseByPolicyYear: assumptions.Flat([]float64{0.05}),
		DiscountRate:      0.05,
	}
	val := time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)
	e, err := projection.NewEngine(b, projection.Config{Product: projection.ProductTerm, HorizonMonths: 240, ValuationDate: val})
	if err != nil {
		t.Fatal(err)
	}
	e.SetNonforfeitureBasis(loadNF(t))
	if explicit {
		if err := e.SetCashValueBasis(projection.CashValueBasis{Paid: projection.NonforfeitureMinimum{}}); err != nil {
			t.Fatal(err)
		}
	}
	mp := projection.ModelPoint{ID: "rop", IssueAge: 40, IssueDate: val.AddDate(-1, 0, 1), Face: 1000, PolicyCount: 1,
		PremiumMode: projection.Annual, PayYears: 20, ModalPremium: 5,
		Traditional: projection.TraditionalTerms{CoverageYears: 20, ROP: true, ROPYears: 20, ROPPaidOn: projection.ROPAtExpiry, ROPPct: 1}}
	r, err := e.Project(mp)
	if err != nil {
		t.Fatal(err)
	}
	return r.Flows
}

// SPEC_F1d part 3 (audit nf-02): a line with no cash_values block takes the
// nonforfeiture basis' minimum, the same as cash_values:
// nonforfeiture_minimum, and on term the cash value is 0 from the end of
// the level cover. Month 228, the last month of cover: cash value 0 at the
// month-end and surrenders 32.759646 on both paths (the no-block path gave
// 100 and 32.829659).
func TestAuditNFMinimumImplicitVsExplicit(t *testing.T) {
	impl, expl := auditROPTerm(t, false), auditROPTerm(t, true)
	for m := range impl.Surrenders {
		if !near(impl.Surrenders[m], expl.Surrenders[m], 1e-9) || !near(impl.CashValue[m], expl.CashValue[m], 1e-9) {
			t.Errorf("month %d: no block: surrenders %.6f, cash value %.6f; cash_values: nonforfeiture_minimum: surrenders %.6f, cash value %.6f",
				m+1, impl.Surrenders[m], impl.CashValue[m], expl.Surrenders[m], expl.CashValue[m])
		}
	}
	if m := 227; impl.CashValue[m] != 0 || !near(impl.Surrenders[m], 32.759646, 5e-7) {
		t.Errorf("month 228: no block: cash value %.6f, surrenders %.6f; want 0 and 32.759646", impl.CashValue[m], impl.Surrenders[m])
	}
}
