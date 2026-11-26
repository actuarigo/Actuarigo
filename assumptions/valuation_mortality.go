// =============================================================================
// PRODUCT:            Any product valued on a statutory valuation table: payout
//
//	annuities (SPIA, DIA, structured settlements), deferred
//	annuities' annuitization and survivorship, life
//	products whose valuation table is on the other age basis.
//
// VALUATION BASIS:    Valuation mortality builders over an already loaded
//
//	table: (1) a generational valuation table from a period
//	table and an improvement scale with the statutory rounding
//	(the 2012 IAR rule); (2) ALB <-> ANB conversion; (3) a
//	constant extra death rate and the curtate and complete
//	life expectancy of a vector of annual rates.
//
// REGULATORY REGIME:  United States statutory (NAIC), as read from:
//
//	Delaware Reg. 1208 §5 for the 2012 IAR rule (2012 IAM
//	Period × (1 − G2)^(year − 2012), rounded to 3 decimals
//	per 1,000); the averaging approximation (ALB → ANB) and
//	the VM-22 ASPA form (ANB → ALB), both readings, neither
//	a prescribed statutory rule; AG IX-A and IX-C for the
//	constant extra death rate. Not vetted.
//
// CONFIG:             None. Pure functions; the valuation-basis methods
//
//	(USL01_2a, 2c, 3c, 3d) call them. No table, scale or
//	rate is built in: every input is a user's loaded file.
//
// STATUS:             First draft for actuarial review — see "Simplifications".
// =============================================================================
//
// Simplifications to review:
//   - Generational rates are keyed on (attained age, calendar year). A cohort
//     (Diagonal) reads policy year t at attained age issue age + t in calendar
//     year issue year + t: the calendar year the policy year starts in. The
//     published rule does not settle which calendar year a policy year takes.
//   - The rounding (3 decimals per 1,000, half up) is applied to the shortest
//     decimal form of the unrounded rate per 1,000, always from the unrounded
//     base (never chained from a rounded earlier year). Ties do not occur in
//     the published examples, so half up and half even agree there.
//   - Ages above the scale's last age take no improvement (Scale G2 stops at
//     105 in the shipped file and is 0 from 104 in Delaware's print): a
//     reading for ages 106–120, not an error. Ages below the scale's first age
//     are an error.
//   - ALB → ANB averages adjacent ALB rates (ANB(x) = (ALB(x−1) + ALB(x)) / 2,
//     ANB at the first age = ALB there, ALB past its last age = 1); ANB → ALB
//     is the VM-22 ASPA form, ALB(x) = [ANB(x) + (1 − ANB(x)) × ANB(x+1)] /
//     (2 − ANB(x)), ANB past its last age = 1. Both are approximations: the
//     round trip is not exact (about +0.000007 at 1980 CSO male 45). Where the
//     SOA publishes both bases of a table, use the published one.
//   - The constant extra death rate is added to the (rounded) valuation rate
//     and capped at 1; whether AG IX adds it to the rounded or unrounded 2012
//     IAR rate is not stated.
//   - The complete life expectancy is the UDD integral over the vector of
//     annual rates; when the vector ends with a rate of 1 it equals the
//     curtate life expectancy + ½.
package assumptions

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Rounding is how a generational valuation table rounds its rates.
type Rounding int

const (
	// RoundNone keeps the unrounded rate.
	RoundNone Rounding = iota
	// RoundPer1000HalfUp rounds the rate per 1,000 to 3 decimals (6 decimals
	// of q), ties up: the 2012 IAR rule of Delaware Reg. 1208 §5.
	RoundPer1000HalfUp
)

// GenTable is a generational valuation table: a period table improved by
// a scale from its base year, rounded by its Rounding. Build it with
// GenerationalValuation.
type GenTable struct {
	// Key is the input naming the base table, for a keyed table's error
	// (set by the caller).
	Key      string
	base     *SelectUltimateTable
	scale    *ImprovementScale
	baseYear int
	round    Rounding
}

