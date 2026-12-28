package gui

import (
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/assumptions"
)

// flatRateRefusal is why a liability save may not be written: a key whose
// loader takes only a table file (assumptionField.NoFlatRate, the bonus
// cash value table) given a number, in place of the file, as a varies-by
// rule's value or as an in-force code's table, or a scale or add, where
// the file the save would write (text) gives it differently from the file
// as it was (before; nil: none). A value the file already held is not the
// save's and does not stop it. nil when the save may be written.
func flatRateRefusal(before, text []byte) error {
	was, now := parsedDoc(before), parsedDoc(text)
	var errs []error
	for _, f := range assumptionFields {
		if !f.NoFlatRate {
			continue
		}
		v, ok := lookup(now, f.Key)
		if !ok || v == nil {
			continue
		}
		if old, had := lookup(was, f.Key); had && reflect.DeepEqual(old, v) {
			continue
		}
		for _, why := range notTables(v, "") {
			errs = append(errs, fmt.Errorf("%s: %s", f.Key, why))
		}
	}
	return errors.Join(errs...)
}

// notTables are the parts of a table key's value (a file, {file, between},
// a rule list or an in-force column's codes) that are not a table file,
// each said with where it is (at: "", "rule 2", "code GI").
func notTables(v any, at string) []string {
	where := func(s string) string {
		if at == "" {
			return s
		}
		return at + ": " + s
	}
	switch x := v.(type) {
	case nil:
		return nil
	case string:
		if _, ok := assumptions.FlatRate(x); ok {
			return []string{where(singleRate(strings.TrimSpace(x)))}
		}
		return nil
	case bool:
		return []string{where("give a table file")}
	case int, int64, uint64, float64:
		return []string{where(singleRate(fmt.Sprint(x)))}
	case []any:
		var out []string
		for i, r := range x {
			rule := fmt.Sprintf("rule %d", i+1)
			if at != "" {
				rule = at + ", " + rule
			}
			m, ok := r.(map[string]any)
			if !ok {
				out = append(out, notTables(r, rule)...)
				continue
			}
			out = append(out, notTables(m["value"], rule)...)
			if d, has := m["default"]; has {
				out = append(out, notTables(d, rule+", any other code")...)
			}
			if c, has := m["codes"]; has {
				out = append(out, codesNotTables(c, rule)...)
			}
		}
		return out
	case map[string]any:
		for _, op := range []string{"times", "plus"} {
			if _, has := x[op]; has {
				return []string{where("a table file cannot be scaled or added to: choose a table file")}
			}
		}
		if f, has := x["file"]; has {
			return notTables(f, at)
		}
		var out []string
		if c, has := x["codes"]; has {
			out = append(out, codesNotTables(c, at)...)
		}
		if d, has := x["default"]; has {
			out = append(out, notTables(d, joinAt(at, "any other code"))...)
		}
		return out
	}
	return nil
}

// codesNotTables are an in-force column's codes that do not name a table.
func codesNotTables(c any, at string) []string {
	m, ok := c.(map[string]any)
	if !ok {
		return nil
	}
	var out []string
	for _, code := range slices.Sorted(maps.Keys(m)) {
		out = append(out, notTables(m[code], joinAt(at, "code "+code))...)
	}
	return out
}

func joinAt(at, s string) string {
	if at == "" {
		return s
	}
	return at + ", " + s
}

// singleRate says a number given where only a table file loads.
func singleRate(r string) string {
	return fmt.Sprintf("takes a table file, not a single rate (%s): choose a table file", r)
}
