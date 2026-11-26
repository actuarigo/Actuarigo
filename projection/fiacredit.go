package projection

// Fixed indexed annuity crediting: the Crediting of each kind of FIA
// strategy (fia.go). An index strategy credits only at the end of each of
// its terms (Account.CreditingMonths), the rate for the whole term; a fixed
// strategy credits monthly at an annual declared rate.
//
// Terms. IndexTerms are when a strategy's terms run: every Months from the
// policy month Start (0 counts them from issue), so a term ends at the end
// of the policy month dur where (dur + 1 − Start) is a multiple of Months.
// The term in progress at the projection start ends first; its index
// return is measured from the projection start (month 0), combined with the
// return already earned in the term before it when the in-force record
// gives one (strategy_term_returns_to_date: ScenarioIndexReturns.ToDate,
// MonthlySumReturns.ToDate); else the part of the term before the
// projection start is not modelled. A term with from = 0 is that first
// term.
//
// Index return. A term's index return r comes from an IndexReturnSource:
// the index scenarios (point to point: level at the term end ÷ level at its
// start − 1; or monthly average: the average of the term's monthly levels
// ÷ the level at its start − 1), a fixed index growing at a rate a year
// (FixedGrowthReturns, measured the same ways), or a return specified by
// the policy year the term starts in.
//
// Credit, with every parameter read at the policy year the term starts in
// (vectors by policy year, the last repeating):
//
//	cap, participation, spread:  min(cap, max(floor, participation × r − spread)),
//	                             or with spread_applies: before_participation
//	                             min(cap, max(floor, participation × (r − spread)))
//	                             (no cap when none is given)
//	trigger:                     max(floor, trigger rate) when r ≥ trigger level, else floor
//	monthly sum:                 max(floor, Σ min(monthly cap, monthly move)) over the term
//	specified:                   max(floor, credit), whatever the index does; with a
//	                             renewal budget (OB1) the credit is the term's option
//	                             budget (renewal.go's, read at the term's start),
//	                             grown over the term at the scenario's rate for the
//	                             term's length (OB2, renewal.go budgetGrowth)
//	fixed:                       max(floor, declared rate), an annual rate credited monthly,
//	                             set at each policy anniversary
//
// Credit multiplier. An index strategy's credit_multiplier_by_policy_year
// multiplies each term's credit, as the method gives it (after the cap and
// the floor, so a 0 credit stays 0), by the multiplier of the policy year
// the term starts in: MultipliedCredit. The current-term override never
// replaces it.
//
// Current-term override. Each kind takes the in-force record's current rate
// (Current) for the first term ending in the projection (for fixed, the
// rest of the policy year in progress) in place of its override parameter:
// the cap, participation or spread for those methods, the trigger rate, the
// monthly cap, the credit, or the declared rate. Later terms read the basis.

import (
	"errors"
	"fmt"
	"math"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/scenarios"
)

// IndexTerms are when an index strategy's crediting terms run.
type IndexTerms struct {
	Months int // the term (12 for annual)
	Start  int // a policy month at which a term starts; terms run every Months from it
}

// mod is x modulo m, in [0, m).
func mod(x, m int) int { return (x%m + m) % m }

// endsAt reports whether a term ends at the end of policy month dur.
func (it IndexTerms) endsAt(dur int) bool { return mod(dur+1-it.Start, it.Months) == 0 }

// startsAt reports whether a term starts at the start of policy month dur.
func (it IndexTerms) startsAt(dur int) bool { return mod(dur-it.Start, it.Months) == 0 }

func (it IndexTerms) validate() error {
	return yamlx.AtLeastInt("term months", it.Months, 1)
}

// indexTerm is one term ending in the projection.
type indexTerm struct {
	t               int  // the projection month it ends in
	from, to        int  // projection times it is measured over (0 = the projection start)
	startPolicyYear int  // the policy year it starts in
	first           bool // the first term ending in the projection
}

