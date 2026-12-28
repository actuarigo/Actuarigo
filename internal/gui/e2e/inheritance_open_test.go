//go:build e2e

package e2e

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The only difference between these paths is reloading after the external edit.
func TestACT121OpenExpenseReset(t *testing.T) {
	for _, mode := range []string{"open", "reload"} {
		t.Run(mode, func(t *testing.T) {
			e := newItemSrcEnv(t)
			page := isPage{"expense item", "endowment", "expenses/0", ".kcostitem", "liability_assumptions_endowment.yaml"}
			const child = "sens/is_endowment.yaml"
			const rate = `.kcostitem [data-row="rate"]`
			e.isOpen(page, true)
			before := e.readFile(page.file)
			e.srcValueFirst(rate, "250")
			if msg := e.isSave(); msg != "" {
				t.Fatal(msg)
			}
			if e.readFile(page.file) != before {
				t.Fatal("changed base")
			}
			external := strings.Replace(before, "rate: 0.025\n", "rate: 0.04\n", 1)
			if external == before {
				t.Fatal("missing premium share")
			}
			writeTo(t, filepath.Join(e.td, page.file), external)
			if mode == "reload" {
				e.reload()
			}
			e.srcPick(rate, "base")
			e.dialogNext("Back to the base?")
			e.wait(`!document.querySelector("dialog[open]")`)
			if msg := e.isSave(); msg != "" {
				t.Fatal(msg)
			}
			if got := e.readFile(child); strings.Contains(got, "items:") {
				t.Errorf("reset pinned expenses after external edit: %s", got)
			}
			if e.readFile(page.file) != external {
				t.Fatal("overwrote external edit")
			}
			e.reload()
			// expenses/4 is the fixture's premium share item, the one the
			// external edit changed: it must read the new 4% at Base. The
			// reset acquisition item is checked by the saved file and the
			// runs below.
			page.route = "expenses/4"
			e.isOpen(page, true)
			if src, v := e.srcShown(rate); src != "Base" {
				t.Errorf("reopened %s %s, want Base", src, v)
			}
			if text := e.fieldText("[data-readback=expense]"); !strings.Contains(text, "4% of each premium") {
				t.Errorf("stale readback %q", text)
			}

			control := e.sensFile("inherited", page.file)
			want := e.resetRun(page.line, control, false)
			got := e.resetRun(page.line, filepath.Join(e.td, child), false)
			if diff := differing(want, got); len(diff) > 0 {
				t.Errorf("reset differs from inherited in %v", diff)
			}
			reserve := func(out map[string][]byte) string {
				rows := csvRows(t, out["aggregate_summary.csv"])
				if len(rows) < 2 || !slices.Contains(rows[0], "opening_reserve") {
					t.Fatal("missing opening reserve")
				}
				return rows[1][slices.Index(rows[0], "opening_reserve")]
			}
			t.Logf("reset reserve %s, inherited %s", reserve(got), reserve(want))
		})
	}
}
