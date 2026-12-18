package gui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Saving a product's assumptions file that is a symbolic link to a file
// another product reads (group 171, gui-server-03): the edit is saved in
// the shared file itself, the link stays a link, and the save names every
// product that reads the file (owner, 2026-12-02: never silently split off
// a copy).
func TestSaveThroughLinkKeepsSharedFile(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"projection.yaml": "valuation_date: 2026-01-31\nhorizon_years: 10\ntime_step: monthly\nlines_of_business:\n" +
			"  - {name: a, product: term, inforce: a.csv, assumptions: shared/term.yaml}\n" +
			"  - {name: b, product: term, inforce: b.csv, assumptions: b.yaml}\n" +
			"  - {name: c, product: term, inforce: c.csv, assumptions: c.yaml}\n",
		"run.yaml":         "projection: projection.yaml\nout: out\n",
		"shared/term.yaml": "format_version: 2\nbasis_name: shared\n",
		"c.yaml":           "format_version: 2\nbasis_name: c\n",
	}
	for rel, text := range files {
		p := filepath.Join(dir, rel)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	link := filepath.Join(dir, "b.yaml")
	if err := os.Symlink(filepath.Join("shared", "term.yaml"), link); err != nil {
		t.Skipf("no symbolic links here: %v", err)
	}
	s := &Server{prefs: prefs{RunFile: filepath.Join(dir, "run.yaml")}}
	out := s.save(docReq{Kind: docLiability, Path: link, Product: "term", Values: map[string]any{"format_version": 2, "basis_name": "edited"}})
	if out["saved"] != true {
		t.Fatalf("save: %v", out)
	}
	if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Errorf("b.yaml is no longer a link to the shared file: %v", err)
	}
	if got := read(t, filepath.Join(dir, "shared", "term.yaml")); !strings.Contains(got, "basis_name: edited") {
		t.Errorf("the shared file was left unchanged:\n%s", got)
	}
	if got, _ := out["shared_with"].([]string); !slices.Equal(got, []string{"a", "b"}) {
		t.Errorf("shared_with %v, want the two products that read the file, [a b]", out["shared_with"])
	}
	// A file one product reads alone says nothing more.
	if out := s.save(docReq{Kind: docLiability, Path: filepath.Join(dir, "c.yaml"), Product: "term", Values: map[string]any{"format_version": 2, "basis_name": "c2"}}); out["saved"] != true || out["shared_with"] != nil {
		t.Errorf("own file: %v", out)
	}
}
