package gui

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// The comparisons of the sibling walk (TestSiblingEditKeepsEveryRead): each
// is "" when a save changed the edited number and nothing else.

// editDiff compares a file's text before and after a save that edits the
// number at a path of a block from was to now: every line the same, byte
// for byte, but the number's one, which differs in the number alone.
func editDiff(before, after, path string, was, now any) string {
	a, b := strings.Split(before, "\n"), strings.Split(after, "\n")
	if len(a) != len(b) {
		return fmt.Sprintf("the file had %d lines, now %d", len(a), len(b))
	}
	one := func(v any) any { // a list by policy year's one year
		if l, ok := v.([]any); ok && len(l) == 1 {
			return l[0]
		}
		return v
	}
	leaf := path[strings.LastIndex(path, ".")+1:]
	number := regexp.MustCompile(`^(\s*(?:- )*(?:` + regexp.QuoteMeta(leaf) + `:\s*)?\[?)(-?[0-9][0-9.eE+-]*)(.*)$`)
	edited := 0
	for i := range a {
		if a[i] == b[i] {
			continue
		}
		x, y := number.FindStringSubmatch(a[i]), number.FindStringSubmatch(b[i])
		if x == nil || y == nil || x[1] != y[1] || x[3] != y[3] || !sameText(x[2], one(was)) || !sameText(y[2], one(now)) {
			return fmt.Sprintf("line %d was %q, now %q", i+1, a[i], b[i])
		}
		edited++
	}
	if edited != 1 {
		return fmt.Sprintf("the edit is on %d lines, want 1", edited)
	}
	return ""
}

func sameText(text string, v any) bool {
	x, err := yamlx.ParseFinite(text)
	y, err2 := num(v)
	return err == nil && err2 == nil && x == y
}

// valueDiff is the first place two decoded files differ.
func valueDiff(at string, a, b any) string {
	switch x := a.(type) {
	case map[string]any:
		y, ok := b.(map[string]any)
		if !ok {
			break
		}
		for _, k := range slices.Sorted(keysOf(x, y)) {
			if _, ok := x[k]; !ok {
				return fmt.Sprintf("%s.%s is new: %v", at, k, y[k])
			}
			if _, ok := y[k]; !ok {
				return fmt.Sprintf("%s.%s is gone: %v", at, k, x[k])
			}
			if d := valueDiff(at+"."+k, x[k], y[k]); d != "" {
				return d
			}
		}
		return ""
	case []any:
		y, ok := b.([]any)
		if !ok || len(x) != len(y) {
			break
		}
		for i := range x {
			if d := valueDiff(fmt.Sprintf("%s[%d]", at, i), x[i], y[i]); d != "" {
				return d
			}
		}
		return ""
	}
	if !sameValue(a, b) {
		return fmt.Sprintf("%s was %v, now %v", at, a, b)
	}
	return ""
}

func keysOf(ms ...map[string]any) func(func(string) bool) {
	return func(yield func(string) bool) {
		seen := map[string]bool{}
		for _, m := range ms {
			for k := range m {
				if !seen[k] {
					seen[k] = true
					if !yield(k) {
						return
					}
				}
			}
		}
	}
}

// ownDiff compares what a sensitivity's file itself holds before and after
// a save that links its field to the product: outside the field the same
// values, in it no key the file did not hold but, on its blank (~), one
// that gives a number the item holds its meaning (assumptions.ItemKeys: a
// rate is held with what it is charged on).
func ownDiff(before, after, field string) string {
	parse := func(text string) (rest map[string]any, own any) {
		if err := yamlx.Unmarshal([]byte(text), &rest); err != nil {
			return nil, err
		}
		own, _ = lookup(rest, field)
		setRaw(rest, field, nil)
		return rest, own
	}
	was, had := parse(before)
	now, has := parse(after)
	if d := valueDiff("", jsonRound(was), jsonRound(now)); d != "" {
		return "the file's own keys outside the field: " + d
	}
	held, holds := map[string]any{}, map[string]any{}
	ownKeys("", had, func(k string, v any) { held[k] = v })
	ownKeys("", has, func(k string, v any) { holds[k] = v })
	meanings := assumptions.ItemKeys(field)
	split := func(k string) (item, key string) {
		i := strings.LastIndex(k, "]") + 1
		return k[:i], strings.TrimPrefix(k[i:], ".")
	}
	var fresh []string
	for k, v := range holds {
		if _, ok := held[k]; ok {
			continue
		}
		item, key := split(k)
		needed := false
		for other := range holds {
			i, number := split(other)
			needed = needed || i == item && slices.Contains(meanings[number].All(), key)
		}
		if v != nil || !needed {
			fresh = append(fresh, k)
		}
	}
	slices.Sort(fresh)
	if len(fresh) > 0 {
		return fmt.Sprintf("the file holds %v, which it did not", fresh)
	}
	return ""
}

