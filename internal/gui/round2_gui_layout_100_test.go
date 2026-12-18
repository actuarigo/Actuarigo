package gui

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assets"
)

// Duplicate never replaces another layout, including when the requested
// filename only differs by letter case. A punctuation-heavy display name
// is a name, not a replacement pattern in the format's YAML.
func TestAuditDuplicateOverwritesAnotherLayout(t *testing.T) {
	dir := t.TempDir()
	starter, err := os.ReadFile("../../testdata/earned_portfolio/formats/assets/starter_bonds.yaml")
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(dir, "starter_bonds.yaml")
	vendor := strings.ReplaceAll(string(starter), "par: {column: par}", "par: {column: CURRENT_FACE}")
	src := filepath.Join(dir, "vendor_bonds.yaml")
	for path, b := range map[string][]byte{src: []byte(vendor), target: starter} {
		if err := os.WriteFile(path, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	post := func(path, name string) map[string]any {
		t.Helper()
		var out map[string]any
		serve(t, handle((&Server{}).duplicateAssetLayout), "POST", "/api/layouts/duplicate", duplicateAssetLayoutReq{Source: src, Path: path, Name: name}, &out)
		return out
	}
	for _, dst := range []string{target, filepath.Join(dir, "Starter_Bonds.yaml")} {
		out := post(dst, "Starter bonds")
		if out["ok"] != false || !strings.Contains(strings.Join(anyStrings(out["errors"]), " "), "already in use") {
			t.Errorf("duplicate on an occupied destination: %v", out)
		}
	}
	if got, _ := os.ReadFile(target); !bytes.Equal(got, starter) {
		t.Error("starter_bonds.yaml was replaced")
	}
	const name = `Quoted $&: "Bonds" # [S&P] \`
	copy := filepath.Join(dir, "quoted_bonds.yaml")
	if out := post(copy, name); out["ok"] != true {
		t.Fatalf("duplicate with punctuation: %v", out)
	}
	l, err := assets.LoadLayout(copy)
	if err != nil || l.Name != name {
		t.Fatalf("copy did not retain the requested name: %v, %v", l, err)
	}
	if got, _ := os.ReadFile(copy); !strings.Contains(string(got), "par: {column: CURRENT_FACE}") {
		t.Error("duplicate did not keep the source mapping")
	}
}
