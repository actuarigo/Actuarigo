package yamlx

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestVersion(t *testing.T) {
	for _, c := range []struct {
		text string
		want int
		err  string
	}{
		{"a: 1\n", 1, ""},
		{"format_version: 1\na: 1\n", 1, ""},
		{"# head\nformat_version: 2   # the current shape\na: 1\n", 2, ""},
		{"format_version: 3\na: 1\n", 3, ""},
		{"format_version: 4\na: 1\n", 0, "newer than this version of actuarigo reads (3)"},
		{"format_version: two\n", 0, "must be a whole number"},
	} {
		got, err := Version([]byte(c.text))
		switch {
		case c.err != "" && (err == nil || !strings.Contains(err.Error(), c.err)):
			t.Errorf("%q: error %v, want %q", c.text, err, c.err)
		case c.err == "" && (err != nil || got != c.want):
			t.Errorf("%q: %d, %v; want %d", c.text, got, err, c.want)
		}
	}
}

// Load strips format_version and keeps every other line's number, so an
// error points where it did.
func TestLoadStripsVersion(t *testing.T) {
	dir := t.TempDir()
	var v struct {
		A int `yaml:"a"`
	}
	p := filepath.Join(dir, "f.yaml")
	os.WriteFile(p, []byte("format_version: 2\na: 4\n"), 0o644)
	if _, err := Load(p, &v); err != nil || v.A != 4 {
		t.Fatalf("%v %v", v, err)
	}
	os.WriteFile(p, []byte("format_version: 2\nb: 4\n"), 0o644)
	if _, err := Load(p, &v); err == nil || !strings.Contains(err.Error(), "[2:1]") {
		t.Fatalf("want an unknown key at line 2, got %v", err)
	}
	os.WriteFile(p, []byte("format_version: 9\na: 4\n"), 0o644)
	if _, err := Load(p, &v); err == nil || !strings.Contains(err.Error(), "newer") {
		t.Fatalf("want a too-new error, got %v", err)
	}
}

var testMoves = []Move{
	{"lapse_by_policy_year", "lapse.rates_by_policy_year"},
	{"lapse_scalar", "lapse.scalar"},
	{"dynamic_lapse", "lapse.dynamic"},
	{"av.fee", "av.contract.fee"},
	{"av.charge", "av.contract.charge"},
}

type movedFile struct {
	Lapse *struct {
		Rates   any `yaml:"rates_by_policy_year"`
		Scalar  any `yaml:"scalar"`
		Dynamic any `yaml:"dynamic"`
	} `yaml:"lapse"`
	RPU any `yaml:"rpu_election"`
	AV  *struct {
		Rate     any `yaml:"rate"`
		Contract *struct {
			Fee    any `yaml:"fee"`
			Charge any `yaml:"charge"`
		} `yaml:"contract"`
	} `yaml:"av"`
}

const oldText = `# A header.

lapse_by_policy_year: [0.1, 0.05]
# The scalar.
lapse_scalar:
  - {sex: male, value: 1.1}
  - {value: 1.0}
rpu_election: 0
av:
  rate: 0.03
  fee: 30          # a fee
  charge:
    - {plan: A, value: [0.07, 0.06]}
    - {value: [0.05]}
dynamic_lapse: {sensitivity: 2}
`

