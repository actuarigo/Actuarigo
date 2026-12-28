package gui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// "Terminal bonus paid on" (dividends.terminal_bonus.on), its box emptied, is
// its blank, death and maturity: the key is left out of the file, or set to
// nothing over a base that gives it, never written as an empty list. Only
// this key is tested.
func TestEmptiedListIsBlank(t *testing.T) {
	const key = "dividends.terminal_bonus.on"
	const bonus = "format_version: 2\ndividends:\n  method: reversionary_bonus\n  bonus: {rate_by_policy_year: [0.03]}\n  terminal_bonus:\n    pct_of_total_by_policy_year: [0.1]\n"
	const own = "format_version: 2\nextends: base.yaml\ndividends: {terminal_bonus: {on: [death]}}\n"
	for _, c := range []struct{ name, base, file, saved string }{
		{"no base", bonus, bonus + "    on: [surrender]\n", ""},
		{"a base that gives none", bonus, own, ""},
		{"a base that gives it", bonus + "    on: [surrender]\n", own, "on: ~"}, // or null, the same in YAML
	} {
		for name, typed := range map[string]string{"emptied": "", "only a comma": " , "} {
			t.Run(c.name+", "+name, func(t *testing.T) {
				dir := t.TempDir()
				path := filepath.Join(dir, "a.yaml")
				writeFile(t, filepath.Join(dir, "base.yaml"), c.base)
				writeFile(t, path, c.file)
				s := fixtureRun(t, path)
				doc, err := s.loadDoc(docLiability, path, "endowment")
				if err != nil {
					t.Fatal(err)
				}
				doc.Values[key] = typed
				if out := apiSaveDoc(t, s, docReq{Kind: docLiability, Path: path, Product: "endowment", Values: viaJSON(t, doc.Values), Extends: doc.ExtendsPath, Overrides: doc.Overrides}); out["saved"] != true {
					t.Fatalf("save: %v", out)
				}
				raw, _ := os.ReadFile(path)
				if text := strings.ReplaceAll(string(raw), "on: null", "on: ~"); strings.Contains(text, "[]") || c.saved == "" && strings.Contains(text, " on:") || !strings.Contains(text, c.saved) {
					t.Errorf("saved, want %q:\n%s", c.saved, text)
				}
				b, err := assumptions.LoadBasis(path)
				if err != nil {
					t.Fatal(err)
				}
				if x := b.Dividends.Bonus; !x.TerminalOnDeath || !x.TerminalOnMaturity || x.TerminalOnSurrender {
					t.Errorf("paid on death %v, maturity %v, surrender %v; want death and maturity", x.TerminalOnDeath, x.TerminalOnMaturity, x.TerminalOnSurrender)
				}
			})
		}
	}
}

// A file saved with an empty list there, as the page wrote it through 0.3.0,
// opens with the box blank, and saved with nothing changed keeps its bytes.
// It did so before this fix too: a guard on the fix, not a test of it.
func TestEmptyListOpensBlank(t *testing.T) {
	const key = "dividends.terminal_bonus.on"
	for _, on := range []string{"[]", `""`} {
		t.Run(on, func(t *testing.T) {
			text := "format_version: 2\ndividends:\n  method: reversionary_bonus\n  bonus: {rate_by_policy_year: [0.03]}\n  terminal_bonus:\n    pct_of_total_by_policy_year: [0.1]\n    on: " + on + " # cleared\n"
			path := filepath.Join(t.TempDir(), "a.yaml")
			writeFile(t, path, text)
			s := fixtureRun(t, path)
			doc, err := s.loadDoc(docLiability, path, "endowment")
			if err != nil {
				t.Fatal(err)
			}
			if v := doc.Values[key]; v != nil && textList(v) != "[]" {
				t.Errorf("the box shows %v, want blank", v)
			}
			if out := apiSaveDoc(t, s, docReq{Kind: docLiability, Path: path, Product: "endowment", Values: viaJSON(t, doc.Values), Extends: doc.ExtendsPath, Overrides: doc.Overrides}); out["saved"] != true {
				t.Fatalf("save: %v", out)
			}
			if raw, _ := os.ReadFile(path); string(raw) != text {
				t.Errorf("saved with nothing changed, and the file changed:\n%s", raw)
			}
		})
	}
}
