package main

import (
	"bytes"
	"debug/pe"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The release gate checks main.version directly in the Windows executable.
// Build a probe with trimming disabled in GOFLAGS to ensure the packaging
// command itself both hides local paths and keeps the linked string.
func TestWindowsPackageRecordsVersionWhenTrimmed(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a program")
	}
	script, err := os.ReadFile(filepath.Join("..", "..", "tools", "package_beta.sh"))
	if err != nil {
		t.Fatal(err)
	}
	line := ""
	for _, l := range strings.Split(string(script), "\n") {
		if strings.Contains(l, "GOOS=windows") && strings.Contains(l, " go build") {
			line = l
		}
	}
	if line == "" {
		t.Fatal("package_beta.sh has no Windows go build line")
	}
	trim := regexp.MustCompile(`-trimpath(=\w+)?`).FindString(line)

	dir := t.TempDir()
	write := func(name, text string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module trimprobe\n\ngo 1.21\n")
	write("main.go", "package main\n\nvar version string\n\nfunc main() { println(version) }\n")
	exe := filepath.Join(dir, "probe.exe")
	args := []string{"build"}
	if trim != "" {
		args = append(args, trim)
	}
	args = append(args, "-ldflags", "-X main.version=9.9.9", "-o", exe, ".")
	build := exec.Command("go", args...)
	build.Dir = dir
	build.Env = append(os.Environ(), "GOFLAGS=-trimpath=false", "GOOS=windows", "GOARCH=amd64", "CGO_ENABLED=0", "GOWORK=off")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	info, err := exec.Command("go", "version", "-m", exe).CombinedOutput()
	if err != nil {
		t.Fatalf("go version -m: %v\n%s", err, info)
	}
	if !strings.Contains(string(info), "-trimpath=true") {
		t.Fatalf("package must trim paths: %s", info)
	}
	data, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(data, []byte(dir)) || bytes.Contains(data, []byte(filepath.ToSlash(dir))) {
		t.Fatal("probe includes its local build directory")
	}
	f, err := pe.Open(exe)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for _, sym := range f.Symbols {
		if sym.Name == "main.version.str" && sym.SectionNumber > 0 {
			section := f.Sections[sym.SectionNumber-1]
			version := make([]byte, len("9.9.9")+1)
			if _, err := section.ReadAt(version, int64(sym.Value)); err != nil {
				t.Fatal(err)
			}
			if string(version) != "9.9.9\x00" {
				t.Fatalf("linked version %q", version)
			}
			return
		}
	}
	t.Fatal("missing linked main.version.str")
}
