//go:build e2e

package e2e

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A named item's number put back through its page after a change of kind
// gives the file byte for byte as it was: a commission's rate written as
// flow rules, set from a column and saved, then its rules entered again
// in the rules editor and saved; and a rate with a note on its line, set
// as rules and saved, then its value typed again and saved (the note
// stays on the key's line throughout).
func TestItemRestoreAcrossKindsOnPage(t *testing.T) {
	p := isPage{"commission item", "endowment", "commissions/0", ".kcostitem", "liability_assumptions_endowment.yaml"}
	const typed = "      rate:\n        - {plan: ESP10, value: 0.04}\n        - {value: 0.40}\n"
	for _, c := range []struct{ name, text, via string }{
		{"flow rules through a column", "      rate: [{plan: ESP10, value: 0.04}, {value: 0.4}]\n", "column"},
		{"a number with a note through rules", "      rate: 0.06   # first year only\n", "rules3"},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newItemSrcEnv(t)
			path := filepath.Join(e.td, p.file)
			raw := readBytes(t, path)
			if !strings.Contains(string(raw), typed) {
				t.Fatal("the endowment commission is not as the test expects")
			}
			before := []byte(strings.Replace(string(raw), typed, c.text, 1))
			if err := os.WriteFile(path, before, 0o644); err != nil {
				t.Fatal(err)
			}
			const key = "rate"
			sel := p.scope + ` [data-row="` + key + `"]`
			st := e.pageFields(p, false, []string{key})[key]
			if !st.restore {
				t.Fatalf("the rate opened as %s %q: not a value to put back", st.src, st.text)
			}
			e.isOpen(p, false)
			e.srcSet(sel, c.via, srcKindOf(key))
			if msg := e.isSave(); msg != "" {
				t.Fatalf("the %s not saved: %s", c.via, msg)
			}
			mid := readBytes(t, path)
			if c.via == "rules3" && !strings.Contains(string(mid), "# first year only") {
				t.Errorf("the note left the file with the rules:\n%s", mid)
			}
			e.isOpen(p, false)
			e.isRestore(p, sel, false, st.src, st.text, st.orig, key)
			if msg := e.isSave(); msg != "" {
				t.Fatalf("put back, not saved: %s", msg)
			}
			if got := readBytes(t, path); !bytes.Equal(got, before) {
				t.Errorf("put back is not the file as it was:\n%s", strings.Join(lineDiff(before, got), "\n"))
			}
			e.noErrors(c.name)
		})
	}
}
