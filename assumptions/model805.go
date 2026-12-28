package assumptions

// The Model 805 options of a deferred annuity's guaranteed minimum cash value
// (account_value.contract.minimum_cash_value and
// fixed_indexed_annuity.contract.minimum_cash_value): the rate from the
// 5-year CMT with a floor, the fee timing, premium tax, redetermination, the
// Section 6 present value test and the maturity paid-up income. Every key is
// optional; with none the minimum is the plain rate and the monthly fee
// (projection.GuaranteedMinimum).
//
// The rate formula is the reserves package's (reserves.Model805Rate, integer
// basis points), which this package cannot import: the loader reads and
// checks the inputs, and the runner resolves the rates (reserves'
// ResolveMinimumRates) before any policy is projected. A projection of an
// unresolved Model 805 rate is an error, never a default.

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// MinimumFeeTiming is when a minimum cash value's annual fee comes off.
type MinimumFeeTiming string

const (
	// FeeMonthly takes annual_fee / 12 each month at τ (the default).
	FeeMonthly MinimumFeeTiming = "monthly"
	// FeeStartOfYear takes annual_fee once a policy year, at τ of its first month.
	FeeStartOfYear MinimumFeeTiming = "start_of_year"
	// FeeEndOfYear takes annual_fee once a policy year, at the end of its last month.
	FeeEndOfYear MinimumFeeTiming = "end_of_year"
)

// MinimumFeeTimingValues are fee_timing's values, the default first.
var MinimumFeeTimingValues = []string{string(FeeMonthly), string(FeeStartOfYear), string(FeeEndOfYear)}

// Model805Rate is a minimum cash value rate set by Model 805: the 5-year
// CMT rounded to the nearest 0.05%, less 1.25% and IndexedExtra, at most 3%
// and at least Floor (required: 0.0015 or 0.01 by state). The CMT is CMT
// (one value for every policy) or the series CMTSeries read at the calendar
// year MonthsBeforeIssue months before the issue date.
type Model805Rate struct {
	CMT               *float64
	CMTSeries         string // the path, relative to the working directory
	MonthsBeforeIssue int
	Floor             float64
	IndexedExtra      float64
	// Redetermination redetermines the rate every EveryYears from issue;
	// nil means the issue rate is held.
	Redetermination *Model805Redetermination

	resolved bool
	fixed    float64
	byYear   map[int]float64
}

// Model805Redetermination redetermines a Model805Rate every EveryYears
// policy years (a whole number, varying by policy:
// AVMinimumCashValue.RedeterminedEvery is a policy's) from the series
// CMTSeries, read at the calendar year MonthsBeforeIssue months before each
// redetermination date.
type Model805Redetermination struct {
	EveryYears Varying[float64]
	CMTSeries  string
	byYear     map[int]float64
}

// SetIssueRates sets the resolved rates: fixed when the CMT is one value,
// else the rate by the calendar year of the CMT read.
func (m *Model805Rate) SetIssueRates(fixed float64, byYear map[int]float64) {
	m.resolved, m.fixed, m.byYear = true, fixed, byYear
}

// SetRates sets the redetermined rates by the calendar year of the CMT read.
func (r *Model805Redetermination) SetRates(byYear map[int]float64) { r.byYear = byYear }

// Resolved reports whether the runner has set the rates.
func (m *Model805Rate) Resolved() bool { return m.resolved }

// cmtYear is the calendar year of the CMT read for a date.
func (m *Model805Rate) cmtYear(on time.Time) int {
	return on.AddDate(0, -m.MonthsBeforeIssue, 0).Year()
}

// RateAt is the rate of a contract issued on issue.
func (m *Model805Rate) RateAt(issue time.Time) (float64, error) {
	if !m.resolved {
		return 0, errors.New("the Model 805 rate (minimum_cash_value.rate.model805) has not been resolved: it is set by the runner through reserves.ResolveMinimumRates")
	}
	if m.CMT != nil {
		return m.fixed, nil
	}
	y := m.cmtYear(issue)
	r, ok := m.byYear[y]
	if !ok {
		return 0, fmt.Errorf("the CMT series %s has no year %d (the issue date %s less %d months)", m.CMTSeries, y, issue.Format(yamlx.DateLayout), m.MonthsBeforeIssue)
	}
	return r, nil
}

