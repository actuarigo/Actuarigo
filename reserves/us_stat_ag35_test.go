package reserves

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

func simpleIndexedPolicy() *carvmPolicy {
	return &carvmPolicy{band: &carvmBand{horizonYears: 1}, q: make([]float64, 120), charges: []float64{.1}, iC: .04, iA: .05}
}
func capStrategy() *assumptions.PolicyFIAStrategy {
	return &assumptions.PolicyFIAStrategy{FIAStrategy: &assumptions.FIAStrategy{Name: "CAP", Method: assumptions.FIACap, TermMonths: 12}, Cap: []float64{.08}, Participation: []float64{1}}
}

// Independent Black-Scholes formula: a one-year capped index credit is a
// call at 1 less a call at 1.08. With zero mortality the valuation rate
// cancels on the option part, but still discounts the guaranteed floor.
func TestAG35UMVCallSpread(t *testing.T) {
	p := simpleIndexedPolicy()
	s := capStrategy()
	pricing := &ag35Pricing{riskFree: .04, volatility: .2, gridPoints: 64, integrationPoints: 32}
	call := func(strike float64) float64 {
		r := math.Log(1.04)
		d1 := (r - math.Log(strike) + .02) / .2
		phi := func(x float64) float64 { return .5 * (1 + math.Erf(x/math.Sqrt2)) }
		return phi(d1) - strike/1.04*phi(d1-.2)
	}
	option := 100 * (call(1) - call(1.08))
	for _, rate := range []float64{.02, .04, .08} {
		p.iC = rate
		got, err := p.indexedValue(0, 100, 0, 90, s, projection.IndexTerms{Months: 12}, 0, nil, pricing)
		if err != nil {
			t.Fatal(err)
		}
		want := math.Max(90, 100/(1+rate)+option)
		rel(t, "UMV floor plus call spread", got.reserve, want, 1e-12)
	}
	// A larger in-progress spot must raise the reserve even though the
	// experience projection has not credited it yet.
	p.iC = .04
	low, _ := p.indexedValue(6, 100, 0, 90, s, projection.IndexTerms{Months: 12}, -.2, nil, pricing)
	high, _ := p.indexedValue(6, 100, 0, 90, s, projection.IndexTerms{Months: 12}, .2, nil, pricing)
	if high.reserve <= low.reserve {
		t.Fatalf("current index state ignored: low %v high %v", low, high)
	}
}

