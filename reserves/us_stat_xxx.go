// =============================================================================
// PRODUCT:            Term (level term, term with guaranteed post-level
//
//	premiums, term with cash values such as ROP).
//
// VALUATION BASIS:    Model 830 (Regulation XXX) segmented and unitary basic
//
//	reserves, the §6B deficiency reserve, the §6C minimum
//	(tabular cost of insurance) and the §6D unusual cash value
//	floor, on the valuation band's mortality and interest rate.
//
// REGULATORY REGIME:  US statutory (NAIC): Valuation of Life Insurance
//
//	Policies Model Regulation (Model 830, "XXX"), with the SVL
//	CRVM (Model 820) for the first segment; unvetted
//
// CONFIG:             a us_stat valuation-basis file's term bands, options
//
//	model_830, segment_mortality_adjustment, select_factors,
//	x_factors (below); the line's post_level_term
//	guaranteed_art_premium_per_1000 and
//	guaranteed_art_policy_fee_annual (assumptions/plt.go).
//
// STATUS:             First draft for actuarial review — see "Simplifications".
// =============================================================================
//
// Which policies (options:, term bands): model_830: true (the default) |
// false. With true, a term policy issued on or after 2000-01-01 is valued
// here; before that date, or with false, by the pre-XXX unitary CRVM of
// us_stat_life.go. A post-level term record (plt_to_age) is valued only
// here and needs the guaranteed post-level scale.
//
// Per policy, from issue, annually (Appendix A T4–T8b):
//
//   - The guaranteed gross premium G_y of each policy year to the end of all
//     cover: the record's level premiums, then for a post-level term record
//     the guaranteed ART scale, guaranteed_art_premium_per_1000(attained
//     age) × face / 1,000 + guaranteed_art_policy_fee_annual, as an annual
//     premium on the anniversary.
//   - Valuation mortality q_y: the band's table (select and ultimate) in the
//     first segment, times select_factors(y) when given; the table's
//     ultimate rate by attained age after the first segment (Model 830 §5C:
//     select factors only in the first segment).
//   - Segmentation (§4B, segmentsOf): a segment ends at policy year t − 1
//     where the premium ratio G_t / G_{t−1} exceeds the mortality ratio
//     R_t = q_t / q_{t−1} (by more than 1e-12 of it, beyond rounding);
//     with segment_mortality_adjustment a, R_t × (1 + a)
//     and not below 1. G_{t−1} = 0 < G_t counts as 1,000; 0 / 0 as 0. The
//     first segment's end is found on the select rates throughout, then the
//     segments on q_y as above.
//   - Segmented basic reserve (§4H): the first segment by the band's method
//     (CRVM: the SVL CRVM on that segment's benefits alone, with its
//     allowance and AG XVII cap, us_stat_life.go's crvmAllowance; net
//     level: none), each later segment net level, a uniform percentage of
//     its guaranteed gross premiums; each segment's reserve at its own end
//     is 0 (the pure endowment of the last segment kept).
//   - Unitary basic reserve (§4K): the band's method over the whole policy,
//     one uniform percentage of the gross premiums (crvm, us_stat_life.go).
//     Not computed (§6E/F) for a policy of equal n-year periods (the last
//     may be shorter) with level premiums in each, every period's net
//     premiums at or below its gross, and no cash values.
//   - Unusual cash values (§6D): with the line's cash values from issue and
//     a nonforfeiture rate i_nf, year t is unusual when CV_t − CV_{t−1} >
//     1.10 G_t + 1.10 i_nf (CV_{t−1} + G_t) (the first year's surrender
//     charge term, 5% of it, is taken as 0). Before the first unusual year
//     m the floor is the CRVM reserve of an m-year term with a pure
//     endowment of CV_m (§6D(1)); after each unusual year, net level to the
//     next one (a pure endowment of its cash value) or to the end of
//     cover, CV_m being a net single premium at m (§6D(2)); CV_m at m.
//   - Basic reserve = the greatest of the segmented, unitary and §6D
//     reserves (§6A, §6D), each reported at the month-end by the band's
//     timing convention (us_stat_timing.go: each on its own net premiums,
//     then the greatest; the deferred premium asset, with timing: mean and
//     deferred_premium_asset, is that of the candidate setting it, the first
//     on a tie), not below the tabular cost of insurance for the
//     balance of the policy year on the mean basis or of the paid-to
//     period on the other bases (§6C), and never below 0. From 2004
//     issues the floor uses the applicable table's ultimate mortality.
//   - Deficiency (§6B, with deficiency: svl): quantity A is the whole
//     prospective reserve on the segmented or unitary method setting the
//     basic method reserve at each anniversary, on deficiency mortality
//     (q_y × x_factors(y) in the first segment). Replace each year's net
//     premium on that method by the gross where it is lower, including
//     in future segments. Deficiency = max(0, A − basic), reported using
//     the basic reserve's timing without a net premium term.
//
// A term policy with one segment, no post-level phase, no select_factors
// and no unusual cash value is the pre-XXX CRVM of us_stat_life.go (its
// segmented and unitary reserves are equal), with the §6C minimum.
//
// Band options (options:, term bands; USL02_1 Phase 3):
//
//	model_830:                    true (default) | false
//	segment_mortality_adjustment: 0 (default) to 0.01 (§4B's 1%)
//	select_factors:               [f_1, f_2, …] by policy year (first segment)
//	x_factors:                    [X_1, X_2, …] by policy year (deficiency,
//	                              first segment; needs deficiency: svl)
//
// Sources (cited by section and paraphrased; the NAIC texts are
// copyrighted): Model 830 §4B (segments, the ratio test, the 1%
// adjustment, a zero premium followed by a positive one), §4H and §4K
// (segmented and unitary reserves), §5 (select factors only in the first
// segment; X-factors for the deficiency mortality), §6A–§6F (basic =
// greater of segmented and unitary; deficiency; the tabular cost minimum;
// unusual cash values; the n-year renewable and YRT exemptions), as read
// through the research fetches for the US statutory spec's
// appendix_a_worked_examples.md T4–T8b.
//
// Simplifications to review:
//   - The first segment takes the band's method (CRVM full preliminary term
//     with the AG XVII cap, or net level) and every later segment is net
//     level with no expense allowance; Model 830 does not say explicitly
//     where the allowance sits (Appendix A T6, reading 1).
//   - The unitary reserve is CRVM over the whole policy with the uniform
//     percentage from the first anniversary (AG XXI ¶2), Appendix A T6's
//     main reading; its alternative (one percentage with allowance A − B on
//     the level-equivalent A) is not used.
//   - The segment test's 1% adjustment is read as R_t × 1.01 (Appendix A
//     T5); R_t + 0.01 gives the same segments there.
//   - After the first segment, an attained age below the table's first
//     ultimate age (25 on the 2001 and 2017 CSO) takes the rate at that
//     age, the table having no ultimate rates below it; the run log notes
//     it once per band (juvenile issues with an early segment break).
//   - The first segment's end is found on the table's select rates, then the
//     segments on select rates in the first segment and ultimate after: a
//     policy whose first break moves when the rates after it turn ultimate
//     takes the second answer.
//   - select_factors multiply the band table's rates (select and ultimate)
//     in the first segment only; the table's own select rates are already
//     used there. x_factors are a flat multiplier of the first segment's
//     valuation rates by policy year for the deficiency only; no minimum X
//     (the 20% floor is a Vermont rule, not the model's) and the
//     qualifying conditions (opinion, experience) are not tested.
//   - The unusual cash value test is at the nonforfeiture rate (Appendix A
//     T8: at the valuation rate more years are unusual), on the line's cash
//     values at the anniversaries, with no first-year surrender charge
//     term; the §6D construction (the prior unusual value as a net single
//     premium; net level to the next) follows the fetch summary, the
//     net-to-gross wording of §6D(2)(b)–(c) not read in full. The §6D floor
//     is on the whole policy, not per segment. A term policy with cash
//     values and no nonforfeiture rate on its band is not tested.
//   - The guaranteed post-level premiums are annual, on the anniversary,
//     whatever the mode (no modal factors); a policy fee is in the premium
//     the uniform percentage applies to.
//   - A segmented valuation (more than one segment, a post-level phase,
//     select_factors or an unusual cash value) refuses immediate_claims
//     ag32_third / ag32_half and the 1985 endowment test; a band with
//     deficiency_net_premium: tabular_cost keeps the pre-XXX path (it is
//     the YRT method, §6F) with the §6C minimum.
//   - The basic reserve is held at 0 after the §6C minimum (practice, as
//     us_stat_life.go); the segmented and unitary terminal reserves are
//     compared unfloored.
package reserves

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"sync"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// xxxOptions are a term band's Model 830 options.
type xxxOptions struct {
	on            bool      // model_830 (term bands; true unless false)
	adjust        float64   // segment_mortality_adjustment
	selectFactors []float64 // by policy year, first segment; nil: none
	xFactors      []float64 // by policy year, the deficiency's first segment; nil: none
}

