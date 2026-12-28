//go:build e2e

package e2e

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assets"
)

func readSaveOverFile(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func writeSaveOverFile(t *testing.T, path string, b []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestSaveOverDuplicateAssetFormat(t *testing.T) {
	e := newEnv(t)
	dir := filepath.Join(e.td, "formats", "assets")
	src, dst := filepath.Join(dir, "vendor_bonds.yaml"), filepath.Join(dir, "starter_bonds.yaml")
	before := readSaveOverFile(t, filepath.Join(e.td, "earned_portfolio", "formats", "assets", "starter_bonds.yaml"))
	vendor := bytes.Replace(before, []byte("par: {column: par}"), []byte("par: {column: CURRENT_FACE}"), 1)
	writeSaveOverFile(t, src, vendor)
	writeSaveOverFile(t, dst, before)
	e.open("/assets/formats")
	pick := "[data-duplicate='" + src + "']"
	e.wait(`!!document.querySelector(` + jsString(pick) + `)`)
	e.clickSel(pick)
	e.setIn("dialog", "[aria-label='Name']", "Starter bonds")
	e.click("dialog .dfoot", "Duplicate")
	e.wait(`document.querySelector("#banners").textContent.includes("Not added") || [...document.querySelectorAll(".toast")].some((x) => x.textContent.includes("Added starter_bonds.yaml"))`)
	var msg string
	e.js(`document.querySelector("#banners").textContent`, &msg)
	if !strings.Contains(msg, "already in use") || !bytes.Equal(readSaveOverFile(t, dst), before) {
		t.Errorf("duplicate replaced the occupied format or did not explain the refusal: %q", msg)
	}
	e.noErrors("duplicate a file format")
}

func TestSaveOverDuplicateAssetFormatPunctuation(t *testing.T) {
	e := newEnv(t)
	dir := filepath.Join(e.td, "formats", "assets")
	src := filepath.Join(dir, "vendor_bonds.yaml")
	before := readSaveOverFile(t, filepath.Join(e.td, "earned_portfolio", "formats", "assets", "starter_bonds.yaml"))
	writeSaveOverFile(t, src, before)
	e.open("/assets/formats")
	pick := "[data-duplicate='" + src + "']"
	e.wait(`!!document.querySelector(` + jsString(pick) + `)`)
	e.clickSel(pick)
	const name = `Rates $& # "Quote": [A] \`
	e.setIn("dialog", "[aria-label='Name']", name)
	e.click("dialog .dfoot", "Duplicate")
	e.wait(`document.querySelector("#banners").textContent.includes("Not added") || [...document.querySelectorAll(".toast")].some((x) => x.textContent.includes("Added rates_quote_a.yaml"))`)
	dst := filepath.Join(dir, "rates_quote_a.yaml")
	l, err := assets.LoadLayout(dst)
	if err != nil {
		t.Fatalf("punctuation made the copied format invalid: %v", err)
	}
	if l.Name != name || !bytes.Equal(readSaveOverFile(t, src), before) {
		t.Errorf("copy has name %q, want %q, source must be unchanged", l.Name, name)
	}
	e.noErrors("duplicate a file format with punctuation")
}

func TestSaveOverAssumptionsCopy(t *testing.T) {
	e := newEnv(t)
	src := filepath.Join(e.td, "liability_assumptions_ul.yaml")
	target := "liability_assumptions_fda.yaml"
	dst := filepath.Join(e.td, target)
	srcBefore, dstBefore := readSaveOverFile(t, src), readSaveOverFile(t, dst)
	e.open("/doc/liability/" + enc(src) + "?product=ul")
	e.clickSel("#advSwitch input")
	e.wait(`[...document.querySelectorAll("button")].some((b) => b.textContent === "Save as…")`)
	e.setIn("#field-discount_rate", "input", "0.071")
	e.js(`[...document.querySelectorAll("button")].find((b) => b.textContent === "Save as…").click()`, nil)
	e.wait(`!!document.querySelector("dialog .dfoot .primary") && !!document.querySelector("dialog .browser .entry")`)
	e.clickSel("dialog .dfoot .primary")
	e.askedText(target)
	e.wait(`document.querySelector("#banners").textContent.includes("Not saved as") || [...document.querySelectorAll(".toast")].some((x) => x.textContent.includes("Saved as "))`)
	var msg string
	e.js(`document.querySelector("#banners").textContent`, &msg)
	if !strings.Contains(msg, "already in use") || !bytes.Equal(readSaveOverFile(t, dst), dstBefore) {
		t.Errorf("Save as replaced the occupied assumptions file or did not explain the refusal: %q", msg)
	}
	if !bytes.Equal(readSaveOverFile(t, src), srcBefore) {
		t.Error("Save as modified the original")
	}
	var saved bool
	e.js(saveClick, &saved)
	if !saved || !strings.Contains(string(readSaveOverFile(t, src)), "0.071") {
		t.Error("ordinary Save did not edit the original file")
	}
	e.noErrors("save a copy of assumptions")
}

func TestSaveOverSalesCreate(t *testing.T) {
	for _, occupied := range []string{"sales_fda_nb.yaml", "sales_fda_nb_cells.csv"} {
		t.Run(occupied, func(t *testing.T) {
			e := newEnvWith(t, salesProjection)
			p := filepath.Join(e.td, occupied)
			before := []byte("This file belongs to another sales mix.\n")
			writeSaveOverFile(t, p, before)
			e.open("/product/fda/policies/new_sales?start=1")
			e.wait(`!!document.querySelector("#ns-sales")`)
			e.typeCell("#ns-sales", 0, 0, "1000")
			e.clickSel("[data-summary-row='Model points']")
			salesOverPasteTable(e, false)
			// The page asks and offers another name; the file is not a sales
			// plan or belongs with none, so it is not offered for use.
			model := e.filesOf("e2e_projection.yaml")
			msg := e.saveAsksKept()
			if !strings.Contains(msg, occupied) || strings.Contains(msg, "Use these files") {
				t.Errorf("the question about the occupied name: %q", msg)
			}
			e.click("dialog .dfoot", "Cancel")
			e.wait(`!document.querySelector("dialog")`)
			if !bytes.Equal(readSaveOverFile(t, p), before) || e.js1(salesClean) {
				t.Error("creating sales did not preserve the occupied name")
			}
			e.sameFiles("canceled", model)
			if got := salesFiles(e.td, "fda_nb"); len(got) != 1 || got[0] != occupied {
				t.Errorf("creating sales with an occupied name wrote files: %v", got)
			}
			e.noErrors("create a sales mix")
		})
	}
}

// saveAsksKept presses Save and gives the text of the question about files
// already there.
func (e *env) saveAsksKept() string {
	e.t.Helper()
	e.js(`(() => { document.getElementById("btnSave").click(); return true; })()`, nil)
	text, _ := e.keptDialog()
	return text
}

// js1 is a page condition now.
func (e *env) js1(cond string) (ok bool) {
	e.t.Helper()
	e.js(cond, &ok)
	return ok
}

func salesOverPasteTable(e *env, replace bool) {
	e.t.Helper()
	e.wait(`!!document.querySelector("[aria-label='Model points are']")`)
	e.setSeg("Model points are", "A table")
	if replace {
		e.wait(`!!document.querySelector("dialog[open] .dfoot .primary")`)
		e.click("dialog .dfoot", "Replace")
	}
	e.wait(`!!document.querySelector("#mix-table")`)
	e.clickSel("#paste")
	e.wait(`!!document.querySelector("dialog #paste-text")`)
	e.js(`document.querySelector("#paste-text").value = "plan_code\tSex\tissue_age\tpremium_mode\tpay_years\tmodal_premium\tShare %\nSPDA7\tM\t60\tsingle\t1\t100000\t100%\n"`, nil)
	e.click("dialog .dfoot", "Paste")
	e.wait(`document.querySelectorAll("#mix-table tr:not(.blank) input.cell[data-col='0']").length === 1`)
}

func TestSaveOverSalesConvertToTable(t *testing.T) {
	proj := salesProjection + "  - {name: sales1, product: fda, new_business: inline_sales.yaml, assumptions: liability_assumptions_fda.yaml}\n"
	e := newEnvWith(t, proj)
	plan, cells := filepath.Join(e.td, "inline_sales.yaml"), filepath.Join(e.td, "sales_sales1_cells.csv")
	before := []byte("mix: {every_policy: {plan_code: SPDA7, sex: M, issue_age: 60, premium_mode: single, pay_years: 1, modal_premium: 100000}}\n" +
		"issues:\n  - {from: 2027-01, to: 2027-12, policies_per_month: 10}\n")
	tab := []byte("These cells belong to another sales mix.\n")
	writeSaveOverFile(t, plan, before)
	writeSaveOverFile(t, cells, tab)
	e.open("/product/sales1/policies/new_sales/model_points")
	salesOverPasteTable(e, true)
	// The file holds no model points, so it is not offered for use.
	if msg := e.saveAsksKept(); !strings.Contains(msg, "sales_sales1_cells.csv") || strings.Contains(msg, "Use these files") {
		t.Errorf("the question about the occupied name: %q", msg)
	}
	e.click("dialog .dfoot", "Cancel")
	e.wait(`!document.querySelector("dialog")`)
	if !bytes.Equal(readSaveOverFile(t, cells), tab) || !bytes.Equal(readSaveOverFile(t, plan), before) || e.js1(salesClean) {
		t.Error("converting the mix did not preserve the files")
	}
	e.noErrors("convert a built mix to a table")
}

func TestSaveOverSalesSharedEdit(t *testing.T) {
	proj := salesProjection +
		"  - {name: sales1, product: fda, new_business: child1.yaml, assumptions: liability_assumptions_fda.yaml, inforce_layout: inforce/actuarigo_fda.yaml}\n" +
		"  - {name: sales2, product: fda, new_business: child2.yaml, assumptions: liability_assumptions_fda.yaml, inforce_layout: inforce/actuarigo_fda.yaml}\n"
	e := newEnvWith(t, proj)
	writeSaveOverFile(t, filepath.Join(e.td, "child1.yaml"), []byte("extends: nb_fda.yaml\n"))
	writeSaveOverFile(t, filepath.Join(e.td, "child2.yaml"), []byte("extends: nb_fda.yaml\n"))
	e.open("/product/sales1/policies/new_sales/model_points")
	e.wait(`!!document.querySelector("#mix-table tr:not(.blank) input.cell[data-col='0']")`)
	var msg string
	e.js(`[...document.querySelectorAll("#new-sales .note")].map((n) => n.textContent).join(" ")`, &msg)
	if !strings.Contains(msg, "sales2") {
		t.Errorf("no note before saving that sales2 uses this mix: %q", msg)
	}
	e.typeCell("#mix-table", 0, 0, "ChangedPlan")
	e.salesSave()
	for _, name := range []string{"sales2", "sales1"} {
		e.open("/product/" + name + "/policies/new_sales/model_points")
		e.wait(`!!document.querySelector("#mix-table tr:not(.blank) input.cell[data-col='0']")`)
		var cell string
		e.js(`document.querySelector("#mix-table tr:not(.blank) input.cell[data-col='0']").value`, &cell)
		if cell != "ChangedPlan" {
			t.Errorf("%s reads %q, want the saved edit to the shared mix", name, cell)
		}
	}
	if !strings.Contains(string(readSaveOverFile(t, filepath.Join(e.td, "nb_cells_fda.csv"))), "ChangedPlan") {
		t.Error("the original shared table did not get the edit")
	}
	e.noErrors("edit shared sales")
}

func saveOverFormatEnv(t *testing.T, ownFormat bool) (*env, string, []byte) {
	t.Helper()
	proj := salesProjection
	if ownFormat {
		proj = strings.Replace(proj, "inforce/actuarigo_fda.yaml", "inforce/fda_format.yaml", 1)
		proj += "  - {name: plan_sales, product: fda, new_business: child.yaml, assumptions: liability_assumptions_fda.yaml}\n"
	} else {
		proj += "  - {name: plan_sales, new_sales_of: fda, new_business: child.yaml}\n"
	}
	e := newEnvWith(t, proj)
	writeSaveOverFile(t, filepath.Join(e.td, "child.yaml"), []byte("extends: middle.yaml\n"))
	writeSaveOverFile(t, filepath.Join(e.td, "middle.yaml"), []byte("extends: plan_base.yaml\n"))
	writeSaveOverFile(t, filepath.Join(e.td, "plan_base.yaml"), []byte("cells: nb_cells_fda.csv\ncells_layout: inforce/fda_format.yaml\nissues:\n  - {from: 2027-01, to: 2027-12, policies_per_month: 10}\n"))
	old := readSaveOverFile(t, filepath.Join(e.td, "inforce", "actuarigo_fda.yaml"))
	path := filepath.Join(e.td, "inforce", "fda_format.yaml")
	writeSaveOverFile(t, path, old)
	return e, path, old
}

func TestSaveOverRemoveSalesFormat(t *testing.T) {
	e, path, before := saveOverFormatEnv(t, false)
	e.open("/liabilities/formats")
	btn := "[data-remove='" + path + "']"
	e.wait(`!!document.querySelector(` + jsString(btn) + `)`)
	e.clickSel(btn)
	if msg := e.dialogText(); !strings.Contains(msg, "Used by: plan_sales (sales mix)") {
		t.Errorf("removing the format did not name the sales mix that inherits it: %q", msg)
	}
	var link string
	e.js(`document.querySelector("dialog [data-user='plan_sales']")?.getAttribute("href") || ""`, &link)
	if link != "#/product/plan_sales" {
		t.Errorf("the linked sales line opens %q, want its product page", link)
	}
	if !bytes.Equal(readSaveOverFile(t, path), before) {
		t.Error("the sales format was changed")
	}
	e.noErrors("remove a format used by sales")
}

func TestSaveOverAttachPreservesSalesFormat(t *testing.T) {
	e, path, before := saveOverFormatEnv(t, true)
	e.open("/product/fda/policies/inforce")
	e.wait(`!!document.querySelector("#inforce-file")`)
	e.clickSel("#inforce-file")
	e.pickPath(filepath.Join(e.td, "modelpoints_fda.csv"))
	// The line has a format: kept, not written over and not replaced by
	// one of its own (owner's decision, 2026-12-15).
	e.wait(`/[?&]attached=kept/.test(location.hash) && !!document.getElementById("unused-columns")`)
	if !bytes.Equal(readSaveOverFile(t, path), before) {
		t.Error("the format inherited by a sales mix was overwritten on attach")
	}
	if p := string(readSaveOverFile(t, filepath.Join(e.td, "e2e_projection.yaml"))); !strings.Contains(p, "inforce_layout: inforce/fda_format.yaml") || strings.Contains(p, "fda_format_2.yaml") {
		t.Errorf("the attached line does not read its kept format:\n%s", p)
	}
	e.noErrors("attach without overwriting a sales format")
}
