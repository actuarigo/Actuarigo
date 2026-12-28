//go:build e2e

package e2e

import (
	"path/filepath"
	"strings"
	"testing"
)

// K01 (ACT-164) as a user meets it: the product's value varies by sex; a
// sensitivity changes the female row and leaves the others on Base; the
// product's rates then change, and so does another item of its list. The
// rows left on Base follow, on a field of the product and inside an expense
// or a commission (ACT-461), and so does the other item. Saved, reopened from
// disk, and run against a sensitivity with the same rates written by hand.
func TestSensitivityRowsFollowProduct(t *testing.T) {
	const file = "liability_assumptions_endowment.yaml"
	const child = "sens/is_endowment.yaml"
	for _, c := range []struct {
		name, route, sel string
		was              string // the product fixture's value, replaced by rules
		key, ind         string
		rates            [4]string // female, male, other; female typed
		later            [2]string // male and other afterwards
		item             bool
		other            [2]string // another item's rate, and its later one
	}{
		{"lapse", "lapse", `[id="field-lapse.scalar"]`, "\nlapse:\n", "\nlapse:\n  scalar:", "    ", [4]string{"0.7", "0.5", "1", "1.6"}, [2]string{"0.9", "1.2"}, false, [2]string{}},
		{"expense", "expenses/3", `.kcostitem [data-row="rate"]`, "rate: 60.00\n", "rate:", "        ", [4]string{"70", "50", "1", "400"}, [2]string{"300", "200"}, true, [2]string{"rate: 0.025\n", "rate: 0.04\n"}},
		{"commission", "commissions/0", `.kcostitem [data-row="rate"]`, "rate:\n        - {plan: ESP10, value: 0.04}\n        - {value: 0.40}\n", "rate:", "        ", [4]string{"0.3", "0.2", "0.1", "0.6"}, [2]string{"0.5", "0.4"}, true,
			[2]string{"value: [0.05, 0.05, 0.05, 0.05, 0.02]", "value: [0.09, 0.05, 0.05, 0.05, 0.02]"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newItemSrcEnv(t)
			original := e.readFile(file)
			if strings.Count(original, c.was) != 1 {
				t.Fatalf("the fixture has not one %q", c.was)
			}
			rules := func(female, male, other string) string {
				return "\n" + c.ind + "- {sex: female, value: " + female + "}\n" + c.ind + "- {sex: male, value: " + male + "}\n" + c.ind + "- {value: " + other + "}\n"
			}
			product := func(female, male, other string) string {
				text := strings.Replace(original, c.was, c.key+rules(female, male, other), 1)
				writeTo(t, filepath.Join(e.td, file), text)
				return text
			}
			before := product(c.rates[0], c.rates[1], c.rates[2])
			route := "/sensitivity/" + itemSrcSens + "/product/endowment/" + c.route
			female := c.sel + ` [data-branch="female"]`
			open := func() {
				t.Helper()
				e.open(route)
				e.reload()
				e.wait(`!!document.querySelector(` + jsString(c.sel+" [data-varied]") + `)`)
			}
			expand := func() {
				t.Helper()
				if !e.has(female) {
					e.clickSel(c.sel + " [data-varied-toggle]")
				}
				e.wait(`!!document.querySelector(` + jsString(female) + `)`)
			}
			row := func(sel string) (state string) {
				t.Helper()
				e.js(`document.querySelector(`+jsString(sel+" .num")+`)?.dataset.sens || ""`, &state)
				return state
			}
			open()
			if src, text := e.srcShown(c.sel); src != "Base" {
				t.Fatalf("opens as %s %q", src, text)
			}
			// An item's rate opens its rows on Value; a field's, on
			// Varies by….
			if strings.HasPrefix(c.sel, "[id=") {
				e.srcPick(c.sel, "more:Varies by…")
			} else {
				e.srcPick(c.sel, "value")
			}
			expand()
			e.sensPick(female, "value")
			e.wait(`!!document.querySelector(` + jsString(female+" input:not([readonly])") + `)`)
			e.typeIn(female+" input", c.rates[3])
			e.mouseSave()
			saved := e.readFile(child)
			if !strings.Contains(saved, "{sex: female, value: "+c.rates[3]+"}") || !strings.Contains(saved, "from_base") || strings.Contains(saved, "sex: male") || strings.Contains(saved, "change_by_name") != c.item {
				t.Errorf("the rows left on Base are not saved as they run:\n%s", saved)
			}
			shown := func(when string) {
				t.Helper()
				expand()
				for sel, want := range map[string]string{female: "value", c.sel + ` [data-branch="male"]`: "base", c.sel + ` [data-branch-rest]`: "base"} {
					if got := row(sel); got != want {
						t.Errorf("%s: %s shows %s, want %s", when, sel, got, want)
					}
				}
			}
			shown("saved")
			if e.readFile(file) != before {
				t.Error("the save changed the product")
			}

			// The product's female rate comes to match the typed one: the
			// row is still the sensitivity's own; the others follow.
			after := product(c.rates[3], c.later[0], c.later[1])
			if c.item { // another item changes too
				if strings.Count(after, c.other[0]) != 1 {
					t.Fatalf("the fixture has not one %q", c.other[0])
				}
				after = strings.Replace(after, c.other[0], c.other[1], 1)
				writeTo(t, filepath.Join(e.td, file), after)
			}
			later := c.later
			open()
			shown("reopened")
			var male string
			e.js(`document.querySelector(`+jsString(c.sel+` [data-branch="male"]`)+`).textContent + (document.querySelector(`+jsString(c.sel+` [data-branch="male"] input`)+`)?.value || "")`, &male)
			if !strings.Contains(male, later[0]) {
				t.Errorf("the male row reads %q, not %s", male, later[0])
			}

			// The run, against the product with the female rate typed in.
			control := e.sensFile("by_hand", "by_hand_base.yaml")
			byHand := func(male, other string, follows bool) {
				text := strings.Replace(original, c.was, c.key+rules(c.rates[3], male, other), 1)
				if follows {
					text = strings.Replace(text, c.other[0], c.other[1], 1)
				}
				writeTo(t, filepath.Join(e.td, "by_hand_base.yaml"), text)
			}
			byHand(later[0], later[1], c.item)
			want := e.resetRun("endowment", control, false)
			if diff := differing(want, e.resetRun("endowment", filepath.Join(e.td, child), false)); len(diff) > 0 {
				t.Errorf("the sensitivity runs otherwise than the rates written by hand: %v", diff)
			}
			byHand(c.rates[1], c.rates[2], false)
			if len(differing(want, e.resetRun("endowment", control, false))) == 0 {
				t.Error("the product's change moves nothing: the comparison shows nothing")
			}

			// Base picked for the row typed: saved, nothing is left of the
			// change.
			back := func(sel string) {
				t.Helper()
				expand()
				e.sensPick(sel, "base")
				if e.has("dialog[open]") {
					e.dialogNext("Back to the base?")
				}
			}
			back(female)
			e.mouseSave()
			if got := e.readFile(child); strings.Contains(got, c.rates[3]) || strings.Contains(got, "by_name") {
				t.Errorf("Base picked, the row is still the file's own:\n%s", got)
			}
			if e.readFile(file) != after {
				t.Error("the save changed the product")
			}
			e.noErrors(c.name)
		})
	}
}

