package assumptions

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/scenarios"
)

// Dividends holds a participating whole life or preneed line's dividend
// assumptions: the dividend scale the company declares, which Actuarigo
// takes as an input (it does not calculate one), and the rates the dividend
// options apply it at. Only products whole_life and preneed take it. In
// YAML:
//
//	dividends:
//	  method: scale                            # optional; contribution is not yet supported
//	  option: inforce                          # optional; or pua, cash, accumulate, premium_reduction (every policy)
//	  scale:
//	    table: ../tables/div_scale_wl.csv      # issue_age, policy_year, rate: per 1,000 of face
//	  pua_scale: {table: ../tables/div_scale_pua.csv}   # optional; default the scale
//	  pua_scale_by: issue_age_duration         # optional; or attained_age (pua_scale then by attained age)
//	  dividend_scale_scalar: 1.0               # optional; default 1
//	  first_dividend_year: 2                   # optional; default 2
//	  dividends_on_paid_up: false              # optional; true is refused (reduced paid-up is not supported)
//	  pua_purchase_rate: {table: ../tables/pua_purchase.csv}   # attained_age, rate per 1 of face
//	  pua_purchase_age: next                   # optional; or last (the age in the policy year ended)
//	  pua_cash_value_rate: {table: ../tables/pua_cv.csv}       # optional; default the purchase table
//	  accumulation_rate: 0.03                  # or {tenor: 5y, scalar: 1, spread: 0, floor: 0.015}
//	  interest_scenarios: interest_scenarios.yaml   # needed when accumulation_rate reads a tenor
//	  scenario: 1                              # optional; default 1
//	  accumulation_withdrawal_by_policy_year: []      # optional; default none
//	  terminal_dividend_per_1000_by_policy_year: []   # optional; default none
//	  terminal_dividend_from_year: 10          # optional; default 1
//	  terminal_dividend_scalar: 1.0            # optional; default dividend_scale_scalar
//	  terminal_dividend_on_maturity: false     # optional; default false
//	  scale_scalar_by_calendar_year: {2027: 0.90, 2028: 0.85}   # optional; default none
//	  premium_credit_on_exit: refund           # optional; or next_anniversary, forfeit
//	  premium_reduction_without_premiums: hold # optional; or cash, pua
//	  anniversary_exits_get_dividend: false    # optional; default false
//	  post_mortem_dividend: none               # optional; or full, pro_rata
//	  interest_adjustment:                     # optional; default none
//	    dividend_rate: {tenor: 10y, spread: 0, floor: 0}   # i″: a rate, or a scenario tenor
//	    scale_rate: 0.06                       # the dividend interest rate the scale was built on
//	    base:
//	      kind: cash_value                     # or reserve_table
//	      table: ../tables/div_reserve_wl.csv  # reserve_table only: per 1,000, issue age × policy year
//	      net_premium: {table: ../tables/div_np_wl.csv}   # reserve_table only; per 1,000 by issue age; default 0
//	    pua_base: none                         # optional; or pua_cash_value
//
// The scale, scale scalar, purchase and cash value rate tables,
// withdrawals, terminal dividends and terminal scalar can vary by policy
// like any other assumption, and so can the accumulation rate and the
// dividend rate, each with its floor (flooredrate.go); the rest is one value for the line. Each
// switch's default is the behaviour before it existed. Scale rates and table rates are not interpolated: an
// issue age, policy year or attained age outside a table is an error when
// a policy reaches it.
//
// HOOK: method contribution, a three-factor (contribution) dividend, is
// rejected: it needs a guaranteed reserve the engine does not compute.
// projection.DividendMethod is the interface it would implement.
//
// method reversionary_bonus is the with-profits alternative to the scale: a
// bonus declared as a share of the sum assured (simple), of the sum assured
// and the bonuses attached (compound), or with a rate on each
// (super_compound), attached as paid-up face, with interim and terminal
// bonuses at exit:
//
//	dividends:
//	  method: reversionary_bonus
//	  bonus:
//	    kind: compound                          # simple | compound | super_compound
//	    rate_by_policy_year: [0.02, 0.025]      # vary; the last repeats
//	    rate_on_bonuses_by_policy_year: [0.03]  # vary; super_compound only (and needed there)
//	    rate_by_declaration:                    # optional, vary: from a date, whatever the policy year
//	      - {from: 2027-04-01, rate: 0.040, rate_on_bonuses: 0.045}
//	    declared_at: anniversary                # optional; calendar_year_end is a hook (rejected)
//	    first_bonus_year: 1                     # optional; default 1
//	    interim_bonus: pro_rata                 # optional; or full, none
//	    cash_value_rate: {table: ../tables/bonus_cv.csv}   # vary; per 1 of attached bonus
//	    bonuses_on_paid_up: false               # optional; true is refused (reduced paid-up is not supported)
//	  terminal_bonus:                           # optional
//	    pct_of_total_by_policy_year: [0, 0.05]  # vary; share of (SA + attached bonuses) at exit
//	    pct_by_declaration: [{from: 2027-04-01, pct: 0.06}]   # optional, vary: from a date
//	    base: sa_plus_attached                  # optional; or sa, attached
//	    per_1000_of_sa_by_policy_year: [0, 440] # vary; instead of pct_of_total_by_policy_year (base sa)
//	    per_1000_by_declaration: [{from: 2027-04-01, per_1000: 450}]   # optional, vary; with per_1000
//	    on: [death, maturity]                   # optional; default death and maturity; or surrender too
//	    from_year: 1                            # optional; default 1
//	  cash_bonus: false                         # optional; true pays the bonus in cash
//
// The scale's keys are errors under reversionary_bonus, and these under
// scale. Bonus holds the bonus terms (nil under scale); FirstDividendYear is
// first_bonus_year then, and the scale's other fields their zero values.
type Dividends struct {
	// Method is DividendMethodScale or DividendMethodBonus.
	Method string
	// Bonus holds the reversionary bonus terms (method reversionary_bonus).
	Bonus *Bonus
	// Option is how every policy takes its dividends (pua, cash,
	// accumulate, premium_reduction), or DividendOptionInforce: each
	// record's dividend_option, as written.
	Option string

	// Scale is the dividend per 1,000 of face by issue age and policy year
	// (the dividend paid at the end of that policy year).
	Scale Varying[*DividendScale]
	// PUAScale is the dividend per 1,000 of paid-up additions face, by the
	// base policy's issue age and policy year; nil applies Scale. With
	// PUAScaleBy attained_age, PUAScaleByAge holds it by attained age
	// instead (and PUAScale is nil).
	PUAScale      *DividendScale
	PUAScaleBy    string
	PUAScaleByAge *AgeRates
	// PUAScales and PUAScalesByAge are the PUA scale when it varies by
	// policy (rules, or in-force codes), read per policy in For; then
	// PUAScale and PUAScaleByAge are nil. A policy's blank: Scale.
	PUAScales      Varying[*DividendScale]
	PUAScalesByAge Varying[*AgeRates]
	ScaleScalar    Varying[float64]
	// FirstDividendYear is the first policy year at whose end a dividend is
	// paid (a whole number; PolicyDividends.FirstDividendYear per policy).
	FirstDividendYear Varying[float64]
	// PUAPurchaseRate is the single premium per 1 of paid-up additions face,
	// by attained age: the age in the policy year starting (PUAPurchaseAge
	// next) or ending (last).
	PUAPurchaseRate Varying[*AgeRates]
	PUAPurchaseAge  string
	// PUACashValueRate is the cash value per 1 of paid-up additions face, by
	// attained age; a nil value (no rule, or a blank table) applies
	// PUAPurchaseRate.
	PUACashValueRate Varying[*AgeRates]
	// AccumulationRate is the annual effective rate dividend accumulations
	// earn: a specified rate, or a tenor of InterestRates' scenario, never
	// below its floor (nil: no floor); it can vary by policy
	// (PolicyDividends.AccumulationRate is the policy's).
	AccumulationRate Varying[FlooredRate]
	// InterestRates is the interest rate scenario file AccumulationRate
	// reads; nil when the block names none. Scenario is numbered from 1.
	InterestRates *scenarios.InterestRates
	Scenario      int
	// AccumulationWithdrawal is the annual share of the accumulation
	// balance withdrawn, by policy year, taken monthly (rate / 12).
	AccumulationWithdrawal Varying[[]float64]
	// TerminalDividend is the terminal dividend per 1,000 of face paid on
	// death or surrender (and when cover ends, with TerminalOnMaturity), by
	// policy year, from policy year TerminalFromYear, times TerminalScalar
	// (no rules: ScaleScalar).
	TerminalDividend   Varying[[]float64]
	TerminalFromYear   Varying[float64] // a whole number; PolicyDividends.TerminalFromYear per policy
	TerminalScalar     Varying[float64]
	TerminalOnMaturity bool
	// CreditOnExit is what happens to the premium credit of a policy that
	// dies, lapses or elects RPU: refund (paid in cash then),
	// next_anniversary (paid in cash at the next anniversary) or forfeit.
	// At the end of cover (expiry, maturity, the lapse at the horizon) every
	// credit is paid in cash.
	CreditOnExit string
	// ReductionWithoutPremiums is what a premium_reduction dividend does
	// for a policy with no premium due in the next policy year (paid up by
	// its terms, single premium, or RPU): hold (a credit, paid in cash at
	// the next anniversary), cash (paid at the anniversary) or pua (buys
	// PUAs).
	ReductionWithoutPremiums string
	// AnniversaryExits gives the policies that lapse or elect RPU in the
	// anniversary month that year's dividend.
	AnniversaryExits bool
	// PostMortem is the dividend paid on death in a policy year from
	// FirstDividendYear: none, full (the year's dividend) or pro_rata (×
	// the share of the year gone at death).
	PostMortem string
	// InterestAdjustment makes the scale follow interest rates (nil: the
	// scale as declared in every scenario).
	InterestAdjustment *InterestAdjustment
	// ScaleByCalendarYear multiplies every dividend declared at an
	// anniversary in a calendar year from an entry's year until the next
	// entry's (in year order; none: 1), on top of ScaleScalar; terminal
	// dividends too unless terminal_dividend_scalar is given.
	ScaleByCalendarYear     []ScaleChange
	ScaleMultiplierSchedule Varying[[]float64]
}

