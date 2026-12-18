package assets

import (
	"os"
	"path/filepath"
	"testing"
)

// XL2a item 2: ReadsShippedTableK says when a run reads the shipped Table
// K: defaults or spreads on method vm20 with pbr_rating_table blank, at the
// top of a class's or strategy's file or under an overlay's replace,
// through extends.
func TestReadsShippedTableK(t *testing.T) {
	dir := t.TempDir()
	for _, c := range []struct {
		body string
		want bool
	}{
		{"defaults: {method: vm20, baseline_table: a.csv}\n", true},
		{"defaults: {method: VM20, pbr_rating_table: }\n", true},
		{"defaults: {method: vm20, pbr_rating_table: k.csv}\n", false},
		{"defaults: {method: haircut}\n", false},
		{"spreads: {method: vm20, table: f.csv}\n", true},
		{"spreads: {table: s.csv}\n", false},
		{"asset_overlay: x\nreplace:\n  spreads: {method: vm20, table: f.csv}\n", true},
		{"asset_overlay: x\nreplace:\n  defaults: {method: vm20, pbr_rating_table: k.csv}\n", false},
		{"extends: base.yaml\n", true}, // base.yaml: the first case
		{"", false},
	} {
		if err := os.WriteFile(filepath.Join(dir, "base.yaml"), []byte("defaults: {method: vm20}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(dir, "f.yaml")
		if err := os.WriteFile(p, []byte(c.body), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := ReadsShippedTableK(p); got != c.want {
			t.Errorf("%q: %v, want %v", c.body, got, c.want)
		}
	}
	if ReadsShippedTableK(filepath.Join(dir, "missing.yaml")) {
		t.Error("a missing file reads Table K")
	}
	if !ReadsShippedTableK("../testdata/audit2_s3/mini_asset_rules.yaml") {
		t.Error("the VM-20 asset rules fixture leaves pbr_rating_table blank: it reads the shipped Table K")
	}
}
