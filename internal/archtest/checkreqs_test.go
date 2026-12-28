package archtest

import (
	"os/exec"
	"testing"
)

// TestCheckRequirementsDeclared: every third-party package a check script imports is declared in
// check/requirements.txt, and every declared package is imported. tools/run_outputs.sh runs every
// check script, so a machine that installs check/requirements.txt can run them all; an undeclared
// import (numpy in check/_lib/ag35_convolution.py) failed independent_ag35.py on a runner that
// had only PyYAML. The scan is tools/check_requirements.py (Python's own ast and standard
// library list).
func TestCheckRequirementsDeclared(t *testing.T) {
	cmd := exec.Command("python3", "-I", "tools/check_requirements.py", ".")
	cmd.Dir = "../.."
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("check/requirements.txt does not match the check scripts' imports: %v\n%s", err, out)
	}
}
