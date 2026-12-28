package assumptions

// Secondary guarantees (no-lapse guarantees) of a universal life policy: the
// universal_life.secondary_guarantees list. Each guarantee keeps a policy in
// force when its account value is exhausted, as long as its funding test
// passes and its duration has not ended (projection/ulsg.go). In YAML:
//
//	universal_life:
//	  secondary_guarantees:
//	    - name: sg_shadow
//	      kind: shadow_account                          # the funding test
//	      to_age: 121                                   # or to_policy_year: N, or lifetime: true
//	      credited_rate_by_policy_year: [0.055]         # vary; or {tenor: 10y, scalar: 1, spread: 0.01}
//	      interest_bonus_from_year: 11                  # optional
//	      interest_bonus: 0.005                         # optional
//	      premium_load_by_policy_year: [0.10, 0.05]     # optional, vary
//	      per_1000_face_monthly_by_policy_year: [0.05]  # optional, vary
//	      policy_fee_monthly: 7.50                      # optional, vary
//	      pct_of_av_annual: 0.0                         # optional, vary
//	      coi: {table: sg_coi.csv, scalar: 1.0}         # or coi_by_attained_age: {start_age: 0, rates: [...]}
//	                                                    # coi.rate_basis: optional; default the policy's coi.rate_basis
//	      coi_on: shadow_value                          # optional; shadow_value | shadow_value_floored (the same NAR since B2)
//	      negative_balance_rate: 0.08                   # optional; default the credited rate
//	      catch_up: allowed                             # optional; allowed | not_allowed
//	      loans: subtract                               # required with policy_loans; subtract | void | ignore
//	      opening_value: {from_inforce: nlg_shadow}     # optional, vary; else the record's shadow_account_value, else rebuilt
//	    - name: sg_minprem_85
//	      kind: cumulative_premium
//	      to_age: 85
//	      minimum_premium_annual: {table: sg_min_prem.csv}  # vary; a number, or per 1,000 of face by issue age × policy year
//	      accrual: monthly                              # optional; monthly | annual
//	      interest_rate: 0.0                            # optional
//	      withdrawals_reduce_premiums_paid: true        # optional
//	      catch_up: not_allowed
//	      premiums_paid: {from_inforce: min85_paid}     # optional, vary; else the record's sg_premiums_paid, else rebuilt
//	      minimum_due: {from_inforce: min85_due}        # optional, vary; else the record's sg_minimum_due, else rebuilt
//	    - name: sg_specified_lifetime
//	      kind: specified_premium
//	      lifetime: true
//	      specified_premium_annual: 4200                # optional, vary; else the record's sg_specified_premium
//	  test_frequency: monthly                           # optional; monthly | annual
//	  zero_av_charges: waive                            # optional; waive | deficit
//	  deficit_interest_rate: 0.0                        # optional, with deficit only
//	  lapse_when_guaranteed_zero_av_by_policy_year: [0.0]  # optional, vary; [] = the base rate
//	  lapse_scalar_while_guaranteed: 1.0                # optional, vary
//
// A shadow account may split its premium load at the record's target
// premium instead of premium_load_by_policy_year:
// premium_load_up_to_target_by_policy_year and
// premium_load_excess_by_policy_year (both, vary).
//
// The openings at the valuation date (opening_value for a shadow account;
// premiums_paid and minimum_due for a premium guarantee) are the
// guarantee's own, per policy, as any number: one value, a column of the
// in-force file (from_inforce), a table or rules. A blank cell read without
// a default, or the key left out, falls back to the record's
// shadow_account_value, sg_premiums_paid or sg_minimum_due, and with none
// the opening is rebuilt from issue (projection/ulsg.go). Where both give
// one, the guarantee's own wins.
//
// A key that belongs to another kind is an error.

import (
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/scenarios"
)

// SGKind is a secondary guarantee's funding test.
type SGKind string

const (
	// SGShadowAccount keeps the policy in force while a shadow account, with
	// its own crediting and charges, is at or above 0.
	SGShadowAccount SGKind = "shadow_account"
	// SGCumulativePremium keeps it while the premiums paid (less
	// withdrawals) are at least the minimum premiums due, both optionally
	// accumulated with interest.
	SGCumulativePremium SGKind = "cumulative_premium"
	// SGSpecifiedPremium is a cumulative premium test on a flat specified
	// premium with no interest.
	SGSpecifiedPremium SGKind = "specified_premium"
)

// SGLoans is how a guarantee's test treats policy loans (the loans key):
// required on every guarantee of a basis with a policy_loans block.
type SGLoans string

const (
	// SGLoansSubtract tests the shadow account, or the premiums paid, less
	// the loan balance at τ.
	SGLoansSubtract SGLoans = "subtract"
	// SGLoansVoid loses the guarantee for good the first month a loan is
	// outstanding.
	SGLoansVoid SGLoans = "void"
	// SGLoansIgnore leaves loans out of the test.
	SGLoansIgnore SGLoans = "ignore"
)

// SGCOIOn is the value a shadow account's net amount at risk is measured
// on (coi_on). Both values now measure it on max(S, 0), so a negative
// shadow account pays COI on the death benefit only (B2): the key is kept
// for the files that give it.
type SGCOIOn string

const (
	SGCOIOnShadow        SGCOIOn = "shadow_value"         // NAR = DB × v − max(S, 0)
	SGCOIOnShadowFloored SGCOIOn = "shadow_value_floored" // NAR = DB × v − max(S, 0)
)

// SGZeroAVCharges is what happens to the charges an exhausted account value
// cannot cover while a guarantee holds the policy (zero_av_charges).
type SGZeroAVCharges string

const (
	// SGWaive waives them: the guarantee cost.
	SGWaive SGZeroAVCharges = "waive"
	// SGDeficit carries them in a deficit, outside the accounts, repaid from
	// later premiums and netted from the cash value.
	SGDeficit SGZeroAVCharges = "deficit"
)

// SGTestFrequency is how often the guarantees are tested.
type SGTestFrequency string

const (
	SGTestMonthly SGTestFrequency = "monthly"
	SGTestAnnual  SGTestFrequency = "annual" // on policy anniversaries; the result holds for the policy year
)

