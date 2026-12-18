// =============================================================================
// PRODUCT:            Whole life (including the participating base policy),
//
//	limited pay, endowment, preneed, term: the annual
//	adjustments on top of the us_stat life method's basic
//	reserve (us_stat_life.go).
//
// VALUATION BASIS:    SVL deficiency reserve; the 1985 endowment / excess
//
//	first-year premium test (CRVM with (A) reduced by 15% of
//	the excess, to the assumed ending date); the floor at the
//	cash value. On the valuation band's mortality and rate.
//
// REGULATORY REGIME:  US statutory: Standard Valuation Law (Model 820) §5B
//
//	(the 1985 test) and the SVL deficiency reserve (Maine
//	24-A §957 as the reading); AG I, AG IV; unvetted
//
// CONFIG:             a us_stat valuation-basis file's life bands, the band
//
//	options below (options:), each absent = off.
//
// STATUS:             First draft for actuarial review — see "Simplifications".
// =============================================================================
//
// Band options (options:, life products; USL01_3a):
//
//	deficiency:             svl
//	deficiency_net_premium: method (default) | tabular_cost (term only)
//	cash_value_floor:       true | false
//	endowment_test_1985:    {issued_from: <date> (default 1985-01-01),
//	                         cap_then_reduce: true | false (required)}
//
// The assembly order, per policy (us_stat_life.go, us_stat.go): the basic
// reserve and the 1985 test (annual) → the deficiency reserve (annual) →
// the reporting at month-ends (USL01_3b's timing conventions) → the floor
// at the cash value, compared at the month-end the value is reported.
//
// Deficiency (deficiency: svl; Appendix A L11, T3). With π_y the valuation
// net premium of policy year y (α in year 1 and β after under CRVM with
// level premiums, k × G_y under the uniform percentage, the net level
// premium under net_level) and G_y the year's gross premium (the sum of
// PremiumAt over its months), the reserve with G_y in place of π_y in each
// year where G_y < π_y is the formula reserve plus
// D_t = Σ_{y>t} max(0, π_y − G_y) × (survival and discount from t to the
// start of year y): with level premiums (β − G) × the annuity-due over the
// remaining deficient years. The minimum reserve is the greater of the
// reserve held and that one; the deficiency reserve (column
// deficiency_reserve_eom) is the excess, max(0, formula V_t + D_t − V_t),
// and reserve_eom = basic + deficiency. AG I ¶3: the recalculation is on
// the mortality and maximum valuation rate in effect at issue: the band's
// own table and the rate the band resolves for the policy's issue year
// (us_stat_basis.go resolve: a {formula: life_svl} band's calendar-year
// rate for the issue year), never the valuation date's; that is the basic
// reserve's basis, so the same stream values both.
//
// deficiency_net_premium: tabular_cost (YRT / attained-age premiums, T3):
// the valuation net premium of each year is its tabular cost (the PV at the
// start of the year of its death benefits), so the basic terminal reserve
// is 0, and a year whose guaranteed gross premium is below the cost is
// deficient by the shortfall. The guaranteed scale is the record's premium
// schedule over its cover (coverage_years ends it).
//
// The 1985 test (endowment_test_1985; Appendix A L6), CRVM only, for a
// policy issued on or after issued_from whose first-year gross premium G_1
// exceeds the second-year G_2: excess = G_1 − G_2; the assumed ending date
// T is the first anniversary whose cash value (the line's cash values from
// issue, projection.IssueCashValues: the contract's cash_values or the
// nonforfeiture minimum), plus at maturity the endowment benefit (§5B: the
// sum of any endowment benefit and any cash surrender value then
// available), exceeds the excess. Up to T the reserve is the greater of the normal CRVM reserve and a CRVM
// reserve recomputed on the benefits to T only (deaths in years 1..T and a
// pure endowment of the cash value at T), with (A) for that endowment (AG
// XXI ¶2's uniform percentage of the gross premiums from the first
// anniversary), the 19-pay cap of the normal reserve and (B), and (A)
// reduced by 15% of the excess: cap_then_reduce: true takes min((A), cap)
// − 15% × excess, false min((A) − 15% × excess, cap). Allowance = that −
// (B), negative taken as zero by the normal reserve's rule
// (negative_allowance); k_T = (PV benefits to T + allowance) / PV of the
// gross premiums to T; the recomputed reserve at t < T is the PV at t of
// the benefits to T less k_T × the PV at t of the gross premiums to T, and
// at T the cash value. After T the normal reserve.
//
// Cash value floor (cash_value_floor: true; L12): the reported reserve at
// each month-end is max(reserve, cash value per policy) (CashValueEOM, the
// line's cash values; 0 where it has none), per policy (seriatim); the
// excess is the detail column cash_value_floor_excess_eom.
//
// Sources (cited by section and paraphrased; the NAIC texts are
// copyrighted):
//   - AG I ¶3: a policy valued with gross premiums in place of the net (the
//     deficiency method) uses the maximum valuation rate and the mortality
//     basis in effect at its date of issue.
//   - AG I ¶2: the deficiency method is a change of valuation method, not
//     of the valuation standard.
//   - AG IV: for yearly renewable and other attained-age term (term valued
//     on the 1958 CSO, so only the oldest bands), the approved method holds
//     the reserves for the current period of level premiums, basic plus
//     deficiency, plus an additional reserve for future guaranteed periods:
//     the PV of the excess of test premiums over gross premiums, negative
//     excesses taken as zero. It is the primary text behind valuing an
//     attained-age scale with the tabular cost as the net premium. Its
//     unitary alternative is Model 830's unitary reserve (deferred with
//     XXX).
//   - Model 820 §5B (read in full 2026-11-02): for policies issued from a
//     state's date (a fill-in, "January 1, 19[ ]"; Texas: 1985-01-01) whose
//     first-year premium exceeds the second-year premium with no comparable
//     extra first-year benefit, and whose cash value plus endowment exceeds
//     the excess, the reserve to the assumed ending date is the greater of
//     the normal CRVM reserve and the CRVM reserve with (A) reduced by 15%
//     of the excess first-year premium, benefits and premiums after that
//     date ignored and the policy treated as an endowment of the cash value
//     there. The order of the cap and the reduction is not stated.
//   - Maine 24-A §957 (SVL deficiency reserve): where the gross premium is
//     below the valuation net premium, the minimum reserve is the greater of
//     the reserve held and the reserve with the gross premium in place of
//     the net in each deficient year.
//   - Model 830 §6C and VM-20: the reserve is not less than the cash value
//     (the floor is explicit only there).
//
// Simplifications to review:
//   - Annual curtate valuation, the basic reserve's (us_stat_life.go):
//     the deficiency is annual and reported at month-ends by the basic
//     reserve's timing.
//   - The deficiency reserve's basis is the basic reserve's (AG I ¶3: the
//     band's table and the issue year's rate); a band whose own rate is not
//     the minimum basis (a stronger reserve rate) is recalculated on the
//     band's rate, not on the minimum standard.
//   - deficiency_net_premium: tabular_cost values only the current period
//     of guaranteed premiums: AG IV's additional reserve for future
//     guaranteed level-premium periods (test premiums on the 1980 CSO with
//     ten-year select factors at 4.5%) is not built, and Model 830's
//     segmented and unitary reserves are deferred with XXX. The guaranteed
//     scale is the record's premium schedule to the end of its cover.
//   - The 1985 test assumes no comparable extra first-year benefit (no
//     input marks one); "excess first-year premium" is G_1 − G_2 (the
//     statute does not define it); cap_then_reduce has no default (L6: the
//     two orders give different reserves).
//   - The 1985 test's cash values are the line's, valued from issue; a line
//     with none (and no endowment by the end of cover) has no assumed
//     ending date, and the test does not apply.
//   - The 1985 test's negative allowance follows negative_allowance (zero
//     from 1987-01-01; literal before, which the appendix does not cover).
//   - The cash value floor is a seriatim comparison: practice for plain
//     CRVM, explicit only in Model 830 and VM-20 (L12, Medium). It is
//     compared at each month-end against the projection's cash value per
//     policy, after the deficiency reserve.
package reserves

