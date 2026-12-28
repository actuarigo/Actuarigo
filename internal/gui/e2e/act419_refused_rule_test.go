//go:build e2e

package e2e

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ACT-419: a value out of range in one rule, the other left blank, is
// refused naming that rule and the value, quietly at the field, the file kept
// and the value still on the page. The blank rule is never blamed: with a
// value in range the same rules save, and reopen as saved.
func TestRefusedValueNamesItsRule(t *testing.T) {
	const plt = "liability_assumptions_term_plt.yaml"
	for _, c := range []struct {
		name, line, page, file, key, bad, good, want string
		edit                                         [2]string // the fixture's text changed first
	}{
		{"additive mortality", "term", "mortality", "liability_assumptions_term.yaml", "mortality.additive", "5", "0.05", "5 is outside -1 to 1", [2]string{}},
		{"lapse additive", "term", "lapse", "liability_assumptions_term.yaml", "lapse.additive", "5", "0.05", "5 is outside -1 to 1", [2]string{}},
		{"extended term lapse additive", "preneed", "lapse", "liability_assumptions.yaml", "paid_up_lapse.additive", "5", "0.05", "5 is outside -1 to 1", [2]string{"\nlapse:\n", "\neti_election: 1\n\nlapse:\n"}},
		{"shock lapse cap", "term", "features/post_level_term", plt, "post_level_term.shock_lapse_max", "1", "0.85", "1 is outside 0 to 1 (1 itself is not allowed)",
			[2]string{"  shock_lapse_by_jump_ratio: [[1.5, 0.166], [2.5, 0.306], [3.5, 0.42], [4.5, 0.52], [6, 0.62], [8.5, 0.72], [12.5, 0.8]]\n  shock_lapse_basis: total_year\n", "  shock_lapse_per_jump_ratio: 0.1\n"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			proj := e2eProjection
			if c.file == plt {
				proj = strings.Replace(proj, "modelpoints_term.csv, inforce_layout: inforce/actuarigo_standard.yaml, assumptions: liability_assumptions_term.yaml",
					"modelpoints_term_plt.csv, inforce_layout: inforce/actuarigo_term_plt.yaml, assumptions: "+plt, 1)
			}
			e := newEnvWith(t, proj)
			path := filepath.Join(e.td, c.file)
			if c.edit[0] != "" {
				text := kb8Read(t, path)
				if strings.Count(text, c.edit[0]) != 1 {
					t.Fatal("fixture moved")
				}
				writeTo(t, path, strings.Replace(text, c.edit[0], c.edit[1], 1))
			}
			before, _ := os.ReadFile(path)
			want := "rule 2 of 2 (male): " + c.want // female, the first row, is left blank
			route := "/product/" + c.line + "/" + c.page
			sel := `[id="field-` + c.key + `"]`
			male := sel + ` [data-branch="male"]`
			e.coldOpen(route)
			e.wait(`!!document.querySelector(` + jsString(sel+" .src") + `)`)
			e.sensPick(sel, "more:Varies by…")
			e.wait(`!!document.querySelector('.kmenu button[data-value="dim:sex"]')`)
			e.clickSel(`.kmenu button[data-value="dim:sex"]`)
			e.wait(`!!document.querySelector(` + jsString(male) + `)`)
			e.sensPick(male, "value")
			e.wait(`!!document.querySelector(` + jsString(male+" input:not([readonly])") + `)`)
			e.typeIn(male+" input", c.bad)

			var got struct {
				Toasts, Errors []string
				Banner, Any    string
			}
			e.js(saveWatched, &got)
			if len(got.Errors) != 1 || !strings.HasSuffix(got.Errors[0], ": "+want) || strings.Contains(got.Errors[0], c.key) {
				t.Errorf("refused as %q, want one message ending %q", got.Errors, want)
			}
			if got.Banner != "" {
				t.Errorf("a refused value is a red banner: %q", got.Banner)
			}
			var at struct{ Note, Typed string }
			e.js(`(() => { const f = document.querySelector(`+jsString(sel)+`); const box = f.closest(".krowset") || f;
				return { Note: [...box.querySelectorAll(".errtext[data-refused].quiet")].map((x) => x.textContent).join(" | "), Typed: (f.querySelector('[data-branch="male"] input') || {}).value || "" }; })()`, &at)
			if !strings.Contains(at.Note, want+". Not saved") || strings.Contains(at.Note, "has no value") {
				t.Errorf("the note at the field: %q", at.Note)
			}
			if at.Typed != c.bad {
				t.Errorf("the page shows %q after the refusal, want %s kept", at.Typed, c.bad)
			}
			if after, _ := os.ReadFile(path); !bytes.Equal(before, after) {
				t.Errorf("the refused save changed the file:\n%s", after)
			}

			e.typeIn(male+" input", c.good)
			e.saveSens("a value in range beside a blank rule")
			// The blank row is written as the value its Default runs at.
			if got := fmt.Sprint(savedKey(t, path, c.key)); got != "[map[sex:female value:0] map[sex:male value:"+c.good+"]]" {
				t.Errorf("the file holds %s", got)
			}
			if c.line == "term" { // the preneed fixture has no nonforfeiture basis to run extended term on
				e.kb8Run(c.line, "")
			}
			e.coldOpen(route)
			e.wait(`!!document.querySelector(` + jsString(sel+" [data-varied-summary]") + `)`)
			e.clickSel(sel + " [data-varied-summary]")
			e.wait(`!!document.querySelector(` + jsString(male+" input") + `)`)
			var shown []string
			e.js(`[...document.querySelectorAll(`+jsString(sel+" [data-branch] input")+`)].map((i) => i.value)`, &shown)
			if strings.Join(shown, " ") != "0 "+c.good {
				t.Errorf("reopened, the rows show %q, want 0 and %s", shown, c.good)
			}
			e.noErrors(c.page)
		})
	}
}