// SGAccrual is when a cumulative premium test's minimum premium falls due:
// every month or anniversary to the guarantee's end (to_policy_year, to_age,
// or for life), whether or not premiums are still payable.
type SGAccrual string

const (
	SGAccrueMonthly SGAccrual = "monthly" // 1/12 of the annual minimum each month
	SGAccrueAnnual  SGAccrual = "annual"  // the annual minimum at each policy anniversary
)

// MinimumPremium is a cumulative premium test's annual minimum premium: a
// fixed amount per policy, or a rate per 1,000 of face from a table by issue
// age and policy year (MinimumPremiumTable).
type MinimumPremium struct {
	Annual float64
	Table  *MinimumPremiumTable
}

// For is the annual minimum premium per policy for an issue age, in a
// 1-based policy year, on a face.
func (m MinimumPremium) For(issueAge, policyYear int, face float64) (float64, error) {
	if m.Table == nil {
		return m.Annual, nil
	}
	r, ok := m.Table.Per1000(issueAge, policyYear)
	if !ok {
		return 0, fmt.Errorf("minimum premium table %s has no row for issue age %d", m.Table.Name, issueAge)
	}
	return r * face / 1000, nil
}

// MinimumPremiumTable is an annual minimum premium per 1,000 of face by
// issue age and policy year, read from a standard table (standardtable.go:
// the indexes and the rules past them minimumPremiumTableFile declares),
// key columns included; past the last policy year's row the last repeats.
type MinimumPremiumTable struct {
	Name   string
	grid   *stdGrid
	annual *stdAnnual
	keyed  *stdKeyed[*MinimumPremiumTable] // nil without key columns
}

// For is the table a policy reads: its combination's of a table with key
// columns (an annual minimum of 0, the blank meaning, for a policy
// matching none), else the table itself. A nil table stays nil.
func (t *MinimumPremiumTable) For(p Policy) (*MinimumPremiumTable, error) {
	if t == nil {
		return nil, nil
	}
	if t.keyed != nil {
		t = t.keyed.of(p)
	}
	if t.grid.alternative {
		bound := *t
		annual := t.grid.bindAnnual(p, 0)
		bound.annual = &annual
		return &bound, nil
	}
	return t, nil
}

func (t *MinimumPremiumTable) standardTables() []stdTabled { return keyedTables(t.keyed) }

// Per1000 is the rate for an issue age in a 1-based policy year, by the
// rules its field declares; ok is false when the table has no row for the
// issue age.
func (t *MinimumPremiumTable) Per1000(issueAge, policyYear int) (rate float64, ok bool) {
	if t.annual != nil {
		v, out := t.annual.at(policyYear)
		return v, out < 0
	}
	v, out := t.grid.at(issueAge, policyYear)
	return v, out < 0
}

// minimumPremiumTableFile is minimum_premium_annual's table form: by issue
// age and policy year; an issue age outside the rows stops the run, the
// last policy year's rate repeats.
type minimumPremiumTableFile struct {
	Table *tableRef `yaml:"table" indexes:"issue_age,policy_year" index_scope:"policy" outside:"issue_age:stop"`
}

// minimumPremiumSpec is how a minimum premium per 1,000 table is read.
var minimumPremiumSpec = stdSpecOf(reflect.TypeFor[minimumPremiumTableFile](), "table", stdSpec{what: "minimum premium per 1,000 table", units: yamlx.TableUnitPerThousand, lo: 0, hi: 1000, flat: flatByAge})

// LoadMinimumPremiumCSV reads a minimum premium per 1,000 table.
func LoadMinimumPremiumCSV(path string) (*MinimumPremiumTable, error) {
	st, err := readStandard(path, minimumPremiumSpec)
	if err != nil {
		return nil, err
	}
	path = st.tab.file // the file, its between read
	blank := &MinimumPremiumTable{Name: path + " (no row: 0)", grid: &stdGrid{ax: [2]stdAxis{{kind: IndexIssueAge}, {kind: IndexPolicyYear}}, cells: []float64{0}}}
	return standardOf(st, func(g *stdGrid) (*MinimumPremiumTable, error) {
		return &MinimumPremiumTable{Name: path, grid: g}, nil
	}, blank, func(k *stdKeyed[*MinimumPremiumTable]) *MinimumPremiumTable {
		return &MinimumPremiumTable{Name: path, keyed: k}
	})
}

// SecondaryGuarantee is one guarantee of a universal_life block. Its
// duration is exactly one of ToPolicyYear (in force while the policy month
// is below 12 × ToPolicyYear), ToAge (below the anniversary at that
// attained age) and Lifetime; resolved for a policy whose end is read per
// policy and gives none, it has none of them (HasEnd, EndMonth). CatchUp
// (catch_up: allowed, the default) lets a failed test pass again later;
// without it the guarantee is lost the first month its test fails. Only
// its kind's keys are set.
type SecondaryGuarantee struct {
	// PerPolicy builds the policy's own guarantee when a number of it is
	// read per policy (items.go); nil when none is.
	PerPolicy    *ItemPolicy[SecondaryGuarantee]
	Name         string
	Kind         SGKind
	ToPolicyYear int
	ToAge        int
	Lifetime     bool
	CatchUp      bool
	// Loans is how the test treats policy loans: "" on a basis without a
	// policy_loans block, else set.
	Loans SGLoans

	// shadow_account
	CreditedRate          Varying[SGRate]
	InterestBonusFromYear int // policy year from which InterestBonus is added (0: none)
	InterestBonus         float64
	PremiumLoad           Varying[[]float64]
	// HasLoadSplit splits the premium load at the record's target premium:
	// PremiumLoadUpToTarget on the premiums paid in the policy year up to
	// it, PremiumLoadExcess on the rest (in place of PremiumLoad).
	HasLoadSplit          bool
	PremiumLoadUpToTarget Varying[[]float64]
	PremiumLoadExcess     Varying[[]float64]
	// NegativeBalanceRate, when HasNegativeBalanceRate, is the annual rate
	// the shadow account grows at while negative, in place of its credited
	// rate.
	HasNegativeBalanceRate bool
	NegativeBalanceRate    float64
	// COIOn is the value the shadow net amount at risk is measured on.
	COIOn              SGCOIOn
	Per1000FaceMonthly Varying[[]float64]
	PolicyFeeMonthly   Varying[float64]
	PctOfAVAnnual      Varying[float64]
	// COI is from a select & ultimate table times its scalar
	// (HasCOITable), or else by attained age (COIByAge).
	HasCOITable bool
	COITable    Varying[*SelectUltimateTable]
	COIScalar   Varying[float64]
	COIAdditive Varying[float64] // added to the table's annual rate, per 1 of NAR
	// COIRateBasis is what the COI table's rates are (coi.rate_basis, as
	// the policy's); "" when absent, the policy's coi.rate_basis then
	// (projection/ulsg.go). Not read by coi_by_attained_age, annual per
	// 1,000.
	COIRateBasis COIRateBasis
	COIByAge     Varying[AgeRates]

	// cumulative_premium
	MinimumPremium                Varying[MinimumPremium]
	Accrual                       SGAccrual
	InterestRate                  float64
	WithdrawalsReducePremiumsPaid bool

	// specified_premium: the annual premium; none (HasSpecifiedPremium
	// false) takes the record's sg_specified_premium.
	HasSpecifiedPremium bool
	SpecifiedPremium    Varying[float64]

	// The openings at the valuation date given on the guarantee
	// (opening_value: a shadow account's; premiums_paid, minimum_due: a
	// premium guarantee's), each unset (the zero Varying) when the file
	// leaves it out: the record's, else rebuilt, then. Read per policy
	// with Given (nil: not given), where the openings are set
	// (projection/ulsg.go), not on PolicySecondaryGuarantee.
	OpeningValue Varying[float64]
	PremiumsPaid Varying[float64]
	MinimumDue   Varying[float64]
}

