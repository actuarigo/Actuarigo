package yamlx

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// write writes files under dir, by path relative to dir.
func write(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for p, body := range files {
		full := filepath.Join(dir, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

type testDoc struct {
	Name  string             `yaml:"name"`
	Rate  float64            `yaml:"rate"`
	Rates []float64          `yaml:"rates"`
	Opt   *struct{ X int }   `yaml:"opt"`
	Block map[string]float64 `yaml:"block"`
	Table any                `yaml:"table"`
	Deep  struct {
		A    int    `yaml:"a"`
		B    int    `yaml:"b"`
		Path string `yaml:"path"`
	} `yaml:"deep"`
}

func TestExtendsMerge(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, map[string]string{
		"base.yaml":  "name: base\nrate: 0.05\nrates: [1, 2, 3]\nopt: {x: 1}\nblock: {a: 1, b: 2}\ndeep:\n  a: 1\n  b: 2\n",
		"child.yaml": "extends: base.yaml\nname: child\nrates: [9]\nopt: ~\nblock: {b: 20, c: 30}\ndeep:\n  b: 22\n",
	})
	var d testDoc
	f, sources, err := LoadExtends(filepath.Join(dir, "child.yaml"), nil, &d)
	if err != nil {
		t.Fatal(err)
	}
	if d.Name != "child" || d.Rate != 0.05 {
		t.Errorf("scalars: %+v", d)
	}
	if len(d.Rates) != 1 || d.Rates[0] != 9 {
		t.Errorf("a list is replaced whole: %v", d.Rates)
	}
	if d.Opt != nil {
		t.Errorf("~ removes the key: %+v", d.Opt)
	}
	if d.Block["a"] != 1 || d.Block["b"] != 20 || d.Block["c"] != 30 || d.Deep.A != 1 || d.Deep.B != 22 {
		t.Errorf("nested maps merge key by key: %v %+v", d.Block, d.Deep)
	}
	if len(sources) != 2 || filepath.Base(sources[0]) != "child.yaml" || filepath.Base(sources[1]) != "base.yaml" {
		t.Errorf("sources %v, want the child first", sources)
	}
	if len(f.SHA256) != 64 || strings.Contains(string(f.Raw), "extends") {
		t.Errorf("merged file %+v", f)
	}
	// The hash is of the merged document: the same merge from other text
	// hashes the same, a different one does not.
	write(t, dir, map[string]string{"child2.yaml": "# same change\nextends: base.yaml\nrates: [9]\nname: child\nopt: ~\nblock: {c: 30, b: 20}\ndeep: {b: 22}\n"})
	_, _, sha2, err := LoadMerged(filepath.Join(dir, "child2.yaml"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if sha2 != f.SHA256 {
		t.Error("the same merged document should hash the same")
	}
	// A file that extends nothing hashes as its bytes, as Load does.
	plain, err := Load(filepath.Join(dir, "base.yaml"), &testDoc{})
	if err != nil {
		t.Fatal(err)
	}
	_, src, sha, err := LoadMerged(filepath.Join(dir, "base.yaml"), nil)
	if err != nil || sha != plain.SHA256 || len(src) != 1 {
		t.Errorf("plain file: sha %s vs %s, %v, %v", sha, plain.SHA256, src, err)
	}
}

func TestExtendsChainCycleDepth(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, map[string]string{
		"a.yaml": "name: a\nrate: 1\nrates: [1]\n",
		"b.yaml": "extends: a.yaml\nrate: 2\n",
		"c.yaml": "extends: b.yaml\nname: c\n",
		"x.yaml": "extends: y.yaml\n",
		"y.yaml": "extends: x.yaml\n",
	})
	var d testDoc
	_, sources, err := LoadExtends(filepath.Join(dir, "c.yaml"), nil, &d)
	if err != nil || d.Name != "c" || d.Rate != 2 || len(d.Rates) != 1 || len(sources) != 3 {
		t.Fatalf("chain of three: %+v %v %v", d, sources, err)
	}
	if _, _, err := LoadExtends(filepath.Join(dir, "x.yaml"), nil, &d); err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Errorf("cycle: %v", err)
	}
	files := map[string]string{"f0.yaml": "name: f0\n"}
	for i := 1; i <= MaxExtendsDepth; i++ {
		files["f"+strconv.Itoa(i)+".yaml"] = "extends: f" + strconv.Itoa(i-1) + ".yaml\n"
	}
	write(t, dir, files)
	if _, _, err := LoadExtends(filepath.Join(dir, "f"+strconv.Itoa(MaxExtendsDepth-1)+".yaml"), nil, &d); err != nil {
		t.Errorf("a chain of %d files is allowed: %v", MaxExtendsDepth, err)
	}
	if _, _, err := LoadExtends(filepath.Join(dir, "f"+strconv.Itoa(MaxExtendsDepth)+".yaml"), nil, &d); err == nil || !strings.Contains(err.Error(), "longer than") {
		t.Errorf("depth limit: %v", err)
	}
}

// Paths in a base keep meaning the files next to the base.
func TestExtendsRewritesPaths(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, map[string]string{
		"config/base.yaml":       "name: base\ntable:\n  - {plan: A, value: tables/a.csv}\n  - {value: /abs/b.csv}\ndeep:\n  path: ../tables/x.csv\n",
		"config/sens/child.yaml": "extends: ../base.yaml\nname: child\n",
		"config/sens/kw.yaml":    "extends: ../base.yaml\n",
	})
	var d testDoc
	if _, _, err := LoadExtends(filepath.Join(dir, "config/sens/child.yaml"), []string{"table", "deep.path"}, &d); err != nil {
		t.Fatal(err)
	}
	rules := d.Table.([]any)
	if got := rules[0].(map[string]any)["value"]; got != "../tables/a.csv" {
		t.Errorf("rule path = %v, want ../tables/a.csv", got)
	}
	if got := rules[1].(map[string]any)["value"]; got != "/abs/b.csv" {
		t.Errorf("an absolute path is left as is: %v", got)
	}
	if d.Deep.Path != "../../tables/x.csv" {
		t.Errorf("deep.path = %s", d.Deep.Path)
	}
	// Words that are not paths are left alone.
	write(t, dir, map[string]string{"config/base2.yaml": "name: gpt\n", "config/sens/kw2.yaml": "extends: ../base2.yaml\n"})
	if _, _, err := LoadExtends(filepath.Join(dir, "config/sens/kw2.yaml"), []string{"name:gpt,none"}, &d); err != nil || d.Name != "gpt" {
		t.Errorf("name = %q, %v", d.Name, err)
	}
}

// Unknown keys are errors on the merged document, naming the file and line
// they were written on.
func TestExtendsUnknownKeys(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, map[string]string{
		"base.yaml":    "name: base\nrate: 1\n",
		"child.yaml":   "extends: base.yaml\n\nrate: 2\nraet: 3\n",
		"badbase.yaml": "name: base\n\n\ntypo: 1\n",
		"child2.yaml":  "extends: badbase.yaml\nrate: 2\n",
		"notpath.yaml": "extends: [a.yaml]\n",
	})
	var d testDoc
	_, _, err := LoadExtends(filepath.Join(dir, "child.yaml"), nil, &d)
	if err == nil || !strings.Contains(err.Error(), filepath.Join(dir, "child.yaml")+":4:") || !strings.Contains(err.Error(), `"raet"`) {
		t.Errorf("unknown key in the child: %v", err)
	}
	_, _, err = LoadExtends(filepath.Join(dir, "child2.yaml"), nil, &d)
	if err == nil || !strings.Contains(err.Error(), filepath.Join(dir, "badbase.yaml")+":4:") || !strings.Contains(err.Error(), `"typo"`) {
		t.Errorf("unknown key in the base: %v", err)
	}
	if _, _, err = LoadExtends(filepath.Join(dir, "notpath.yaml"), nil, &d); err == nil || !strings.Contains(err.Error(), "path of one base file") {
		t.Errorf("extends not a path: %v", err)
	}
}