import (
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// lifeAdjust are a life band's USL01_3a options.
type lifeAdjust struct {
	deficiency  bool // deficiency: svl
	tabularCost bool // deficiency_net_premium: tabular_cost
	floor       bool // cash_value_floor: true
	// test1985 is endowment_test_1985; nil when off.
	test1985 *endowmentTest1985
}

type endowmentTest1985 struct {
	issuedFrom    time.Time
	capThenReduce bool
}

// test1985Date is endowment_test_1985.issued_from's default: Texas's
// fill-in of Model 820 §5B's date.
var test1985Date = time.Date(1985, 1, 1, 0, 0, 0, 0, time.UTC)

const (
	deficiencySVL     = "svl"
	defNetMethod      = "method"
	defNetTabularCost = "tabular_cost"
)

// adjustOptionKeys are the options of this file (lifeOptionKeys has them).
var adjustOptionKeys = []string{"deficiency", "deficiency_net_premium", "cash_value_floor", "endowment_test_1985"}

// parseAdjust reads the USL01_3a options of a life band.
func (o *usStatLifeOptions) parseAdjust(key, product string, opts map[string]any) []error {
	var errs []error
	if v, ok := opts["deficiency"]; ok {
		s, _ := v.(string)
		if _, err := yamlx.Choice(key+".deficiency", s, deficiencySVL); err != nil {
			errs = append(errs, err)
		}
		o.adjust.deficiency = true
	}
	if v, ok := opts["deficiency_net_premium"]; ok {
		s, _ := v.(string)
		c, err := yamlx.Choice(key+".deficiency_net_premium", s, defNetMethod, defNetTabularCost)
		switch {
		case err != nil:
			errs = append(errs, err)
		case !o.adjust.deficiency:
			errs = append(errs, fmt.Errorf("%s.deficiency_net_premium: it reads the deficiency reserve's net premium; set deficiency: svl", key))
		case c == defNetTabularCost && !projection.ProductTakesTabularCost(product):
			errs = append(errs, fmt.Errorf("%s.deficiency_net_premium: tabular_cost is for yearly renewable and other attained-age term (AG IV, Model 830 §6F); product %s values its own net premiums (method)", key, product))
		}
		o.adjust.tabularCost = c == defNetTabularCost
	}
	if v, ok := opts["cash_value_floor"]; ok {
		b, isBool := v.(bool)
		if !isBool {
			errs = append(errs, yamlx.ChoiceError(key+".cash_value_floor", fmt.Sprint(v), "true", "false"))
		}
		o.adjust.floor = b
	}
	if v, ok := opts["endowment_test_1985"]; ok {
		t, err := parseTest1985(key+".endowment_test_1985", v)
		if err != nil {
			errs = append(errs, err)
		}
		if o.method == methodNetLevel {
			errs = append(errs, fmt.Errorf("%s.endowment_test_1985: the 1985 test (Model 820 §5B) modifies the CRVM expense allowance; method net_level has none", key))
		}
		o.adjust.test1985 = t
	}
	return errs
}

// parseTest1985 reads endowment_test_1985: {issued_from, cap_then_reduce}.
func parseTest1985(key string, v any) (*endowmentTest1985, error) {
	m, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%s: give {issued_from: <date>, cap_then_reduce: true | false}", key)
	}
	var errs []error
	for _, name := range sortedNames(m) {
		if name != "issued_from" && name != "cap_then_reduce" {
			errs = append(errs, fmt.Errorf("%s: unknown key %q (issued_from, cap_then_reduce)", key, name))
		}
	}
	t := &endowmentTest1985{issuedFrom: test1985Date}
	switch d := m["issued_from"].(type) {
	case nil:
	case time.Time:
		t.issuedFrom = d
	case string:
		pd, err := yamlx.ParseDate(d)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s.issued_from: %w", key, err))
		}
		t.issuedFrom = pd
	default:
		errs = append(errs, fmt.Errorf("%s.issued_from: %v is not a date (YYYY-MM-DD)", key, d))
	}
	c, isBool := m["cap_then_reduce"].(bool)
	if !isBool {
		errs = append(errs, yamlx.Missing(key+".cap_then_reduce",
			"true (the 15% reduction comes off (A) after the 19-pay cap) or false (before it): Model 820 §5B orders the reduction and the cap but does not say which comes first, so there is no default (Appendix A L6)"))
	}
	t.capThenReduce = c
	return t, errors.Join(errs...)
}

