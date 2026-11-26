package reserves

import (
	"encoding/json"
	"math"
	"os"
	"runtime"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

func minimumIndexedPolicy(t testing.TB, fee float64) *carvmPolicy {
	t.Helper()
	p := simpleIndexedPolicy()
	p.band.horizonYears = 30
	p.fee = fee
	for i := range p.q {
		p.q[i] = .02
	}
	terms := assumptions.PolicyContractTerms{MinimumCashValue: assumptions.AVMinimumCashValue{PremiumPct: .875, Rate: .02}}
	var err error
	p.mcv, err = projection.NewMinimumForward(&terms, &projection.ModelPoint{}, .5)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func BenchmarkAG35Minimum(b *testing.B) {
	for _, fee := range []struct {
		name   string
		amount float64
	}{{"no_fee", 0}, {"fee", 60}} {
		b.Run(fee.name, func(b *testing.B) {
			p := minimumIndexedPolicy(b, fee.amount)
			s := capStrategy()
			pricing := &ag35Pricing{riskFree: .04, volatility: .2, gridPoints: 64, integrationPoints: 32}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := p.indexedValue(5, 100000, 98000, 90000, s, projection.IndexTerms{Months: 12}, .03, nil, pricing); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// Freeze pricing output bits for regression. Git history retains the pre-
// refactor Monte Carlo snapshot and its byte-identical caching change; this
// snapshot moves explicitly in the deterministic numerical-method commit.
func TestAG35MinimumSnapshot(t *testing.T) {
	var actual []uint64
	for _, fee := range []float64{0, 60} {
		for _, k := range []int{0, 5, 24} {
			for _, h := range []int{1, 3, 30} {
				p := minimumIndexedPolicy(t, fee)
				p.band.horizonYears = h
				got, err := p.indexedValue(k, 100000, 98000, 90000, capStrategy(), projection.IndexTerms{Months: 12}, .03, nil, &ag35Pricing{riskFree: .04, volatility: .2, gridPoints: 64, integrationPoints: 32})
				if err != nil {
					t.Fatal(err)
				}
				actual = append(actual, math.Float64bits(got.reserve), uint64(got.binding), math.Float64bits(got.years))
			}
		}
	}
	path := "../testdata/us_stat/ag35_minimum_snapshot.json"
	if os.Getenv("AG35_UPDATE_SNAPSHOT") == "1" {
		raw, err := json.MarshalIndent(actual, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(path, append(raw, '\n'), 0600); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var expected []uint64
	if err = json.Unmarshal(raw, &expected); err != nil {
		t.Fatal(err)
	}
	if len(actual) != len(expected) {
		t.Fatal("snapshot length differs")
	}
	for i, x := range actual {
		if runtime.GOARCH != "amd64" && i%3 != 1 {
			a, b := math.Float64frombits(x), math.Float64frombits(expected[i])
			if math.Abs(a-b) <= 1e-12*max(math.Abs(b), 1) {
				continue
			}
		}
		if x != expected[i] {
			t.Fatalf("snapshot element %d: bits %x, expected %x", i, x, expected[i])
		}
	}
}

func TestAG35IndexedFeeStepAgainstMonthly(t *testing.T) {
	for _, k := range []int{0, 5, 11} {
		for _, fee := range []float64{0, 60.01, 1e6} {
			p := simpleIndexedPolicy()
			p.fee = fee
			p.iC = .04
			dt := float64(12-k) / 12
			credit := math.Min(.08, 1.03*math.Pow(1.04, dt)-1)
			want := 100000.0
			for mm := k; mm < 12; mm++ {
				c := 0.0
				if mm == 11 {
					c = credit
				}
				want = math.Max(want*(1+c)-fee/12, 0)
			}
			want /= math.Pow(1.04, dt)
			got, err := p.indexedValue(k, 100000, 0, 0, capStrategy(), projection.IndexTerms{Months: 12}, .03, nil, &ag35Pricing{riskFree: .04, gridPoints: 64, integrationPoints: 32})
			if err != nil {
				t.Fatal(err)
			}
			if want == 0 {
				if got.reserve != 0 {
					t.Fatalf("depleted account: %v", got.reserve)
				}
			} else {
				rel(t, "indexed annual fee step versus independent monthly arithmetic", got.reserve, want, 1e-12)
			}
		}
	}
}
