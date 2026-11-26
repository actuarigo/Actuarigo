package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The CLI on a blank model (MF3, D2): run from the model's folder with no
// -run and no flags, it loads the model (the canonical empty model, the
// fixture written from the GUI's emptyModelFile), says there is nothing
// to project, exits 0 and writes nothing. The test runs this test binary
// again in the model's folder as the command itself (MF3_CLI set): main
// with no arguments.
func TestMF3EmptyModelCLI(t *testing.T) {
	if os.Getenv("MF3_CLI") == "1" {
		os.Args = []string{"actuarigo"}
		main()
		return
	}
	raw, err := os.ReadFile(filepath.Join("..", "..", "testdata", "gui", "empty_model", "config", "projection.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	model := filepath.Join(t.TempDir(), "Blank")
	proj := filepath.Join(model, "config", "projection.yaml")
	if err := os.MkdirAll(filepath.Dir(proj), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(proj, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestMF3EmptyModelCLI$", "-test.count=1")
	cmd.Dir = model
	cmd.Env = append(os.Environ(), "MF3_CLI=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("the CLI on the blank model: %v\n%s", err, out)
	}
	if !strings.Contains(string(out), "there is nothing to project") || !strings.Contains(string(out), "no valuation date, no horizon") {
		t.Errorf("the CLI on the blank model says:\n%s", out)
	}
	if now, _ := os.ReadFile(proj); string(now) != string(raw) {
		t.Errorf("the CLI changed the model file:\n%s", now)
	}
	des, _ := os.ReadDir(model)
	if len(des) != 1 || des[0].Name() != "config" {
		t.Errorf("the model folder after the CLI holds %v", des)
	}
}
