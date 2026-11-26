package assets

import (
	"reflect"
	"slices"
	"testing"
)

// AM3d: the yellow line. A structured holding rated below A (letters BBB
// or worse or NR, NAIC 2 or worse, blank) is listed with one message;
// a bond rated below A is not; no number moves.
func TestYellowLine(t *testing.T) {
	d := newPoolDir(t)
	letters := d.write("l.yaml", "ratings: {scheme: letters}\ninvestment_expense: 0.001\ndefaults: {method: haircut, rate: 0.002}\n")
	naic := d.write("n.yaml", "ratings: {scheme: naic}\ninvestment_expense: 0.001\ndefaults: {method: haircut, rate: 0.002}\n")
	tranche := func(id, structure, rating string) string {
		return id + "," + structure + ",fixed,1000000,1000000,1000000,0.05,4,,,2027-01-31,2030-01-31,," + rating + "\n"
	}
	load := func(t *testing.T, assume, bondRating, rows string) *Config {
		t.Helper()
		p := oldSpec(oldPortfolio{Name: "a", Assumptions: assume, Holdings: []FileRef{
			d.holdings("bonds", RecordBondHoldings, bondHead+"B1,fixed,1000000,980000,990000,0.05,2,2031-08-31,"+bondRating+"\n"),
			d.holdings("tranches", RecordStructuredHoldings, structuredHead+rows)}})
		c, err := LoadPool(d.spec(p), LoadOptions{InterestRates: tradingRates(t)})
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	for _, x := range []struct {
		name, assume, bond, rating string
		below                      bool
	}{
		{"letters A", letters, "BB", "A", false},
		{"letters AAA", letters, "BB", "AAA", false},
		{"letters BBB", letters, "BB", "BBB", true},
		{"letters NR", letters, "BB", "NR", true},
		{"letters blank", letters, "BB", "", true},
		{"naic 1", naic, "3", "1", false},
		{"naic 2", naic, "3", "2", true},
		{"naic blank", naic, "3", "", true},
	} {
		t.Run(x.name, func(t *testing.T) {
			c := load(t, x.assume, x.bond, tranche("S1", "cmbs", x.rating))
			p := c.Pool.Portfolios[0]
			if !x.below {
				if p.YellowLine != nil || c.Pool.YellowLine != nil {
					t.Fatalf("A or better listed: %v %v", p.YellowLine, c.Pool.YellowLine)
				}
				return
			}
			if want := []YellowLineHolding{{ID: "S1", Rating: x.rating}}; !reflect.DeepEqual(p.YellowLine, want) {
				t.Fatalf("portfolio %v, want %v", p.YellowLine, want)
			}
			if !slices.Equal(c.Pool.YellowLine, []string{"S1"}) {
				t.Fatalf("pool %v", c.Pool.YellowLine)
			}
		})
	}

	// A CLO at BBB and an ABS at BB: both listed, under the one message; the
	// BB bond is not.
	c := load(t, letters, "BB", tranche("S1", "clo", "BBB")+tranche("S2", "abs", "BB")+tranche("S3", "cmbs", "AA"))
	if want := []YellowLineHolding{{"S1", "BBB"}, {"S2", "BB"}}; !reflect.DeepEqual(c.Pool.Portfolios[0].YellowLine, want) {
		t.Fatalf("clo and abs: %v", c.Pool.Portfolios[0].YellowLine)
	}

	// The projection is the same with the warning and without: a tranche at
	// BBB and the same at AA, under rating-blind assumptions.
	project := func(rating string) *Result {
		c := load(t, letters, "BB", tranche("S1", "cmbs", rating))
		r, err := Project(c, Options{ValuationDate: poolVal, Months: 60, Strategy: NoTrades{}, MarketValues: true, Unscaled: true})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	below, above := project("BBB"), project("AA")
	if !reflect.DeepEqual(below.NetInvestmentIncome, above.NetInvestmentIncome) || !reflect.DeepEqual(below.MarketValue, above.MarketValue) {
		t.Fatal("the warning moved a number")
	}
}
