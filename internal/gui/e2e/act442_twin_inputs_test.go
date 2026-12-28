//go:build e2e

package e2e

import (
	"path/filepath"
	"strings"
	"testing"
)

// Two inputs of one name in a block, the renewal rate's × the rate and the at-issue
// rate's: a pick made in one never lands in the other, its own row gone or not,
// and a choice made in the other leaves it alone.
func TestLatePickBetweenTwinInputs(t *testing.T) {
	const file = "liability_assumptions_fda.yaml"
	const renewal, issue = `[data-scalar-of="renewal"]`, `[data-scalar-of="issue"]`
	for _, kind := range []string{"table", "column"} {
		for _, c := range []struct {
			name          string
			change        func(e *env)
			lost          bool
			renewal, issu string // shown then
		}{
			{"its row gone", func(e *env) { e.segIn("#main", "Renewal rate is", "Maintain current") }, true, "", "value 1.1"},
			{"a choice in the other", func(e *env) { e.srcPick(issue, "default") }, false, "the pick", ""},
			{"typed in the other", func(e *env) { e.typeIn(issue+" input", "1.2") }, false, "the pick", "value 1.2"},
		} {
			t.Run(kind+"/"+c.name, func(t *testing.T) {
				e := newEnv(t)
				writeTo(t, filepath.Join(e.td, file), strings.Replace(e.readFile(file), "issue:   {rate: 0.0450}", "issue:   {tenor: 10y, scalar: 1.1, spread: -0.02}", 1))
				e.open("/product/fda/crediting")
				e.act442Pick(kind, renewal, act355BySex)
				c.change(e)
				e.act378Release()
				e.act421Landed()
				if c.lost {
					e.act442Lost("was not used")
				} else if notes := e.act421Notes(); len(notes) > 0 {
					t.Errorf("the page says %q", notes)
				}
				want := map[string]string{"table": "table tables/act442_late.csv", "column": "inforce issue_age"}[kind]
				check := func(when string) {
					t.Helper()
					if got := e.act442Shown(renewal); c.renewal == "the pick" && got != want || c.renewal == "" && got != "" {
						t.Errorf("%s: the renewal rate's scale shows %q", when, got)
					}
					if got := e.act442Shown(issue); c.issu != "" && got != c.issu || strings.HasPrefix(got, "table") || strings.HasPrefix(got, "inforce") {
						t.Errorf("%s: the at-issue rate's scale shows %q, want %q", when, got, c.issu)
					}
				}
				if c.lost { // (Else the row shows a pick once drawn again.)
					check("landed")
				}
				e.act442Save()
				check("opened again")
				e.noErrors("two inputs of one name")
			})
		}
	}
}
