package projection

import (
	"math"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

func TestRepairETIFinalPremiumElection(t *testing.T) {
	for _, tc := range []struct {
		name               string
		dur                int
		mode               PremiumMode
		before             bool
		election, cv, loan float64
		eligible           bool
	}{
		{"monthly58before", 58, Monthly, true, 1, 100, 0, true},
		{"monthly59before", 59, Monthly, true, 1, 100, 0, true},
		{"monthly60before", 60, Monthly, true, 1, 100, 0, false},
		{"monthly58after", 58, Monthly, false, 1, 100, 0, true},
		{"monthly59after", 59, Monthly, false, 1, 100, 0, false},
		{"monthly60after", 60, Monthly, false, 1, 100, 0, false},
		{"quarterly57due", 57, Quarterly, true, 1, 100, 0, true},
		{"quarterly58notDue", 58, Quarterly, true, 1, 100, 0, true},
		{"quarterly59notDue", 59, Quarterly, true, 1, 100, 0, false},
		{"single", 59, Single, true, 1, 100, 0, false},
		{"zeroCV", 59, Monthly, true, 1, 0, 0, false},
		{"noElection", 59, Monthly, true, 0, 100, 0, false},
		{"loan", 59, Monthly, true, 1, 100, 50, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			product := ProductTerm
			b := basisWith(flatTable(t, .02))
			b.LapseByPolicyYear = assumptions.Flat([]float64{.1})
			b.ETIElection = assumptions.Flat(tc.election)
			b.ETIMortalityScalar = assumptions.Flat(1.0)
			b.LapseBeforePremium = tc.before
			mp := ModelPoint{ID: tc.name, IssueAge: 40, Face: 1000, PolicyCount: 100, DurationMonths: tc.dur,
				PremiumMode: tc.mode, PayYears: 5, ModalPremium: 10, Traditional: TraditionalTerms{CoverageYears: 20}}
			if tc.mode == Single {
				mp.PayYears = 1
				mp.PaidMonths = tc.dur
			}
			if tc.loan > 0 {
				product = ProductWholeLife
				mp.Traditional.CoverageYears = 0
				mp.Loans.Balance = tc.loan
				b = withLoans(b, []float64{0}, 1, 0, nil)
			}
			e, err := NewEngine(b, Config{Product: product, HorizonMonths: 3})
			if err != nil {
				t.Fatal(err)
			}
			e.SetNonforfeitureBasis(etiNF{eti: linearETI{perMonth: 1.0 / 1024, end: 240}})
			if err := e.SetCashValueBasis(CashValueBasis{Paid: PctOfFace{ByPolicyYear: []float64{tc.cv / 1000}}}); err != nil {
				t.Fatal(err)
			}
			e, err = e.ForRoll(1)
			if err != nil {
				t.Fatal(err)
			}
			r, err := e.Project(mp)
			if err != nil {
				t.Fatal(err)
			}
			c := &r.Flows
			want := 0.0
			if tc.eligible {
				want = 100 * math.Pow(.98, 1.0/12) * (1 - math.Pow(.9, 1.0/12))
			}
			elected := 0.0
			if c.ETI != nil {
				elected = c.ETI.Elections[0]
			}
			if !near(elected, want, 1e-10) {
				t.Fatalf("elected %g want %g (lapses %g)", elected, want, c.Lapses[0])
			}
			if !near(c.Surrenders[0], (c.Lapses[0]-want)*tc.cv, 1e-8) {
				t.Fatalf("cash surrender %g want %g", c.Surrenders[0], (c.Lapses[0]-want)*tc.cv)
			}
			if !tc.eligible {
				return
			}
			if !near(c.Surrenders[0], 0, 1e-8) {
				t.Fatalf("elected lapses still surrender for cash: %g", c.Surrenders[0])
			}
			if !near(c.ETI.AmountInForce[1], want*(1000-tc.loan), 1e-8) {
				t.Fatalf("purchased cover %g want %g", c.ETI.AmountInForce[1], want*(1000-tc.loan))
			}
			k := tc.dur + 1
			if tc.before && c.PremiumDue[0] {
				k = tc.dur
			}
			expiry := k + int(math.Floor((tc.cv-tc.loan)/(1000-tc.loan)*1024))
			if len(c.ETI.Rolled) != 1 || c.ETI.Rolled[0].ExpiryMonth != expiry {
				t.Fatalf("purchase date: groups %+v want expiry %d", c.ETI.Rolled, expiry)
			}
		})
	}
}