// sgEnds are a guarantee's keys that give its end per policy, left out for
// a policy whose read gives none (ItemReads.LeaveOut, buildPerPolicy).
var sgEnds = []string{"to_policy_year", "to_age"}

// sgEndWords are a guarantee's end keys in the pages' words, with the
// guarantee named: "To age of secondary guarantee nlg", "Policy years of
// …". The messages on an end (not a whole number; the run log's count of
// policies given none) say them, so the pages, the run log and the run's
// stop say the same.
func sgEndWords(name string) map[string]string {
	of := " of secondary guarantee " + name
	return map[string]string{"to_age": "To age" + of, "to_policy_year": "Policy years" + of}
}

// HasEnd reports whether the guarantee has an end for the policy it is
// resolved for: false only for one whose end is read per policy and gives
// this policy none (a blank cell, no rule that matches, no table row, or
// 0), which the guarantee does not cover.
func (g *SecondaryGuarantee) HasEnd() bool { return g.Lifetime || g.ToAge > 0 || g.ToPolicyYear > 0 }

// EndMonth is the policy month the guarantee ends at for a policy issued
// at issueAge: 12 × ToPolicyYear, the anniversary at ToAge (0, ended from
// the start, at or past it at issue), or -1 for life; 0 for a policy it
// has no end for (HasEnd false), which it never holds.
func (g *SecondaryGuarantee) EndMonth(issueAge int) int {
	switch {
	case g.ToPolicyYear > 0:
		return 12 * g.ToPolicyYear
	case g.ToAge > 0:
		return max(12*(g.ToAge-issueAge), 0)
	case g.Lifetime:
		return -1
	}
	return 0
}

// PremiumBased reports whether the guarantee's test is on premiums paid.
func (g *SecondaryGuarantee) PremiumBased() bool {
	return g.Kind == SGCumulativePremium || g.Kind == SGSpecifiedPremium
}

// PolicySecondaryGuarantee is a secondary guarantee resolved for one
// policy.
type PolicySecondaryGuarantee struct {
	*SecondaryGuarantee
	CreditedRate          SGRate
	PremiumLoad           RepeatingVector
	PremiumLoadUpToTarget RepeatingVector
	PremiumLoadExcess     RepeatingVector
	Per1000FaceMonthly    RepeatingVector
	PolicyFeeMonthly      float64
	PctOfAVAnnual         float64
	COITable              *SelectUltimateTable
	COIScalar             float64
	COIAdditive           float64
	COIByAge              AgeRates
	MinimumPremium        MinimumPremium
	SpecifiedPremium      float64
}

// For resolves the varying terms for a policy.
func (g *SecondaryGuarantee) For(p Policy) (PolicySecondaryGuarantee, error) {
	if g.PerPolicy != nil { // numbers per policy: the policy's own guarantee
		own, err := g.PerPolicy.For(p)
		if err != nil {
			return PolicySecondaryGuarantee{SecondaryGuarantee: g}, err
		}
		g = &own
	}
	out := PolicySecondaryGuarantee{SecondaryGuarantee: g}
	var errs [12]error
	out.CreditedRate, errs[0] = g.CreditedRate.For(p)
	out.PremiumLoad, errs[1] = g.PremiumLoad.For(p)
	out.Per1000FaceMonthly, errs[2] = g.Per1000FaceMonthly.For(p)
	out.PolicyFeeMonthly, errs[3] = g.PolicyFeeMonthly.For(p)
	out.PctOfAVAnnual, errs[4] = g.PctOfAVAnnual.For(p)
	out.COITable, errs[5] = g.COITable.For(p)
	if errs[5] == nil {
		out.COITable, errs[5] = out.COITable.ForPolicy(g.COITable.Key(), p)
	}
	out.COIScalar, errs[6] = g.COIScalar.For(p)
	var errAdd error
	if out.COIAdditive, errAdd = g.COIAdditive.For(p); errAdd != nil {
		return out, errAdd
	}
	out.COIByAge, errs[7] = g.COIByAge.For(p)
	if out.COIByAge.std == annualAgeRates {
		out.COIByAge.StartAge = p.IssueAge
	}
	out.MinimumPremium, errs[8] = g.MinimumPremium.For(p)
	if errs[8] == nil {
		out.MinimumPremium.Table, errs[8] = out.MinimumPremium.Table.For(p)
	}
	if g.HasSpecifiedPremium && g.SpecifiedPremium.asLeftOut(p) { // a rule with no value, or no table row: the record's own
		own := *g
		own.HasSpecifiedPremium = false
		out.SecondaryGuarantee = &own
	} else {
		out.SpecifiedPremium, errs[9] = g.SpecifiedPremium.For(p)
	}
	out.PremiumLoadUpToTarget, errs[10] = g.PremiumLoadUpToTarget.For(p)
	out.PremiumLoadExcess, errs[11] = g.PremiumLoadExcess.For(p)
	return out, errors.Join(errs[:]...)
}

