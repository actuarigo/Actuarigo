package assets

import (
	"strings"
	"testing"
)

func TestSharedPortfolioLeavesOutForeignHoldingsAndSchedules(t *testing.T) {
	d := newPoolDir(t)
	withSegment := func(row, segment string) string { return strings.TrimSuffix(row, "\n") + "," + segment + "\n" }
	holdingsA := withSegment(bondHead, "segment") + withSegment(bondA, "bermuda")
	holdingsB := withSegment(bondHead, "segment") + withSegment(strings.Replace(bondB, "500000", "not a number", 1), "us")
	a := d.holdings("owned", RecordBondHoldings, holdingsA)
	b := d.holdings("other", RecordBondHoldings, holdingsB)
	// The companion belongs to the portfolio and may name holdings
	// from a later class. The foreign payment is already past.
	schedule := d.holdings("schedule", RecordPrincipalSchedule, schedHead+"B1,2025-12-31,5000\n")
	p := oldSpec(oldPortfolio{Name: "shared", Assumptions: d.write("assumptions.yaml", flatAssumptions), Holdings: []FileRef{a, schedule, b}})
	p.OmitSegments = map[string]bool{"us": true}
	c, err := LoadPool(d.spec(p), LoadOptions{InterestRates: tradingRates(t)})
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Bonds) != 1 || c.Bonds[0].ID != "A1" || c.Bonds[0].Segment != "bermuda" {
		t.Fatalf("held %v, want only A1 in Bermuda", c.Bonds)
	}
	for _, f := range c.Pool.Portfolios[0].Files {
		if (f.File == b.File || f.File == schedule.File) && (f.Stats.LeftOut != 1 || f.Stats.Rejected != 0) {
			t.Errorf("%s: foreign rows were not left out: %+v", f.File, f.Stats)
		}
	}

	// If a CSV record cannot be separated into fields, its segment cannot
	// identify it. Keep the normal file error in that case.
	p.Classes[1].Holdings.File = d.write("unreadable.csv", strings.Replace(holdingsB, "B1,fixed", "B1,\"fixed", 1))
	if _, err := LoadPool(d.spec(p), LoadOptions{InterestRates: tradingRates(t)}); err == nil || !strings.Contains(err.Error(), "quoted-field") {
		t.Fatalf("unidentifiable segment in a malformed CSV row: %v", err)
	} else {
		t.Log(err)
	}
}