// ScaleChange is an entry of scale_scalar_by_calendar_year: the multiplier
// on the dividends declared from calendar year Year.
type ScaleChange struct {
	Year   int
	Scalar float64
}

// TerminalScalarGiven reports whether terminal_dividend_scalar is given (so
// scale_scalar_by_calendar_year leaves terminal dividends alone).
func (d *Dividends) TerminalScalarGiven() bool { return len(d.TerminalScalar.rules) > 0 }

// CalendarScalar is the multiplier on a dividend declared in calendar year
// year: the last entry's at or before it, 1 before the first (and without
// entries).
func (d *Dividends) CalendarScalar(year int) float64 {
	s := 1.0
	for _, c := range d.ScaleByCalendarYear {
		if c.Year > year {
			break
		}
		s = c.Scalar
	}
	return s
}

// BonusDeclaration is an entry of bonus.rate_by_declaration: the bonus
// rates declared at every anniversary on or after From (until the next
// entry), whatever the policy year. RateOnBonuses is super_compound's.
type BonusDeclaration struct {
	From                time.Time
	Rate, RateOnBonuses float64
}

// TerminalDeclaration is an entry of terminal_bonus.pct_by_declaration (or
// per_1000_by_declaration): the terminal bonus on an exit on or after From
// (until the next entry).
type TerminalDeclaration struct {
	From  time.Time
	Value float64
}

// declared is the entry of a list sorted by date in force on date (ok false
// before the first).
func declared[T any](list []T, from func(T) time.Time, date time.Time) (T, bool) {
	var out T
	ok := false
	for _, x := range list {
		if from(x).After(date) {
			break
		}
		out, ok = x, true
	}
	return out, ok
}

// BonusDeclared is the bonus declaration in force on date (ok false before
// the first, or without a list).
func (p *PolicyDividends) BonusDeclared(date time.Time) (BonusDeclaration, bool) {
	return declared(p.BonusDeclarations, func(d BonusDeclaration) time.Time { return d.From }, date)
}

// TerminalDeclared is the terminal bonus declaration in force on date.
func (p *PolicyDividends) TerminalDeclared(date time.Time) (TerminalDeclaration, bool) {
	return declared(p.TerminalDeclarations, func(d TerminalDeclaration) time.Time { return d.From }, date)
}

// InterestAdjustment is an interest-sensitive scale (dividends.
// interest_adjustment): at the anniversary ending policy year y the
// dividend on the face is max(0, scale × face / 1,000 × scalar + (i″(y) −
// ScaleRate) × B(y)), i″ read at the start of the policy year. B is, by
// BaseKind, the policy's cash value at the start of the year plus the
// year's premiums (cash_value), or (Reserve(x, y − 1) + NetPremium(x)) ×
// face / 1,000 (reserve_table; Reserve at policy year 0 is 0). With PUABase
// pua_cash_value the PUA dividend adds (i″ − ScaleRate) × the PUA cash value
// at the start of the year, before its own floor at 0.
type InterestAdjustment struct {
	// DividendRate is i″ with its floor; it can vary by policy
	// (PolicyDividends.DividendRate is the policy's).
	DividendRate Varying[FlooredRate]
	ScaleRate    Varying[float64] // PolicyDividends.ScaleRate per policy
	BaseKind     string
	Reserve      *DividendScale // per 1,000 by issue age and policy year (reserve_table)
	NetPremium   *AgeRates      // per 1,000 by issue age (reserve_table); nil is 0
	PUABase      string
}

// The interest adjustment's switches' values, the default first.
var (
	InterestBaseKinds = []string{"cash_value", "reserve_table"}
	InterestPUABases  = []string{"none", "pua_cash_value"}
)

// The dividend switches' values; the first of each is the default.
var (
	CreditOnExitValues             = []string{"refund", "next_anniversary", "forfeit"}
	ReductionWithoutPremiumsValues = []string{"hold", "cash", "pua"}
	PostMortemValues               = []string{"none", "full", "pro_rata"}
	PUAScaleByValues               = []string{"issue_age_duration", "attained_age"}
	PUAPurchaseAgeValues           = []string{"next", "last"}
	// DividendOptionValues are option's: inforce reads each record's
	// dividend_option; any other is every policy's, the record's not read.
	DividendOptionValues = []string{DividendOptionInforce, "pua", "cash", "accumulate", "premium_reduction"}
)

// DividendOptionInforce is option's default: each record's dividend_option
// (blank: pua).
const DividendOptionInforce = "inforce"

// The dividend methods: the declared scale, or reversionary bonuses.
const (
	DividendMethodScale = "scale"
	DividendMethodBonus = "reversionary_bonus"
)

// DividendMethods are the methods dividends.method takes, the default first.
var DividendMethods = []string{DividendMethodScale, DividendMethodBonus}

// The bonus switches' values; the first of each is the default (bonus kind
// has none: compound).
var (
	BonusKinds          = []string{"simple", "compound", "super_compound"}
	BonusDeclaredValues = []string{"anniversary"} // calendar_year_end is a hook, rejected
	InterimBonusValues  = []string{"pro_rata", "full", "none"}
	TerminalBonusBases  = []string{"sa_plus_attached", "sa", "attached"}
	BonusExits          = []string{"death", "maturity", "surrender"}
	BonusCVBy           = []string{"years_to_maturity", "attained_age"}
)

// Bonus is a with-profits line's reversionary bonus terms (method
// reversionary_bonus). The declared bonus at the anniversary ending policy
// year y is Rate(y) × SA (simple), Rate(y) × (SA + attached) (compound), or
// Rate(y) × SA + RateOnBonuses(y) × attached (super_compound).
type Bonus struct {
	Kind          string
	Rate          Varying[[]float64]
	RateOnBonuses Varying[[]float64] // super_compound only
	// Interim is pro_rata (the year's bonus × the share of the year gone,
	// paid on death), full (the year's bonus, on a death in a policy year
	// from the first bonus year: a bonus for each policy year entered upon)
	// or none.
	Interim string
	// CashValueRate is the cash value per 1 of attached bonus.
	CashValueRate Varying[*BonusCashValues]
	// TerminalPct is the terminal bonus as a share of SA + attached bonuses
	// by policy year (none without a terminal_bonus block), paid from policy
	// year TerminalFromYear on the exits TerminalOn names.
	// TerminalBase is what TerminalPct is a share of: sa_plus_attached, sa
	// or attached. With TerminalPer1000, TerminalPct (and the declarations)
	// are per 1,000 of SA instead (per_1000_of_sa_by_policy_year).
	TerminalPct                                              Varying[[]float64]
	TerminalBase                                             string
	TerminalPer1000                                          bool
	TerminalFromYear                                         Varying[float64] // a whole number; PolicyDividends.TerminalBonusFromYear per policy
	TerminalOnDeath, TerminalOnMaturity, TerminalOnSurrender bool
	// Cash pays the bonus in cash instead of attaching it.
	Cash bool
	// RateByDeclaration and TerminalByDeclaration are the bonus and
	// terminal bonus declared from a date (none: the rates by policy year
	// throughout), each in date order.
	RateByDeclaration     Varying[[]BonusDeclaration]
	TerminalByDeclaration Varying[[]TerminalDeclaration]
}

// BonusCashValues is the cash value per 1 of attached bonus, by policy years
// to maturity (an endowment's term, or any policy with a term) or by
// attained age, as the standard table's index column says (standardtable.go;
// NeedsMaturity reports whether the table has a years-to-maturity axis.
func (c *BonusCashValues) NeedsMaturity() bool {
	return c.By == IndexYearsToMaturity || c.grid != nil && (c.grid.ax[0].kind == IndexYearsToMaturity || c.grid.ax[1].kind == IndexYearsToMaturity)
}

// ForMaturity resolves the years-to-maturity axis once the policy term is known.
func (c *BonusCashValues) ForMaturity(maturityAge int) *BonusCashValues {
	if c == nil || c.clock == nil {
		return c
	}
	bound := *c
	annual := c.grid.bindAnnual(*c.clock, maturityAge)
	bound.annual = &annual
	return &bound
}

// bonusCVFile declares the indexes):
//
//	years_to_maturity,rate         attained_age,rate
//	0,1.0                          30,0.21
//	1,0.952                        31,0.22
//
// A key outside the table takes the nearest rate.
type BonusCashValues struct {
	Name   string
	By     string // years_to_maturity or attained_age
	Start  int
	Rates  []float64
	grid   *stdGrid // an alternative shape which needs the policy's clock
	clock  *Policy
	annual *stdAnnual
	keyed  *stdKeyed[*BonusCashValues] // nil without key columns
}

// For is the table a policy reads: its combination's of a table with key
// columns (none, the blank meaning, for a policy matching none), else the
// table itself. A nil table stays nil.
func (c *BonusCashValues) For(p Policy) (*BonusCashValues, error) {
	if c == nil {
		return nil, nil
	}
	if c.keyed != nil {
		c = c.keyed.of(p)
	}
	if c.grid != nil {
		bound := *c
		bound.clock = &p
		return &bound, nil
	}
	return c, nil
}

