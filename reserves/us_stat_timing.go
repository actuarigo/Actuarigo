// =============================================================================
// PRODUCT:            Whole life, limited pay, endowment, preneed, term: the
//
//	life products of the us_stat method (us_stat_life.go).
//
// VALUATION BASIS:    Reserve timing conventions on the net premium (CRVM or
//
//	net level) reserve: how the annual terminal reserves are
//	reported at each month-end; the deferred premium asset;
//	immediate payment of claims.
//
// REGULATORY REGIME:  US statutory (NAIC): immediate claims on AG XXXII (and
//
//	AG XVIII for the whole-basis scaling); the month-end
//	conventions and the deferred premium asset are
//	annual-statement practice, not a primary text; unvetted
//
// CONFIG:             a us_stat valuation-basis file's life band options:
//
//	timing, deferred_premium_asset, immediate_claims.
//
// STATUS:             First draft for actuarial review — see "Simplifications".
// =============================================================================
//
// Band options (options:, life products; USL01_3b):
//
//	timing: terminal_interpolated | terminal_interpolated_plus_unearned (default) |
//	        mean
//	deferred_premium_asset: true | false (default false; true with timing: mean only)
//	immediate_claims: none (default) | ag32_third | ag32_half | half_year | i_over_delta
//	        (any but none only with death_benefit_timing: end_of_policy_year)
//
// The month-end reported for policy month m (m = 1, 2, …; 0 is the issue
// date) falls in policy year y = ⌈m/12⌉ (y = 1 at the issue date), whose
// fraction elapsed is s = (m − 12(y−1)) / the year's months (12, or fewer in
// a last part year). V_t are the terminal reserves (held at 0), P_y the
// valuation net premium of policy year y (α in year 1 under CRVM, β or
// k × G_y after it), valued as paid annually on the anniversary:
//
//   - terminal_interpolated: (1 − s) V_{y−1} + s V_y, V_t exactly at month
//     12t (USL01_2a's convention).
//   - terminal_interpolated_plus_unearned (the default): that plus the
//     unearned part of the net premium instalment paid, u P_y, u being the
//     months left in the current modal period after the month-end ÷ 12
//     (the record's premium mode, ModelPoint.PremiumDue): an annual payer's
//     1 − s, a monthly payer's 0, a quarterly payer's 2/12, 1/12, 0 through
//     each quarter. Where no instalment falls due later in the policy year,
//     u is 1 − s (an annual payer's, a part last year included).
//   - mean: ½ (V_{y−1} + P_y + V_y), the same at every month-end of policy
//     year y (months 12(y−1)+1 … 12y), held per policy in force at the
//     month-end like every other convention.
//   - The mid-terminal arithmetic, ½ (V_{y−1} + V_y) at every month-end
//     of policy year y, is retained for tests. Basis loading refuses this
//     convention until the accompanying unearned premium reserve is built.
//
// deferred_premium_asset (mean only): the net premiums of policy year y not
// yet due at the month-end, (instalments not yet due / instalments due in
// the year) × P_y, an instalment due at policy month k (the start of month
// k + 1) counting as paid at month-ends after k; per policy in force at the
// month-end, like the mean reserve. Its own output column
// (deferred_premium_asset_eom); reserve_eom stays the mean reserve and the
// statements do not net it (the product backlog).
//
// immediate_claims:
//
//   - ag32_third, ag32_half (AG XXXII Text II): the death portion of the
//     curtate reserve reported at the month-end is increased by one third
//     (× (1 + i/3), claims paid immediately on proof of death) or one half
//     (× (1 + i/2), interest from the date of death) of a year's valuation
//     interest. (A), (B), the cap and the net premiums stay the curtate
//     ones. The death portion of V_t is V_t × (1 − PVE_t / PVFB_t), PVE_t
//     being the PV of the pure endowment (maturity, endowment, return of
//     premium at expiry): the future net premiums are split between the two
//     portions in proportion to the PVs of their benefits. Whole life and
//     term have no pure endowment: the whole reserve is the death portion.
//     The death portion of a month-end value is the timing convention
//     applied to the death portions of V_{y−1} and V_y, with the death share
//     (1 − PVE_{y−1} / PVFB_{y−1}) of P_y where the convention adds P_y.
//   - half_year, i_over_delta (AG XXXII Text I's semi-continuous provision;
//     AG XVIII lets (A) − (B) be computed on the same basis): every death
//     benefit is valued × (1 + i)^½ or × i/δ, so (A), (B), the 19-pay cap
//     and the reserve all scale (the whole CRVM); a pure endowment is not
//     scaled.
//
// Sources (cited by section and paraphrased; the NAIC texts are
// copyrighted):
//   - AG XXXII Text I: a fully continuous basis, or a semi-continuous one
//     whose death portion reflects about half a year's interest, is adequate
//     provision for immediate payment of claims.
//   - AG XXXII Text II: where basic reserves are curtate with no provision,
//     (1) no adjustment is needed for a contract paying at the end of the
//     policy year of death; (2) for payment immediately on proof of death,
//     the death portion of the curtate reserve is increased by one third of
//     a year's valuation interest; (3) where interest accrues from the date
//     of death, by one half. The curtate reserve may be split into death and
//     pure endowment portions by approximation.
//   - AG XXXII Text III: an insurer paying interest earlier than its
//     contracts require must reflect it (not modelled: a user's choice of
//     ag32_half).
//   - AG XVIII: on a semi-continuous, fully continuous or discounted
//     continuous basis, (A) − (B) may be computed on the same basis.
//   - AG XXXII's background names the deferred and uncollected premium items
//     as annual statement (Exhibit 8) practice: the only text read for the
//     mean reserve and the deferred premium asset.
//
// Simplifications to review:
//   - The month-end conventions (terminal_interpolated with or without
//     unearned premium, mean) and the deferred premium asset
//     are annual-statement practice, not a read primary text; none is
//     presented as required. Linear interpolation ignores the interest and
//     mortality inside the year.
//   - Net premiums are valued as paid annually on the anniversary (the
//     annual-premium assumption of the mean reserve), whatever the premium
//     mode: the reserve is. The modal adjustments are the unearned premium
//     addition (the unearned part of the instalment paid) and the deferred
//     premium asset.
//   - The mean reserve and the deferred premium asset are held per policy
//     in force at each month-end (USL02_1 1b; they were held per policy in
//     force at the start of the policy year before).
//   - At the issue date (month 0) the mean and mid-terminal reserves are
//     policy year 1's, and the unearned premium is the first instalment's
//     share of P_1 (the whole of P_1 for an annual payer); the deferred
//     premium asset there is all of P_1 (no instalment counts as paid at
//     month-end 0).
//   - Single premium: the reserve at issue is the net single premium, so no
//     net premium is added (P_y = 0).
//   - The deferred premium asset is not limited where the gross premium is
//     below the net (the annual statement's limit) and is not apportionable
//     (no refund of premium at death is assumed).
//   - The AG XXXII Text II split of an endowment is in proportion to the PVs
//     of the benefits (an approximation the text allows); another split gives
//     other endowment values. Past the table's end the reported face is not
//     adjusted.
//   - The whole-basis factor ((1 + i)^½ or i/δ) is a convention; AG XXXII
//     Text I says only "about half a year's interest".
//   - immediate_claims is refused with death_benefit_timing mid_month or
//     end_of_month: those timings already value deaths within the year.
package reserves

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

