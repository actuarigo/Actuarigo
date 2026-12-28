package assumptions

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/scenarios"
)

// FixedIndexedAnnuity holds the contract terms of a fixed indexed annuity
// (FIA): the index strategies its account value can be held in, and the
// terms it shares with an FDA (ContractTerms). A basis with a
// fixed_indexed_annuity block projects every policy as an FIA
// (projection/fia.go). In YAML:
//
//	fixed_indexed_annuity:
//	  premium_type: single
//	  strategies:
//	    - name: SP500_CAP
//	      method: cap
//	      term_months: 12
//	      index: SP500                              # or {name: SP500, measure: monthly_average}
//	      cap_by_policy_year: [0.08, 0.06]
//	      option_budget_pct_by_policy_year: [0.035]
//	    - name: SP500_SUM
//	      method: monthly_sum
//	      term_months: 12
//	      index: SP500
//	      monthly_cap_by_policy_year: [0.025]
//	      option_budget_pct_by_policy_year: [0.03]
//	    - name: FIXED
//	      method: fixed
//	      declared_rate_by_policy_year: [0.03]
//	  default_premium_allocation: {SP500_CAP: 0.4, SP500_SUM: 0.4, FIXED: 0.2}   # optional
//	  surrender_charge_by_policy_year: [0.09, 0.08, 0.07, 0.06, 0.05, 0.04, 0.03]
//	  free_withdrawal: 0.10
//	  minimum_cash_value: {premium_pct: 0.875, rate: 0.01}
//	  rider_fee_pct_of_av: 0.0
//
// Each strategy credits by its method (FIAMethod); its parameters, the
// surrender charges, partial withdrawals, rider fee and the contract's
// numbers (ContractTerms) can vary by policy like any other assumption.
type FixedIndexedAnnuity struct {
	ContractTerms
	// IndexLevels is the index scenario file a strategy with an index
	// reads (the projection's); nil when the loader is handed none. It runs
	// on ContractTerms.Scenario, as the interest rate file does.
	IndexLevels *IndexLevelsFile
	// indexSubset: IndexLevels carries only the indices the run's records
	// use (LoadOptions.IndexSubset), so a strategy's index is not checked
	// against it here.
	indexSubset bool
	Strategies  []FIAStrategy
	// RiderFee is an annual share of the account value charged for riders,
	// beside any GLWB's fee on its benefit base (ContractTerms.GLWB); it
	// can vary by policy (PolicyFIA.RiderFee is a policy's).
	RiderFee Varying[float64]
	// DefaultPremiumAllocation is the premium allocation of a record that
	// gives none and whose strategy values are all 0 (a new sale, or a
	// record holding none yet), in basis
	// strategy order; empty means none (equal shares). A share given per
	// policy (UI03) is 0 here: AllocationPerPolicy has it, and
	// PolicyFIA.DefaultPremiumAllocation is a policy's.
	DefaultPremiumAllocation []StrategyShare
	// AllocationPerPolicy is the default allocation's shares, in its
	// order, when one is given per policy (from_inforce, from_table, a
	// rule list); nil when every share is one number.
	AllocationPerPolicy []ShareRule
	// Hedge is the hedge of the index strategies (hedge.go); the zero value
	// is none. An IUL's is in its Indexed half.
	Hedge Hedge
}

// IndexLevelsFile is a loaded index scenario file.
type IndexLevelsFile = scenarios.IndexLevels

// FIAMethod is how an FIA strategy credits.
type FIAMethod string

const (
	// FIACap: min(cap, max(floor, participation × r − spread)) at each term
	// end, r the term's index return; the in-force current rate is the cap.
	FIACap FIAMethod = "cap"
	// FIAParticipation: the same formula, with an optional cap; the current
	// rate is the participation rate.
	FIAParticipation FIAMethod = "participation"
	// FIASpread: the same formula; the current rate is the spread.
	FIASpread FIAMethod = "spread"
	// FIATrigger: the trigger rate when r ≥ trigger_level, else the floor.
	FIATrigger FIAMethod = "trigger"
	// FIAFixed: a declared rate credited monthly, like an FDA's fixed
	// account.
	FIAFixed FIAMethod = "fixed"
	// FIASpecified: credit_by_policy_year at each term end, whatever the
	// index does.
	FIASpecified FIAMethod = "specified"
	// FIAMonthlySum: max(floor, the sum of the term's monthly index moves,
	// each capped at monthly_cap_by_policy_year); the current rate is the
	// monthly cap.
	FIAMonthlySum FIAMethod = "monthly_sum"
)

var fiaMethods = []FIAMethod{FIACap, FIAParticipation, FIASpread, FIATrigger, FIAFixed, FIASpecified, FIAMonthlySum}

// fiaMethodNames are the methods as text, for Choice.
var fiaMethodNames = func() []string {
	out := make([]string, len(fiaMethods))
	for i, m := range fiaMethods {
		out[i] = string(m)
	}
	return out
}()

// fiaMethodList names the methods, for errors.
var fiaMethodList = yamlx.OrList(fiaMethodNames)

// The measures of an index return (index.measure).
const (
	MeasurePointToPoint   = "point_to_point"
	MeasureMonthlyAverage = "monthly_average"
)

// Formula reports whether the method credits by the cap, participation
// and spread formula (cap, participation, spread).
func (m FIAMethod) Formula() bool { return m == FIACap || m == FIAParticipation || m == FIASpread }

// The values of a strategy's spread_applies.
const (
	SpreadBeforeParticipation = "before_participation"
	SpreadAfterParticipation  = "after_participation"
)

// Indexed reports whether the method credits at term ends (all but fixed).
func (m FIAMethod) Indexed() bool { return m != FIAFixed }

// ReadsIndex reports whether the method credits on an index return.
func (m FIAMethod) ReadsIndex() bool { return m.Indexed() && m != FIASpecified }