// GenerationalValuation builds the generational valuation table base(age) × (1 −
// scale(age))^(year − baseYear), rounded by round, always from the
// unrounded base. base must be an ultimate-only table (age,ultimate or
// age,male,female, possibly keyed); scale must give rates by age only
// (age,rate or age,male,female, such as Scale G2). Ages above the scale's
// last age take an improvement of 0.
func GenerationalValuation(base *SelectUltimateTable, scale *ImprovementScale, baseYear int, round Rounding) (*GenTable, error) {
	if base == nil || scale == nil {
		return nil, fmt.Errorf("generational valuation table: need a base table and an improvement scale")
	}
	for _, b := range base.Blocks() {
		if b.SelectPeriod != 0 {
			return nil, fmt.Errorf("%s: a generational valuation table needs an ultimate-only period table, not a select table", base.Name)
		}
	}
	scales := []*ImprovementScale{scale}
	if scale.SexDistinct() {
		scales = []*ImprovementScale{scale.bySex[Male], scale.bySex[Female]}
	}
	for _, s := range scales {
		if len(s.rates) == 0 || len(s.rates[0]) != 1 {
			return nil, fmt.Errorf("%s: a generational valuation table needs an improvement scale by age only (one rate per age)", scale.Name)
		}
	}
	if round != RoundNone && round != RoundPer1000HalfUp {
		return nil, fmt.Errorf("generational valuation table: unknown rounding %d", round)
	}
	return &GenTable{base: base, scale: scale, baseYear: baseYear, round: round}, nil
}

// Q is the generational rate at attained age in calendar year for the
// table block and scale picked by key (the scale by sex when it is
// sex-distinct). A rate of 1 in the base table stays 1. An age outside the
// base table, or below the scale's first age, is an error.
func (g *GenTable) Q(age, calendarYear int, key TableKey) (float64, error) {
	q, err := g.unrounded(age, calendarYear, key)
	if err != nil {
		return 0, err
	}
	if g.round == RoundPer1000HalfUp {
		return roundPer1000HalfUp(q), nil
	}
	return q, nil
}

// Unrounded is Q before rounding.
func (g *GenTable) Unrounded(age, calendarYear int, key TableKey) (float64, error) {
	return g.unrounded(age, calendarYear, key)
}

func (g *GenTable) unrounded(age, calendarYear int, key TableKey) (float64, error) {
	t, err := g.base.For(g.Key, key)
	if err != nil {
		return 0, err
	}
	if age < t.MinIssueAge || age > t.LastAge() {
		return 0, fmt.Errorf("%s: age %d is outside the table (ages %d to %d)", g.base.Name, age, t.MinIssueAge, t.LastAge())
	}
	q := t.Qx(age, 1)
	if q >= 1 {
		return 1, nil
	}
	s := g.scale
	if s.SexDistinct() {
		s = s.bySex[key.Sex]
	}
	if age < s.MinAge {
		return 0, fmt.Errorf("%s: age %d is below the scale's first age %d", g.scale.Name, age, s.MinAge)
	}
	imp := 0.0 // ages above the scale's last age take no improvement
	if age-s.MinAge < len(s.rates) {
		imp = s.rates[age-s.MinAge][0]
	}
	return q * math.Pow(1-imp, float64(calendarYear-g.baseYear)), nil
}

