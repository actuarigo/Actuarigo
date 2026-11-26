//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The standard source field (UI03): one box whose menu offers Default,
// Value, the in-force file's columns, the tables beside the file and
// Varies by…; a table picked is written as {from_table: file}, read back as
// Table; Default writes nothing.
func TestStandardFieldSources(t *testing.T) {
	e := newEnv(t)
	file := filepath.Join(e.td, "liability_assumptions_fda.yaml")
	os.WriteFile(filepath.Join(e.td, "inflation.csv"), []byte("sex,value\nmale,0.02\nfemale,0.03\n"), 0o644)
	e.open("/product/fda/expenses")
	const fld = "[id='field-expenses.inflation']"
	e.wait(`!!document.querySelector("` + fld + ` .num .src")`)
	e.clickSel(fld + " .num .src")
	e.wait(`!!document.querySelector(".kmenu button[data-value='more:Varies by…']")`)
	var items []string
	e.js(`[...document.querySelectorAll(".kmenu button")].map(b => b.dataset.value.split(":")[0]).filter((v, i, a) => v && a.indexOf(v) === i)`, &items)
	// The menu's entries, then its In-force column flyout's columns (TB2a).
	if got := strings.Join(items, ","); got != "default,value,drawer,more,inforce" {
		t.Errorf("the menu offers %s", got)
	}
	e.drawerPick("inflation.csv")
	e.wait(`document.querySelector("` + fld + ` [data-varied]").dataset.view === "table"`)
	e.save()
	raw, _ := os.ReadFile(file)
	if !strings.Contains(string(raw), "inflation: {from_table: inflation.csv}") {
		t.Fatalf("saved:\n%s", raw)
	}
	e.open("/product/fda/expenses")
	e.wait(`document.querySelector("` + fld + ` [data-varied]") && document.querySelector("` + fld + ` [data-varied]").dataset.view === "table"`)
	// Default: the key left out.
	e.clickSel(fld + " .num .src")
	e.wait(`!!document.querySelector(".kmenu button[data-value='default']")`)
	e.clickSel(".kmenu button[data-value='default']")
	e.wait(`document.querySelector("` + fld + ` [data-varied]").dataset.view === "default"`)
	e.save()
	raw, _ = os.ReadFile(file)
	if strings.Contains(string(raw), "inflation:") {
		t.Errorf("Default saved inflation:\n%s", raw)
	}
	e.noErrors("standard field")
}
