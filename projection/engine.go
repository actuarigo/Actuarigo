package projection

import (
	"fmt"
	"math"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/reinsurance"
	"github.com/actuarigo/actuarigo/scenarios"
)

// Config controls the projection.
type Config struct {
	HorizonMonths int
	ValuationDate time.Time // projection starts the next day; required if model points have issue dates
	// Product is the line's product type (one of ProductTypes): it decides
	// how every model point is projected.
	Product string
	// CashFlowTiming is τ, the share of the month gone when every cash flow
	// is paid, in [0, 1]; nil is DefaultCashFlowTiming (0.5).
	CashFlowTiming *float64
}

// DefaultCashFlowTiming spreads every cash flow evenly through the month.
const DefaultCashFlowTiming = 0.5

// checkCashFlowTiming checks τ is in [0, 1].
func checkCashFlowTiming(tau float64) error {
	return yamlx.Unit("cash_flow_timing", tau)
}

// Timing is τ, the share of the month gone when every cash flow is paid.
func (c Config) Timing() float64 {
	if c.CashFlowTiming == nil {
		return DefaultCashFlowTiming
	}
	return *c.CashFlowTiming
}

// ProjectionStart is the first day of projection month 0.
func (c Config) ProjectionStart() time.Time { return c.ValuationDate.AddDate(0, 0, 1) }

// calYearOf returns, for a policy durationMonths into its term at the
// projection start, the calendar year of each policy month, before the
// projection start too: the valuation year without dates.
func (e *Engine) calYearOf(durationMonths int) func(policyMonth int) int {
	return func(m int) int {
		if !e.hasDates {
			return e.valYear
		}
		return e.monthStart(m - durationMonths).Year()
	}
}

// Engine projects model points on one basis and configuration. Values that
// are the same for every policy (calendar dates, discount factors) are
// computed once. An Engine is safe for concurrent use; each goroutine passes
// its own CashFlows buffer to ProjectInto.
type Engine struct {
	basis      *assumptions.Basis
	units      *unitBinding       // optional: the line's reporting unit rules (SetUnitRules)
	reserves   ReserveBasis       // optional
	nonforf    NonforfeitureBasis // optional
	cashValues *CashValueBasis    // optional; overrides the liability basis' cash_values
	// cededByFlows: the reserve basis values the cash flows
	// (pv_cash_flows, ValuesLoans), so the reserve a coinsurance or modco
	// treaty cedes a share of is the PV of the flows it cedes
	// (cededFlowValues), not the share of the gross reserve. Set with the
	// reserve basis, once per engine.
	cededByFlows bool
	// specCV is the cash value basis for each of the liability basis'
	// cash_values, built once.
	specCV map[*assumptions.CashValueSpec]*CashValueBasis
	// specFace is the face pattern for each of the liability basis'
	// death_benefit values, built once.
	specFace map[*assumptions.DeathBenefitSpec]*FacePattern
	// scenario is the interest rate scenario (numbered from 1) the run
	// reads; 0 reads the basis' own (account_value.scenario).
	scenario int
	// earnedPath is the earned rate a crediting rule reads (crediting
	// method earned, earned_rate: portfolio) at each time index
	// (SetEarnedPath), one longer than given: the rate a period starting at
	// the end of the last month reads (AccountFlows.declared). nil until the
	// run gives it.
	earnedPath EarnedPaths
	// treaties are the line's reinsurance treaties (nil: none), and
	// modcoMonthly each modco treaty's monthly rate by projection month (nil
	// for other forms), on the run's scenario.
	treaties     *reinsurance.Treaties
	modcoMonthly [][]float64
	// attrs are the in-force attributes the basis and treaties use, once
	// worked out (Attributes); nil until then.
	attrs *assumptions.Attributes
	// treatyMonths are each treaty's effective and recapture dates as
	// projection months (reinsurance.go).
	treatyMonths []treatyMonths
	// allowFutureIssue lets a model point's issue date fall after the
	// valuation date, on the first day of a projection month (new business).
	allowFutureIssue bool
	cfg              Config
	n                int
	hasDates         bool
	valYear          int
	tau              float64 // when in the month every cash flow is paid
	periodStart      []time.Time
	calStart         time.Time // the projection start, month 0 of the run's calendar (kept by from)
	calYear          []int
	disc             []float64 // v^((t+τ)/12)
	discBOM          []float64 // v^(t/12)
	discEnd          float64   // v^(n/12): the end of the last month (horizon.go)
	expenseIdx       []float64 // expense inflation index for month t (1 in month 0), at inflation
	inflation        float64   // the line's expense inflation: expenses.inflation's first value
	warnings         []string
	// renewal is the FIA and IUL renewals' volatility hook and solved
	// terms (renewal.go); monthOffset the true projection month of this
	// engine's month 0 (from, futureissue.go).
	renewal     *renewalPricing
	monthOffset int
	// rollAt is the month a rolled snapshot asks the steps' state at the
	// start of (ForRoll, rolled.go); 0 without, when no step writes it.
	rollAt int
}

