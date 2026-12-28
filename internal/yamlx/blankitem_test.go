package yamlx

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type blankDoc struct {
	Name  string                 `yaml:"name"`
	Rates []float64              `yaml:"rates"`
	Ages  []int                  `yaml:"ages"`
	Pairs [][2]float64           `yaml:"pairs"`
	Words []string               `yaml:"words"`
	Items []blankPart            `yaml:"items"`
	By    map[string][]float64   `yaml:"by"`
	Ptrs  []*float64             `yaml:"ptrs"`
	Rule  map[string]interface{} `yaml:"rule"`
}

type blankPart struct {
	Rates []float64 `yaml:"rates"`
}

// A blank inside a list of numbers is an error at its key and place, however
// it is written; a blank list, an empty one, and blanks elsewhere are not.
func TestBlankInListOfNumbers(t *testing.T) {
	const say = " in the list is blank: give a number (0 for none)"
	for _, c := range []struct{ text, want string }{
		{"rates: [0.1, ~, 0.05]", ":1: rates: number 2" + say},
		{"rates: [0.1, null]", ":1: rates: number 2" + say},
		{"rates: [~]", ":1: rates: number 1" + say},
		{"name: a\nrates:\n  - 0.1\n  -\n  - 0.05", ":4: rates: number 2" + say},
		{"name: a\nrates:\n  - 0.1\n  - # nothing yet\n", ":4: rates: number 2" + say},
		{"rates:\r\n  - 0.1\r\n  -\r\n", ":3: rates: number 2" + say},
		{"ages: [30, ~]", ":1: ages: number 2" + say},
		{"pairs: [[1, 2], [3, ~]]", ":1: pairs: number 2 of item 2" + say},
		{"items: [{rates: [1]}, {rates: [1, ~]}]", ":1: items.rates: item 2: number 2" + say},
		{"rates:\n  - 1\n  -", ":3: rates: number 2" + say},
		{"name: &x ~\nrates: [1, *x]", ":2: rates: number 2" + say},
		{"name: &x\nrates: [1, *x]", ":2: rates: number 2" + say},
		{"rates: [1, !!null ~]", ":1: rates: number 2" + say},
		{"rates: [1, # a note\n  ~]", ":2: rates: number 2" + say},
		{"rates: [1,\n  NULL]", ":2: rates: number 2" + say},
		{"ages: [&x 3]\nrates: [1, *x]", ""},
		{"rates: [1, 2, ]", ""}, // a trailing comma is no item
		{"by: {x: [1, ~]}", ":1: by.x: number 2" + say},
		{"rates: ~", ""},
		{"rates:", ""},
		{"rates: []", ""},
		{"rates: [0, 0.1]", ""},
		{"words: [a, ~]", ""},
		{"name: ~", ""},
		{"ptrs: [1, ~]", ""}, // a list that keeps a blank as one
		{"rule: {any: [1, ~]}", ""},
	} {
		path := filepath.Join(t.TempDir(), "f.yaml")
		if err := os.WriteFile(path, []byte(c.text+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		var d blankDoc
		_, err := Load(path, &d)
		if c.want == "" {
			if err != nil {
				t.Errorf("%q: %v", c.text, err)
			}
			continue
		}
		if err == nil || !strings.HasSuffix(err.Error(), "f.yaml"+c.want) {
			t.Errorf("%q: %v, want it to end %q", c.text, err, c.want)
		}
		// A page's save is refused over it, as over any value a check refuses.
		var ve *ValueError
		if !errors.As(err, &ve) {
			t.Errorf("%q: not a ValueError", c.text)
		}
	}
}

// Over a base, the error is at the file that holds the blank.
func TestBlankInListOverABase(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	write("base.yaml", "name: base\nrates: [1, 2]\nages: [1,\n  ~]\n")
	child := write("child.yaml", "extends: base.yaml\nrates: [1, ~]\n")
	var d blankDoc
	_, _, err := LoadExtends(child, nil, &d)
	for _, want := range []string{"child.yaml:2: rates: number 2 in", "base.yaml:"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v, want %q in it", err, want)
		}
	}
}

// The look for a possible blank list item: not at a key's own null, which the
// canonical form writes for each blank key, so that such a file is not parsed
// again for it.
func TestPossibleBlank(t *testing.T) {
	for text, want := range map[string]bool{
		"a: null\nb: ~\nc:\n": false, "- a: null\n": false, "a: [1, -5, 0.1]\n": false, "a: x-\n": false, "a: [none, 2]\n": false,
		"a: [null]\n": true, "a: [1,\r\n  ~]\n": true, "a:\n  - null\n": true, "a:\n  -\r\n": true, "a:\n  - -\n": true,
	} {
		if got := possibleBlank([]byte(text)); got != want {
			t.Errorf("%q: %v, want %v", text, got, want)
		}
	}
}
