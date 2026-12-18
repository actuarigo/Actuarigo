//go:build e2e

package e2e

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/tablebook"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// xl2bBook writes a workbook of one table at p: our term mortality, its
// first rate as given.
func xl2bBook(t *testing.T, p, rate string) {
	t.Helper()
	tb := &tablebook.Table{Metadata: yamlx.TableMetadata{Name: "Our term mortality", Kind: yamlx.TableKindMortality, For: "term", Source: "Company experience 2024", Units: "rate"},
		Header: []string{"sex", "attained_age", "rate"},
		Rows:   [][]string{{"male", "0", rate}, {"male", "1", "0.002"}, {"female", "0", "0.0008"}, {"female", "1", "0.0015"}}}
	var b bytes.Buffer
	if err := tablebook.WriteWorkbook(&b, []tablebook.Entry{{Table: tb}}); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

// XL2b item 6, on a blank model: Tables › Import from Excel… brings a
// workbook's table in (the report, then its button), shows it chosen with
// the server's line and its provenance, and a product's input uses it.
// Re-import from a workbook… picks the workbook the table came from, then a
// newer copy: the report has no loud section. The table edited on its page
// (its provenance lines kept by the save) and re-imported: the loud section
// first, the button naming the overwrite; Cancel changes nothing; the
// overwrite writes the workbook's rates. With VP_SHOTS set, the report with
// and without the loud section and the provenance line are captured at
// 1400×1100 (xl2b_report_loud, xl2b_report, xl2b_provenance).
func TestXL2bImport(t *testing.T) {
	e, dir, cfg := mf1aModel(t, emptyModel(t))
	model := filepath.Dir(cfg)
	e.newProduct("term", "t1")
	q3 := filepath.Join(dir, "from", "Q3 assumptions.xlsx")
	q4 := filepath.Join(dir, "from", "Q4 assumptions.xlsx")
	xl2bBook(t, q3, "0.001")
	xl2bBook(t, q4, "0.0011")
	table := filepath.Join(model, "tables", "our_term_mortality.csv")

	// Import from Excel….
	e.open("/liabilities/tables")
	e.wait(`!!document.querySelector(".kbrowser[data-browser=view] [data-browser-import]")`)
	e.clickSel(".kbrowser [data-browser-import]")
	e.pickPath(q3)
	e.wait(`!!document.querySelector("dialog [data-import-report] [data-import-section=new]")`)
	var lines []string
	e.js(`[...document.querySelectorAll("dialog [data-import-line]")].map((x) => x.dataset.importLine)`, &lines)
	if strings.Join(lines, "|") != "Our term mortality, added as tables/our_term_mortality.csv" {
		t.Errorf("the report's lines %q", lines)
	}
	if _, err := os.Stat(table); err == nil {
		t.Fatal("the report wrote the table")
	}
	e.click("dialog .dfoot", "Import 1 table")
	e.wait(`(document.querySelector("[data-browser-added]") || {}).textContent === "Imported from Q3 assumptions.xlsx: 1 new table added."`)
	e.wait(`(document.querySelector(".kbrowser [data-col=table] button.sel[data-imported]") || { dataset: {} }).dataset.table?.replace(/\\/g, "/").endsWith("/tables/our_term_mortality.csv")`)
	e.wait(`(document.querySelector("[data-browser-provenance]") || {}).textContent?.startsWith("Imported from Q3 assumptions.xlsx on ")`)
	e.vpShot("xl2b_provenance")
	raw, _ := os.ReadFile(table)
	if !strings.Contains(string(raw), "# workbook: Q3 assumptions.xlsx\n# imported: ") || !strings.Contains(string(raw), "male,0,0.001\n") {
		t.Fatalf("imported:\n%s", raw)
	}

	// Used from a product's input.
	const mort = `[id="field-mortality.table"]`
	e.open("/product/t1/mortality")
	e.openMenu(mort)
	e.clickSel(".kmenu button[data-value=drawer]")
	e.browserShow("model", "/tables/our_term_mortality.csv")
	e.wait(`!!document.querySelector(".kbrowser [data-browser-use]:not(:disabled)")`)
	e.clickSel(".kbrowser [data-browser-use]")
	e.wait(`!document.querySelector(".kbrowser[data-browser=sheet]") && (document.querySelector('` + mort + ` input') || {}).title?.endsWith("our_term_mortality.csv")`)
	e.save()

	// Re-import a newer copy: values changed, quietly.
	reimport := func(file string) {
		t.Helper()
		e.open("/liabilities/tables")
		e.wait(`!!document.querySelector(".kbrowser[data-browser=view] [data-browser-reimport]")`)
		e.clickSel(".kbrowser [data-browser-reimport]")
		e.wait(`!!document.querySelector("dialog [data-reimport-workbook='Q3 assumptions.xlsx'] input:checked")`)
		var words string
		e.js(`document.querySelector("dialog [data-reimport-workbook] small").textContent`, &words)
		if !strings.HasPrefix(words, "1 table, last imported ") {
			t.Errorf("the workbook's words %q", words)
		}
		e.click("dialog .dfoot", "Choose the new file…")
		e.pickPath(file)
		e.wait(`!!document.querySelector("dialog [data-import-report]")`)
	}
	reimport(q4)
	e.wait(`!!document.querySelector("dialog [data-import-section=changed]") && !document.querySelector("dialog [data-import-section=edited]")`)
	e.vpShot("xl2b_report")
	e.click("dialog .dfoot", "Cancel")
	e.wait(`!document.querySelector("dialog")`)

	// Edit only the table's For setting on its page. Re-import shows the
	// confirmation even though nobody changed the local rates.
	e.open("/product/t1/mortality/table")
	e.wait(`!!document.querySelector("[data-table-for]")`)
	e.js(`(() => { const i = document.querySelector("[data-table-for]"); i.value = "approved retail"; i.dispatchEvent(new Event("input")); i.dispatchEvent(new Event("change")); return true; })()`, nil)
	e.save()
	settings, err := os.ReadFile(table)
	if err != nil || !strings.Contains(string(settings), "# for: approved retail\n") || !strings.Contains(string(settings), "male,0,0.001\n") {
		t.Fatalf("the settings-only edit: %v\n%s", err, settings)
	}
	reimport(q4)
	e.wait(`!!document.querySelector("dialog [data-import-section=edited]")`)
	e.click("dialog .dfoot", "Cancel")
	e.wait(`!document.querySelector("dialog")`)
	if after, _ := os.ReadFile(table); !bytes.Equal(after, settings) {
		t.Fatalf("canceled, the settings-only edit was lost:\n%s", after)
	}

	// Edit a rate too: the provenance lines are still kept.
	e.open("/product/t1/mortality/table")
	e.wait(`!!document.querySelector("[data-table-page-of] input.cell") && !!document.querySelector("[data-table-provenance]")`)
	e.js(`(() => { const i = [...document.querySelectorAll("[data-table-page-of] input.cell")].find((x) => x.value === "0.002"); i.value = "0.0025"; i.dispatchEvent(new Event("input")); i.dispatchEvent(new Event("change")); return true; })()`, nil)
	e.save()
	raw, _ = os.ReadFile(table)
	if !strings.Contains(string(raw), "0.0025") || !strings.Contains(string(raw), "# workbook: Q3 assumptions.xlsx\n") || strings.Count(string(raw), "# imported values: ") != 1 {
		t.Fatalf("after the edit:\n%s", raw)
	}
	edited := raw

	// Re-import: the loud section first, the button naming the overwrite.
	reimport(q4)
	e.wait(`!!document.querySelector("dialog [data-import-section=edited]")`)
	var first, button, heading string
	e.js(`document.querySelector("dialog [data-import-report]").firstElementChild.dataset.importSection`, &first)
	e.js(`document.querySelector("dialog .dfoot .primary").textContent`, &button)
	e.js(`document.querySelector("dialog [data-import-section=edited] h3").textContent`, &heading)
	if first != "edited" || button != "Re-import and overwrite 1 edited table" || heading != "Your edits to these tables will be lost" {
		t.Errorf("first %q, button %q, heading %q", first, button, heading)
	}
	var amber bool
	e.js(`document.querySelector("dialog [data-import-section=edited]").classList.contains("warn")`, &amber)
	if !amber {
		t.Error("the loud section is not in the amber warning style")
	}
	e.vpShot("xl2b_report_loud")
	e.click("dialog .dfoot", "Cancel")
	e.wait(`!document.querySelector("dialog")`)
	if raw, _ := os.ReadFile(table); !bytes.Equal(raw, edited) {
		t.Fatalf("canceled, the table changed:\n%s", raw)
	}
	reimport(q4)
	e.click("dialog .dfoot", "Re-import and overwrite 1 edited table")
	e.wait(`(document.querySelector("[data-browser-added]") || {}).textContent === "Imported from Q4 assumptions.xlsx: 1 table updated."`)
	raw, _ = os.ReadFile(table)
	if !strings.Contains(string(raw), "male,0,0.0011\nmale,1,0.002\n") || !strings.Contains(string(raw), "# workbook: Q4 assumptions.xlsx\n") {
		t.Errorf("overwritten:\n%s", raw)
	}
	e.noErrors("import and re-import from Excel")
}
