package projection

// Fixed indexed annuities (FIA): deferred annuities whose account value is
// spread over index strategies. Every policy of a line with product fia
// (whose basis must have a fixed_indexed_annuity block) is projected by the
// account value module (accountvalue.go) and valued by the cash value module
// (cashvalue.go), as an FDA is (fda.go), and its results are written into
// the same CashFlows.
//
// The contract, per model point (a cell):
//   - One account per strategy the cell holds (its in-force strategies), in
//     that order, starting at the cell's strategy_values: an index strategy
//     is an indexed account credited at the end of each term
//     (fiacredit.go), a fixed strategy a fixed account credited monthly.
//     Each strategy credits on the policy anniversaries every term_months
//     from the start of the term in progress at the projection start,
//     term_months_elapsed months before it (taken modulo the term; by
//     default the months since issue): its first credit falls
//     term_months − elapsed months into the projection. That first term's
//     index return is measured from the projection start, with the record's
//     return to date for the part before it (strategy_term_returns_to_date;
//     0 when none is given). No index segments with their own start dates:
//     a premium paid during a term earns the whole term's credit (a settled
//     simplification; see the crediting note in accountvalue.go).
//   - Premiums, single and flexible alike, are split over the strategies
//     by the record's strategy_premium_allocation; else, when any strategy
//     value is not 0, in proportion to the cell's strategy values; else by
//     the basis' default_premium_allocation; else equally (fiaAllocation).
//     Partial withdrawals, fees, charges and surrenders come from every
//     strategy in proportion to its value. Nothing is reallocated at a term
//     end (the account value module's Rebalancer hook stays for later).
//   - Everything else is the FDA's (fda.go): surrender charges, MVA, free
//     withdrawal, minimum cash value (every exit pays at least it:
//     writeMinimumAtExits), annuitization (the annuitizing
//     contracts' account value paid out as an annuitization benefit),
//     partial withdrawals, policy fee, premium bonus and load, expenses and
//     commissions. The rider fee (rider_fee_pct_of_av) is deducted like the
//     account value module's rider fee; riders themselves (a GLWB) are a hook
//     (livingbenefit.go).
//   - Dynamic lapse compares the declared rate of the cell's fixed
//     strategies (their average weighted by value, in any order the record
//     lists them: dynamicLapse) with the market rate; a cell with none is
//     an error.
//
// Index credits are interest credited (InterestCredited, and the increase
// in reserves in the statements). The option budget, each index strategy's
// option_budget_pct_by_policy_year × its account value at the start of each
// term (with the premium paid then), is reported at τ of the month the term
// starts (FIAFlows.OptionBudget) with its PV (Summary.PVOptionBudget), but
// it is not a cash flow of the statements: hedging is not modeled.

