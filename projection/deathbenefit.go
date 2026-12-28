package projection

// Death benefits: the face, how it changes, and what is paid on death, for
// traditional life (term, whole life, preneed) and account value contracts.
//
// Face. ModelPoint.Face is the face per policy at the projection start.
// ModelPoint.FaceAt gives it at any policy month from a multiple of the face
// at issue, FacePattern.Multiple:
//
//	face(m) = Face × multiple(m) / multiple(duration at the projection start)
//
// With no FacePattern (and no death_benefit block in the liability basis) the
// face grows monthly, compound, at the model point's FaceGrowth:
// multiple(m) = (1 + g)^(m/12). A FacePattern can make growth simple, step it
// at policy anniversaries, stop it after a policy year, cap it, or replace it
// with a face schedule by policy year (decreasing term, scheduled increases).
// The projection, the cash values (PctOfFace) and the nonforfeiture basis
// all read the face from FaceAt.
//
// Traditional life. The death benefit per policy is DeathBenefit: the face,
// times a grade factor in the graded period, or the return of premium amount
// in the ROP period (the greater of the two when both apply).
//
// Account value contracts. The death benefit option sets how the death
// benefit relates to the account value (AV) at τ:
//
//	level (Type A):              max(face,             corridor × AV)
//	increasing (Type B):         max(face + AV,        corridor × AV)
//	return of premium (Type C):  max(face + premiums,  corridor × AV)
//
// where premiums are those paid less partial withdrawals, and corridor is
// DeathBenefitBasis.Corridor at the attained age (1 with none, so the death
// benefit is at least the AV; GPTCorridor gives the IRC §7702(d) factors).
// A guaranteed minimum death benefit (GMDB) raises it to at least the GMDB
// benefit base. Partial withdrawals reduce the face dollar for dollar under
// the level option when WithdrawalsReduceFace is set.
//
// The net amount at risk (NAR) COI is charged on is the option's death
// benefit, with the corridor, discounted for a month at NARDiscountRate,
// less the AV, and never below 0. The AV it is taken on is the one at the
// start of the month, or, with AccountValueBasis.NAROn (a UL's nar_on), the
// value at τ after the month's net premium, or that value less the month's
// other charges and withdrawal, before COI (see Charges in accountvalue.go).
// It leaves out the GMDB, which is paid for by a rider fee. A shadow
// account's NAR is the same with its own value as the AV, and no corridor.
//
// Not modeled: death benefit option changes, face decreases requested by the
// policyholder, and the CVAT corridor (net single premiums). The death
// benefit is gross of policy loans: loans.go settles the balance beside it.

