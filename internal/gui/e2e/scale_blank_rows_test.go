//go:build e2e

package e2e

import (
	"path/filepath"
	"strings"
	"testing"
)

// A sensitivity's Scale over a product's rows left blank: the line under it
// says what they run at, or that they are not changed, and the saved file
// runs so (owner, 2026-12-23).
func TestScaleOverBlankRows(t *testing.T) {
	for _, c := range []struct{ name, line, page, key, after, rules, says, same string }{
		{"a scale", "term", "lapse", "lapse.scalar", "\nlapse:\n", "  scalar: %s\n", "each rule × 1.1 (blank rows: 1 × 1.1 = 1.1)", "[{sex: male, value: 0.88}, {value: 1.1}]"},
		{"no maximum", "ul", "charges", "universal_life.charges.guaranteed.policy_fee_monthly", "\n  charges:\n", "    guaranteed: {policy_fee_monthly: %s}\n", "each rule × 1.1; blank rows are not changed (no maximum)", "[{sex: male, value: 0.88}, {value: ~}]"},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			path := filepath.Join(e.td, "liability_assumptions_"+c.line+".yaml")
			plain := kb8Read(t, path)
			at := func(rules string) {
				if strings.Count(plain, c.after) != 1 {
					t.Fatal("fixture moved")
				}
				writeTo(t, path, strings.Replace(plain, c.after, c.after+strings.Replace(c.rules, "%s", rules, 1), 1))
			}
			at(c.same)
			want := e.kb8Run(c.line, "")
			at("[{sex: male, value: 0.8}, {value: ~}]")
			before := e.kb8Run(c.line, "")
			file := e.sensFile("scaled", filepath.Base(path))
			e.openSens("scaled", c.line, file, c.page)
			sel := `:is([id="field-` + c.key + `"], [data-varied="` + c.key + `"])`
			e.wait(`!!document.querySelector(` + jsString(sel+" .src") + `)`)
			e.sensPick(sel, "scale")
			e.wait(`!!document.querySelector(` + jsString(sel+" [data-operand]") + `)`)
			e.typeIn(sel+" [data-operand]", "1.1")
			e.wait(`(document.querySelector(` + jsString(sel+" [data-sens-result]") + `) || {}).textContent === ` + jsString(c.says))
			e.saveSens(c.name)
			got := e.kb8Run(c.line, file)
			if d := kb8Differ(want, got); len(d) > 0 {
				t.Errorf("runs otherwise than at %s: %v", c.same, d)
			}
			if len(kb8Differ(before, got)) == 0 {
				t.Error("the scale moves nothing: the comparison shows nothing")
			}
			e.noErrors(c.page)
		})
	}
}