func (c *BonusCashValues) standardTables() []stdTabled { return keyedTables(c.keyed) }

// Rate is the cash value per 1 of attached bonus at key (years to maturity
// or attained age, as By), the nearest in the table outside it.
func (c *BonusCashValues) Rate(key int) float64 {
	if c.annual != nil {
		x, _ := c.annual.at(key - c.clock.IssueAge + 1)
		return x
	}
	return c.Rates[min(max(key-c.Start, 0), len(c.Rates)-1)]
}

// bonusCVFile is bonus.cash_value_rate: a table by years to maturity or
// by attained age (one of them), the nearest row outside it.
type bonusCVFile struct {
	Table *Varying[tableRef] `yaml:"table" indexes:"years_to_maturity,attained_age" index_scope:"policy"`
}

// bonusCVSpec is how a bonus cash value table is read.
var bonusCVSpec = stdSpecOf(reflect.TypeFor[bonusCVFile](), "table", stdSpec{what: "bonus cash value table", units: yamlx.TableUnitRate, lo: 0, hi: 1, oneIndex: true})

// LoadBonusCashValuesCSV reads a bonus cash value table (BonusCashValues):
// rates per 1 of attached bonus from 0 to 1. Key columns may come before
// the years_to_maturity or attained_age column.
func LoadBonusCashValuesCSV(path string) (*BonusCashValues, error) {
	st, err := readStandard(path, bonusCVSpec)
	if err != nil {
		return nil, err
	}
	path = st.tab.file // the file, its between read
	return standardOf(st, func(g *stdGrid) (*BonusCashValues, error) {
		if g.alternative {
			return &BonusCashValues{Name: path, By: IndexAttainedAge, grid: g}, nil
		}
		if g.ax[0].n == 0 {
			return &BonusCashValues{Name: path, By: IndexAttainedAge, Rates: g.cells}, nil
		}
		return &BonusCashValues{Name: path, By: g.ax[0].kind, Start: g.ax[0].first, Rates: g.cells}, nil
	}, &BonusCashValues{Name: path + " (no row: no cash value)", By: IndexAttainedAge, Rates: []float64{0}}, func(k *stdKeyed[*BonusCashValues]) *BonusCashValues {
		return &BonusCashValues{Name: path, By: k.vals[0].By, keyed: k}
	})
}

// dividendsNotYetSupported is the error for method contribution.
const dividendsNotYetSupported = "the contribution (three-factor) dividend method is not yet supported: it needs a guaranteed reserve the engine does not compute; use method scale"

// DividendScale is a dividend scale per 1,000 of face by issue age and
// policy year, read from a standard table (standardtable.go; scaleFile
// declares the indexes and the rules past them):
//
//	issue_age,policy_year,rate
//	35,1,0
//	35,2,2.10
//
// An issue age or policy year outside the rows stops the run (Per1000's
// error). Key columns (any in-force field) give a scale per combination,
// read through For.
type DividendScale struct {
	Name        string
	MinIssueAge int
	grid        *stdGrid
	annual      *stdAnnual
	keyed       *stdKeyed[*DividendScale] // nil without key columns
	none        bool                      // a blank table: 0 at every issue age and year
}

// noDividendScale is a table left blank: 0 at every issue age and policy
// year.
func noDividendScale(name string) *DividendScale {
	return &DividendScale{Name: name + " (blank: none)", none: true}
}

// For is the scale a policy reads: its combination's of a scale with key
// columns (no dividend, the blank meaning, for a policy matching none),
// else the scale itself. A nil scale stays nil.
func (s *DividendScale) For(p Policy) (*DividendScale, error) {
	if s == nil {
		return nil, nil
	}
	if s.keyed != nil {
		s = s.keyed.of(p)
	}
	if s.grid != nil && s.grid.alternative {
		bound := *s
		annual := s.grid.bindAnnual(p, 0)
		bound.annual = &annual
		return &bound, nil
	}
	return s, nil
}

func (s *DividendScale) standardTables() []stdTabled { return keyedTables(s.keyed) }

// Per1000 is the dividend per 1,000 of face for an issue age at the end of
// a 1-based policy year. An issue age or policy year outside the table is
// an error, by the rules its field declares: the scale is not extended.
func (s *DividendScale) Per1000(issueAge, policyYear int) (float64, error) {
	if s.none {
		return 0, nil
	}
	if s.annual != nil {
		return s.annual.rate("dividend scale", policyYear)
	}
	v, out := s.grid.at(issueAge, policyYear)
	if out >= 0 {
		return 0, s.grid.outsideErr("dividend scale", out, [2]int{issueAge, policyYear}[out])
	}
	return v, nil
}

// AgeRates is a rate by attained age (or, for the interest adjustment's
// net premium table, by issue age), read from a standard table
// (standardtable.go):
//
//	attained_age,rate
//	35,0.2812
//
// A table read from a file may have key columns (any in-force field), a
// table per combination, read through For.
type AgeRates struct {
	Name     string
	StartAge int
	Rates    []float64
	std      *ageStd // the table as read; nil for one built in code (a shadow COI)
}

// ageStd is an AgeRates' standard table: its grid (whose index's rule says
// what an age outside the rows reads) or its combinations (keyed: a table
// with key columns, the grid nil). One pointer, so a by-value AgeRates
// stays small.
type ageStd struct {
	grid     *stdGrid
	annual   *stdAnnual
	issueAge int
	keyed    *stdKeyed[*AgeRates]
}

// annualAgeRates marks rates keyed to anniversaries rather than original ages.
var annualAgeRates = &ageStd{}

// For is the table a policy reads: its combination's of a table with key
// columns (none, the blank meaning, for a policy matching none), else the
// table itself. A nil table stays nil.
func (r *AgeRates) For(p Policy) (*AgeRates, error) {
	if r == nil || r.std == nil {
		return r, nil
	}
	if r.std.keyed != nil {
		r = r.std.keyed.of(p)
	}
	if r != nil && r.std != nil && r.std.grid != nil && r.std.grid.alternative {
		bound, std := *r, *r.std
		annual := std.grid.bindAnnual(p, 0)
		std.annual, std.issueAge = &annual, p.IssueAge
		bound.std = &std
		return &bound, nil
	}
	return r, nil
}

func (r *AgeRates) standardTables() []stdTabled {
	if r.std == nil {
		return nil
	}
	return keyedTables(r.std.keyed)
}

// Rate is the rate at an age. An age outside the table is an error, by
// the rule its field declares (stop): the table is not extended.
//
// An age inside the table allocates nothing: the index's name, for the
// error, is put in words only on the way out.
func (r *AgeRates) Rate(age int) (float64, error) {
	if r.std != nil && r.std.annual != nil {
		return r.std.annual.rate(r.Name, age-r.std.issueAge+1)
	}
	i := age - r.StartAge
	if i < 0 || i >= len(r.Rates) {
		kind, rule := "attained age", outsideStop // one built in code: an age outside is an error
		if r.std != nil && r.std.grid != nil {
			kind, rule = strings.ReplaceAll(r.std.grid.ax[0].kind, "_", " "), r.std.grid.ax[0].rule
		}
		switch rule {
		case outsideStop:
			return 0, fmt.Errorf("%s has no %s %d (it has %d to %d)", r.Name, kind, age, r.StartAge, r.StartAge+len(r.Rates)-1)
		case outsideZero:
			return 0, nil
		}
		i = min(max(i, 0), len(r.Rates)-1)
	}
	return r.Rates[i], nil
}

// scaleFile is dividends.scale and dividends.pua_scale: a scale by issue
// age and policy year (stopping the run outside the rows), or, for the
// PUA scale with pua_scale_by attained_age, by attained age (likewise).
type scaleFile struct {
	Table *Varying[tableRef] `yaml:"table" indexes:"issue_age,policy_year" index_scope:"policy" outside:"issue_age:stop,policy_year:stop"`
}

// puaScaleFile is dividends.pua_scale: scaleFile's, or by attained age
// with pua_scale_by attained_age.
type puaScaleFile struct {
	Table *Varying[tableRef] `yaml:"table" indexes:"issue_age,policy_year,attained_age" index_scope:"policy" outside:"issue_age:stop,policy_year:stop,attained_age:stop"`
}

// netPremiumFile is the interest adjustment's net premium table: by issue
// age, stopping the run outside the rows.
type netPremiumFile struct {
	Table *tableRef `yaml:"table" indexes:"issue_age" index_scope:"policy" outside:"issue_age:stop"`
}

// reserveTableFile is the interest adjustment's reserve table: a scale by
// issue age and policy year, stopping the run outside the rows.
type reserveTableFile struct {
	Kind       *string         `yaml:"kind"`                                                                                                 // optional; default cash_value
	Table      *tableRef       `yaml:"table" indexes:"issue_age,policy_year" index_scope:"policy" outside:"issue_age:stop,policy_year:stop"` // reserve_table only
	NetPremium *netPremiumFile `yaml:"net_premium"`                                                                                          // reserve_table only; default 0
}