import (
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// FacePattern is how a policy's face changes from issue. The zero value grows
// it monthly, compound, at the model point's FaceGrowth.
type FacePattern struct {
	// Simple grows the face by FaceGrowth × the face at issue each year, not
	// compound. A negative rate is floored at a face of 0.
	Simple bool
	// Annual steps the face at policy anniversaries, not monthly.
	Annual bool
	// ToPolicyYear stops growth after that policy year; 0 means never.
	ToPolicyYear int
	// MaxMultiple caps the face at that multiple of the face at issue; 0
	// means no cap.
	MaxMultiple float64
	// ByPolicyYear, when set, is the face as a multiple of the face at issue
	// by policy year (the last repeats), in place of growth: FaceGrowth must
	// be 0. Use it for decreasing term or scheduled increases.
	ByPolicyYear assumptions.RepeatingVector
}

// Validate checks the pattern.
func (p FacePattern) Validate() error {
	errs := []error{yamlx.NonNegativeInt("growth to policy year", p.ToPolicyYear)} // nil entries are fine: errors.Join drops them
	if p.MaxMultiple != 0 {
		errs = append(errs, yamlx.Hint(yamlx.AtLeast("maximum face multiple", p.MaxMultiple, 1), "or 0 for none"))
	}
	for i, x := range p.ByPolicyYear {
		errs = append(errs, yamlx.NonNegative(fmt.Sprintf("face multiple in policy year %d", i+1), x))
	}
	if len(p.ByPolicyYear) > 0 && (p.Simple || p.Annual || p.ToPolicyYear != 0 || p.MaxMultiple != 0) {
		errs = append(errs, errors.New("a face schedule by policy year takes no growth settings"))
	}
	return errors.Join(errs...)
}

// Multiple is the face at a policy month (0 = issue) as a multiple of the
// face at issue, for an annual growth rate g.
func (p *FacePattern) Multiple(g float64, policyMonth int) float64 {
	if p == nil {
		return math.Pow(1+g, float64(policyMonth)/12)
	}
	if len(p.ByPolicyYear) > 0 {
		return p.ByPolicyYear.At(policyMonth/12 + 1)
	}
	m := policyMonth
	if p.ToPolicyYear > 0 {
		m = min(m, 12*p.ToPolicyYear)
	}
	years := float64(m) / 12
	if p.Annual {
		years = float64(m / 12)
	}
	mult := math.Pow(1+g, years)
	if p.Simple {
		mult = math.Max(1+g*years, 0)
	}
	if p.MaxMultiple > 0 {
		mult = math.Min(mult, p.MaxMultiple)
	}
	return mult
}

// faceMonth is the policy month the record's Face is in force in: the last
// policy month that began on or before the valuation date (PaidMonths − 1),
// as the in-force record is as at the valuation date. A face step on the
// projection start is projected. A new issue and an undated record at
// duration 0 (PaidMonths 0 or below) give the face of DurationMonths, their
// issue month.
func (mp *ModelPoint) faceMonth() int {
	if mp.PaidMonths <= 0 {
		return mp.DurationMonths
	}
	return mp.PaidMonths - 1
}

// FaceAt is the face per policy at a policy month (0 = issue): Face in the
// policy month in force at the valuation date (faceMonth), moved along the
// face pattern.
func (mp *ModelPoint) FaceAt(policyMonth int) float64 {
	at := mp.faceMonth()
	if policyMonth == at {
		return mp.Face
	}
	now := mp.Traditional.FacePattern.Multiple(mp.FaceGrowth, at)
	if now <= 0 {
		return 0
	}
	return mp.Face * mp.Traditional.FacePattern.Multiple(mp.FaceGrowth, policyMonth) / now
}

// Faces fills dst[i] with FaceAt(from + i). Monthly compound growth, the
// default, multiplies month by month rather than taking a power each month.
func (mp *ModelPoint) Faces(from int, dst []float64) {
	p := mp.Traditional.FacePattern
	if p != nil && (len(p.ByPolicyYear) > 0 || p.Simple || p.Annual) {
		for i := range dst {
			dst[i] = mp.FaceAt(from + i)
		}
		return
	}
	stop, cap := math.MaxInt, math.Inf(1)
	if p != nil && p.ToPolicyYear > 0 {
		stop = 12 * p.ToPolicyYear
	}
	raw := mp.FaceAt(from) // before any cap
	if p != nil && p.MaxMultiple > 0 {
		cap = 0
		if now := p.Multiple(mp.FaceGrowth, mp.faceMonth()); now > 0 {
			issue := mp.Face / now
			raw = issue * math.Pow(1+mp.FaceGrowth, float64(min(from, stop))/12)
			cap = issue * p.MaxMultiple
		}
	}
	gm := math.Pow(1+mp.FaceGrowth, 1.0/12)
	if math.IsInf(cap, 1) && stop == math.MaxInt { // the default
		if d := mp.faceMonth(); from != d {
			raw = mp.Face / math.Pow(gm, float64(d-from))
		}
		for i := range dst {
			dst[i] = raw
			raw *= gm
		}
		return
	}
	for i := range dst {
		dst[i] = math.Min(raw, cap)
		if from+i < stop {
			raw *= gm
		}
	}
}

// FaceLevel reports whether the face never changes.
func (mp *ModelPoint) FaceLevel() bool {
	p := mp.Traditional.FacePattern
	if p == nil || len(p.ByPolicyYear) == 0 {
		return mp.FaceGrowth == 0 || p != nil && p.MaxMultiple == 1 && mp.FaceGrowth > 0
	}
	for _, x := range p.ByPolicyYear {
		if x != p.ByPolicyYear[0] {
			return false
		}
	}
	return true
}

// RetentionFace is the face per policy at the projection start a
// reinsurance excess of retention held proportional is a share of: the face,
// with an ISWL policy's increased sum assured.
func (mp *ModelPoint) RetentionFace() float64 { return mp.Face + mp.ISWL.IncreasedFace }

// FaceIncreases reports whether the face ever goes up.
func (mp *ModelPoint) FaceIncreases() bool {
	p := mp.Traditional.FacePattern
	if p == nil || len(p.ByPolicyYear) == 0 {
		return mp.FaceGrowth > 0 && !mp.FaceLevel()
	}
	for i := 1; i < len(p.ByPolicyYear); i++ {
		if p.ByPolicyYear[i] > p.ByPolicyYear[i-1] {
			return true
		}
	}
	return false
}

// validateFace checks the face pattern against the model point.
func (mp *ModelPoint) validateFace() error {
	p := mp.Traditional.FacePattern
	if p == nil {
		return nil
	}
	if err := p.Validate(); err != nil {
		return fmt.Errorf("%s: face pattern: %w", mp.ID, err)
	}
	switch {
	case len(p.ByPolicyYear) > 0 && mp.FaceGrowth != 0:
		return fieldErr(fmt.Errorf("%s: the face schedule by policy year replaces face growth, so face_growth must be 0", mp.ID), "face_growth")
	case mp.Face > 0 && p.Multiple(mp.FaceGrowth, mp.faceMonth()) <= 0:
		return fieldErr(fmt.Errorf("%s: the face pattern has a face of 0 at the valuation date, but the face is %v", mp.ID, mp.Face), "face")
	}
	return nil
}

// facePatternFromSpec builds the face pattern for a liability basis'
// death_benefit.
func facePatternFromSpec(s *assumptions.DeathBenefitSpec) (*FacePattern, error) {
	p := &FacePattern{Simple: s.Simple, Annual: s.Annual, ToPolicyYear: s.ToPolicyYear, MaxMultiple: s.MaxMultiple, ByPolicyYear: s.FaceByPolicyYear}
	return p, p.Validate()
}

// GradeFactor is the share of the face paid on death in the given policy
// year: graded_pcts[year-1] while graded applies, 1 afterwards. Tail rule:
// neither vector type's, 1 after the last value.
func (mp *ModelPoint) GradeFactor(policyYear int) float64 {
	if mp.Traditional.Graded && policyYear >= 1 && policyYear <= len(mp.Traditional.GradedPcts) {
		return mp.Traditional.GradedPcts[policyYear-1]
	}
	return 1
}

// DeathGrade is the share of the face paid on death in policy month dur
// (from 0): a limited death benefit's period's face_share, 1 after the last
// (limiteddeathbenefit.go), else GradeFactor. The grade_factor column, what
// a participating policy's attached bonus paid on death is graded by, and
// what the statutory reserve on that bonus reads.
func (mp *ModelPoint) DeathGrade(dur int) float64 {
	if l := mp.Traditional.Limit; l != nil {
		if p := l.Period(dur + 1); p != nil {
			return p.FaceShare
		}
		return 1
	}
	return mp.GradeFactor(dur/12 + 1)
}

// ROPPaidOn is when a traditional policy's return of premium is paid.
type ROPPaidOn string

const (
	// ROPOnDeath: the accumulated premiums are the death benefit in the ROP
	// years, in place of the face (a preneed policy's), and nothing is paid
	// at the end of cover.
	ROPOnDeath ROPPaidOn = "death"
	// ROPAtExpiry: an ordinary return-of-premium term. The face (graded, if
	// grading is set) is paid on death, and the policies in force at the end
	// of cover receive the accumulated premiums × rop_pct.
	ROPAtExpiry ROPPaidOn = "expiry"
)

// ROPApplies reports whether return of premium is the death benefit in the
// policy year: in the ROP years, when it is paid on death.
func (mp *ModelPoint) ROPApplies(policyYear int) bool {
	return mp.Traditional.ROP && mp.Traditional.ROPPaidOn != ROPAtExpiry && policyYear >= 1 && policyYear <= mp.Traditional.ROPYears
}

// ROPAtExpiry reports whether the policy returns its premiums to the
// policies in force at the end of cover (ROPPaidOn resolved: see
// resolveROP).
func (mp *ModelPoint) ROPAtExpiry() bool {
	return mp.Traditional.ROP && mp.Traditional.ROPPaidOn == ROPAtExpiry
}

// ROPExpiryAmount is the return of premium per policy paid at the end of
// cover from acc, the premiums paid accumulated to the end of the last
// month: acc × rop_pct (blank = 1).
func (mp *ModelPoint) ROPExpiryAmount(acc float64) float64 {
	if p := mp.Traditional.ROPPct; p != 0 {
		return acc * p
	}
	return acc
}

// resolveROP sets a return of premium's ROPPaidOn, when the record leaves
// it blank, to the product's default (productROPPaidOn), and checks the
// expiry form: it needs cover that ends (no endowment or maturity age to
// pay at the same time), over the ROP years; rop_pct goes with it only.
func (mp *ModelPoint) resolveROP(product string) error {
	t := &mp.Traditional
	if !t.ROP {
		if t.ROPPaidOn != "" || t.ROPPct != 0 {
			return fieldErr(fmt.Errorf("%s: rop is off, so rop_paid_on and rop_pct must be blank", mp.ID), "rop", "rop_paid_on", "rop_pct")
		}
		return nil
	}
	if t.ROPPaidOn == "" {
		t.ROPPaidOn = productROPPaidOn(product)
	}
	if t.ROPPaidOn != ROPAtExpiry {
		if t.ROPPct != 0 {
			return fieldErr(fmt.Errorf("%s: rop_pct is the share returned at expiry, so it goes with rop_paid_on expiry only", mp.ID), "rop_pct", "rop_paid_on")
		}
		return nil
	}
	cover := mp.CoverageMonths()
	switch {
	case productTakesEndowment(product):
		return fieldErr(fmt.Errorf("%s: an endowment pays its maturity benefit at the end of the term, so its return of premium is paid on death (rop_paid_on death)", mp.ID), "rop_paid_on")
	case cover < 0:
		return fieldErr(fmt.Errorf("%s: a return of premium paid at expiry needs cover that ends (coverage_years or coverage_to_age), or rop_paid_on death", mp.ID), "rop_paid_on", "coverage_years", "coverage_to_age")
	case t.ROPYears*12 != cover:
		return fieldErr(fmt.Errorf("%s: a return of premium paid at expiry is paid at the end of cover, so rop_years %d must be the cover's %d years", mp.ID, t.ROPYears, cover/12),
			append([]string{"rop_years", "rop_paid_on"}, mp.coverageFields()...)...)
	case t.MaturityAge > 0 && mp.MaturityMonths() <= cover:
		return fieldErr(fmt.Errorf("%s: the policy matures at maturity_age %d before or as its cover ends, so its return of premium is paid on death (rop_paid_on death)", mp.ID, t.MaturityAge), "rop_paid_on")
	}
	return nil
}

// DeathBenefit combines a traditional policy's benefit features:
//   - neither switch: the full face;
//   - graded only: face × grade factor;
//   - ROP only, within the ROP period: the accumulated premiums (in place of the face);
//   - graded and ROP, within the ROP period: the greater of face × grade factor
//     and the accumulated premiums.
//
// After the ROP and graded periods end, the full face is paid. A return of
// premium paid at expiry (ROPAtExpiry) leaves the death benefit as without
// ROP: the full face, or face × grade factor.
func (mp *ModelPoint) DeathBenefit(policyYear int, face, ropAmount float64) float64 {
	graded := face * mp.GradeFactor(policyYear)
	if !mp.ROPApplies(policyYear) {
		return graded
	}
	if mp.Traditional.Graded {
		return math.Max(graded, ropAmount)
	}
	return ropAmount
}

// DeathBenefitOption is how an account value contract's death benefit
// relates to its account value.
type DeathBenefitOption string

const (
	// DBLevel (Type A) pays the greater of the face and corridor × AV (a
	// deferred annuity with no face pays the account value).
	DBLevel DeathBenefitOption = "level"
	// DBIncreasing (Type B) pays the face plus the account value.
	DBIncreasing DeathBenefitOption = "increasing"
	// DBReturnOfPremium (Type C) pays the face plus premiums paid less
	// partial withdrawals.
	DBReturnOfPremium DeathBenefitOption = "return_of_premium"
)

// ParseDBOption reads a death benefit option: A, B or C, or level,
// increasing (fund_plus_sa, an ISWL's name for it) or return_of_premium
// (case-insensitive).
//
// Not yamlx.Choice: it takes letters and aliases for the three options, not
// one word each.
func ParseDBOption(s string) (DeathBenefitOption, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "a", string(DBLevel):
		return DBLevel, nil
	case "b", string(DBIncreasing), "fund_plus_sa":
		return DBIncreasing, nil
	case "c", string(DBReturnOfPremium):
		return DBReturnOfPremium, nil
	}
	return "", fmt.Errorf("%q must be A (level), B (increasing) or C (return of premium)", s)
}

