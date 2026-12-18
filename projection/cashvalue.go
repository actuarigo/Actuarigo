package projection

// Cash values: what a surrendering policy is paid, for account value
// contracts and for traditional life (term, whole life, preneed).
//
// A contract can have several cash values, each a CashValue:
//   - SurrenderValue: the account value less a surrender charge,
//     AV × (1 − SC%), with SC% by policy year;
//   - SurrenderChargePer1000: the account value less a surrender charge per
//     1,000 of face, by issue age and policy year (universal life);
//   - GuaranteedMinimum: a guaranteed minimum cash value (GMCV), a share of
//     premiums less withdrawals and fees, accumulated at a guaranteed rate
//     (for example 90% of the initial premium at 3%);
//   - MarketValueAdjusted: the account value with a market value adjustment
//     (MVA), less a surrender charge;
//   - PctOfFace: a share of the face, by policy year;
//   - NonforfeitureMinimum: the minimum cash value from the engine's
//     nonforfeiture basis (for example the SNFL adjusted premium method).
//
// GreatestOf and LeastOf combine them, and can be nested. The cash value
// paid on surrender is CashValueBasis.Paid, usually the greatest of those
// that apply, for example
//
//	GreatestOf{Of: []CashValue{MarketValueAdjusted{...}, GuaranteedMinimum{...}}}
//
// Each cash value is per policy at a set of points, CashValueContext's:
//   - Account value contracts (Engine.ProjectCashValue): one point a
//     month at τ (AccountValueBasis.Timing), when surrenders take the
//     account value, using the account value then (AccountFlows.AVAtTiming);
//     valued again at each month-end (CashValueContext.MonthEnd), what the
//     cash value in force and the cash_value reserve read; and at the
//     valuation date (CashValueContext.Opening).
//     The account value projection does not depend on the cash values:
//     surrenders release the account value from the accounts as before, the
//     company pays the cash value instead, and keeps the difference as
//     surrender charges (negative when a guarantee pays more than the account
//     value). SurrenderValue, SurrenderChargePer1000, GuaranteedMinimum and
//     MarketValueAdjusted need an account value, so they work only here.
//   - Traditional life (Engine.SetCashValueBasis): the valuation date and the
//     end of each projection month, when lapses happen, indexed like a
//     NonforfeitureSchedule (0 = valuation date, t+1 = end of month t). There
//     is no cash value once the (level) cover ends. PctOfFace and
//     NonforfeitureMinimum work here.
//
// Not modeled: free partial withdrawals (partial withdrawals take no
// surrender charge, MVA or GMCV test, and are at most the cash value at the
// start of the month less the loan balance: withdrawalcap.go); and, but on
// an FDA or FIA, contracts that lapse with an exhausted account value, which
// are paid nothing whatever their cash value. An FDA's or FIA's every exit
// (death, annuitization, maturity and an exhausted account value too) pays
// at least its guaranteed minimum cash value (writeMinimumAtExits, fda.go).
// Cash values are gross of policy loans: loans.go settles the balance
// beside them.

import (
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/scenarios"
)

// CashValue is one way of setting a contract's cash value.
type CashValue interface {
	// Name labels the cash value in results; names in a basis are unique.
	Name() string
	Validate() error
	// Values gives the cash value per policy at each of ctx's points.
	// A cash value made of others reads them with ctx.Value.
	Values(ctx *CashValueContext) ([]float64, error)
}

// cashValueGroup is a CashValue made of others.
type cashValueGroup interface {
	Parts() []CashValue
}

// CashValueBasis holds the cash value assumptions for one policy.
type CashValueBasis struct {
	// Paid is the cash value paid on surrender, with every cash value it is
	// made of.
	Paid CashValue
}

// CashValueContract is a contract with what its cash values need. A
// traditional contract sets only the ModelPoint.
type CashValueContract struct {
	AccountValueContract
	// InitialPremium is the premium paid before the projection start, per
	// policy: a GuaranteedMinimum builds its value at the projection start
	// from it, grown from issue, unless StartValues gives that value.
	InitialPremium float64
	// RebuildFromPremiums builds a GuaranteedMinimum's value at the
	// projection start from every premium due since issue (each at τ of its
	// month, with no withdrawals), in place of InitialPremium: for flexible
	// premium contracts.
	RebuildFromPremiums bool
	// StartValues is the value per policy at the projection start of each
	// GuaranteedMinimum, by name, from an in-force record that carries it
	// (needed when there were withdrawals or later premiums).
	StartValues map[string]float64
}

// CashValueContext is what a CashValue sees for one contract: the points it
// is valued at, and the projection it is valued on.
type CashValueContext struct {
	Contract CashValueContract // DurationMonths filled in

	// At each point: the months from issue, the policy year the surrender
	// happens in, and the face per policy.
	PolicyMonths []float64
	PolicyYear   []int
	Face         []float64

	// Flows is the account value projection, with point t at τ in
	// projection month t; nil for a traditional contract. Timing is τ.
	Flows  *AccountValueFlows
	Timing float64
	// Nonforfeiture holds the nonforfeiture basis' values at the points;
	// nil when the engine has none.
	Nonforfeiture *NonforfeitureSchedule
	// Rates and Scenario are the interest rate scenario the projection runs
	// on; Rates is nil when there is none.
	Rates    *scenarios.InterestRates
	Scenario int
	// Opening says the one point is the valuation date, the start of
	// projection month 1, before its premium, withdrawals, charges and
	// interest (openingScratch): a GuaranteedMinimum is its value then.
	Opening bool
	// NoMVA values every market value adjustment at 0: the cash value
	// before the MVA, which separates the MVA from the surrender charges
	// (projectCashValue).
	NoMVA bool
	// MonthEnd says point t is the end of projection month t, the start of
	// policy month DurationMonths + t + 1, after the month's flows and
	// interest: the account values are those of the policies staying then
	// (AccountFlows.AVAtEnd), PolicyMonths, PolicyYear and Face those of the
	// policy month starting then (so a surrender charge is the next month's,
	// when the next surrender is paid), a GuaranteedMinimum is its value
	// grown to the month-end, and an MVA reads the rates at the month-end
	// (the start of month t+1). Timing stays τ (projectCashValue).
	MonthEnd bool
	// AfterPremium says point t is just after the premium due at the start
	// of projection month t (a traditional contract's): a
	// NonforfeitureMinimum is the basis' CashValueAfterPremium; the other
	// kinds ignore it.
	AfterPremium bool

	// glwbPool is the GLWB cell's pool the contract is (glwbpools.go): a
	// GuaranteedMinimum takes the starters' value as they join the
	// withdrawing pool. nil for a contract projected as one.
	glwbPool *glwbPool
	glwb     *GLWB

	values           map[string][]float64
	withdrawalMVA    []float64 // populated only at the withdrawal timing, on the paid cash value
	valueWithdrawals bool
	// pool, when set, holds arrays each cash value's values are written
	// into (newValues), reused from one contract to the next; used counts
	// those taken for this contract.
	pool [][]float64
	used int
	// rates is a working array for an MVA's market rates (rateBuf), kept
	// with the context.
	rates []float64
}

// cashValueError is a cash value's failure, named by the cash value.
type cashValueError struct {
	name string
	err  error
}

func (e *cashValueError) Error() string { return fmt.Sprintf("cash value %s: %v", e.name, e.err) }
func (e *cashValueError) Unwrap() error { return e.err }

// Points is the number of points the cash values are valued at.
func (ctx *CashValueContext) Points() int { return len(ctx.PolicyMonths) }

// Value returns a cash value's values, computing each only once.
func (ctx *CashValueContext) Value(cv CashValue) ([]float64, error) {
	if v, ok := ctx.values[cv.Name()]; ok {
		return v, nil
	}
	v, err := cv.Values(ctx)
	if err != nil {
		// Named once, by the innermost cash value that failed (a GreatestOf
		// reads its parts through Value too).
		var named *cashValueError
		if errors.As(err, &named) {
			return nil, err
		}
		return nil, &cashValueError{name: cv.Name(), err: err}
	}
	if len(v) != ctx.Points() {
		return nil, fmt.Errorf("cash value %s: %d values for %d points", cv.Name(), len(v), ctx.Points())
	}
	if ctx.values == nil {
		ctx.values = map[string][]float64{}
	}
	ctx.values[cv.Name()] = v
	return v, nil
}

