package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// actuarigo -version prints the build's stamp and exits 0 (CL2a). The test
// runs this test binary again as the command (CL2A_VERSION set): under go
// test no commit is recorded.
func TestVersionFlag(t *testing.T) {
	if os.Getenv("CL2A_VERSION") == "1" {
		os.Args = []string{"actuarigo", "-version"}
		main()
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestVersionFlag$", "-test.count=1")
	cmd.Env = append(os.Environ(), "CL2A_VERSION=1")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("actuarigo -version: %v\n%s", err, out)
	}
	if first, _, _ := strings.Cut(string(out), "\n"); first != "actuarigo dev (rev unknown)" {
		t.Errorf("actuarigo -version printed %q", out)
	}
}

// A model that lists a valuation: the first line the command prints is
// the build's stamp, and the reporting note follows it (CL2a, P13). The
// test runs this test binary again as the command (CL2A_REPORTING set),
// in the blank model's folder with valuations: added.
func TestStampFirstWithValuations(t *testing.T) {
	if os.Getenv("CL2A_REPORTING") == "1" {
		os.Args = []string{"actuarigo"}
		main()
		return
	}
	model := t.TempDir()
	cfg := filepath.Join(model, "config")
	if err := os.MkdirAll(cfg, 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(cfg, "valuation.yaml"), []byte("format_version: 1\n"), 0o644)
	os.WriteFile(filepath.Join(cfg, "projection.yaml"), []byte("format_version: 2\nvaluations: [{name: v, file: valuation.yaml}]\nlines_of_business: []\n"), 0o644)
	cmd := exec.Command(os.Args[0], "-test.run=^TestStampFirstWithValuations$", "-test.count=1")
	cmd.Dir = model
	cmd.Env = append(os.Environ(), "CL2A_REPORTING=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("the CLI on a model with valuations: %v\n%s", err, out)
	}
	lines := strings.SplitN(string(out), "\n", 3)
	if len(lines) < 3 || !strings.HasPrefix(lines[0], "actuarigo dev (rev unknown), started ") || lines[1] != "Reporting is on for this model (valuations v); projections ignore it." {
		t.Errorf("the CLI printed:\n%s", out)
	}
}
