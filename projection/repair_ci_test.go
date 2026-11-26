package projection

import (
	"fmt"
	"math"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// Death consumes opening lives before CI; lapse consumes only the remaining
// original lives. Residual joins are transfers, and retain their reduced face.
func TestRepairCICompetingDecrements(t *testing.T) {
	for _, method := range []assumptions.MonthlyMethod{assumptions.UDD, assumptions.Exponential} {
		for _, product := range []string{ProductTerm, ProductWholeLife} {
			for _, rates := range []struct{ death, incidence float64 }{{.02, 1}, {.99999, .99999}, {0, 0}, {0, 1}, {1, 1}} {
				for _, residual := range []bool{false, true} {
					for _, share := range []float64{.5, 1} {
						for _, count := range []float64{0, 100} {
							name := fmt.Sprintf("%v/%s/q%g/i%g/res%t/share%g/n%g", method, product, rates.death, rates.incidence, residual, share, count)
							t.Run(name, func(t *testing.T) {
								b := basisWith(flatTable(t, rates.death))
								b.MortalityMonthly = method
								b.LapseByPolicyYear = assumptions.Flat([]float64{.12})
								b.Riders = []*assumptions.Rider{ciRider(t, fmt.Sprint(rates.incidence), residual, true)}
								mp := ModelPoint{ID: "ci", IssueAge: 40, Face: 1000, PolicyCount: count, DurationMonths: 11,
									PremiumMode: Monthly, PayYears: 20, ModalPremium: 10, Traditional: TraditionalTerms{CoverageYears: 20}}
								if product == ProductWholeLife {
									mp.Traditional.CoverageYears = 0
								}
								mp = attach(mp, "CI", ptr(share), nil)
								r, err := Project(mp, b, Config{Product: product, HorizonMonths: 14})
								if err != nil {
									t.Fatal(err)
								}
								c, rf := &r.Flows, r.Flows.Riders
								for m := range c.InForce {
									dur := 11 + m
									// UDD incidence: annual decrements spread uniformly over
									// the surviving fraction at this point in the policy year.
									qi := rates.incidence / (12 - float64(dur%12)*rates.incidence)
									if method == assumptions.Exponential {
										qi = 1 - math.Pow(1-rates.incidence, 1.0/12)
									}
									wantCI := (c.InForce[m] - c.Deaths[m]) * qi
									if !near(rf.CIIncidence[m], wantCI, 1e-10) {
										t.Fatalf("month %d: CI %g want %g", m, rf.CIIncidence[m], wantCI)
									}
									remaining := c.InForce[m] - c.Deaths[m] - wantCI
									if !near(c.Lapses[m], remaining*c.WxMonthly[m], 1e-10) {
										t.Fatalf("month %d: lapse %g from remaining %g", m, c.Lapses[m], remaining)
									}
									for label, v := range map[string]float64{"lives": c.InForce[m], "premium": c.Premiums[m], "death benefit": c.DeathBenefits[m], "claims": rf.CIClaims[m]} {
										if v < -1e-10 || math.IsNaN(v) {
											t.Fatalf("month %d: %s %g", m, label, v)
										}
									}
									if m+1 == len(c.InForce) {
										continue
									}
									if !near(c.InForce[m+1], remaining-c.Lapses[m], 1e-10) {
										t.Fatalf("month %d: original group fails conservation", m)
									}
									joins := 0.0
									if residual && share < 1 {
										joins = wantCI
									}
									wantResidual := rf.ResidualInForce[m]*(1-c.QxMonthly[m]) + joins
									if !near(rf.ResidualInForce[m+1], wantResidual, 1e-10) {
										t.Fatalf("month %d: residual %g want %g", m, rf.ResidualInForce[m+1], wantResidual)
									}
									if !near(rf.ResidualDeathBenefits[m], rf.ResidualInForce[m]*c.QxMonthly[m]*(1-share)*1000, 1e-8) {
										t.Fatalf("month %d: residual benefit", m)
									}
								}
							})
						}
					}
				}
			}
		}
	}
}

func TestRepairCIMaturityCount(t *testing.T) {
	for _, product := range []string{ProductWholeLife, ProductEndowment} {
		t.Run(product, func(t *testing.T) {
			b := basisWith(flatTable(t, 0))
			b.Riders = []*assumptions.Rider{ciRider(t, ".2", true, false)}
			mp := ModelPoint{ID: "maturing-ci", IssueAge: 40, Face: 1000, PolicyCount: 100,
				PremiumMode: Single, PayYears: 1, ModalPremium: 10}
			if product == ProductWholeLife {
				mp.Traditional.MaturityAge = 41
			} else {
				mp.Traditional.CoverageYears = 1
				b.Endowment = endowmentBlock(1, nil, false, false)
			}
			r, err := Project(attach(mp, "CI", ptr(.5), nil), b, Config{Product: product, HorizonMonths: 15})
			if err != nil {
				t.Fatal(err)
			}
			c := &r.Flows
			if !near(c.MaturityCount[11], 100, 1e-10) {
				t.Errorf("maturity count %g want 100", c.MaturityCount[11])
			}
			if !near(c.Maturities[11], 90000, 1e-8) {
				t.Errorf("maturity payment %g want 90000", c.Maturities[11])
			}
			if product == ProductEndowment && !near(c.Endowment.Matured[11], 100, 1e-10) {
				t.Errorf("endowment count %g", c.Endowment.Matured[11])
			}
			for m := 12; m < 15; m++ {
				if c.MaturityCount[m] != 0 || c.Maturities[m] != 0 || c.InForce[m] != 0 || c.Riders.ResidualInForce[m] != 0 {
					t.Fatalf("month %d: maturity state not cleared", m)
				}
			}
			if r.EndInForce != 0 {
				t.Fatalf("ending lives %g", r.EndInForce)
			}
		})
	}
}
