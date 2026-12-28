//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestExpenseItemInheritance(t *testing.T) {
	e := newItemSrcEnv(t)
	p := isPage{"expense item", "endowment", "expenses/0", ".kcostitem", "liability_assumptions_endowment.yaml"}
	const child = "sens/is_endowment.yaml"
	before := e.readFile(p.file)
	sel := `.kcostitem [data-row="rate"]`
	e.isOpen(p, true)
	e.srcValueFirst(sel, "250")
	if msg := e.isSave(); msg != "" {
		t.Fatal(msg)
	}
	if e.readFile(p.file) != before {
		t.Fatal("sensitivity changed the product")
	}
	if strings.Contains(e.readFile(child), "Maintenance share of premium") {
		t.Error("copied untouched maintenance item")
	}
	after := strings.Replace(before, "rate: 0.025\n", "rate: 0.04\n", 1)
	if after == before {
		t.Fatal("missing maintenance fixture")
	}
	if err := os.WriteFile(filepath.Join(e.td, p.file), []byte(after), 0644); err != nil {
		t.Fatal(err)
	}
	// Reopen the document after the external edit. Moving between item
	// subpages alone keeps the current form in memory.
	e.reload()
	p.route = "expenses/4"
	e.isOpen(p, true)
	if src, value := e.srcShown(sel); src != "Base" {
		t.Errorf("maintenance shows %q %q, want Base", src, value)
	}
	e.wait(`document.querySelector("[data-readback=expense]")?.textContent.includes("4% of each premium")`)
	p.route = "expenses/0"
	e.isOpen(p, true)
	if src, value := e.srcShown(sel); src != "Value" || value != "250" {
		t.Fatalf("edited rate shows %q %q", src, value)
	}
	e.srcPick(sel, "base")
	e.dialogNext("Back to the base?")
	e.wait(`!document.querySelector("dialog[open]")`)
	if msg := e.isSave(); msg != "" {
		t.Fatal(msg)
	}
	if strings.Contains(e.readFile(child), "items:") || e.readFile(p.file) != after {
		t.Fatalf("reset left overrides or changed product: %s", e.readFile(child))
	}
	e.noErrors("expense inheritance")
}

