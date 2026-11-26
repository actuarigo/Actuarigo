package projection

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// US1d §3.5: a line on prudent-estimate mortality (a company table graded
// toward the 2015 VBT on VM-20's weights and margins) dies at the rates
// weighted by hand: W × company × (1 + company margin) + (1 − W) ×
// industry × (1 + industry margin), times the lives in force.
func TestPrudentMortalityDeaths(t *testing.T) {
	dir := t.TempDir()
	var com strings.Builder
	com.WriteString(selectTestHeader)
	q := func(a float64) float64 { return math.Round(math.Min(1, 0.0004*math.Exp(0.085*(a-18)))*1e8) / 1e8 }
	for x := 18; x <= 95; x++ {
		fmt.Fprintf(&com, "%d,1,%g\n%d,2,%g\n%d,3,%g\n", x, q(float64(x)-0.5), x, q(float64(x)+0.6), x, q(float64(x+2)))
	}
	vbt, err := filepath.Abs("../tables/USA_Mortality/2015_vbt_anb.csv")
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"company.csv": com.String(),
		"basis.yaml": "basis_name: prudent\nmortality:\n  table: company.csv\n  toward:\n    table: " + vbt +
			"\n    credibility: 0.96\n    claims_duration: 30\n",
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	b, err := assumptions.LoadBasis(filepath.Join(dir, "basis.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	company, err := assumptions.ReadSelectUltimateCSV("company", strings.NewReader(com.String()))
	if err != nil {
		t.Fatal(err)
	}
	industryAll, err := assumptions.LoadSelectUltimateCSV(vbt)
	if err != nil {
		t.Fatal(err)
	}
	industry, err := industryAll.For("", assumptions.TableKey{Sex: assumptions.Male, Smoker: assumptions.Nonsmoker})
	if err != nil {
		t.Fatal(err)
	}
	// VM-20 9.C.6, typed: Bühlmann margins at 96% and the industry
	// margins, by attained age band (ages 40 to 90).
	companyMargin := func(a int) float64 {
		bands := []struct {
			from int
			m    float64
		}{{0, 0.046}, {46, 0.046}, {48, 0.046}, {50, 0.045}, {52, 0.044}, {54, 0.043}, {56, 0.043}, {58, 0.042}, {60, 0.041}, {62, 0.040}, {64, 0.039},
			{66, 0.038}, {68, 0.037}, {70, 0.036}, {72, 0.035}, {74, 0.034}, {76, 0.033}, {78, 0.032}, {80, 0.031}, {82, 0.029}, {84, 0.028}, {86, 0.027}, {88, 0.026}, {90, 0.024}}
		m := 0.0
		for _, b := range bands {
			if a >= b.from {
				m = b.m
			}
		}
		return m
	}
	industryMargin := func(a int) float64 {
		bands := []struct {
			from int
			m    float64
		}{{0, 0.204}, {46, 0.202}, {48, 0.200}, {50, 0.198}, {52, 0.196}, {54, 0.192}, {56, 0.189}, {58, 0.185}, {60, 0.182}, {62, 0.178}, {64, 0.174},
			{66, 0.169}, {68, 0.165}, {70, 0.161}, {72, 0.156}, {74, 0.151}, {76, 0.146}, {78, 0.141}, {80, 0.136}, {82, 0.130}, {84, 0.125}, {86, 0.119}, {88, 0.113}, {90, 0.107}}
		m := 0.0
		for _, b := range bands {
			if a >= b.from {
				m = b.m
			}
		}
		return m
	}
	// Issued at 35, five years before the valuation date: S = 30, E = M =
	// 40, G = Z = 55 (the guidance note's Example 1).
	weight := func(year int) float64 {
		switch {
		case year <= 40:
			return 1
		case year <= 55:
			return float64(56-year) / 16
		}
		return 0
	}
	mp := ModelPoint{ID: "p", IssueAge: 35, Sex: assumptions.Male, Smoker: assumptions.Nonsmoker, Face: 100000, PolicyCount: 1, DurationMonths: 60}
	r, err := Project(mp, b, Config{Product: ProductWholeLife, HorizonMonths: 12 * 50})
	if err != nil {
		t.Fatal(err)
	}
	f := &r.Flows
	for m := 0; m < 12*50; m += 7 {
		year := (mp.DurationMonths+m)/12 + 1
		age := 35 + year - 1
		w := weight(year)
		qc := company.Qx(35, year) * (1 + companyMargin(age))
		qi := industry.Qx(35, year) * (1 + industryMargin(age))
		want := w*qc + (1-w)*qi
		if math.Abs(f.QxAnnual[m]-want) > 1e-15 {
			t.Fatalf("month %d (policy year %d): q %v, want %v × %v + %v × %v = %v", m, year, f.QxAnnual[m], w, qc, 1-w, qi, want)
		}
		deaths := f.InForce[m] * (1 - math.Pow(1-want, 1.0/12))
		if math.Abs(f.Deaths[m]-deaths) > 1e-12*math.Max(1, deaths) {
			t.Fatalf("month %d: deaths %v, want %v in force × the monthly rate = %v", m, f.Deaths[m], f.InForce[m], deaths)
		}
	}
}