// xxxOptionKeys are the options this file reads.
var xxxOptionKeys = []string{"model_830", "segment_mortality_adjustment", "select_factors", "x_factors"}

// maxSegmentAdjustment is §4B's adjustment: one percent.
const maxSegmentAdjustment = 0.01

// parseXXX reads a life band's Model 830 options; a product other than
// term refuses them.
func (o *usStatLifeOptions) parseXXX(key, product string, opts map[string]any) []error {
	var errs []error
	term := projection.ProductValuedByModel830(product)
	sg := projection.ProductStatUniversalLife(product) // Model 830 §7 (us_stat_ul.go): the options but model_830
	o.xxx.on = term || sg
	for _, k := range xxxOptionKeys {
		if _, ok := opts[k]; ok && !term && !(sg && k != "model_830") {
			errs = append(errs, fmt.Errorf("%s.%s: Model 830 options are for term bands (and, but for model_830, ul bands); product %s", key, k, product))
		}
	}
	if !term && !sg {
		return errs
	}
	if v, ok := opts["model_830"]; ok {
		b, isBool := v.(bool)
		if !isBool {
			errs = append(errs, fmt.Errorf("%s.model_830: %v is not true or false", key, v))
		}
		o.xxx.on = b
	}
	if v, ok := opts["segment_mortality_adjustment"]; ok {
		x, isNum := yamlx.YAMLNumber(v)
		if !isNum || !(x >= 0 && x <= maxSegmentAdjustment) {
			errs = append(errs, fmt.Errorf("%s.segment_mortality_adjustment: %v: give 0 (none) to %v (Model 830 §4B's one percent)", key, v, maxSegmentAdjustment))
		}
		o.xxx.adjust = x
	}
	factors := func(name string) []float64 {
		v, ok := opts[name]
		if !ok {
			return nil
		}
		xs, isList := v.([]any)
		if !isList || len(xs) == 0 {
			errs = append(errs, fmt.Errorf("%s.%s: give a list of factors by policy year", key, name))
			return nil
		}
		out := make([]float64, len(xs))
		for i, x := range xs {
			f, isNum := yamlx.YAMLNumber(x)
			if !isNum || !(f > 0) || math.IsInf(f, 0) {
				errs = append(errs, fmt.Errorf("%s.%s[%d]: %v is not a positive number", key, name, i, x))
			}
			out[i] = f
		}
		return out
	}
	o.xxx.selectFactors = factors("select_factors")
	o.xxx.xFactors = factors("x_factors")
	if o.xxx.xFactors != nil && !o.adjust.deficiency {
		errs = append(errs, fmt.Errorf("%s.x_factors: they are the deficiency reserve's first-segment mortality (Model 830 §5B); set deficiency: svl", key))
	}
	if !o.xxx.on && (o.xxx.adjust != 0 || o.xxx.selectFactors != nil || o.xxx.xFactors != nil) {
		errs = append(errs, fmt.Errorf("%s: segment_mortality_adjustment, select_factors and x_factors are Model 830's; model_830 is false", key))
	}
	return errs
}

