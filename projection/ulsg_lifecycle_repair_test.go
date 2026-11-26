package projection

import (
	"github.com/actuarigo/actuarigo/assumptions"
	"reflect"
	"testing"
)

func lifecycleIUL(b *assumptions.Basis, mp *ModelPoint) *assumptions.Basis {
	mp.FIA.Strategies = []string{"fixed"}
	mp.FIA.Values = []float64{mp.AccountValue.Value}
	return iulFromUL(b, fixedStrategy("fixed", 0.04))
}

func TestSGOpeningLostBeforeFirstPremium(t *testing.T) {
	for _, product := range []string{ProductUL, ProductIUL} {
		for _, pw := range []float64{0, 0.000001} {
			b := sgBasis(t, 0, 0, sgSpecified("high", 3000), sgSpecified("low", 1200))
			b.UniversalLife.PartialWithdrawal = assumptions.Flat([]float64{pw})
			mp := ulPoint(12, 10000)
			mp.UniversalLife.PremiumPattern = PayMinimum
			mp.UniversalLife.SGLostGuarantees = []string{"high"}
			if product == ProductIUL {
				b = lifecycleIUL(b, &mp)
			}
			r, err := Project(mp, b, Config{Product: product, HorizonMonths: 24})
			if err != nil {
				t.Fatal(err)
			}
			for m := 0; m < 24; m++ {
				want := 0.0
				if m%12 == 0 {
					want = 1200 * mp.PolicyCount
				}
				if got := r.Flows.Premiums[m]; !near(got, want, 1e-8) {
					t.Errorf("%s withdrawal %v month %d: premiums %v, want %v", product, pw, m, got, want)
				}
				if sgGuarantee(r.Flows.SG, "high").Pass[m] != 0 {
					t.Errorf("%s month %d: opening lost high guarantee revived", product, m)
				}
			}
			// Year 2 target commission: 5% of $1,000 plus 3% of the remaining $200.
			if got, want := r.Flows.Commissions[0], mp.PolicyCount*(1000*0.05+200*0.03); !near(got, want, 1e-8) {
				t.Errorf("%s withdrawal %v: commission %v want %v", product, pw, got, want)
			}
		}
	}
}

func TestSGFinalPassMinimumDiagnostics(t *testing.T) {
	for _, product := range []string{ProductUL, ProductIUL} {
		g := sgSpecified("minimum", 1180)
		g.CatchUp = false
		b := sgBasis(t, 0, 0, g)
		b.UniversalLife.PartialWithdrawal = assumptions.Flat([]float64{0.60})
		mp := ulPoint(0, 0)
		mp.PremiumMode = Monthly
		mp.UniversalLife.PremiumPattern = PayMinimum
		if product == ProductIUL {
			b = lifecycleIUL(b, &mp)
		}
		cfg := Config{Product: product, HorizonMonths: 24}
		e, err := NewEngine(b, cfg)
		if err != nil {
			t.Fatal(err)
		}
		cf := e.NewCashFlows()
		// Reuse the policy and its cash-flow scratch, comparing to a fresh engine.
		for pass := 0; pass < 2; pass++ {
			sum, err := e.ProjectInto(mp, cf)
			if err != nil {
				t.Fatal(err)
			}
			if sum.MinimumUnguaranteed != 0 {
				t.Errorf("%s pass %d: false unguaranteed count %v", product, pass, sum.MinimumUnguaranteed)
			}
			for m := 0; m < 24; m++ {
				if cf.PartialWithdrawals[m] != 0 {
					t.Errorf("%s month %d: final withdrawal %v, want zero", product, m, cf.PartialWithdrawals[m])
				}
				if got, want := cf.Premiums[m], 1180.0/12*mp.PolicyCount; !near(got, want, 1e-8) {
					t.Errorf("%s month %d: premium %v want %v", product, m, got, want)
				}
				if sgGuarantee(cf.SG, "minimum").Pass[m] != 1 {
					t.Errorf("%s month %d: minimum guarantee failed", product, m)
				}
			}
			fresh, err := Project(mp, b, cfg)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(cf.Premiums, fresh.Flows.Premiums) || !reflect.DeepEqual(cf.SG, fresh.Flows.SG) || sum.MinimumUnguaranteed != fresh.Summary.MinimumUnguaranteed {
				t.Errorf("%s pass %d: reused scratch differs from fresh valuation", product, pass)
			}
		}
		// A genuinely lost opening still supplies its final-pass warning count.
		mp.AccountValue.Value = 10000
		mp.UniversalLife.SGLostGuarantees = []string{"minimum"}
		if product == ProductIUL {
			mp.FIA.Values = []float64{10000}
		}
		r, err := Project(mp, b, cfg)
		if err != nil {
			t.Fatal(err)
		}
		if r.Summary.MinimumUnguaranteed != mp.PolicyCount {
			t.Errorf("%s: genuine no-guarantee count %v want %v", product, r.Summary.MinimumUnguaranteed, mp.PolicyCount)
		}
	}
}
