//go:build e2e

package e2e

import (
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const (
	act442Improvement = `document.querySelector("#main [data-improvement-type]")?.dataset.improvementType`
	act442By          = `[data-improvement] [data-field="Improves by"]`
)

// act442Block is the improvement as the file holds it.
func (e *env) act442Block() string {
	e.t.Helper()
	return regexp.MustCompile(`(?m)^  improvement:.*\n(    .*\n)*`).FindString(e.readFile("liability_assumptions.yaml"))
}

// The mortality improvement's type (or its base year) set while a scale or a
// column picked for Improves by is on its way, whatever it improved by before:
// the page shows the new type beside the pick, and so does the file, and the
// page opened again (ACT-442).
func TestImprovementPickKeepsType(t *testing.T) {
	for _, start := range []string{"rate", "scale"} {
		for _, kind := range []string{"table", "column"} {
			for _, do := range []string{"generational to static", "static to generational", "base year typed", "type, then base year typed", "type, saved while it is read"} {
				t.Run(start+"/"+kind+"/"+do, func(t *testing.T) {
					e := newEnv(t)
					from, to, year := "generational", "static", "2012"
					if do == "static to generational" {
						from, to = to, from
					}
					by := "rate: 0.01"
					if start == "scale" {
						writeTo(t, filepath.Join(e.td, "act442_old.csv"), act421Scale2(t))
						by = "scale: act442_old.csv"
					}
					old := e.act442Block()
					if old == "" {
						t.Fatal("the fixture has no improvement")
					}
					writeTo(t, filepath.Join(e.td, "liability_assumptions.yaml"), strings.Replace(e.readFile("liability_assumptions.yaml"), old,
						"  improvement:\n    "+by+"\n    type: "+from+"\n    base_year: "+year+"\n", 1))
					// (Not the same rates: a file the model already holds is used as it is.)
					picked := filepath.Join(filepath.Dir(e.td), "act442_new.csv")
					writeTo(t, picked, strings.TrimSpace(act421Scale2(t))+"\n\n")
					e.open("/product/preneed/mortality")
					e.wait(`!!document.querySelector('` + act442By + ` .src')`)
					e.act421Hold()
					if kind == "table" {
						e.act355Pick(`[data-improvement] [data-part="`+start+`"]`, picked)
						e.wait(`!document.querySelector("dialog[open]")`)
					} else {
						e.srcPick(`[data-improvement] [data-part="`+start+`"]`, "inforce:issue_age")
						e.act421Answer("Change it for every product")
					}
					e.wait(`import("./picker.js").then((m) => !!m.pickPending())`)
					if do == "base year typed" {
						to, year = from, "2005"
						e.typeIn(`[data-improvement] [data-part="base_year"] input`, year)
					} else {
						e.segIn("#main", "Improvement", strings.ToUpper(to[:1])+to[1:])
						e.wait(act442Improvement + ` === "` + to + `"`)
					}
					if strings.HasSuffix(do, "then base year typed") {
						year = "2005"
						e.typeIn(`[data-improvement] [data-part="base_year"] input`, year)
					}
					if strings.HasSuffix(do, "saved while it is read") {
						e.js(`(document.getElementById("btnSave").click(), true)`, nil)
					}
					e.act378Release()
					e.act421Landed()
					source, file := "value #act442_new", regexp.MustCompile(`scale: \S*act442_new\.csv`)
					if kind == "column" {
						source, file = "inforce issue_age", regexp.MustCompile(`from_inforce: issue_age`)
					}
					check := func(when string) {
						t.Helper()
						var got string
						e.js(`(() => { const n = document.querySelector('`+act442By+`'), y = document.querySelector('[data-improvement] [data-part="base_year"] input');
							return `+act442Improvement+` + "; " + n.dataset.source + " " + (n.querySelector("input")?.value ?? n.querySelector(".txt")?.textContent ?? "") + "; " + y?.value; })()`, &got)
						if want := to + "; " + source; !strings.HasPrefix(got, want) || !strings.HasSuffix(got, "; "+year) {
							t.Errorf("%s: the page shows %q, want %q and %s", when, got, want, year)
						}
					}
					check("landed")
					if !e.has("#unsaved.hidden") {
						var ok bool
						if e.js(saveClick, &ok); !ok {
							t.Fatalf("not saved: %s", e.banners())
						}
					}
					if got := e.act442Block(); !strings.Contains(got, "type: "+to) || !file.MatchString(got) || !strings.Contains(got, "base_year: "+year) {
						t.Errorf("the file holds, want %s, %s and %s:\n%s", to, file, year, got)
					}
					check("saved")
					e.reload()
					e.wait(`!!document.querySelector('` + act442By + ` .src')`)
					e.quietPage()
					check("opened again")
					e.noErrors("a late improvement pick")
				})
			}
		}
	}
}
