package assumptions

import (
	"math"
	"strings"
	"testing"
)

// last_year: factors are the uncapped ones up to it and its factor after.
func TestImprovementLastYear(t *testing.T) {
	s, err := ReadImprovementScaleCSV("s", strings.NewReader(scaleCSV))
	if err != nil {
		t.Fatal(err)
	}
	for name, mi := range map[string]MortalityImprovement{
		"flat":  MortalityImprovement{Rate: 0.01, Type: Generational, BaseYear: 2020}.withFlatFactors(),
		"scale": {Scale: s, Type: Generational, BaseYear: 2020},
	} {
		capped := mi
		capped.LastYear = 2030
		for _, age := range []int{59, 60, 61, 70} {
			for y := 2010; y <= 2060; y++ {
				want := mi.Factor(age, min(y, 2030), 0)
				if got := capped.Factor(age, y, 0); got != want {
					t.Errorf("%s: factor(age %d, %d) = %v, want %v", name, age, y, got, want)
				}
				if y <= 2030 && capped.Factor(age, y, 0) != mi.Factor(age, y, 0) {
					t.Errorf("%s: factor(age %d, %d) moved before last_year", name, age, y)
				}
			}
		}
		// Static: the cap applies to the valuation year.
		capped.Type, mi.Type = Static, Static
		if got, want := capped.Factor(60, 2050, 2040), mi.Factor(60, 2050, 2030); got != want {
			t.Errorf("%s static: factor = %v, want the 2030 factor %v", name, got, want)
		}
		if got, want := capped.Factor(60, 2050, 2025), mi.Factor(60, 2050, 2025); got != want {
			t.Errorf("%s static: factor = %v, want the valuation year's %v", name, got, want)
		}
	}
	// The flat factors in numbers: 0.99^10 from 2030 on.
	mi := MortalityImprovement{Rate: 0.01, Type: Generational, BaseYear: 2020, LastYear: 2030}.withFlatFactors()
	if got := mi.Factor(60, 2045, 0); math.Abs(got-math.Pow(0.99, 10)) > 1e-15 {
		t.Errorf("flat factor in 2045 = %v, want 0.99^10", got)
	}
}

func TestLoadBasisImprovementLastYear(t *testing.T) {
	with := func(v string) string {
		return strings.Replace(validYAML, "    base_year: 2000\n", "    base_year: 2000\n    last_year: "+v+"\n", 1)
	}
	b, err := LoadBasis(writeBasis(t, strings.Replace(with("2010"), "rate: 0.00", "rate: 0.01", 1)))
	if err != nil {
		t.Fatal(err)
	}
	pb, err := b.For(Policy{Sex: Male, IssueAge: 60})
	if err != nil {
		t.Fatal(err)
	}
	if r := pb.Mortality.Qx(60, 1, 2040, 2040); math.Abs(r.Improvement-math.Pow(0.99, 10)) > 1e-15 {
		t.Fatalf("improvement %v, want 0.99^10", r.Improvement)
	}
	for name, c := range map[string]struct{ value, want string }{
		"before base_year": {"1999", "last_year 1999 is before base_year 2000"},
		"after 2300":       {"2301", "last_year 2301 is outside 1900-2300"},
		"not an integer":   {"2040.5", "last_year 2040.5 is not a whole calendar year"},
		"infinite":         {".inf", "not a finite number"},
	} {
		_, err := LoadBasis(writeBasis(t, with(c.value)))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err %v, want %q", name, err, c.want)
		}
	}
}