// A version 1 file reads its moved keys at their new place, with a warning
// each, and the upgraded text decodes to the same values.
func TestMovesReadAndRewrite(t *testing.T) {
	dir := t.TempDir()
	old := filepath.Join(dir, "old.yaml")
	os.WriteFile(old, []byte(oldText), 0o644)
	var a movedFile
	ld, err := LoadWith(old, Options{Moves: testMoves}, &a)
	if err != nil {
		t.Fatal(err)
	}
	if len(ld.Warnings) != 5 || !strings.Contains(ld.Warnings[0], "lapse_by_policy_year is deprecated: it is now lapse.rates_by_policy_year") {
		t.Errorf("warnings %q", ld.Warnings)
	}
	text, made, err := RewriteMoves([]byte(oldText), testMoves)
	if err != nil {
		t.Fatal(err)
	}
	if len(made) != 5 {
		t.Errorf("made %q", made)
	}
	text, _ = SetVersion(text, FormatVersion)
	if !strings.Contains(string(text), "# The scalar.") || !strings.Contains(string(text), "# a fee") {
		t.Errorf("comments lost:\n%s", text)
	}
	upg := filepath.Join(dir, "new.yaml")
	os.WriteFile(upg, text, 0o644)
	var b movedFile
	ld2, err := LoadWith(upg, Options{Moves: testMoves}, &b)
	if err != nil {
		t.Fatalf("%v\n%s", err, text)
	}
	if ld2.Version != FormatVersion || len(ld2.Warnings) != 0 {
		t.Errorf("version %d warnings %q", ld2.Version, ld2.Warnings)
	}
	if !reflect.DeepEqual(a, b) {
		t.Errorf("upgraded file reads differently:\n%+v\n%+v\n%s", a, b, text)
	}
	// Upgrading again changes nothing.
	again, made, err := RewriteMoves(text, testMoves)
	if err != nil || len(made) != 0 || string(again) != string(text) {
		t.Errorf("second upgrade changed the file: %v %q", err, made)
	}
	if v, _ := SetVersion(text, FormatVersion); string(v) != string(text) {
		t.Error("SetVersion is not idempotent")
	}
}

// A file with a key and its old name is an error.
func TestMoveBothNames(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "f.yaml")
	os.WriteFile(p, []byte("lapse_scalar: 1\nlapse:\n  scalar: 2\n"), 0o644)
	var a movedFile
	if _, err := LoadWith(p, Options{Moves: testMoves}, &a); err == nil || !strings.Contains(err.Error(), "give one of them") {
		t.Fatalf("got %v", err)
	}
}

// A version 2 child merges over a version 1 base: the base's keys move
// before the merge.
func TestMovesAcrossExtends(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "base.yaml"), []byte(oldText), 0o644)
	os.WriteFile(filepath.Join(dir, "child.yaml"), []byte("format_version: 2\nextends: base.yaml\nlapse:\n  scalar: 1.5\n"), 0o644)
	var a movedFile
	ld, err := LoadWith(filepath.Join(dir, "child.yaml"), Options{Moves: testMoves}, &a)
	if err != nil {
		t.Fatal(err)
	}
	if a.Lapse.Scalar != 1.5 || a.Lapse.Rates == nil || ld.Version != 2 {
		t.Errorf("%+v version %d", a.Lapse, ld.Version)
	}
}