// Diagonal is a cohort's rates: for policy years t = 0, 1, … the rate at
// attained age issueAge + t in calendar year issueYear + t (the calendar
// year the policy year starts in), to the base table's last age.
func (g *GenTable) Diagonal(issueAge, issueYear int, key TableKey) ([]float64, error) {
	t, err := g.base.For(g.Key, key)
	if err != nil {
		return nil, err
	}
	if issueAge < t.MinIssueAge || issueAge > t.LastAge() {
		return nil, fmt.Errorf("%s: issue age %d is outside the table (ages %d to %d)", g.base.Name, issueAge, t.MinIssueAge, t.LastAge())
	}
	out := make([]float64, t.LastAge()-issueAge+1)
	for i := range out {
		if out[i], err = g.Q(issueAge+i, issueYear+i, key); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// roundPer1000HalfUp rounds q per 1,000 to 3 decimals, ties up, on the
// shortest decimal form of q × 1,000 (so a rate printed as 0.7335 rounds
// up, whatever its binary form). The result is an integer per million.
func roundPer1000HalfUp(q float64) float64 {
	s := strconv.FormatFloat(q*1000, 'f', -1, 64)
	whole, frac, _ := strings.Cut(s, ".")
	frac += "0000"
	w, err1 := strconv.Atoi(whole)
	f, err2 := strconv.Atoi(frac[:3])
	if err1 != nil || err2 != nil || q < 0 {
		return math.NaN() // q is finite and not negative: unreachable
	}
	m := w*1000 + f
	if frac[3] >= '5' {
		m++
	}
	return float64(m) / 1e6
}

// AgeBasis is the age convention of a table or a policy's age.
type AgeBasis string

const (
	// ALB is age last birthday.
	ALB AgeBasis = "alb"
	// ANB is age nearest birthday.
	ANB AgeBasis = "anb"
)

// ParseAgeBasis reads an age basis (alb | anb) at key.
func ParseAgeBasis(key, s string) (AgeBasis, error) {
	switch AgeBasis(strings.ToLower(strings.TrimSpace(s))) {
	case ALB:
		return ALB, nil
	case ANB:
		return ANB, nil
	}
	return "", fmt.Errorf("%s: %q is not an age basis (use alb or anb)", key, s)
}

// ConvertAgeBasis converts rates on the table's age basis to the policy's,
// and reports whether it converted (the caller records a conversion in the
// run log). Equal bases return q unchanged. q[i] is the rate at the table's
// first age + i.
func ConvertAgeBasis(q []float64, table, policy AgeBasis) ([]float64, bool) {
	switch {
	case table == policy:
		return q, false
	case table == ALB:
		return ALBToANB(q), true
	default:
		return ANBToALB(q), true
	}
}

// ALBToANB converts age-last-birthday rates to age-nearest-birthday by
// averaging: ANB(x) = (ALB(x−1) + ALB(x)) / 2, ANB at the first age = ALB
// there, ALB past its last age taken as 1. q[i] is the rate at the
// table's first age + i; the result starts at the same age and has one
// more age (ANB at the ALB table's last age + 1).
func ALBToANB(q []float64) []float64 {
	if len(q) == 0 {
		return nil
	}
	out := make([]float64, len(q)+1)
	out[0] = q[0]
	for x := 1; x <= len(q); x++ {
		next := 1.0
		if x < len(q) {
			next = q[x]
		}
		out[x] = (q[x-1] + next) / 2
	}
	return out
}

// ANBToALB converts age-nearest-birthday rates to age-last-birthday by the
// VM-22 ASPA form: ALB(x) = [ANB(x) + (1 − ANB(x)) × ANB(x+1)] / (2 −
// ANB(x)), ANB past its last age taken as 1. The result has the same ages
// as q. Approximate: ANBToALB(ALBToANB(q)) is not q.
func ANBToALB(q []float64) []float64 {
	out := make([]float64, len(q))
	for x := range q {
		next := 1.0
		if x+1 < len(q) {
			next = q[x+1]
		}
		out[x] = (q[x] + (1-q[x])*next) / (2 - q[x])
	}
	return out
}

// WithConstantExtra adds a constant extra death rate c to every rate,
// capped at 1 (AG IX-A / IX-C): min(1, q + c).
func WithConstantExtra(q []float64, c float64) []float64 {
	out := make([]float64, len(q))
	for i, x := range q {
		out[i] = math.Min(1, x+c)
	}
	return out
}

// CurtateLE is the curtate life expectancy of a life with annual rates q
// (q[0] for the first year): the sum over k ≥ 1 of the probability of
// surviving k years, to the end of the vector.
func CurtateLE(q []float64) float64 {
	p, e := 1.0, 0.0
	for _, x := range q {
		p *= 1 - x
		e += p
	}
	return e
}

// CompleteLE is the complete life expectancy under the fractional-age
// assumption m (UDD only): the sum over the vector's years of the
// probability of surviving to the year's start × (1 − q/2). When the vector
// ends with a rate of 1 it is CurtateLE(q) + ½.
func CompleteLE(q []float64, m MonthlyMethod) (float64, error) {
	if m != UDD {
		return 0, fmt.Errorf("complete life expectancy: fractional ages %q are not supported (use udd)", m)
	}
	p, e := 1.0, 0.0
	for _, x := range q {
		e += p * (1 - x/2)
		p *= 1 - x
	}
	return e, nil
}
