package gui

import (
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// refusedValues are the range errors (yamlx.ValueError) in after, the
// check of a file a save wrote, that are the save's own: values it set that
// break their range, or that their field cannot take (a fraction where a
// whole number is needed, a number where only a table file is read:
// ACT-258). Each is said with the words of its key and rule around it
// (yamlx.ValueMessagesInContext). nil when there are none.
//
// before is the check of the file as it was (nil: a new file), was and now
// the two files (nil: nothing written yet). An error is the save's when the
// save set the value it is about: put it at its key, in its item and rule,
// where the file did not hold it (changedValues). A wrong value the file
// held there already is not, when its error was there before, or an error
// now gone may have hidden it; nor is one in a table the save names, when
// its error was there before. With neither, the save made the value wrong
// (a rider's rate cleared beside its premium mode), and it is the save's.
func refusedValues(before, after error, was, now map[string]any) error {
	errs := yamlx.ValueMessagesInContext(after)
	if len(errs) == 0 {
		return nil
	}
	had := map[string]int{}
	for _, m := range yamlx.ValueMessagesInContext(before) {
		had[withoutPlace(m.Text)]++
	}
	var given []givenValue
	if now != nil {
		given = changedValues(was, now)
	}
	var gone *bool // an error of the old file is mended
	var out []error
	for _, m := range errs {
		k := withoutPlace(m.Text)
		same := had[k] > 0
		if same {
			had[k]--
		}
		set, exact := setBySave(m, given)
		if set && !exact && same {
			// In what a table the save names holds, or in a value scaled,
			// and wrong before it (a sensitivity's first copy of its
			// product's table).
			set = false
		} else if !set && !same {
			if gone == nil {
				_, g := errorsMoved(before, after)
				gone = &g
			}
			set = !*gone
		}
		if set {
			out = append(out, errors.New(m.Text))
		}
	}
	return errors.Join(out...)
}

// setBySave reports whether the save set the value m is about, one of
// given; exact is false when the file gives its key something else (a table
// holding the value, a value scaled to it).
func setBySave(m yamlx.ValueMessage, given []givenValue) (set, exact bool) {
	key := errorPlace.ReplaceAllString(m.Err.Key, "")
	key = key[strings.LastIndex(key, ".")+1:]
	// A value itself, else (a table's, one scaled) what the key is given.
	for _, exact = range []bool{true, false} {
		best, found := 0, false
		for _, v := range given {
			if !slices.Contains(v.keys, key) || exact && !v.is(m.Err) {
				continue
			}
			switch n := v.named(m.Text); {
			case !found || n > best:
				best, set, found = n, v.changed, true
			case n == best:
				set = set || v.changed
			}
		}
		if found {
			return set, exact
		}
	}
	// A key the check says in words of its own ("jump ratio").
	for _, v := range given {
		if v.changed && v.is(m.Err) {
			return true, true
		}
	}
	return false, false
}

// valuePlace is the place of a value in its list, at the end of a loader's
// message or before it (a rule's, a decoder's [line:column]): a rule put in
// or taken out above moves it, and the only rule left has none.
var valuePlace = regexp.MustCompile(` \((?:rule \d+(?:, table [^()]*)?|table [^()]*)\)$|\brule \d+: |\[\d+:\d+\] `)

// withoutPlace is a loader's message without the places in it.
func withoutPlace(text string) string {
	return errorPlace.ReplaceAllString(valuePlace.ReplaceAllString(text, ""), "#")
}

// givenValue is one number or text a file gives, at its keys from the top
// (a rule's value and a column's default at the key they are for), and
// whether a save set it.
type givenValue struct {
	keys    []string
	places  []string // its item's name and number, its rule or number in a list
	v       any
	changed bool
}

// is reports whether v is the value ve refuses. A blank is no text.
func (v givenValue) is(ve *yamlx.ValueError) bool {
	x, err1 := num(v.v)
	y, err2 := num(refusedValue(ve))
	if err1 == nil && err2 == nil {
		return x == y
	}
	text := func(v any) string {
		if v == nil {
			return ""
		}
		return strings.TrimSpace(fmt.Sprint(v))
	}
	a, b := text(v.v), text(ve.Value)
	return a == b || b != "" && path.Base(strings.ReplaceAll(a, `\`, "/")) == b // a table's file name
}

// named is how much of v's place text, a check's message, says: its keys
// for or against, its item and rule for it.
func (v givenValue) named(text string) int {
	text = strings.ToLower(text)
	n := 0
	for _, k := range v.keys {
		k = strings.ToLower(k)
		if strings.Contains(text, k) || strings.Contains(text, strings.ReplaceAll(k, "_", " ")) {
			n++
		} else {
			n--
		}
	}
	for _, p := range v.places {
		if _, rest, ok := strings.Cut(text, strings.ToLower(p)); ok && (rest == "" || !unicode.IsDigit(rune(rest[0]))) { // rule 1, not rule 12
			n++
		}
	}
	return n
}

// changedValues are the values now gives, each with whether was gave it
// there: at the same key, in the same item (its name) and the same rule
// (its conditions), wherever in their lists those are. An item or a rule
// renamed is the one of its list that is gone.
func changedValues(was, now map[string]any) []givenValue {
	var out []givenValue
	var walk func(old, v any, held bool, keys, places []string)
	list := func(old, v []any, held bool, keys, places []string) {
		from := itemsFrom(old, v)
		for i, x := range v {
			at := append(slices.Clip(places), fmt.Sprintf("[%d]", i), fmt.Sprintf("rule %d", i+1), fmt.Sprintf("number %d", i+1))
			if m, ok := x.(map[string]any); ok && m["name"] != nil {
				at = append(at, fmt.Sprint(m["name"]))
			}
			if from[i] < 0 {
				walk(nil, x, false, keys, at)
			} else {
				walk(old[from[i]], x, held, keys, at)
			}
		}
	}
	walk = func(old, v any, held bool, keys, places []string) {
		if l, ok := v.([]any); ok {
			o, isList := old.([]any)
			if !isList && held { // one value, now by rules
				o = []any{map[string]any{"value": old}}
			}
			list(o, l, held, keys, places)
			return
		}
		if o, ok := old.([]any); ok && held { // by rules, now one value
			list(o, []any{map[string]any{"value": v}}, held, keys, places)
			return
		}
		m, ok := v.(map[string]any)
		if !ok {
			if o, ok := old.(map[string]any); ok && len(o) == 1 { // a rule list's only value
				old = o["value"]
			}
			out = append(out, givenValue{keys, places, v, !held || !sameValue(old, v)})
			return
		}
		o, _ := old.(map[string]any)
		for k, x := range m {
			y, had := o[k]
			at := keys
			if k != "value" && k != "default" {
				at = append(slices.Clip(keys), k)
			}
			walk(y, x, held && had, at, places)
		}
	}
	walk(was, now, true, nil, nil)
	return out
}

// itemsFrom are, for each item of a list, the item of the old list it
// was, -1 for a new one: one just the same, else the one of its name or its
// rule's conditions, else the next one neither found.
func itemsFrom(old, now []any) []int {
	from := make([]int, len(now))
	used := make([]bool, len(old))
	for i := range from {
		from[i] = -1
	}
	pair := func(key func(any) (string, bool)) {
		at := map[string][]int{}
		for j, y := range old {
			if k, ok := key(y); ok && !used[j] {
				at[k] = append(at[k], j)
			}
		}
		for i, x := range now {
			if k, ok := key(x); ok && from[i] < 0 && len(at[k]) > 0 {
				from[i], used[at[k][0]] = at[k][0], true
				at[k] = at[k][1:]
			}
		}
	}
	pair(func(v any) (string, bool) {
		b, err := json.Marshal(v)
		return string(b), err == nil
	})
	pair(itemIdentity)
	pair(func(any) (string, bool) { return "", true })
	return from
}

// itemIdentity is what makes a list's item the same one: its name, else the
// conditions of a rule; ok is false for an item with neither.
func itemIdentity(v any) (string, bool) {
	m, ok := v.(map[string]any)
	if !ok {
		return "", false
	}
	if n := m["name"]; n != nil {
		return fmt.Sprint("name ", n), true
	}
	_, value := m["value"]
	_, table := m["from_table"]
	if !value && !table {
		return "", false
	}
	var when []string
	add := func(m map[string]any) {
		for k, x := range m {
			if k != "value" && k != "from_table" && k != "when" {
				when = append(when, fmt.Sprint(k, " ", x))
			}
		}
	}
	add(m)
	if w, ok := m["when"].(map[string]any); ok {
		add(w)
	}
	slices.Sort(when)
	return strings.Join(when, ", "), true
}
