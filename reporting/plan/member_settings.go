package plan

import (
	"reflect"
	"slices"
	"strings"
)

// SettingReads lists the settings a step reads, once each, in stable order.
// The same inventory drives member resolution and its content keys.
func (s *Step) SettingReads() []string {
	var out []string
	var walk func(reflect.Value)
	walk = func(v reflect.Value) {
		if !v.IsValid() {
			return
		}
		switch v.Kind() {
		case reflect.Interface, reflect.Pointer:
			if !v.IsNil() {
				walk(v.Elem())
			}
		case reflect.String:
			name, ok := strings.CutPrefix(v.String(), "setting.")
			if !ok {
				_, name, ok = strings.Cut(v.String(), ".setting.")
			}
			if ok && settingName.MatchString(name) {
				out = append(out, name)
			}
		case reflect.Map:
			for _, k := range v.MapKeys() {
				walk(v.MapIndex(k))
			}
		case reflect.Slice, reflect.Array:
			for i := 0; i < v.Len(); i++ {
				walk(v.Index(i))
			}
		case reflect.Struct:
			for i := 0; i < v.NumField(); i++ {
				walk(v.Field(i))
			}
		}
	}
	for _, v := range []any{s.Scope, s.Snapshot, s.Run, s.Derived, s.Compose} {
		walk(reflect.ValueOf(v))
	}
	if s.WhenExpr != nil {
		sets, _ := s.WhenExpr.Refs()
		out = append(out, sets...)
	}
	slices.Sort(out)
	return slices.Compact(out)
}
