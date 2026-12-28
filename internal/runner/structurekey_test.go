package runner

import (
	"reflect"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// Every field of a model's structure moves a reporting line's structure key
// (held by every solve of its block), but those listed here with the key
// that holds them, or why none does. A new field fails until it does one.
func TestStructureFieldsKeyed(t *testing.T) {
	elsewhere := map[string]string{
		"Files":                "the files' bytes: what they say is in the fields",
		"Blocks.LinesFrom":     "how the lines were given: a label",
		"Segments.OpeningCash": "the block solve's key (AssetInputsKey)",
	}
	fill := func() *projection.Structure {
		return &projection.Structure{Group: &projection.Group{}, Entities: []projection.Entity{{}}, Blocks: []projection.Block{{}}, Segments: []projection.Segment{{}}}
	}
	before, err := reportingStructureKey(fill())
	if err != nil {
		t.Fatal(err)
	}
	var walk func(at string, x reflect.Type, get func(*projection.Structure) reflect.Value)
	walk = func(at string, x reflect.Type, get func(*projection.Structure) reflect.Value) {
		for i := range x.NumField() {
			f, name := x.Field(i), at+x.Field(i).Name
			if !f.IsExported() {
				continue
			}
			field := func(st *projection.Structure) reflect.Value { return get(st).Field(i) }
			switch v := field(fill()); {
			case v.Kind() == reflect.Slice && v.Len() > 0:
				walk(name+".", f.Type.Elem(), func(st *projection.Structure) reflect.Value { return field(st).Index(0) })
				continue
			case v.Kind() == reflect.Pointer && !v.IsNil():
				walk(name+".", f.Type.Elem(), func(st *projection.Structure) reflect.Value { return field(st).Elem() })
				continue
			}
			st := fill()
			switch v := field(st); v.Kind() {
			case reflect.String:
				v.SetString("x")
			case reflect.Bool:
				v.SetBool(true)
			case reflect.Float64:
				v.SetFloat(1)
			case reflect.Slice:
				v.Set(reflect.MakeSlice(v.Type(), 1, 1))
			case reflect.Map:
				v.Set(reflect.MakeMap(v.Type()))
				v.SetMapIndex(reflect.Zero(v.Type().Key()), reflect.Zero(v.Type().Elem()))
			default:
				t.Errorf("%s: a %s this test cannot change", name, v.Kind())
				continue
			}
			after, err := reportingStructureKey(st)
			if err != nil {
				t.Fatal(err)
			}
			if _, ok := elsewhere[name]; ok == (after != before) {
				t.Errorf("%s: moves the key %v, listed as held elsewhere %v", name, after != before, ok)
			}
		}
	}
	walk("", reflect.TypeFor[projection.Structure](), func(st *projection.Structure) reflect.Value { return reflect.ValueOf(st).Elem() })
}
