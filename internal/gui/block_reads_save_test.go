package gui

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// ACT-429: a number of a death benefit or a cash value in every form the
// loader takes there (typed, a column with and without a default, a table
// with its columns named, rules, each by the block's own rules too) opens
// and saves untouched, and holds when another setting of its block is
// edited. The numbers are the loader's own list (BlockNumbers), so a new
// one is walked without being added here.
func TestBlockReadsSave(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile("../../testdata/liability_assumptions_wl.yaml")
	if err != nil {
		t.Fatal(err)
	}
	base := strings.ReplaceAll(string(raw), "../tables/", filepath.ToSlash(root)+"/tables/")
	// block writes the number's block around it, plain and with another
	// setting of the block edited (alter, on the page's value).
	type site struct {
		block string
		alter func(v map[string]any)
	}
	growth := site{"death_benefit: {face_growth: {basis: simple, %s: %s}}", func(v map[string]any) { v["face_growth"].(map[string]any)["step"] = "annual" }}
	sites := map[string]site{
		"death_benefit.face_growth.to_policy_year": growth,
		"death_benefit.face_growth.max_multiple":   growth,
		"death_benefit.face_by_policy_year":        {"death_benefit: {%s: %s}", nil},
		"cash_values.pct_of_face.by_policy_year":   {"cash_values: {pct_of_face: {%s: %s}}", func(v map[string]any) { v["pct_of_face"].(map[string]any)["interpolate"] = true }},
	}
	number := map[string]string{
		"typed":                    "10",
		"a column":                 "{from_inforce: my_col}",
		"a column with a default":  "{from_inforce: my_col, default: 10}",
		"a table":                  "{from_table: one.csv}",
		"a table, columns named":   `{from_table: named.csv, columns: {gender: sex}}`,
		"a table between its rows": `{from_table: ages.csv, between: interpolate}`,
		"rules":                    `[{sex: female, value: 10}, {value: 12}]`,
		"rules, no value for some": `[{sex: female, value: 10}]`,
		"rules of a column":        `[{sex: female, from_inforce: my_col, default: 10}, {value: 12}]`,
		"rules of a table":         `[{sex: female, from_table: one.csv}, {value: 12}]`,
	}
	list := map[string]string{
		"typed":                   "[0.1, 0.2]",
		"a column":                "{from_inforce: my_col}",
		"a column with a default": "{from_inforce: my_col, default: 0.5}",
		"a table":                 "{from_table: years.csv}",
		"a table, columns named":  `{from_table: years_named.csv, columns: {gender: sex}}`,
	}
	open := func(t *testing.T, s *Server, text string) (string, docResp) {
		dir := t.TempDir()
		for name, body := range map[string]string{
			"one.csv": "sex,value\nfemale,10\nmale,12\n", "named.csv": "gender,value\nfemale,10\nmale,12\n", "ages.csv": "issue_age,value\n0,10\n100,20\n",
			"years.csv": "policy_year,rate\n1,0.1\n2,0.2\n", "years_named.csv": "gender,policy_year,rate\nfemale,1,0.1\nfemale,2,0.2\nmale,1,0.1\nmale,2,0.3\n",
		} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		p := filepath.Join(dir, "wl.yaml")
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := assumptions.LoadBasis(p); err != nil {
			t.Fatalf("the loader refuses it: %v", err)
		}
		d, ok := tb4GetDoc(s, docLiability, p)
		if !ok {
			t.Fatalf("does not open: %s", d.Path)
		}
		return p, d
	}
	walked := 0
	for _, n := range assumptions.BlockNumbers() {
		if n.Block != "death_benefit" && n.Block != "cash_values" {
			continue
		}
		at, ok := sites[n.Block+"."+n.Key]
		if !ok {
			t.Errorf("%s.%s: a number of a block this test does not walk: add it to sites", n.Block, n.Key)
			continue
		}
		walked++
		forms, leaf := number, n.Key[strings.LastIndex(n.Key, ".")+1:]
		if n.Vector {
			forms = list
		}
		for name, x := range forms {
			line := fmt.Sprintf(at.block, leaf, x)
			key, body, _ := strings.Cut(line, ": ")
			for how, text := range map[string]string{"alone": line, "in a rule": key + ":\n  - {plan: A, value: " + body + "}\n  - {value: " + body + "}"} {
				t.Run(n.Block+"."+n.Key+"/"+name+"/"+how, func(t *testing.T) {
					s := &Server{}
					text := base + "\n" + text + "\n"
					p, d := open(t, s, text)
					if out := apiSaveDoc(t, s, reqFrom(d, "")); out["saved"] != true {
						t.Fatalf("not saved: %v", out["errors"])
					}
					after, _ := os.ReadFile(p)
					if !bytes.Equal(after, []byte(text)) {
						t.Fatalf("open and save changed the file: %s", firstDiff([]byte(text), after))
					}
					if words := describe(t, d.Values[key], key); words == "" || strings.Contains(words, "map[") {
						t.Errorf("in words: %q", words)
					}
					if at.alter == nil {
						return
					}
					for _, r := range d.Values[key].([]any) {
						at.alter(r.(map[string]any)["value"].(map[string]any))
					}
					want := viaJSON(t, d.Values)[key]
					if out := apiSaveDoc(t, s, reqFrom(d, "")); out["saved"] != true {
						t.Fatalf("the block edited: not saved: %v", out["errors"])
					}
					if _, err := assumptions.LoadBasis(p); err != nil {
						t.Fatalf("the block edited: %v", err)
					}
					if d, _ = tb4GetDoc(s, docLiability, p); !reflect.DeepEqual(viaJSON(t, d.Values)[key], want) {
						t.Errorf("the block edited holds %v, want %v", d.Values[key], want)
					}
				})
			}
		}
	}
	if walked != len(sites) {
		t.Errorf("%d numbers walked, want %d", walked, len(sites))
	}
}

// describe is a value's words as its page shows them, no error among them.
func describe(t *testing.T, value any, key string) string {
	t.Helper()
	d, err := describeValue(describeRequest{Product: "wl", Key: key, Value: value})
	if err != nil || len(d.Errors) > 0 {
		t.Errorf("its words: %v %v", err, d.Errors)
	}
	return d.Text
}