// appliesTo reports whether a policy is valued under Model 830.
func (x *xxxOptions) appliesTo(mp *projection.ModelPoint) bool {
	return x.on && !mp.IssueDate.Before(xxxDate)
}

// segment is policy years from..to (1-based, inclusive).
type segment struct{ from, to int }

// segmentsOf is Model 830 §4B's contract segmentation of the guaranteed
// gross premiums g and valuation rates of death q by policy year (index y,
// 1..n; index 0 unused): a segment ends at year t − 1 where g_t / g_{t−1}
// exceeds q_t / q_{t−1} × (1 + adjust), with the adjusted ratio floored at 1;
// g_{t−1} = 0 < g_t counts as 1,000 and 0 / 0 as 0. Shared with the UL
// secondary guarantee reserve (Model 830 §7, USL02_1 Phase 4).
func segmentsOf(g, q []float64, n int, adjust float64) []segment {
	return segmentByMortality(g, q, n, adjust, true)
}

// The Section 7 secondary-guarantee path retains its existing ratio test:
// only apply the floor when the optional adjustment is used.
func segmentByMortality(g, q []float64, n int, adjust float64, floorRatio bool) []segment {
	var out []segment
	start := 1
	for t := 2; t <= n; t++ {
		var gr float64
		switch {
		case g[t-1] == 0 && g[t] > 0:
			gr = 1000
		case g[t-1] == 0:
			gr = 0
		default:
			gr = g[t] / g[t-1]
		}
		r := math.Inf(1)
		if q[t-1] > 0 {
			r = q[t] / q[t-1]
		}
		if floorRatio || adjust > 0 {
			r = math.Max(r*(1+adjust), 1)
		}
		if gr > r*(1+1e-12) { // beyond rounding: premiums proportional to q are one segment
			out = append(out, segment{start, t - 1})
			start = t
		}
	}
	return append(out, segment{start, n})
}

// xxxTally counts a line's Model 830 valuations for the run log
// (Basis.RecordNotes): the policies whose basic reserve the unitary
// reserve sets at some anniversary, those it never does, those with no
// unitary reserve (§6E/F), those floored by §6D, the post-level ones, and
// those whose guaranteed post-level rate is below the current at some age.
type xxxTally struct {
	mu                                                     sync.Mutex
	points                                                 int
	policies                                               float64
	unitary, segmented, exempt, unusual, plt, belowCurrent float64
	// young is each band's first ultimate age where a policy's mortality
	// after its first segment reads it for a younger attained age.
	young map[string]int
}

func (z *xxxTally) add(mp *projection.ModelPoint, band string, v *xxxValues) {
	if z == nil {
		return
	}
	z.mu.Lock()
	defer z.mu.Unlock()
	n := mp.PolicyCount
	z.points++
	z.policies += n
	switch {
	case v.exempt:
		z.exempt += n
	case v.unitaryBinds:
		z.unitary += n
	default:
		z.segmented += n
	}
	if v.unusual {
		z.unusual += n
	}
	if v.plt {
		z.plt += n
	}
	if v.belowCurrent {
		z.belowCurrent += n
	}
	if v.youngAge > 0 {
		if z.young == nil {
			z.young = map[string]int{}
		}
		z.young[band] = v.youngAge
	}
}

func (z *xxxTally) reset() {
	if z == nil {
		return
	}
	z.mu.Lock()
	defer z.mu.Unlock()
	z.points, z.policies = 0, 0
	z.unitary, z.segmented, z.exempt, z.unusual, z.plt, z.belowCurrent = 0, 0, 0, 0, 0, 0
	z.young = nil
}

func (z *xxxTally) lines() []string {
	if z == nil {
		return nil
	}
	z.mu.Lock()
	defer z.mu.Unlock()
	if z.points == 0 {
		return nil
	}
	out := []string{fmt.Sprintf("Model 830 (XXX): %d model points (%.2f policies) segmented: the segmented reserve binds throughout for %.2f policies, the unitary at some anniversary for %.2f, no unitary reserve (§6E/F) for %.2f; the §6D unusual cash value floor for %.2f; post-level term %.2f",
		z.points, z.policies, z.segmented, z.unitary, z.exempt, z.unusual, z.plt)}
	if z.belowCurrent > 0 {
		out = append(out, fmt.Sprintf("warning: Model 830: %.2f policies have a guaranteed post-level premium rate (post_level_term.guaranteed_art_premium_per_1000) below the current rate at some age", z.belowCurrent))
	}
	for _, b := range slices.Sorted(maps.Keys(z.young)) {
		a := z.young[b]
		out = append(out, fmt.Sprintf("Model 830 (XXX), band %s: mortality after the first segment for attained ages under %d uses the valuation table's ultimate rate at age %d, as the table has no ultimate rates below that age.", b, a, a))
	}
	return out
}

