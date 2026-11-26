package parquetcache

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

func TestBuildAllowsEditorToReplaceOpenSource(t *testing.T) {
	dir := t.TempDir()
	source, replacement := filepath.Join(dir, "input.csv"), filepath.Join(dir, "editor-save.csv")
	writeSource(t, source, "id\nold\n")
	writeSource(t, replacement, "id\nnew\n")
	var saveErr error
	var replaced bool
	// The open hook runs after the OS handle is acquired. Perform the save
	// while Build still holds that handle, before either hashing pass.
	restore := yamlx.SetOpenHook(func(path string) {
		if path == source && !replaced {
			replaced = true
			saveErr = os.Rename(replacement, source)
		}
	})
	defer restore()
	req := csvRequest(t, source)
	root := filepath.Join(dir, "cache")
	old, err := Build(context.Background(), root, req)
	if saveErr != nil {
		t.Fatalf("editor save blocked by conversion: %v", saveErr)
	}
	if err != nil {
		t.Fatal(err)
	}
	_, rows := readParquet(t, old.Path)
	if len(rows) != 1 || rows[0][0].String() != "old" {
		t.Fatalf("open source handle changed identity: %v", rows)
	}
	newer, err := Build(context.Background(), root, req)
	if err != nil {
		t.Fatal(err)
	}
	_, rows = readParquet(t, newer.Path)
	if newer.Key == old.Key || len(rows) != 1 || rows[0][0].String() != "new" {
		t.Fatalf("replacement was not picked up on the next load: %+v %v", newer, rows)
	}
}
