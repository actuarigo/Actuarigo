package projection

import (
	"slices"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// Isolate the starter's March handoff. With no decrements, withdrawals or
// interest, each policy must keep its opening balance through the quarter.
// These fractional counts move a balance if we divide a total back by lives.
func TestRolledAnnuityBalances(t *testing.T) {
	fia := fiaTestBasis(t, 0, 0, specifiedStrategy("INDEX", 12, 0), fixedStrategy("FIXED", 0))
	for _, tc := range []struct {
		product string
		basis   *assumptions.Basis
		point   ModelPoint
		lives   float64
	}{
		{ProductFDA, fdaTestBasis(t, 0, 0, 0, nil, assumptions.AVMinimumCashValue{}),
			fdaPoint(24, 97706.88062473247), 0.9866155562806721}, // starter B0000005
		{ProductFIA, fia,
			fiaPoint("X0000371", 24, []string{"INDEX", "FIXED"}, []float64{41704.57, 21788.642139869226}), 0.9823798148523187},
		// The total alone conceals the rounding of the fixed strategy here.
		{ProductFIA, fia, fiaPoint("X0000068", 24, []string{"INDEX", "FIXED"}, []float64{126722.88, 52922.99238122144}), 0.9834188919848112},
	} {
		t.Run(tc.product+"/"+tc.point.ID, func(t *testing.T) {
			mp := tc.point
			mp.PolicyCount = tc.lives
			e, err := NewEngine(tc.basis, Config{Product: tc.product, HorizonMonths: 12})
			if err != nil {
				t.Fatal(err)
			}
			const cut = 3
			roll, err := e.ForRoll(cut)
			if err != nil {
				t.Fatal(err)
			}
			r, err := roll.Project(mp)
			if err != nil {
				t.Fatal(err)
			}
			rows, err := e.RollRecord(&mp, &r, cut)
			if err != nil {
				t.Fatal(err)
			}
			if len(rows) != 1 {
				t.Fatalf("got %d rolled records, want one", len(rows))
			}
			got := rows[0]
			if got.PolicyCount != mp.PolicyCount || got.AccountValue.Value != mp.AccountValue.Value ||
				!slices.Equal(got.FIA.Values, mp.FIA.Values) {
				t.Fatalf("rolled count, value and strategies = %g, %g, %v, want %g, %g, %v",
					got.PolicyCount, got.AccountValue.Value, got.FIA.Values,
					mp.PolicyCount, mp.AccountValue.Value, mp.FIA.Values)
			}
		})
	}
}
