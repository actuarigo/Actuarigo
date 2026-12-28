package assumptions

import (
	"errors"
	"fmt"
	"slices"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/scenarios"
)

// Renewal solve: an index strategy's renewal block, read with the strategy
// (strategyFile.build) for FIA and IUL alike. At the start of each term
// that starts in the projection, the solved part (the cap, participation
// rate or spread) is set so that the cost of the options hedging the term's
// credit equals the term's option budget, then kept within the guarantee
// and the limit; every other part keeps its schedule. In YAML:
//
//	renewal:
//	  solve: participation           # cap | participation | spread
//	  guaranteed: 0.10               # the contract's limit on the solved part
//	  limit: 1.50                    # optional: the company's other bound
//	  budget: specified              # | {earned_rate: <rate source> | portfolio, target_spread: x} | {rate: <rate source>}
//	  pricing:
//	    volatility: 0.17             # annual, flat
//	    risk_free: {tenor: 1y}       # a rate source
//	    dividend_yield: 0.0          # optional; annual effective, for pricing only
//
// The pricing and the solve are projection/renewal.go's.
//
// On a specified strategy, renewal takes budget alone (creditBudget): the
// strategy credits each term's option budget in place of
// credit_by_policy_year, solves nothing and prices nothing; its Solve is "".

// FIASolve is the part of a strategy's formula its renewal solves.
type FIASolve string

const (
	SolveCap           FIASolve = "cap"
	SolveParticipation FIASolve = "participation"
	SolveSpread        FIASolve = "spread"
)

// BudgetSource is where a renewal's option budget comes from.
type BudgetSource string

const (
	// BudgetSpecified: option_budget_pct_by_policy_year, by the policy year
	// the term starts in.
	BudgetSpecified BudgetSource = "specified"
	// BudgetEarnedRate: an earned rate less a target spread.
	BudgetEarnedRate BudgetSource = "earned_rate"
	// BudgetRate: a rate source, read at the term's start.
	BudgetRate BudgetSource = "rate"
)

// RenewalBudget is a term's option budget source: Rate is the rate
// (BudgetRate) or the earned rate (BudgetEarnedRate), read from the interest
// rate scenario at the term's start, less TargetSpread for an earned rate.
// Whatever its source, the budget is floored at 0.
type RenewalBudget struct {
	Source       BudgetSource
	Rate         scenarios.RateSource
	TargetSpread float64
}

// FIARenewal is a strategy's renewal block. Solve is one value for the
// strategy ("" on a specified strategy crediting its budget, which reads
// Budget only); every other key can vary by policy. Limit's zero Varying is none;
// DividendYield defaults to 0.
type FIARenewal struct {
	Solve                     FIASolve
	Guaranteed, Limit         Varying[float64]
	Budget                    Varying[RenewalBudget]
	Volatility, DividendYield Varying[float64]
	volatilityGiven           bool // the file gives the volatility (blank: 0, not checked)
	RiskFree                  Varying[scenarios.RateSource]
}

// PolicyRenewal is a renewal block resolved for one policy. Limit nil is
// none.
type PolicyRenewal struct {
	*FIARenewal
	Guaranteed                float64
	Limit                     *float64
	Budget                    RenewalBudget
	Volatility, DividendYield float64
	RiskFree                  scenarios.RateSource
}

