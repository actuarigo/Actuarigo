package yamlx

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOpenSharedAllowsSaveOverWhileReading(t *testing.T) {
	dir := t.TempDir()
	source, replacement := filepath.Join(dir, "input.csv"), filepath.Join(dir, "replacement.csv")
	if err := os.WriteFile(source, []byte("old contents"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(replacement, []byte("new contents"), 0o600); err != nil {
		t.Fatal(err)
	}
	var openedPaths []string
	restore := SetOpenHook(func(path string) { openedPaths = append(openedPaths, path) })
	defer restore()
	f, err := OpenShared(source)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.Write([]byte("not allowed")); err == nil {
		t.Fatal("background source handle permits writes")
	}
	if len(openedPaths) != 1 || openedPaths[0] != source {
		t.Fatalf("input tracking: %v", openedPaths)
	}
	// Match an editor's save-to-temp-and-rename, keeping the read handle open.
	// This fails on Windows if OpenShared regresses to os.Open.
	if err := os.Rename(replacement, source); err != nil {
		t.Fatalf("save over an input being read: %v", err)
	}
	old, err := io.ReadAll(f)
	if err != nil || string(old) != "old contents" {
		t.Fatalf("existing handle: %q, %v", old, err)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	old, err = io.ReadAll(f)
	if err != nil || string(old) != "old contents" {
		t.Fatalf("second pass: %q, %v", old, err)
	}
	current, err := os.ReadFile(source)
	if err != nil || string(current) != "new contents" {
		t.Fatalf("saved source: %q, %v", current, err)
	}
	if err := os.Remove(source); err != nil {
		t.Fatalf("delete while old handle remains open: %v", err)
	}
}

func TestOpenSharedLongUnicodePath(t *testing.T) {
	dir := t.TempDir()
	for i := 0; i < 8; i++ {
		dir = filepath.Join(dir, strings.Repeat("segment", 5))
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "inforce-保单.csv")
	if err := os.WriteFile(path, []byte("data"), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := OpenShared(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	got, err := io.ReadAll(f)
	if err != nil || string(got) != "data" {
		t.Fatalf("long Unicode path: %q, %v", got, err)
	}
}

func TestOpenSharedErrorsPreservePath(t *testing.T) {
	for _, path := range []string{"", filepath.Join(t.TempDir(), "missing.csv"), "bad\x00path"} {
		f, err := OpenShared(path)
		if f != nil {
			f.Close()
			t.Fatal("invalid input opened")
		}
		var pathErr *os.PathError
		if !errors.As(err, &pathErr) || pathErr.Path != path || pathErr.Op != "open" {
			t.Fatalf("%q: %v", path, err)
		}
	}
}
