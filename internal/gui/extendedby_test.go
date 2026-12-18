package gui

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// The lines extending a file are found by walking each line's chain: the
// reinsurer's case (two treaties on one base of decrements), a line on a
// treaty (two files up), a line sharing the base (not extending it), a
// cycle and a missing base (the walk stops).
func TestExtendsUsers(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"projection.yaml": `lines_of_business:
  - {name: base, product: term, assumptions: decrements.yaml}
  - {name: treaty_a, product: term, assumptions: a/treaty_a.yaml}
  - {name: treaty_b, product: wl, assumptions: treaty_b.yaml}
  - {name: shared, product: term, assumptions: decrements.yaml}
  - {name: on_a, product: term, assumptions: on_a.yaml}
  - {name: loop, product: term, assumptions: loop1.yaml}
  - {name: lost, product: term, assumptions: lost.yaml}
`,
		"decrements.yaml": "basis_name: decrements\n",
		"a/treaty_a.yaml": "extends: ../decrements.yaml\nbasis_name: a\n",
		"treaty_b.yaml":   "extends: decrements.yaml\nbasis_name: b\n",
		"on_a.yaml":       "extends: a/treaty_a.yaml\n",
		"loop1.yaml":      "extends: loop2.yaml\n",
		"loop2.yaml":      "extends: loop1.yaml\n",
		"lost.yaml":       "extends: missing.yaml\n",
	}
	for name, text := range files {
		p := filepath.Join(dir, name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	model := filepath.Join(dir, "projection.yaml")
	for _, c := range []struct {
		file, base, baseLine string
		want                 []string
	}{
		{"decrements.yaml", "", "", []string{"treaty_a", "treaty_b", "on_a"}},
		{"a/treaty_a.yaml", "decrements.yaml", "base", []string{"on_a"}},
		{"treaty_b.yaml", "decrements.yaml", "base", nil},
		{"on_a.yaml", "a/treaty_a.yaml", "treaty_a", nil},
		{"loop2.yaml", "loop1.yaml", "loop", []string{"loop"}},
		{"missing.yaml", "", "", []string{"lost"}},
		{"lost.yaml", "missing.yaml", "", nil},
	} {
		base := ""
		if c.base != "" {
			base = filepath.Join(dir, c.base)
		}
		got, line := extendsUsers(nil, model, filepath.Join(dir, c.file), base)
		if !slices.Equal(got, c.want) || line != c.baseLine {
			t.Errorf("%s: extended by %v, base line %q; want %v, %q", c.file, got, line, c.want, c.baseLine)
		}
	}
}

// Extend, as Duplicate and New product save it: a file with only extends
// and basis_name (format_version aside) that loads as its base does; read
// back, each inherited field names the nearest file of the chain setting
// it.
func TestExtendSaveAndSources(t *testing.T) {
	td, _ := filepath.Abs("../../testdata")
	dir := t.TempDir()
	base := filepath.Join(dir, "base.yaml")
	os.WriteFile(base, []byte("extends: "+td+"/liability_assumptions_wl.yaml\nlapse:\n  scalar: 0.65\n"), 0o644)
	child := filepath.Join(dir, "child.yaml")
	req := docReq{Kind: docLiability, Path: child, Product: "whole_life", Extends: base, Overrides: []string{"basis_name"}, Values: map[string]any{"basis_name": "child"}}
	if out := apiSaveDoc(t, &Server{}, req); out["ok"] != true || out["saved"] != true {
		t.Fatalf("save: %v", out)
	}
	raw, _ := os.ReadFile(child)
	var keys []string
	for _, l := range strings.Split(string(raw), "\n") {
		if l != "" && !strings.HasPrefix(l, "#") {
			keys = append(keys, l)
		}
	}
	if want := []string{"format_version: 2", "extends: base.yaml", "basis_name: child"}; !slices.Equal(keys, want) {
		t.Errorf("the file holds %q, want %q", keys, want)
	}
	a, err := assumptions.LoadBasis(base)
	if err != nil {
		t.Fatal(err)
	}
	b, err := assumptions.LoadBasis(child)
	if err != nil {
		t.Fatal(err)
	}
	if b.Name != "child" || !reflect.DeepEqual(a.LapseScalar, b.LapseScalar) || len(b.SourceFiles) != 3 {
		t.Errorf("the extending file does not load as its base")
	}
	r := getOverrides(t, child, "whole_life")
	if r.Sources["lapse.scalar"] != "base.yaml" || r.Sources["mortality.table"] != "liability_assumptions_wl.yaml" {
		t.Errorf("sources: lapse.scalar %q, mortality.table %q", r.Sources["lapse.scalar"], r.Sources["mortality.table"])
	}
}
