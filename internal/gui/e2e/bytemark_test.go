//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"testing"
)

// A product's file that starts with a byte-order mark (Windows Notepad's
// "UTF-8 with BOM") opens with nothing to save, and Save writes nothing.
func TestByteOrderMarkOpensUnchanged(t *testing.T) {
	e := newItemSrcEnv(t)
	p := filepath.Join(e.td, bandProd)
	marked := "\ufeff" + e.readFile(bandProd)
	if err := os.WriteFile(p, []byte(marked), 0o644); err != nil {
		t.Fatal(err)
	}
	e.isOpen(isPage{"expense item", "endowment", "expenses/0", ".kcostitem", bandProd}, false)
	if e.unsaved() {
		t.Error("opening the file left a change to save")
	}
	var ok bool
	e.js(saveClick, &ok)
	if e.unsaved() || e.readFile(bandProd) != marked {
		t.Error("Save with nothing edited changed the file")
	}
}