// NewEngine prepares a projection run.
func NewEngine(b *assumptions.Basis, cfg Config) (*Engine, error) {
	n := cfg.HorizonMonths
	if n < 0 {
		n = 0
	}
	if err := checkProductType(cfg.Product); err != nil {
		return nil, err
	}
	tau := cfg.Timing()
	if err := checkCashFlowTiming(tau); err != nil {
		return nil, err
	}
	e := &Engine{basis: b, cfg: cfg, n: n, tau: tau, hasDates: !cfg.ValuationDate.IsZero(), specCV: map[*assumptions.CashValueSpec]*CashValueBasis{}, renewal: newRenewalPricing(),
		specFace: map[*assumptions.DeathBenefitSpec]*FacePattern{}}
	// The deprecated basis-level timings: accepted for one release when
	// they equal the run's.
	for _, old := range []struct {
		key    string
		timing *float64
	}{{"account_value.timing", avTiming(b)}, {"universal_life.timing", ulTiming(b)}} {
		switch {
		case old.timing == nil:
		case *old.timing != tau:
			return nil, fmt.Errorf("%s = %v differs from cash_flow_timing = %v; every product now pays every cash flow at cash_flow_timing (projection.yaml), so remove %s", old.key, *old.timing, tau, old.key)
		default:
			e.warnings = append(e.warnings, fmt.Sprintf("%s is deprecated and will be removed: cash_flow_timing in projection.yaml sets the timing of every cash flow", old.key))
		}
	}
	if b.UniversalLife != nil && b.UniversalLife.DeprecatedSecondaryGuarantee {
		e.warnings = append(e.warnings, "universal_life.secondary_guarantee is deprecated and will be removed: give the guarantee as the one item of universal_life.secondary_guarantees")
	}
	if !e.hasDates && b.HasImprovement() {
		return nil, fmt.Errorf("mortality improvement needs a valuation date")
	}
	for i, spec := range b.CashValues.Values() {
		cvb, err := cashValueBasisFromSpec(spec)
		if err != nil {
			return nil, fmt.Errorf("cash_values rule %d: %w", i+1, err)
		}
		e.specCV[spec] = cvb
	}
	for i, spec := range b.DeathBenefit.Values() {
		p, err := facePatternFromSpec(spec)
		if err != nil {
			return nil, fmt.Errorf("death_benefit rule %d: %w", i+1, err)
		}
		e.specFace[spec] = p
	}
	if e.hasDates { // otherwise there is no improvement and the year is unused
		e.valYear = cfg.ValuationDate.Year()
	}
	e.periodStart = make([]time.Time, n)
	e.calYear = make([]int, n)
	e.disc = make([]float64, n)
	e.discBOM = make([]float64, n)
	e.expenseIdx = make([]float64, n)
	vMonth := math.Pow(1+b.DiscountRate, -1.0/12)
	vTau := math.Pow(1+b.DiscountRate, -tau/12)
	if xs := b.ExpenseInflation.Values(); len(xs) > 0 {
		e.inflation = xs[0]
	}
	expGrowth := math.Pow(1+e.inflation, 1.0/12)
	start := cfg.ProjectionStart()
	if e.hasDates {
		e.calStart = start
	}
	discBOM, idx := 1.0, 1.0
	for t := 0; t < n; t++ {
		e.calYear[t] = e.valYear
		if e.hasDates {
			e.periodStart[t] = AddMonths(start, t)
			e.calYear[t] = e.periodStart[t].Year()
		}
		e.discBOM[t], e.expenseIdx[t] = discBOM, idx
		e.disc[t] = discBOM * vTau // as the account value module discounts
		discBOM *= vMonth
		idx *= expGrowth
	}
	e.discEnd = discBOM
	return e, nil
}

// inflationIndex is the expense inflation index by month of this engine
// for a policy whose expenses.inflation is rate: the engine's own at the
// line's rate (expenseIdx), else written into *buf (grown once), from 1 in
// the run's month 0 as expenseIdx is, so a new issue's index (from) is the
// run's month's.
func (e *Engine) inflationIndex(rate float64, buf *[]float64) []float64 {
	if rate == e.inflation {
		return e.expenseIdx
	}
	n := e.monthOffset + e.n
	if cap(*buf) < n {
		*buf = make([]float64, n)
	}
	idx := (*buf)[:n]
	g, x := math.Pow(1+rate, 1.0/12), 1.0
	for t := range idx {
		idx[t] = x
		x *= g
	}
	return idx[e.monthOffset:]
}

