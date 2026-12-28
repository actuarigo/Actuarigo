//go:build e2e

package e2e

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// sgEndColumn adds the in-force column SG_END to the ULSG test file: 92
// for every record but the 4th and 8th, blank.
func sgEndColumn(t *testing.T, td string) {
	t.Helper()
	csv := filepath.Join(td, "modelpoints_ulsg.csv")
	raw, err := os.ReadFile(csv)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimRight(string(raw), "\n"), "\n")
	lines[0] += ",SG_END"
	for i := 1; i < len(lines); i++ {
		if i == 4 || i == 8 {
			lines[i] += ","
		} else {
			lines[i] += ",92"
		}
	}
	os.WriteFile(csv, []byte(strings.Join(lines, "\n")+"\n"), 0o644)
}

// sgEndPick opens the nlg guarantee and picks the in-force column SG_END
// for its To age, then saves.
func (e *env) sgEndPick() {
	e.t.Helper()
	e.wait(`!!document.querySelector(` + jsString(sgBlock) + `)`)
	e.openGuarantee("nlg")
	row := sgItem("nlg") + ` [data-part='to_age']`
	e.pickSource(row, "inforce:SG_END")
	e.wait(`(document.querySelector(` + jsString(row) + `) || {textContent: ""}).textContent.includes("SG_END")`)
	e.save()
}

// sgEndChecks are the checks after the pick: the saved file keeps the nlg
// guarantee, each policy's end its column's (92, none for a blank), and the
// block's read-back names the column and says once how many policies have
// no guarantee (walk finding 111: the guarantee was dropped, the
// read-back said a whole number was required).
func (e *env) sgEndChecks(file string) {
	e.t.Helper()
	b, err := loadBasis(file)
	if err != nil {
		raw, _ := os.ReadFile(file)
		e.t.Fatalf("the saved file does not load: %v\n%s", err, raw)
	}
	var nlg *assumptions.SecondaryGuarantee
	for i := range b.UniversalLife.SecondaryGuarantees {
		if g := &b.UniversalLife.SecondaryGuarantees[i]; g.Name == "nlg" {
			nlg = g
		}
	}
	if nlg == nil {
		raw, _ := os.ReadFile(file)
		e.t.Fatalf("the saved file has no guarantee nlg: it was dropped\n%s", raw)
	}
	attr := ""
	for _, u := range assumptions.AttributeUsesOf(nlg).Uses {
		attr = u.Attribute
	}
	for cell, want := range map[string]int{"92": 92, "": 0} {
		pg, err := nlg.For(assumptions.Policy{Sex: assumptions.Male, IssueAge: 45, Attrs: map[string]string{attr: cell}})
		if err != nil || pg.ToAge != want || pg.Lifetime || pg.ToPolicyYear != 0 {
			e.t.Errorf("a policy whose SG_END is %q: to age %d, err %v; want %d and no other end", cell, pg.ToAge, err, want)
		}
	}
	rb := `[data-readback-for='universal_life.secondary_guarantees_block']`
	const count = "No guarantee nlg for 2 of 16 policies, whose To age is a blank cell, matches no rule, has no table row or is 0."
	e.wait(`(document.querySelector(` + jsString(rb) + `) || {textContent: ""}).textContent.includes("No guarantee nlg")`)
	var text string
	e.js(`document.querySelector(`+jsString(rb)+`).textContent`, &text)
	if strings.Count(text, count) != 1 || !strings.Contains(text, "to age from column") || strings.Contains(text, "whole number") {
		e.t.Errorf("the read-back: %s\nwant the column named and once: %s", text, count)
	}
}

// The product's guarantee: To age from an in-force column, saved, kept.
func TestGuaranteeEndFromColumnProduct(t *testing.T) {
	e := newEnv(t)
	sgEndColumn(t, e.td)
	e.open("/product/ulsg/features/secondary_guarantees")
	e.sgEndPick()
	e.sgEndChecks(filepath.Join(e.td, "liability_assumptions_ulsg.yaml"))
	e.screenshot("guarantee_end_column_product")
	e.noErrors("guarantee end from a column, product")
}

// A named sensitivity's guarantee: the same pick on its page, saved in its
// file, kept. (A sensitivity reads a column the product's In-force page
// has read: the layout declares it.)
func TestGuaranteeEndFromColumnSensitivity(t *testing.T) {
	e := newEnv(t)
	sgEndColumn(t, e.td)
	lp := filepath.Join(e.td, "inforce", "actuarigo_ulsg.yaml")
	raw, _ := os.ReadFile(lp)
	os.WriteFile(lp, append(raw, []byte("\nattributes:\n  sg_end: {column: SG_END, kind: number}\n")...), 0o644)
	file := filepath.Join(e.td, "sens", "ulsg_ends.yaml")
	os.MkdirAll(filepath.Dir(file), 0o755)
	os.WriteFile(file, []byte("format_version: 2\n\nextends: ../liability_assumptions_ulsg.yaml\n"), 0o644)
	e.openSens("ulsg_ends", "ulsg", file, "features/secondary_guarantees")
	e.sgEndPick()
	e.sgEndChecks(file)
	e.screenshot("guarantee_end_column_sensitivity")
	e.noErrors("guarantee end from a column, sensitivity")
}

// A To age of 92.5 typed is never cut to 92: Save and check says the field
// and the source in the page's words (decision 4). It is a value the field
// cannot take, so the save is refused: the file is kept byte for byte and
// the page keeps the 92.5 typed (ACT-258).
func TestGuaranteeEndTypedNotWhole(t *testing.T) {
	e := newEnv(t)
	path := filepath.Join(e.td, "liability_assumptions_ulsg.yaml")
	before, _ := os.ReadFile(path)
	e.open("/product/ulsg/features/secondary_guarantees")
	e.wait(`!!document.querySelector(` + jsString(sgBlock) + `)`)
	e.openGuarantee("nlg")
	e.typeIn(sgItem("nlg")+` [data-part='to_age'] input`, "92.5")
	e.save()
	const msg = "To age of secondary guarantee nlg: the value typed, 92.5, is not a whole number"
	e.wait(`document.body.innerText.includes(` + jsString(msg) + `)`)
	var text string
	e.js(`document.body.innerText`, &text)
	for _, k := range []string{"to_age", "secondary_guarantees"} {
		if strings.Contains(text, k+":") {
			t.Errorf("the page names the key %s", k)
		}
	}
	if raw, _ := os.ReadFile(path); !bytes.Equal(raw, before) || strings.Contains(string(raw), "to_age: 92\n") {
		t.Errorf("the refused save changed the file:\n%s", raw)
	}
	// The edit is still the page's to save (the guarantee's form closed
	// on the redraw): opened again, it shows the 92.5 typed.
	var unsaved bool
	e.js(`!document.getElementById("unsaved").classList.contains("hidden")`, &unsaved)
	if !unsaved {
		t.Error("the refused edit is no longer pending")
	}
	e.openGuarantee("nlg")
	var kept string
	e.js(`(document.querySelector(`+jsString(sgItem("nlg")+` [data-part='to_age'] input`)+`) || {}).value || ""`, &kept)
	if kept != "92.5" {
		t.Errorf("the page keeps %q, not the 92.5 typed", kept)
	}
}
