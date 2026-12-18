// =============================================================================
// PRODUCT:            Traditional life (whole life, term, endowment, preneed),
//
//	fixed deferred and indexed annuities, GICs, payout
//	annuities (SPIA, DIA). Library only: nothing calls these
//	functions yet (USL01_2a, 2b, 2c and 2d wire them in).
//
// VALUATION BASIS:    Prescribed rate formulas — the arithmetic that turns
//
//	published reference rates (Moody's averages, the 5-year
//	CMT, the VM-V components) into prescribed valuation and
//	nonforfeiture interest rates.
//
// REGULATORY REGIME:  US statutory (NAIC Model 820 / SVL, Model 808, Model 805,
//
//	VM-V); unvetted
//
// CONFIG:             none yet; reference series are user CSVs (LoadRateSeries)
// STATUS:             First draft for actuarial review — see "Simplifications".
// =============================================================================
//
// Every rate is held in whole basis points (BP, 1 bp = 0.01%), and every
// unrounded rate in exact integer units of 1/10000 bp (Raw), so a rate that
// lands on a rounding midpoint is a true tie and the tie rule decides it,
// never a float64 accident (Appendix A, cross-cutting point 1). No function
// in this file uses float64 (TestUSStatRatesNoFloatRounding).
//
//   - Life valuation rate (Standard Valuation Law, dynamic rate): reference
//     R = the lesser of the 12- and 36-month averages ending June 30 of the
//     year before issue; raw = 3% + w × (min(R, 9%) − 3%) + w/2 × (max(R, 9%)
//     − 9%), w = 0.50 (guarantee duration 10 years or less), 0.45 (over 10 to
//     20), 0.35 (over 20); rounded to the nearest 0.25%; the prior year's rate
//     is kept when the rounded rate differs from it by less than 0.50%
//     (exactly 0.50% moves).
//   - Life nonforfeiture rate: 125% of the valuation rate, nearest 0.25%, and
//     an optional floor (Model 808's 4.00%) the caller states: no default.
//   - Annuity and GIC valuation rate: 3% + W × (R − 3%), R = the 12-month
//     average ending June 30 of the issue year, nearest 0.25%, no stickiness.
//     W by plan type and guarantee duration (5 or less / over 5 to 10 / over
//     10 to 20 / over 20): A 0.80 0.75 0.65 0.45; B 0.60 0.60 0.50 0.35;
//     C 0.50 0.50 0.45 0.35. Change-in-fund basis adds A 0.15, B 0.25, C 0.05;
//     no guarantee on future premiums adds 0.05. An issue-year contract with
//     cash settlement and a guarantee over 10 years takes the life formula on
//     the lesser of the 12- and 36-month averages.
//   - SPIA (pre-2018): 3% + 0.80 × (R − 3%), R the 12-month average, nearest
//     0.25%.
//   - Model 805 nonforfeiture rate: the 5-year CMT rounded to the nearest
//     0.05% (ties up), less 1.25% and any indexed extra reduction, the
//     smaller of that and 3%, not below the floor (0.15% or 1.00% by state),
//     which the caller states: no default.
//   - VM-V payout rate: non-jumbo R + S − D − E, nearest 0.25% (ties up);
//     jumbo Iq + Cd − Cq, nearest 0.01% (ties up). Bucket A–D from the
//     reference period RP (whole years, rounded) and, for a life-contingent
//     contract, the initial age: columns RP 0–5, 6–10, 11–15, 16+; rows age
//     90+ A B C D, 80–89 B B C D, 70–79 C C C D, under 70 D D D D;
//     non-life-contingent A B C D.
//
// Simplifications to review:
//
//   - Tie rules are the caller's (TieRule: half_up, half_down, half_even). The
//     statutes say only "nearest"; the 2026 Valuation Manual's rounding text
//     (APF 2025-02) was not read. Readings that reproduce NY DFS: life
//     valuation rates half_down (NY's 2025 10-years-or-less rate, a tie at
//     3.875%, went down; Appendix A R4), annuity rates half_down (three 2024
//     cells share that tie; R6), life nonforfeiture rates half_up (all 41
//     ties in 1982–2027 went up; R5). The NY figures are equally consistent
//     with an unrounded June 2024 36-month average just below 4.75% and ties
//     up. half_up and half_down are toward +∞ and −∞ at a midpoint.
//   - Model 805 rounds the CMT to 0.05% with ties up (Michigan's wording; not
//     in the Model 805 summary read). With whole-bp CMT values a tie cannot
//     occur. The cap of 3% and the floor commute (both floors are below 3%).
//   - VM-V rates round ties up (the SOA Financial Reporter's edge cases; the
//     VM-V text was not read). R, S, D, E and the jumbo components are inputs:
//     building them (the Treasury reference rate, the VM-20 spread and
//     default cost) is not done here.
//   - VM-V buckets: RP rounded to whole years with the caller's tie rule
//     (5.5 years is B half up, A half down); the initial age is the issue age
//     unless the caller reads it as the age at first payment (a DIA), and a
//     joint life takes the younger age unless the caller reads it as the
//     older (VMVAgeReading). Life-contingent RP is the years to the earlier of
//     the last non-life-contingent payment and the first life-contingent one;
//     the caller computes it.
//   - The annuity table-to-rule mapping follows NY Tables D–H (D issue year
//     with a future-premium guarantee; E without, +0.05; F no cash settlement,
//     Plan A weights; G change in fund; H change in fund without the
//     guarantee, +0.05). A contract with no cash settlement is passed as
//     Plan A with CashSettlement false. The +0.05 for no guarantee on future
//     premiums applies only with cash settlement (the Standard Valuation
//     Law's add-on is limited to contracts with cash settlement options).
//   - Reference series are whole basis points: LoadRateSeries refuses a value
//     with more than 4 decimal places as a decimal (more than 2 of percent).
//   - The 1981 seed of a life series is the caller's (NY's pre-dynamic 4.50%
//     reproduces NY's series); other states' pre-1982 rates may differ.

