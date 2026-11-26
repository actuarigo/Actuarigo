package reserves

import (
	"errors"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

func TestAG35AnnualAnchorsAndInterpolation(t *testing.T) {
	for _, tc := range []struct {
		start, n int
		anchors  []int
	}{{0, 36, []int{0, 12, 24, 36}}, {5, 30, []int{0, 7, 19, 30}}, {13, 25, []int{0, 11, 23, 25}}, {5, 0, []int{0}}} {
		var calls []int
		values, err := ag35AnnualValues(tc.start, tc.n, func(t int) (carvmValue, error) {
			calls = append(calls, t)
			return carvmValue{reserve: 100 + float64(t*t), binding: projection.CARVMSurrender, years: 10}, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(calls, tc.anchors) {
			t.Fatalf("start=%d horizon=%d: calls %v, want %v", tc.start, tc.n, calls, tc.anchors)
		}
		for i, left := range calls[:len(calls)-1] {
			right := calls[i+1]
			for month := left + 1; month < right; month++ {
				want := 100 + float64(left*left) + float64(month-left)*float64(right*right-left*left)/float64(right-left)
				if math.Abs(values[month].reserve-want) > 1e-10 || values[month].binding != 0 || values[month].years != 0 {
					t.Fatalf("month %d: %+v, want interpolated %v and blank binding", month, values[month], want)
				}
			}
		}
	}
	sentinel := errors.New("missing current declared rate")
	if _, err := ag35AnnualValues(0, 24, func(month int) (carvmValue, error) {
		if month == 12 {
			return carvmValue{}, sentinel
		}
		return carvmValue{}, nil
	}); !errors.Is(err, sentinel) {
		t.Fatalf("anchor failure lost: %v", err)
	}
}

// Compare the work for an entire 30-year policy, rather than reporting a
// faster price at a point whose option calculation has not changed.
func BenchmarkAG35ReserveSeries(b *testing.B) {
	for _, annual := range []bool{false, true} {
		name := "monthly"
		if annual {
			name = "annual_interpolation"
		}
		b.Run(name, func(b *testing.B) {
			p := minimumIndexedPolicy(b, 60)
			strategy := capStrategy()
			pricing := &ag35Pricing{riskFree: .04, volatility: .2, gridPoints: 64, integrationPoints: 32}
			price := func(month int) (carvmValue, error) {
				k := 5 + month
				av := 100000 * math.Pow(1.03, float64(month)/12)
				return p.indexedValue(k, av, 98000*math.Pow(1.02, float64(month)/12), .9*av, strategy, projection.IndexTerms{Months: 12}, math.Pow(1.03, float64(k%12)/12)-1, nil, pricing)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if annual {
					if _, err := ag35AnnualValues(5, 360, price); err != nil {
						b.Fatal(err)
					}
				} else {
					for month := 0; month <= 360; month++ {
						if _, err := price(month); err != nil {
							b.Fatal(err)
						}
					}
				}
			}
		})
	}
}

func TestAG35InProgressRenewalNeedsDeclaredRate(t *testing.T) {
	loaded, err := loadUSStatBasis(fiaStatBasis(t, "risk_free: 0.04, volatility: 0.2"))
	if err != nil {
		t.Fatal(err)
	}
	bands, _ := loaded.bands(projection.ProductFIA)
	terms := assumptionsWith(t).AccountValue.ContractTerms
	newInput := func() (*projection.Summary, *projection.CashFlows) {
		s := capStrategy()
		growth := .03
		s.IndexFixedGrowth = &growth
		s.Renewal = &assumptions.PolicyRenewal{FIARenewal: &assumptions.FIARenewal{Solve: assumptions.SolveCap}, Guaranteed: .02}
		fia := &assumptions.PolicyFIA{FixedIndexedAnnuity: &assumptions.FixedIndexedAnnuity{ContractTerms: terms}, Strategies: []assumptions.PolicyFIAStrategy{*s}}
		resolved, err := fia.ContractTerms.Resolve(assumptions.Policy{})
		if err != nil {
			t.Fatal(err)
		}
		fia.Terms = *resolved
		mp := d1MP()
		mp.DurationMonths = 6
		mp.FIA = projection.FIATerms{Strategies: []string{"CAP"}, Values: []float64{100}}
		sum := &projection.Summary{ModelPoint: mp, OpeningCashValue: 90, Deferred: projection.DeferredValuation{FIA: fia, IndexTerms: []projection.IndexTerms{{Months: 12}}, IndexProgress: func(int, int) (float64, error) { return .03, nil }}}
		cf := &projection.CashFlows{Reserves: make([]float64, 1), InForce: []float64{1, 1}, AccountValueBOM: []float64{100}, AccountValue: []float64{100}, CashValueEOM: []float64{90}, FIA: &projection.FIAFlows{Strategies: []projection.FIAStrategyFlows{{}}}}
		return sum, cf
	}

	sum, cf := newInput()
	if _, err = (usStatIndexedCARVM{}).fillReserves(sum, &usStatPolicyBasis{band: &bands[0]}, cf); err == nil || !strings.Contains(err.Error(), "requires strategy_current_rates") {
		t.Fatalf("missing declared rate: %v", err)
	}
	current := .08
	sum.ModelPoint.FIA.CurrentRates = []*float64{&current}
	if _, err = (usStatIndexedCARVM{}).fillReserves(sum, &usStatPolicyBasis{band: &bands[0]}, cf); err != nil {
		t.Fatalf("explicit declared rate: %v", err)
	}
}