// columns reports whether a band sets an option that writes the adjustment
// columns.
func (a *lifeAdjust) columns() bool { return a.deficiency || a.floor }

// issueCVs gives the line's cash value per policy at the end of policy
// months 0..months from issue (projection.IssueCashValues.Values); nil when
// the caller has no source.
type issueCVs func(months int) ([]float64, error)

// adjust applies the band's annual adjustments to a policy's basic values:
// the 1985 test, then the deficiency reserve (lv.D).
func (lv *lifeValues) adjust(mp *projection.ModelPoint, st *stream, o *usStatLifeOptions, cv issueCVs) error {
	a := &o.adjust
	if a.tabularCost && !lv.single {
		lv.tabularCost()
	}
	if a.test1985 != nil && !lv.single && !mp.IssueDate.Before(a.test1985.issuedFrom) {
		if err := lv.test1985(mp, st, o, cv); err != nil {
			return err
		}
	}
	if a.deficiency {
		lv.deficiency()
	}
	return nil
}

// tabularCost sets each year's valuation net premium to its tabular cost,
// the PV at the start of the year of its death benefits, and the basic
// reserves from them (0 at each anniversary but a maturity).
func (lv *lifeValues) tabularCost() {
	lv.netYear = make([]float64, lv.n+1)
	for y := 1; y <= lv.n; y++ {
		lv.netYear[y] = lv.pvfb[y-1] - lv.yearFactor[y]*lv.pvfb[y]
	}
	lv.reserves()
}