// newValues is an array for a cash value's values, one per point: from the
// pool when the context has one, else new.
func (ctx *CashValueContext) newValues() []float64 {
	if ctx.pool == nil {
		return make([]float64, ctx.Points())
	}
	if ctx.used == len(ctx.pool) {
		ctx.pool = append(ctx.pool, make([]float64, ctx.Points()))
	}
	out := ctx.pool[ctx.used]
	ctx.used++
	return out
}

// av is an account's value per policy at point t: at τ, or at the
// month-end with MonthEnd.
func (ctx *CashValueContext) av(a *AccountFlows, t int) float64 {
	if ctx.MonthEnd {
		return a.AVAtEnd[t]
	}
	return a.AVAtTiming[t]
}

// policyMonth is the policy month (0 = the issue month) of point t: the
// month it is in, or with MonthEnd the month that starts at it.
func (ctx *CashValueContext) policyMonth(t int) int {
	if ctx.MonthEnd {
		return ctx.Contract.DurationMonths + t + 1
	}
	return ctx.Contract.DurationMonths + t
}

// rateBuf is an array of n for an MVA's market rates, the context's own,
// reused.
func (ctx *CashValueContext) rateBuf(n int) []float64 {
	if cap(ctx.rates) < n {
		ctx.rates = make([]float64, n)
	}
	return ctx.rates[:n]
}

// needAV is an error for a cash value that needs an account value, on a
// contract that has none.
func (ctx *CashValueContext) needAV() error {
	if ctx.Flows == nil {
		return errors.New("needs an account value, and this contract has none")
	}
	return nil
}

// accounts returns the named accounts' flows, or the policy total when
// names is empty.
func (ctx *CashValueContext) accounts(names []string) ([]*AccountFlows, error) {
	if err := ctx.needAV(); err != nil {
		return nil, err
	}
	if len(names) == 0 {
		return []*AccountFlows{&ctx.Flows.Total}, nil
	}
	out := make([]*AccountFlows, 0, len(names))
	for _, n := range names {
		a, ok := ctx.Flows.Account(n)
		switch {
		case !ok:
			return nil, fmt.Errorf("no account %q", n)
		case a.Kind == ShadowAccount:
			return nil, fmt.Errorf("account %s is a shadow account, which has no cash value", n)
		}
		out = append(out, a)
	}
	return out, nil
}

// perPolicy is x for all policies divided by the policies in force at the
// start of month t.
func (ctx *CashValueContext) perPolicy(x []float64, t int) float64 {
	if n := ctx.Flows.InForce[t]; n > 0 {
		return x[t] / n
	}
	return 0
}

func validateSurrenderCharge(sc []float64, free float64) error {
	errs := []error{yamlx.Unit("free withdrawal", free)}
	for i, x := range sc {
		errs = append(errs, yamlx.Unit(fmt.Sprintf("surrender charge in policy year %d", i+1), x))
	}
	return errors.Join(errs...)
}

func orDefault(label, def string) string {
	if label == "" {
		return def
	}
	return label
}

// SurrenderValue is the account value less a surrender charge:
//
//	AV × (1 − SurrenderCharge[policy year] × (1 − FreeWithdrawal))
type SurrenderValue struct {
	Label string // "" names it "surrender value"
	// SurrenderCharge is the share of the account value charged, by policy
	// year; 0 after the last year.
	SurrenderCharge assumptions.EndingVector
	// FreeWithdrawal is the share of the account value free of the charge;
	// the charge applies to the rest. 0 charges all of it.
	FreeWithdrawal float64
	// Accounts the cash value is of; empty means the policy's account value.
	Accounts []string
}

func (s SurrenderValue) Name() string { return orDefault(s.Label, "surrender value") }
func (s SurrenderValue) Validate() error {
	return validateSurrenderCharge(s.SurrenderCharge, s.FreeWithdrawal)
}

func (s SurrenderValue) Values(ctx *CashValueContext) ([]float64, error) {
	accts, err := ctx.accounts(s.Accounts)
	if err != nil {
		return nil, err
	}
	out := ctx.newValues()
	for t := range out {
		av := 0.0
		for _, a := range accts {
			av += ctx.av(a, t)
		}
		out[t] = av * (1 - s.SurrenderCharge.At(ctx.PolicyYear[t])*(1-s.FreeWithdrawal))
	}
	return out, nil
}

// SurrenderChargePer1000 is the account value less a surrender charge per
// 1,000 of face, never below 0:
//
//	max(0, AV − Table(issue age, policy year) × Face / 1,000)
//
// with no charge after the table's last policy year. Face is a fixed amount
// per policy (for universal life, the face at the valuation date or the
// in-force surrender_charge_face).
type SurrenderChargePer1000 struct {
	Label string // "" names it "surrender charge per 1,000"
	Table *assumptions.SurrenderChargeTable
	Face  float64
	// Monthly grades the rate within a policy year: in policy month m
	// (0 to 11) of year y, rate(y) + (rate(y + 1) − rate(y)) × m / 12, so the
	// annual rate at each anniversary (UL's surrender_charge_grading:
	// monthly). false keeps the year's rate all year.
	Monthly bool
}

func (s SurrenderChargePer1000) Name() string {
	return orDefault(s.Label, "surrender charge per 1,000")
}

func (s SurrenderChargePer1000) Validate() error {
	var errs []error
	if s.Table == nil {
		errs = append(errs, errors.New("give the surrender charge per 1,000 table"))
	}
	errs = append(errs, yamlx.NonNegative("face", s.Face))
	return errors.Join(errs...)
}

func (s SurrenderChargePer1000) Values(ctx *CashValueContext) ([]float64, error) {
	if err := ctx.needAV(); err != nil {
		return nil, err
	}
	age := ctx.Contract.IssueAge
	if _, ok := s.Table.Per1000(age, 1); !ok {
		return nil, fmt.Errorf("%s has no row for issue age %d (it has %d to %d)", s.Table.Name, age, s.Table.MinIssueAge, s.Table.MaxIssueAge())
	}
	out := ctx.newValues()
	for t := range out {
		out[t] = math.Max(ctx.av(&ctx.Flows.Total, t)-s.charge(age, ctx.policyMonth(t)), 0)
	}
	return out, nil
}

// charge is the surrender charge per policy in policy month dur (0 = the
// issue month) for an issue age: the policy year's rate per 1,000 (graded
// to the next year's with Monthly) × Face / 1,000.
func (s SurrenderChargePer1000) charge(issueAge, dur int) float64 {
	rate, _ := s.Table.Per1000(issueAge, dur/12+1)
	if m := dur % 12; s.Monthly && m > 0 {
		next, _ := s.Table.Per1000(issueAge, dur/12+2)
		rate += (next - rate) * float64(m) / 12
	}
	return rate * s.Face / 1000
}

// WithdrawalReduction is how a partial withdrawal reduces a guaranteed
// minimum cash value.
type WithdrawalReduction string

const (
	// DollarForDollar takes off the amount withdrawn (the default).
	DollarForDollar WithdrawalReduction = "dollar"
	// ProportionalReduction takes off the share of the account value
	// withdrawn.
	ProportionalReduction WithdrawalReduction = "proportional"
	// NoReduction leaves it as it is.
	NoReduction WithdrawalReduction = "none"
)

// withdrawalReductions are the WithdrawalReduction values, for messages.
var withdrawalReductions = []string{string(DollarForDollar), string(ProportionalReduction), string(NoReduction)}

