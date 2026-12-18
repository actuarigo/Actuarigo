package reserves

// The Model 585 (universal life CRVM) arithmetic of us_stat_ul.go, on
// annual vectors: the guaranteed fund roll, the guaranteed maturity
// premium and fund, the issue-date quantities and the reserve at an
// anniversary (Appendix A U0–U3). The method, its sources and its
// simplifications are in us_stat_ul.go's header.

import (
	"errors"
	"fmt"
	"math"
	"slices"

	"github.com/actuarigo/actuarigo/internal/numeric"
	"github.com/actuarigo/actuarigo/projection"
)

// ul585Roll is one policy year of the guaranteed fund: the fund at the
// end of policy year t+1 (t from 0) from fund av at its start with premium
// prem paid then.
type ul585Roll func(av, prem float64, t int) float64

// ul585ChargeBenefit gives the guaranteed fund after interest and the cost
// of insurance, from the fund after other charges and the corridor benefit.
type ul585ChargeBenefit func(available, corridorBenefit, q, i float64) float64

// ul585Guaranteed is a policy's guaranteed basis, by policy year from
// issue (index t = 0 the first): the guaranteed cost of insurance rate as
// an annual probability q, the guaranteed minimum credited rate i, the
// maximum premium load, the maximum annual charges (policy fee and per
// 1,000 of face, as an amount a year) and the maximum share of the fund a
// year; f the specified amount. A vector shorter than the
// years repeats its last value; empty is 0. credit, when set, is the
// credited rate by policy year in place of i (a credit per year or term:
// an indexed account's floor plus its accumulated option cost in the year
// its term ends, us_stat_iul.go); empty is i in every year.
type ul585Guaranteed struct {
	q      []float64
	i      float64
	credit []float64
	load   []float64
	// split, when set, is the maximum premium load split at the record's
	// target premium (each part's maximum, or its current rate where the
	// contract gives none) in place of load: the engine's split
	// (projection.TargetCommissions.YearAmount) on the year's premium.
	split      *projection.TargetCommissions
	fee        []float64
	pctAV      float64
	f          float64
	increasing bool      // the specified amount plus the fund
	corridor   []float64 // factor at the start of each policy year
}

// yearAt is v's value for policy year index t: its last past its end, 0
// when empty.
func yearAt(v []float64, t int) float64 {
	switch {
	case len(v) == 0:
		return 0
	case t < len(v):
		return v[t]
	}
	return v[len(v)-1]
}

// roll is the guaranteed fund over policy year t+1 (Appendix A's
// convention): the premium less its load and the year's charges at the
// start, the cost of insurance using the death benefit option and
// starting fund corridor, and interest at the end.
func (g *ul585Guaranteed) roll(av, prem float64, t int) float64 {
	benefit := g.levelChargeBenefit
	if g.increasing {
		benefit = g.increasingChargeBenefit
	}
	return g.rollWithBenefit(av, prem, t, benefit)
}

func (g *ul585Guaranteed) rollWithBenefit(av, prem float64, t int, benefit ul585ChargeBenefit) float64 {
	a := av + prem*(1-yearAt(g.load, t)) - yearAt(g.fee, t)
	if g.split != nil {
		a = av + prem - g.split.YearAmount(t+1, prem) - yearAt(g.fee, t)
	}
	a -= g.pctAV * math.Max(a, 0)
	var corridorBenefit float64
	if factor := yearAt(g.corridor, t); factor > 1 {
		corridorBenefit = factor * av
	}
	return benefit(a, corridorBenefit, g.q[t], g.rate(t))
}

func (g *ul585Guaranteed) levelChargeBenefit(a, corridorBenefit, q, i float64) float64 {
	db := g.f
	if corridorBenefit > db {
		db = corridorBenefit
	}
	return ul585AfterCOI(a, db, q, i)
}