// FIAStrategy is one index strategy. Vectors are by policy year (the last
// repeats); an index strategy reads them at the policy year its term starts
// in.
type FIAStrategy struct {
	Name   string
	Method FIAMethod
	// TermMonths is the crediting term of an index strategy (a multiple of
	// 12); 0 for fixed.
	TermMonths int
	// IndexName is the index the strategy reads from the index scenarios
	// (index: NAME, or {name: NAME}); "" when it reads a fixed index
	// (IndexFixedGrowth), IndexReturns, the term's index return by policy
	// year (index: {specified_by_policy_year: ...}), or no index (fixed,
	// specified).
	IndexName    string
	IndexReturns Varying[[]float64]
	// IndexFixedGrowth is the annual effective growth of a fixed index
	// (index: {fixed_growth: g}): its level is (1 + g)^(m/12) m months from
	// the projection start, the same in every scenario. nil when the
	// strategy reads another index.
	IndexFixedGrowth *float64
	// IndexMeasure is how the term's index return is measured from the
	// index scenarios: MeasurePointToPoint (default) or
	// MeasureMonthlyAverage (index: {name: NAME, measure: ...}).
	IndexMeasure string
	// IndexDividendYield is the annual dividend yield taken off a
	// total-return index (index: {name: NAME, dividend_yield: y}): a level
	// k months into the term is deflated by (1 − y)^(k/12). 0 is none (a
	// price index).
	IndexDividendYield float64
	// MonthlyCap is the monthly sum method's cap on each month's move.
	MonthlyCap Varying[[]float64]
	// Cap is the cap on the credit; the zero Varying (no rules) is none.
	// Participation and Spread default to 1 and 0.
	Cap, Participation, Spread Varying[[]float64]
	// SpreadFirst takes the spread off the index return before the
	// participation rate applies (spread_applies: before_participation):
	// participation × (r − spread); else participation × r − spread.
	SpreadFirst bool
	// SpreadOrderGiven is whether the basis gave spread_applies.
	SpreadOrderGiven bool
	// Floor is the least credit (default 0); negative allows a loss.
	Floor float64
	// Ceiling is the most a fixed strategy's declared rate is (ceiling);
	// nil means the default, 20% (account_value.crediting.ceiling's is 1.00).
	Ceiling      *float64
	TriggerRate  Varying[[]float64] // trigger
	TriggerLevel float64            // trigger: the least index return that pays the trigger rate
	DeclaredRate Varying[FIADeclaredRate]
	Credit       Varying[[]float64] // specified
	// OptionBudget is the cost of the options hedging the strategy for one
	// whole term (not a cost a year: a two-year term's budget covers both
	// years), as a share of its account value at the start of the term; the
	// zero Varying is none.
	OptionBudget Varying[[]float64]
	// CreditMultiplier multiplies each term's credit, after the cap and the
	// floor, by the policy year the term starts in (an index strategy
	// only); the zero Varying is none (1).
	CreditMultiplier Varying[[]float64]
	// Renewal solves one part of the formula at each term starting in the
	// projection (cap, participation and spread methods; fiarenewal.go);
	// nil is none: every part keeps its schedule. On a specified strategy
	// it is the option budget the strategy credits (CreditsBudget), with
	// nothing solved.
	Renewal *FIARenewal
	// PerPolicy builds the strategy for a policy when the file gives any of
	// its numbers per policy (UI03, items.go); nil when it gives none. The
	// strategy itself is then built on the leaves' defaults.
	PerPolicy *ItemPolicy[*FIAStrategy]
}

// CreditsBudget reports whether a specified strategy credits its option
// budget (a renewal with only a budget) in place of credit_by_policy_year.
func (s *FIAStrategy) CreditsBudget() bool { return s.Method == FIASpecified && s.Renewal != nil }

// IndexSpecified reports whether an index strategy's index return is
// specified by policy year (index: {specified_by_policy_year: ...}), so it
// has no monthly levels.
func (s *FIAStrategy) IndexSpecified() bool { return s.IndexName == "" && s.IndexFixedGrowth == nil }

// PolicyFIA is the FIA basis resolved for one policy. Terms are its
// contract terms; RiderFee shadows the basis' varying one.
type PolicyFIA struct {
	*FixedIndexedAnnuity
	Terms    PolicyContractTerms
	RiderFee float64
	// DefaultPremiumAllocation is the policy's (it shadows the basis').
	DefaultPremiumAllocation []StrategyShare
	SurrenderCharge          EndingVector
	PartialWithdrawal        RepeatingVector
	PartialWithdrawalIndex   ListIndex // where the policy's months fall in PartialWithdrawal
	FreeWithdrawal           float64
	MVA                      *AVMarketValueAdjustment // nil when the contract has no adjustment
	Strategies               []PolicyFIAStrategy      // in basis order
	GLWB                     *PolicyGLWB              // nil means none
}

// PolicyFIAStrategy is a strategy resolved for one policy. Cap is nil for
// none.
type PolicyFIAStrategy struct {
	*FIAStrategy
	IndexReturns, Cap, Participation, Spread, TriggerRate, Credit, OptionBudget, MonthlyCap RepeatingVector
	CreditMultiplier                                                                        RepeatingVector // nil: none
	DeclaredRate                                                                            FIADeclaredRate
	Renewal                                                                                 *PolicyRenewal // nil: none
}

// Strategy finds a resolved strategy by name.
func (p *PolicyFIA) Strategy(name string) (*PolicyFIAStrategy, bool) {
	for i := range p.Strategies {
		if p.Strategies[i].Name == name {
			return &p.Strategies[i], true
		}
	}
	// The blank fixed account (BlankFixed), held by a record naming no
	// strategy on a basis with no fixed strategy: no key of it varies, so
	// it resolves the same for every policy.
	if s := p.FixedIndexedAnnuity.BlankFixed(); s != nil && s.Name == name {
		r := &PolicyFIAStrategy{}
		if errors.Join(s.forPolicy(Policy{}, r, nil)...) == nil {
			return r, true
		}
	}
	return nil, false
}