// deficiency sets D_t, the deficiency reserve at each anniversary: the
// excess of the reserve with the gross premium in place of the net in each
// deficient year over the reserve held.
func (lv *lifeValues) deficiency() {
	lv.D = make([]float64, lv.n+1)
	if lv.single {
		return // no premium after issue: nothing is deficient
	}
	pv := lv.shortfalls()
	for t := lv.n - 1; t >= 0; t-- {
		lv.D[t] = math.Max(0, lv.formulaV[t]+pv[t]-lv.V[t])
	}
}

// shortfalls is the PV at each anniversary t (index t, 0..n) of the
// shortfalls of the net premiums over the gross premiums,
// Σ_{y>t} max(0, net_y − G_y) with survival and discount from t.
func (lv *lifeValues) shortfalls() []float64 {
	out := make([]float64, lv.n+1)
	pv := 0.0
	for t := lv.n - 1; t >= 0; t-- {
		pv = math.Max(0, lv.net(t+1)-lv.g[t+1]) + lv.yearFactor[t+1]*pv
		out[t] = pv
	}
	return out
}

// test1985 applies the 1985 endowment test (Model 820 §5B) to V.
func (lv *lifeValues) test1985(mp *projection.ModelPoint, st *stream, o *usStatLifeOptions, cv issueCVs) error {
	if lv.n < 2 {
		return nil
	}
	excess := lv.g[1] - lv.g[2]
	if excess <= 0 {
		return nil // the first-year premium does not exceed the second's
	}
	if cv == nil {
		return errors.New("endowment_test_1985 needs the line's cash values from issue, which this valuation has no source for")
	}
	cvs, err := cv(st.K)
	if err != nil {
		return fmt.Errorf("endowment_test_1985: cash values: %w", err)
	}
	at := func(t int) float64 {
		if k := 12 * t; k < len(cvs) {
			return cvs[k]
		}
		return 0
	}
	T, cvT := 0, 0.0
	for t := 1; t <= lv.n; t++ {
		c := at(t)
		if t == lv.n {
			c += st.endow // at maturity, the endowment benefit and the cash value then available
		}
		if c > excess {
			T, cvT = t, c
			break
		}
	}
	if T == 0 {
		return nil // no assumed ending date: the test does not apply
	}
	// E[t]: survival and discount from issue to anniversary t.
	E := make([]float64, T+1)
	E[0] = 1
	for t := 1; t <= T; t++ {
		E[t] = E[t-1] * lv.yearFactor[t]
	}
	// pvbTo is the PV at t (per survivor) of the benefits to T: the deaths
	// in years t+1..T and the cash value at T.
	pvbTo := func(t int) float64 {
		f := E[T] / E[t]
		return lv.pvfb[t] - f*lv.pvfb[T] + f*cvT
	}
	// wTo is the PV at t of the premium weights (the gross premiums) of
	// years t+1..T.
	wTo := func(t int) float64 {
		pv := 0.0
		for y := T; y > t; y-- {
			pv = lv.g[y] + lv.yearFactor[y]*pv
		}
		return pv
	}
	W0 := wTo(0)
	A := math.Inf(1)
	if r := W0 - lv.g[1]; r > 0 {
		A = (pvbTo(0) - lv.B) / r * lv.g[2]
	}
	red := 0.15 * excess
	var Ared float64
	if o.adjust.test1985.capThenReduce {
		Ared = math.Min(A, lv.cap) - red
	} else {
		Ared = math.Min(A-red, lv.cap)
	}
	allow := Ared - lv.B
	if allow < 0 && o.zeroNegative(mp.IssueDate) {
		allow = 0
	}
	k := (pvbTo(0) + allow) / W0
	lv.ending, lv.recalc = T, make([]float64, T+1)
	for t := 1; t <= T; t++ {
		r := cvT
		if t < T {
			r = pvbTo(t) - k*wTo(t)
		}
		lv.recalc[t] = r
		lv.V[t] = math.Max(lv.V[t], r)
	}
	return nil
}

// floorAtCashValue is the reserve per policy held against the cash value
// per policy cv: max(reserve, cv), and the floor's excess.
func floorAtCashValue(reserve, cv float64) (held, excess float64) {
	if cv > reserve {
		return cv, cv - reserve
	}
	return reserve, 0
}