// Option B's discounted end-of-year fund cancels the fund used to
// measure the amount at risk, leaving COI of q × face payable at year end.
// That holds while the year-end fund is not negative; below zero the
// benefit is the face alone (benefit), so the amount at risk is the face
// less the negative fund and the level-benefit charge on the face applies.
// A binding corridor can require a larger charge. At q = 1 the charge is
// the whole face, the formula's limit (no division by 1 - q here).
func (g *ul585Guaranteed) increasingChargeBenefit(a, corridorBenefit, q, i float64) float64 {
	end := a*(1+i) - q*g.f
	if end < 0 && q < 1 {
		end = ul585AfterCOI(a, g.f, q, i)
	}
	if corridorBenefit > g.f+math.Max(0, end) {
		end = math.Min(end, ul585AfterCOI(a, corridorBenefit, q, i))
	}
	return end
}

func ul585AfterCOI(a, db, q, i float64) float64 {
	if q >= 1 || a*(1+i) >= db {
		return a * (1 + i)
	}
	coi := q * (db/(1+i) - a) / (1 - q)
	return (a - coi) * (1 + i)
}

// rate is the guaranteed credited rate of policy year t+1: credit's, else
// the flat rate i.
func (g *ul585Guaranteed) rate(t int) float64 {
	if len(g.credit) == 0 {
		return g.i
	}
	return yearAt(g.credit, t)
}

// benefit applies the year's corridor factor to the existing year-end
// guaranteed benefit fund; roll applies that factor to its starting fund.
func (g *ul585Guaranteed) benefit(fund float64, t int) float64 {
	db := math.Max(g.f, fund)
	if g.increasing {
		db = g.f + math.Max(0, fund)
	}
	if len(g.corridor) > 0 {
		db = math.Max(db, yearAt(g.corridor, t)*fund)
	}
	return db
}

// ul585Issue is a policy's issue-date Model 585 quantities: the
// guaranteed maturity premium gmp and fund gmf (gmf[t] at the end of policy
// year t, gmf[0] = 0), the PV at issue of the benefits guaranteed with gmp
// paid (pvfb0), the annuity-due at issue (ax), the expense allowance (ea)
// and the valuation net premium (vnp), on the valuation rates of death vq
// (by policy year from issue) and rate vi, over n policy years to the
// maturity age; fixed is set for a fixed-premium policy (r = 1).
type ul585Issue struct {
	n                  int
	f                  float64
	deathBenefit       func(fund float64, t int) float64
	increasing         bool
	roll               ul585Roll
	vq                 []float64
	vi                 float64
	gmp                float64
	gmf                []float64
	pvfb0, ax, ea, vnp float64
	fixed              bool
	// claims scales every death benefit (1: deaths at the end of the year;
	// the VM-20 NPR's i/δ, us_stat_vm20_ulsg.go).
	claims float64
	// balance, when set, is the unamortized expense allowance per policy at
	// the end of policy year t (axt the annuity-due there, r the funding
	// ratio) in place of Model 585's r × ea × ä_t / ä_0; noAlt drops §5B's
	// alternative minimum (both the VM-20 NPR's, 3.B.5.d).
	balance func(t int, axt float64) float64
	noAlt   bool
	// premiums, when set, is a fixed-premium policy's guaranteed maturity
	// premium by policy year (index t from 0) over its premium-paying
	// period, its length, none after (newUL585IssueSchedule); nil is gmp in
	// every year to maturity.
	premiums []float64
}

// increasingBenefit is the fund-dependent benefit for callers that preserve
// their existing level-benefit convention.
func (u *ul585Issue) increasingBenefit() func(float64, int) float64 {
	if u.increasing {
		return u.deathBenefit
	}
	return nil
}

// premium is the premium paid at the start of policy year t+1 (t from 0)
// on a projection paying prem: the schedule's, when the policy has one.
func (u *ul585Issue) premium(t int, prem float64) float64 {
	switch {
	case u.premiums == nil:
		return prem
	case t < len(u.premiums):
		return u.premiums[t]
	}
	return 0
}

