//go:build e2e

package e2e

import (
	"bytes"
	"maps"
	"path/filepath"
	"strings"
	"testing"
)

// The first save of a product's file on its page changes the one value
// typed: a rule of a commission, then a rate of an expense, each beside
// numbers in their long form and notes of every kind (ACT-460).
func TestFirstSaveKeepsNotesOnPage(t *testing.T) {
	const (
		file  = "liability_assumptions_endowment.yaml"
		rules = "      rate:\n        - {plan: ESP10, value: 0.04}\n        - {value: 0.40}\n"
		noted = "      rate:   # by plan\n        # the ten-year plan\n        - {plan: ESP10, value: 0.0400}   # of ESP10\n        # every other\n        - {value: 0.400}   # the rest\n"
	)
	e := newItemSrcEnv(t)
	path := filepath.Join(e.td, file)
	text := e.readFile(file)
	for _, r := range [][2]string{
		{rules, noted},
		{"format_version: 2\n", "format_version: 2   # the shape\n"},
		{"      rate: 150.00\n", "      # paid once\n      rate: 150.00   # each policy\n"},
		{"      rate: 60.00\n", "      rate: 60.00   # each year\n"},
	} {
		if !strings.Contains(text, r[0]) {
			t.Fatalf("the endowment has no %q", r[0])
		}
		text = strings.Replace(text, r[0], r[1], 1)
	}
	writeTo(t, path, text)
	check := func(what, was, is string) {
		t.Helper()
		if msg := e.isSave(); msg != "" {
			t.Fatalf("%s not saved: %s", what, msg)
		}
		want := strings.Replace(text, was, is, 1)
		if got := e.readFile(file); want == text || got != want {
			t.Errorf("%s:\n%s", what, strings.Join(lineDiff([]byte(want), []byte(got)), "\n"))
		}
		text = e.readFile(file)
	}
	const rate = `.kcostitem [data-row="rate"]`
	e.isOpen(isPage{"commission item", "endowment", "commissions/0", ".kcostitem", file}, false)
	e.clickSel(rate + " [data-varied-toggle]")
	const rest = `[...document.querySelectorAll('` + rate + ` input')].find((i) => i.value && Number(i.value) === 0.4)`
	e.wait("!!" + rest)
	e.js(`((i) => { i.value = "0.35"; for (const n of ["input", "change"]) i.dispatchEvent(new Event(n, { bubbles: true })); return true; })(`+rest+`)`, nil)
	check("the rest's rule", "0.400}", "0.35}")
	e.isOpen(isPage{"expense item", "endowment", "expenses/0", ".kcostitem", file}, false)
	e.typeIn(rate+" [data-varied] input", "160")
	check("the first expense's rate", "rate: 150.00   # each", "rate: 160   # each")
	e.noErrors("the first saves")
}

// One of two rules that say the same, taken out in the rules editor: the
// note that goes is its own. The file is a Windows one, its byte-order mark
// and line endings kept (ACT-460).
func TestIdenticalRuleRemovedOnPage(t *testing.T) {
	const (
		file     = "liability_assumptions_endowment.yaml"
		was      = "    - {issue_age: [0, 39],  value: 0.15}\n"
		one, two = "    - {issue_age: [0, 39],  value: 0.150}   # one\n", "    - {issue_age: [0, 39],  value: 0.150}   # two\n"
		sel      = `[id="field-mortality.scalar"]`
	)
	e := newItemSrcEnv(t)
	text := e.readFile(file)
	if !strings.Contains(text, was) {
		t.Fatal("the endowment's mortality scalar is not as the test expects")
	}
	windows := func(rules string) string {
		return "\ufeff" + strings.ReplaceAll(strings.Replace(text, was, rules, 1), "\n", "\r\n")
	}
	writeTo(t, filepath.Join(e.td, file), windows(one+two))
	e.open("/product/endowment/mortality")
	e.toRulesEditor(sel)
	e.wait(`document.querySelectorAll('` + sel + ` [aria-label^="remove r"]').length > 1`)
	e.js(`(document.querySelector('`+sel+` [aria-label^="remove r"]').click(), true)`, nil)
	var saved bool
	e.js(saveClick, &saved)
	if got, want := e.readFile(file), windows(two); got != want {
		t.Errorf("the first removed:\n%s", strings.Join(lineDiff([]byte(want), []byte(got)), "\n"))
	}
	e.noErrors("a rule removed")
}