// terms calls f for each term ending in the projection, in order.
func (it IndexTerms) terms(ctx CreditingContext, f func(indexTerm) error) error {
	if err := it.validate(); err != nil {
		return err
	}
	first := true
	for t := 0; t < ctx.Months; t++ {
		dur := ctx.DurationMonths + t
		if !it.endsAt(dur) {
			continue
		}
		start := dur + 1 - it.Months // policy month the term started
		term := indexTerm{t: t, from: max(t+1-it.Months, 0), to: t + 1, startPolicyYear: max(start, 0)/12 + 1, first: first}
		if err := f(term); err != nil {
			return fmt.Errorf("term ending in policy month %d: %w", dur, err)
		}
		first = false
	}
	return nil
}

// IndexReturnSource gives a term's index return.
type IndexReturnSource interface {
	// TermReturn is the index return from projection time from to time to
	// (0 = the projection start, t+1 = the end of projection month t), for
	// a term that starts in startPolicyYear.
	TermReturn(ctx CreditingContext, from, to, startPolicyYear int) (float64, error)
}

// SpecifiedIndexReturns is the index return of each term by the policy year
// it starts in (the last repeats), whatever its length.
type SpecifiedIndexReturns struct{ ByPolicyYear assumptions.RepeatingVector }

func (s SpecifiedIndexReturns) TermReturn(_ CreditingContext, _, _, startPolicyYear int) (float64, error) {
	if len(s.ByPolicyYear) == 0 {
		return 0, errors.New("no specified index returns")
	}
	return s.ByPolicyYear.At(startPolicyYear), nil
}

// IndexAveraging is how a term's index return is measured from the
// monthly levels (a strategy's index.measure).
type IndexAveraging string

const (
	// PointToPoint: level at the term end ÷ level at its start − 1 (also
	// the zero value, "").
	PointToPoint IndexAveraging = "point_to_point"
	// MonthlyAverage: the average of the term's monthly levels, the start
	// level excluded, ÷ the level at its start − 1.
	MonthlyAverage IndexAveraging = "monthly_average"
)

// ScenarioIndexReturns reads an index's levels from the index scenarios,
// in the context's scenario.
type ScenarioIndexReturns struct {
	Levels *scenarios.IndexLevels
	Column int // the index, from IndexLevels.IndexColumn
	Method IndexAveraging
	// ToDate is the point-to-point index return of the term in progress
	// from its start to the projection start: the first term's return is
	// (1 + ToDate) × level(to) ÷ level(0) − 1. 0 is none. It is taken as
	// already net of any dividend yield.
	ToDate float64
	// DividendYield deflates a total-return index: a level k months after
	// the term's start is multiplied by (1 − DividendYield)^(k/12). 0 is
	// none.
	DividendYield float64
	// Average is a monthly average term's average so far, part-way
	// through at the projection start (nil: none): the first term resumes it.
	Average *AverageToDate
}

// AverageToDate is a monthly average term part-way through at the
// projection start: Months levels averaged so far, their sum (each
// deflated by its months from the term's start, as the measure deflates
// them) and the term's starting level, both ÷ the level at the projection
// start (a rolled snapshot's record, VB01_4d). The first term's return
// resumes it: (Sum + Σ level(j) ÷ level(0) × deflator(Months + j)) ÷
// (Months + the term's months left) ÷ Start − 1.
type AverageToDate struct {
	Sum, Start float64
	Months     int
}

func (s ScenarioIndexReturns) TermReturn(ctx CreditingContext, from, to, _ int) (float64, error) {
	if s.Levels == nil {
		return 0, errors.New("no index scenarios")
	}
	switch s.Method {
	case "", PointToPoint:
		r, err := s.Levels.TermReturn(ctx.Scenario, from, to-from, s.Column)
		if s.DividendYield != 0 {
			r = (1+r)*math.Pow(1-s.DividendYield, float64(to-from)/12) - 1
		}
		if from == 0 && s.ToDate != 0 { // the first term ending in the projection: from its own start
			r = (1+s.ToDate)*(1+r) - 1
		}
		return r, err
	case MonthlyAverage:
		if s.ToDate != 0 {
			return 0, errors.New("monthly_average does not take strategy_term_returns_to_date")
		}
		ls, err := s.Levels.TermLevels(ctx.Scenario, from, to-from, s.Column)
		if err != nil {
			return 0, err
		}
		if a := s.Average; a != nil && from == 0 { // the first term, part-way through: its average so far resumed
			sum, f, d := a.Sum*ls[0], 1.0, 1.0
			if s.DividendYield != 0 {
				d = math.Pow(1-s.DividendYield, 1.0/12)
				f = math.Pow(d, float64(a.Months))
			}
			for _, l := range ls[1:] {
				f *= d
				sum += l * f
			}
			return sum/float64(a.Months+len(ls)-1)/(a.Start*ls[0]) - 1, nil
		}
		sum := 0.0
		if s.DividendYield != 0 {
			d, f := math.Pow(1-s.DividendYield, 1.0/12), 1.0
			for _, l := range ls[1:] {
				f *= d
				sum += l * f
			}
		} else {
			for _, l := range ls[1:] {
				sum += l
			}
		}
		return sum/float64(len(ls)-1)/ls[0] - 1, nil
	}
	return 0, fmt.Errorf("index measure %q is not known", s.Method)
}