// The dividends' standard tables.
var (
	scaleSpec        = stdSpecOf(reflect.TypeFor[scaleFile](), "table", stdSpec{what: "dividend scale", units: yamlx.TableUnitPerThousand, lo: 0, hi: 1000, flat: flatByYear})
	puaScaleSpec     = stdSpecOf(reflect.TypeFor[puaScaleFile](), "table", stdSpec{what: "dividend scale", units: yamlx.TableUnitPerThousand, lo: 0, hi: 1000, flat: flatByYear}, IndexIssueAge, IndexPolicyYear)
	puaScaleAgeSpec  = stdSpecOf(reflect.TypeFor[puaScaleFile](), "table", stdSpec{what: "PUA dividend scale by attained age", units: yamlx.TableUnitPerThousand, lo: 0, hi: 1000, flat: flatByAge}, IndexAttainedAge)
	reserveTableSpec = stdSpecOf(reflect.TypeFor[reserveTableFile](), "table", stdSpec{what: "dividend scale", units: yamlx.TableUnitPerThousand, lo: 0, hi: 1000, flat: flatByYear})
	netPremiumSpec   = stdSpecOf(reflect.TypeFor[netPremiumFile](), "table", stdSpec{what: "net premium table", units: yamlx.TableUnitPerThousand, lo: 0, hi: 1000, flat: flatByAge})
)

// LoadDividendScaleCSV reads a dividend scale (see DividendScale): rates
// per 1,000 of face from 0 to 1,000.
func LoadDividendScaleCSV(path string) (*DividendScale, error) {
	return readScaleTable(path, scaleSpec)
}

// readScaleTable reads a scale by issue age and policy year read by spec.
func readScaleTable(path string, spec *stdSpec) (*DividendScale, error) {
	st, err := readStandard(path, spec)
	if err != nil {
		return nil, err
	}
	path = st.tab.file // the file, its between read
	return standardOf(st, func(g *stdGrid) (*DividendScale, error) {
		return &DividendScale{Name: path, MinIssueAge: g.ax[0].first, grid: g}, nil
	}, noDividendScale(path), func(k *stdKeyed[*DividendScale]) *DividendScale {
		return &DividendScale{Name: path, keyed: k}
	})
}

// LoadAgeRatesCSV reads a rate by attained age (see AgeRates), each rate
// above 0 when positive is set (a purchase rate), else at least 0, and at
// most hi (1 for a rate per 1 of face, which catches a table per 1,000).
// what names the table in errors.
func LoadAgeRatesCSV(path, what string, positive bool, hi float64) (*AgeRates, error) {
	spec := *puaRateSpec
	spec.what, spec.positive, spec.hi = what, positive, hi
	return loadAgeRates(path, &spec, nil)
}

// LoadNetPremiumCSV reads an interest adjustment's net premium table: per
// 1,000 by issue age, from 0 to 1,000 (netPremiumFile).
func LoadNetPremiumCSV(path string) (*AgeRates, error) {
	return loadAgeRates(path, netPremiumSpec, &AgeRates{Name: path + " (no row: 0)", std: &ageStd{grid: &stdGrid{ax: [2]stdAxis{{kind: IndexIssueAge}}, cells: []float64{0}}}, Rates: []float64{0}})
}

// loadAgeRates reads a table by one age read by spec; a policy matching no
// combination of a table with key columns reads blank.
func loadAgeRates(path string, spec *stdSpec, blank *AgeRates) (*AgeRates, error) {
	st, err := readStandard(path, spec)
	if err != nil {
		return nil, err
	}
	path = st.tab.file // the file, its between read
	return standardOf(st, func(g *stdGrid) (*AgeRates, error) {
		return &AgeRates{Name: path, StartAge: g.ax[0].first, Rates: g.cells, std: &ageStd{grid: g}}, nil
	}, blank, func(k *stdKeyed[*AgeRates]) *AgeRates {
		return &AgeRates{Name: path, std: &ageStd{keyed: k}}
	})
}

// PolicyDividends is the dividend basis resolved for one policy, with the
// defaults applied: PUAScale is the scale and PUACashValueRate the purchase
// rate table when the block gives none.
type PolicyDividends struct {
	*Dividends
	Scale    *DividendScale
	PUAScale *DividendScale
	// PUAScaleByAge and InterestAdjustment stand in for the Dividends
	// fields, with the policy's block of each keyed table.
	PUAScaleByAge          *AgeRates
	InterestAdjustment     *InterestAdjustment
	ScaleScalar            float64
	PUAPurchaseRate        *AgeRates
	PUACashValueRate       *AgeRates
	AccumulationWithdrawal RepeatingVector
	TerminalDividend       RepeatingVector
	TerminalScalar         float64
	// Reversionary bonuses (nil and empty under the scale).
	BonusRate, BonusRateOnBonuses RepeatingVector
	BonusCashValues               *BonusCashValues
	TerminalBonusPct              RepeatingVector
	BonusDeclarations             []BonusDeclaration
	TerminalDeclarations          []TerminalDeclaration
	// The policy's whole-number years and the interest adjustment's scale
	// rate: FirstDividendYear (first_dividend_year, or first_bonus_year
	// under bonuses), TerminalFromYear (terminal_dividend_from_year),
	// TerminalBonusFromYear (terminal_bonus.from_year) and ScaleRate
	// (interest_adjustment.scale_rate; 0 without the block).
	FirstDividendYear     int
	TerminalFromYear      int
	TerminalBonusFromYear int
	ScaleRate             float64
	// The policy's rates, standing in for the Dividends fields (which can
	// vary by policy): the accumulation rate and its floor, and the
	// interest adjustment's dividend rate and its floor (zero without the
	// block).
	AccumulationRate  scenarios.RateSource
	AccumulationFloor *float64
	ScaleMultipliers  RepeatingVector
	DividendRate      scenarios.RateSource
	DividendRateFloor *float64
}

// For resolves the varying terms for a policy.
func (d *Dividends) For(p Policy) (*PolicyDividends, error) {
	out := &PolicyDividends{Dividends: d, PUAScaleByAge: d.PUAScaleByAge, InterestAdjustment: d.InterestAdjustment}
	var yearErr error
	if out.FirstDividendYear, yearErr = yearFor(d.FirstDividendYear, p); yearErr != nil {
		return nil, yearErr
	}
	if b := d.Bonus; b != nil {
		var errs [7]error
		out.TerminalBonusFromYear, errs[6] = yearFor(b.TerminalFromYear, p)
		out.BonusRate, errs[0] = b.Rate.For(p)
		out.BonusRateOnBonuses, errs[1] = b.RateOnBonuses.For(p)
		out.BonusCashValues, errs[2] = b.CashValueRate.For(p)
		if errs[2] == nil {
			out.BonusCashValues, errs[2] = out.BonusCashValues.For(p)
		}
		out.TerminalBonusPct, errs[3] = b.TerminalPct.For(p)
		if len(b.RateByDeclaration.rules) > 0 {
			out.BonusDeclarations, errs[4] = b.RateByDeclaration.For(p)
		}
		if len(b.TerminalByDeclaration.rules) > 0 {
			out.TerminalDeclarations, errs[5] = b.TerminalByDeclaration.For(p)
		}
		return out, errors.Join(errs[:]...)
	}
	var errs [12]error
	out.ScaleMultipliers, errs[11] = d.ScaleMultiplierSchedule.For(p)
	out.TerminalFromYear, errs[7] = yearFor(d.TerminalFromYear, p)
	var acc FlooredRate
	acc, errs[9] = d.AccumulationRate.For(p)
	out.AccumulationRate, out.AccumulationFloor = acc.Source, acc.Floor
	if a := d.InterestAdjustment; a != nil {
		out.ScaleRate, errs[8] = a.ScaleRate.For(p)
		var r FlooredRate
		r, errs[10] = a.DividendRate.For(p)
		out.DividendRate, out.DividendRateFloor = r.Source, r.Floor
	}
	out.Scale, errs[0] = d.Scale.For(p)
	out.ScaleScalar, errs[1] = d.ScaleScalar.For(p)
	out.PUAPurchaseRate, errs[2] = d.PUAPurchaseRate.For(p)
	out.AccumulationWithdrawal, errs[3] = d.AccumulationWithdrawal.For(p)
	out.TerminalDividend, errs[4] = d.TerminalDividend.For(p)
	out.PUACashValueRate, errs[5] = d.PUACashValueRate.For(p)
	out.TerminalScalar = out.ScaleScalar
	if len(d.TerminalScalar.rules) > 0 {
		out.TerminalScalar, errs[6] = d.TerminalScalar.For(p)
	}
	if err := errors.Join(errs[:]...); err != nil {
		return nil, err
	}
	if err := out.forPolicy(p); err != nil {
		return nil, err
	}
	// A PUA scale varying by policy: the policy's, then its block.
	if d.PUAScales.IsSet() || d.PUAScalesByAge.IsSet() {
		var e [4]error
		if d.PUAScales.IsSet() {
			out.PUAScale, e[0] = d.PUAScales.For(p)
			if e[0] == nil {
				out.PUAScale, e[1] = out.PUAScale.For(p)
			}
		}
		if d.PUAScalesByAge.IsSet() {
			out.PUAScaleByAge, e[2] = d.PUAScalesByAge.For(p)
			if e[2] == nil {
				out.PUAScaleByAge, e[3] = out.PUAScaleByAge.For(p)
			}
		}
		if err := errors.Join(e[:]...); err != nil {
			return nil, err
		}
	}
	if out.PUAScale == nil && out.PUAScaleByAge == nil {
		out.PUAScale = out.Scale
	}
	out.PUACashValueRate = puaCashValue(out.PUAPurchaseRate, out.PUACashValueRate)
	return out, nil
}

// puaScaleKey is the PUA scale's input, by policy year or by attained
// age (pua_scale_by).
const puaScaleKey = "dividends.pua_scale.table"

