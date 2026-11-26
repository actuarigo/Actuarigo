package projection

import (
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

func TestRepair11MinimumCaptureBounds(t *testing.T) {
	b := fdaTestBasis(t, 0, 0, 0.01, nil, assumptions.AVMinimumCashValue{PremiumPct: 1, Rate: 0.01})
	e, err := NewEngine(b, Config{Product: ProductFDA, HorizonMonths: 24})
	if err != nil {
		t.Fatal(err)
	}
	roll, err := e.ForRoll(12)
	if err != nil {
		t.Fatal(err)
	}
	cf := roll.NewCashFlows()
	mp := fdaPoint(12, 100000)
	mp.AccountValue.MinimumCashValue = paidPtr(100000)
	if _, err := roll.ProjectInto(mp, cf); err != nil {
		t.Fatal(err)
	}
	for _, month := range []int{0, 25} {
		cf.RolledAV.Month = month
		if err := writeRolledMinimum(cf, mustResolve(t, &b.AccountValue.ContractTerms)); err == nil || !strings.Contains(err.Error(), "outside month-end values") {
			t.Fatalf("month%d: want minimum bounds error, got%v", month, err)
		}
	}
}
