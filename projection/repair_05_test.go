package projection

import (
	"math"
	"testing"
)

type repair05Volatility struct{ calls int }

func (v *repair05Volatility) Vol(string, float64, float64, int) float64 { v.calls++; return 0.17 }

// Cold and cached solves both retain their committed contractual result.
// A term ending beyond the projection is still priced by ordinary renewal
// reporting, and its opening contract can therefore be exported accurately.
func TestRepair05CommittedCapture(t *testing.T) {
	for _, months := range []int{6, 24} {
		b := renewalBasis(t, "fia", 1, renewalStrategy("cap", "cap_by_policy_year: [0.05]\noption_budget_pct_by_policy_year: [0.035]", "solve: cap"+benchmarkRenewal))
		e, err := NewEngine(b, renewalConfig(ProductFIA, months))
		if err != nil {
			t.Fatal(err)
		}
		v := new(repair05Volatility)
		e.SetVolatility(v)
		roll, err := e.ForRoll(3)
		if err != nil {
			t.Fatal(err)
		}
		for pass := 0; pass < 2; pass++ {
			res, err := roll.Project(renewalPoint("fia", 0, nil))
			if err != nil {
				t.Fatal(err)
			}
			before := v.calls
			records, err := e.RollRecord(&res.ModelPoint, &res, 3)
			if err != nil {
				t.Fatal(err)
			}
			if v.calls != before {
				t.Fatal("snapshot export repriced the committed renewal")
			}
			rate := records[0].FIA.CurrentRates[0]
			if rate == nil || math.Abs(*rate-0.07840268835425379) > 1e-12 {
				t.Fatalf("pass%d horizon%d lost committedcap:%v", pass, months, rate)
			}
		}
	}
}
