package scenarios

import (
	"strconv"
	"testing"
)

// TestShiftIsTheRolledCurve: on a deterministic single-scenario run, the
// rolled snapshot's scenarios (InterestRates.Shift(t), what
// internal/runner's RollSnapshot writes) are the snapshot route's: the base
// curve rolled t months (RollForward), written as a forward-rolled scenario
// file (WriteScenarioSet). Month k of the base file shifted by t holds the
// forward curve at t+k; the rolled curve's file holds, in month k, its own
// forward curve at k: the same rates, at every tenor of the base file.
func TestShiftIsTheRolledCurve(t *testing.T) {
	_, s := swCurve(t)
	const roll, horizon = 12, 24
	base, err := WriteScenarioSet(s, []string{"plain"}, horizon+roll, t.TempDir(), SetOptions{Name: "base", Roll: RollForwardMode})
	if err != nil {
		t.Fatal(err)
	}
	r, err := LoadInterestRates(base.Layout)
	if err != nil {
		t.Fatal(err)
	}
	shifted := r.Shift(roll)

	// The snapshot route: the base curve's spots (as the base file builds
	// them, its tail the last one-month forward) rolled forward, as a curve
	// with a tenor every month so it is rebuilt exactly.
	maxTerm := base.Tenors[len(base.Tenors)-1].Months
	n := maxTerm + horizon + roll
	spots, err := mustCurve(t, s, "plain").build(nil, n+roll, flatForward)
	if err != nil {
		t.Fatal(err)
	}
	rolled := RollForward(spots[:n+roll+1], roll)
	c := NamedCurve{Name: "rolled"}
	for m := 1; m <= n; m++ {
		c.Tenors = append(c.Tenors, Tenor{Label: tenorText(m), Months: m})
		c.Values = append(c.Values, rolled[m])
	}
	snap := &Snapshot{ValuationDate: s.ValuationDate, Curves: []NamedCurve{c}}
	set, err := WriteScenarioSet(snap, []string{"rolled"}, horizon, t.TempDir(), SetOptions{Name: "rolled", Roll: RollForwardMode})
	if err != nil {
		t.Fatal(err)
	}
	q, err := LoadInterestRates(set.Layout)
	if err != nil {
		t.Fatal(err)
	}
	col := map[int]int{}
	for j, tn := range q.Tenors {
		col[tn.Months] = j
	}
	for k := 0; k <= horizon; k++ {
		for i, tn := range shifted.Tenors {
			j, ok := col[tn.Months]
			if !ok {
				t.Fatalf("tenor %s not in the rolled file", tn.Label)
			}
			near(t, tenorText(tn.Months)+" in month "+tenorText(k), q.Rate(1, k, j), shifted.Rate(1, k, i), 1e-12)
		}
	}
}

// tenorText is a month count as a tenor label.
func tenorText(m int) string {
	if m%12 == 0 {
		return strconv.Itoa(m/12) + "y"
	}
	return strconv.Itoa(m) + "m"
}
