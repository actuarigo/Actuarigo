//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting/period"
	"github.com/actuarigo/actuarigo/reporting/session"
)

// A close on a class whose holdings are in the built-in columns, run from
// Results, ends done with nothing left not calculated, and the page names
// no file "builtin:..." (ACT-360).
func TestValuationCloseBuiltinLayout(t *testing.T) {
	e := newReportingFixtureEnv(t, "ebs")
	dir := filepath.Join(e.td, "reporting/ebs")
	model := filepath.Join(dir, "projection.yaml")
	edit := func(path string, change func(string) string) {
		t.Helper()
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		out := change(string(raw))
		if out == string(raw) {
			t.Fatalf("%s: nothing to change", path)
		}
		if err := os.WriteFile(path, []byte(out), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	edit(model, func(s string) string {
		return strings.Replace(s, "layout: assets/layout.yaml", "layout: builtin:legacy_holdings", 1)
	})
	// The built-in columns have no sba_category, the file's last.
	edit(filepath.Join(dir, "assets/holdings.csv"), func(s string) string {
		lines := strings.Split(strings.TrimSpace(s), "\n")
		for i, l := range lines {
			lines[i] = l[:strings.LastIndex(l, ",")]
		}
		return strings.Join(lines, "\n") + "\n"
	})
	st, err := projection.LoadSettings(model)
	if err != nil {
		t.Fatal(err)
	}
	setup, err := period.LoadValuation(st, "ebs")
	if err != nil {
		t.Fatal(err)
	}
	f, err := period.Open(setup, model, session.Options("e2e", nil, nil))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.New(period.Model{Projection: model, Files: map[string][]string{"market": {filepath.Join(dir, "reporting/market.yaml")}}}, "2026-01-31", "none"); err != nil {
		t.Fatal(err)
	}
	e.open("/valuation/ebs/results")
	e.wait(`!!document.getElementById("valuation-run") && !document.getElementById("valuation-run").disabled`)
	e.clickSel("#valuation-run")
	e.wait(`!!document.querySelector('#runpanel [data-state="done"], #runpanel [data-state="failed"]')`)
	e.wait(`/^Valuation date 2026-01-31 · ran 20/.test(document.querySelector("#valuation-status")?.textContent || "")`)
	var end struct{ Panel, Note, Page string }
	e.js(`(() => ({Panel: document.querySelector("#runpanel").textContent, Note: document.querySelector("#runpanel [data-done-note]")?.textContent || "", Page: document.body.textContent}))()`, &end)
	if strings.Contains(end.Note, "not calculated") || strings.Contains(end.Panel, "didn't finish") || strings.Contains(end.Page, "builtin:") {
		t.Fatalf("the close's end: note %q, panel %q; the page names a built-in layout as a file: %v", end.Note, end.Panel, strings.Contains(end.Page, "builtin:"))
	}
	e.noErrors("a close on the built-in columns")
}