// minimumPremiumFile is a minimum premium: a number, or {table: path}.
type minimumPremiumFile struct {
	annual *float64
	table  *string
}

// FromNumber is an annual minimum read per policy (from_inforce,
// from_table: UI04).
func (minimumPremiumFile) FromNumber(x float64) (minimumPremiumFile, error) {
	return minimumPremiumFile{annual: &x}, nil
}

func (f *minimumPremiumFile) UnmarshalYAML(unmarshal func(any) error) error {
	var raw any
	if err := unmarshal(&raw); err != nil {
		return err
	}
	// The table alone (a file name: the standard table field's form, UI04).
	if t, ok := raw.(string); ok {
		if _, isNum := FlatRate(t); !isNum {
			f.table = &t
			return nil
		}
	}
	if _, ok := raw.(map[string]any); ok {
		var m minimumPremiumTableFile
		if err := unmarshal(&m); err != nil {
			return err
		}
		if m.Table == nil { // blank: an annual minimum of 0
			f.annual = new(float64)
			return nil
		}
		t := string(*m.Table)
		f.table = &t
		return nil
	}
	var x float64
	if err := unmarshal(&x); err != nil {
		return errors.New("minimum_premium_annual: give an annual amount per policy or {table: a CSV per 1,000 of face by issue age and policy year}")
	}
	f.annual = &x
	return nil
}

// sgFile is one guarantee in YAML.
type sgFile struct {
	Name         *string `yaml:"name"`
	Kind         *string `yaml:"kind"`
	ToPolicyYear *int    `yaml:"to_policy_year" blank:"0" blankclass:"feature"`
	ToAge        *int    `yaml:"to_age" blank:"0" blankclass:"feature"`
	Lifetime     *bool   `yaml:"lifetime"`
	CatchUp      *string `yaml:"catch_up"`
	Loans        *string `yaml:"loans"`

	CreditedRate          *Varying[yearRatesFile] `yaml:"credited_rate_by_policy_year" kindby:"kind"`
	InterestBonusFromYear *int                    `yaml:"interest_bonus_from_year" blank:"0" blankclass:"additive" kindby:"kind"`
	InterestBonus         *float64                `yaml:"interest_bonus" blank:"0" blankclass:"additive" kindby:"kind"`
	PremiumLoad           *Varying[[]float64]     `yaml:"premium_load_by_policy_year" blank:"0" blankclass:"additive" kindby:"kind"`
	PremiumLoadUpToTarget *Varying[[]float64]     `yaml:"premium_load_up_to_target_by_policy_year" blank:"0" blankclass:"additive" kindby:"kind"`
	PremiumLoadExcess     *Varying[[]float64]     `yaml:"premium_load_excess_by_policy_year" blank:"0" blankclass:"additive" kindby:"kind"`
	NegativeBalanceRate   *float64                `yaml:"negative_balance_rate" blank:"its credited rate" blankclass:"rate" kindby:"kind"`
	COIOn                 *string                 `yaml:"coi_on"`
	Per1000FaceMonthly    *Varying[[]float64]     `yaml:"per_1000_face_monthly_by_policy_year" blank:"0" blankclass:"feature" kindby:"kind"`
	PolicyFeeMonthly      *Varying[float64]       `yaml:"policy_fee_monthly" blank:"0" blankclass:"additive" kindby:"kind"`
	PctOfAVAnnual         *Varying[float64]       `yaml:"pct_of_av_annual" blank:"0" blankclass:"additive" kindby:"kind"`
	COI                   *sgCOIFile              `yaml:"coi"`
	COIByAge              *Varying[artFile]       `yaml:"coi_by_attained_age" indexes:"attained_age" kindby:"kind"`

	MinimumPremium    *Varying[minimumPremiumFile] `yaml:"minimum_premium_annual" kindby:"kind"`
	Accrual           *string                      `yaml:"accrual"`
	InterestRate      *float64                     `yaml:"interest_rate" blank:"0" blankclass:"rate" kindby:"kind"`
	WithdrawalsReduce *bool                        `yaml:"withdrawals_reduce_premiums_paid"`
	SpecifiedPremium  *Varying[float64]            `yaml:"specified_premium_annual" blank:"the record's own specified premium" blankclass:"feature" kindby:"kind"`

	OpeningValue *Varying[float64] `yaml:"opening_value" blank:"rebuilt from policy history" blankclass:"feature" kindby:"kind"`
	PremiumsPaid *Varying[float64] `yaml:"premiums_paid" blank:"rebuilt from policy history" blankclass:"feature" kindby:"kind"`
	MinimumDue   *Varying[float64] `yaml:"minimum_due" blank:"rebuilt from policy history" blankclass:"feature" kindby:"kind"`
	// Reads are the guarantee's numbers given per policy ({from_inforce},
	// {from_table}, a rule list: items.go), built again per policy
	// (SecondaryGuarantee.PerPolicy; UI04).
	Reads ItemReads `yaml:"-"`
	// fractions are the numbers with a fraction typed at a whole-number
	// key, which the decoder cut down: the build's errors.
	fractions []leafFraction
}

// sgPlain is sgFile with no decoder of its own, for DecodeItem.
type sgPlain sgFile

// UnmarshalYAML reads a guarantee, its numbers per policy where the file
// gives them so (items.go).
func (f *sgFile) UnmarshalYAML(unmarshal func(any) error) error {
	var p sgPlain
	reads, err := decodeItem(unmarshal, &p) // a fallback not whole: the build's (NotWhole)
	*f = sgFile(p)
	f.Reads = reads
	if err == nil { // a fraction typed at a whole number (to_age: 92.5): an error of the build, never cut
		f.fractions = fractionsAtWholeLeaves(unmarshal, reflect.TypeFor[sgPlain]())
	}
	return err
}

