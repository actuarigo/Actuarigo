package tables_test

import (
	"bytes"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/tables"
)

// shippedOnDisk are the table files in this folder, by their path under
// tables/.
func shippedOnDisk(t *testing.T) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && strings.EqualFold(filepath.Ext(p), ".csv") {
			out = append(out, filepath.ToSlash(p))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// CL4a item 2: every shipped table has a name, a kind on the list and a
// source in its header lines, and no two have the same name.
func TestShippedTablesNamedAndTagged(t *testing.T) {
	files := shippedOnDisk(t)
	if len(files) != 24 {
		t.Errorf("%d shipped tables, want 24: %v", len(files), files)
	}
	names := map[string]string{}
	for _, f := range files {
		raw, err := os.ReadFile(filepath.FromSlash(f))
		if err != nil {
			t.Fatal(err)
		}
		m, err := yamlx.ReadTableMetadata(bytes.NewReader(raw))
		if err != nil {
			t.Errorf("%s: %v", f, err)
			continue
		}
		if m.Name == "" || m.Source == "" {
			t.Errorf("%s: name %q, source %q: a shipped table names both", f, m.Name, m.Source)
		}
		if m.Kind == "" || !slices.Contains(yamlx.TableKinds, m.Kind) || !bytes.Contains(raw, []byte("# kind: "+m.Kind+"\n")) {
			t.Errorf("%s: kind %q, want one of %v, written as it is", f, m.Kind, yamlx.TableKinds)
		}
		// XL1a: the six prescribed tables, and no other, say so.
		if _, err := fs.Stat(tables.Prescribed, f); (err == nil) != m.Prescribed || (m.Prescribed && !bytes.Contains(raw, []byte("\n# prescribed: yes\n"))) {
			t.Errorf("%s: prescribed %v; the six prescribed tables (tables.Prescribed) and no other carry \"# prescribed: yes\"", f, m.Prescribed)
		}
		if other, ok := names[m.Name]; ok {
			t.Errorf("%s and %s are both named %q", other, f, m.Name)
		}
		names[m.Name] = f
	}
}

// CL4a item 4: Library is every shipped table, byte for byte, and
// Prescribed's four files read the same bytes from both.
func TestLibraryIsTheShippedTables(t *testing.T) {
	var embedded []string
	if err := fs.WalkDir(tables.Library, ".", func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			embedded = append(embedded, p)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if disk := shippedOnDisk(t); !slices.Equal(embedded, disk) {
		t.Fatalf("Library holds %v, the folder %v", embedded, disk)
	}
	for _, p := range embedded {
		lib, _ := fs.ReadFile(tables.Library, p)
		raw, _ := os.ReadFile(filepath.FromSlash(p))
		if !bytes.Equal(lib, raw) {
			t.Errorf("%s: Library's bytes are not the file's", p)
		}
	}
	n := 0
	if err := fs.WalkDir(tables.Prescribed, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		n++
		pre, _ := fs.ReadFile(tables.Prescribed, p)
		lib, err := fs.ReadFile(tables.Library, p)
		if err != nil || !bytes.Equal(pre, lib) {
			t.Errorf("%s: Prescribed and Library differ (%v)", p, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if n != 6 || path.Base(tables.TableK) != "vm20_table_k.csv" {
		t.Errorf("Prescribed holds %d files", n)
	}
}