func TestAG35ZeroVolatilityAndMinimum(t *testing.T) {
	p := simpleIndexedPolicy()
	s := capStrategy()
	pricing := &ag35Pricing{riskFree: .04, gridPoints: 64, integrationPoints: 32}
	got, err := p.indexedValue(0, 100, 0, 90, s, projection.IndexTerms{Months: 12}, 0, nil, pricing)
	if err != nil {
		t.Fatal(err)
	}
	rel(t, "zero volatility intrinsic credit", got.reserve, 100, 1e-12)
	// Include policy fees and a nonlinear minimum. No index option can lift
	// the surrender above a dominant minimum, so the option value is zero.
	p.fee = 1
	p.mcv = nil
	minimumTerms := assumptions.PolicyContractTerms{MinimumCashValue: assumptions.AVMinimumCashValue{PremiumPct: 1}}
	p.mcv, err = projection.NewMinimumForward(&minimumTerms, &projection.ModelPoint{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	got, err = p.indexedValue(0, 100, 200, 200, s, projection.IndexTerms{Months: 12}, 0, nil, pricing)
	if err != nil {
		t.Fatal(err)
	}
	rel(t, "dominant minimum", got.reserve, 200, 1e-12)
	pricing.volatility = .2
	a, err := p.indexedValue(0, 100, 98, 90, s, projection.IndexTerms{Months: 12}, 0, nil, pricing)
	if err != nil {
		t.Fatal(err)
	}
	b, err := p.indexedValue(0, 100, 98, 90, s, projection.IndexTerms{Months: 12}, 0, nil, pricing)
	if err != nil {
		t.Fatal(err)
	}
	if a != b {
		t.Fatalf("deterministic pricing is not reproducible: %v %v", a, b)
	}
}

func TestAG35RenewalUsesGuarantee(t *testing.T) {
	s := capStrategy()
	s.Renewal = &assumptions.PolicyRenewal{FIARenewal: &assumptions.FIARenewal{Solve: assumptions.SolveCap}, Guaranteed: .02}
	if x := indexedCredit(s, 1, .5, nil); x != .02 {
		t.Fatalf("future credit %v, want guaranteed .02", x)
	}
	current := .09
	if x := indexedCredit(s, 1, .5, &current); x != .09 {
		t.Fatalf("current credit %v, want declared .09", x)
	}
}

func fiaStatBasis(t *testing.T, pricing string) string {
	t.Helper()
	path := carvmBasisFile(t, "{fixed: 0.0425}", "{fixed: 0.05}", "issue_year", "")
	raw := strings.Replace(readText(t, path), "  fda:", "  fia:", 1)
	raw = strings.Replace(raw, "options: {stream_horizon_years: 30}", "ag35_method: carvm_umv, ag35_pricing: {"+pricing+"}, options: {stream_horizon_years: 3}", 1)
	if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

// ag35ProjectionContract is TestAG35ThroughProjection's assumptions file:
// D1's with a single-premium indexed contract, one capped 24-month
// strategy, charges 9% and 8%, no free share.
func ag35ProjectionContract(t *testing.T) string {
	t.Helper()
	raw := readText(t, d1Assumptions)
	raw = strings.ReplaceAll(raw, "../../tables/", mustAbs(t, "../tables")+"/")
	from := strings.Index(raw, "account_value:")
	raw = raw[:from] + `fixed_indexed_annuity:
  premium_type: single
  strategies:
    - name: CAP
      method: cap
      term_months: 24
      index: {fixed_growth: 0.03}
      cap_by_policy_year: [0.08]
      option_budget_pct_by_policy_year: [0.03]
  contract:
    free_withdrawal: 0
    surrender_charge_by_policy_year: [0.09, 0.08]
    annuitization_purchase: {mortality: ` + mustAbs(t, iam2012) + `, rate: 0.015, current_rates_if_better: true}
`
	return raw
}

func TestAG35ThroughProjection(t *testing.T) {
	basis := fiaStatBasis(t, "risk_free: 0.04, volatility: 0.20, grid_points: 64, integration_points: 32")
	raw := ag35ProjectionContract(t)
	path := filepath.Join(t.TempDir(), "fia.yaml")
	if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	exp, err := assumptions.LoadBasis(path)
	if err != nil {
		t.Fatal(err)
	}
	rb, err := NewStatutory(basis, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := rb.CheckLine(projection.ProductFIA, false); err != nil {
		t.Fatal(err)
	}
	mp := d1MP()
	mp.FIA = projection.FIATerms{Strategies: []string{"CAP"}, Values: []float64{100000}}
	tau := 0.0
	e, err := projection.NewEngine(exp, projection.Config{Product: projection.ProductFIA, HorizonMonths: 25, ValuationDate: mp.IssueDate, CashFlowTiming: &tau})
	if err != nil {
		t.Fatal(err)
	}
	e.SetReserveBasis(rb.ForProduct(projection.ProductFIA))
	result, err := e.Project(mp)
	if err != nil {
		t.Fatal(err)
	}
	if result.Summary.OpeningReserve < 93000 || !strings.Contains(result.Summary.ReserveMethod, "AG35 CARVM-UMV") {
		t.Fatalf("opening %v label %s", result.Summary.OpeningReserve, result.Summary.ReserveMethod)
	}
	for i, x := range result.Flows.Reserves {
		if math.IsNaN(x) || math.IsInf(x, 0) || x <= 0 {
			t.Fatalf("month %d reserve %v", i, x)
		}
		d := result.Flows.CARVM.Duration[i]
		b := projection.CARVMBinding(result.Flows.CARVM.Stream[i])
		if b != projection.CARVMCashValue && b != projection.CARVMExpenseFloor && d != math.Trunc(d) {
			t.Fatalf("non-anniversary election at %v", d)
		}
	}
	if exp.FixedIndexedAnnuity.AnnuitizationPurchase.Mortality == nil {
		t.Fatal("FIA guaranteed purchase table not loaded")
	}
	// UC2e's none reading uses the cash value with no adjustment at each
	// valuation point, including the monthly interpolated reserve floors.
	mva := "    market_value_adjustment: {period_months: 24, reference_rate: 0.09, market_rate: {rate: 0.035}, cap: 0.05}\n"
	if err = os.WriteFile(path, []byte(raw+mva), 0600); err != nil {
		t.Fatal(err)
	}
	withMVA, err := assumptions.LoadBasis(path)
	if err != nil {
		t.Fatal(err)
	}
	mvaEngine, err := projection.NewEngine(withMVA, projection.Config{Product: projection.ProductFIA, HorizonMonths: 25, ValuationDate: mp.IssueDate, CashFlowTiming: &tau})
	if err != nil {
		t.Fatal(err)
	}
	mvaEngine.SetReserveBasis(rb.ForProduct(projection.ProductFIA))
	adjusted, err := mvaEngine.Project(mp)
	if err != nil {
		t.Fatal(err)
	}
	if adjusted.Summary.OpeningCashValue <= result.Summary.OpeningCashValue {
		t.Fatalf("the adjusted projection should pay more at issue: %v versus %v", adjusted.Summary.OpeningCashValue, result.Summary.OpeningCashValue)
	}
	// The streams take the adjustment as zero (none); the reserve at each
	// valuation point is at least the cash value payable there, with that
	// point's own adjustment (VF1i's floor, the deferred annuity's
	// cashFloor). See TestAG35CashFloorPayable.
	ag35FloorPayable(t, "capped at 5%", result, adjusted, 0.09, 0.035, 0.05)
	if !strings.Contains(adjusted.Summary.ReserveMethod, "market value adjustment taken as zero, Plan Type B") {
		t.Fatalf("adjustment reading absent from the method label: %s", adjusted.Summary.ReserveMethod)
	}

	// The same record values correctly at an in-force date inside the 2-year term.
	mp.DurationMonths = 6
	progress := .05
	mp.FIA.ReturnsToDate = []*float64{&progress}
	e, err = projection.NewEngine(exp, projection.Config{Product: projection.ProductFIA, HorizonMonths: 6, ValuationDate: mp.IssueDate.AddDate(0, 6, 0), CashFlowTiming: &tau})
	if err != nil {
		t.Fatal(err)
	}
	e.SetReserveBasis(rb.ForProduct(projection.ProductFIA))
	if _, err = e.Project(mp); err != nil {
		t.Fatal(err)
	}
}

func TestAG35PricingErrors(t *testing.T) {
	for _, pricing := range []string{"risk_free: 0.04", "risk_free: -1, volatility: 0.2", "risk_free: 0.04, volatility: -0.2", "risk_free: 0.04, volatility: 0.2, grid_points: 3", "risk_free: 0.04, volatility: .nan"} {
		if _, err := loadUSStatBasis(fiaStatBasis(t, pricing)); err == nil {
			t.Fatalf("accepted %s", pricing)
		}
	}
	path := fiaStatBasis(t, "risk_free: 0.04, volatility: 0.2")
	raw := strings.Replace(readText(t, path), "ag35_method: carvm_umv", "ag35_method: edim", 1)
	if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadUSStatBasis(path); err == nil || !strings.Contains(err.Error(), "EDIM") {
		t.Fatalf("EDIM: %v", err)
	}
}

// Frozen values come from check/independent_ag35.py's separate Black-Scholes
// and integrated-benefit-stream implementation, including an in-force stub.
func TestAG35IndependentOracle(t *testing.T) {
	var cases []struct {
		K                                  int
		Progress, RF, Vol, IC, IA, Reserve float64
	}
	raw, err := os.ReadFile("../testdata/us_stat/ag35_oracle.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	for _, tc := range cases {
		p := simpleIndexedPolicy()
		p.band.horizonYears = 3
		p.charges = []float64{.1, .07, .04}
		p.iC, p.iA = tc.IC, tc.IA
		for i := range p.q {
			p.q[i] = .02
		}
		pricing := &ag35Pricing{riskFree: tc.RF, volatility: tc.Vol, gridPoints: 64, integrationPoints: 32}
		got, err := p.indexedValue(tc.K, 100, 0, p.cashValue(100, 0, tc.K), capStrategy(), projection.IndexTerms{Months: 12}, tc.Progress, nil, pricing)
		if err != nil {
			t.Fatal(err)
		}
		rel(t, "independent AG35 oracle", got.reserve, tc.Reserve, 1e-12)
	}
}

func TestAG35MinimumAgainstAnalytic(t *testing.T) {
	p := simpleIndexedPolicy()
	pricing := &ag35Pricing{riskFree: .04, volatility: .2, gridPoints: 64, integrationPoints: 32}
	exact, err := p.indexedValue(0, 100, 0, 90, capStrategy(), projection.IndexTerms{Months: 12}, 0, nil, pricing)
	if err != nil {
		t.Fatal(err)
	}
	// Adding a zero minimum must not change the closed-form payoff.
	terms := &assumptions.PolicyContractTerms{MinimumCashValue: assumptions.AVMinimumCashValue{PremiumPct: 1}}
	p.mcv, err = projection.NewMinimumForward(terms, &projection.ModelPoint{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	sampled, err := p.indexedValue(0, 100, 0, 90, capStrategy(), projection.IndexTerms{Months: 12}, 0, nil, pricing)
	if err != nil {
		t.Fatal(err)
	}
	rel(t, "minimum-value calculation against exact call spread", sampled.reserve, exact.reserve, 1e-12)
}

func TestAG35NonlinearMinimumOption(t *testing.T) {
	p := simpleIndexedPolicy()
	terms := &assumptions.PolicyContractTerms{MinimumCashValue: assumptions.AVMinimumCashValue{PremiumPct: 1, Rate: .06}}
	var err error
	p.mcv, err = projection.NewMinimumForward(terms, &projection.ModelPoint{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	pricing := &ag35Pricing{riskFree: .04, volatility: .2, gridPoints: 64, integrationPoints: 32}
	got, err := p.indexedValue(0, 100, 98, 98, capStrategy(), projection.IndexTerms{Months: 12}, 0, nil, pricing)
	if err != nil {
		t.Fatal(err)
	}
	// Floor = 98*1.06 = 103.88; the exact option is 100 times a
	// Black-Scholes call at 1.0388 less a call at 1.08, priced at 4% / 20%.
	// Independent standard-library calculation: 101.56411826211416.
	rel(t, "option exactly hedging the nonlinear surrender floor", got.reserve, 101.56411826211416, 1e-12)
}

func TestAG35DistributionConvergence(t *testing.T) {
	for _, tc := range []struct {
		name          string
		cap, vol, fee float64
	}{{"cap", .08, .2, 60.01}, {"high_volatility", .2, .7, 60.01}, {"depletion", .08, .2, 5000}} {
		t.Run(tc.name, func(t *testing.T) {
			p := minimumIndexedPolicy(t, tc.fee)
			p.iC = .015
			p.iA = .025
			s := capStrategy()
			s.Cap = []float64{tc.cap}
			var values []float64
			for _, resolution := range []struct{ grid, cells int }{{64, 32}, {128, 64}, {512, 128}} {
				v, err := p.indexedValue(5, 100000, 98000, 90000, s, projection.IndexTerms{Months: 12}, .03, nil, &ag35Pricing{riskFree: .04, volatility: tc.vol, gridPoints: resolution.grid, integrationPoints: resolution.cells})
				if err != nil {
					t.Fatal(err)
				}
				values = append(values, v.reserve)
				t.Logf("%d/%d: %.10f (%s at %.0f)", resolution.grid, resolution.cells, v.reserve, v.binding, v.years)
			}
			if math.Abs(values[0]-values[2]) > 5e-5*values[2] {
				t.Fatalf("default resolution has not converged: %v", values)
			}
			if math.Abs(values[1]-values[2]) > math.Abs(values[0]-values[2])+1e-8 {
				t.Fatalf("refinement worsened convergence: %v", values)
			}
		})
	}
}

func TestAG35IndependentBenefitOracle(t *testing.T) {
	var cases []struct {
		Name   string
		Inputs struct {
			AV, MCV, Fee, Progress, RF, Vol, Cap, IC, IA float64
			K                                            int
			MinimumRate                                  float64 `json:"minimum_rate"`
			ChargeNow                                    float64 `json:"charge_now"`
			ChargeEnd                                    float64 `json:"charge_end"`
			ChargeYearTwo                                float64 `json:"charge_year_two"`
			Qx                                           float64
			PurchaseRate                                 *float64 `json:"purchase_rate"`
			Better                                       bool     `json:"current_rates_if_better"`
			Horizon                                      int      `json:"horizon"`
			TermMonths                                   int      `json:"term_months"`
			WithdrawalShare                              float64  `json:"withdrawal_share"`
			IndexedFee                                   float64  `json:"indexed_fee"`
			Measure                                      string
			MonthlyCap                                   float64 `json:"monthly_cap"`
			TwoDepositYears                              bool    `json:"two_deposit_years"`
			Adjustment                                   bool    `json:"adjustment"`
		}
		Reserve float64
		Binding string
	}
	raw, err := os.ReadFile("../testdata/us_stat/ag35_benefit_oracle.json")
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	table, err := assumptions.LoadSelectUltimateCSV("../testdata/us_stat/ag35_oracle_mortality.csv")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range cases {
		t.Run(tc.Name, func(t *testing.T) {
			c := tc.Inputs
			p := simpleIndexedPolicy()
			if c.TwoDepositYears {
				p = cifPolicy(t, []projection.DepositShare{{Year: 2015, Share: .5}, {Year: 2020, Share: .5}}, map[int]BP{2015: 600, 2020: 450})
			}
			p.q = []float64{c.Qx, c.Qx, c.Qx, 1}
			if c.Horizon > 0 {
				p.band.horizonYears = c.Horizon
			}
			p.pwShare = c.WithdrawalShare
			p.iC, p.iA, p.fee = c.IC, c.IA, c.Fee
			p.charges = []float64{c.ChargeNow, c.ChargeEnd, c.ChargeYearTwo}
			terms := assumptions.PolicyContractTerms{MinimumCashValue: assumptions.AVMinimumCashValue{PremiumPct: .875, Rate: c.MinimumRate}}
			p.mcv, err = projection.NewMinimumForward(&terms, &projection.ModelPoint{}, 0)
			if err != nil {
				t.Fatal(err)
			}
			if c.WithdrawalShare > 0 && c.MCV == 0 {
				p.mcv = nil
			}
			if c.PurchaseRate != nil {
				mp := d1MP()
				p.mp = &mp
				p.issueYear = 2026
				p.table = &usStatBand{table: table, carvm: p.band, name: "oracle"}
				p.band.planA = usStatRate{kind: rateFixed, rate: c.IA}
				p.annRate, p.annRatio = map[int]float64{}, map[int]float64{}
				p.purchase = &assumptions.AnnuityPurchaseBasis{Mortality: table, Rate: *c.PurchaseRate, CurrentRatesIfBetter: c.Better}
			}
			s := capStrategy()
			s.Cap = []float64{c.Cap}
			s.IndexMeasure = c.Measure
			if c.MonthlyCap > 0 {
				s.Method = assumptions.FIAMonthlySum
				s.MonthlyCap = []float64{c.MonthlyCap}
				s.Cap = nil
			}
			if c.TermMonths > 0 {
				s.TermMonths = c.TermMonths
			}
			cash := max(c.AV*(1-c.ChargeNow), c.MCV)
			if c.Adjustment {
				mvaCap, reference := .05, .09
				p.band.surrenderBand.mvaStreams = mvaNone
				p.surrender = newMVASurrender(&assumptions.PolicyAccountValue{
					MVA: &assumptions.AVMarketValueAdjustment{PeriodMonths: 24, Cap: &mvaCap, ReferenceRate: &reference},
				}, p.band)
				cash = p.cashValue(c.AV, c.MCV, c.K)
			}
			v, err := p.indexedValue(c.K, c.AV, c.MCV, cash, s, projection.IndexTerms{Months: s.TermMonths}, c.Progress, nil, &ag35Pricing{riskFree: c.RF, volatility: c.Vol, gridPoints: 64, integrationPoints: 32, accountValueFee: c.IndexedFee})
			if err != nil {
				t.Fatal(err)
			}
			rel(t, "independent closed-form benefit reserve", v.reserve, tc.Reserve, 1e-12)
			if v.binding.String() != tc.Binding {
				t.Fatalf("binding %s, want %s", v.binding, tc.Binding)
			}
		})
	}
}

func TestAG35PricingAllocationBudget(t *testing.T) {
	p := minimumIndexedPolicy(t, 60.01)
	allocations := testing.AllocsPerRun(3, func() {
		if _, err := p.indexedValue(5, 100000, 98000, 90000, capStrategy(), projection.IndexTerms{Months: 12}, .03, nil, &ag35Pricing{riskFree: .04, volatility: .2, gridPoints: 64, integrationPoints: 32}); err != nil {
			panic(err)
		}
	})
	if allocations > 32 {
		t.Fatalf("%.0f allocations per valuation; limit 32 (run BenchmarkAG35Minimum)", allocations)
	}
}

func TestAG35DistributionWorkAndMomentBounds(t *testing.T) {
	cap := .08
	tr, err := newAG35Transition(projection.IndexCreditOption{Years: 1, Spot: 1, RiskFree: .04, Volatility: .2, Participation: 1, Multiplier: 1, Cap: &cap}, 32)
	if err != nil {
		t.Fatal(err)
	}
	d := newAG35Distribution(100000, 64, 32)
	want := 100000.0
	for year := 0; year < 30; year++ {
		d.step(&tr, 0, 0)
		want *= 1 + tr.mean
		if len(d.points) > 64 || len(d.work) > 64*34 {
			t.Fatalf("pricing work grew beyond grid bound: %d/%d", len(d.points), len(d.work))
		}
		mass, mean := 0.0, 0.0
		for _, p := range d.points {
			mass += p.probability
			mean += p.probability * p.value
		}
		if math.Abs(mass-1) > 1e-12 || math.Abs(mean-want) > 1e-11*want {
			t.Fatalf("year %d mass %v, mean %v expected %v", year, mass, mean, want)
		}
	}
}

func TestAG35WithdrawalWithMinimumValue(t *testing.T) {
	p := simpleIndexedPolicy()
	p.band.horizonYears = 2
	p.charges = []float64{.3, .3, .3}
	p.iC, p.pwShare = 0, .1
	terms := assumptions.PolicyContractTerms{MinimumCashValue: assumptions.AVMinimumCashValue{PremiumPct: 1, Rate: .06}}
	var err error
	p.mcv, err = projection.NewMinimumForward(&terms, &projection.ModelPoint{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	v, err := p.indexedValue(0, 100, 90, 90, capStrategy(), projection.IndexTerms{Months: 12}, 0, nil, &ag35Pricing{riskFree: .08})
	if err != nil {
		t.Fatal(err)
	}
	// One withdrawal after the first credit. Its floor and option use
	// different discount rates. The year-two minimum binds at surrender.
	withdrawal := .1*100 + .1*8/1.08
	minimum := 90 * 1.06 * .9 * 1.06
	rel(t, "withdrawal then surrender", v.reserve, withdrawal+minimum, 1e-12)
	if v.binding != projection.CARVMWithdrawal || v.years != 2 {
		t.Fatalf("binding %v at %v years", v.binding, v.years)
	}
	t.Logf("pro-rata %.8f, dollar-for-dollar %.8f, unreduced %.8f",
		v.reserve, math.Max(90*1.06*1.06, withdrawal+(90*1.06-.1*108)*1.06),
		withdrawal+90*1.06*1.06)
}

func TestAG35DepletedAccountKeepsMinimum(t *testing.T) {
	p := simpleIndexedPolicy()
	p.band.horizonYears = 2
	p.pwShare = .1
	terms := assumptions.PolicyContractTerms{MinimumCashValue: assumptions.AVMinimumCashValue{PremiumPct: 1, Rate: .06}}
	var err error
	p.mcv, err = projection.NewMinimumForward(&terms, &projection.ModelPoint{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, av := range []float64{0, 100} {
		if av > 0 {
			p.fee = 1200 // the account is exhausted before the first withdrawal
		}
		g, err := p.indexedGrid(0, av, 90, 90, capStrategy(), ag35Term{IndexTerms: projection.IndexTerms{Months: 12}}, 0, nil, &ag35Pricing{riskFree: .08}, nil)
		if err != nil {
			t.Fatal(err)
		}
		rel(t, "depleted account's minimum after the zero withdrawal", g.cvw[2], 90*1.06*1.06, 1e-12)
		if g.w[1] != 0 {
			t.Fatalf("withdrawal from depleted account: %v", g.w[1])
		}
	}
}

func TestAG35AccountValueFee(t *testing.T) {
	p := simpleIndexedPolicy()
	p.band.horizonYears = 2
	p.iC = 0
	fixed := &assumptions.PolicyFIAStrategy{FIAStrategy: &assumptions.FIAStrategy{
		Name: "FIXED", Method: assumptions.FIAFixed, TermMonths: 12, Floor: .06,
	}}
	v, err := p.indexedValue(0, 100, 0, 90, fixed, projection.IndexTerms{Months: 12}, 0, nil, &ag35Pricing{accountValueFee: .024})
	if err != nil {
		t.Fatal(err)
	}
	annualRetention := math.Pow(1-.024/12, 12)
	rel(t, "fixed account after two proportional fees", v.reserve, 100*math.Pow(1.06*annualRetention, 2), 1e-12)
	if v.years != 2 {
		t.Fatalf("binding duration %v, want two years", v.years)
	}
}

func TestAG35AggregateIndexCredits(t *testing.T) {
	p := simpleIndexedPolicy()
	p.band.horizonYears = 2
	p.iC = 0
	p.charges = []float64{.3, .3}
	market := &ag35Pricing{riskFree: .12}
	g := math.Pow(1.12, 1.0/12)
	average := func(months int) float64 {
		sum := 0.0
		for m := 1; m <= months; m++ {
			sum += math.Pow(g, float64(m))
		}
		return sum
	}
	for _, name := range []string{"monthly_average", "monthly_sum"} {
		t.Run(name, func(t *testing.T) {
			s := capStrategy()
			s.Cap = []float64{.2}
			it := ag35Term{IndexTerms: projection.IndexTerms{Months: 12}}
			first, later, progress := 0.0, 0.0, 0.0
			if name == "monthly_average" {
				s.IndexMeasure = assumptions.MeasureMonthlyAverage
				it.average = projection.IndexAverageProgress{Months: 6, Sum: 6.3, Spot: 1.08}
				first = (6.3+1.08*average(6))/12 - 1
				later = average(12)/12 - 1
			} else {
				s.Method, s.MonthlyCap, s.Cap = assumptions.FIAMonthlySum, []float64{.02}, nil
				progress = .03
				first, later = progress+6*min(.02, g-1), 12*min(.02, g-1)
			}
			v, err := p.indexedStreams(6, 100, 0, 70, s, it, progress, nil, market)
			if err != nil {
				t.Fatal(err)
			}
			want := 100 + 100*((1+first)*(1+later)-1)/math.Pow(1.12, 1.5)
			rel(t, "observed term plus later expected credit", v.reserve, want, 1e-12)
			if v.years != 2 {
				t.Fatalf("binding duration %v, want two years", v.years)
			}
		})
	}
}

// ag35FloorPayable checks VF follow-up item 2 on a projection of
// TestAG35ThroughProjection's contract (100,000 single premium, a 24-month
// term, charges 9% and 8%, no free share, no minimum cash value) with a
// market value adjustment over 24 months, ((1 + ref) / (1 + market))^n − 1
// with n the years left, at most cap: each reserve, the opening and every
// month-end's, is the larger of the reserve with the adjustment taken as
// zero (plain, the contract without one: before the fix) and the cash value
// payable, fund × (1 + adjustment − charge), typed here from the contract.
func ag35FloorPayable(t *testing.T, name string, plain, adjusted projection.Result, ref, market, cap float64) (binds int) {
	t.Helper()
	payable := func(av float64, month int) float64 {
		adj := 0.0
		if month < 24 {
			adj = min(math.Pow((1+ref)/(1+market), float64(24-month)/12)-1, cap)
		}
		charge := 0.0
		if y := month / 12; y < 2 { // the policy year starting at the point
			charge = []float64{0.09, 0.08}[y]
		}
		return av * (1 + adj - charge)
	}
	check := func(what string, got, before, cash float64) {
		want := max(before, cash)
		rel(t, name+": "+what, got, want, 1e-9)
		if cash > before*(1+1e-9) {
			binds++
		}
	}
	check("opening reserve", adjusted.Summary.OpeningReserve, plain.Summary.OpeningReserve, payable(100000, 0))
	for m := range adjusted.Flows.Reserves {
		staying := inForceAtEnd(&adjusted.Flows, m)
		if staying <= 0 {
			continue
		}
		check(fmt.Sprintf("month-end %d reserve", m+1), adjusted.Flows.Reserves[m]/staying, plain.Flows.Reserves[m]/inForceAtEnd(&plain.Flows, m), payable(adjusted.Flows.AccountValue[m]/staying, m+1))
	}
	return binds
}

// ag35ProjectWith projects TestAG35ThroughProjection's record at issue on
// its contract plus extra (contract lines), valued on basis, 25 months.
func ag35ProjectWith(t *testing.T, basis, extra string) projection.Result {
	t.Helper()
	path := filepath.Join(t.TempDir(), "fia.yaml")
	if err := os.WriteFile(path, []byte(ag35ProjectionContract(t)+extra), 0600); err != nil {
		t.Fatal(err)
	}
	exp, err := assumptions.LoadBasis(path)
	if err != nil {
		t.Fatal(err)
	}
	rb, err := NewStatutory(basis, false)
	if err != nil {
		t.Fatal(err)
	}
	mp := d1MP()
	mp.FIA = projection.FIATerms{Strategies: []string{"CAP"}, Values: []float64{100000}}
	tau := 0.0
	e, err := projection.NewEngine(exp, projection.Config{Product: projection.ProductFIA, HorizonMonths: 25, ValuationDate: mp.IssueDate, CashFlowTiming: &tau})
	if err != nil {
		t.Fatal(err)
	}
	e.SetReserveBasis(rb.ForProduct(projection.ProductFIA))
	r, err := e.Project(mp)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// VF follow-up item 2: an indexed annuity's reserve is at least the cash
// value payable at each valuation point, that point's own market value
// adjustment included (the deferred annuity's floor), the streams still
// taking the band's reading (none: zero). The adjustment is included in the floor only.
//   - Binds: reference 9%, market 3.5%, cap 5%. At issue the adjustment is
//     (1.09 / 1.035)² − 1 = 10.9%, capped at 5%, so the cash value payable
//     is 100,000 × (1 + 0.05 − 0.09) = 96,000: the opening reserve, before
//     the fix the reserve with the adjustment taken as zero (95,690.51).
//   - Does not bind: market 12%, so the adjustment is negative everywhere
//     and every reserve is the one with the adjustment taken as zero,
//     unchanged.
func TestAG35CashFloorPayable(t *testing.T) {
	basis := fiaStatBasis(t, "risk_free: 0.04, volatility: 0.20, grid_points: 64, integration_points: 32")
	plain := ag35ProjectWith(t, basis, "")
	binding := ag35ProjectWith(t, basis, "    market_value_adjustment: {period_months: 24, reference_rate: 0.09, market_rate: {rate: 0.035}, cap: 0.05}\n")
	rel(t, "binds: opening reserve, the cash value payable", binding.Summary.OpeningReserve, 100000*(1+0.05-0.09), 1e-12)
	if plain.Summary.OpeningReserve >= 96000 {
		t.Errorf("binds: the reserve with the adjustment taken as zero %v is not below the cash value payable", plain.Summary.OpeningReserve)
	}
	if n := ag35FloorPayable(t, "binds", plain, binding, 0.09, 0.035, 0.05); n == 0 {
		t.Errorf("binds: the floor binds nowhere")
	}
	idle := ag35ProjectWith(t, basis, "    market_value_adjustment: {period_months: 24, reference_rate: 0.09, market_rate: {rate: 0.12}, floor: -0.10}\n")
	if n := ag35FloorPayable(t, "does not bind", plain, idle, 0.09, 0.12, math.Inf(1)); n != 0 {
		t.Errorf("does not bind: the floor binds at %d points", n)
	}
	if idle.Summary.OpeningReserve != plain.Summary.OpeningReserve || !slices.Equal(idle.Flows.Reserves, plain.Flows.Reserves) {
		t.Errorf("does not bind: the reserve moved: %v against %v", idle.Summary.OpeningReserve, plain.Summary.OpeningReserve)
	}
}