const (
	timingInterpolated         = "terminal_interpolated"
	timingInterpolatedUnearned = "terminal_interpolated_plus_unearned"
	timingMean                 = "mean"
	timingMidTerminal          = "mid_terminal"

	claimsNone       = "none"
	claimsAG32Third  = "ag32_third"
	claimsAG32Half   = "ag32_half"
	claimsHalfYear   = "half_year"
	claimsIOverDelta = "i_over_delta"
)

// timingOptionKeys are the band options this file reads.
var timingOptionKeys = []string{"timing", "deferred_premium_asset", "immediate_claims"}

// usStatTiming is a life band's timing options.
type usStatTiming struct {
	convention    string // timing
	deferredAsset bool   // deferred_premium_asset
	claims        string // immediate_claims
}

// parseTiming reads the timing options into o.tm (o.timing, the death
// benefit timing, already read).
func (o *usStatLifeOptions) parseTiming(key string, opts map[string]any) []error {
	var errs []error
	o.tm = usStatTiming{convention: timingInterpolatedUnearned, claims: claimsNone}
	choice := func(k string, allowed ...string) string {
		v, ok := opts[k]
		if !ok {
			return ""
		}
		str, isStr := v.(string)
		if !isStr {
			errs = append(errs, yamlx.ChoiceError(key+"."+k, fmt.Sprint(v), allowed...))
			return ""
		}
		c, err := yamlx.Choice(key+"."+k, str, allowed...)
		if err != nil {
			errs = append(errs, err)
		}
		return c
	}
	if raw, ok := opts["timing"].(string); ok && strings.EqualFold(strings.TrimSpace(raw), timingMidTerminal) {
		errs = append(errs, fmt.Errorf("The mid-terminal reserve is not offered until its unearned premium reserve is built. Use the interpolated terminal reserve with unearned premium, or the mean reserve."))
	} else if c := choice("timing", timingInterpolated, timingInterpolatedUnearned, timingMean); c != "" {
		o.tm.convention = c
	}
	if c := choice("immediate_claims", claimsNone, claimsAG32Third, claimsAG32Half, claimsHalfYear, claimsIOverDelta); c != "" {
		o.tm.claims = c
	}
	if v, ok := opts["deferred_premium_asset"]; ok {
		b, isBool := v.(bool)
		if !isBool {
			errs = append(errs, fmt.Errorf("%s.deferred_premium_asset: %v is not true or false", key, v))
		}
		o.tm.deferredAsset = b
	}
	if o.tm.deferredAsset && o.tm.convention != timingMean {
		errs = append(errs, fmt.Errorf("%s.deferred_premium_asset: true is for timing: mean only (the asset offsets the mean reserve's annual-premium assumption); timing is %s", key, o.tm.convention))
	}
	if o.tm.claims != claimsNone && o.timing != deathEndOfYear {
		errs = append(errs, fmt.Errorf("%s.immediate_claims: %s adjusts a curtate reserve (AG XXXII) and needs death_benefit_timing: end_of_policy_year; death_benefit_timing %s already values deaths within the year",
			key, o.tm.claims, o.timing))
	}
	return errs
}

