package assumptions

import (
	"math"
	"strings"
	"testing"
)

// The shipped tables the Appendix A examples (the US statutory spec's
// appendix_a_worked_examples.md, R9, R10, R12, P2) are worked on.
const (
	iam2012File = "../tables/USA_Mortality/2012_iam_period_anb.csv"
	g2File      = "../tables/USA_Improvements/scale_g2_anb.csv"
	cso1980File = "../tables/USA_Mortality/1980_cso_ultimate_alb.csv"
)

func iar2012(t *testing.T) *GenTable {
	t.Helper()
	base, err := LoadSelectUltimateCSV(iam2012File)
	if err != nil {
		t.Fatal(err)
	}
	scale, err := LoadImprovementScaleCSV(g2File)
	if err != nil {
		t.Fatal(err)
	}
	g, err := GenerationalValuation(base, scale, 2012, RoundPer1000HalfUp)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

// ageRates reads an ultimate-only sex-keyed table as a vector by age
// from its first age.
func ageRates(t *testing.T, path string, sex Sex) []float64 {
	t.Helper()
	tab, err := LoadSelectUltimateCSV(path)
	if err != nil {
		t.Fatal(err)
	}
	b, err := tab.For("", TableKey{Sex: sex})
	if err != nil {
		t.Fatal(err)
	}
	if b.MinIssueAge != 0 {
		t.Fatalf("%s starts at age %d, want 0", path, b.MinIssueAge)
	}
	q := make([]float64, b.LastAge()+1)
	for x := range q {
		q[x] = b.Qx(x, 1)
	}
	return q
}

var (
	male   = TableKey{Sex: Male}
	female = TableKey{Sex: Female}
)

// perMillion is a rounded rate as an integer per million, the "exact after
// rounding" comparison.
func perMillion(q float64) int64 { return int64(math.Round(q * 1e6)) }

// R9 / P2: the 2012 IAR generational rates from the shipped 2012 IAM Period
// table and Scale G2, rounded to 3 decimals per 1,000, half up, from the
// unrounded base (Delaware Reg. 1208 §5).
func TestUSStatR9P2GenerationalIAR(t *testing.T) {
	g := iar2012(t)
	rounded := []struct {
		name      string
		age, year int
		k         TableKey
		perMil    int64 // q per million = rate per 1,000 to 3 decimals
	}{
		{"R9 male 30 in 2012", 30, 2012, male, 741},
		{"R9 male 30 in 2013", 30, 2013, male, 734},
		{"R9 male 30 in 2014", 30, 2014, male, 726},
		{"R9 female born 1990 in 2026", 36, 2026, female, 349},
		{"R9 female born 1990 in 2040", 50, 2040, female, 876},
		{"R9 female born 1950 in 2026", 76, 2026, female, 13154},
		{"R9 male 104 in 2040", 104, 2040, male, 356207},
		{"R9 male 110 in 2040 (no G2 row)", 110, 2040, male, 400000},
		{"P2 male 65 in 2026", 65, 2026, male, 6560},
		{"P2 male 70 in 2031", 70, 2031, male, 8522},
		{"P2 female 62 in 2026", 62, 2026, female, 3671},
		{"male 120 stays 1", 120, 2081, male, 1000000},
	}
	for _, c := range rounded {
		q, err := g.Q(c.age, c.year, c.k)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if perMillion(q) != c.perMil || q != float64(c.perMil)/1e6 {
			t.Errorf("%s: q = %.10g, want %d per million", c.name, q, c.perMil)
		}
	}

	// Never chained: 2014 from the rounded 2013 rate would be 0.727.
	if wrong := roundPer1000HalfUp(0.000734 * 0.99); perMillion(wrong) != 727 {
		t.Errorf("chained 2014 from the rounded 2013 rate = %v, want 0.000727 (the wrong method)", wrong)
	}

	// The female age-62 cohort from 2026, ages 62-67 (P2).
	d, err := g.Diagonal(62, 2026, female)
	if err != nil {
		t.Fatal(err)
	}
	if len(d) != 120-62+1 || d[len(d)-1] != 1 {
		t.Errorf("female 62 diagonal: %d years ending %v, want 59 ending 1", len(d), d[len(d)-1])
	}
	for i, want := range []int64{3671, 4054, 4467, 4920, 5176, 5490} {
		if perMillion(d[i]) != want {
			t.Errorf("female 62 cohort t=%d: %v, want %d per million", i, d[i], want)
		}
	}

	// Unrounded values, 1e-9 relative: against the base × (1 − G2)^n by
	// repeated multiplication, and against the appendix's printed figures
	// to half their last digit.
	unrounded := []struct {
		name      string
		age, year int
		k         TableKey
		base, g2  float64
		printed   float64 // q, as Appendix A prints it
		printedTo float64 // half its last digit
	}{
		{"male 30 2012", 30, 2012, male, 0.000741, 0.010, 0.0007410000, 5e-11},
		{"male 30 2013", 30, 2013, male, 0.000741, 0.010, 0.0007335900, 5e-11},
		{"male 30 2014", 30, 2014, male, 0.000741, 0.010, 0.0007262541, 5e-11},
		{"female 36 2026", 36, 2026, female, 0.000402, 0.010, 0.0003492358, 5e-11},
		{"female 50 2040", 50, 2040, female, 0.001161, 0.010, 0.0008762291, 5e-11},
		{"female 76 2026", 76, 2026, female, 0.015799, 0.013, 0.0131543604, 5e-11},
		{"male 65 2026", 65, 2026, male, 0.008106, 0.015, 0.0065601509, 5e-11},
		{"male 66 2027", 66, 2027, male, 0.008548, 0.015, 0.0068140917, 5e-11},
		{"male 67 2028", 67, 2028, male, 0.009076, 0.015, 0.0071264653, 5e-11},
		{"male 68 2029", 68, 2029, male, 0.009708, 0.015, 0.0075083704, 5e-11},
		{"male 69 2030", 69, 2030, male, 0.010463, 0.015, 0.0079709186, 5e-11},
		{"male 70 2031", 70, 2031, male, 0.011357, 0.015, 0.0085222056, 5e-11},
		{"male 104 2040", 104, 2040, male, 0.356207, 0, 0.356207, 5e-11},
		{"male 110 2040", 110, 2040, male, 0.4, 0, 0.4, 5e-11},
	}
	for _, c := range unrounded {
		got, err := g.Unrounded(c.age, c.year, c.k)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		want := c.base
		for n := 0; n < c.year-2012; n++ {
			want *= 1 - c.g2
		}
		if math.Abs(got-want) > 1e-9*want {
			t.Errorf("%s unrounded: %.13g, want %.13g (1e-9 relative)", c.name, got, want)
		}
		if math.Abs(got-c.printed) > c.printedTo {
			t.Errorf("%s unrounded: %.13g, Appendix A prints %.10g", c.name, got, c.printed)
		}
	}
}

// A generational table needs an ultimate-only period table and a scale by
// age only; ages outside the period table are errors, not the nearest rate.
func TestGenerationalRefuses(t *testing.T) {
	g := iar2012(t)
	if _, err := g.Q(121, 2040, male); err == nil || !strings.Contains(err.Error(), "outside the table") {
		t.Errorf("age 121: %v", err)
	}
	sel, err := ReadSelectUltimateCSV("sel.csv", strings.NewReader("# actuarigo table: 1\n# past last column: continue_by_attained_age\nissue_age,policy_year,rate\n0,1,0.1\n0,2,0.2\n1,1,0.1\n1,2,1\n"))
	if err != nil {
		t.Fatal(err)
	}
	scale, err := LoadImprovementScaleCSV(g2File)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := GenerationalValuation(sel, scale, 2012, RoundPer1000HalfUp); err == nil || !strings.Contains(err.Error(), "ultimate-only") {
		t.Errorf("select base: %v", err)
	}
	byYear, err := ReadImprovementScaleCSV("mp.csv", strings.NewReader("attained_age,calendar_year,rate\n0,2012,0.01\n0,2013,0.01\n1,2012,0.01\n1,2013,0.01\n"))
	if err != nil {
		t.Fatal(err)
	}
	base, err := LoadSelectUltimateCSV(iam2012File)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := GenerationalValuation(base, byYear, 2012, RoundPer1000HalfUp); err == nil || !strings.Contains(err.Error(), "by age only") {
		t.Errorf("scale by year: %v", err)
	}
}

// R10: ALB → ANB by averaging on the 1980 CSO male ALB table, ANB → ALB by
// the VM-22 ASPA form on the 2012 IAM male ANB table. The round trip is
// approximate, and the test says so: it is not to be "fixed" to exact.
func TestUSStatR10AgeBasisConversion(t *testing.T) {
	alb := ageRates(t, cso1980File, Male)
	anb := ALBToANB(alb)
	if len(anb) != len(alb)+1 {
		t.Fatalf("ALBToANB: %d ages, want %d (ANB to the ALB table's last age + 1)", len(anb), len(alb)+1)
	}
	for _, c := range []struct {
		age  int
		want float64
	}{{35, 0.002110}, {45, 0.004550}, {65, 0.025445}, {0, 0.002630}, {99, 0.872575}, {100, 1}} {
		if math.Abs(anb[c.age]-c.want) > 1e-12 {
			t.Errorf("1980 CSO male ANB %d = %.15g, want %v (1e-12)", c.age, anb[c.age], c.want)
		}
	}

	iam := ageRates(t, iam2012File, Male)
	albIAM := ANBToALB(iam)
	if len(albIAM) != len(iam) || albIAM[len(albIAM)-1] != 1 {
		t.Errorf("ANBToALB: %d ages ending %v, want %d ending 1", len(albIAM), albIAM[len(albIAM)-1], len(iam))
	}
	for _, c := range []struct {
		age  int
		want float64
	}{{65, 0.008326}, {85, 0.063566}} {
		if math.Abs(albIAM[c.age]-c.want) > 1e-6 {
			t.Errorf("2012 IAM male ALB %d = %.9g, want %v (1e-6)", c.age, albIAM[c.age], c.want)
		}
	}

	// The round trip is off by +0.000007 at 45: approximate by design.
	back := ANBToALB(anb)
	if diff := back[45] - alb[45]; diff <= 0 || math.Abs(diff-0.000007) > 5e-7 {
		t.Errorf("round trip at 45: %+.9f, want +0.000007 (approximate, not exact)", diff)
	}

	got, conv := ConvertAgeBasis(alb, ALB, ANB)
	if !conv || len(got) != len(anb) || got[45] != anb[45] {
		t.Errorf("ConvertAgeBasis alb -> anb: converted %v", conv)
	}
	got, conv = ConvertAgeBasis(iam, ANB, ALB)
	if !conv || got[65] != albIAM[65] {
		t.Errorf("ConvertAgeBasis anb -> alb: converted %v", conv)
	}
	if got, conv = ConvertAgeBasis(iam, ANB, ANB); conv || &got[0] != &iam[0] {
		t.Errorf("ConvertAgeBasis on equal bases converted")
	}
	if b, err := ParseAgeBasis("table_age_basis", " ANB "); err != nil || b != ANB {
		t.Errorf("ParseAgeBasis anb: %v %v", b, err)
	}
	if _, err := ParseAgeBasis("table_age_basis", "age"); err == nil || !strings.Contains(err.Error(), "table_age_basis") {
		t.Errorf("ParseAgeBasis bad: %v", err)
	}
}

// R12: male 65 issued 2026 on the 2012 IAR diagonal, with a constant extra
// death rate of 0.010 (AG IX-A / IX-C), and both life expectancies.
func TestUSStatR12ConstantExtraDeaths(t *testing.T) {
	g := iar2012(t)
	std, err := g.Diagonal(65, 2026, male)
	if err != nil {
		t.Fatal(err)
	}
	if len(std) != 56 {
		t.Fatalf("diagonal from 65 has %d years, want 56 (to age 120)", len(std))
	}
	imp := WithConstantExtra(std, 0.010)
	for _, c := range []struct {
		t        int
		std, imp float64
	}{
		{0, 0.006560, 0.016560}, {1, 0.006814, 0.016814}, {2, 0.007126, 0.017126},
		{5, 0.008522, 0.018522}, {10, 0.013091, 0.023091}, {20, 0.041094, 0.051094},
		{30, 0.155308, 0.165308}, {40, 0.380000, 0.390000}, {54, 0.400000, 0.410000}, {55, 1, 1},
	} {
		if math.Abs(std[c.t]-c.std) > 1e-12 || math.Abs(imp[c.t]-c.imp) > 1e-12 {
			t.Errorf("t=%d: standard %.12g impaired %.12g, want %v / %v (1e-12)", c.t, std[c.t], imp[c.t], c.std, c.imp)
		}
	}
	for _, c := range []struct {
		name string
		q    []float64
		want float64
	}{{"standard", std, 24.236611}, {"with the extra", imp, 21.010949}} {
		e := CurtateLE(c.q)
		if math.Abs(e-c.want) > 1e-6 {
			t.Errorf("curtate life expectancy %s = %.9f, want %v (1e-6)", c.name, e, c.want)
		}
		ce, err := CompleteLE(c.q, UDD)
		if err != nil {
			t.Fatal(err)
		}
		if math.Abs(ce-(e+0.5)) > 1e-12 {
			t.Errorf("complete life expectancy %s = %.12f, want curtate + ½ = %.12f", c.name, ce, e+0.5)
		}
	}
	if _, err := CompleteLE(std, Exponential); err == nil {
		t.Error("CompleteLE under constant force: want an error")
	}
}
