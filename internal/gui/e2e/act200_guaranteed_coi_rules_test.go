//go:build e2e

package e2e

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/scenarios"
)

// ACT-200 (K42): the guaranteed maximum COI rates' rules by policy reopen
// as rules, each rule's table shown and changed there, on a universal life
// product and on a sensitivity (one product's and every product's); they
// read as a blank Table before.

const guaranteedCOI = `[data-coi-max="universal_life.coi.guaranteed_table"]`

// guaranteedCOIRules are the rules' rows as the page shows them: each
// condition's value, then the table chosen.
func (e *env) guaranteedCOIRules() []string {
	e.t.Helper()
	e.wait(`!!document.querySelector('` + guaranteedCOI + `')`)
	e.quietPage()
	var rows []string
	e.js(`[...document.querySelectorAll('`+guaranteedCOI+` table.rules tr')].slice(1).map((r) => [...r.children].slice(0, 2).map((c) =>
		[...c.querySelectorAll("select, input")].map((i) => i.value).join("") || c.innerText.replace(/[▾›\n]/g, " ").trim()).join(" -> "))`, &rows)
	return rows
}

func TestGuaranteedCOIRulesReopen(t *testing.T) {
	for _, kind := range []string{"product", "one product", "every product"} {
		t.Run(kind, func(t *testing.T) {
			e := newEnv(t)
			base := withMaximums(t, e)
			// The tables: the guaranteed rates, half them and a quarter.
			for n, by := range map[string]float64{"coi_f.csv": 1, "coi_other.csv": 0.5, "coi_m.csv": 0.25} {
				rows := strings.Split(strings.TrimRight(e.readFile("ul_guaranteed_coi.csv"), "\n"), "\n")
				for j, r := range rows {
					var age, year int
					var rate float64
					if k, _ := fmt.Sscanf(r, "%d,%d,%g", &age, &year, &rate); k == 3 {
						rows[j] = fmt.Sprintf("%d,%d,%g", age, year, rate*by)
					}
				}
				writeTo(t, filepath.Join(e.td, n), strings.Join(rows, "\n")+"\n")
			}
			const rules = "    guaranteed_table:\n      - {sex: female, value: DIRcoi_f.csv}\n      - {value: DIRcoi_other.csv}\n"
			path, route, dir := base, "/product/ul/charges", ""
			if kind == "product" {
				writeTo(t, path, strings.Replace(e.readFile("liability_assumptions_ul.yaml"), "    guaranteed_table: ul_guaranteed_coi.csv\n", strings.ReplaceAll(rules, "DIR", ""), 1))
			} else {
				line, over := "ul", "liability_assumptions_ul.yaml"
				if kind == "every product" {
					line, over = "", ""
				}
				dir = "../"
				path = e.sensFile("coi", over)
				raw, _ := os.ReadFile(path)
				writeTo(t, path, string(raw)+"universal_life:\n  coi:\n"+strings.ReplaceAll(rules, "DIR", "../"))
				e.addSens("coi", line, path)
				route = sensRoute("coi", line, "charges")
			}
			before, baseBefore := string(mustRead(t, path)), string(mustRead(t, base))
			e.open(route)
			rows := e.guaranteedCOIRules()
			e.screenshot("act200_" + strings.ReplaceAll(kind, " ", "_"))
			if len(rows) != 2 || !strings.Contains(rows[0], "female") || !strings.Contains(rows[0], "coi_f") || !strings.Contains(rows[1], "coi_other") {
				t.Fatalf("the saved rules show as %q", rows)
			}
			if got := string(mustRead(t, path)); got != before {
				t.Fatalf("opening the page changed the file:\n%s", got)
			}
			// The female rule's table changed there: saved, loaded, reopened.
			maximum := func(sex assumptions.Sex) float64 {
				t.Helper()
				b, err := loadBasisScenarios(e, coiEngineFile(t, e, path, base, kind))
				if err != nil {
					t.Fatal(err)
				}
				ul, err := b.UniversalLife.For(assumptions.Policy{PlanCode: "UL1", Sex: sex, IssueAge: 40})
				if err != nil {
					t.Fatal(err)
				}
				return ul.GuaranteedCOITable.Qx(40, 1)
			}
			f, m := maximum(assumptions.Female), maximum(assumptions.Male)
			if math.Abs(m-f/2) > 1e-12 {
				t.Fatalf("the rules' tables read %v and %v, want the second half the first", f, m)
			}
			e.js(`(document.querySelector('`+guaranteedCOI+`').scrollIntoView({ block: "center" }), true)`, nil)
			e.screenshot("act200_rules_" + strings.ReplaceAll(kind, " ", "_"))
			e.js(`(() => { const i = document.querySelector('`+guaranteedCOI+` table.rules tr:nth-child(2) td:nth-child(2) input'); i.focus(); i.value = "`+dir+`coi_m.csv"; i.dispatchEvent(new Event("input", { bubbles: true })); i.dispatchEvent(new Event("change", { bubbles: true })); return true; })()`, nil)
			var saved bool
			e.js(saveClick, &saved)
			if !saved {
				t.Fatal("the save failed")
			}
			if got, want := string(mustRead(t, path)), strings.Replace(before, "coi_f.csv", "coi_m.csv", 1); got[strings.Index(got, "universal_life:"):] != want[strings.Index(want, "universal_life:"):] {
				t.Errorf("the save wrote\n%s\nwant only the first rule's table changed:\n%s", got, want)
			}
			if got := maximum(assumptions.Female); math.Abs(got-f/4) > 1e-12 {
				t.Errorf("the female maximum is %v, want %v", got, f/4)
			}
			if got := maximum(assumptions.Male); got != m {
				t.Errorf("the other maximum moved: %v, was %v", got, m)
			}
			e.reload()
			if rows := e.guaranteedCOIRules(); len(rows) != 2 || !strings.Contains(rows[0], "coi_m") || !strings.Contains(rows[1], "coi_other") {
				t.Errorf("reopened, the rules show as %q", rows)
			}
			if kind != "product" {
				if got := string(mustRead(t, base)); got != baseBefore {
					t.Error("the sensitivity changed the base")
				}
				// The rules' way back.
				e.sensPick("[data-coi-max-source]", "base")
				e.clickSel("dialog .dfoot .primary")
				e.wait(`!document.querySelector("[data-coi-max-source]")`)
				e.js(saveClick, &saved)
				if got := string(mustRead(t, path)); !saved || strings.Contains(got, "guaranteed_table") {
					t.Errorf("Base left (saved %v)\n%s", saved, got)
				}
			}
			e.noErrors("the guaranteed maximum's rules")
		})
	}
}

// coiEngineFile is the file the engine reads for the line: an every-product
// sensitivity has no base of its own, so it is read over the product's.
func coiEngineFile(t *testing.T, e *env, path, base, kind string) string {
	t.Helper()
	if kind != "every product" {
		return path
	}
	p := filepath.Join(e.td, "sens", "over_ul.yaml")
	writeTo(t, p, strings.Replace(string(mustRead(t, path)), "format_version: 2\n", "format_version: 2\nextends: ../"+filepath.Base(base)+"\n", 1))
	return p
}

// loadBasisScenarios loads an assumptions file with the e2e projection's
// scenarios, as a run does.
func loadBasisScenarios(e *env, path string) (*assumptions.Basis, error) {
	e.t.Helper()
	rates, err := scenarios.LoadInterestRates(filepath.Join(e.td, "interest_scenarios_3.yaml"))
	if err != nil {
		e.t.Fatal(err)
	}
	levels, err := scenarios.LoadIndexLevels(filepath.Join(e.td, "index_scenarios.yaml"))
	if err != nil {
		e.t.Fatal(err)
	}
	return assumptions.LoadBasisWith(path, assumptions.LoadOptions{InterestRates: &rates, IndexLevels: &levels})
}