// payEnd is the end of the premium-paying period, in policy years from
// issue: the annuities of §5A run to it (the highest attained age at which
// a premium may be paid).
func (u *ul585Issue) payEnd() int {
	if u.premiums == nil {
		return u.n
	}
	return min(len(u.premiums), u.n)
}

// project is the guaranteed fund from av0 at duration t0 to n, with a
// premium of prem at the start of each year (the schedule's, when the
// policy has one): path[k] at duration t0 + k.
func (u *ul585Issue) project(av0 float64, t0 int, prem float64) []float64 {
	path := make([]float64, u.n-t0+1)
	path[0] = av0
	for t := t0; t < u.n; t++ {
		path[t-t0+1] = u.roll(path[t-t0], u.premium(t, prem), t)
	}
	return path
}

// benefits is the PV at duration t, on the valuation basis, of the
// benefits guaranteed when the fund s at t is projected on the guaranteed
// basis with the guaranteed maturity premium paid: the option's death
// benefit with the corridor applied to the year-end fund, and the fund at
// maturity to survivors.
func (u *ul585Issue) benefits(s float64, t int) float64 {
	path := u.project(s, t, u.gmp)
	pv, p, d := u.basis().deaths(t, u.n, func(k int) float64 {
		if u.deathBenefit != nil {
			return u.deathBenefit(path[k-t+1], k)
		}
		return math.Max(u.f, path[k-t+1])
	})
	return pv + p*d*path[u.n-t]
}

// annuity is the annuity-due at duration t to the end of the
// premium-paying period (maturity without a schedule) on the valuation
// basis.
func (u *ul585Issue) annuity(t int) float64 { return u.basis().annuity(t, u.payEnd()) }

// basis is the policy's annual valuation basis (no lapse).
func (u *ul585Issue) basis() annualBasis {
	return annualBasis{q: u.vq, i: u.vi, claims: u.claims}
}

// annualBasis is an annual valuation basis from issue: the rates of death
// q by policy year (index 0 the first), the interest rate i, a level lapse
// rate taken at each year end after its deaths, and the factor claims on
// every death benefit, paid at the end of the year (Model 585's, and the
// VM-20 ULSG NPR's, us_stat_vm20_ulsg.go).
type annualBasis struct {
	q                []float64
	i, lapse, claims float64
}

// annuity is the annuity-due from policy year t (0-based) to end.
func (b annualBasis) annuity(t, end int) float64 {
	v := 1 / (1 + b.i)
	s, p, d := 0.0, 1.0, 1.0
	for k := t; k < end; k++ {
		s += p * d
		p *= (1 - b.q[k]) * (1 - b.lapse)
		d *= v
	}
	return s
}

// premiums is the PV at policy year t (0-based) of the premiums prem(k) of
// policy years k = t..end−1, each paid at the start of its year: the
// annuity-due weighted by premium.
func (b annualBasis) premiums(t, end int, prem func(k int) float64) float64 {
	v := 1 / (1 + b.i)
	s, p, d := 0.0, 1.0, 1.0
	for k := t; k < end; k++ {
		s += p * d * prem(k)
		p *= (1 - b.q[k]) * (1 - b.lapse)
		d *= v
	}
	return s
}

// deaths is the PV at policy year t of the death benefits db(k) of policy
// years k = t..end−1 (0-based), each × claims, and the survival p and
// discount d from t to end.
func (b annualBasis) deaths(t, end int, db func(k int) float64) (pv, p, d float64) {
	v := 1 / (1 + b.i)
	pv, p, d = 0.0, 1.0, 1.0
	for k := t; k < end; k++ {
		d *= v
		pv += p * b.q[k] * d * db(k) * b.claims
		p *= (1 - b.q[k]) * (1 - b.lapse)
	}
	return pv, p, d
}

