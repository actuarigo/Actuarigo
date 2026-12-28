//go:build e2e

package e2e

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// saveSetup clicks Save and waits for the save to end: true once the page
// is no longer marked unsaved.
func (e *env) saveSetup() bool {
	e.t.Helper()
	var ok bool
	e.js(saveClick, &ok) // waits out the redraw a save starts, as well
	if !ok {
		var at string
		e.js(`document.getElementById("banners").textContent`, &at)
		e.t.Logf("banners: %s", at)
	}
	return ok
}

// featureSwitch turns a feature's switch on or off where the product page
// places it (its section's master switch, or a switch in a group), going
// to that section first; it does not wait for a confirmation.
func (e *env) featureSwitch(line, feature string, on bool) {
	e.t.Helper()
	if !strings.HasPrefix(e.currentLine(), line) || e.currentLine() != line {
		e.open("/product/" + line + "?s=feature-" + feature)
	} else {
		e.js(`location.hash = "#/product/`+line+`?s=feature-`+feature+`"`, nil)
	}
	e.wait(`!!document.querySelector("#feature-` + feature + ` input[type=checkbox]")`)
	var is bool
	e.js(`document.querySelector("#feature-`+feature+` input[type=checkbox]").checked`, &is)
	if is != on {
		e.clickSel("#feature-" + feature + " .switch")
	}
}

// featureIsOn reads a feature's switch where the page draws it.
func (e *env) featureIsOn(feature string) bool {
	e.t.Helper()
	var on bool
	e.js(`(() => { const i = document.querySelector("#feature-`+feature+` input[type=checkbox]"); return !!i && i.checked; })()`, &on)
	return on
}

// Turning off a GLWB that holds values other than the defaults asks
// first, from its switch on Riders, listing them: Cancel keeps it; Turn off
// turns it off; on again restores it (the session's stash), and Save
// leaves the file's GLWB as it was.
func TestFeatureSwitchTurnOffAsks(t *testing.T) {
	e := newEnvWith(t, emptyProjection[:len(emptyProjection)-len("lines_of_business: []\n")]+
		"scenarios: {interest: interest_scenarios.yaml, run: 1}\nlines_of_business:\n  - {name: fdag, product: fda, inforce: modelpoints_fda.csv, inforce_layout: inforce/actuarigo_fda.yaml, assumptions: fda_glwb.yaml}\n")
	file := filepath.Join(e.td, "fda_glwb.yaml")
	before, _ := os.ReadFile(file)
	e.open("/product/fdag/riders")
	e.wait(`!!document.querySelector("#feature-glwb.on")`)

	e.clickSel("#feature-glwb .switch")
	text := e.dialogText()
	var listed []string
	e.js(`[...document.querySelectorAll("dialog #turn-off li")].map((l) => l.dataset.key)`, &listed)
	if !strings.Contains(text, "Turn off GLWB rider?") || !slices.Contains(listed, "account_value.contract.glwb") || !strings.Contains(text, "restores them") {
		t.Errorf("the confirmation: %q (lists %v)", text, listed)
	}
	e.click("dialog .dfoot", "Cancel")
	e.wait(`!!document.querySelector("#feature-glwb.on") && !document.querySelector("dialog")`)
	e.clickSel("#feature-glwb .switch")
	e.dialogText()
	e.click("dialog .dfoot", "Turn off")
	e.wait(`!document.querySelector("#feature-glwb.on")`)
	e.clickSel("#feature-glwb .switch")
	e.wait(`!!document.querySelector("#feature-glwb.on")`)
	if msg := e.saveDocument(file); msg != "" {
		t.Fatal(msg)
	}
	if after, _ := os.ReadFile(file); !bytes.Equal(before, after) {
		t.Errorf("off and on again changed the file:\n%s", after)
	}
	e.reload()
	e.wait(`!!document.querySelector("#feature-glwb.on")`)
	e.noErrors("feature switch turn off")
}

// When a policy stops paying (eti_election) is a pick on Product
// features; a preneed whose election varies by plan shows it varying, and
// extended term's own inputs (what it covers, its mortality) are shown
// while any policy elects it.
func TestStopsVaries(t *testing.T) {
	e := newEnvWith(t, emptyProjection[:len(emptyProjection)-len("lines_of_business: []\n")]+
		"lines_of_business:\n  - {name: pnm, product: preneed, inforce: modelpoints.csv, inforce_layout: inforce/actuarigo_standard.yaml, assumptions: pn_mixed.yaml}\n")
	file := filepath.Join(e.td, "pn_mixed.yaml")
	os.WriteFile(file, []byte("format_version: 2\nextends: liability_assumptions.yaml\nbasis_name: pn_mixed\neti_election:\n  - {plan: MP3, value: 1}\n  - {value: 0}\n"), 0o644)
	e.open("/product/pnm?s=field-eti_election")
	e.wait(`location.hash.startsWith("#/product/pnm/features") && !!document.getElementById("field-eti_election")`)
	e.wait(`!!document.getElementById("field-eti_amount") && !!document.getElementById("field-eti_mortality_scalar")`)
	e.noErrors("stops varies")
}