// xxxValues are a policy's Model 830 values.
type xxxValues struct {
	segs         []segment
	exempt       bool // no unitary reserve (§6E/F)
	unitaryBinds bool
	unusual      bool
	plt          bool
	belowCurrent bool
	// youngAge is the table's first ultimate age when a year after the
	// first segment is at an attained age below it (and takes its rate);
	// 0 otherwise.
	youngAge int
	// cands are the basic reserve's candidates (segmented, unitary, §6D),
	// each with its terminal reserves V (unfloored) and net premiums.
	cands []*lifeValues
	// D is the deficiency reserve at each anniversary; nil without.
	D  []float64
	st *stream
	// cost is each policy year's tabular cost (index y).
	cost     []float64
	section7 bool // UL secondary-guarantee path, not the direct term minimum
}

// errPLTNeedsGuaranteed refuses a post-level term record with no
// guaranteed post-level scale.
var errPLTNeedsGuaranteed = errors.New("post_level_term.guaranteed_art_premium_per_1000: a post-level term record (plt_to_age) is valued on the contract's guaranteed post-level premiums (Model 830), and the line's post_level_term block gives none")

// errPLTPreXXX refuses a post-level term record outside Model 830.
var errPLTPreXXX = errors.New("plt_to_age: post-level term is valued by us_stat under Model 830 only (a term band with model_830 true, issues from 2000-01-01)")

// segmentedPath reports whether a Model 830 policy needs the segmented
// valuation (otherwise it is the pre-XXX CRVM with the §6C minimum): more
// than one segment, a post-level phase, select_factors, or an unusual cash
// value, and no option that keeps the pre-XXX path (tabular_cost).
func (v *xxxValues) segmented() bool {
	return len(v.segs) > 1 || v.plt || v.unusual
}

// xxxMonthEnd values a Model 830 policy at the end of policy months
// 0..last: the basic reserve (the greatest candidate at each month-end,
// with the §6C minimum) and the deficiency reserve.
func xxxMonthEnd(mp *projection.ModelPoint, pb *usStatPolicyBasis, last int, end *assumptions.PolicyEndowment, cv issueCVs) (lifeMonthEnd, error) {
	o := pb.band.life
	if o.adjust.tabularCost || o.adjust.test1985 != nil {
		return floorPreXXX(mp, pb, last, end, cv)
	}
	v, err := xxxValuation(mp, pb, end, cv)
	if err != nil {
		return lifeMonthEnd{}, err
	}
	if !v.segmented() && o.xxx.selectFactors == nil {
		return floorPreXXX(mp, pb, last, end, cv)
	}
	if o.tm.claims == claimsAG32Third || o.tm.claims == claimsAG32Half {
		return lifeMonthEnd{}, fmt.Errorf("band %s: immediate_claims %s is not applied to a Model 830 segmented valuation (USL02_1 Phase 3); use none, half_year or i_over_delta", pb.band.name, o.tm.claims)
	}
	if !pb.xxxCounted {
		pb.xxx.add(mp, pb.band.name, v)
		pb.xxxCounted = true
	}
	tm := o.tm
	basic := make([]float64, last+1)
	var asset []float64 // the deferred premium asset of the candidate setting basic (the first on a tie)
	for i, c := range v.cands {
		me := tm.monthEnd(mp, c, v.st, last, pb.valuationRate)
		if i == 0 && me.asset != nil {
			asset = make([]float64, last+1)
		}
		for m, x := range me.reserve {
			if i == 0 || x > basic[m] {
				basic[m] = x
				if asset != nil {
					asset[m] = me.asset[m]
				}
			}
		}
	}
	out := lifeMonthEnd{reserve: basic, asset: asset}
	v.floor(mp, tm, basic)
	if v.D != nil {
		dl := &lifeValues{n: len(v.D) - 1, V: v.D, netYear: make([]float64, len(v.D)+1), yearFactor: v.cands[0].yearFactor, pvfb: v.cands[0].pvfb}
		d := tm.monthEnd(mp, dl, v.st, last, pb.valuationRate).reserve
		for m := range d {
			if m > v.st.K {
				d[m] = 0
			}
			basic[m] += d[m]
		}
		out.deficiency = d
	}
	return out, nil
}

// floorPreXXX is the pre-XXX CRVM of us_stat_life.go for a Model 830
// policy with one segment, with the §6C minimum on its basic reserve.
func floorPreXXX(mp *projection.ModelPoint, pb *usStatPolicyBasis, last int, end *assumptions.PolicyEndowment, cv issueCVs) (lifeMonthEnd, error) {
	lv, st, err := lifeValuationWith(mp, pb, end, cv)
	if err != nil {
		return lifeMonthEnd{}, err
	}
	if lv.heldAtZero() {
		pb.zeros.add(mp)
	}
	tm := pb.band.life.tm
	me := tm.monthEnd(mp, lv, st, last, pb.valuationRate)
	if lv.single {
		return me, nil
	}
	tbl, err := pb.band.life.tableFor(pb.band.table, pb.band.tableKey, mp.TableKey())
	if err != nil {
		return lifeMonthEnd{}, err
	}
	v := &xxxValues{st: st, cost: xxxTabularCosts(mp, tbl, st, lv, pb.section7), section7: pb.section7}
	basic := make([]float64, len(me.reserve))
	for m, r := range me.reserve {
		basic[m] = r
		if me.deficiency != nil {
			basic[m] -= me.deficiency[m]
		}
	}
	v.floor(mp, tm, basic)
	for m := range me.reserve {
		if me.deficiency != nil {
			basic[m] += me.deficiency[m]
		}
	}
	me.reserve = basic
	return me, nil
}