// RedeterminedAt is the rate redetermined on date on; false when the
// series has no rate for its year (the rate then holds).
func (m *Model805Rate) RedeterminedAt(on time.Time) (float64, bool) {
	r, ok := m.Redetermination.byYear[m.cmtYear(on)]
	return r, ok
}

// Model805PVTest is the Model 805 Section 6 present value test of a
// contract with a maturity value MaturityYears from issue: the minimum cash
// value at each anniversary is at least the present value of the
// guaranteed maturity value at the contract's accumulation rate plus at
// most MaxRateOverContract. One policy's (PVTestTerms is the basis').
type Model805PVTest struct {
	MaturityYears       int // 0: the deemed maturity
	MaxRateOverContract float64
}

// PVTestTerms are the Section 6 test as the basis gives it, its numbers
// varying by policy (MaturityYears a whole number).
type PVTestTerms struct {
	MaturityYears, MaxRateOverContract Varying[float64]
}

// Model805MaturityIncome is the minimum annual paid-up income at the deemed
// maturity (Model 805 Sections 5 and 8): the minimum cash value then over a
// whole life annual annuity-due on Mortality (by the record's sex) at Rate.
// The deemed maturity is MaturityYears from issue when set, else the later
// of the anniversary next following age 70 and the 10th anniversary. One
// policy's (MaturityIncomeTerms is the basis').
type Model805MaturityIncome struct {
	AnnuityPurchaseBasis
	MaturityYears int // 0: the deemed maturity
}

// MaturityIncomeTerms are the maturity income as the basis gives it: its
// rate and maturity years (a whole number) vary by policy.
type MaturityIncomeTerms struct {
	AnnuityPurchaseTerms
	MaturityYears Varying[float64]
}

// AnnuityPurchaseBasis is a contract's annuity purchase basis: a whole life
// annual annuity-due on Mortality (by the record's sex) at Rate. The file
// gives the table's path (MortalityPath); Mortality is the table read.
type AnnuityPurchaseBasis struct {
	CurrentRatesIfBetter bool   // guarantees better of the table and future unknown rates (AG33 section 6)
	MortalityKey         string // the input naming the table, for its errors
	MortalityPath        string
	Mortality            *SelectUltimateTable
	Rate                 float64
}

// AnnuityPurchaseTerms are an annuity purchase basis as the basis file
// gives it: AnnuityPurchaseBasis with the rate and the table varying by
// policy (For). One table for every policy is Mortality (and its file
// MortalityPath); a table that varies by policy (its in-force codes, or
// rules) is MortalityTables, read per policy.
type AnnuityPurchaseTerms struct {
	CurrentRatesIfBetter bool
	MortalityKey         string // the input naming the table (load), for its errors
	MortalityPath        string
	Mortality            *SelectUltimateTable
	MortalityTables      Varying[*SelectUltimateTable] // set only when the table varies by policy
	mortalityPaths       Varying[string]               // the file's mortality, read by load
	Rate                 Varying[float64]
}

// For is the purchase basis of policy p.
func (a *AnnuityPurchaseTerms) For(p Policy) (AnnuityPurchaseBasis, error) {
	r, err := a.Rate.For(p)
	out := AnnuityPurchaseBasis{CurrentRatesIfBetter: a.CurrentRatesIfBetter, MortalityKey: a.MortalityKey, MortalityPath: a.MortalityPath, Mortality: a.Mortality, Rate: r}
	if a.MortalityTables.IsSet() {
		t, terr := a.MortalityTables.For(p)
		out.Mortality = t
		err = errors.Join(err, terr)
	}
	return out, err
}

// AnnuityDue is the whole life annual annuity-due of 1 from age, on the
// table's block for sex at Rate: until the table's rate is 1 or its ages end.
func (mi *AnnuityPurchaseBasis) AnnuityDue(age int, sex Sex) (float64, error) {
	t, err := mi.Mortality.For(mi.MortalityKey, TableKey{Sex: sex})
	if err != nil {
		return 0, err
	}
	v, p, s := 1/(1+mi.Rate), 1.0, 0.0
	for x := age; x <= t.LastAge() && p > 0; x++ {
		s += p * math.Pow(v, float64(x-age))
		p *= 1 - t.Qx(x, 1)
	}
	return s, nil
}

