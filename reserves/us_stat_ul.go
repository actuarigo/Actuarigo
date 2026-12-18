// =============================================================================
// PRODUCT: ul with or without secondary guarantees (ULSG).
// VALUATION BASIS: Model 585 UL CRVM and Model 830 §7 with AG 38.
// REGULATORY REGIME: US statutory pre-PBR; unvetted, not for filing.
// CONFIG: us_stat UL valuation bands and the line's universal_life terms.
// STATUS: First draft for independent actuarial review.
// =============================================================================
//
// Model 585 uses annual guaranteed fund rolls, deaths at year end, a solved
// guaranteed maturity premium and the CRVM allowance (us_stat_ul585.go).
// Flexible-premium r is the account value / guaranteed maturity fund, capped
// at 1; the §5B alternative minimum also applies. A charge without a stated
// guaranteed maximum uses its current contractual value. The guaranteed fund
// applies the corridor. Level and specified amount plus fund are valued.
// Simplifications: corridor factors are read at each year's start. The
// enhancement above a factor of one applies to the starting fund in the
// charge roll; a neutral factor preserves the original annual amount at
// risk. Death benefits retain their year-end guaranteed fund. Structural
// changes are not represented.
//
// Model 830 §7 values the secondary guarantee as a term on its minimum gross
// premiums using the life reserve plumbing. AG 38 replaces the basic and
// deficiency pair with its increased basic and reduced deficiency reserves
// (us_stat_ag38.go describes supported sections, inputs and limitations).
// reserve_eom = max(Model 585, AG38 basic + deficiency), with the cash value
// floor when selected. The existing UL statutory columns carry these parts.
// At month-ends the 585 anniversaries interpolate on the month-end account
// value; AG38 interpolates the annual increment on anniversary funding and
// each anniversary's dated surrender-charge schedule, added to the Step 2
// life timing convention. Observed anniversary AV/CSV determines the charge;
// outside observed dates the current policy value caps the dated charge.
//
// Each secondary guarantee is valued on its own and the greatest reserve is held.
// Refused: no guaranteed COI table and unsupported AG38
// designs. VM-20 business retains the prior calculation with an explicit
// exclusion warning; no VM-20 reserve is calculated. Section 8D and the asset adequacy additions
// remain separate block-level work. State adoption defaults to 2000-01-01
// like Model 830; ag38_adoption_date overrides it. Before 2000 this method
// holds Model 585 alone. Always review the basis and run notes before use.
package reserves

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// usStatUL is the ul method.
type usStatUL struct{}

// errAG38 explains the supported scope when a guarantee design is refused.
const errAG38 = "not implemented by us_stat AG 38; supported scope is one single-charge shadow account or premium-based Method I guarantee"

func (usStatUL) policyValues(*projection.ModelPoint, *usStatPolicyBasis, int, *assumptions.PolicyEndowment) ([]float64, error) {
	return nil, errors.New("the UL method fills the reserves from the projection (fillReserves)")
}

func (usStatUL) label(pb *usStatPolicyBasis) string {
	if pb.ag38Section == ag38Legacy {
		return "US statutory UL (Model 585, legacy Model 830 §7; AG38 excluded; VM-20 NOT CALCULATED; unvetted; band " + pb.band.name + ")"
	}
	return "US statutory UL (Model 585, Model 830 §7, AG 38 " + string(pb.ag38Section) + "; unvetted; band " + pb.band.name + ")"
}

// vm20FundLabel names the legacy reserve on the VM-20 All Other route
// (us_stat_vm20_fund.go).
func (usStatUL) vm20FundLabel() string { return "Model 585 universal life CRVM" }

// vm20Fund is a UL policy's Model 585 reserve on the VM-20 All Other
// route's basis (us_stat_vm20_fund.go): newUL585 at rate i, every death
// benefit × claims, the CRVM allowance; the DET premiums the valuation net
// premium (the first year's less the allowance) and ulDETGross's.
func (usStatUL) vm20Fund(s *projection.Summary, pb *usStatPolicyBasis, i, claims float64) (*vm20Fund, error) {
	u, err := newUL585(s, pb, i, claims, true)
	if err != nil {
		return nil, err
	}
	net := make([]float64, u.n+1)
	for y := 1; y <= u.n; y++ {
		net[y] = u.vnp
	}
	net[1] -= u.ea
	return &vm20Fund{face: u.f, deathBenefit: u.increasingBenefit(), q: u.vq, reserve: func(t int, pv float64) float64 { return u.reserve(t, pv).reserve },
		net: net, gross: ulDETGross(&s.ModelPoint, u.n, u.gmp)}, nil
}