// tabularCosts is each policy year's tabular cost of insurance, the PV at
// the start of the year of its death benefits per survivor (index y, 1..n).
func tabularCosts(lv *lifeValues) []float64 {
	c := make([]float64, lv.n+1)
	for y := 1; y <= lv.n; y++ {
		c[y] = lv.pvfb[y-1] - lv.yearFactor[y]*lv.pvfb[y] // a pure endowment at n is in pvfb[n], not the cost
	}
	return c
}

// xxxTabularCosts applies Appendix A-830 ¶23's ultimate mortality from
// 2004 issues. Each year's cost is the value of its death benefits at the
// start of that year, with no endowment or later benefits.
func xxxTabularCosts(mp *projection.ModelPoint, tbl *assumptions.SelectUltimateTable, st *stream, lv *lifeValues, section7 bool) []float64 {
	if section7 || mp.IssueDate.Year() < 2004 {
		return tabularCosts(lv)
	}
	c := make([]float64, lv.n+1)
	for y := 1; y <= lv.n; y++ {
		a, end := 12*(y-1), min(12*y, st.K)
		q := tbl.Qx(mp.IssueAge+y-1-tbl.SelectPeriod, tbl.SelectPeriod+1)
		for k := end - 1; k >= a; k-- {
			d := uddQ(q, k-a)
			c[y] = d*st.db[k]*st.vDeath[k%12] + (1-d)*st.v*c[y]
		}
	}
	return c
}

// floor applies §6C's minimum before deficiency reserve. The mean method
// covers the balance of the policy year. Other timing methods cover the
// balance of the current paid-to period, capped at the policy anniversary.
func (v *xxxValues) floor(mp *projection.ModelPoint, tm usStatTiming, basic []float64) {
	period := coiPaidTo
	if v.section7 {
		period = coiLegacyPaidTo
	}
	if tm.convention == timingMean {
		period = coiPolicyYearBalance
		if v.section7 {
			period = coiHalfYear
		}
	}
	v.floorPeriod(mp, basic, period)
}

type coiFloorPeriod uint8

const (
	coiPaidTo coiFloorPeriod = iota
	coiLegacyPaidTo
	coiPolicyYearBalance
	coiHalfYear
)

// floorPeriod shares the floor calculation with VM-20 without imposing
// the direct reserve's timing convention on the term paid-to minimum.
func (v *xxxValues) floorPeriod(mp *projection.ModelPoint, basic []float64, period coiFloorPeriod) {
	K := v.st.K
	n := len(v.cost) - 1
	for m := range basic {
		if m > K {
			continue
		}
		y, a, s, openingPaid := floorPosition(mp, m, K, period == coiPaidTo || period == coiPolicyYearBalance)
		if y > n {
			continue
		}
		var share float64
		switch {
		case period == coiPolicyYearBalance:
			share = 1 - s
		case period == coiHalfYear:
			share = 0.5
		case s != 1:
			share = unearnedShare(mp, m, min(12*y, K), s, m == a || openingPaid)
		}
		if f := share * v.cost[y]; f > basic[m]+1e-12*math.Max(1, math.Abs(f)) {
			basic[m] = f
		}
		basic[m] = math.Max(0, basic[m])
	}
}

// floorPosition uses the next policy year's tabular cost at a paid
// opening anniversary. Projected anniversaries and unpaid openings
// remain on the expiring year and have no remaining cost at its end.
func floorPosition(mp *projection.ModelPoint, m, K int, honorPaid bool) (y, a int, s float64, openingPaid bool) {
	y, a, s = yearOf(m, K)
	openingPaid = honorPaid && m == mp.DurationMonths && mp.PaidMonths > m
	if openingPaid && s == 1 && m < K {
		y, a, s = y+1, m, 0
	}
	return
}

// model830ContractYears uses the contractual end of guaranteed cover for
// Model 830 §§4H(3), 4K(2). The mortality table can bound the reserve
// benefit stream, but it does not shorten that interest-rate guarantee.
// Without an explicit end, retain the original table-based fallback.
func model830ContractYears(mp *projection.ModelPoint, fallback int) int {
	months := mp.DeclaredCoverageMonths()
	if mp.Traditional.PLTToAge > 0 {
		months = (mp.Traditional.PLTToAge - mp.IssueAge) * 12
	}
	if mm := mp.MaturityMonths(); mm > 0 && (months < 0 || mm < months) {
		months = mm
	}
	if months < 0 {
		return fallback
	}
	return (months + 11) / 12
}

// termGuaranteeYears is the existing VM-20 §3.C.2.a.iii duration, to
// the end of guaranteed post-level term but bounded by the table.
func termGuaranteeYears(mp *projection.ModelPoint, table *assumptions.SelectUltimateTable, input string) (int, error) {
	if mp.Traditional.PLTToAge <= 0 {
		return guaranteeYears(mp, table, input)
	}
	mpX := *mp
	setGuaranteedTermEnd(&mpX)
	return guaranteeYears(&mpX, table, input)
}

// setGuaranteedTermEnd extends the valuation copy of a post-level policy
// to the guaranteed renewal age.
func setGuaranteedTermEnd(mp *projection.ModelPoint) {
	mp.Traditional.CoverageYears, mp.Traditional.CoverageToAge, mp.Traditional.PLTToAge = 0, mp.Traditional.PLTToAge, 0
}

