package assumptions

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// towardBasis writes a basis whose mortality is the company table com (a
// CSV body; "" for none) and toward (the toward block's lines, indented
// under it; "" for none), and loads it.
func towardBasis(t *testing.T, com, toward string) *Basis {
	t.Helper()
	dir := t.TempDir()
	vbt, err := filepath.Abs("../tables/USA_Mortality/2015_vbt_anb.csv")
	if err != nil {
		t.Fatal(err)
	}
	var sb strings.Builder
	sb.WriteString("basis_name: t\nmortality:\n")
	if com != "" {
		if err := os.WriteFile(filepath.Join(dir, "company.csv"), []byte(com), 0o644); err != nil {
			t.Fatal(err)
		}
		sb.WriteString("  table: company.csv\n")
	}
	if toward != "" {
		sb.WriteString("  toward:\n" + strings.ReplaceAll(toward, "VBT", vbt))
	}
	p := filepath.Join(dir, "basis.yaml")
	if err := os.WriteFile(p, []byte(sb.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	b, err := LoadBasis(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// companyCSV is a made-up select-and-ultimate company table: 2 select
// years, issue ages 18 to 95, ultimate to 97.
func companyCSV() string {
	var sb strings.Builder
	sb.WriteString("# actuarigo table: 1\n# past last column: continue_by_attained_age\nissue_age,policy_year,rate\n")
	q := func(a float64) float64 { return math.Round(math.Min(1, 0.0004*math.Exp(0.085*(a-18)))*1e8) / 1e8 }
	for x := 18; x <= 95; x++ {
		fmt.Fprintf(&sb, "%d,1,%g\n%d,2,%g\n%d,3,%g\n", x, q(float64(x)-0.5), x, q(float64(x)+0.6), x, q(float64(x+2)))
	}
	return sb.String()
}

func mortalityBlock(t *testing.T, b *Basis, k TableKey) *SelectUltimateTable {
	t.Helper()
	tbl, err := b.MortalityTable.For(Policy{Sex: k.Sex, Smoker: k.Smoker, UWClass: k.UWClass})
	if err != nil {
		t.Fatal(err)
	}
	blk, err := tbl.For("mortality.table", k)
	if err != nil {
		t.Fatal(err)
	}
	return blk
}

// The VM-20 margins typed from 9.C.6's tables (Table 1–2 Bühlmann, Table
// 3–4 Limited Fluctuation, Table 6 industry), not read from the shipped
// files: three ages each.
func TestVM20MarginsAgainstTheManual(t *testing.T) {
	m, err := vm20Margins()
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name      string
		tab       *bandTable
		age, cred int
		want      float64
	}{
		{"Bühlmann <46 at 96%", m.buhlmann, 40, 96, 0.046},
		{"Bühlmann 70–71 at 96%", m.buhlmann, 71, 96, 0.036},
		{"Bühlmann 100–101 at 96%", m.buhlmann, 100, 96, 0.017},
		{"Bühlmann 46–47 at 20%", m.buhlmann, 47, 20, 0.202},
		{"Bühlmann >105 at 99%", m.buhlmann, 110, 100, 0.006},
		{"LF <46 at 96%", m.limitedFluctuation, 40, 96, 0.040},
		{"LF 70–71 at 50%", m.limitedFluctuation, 70, 50, 0.072},
		{"LF 100–101 at 93%", m.limitedFluctuation, 101, 93, 0.014},
		{"industry 0–45", m.industry, 30, 0, 0.204},
		{"industry 76–77", m.industry, 77, 0, 0.146},
		{"industry 106 and over", m.industry, 115, 0, 0.053},
	}
	for _, c := range cases {
		if got := c.tab.at(c.age, c.cred); got != c.want {
			t.Errorf("%s: margin %v, want %v", c.name, got, c.want)
		}
	}
}

// The Grading Table typed from 9.C.7.b.i, a few rows, against the shipped
// file.
func TestVM20GradingTable(t *testing.T) {
	cases := []struct{ pct, a, b, c int }{
		{20, 10, 2, 8}, {30, 10, 2, 8}, {31, 11, 3, 8}, {49, 20, 3, 11}, {50, 20, 4, 12},
		{75, 40, 7, 18}, {87, 50, 9, 22}, {90, 50, 10, 23}, {96, 50, 10, 25}, {100, 50, 10, 25},
	}
	for _, c := range cases {
		g, err := newVM20Grading(c.pct, 0, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		if g.a != c.a || g.b != c.b || g.c != c.c {
			t.Errorf("credibility %d%%: A, B, C = %d, %d, %d, want %d, %d, %d", c.pct, g.a, g.b, g.c, c.a, c.b, c.c)
		}
	}
}

// The guidance note's examples under 9.C.7.b.vii: a policy issued at 35,
// credibility 96%, D = 30. Every value typed a second time here.
func TestVM20GradingExamples(t *testing.T) {
	ptr := func(i int) *int { return &i }
	cases := []struct {
		name            string
		e, g            *int
		s, m, z, ee, gg int
		w47             float64
	}{
		{"Example 1", nil, nil, 30, 40, 55, 40, 55, 9.0 / 16},
		{"Example 2: grading begins five years early", ptr(35), nil, 30, 40, 55, 35, 55, 9.0 / 21},
		{"Example 3: grading ends seven years early", nil, ptr(48), 30, 40, 55, 40, 48, 2.0 / 9},
	}
	for _, c := range cases {
		g, err := newVM20Grading(96, 30, c.e, c.g)
		if err != nil {
			t.Fatal(err)
		}
		if g.a != 50 || g.b != 10 || g.c != 25 {
			t.Fatalf("%s: A, B, C = %d, %d, %d, want 50, 10, 25", c.name, g.a, g.b, g.c)
		}
		s, m, z, e, gg := g.limits(35)
		if s != c.s || m != c.m || z != c.z || e != c.ee || gg != c.gg {
			t.Errorf("%s: S, M, Z, E, G = %d, %d, %d, %d, %d, want %d, %d, %d, %d, %d", c.name, s, m, z, e, gg, c.s, c.m, c.z, c.ee, c.gg)
		}
		w := g.weights(35)
		at := func(t int) float64 {
			if t <= len(w) {
				return w[t-1]
			}
			return w[len(w)-1]
		}
		if at(6) != 1 || at(c.ee) != 1 || at(c.gg+1) != 0 || at(80) != 0 {
			t.Errorf("%s: W at 6, E, G+1, 80 = %v, %v, %v, %v; want 1, 1, 0, 0", c.name, at(6), at(c.ee), at(c.gg+1), at(80))
		}
		if math.Abs(at(47)-c.w47) > 1e-15 {
			t.Errorf("%s: W_47 = %v, want %v", c.name, at(47), c.w47)
		}
		if at(c.ee+1) >= 1 || at(c.gg) <= 0 {
			t.Errorf("%s: W after E = %v, at G = %v: the grading starts after E and ends after G", c.name, at(c.ee+1), at(c.gg))
		}
		if notes := g.capNotes(); len(notes) != 0 {
			t.Errorf("%s: capped: %v", c.name, notes)
		}
	}
	// An old issue age: M and Z limited by 100 − x.
	g, _ := newVM20Grading(96, 30, nil, nil)
	if _, m, z, _, _ := g.limits(70); m != 30 || z != 30 {
		t.Errorf("issue age 70: M, Z = %d, %d, want 30, 30", m, z)
	}
}

// Credibility under 20% (19%, rounded) is the industry table with its
// margin, exactly; the company table plays no part.
func TestTowardUnderTwentyPercentIsIndustry(t *testing.T) {
	b := towardBasis(t, companyCSV(), "    table: VBT\n    credibility: 0.19\n    claims_duration: 30\n")
	vbt, err := LoadSelectUltimateCSV("../tables/USA_Mortality/2015_vbt_anb.csv")
	if err != nil {
		t.Fatal(err)
	}
	m, _ := vm20Margins()
	for _, k := range []TableKey{{Sex: Male, Smoker: Nonsmoker}, {Sex: Female}, {Sex: Female, Smoker: Smoker}} {
		got, want := mortalityBlock(t, b, k), tableBlock(t, vbt, k)
		lo, hi := issueAges(want)
		if glo, ghi := issueAges(got); glo != lo || ghi != hi || got.LastAge() != want.LastAge() {
			t.Fatalf("%+v: issue ages %d to %d, last age %d; want the industry table's %d to %d, %d", k, glo, ghi, got.LastAge(), lo, hi, want.LastAge())
		}
		for x := lo; x <= hi; x++ {
			for y := 1; x+y-1 <= want.LastAge(); y++ {
				exp := ScaledQ(want.Qx(x, y), 1+m.industry.at(x+y-1, 0))
				if want.Ended(x, y) {
					exp = 1
				}
				if q := got.Qx(x, y); q != exp {
					t.Fatalf("%+v issue age %d year %d: q %v, want the industry rate with its margin %v", k, x, y, q, exp)
				}
			}
		}
	}
	// With margins none, the industry table's own rates.
	b = towardBasis(t, companyCSV(), "    table: VBT\n    margins: none\n")
	if q, w := mortalityBlock(t, b, TableKey{Sex: Male}).Qx(40, 3), tableBlock(t, vbt, TableKey{Sex: Male}).Qx(40, 3); q != w {
		t.Errorf("margins none: q %v, want the industry rate %v", q, w)
	}
}

// toward absent, and toward with no industry table, load today's
// assumption: the company table as given.
func TestTowardAbsentIsToday(t *testing.T) {
	plain := towardBasis(t, companyCSV(), "")
	for _, toward := range []string{"    table: \"\"\n", "    table: \"\"\n    credibility: 0.9\n"} {
		b := towardBasis(t, companyCSV(), toward)
		p, q := mortalityBlock(t, plain, TableKey{}), mortalityBlock(t, b, TableKey{})
		if p.MinIssueAge == q.MinIssueAge && p.SelectPeriod == q.SelectPeriod && slices.Equal(p.ult, q.ult) {
			for i := range p.sel {
				if !slices.Equal(p.sel[i], q.sel[i]) {
					t.Fatalf("%q: issue age row %d differs", toward, i)
				}
			}
		} else {
			t.Fatalf("%q: the table differs from the company table as given", toward)
		}
		if len(b.Warnings) != 0 {
			t.Errorf("%q: warnings %v", toward, b.Warnings)
		}
	}
}

// The blend at 96%, D = 30: each rate is W × company × (1 + company
// margin) + (1 − W) × industry × (1 + industry margin), by hand.
func TestTowardBlendsByHand(t *testing.T) {
	b := towardBasis(t, companyCSV(), "    table: VBT\n    credibility: 0.96\n    claims_duration: 30\n")
	com, _ := ReadSelectUltimateCSV("c", strings.NewReader(companyCSV()))
	vbt, _ := LoadSelectUltimateCSV("../tables/USA_Mortality/2015_vbt_anb.csv")
	ind := tableBlock(t, vbt, TableKey{Sex: Male, Smoker: Nonsmoker})
	got := mortalityBlock(t, b, TableKey{Sex: Male, Smoker: Nonsmoker})
	m, _ := vm20Margins()
	for _, c := range []struct {
		x, y int
		w    float64
	}{{35, 6, 1}, {35, 40, 1}, {35, 47, 9.0 / 16}, {35, 55, 1.0 / 16}, {35, 56, 0}, {35, 70, 0}, {70, 20, 1}, {70, 31, 0}} {
		a := c.x + c.y - 1
		qc := ScaledQ(com.Qx(c.x, c.y), 1+m.buhlmann.at(a, 96))
		qi := ScaledQ(ind.Qx(c.x, c.y), 1+m.industry.at(a, 0))
		want := c.w*qc + (1-c.w)*qi
		if q := got.Qx(c.x, c.y); math.Abs(q-want) > 1e-15 {
			t.Errorf("issue age %d year %d: q %v, want %v × %v + %v × %v = %v", c.x, c.y, q, c.w, qc, 1-c.w, qi, want)
		}
	}
	if !slices.ContainsFunc(b.Warnings, func(w string) bool { return strings.Contains(w, yamlx.UnvettedNote) }) {
		t.Errorf("no unvetted note in %v", b.Warnings)
	}
}

// E and G above M and Z are capped there, said once each in the run log.
func TestTowardCapsAtTheLimits(t *testing.T) {
	b := towardBasis(t, companyCSV(), "    table: VBT\n    credibility: 0.96\n    claims_duration: 30\n    company_to: 45\n    grade_to: 60\n")
	got := mortalityBlock(t, b, TableKey{Sex: Male, Smoker: Nonsmoker})
	ref := mortalityBlock(t, towardBasis(t, companyCSV(), "    table: VBT\n    credibility: 0.96\n    claims_duration: 30\n"), TableKey{Sex: Male, Smoker: Nonsmoker})
	for y := 1; y <= 70; y++ {
		if got.Qx(35, y) != ref.Qx(35, y) {
			t.Fatalf("year %d: capped E and G read %v, want M and Z's %v", y, got.Qx(35, y), ref.Qx(35, y))
		}
	}
	var caps []string
	for _, w := range b.Warnings {
		if strings.Contains(w, "capped") {
			caps = append(caps, w)
		}
	}
	if len(caps) != 2 || !strings.Contains(caps[0], "company rates (policy year 45)") || !strings.Contains(caps[0], "issue ages 18 to 95") ||
		!strings.Contains(caps[1], "grading (policy year 60)") {
		t.Errorf("cap lines %q, want one for E and one for G over every issue age", caps)
	}
	// E within M at young ages, above 100 − x at old ones.
	b = towardBasis(t, companyCSV(), "    table: VBT\n    credibility: 0.96\n    claims_duration: 30\n    company_to: 38\n")
	caps = caps[:0]
	for _, w := range b.Warnings {
		if strings.Contains(w, "capped") {
			caps = append(caps, w)
		}
	}
	if len(caps) != 1 || !strings.Contains(caps[0], "issue ages 63 to 95") {
		t.Errorf("cap lines %q, want E capped at issue ages 63 to 95 (100 − x below 38)", caps)
	}
}

// A weights file: W by policy year, the last holding; margins none.
func TestTowardWeightsFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "w.csv"), []byte("policy_year,rate\n1,1\n2,0.5\n3,0.25\n4,0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	w, err := weightsFile(filepath.Join(dir, "basis.yaml"), "w.csv")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(w, []float64{1, 0.5, 0.25, 0}) {
		t.Fatalf("weights %v", w)
	}
	com, _ := ReadSelectUltimateCSV("c", strings.NewReader(companyCSV()))
	vbt, _ := LoadSelectUltimateCSV("../tables/USA_Mortality/2015_vbt_anb.csv")
	ind := tableBlock(t, vbt, TableKey{Sex: Female})
	bl := MortalityBlend{Company: com, Industry: ind, Weights: func(int) []float64 { return w }}
	got, err := bl.Table("x")
	if err != nil {
		t.Fatal(err)
	}
	for y, want := range []float64{com.Qx(40, 1), 0.5*com.Qx(40, 2) + 0.5*ind.Qx(40, 2), 0.25*com.Qx(40, 3) + 0.75*ind.Qx(40, 3), ind.Qx(40, 4), ind.Qx(40, 30)} {
		yr := y + 1
		if y == 4 {
			yr = 30
		}
		if q := got.Qx(40, yr); q != want {
			t.Errorf("year %d: q %v, want %v", yr, q, want)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "bad.csv"), []byte("policy_year,rate\n1,1.5\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := weightsFile(filepath.Join(dir, "basis.yaml"), "bad.csv"); err == nil || !strings.Contains(err.Error(), "1.5") {
		t.Errorf("a weight of 1.5: err = %v", err)
	}
}

// A weights file with VM-20's margins (OT1c, P3): a credibility under 20%,
// or blank, is the industry rate with the industry margin exactly, whatever
// the company table and the weights hold; at 20% the weights and the
// company margin's 20% column are read.
func TestTowardWeightsFileUnderTwentyPercent(t *testing.T) {
	const weights = "policy_year,rate\n1,1\n2,0.5\n3,0\n"
	load := func(com, cred string) *Basis {
		t.Helper()
		dir := t.TempDir()
		vbt, err := filepath.Abs("../tables/USA_Mortality/2015_vbt_anb.csv")
		if err != nil {
			t.Fatal(err)
		}
		for name, body := range map[string]string{"company.csv": com, "w.csv": weights,
			"basis.yaml": "basis_name: t\nmortality:\n  table: company.csv\n  toward:\n    table: " + vbt + "\n    weights: w.csv\n    margins: vm20\n" + cred} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		b, err := LoadBasis(filepath.Join(dir, "basis.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	vbt, err := LoadSelectUltimateCSV("../tables/USA_Mortality/2015_vbt_anb.csv")
	if err != nil {
		t.Fatal(err)
	}
	m, _ := vm20Margins()
	k := TableKey{Sex: Male, Smoker: Nonsmoker}
	ind := tableBlock(t, vbt, k)
	industry := func(x, y int) float64 { return ScaledQ(ind.Qx(x, y), 1+m.industry.at(x+y-1, 0)) }
	// Another company table altogether: its rates under 10% a tenth of the first's.
	other := strings.ReplaceAll(companyCSV(), "0.0", "0.00")
	for _, cred := range []string{"    credibility: 0.19\n", ""} {
		for _, com := range []string{companyCSV(), other} {
			got := mortalityBlock(t, load(com, cred), k)
			for _, c := range [][2]int{{40, 1}, {40, 2}, {40, 3}, {40, 30}, {70, 1}, {70, 2}} {
				if q, want := got.Qx(c[0], c[1]), industry(c[0], c[1]); q != want {
					t.Fatalf("credibility %q, issue age %d year %d: q %v, want the industry rate with its margin %v", cred, c[0], c[1], q, want)
				}
			}
		}
	}
	// 20%: W × company × (1 + the company margin at 20%) + (1 − W) × industry × (1 + industry margin).
	com, _ := ReadSelectUltimateCSV("c", strings.NewReader(companyCSV()))
	got := mortalityBlock(t, load(companyCSV(), "    credibility: 0.20\n"), k)
	for y, w := range []float64{1, 0.5, 0} {
		qc := ScaledQ(com.Qx(40, y+1), 1+m.buhlmann.at(40+y, 20))
		want := w*qc + (1-w)*industry(40, y+1)
		if q := got.Qx(40, y+1); q != want {
			t.Errorf("credibility 20%%, year %d: q %v, want %v", y+1, q, want)
		}
	}
}

// No company table: the industry table alone, whatever the credibility.
func TestTowardWithoutCompanyTable(t *testing.T) {
	b := towardBasis(t, "", "    table: VBT\n    credibility: 0.96\n    claims_duration: 30\n")
	if b.NoMortalityTable {
		t.Fatal("no mortality table, with an industry table")
	}
	vbt, _ := LoadSelectUltimateCSV("../tables/USA_Mortality/2015_vbt_anb.csv")
	m, _ := vm20Margins()
	if q, w := mortalityBlock(t, b, TableKey{Sex: Male}).Qx(40, 3), ScaledQ(tableBlock(t, vbt, TableKey{Sex: Male}).Qx(40, 3), 1+m.industry.at(42, 0)); q != w {
		t.Errorf("q %v, want the industry rate with margin %v", q, w)
	}
}

// Each rate improved from its own date (OT1c, P2), by hand: the company
// experience centered five years after the industry table. In calendar year
// Y the rate is W × company × (1 − r)^(Y − 2020) × (1 + company margin) +
// (1 − W) × industry × (1 − r)^(Y − 2015) × (1 + industry margin).
func TestTowardImprovesEachTableFromItsOwnDate(t *testing.T) {
	const head = "    table: VBT\n    credibility: 0.96\n    claims_duration: 30\n"
	const r, valYear = 0.01, 2026
	com, _ := ReadSelectUltimateCSV("c", strings.NewReader(companyCSV()))
	vbt, _ := LoadSelectUltimateCSV("../tables/USA_Mortality/2015_vbt_anb.csv")
	k := TableKey{Sex: Male, Smoker: Nonsmoker}
	ind := tableBlock(t, vbt, k)
	m, _ := vm20Margins()
	// The improvement's base year is the projection's one factor's: the
	// same rates whichever it is (2015, 2020 or 2018), and whether the
	// industry table's date is typed or the shipped table's own.
	for _, c := range []struct{ toward, improvement string }{
		{head + "    experience_date: 2020-07-01\n    table_date: 2015-07-01\n", "  improvement: {rate: 0.01, base_year: 2015}\n"},
		{head + "    experience_date: 2020-07-01\n", "  improvement: {rate: 0.01, base_year: 2015}\n"},
		{head + "    table_date: 2015-07-01\n", "  improvement: {rate: 0.01, base_year: 2020}\n"}, // the experience date blank: the base year
		{head + "    experience_date: 2020-01-01\n", "  improvement: {rate: 0.01, base_year: 2018}\n"},
	} {
		b := towardBasis(t, companyCSV(), c.toward+c.improvement)
		mi, err := b.Improvement.For(Policy{})
		if err != nil {
			t.Fatal(err)
		}
		em := ExperienceMortality{Table: mortalityBlock(t, b, k), Scalar: 1, Improvement: mi}
		for _, p := range []struct {
			x, y, year int
			w          float64
		}{{35, 6, 2026, 1}, {35, 40, 2060, 1}, {35, 47, 2040, 9.0 / 16}, {35, 55, 2031, 1.0 / 16}, {35, 56, 2026, 0}, {70, 20, 2026, 1}, {70, 31, 2050, 0}} {
			a := p.x + p.y - 1
			qc := ScaledQ(com.Qx(p.x, p.y)*math.Pow(1-r, float64(p.year-2020)), 1+m.buhlmann.at(a, 96))
			qi := ScaledQ(ind.Qx(p.x, p.y)*math.Pow(1-r, float64(p.year-2015)), 1+m.industry.at(a, 0))
			want := p.w*qc + (1-p.w)*qi
			if q := em.Qx(p.x, p.y, p.year, valYear).Q; math.Abs(q-want) > 1e-15 {
				t.Errorf("%q, issue age %d year %d in %d: q %v, want %v × %v + %v × %v = %v", c.toward+c.improvement, p.x, p.y, p.year, q, p.w, qc, 1-p.w, qi, want)
			}
		}
		for _, w := range b.Warnings {
			if strings.Contains(w, "date is not used") {
				t.Errorf("%q: %s", c.toward, w)
			}
		}
	}
}

// The two dates equal to the improvement's base year (typed, or blank on
// tables with no date of their own), or no improvement at all: the table
// is today's, bit for bit.
func TestTowardEqualDatesAreToday(t *testing.T) {
	const head = "    table: VBT\n    credibility: 0.96\n    claims_duration: 30\n"
	k := TableKey{Sex: Male, Smoker: Nonsmoker}
	same := func(name string, got, want *SelectUltimateTable) {
		t.Helper()
		if got.MinIssueAge != want.MinIssueAge || got.SelectPeriod != want.SelectPeriod || !slices.Equal(got.ult, want.ult) || len(got.sel) != len(want.sel) {
			t.Fatalf("%s: the table's shape or ultimate rates differ", name)
		}
		for i := range want.sel {
			if !slices.Equal(got.sel[i], want.sel[i]) {
				t.Fatalf("%s: issue age row %d differs", name, i)
			}
		}
	}
	today := mortalityBlock(t, towardBasis(t, companyCSV(), head), k) // no improvement: neither rate improved at load
	for name, toward := range map[string]string{
		"both dates the base year":               head + "    experience_date: 2015-07-01\n    table_date: 2015-07-01\n  improvement: {rate: 0.01, base_year: 2015}\n",
		"both dates, another base year":          head + "    experience_date: 2019-03-31\n    table_date: 2019-12-31\n  improvement: {rate: 0.01, base_year: 2019}\n",
		"blank dates, the VBT's year":            head + "  improvement: {rate: 0.01, base_year: 2015}\n",
		"dates five years apart, no improvement": head + "    experience_date: 2020-07-01\n    table_date: 2015-07-01\n",
	} {
		same(name, mortalityBlock(t, towardBasis(t, companyCSV(), toward), k), today)
	}
}

// An improvement that varies by policy cannot improve one table from its
// date: the dates are not used (the table is the one with no improvement),
// said once in the run log; nothing is said where no rate would have moved.
func TestTowardDatesWithImprovementVaryingByPolicy(t *testing.T) {
	const head = "    table: VBT\n    credibility: 0.96\n    claims_duration: 30\n"
	said := func(b *Basis) int {
		n := 0
		for _, w := range b.Warnings {
			if strings.Contains(w, "mortality improvement varies by policy, so each table's own date is not used") {
				n++
			}
		}
		return n
	}
	k := TableKey{Sex: Male, Smoker: Nonsmoker}
	want := mortalityBlock(t, towardBasis(t, companyCSV(), head), k)
	b := towardBasis(t, companyCSV(), head+"  improvement:\n    - {sex: male, value: {rate: 0.01, base_year: 2020}}\n    - {value: {rate: 0.02, base_year: 2020}}\n")
	if said(b) != 1 {
		t.Errorf("run-log lines %q, want one for the dates not used", b.Warnings)
	}
	got := mortalityBlock(t, b, k)
	for y := 1; y <= 60; y++ {
		if got.Qx(35, y) != want.Qx(35, y) {
			t.Fatalf("year %d: q %v, want %v", y, got.Qx(35, y), want.Qx(35, y))
		}
	}
	// Every rule on the VBT's own year: no rate would move, nothing said.
	if b := towardBasis(t, companyCSV(), head+"  improvement:\n    - {sex: male, value: {rate: 0.01, base_year: 2015}}\n    - {value: {rate: 0.02, base_year: 2015}}\n"); said(b) != 0 {
		t.Errorf("run-log lines %q, want none", b.Warnings)
	}
}

// An improvement scale by attained age, and one by sex: each rate improved
// from its own date by the scale's own rates; a scale by sex with tables
// that have no sex column leaves the dates unused, said in the run log.
func TestTowardImprovesFromItsDateByScale(t *testing.T) {
	dir := t.TempDir()
	vbtPath, _ := filepath.Abs("../tables/USA_Mortality/2015_vbt_anb.csv")
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("company.csv", companyCSV())
	// Rates by age and year, the female rates twice the male.
	var one, bySex strings.Builder
	one.WriteString("attained_age,calendar_year,rate\n")
	bySex.WriteString("sex,attained_age,calendar_year,rate\n")
	rate := func(age, year int) float64 { return float64(age%7+1)/1000 + float64(year-2010)/10000 }
	for age := 0; age <= 120; age++ {
		for year := 2010; year <= 2030; year++ {
			fmt.Fprintf(&one, "%d,%d,%g\n", age, year, rate(age, year))
			fmt.Fprintf(&bySex, "M,%d,%d,%g\nF,%d,%d,%g\n", age, year, rate(age, year), age, year, 2*rate(age, year))
		}
	}
	write("scale.csv", one.String())
	write("scale_sex.csv", bySex.String())
	load := func(table, scale string) *Basis {
		t.Helper()
		write("basis.yaml", "basis_name: t\nmortality:\n  table: company.csv\n  improvement: {scale: "+scale+", base_year: 2018}\n  toward:\n    table: "+table+
			"\n    credibility: 0.96\n    claims_duration: 30\n    experience_date: 2021-07-01\n    table_date: 2015-07-01\n")
		b, err := LoadBasis(filepath.Join(dir, "basis.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	com, _ := ReadSelectUltimateCSV("c", strings.NewReader(companyCSV()))
	vbt, _ := LoadSelectUltimateCSV(vbtPath)
	m, _ := vm20Margins()
	// The product of (1 − rate) over the years after from, to year.
	improved := func(mult float64, age, from, year int) float64 {
		f := 1.0
		for y := from + 1; y <= year; y++ {
			f *= 1 - mult*rate(age, y)
		}
		return f
	}
	for _, c := range []struct {
		scale string
		k     TableKey
		mult  float64
	}{{"scale.csv", TableKey{Sex: Male, Smoker: Nonsmoker}, 1}, {"scale_sex.csv", TableKey{Sex: Male, Smoker: Nonsmoker}, 1}, {"scale_sex.csv", TableKey{Sex: Female, Smoker: Nonsmoker}, 2}} {
		b := load(vbtPath, c.scale)
		mi, err := b.Improvement.For(Policy{Sex: c.k.Sex})
		if err != nil {
			t.Fatal(err)
		}
		if mi, err = mi.ForSex(c.k.Sex); err != nil {
			t.Fatal(err)
		}
		ind := tableBlock(t, vbt, c.k)
		em := ExperienceMortality{Table: mortalityBlock(t, b, c.k), Scalar: 1, Improvement: mi}
		for _, p := range []struct {
			x, y, year int
			w          float64
		}{{35, 6, 2026, 1}, {35, 47, 2029, 9.0 / 16}, {35, 56, 2027, 0}, {70, 20, 2026, 1}} {
			a := p.x + p.y - 1
			qc := ScaledQ(com.Qx(p.x, p.y)*improved(c.mult, a, 2021, p.year), 1+m.buhlmann.at(a, 96))
			qi := ScaledQ(ind.Qx(p.x, p.y)*improved(c.mult, a, 2015, p.year), 1+m.industry.at(a, 0))
			want := p.w*qc + (1-p.w)*qi
			if q := em.Qx(p.x, p.y, p.year, 2026).Q; math.Abs(q-want) > 1e-13*want {
				t.Errorf("%s %+v, issue age %d year %d in %d: q %v, want %v", c.scale, c.k, p.x, p.y, p.year, q, want)
			}
		}
	}
	// Tables with no sex column and a scale by sex: the dates are not
	// used (the table is the one with no dates), and the run log says so.
	var unisex strings.Builder
	unisex.WriteString("# actuarigo table: 1\n# past last column: continue_by_attained_age\nissue_age,policy_year,rate\n")
	for x := 18; x <= 95; x++ {
		fmt.Fprintf(&unisex, "%d,1,%g\n%d,2,%g\n", x, 0.001*float64(x-17), x, math.Min(1, 0.0012*float64(x-16)))
	}
	write("industry.csv", unisex.String())
	b := load("industry.csv", "scale_sex.csv")
	if !slices.ContainsFunc(b.Warnings, func(w string) bool {
		return strings.Contains(w, "the improvement scale is by sex and the mortality tables are not, so each table's own date is not used")
	}) {
		t.Errorf("no run-log line for the dates not used in %q", b.Warnings)
	}
	write("basis.yaml", "basis_name: t\nmortality:\n  table: company.csv\n  toward:\n    table: industry.csv\n    credibility: 0.96\n    claims_duration: 30\n")
	plain, err := LoadBasis(filepath.Join(dir, "basis.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	got, want := mortalityBlock(t, b, TableKey{}), mortalityBlock(t, plain, TableKey{})
	for y := 1; y <= 60; y++ {
		if got.Qx(35, y) != want.Qx(35, y) {
			t.Fatalf("year %d: q %v, want the table with no dates' %v", y, got.Qx(35, y), want.Qx(35, y))
		}
	}
}

// A grade-to year typed below the company-to year is raised to it, said
// once in the run log (OT1c).
func TestTowardSaysAGradeToRaised(t *testing.T) {
	raised := func(b *Basis) []string {
		var out []string
		for _, w := range b.Warnings {
			if strings.Contains(w, "raised") {
				out = append(out, w)
			}
		}
		return out
	}
	const head = "    table: VBT\n    credibility: 0.96\n    claims_duration: 30\n"
	b := towardBasis(t, companyCSV(), head+"    company_to: 30\n    grade_to: 20\n")
	got := raised(b)
	// E is the lesser of 30 and M = 100 − x: above 20 to issue age 79.
	if len(got) != 1 || !strings.Contains(got[0], "last year of the grading (policy year 20) is before the last year on company rates at issue ages 18 to 79") {
		t.Errorf("run-log lines %q, want one for the grading raised at issue ages 18 to 79", got)
	}
	// The table is the one with the grading typed at the company-to year.
	k := TableKey{Sex: Male, Smoker: Nonsmoker}
	blk, ref := mortalityBlock(t, b, k), mortalityBlock(t, towardBasis(t, companyCSV(), head+"    company_to: 30\n    grade_to: 30\n"), k)
	for y := 1; y <= 60; y++ {
		if blk.Qx(35, y) != ref.Qx(35, y) {
			t.Fatalf("year %d: q %v, want the grading ending at the company-to year's %v", y, blk.Qx(35, y), ref.Qx(35, y))
		}
	}
	// A blank company-to year is M: a grading typed below it is raised too.
	if got := raised(towardBasis(t, companyCSV(), head+"    grade_to: 20\n")); len(got) != 1 {
		t.Errorf("blank company-to: run-log lines %q, want one", got)
	}
	// At the company-to year, nothing is said.
	if got := raised(towardBasis(t, companyCSV(), head+"    company_to: 30\n    grade_to: 30\n")); len(got) != 0 {
		t.Errorf("grade-to at the company-to year: run-log lines %q, want none", got)
	}
}

func TestTowardRejectsBadValues(t *testing.T) {
	for toward, want := range map[string]string{
		"    table: VBT\n    credibility: 96\n":           "mortality.toward.credibility",
		"    table: VBT\n    claims_duration: -1\n":       "mortality.toward.claims_duration",
		"    table: VBT\n    margins: prescribed\n":       "mortality.toward.margins",
		"    table: VBT\n    credibility_method: other\n": "mortality.toward.credibility_method",
		"    table: VBT\n    weights: nope.csv\n":         "nope.csv",
		"    table: VBT\n    table_date: 2015\n":          "mortality.toward.table_date",
		"    table: VBT\n    experience_date: 07/2019\n":  "mortality.toward.experience_date",
		"    table: nope.csv\n":                           "nope.csv",
	} {
		dir := t.TempDir()
		vbt, _ := filepath.Abs("../tables/USA_Mortality/2015_vbt_anb.csv")
		p := filepath.Join(dir, "basis.yaml")
		os.WriteFile(p, []byte("basis_name: t\nmortality:\n  toward:\n"+strings.ReplaceAll(toward, "VBT", vbt)), 0o644)
		if _, err := LoadBasis(p); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: err = %v, want %s", toward, err, want)
		}
	}
}

// CL4a item 3: a blank date is the table's own "# table date:" header
// line, whatever its file is named: the shipped 2015 VBT's 2015-07-01; a
// copy of it without the line has none (the improvement's base year); a
// typed date wins.
func TestTowardTableDateFromItsHeader(t *testing.T) {
	raw, err := os.ReadFile("../tables/USA_Mortality/2015_vbt_anb.csv")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	dated := filepath.Join(dir, "industry.csv")
	undated := filepath.Join(dir, "2015_vbt_anb.csv")
	os.WriteFile(dated, raw, 0o644)
	os.WriteFile(undated, []byte(strings.Replace(string(raw), "# table date: 2015-07-01\n", "", 1)), 0o644)
	for _, c := range []struct {
		typed int
		file  string
		want  int
	}{
		{0, "../tables/USA_Mortality/2015_vbt_anb.csv", 2015},
		{0, dated, 2015},
		{0, undated, 0},
		{2019, dated, 2019},
		{0, filepath.Join(dir, "missing.csv"), 0},
	} {
		if got := yearOf(c.typed, c.file); got != c.want {
			t.Errorf("yearOf(%d, %s) = %d, want %d", c.typed, c.file, got, c.want)
		}
	}
}

// CL4a review: a company table named by a path relative to the
// assumptions file, its experience date blank, is improved from its own
// header's date (the shipped 2015 VBT's 2015-07-01, as OT1c read it by
// the file's name), whatever the working folder: the same rates as the
// date typed, not the improvement's base year's.
func TestTowardCompanyDateRelativePath(t *testing.T) {
	vbt, err := os.ReadFile("../tables/USA_Mortality/2015_vbt_anb.csv")
	if err != nil {
		t.Fatal(err)
	}
	ind, err := filepath.Abs("../tables/USA_Mortality/2015_vbt_anb.csv")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "tables"), 0o755)
	os.WriteFile(filepath.Join(dir, "tables", "2015_vbt_anb.csv"), vbt, 0o644)
	load := func(name, experience string) *Basis {
		t.Helper()
		p := filepath.Join(dir, name)
		body := "basis_name: t\nmortality:\n  table: tables/2015_vbt_anb.csv\n  improvement: {rate: 0.01, base_year: 2020}\n  toward:\n    table: " + ind +
			"\n    weights: vm20\n    credibility: 0.96\n    claims_duration: 30\n" + experience
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		b, err := LoadBasis(p)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	t.Chdir("/")
	k := TableKey{Sex: Male, Smoker: Nonsmoker}
	blank := mortalityBlock(t, load("blank.yaml", ""), k)
	typed := mortalityBlock(t, load("typed.yaml", "    experience_date: 2015-07-01\n"), k)
	baseYear := mortalityBlock(t, load("base.yaml", "    experience_date: 2020-07-01\n"), k)
	if got, want := blank.Qx(35, 1), typed.Qx(35, 1); got != want {
		t.Errorf("blank experience date: q %v, the date typed %v", got, want)
	}
	if blank.Qx(35, 1) == baseYear.Qx(35, 1) {
		t.Errorf("blank experience date read as the improvement's base year: q %v", blank.Qx(35, 1))
	}
}
