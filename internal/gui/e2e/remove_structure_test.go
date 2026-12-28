//go:build e2e

package e2e

import (
	"path/filepath"
	"strings"
	"testing"
)

// The dialog of a removal says which blocks and segments lose what is
// removed, and which segments go; a strategy a block uses is refused, the
// block a link to Structure › Entities.
func TestRemoveSaysTheStructure(t *testing.T) {
	e := newReportingFixtureEnv(t, "ebs")
	dir := filepath.Join(e.td, "reporting", "ebs")
	read := func(name string) string { return e.readFile("reporting/ebs/" + name) }
	replaceIn(t, filepath.Join(dir, "projection.yaml"), "    reinsurance: deal_7.yaml\n", "")
	remove := func(route, name, button string, want ...string) {
		t.Helper()
		e.open(route)
		sel := `[data-remove='` + name + `']`
		e.wait(`!!document.querySelector("` + sel + `") && !document.querySelector("` + sel + `").disabled`)
		e.clickSel(sel)
		text := e.dialogText()
		for _, w := range want {
			if !strings.Contains(text, w) {
				t.Errorf("removing %s, the dialog does not say %q: %s", name, w, text)
			}
		}
		if button != "" {
			e.click("dialog .dfoot", button)
			e.wait(`!document.querySelector("dialog") && !document.querySelector("` + sel + `")`)
		}
	}

	remove("/assets/strategies", "synthetic_strategy", "", "deal_7 (block)", "Choose another strategy there first.")
	var href string
	if e.js(`document.querySelector("dialog [data-user='deal_7']").getAttribute("href")`, &href); href != "#/structure/entities" {
		t.Errorf("the block's link: %s", href)
	}

	remove("/liabilities/products", "fda", "Remove", "It is also taken out of these blocks:", "deal_7")
	if got := read("blocks.yaml"); strings.Contains(got, "fda") || !strings.Contains(got, "spia") {
		t.Errorf("blocks.yaml:\n%s", got)
	}
	remove("/assets/portfolios", "fw_7", "Remove", "These segments held nothing else, so they go with it")
	if got := read("blocks.yaml") + read("segments.yaml"); strings.Contains(got, "fw_7") {
		t.Errorf("the segment is still named:\n%s", got)
	}
	// The model still opens: its structure is drawn.
	e.open("/structure/entities")
	e.wait(`!!document.querySelector('[data-block-name="deal_7"]')`)
	e.noErrors("removals the structure follows")
}