// ulAllowance gives the expense allowance and the valuation net premium
// from the PV of benefits at issue, the annuity-due at issue and the year-1
// death benefit (us_stat_ul.go: the life engine's CRVM allowance).
type ulAllowance func(pvfb0, ax, db1 float64) (ea, vnp float64)

// errNoGMP: no level premium matures the policy on its guarantees.
var errNoGMP = errors.New("Model 585: no level premium matures the policy at its maturity age on the guaranteed basis (the guaranteed maturity premium); check the guaranteed COI table, crediting floor and charges")

// gmpTolerance is the guaranteed maturity premium solve's: the bracket
// narrowed to 1e-9 of a currency unit.
var gmpTolerance = numeric.Tolerance{AbsX: 1e-9, MaxIter: 300}

// newUL585Issue works out the issue-date quantities: the guaranteed
// maturity premium solved (fixed: the contract premium, when > 0), the
// fund, the PV of benefits, the annuity and the allowance.
func newUL585Issue(n int, face float64, roll ul585Roll, vq []float64, vi, fixed float64, allow ulAllowance, guaranteed ...*ul585Guaranteed) (*ul585Issue, error) {
	return newUL585IssueClaims(n, face, roll, vq, vi, fixed, allow, 1, guaranteed...)
}

// newUL585IssueClaims is newUL585Issue with every death benefit scaled by
// claims.
func newUL585IssueClaims(n int, face float64, roll ul585Roll, vq []float64, vi, fixed float64, allow ulAllowance, claims float64, guaranteed ...*ul585Guaranteed) (*ul585Issue, error) {
	if n < 1 || len(vq) < n {
		return nil, fmt.Errorf("Model 585: %d policy years to maturity and %d valuation rates", n, len(vq))
	}
	u := &ul585Issue{n: n, f: face, roll: roll, vq: vq, vi: vi, claims: claims}
	if len(guaranteed) > 0 && guaranteed[0] != nil {
		u.deathBenefit = guaranteed[0].benefit
		u.increasing = guaranteed[0].increasing
	}
	switch {
	case fixed > 0:
		u.gmp, u.fixed = fixed, true
	default:
		// The corridor may bind on high trial funds even when it never
		// binds on the solved fund. Preserve the original solve's exact
		// candidate in that case, rather than changing its rounding through
		// different trial values. Both paths use the same roll and solver.
		reused := false
		if len(guaranteed) > 0 && guaranteed[0] != nil && len(guaranteed[0].corridor) > 0 {
			noCorridor := *guaranteed[0]
			noCorridor.corridor = nil
			candidate := *u
			candidate.roll = noCorridor.roll
			premium, err := candidate.solveGMP()
			if err == nil && slices.Equal(candidate.project(0, 0, premium), u.project(0, 0, premium)) {
				u.gmp, reused = premium, true
			}
		}
		if !reused {
			var err error
			u.gmp, err = u.solveGMP()
			if err != nil {
				return nil, err
			}
		}
	}
	u.atIssue(allow)
	return u, nil
}

// newUL585IssueSchedule is newUL585IssueClaims for a fixed-premium policy
// (r = 1) whose guaranteed maturity premium is the contract's premium by
// policy year, premiums (index t from 0), over the premium-paying period,
// its length: a limited-pay or single-premium policy, or one whose premium
// varies by year; the death benefit guaranteed's (nil: the greater of the
// face and the fund).
func newUL585IssueSchedule(n int, face float64, roll ul585Roll, vq []float64, vi float64, premiums []float64, allow ulAllowance, claims float64, guaranteed *ul585Guaranteed) (*ul585Issue, error) {
	if n < 1 || len(vq) < n || len(premiums) == 0 {
		return nil, fmt.Errorf("Model 585: %d policy years to maturity, %d valuation rates and %d premium years", n, len(vq), len(premiums))
	}
	u := &ul585Issue{n: n, f: face, roll: roll, vq: vq, vi: vi, claims: claims, premiums: premiums, gmp: premiums[0], fixed: true}
	if guaranteed != nil {
		u.deathBenefit, u.increasing = guaranteed.benefit, guaranteed.increasing
	}
	u.atIssue(allow)
	return u, nil
}

