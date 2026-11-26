package reserves

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// The 90% case makes the cash floor binding even with the PUA's separately
// computed single-premium reserve. Its expected floor comes from this input,
// not from the reserve implementation.
func highCashEndowmentEngine(t *testing.T, method string) *projection.Engine {
	t.Helper()
	file := filepath.Join(t.TempDir(), "cash.yaml")
	body := fmt.Sprintf("extends: %q\ncash_values:\n  - value: {pct_of_face: {by_policy_year: [0.9], interpolate: true}}\n", mustAbs(t, "../testdata/endowment_par.yaml"))
	if err := os.WriteFile(file, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	b, err := assumptions.LoadBasis(file)
	if err != nil {
		t.Fatal(err)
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

func TestStatParFloorDepositLiabilities(t *testing.T) {
	for _, method := range []string{methodCRVM, methodVM20NPR} {
		for _, pua := range []float64{0, 10000} {
			t.Run(fmt.Sprintf("%s/pua%g", method, pua), func(t *testing.T) {
				var one []float64
				for _, policies := range []float64{1, 3} {
					e := endowmentParFloorEngine(t, method, false)
					floorCash := func(month int) float64 { return capturedFloorCash(month, 0) }
					if pua != 0 {
						e = highCashEndowmentEngine(t, method)
						floorCash = func(month int) float64 { f := float64(month) / 12; return 90000 + pua*(.313893+f*(.320946-.313893)) }
					}
					var zero projection.Result
					for _, deposit := range []float64{0, 2000} {
						mp := parRecord(t)
						mp.PayYears = 20
						mp.Traditional.CoverageYears = 20
						mp.PolicyCount = policies
						mp.Participating.PUAFace = pua
						mp.Participating.DividendAccumulations = deposit
						r, err := e.Project(mp)
						if err != nil {
							t.Fatal(err)
						}
						st := parStatement(t, r)
						opening := policies * floorCash(0)
						assertFloorCash(t, "opening reserve", r.Summary.OpeningReserve, opening)
						assertFloorCash(t, "opening liabilities", st.OpeningLiabilities(), opening+policies*deposit)
						if r.Summary.ReserveIncludesAccumulations {
							t.Fatal("statutory reserve declares deposits included")
						}
						for m, got := range r.Flows.Reserves {
							// Independently sum the projected exits; the floor is for survivors.
							n := r.Flows.InForce[m] - r.Flows.Deaths[m] - r.Flows.Lapses[m] - r.Flows.Expiries[m] - r.Flows.MaturityCount[m] - r.Flows.CIClaimants[m]
							want := n * floorCash(m+1)
							assertFloorCash(t, fmt.Sprintf("month%d reserve", m+1), got, want)
							assertFloorCash(t, fmt.Sprintf("month%d liability", m+1), st.Liabilities(m), want+r.Flows.Par.Accumulations[m])
							if !(r.Flows.CashValueFloorExcess[m] > 0) {
								t.Fatalf("month%d independent cash floor is not binding", m+1)
							}
						}
						if deposit == 0 {
							zero = r
							if !(r.Flows.Par.Accumulations[11] > 0) {
								t.Fatal("month12 must acquire a new deposit even with no initial balance")
							}
							if policies == 1 {
								one = append([]float64{opening}, r.Flows.Reserves...)
							} else {
								assertFloorCash(t, "scaled opening", r.Summary.OpeningReserve, 3*one[0])
								for m, v := range r.Flows.Reserves {
									assertFloorCash(t, "scaled monthly", v, 3*one[m+1])
								}
							}
						} else {
							if r.Summary.OpeningReserve != zero.Summary.OpeningReserve {
								t.Fatal("initial deposit changes base plus PUA reserve")
							}
							for m, v := range r.Flows.Reserves {
								if v != zero.Flows.Reserves[m] {
									t.Fatalf("month%d initial deposit changes base plus PUA reserve", m+1)
								}
							}
						}
						if pua != 0 && (r.Flows.PUAReserve == nil || r.Flows.PUAReserve.Opening <= 0) {
							t.Fatal("PUA reserve component missing")
						}
						t.Logf("policies%g deposit%g opening reserve %.12f liabilities %.12f month12 reserve %.12f deposit %.12f liabilities %.12f", policies, deposit, r.Summary.OpeningReserve, st.OpeningLiabilities(), r.Flows.Reserves[11], r.Flows.Par.Accumulations[11], st.Liabilities(11))
					}
				}
			})
		}
	}
}
