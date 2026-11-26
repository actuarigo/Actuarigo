package projection

import "reflect"

// sizeOf is the memory v holds: its slices' elements, through pointers,
// structs and maps, and the headers. It measures an allocated aggregate or
// cash flow buffer for the in-flight limits (yamlx.MaxInFlightBytes), not
// a hot path.
func sizeOf(v reflect.Value) int64 {
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		if v.IsNil() {
			return 0
		}
		return sizeOf(v.Elem()) + int64(v.Type().Size())
	case reflect.Struct:
		var n int64
		for i := range v.NumField() {
			n += sizeOf(v.Field(i))
		}
		return n
	case reflect.Slice:
		n := int64(v.Type().Size())
		elem := v.Type().Elem()
		switch elem.Kind() {
		case reflect.Pointer, reflect.Struct, reflect.Slice, reflect.Map, reflect.Interface, reflect.String:
			for i := range v.Len() {
				n += sizeOf(v.Index(i))
			}
		default:
			n += int64(v.Cap()) * int64(elem.Size())
		}
		return n
	case reflect.Map:
		n := int64(v.Type().Size())
		it := v.MapRange()
		for it.Next() {
			n += sizeOf(it.Key()) + sizeOf(it.Value())
		}
		return n
	case reflect.String:
		return int64(v.Len()) + int64(v.Type().Size())
	}
	return int64(v.Type().Size())
}

// ModelPointBytes is about the memory a model point holds (sizeOf): what
// the runner counts against the in-flight limit for the records it holds
// to project again (internal/runner/heldrecords.go).
func ModelPointBytes(mp *ModelPoint) int64 { return sizeOf(reflect.ValueOf(mp).Elem()) }
