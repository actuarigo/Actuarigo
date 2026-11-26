package gui

import (
	"os"
	"path/filepath"
	"testing"
)

// A GUI run whose run file names no store: stores its results (the LCF
// store, VB01_2a) in store/ beside the model file (decision D3), with or
// without valuations: every valuation of the model shares that store (EB2a
// §4), and a valuation file names none of its own.
func TestStoreFolder(t *testing.T) {
	_, td := searchServer(t)
	model := filepath.Join(td, "e2e_projection.yaml")
	if got, want := storeFolder(model), filepath.Join(td, "store"); got != want {
		t.Errorf("store %q, want %q (beside the model)", got, want)
	}
	raw, err := os.ReadFile(model)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(model, append([]byte("valuations: [{name: ebs, file: reporting/setup.yaml}]\n"), raw...), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(td, "reporting"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(td, "reporting", "setup.yaml"), []byte("closes: closes\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, want := storeFolder(model), filepath.Join(td, "store"); got != want {
		t.Errorf("store %q, want the model's %q", got, want)
	}
}
