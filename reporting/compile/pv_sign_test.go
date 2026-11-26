package compile

import (
	"context"
	"math"
	"testing"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

func TestPVDeclaredLiabilitySign(t *testing.T) {
	m, reg := fixture(t), registry(t)
	p := load(t, reg, write(t, t.TempDir(), "plan.yaml", `format_version: 1
regime: sign
steps:
  - {id: base, kind: run, scope: {product: [term]}}
  - {id: old, kind: derived, fn: pv_at_curve, of: [base], args: {curve: flat}}
  - {id: liability, kind: derived, fn: pv_at_curve, of: [base], args: {curve: flat, cashflow_sign: -1}}
  - {id: timed, kind: derived, fn: pv_at_curve, of: [base], args: {curve: flat, cashflow_sign: -1, path_timing: actual}}
  - {id: capital, kind: derived, fn: cost_of_capital, of: [timed], args: {rate: 0.06, capital: 20, curve: flat, floor: 0, path_timing: actual}}
`))
	g, req, err := Compile(reporting.Setup{}, []*plan.Plan{p}, m, Inputs{Curves: map[string][]float64{"flat": {.21}}})
	if err != nil || !req.Empty() {
		t.Fatalf("%v %v", err, req.Sentences())
	}
	rep, err := g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	oldOut, _ := rep.Output("sign/old")
	newOut, _ := rep.Output("sign/liability")
	old, liability := oldOut.(*Result), newOut.(*Result)
	timedOut, _ := rep.Output("sign/timed")
	timed := timedOut.(*Result)
	if why := validMonthlyPath(timed); why != "" || timed.Scalars[0].Value != liability.Scalars[0].Value || timed.Path[0] != timed.Scalars[0].Value {
		t.Fatalf("declared timed producer %+v: %s", timed, why)
	}
	capitalOut, _ := rep.Output("sign/capital")
	capital := capitalOut.(*Result)
	if capital.NotComputed != "" || capital.CostOfCapitalReadback == nil || len(capital.CostOfCapitalReadback.PaymentMonths) == 0 {
		t.Fatalf("declared actual capital %+v", capital)
	}
	if old.Scalars[0].Value == 0 || liability.Scalars[0].Value != -old.Scalars[0].Value {
		t.Fatalf("old/new sign: %+v %+v", old, liability)
	}
	for i, v := range old.Path {
		if liability.Path[i] != -v {
			t.Fatalf("path %d: %g %g", i, v, liability.Path[i])
		}
	}
	keys := map[string]string{}
	for _, n := range g.Nodes() {
		keys[n.ID] = string(n.Key)
	}
	if keys["sign/old"] == keys["sign/liability"] {
		t.Fatal("sign argument did not change key")
	}
}

func TestPVLiabilitySignManualNonzero(t *testing.T) {
	// Premium20/outgo130 at12; premium9/outgo130 at18. 21% annual
	// effective gives discount divisors1.21 and1.331 exactly.
	cf := make([]float64, 18)
	cf[11] = 20 - 130
	cf[17] = 9 - 130
	old, err := PVAtCurve(cf, []float64{.21})
	if err != nil {
		t.Fatal(err)
	}
	value, err := PVAtCurve(signedCashFlows(cf, -1), []float64{.21})
	if err != nil {
		t.Fatal(err)
	}
	want := 110.0/1.21 + 121.0/1.331
	if math.Abs(value-want) > 1e-12 || value != -old {
		t.Fatalf("old=%g new=%g want=%g", old, value, want)
	}
}