// GuaranteedMinimum is a guaranteed minimum cash value (GMCV): a share of
// premiums, less withdrawals and a fee, accumulated at a guaranteed rate.
// Each month, per policy, with g its value at the start of the month and
// r the annual Rate:
//
//	g(τ)   = g × (1 + r)^(τ/12) + PremiumPct × premium − withdrawal − AnnualFee / 12
//	g(end) = g(τ) × (1 + r)^((1 − τ)/12)
//
// and it is never below 0: the value at τ, or g(end) at the month-end
// (CashValueContext.MonthEnd). The value at the projection start is
// CashValueContract.StartValues[name], or else PremiumPct × InitialPremium
// (or every premium since issue, with RebuildFromPremiums)
// accumulated the same way from issue, with no withdrawals or other
// premiums.
//
// Model 805 (NAIC Standard Nonforfeiture Law for Individual Deferred
// Annuities, current text: 87.5% of gross considerations, accumulated at the
// 5-year CMT less 1.25%, at most 3% and at least a floor of 0.15% since the
// 9 December 2020 amendment, as enacted state by state, else 1%; less
// withdrawals, a contract charge of up to $50 a year, premium taxes and
// indebtedness) is read through the options below, each optional, their
// zero values the formula above (assumptions/model805.go, the reading
// choices in reserves/us_model805.go):
//   - Model805: the rate from the CMT and the floor (reserves.Model805Rate,
//     resolved by the runner) at the issue date's year, in place of Rate,
//     redetermined every RedeterminedEvery policy years and the
//     minimum carried forward at the new rate. Its indexed extra reduction's
//     condition (no more than the market value of the index benefit) is the
//     user's: it is not checked, as there is no option value until AG35
//     (deferred).
//   - FeeTiming: start_of_year takes AnnualFee at τ of each policy year's
//     first month and end_of_year at the end of its last month, in place of
//     AnnualFee / 12 each month; the minimum still grows monthly at
//     (1 + r)^(1/12), which is (1 + r) over a year, so the annual figures of
//     Model 805 come out exactly.
//   - PremiumTaxPct: premium tax paid, that share of each premium, comes off
//     with it and is accumulated.
//   - Indebtedness: FDA and FIA have no policy loans, so there is none.
type GuaranteedMinimum struct {
	Label       string  // "" names it "gmcv"
	PremiumPct  float64 // share of each premium, such as 0.90 (0.875 for the NAIC standard nonforfeiture law)
	Rate        float64 // annual effective, such as 0.03
	AnnualFee   float64 // per policy per year, taken monthly (FeeTiming)
	Withdrawals WithdrawalReduction

	Model805          *assumptions.Model805Rate // nil: Rate
	RedeterminedEvery int                       // years: Model805's redetermination period, with its Redetermination
	FeeTiming         assumptions.MinimumFeeTiming
	PremiumTaxPct     float64
}

func (g GuaranteedMinimum) Name() string { return orDefault(g.Label, "gmcv") }

func (g GuaranteedMinimum) Validate() error {
	errs := []error{
		yamlx.Unit("premium share", g.PremiumPct),
		yamlx.AboveMinusOne("rate", g.Rate),
		yamlx.NonNegative("annual fee", g.AnnualFee),
		yamlx.Unit("premium tax", g.PremiumTaxPct),
	}
	switch g.FeeTiming {
	case "", assumptions.FeeMonthly, assumptions.FeeStartOfYear, assumptions.FeeEndOfYear:
	default:
		errs = append(errs, yamlx.ChoiceError("fee timing", string(g.FeeTiming), string(assumptions.FeeMonthly), string(assumptions.FeeStartOfYear), string(assumptions.FeeEndOfYear)))
	}
	switch g.Withdrawals {
	case "", DollarForDollar, ProportionalReduction, NoReduction:
	default:
		errs = append(errs, yamlx.ChoiceError("withdrawal reduction", string(g.Withdrawals), withdrawalReductions...))
	}
	return errors.Join(errs...)
}

func (g GuaranteedMinimum) Values(ctx *CashValueContext) ([]float64, error) {
	if err := ctx.needAV(); err != nil {
		return nil, err
	}
	c := &ctx.Contract
	var s gmcvStep
	if err := g.initStep(&s, ctx.Timing, &c.ModelPoint); err != nil {
		return nil, err
	}
	v, err := g.startValue(&s, c)
	if err != nil {
		return nil, err
	}
	out := ctx.newValues()
	if ctx.Opening { // its value at the projection start, before the month's flows and fee
		for t := range out {
			out[t] = v
		}
		return out, nil
	}
	f, name := ctx.Flows, g.Name()
	for t := range out {
		v = ctx.glwbPool.minimum(name, t, v) // a GLWB cell's pool: the starters' minimum joins the withdrawing pool's
		pm := c.DurationMonths + t
		pre := s.open(v, ctx.perPolicy(f.Total.Premiums, t), pm)
		w := ctx.perPolicy(f.Total.PartialWithdrawals, t)
		switch g.Withdrawals {
		case "", DollarForDollar:
			pre -= w
		case ProportionalReduction:
			if av := f.Total.AVAtTiming[t] + w; av > 0 {
				pre -= pre * w / av
			}
		}
		out[t], v = s.close(pre, pm)
		if ctx.MonthEnd {
			out[t] = v
		}
	}
	return out, nil
}

// startValue is g's value per policy at the projection start of contract
// c, stepped by s: c's StartValues, or else rebuilt from issue.
func (g *GuaranteedMinimum) startValue(s *gmcvStep, c *CashValueContract) (float64, error) {
	if v, ok := c.StartValues[g.Name()]; ok {
		return v, nil
	}
	if c.RebuildFromPremiums && c.PaidMonths > 0 && c.premiumsOnAV() {
		return 0, fmt.Errorf("%s: premiums before the projection start are a %% of an account value that is not known, so the %s cannot be rebuilt; give its value at the projection start", c.ID, g.Name())
	}
	v := g.PremiumPct*c.InitialPremium - g.PremiumTaxPct*c.InitialPremium // premium tax paid comes off with the premium
	for m := 0; m < c.DurationMonths; m++ {
		prem := 0.0
		if c.RebuildFromPremiums {
			prem = c.PremiumAt(m, 0)
		}
		_, v = s.close(s.open(v, prem, m), m)
	}
	// The premium of the policy month in progress, paid before the
	// start: in the value at the start, the month's growth and fee
	// to come in the projection.
	for m := c.DurationMonths; m < c.PaidMonths && c.RebuildFromPremiums; m++ {
		v += g.PremiumPct*c.PremiumAt(m, 0) - g.PremiumTaxPct*c.PremiumAt(m, 0)
	}
	return v, nil
}

// gmcvStep steps a GuaranteedMinimum one policy month at a time: open is
// its value at τ before withdrawals and the fee, close takes the fee and
// grows it to the month-end. The fee timing is chosen once per policy
// (initStep), as the fee at τ and at the month-end of each month of the
// policy year.
type gmcvStep struct {
	pct, tax          float64
	feeAtTau          [12]float64 // by policy month % 12
	feeAtEnd          [12]float64
	growTo, growAfter float64
	tau               float64
	// redetermination: the Model 805 rate, the issue date and the
	// redetermination period whose rate is set; nil m when none.
	m      *assumptions.Model805Rate
	issue  time.Time
	every  int // years
	period int
}

// initStep sets s up for g on contract mp at timing tau: the rate (the
// Model 805 rate at the issue date, when set) and the fee by month.
func (g *GuaranteedMinimum) initStep(s *gmcvStep, tau float64, mp *ModelPoint) error {
	*s = gmcvStep{pct: g.PremiumPct, tax: g.PremiumTaxPct, tau: tau}
	switch g.FeeTiming {
	case assumptions.FeeStartOfYear:
		s.feeAtTau[0] = g.AnnualFee
	case assumptions.FeeEndOfYear:
		s.feeAtEnd[11] = g.AnnualFee
	default: // monthly
		for i := range s.feeAtTau {
			s.feeAtTau[i] = g.AnnualFee / 12
		}
	}
	rate := g.Rate
	if m := g.Model805; m != nil {
		if mp.IssueDate.IsZero() {
			return errors.New("the Model 805 rate is read at the issue date, and the record has none")
		}
		var err error
		if rate, err = m.RateAt(mp.IssueDate); err != nil {
			return err
		}
		if m.Redetermination != nil && g.RedeterminedEvery >= 1 { // a period of 0: none (the loader allows only 1 and up)
			s.m, s.issue, s.every = m, mp.IssueDate, g.RedeterminedEvery
		}
	}
	s.setRate(rate)
	return nil
}