// kindKeys are the guarantee's keys that belong to one kind only.
func (f *sgFile) kindKeys() []modeKey {
	shadow, cumulative, specified := []string{string(SGShadowAccount)}, []string{string(SGCumulativePremium)}, []string{string(SGSpecifiedPremium)}
	return []modeKey{
		{"credited_rate_by_policy_year", f.CreditedRate != nil, shadow},
		{"interest_bonus_from_year", f.InterestBonusFromYear != nil, shadow},
		{"interest_bonus", f.InterestBonus != nil, shadow},
		{"premium_load_by_policy_year", f.PremiumLoad != nil, shadow},
		{"premium_load_up_to_target_by_policy_year", f.PremiumLoadUpToTarget != nil, shadow},
		{"premium_load_excess_by_policy_year", f.PremiumLoadExcess != nil, shadow},
		{"negative_balance_rate", f.NegativeBalanceRate != nil, shadow},
		{"coi_on", f.COIOn != nil, shadow},
		{"per_1000_face_monthly_by_policy_year", f.Per1000FaceMonthly != nil, shadow},
		{"policy_fee_monthly", f.PolicyFeeMonthly != nil, shadow},
		{"pct_of_av_annual", f.PctOfAVAnnual != nil, shadow},
		{"coi", f.COI != nil, shadow},
		{"coi_by_attained_age", f.COIByAge != nil, shadow},
		{"minimum_premium_annual", f.MinimumPremium != nil, cumulative},
		{"accrual", f.Accrual != nil, cumulative},
		{"interest_rate", f.InterestRate != nil, cumulative},
		{"withdrawals_reduce_premiums_paid", f.WithdrawalsReduce != nil, cumulative},
		{"specified_premium_annual", f.SpecifiedPremium != nil, specified},
		{"opening_value", f.OpeningValue != nil, shadow},
		{"premiums_paid", f.PremiumsPaid != nil, []string{string(SGCumulativePremium), string(SGSpecifiedPremium)}},
		{"minimum_due", f.MinimumDue != nil, []string{string(SGCumulativePremium), string(SGSpecifiedPremium)}},
	}
}

