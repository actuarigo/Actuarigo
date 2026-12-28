package assumptions

// Guaranteed lifetime withdrawal benefit (GLWB) rider on a deferred
// annuity: the glwb block inside fixed_indexed_annuity (an FIA) or
// account_value (an FDA), the same keys in both (projection/glwb.go). In
// YAML:
//
//	glwb:
//	  roll_up: {rate: 0.07, type: simple, years: 10, until_first_withdrawal: true, from: issue}
//	  ratchet: annual                     # or none
//	  ratchet_after_withdrawals: true     # optional; default true
//	  withdrawal_pct_by_age:              # vary; attained age at first withdrawal -> annual %
//	    - {age: 55, value: 0.040}
//	    - {age: 65, value: 0.050}
//	  utilization_by_age: [{age: 60, value: 0.10}, {age: 70, value: 0.80}]   # vary; or utilization_by_policy_year: [...]
//	  efficiency: 1.0                     # optional; default 1
//	  excess_treatment: pro_rata          # optional; or dollar_for_dollar
//	  fee_pct_of_benefit_base: 0.0095     # optional; default 0
//	  lapse_factor_by_moneyness: [{moneyness: 1.0, value: 1.0}, {moneyness: 2.0, value: 0.2}]   # optional
//	  lives: single                       # optional; joint is not yet supported
//	  benefit_base_bonus_pct: 0.35        # optional; default 0
//	  benefit_base_bonus_months: 12       # optional; default 12
//	  income_increase: credited_interest  # optional; or none (default)
//	  income_available: {after_policy_years: 10, min_age: 60}   # optional; both keys optional
//	  fee_timing: annual                  # optional; or monthly (default)
//
// roll_up may instead be {type: credited_interest_multiple, multiplier:
// 1.5, years: 10}, with rate optional (added to the multiple: stacking).
//
// withdrawal_pct_by_age may instead be withdrawal_pct_table, a standard
// table (standardtable.go) of the annual withdrawal share by attained age
// at the first withdrawal (attained_age) and years waited (years_waited:
// whole policy years from issue to the first withdrawal), held flat
// outside its ages and its years; its key columns (any in-force field)
// give a table per combination. Give one of the two.
//
// The block may instead be a list of designs, each a block with a name
// ({name: INC7, ...}): a record's glwb_rider names the one it holds, a
// blank one none (the in-force file's codes are matched to the names in
// the layout's code table). One block (no list) is held by every policy,
// and glwb_rider is not read.
//
// Step tables (by age or moneyness) give the value at the largest point at
// or below the one looked up, held flat outside the table: below its first
// point the first value applies. Points must increase.
// utilization_by_policy_year is a vector by policy year (the last repeats).
// Utilization is cumulative, so its values may not decrease.

