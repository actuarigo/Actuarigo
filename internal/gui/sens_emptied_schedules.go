package gui

// A schedule by policy year inside a list item (an income rider's share
// taking income, utilization_by_policy_year) that a sensitivity's save
// sends with no rate is the page's Default pick on it: written as left
// out, the item's key removed, which the loader reads as the key's blank
// (the field's Blank: for an income rider, no policy starts its
// withdrawals). An empty schedule never loads ("give at least one
// rate"), and a sensitivity's file that does not load stops the whole
// run (K64). A schedule with rates, an explicit zero ([0]) and rules that
// vary by policy are written as sent; Base (no override of the list) is
// not touched.
//
// Only a sensitivity's own file is rewritten here (leaveOut); a product's
// own page is not.

import "strconv"

// defaultEmptiedSchedules is values with every list item's emptied
// schedule by policy year left out, for the list keys in set; the lists it
// changes are copied, never edited in place. It returns the item keys it
// left out, as list[n].key.
func defaultEmptiedSchedules(values map[string]any, set map[string]bool) (map[string]any, []string) {
	var out map[string]any
	var left []string
	for key := range set {
		item, _ := listShape(key)
		if item == nil {
			continue
		}
		var vectors []string
		for _, f := range item {
			if f.Kind == kindVVector {
				vectors = append(vectors, f.Key)
			}
		}
		if len(vectors) == 0 {
			continue
		}
		v, changed, keys := withoutEmptied(values[key], key, vectors)
		if !changed {
			continue
		}
		if out == nil {
			out = make(map[string]any, len(values))
			for k, x := range values {
				out[k] = x
			}
		}
		out[key] = v
		left = append(left, keys...)
	}
	if out == nil {
		return values, nil
	}
	return out, left
}

// withoutEmptied is a list value (a list of items, or one block) with
// the emptied vectors left out of each item.
func withoutEmptied(v any, key string, vectors []string) (any, bool, []string) {
	item := func(m map[string]any, at string) (map[string]any, []string) {
		var gone []string
		for _, k := range vectors {
			if x, ok := m[k]; ok && emptiedSchedule(x) {
				gone = append(gone, at+"."+k)
			}
		}
		if len(gone) == 0 {
			return m, nil
		}
		c := make(map[string]any, len(m))
		for k, x := range m {
			c[k] = x
		}
		for _, k := range vectors {
			if x, ok := c[k]; ok && emptiedSchedule(x) {
				delete(c, k)
			}
		}
		return c, gone
	}
	switch x := v.(type) {
	case map[string]any:
		m, gone := item(x, key)
		return m, len(gone) > 0, gone
	case []any:
		var out []any
		var all []string
		for i, e := range x {
			m, ok := e.(map[string]any)
			if !ok {
				continue
			}
			c, gone := item(m, key+"["+strconv.Itoa(i)+"]")
			if len(gone) == 0 {
				continue
			}
			if out == nil {
				out = append([]any(nil), x...)
			}
			out[i] = c
			all = append(all, gone...)
		}
		if out == nil {
			return v, false, nil
		}
		return out, true, all
	}
	return v, false, nil
}

// emptiedSchedule reports whether a schedule's value has no rate at all:
// an empty list, or one rule for every policy holding an empty list (the
// page's flat([])). Rules that vary by policy are never emptied here: a
// rule with no rate there is the loader's to judge.
func emptiedSchedule(v any) bool {
	list, ok := v.([]any)
	if !ok {
		return false
	}
	if len(list) == 0 {
		return true
	}
	if len(list) != 1 {
		return false
	}
	r, ok := list[0].(map[string]any)
	if !ok {
		return false
	}
	if w, ok := r["when"].(map[string]any); r["when"] != nil && (!ok || len(w) > 0) {
		return false
	}
	val, ok := r["value"].([]any)
	return ok && len(val) == 0
}

// emptySchedulesLeft are the list items' schedules by policy year that
// still hold a rule with no rate once Default is read as left out (an
// emptied rule among rules that vary by policy, which has no blank to
// stand for): list[n].key. A sensitivity's save that would write one is
// refused while the file loads (docapi.go save): it would stop the run.
func emptySchedulesLeft(values map[string]any, set map[string]bool) []string {
	var out []string
	for key := range set {
		item, _ := listShape(key)
		for _, f := range item {
			if f.Kind != kindVVector {
				continue
			}
			check := func(m map[string]any, at string) {
				rules, ok := m[f.Key].([]any)
				if !ok {
					return
				}
				for _, r := range rules {
					if rm, ok := r.(map[string]any); ok {
						if v, ok := rm["value"].([]any); ok && len(v) == 0 {
							out = append(out, at+"."+f.Key)
							return
						}
					}
				}
			}
			switch x := values[key].(type) {
			case map[string]any:
				check(x, key)
			case []any:
				for i, e := range x {
					if m, ok := e.(map[string]any); ok {
						check(m, key+"["+strconv.Itoa(i)+"]")
					}
				}
			}
		}
	}
	return out
}