// build checks one guarantee, the i-th of the list at key; table paths are
// relative to the YAML file at base, and rates the universal_life interest
// rate scenarios (nil for none). tenors false leaves a credited rate's
// tenor unchecked (ReadSecondaryGuarantee: no scenarios are loaded).
func (f *sgFile) build(key string, base string, rates *scenarios.InterestRates, tenors bool) (SecondaryGuarantee, error) {
	g := SecondaryGuarantee{CatchUp: true, Accrual: SGAccrueMonthly, WithdrawalsReducePremiumsPaid: true,
		PremiumLoad: Flat([]float64(nil)), PremiumLoadUpToTarget: Flat([]float64(nil)), PremiumLoadExcess: Flat([]float64(nil)), COIOn: SGCOIOnShadow, Per1000FaceMonthly: Flat([]float64(nil)), PolicyFeeMonthly: Flat(0.0), PctOfAVAnnual: Flat(0.0),
		CreditedRate: Flat(SGRate{}), COITable: Flat[*SelectUltimateTable](nil), COIScalar: Flat(0.0), COIAdditive: Flat(0.0), COIByAge: Flat(AgeRates{}),
		MinimumPremium: Flat(MinimumPremium{}), SpecifiedPremium: Flat(0.0)}
	b := &block{key: key}
	if f.Name == nil || strings.TrimSpace(*f.Name) == "" { // blank: named by its place, guarantee_1
		g.Name = "guarantee_" + listPlace(key)
	} else {
		g.Name = strings.TrimSpace(*f.Name)
		b.add(checkListName(b.key, g.Name, wordName, wordNameRule))
		b.key = fmt.Sprintf("%s (%s)", b.key, g.Name)
	}
	if f.Kind != nil { // blank: no guarantee (the guarantee holds nothing and is not projected)
		g.Kind = choice(b, f.Kind, "kind", g.Kind, SGShadowAccount, SGCumulativePremium, SGSpecifiedPremium)
	}
	// An end that is not a whole number is said in the page's words
	// (sgEndWords), at the guarantee and not its key: the message Save and
	// check and the run give alike.
	ends := sgEndWords(g.Name)
	for _, x := range f.fractions {
		if w, ok := ends[x.key]; ok {
			b.add(yamlx.Worded(fmt.Sprintf("%s: the value typed, %s, is not a whole number", w, x.text), wholeValue(b.at(x.key), x.text)))
			continue
		}
		b.add(yamlx.Worded(fmt.Sprintf("%s.%s: the value typed, %s, is not a whole number", b.key, x.key, x.text), wholeValue(b.at(x.key), x.text)))
	}
	atLeast1 := func(k string, n int) error { return yamlx.AtLeastInt(k, n, 1) }
	durations := 0
	// An end read per policy (an in-force column, a table, rules) is the
	// guarantee's duration: each policy's own, none for a policy whose
	// read gives none or 0 (sgEnds, LeaveOut), which the guarantee then
	// does not cover. The item as the basis holds it has the read's
	// default, or nothing, in its place.
	for _, d := range []struct {
		key string
		v   *int
		dst *int
	}{{"to_policy_year", f.ToPolicyYear, &g.ToPolicyYear}, {"to_age", f.ToAge, &g.ToAge}} {
		read := f.Reads.Has(d.key)
		if d.v == nil && !read {
			continue
		}
		durations++
		if w := f.Reads.NotWhole(d.key); w != "" {
			// Typed (ValueError) so that a save giving it is refused at its
			// field, the file kept (ACT-258).
			b.add(yamlx.Worded(fmt.Sprintf("%s: %s", ends[d.key], w), &yamlx.ValueError{Key: b.at(d.key), Value: w, Rule: "must be a whole number"}))
		}
		if d.v != nil && !(read && *d.v == 0) {
			*d.dst = checked(b, d.v, d.key, atLeast1)
		}
	}
	if f.Lifetime != nil {
		durations++
		if g.Lifetime = *f.Lifetime; !g.Lifetime {
			b.addf("lifetime: give lifetime: true, or a to_policy_year or to_age instead")
		}
	}
	switch durations {
	case 0: // blank: the guarantee lasts no time, so holds nothing
		g.Kind = ""
	case 1:
	default:
		b.addf("duration: give exactly one of to_policy_year, to_age and lifetime: true")
	}
	g.CatchUp = choice(b, f.CatchUp, "catch_up", "allowed", "allowed", "not_allowed") != "not_allowed"
	g.Loans = choice(b, f.Loans, "loans", g.Loans, SGLoansSubtract, SGLoansVoid, SGLoansIgnore)
	if g.Kind == "" {
		return g, errors.Join(b.errs...)
	}
	b.add(otherModeKeys(b, "kind", string(g.Kind), f.kindKeys())...)
	// The openings: any number per policy, unset when left out.
	g.OpeningValue = given(b, f.OpeningValue, "opening_value").BlankUnset()
	g.PremiumsPaid = given(b, f.PremiumsPaid, "premiums_paid").BlankUnset()
	g.MinimumDue = given(b, f.MinimumDue, "minimum_due").BlankUnset()
	switch g.Kind {
	case SGShadowAccount:
		if f.CreditedRate != nil { // blank: 0
			name := b.at("credited_rate_by_policy_year")
			v, err := buildYearRates(*f.CreditedRate, name, false)
			b.add(err)
			if err == nil && tenors {
				b.add(checkYearRates(&v, "universal_life", name, rates)...)
			}
			g.CreditedRate = v
		}
		// Each read per policy is given (items.go); the item as the basis
		// holds it has the read's default, or nothing, in its place.
		fromRead, bonusRead := f.Reads.Has("interest_bonus_from_year"), f.Reads.Has("interest_bonus")
		hasFrom, hasBonus := f.InterestBonusFromYear != nil || fromRead, f.InterestBonus != nil || bonusRead
		if f.InterestBonusFromYear != nil && !(fromRead && *f.InterestBonusFromYear == 0) {
			g.InterestBonusFromYear = checked(b, f.InterestBonusFromYear, "interest_bonus_from_year", atLeast1)
		}
		if f.InterestBonus != nil {
			g.InterestBonus = *f.InterestBonus
		}
		switch {
		case hasBonus && !hasFrom:
			b.addf("interest_bonus needs interest_bonus_from_year")
		case hasFrom && !hasBonus:
			b.addf("interest_bonus_from_year needs interest_bonus")
		}
		for _, l := range []struct {
			p   *Varying[[]float64]
			k   string
			dst *Varying[[]float64]
		}{
			{f.PremiumLoad, "premium_load_by_policy_year", &g.PremiumLoad},
			{f.PremiumLoadUpToTarget, "premium_load_up_to_target_by_policy_year", &g.PremiumLoadUpToTarget},
			{f.PremiumLoadExcess, "premium_load_excess_by_policy_year", &g.PremiumLoadExcess},
		} {
			if l.p == nil {
				continue
			}
			*l.dst = given(b, l.p, l.k)
			b.add(Check(l.p, b.at(l.k), yamlx.Units)...)
		}
		g.HasLoadSplit = loadSplit(b, "", f.PremiumLoad, f.PremiumLoadUpToTarget, f.PremiumLoadExcess, false)
		if f.NegativeBalanceRate != nil {
			g.HasNegativeBalanceRate = true
			g.NegativeBalanceRate = checked(b, f.NegativeBalanceRate, "negative_balance_rate", yamlx.AboveMinusOne)
		}
		g.COIOn = choice(b, f.COIOn, "coi_on", g.COIOn, SGCOIOnShadow, SGCOIOnShadowFloored)
		if p := f.Per1000FaceMonthly; p != nil {
			g.Per1000FaceMonthly = given(b, p, "per_1000_face_monthly_by_policy_year")
			for _, xs := range p.Values() {
				b.add(yamlx.Withins(b.at("per_1000_face_monthly_by_policy_year"), xs, 0, 1000))
			}
		}
		// A number key, checked: at the guarantee's own key (k), which a
		// value read per record also reports.
		num := func(v Varying[float64], k string, check func(string, float64) error) Varying[float64] {
			for _, err := range Check(&v, b.at(k), check) {
				b.add(err)
			}
			return v
		}
		g.PolicyFeeMonthly = num(optional(b, f.PolicyFeeMonthly, "policy_fee_monthly", 0), "policy_fee_monthly", yamlx.NonNegative) // 0: none
		g.PctOfAVAnnual = num(optional(b, f.PctOfAVAnnual, "pct_of_av_annual", 0), "pct_of_av_annual", yamlx.Unit)
		switch {
		case f.COI != nil && f.COIByAge != nil:
			b.addf("cost of insurance: give exactly one of coi ({table, scalar}) and coi_by_attained_age ({start_age, rates})")
		case f.COI != nil || f.COIByAge == nil: // blank: a COI table of none, scalar 1
			g.HasCOITable = true
			if f.COI == nil {
				f.COI = &sgCOIFile{}
			}
			g.COIScalar = num(orNone(b, f.COI.Scalar, "coi.scalar", 1), "coi.scalar", yamlx.NonNegative)
			if f.COI.Table == nil {
				g.COITable = Flat(noCOITable()).Named(b.at("coi.table"))
			}
			if f.COI.Additive != nil {
				g.COIAdditive = num(optional(b, f.COI.Additive, "coi.additive", 0), "coi.additive", func(k string, x float64) error { return yamlx.Within(k, x, math.Inf(-1), math.Inf(1)) })
			} else {
				g.COIAdditive.name = b.at("coi.additive")
			}
			g.COIRateBasis = choice(b, f.COI.RateBasis, "coi.rate_basis", "", COIAnnualDividedBy12, COIMonthlyPer1000, COIAnnualConstantForce)
			if f.COI.Table != nil {
				paths := tablePaths(f.COI.Table).Named(b.at("coi.table"))
				v, err := mapVarying(paths, blankAs(cached(base, LoadCOITableCSV), noCOITable))
				if err != nil {
					err = fmt.Errorf("%s: %w", paths.name, err)
				}
				g.COITable = v
				b.add(err)
			}
		default:
			v := f.COIByAge.Named(b.at("coi_by_attained_age"))
			ages, err := mapVarying(v, func(a artFile) (AgeRates, error) {
				s, err := a.build()
				rates := AgeRates{Name: v.name, StartAge: s.StartAge, Rates: s.Rates}
				if s.policyYear {
					rates.std = annualAgeRates
				}
				return rates, err
			})
			if err != nil {
				err = fmt.Errorf("%s: %w", v.name, err)
			}
			g.COIByAge = ages
			b.add(err)
		}
	case SGCumulativePremium:
		if f.MinimumPremium != nil { // blank: an annual minimum of 0
			mpv := f.MinimumPremium.Named(b.at("minimum_premium_annual"))
			table := cached(base, LoadMinimumPremiumCSV)
			v, err := mapVarying(mpv, func(m minimumPremiumFile) (MinimumPremium, error) {
				if m.table == nil {
					if err := yamlx.NonNegative(mpv.name, *m.annual); err != nil {
						return MinimumPremium{}, err
					}
					return MinimumPremium{Annual: *m.annual}, nil
				}
				t, err := table(*m.table)
				if err != nil {
					err = fmt.Errorf("%s: %w", mpv.name, err)
				}
				return MinimumPremium{Table: t}, err
			})
			g.MinimumPremium = v
			b.add(err)
		}
		g.Accrual = choice(b, f.Accrual, "accrual", g.Accrual, SGAccrueMonthly, SGAccrueAnnual)
		if f.InterestRate != nil {
			g.InterestRate = checked(b, f.InterestRate, "interest_rate", yamlx.AboveMinusOne)
		}
		g.WithdrawalsReducePremiumsPaid = yamlx.DeclaredValue(f, "WithdrawalsReduce", f.WithdrawalsReduce, g.WithdrawalsReducePremiumsPaid)
	case SGSpecifiedPremium:
		if f.SpecifiedPremium != nil {
			g.HasSpecifiedPremium = true
			g.SpecifiedPremium = f.SpecifiedPremium.Named(b.at("specified_premium_annual"))
			for _, err := range NonNegative(&g.SpecifiedPremium, b.at("specified_premium_annual")) {
				b.add(err)
			}
		}
	}
	return g, errors.Join(b.errs...)
}