// A stale replacement must stop a run without locking the user out of the
// sensitivity. Exercise the text editor for both retargeting and removal.
func TestExpenseTargetRepair(t *testing.T) {
	e := newItemSrcEnv(t)
	const child = "sens/is_endowment.yaml"
	const base = "liability_assumptions_endowment.yaml"
	original := e.readFile(base)
	header := e.readFile(child)
	const selected = "Acquisition per policy"
	const renamed = "New acquisition"
	override := header + `expenses:
  items:
    replace_by_name:
      - name: Acquisition per policy
        counts_as: acquisition
        charged_on: per_policy
        rate: 250
        inflation: 0.02
`
	write := func(file, body string) {
		if err := os.WriteFile(filepath.Join(e.td, file), []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}
	write(child, override)
	product := strings.Replace(original, selected, renamed, 1)
	write(base, product)
	e.open(sensRoute(itemSrcSens, "endowment", "expenses/0"))
	repair := func(before, after string) {
		t.Helper()
		e.wait(`!!document.querySelector("[data-repair-text]")`)
		// Said in words: no file, line or key.
		var alert string
		e.js(`document.querySelector("[role=alert]")?.textContent || ""`, &alert)
		if !strings.Contains(alert, "expense") || strings.Contains(alert, ".yaml") || strings.Contains(alert, "replace") || strings.Contains(alert, "items") {
			t.Errorf("repair note %q", alert)
		}
		if e.readFile(child) != before {
			t.Fatal("opening a broken sensitivity changed it")
		}
		e.clickSel("[data-repair-text]")
		e.wait(`!!document.querySelector('dialog textarea')`)
		var text string
		e.js(`document.querySelector("dialog textarea").value`, &text)
		if text != before {
			t.Fatalf("unexpected repair text: %s", text)
		}
		e.js(`document.querySelector("dialog textarea").value = `+strconv.Quote(after), nil)
		e.click("dialog .dfoot", "Save text")
		e.wait(`!!document.querySelector('.kcostitem [data-row="rate"] [data-varied]')`)
		if e.readFile(child) != after || e.readFile(base) != product {
			t.Fatal("repair changed the wrong file")
		}
	}
	fixed := strings.Replace(override, selected, renamed, 1)
	var heading string
	e.wait(`!!document.querySelector("[data-repair-item]")`)
	e.js(`document.querySelector("[data-repair-item] h2").textContent`, &heading)
	if heading != "Check the expense \u201c"+selected+"\u201d" {
		t.Errorf("heading %q", heading)
	}
	repair(override, fixed)
	const sel = `.kcostitem [data-row="rate"]`
	if src, value := e.srcShown(sel); src != "Value" || value != "250" {
		t.Fatalf("repair lost the rate: %q %q", src, value)
	}
	start := strings.Index(product, "    - name: "+renamed)
	next := strings.Index(product, "    - name: Acquisition per 1,000")
	if start < 0 || next <= start {
		t.Fatal("missing expense fixture")
	}
	product = product[:start] + product[next:]
	write(base, product)
	e.reload()
	repair(fixed, header)
	if src, _ := e.srcShown(sel); src != "Base" {
		t.Fatalf("removed target still overridden: %s", src)
	}
	e.noErrors("expense repair")
}

// A rider renamed in the product's file outside the app: the card names the
// rider, and the change is given the renamed one, or dropped, on the page.
func TestLostItemRepairedOnPage(t *testing.T) {
	e := newItemSrcEnv(t)
	const child, base = "sens/is_rterm.yaml", "riders_term.yaml"
	header := e.readFile(child)
	product := e.readFile(base)
	change := header + "riders:\n  change_by_name:\n    - name: ADB\n      to_age: 50\n"
	write := func(file, body string) {
		if err := os.WriteFile(filepath.Join(e.td, file), []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}
	write(child, change)
	write(base, strings.Replace(product, "name: ADB\n", "name: ADB2\n", 1))
	e.open(sensRoute(itemSrcSens, "rterm", "riders"))
	card := func() {
		t.Helper()
		e.wait(`!!document.querySelector("[data-repair-pick]") && !!document.querySelector("[data-repair-drop]")`)
		var text string
		e.js(`document.querySelector("[data-repair-item]").textContent`, &text)
		if !strings.Contains(text, "Check the rider \u201cADB\u201d") || strings.Contains(text, "expense") || strings.Contains(text, ".yaml") {
			t.Errorf("card %q", text)
		}
	}
	card()
	e.js(`(() => { const x = document.querySelector("[data-repair-pick]"); x.value = "ADB2"; x.dispatchEvent(new Event("change", { bubbles: true })); })()`, nil)
	e.wait(`!document.querySelector("[data-repair-item]") && document.querySelector("main").textContent.includes("ADB2")`)
	if got, want := e.readFile(child), strings.Replace(change, "name: ADB\n", "name: ADB2\n", 1); got != want {
		t.Fatalf("after the pick:\n%s", got)
	}
	write(child, change)
	e.reload()
	card()
	e.clickSel("[data-repair-drop]")
	e.wait(`!document.querySelector("[data-repair-item]") && document.querySelector("main").textContent.includes("ADB2")`)
	if got := e.readFile(child); strings.Contains(got, "riders:") {
		t.Fatalf("not dropped:\n%s", got)
	}
	e.noErrors("lost item repair")
}

// Start the edit before the product changes. Keep using the same open
// document for both saves and check its new Base without a reload.
func TestExpenseDraftAcrossProductEdits(t *testing.T) {
	e := newItemSrcEnv(t)
	p := isPage{"expense item", "endowment", "expenses/0", ".kcostitem", "liability_assumptions_endowment.yaml"}
	const child = "sens/is_endowment.yaml"
	const rate = `.kcostitem [data-row="rate"]`
	e.isOpen(p, true)
	original := e.readFile(p.file)
	save := func(product string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(e.td, p.file), []byte(product), 0644); err != nil {
			t.Fatal(err)
		}
		if msg := e.isSave(); msg != "" {
			t.Fatal(msg)
		}
		if e.readFile(p.file) != product {
			t.Fatal("changed product")
		}
	}
	e.srcValueFirst(rate, "250")
	first := strings.Replace(original, "rate: 0.025\n", "rate: 0.04\n", 1)
	save(first)
	if got := e.readFile(child); !strings.Contains(got, "rate: 250") || strings.Contains(got, "Maintenance") {
		t.Fatal(got)
	}
	for _, amount := range []string{"180", "195"} {
		e.srcPick(rate, "base")
		e.dialogNext("Back to the base?")
		e.wait(`!document.querySelector("dialog[open]")`)
		save(strings.Replace(first, "rate: 150.00", "rate: "+amount, 1))
		if got := e.readFile(child); strings.Contains(got, "items:") {
			t.Fatal(got)
		}
		e.wait(`document.querySelector("[data-readback=expense]")?.textContent.includes("` + amount + `")`)
		if amount == "180" {
			e.srcValueFirst(rate, "270")
			if msg := e.isSave(); msg != "" {
				t.Fatal(msg)
			}
		}
	}
	e.noErrors("expense draft")
}

// An expense the sensitivity changes is its own while it matches the
// product (Value, not Base); Base releases it and the product's later
// value flows through.
func TestExpenseHeldMatchRelease(t *testing.T) {
	e := newItemSrcEnv(t)
	p := isPage{"expense item", "endowment", "expenses/0", ".kcostitem", "liability_assumptions_endowment.yaml"}
	const child = "sens/is_endowment.yaml"
	const sel = `.kcostitem [data-row="rate"]`
	original := e.readFile(p.file)
	e.isOpen(p, true)
	e.srcValueFirst(sel, "250")
	if msg := e.isSave(); msg != "" {
		t.Fatal(msg)
	}
	matching := strings.Replace(original, "rate: 150.00", "rate: 250", 1)
	if matching == original {
		t.Fatal("missing acquisition fixture")
	}
	writeTo(t, filepath.Join(e.td, p.file), matching)
	e.isOpen(p, true)
	if src, value := e.srcShown(sel); src != "Value" || value != "250" {
		t.Fatalf("held expense shows %q %q, want Value 250", src, value)
	}
	e.srcPick(sel, "base")
	if e.has("dialog[open]") {
		e.dialogNext("Back to the base?")
		e.wait(`!document.querySelector("dialog[open]")`)
	}
	if msg := e.isSave(); msg != "" {
		t.Fatal(msg)
	}
	if got := e.readFile(child); strings.Contains(got, "items:") {
		t.Fatalf("Base kept the expense: %s", got)
	}
	if e.readFile(p.file) != matching {
		t.Fatal("changed the product")
	}
	writeTo(t, filepath.Join(e.td, p.file), strings.Replace(original, "rate: 150.00", "rate: 300", 1))
	e.isOpen(p, true)
	if src, value := e.srcShown(sel); src != "Base" || !strings.Contains(value, "300") {
		t.Fatalf("released expense shows %q %q, want Base 300", src, value)
	}
	e.noErrors("expense release")
}

// Renaming an expense on the product page carries the name into the
// sensitivity that changes it, which keeps its value and still opens.
func TestExpenseRenameOnProduct(t *testing.T) {
	e := newItemSrcEnv(t)
	p := isPage{"expense item", "endowment", "expenses/0", ".kcostitem", "liability_assumptions_endowment.yaml"}
	const child = "sens/is_endowment.yaml"
	const sel = `.kcostitem [data-row="rate"]`
	e.isOpen(p, true)
	e.srcValueFirst(sel, "250")
	if msg := e.isSave(); msg != "" {
		t.Fatal(msg)
	}
	e.isOpen(p, false)
	e.typeIn(`.kcostitem [data-row=name] input`, "Acquisition each policy")
	if msg := e.isSave(); msg != "" {
		t.Fatal(msg)
	}
	if toast := e.toastText(); !strings.Contains(toast, "now changes Acquisition each policy") {
		t.Errorf("toast %q", toast)
	}
	got := e.readFile(child)
	if !strings.Contains(got, "Acquisition each policy") || strings.Contains(got, "Acquisition per policy") {
		t.Fatalf("rename not carried: %s", got)
	}
	e.isOpen(p, true)
	if src, value := e.srcShown(sel); src != "Value" || value != "250" {
		t.Fatalf("renamed expense shows %q %q", src, value)
	}
	e.noErrors("expense rename")
}
