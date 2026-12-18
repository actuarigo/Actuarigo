package assumptions

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// tableBlock is a keyed table's block for k.
func tableBlock(t *testing.T, tbl *SelectUltimateTable, k TableKey) *SelectUltimateTable {
	t.Helper()
	b, err := tbl.For("", k)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// keyedFile writes a keyed table built from one-cell files: each file's
// rows, after its header, prefixed with its key cells. header is the key
// columns' header ("sex,smoker"); each cell is its key cells ("M,NS") and
// its file.
func keyedFile(t *testing.T, header string, cells [][2]string) string {
	t.Helper()
	var sb strings.Builder
	for i, c := range cells {
		body, err := os.ReadFile(c[1])
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(strings.TrimSpace(string(body)), "\n")
		for len(lines) > 0 && strings.HasPrefix(lines[0], "#") {
			if i == 0 {
				sb.WriteString(lines[0] + "\n")
			}
			lines = lines[1:]
		}
		if i == 0 {
			sb.WriteString(header + "," + strings.TrimSpace(lines[0]) + "\n")
		}
		for _, l := range lines[1:] {
			sb.WriteString(c[0] + "," + strings.TrimSpace(l) + "\n")
		}
	}
	p := filepath.Join(t.TempDir(), "keyed.csv")
	if err := os.WriteFile(p, []byte(sb.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func absPath(t *testing.T, p string) string {
	t.Helper()
	a, err := filepath.Abs(p)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// sameQx checks two bases give every policy the same Qx for policy years
// 1-60, over the issue ages given.
func sameQx(t *testing.T, a, b *Basis, policies []Policy) {
	t.Helper()
	for _, p := range policies {
		pa, err := a.For(p)
		if err != nil {
			t.Fatalf("%v: %v", p, err)
		}
		pb, err := b.For(p)
		if err != nil {
			t.Fatalf("%v: %v", p, err)
		}
		if pa.Mortality.Table.LastAge() != pb.Mortality.Table.LastAge() {
			t.Fatalf("%v: last age %d, keyed %d", p, pa.Mortality.Table.LastAge(), pb.Mortality.Table.LastAge())
		}
		for y := 1; y <= 60; y++ {
			if qa, qb := pa.Mortality.Qx(p.IssueAge, y, 2030, 2026), pb.Mortality.Qx(p.IssueAge, y, 2030, 2026); qa != qb {
				t.Fatalf("%v year %d: one file per cell q %v, keyed q %v", p, y, qa, qb)
			}
		}
	}
}

// policies are every combination of the sexes, smoker statuses and classes
// given, at issue ages from to to.
func policies(sexes []Sex, smokers []SmokerStatus, classes []UWClass, from, to int) []Policy {
	var out []Policy
	for _, s := range sexes {
		for _, sm := range smokers {
			for _, c := range classes {
				for a := from; a <= to; a++ {
					out = append(out, Policy{Sex: s, Smoker: sm, UWClass: c, IssueAge: a})
				}
			}
		}
	}
	return out
}

// A sex,smoker select table (25-year select) gives every policy the rates
// the four sex × smoker rules of liability_assumptions_term_plt.yaml give.
// The term PLT golden line projects byte-identically on it
// (internal/drift TestKeyedTableMatchesRules).
func TestKeyedTableMatchesOneFilePerCell(t *testing.T) {
	plt := absPath(t, "../testdata/liability_assumptions_term_plt.yaml")
	cell := func(s string) string { return absPath(t, "../testdata/plt_tables/made_up_uw_"+s+"_anb.csv") }
	keyed := keyedFile(t, "sex,smoker", [][2]string{
		{"M,NS", cell("male_nonsmoker")}, {"M,SM", cell("male_smoker")},
		{"F,nonsmoker", cell("female_nonsmoker")}, {"female,S", cell("female_smoker")},
	})
	child := filepath.Join(t.TempDir(), "keyed_plt.yaml")
	if err := os.WriteFile(child, []byte("format_version: 2\nextends: "+plt+"\nmortality:\n  table: "+keyed+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rules, err := LoadBasis(plt)
	if err != nil {
		t.Fatal(err)
	}
	one, err := LoadBasis(child)
	if err != nil {
		t.Fatal(err)
	}
	tbl, _ := one.MortalityTable.For(Policy{})
	if !tbl.Keyed() || strings.Join(tbl.KeyColumns(), ",") != "sex,smoker" || len(tbl.Blocks()) != 4 || tbl.Blocks()[0].SelectPeriod != 25 {
		t.Fatalf("keyed table: keys %v, %d blocks", tbl.KeyColumns(), len(tbl.Blocks()))
	}
	sameQx(t, rules, one, policies([]Sex{Male, Female}, []SmokerStatus{Smoker, Nonsmoker}, []UWClass{"", Preferred}, 18, 75))
}

// A sex-keyed select table (the preneed pair) and a sex,smoker ultimate
// table whose blocks have different lengths, each with its own LastAge.
func TestKeyedTableSelectAndUltimate(t *testing.T) {
	male, female := absPath(t, "../testdata/tables/2015_preneed_basic_male_alb.csv"), absPath(t, "../testdata/tables/2015_preneed_basic_female_alb.csv")
	keyed := keyedFile(t, "sex", [][2]string{{"M", male}, {"F", female}})
	one, err := LoadBasis(writeBasis(t, strings.Replace(validYAML, "  table: TABLE\n", "  table: "+keyed+"\n", 1)))
	if err != nil {
		t.Fatal(err)
	}
	two, err := LoadBasis(writeBasis(t, strings.Replace(validYAML, "  table: TABLE\n",
		"  table:\n    - {sex: male, value: "+male+"}\n    - {sex: female, value: "+female+"}\n", 1)))
	if err != nil {
		t.Fatal(err)
	}
	sameQx(t, two, one, policies([]Sex{Male, Female}, []SmokerStatus{"", Smoker}, []UWClass{""}, 0, 100))

	dir := t.TempDir()
	cells := map[string]string{}
	var cellList [][2]string
	for _, c := range []struct {
		key      string
		from, to int
	}{{"M,NS", 0, 110}, {"M,SM", 20, 100}, {"F,NS", 5, 115}, {"F,SM", 18, 99}} {
		var sb strings.Builder
		sb.WriteString("attained_age,rate\n")
		for a := c.from; a <= c.to; a++ {
			fmt.Fprintf(&sb, "%d,%g\n", a, float64(a+len(c.key)+int(c.key[0]))/1000)
		}
		p := filepath.Join(dir, strings.ReplaceAll(c.key, ",", "_")+".csv")
		if err := os.WriteFile(p, []byte(sb.String()), 0o644); err != nil {
			t.Fatal(err)
		}
		cells[c.key] = p
		cellList = append(cellList, [2]string{c.key, p})
	}
	ult := keyedFile(t, "sex,smoker", cellList)
	one, err = LoadBasis(writeBasis(t, strings.Replace(validYAML, "  table: TABLE\n", "  table: "+ult+"\n", 1)))
	if err != nil {
		t.Fatal(err)
	}
	two, err = LoadBasis(writeBasis(t, strings.Replace(validYAML, "  table: TABLE\n", "  table:\n"+
		"    - {sex: male, smoker: nonsmoker, value: "+cells["M,NS"]+"}\n"+
		"    - {sex: male, smoker: smoker, value: "+cells["M,SM"]+"}\n"+
		"    - {sex: female, smoker: nonsmoker, value: "+cells["F,NS"]+"}\n"+
		"    - {sex: female, smoker: smoker, value: "+cells["F,SM"]+"}\n", 1)))
	if err != nil {
		t.Fatal(err)
	}
	sameQx(t, two, one, policies([]Sex{Male, Female}, []SmokerStatus{Smoker, Nonsmoker}, []UWClass{""}, 20, 99))
	for k, last := range map[TableKey]int{{Male, Nonsmoker, ""}: 110, {Male, Smoker, ""}: 100, {Female, Nonsmoker, ""}: 115, {Female, Smoker, ""}: 99} {
		pb, err := one.For(Policy{Sex: k.Sex, Smoker: k.Smoker, IssueAge: 30})
		if err != nil {
			t.Fatal(err)
		}
		if pb.Mortality.Table.LastAge() != last {
			t.Errorf("%v: last age %d, want %d", k, pb.Mortality.Table.LastAge(), last)
		}
	}
}

// A uw_class key: a three-key file with three classes reads each class's
// block; the composite smoker block is read
// only by a policy with no smoker status, and a nonsmoker policy on a
// table with no nonsmoker block is an error, not a composite read.
func TestKeyedTableClassesAndComposite(t *testing.T) {
	const body = `uw_class,sex,smoker,attained_age,rate
preferred,M,NS,40,0.001
preferred,M,NS,41,0.002
Standard,M,NS,40,0.003
Standard,M,NS,41,0.004
standard,M,,40,0.005
standard,M,,41,0.006
standard,M,SM,40,0.007
standard,M,SM,41,0.008
substandard,M,,40,0.009
substandard,M,SM,40,0.010
`
	tbl, err := ReadSelectUltimateCSV("k.csv", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	for k, want := range map[TableKey]float64{
		{Male, Nonsmoker, Preferred}: 0.002, {Male, Nonsmoker, Standard}: 0.004,
		{Male, "", Standard}: 0.006, {Male, Smoker, Standard}: 0.008,
	} {
		if q := tableBlock(t, tbl, k).Qx(41, 1); q != want {
			t.Errorf("%v: q(41) %v, want %v", k, q, want)
		}
	}
	_, err = tbl.For("", TableKey{Male, Nonsmoker, Substandard})
	if err == nil || !strings.Contains(err.Error(), "k.csv has no rates for male nonsmoker, substandard. Its male nonsmoker rates are: preferred, standard.") {
		t.Fatalf("a nonsmoker on a table with only composite and smoker blocks: %v, want an error naming the combination", err)
	}
	if _, err := tbl.For("", TableKey{Female, "", Standard}); err == nil || !strings.Contains(err.Error(), "has no rates for female, no smoker status, standard") {
		t.Fatalf("a female policy on a male-only table: %v", err)
	}
	if _, err := tbl.For("", TableKey{Male, "", ""}); err == nil {
		t.Fatal("a policy with no class read a class block")
	}
	// A table without a key column serves every value of that field.
	sexOnly, err := ReadSelectUltimateCSV("s.csv", strings.NewReader("sex,attained_age,rate\nM,40,0.1\nF,40,0.2\n"))
	if err != nil {
		t.Fatal(err)
	}
	if q := tableBlock(t, sexOnly, TableKey{Female, Smoker, SuperPreferred}).Qx(40, 1); q != 0.2 {
		t.Fatalf("sex-only table, female smoker: q %v", q)
	}
}

// A keyed table read without a policy panics (Qx) or errs (QxStrict) with
// the error naming its key columns.
func TestKeyedTableReadWithoutPolicy(t *testing.T) {
	tbl, err := ReadSelectUltimateCSV("k.csv", strings.NewReader("sex,smoker,attained_age,rate\nM,NS,40,0.1\n"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tbl.QxStrict(40, 1); err == nil || !strings.Contains(err.Error(), "key columns (sex, smoker)") {
		t.Fatalf("QxStrict: %v", err)
	}
	defer func() {
		if r := recover(); r == nil {
			t.Fatal("Qx on a keyed table did not panic")
		}
	}()
	tbl.Qx(40, 1)
}

// A residual in-force class is read as standard: a uw_class: standard
// rule matches it, and a uw_class: residual rule matches a standard
// policy.
func TestResidualClass(t *testing.T) {
	c, err := ParseUWClass("Residual")
	if err != nil || c != Standard {
		t.Fatalf("ParseUWClass(Residual) = %q, %v; want standard", c, err)
	}
	for _, rule := range []string{"standard", "residual"} {
		b, err := LoadBasis(writeBasis(t, strings.Replace(validYAML, "  scalar: 1.00\n",
			"  scalar:\n    - {uw_class: "+rule+", value: 1.5}\n    - {value: 1}\n", 1)))
		if err != nil {
			t.Fatal(err)
		}
		pb, err := b.For(Policy{Sex: Male, IssueAge: 40, UWClass: c})
		if err != nil {
			t.Fatal(err)
		}
		if pb.Mortality.Scalar != 1.5 {
			t.Fatalf("a residual policy on a uw_class: %s rule: scalar %v, want the rule's 1.5", rule, pb.Mortality.Scalar)
		}
	}
}

func TestKeyedTableErrors(t *testing.T) {
	for name, c := range map[string]struct{ body, want string }{
		"key twice":    {"sex,sex,attained_age,rate\nM,M,40,0.1\n", "two columns name sex"},
		"cell twice":   {"sex,attained_age,rate\nM,40,0.1\nF,40,0.1\nM,40,0.2\n", "is given twice"},
		"bad sex":      {"sex,attained_age,rate\nX,40,0.1\n", `unknown sex "X"`},
		"blank sex":    {"sex,attained_age,rate\n,40,0.1\n", "column sex is blank"},
		"bad smoker":   {"smoker,attained_age,rate\nmaybe,40,0.1\n", "smoker"},
		"bad class":    {"uw_class,attained_age,rate\nsuperb,40,0.1\n", "uw_class"},
		"missing cell": {"sex,issue_age,policy_year,rate\nM,40,1,0.1\nM,40,2,0.1\nM,41,2,0.1\n", "the index columns must form a full grid"},
	} {
		_, err := ReadSelectUltimateCSV("bad.csv", strings.NewReader(c.body))
		if err == nil || !strings.Contains(err.Error(), "bad.csv") || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err %v, want %q", name, err, c.want)
		}
	}
	// A keyed table as a rider table is refused.
	keyed := filepath.Join(t.TempDir(), "keyed.csv")
	if err := os.WriteFile(keyed, []byte("sex,smoker,attained_age,rate\nM,NS,0,0.001\nM,NS,1,0.001\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := LoadBasis(writeRiderBasis(t, `riders:
  - name: ADB
    kind: accidental_death
    claim_rate: {table: `+keyed+`}
    premium_per_1000: {table: RIDERS/adb_prem_per_1000.csv}
    to_age: 70
`))
	if err == nil || !strings.Contains(err.Error(), "key columns (sex, smoker)") {
		t.Fatalf("keyed rider table: %v", err)
	}
}

// A combined Scale G2 (age,male,female, as shipped) gives the same factors
// as the two one-sex files it was built from, generational and static; so
// does a sex,age,<year> one.
func TestSexDistinctImprovementScale(t *testing.T) {
	// The two one-sex files, split from the shipped combined one as
	// tools/combine_tables.py split writes them.
	body, err := os.ReadFile("../tables/USA_Improvements/scale_g2_anb.csv")
	if err != nil {
		t.Fatal(err)
	}
	var mb, fb, long strings.Builder
	mb.WriteString("attained_age,rate\n")
	fb.WriteString("attained_age,rate\n")
	long.WriteString("sex,attained_age,calendar_year,rate\n")
	var lines []string // the CSV, its header lines (CL4a's name and tags) left out
	for _, l := range strings.Split(strings.TrimSpace(string(body)), "\n") {
		if !strings.HasPrefix(l, "#") {
			lines = append(lines, l)
		}
	}
	for _, l := range lines[1:] {
		c := strings.Split(strings.TrimSpace(l), ",") // sex, attained_age, rate
		b := &mb
		if c[0] == "female" {
			b = &fb
		}
		b.WriteString(c[1] + "," + c[2] + "\n")
		long.WriteString(strings.ToUpper(c[0][:1]) + "," + c[1] + ",2012," + c[2] + "\n")
	}
	male, female := filepath.Join(t.TempDir(), "g2_male.csv"), filepath.Join(t.TempDir(), "g2_female.csv")
	if err := os.WriteFile(male, []byte(mb.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(female, []byte(fb.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	cols := struct{ String func() string }{func() string { return string(body) }}
	dir := t.TempDir()
	for _, layout := range []struct{ name, body string }{{"cols.csv", cols.String()}, {"long.csv", long.String()}} {
		combined := filepath.Join(dir, layout.name)
		if err := os.WriteFile(combined, []byte(layout.body), 0o644); err != nil {
			t.Fatal(err)
		}
		for _, typ := range []string{"generational", "static"} {
			imp := func(scale string) string {
				return "  improvement:\n    scale: " + scale + "\n    type: " + typ + "\n    base_year: 2012\n"
			}
			old := "  improvement:\n    rate: 0.00\n    type: generational\n    base_year: 2000\n"
			one, err := LoadBasis(writeBasis(t, strings.Replace(validYAML, old, imp(combined), 1)))
			if err != nil {
				t.Fatal(err)
			}
			two, err := LoadBasis(writeBasis(t, strings.Replace(validYAML, old,
				"  improvement:\n    - {sex: male, value: {scale: "+male+", type: "+typ+", base_year: 2012}}\n"+
					"    - {sex: female, value: {scale: "+female+", type: "+typ+", base_year: 2012}}\n", 1)))
			if err != nil {
				t.Fatal(err)
			}
			for _, sex := range []Sex{Male, Female} {
				a, err := one.For(Policy{Sex: sex, IssueAge: 40})
				if err != nil {
					t.Fatal(err)
				}
				b, err := two.For(Policy{Sex: sex, IssueAge: 40})
				if err != nil {
					t.Fatal(err)
				}
				for age := 0; age <= 105; age++ {
					for y := 2012; y <= 2060; y++ {
						if fa, fb := a.Mortality.Improvement.Factor(age, y, 2026), b.Mortality.Improvement.Factor(age, y, 2026); fa != fb {
							t.Fatalf("%s %s %v age %d year %d: combined factor %v, one file per sex %v", layout.name, typ, sex, age, y, fa, fb)
						}
					}
				}
			}
		}
	}
	// A sex-distinct scale read without a sex panics, naming the file.
	s, err := ReadImprovementScaleCSV("g2.csv", strings.NewReader("sex,attained_age,rate\nmale,0,0.01\nfemale,0,0.02\n"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if r := recover(); r == nil || !strings.Contains(fmt.Sprint(r), "g2.csv") {
			t.Fatalf("Factor on a sex-distinct scale: %v", r)
		}
	}()
	MortalityImprovement{Scale: s, Type: Generational, BaseYear: 2012}.Factor(40, 2030, 2026)
}

func TestImprovementScaleErrors(t *testing.T) {
	for name, c := range map[string]struct{ body, want string }{
		"old layout": {"sex,age,2012\nM,0,0.01\n", "uses the old layout: give its rows as attained_age, calendar_year and rate columns"},
		"bad sex":    {"sex,attained_age,rate\nX,0,0.01\n", "column sex: unknown sex"},
		"twice":      {"sex,attained_age,rate\nM,0,0.01\nM,0,0.01\n", "attained_age 0 is given twice (lines 2 and 3)"},
		"plan":       {"plan_code,attained_age,rate\nA,0,0.01\n", "column plan_code: this table varies by sex only"},
	} {
		_, err := ReadImprovementScaleCSV("bad.csv", strings.NewReader(c.body))
		if err == nil || !strings.Contains(err.Error(), "bad.csv") || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err %v, want %q", name, err, c.want)
		}
	}
	s, err := ReadImprovementScaleCSV("m.csv", strings.NewReader("sex,attained_age,calendar_year,rate\nM,0,2012,0.01\n"))
	if err != nil {
		t.Fatal(err)
	}
	// A female policy on a male-only scale has no row: not improved, the
	// blank meaning (TB D10).
	if mi, err := (MortalityImprovement{Scale: s, Type: Generational, BaseYear: 2012}).ForSex(Female); err != nil || !mi.IsZero() || mi.Factor(40, 2030, 2026) != 1 {
		t.Fatalf("a female policy on a male-only scale: %+v, %v", mi, err)
	}
}
