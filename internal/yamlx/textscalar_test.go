package yamlx

import (
	"strings"
	"testing"
)

func TestTextScalar(t *testing.T) {
	for _, s := range []string{"Plan A", "1e3", "010", "08", ".5", "nan", "inf", "true", "null", "~",
		`a"b`, "a'b", "a: b", "a # b", "a,b", "a{b", " a", "a ", "", "a\\b\nc\td\re",
		"café 東京", "a\u2028b", "a\u0085b", "2026-01-01", "<<", "---", "...", "?", "a]", "name: [inject]"} {
		for name, write := range map[string]func(string) string{"plain if safe": TextScalar, "always quoted": QuoteTextScalar} {
			t.Run(name+"/"+s, func(t *testing.T) {
				emitted := write(s)
				if strings.ContainsAny(emitted, "\n\r") {
					t.Fatalf("emitted multiple lines: %q", emitted)
				}
				raw := []byte(emitted + ": " + emitted + " # comment\n")
				var blockKey map[any]any
				if _, err := Parse(raw, "model.yaml", &blockKey); err != nil || len(blockKey) != 1 || blockKey[s] != s {
					t.Fatalf("block key/value %q reads as %#v, err %v", emitted, blockKey, err)
				}
				raw = []byte("block:\n  - " + emitted + " # comment\nflow: {" + emitted + ": " + emitted + "}\n" +
					"list: [" + emitted + ", next]\n")
				var got struct {
					Block []any       `yaml:"block"`
					Flow  map[any]any `yaml:"flow"`
					List  []any       `yaml:"list"`
				}
				if _, err := Parse(raw, "model.yaml", &got); err != nil {
					t.Fatalf("cannot read %q: %v", emitted, err)
				}
				if len(got.Block) != 1 || got.Block[0] != s ||
					len(got.Flow) != 1 || got.Flow[s] != s || len(got.List) != 2 || got.List[0] != s || got.List[1] != "next" {
					t.Errorf("%q reads back as %#v, want %q in each context", emitted, got, s)
				}
			})
		}
	}
	for _, s := range []string{"Plan A", "monthly", "path/to/rate.csv"} {
		if got := TextScalar(s); got != s {
			t.Errorf("ordinary text %q emitted as %q", s, got)
		}
	}
}

func TestMarshalText(t *testing.T) {
	for _, s := range []string{"Plan A", "1e3", "010", "08", ".5", "nan", "inf", "true", "null", "~",
		`a"b`, "a'b", "a: b", "a # b", "a,b", "a{b", " a", "a ", "", "a\\b\nc\td\re",
		"café 東京", "a\u2028b", "a\u0085b", "2026-01-01", "<<", "---", "...", "name: [inject]"} {
		t.Run(s, func(t *testing.T) {
			raw, err := MarshalText(map[string]any{"test": map[string]any{s: []any{s, 35, true}}})
			if err != nil {
				t.Fatal(err)
			}
			var got struct {
				Test map[any][]any `yaml:"test"`
			}
			if _, err := Parse(raw, "model.yaml", &got); err != nil {
				t.Fatalf("%s: %v", raw, err)
			}
			if entries := got.Test[s]; len(got.Test) != 1 || len(entries) != 3 || entries[0] != s || entries[1] != uint64(35) || entries[2] != true {
				t.Errorf("%s reads as %#v", raw, got.Test)
			}
		})
	}
}

func TestCanonicalKeepsSafeKeySpelling(t *testing.T) {
	// Safe keys keep the canonical bytes that identify a merged basis,
	// even if the general writer would conservatively quote those words.
	const want = `bonus:
  on: 1
  Y: 2
  "a/b": 3
  "Plan A": 4
  "nan": 5
  "null": 6
  "true": 7
`
	node, err := ParseText([]byte(want), "bonus.yaml")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := node.Canonical()
	if string(raw) != want {
		t.Errorf("canonical bytes = %q, want %q", raw, want)
	}
	var got struct {
		Bonus map[any]any `yaml:"bonus"`
	}
	if _, err := Parse(raw, "bonus.yaml", &got); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"on", "Y", "a/b", "Plan A", "nan", "null", "true"} {
		if _, exists := got.Bonus[key]; !exists {
			t.Errorf("missing text key %q from %#v", key, got.Bonus)
		}
	}
}
