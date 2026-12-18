package runner

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/projection"
)

// testRunClock is the runner tests' clock for a run's record (runClock);
// testRunTime is it as the run files write it.
var testRunClock = time.Date(2026, 11, 26, 9, 30, 0, 0, time.UTC)

const testRunTime = "2026-11-26T09:30:00Z"

// TestMain fails the package if its tests created or removed anything under
// testdata/, even a file removed again in t.Cleanup: other packages (the GUI's
// copyTree) read that tree in parallel, so temporary files belong in
// t.TempDir(). Creating or removing a file moves its folder's mtime.
//
// Every run also checks the written-set flags (projection.SetVerifyWrittenSets),
// and that its run_inputs.csv lists exactly the files it opened (verifyInputs).
func TestMain(m *testing.M) {
	if code, ok := withoutFMA(); ok {
		os.Exit(code)
	}
	projection.SetVerifyWrittenSets(true)
	verifyInputs = true
	// A run's record of when it ran reads the tests' clock: the files a
	// run writes do not depend on the time (CL2a).
	runClock = func() time.Time { return testRunClock }
	before, err := testdataDirTimes()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	code := m.Run()
	after, err := testdataDirTimes()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	for dir, t := range after {
		if b, ok := before[dir]; !ok || !b.Equal(t) {
			fmt.Fprintf(os.Stderr, "FAIL: tests wrote under %s; write temporary files to t.TempDir()\n", dir)
			code = 1
		}
	}
	for dir := range before {
		if _, ok := after[dir]; !ok {
			fmt.Fprintf(os.Stderr, "FAIL: tests removed %s\n", dir)
			code = 1
		}
	}
	os.Exit(code)
}

// withoutFMA runs this test binary again with GODEBUG=cpu.fma=off on amd64
// and reports the run's exit code, and false when there is nothing to do
// (not amd64, or this is that run). On amd64 math.Exp takes an FMA path
// when the CPU has FMA (most x86 machines) and not when it does not (Rosetta
// on Apple silicon), which moves last digits; this package's byte-exact
// pins (SPEC_G1) are recorded without it, so they hold on every amd64 CPU.
// Native arm64 is untouched: it is compared at a tolerance.
func withoutFMA() (int, bool) {
	const off = "cpu.fma=off"
	godebug := os.Getenv("GODEBUG")
	if runtime.GOARCH != "amd64" || strings.Contains(godebug, off) {
		return 0, false
	}
	if godebug != "" {
		godebug += ","
	}
	cmd := exec.Command(os.Args[0], os.Args[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	cmd.Env = append(os.Environ(), "GODEBUG="+godebug+off)
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return exit.ExitCode(), true
		}
		fmt.Fprintln(os.Stderr, err)
		return 1, true
	}
	return 0, true
}

// testdataDirTimes is the modification time of every folder under testdata/.
func testdataDirTimes() (map[string]time.Time, error) {
	times := map[string]time.Time{}
	err := filepath.WalkDir("../../testdata", func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		times[p] = info.ModTime()
		return nil
	})
	return times, err
}
