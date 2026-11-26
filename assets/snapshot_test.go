package assets

import (
	"math"
	"strings"
	"testing"
)

// TestMatchedLiabilitiesHaveNoGap: liabilities that pay out exactly the
// bonds' cash flows have no cash flow gap and, with the bonds priced at the
// curve (no spread), no duration gap.
func TestMatchedLiabilitiesHaveNoGap(t *testing.T) {
	c := load(t)
	c.DefaultRate, c.InvestmentExpense = 0, 0
	c.Bonds = []Bond{c.Bonds[0], c.Bonds[1], c.Bonds[2]} // the fixed bonds
	cv := configCurve(c)
	for i := range c.Bonds {
		b := &c.Bonds[i]
		b.MarketValue = b.dirtyValue(0, 0, b.Par, cv) - b.accrued
		if err := b.calibrateAt(0, cv); err != nil {
			t.Fatal(err)
		}
		if math.Abs(b.mvSpread) > 1e-12 {
			t.Fatalf("%s spread %v", b.ID, b.mvSpread)
		}
	}
	n := 130
	free := project(t, c, nil) // opening cash 1000, no liabilities
	liab := make([]float64, n)
	for k := range liab {
		liab[k] = -(free.Coupons[k] + free.Principal[k])
	}
	r, err := Project(c, Options{ValuationDate: c.ValuationDate, Months: n, LiabilityCashFlow: liab, SnapshotMonths: []int{0, 11, 23, 59}, MarketValues: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Snapshots) != 4 || r.Snapshots[2].Month != 23 {
		t.Fatalf("snapshots %d", len(r.Snapshots))
	}
	for _, sn := range r.Snapshots {
		if math.Abs(sn.Cash) > 1e-6 {
			t.Fatalf("month %d: cash %v", sn.Month, sn.Cash)
		}
		for i, g := range sn.ALM.CashFlowGaps {
			if math.Abs(g) > 1e-6 {
				t.Fatalf("month %d: cash flow gap %d = %v", sn.Month, i, g)
			}
		}
		gap, ok := sn.ALM.DurationGap()
		if !ok || math.Abs(gap) > 1e-9 || !near(sn.ALM.Assets.PV, sn.ALM.Liabilities.PV, 1e-12) {
			t.Fatalf("month %d: duration gap %v (%v), PVs %v and %v", sn.Month, gap, ok, sn.ALM.Assets.PV, sn.ALM.Liabilities.PV)
		}
		for i := range sn.ALM.Assets.KRD {
			if math.Abs(sn.ALM.Assets.KRD[i]-sn.ALM.Liabilities.KRD[i]) > 1e-9 {
				t.Fatalf("month %d: KRD gap at tenor %d", sn.Month, i)
			}
		}
	}
	// The year-end holdings: B3 has matured by month 59.
	if h := r.Snapshots[3].Holdings; len(h) != 2 || h[0].ID != "B1" {
		t.Fatalf("month 59 holdings %+v", h)
	}
}

func TestForScenario(t *testing.T) {
	c := load(t)
	if got, err := c.ForScenario(1); err != nil || got != c {
		t.Fatalf("scenario 1: %v", err)
	}
	if _, err := c.ForScenario(2); err == nil || !strings.Contains(err.Error(), "scenario 2 is not in the asset interest_scenarios") {
		t.Fatalf("scenario 2: %v", err)
	}
	c.InterestRates.Scenarios = append(c.InterestRates.Scenarios, c.InterestRates.Scenarios[0])
	c.InterestRates.Scenarios[1].Rates = [][]float64{{0.02, 0.03, 0.04}}
	c2, err := c.ForScenario(2)
	if err != nil || c2 == c || c2.Scenario != 2 || c.Scenario != 1 {
		t.Fatalf("scenario 2: %v", err)
	}
	// Recalibrated on scenario 2's curve: the market spreads move, the
	// original config does not.
	if c2.Bonds[0].MarketSpread() == c.Bonds[0].MarketSpread() {
		t.Fatal("market spread did not move with the curve")
	}
	cv := configCurve(c2)
	if got := c2.Bonds[0].dirtyValue(0, c2.Bonds[0].MarketSpread(), c2.Bonds[0].Par, cv) - c2.Bonds[0].AccruedInterest(); !near(got, c2.Bonds[0].MarketValue, 1e-9) {
		t.Fatalf("scenario 2 market value %v", got)
	}
}
