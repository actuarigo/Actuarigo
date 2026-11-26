package projection

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// OT1d: a juvenile with a smoker status projects on the shipped tables, with
// no rejection for its issue age (checkIssueAgeTables), and dies at its own
// row's rates: the composite block's while the attained age is below the
// nonsmoker block's first published issue age, the nonsmoker block's from
// there.
func TestJuvenileNonsmokerProjects(t *testing.T) {
	for _, c := range []struct {
		file  string
		first int
	}{{"2001_cso_anb.csv", 16}, {"2017_cso_loaded_anb.csv", 18}, {"2015_vbt_anb.csv", 18}} {
		table, err := filepath.Abs("../tables/USA_Mortality/" + c.file)
		if err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(t.TempDir(), "basis.yaml")
		if err := os.WriteFile(p, []byte("basis_name: juvenile\nmortality:\n  table: "+table+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		b, err := assumptions.LoadBasis(p)
		if err != nil {
			t.Fatal(err)
		}
		all, err := assumptions.LoadSelectUltimateCSV(table)
		if err != nil {
			t.Fatal(err)
		}
		own, err := all.For("", assumptions.TableKey{Sex: assumptions.Male, Smoker: assumptions.Nonsmoker})
		if err != nil {
			t.Fatal(err)
		}
		composite, err := all.For("", assumptions.TableKey{Sex: assumptions.Male})
		if err != nil {
			t.Fatal(err)
		}
		const issueAge = 5
		mp := ModelPoint{ID: "j", IssueAge: issueAge, Sex: assumptions.Male, Smoker: assumptions.Nonsmoker, Face: 100000, PolicyCount: 1}
		r, err := Project(mp, b, Config{Product: ProductWholeLife, HorizonMonths: 12 * 40})
		if err != nil {
			t.Fatalf("%s: a juvenile nonsmoker: %v", c.file, err)
		}
		differs := false
		for m := 0; m < 12*40; m += 12 {
			year := m/12 + 1
			age := issueAge + year - 1
			want := own.Qx(issueAge, year)
			if age < c.first {
				want = composite.Qx(issueAge, year)
			} else if want != composite.Qx(issueAge, year) {
				differs = true
			}
			if got := r.Flows.QxAnnual[m]; got != want {
				t.Errorf("%s: policy year %d (age %d): q = %g, want %g", c.file, year, age, got, want)
			}
		}
		if !differs {
			t.Errorf("%s: the nonsmoker rates from age %d never differ from the composite's", c.file, c.first)
		}
	}
}
