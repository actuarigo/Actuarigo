//go:build e2e

package e2e

import (
	"path/filepath"
	"slices"
	"strconv"
	"testing"
)

// Custom with its last product cleared stays Custom with nothing ticked
// (ACT-72, walk finding 1; owner's decision): it saves as lines: [none],
// reads back the same after a reload, never as Everything in the model,
// and Summary says in one plain line that no product is selected.
func TestProjectionScopeCustomNone(t *testing.T) {
	e := newEnv(t)
	run := filepath.Join(e.td, "e2e_run.yaml")
	e.open("/projection?s=liabilities")
	e.wait(`!!document.querySelector("#scope-menu") && /^Runs every product in the model/.test(document.getElementById("scope-readback").textContent)`)
	e.pickRuns("custom")
	e.wait(`!!document.querySelector("#scope-lines input[aria-label^='Include ']")`)
	// Clear every ticked switch, one at a time, as the walk did.
	const ticked = `[...document.querySelectorAll("#scope-lines input[aria-label^='Include ']")].filter(b => b.checked && !b.disabled)`
	for i := 0; i < 20; i++ {
		var left int
		e.js(ticked+`.length`, &left)
		if left == 0 {
			break
		}
		e.js(`(() => { `+ticked+`[0].click(); return true; })()`, nil)
		if left == 1 {
			break
		}
		e.wait(ticked + `.length === ` + strconv.Itoa(left-1))
	}
	s := e.waitScope("Runs no products. A product added to the model later is not included until it is ticked here.")
	if s.Value != "custom" || s.Closed != "Custom (0 products)" || len(s.Ticked) != 0 {
		t.Fatalf("after clearing the last product: %+v", s)
	}
	e.screenshot("ACT72_custom_none")
	rf := e.savedScope(run)
	if !slices.Equal(rf.Lines, []string{"none"}) || len(rf.Entities)+len(rf.Blocks) != 0 {
		t.Fatalf("saved: lines %v entities %v blocks %v", rf.Lines, rf.Entities, rf.Blocks)
	}
	// Reload: still Custom, nothing ticked.
	e.open("/projection?s=liabilities")
	s = e.waitScope("Runs no products. A product added to the model later is not included until it is ticked here.")
	if s.Value != "custom" || len(s.Ticked) != 0 {
		t.Fatalf("after reload: %+v", s)
	}
	// Summary: one plain line, not a note, chip or red.
	e.open("/projection")
	e.wait(`document.getElementById("proj-none")?.textContent === "No product is selected."`)
	var red bool
	e.js(`(() => { const el = document.getElementById("proj-none"); return !!el.closest(".note, .warn, .bad, .chip, [data-file-error]"); })()`, &red)
	if red {
		t.Error("the no-product line is drawn as a note or a warning")
	}
	e.noErrors("custom with no product")
}
