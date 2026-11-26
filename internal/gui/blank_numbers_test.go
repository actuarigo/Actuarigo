package gui

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// A number the page starts blank (UI02_2d: Defaulted, a numeric Default)
// is left out of a new file; the file must mean the same as one that holds
// the Default: the loader reads a key left out as its Default.
func TestBlankNumbersLoadAtDefault(t *testing.T) {
	checked := 0
	for _, p := range projection.ProductTypes {
		l, ok := productLayouts[p]
		if !ok {
			continue
		}
		dir := t.TempDir()
		base := minimalLiability(t, p)
		basePath := writeDoc(t, dir, "base.yaml", base)
		want, err := loadLiability(p, basePath)
		if err != nil {
			t.Fatalf("%s: %v", p, err)
		}
		seen := map[string]bool{}
		l.walk(func(it layoutItem, _ string) {
			f, ok := fieldByKey(it.Key)
			if !ok || !it.BlankStart || !startsBlankNumber(it.Key) || seen[it.Key] {
				return
			}
			seen[it.Key] = true
			// A key of an optional block the file does not have (dividends,
			// post_level_term: default 1, 2, 1 and 0 in the loader) would make
			// the block: not the key's own difference.
			if i := strings.LastIndex(it.Key, "."); i > 0 {
				if _, in := lookup(base, it.Key[:i]); !in {
					return
				}
			}
			doc := deepCopy(base).(map[string]any)
			setKey(doc, it.Key, f.Default)
			got, err := loadLiability(p, writeDoc(t, dir, "one.yaml", doc))
			if err != nil {
				return // a key this file's other choices do not take
			}
			checked++
			// (deep leaves strings out: a value given carries its key name for messages.)
			if deep(reflect.ValueOf(got)) != deep(reflect.ValueOf(want)) {
				t.Errorf("%s: %s left out and set to its default %v load differently", p, it.Key, f.Default)
			}
		})
	}
	if checked < 15 {
		t.Errorf("only %d keys checked", checked)
	}
}

// deep writes a value out in full, following pointers and reading
// unexported fields, so two loads compare by what they hold, not by address
// (a function value is written as present or not).
func deep(v reflect.Value) string {
	var b strings.Builder
	var walk func(v reflect.Value, depth int)
	walk = func(v reflect.Value, depth int) {
		if depth > 12 {
			b.WriteString("...")
			return
		}
		switch v.Kind() {
		case reflect.Ptr, reflect.Interface:
			if v.IsNil() {
				b.WriteString("nil")
				return
			}
			walk(v.Elem(), depth+1)
		case reflect.Struct:
			b.WriteString("{")
			for i := 0; i < v.NumField(); i++ {
				walk(v.Field(i), depth+1)
				b.WriteString(",")
			}
			b.WriteString("}")
		case reflect.Slice, reflect.Array:
			b.WriteString("[")
			for i := 0; i < v.Len(); i++ {
				walk(v.Index(i), depth+1)
				b.WriteString(",")
			}
			b.WriteString("]")
		case reflect.Map:
			keys := v.MapKeys()
			out := make([]string, 0, len(keys))
			for _, k := range keys {
				out = append(out, deep(k)+":"+deep(v.MapIndex(k)))
			}
			slices.Sort(out)
			b.WriteString("map" + strings.Join(out, ","))
		case reflect.Func:
			fmt.Fprintf(&b, "func(%v)", !v.IsNil())
		case reflect.Float32, reflect.Float64:
			fmt.Fprintf(&b, "%v", v.Float())
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
			fmt.Fprintf(&b, "%v", v.Int())
		case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
			fmt.Fprintf(&b, "%v", v.Uint())
		case reflect.Bool:
			fmt.Fprintf(&b, "%v", v.Bool())
		case reflect.String:
			b.WriteString("s")
		default:
			fmt.Fprintf(&b, "<%s>", v.Kind())
		}
	}
	walk(v, 0)
	return b.String()
}
