package assumptions

import (
	"errors"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// Premium is the premium module's assumptions (the premium block): how much
// a premium-paying policy pays on each due date, and, for an account value
// contract, the front-end load taken from each premium and the premium bonus
// credited on top. In YAML:
//
//	premium:
//	  type: fixed_pct                          # fixed_amount (default), fixed_pct or rate_per_1000
//	  pct_of: face                             # fixed_pct: face or account_value
//	  pct_by_policy_year: [0.02]               # fixed_pct: annual premium ÷ base, by policy year
//	  rate_table: ../tables/term20_rates.csv   # rate_per_1000: annual premium per 1,000 of face
//	  policy_fee_annual: 60                    # rate_per_1000: optional; default 0
//	  modal_factors: {monthly: 0.0875}         # rate_per_1000: optional; default 1 ÷ payments a year
//	  front_end_load_by_policy_year: [0.02, 0] # account value contracts only; default none
//	  bonus_by_policy_year: [0.03, 0]          # account value contracts only; default none
//	  mode: monthly                            # optional; default each record's premium_mode
//
// Single premium and paid-up policies ignore the block: a single premium is
// the record's modal_premium, at issue, with no load or bonus (but a single
// premium FDA or FIA takes the block's load and bonus), and a paid-up
// policy pays nothing. The type and pct_of are one value for the line; the
// rates by policy year can vary by policy like any other assumption.
//
// A rate_per_1000 premium (traditional products only) is the company's
// rate book: on each due date
//
//	(rate(issue age, policy year) × face at issue ÷ 1,000 + policy fee) × modal factor × scale(policy year)
//
// with the rate from rate_table (one row per issue age, one column per
// policy year, the last repeating; key columns sex, smoker and uw_class
// allowed, PremiumRateTable), the face the record's face (a face that grows
// does not change it), the modal factor the policy's mode's in
// modal_factors (default 1 ÷ payments a year) and the scale
// scale_by_policy_year. The record's modal_premium is not read. A single
// premium is the policy year 1 rate × face ÷ 1,000 + fee, at issue. The
// table, fee and factors vary by policy like any other assumption.
type Premium struct {
	Type PremiumAmountType
	// PctOf is what a fixed_pct premium is a share of.
	PctOf PremiumBase
	// PctByPolicyYear is the annual premium as a share of PctOf, by policy
	// year (the last repeats); it is split evenly over the premium mode.
	PctByPolicyYear Varying[[]float64]
	// FrontEndLoad and Bonus are shares of each premium, by policy year (the
	// last repeats; empty means none): the load is kept by the company, the
	// bonus credited to the account value on top of the premium.
	FrontEndLoad Varying[[]float64]
	Bonus        Varying[[]float64]
	// ScaleByPolicyYear multiplies a periodic premium's modal_premium, by
	// policy year (the last repeats; empty, or all 1, is level): a
	// modified-premium plan, a premium holiday (0) or scheduled increases.
	// A record's modal_premium_by_policy_year replaces it.
	ScaleByPolicyYear Varying[[]float64]
	// RateTable, PolicyFee and ModalFactors set a rate_per_1000 premium:
	// the annual premium per 1,000 of face by issue age and policy year,
	// the annual policy fee added to it, and the share of the annual
	// premium paid on each due date by mode (unset: the even split).
	RateTable    Varying[*PremiumRateTable]
	PolicyFee    Varying[float64]
	ModalFactors Varying[ModalFactors]
	// Mode is each policy's premium mode (annual, semiannual, quarterly or
	// monthly; single on a deferred annuity), set in place of the in-force
	// premium_mode when the file gives it; "" (the key left out) is the
	// record's. GivesMode reports which.
	Mode Varying[string]
}

// PremiumModeValues are the values premium.mode takes; single only on a
// deferred annuity (validatePremium).
var PremiumModeValues = []string{"annual", "semiannual", "quarterly", "monthly", "single"}

// GivesMode reports whether the block sets the policies' premium mode
// (premium.mode), in place of the in-force premium_mode.
func (p *Premium) GivesMode() bool {
	return p != nil && slices.ContainsFunc(p.Mode.Values(), func(m string) bool { return m != "" })
}

// PremiumAmountType is how the premium module sets a premium.
type PremiumAmountType string

const (
	// FixedAmount: the record's modal_premium, in dollars, on every due date.
	FixedAmount PremiumAmountType = "fixed_amount"
	// FixedPct: a share of the face or account value (pct_of), by policy year.
	FixedPct PremiumAmountType = "fixed_pct"
	// RatePer1000: a rate per 1,000 of the face at issue from a table by
	// issue age and policy year, plus a policy fee, times the mode's factor.
	RatePer1000 PremiumAmountType = "rate_per_1000"
)

// PremiumBase is what a fixed_pct premium is a share of.
type PremiumBase string

const (
	PctOfFace         PremiumBase = "face"
	PctOfAccountValue PremiumBase = "account_value"
)

// PolicyPremium is the premium block resolved for one policy.
type PolicyPremium struct {
	Type            PremiumAmountType
	PctOf           PremiumBase
	PctByPolicyYear RepeatingVector
	FrontEndLoad    RepeatingVector
	Bonus           RepeatingVector
	// Where the policy's months fall in PctByPolicyYear, FrontEndLoad and
	// Bonus (read with AtMonth).
	PctIndex, FrontEndLoadIndex, BonusIndex ListIndex
	// ScaleByPolicyYear multiplies modal_premium by policy year; empty is
	// level.
	ScaleByPolicyYear RepeatingVector
	// RatePer1000, PolicyFee and ModalFactors are a rate_per_1000
	// premium's: the policy's row of the rate table (its issue age's, by
	// policy year, the last repeating), the annual fee and the factors.
	RatePer1000  RepeatingVector
	PolicyFee    float64
	ModalFactors ModalFactors
}

// For resolves the rates by policy year for a policy.
func (p *Premium) For(pol Policy) (*PolicyPremium, error) {
	pct, err1 := p.PctByPolicyYear.For(pol)
	load, err2 := p.FrontEndLoad.For(pol)
	bonus, err3 := p.Bonus.For(pol)
	scale, err4 := p.ScaleByPolicyYear.For(pol)
	if err := errors.Join(err1, err2, err3, err4); err != nil {
		return nil, err
	}
	out := &PolicyPremium{Type: p.Type, PctOf: p.PctOf, PctByPolicyYear: pct, FrontEndLoad: load, Bonus: bonus, ScaleByPolicyYear: scale,
		PctIndex: ListIndexFor(p.PctByPolicyYear, pol), FrontEndLoadIndex: ListIndexFor(p.FrontEndLoad, pol), BonusIndex: ListIndexFor(p.Bonus, pol)}
	if p.Type == RatePer1000 {
		t, err1 := p.RateTable.For(pol)
		var err2 error
		if err1 == nil {
			out.RatePer1000, err2 = t.Rates("premium.rate_table", pol)
		}
		var err3, err4 error
		out.PolicyFee, err3 = p.PolicyFee.For(pol)
		out.ModalFactors, err4 = p.ModalFactors.For(pol)
		if err := errors.Join(err1, err2, err3, err4); err != nil {
			return nil, fmt.Errorf("premium: %w", err)
		}
	}
	return out, nil
}

// PremiumRateTable is a rate_per_1000 premium's table: the annual premium
// per 1,000 of face by issue age and policy year, read from a standard
// table (standardtable.go: the indexes and the rules past them its field
// declares, premiumFile's rate_table): an issue age outside the rows
// stops the run, the last policy year's rate repeats, so a level premium
// is one row per issue age. Key columns (any in-force field) give a table
// per combination.
type PremiumRateTable struct {
	name  string
	grid  *stdGrid
	keyed *stdKeyed[*PremiumRateTable] // nil without key columns
}

// premiumRateSpec is how a premium rate table is read.
var premiumRateSpec = stdSpecOf(reflect.TypeFor[premiumFile](), "rate_table", stdSpec{what: "premium rate table", units: yamlx.TableUnitPerThousand, lo: 0, hi: math.Inf(1), flat: flatByAge})

// LoadPremiumRateCSV reads a premium rate table: rates of 0 or more.
func LoadPremiumRateCSV(path string) (*PremiumRateTable, error) {
	st, err := readStandard(path, premiumRateSpec)
	if err != nil {
		return nil, err
	}
	path = st.tab.file // the file, its between read
	return standardOf(st, func(g *stdGrid) (*PremiumRateTable, error) {
		return &PremiumRateTable{name: path, grid: g}, nil
	}, noPremiumRates(), func(k *stdKeyed[*PremiumRateTable]) *PremiumRateTable {
		return &PremiumRateTable{name: path, keyed: k}
	})
}

// Name is the table's file.
func (t *PremiumRateTable) Name() string { return t.name }

func (t *PremiumRateTable) standardTables() []stdTabled { return keyedTables(t.keyed) }

// Rates is a policy's row: its combination's (a table with key columns:
// a premium of 0 for a policy matching none), at its issue age, by policy
// year. A table with no row for its issue age is an error.
//
// input is the key of the input naming the table, for the error.
func (t *PremiumRateTable) Rates(input string, p Policy) (RepeatingVector, error) {
	if t.keyed != nil {
		t = t.keyed.of(p)
	}
	if t.grid.alternative {
		a := t.grid.bindAnnual(p, 0)
		rates := make(RepeatingVector, maxPolicyYears)
		for y := range rates {
			x, err := a.rate("premium rate table", y+1)
			if err != nil {
				return nil, err
			}
			rates[y] = x
		}
		return rates, nil
	}
	row, ok := t.grid.row(p.IssueAge)
	if !ok {
		return nil, fmt.Errorf("rate_table %s has no row for issue age %d (its issue ages are %s)", t.name, p.IssueAge, t.grid.ax[0].span())
	}
	return RepeatingVector(row), nil
}

// Stepped reports whether any row's rates change by policy year.
func (t *PremiumRateTable) Stepped() bool {
	tables := []*PremiumRateTable{t}
	if t.keyed != nil {
		tables = t.keyed.all()
	}
	for _, x := range tables {
		g := x.grid
		if g.alternative && Stepped(g.cells) {
			return true
		}
		for i := range max(g.ax[0].n, 1) {
			if Stepped(g.cells[i*g.cols() : (i+1)*g.cols()]) {
				return true
			}
		}
	}
	return false
}

// LevelScale reports whether a premium scale by policy year is level: empty,
// or every factor 1.
func LevelScale(scale []float64) bool {
	for _, x := range scale {
		if x != 1 {
			return false
		}
	}
	return true
}

// Modified reports whether any policy's premium scale is not level.
func (p *Premium) Modified() bool {
	for _, xs := range p.ScaleByPolicyYear.Values() {
		if !LevelScale(xs) {
			return true
		}
	}
	return false
}

// SteppedPct reports whether a fixed_pct premium of the face varies by
// policy year for any policy: a modified premium, as a scale that is not
// level is.
func (p *Premium) SteppedPct() bool {
	if p.Type != FixedPct || p.PctOf != PctOfFace {
		return false
	}
	for _, xs := range p.PctByPolicyYear.Values() {
		if Stepped(xs) {
			return true
		}
	}
	return false
}

// SteppedRates reports whether a rate_per_1000 premium's rates change by
// policy year in any row of any policy's table: a modified premium, as a
// scale that is not level is.
func (p *Premium) SteppedRates() bool {
	if p.Type != RatePer1000 {
		return false
	}
	for _, t := range p.RateTable.Values() {
		if t != nil && t.Stepped() {
			return true
		}
	}
	return false
}

// Stepped reports whether rates by policy year are not all the same.
func Stepped(rates []float64) bool {
	for _, x := range rates {
		if x != rates[0] {
			return true
		}
	}
	return false
}

type premiumFile struct {
	Type         *string                    `yaml:"type"`                                                                                     // optional; default fixed_amount
	PctOf        *string                    `yaml:"pct_of"`                                                                                   // fixed_pct only
	Pct          *Varying[[]float64]        `yaml:"pct_by_policy_year" read:"monthly" blank:"0" blankclass:"feature"`                         // fixed_pct only
	FrontEndLoad *Varying[[]float64]        `yaml:"front_end_load_by_policy_year" read:"monthly" blank:"0" blankclass:"additive"`             // optional; default none
	Bonus        *Varying[[]float64]        `yaml:"bonus_by_policy_year" read:"monthly" blank:"0" blankclass:"additive"`                      // optional; default none
	Scale        *Varying[[]float64]        `yaml:"scale_by_policy_year" blank:"1" blankclass:"multiplicative"`                               // optional; default level
	RateTable    *Varying[tableRef]         `yaml:"rate_table" indexes:"issue_age,policy_year" index_scope:"policy" outside:"issue_age:stop"` // rate_per_1000 only
	PolicyFee    *Varying[float64]          `yaml:"policy_fee_annual" blank:"0.0" blankclass:"additive"`                                      // rate_per_1000 only; default 0
	ModalFactors *Varying[modalFactorsFile] `yaml:"modal_factors"`                                                                            // rate_per_1000 only; default the even split
	Mode         *Varying[string]           `yaml:"mode"`                                                                                     // optional; default each record's premium_mode
}

// build checks the block on its own; Basis.validatePremium checks it against
// the product.
func (f *premiumFile) build(base string) (*Premium, error) {
	return f.buildWith(cached(base, LoadPremiumRateCSV))
}

// ReadPremium reads a premium block (the YAML under premium:) through the
// loader's keys and checks, on its own: the GUI's read-back puts the block
// in words from what it builds. A rate table is named, not read (its
// table holds no rows).
func ReadPremium(raw []byte) (*Premium, error) {
	var f premiumFile
	if err := yamlx.Decode(raw, &f); err != nil {
		return nil, err
	}
	return f.buildWith(func(p string) (*PremiumRateTable, error) {
		return &PremiumRateTable{name: strings.TrimSpace(p), grid: &stdGrid{cells: make([]float64, 1)}}, nil
	})
}

// buildWith is build with the rate tables read by table.
func (f *premiumFile) buildWith(table func(string) (*PremiumRateTable, error)) (*Premium, error) {
	const key = "premium"
	p := &Premium{Type: FixedAmount, PctByPolicyYear: Flat([]float64{}), FrontEndLoad: Flat([]float64{}), Bonus: Flat([]float64{}),
		ScaleByPolicyYear: Flat([]float64{}), PolicyFee: Flat(0.0), ModalFactors: Flat(ModalFactors{}), Mode: Flat("")}
	b := &block{key: key}
	if f.Type != nil && strings.EqualFold(strings.TrimSpace(*f.Type), "solved") {
		b.addf("type: solved is not supported yet (see the product backlog); use fixed_amount, fixed_pct or rate_per_1000")
	} else {
		p.Type = choice(b, f.Type, "type", p.Type, FixedAmount, FixedPct, RatePer1000)
	}
	p.PctOf = choice(b, f.PctOf, "pct_of", p.PctOf, PctOfFace, PctOfAccountValue)
	p.PctByPolicyYear = optional(b, f.Pct, "pct_by_policy_year", []float64{})
	if p.Type == FixedPct { // a record with no share pays 0; an empty list is no premium pattern
		p.PctByPolicyYear.blankReadsAs([]float64{0})
	}
	p.FrontEndLoad = optional(b, f.FrontEndLoad, "front_end_load_by_policy_year", []float64{})
	p.Bonus = optional(b, f.Bonus, "bonus_by_policy_year", []float64{})
	p.ScaleByPolicyYear = optional(b, f.Scale, "scale_by_policy_year", []float64{})
	if f.Mode != nil {
		var err error
		p.Mode, err = MapVarying(*f.Mode, b.at("mode"), func(s string) (string, error) {
			if strings.TrimSpace(s) == "" { // blank: each record's own mode
				return "", nil
			}
			return yamlx.Choice(b.at("mode"), s, PremiumModeValues...)
		})
		b.add(err)
		p.Mode.blankWhenUnmatched("")
	}

	hasPct := false
	for _, rates := range p.PctByPolicyYear.Values() {
		hasPct = hasPct || len(rates) > 0
	}
	if p.Type == FixedPct {
		if p.PctOf == "" {
			b.addf("type fixed_pct needs %s: face or account_value", b.at("pct_of"))
		}
		for _, rates := range p.PctByPolicyYear.Values() {
			if len(rates) == 0 {
				b.addf("type fixed_pct needs %s: the annual premium as a share of the %s, by policy year", b.at("pct_by_policy_year"), orBase(p.PctOf))
				break
			}
		}
	} else if hasPct {
		b.addf("pct_by_policy_year applies to type fixed_pct only; leave it [] for %s", p.Type)
	}
	if p.Type == FixedAmount && f.PctOf != nil {
		b.addf("pct_of applies to type fixed_pct only; leave it out for fixed_amount (the premium is each record's amount)")
	}
	b.add(f.buildRates(b, p, table)...)
	for _, r := range []struct {
		v     *Varying[[]float64]
		name  string
		check func(string, []float64) error
	}{
		{&p.PctByPolicyYear, "pct_by_policy_year", yamlx.Units},
		{&p.FrontEndLoad, "front_end_load_by_policy_year", yamlx.Units},
		{&p.Bonus, "bonus_by_policy_year", yamlx.Units},
		{&p.ScaleByPolicyYear, "scale_by_policy_year", yamlx.NonNegatives},
	} {
		b.add(Check(r.v, b.at(r.name), r.check)...)
	}
	if p.Type == FixedPct && p.Modified() {
		b.addf("scale_by_policy_year: a fixed_pct premium is already a pattern by policy year (pct_by_policy_year); leave the scale out")
	}
	return p, errors.Join(b.errs...)
}

// buildRates reads a rate_per_1000 premium's keys into p: rate_table
// (required, each file read once), policy_fee_annual (0 or more) and
// modal_factors (each above 0). With another type they must be left out,
// and with this one pct_of must.
func (f *premiumFile) buildRates(b *block, p *Premium, table func(string) (*PremiumRateTable, error)) []error {
	if p.Type != RatePer1000 {
		only := []string{string(RatePer1000)}
		return otherModeKeys(b, "type", string(p.Type), []modeKey{
			{"rate_table", f.RateTable != nil, only}, {"policy_fee_annual", f.PolicyFee != nil, only}, {"modal_factors", f.ModalFactors != nil, only}})
	}
	var errs []error
	if f.PctOf != nil {
		errs = append(errs, fmt.Errorf("%s applies to type fixed_pct only; leave it out for rate_per_1000 (the premium is per 1,000 of the face)", b.at("pct_of")))
	}
	if f.RateTable == nil { // blank: a premium of 0
		p.RateTable = Flat(noPremiumRates()).Named(b.at("rate_table"))
	} else {
		paths := given(b, tablePaths(f.RateTable), "rate_table")
		t, err := mapVarying(paths, blankAs(table, noPremiumRates))
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", b.at("rate_table"), err))
		}
		p.RateTable = t
	}
	p.PolicyFee = optional(b, f.PolicyFee, "policy_fee_annual", 0.0)
	errs = append(errs, NonNegative(&p.PolicyFee, b.at("policy_fee_annual"))...)
	if f.ModalFactors != nil {
		m, err := mapVarying(given(b, f.ModalFactors, "modal_factors"), func(x modalFactorsFile) (ModalFactors, error) { return x.build() })
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", b.at("modal_factors"), err))
		}
		p.ModalFactors = m
	}
	return errs
}

