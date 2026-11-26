package yamlx

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestKeyTypeError: a value of the wrong form names its key path in the
// file and what the key takes, never the Go types (A7 item 2).
func TestKeyTypeError(t *testing.T) {
	type inner struct {
		Mode  *string   `yaml:"mode"`
		Rate  *float64  `yaml:"rate"`
		Rates []float64 `yaml:"rates"`
	}
	type file struct {
		Block *inner `yaml:"block"`
		Items []struct {
			Rate *float64 `yaml:"rate"`
		} `yaml:"items"`
	}
	for text, want := range map[string]string{
		"block:\n  mode:\n    - {sex: male, value: a}\n    - {value: b}\n": "x.yaml:3: block.mode takes one value; it cannot vary by rule",
		"block:\n  rate: [0.1, 0.2]\n":                                     "x.yaml:2: block.rate takes one value (a number), not a list",
		"block:\n  rate: abc\n":                                            `x.yaml:2: block.rate takes a number, not "abc"`,
		"block:\n  rates: {a: 1}\n":                                        "x.yaml:2: block.rates takes a list, not a block of keys",
		"block: 3\n":                                                       "x.yaml:1: block takes a block of keys, not a number",
		"items:\n  - rate: [1]\n":                                          "x.yaml:2: items.rate takes one value (a number), not a list",
	} {
		dir := t.TempDir()
		p := filepath.Join(dir, "x.yaml")
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		var f file
		_, err := Load(p, &f)
		if err == nil || err.Error() != filepath.Join(dir, want) {
			t.Errorf("%q: error = %v, want %s", text, err, want)
		}
		// Through a merged tree (extends), the same message at the source line.
		base := filepath.Join(dir, "base.yaml")
		if err := os.WriteFile(base, []byte("{}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("extends: base.yaml\n"+text), 0o644); err != nil {
			t.Fatal(err)
		}
		f = file{}
		_, err = LoadWith(p, Options{}, &f)
		if err == nil {
			t.Errorf("%q under extends: no error", text)
		}
		if err != nil && !containsKeyMessage(err.Error(), want) {
			t.Errorf("%q under extends: error = %v, want the key message of %s", text, err, want)
		}
	}
}

// containsKeyMessage reports whether got carries want's message (after the
// file and line, which shift by the extends line).
func containsKeyMessage(got, want string) bool {
	_, msg, _ := cutAfterLine(want)
	_, gmsg, _ := cutAfterLine(got)
	return msg == gmsg
}

func cutAfterLine(s string) (string, string, bool) {
	for i := 0; i+1 < len(s); i++ {
		if s[i] == ':' && s[i+1] >= '0' && s[i+1] <= '9' {
			for j := i + 1; j < len(s); j++ {
				if s[j] == ':' {
					return s[:j], s[j+2:], true
				}
			}
		}
	}
	return "", s, false
}

// TestDecodeEveryError: a file's key errors are reported together, each at
// its line, not one per run (A7 item 4).
func TestDecodeEveryError(t *testing.T) {
	type file struct {
		A *float64 `yaml:"a"`
		B *struct {
			C *string `yaml:"c"`
		} `yaml:"b"`
		R []struct {
			Name string `yaml:"name"`
		} `yaml:"r"`
	}
	text := "a: [1]\nb:\n  c: x\n  typo: 1\nr:\n  - name: x\n    extra: 2\nother: 3\n"
	p := filepath.Join(t.TempDir(), "x.yaml")
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, load := range map[string]func() error{
		"plain": func() error { var f file; _, err := Load(p, &f); return err },
		"extended": func() error {
			child := filepath.Join(filepath.Dir(p), "child.yaml")
			if err := os.WriteFile(child, []byte("extends: x.yaml\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			var f file
			_, err := LoadWith(child, Options{}, &f)
			return err
		},
	} {
		err := load()
		if err == nil {
			t.Fatalf("%s: no error", name)
		}
		for _, want := range []string{"x.yaml:1: a takes one value", `x.yaml:4: b.typo: unknown field "typo"`, `x.yaml:7: r.extra: unknown field "extra"`, `x.yaml:8: other: unknown field "other"`} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("%s: error = %v, want %s", name, err, want)
			}
		}
	}
}

// TestDependents: a file that removes a key over its base removes the keys
// that go with it, unless it sets them itself (A7 item 8).
func TestDependents(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	write("base.yaml", "ul:\n  sg: [1]\n  freq: monthly\n  keep: 1\nlapse:\n  zero: [0.1]\n  scalar: 0.8\n")
	type file struct {
		UL    map[string]any `yaml:"ul"`
		Lapse map[string]any `yaml:"lapse"`
	}
	deps := []Dependent{{Key: "ul.sg", Keys: []string{"ul.freq", "lapse.zero", "lapse.scalar"}}}
	var f file
	if _, err := LoadWith(write("off.yaml", "extends: base.yaml\nul:\n  sg: ~\nlapse:\n  scalar: 0.9\n"), Options{Dependents: deps}, &f); err != nil {
		t.Fatal(err)
	}
	if _, ok := f.UL["freq"]; ok || f.UL["keep"] == nil || f.Lapse["zero"] != nil || f.Lapse["scalar"] != 0.9 {
		t.Errorf("merged = %+v", f)
	}
	f = file{}
	if _, err := LoadWith(write("on.yaml", "extends: base.yaml\nul:\n  keep: 2\n"), Options{Dependents: deps}, &f); err != nil || f.UL["freq"] != "monthly" {
		t.Errorf("without the ~: %+v, %v", f, err)
	}
}
