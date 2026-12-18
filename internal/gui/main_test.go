package gui

import (
	"fmt"
	"os"
	"testing"
)

// TestMain points the user's folders (HOME, XDG_CONFIG_HOME, AppData) at a
// temporary folder before any test runs, so a server built with no
// Options.ConfigDir keeps its preferences there, never in the user's own
// configuration folder (CL3 item 7, MF3 question 1). prefsPath refuses any
// other folder under go test, so a new test cannot bring the fault back.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "actuarigo-gui-test-home-")
	if err != nil {
		fmt.Fprintln(os.Stderr, "a temporary home folder:", err)
		os.Exit(1)
	}
	for _, k := range []string{"HOME", "XDG_CONFIG_HOME", "AppData", "USERPROFILE"} {
		os.Setenv(k, dir)
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// prefsPath under go test (CL3 item 7): a server with no ConfigDir keeps
// its preferences in the user's config folder only when that lies in the
// temporary folder (TestMain's home, or a test's own); a user's real
// folder is refused, so nothing is read from it or written to it.
func TestPrefsPathUnderTest(t *testing.T) {
	s := &Server{}
	if p := s.prefsPath(); p == "" || !inside(os.TempDir(), p) {
		t.Errorf("under TestMain's home: %q, want a file in the temporary folder", p)
	}
	real := "/Users/someone"
	if os.PathSeparator == '\\' {
		real = `C:\Users\someone`
	}
	for _, k := range []string{"HOME", "XDG_CONFIG_HOME", "AppData", "USERPROFILE"} {
		t.Setenv(k, real)
	}
	if p := s.prefsPath(); p != "" {
		t.Errorf("the user's own folder: %q, want refused", p)
	}
	s.prefs.Recent = []string{"/m/a/config/projection.yaml"}
	s.savePrefs() // writes nothing: no path
	if _, err := os.Stat(real); err == nil {
		t.Errorf("%s was made", real)
	}
	own := t.TempDir()
	if p, want := (&Server{configDir: own}).prefsPath(), own; !inside(want, p) {
		t.Errorf("Options.ConfigDir: %q, want under %s", p, want)
	}
}
