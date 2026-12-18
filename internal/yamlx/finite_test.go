package yamlx

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"reflect"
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

func TestYAMLNumber(t *testing.T) {
	for _, c := range []struct {
		in   any
		want float64
	}{{1.5, 1.5}, {3, 3}, {int64(-4), -4}, {uint64(7), 7}, {0.0, 0},
		// Exponent form with no point: text to the YAML reader, a number to YAML 1.2.
		{"3e+07", 30_000_000}, {"3e7", 30_000_000}, {"1E-7", 1e-7}, {"-2e+3", -2000}, {"+15e11", 1.5e12}} {
		if got, ok := YAMLNumber(c.in); !ok || got != c.want {
			t.Errorf("YAMLNumber(%T %v) = %v, %v; want %v, true", c.in, c.in, got, ok, c.want)
		}
	}
	for _, in := range []any{math.NaN(), math.Inf(1), math.Inf(-1), "1.5", "", nil, true, []any{1.0}, float32(1),
		"30,000,000", "3e", "e7", "3e+", "3.0e+07x", " 3e7", "3e7 ", "0x1p3", "1e400", "3e+07%"} {
		if _, ok := YAMLNumber(in); ok {
			t.Errorf("YAMLNumber(%T %v) accepted", in, in)
		}
	}
}

func TestTaggedNumbersAreValidated(t *testing.T) {
	for _, tc := range []struct{ value, message string }{
		{"!!int 'broken'", "not a whole number"},
		{"!!int 1.25", "not a whole number"},
		{"!!int", "not a whole number"},
		{"!!int 18446744073709551616", "not a whole number"},
		{"!!float 'broken'", "not a number"},
		{"!!float '.nan'", "not a finite number"},
		{"!!float '+Inf'", "not a finite number"},
		{"!!float '1e400'", "not a finite number"},
	} {
		t.Run(tc.value, func(t *testing.T) {
			const path = "scenario settings.yaml"
			raw := []byte("settings:\n  initial_rate: " + tc.value + "\n")
			var v map[string]any
			_, err := Parse(raw, path, &v)
			if err == nil || !strings.Contains(err.Error(), path+":2:") ||
				!strings.Contains(err.Error(), "initial rate") || !strings.Contains(err.Error(), tc.message) {
				t.Errorf("decoded %v, got error %v, want file, line, plain setting label and %q", v, err, tc.message)
			}
		})
	}
}

func TestValidTaggedNumbersReadWithoutLosingPrecision(t *testing.T) {
	var settings map[string]any
	_, err := Parse([]byte(`unsigned: !!int 18446744073709551615
padded: !!int 019
octal: !!int 0o10
rate: !!float '0.025'
anchor: &initial 0.125
alias: !!float *initial
`), "scenario settings.yaml", &settings)
	if err != nil {
		t.Fatal(err)
	}
	if settings["unsigned"] != uint64(18446744073709551615) ||
		settings["padded"] != uint64(19) || settings["octal"] != uint64(8) ||
		settings["rate"] != 0.025 || settings["alias"] != 0.125 {
		t.Fatalf("tagged settings changed: %#v", settings)
	}
}

func TestDecodeKeepsPaddedDecimalAcrossAnchors(t *testing.T) {
	const src = "a: &a 019\nb: *a\nc: [008, +020, -010, 0o10]\nd: !!int 010\n"
	var settings map[string]any
	if err := Decode([]byte(src), &settings); err != nil {
		t.Fatal(err)
	}
	if settings["a"] != uint64(19) || settings["b"] != uint64(19) || settings["d"] != uint64(10) ||
		!reflect.DeepEqual(settings["c"], []any{uint64(8), uint64(20), int64(-10), uint64(8)}) {
		t.Fatalf("padded settings changed: %#v", settings)
	}
}

func TestTaggedCollectionIsRejectedAsSyntax(t *testing.T) {
	var settings map[string]any
	raw := []byte("initial_rate: !!float {value: 1}\n")
	if _, err := Parse(raw, "scenario settings.yaml", &settings); err == nil || !strings.Contains(err.Error(), "scenario settings.yaml") {
		t.Fatalf("wanted file syntax error for a collection tagged as a number, got %v", err)
	}
}

func TestValidNumericTagWrappers(t *testing.T) {
	const src = `literal_float: !!float |-
  0.25
literal_int: !!int |-
  10
anchored_int: !!int &count 010
aliased_int: *count
anchored_float: !!float &rate 0.25
tagged_alias: !!float *rate
tagged_text: !!float !!str .5
`
	var settings map[string]any
	if _, err := Parse([]byte(src), "scenario settings.yaml", &settings); err != nil {
		t.Fatal(err)
	}
	for k, want := range map[string]any{
		"literal_float": 0.25, "literal_int": uint64(10), "anchored_int": uint64(10),
		"aliased_int": uint64(10), "anchored_float": 0.25, "tagged_alias": 0.25, "tagged_text": 0.5,
	} {
		if got := settings[k]; got != want {
			t.Errorf("%s = %#v, want %#v", k, got, want)
		}
	}
}

func TestPaddedDecimalInCRLF(t *testing.T) {
	const src = "count: 010\r\nitems: [019, 0o10]\r\n"
	var settings struct {
		Count int
		Items []int
	}
	if _, err := Parse([]byte(src), "settings.yaml", &settings); err != nil {
		t.Fatal(err)
	}
	if settings.Count != 10 || !reflect.DeepEqual(settings.Items, []int{19, 8}) {
		t.Fatalf("settings changed: %+v", settings)
	}
}

type rawNumber float64

func (n *rawNumber) UnmarshalYAML(raw []byte) error {
	return Decode(raw, (*float64)(n))
}

func TestValidTagWrappersReachRawCustomDecoders(t *testing.T) {
	const src = `nested: !!float !!str 0.25
literal: !!float |-
  0.125
anchored: !!float &amount 0.5
aliased: !!float *amount
`
	var settings struct{ Nested, Literal, Anchored, Aliased rawNumber }
	if _, err := Parse([]byte(src), "settings.yaml", &settings); err != nil {
		t.Fatal(err)
	}
	if settings.Nested != 0.25 || settings.Literal != 0.125 || settings.Anchored != 0.5 || settings.Aliased != 0.5 {
		t.Fatalf("custom numeric decode changed: %+v", settings)
	}
}