// For resolves the block for a policy, and checks the guarantee against
// the limit, which may vary together; key names the strategy.
func (r *FIARenewal) For(p Policy, key string) (*PolicyRenewal, error) {
	out := &PolicyRenewal{FIARenewal: r}
	if r.Solve == "" { // a specified strategy crediting its budget: only the budget is read
		var err error
		out.Budget, err = r.Budget.For(p)
		if err != nil {
			return nil, err
		}
		return out, nil
	}
	var errs []error
	get := func(v Varying[float64], dst *float64) {
		x, err := v.For(p)
		*dst = x
		errs = append(errs, err)
	}
	get(r.Guaranteed, &out.Guaranteed)
	get(r.Volatility, &out.Volatility)
	get(r.DividendYield, &out.DividendYield)
	if r.Limit.IsSet() && !r.Limit.asLeftOut(p) { // a rule with no value, or no table row: no limit for its policies
		var x float64
		get(r.Limit, &x)
		out.Limit = &x
	}
	var err error
	out.Budget, err = r.Budget.For(p)
	errs = append(errs, err)
	out.RiskFree, err = r.RiskFree.For(p)
	errs = append(errs, err)
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	if out.Limit != nil {
		if err := r.checkSides(key, out.Guaranteed, *out.Limit); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// checkSides checks the guarantee and the limit are on their sides: a
// guaranteed cap or participation rate at most the limit, a guaranteed
// spread at least it.
func (r *FIARenewal) checkSides(key string, guaranteed, limit float64) error {
	if r.Solve == SolveSpread {
		if guaranteed < limit {
			return fmt.Errorf("%s.renewal: guaranteed %v is below limit %v: a spread's guarantee is its most and the limit its least", key, guaranteed, limit)
		}
		return nil
	}
	if guaranteed > limit {
		return fmt.Errorf("%s.renewal: guaranteed %v is above limit %v: a %s's guarantee is its least and the limit its most", key, guaranteed, limit, r.Solve)
	}
	return nil
}

// The notes the errors about either dividend yield carry, naming the
// other.
const (
	pricingDividendNote = "it prices the options only; index.dividend_yield is the other one, which lowers a total-return index's projected return"
	indexDividendNote   = "it lowers a total-return index's projected return; renewal.pricing.dividend_yield, which prices the options, is the other one"
)

// renewalFile is the renewal block as the file gives it.
type renewalFile struct {
	Solve      *string                     `yaml:"solve"`
	Guaranteed *Varying[float64]           `yaml:"guaranteed" blank:"0" blankclass:"feature" kindby:"method" meaning:"term_months,renewal.solve"`
	Limit      *Varying[float64]           `yaml:"limit" blank:"no limit" blankclass:"feature" kindby:"method" meaning:"term_months,renewal.solve"` // optional; default none
	Budget     *Varying[renewalBudgetFile] `yaml:"budget" kindby:"method" meaning:"term_months"`
	Pricing    *renewalPricingFile         `yaml:"pricing"`
}

// renewalPricingFile is the renewal's pricing block.
type renewalPricingFile struct {
	Volatility    *Varying[float64]          `yaml:"volatility" blank:"0" blankclass:"rate" kindby:"method"`
	RiskFree      *Varying[rateOrSourceFile] `yaml:"risk_free" kindby:"method"`
	DividendYield *Varying[float64]          `yaml:"dividend_yield" blank:"0.0" blankclass:"rate" kindby:"method"` // optional; default 0
}

// renewalBudgetFile is a renewal's budget as the file gives it: specified,
// {earned_rate: <rate source>, target_spread: x} or {rate: <rate source>}.
type renewalBudgetFile struct {
	Specified    bool              `yaml:"-"`
	EarnedRate   *rateOrSourceFile `yaml:"earned_rate"`
	TargetSpread *float64          `yaml:"target_spread" blank:"0" blankclass:"additive"`
	Rate         *rateOrSourceFile `yaml:"rate"`
}

// renewalBudgetKeys is renewalBudgetFile, so UnmarshalYAML can decode a
// mapping into it strictly.
type renewalBudgetKeys renewalBudgetFile

const budgetForms = "specified, {earned_rate: <rate source> or portfolio, target_spread: x} or {rate: <rate source>}"

func (f *renewalBudgetFile) UnmarshalYAML(unmarshal func(any) error) error {
	var word string
	if err := unmarshal(&word); err == nil {
		if word != string(BudgetSpecified) {
			return fmt.Errorf("budget %q: give %s", word, budgetForms)
		}
		*f = renewalBudgetFile{Specified: true}
		return nil
	}
	var m renewalBudgetKeys
	if err := unmarshal(&m); err != nil {
		return err
	}
	*f = renewalBudgetFile(m)
	return nil
}

// build checks the budget, named name in errors.
func (f renewalBudgetFile) build(name string) (RenewalBudget, error) {
	switch {
	case f.Specified:
		return RenewalBudget{Source: BudgetSpecified}, nil
	case f.EarnedRate != nil && f.Rate != nil:
		return RenewalBudget{}, fmt.Errorf("%s: give earned_rate or rate, not both", name)
	case f.EarnedRate != nil:
		s, err := f.EarnedRate.buildEarned(name + ".earned_rate")
		return RenewalBudget{Source: BudgetEarnedRate, Rate: s, TargetSpread: yamlx.DeclaredValue(f, "TargetSpread", f.TargetSpread)}, err // target spread blank: 0
	case f.Rate != nil:
		if f.TargetSpread != nil {
			return RenewalBudget{}, fmt.Errorf("%s.target_spread goes with earned_rate, not rate", name)
		}
		s, _, err := f.Rate.build(name+".rate", false)
		return RenewalBudget{Source: BudgetRate, Rate: s}, err
	}
	return RenewalBudget{Source: BudgetRate, Rate: scenarios.RateSource{Scalar: 1}}, nil // blank: a budget of 0
}

// build checks the renewal block of the strategy s, whose file is sf, in
// the strategy's block b (b.key names it).
func (f *renewalFile) build(b *block, s *FIAStrategy, sf *strategyFile) *FIARenewal {
	rb := &block{key: b.at("renewal")}
	defer func() { b.add(rb.errs...) }()
	r := &FIARenewal{}
	if s.IndexMeasure != "" && s.IndexMeasure != MeasurePointToPoint && s.IndexMeasure != MeasureMonthlyAverage {
		rb.errorf("index.measure %s is not solved: renewal takes %s or %s", s.IndexMeasure, MeasurePointToPoint, MeasureMonthlyAverage)
	}
	switch {
	case f.Solve == nil: // blank: no renewal solve, the strategy's rates hold
		return nil
	default:
		v, err := yamlx.Choice(rb.at("solve"), *f.Solve, string(SolveCap), string(SolveParticipation), string(SolveSpread))
		if err != nil {
			rb.add(err)
			break
		}
		r.Solve = FIASolve(v)
		switch {
		case r.Solve == SolveCap && sf.Cap == nil:
			rb.errorf("solve cap needs the strategy's cap_by_policy_year (the term in progress, and the schedule a record's current rate replaces)")
		case r.Solve == SolveSpread && sf.Spread == nil && sf.SpreadByYear == nil:
			rb.errorf("solve spread needs the strategy's spread or spread_by_policy_year (the term in progress)")
		}
	}
	r.Guaranteed = orNone(rb, f.Guaranteed, "guaranteed", 0)
	r.Limit = given(rb, f.Limit, "limit")
	r.Limit.blankRulesAs(0) // a rule with no value: no limit, never checked as one of 0
	r.Budget = f.budget(b, rb, sf, true)
	if f.Pricing == nil { // blank: every key of it blank
		f.Pricing = &renewalPricingFile{}
	}
	pb := &block{key: rb.at("pricing")}
	r.Volatility = orNone(pb, f.Pricing.Volatility, "volatility", 0) // blank: 0, options priced at their intrinsic value
	r.volatilityGiven = f.Pricing.Volatility != nil
	r.DividendYield = optional(pb, f.Pricing.DividendYield, "dividend_yield", 0.0)
	if f.Pricing.RiskFree == nil { // blank: 0
		r.RiskFree = Flat(scenarios.RateSource{Scalar: 1}).Named(pb.at("risk_free"))
	} else {
		var err error
		r.RiskFree, err = mapVarying(f.Pricing.RiskFree.Named(pb.at("risk_free")), func(x rateOrSourceFile) (scenarios.RateSource, error) {
			s, _, err := x.build(pb.at("risk_free"), false)
			return s, err
		})
		pb.add(err)
	}
	rb.add(pb.errs...)
	return r
}

// creditBudget checks the renewal block of a specified strategy, whose
// file is sf, in the strategy's block b: budget is its only key, and the
// strategy credits the budget at each term end (FIAStrategy.CreditsBudget)
// in place of credit_by_policy_year. It solves nothing, so the renewal's
// Solve is "" and its pricing is not read.
func (f *renewalFile) creditBudget(b *block, sf *strategyFile) *FIARenewal {
	rb := &block{key: b.at("renewal")}
	defer func() { b.add(rb.errs...) }()
	for _, k := range []struct {
		key string
		set bool
	}{{"solve", f.Solve != nil}, {"guaranteed", f.Guaranteed != nil}, {"limit", f.Limit != nil}, {"pricing", f.Pricing != nil}} {
		if k.set {
			rb.errorf("%s is not read: a specified strategy solves nothing; its renewal takes budget only, the option budget it credits", k.key)
		}
	}
	if sf.Credit != nil {
		b.errorf("credit_by_policy_year is not read: renewal.budget gives the credit (the credit is the option budget; remove renewal to credit credit_by_policy_year)")
	}
	// budget: specified with no option_budget_pct_by_policy_year reads that
	// key's blank, a budget of 0: nothing is required (the strategy page
	// writes budget: specified when the credit becomes the budget).
	return &FIARenewal{Budget: f.budget(b, rb, sf, false)}
}

// budget checks the renewal's budget, in the renewal's block rb of the
// strategy's block b, against the strategy's file sf (its
// option_budget_pct_by_policy_year, which budget: specified needs when
// needsSchedule). Blank: a budget of 0.
func (f *renewalFile) budget(b, rb *block, sf *strategyFile, needsSchedule bool) Varying[RenewalBudget] {
	if f.Budget == nil { // blank: a budget of 0
		return Flat(RenewalBudget{Source: BudgetRate, Rate: scenarios.RateSource{Scalar: 1}}).Named(rb.at("budget"))
	}
	out, err := mapVarying(f.Budget.Named(rb.at("budget")), func(x renewalBudgetFile) (RenewalBudget, error) { return x.build(rb.at("budget")) })
	rb.add(err)
	specified := slices.ContainsFunc(out.Values(), func(x RenewalBudget) bool { return x.Source == BudgetSpecified })
	switch {
	case specified && sf.OptionBudget == nil && needsSchedule:
		rb.errorf("budget: specified reads the strategy's option_budget_pct_by_policy_year: give it")
	case !specified && sf.OptionBudget != nil && err == nil:
		b.errorf("option_budget_pct_by_policy_year is not read: renewal.budget gives the budget (use budget: specified to read it)")
	}
	return out
}

// readsInterestScenario reports whether the budget or the risk-free rate
// reads a tenor of the interest rate scenario (false for none).
func (r *FIARenewal) readsInterestScenario() bool {
	if r == nil {
		return false
	}
	for _, b := range r.Budget.Values() {
		if b.Source != BudgetSpecified && b.Rate.ReadsScenario() {
			return true
		}
	}
	return slices.ContainsFunc(r.RiskFree.Values(), scenarios.RateSource.ReadsScenario)
}

// budgetErrs checks the budget's tenors, at key (the renewal's), against
// rates, the interest rate scenarios of the block at blockKey.
func (r *FIARenewal) budgetErrs(blockKey, key string, rates *scenarios.InterestRates) []error {
	return r.Budget.Validate(func(b RenewalBudget) error {
		if b.Source == BudgetSpecified {
			return nil
		}
		return checkTenor(rates, fmt.Sprintf("%s.budget.%s", key, b.Source), b.Rate)
	})
}

// validate checks the renewal's values, at key (the strategy's, naming it),
// against the strategy's floor, and its tenors against rates, the interest
// rate scenarios of the block at blockKey.
func (r *FIARenewal) validate(blockKey, key string, floor float64, rates *scenarios.InterestRates) []error {
	strategy := key
	key += ".renewal"
	if r.Solve == "" { // a specified strategy crediting its budget: nothing else is read
		return r.budgetErrs(blockKey, key, rates)
	}
	var errs []error
	part := yamlx.AboveMinusOne // a cap or spread
	if r.Solve == SolveParticipation {
		part = yamlx.NonNegative
	}
	errs = append(errs, Check(&r.Guaranteed, key+".guaranteed", part)...)
	errs = append(errs, Check(&r.Limit, key+".limit", part)...)
	if r.volatilityGiven { // a volatility given is above 0; blank is 0
		errs = append(errs, Check(&r.Volatility, key+".pricing.volatility", yamlx.Positive)...)
	}
	errs = append(errs, Check(&r.DividendYield, key+".pricing.dividend_yield", func(name string, x float64) error {
		if err := yamlx.NonNegative(name, x); err != nil {
			return fmt.Errorf("%w (%s)", err, pricingDividendNote)
		}
		return nil
	})...)
	errs = append(errs, r.RiskFree.Validate(func(s scenarios.RateSource) error {
		if !s.ReadsScenario() {
			return yamlx.AboveMinusOne(key+".pricing.risk_free", s.Rate)
		}
		return checkTenor(rates, key+".pricing.risk_free", s)
	})...)
	errs = append(errs, r.budgetErrs(blockKey, key, rates)...)
	if r.Solve == SolveCap {
		errs = append(errs, r.Limit.Validate(func(l float64) error {
			if l < floor {
				return fmt.Errorf("%s.limit %v is below the floor %v: a cap's limit must be at least the floor", key, l, floor)
			}
			return nil
		})...)
	}
	// The guarantee against the limit, when one of them is one value (else
	// for each policy, For).
	switch {
	case r.Limit.HasNoValue(): // each policy's, For
	case r.Limit.IsFlat():
		l := r.Limit.Values()[0]
		for _, g := range r.Guaranteed.Values() {
			errs = append(errs, r.checkSides(strategy, g, l))
		}
	case r.Guaranteed.IsFlat():
		g := r.Guaranteed.Values()[0]
		for _, l := range r.Limit.Values() {
			errs = append(errs, r.checkSides(strategy, g, l))
		}
	}
	return errs
}