func (s *gmcvStep) setRate(r float64) {
	s.growTo, s.growAfter = math.Pow(1+r, s.tau/12), math.Pow(1+r, (1-s.tau)/12)
}

// redetermine sets the rate of policy month pm's redetermination period
// when it changes: the series' rate at its start, or else the rate held.
func (s *gmcvStep) redetermine(pm int) {
	k := pm / 12 / s.every
	if k == s.period {
		return
	}
	for j := s.period + 1; j <= k; j++ { // each period passed, in order: a missing year holds the rate before it
		if r, ok := s.m.RedeterminedAt(s.issue.AddDate(j*s.every, 0, 0)); ok {
			s.setRate(r)
		}
	}
	s.period = k
}

// open is the value at τ of policy month pm (0 = the issue month) from v at
// its start, with the month's premium prem per policy: before withdrawals
// and the fee, less the premium tax on prem.
func (s *gmcvStep) open(v, prem float64, pm int) float64 {
	if s.m != nil {
		s.redetermine(pm)
	}
	return v*s.growTo + s.pct*prem - s.tax*prem
}

// close takes the fee from pre, the value at τ of policy month pm after
// withdrawals, never below 0, and grows it to the month-end: the values at
// τ and at the month-end. A yearly fee comes off at τ of a policy year's
// first month (start_of_year) or at the end of its last (end_of_year).
func (s *gmcvStep) close(pre float64, pm int) (atTau, end float64) {
	i := pm % 12
	atTau = math.Max(pre-s.feeAtTau[i], 0)
	return atTau, math.Max(atTau*s.growAfter-s.feeAtEnd[i], 0)
}

// MarketValueAdjusted is the account value with a market value adjustment,
// less a surrender charge. Composition chooses how the two combine with the
// free withdrawal (free); with AV the value of every account and AVa that of
// Accounts:
//
//	MVAOnValue:      CV = (AV + AVa × MVA) × (1 − SC% × (1 − free))
//	MVAOnChargeable: CV = free × AV + (1 − free) × (AV + AVa × MVA − SC% × AV)
//	MVA = ((1 + I) / (1 + J))^N − 1   (MVAStandard)
//	MVA = (I − J) × N                 (MVALinear)
//
// held between Floor and Cap when set, and then, with
// LimitToSurrenderCharge, between −SC% and +SC% (so it ends when the
// surrender charge does); the cash value is never below 0. I is the
// crediting rate of the guarantee period in progress, the rate declared at
// its start (the account Credited's crediting: a record's credited_rate for
// the period in progress at the valuation date), J the market rate today
// (Market, with its spread: read at the start of the month; at a month-end,
// CashValueContext.MonthEnd, the next month's) and N the years left in the
// MVA period at τ (or the month-end). The MVA period runs PeriodMonths from
// issue, and the MVA is 0 after it; with Renews, a new period starts every
// PeriodMonths. It is the crediting's guarantee period (the loaders refuse
// another), so I is the rate that holds for the whole MVA period.
type MarketValueAdjusted struct {
	Label string // "" names it "mva"
	// SurrenderCharge is the share charged, by policy year; 0 after the
	// last year. Empty means none.
	SurrenderCharge assumptions.EndingVector
	// FreeWithdrawal is the share of the value free of the charge (and,
	// with MVAOnChargeable, of the MVA).
	FreeWithdrawal float64
	// Composition is how the MVA, the surrender charge and the free
	// withdrawal combine; set by the product.
	Composition MVAComposition
	// Accounts the MVA applies to; empty means every account.
	Accounts     []string
	PeriodMonths int
	Renews       bool
	// Credited is the account whose declared rate is I (an account
	// credited at a CreditingRate).
	Credited string
	// ReferenceRate replaces the declared crediting rate on an indexed contract.
	ReferenceRate         *float64
	PartialFreeWithdrawal float64 // annual free share of opening AV on partial withdrawals
	// Market is J: usually a scenario tenor matching the guarantee period,
	// with any spread in its Spread.
	Market     scenarios.RateSource
	Floor, Cap *float64 // on the MVA; nil means none
	// Formula is the MVA's formula, standard (compound) or linear.
	Formula MVAFormula
	// LimitToSurrenderCharge holds the MVA within the policy year's
	// surrender charge, up and down.
	LimitToSurrenderCharge bool
}

// MVAFormula is a MarketValueAdjusted's formula.
type MVAFormula int

const (
	// MVAStandard: ((1 + I) / (1 + J))^N − 1, compounding over the years
	// left.
	MVAStandard MVAFormula = iota
	// MVALinear: (I − J) × N, the rate difference times the years left.
	MVALinear
)

// MVAComposition is how a MarketValueAdjusted combines the MVA, the
// surrender charge and the free withdrawal.
type MVAComposition int

const (
	// MVAOnValue (the ISWL's): the MVA adjusts the whole value, as Japanese
	// contracts adjust the fund, and the surrender charge is then taken on
	// the share above the free withdrawal.
	MVAOnValue MVAComposition = iota
	// MVAOnChargeable (the FDA's and FIA's): the free amount is paid with
	// no charge or adjustment, and the amount above it takes the MVA and
	// the surrender charge together, additively (the ordering of the
	// Interstate Compact's standards and of published US contracts).
	MVAOnChargeable
)

func (m MarketValueAdjusted) Name() string { return orDefault(m.Label, "mva") }

func (m MarketValueAdjusted) Validate() error {
	errs := []error{validateSurrenderCharge(m.SurrenderCharge, m.FreeWithdrawal)}
	if err := m.Market.Validate(); err != nil {
		errs = append(errs, fmt.Errorf("market rate: %w", err))
	}
	if m.ReferenceRate == nil && m.Credited == "" {
		errs = append(errs, errors.New("name the account whose declared rate the MVA compares (Credited)"))
	}
	errs = append(errs, yamlx.AtLeastInt("MVA period months", m.PeriodMonths, 1))
	if m.Formula != MVAStandard && m.Formula != MVALinear {
		errs = append(errs, fmt.Errorf("MVA formula %d is not standard or linear", m.Formula))
	}
	if m.Floor != nil {
		errs = append(errs, yamlx.AboveMinusOne("MVA floor", *m.Floor))
	}
	if m.Floor != nil && m.Cap != nil && *m.Floor > *m.Cap {
		errs = append(errs, fmt.Errorf("MVA floor %v is above the cap %v", *m.Floor, *m.Cap))
	}
	return errors.Join(errs...)
}

func (m MarketValueAdjusted) Values(ctx *CashValueContext) ([]float64, error) {
	adjusted, err := ctx.accounts(m.Accounts)
	if err != nil {
		return nil, err
	}
	// At the month-ends, point t reads the rates at the start of month t+1.
	next := 0
	if ctx.MonthEnd {
		next = 1
	}
	market := ctx.rateBuf(ctx.Points() + next)
	if err := m.Market.PathInto(market, ctx.Rates, ctx.Scenario); err != nil {
		return nil, fmt.Errorf("market rate: %w", err)
	}
	var declared []float64
	if m.ReferenceRate == nil {
		credited, ok := ctx.Flows.Account(m.Credited)
		if !ok || len(credited.declared) < ctx.Points()+next {
			return nil, fmt.Errorf("account %q has no declared crediting rate to compare with the market rate", m.Credited)
		}
		declared = credited.declared
	}
	f := ctx.Flows
	out := ctx.newValues()
	for t := range out {
		dur := ctx.policyMonth(t)
		end := m.PeriodMonths // policy month the MVA period in progress ends
		if m.Renews {
			end = (dur/m.PeriodMonths + 1) * m.PeriodMonths
		}
		sc := m.SurrenderCharge.At(ctx.PolicyYear[t])
		mva := 0.0
		if n := (float64(end) - ctx.PolicyMonths[t]) / 12; n > 0 && !ctx.NoMVA {
			j := market[t+next]
			if j <= -1 || math.IsNaN(j) || math.IsInf(j, 0) { // yamlx.AboveMinusOne's test, before building its key: this runs every month
				return nil, yamlx.AboveMinusOne(fmt.Sprintf("market rate in projection month %d", t+next+1), j)
			}
			var i float64
			if m.ReferenceRate != nil {
				i = *m.ReferenceRate
			} else {
				i = declared[t+next]
			}
			mva = m.adjustment(i, j, n, sc)
			if m.ReferenceRate != nil && ctx.valueWithdrawals && f.Total.PartialWithdrawals[t] > 0 && mva != 0 {
				if ctx.withdrawalMVA == nil {
					ctx.withdrawalMVA = make([]float64, ctx.Points())
				}
				withdrawal := f.Total.PartialWithdrawals[t]
				if ctx.glwb != nil {
					withdrawal = ctx.glwb.scheduledAccountWithdrawal(t, withdrawal)
				}
				chargeable := max(0, withdrawal-f.Total.AVStart[t]*m.PartialFreeWithdrawal/12)
				ctx.withdrawalMVA[t] = max(-withdrawal, chargeable*mva)
			}
		}
		adj := 0.0 // with no Accounts, adjusted is the total
		for _, a := range adjusted {
			adj += ctx.av(a, t)
		}
		out[t] = m.compose(ctx.av(&f.Total, t), adj, mva, sc)
	}
	return out, nil
}