// DeemedMaturityYears is the years from issue to the deemed maturity: the
// later of the anniversary next following the 70th birthday (70 − issue
// age, on the issue age as the age last birthday) and the 10th anniversary.
func DeemedMaturityYears(issueAge int) int { return max(70-issueAge, 10) }

// model805RateFile is minimum_cash_value.rate: a decimal, or
// {model805: {...}}.
type model805RateFile struct {
	Value    *Varying[float64] `yaml:"-" form:"number"` // scalar form, read by UnmarshalYAML
	Model805 *model805File     `yaml:"model805"`
}

type model805RateKeys struct {
	Model805 *model805File `yaml:"model805"`
}

// UnmarshalYAML reads {model805: {...}}, or else a number varying by
// policy like any other (a plain decimal, rules, or from_inforce).
func (r *model805RateFile) UnmarshalYAML(unmarshal func(any) error) error {
	var raw any
	if err := unmarshal(&raw); err != nil {
		return err
	}
	if m, ok := raw.(map[string]any); !ok || !hasKey(m, "model805") {
		var v Varying[float64]
		if err := v.UnmarshalYAML(unmarshal); err != nil {
			return fmt.Errorf("minimum_cash_value.rate is a decimal (0.0275) or {model805: {cmt, floor, indexed_extra_reduction}}: %w", err)
		}
		r.Value = &v
		return nil
	}
	var k model805RateKeys
	if err := unmarshal(&k); err != nil {
		return fmt.Errorf("minimum_cash_value.rate is a decimal (0.0275) or {model805: {cmt, floor, indexed_extra_reduction}}: %w", err)
	}
	r.Model805 = k.Model805
	return nil
}

type model805File struct {
	CMT          *cmtFile `yaml:"cmt"`
	Floor        *float64 `yaml:"floor" blank:"0" blankclass:"rate"`                      // required: no default
	IndexedExtra *float64 `yaml:"indexed_extra_reduction" blank:"0" blankclass:"feature"` // optional; default 0
}

// cmtFile is model805.cmt: a decimal, or {series, months_before_issue}.
type cmtFile struct {
	Value             *float64 `yaml:"-"` // scalar form, read by UnmarshalYAML
	Series            *string  `yaml:"series"`
	MonthsBeforeIssue *int     `yaml:"months_before_issue" blank:"0" blankclass:"feature"`
}

type cmtKeys struct {
	Series            *string `yaml:"series"`
	MonthsBeforeIssue *int    `yaml:"months_before_issue" blank:"0" blankclass:"feature"`
}

func (c *cmtFile) UnmarshalYAML(unmarshal func(any) error) error {
	var x float64
	if err := unmarshal(&x); err == nil {
		c.Value = &x
		return nil
	}
	var k cmtKeys
	if err := unmarshal(&k); err != nil {
		return fmt.Errorf("model805.cmt is a decimal (0.04) or {series: <csv>, months_before_issue: <n>}: %w", err)
	}
	c.Series, c.MonthsBeforeIssue = k.Series, k.MonthsBeforeIssue
	return nil
}

type redeterminationFile struct {
	EveryYears *Varying[float64] `yaml:"every_years" blank:"no redetermination" blankclass:"feature"`
	CMTSeries  *string           `yaml:"cmt_series"`
}

type pvTestFile struct {
	MaturityYears       *Varying[float64] `yaml:"maturity_years" blank:"the deemed maturity" blankclass:"feature"` // optional; default the deemed maturity
	MaxRateOverContract *Varying[float64] `yaml:"max_rate_over_contract" blank:"0.01" blankclass:"rate"`           // optional; default 0.01
}

type maturityIncomeFile struct {
	Mortality     *Varying[tableRef] `yaml:"mortality"`
	Rate          *Varying[float64]  `yaml:"rate" blank:"0" blankclass:"rate"`
	MaturityYears *Varying[float64]  `yaml:"maturity_years" blank:"the deemed maturity" blankclass:"feature"` // optional; default the deemed maturity
}

// UsesModel805 reports whether the minimum sets any Model 805 option: a
// premium tax any policy pays (read from the in-force file, or a value
// other than 0) counts.
func (m *MinimumCashValueTerms) UsesModel805() bool {
	return m.Model805 != nil || m.FeeTiming != "" || m.PremiumTaxPct.ReadsInforce() || slices.ContainsFunc(m.PremiumTaxPct.Values(), func(x float64) bool { return x != 0 }) ||
		m.PresentValueTest != nil || m.MaturityIncome != nil
}