// MonthlySumReturns is the monthly sum method's index return: the sum over
// a term of each month's index move, level(m) ÷ level(m − 1) − 1, each
// capped at the monthly cap (by the policy year the term starts in;
// Current overrides it for the first term), negative months uncapped.
// ToDate is the capped sum already earned in the term in progress at the
// projection start, added to the first term's. DividendYield deflates a
// total-return index: each month's move is level(m) ÷ level(m − 1) ×
// (1 − DividendYield)^(1/12) − 1, before the cap.
type MonthlySumReturns struct {
	Levels        *scenarios.IndexLevels
	Column        int
	MonthlyCap    assumptions.RepeatingVector
	Current       *float64
	ToDate        float64
	DividendYield float64
}

func (s MonthlySumReturns) TermReturn(ctx CreditingContext, from, to, startPolicyYear int) (float64, error) {
	if s.Levels == nil {
		return 0, errors.New("no index scenarios")
	}
	if len(s.MonthlyCap) == 0 {
		return 0, errors.New("no monthly cap")
	}
	cp, sum := s.MonthlyCap.At(startPolicyYear), 0.0
	if from == 0 { // the first term ending in the projection
		if s.Current != nil {
			cp = *s.Current
		}
		sum = s.ToDate
	}
	ls, err := s.Levels.TermLevels(ctx.Scenario, from, to-from, s.Column)
	if err != nil {
		return 0, err
	}
	if s.DividendYield != 0 {
		d := math.Pow(1-s.DividendYield, 1.0/12)
		for i := 1; i < len(ls); i++ {
			sum += math.Min(cp, ls[i]/ls[i-1]*d-1)
		}
		return sum, nil
	}
	for i := 1; i < len(ls); i++ {
		sum += math.Min(cp, ls[i]/ls[i-1]-1)
	}
	return sum, nil
}

// FixedGrowth is the annual effective growth of a fixed index (index:
// {fixed_growth: g}): its level is (1 + g)^(m/12) m months from the
// projection start, the same in every scenario.
type FixedGrowth float64

// move is the index return over months months.
func (g FixedGrowth) move(months int) float64 {
	return math.Pow(1+float64(g), float64(months)/12) - 1
}

// FixedGrowthReturns measures a fixed index's term return as
// ScenarioIndexReturns measures an index of the index scenarios: point to
// point, (1 + g)^(n/12) − 1 over n months; or monthly average, the average
// of the term's monthly levels ÷ the level at its start − 1. ToDate is the
// point-to-point return of the term in progress from its start to the
// projection start: the first term's return is (1 + ToDate) × (1 + the
// growth over the rest of the term) − 1.
type FixedGrowthReturns struct {
	Growth FixedGrowth
	Method IndexAveraging
	ToDate float64
	// Average is a monthly average term's average so far, as
	// ScenarioIndexReturns' (nil: none).
	Average *AverageToDate
}