// DeathBenefitBasis holds an account value contract's death benefit
// assumptions. The zero value has no corridor beyond the account value, no
// NAR discount and no GMDB.
type DeathBenefitBasis struct {
	// Corridor is the least death benefit as a multiple of the account
	// value, by attained age; ages outside it take the nearest factor. Empty
	// means 1. GPTCorridor gives the guideline premium test factors.
	Corridor RatesByAge
	// NARDiscountRate discounts the death benefit for a month in the net
	// amount at risk: DB × (1 + r)^(−1/12) − AV. 0 means none.
	NARDiscountRate float64
	// WithdrawalsReduceFace takes partial withdrawals off the face, dollar
	// for dollar, under the level option.
	WithdrawalsReduceFace bool
	// GMDB is a guaranteed minimum death benefit; nil means none.
	GMDB *GuaranteedMinimumDB
}

// GuaranteedMinimumDB is a guaranteed minimum death benefit: the death
// benefit is at least its benefit base, per policy:
//
//	base(τ)   = base × (1 + r)^(τ/12) + premium − withdrawal reduction
//	base(end) = base(τ) × (1 + r)^((1 − τ)/12)
//
// never below 0, with r the RollUp rate (0 for a return of premium GMDB)
// while the attained age is below RollUpToAge. With Ratchet, the base steps
// up to the account value at each policy anniversary. The base at the
// projection start is AccountValueContract.GMDBBase, or else the premiums
// paid since issue rolled up, with no withdrawals or ratchets.
type GuaranteedMinimumDB struct {
	RollUp      float64 // annual effective
	RollUpToAge int     // 0 means no limit
	Ratchet     bool
	Withdrawals WithdrawalReduction // "" is dollar for dollar
}