// MinimumTerms are the minimum cash value terms m gives every policy: a
// basis built in code rather than loaded. The redetermination period is
// Model805.Redetermination's own (EveryYears).
func MinimumTerms(m AVMinimumCashValue) *MinimumCashValueTerms {
	t := &MinimumCashValueTerms{PremiumPct: Flat(m.PremiumPct), Rate: Flat(m.Rate), AnnualFee: Flat(m.AnnualFee), PremiumTaxPct: Flat(m.PremiumTaxPct),
		Model805: m.Model805, FeeTiming: m.FeeTiming}
	if v := m.PresentValueTest; v != nil {
		t.PresentValueTest = &PVTestTerms{MaturityYears: Flat(float64(v.MaturityYears)), MaxRateOverContract: Flat(v.MaxRateOverContract)}
	}
	if mi := m.MaturityIncome; mi != nil {
		t.MaturityIncome = &MaturityIncomeTerms{AnnuityPurchaseTerms: AnnuityPurchaseTerms{CurrentRatesIfBetter: mi.CurrentRatesIfBetter, MortalityPath: mi.MortalityPath, Mortality: mi.Mortality, Rate: Flat(mi.Rate)},
			MaturityYears: Flat(float64(mi.MaturityYears))}
	}
	return t
}

// optionalNumber reads an optional number assumption at key.name, named
// so whether the file gives it or leaves it to def: a basis that writes its
// default out loads as one that leaves it out.
func optionalNumber(b *block, p *Varying[float64], name string, def float64) Varying[float64] {
	return optional(b, p, name, def).Named(b.at(name))
}

// wholeAtLeast checks that x, a number of years, is a whole number of at
// least min: "<key> = <x> must be at least <min>", as a whole number key
// says it.
func wholeAtLeast(key string, x float64, min int) error {
	if x != math.Trunc(x) || math.Abs(x) > 1<<53 {
		return yamlx.NotWhole(key, x, "")
	}
	return yamlx.AtLeastInt(key, int(x), min)
}

// DefaultMaxRateOverContract is the Section 6 test's default margin over
// the contract's accumulation rate, and its largest: Model 805's "not more
// than 1% higher".
const DefaultMaxRateOverContract = 0.01

// wholeBP checks that a rate at key is whole basis points (0.0275, not
// 0.02755): the Model 805 rate is formed in integer basis points.
func wholeBP(key string, x float64) error {
	if s := x * 10000; math.Abs(s-math.Round(s)) > 1e-6 {
		return &yamlx.ValueError{Key: key, Value: x, Rule: "is not a whole number of basis points (0.0275 for 2.75%)"}
	}
	return nil
}

// buildMinimum reads minimum_cash_value's keys in the contract block at ck
// (key.contract) into m.
func buildMinimum(b *block, ck string, f *minimumCashValueFile, m *MinimumCashValueTerms) {
	const at = "contract.minimum_cash_value."
	m.PremiumPct = optionalNumber(b, f.PremiumPct, at+"premium_pct", 0.0)
	m.AnnualFee = optionalNumber(b, f.AnnualFee, at+"annual_fee", 0.0)
	mk := ck + ".minimum_cash_value"
	var rate *Varying[float64]
	if r := f.Rate; r != nil {
		rate = r.Value
		if r.Model805 != nil {
			m.Model805 = buildModel805(b, mk+".rate.model805", r.Model805)
		}
	}
	m.Rate = optionalNumber(b, rate, at+"rate", 0.0)
	var err error
	m.FeeTiming, err = optionalChoice(f.FeeTiming, mk+".fee_timing", "", FeeMonthly, FeeStartOfYear, FeeEndOfYear)
	b.add(err)
	if m.FeeTiming == FeeMonthly { // "" is monthly: a file that names the default loads as one that leaves it out
		m.FeeTiming = ""
	}
	m.PremiumTaxPct = optionalNumber(b, f.PremiumTaxPct, at+"premium_tax_pct", 0.0)
	if r := f.Redetermination; r != nil {
		key := mk + ".redetermination"
		red := &Model805Redetermination{EveryYears: optionalNumber(b, r.EveryYears, at+"redetermination.every_years", 0.0), CMTSeries: yamlx.DeclaredValue(r, "CMTSeries", r.CMTSeries, "")}
		switch {
		case r.EveryYears == nil || red.EveryYears.IsFlat() && red.EveryYears.Values()[0] == 0 || r.CMTSeries == nil || *r.CMTSeries == "":
			// blank every_years (0 for every policy) or cmt_series: no redetermination
		case m.Model805 == nil:
			b.add(fmt.Errorf("%s needs rate: {model805: ...}: the rate is redetermined by the Model 805 CMT rule", key))
		default:
			m.Model805.Redetermination = red
		}
	}
	if p := f.PresentValueTest; p != nil {
		// blank maturity_years: 0, the deemed maturity (DeemedMaturityYears),
		// known as not given: a 0 the file gives is still refused.
		years := optionalNumber(b, p.MaturityYears, at+"present_value_test.maturity_years", 0.0)
		if p.MaturityYears == nil {
			years.rules[0].blankMeant = true
		}
		m.PresentValueTest = &PVTestTerms{MaturityYears: years,
			MaxRateOverContract: optionalNumber(b, p.MaxRateOverContract, at+"present_value_test.max_rate_over_contract", DefaultMaxRateOverContract)}
	}
	if mi := f.MaturityIncome; mi != nil {
		// blank mortality: no deaths (an annuity certain); blank rate: 0
		m.MaturityIncome = &MaturityIncomeTerms{AnnuityPurchaseTerms: AnnuityPurchaseTerms{mortalityPaths: given(b, tablePaths(mi.Mortality), at+"maturity_income.mortality"), Rate: optionalNumber(b, mi.Rate, at+"maturity_income.rate", 0.0)},
			MaturityYears: optionalNumber(b, mi.MaturityYears, at+"maturity_income.maturity_years", 0.0)}
	}
}

