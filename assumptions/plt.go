package assumptions

import (
	"errors"
	"fmt"
	"math"
	"slices"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// PostLevelTerm holds the post_level_term block: the assumptions for term
// policies that renew past the end of their level premium period on
// annually renewable term (ART) premiums. The block keeps every key, but
// each policy's resolved pieces go where they are used: the ART scale to
// PolicyPLT (for the premium module), the shock lapse at a premium jump to
// the lapse module (PolicyBasis.Lapse.Shock, a ShockLapse), and the
// deterioration effectiveness to PolicyPLT.
type PostLevelTerm struct {
	// ARTPer1000 is the annual ART premium per 1,000 of face by attained age.
	ARTPer1000 Varying[ARTScale]
	// ShockLapsePerJumpRatio and ShockLapseMax set the shock lapse at the
	// premium jump: min(ShockLapseMax, ShockLapsePerJumpRatio × (jump ratio
	// − 1)), at a jump ratio above 1 (a premium increase) only.
	ShockLapsePerJumpRatio Varying[float64]
	ShockLapseMax          Varying[float64]
	// DeteriorationEffectiveness is the share of shock lapsers who are select
	// (healthy) lives; the rest die at the persisters' base rates. 0 turns
	// mortality deterioration off. See DeterioratedQ.
	DeteriorationEffectiveness Varying[float64]
	// JumpLapse says which premium jumps cause a shock lapse.
	JumpLapse JumpLapseMode

	// ARTPolicyFee is a policy fee added to each year's ART premium:
	// ART(x) × face / 1,000 + fee. Unset is 0.
	ARTPolicyFee Varying[float64]
	// LevelPolicyFee is the policy fee inside the level premium, which the
	// study jump ratio (JumpBasis PerThousandExFee) takes out. Unset is
	// ARTPolicyFee.
	LevelPolicyFee Varying[float64]
	// ARTModalFactors turn the annual ART premium into each modal payment
	// and, under PerThousandExFee, the modal level premium into an annual
	// one. Unset (or a mode left out) is the even split, 1 ÷ payments a year.
	ARTModalFactors Varying[ModalFactors]
	// JumpBasis is how the premium jump ratio is defined; "" is GrossAnnual.
	JumpBasis JumpRatioBasis

	// ShockLapseByJumpRatio, when set, replaces ShockLapsePerJumpRatio and
	// ShockLapseMax: the shock lapse read from a table by jump ratio, linear
	// between its points and flat above them, from an implicit point at
	// ratio 1 with no shock (JumpTable.FromOne).
	ShockLapseByJumpRatio Varying[JumpTable]
	// ShockBasis says whether the shock lapse rates are the excess over the
	// year's base lapse or the policy year's total lapse; "" is ShockExcess.
	// ShockTotalYear goes with ShockLapseByJumpRatio only (a load error with
	// the linear form).
	ShockBasis ShockLapseBasis

	// Method is the mortality deterioration method; "" is StaticDeterioration.
	Method DeteriorationMethod
	// FlatMultiple is the flat_multiple method's multiple of the persisters'
	// base q by post-level year (the last repeats; a 1 ends it).
	FlatMultiple Varying[[]float64]
	// ExcessLapseReference is the cohort method's reference base lapse by
	// post-level year (the last repeats): each post-level year's lapse above
	// it adds reverters of its own. Unset adds none.
	ExcessLapseReference Varying[[]float64]

	// GuaranteedARTPer1000 and GuaranteedARTPolicyFee are the contract's
	// guaranteed post-level premium scale (the most it may charge), the same
	// shapes as ARTPer1000 and ARTPolicyFee: contract terms read only by the
	// statutory reserve (us_stat, Model 830); the projection charges the
	// current scale. HasGuaranteed is set when the block gives the scale.
	GuaranteedARTPer1000   Varying[ARTScale]
	GuaranteedARTPolicyFee Varying[float64]
	HasGuaranteed          bool
}

// JumpRatioBasis is how the premium jump ratio at the end of the level
// term is defined.
type JumpRatioBasis string

const (
	// GrossAnnual: the first ART annual premium ÷ the level annual premium,
	// both as paid: annualized after the modal factors and with the policy
	// fees (ART payment × payments a year; modal premium × payments a year).
	GrossAnnual JumpRatioBasis = "gross_annual"
	// PerThousandExFee is the SOA post-level term studies' definition, per
	// 1,000 of face excluding the policy fee, on the annual mode:
	// ART(x) ÷ ((level annual premium − level fee) × 1,000 / face), the level
	// annual premium being the modal premium ÷ the mode's factor.
	PerThousandExFee JumpRatioBasis = "per_1000_excluding_fee"
)

// ShockLapseBasis says what a shock lapse rate is.
type ShockLapseBasis string

const (
	// ShockExcess: the shock lapse is in addition to the year's base lapse.
	ShockExcess ShockLapseBasis = "excess"
	// ShockTotalYear: the rate is the policy year's total lapse, as the
	// studies report it; the shock applied on top of the base lapse w is
	// max(0, 1 − (1 − total) / (1 − w)).
	ShockTotalYear ShockLapseBasis = "total_year"
)

// DeteriorationMethod is how the persisters' mortality deteriorates after
// the shock lapse.
type DeteriorationMethod string

const (
	// StaticDeterioration: Dukes-MacDonald with the ratio fixed at the jump
	// (DeterioratedQ).
	StaticDeterioration DeteriorationMethod = "static"
	// CohortDeterioration: Dukes-MacDonald with deaths conserved each
	// post-level year, the reverters, non-select lapsers and persisters
	// tracked from the jump.
	CohortDeterioration DeteriorationMethod = "cohort"
	// FlatMultipleDeterioration: the persisters' q × a multiple by post-level
	// year.
	FlatMultipleDeterioration DeteriorationMethod = "flat_multiple"
)

// ModalFactors are the shares of an annual premium paid at each premium
// date, by mode. A zero factor is the even split, 1 ÷ payments a year.
type ModalFactors struct {
	Annual, Semiannual, Quarterly, Monthly float64
}

// Factor is the factor for a mode paying the given number of premiums a
// year, and whether it was given (false: the even split applies).
func (m ModalFactors) Factor(paymentsPerYear int) (float64, bool) {
	var f float64
	switch paymentsPerYear {
	case 1:
		f = m.Annual
	case 2:
		f = m.Semiannual
	case 4:
		f = m.Quarterly
	case 12:
		f = m.Monthly
	}
	return f, f > 0
}

// JumpTable is a shock lapse table by premium jump ratio: points in
// increasing jump ratio, linear between them and flat outside them (At).
// The shock lapse reads it from ratio 1 (FromOne): a table whose first
// point is above 1 has an implicit point at 1 with no shock.
type JumpTable []JumpPoint

// JumpPoint is one point of a JumpTable.
type JumpPoint struct{ Ratio, Rate float64 }

// At is the table's rate at a jump ratio (+Inf takes the last point's).
func (t JumpTable) At(ratio float64) float64 {
	n := len(t)
	switch {
	case n == 0:
		return 0
	case n == 1: // one point: its rate, whatever the ratio (a NaN ratio would pass every comparison below)
		return t[0].Rate
	case ratio <= t[0].Ratio:
		return t[0].Rate
	case ratio >= t[n-1].Ratio:
		return t[n-1].Rate
	}
	i := 1
	for t[i].Ratio < ratio {
		i++
	}
	a, b := t[i-1], t[i]
	return a.Rate + (b.Rate-a.Rate)*(ratio-a.Ratio)/(b.Ratio-a.Ratio)
}

// FromOne is the table's rate at a jump ratio above 1 with an implicit point
// at ratio 1 of rate atOne (0 for the excess over the base lapse, the base
// lapse for the year's total): between 1 and the first point, linear from
// atOne to the first point's rate, as between the table's own points. A
// table whose first point is at or below 1 is read as given (At).
func (t JumpTable) FromOne(ratio, atOne float64) float64 {
	if len(t) == 0 || t[0].Ratio <= 1 || ratio >= t[0].Ratio {
		return t.At(ratio)
	}
	return atOne + (t[0].Rate-atOne)*(ratio-1)/(t[0].Ratio-1)
}

// ARTScale is a vector of annual ART premium rates per 1,000 of face, by
// consecutive attained age from StartAge.
type ARTScale struct {
	StartAge   int
	Rates      []float64
	policyYear bool // a generic table resolved at policy anniversaries
}

// Rate returns the ART rate at an attained age; ok is false outside the scale.
func (a ARTScale) Rate(attainedAge int) (rate float64, ok bool) {
	i := attainedAge - a.StartAge
	if i < 0 || i >= len(a.Rates) {
		return 0, false
	}
	return a.Rates[i], true
}

// EndAge is the last attained age the scale covers.
func (a ARTScale) EndAge() int { return a.StartAge + len(a.Rates) - 1 }

// PolicyPLT is the post-level-term basis resolved for one policy, apart
// from the shock lapse, which resolves into the lapse module
// (PolicyBasis.Lapse.Shock).
type PolicyPLT struct {
	ART                        ARTScale
	DeteriorationEffectiveness float64
	ARTFee, LevelFee           float64 // annual policy fees (LevelFee: the study jump ratio's)
	ModalFactors               ModalFactors
	JumpBasis                  JumpRatioBasis
	Method                     DeteriorationMethod
	FlatMultiple               RepeatingVector
	ExcessLapseReference       RepeatingVector
	// GuaranteedART and GuaranteedFee are the guaranteed post-level scale
	// (HasGuaranteed set when the block gives it).
	GuaranteedART ARTScale
	GuaranteedFee float64
	HasGuaranteed bool
}

// DeterioratedQ is the persisters' annual mortality rate after a shock lapse,
// by conservation of deaths. Had nobody shock-lapsed, the whole group would
// die at qBase. A share s lapsed; of those, a share e (effectiveness) are
// healthy lives who could requalify and die at qSelect, newly select rates
// from the age at the jump, and the rest die at qBase. Keeping the group's
// total deaths unchanged gives the persisters
//
//	q = qBase + s·e·(qBase − qSelect) / (1 − s),
//
// capped at 1. The extra mortality wears off as qSelect grades into the
// ultimate rates. qSelect above qBase adds nothing.
func DeterioratedQ(qBase, qSelect, shock, effectiveness float64) float64 {
	if shock <= 0 || effectiveness <= 0 {
		return qBase
	}
	if shock >= 1 {
		return 1
	}
	return math.Min(1, qBase+shock*effectiveness*math.Max(0, qBase-qSelect)/(1-shock))
}

// artFile mirrors one ART scale in YAML.
type artFile struct {
	StartAge   *int      `yaml:"start_age" blank:"0" blankclass:"feature"`
	Rates      []float64 `yaml:"rates" blank:"0" blankclass:"rate"`
	policyYear bool
}

// FromList is an ART or shadow COI table in the generic list form.
func (artFile) FromList(rates []float64) (artFile, error) {
	return artFile{Rates: rates, policyYear: true}, nil
}

func (f artFile) build() (ARTScale, error) {
	switch {
	case f.StartAge != nil && *f.StartAge < 0:
		return ARTScale{}, yamlx.NonNegativeInt("start_age", *f.StartAge)
	case len(f.Rates) == 0: // blank: a premium of 0 at every age
		return ARTScale{Rates: make([]float64, 121)}, nil
	}
	start := yamlx.DeclaredValue(f, "StartAge", f.StartAge) // blank: age 0
	for i, r := range f.Rates {
		if err := yamlx.NonNegative(fmt.Sprintf("rates[%d] (age %d)", i, start+i), r); err != nil {
			return ARTScale{}, err
		}
	}
	return ARTScale{StartAge: start, Rates: f.Rates, policyYear: f.policyYear}, nil
}

// pltFile mirrors the post_level_term block in YAML.
type pltFile struct {
	ARTPer1000                 *Varying[artFile] `yaml:"art_premium_per_1000"`
	ShockLapsePerJumpRatio     *Varying[float64] `yaml:"shock_lapse_per_jump_ratio" blank:"0" blankclass:"additive" blankbeside:"!shock_lapse_by_jump_ratio"`
	ShockLapseMax              *Varying[float64] `yaml:"shock_lapse_max" blank:"0" blankclass:"additive" blankbeside:"!shock_lapse_by_jump_ratio"`
	DeteriorationEffectiveness *Varying[float64] `yaml:"deterioration_effectiveness" blank:"0" blankclass:"feature"`
	JumpLapse                  *string           `yaml:"jump_ratio_lapse"` // optional; default first_jump
	// Optional, each defaulting to the behavior without it.
	ARTPolicyFee          *Varying[float64]          `yaml:"art_policy_fee_annual" operator:"base" blank:"0" blankclass:"additive"`
	LevelPolicyFee        *Varying[float64]          `yaml:"level_policy_fee_annual" operator:"base" blank:"the ART policy fee" blankclass:"additive"`
	ARTModalFactors       *Varying[modalFactorsFile] `yaml:"art_modal_factors"`
	JumpBasis             *string                    `yaml:"jump_ratio_basis"`
	ShockLapseByJumpRatio *Varying[[][]float64]      `yaml:"shock_lapse_by_jump_ratio" blank:"0" blankclass:"additive"`
	ShockBasis            *string                    `yaml:"shock_lapse_basis"`
	Method                *string                    `yaml:"deterioration_method"`
	FlatMultiple          *Varying[[]float64]        `yaml:"flat_multiple" indexes:"post_level_year" blank:"1" blankclass:"multiplicative"`
	ExcessLapseReference  *Varying[[]float64]        `yaml:"excess_lapse_reference" indexes:"post_level_year" blank:"0" blankclass:"feature"`
	// The guaranteed post-level scale (statutory reserve only; optional
	// here, required by a us_stat term line with plt_to_age records).
	GuaranteedARTPer1000   *Varying[artFile] `yaml:"guaranteed_art_premium_per_1000"`
	GuaranteedARTPolicyFee *Varying[float64] `yaml:"guaranteed_art_policy_fee_annual" operator:"base" blank:"0" blankclass:"additive"`
}

// modalFactorsFile mirrors art_modal_factors in YAML.
type modalFactorsFile struct {
	Annual     *float64 `yaml:"annual" blank:"1" blankclass:"split"`
	Semiannual *float64 `yaml:"semiannual" blank:"0.5" blankclass:"split"`
	Quarterly  *float64 `yaml:"quarterly" blank:"0.25" blankclass:"split"`
	Monthly    *float64 `yaml:"monthly" blank:"one twelfth" blankclass:"split"`
}

func (f modalFactorsFile) build() (ModalFactors, error) {
	var m ModalFactors
	var errs []error
	for _, p := range []struct {
		src  *float64
		dst  *float64
		name string
	}{{f.Annual, &m.Annual, "annual"}, {f.Semiannual, &m.Semiannual, "semiannual"}, {f.Quarterly, &m.Quarterly, "quarterly"}, {f.Monthly, &m.Monthly, "monthly"}} {
		if p.src == nil {
			continue
		}
		errs = append(errs, yamlx.Positive(p.name, *p.src))
		*p.dst = *p.src
	}
	return m, errors.Join(errs...)
}

// buildJumpTable checks a shock lapse table: [jump ratio, rate] pairs with
// the ratios positive and increasing and the rates in [0, 1).
func buildJumpTable(rows [][]float64) (JumpTable, error) {
	if len(rows) == 0 {
		return nil, errors.New("needs at least one [jump ratio, shock lapse] point")
	}
	t := make(JumpTable, len(rows))
	for i, r := range rows {
		if len(r) != 2 {
			return nil, fmt.Errorf("point %d has %d numbers, want [jump ratio, shock lapse]", i+1, len(r))
		}
		t[i] = JumpPoint{Ratio: r[0], Rate: r[1]}
		if err := yamlx.Positive(fmt.Sprintf("point %d: jump ratio", i+1), r[0]); err != nil {
			return nil, err
		}
		switch {
		case i > 0 && !(r[0] > rows[i-1][0]):
			return nil, yamlx.Worded(fmt.Sprintf("point %d: jump ratio %v must be above the one before (%v)", i+1, r[0], rows[i-1][0]),
				&yamlx.ValueError{Key: "jump ratio", Value: r[0], Rule: "must be above the one before"})
		case !(r[1] >= 0 && r[1] < 1):
			return nil, yamlx.Worded(fmt.Sprintf("point %d: shock lapse %v is outside [0, 1) (some policies must persist)", i+1, r[1]),
				&yamlx.ValueError{Key: "shock lapse", Value: r[1], Rule: "is outside [0, 1)"})
		}
	}
	return t, nil
}

// checkMultiples checks a flat_multiple vector, at key: positive multiples.
func checkMultiples(key string, v []float64) error {
	if len(v) == 0 {
		return fmt.Errorf("%s: needs at least one multiple", key)
	}
	return yamlx.Positives(key, v)
}

// checkRates checks a vector of rates in [0, 1), at key.
func checkRates(key string, v []float64) error {
	for i, x := range v {
		if !(x >= 0 && x < 1) {
			return &yamlx.ValueError{Key: fmt.Sprintf("%s[%d]", key, i), Value: x, Rule: "is outside [0, 1)"}
		}
	}
	return nil
}

// build checks the block and resolves the ART scales.
func (f *pltFile) build() (*PostLevelTerm, error) {
	const prefix = "post_level_term."
	b := &block{key: "post_level_term"}
	p := &PostLevelTerm{
		DeteriorationEffectiveness: orNone(b, f.DeteriorationEffectiveness, "deterioration_effectiveness", 0),
		JumpLapse:                  FirstJump,
		JumpBasis:                  GrossAnnual,
		ShockBasis:                 ShockExcess,
		Method:                     StaticDeterioration,
	}
	if f.ShockLapseByJumpRatio != nil {
		if f.ShockLapsePerJumpRatio != nil || f.ShockLapseMax != nil {
			b.addf("shock_lapse_by_jump_ratio cannot go with shock_lapse_per_jump_ratio or shock_lapse_max: give one or the other")
		}
		t, err := mapGiven(given(b, f.ShockLapseByJumpRatio, "shock_lapse_by_jump_ratio"), buildJumpTable)
		if err != nil {
			b.addf("shock_lapse_by_jump_ratio: %w", err)
		}
		p.ShockLapseByJumpRatio = t
	} else {
		p.ShockLapsePerJumpRatio = orNone(b, f.ShockLapsePerJumpRatio, "shock_lapse_per_jump_ratio", 0)
		p.ShockLapseMax = orNone(b, f.ShockLapseMax, "shock_lapse_max", 0)
	}
	for _, x := range []struct {
		src, dst *Varying[float64]
		name     string
	}{{f.ARTPolicyFee, &p.ARTPolicyFee, "art_policy_fee_annual"}, {f.LevelPolicyFee, &p.LevelPolicyFee, "level_policy_fee_annual"}} {
		if x.src != nil {
			*x.dst = given(b, x.src, x.name)
			b.add(NonNegative(x.dst, b.at(x.name))...)
		}
	}
	if f.ARTModalFactors != nil {
		m, err := mapVarying(given(b, f.ARTModalFactors, "art_modal_factors"), func(x modalFactorsFile) (ModalFactors, error) { return x.build() })
		if err != nil {
			b.addf("art_modal_factors: %w", err)
		}
		p.ARTModalFactors = m
	}
	for _, x := range []struct {
		src, dst *Varying[[]float64]
		name     string
		check    func(string, []float64) error
	}{{f.FlatMultiple, &p.FlatMultiple, "flat_multiple", checkMultiples}, {f.ExcessLapseReference, &p.ExcessLapseReference, "excess_lapse_reference", checkRates}} {
		if x.src == nil {
			continue
		}
		*x.dst = given(b, x.src, x.name)
		b.add(Check(x.dst, b.at(x.name), x.check)...)
	}
	p.JumpBasis = choice(b, f.JumpBasis, "jump_ratio_basis", p.JumpBasis, GrossAnnual, PerThousandExFee)
	p.ShockBasis = choice(b, f.ShockBasis, "shock_lapse_basis", p.ShockBasis, ShockExcess, ShockTotalYear)
	p.Method = choice(b, f.Method, "deterioration_method", p.Method, StaticDeterioration, CohortDeterioration, FlatMultipleDeterioration)
	if p.ShockBasis == ShockTotalYear && (f.ShockLapseByJumpRatio == nil || f.ShockLapseByJumpRatio.HasNoValue()) {
		b.addf("shock_lapse_basis: total_year goes with shock_lapse_by_jump_ratio only: the linear shock (shock_lapse_per_jump_ratio, shock_lapse_max) is an excess over the base lapse; give the total year's lapse as a table, or leave shock_lapse_basis out")
	}
	switch {
	case p.Method == FlatMultipleDeterioration && (f.FlatMultiple == nil || f.FlatMultiple.leftOut()):
		b.addf("deterioration_method flat_multiple needs %s", b.at("flat_multiple"))
	case p.Method != FlatMultipleDeterioration && f.FlatMultiple != nil:
		b.addf("flat_multiple goes with deterioration_method: flat_multiple only")
	}
	if p.Method != CohortDeterioration && f.ExcessLapseReference != nil {
		b.addf("excess_lapse_reference goes with deterioration_method: cohort only")
	}
	if f.JumpLapse != nil {
		m, err := parseJumpLapseMode(b.at("jump_ratio_lapse"), *f.JumpLapse)
		b.add(err)
		p.JumpLapse = m
	}
	if f.ARTPer1000 == nil { // blank: an ART premium of 0 at every age
		p.ARTPer1000 = Flat(ARTScale{Rates: make([]float64, 121)}).Named(b.at("art_premium_per_1000"))
	} else {
		art, err := mapVarying(given(b, f.ARTPer1000, "art_premium_per_1000"), func(a artFile) (ARTScale, error) { return a.build() })
		if err != nil {
			b.addf("art_premium_per_1000: %w", err)
		}
		p.ARTPer1000 = art
	}
	if f.GuaranteedARTPer1000 != nil {
		g, err := mapVarying(given(b, f.GuaranteedARTPer1000, "guaranteed_art_premium_per_1000"), func(a artFile) (ARTScale, error) { return a.build() })
		if err != nil {
			b.addf("guaranteed_art_premium_per_1000: %w", err)
		}
		p.GuaranteedARTPer1000, p.HasGuaranteed = g, true
	}
	if f.GuaranteedARTPolicyFee != nil {
		if f.GuaranteedARTPer1000 == nil {
			b.addf("guaranteed_art_policy_fee_annual goes with guaranteed_art_premium_per_1000: give the guaranteed scale too")
		}
		p.GuaranteedARTPolicyFee = given(b, f.GuaranteedARTPolicyFee, "guaranteed_art_policy_fee_annual")
		b.add(NonNegative(&p.GuaranteedARTPolicyFee, b.at("guaranteed_art_policy_fee_annual"))...)
	}
	if len(b.errs) > 0 {
		return nil, errors.Join(b.errs...)
	}
	var errs []error
	if p.ShockLapseByJumpRatio.IsSet() {
		errs = append(errs, InRange(&p.DeteriorationEffectiveness, prefix+"deterioration_effectiveness", 0, 1)...)
		return p, errors.Join(errs...)
	}
	errs = append(errs, NonNegative(&p.ShockLapsePerJumpRatio, prefix+"shock_lapse_per_jump_ratio")...)
	errs = append(errs, p.ShockLapseMax.Validate(func(x float64) error {
		if x < 0 || x >= 1 || math.IsNaN(x) {
			return &yamlx.ValueError{Key: prefix + "shock_lapse_max", Value: x, Rule: "is outside [0, 1) (some policies must persist)"}
		}
		return nil
	})...)
	errs = append(errs, InRange(&p.DeteriorationEffectiveness, prefix+"deterioration_effectiveness", 0, 1)...)
	return p, errors.Join(errs...)
}

// ErrDeteriorationNeedsSelect is mortality deterioration on a mortality
// table with no select period.
var ErrDeteriorationNeedsSelect = errors.New("post_level_term.deterioration_effectiveness: deterioration needs select rates: the select rate at the jump age equals the ultimate rate (the mortality table has no select period); set it to 0 or use a select and ultimate table")

// checkSelect checks the block against the basis' mortality tables: an
// effectiveness above 0 (the static and cohort methods, which compare with
// newly select rates) on mortality whose tables all lack a select period is
// an error. Mixed tables are checked per policy (the projection's
// newPLTPolicy).
func (p *PostLevelTerm) checkSelect(tables Varying[*SelectUltimateTable]) error {
	if p == nil || p.Method == FlatMultipleDeterioration {
		return nil
	}
	ts := tables.Values()
	if len(ts) == 0 || slices.ContainsFunc(ts, func(t *SelectUltimateTable) bool { return t == nil || t.SelectPeriod > 0 }) {
		return nil
	}
	if slices.ContainsFunc(p.DeteriorationEffectiveness.Values(), func(e float64) bool { return e > 0 }) {
		return ErrDeteriorationNeedsSelect
	}
	return nil
}

// For resolves the post-level-term basis for one policy: the ART scale and
// deterioration effectiveness, and the shock lapse for the lapse module.
func (p *PostLevelTerm) For(pol Policy) (PolicyPLT, *ShockLapse, error) {
	out := PolicyPLT{JumpBasis: p.JumpBasis, Method: p.Method}
	shock := &ShockLapse{Mode: p.JumpLapse, Basis: p.ShockBasis}
	var errs [12]error
	out.ART, errs[0] = p.ARTPer1000.For(pol)
	if out.ART.policyYear {
		out.ART.StartAge = pol.IssueAge
	}
	shock.PerJumpRatio, errs[1] = p.ShockLapsePerJumpRatio.For(pol)
	shock.Max, errs[2] = p.ShockLapseMax.For(pol)
	out.DeteriorationEffectiveness, errs[3] = p.DeteriorationEffectiveness.For(pol)
	shock.Table, errs[4] = p.ShockLapseByJumpRatio.For(pol)
	out.ARTFee, errs[5] = p.ARTPolicyFee.For(pol)
	out.LevelFee = out.ARTFee
	if p.LevelPolicyFee.IsSet() && !p.LevelPolicyFee.asLeftOut(pol) { // a rule with no value, or no table row: the ART fee
		out.LevelFee, errs[6] = p.LevelPolicyFee.For(pol)
	}
	out.ModalFactors, errs[7] = p.ARTModalFactors.For(pol)
	out.FlatMultiple, errs[8] = p.FlatMultiple.ForFrom(pol, pol.LevelMonths) // lists by post-level year
	out.ExcessLapseReference, errs[9] = p.ExcessLapseReference.ForFrom(pol, pol.LevelMonths)
	if p.HasGuaranteed && !p.GuaranteedARTPer1000.noValueFor(pol) { // a rule with no value: no guaranteed scale
		out.HasGuaranteed = true
		out.GuaranteedART, errs[10] = p.GuaranteedARTPer1000.For(pol)
		if out.GuaranteedART.policyYear {
			out.GuaranteedART.StartAge = pol.IssueAge
		}
		out.GuaranteedFee, errs[11] = p.GuaranteedARTPolicyFee.For(pol)
	}
	return out, shock, errors.Join(errs[:]...)
}