// ulValuation is a UL policy's statutory set-up, worked out once.
type ulValuation struct {
	u          *ul585Issue
	guarantees []legacyULGuarantee
}

type legacyULGuarantee struct {
	months int
	ag38   *ag38Valuation
	state  guaranteeState
}

// fillReserves values each month-end and the valuation date.
func (usStatUL) fillReserves(s *projection.Summary, pb *usStatPolicyBasis, cf *projection.CashFlows) (float64, error) {
	v, err := newULValuation(s, pb, s.ModelPoint.DurationMonths+len(cf.Reserves))
	if err != nil {
		return 0, err
	}
	return v.fillReserves(s, pb, cf, func(_, k int, av float64) (float64, error) {
		return v.at585(k, av), nil
	})
}

// fillReserves combines the supplied Model 585 reserve with the §7 leg.
func (v *ulValuation) fillReserves(s *projection.Summary, pb *usStatPolicyBasis, cf *projection.CashFlows, fundReserve func(t, k int, av float64) (float64, error)) (float64, error) {
	mp := &s.ModelPoint
	start, n := mp.DurationMonths, len(cf.Reserves)
	for i := range v.guarantees {
		g := &v.guarantees[i]
		if err := g.ag38.bindFunding(s, cf); err != nil {
			return 0, err
		}
		g.state = newGuaranteeState(s, cf, g.ag38.guarantee)
	}
	cols := cf.ULStatColumns()
	floor := pb.band.life.adjust.floor
	value := func(t, k int, r585, av, count float64) (held, basic, deficiency float64, err error) {
		active := false
		for _, g := range v.guarantees {
			funding, err := ag38Funding(s, cf, g.ag38.guarantee, t, count)
			if err != nil {
				return 0, 0, 0, err
			}
			if k >= g.months || !g.state.inEffect(t, funding, g.ag38.catchUp) {
				continue
			}
			b, d := g.ag38.at(k, funding, av)
			if !active || b+d > basic+deficiency {
				basic, deficiency, active = b, d, true
			}
		}
		held = r585
		if active {
			held = math.Max(r585, basic+deficiency)
		}
		return held, basic, deficiency, nil
	}
	for t := 0; t < n; t++ {
		staying := inForceAtEnd(cf, t)
		cf.Reserves[t], cols.UL585[t], cols.SGBasic[t], cols.SGDeficiency[t] = 0, 0, 0, 0
		if !(staying > 0) {
			continue
		}
		av := cf.AccountValue[t] / staying
		r585, err := fundReserve(t, start+t+1, av)
		if err != nil {
			return 0, err
		}
		held, b, d, err := value(t, start+t+1, r585, av, staying)
		if err != nil {
			return 0, err
		}
		if floor && t < len(cf.CashValueEOM) {
			held = math.Max(held, cf.CashValueEOM[t])
		}
		cf.Reserves[t] = staying * held
		cols.UL585[t], cols.SGBasic[t], cols.SGDeficiency[t] = staying*r585, staying*b, staying*d
	}
	if n == 0 || len(cf.InForce) == 0 || !(cf.InForce[0] > 0) {
		return 0, nil
	}
	av := cf.AccountValueBOM[0] / cf.InForce[0]
	r585, err := fundReserve(-1, start, av)
	if err != nil {
		return 0, err
	}
	held, _, _, err := value(-1, start, r585, av, cf.InForce[0])
	if err != nil {
		return 0, err
	}
	if floor && mp.PolicyCount > 0 {
		held = math.Max(held, s.OpeningCashValue/mp.PolicyCount)
	}
	return cf.InForce[0] * held, nil
}

// at585 is the Model 585 reserve per policy at policy month k on account
// value av per policy: the anniversaries' on each side, interpolated.
func (v *ulValuation) at585(k int, av float64) float64 {
	return interpolatedAnniversaries(k, av, func(t int, pv float64) float64 { return v.u.reserve(t, pv).reserve })
}

// interpolatedAnniversaries is Model 585's month-end convention: the
// anniversary reserve per policy (reserve, at the end of policy year t on
// policy value pv) at the anniversaries on each side of policy month k,
// both on the month-end's policy value av, interpolated linearly (the
// legacy UL method's, and the VM-20 NPR's, us_stat_vm20_ulsg.go and
// us_stat_vm20_fund.go).
func interpolatedAnniversaries(k int, av float64, reserve func(t int, pv float64) float64) float64 {
	t0 := k / 12
	r0 := reserve(t0, av)
	s := float64(k-12*t0) / 12
	if s == 0 {
		return r0
	}
	return (1-s)*r0 + s*reserve(t0+1, av)
}