// claimsFactor is the immediate claims factor at the valuation rate i:
// (1+i)^½, i/δ, 1 + i/3 or 1 + i/2; 1 for none.
func (tm usStatTiming) claimsFactor(i float64) float64 {
	switch tm.claims {
	case claimsHalfYear:
		return math.Sqrt(1 + i)
	case claimsIOverDelta:
		if i == 0 {
			return 1
		}
		return i / math.Log1p(i)
	case claimsAG32Third:
		return 1 + i/3
	case claimsAG32Half:
		return 1 + i/2
	}
	return 1
}

// wholeBasis reports whether the claims option scales the whole CRVM (the
// death benefit valued × the factor throughout).
func (tm usStatTiming) wholeBasis() bool {
	return tm.claims == claimsHalfYear || tm.claims == claimsIOverDelta
}

// scaleDeaths values every death benefit of st × the whole-basis factor
// (half_year, i_over_delta) at the valuation rate i: (A), (B), the 19-pay
// cap and the reserve all read the death discount vDeath. Nothing for the
// other options.
func (tm usStatTiming) scaleDeaths(st *stream, i float64) {
	if !tm.wholeBasis() {
		return
	}
	f := tm.claimsFactor(i)
	for j := range st.vDeath {
		st.vDeath[j] *= f
	}
}

// lifeMonthEnd is a policy's month-end values at policy months 0..last.
type lifeMonthEnd struct {
	pua        []float64 // net single premium per unit addition, on the base band (us_stat_par.go)
	reserve    []float64 // the reserve per policy, the deficiency reserve included
	deficiency []float64 // the deficiency reserve per policy (us_stat_life_adjust.go); nil without
	asset      []float64 // the deferred premium asset per policy; nil without
}

// monthEnd reports the policy's annual values at each month-end under the
// band's timing convention and immediate claims option. The basic reserve
// takes the convention (and the AG XXXII adjustment); a deficiency reserve
// (USL01_3a, lv.D) takes the same convention without a net premium term
// (its net premium, the shortfall, is not a premium received) and no
// immediate claims adjustment, and is added to the reported reserve. The
// cash value floor is applied after, at the month-end (us_stat.go).
func (tm usStatTiming) monthEnd(mp *projection.ModelPoint, lv *lifeValues, st *stream, last int, i float64) lifeMonthEnd {
	var out lifeMonthEnd
	ag32 := tm.claims == claimsAG32Third || tm.claims == claimsAG32Half
	if tm.convention == timingInterpolated && !ag32 { // USL01_2a's convention, with 3a's deficiency
		if lv.D == nil {
			out.reserve = monthlyValues(mp, st, lv.V, last, true)
			return out
		}
		total := make([]float64, len(lv.V))
		for t := range total {
			total[t] = lv.V[t] + lv.D[t]
		}
		out.reserve, out.deficiency = monthlyValues(mp, st, total, last, true), monthlyValues(mp, st, lv.D, last, false)
		return out
	}
	K := st.K
	ones := func(int) float64 { return 1 }
	var death []float64
	var share func(int) float64
	if ag32 {
		death, share = deathPortions(lv)
	}
	f := tm.claimsFactor(i)
	none := func(int) float64 { return 0 }
	if lv.D != nil {
		out.deficiency = make([]float64, last+1)
	}
	out.reserve = make([]float64, last+1)
	for m := range out.reserve {
		var r float64
		switch {
		case m > K:
			if st.tableEnd {
				out.reserve[m] = st.faceAt(mp, m)
			}
			continue
		case tm.convention == timingInterpolated:
			r = terminalInterpolatedAt(lv.V, m, K)
			if lv.D != nil {
				out.deficiency[m] = terminalInterpolatedAt(lv.D, m, K)
			}
		default:
			r = tm.at(mp, lv, lv.V, ones, m, K)
			if lv.D != nil {
				out.deficiency[m] = tm.at(mp, lv, lv.D, none, m, K)
			}
		}
		if ag32 {
			var d float64
			if tm.convention == timingInterpolated {
				d = terminalInterpolatedAt(death, m, K)
			} else {
				d = tm.at(mp, lv, death, share, m, K)
			}
			r += (f - 1) * d
		}
		if lv.D != nil {
			r += out.deficiency[m]
		}
		out.reserve[m] = r
	}
	if tm.deferredAsset {
		out.asset = deferredPremiumAsset(mp, lv, K, last)
	}
	return out
}