// forPolicy reads the policy's combination of each standard table with
// key columns of a scale basis: the scale, the PUA scale, the PUA rates
// and the interest adjustment's reserve and net premium tables.
func (out *PolicyDividends) forPolicy(p Policy) error {
	d := out.Dividends
	var errs [7]error
	out.Scale, errs[0] = out.Scale.For(p)
	out.PUAScale, errs[1] = d.PUAScale.For(p)
	out.PUAScaleByAge, errs[2] = d.PUAScaleByAge.For(p)
	out.PUAPurchaseRate, errs[3] = out.PUAPurchaseRate.For(p)
	out.PUACashValueRate, errs[4] = out.PUACashValueRate.For(p)
	if a := d.InterestAdjustment; a != nil && ((a.Reserve != nil && (a.Reserve.keyed != nil || a.Reserve.grid != nil && a.Reserve.grid.alternative)) || (a.NetPremium != nil && a.NetPremium.std != nil && (a.NetPremium.std.keyed != nil || a.NetPremium.std.grid.alternative))) {
		c := *a
		c.Reserve, errs[5] = a.Reserve.For(p)
		c.NetPremium, errs[6] = a.NetPremium.For(p)
		out.InterestAdjustment = &c
	}
	return errors.Join(errs[:]...)
}

// calendarScaleFile accepts the existing annual map or a generic rate table.
type calendarScaleFile struct {
	Varying[[]float64]
	years map[string]float64
}

func (f *calendarScaleFile) UnmarshalYAML(unmarshal func(any) error) error {
	var m map[string]any
	if err := unmarshal(&m); err != nil {
		return err
	}
	if _, has := m[fromTableKey]; has {
		return f.Varying.UnmarshalYAML(unmarshal)
	}
	return unmarshal(&f.years)
}

type dividendsFile struct {
	Method                   *string                   `yaml:"method"` // optional; default scale
	Option                   *string                   `yaml:"option"` // optional; default inforce
	Scale                    *scaleFile                `yaml:"scale"`
	PUAScale                 *puaScaleFile             `yaml:"pua_scale"`                                                   // optional; default the scale
	ScaleScalar              *Varying[float64]         `yaml:"dividend_scale_scalar" blank:"1" blankclass:"multiplicative"` // optional; default 1
	FirstDividendYear        *Varying[float64]         `yaml:"first_dividend_year" blank:"2" blankclass:"feature"`          // optional; default 2
	OnPaidUp                 *yesNo                    `yaml:"dividends_on_paid_up"`                                        // optional; true is refused (NoReducedPaidUp)
	PUAPurchaseRate          *puaTableFile             `yaml:"pua_purchase_rate"`
	PUACashValueRate         *puaTableFile             `yaml:"pua_cash_value_rate"`                                                                                                                                     // optional; default (and a blank table) the purchase rate table
	PUAScaleBy               *string                   `yaml:"pua_scale_by"`                                                                                                                                            // optional; default issue_age_duration
	PUAPurchaseAge           *string                   `yaml:"pua_purchase_age"`                                                                                                                                        // optional; default next
	TerminalScalar           *Varying[float64]         `yaml:"terminal_dividend_scalar" blank:"dividend scale scalar, then 1" blankclass:"multiplicative"`                                                              // optional; default dividend_scale_scalar
	TerminalOnMaturity       *yesNo                    `yaml:"terminal_dividend_on_maturity"`                                                                                                                           // optional; default false
	CreditOnExit             *string                   `yaml:"premium_credit_on_exit"`                                                                                                                                  // optional; default refund
	ReductionWithoutPremiums *string                   `yaml:"premium_reduction_without_premiums"`                                                                                                                      // optional; default hold
	AnniversaryExits         *yesNo                    `yaml:"anniversary_exits_get_dividend"`                                                                                                                          // optional; default false
	PostMortem               *string                   `yaml:"post_mortem_dividend"`                                                                                                                                    // optional; default none
	ScaleByCalendarYear      *calendarScaleFile        `yaml:"scale_scalar_by_calendar_year" indexes:"calendar_year" index_scope:"policy" form:"map" blank:"dividend scale scalar, then 1" blankclass:"multiplicative"` // optional; default none
	AccumulationRate         *Varying[flooredRateFile] `yaml:"accumulation_rate" form:"block"`                                                                                                                          // optional; default 0
	InterestScenarios        *string                   `yaml:"interest_scenarios"`                                                                                                                                      // optional
	Scenario                 *int                      `yaml:"scenario" blank:"1" blankclass:"feature"`                                                                                                                 // optional; default 1
	AccumulationWithdrawal   *Varying[[]float64]       `yaml:"accumulation_withdrawal_by_policy_year" blank:"0" blankclass:"feature"`                                                                                   // optional; default none
	InterestAdjustment       *interestAdjustmentFile   `yaml:"interest_adjustment"`                                                                                                                                     // optional; default none
	TerminalDividend         *Varying[[]float64]       `yaml:"terminal_dividend_per_1000_by_policy_year" blank:"0" blankclass:"feature"`                                                                                // optional; default none
	TerminalFromYear         *Varying[float64]         `yaml:"terminal_dividend_from_year" blank:"1" blankclass:"feature"`                                                                                              // optional; default 1
	// method reversionary_bonus only.
	Bonus         *bonusFile         `yaml:"bonus"`
	TerminalBonus *terminalBonusFile `yaml:"terminal_bonus"` // optional
	CashBonus     *yesNo             `yaml:"cash_bonus"`     // optional; default false
	// noTenors leaves the rates read from a scenario tenor unchecked
	// against a scenario file (ReadDividends: the projection names it).
	noTenors bool
}

type interestAdjustmentFile struct {
	DividendRate *Varying[flooredRateFile] `yaml:"dividend_rate" form:"block"` // optional; default 0
	ScaleRate    *Varying[float64]         `yaml:"scale_rate" blank:"0" blankclass:"rate"`
	Base         *reserveTableFile         `yaml:"base"`     // optional; default kind cash_value
	PUABase      *string                   `yaml:"pua_base"` // optional; default none
}

// build checks the block at key; table paths are relative to base.
func (f *interestAdjustmentFile) build(key, base string) (*InterestAdjustment, error) {
	a := &InterestAdjustment{BaseKind: InterestBaseKinds[0], PUABase: InterestPUABases[0]}
	b := &block{key: key}
	a.DividendRate = buildFlooredRate(b, f.DividendRate, "dividend_rate", true, yamlx.AboveMinusOne) // blank: 0
	a.ScaleRate = orNone(b, f.ScaleRate, "scale_rate", 0)                                            // blank: 0
	b.add(Check(&a.ScaleRate, b.at("scale_rate"), yamlx.AboveMinusOne)...)
	a.PUABase = choice(b, f.PUABase, "pua_base", a.PUABase, InterestPUABases...)
	var table, np string
	if fb := f.Base; fb != nil {
		a.BaseKind = choice(b, fb.Kind, "base.kind", a.BaseKind, InterestBaseKinds...)
		if fb.Table != nil {
			table = strings.TrimSpace(string(*fb.Table))
		}
		if fb.NetPremium != nil && fb.NetPremium.Table != nil {
			np = strings.TrimSpace(string(*fb.NetPremium.Table))
		}
	}
	switch {
	case a.BaseKind == "reserve_table" && table == "": // blank: a reserve of 0
		a.Reserve = noDividendScale("reserve table")
	case a.BaseKind != "reserve_table" && (table != "" || np != ""):
		b.addf("base.table and %s are for kind reserve_table (this is %s)", b.at("base.net_premium"), a.BaseKind)
	}
	if err := errors.Join(b.errs...); err != nil {
		return nil, err
	}
	var err error
	if table != "" {
		if a.Reserve, err = readScaleTable(TablePath(base, table), reserveTableSpec); err != nil {
			return nil, fmt.Errorf("%s.base.table: %w", key, err)
		}
	}
	if np != "" {
		if a.NetPremium, err = LoadNetPremiumCSV(TablePath(base, np)); err != nil {
			return nil, fmt.Errorf("%s.base.net_premium.table: %w", key, err)
		}
	}
	return a, nil
}

// Base is the interest adjustment's reserve base per 1,000 of face for
// issue age x in policy year y, Reserve(x, y − 1) + NetPremium(x), the net
// premium only when paying (a premium falls due in the year)
// (reserve_table only): an issue age or policy year outside a table is an
// error.
func (a *InterestAdjustment) Base(x, y int, paying bool) (float64, error) {
	v := 0.0
	if y > 1 {
		var err error
		if v, err = a.Reserve.Per1000(x, y-1); err != nil {
			return 0, fmt.Errorf("reserve table: %w", err)
		}
	}
	if a.NetPremium != nil && paying {
		var np float64
		var err error
		if a.NetPremium.std != nil && a.NetPremium.std.annual != nil {
			np, err = a.NetPremium.std.annual.rate(a.NetPremium.Name, y)
		} else {
			np, err = a.NetPremium.Rate(x)
		}
		if err != nil {
			return 0, fmt.Errorf("net premium table: %w", err)
		}
		v += np
	}
	return v, nil
}

type bonusFile struct {
	Kind          *string             `yaml:"kind"` // optional; default compound
	Rate          *Varying[[]float64] `yaml:"rate_by_policy_year" blank:"0" blankclass:"rate"`
	RateOnBonuses *Varying[[]float64] `yaml:"rate_on_bonuses_by_policy_year" blank:"0" blankclass:"additive"` // super_compound only
	// optional; default none: {from, rate, rate_on_bonuses (super_compound only)}
	RateByDeclaration *Varying[[]bonusDeclarationFile] `yaml:"rate_by_declaration"`
	DeclaredAt        *string                          `yaml:"declared_at"`                                     // optional; default anniversary
	FirstYear         *Varying[float64]                `yaml:"first_bonus_year" blank:"1" blankclass:"feature"` // optional; default 1
	Interim           *string                          `yaml:"interim_bonus"`                                   // optional; default pro_rata
	CashValueRate     *bonusCVFile                     `yaml:"cash_value_rate"`
	OnPaidUp          *yesNo                           `yaml:"bonuses_on_paid_up"` // optional; true is refused (NoReducedPaidUp)
}

