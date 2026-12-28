package yamlx

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A file with Windows (CRLF) line endings names its format_version as an
// LF file does: Version reads it, Load strips it (the strict decoder never
// sees it), and SetVersion keeps the file's line endings.
func TestFormatVersionLineEndings(t *testing.T) {
	for _, sep := range []string{"\n", "\r\n"} {
		for _, line := range []string{"format_version: 2", "format_version: 2   # the current shape"} {
			raw := "# head" + sep + line + sep + "a: 4" + sep
			if v, err := Version([]byte(raw)); err != nil || v != 2 {
				t.Errorf("%q: Version %d, %v; want 2", raw, v, err)
			}
			p := filepath.Join(t.TempDir(), "f.yaml")
			if err := os.WriteFile(p, []byte(raw), 0o644); err != nil {
				t.Fatal(err)
			}
			var v struct {
				A int `yaml:"a"`
			}
			if _, err := Load(p, &v); err != nil || v.A != 4 {
				t.Errorf("%q: Load %v, %v", raw, v, err)
			}
			got, err := SetVersion([]byte(raw), 3)
			if want := "# head" + sep + "format_version: 3" + sep + "a: 4" + sep; err != nil || string(got) != want {
				t.Errorf("%q: SetVersion %q, %v; want %q", raw, got, err, want)
			}
		}
		// An unknown key still errors at its own line.
		p := filepath.Join(t.TempDir(), "f.yaml")
		os.WriteFile(p, []byte("format_version: 2"+sep+"b: 4"+sep), 0o644)
		var v struct {
			A int `yaml:"a"`
		}
		if _, err := Load(p, &v); err == nil || !strings.Contains(err.Error(), "[2:1]") {
			t.Errorf("%q: want an unknown key at line 2, got %v", sep, err)
		}
		// A file without a version gets one in its own line endings, before
		// its first key or, with none, at its end.
		for raw, want := range map[string]string{
			"# head" + sep + sep + "a: 4" + sep: "# head" + sep + sep + "format_version: 3" + sep + sep + "a: 4" + sep,
			"# only a comment" + sep:            "# only a comment" + sep + "format_version: 3" + sep,
		} {
			got, err := SetVersion([]byte(raw), 3)
			if err != nil || string(got) != want {
				t.Errorf("%q: SetVersion %q, %v; want %q", raw, got, err, want)
			}
		}
	}
}
