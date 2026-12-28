//go:build e2e

package e2e

import (
	"path/filepath"
	"strings"
	"testing"
)

// ACT-425: a save is not refused for a value that was wrong before it. The
// file holds a wrong year put there by hand; a rule added above it, or the
// year beside it put right, saves, and what is still wrong is listed.
func TestSaveWithAValueWrongBefore(t *testing.T) {
	const file, was = "liability_assumptions_fia.yaml", "      to_policy_year: 1\n"
	const year = `.kcostitem [data-row="%s"]`
	from, to := strings.Replace(year, "%s", "from_policy_year", 1), strings.Replace(year, "%s", "to_policy_year", 1)
	for _, c := range []struct {
		name, text, holds, want string
		edit                    func(e *env)
	}{
		{"a rule added above it", "      to_policy_year: [{sex: male, value: 2}, {value: -3}]\n", "female", "First-year commission: to policy year -3 must be 1 or more (rule 3)", func(e *env) {
			e.wait(`!!document.querySelector(` + jsString(to+" [data-varied-summary]") + `)`)
			e.clickSel(to + " [data-varied-summary]")
			e.wait(`!!document.querySelector(` + jsString(to+` [data-row-for="female"]`) + `)`)
			e.clickSel(to + ` [data-row-for="female"]`)
			e.wait(`!!document.querySelector(` + jsString(to+` [data-branch="female"] input`) + `)`)
			e.typeIn(to+` [data-branch="female"] input`, "4")
		}},
		{"the from year put right", "      from_policy_year: -2\n      to_policy_year: -3\n", "from_policy_year: 1", "First-year commission: to policy year -3 must be 1 or more", func(e *env) {
			e.wait(`!!document.querySelector(` + jsString(from+" input") + `)`)
			e.typeIn(from+" input", "1")
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			path := filepath.Join(e.td, file)
			text := kb8Read(t, path)
			if strings.Count(text, was) != 1 {
				t.Fatal("fixture moved")
			}
			writeTo(t, path, strings.Replace(text, was, c.text, 1))
			e.coldOpen("/product/fia/commissions/0")
			c.edit(e)
			var got act425Save
			e.js(saveWatched, &got)
			after := kb8Read(t, path)
			t.Logf("toasts %q, errors %q, banner %q", got.Toasts, got.Errors, got.Banner)
			if !strings.Contains(after, c.holds) || !strings.Contains(after, "-3") {
				t.Errorf("not saved: toasts %q, errors %q", got.Toasts, got.Errors)
			}
			if len(got.Errors) != 1 || !strings.HasSuffix(got.Errors[0], c.want) {
				t.Errorf("still wrong is listed as %q, want %q", got.Errors, c.want)
			}
		})
	}
}