// ownKeys are the keys a field's value holds, an item's under its name,
// however the list is written (whole, or by its items' names); a block
// given as one rule is the block. A read or a rule is its key's value.
func ownKeys(at string, v any, add func(key string, v any)) {
	switch x := v.(type) {
	case map[string]any:
		if x["from_table"] != nil || x["from_inforce"] != nil {
			add(at, v)
			return
		}
		for k, e := range x {
			if k == yamlx.ChangeByName || k == yamlx.ReplaceByName {
				ownKeys(at, e, add)
				continue
			}
			ownKeys(at+"."+k, e, add)
		}
	case []any:
		for _, e := range x {
			m, _ := e.(map[string]any)
			name, _ := m["name"].(string)
			switch block, _ := m["value"].(map[string]any); {
			case name != "":
				ownKeys(at+"["+name+"]", m, add)
			case block != nil:
				ownKeys(at, block, add)
			default:
				add(at, v)
				return
			}
		}
	default:
		add(at, v)
	}
}

// putInner sets the number a block holds at a path.
func putInner(block map[string]any, path string, x any) bool {
	parts := strings.Split(path, ".")
	for _, p := range parts[:len(parts)-1] {
		if block, _ = block[p].(map[string]any); block == nil {
			return false
		}
	}
	leaf := parts[len(parts)-1]
	if _, ok := block[leaf]; !ok {
		return false
	}
	block[leaf] = x
	return true
}

// The comparisons themselves: each break of a save is found.
func TestSiblingComparisonsBite(t *testing.T) {
	const file = "# note\na:\n  items:\n    - name: x\n      rate: {columns: {g: sex}, from_table: \"f.csv\"}   # as filed\n      to_policy_year: 9\n      fee: 0.04\n"
	edited := strings.Replace(file, "fee: 0.04", "fee: 0.03", 1)
	if d := editDiff(file, edited, "fee", 0.04, 0.03); d != "" {
		t.Errorf("the edit alone: %s", d)
	}
	for name, text := range map[string]string{
		"a value beside it changed": strings.Replace(edited, "year: 9", "year: 8", 1),
		"a comment dropped":         strings.Replace(edited, "   # as filed", "", 1),
		"the top note dropped":      strings.TrimPrefix(edited, "# note\n"),
		"a read's keys reordered":   strings.Replace(edited, "{columns: {g: sex}, from_table: \"f.csv\"}", "{from_table: \"f.csv\", columns: {g: sex}}", 1),
		"two lines swapped":         strings.Replace(edited, "      to_policy_year: 9\n      fee: 0.03\n", "      fee: 0.03\n      to_policy_year: 9\n", 1),
		"a number respelled":        strings.Replace(edited, "year: 9", "year: 9.0", 1),
		"the edit not made":         file,
	} {
		if editDiff(file, text, "fee", 0.04, 0.03) == "" {
			t.Errorf("%s: not found", name)
		}
	}
	doc := func(text string) any {
		var v any
		if err := yamlx.Unmarshal([]byte(text), &v); err != nil {
			t.Fatal(err)
		}
		return jsonRound(v)
	}
	if valueDiff("", doc(edited), doc(strings.Replace(edited, "year: 9", "year: 8", 1))) == "" || valueDiff("", doc(edited), doc(strings.Replace(edited, "      to_policy_year: 9\n", "", 1))) == "" {
		t.Error("a value changed or gone: not found")
	}
	linked := "a:\n  items:\n    change_by_name:\n      - name: x\n        fee: 0.03\n"
	if d := ownDiff(file, linked, "a.items"); d != "" {
		t.Errorf("the list linked: %s", d)
	}
	if ownDiff(file, linked+"        extra: 1\n", "a.items") == "" || ownDiff(file, linked+"b: 1\n", "a.items") == "" {
		t.Error("a key the file did not hold: not found")
	}
	rate := func(more string) string {
		return "expenses:\n  items:\n    change_by_name:\n      - {name: a, rate: 0.03" + more + "}\n"
	}
	const whole = "expenses:\n  items: [{name: a, rate: 0.04}]\n"
	if d := ownDiff(whole, rate(", counts_as: ~"), "expenses.items"); d != "" {
		t.Errorf("a rate held with what it counts as: %s", d)
	}
	if ownDiff(whole, rate(", counts_as: acquisition"), "expenses.items") == "" || ownDiff(whole, rate(", to_policy_year: ~"), "expenses.items") == "" {
		t.Error("a key the rate does not need: not found")
	}
}
