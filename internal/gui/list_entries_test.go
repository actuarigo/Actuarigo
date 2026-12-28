package gui

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/layout"
	"github.com/actuarigo/actuarigo/projection"
)

// What the page takes for a list typed as one value (listEntries) is what
// the reader takes: every in-force list field is declared, a word is
// refused where its entries are numbers, a blank entry only where one is
// not allowed.
func TestListEntriesMatchReader(t *testing.T) {
	refuses := func(field, value string) bool {
		t.Helper()
		pool := ""
		if field == "glwb_withdrawing_values" { // read with the withdrawing pool's other fields
			pool = "  glwb_withdrawing_policies: {value: 1}\n  glwb_withdrawing_base: {value: 1}\n  glwb_withdrawing_amount: {value: 1}\n"
		}
		l, err := projection.ParseInforceLayout([]byte("name: t\nfile: {type: delimited, delimiter: \",\", header: true}\nfields:\n  id: {column: id}\n  "+field+": {column: x}\n"+pool), "t.yaml")
		if err != nil {
			t.Fatalf("%s: %v", field, err)
		}
		r, err := projection.NewInforceReader(bytes.NewReader([]byte("id,x\nA,"+value+"\n")), l)
		if err != nil {
			t.Fatalf("%s: %v", field, err)
		}
		_, err = r.Next()
		return err != nil && strings.Contains(err.Error(), field+" must be a list of numbers separated by |")
	}
	n := 0
	for _, f := range projection.InforceCatalog().Fields {
		want := listEntries[f.Name]
		if f.Kind != layout.List {
			if want != "" {
				t.Errorf("%s is not a list", f.Name)
			}
			continue
		}
		n++
		got := "names"
		if refuses(f.Name, "0.5|a") {
			got = "numbers_or_blank"
			if refuses(f.Name, "0.5|") {
				got = "numbers"
			}
		}
		if got != want {
			t.Errorf("%s: declared %q, the reader takes %s", f.Name, want, got)
		}
	}
	if n != len(listEntries) {
		t.Errorf("%d list fields, %d declared", n, len(listEntries))
	}
}

// The page tells a schedule from a number by its kind (form.js listUnset:
// a kind with "vector" in it): on every field that takes an operator that
// is what the loader holds there (NumericKey.List), so Scale and Add are
// hidden over a missing schedule and never over a number for being one.
func TestOperatorListKinds(t *testing.T) {
	lists := map[string]bool{}
	for _, k := range assumptions.NumericKeys() {
		lists[k.Key] = k.List
	}
	n := 0
	var walk func(fields []assumptionField, prefix string)
	walk = func(fields []assumptionField, prefix string) {
		for _, f := range fields {
			key := prefix + f.Key
			walk(f.Item, key+"[].")
			if !f.Operator {
				continue
			}
			list, known := lists[key]
			if !known {
				t.Errorf("%s takes an operator, but is no number key", key)
				continue
			}
			if list {
				n++
			}
			if page := strings.Contains(string(f.Kind), "vector"); page != list {
				t.Errorf("%s (%s): the page takes it for a list: %v; the loader: %v", key, f.Kind, page, list)
			}
		}
	}
	walk(assumptionFields, "")
	if n == 0 {
		t.Error("no list takes an operator")
	}
	t.Logf("%d lists take an operator", n)
}

