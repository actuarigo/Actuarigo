package projection

import (
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/reinsurance"
)

// The opening risk includes current-month payments only when the record's
// valuation date says they were already paid. Test the actual YRT consumer as
// well as gross cash flows, including its ordinary BOM pricing convention.
func TestRepairROPOpeningExposureYRT(t *testing.T) {
	for _, product := range []string{ProductWholeLife, ProductPreneed} {
		for _, interest := range []float64{0, .12} {
			for _, tc := range []struct {
				name     string
				mode     PremiumMode
				duration int
				paid     bool
				prior    *float64
				grade    float64
			}{
				{"single-paid", Single, 0, true, nil, 0},
				{"single-explicit", Single, 0, true, ptr(1500.0), 0},
				{"single-unpaid", Single, 0, false, nil, 0},
				{"annual-paid", Annual, 12, true, nil, 0},
				{"annual-explicit", Annual, 12, true, ptr(1500.0), 0},
				{"annual-unpaid", Annual, 12, false, ptr(1000.0), 0},
				{"monthly-paid", Monthly, 12, true, nil, 0},
				{"monthly-unpaid", Monthly, 12, false, nil, 0},
				{"graded-rop-binding", Single, 0, true, nil, .05},
				{"graded-face-binding", Single, 0, true, nil, .2},
			} {
				t.Run(fmt.Sprintf("%s/%g/%s", product, interest, tc.name), func(t *testing.T) {
					premium := 1000.0
					if tc.mode == Monthly {
						premium = 100
					}
					mp := ModelPoint{ID: tc.name, IssueAge: 40, Face: 10000, PolicyCount: 100, PremiumMode: tc.mode, PayYears: 20, ModalPremium: premium, PremiumsPaid: tc.prior,
						Traditional: TraditionalTerms{ROP: true, ROPYears: 20, ROPInterest: interest, ROPPaidOn: ROPOnDeath}}
					if tc.mode == Single {
						mp.PayYears = 1
					}
					if tc.grade > 0 {
						mp.Traditional.Graded = true
						mp.Traditional.GradedPcts = []float64{tc.grade}
					}
					cfg := Config{Product: product, HorizonMonths: 2}
					if tc.paid || tc.duration > 0 {
						mp.IssueDate = time.Date(2025-tc.duration/12, 1, 1, 0, 0, 0, 0, time.UTC)
						cfg.ValuationDate = time.Date(2025, 1, 15, 0, 0, 0, 0, time.UTC)
						if !tc.paid {
							cfg.ValuationDate = time.Date(2024, 12, 31, 0, 0, 0, 0, time.UTC)
						}
					}
					e, err := NewEngine(basisWith(flatTable(t, .02)), cfg)
					if err != nil {
						t.Fatal(err)
					}
					if err := e.SetTreaties(&reinsurance.Treaties{Treaties: []*reinsurance.Treaty{yrt(t, "opening", 0, reinsurance.NARDeathBenefit, 0)}}); err != nil {
						t.Fatal(err)
					}
					r, err := e.Project(mp)
					if err != nil {
						t.Fatal(err)
					}
					g := math.Pow(1+interest, 1.0/12)
					history, raw := 0.0, 0.0
					if tc.duration > 0 {
						history, raw = 1000*(1+interest), 1000
						if tc.mode == Monthly {
							raw = 1200
							history = 1200
							if interest > 0 {
								history = 100 * g * ((1 + interest) - 1) / (g - 1)
							}
						}
					}
					current := premium
					if tc.prior != nil {
						rebuilt := raw
						if tc.paid {
							rebuilt += premium
						}
						scale := *tc.prior / rebuilt
						history *= scale
						if tc.paid {
							current *= scale
						}
					}
					opening := history
					if tc.paid {
						opening += current
					}
					accumulated := history + current
					benefit := accumulated * math.Sqrt(g)
					opening = math.Max(opening, mp.Face*tc.grade)
					benefit = math.Max(benefit, mp.Face*tc.grade)
					c, y := &r.Flows, &r.Flows.Ceded[0]
					check := func(label string, got, want float64) {
						t.Helper()
						if math.Abs(got-want) > 1e-8+1e-10*math.Max(math.Abs(got), math.Abs(want)) {
							t.Errorf("%s %g want %g", label, got, want)
						}
					}
					projected := 100 * premium
					if tc.paid {
						projected = 0
					}
					check("projected premium", c.Premiums[0], projected)
					check("opening gross benefit", c.DeathBenefitBOM[0], opening)
					check("gross benefit", c.DeathBenefit[0], benefit)
					check("gross death payment", c.DeathBenefits[0], c.Deaths[0]*benefit)
					check("YRT opening NAR", y.NAR[0], 100*opening)
					check("YRT death payment", y.DeathBenefits[0], c.Deaths[0]*opening)
					price := 3.0
					if tc.duration > 0 {
						price = 4.5
					}
					check("YRT premium", y.YRTPremiums[0], 100*opening*price/1000/12)
					next := accumulated * g
					check("next opening avoids double payment", c.DeathBenefitBOM[1], math.Max(next, mp.Face*tc.grade))
					if tc.mode == Monthly {
						next += premium
					}
					check("next gross benefit", c.DeathBenefit[1], math.Max(next*math.Sqrt(g), mp.Face*tc.grade))
				})
			}
		}
	}
}
