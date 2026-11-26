package assumptions

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRatedAgeGradeOff(t *testing.T) {
	g := &RatedAgeGradeOff{80, 90}
	if age, rating := RatedAgeAt(80, 5, 0, nil); age != 85 || rating != 5 {
		t.Fatalf("true age 80 plus five rated years: age %d rating %v", age, rating)
	}
	for _, c := range []struct {
		pm, age   int
		remaining float64
	}{
		{0, 70, 5}, {15 * 12, 85, 5}, {16 * 12, 85, 4.5},
		{20 * 12, 87, 2.5}, {25*12 - 1, 89, 5.0 / 120}, {25 * 12, 90, 0}, {30 * 12, 95, 0},
	} {
		age, remaining := RatedAgeAt(65, 5, c.pm, g)
		if age != c.age || math.Abs(remaining-c.remaining) > 1e-12 {
			t.Errorf("month %d: age %d rating %v, want %d / %v", c.pm, age, remaining, c.age, c.remaining)
		}
	}
	if age, rating := RatedAgeAt(65, 5, 25*12, nil); age != 95 || rating != 5 {
		t.Fatalf("no grade-off: %d / %v", age, rating)
	}
	if age, rating := RatedAgeAt(65, 0, 20*12, g); age != 85 || rating != 0 {
		t.Fatalf("unrated: %d / %v", age, rating)
	}
}

func TestRatedMortalitySchedule(t *testing.T) {
	var csv strings.Builder
	csv.WriteString("attained_age,rate\n")
	for age := 0; age <= 120; age++ {
		fmt.Fprintf(&csv, "%d,%.6f\n", age, float64(age)/200)
	}
	table, err := ReadSelectUltimateCSV("age-specific", strings.NewReader(csv.String()))
	if err != nil {
		t.Fatal(err)
	}
	for _, method := range []MonthlyMethod{Exponential, UDD} {
		m := ExperienceMortality{Table: table, Scalar: 0.8, Additive: 0.001, Monthly: method,
			RatedAgeGradeOff: &RatedAgeGradeOff{80, 90},
			Improvement:      MortalityImprovement{Rate: 0.01, Type: Generational, BaseYear: 2026}}
		s := m.RatedSchedule(80, 4, 2026)
		// A four-year rating crosses whole lookup ages between policy
		// anniversaries. Check every month, including schedule cache changes.
		lastAge, ageStart := -1, 0
		for pm := 0; pm < 15*12; pm++ {
			trueAge := 80 + float64(pm)/12
			remaining := 4 * math.Max(0, (90-trueAge)/10)
			age := int(math.Floor(trueAge + remaining + 1e-12))
			if age != lastAge {
				ageStart, lastAge = pm, age
			}
			cal := 2026 + pm/12
			q := float64(age)/200*0.8*math.Pow(0.99, float64(cal-2026)) + 0.001
			r, monthly := s.Month(pm, cal)
			wantMonthly := Monthly(q)
			if method == UDD {
				wantMonthly = UDDMonthly(q, (pm-ageStart)%12)
			}
			if math.Abs(r.Q-q) > 1e-12 || math.Abs(monthly-wantMonthly) > 1e-12 {
				t.Fatalf("%s month %d: q %v monthly %v, want %v / %v", method, pm, r.Q, monthly, q, wantMonthly)
			}
		}
	}
}

func TestLoadRatedAgeGradeOff(t *testing.T) {
	for _, c := range []struct {
		block string
		valid bool
	}{
		{"{start_age: 80, end_age: 90}", true},
		{"{start_age: 0, end_age: 90}", true},
		{"{start_age: 90, end_age: 80}", false},
		{"{start_age: 80, end_age: 80}", false},
		{"{start_age: -1, end_age: 90}", false},
		{"{start_age: 80, end_age: 121}", false},
		{"{start_age: 80}", false}, {"{end_age: 90}", false}, {"{}", false},
		{"{start_age: 80.5, end_age: 90}", false},
		{"{start_age: 80, end_age: 90, unknown: 1}", false},
	} {
		p := filepath.Join(t.TempDir(), "basis.yaml")
		body := "discount_rate: 0.05\nexpenses: {per_policy_annual: 0, pct_of_premium: 0, inflation: 0, acquisition: {per_policy: 0, per_1000_face: 0, pct_of_first_year_premium: 0}}\ncommissions: {upfront_pct_of_premium: 0, trail_pct_of_premium_by_policy_year: []}\nmortality:\n  rated_age_grade_off: " + c.block + "\n"
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		b, err := LoadBasis(p)
		if (err == nil) != c.valid {
			t.Errorf("%s: error %v", c.block, err)
			continue
		}
		if err == nil {
			m, err := b.MortalityFor(Policy{IssueAge: 65})
			if err != nil || m.RatedAgeGradeOff == nil || m.RatedAgeGradeOff.EndAge != 90 {
				t.Fatalf("resolved mortality: %+v, %v", m, err)
			}
		}
	}
}

func TestRatedUDDAgeYearPhase(t *testing.T) {
	var csv strings.Builder
	csv.WriteString("attained_age,rate\n")
	for age := 0; age <= 120; age++ {
		fmt.Fprintf(&csv, "%d,0.12\n", age)
	}
	table, err := ReadSelectUltimateCSV("flat", strings.NewReader(csv.String()))
	if err != nil {
		t.Fatal(err)
	}
	m := ExperienceMortality{Table: table, Scalar: 1, Monthly: UDD, RatedAgeGradeOff: &RatedAgeGradeOff{80, 90}}
	s := m.RatedSchedule(80, 4, 2026)
	for pm := 0; pm <= 25; pm++ {
		_, q := s.Month(pm, 2026+pm/12)
		if pm == 24 || pm == 25 {
			// Effective age 85 begins at policy month 20, not 24.
			want := UDDMonthly(0.12, pm-20)
			if math.Abs(q-want) > 1e-15 {
				t.Fatalf("month %d: got %v, want age-year month %d: %v", pm, q, pm-20, want)
			}
			fresh := m.RatedSchedule(80, 4, 2026)
			_, restart := fresh.Month(pm, 2026+pm/12)
			if q != restart {
				t.Fatalf("in-force restart at %d changed UDD phase: %v != %v", pm, q, restart)
			}
		}
	}
}
