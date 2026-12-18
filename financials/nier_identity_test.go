package financials

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// pvReserves is the pv_cash_flows reserve at rate (reserves/, which this
// package cannot import): the net outgo from each month-end on, discounted.
type pvReserves struct{ rate float64 }

func (pvReserves) Name() string { return "pv cash flows" }
func (p pvReserves) PolicyReserves(_ *projection.Summary, cf *projection.CashFlows) (float64, error) {
	v := math.Pow(1+p.rate, -1.0/12)
	next := 0.0
	for t := cf.Len() - 1; t >= 0; t-- {
		cf.Reserves[t] = next
		next = cf.ValueNetOutgo(t, v) + v*next
	}
	return next, nil
}

// SPEC_30i: with the NIER at the pv_cash_flows discount rate, a closed block
// earns exactly what its reserve assumes, so its pre-tax income is 0 every
// month and its surplus stays 0: the NIER is earned on the reserves at the
// start of the month and on the month's net cash flow from τ, and the lapse
// at the horizon, paid at the month-end, earns nothing. One whole life record
// of the golden inputs, at τ 0, 0.5 and 1, with and without the lapse at the
// horizon.
func TestNIEREqualToTheDiscountRateEarnsNothing(t *testing.T) {
	const rate = 0.045
	s, err := projection.LoadSettings("../testdata/golden/inputs/projection_wl.yaml")
	if err != nil {
		t.Fatal(err)
	}
	l := s.Lines[0]
	layout, err := projection.LoadInforceLayout(l.InforceLayout)
	if err != nil {
		t.Fatal(err)
	}
	in, err := os.Open(l.Inforce)
	if err != nil {
		t.Fatal(err)
	}
	mps, err := projection.ReadInforce(in, layout, l.Product)
	in.Close()
	if err != nil {
		t.Fatal(err)
	}
	// The golden whole life basis with a cash value, so that the lapse at
	// the horizon pays something.
	base, err := filepath.Abs("../testdata/golden/inputs/liability_assumptions_wl.yaml")
	if err != nil {
		t.Fatal(err)
	}
	basis := filepath.Join(t.TempDir(), "wl_cv.yaml")
	body := "format_version: 2\nextends: " + base + "\ncash_values:\n  pct_of_face: {by_policy_year: [0, 0.05, 0.10, 0.15, 0.20, 0.25, 0.30, 0.35, 0.40, 0.45, 0.50], interpolate: true}\n"
	if err := os.WriteFile(basis, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, tau := range []float64{0, 0.5, 1} {
		for _, lapse := range []bool{false, true} {
			t.Run(fmt.Sprintf("tau=%v/lapse_at_horizon=%v", tau, lapse), func(t *testing.T) {
				b, err := assumptions.LoadBasis(basis)
				if err != nil {
					t.Fatal(err)
				}
				b.LapseAtHorizon = lapse
				cfg := s.Config(&l)
				cfg.CashFlowTiming = &tau
				e, err := projection.NewEngine(b, cfg)
				if err != nil {
					t.Fatal(err)
				}
				e.SetReserveBasis(pvReserves{rate})
				a := projection.NewAggregate(e.Months())
				cf := e.NewCashFlows()
				sum, err := e.ProjectInto(mps[0], cf)
				if err != nil {
					t.Fatal(err)
				}
				a.AddPolicy(cf, sum)
				if lapse && a.Horizon.Paid == 0 {
					t.Fatal("no lapse at the horizon: the test tests nothing")
				}
				st, err := Build(projection.TotalGroup, a, e.PeriodStarts(), &Config{NIER: rate}, 0, tau)
				if err != nil {
					t.Fatal(err)
				}
				premium := 0.0 // the largest month's premiums
				for k := range a.Premiums {
					premium = math.Max(premium, a.Premiums[k])
				}
				for k := 0; k < st.Len(); k++ {
					if math.Abs(st.PreTaxIncome[k]) > 1e-6*premium {
						t.Fatalf("month %d: pre-tax income %v, want 0 (premiums %v)", k+1, st.PreTaxIncome[k], a.Premiums[k])
					}
				}
				if end := st.Surplus[st.Len()-1]; math.Abs(end) > 1e-6*math.Abs(st.OpeningReserves) {
					t.Fatalf("end surplus %v, want 0 (opening reserve %v)", end, st.OpeningReserves)
				}
			})
		}
	}
}
