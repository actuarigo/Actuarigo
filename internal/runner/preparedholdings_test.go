package runner

import (
	"os"
	"path/filepath"
	"testing"
)

// A prepared segment's load is stale once a file it read is there with
// another size or modification time; a file gone since is not a change.
func TestPreparedEntryStale(t *testing.T) {
	path := filepath.Join(t.TempDir(), "holdings.csv")
	if err := os.WriteFile(path, []byte("id,par\na,100\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	st, ok := stampOf(path)
	if !ok {
		t.Fatal("no stamp")
	}
	e := &preparedEntry{files: map[string]fileStamp{path: st}}
	if e.stale() {
		t.Error("an unchanged file is stale")
	}
	if err := os.WriteFile(path, []byte("id,par\na,100\nb,200\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !e.stale() {
		t.Error("a rewritten file is not stale")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if e.stale() {
		t.Error("a file gone since the load is stale")
	}
}