// buildPerPolicy is build, with the guarantee built again for each policy
// when it reads numbers per policy (PerPolicy): an end read per policy
// left out for a policy whose read gives none (sgEnds).
func (f *sgFile) buildPerPolicy(key string, base string, rates *scenarios.InterestRates, tenors bool) (*SecondaryGuarantee, error) {
	built, err := f.build(key, base, rates, tenors)
	g := &built
	if err != nil {
		return g, err
	}
	fi := *f
	ends := sgEndWords(g.Name)
	fi.Reads = f.Reads.LeaveOut("the guarantee does not cover them", ends)
	at := key // the guarantee's key with its name, as the build's messages give it
	if f.Name != nil && strings.TrimSpace(*f.Name) != "" {
		at = fmt.Sprintf("%s (%s)", key, g.Name)
	}
	g.PerPolicy = NewItemPolicy(at, at, fi.Reads, func(reads ItemReads, p Policy) (SecondaryGuarantee, error) {
		if k, words := reads.notWholeFor(p, sgEnds); k != "" { // never cut down
			return SecondaryGuarantee{}, &LeafError{fmt.Sprintf("%s: %s", ends[k], words)}
		}
		ff, err := ReadItem(fi, reads, p)
		if err != nil {
			return SecondaryGuarantee{}, err
		}
		return ff.build(key, base, rates, tenors)
	})
	return g, nil
}

// sgBlock is the secondary guarantee keys of a universal_life block.
// noTenors leaves the credited rates' tenors unchecked (ReadGuarantees).
type sgBlock struct {
	noTenors        bool
	Guarantees      []sgFile
	TestFrequency   *string
	ZeroAVLapse     *Varying[[]float64]
	ScalarWhileHeld *Varying[float64]
	ZeroAVCharges   *string
	DeficitRate     *Varying[float64]
}

// buildSecondaryGuarantees checks the guarantee keys of a universal_life
// block into u.
func (u *UniversalLife) buildSecondaryGuarantees(f sgBlock, base string) error {
	const key = "universal_life"
	b := &block{key: key}
	list := f.Guarantees
	names := listNames{}
	for i := range list {
		k := fmt.Sprintf("%s.secondary_guarantees[%d]", key, i)
		g, err := list[i].buildPerPolicy(k, base, u.InterestRates, !f.noTenors)
		b.add(err)
		if g.Kind == "" && err == nil { // blank kind or duration: no guarantee
			continue
		}
		b.add(names.twice(k, g.Name))
		u.SecondaryGuarantees = append(u.SecondaryGuarantees, *g)
	}
	u.SGTestFrequency = choice(b, f.TestFrequency, "test_frequency", SGTestMonthly, SGTestMonthly, SGTestAnnual)
	u.ZeroAVCharges = choice(b, f.ZeroAVCharges, "zero_av_charges", SGWaive, SGWaive, SGDeficit)
	if f.DeficitRate != nil {
		u.DeficitInterestRate = given(b, f.DeficitRate, "deficit_interest_rate")
		switch {
		case u.ZeroAVCharges != SGDeficit:
			b.addf("deficit_interest_rate applies with %s: deficit", b.at("zero_av_charges"))
		default:
			b.add(Check(&u.DeficitInterestRate, b.at("deficit_interest_rate"), yamlx.AboveMinusOne)...)
		}
	}
	u.LapseScalarWhileGuaranteed = Flat(1.0)
	if f.ZeroAVLapse != nil {
		v := f.ZeroAVLapse.Named("lapse.when_guaranteed_zero_av_by_policy_year")
		u.LapseWhenGuaranteedZeroAV, u.HasZeroAVLapse = v, true
		b.add(Check(&v, v.name, yamlx.Units)...)
	}
	if f.ScalarWhileHeld != nil {
		f.ScalarWhileHeld.blankDefault(1)
		f.ScalarWhileHeld.orDefault(1)
		f.ScalarWhileHeld.setBlank(1) // a record a table has no row for: 1, as the key left out (TB D10)
		u.LapseScalarWhileGuaranteed = f.ScalarWhileHeld.Named("lapse.scalar_while_guaranteed")
		b.add(NonNegative(&u.LapseScalarWhileGuaranteed, "lapse.scalar_while_guaranteed")...)
	}
	if len(list) == 0 {
		for _, k := range []struct {
			name string
			set  bool
		}{{key + ".test_frequency", f.TestFrequency != nil}, {"lapse.when_guaranteed_zero_av_by_policy_year", f.ZeroAVLapse != nil},
			{"lapse.scalar_while_guaranteed", f.ScalarWhileHeld != nil}, {key + ".zero_av_charges", f.ZeroAVCharges != nil},
			{key + ".deficit_interest_rate", f.DeficitRate != nil}} {
			if k.set {
				b.add(fmt.Errorf("%s applies to secondary guarantees; the block has none", k.name))
			}
		}
	}
	return errors.Join(b.errs...)
}

