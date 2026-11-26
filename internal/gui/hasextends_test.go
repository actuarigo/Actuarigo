package gui

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/goccy/go-yaml"
)

// yamlx.HasExtends answers as the decode it skips when the text never
// spells the key: on keys spelled through escapes, tags and aliases, and on
// every YAML file of the test tree. (A GUI test: the parse cache's change
// that made it cheaper.)
func TestHasExtendsAsTheDecode(t *testing.T) {
	decode := func(raw []byte) bool {
		var probe map[string]any
		if yaml.Unmarshal(raw, &probe) != nil {
			return false
		}
		_, ok := probe[yamlx.ExtendsKey]
		return ok
	}
	spelled := []string{ // extends, spelled another way: the decode is asked
		"\"ext\\x65nds\": base.yaml\n",
		"\"\\u0065xtends\": base.yaml\n",
		"\"ext\\\n  ends\": base.yaml\n",
		"? !!binary ZXh0ZW5kcw==\n: base.yaml\n",
	}
	cases := append([]string{
		"extends: base.yaml\n",
		"a: 1\n",
		"base: &b extends\n*b : x\n",
		"a: [unclosed\n",
		"# extends: in a comment\na: 1\n",
		"",
	}, spelled...)
	paths, _ := filepath.Glob("../../testdata/*.yaml")
	more, _ := filepath.Glob("../../testdata/*/*.yaml")
	if len(paths)+len(more) < 100 {
		t.Fatalf("%d test files", len(paths)+len(more))
	}
	for _, p := range append(paths, more...) {
		raw, _ := os.ReadFile(p)
		cases = append(cases, string(raw))
	}
	found := 0
	for _, c := range cases {
		got, want := yamlx.HasExtends([]byte(c)), decode([]byte(c))
		if got != want {
			t.Errorf("%.60q: %v, the decode says %v", c, got, want)
		}
		if got {
			found++
		}
	}
	if !yamlx.HasExtends([]byte(cases[0])) || found < 10 {
		t.Errorf("extends found in %d files", found)
	}
	n := 0
	for _, c := range spelled {
		if decode([]byte(c)) {
			n++
		}
	}
	if n == 0 {
		t.Error("no spelling the fast path must leave to the decode decodes to extends: the cases check nothing")
	}
}