// The product's field cleared after a sensitivity left rows on Base over
// it: the sensitivity runs, those rows at the product's blank, and the page
// shows them on Base, after another edit of the typed row too.
func TestSensitivityRowsOverClearedProduct(t *testing.T) {
	const file, child = "liability_assumptions_endowment.yaml", "sens/is_endowment.yaml"
	const sel = `[id="field-lapse.scalar"]`
	e := newItemSrcEnv(t)
	original := e.readFile(file)
	writeTo(t, filepath.Join(e.td, file), strings.Replace(original, "\nlapse:\n",
		"\nlapse:\n  scalar:\n    - {sex: female, value: 0.7}\n    - {sex: male, value: 0.5}\n    - {value: 1.0}\n", 1))
	row := func(name string) string { return sel + ` [data-branch="` + name + `"]` }
	const rest = sel + ` [data-branch-rest]`
	open := func() {
		t.Helper()
		e.open("/sensitivity/" + itemSrcSens + "/product/endowment/lapse")
		e.reload()
		e.wait(`!!document.querySelector(` + jsString(sel+" [data-varied]") + `)`)
	}
	expand := func() {
		t.Helper()
		if !e.has(row("female")) {
			e.clickSel(sel + " [data-varied-toggle]")
		}
		e.wait(`!!document.querySelector(` + jsString(row("female")) + `)`)
	}
	typeFemale := func(v string) {
		t.Helper()
		if !e.has(row("female") + " input:not([readonly])") {
			e.sensPick(row("female"), "value")
		}
		e.wait(`!!document.querySelector(` + jsString(row("female")+" input:not([readonly])") + `)`)
		e.typeIn(row("female")+" input", v)
		e.mouseSave()
	}
	open()
	e.srcPick(sel, "more:Varies by…")
	expand()
	typeFemale("1.6")

	// The product's field put back to Default on its own page.
	e.open("/product/endowment/lapse")
	e.wait(`!!document.querySelector(` + jsString(sel+" .src") + `)`)
	e.srcPick(sel, "default")
	e.mouseSave()
	if got := e.readFile(file); strings.Contains(got, "sex: male, value: 0.5") {
		t.Fatalf("the product is not cleared:\n%s", got)
	}

	control := e.sensFile("by_hand", file)
	runs := func(female string) {
		t.Helper()
		saved := e.readFile(child)
		if !strings.Contains(saved, "{sex: female, value: "+female+"}") || !strings.Contains(saved, "{from_base: true}") {
			t.Errorf("the rows left on Base are not saved so:\n%s", saved)
		}
		writeTo(t, control, strings.Replace(saved, "{from_base: true}", "{}", 1))
		if diff := differing(e.resetRun("endowment", control, false), e.resetRun("endowment", filepath.Join(e.td, child), false)); len(diff) > 0 {
			t.Errorf("the rows left on Base do not run at the product's blank: %v", diff)
		}
	}
	shown := func(when string) {
		t.Helper()
		expand()
		for at, want := range map[string]string{row("female"): "value", rest: "base"} {
			var got string
			e.js(`document.querySelector(`+jsString(at+" .num")+`)?.dataset.sens || ""`, &got)
			if got != want {
				t.Errorf("%s: %s shows %q, want %s", when, at, got, want)
			}
		}
	}
	runs("1.6")
	open()
	shown("reopened")
	typeFemale("1.4")
	shown("changed again")
	runs("1.4")
	e.noErrors("cleared product")
}

