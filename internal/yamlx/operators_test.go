package yamlx

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

// mergedText merges child.yaml (and its chain) under dir with operators on,
// and returns the canonical text and what each operator resolved to.
func mergedText(t *testing.T, dir string, pathKeys ...string) (string, []string, error) {
	t.Helper()
	l := &chainLoad{opts: Options{PathKeys: pathKeys, Operators: true}}
	doc, _, _, err := l.merged(filepath.Join(dir, "child.yaml"))
	if err != nil {
		return "", nil, err
	}
	text, _ := doc.Canonical()
	return string(text), l.ops, nil
}

// TestOperatorForms is the table of the spec's item 1: each form of the
// base value.
func TestOperatorForms(t *testing.T) {
	for name, tc := range map[string]struct {
		base, child string
		want        []string // lines of the merged text
		note        string
	}{
		"number times": {"scalar: 0.65\n", "scalar: {times: 1.2}\n", []string{"scalar: 0.78"}, "scalar 0.65 × 1.2 = 0.78"},
		"number plus":  {"additive: 0.01\n", "additive: {plus: 0.005}\n", []string{"additive: 0.015"}, "additive 0.01 + 0.005 = 0.015"},
		"nested":       {"lapse:\n  scalar: 2\n  rates: [0.1]\n", "lapse:\n  scalar: {times: 1.5}\n", []string{"lapse:", "  scalar: 3", "  rates:", "    - 0.1"}, "lapse.scalar 2 × 1.5 = 3"},
		"list":         {"rates: [0.1, 0.2]\n", "rates: {times: 2}\n", []string{"rates:", "  - 0.2", "  - 0.4"}, "rates: each of 2 values × 2"},
		"rule list": {"scalar:\n  - {sex: male, value: 1.0}\n  - {value: 0.5}\n", "scalar: {times: 2}\n",
			[]string{"scalar:", "  -", "    sex: \"male\"", "    value: 2", "  -", "    value: 1"}, "scalar: each of 2 rules × 2"},
		"rule list of vectors": {"rates:\n  - {plan: A, value: [0.1, 0.2]}\n  - {value: [0.3]}\n", "rates: {plus: 0.1}\n",
			[]string{"rates:", "  -", "    plan: \"A\"", "    value:", "      - 0.2", "      - 0.30000000000000004", "  -", "    value:", "      - 0.4"}, "rates: each of 2 rules + 0.1"},
		"from_inforce": {"scalar: {from_inforce: adj, default: 1.0}\n", "scalar: {times: 1.2}\n",
			[]string{"scalar:", "  from_inforce: \"adj\"", "  default: 1.2", "  apply:", "    -", "      times: 1.2"}, "scalar: from_inforce \"adj\" × 1.2 (default 1.2)"},
		"from_inforce rule": {"scalar:\n  - {plan: A, from_inforce: adj}\n  - {value: 1}\n", "scalar: {plus: 1}\n",
			[]string{"scalar:", "  -", "    plan: \"A\"", "    from_inforce: \"adj\"", "    apply:", "      -", "        plus: 1", "  -", "    value: 2"}, "scalar: each of 2 rules + 1 (1 read from_inforce: each record's value)"},
		"codes": {"scalar: {from_inforce: c, codes: {X: 1, Y: 2}, default: 3}\n", "scalar: {times: 2}\n",
			[]string{"scalar:", "  from_inforce: \"c\"", "  codes:", "    X: 2", "    Y: 4", "  default: 6"}, "scalar: each of 2 codes and the default × 2"},
		"codes default names a code": {"scalar: {from_inforce: c, codes: {X: 1}, default: X}\n", "scalar: {times: 2}\n",
			[]string{"scalar:", "  from_inforce: \"c\"", "  codes:", "    X: 2", "  default: \"X\""}, "scalar: each of 1 codes × 2"},
		"from_holdings": {"rate: {from_holdings: bps, default: 0.001}\n", "rate: {times: 2}\n",
			[]string{"rate:", "  from_holdings: \"bps\"", "  default: 0.002", "  apply:", "    -", "      times: 2"}, "rate: from_holdings \"bps\" × 2 (default 0.002)"},
		"from_holdings rule": {"rate:\n  - {rating: AAA, from_holdings: bps}\n  - {value: 1}\n", "rate: {plus: 1}\n",
			[]string{"rate:", "  -", "    rating: \"AAA\"", "    from_holdings: \"bps\"", "    apply:", "      -", "        plus: 1", "  -", "    value: 2"}, "rate: each of 2 rules + 1 (1 read from_holdings: each record's value)"},
		"absent":                {"other: 1\n", "scalar: {times: 1.2}\n", []string{"other: 1", "scalar:", "  times: 1.2"}, ""},
		"absent in a new block": {"other: 1\n", "lapse:\n  scalar: {times: 1.2}\n", []string{"other: 1", "lapse:", "  scalar:", "    times: 1.2"}, ""},
		"plain over base":       {"scalar: 0.65\n", "scalar: 1.2\n", []string{"scalar: 1.2"}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			write(t, dir, map[string]string{"base.yaml": tc.base, "child.yaml": "extends: base.yaml\n" + tc.child})
			text, notes, err := mergedText(t, dir)
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Split(strings.TrimSpace(text), "\n"); strings.Join(got, "\n") != strings.Join(tc.want, "\n") {
				t.Errorf("merged:\n%s\nwant:\n%s", text, strings.Join(tc.want, "\n"))
			}
			if tc.note == "" && len(notes) > 0 || tc.note != "" && (len(notes) != 1 || notes[0] != tc.note) {
				t.Errorf("notes %q, want %q", notes, tc.note)
			}
		})
	}
}