func (s FixedGrowthReturns) TermReturn(_ CreditingContext, from, to, _ int) (float64, error) {
	switch s.Method {
	case "", PointToPoint:
		r := s.Growth.move(to - from)
		if from == 0 && s.ToDate != 0 { // the first term ending in the projection: from its own start
			r = (1+s.ToDate)*(1+r) - 1
		}
		return r, nil
	case MonthlyAverage:
		if s.ToDate != 0 {
			return 0, errors.New("monthly_average does not take strategy_term_returns_to_date")
		}
		if to <= from {
			return 0, fmt.Errorf("a term of %d months has no monthly levels", to-from)
		}
		if a := s.Average; a != nil && from == 0 { // the first term, part-way through: its average so far resumed
			sum := a.Sum
			for k := 1; k <= to; k++ {
				sum += 1 + s.Growth.move(k)
			}
			return sum/float64(a.Months+to)/a.Start - 1, nil
		}
		sum := 0.0
		for k := 1; k <= to-from; k++ {
			sum += 1 + s.Growth.move(k)
		}
		return sum/float64(to-from) - 1, nil
	}
	return 0, fmt.Errorf("index measure %q is not known", s.Method)
}

// FixedGrowthMonthlySum is MonthlySumReturns on a fixed index: each month's
// move is (1 + g)^(1/12) − 1, capped at the monthly cap (by the policy year
// the term starts in; Current overrides it for the first term). ToDate is
// the capped sum already earned in the term in progress at the projection
// start, added to the first term's.
type FixedGrowthMonthlySum struct {
	Growth     FixedGrowth
	MonthlyCap assumptions.RepeatingVector
	Current    *float64
	ToDate     float64
}

func (s FixedGrowthMonthlySum) TermReturn(_ CreditingContext, from, to, startPolicyYear int) (float64, error) {
	if len(s.MonthlyCap) == 0 {
		return 0, errors.New("no monthly cap")
	}
	cp, sum := s.MonthlyCap.At(startPolicyYear), 0.0
	if from == 0 { // the first term ending in the projection
		if s.Current != nil {
			cp = *s.Current
		}
		sum = s.ToDate
	}
	move := math.Min(cp, s.Growth.move(1))
	for range to - from {
		sum += move
	}
	return sum, nil
}

// MonthlySumCredit is the monthly sum method: max(Floor, the capped monthly
// sum) at each term end, the floor on the sum only. Index is a
// MonthlySumReturns or a FixedGrowthMonthlySum (its monthly cap and current
// rate are there).
type MonthlySumCredit struct {
	Terms IndexTerms
	Index IndexReturnSource
	Floor float64
}

func (c MonthlySumCredit) Rates(ctx CreditingContext) ([]float64, error) {
	if c.Index == nil {
		return nil, errors.New("no index")
	}
	out := make([]float64, ctx.Months)
	err := c.Terms.terms(ctx, func(term indexTerm) error {
		r, err := c.Index.TermReturn(ctx, term.from, term.to, term.startPolicyYear)
		out[term.t] = math.Max(c.Floor, r)
		return err
	})
	return out, err
}

// TermReturns gives the index return of each term ending in the projection,
// in the month it ends (0 in other months), for reporting.
func TermReturns(ctx CreditingContext, it IndexTerms, src IndexReturnSource) ([]float64, error) {
	out := make([]float64, ctx.Months)
	err := it.terms(ctx, func(term indexTerm) error {
		r, err := src.TermReturn(ctx, term.from, term.to, term.startPolicyYear)
		out[term.t] = r
		return err
	})
	return out, err
}

// IndexFormula is the credit of the cap, participation and spread methods:
// min(Cap, max(Floor, Participation × r − Spread)), or, with SpreadFirst,
// min(Cap, max(Floor, Participation × (r − Spread))), each by the policy
// year the term starts in. Cap nil is none; Participation nil is 1, Spread
// nil 0.
type IndexFormula struct {
	Terms                      IndexTerms
	Index                      IndexReturnSource
	Cap, Participation, Spread assumptions.RepeatingVector
	SpreadFirst                bool
	Floor                      float64
	// Renewal, when set, solves one part of each term starting in the
	// projection (renewal.go); nil keeps every part's schedule.
	Renewal *renewalSolver
}

