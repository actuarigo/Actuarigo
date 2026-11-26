package gui

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestPurchaseSBACategorySchemaAndRoundTrip(t *testing.T) {
	for _, fixture := range []struct {
		kind       docKind
		root, file string
	}{{docStrategy, "../../testdata/examples_legacy/alm", "strategies/starter_fixed.yaml"}, {docAssets, "../../testdata/assets", "assets_mix.yaml"}} {
		t.Run(string(fixture.kind), func(t *testing.T) {
			schema := documentSchemas[fixture.kind]
			found := false
			for _, field := range schema.Fields {
				if field.Key != "templates" {
					continue
				}
				for _, item := range field.Item {
					if item.Key == "sba_category" {
						found = true
						if item.Kind != kindChoice || !slices.Equal(item.Options, sbaPurchaseCategoryOptions()) {
							t.Fatalf("category enum drift: %+v", item)
						}
					}
				}
			}
			if !found {
				t.Fatal("optional purchase category missing from document schema")
			}
			dir := t.TempDir()
			if err := os.CopyFS(dir, os.DirFS(fixture.root)); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, fixture.file)
			server := &Server{}
			original := apiGetDoc(t, server, fixture.kind, path, "")
			rows := original.Values["templates"].([]any)
			if rows[0].(map[string]any)["sba_category"] != nil {
				t.Fatal("blank category inferred")
			}
			rows[0].(map[string]any)["sba_category"] = "approval"
			if result := apiSaveDoc(t, server, reqFrom(original, "")); result["saved"] != true {
				t.Fatalf("explicit category save: %v", result)
			}
			opened := apiGetDoc(t, server, fixture.kind, path, "")
			values := opened.Values["templates"].([]any)
			if values[0].(map[string]any)["sba_category"] != "approval" || values[1].(map[string]any)["sba_category"] != nil {
				t.Fatalf("category lost or spread to untagged purchase: %v", values)
			}
			values[0].(map[string]any)["sba_category"] = nil
			if result := apiSaveDoc(t, server, reqFrom(opened, "")); result["saved"] != true {
				t.Fatalf("clear optional category: %v", result)
			}
			cleared := apiGetDoc(t, server, fixture.kind, path, "")
			if cleared.Values["templates"].([]any)[0].(map[string]any)["sba_category"] != nil {
				t.Fatal("cleared category inferred")
			}
		})
	}
}