// A loader that does not opt in rejects extends.
func TestLoadRejectsExtends(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, map[string]string{"base.yaml": "name: a\n", "child.yaml": "extends: base.yaml\n"})
	_, err := Load(filepath.Join(dir, "child.yaml"), &testDoc{})
	if err == nil || !strings.Contains(err.Error(), `"extends" is not supported`) {
		t.Fatalf("Load = %v", err)
	}
}

// A path key part ending in [] continues in every item of a list of maps.
func TestRewritePathsInList(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, map[string]string{
		"sub/base.yaml": "items:\n  - name: a\n    rates:\n      table: tables/a.csv\n  - name: b\n    rates:\n      - {plan: X, value: {table: tables/b.csv}}\n      - {value: {table: /abs/c.csv}}\n",
		"child.yaml":    "extends: sub/base.yaml\n",
	})
	var d struct {
		Items []struct {
			Name  string `yaml:"name"`
			Rates any    `yaml:"rates"`
		} `yaml:"items"`
	}
	if _, _, err := LoadExtends(filepath.Join(dir, "child.yaml"), []string{"items[].rates.table"}, &d); err != nil {
		t.Fatal(err)
	}
	if got := d.Items[0].Rates.(map[string]any)["table"]; got != "sub/tables/a.csv" {
		t.Errorf("item 1: %v", got)
	}
	list := d.Items[1].Rates.([]any)
	if got := list[0].(map[string]any)["value"].(map[string]any)["table"]; got != "sub/tables/b.csv" {
		t.Errorf("item 2 rule 1: %v", got)
	}
	if got := list[1].(map[string]any)["value"].(map[string]any)["table"]; got != "/abs/c.csv" {
		t.Errorf("item 2 rule 2: %v", got)
	}
}