// For resolves the basis for a policy.
func (f *FixedIndexedAnnuity) For(p Policy) (*PolicyFIA, error) {
	sc, pw, mva, free, err := f.ContractTerms.For(p)
	g, gerr := f.GLWB.For(p)
	out := &PolicyFIA{FixedIndexedAnnuity: f, SurrenderCharge: sc, PartialWithdrawal: pw, FreeWithdrawal: free, MVA: mva, GLWB: g, DefaultPremiumAllocation: f.DefaultPremiumAllocation,
		PartialWithdrawalIndex: ListIndexFor(f.ContractTerms.PartialWithdrawal, p)}
	terr := f.ContractTerms.resolve(p, &out.Terms)
	var ferr error
	out.RiderFee, ferr = f.RiderFee.For(p)
	var aerr error
	out.DefaultPremiumAllocation, aerr = allocationFor(fiaKey, f.DefaultPremiumAllocation, f.AllocationPerPolicy, p)
	errs := []error{err, gerr, terr, ferr, aerr}
	for i := range f.Strategies {
		out.Strategies = append(out.Strategies, PolicyFIAStrategy{})
		errs = f.Strategies[i].forPolicy(p, &out.Strategies[i], errs)
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	if mva != nil && mva.ReferenceRate == nil {
		for _, strategy := range out.Strategies {
			if strategy.Method == FIAFixed {
				resolved := *mva
				resolved.ReferenceRate = &strategy.FIAStrategy.Floor
				out.MVA = &resolved
				break
			}
		}
	}
	return out, nil
}

// forPolicy resolves the strategy for a policy into r, appending its
// errors to errs.
func (s *FIAStrategy) forPolicy(p Policy, r *PolicyFIAStrategy, errs []error) []error {
	if s.PerPolicy != nil { // numbers per policy: the policy's own strategy
		own, err := s.PerPolicy.For(p)
		if err != nil {
			return append(errs, err)
		}
		s = own
	}
	r.FIAStrategy = s
	for _, v := range []struct {
		src Varying[[]float64]
		dst *RepeatingVector
	}{{s.IndexReturns, &r.IndexReturns}, {s.Cap, &r.Cap}, {s.Participation, &r.Participation}, {s.Spread, &r.Spread},
		{s.TriggerRate, &r.TriggerRate}, {s.Credit, &r.Credit}, {s.OptionBudget, &r.OptionBudget}, {s.MonthlyCap, &r.MonthlyCap},
		{s.CreditMultiplier, &r.CreditMultiplier}} {
		var err error
		*v.dst, err = v.src.For(p)
		errs = append(errs, err)
	}
	if s.Method.Formula() && !s.SpreadOrderGiven && (s.Participation.ReadsInforce() || s.Spread.ReadsInforce()) &&
		slices.ContainsFunc(r.Participation, func(x float64) bool { return x != 1 }) &&
		slices.ContainsFunc(r.Spread, func(x float64) bool { return x != 0 }) {
		// The load-time check (needsSpreadOrder) reads only the file's
		// values; a rate read from the in-force file is checked here.
		errs = append(errs, fmt.Errorf("%s.strategies (%s): the policy %s", fiaKey, s.Name, spreadOrderMessage("")))
	}
	var err error
	r.DeclaredRate, err = s.DeclaredRate.For(p)
	errs = append(errs, err)
	if s.Renewal != nil {
		r.Renewal, err = s.Renewal.For(p, "strategies ("+s.Name+")")
		errs = append(errs, err)
	}
	return errs
}

// BlankFixedName is the name of the fixed account an FIA record naming no
// strategy holds its account value in when the basis has no fixed
// strategy (FixedHome, BlankFixed).
const BlankFixedName = "fixed_account"

// FixedHome is the strategy an FIA record naming no strategy holds all its
// account value in (UI02_2a; decided 2026-11-05): the
// basis' first fixed strategy; with none, the blank fixed account
// (BlankFixed).
func (f *FixedIndexedAnnuity) FixedHome() string {
	for _, s := range f.Strategies {
		if s.Method == FIAFixed {
			return s.Name
		}
	}
	return f.blankFixedName()
}

// blankFixedName is the blank fixed account's name: BlankFixedName, with
// a number added while a strategy of the basis has it; "" when the basis
// has a fixed strategy.
func (f *FixedIndexedAnnuity) blankFixedName() string {
	if f.HasFixed() {
		return ""
	}
	name := BlankFixedName
	for n := 2; f.named(name); n++ {
		name = fmt.Sprintf("%s_%d", BlankFixedName, n)
	}
	return name
}

// named reports whether a strategy of the basis has the name.
func (f *FixedIndexedAnnuity) named(name string) bool {
	for i := range f.Strategies {
		if f.Strategies[i].Name == name {
			return true
		}
	}
	return false
}

// BlankFixed is the fixed account of a basis with no fixed strategy
// (FixedHome): the strategy an entry giving only its name loads as, a
// fixed strategy crediting the blank declared rate, 0. It is not one of
// Strategies: only a record holding it reads it (PolicyFIA.Strategy).
// Nil when the basis has a fixed strategy.
func (f *FixedIndexedAnnuity) BlankFixed() *FIAStrategy {
	name := f.blankFixedName()
	if name == "" {
		return nil
	}
	s, _ := strategyFile{Name: &name}.build(fiaKey + ".strategies")
	return &s
}

// HasFixed reports whether the basis has a fixed strategy.
func (f *FixedIndexedAnnuity) HasFixed() bool {
	for _, s := range f.Strategies {
		if s.Method == FIAFixed {
			return true
		}
	}
	return false
}

// ReadsIndexScenarios reports whether a strategy reads the index scenarios.
func (f *FixedIndexedAnnuity) ReadsIndexScenarios() bool {
	for _, s := range f.Strategies {
		if s.IndexName != "" {
			return true
		}
	}
	return false
}

// ReadsPortfolio reports whether a fixed strategy's declared rate or a
// renewal's option budget is the asset pool's earned rate less a target
// spread (earned_rate: portfolio).
func (f *FixedIndexedAnnuity) ReadsPortfolio() bool {
	for _, s := range f.Strategies {
		for _, d := range s.DeclaredRate.Values() {
			if d.Source != nil && d.Source.Portfolio {
				return true
			}
		}
		if r := s.Renewal; r != nil {
			for _, b := range r.Budget.Values() {
				if b.Source == BudgetEarnedRate && b.Rate.Portfolio {
					return true
				}
			}
		}
	}
	return false
}

// readsInterestScenario reports whether a fixed strategy's declared rate,
// or a renewal's budget or risk-free rate, reads a tenor of the interest
// rate scenario, or a strategy credits its option budget, which grows over
// the term at the scenario's rate whatever its budget (OB2;
// projection/renewal.go budgetGrowth).
func (f *FixedIndexedAnnuity) readsInterestScenario() bool {
	for _, s := range f.Strategies {
		if s.CreditsBudget() {
			return true
		}
		for _, d := range s.DeclaredRate.Values() {
			if d.Source != nil && d.Source.Tenor != "" {
				return true
			}
		}
		if s.Renewal.readsInterestScenario() {
			return true
		}
	}
	return false
}

const fiaKey = "fixed_indexed_annuity"

type fiaFile struct {
	PremiumType *string           `yaml:"premium_type"` // optional; default single
	Strategies  []strategyFile    `yaml:"strategies"`
	RiderFee    *Varying[float64] `yaml:"rider_fee_pct_of_av" blank:"0.0" blankclass:"additive"` // optional; default 0
	Contract    *fiaContractFile  `yaml:"contract"`
	Hedge       *hedgeFile        `yaml:"hedge"` // optional; default none (hedge.go)

	DefaultPremiumAllocation map[string]Varying[float64] `yaml:"default_premium_allocation" blank:"strategy values shares, then equal shares" blankclass:"split"` // optional; default none
}

func (f *fiaFile) terms() *contractTermsFile {
	return f.Contract.terms(&contractTermsFile{PremiumType: f.PremiumType})
}

// fiaContractFile adds the indexed contract's MVA to the shared terms.
type fiaContractFile struct {
	Terms contractFile         `yaml:",inline"`
	MVA   *Varying[fiaMVAFile] `yaml:"market_value_adjustment"`
}

type fiaMVAFile struct {
	Terms         contractMVAFile `yaml:",inline"`
	ReferenceRate *float64        `yaml:"reference_rate" blank:"The fixed account’s guaranteed rate, or no adjustment when there is no fixed account." blankclass:"rate"`
}

func (c *fiaContractFile) terms(t *contractTermsFile) *contractTermsFile {
	c.contract().terms(t)
	if c != nil {
		t.FIAMVA = c.MVA
	}
	return t
}

// contract is the block's shared terms (nil: none given).
func (c *fiaContractFile) contract() *contractFile {
	if c == nil {
		return nil
	}
	return &c.Terms
}

// DefaultDeclaredCeiling is the ceiling on a fixed strategy's declared
// rate when no explicit ceiling is supplied. Validation and crediting share it.
const DefaultDeclaredCeiling = 0.20

// DeclaredCeiling resolves a fixed strategy's explicit or default ceiling.
func DeclaredCeiling(ceiling *float64) float64 {
	if ceiling != nil {
		return *ceiling
	}
	return DefaultDeclaredCeiling
}

// strategyFile is one strategy as the file gives it.
type strategyFile struct {
	Name                *string                 `yaml:"name"`
	Method              *string                 `yaml:"method"`
	TermMonths          *int                    `yaml:"term_months" blank:"12" blankclass:"feature"`
	Index               *indexSourceFile        `yaml:"index"`
	Cap                 *Varying[[]float64]     `yaml:"cap_by_policy_year" blank:"no cap" blankclass:"rate" kindby:"method" meaning:"term_months"`
	Participation       *Varying[float64]       `yaml:"participation" blank:"1" blankclass:"multiplicative" kindby:"method" meaning:"term_months"`
	ParticipationByYear *Varying[[]float64]     `yaml:"participation_by_policy_year" blank:"1" blankclass:"multiplicative" kindby:"method" meaning:"term_months"`
	Spread              *Varying[float64]       `yaml:"spread" blank:"0" blankclass:"additive" kindby:"method" meaning:"term_months,spread_applies"`
	SpreadByYear        *Varying[[]float64]     `yaml:"spread_by_policy_year" blank:"0" blankclass:"additive" kindby:"method" meaning:"term_months,spread_applies"`
	SpreadApplies       *string                 `yaml:"spread_applies"`
	Floor               *float64                `yaml:"floor" blank:"0" blankclass:"rate"`
	Ceiling             *float64                `yaml:"ceiling" blank:"0.20" blankclass:"rate" kindby:"method"` // fixed: optional; default 0.20
	TriggerRate         *Varying[[]float64]     `yaml:"trigger_rate_by_policy_year" blank:"0" blankclass:"rate" kindby:"method" meaning:"term_months"`
	TriggerLevel        *float64                `yaml:"trigger_level" blank:"0" blankclass:"feature" kindby:"method" meaning:"term_months"`
	DeclaredRate        *Varying[yearRatesFile] `yaml:"declared_rate_by_policy_year" blank:"0" blankclass:"rate" kindby:"method"`
	Credit              *Varying[[]float64]     `yaml:"credit_by_policy_year" blank:"0" blankclass:"rate" kindby:"method" meaning:"term_months"`
	OptionBudget        *Varying[[]float64]     `yaml:"option_budget_pct_by_policy_year" blank:"0" blankclass:"feature" kindby:"method" meaning:"term_months"`
	MonthlyCap          *Varying[[]float64]     `yaml:"monthly_cap_by_policy_year" blank:"0" blankclass:"rate" kindby:"method"`
	CreditMultiplier    *Varying[[]float64]     `yaml:"credit_multiplier_by_policy_year" blank:"1" blankclass:"multiplicative" kindby:"method"` // optional, index strategies; default none (1)
	Renewal             *renewalFile            `yaml:"renewal"`                                                                                // optional, cap, participation and spread; default none
	// Reads are the strategy's numbers given per policy ({from_inforce},
	// {from_table}, a rule list: items.go), built again per policy
	// (FIAStrategy.PerPolicy).
	Reads ItemReads `yaml:"-"`
}

// strategyPlain is strategyFile with no decoder of its own, for DecodeItem.
type strategyPlain strategyFile

// UnmarshalYAML reads a strategy, its numbers per policy where the file
// gives them so (items.go).
func (f *strategyFile) UnmarshalYAML(unmarshal func(any) error) error {
	var p strategyPlain
	reads, err := DecodeItem(unmarshal, &p)
	*f = strategyFile(p)
	f.Reads = reads
	return err
}

// indexSourceFile is where an index strategy's index return comes from:
// NAME, an index (a column) of the index scenarios, the shorthand for
// {name: NAME}, which may add a measure ({name: NAME, measure:
// monthly_average}) and a dividend yield ({name: NAME, dividend_yield:
// 0.02}, for a total-return index); {fixed_growth: g}, an index growing at
// g a year in every scenario, which may add a measure; or
// {specified_by_policy_year: [...]}. {scenario: NAME} is the deprecated
// spelling of {name: NAME}.
type indexSourceFile struct {
	Name     *string `yaml:"name"`
	Scenario *string `yaml:"scenario"`
	Measure  *string `yaml:"measure"` // optional; default point_to_point
	// DividendYield deflates a total-return index to a price index, with
	// name only; optional, default 0.
	DividendYield *float64            `yaml:"dividend_yield" blank:"0" blankclass:"rate"`
	Specified     *Varying[[]float64] `yaml:"specified_by_policy_year" blank:"0" blankclass:"feature"`
	// FixedGrowth is a fixed index's annual growth, in place of an index of
	// the index scenarios.
	FixedGrowth *float64 `yaml:"fixed_growth" blank:"0" blankclass:"feature"`
	// mapping is set when the file gave a mapping rather than a name.
	mapping bool
}

// indexSourceKeys is indexSourceFile, so UnmarshalYAML can decode a
// mapping into it strictly.
type indexSourceKeys indexSourceFile

// LeafStruct: the mapping form's numbers (dividend_yield, fixed_growth)
// can be read per policy (blockleaves.go).
func (*indexSourceFile) LeafStruct() {}

// UnmarshalYAML reads index: NAME (a string) or a mapping.
func (x *indexSourceFile) UnmarshalYAML(unmarshal func(any) error) error {
	var name string
	if err := unmarshal(&name); err == nil {
		*x = indexSourceFile{Name: &name}
		return nil
	}
	var m indexSourceKeys
	if err := unmarshal(&m); err != nil {
		return err
	}
	*x = indexSourceFile(m)
	x.mapping = true
	return nil
}

// strategyParam is a strategy key and whether the file gives it.
type strategyParam struct {
	key string
	set bool
}

// fiaMethodKeys are the keys each method takes: required, optional.
var fiaMethodKeys = func() map[FIAMethod]struct{ required, optional []string } {
	out := map[FIAMethod]struct{ required, optional []string }{
		// option_budget_pct_by_policy_year: not required with a renewal
		// (renewalFile.build says when it is)
		FIACap: {[]string{"term_months", "index", "cap_by_policy_year", "option_budget_pct_by_policy_year"},
			[]string{"participation", "participation_by_policy_year", "spread", "spread_by_policy_year", "spread_applies", "floor", "index.measure", "renewal"}},
		// participation or participation_by_policy_year: one is required (build)
		FIAParticipation: {[]string{"term_months", "index", "option_budget_pct_by_policy_year"},
			[]string{"participation", "participation_by_policy_year", "cap_by_policy_year", "spread", "spread_by_policy_year", "spread_applies", "floor", "index.measure", "renewal"}},
		// spread or spread_by_policy_year: one is required (build)
		FIASpread: {[]string{"term_months", "index", "option_budget_pct_by_policy_year"},
			[]string{"spread", "spread_by_policy_year", "spread_applies", "cap_by_policy_year", "participation", "participation_by_policy_year", "floor", "index.measure", "renewal"}},
		FIATrigger:    {[]string{"term_months", "index", "trigger_rate_by_policy_year", "option_budget_pct_by_policy_year"}, []string{"trigger_level", "floor"}},
		FIAFixed:      {[]string{"declared_rate_by_policy_year"}, []string{"floor", "ceiling"}},
		FIASpecified:  {[]string{"term_months", "credit_by_policy_year"}, []string{"option_budget_pct_by_policy_year", "floor", "renewal"}}, // renewal: budget only (renewalFile.creditBudget)
		FIAMonthlySum: {[]string{"term_months", "index", "option_budget_pct_by_policy_year"}, []string{"monthly_cap_by_policy_year", "floor"}},
	}
	for m, k := range out {
		if m.Indexed() { // every index strategy takes a credit multiplier
			k.optional = append(k.optional, "credit_multiplier_by_policy_year")
			out[m] = k
		}
	}
	return out
}()

// FIAMethodKeys are the strategy keys method m takes: required, then
// optional ("index.measure" is the index's measure; renewal takes its
// block's keys). Any other key is an error. The strategy page
// (internal/gui) reads them to drop the keys a new kind does not take.
func FIAMethodKeys(m FIAMethod) (required, optional []string) {
	k := fiaMethodKeys[m]
	return slices.Clone(k.required), slices.Clone(k.optional)
}

// ReadStrategy reads one index strategy from its YAML (a mapping, as a
// strategies list holds it) and checks it as the loader does when it
// builds the block, without the scenario files; key names it in errors.
// The strategy page (internal/gui) reads its values back through it, so
// the line in words it shows is the credit the engine applies.
func ReadStrategy(raw []byte, key string) (*FIAStrategy, error) {
	var f strategyFile
	if err := yamlx.Decode(raw, &f); err != nil {
		return &FIAStrategy{}, fmt.Errorf("%s: %w", key, err)
	}
	s, errs := f.build(key)
	s.PerPolicy = strategyPerPolicy(&FixedIndexedAnnuity{}, f, key, s.Name) // where its numbers per policy are read from
	return &s, errors.Join(errs...)
}

// build checks one strategy, at key (fixed_indexed_annuity.strategies[i]).
func (f strategyFile) build(key string) (FIAStrategy, []error) {
	var s FIAStrategy
	b := &block{key: key}
	switch {
	case f.Name == nil || strings.TrimSpace(*f.Name) == "": // blank: named by its place, strategy_1
		s.Name = "strategy_" + listPlace(key)
		b.key += " (" + s.Name + ")"
	default:
		if err := checkListName(b.key, *f.Name, wordName, wordNameRule); err != nil {
			b.add(err)
			break
		}
		s.Name = *f.Name
		b.key += " (" + s.Name + ")"
	}
	if f.Method == nil { // blank: a fixed rate, itself blank (0)
		fixed := string(FIAFixed)
		f.Method = &fixed
	}
	method, err := yamlx.Choice(b.key+": method", *f.Method, fiaMethodNames...)
	if err != nil {
		return s, append(b.errs, err)
	}
	s.Method = FIAMethod(method)
	m := s.Method
	// The keys each method takes (fiaMethodKeys): required, optional; any
	// other is an error.
	params := []strategyParam{{"term_months", f.TermMonths != nil}, {"index", f.Index != nil}, {"cap_by_policy_year", f.Cap != nil},
		{"participation", f.Participation != nil}, {"participation_by_policy_year", f.ParticipationByYear != nil},
		{"spread", f.Spread != nil}, {"spread_by_policy_year", f.SpreadByYear != nil}, {"spread_applies", f.SpreadApplies != nil}, {"floor", f.Floor != nil},
		{"trigger_rate_by_policy_year", f.TriggerRate != nil}, {"trigger_level", f.TriggerLevel != nil},
		{"declared_rate_by_policy_year", f.DeclaredRate != nil}, {"credit_by_policy_year", f.Credit != nil},
		{"option_budget_pct_by_policy_year", f.OptionBudget != nil}, {"monthly_cap_by_policy_year", f.MonthlyCap != nil},
		{"credit_multiplier_by_policy_year", f.CreditMultiplier != nil},
		{"index.measure", f.Index != nil && f.Index.Measure != nil}, {"renewal", f.Renewal != nil}}
	var keys []modeKey
	for _, p := range params {
		var takes []string
		for _, mm := range fiaMethods {
			if k := fiaMethodKeys[mm]; slices.Contains(k.required, p.key) || slices.Contains(k.optional, p.key) {
				takes = append(takes, string(mm))
			}
		}
		keys = append(keys, modeKey{p.key, p.set, takes})
	}
	b.add(otherModeKeys(b, "method", string(m), keys)...)
	// A key the method reads left blank: term_months 12 (an annual term),
	// the index 0 (it never moves), a rate by policy year none (0), the
	// participation 1 and the spread 0 (as for the other methods).
	if f.TermMonths == nil && slices.Contains(fiaMethodKeys[m].required, "term_months") {
		twelve := 12
		f.TermMonths = &twelve
	}
	if f.Index == nil && slices.Contains(fiaMethodKeys[m].required, "index") {
		zero := 0.0
		f.Index = &indexSourceFile{FixedGrowth: &zero}
	}
	if f.Index != nil && f.Index.FixedGrowth == nil && f.Reads.Has("index.fixed_growth") { // read per policy: given, and 0 for one its read gives none
		x, zero := *f.Index, 0.0
		x.FixedGrowth = &zero
		f.Index = &x
	}
	if f.Participation != nil && f.ParticipationByYear != nil {
		b.errorf("give participation or participation_by_policy_year, not both")
	}
	if f.Spread != nil && f.SpreadByYear != nil {
		b.errorf("give spread or spread_by_policy_year, not both")
	}
	if f.TermMonths != nil && m.Indexed() {
		switch s.TermMonths = *f.TermMonths; {
		case m == FIAMonthlySum && s.TermMonths > 12 && s.TermMonths%12 == 0: // right for another method
			b.errorf("term_months = %d: monthly_sum takes a 12-month term only", s.TermMonths)
		case s.TermMonths < 12 || s.TermMonths%12 != 0:
			b.add(yamlx.Worded(fmt.Sprintf("%s: term_months = %d must be a multiple of 12 (12 for an annual term)", b.key, s.TermMonths), &yamlx.ValueError{Key: b.at("term_months"), Value: s.TermMonths, Rule: "must be a multiple of 12 (12 for an annual term)"}))
		}
	}
	// A rate given once, for every policy year.
	everyYear := func(p *Varying[float64], name string) Varying[[]float64] {
		v, _ := mapVarying(given(b, p, name), func(x float64) ([]float64, error) { return []float64{x}, nil })
		return v
	}
	if f.Index != nil && m.ReadsIndex() {
		x := f.Index
		name := x.Name
		if x.Scenario != nil {
			name = x.Scenario
		}
		switch {
		case x.Name != nil && x.Scenario != nil:
			b.errorf("index: give name, not both name and the deprecated scenario")
		case x.FixedGrowth != nil:
			for _, k := range []struct {
				key string
				set bool
			}{{"name", x.Name != nil}, {"scenario", x.Scenario != nil}, {"specified_by_policy_year", x.Specified != nil}} {
				if k.set {
					b.errorf("index: give fixed_growth or %s, not both", k.key)
				}
			}
			if x.DividendYield != nil {
				b.errorf("index: fixed_growth is already the growth credited on, so it takes no dividend_yield")
			}
			if err := yamlx.AboveMinusOne(b.key+": index.fixed_growth", *x.FixedGrowth); err != nil {
				b.add(yamlx.Worded(err.Error(), &yamlx.ValueError{Key: b.at("index.fixed_growth"), Value: *x.FixedGrowth, Rule: "must be greater than -1"}))
			} else {
				s.IndexFixedGrowth = x.FixedGrowth
			}
		case (name == nil) == (x.Specified == nil):
			b.errorf("index: give the name of an index of the index scenarios (index: SP500), fixed_growth or specified_by_policy_year")
		case name != nil:
			if s.IndexName = strings.TrimSpace(*name); s.IndexName == "" {
				b.errorf("index: name an index of the index scenarios")
			}
		default:
			s.IndexReturns = given(b, x.Specified, "index.specified_by_policy_year")
			if x.Measure != nil {
				b.errorf("index: specified_by_policy_year is the term's return, so it takes no measure")
			}
			if x.DividendYield != nil {
				b.errorf("index: specified_by_policy_year is the term's return, so it takes no dividend_yield")
			}
			if m == FIAMonthlySum {
				b.errorf("index: monthly_sum needs monthly index moves: give an index of the index scenarios or fixed_growth; specified_by_policy_year is a whole term's return")
			}
		}
		if y := x.DividendYield; y != nil && name != nil {
			said, key := b.key+": index.dividend_yield", b.at("index.dividend_yield")
			if err := yamlx.NonNegative(said, *y); err != nil {
				b.add(yamlx.Worded(fmt.Sprintf("%v (%s)", err, indexDividendNote), &yamlx.ValueError{Key: key, Value: *y, Rule: "must not be negative (" + indexDividendNote + ")"}))
			} else if *y >= 1 {
				b.add(yamlx.Worded(fmt.Sprintf("%s = %v must be below 1 (%s)", said, *y, indexDividendNote), &yamlx.ValueError{Key: key, Value: *y, Rule: "must be below 1 (" + indexDividendNote + ")"}))
			} else {
				s.IndexDividendYield = *y
			}
		}
		s.IndexMeasure = MeasurePointToPoint
		if x.Measure != nil && (name != nil || x.FixedGrowth != nil) && m.Formula() {
			if v, err := yamlx.Choice(b.key+": index.measure", *x.Measure, MeasurePointToPoint, MeasureMonthlyAverage); err != nil {
				b.add(err)
			} else {
				s.IndexMeasure = v
			}
		}
	}
	s.MonthlyCap = given(b, f.MonthlyCap, "monthly_cap_by_policy_year")
	s.Cap = given(b, f.Cap, "cap_by_policy_year")
	s.Participation, s.Spread = Flat([]float64{1}), Flat([]float64{0})
	switch {
	case f.ParticipationByYear != nil:
		s.Participation = given(b, f.ParticipationByYear, "participation_by_policy_year")
	case f.Participation != nil:
		s.Participation = everyYear(f.Participation, "participation")
	}
	switch {
	case f.SpreadByYear != nil:
		s.Spread = given(b, f.SpreadByYear, "spread_by_policy_year")
	case f.Spread != nil:
		s.Spread = everyYear(f.Spread, "spread")
	}
	// A record a table has no row for: the rates left out (TB D10).
	s.Participation.setBlank([]float64{1})
	s.Spread.setBlank([]float64{0})
	if f.SpreadApplies != nil && m.Formula() {
		if v, err := yamlx.Choice(b.key+": spread_applies", *f.SpreadApplies, SpreadBeforeParticipation, SpreadAfterParticipation); err != nil {
			b.add(err)
		} else {
			s.SpreadFirst, s.SpreadOrderGiven = v == SpreadBeforeParticipation, true
		}
	}

	s.Floor = yamlx.DeclaredValue(f, "Floor", f.Floor, s.Floor)
	s.Ceiling = f.Ceiling
	if m == FIAFixed && DeclaredCeiling(s.Ceiling) < s.Floor {
		note := ""
		if s.Ceiling == nil {
			note = " (defaulted)"
		}
		b.errorf("ceiling %v%s is below the floor %v", DeclaredCeiling(s.Ceiling), note, s.Floor)
	} else if s.Ceiling != nil && *s.Ceiling < s.Floor {
		b.errorf("ceiling %v is below the floor %v", *s.Ceiling, s.Floor)
	}
	s.TriggerRate = given(b, f.TriggerRate, "trigger_rate_by_policy_year")
	s.TriggerLevel = yamlx.DeclaredValue(f, "TriggerLevel", f.TriggerLevel, s.TriggerLevel)
	s.Credit = given(b, f.Credit, "credit_by_policy_year")
	s.OptionBudget = given(b, f.OptionBudget, "option_budget_pct_by_policy_year")
	s.CreditMultiplier = given(b, f.CreditMultiplier, "credit_multiplier_by_policy_year")
	if f.DeclaredRate != nil {
		var err error
		s.DeclaredRate, err = buildYearRates(*f.DeclaredRate, b.at("declared_rate_by_policy_year"), true)
		b.add(err)
		s.DeclaredRate.blankRulesAs(FIADeclaredRate{ByPolicyYear: RepeatingVector{0}}) // a rule with no value: a rate of 0, as left out
	} else if slices.Contains(fiaMethodKeys[m].required, "declared_rate_by_policy_year") { // blank: a rate of 0
		s.DeclaredRate = Flat(FIADeclaredRate{ByPolicyYear: RepeatingVector{0}}).Named(b.at("declared_rate_by_policy_year"))
	}
	switch {
	case f.Renewal != nil && m.Formula():
		s.Renewal = f.Renewal.build(b, &s, &f)
	case f.Renewal != nil && m == FIASpecified:
		s.Renewal = f.Renewal.creditBudget(b, &f)
	}
	if m.Formula() && f.SpreadApplies == nil && s.needsSpreadOrder() {
		reason := ""
		if s.Renewal != nil {
			reason = " (renewal can change participation or spread)"
		}
		b.errorf("%s", spreadOrderMessage(reason))
	}

	return s, b.errs
}

// strategyPerPolicy is the per-policy build of a strategy whose file gives
// numbers per policy (items.go): the file with the policy's values, built
// and validated as the loader builds and validates the basis' strategy
// (against a's scenario files, read at the call). nil when it gives none.
func strategyPerPolicy(a *FixedIndexedAnnuity, sf strategyFile, at, name string) *ItemPolicy[*FIAStrategy] {
	return NewItemPolicy(at, fmt.Sprintf("%s (%s)", at, name), sf.Reads, func(reads ItemReads, p Policy) (*FIAStrategy, error) {
		ff, err := ReadItem(sf, reads, p)
		if err != nil {
			return nil, err
		}
		s, errs := ff.build(at)
		errs = append(errs, s.validate(at, a.InterestRates, a.IndexLevels, a.indexSubset)...)
		if err := errors.Join(errs...); err != nil {
			return nil, err
		}
		return &s, nil
	})
}

// spreadOrderMessage is the refusal of a participation rate other than 1
// with a spread other than 0 and no spread_applies.
func spreadOrderMessage(reason string) string {
	return fmt.Sprintf("gives a participation rate other than 1 and a spread other than 0, so give spread_applies%s (%s: participation × (r − spread), or %s: participation × r − spread)", reason, SpreadBeforeParticipation, SpreadAfterParticipation)
}

// needsSpreadOrder considers opening schedules and every renewal-controlled
// value. Only solver bounds fixing participation at one or spread at zero
// establish that renewal cannot make that parameter material.
func (s *FIAStrategy) needsSpreadOrder() bool {
	nonunit := anyRateWhere(s.Participation, func(x float64) bool { return x != 1 })
	nonzero := anyRateWhere(s.Spread, func(x float64) bool { return x != 0 })
	if r := s.Renewal; r != nil {
		switch r.Solve {
		case SolveParticipation:
			nonunit = nonunit || !r.Limit.IsSet() || slices.ContainsFunc(r.Guaranteed.Values(), func(x float64) bool { return x != 1 }) || slices.ContainsFunc(r.Limit.Values(), func(x float64) bool { return x != 1 })
		case SolveSpread:
			nonzero = nonzero || slices.ContainsFunc(r.Guaranteed.Values(), func(x float64) bool { return x != 0 }) || slices.ContainsFunc(r.Limit.Values(), func(x float64) bool { return x != 0 })
		}
	}
	return nonunit && nonzero
}

// anyRateWhere reports whether any rate of a vector, in any of its rules, is
// one f picks.
func anyRateWhere(v Varying[[]float64], f func(float64) bool) bool {
	for _, xs := range v.Values() {
		for _, x := range xs {
			if f(x) {
				return true
			}
		}
	}
	return false
}

// checkFloorTimes checks a credit multiplier vector against the floor: a
// term floored at a loss, multiplied, must lose less than the whole account
// value, so floor × multiplier must stay above −1 in every policy year (the
// floor is one value; the multiplier's last value repeats, so each entry
// checks its policy year and, the last, every later one).
func (s *FIAStrategy) checkFloorTimes(key string, mult []float64) error {
	for i, x := range mult {
		if p := s.Floor * x; p <= -1 {
			return fmt.Errorf("%s[%d] = %v times the floor %v is %v, a loss of the whole account value or more for a term starting in policy year %d: give a floor and multiplier whose product is above -1",
				key, i, x, s.Floor, p, i+1)
		}
	}
	return nil
}

// validate checks a strategy's values: rates, the floor against the cap,
// and the index and tenors against the scenario files.
func (s *FIAStrategy) validate(key string, rates *scenarios.InterestRates, levels *scenarios.IndexLevels, subset bool) []error {
	key += " (" + s.Name + ")"
	b := &block{key: key}
	// Every rate is checked with Check (Validate: also a participation or
	// spread read from the in-force file).
	b.add(Check(&s.IndexReturns, key+".index.specified_by_policy_year", yamlx.AboveMinusOnes)...)
	b.add(Check(&s.Cap, key+".cap_by_policy_year", yamlx.AboveMinusOnes)...)
	b.add(Check(&s.Participation, key+".participation", yamlx.NonNegatives)...)
	b.add(Check(&s.Spread, key+".spread", yamlx.AboveMinusOnes)...)
	b.add(Check(&s.TriggerRate, key+".trigger_rate_by_policy_year", yamlx.AboveMinusOnes)...)
	b.add(Check(&s.Credit, key+".credit_by_policy_year", yamlx.AboveMinusOnes)...)
	b.add(Check(&s.MonthlyCap, key+".monthly_cap_by_policy_year", yamlx.NonNegatives)...)
	b.add(Check(&s.CreditMultiplier, key+".credit_multiplier_by_policy_year", yamlx.NonNegatives)...)
	b.add(Check(&s.CreditMultiplier, key+".credit_multiplier_by_policy_year", s.checkFloorTimes)...)
	b.add(Check(&s.OptionBudget, key+".option_budget_pct_by_policy_year", yamlx.Units)...)
	b.add(yamlx.AboveMinusOne(key+".floor", s.Floor))
	if s.Ceiling != nil && !(*s.Ceiling > -1) { // as the floor below it; no label built per policy otherwise
		b.add(yamlx.AboveMinusOne(key+".ceiling", *s.Ceiling))
	}
	for _, xs := range s.Cap.Values() {
		for i, x := range xs {
			if x < s.Floor {
				b.addf("cap_by_policy_year[%d] = %v is below the floor %v", i, x, s.Floor)
			}
		}
	}
	if math.IsNaN(s.TriggerLevel) {
		b.addf("trigger_level must be a number")
	}
	b.add(checkYearRates(&s.DeclaredRate, fiaKey, key+".declared_rate_by_policy_year", rates)...)
	if s.Renewal != nil {
		b.add(s.Renewal.validate(fiaKey, key, s.Floor, rates)...)
	}
	if s.IndexName != "" && !subset {
		switch {
		case levels == nil:
			b.addf("index: reads index %s from the index scenarios, so give %s", s.IndexName, projectionIndexKey)
		default:
			if _, err := levels.IndexColumn(s.IndexName); err != nil {
				b.addf("index: %v", err)
			}
		}
	}
	return b.errs
}

// build checks the block; the scenario file paths are relative to the YAML
// file at base, and src says whether the projection's files are read
// instead.
func (f *fiaFile) build(src *scenarioSource, base string) (*FixedIndexedAnnuity, error) {
	const key = fiaKey
	terms := f.terms()
	ct, errs := terms.build(key)
	b := &block{key: key, errs: errs}
	a := &FixedIndexedAnnuity{ContractTerms: ct, RiderFee: optionalNumber(b, f.RiderFee, "rider_fee_pct_of_av", 0.0), Hedge: f.Hedge.build(b)}
	f.Contract.contract().buildValuationTerms(b, key, &a.ContractTerms)
	names := listNames{}
	for i, sf := range f.Strategies {
		at := fmt.Sprintf("%s.strategies[%d]", key, i)
		s, serrs := sf.build(at)
		b.add(serrs...)
		b.add(names.twice(at, s.Name))
		s.PerPolicy = strategyPerPolicy(a, sf, at, s.Name)
		a.Strategies = append(a.Strategies, s)
	}
	if !a.HasFixed() && slices.ContainsFunc(a.MVA.Values(), func(m *AVMarketValueAdjustment) bool {
		return m != nil && m.ReferenceRate == nil
	}) {
		src.warn("The market value adjustment is zero for contracts with neither a reference rate nor a fixed account.")
	}
	var aerrs []error
	a.DefaultPremiumAllocation, a.AllocationPerPolicy, aerrs = buildAllocation(key, f.DefaultPremiumAllocation, a.Strategies, base)
	b.add(aerrs...)
	if err := errors.Join(b.errs...); err != nil {
		return nil, err
	}
	a.loadScenarios(src)
	if err := a.loadGLWBTables(base, key); err != nil {
		return nil, err
	}
	if err := a.loadMinimumFiles(base, key); err != nil {
		return nil, fmt.Errorf("%s.contract.%w", key, err)
	}
	if p := a.AnnuitizationPurchase; p != nil {
		if err := p.load(base, key+".contract.annuitization_purchase.mortality"); err != nil {
			return nil, fmt.Errorf("%s.contract.annuitization_purchase.mortality: %w", key, err)
		}
	}
	terms.warnGLWB(src, key)
	a.IndexLevels = loadIndexScenarios(src)
	a.indexSubset = src != nil && src.opts.IndexSubset
	for _, sf := range f.Strategies {
		if sf.Index != nil && sf.Index.mapping && sf.Index.Scenario != nil {
			src.warn("%s.strategies[].index: {scenario: NAME} is deprecated: write index: NAME, or {name: NAME} (a column of %s)", key, projectionIndexKey)
			break
		}
	}
	return a, a.validate()
}

// ShareRule is one strategy's share of a default premium allocation given
// per policy (UI03).
type ShareRule struct {
	Name  string
	Share Varying[float64]
}

// buildAllocation is a block's default_premium_allocation (by strategy
// name) in basis strategy order; a name not in strategies is an error.
// Shared by fixed_indexed_annuity and indexed_universal_life. A share may
// be given per policy (Value, In-force, Table, Varies by: a Varying, its
// table relative to the file at base): the shares are then also returned
// as rules (nil when every share is one number), and the flat ones hold 0
// for a share given per policy.
func buildAllocation(key string, byName map[string]Varying[float64], strategies []FIAStrategy, base string) ([]StrategyShare, []ShareRule, []error) {
	var out []StrategyShare
	var rules []ShareRule
	perPolicy := false
	var errs []error
	seen := map[string]bool{}
	for _, s := range strategies { // in basis order
		seen[s.Name] = true
		v, ok := byName[s.Name]
		if !ok {
			continue
		}
		at := fmt.Sprintf("%s.default_premium_allocation: %s", key, s.Name)
		if err := v.loadTable(base); err != nil { // the map is not walked by resolveTables
			errs = append(errs, err)
		}
		byName[s.Name] = v // read: the file's map holds no pending table (PendingTables)
		v = v.Named(at)
		x := 0.0
		if v.IsFlat() && v.fromTable == nil {
			x, _ = v.For(Policy{})
		} else {
			perPolicy = true
		}
		out = append(out, StrategyShare{Name: s.Name, Share: x})
		rules = append(rules, ShareRule{Name: s.Name, Share: v})
	}
	if !perPolicy {
		rules = nil
	}
	for _, name := range slices.Sorted(maps.Keys(byName)) {
		if !seen[name] {
			errs = append(errs, fmt.Errorf("%s.default_premium_allocation: %s is not in strategies", key, name))
		}
	}
	return out, rules, errs
}

// allocationFor is a policy's default premium allocation: the basis'
// (shares), or, when a share is given per policy (rules), each share for
// p, checked as the loader checks the basis'.
func allocationFor(key string, shares []StrategyShare, rules []ShareRule, p Policy) ([]StrategyShare, error) {
	if rules == nil {
		return shares, nil
	}
	out := make([]StrategyShare, len(rules))
	var errs []error
	for i, r := range rules {
		x, err := r.Share.For(p)
		errs = append(errs, err)
		out[i] = StrategyShare{Name: r.Name, Share: x}
	}
	errs = append(errs, checkAllocation(key, out)...)
	return out, errors.Join(errs...)
}

// checkAllocation checks a default premium allocation: non-negative
// shares summing to 1 (when it is given).
func checkAllocation(key string, shares []StrategyShare) []error {
	if len(shares) == 0 {
		return nil
	}
	var errs []error
	sum := 0.0
	for _, s := range shares {
		if err := yamlx.NonNegative(fmt.Sprintf("%s.default_premium_allocation: %s", key, s.Name), s.Share); err != nil {
			errs = append(errs, err)
		}
		sum += s.Share
	}
	if math.Abs(sum-1) > 1e-9 {
		errs = append(errs, fmt.Errorf("%s.default_premium_allocation sums to %v, not 1", key, sum))
	}
	return errs
}

// loadIndexScenarios is the index scenario file a block reads: the one the
// loader is handed (LoadOptions.IndexLevels, the projection's
// projection.scenarios.index, or a valuation's set in its place); nil when
// there is none.
func loadIndexScenarios(src *scenarioSource) *scenarios.IndexLevels {
	if src == nil {
		return nil
	}
	return src.opts.IndexLevels
}

func (a *FixedIndexedAnnuity) validate() error {
	const key = fiaKey
	errs := a.ContractTerms.validate(key)
	for i := range a.Strategies {
		errs = append(errs, a.Strategies[i].validate(fmt.Sprintf("%s.strategies[%d]", key, i), a.InterestRates, a.IndexLevels, a.indexSubset)...)
	}
	errs = append(errs, Check(&a.RiderFee, key+".rider_fee_pct_of_av", yamlx.Unit)...)
	if a.AllocationPerPolicy == nil { // per policy: checked for each (allocationFor)
		errs = append(errs, checkAllocation(key, a.DefaultPremiumAllocation)...)
	}
	ir, il := a.InterestRates, a.IndexLevels
	if ir != nil && (a.Scenario < 1 || a.Scenario > len(ir.Scenarios)) {
		errs = append(errs, fmt.Errorf("%s.scenario %d is not in %s (it has %d)", key, a.Scenario, ir.LayoutFile, len(ir.Scenarios)))
	}
	if il != nil && (a.Scenario < 1 || a.Scenario > len(il.Scenarios)) {
		errs = append(errs, fmt.Errorf("%s.scenario %d is not in %s (it has %d)", key, a.Scenario, il.LayoutFile, len(il.Scenarios)))
	}
	if ir != nil && il != nil && len(ir.Scenarios) != len(il.Scenarios) {
		errs = append(errs, fmt.Errorf("%s: the interest rate scenarios (%s) have %d scenarios and the index scenarios (%s) %d; scenario n must mean the same world in both, so give files with the same number",
			key, ir.LayoutFile, len(ir.Scenarios), il.LayoutFile, len(il.Scenarios)))
	}
	return errors.Join(errs...)
}

// ScenarioFile is the layout file of the scenarios the basis reads: its
// interest rate scenarios, else (an FIA) its index scenarios; "" for none.
func (b *Basis) ScenarioFile() string {
	if rates, _ := b.InterestScenarios(); rates != nil {
		return rates.LayoutFile
	}
	if levels, _ := b.IndexScenarios(); levels != nil {
		return levels.LayoutFile
	}
	return ""
}

// ReadsEarnedRate reports whether a crediting rule reads an earned rate: a
// crediting source's earned_rate (FDA, UL, ISWL) or an FIA's or IUL's
// earned_rate: portfolio. The run gives the projection the earned rate path
// (projection.Engine.SetEarnedPath): on asset_portfolio financials the
// asset pool's, solved over the run; on NIER financials the flat NIER.
func (b *Basis) ReadsEarnedRate() bool {
	if b.ReadsPortfolio() {
		return true
	}
	for _, c := range b.CreditingRules() {
		if c.ReadsEarnedRate() {
			return true
		}
	}
	return false
}

// ReadsPortfolio reports whether an FIA's or IUL's strategies read the
// asset pool's earned rate (earned_rate: portfolio): the run then gives
// the projection the pool's earned rate path (projection.Engine.
// SetEarnedPath).
func (b *Basis) ReadsPortfolio() bool {
	switch {
	case b.FixedIndexedAnnuity != nil:
		return b.FixedIndexedAnnuity.ReadsPortfolio()
	case b.IndexedUniversalLife != nil && b.IndexedUniversalLife.Indexed != nil:
		return b.IndexedUniversalLife.Indexed.ReadsPortfolio()
	}
	return false
}

// IndexNames lists the named scenario indices read by the basis's strategies.
func (b *Basis) IndexNames(blocks []string) []string {
	var names []string
	add := func(f *FixedIndexedAnnuity) {
		if f != nil {
			for _, s := range f.Strategies {
				if s.IndexName != "" && !slices.Contains(names, s.IndexName) {
					names = append(names, s.IndexName)
				}
			}
		}
	}
	if slices.Contains(blocks, fiaKey) {
		add(b.FixedIndexedAnnuity)
	}
	if b.IndexedUniversalLife != nil && slices.Contains(blocks, iulKey) {
		add(b.IndexedUniversalLife.Indexed)
	}
	slices.Sort(names)
	return names
}

// StrategyIndexNames maps each strategy of the basis's blocks (an FIA's,
// an IUL's indexed half) that reads a named scenario index to that index,
// as IndexNames reads them; nil when none does.
func (b *Basis) StrategyIndexNames(blocks []string) map[string]string {
	var out map[string]string
	add := func(f *FixedIndexedAnnuity) {
		if f == nil {
			return
		}
		for _, s := range f.Strategies {
			if s.IndexName == "" {
				continue
			}
			if out == nil {
				out = map[string]string{}
			}
			out[s.Name] = s.IndexName
		}
	}
	if slices.Contains(blocks, fiaKey) {
		add(b.FixedIndexedAnnuity)
	}
	if b.IndexedUniversalLife != nil && slices.Contains(blocks, iulKey) {
		add(b.IndexedUniversalLife.Indexed)
	}
	return out
}

// DefaultAllocation is the default premium allocation of the basis's
// strategy block (an FIA's, else an IUL's) for policy p, a share given per
// policy resolved for it, as the block's For resolves it; nil when the
// blocks take neither.
func (b *Basis) DefaultAllocation(blocks []string, p Policy) ([]StrategyShare, error) {
	switch {
	case b.FixedIndexedAnnuity != nil && slices.Contains(blocks, fiaKey):
		f := b.FixedIndexedAnnuity
		return allocationFor(fiaKey, f.DefaultPremiumAllocation, f.AllocationPerPolicy, p)
	case b.IndexedUniversalLife != nil && slices.Contains(blocks, iulKey):
		u := b.IndexedUniversalLife
		return allocationFor(iulKey, u.DefaultPremiumAllocation, u.AllocationPerPolicy, p)
	}
	return nil, nil
}

// IndexScenarios is the index scenario file an FIA's strategies read and
// the block's scenario number; nil and 0 when no strategy reads one.
func (b *Basis) IndexScenarios() (*scenarios.IndexLevels, int) {
	if f := b.FixedIndexedAnnuity; f != nil && f.IndexLevels != nil && f.ReadsIndexScenarios() {
		return f.IndexLevels, f.Scenario
	}
	return b.iulIndexScenarios() // an IUL's strategies (iul.go)
}