// bonusDeclarationFile is an entry of bonus.rate_by_declaration.
type bonusDeclarationFile struct {
	From          *string  `yaml:"from"`
	Rate          *float64 `yaml:"rate" blank:"0" blankclass:"rate"`
	RateOnBonuses *float64 `yaml:"rate_on_bonuses" blank:"0" blankclass:"additive"`
}

// terminalDeclarationFile is an entry of terminal_bonus.pct_by_declaration
// (pct) or per_1000_by_declaration (per_1000).
type terminalDeclarationFile struct {
	From    *string  `yaml:"from"`
	Pct     *float64 `yaml:"pct" blank:"0" blankclass:"feature"`
	Per1000 *float64 `yaml:"per_1000" blank:"0" blankclass:"feature"`
}

// declarationDate reads an entry's from date (YYYY-MM-DD).
func declarationDate(name string, s *string) (time.Time, error) {
	if s == nil {
		return time.Time{}, nil // blank: from the start
	}
	d, err := yamlx.ParseDate(*s)
	if err != nil {
		return time.Time{}, fmt.Errorf("%s.from %q must be a date, YYYY-MM-DD", name, *s)
	}
	return d, nil
}

// buildDeclarations checks a list of declarations: each entry's date and
// value (by value), in increasing date order.
func buildDeclarations[F, T any](name string, v Varying[[]F], value func(name string, f F) (T, time.Time, error)) (Varying[[]T], error) {
	v.name = name
	return mapVarying(v, func(fs []F) ([]T, error) {
		var errs []error
		out := make([]T, len(fs))
		var last time.Time
		for i, f := range fs {
			at := fmt.Sprintf("%s[%d]", name, i)
			x, from, err := value(at, f)
			errs = append(errs, err)
			if i > 0 && !from.After(last) && err == nil {
				errs = append(errs, fmt.Errorf("%s.from %s must be after the entry before's (%s)", at, from.Format(time.DateOnly), last.Format(time.DateOnly)))
			}
			out[i], last = x, from
		}
		if len(fs) == 0 {
			errs = append(errs, fmt.Errorf("%s is empty: leave it out for none", name))
		}
		return out, errors.Join(errs...)
	})
}

type terminalBonusFile struct {
	Pct *Varying[[]float64] `yaml:"pct_of_total_by_policy_year" blank:"0" blankclass:"feature"`
	// optional; default none: [{from, pct}]
	PctByDeclaration *Varying[[]terminalDeclarationFile] `yaml:"pct_by_declaration"`
	Base             *string                             `yaml:"base"` // optional; default sa_plus_attached
	// instead of pct_of_total_by_policy_year: per 1,000 of SA (base sa)
	Per1000 *Varying[[]float64] `yaml:"per_1000_of_sa_by_policy_year" blank:"0" blankclass:"feature"`
	// optional; default none: [{from, per_1000}], with per_1000_of_sa_by_policy_year
	Per1000ByDeclaration *Varying[[]terminalDeclarationFile] `yaml:"per_1000_by_declaration"`
	On                   *bonusExitList                      `yaml:"on"`                                       // optional; default death and maturity
	FromYear             *Varying[float64]                   `yaml:"from_year" blank:"1" blankclass:"feature"` // optional; default 1
}

// bonusExitList is the exits a terminal bonus is paid on: a YAML list, or
// the same written as one string ("death, maturity", as the GUI writes it).
type bonusExitList []string

func (l *bonusExitList) UnmarshalYAML(unmarshal func(any) error) error {
	var xs []string
	if err := unmarshal(&xs); err != nil {
		var s string
		if err := unmarshal(&s); err != nil {
			return errors.New("must be a list of death, maturity and surrender")
		}
		xs = strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' || r == '[' || r == ']' })
	}
	*l = xs
	return nil
}

// yesNo is a YAML boolean that also takes the strings true, false, yes and
// no (as the GUI writes a choice). Not a yamlx.Choice: it is a boolean that
// takes two spellings of each value, not an enum list.
type yesNo bool

func (b *yesNo) UnmarshalYAML(unmarshal func(any) error) error {
	var v bool
	if err := unmarshal(&v); err == nil {
		*b = yesNo(v)
		return nil
	}
	var s string
	if err := unmarshal(&s); err != nil {
		return errors.New("must be true or false")
	}
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "true", "yes":
		*b = true
	case "false", "no":
		*b = false
	default:
		return fmt.Errorf("%q must be true or false", s)
	}
	return nil
}

// build checks the block; table and interest scenario paths are relative to
// the YAML file at base.
func (f *dividendsFile) build(src *scenarioSource, base string) (*Dividends, error) {
	const key = "dividends"
	d := &Dividends{ScaleScalar: Flat(1.0), FirstDividendYear: Flat(2.0).Named(key + ".first_dividend_year"), Scenario: 1,
		TerminalFromYear:       Flat(1.0).Named(key + ".terminal_dividend_from_year"),
		AccumulationWithdrawal: Flat([]float64{}), TerminalDividend: Flat([]float64{})}
	b := &block{key: key}
	// Each switch is one of its values, the first the default.
	for _, c := range []struct {
		p      *string
		name   string
		values []string
		dst    *string
	}{
		{f.PUAScaleBy, "pua_scale_by", PUAScaleByValues, &d.PUAScaleBy},
		{f.PUAPurchaseAge, "pua_purchase_age", PUAPurchaseAgeValues, &d.PUAPurchaseAge},
		{f.CreditOnExit, "premium_credit_on_exit", CreditOnExitValues, &d.CreditOnExit},
		{f.ReductionWithoutPremiums, "premium_reduction_without_premiums", ReductionWithoutPremiumsValues, &d.ReductionWithoutPremiums},
		{f.PostMortem, "post_mortem_dividend", PostMortemValues, &d.PostMortem},
		{f.Option, "option", DividendOptionValues, &d.Option},
	} {
		*c.dst = choice(b, c.p, c.name, c.values[0], c.values...)
	}
	if f.TerminalOnMaturity != nil {
		d.TerminalOnMaturity = bool(*f.TerminalOnMaturity)
	}
	if f.AnniversaryExits != nil {
		d.AnniversaryExits = bool(*f.AnniversaryExits)
	}
	d.TerminalScalar = given(b, f.TerminalScalar, "terminal_dividend_scalar")
	var puaScalePaths Varying[string]
	if f.PUAScale != nil && f.PUAScale.Table != nil {
		puaScalePaths = given(b, tablePaths(f.PUAScale.Table), "pua_scale.table")
	}
	// One PUA scale for every policy is its path; "" none (the scale).
	puaScalePath := ""
	if puaScalePaths.IsFlat() {
		puaScalePath = strings.TrimSpace(puaScalePaths.Values()[0])
	}
	if d.PUAScaleBy == "attained_age" && puaScalePath == "" && !(puaScalePaths.IsSet() && !puaScalePaths.IsFlat()) {
		b.addf("pua_scale_by attained_age needs %s, a table by attained age", b.at("pua_scale.table"))
	}
	if f.Method != nil {
		if strings.EqualFold(strings.TrimSpace(*f.Method), "contribution") {
			b.addf("method: %s", dividendsNotYetSupported)
		} else if m, err := yamlx.Choice(b.at("method"), *f.Method, DividendMethodScale, DividendMethodBonus); err != nil {
			b.add(yamlx.Hint(err, "contribution is not yet supported"))
		} else if m == DividendMethodBonus {
			return f.buildBonus(base)
		}
	}
	d.Method = DividendMethodScale
	b.add(otherModeKeys(b, "method", DividendMethodScale, f.methodKeys())...)
	var scalePaths Varying[string]
	if f.Scale != nil && f.Scale.Table != nil {
		scalePaths = tablePaths(f.Scale.Table).Named(b.at("scale.table"))
	}
	purchasePaths, cvPaths := puaPaths(b, f.PUAPurchaseRate, f.PUACashValueRate)
	d.ScaleScalar = optional(b, f.ScaleScalar, "dividend_scale_scalar", 1)
	d.FirstDividendYear = orNone(b, f.FirstDividendYear, "first_dividend_year", 2)
	if f.OnPaidUp != nil && bool(*f.OnPaidUp) {
		b.addf("dividends_on_paid_up: %s", NoReducedPaidUp)
	}
	d.AccumulationRate = buildFlooredRate(b, f.AccumulationRate, "accumulation_rate", true, yamlx.AboveMinusOne) // blank: 0
	d.Scenario = yamlx.DeclaredValue(f, "Scenario", f.Scenario, d.Scenario)
	d.AccumulationWithdrawal = optional(b, f.AccumulationWithdrawal, "accumulation_withdrawal_by_policy_year", []float64{})
	d.TerminalDividend = optional(b, f.TerminalDividend, "terminal_dividend_per_1000_by_policy_year", []float64{})
	d.TerminalFromYear = orNone(b, f.TerminalFromYear, "terminal_dividend_from_year", 1)
	if f.InterestAdjustment != nil {
		var err error
		d.InterestAdjustment, err = f.InterestAdjustment.build(b.at("interest_adjustment"), base)
		b.add(err)
	}
	if schedule := f.ScaleByCalendarYear; schedule != nil {
		d.ScaleMultiplierSchedule = schedule.Varying.Named(b.at("scale_scalar_by_calendar_year"))
		d.ScaleMultiplierSchedule.setBlank([]float64{1})
		for _, v := range d.ScaleMultiplierSchedule.Values() {
			for i, rate := range v {
				b.add(yamlx.NonNegative(fmt.Sprintf("%s[%d]", b.at("scale_scalar_by_calendar_year"), i+1), rate))
			}
		}
		for y, s := range schedule.years {
			year, err := strconv.Atoi(strings.TrimSpace(y))
			if err != nil || year < 1000 || year > 9999 {
				b.addf("scale_scalar_by_calendar_year: %q must be a calendar year such as 2027", y)
			} else {
				b.add(yamlx.NonNegative(fmt.Sprintf("%s[%d]", b.at("scale_scalar_by_calendar_year"), year), s))
			}
			d.ScaleByCalendarYear = append(d.ScaleByCalendarYear, ScaleChange{Year: year, Scalar: s})
		}
	}
	slices.SortFunc(d.ScaleByCalendarYear, func(a, b ScaleChange) int { return a.Year - b.Year })
	if err := errors.Join(b.errs...); err != nil {
		return nil, err
	}

	// Each table file is read once, however many rules use it.
	loadScale := cached(base, LoadDividendScaleCSV)
	loadPUAScale := cached(base, func(p string) (*DividendScale, error) { return readScaleTable(p, puaScaleSpec) })
	var err error
	if !scalePaths.IsSet() { // blank: no dividends
		d.Scale = Flat(noDividendScale("dividend scale")).Named(key + ".scale.table")
	} else if d.Scale, err = mapVarying(scalePaths, blankNoScale(loadScale)); err != nil {
		return nil, fmt.Errorf("%s.scale.table: %w", key, err)
	}
	loadByAge := func(p string) (*AgeRates, error) { return loadAgeRates(p, puaScaleAgeSpec, nil) }
	switch {
	case puaScalePaths.IsSet() && !puaScalePaths.IsFlat() && d.PUAScaleBy == "attained_age":
		if d.PUAScalesByAge, err = mapVarying(puaScalePaths, blankNone(cached(base, loadByAge))); err != nil {
			return nil, fmt.Errorf("%s.pua_scale.table: %w", key, err)
		}
	case puaScalePaths.IsSet() && !puaScalePaths.IsFlat():
		if d.PUAScales, err = mapVarying(puaScalePaths, blankNone(loadPUAScale)); err != nil {
			return nil, fmt.Errorf("%s.pua_scale.table: %w", key, err)
		}
	case puaScalePath == "":
	case d.PUAScaleBy == "attained_age":
		if d.PUAScaleByAge, err = loadByAge(TablePath(base, puaScalePath)); err != nil {
			return nil, fmt.Errorf("%s.pua_scale.table: %w", key, err)
		}
	default:
		if d.PUAScale, err = loadPUAScale(puaScalePath); err != nil {
			return nil, fmt.Errorf("%s.pua_scale.table: %w", key, err)
		}
	}
	if d.PUAPurchaseRate, d.PUACashValueRate, err = loadPUARates(key, base, purchasePaths, cvPaths); err != nil {
		return nil, err
	}
	if err := checkPUAPurchase(key, d.PUAPurchaseRate, "paid-up additions are bought at"); err != nil {
		return nil, err
	}
	if d.InterestRates, err = loadInterestScenarios(src, base, key, f.InterestScenarios, f.Scenario, &d.Scenario); err != nil {
		return nil, err
	}
	return d, d.validate(!f.noTenors)
}