func TestOperatorErrors(t *testing.T) {
	for name, tc := range map[string]struct {
		base, child, want string
	}{
		"both":         {"scalar: 1\n", "scalar: {times: 1.2, plus: 0.01}\n", "child.yaml:2: scalar: one operator per key (times or plus); chain files to combine"},
		"list operand": {"scalar: 1\n", "scalar: {times: [{sex: male, value: 1.2}, {value: 1.1}]}\n", "child.yaml:2: scalar: times: the operand must be one number"},
		"text operand": {"scalar: 1\n", "scalar: {times: abc}\n", "the operand must be one number"},
		"file":         {"mortality:\n  table: t.csv\n", "mortality:\n  table: {times: 1.2}\n", "child.yaml:3: times/plus apply to numbers; mortality.table is a file"},
		"text":         {"name: x\n", "name: {plus: 1}\n", "times/plus apply to numbers; name is text"},
		"boolean":      {"on: true\n", "on: {times: 2}\n", "times/plus apply to numbers; on is true or false"},
		"block":        {"b:\n  x: 1\n", "b: {times: 2}\n", "times/plus apply to numbers; b is a block of keys"},
		"text list":    {"l: [a, b]\n", "l: {times: 2}\n", "l is a list that is not of numbers"},
		"text rule":    {"t:\n  - {value: a.csv}\n", "t: {times: 2}\n", "t is text"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			write(t, dir, map[string]string{"base.yaml": tc.base, "child.yaml": "extends: base.yaml\n" + tc.child})
			_, _, err := mergedText(t, dir, "mortality.table")
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err %v, want %q", err, tc.want)
			}
		})
	}
}

// TestOperatorChains: operators compose in chain order; a plain value
// replaces everything below it; an operator over a plain value applies to it.
func TestOperatorChains(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, map[string]string{
		"base.yaml":   "scalar: 0.65\nadd: 0\n",
		"treaty.yaml": "extends: base.yaml\nscalar: {times: 1.1}\nadd: 0.5\nnew: {times: 3}\n",
		"child.yaml":  "extends: treaty.yaml\nscalar: {times: 1.2}\nadd: {plus: 0.25}\nnew: {plus: 1}\n",
	})
	text, notes, err := mergedText(t, dir)
	if err != nil {
		t.Fatal(err)
	}
	base, t1, t2 := 0.65, 1.1, 1.2
	want := FormatNumber(base * t1 * t2)
	if !strings.Contains(text, "scalar: "+want+"\n") || !strings.Contains(text, "add: 0.75\n") {
		t.Errorf("chain:\n%s\nwant scalar %s, add 0.75", text, want)
	}
	// Over an absent base both wait for the loader, in order.
	if !strings.Contains(text, "new:\n  -\n    times: 3\n  -\n    plus: 1\n") {
		t.Errorf("pending chain:\n%s", text)
	}
	if len(notes) != 3 || notes[0] != "scalar 0.65 × 1.1 = 0.7150000000000001" {
		t.Errorf("notes %q", notes)
	}
	// A plain value above an operator replaces it.
	write(t, dir, map[string]string{"child.yaml": "extends: treaty.yaml\nscalar: 2\n"})
	if text, _, err = mergedText(t, dir); err != nil || !strings.Contains(text, "scalar: 2\n") {
		t.Errorf("plain over operator: %v\n%s", err, text)
	}
}

