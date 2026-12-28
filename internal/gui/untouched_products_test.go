package gui

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/upgrade"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// Every liability file of testdata and of the shipped examples, opened on
// its page and saved with no edit, is the same bytes (a file in an older
// format is saved in the current one, which is all that changes).
func TestUntouchedProductSaveKeepsBytes(t *testing.T) {
	saved := 0
	for _, tree := range []string{copyTree(t), copyOf(t, "../../examples")} {
		err := filepath.WalkDir(tree, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if d.Name() == "expected" {
					return filepath.SkipDir // the golden results
				}
				return nil
			}
			kind, _ := upgrade.KindOfFile(p)
			if filepath.Ext(p) != ".yaml" || docKindOf(kind) != docLiability {
				return nil
			}
			before, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			s := fixtureRun(t, p)
			resp, err := s.loadDoc(docLiability, p, "")
			if err != nil {
				return nil // a file made to be refused
			}
			req := reqFrom(*resp, "")
			if strings.Contains(strings.Join(resp.Errors, " "), "needs a base: this file extends nothing") {
				// A sensitivity's every-product file: opened as its page does.
				if resp, err = s.loadAllLinesDoc(p); err != nil {
					return err
				}
				req = docReq{Kind: docLiability, Path: p, AllLines: true, Values: resp.Values, Overrides: resp.Overrides, Operators: resp.Operators}
			}
			out := s.save(req)
			after, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			if out["saved"] != true {
				t.Errorf("%s: not saved: %v", rel(tree, p), out["errors"])
			} else {
				saved++
				if v, _ := yamlx.Version(before); v < yamlx.FormatVersion {
					before, _, _ = upgrade.Text(before, string(docLiability))
				}
			}
			if !bytes.Equal(before, after) {
				t.Errorf("%s: open and save changed the file:\n%s", rel(tree, p), firstDiff(before, after))
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	t.Logf("%d files saved with no edit", saved)
	if saved < 466 {
		t.Errorf("only %d files saved: the sweep shrank", saved)
	}
}

// copyOf is a copy of a folder in the test's own.
func copyOf(t *testing.T, dir string) string {
	t.Helper()
	to := filepath.Join(t.TempDir(), filepath.Base(dir))
	if err := os.CopyFS(to, os.DirFS(dir)); err != nil {
		t.Fatal(err)
	}
	return to
}
