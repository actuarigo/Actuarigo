package gui

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Test helpers kept from the required-input checks (gone in UI02_2a): a
// feature holding a value, a value condition holding.

// featureHeld reports whether a feature holds a value: one of its fields
// for the product is set and not its none-value.
func featureHeld(name string, values map[string]any, product string) bool {
	i := slices.IndexFunc(features, func(ft feature) bool { return ft.Name == name })
	if i < 0 {
		return false
	}
	ft := features[i]
	for _, f := range assumptionFields {
		if f.Feature != name || !f.appliesTo(product) || values[f.Key] == nil {
			continue
		}
		none, hasNone := ft.None[f.Key]
		if !hasNone || !sameValue(ruleValue(values[f.Key]), jsonRound(none)) {
			return true
		}
	}
	return false
}

// ruleValue is a value's single rule's value, or the value itself.
func ruleValue(v any) any {
	if rules, ok := v.([]any); ok && len(rules) == 1 {
		if r, ok := rules[0].(map[string]any); ok {
			if w, _ := r["when"].(map[string]any); len(w) == 0 {
				if _, has := r["value"]; has {
					return r["value"]
				}
			}
		}
	}
	return v
}

// valueHolds reports whether a key's value (its default when the page
// leaves it out) is one of the condition's a|b, as form.js's holds reads
// it.
func valueHolds(w *shownWhen, values map[string]any) bool {
	v := values[w.Key]
	if v == nil {
		if f, ok := fieldByKey(w.Key); ok {
			v = jsonRound(f.Default)
		}
	}
	v = ruleValue(v)
	if v == nil {
		return false
	}
	got := fmt.Sprint(v)
	if b, ok := v.(bool); ok {
		got = strconv.FormatBool(b)
	}
	return slices.Contains(strings.Split(w.Value, "|"), got)
}