// adjustment is the MVA with crediting rate i (the guarantee period's),
// market rate j and n years left in the MVA period, under a surrender
// charge sc: by the formula, then held between the floor and the cap, then
// (LimitToSurrenderCharge) within ±sc.
func (m MarketValueAdjusted) adjustment(i, j, n, sc float64) float64 {
	var mva float64
	if m.Formula == MVALinear {
		mva = (i - j) * n
	} else {
		mva = math.Pow((1+i)/(1+j), n) - 1
	}
	if m.Floor != nil {
		mva = math.Max(mva, *m.Floor)
	}
	if m.Cap != nil {
		mva = math.Min(mva, *m.Cap)
	}
	if m.LimitToSurrenderCharge {
		mva = math.Max(-sc, math.Min(mva, sc))
	}
	return mva
}

// compose is the cash value from the value of every account (total), that
// of the adjusted accounts (adjusted), the MVA and the surrender charge sc;
// never below 0 (a large negative MVA with no floor).
func (m MarketValueAdjusted) compose(total, adjusted, mva, sc float64) float64 {
	if m.Composition == MVAOnChargeable {
		// free × AV + (1 − free) × (AV + AVa × MVA − SC × AV), written so
		// that an MVA of 0 is the surrender value exactly
		return math.Max(0, total*(1-sc*(1-m.FreeWithdrawal))+(1-m.FreeWithdrawal)*adjusted*mva)
	}
	return math.Max(0, (total+adjusted*mva)*(1-sc*(1-m.FreeWithdrawal)))
}

// PctOfFace is a share of the face from a schedule by policy year (the last
// repeats). By default ByPolicyYear[k−1] holds for all of policy year k. With
// Interpolate, ByPolicyYear[k−1] is the share at the end of policy year k,
// with 0 at issue, and the share at each point is linear between year-ends;
// this is the usual form of a traditional cash value table.
type PctOfFace struct {
	Label        string // "" names it "pct of face"
	ByPolicyYear assumptions.RepeatingVector
	Interpolate  bool
}

func (p PctOfFace) Name() string { return orDefault(p.Label, "pct of face") }

func (p PctOfFace) Validate() error {
	var errs []error
	if len(p.ByPolicyYear) == 0 {
		errs = append(errs, errors.New("give the share of face by policy year"))
	}
	for i, x := range p.ByPolicyYear {
		errs = append(errs, yamlx.NonNegative(fmt.Sprintf("share of face in policy year %d", i+1), x))
	}
	return errors.Join(errs...)
}

func (p PctOfFace) Values(ctx *CashValueContext) ([]float64, error) {
	out := ctx.newValues()
	for i := range out {
		share := p.ByPolicyYear.At(ctx.PolicyYear[i])
		if p.Interpolate {
			s := ctx.PolicyMonths[i]
			y := int(s / 12) // policy years completed
			lo := 0.0
			if y > 0 {
				lo = p.ByPolicyYear.At(y)
			}
			hi := p.ByPolicyYear.At(y + 1)
			share = lo + (s/12-float64(y))*(hi-lo)
		}
		out[i] = ctx.Face[i] * share
	}
	return out, nil
}

// NonforfeitureMinimum is the minimum cash value from the engine's
// nonforfeiture basis (NonforfeitureSchedule.CashValue), for a traditional
// contract.
type NonforfeitureMinimum struct {
	Label string // "" names it "nonforfeiture minimum"
}

func (n NonforfeitureMinimum) Name() string  { return orDefault(n.Label, "nonforfeiture minimum") }
func (NonforfeitureMinimum) Validate() error { return nil }

func (n NonforfeitureMinimum) Values(ctx *CashValueContext) ([]float64, error) {
	if ctx.Nonforfeiture == nil {
		return nil, errors.New("needs a nonforfeiture basis, and the engine has none")
	}
	if ctx.AfterPremium && ctx.Nonforfeiture.CashValueAfterPremium != nil {
		return ctx.Nonforfeiture.CashValueAfterPremium, nil
	}
	return ctx.Nonforfeiture.CashValue, nil
}

// GreatestOf is the greatest of its cash values each month.
type GreatestOf struct {
	Label string // "" names it "greatest of"
	Of    []CashValue
}

func (g GreatestOf) Name() string       { return orDefault(g.Label, "greatest of") }
func (g GreatestOf) Parts() []CashValue { return g.Of }
func (g GreatestOf) Validate() error    { return validateParts(g.Of) }
func (g GreatestOf) Values(ctx *CashValueContext) ([]float64, error) {
	return combine(ctx, g.Of, math.Max)
}

// LeastOf is the least of its cash values each month.
type LeastOf struct {
	Label string // "" names it "least of"
	Of    []CashValue
}

func (l LeastOf) Name() string       { return orDefault(l.Label, "least of") }
func (l LeastOf) Parts() []CashValue { return l.Of }
func (l LeastOf) Validate() error    { return validateParts(l.Of) }
func (l LeastOf) Values(ctx *CashValueContext) ([]float64, error) {
	return combine(ctx, l.Of, math.Min)
}

func validateParts(parts []CashValue) error {
	if len(parts) == 0 {
		return errors.New("give at least one cash value to combine")
	}
	return nil
}

func combine(ctx *CashValueContext, parts []CashValue, pick func(a, b float64) float64) ([]float64, error) {
	var out []float64
	for _, p := range parts {
		v, err := ctx.Value(p)
		if err != nil {
			return nil, err
		}
		if out == nil {
			out = ctx.newValues()
			copy(out, v)
			continue
		}
		for t := range out {
			out[t] = pick(out[t], v[t])
		}
	}
	return out, nil
}

// walkCashValues calls fn on cv and every cash value it is made of, depth first.
func walkCashValues(cv CashValue, fn func(CashValue)) {
	fn(cv)
	if g, ok := cv.(cashValueGroup); ok {
		for _, p := range g.Parts() {
			walkCashValues(p, fn)
		}
	}
}

// Validate checks the basis: every cash value in it, and that their names
// are unique.
func (b CashValueBasis) Validate() error {
	if b.Paid == nil {
		return errors.New("give the cash value paid on surrender")
	}
	var errs []error
	seen := map[string]bool{}
	walkCashValues(b.Paid, func(cv CashValue) {
		if cv == nil {
			errs = append(errs, errors.New("a cash value is nil"))
			return
		}
		name := cv.Name()
		if seen[name] {
			errs = append(errs, fmt.Errorf("cash value %s: duplicate name; give each a Label", name))
		}
		seen[name] = true
		if err := cv.Validate(); err != nil {
			errs = append(errs, fmt.Errorf("cash value %s: %w", name, err))
		}
	})
	return errors.Join(errs...)
}