// discEOM is the discount factor at the end of month t, v^((t+1)/12).
func (e *Engine) discEOM(t int) float64 {
	if t+1 < len(e.discBOM) {
		return e.discBOM[t+1]
	}
	return e.discEnd
}

// writeDiscounts writes month t's discount factors at the start and the end
// of the month (the one at τ, Discount, is the product's).
func (e *Engine) writeDiscounts(cf *CashFlows, t int) {
	cf.DiscountBOM[t], cf.DiscountEOM[t] = e.discBOM[t], e.discEOM(t)
}

// avTiming and ulTiming are the deprecated basis-level timings, or nil.
func avTiming(b *assumptions.Basis) *float64 {
	if b.AccountValue == nil {
		return nil
	}
	return b.AccountValue.Timing
}

func ulTiming(b *assumptions.Basis) *float64 {
	if b.UniversalLife == nil {
		return nil
	}
	return b.UniversalLife.Timing
}

// Warnings lists what the run should be told about the basis, such as a
// deprecated key it still accepts.
func (e *Engine) Warnings() []string { return e.warnings }

// CashFlowTiming is τ, the share of the month gone when every cash flow is
// paid.
func (e *Engine) CashFlowTiming() float64 { return e.tau }

// SetAllowFutureIssue lets the run project policies issued after the
// valuation date, each on the first day of a projection month: a new
// business line's (futureissue.go). Off, such an issue date is an error, so
// an in-force file with a future date still fails.
func (e *Engine) SetAllowFutureIssue(on bool) { e.allowFutureIssue = on }

// SetReserveBasis turns on reserves for the run.
func (e *Engine) SetReserveBasis(r ReserveBasis) {
	e.reserves = r
	v, ok := r.(interface{ ValuesLoans() bool })
	e.cededByFlows = ok && v.ValuesLoans()
}

// SetNonforfeitureBasis turns on cash values (and so surrender payments and
// reduced paid-up conversions) for the run.
func (e *Engine) SetNonforfeitureBasis(n NonforfeitureBasis) { e.nonforf = n }

// SetCashValueBasis sets the cash value paid on surrender for every policy,
// in place of the liability basis' cash_values, and so the value held by
// the cash value reserve method. With neither, the engine pays the
// nonforfeiture basis' minimum cash value. Extended term still needs a
// nonforfeiture basis, for its term NSPs. The cash values must be ones a traditional
// contract has: PctOfFace, NonforfeitureMinimum and their combinations.
func (e *Engine) SetCashValueBasis(b CashValueBasis) error {
	if err := b.validateTraditional(); err != nil {
		return fmt.Errorf("cash value basis: %w", err)
	}
	e.cashValues = &b
	return nil
}

// UsesScenarios reports whether the projection reads the interest rate
// scenarios, so that its results depend on which scenario runs: whether the
// basis names a scenario file (account_value.interest_scenarios or
// universal_life.interest_scenarios).
func (e *Engine) UsesScenarios() bool {
	rates, _ := e.interestScenarios()
	return rates != nil
}

// interestScenarios are the interest rate scenarios the line reads and the
// basis' scenario number: its blocks' (Basis.InterestScenarios), else,
// for a treaty's modco rate on a tenor, the projection's, scenario 1 (the
// run picks others with SetScenario).
func (e *Engine) interestScenarios() (*scenarios.InterestRates, int) {
	if rates, n := e.basis.InterestScenarios(); rates != nil {
		return rates, n
	}
	if e.treaties != nil && e.treaties.ReadsScenario() && e.basis.ProjectionInterestRates != nil {
		return e.basis.ProjectionInterestRates, 1
	}
	return nil, 0
}

// ScenarioFile is the layout file of the scenarios the line reads: the
// interest rate scenarios (interestScenarios), else (an FIA) the index
// scenarios; "" for none.
func (e *Engine) ScenarioFile() string {
	if rates, _ := e.interestScenarios(); rates != nil {
		return rates.LayoutFile
	}
	return e.basis.ScenarioFile()
}

// Scenarios is the number of interest rate scenarios the projection can
// run, or 0 when it reads none. An FIA whose strategies read the index
// scenarios counts those (the two files have the same number).
func (e *Engine) Scenarios() int {
	if levels, _ := e.basis.IndexScenarios(); levels != nil && !e.UsesScenarios() {
		return len(levels.Scenarios)
	}
	if !e.UsesScenarios() {
		return 0
	}
	rates, _ := e.interestScenarios()
	return len(rates.Scenarios)
}

