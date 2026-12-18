package generate

import (
	"fmt"
	"testing"

	"github.com/actuarigo/actuarigo/scenarios"
)

// A config's Spots (an extrapolated market curve) are what the
// forward-based generators roll and what month 0 quotes, not the curve's
// own tenors held flat beyond the last.
func TestSpotsReplaceCurveTenors(t *testing.T) {
	c := bmaConfig(t)
	g, p := detBuf(t, c)
	plain := newBuf(p)
	if err := g.Generate(1, plain); err != nil {
		t.Fatal(err)
	}
	through := c.Months + longestTerm(c.Curve.Tenors)
	spots := make([]float64, through+1)
	for m := range spots {
		spots[m] = 0.03 + 0.03*float64(m)/float64(through) // rising past the 40y quote
	}
	c.Spots = spots
	g, p = detBuf(t, c)
	buf := newBuf(p)
	if err := g.Generate(1, buf); err != nil {
		t.Fatal(err)
	}
	disc := scenarios.Discounts(spots, through)
	moved := false
	for _, m := range []int{0, 12, 120, 180} {
		for j, tn := range c.Curve.Tenors {
			want := scenarios.Quote(c.Curve.Rates, tn.Months, scenarios.ForwardCurve(disc, m))
			near(t, fmt.Sprintf("month%d %s", m, tn.Label), buf.Rates[m][j], want, 1e-15)
			moved = moved || buf.Rates[m][j] != plain.Rates[m][j]
		}
	}
	if !moved {
		t.Error("the spots did not change the scenarios")
	}

	c.Spots, c.Generator = spots, "forward"
	c.Forward = ForwardSettings{Shifts: []float64{0}}
	g, p = detBuf(t, c)
	buf = newBuf(p)
	if err := g.Generate(1, buf); err != nil {
		t.Fatal(err)
	}
	for j, tn := range c.Curve.Tenors {
		near(t, "forward month120 "+tn.Label, buf.Rates[120][j], scenarios.Quote(c.Curve.Rates, tn.Months, scenarios.ForwardCurve(disc, 120)), 1e-15)
	}
}
