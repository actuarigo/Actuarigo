package gui

import "reflect"

// numericRuleBlank preserves source provenance for read-backs after the
// loader has replaced blanks with their declared numeric value. It does
// not choose a default or interpret an explicit zero as blank.
func numericRuleBlank(r rule) bool {
	if r.Raw != nil {
		return false
	}
	if r.Value == nil {
		return true
	}
	v := reflect.ValueOf(r.Value)
	return (v.Kind() == reflect.Slice || v.Kind() == reflect.Array) && v.Len() == 0
}

func numericSourceBlank(value any) bool {
	if value == nil {
		return true
	}
	rules, err := decodeRules(value)
	if err != nil {
		return false
	}
	for _, r := range rules {
		if !numericRuleBlank(r) {
			return false
		}
	}
	return true
}