// SetScenario picks the interest rate scenario (numbered from 1) the run
// reads, in place of the basis' own (account_value.scenario or
// universal_life.scenario); 0 goes back to the
// basis'. An FIA reads the same number from its index scenarios. Like the
// other setters, call it before Run, not during one. A projection that
// reads no scenario takes any number and is unchanged.
func (e *Engine) SetScenario(n int) error {
	if n < 0 {
		return fmt.Errorf("scenario %d must be 1 or more", n)
	}
	if k := e.Scenarios(); n > 0 && k > 0 && n > k {
		return fmt.Errorf("scenario %d is not in %s (it has %d)", n, e.ScenarioFile(), k)
	}
	e.scenario = n
	return e.setModcoRates()
}

// Scenario is the interest rate scenario the run reads: the one set by
// SetScenario, else the basis' own, else 0 (none).
func (e *Engine) Scenario() int {
	switch {
	case !e.UsesScenarios() && !e.UsesIndexScenarios():
		return 0
	case e.scenario > 0:
		return e.scenario
	}
	if _, n := e.interestScenarios(); n > 0 {
		return n
	}
	_, n := e.basis.IndexScenarios()
	return n
}

// ReadsEarnedRate reports whether a crediting rule reads an earned rate
// (a crediting method earned, or an FIA's or IUL's earned_rate:
// portfolio), so the run needs SetEarnedPath.
func (e *Engine) ReadsEarnedRate() bool { return e.basis.ReadsEarnedRate() }

// SetEarnedPath gives the annual effective earned rate the crediting rules
// read at each time index t (0 = the projection start), net and gross
// (income: gross; nil when the run gives one rate, NIER financials): the
// rate a guarantee period, term or policy year starting at t reads. On an
// asset pool, t = 0 is the pool's book yield at the valuation date and
// t ≥ 1 the pool's earned rate in projection month t, the month before;
// the run solves it (internal/runner/earnedrate.go). The last rate repeats
// once more, for a period starting at the end of the last month. Call it
// before Run, not during one; nil removes it.
func (e *Engine) SetEarnedPath(net, gross []float64) error {
	for _, r := range [][]float64{net, gross} {
		if r != nil && len(r) < e.n {
			return fmt.Errorf("the earned rate for %d months, but the projection has %d", len(r), e.n)
		}
	}
	e.earnedPath = EarnedPaths{Net: extendPath(net), Gross: extendPath(gross)}
	return nil
}

// RunSettings is the scenario (SetScenario's, 0 for the basis' own) and the
// earned path (SetEarnedPath's) the next Run reads: a caller that sets them
// for one projection takes them first and puts them back after
// (RestoreRunSettings).
type RunSettings struct {
	scenario   int
	earnedPath EarnedPaths
}

// RunSettings is the scenario and earned path set on the engine now.
func (e *Engine) RunSettings() RunSettings {
	return RunSettings{scenario: e.scenario, earnedPath: e.earnedPath}
}

// RestoreRunSettings puts back a scenario and earned path taken with
// RunSettings (the modco rates follow the scenario). Like the other
// setters, call it before or after Run, not during one.
func (e *Engine) RestoreRunSettings(s RunSettings) error {
	e.scenario, e.earnedPath = s.scenario, s.earnedPath
	return e.setModcoRates()
}

// extendPath is r with its last rate repeated once more; nil for none.
func extendPath(r []float64) []float64 {
	if len(r) == 0 {
		return nil
	}
	return append(append(make([]float64, 0, len(r)+1), r...), r[len(r)-1])
}

// CashValueBasis returns the cash value basis, or nil.
func (e *Engine) CashValueBasis() *CashValueBasis { return e.cashValues }

// NonforfeitureBasis returns the nonforfeiture basis, or nil.
func (e *Engine) NonforfeitureBasis() NonforfeitureBasis { return e.nonforf }

// ReserveBasis returns the reserve basis, or nil.
func (e *Engine) ReserveBasis() ReserveBasis { return e.reserves }

// PeriodStarts returns the first day of each projection month (zero times
// when no valuation date is set). The slice must not be modified.
func (e *Engine) PeriodStarts() []time.Time { return e.periodStart }

// monthStart is the first day of this engine's month t, also at or past
// the horizon: the run's projection start plus the true month, clamped
// (AddMonths), so an engine seen from a later month (from) keeps the run's
// calendar.
func (e *Engine) monthStart(t int) time.Time { return AddMonths(e.calStart, e.monthOffset+t) }

// Months is the projection length.
func (e *Engine) Months() int { return e.n }

// NewCashFlows returns a buffer sized for this engine, for reuse across policies.
func (e *Engine) NewCashFlows() *CashFlows {
	cf := newCashFlows(e.n)
	if e.treaties != nil {
		cf.Ceded = make([]CededFlows, len(e.treaties.Treaties))
		for i, t := range e.treaties.Treaties {
			cf.Ceded[i] = newCededFlows(t, e.n)
		}
	}
	return &cf
}
