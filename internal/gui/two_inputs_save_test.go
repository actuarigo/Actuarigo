package gui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// How two inputs go together never refuses a save (ACT-425): one of them
// may be the next thing typed. The file is written, the error listed, as in
// 0.3.0. A value wrong on its own is refused, the file kept.
func TestTwoInputsTogetherSave(t *testing.T) {
	td := t.TempDir()
	tables, err := filepath.Abs("../../tables")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"liability_assumptions_fia.yaml", "fia_renewal.yaml"} {
		raw, err := os.ReadFile("../../testdata/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(td, name), []byte(strings.ReplaceAll(string(raw), "../tables", filepath.ToSlash(tables))), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	const fia, to = "liability_assumptions_fia.yaml", "      to_policy_year: 1\n"
	const cap = "      term_months: 12\n      index: {scenario: SP500}\n      cap_by_policy_year: [0.08, 0.07, 0.06]\n"
	const first = "    - name: SP500_CAP "
	for _, c := range []struct {
		name, file, from, to string
		saved                bool
		want                 string // in the page's messages ("" where another error of the block hides it)
	}{
		{"a to year before the from year", fia, to, "      from_policy_year: 5\n      to_policy_year: 3\n", true, "to policy year 3 is before from policy year 5"},
		{"a ceiling below the floor", fia, cap, cap + "      floor: 0.05\n      ceiling: 0.03\n", true, "ceiling 0.03 is below the floor 0.05"},
		{"a floor above the default ceiling", fia, first, "    - {name: FX, method: fixed, floor: 0.25}\n" + first, true, "is below the floor 0.25"},
		{"a term of two years for a monthly sum", fia, "      term_months: 12\n      index: SP500\n", "      term_months: 24\n      index: SP500\n", true, "monthly_sum takes a 12-month term only"},
		{"a guarantee above its limit", "fia_renewal.yaml", "guaranteed: 0.01", "guaranteed: 0.9", true, ""},
		{"a to year of -3", fia, to, "      to_policy_year: -3\n", false, "to policy year -3 must be 1 or more"},
		{"a term of 5 months", fia, cap, strings.Replace(cap, "12", "5", 1), false, "must be a multiple of 12"},
	} {
		raw := read(t, filepath.Join(td, c.file))
		edited := strings.Replace(raw, c.from, c.to, 1)
		if edited == raw {
			t.Fatalf("%s: the fixture moved", c.name)
		}
		a, b := filepath.Join(td, "a.yaml"), filepath.Join(td, "b.yaml")
		for file, text := range map[string]string{a: raw, b: edited} {
			if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		s := noMemory(&Server{})
		typed := (&replayDoc{s: s, kind: docLiability, product: "fia", path: b}).open(t)
		req := reqFrom((&replayDoc{s: s, kind: docLiability, product: "fia", path: a}).open(t), "fia")
		req.Values, req.On = typed.Values, typed.On
		out := apiSaveDoc(t, s, req)
		if got := joinedErrors(out); out["saved"] != c.saved || !strings.Contains(got, c.want) {
			t.Errorf("%s: saved %v: %s", c.name, out["saved"], got)
		}
		if kept := read(t, a) == raw; kept == c.saved {
			t.Errorf("%s: the file kept %v", c.name, kept)
		}
	}
}
