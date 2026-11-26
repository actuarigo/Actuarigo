package yamlx

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseFinite(t *testing.T) {
	for _, s := range []string{"NaN", "nan", "+Inf", "-inf", "Infinity", "-INFINITY"} {
		if _, err := ParseFinite(s); !errors.Is(err, ErrNotFinite) {
			t.Errorf("%s: error %v, want ErrNotFinite", s, err)
		}
	}
	if _, err := ParseFinite("1e400"); err == nil || errors.Is(err, ErrNotFinite) {
		t.Errorf("1e400: error %v, want the range error", err)
	}
	if _, err := ParseFinite(" 1"); err == nil {
		t.Error(`" 1" parsed: ParseFinite must not trim`)
	}
	if x, err := ParseFinite("-0.25"); err != nil || x != -0.25 {
		t.Errorf("-0.25: %v, %v", x, err)
	}
}

func TestCheckFinite(t *testing.T) {
	const doc = `a: 1
b:
  c: .nan
  d: [1, -.Inf]
  e:
    - {k: x, value: nan}
  f: "inf"
  g: 'NaN'
  name: infinity_plan
`
	err := CheckFinite([]byte(doc), "f.yaml")
	if err == nil {
		t.Fatal("no error")
	}
	msg := err.Error()
	for _, want := range []string{
		"f.yaml:3: b.c = .nan is not a finite number",
		"f.yaml:4: b.d[1] = -.Inf is not a finite number",
		"f.yaml:6: b.e[0].value = nan is not a finite number (quote it if it is a name)",
	} {
		if !strings.Contains(msg, want) {
			t.Errorf("error %q does not have %q", msg, want)
		}
	}
	if strings.Count(msg, "\n") != 2 {
		t.Errorf("error %q: want three lines (quoted strings and names are text)", msg)
	}
	if err := CheckFinite([]byte("a: 1\nb: [1.5, 2]\nc: x\n"), "f.yaml"); err != nil {
		t.Error(err)
	}
}

// Load and LoadExtends scan before decoding: an extends child's error is at
// the child's line.
func TestLoadRejectsNonFinite(t *testing.T) {
	dir := t.TempDir()
	base := filepath.Join(dir, "base.yaml")
	child := filepath.Join(dir, "child.yaml")
	os.WriteFile(base, []byte("x: 1\ny: 2\n"), 0o644)
	os.WriteFile(child, []byte("extends: base.yaml\n\ny: .inf\n"), 0o644)
	var v struct{ X, Y float64 }
	if _, err := Load(base, &v); err != nil {
		t.Fatal(err)
	}
	if _, _, err := LoadExtends(child, nil, &v); err == nil || !strings.Contains(err.Error(), child+":3: y = .inf is not a finite number") {
		t.Errorf("extends: error %v", err)
	}
	os.WriteFile(base, []byte("x: NaN\n"), 0o644)
	if _, err := Load(base, &v); err == nil || !strings.Contains(err.Error(), base+":1: x = NaN is not a finite number") {
		t.Errorf("load: error %v", err)
	}
}

// A failed write leaves the file as it was and no temp file.
func TestWriteFileAtomic(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.yaml")
	if err := WriteFileAtomic(p, []byte("x: 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(p); fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v, want 0600", fi.Mode().Perm())
	}
	restore := SetWriteFailureForTest()
	err := WriteFileAtomic(p, []byte("x: 2\n"), 0o600)
	restore()
	if err == nil {
		t.Fatal("no error from the injected failure")
	}
	if raw, _ := os.ReadFile(p); string(raw) != "x: 1\n" {
		t.Errorf("after a failed write the file is %q", raw)
	}
	if des, _ := os.ReadDir(dir); len(des) != 1 {
		t.Errorf("files left: %v", des)
	}
	if err := WriteFileAtomic(p, []byte("x: 3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(p); string(raw) != "x: 3\n" {
		t.Errorf("the file is %q", raw)
	}
}