// gptCorridor holds the IRC §7702(d) corridor factors at the ages they
// change slope; they are linear in between.
var gptCorridor = [][2]float64{{40, 2.50}, {45, 2.15}, {50, 1.85}, {55, 1.50}, {60, 1.30}, {65, 1.20}, {70, 1.15}, {75, 1.05}, {90, 1.05}, {95, 1.00}}

// GPTCorridor is the guideline premium test corridor of IRC §7702(d): 250% of
// the account value to age 40, grading down to 100% at 95.
func GPTCorridor() RatesByAge {
	rates := make([]float64, 96)
	for age := range rates {
		rates[age] = gptCorridor[0][1]
		for i := 1; i < len(gptCorridor); i++ {
			lo, hi := gptCorridor[i-1], gptCorridor[i]
			if float64(age) > lo[0] && float64(age) <= hi[0] {
				rates[age] = lo[1] + (float64(age)-lo[0])/(hi[0]-lo[0])*(hi[1]-lo[1])
			}
		}
	}
	return RatesByAge{StartAge: 0, Rates: rates}
}

// CorridorAt is the corridor factor at an attained age: the nearest age's
// factor outside the table, and 1 with none.
func (b DeathBenefitBasis) CorridorAt(attainedAge int) float64 {
	c := b.Corridor
	if len(c.Rates) == 0 {
		return 1
	}
	return c.Rates[min(max(attainedAge-c.StartAge, 0), len(c.Rates)-1)]
}