// A row held while the product says the same is let go by the page's Reset
// to Base: another row typed next, in the same session, leaves it on Base.
func TestSensitivityRowResetToBase(t *testing.T) {
	const child = "sens/is_endowment.yaml"
	e := newItemSrcEnv(t)
	original := e.readFile("liability_assumptions_endowment.yaml")
	writeTo(t, filepath.Join(e.td, "liability_assumptions_endowment.yaml"), strings.Replace(original, "\nlapse:\n",
		"\nlapse:\n  scalar:\n    - {sex: female, value: 1.6}\n    - {sex: male, value: 0.5}\n    - {value: 1}\n", 1))
	was := e.readFile(child)
	writeTo(t, filepath.Join(e.td, child), was+"\nlapse:\n  scalar:\n    - {sex: female, value: 1.6}\n    - {from_base: true}\n")
	const sel = `[id="field-lapse.scalar"]`
	e.open("/sensitivity/" + itemSrcSens + "/product/endowment/lapse")
	e.reload()
	row := func(sex string) string { return sel + ` [data-branch="` + sex + `"]` }
	expand := func() {
		t.Helper()
		if !e.has(row("female")) {
			e.clickSel(sel + " [data-varied-toggle]")
		}
		e.wait(`!!document.querySelector(` + jsString(row("female")) + `)`)
	}
	state := func(sex string) (s string) {
		t.Helper()
		e.js(`document.querySelector(`+jsString(row(sex)+" .num")+`)?.dataset.sens || ""`, &s)
		return s
	}
	e.wait(`!!document.querySelector(` + jsString(sel+" [data-varied]") + `)`)
	expand()
	if got := state("female"); got != "value" {
		t.Fatalf("the held row opens on %s", got)
	}
	e.click("body", "Reset to Base")
	e.wait(`document.querySelector("#toasts, .toast")?.textContent.includes("Reset to Base")`)
	e.srcPick(sel, "more:Varies by…")
	expand()
	if got := state("female"); got != "base" {
		t.Errorf("reset, the held row shows %s", got)
	}
	e.sensPick(row("male"), "value")
	e.wait(`!!document.querySelector(` + jsString(row("male")+" input:not([readonly])") + `)`)
	e.typeIn(row("male")+" input", "0.3")
	e.mouseSave()
	saved := e.readFile(child)
	if !strings.Contains(saved, "{sex: male, value: 0.3}") || !strings.Contains(saved, "{from_base: true}") || strings.Contains(saved, "sex: female, value") {
		t.Errorf("the reset row is the file's own again:\n%s", saved)
	}
	e.noErrors("reset")
}

