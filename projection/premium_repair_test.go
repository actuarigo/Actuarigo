package projection

import (
	"strings"
	"testing"
)

func TestPremiumFixedPercentageMinimumConflict(t *testing.T) {
	for _, product := range []string{ProductUL, ProductIUL} {
		t.Run(product, func(t *testing.T) {
			b := sgBasis(t, 0, 0, sgSpecified("minimum", 3000))
			mp := ulPoint(0, 10000)
			mp.PolicyCount = 1
			mp.Premium = &PremiumPattern{Type: FixedPctPremium, PctOf: PremiumOnFace, PctByPolicyYear: []float64{0.01}}
			mp.UniversalLife.PremiumPattern = PayMinimum
			if product == ProductIUL {
				b = iulFromUL(b, fixedStrategy("fixed", 0.04))
				mp.FIA.Strategies = []string{"fixed"}
				mp.FIA.Values = []float64{10000}
			}
			_, err := Project(mp, b, Config{Product: product, HorizonMonths: 12})
			if err == nil || !strings.Contains(err.Error(), "fixed_pct") || !strings.Contains(err.Error(), "premium_pattern") {
				t.Errorf("conflicting selection: %v", err)
			}
			mp.UniversalLife.PremiumPattern = ""
			r, err := Project(mp, b, Config{Product: product, HorizonMonths: 12})
			if err != nil {
				t.Fatal(err)
			}
			if r.Flows.Premiums[0] != 1000 {
				t.Errorf("valid percentage premium %v, want 1000", r.Flows.Premiums[0])
			}
			mp.Premium = &PremiumPattern{Type: FixedAmountPremium}
			mp.UniversalLife.PremiumPattern = PayMinimum
			r, err = Project(mp, b, Config{Product: product, HorizonMonths: 12})
			if err != nil {
				t.Fatal(err)
			}
			if r.Flows.Premiums[0] != 3000 {
				t.Errorf("valid minimum premium %v, want 3000", r.Flows.Premiums[0])
			}
		})
	}
}

func TestISWLOneYearPremiumPatterns(t *testing.T) {
	for _, mode := range []PremiumMode{Monthly, Quarterly, Annual, Single, ""} {
		for _, years := range []int{1, 2} {
			if mode == Single && years != 1 {
				continue
			}
			b := iswlTestBasis(t, 0, 0, 0.04)
			mp := iswlPoint(0, 10000)
			mp.PolicyCount = 1
			mp.PremiumMode = mode
			mp.PayYears = years
			if mode == "" {
				mp.PayYears = 0
			}
			mp.ModalPremium = 100
			if mode == "" {
				mp.ModalPremium = 0
			}
			pattern := &PremiumPattern{Type: FixedPctPremium, PctOf: PremiumOnFace, PctByPolicyYear: []float64{0.12}}
			mp.Premium = pattern
			for pass := 0; pass < 2; pass++ {
				r := projectISWLTest(t, mp, b, 24)
				sum := 0.0
				for m := 0; m < 24; m++ {
					want := 0.0
					if mode == Single && m == 0 {
						want = 100
					} else if mode != "" && mode != Single && m < years*12 && m%(12/mode.PaymentsPerYear()) == 0 {
						want = 12000 / float64(mode.PaymentsPerYear())
					}
					if got := r.Flows.Premiums[m]; !near(got, want, 1e-8) {
						t.Errorf("mode %s years %d pass %d month %d: premium %v want %v", mode, years, pass, m, got, want)
					}
					if got := r.Flows.FrontEndLoads[m]; !near(got, want*0.06, 1e-8) {
						t.Errorf("mode %s month %d: load %v want %v", mode, m, got, want*0.06)
					}
					if m < 12 {
						sum += r.Flows.Premiums[m]
					}
				}
				if mode == Monthly && sum != 12000 {
					t.Errorf("monthly first-year premium total %v, want 12000", sum)
				}
			}
			if pattern.OnePayYear || pattern.SingleCharges || len(pattern.FrontEndLoad) > 0 {
				t.Fatal("shared premium pattern mutated")
			}
			// Without a configured percentage, the copied zero pattern pays modal input.
			mp.Premium = nil
			r := projectISWLTest(t, mp, b, 1)
			want := 100.0
			if mode == "" {
				want = 0
			}
			if r.Flows.Premiums[0] != want {
				t.Errorf("mode %s omitted pattern: got %v, want %v", mode, r.Flows.Premiums[0], want)
			}
		}
	}
}
