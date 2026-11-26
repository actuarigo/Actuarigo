package projection

import (
	"errors"
	"github.com/actuarigo/actuarigo/assumptions"
	"math"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/reinsurance"
)

func TestSPIAExcessTreatyRefused(t *testing.T) {
	for _, limitOnly := range []bool{false, true} {
		tr := coinsuranceExcess("excess", 50000)
		if limitOnly {
			tr.LayerLimit, tr.ExcessOfRetention = tr.ExcessOfRetention, nil
		}
		ts := &reinsurance.Treaties{Treaties: []*reinsurance.Treaty{tr}}
		err := CheckTreatySet("annuity", ProductSPIA, ts)
		var refusal *TreatySetError
		if !errors.As(err, &refusal) || refusal.Treaty != "excess" || !strings.Contains(err.Error(), "A payout annuity has no face amount") {
			t.Fatalf("face layer: %v", err)
		}
		e, err := NewEngine(annuityBasis(t, 0), Config{Product: ProductSPIA, HorizonMonths: 24})
		if err != nil {
			t.Fatal(err)
		}
		e.SetReserveBasis(testReserves{})
		if err := e.SetTreaties(ts); err == nil || !strings.Contains(err.Error(), "A payout annuity has no face amount") {
			t.Fatalf("engine: %v", err)
		}
	}
}

// Twenty-three scheduled payments of 1,000, ceded one half, independently
// of the absent face amount. This retains the audit's contract as a control.
func TestSPIAQuotaSharePayments(t *testing.T) {
	mp := spia(AnnuityCertain, 10, 0)
	mp.PolicyCount = 1
	r := project(t, treatyEngine(t, annuityBasis(t, 0), ProductSPIA, 24, coinsurance("quota", .5)), mp)
	gross, ceded := 0.0, 0.0
	for m, payment := range r.Flows.AnnuityPayments {
		gross += payment
		ceded += r.Flows.Ceded[0].AnnuityPayments[m]
	}
	if gross != 23*1000 || ceded != 23*1000*.5 {
		t.Fatalf("payments gross=%v ceded=%v", gross, ceded)
	}
}

func TestWLCashBonusCoinsRefused(t *testing.T) {
	for _, cash := range []bool{true, false} {
		_, b := scaleAndBonus(t, .02, cash)
		for _, form := range []reinsurance.Form{reinsurance.Coinsurance, reinsurance.Modco, reinsurance.YRT} {
			tr := coinsurance("share", .5)
			tr.Form = form
			err := CheckTreatyDividends(&reinsurance.Treaties{Treaties: []*reinsurance.Treaty{tr}}, b)
			if refused := cash && form != reinsurance.YRT; (err != nil) != refused {
				t.Fatalf("cash=%v form=%s: %v", cash, form, err)
			}
		}
		if !cash {
			b.Improvement = assumptions.Flat(assumptions.MortalityImprovement{})
			b.MortalityTable = assumptions.Flat(flatTable(t, 0))
			b.LapseByPolicyYear = assumptions.Flat([]float64{0})
			mp := ModelPoint{ID: "attached", IssueAge: 50, Face: 1000, PolicyCount: 1, PremiumMode: Annual, PayYears: 20, ModalPremium: 100}
			r := project(t, treatyEngine(t, b, ProductWholeLife, 13, coinsurance("coins", .5)), mp)
			if math.Abs(r.Flows.Par.PUAFace[12]-1000*.02) > 1e-9 {
				t.Fatalf("attached bonus %v", r.Flows.Par.PUAFace[12])
			}
		}
	}
}