func buildModel805(b *block, key string, f *model805File) *Model805Rate {
	m := &Model805Rate{IndexedExtra: yamlx.DeclaredValue(f, "IndexedExtra", f.IndexedExtra)}
	m.Floor = yamlx.DeclaredValue(f, "Floor", f.Floor) // blank: 0
	switch c := f.CMT; {
	case c == nil || c.Value == nil && (c.Series == nil || *c.Series == ""): // blank: a CMT of 0
		m.CMT = new(float64)
	case c.Value != nil:
		m.CMT = c.Value
	default:
		m.CMTSeries = yamlx.DeclaredValue(c, "Series", c.Series, "")
		m.MonthsBeforeIssue = yamlx.DeclaredValue(c, "MonthsBeforeIssue", c.MonthsBeforeIssue)
	}
	return m
}

// validateMinimum checks the minimum cash value's Model 805 options of the
// block at key.
func (m *MinimumCashValueTerms) validateModel805(key string, pt PremiumType) []error {
	mk := key + ".contract.minimum_cash_value"
	errs := Check(&m.PremiumTaxPct, mk+".premium_tax_pct", yamlx.Unit)
	if r := m.Model805; r != nil {
		rk := mk + ".rate.model805"
		if r.CMT != nil {
			errs = append(errs, yamlx.Unit(rk+".cmt", *r.CMT), wholeBP(rk+".cmt", *r.CMT))
		}
		errs = append(errs, yamlx.Unit(rk+".floor", r.Floor), wholeBP(rk+".floor", r.Floor),
			yamlx.Unit(rk+".indexed_extra_reduction", r.IndexedExtra), wholeBP(rk+".indexed_extra_reduction", r.IndexedExtra),
			yamlx.AtLeastInt(rk+".cmt.months_before_issue", r.MonthsBeforeIssue, 0))
		if red := r.Redetermination; red != nil {
			errs = append(errs, Check(&red.EveryYears, mk+".redetermination.every_years", func(k string, x float64) error { return wholeAtLeast(k, x, 1) })...)
		}
	}
	if p := m.PresentValueTest; p != nil {
		pk := mk + ".present_value_test"
		errs = append(errs, Check(&p.MaturityYears, pk+".maturity_years", func(k string, x float64) error { return wholeAtLeast(k, x, 1) })...)
		errs = append(errs, p.MaxRateOverContract.Validate(func(x float64) error {
			if err := yamlx.NonNegative(pk+".max_rate_over_contract", x); err != nil {
				return err
			}
			if x > DefaultMaxRateOverContract {
				return &yamlx.ValueError{Key: pk + ".max_rate_over_contract", Value: x, Rule: fmt.Sprintf("is above %v: Model 805 Section 6 discounts at not more than 1%% above the contract's rate, so a larger margin understates the minimum", DefaultMaxRateOverContract)}
			}
			return nil
		})...)
		switch {
		case key != "account_value":
			errs = append(errs, fmt.Errorf("%s: the Section 6 test reads the fixed account's guaranteed rate (crediting.floor), so it is an FDA's (account_value) only", pk))
		case pt == FlexiblePremium:
			errs = append(errs, fmt.Errorf("%s: the Section 6 test is for a single premium contract (its maturity value is the single premium accumulated), and %s.premium_type is flexible", pk, key))
		}
	}
	if mi := m.MaturityIncome; mi != nil {
		errs = append(errs, Check(&mi.Rate, mk+".maturity_income.rate", yamlx.AboveMinusOne)...)
		errs = append(errs, Check(&mi.MaturityYears, mk+".maturity_income.maturity_years", func(k string, x float64) error { return wholeAtLeast(k, x, 0) })...)
	}
	if m.Model805 != nil || m.PresentValueTest != nil || m.MaturityIncome != nil {
		errs = append(errs, m.PremiumPct.Validate(func(x float64) error {
			if x == 0 {
				return fmt.Errorf("%s: the Model 805 options need premium_pct above 0 (with premium_pct 0 there is no minimum)", mk)
			}
			return nil
		})...)
	}
	return errs
}

