package assumptions

// What a number of a list's item means depends on other keys of the item: a
// commission's rate on what it is charged on, a cap on the strategy's
// method and term. Each such field of the items' file structs says so in a
// tag, its keys dotted from the item and separated by commas:
//
//	meaning:"charged_on"   the number is one of these: 0.04 of premium
//	kindby:"method"        only items of some kinds take it; the loader
//	                       refuses it on the others
//
// A sensitivity that changes such a number holds the keys with it
// (yamlx.ChangeByName). Every choice an item has is named by a tag, or
// listed as giving no number its meaning (TestItemChoicesPlaced).

import (
	"reflect"
	"strings"
	"sync"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// ItemKeys are the keys that give each field of a list's items its meaning,
// by field (dotted), nil for a list with none; list is a dotted key
// (NamedLists).
func ItemKeys(list string) map[string]yamlx.FieldKeys {
	if keys := itemKeys()[list]; keys != nil {
		return keys
	}
	return itemKeys()[list[strings.LastIndex(list, ".")+1:]]
}

var itemKeys = sync.OnceValue(func() map[string]map[string]yamlx.FieldKeys {
	out := map[string]map[string]yamlx.FieldKeys{}
	for list, shape := range FileShapes() {
		fields := map[string]yamlx.FieldKeys{}
		fieldKeysOf(reflect.TypeOf(shape), "", fields)
		if len(fields) > 0 {
			out[list] = fields
		}
	}
	return out
})

func fieldKeysOf(t reflect.Type, at string, out map[string]yamlx.FieldKeys) {
	split := func(tag string) []string {
		if tag == "" {
			return nil
		}
		return strings.Split(tag, ",")
	}
	for i := range t.NumField() {
		f := t.Field(i)
		name, _, _ := strings.Cut(f.Tag.Get("yaml"), ",")
		if name == "" || name == "-" {
			continue
		}
		if k := (yamlx.FieldKeys{Kind: split(f.Tag.Get("kindby")), Meaning: split(f.Tag.Get("meaning"))}); len(k.All()) > 0 {
			out[at+name] = k
		}
		if ft := f.Type; ft.Kind() == reflect.Pointer && ft.Elem().Kind() == reflect.Struct && !strings.HasPrefix(ft.Elem().Name(), "Varying[") {
			fieldKeysOf(ft.Elem(), at+name+".", out)
		}
	}
}
