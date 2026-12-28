package yamlx

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadStrict(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x.yaml")
	if err := os.WriteFile(p, []byte("a: 1\nb: 2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var v struct {
		A int `yaml:"a"`
	}
	_, err := Load(p, &v)
	if err == nil || !strings.Contains(err.Error(), p) || !strings.Contains(err.Error(), `unknown field "b"`) || !strings.Contains(err.Error(), "[2:1]") {
		t.Fatalf("error = %v, want the file, the unknown key and its line", err)
	}
	var w struct {
		A int `yaml:"a"`
		B int `yaml:"b"`
	}
	f, err := Load(p, &w)
	if err != nil || w.A != 1 || w.B != 2 || len(f.SHA256) != 64 {
		t.Fatalf("Load = %+v, %v (%+v)", f, err, w)
	}
}

func TestMissing(t *testing.T) {
	if got := Missing("x").Error(); got != `missing required key "x"` {
		t.Errorf("Missing = %s", got)
	}
	if got := Missing("x", "use [] for none").Error(); got != `missing required key "x" (use [] for none)` {
		t.Errorf("Missing with a hint = %s", got)
	}
}

func TestRel(t *testing.T) {
	for _, c := range []struct{ base, p, want string }{
		{"cfg/a.yaml", "b.csv", filepath.Join("cfg", "b.csv")},
		{"cfg/a.yaml", "../t/b.csv", filepath.Join("t", "b.csv")},
		{"cfg/a.yaml", "/abs/b.csv", "/abs/b.csv"},
		{"cfg/a.yaml", "", ""},
	} {
		if got := Rel(c.base, c.p); got != c.want {
			t.Errorf("Rel(%q, %q) = %q, want %q", c.base, c.p, got, c.want)
		}
	}
}

// A file with no document (empty, comments only, or format_version alone)
// loads as every key blank, through Load and LoadWith alike (AC1c): it was
// "EOF".
func TestLoadNoDocument(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{"empty": "", "comments": "# a comment\n\n# another\n", "version": "# a header\nformat_version: 3\n"} {
		p := filepath.Join(dir, name+".yaml")
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		var v struct {
			A *int `yaml:"a"`
		}
		if _, err := Load(p, &v); err != nil || v.A != nil {
			t.Errorf("%s: Load %v %v", name, err, v.A)
		}
		if _, err := LoadWith(p, Options{}, &v); err != nil || v.A != nil {
			t.Errorf("%s: LoadWith %v %v", name, err, v.A)
		}
	}
}

// A map keyed by a name or a number gives each key once: a second is
// refused, in a block or a flow map and however it is quoted, never read
// as the last one.
func TestMapKeyTwiceRefused(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a.yaml")
	for _, body := range []string{"m:\n  a: 1\n  a: 2\n", "m: {a: 1, a: 2}\n", "m:\n  a: 1\n  \"a\": 2\n", "m:\n  1: 1\n  \"1\": 2\n", "m: {a: 1}\nm: {b: 1}\n"} {
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		var v struct {
			M map[string]any `yaml:"m"`
		}
		if _, err := Load(p, &v); err == nil || !strings.Contains(err.Error(), "already defined") {
			t.Errorf("Load of %q: %v", body, err)
		}
		if _, _, err := LoadExtends(p, nil, &v); err == nil || !strings.Contains(err.Error(), "already defined") {
			t.Errorf("LoadExtends of %q: %v", body, err)
		}
		if err := Decode([]byte(body), &v); err == nil || !strings.Contains(err.Error(), "already defined") {
			t.Errorf("Decode of %q: %v", body, err)
		}
	}
}
