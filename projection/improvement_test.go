package projection

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// Scale G2 rates (SOA tables 2583 male and 2584 female, ANB) for attained
// ages 50-60, entered by hand so the expected values do not come from the
// engine's own scale reader.
var g2 = map[assumptions.Sex][]float64{
	assumptions.Male:   {0.010, 0.011, 0.011, 0.012, 0.012, 0.013, 0.013, 0.014, 0.014, 0.015, 0.015},
	assumptions.Female: {0.010, 0.010, 0.011, 0.011, 0.011, 0.012, 0.012, 0.012, 0.012, 0.013, 0.013},
}

// The fixture basis with generational Scale G2 improvement by sex from a
// 2025 base year, projecting the M50 and F50 single-pay test cells.
func TestScaleG2GenerationalProjection(t *testing.T) {
	src, err := os.ReadFile("../testdata/liability_assumptions.yaml")
	if err != nil {
		t.Fatal(err)
	}
	tables, err := filepath.Abs("../tables")
	if err != nil {
		t.Fatal(err)
	}
	body := string(src[:strings.Index(string(src), "  improvement:")]) +
		"  improvement: {scale: ../tables/USA_Improvements/scale_g2_anb.csv, type: generational, base_year: 2025}\n"
	body = strings.ReplaceAll(body, "../tables", tables)
	path := filepath.Join(t.TempDir(), "g2.yaml")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	b, err := assumptions.LoadBasis(path)
	if err != nil {
		t.Fatal(err)
	}

	f, err := os.Open("../testdata/modelpoints.csv")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	mps, err := ReadInforce(f, standardLayout(t), ProductPreneed)
	if err != nil {
		t.Fatal(err)
	}
	val, _ := yamlx.ParseDate("2026-01-31")
	const months = 120 // February 2026 to January 2036: attained ages 50-60
	for _, id := range []string{"A1_M50_G2", "A1_F50_G2"} {
		var mp ModelPoint
		for _, m := range mps {
			if m.ID == id {
				mp = m
			}
		}
		if mp.ID == "" {
			t.Fatalf("%s not in the test model points", id)
		}
		r, err := Project(mp, b, Config{Product: ProductWholeLife, HorizonMonths: months, ValuationDate: val})
		if err != nil {
			t.Fatal(err)
		}
		c := r.Flows
		for m := 0; m < months; m++ {
			age, year := c.AttainedAge[m], c.PeriodStart[m].Year()
			want := math.Pow(1-g2[mp.Sex][age-50], float64(year-2025))
			if math.Abs(c.ImproveFactor[m]-want) > 1e-14 || math.Abs(c.QxAnnual[m]-c.QxTable[m]*want) > 1e-15 {
				t.Fatalf("%s month %d (%s, age %d): factor %.15f qx %.15f, want %.15f qx %.15f", id, m,
					c.PeriodStart[m].Format(yamlx.DateLayout), age, c.ImproveFactor[m], c.QxAnnual[m], want, c.QxTable[m]*want)
			}
		}
		// Issued 2026-01-01, so policy years and calendar years step together:
		// February 2026 is policy year 1 at age 50, one year past the base
		// year; January 2036 is policy year 11 at age 60, eleven years past it.
		if c.AttainedAge[0] != 50 || c.PeriodStart[0].Year() != 2026 || c.AttainedAge[months-1] != 60 || c.PeriodStart[months-1].Year() != 2036 {
			t.Fatalf("%s: unexpected timeline: age %d in %v, age %d in %v", id,
				c.AttainedAge[0], c.PeriodStart[0], c.AttainedAge[months-1], c.PeriodStart[months-1])
		}
		t.Logf("%s: factor %.6f in Feb 2026 (age 50), %.6f in Jan 2027 (age 51), %.6f in Jan 2036 (age 60)",
			id, c.ImproveFactor[0], c.ImproveFactor[11], c.ImproveFactor[months-1])
	}
}