// A commissions list an earlier version copied whole into a sensitivity:
// its fields show Value, though the product says the same. Base picked on
// one, with no number moved, writes the list as its changes alone, and the
// page then shows the rest on Base, saved and reopened.
func TestSensitivityCopiedListBackToBase(t *testing.T) {
	const child, sel = "sens/is_endowment.yaml", `.kcostitem [data-row="rate"]`
	e := newItemSrcEnv(t)
	writeTo(t, filepath.Join(e.td, child), e.readFile(child)+`commissions:
  items:
    - name: First-year commission
      charged_on: premium
      rate: [{plan: ESP10, value: 0.04}, {value: 0.40}]
      to_policy_year: 1
    - name: Renewal commission
      charged_on: premium
      rate_by_policy_year: [{plan: ESP10, value: []}, {value: [0.05, 0.05, 0.05, 0.05, 0.02]}]
      from_policy_year: 2
      inflation: 0.03
`)
	open := func(item string) {
		t.Helper()
		e.open("/sensitivity/" + itemSrcSens + "/product/endowment/commissions/" + item)
		e.reload()
		e.wait(`!!document.querySelector(` + jsString(sel) + `)`)
	}
	row := func(sel string) (state string) {
		t.Helper()
		e.js(`document.querySelector(`+jsString(sel+" .num")+`)?.dataset.sens || ""`, &state)
		return state
	}
	const first = sel + ` [data-branch="ESP10"]`
	expand := func() {
		t.Helper()
		if !e.has(first) {
			e.clickSel(sel + " [data-varied-toggle]")
		}
		e.wait(`!!document.querySelector(` + jsString(first) + `)`)
	}
	open("0")
	expand()
	if got := row(first); got != "value" {
		t.Errorf("a copied row shows %q, want value", got)
	}
	e.sensPick(first, "base")
	if e.has("dialog[open]") {
		e.dialogNext("Back to the base?")
	}
	e.mouseSave()
	got := e.readFile(child)
	if strings.Contains(got, "First-year") || !strings.Contains(got, "change_by_name:\n      - name: Renewal commission\n        inflation: 0.03\n") {
		t.Fatalf("not the change alone:\n%s", got)
	}
	open("0")
	if src, text := e.srcShown(sel); src != "Base" {
		t.Errorf("reopened as %s %q, want Base", src, text)
	}
	e.noErrors("a copied list")
}

// A commission's rate changed in a sensitivity holds what it is charged on:
// the page shows both as the sensitivity's own. The product then charges it
// another way; Base picked on the rate takes both back to the product's at
// once, and nothing is left in the file.
func TestSensitivityRateLetsGoOfItsBasis(t *testing.T) {
	const file, child = "liability_assumptions_endowment.yaml", "sens/is_endowment.yaml"
	const rate, on = `.kcostitem [data-row="rate"]`, `.kcostitem [data-row="charged_on"]`
	e := newItemSrcEnv(t)
	original := e.readFile(file)
	const was = "rate:\n        - {plan: ESP10, value: 0.04}\n        - {value: 0.40}\n"
	if strings.Count(original, was) != 1 {
		t.Fatal("the fixture moved")
	}
	writeTo(t, filepath.Join(e.td, file), strings.Replace(original, was, "rate: 0.4\n", 1))
	open := func() {
		t.Helper()
		e.open("/sensitivity/" + itemSrcSens + "/product/endowment/commissions/0")
		e.reload()
		e.wait(`!!document.querySelector(` + jsString(rate) + `)`)
	}
	charged := func() (text string) {
		t.Helper()
		e.js(`document.querySelector(`+jsString(on+" select")+`)?.selectedOptions[0]?.textContent || "(no row)"`, &text)
		return text
	}
	open()
	e.srcPick(rate, "value")
	e.wait(`!!document.querySelector(` + jsString(rate+" input:not([readonly])") + `)`)
	e.typeIn(rate+" input", "0.04")
	e.mouseSave()
	if got := e.readFile(child); !strings.Contains(got, "charged_on: premium\n        rate: 0.04\n") {
		t.Fatalf("not held together:\n%s", got)
	}
	writeTo(t, filepath.Join(e.td, file), strings.Replace(strings.Replace(original, was, "rate: 25\n", 1), "- name: First-year commission\n      charged_on: premium", "- name: First-year commission\n      charged_on: per_policy", 1))
	open()
	if got := charged(); got != "Premium" {
		t.Errorf("charged on reads %q, want premium", got)
	}
	e.srcPick(rate, "base")
	if e.has("dialog[open]") {
		e.dialogNext("Back to the base?")
	}
	e.wait(`document.querySelector(` + jsString(on+" select") + `)?.selectedOptions[0]?.textContent === "Base · Per policy"`)
	e.mouseSave()
	if got := e.readFile(child); strings.Contains(got, "commissions") {
		t.Errorf("Base picked, a part is left:\n%s", got)
	}
	open()
	if src, text := e.srcShown(rate); src != "Base" {
		t.Errorf("reopened as %s %q, want Base", src, text)
	}
	e.noErrors("a rate and its basis")
}
