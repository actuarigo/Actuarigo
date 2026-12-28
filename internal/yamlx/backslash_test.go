package yamlx

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// backslashFiles writes files (relative, with /) under a new folder.
func backslashFiles(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for rel, text := range files {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// A saved relative path's \ separates folders on every system (ACT-386).
func TestSavedPathBackslash(t *testing.T) {
	dir := backslashFiles(t, map[string]string{"sub/dir/t.csv": "a", "sub/t.csv": "a", "t.csv": "a"})
	file := filepath.Join(dir, "sub", "f.yaml")
	for _, c := range []struct{ base, written, want string }{
		{dir, `sub\t.csv`, "sub/t.csv"},
		{dir, `sub\dir\t.csv`, "sub/dir/t.csv"},
		{dir, `sub\dir/t.csv`, "sub/dir/t.csv"},
		{dir, `.\sub\t.csv`, "sub/t.csv"},
		{filepath.Dir(file), `..\t.csv`, "t.csv"},
		{dir, `sub\missing.csv`, "sub/missing.csv"}, // named as read, for the error
		{dir, "sub/t.csv", "sub/t.csv"},
	} {
		want := filepath.Join(dir, filepath.FromSlash(c.want))
		if got := Resolve(c.base, c.written); got != want {
			t.Errorf("Resolve(%s) = %s, want %s", c.written, got, want)
		}
		if got := Rel(filepath.Join(c.base, "f.yaml"), c.written); got != want {
			t.Errorf("Rel(%s) = %s, want %s", c.written, got, want)
		}
	}
	for _, same := range []string{"", "none"} {
		if got := Resolve(dir, same); got != same {
			t.Errorf("Resolve(%q) = %q", same, got)
		}
	}
}

// Outside Windows a file whose name holds the \ is preferred, and a path
// written whole for Windows is left as it is.
func TestSavedPathBackslashElsewhere(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip(`\ cannot be in a file's name on Windows`)
	}
	dir := backslashFiles(t, map[string]string{"sub/t.csv": "folder", `sub\t.csv`: "name"})
	if got, want := Resolve(dir, `sub\t.csv`), dir+`/sub\t.csv`; got != want {
		t.Errorf("a file of that very name: %s, want %s", got, want)
	}
	for _, whole := range []string{`C:\models\t.csv`, `C:/models\t.csv`, `\\server\share\t.csv`} {
		if got, want := Resolve(dir, whole), filepath.Join(dir, whole); got != want {
			t.Errorf("Resolve(%s) = %s, want it as before, %s", whole, got, want)
		}
		// As extends rewrites a base's path into a child in another folder.
		if got, want := Resolve(dir, "base/"+whole), filepath.Join(dir, "base", whole); got != want {
			t.Errorf("Resolve(base/%s) = %s, want %s", whole, got, want)
		}
	}
	if got := Resolve(dir, `/m/sub\t.csv`); got != `/m/sub\t.csv` {
		t.Errorf("an absolute path was changed: %s", got)
	}
}

// extends: the base is found through a \, and the base's own paths are
// rewritten relative to the child (a code table's too).
func TestExtendsBackslash(t *testing.T) {
	dir := backslashFiles(t, map[string]string{
		"base/b.yaml":      "table: rates\\t.csv\nlist: {file: 'rates\\t.csv'}\n",
		"base/rates/t.csv": "x",
		"c.yaml":           "extends: base\\b.yaml\n",
	})
	doc, chain, _, err := LoadMerged(filepath.Join(dir, "c.yaml"), []string{"table", "list.file"})
	if err != nil {
		t.Fatal(err)
	}
	if len(chain) != 2 {
		t.Errorf("read %v, want two files", chain)
	}
	for _, n := range []*Node{doc.Get("table"), doc.Get("list").Get("file")} {
		if n.Str != "base/rates/t.csv" {
			t.Errorf("the base's path reads %s", n.Str)
		}
	}
}

// A file saved whole on Windows is not found elsewhere, as before, and the
// message says why; any other missing file's says only that.
func TestWindowsPathNotFoundWords(t *testing.T) {
	if filepath.Separator == '\\' {
		t.Skip("a drive's path is read on Windows")
	}
	for saved, windows := range map[string]bool{`C:\models\x.csv`: true, `D:/models/x.csv`: true, `\\server\share\x.csv`: true, `sub\x.csv`: false, "sub/x.csv": false, "a:b.csv": false} {
		_, err := Open(Rel(filepath.Join(t.TempDir(), "m.yaml"), saved))
		if !errors.Is(err, fs.ErrNotExist) || !strings.Contains(err.Error(), " cannot be found") {
			t.Fatalf("%s: %v", saved, err)
		}
		if got := strings.HasSuffix(err.Error(), "(its path is on a Windows computer: choose the file again)"); got != windows {
			t.Errorf("%s: %v", saved, err)
		}
	}
}