// Layers merge over a file's chain in order, as children would: maps key by
// key, their paths rewritten from their own folder to the file's, after
// their Edit; a layer that still extends a file is an error.
func TestLoadWithLayers(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, map[string]string{
		"config/base.yaml":    "name: base\nrate: 0.1\nblock: {a: 1, b: 2}\ndeep:\n  a: 1\n",
		"config/line.yaml":    "extends: base.yaml\nrate: 0.2\n",
		"sens/all/all.yaml":   "format_version: 2\nblock: {b: 3}\ndeep:\n  path: ../t.csv\n  b: 9\n",
		"sens/own.yaml":       "extends: ../config/base.yaml\nblock: {a: 5}\n",
		"sens/extending.yaml": "extends: ../config/base.yaml\n",
	})
	drop := func(doc *Node) error { doc.At("deep").Delete("b"); return nil }
	own := func(doc *Node) error { doc.Delete(ExtendsKey); return nil }
	var d testDoc
	opts := Options{PathKeys: []string{"deep.path"}, Layers: []Layer{{Path: filepath.Join(dir, "sens/all/all.yaml"), Edit: drop}, {Path: filepath.Join(dir, "sens/own.yaml"), Edit: own}}}
	ld, err := LoadWith(filepath.Join(dir, "config/line.yaml"), opts, &d)
	if err != nil {
		t.Fatal(err)
	}
	if d.Rate != 0.2 || d.Block["a"] != 5 || d.Block["b"] != 3 || d.Deep.A != 1 || d.Deep.B != 0 || d.Deep.Path != "../sens/t.csv" {
		t.Errorf("merged %+v", d)
	}
	if len(ld.Sources) != 4 || !strings.HasSuffix(ld.Sources[0], "own.yaml") || !strings.HasSuffix(ld.Sources[3], "base.yaml") {
		t.Errorf("sources %v", ld.Sources)
	}
	opts.Layers = []Layer{{Path: filepath.Join(dir, "sens/extending.yaml")}}
	if _, err := LoadWith(filepath.Join(dir, "config/line.yaml"), opts, &d); err == nil || !strings.Contains(err.Error(), "extends none") {
		t.Errorf("a layer that extends: %v", err)
	}
}

// A path key part "*" is every value of a map whose keys the user names.
func TestPathsAtWildcard(t *testing.T) {
	doc, err := parseNode([]byte("rate_tables:\n  a: a.csv\n  b: sub/b.csv\nproducts:\n  term:\n    bands:\n      - {mortality: t.csv}\n  preneed:\n    bands:\n      - {mortality: p.csv}\n"), "x.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, pv := range PathsAt(doc, []string{"rate_tables.*", "products.*.bands[].mortality"}, "/m/x.yaml") {
		got = append(got, pv.Path)
	}
	if want := []string{"/m/a.csv", "/m/sub/b.csv", "/m/t.csv", "/m/p.csv"}; strings.Join(got, " ") != strings.Join(want, " ") {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestInheritedFromTableNestedPath(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, map[string]string{
		"base/base.yaml":       "outer:\n  rows:\n    - {name: a, rate: {from_table: rates.csv}, unchanged: 3}\n",
		"middle/middle.yaml":   "extends: ../base/base.yaml\n",
		"stress/stress.yaml":   "extends: ../middle/middle.yaml\nexpense: 1.1\n",
		"stress/override.yaml": "extends: ../middle/middle.yaml\nouter:\n  rows:\n    - {name: a, rate: {from_table: own.csv}, unchanged: 3}\n",
	})
	for _, tc := range []struct{ file, want string }{
		{"stress/stress.yaml", "../base/rates.csv"}, {"stress/override.yaml", "own.csv"},
	} {
		doc, _, _, err := LoadMerged(filepath.Join(dir, tc.file), []string{"**.from_table"})
		if err != nil {
			t.Fatal(err)
		}
		row := doc.Get("outer").Get("rows").Items[0]
		if got := row.Get("rate").Get("from_table").Str; got != tc.want {
			t.Errorf("%s: %q, want %q", tc.file, got, tc.want)
		}
		if got := row.Get("unchanged").Raw; got != "3" {
			t.Errorf("unrelated key changed: %q", got)
		}
	}
}

// A number at a path key is a flat rate in place of a table, never a file,
// quoted or not: PathsAt does not list it and RewritePaths leaves it as
// written, in a rule's value too.
func TestPathKeyNumberIsNotAFile(t *testing.T) {
	doc, err := parseNode([]byte("a: \"6.00\"\nb: 6.00\nc: t.csv\nd:\n  - {when: {sex: male}, value: \" 0.5 \"}\n  - {value: d.csv}\ne: \"1e-3\"\n"), "x.yaml")
	if err != nil {
		t.Fatal(err)
	}
	keys := []string{"a", "b", "c", "d", "e"}
	var got []string
	for _, pv := range PathsAt(doc, keys, "/m/x.yaml") {
		got = append(got, pv.Path)
	}
	if want := []string{"/m/t.csv", "/m/d.csv"}; strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("PathsAt %v, want %v", got, want)
	}
	RewritePaths(doc, keys, "/m/base", "/m")
	if a := doc.Get("a").Str; a != "6.00" {
		t.Errorf("a rewritten to %q", a)
	}
	if e := doc.Get("e").Str; e != "1e-3" {
		t.Errorf("e rewritten to %q", e)
	}
	if c := doc.Get("c").Str; c != "base/t.csv" {
		t.Errorf("c rewritten to %q, want base/t.csv", c)
	}
}
