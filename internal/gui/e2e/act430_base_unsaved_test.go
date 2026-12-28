//go:build e2e

package e2e

import (
	"path/filepath"
	"strings"
	"testing"
)

// ACT-430: a pick that takes away what the sensitivity set marks the page
// changed: Base for the last row typed (a number, a list by year, a table, an
// input of a list's item), or rows in place of an operator. Leaving asks;
// Discard leaves the file as it was with the mark gone, and Save writes the
// change. Before, the page looked saved and leaving lost the change with no
// question.
func TestACT430LastRowToBase(t *testing.T) {
	const (
		scalar = `[id="field-lapse.scalar"]`
		years  = `[id="field-lapse.rates_by_policy_year"]`
		rate   = `.kcostitem [data-row="rate"]`
	)
	rowToBase := func(e *env, field string) {
		male := field + ` [data-branch="male"]`
		e.wait(`!!document.querySelector('` + field + ` [data-varied-toggle]')`)
		e.clickSel(field + " [data-varied-toggle]")
		e.wait(`!!document.querySelector('` + male + `')`)
		e.sensPick(male, "base")
		e.wait(`!!document.querySelector('dialog[open]') || !!document.querySelector('` + male + ` .num[data-source=base]')`)
		e.js(`(() => { const b = [...document.querySelectorAll("dialog[open] button")].find((b) => b.textContent === "Use the base"); if (b) b.click(); return true; })()`, nil)
		e.wait(`!!document.querySelector('` + male + ` .num[data-source=base]')`)
	}
	fieldToBase := func(e *env, field string) {
		e.wait(`!!document.querySelector('` + field + ` .src')`)
		e.sensPick(field, "base")
		e.wait(`!!document.querySelector('dialog[open]') || !!document.querySelector('` + field + ` .num[data-source=base]')`)
		e.js(`(() => { const b = [...document.querySelectorAll("dialog[open] button")].find((b) => b.textContent === "Use the base"); if (b) b.click(); return true; })()`, nil)
		e.wait(`!!document.querySelector('` + field + ` .num[data-source=base]')`)
	}
	rowsForOperator := func(e *env, field string) {
		male := field + ` [data-branch="male"]`
		e.wait(`!!document.querySelector('` + field + ` .src')`)
		e.sensPick(field, "more:Varies by…")
		e.wait(`!!document.querySelector('` + male + `') || !!document.querySelector('.kmenu button[data-value="dim:sex"]')`)
		if !e.has(male) {
			e.clickSel(`.kmenu button[data-value="dim:sex"]`)
			e.wait(`!!document.querySelector('` + male + `')`)
		}
	}
	const lapse, expense = "lapse:\n  ", "expenses:\n  items:\n    replace_by_name:\n      - name: Maintenance per policy\n        counts_as: maintenance\n        charged_on: per_policy\n        "
	for _, c := range []struct {
		name, line, base, section, field string
		own, mark                        string // the sensitivity's value, and the part of it the pick takes away
		pick                             func(e *env, field string)
	}{
		{"Base for the last row typed", "term", "liability_assumptions_term.yaml", "lapse", scalar, lapse + "scalar: [{sex: male, value: 1.6}, {from_base: true}]", "1.6", rowToBase},
		{"rows in place of a scale", "term", "liability_assumptions_term.yaml", "lapse", scalar, lapse + "scalar: {times: 1.6}", "1.6", rowsForOperator},
		{"rows in place of an add", "term", "liability_assumptions_term.yaml", "lapse", scalar, lapse + "scalar: {plus: 1.6}", "1.6", rowsForOperator},
		{"Base for a list by year", "preneed", "liability_assumptions.yaml", "lapse", years, lapse + "rates_by_policy_year: [{sex: male, value: [0.16]}, {from_base: true}]", "0.16", rowToBase},
		{"Base for a table", "term", "liability_assumptions_term.yaml", "lapse", scalar, lapse + "scalar: [{sex: male, from_table: act430.csv}, {from_base: true}]", "act430.csv", rowToBase},
		{"Base in an expense", "preneed", "liability_assumptions.yaml", "expenses/0", rate, expense + "rate: 16.5", "16.5", fieldToBase},
	} {
		for _, leave := range []string{"Save", "Discard"} {
			t.Run(c.name+", "+leave, func(t *testing.T) {
				e := newEnv(t)
				if c.line == "term" {
					raw := e.readFile(c.base)
					text := strings.Replace(raw, "\nlapse:\n", "\nlapse:\n  scalar: 0.7\n", 1)
					if text == raw {
						t.Fatal("fixture moved")
					}
					writeTo(t, filepath.Join(e.td, c.base), text)
				}
				file := e.sensFile("act430", c.base)
				rel, err := filepath.Rel(e.td, file)
				if err != nil {
					t.Fatal(err)
				}
				writeTo(t, filepath.Join(filepath.Dir(file), "act430.csv"), "plan_code,value\nNONE,1.6\n")
				writeTo(t, file, e.readFile(rel)+c.own+"\n")
				before := e.readFile(rel)
				e.openSens("act430", c.line, file, c.section)
				if e.has("#unsaved:not(.hidden)") {
					t.Fatal("opened with changes")
				}
				c.pick(e, c.field)
				if !e.has("#unsaved:not(.hidden)") {
					t.Error("the pick does not mark the page changed")
				}
				e.js(`(location.hash = "#/liabilities/products", true)`, nil)
				var asked bool
				e.js(`(async () => { for (let i = 0; i < 40; i++) { if (document.querySelector("dialog[open]")) return true; await new Promise((r) => setTimeout(r, 50)); } return false; })()`, &asked)
				if !asked {
					t.Fatalf("left with no question; the file still holds the row: %v", e.readFile(rel) == before)
				}
				e.leaveBy(leave)
				e.wait(`location.hash === "#/liabilities/products" && document.getElementById("unsaved").classList.contains("hidden")`)
				source := `:not([data-source=base])`
				if leave == "Save" {
					source = `[data-source=base]`
					waitFor(t, func() bool { return !strings.Contains(e.readFile(rel), c.mark) })
				} else if e.readFile(rel) != before {
					t.Errorf("discarded, and the file changed:\n%s", e.readFile(rel))
				}
				e.coldOpen(sensRoute("act430", c.line, c.section))
				e.wait(`!!document.querySelector('` + c.field + ` .src')`)
				var back bool
				e.js(`!!document.querySelector('`+c.field+` .num`+source+`') || `+map[string]string{"Save": "false", "Discard": "!!document.querySelector('" + c.field + " [data-varied-row]')"}[leave], &back)
				if !back {
					t.Errorf("reopened after %s, the field is not as it should be:\n%s", leave, e.readFile(rel))
				}
				e.noErrors(c.section)
			})
		}
	}
}
