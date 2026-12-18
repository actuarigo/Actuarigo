package reserves

import (
	"math"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

func repairCARVMMinimum(t *testing.T, first, later float64) *projection.MinimumForward {
	t.Helper()
	cmt := 0.03
	rate := &assumptions.Model805Rate{CMT: &cmt, Redetermination: &assumptions.Model805Redetermination{EveryYears: assumptions.Flat(5.0)}}
	rate.SetIssueRates(first, nil)
	rate.Redetermination.SetRates(map[int]float64{2031: later})
	terms := &assumptions.PolicyContractTerms{MinimumCashValue: assumptions.AVMinimumCashValue{PremiumPct: 1, Model805: rate, RedeterminedEvery: 5}}
	mp := projection.ModelPoint{IssueDate: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	m, err := projection.NewMinimumForward(terms, &mp, 0.5)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// AG41 rates are integrated independently on absolute policy months. Known
// redeterminations through valuation apply; future ones use capped NI. All
// benefits and discount rates are nonnegative; with no discount or fees the
// latest full minimum dominates withdrawal alternatives (lost interest).
func TestRepairCARVMMinimumStateOrder(t *testing.T) {
	for _, rates := range [][2]float64{{0.01, 0.03}, {0.03, 0.01}} {
		p := &carvmPolicy{band: &carvmBand{horizonYears: 10}, q: make([]float64, 200), mcv: repairCARVMMinimum(t, rates[0], rates[1])}
		for _, pw := range []float64{0, 0.1, 0.2, 0} {
			p.pwShare = pw
			for _, k := range []int{0, 61, 1, 0, 59, 60, 0} {
				got, err := p.value(k, 100000, 100000, 0)
				if err != nil {
					t.Fatal(err)
				}
				end := (k/12 + 10) * 12
				want := 100000.0
				known := rates[0]
				if k >= 60 {
					known = rates[1]
				}
				next := (k/60 + 1) * 60
				for pm := k; pm < end; pm++ {
					r := known
					if pm >= next {
						r = math.Min(math.Max(p.iC, known), .03)
					}
					want *= math.Pow(1+r, 1.0/12)
				}
				if math.Abs(got.reserve-want) > 1e-8+1e-10*want {
					t.Errorf("rates %v withdrawal %v month %d: reserve %.9f, fresh monthly oracle %.9f", rates, pw, k, got.reserve, want)
				}
			}
		}
	}
}

func TestRepairCARVMOpeningBeforeAfterMonthlyValuations(t *testing.T) {
	for _, rates := range [][2]float64{{0.01, 0.03}, {0.03, 0.01}} {
		basis := carvmBasisFile(t, "{fixed: 0}", "{fixed: 0}", "issue_year", d1Options(t, ""))
		exp := assumptionsWith(t)
		cmt := 0.03
		rate := &assumptions.Model805Rate{CMT: &cmt, Redetermination: &assumptions.Model805Redetermination{EveryYears: assumptions.Flat(5.0)}}
		rate.SetIssueRates(rates[0], nil)
		rate.Redetermination.SetRates(map[int]float64{2031: rates[1]})
		exp.AccountValue.MinimumCashValue = *assumptions.MinimumTerms(assumptions.AVMinimumCashValue{PremiumPct: 1, Model805: rate})
		mp := d1MP()
		opening := 100000.0
		mp.AccountValue.MinimumCashValue = &opening
		r := mustCarvmRun(t, basis, exp, mp, 2)
		fresh := carvmPolicyOf(t, basis, &r)
		before, err := fresh.value(0, 100000, 100000, 0.05)
		if err != nil {
			t.Fatal(err)
		}
		for j := 0; j < 2; j++ {
			lives := inForceAtEnd(&r.Flows, j)
			_, err = fresh.value(j+1, r.Flows.AccountValue[j]/lives, r.Flows.MinimumCashValueEOM()[j], 0.05)
			if err != nil {
				t.Fatal(err)
			}
		}
		after, err := fresh.value(0, 100000, 100000, 0.05)
		if err != nil {
			t.Fatal(err)
		}
		if math.Abs(after.reserve-before.reserve) > 1e-8+1e-10*before.reserve {
			t.Errorf("rates %v: opening before %.9f after monthly loop %.9f", rates, before.reserve, after.reserve)
		}
		if got := r.Summary.OpeningReserve; math.Abs(got-before.reserve) > 1e-8+1e-10*before.reserve {
			t.Errorf("rates %v: filled opening %.9f fresh %.9f", rates, got, before.reserve)
		}
	}
}
