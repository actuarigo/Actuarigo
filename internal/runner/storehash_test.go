package runner

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/actuarigo/actuarigo/internal/store"
)

// The blob store's hash is run_inputs.csv's hash for the same file
// (VB01_1b): store.PutFile and fileSHA256 spell it the same way.
func TestStoreHashMatchesRunInputsHash(t *testing.T) {
	p := filepath.Join(t.TempDir(), "fixture.csv")
	if err := os.WriteFile(p, []byte("id,age\n1,40\n2,55\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	want, err := fileSHA256(p)
	if err != nil {
		t.Fatal(err)
	}
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.PutFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Fatalf("store hash %s, run_inputs hash %s", got, want)
	}
}
