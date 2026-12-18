//go:build audit

package reserves

import (
	"math"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

func TestAuditUC03IssueMarketInvariant(t *testing.T) {
	mp := iulPoint(t, "2016-02-01", []string{"CAP1Y", "FIXED"}, []float64{30000, 10000})
	var values [2][2]float64
	for j, vol := range []string{"0.21", "0.40"} {
		a, b := iulFiles(t, iulStrategiesBlock("0.09", "1", "1"), iulPricing(vol))
		_, _, v := iulRun(t, a, b, mp)
		values[j] = [2]float64{v.ag36.gmp, v.ag36.gmf[9]}
	}
	if values[0] != values[1] {
		t.Errorf("identical contract and issue data, current volatility alone changed [issue GMP, year-9 GMF] from %v to %v", values[0], values[1])
	}
}

func TestAuditUC04SameIndexSeparateBalances(t *testing.T) {
	pricing := &ag35Pricing{riskFree: .10, gridPoints: 64, integrationPoints: 32}
	strats := []*assumptions.PolicyFIAStrategy{parStrategy(1), parStrategy(0)}
	strats[0].IndexName, strats[1].IndexName = "SPX", "SPX"
	strats[0].Name, strats[1].Name = "A", "B"
	s, cf := strategiesContract(strats, []float64{50, 50})
	fund := newStrategiesFund(strats, s, cf, pricing)
	if !fund.exact {
		t.Fatal("fixture not using same-index path")
	}
	p := simpleIndexedPolicy()
	p.band.horizonYears = 2
	p.iC = .03
	got, err := fund.value(p, 0, 100, 0, 90)
	if err != nil {
		t.Fatal(err)
	}
	// AG35 separates guaranteed principal and the non-guaranteed excess.
	// Only the participating strategy's balance grows, by 10% each year.
	want := 100/(1.03*1.03) + (50*1.10*1.10-50)/(1.10*1.10)
	if math.Abs(got.reserve-want) > 1e-8 {
		t.Errorf("two-year reserve %.9f, credit each strategy's own balance %.9f", got.reserve, want)
	}
}

func TestAuditUC05ImmediateGLWBElection(t *testing.T) {
	q := glwbQ(60, .004, 1.08)
	g := glwbRider([]assumptions.Step{{At: 0, Value: .05}}, assumptions.GLWBRollUp{}, 0)
	base := 100000.0
	run := func(started bool) float64 {
		p := glwbPolicy(t, g, projection.GLWBTerms{WithdrawalsStarted: started, BenefitBase: &base}, 60, 120, 0, 40, q)
		return glwbValue(t, p, 120, 0).reserve
	}
	deferred, immediate := run(false), run(true)
	if deferred+1e-8 < immediate {
		t.Errorf("eligible unstarted owner gets reserve %.9f, immediate election control %.9f", deferred, immediate)
	}
}

func TestAuditUC07ZeroShareNeedsNoRate(t *testing.T) {
	f, err := projection.ReadFundByDepositYear(strings.NewReader("id,deposit_year,fund_share\nX,2015,1\nX,2027,0\n"), "fund.csv")
	if err != nil {
		t.Fatal(err)
	}
	// Policy dates are 2015/2025. An empty 2027 cohort has no value and
	// must not request a rate when evaluating the actual 2015 deposit.
	shares := f.Of("X")
	p := &carvmPolicy{table: &usStatBand{name: "CIF"}, issueYear: 2015, mp: &projection.ModelPoint{IssueDate: date(t, "2015-01-01"), DurationMonths: 120, AccountValue: projection.AccountValueTerms{FundByDepositYear: shares}},
		guaranteeMonths: 12, futureGuarantee: true, band: &carvmBand{surrender: cifRate(PlanC, map[int]BP{2015: 600}), planA: cifRate(PlanA, map[int]BP{2015: 600})}}
	if _, err := newChangeInFundRates(p); err != nil {
		t.Errorf("zero-fund row requested its own rate: %v", err)
	}
}

func TestAuditUC01LevelISWLPaidUpFloor(t *testing.T) {
	const i = .045
	contract, _, _, _ := iswlLoaded(t, 45)
	mp := iswlPoint(t, 45, 100000, projection.Annual, 20, 3200, 80000, 40000)
	_, pb := iswlCase(t, contract, cso80, "0.045", "vm20_npr", "", mp, i/math.Log1p(i), true)
	f, err := (usStatISWL{}).vm20Fund(&projection.Summary{ModelPoint: mp}, pb, i, i/math.Log1p(i))
	if err != nil {
		t.Fatal(err)
	}
	// Isolate the 3.D.2 mortality floor, with neither alternative binding.
	f.reserve = func(int, float64) float64 { return 0 }
	f.q[0] = .012
	if got, want := f.at(0, 80000, 0), 60.; math.Abs(got-want) > 1e-8 {
		t.Errorf("mortality floor %.9f, on current base and paid-up death benefit %.9f", got, want)
	}
}

func TestAuditUC02LevelISWLContractualDeathBenefit(t *testing.T) {
	contract, _, _, _ := iswlLoaded(t, 45)
	mp := iswlPoint(t, 45, 100000, projection.Annual, 20, 3200, 80000, 0)
	_, pb := iswlCase(t, contract, cso80, "0.045", "crvm", "", mp, 1, true)
	w, err := pb.pricing.ISWL.For(mp.Policy())
	if err != nil {
		t.Fatal(err)
	}
	w.DeathBenefitFundFactor = 2
	g := iswlGuaranteed(w, &mp, 70)
	if got, want := g.benefit(80000, 10), 160000.; got != want {
		t.Errorf("shared ISWL guaranteed death benefit %v, contractual level benefit %v", got, want)
	}
}

// The VM-20 All Other route reads the projected month-end's base fund and
// paid-up face, not the valuation date's split of a total policy value. The
// paid-up face grew from 2,500 at the valuation date to 3,000 at the fifth
// anniversary, the first projected month-end here.
func TestAuditUC09ISWLProjectedPaidUpSplit(t *testing.T) {
	const i = .045
	contract, _, _, _ := iswlLoaded(t, 45)
	mp := iswlPoint(t, 45, 100000, projection.Annual, 20, 3200, 20000, 2500)
	const y = 5
	mp.DurationMonths = 12*y - 1
	v, pb := iswlCase(t, contract, cso80, "0.045", "vm20_npr", "", mp, i/math.Log1p(i), true)
	const base = 20000.
	const inc = 3000.
	av := base + inc*v.cvAt[y]
	cf := &projection.CashFlows{Reserves: make([]float64, 1), InForce: []float64{1, 1}, AccountValue: []float64{av}, AccountValueBOM: []float64{av},
		CashValueEOM: []float64{0}, ISWL: &projection.ISWLFlows{Fund: []float64{base}}, Par: &projection.ParFlows{PUAFace: []float64{inc}, PUAPurchased: []float64{0}}}
	if _, err := (usStatVM20Fund{legacy: usStatISWL{}}).fillReserves(&projection.Summary{ModelPoint: mp}, pb, cf); err != nil {
		t.Fatal(err)
	}
	want := v.at(y, base, inc)
	if got := cf.Reserves[0]; math.Abs(got-want) > 1e-8 {
		t.Errorf("NPR at year %d = %.9f, on same basis using current base fund and paid-up face separately = %.9f", y, got, want)
	}
}

func TestAuditUC06GLWBMinimumDeathBenefit(t *testing.T) {
	q := make([]float64, 20)
	for i := range q {
		q[i] = .1
	}
	g := glwbRider([]assumptions.Step{{At: 0, Value: .05}}, assumptions.GLWBRollUp{}, 0)
	base := 10.0
	p := glwbPolicy(t, g, projection.GLWBTerms{WithdrawalsStarted: true, BenefitBase: &base}, 60, 120, 10, 12, q)
	s := p.streams.(*glwbStreams)
	s.init(p)
	r := s.riderAt(p, 120)
	grid := &grid{n: 2, yrs: []float64{0, 1}, av: []float64{10, 10.1}, db: []float64{40, 40.4}, m: []float64{40, 40.4}, p: []float64{1, .9}}
	stream, err := s.income(p, grid, 120, 0, r, .01)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := stream.db[1], 40.4; math.Abs(got-want) > 1e-8 {
		t.Errorf("first year with positive account and applicable minimum: death benefit %.9f, want %.9f", got, want)
	}
}
