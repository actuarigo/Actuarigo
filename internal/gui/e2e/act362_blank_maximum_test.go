//go:build e2e

package e2e

import (
	"path/filepath"
	"strings"
	"testing"
)

// act362At is a universal life file with a guaranteed maximum premium load
// by policy year ("" none).
func act362At(t *testing.T, plain, value string) string {
	t.Helper()
	if value == "" {
		return plain
	}
	out := strings.Replace(plain, "\n  charges:\n", "\n  charges:\n    guaranteed: {premium_load_by_policy_year: "+value+"}\n", 1)
	if out == plain {
		t.Fatal("fixture moved")
	}
	return out
}

// ACT-362: a guaranteed maximum charge by policy year left blank for some
// policies is no maximum for them, as the page says: the run is that of a
// file with no maximum for them. Saved as an empty list it was a maximum of
// 0, and they paid no charge.
func TestACT362BlankMaximum(t *testing.T) {
	for line, block := range map[string]string{"ul": "universal_life", "iul": "indexed_universal_life"} {
		key := block + ".charges.guaranteed.premium_load_by_policy_year"
		sel := `[data-varied="` + key + `"]`
		vary := func(e *env) {
			e.wait(`!!document.querySelector(` + jsString(sel+" .src") + `)`)
			e.sensPick(sel, "more:Varies by…")
			e.wait(`!!document.querySelector('.kmenu button[data-value="dim:sex"]')`)
			e.clickSel(`.kmenu button[data-value="dim:sex"]`)
		}
		t.Run(line+" product varied with nothing typed", func(t *testing.T) {
			e := newEnv(t)
			path := filepath.Join(e.td, "liability_assumptions_"+line+".yaml")
			plain := kb8Read(t, path)
			control := e.kb8Run(line, "")
			writeTo(t, path, act362At(t, plain, "[0]"))
			if d := kb8Differ(control, e.kb8Run(line, "")); len(d) == 0 {
				t.Fatal("a maximum of 0 changes nothing: the fixture has no premium load")
			}
			writeTo(t, path, plain)
			e.coldOpen("/product/" + line + "/charges")
			vary(e)
			e.wait(`(document.querySelector(` + jsString(sel) + `) || {dataset: {}}).dataset.view === "pivot"`)
			e.saveSens("varied by sex")
			if d := kb8Differ(control, e.kb8Run(line, "")); len(d) > 0 {
				t.Errorf("varied with nothing typed runs otherwise than with no maximum: %v\n%v", d, savedKey(t, path, key))
			}
			e.noErrors("charges")
		})
		t.Run(line+" sensitivity row cleared", func(t *testing.T) {
			e := newEnv(t)
			name := "liability_assumptions_" + line + ".yaml"
			path := filepath.Join(e.td, name)
			writeTo(t, path, act362At(t, kb8Read(t, path), "[0.02]"))
			file := e.sensFile("act362", name)
			e.openSens("act362", line, file, "charges")
			vary(e)
			for sex, value := range map[string]string{"male": "0.01", "female": ""} {
				row := sel + ` [data-branch="` + sex + `"]`
				e.wait(`!!document.querySelector(` + jsString(row) + `)`)
				e.sensPick(row, "value")
				e.wait(`!!document.querySelector(` + jsString(row+" input:not([readonly])") + `)`)
				e.typeIn(row+" input", "0.03")
				e.typeIn(row+" input", value)
			}
			e.saveSens("a row cleared")
			control := e.sensFile("control", name)
			writeTo(t, control, kb8Read(t, control)+block+":\n  charges:\n    guaranteed: {premium_load_by_policy_year: [{sex: male, value: [0.01]}]}\n")
			if d := kb8Differ(e.kb8Run(line, control), e.kb8Run(line, file)); len(d) > 0 {
				t.Errorf("the cleared row runs otherwise than with no maximum: %v\n%s", d, kb8Read(t, file))
			}
			e.noErrors("charges")
		})
		// What 0.3.0 saved for a blank row: no maximum too (owner,
		// 2026-12-22), and the page opens it as any blank row.
		t.Run(line+" file with an empty list", func(t *testing.T) {
			e := newEnv(t)
			name := "liability_assumptions_" + line + ".yaml"
			path := filepath.Join(e.td, name)
			plain := kb8Read(t, path)
			writeTo(t, path, act362At(t, plain, "[{sex: male, value: [0.01]}]"))
			control := e.kb8Run(line, "")
			writeTo(t, path, act362At(t, plain, "[{sex: male, value: [0.01]}, {value: []}]"))
			if d := kb8Differ(control, e.kb8Run(line, "")); len(d) > 0 {
				t.Errorf("an empty list runs otherwise than with its rule removed: %v", d)
			}
			e.coldOpen("/product/" + line + "/charges")
			e.wait(`!!document.querySelector(` + jsString(sel+" [data-table-open]") + `)`)
			e.clickSel(sel + " [data-table-open]")
			e.wait(`document.querySelectorAll("#main table input").length > 1`)
			var cells string
			e.js(`[...document.querySelectorAll("#main table input")].map((x) => x.value).join("|")`, &cells)
			t.Log(cells)
			if !strings.Contains(cells, "0.01") || strings.HasSuffix(cells, "|0") {
				t.Errorf("the empty list's column opens as %q, want it blank", cells)
			}
			e.noErrors("the maximum's table")
		})
	}
}
