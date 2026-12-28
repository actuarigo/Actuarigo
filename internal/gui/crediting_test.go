package gui

import (
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/financials"
	"github.com/actuarigo/actuarigo/projection"
)

// The read-back takes a crediting block's per-policy numbers from the loader's
// declaration, the same for every such block, and a rate's blank for its 0.
func TestCreditingLeavesAreTheLoaders(t *testing.T) {
	got := creditingLeaves()
	if !slices.Contains(got, "renewal.spread") {
		t.Fatalf("no renewal.spread in %v", got)
	}
	for _, block := range assumptions.CreditingBlocks {
		var want []string
		for _, n := range assumptions.BlockNumbers() {
			if n.Block == block {
				want = append(want, n.Key)
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: the loader reads %v per policy, the read-back %v", block, want, got)
		}
	}
	blank, err := assumptions.ReadCrediting([]byte("{floor: 0}"), "crediting")
	if err != nil {
		t.Fatal(err)
	}
	zero, err := assumptions.ReadCrediting([]byte("{floor: 0, stub: {rate: 0}, renewal: {rate: 0}}"), "crediting")
	if err != nil {
		t.Fatal(err)
	}
	if blank.Stub != zero.Stub || blank.Renewal != zero.Renewal {
		t.Errorf("a blank rate is read as %+v and %+v, not 0", blank.Stub, blank.Renewal)
	}
}

// The rows of a number per name (web/bylinerates.js mapRows: NUMBER_ONLY)
// offer a typed number only, as their loaders read a map of numbers and no
// table or column. The keys are those the pages give mapRows: by the widgets
// drawn with it, as the layouts name them, and by itemgroups.js's NAMES. A
// new caller, or a key whose loader takes something else, fails here.
func TestNumberPerNameLoaders(t *testing.T) {
	keys, widgets := map[string]bool{}, map[string]bool{}
	comment := regexp.MustCompile(`(?m)//.*$`)
	call, editor := regexp.MustCompile(`(function )?\bmapRows\(`), regexp.MustCompile(`registerEditor\("(\w+)", \([^)]*\) => mapRows\(`)
	err := fs.WalkDir(webFS, "web", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".js") {
			return err
		}
		raw, err := fs.ReadFile(webFS, path)
		if err != nil {
			return err
		}
		text, calls := comment.ReplaceAllString(string(raw), ""), 0
		for _, m := range call.FindAllStringSubmatch(text, -1) {
			if m[1] == "" {
				calls++
			}
		}
		for _, m := range editor.FindAllStringSubmatch(text, -1) {
			widgets[m[1]] = true
			calls--
		}
		if path == "web/itemgroups.js" {
			calls--
			names := regexp.MustCompile(`const NAMES = \{([^}]*)\}`).FindStringSubmatch(text)
			if names == nil {
				t.Fatal("itemgroups.js has no NAMES")
			}
			for _, m := range regexp.MustCompile(`(\w+):`).FindAllStringSubmatch(names[1], -1) {
				keys[m[1]] = true
			}
		}
		if calls != 0 {
			t.Errorf("%s has %d calls of mapRows this test does not read the keys of: add them, so each is held to its loader", path, calls)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	set := regexp.MustCompile(`case ("[^:\n]*"):\n\s*it\.Widget[^\n]* = "(\w+)"`)
	given := map[string]int{}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		text := comment.ReplaceAllString(string(raw), "")
		for w := range widgets {
			given[w] += strings.Count(text, `"`+w+`"`)
		}
		for _, m := range set.FindAllStringSubmatch(text, -1) {
			if widgets[m[2]] {
				given[m[2]]--
				for k := range strings.SplitSeq(m[1], ", ") {
					keys[strings.Trim(k, `"`)] = true
				}
			}
		}
	}
	for w, n := range given {
		if n != 0 {
			t.Errorf("a layout gives the widget %s to a key this test does not read (%d)", w, n)
		}
	}
	if len(widgets) == 0 || !keys["nier_by_line"] || !keys["weights"] {
		t.Fatalf("widgets %v, keys %v: the callers are not read", widgets, keys)
	}
	found := map[string]bool{}
	var walk func(typ reflect.Type, depth int)
	walk = func(typ reflect.Type, depth int) {
		for typ.Kind() == reflect.Pointer || typ.Kind() == reflect.Slice || typ.Kind() == reflect.Map {
			typ = typ.Elem()
		}
		if typ.Kind() != reflect.Struct || depth > 8 {
			return
		}
		for i := range typ.NumField() {
			f := typ.Field(i)
			name, _, _ := strings.Cut(f.Tag.Get("yaml"), ",")
			if keys[name] {
				found[name] = true
				if f.Type != reflect.TypeFor[map[string]float64]() {
					t.Errorf("%s of %s is read as %s, not a number per name: see what its rows offer (NUMBER_ONLY)", name, typ, f.Type)
				}
			}
			walk(f.Type, depth+1)
		}
	}
	walk(reflect.TypeOf(financials.FileShape()), 0)
	walk(reflect.TypeOf(assets.StrategyFileShape()), 0)
	for k := range keys {
		if !found[k] {
			t.Errorf("%s is drawn by mapRows but is in neither the financials' nor a strategy's file: walk its loader's shape too", k)
		}
	}
}

// The Crediting block's read-back (SPEC_V15): the rates in words, read
// through the loader, with what the in-force file holds of current rates;
// a loader error is on the rules' key.
func TestDescribeCrediting(t *testing.T) {
	const key = "account_value.crediting"
	f, ok := fieldByKey(key)
	if !ok {
		t.Fatal(key + " is not a field")
	}
	base := map[string]any{"guarantee_months": 12.0, "stub": map[string]any{"rate": 0.0425}, "issue": map[string]any{"rate": 0.045},
		"renewal": map[string]any{"tenor": "5y", "spread": -0.01}, "floor": 0.01, "ceiling": 0.20}
	with := func(edit func(m map[string]any)) map[string]any {
		m := map[string]any{}
		for k, v := range base {
			m[k] = v
		}
		edit(m)
		return m
	}
	for _, c := range []struct {
		name   string
		value  map[string]any
		ctx    map[string]any
		want   string
		errKey string
	}{
		{"the mockup", base, nil,
			"Policies earn 4.25% to the end of their 12-month period, then the 5-year scenario rate less 1%, never below the guaranteed 1% or above 20%. New sales start at 4.5%.", ""},
		{"in-force current rates, some blank", base, map[string]any{creditingCtxColumn: "CREDRATE", creditingCtxBlanks: 3.0},
			"Policies keep their current rate from the in-force file (4.25% where none is given) to the end of their 12-month period, then the 5-year scenario rate less 1%, never below the guaranteed 1% or above 20%. New sales start at 4.5%.", ""},
		{"in-force current rates, none blank", base, map[string]any{creditingCtxColumn: "CREDRATE", creditingCtxBlanks: 0.0},
			"Policies keep their current rate from the in-force file to the end of their 12-month period", ""},
		{"maintain current", with(func(m map[string]any) { delete(m, "renewal"); m["hold_stub"] = true }), map[string]any{creditingCtxColumn: "CREDRATE", creditingCtxBlanks: 0.0},
			"Policies keep their current rate from the in-force file for the whole projection, never below the guaranteed 1% or above 20%. New sales start at 4.5% and keep it.", ""},
		{"earned renewal, no ceiling", with(func(m map[string]any) {
			delete(m, "ceiling")
			delete(m, "issue")
			m["renewal"] = map[string]any{"earned_rate": map[string]any{"portfolio": "ALL", "income": "gross"}, "scalar": 0.9, "spread": -0.015}
		}), nil, "Policies earn 4.25% to the end of their 12-month period, then 0.9 × the gross earned rate less 1.5%, never below the guaranteed 1%.", ""},
		{"the floor read per policy", with(func(m map[string]any) {
			m["floor"] = map[string]any{"from_inforce": "guaranteed_min_rate", "default": 0.01}
		}), nil, "Policies earn 4.25% to the end of their 12-month period, then the 5-year scenario rate less 1%, never below each policy's guaranteed minimum from the in-force file (1% where none is given) or above 20%. New sales start at 4.5%.", ""},
		{"the floor read per policy, no default", with(func(m map[string]any) {
			m["floor"] = map[string]any{"from_inforce": "guaranteed_min_rate"}
		}), nil, "Policies earn 4.25% to the end of their 12-month period, then the 5-year scenario rate less 1%, never below each policy's guaranteed minimum from the in-force file or above 20%. New sales start at 4.5%.", ""},
		// Every number read per policy, named with its source (ACT-443).
		{"the spreads and the scale read per policy", with(func(m map[string]any) {
			m["renewal"] = map[string]any{"tenor": "5y", "scalar": map[string]any{"from_inforce": "scale"}, "spread": map[string]any{"from_table": "tables/spread.csv"}}
			delete(m, "issue")
		}), nil, "Policies earn 4.25% to the end of their 12-month period, then the 5-year scenario rate × a scale read per policy from the in-force column scale plus a spread read per policy from the table spread.csv, never below the guaranteed 1% or above 20%.", ""},
		{"the period, the floor, the ceiling and the at-issue rate from tables", with(func(m map[string]any) {
			m["guarantee_months"] = map[string]any{"from_table": "months.csv"}
			m["floor"] = map[string]any{"from_table": "floor.csv"}
			m["ceiling"] = map[string]any{"from_inforce": "cap", "default": 0.2}
			m["issue"] = map[string]any{"rate": map[string]any{"from_table": "new.csv"}}
		}), nil, "Policies earn 4.25% to the end of their guarantee period (read per policy from the table months.csv), then the 5-year scenario rate less 1%, never below each policy's guaranteed minimum from the table floor.csv or above a ceiling read per policy from the in-force column cap (a blank cell: 20%). New sales start at a rate read per policy from the table new.csv.", ""},
		{"an earned stub", with(func(m map[string]any) { m["stub"] = map[string]any{"earned_rate": "portfolio"} }), nil, "", key},
	} {
		values := map[string]any{key: []any{map[string]any{"when": map[string]any{}, "value": c.value}}}
		for k, v := range c.ctx {
			values[k] = v
		}
		d := describeCrediting(f, projection.ProductFDA, values, key)
		if c.errKey != "" {
			if len(d.Errors) == 0 || d.Errors[0].Key != c.errKey || !strings.Contains(d.Errors[0].Message, "stub") {
				t.Errorf("%s: errors %+v, want one on %s", c.name, d.Errors, c.errKey)
			}
			continue
		}
		if len(d.Errors) != 0 || !strings.HasPrefix(d.Text, c.want) {
			t.Errorf("%s: %q (%v), want %q", c.name, d.Text, d.Errors, c.want)
		}
	}
}