func (d *Dividends) validate(tenors bool) error {
	const key = "dividends"
	var errs []error
	errs = append(errs, NonNegative(&d.ScaleScalar, key+".dividend_scale_scalar")...)
	errs = append(errs, NonNegative(&d.TerminalScalar, key+".terminal_dividend_scalar")...)
	errs = append(errs, WholeAtLeast(&d.FirstDividendYear, key+".first_dividend_year", 1)...)
	errs = append(errs, WholeAtLeast(&d.TerminalFromYear, key+".terminal_dividend_from_year", 1)...)
	if d.InterestRates != nil && (d.Scenario < 1 || d.Scenario > len(d.InterestRates.Scenarios)) {
		errs = append(errs, fmt.Errorf("%s.scenario %d is not in %s (it has %d)", key, d.Scenario, d.InterestRates.LayoutFile, len(d.InterestRates.Scenarios)))
	}
	if tenors {
		for _, r := range d.AccumulationRate.Values() {
			errs = append(errs, checkTenor(key, d.InterestRates, key+".accumulation_rate", r.Source))
		}
	}
	if a := d.InterestAdjustment; a != nil && tenors {
		for _, r := range a.DividendRate.Values() {
			errs = append(errs, checkTenor(key, d.InterestRates, key+".interest_adjustment.dividend_rate", r.Source))
		}
	}
	errs = append(errs, Check(&d.AccumulationWithdrawal, key+".accumulation_withdrawal_by_policy_year", yamlx.Units)...)
	for _, xs := range d.TerminalDividend.Values() {
		errs = append(errs, yamlx.Hint(yamlx.Withins(key+".terminal_dividend_per_1000_by_policy_year", xs, 0, 1000), "per 1,000 of face"))
	}
	return errors.Join(errs...)
}

// methodKeys are the block's keys that belong to one method only: the
// bonus keys to reversionary_bonus, the scale's to scale.
func (f *dividendsFile) methodKeys() []modeKey {
	bonus, scale := []string{DividendMethodBonus}, []string{DividendMethodScale}
	return []modeKey{
		{"bonus", f.Bonus != nil, bonus}, {"terminal_bonus", f.TerminalBonus != nil, bonus}, {"cash_bonus", f.CashBonus != nil, bonus},
		{"option", f.Option != nil, scale},
		{"scale", f.Scale != nil, scale}, {"pua_scale", f.PUAScale != nil, scale}, {"pua_scale_by", f.PUAScaleBy != nil, scale},
		{"dividend_scale_scalar", f.ScaleScalar != nil, scale}, {"first_dividend_year", f.FirstDividendYear != nil, scale},
		{"dividends_on_paid_up", f.OnPaidUp != nil, scale}, {"pua_purchase_rate", f.PUAPurchaseRate != nil, scale},
		{"pua_purchase_age", f.PUAPurchaseAge != nil, scale}, {"pua_cash_value_rate", f.PUACashValueRate != nil, scale},
		{"terminal_dividend_scalar", f.TerminalScalar != nil, scale}, {"terminal_dividend_on_maturity", f.TerminalOnMaturity != nil, scale},
		{"premium_credit_on_exit", f.CreditOnExit != nil, scale}, {"premium_reduction_without_premiums", f.ReductionWithoutPremiums != nil, scale},
		{"anniversary_exits_get_dividend", f.AnniversaryExits != nil, scale}, {"post_mortem_dividend", f.PostMortem != nil, scale},
		{"scale_scalar_by_calendar_year", f.ScaleByCalendarYear != nil, scale},
		{"accumulation_rate", f.AccumulationRate != nil, scale}, {"interest_scenarios", f.InterestScenarios != nil, scale},
		{"scenario", f.Scenario != nil, scale}, {"accumulation_withdrawal_by_policy_year", f.AccumulationWithdrawal != nil, scale},
		{"terminal_dividend_per_1000_by_policy_year", f.TerminalDividend != nil, scale}, {"terminal_dividend_from_year", f.TerminalFromYear != nil, scale},
		{"interest_adjustment", f.InterestAdjustment != nil, scale},
	}
}