// TestOperatorPositions: a resolved value's errors name the operator's file
// and line.
func TestOperatorPositions(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, map[string]string{
		"base.yaml":  "rate: 0.05\nname: x\n",
		"child.yaml": "extends: base.yaml\n\nrate: {times: 2}\n",
	})
	l := &chainLoad{opts: Options{Operators: true}}
	doc, _, _, err := l.merged(filepath.Join(dir, "child.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if n := doc.Get("rate"); n.Line != 3 || filepath.Base(n.File) != "child.yaml" || n.Raw != "0.1" {
		t.Errorf("resolved node %+v", n)
	}
	var v struct {
		Rate string `yaml:"rate"`
		Name int    `yaml:"name"`
	}
	err = doc.Decode(&v)
	if err == nil || !strings.Contains(err.Error(), "base.yaml:2") {
		t.Errorf("decode error %v should name base.yaml:2 for name", err)
	}
}

// TestOperatorsOnlyWhereAllowed: a loader that does not opt in refuses an
// operator, as does a file that extends nothing.
func TestOperatorsOnlyWhereAllowed(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, map[string]string{
		"base.yaml":  "rate: 0.05\n",
		"child.yaml": "extends: base.yaml\nrate: {times: 2}\n",
		"alone.yaml": "rate: {times: 2}\n",
	})
	var d testDoc
	if _, _, err := LoadExtends(filepath.Join(dir, "child.yaml"), nil, &d); err == nil || !strings.Contains(err.Error(), "child.yaml:2: rate: times/plus are only allowed in liability (and asset) assumption files") {
		t.Errorf("extends without operators: %v", err)
	}
	if _, err := Load(filepath.Join(dir, "alone.yaml"), &d); err == nil || !strings.Contains(err.Error(), "only allowed in liability") {
		t.Errorf("Load: %v", err)
	}
	if _, err := LoadWith(filepath.Join(dir, "alone.yaml"), Options{Operators: true}, &d); err == nil || !strings.Contains(err.Error(), "alone.yaml:1: rate: {times: 2} needs a base: this file extends nothing") {
		t.Errorf("no base: %v", err)
	}
	var f struct {
		Rate float64 `yaml:"rate"`
	}
	ld, err := LoadWith(filepath.Join(dir, "child.yaml"), Options{Operators: true}, &f)
	if err != nil || f.Rate != 0.1 {
		t.Errorf("with operators: %v %v", err, f.Rate)
	}
	if len(ld.Operators) != 1 || ld.Operators[0] != "rate 0.05 × 2 = 0.1" {
		t.Errorf("Loaded.Operators %q", ld.Operators)
	}
	if !strings.Contains(string(ld.Raw), "rate: 0.1") {
		t.Errorf("canonical text shows the result: %s", ld.Raw)
	}
}

// TestOperatorOverAbsentDecode: an operator over an absent base on a key
// the decoder takes no operator on is NothingToApplyTo.
func TestOperatorOverAbsentDecode(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, map[string]string{
		"base.yaml":  "name: x\n",
		"child.yaml": "extends: base.yaml\nrates: {times: 2}\n",
	})
	var d testDoc
	_, err := LoadWith(filepath.Join(dir, "child.yaml"), Options{Operators: true}, &d)
	var de *DecodeErrors
	if !errors.As(err, &de) || !strings.Contains(err.Error(), "child.yaml:2: rates: {times: 2} has nothing to apply to (the base does not set it)") {
		t.Errorf("err %v", err)
	}
}

