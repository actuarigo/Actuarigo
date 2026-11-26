//go:build e2e

package e2e

import (
	"strings"
	"testing"
)

// Every blank looks the same (UI02_2d): on a new FDA's Annuitization,
// Fees and Premiums pages, each empty field shows its blank meaning in
// muted text (its schema row's Blank, in its short form), a table with no
// file and an in-force source that is not mapped show it too; typing 0
// shows it in ink.
func TestBlankDisplayFDA(t *testing.T) {
	e := newEnvWith(t, emptyProjection)
	e.newProduct("fda", "f1")
	const muted, ink = "rgb(110, 110, 115)", "rgb(29, 29, 31)"
	type box struct{ Label, Value, Placeholder, Color string }
	// every is each typed input of the page: its value, placeholder and the
	// colour of the placeholder.
	every := func() []box {
		var out []box
		e.js(`[...document.querySelectorAll(".num[data-source] input[type=text]")].map(i => ({ Label: i.getAttribute("aria-label"), Value: i.value, Placeholder: i.placeholder, Color: getComputedStyle(i, "::placeholder").color }))`, &out)
		return out
	}
	for _, sec := range []string{"annuitization", "valuation", "charges", "premiums"} {
		e.toSection(sec)
		e.wait(`!!document.querySelector(".num[data-source]")`)
		for _, b := range every() {
			// A new product holds nothing the user has not typed: every input is
			// empty, its blank meaning muted inside it.
			if b.Value != "" || b.Placeholder == "" || b.Placeholder == "table file" || b.Color != muted {
				t.Errorf("%s: %q shows %+v, want empty with its blank meaning in muted text", sec, b.Label, b)
			}
		}
		e.fullShot("blank_display_" + sec)
	}

	e.toSection("annuitization")
	e.wait(`!!document.querySelector("input[aria-label='Annuitization rate']")`)
	var rate string
	e.js(`document.querySelector("input[aria-label='Annuitization rate']").placeholder`, &rate)
	if rate != "blank — runs as 0" {
		t.Errorf("the annuitization rate's blank: %q", rate)
	}
	e.toSection("valuation")
	e.wait(`!!document.querySelector("input[aria-label='Annuitization purchase mortality']")`)
	var mort string
	e.js(`document.querySelector("input[aria-label='Annuitization purchase mortality']").placeholder`, &mort)
	if !strings.HasPrefix(mort, "an annuity certain") {
		t.Errorf("purchase mortality's blank: %q", mort)
	}
	e.toSection("annuitization")
	e.wait(`!!document.querySelector("input[aria-label='Annuitization rate']")`)
	// A value typed, 0 included, is set: purple (TB2a, D11), not the
	// blank's muted grey.
	e.typeIn(`input[aria-label='Annuitization rate']`, "0")
	var typed struct{ Value, Color string }
	e.js(`(() => { const i = document.querySelector("input[aria-label='Annuitization rate']"); return { Value: i.value, Color: getComputedStyle(i).color }; })()`, &typed)
	if typed.Value != "0" || typed.Color != "rgb(91, 45, 170)" {
		t.Errorf("a typed 0: %+v, want 0 in the accent", typed)
	}

	// An in-force field not mapped is on Default (UI03): the muted blank
	// meaning, not "not mapped" (the premiums paid to date, on Current
	// balances, CB1).
	e.toSection("balances")
	e.wait(`!!document.querySelector(".num[data-source=default][data-inforce-key] input")`)
	var src struct {
		Text, Color string
		Blank       bool
	}
	e.js(`(() => { const n = document.querySelector(".num[data-source=default][data-inforce-key]"), i = n.querySelector("input"); return { Text: i.placeholder, Color: getComputedStyle(i, "::placeholder").color, Blank: "blank" in n.dataset }; })()`, &src)
	if src.Text == "" || src.Text == "not mapped" || !src.Blank || src.Color != muted {
		t.Errorf("the unmapped in-force field: %+v", src)
	}
	e.noErrors("blank display")
}
