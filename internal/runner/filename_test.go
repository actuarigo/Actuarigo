package runner

import (
	"path/filepath"
	"strings"
	"testing"
)

// Policy IDs become file names that stay in the output folder and never
// share a file.
func TestFileNameOf(t *testing.T) {
	long := strings.Repeat("x", 300)
	ids := []string{"../x", "a/b", "a_b", `a\b`, "CON", "con.txt", "Lpt9", "COM0", long, long + "y", "..", "", "A1_M50_G2", "名前"}
	dir := filepath.Join("out", "line")
	seen := map[string]string{}
	for _, id := range ids {
		name := fileNameOf(id)
		path := filepath.Join(dir, name+"_cashflows.csv")
		if rel, err := filepath.Rel(dir, path); err != nil || rel == ".." || strings.Contains(rel, string(filepath.Separator)) {
			t.Errorf("ID %q: file %s is not in the output folder", id, path)
		}
		if strings.ContainsAny(name, `/\:*?"<>|`) || len(name) > maxFileNameID+9 {
			t.Errorf("ID %q: unsafe name %q", id, name)
		}
		if other, ok := seen[name]; ok {
			t.Errorf("IDs %q and %q share the file name %q", id, other, name)
		}
		seen[name] = id
	}
	for id, want := range map[string]string{"A1_M50_G2": "A1_M50_G2", "COM0": "COM0", "": ""} {
		if got := fileNameOf(id); got != want {
			t.Errorf("ID %q: name %q, want it unchanged", id, got)
		}
	}
	for _, id := range []string{"CON", "con.txt", "Lpt9", "../x"} {
		if got := fileNameOf(id); !strings.Contains(got, "-") || len(got) != len(id)+9 {
			t.Errorf("ID %q: name %q, want the ID's hash appended", id, got)
		}
	}
}