// loadMinimumFiles resolves the minimum's file paths relative to the YAML
// file at base and reads the maturity income's mortality table.
func (c *ContractTerms) loadMinimumFiles(base, key string) error {
	m := &c.MinimumCashValue
	if r := m.Model805; r != nil {
		if r.CMTSeries != "" {
			r.CMTSeries = yamlx.Rel(base, r.CMTSeries)
		}
		if red := r.Redetermination; red != nil && red.CMTSeries != "" {
			red.CMTSeries = yamlx.Rel(base, red.CMTSeries)
		}
	}
	if mi := m.MaturityIncome; mi != nil {
		if err := mi.load(base, key+".contract.minimum_cash_value.maturity_income.mortality"); err != nil {
			return fmt.Errorf("minimum_cash_value.maturity_income.mortality: %w", err)
		}
	}
	return nil
}

func loadPurchaseMortality(path string) (*SelectUltimateTable, error) {
	t, err := LoadSelectUltimateCSV(path)
	if err == nil && !t.IsAgeTable() {
		return nil, fmt.Errorf("%s: purchase mortality needs a table by attained age or issue age and policy year", t.Name)
	}
	return t, err
}

// load resolves the purchase table's path relative to the YAML file at base
// and reads it (a flat rate in place of the file, FlatRate, read as the
// table holding it; a table varying by policy, each of its files once);
// blank: no deaths (an annuity certain). key is the table's input, named
// in a keyed table's error.
func (a *AnnuityPurchaseTerms) load(base, key string) error {
	a.MortalityKey = key
	paths := a.mortalityPaths
	if !paths.IsSet() {
		a.Mortality = noDeathsTable()
		return nil
	}
	if paths.IsFlat() {
		p := strings.TrimSpace(paths.Values()[0])
		if p == "" {
			a.Mortality = noDeathsTable()
			return nil
		}
		a.MortalityPath = TablePath(base, p)
		t, err := loadPurchaseMortality(a.MortalityPath)
		a.MortalityPath, _ = splitTableRef(a.MortalityPath)
		if err != nil {
			return err
		}
		a.Mortality = t
		return nil
	}
	t, err := mapVarying(paths, blankAs(cached(base, loadPurchaseMortality), noDeathsTable))
	if err != nil {
		return err
	}
	a.MortalityTables = t
	return nil
}

// Model805Rates lists the basis' Model 805 rates to resolve: the FDA's and
// the FIA's, nil ones left out.
func (b *Basis) Model805Rates() []*Model805Rate {
	var out []*Model805Rate
	if b.AccountValue != nil && b.AccountValue.MinimumCashValue.Model805 != nil {
		out = append(out, b.AccountValue.MinimumCashValue.Model805)
	}
	if b.FixedIndexedAnnuity != nil && b.FixedIndexedAnnuity.MinimumCashValue.Model805 != nil {
		out = append(out, b.FixedIndexedAnnuity.MinimumCashValue.Model805)
	}
	return out
}