// termSchedule is a term policy's guaranteed gross premium schedule to the
// end of all cover (guaranteedSchedule).
type termSchedule struct {
	mp  projection.ModelPoint // the policy to the end of all cover
	st  *stream               // its benefit stream on the band's table and rate
	tbl *assumptions.SelectUltimateTable
	// base is the annual values on st (no lapse); g and paying the
	// guaranteed gross premium of each policy year and whether one is due
	// (index y, 1..n).
	base   *lifeValues
	g      []float64
	paying []bool
	// plt is set for a post-level term record; belowCurrent when its
	// guaranteed post-level rate is below the current at some age.
	plt, belowCurrent bool
}

// guaranteedSchedule is a term policy's benefit stream and guaranteed gross
// premiums G_y to the end of all cover: the record's level premiums, then
// for a post-level term record the guaranteed ART scale,
// guaranteed_art_premium_per_1000(attained age) × face / 1,000 +
// guaranteed_art_policy_fee_annual, as an annual premium on the
// anniversary. Shared by Model 830 (xxxValuation) and the VM-20 net
// premium reserve (us_stat_vm20_npr.go).
func guaranteedSchedule(mp *projection.ModelPoint, pb *usStatPolicyBasis, end *assumptions.PolicyEndowment) (*termSchedule, error) {
	ts := &termSchedule{mp: *mp}
	var plt assumptions.PolicyPLT
	if mp.Traditional.PLTToAge > 0 {
		var ok bool
		if plt, ok = mp.PostLevelScales(); !ok {
			return nil, errors.New("plt_to_age: the projection set up no post-level phase for the record (post_level_term)")
		}
		if !plt.HasGuaranteed {
			return nil, errPLTNeedsGuaranteed
		}
		ts.plt = true
		setGuaranteedTermEnd(&ts.mp)
	}
	var err error
	if ts.st, ts.tbl, err = lifeScheduledStream(&ts.mp, pb, end); err != nil {
		return nil, err
	}
	base := annualValues(&ts.mp, ts.st)
	ts.base = base
	n := base.n
	// The guaranteed gross premiums by policy year.
	g := make([]float64, n+1)
	paying := make([]bool, n+1)
	copy(g, base.g)
	for y := 1; y <= n; y++ {
		paying[y] = base.w[y] != 0 || g[y] > 0
	}
	if ts.plt {
		levelYears := mp.CoverageMonths() / 12
		for y := levelYears + 1; y <= n; y++ {
			age := mp.IssueAge + y - 1
			r, ok := plt.GuaranteedART.Rate(age)
			if !ok {
				return nil, fmt.Errorf("post_level_term.guaranteed_art_premium_per_1000 covers ages %d-%d, but the post-level term runs to age %d", plt.GuaranteedART.StartAge, plt.GuaranteedART.EndAge(), mp.Traditional.PLTToAge-1)
			}
			g[y], paying[y] = r/1000*mp.Face+plt.GuaranteedFee, true
			if c, ok := plt.ART.Rate(age); ok && r < c {
				ts.belowCurrent = true
			}
		}
	}
	ts.g, ts.paying = g, paying
	return ts, nil
}

