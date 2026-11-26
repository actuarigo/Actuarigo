package projection

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/reinsurance"
)

// A treaty's allowance from a table by calendar year (TB1a): each policy
// year's allowance is the table's row for the calendar year of that year's
// anniversary times the ceded premium, which needs the engine's clock on
// the policy the treaty is resolved for (Engine.policyOf).
func TestTreatyAllowanceByCalendarYear(t *testing.T) {
	l := reuseLine{ProductTerm, "liability_assumptions_term.yaml", "actuarigo_standard.yaml", "modelpoints_term.csv", ""}
	e, mps := reuseEngine(t, l)
	ts, err := reinsurance.Load("../testdata/tableindex/treaty_allowance_calendar_year.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if err := e.SetTreaties(ts); err != nil {
		t.Fatal(err)
	}
	tab := func(y int) float64 {
		switch {
		case y >= 2032:
			return 0.4
		case y >= 2029:
			return 0.3
		case y >= 2027:
			return 0.2
		}
		return 0.1
	}
	bad, checked := 0, 0
	for _, mp := range mps {
		r, err := e.Project(mp)
		if err != nil {
			t.Fatal(mp.ID, err)
		}
		if len(r.Flows.Ceded) == 0 {
			t.Fatal("no ceded flows")
		}
		ce := &r.Flows.Ceded[0]
		for m := 0; m < len(ce.Premiums); m++ {
			if ce.Premiums[m] == 0 {
				continue
			}
			checked++
			py := r.Flows.PolicyYear[m]
			want := tab(mp.IssueDate.Year()+py-1) * ce.Premiums[m]
			if d := ce.Allowances[m] - want; d > 1e-9 || d < -1e-9 {
				bad++
				if bad < 6 {
					t.Logf("%s m%d py%d: allowance %.6f want %.6f", mp.ID, m, py, ce.Allowances[m], want)
				}
			}
		}
	}
	if checked == 0 {
		t.Fatal("no ceded premium checked")
	}
	if bad > 0 {
		t.Fatalf("%d wrong months", bad)
	}
}

// The engine resolves a record's basis and treaties for the policy with
// its clock (Engine.policyOf), never the bare mp.Policy(), whose clock has
// no start: a table by calendar year read through it would read its first
// row in every year.
func TestEngineResolvesWithTheClock(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	bare := regexp.MustCompile(`e\.(basis|treaties)\.For\([a-zA-Z.]*\.Policy\(\)`)
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(src), "\n") {
			if bare.MatchString(line) {
				t.Errorf("%s:%d resolves for mp.Policy(), which has no clock start: use e.policyOf(mp)\n%s", f, i+1, strings.TrimSpace(line))
			}
		}
	}
}
