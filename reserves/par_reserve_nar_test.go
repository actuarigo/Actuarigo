package reserves

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reinsurance"
)

func parReserveYRT(t *testing.T) *reinsurance.Treaties {
	t.Helper()
	var text strings.Builder
	text.WriteString("# actuarigo table: 1\n# past last column: continue_by_attained_age\nissue_age,policy_year,rate\n")
	for age := 0; age <= 120; age++ {
		fmt.Fprintf(&text, "%d,1,2\n%d,2,2\n", age, age)
	}
	table, err := assumptions.ReadCOITableCSV("floor-risk", strings.NewReader(text.String()))
	if err != nil {
		t.Fatal(err)
	}
	zero := 0.
	return &reinsurance.Treaties{Treaties: []*reinsurance.Treaty{{Name: "reserve-risk", Form: reinsurance.YRT, ExcessOfRetention: &zero, NARBasis: reinsurance.NARLessReserve, NARBasisSet: true, RetentionBasis: reinsurance.RetentionConstant, RetentionBasisSet: true, Rates: assumptions.Flat(reinsurance.YRTRates{Table: table, Scalar: 1})}}}
}

func TestStatParFloorReserveNAR(t *testing.T) {
	for _, method := range []string{methodCRVM, methodVM20NPR} {
		for _, policies := range []float64{1, 3} {
			t.Run(fmt.Sprintf("%s/count%g", method, policies), func(t *testing.T) {
				e := endowmentParFloorEngine(t, method, false)
				if err := e.SetTreaties(parReserveYRT(t)); err != nil {
					t.Fatal(err)
				}
				var zero projection.Result
				for _, deposit := range []float64{0, 2000} {
					mp := parRecord(t)
					mp.PayYears = 20
					mp.Traditional.CoverageYears = 20
					mp.PolicyCount = policies
					mp.Participating.DividendAccumulations = deposit
					r, err := e.Project(mp)
					if err != nil {
						t.Fatal(err)
					}
					if r.Flows.Par.ReserveIncludesAccumulations {
						t.Fatal("statutory deposit declared reserved")
					}
					for m, got := range r.Flows.Ceded[0].NAR {
						// Raw base cash values, at the beginning of this month. The
						// death benefit is 100,000 and contains no deposit payout.
						want := r.Flows.InForce[m] * (100000 - capturedFloorCash(m, 0))
						assertFloorCash(t, "binding floor NAR", got, want)
						assertFloorCash(t, "binding floor YRT premium", r.Flows.Ceded[0].YRTPremiums[m], want*2/1000/12)
					}
					if deposit == 0 {
						zero = r
					} else {
						for m, v := range r.Flows.Ceded[0].NAR {
							if v != zero.Flows.Ceded[0].NAR[m] {
								t.Fatalf("month%d initial deposit changes risk", m+1)
							}
						}
					}
					t.Logf("deposit%g opening NAR %.12f month12 NAR %.12f", deposit, r.Flows.Ceded[0].NAR[0], r.Flows.Ceded[0].NAR[11])
				}
			})
		}
	}
}

func TestStatParNonbindingReserveNAR(t *testing.T) {
	for _, policies := range []float64{1, 3} {
		e := parEngine(t, parStat(t, projection.ProductWholeLife, methodCRVM, "timing: terminal_interpolated, cash_value_floor: true"), 12)
		if err := e.SetTreaties(parReserveYRT(t)); err != nil {
			t.Fatal(err)
		}
		var zero projection.Result
		for _, deposit := range []float64{0, 2000} {
			mp := parRecord(t)
			mp.PolicyCount = policies
			mp.Participating.PUAFace = 10000
			mp.Participating.DividendAccumulations = deposit
			r, err := e.Project(mp)
			if err != nil {
				t.Fatal(err)
			}
			opening := policies * (15834.727908205 + 10000*handPUANSP(t, 55, 0, 0, .045))
			assertFloorCash(t, "closed-form opening NAR", r.Flows.Ceded[0].NAR[0], policies*110000-opening)
			for m, got := range r.Flows.Ceded[0].NAR {
				reserve := r.Summary.OpeningReserve
				if m > 0 {
					reserve = r.Flows.Reserves[m-1]
				}
				want := math.Max(0, r.Flows.InForce[m]*110000-reserve)
				assertFloorCash(t, "nonbinding reserve NAR", got, want)
				assertFloorCash(t, "nonbinding YRT premium", r.Flows.Ceded[0].YRTPremiums[m], want*2/1000/12)
			}
			if deposit == 0 {
				zero = r
			} else {
				for m, v := range r.Flows.Ceded[0].NAR {
					if v != zero.Flows.Ceded[0].NAR[m] {
						t.Fatalf("month%d initial deposit changes risk", m+1)
					}
				}
			}
			t.Logf("policies%g deposit%g opening reserve %.12f NAR %.12f premium %.12f", policies, deposit, r.Summary.OpeningReserve, r.Flows.Ceded[0].NAR[0], r.Flows.Ceded[0].YRTPremiums[0])
		}
	}
}

// Reserve amounts are inputs to this consumer test. Methods that actually
// value deposits retain the same subtraction and timing as before AF1c.
func TestReserveNARDepositDeclarations(t *testing.T) {
	for _, method := range []string{"cash_value", "pv_cash_flows"} {
		for _, policies := range []float64{1, 3} {
			t.Run(fmt.Sprintf("%s/count%g", method, policies), func(t *testing.T) {
				b, err := assumptions.LoadBasis("../testdata/endowment_par.yaml")
				if err != nil {
					t.Fatal(err)
				}
				e, err := projection.NewEngine(b, projection.Config{Product: projection.ProductEndowment, HorizonMonths: 120, ValuationDate: date(t, "2026-01-31")})
				if err != nil {
					t.Fatal(err)
				}
				var reserve projection.ReserveBasis = CashValue{}
				if method == "pv_cash_flows" {
					reserve = PVCashFlows{Rate: .05}
				}
				e.SetReserveBasis(reserve)
				if err := e.SetTreaties(parReserveYRT(t)); err != nil {
					t.Fatal(err)
				}
				mp := parRecord(t)
				mp.PayYears = 20
				mp.Traditional.CoverageYears = 20
				mp.PolicyCount = policies
				mp.Participating.PUAFace = 10000
				mp.Participating.DividendAccumulations = 2000
				r, err := e.Project(mp)
				if err != nil {
					t.Fatal(err)
				}
				if !r.Flows.Par.ReserveIncludesAccumulations {
					t.Fatal("method's inclusion declaration not propagated")
				}
				if r.Summary.OpeningReserve <= policies*2000 {
					t.Fatal("holder control needs positive reserve above deposit")
				}
				for m, got := range r.Flows.Ceded[0].NAR {
					n := r.Flows.InForce[m]
					if n == 0 {
						continue
					}
					reserve, held := r.Summary.OpeningReserve, policies*2000
					if m > 0 {
						reserve, held = r.Flows.Reserves[m-1], r.Flows.Par.Accumulations[m-1]
					}
					want := n * math.Max(0, 110000-math.Max(reserve-held, 0)/n)
					assertFloorCash(t, "holder reserve NAR", got, want)
				}
			})
		}
	}
}
