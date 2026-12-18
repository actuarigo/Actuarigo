package assumptions

import (
	"math"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// ExperienceMortality is one policy's experience (best-estimate) mortality:
// a select & ultimate table, a scalar, an improvement and an additive load.
// It is the one place mortality rates are built: Qx gives the annual rate
// for a policy year and calendar year, and Schedule the rate for each
// month, which is what every product's projection uses.
// Valuation mortality is separate and lives with each valuation basis in the
// reserves package.
type ExperienceMortality struct {
	RatedAgeGradeOff *RatedAgeGradeOff // experience assumptions only; used by RatedSchedule
	Table            *SelectUltimateTable
	Scalar           float64 // multiplies every table rate; 1.00 = table as published
	Improvement      MortalityImprovement
	// Additive is added to the annual q after the scalar and improvement, for
	// loads such as COVID excess deaths (CED); 0.0005 = 0.5 per 1,000.
	Additive float64
	// Monthly is how the annual q is turned into monthly rates.
	Monthly MonthlyMethod
}

// MonthlyMethod says how an annual q is spread over the months of a year.
type MonthlyMethod string

const (
	// Exponential assumes a constant force of mortality over the year: every
	// month has the same rate, 1 − (1 − q)^(1/12).
	Exponential MonthlyMethod = "exponential"
	// UDD spreads the year's deaths (or lapses) evenly through it: in month
	// j (0-11) of the policy year the rate is (q/12) / (1 − j·q/12), so the
	// year's survivors are exactly 1 − q (see UDDMonthly).
	UDD MonthlyMethod = "udd"
)

// parseMonthlyMethod reads the monthly conversion at key. Not Choice:
// constant_force is an alias of exponential.
func parseMonthlyMethod(key, s string) (MonthlyMethod, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "exponential", "constant_force":
		return Exponential, nil
	case "udd":
		return UDD, nil
	}
	return "", yamlx.ChoiceError(key, s, string(Exponential), string(UDD))
}

// MortalityRate breaks an annual q into its components.
type MortalityRate struct {
	Table       float64 // rate read from the select & ultimate table
	Scalar      float64 // mortality scalar
	Improvement float64 // improvement factor
	Additive    float64 // additive load on the annual q
	Q           float64 // Table × Scalar × Improvement + Additive, kept within [0, 1]
}

// Qx returns the annual experience mortality rate for a life issued at
// issueAge in the given 1-based policy year:
//
//	q = table(issue age, policy year) × scalar × improvement factor + additive,
//
// kept within [0, 1]. Where the table ends (Ended: an attained age past its
// last age, or a table rate of 1) q is 1, whatever the adjustments: no life
// outlives its table.
//
// calendarYear is the year the rate applies in; valuationYear is the year of
// the valuation date (static improvement holds rates there).
func (m ExperienceMortality) Qx(issueAge, policyYear, calendarYear, valuationYear int) MortalityRate {
	r := MortalityRate{
		Table:       m.Table.Qx(issueAge, policyYear),
		Scalar:      m.Scalar,
		Improvement: m.Improvement.Factor(issueAge+policyYear-1, calendarYear, valuationYear),
		Additive:    m.Additive,
	}
	r.Q = math.Max(0, math.Min(1, r.Table*r.Scalar*r.Improvement+r.Additive))
	if r.Table >= 1 || m.Table.pastLastAge(issueAge, policyYear) {
		r.Q = 1
	}
	return r
}

// LastAttainableAge is the last attained age a life issued at issueAge can
// reach on this mortality: the table's (SelectUltimateTable.LastAttainableAge),
// or the first age before it where the table rate × scalar + additive
// reaches 1. The improvement is left out, as it moves with the calendar year.
func (m ExperienceMortality) LastAttainableAge(issueAge int) int {
	last := m.Table.mortalityHorizonAge()
	for y := 1; issueAge+y-1 < last; y++ {
		q := m.Table.Qx(issueAge, y)
		if q >= 1 || q*m.Scalar+m.Additive >= 1 {
			return issueAge + y - 1
		}
	}
	return last
}

