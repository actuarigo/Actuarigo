package reinsurance

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// Parse reads a file's text as Load reads the file: every testdata treaty
// file gives the same treaties either way, and a text in error the same
// message.
func TestParseIsLoad(t *testing.T) {
	paths, _ := filepath.Glob("../testdata/reinsurance_*.yaml")
	if len(paths) < 5 {
		t.Fatalf("only %d treaty files", len(paths))
	}
	for _, p := range paths {
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		loaded, lerr := Load(p)
		parsed, perr := Parse(raw, p)
		if (lerr == nil) != (perr == nil) || lerr != nil && lerr.Error() != perr.Error() {
			t.Errorf("%s: Load %v, Parse %v", p, lerr, perr)
			continue
		}
		if !reflect.DeepEqual(loaded, parsed) {
			t.Errorf("%s: Parse gives other treaties than Load", p)
		}
	}
	dir := t.TempDir()
	p := filepath.Join(dir, "reinsurance.yaml")
	bad := "treaties:\n  - name: a\n    form: yrt\n    quota_share: 0.5\n    rates: {table: yrt.csv, scalar: 1}\n    colour: red\n"
	os.WriteFile(p, []byte(bad), 0o644)
	_, lerr := Load(p)
	_, perr := Parse([]byte(bad), p)
	if lerr == nil || perr == nil || lerr.Error() != perr.Error() || !strings.Contains(perr.Error(), "colour") {
		t.Errorf("an unknown key: Load %v, Parse %v", lerr, perr)
	}
}
