package reserves

import (
	"math"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// The four CARVM hooks (UC1c): each swapped for a trivial second
// implementation moves the reserve as that implies, so each is read.

// hookPolicy is Appendix A D1 Part A's policy: no mortality, no purchase
// basis, surrender only, 5% declared for five years then 1%, everything
// valued at 4.25%. Its reserve at issue is 103649.2532 (the surrender at
// five years).
func hookPolicy() *carvmPolicy {
	return &carvmPolicy{band: &carvmBand{horizonYears: 30}, charges: []float64{0.05, 0.04, 0.03, 0.02, 0.01}, guaranteeMonths: 60, floor: 0.01,
		q: make([]float64, 200), iC: 0.0425, iA: 0.0425}
}

func hookValue(t *testing.T, p *carvmPolicy) carvmValue {
	t.Helper()
	v, err := p.value(0, 100000, 0, 0.05)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// higherFund is today's fund 10% higher from the valuation point on.
type higherFund struct{ guaranteedFund }

func (f higherFund) grow(p *carvmPolicy, k int, declared float64, from, to int, a, aw float64) (float64, float64) {
	if from == k {
		a, aw = a*1.1, aw*1.1
	}
	return f.guaranteedFund.grow(p, k, declared, from, to, a, aw)
}

func TestCARVMFundHookIsRead(t *testing.T) {
	base := hookValue(t, hookPolicy())
	rel(t, "D1 A through the default fund", base.reserve, 103649.2532, 1e-8)
	p := hookPolicy()
	p.fund = higherFund{}
	got := hookValue(t, p)
	// Every later fund is 10% higher, so is every surrender stream (no
	// minimum cash value, no fee): the same stream binds, 10% higher.
	rel(t, "reserve on a fund 10% higher", got.reserve, 1.1*base.reserve, 1e-12)
	checkBinding(t, "fund 10% higher", got.binding, got.years, base.binding, base.years)
}

// zeroSurrender pays nothing on surrender.
type zeroSurrender struct{}

func (zeroSurrender) factor(*carvmPolicy, int) float64                      { return 0 }
func (zeroSurrender) cashValue(*carvmPolicy, float64, float64, int) float64 { return 0 }
func (zeroSurrender) surrenderRate(p *carvmPolicy) usStatRate               { return p.band.surrender }

func TestCARVMSurrenderHookIsRead(t *testing.T) {
	p := hookPolicy()
	p.surrender = zeroSurrender{}
	got := hookValue(t, p)
	// No mortality and no annuitization: surrender is the only benefit.
	if got.reserve != 0 || got.binding != projection.CARVMCashValue {
		t.Errorf("reserve with no surrender value: %v (%s), want 0 (cash value)", got.reserve, got.binding)
	}
}

// onePayment is one extra stream: a single payment at the second
// anniversary, valued as the contract's withdrawals.
type onePayment struct{ amount float64 }

func (o onePayment) extra(p *carvmPolicy, g *grid, k int) ([]carvmStream, error) {
	pay := make([]float64, g.n)
	pay[2] = o.amount
	return []carvmStream{{binding: projection.CARVMWithdrawal, t: 2, parts: []carvmStreamPart{{pay: pay}}}}, nil
}

func (onePayment) fundCharge(*carvmPolicy) carvmFundCharge { return nil }

func TestCARVMStreamsHookIsRead(t *testing.T) {
	p := hookPolicy()
	p.streams = onePayment{amount: 200000}
	got := hookValue(t, p)
	// Paid at two years to every survivor (no mortality), at 4.25%.
	rel(t, "one extra payment", got.reserve, 200000/math.Pow(1.0425, 2), 1e-12)
	checkBinding(t, "one extra payment", got.binding, got.years, projection.CARVMWithdrawal, 2)
	// Too small to bind: the reserve is today's.
	p.streams = onePayment{amount: 1000}
	rel(t, "a small extra payment", hookValue(t, p).reserve, 103649.2532, 1e-8)
}

// flatRates values every benefit at one rate.
type flatRates struct {
	issueYearRates
	i float64
}

func (f flatRates) discount(_ *carvmPolicy, g *grid) { g.discountAt(f.i, f.i) }

func TestCARVMRatesHookIsRead(t *testing.T) {
	p := hookPolicy()
	p.rates = flatRates{i: 0.05}
	got := hookValue(t, p)
	// At 5%, the fund's 5% for five years discounts back to the premium
	// and the surrender at five years (no charge) binds; each earlier year
	// has a charge, each later one earns only the 1% floor.
	want := 100000 * math.Pow(math.Pow(1.05, 1.0/12), 60) / math.Pow(1.05, 5)
	rel(t, "reserve at a flat 5%", got.reserve, want, 1e-12)
	checkBinding(t, "flat 5%", got.binding, got.years, projection.CARVMSurrender, 5)
}

// The term option pricing takes no annuity state: a strategy with no
// participation pays its floor, discounted on the market's risk-free rate.
func TestIndexedCreditOptionStandalone(t *testing.T) {
	s := &assumptions.PolicyFIAStrategy{FIAStrategy: &assumptions.FIAStrategy{Name: "PAR", Method: assumptions.FIAParticipation, TermMonths: 12, Floor: 0.01},
		Participation: []float64{0}}
	for _, rf := range []float64{0.04, 0.05} {
		o := indexedCreditOption(s, 1, 1, 1, nil, indexOptionMarket{riskFree: rf, volatility: 0.2})
		rel(t, "floor-only term", o.Value(), 0.01/(1+rf), 1e-12)
	}
}

// flatCharge is a rider charge of 1 per policy a month, through the streams
// hook's fund charge.
type flatCharge struct{ noExtraStreams }

func (flatCharge) fundCharge(*carvmPolicy) carvmFundCharge { return flatCharge{} }

func (flatCharge) charge(*carvmPolicy, int, int, float64, float64) (float64, float64) { return 1, 1 }

func TestCARVMFundChargeIsTaken(t *testing.T) {
	p := hookPolicy()
	p.streams = flatCharge{}
	got := hookValue(t, p)
	// The same as a policy fee of 12 a year, taken a twelfth a month.
	q := hookPolicy()
	q.fee = 12
	want := hookValue(t, q)
	if got != want {
		t.Errorf("reserve with a rider charge of 1 a month: %+v, want the policy fee's %+v", got, want)
	}
	if !(got.reserve < 103649.2532) {
		t.Errorf("a rider charge should lower the reserve: %v", got.reserve)
	}
}

// planBSurrender is today's surrender value valued on another band rate.
type planBSurrender struct {
	chargedSurrender
	rate usStatRate
}

func (s planBSurrender) surrenderRate(*carvmPolicy) usStatRate { return s.rate }

func TestCARVMSurrenderHookNamesTheSurrenderRate(t *testing.T) {
	p := hookPolicy()
	p.band.surrender = usStatRate{kind: rateFixed, rate: 0.0425}
	p.band.planA = usStatRate{kind: rateFixed, rate: 0.03}
	p.table = &usStatBand{name: "test"}
	iC, iA, err := issueYearRates{}.benefitRates(p)
	if err != nil || iC != 0.0425 || iA != 0.03 {
		t.Fatalf("today's rates: %v, %v, %v; want 0.0425, 0.03", iC, iA, err)
	}
	p.surrender = planBSurrender{rate: usStatRate{kind: rateFixed, rate: 0.05}}
	if iC, iA, err = (issueYearRates{}).benefitRates(p); err != nil || iC != 0.05 || iA != 0.03 {
		t.Errorf("rates on the surrender hook's rate: %v, %v, %v; want 0.05, 0.03", iC, iA, err)
	}
}

// floorOnlyRates values an indexed benefit on its floor alone: no option
// value accumulates.
type floorOnlyRates struct{ issueYearRates }

func (floorOnlyRates) updatedValue(_ *carvmPolicy, _ carvmBenefit, floor, _, _, _ float64) float64 {
	return floor
}

func (floorOnlyRates) updatedAnnuitization(_ *carvmPolicy, _ int, rate, ratio, floor, _, t, _ float64) (float64, error) {
	return floor * ratio * math.Pow(1+rate, -t), nil
}

func TestCARVMRatesHookAccumulatesTheIndexedOption(t *testing.T) {
	pricing := &ag35Pricing{riskFree: .04, volatility: .2, gridPoints: 64, integrationPoints: 32}
	value := func(p *carvmPolicy, s *assumptions.PolicyFIAStrategy) float64 {
		t.Helper()
		v, err := p.indexedValue(0, 100, 0, 90, s, projection.IndexTerms{Months: 12}, 0, nil, pricing)
		if err != nil {
			t.Fatal(err)
		}
		return v.reserve
	}
	withOption := value(simpleIndexedPolicy(), capStrategy())
	p := simpleIndexedPolicy()
	p.rates = floorOnlyRates{}
	floorOnly := value(p, capStrategy())
	noParticipation := capStrategy()
	noParticipation.Participation = []float64{0}
	want := value(simpleIndexedPolicy(), noParticipation)
	rel(t, "indexed reserve with no option value accumulated", floorOnly, want, 1e-12)
	if !(withOption > floorOnly) {
		t.Errorf("the option value should raise the reserve: %v with, %v without", withOption, floorOnly)
	}
}

// twoParts is one extra stream of two parts: 150000 at the first
// anniversary valued as a withdrawal, and 100000 at the third valued as a
// life annuity on the Plan A rate of an election three years from issue.
type twoParts struct{ noExtraStreams }

func (twoParts) extra(p *carvmPolicy, g *grid, k int) ([]carvmStream, error) {
	w, life := make([]float64, g.n), make([]float64, g.n)
	w[1], life[3] = 150000, 100000
	return []carvmStream{{binding: projection.CARVMWithdrawal, t: 3, parts: []carvmStreamPart{{pay: w}, {pay: life, planA: true, electionYear: 3}}}}, nil
}

func TestCARVMStreamOfTwoPlanTypes(t *testing.T) {
	p := hookPolicy()
	p.band.planA = usStatRate{kind: rateFixed, rate: 0.03}
	p.table = &usStatBand{name: "test"}
	p.streams = twoParts{}
	got := hookValue(t, p)
	// No mortality: the withdrawal at 4.25% for one year, the life annuity
	// payment at the Plan A 3% for three.
	want := 150000/1.0425 + 100000/(1.03*1.03*1.03)
	rel(t, "a stream of two plan types", got.reserve, want, 1e-12)
	checkBinding(t, "two plan types", got.binding, got.years, projection.CARVMWithdrawal, 3)
}