func TestOperandsOnly(t *testing.T) {
	doc, err := parseNode([]byte("a: {times: 2}\nb:\n  c: {plus: 0.5}\n  d: [1]\n"), "f.yaml")
	if err != nil {
		t.Fatal(err)
	}
	text, _ := OperandsOnly(doc).Canonical()
	if string(text) != "a: 2\nb:\n  c: 0.5\n  d:\n    - 1\n" {
		t.Errorf("got\n%s", text)
	}
	if n, _ := FindOperator(doc); n == nil {
		t.Error("the original keeps its operators")
	}
	// On a key of lists the operator stands for a list of one.
	text, _ = OperandsOnly(doc, "b.c").Canonical()
	if string(text) != "a: 2\nb:\n  c:\n    - 0.5\n  d:\n    - 1\n" {
		t.Errorf("b.c a list: got\n%s", text)
	}
}

// TestOperatorListRefused: a list of operators in a file is an error at its
// key, at any depth, in every file read with operators; a read's apply, and
// the list the merge makes of two files' operators (TestOperatorChain), are
// not.
func TestOperatorListRefused(t *testing.T) {
	for _, c := range []struct{ child, at string }{
		{"a: [{times: 2}, {plus: 0.1}]\n", "a"},
		{"a: [{plus: 0.1}]\n", "a"},
		{"b:\n  c: [{times: 2}]\n", "b.c"},
		{"a: [{x: 1, value: [{times: 2}]}]\n", "a.value"},
		{"a: {from_table: t.csv, apply: [{times: 2}, {plus: 1}]}\n", ""},
		{"a: [{x: 1, from_inforce: r, apply: [{times: 2}]}]\n", ""},
	} {
		dir := t.TempDir()
		write(t, dir, map[string]string{"base.yaml": "a: 0.5\nb: {c: 1}\n", "child.yaml": "extends: base.yaml\n" + c.child, "layer.yaml": c.child})
		_, _, _, cerr := LoadMergedWith(filepath.Join(dir, "child.yaml"), Options{Operators: true})
		_, _, lerr := ReadLayer(filepath.Join(dir, "layer.yaml"), Options{Operators: true})
		for _, err := range []error{cerr, lerr} {
			if c.at == "" && err != nil || c.at != "" && (err == nil || !strings.Contains(err.Error(), ": "+c.at+": one operator per key (times or plus), not a list of them")) {
				t.Errorf("%s: %v", c.child, err)
			}
		}
	}
}

// TestOperatorOverBlankRule: a rule or a default left blank stays blank, the
// others scaled, unless the blank stands for a number (BlankNumber); a list of named items is still not a list of rules.
func TestOperatorOverBlankRule(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, map[string]string{
		"base.yaml":  "a: [{x: 1, value: ~}, {x: 2}, {value: 0.5}]\nb: {from_inforce: r, default: ~}\n",
		"child.yaml": "extends: base.yaml\na: {times: 2}\nb: {plus: 1}\n",
	})
	doc, _, _, err := LoadMergedWith(filepath.Join(dir, "child.yaml"), Options{Operators: true})
	if err != nil {
		t.Fatal(err)
	}
	items := doc.Get("a").Items
	if items[0].Get("value").Kind != NullNode || items[1].Get("value") != nil || items[2].Get("value").Raw != "1" || doc.At("b.default").Kind != NullNode {
		text, _ := doc.Canonical()
		t.Errorf("merged:\n%s", text)
	}
	one := func(string) (float64, bool) { return 1, true }
	doc, _, _, err = LoadMergedWith(filepath.Join(dir, "child.yaml"), Options{Operators: true, BlankNumber: one})
	if err != nil {
		t.Fatal(err)
	}
	if items := doc.Get("a").Items; items[0].Get("value").Raw != "2" || items[1].Get("value").Raw != "2" || items[2].Get("value").Raw != "1" || doc.At("b.default").Kind != NullNode {
		text, _ := doc.Canonical()
		t.Errorf("blanks that stand for 1:\n%s", text)
	}
	write(t, dir, map[string]string{"base.yaml": "a: [{name: n, rate: 0.5}]\n", "child.yaml": "extends: base.yaml\na: {times: 2}\n"})
	if _, _, _, err := LoadMergedWith(filepath.Join(dir, "child.yaml"), Options{Operators: true}); err == nil || !strings.Contains(err.Error(), "a is a list that is not of numbers") {
		t.Errorf("a list of items: %v", err)
	}
}