// Validate checks the basis.
func (b DeathBenefitBasis) Validate() error {
	var errs []error
	for i, x := range b.Corridor.Rates {
		if yamlx.AtLeast("", x, 1) != nil { // the label only for a failure
			errs = append(errs, yamlx.AtLeast(fmt.Sprintf("corridor factor at age %d", b.Corridor.StartAge+i), x, 1))
		}
	}
	errs = yamlx.AppendErrs(errs, yamlx.AboveMinusOne("NAR discount rate", b.NARDiscountRate))
	if g := b.GMDB; g != nil {
		errs = yamlx.AppendErrs(errs,
			yamlx.AboveMinusOne("GMDB roll-up rate", g.RollUp),
			yamlx.NonNegativeInt("GMDB roll-up to age", g.RollUpToAge))
		switch g.Withdrawals {
		case "", DollarForDollar, ProportionalReduction, NoReduction:
		default:
			errs = append(errs, yamlx.ChoiceError("GMDB withdrawal reduction", string(g.Withdrawals), withdrawalReductions...))
		}
	}
	return errors.Join(errs...)
}

// deathBenefitState tracks the values an account value contract's death
// benefit depends on, per policy: the face, the premiums paid less
// withdrawals, and the GMDB benefit base.
type deathBenefitState struct {
	opt  DeathBenefitOption
	b    *DeathBenefitBasis
	mp   *ModelPoint
	tau  float64
	vNAR float64 // (1 + NARDiscountRate)^(−1/12)

	face     float64 // start of month, then after any withdrawal at τ
	premiums float64 // premiums paid less withdrawals
	gmdb     float64 // GMDB benefit base
	rollTo   float64 // GMDB roll-up to τ this month
	rollRest float64 // and from τ to the month-end
}

