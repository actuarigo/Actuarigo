//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// SPEC_E2a: a product's own in-force file format, the per-policy hints and
// the guaranteed minimum matched by its header.

// ulRatesFile writes a UL in-force file whose current rate is CUR_RATE and
// whose guaranteed minimum is GUAR_RATE (blank on one row), with a NOTES
// column nothing reads; its path.
func ulRatesFile(t *testing.T, td string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(td, "modelpoints_ul.csv"))
	if err != nil {
		t.Fatal(err)
	}
	var rows []string
	for i, l := range strings.Split(strings.TrimRight(string(raw), "\n"), "\n") {
		switch {
		case i == 0:
			rows = append(rows, strings.Replace(l, "credited_rate", "CUR_RATE", 1)+",GUAR_RATE,NOTES")
		case i == 1:
			rows = append(rows, l+",,a")
		default:
			rows = append(rows, l+",0.02,b")
		}
	}
	p := filepath.Join(td, "ul_rates.csv")
	if err := os.WriteFile(p, []byte(strings.Join(rows, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// A new UL product reads no other product's format: its crediting page's
// guaranteed minimum and current rate offer no in-force column until a
// file is chosen (their source menus say so). Choosing a file with
// CUR_RATE and GUAR_RATE columns shows the green note naming both, once,
// and the block reads both from the file; the floor as typed is the blank
// cells' value (the rate under it), saved.
func TestNewProductOwnFormatAndFloor(t *testing.T) {
	e := newEnv(t)
	file := ulRatesFile(t, e.td)
	e.newProduct("ul", "ul2")
	proj, _ := os.ReadFile(filepath.Join(e.td, "e2e_projection.yaml"))
	if i := strings.Index(string(proj), "name: ul2"); i < 0 || strings.Contains(string(proj)[i:], "inforce_layout") {
		t.Errorf("the new line reads a format:\n%s", proj)
	}
	e.toSection("crediting")
	block := creditingField("universal_life.crediting")
	e.wait(`!!` + block + ` && !!` + block + `.querySelector('[data-part="stub"]')`)
	for _, part := range []string{"floor", "stub"} {
		e.clickSel(`[id="field-universal_life.crediting"] [data-part="` + part + `"] .num .src`)
		e.wait(`!!document.querySelector(".kmenu")`)
		var items []string
		e.js(`[...document.querySelectorAll(".kmenu button")].filter(b => b.dataset.value?.startsWith("inforce:") || b.disabled).map(b => b.textContent)`, &items)
		if !slices.Equal(items, []string{"In-force columnNo in-force file yet"}) {
			t.Errorf("%s's in-force columns before a file: %v", part, items)
		}
		e.js(`(document.querySelectorAll(".kmenu").forEach(m => m.remove()), true)`, nil)
	}
	e.typeAt(block+`.querySelector('[data-part="guarantee_months"]')`, "input", "12")
	e.typeAt(block+`.querySelector('[data-part="floor"]')`, "input", "0.01")
	e.typeAt(block+`.querySelector('[data-part="stub"]')`, "input", "0.04")
	e.typeAt(block+`.querySelector('[data-rate-of="renewal"]')`, "input", "0.03")
	e.js(block+`.scrollIntoView({block: "start"}), true`, nil)
	e.screenshot("e2a_new_product_no_file")
	e.toSection("policies/inforce")
	e.js(`document.getElementById("inforce-file").scrollIntoView({block: "center"}), true`, nil)
	e.screenshot("e2a_new_product_no_file_card")

	e.js(`document.getElementById("inforce-file").click()`, nil)
	e.pickPath(file)
	e.wait(`/[?&]attached=1/.test(location.hash) && !!document.getElementById("attached-note")`)
	var note string
	e.js(`document.getElementById("attached-note").textContent`, &note)
	e.toSection("crediting")
	e.wait(`!!` + block + ` && !!` + block + `.querySelector('[data-part="stub"] .num.linked')`)
	if !strings.HasPrefix(note, "Matched ") || !strings.Contains(note, "including the current rate (CUR_RATE) and the guaranteed minimum (GUAR_RATE).") || !strings.Contains(note, "used yet.") {
		t.Errorf("the note: %q", note)
	}
	var floor, blank, stub string
	e.js(block+`.querySelector('[data-part="floor"] .num.linked .txt').textContent`, &floor)
	e.js(block+`.querySelector('[data-floor-blank] input').value`, &blank)
	e.js(block+`.querySelector('[data-part="stub"] .num.linked .txt').textContent`, &stub)
	// The floor shows its column's header (UI01_6c), read through the
	// attribute guaranteed_min_rate.
	if floor != "GUAR_RATE" || blank != "0.01" || stub != "CUR_RATE" {
		t.Errorf("the reads: floor %q (blank %q), stub %q", floor, blank, stub)
	}
	// The block's read-back takes the floor read per policy.
	e.wait(`document.body.textContent.includes("each policy's guaranteed minimum from the in-force file (1% where none is given)")`)
	var bad bool
	e.js(`document.body.textContent.includes("floor takes a number")`, &bad)
	if bad {
		t.Error("the read-back refuses the floor read per policy")
	}
	var left int
	e.js(`document.querySelectorAll("[data-per-policy-hint]").length`, &left)
	if left != 0 {
		t.Errorf("%d hints with a file", left)
	}
	saved, _ := os.ReadFile(filepath.Join(e.td, "liability_assumptions_ul2.yaml"))
	if !strings.Contains(string(saved), "from_inforce: guaranteed_min_rate") || !strings.Contains(string(saved), "0.01") {
		t.Errorf("the floor as saved:\n%s", saved)
	}
	e.screenshot("e2a_new_product_attached")
	// The note goes on the next visit.
	e.open("/product/ul2/policies/inforce")
	e.wait(`!!document.querySelector("#identity-grid [data-first=issue_age]")`)
	var again bool
	e.js(`!!document.getElementById("attached-note")`, &again)
	if again {
		t.Error("the note shows again on the next visit")
	}
	e.noErrors("new product, own format, floor by header")
}

// A duplicated product reads its own copy of the format: declaring a
// column on it asks nothing, and the source's format is unchanged.
func TestDuplicateOwnFormat(t *testing.T) {
	e := newEnv(t)
	withColumns(t, e.td)
	src := filepath.Join(e.td, "inforce", "actuarigo_fia.yaml")
	before, _ := os.ReadFile(src)
	e.open("/liabilities/products")
	e.wait(`!!document.querySelector("[data-line='fia'] .acts")`)
	e.js(`[...document.querySelectorAll("[data-line='fia'] .acts button")].find(b => b.textContent === "Duplicate").click()`, nil)
	e.wait(`!!document.querySelector('dialog input[aria-label="Name"]')`)
	e.js(`document.querySelector("dialog .dfoot .primary").click(), true`, nil)
	e.wait(`!!document.querySelector("[data-line='fia_2']")`)
	const sel = `#field-mortality\\.scalar`
	e.open("/product/fia_2/mortality")
	e.toRulesEditor(sel)
	e.wait(`!!document.querySelector('` + sel + ` .vary-by')`)
	e.js(`(document.querySelector('`+sel+` .vary-by button.varyby').click(), document.querySelector('`+sel+` .othercols input[data-col="Region"]').click(), true)`, nil)
	e.wait(`!!document.querySelector("dialog #shared-format") || !!document.querySelector('` + sel + ` .vary-by .chip[data-dim="region"]')`)
	var asked bool
	e.js(`!!document.querySelector("dialog #shared-format")`, &asked)
	if asked {
		t.Fatal(`"Change the file format?" was asked on a duplicated product`)
	}
	if after, _ := os.ReadFile(src); string(after) != string(before) {
		t.Error("the source's format changed")
	}
	copied, err := os.ReadFile(filepath.Join(e.td, "inforce", "fia_2_format.yaml"))
	if err != nil || !strings.Contains(string(copied), "region: {column: Region}") || !strings.Contains(string(copied), "fia_2 in-force file") {
		t.Errorf("the copy (%v):\n%s", err, copied)
	}
	e.noErrors("duplicate product, own format")
}