import (
	"fmt"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// FIATerms are a fixed indexed annuity's in-force values: the strategies it
// holds (their names in the basis' fixed_indexed_annuity.strategies), the
// account value per policy in each at the projection start, and optionally
// each strategy's current-term rate and the months of the term in progress
// already run.
type FIATerms struct {
	Strategies []string
	Values     []float64
	// CurrentRates, when given, has one entry per strategy: the value of the
	// strategy's override parameter (its cap, participation, spread, trigger
	// rate, declared rate or credit, by its method) for the term in progress
	// at the projection start; nil entries use the basis.
	CurrentRates []*float64
	// TermMonthsElapsed is the months of the crediting term in progress
	// already run at the projection start, taken modulo each strategy's
	// term; nil counts terms from the issue date.
	TermMonthsElapsed *int
	// ReturnsToDate, when given, has one entry per strategy: an index
	// strategy's index return from the start of the term in progress to the
	// projection start, in its own measure (point to point, or the capped
	// monthly sum so far); nil entries are 0.
	ReturnsToDate []*float64
	// AverageSum, AverageMonths and AverageStart, when given, have one
	// entry per strategy: a monthly average strategy's term in progress at
	// the projection start, part-way through (a rolled snapshot's record,
	// VB01_4d): the sum of its monthly levels so far (deflated as its
	// measure deflates them) and the level it started from, both ÷ the
	// level at the projection start, and the months averaged so far. nil
	// entries: none (the term's average starts at the projection start).
	AverageSum, AverageMonths, AverageStart []*float64
	// PremiumAllocation, when given, has one share per strategy (in the order
	// of Strategies), summing to 1: the share of each new premium the
	// strategy receives (checkAllocation). nil leaves it to the product's
	// own order of precedence.
	PremiumAllocation []float64
}

// Shares are each strategy's share of the account value at the projection
// start (equal when every value is 0).
func (f FIATerms) Shares() []float64 { return fiaShares(f.Values) }

// ReportedShares are the strategy shares the policy summary reports: the
// shares of the strategy values; for a record with none yet (a new issue),
// its premium allocation (as the projection resolved it, Summary's).
func (f FIATerms) ReportedShares() []float64 {
	if len(f.PremiumAllocation) == len(f.Strategies) && !slices.ContainsFunc(f.Values, func(v float64) bool { return v != 0 }) {
		return f.PremiumAllocation
	}
	return f.Shares()
}

// fiaAVTolerance is how far the strategy values may sum from the record's
// account value.
const fiaAVTolerance = 0.01

// StrategyValuesAccepted reports whether a record's strategy values,
// summing to sum, are accepted against its account value av: a blank (0)
// account value takes their sum, else they may differ from it by
// fiaAVTolerance. The in-force page's checks share it.
func StrategyValuesAccepted(av, sum float64) bool {
	return av == 0 || math.Abs(sum-av) <= fiaAVTolerance
}

// fillAccountValue checks the strategy values against the record's account
// value, and sets the account value to their sum when the record leaves it
// blank (0).
func (f FIATerms) fillAccountValue(mp *ModelPoint) error {
	if len(f.Values) == 0 {
		return nil
	}
	sum := 0.0
	for _, v := range f.Values {
		sum += v
	}
	switch {
	case mp.AccountValue.Value == 0:
		mp.AccountValue.Value = sum
	case !StrategyValuesAccepted(mp.AccountValue.Value, sum):
		return fieldErr(fmt.Errorf("%s: strategy_values sum to %v, not the account_value %v (leave account_value blank to take their sum)", mp.ID, sum, mp.AccountValue.Value), "strategy_values", "account_value")
	}
	return nil
}

// validateFIA checks the strategies of a record of product (fia, or iul
// holding strategies) on their own (the names against the basis when it is
// projected).
func (mp *ModelPoint) validateFIA(product string) error {
	f := mp.FIA
	switch {
	case len(f.Strategies) == 0:
		return needsStrategies(mp.ID, product)
	case len(f.Values) != len(f.Strategies):
		return fieldErr(fmt.Errorf("%s: %d strategy_values for %d strategies; give one value per strategy", mp.ID, len(f.Values), len(f.Strategies)), "strategy_values", "strategies")
	case len(f.CurrentRates) > 0 && len(f.CurrentRates) != len(f.Strategies):
		return fieldErr(fmt.Errorf("%s: %d strategy_current_rates for %d strategies; give one entry per strategy (blank entries use the basis)", mp.ID, len(f.CurrentRates), len(f.Strategies)), "strategy_current_rates", "strategies")
	case len(f.ReturnsToDate) > 0 && len(f.ReturnsToDate) != len(f.Strategies):
		return fieldErr(fmt.Errorf("%s: %d strategy_term_returns_to_date for %d strategies; give one entry per strategy (blank entries are 0)", mp.ID, len(f.ReturnsToDate), len(f.Strategies)), "strategy_term_returns_to_date", "strategies")
	case !alignedOrNone(len(f.Strategies), f.AverageSum, f.AverageMonths, f.AverageStart):
		return fieldErr(fmt.Errorf("%s: strategy_average_sum, strategy_average_months and strategy_average_start give one entry per strategy, all three for a strategy or none", mp.ID), "strategy_average_sum", "strategy_average_months", "strategy_average_start")
	case f.TermMonthsElapsed != nil && *f.TermMonthsElapsed < 0:
		return fieldErr(yamlx.NonNegativeInt(mp.ID+": term_months_elapsed", *f.TermMonthsElapsed), "term_months_elapsed")
	}
	for i, name := range f.Strategies {
		if name == "" {
			return fieldErr(fmt.Errorf("%s: strategies entry %d is blank", mp.ID, i+1), "strategies")
		}
		if slices.Contains(f.Strategies[:i], name) {
			return fieldErr(fmt.Errorf("%s: strategy %s is listed twice", mp.ID, name), "strategies")
		}
		if yamlx.NonNegative("", f.Values[i]) != nil { // the message only when the check fails
			return fieldErr(yamlx.NonNegative(fmt.Sprintf("%s: strategy_values for %s", mp.ID, name), f.Values[i]), "strategy_values")
		}
	}
	for i, r := range f.CurrentRates {
		if r == nil {
			continue
		}
		if yamlx.AboveMinusOne("", *r) != nil {
			return fieldErr(yamlx.AboveMinusOne(fmt.Sprintf("%s: strategy_current_rates for %s", mp.ID, f.Strategies[i]), *r), "strategy_current_rates")
		}
	}
	for i, r := range f.ReturnsToDate {
		if r == nil {
			continue
		}
		if math.IsNaN(*r) || math.IsInf(*r, 0) {
			return fieldErr(fmt.Errorf("%s: strategy_term_returns_to_date for %s = %v %w", mp.ID, f.Strategies[i], *r, yamlx.ErrNotFinite), "strategy_term_returns_to_date")
		}
	}
	return checkAllocation(mp.ID, f.Strategies, f.PremiumAllocation)
}

// alignedOrNone reports whether the lists are each empty or n long, and
// each entry given in all of them or none, a months entry a whole number
// above 0 and a start above 0.
func alignedOrNone(n int, sum, months, start []*float64) bool {
	if len(sum)+len(months)+len(start) == 0 {
		return true
	}
	if len(sum) != n || len(months) != n || len(start) != n {
		return false
	}
	for i := range n {
		given := sum[i] != nil
		if (months[i] != nil) != given || (start[i] != nil) != given {
			return false
		}
		if given && (math.IsNaN(*sum[i]) || math.IsInf(*sum[i], 0) || math.IsNaN(*months[i]) || math.IsInf(*months[i], 0) || math.IsNaN(*start[i]) || math.IsInf(*start[i], 0) || *months[i] < 1 || *months[i] != math.Trunc(*months[i]) || !(*start[i] > 0)) {
			return false
		}
	}
	return true
}

// averageToDate is strategy i's monthly average so far (nil for none),
// checked against the strategy: only a monthly average strategy takes one.
func (f FIATerms) averageToDate(id string, i int, s *assumptions.PolicyFIAStrategy, terms IndexTerms, dur int) (*AverageToDate, error) {
	if len(f.AverageSum) == 0 || f.AverageSum[i] == nil {
		return nil, nil
	}
	if !s.Method.ReadsIndex() || s.IndexSpecified() || s.IndexMeasure != assumptions.MeasureMonthlyAverage {
		return nil, fmt.Errorf("%s: strategy_average_sum is given for %s, which is not measured by monthly average", id, s.Name)
	}
	elapsed := mod(dur-terms.Start, terms.Months)
	if *f.AverageMonths[i] > float64(elapsed) {
		return nil, fieldErr(fmt.Errorf("%s: strategy_average_months for %s = %v exceeds effective elapsed term months %d", id, s.Name, *f.AverageMonths[i], elapsed), "strategy_average_months")
	}
	return &AverageToDate{Sum: *f.AverageSum[i], Months: int(*f.AverageMonths[i]), Start: *f.AverageStart[i]}, nil
}

// currentParameter names the basis parameter a strategy_current_rates entry
// overrides, by the strategy's method.
var currentParameter = map[assumptions.FIAMethod]string{
	assumptions.FIACap: "cap", assumptions.FIAParticipation: "participation rate", assumptions.FIASpread: "spread",
	assumptions.FIATrigger: "trigger rate", assumptions.FIAFixed: "declared rate", assumptions.FIASpecified: "credit",
	assumptions.FIAMonthlySum: "monthly cap",
}

// checkCurrentRates checks a record's strategy_current_rates against the
// basis' strategies (strats; a name not in them is checked elsewhere): each
// entry by the rule of the basis parameter it overrides
// (FIAStrategy.validate): a participation rate or monthly cap not negative,
// a cap above −1 and not below the strategy's floor, any other rate above
// −1.
func (mp *ModelPoint) checkCurrentRates(strats []assumptions.FIAStrategy) error {
	f := &mp.FIA
	for i, r := range f.CurrentRates {
		if r == nil || i >= len(f.Strategies) {
			continue
		}
		j := slices.IndexFunc(strats, func(s assumptions.FIAStrategy) bool { return s.Name == f.Strategies[i] })
		if j < 0 {
			continue
		}
		if err := checkCurrentRate(mp.ID, &strats[j], *r); err != nil {
			return err
		}
	}
	return nil
}

// checkCurrentRate checks one record's current rate r for strategy s
// (checkCurrentRates).
func checkCurrentRate(id string, s *assumptions.FIAStrategy, r float64) error {
	nonNegative := s.Method == assumptions.FIAParticipation || s.Method == assumptions.FIAMonthlySum
	switch {
	case nonNegative && r >= 0, !nonNegative && r > -1 && !math.IsInf(r, 0) && (s.Method != assumptions.FIACap || r >= s.Floor):
		return nil // the tests below, before building the key: this runs for every record
	}
	key := fmt.Sprintf("%s: strategy_current_rates for %s (its %s)", id, s.Name, currentParameter[s.Method])
	var err error
	switch {
	case nonNegative:
		err = yamlx.NonNegative(key, r)
	default:
		if err = yamlx.AboveMinusOne(key, r); err == nil {
			err = fmt.Errorf("%s = %v is below the floor %v", key, r, s.Floor)
		}
	}
	return fieldErr(err, "strategy_current_rates")
}

// returnToDate is the record's index return to date for its strategy i
// (nil for none), checked against the strategy: only an index strategy
// reading the index scenarios or a fixed index, point to point or by
// monthly sum, takes one, and only in a term that has run some months
// (terms; dur, the policy month at the projection start).
func (f FIATerms) returnToDate(id string, i int, s *assumptions.PolicyFIAStrategy, terms IndexTerms, dur int) (*float64, error) {
	if len(f.ReturnsToDate) == 0 || f.ReturnsToDate[i] == nil {
		return nil, nil
	}
	name := s.Name
	switch {
	case !s.Method.ReadsIndex():
		return nil, fmt.Errorf("%s: strategy_term_returns_to_date is given for %s, a %s strategy, which reads no index", id, name, s.Method)
	case s.IndexSpecified():
		return nil, fmt.Errorf("%s: strategy_term_returns_to_date is given for %s, whose index return is specified by policy year", id, name)
	case s.IndexMeasure == assumptions.MeasureMonthlyAverage:
		return nil, fmt.Errorf("%s: strategy %s: monthly_average does not take strategy_term_returns_to_date", id, name)
	case terms.startsAt(dur):
		return nil, fmt.Errorf("%s: strategy_term_returns_to_date is given for %s, but no months of its term have run", id, name)
	}
	if err := checkReturnToDate(id, s.FIAStrategy, *f.ReturnsToDate[i]); err != nil {
		return nil, err
	}

	return f.ReturnsToDate[i], nil
}

// checkReturnToDate applies the economic bound only after the actual
// strategy is known: an arithmetic monthly sum can be below minus one.
func checkReturnToDate(id string, s *assumptions.FIAStrategy, r float64) error {
	if s.Method == assumptions.FIAMonthlySum || yamlx.AboveMinusOne("", r) == nil {
		return nil
	}
	return fieldErr(yamlx.AboveMinusOne(fmt.Sprintf("%s: strategy_term_returns_to_date for %s", id, s.Name), r), "strategy_term_returns_to_date")
}

// MidTermWithoutReturn counts an FIA or IUL record's index strategies that
// read the index scenarios or a fixed index and are mid-term at the
// projection start (dur months since issue; the term in progress started
// term_months_elapsed months before, by default dur) with no
// strategy_term_returns_to_date entry: that term's credit then reads the
// index from the projection start only. averaged counts those of them measured by monthly average, which
// take no return to date (returnToDate). b holds the strategies (its
// fixed_indexed_annuity or indexed_universal_life block); none for other
// bases, and for a record listing no strategies (a new issue on the
// default allocation).
func (mp *ModelPoint) MidTermWithoutReturn(b *assumptions.Basis, dur int) (n, averaged int) {
	var strats []assumptions.FIAStrategy
	switch {
	case b.FixedIndexedAnnuity != nil:
		strats = b.FixedIndexedAnnuity.Strategies
	case b.IndexedUniversalLife != nil && b.IndexedUniversalLife.Indexed != nil:
		strats = b.IndexedUniversalLife.Indexed.Strategies
	}
	f := &mp.FIA
	elapsed := dur
	if f.TermMonthsElapsed != nil {
		elapsed = *f.TermMonthsElapsed
	}
	for i, name := range f.Strategies {
		j := slices.IndexFunc(strats, func(s assumptions.FIAStrategy) bool { return s.Name == name })
		if j < 0 || !strats[j].Method.ReadsIndex() || strats[j].IndexSpecified() || strats[j].TermMonths <= 0 {
			continue
		}
		if fiaTerms(strats[j].TermMonths, dur, elapsed).startsAt(dur) || i < len(f.ReturnsToDate) && f.ReturnsToDate[i] != nil {
			continue
		}
		n++
		if strats[j].IndexMeasure == assumptions.MeasureMonthlyAverage {
			averaged++
		}
	}
	return n, averaged
}

// FIAFlows are an FIA's own results, for all policies of the model point,
// by projection month.
type FIAFlows struct {
	Strategies []FIAStrategyFlows // in the cell's order
	// IndexCredits are the index strategies' credits (part of
	// InterestCredited); OptionBudget is every strategy's option budget.
	IndexCredits []float64
	OptionBudget []float64
	// PVOptionBudget is the option budget discounted at τ to the projection
	// start.
	PVOptionBudget float64
	// Hedge is the index strategies' hedge cost and payoff (hedge.go), and
	// PVHedgeCost and PVHedgePayoff their PVs at the premiums' τ; nil and 0
	// with the basis' hedge off.
	Hedge                      *HedgeFlows
	PVHedgeCost, PVHedgePayoff float64
}

// fiaFlowCols are FIAFlows' monthly columns (each of Strategies has fiaStrategyCols).
var fiaFlowCols = colSet[FIAFlows]{
	{"IndexCredits", func(f *FIAFlows) *[]float64 { return &f.IndexCredits }, nil},
	{"OptionBudget", func(f *FIAFlows) *[]float64 { return &f.OptionBudget }, nil},
}

// FIAStrategyFlows are one strategy's results.
type FIAStrategyFlows struct {
	Name   string
	Method assumptions.FIAMethod
	Share  float64 // its share of the cell's account value at the projection start
	// AV is its account value at the month-end; IndexCredit what it is
	// credited at a term end (0 for a fixed strategy, whose interest is in
	// InterestCredited only); OptionBudget its option budget at a term
	// start.
	AV, IndexCredit, OptionBudget []float64
	// TermReturn is the index return of the term that ends in the month (0
	// in other months, and for fixed and specified strategies);
	// CreditedRate the term's credited rate then, or a fixed strategy's
	// annual declared rate in every month.
	TermReturn, CreditedRate []float64
	// Renewal is a renewal's solved terms; nil when the strategy has none.
	Renewal *FIARenewalFlows
	// Hedge is its hedge cost and payoff (hedge.go); nil for a fixed
	// strategy or with the hedge off.
	Hedge *HedgeFlows
}

// fiaStrategyCols are one strategy's monthly columns.
var fiaStrategyCols = colSet[FIAStrategyFlows]{
	{"AV", func(f *FIAStrategyFlows) *[]float64 { return &f.AV }, nil},
	{"IndexCredit", func(f *FIAStrategyFlows) *[]float64 { return &f.IndexCredit }, nil},
	{"OptionBudget", func(f *FIAStrategyFlows) *[]float64 { return &f.OptionBudget }, nil},
	{"TermReturn", func(f *FIAStrategyFlows) *[]float64 { return &f.TermReturn }, nil},
	{"CreditedRate", func(f *FIAStrategyFlows) *[]float64 { return &f.CreditedRate }, nil},
}

func newFIAStrategyFlows(name string, m assumptions.FIAMethod, share float64, n int) FIAStrategyFlows {
	f := FIAStrategyFlows{Name: name, Method: m, Share: share}
	fiaStrategyCols.alloc(&f, n)
	return f
}

func (f *FIAFlows) clone() *FIAFlows {
	if f == nil {
		return nil
	}
	out := &FIAFlows{PVOptionBudget: f.PVOptionBudget, Hedge: f.Hedge.clone(), PVHedgeCost: f.PVHedgeCost, PVHedgePayoff: f.PVHedgePayoff}
	fiaFlowCols.clone(out, f)
	for i := range f.Strategies {
		s := &f.Strategies[i]
		c := FIAStrategyFlows{Name: s.Name, Method: s.Method, Share: s.Share, Renewal: cloneFlows(s.Renewal, fiaRenewalCols), Hedge: s.Hedge.clone()}
		fiaStrategyCols.clone(&c, s)
		out.Strategies = append(out.Strategies, c)
	}
	return out
}

// fiaShares are each strategy's share of the cell's account value at the
// projection start: in proportion to its value, or equal when every value
// is 0 (a contract issued at the projection start).
func fiaShares(values []float64) []float64 {
	out := make([]float64, len(values))
	sum := 0.0
	for _, v := range values {
		sum += v
	}
	for i, v := range values {
		if sum > 0 {
			out[i] = v / sum
		} else {
			out[i] = 1 / float64(len(values))
		}
	}
	return out
}

// fiaTerms is when a strategy's terms run for a contract: elapsed months of
// the term in progress at the projection start (modulo the term), so a
// term starts at policy month duration − elapsed.
func fiaTerms(months, duration, elapsed int) IndexTerms {
	return IndexTerms{Months: months, Start: mod(duration-elapsed, months)}
}

// fiaCrediting builds a strategy's account crediting for a contract, and the
// source of its index returns (nil for fixed and specified).
// toDate is the strategy's index return to date for the term in progress
// (nil for none; checked by FIATerms.returnToDate). renewal solves its
// renewals (nil for none).
func fiaCrediting(s *assumptions.PolicyFIAStrategy, terms IndexTerms, current, toDate *float64, levels *assumptions.IndexLevelsFile, renewal *renewalSolver) (Crediting, IndexReturnSource, error) {
	return fiaCreditingFrom(s, terms, current, toDate, nil, levels, renewal)
}

// fiaCreditingFrom is fiaCrediting with a monthly average strategy's
// average so far (avg, nil for none).
func fiaCreditingFrom(s *assumptions.PolicyFIAStrategy, terms IndexTerms, current, toDate *float64, avg *AverageToDate, levels *assumptions.IndexLevelsFile, renewal *renewalSolver) (Crediting, IndexReturnSource, error) {
	c, index, err := fiaMethodCrediting(s, terms, current, toDate, avg, levels, renewal)
	if err != nil || len(s.CreditMultiplier) == 0 || !s.Method.Indexed() {
		return c, index, err
	}
	return MultipliedCredit{Of: c, Terms: terms, ByPolicyYear: s.CreditMultiplier}, index, nil
}

// fiaMethodCrediting is a strategy's crediting by its method, before any
// credit multiplier.
func fiaMethodCrediting(s *assumptions.PolicyFIAStrategy, terms IndexTerms, current, toDate *float64, avg *AverageToDate, levels *assumptions.IndexLevelsFile, renewal *renewalSolver) (Crediting, IndexReturnSource, error) {
	var index IndexReturnSource
	soFar := 0.0
	if toDate != nil {
		soFar = *toDate
	}
	if s.Method.ReadsIndex() {
		switch {
		case s.IndexFixedGrowth != nil:
			g := FixedGrowth(*s.IndexFixedGrowth)
			if s.Method == assumptions.FIAMonthlySum {
				index = FixedGrowthMonthlySum{Growth: g, MonthlyCap: s.MonthlyCap, Current: current, ToDate: soFar}
			} else {
				index = FixedGrowthReturns{Growth: g, Method: IndexAveraging(s.IndexMeasure), ToDate: soFar, Average: avg}
			}
		case s.IndexName != "":
			if levels == nil {
				return nil, nil, fmt.Errorf("reads index %s, and the basis has no index scenarios", s.IndexName)
			}
			k, err := levels.IndexColumn(s.IndexName)
			if err != nil {
				return nil, nil, err
			}
			dividendYield := s.IndexDividendYield
			if levels.PriceReturns || levels.Constant(k) {
				dividendYield = 0 // the level already omits the fund's income, or is a valuation's flat index (0% return)
			}
			if s.Method == assumptions.FIAMonthlySum {
				index = MonthlySumReturns{Levels: levels, Column: k, MonthlyCap: s.MonthlyCap, Current: current, ToDate: soFar, DividendYield: dividendYield}
			} else {
				index = ScenarioIndexReturns{Levels: levels, Column: k, Method: IndexAveraging(s.IndexMeasure), ToDate: soFar, DividendYield: dividendYield, Average: avg}
			}
		default:
			index = SpecifiedIndexReturns{ByPolicyYear: s.IndexReturns}
		}
	}
	formula := IndexFormula{Terms: terms, Index: index, Cap: s.Cap, Participation: s.Participation, Spread: s.Spread, SpreadFirst: s.SpreadFirst, Floor: s.Floor, Renewal: renewal}
	if err := checkSpreadOrder(s, current); err != nil {
		return nil, nil, err
	}
	switch s.Method {
	case assumptions.FIACap:
		if current != nil && *current < s.Floor {
			return nil, nil, fmt.Errorf("current cap %v is below the floor %v", *current, s.Floor)
		}
		return CapCredit{IndexFormula: formula, Current: current}, index, nil
	case assumptions.FIAParticipation:
		return ParticipationCredit{IndexFormula: formula, Current: current}, index, nil
	case assumptions.FIASpread:
		return SpreadCredit{IndexFormula: formula, Current: current}, index, nil
	case assumptions.FIATrigger:
		return TriggerCredit{Terms: terms, Index: index, Rate: s.TriggerRate, Level: s.TriggerLevel, Floor: s.Floor, Current: current}, index, nil
	case assumptions.FIAMonthlySum:
		return MonthlySumCredit{Terms: terms, Index: index, Floor: s.Floor}, index, nil
	case assumptions.FIASpecified:
		return SpecifiedCredit{Terms: terms, Credit: s.Credit, Floor: s.Floor, Current: current, Budget: renewal}, nil, nil
	case assumptions.FIAFixed:
		return DeclaredCredit{ByPolicyYear: s.DeclaredRate.ByPolicyYear, Source: s.DeclaredRate.Source, Floor: s.Floor, Ceiling: s.Ceiling, Current: current}, nil, nil
	}
	return nil, nil, fmt.Errorf("method %q is not known", s.Method)
}

// checkSpreadOrder fails a current-rate override that makes the order of
// the spread and the participation matter in a strategy whose basis did not
// say it (spread_applies), its own participation being 1 or spread 0.
func checkSpreadOrder(s *assumptions.PolicyFIAStrategy, current *float64) error {
	if current == nil || s.SpreadOrderGiven {
		return nil
	}
	nonzero := func(xs []float64, unit float64) bool {
		return slices.ContainsFunc(xs, func(x float64) bool { return x != unit })
	}
	switch {
	case s.Method == assumptions.FIAParticipation && *current != 1 && nonzero(s.Spread, 0):
		return fmt.Errorf("current participation %v with a spread: the order matters, so give the strategy's spread_applies in the basis", *current)
	case s.Method == assumptions.FIASpread && *current != 0 && nonzero(s.Participation, 1):
		return fmt.Errorf("current spread %v with a participation rate other than 1: the order matters, so give the strategy's spread_applies in the basis", *current)
	}
	return nil
}

// projectFIA projects a fixed indexed annuity into cf. mp.DurationMonths
// is set.
func (e *Engine) projectFIA(mp ModelPoint, pb *assumptions.PolicyBasis, cf *CashFlows) (Summary, error) {
	const key = "fixed_indexed_annuity"
	fia := pb.FixedIndexedAnnuity
	if fia == nil {
		return Summary{}, fmt.Errorf("%s: product fia needs %s", mp.ID, key)
	}
	if err := checkPremiumType(mp, fia.PremiumType, key); err != nil {
		return Summary{}, err
	}
	dur, elapsed, err := termElapsed(&mp)
	if err != nil {
		return Summary{}, err
	}
	avb := deferredBasis(&fia.Terms, fia.PartialWithdrawal, fia.PartialWithdrawalIndex, fia.RiderFee, pb.MaturityAge, e.tau)
	e.runSettings(&avb)
	if avb.LivingBenefit, err = newGLWBFor(&mp, e.policyOf(&mp), fia.GLWB, &fia.ContractTerms, key, &avb, e.n); err != nil {
		return Summary{}, err
	}
	setGLWBRoll(avb.LivingBenefit, e.rollAt)
	alloc, err := fiaAllocation(&mp, key, fia.DefaultPremiumAllocation)
	if err != nil {
		return Summary{}, err
	}
	set, err := buildStrategies(&mp, fia, strategyInputs{key: key, names: mp.FIA.Strategies, values: mp.FIA.Values, alloc: alloc,
		dur: dur, elapsed: elapsed, dynamicLapse: pb.Lapse.Dynamic != nil, pricing: e.renewal, offset: e.monthOffset, rollAt: e.rollAt}, &avb)
	if err != nil {
		return Summary{}, err
	}
	mva := fia.MVA
	if mva != nil && mva.ReferenceRate == nil {
		mva = nil // no fixed account or explicit reference rate
	}
	cvb := deferredCashValues(&fia.Terms, fia.SurrenderCharge, fia.FreeWithdrawal, mva)
	d := deferredTerms{terms: &fia.Terms, key: key, db: DBLevel}
	var sum Summary
	err = e.projectGLWBCell(&mp, pb, d, &avb, cvb, set.values, cf, &set, &sum)
	noteIgnoredRollUpYears(avb.LivingBenefit, &mp, &sum)
	if reader, ok := e.reserves.(interface{ WantsIndexedValuation() bool }); ok && reader.WantsIndexedValuation() {
		indexed := e.indexedValuation(&mp, fia, pb.MaturityAge, &set, &avb)
		indexed.GLWB = sum.Deferred.GLWB
		sum.Deferred = indexed
	}
	return sum, err
}

// indexedValuation is an indexed contract's snapshot for a reserve basis
// that values its strategies (DeferredValuation: the contract fia, each
// strategy's terms and its index return over the term in progress, from
// observed history only): an FIA's (us_stat AG 35) and an IUL's (us_stat
// AG 36).
func (e *Engine) indexedValuation(mp *ModelPoint, fia *assumptions.PolicyFIA, maturityAge int, set *strategySet, avb *AccountValueBasis) DeferredValuation {
	ctx := CreditingContext{DurationMonths: mp.DurationMonths, Months: e.n, Rates: avb.InterestRates, Scenario: avb.Scenario}
	dur, terms, indexes := mp.DurationMonths, set.terms, set.indexes
	snapshot := DeferredValuation{FIA: fia, Timing: e.tau, MaturityAge: maturityAge, IndexTerms: terms,
		IndexProgress: func(i, m int) (float64, error) {
			it := terms[i]
			start := dur + m - mod(dur+m-it.Start, it.Months)
			if start == dur+m {
				return 0, nil
			}
			return indexes[i].TermReturn(ctx, max(start-dur, 0), m, max(start, 0)/12+1)
		}}
	for _, source := range indexes {
		switch x := source.(type) {
		case FixedGrowthReturns:
			if x.Method != MonthlyAverage {
				continue
			}
		case ScenarioIndexReturns:
			if x.Method != MonthlyAverage {
				continue
			}
		default:
			continue
		}
		snapshot.IndexAverageProgress = func(i, m int) (IndexAverageProgress, error) {
			it := terms[i]
			start := dur + m - mod(dur+m-it.Start, it.Months)
			return indexAverageProgress(indexes[i], ctx, max(start-dur, 0), m, max(start, 0)/12+1)
		}
		break
	}
	return snapshot
}

// fiaAllocation is an FIA or IUL record's share of each premium per
// strategy, in this order: its strategy_premium_allocation; else, when any
// strategy value is non-zero, the values' shares; else the basis'
// default_premium_allocation (def, of the block at key) mapped onto its
// strategies; else equal shares. It applies to the single premium and every
// flexible premium.
func fiaAllocation(mp *ModelPoint, key string, def []assumptions.StrategyShare) ([]float64, error) {
	f := &mp.FIA
	switch {
	case f.PremiumAllocation != nil:
		return f.PremiumAllocation, nil
	case len(def) == 0 || slices.ContainsFunc(f.Values, func(v float64) bool { return v != 0 }):
		return fiaShares(f.Values), nil
	}
	return mapAllocation(mp.ID, key, f.Strategies, def)
}

// UsedStrategies are the strategies of an FIA or IUL record its projection
// holds or puts funds in: a value at the projection start, or a share of
// its premiums as fiaAllocation resolves it (iulStrategies' default
// allocation for an IUL record holding none yet). def is the block's
// default premium allocation for the record's policy, called only when the
// record's allocation falls to it. No other step moves funds into a
// strategy: fixed_first moves them only to an index strategy already
// holding or receiving them, and accounts are not otherwise rebalanced. ok
// is false when the allocation does not resolve (its projection says why).
func (mp *ModelPoint) UsedStrategies(def func() ([]assumptions.StrategyShare, error)) (used []string, ok bool) {
	f := &mp.FIA
	usesDefault := f.PremiumAllocation == nil && !slices.ContainsFunc(f.Values, func(v float64) bool { return v != 0 })
	var shares []assumptions.StrategyShare
	if usesDefault {
		var err error
		if shares, err = def(); err != nil {
			return nil, false
		}
	}
	if len(f.Strategies) == 0 {
		for _, s := range shares {
			if s.Share > 0 {
				used = append(used, s.Name)
			}
		}
		return used, len(shares) > 0
	}
	alloc, err := fiaAllocation(mp, "", shares)
	if err != nil {
		return nil, false
	}
	for i, name := range f.Strategies {
		if i < len(f.Values) && f.Values[i] != 0 || i < len(alloc) && alloc[i] > 0 {
			used = append(used, name)
		}
	}
	return used, true
}

// termElapsed is an FIA or IUL record's months since issue and months of
// the crediting term in progress already run at the projection start (its
// term_months_elapsed, by default the months since issue).
func termElapsed(mp *ModelPoint) (dur, elapsed int, err error) {
	dur, elapsed = mp.DurationMonths, mp.DurationMonths
	if p := mp.FIA.TermMonthsElapsed; p != nil {
		if elapsed = *p; elapsed > dur || elapsed%12 != dur%12 {
			return 0, 0, fmt.Errorf("%s: term_months_elapsed %d must be at most the %d months since issue, and a whole number of years less (terms start on policy anniversaries)", mp.ID, elapsed, dur)
		}
	}
	return dur, elapsed, nil
}

// strategyInputs are what differs between the products that hold index
// strategies (FIA, IUL) in building them (buildStrategies).
type strategyInputs struct {
	key           string    // the block holding the strategies, for the errors
	names         []string  // the strategies held, in order
	values, alloc []float64 // each one's value per policy at the projection start, and share of new premiums
	dur, elapsed  int       // termElapsed's
	replace       bool      // the strategies replace avb's accounts (IUL: UL's fixed account)
	dynamicLapse  bool      // the basis has dynamic lapse, which needs a fixed strategy
	// pricing and offset are the engine's for renewals (renewalSolver).
	pricing *renewalPricing
	offset  int
	rollAt  int // only a rolled projection retains the committed term result
}

// strategySet is a contract's strategies as built (buildStrategies), for
// its projection and writeStrategies.
type strategySet struct {
	values  map[string]float64 // each account's value per policy at the projection start, by name
	strats  []*assumptions.PolicyFIAStrategy
	terms   []IndexTerms
	indexes []IndexReturnSource
	shares  []float64 // each strategy's share of the account value at the projection start
	alloc   []float64 // each strategy's share of new premiums
	// renewals are each strategy's renewal solver (nil entries for none);
	// nil when no strategy has one.
	renewals []*renewalSolver
	// hedge is the strategies' hedge (hedge.go); nil with the basis' hedge
	// off.
	hedge *hedgeStep
}

// buildStrategies adds a contract's strategies to avb as accounts, in
// order: an index strategy an indexed account credited at each term end
// (fiaTerms, fiaCrediting), a fixed strategy a fixed account. fia holds the
// basis' strategies.
func buildStrategies(mp *ModelPoint, fia *assumptions.PolicyFIA, in strategyInputs, avb *AccountValueBasis) (strategySet, error) {
	if in.replace {
		avb.Accounts = nil
	}
	n := len(in.names)
	set := strategySet{values: make(map[string]float64, n), strats: make([]*assumptions.PolicyFIAStrategy, n),
		terms: make([]IndexTerms, n), indexes: make([]IndexReturnSource, n), shares: fiaShares(in.values), alloc: in.alloc,
		hedge: newHedgeStep(fia.Hedge)}
	hasFixed := false
	for i, name := range in.names {
		s, ok := fia.Strategy(name)
		if !ok {
			return strategySet{}, unknownStrategy(mp.ID, name, in.key, strategyNames(fia.FixedIndexedAnnuity.Strategies))
		}
		var current *float64
		if len(mp.FIA.CurrentRates) > 0 {
			if current = mp.FIA.CurrentRates[i]; current != nil {
				if err := checkCurrentRate(mp.ID, s.FIAStrategy, *current); err != nil {
					return strategySet{}, err
				}
			}
		}
		a := Account{Name: name, Kind: FixedAccount, PremiumAllocation: in.alloc[i]}
		if s.Method.Indexed() {
			set.terms[i] = fiaTerms(s.TermMonths, in.dur, in.elapsed)
			a.Kind, a.CreditingMonths, a.CreditingStart = IndexedAccount, s.TermMonths, set.terms[i].Start
		} else {
			hasFixed = true
		}
		toDate, err := mp.FIA.returnToDate(mp.ID, i, s, set.terms[i], in.dur)
		if err != nil {
			return strategySet{}, err
		}
		avg, err := mp.FIA.averageToDate(mp.ID, i, s, set.terms[i], in.dur)
		if err != nil {
			return strategySet{}, err
		}
		rs := newRenewalSolver(s, in.pricing, in.offset, current != nil)
		if rs != nil {
			rs.snapshot = newRenewalSnapshot(in.rollAt, in.dur, set.terms[i])
			if set.renewals == nil {
				set.renewals = make([]*renewalSolver, n)
			}
			set.renewals[i] = rs
		}
		if a.Crediting, set.indexes[i], err = fiaCreditingFrom(s, set.terms[i], current, toDate, avg, fia.IndexLevels, rs); err != nil {
			return strategySet{}, fmt.Errorf("%s: strategy %s: %w", mp.ID, name, err)
		}
		avb.Accounts = append(avb.Accounts, a)
		set.values[name], set.strats[i] = in.values[i], s
	}
	if in.dynamicLapse && !hasFixed {
		return strategySet{}, noFixedStrategy(mp.ID)
	}
	return set, nil
}

// allocationTolerance is how far a premium allocation may sum from 1.
const allocationTolerance = 1e-9

// checkAllocation checks a record's strategy_premium_allocation against
// its strategies: one non-negative share each, summing to 1. A nil
// allocation is fine.
func checkAllocation(id string, strategies []string, alloc []float64) error {
	if alloc == nil {
		return nil
	}
	if len(alloc) != len(strategies) {
		return fieldErr(fmt.Errorf("%s: %d strategy_premium_allocation shares for %d strategies; give one share per strategy", id, len(alloc), len(strategies)), "strategy_premium_allocation", "strategies")
	}
	sum := 0.0
	for i, x := range alloc {
		if yamlx.NonNegative("", x) != nil { // the message only when the check fails
			return fieldErr(yamlx.NonNegative(fmt.Sprintf("%s: strategy_premium_allocation for %s", id, strategies[i]), x), "strategy_premium_allocation")
		}
		sum += x
	}
	if math.Abs(sum-1) > allocationTolerance {
		return fieldErr(fmt.Errorf("%s: strategy_premium_allocation sums to %v, not 1", id, sum), "strategy_premium_allocation")
	}
	return nil
}

// mapAllocation maps a basis' default premium allocation (by strategy
// name, at key) onto a record's strategies, in the record's order. A
// strategy the record holds that the default does not name is an error;
// names the record does not hold are ignored.
func mapAllocation(id, key string, strategies []string, def []assumptions.StrategyShare) ([]float64, error) {
	out := make([]float64, len(strategies))
	for i, name := range strategies {
		j := slices.IndexFunc(def, func(s assumptions.StrategyShare) bool { return s.Name == name })
		if j < 0 {
			named := make([]string, len(def))
			for k, s := range def {
				named[k] = s.Name
			}
			return nil, fieldErr(fmt.Errorf("%s: strategy %s is not in %s.default_premium_allocation (it names %s); give the record a strategy_premium_allocation, or name %s in the default",
				id, name, key, strings.Join(named, ", "), name), "strategies", "strategy_premium_allocation")
		}
		out[i] = def[j].Share
	}
	return out, nil
}

// writeStrategies writes a contract's strategy results (fiaFlows) into cf
// from its projection, and their option budget's PV into sum.
func (e *Engine) writeStrategies(cf *CashFlows, sum *Summary, mp *ModelPoint, res *CashValueResult, avb *AccountValueBasis, set *strategySet) error {
	ctx := CreditingContext{DurationMonths: mp.DurationMonths, Months: e.n, Rates: avb.InterestRates, Scenario: avb.Scenario, EarnedPath: avb.EarnedPath}
	if err := e.fiaFlows(cf, &res.AccountValue, ctx, set); err != nil {
		return fmt.Errorf("%s: %w", mp.ID, err)
	}
	if e.rollAt > 0 { // a rolled snapshot's strategies at the start of month rollAt
		writeRolledStrategies(cf, mp, set, res.AccountValue.Flows.Accounts, ctx, e.rollAt)
	}
	sum.PVOptionBudget = cf.FIA.PVOptionBudget
	sum.ModelPoint.FIA.PremiumAllocation = set.alloc // as resolved: the summary reports it for a new issue
	return nil
}

// fiaFlows writes cf.FIA from the account value projection: each
// strategy's account, index credits and term returns, the option budget at
// each term start, and a renewal's solved terms.
func (e *Engine) fiaFlows(cf *CashFlows, av *AccountValueResult, ctx CreditingContext, set *strategySet) error {
	strats, terms, indexes, shares := set.strats, set.terms, set.indexes, set.shares
	n := e.n
	out := &FIAFlows{Hedge: set.hedge.flows(n)}
	fiaFlowCols.alloc(out, n)
	f := &av.Flows
	mp := &av.Contract.ModelPoint
	disc := cf.discountAt(cf.Timing.Premiums)
	for i, s := range strats {
		a := &f.Accounts[i]
		sf := newFIAStrategyFlows(s.Name, s.Method, shares[i], n)
		copy(sf.AV, a.AVEnd)
		copy(sf.CreditedRate, a.CreditedRate)
		if s.Method.Indexed() { // its interest, less any account value bonus (IUL), is its credits
			for t := range n {
				sf.IndexCredit[t] = a.Interest[t] - a.AVBonus[t]
				out.IndexCredits[t] += sf.IndexCredit[t]
			}
		}
		if index := indexes[i]; index != nil {
			r, err := TermReturns(ctx, terms[i], index)
			if err != nil {
				return fmt.Errorf("strategy %s: %w", s.Name, err)
			}
			copy(sf.TermReturn, r)
		}
		var rs *renewalSolver
		if set.renewals != nil {
			rs = set.renewals[i]
		}
		if rs != nil {
			if err := rs.flows(&sf, a, ctx, terms[i], out.OptionBudget); err != nil {
				return fmt.Errorf("strategy %s: %w", s.Name, err)
			}
		} else if s.Method.Indexed() && len(s.OptionBudget) > 0 {
			for t := range n {
				dur := mp.DurationMonths + t
				if !terms[i].startsAt(dur) {
					continue
				}
				sf.OptionBudget[t] = s.OptionBudget.At(dur/12+1) * termStartValue(a, t)
				out.OptionBudget[t] += sf.OptionBudget[t]
			}
		}
		set.hedge.strategy(&sf, a, s, terms[i], mp.DurationMonths, out.Hedge)
		out.Strategies = append(out.Strategies, sf)
	}
	for t := range n {
		out.PVOptionBudget += out.OptionBudget[t] * disc[t]
	}
	if h := out.Hedge; h != nil {
		for t := range n {
			out.PVHedgeCost += h.Cost[t] * disc[t]
			out.PVHedgePayoff += h.Payoff[t] * disc[t]
		}
	}
	cf.FIA = out
	return nil
}

// termStartValue is a strategy's account value at the start of a term
// starting in month t, all policies: its value at the start of the month
// with the month's premium, less its front-end load, plus its bonus. The
// option budget is a share of it, and the hedge buys its options on it
// (hedge.go).
func termStartValue(a *AccountFlows, t int) float64 {
	return a.AVStart[t] + a.Premiums[t] - a.FrontEndLoads[t] + a.Bonuses[t]
}

// FIAAggregate is the FIA results of a group of policies: totals by month,
// and by strategy name.
type FIAAggregate struct {
	IndexCredits, OptionBudget []float64
	Strategies                 map[string]*FIAStrategyTotals
	PVOptionBudget             float64
	// Hedge is the hedge's cost and payoff (hedge.go), nil when no policy
	// of the group has the hedge; PVHedgeCost and PVHedgePayoff their PVs.
	Hedge                      *HedgeFlows
	PVHedgeCost, PVHedgePayoff float64
}

// fiaAggCols are FIAAggregate's monthly columns (each of Strategies has fiaTotalCols).
var fiaAggCols = colSet[FIAAggregate]{
	{"IndexCredits", func(f *FIAAggregate) *[]float64 { return &f.IndexCredits }, nil},
	{"OptionBudget", func(f *FIAAggregate) *[]float64 { return &f.OptionBudget }, nil},
}

// fiaPairs add a policy's FIA columns into the group's.
var fiaPairs = pairsByName(fiaAggCols, fiaFlowCols)

// FIAStrategyTotals are one strategy's totals by month.
type FIAStrategyTotals struct {
	AV, IndexCredit, OptionBudget []float64
	// Renewal is its solved terms; nil when no policy's strategy has a
	// renewal.
	Renewal *FIARenewalTotals
	// Hedge is its hedge cost and payoff; nil when no policy's strategy is
	// hedged.
	Hedge *HedgeFlows
}

// addRenewal adds a policy's (or a group's, merged) solved terms, made
// on the first.
func (s *FIAStrategyTotals) addRenewal(add func(*FIARenewalTotals)) {
	add(orNew(&s.Renewal, len(s.AV), fiaRenewalTotalCols))
}

// fiaTotalCols are one strategy's monthly totals.
var fiaTotalCols = colSet[FIAStrategyTotals]{
	{"AV", func(f *FIAStrategyTotals) *[]float64 { return &f.AV }, nil},
	{"IndexCredit", func(f *FIAStrategyTotals) *[]float64 { return &f.IndexCredit }, nil},
	{"OptionBudget", func(f *FIAStrategyTotals) *[]float64 { return &f.OptionBudget }, nil},
}

// fiaStrategyPairs add a policy's strategy columns into its strategy's totals.
var fiaStrategyPairs = pairsByName(fiaTotalCols, fiaStrategyCols)

func newFIAAggregate(n int) *FIAAggregate {
	a := &FIAAggregate{Strategies: map[string]*FIAStrategyTotals{}}
	fiaAggCols.alloc(a, n)
	return a
}

func (a *FIAAggregate) strategy(name string) *FIAStrategyTotals {
	s := a.Strategies[name]
	if s == nil {
		s = &FIAStrategyTotals{}
		fiaTotalCols.alloc(s, len(a.IndexCredits))
		a.Strategies[name] = s
	}
	return s
}

// StrategyNames lists the strategies in the aggregate, sorted.
func (a *FIAAggregate) StrategyNames() []string {
	if a == nil {
		return nil
	}
	out := make([]string, 0, len(a.Strategies))
	for k := range a.Strategies {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// addFIA adds a policy's FIA results (none for other products).
func (a *Aggregate) addFIA(cf *CashFlows) {
	f := cf.FIA
	if f == nil {
		return
	}
	if a.FIA == nil {
		a.FIA = newFIAAggregate(a.Len())
	}
	g := a.FIA
	fiaPairs.add(g, f)
	for i := range f.Strategies {
		s := &f.Strategies[i]
		st := g.strategy(s.Name)
		fiaStrategyPairs.add(st, s)
		if s.Renewal != nil {
			st.addRenewal(func(r *FIARenewalTotals) { fiaRenewalPairs.add(r, s.Renewal) })
		}
		if s.Hedge != nil {
			hedgeFlowCols.add(orNew(&st.Hedge, len(st.AV), hedgeFlowCols), s.Hedge)
		}
	}
	g.PVOptionBudget += f.PVOptionBudget
	if f.Hedge != nil {
		hedgeFlowCols.add(orNew(&g.Hedge, len(g.IndexCredits), hedgeFlowCols), f.Hedge)
		g.PVHedgeCost += f.PVHedgeCost
		g.PVHedgePayoff += f.PVHedgePayoff
	}
}

// mergeFIA adds another aggregate's FIA results.
func (a *Aggregate) mergeFIA(o *Aggregate) {
	if o.FIA == nil {
		return
	}
	if a.FIA == nil {
		a.FIA = newFIAAggregate(a.Len())
	}
	g := a.FIA
	fiaAggCols.add(g, o.FIA)
	for _, name := range o.FIA.StrategyNames() {
		st, os := g.strategy(name), o.FIA.Strategies[name]
		fiaTotalCols.add(st, os)
		if os.Renewal != nil {
			st.addRenewal(func(r *FIARenewalTotals) { fiaRenewalTotalCols.add(r, os.Renewal) })
		}
		if os.Hedge != nil {
			hedgeFlowCols.add(orNew(&st.Hedge, len(st.AV), hedgeFlowCols), os.Hedge)
		}
	}
	g.PVOptionBudget += o.FIA.PVOptionBudget
	if o.FIA.Hedge != nil {
		hedgeFlowCols.add(orNew(&g.Hedge, len(g.IndexCredits), hedgeFlowCols), o.FIA.Hedge)
		g.PVHedgeCost += o.FIA.PVHedgeCost
		g.PVHedgePayoff += o.FIA.PVHedgePayoff
	}
}

// fiaShareKey is a cell's strategies and their shares of its account value,
// as text: what decides whether two cells merge in proportion to their
// account values.
// (The returns to date are in fiaKeyOf, compared whether averaged or not.)
func fiaShareKey(f *FIATerms) string {
	var b strings.Builder
	for i, s := range fiaShares(f.Values) {
		b.WriteString(f.Strategies[i] + "=" + strconv.FormatFloat(s, 'g', -1, 64) + "|")
	}
	return b.String()
}

// UsesIndexScenarios reports whether the projection reads the index
// scenarios (an FIA strategy with index: {scenario: ...}), so that its
// results depend on which scenario runs.
func (e *Engine) UsesIndexScenarios() bool {
	levels, _ := e.basis.IndexScenarios()
	return levels != nil
}

// checkBasis checks a record against the line's basis, as it is read
// (InforceReader.SetBasis): a deferred annuity record withdrawing under a
// GLWB needs its minimum cash value when the terms have one
// (checkStartedMinimum); for a product whose feature table entry names
// its strategy block (FIA), the record's strategies must be in the basis,
// and, with dynamic lapse, one of them a fixed strategy. Projection checks
// the same (projectFIA, projectDeferred).
func (mp *ModelPoint) checkBasis(product string, b *assumptions.Basis) error {
	if t := deferredContractTerms(b); t != nil && mp.AccountValue.GLWB.WithdrawalsStarted && mp.AccountValue.MinimumCashValue == nil {
		pct, err := t.MinimumCashValue.PremiumPct.For(mp.Policy()) // the record's minimum
		if err != nil {
			return err
		}
		if err := checkStartedMinimum(mp, pct); err != nil {
			return err
		}
	}
	sb := products[product].strategies // the feature table: FIA's block
	if sb == nil {
		return nil
	}
	fa := sb.of(b)
	if fa == nil {
		return nil
	}
	strats := fa.Strategies
	if bf := fa.BlankFixed(); bf != nil && slices.Contains(mp.FIA.Strategies, bf.Name) {
		strats = append(slices.Clip(strats), *bf) // the blank fixed account (blankStrategies)
	}
	return mp.checkStrategies(sb.key, mp.FIA.Strategies, strats, fa.DefaultPremiumAllocation, b)
}

// checkStrategies is the in-force strategy check FIA (checkBasis) and IUL
// (checkIULBasis) share, against the basis' block at key holding strats
// and the default allocation def: each of names, the strategies the record
// is projected on, must be in the block, and, with dynamic lapse, one of
// them a fixed strategy; a record holding strategies of its own must have
// its current rates on strategies that take one (checkCurrentRates) and a
// premium allocation (fiaAllocation).
func (mp *ModelPoint) checkStrategies(key string, names []string, strats []assumptions.FIAStrategy, def []assumptions.StrategyShare, b *assumptions.Basis) error {
	hasFixed := false
	for _, name := range names {
		i := slices.IndexFunc(strats, func(s assumptions.FIAStrategy) bool { return s.Name == name })
		if i < 0 {
			return unknownStrategy(mp.ID, name, key, strategyNames(strats))
		}
		hasFixed = hasFixed || strats[i].Method == assumptions.FIAFixed
	}
	if !hasFixed {
		if d, err := b.DynamicLapse.For(mp.Policy()); err == nil && d != nil {
			return noFixedStrategy(mp.ID)
		}
	}
	if len(mp.FIA.Strategies) == 0 { // none of its own: nothing more to check
		return nil
	}
	for i, r := range mp.FIA.ReturnsToDate {
		if r == nil || i >= len(mp.FIA.Strategies) {
			continue
		}
		j := slices.IndexFunc(strats, func(s assumptions.FIAStrategy) bool { return s.Name == mp.FIA.Strategies[i] })
		if j >= 0 {
			if err := checkReturnToDate(mp.ID, &strats[j], *r); err != nil {
				return err
			}
		}

	}
	if err := mp.checkCurrentRates(strats); err != nil {
		return err
	}
	_, err := fiaAllocation(mp, key, def)
	return err
}

// deferredContractTerms are a basis' deferred annuity contract terms (its
// account_value or fixed_indexed_annuity block's); nil for other products.
func deferredContractTerms(b *assumptions.Basis) *assumptions.ContractTerms {
	switch {
	case b.AccountValue != nil:
		return &b.AccountValue.ContractTerms
	case b.FixedIndexedAnnuity != nil:
		return &b.FixedIndexedAnnuity.ContractTerms
	}
	return nil
}

// needsStrategies is the error for a record of product holding no
// strategies: the needs check's (needsError).
func needsStrategies(id, product string) error {
	return needsError(id, product, fieldStrategies)
}

// unknownStrategy is the error for a record naming a strategy the basis'
// block at key does not have; have are its strategies' names.
func unknownStrategy(id, name, key string, have []string) error {
	return fieldErr(fmt.Errorf("%s: strategy %s is not in the basis' %s.strategies (%s)", id, name, key, strings.Join(have, ", ")), "strategies")
}

// strategyNames are the names of a basis' strategies, in order.
func strategyNames(have []assumptions.FIAStrategy) []string {
	var names []string
	for _, s := range have {
		names = append(names, s.Name)
	}
	return names
}

// noFixedStrategy is the error for a record with dynamic lapse and no
// fixed strategy.
func noFixedStrategy(id string) error {
	return fieldErr(fmt.Errorf("%s: dynamic lapse compares a fixed strategy's declared rate with the market rate, and the record holds no fixed strategy: add one to its strategies (with a strategy value of 0), or remove dynamic_lapse", id), "strategies")
}

// strategyFields are the in-force fields whose entries line up with the
// strategies by position (the in-force catalog's Aligned group).
var strategyFields = [...]int{fStrategies, fStratValues, fStratRates, fStratToDate, fStratAlloc}

// pairStrategies applies the pairing rules to a record whose layout reads
// its strategy lists from several columns (or as constant lists: an admin
// file's STRAT1_DESC, STRAT1_AMT ... pairs, or one amount column per
// strategy), after the code tables and before the record is built:
//
//  1. a position whose strategy is blank is skipped, its entry removed
//     from every strategy list; one holding a strategy value other than
//     0 rejects the record ("pair k holds 100 with no strategy");
//  2. a strategy whose value is blank holds 0;
//  3. a strategy at two positions is one: the values (and premium
//     allocations) are added into the first, the second removed; two
//     current rates, or two returns to date, that differ reject the
//     record.
//
// A list that does not have one entry per strategy is left as it is, for
// validateFIA's count check.
func pairStrategies(col *record) error {
	if col[fStrategies] == "" {
		return nil
	}
	var lists [len(strategyFields)][]string
	for k, i := range strategyFields {
		if col[i] != "" {
			lists[k] = strings.Split(col[i], "|")
		}
	}
	n := len(lists[0])
	for _, l := range lists {
		if l != nil && len(l) != n {
			return nil
		}
	}
	id := col[fID]
	strats, values, rates, toDate, alloc := lists[0], lists[1], lists[2], lists[3], lists[4]
	num := func(field string, k int, v string) (float64, error) {
		x, err := yamlx.ParseFinite(v)
		if err != nil {
			return 0, fieldErr(fmt.Errorf("%s: %s entry %d %q is not a %s", id, field, k+1, v, yamlx.Number(err)), field)
		}
		return x, nil
	}
	// add puts list[j] into list[i], as numbers.
	add := func(list []string, field string, i, j int) error {
		a, b := strings.TrimSpace(list[i]), strings.TrimSpace(list[j])
		switch {
		case b == "":
			return nil
		case a == "":
			list[i] = b
			return nil
		}
		x, err := num(field, i, a)
		if err != nil {
			return err
		}
		y, err := num(field, j, b)
		if err != nil {
			return err
		}
		list[i] = strconv.FormatFloat(x+y, 'g', -1, 64)
		return nil
	}
	// same keeps list[i] when list[j] is blank or equal to it, takes list[j]
	// when list[i] is blank, and is false when they differ.
	same := func(list []string, field string, i, j int) (bool, error) {
		a, b := strings.TrimSpace(list[i]), strings.TrimSpace(list[j])
		switch {
		case b == "" || a == b:
			return true, nil
		case a == "":
			list[i] = b
			return true, nil
		}
		x, err := num(field, i, a)
		if err != nil {
			return false, err
		}
		y, err := num(field, j, b)
		if err != nil {
			return false, err
		}
		return x == y, nil
	}
	keep := make([]int, 0, n)
	for k := range n {
		name := strings.TrimSpace(strats[k])
		strats[k] = name
		if name == "" {
			if values != nil {
				if v := strings.TrimSpace(values[k]); v != "" {
					if x, err := yamlx.ParseFinite(v); err != nil || x != 0 {
						return fieldErr(fmt.Errorf("%s: pair %d holds %s with no strategy", id, k+1, v), fieldStrategies, fieldStrategyValues)
					}
				}
			}
			continue
		}
		if values != nil && strings.TrimSpace(values[k]) == "" {
			values[k] = "0"
		}
		first := slices.IndexFunc(keep, func(i int) bool { return strats[i] == name })
		if first < 0 {
			keep = append(keep, k)
			continue
		}
		i := keep[first]
		if values != nil {
			if err := add(values, fieldStrategyValues, i, k); err != nil {
				return err
			}
		}
		if alloc != nil {
			if err := add(alloc, fieldStrategyAlloc, i, k); err != nil {
				return err
			}
		}
		for _, c := range []struct {
			list        []string
			field, what string
		}{{rates, fieldStrategyRates, "current rates"}, {toDate, fieldStratToDate, "returns to date"}} {
			if c.list == nil {
				continue
			}
			ok, err := same(c.list, c.field, i, k)
			if err != nil {
				return err
			}
			if !ok {
				return fieldErr(fmt.Errorf("%s: %s appears twice with different %s", id, name, c.what), fieldStrategies, c.field)
			}
		}
	}
	for k, i := range strategyFields {
		if lists[k] == nil {
			continue
		}
		kept := make([]string, len(keep))
		for j, p := range keep {
			kept[j] = lists[k][p]
		}
		col[i] = strings.Join(kept, "|")
	}
	return nil
}
