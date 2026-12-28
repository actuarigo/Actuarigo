package projection

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
)

// Check each cohort against the survival actually used by the projected
// persisters, with independently converted select-life rates. In particular,
// July anniversaries straddle the January change in generational improvement.
func TestRepairCohortMonthlySurvival(t *testing.T) {
	for _, month := range []time.Month{time.January, time.July, time.November} {
		for _, improvement := range []float64{0, .10} {
			for _, method := range []assumptions.MonthlyMethod{assumptions.Exponential, assumptions.UDD} {
				for _, selective := range []bool{false, true} {
					t.Run(fmt.Sprintf("%s/improvement%g/%s/selective%t", month, improvement, method, selective), func(t *testing.T) {
						b := dollBasis(t, assumptions.CohortDeterioration)
						var csv strings.Builder
						csv.WriteString(selectTestHeader)
						for age := 0; age <= 120; age++ {
							addSelectTestRates(&csv, age, "0.01", "0.015", "0.02", "0.03")
						}
						table, err := assumptions.ReadSelectUltimateCSV("cohort survival", strings.NewReader(csv.String()))
						if err != nil {
							t.Fatal(err)
						}
						b.MortalityTable = assumptions.Flat(table)
						b.MortalityMonthly = method
						imp, _, err := assumptions.ReadImprovement([]byte(fmt.Sprintf("rate: %g\ntype: generational\nbase_year: 2020\n", improvement)), "")
						if err != nil {
							t.Fatal(err)
						}
						b.Improvement = assumptions.Flat(imp)
						if selective {
							b.PostLevelTerm.ExcessLapseReference = assumptions.Flat([]float64{.05})
						}
						mp := dollPolicy
						mp.DurationMonths = mp.CoverageMonths()
						start := time.Date(2020, month, 1, 0, 0, 0, 0, time.UTC)
						e, err := NewEngine(b, Config{Product: ProductTerm, HorizonMonths: 72, ValuationDate: start.AddDate(0, 0, -1)})
						if err != nil {
							t.Fatal(err)
						}
						r, err := e.Project(mp)
						if err != nil {
							t.Fatal(err)
						}
						pb, err := b.For(mp.Policy())
						if err != nil {
							t.Fatal(err)
						}
						p, err := newPLTPolicy(&mp, &pb, e.valYear, e.calYearOf(mp.DurationMonths), e.newlySelect(&mp))
						if err != nil {
							t.Fatal(err)
						}
						for y := 0; y < 5; y++ {
							persisterSurvival := 1.0
							for j := 0; j < 12; j++ {
								persisterSurvival *= 1 - r.Flows.QxMonthly[y*12+j]
							}
							keep := 1.0
							if selective {
								keep = .9 / .95
							}
							for k, g := range p.cohort[y] {
								selectedSurvival := 1.0
								for j := 0; j < 12; j++ {
									idx := y*12 + j
									dur := mp.DurationMonths + idx
									q := pb.Mortality.Qx(mp.IssueAge+g.from/12, (dur-g.from)/12+1, start.AddDate(0, idx, 0).Year(), e.valYear).Q
									qm := -math.Expm1(math.Log1p(-q) / 12)
									if method == assumptions.UDD {
										qm = q / (12 - float64(dur%12)*q)
									}
									selectedSurvival *= 1 - qm
								}
								want := g.ratio * selectedSurvival / persisterSurvival / keep
								got := p.cohort[y+1][k].ratio
								if math.Abs(got-want) > 1e-12+1e-12*math.Abs(want) {
									t.Errorf("year%d group%d ratio %.15g, monthly survival reference %.15g", y+1, k, got, want)
								}
							}
							if selective {
								last := p.cohort[y+1][len(p.cohort[y+1])-1]
								if last.from != mp.DurationMonths+12*(y+1) || !near(last.ratio, .8*(1-keep)/keep, 1e-12) {
									t.Fatalf("selective cohort added at wrong date/value: %+v", last)
								}
							}
						}
						for idx := range r.Flows.InForce {
							dur := mp.DurationMonths + idx
							cy := start.AddDate(0, idx, 0).Year()
							q := pb.Mortality.Qx(mp.IssueAge, dur/12+1, cy, e.valYear).Q
							for _, g := range p.cohort[idx/12] {
								sel := pb.Mortality.Qx(mp.IssueAge+g.from/12, (dur-g.from)/12+1, cy, e.valYear).Q
								q += g.ratio * math.Max(0, pb.Mortality.Qx(mp.IssueAge, dur/12+1, cy, e.valYear).Q-sel)
							}
							if !near(r.Flows.QxAnnual[idx], math.Min(1, q), 1e-12) {
								t.Fatalf("month%d annual mortality %g, cohort reference %g", idx, r.Flows.QxAnnual[idx], q)
							}
							want := r.Flows.InForce[idx] * r.Flows.QxMonthly[idx] * mp.Face
							if !near(r.Flows.DeathBenefits[idx], want, 1e-8) {
								t.Fatalf("month%d death benefit %g, want %g", idx, r.Flows.DeathBenefits[idx], want)
							}
						}
					})
				}
			}
		}
	}
}

func TestRepairCohortCompleteMortality(t *testing.T) {
	for _, method := range []assumptions.MonthlyMethod{assumptions.Exponential, assumptions.UDD} {
		b := dollBasis(t, assumptions.CohortDeterioration)
		b.MortalityMonthly = method
		b.MortalityScalar = assumptions.Flat(100.0)
		b.LapseByPolicyYear = assumptions.Flat([]float64{0})
		mp := dollPolicy
		mp.DurationMonths = mp.CoverageMonths()
		e, err := NewEngine(b, Config{Product: ProductTerm, HorizonMonths: 36})
		if err != nil {
			t.Fatal(err)
		}
		r, err := e.Project(mp)
		if err != nil {
			t.Fatal(err)
		}
		pb, err := b.For(mp.Policy())
		if err != nil {
			t.Fatal(err)
		}
		p, err := newPLTPolicy(&mp, &pb, e.valYear, e.calYearOf(mp.DurationMonths), e.newlySelect(&mp))
		if err != nil {
			t.Fatal(err)
		}
		for _, groups := range p.cohort {
			for _, g := range groups {
				if math.IsNaN(g.ratio) || math.IsInf(g.ratio, 0) || g.ratio < 0 {
					t.Fatalf("nonfinite/negative extinct cohort ratio: %v", g.ratio)
				}
			}
		}
		deaths := 0.0
		for i, n := range r.Flows.Deaths {
			deaths += n
			if r.Flows.InForce[i] < 0 || n < 0 {
				t.Fatal("negative population after complete mortality")
			}
		}
		if !near(deaths, mp.PolicyCount, 1e-10) || r.EndInForce != 0 {
			t.Fatalf("mortality %s deaths %g, survivors %g", method, deaths, r.EndInForce)
		}
	}
}
