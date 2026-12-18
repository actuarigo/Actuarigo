package main

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// actuarigo-gui -version prints the build's stamp and exits 0, before it
// opens a window or a model (CL2a). The test runs this test binary again
// as the command (CL2A_VERSION set): under go test no commit is recorded.
func TestVersionFlag(t *testing.T) {
	if os.Getenv("CL2A_VERSION") == "1" {
		os.Args = []string{"actuarigo-gui", "-version"}
		main()
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestVersionFlag$", "-test.count=1")
	cmd.Env = append(os.Environ(), "CL2A_VERSION=1")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("actuarigo-gui -version: %v\n%s", err, out)
	}
	if first, _, _ := strings.Cut(string(out), "\n"); first != "actuarigo dev (rev unknown)" {
		t.Errorf("actuarigo-gui -version printed %q", out)
	}
}
