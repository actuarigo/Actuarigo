package reserves

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// A sex-keyed 1980 CSO (sex,age,ultimate) gives the same cash values as
// the age,male,female file, for both sexes, and a smoker-keyed one with no
// block for a policy's status is an error.
func TestSNFLKeyedValuationTable(t *testing.T) {
	cso, _ := filepath.Abs("../tables/USA_Mortality/1980_cso_ultimate_alb.csv")
	body, err := os.ReadFile(cso)
	if err != nil {
		t.Fatal(err)
	}
	var m, f strings.Builder
	m.WriteString("sex,attained_age,rate\n")
	for _, line := range strings.Split(strings.TrimSpace(string(body)), "\n") {
		sex, cells, _ := strings.Cut(line, ",")
		switch strings.ToLower(sex) {
		case "male":
			m.WriteString("M," + cells + "\n")
		case "female":
			f.WriteString("F," + cells + "\n")
		}
	}
	dir := t.TempDir()
	keyed := filepath.Join(dir, "cso_keyed.csv")
	if err := os.WriteFile(keyed, []byte(m.String()+f.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	base, err := os.ReadFile("../testdata/nonforfeiture/preneed_us_snfl.yaml")
	if err != nil {
		t.Fatal(err)
	}
	load := func(table string) *USSNFL {
		p := filepath.Join(t.TempDir(), "nf.yaml")
		if err := os.WriteFile(p, []byte(strings.Replace(string(base), "../../tables/USA_Mortality/1980_cso_ultimate_alb.csv", table, 1)), 0o644); err != nil {
			t.Fatal(err)
		}
		r, err := LoadUSSNFL(p)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	cols, rows := load(cso), load(keyed)
	for _, sex := range []assumptions.Sex{assumptions.Male, assumptions.Female} {
		for _, pay := range []int{1, 10} {
			mode := projection.Annual
			if pay == 1 {
				mode = projection.Single
			}
			mp := issued(projection.ModelPoint{Sex: sex, IssueAge: 55, PremiumMode: mode, PayYears: pay, ModalPremium: 80})
			a, b := nfSchedule(t, cols, mp, 240), nfSchedule(t, rows, mp, 240)
			for k := range a.CashValue {
				if a.CashValue[k] != b.CashValue[k] {
					t.Fatalf("%v pay %d month %d: age,male,female cash value %v, sex-keyed %v", sex, pay, k, a.CashValue[k], b.CashValue[k])
				}
			}
		}
	}
	smoker := filepath.Join(dir, "cso_smoker.csv")
	smokerRows := "sex,smoker,attained_age,rate\n" + strings.ReplaceAll(strings.SplitN(m.String(), "\n", 2)[1], "M,", "M,S,")
	if err := os.WriteFile(smoker, []byte(smokerRows), 0o644); err != nil {
		t.Fatal(err)
	}
	r := load(smoker)
	mp := issued(projection.ModelPoint{IssueAge: 55, PremiumMode: projection.Single, PayYears: 1, Smoker: assumptions.Nonsmoker})
	s := projection.NonforfeitureSchedule{CashValue: make([]float64, 13)}
	if err := r.PolicyValues(&mp, &s); err == nil || !strings.Contains(err.Error(), "nonforfeiture_bands[0].mortality (") || !strings.Contains(err.Error(), "has no rates for male nonsmoker. Its male rates are: smoker.") {
		t.Fatalf("a nonsmoker on a smoker-only valuation table: %v", err)
	}
}
