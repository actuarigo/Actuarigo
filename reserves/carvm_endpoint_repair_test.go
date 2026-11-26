package reserves

import (
	"math"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

func TestRepairCARVMEndpointDeclaration(t *testing.T) {
	basis := carvmBasisFile(t, "{fixed: 0.0425}", "{fixed: 0.05}", "issue_year", d1Options(t, ""))
	exp := assumptionsWith(t, "renewal: {rate: 0.01}", "renewal: {rate: 0.07}")
	var first float64
	for _, horizon := range []int{60, 61, 84} {
		r := mustCarvmRun(t, basis, exp, d1MP(), horizon)
		p := carvmPolicyOf(t, basis, &r)
		staying := inForceAtEnd(&r.Flows, 59)
		want, err := p.value(60, r.Flows.AccountValue[59]/staying, 0, 0.07)
		if err != nil {
			t.Fatal(err)
		}
		got := r.Flows.Reserves[59] / staying
		// Frozen independent check/independent_carvm.py recompute, with the
		// actual 7% declaration: surrender at policy year10.
		const independent = 144884.82289757795
		if math.Abs(got-independent) > 1e-8+1e-10*independent {
			t.Errorf("horizon %d: got %.9f independent Python %.9f", horizon, got, independent)
		}
		if math.Abs(got-want.reserve) > 1e-8+1e-10*want.reserve {
			t.Errorf("horizon %d: month60 reserve %.9f, contract renewal declaration oracle %.9f", horizon, got, want.reserve)
		}
		if horizon == 60 {
			first = got
		} else if math.Abs(got-first) > 1e-8+1e-10*got {
			t.Errorf("horizon %d month60 reserve %.9f differs from horizon60 %.9f", horizon, got, first)
		}
	}
}

func TestRepairCARVMEndpointMissingDeclaration(t *testing.T) {
	basis := carvmBasisFile(t, "{fixed: 0.0425}", "{fixed: 0.05}", "issue_year", d1Options(t, ""))
	r := mustCarvmRun(t, basis, assumptionsWith(t), d1MP(), 1)
	p := carvmPolicyOf(t, basis, &r)
	// A detached monthly output has no contract scratch or extra declaration.
	// A reserve caller must receive a clear error rather than a floor estimate.
	cf := &projection.CashFlows{Reserves: make([]float64, 1)}
	_, err := (usStatCARVM{}).fillReserves(&r.Summary, &usStatPolicyBasis{band: p.table}, cf)
	if err == nil || !strings.Contains(err.Error(), "declared rate") {
		t.Fatalf("missing declaration: %v", err)
	}
}
