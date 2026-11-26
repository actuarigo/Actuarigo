package projection

import (
	"math"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// The credit multiplier multiplies each term's credit after the cap and the
// floor: a 10% credit × 1.3 is 13%, a −5% return floored at 0 stays 0, and
// a cap of 8% × 1.3 is 10.4%; the multiplier is read at the policy year the
// term starts in, and a current-rate override does not replace it.
func TestCreditMultiplier(t *testing.T) {
	ctx := CreditingContext{DurationMonths: 0, Months: 36}
	for _, c := range []struct {
		name    string
		ret     []float64
		cap     []float64
		mult    []float64
		current *float64
		want    [3]float64 // the credits at the ends of years 1, 2 and 3
	}{
		{"10% × 1.3", []float64{0.10}, nil, []float64{1.3}, nil, [3]float64{0.13, 0.13, 0.13}},
		{"-5% floored", []float64{-0.05}, nil, []float64{1.3}, nil, [3]float64{0, 0, 0}},
		{"capped", []float64{0.12}, []float64{0.08}, []float64{1.3}, nil, [3]float64{0.104, 0.104, 0.104}},
		{"by year", []float64{0.10}, nil, []float64{1, 1, 1.5}, nil, [3]float64{0.10, 0.10, 0.15}},
		{"current cap", []float64{0.12}, []float64{0.08}, []float64{1.3}, ptr(0.05), [3]float64{0.065, 0.104, 0.104}},
	} {
		s := &assumptions.PolicyFIAStrategy{FIAStrategy: &assumptions.FIAStrategy{Name: "X", Method: assumptions.FIACap, TermMonths: 12},
			IndexReturns: c.ret, Cap: c.cap, CreditMultiplier: c.mult}
		cr, _, err := fiaCrediting(s, IndexTerms{Months: 12}, c.current, nil, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		rates, err := cr.Rates(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for y, want := range c.want {
			if got := rates[12*y+11]; !near(got, want, 1e-15) || rates[12*y+5] != 0 {
				t.Errorf("%s: year %d credit %v, want %v", c.name, y+1, got, want)
			}
		}
	}
	// No multiplier, or a fixed strategy: the method's own crediting.
	s := &assumptions.PolicyFIAStrategy{FIAStrategy: &assumptions.FIAStrategy{Name: "X", Method: assumptions.FIACap, TermMonths: 12}, IndexReturns: []float64{0.1}}
	if cr, _, _ := fiaCrediting(s, IndexTerms{Months: 12}, nil, nil, nil, nil); cr == nil {
		t.Fatal("no crediting")
	} else if _, ok := cr.(MultipliedCredit); ok {
		t.Error("no multiplier, yet multiplied")
	}
}

// On an IUL, an index strategy with a multiplier credits the multiplied
// rate at its term end, on the strategy's value then.
func TestIULCreditMultiplier(t *testing.T) {
	mult := specifiedStrategy("IDX", 12, 0.10)
	mult.CreditMultiplier = assumptions.Flat([]float64{1.3})
	mp := ulPoint(30, 9000)
	mp.FIA = FIATerms{Strategies: []string{"IDX"}, Values: []float64{9000}}
	r := projectIUL(t, mp, iulFromUL(ulTestBasis(t, 0, 0), mult), 12)
	s := r.Flows.FIA.Strategies[0]
	if s.CreditedRate[5] != 0.13 || !near(s.IndexCredit[5], s.AV[5]/1.13*0.13, 1e-9) {
		t.Fatalf("term end: rate %v, credit %v on %v", s.CreditedRate[5], s.IndexCredit[5], s.AV[5])
	}
}

// Identity: an account value bonus b on a fixed strategy at 0% is a fixed
// strategy at b, column by column, bit for bit (but the credited rate,
// which is the strategy's own, 0), and the bonus is then all of the
// interest credited.
func TestAVBonusIsInterest(t *testing.T) {
	ul := ulTestBasis(t, 0.002, 0.03)
	mp := ulPoint(30, 9000)
	mp.FIA = FIATerms{Strategies: []string{"FIX"}, Values: []float64{9000}}
	at := projectIUL(t, mp, iulFromUL(ul, fixedStrategy("FIX", 0.0125)), 360)
	bonus := iulFromUL(ul, fixedStrategy("FIX", 0))
	bonus.IndexedUniversalLife.UL.AVBonus = assumptions.Flat([]float64{0.0125})
	b := projectIUL(t, mp, bonus, 360)
	nearCashFlows(t, &at.Flows, &b.Flows, 0, "CreditedRate")
	if b.Flows.CreditedRate[0] != 0 {
		t.Fatalf("credited rate %v: the strategy's own", b.Flows.CreditedRate[0])
	}
	if at.Flows.Bonus != nil || b.Flows.Bonus == nil {
		t.Fatal("the bonus column only on a line with a bonus")
	}
	interest := b.Flows.InterestCredited
	for m, x := range b.Flows.Bonus.AVBonus {
		if !near(x, interest[m], 1e-9*math.Max(1, math.Abs(x))) {
			t.Fatalf("month %d: bonus %v, interest %v", m+1, x, interest[m])
		}
	}
}

// On an index strategy the bonus accrues monthly between its crediting
// anniversaries, and a bonus from policy year 4 starts there: with no
// decrements or charges the account value grows at the bonus alone in
// those months.
func TestAVBonusOnIndexStrategy(t *testing.T) {
	ul := ulTestBasis(t, 0, 0).UniversalLife
	u := *ul
	u.COIScalar, u.PremiumLoad, u.PolicyFeeMonthly, u.Per1000FaceMonthly = assumptions.Flat(0.0), assumptions.Flat([]float64{}), assumptions.Flat(0.0), assumptions.Flat([]float64{})
	u.AVBonus = assumptions.Flat([]float64{0, 0, 0, 0.0025})
	b := iulFromUL(ulTestBasis(t, 0, 0), specifiedStrategy("IDX", 12, 0.06))
	b.IndexedUniversalLife.UL = &u
	mp := ulPoint(30, 9000)
	mp.ModalPremium = 0
	mp.FIA = FIATerms{Strategies: []string{"IDX"}, Values: []float64{9000}}
	r := projectIUL(t, mp, b, 24)
	av := r.Flows.AccountValue
	if av[4] != av[0] { // policy months 30-34: year 3, no bonus, no credit
		t.Fatalf("year 3: %v to %v", av[0], av[4])
	}
	if got, want := av[7]/av[6], math.Pow(1.0025, 1.0/12); !near(got, want, 1e-12) { // policy month 37: year 4
		t.Fatalf("year 4 growth %v, want %v", got, want)
	}
	if r.Flows.Bonus.AVBonus[4] != 0 || !near(r.Flows.Bonus.AVBonus[7], av[7]-av[6], 1e-9) {
		t.Fatalf("bonus column %v, %v", r.Flows.Bonus.AVBonus[4], r.Flows.Bonus.AVBonus[7])
	}
}
