package assumptions

import (
	"errors"
	"fmt"
	"math"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// RatedAgeGradeOff reduces an experience mortality age rating linearly
// between true attained ages StartAge and EndAge. It never changes a
// valuation mortality basis. A nil grade-off retains the full rating.
type RatedAgeGradeOff struct {
	StartAge int `yaml:"start_age" blank:"0" blankclass:"feature"`
	EndAge   int `yaml:"end_age" blank:"0" blankclass:"feature"`
}

// RatedAgeGrading is the basis' grade-off (mortality.rated_age_grade_off):
// each age can vary by policy (UI03: a value, rules, a column of the
// in-force file or a table). For resolves a policy's grade-off once, where
// its basis is built; both ages one value for every policy share one
// grade-off, so the per-policy path allocates nothing.
type RatedAgeGrading struct {
	StartAge, EndAge Varying[float64]
	flat             *RatedAgeGradeOff // both ages one value: the grade-off every policy takes
}

// FlatRatedAgeGradeOff is a grading with the same grade-off for every
// policy (g; nil for none).
func FlatRatedAgeGradeOff(g *RatedAgeGradeOff) *RatedAgeGrading {
	if g == nil {
		return nil
	}
	return &RatedAgeGrading{StartAge: Flat(float64(g.StartAge)), EndAge: Flat(float64(g.EndAge)), flat: g}
}

// For is the policy's grade-off; nil without one.
func (g *RatedAgeGrading) For(p Policy) (*RatedAgeGradeOff, error) {
	if g == nil {
		return nil, nil
	}
	if g.flat != nil {
		return g.flat, nil
	}
	switch none := [2]bool{g.StartAge.asLeftOut(p), g.EndAge.asLeftOut(p)}; none {
	case [2]bool{true, true}: // rules with no value, or no table row: the full rating, as both keys left out
		return nil, nil
	case [2]bool{true, false}, [2]bool{false, true}:
		return nil, fmt.Errorf("%s needs both start_age and end_age (one is blank for this policy)", gradeOffKey)
	}
	s, err1 := g.StartAge.For(p)
	e, err2 := g.EndAge.For(p)
	if err := errors.Join(err1, err2); err != nil {
		return nil, err
	}
	out := &RatedAgeGradeOff{StartAge: int(s), EndAge: int(e)}
	if err := out.Validate(); err != nil {
		return nil, fmt.Errorf("%w (start_age %d, end_age %d for this policy)", err, out.StartAge, out.EndAge)
	}
	return out, nil
}

// Validate checks the grade-off every policy takes; one that varies by
// policy is checked per policy (For).
func (g *RatedAgeGrading) Validate() error {
	if g == nil {
		return nil
	}
	return g.flat.Validate()
}

type ratedAgeGradeOffFile struct {
	StartAge *Varying[float64] `yaml:"start_age" operator:"base" blank:"full rating" blankclass:"feature"`
	EndAge   *Varying[float64] `yaml:"end_age" operator:"base" blank:"full rating" blankclass:"feature"`
}

const gradeOffKey = "mortality.rated_age_grade_off"

func (f *ratedAgeGradeOffFile) build() (*RatedAgeGrading, error) {
	if f == nil {
		return nil, nil
	}
	if f.StartAge == nil || f.EndAge == nil {
		return nil, fmt.Errorf("%s needs both start_age and end_age", gradeOffKey)
	}
	g := &RatedAgeGrading{StartAge: f.StartAge.Named(gradeOffKey + ".start_age"), EndAge: f.EndAge.Named(gradeOffKey + ".end_age")}
	// Each age whole and in 0..120 (its values, and each read per policy);
	// start_age < end_age per policy (For).
	age := func(key string, x float64) error {
		if math.Trunc(x) != x || x < 0 || x > 120 {
			return &yamlx.ValueError{Key: key, Value: x, Rule: "must be a whole age from 0 to 120"}
		}
		return nil
	}
	if err := errors.Join(append(Check(&g.StartAge, gradeOffKey+".start_age", age), Check(&g.EndAge, gradeOffKey+".end_age", age)...)...); err != nil {
		return g, err
	}
	if g.StartAge.IsFlat() && g.EndAge.IsFlat() && !g.StartAge.HasNoValue() && !g.EndAge.HasNoValue() {
		g.flat = &RatedAgeGradeOff{StartAge: int(g.StartAge.Values()[0]), EndAge: int(g.EndAge.Values()[0])}
		return g, g.flat.Validate()
	}
	return g, nil
}

func (g *RatedAgeGradeOff) Validate() error {
	if g != nil && (g.StartAge < 0 || g.EndAge <= g.StartAge || g.EndAge > 120) {
		return fmt.Errorf("mortality.rated_age_grade_off needs 0 <= start_age < end_age <= 120")
	}
	return nil
}

// RatedAgeAt returns the whole mortality lookup age and remaining age
// rating at policy month pm. True age advances monthly from issueAge;
// ratedYears is the rate-up in whole years (0 means unrated). The effective
// age is rounded DOWN to a whole year; mortality rates are not interpolated.
func RatedAgeAt(issueAge, ratedYears, pm int, grade *RatedAgeGradeOff) (int, float64) {
	trueMonths := issueAge*12 + max(0, pm)
	offset := max(0, ratedYears)
	remaining := float64(offset)
	if grade != nil && trueMonths > grade.StartAge*12 {
		remaining *= float64(max(0, grade.EndAge*12-trueMonths)) / float64((grade.EndAge-grade.StartAge)*12)
	}
	// Do the flooring with integer arithmetic while grading. This avoids
	// floating-point rounding moving an exact birthday to the previous age.
	if grade != nil && trueMonths > grade.StartAge*12 && trueMonths < grade.EndAge*12 {
		span := int64((grade.EndAge - grade.StartAge) * 12)
		num := int64(trueMonths)*span + int64(offset*12)*int64(grade.EndAge*12-trueMonths)
		return int(num / (12 * span)), remaining
	}
	return int(math.Floor(float64(trueMonths)/12 + remaining)), remaining
}

// CheckRatedIssueAge gives the original rated issue age the same strict
// coverage check as the true issue age. During grade-off every surrogate
// select issue age lies between these endpoints, so both endpoint checks
// also cover every select row that can subsequently be read.
func (m ExperienceMortality) CheckRatedIssueAge(issueAge, ratedYears int) error {
	if ratedYears <= 0 {
		return nil
	}
	_, err := m.Table.QxStrict(issueAge+ratedYears, 1)
	return err
}

// RatedSchedule chooses the plain, constant-rating or graded schedule once
// per policy. All return the shared schedule, whose Month remains inlinable.
// Call CheckRatedIssueAge before using a positive rating.
func (m ExperienceMortality) RatedSchedule(issueAge, ratedYears, valuationYear int) MortalitySchedule {
	if ratedYears <= 0 {
		return m.Schedule(issueAge, valuationYear)
	}
	if m.RatedAgeGradeOff == nil {
		return m.Schedule(issueAge+ratedYears, valuationYear)
	}
	s := m.Schedule(issueAge, valuationYear)
	s.rebuild = rebuildGradedMortality
	s.ratedYears = ratedYears
	return s
}

// ratedAgeWindow follows consecutive months with the same whole mortality
// age. Windows are found only on a cache rebuild, never on each payment
// month. Looking back to issue seeds UDD's age-year phase correctly for
// an in-force record and preserves the rolled projection identity.
type ratedAgeWindow struct {
	issueAge, ratedYears int
	grade                *RatedAgeGradeOff
	age, first, next     int
}

func (w *ratedAgeWindow) at(pm int) int {
	age, _ := RatedAgeAt(w.issueAge, w.ratedYears, pm, w.grade)
	return age
}

func (w *ratedAgeWindow) set(pm int) {
	if pm >= w.first && pm < w.next {
		return
	}
	w.age, w.first, w.next = w.at(pm), pm, pm+1
	for w.first > 0 && w.at(w.first-1) == w.age {
		w.first--
	}
	for w.at(w.next) == w.age {
		w.next++
	}
}

func rebuildGradedMortality(m ExperienceMortality, issueAge, valYear, pm, calendarYear, ratedYears int) (MortalityRate, float64, int, int) {
	w := ratedAgeWindow{issueAge: issueAge, ratedYears: ratedYears, grade: m.RatedAgeGradeOff}
	w.set(pm)
	// Keep actual select duration; only the table lookup age is rated.
	rate := m.Qx(w.age-pm/12, pm/12+1, calendarYear, valYear)
	return rate, m.MonthlyQ(rate.Q, (pm-w.first)%12), w.first, min(w.next, (pm/12+1)*12)
}