// newULValuation checks the policy's contract and works out its Model 585
// issue quantities and its §7 reserve to policy month last.
func newULValuation(s *projection.Summary, pb *usStatPolicyBasis, last int) (*ulValuation, error) {
	u, err := newUL585(s, pb, pb.valuationRate, 1, pb.band.life.method == methodCRVM)
	if err != nil {
		return nil, err
	}
	return newULValuationWithFund(s, pb, last, u)
}

// newULValuationWithFund adds the legacy secondary guarantee reserve to the
// product's Model 585 issue fund.
func newULValuationWithFund(s *projection.Summary, pb *usStatPolicyBasis, last int, u *ul585Issue) (*ulValuation, error) {
	ul, mp, o := s.UniversalLife, &s.ModelPoint, pb.band.life
	n, x, face := u.n, mp.IssueAge, mp.Face
	v := &ulValuation{u: u}
	if len(ul.SecondaryGuarantees) == 0 || !o.xxx.appliesTo(mp) {
		return v, nil
	}
	for index, g := range ul.SecondaryGuarantees {
		years := ulGuaranteeYears(g, x, n)
		if years < 1 {
			continue
		}
		if mp.UniversalLife.DBOption == projection.DBIncreasing {
			if mp.DurationMonths >= 12*years {
				continue
			}
			return nil, legacyULSGIncreasingRefusal(mp, o)
		}
		var gross []float64
		var err error
		if mp.IssueDate.Year() >= 2020 || o.ag38.vm20 {
			gross, err = legacyMinimumPremiums(g, ul, mp, years, face)
		} else {
			gross, err = ag38Premiums(g, ul, mp, years)
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", mp.ID, err)
		}
		a, err := newAG38(s, pb, gross, last, index)
		if err != nil {
			return nil, err
		}
		v.guarantees = append(v.guarantees, legacyULGuarantee{months: 12 * years, ag38: a})
	}
	return v, nil
}

func ulGuaranteeYears(g assumptions.PolicySecondaryGuarantee, issueAge, maturityYears int) int {
	switch {
	case g.ToPolicyYear > 0:
		return min(maturityYears, g.ToPolicyYear)
	case g.ToAge > 0:
		return min(maturityYears, g.ToAge-issueAge)
	case !g.HasEnd(): // its end read per policy gives this one none: no guarantee, as the projection (EndMonth)
		return 0
	}
	return maturityYears
}

// legacyULSGRefusal is shared by preflight and valuation. The legacy
// secondary guarantee starts with a constant-face term stream.
func legacyULSGRefusal(mp *projection.ModelPoint, ul *assumptions.PolicyUniversalLife, pb *usStatPolicyBasis) error {
	if mp.UniversalLife.DBOption != projection.DBIncreasing || pb == nil {
		return nil
	}
	o := pb.band.life
	if o == nil || !o.xxx.appliesTo(mp) {
		return nil
	}
	maturityYears := ul.MaturityAge() - mp.IssueAge
	for _, g := range ul.SecondaryGuarantees {
		n := maturityYears
		if n < 1 {
			n = 1 + max(mp.DurationMonths/12, g.ToPolicyYear, g.ToAge-mp.IssueAge)
		}
		years := ulGuaranteeYears(g, mp.IssueAge, n)
		if years < 1 || mp.DurationMonths/12 >= years {
			continue
		}
		return legacyULSGIncreasingRefusal(mp, o)
	}
	return nil
}

func legacyULSGIncreasingRefusal(mp *projection.ModelPoint, o *usStatLifeOptions) error {
	step := "AG 38 Step 2"
	if mp.IssueDate.Year() >= 2020 || o.ag38.vm20 {
		step = "Model 830 §7"
	}
	const feature = "a secondary guarantee with a specified amount plus fund death benefit"
	return refuse(step, feature, fmt.Errorf("%s: %s cannot value a guaranteed death benefit that varies with the fund in its fixed-face term reserve stream", mp.ID, step))
}

