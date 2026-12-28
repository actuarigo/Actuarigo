package yamlx

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func writeText(t *testing.T, dir, name, text string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// A file loads the same with and without a leading UTF-8 byte-order mark
// (Windows Notepad's "UTF-8 with BOM"), whether it starts with a key, a
// comment or its version; its hash is of the bytes on disk, which Home's
// freshness compares.
func TestLoadDropsByteOrderMark(t *testing.T) {
	type file struct {
		Cells int `yaml:"cells"`
	}
	for _, text := range []string{"cells: 1\n", "# a note\ncells: 1\n", "format_version: 2\r\ncells: 1\r\n", "---\ncells: 1\n"} {
		dir := t.TempDir()
		for _, mark := range []string{"", bom} {
			p := writeText(t, dir, "f.yaml", mark+text)
			sum := sha256.Sum256([]byte(mark + text))
			want := hex.EncodeToString(sum[:])
			for name, load := range map[string]func(v any) (File, error){
				"Load":        func(v any) (File, error) { return Load(p, v) },
				"Parse":       func(v any) (File, error) { return Parse([]byte(mark+text), p, v) },
				"LoadExtends": func(v any) (File, error) { f, _, err := LoadExtends(p, nil, v); return f, err },
				"LoadWith":    func(v any) (File, error) { l, err := LoadWith(p, Options{}, v); return l.File, err },
			} {
				var v file
				f, err := load(&v)
				if err != nil || v.Cells != 1 {
					t.Errorf("%s of %q: %+v, %v", name, mark+text, v, err)
				} else if f.SHA256 != want || string(f.Raw) != text {
					t.Errorf("%s of %q: hash %s, want %s; text %q", name, mark+text, f.SHA256, want, f.Raw)
				}
			}
			if _, _, sha, err := LoadMerged(p, nil); err != nil || sha != want {
				t.Errorf("LoadMerged of %q: hash %s, want %s, %v", mark+text, sha, want, err)
			}
		}
	}
}

// Each file of an extends chain may start with the mark, the tree the same.
func TestExtendsDropsByteOrderMark(t *testing.T) {
	load := func(childMark, baseMark string) (map[string]any, string) {
		dir := t.TempDir()
		writeText(t, dir, "base.yaml", baseMark+"name: base\nrate: {scalar: 1, table: t.csv}\n")
		p := writeText(t, dir, "child.yaml", childMark+"extends: base.yaml\nrate: {scalar: 2}\n")
		var v map[string]any
		f, sources, err := LoadExtends(p, []string{"rate.table"}, &v)
		if err != nil || len(sources) != 2 {
			t.Fatalf("child %q, base %q: %v, %v", childMark, baseMark, sources, err)
		}
		return v, f.SHA256
	}
	want, sha := load("", "")
	for _, m := range [][2]string{{bom, ""}, {"", bom}, {bom, bom}} {
		if got, gotSHA := load(m[0], m[1]); !reflect.DeepEqual(got, want) || gotSHA != sha {
			t.Errorf("marks %q: %v, want %v", m, got, want)
		}
	}
}

// NaN is still found, at its line, in a file with the mark, and a mark
// anywhere but the start is data.
func TestByteOrderMarkChecks(t *testing.T) {
	p := writeText(t, t.TempDir(), "f.yaml", bom+"a: 1\nb: .nan\n")
	var v map[string]any
	if _, err := Load(p, &v); err == nil || !strings.Contains(err.Error(), "f.yaml:2: b = .nan") {
		t.Errorf("NaN: %v", err)
	}
	p = writeText(t, t.TempDir(), "f.yaml", "a: "+bom+"x\n")
	if _, err := Load(p, &v); err != nil || v["a"] != bom+"x" {
		t.Errorf("a mark inside: %q, %v", v["a"], err)
	}
}

// A UTF-16 or UTF-32 file fails in words about its encoding, not as YAML.
func TestUTF16IsRefusedPlainly(t *testing.T) {
	for name, raw := range map[string]string{
		"little endian": "\xff\xfec\x00:\x00 \x001\x00\n\x00",
		"big endian":    "\xfe\xff\x00c\x00:\x00 \x001\x00\n",
		"UTF-32":        "\xff\xfe\x00\x00c\x00\x00\x00",
		"UTF-32 big":    "\x00\x00\xfe\xff\x00\x00\x00c",
	} {
		p := writeText(t, t.TempDir(), "f.yaml", raw)
		var v map[string]any
		_, load := Load(p, &v)
		_, _, ext := LoadExtends(p, nil, &v)
		_, _, tree := ParseFile(p)
		_, parse := Parse([]byte(raw), p, &v)
		_, text := ParseText([]byte(raw), p)
		for how, err := range map[string]error{"Load": load, "LoadExtends": ext, "ParseFile": tree, "Parse": parse, "ParseText": text, "CheckFinite": CheckFinite([]byte(raw), p)} {
			if err == nil || !strings.Contains(err.Error(), "This file is not saved as UTF-8 text") || !strings.HasPrefix(err.Error(), p) || strings.Contains(err.Error(), "UTF-16") {
				t.Errorf("%s, %s: %v", name, how, err)
			}
		}
	}
}

// The readers of a file's bytes drop the mark themselves, so a caller that
// read the file with ReadFile need not.
func TestByteReadersDropByteOrderMark(t *testing.T) {
	raw := []byte(bom + "extends: base.yaml\na: 1\n")
	var v, w map[string]any
	if err := Unmarshal(raw, &v); err != nil || v[ExtendsKey] != "base.yaml" {
		t.Errorf("Unmarshal: %v, %v", v, err)
	}
	if err := NewDecoder(raw).Decode(&w); err != nil || !reflect.DeepEqual(v, w) {
		t.Errorf("NewDecoder: %v, %v", w, err)
	}
	if n, err := ParseText(raw, "f.yaml"); err != nil || n.Get(ExtendsKey) == nil {
		t.Errorf("ParseText: %v", err)
	}
	if !HasExtends(raw) {
		t.Error("HasExtends: false")
	}
	if err := CheckFinite([]byte(bom+"a: .nan\n"), "f.yaml"); err == nil {
		t.Error("CheckFinite missed .nan on the marked line")
	}
}

// Saving over a YAML file that starts with the mark keeps it, once; other
// files and new files are written as given.
func TestWriteFileAtomicKeepsByteOrderMark(t *testing.T) {
	dir := t.TempDir()
	for _, c := range []struct{ name, had, data, want string }{
		{"f.yaml", bom + "a: 1\n", "a: 2\n", bom + "a: 2\n"},
		{"f.yml", bom + "a: 1\n", bom + "a: 2\n", bom + "a: 2\n"},
		{"plain.yaml", "a: 1\n", "a: 2\n", "a: 2\n"},
		{"t.csv", bom + "a\n", "b\n", "b\n"},
	} {
		p := writeText(t, dir, c.name, c.had)
		if err := WriteFileAtomic(p, []byte(c.data), 0o644); err != nil {
			t.Fatal(err)
		}
		if got, _ := os.ReadFile(p); !bytes.Equal(got, []byte(c.want)) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	p := filepath.Join(dir, "new.yaml")
	if err := WriteFileAtomic(p, []byte("a: 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(p); string(got) != "a: 1\n" {
		t.Errorf("new file: %q", got)
	}
}