// yearOf is the policy year y of month-end m (1 at the issue date), the
// months before it (12(y−1)) and the fraction of the year elapsed at m.
func yearOf(m, K int) (y, a int, s float64) {
	y = max(1, (m+11)/12)
	a = 12 * (y - 1)
	s = float64(m-a) / float64(min(12*y, K)-a)
	return y, a, s
}

// terminalInterpolatedAt is 2a's interpolation of the terminal values x at
// month-end m ≤ K: x_t exactly at 12t and at K.
func terminalInterpolatedAt(x []float64, m, K int) float64 {
	if m == K {
		return x[len(x)-1]
	}
	t := m / 12
	next := min(12*(t+1), K)
	frac := float64(m-12*t) / float64(next-12*t)
	return x[t] + frac*(x[t+1]-x[t])
}

// at is the timing convention (other than terminal_interpolated) at
// month-end m ≤ K on the terminal values x, with share(y−1) of the year's
// net premium where the convention adds it.
func (tm usStatTiming) at(mp *projection.ModelPoint, lv *lifeValues, x []float64, share func(int) float64, m, K int) float64 {
	y, a, s := yearOf(m, K)
	p := 0.0
	if !lv.single {
		p = lv.net(y) * share(y-1)
	}
	switch tm.convention {
	case timingInterpolatedUnearned:
		if s == 1 {
			return x[y]
		}
		return (1-s)*x[y-1] + s*x[y] + unearnedShare(mp, m, a, min(12*y, K), s)*p
	case timingMean:
		return (x[y-1] + p + x[y]) / 2
	default: // mid_terminal
		return (x[y-1] + x[y]) / 2
	}
}

// unearnedShare is the unearned part of the year's net premium at month-end
// m of the policy year running from policy month a to end, s of it
// elapsed: the months from m to the next instalment due in the year ÷ 12
// (at the issue date, m = 0, to the second instalment: the first one's
// share), or 1 − s when no instalment falls due later in the year (an
// annual payer's, today's rule).
func unearnedShare(mp *projection.ModelPoint, m, a, end int, s float64) float64 {
	from := m
	if m == a { // the issue date: the first instalment is paid
		from = m + 1
	}
	for k := from; k < end; k++ {
		if mp.PremiumDue(k) {
			return float64(k-m) / 12
		}
	}
	return 1 - s
}

// deathPortions are the death portions of the terminal reserves V_t
// (AG XXXII Text II): V_t × (1 − PVE_t / PVFB_t), PVE_t the PV at t of the
// pure endowment at the end of cover, and the death share of the future net
// premiums at t (the same ratio).
func deathPortions(lv *lifeValues) ([]float64, func(int) float64) {
	ds := make([]float64, lv.n+1)
	pve := lv.pvfb[lv.n] // the pure endowment (maturity, endowment, return of premium) at n
	for t := lv.n; t >= 0; t-- {
		switch {
		case lv.pvfb[t] > 0:
			ds[t] = (lv.pvfb[t] - pve) / lv.pvfb[t]
		case pve > 0:
			ds[t] = 0
		default:
			ds[t] = 1
		}
		if t > 0 {
			pve *= lv.yearFactor[t]
		}
	}
	d := make([]float64, lv.n+1)
	for t, v := range lv.V {
		d[t] = v * ds[t]
	}
	return d, func(t int) float64 { return ds[t] }
}

// deferredPremiumAsset is the deferred premium asset per policy at
// month-ends 0..last: (instalments not yet due / instalments due in the
// year) × the year's net premium; 0 after the end of cover.
func deferredPremiumAsset(mp *projection.ModelPoint, lv *lifeValues, K, last int) []float64 {
	out := make([]float64, last+1)
	if lv.single {
		return out
	}
	for m := range out[:min(K, last)+1] {
		y, a, _ := yearOf(m, K)
		due, paid := 0, 0
		for k := a; k < min(12*y, K); k++ {
			if mp.PremiumDue(k) {
				due++
				if k < m {
					paid++
				}
			}
		}
		if due > 0 {
			out[m] = float64(due-paid) / float64(due) * lv.net(y)
		}
	}
	return out
}

// isTimingKey reports whether k is a timing option.
func isTimingKey(k string) bool { return slices.Contains(timingOptionKeys, k) }