// MonthlyQ converts an annual q to the monthly rate in month j (0-11) of the
// policy year: the same in every month under Exponential, UDDMonthly under
// UDD.
func (m ExperienceMortality) MonthlyQ(annual float64, j int) float64 {
	if m.Monthly == UDD {
		return UDDMonthly(annual, j)
	}
	return Monthly(annual)
}

// UDDMonthly is the monthly rate in month j (0-11) of a year with annual
// rate q under a uniform distribution of decrements: of the year's q, a
// twelfth falls in each month, so the rate on the lives left at the start
// of month j is
//
//	(q/12) / (1 − j·q/12) = q / (12 − j·q),
//
// capped at 1. Twelve months leave exactly 1 − q, and q = 1 ends every
// life by the year-end (the second form makes month 11's rate exactly 1).
func UDDMonthly(q float64, j int) float64 {
	if den := 12 - float64(j)*q; den > 0 {
		return math.Min(1, q/den)
	}
	return 1
}

// MortalitySchedule gives one policy's mortality month by month. Ask for
// policy months in increasing order; the rates are rebuilt only when the
// policy year or the calendar year changes (the improvement factor moves
// with the calendar year).
//
// Under static improvement, or none, the rate cannot move with the calendar
// year, so only the policy year rebuilds it.
type MortalitySchedule struct {
	m                  ExperienceMortality
	issueAge, valYear  int
	from, calendarYear int
	byCalendarYear     bool // only generational improvement rebuilds annual rates on a calendar change
	rate               MortalityRate
	monthly            float64
	// Formula selection happens once per policy; the monthly fast path
	// uses generic cached intervals, including a graded lookup interval.
	span               uint // cached month interval length; unsigned subtraction also catches a backwards lookup
	first              int
	rateFrom, rateNext int
	rebuild            func(ExperienceMortality, int, int, int, int, int) (MortalityRate, float64, int, int)
	ratedYears         int
}

// Schedule starts the mortality schedule of a policy issued at issueAge;
// valuationYear is the year of the valuation date (static improvement holds
// rates there).
func (m ExperienceMortality) Schedule(issueAge, valuationYear int) MortalitySchedule {
	return MortalitySchedule{m: m, issueAge: issueAge, valYear: valuationYear,
		byCalendarYear: !m.Improvement.IsZero() && m.Improvement.Type != Static, rebuild: rebuildPlainMortality}
}

// Month returns the annual rate for policy month pm (0 = the issue month) in
// calendarYear, and the monthly rate in that month.
// It is small enough to inline: the rebuild, and UDD's rate, which varies
// by month, are a call of their own.
func (s *MortalitySchedule) Month(pm, calendarYear int) (MortalityRate, float64) {
	if uint(pm-s.from) >= s.span || calendarYear != s.calendarYear {
		s.month(pm, calendarYear)
	}
	return s.rate, s.monthly
}

// month is the shared slow path. Neither this nor Month selects rating
// formulas; Schedule/ RatedSchedule chose the rebuild function once.
func (s *MortalitySchedule) month(pm, calendarYear int) {
	if pm < s.rateFrom || pm >= s.rateNext || calendarYear != s.calendarYear && s.byCalendarYear {
		s.rateFrom = pm
		s.rate, s.monthly, s.first, s.rateNext = s.rebuild(s.m, s.issueAge, s.valYear, pm, calendarYear, s.ratedYears)
	}
	s.calendarYear = calendarYear
	s.from, s.span = s.rateFrom, uint(s.rateNext-s.rateFrom)
	if s.m.Monthly == UDD {
		s.monthly = s.m.MonthlyQ(s.rate.Q, (pm-s.first)%12)
		s.from, s.span = pm, 1
	}
}

func rebuildPlainMortality(m ExperienceMortality, issueAge, valYear, pm, calendarYear, _ int) (MortalityRate, float64, int, int) {
	first := pm / 12 * 12
	rate := m.Qx(issueAge, pm/12+1, calendarYear, valYear)
	return rate, m.MonthlyQ(rate.Q, pm%12), first, first + 12
}