// newUL585 checks a UL policy's contract (ulContract) and works out its
// Model 585 issue quantities on the band's table at the valuation rate vi,
// with every death benefit × claims (the benefits, the allowance's (B) and
// the 19-pay cap: 1 for the legacy method, deaths at the end of the year;
// the VM-20 NPR's i/δ, us_stat_vm20_fund.go): the CRVM allowance when crvm,
// none (net level) otherwise.
func newUL585(s *projection.Summary, pb *usStatPolicyBasis, vi, claims float64, crvm bool) (*ul585Issue, error) {
	mp := &s.ModelPoint
	o := pb.band.life
	n, tbl, vq, gb, err := ulContract(s, pb)
	if err != nil {
		return nil, err
	}
	x, face := mp.IssueAge, mp.Face
	cap19 := nineteenPayWL(x+1, tbl, endOfYearStream(vi)) * claims
	u, err := newUL585IssueClaims(n, face, gb.roll, vq, vi, 0, lifeAllowance(n, face, vq, vi, cap19, o.zeroNegative(mp.IssueDate), crvm, claims), claims, gb)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", mp.ID, err)
	}
	return u, nil
}

// ulContract checks a UL policy's contract for the statutory methods
// (Model 585, the VM-20 NPR) and gives its policy years to maturity n
// (within the band's table), the band table's rates of death vq by policy
// year from issue and its guaranteed basis.
func ulContract(s *projection.Summary, pb *usStatPolicyBasis) (n int, tbl *assumptions.SelectUltimateTable, vq []float64, gb *ul585Guaranteed, err error) {
	ul := s.UniversalLife
	mp := &s.ModelPoint
	o := pb.band.life
	switch {
	case ul == nil:
		return 0, nil, nil, nil, errors.New("us_stat UL: the projection gave no universal life terms")
	case o == nil:
		return 0, nil, nil, nil, fmt.Errorf("band %s has no method options", pb.band.name)
	case ul.GuaranteedCOITable == nil:
		return 0, nil, nil, nil, errors.New("us_stat on a ul line needs universal_life.coi.guaranteed_table: Model 585's guaranteed maturity premium is solved on the guaranteed cost of insurance")
	case !ul585DeathBenefitSupported(mp.UniversalLife.DBOption):
		return 0, nil, nil, nil, ulRefusal(mp, ul)
	case o.adjust.tabularCost || o.adjust.test1985 != nil:
		return 0, nil, nil, nil, fmt.Errorf("band %s: deficiency_net_premium: tabular_cost and endowment_test_1985 are not for a ul band", pb.band.name)
	}
	x := mp.IssueAge
	tbl, err = o.tableFor(pb.band.table, pb.band.tableKey, mp.TableKey())
	if err != nil {
		return 0, nil, nil, nil, err
	}
	n = ul.MaturityAge() - x
	if end := tbl.LastAge() + 1 - x; n <= 0 || n > end {
		n = end
	}
	if n < 2 {
		return 0, nil, nil, nil, fmt.Errorf("us_stat UL: issue age %d leaves %d policy years to maturity", x, n)
	}
	vq = make([]float64, n)
	for y := range vq {
		vq[y] = tbl.Qx(x, y+1)
	}
	gb, err = ulGuaranteedBasis(ul, mp, n, mp.Face)
	if err != nil {
		return 0, nil, nil, nil, err
	}
	return n, tbl, vq, gb, nil
}

// ulRefusal is the statutory universal life methods' refusal of a record
// (mp, its contract ul) they do not value: an unsupported death benefit
// option; nil for an option they value. It
// reads the record and the contract only (ulContract; RecordRefusal reads
// it before projecting).
func ulRefusal(mp *projection.ModelPoint, _ *assumptions.PolicyUniversalLife) error {
	switch {
	case !ul585DeathBenefitSupported(mp.UniversalLife.DBOption):
		return refuse("statutory universal life reserve", "an unsupported death benefit option", fmt.Errorf("us_stat UL: death benefit option %s is not carried by the universal life projection", ul585DeathBenefitWords(mp.UniversalLife.DBOption)))
	}
	return nil
}

func ul585DeathBenefitSupported(option projection.DeathBenefitOption) bool {
	return option == projection.DBLevel || option == projection.DBIncreasing
}

func ul585DeathBenefitWords(option projection.DeathBenefitOption) string {
	return strings.ReplaceAll(string(option), "_", " ")
}