// A number changed on an Every product page: the file's improvement map, on
// the same page, stays a map with its notes (ACT-460).
func TestEveryProductKeepsMapOnPage(t *testing.T) {
	const (
		text = "# Ours.\nformat_version: 2\n\nmortality:\n  scalar: 1.20   # the study\n  improvement:   # merged\n    rate: 0.0100   # a year\n    base_year: 2015\n"
		sel  = `[id="field-mortality.scalar"]`
	)
	e := newItemSrcEnv(t)
	path := e.sensFile("act460_every", "")
	writeTo(t, path, text)
	e.addSens("every460", "", path)
	e.open(sensRoute("every460", "", "mortality"))
	e.wait(`!!document.querySelector('` + sel + ` input')`)
	e.typeIn(sel+" input", "1.3")
	var saved bool
	e.js(saveClick, &saved)
	if got, want := readText(t, path), strings.Replace(text, "1.20 ", "1.3  ", 1); !saved || got != want {
		t.Errorf("saved %v:\n%s", saved, strings.Join(lineDiff([]byte(want), []byte(got)), "\n"))
	}
	e.noErrors("every product")
}

// An Every product file holding an input the page shows only under a choice
// the file does not make: Scale put on the lapse, the input stays and the
// run is that of the file edited by hand (ACT-460).
func TestInputWithoutItsChoiceKeptOnPage(t *testing.T) {
	const text = "format_version: 2\n\ndividends:\n  bonus: {first_bonus_year: 3}   # ours\n"
	e := newEnvWith(t, `valuation_date: 2026-01-31
horizon_years: 50
time_step: monthly
scenarios: {interest: interest_scenarios_3.yaml, index: index_scenarios.yaml, run: 1}
lines_of_business:
  - {name: wl, product: whole_life, inforce: modelpoints_bonus_wl.csv, inforce_layout: inforce/actuarigo_par.yaml, assumptions: bonus_wl.yaml, reserve_method: pv_cash_flows}
  - {name: endow, product: endowment, inforce: modelpoints_bonus_endowment.csv, inforce_layout: inforce/actuarigo_par.yaml, assumptions: bonus_endowment_uk.yaml, reserve_method: pv_cash_flows}
`)
	path := e.sensFile("act460_choice", "")
	writeTo(t, path, text)
	e.addSens("choice460", "", path)
	const sel = "[id='field-lapse.scalar']"
	e.open(sensRoute("choice460", "", "lapse"))
	e.wait(`!!document.querySelector("` + sel + ` .num")`)
	e.sensPick(sel, "scale")
	e.wait(`!!document.querySelector("` + sel + ` input[data-operand]")`)
	e.typeIn(sel+" input[data-operand]", "1.1")
	var saved bool
	e.js(saveClick, &saved)
	got := readText(t, path)
	if !saved || !strings.Contains(got, "\ndividends:\n  bonus: {first_bonus_year: 3}   # ours\n") || !strings.Contains(got, "scalar: {times: 1.1}") {
		t.Fatalf("saved %v:\n%s", saved, got)
	}
	hand, lapse := e.sensFile("act460_hand", ""), e.sensFile("act460_lapse", "")
	writeTo(t, hand, text+"lapse:\n  scalar: {times: 1.1}\n")
	writeTo(t, lapse, "format_version: 2\nlapse:\n  scalar: {times: 1.1}\n")
	for _, line := range []string{"wl", "endow"} {
		want := e.resetRun(line, hand, true)
		if !maps.EqualFunc(want, e.resetRun(line, path, true), bytes.Equal) {
			t.Errorf("%s: the saved file runs otherwise than the one edited by hand", line)
		}
		if maps.EqualFunc(want, e.resetRun(line, lapse, true), bytes.Equal) {
			t.Errorf("%s: the first bonus year moves nothing: the test shows nothing", line)
		}
	}
	e.noErrors("an input without its choice")
}
