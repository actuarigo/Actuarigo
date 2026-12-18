package yamlx

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckDestination(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "Existing.yaml")
	if err := os.WriteFile(path, []byte("original"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Existing.yaml", "existing.YAML"} {
		if err := CheckDestination(os.ReadDir, os.Stat, filepath.Join(dir, name)); !errors.Is(err, fs.ErrExist) || !strings.Contains(err.Error(), "is already in use") {
			t.Errorf("destination %s: %v", name, err)
		}
	}
	future := filepath.Join(dir, "future", "Config.yaml")
	if err := CheckDestination(os.ReadDir, os.Stat, future); err != nil {
		t.Errorf("free destination: %v", err)
	}
	if err := CheckDestination(os.ReadDir, os.Stat, future, filepath.Join(dir, "future", "config.YAML")); !errors.Is(err, fs.ErrExist) {
		t.Errorf("reserved destination: %v", err)
	}
	denied := func(string) ([]fs.DirEntry, error) { return nil, fs.ErrPermission }
	if err := CheckDestination(denied, os.Stat, future); !errors.Is(err, fs.ErrPermission) {
		t.Errorf("unreadable folder: %v", err)
	}
}

func TestCheckDestinationAliasedParent(t *testing.T) {
	dir := t.TempDir()
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(dir, alias); err != nil {
		t.Skipf("symbolic links unavailable: %v", err)
	}
	path := filepath.Join(dir, "future", "Output.yaml")
	other := filepath.Join(alias, "future", "output.yaml")
	if err := CheckDestination(os.ReadDir, os.Stat, path, other); !errors.Is(err, fs.ErrExist) {
		t.Errorf("reserved destination through folder alias: %v", err)
	}
}

func TestCheckDestinationDistinctParents(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "Upper"), filepath.Join(dir, "UPPER")
	if err := os.Mkdir(a, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(b, 0o755); errors.Is(err, fs.ErrExist) {
		t.Skip("case-insensitive filesystem")
	} else if err != nil {
		t.Fatal(err)
	}
	if err := CheckDestination(os.ReadDir, os.Stat, filepath.Join(a, "output.yaml"), filepath.Join(b, "output.yaml")); err != nil {
		t.Errorf("independent destinations: %v", err)
	}
}

func TestCheckDestinationDanglingLink(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "dangling.yaml")
	if err := os.Symlink(filepath.Join(dir, "missing.yaml"), path); err != nil {
		t.Skipf("symbolic links unavailable: %v", err)
	}
	if err := CheckDestination(os.ReadDir, os.Stat, path); !errors.Is(err, fs.ErrExist) {
		t.Errorf("dangling link destination: %v", err)
	}
	if err := WriteNewFileAtomic(path, []byte("new"), 0o644); !errors.Is(err, fs.ErrExist) {
		t.Errorf("write over dangling link: %v", err)
	}
	if _, err := os.Readlink(path); err != nil {
		t.Errorf("link did not survive: %v", err)
	}
}

func TestWriteNewFileAtomic(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "name.yaml")
	if err := CheckDestination(os.ReadDir, os.Stat, path); err != nil {
		t.Fatal(err)
	}
	// The name is taken in between preflight and write.
	if err := WriteFileAtomic(path, []byte("original"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := WriteNewFileAtomic(path, []byte("replacement"), 0o644); !errors.Is(err, fs.ErrExist) {
		t.Errorf("write over existing file: %v", err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "original" {
		t.Errorf("existing file = %q, %v", got, err)
	}
	newPath := filepath.Join(dir, "other.yaml")
	restore := SetWriteFailureForTest()
	err := WriteNewFileAtomic(newPath, []byte("new"), 0o644)
	restore()
	if err == nil {
		t.Error("new write ignored injected failure")
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
		t.Fatalf("after refusing: files %v, %v", entries, err)
	}
	if err := WriteNewFileAtomic(newPath, []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(newPath); err != nil || string(got) != "new" {
		t.Errorf("new file = %q, %v", got, err)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 2 {
		t.Errorf("after creating: files %v, %v", entries, err)
	}
}

func TestSamePath(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.yaml"), filepath.Join(dir, "b.yaml")
	if !SamePath(os.Stat, a, dir+string(filepath.Separator)+"."+string(filepath.Separator)+"a.yaml") {
		t.Error("alternate spelling of missing file not recognized")
	}
	if SamePath(os.Stat, a, b) || SamePath(os.Stat, a, "") {
		t.Error("unrelated paths matched")
	}
	if err := os.WriteFile(a, []byte("original"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(a, b); err != nil {
		t.Fatal(err)
	}
	if !SamePath(os.Stat, a, b) {
		t.Error("hard link not recognized")
	}
}
