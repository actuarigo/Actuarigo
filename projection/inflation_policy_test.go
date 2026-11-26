package projection

import (
	"slices"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// expenses.inflation varies by policy: a policy whose rate is not the
// line's (the first value) gets the same expenses as a line whose one rate
// is its own, from one engine (Engine.inflationIndex).
func TestExpenseInflationByPolicy(t *testing.T) {
	var f struct {
		V assumptions.Varying[float64] `yaml:"v"`
	}
	if err := yamlx.Decode([]byte("v:\n  - {plan: LINE, value: 0.03}\n  - {value: 0.05}\n"), &f); err != nil {
		t.Fatal(err)
	}
	run := func(inflation assumptions.Varying[float64], plan string) []float64 {
		b := basisWith(flatTable(t, 0.01))
		b.DiscountRate, b.ExpensePerPolicyPA, b.ExpenseInflation = 0.05, assumptions.Flat(120.0), inflation
		e, err := NewEngine(b, Config{Product: ProductWholeLife, HorizonMonths: 48})
		if err != nil {
			t.Fatal(err)
		}
		cf := e.NewCashFlows()
		// Twice, so the second policy reuses the first's working space.
		for range 2 {
			if _, err := e.ProjectInto(ModelPoint{ID: "a", IssueAge: 50, Face: 1000, PolicyCount: 1, PlanCode: plan}, cf); err != nil {
				t.Fatal(err)
			}
		}
		return slices.Clone(cf.Expenses)
	}
	for _, c := range []struct {
		plan string
		rate float64
	}{{"LINE", 0.03}, {"OTHER", 0.05}} {
		got, want := run(f.V, c.plan), run(assumptions.Flat(c.rate), c.plan)
		if !slices.Equal(got, want) {
			t.Errorf("plan %s: expenses %v, want those at %v: %v", c.plan, got[:13], c.rate, want[:13])
		}
	}
	if got, line := run(f.V, "OTHER"), run(assumptions.Flat(0.03), "OTHER"); slices.Equal(got, line) {
		t.Error("the policy at 5% has the line's 3% expenses")
	}
}
