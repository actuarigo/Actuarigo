package yamlx

import (
	"os"
	"path/filepath"
	"testing"
)

// Inherited code table paths are rebased from their defining file,
// including a default that names a file. PathsAt discovers these table
// files without treating a default that names a code as a separate path.
func TestAuditCodesFormPathsRewritten(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "a"), 0o755)
	os.MkdirAll(filepath.Join(root, "b"), 0o755)
	base := filepath.Join(root, "a", "base.yaml")
	os.WriteFile(base, []byte(
		"mortality:\n"+
			"  table: {from_inforce: mort_table, codes: {GI: tables/gi.csv, SI: tables/si.csv}, default: tables/other.csv}\n"), 0o644)
	child := filepath.Join(root, "b", "child.yaml")
	os.WriteFile(child, []byte("extends: ../a/base.yaml\n"), 0o644)
	keys := []string{"mortality.table"}
	doc, _, _, err := LoadMerged(child, keys)
	if err != nil {
		t.Fatal(err)
	}
	tbl := doc.At("mortality.table")
	got := map[string]string{
		"codes.GI": tbl.Get("codes").Get("GI").Str,
		"codes.SI": tbl.Get("codes").Get("SI").Str,
		"default":  tbl.Get("default").Str,
	}
	want := map[string]string{"codes.GI": "../a/tables/gi.csv", "codes.SI": "../a/tables/si.csv", "default": "../a/tables/other.csv"}
	for k, w := range want {
		if got[k] != w {
			t.Errorf("merged mortality.table.%s = %q, want %q (the file beside the base)", k, got[k], w)
		}
	}
	// The rule-list form of the same table is rewritten (control).
	os.WriteFile(base, []byte("mortality:\n  table:\n    - {mort_table: GI, value: tables/gi.csv}\n    - {value: tables/other.csv}\n"), 0o644)
	doc, _, _, err = LoadMerged(child, keys)
	if err != nil {
		t.Fatal(err)
	}
	if v := doc.At("mortality.table").Items[0].Get("value").Str; v != "../a/tables/gi.csv" {
		t.Errorf("control: rule value = %q", v)
	}
	// A fallback that names a code must not appear as a separate file.
	os.WriteFile(base, []byte("mortality:\n  table: {from_inforce: mort_table, codes: {code.csv: tables/gi.csv, Blank: '  '}, default: code.csv}\n"), 0o644)
	bdoc, _, err := ParseFile(base)
	if err != nil {
		t.Fatal(err)
	}
	if ps := PathsAt(bdoc, keys, base); len(ps) != 1 || ps[0].Path != filepath.Join(root, "a", "tables", "gi.csv") {
		t.Errorf("PathsAt lists %v, want the one table a/tables/gi.csv", ps)
	}
}