// xxxValuation works out a Model 830 policy's segments and candidates.
func xxxValuation(mp *projection.ModelPoint, pb *usStatPolicyBasis, end *assumptions.PolicyEndowment, cv issueCVs) (*xxxValues, error) {
	o := pb.band.life
	v := &xxxValues{section7: pb.section7}
	ts, err := guaranteedSchedule(mp, pb, end)
	if err != nil {
		return nil, err
	}
	v.plt, v.belowCurrent = ts.plt, ts.belowCurrent
	mpX, st, tbl, base, g, paying := &ts.mp, ts.st, ts.tbl, ts.base, ts.g, ts.paying
	n := base.n
	// Valuation rates: select (× select_factors) in the first segment,
	// ultimate after; the first segment's end on the select rates.
	x := mp.IssueAge
	sel := make([]float64, n+1)
	for y := 1; y <= n; y++ {
		sel[y] = tbl.Qx(x, y) * factorAt(o.xxx.selectFactors, y)
	}
	first := segmentByMortality(g, sel, n, o.xxx.adjust, !pb.section7)[0].to
	q := make([]float64, n+1)
	for y := 1; y <= n; y++ {
		q[y] = sel[y]
		if y > first {
			q[y] = tbl.Qx(x+y-1-tbl.SelectPeriod, tbl.SelectPeriod+1)
			if x+y-1-tbl.SelectPeriod < tbl.MinIssueAge { // below the table's first ultimate age: Qx reads that age's rate
				v.youngAge = tbl.MinIssueAge + tbl.SelectPeriod
			}
		}
	}
	v.segs = segmentByMortality(g, q, n, o.xxx.adjust, !pb.section7)
	first = v.segs[0].to
	// The stream and annual values on q.
	on := func(qa []float64) *lifeValues {
		s := *st
		s.q = make([]float64, st.K)
		for k := range s.q {
			s.q[k] = uddQ(qa[k/12+1], k%12)
		}
		lv := annualValues(mpX, &s)
		lv.setPremiums(append([]float64(nil), g...), paying)
		return lv
	}
	full := on(q)
	stQ := *st
	stQ.q = make([]float64, st.K)
	for k := range stQ.q {
		stQ.q[k] = uddQ(q[k/12+1], k%12)
	}
	v.st = &stQ
	v.cost = xxxTabularCosts(mpX, tbl, &stQ, full, pb.section7)
	cap19 := nineteenPayWL(mp.IssueAge+1, tbl, st)
	zeroNeg := o.zeroNegative(mp.IssueDate)
	crvm := o.method == methodCRVM

	// Segmented.
	subs := make([]*lifeValues, len(v.segs))
	for i, sg := range v.segs {
		subs[i] = full.sub(sg.from, sg.to, endowAt(full, sg.to), i == 0 && crvm, cap19, zeroNeg, 0)
	}
	seg := full.compose(v.segs, subs)
	v.cands = append(v.cands, seg)

	// Unitary, unless exempt (§6E/F).
	var cvs []float64
	if cv != nil {
		if cvs, err = cv(stQ.K); err != nil {
			return nil, fmt.Errorf("Model 830: cash values: %w", err)
		}
	}
	hasCV := false
	for _, c := range cvs {
		if c > 0 {
			hasCV = true
			break
		}
	}
	v.exempt = !hasCV && renewableExempt(v.segs, subs, g)
	var unit *lifeValues
	if !v.exempt {
		unit = full.sub(1, n, endowAt(full, n), crvm, cap19, zeroNeg, 0)
		v.cands = append(v.cands, unit)
	}

	// §6D unusual cash values.
	if hasCV && pb.hasNonforfeiture {
		csvAt := func(t int) float64 {
			if k := 12 * t; k < len(cvs) {
				return cvs[k]
			}
			return 0
		}
		var unusual []int
		for t := 1; t <= n; t++ {
			prev, cur := csvAt(t-1), csvAt(t)
			if cur-prev > 1.10*g[t]+1.10*pb.nonforfeitureRate*(prev+g[t])+1e-12 {
				unusual = append(unusual, t)
			}
		}
		if len(unusual) > 0 {
			v.unusual = true
			v.cands = append(v.cands, full.unusualFloor(unusual, csvAt, crvm, cap19, zeroNeg))
		}
	}

	// Which binds at the anniversaries.
	if unit != nil {
		for t := 0; t <= n; t++ {
			if unit.V[t] > seg.V[t]+1e-9 {
				v.unitaryBinds = true
				break
			}
		}
	}

	// §6B deficiency.
	if o.adjust.deficiency {
		qx := q
		if o.xxx.xFactors != nil {
			qx = append([]float64(nil), q...)
			for y := 1; y <= first; y++ {
				qx[y] *= factorAt(o.xxx.xFactors, y)
			}
		}
		onX := full
		if o.xxx.xFactors != nil {
			onX = on(qx)
		}
		xSubs := subs
		if onX != full {
			xSubs = append([]*lifeValues(nil), subs...)
			xSubs[0] = onX.sub(1, first, endowAt(onX, first), crvm, cap19, zeroNeg, 0)
		}
		var segA, unitA []float64
		if pb.section7 {
			// AG 38 values each secondary-guarantee window separately.
			// Preserve its existing segment-local Step 2 calculation.
			segA = make([]float64, n+1)
			for i, sg := range v.segs {
				s := xSubs[i]
				pv := s.shortfalls()
				for d := sg.from; d <= sg.to; d++ {
					j := d - sg.from + 1
					segA[d] = s.formulaV[j] + pv[j]
				}
				if i == 0 {
					segA[0] = s.formulaV[0] + pv[0]
				}
			}
		} else {
			segX, unitX := seg, unit
			if onX != full {
				segX = onX.compose(v.segs, xSubs)
				if unit != nil {
					unitX = onX.sub(1, n, endowAt(onX, n), crvm, cap19, zeroNeg, 0)
				}
			}
			segA = segX.cappedProspective()
			if unitX != nil {
				unitA = unitX.cappedProspective()
			}
		}
		v.D = make([]float64, n+1)
		for t := 0; t <= n; t++ {
			a, b := segA[t], seg.V[t]
			if unitA != nil && unit.V[t] > b+1e-9 { // a numerical tie takes the segmented basis (A-830 ¶22(a)(iii))
				a, b = unitA[t], unit.V[t]
			}
			for _, c := range v.cands {
				b = math.Max(b, c.V[t])
			}
			v.D[t] = math.Max(0, a-b)
		}
	}
	return v, nil
}

// cappedProspective values all future benefits less capped net premiums
// at each anniversary. On a composed basis the premium schedule retains
// each segment's own net premiums, but the calculation does not stop at
// the first segment boundary.
func (lv *lifeValues) cappedProspective() []float64 {
	a := make([]float64, lv.n+1)
	a[lv.n] = lv.pvfb[lv.n]
	pv := 0.0
	for t := lv.n - 1; t >= 0; t-- {
		pv = math.Min(lv.net(t+1), lv.g[t+1]) + lv.yearFactor[t+1]*pv
		a[t] = lv.pvfb[t] - pv
	}
	return a
}

// factorAt is a by-policy-year factor (1 past the vector; nil: 1).
func factorAt(f []float64, y int) float64 {
	if y-1 < len(f) {
		return f[y-1]
	}
	return 1
}

// endowAt is the pure endowment at the end of policy year to: the policy's
// at its end of cover, 0 within it.
func endowAt(lv *lifeValues, to int) float64 {
	if to == lv.n {
		return lv.pvfb[lv.n]
	}
	return 0
}

