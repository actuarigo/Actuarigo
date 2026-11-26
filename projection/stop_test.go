package projection

import (
	"reflect"
	"testing"
)

// A projection allowed to stop once nothing is in force (CashFlows.mayStop,
// set by Engine.Run on a policy without detail), traditional or account
// value, gives the summary and the group totals of the full projection bit
// for bit, into a buffer the line's records reuse, and some policies stop.
func TestStopWhenNoneInForce(t *testing.T) {
	stops := map[bool]int{} // by traditional or not
	for _, l := range reuseLines {
		if l.product == ProductSPIA { // its loop does not stop
			continue
		}
		t.Run(l.product+"/"+l.basis, func(t *testing.T) {
			e, mps := reuseEngine(t, l)
			shared := e.NewCashFlows()
			shared.mayStop = true
			for i := range len(mps) + 1 {
				stops[traditional(l.product)] += sameWhenStopped(t, e, mps[i%len(mps)], shared)
			}
		})
	}
	if stops[true] == 0 || stops[false] == 0 {
		t.Fatalf("policies stopped: %d traditional, %d account value; want some of each", stops[true], stops[false])
	}
	// Premium credit held for the next anniversary is paid then, with none
	// in force (premium_credit_on_exit: next_anniversary).
	for _, rule := range []string{"refund", "next_anniversary", "forfeit"} {
		b := parBasis(t)
		b.Dividends.CreditOnExit = rule
		e := parEngine(t, b)
		shared := e.NewCashFlows()
		shared.mayStop = true
		sameWhenStopped(t, e, cell(t, "PAR_PREM_BIG_M60_M"), shared)
	}
}

// sameWhenStopped projects mp into shared (mayStop set) and fails unless
// its summary and group totals are those of e.Project, bit for bit. 1 when
// it stopped (no rate in the last month, where e.Project has one).
func sameWhenStopped(t *testing.T, e *Engine, mp ModelPoint, shared *CashFlows) int {
	t.Helper()
	want, err := e.Project(mp)
	if err != nil {
		return 0 // refused either way (TestBufferReuse)
	}
	got, err := e.ProjectInto(mp, shared)
	if err != nil {
		t.Fatalf("%s: %v", mp.ID, err)
	}
	if d := bitDiff(reflect.ValueOf(got), reflect.ValueOf(want.Summary), "Summary"); d != "" {
		t.Fatalf("%s: %s", mp.ID, d)
	}
	a, b := NewAggregate(e.n), NewAggregate(e.n)
	a.AddPolicy(shared, got)
	b.AddPolicy(&want.Flows, want.Summary)
	if d := bitDiff(reflect.ValueOf(*a), reflect.ValueOf(*b), "Aggregate"); d != "" {
		t.Fatalf("%s: %s", mp.ID, d)
	}
	if last := e.n - 1; shared.QxAnnual[last] == 0 && want.Flows.QxAnnual[last] != 0 {
		return 1
	}
	return 0
}

// traditional says projectTraditional projects the product.
func traditional(product string) bool {
	switch product {
	case ProductPreneed, ProductWholeLife, ProductTerm, ProductEndowment:
		return true
	}
	return false
}
