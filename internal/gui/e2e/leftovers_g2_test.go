//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// g2Child is an FIA line whose file, in the older format (version 1), is
// based on the FDA fixture's (as the starter's indexed annuity is on its
// deferred annuity: the base sets no indexed annuity block), with the FIA
// fixture's block, its annuitization rate set to none (annuitization_rate:
// ~, as a Default saved over a base that does not set it writes it).
const g2Child = "  - {name: fia_g2, product: fia, inforce: modelpoints_fia.csv, inforce_layout: inforce/actuarigo_fia.yaml, assumptions: fia_g2.yaml}\n"

// writeG2Child writes g2Child's file into the env's folder.
func writeG2Child(t *testing.T, e *env) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(e.td, "liability_assumptions_fia.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	at := strings.Index(string(raw), "\nfixed_indexed_annuity:\n")
	block := string(raw[at+1:])
	if at < 0 || !strings.Contains(block, "    annuitization_rate: 0.005\n") {
		t.Fatal("the FIA fixture's block is not as this test expects")
	}
	block = strings.Replace(block, "    annuitization_rate: 0.005\n", "    annuitization_rate: ~\n", 1)
	text := "format_version: 1\nextends: liability_assumptions_fda.yaml\nbasis_name: fia_g2\n" + block
	if err := os.WriteFile(filepath.Join(e.td, "fia_g2.yaml"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// g2Rate is the FIA's annuitization rate; g2FDARate the FDA's.
const (
	g2Rate    = "fixed_indexed_annuity.contract.annuitization_rate"
	g2FDARate = "account_value.contract.annuitization_rate"
)

// On a product's file based on another: an own key set to none reopens on
// Default (not Value with an empty box), and the page shows one note, the
// Based on box saying the older format too.
func TestLeftoversG2BasedOnFile(t *testing.T) {
	e := newEnvWith(t, e2eProjection+g2Child)
	writeG2Child(t, e)
	e.open("/product/fia_g2/annuitization")
	sel := `[id="field-` + g2Rate + `"]`
	e.wait(`!!document.querySelector('` + sel + ` .src')`)
	var src string
	e.js(`document.querySelector('`+sel+` .src').textContent`, &src)
	if !strings.HasPrefix(src, "Default") {
		t.Errorf("an own annuitization_rate: ~ reopens on %q, want Default", src)
	}
	var notes []string
	e.js(`(() => { const shown = (n) => !!(n.offsetWidth || n.offsetHeight || n.getClientRects().length);
		return [...document.querySelectorAll("#main .note, #main .banner, #banners > *")].filter(shown).filter((n) => !n.parentElement.closest(".note, .banner") && n.id !== "extended-by").map((n) => (n.id || n.className) + ": " + n.textContent); })()`, &notes)
	if len(notes) != 1 || !strings.HasPrefix(notes[0], "based-on: ") || !strings.Contains(notes[0], "older format (version 1)") {
		t.Errorf("the page's notes: %q, want the Based on box alone, saying the older format", notes)
	}
	e.noErrors("based-on file")
}

// A value outside its range (an annuitization rate of 5): the read-back
// does not say it as a rate that runs; Save keeps the draft, writes
// nothing, and says the range at the field quietly: no red banner.
func TestLeftoversG2RefusedValueQuiet(t *testing.T) {
	e := newEnv(t)
	p := filepath.Join(e.td, "liability_assumptions_fda.yaml")
	before, _ := os.ReadFile(p)
	e.open("/product/fda/annuitization")
	sel := `[id="field-` + g2FDARate + `"]`
	e.wait(`!!document.querySelector('` + sel + ` input')`)
	e.js(`(() => { const i = document.querySelector('`+sel+` input'); i.focus(); i.value = "5"; i.dispatchEvent(new Event("input", { bubbles: true })); i.dispatchEvent(new Event("change", { bubbles: true })); i.blur(); return true; })()`, nil)
	e.js(`new Promise((r) => setTimeout(() => r(true), 800))`, nil)
	var rb string
	e.js(`[...document.querySelectorAll('[data-readback-for]')].map((x) => x.textContent).join(" ")`, &rb)
	if strings.Contains(rb, "500%") {
		t.Errorf("the read-back says the rate of 5 as one that runs: %q", rb)
	}
	e.save()
	e.wait(`!!document.querySelector('` + sel + ` [data-refused]')`)
	var got struct {
		Note, Value string
		Bad         int
		Red         bool
	}
	e.js(`(() => { const n = document.querySelector('`+sel+` [data-refused]'); return { Note: n.textContent, Value: document.querySelector('`+sel+` input').value,
		Bad: document.querySelectorAll(".banner.bad").length, Red: getComputedStyle(n).color === getComputedStyle(document.documentElement).getPropertyValue("--err").trim() }; })()`, &got)
	if !strings.Contains(got.Note, "Allowed: 0 to 1") || !strings.Contains(got.Note, "5 is not saved") || got.Bad != 0 || got.Value != "5" {
		t.Errorf("the refusal: %+v, want a quiet note at the field with the range, the draft kept, no red banner", got)
	}
	if after, _ := os.ReadFile(p); string(after) != string(before) {
		t.Errorf("the refused value was written:\n%s", after)
	}
}

// In-force files: a line's Rows used link opens the product's Load filter.
func TestLeftoversG2RowsUsedLink(t *testing.T) {
	e := newEnv(t)
	e.open("/liabilities/inforce")
	e.wait(`!!document.querySelector('[data-rows-used="fda"]')`)
	e.clickSel(`[data-rows-used="fda"]`)
	e.wait(`location.hash === "#/product/fda/policies/filter" && !!document.querySelector("#rows-used")`)
	e.noErrors("rows used link")
}

// Also set in the file names each key by its label and its value in
// words, never the key (Loans: Loan type, Loan basis).
func TestLeftoversG2AlsoSetWords(t *testing.T) {
	e := newEnv(t)
	p := filepath.Join(e.td, "liability_assumptions.yaml")
	raw, _ := os.ReadFile(p)
	if strings.Contains(string(raw), "\npolicy_loans:") {
		t.Fatal("the preneed fixture already has loans")
	}
	if err := os.WriteFile(p, append(raw, []byte("\npolicy_loans:\n  type: standard\n  loan_basis: cash_value\n  charged_rate: 0.06\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
	e.open("/product/preneed/loans")
	e.wait(`!!document.querySelector("[data-also]")`)
	var also string
	e.js(`document.querySelector("[data-also]").textContent`, &also)
	if !strings.Contains(also, "Loan type standard") || !strings.Contains(also, "Loan basis cash value") || strings.Contains(also, "policy_loans") || strings.Contains(also, "cash_value") {
		t.Errorf("Also set in the file: %q", also)
	}
}

// g2Preneed is a preneed line based on the preneed fixture's file (whose
// lapse rates are blank), on a format that maps no premium column.
const g2Preneed = "  - {name: preneed_g2, product: preneed, inforce: modelpoints.csv, inforce_layout: inforce/g2_nopremium.yaml, assumptions: preneed_g2.yaml}\n"

// g2PreneedEnv is the env with g2Preneed, its file and its format.
func g2PreneedEnv(t *testing.T) *env {
	t.Helper()
	e := newEnvWith(t, e2eProjection+g2Preneed)
	if err := os.WriteFile(filepath.Join(e.td, "preneed_g2.yaml"), []byte("format_version: 2\nextends: liability_assumptions.yaml\nbasis_name: preneed_g2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(e.td, "inforce", "actuarigo_standard.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	all := strings.Split(string(raw), "\n")
	var kept []string
	for _, l := range all {
		if !strings.HasPrefix(strings.TrimSpace(l), "modal_premium:") {
			kept = append(kept, l)
		}
	}
	if len(kept) == len(all) {
		t.Fatal("the standard format maps no modal_premium to leave out")
	}
	if err := os.WriteFile(filepath.Join(e.td, "inforce", "g2_nopremium.yaml"), []byte(strings.Join(kept, "\n")), 0o644); err != nil {
		t.Fatal(err)
	}
	return e
}

// g2Notes are the page's notes, as the UI02 rule counts them.
const g2Notes = `(() => { const shown = (n) => !!(n.offsetWidth || n.offsetHeight || n.getClientRects().length);
	return [...document.querySelectorAll("#main .note, #main .banner, #banners > *")].filter(shown).filter((n) => !n.parentElement.closest(".note, .banner") && n.id !== "extended-by").map((n) => (n.id || n.className) + ": " + n.textContent); })()`

// g2Readback waits for the Premiums read-back and returns it.
func (e *env) g2Readback() string {
	e.t.Helper()
	const rb = `document.querySelector('[data-readback-for="premium.type"]')`
	e.wait(`!!` + rb + ` && !` + rb + `.classList.contains("pending")`)
	var s string
	e.js(rb+`.textContent`, &s)
	return s
}

// A product based on another with its lapse rates blank: the no-lapses
// sentence is said in the Based on box, the page's one note, on its first
// section only. Premiums: with no premium column mapped, the read-back
// says no column gives the premium (0), not a premium from the file; a
// line that maps one still says the file's.
func TestLeftoversG2BasedOnZeroAndPremium(t *testing.T) {
	e := g2PreneedEnv(t)
	e.open("/product/preneed_g2/policies")
	e.wait(`/projects no/.test((document.querySelector("#based-on [data-zero-note]") || {}).textContent || "")`)
	var notes []string
	e.js(g2Notes, &notes)
	if len(notes) != 1 || !strings.HasPrefix(notes[0], "based-on: ") || !strings.Contains(notes[0], "no lapses") {
		t.Errorf("the first section's notes: %q, want the Based on box alone, saying no lapses", notes)
	}
	e.open("/product/preneed_g2/premiums")
	if rb := e.g2Readback(); !strings.Contains(rb, "No in-force column gives each policy's premium yet, so each policy's premium is 0") || strings.Contains(rb, "from the in-force file") {
		t.Errorf("Premiums read-back with no premium column: %q", rb)
	}
	var zero string
	e.js(`(document.querySelector("#based-on [data-zero-note]") || {}).textContent || ""`, &zero)
	if strings.TrimSpace(zero) != "" {
		t.Errorf("the no-lapses sentence on a section but the first: %q", zero)
	}
	e.open("/product/preneed/premiums")
	if rb := e.g2Readback(); !strings.Contains(rb, "Each policy pays its own premium from the in-force file") {
		t.Errorf("Premiums read-back with a premium column: %q", rb)
	}
	e.noErrors("based-on zero note and premium column")
}

// The in-force column picker's facts: a range keeps the file's precision
// (0.01 – 0.048, not 0.01 – 0.05), a year has no thousands separator
// (2015 – 2025), an amount keeps them (51,200 – 208,400).
func TestLeftoversG2PickerRanges(t *testing.T) {
	e := newEnvWith(t, e2eProjection+"  - {name: fda_pick, product: fda, inforce: modelpoints_g2.csv, inforce_layout: inforce/actuarigo_fda.yaml, assumptions: liability_assumptions_fda.yaml}\n")
	raw, err := os.ReadFile(filepath.Join(e.td, "modelpoints_fda.csv"))
	if err != nil {
		t.Fatal(err)
	}
	rows := strings.Split(strings.TrimSpace(string(raw)), "\n")
	extra := []string{"g2_rate,g2_year", "0.0100,2015", "0.0480,2025", "0.0200,2021", "0.0380,2018", "0.0250,2020"}
	if len(rows) > len(extra) {
		t.Fatalf("the FDA fixture has %d rows", len(rows))
	}
	for i := range rows {
		rows[i] += "," + extra[i]
	}
	if err := os.WriteFile(filepath.Join(e.td, "modelpoints_g2.csv"), []byte(strings.Join(rows, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	e.open("/product/fda_pick/policies/inforce")
	e.wait(`!!document.getElementById("map-another")`)
	e.js(`(() => { const s = document.getElementById("map-another"); s.value = [...s.options].find((o) => o.value).value; s.dispatchEvent(new Event("change")); return true; })()`, nil)
	e.wait(`!!document.querySelector("dialog.srcpicker #picker-column")`)
	e.clickSel(`dialog.srcpicker input[data-how="column"]`)
	e.wait(`!document.querySelector("#picker-column").disabled`)
	for _, c := range [][2]string{{"g2_rate", " · 0.01 – 0.048 · "}, {"g2_year", " · 2015 – 2025 · "}, {"account_value", " · 51,200 – 208,400 · "}} {
		e.js(`(() => { const s = document.querySelector("#picker-column"); s.value = `+jsString(c[0])+`; s.dispatchEvent(new Event("change")); return true; })()`, nil)
		e.wait(`(document.getElementById("picker-facts") || {}).textContent?.includes(` + jsString(c[1]) + `)`)
	}
	e.noErrors("picker ranges")
}

// Value picked with its box empty belongs to the page's form: after Value
// is picked on one product's page (its own annuitization_rate: ~, on
// Default), another product's file with the same key set to none still
// opens on Default (the app not reloaded).
func TestLeftoversG2ValuePickedPerPage(t *testing.T) {
	e := newEnvWith(t, e2eProjection+g2Child+strings.ReplaceAll(g2Child, "fia_g2", "fia_g2b"))
	writeG2Child(t, e)
	raw, _ := os.ReadFile(filepath.Join(e.td, "fia_g2.yaml"))
	if err := os.WriteFile(filepath.Join(e.td, "fia_g2b.yaml"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	sel := `[id="field-` + g2Rate + `"]`
	src := func() string {
		var s string
		e.js(`(document.querySelector('`+sel+` .src') || {}).textContent || ""`, &s)
		return s
	}
	e.open("/product/fia_g2b/annuitization")
	e.wait(`!!document.querySelector('` + sel + ` .src')`)
	if s := src(); !strings.HasPrefix(s, "Default") {
		t.Fatalf("fia_g2b opens on %q, want Default", s)
	}
	e.pickSource(sel, "value")
	e.wait(`(document.querySelector('` + sel + ` .src') || {}).textContent.startsWith("Value")`)
	// To the other product in the app, its unsaved question discarded.
	e.js(`(async () => { location.hash = "#/product/fia_g2/annuitization";
		for (let i = 0; i < 30; i++) { const d = [...document.querySelectorAll("dialog .dfoot button")].find((b) => b.textContent === "Discard"); if (d) { d.click(); break; } await new Promise((r) => setTimeout(r, 100)); }
		return true; })()`, nil)
	e.wait(`location.hash.startsWith("#/product/fia_g2/annuitization") && !!document.querySelector("#based-on") && !!document.querySelector('` + sel + ` .src')`)
	if s := src(); !strings.HasPrefix(s, "Default") {
		t.Errorf("fia_g2's own annuitization_rate: ~ opens on %q after Value was picked on fia_g2b", s)
	}
}