// atIssue works out the guaranteed maturity fund, the PV of benefits, the
// annuity and the allowance from the guaranteed maturity premium.
func (u *ul585Issue) atIssue(allow ulAllowance) {
	u.gmf = u.project(0, 0, u.gmp)
	u.pvfb0 = u.benefits(0, 0)
	u.ax = u.annuity(0)
	db1 := math.Max(u.f, u.gmf[1])
	if u.deathBenefit != nil {
		db1 = u.deathBenefit(u.gmf[1], 0)
	}
	u.ea, u.vnp = allow(u.pvfb0, u.ax, db1)
}

// gmpScan is the fallback search's: the scanned range [0, face × 2^k]
// for k up to scans, in pieces parts, a part halved to gmpScanWidth where
// the terminal fund is not linear in the premium (to gmpScanLinear).
const (
	gmpScanPieces = 64
	gmpScans      = 20
	gmpScanWidth  = 1e-9
	gmpScanLinear = 1e-9
)

// solveGMP is the level-premium solve on this issue's fund roll: the
// bracket widened from [0, face]. Where that finds no root (a binding
// corridor can make the terminal fund rise through the face and fall back,
// so the widened ends never straddle it), the lowest nonnegative premium
// that matures the policy: the first sign change scanned from 0 over the
// piecewise-linear fund roll (numeric.FirstBracket), the range doubled from
// the face until one is found.
func (u *ul585Issue) solveGMP() (float64, error) {
	f := func(p float64) (float64, error) { return u.project(0, 0, p)[u.n] - u.f, nil }
	if b, err := numeric.ExpandBracket(f, numeric.Bracket{Lo: 0, Hi: u.f}, 2, 40); err == nil {
		if r, err := numeric.FindRoot(f, b, gmpTolerance); err == nil && r.Settled {
			return r.X, nil
		}
	}
	return u.firstGMP(f)
}

// firstGMP is solveGMP's fallback: the lowest nonnegative root of f.
func (u *ul585Issue) firstGMP(f func(float64) (float64, error)) (float64, error) {
	lo, hi := 0.0, math.Max(u.f, 1)
	for range gmpScans {
		b, err := numeric.FirstBracket(f, lo, hi, gmpScanPieces, gmpScanWidth, gmpScanLinear)
		if err == nil {
			r, err := numeric.FindRoot(f, b, gmpTolerance)
			if err != nil || !r.Settled {
				return 0, errNoGMP
			}
			return r.X, nil
		}
		lo, hi = hi, 2*hi
	}
	return 0, errNoGMP
}

// ul585Value is the Model 585 reserve at an anniversary and its parts.
type ul585Value struct {
	r, a, b, c   float64
	regular, alt float64 // the reserve, and §5B's alternative minimum (NaN when it does not apply)
	reserve      float64 // the greater, not below 0
}

// reserve is the Model 585 reserve per policy at the end of policy year t
// (0..n) on policy value pv: r = pv / gmf_t capped at 1 (1 for a fixed
// premium policy, or where the fund is 0); A the PV of the benefits
// projected from max(gmf_t, pv); B = PVFB_0 × ä_t / ä_0; C = r × the
// allowance × ä_t / ä_0; reserve = r (A − B) − C, with §5B's alternative
// minimum r (A − gmp ä_t) where gmp < the valuation net premium (with a
// premium schedule, r (A − the PV of the lesser of the valuation net
// premium and each remaining year's premium), where some remaining year's
// premium is below the valuation net premium); 0 at and after maturity.
func (u *ul585Issue) reserve(t int, pv float64) ul585Value {
	if t >= u.n {
		return ul585Value{alt: math.NaN()}
	}
	g := u.gmf[t]
	r := 1.0
	if !u.fixed && g > 0 {
		r = math.Min(1, math.Max(pv, 0)/g)
	}
	axt := u.annuity(t)
	out := ul585Value{r: r, a: u.benefits(math.Max(g, pv), t), b: u.pvfb0 * axt / u.ax, alt: math.NaN()}
	if u.balance != nil {
		out.c = r * u.balance(t, axt)
	} else {
		out.c = u.ea * axt * r / u.ax
	}
	out.regular = r*(out.a-out.b) - out.c
	out.reserve = out.regular
	if alt, ok := u.alternative(t, out.a, axt, r); ok {
		out.alt = alt
		out.reserve = math.Max(out.reserve, out.alt)
	}
	out.reserve = math.Max(out.reserve, 0)
	return out
}