package reserves

import (
	"errors"
	"fmt"
	"io"
	"math/big"
	"sort"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// BP is a rate in whole basis points: 425 is 4.25%.
type BP int

// String is the rate in percent with two decimals ("4.25%").
func (b BP) String() string {
	sign, v := "", int(b)
	if v < 0 {
		sign, v = "-", -v
	}
	return fmt.Sprintf("%s%d.%02d%%", sign, v/100, v%100)
}

// Raw is an unrounded rate held exactly, in units of 1/10000 of a basis
// point (1e-6 percent). Every raw rate in this file is formed from whole-bp
// inputs and weights of at most three decimals, so it is exact in these units.
type Raw int64

// rawPerBP is Raw's units in one basis point.
const rawPerBP = 10_000

// RawBP is b as a Raw.
func RawBP(b BP) Raw { return Raw(b) * rawPerBP }

// String is the rate in percent with six decimals ("4.220000%").
func (r Raw) String() string {
	sign, v := "", int64(r)
	if v < 0 {
		sign, v = "-", -v
	}
	return fmt.Sprintf("%s%d.%06d%%", sign, v/1_000_000, v%1_000_000)
}

// TieRule says which way an exact midpoint rounds.
type TieRule string

const (
	// TieHalfUp rounds a midpoint up (toward +∞).
	TieHalfUp TieRule = "half_up"
	// TieHalfDown rounds a midpoint down (toward −∞).
	TieHalfDown TieRule = "half_down"
	// TieHalfEven rounds a midpoint to the even multiple of the step.
	TieHalfEven TieRule = "half_even"
)

// ParseTieRule reads a tie rule's key value.
func ParseTieRule(s string) (TieRule, error) {
	switch t := TieRule(s); t {
	case TieHalfUp, TieHalfDown, TieHalfEven:
		return t, nil
	}
	return "", fmt.Errorf("tie rule %q is not one of half_up, half_down, half_even", s)
}

// Round is raw rounded to the nearest multiple of step, an exact midpoint
// going by tie. It panics on a step that is not positive or an unknown tie
// rule: callers read both through ParseTieRule and constants.
func Round(raw Raw, step BP, tie TieRule) BP {
	if step <= 0 {
		panic(fmt.Sprintf("reserves.Round: step %d bp is not positive", step))
	}
	q := int64(step) * rawPerBP
	n, rem := int64(raw)/q, int64(raw)%q
	if rem < 0 { // floor division
		n, rem = n-1, rem+q
	}
	switch {
	case 2*rem < q:
	case 2*rem > q:
		n++
	default:
		switch tie {
		case TieHalfUp:
			n++
		case TieHalfDown:
		case TieHalfEven:
			if n%2 != 0 {
				n++
			}
		default:
			panic(fmt.Sprintf("reserves.Round: unknown tie rule %q", tie))
		}
	}
	return BP(n * int64(step))
}

// isTie says whether raw lies exactly on a midpoint between multiples of step.
func isTie(raw Raw, step BP) bool {
	q := int64(step) * rawPerBP
	rem := int64(raw) % q
	if rem < 0 {
		rem += q
	}
	return 2*rem == q
}

// --- Life valuation and nonforfeiture rates ---------------------------------

// DurationBand is a life guarantee-duration band.
type DurationBand int

const (
	// LifeBand10OrLess is a guarantee duration of 10 years or less.
	LifeBand10OrLess DurationBand = iota
	// LifeBand10To20 is over 10 and at most 20 years.
	LifeBand10To20
	// LifeBandOver20 is over 20 years.
	LifeBandOver20
)

// lifeWeight is the life formula's weight by band, in thousandths.
var lifeWeight = [3]int64{500, 450, 350}

func (b DurationBand) check() {
	if b < LifeBand10OrLess || b > LifeBandOver20 {
		panic(fmt.Sprintf("reserves: life duration band %d is not one of the three bands", b))
	}
}

// lifeFormula is 3% + w × (min(R, 9%) − 3%) + w/2 × (max(R, 9%) − 9%), w in
// thousandths: exact in Raw units (10 × w × bp, and 5 × w × bp for the
// half weight).
func lifeFormula(r BP, wMilli int64) Raw {
	lo, hi := min(r, 900), max(r, 900)
	return RawBP(300) + Raw(10*wMilli*int64(lo-300)) + Raw(5*wMilli*int64(hi-900))
}

// annuityFormula is 3% + w × (R − 3%), w in thousandths.
func annuityFormula(r BP, wMilli int64) Raw {
	return RawBP(300) + Raw(10*wMilli*int64(r-300))
}

// LifeValuationRaw is the unrounded life valuation rate for band, on the
// lesser of the 12- and 36-month averages ending June 30 of the year before
// issue.
func LifeValuationRaw(ref12, ref36 BP, band DurationBand) Raw {
	band.check()
	return lifeFormula(min(ref12, ref36), lifeWeight[band])
}

// LifeValuationRate is the life valuation rate for band: the raw rate rounded
// to the nearest 0.25% by tie, or prior (the previous year's rate) when the
// rounded rate differs from it by less than 0.50%; sticks says the prior was
// kept. A difference of exactly 0.50% moves.
func LifeValuationRate(ref12, ref36 BP, band DurationBand, prior BP, tie TieRule) (rate BP, sticks bool) {
	rounded := Round(LifeValuationRaw(ref12, ref36, band), 25, tie)
	if d := rounded - prior; d > -50 && d < 50 {
		return prior, true
	}
	return rounded, false
}

// LifeRates is a rate for each life duration band, indexed by DurationBand.
type LifeRates [3]BP

// LifeSeed is a series' starting point: the rates of one issue year.
type LifeSeed struct {
	Year  int
	Rates LifeRates
}

// RateAverages is one year's 12- and 36-month reference averages, ending
// June 30 of that year.
type RateAverages struct {
	M12, M36 BP
}

// LifeValuationYear is one issue year of a life series.
type LifeValuationYear struct {
	Year    int
	Raw     [3]Raw
	Rounded LifeRates
	Rates   LifeRates
	Sticks  [3]bool
}

// LifeValuationSeries iterates the life valuation rate from the year after
// seed.Year for as long as averages has the year before issue, each year's
// prior the series' own previous year (not a published value). averages is
// keyed by the year whose June 30 the averages end on.
func LifeValuationSeries(seed LifeSeed, averages map[int]RateAverages, tie TieRule) ([]LifeValuationYear, error) {
	if _, ok := averages[seed.Year]; !ok {
		return nil, fmt.Errorf("the averages have no year %d (ending June 30, %d) to follow the seed year", seed.Year, seed.Year)
	}
	last := seed.Year
	for y := range averages {
		last = max(last, y)
	}
	var out []LifeValuationYear
	prior := seed.Rates
	for y := seed.Year + 1; y <= last+1; y++ {
		a, ok := averages[y-1]
		if !ok {
			return nil, fmt.Errorf("the averages have no year %d, needed for issue year %d", y-1, y)
		}
		row := LifeValuationYear{Year: y}
		for b := LifeBand10OrLess; b <= LifeBandOver20; b++ {
			row.Raw[b] = LifeValuationRaw(a.M12, a.M36, b)
			row.Rounded[b] = Round(row.Raw[b], 25, tie)
			row.Rates[b], row.Sticks[b] = LifeValuationRate(a.M12, a.M36, b, prior[b], tie)
		}
		out = append(out, row)
		prior = row.Rates
	}
	return out, nil
}

// LifeNonforfeitureRate is 125% of the valuation rate, rounded to the nearest
// 0.25% by tie, and not below *floor when floor is not nil. There is no
// default floor: the caller says none (nil) or a value.
func LifeNonforfeitureRate(val BP, tie TieRule, floor *BP) BP {
	r := Round(Raw(val)*rawPerBP*5/4, 25, tie)
	if floor != nil {
		r = max(r, *floor)
	}
	return r
}

// --- VM-20 net premium reserve rates ----------------------------------------

// VM-20 3.C.2.a's calendar-year NPR interest rate is the life valuation rate
// above (LifeValuationRate: the lesser of the 12- and 36-month averages
// ending June 30 of the year before issue, the life formula with W 0.50 /
// 0.45 / 0.35 by guarantee duration, the nearest 0.25% with ties down, the
// prior year's rate kept within 0.50%), so it is not a second calculator.
// 3.C.2.b's rate, for the Term category's NPR (3.B.4) and the ULSG
// secondary guarantee reserve (3.B.5.c), is the 3.C.2.a rate plus 1.5%, not
// above 125% of it, to the nearest 0.25% with ties up.

// VM20NPRRaw is VM-20 3.C.2.b's unrounded rate on the 3.C.2.a calendar-year
// rate a: a + 1.50%, not above 125% of a.
func VM20NPRRaw(a BP) Raw { return min(RawBP(a)+RawBP(150), RawBP(a)*5/4) }

// VM20NPRRate is VM-20 3.C.2.b's rate on the 3.C.2.a calendar-year rate a:
// VM20NPRRaw to the nearest 0.25%, an exact midpoint rounding up. (Rounding
// 125% of a before taking the lesser gives the same rate: a is a multiple of
// 0.25%, so a + 1.50% is one.)
func VM20NPRRate(a BP) BP { return Round(VM20NPRRaw(a), 25, TieHalfUp) }

// --- Annuity and GIC valuation rates ----------------------------------------

// AnnuityPlan is an annuity's plan type (A, B or C).
type AnnuityPlan byte

const (
	PlanA AnnuityPlan = 'A'
	PlanB AnnuityPlan = 'B'
	PlanC AnnuityPlan = 'C'
)

// AnnuityDurationBand is an annuity guarantee-duration band.
type AnnuityDurationBand int

const (
	// AnnuityBand5OrLess is a guarantee duration of 5 years or less.
	AnnuityBand5OrLess AnnuityDurationBand = iota
	// AnnuityBand5To10 is over 5 and at most 10 years.
	AnnuityBand5To10
	// AnnuityBand10To20 is over 10 and at most 20 years.
	AnnuityBand10To20
	// AnnuityBandOver20 is over 20 years.
	AnnuityBandOver20
)

// AnnuityBandOf bands an annuity guarantee duration in whole years: 5 or
// less, over 5 to 10, over 10 to 20, over 20.
func AnnuityBandOf(years int) AnnuityDurationBand {
	switch {
	case years <= 5:
		return AnnuityBand5OrLess
	case years <= 10:
		return AnnuityBand5To10
	case years <= 20:
		return AnnuityBand10To20
	}
	return AnnuityBandOver20
}

// GradedRateCap is AG IX-B ¶6(b)'s cap on the graded method's solved rate:
// 115% of the level Plan Type A rate, exact in Raw units.
func GradedRateCap(level BP) Raw { return RawBP(level) * 115 / 100 }

// AnnuityBasis is the annuity valuation basis.
type AnnuityBasis string

const (
	// IssueYearBasis values each contract at its issue year's rate.
	IssueYearBasis AnnuityBasis = "issue_year"
	// ChangeInFundBasis values each year's change in fund at that year's rate.
	ChangeInFundBasis AnnuityBasis = "change_in_fund"
)

// annuityWeight is W by plan and band, in thousandths; cifAddOn the
// change-in-fund add-on by plan; noFutureAddOn the add-on for no guarantee
// on future premiums, for a contract with cash settlement only.
var (
	annuityWeight = map[AnnuityPlan][4]int64{
		PlanA: {800, 750, 650, 450},
		PlanB: {600, 600, 500, 350},
		PlanC: {500, 500, 450, 350},
	}
	cifAddOn      = map[AnnuityPlan]int64{PlanA: 150, PlanB: 250, PlanC: 50}
	noFutureAddOn = int64(50)
)

// AnnuityRateInput is one annuity valuation rate's inputs.
type AnnuityRateInput struct {
	Plan  AnnuityPlan
	Band  AnnuityDurationBand
	Basis AnnuityBasis
	// CashSettlement: the contract allows cash settlement (withdrawal). A
	// contract without it is Plan A.
	CashSettlement bool
	// FuturePremiumGuarantee: the rate is guaranteed on future premiums.
	FuturePremiumGuarantee bool
	// Ref12, Ref36: the 12- and 36-month averages ending June 30 of the
	// issue year.
	Ref12, Ref36 BP
	Tie          TieRule
}

// Check says whether the input's plan, band and basis are known values.
func (in *AnnuityRateInput) Check() error {
	var errs []error
	if _, ok := annuityWeight[in.Plan]; !ok {
		errs = append(errs, fmt.Errorf("annuity plan %q is not one of A, B, C", string(in.Plan)))
	}
	if in.Band < AnnuityBand5OrLess || in.Band > AnnuityBandOver20 {
		errs = append(errs, fmt.Errorf("annuity duration band %d is not one of the four bands", in.Band))
	}
	if in.Basis != IssueYearBasis && in.Basis != ChangeInFundBasis {
		errs = append(errs, fmt.Errorf("annuity basis %q is not one of issue_year, change_in_fund", in.Basis))
	}
	if _, err := ParseTieRule(string(in.Tie)); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// annuityWeightOf is the input's W, add-ons included, in thousandths.
func (in *AnnuityRateInput) weight() int64 {
	w := annuityWeight[in.Plan][in.Band]
	if in.Basis == ChangeInFundBasis {
		w += cifAddOn[in.Plan]
	}
	if !in.FuturePremiumGuarantee && in.CashSettlement {
		w += noFutureAddOn
	}
	return w
}

// AnnuityValuationRaw is the unrounded annuity valuation rate. It panics on
// an input Check refuses.
func AnnuityValuationRaw(in *AnnuityRateInput) Raw {
	if err := in.Check(); err != nil {
		panic("reserves.AnnuityValuationRaw: " + err.Error())
	}
	w := in.weight()
	if in.Basis == IssueYearBasis && in.CashSettlement && in.Band >= AnnuityBand10To20 {
		return lifeFormula(min(in.Ref12, in.Ref36), w)
	}
	return annuityFormula(in.Ref12, w)
}

// AnnuityValuationRate is the annuity valuation rate: the raw rate rounded to
// the nearest 0.25% by in.Tie; no stickiness. It panics on an input Check
// refuses.
func AnnuityValuationRate(in AnnuityRateInput) BP {
	return Round(AnnuityValuationRaw(&in), 25, in.Tie)
}

// SPIARaw is the unrounded pre-2018 SPIA rate, 3% + 0.80 × (R − 3%), on the
// 12-month average ending June 30 of the issue year.
func SPIARaw(ref12 BP) Raw { return annuityFormula(ref12, 800) }

// SPIARate is SPIARaw rounded to the nearest 0.25% by tie.
func SPIARate(ref12 BP, tie TieRule) BP { return Round(SPIARaw(ref12), 25, tie) }

// --- Model 805 ----------------------------------------------------------------

// Model805Rate is the Model 805 nonforfeiture rate: the 5-year CMT rounded to
// the nearest 0.05% (ties up), less 1.25% and indexedExtra, the smaller of
// that and 3%, and not below floor. floor has no default (0.15% or 1.00% by
// state).
func Model805Rate(cmt, floor, indexedExtra BP) BP {
	r := Round(RawBP(cmt), 5, TieHalfUp) - 125 - indexedExtra
	return max(floor, min(300, r))
}

// --- VM-V payout rates --------------------------------------------------------

// VMVRaw is the unrounded non-jumbo VM-V rate R + S − D − E.
func VMVRaw(r, s, d, e Raw) Raw { return r + s - d - e }

// VMVRate is the non-jumbo VM-V rate R + S − D − E, nearest 0.25%, ties up.
// The components are Raw: published ones carry up to five decimals of
// percent.
func VMVRate(r, s, d, e Raw) BP { return Round(VMVRaw(r, s, d, e), 25, TieHalfUp) }

// VMVJumboRate is the jumbo VM-V rate Iq + Cd − Cq, nearest 0.01%, ties up.
func VMVJumboRate(iq, cd, cq Raw) BP { return Round(iq+cd-cq, 1, TieHalfUp) }

// VMVBucket is a contract's VM-V bucket ('A'–'D') and its reference period in
// whole years: referencePeriodMonths rounded to years by round, then the
// column (0–5, 6–10, 11–15, 16+) and, for a life-contingent contract, the row
// of issueAge (90+, 80–89, 70–79, under 70; see VMVBucketAge for the age's
// readings). It panics on a negative reference period or an unknown tie rule.
func VMVBucket(lifeContingent bool, issueAge int, referencePeriodMonths int, round TieRule) (rpYears int, bucket byte) {
	if referencePeriodMonths < 0 {
		panic(fmt.Sprintf("reserves.VMVBucket: reference period %d months is negative", referencePeriodMonths))
	}
	// Months to whole years: the months as Raw, rounded to a step of 12.
	rpYears = int(Round(Raw(referencePeriodMonths)*rawPerBP, 12, round)) / 12
	col := 3
	switch {
	case rpYears <= 5:
		col = 0
	case rpYears <= 10:
		col = 1
	case rpYears <= 15:
		col = 2
	}
	row := "ABCD"
	if lifeContingent {
		switch {
		case issueAge >= 90:
		case issueAge >= 80:
			row = "BBCD"
		case issueAge >= 70:
			row = "CCCD"
		default:
			row = "DDDD"
		}
	}
	return rpYears, row[col]
}

// VMVAgeReading is how a contract's initial age for its VM-V bucket is read.
// The zero value is the default reading: the issue age, and for a joint life
// the younger.
type VMVAgeReading struct {
	// AtFirstPayment reads the initial age as the age at the first payment
	// (a DIA's age at the end of deferral) rather than at issue.
	AtFirstPayment bool
	// JointOlder reads a joint life's age as the older life's.
	JointOlder bool
}

// VMVBucketAge is the age VMVBucket takes: the issue ages of the lives
// (one, or two for a joint life), plus yearsToFirstPayment when the reading
// is the age at first payment. It panics with no ages.
func VMVBucketAge(issueAges []int, yearsToFirstPayment int, reading VMVAgeReading) int {
	if len(issueAges) == 0 {
		panic("reserves.VMVBucketAge: no ages")
	}
	age := issueAges[0]
	for _, a := range issueAges[1:] {
		if reading.JointOlder {
			age = max(age, a)
		} else {
			age = min(age, a)
		}
	}
	if reading.AtFirstPayment {
		age += yearsToFirstPayment
	}
	return age
}

// --- Reference series -----------------------------------------------------------

// RateSeries is a reference series a user supplies: a CSV whose first column
// is the key (year or quarter) and whose other columns are rates as decimals
// (0.0559 = 5.59%), each held in whole basis points. Lines starting with #
// are comments.
type RateSeries struct {
	Path string
	// Key is the first column's name: "year" or "quarter".
	Key     string
	Keys    []string
	Columns []string
	values  [][]BP // [row][column]
	row     map[string]int
	col     map[string]int
}

// LoadRateSeries reads a reference series (RateSeries).
func LoadRateSeries(path string) (*RateSeries, error) {
	f, err := yamlx.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	s, err := readRateSeries(f)
	if err != nil {
		return nil, fmt.Errorf("rate series %s: %w", path, err)
	}
	s.Path = path
	return s, nil
}

func readRateSeries(r io.Reader) (*RateSeries, error) {
	cr := yamlx.NewCSVReader(r)
	cr.Comment, cr.TrimLeadingSpace = '#', true
	head, err := cr.Read()
	if err == io.EOF {
		return nil, errors.New("the file is empty; the header must be year,<column>,... or quarter,<column>,...")
	}
	if err != nil {
		return nil, err
	}
	s := &RateSeries{row: map[string]int{}, col: map[string]int{}}
	s.Key = strings.ToLower(strings.TrimSpace(head[0]))
	if (s.Key != "year" && s.Key != "quarter") || len(head) < 2 {
		return nil, errors.New("line 1: the header must be year,<column>,... or quarter,<column>,...")
	}
	for i, h := range head[1:] {
		h = strings.TrimSpace(h)
		if h == "" {
			return nil, fmt.Errorf("the header's column %d has no name", i+2)
		}
		if _, dup := s.col[h]; dup {
			return nil, fmt.Errorf("the header names column %q twice", h)
		}
		s.col[h] = i
		s.Columns = append(s.Columns, h)
	}
	for {
		rec, err := cr.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		line, _ := cr.FieldPos(0)
		if len(s.Keys) >= yamlx.MaxRateTableRows {
			return nil, yamlx.OverLimit("rows", len(s.Keys)+1, yamlx.MaxRateTableRows, "a reference series has one row per year or quarter")
		}
		key := strings.TrimSpace(rec[0])
		if s.Key == "year" {
			if _, err := strconv.Atoi(key); err != nil {
				return nil, fmt.Errorf("line %d: year %q is not a whole number", line, key)
			}
		} else if key == "" {
			return nil, fmt.Errorf("line %d: the quarter is empty", line)
		}
		if _, dup := s.row[key]; dup {
			return nil, fmt.Errorf("line %d: %s %s is listed twice", line, s.Key, key)
		}
		vals := make([]BP, len(s.Columns))
		for j, c := range s.Columns {
			v, err := parseBP(strings.TrimSpace(rec[j+1]))
			if err != nil {
				return nil, fmt.Errorf("line %d: %s: %w", line, c, err)
			}
			vals[j] = v
		}
		s.row[key] = len(s.Keys)
		s.Keys = append(s.Keys, key)
		s.values = append(s.values, vals)
	}
	if len(s.Keys) == 0 {
		return nil, errors.New("the file has no rows")
	}
	return s, nil
}

// parseBP reads a decimal rate exactly as whole basis points: finite (through
// yamlx.ParseFinite), at most 100% either way, and with no more than four
// decimal places as a decimal.
func parseBP(text string) (BP, error) {
	if _, err := yamlx.ParseFinite(text); err != nil {
		return 0, fmt.Errorf("%q is not a %s", text, yamlx.Number(err))
	}
	x, ok := new(big.Rat).SetString(text)
	if !ok {
		return 0, fmt.Errorf("%q is not a number", text)
	}
	if x.Cmp(big.NewRat(1, 1)) > 0 || x.Cmp(big.NewRat(-1, 1)) < 0 {
		return 0, fmt.Errorf("%q is not a rate: rates are decimals (0.0559 for 5.59%%), at most 1 either way", text)
	}
	x.Mul(x, big.NewRat(rawPerBP, 1))
	if !x.IsInt() {
		return 0, fmt.Errorf("%q has more than 4 decimal places: a reference rate is whole basis points (0.0559 for 5.59%%)", text)
	}
	return BP(x.Num().Int64()), nil
}

// Value is the series' rate for key in column.
func (s *RateSeries) Value(key, column string) (BP, error) {
	j, ok := s.col[column]
	if !ok {
		return 0, fmt.Errorf("rate series %s has no column %q (it has %s)", s.Path, column, strings.Join(s.Columns, ", "))
	}
	i, ok := s.row[key]
	if !ok {
		return 0, fmt.Errorf("rate series %s has no %s %s", s.Path, s.Key, key)
	}
	return s.values[i][j], nil
}

// Year is Value for a year-keyed series.
func (s *RateSeries) Year(year int, column string) (BP, error) {
	return s.Value(strconv.Itoa(year), column)
}

// Years is a year-keyed series' years, in order.
func (s *RateSeries) Years() ([]int, error) {
	if s.Key != "year" {
		return nil, fmt.Errorf("rate series %s is keyed by %s, not year", s.Path, s.Key)
	}
	ys := make([]int, len(s.Keys))
	for i, k := range s.Keys {
		ys[i], _ = strconv.Atoi(k) // checked at load
	}
	sort.Ints(ys)
	return ys, nil
}

// Averages is a year-keyed series' 12- and 36-month averages from columns
// col12 and col36, by year.
func (s *RateSeries) Averages(col12, col36 string) (map[int]RateAverages, error) {
	ys, err := s.Years()
	if err != nil {
		return nil, err
	}
	out := make(map[int]RateAverages, len(ys))
	for _, y := range ys {
		a12, err := s.Year(y, col12)
		if err != nil {
			return nil, err
		}
		a36, err := s.Year(y, col36)
		if err != nil {
			return nil, err
		}
		out[y] = RateAverages{M12: a12, M36: a36}
	}
	return out, nil
}
