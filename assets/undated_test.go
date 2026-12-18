package assets

import (
	"strings"
	"testing"
)

// TestUndatedLoad: an undated load (a page's check, PJ1a §5) reads the
// files and rules with no valuation date: a bond that a run on today's
// date would find matured loads, nothing is calibrated, and the Config
// cannot be projected. FlowsStart is the month end before a file's first
// date.
func TestUndatedLoad(t *testing.T) {
	d := newPoolDir(t)
	assumptions := "ratings: {scheme: letters}\ninvestment_expense: 0.001\ndefaults: {method: par_decrement, rate: 0.002}\n"
	spec := d.spec(oldSpec(oldPortfolio{Name: "a", Assumptions: d.write("a.yaml", assumptions), Holdings: []FileRef{d.holdings("a", RecordBondHoldings,
		bondHead+"A1,fixed,1000000,980000,990000,0.05,2,2001-08-31,A\n")}}))
	c, err := LoadPool(spec, LoadOptions{Undated: true})
	if err != nil {
		t.Fatalf("undated load: %v", err)
	}
	if len(c.Bonds) != 1 || c.Bonds[0].FileShape() != ShapeBullet || c.Bonds[0].Maturity.Format("2006-01-02") != "2001-08-31" {
		t.Errorf("bonds as the file gives them: %+v", c.Bonds)
	}
	if _, err := Project(c, Options{Months: 1, Strategy: NoTrades{}}); err == nil || !strings.Contains(err.Error(), "cannot be projected") {
		t.Errorf("projecting an undated load: %v", err)
	}
	body := []byte("cashflow_id,date,principal,interest\nX,2026-05-15,1,1\nX,2026-03-31,1,1\n")
	if got := FlowsStart(body, nil).Format("2006-01-02"); got != "2026-02-28" {
		t.Errorf("FlowsStart: %s", got)
	}
	if !FlowsStart([]byte("cashflow_id,month,principal,interest\nX,1,1,1\n"), nil).IsZero() {
		t.Error("a file by month has a start")
	}
}