// sub is a stand-alone valuation of policy years from..to: their death
// benefits and a pure endowment endow at the end of year to, the gross
// premiums of those years as weights; with crvm the band's CRVM allowance
// (the AG XVII cap on the segment's mean death benefit of its years 2..10
// × cap19), otherwise net level; nsp is a net single premium held at the
// start (§6D(2)), taken off the PV of benefits before the net premiums.
// V (= formulaV) is unfloored.
func (lv *lifeValues) sub(from, to int, endow float64, crvm bool, cap19 float64, zeroNeg bool, nsp float64) *lifeValues {
	m := to - from + 1
	s, g, paying := lv.span(from, to, endow, nil)
	s.setPremiums(g, paying)
	W0 := s.pvWeights(0)
	switch {
	case W0 <= 0: // no premium in the years: the benefits' NSP
		s.netYear = make([]float64, m+1)
	case crvm && !s.single && nsp == 0:
		s.B = s.pvfb[0] - s.yearFactor[1]*s.pvfb[1]
		s.crvmAllowance(cap19, zeroNeg)
	default:
		s.single = false
		s.kappa = (s.pvfb[0] - nsp) / W0
	}
	s.single = false
	s.reserves()
	s.V = s.formulaV
	if nsp != 0 {
		s.V[0] = nsp
	}
	return s
}

// span is a stand-alone stream of policy years from..to of lv: their death
// benefits (each year's tabular cost) and a pure endowment endow at the end
// of year to, with each year's gross premium and whether one is due (index
// j, 1..to−from+1); the premium weights are not set. persist, when not nil,
// is the share of each policy year's survivors still in force at its end
// (index y of lv, 1..n: 1 − the year's lapse rate, the lapse taken at the
// end of the year after its deaths; the VM-20 net premium reserve's lapse,
// us_stat_vm20_npr.go); nil is no lapse. Shared by sub and the VM-20 net
// premium reserve.
func (lv *lifeValues) span(from, to int, endow float64, persist []float64) (s *lifeValues, g []float64, paying []bool) {
	m := to - from + 1
	s = &lifeValues{n: m, pvfb: make([]float64, m+1), w: make([]float64, m+2), yearFactor: make([]float64, m+1), dbStart: make([]float64, m+1)}
	g = make([]float64, m+1)
	paying = make([]bool, m+1)
	s.pvfb[m] = endow
	for j := m; j >= 1; j-- {
		y := from - 1 + j
		cost := lv.pvfb[y-1] - lv.yearFactor[y]*lv.pvfb[y]
		yf := lv.yearFactor[y]
		if persist != nil {
			yf *= persist[y]
		}
		s.yearFactor[j], s.dbStart[j] = yf, lv.dbStart[y]
		s.pvfb[j-1] = cost + yf*s.pvfb[j]
		g[j], paying[j] = lv.g[y], lv.w[y] != 0
	}
	return s, g, paying
}

// compose is the segmented reserve on the whole policy: each segment's
// terminal reserves and net premiums in its years (the reserve at a
// segment's start the previous segment's at its end, 0).
func (lv *lifeValues) compose(segs []segment, subs []*lifeValues) *lifeValues {
	n := lv.n
	c := &lifeValues{n: n, pvfb: lv.pvfb, yearFactor: lv.yearFactor, g: lv.g, w: lv.w, dbStart: lv.dbStart,
		V: make([]float64, n+1), netYear: make([]float64, n+1)}
	for i, sg := range segs {
		s := subs[i]
		if i == 0 {
			c.V[0] = s.V[0]
		}
		for d := sg.from; d <= sg.to; d++ {
			c.V[d] = s.V[d-sg.from+1]
			c.netYear[d] = s.net(d - sg.from + 1)
		}
	}
	c.formulaV = c.V
	return c
}

// renewableExempt reports §6E/F's exemption from the unitary reserve: every
// segment the same length (the last may be shorter), level premiums within
// each, and each segment's net premiums at or below its gross premiums.
func renewableExempt(segs []segment, subs []*lifeValues, g []float64) bool {
	n0 := segs[0].to - segs[0].from + 1
	for i, sg := range segs {
		if l := sg.to - sg.from + 1; l != n0 && !(i == len(segs)-1 && l < n0) {
			return false
		}
		for y := sg.from; y <= sg.to; y++ {
			if g[y] != g[sg.from] || subs[i].net(y-sg.from+1) > g[y]*(1+1e-12) {
				return false
			}
		}
	}
	return true
}

// unusualFloor is §6D's floor on the whole policy for unusual cash values
// in the years listed (ascending): before the first, the band's method on
// a term to it with a pure endowment of its cash value; after each, net
// level to the next (a pure endowment of its cash value) or the end of
// cover, the cash value at the unusual year a net single premium; at each
// unusual year its cash value.
func (lv *lifeValues) unusualFloor(unusual []int, csv func(int) float64, crvm bool, cap19 float64, zeroNeg bool) *lifeValues {
	n := lv.n
	c := &lifeValues{n: n, pvfb: lv.pvfb, yearFactor: lv.yearFactor, g: lv.g, w: lv.w, dbStart: lv.dbStart,
		V: make([]float64, n+1), netYear: make([]float64, n+1)}
	fill := func(s *lifeValues, from int) {
		for j := 0; j <= s.n; j++ {
			c.V[from-1+j] = s.V[j]
			if j >= 1 {
				c.netYear[from-1+j] = s.net(j)
			}
		}
	}
	m := unusual[0]
	fill(lv.sub(1, m, csv(m), crvm, cap19, zeroNeg, 0), 1)
	for i, u := range unusual {
		to, endow := n, endowAt(lv, n)
		if i+1 < len(unusual) {
			to, endow = unusual[i+1], csv(unusual[i+1])
		}
		if u < n {
			fill(lv.sub(u+1, to, endow, false, cap19, zeroNeg, csv(u)), u+1)
		}
		c.V[u] = csv(u)
	}
	c.formulaV = c.V
	return c
}