// A list by year inside a block (a cash value's share of face, an ART
// scale's rates) is drawn by widgets.js leafSchedule, whose menu offers a
// table file and an in-force column only where the page says the key reads
// them (reads: true). That is what the save and the loader take there: each
// source is saved in each block's list and loaded back (ACT-356).
func TestBlockListSources(t *testing.T) {
	src := map[string]string{}
	load := func(file string) map[string]any {
		t.Helper()
		if src[file] == "" {
			raw, err := os.ReadFile("../../testdata/" + file)
			if err != nil {
				t.Fatal(err)
			}
			root, _ := filepath.Abs("../..")
			src[file] = strings.NewReplacer("../tables/", filepath.ToSlash(root)+"/tables/", "plt_tables/", filepath.ToSlash(root)+"/testdata/plt_tables/").Replace(string(raw))
		}
		values, err := parseAssumptions([]byte(src[file]))
		if err != nil {
			t.Fatal(err)
		}
		return viaJSON(t, values)
	}
	block := func(body map[string]any) any { return rules(body) }
	const fia = "fixed_indexed_annuity.strategies"
	// site is where the page draws the list (listSites).
	blocks := []struct {
		file, key, site string
		value           func(list any) any
		reads           bool
	}{
		{"liability_assumptions_wl.yaml", "cash_values", "facecash.js pctBody",
			func(x any) any { return block(map[string]any{"pct_of_face": map[string]any{"by_policy_year": x}}) }, true},
		{"liability_assumptions_wl.yaml", "death_benefit", "facecash.js faceAmount",
			func(x any) any { return block(map[string]any{"face_by_policy_year": x}) }, true},
		{"liability_assumptions_term_plt.yaml", "post_level_term.art_premium_per_1000", "widgets.js art rates",
			func(x any) any { return block(map[string]any{"start_age": 18.0, "rates": x}) }, false},
		{"liability_assumptions_term_plt.yaml", "post_level_term.guaranteed_art_premium_per_1000", "widgets.js art rates",
			func(x any) any { return block(map[string]any{"start_age": 18.0, "rates": x}) }, false},
		{"liability_assumptions_fia.yaml", fia, "widgets.js indexRef specified_by_policy_year",
			func(x any) any {
				return rules([]any{map[string]any{"name": "ST", "method": "cap", "term_months": 12.0, "index": map[string]any{"specified_by_policy_year": x},
					"cap_by_policy_year": []any{0.06}, "option_budget_pct_by_policy_year": []any{0.03}}})
			}, true},
	}
	// Sites with no block of their own: each draws a list only, whatever the
	// key.
	want := map[string]bool{
		"editors.js fieldEditor":      false, // an asset class's list by projection year
		"guarantees.js guaranteeForm": false, // a secondary guarantee's lists
		"widgets.js listHooks.field":  false, // a list that is a field's whole value
	}
	for _, b := range blocks {
		if was, ok := want[b.site]; ok && was != b.reads {
			t.Errorf("%s draws lists that take different sources", b.site)
		}
		want[b.site] = b.reads
		for name, x := range map[string]any{"list": []any{0.5, 0.6}, "table": map[string]any{"from_table": "years.csv"}, "column": map[string]any{"from_inforce": "face"}} {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "years.csv"), []byte("policy_year,rate\n1,0.5\n2,0.6\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			values := load(b.file)
			values[b.key] = b.value(x)
			text, err := emitAssumptions(values, dir)
			if err == nil {
				p := filepath.Join(dir, "out.yaml")
				if err := os.WriteFile(p, text, 0o644); err != nil {
					t.Fatal(err)
				}
				_, err = assumptions.LoadBasis(p)
			}
			if ok := name == "list" || b.reads; (err == nil) != ok {
				t.Errorf("%s, a %s: saves and loads %v, want %v: %v", b.key, name, err == nil, ok, err)
			}
		}
	}

	// The page's own word for it, at every place that draws such a list.
	got := listSites(t)
	for site, reads := range got {
		if w, known := want[site]; !known {
			t.Errorf("%s draws a list by year: add its block above", site)
		} else if reads != w {
			t.Errorf("%s offers a table file and a column: %v; the save takes them: %v", site, reads, w)
		}
	}
	for site := range want {
		if _, ok := got[site]; !ok {
			t.Errorf("%s draws no list by year now: drop it here", site)
		}
	}
}

// listSites are the places in the pages' scripts that draw a list by year
// through leafSchedule, each with whether it says reads: true: a call of it
// ("facecash.js pctBody", the file and its top-level function) and a list
// part of a block's form ("widgets.js art rates", the part after them; the
// form itself, sub, only passes the part's word on). A reads: anywhere else
// fails.
func listSites(t *testing.T) map[string]bool {
	t.Helper()
	var (
		top   = regexp.MustCompile(`^(?:export )?(?:async )?(?:const|let|function) (\w+)|^(\w+\.\w+) = `)
		note  = regexp.MustCompile(`(?:^|\s)//.*$`)
		part  = regexp.MustCompile(`\["(\w+)", "[^"]*", "vector"([^\]]*)\]`)
		call  = regexp.MustCompile(`\bleafSchedule\(`)
		reads = regexp.MustCompile(`(?:[{,]|^)\s*reads\s*:\s*`)
	)
	out := map[string]bool{}
	err := filepath.WalkDir("web", func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(path) != ".js" {
			return err
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel("web", path)
		file, at := filepath.ToSlash(rel), ""
		calls, words := map[string]bool{}, map[string]int{}
		for _, line := range strings.Split(string(raw), "\n") {
			line = note.ReplaceAllString(line, "")
			if m := top.FindStringSubmatch(line); m != nil {
				at = file + " " + m[1] + m[2]
			}
			if at == "widgets.js leafSchedule" || at == "widgets.js sub" {
				continue // the field itself, and the form passing the part's word on
			}
			if call.MatchString(line) {
				calls[at] = true
			}
			words[at] += len(reads.FindAllString(line, -1))
			for _, m := range part.FindAllStringSubmatch(line, -1) {
				site := at + " " + m[1]
				if _, twice := out[site]; twice {
					t.Errorf("%s is drawn twice: this test tells a list by its place", site)
				}
				out[site] = strings.Contains(m[2], "reads: true")
				words[at] -= len(reads.FindAllString(m[2], -1))
			}
		}
		for site := range calls {
			out[site] = words[site] > 0
			delete(words, site)
		}
		for site, n := range words {
			if n != 0 {
				t.Errorf("%s says reads: of no list this test finds", site)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}
