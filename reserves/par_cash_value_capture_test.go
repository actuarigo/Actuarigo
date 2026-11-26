package reserves

import (
	"fmt"
	"math"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

func endowmentParFloorEngine(t *testing.T, method string, loans bool) *projection.Engine {
	t.Helper()
	b, err := assumptions.LoadBasis("../testdata/endowment_par.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if loans {
		loanBasis, err := assumptions.LoadBasis("../testdata/endowment_loans.yaml")
		if err != nil {
			t.Fatal(err)
		}
		loanBasis.Dividends = b.Dividends
		b = loanBasis
	}
	e, err := projection.NewEngine(b, projection.Config{Product: projection.ProductEndowment, HorizonMonths: 12, ValuationDate: date(t, "2026-01-31")})
	if err != nil {
		t.Fatal(err)
	}
	opts := "timing: terminal_interpolated"
	if method != methodVM20NPR {
		opts += ", cash_value_floor: true"
	}
	e.SetReserveBasis(parStat(t, projection.ProductEndowment, method, opts))
	return e
}

// These expected values are typed from the frozen raw inputs: the default
// endowment cash values rise from 42% at duration 120 to 47% at 132, and the
// PUA cash-value CSV gives 0.313893 at age 55 and 0.320946 at 56. Both interpolate.
func capturedFloorCash(month int, pua float64) float64 {
	f := float64(month) / 12
	return 100000*(.42+f*(.47-.42)) + pua*(.313893+f*(.320946-.313893))
}
func assertFloorCash(t *testing.T, label string, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > 1e-8 {
		t.Fatalf("%s: got %.12f want %.12f", label, got, want)
	}
}

func TestParCashValueCapture(t *testing.T) {
	for _, count := range []float64{1, 3} {
		for _, loans := range []bool{false, true} {
			t.Run(fmt.Sprintf("count%g/loans%t", count, loans), func(t *testing.T) {
				e := endowmentParFloorEngine(t, methodVM20NPR, loans)
				var first projection.Result
				for _, deposit := range []float64{0, 2000} {
					mp := parRecord(t)
					mp.PayYears = 20
					mp.Traditional.CoverageYears = 20
					mp.PolicyCount = count
					mp.Participating.PUAFace = 10000
					mp.Participating.DividendAccumulations = deposit
					if loans {
						mp.Loans.Balance = 1000
						mp.Participating.DividendOption = projection.DividendCash
					}
					r, err := e.Project(mp)
					if err != nil {
						t.Fatal(err)
					}
					p := r.Flows.Par
					assertFloorCash(t, "opening all policies", p.OpeningCashValueWithoutAccumulations, count*capturedFloorCash(0, 10000))
					for m, v := range p.CashValueWithoutAccumulations {
						assertFloorCash(t, fmt.Sprintf("month%d per policy", m+1), v, capturedFloorCash(m+1, 10000))
						if p.Accumulations[m] == 0 && v != r.Flows.CashValueEOM[m] {
							t.Fatal("deposit-free cash value changed an existing adjustment")
						}
					}
					if loans && (r.Flows.Loans == nil || r.Flows.Loans.BalanceEOM[0] <= 0) {
						t.Fatal("loan control has no loan state")
					}
					if deposit == 0 {
						first = r
					} else {
						if p.OpeningCashValueWithoutAccumulations != first.Flows.Par.OpeningCashValueWithoutAccumulations {
							t.Fatal("deposit affects captured opening value")
						}
						for m, v := range p.CashValueWithoutAccumulations {
							if v != first.Flows.Par.CashValueWithoutAccumulations[m] {
								t.Fatalf("month%d deposit affects captured value", m+1)
							}
						}
					}
				}
				// Buffer reuse must overwrite the opening scalar and every monthly cell.
				mp := parRecord(t)
				mp.PayYears = 20
				mp.Traditional.CoverageYears = 20
				mp.PolicyCount = count
				mp.Participating.DividendOption = projection.DividendCash
				if _, err := e.ProjectInto(mp, &first.Flows); err != nil {
					t.Fatal(err)
				}
				assertFloorCash(t, "reused opening", first.Flows.Par.OpeningCashValueWithoutAccumulations, count*capturedFloorCash(0, 0))
				for m, v := range first.Flows.Par.CashValueWithoutAccumulations {
					assertFloorCash(t, "reused monthly", v, capturedFloorCash(m+1, 0))
				}
			})
		}
	}
}