// buildBonus reads a block of method reversionary_bonus: the bonus,
// terminal_bonus and cash_bonus keys, and none of the scale's.
func (f *dividendsFile) buildBonus(base string) (*Dividends, error) {
	const key = "dividends"
	bk := &block{key: key}
	bk.add(otherModeKeys(bk, "method", DividendMethodBonus, f.methodKeys())...)
	// Under bonuses the scale's switches are fixed at the values the bonus
	// mechanics need: no post-mortem dividend (interim bonuses are their
	// own), no accumulations, no premium credit.
	d := &Dividends{Method: DividendMethodBonus, FirstDividendYear: Flat(1.0).Named(key + ".bonus.first_bonus_year"), Scenario: 1,
		TerminalFromYear: Flat(1.0).Named(key + ".terminal_dividend_from_year"),
		PUAScaleBy:       PUAScaleByValues[0], PUAPurchaseAge: PUAPurchaseAgeValues[0], CreditOnExit: CreditOnExitValues[0],
		ReductionWithoutPremiums: ReductionWithoutPremiumsValues[0], PostMortem: "none", Option: DividendOptionInforce,
		AccumulationRate: Flat(FlooredRate{Source: scenarios.RateSource{Scalar: 1}}).Named(key + ".accumulation_rate"), ScaleScalar: Flat(1.0),
		AccumulationWithdrawal: Flat([]float64{}), TerminalDividend: Flat([]float64{})}
	b := &Bonus{Kind: "compound", Interim: InterimBonusValues[0], TerminalPct: Flat([]float64{}), TerminalBase: TerminalBonusBases[0], TerminalFromYear: Flat(1.0).Named(key + ".terminal_bonus.from_year"),
		TerminalOnDeath: true, TerminalOnMaturity: true}
	b.TerminalPct.name = key + ".terminal_bonus.pct_of_total_by_policy_year" // as when given, so a written default reads the same
	d.Bonus = b
	var cvPaths Varying[string]
	if f.Bonus == nil { // blank: every key of it blank
		f.Bonus = &bonusFile{}
	}
	{
		bf := f.Bonus
		b.Kind = choice(bk, bf.Kind, "bonus.kind", b.Kind, BonusKinds...)
		if bf.DeclaredAt != nil && strings.ToLower(strings.TrimSpace(*bf.DeclaredAt)) == "calendar_year_end" {
			bk.addf("bonus.declared_at calendar_year_end is not yet supported (a hook): bonuses are declared at each policy anniversary")
		} else {
			choice(bk, bf.DeclaredAt, "bonus.declared_at", "", BonusDeclaredValues...)
		}
		b.Interim = choice(bk, bf.Interim, "bonus.interim_bonus", b.Interim, InterimBonusValues...)
		b.Rate = orNone(bk, bf.Rate, "bonus.rate_by_policy_year", []float64{})
		switch {
		case b.Kind != "super_compound" && bf.RateOnBonuses != nil:
			bk.addf("bonus.rate_on_bonuses_by_policy_year is for kind super_compound only (this is %s)", b.Kind)
		case b.Kind == "super_compound":
			b.RateOnBonuses = orNone(bk, bf.RateOnBonuses, "bonus.rate_on_bonuses_by_policy_year", []float64{})
		}
		if bf.RateByDeclaration != nil {
			var err error
			b.RateByDeclaration, err = buildDeclarations(bk.at("bonus.rate_by_declaration"), *bf.RateByDeclaration,
				func(at string, f bonusDeclarationFile) (BonusDeclaration, time.Time, error) {
					from, err := declarationDate(at, f.From)
					x := BonusDeclaration{From: from}
					errs := []error{err}
					x.Rate = yamlx.DeclaredValue(f, "Rate", f.Rate) // blank: 0
					switch {
					case b.Kind != "super_compound" && f.RateOnBonuses != nil:
						errs = append(errs, fmt.Errorf("%s.rate_on_bonuses is for kind super_compound only (this is %s)", at, b.Kind))
					case f.RateOnBonuses != nil:
						x.RateOnBonuses = *f.RateOnBonuses
					}
					for _, r := range []float64{x.Rate, x.RateOnBonuses} {
						errs = append(errs, yamlx.Hint(yamlx.Unit(at+": rate", r), "a decimal: 0.02 = 2%"))
					}
					return x, from, errors.Join(errs...)
				})
			bk.add(err)
		}
		d.FirstDividendYear = orNone(bk, bf.FirstYear, "bonus.first_bonus_year", 1)
		if bf.OnPaidUp != nil && bool(*bf.OnPaidUp) {
			bk.addf("bonus.bonuses_on_paid_up: %s", NoReducedPaidUp)
		}
		if bf.CashValueRate != nil && bf.CashValueRate.Table != nil { // blank: attached bonuses have no cash value
			cvPaths = tablePaths(bf.CashValueRate.Table).Named(bk.at("bonus.cash_value_rate.table"))
		}
	}
	if t := f.TerminalBonus; t != nil {
		// pct_of_total_by_policy_year or per_1000_of_sa_by_policy_year: an
		// empty list (the form's default) is as good as none.
		listed := func(v *Varying[[]float64]) bool {
			if v == nil {
				return false
			}
			for _, xs := range v.Values() {
				if len(xs) > 0 {
					return true
				}
			}
			return len(v.rules) > 1
		}
		pct, per := listed(t.Pct), listed(t.Per1000)
		const pctKey, perKey = "terminal_bonus.pct_of_total_by_policy_year", "terminal_bonus.per_1000_of_sa_by_policy_year"
		switch {
		case pct && per:
			bk.addf("%s and %s: give one or the other", pctKey, bk.at(perKey))
		case per || t.Per1000 != nil && t.Pct == nil:
			b.TerminalPct, b.TerminalPer1000, b.TerminalBase = orNone(bk, t.Per1000, perKey, []float64{}), true, "sa"
		default: // blank: none
			b.TerminalPct = orNone(bk, t.Pct, pctKey, []float64{})
		}
		if t.Base != nil {
			base, err := yamlx.Choice(bk.at("terminal_bonus.base"), *t.Base, TerminalBonusBases...)
			switch {
			case err != nil:
				bk.add(err)
			case b.TerminalPer1000 && base == "attached":
				bk.addf("terminal_bonus.base %s: per_1000_of_sa_by_policy_year is per 1,000 of the sum assured (base sa)", base)
			case b.TerminalPer1000:
				// sa, or the default as the form writes it: per 1,000 is on SA.
			default:
				b.TerminalBase = base
			}
		}
		declarations := func(name, value string, list *Varying[[]terminalDeclarationFile], hi float64) {
			if list == nil {
				return
			}
			var err error
			b.TerminalByDeclaration, err = buildDeclarations(bk.at("terminal_bonus."+name), *list,
				func(at string, f terminalDeclarationFile) (TerminalDeclaration, time.Time, error) {
					from, err := declarationDate(at, f.From)
					x := TerminalDeclaration{From: from}
					errs := []error{err}
					v, other := f.Pct, f.Per1000
					if value == "per_1000" {
						v, other = f.Per1000, f.Pct
					}
					switch {
					case other != nil:
						errs = append(errs, fmt.Errorf("%s: give %s (this is %s)", at, value, name))
					case v == nil: // blank: 0
					default:
						x.Value = *v
						errs = append(errs, yamlx.Within(at+"."+value, x.Value, 0, hi))
					}
					return x, from, errors.Join(errs...)
				})
			bk.add(err)
		}
		switch {
		case t.PctByDeclaration != nil && t.Per1000ByDeclaration != nil:
			bk.addf("terminal_bonus.pct_by_declaration and per_1000_by_declaration: give one or the other")
		case t.PctByDeclaration != nil && b.TerminalPer1000:
			bk.addf("terminal_bonus.pct_by_declaration goes with pct_of_total_by_policy_year; with per_1000_of_sa_by_policy_year give per_1000_by_declaration")
		case t.Per1000ByDeclaration != nil && !b.TerminalPer1000:
			bk.addf("terminal_bonus.per_1000_by_declaration goes with per_1000_of_sa_by_policy_year")
		default:
			declarations("pct_by_declaration", "pct", t.PctByDeclaration, 5)
			declarations("per_1000_by_declaration", "per_1000", t.Per1000ByDeclaration, 10000)
		}
		b.TerminalFromYear = orNone(bk, t.FromYear, "terminal_bonus.from_year", 1)
		if t.On != nil {
			b.TerminalOnDeath, b.TerminalOnMaturity = false, false
			for _, x := range *t.On {
				on, err := yamlx.Choice(bk.at("terminal_bonus.on"), x, "death", "maturity", "surrender")
				switch on {
				case "death":
					b.TerminalOnDeath = true
				case "maturity":
					b.TerminalOnMaturity = true
				case "surrender":
					b.TerminalOnSurrender = true
				default:
					bk.add(err)
				}
			}
		}
	}
	if f.CashBonus != nil {
		b.Cash = bool(*f.CashBonus)
	}
	if err := errors.Join(bk.errs...); err != nil {
		return nil, err
	}
	var err error
	if b.CashValueRate, err = mapVarying(cvPaths, cached(base, LoadBonusCashValuesCSV)); err != nil {
		return nil, fmt.Errorf("%s.bonus.cash_value_rate.table: %w", key, err)
	}
	return d, d.validateBonus()
}

func (d *Dividends) validateBonus() error {
	const key = "dividends"
	b := d.Bonus
	var errs []error
	terminal, hi := "terminal_bonus.pct_of_total_by_policy_year", 5.0
	if b.TerminalPer1000 {
		terminal, hi = "terminal_bonus.per_1000_of_sa_by_policy_year", 10000
	}
	for _, r := range []struct {
		name string
		v    Varying[[]float64]
		hi   float64
	}{
		{"bonus.rate_by_policy_year", b.Rate, 1},
		{"bonus.rate_on_bonuses_by_policy_year", b.RateOnBonuses, 1},
		{terminal, b.TerminalPct, hi},
	} {
		for _, xs := range r.v.Values() {
			errs = append(errs, yamlx.Hint(yamlx.Withins(key+"."+r.name, xs, 0, r.hi), "a decimal: 0.02 = 2%"))
		}
	}
	errs = append(errs, WholeAtLeast(&d.FirstDividendYear, key+".bonus.first_bonus_year", 1)...)
	errs = append(errs, WholeAtLeast(&b.TerminalFromYear, key+".terminal_bonus.from_year", 1)...)
	return errors.Join(errs...)
}

// ReadDividends reads a dividends block (YAML text holding the block's
// keys under dividends:) through the loader's checks, its tables read
// relative to base (the liability file's path), as the loader does: the
// GUI's read-back puts the block in words from what it builds. A rate read
// from a scenario tenor is not checked against a scenario file (the
// projection names it).
func ReadDividends(raw []byte, base string) (*Dividends, error) {
	var f struct {
		Dividends *dividendsFile `yaml:"dividends"`
	}
	if err := yamlx.Decode(raw, &f); err != nil {
		return nil, err
	}
	if f.Dividends == nil {
		return nil, errors.New("dividends: the block is empty")
	}
	f.Dividends.noTenors = true
	if err := errors.Join(resolveTables(&f, base)...); err != nil {
		return nil, err
	}
	return f.Dividends.build(nil, base)
}

// blankNoScale is load with a blank path read as no dividends (a scale of
// 0).
func blankNoScale(load func(string) (*DividendScale, error)) func(string) (*DividendScale, error) {
	return func(p string) (*DividendScale, error) {
		if strings.TrimSpace(p) == "" {
			return noDividendScale("dividend scale"), nil
		}
		return load(p)
	}
}
