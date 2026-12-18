package reserves

import (
	"math"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// UC2c's tests: a fixed indexed annuity holding several strategies. Every
// expected value is typed here from its formula, not from the code tested.

func fixedStrategy(rate float64) *assumptions.PolicyFIAStrategy {
	return &assumptions.PolicyFIAStrategy{FIAStrategy: &assumptions.FIAStrategy{Name: "FIXED", Method: assumptions.FIAFixed, Floor: rate}}
}

func parStrategy(par float64) *assumptions.PolicyFIAStrategy {
	return &assumptions.PolicyFIAStrategy{FIAStrategy: &assumptions.FIAStrategy{Name: "PAR", Method: assumptions.FIAParticipation, TermMonths: 12}, Participation: []float64{par}}
}

// uc2cCall is the Black-Scholes value of a call on an index at 1 with strike
// x, one year, annual effective rate rf and volatility vol, no dividend.
func uc2cCall(x, rf, vol float64) float64 {
	r := math.Log(1 + rf)
	d1 := (r - math.Log(x) + vol*vol/2) / vol
	phi := func(z float64) float64 { return .5 * (1 + math.Erf(z/math.Sqrt2)) }
	return phi(d1) - x/(1+rf)*phi(d1-vol)
}

// strategiesContract is a contract on the given strategies with account
// values values per policy, at its valuation date (one projection month),
// each strategy on its own index unless indices says otherwise.
func strategiesContract(strats []*assumptions.PolicyFIAStrategy, values []float64) (*projection.Summary, *projection.CashFlows) {
	names := make([]string, len(strats))
	flows := make([]projection.FIAStrategyFlows, len(strats))
	terms := make([]projection.IndexTerms, len(strats))
	for i, s := range strats {
		names[i] = s.Name
		flows[i] = projection.FIAStrategyFlows{Name: s.Name, Method: s.Method, AV: []float64{values[i]}, CreditedRate: []float64{s.Floor}}
		terms[i] = projection.IndexTerms{Months: max(s.TermMonths, 12)}
	}
	sum := &projection.Summary{ModelPoint: projection.ModelPoint{FIA: projection.FIATerms{Strategies: names, Values: values}},
		Deferred: projection.DeferredValuation{IndexTerms: terms}}
	return sum, &projection.CashFlows{Reserves: make([]float64, 1), FIA: &projection.FIAFlows{Strategies: flows}}
}

// §4.1: half in a fixed account at 3%, half in a capped strategy, zero
// volatility. The fund at the term's end is the fixed half at 3% plus the
// indexed half at its certain credit, the forward's 4% (below the 8% cap):
// 50 × 1.03 + 50 × 1.04. Its guaranteed floor (50 × 1.03 + 50) is valued
// at the surrender rate, the indexed credit above it at the risk-free rate.
func TestUC2cFixedPlusCappedClosedForm(t *testing.T) {
	pricing := &ag35Pricing{riskFree: .04, gridPoints: 64, integrationPoints: 32}
	sum, cf := strategiesContract([]*assumptions.PolicyFIAStrategy{fixedStrategy(.03), capStrategy()}, []float64{50, 50})
	fund := newStrategiesFund([]*assumptions.PolicyFIAStrategy{fixedStrategy(.03), capStrategy()}, sum, cf, pricing)
	if !fund.exact || fund.lead != 1 {
		t.Fatalf("a fixed account and one capped strategy are valued exactly on the capped strategy: exact %v lead %d", fund.exact, fund.lead)
	}
	for _, ic := range []float64{.03, .04, .06} {
		p := simpleIndexedPolicy()
		p.iC = ic
		got, err := fund.value(p, 0, 100, 0, 90)
		if err != nil {
			t.Fatal(err)
		}
		atEnd := 50*1.03 + 50*1.04 // the guaranteed fund at the term's end
		floor := 50*1.03 + 50
		credit := atEnd - floor
		want := math.Max(90, floor/(1+ic)+credit/1.04)
		rel(t, "fixed plus capped at zero volatility", got.reserve, want, 1e-12)
	}
}

// §4.2: the same contract valued exactly and each strategy on its own: the
// sum is never below the exact value.
func TestUC2cEachOnItsOwnNotBelowExact(t *testing.T) {
	pricing := &ag35Pricing{riskFree: .04, volatility: .2, gridPoints: 64, integrationPoints: 32}
	terms := assumptions.PolicyContractTerms{MinimumCashValue: assumptions.AVMinimumCashValue{PremiumPct: 1}}
	for _, c := range []struct{ mcv, cash float64 }{{0, 90}, {98, 98}, {101, 101}} {
		for _, horizon := range []int{1, 3} {
			p := simpleIndexedPolicy()
			p.band.horizonYears = horizon
			if c.mcv > 0 {
				var err error
				if p.mcv, err = projection.NewMinimumForward(&terms, &projection.ModelPoint{}, 0); err != nil {
					t.Fatal(err)
				}
			}
			strats := []*assumptions.PolicyFIAStrategy{fixedStrategy(.01), capStrategy()}
			sum, cf := strategiesContract(strats, []float64{40, 60})
			fund := newStrategiesFund(strats, sum, cf, pricing)
			exact, err := fund.value(p, 0, 100, c.mcv, c.cash)
			if err != nil {
				t.Fatal(err)
			}
			fund.exact = false
			each, err := fund.value(p, 0, 100, c.mcv, c.cash)
			if err != nil {
				t.Fatal(err)
			}
			if each.reserve < exact.reserve*(1-1e-12) {
				t.Errorf("minimum %v, %d years: each on its own %v below exact %v", c.mcv, horizon, each.reserve, exact.reserve)
			}
		}
	}
}

// §4.3: a cap and a participation strategy on one index are one credit,
// their share-weighted sum. One reset: the reserve is the floor at the
// surrender rate plus the weighted Black-Scholes credits at the risk-free
// rate; and the combined credit's call above any strike is the integral
// of the weighted payoff against the lognormal index.
func TestUC2cCapAndParticipationOneCredit(t *testing.T) {
	const rf, vol = .04, .2
	pricing := &ag35Pricing{riskFree: rf, volatility: vol, gridPoints: 64, integrationPoints: 32}
	strats := []*assumptions.PolicyFIAStrategy{capStrategy(), parStrategy(.5)}
	strats[0].IndexName, strats[1].IndexName = "SPX", "SPX"
	sum, cf := strategiesContract(strats, []float64{70, 30})
	fund := newStrategiesFund(strats, sum, cf, pricing)
	if !fund.exact {
		t.Fatal("two strategies on one index and one term are valued exactly")
	}
	p := simpleIndexedPolicy()
	got, err := fund.value(p, 0, 100, 0, 90)
	if err != nil {
		t.Fatal(err)
	}
	option := 70*(uc2cCall(1, rf, vol)-uc2cCall(1.08, rf, vol)) + 30*.5*uc2cCall(1, rf, vol)
	rel(t, "cap and participation, one reset", got.reserve, math.Max(90, 100/(1+p.iC)+option), 1e-12)

	// The combined credit on its own, a trigger with it, against a direct
	// integral of the payoff over the normal quantile.
	cp := .08
	trigger := .05
	options := []projection.IndexCreditOption{
		{Years: 1, Spot: 1, RiskFree: rf, Volatility: vol, Participation: 1, Multiplier: 1, Cap: &cp},
		{Years: 1, Spot: 1, RiskFree: rf, Volatility: vol, Participation: .5, Multiplier: 1},
		{Years: 1, Spot: 1, RiskFree: rf, Volatility: vol, Multiplier: 1, Trigger: &trigger},
	}
	weights := []float64{.5, .3, .2}
	payoff := func(x float64) float64 {
		r := x - 1
		return .5*math.Min(math.Max(r, 0), .08) + .3*math.Max(.5*r, 0) + .2*map[bool]float64{true: .05, false: 0}[r >= 0]
	}
	c := &ag35CombinedCredit{options: options, weights: weights}
	for _, k := range []float64{-.01, 0, .01, .02, .04, .07, .1, .15} {
		n, s := 400000, 0.0
		for i := 0; i < n; i++ {
			z := math.Sqrt2 * math.Erfinv(2*(float64(i)+.5)/float64(n)-1)
			x := (1 + rf) * math.Exp(vol*z-vol*vol/2)
			s += math.Max(payoff(x)-k, 0)
		}
		// The midpoint rule's own error is about 1e-8 here.
		if got, want := c.callValue(k)*(1+rf), s/float64(n); math.Abs(got-want) > 1e-7 {
			t.Errorf("combined credit call above %v: %v, want %v", k, got, want)
		}
	}
	// Its integration cells keep the mass and the mean.
	tr, err := newAG35CombinedTransition(c, 32)
	if err != nil {
		t.Fatal(err)
	}
	mean := 0.0
	for _, o := range tr.outcomes {
		mean += o.Credit * o.Probability
	}
	rel(t, "combined cells' mean", mean, tr.mean, 1e-9)
}

// §4.4: two indices: each strategy valued on its own with its share of the
// account, minimum and cash values and policy fee, added: the sum of two
// single-strategy contracts built by hand.
func TestUC2cTwoIndicesEachOnItsOwn(t *testing.T) {
	pricing := &ag35Pricing{riskFree: .04, volatility: .25, gridPoints: 64, integrationPoints: 32}
	terms := assumptions.PolicyContractTerms{MinimumCashValue: assumptions.AVMinimumCashValue{PremiumPct: .9, Rate: .02}}
	a, b := capStrategy(), parStrategy(.6)
	a.IndexName, b.IndexName = "SPX", "NDX"
	strats := []*assumptions.PolicyFIAStrategy{a, b}
	sum, cf := strategiesContract(strats, []float64{60, 40})
	fund := newStrategiesFund(strats, sum, cf, pricing)
	if fund.exact {
		t.Fatal("two indices are valued each strategy on its own")
	}
	p := simpleIndexedPolicy()
	p.band.horizonYears = 3
	p.fee = 1.2
	var err error
	if p.mcv, err = projection.NewMinimumForward(&terms, &projection.ModelPoint{}, 0); err != nil {
		t.Fatal(err)
	}
	got, err := fund.value(p, 0, 100, 92, 92)
	if err != nil {
		t.Fatal(err)
	}
	one := func(s *assumptions.PolicyFIAStrategy, share float64) float64 {
		q := simpleIndexedPolicy()
		q.band.horizonYears, q.fee, q.mcv = 3, 1.2*share, p.mcv
		v, err := q.indexedValue(0, 100*share, 92*share, 92*share, s, projection.IndexTerms{Months: 12}, 0, nil, pricing)
		if err != nil {
			t.Fatal(err)
		}
		return v.reserve
	}
	rel(t, "two indices, added", got.reserve, one(a, .6)+one(b, .4), 1e-13)
}

// Several strategies are no longer refused before projecting.
func TestUC2cRefusals(t *testing.T) {
	capped := capStrategy()
	capped.IndexName = "SPX"
	fia := &assumptions.PolicyFIA{FixedIndexedAnnuity: &assumptions.FixedIndexedAnnuity{}, Strategies: []assumptions.PolicyFIAStrategy{*capped, *fixedStrategy(.02)}}
	mp := &projection.ModelPoint{FIA: projection.FIATerms{Strategies: []string{"CAP", "FIXED"}}}
	held, err := carvmIndexedHeld(mp, fia)
	if err != nil || len(held) != 2 {
		t.Fatalf("several strategies: %v %v", held, err)
	}
}

// §1: the label says which case valued the policy (one strategy: today's
// label), and the run log counts the policies of each case once.
func TestUC2cLabelAndRunLog(t *testing.T) {
	band := &usStatBand{name: "AG35"}
	one := &usStatPolicyBasis{band: band}
	want := "US statutory CARVM (AG33 / AG35 CARVM-UMV, annual valuation / monthly interpolation, not vetted; band AG35)"
	if got := (usStatIndexedCARVM{}).label(one); got != want {
		t.Fatalf("one strategy's label %q, want today's %q", got, want)
	}
	tally := &strategiesTally{}
	each := &usStatPolicyBasis{band: band, strategies: strategiesCase{tally: tally}}
	each.strategies.record(&projection.ModelPoint{PolicyCount: 2}, false)
	if got := (usStatIndexedCARVM{}).label(each); got != "US statutory CARVM (AG33 / AG35 CARVM-UMV, annual valuation / monthly interpolation, not vetted; band AG35; each strategy on its own, added)" {
		t.Fatalf("case 2 label %q", got)
	}
	exact := &usStatPolicyBasis{band: band, strategies: strategiesCase{tally: tally}}
	exact.strategies.record(&projection.ModelPoint{PolicyCount: 1}, true)
	exact.strategies.record(&projection.ModelPoint{PolicyCount: 3}, true)
	lines := tally.lines()
	if len(lines) != 1 || lines[0] != "us_stat: AG 35 contracts holding several strategies (not vetted): 2 model points (4.00 policies) valued together (fixed accounts and strategies on one index and term), 1 model points (2.00 policies) each strategy on its own, added" {
		t.Fatalf("run log %q", lines)
	}
	if tally.reset(); tally.lines() != nil {
		t.Fatal("reset keeps notes")
	}
}

// The combined credit's integration cells and its option values read the
// dividend yield one way (annual effective): at d = 2% the cells' mean is
// the credit's value accumulated at the risk-free rate.
func TestAG35CombinedCreditDividendYield(t *testing.T) {
	cp, rf, vol := .08, .04, .2
	options := []projection.IndexCreditOption{
		{Years: 1, Spot: 1, RiskFree: rf, DividendYield: .02, Volatility: vol, Participation: 1, Multiplier: 1, Cap: &cp},
		{Years: 1, Spot: 1, RiskFree: rf, DividendYield: .02, Volatility: vol, Participation: .5, Multiplier: 1},
	}
	tr, err := newAG35CombinedTransition(&ag35CombinedCredit{options: options, weights: []float64{.6, .4}}, 32)
	if err != nil {
		t.Fatal(err)
	}
	mean := 0.0
	for _, o := range tr.outcomes {
		mean += o.Credit * o.Probability
	}
	rel(t, "combined cells' mean at d = 2%", mean, tr.mean, 1e-9)
}