func newDeathBenefitState(c *AccountValueContract, b *DeathBenefitBasis, tau float64) *deathBenefitState {
	mp := &c.ModelPoint
	s := &deathBenefitState{opt: c.DBOption, b: b, mp: mp, tau: tau, face: mp.Face, vNAR: math.Pow(1+b.NARDiscountRate, -1.0/12)}
	// AccountValueContract.validatePremium rules out a % of AV premium in
	// the rebuilds.
	if c.PremiumsPaid != nil {
		s.premiums = *c.PremiumsPaid
	} else {
		s.premiums = mp.PremiumsPaidBefore()
	}
	if b.GMDB != nil {
		rebuilt := 0.0
		for m := 0; m < mp.PaidMonths; m++ {
			prem := mp.PremiumAt(m, 0)
			if m < mp.DurationMonths {
				s.setRollUp(m)
				rebuilt = (rebuilt*s.rollTo + prem) * s.rollRest
			} else { // the policy month in progress, paid before the start: its roll-up is projected
				rebuilt += prem
			}
		}
		s.gmdb = rebuilt
		if c.GMDBBase != nil {
			s.gmdb = *c.GMDBBase
		}
	}
	return s
}

// setRollUp sets the GMDB roll-up for a policy month.
func (s *deathBenefitState) setRollUp(policyMonth int) {
	g := s.b.GMDB
	s.rollTo, s.rollRest = 1, 1
	if g.RollUpToAge > 0 && s.mp.IssueAge+policyMonth/12 >= g.RollUpToAge {
		return
	}
	s.rollTo, s.rollRest = math.Pow(1+g.RollUp, s.tau/12), math.Pow(1+g.RollUp, (1-s.tau)/12)
}

