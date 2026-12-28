//go:build e2e

package e2e

import (
	"path/filepath"
	"strings"
	"testing"
)

const act351Scale = `[id="field-lapse.scalar"]`

// ACT-351: a scale that varies by sex, Any other put on Default. The
// policies no other row matches run at the field's default, as the page
// says: the run is that of a file giving them the default typed. Before,
// the page wrote no rule for them, said Saved, and the run stopped.
func TestACT351AnyOtherDefault(t *testing.T) {
	for _, key := range []string{"lapse.scalar", "mortality.scalar"} {
		t.Run(key, func(t *testing.T) {
			e := newEnv(t)
			path := filepath.Join(e.td, "liability_assumptions_term.yaml")
			plain := kb8Read(t, path)
			block, _, _ := strings.Cut(key, ".")
			at := func(scalar string) string {
				text := plain
				if block == "mortality" {
					text = strings.Replace(text, act351TermMortality, "", 1)
				}
				out := strings.Replace(text, "\n"+block+":\n", "\n"+block+":\n  scalar: "+scalar+"\n", 1)
				if out == text || (text == plain) != (block == "lapse") {
					t.Fatal("fixture moved")
				}
				return out
			}
			writeTo(t, path, at("[{sex: male, value: 0.8}, {value: 1}]"))
			control := e.kb8Run("term", "")
			writeTo(t, path, at("[{sex: male, value: 0.8}, {value: 1.5}]"))
			if d := kb8Differ(control, e.kb8Run("term", "")); len(d) == 0 {
				t.Fatal("the scale of the policies on Any other does not reach the results")
			}
			sel := `[id="field-` + key + `"]`
			e.coldOpen("/product/term/" + block)
			e.wait(`!!document.querySelector(` + jsString(sel+" [data-varied-summary]") + `)`)
			e.clickSel(sel + " [data-varied-summary]")
			e.sensPick(sel+" [data-branch-rest]", "default")
			e.saveSens("Any other on Default")
			if d := kb8Differ(control, e.kb8Run("term", "")); len(d) > 0 {
				t.Errorf("Any other on Default runs otherwise than at 1: %v\n%v", d, savedKey(t, path, key))
			}
			e.coldOpen("/product/term/" + block)
			e.wait(`(document.querySelector(` + jsString(sel+" [data-varied-summary]") + `) || {}).textContent === "Sex · 2 rules"`)
			e.noErrors(block)
		})
	}
}

// act351TermMortality is the term fixture's mortality scalar.
const act351TermMortality = `  scalar:                      # fully underwritten term: lighter at younger issue ages
    - {issue_age: [0, 39],  value: 0.12}
    - {issue_age: [40, 54], value: 0.16}
    - {value: 0.20}
`

// A value varied by a column some records leave blank: those records keep
// the value it had, so varying changes no number by itself. Before, no
// rule was written for them and the run stopped.
func TestACT351VariesByColumnWithBlanks(t *testing.T) {
	e := newSunsetEnv(t)
	path := filepath.Join(e.td, "liability_assumptions_sunset.yaml")
	control := e.kb8Run("sunset", "")
	sel := `[id="field-mortality.scalar"]`
	e.open("/product/sunset/mortality")
	e.varyByKit(sel, "channel")
	e.wait(`!!document.querySelector(` + jsString(sel+" [data-branch-rest]") + `)`)
	var small string
	e.js(`document.querySelector(`+jsString(sel+" [data-branch-rest] small")+`).textContent`, &small)
	if !strings.HasPrefix(small, "blank · ") {
		t.Fatalf("the fixture's channel has no blank cell: %q", small)
	}
	e.saveSens("varied by channel")
	if d := kb8Differ(control, e.kb8Run("sunset", "")); len(d) > 0 {
		t.Errorf("varied by channel runs otherwise than before: %v\n%v", d, savedKey(t, path, "mortality.scalar"))
	}
	e.noErrors("mortality")
}

// act351Case is a sensitivity over a term scale: the base's scale ("" left
// out), whose page it is ("" every product's), the rows typed or picked,
// and the same rules with every value given.
type act351Case struct {
	name, base, line string
	set              func(e *env)
	control          string
}

// The same on a sensitivity: Any other put on Default over a base that
// varies, and a row left on a base that gives no scale while another is
// typed, run at the field's default.
func TestACT351AnyOtherSensitivity(t *testing.T) {
	male := func(e *env) {
		if !e.has(act351Scale + ` [data-branch="male"]`) {
			e.sensPick(act351Scale, "more:Varies by…")
			e.wait(`!!document.querySelector('.kmenu button[data-value="dim:sex"]')`)
			e.clickSel(`.kmenu button[data-value="dim:sex"]`)
		}
		row := act351Scale + ` [data-branch="male"]`
		e.wait(`!!document.querySelector(` + jsString(row) + `)`)
		e.sensPick(row, "value")
		e.wait(`!!document.querySelector(` + jsString(row+" input:not([readonly])") + `)`)
		e.typeIn(row+" input", "0.8")
	}
	rest := func(e *env) {
		e.sensPick(act351Scale, "more:Varies by…")
		e.wait(`!!document.querySelector(` + jsString(act351Scale+" [data-branch-rest]") + `)`)
		e.sensPick(act351Scale+" [data-branch-rest]", "default")
	}
	for _, c := range []act351Case{
		{"one row typed over a blank base", "", "term", male, "[{sex: male, value: 0.8}, {value: 1}]"},
		{"one row typed on every product", "", "", male, "[{sex: male, value: 0.8}, {value: 1}]"},
		{"Default over a base that varies", "[{sex: male, value: 0.7}, {value: 1.5}]", "term", rest, "[{sex: male, value: 0.7}, {sex: female, value: 1.5}, {value: 1}]"},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			path := filepath.Join(e.td, "liability_assumptions_term.yaml")
			if c.base != "" {
				writeTo(t, path, strings.Replace(kb8Read(t, path), "\nlapse:\n", "\nlapse:\n  scalar: "+c.base+"\n", 1))
			}
			over := "liability_assumptions_term.yaml"
			if c.line == "" {
				over = ""
			}
			file := e.sensFile("act351", over)
			e.openSens("act351", c.line, file, "lapse")
			e.wait(`!!document.querySelector(` + jsString(act351Scale+" .src") + `)`)
			c.set(e)
			e.saveSens(c.name)
			rest := "- {value: ~}" // Default: blank, whatever a product gives (ACT-426)
			if c.line != "" && c.base == "" { // never picked: on Base, linked to the product (ACT-164)
				rest = "- {from_base: true}"
			}
			if text := kb8Read(t, file); !strings.Contains(text, rest) {
				t.Errorf("no rule %s for any other sex:\n%s", rest, text)
			}
			run := file
			if c.line == "" { // read over the term line's file, as the run reads it
				run = e.sensFile("act351_term", "liability_assumptions_term.yaml")
				writeTo(t, run, kb8Read(t, run)+strings.Replace(kb8Read(t, file), "format_version: 2\n", "", 1))
			}
			control := e.sensFile("control", "liability_assumptions_term.yaml")
			writeTo(t, control, kb8Read(t, control)+"lapse:\n  scalar: "+c.control+"\n")
			if d := kb8Differ(e.kb8Run("term", control), e.kb8Run("term", run)); len(d) > 0 {
				t.Errorf("runs otherwise than with every value typed: %v", d)
			}
			e.noErrors("lapse")
		})
	}
}