// cashValueNames lists the basis' cash values, depth first from Paid.
func (b CashValueBasis) cashValueNames() []string {
	var names []string
	walkCashValues(b.Paid, func(cv CashValue) { names = append(names, cv.Name()) })
	return names
}

// CashValueResult is the cash value projection of one contract.
type CashValueResult struct {
	AccountValue AccountValueResult
	// Names lists every cash value in the basis, the paid one first; Values
	// holds each by name, per policy at τ in each projection month.
	Names  []string
	Values map[string][]float64
	Paid   []float64 // per policy: the basis' Paid cash value at τ, what a surrender is paid
	// PaidBeforeMVA is Paid with every MVA at 0, per policy at τ: what a
	// surrender would pay before any market value adjustment, net of a
	// guarantee deficit as Paid is (Paid itself without an MVA).
	PaidBeforeMVA []float64
	// SurrenderPaid is what surrendering policies are paid (surrenders ×
	// Paid), SurrenderMVA the market value adjustment in it (surrenders ×
	// (Paid − Paid with every MVA at 0); 0 without an MVA), and
	// SurrenderCharges what the company keeps of the account value they
	// release before the MVA (SurrenderAV − SurrenderPaid + SurrenderMVA;
	// negative when the cash value is above the account value).
	SurrenderPaid    []float64
	SurrenderMVA     []float64
	WithdrawalMVA    []float64
	SurrenderCharges []float64
	// PVs, discounted to the projection start like the account value's.
	PVSurrenderPaid, PVSurrenderCharges float64
	// Opening is the Paid cash value per policy at the valuation date, the
	// start of projection month 1, before its premium (openingScratch.value);
	// Paid[0] is at τ of month 1.
	Opening float64
	// PaidEnd is the Paid cash value per policy at the end of each
	// projection month, of the policies staying (endScratch.values): the
	// account value at the month-end less the next policy month's
	// surrender charge, at least the minimum cash value grown to the
	// month-end. It holds no flow of the following month: what the cash
	// value in force, the cash_value reserve and the start of the next
	// month's cash value read.
	PaidEnd []float64
}

// ProjectCashValue projects an account value contract (ProjectAccountValue)
// and its cash values on that projection.
func (e *Engine) ProjectCashValue(c CashValueContract, avb AccountValueBasis, cvb CashValueBasis) (CashValueResult, error) {
	return e.projectCashValue(c, avb, cvb, nil, nil, nil)
}

// cashValueScratch is a worker's working space for projecting account value
// contracts and their cash values, reused from one contract to the next.
type cashValueScratch struct {
	flows                                               AccountValueFlows
	policyMonths, face, surrenderPaid, surrenderCharges []float64
	surrenderMVA                                        []float64
	netOfDeficit                                        []float64
	opening                                             openingScratch
	end                                                 endScratch
	cap                                                 withdrawalCap
}

// endScratch is the working space of a contract's cash values at the
// month-ends (values), reused from one contract to the next.
type endScratch struct {
	ctx                CashValueContext
	months, face, paid []float64
	years              []int
}

// values is a contract's Paid cash value per policy at the end of each
// projection month (CashValueContext.MonthEnd): the basis valued by the
// cash values' own Values on the account values of the policies staying
// (AccountFlows.AVAtEnd), at the policy month that starts then, and net of
// a guarantee deficit at the month-end as the values at τ are of the one at
// τ. ctx is the contract's context at τ (projectCashValue); the result
// shares the scratch's arrays.
func (s *endScratch) values(at *CashValueContext, cvb *CashValueBasis, deficit bool) ([]float64, error) {
	f, n := at.Flows, at.Points()
	s.months, s.face, s.paid = sized(s.months, n), sized(s.face, n), sized(s.paid, n)
	if len(s.years) != n {
		s.years = make([]int, n)
	}
	for t := 0; t < n; t++ {
		dur := at.Contract.DurationMonths + t + 1
		s.months[t], s.years[t], s.face[t] = float64(dur), dur/12+1, f.Face[min(t+1, n-1)]
	}
	ctx := &s.ctx
	pool, values, rates := ctx.pool, ctx.values, ctx.rates
	if values == nil {
		values = map[string][]float64{}
	}
	clear(values)
	if pool == nil {
		pool = [][]float64{}
	}
	*ctx = CashValueContext{Contract: at.Contract, Flows: f, Timing: at.Timing, Rates: at.Rates, Scenario: at.Scenario, MonthEnd: true,
		PolicyMonths: s.months, PolicyYear: s.years, Face: s.face, glwbPool: at.glwbPool, values: values, pool: pool, rates: rates}
	v, err := ctx.Value(cvb.Paid)
	// Only the working arrays are kept: the scratch holds no contract or
	// projection between contracts.
	*ctx = CashValueContext{values: ctx.values, pool: ctx.pool, rates: ctx.rates}
	if err != nil {
		return nil, err
	}
	copy(s.paid, v)
	if deficit { // net of the deficit at the month-end, never below 0
		for t := range s.paid {
			s.paid[t] = math.Max(s.paid[t]-f.DeficitAtEnd[t], 0)
		}
	}
	return s.paid, nil
}

// openingScratch is the working space of a contract's opening cash value
// (value), reused from one contract to the next: a cash value context of
// one point and the account values it reads.
type openingScratch struct {
	ctx      CashValueContext
	flows    AccountValueFlows
	accounts []AccountFlows
	months   [1]float64
	years    [1]int
	face     [1]float64
}

// value is a contract's cash value per policy at the valuation date, the
// start of projection month 1, before its premium, withdrawals, charges and
// interest: the basis' Paid cash value, valued by the cash values' own
// Values at that one point (policy month DurationMonths, Timing 0,
// CashValueContext.Opening) on the contract's opening account values, and
// net of an opening guarantee deficit as the values at τ are
// (projectCashValue). Shadow accounts are left out and the loan collateral
// is in, as in the account value total at τ: gross of policy loans. c has
// its DurationMonths; face is per policy at the start of month 1; av is the
// contract's account value projection, whose declared rates an MVA reads.
func (s *openingScratch) value(c *CashValueContract, avb *AccountValueBasis, cvb *CashValueBasis, face float64, av *AccountValueFlows) (float64, error) {
	f := &s.flows
	if f.Total.AVAtTiming == nil {
		f.InForce, f.PolicyYear = []float64{1}, s.years[:]
		f.Total = newAccountFlows("", "", 1)
	}
	f.Total.AVAtTiming[0] = 0
	n := 0
	for i := range avb.Accounts {
		a := &avb.Accounts[i]
		if a.Kind == ShadowAccount {
			continue
		}
		if n == len(s.accounts) {
			s.accounts = append(s.accounts, newAccountFlows("", "", 1))
		}
		af := &s.accounts[n]
		n++
		v := c.AccountValues[a.Name]
		af.Name, af.Kind, af.AVAtTiming[0], af.declared = a.Name, a.Kind, v, nil
		if src, ok := av.Account(a.Name); ok {
			af.declared = src.declared
		}
		f.Total.AVAtTiming[0] += v
	}
	f.Accounts = s.accounts[:n]
	dur := c.DurationMonths
	s.months[0], s.years[0], s.face[0] = float64(dur), dur/12+1, face
	ctx := &s.ctx
	pool, values := ctx.pool, ctx.values
	if values == nil {
		values = map[string][]float64{}
	}
	clear(values)
	*ctx = CashValueContext{Contract: *c, Flows: f, Rates: avb.InterestRates, Scenario: avb.Scenario, Opening: true,
		PolicyMonths: s.months[:], PolicyYear: s.years[:], Face: s.face[:], values: values, pool: pool}
	if pool == nil {
		ctx.pool = [][]float64{}
	}
	v, err := ctx.Value(cvb.Paid)
	ctx.Contract = CashValueContract{} // not kept: the scratch holds no contract between contracts
	if err != nil {
		return 0, err
	}
	paid := v[0]
	if avb.Deficit != nil { // net of the opening deficit, never below 0
		paid = math.Max(paid-avb.Deficit.Opening, 0)
	}
	return paid, nil
}