// A block left empty by the moves goes, unless a moved key goes into it.
func TestRewriteEmptiedBlocks(t *testing.T) {
	moves := []Move{{"ul.lapse_x", "lapse.x"}, {"av.fee", "av.contract.fee"}}
	got, _, err := RewriteMoves([]byte("extends: b.yaml\nul:\n  lapse_x: [0.1]\nav:\n  fee: 3\n"), moves)
	if err != nil {
		t.Fatal(err)
	}
	want := "extends: b.yaml\nlapse:\n  x: [0.1]\nav:\n  contract:\n    fee: 3\n"
	if string(got) != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

// renameMoves rename a key in its own map, one value or each rule's of a
// list (a varying assumption), after a move that brings its block.
var renameMoves = []Move{
	{From: "av.mva", To: "av.contract.mva"},
	{From: "av.contract.mva.current_rate", To: "av.contract.mva.market_rate"},
	{From: "av.contract.mva[].value.current_rate", To: "av.contract.mva[].value.market_rate"},
}

type renamedFile struct {
	AV struct {
		Contract struct {
			MVA any `yaml:"mva"`
		} `yaml:"contract"`
	} `yaml:"av"`
}

// A renamed key reads at its new name with one warning, in one value, in
// each rule of a list (flow or block style) and under a block a move
// brings; the upgrade renames it on its line, keeping the rest of the line
// and the comments, to text that reads the same with no warning; a map
// with both names is an error; MoveMap renames it too.
func TestRenames(t *testing.T) {
	cases := map[string]struct{ old, want string }{
		"one value": {"av:\n  contract:\n    mva:   # the MVA\n      period: 12\n      current_rate: {rate: 0.04}  # J\n",
			"av:\n  contract:\n    mva:   # the MVA\n      period: 12\n      market_rate: {rate: 0.04}  # J\n"},
		"flow rules": {"av:\n  contract:\n    mva:\n      - {plan: A, value: {period: 12, current_rate: {rate: 0.04}}}\n      - {value: {current_rate: {tenor: 5y}}}\n",
			"av:\n  contract:\n    mva:\n      - {plan: A, value: {period: 12, market_rate: {rate: 0.04}}}\n      - {value: {market_rate: {tenor: 5y}}}\n"},
		"block rules": {"av:\n  contract:\n    mva:\n      - plan: A\n        value:\n          current_rate:\n            rate: 0.04\n",
			"av:\n  contract:\n    mva:\n      - plan: A\n        value:\n          market_rate:\n            rate: 0.04\n"},
		"moved block": {"av:\n  mva: {current_rate: {rate: 0.04}}\n", "av:\n  contract:\n    mva: {market_rate: {rate: 0.04}}\n"},
	}
	dir := t.TempDir()
	for name, c := range cases {
		old := filepath.Join(dir, "old.yaml")
		os.WriteFile(old, []byte(c.old), 0o644)
		var a renamedFile
		ld, err := LoadWith(old, Options{Moves: renameMoves}, &a)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !slices.ContainsFunc(ld.Warnings, func(w string) bool { return strings.Contains(w, "current_rate is deprecated: it is now") }) {
			t.Errorf("%s: warnings %q", name, ld.Warnings)
		}
		got, made, err := RewriteMoves([]byte(c.old), renameMoves)
		if err != nil || string(got) != c.want || len(made) == 0 {
			t.Errorf("%s: upgraded to\n%s(%v, %q), want\n%s", name, got, err, made, c.want)
			continue
		}
		upg := filepath.Join(dir, "new.yaml")
		os.WriteFile(upg, got, 0o644)
		var b renamedFile
		ld2, err := LoadWith(upg, Options{Moves: renameMoves}, &b)
		if err != nil || len(ld2.Warnings) != 0 || !reflect.DeepEqual(a, b) {
			t.Errorf("%s: upgraded file reads %+v (%v, %q), want %+v", name, b, err, ld2.Warnings, a)
		}
		if again, made, _ := RewriteMoves(got, renameMoves); string(again) != string(got) || len(made) != 0 {
			t.Errorf("%s: a second upgrade changed the file: %q", name, made)
		}
	}
	both := filepath.Join(dir, "both.yaml")
	os.WriteFile(both, []byte("av:\n  contract:\n    mva: {current_rate: {rate: 0.04}, market_rate: {rate: 0.05}}\n"), 0o644)
	var x renamedFile
	if _, err := LoadWith(both, Options{Moves: renameMoves}, &x); err == nil || !strings.Contains(err.Error(), "current_rate is the deprecated name of market_rate: give one of them") {
		t.Errorf("both names: %v", err)
	}
	m := map[string]any{"av": map[string]any{"contract": map[string]any{"mva": []any{map[string]any{"value": map[string]any{"current_rate": 0.04}}}}}}
	if made := MoveMap(m, renameMoves); len(made) != 1 || m["av"].(map[string]any)["contract"].(map[string]any)["mva"].([]any)[0].(map[string]any)["value"].(map[string]any)["market_rate"] != 0.04 {
		t.Errorf("MoveMap: %q, %v", made, m)
	}
}