import (
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// GLWBRollUpType is how the benefit base rolls up.
type GLWBRollUpType string

const (
	RollUpCompound GLWBRollUpType = "compound" // base × (1 + rate) at each anniversary
	RollUpSimple   GLWBRollUpType = "simple"   // + rate × the roll-up base at each anniversary
	// RollUpCreditedInterest: base × (1 + rate + multiplier × the policy
	// year's credited rate) at each anniversary.
	RollUpCreditedInterest GLWBRollUpType = "credited_interest_multiple"
)

// GLWBIncomeIncrease is how the guaranteed income grows once it has
// started.
type GLWBIncomeIncrease string

const (
	IncomeIncreaseNone     GLWBIncomeIncrease = "none"
	IncomeIncreaseCredited GLWBIncomeIncrease = "credited_interest" // × (1 + multiplier × the year's credited rate) at each anniversary
)

// GLWBRollUpFrom is where the roll-up years are counted from.
type GLWBRollUpFrom string

const (
	RollUpFromIssue     GLWBRollUpFrom = "issue"
	RollUpFromValuation GLWBRollUpFrom = "valuation"
)

// GLWBRatchet is when the benefit base steps up to the account value.
type GLWBRatchet string

const (
	RatchetAnnual GLWBRatchet = "annual" // at each policy anniversary
	RatchetNone   GLWBRatchet = "none"
)

// GLWBExcess is how a withdrawal beyond the guaranteed amount reduces the
// benefit base.
type GLWBExcess string

const (
	ExcessProRata         GLWBExcess = "pro_rata"          // in the proportion the excess takes of the account value
	ExcessDollarForDollar GLWBExcess = "dollar_for_dollar" // by the excess itself
)

// GLWBRollUp is the benefit base roll-up. Rate 0 is none, unless the type
// is RollUpCreditedInterest.
type GLWBRollUp struct {
	Rate float64
	Type GLWBRollUpType
	// Multiplier is the multiple of the policy year's credited rate a
	// RollUpCreditedInterest roll-up adds.
	Multiplier float64
	// Years is how many anniversaries roll the base up, counted from From.
	Years int
	From  GLWBRollUpFrom
	// UntilFirstWithdrawal stops a contract's roll-up once it has started
	// withdrawing.
	UntilFirstWithdrawal bool
}

// Step is one point of a step table: Value applies from At up to the next
// point.
type Step struct {
	At    float64
	Value float64
}

// StepAt is a step table's value at x: the value of the last point at or
// below x, or the first point's below the table. 0 for an empty table.
func StepAt(steps []Step, x float64) float64 {
	if len(steps) == 0 {
		return 0
	}
	v := steps[0].Value
	for _, s := range steps {
		if s.At > x {
			break
		}
		v = s.Value
	}
	return v
}

// GLWB is a guaranteed lifetime withdrawal benefit rider's terms.
type GLWB struct {
	// Name is a design's name in a list of designs; "" for the one block.
	Name                    string
	RollUp                  GLWBRollUp
	Ratchet                 GLWBRatchet
	RatchetAfterWithdrawals bool
	// WithdrawalPct is the annual guaranteed withdrawal, as a share of the
	// benefit base, by attained age at the first withdrawal.
	WithdrawalPct   Varying[[]Step]
	WithdrawalRates Varying[[]float64]
	// WithdrawalTable, when set (withdrawal_pct_table), is the withdrawal
	// share by attained age at the first withdrawal and years waited, in
	// place of WithdrawalPct.
	WithdrawalTable *GLWBWithdrawalTable
	// Utilization is the cumulative share of contracts withdrawing: by
	// attained age (UtilizationByAge), or else by policy year
	// (UtilizationByPolicyYear, a vector).
	UtilizationByAge        Varying[[]Step]
	UtilizationByPolicyYear Varying[[]float64]
	ByPolicyYear            bool // utilization is by policy year
	// Efficiency is the share of the guaranteed amount a withdrawing
	// contract takes.
	Efficiency      float64
	ExcessTreatment GLWBExcess
	// FeePct is the annual rider fee as a share of the benefit base (or of
	// the account value, FeeOnAV), deducted from the account value; for
	// the first FeeYears policy years only (0: for life).
	FeePct   float64
	FeeOnAV  bool
	FeeYears int
	// LapseFactor multiplies the surrender rate by moneyness (benefit base
	// ÷ account value); empty means none.
	LapseFactor []Step
	// BaseBonus is the bonus on each premium paid in the first
	// BaseBonusMonths policy months that the benefit base gets (premium ×
	// (1 + BaseBonus)); the account value gets the premium alone.
	BaseBonus       float64
	BaseBonusMonths int
	// IncomeIncrease is how the guaranteed amount grows after withdrawals
	// start.
	IncomeIncrease GLWBIncomeIncrease
	// IncomeAfterYears and IncomeMinAge are when lifetime withdrawals may
	// start: from policy month IncomeAfterYears × 12 and attained age
	// IncomeMinAge (0 for no condition).
	IncomeAfterYears, IncomeMinAge int
	// FeeAnnual takes the year's fee once, in the last month of each policy
	// year, on the benefit base then (fee_timing: annual); else monthly.
	FeeAnnual bool
	// PerPolicy builds the rider for a policy when the file gives any of
	// its numbers per policy (UI03, items.go); nil when it gives none. The
	// rider itself is then built on the leaves' defaults.
	PerPolicy *ItemPolicy[*GLWB]
}

// CreditedMultiplier is the multiple of the policy year's credited rate the
// rider's roll-up and income increase use: the roll-up's multiplier for a
// credited_interest_multiple roll-up, else 1.
func (g *GLWB) CreditedMultiplier() float64 {
	if g.RollUp.Type == RollUpCreditedInterest {
		return g.RollUp.Multiplier
	}
	return 1
}

// PolicyGLWB is a GLWB resolved for one policy.
type PolicyGLWB struct {
	*GLWB
	WithdrawalPct []Step
	// withdrawals is the policy's grid of WithdrawalTable; nil without one.
	withdrawals       *stdGrid
	withdrawalRates   RepeatingVector
	withdrawalsAnnual *stdAnnual
	// Utilization is by attained age (UtilizationByAge) or by policy year
	// (UtilizationByPolicyYear), as GLWB.ByPolicyYear says.
	UtilizationByAge        []Step
	UtilizationByPolicyYear RepeatingVector
	UtilizationIndex        ListIndex // where the policy's months fall in UtilizationByPolicyYear
}

// For resolves the rider for a policy; nil for no rider.
func (g *GLWB) For(p Policy) (*PolicyGLWB, error) {
	if g == nil {
		return nil, nil
	}
	if g.PerPolicy != nil { // numbers per policy: the policy's own rider
		own, err := g.PerPolicy.For(p)
		if err != nil {
			return nil, err
		}
		g = own
	}
	out := &PolicyGLWB{GLWB: g}
	var e1, e2, e3, e5 error
	out.WithdrawalPct, e1 = g.WithdrawalPct.For(p)
	out.withdrawalRates, e5 = g.WithdrawalRates.For(p)
	out.UtilizationByAge, e2 = g.UtilizationByAge.For(p)
	out.UtilizationByPolicyYear, e3 = g.UtilizationByPolicyYear.For(p)
	out.UtilizationIndex = ListIndexFor(g.UtilizationByPolicyYear, p)
	var e4 error
	if g.WithdrawalTable != nil {
		out.withdrawals, e4 = g.WithdrawalTable.block(p) // the error names the input
		if e4 == nil && out.withdrawals.alternative {
			bound := out.withdrawals.bindAnnual(p, 0)
			out.withdrawalsAnnual = &bound
		}
	}
	if err := errors.Join(e1, e2, e3, e4, e5); err != nil {
		return nil, err
	}
	return out, nil
}

// Withdrawal is the annual guaranteed withdrawal, as a share of the
// benefit base, of a contract first withdrawing at attained age age after
// waited whole policy years: from the withdrawal table when the rider has
// one, else from withdrawal_pct_by_age at the age.
func (p *PolicyGLWB) Withdrawal(age, waited int) float64 {
	if p.withdrawalsAnnual != nil {
		x, _ := p.withdrawalsAnnual.at(waited + 1)
		return x
	}
	if p.withdrawalRates != nil {
		return p.withdrawalRates.At(waited + 1)
	}
	if p.withdrawals == nil {
		return StepAt(p.WithdrawalPct, float64(age))
	}
	v, _ := p.withdrawals.at(age, waited) // both indexes hold outside the rows
	return v
}

// GLWBWithdrawalTable is withdrawal_pct_table (see the top of this file).
type GLWBWithdrawalTable struct {
	// Path is the file as the YAML names it.
	Path  string
	grid  *stdGrid
	keyed *stdKeyed[*stdGrid] // nil without key columns
}

// block is a policy's grid: its combination's of a table with key columns
// (no withdrawal, the blank meaning, for a policy matching none).
func (t *GLWBWithdrawalTable) block(p Policy) (*stdGrid, error) {
	if t.keyed != nil {
		return t.keyed.of(p), nil
	}
	return t.grid, nil
}

func (t *GLWBWithdrawalTable) standardTables() []stdTabled {
	if t == nil {
		return nil
	}
	return keyedTables(t.keyed)
}

// glwbWithdrawalSpec is how a withdrawal_pct_table is read.
var glwbWithdrawalSpec = stdSpecOf(reflect.TypeFor[glwbFile](), "withdrawal_pct_table", stdSpec{what: "withdrawal_pct_table", units: yamlx.TableUnitRate, lo: 0, hi: 1})

// LoadGLWBWithdrawalTable reads a withdrawal_pct_table file: shares from 0
// to 1 by attained age and years waited.
func LoadGLWBWithdrawalTable(path string) (*GLWBWithdrawalTable, error) {
	st, err := readStandard(path, glwbWithdrawalSpec)
	if err != nil {
		return nil, err
	}
	path = st.tab.file // the file, its between read
	none := &stdGrid{name: path, ax: [2]stdAxis{{kind: IndexAttainedAge}, {kind: IndexYearsWaited}}, cells: []float64{0}}
	g, err := standardOf(st, func(g *stdGrid) (*stdGrid, error) { return g, nil }, none, func(k *stdKeyed[*stdGrid]) *stdGrid {
		return &stdGrid{name: path, keyedBy: k}
	})
	if err != nil {
		return nil, err
	}
	if g.keyedBy != nil {
		return &GLWBWithdrawalTable{Path: path, keyed: g.keyedBy}, nil
	}
	return &GLWBWithdrawalTable{Path: path, grid: g}, nil
}

// What a run uses for an income rider's yes/no choices that the file leaves
// out. The loader and the riders page (internal/gui, liabilityItemMeta) both read
// them from here.
const (
	BlankRollUpUntilFirstWithdrawal = true
	BlankRatchetAfterWithdrawals    = true
)

// glwbFile is the glwb block as the file gives it: one block, or one
// design of a list (with its name).
type glwbFile struct {
	Name                    *string              `yaml:"name"`                                                                          // a design of a list: required there, refused in one block
	RollUp                  *rollUpFile          `yaml:"roll_up"`                                                                       // optional; default none
	Ratchet                 *string              `yaml:"ratchet"`                                                                       // optional; default annual
	RatchetAfterWithdrawals *bool                `yaml:"ratchet_after_withdrawals"`                                                     // optional; default true
	WithdrawalPct           *stepTableFile       `yaml:"withdrawal_pct_by_age" indexes:"attained_age" index_scope:"policy"`             // or withdrawal_pct_table
	WithdrawalTable         *tableRef            `yaml:"withdrawal_pct_table" indexes:"attained_age,years_waited" index_scope:"policy"` // or withdrawal_pct_by_age; each index holds outside the rows
	UtilizationByAge        *stepTableFile       `yaml:"utilization_by_age" indexes:"attained_age" index_scope:"policy" read:"monthly"` // one of the two utilization keys
	UtilizationByPolicyYear *Varying[[]float64]  `yaml:"utilization_by_policy_year" read:"monthly" blank:"0" blankclass:"feature"`      // one of the two utilization keys
	Efficiency              *float64             `yaml:"efficiency" blank:"1" blankclass:"multiplicative"`                              // optional; default 1
	ExcessTreatment         *string              `yaml:"excess_treatment"`                                                              // optional; default pro_rata
	FeePct                  *float64             `yaml:"fee_pct" blank:"0" blankclass:"additive" meaning:"fee_base"`                    // optional; default 0
	OldFeePct               *float64             `yaml:"fee_pct_of_benefit_base" deprecated:"fee_pct" blank:"0" blankclass:"additive"`  // fee_pct's old name, read with a warning (Renames)
	FeeBase                 *string              `yaml:"fee_base"`                                                                      // optional; default benefit_base
	FeeYears                *int                 `yaml:"fee_years" blank:"for life" blankclass:"additive"`                              // optional; default for life
	LapseFactor             []moneynessFile      `yaml:"lapse_factor_by_moneyness"`                                                     // optional; default none
	Lives                   *string              `yaml:"lives"`                                                                         // optional; single (joint is not yet supported)
	BaseBonus               *float64             `yaml:"benefit_base_bonus_pct" blank:"0" blankclass:"additive"`                        // optional; default 0
	BaseBonusMonths         *int                 `yaml:"benefit_base_bonus_months" blank:"12" blankclass:"feature"`                     // optional; default 12
	IncomeIncrease          *string              `yaml:"income_increase"`                                                               // optional; default none
	IncomeAvailable         *incomeAvailableFile `yaml:"income_available"`                                                              // optional; default from issue, any age
	FeeTiming               *string              `yaml:"fee_timing"`                                                                    // optional; default monthly
	// Reads are the rider's numbers given per policy ({from_inforce},
	// {from_table}, a rule list: items.go), built again per policy
	// (GLWB.PerPolicy).
	Reads ItemReads `yaml:"-"`
}

// glwbPlain is glwbFile with no decoder of its own, for DecodeItem.
type glwbPlain glwbFile

// UnmarshalYAML reads a rider (or design), its numbers per policy where
// the file gives them so (items.go).
func (f *glwbFile) UnmarshalYAML(unmarshal func(any) error) error {
	var p glwbPlain
	reads, err := DecodeItem(unmarshal, &p)
	*f = glwbFile(p)
	f.Reads = reads
	return err
}

type incomeAvailableFile struct {
	AfterPolicyYears *int `yaml:"after_policy_years" blank:"0" blankclass:"feature"` // optional
	MinAge           *int `yaml:"min_age" blank:"0" blankclass:"feature"`            // optional
}

type rollUpFile struct {
	Rate                 *float64 `yaml:"rate" blank:"0" blankclass:"rate" kindby:"roll_up.type"`
	Type                 *string  `yaml:"type"`                                                            // optional; default compound
	Multiplier           *float64 `yaml:"multiplier" blank:"0" blankclass:"feature" kindby:"roll_up.type"` // credited_interest_multiple only; blank: 0, as the rider runs it (no multiple of the credited rate)
	Years                *int     `yaml:"years" blank:"0" blankclass:"feature" meaning:"roll_up.from"`
	UntilFirstWithdrawal *bool    `yaml:"until_first_withdrawal"` // optional; default true
	From                 *string  `yaml:"from"`                   // optional; default issue
}

// ageStepFile is one point of a table by age.
type ageStepFile struct {
	Age   *int     `yaml:"age" blank:"0" blankclass:"feature"`
	Value *float64 `yaml:"value" blank:"0" blankclass:"feature"`
}

type moneynessFile struct {
	Moneyness *float64 `yaml:"moneyness" blank:"0" blankclass:"feature"`
	Value     *float64 `yaml:"value" blank:"0" blankclass:"feature"`
}

// stepTableFile is a table by age, one for every policy or varying by
// policy. A plain table is a list of {age, value}; a list whose first item
// has no age is a list of rules, each with a table as its value.
type stepTableFile struct {
	v     Varying[ageStepsFile]
	rates Varying[[]float64]
}

// loadTable reads the table's {from_table: file} (resolveTables, through
// the unexported Varying; UI04).
func (s *stepTableFile) loadTable(base string) error {
	if err := errors.Join(s.v.loadTable(base), s.rates.loadTable(base)); err != nil {
		return err
	}
	if s.rates.table == nil || s.rates.table.indexed {
		return nil
	}
	// A table of single values retains the original by-age step form.
	v, err := mapVarying(s.rates, func(rates []float64) (ageStepsFile, error) {
		return ageStepsFile{}.FromNumber(rates[0])
	})
	s.v, s.rates = v, Varying[[]float64]{}
	return err
}

// readsRates reports whether the table is a {from_table: file} by age, read
// or still to be read (ReadGLWB).
func (s *stepTableFile) readsRates() bool { return s.rates.IsSet() || s.rates.fromTable != nil }

func (s *stepTableFile) declareIndexes(ix []string) { s.rates.declareIndexes(ix) }
func (s *stepTableFile) readMonthly()               { s.rates.readMonthly() }

func (s *stepTableFile) rateSchedule(key string, cumulative bool) (Varying[[]float64], error) {
	v := s.rates.Named(key)
	v.setBlank([]float64{0})
	for _, run := range ListRuns(v) {
		for i, x := range run.Values {
			if err := yamlx.Unit(fmt.Sprintf("%s[%d]", key, i), x); err != nil {
				return v, err
			}
			if cumulative && i > 0 && x < run.Values[i-1] {
				return v, fmt.Errorf("%s: %v is below %v: utilization is cumulative", key, x, run.Values[i-1])
			}
		}
	}
	return v, nil
}

// ageStepsFile is a table by age as the file gives it.
type ageStepsFile []ageStepFile

// FromNumber is one share at every age: a table by age read per policy
// from an in-force column or a table of numbers (UI04: the standard
// field's In-force and Table).
func (ageStepsFile) FromNumber(x float64) (ageStepsFile, error) {
	age := 0
	return ageStepsFile{{Age: &age, Value: &x}}, nil
}

func (s *stepTableFile) UnmarshalYAML(unmarshal func(any) error) error {
	var m map[string]any
	if err := unmarshal(&m); err == nil {
		if _, ok := m[fromTableKey]; ok {
			if err := s.rates.UnmarshalYAML(unmarshal); err != nil {
				return err
			}
			s.rates.fromTable.allowFlat = true
			return nil
		}
	}
	var raw []map[string]any
	if err := unmarshal(&raw); err == nil && len(raw) > 0 {
		if _, ok := raw[0]["age"]; ok {
			var steps ageStepsFile
			if err := unmarshal(&steps); err != nil {
				return err
			}
			s.v = Flat(steps)
			return nil
		}
	}
	return unmarshal(&s.v)
}

// build checks one table of the block at key: ages increase, values are
// shares in [0, 1] and, when cumulative, do not decrease.
func (s *stepTableFile) build(key string, cumulative bool) (Varying[[]Step], error) {
	s.v.name = key
	return mapVarying(s.v, func(rows ageStepsFile) ([]Step, error) {
		// A row with a blank age is not used; a blank value is 0; no rows
		// is 0 at every age.
		rows = slices.DeleteFunc(slices.Clone(rows), func(r ageStepFile) bool { return r.Age == nil })
		if len(rows) == 0 {
			return []Step{{At: 0, Value: 0}}, nil
		}
		var errs []error
		out := make([]Step, len(rows))
		for i, r := range rows {
			at := fmt.Sprintf("%s[%d]", key, i)
			if r.Value == nil {
				r.Value = new(float64)
			}
			{
				out[i] = Step{At: float64(*r.Age), Value: *r.Value}
				if err := yamlx.NonNegativeInt(at+".age", *r.Age); err != nil {
					errs = append(errs, err)
				}
				if err := yamlx.Unit(at+".value", *r.Value); err != nil {
					errs = append(errs, err)
				}
				if i > 0 && r.Age != nil && rows[i-1].Age != nil && *r.Age <= *rows[i-1].Age {
					errs = append(errs, fmt.Errorf("%s.age = %d must be above the age before it (%d)", at, *r.Age, *rows[i-1].Age))
				}
				if cumulative && i > 0 && rows[i-1].Value != nil && *r.Value < *rows[i-1].Value {
					errs = append(errs, fmt.Errorf("%s.value = %v is below the value before it (%v): utilization is cumulative", at, *r.Value, *rows[i-1].Value))
				}
			}
		}
		return out, errors.Join(errs...)
	})
}

// The fee bases (fee_base).
const (
	feeOnBenefitBase  = "benefit_base"
	feeOnAccountValue = "account_value"
)

// glwbBlockFile is the glwb key: one block, or a list of designs.
type glwbBlockFile struct {
	one  *glwbFile
	list []glwbFile
}

// loadTable reads every table a rider reads (from_table: its numbers per
// policy, items.go, and its tables by age, UI04), relative to the file at
// base: resolveTables finds the block here, its riders being unexported.
func (g *glwbBlockFile) loadTable(base string) error {
	var errs []error
	if g.one != nil {
		errs = append(errs, resolveTables(g.one, base)...)
	}
	for i := range g.list {
		errs = append(errs, resolveTables(&g.list[i], base)...)
	}
	return errors.Join(errs...)
}

func (g *glwbBlockFile) UnmarshalYAML(unmarshal func(any) error) error {
	var seq []any
	if err := unmarshal(&seq); err == nil {
		return unmarshal(&g.list)
	}
	g.one = &glwbFile{}
	return unmarshal(g.one)
}

// build checks the glwb key inside the block at parent: one block (one,
// with every policy holding it) or a list of designs, each named once.
func (g *glwbBlockFile) build(parent string) (one *GLWB, designs []*GLWB, errs []error) {
	key := parent + ".glwb"
	if g.one != nil {
		if g.one.Name != nil {
			errs = append(errs, fmt.Errorf("%s.name: one glwb block is held by every policy and has no name; give a list of named designs for several", key))
		}
		one, more := g.one.build(key)
		return one, nil, append(errs, more...)
	}
	if len(g.list) == 0 {
		return nil, nil, []error{fmt.Errorf("%s: give one block, or a list of at least one design", key)}
	}
	names := listNames{}
	for i := range g.list {
		at := fmt.Sprintf("%s[%d]", key, i)
		d, more := g.list[i].build(at)
		errs = append(errs, more...)
		switch name := strings.TrimSpace(val(g.list[i].Name, "")); {
		case name == "": // blank: named by its place, design_1
			d.Name = "design_" + listPlace(at)
			errs = append(errs, names.twice(at, d.Name))
		case strings.EqualFold(name, GLWBNone):
			errs = append(errs, fmt.Errorf("%s.name: %q means no rider in glwb_rider; give the design another name", at, name))
		default:
			d.Name = name
			errs = append(errs, names.twice(at, name))
		}
		designs = append(designs, d)
	}
	return nil, designs, slices.DeleteFunc(errs, func(e error) bool { return e == nil })
}

// oldFeeKeys are the keys where the glwb key at parent gives fee_pct by
// its old name, fee_pct_of_benefit_base (Renames): one block's, or each
// design's.
func (g *glwbBlockFile) oldFeeKeys(parent string) []string {
	key := parent + ".glwb"
	if g == nil {
		return nil
	}
	if g.one != nil {
		if g.one.OldFeePct != nil {
			return []string{key + ".fee_pct_of_benefit_base"}
		}
		return nil
	}
	var out []string
	for i := range g.list {
		if g.list[i].OldFeePct != nil {
			out = append(out, fmt.Sprintf("%s[%d].fee_pct_of_benefit_base", key, i))
		}
	}
	return out
}

// GLWBNone is the glwb_rider value (as is a blank) for a policy holding no
// design.
const GLWBNone = "none"

// build checks one glwb block (or design) at key.
func (f *glwbFile) build(key string) (*GLWB, []error) {
	g, errs := f.buildOnce(key)
	if f.Reads.Any() {
		file := *f
		g.PerPolicy = NewItemPolicy(key, key, file.Reads, func(reads ItemReads, p Policy) (*GLWB, error) {
			ff, err := ReadItem(file, reads, p)
			if err != nil {
				return nil, err
			}
			own, errs := ff.buildOnce(key)
			// As the basis' rider: its design's name and its withdrawal
			// table, loaded after the build (loadGLWBTables).
			own.Name, own.WithdrawalTable = g.Name, g.WithdrawalTable
			return own, errors.Join(errs...)
		})
	}
	return g, errs
}

// buildOnce is build for the file as it is: the basis' rider, or a
// policy's (its numbers set, GLWB.PerPolicy).
func (f *glwbFile) buildOnce(key string) (*GLWB, []error) {
	g := &GLWB{Ratchet: RatchetAnnual, RatchetAfterWithdrawals: BlankRatchetAfterWithdrawals, Efficiency: 1, ExcessTreatment: ExcessProRata}
	b := &block{key: key}
	if r := f.RollUp; r != nil {
		g.RollUp = GLWBRollUp{Type: RollUpCompound, From: RollUpFromIssue, UntilFirstWithdrawal: BlankRollUpUntilFirstWithdrawal}
		g.RollUp.Type = choice(b, r.Type, "roll_up.type", g.RollUp.Type, RollUpCompound, RollUpSimple, RollUpCreditedInterest)
		credited := g.RollUp.Type == RollUpCreditedInterest
		switch {
		case r.Rate != nil: // blank: 0
			if g.RollUp.Rate = *r.Rate; *r.Rate < 0 || *r.Rate >= 1 || math.IsNaN(*r.Rate) {
				b.add(&yamlx.ValueError{Key: b.at("roll_up.rate"), Value: *r.Rate, Rule: "must be in [0, 1)"})
			}
		}
		switch {
		case credited && r.Multiplier == nil: // blank: 0
		case !credited && r.Multiplier != nil:
			b.addf("roll_up.multiplier is for type credited_interest_multiple")
		case credited:
			g.RollUp.Multiplier = checked(b, r.Multiplier, "roll_up.multiplier", yamlx.NonNegative)
		}
		g.RollUp.Years = checked(b, r.Years, "roll_up.years", yamlx.NonNegativeInt) // blank: 0
		g.RollUp.From = choice(b, r.From, "roll_up.from", g.RollUp.From, RollUpFromIssue, RollUpFromValuation)
		g.RollUp.UntilFirstWithdrawal = yamlx.DeclaredValue(r, "UntilFirstWithdrawal", r.UntilFirstWithdrawal, g.RollUp.UntilFirstWithdrawal)
	}
	g.Ratchet = choice(b, f.Ratchet, "ratchet", g.Ratchet, RatchetAnnual, RatchetNone)
	g.RatchetAfterWithdrawals = yamlx.DeclaredValue(f, "RatchetAfterWithdrawals", f.RatchetAfterWithdrawals, g.RatchetAfterWithdrawals)
	switch {
	case f.WithdrawalPct != nil && f.WithdrawalTable != nil:
		b.errorf("give withdrawal_pct_by_age or withdrawal_pct_table, not both")
	case f.WithdrawalTable != nil:
		if p := strings.TrimSpace(string(*f.WithdrawalTable)); p == "" { // blank: 0 at every age
			g.WithdrawalPct = Flat([]Step{{At: 0, Value: 0}}).Named(b.at("withdrawal_pct_by_age"))
		} else {
			g.WithdrawalTable = &GLWBWithdrawalTable{Path: p}
		}
	case f.WithdrawalPct != nil && f.WithdrawalPct.readsRates():
		var err error
		g.WithdrawalRates, err = f.WithdrawalPct.rateSchedule(b.at("withdrawal_pct_by_age"), false)
		b.add(err)
	case f.WithdrawalPct != nil:
		var err error
		g.WithdrawalPct, err = f.WithdrawalPct.build(b.at("withdrawal_pct_by_age"), false)
		b.add(err)
	default: // blank: 0 at every age
		g.WithdrawalPct = Flat([]Step{{At: 0, Value: 0}}).Named(b.at("withdrawal_pct_by_age"))
	}
	switch {
	case f.UtilizationByAge != nil && f.UtilizationByPolicyYear != nil:
		b.errorf("give utilization_by_age or utilization_by_policy_year, not both")
	case f.UtilizationByAge != nil && f.UtilizationByAge.readsRates():
		var err error
		g.ByPolicyYear = true
		g.UtilizationByPolicyYear, err = f.UtilizationByAge.rateSchedule(b.at("utilization_by_age"), true)
		b.add(err)
	case f.UtilizationByAge != nil:
		var err error
		g.UtilizationByAge, err = f.UtilizationByAge.build(b.at("utilization_by_age"), true)
		b.add(err)
	case f.UtilizationByPolicyYear != nil:
		g.ByPolicyYear, g.UtilizationByPolicyYear = true, f.UtilizationByPolicyYear.Named(b.at("utilization_by_policy_year"))
		g.UtilizationByPolicyYear.blankRulesAs([]float64{0}) // a rule with no value: no withdrawals start, as left out
		for _, xs := range g.UtilizationByPolicyYear.Values() {
			if len(xs) == 0 {
				b.addf("utilization_by_policy_year: give at least one rate")
			}
			for i, x := range xs {
				if err := yamlx.Unit(fmt.Sprintf("%s[%d]", b.at("utilization_by_policy_year"), i), x); err != nil {
					b.add(err)
				}
			}
		}
		// Cumulative along time: a list by year as it runs; a table by two
		// indexes along each of its axes (ListRuns), as every index
		// advances with the policy, not across its cells in file order.
		for _, run := range ListRuns(g.UtilizationByPolicyYear) {
			xs := run.Values
			for i := 1; i < len(xs); i++ {
				if x := xs[i]; x < xs[i-1] && yamlx.Unit("", x) == nil {
					if run.Along == "" {
						b.addf("utilization_by_policy_year[%d] = %v is below the year before (%v): utilization is cumulative", i, x, xs[i-1])
					} else {
						b.addf("utilization_by_policy_year: the table's %v is below the %v before it along %s: utilization is cumulative", x, xs[i-1], run.Along)
					}
				}
			}
		}
	default: // blank: no policy starts its withdrawals
		g.UtilizationByAge = Flat([]Step{{At: 0, Value: 0}}).Named(b.at("utilization_by_age"))
	}
	if f.Efficiency != nil {
		g.Efficiency = checked(b, f.Efficiency, "efficiency", yamlx.Unit)
	}
	g.ExcessTreatment = choice(b, f.ExcessTreatment, "excess_treatment", g.ExcessTreatment, ExcessProRata, ExcessDollarForDollar)
	switch {
	case f.OldFeePct != nil && f.FeePct != nil:
		b.addf("fee_pct_of_benefit_base is the deprecated name of fee_pct: give one of them")
	case f.OldFeePct != nil:
		g.FeePct = checked(b, f.OldFeePct, "fee_pct_of_benefit_base", yamlx.Unit)
	default:
		g.FeePct = checked(b, f.FeePct, "fee_pct", yamlx.Unit)
	}
	g.FeeOnAV = choice(b, f.FeeBase, "fee_base", feeOnBenefitBase, feeOnBenefitBase, feeOnAccountValue) == feeOnAccountValue
	if f.FeeYears != nil {
		g.FeeYears = checked(b, f.FeeYears, "fee_years", func(k string, n int) error { return yamlx.AtLeastInt(k, n, 1) })
	}
	for i, m := range f.LapseFactor {
		at := fmt.Sprintf("lapse_factor_by_moneyness[%d]", i)
		switch {
		case m.Moneyness == nil: // blank: the row is not used
		default:
			if m.Value == nil { // blank: 1, no change to the lapses
				one := 1.0
				m.Value = &one
			}
			checked(b, m.Moneyness, at+".moneyness", yamlx.NonNegative)
			checked(b, m.Value, at+".value", yamlx.NonNegative)
			if n := len(g.LapseFactor); n > 0 && *m.Moneyness <= g.LapseFactor[n-1].At {
				b.add(&yamlx.ValueError{Key: b.at(at + ".moneyness"), Value: *m.Moneyness, Rule: fmt.Sprintf("must be above the moneyness before it (%v)", g.LapseFactor[n-1].At)})
			}
			g.LapseFactor = append(g.LapseFactor, Step{At: *m.Moneyness, Value: *m.Value})
		}
	}
	g.BaseBonusMonths, g.IncomeIncrease = 12, IncomeIncreaseNone
	g.BaseBonus = checked(b, f.BaseBonus, "benefit_base_bonus_pct", yamlx.NonNegative)
	if f.BaseBonusMonths != nil {
		g.BaseBonusMonths = checked(b, f.BaseBonusMonths, "benefit_base_bonus_months", func(k string, n int) error { return yamlx.AtLeastInt(k, n, 1) })
	}
	if f.IncomeIncrease != nil {
		g.IncomeIncrease = choice(b, f.IncomeIncrease, "income_increase", g.IncomeIncrease, IncomeIncreaseNone, IncomeIncreaseCredited)
		if g.IncomeIncrease == IncomeIncreaseCredited && f.RollUp != nil && !g.RollUp.UntilFirstWithdrawal {
			b.errorf("income_increase credited_interest raises the income of contracts withdrawing, and roll_up.until_first_withdrawal: false rolls it up too; set until_first_withdrawal: true, or income_increase: none")
		}
	}
	if a := f.IncomeAvailable; a != nil {
		g.IncomeAfterYears = checked(b, a.AfterPolicyYears, "income_available.after_policy_years", yamlx.NonNegativeInt)
		g.IncomeMinAge = checked(b, a.MinAge, "income_available.min_age", yamlx.NonNegativeInt)
	}
	g.FeeAnnual = choice(b, f.FeeTiming, "fee_timing", "monthly", "monthly", "annual") == "annual"
	if f.Lives != nil && strings.EqualFold(strings.TrimSpace(*f.Lives), "joint") {
		b.addf("lives: joint is not yet supported (single life only)")
	} else {
		choice(b, f.Lives, "lives", "single", "single")
	}
	return g, b.errs
}

// ReadGLWB reads one GLWB block (or design) on its own through the loader's
// checks, its withdrawal table relative to the folder dir (not read when it
// does not load: the block's terms are still returned), errors named at
// key: the GUI's read-back of an income rider. A design's name is kept, not
// required.
func ReadGLWB(raw []byte, key, dir string) (*GLWB, error) {
	var f glwbFile
	if err := yamlx.Decode(raw, &f); err != nil {
		return &GLWB{}, fmt.Errorf("%s: %w", key, err)
	}
	g, errs := f.build(key)
	g.Name = strings.TrimSpace(yamlx.DeclaredValue(f, "Name", f.Name, ""))
	if g.WithdrawalTable != nil && dir != "" {
		t, err := LoadGLWBWithdrawalTable(TablePath(filepath.Join(dir, "page.yaml"), g.WithdrawalTable.Path))
		if err != nil {
			errs = append(errs, fmt.Errorf("%s.withdrawal_pct_table: %w", key, err))
		} else {
			t.Path, _ = splitTableRef(g.WithdrawalTable.Path)
			g.WithdrawalTable = t
		}
	}
	return g, errors.Join(errs...)
}

// first is the table's first grid (its first combination's, for a table
// with key columns); nil before it is read.
func (t *GLWBWithdrawalTable) first() *stdGrid {
	switch {
	case t == nil:
		return nil
	case t.keyed != nil:
		return t.keyed.vals[0]
	}
	return t.grid
}

// Ages are a loaded withdrawal table's attained ages, first and last (its
// first combination's, for a table with key columns); zero before it is
// read.
func (t *GLWBWithdrawalTable) Ages() (first, last int) {
	g := t.first()
	if g == nil {
		return 0, 0
	}
	return g.ax[0].first, g.ax[0].last()
}

// Waits are the years waited the table's rows are for.
func (t *GLWBWithdrawalTable) Waits() (first, last int) {
	g := t.first()
	if g == nil {
		return 0, 0
	}
	return g.ax[1].first, g.ax[1].last()
}

// Keys are the table's key columns; nil when it has none.
func (t *GLWBWithdrawalTable) Keys() []string {
	if t == nil || t.keyed == nil {
		return nil
	}
	var out []string
	for _, c := range t.keyed.tab.cols {
		out = append(out, c.header)
	}
	return out
}

// pendingTables are the tables the table by age still holds unread
// (PendingTables, through the unexported Varying).
func (s *stepTableFile) pendingTables() []error {
	return append(s.v.pendingTables(), s.rates.pendingTables()...)
}

// pendingTables are the tables a rider still holds unread (PendingTables,
// its riders being unexported).
func (g *glwbBlockFile) pendingTables() []error {
	var errs []error
	if g.one != nil {
		errs = append(errs, PendingTables(g.one)...)
	}
	for i := range g.list {
		errs = append(errs, PendingTables(&g.list[i])...)
	}
	return errs
}
