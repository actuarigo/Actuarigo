package gui

import (
	"os"
	"path/filepath"
	"testing"
)

// LaunchRunFile takes the first folder whose config/run.yaml is a file: a
// config folder without one, or with a folder of that name, is not a model.
func TestLaunchRunFile(t *testing.T) {
	root := t.TempDir()
	none := filepath.Join(root, "none")
	os.MkdirAll(filepath.Join(none, "config"), 0o755)
	dirRun := filepath.Join(root, "dirrun")
	os.MkdirAll(filepath.Join(dirRun, "config", "run.yaml"), 0o755)
	model := filepath.Join(root, "model")
	os.MkdirAll(filepath.Join(model, "config"), 0o755)
	os.WriteFile(filepath.Join(model, "config", "run.yaml"), []byte("projection: projection.yaml\n"), 0o644)

	if got := LaunchRunFile([]string{none, dirRun}); got != "" {
		t.Errorf("no model: %q", got)
	}
	if got, want := LaunchRunFile([]string{none, dirRun, model}), filepath.Join(model, "config", "run.yaml"); got != want {
		t.Errorf("got %q, want %s", got, want)
	}
}