// valueOf is a cash value's value per policy at the valuation date, by
// name, from the last contract valued (0 when it has none).
func (s *openingScratch) valueOf(name string) float64 {
	if v, ok := s.ctx.values[name]; ok {
		return v[0]
	}
	return 0
}

// sized returns x if it has n elements, or else a new slice of n.
func sized(x []float64, n int) []float64 {
	if len(x) == n {
		return x
	}
	return make([]float64, n)
}

// runAV runs an account value product's contract into cf, the one way
// every account value wrapper does (projectDeferred for FDA and FIA,
// projectUL, projectIUL, projectISWL): it clears cf for the contract, runs
// the cash value projection on cf's scratch arrays (the account value
// projection writes the shared columns of cf), and sets cf's product and
// timing. The result shares cf.cvs's arrays until the next contract.
func (e *Engine) runAV(c CashValueContract, avb AccountValueBasis, cvb CashValueBasis, pb *assumptions.PolicyBasis, cf *CashFlows) (CashValueResult, error) {
	cf.reset(e.n, grpCore|grpDecrements|grpAccountValue|grpPartialWithdrawals) // copyShared, every month
	if c.PremiumsPaid == nil {                                                 // the record's premiums paid to date; withdrawals before the start are not known: none
		c.PremiumsPaid = c.ModelPoint.PremiumsPaid
	}
	if cf.cvs == nil {
		cf.cvs = &cashValueScratch{}
	}
	res, err := e.projectCashValue(c, avb, cvb, pb, cf.cvs, cf)
	if err != nil {
		return CashValueResult{}, err
	}
	cf.Product, cf.Timing = e.cfg.Product, uniformTiming(avb.Timing)
	if e.rollAt > 0 { // a rolled snapshot's accounts at the start of month rollAt (rolled_av.go)
		writeRolledAV(cf, &res, e.rollAt)
	}
	return res, nil
}

// runSettings sets the run's settings on an account value basis: the
// interest scenario the run is on (when it names one, over the basis'), the
// earned rate path, which only the crediting rules reading an earned rate
// read (Engine.SetEarnedPath).
func (e *Engine) runSettings(avb *AccountValueBasis) {
	if e.scenario > 0 {
		avb.Scenario = e.scenario
	}
	avb.EarnedPath = e.earnedPath
}

// avSummary is an account value contract's summary from its cash value
// projection: the basis' lines, the model point as projected, the
// policies in force at the end, and the cash value at the valuation date
// for all policies (CashValueResult.Opening).
func avSummary(pb *assumptions.PolicyBasis, res *CashValueResult) Summary {
	sum := basisSummary(pb)
	sum.ModelPoint = res.AccountValue.Contract.ModelPoint
	sum.EndInForce = res.AccountValue.EndInForce
	sum.OpeningCashValue = sum.ModelPoint.PolicyCount * res.Opening
	sum.EarlyNCVLapses = res.AccountValue.EarlyNCVLapses
	sum.Capped = res.AccountValue.Capped
	if res.AccountValue.RateClamped {
		sum.RateClamped = sum.ModelPoint.PolicyCount
	}
	return sum
}

// projectCashValue is ProjectCashValue writing into buf's arrays; the
// result shares them, so it is valid only until buf is used again. buf may
// be nil. pb and out, when given, are passed to projectAccountValue. With
// partial withdrawals, capped at the cash value at the start of each month,
// it projects until the caps reproduce (withdrawalcap.go).
func (e *Engine) projectCashValue(c CashValueContract, avb AccountValueBasis, cvb CashValueBasis, pb *assumptions.PolicyBasis, buf *cashValueScratch, out *CashFlows) (CashValueResult, error) {
	if buf == nil {
		buf = &cashValueScratch{}
	}
	var res CashValueResult
	if !withdraws(&avb) {
		err := e.cashValueOn(&c, &avb, cvb, pb, buf, out, &res)
		return res, err
	}
	avb.withdrawalCap = newWithdrawalCap(&buf.cap, e.n)
	for pass := 0; ; pass++ {
		if err := e.cashValueOn(&c, &avb, cvb, pb, buf, out, &res); err != nil {
			return CashValueResult{}, err
		}
		if avb.withdrawalCap.next(&res, avb.glwbPool) || pass > e.n {
			avb.glwbPool.recordCash(&res) // the starters' cash value, for the withdrawing pools
			return res, nil
		}
	}
}

// cashValueOn is one projection of projectCashValue into res: the account
// value projection, with avb's withdrawal caps, and the cash values on it.
// cp and avb are not changed.
func (e *Engine) cashValueOn(cp *CashValueContract, avb *AccountValueBasis, cvb CashValueBasis, pb *assumptions.PolicyBasis, buf *cashValueScratch, out *CashFlows, res *CashValueResult) error {
	c := *cp
	// Every pass starts from the supplied guarantee openings before any
	// premium lookup, including a single pass without withdrawals. Histories
	// and diagnostics from speculative withdrawal passes must not survive.
	resetGuarantee(avb.Guarantee)
	if p := c.Premium; p != nil && p.minimum != nil {
		p.minimum.firstNone = -1
	}
	id := c.ModelPoint.ID
	if err := cvb.Validate(); err != nil {
		return fmt.Errorf("%s: cash value basis: %w", id, err)
	}
	if err := c.validateCashValues(cvb); err != nil {
		return fmt.Errorf("%s: %w", id, err)
	}
	av, err := e.projectAccountValue(c.AccountValueContract, *avb, pb, &buf.flows, out)
	if err != nil {
		return err
	}
	c.AccountValueContract = av.Contract
	n := e.n
	buf.policyMonths, buf.face = sized(buf.policyMonths, n), sized(buf.face, n)
	ctx := &CashValueContext{Contract: c, Flows: &av.Flows, Timing: avb.Timing, Rates: avb.InterestRates, Scenario: avb.Scenario,
		PolicyMonths: buf.policyMonths, PolicyYear: av.Flows.PolicyYear, Face: buf.face, glwbPool: avb.glwbPool, values: map[string][]float64{}, valueWithdrawals: true}
	ctx.glwb, _ = avb.LivingBenefit.(*GLWB)
	for t := 0; t < n; t++ {
		ctx.PolicyMonths[t] = float64(c.DurationMonths+t) + avb.Timing
		ctx.Face[t] = av.Flows.Face[t]
	}
	*res = CashValueResult{AccountValue: av, Names: cvb.cashValueNames()}
	if res.Paid, err = ctx.Value(cvb.Paid); err != nil {
		return fmt.Errorf("%s: %w", id, err)
	}
	res.Values, res.WithdrawalMVA = ctx.values, ctx.withdrawalMVA
	ctx.valueWithdrawals = false
	f := &av.Flows
	if avb.Deficit != nil { // net of a guarantee deficit at τ (accountvalue.go), never below 0
		buf.netOfDeficit = sized(buf.netOfDeficit, n)
		for t := 0; t < n; t++ {
			buf.netOfDeficit[t] = math.Max(res.Paid[t]-f.Deficit[t], 0)
		}
		res.Paid = buf.netOfDeficit
	}
	// The cash value with every MVA at 0, to separate the MVA from the
	// surrender charges; the paid one when the basis has no MVA.
	before := res.Paid
	hasMVA := containsMVA(cvb.Paid)
	if hasMVA {
		noMVA := *ctx
		noMVA.NoMVA, noMVA.values, noMVA.pool, noMVA.used = true, map[string][]float64{}, nil, 0
		if before, err = noMVA.Value(cvb.Paid); err != nil {
			return fmt.Errorf("%s: %w", id, err)
		}
		if avb.Deficit != nil {
			for t := range before {
				before[t] = math.Max(before[t]-f.Deficit[t], 0)
			}
		}
	}
	res.PaidBeforeMVA = before
	buf.surrenderPaid, buf.surrenderCharges = sized(buf.surrenderPaid, n), sized(buf.surrenderCharges, n)
	buf.surrenderMVA = sized(buf.surrenderMVA, n)
	res.SurrenderPaid, res.SurrenderCharges, res.SurrenderMVA = buf.surrenderPaid, buf.surrenderCharges, buf.surrenderMVA
	for t := 0; t < n; t++ {
		res.SurrenderPaid[t] = f.Surrenders[t] * res.Paid[t]
		res.SurrenderMVA[t] = 0
		if hasMVA {
			res.SurrenderMVA[t] = res.SurrenderPaid[t] - f.Surrenders[t]*before[t]
		}
		res.SurrenderCharges[t] = f.Total.SurrenderAV[t] - res.SurrenderPaid[t] + res.SurrenderMVA[t]
		res.PVSurrenderPaid += res.SurrenderPaid[t] * f.Discount[t]
		res.PVSurrenderCharges += res.SurrenderCharges[t] * f.Discount[t]
	}
	if res.PaidEnd, err = buf.end.values(ctx, &cvb, avb.Deficit != nil); err != nil {
		return fmt.Errorf("%s: cash value at the month-end: %w", id, err)
	}
	if res.Opening, err = buf.opening.value(&c, avb, &cvb, f.Face[0], f); err != nil {
		return fmt.Errorf("%s: opening cash value: %w", id, err)
	}
	return nil
}