// sgTerm is the §7 valuation's policy: the guaranteed death benefit (the
// face) for the guarantee period, the minimum premiums gross[y] (policy
// year y, 1-based) its annual gross premiums.
func sgTerm(mp *projection.ModelPoint, gross []float64) *projection.ModelPoint {
	years := len(gross) - 1
	t := &projection.ModelPoint{ID: mp.ID, Sex: mp.Sex, Smoker: mp.Smoker, UWClass: mp.UWClass, IssueAge: mp.IssueAge, IssueDate: mp.IssueDate,
		Face: mp.Face, PolicyCount: 1, PremiumMode: projection.Annual, PayYears: years, ModalPremium: gross[1]}
	t.Traditional.CoverageYears = years
	if !slices.Equal(gross[1:], slices.Repeat([]float64{gross[1]}, years)) {
		t.PremiumByPolicyYear = assumptions.RepeatingVector(slices.Clone(gross[1:]))
	}
	return t
}

// annualCOIRate is a COI rate per 1,000 on its basis as an annual rate of
// death (capped at 1).
func annualCOIRate(per1000 float64, basis assumptions.COIRateBasis) float64 {
	r := per1000 / 1000
	switch basis {
	case assumptions.COIMonthlyPer1000:
		r *= 12
	}
	return math.Min(math.Max(r, 0), 1)
}

// ulGuaranteedBasis is the policy's guaranteed basis over n years: the
// guaranteed COI table, the crediting floor, and each charge's guaranteed
// maximum, or its current level where the contract gives none.
func ulGuaranteedBasis(ul *assumptions.PolicyUniversalLife, mp *projection.ModelPoint, n int, face float64) (*ul585Guaranteed, error) {
	key := ul.UniversalLife.GuaranteedCOITable.Key()
	gt, err := ul.GuaranteedCOITable.For(key, mp.TableKey())
	if err != nil {
		return nil, err // a keyed table's error names the input (key)
	}
	gc := &ul.Guaranteed
	load, fee, per1000, pct := ul.PremiumLoad, ul.PolicyFeeMonthly, ul.Per1000FaceMonthly, ul.PctOfAVAnnual
	// The premium load split at the record's target premium: each part's
	// maximum (a part the contract gives none: its current rate), or the
	// current load's parts where no maximum is given; a single maximum caps
	// the whole load, split or not.
	var split *projection.TargetCommissions
	switch {
	case gc.Set&assumptions.MaxPremiumLoad != 0 && gc.Split:
		split = &projection.TargetCommissions{Target: mp.UniversalLife.TargetPremium, UpToTarget: gc.PremiumLoadUpToTarget, Excess: gc.PremiumLoadExcess}
	case gc.Set&assumptions.MaxPremiumLoad != 0:
		load = gc.PremiumLoad
	case ul.UniversalLife.HasLoadSplit:
		split = &projection.TargetCommissions{Target: mp.UniversalLife.TargetPremium, UpToTarget: ul.PremiumLoadUpToTarget, Excess: ul.PremiumLoadExcess}
	}
	if gc.Set&assumptions.MaxPolicyFee != 0 {
		fee = gc.PolicyFeeMonthly
	}
	if gc.Set&assumptions.MaxPer1000 != 0 {
		per1000 = gc.Per1000FaceMonthly
	}
	if gc.Set&assumptions.MaxPctOfAV != 0 {
		pct = gc.PctOfAVAnnual
	}
	g := &ul585Guaranteed{q: make([]float64, n), i: ul.Crediting.Floor, load: make([]float64, n), split: split, fee: make([]float64, n), pctAV: pct, f: face, increasing: mp.UniversalLife.DBOption == projection.DBIncreasing}
	if ul.Corridor.Kind != assumptions.CorridorNone && ul.Corridor.Kind != "" {
		b := projection.DeathBenefitBasis{Corridor: projection.ULCorridor(ul.Corridor)}
		g.corridor = make([]float64, n)
		for y := range n {
			g.corridor[y] = b.CorridorAt(mp.IssueAge + y)
		}
	}
	rating := ul.COIRating
	if rating == 0 {
		rating = 1
	}
	for y := range n {
		r := gt.Qx(mp.IssueAge, y+1)*rating + ul.COIFlatExtra
		if ul.GuaranteedCOIRateBasis == assumptions.COIMonthlyPer1000 {
			r = gt.Qx(mp.IssueAge, y+1)*rating + ul.COIFlatExtra/12
		}
		g.q[y] = annualCOIRate(r, ul.GuaranteedCOIRateBasis)
		g.load[y] = load.At(y + 1)
		g.fee[y] = 12 * (fee + per1000.At(y+1)*face/1000)
	}
	return g, nil
}
