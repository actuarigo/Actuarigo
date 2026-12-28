//go:build e2e

package e2e

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// ACT-422: an issue age band typed in a rule is read as other typed numbers
// are: 0x10-59 was saved as ages 16 to 59,
// and 4o-59 as a band with no first age.
func TestRuleRangeIsReadAsOtherNumbers(t *testing.T) {
	e := newItemSrcEnv(t)
	e.manyIssueAges()
	p := isPage{"expense item", "endowment", "expenses/0", ".kcostitem", bandProd}
	e.isOpen(p, false)
	if bad := e.pickBand(); bad != "" {
		t.Fatal(bad)
	}
	const value = bandRate + ` table.rules tr:nth-child(2) td:nth-child(2) input`
	files := moreFiles(e.td)
	for _, text := range []string{"0x10-59", "4o-59", "40-5x"} {
		e.typeIn(bandAge, text)
		e.typeIn(value, "250")
		var saved bool
		e.js(saveClick, &saved)
		if b := e.banners(); saved || !strings.Contains(b, "“"+text+"” in Issue age") || !strings.Contains(b, "is not a number") || strings.Count(b, "Not saved:") != 1 {
			t.Errorf("%s: saved %v, the page says %q", text, saved, b)
		}
		if d := act350Texts(files, moreFiles(e.td)); d != "" {
			t.Errorf("%s: the files changed:\n%s", text, d)
		}
	}
	e.typeIn(bandAge, "40-59")
	if msg := e.isSave(); msg != "" {
		t.Errorf("40-59: %s", msg)
	}
	b, err := assumptions.LoadBasis(filepath.Join(e.td, bandProd))
	if err != nil {
		t.Fatal(err)
	}
	for age, want := range map[int]float64{39: 150, 40: 250, 59: 250, 60: 150} {
		if pb, err := b.For(assumptions.Policy{Sex: assumptions.Male, IssueAge: age, PlanCode: "E20"}); err != nil || pb.ExpenseItems[0].Rate != want {
			t.Errorf("issue age %d: %v, want %g", age, err, want)
		}
	}
}
