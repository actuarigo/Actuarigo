//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/gui"
	"github.com/actuarigo/actuarigo/internal/tablebook"
)

// XL2a item 4, on a copy of the starter model: Tables › Export to Excel…
// opens the folder browser on the model's folder with the file name
// "starter tables.xlsx"; Export writes the workbook there, and the server's
// line says how many tables went where, with Show in folder (the reveal);
// the file is there and reads back, one tab per table. A second export
// offers, and takes, "starter tables (2).xlsx", the first left as it was.
// A file the model names that is not on the disk is said under the line.
// With VP_SHOTS set, the pages are captured at 1400×1100 (xl2a_export_dialog,
// xl2a_exported).
func TestXL2aExportToExcel(t *testing.T) {
	parallel(t)
	bin := needChrome(t)
	dir := t.TempDir()
	// The model at the depth it ships at, its tables beside it as its
	// paths expect.
	model := filepath.Join(dir, "a", "b", "starter")
	copyExcept(t, filepath.Join("../../..", "examples", "starter", "model"), model, "")
	copyExcept(t, filepath.Join("../../..", "tables"), filepath.Join(dir, "tables"), "")
	cfg := filepath.Join(model, "config")
	e := startServer(t, bin, cfg, userDirs{config: filepath.Join(dir, "prefs"), home: dir}, nil, func(s *gui.Server) {
		s.OpenModel(filepath.Join(cfg, "projection.yaml"))
	})
	// Show in folder asks the server to reveal the file; here the call is
	// only recorded.
	reveal := `(async () => { const {api} = await import('/api.js'); window.__revealed = ""; api.reveal = (p) => { window.__revealed = p; return Promise.resolve("ok"); }; return true; })()`

	e.open("/liabilities/tables")
	e.wait(`!!document.querySelector(".kbrowser[data-browser=view] [data-browser-export]")`)
	e.js(reveal, nil)
	export := func(name string) string {
		t.Helper()
		e.clickSel(".kbrowser [data-browser-export]")
		e.wait(`!!document.querySelector("dialog [data-pick-name]") && document.querySelector("dialog code").textContent === ` + jsString(model))
		var offered, action string
		e.js(`document.querySelector("dialog [data-pick-name]").value`, &offered)
		e.js(`document.querySelector("dialog .dfoot .primary").textContent`, &action)
		if offered != name || action != "Export" {
			t.Errorf("the dialog offers %q (%s), want %q", offered, action, name)
		}
		if name == "starter tables.xlsx" {
			e.vpShot("xl2a_export_dialog")
		}
		e.js(`document.querySelector("dialog .dfoot .primary").click()`, nil)
		e.wait(`!document.querySelector("dialog") && (document.querySelector("[data-export-words]") || {}).textContent?.includes(` + jsString(name) + `)`)
		var words string
		e.js(`document.querySelector("[data-export-words]").textContent.trim()`, &words)
		return words
	}
	words := export("starter tables.xlsx")
	if words != "20 tables written to starter tables.xlsx in "+model+"." {
		t.Errorf("the line %q", words)
	}
	e.vpShot("xl2a_exported")
	first := filepath.Join(model, "starter tables.xlsx")
	wb, err := tablebook.ReadWorkbook(first)
	if err != nil {
		t.Fatal(err)
	}
	if len(wb.Tabs) != 20 {
		t.Errorf("%d tabs", len(wb.Tabs))
	}
	for _, tab := range wb.Tabs {
		if tab.Err != nil {
			t.Errorf("%s: %v", tab.Sheet, tab.Err)
		}
	}
	e.clickSel("[data-export-show]")
	e.wait(`window.__revealed === ` + jsString(first))
	raw, _ := os.ReadFile(first)

	// A taken name gets " (2)"; a named file not on the disk is said.
	if err := os.Remove(filepath.Join(cfg, "reinsurance", "yrt_rates.csv")); err != nil {
		t.Fatal(err)
	}
	words = export("starter tables (2).xlsx")
	if words != "19 tables written to starter tables (2).xlsx in "+model+"." {
		t.Errorf("the second line %q", words)
	}
	var notes []string
	e.js(`[...document.querySelectorAll("[data-export-note]")].map((n) => n.textContent)`, &notes)
	if len(notes) != 1 || !strings.Contains(notes[0], "config/reinsurance/yrt_rates.csv is named by the model but is not on the disk") {
		t.Errorf("notes %q", notes)
	}
	if again, _ := os.ReadFile(first); string(again) != string(raw) {
		t.Error("the first workbook was written over")
	}
	if _, err := os.Stat(filepath.Join(model, "starter tables (2).xlsx")); err != nil {
		t.Error(err)
	}
	e.noErrors("exporting the model's tables to Excel")
}