// containsNonforfeiture reports whether a cash value is, or is made of, the
// nonforfeiture minimum: the only kind whose value after a premium differs
// from its value before it.
func containsNonforfeiture(cv CashValue) bool {
	switch cv.(type) {
	case NonforfeitureMinimum, *NonforfeitureMinimum:
		return true
	}
	if g, ok := cv.(cashValueGroup); ok {
		for _, p := range g.Parts() {
			if containsNonforfeiture(p) {
				return true
			}
		}
	}
	return false
}

// containsMVA reports whether a cash value is, or is made of, a market
// value adjustment.
func containsMVA(cv CashValue) bool {
	switch cv.(type) {
	case MarketValueAdjusted, *MarketValueAdjusted:
		return true
	}
	if g, ok := cv.(cashValueGroup); ok {
		for _, p := range g.Parts() {
			if containsMVA(p) {
				return true
			}
		}
	}
	return false
}

// validateCashValues checks the contract's cash value inputs against the
// basis.
func (c CashValueContract) validateCashValues(b CashValueBasis) error {
	if err := yamlx.NonNegative("initial premium", c.InitialPremium); err != nil {
		return err
	}
	gmcv := map[string]bool{}
	walkCashValues(b.Paid, func(cv CashValue) {
		if _, ok := cv.(GuaranteedMinimum); ok {
			gmcv[cv.Name()] = true
		}
	})
	for name, v := range c.StartValues {
		if !gmcv[name] {
			return fmt.Errorf("start value for %q, which is not a guaranteed minimum cash value in the basis", name)
		}
		if err := yamlx.NonNegative("start value for "+name, v); err != nil {
			return err
		}
	}
	return nil
}

// traditionalCashValues values the engine's cash value basis for a
// traditional model point at the valuation date and the end of each
// projection month (0 = valuation date, t+1 = end of month t), with no cash
// value once the (level) cover ends; with afterPremium, just after the
// premium due at the start of each month (CashValueContext.AfterPremium);
// with start, just after the start of each month. A point at an
// anniversary is in the policy year just ended at a month-end, and in the
// year starting with afterPremium or start: a share of face by policy year
// without interpolate (PctOfFace) steps there.
func (e *Engine) traditionalCashValues(mp *ModelPoint, b *CashValueBasis, hasNF, afterPremium, start bool, cf *CashFlows) ([]float64, error) {
	var nf *NonforfeitureSchedule
	if hasNF {
		nf = &cf.nf
	}
	return traditionalCashValuesN(mp, b, nf, afterPremium, start, e.n+1)
}

// traditionalCashValuesN is traditionalCashValues at n points from
// mp.DurationMonths, on the nonforfeiture values nf (nil without a
// nonforfeiture basis).
func traditionalCashValuesN(mp *ModelPoint, b *CashValueBasis, nf *NonforfeitureSchedule, afterPremium, start bool, n int) ([]float64, error) {
	ctx := &CashValueContext{Contract: CashValueContract{AccountValueContract: AccountValueContract{ModelPoint: *mp}},
		PolicyMonths: make([]float64, n), PolicyYear: make([]int, n), Face: make([]float64, n), AfterPremium: afterPremium}
	if nf != nil {
		ctx.Nonforfeiture = nf
	}
	for i := 0; i < n; i++ {
		dur := mp.DurationMonths + i
		ctx.PolicyMonths[i] = float64(dur)
		ctx.PolicyYear[i] = max(dur-1, 0)/12 + 1 // of the month just ended
		if afterPremium || start {
			ctx.PolicyYear[i] = dur/12 + 1 // of the month starting
		}
	}
	mp.Faces(mp.DurationMonths, ctx.Face)
	v, err := ctx.Value(b.Paid)
	if err != nil {
		return nil, err
	}
	return endOfCover(mp, v), nil
}

// endOfCover is a term's cash values v (per policy, 0 = valuation date),
// 0 from the end of the level cover on, the end-of-cover point included;
// v itself otherwise. A copy when it zeroes: a part's values, or the
// nonforfeiture schedule's, may be shared.
func endOfCover(mp *ModelPoint, v []float64) []float64 {
	if level := mp.CoverageMonths(); level >= 0 {
		v = append([]float64(nil), v...)
		for i := range v {
			if mp.DurationMonths+i >= level {
				v[i] = 0
			}
		}
	}
	return v
}

// stepsAtAnniversary reports whether a cash value basis steps at a policy
// anniversary: it has a share of face by policy year without interpolate,
// whose value just after an anniversary is the year starting's.
func (b CashValueBasis) stepsAtAnniversary() bool {
	steps := false
	walkCashValues(b.Paid, func(cv CashValue) {
		if p, ok := cv.(PctOfFace); ok && !p.Interpolate {
			steps = true
		}
	})
	return steps
}

// validateTraditional checks a basis for a traditional contract: valid, and
// with no cash value that needs an account value.
func (b CashValueBasis) validateTraditional() error {
	if err := b.Validate(); err != nil {
		return err
	}
	var errs []error
	walkCashValues(b.Paid, func(cv CashValue) {
		switch cv.(type) {
		case SurrenderValue, SurrenderChargePer1000, GuaranteedMinimum, MarketValueAdjusted:
			errs = append(errs, fmt.Errorf("%s needs an account value, which a traditional contract has none of", cv.Name()))
		}
	})
	return errors.Join(errs...)
}

// cashValueBasisFromSpec builds the cash value basis for a liability
// basis' cash_values. Unlabeled cash values of the same kind are numbered
// ("pct of face 2") so their names are unique.
func cashValueBasisFromSpec(spec *assumptions.CashValueSpec) (*CashValueBasis, error) {
	used := map[string]int{}
	var build func(s *assumptions.CashValueSpec) (CashValue, error)
	build = func(s *assumptions.CashValueSpec) (CashValue, error) {
		var parts []CashValue
		for _, p := range s.Of {
			c, err := build(p)
			if err != nil {
				return nil, err
			}
			parts = append(parts, c)
		}
		newCV := func(label string) (CashValue, error) {
			switch s.Kind {
			case assumptions.CVNonforfeitureMinimum:
				return NonforfeitureMinimum{Label: label}, nil
			case assumptions.CVPctOfFace:
				return PctOfFace{Label: label, ByPolicyYear: s.ByPolicyYear, Interpolate: s.Interpolate}, nil
			case assumptions.CVGreatestOf:
				return GreatestOf{Label: label, Of: parts}, nil
			case assumptions.CVLeastOf:
				return LeastOf{Label: label, Of: parts}, nil
			}
			return nil, fmt.Errorf("unknown cash value kind %q", s.Kind)
		}
		cv, err := newCV(s.Label)
		if err != nil || s.Label != "" {
			return cv, err
		}
		name := cv.Name()
		if used[name]++; used[name] == 1 {
			return cv, nil
		}
		return newCV(fmt.Sprintf("%s %d", name, used[name]))
	}
	paid, err := build(spec)
	if err != nil {
		return nil, err
	}
	b := &CashValueBasis{Paid: paid}
	return b, b.validateTraditional()
}
