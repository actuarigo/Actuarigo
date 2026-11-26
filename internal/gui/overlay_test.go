package gui

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// The asset overlay has a schema for the generic document editor: its own
// keys, the asset keys it replaces under replace:, the cash keys; and the
// document check reads it through the overlay loader.
func TestAssetOverlaySchema(t *testing.T) {
	sch, err := schemaFor(docAssetOverlay)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"asset_overlay", "label", "forbid", "replace.defaults.by_rating", "replace.strategy", "replace.templates", "cash.borrowing_limit_pct"} {
		if !slices.ContainsFunc(sch.Fields, func(f assumptionField) bool { return f.Key == k }) {
			t.Errorf("no field %s", k)
		}
	}
	for _, f := range sch.Fields {
		if f.Key == "replace.inforce" || f.Key == "replace.valuation_date" {
			t.Errorf("field %s cannot be overridden", f.Key)
		}
	}
	dir := t.TempDir()
	p := filepath.Join(dir, "o.asset.yaml")
	if err := os.WriteFile(p, []byte("format_version: 1\nasset_overlay: x\nforbid: [borrowing]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := checkDoc(nil, docAssetOverlay, p); err != nil {
		t.Errorf("check: %v", err)
	}
	if err := os.WriteFile(p, []byte("format_version: 1\nasset_overlay: x\nreplace: {valuation_date: 2026-01-31}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := checkDoc(nil, docAssetOverlay, p); err == nil {
		t.Error("an overlay replacing valuation_date checked clean")
	}
}
