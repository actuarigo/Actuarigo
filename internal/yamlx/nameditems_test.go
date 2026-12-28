package yamlx

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNamedItemOverrides(t *testing.T) {
	dir := t.TempDir()
	write := func(file, text string) string {
		p := filepath.Join(dir, file)
		if err := os.WriteFile(p, []byte(text), 0644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	write("base.yaml", "expenses:\n  items: [{name: B, rate: 4}, {name: A, rate_by_policy_year: [1, 2]}]\n")
	load := func(items string) (*Node, error) {
		p := write("child.yaml", "extends: base.yaml\nexpenses:\n  items: "+items+"\n")
		doc, _, _, err := LoadMergedWith(p, Options{NamedItems: []string{"expenses.items"}})
		return doc.At("expenses.items"), err
	}
	got, err := load("{replace_by_name: [{name: A, rate: 3}]}")
	if err != nil || len(got.Items) != 2 || itemName(got.Items[0]) != "B" || got.Items[0].Get("rate").Raw != "4" || got.Items[1].Get("rate").Raw != "3" || got.Items[1].Get("rate_by_policy_year") != nil {
		t.Fatalf("replacement: %+v, %v", got, err)
	}
	got, err = load("[{name: A, rate: 3}]")
	if err != nil || len(got.Items) != 1 {
		t.Fatal("plain list must still replace all items")
	}
	for _, bad := range []string{"[]", "[{name: Missing}]", "[{name: A}, {name: A}]", "[{rate: 3}]", "1", "[{name: B}], extra: 1"} {
		if _, err := load("{replace_by_name: " + bad + "}"); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	write("base.yaml", "expenses:\n  items: [{name: B}, {name: B}, {rate: 7}, {name: A, rate: 2}]\n")
	got, err = load("{replace_by_name: [{name: A, rate: 3}]}")
	if err != nil || len(got.Items) != 4 || itemName(got.Items[0]) != "B" || itemName(got.Items[1]) != "B" || got.Items[2].Get("rate").Raw != "7" || got.Items[3].Get("rate").Raw != "3" {
		t.Fatalf("unrelated names blocked a unique target: %v, %v", got, err)
	}
	if _, err := load("{replace_by_name: [{name: B}]}"); err == nil {
		t.Error("accepted an ambiguous target")
	}
}

// change_by_name: an entry gives only the fields it changes; every other
// field and item is the base's now, whatever its place. A link inside an
// entry is that item's rules; a layer's and a base's table paths keep their
// folders.
func TestChangeByName(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) string {
		t.Helper()
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	opts := Options{RuleWord: func(_, s string) string { return s }, NamedItems: []string{"items"}, Operators: true, PathKeys: []string{"items[].cost.table", "**.from_table"}}
	write("base.yaml", `items:
  - {name: b, rate: 3}
  - {name: a, rate: [{sex: female, value: 7}, {value: 5}], cost: {table: a.csv, scalar: 2}, years: 4}
`)
	head := "extends: ../base.yaml\n"
	for text, want := range map[string]string{
		"items: {change_by_name: [{name: a, years: 9}]}\n":                                       "[{name: b, rate: 3}, {name: a, rate: [{sex: female, value: 7}, {value: 5}], cost: {table: ../a.csv, scalar: 2}, years: 9}]",
		"items: {change_by_name: [{name: a, years: ~, cost: {scalar: 3}}]}\n":                    "[{name: b, rate: 3}, {name: a, rate: [{sex: female, value: 7}, {value: 5}], cost: {table: ../a.csv, scalar: 3}}]",
		"items: {change_by_name: [{name: a, cost: {from_inforce: x}}, {name: b, rate: 4}]}\n":    "[{name: b, rate: 4}, {name: a, rate: [{sex: female, value: 7}, {value: 5}], cost: {from_inforce: x}, years: 4}]",
		"items: {change_by_name: [{name: a, rate: [{plan: P, value: 1}, {from_base: true}]}]}\n": "[{name: b, rate: 3}, {name: a, rate: [{plan: P, value: 1}, {sex: female, value: 7}, {value: 5}], cost: {table: ../a.csv, scalar: 2}, years: 4}]",
	} {
		doc, _, _, err := LoadMergedWith(write("sens/child.yaml", head+text), opts)
		if err != nil {
			t.Errorf("%s: %v", text, err)
			continue
		}
		if got := doc.At("items").Flow(); got != want {
			t.Errorf("%s\ngot  %s\nwant %s", text, got, want)
		}
	}
	layered := opts
	layered.Layers = []Layer{{Path: write("sens/layer.yaml", "items: {change_by_name: [{name: a, cost: {table: own.csv}}]}\n")}}
	doc, _, _, err := LoadMergedWith(filepath.Join(dir, "base.yaml"), layered)
	if err != nil {
		t.Fatal(err)
	}
	if got := doc.At("items").Items[1].At("cost.table").Str; got != "sens/own.csv" {
		t.Errorf("a layer's table is %q", got)
	}
	for text, want := range map[string]string{
		"items: {change_by_name: [{name: c, rate: 1}]}\n":                                "no matching base item",
		"items: {change_by_name: [{rate: 1}]}\n":                                         "nonempty, unique name",
		"items: {change_by_name: [{name: a, years: 1}, {name: a, years: 2}]}\n":          "nonempty, unique name",
		"items: {change_by_name: []}\n":                                                  "nonempty list",
		"items: {change_by_name: [{name: a, years: 1}], replace_by_name: [{name: b}]}\n": "needs only",
		"items: {change_by_name: [{name: a, rate: [{from_base: true, value: 1}]}]}\n":    "no value beside it",
	} {
		if _, _, _, err := LoadMergedWith(write("sens/bad.yaml", head+text), opts); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v", text, err)
		}
	}
}