// rates credits each term; override, when set, replaces the parameters of
// the first term, and reports whether it did.
func (p IndexFormula) rates(ctx CreditingContext, override func(cap *float64, hasCap *bool, par, spread *float64) bool) ([]float64, error) {
	if p.Index == nil {
		return nil, errors.New("no index")
	}
	out := make([]float64, ctx.Months)
	err := p.Terms.terms(ctx, func(term indexTerm) error {
		r, err := p.Index.TermReturn(ctx, term.from, term.to, term.startPolicyYear)
		if err != nil {
			return err
		}
		py := term.startPolicyYear
		hasCap := len(p.Cap) > 0
		cp, par, spread := p.Cap.AtOr(py, 0), p.Participation.AtOr(py, 1), p.Spread.AtOr(py, 0)
		overridden := term.first && override != nil && override(&cp, &hasCap, &par, &spread)
		if start := term.to - p.Terms.Months; p.Renewal != nil && start >= 0 && !overridden {
			rt, err := p.Renewal.term(ctx, start)
			if err != nil {
				return err
			}
			if rt.Solved {
				cp, hasCap, par, spread = rt.Cap, rt.HasCap, rt.Participation, rt.Spread
			}
		}
		c := math.Max(p.Floor, par*r-spread)
		if p.SpreadFirst {
			c = math.Max(p.Floor, par*(r-spread))
		}
		if hasCap {
			if cp < p.Floor {
				return fmt.Errorf("cap %v is below the floor %v", cp, p.Floor)
			}
			c = math.Min(cp, c)
		}
		out[term.t] = c
		return nil
	})
	return out, err
}

// CapCredit is the cap method; Current overrides the cap of the first term.
type CapCredit struct {
	IndexFormula
	Current *float64
}

func (c CapCredit) Rates(ctx CreditingContext) ([]float64, error) {
	return c.rates(ctx, func(cp *float64, hasCap *bool, _, _ *float64) bool {
		if c.Current != nil {
			*cp, *hasCap = *c.Current, true
		}
		return c.Current != nil
	})
}

// ParticipationCredit is the participation method; Current overrides the
// participation rate of the first term.
type ParticipationCredit struct {
	IndexFormula
	Current *float64
}

func (c ParticipationCredit) Rates(ctx CreditingContext) ([]float64, error) {
	return c.rates(ctx, func(_ *float64, _ *bool, par, _ *float64) bool {
		if c.Current != nil {
			*par = *c.Current
		}
		return c.Current != nil
	})
}

// SpreadCredit is the spread method; Current overrides the spread of the
// first term.
type SpreadCredit struct {
	IndexFormula
	Current *float64
}

func (c SpreadCredit) Rates(ctx CreditingContext) ([]float64, error) {
	return c.rates(ctx, func(_ *float64, _ *bool, _, spread *float64) bool {
		if c.Current != nil {
			*spread = *c.Current
		}
		return c.Current != nil
	})
}

// TriggerCredit pays max(Floor, Rate) for a term whose index return is at
// least Level, else Floor; Current overrides the rate of the first term.
type TriggerCredit struct {
	Terms   IndexTerms
	Index   IndexReturnSource
	Rate    assumptions.RepeatingVector // by the policy year the term starts in
	Level   float64
	Floor   float64
	Current *float64
}

func (c TriggerCredit) Rates(ctx CreditingContext) ([]float64, error) {
	if c.Index == nil {
		return nil, errors.New("no index")
	}
	out := make([]float64, ctx.Months)
	err := c.Terms.terms(ctx, func(term indexTerm) error {
		r, err := c.Index.TermReturn(ctx, term.from, term.to, term.startPolicyYear)
		if err != nil {
			return err
		}
		rate := c.Rate.AtOr(term.startPolicyYear, 0)
		if term.first && c.Current != nil {
			rate = *c.Current
		}
		out[term.t] = c.Floor
		if r >= c.Level {
			out[term.t] = math.Max(c.Floor, rate)
		}
		return nil
	})
	return out, err
}

// SpecifiedCredit credits max(Floor, Credit) at each term end, by the
// policy year the term starts in, whatever the index does; Current
// overrides the credit of the first term. With Budget (a renewal with only
// a budget, assumptions.FIAStrategy.CreditsBudget) the credit is the
// term's option budget, grown over the term (budgetGrowth), in place of
// Credit: for a term starting in the projection the budget and growth at
// its start (renewalSolver.term), for the term in progress at the
// projection start those at the projection start by the policy year the
// term started in.
type SpecifiedCredit struct {
	Terms   IndexTerms
	Credit  assumptions.RepeatingVector
	Floor   float64
	Current *float64
	Budget  *renewalSolver
}

