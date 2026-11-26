package assets

import (
	"fmt"
	"github.com/actuarigo/actuarigo/scenarios"
	"math"
	"strings"
	"testing"
)

func TestCashScenarioDomain(t *testing.T) {
	c := loadWith(t, "cash: {rate: {tenor: 3m, scalar: 1, spread: -1.10}}")
	c.Bonds = nil
	_, err := Project(c, Options{ValuationDate: c.ValuationDate, Months: 1, OpeningCash: 1000})
	if err == nil || !strings.Contains(err.Error(), "scenario 1, month 1") {
		t.Fatalf("want rate refusal with scenario and month, got %v", err)
	}
	t.Logf("invalid rate rejected: %v", err)
}

func TestCashSignAndBAControls(t *testing.T) {
	for _, x := range []struct{ opening, annual, borrow, want float64 }{{1000, .03, .06, 1030}, {-1000, .03, .06, -1060}, {1000, -.01, -.02, 990}, {-1000, -.01, -.02, -980}} {
		c := loadWith(t, fmt.Sprintf("cash: {rate: %.9f, borrowing_rate: %.9f}", x.annual, x.borrow))
		c.Bonds = nil
		r, err := Project(c, Options{ValuationDate: c.ValuationDate, Months: 12, OpeningCash: x.opening})
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("cash opening=%.0f annual=%.2f borrow=%.2f yearend=%.9f", x.opening, x.annual, x.borrow, r.Cash[11])
		if math.Abs(r.Cash[11]-x.want) > 1e-8 {
			t.Errorf("cash compounding got%v want%v", r.Cash[11], x.want)
		}
		for i := range r.Cash {
			if math.Abs(r.TotalAssets(i)-r.TotalAssets(i-1)-r.NetInvestmentIncome[i]) > 1e-8 {
				t.Fatal("cash/NII identity")
			}
		}
	}
	c := load(t)
	r0 := project(t, c, nil)
	for i := range c.Bonds {
		c.Bonds[i].StatementSchedule = "BA"
		c.Bonds[i].SBACategory = SBANotEligible
	}
	r1 := project(t, c, nil)
	if !same(r0.Cash, r1.Cash) || !same(r0.NetInvestmentIncome, r1.NetInvestmentIncome) || !same(r0.DefaultLosses, r1.DefaultLosses) {
		t.Fatal("BA labels unexpectedly alter projection without explicit rules")
	}
	t.Logf("BA/not_eligible tags alone change no projected cash,NII,or default loss (130-month control)")
}

func TestCashResolvedRateDomain(t *testing.T) {
	for _, borrow := range []bool{false, true} {
		for _, rate := range []float64{-1, -1.06, math.NaN(), math.Inf(1), math.Inf(-1)} {
			c := loadWith(t, "cash: {rate: 0, borrowing_rate: 0}")
			c.Bonds = nil
			source := &scenarios.RateSource{Rate: rate, Scalar: 1}
			if borrow {
				c.Cash.BorrowingRate = source
			} else {
				c.Cash.Rate = source
			}
			_, err := Project(c, Options{ValuationDate: c.ValuationDate, Months: 2, OpeningCash: 1000})
			if err == nil || !strings.Contains(err.Error(), "scenario 1, month 1") {
				t.Fatalf("borrow %v rate %v: %v", borrow, rate, err)
			}
		}
	}
	// Independent compounding at a valid negative annual rate.
	c := loadWith(t, "cash: {rate: -0.25, borrowing_rate: -0.25}")
	c.Bonds = nil
	r, err := Project(c, Options{ValuationDate: c.ValuationDate, Months: 6, OpeningCash: 1000})
	if err != nil {
		t.Fatal(err)
	}
	want := 1000 * math.Sqrt(1-.25)
	if math.Abs(r.Cash[5]-want) > 1e-8 {
		t.Fatalf("got %v want %v", r.Cash[5], want)
	}
}
