package projection

import (
	"math"
	"path/filepath"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/scenarios"
)

func TestAuditStarterMYGAOpeningMinimumReflectsWithdrawals(t *testing.T) {
	const id = "B0000356"
	root := "../examples/starter/model/config"
	points := readFile(t, ProductFDA, filepath.Join(root, "inforce/myga_layout.yaml"), filepath.Join(root, "inforce/bermuda_myga.csv"))
	var point ModelPoint
	for _, p := range points {
		if p.ID == id {
			point = p
			break
		}
	}
	if point.ID == "" || point.ModalPremium != 581312.99 || point.AccountValue.Value != 581625.73 {
		t.Fatalf("expected the shipped %s record with premium 581312.99 and account value 581625.73; got %+v", id, point)
	}
	rates, err := scenarios.LoadInterestRates(filepath.Join(root, "scenarios/interest_scenarios.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	basis, err := assumptions.LoadBasisWith(filepath.Join(root, "assumptions/myga.yaml"), assumptions.LoadOptions{InterestRates: &rates})
	if err != nil {
		t.Fatal(err)
	}

	// Independent opening state for the issued June 2016 MYGA5: 60 months
	// at its initial 2.6%, then 55 at the 1% renewal. Beginning in month
	// 13, the starter's account history retains 0.98^(1/12) of the credited
	// balance. The remainder is the actual withdrawal, deducted in dollars
	// from the guaranteed minimum, which starts at 87.5% of premium and
	// credits 1% itself. The account replay checks that this history is
	// the one in the input record (allowing the rounding of the premium).
	av, want := point.ModalPremium, .875*point.ModalPremium
	for month := 1; month <= 115; month++ {
		rate := .026
		if month > 60 {
			rate = .01
		}
		av *= math.Pow(1+rate, 1.0/12)
		withdrawal := 0.0
		if month >= 13 {
			withdrawal = av * (1 - math.Pow(.98, 1.0/12))
		}
		av -= withdrawal
		want = math.Max(0, want*math.Pow(1.01, 1.0/12)-withdrawal)
	}
	if math.Abs(av-point.AccountValue.Value) > .03 {
		t.Fatalf("history yields account value %.2f, shipped %.2f", av, point.AccountValue.Value)
	}

	cfg := Config{Product: ProductFDA, HorizonMonths: 24, ValuationDate: time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC)}
	result, err := Project(point, basis, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if got := result.Summary.OpeningMinimumCashValue; math.Abs(got-want) > .03 {
		t.Fatalf("%s opening guaranteed minimum %.2f, want %.2f after historical withdrawals", id, got, want)
	}
}