func (c SpecifiedCredit) Rates(ctx CreditingContext) ([]float64, error) {
	out := make([]float64, ctx.Months)
	err := c.Terms.terms(ctx, func(term indexTerm) error {
		credit := c.Credit.AtOr(term.startPolicyYear, 0)
		switch {
		case term.first && c.Current != nil:
			credit = *c.Current
		case c.Budget != nil:
			var err error
			if credit, err = c.Budget.creditOf(ctx, term.to-c.Terms.Months, term.startPolicyYear); err != nil {
				return err
			}
		}
		out[term.t] = math.Max(c.Floor, credit)
		return nil
	})
	return out, err
}

// MultipliedCredit is an index strategy's crediting Of, each term's credit
// times the multiplier by the policy year the term starts in (the last
// repeating).
type MultipliedCredit struct {
	Of           Crediting
	Terms        IndexTerms
	ByPolicyYear assumptions.RepeatingVector
}

func (c MultipliedCredit) Rates(ctx CreditingContext) ([]float64, error) {
	out, err := c.Of.Rates(ctx)
	if err != nil {
		return nil, err
	}
	err = c.Terms.terms(ctx, func(term indexTerm) error {
		out[term.t] *= c.ByPolicyYear.At(term.startPolicyYear)
		return nil
	})
	return out, err
}

// DeclaredCredit is a fixed strategy's annual declared rate, credited
// monthly: by policy year, or, with Source, read from the interest rate
// scenario (or for earned_rate: portfolio the asset pool's earned rate in
// the month before) at each policy anniversary (and at the projection
// start), then held between Floor and Ceiling (nil: DefaultDeclaredCeiling,
// 20%), whatever the source. Current, when set, is the rate for the rest of
// the policy year in progress at the projection start.
type DeclaredCredit struct {
	ByPolicyYear assumptions.RepeatingVector
	Source       *scenarios.RateSource
	Floor        float64
	Ceiling      *float64
	Current      *float64
}

func (c DeclaredCredit) Rates(ctx CreditingContext) ([]float64, error) {
	var path []float64
	if c.Source != nil {
		var err error
		if path, err = ratePath(*c.Source, ctx); err != nil {
			return nil, err
		}
	} else if len(c.ByPolicyYear) == 0 {
		return nil, errors.New("no declared rate")
	}
	out := make([]float64, ctx.Months)
	cur := 0.0
	for t := range out {
		dur := ctx.DurationMonths + t
		if t == 0 || dur%12 == 0 { // a rate is declared
			switch {
			case t == 0 && c.Current != nil:
				cur = *c.Current
			case path != nil:
				cur = path[t]
			default:
				cur = c.ByPolicyYear.At(dur/12 + 1)
			}
			ceiling := assumptions.DeclaredCeiling(c.Ceiling)
			cur = math.Min(ceiling, math.Max(c.Floor, cur))
		}
		out[t] = cur
	}
	return out, nil
}

// IndexAverageProgress carries the normalized observed levels and most
// recent level needed to price the remainder of a monthly averaging term.
type IndexAverageProgress struct {
	Months    int
	Sum, Spot float64
}

func indexAverageProgress(source IndexReturnSource, ctx CreditingContext, from, to, year int) (IndexAverageProgress, error) {
	state := IndexAverageProgress{Months: to - from, Spot: 1}
	spotSource := source
	switch x := source.(type) {
	case FixedGrowthReturns:
		x.Method = PointToPoint
		if from == 0 && x.Average != nil {
			state.Months += x.Average.Months
			x.ToDate = 1/x.Average.Start - 1
		}
		spotSource = x
	case ScenarioIndexReturns:
		x.Method = PointToPoint
		if from == 0 && x.Average != nil {
			state.Months += x.Average.Months
			x.ToDate = math.Pow(1-x.DividendYield, float64(x.Average.Months)/12)/x.Average.Start - 1
		}
		spotSource = x
	}
	if state.Months == 0 {
		return state, nil
	}
	average, err := source.TermReturn(ctx, from, to, year)
	if err != nil {
		return state, err
	}
	spot, err := spotSource.TermReturn(ctx, from, to, year)
	if err != nil {
		return state, err
	}
	state.Sum, state.Spot = (1+average)*float64(state.Months), 1+spot
	return state, nil
}
