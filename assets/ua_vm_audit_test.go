//go:build audit

package assets

import (
	"math"
	"testing"
)

// The collar holds the starting assets less the allocated PIMR within the
// collar about the reserve less it (VM-20 7.D.3 with 4.A and 5.F). The
// status file (2026-12-06, group 45) says the first version tested a fixed
// candidate against constants only; this one gives the collar the PIMR and
// checks both the objective at the audited candidate and the funded answer
// a full solve selects.
func TestAuditVM03PIMRCollar(t *testing.T) {
	c := solveFixture(t, zero12, "", "strategy: none\ncash: {rate: 0, borrowing_rate: 0}\n")
	liab := flowAt(12, map[int]float64{12: -100})
	opt := setOpts(c, liab)
	zero, err := CurveDiscount(flatSnapshotCurve("zero", 0), 12)
	if err != nil {
		t.Fatal(err)
	}
	const a, pimr = 101.90, 50.
	col := &Collar{Low: .98, High: 1.02, Statistic: Statistic{Kind: StatisticNone}, Discount: zero, Observation: ObserveEnd, PIMR: pimr}
	if err := col.prepare([]*Config{c}, opt); err != nil {
		t.Fatal(err)
	}
	// The audited candidate: raw assets 101.90 on a raw reserve of 100.
	r := projectAt(t, c, a/1000, liab)
	start, raw, reserveErr := col.reserveAt([][]*Result{{r}})
	if reserveErr != nil || math.Abs(start-a) > 1e-8 || math.Abs(raw-100) > 1e-8 {
		t.Fatalf("fixture: starting assets %v raw reserve %v error %v", start, raw, reserveErr)
	}
	_, adjHi := col.bounds(raw - pimr)
	gap, err := col.Value([]*Result{r}, nil)
	if err != nil {
		t.Fatal(err)
	}
	// Adjusted assets 51.90 against the adjusted upper end 51.00: the
	// objective is the 0.90 above it, not 0 (within).
	if want := (a - pimr) - adjHi; math.Abs(gap-want) > 1e-8 {
		t.Errorf("collar objective at raw assets %.2f with allocated PIMR %.0f = %v, want %v (adjusted assets %.2f above the adjusted upper end %.2f)", a, pimr, gap, want, a-pimr, adjHi)
	}
	// The funded portfolio the solve selects is within the adjusted collar.
	res, err := SolveSet([]*Config{c}, opt, &Collar{Low: .98, High: 1.02, Statistic: Statistic{Kind: StatisticNone}, Discount: zero, Observation: ObserveEnd, PIMR: pimr})
	if err != nil || !res.Settled {
		t.Fatalf("solve: %v %s", err, res.Reason)
	}
	lo, hi := col.bounds(res.Reserve - pimr)
	if adj := res.StartValue - pimr; adj < lo-1e-6 || adj > hi+1e-6 {
		t.Errorf("solved starting assets %.4f less PIMR %.0f = %.4f, outside the adjusted collar [%.4f, %.4f] about the reserve %.4f less it", res.StartValue, pimr, adj, lo, hi, res.Reserve)
	}
}
