package reserves

import (
	"math"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

func TestRepairCARVMMandatoryMaturity(t *testing.T) {
	for _, remaining := range []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13} {
		for _, minimum := range []float64{80000, 120000} {
			p := &carvmPolicy{band: &carvmBand{horizonYears: 10}, q: make([]float64, 200), charges: []float64{0.1, 0.1, 0.1, 0.1, 0.1, 0.1}, maturityMonths: 60}
			v, err := p.value(60-remaining, 100000, minimum, 0)
			if err != nil {
				t.Fatal(err)
			}
			want := math.Max(100000, minimum)
			if math.Abs(v.reserve-want) > 1e-8+1e-10*want {
				t.Errorf("%d months to maturity, minimum %.0f: reserve %.9f want %.9f", remaining, minimum, v.reserve, want)
			}
		}
	}
}

// Monthly survival and growth independently establish the final partial
// interval. The documented stream convention pays interval deaths at its end,
// using Plan A for deaths and the surrender rate for mandatory survivors.
func TestRepairCARVMMaturityFractionalEconomics(t *testing.T) {
	for remaining := 1; remaining <= 11; remaining++ {
		p := &carvmPolicy{band: &carvmBand{horizonYears: 10}, q: make([]float64, 200), charges: []float64{0.1, 0.1, 0.1, 0.1, 0.1, 0.1}, maturityMonths: 60, floor: 0.02, iC: 0.06, iA: 0.03}
		for j := range p.q {
			p.q[j] = 0.12
		}
		av, surv := 100000.0, 1.0
		for month := 0; month < remaining; month++ {
			av *= math.Pow(1.02, 1.0/12)
			surv *= math.Pow(1-0.12, 1.0/12)
		}
		years := float64(remaining) / 12
		want := (1-surv)*av*math.Pow(1.03, -years) + surv*av*math.Pow(1.06, -years)
		for _, withdrawal := range []float64{0, 0.1} {
			p.pwShare = withdrawal
			got, err := p.value(60-remaining, 100000, 0, 0.02)
			if err != nil {
				t.Fatal(err)
			}
			if math.Abs(got.reserve-want) > 1e-8+1e-10*want {
				t.Errorf("%d months withdrawal %v: reserve %.9f monthly survival/growth oracle %.9f", remaining, withdrawal, got.reserve, want)
			}
			if got.years != 5 {
				t.Errorf("maturity stream ends at %v years, want 5", got.years)
			}
		}
	}
}

// Synthetic off-anniversary maturity audits the final interval after two
// anniversary elections. The oracle steps every month and pays accumulated
// interval deaths only on an election date, matching the documented convention.
func TestRepairCARVMFinalPartialInterval(t *testing.T) {
	const start, maturity = 47, 65
	for _, openingMinimum := range []float64{80000, 110000} {
		for _, share := range []float64{0, 0.1} {
			p := &carvmPolicy{band: &carvmBand{horizonYears: 10}, q: make([]float64, 200), charges: []float64{.1, .1, .1, .1, .1, .1}, maturityMonths: maturity, floor: .02, fee: 12, iC: .01, iA: .03, pwShare: share, mcv: repairCARVMMinimum(t, .04, .04)}
			for j := range p.q {
				p.q[j] = .12
			}
			want := math.Max(90000, openingMinimum)
			for _, withdrawal := range []float64{0, share} {
				a, m, survival, previousSurvival, deaths, paid := 100000.0, openingMinimum, 1.0, 1.0, 0.0, 0.0
				for month := start + 1; month <= maturity; month++ {
					a = a*math.Pow(1.02, 1.0/12) - 1
					minimumRate := .04 // known through the current guarantee
					if month > 60 {    // AG41 unknown future NI is capped at 3%
						minimumRate = .03
					}
					m *= math.Pow(1+minimumRate, 1.0/12)
					survival *= math.Pow(.88, 1.0/12)
					if month%12 != 0 && month != maturity {
						continue
					}
					elapsed := float64(month-start) / 12
					deaths += (previousSurvival - survival) * math.Max(a, m) * math.Pow(1.03, -elapsed)
					previousSurvival = survival
					benefit := math.Max(.9*a, m)
					if month == maturity {
						benefit = math.Max(a, m)
					}
					want = math.Max(want, deaths+paid+survival*benefit*math.Pow(1.01, -elapsed))
					if month != maturity && month%12 == 0 {
						w := withdrawal * a
						paid += survival * w * math.Pow(1.01, -elapsed)
						a -= w
						m = math.Max(m-w, 0)
					}
				}
			}
			got, err := p.value(start, 100000, openingMinimum, .02)
			if err != nil {
				t.Fatal(err)
			}
			if math.Abs(got.reserve-want) > 1e-8+1e-10*want {
				t.Errorf("minimum %v share %v: got %.9f monthly oracle %.9f", openingMinimum, share, got.reserve, want)
			}
			if got.years != float64(maturity)/12 || got.binding != projection.CARVMMaturity {
				t.Errorf("minimum %v share %v: binding %s@%v, want maturity@%v", openingMinimum, share, got.binding, got.years, float64(maturity)/12)
			}
		}
	}
}
