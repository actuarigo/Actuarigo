package assumptions

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// splitBySex writes the two columns of a sex-distinct table as two
// ultimate-only files and returns their paths (male, female).
func splitBySex(t *testing.T, path string) (string, string) {
	t.Helper()
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var m, f strings.Builder
	m.WriteString("attained_age,rate\n")
	f.WriteString("attained_age,rate\n")
	for _, line := range strings.Split(strings.TrimSpace(string(body)), "\n") {
		sex, cells, _ := strings.Cut(line, ",")
		switch strings.ToLower(sex) {
		case "male":
			m.WriteString(cells + "\n")
		case "female":
			f.WriteString(cells + "\n")
		}
	}
	dir := t.TempDir()
	mp, fp := filepath.Join(dir, "male.csv"), filepath.Join(dir, "female.csv")
	if err := os.WriteFile(mp, []byte(m.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fp, []byte(f.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	return mp, fp
}

// An age,male,female table gives each sex its own column, exactly as two
// one-sex files picked by a sex rule do.
func TestSexDistinctTableMatchesOneFilePerSex(t *testing.T) {
	cso, err := filepath.Abs("../tables/USA_Mortality/1980_cso_ultimate_alb.csv")
	if err != nil {
		t.Fatal(err)
	}
	male, female := splitBySex(t, cso)
	one, err := LoadBasis(writeBasis(t, strings.Replace(validYAML, "  table: TABLE\n", "  table: "+cso+"\n", 1)))
	if err != nil {
		t.Fatal(err)
	}
	two, err := LoadBasis(writeBasis(t, strings.Replace(validYAML, "  table: TABLE\n",
		"  table:\n    - {sex: male, value: "+male+"}\n    - {sex: female, value: "+female+"}\n", 1)))
	if err != nil {
		t.Fatal(err)
	}
	for _, sex := range []Sex{Male, Female} {
		for _, age := range []int{0, 25, 40, 65, 99} {
			p := Policy{Sex: sex, IssueAge: age}
			a, err := one.For(p)
			if err != nil {
				t.Fatal(err)
			}
			b, err := two.For(p)
			if err != nil {
				t.Fatal(err)
			}
			for y := 1; y <= 30; y++ {
				if qa, qb := a.Mortality.Qx(age, y, 2030, 2026), b.Mortality.Qx(age, y, 2030, 2026); qa != qb {
					t.Fatalf("%v age %d year %d: sex-distinct q %v, one file per sex %v", sex, age, y, qa, qb)
				}
			}
		}
	}
	// The 1980 CSO's published rates at age 40.
	m, _ := one.For(Policy{Sex: Male, IssueAge: 40})
	f, _ := one.For(Policy{Sex: Female, IssueAge: 40})
	if qm, qf := m.Mortality.Table.Qx(40, 1), f.Mortality.Table.Qx(40, 1); qm != 0.00315 || qf != 0.00253 {
		t.Fatalf("1980 CSO age 40: male q %v, female q %v, want 0.00315 and 0.00253", qm, qf)
	}
	// A rule naming one sex may still pick a sex-distinct table.
	rule, err := LoadBasis(writeBasis(t, strings.Replace(validYAML, "  table: TABLE\n",
		"  table:\n    - {sex: female, value: "+cso+"}\n    - {value: TABLE}\n", 1)))
	if err != nil {
		t.Fatal(err)
	}
	rf, err := rule.For(Policy{Sex: Female, IssueAge: 40})
	if err != nil {
		t.Fatal(err)
	}
	if rf.Mortality.Table.Qx(40, 1) != f.Mortality.Table.Qx(40, 1) {
		t.Fatal("a female-only rule's sex-distinct table does not read the female column")
	}
}

func TestTableHeaders(t *testing.T) {
	for _, h := range []string{"age,male,female", "age,ultimate", "issue_age,dur1,ultimate"} {
		_, err := ReadSelectUltimateCSV("old.csv", strings.NewReader(h+"\n40,0.01,0.02\n"))
		if err == nil || !strings.Contains(err.Error(), "tools/convert_select_ultimate") {
			t.Fatalf("%s: want conversion tool in old-layout error, got %v", h, err)
		}
	}
}

// Rider rate tables are read without the policy's sex: a sex-distinct one is
// refused, naming the file and its key column.
func TestSexDistinctRiderTableRefused(t *testing.T) {
	cso, err := filepath.Abs("../tables/USA_Mortality/1980_cso_ultimate_alb.csv")
	if err != nil {
		t.Fatal(err)
	}
	_, err = LoadBasis(writeRiderBasis(t, `riders:
  - name: ADB
    kind: accidental_death
    claim_rate: {table: `+cso+`}
    premium_per_1000: {table: RIDERS/adb_prem_per_1000.csv}
    to_age: 70
`))
	if err == nil || !strings.Contains(err.Error(), "key columns (sex)") || !strings.Contains(err.Error(), "1980_cso_ultimate_alb.csv") {
		t.Fatalf("err %v, want the sex-distinct refusal", err)
	}
}