func orBase(b PremiumBase) string {
	if b == "" {
		return "face or account value"
	}
	return strings.ReplaceAll(string(b), "_", " ")
}

// HasCharges reports whether any policy has a front-end load or premium bonus.
func (p *Premium) HasCharges() bool {
	return anyRate(p.FrontEndLoad) || anyRate(p.Bonus)
}

// anyRate reports whether any policy has a nonzero rate in any policy year.
func anyRate(v Varying[[]float64]) bool {
	for _, xs := range v.Values() {
		for _, x := range xs {
			if x != 0 {
				return true
			}
		}
	}
	return false
}

// validatePremium checks the premium block against the product: a % of
// face premium needs a face (not an FDA), a % of account value premium, a
// front-end load or a premium bonus needs an account value (an FDA or UL),
// a UL takes its premium load from universal_life, not a front-end load,
// and a single premium FDA or FIA takes only the load and bonus from it
// (its premium is the record's, at issue).
func (b *Basis) validatePremium() error {
	p := b.Premium
	if p == nil {
		return nil
	}
	const key = "premium"
	var errs []error
	av, ul, fia := b.AccountValue, b.UniversalLife, b.FixedIndexedAnnuity
	// The deferred annuity block (account_value or fixed_indexed_annuity),
	// and its contract terms; none for other products.
	annuity, terms := "", (*ContractTerms)(nil)
	switch {
	case av != nil:
		annuity, terms = "account_value", &av.ContractTerms
	case fia != nil:
		annuity, terms = fiaKey, &fia.ContractTerms
	}
	if p.Type == FixedPct {
		switch {
		case p.PctOf == PctOfFace && terms != nil:
			errs = append(errs, fmt.Errorf("%s.pct_of face: an FDA has no face; use account_value", key))
		case p.PctOf == PctOfAccountValue && b.ISWL != nil:
			errs = append(errs, fmt.Errorf("%s.pct_of account_value: interest-sensitive whole life is a fixed-premium contract, so its premium cannot be a share of its policy fund (%s); use face", key, iswlKey))
		case p.PctOf == PctOfAccountValue && terms == nil && ul == nil && b.IndexedUniversalLife == nil:
			errs = append(errs, fmt.Errorf("%s.pct_of account_value needs an account value (an account_value, fixed_indexed_annuity, universal_life or %s block); use face", key, iulKey))
		}
	}
	iul := b.IndexedUniversalLife
	switch {
	case b.ISWL != nil:
		if anyRate(p.FrontEndLoad) {
			errs = append(errs, fmt.Errorf("%s.front_end_load_by_policy_year: interest-sensitive whole life takes its premium load from %s.premium_load_by_policy_year; leave it []", key, iswlKey))
		}
		if anyRate(p.Bonus) {
			errs = append(errs, fmt.Errorf("%s.bonus_by_policy_year: interest-sensitive whole life takes no premium bonus; leave it []", key))
		}
	case terms == nil && ul == nil && iul == nil && p.HasCharges():
		errs = append(errs, fmt.Errorf("%s.front_end_load_by_policy_year and %s.bonus_by_policy_year apply to account value contracts (FDA, FIA, UL and IUL) only; leave them []", key, key))
	}
	if ul != nil && anyRate(p.FrontEndLoad) {
		errs = append(errs, fmt.Errorf("%s.front_end_load_by_policy_year: universal life takes its premium load from universal_life.charges.premium_load_by_policy_year; leave it []", key))
	}
	if iul != nil && anyRate(p.FrontEndLoad) {
		errs = append(errs, fmt.Errorf("%s.front_end_load_by_policy_year: indexed universal life takes its premium load from %s.charges.premium_load_by_policy_year; leave it []", key, iulKey))
	}
	if b.PostLevelTerm != nil && p.Modified() {
		errs = append(errs, fmt.Errorf("%s.scale_by_policy_year: post-level term premiums (ART) are already a pattern of their own; leave the scale out of a line with post_level_term", key))
	}
	if terms == nil && slices.Contains(p.Mode.Values(), "single") {
		errs = append(errs, yamlx.Worded(key+".mode single applies to a deferred annuity (FDA, FIA) only; a single premium policy here is premium_mode single on its record, or use annual, semiannual, quarterly or monthly",
			&yamlx.ValueError{Key: key + ".mode", Value: "single", Rule: "applies to a deferred annuity only"}))
	}
	if terms != nil && terms.PremiumType != FlexiblePremium && (p.Type == FixedPct || p.Modified()) {
		errs = append(errs, fmt.Errorf("%s: a single premium annuity takes only front_end_load_by_policy_year and bonus_by_policy_year from the premium block (its premium is the record's, at issue); leave out type fixed_pct and scale_by_policy_year, or set %s.premium_type: flexible", key, annuity))
	}
	return errors.Join(errs...)
}

// noPremiumRates is a rate table left blank: a premium of 0 at every issue
// age (0 to 120) and policy year.
func noPremiumRates() *PremiumRateTable {
	g := &stdGrid{ax: [2]stdAxis{{kind: IndexIssueAge, n: 121, rule: outsideStop}, {kind: IndexPolicyYear}}, cells: make([]float64, 121)}
	return &PremiumRateTable{name: "premium rate table (blank: 0)", grid: g}
}
