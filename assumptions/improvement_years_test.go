package assumptions

import (
	"math"
	"strings"
	"testing"
)

// improvement.years in closed form: a flat 0.01 from 2017 for 10 years
// from a 2026 valuation stops after 2036, whose factor is 0.99^19, and every
// later year reads it.
func TestImprovementYearsClosedForm(t *testing.T) {
	mi := MortalityImprovement{Rate: 0.01, Type: Generational, BaseYear: 2017, Years: 10}.withFlatFactors()
	want := math.Pow(0.99, 19)
	if got := mi.Factor(70, 2036, 2026); math.Abs(got-want) > 1e-15 {
		t.Fatalf("factor in 2036 = %v, want 0.99^19 = %v", got, want)
	}
	for y := 2037; y <= 2120; y++ {
		if got := mi.Factor(70, y, 2026); got != mi.Factor(70, 2036, 2026) {
			t.Errorf("factor in %d = %v, want the 2036 factor", y, got)
		}
	}
	for y := 2017; y <= 2036; y++ {
		if got, want := mi.Factor(70, y, 2026), math.Pow(0.99, float64(y-2017)); math.Abs(got-want) > 1e-15 {
			t.Errorf("factor in %d = %v, want 0.99^%d", y, got, y-2017)
		}
	}
	// Static: frozen at the valuation year, which is before the stop.
	mi.Type = Static
	if got, want := mi.Factor(70, 2050, 2026), math.Pow(0.99, 9); math.Abs(got-want) > 1e-15 {
		t.Errorf("static factor = %v, want 0.99^9", got)
	}
}

func TestLoadBasisImprovementYears(t *testing.T) {
	with := func(extra string) string {
		return strings.Replace(validYAML, "    base_year: 2000\n", "    base_year: 2000\n"+extra, 1)
	}
	b, err := LoadBasis(writeBasis(t, strings.Replace(with("    years: 10\n"), "rate: 0.00", "rate: 0.01", 1)))
	if err != nil {
		t.Fatal(err)
	}
	pb, err := b.For(Policy{Sex: Male, IssueAge: 60})
	if err != nil {
		t.Fatal(err)
	}
	// Valuation 2020: stops after 2030, 30 years from the base.
	if r := pb.Mortality.Qx(60, 1, 2040, 2020); math.Abs(r.Improvement-math.Pow(0.99, 30)) > 1e-15 {
		t.Fatalf("improvement %v, want 0.99^30", r.Improvement)
	}
	for name, c := range map[string]struct{ extra, want string }{
		"both":           {"    years: 10\n    last_year: 2040\n", "give years or last_year, not both"},
		"zero":           {"    years: 0\n", "years 0 is outside 1-400"},
		"not an integer": {"    years: 2.5\n", "years 2.5 is not a whole number of years"},
		"infinite":       {"    years: .inf\n", "not a finite number"},
	} {
		_, err := LoadBasis(writeBasis(t, with(c.extra)))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err %v, want %q", name, err, c.want)
		}
	}
}