// checkSGLoans checks the loans key of a block's guarantees (key names the
// block) against the basis' policy loans: required on each when the basis
// has a policy_loans block, an error on any when it has none.
func checkSGLoans(key string, gs []SecondaryGuarantee, hasLoans bool) error {
	var errs []error
	for i, g := range gs {
		k := fmt.Sprintf("%s.secondary_guarantees[%d] (%s).loans", key, i, g.Name)
		switch {
		case !hasLoans && g.Loans != "":
			errs = append(errs, fmt.Errorf("%s applies with a policy_loans block; the basis has none", k))
		}
	}
	return errors.Join(errs...)
}

// resolveSecondaryGuarantees fills a policy's guarantee terms.
func (u *UniversalLife) resolveSecondaryGuarantees(p Policy, out *PolicyUniversalLife) error {
	if len(u.SecondaryGuarantees) == 0 {
		out.LapseScalarWhileGuaranteed = 1
		return nil
	}
	var errs []error
	for i := range u.SecondaryGuarantees {
		g, err := u.SecondaryGuarantees[i].For(p)
		errs = append(errs, err)
		out.SecondaryGuarantees = append(out.SecondaryGuarantees, g)
	}
	var err error
	if u.HasZeroAVLapse {
		out.LapseWhenGuaranteedZeroAV, err = u.LapseWhenGuaranteedZeroAV.For(p)
		errs = append(errs, err)
	}
	out.LapseScalarWhileGuaranteed, err = u.LapseScalarWhileGuaranteed.For(p)
	if !u.LapseScalarWhileGuaranteed.IsSet() {
		out.LapseScalarWhileGuaranteed = 1
	}
	errs = append(errs, err)
	return errors.Join(errs...)
}

// ReadSecondaryGuarantee reads one guarantee of a secondary_guarantees list
// (its YAML text) through the loader's checks, at key, its tables relative
// to the folder dir, without the interest rate scenarios (a credited rate's
// tenor is not checked against them): the GUI's read-back puts the
// guarantee in words from what it builds.
func ReadSecondaryGuarantee(raw []byte, key, dir string) (*SecondaryGuarantee, error) {
	var f sgFile
	if err := yamlx.Decode(raw, &f); err != nil {
		return &SecondaryGuarantee{}, fmt.Errorf("%s: %w", key, err)
	}
	base := filepath.Join(dir, "page.yaml")
	if err := errors.Join(resolveTables(&f, base)...); err != nil { // from_table, as the loader reads it
		return &SecondaryGuarantee{}, err
	}
	return f.buildPerPolicy(key, base, nil, false)
}

// guaranteesFile is the secondary guarantee keys of a universal_life
// block on their own, as ReadGuarantees reads them: the lapse keys by the
// names they have under lapse.
type guaranteesFile struct {
	Guarantees      []sgFile            `yaml:"secondary_guarantees"`
	TestFrequency   *string             `yaml:"test_frequency"`
	ZeroAVCharges   *string             `yaml:"zero_av_charges"`
	DeficitRate     *Varying[float64]   `yaml:"deficit_interest_rate" blank:"0" blankclass:"rate"`
	ZeroAVLapse     *Varying[[]float64] `yaml:"when_guaranteed_zero_av_by_policy_year" blank:"the base rate" blankclass:"feature"`
	ScalarWhileHeld *Varying[float64]   `yaml:"scalar_while_guaranteed" blank:"1" blankclass:"multiplicative"`
}

// ReadGuarantees reads a universal_life block's secondary guarantees and
// the keys shared by all of them (test_frequency, zero_av_charges,
// deficit_interest_rate, and lapse's when_guaranteed_zero_av_by_policy_year
// and scalar_while_guaranteed, here beside them) through the loader's
// checks, tables relative to the folder dir, without the interest rate
// scenarios: the GUI's read-back of the whole list.
func ReadGuarantees(raw []byte, dir string) (*UniversalLife, error) {
	var f guaranteesFile
	u := &UniversalLife{}
	if err := yamlx.Decode(raw, &f); err != nil {
		return u, err
	}
	base := filepath.Join(dir, "page.yaml")
	if err := errors.Join(resolveTables(&f, base)...); err != nil { // from_table, as the loader reads it
		return u, err
	}
	err := u.buildSecondaryGuarantees(sgBlock{noTenors: true, Guarantees: f.Guarantees, TestFrequency: f.TestFrequency, ZeroAVLapse: f.ZeroAVLapse,
		ScalarWhileHeld: f.ScalarWhileHeld, ZeroAVCharges: f.ZeroAVCharges, DeficitRate: f.DeficitRate}, base)
	return u, err
}

// sgCOIFile is a guarantee's coi block.
type sgCOIFile struct {
	Table     *Varying[tableRef] `yaml:"table" kindby:"kind" meaning:"coi.rate_basis"`
	Scalar    *Varying[float64]  `yaml:"scalar" blank:"1" blankclass:"multiplicative" kindby:"kind"`
	Additive  *Varying[float64]  `yaml:"additive" blank:"0" blankclass:"additive" kindby:"kind" meaning:"coi.rate_basis"` // optional; default 0
	RateBasis *string            `yaml:"rate_basis"`                                                                      // optional; default the policy's coi.rate_basis
}

// listPlace is the 1-based place of the list item at key (...[i]), "1"
// for a key not in a list: a blank name's number.
func listPlace(key string) string {
	i, j := strings.LastIndex(key, "["), strings.LastIndex(key, "]")
	if i < 0 || j < i {
		return "1"
	}
	n, err := strconv.Atoi(key[i+1 : j])
	if err != nil {
		return "1"
	}
	return strconv.Itoa(n + 1)
}