// alternative is §5B's alternative minimum at the end of policy year t on
// (A) a, the annuity-due axt and the funding ratio r, false where it does
// not apply: replacing the valuation net premium by the guaranteed maturity
// premium in each year it exceeds it.
func (u *ul585Issue) alternative(t int, a, axt, r float64) (float64, bool) {
	switch {
	case u.noAlt:
		return 0, false
	case u.premiums == nil:
		return r * (a - u.gmp*axt), u.gmp < u.vnp
	}
	end := u.payEnd()
	short := false
	for k := t; k < end; k++ {
		short = short || u.premiums[k] < u.vnp
	}
	if !short {
		return 0, false
	}
	return r * (a - u.basis().premiums(t, end, func(k int) float64 { return math.Min(u.vnp, u.premiums[k]) })), true
}

// lifeAllowance is the CRVM expense allowance through the life engine's
// (us_stat_life.go, crvmAllowance): (A) the full preliminary term renewal
// net premium on the plan's benefits, capped at AG XVII's 19-pay whole
// life premium per unit cap19 × the face, less (B) the year-1 death
// benefit's cost (× claims, the factor on every death benefit); negative
// taken as 0 when zeroNeg; and the valuation net premium (PVFB_0 +
// allowance) / ä_0. With crvm false (net level), no allowance.
func lifeAllowance(n int, face float64, vq []float64, vi, cap19 float64, zeroNeg, crvm bool, claims float64) ulAllowance {
	return lifeAllowancePaid(n, n, face, vq, vi, cap19, zeroNeg, crvm, claims)
}

// lifeAllowancePaid is lifeAllowance with premiums over the first pay of
// the n policy years (the premium weights 1 to pay, 0 after); with fewer
// than 2 premium years, no allowance.
func lifeAllowancePaid(n, pay int, face float64, vq []float64, vi, cap19 float64, zeroNeg, crvm bool, claims float64) ulAllowance {
	return func(pvfb0, ax, db1 float64) (float64, float64) {
		if !crvm || pay < 2 {
			return 0, pvfb0 / ax
		}
		v := 1 / (1 + vi)
		lv := &lifeValues{n: n, pvfb: make([]float64, n+1), w: make([]float64, n+2), yearFactor: make([]float64, n+1), dbStart: make([]float64, n+1)}
		lv.pvfb[0] = pvfb0
		for y := 1; y <= n; y++ {
			lv.yearFactor[y], lv.dbStart[y] = (1-vq[y-1])*v, face
			if y <= pay {
				lv.w[y] = 1
			}
		}
		lv.B = db1 * v * vq[0] * claims
		lv.crvmAllowance(cap19, zeroNeg)
		return lv.allow, lv.kappa
	}
}

// endOfYearStream is a stream's discounting at rate i with deaths paid at
// the end of the policy year, for nineteenPayWL's 19-pay whole life premium
// on the annual basis (monthly UDD with deaths at the year end is the
// curtate annual value).
func endOfYearStream(i float64) *stream {
	s := &stream{v: math.Pow(1+i, -1.0/12)}
	for j := range s.vDeath {
		s.vDeath[j] = math.Pow(1+i, -float64(12-j)/12)
	}
	return s
}