// specified is the option's death benefit for an account value av, before
// the corridor and any GMDB.
func (s *deathBenefitState) specified(av float64) float64 {
	switch s.opt {
	case DBIncreasing:
		return s.face + av
	case DBReturnOfPremium:
		return s.face + s.premiums
	}
	return s.face
}

// nar is the net amount at risk on an account value av, with a corridor
// factor (1 for a shadow account).
func (s *deathBenefitState) nar(av, corridor float64) float64 {
	return math.Max(math.Max(s.specified(av), corridor*av)*s.vNAR-av, 0)
}

// narAfterWithdrawal is nar with the face after the month's withdrawal, as
// atTiming will take it off (WithdrawalsReduceFace on a level death
// benefit), without moving the state: the net amount at risk on a base
// already net of the withdrawal (NAROn after_premium_and_charges).
func (s *deathBenefitState) narAfterWithdrawal(av, corridor, withdrawal float64) float64 {
	if !s.b.WithdrawalsReduceFace || s.opt != DBLevel {
		return s.nar(av, corridor)
	}
	return math.Max(math.Max(math.Max(s.face-withdrawal, 0), corridor*av)*s.vNAR-av, 0)
}

// corridorBinds reports whether the corridor sets the death benefit on an
// account value av: corridor × av above the option's death benefit (after
// the month's withdrawal, so call it after atTiming).
func (s *deathBenefitState) corridorBinds(av, corridor float64) bool {
	return corridor*av > s.specified(av)
}

// atStart is the death benefit per policy at the start of the month, on
// the account value then (avStart), before the month's premium and
// withdrawal (atTiming): the option's, the corridor's or the GMDB base, the
// greatest.
func (s *deathBenefitState) atStart(avStart, corridor float64) float64 {
	db := math.Max(s.specified(avStart), corridor*avStart)
	if s.b.GMDB != nil {
		db = math.Max(db, s.gmdb)
	}
	return db
}

// atTiming applies the month's premium and withdrawal at τ, and returns the
// death benefit per policy then, on an account value avTau, and how much of
// it the GMDB adds.
func (s *deathBenefitState) atTiming(policyMonth int, premium, withdrawal, avTau, corridor float64) (db, gmdbPart float64) {
	if s.b.WithdrawalsReduceFace && s.opt == DBLevel {
		s.face = math.Max(s.face-withdrawal, 0)
	}
	s.premiums = math.Max(s.premiums+premium-withdrawal, 0)
	db = math.Max(s.specified(avTau), corridor*avTau)
	g := s.b.GMDB
	if g == nil {
		return db, 0
	}
	s.setRollUp(policyMonth)
	base := s.gmdb*s.rollTo + premium
	switch g.Withdrawals {
	case "", DollarForDollar:
		base -= withdrawal
	case ProportionalReduction:
		if before := avTau + withdrawal; before > 0 {
			base -= base * withdrawal / before
		}
	}
	s.gmdb = math.Max(base, 0)
	return math.Max(db, s.gmdb), math.Max(s.gmdb-db, 0)
}

// monthEnd moves the face and the GMDB base to the end of a policy month,
// with the face pattern going from faceFrom to faceTo over the month, and
// avEnd the account value per policy then.
func (s *deathBenefitState) monthEnd(policyMonth int, faceFrom, faceTo, avEnd float64) {
	if faceFrom > 0 {
		s.face *= faceTo / faceFrom
	}
	if g := s.b.GMDB; g != nil {
		s.gmdb *= s.rollRest
		if g.Ratchet && (policyMonth+1)%12 == 0 {
			s.gmdb = math.Max(s.gmdb, avEnd)
		}
	}
}
