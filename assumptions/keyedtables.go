package assumptions

// Keyed tables: the tables a set of assumptions loads that start with key
// columns (sex, smoker, uw_class), one block of rows per combination
// (tables.go). A policy reads its own block, never another's: a policy
// with no smoker status reads the blank-smoker (composite) block, or, in a
// table without one, fails at run time. KeyedTablesOf lets a page tell
// which characteristics a basis varies by through its tables, and whether
// a policy left blank on one still finds its rates.

import (
	"reflect"
	"slices"
	"sort"
)

// KeyedTable is one keyed table a set of assumptions loads.
type KeyedTable struct {
	// Name is the table as it was loaded: its file.
	Name string `json:"name"`
	// Keys are its key columns, in header order (sex, smoker, uw_class;
	// sex alone for a table with a column per sex).
	Keys []string `json:"keys"`
	// Composite are the key columns among smoker and uw_class a policy
	// with that characteristic blank finds rates for: for each block
	// giving the column a value, the table also has the block with it
	// blank (a composite) and the other keys the same.
	Composite []string `json:"composite"`
	// blocks are its blocks' combinations and cols its key columns, for
	// the class check (has).
	blocks []TableKey
	cols   keyColumns
}

// has reports whether a policy with key k finds its block in the table:
// k masked to the table's key columns, as the lookup masks it.
func (k KeyedTable) has(key TableKey) bool {
	return slices.Contains(k.blocks, k.cols.mask(key))
}

// HasComposite reports whether a policy with col blank finds its rates in
// the table (Composite); true for a column the table is not keyed by.
func (k KeyedTable) HasComposite(col string) bool {
	return !slices.Contains(k.Keys, col) || slices.Contains(k.Composite, col)
}

// keyedTable is a table that may be keyed, as the walk sees it.
type keyedTable interface {
	keyedTable() (KeyedTable, bool)
}

// varyingValues is a Varying, as the walk sees it: its values.
type varyingValues interface {
	valuesAny() []any
}

func (v Varying[T]) valuesAny() []any {
	vs := v.Values()
	out := make([]any, len(vs))
	for i, x := range vs {
		out[i] = x
	}
	return out
}

// compositeKeys are the key columns a composite block can stand in for.
var compositeKeys = []string{"smoker", "uw_class"}

// composites lists the key columns among compositeKeys a policy with that
// column blank finds a block for (KeyedTable.Composite).
func (b *tableBlocks[T]) composites() []string {
	var out []string
	for _, c := range compositeKeys {
		if !slices.Contains(b.keys, c) {
			continue
		}
		ok := true
		for _, k := range b.order {
			blank := k
			if c == "smoker" {
				blank.Smoker = ""
			} else {
				blank.UWClass = ""
			}
			if _, has := b.blocks[blank]; !has {
				ok = false
				break
			}
		}
		if ok {
			out = append(out, c)
		}
	}
	return out
}

// keyedOf is the KeyedTable of a table named name with blocks b; false
// when it is unkeyed.
func keyedOf[T any](name string, b *tableBlocks[T]) (KeyedTable, bool) {
	if b == nil {
		return KeyedTable{}, false
	}
	return KeyedTable{Name: name, Keys: slices.Clone(b.keys), Composite: b.composites(), blocks: slices.Clone(b.order), cols: b.keyed}, true
}

func (t *SelectUltimateTable) keyedTable() (KeyedTable, bool) {
	if t == nil {
		return KeyedTable{}, false
	}
	return keyedOf(t.Name, t.blocks)
}

// KeyedTablesOf walks x (a basis, a treaty, any struct holding tables in
// exported fields, through pointers, slices, maps and the values of
// Varying assumptions) for the keyed tables it loads, each once (by name
// and keys), in the order found.
func KeyedTablesOf(x any) []KeyedTable {
	var out []KeyedTable
	walkKeyed(x, nil, func(k KeyedTable, _ bool) {
		if !slices.ContainsFunc(out, func(o KeyedTable) bool { return o.Name == k.Name && slices.Equal(o.Keys, k.Keys) }) {
			out = append(out, k)
		}
	})
	return out
}

// walkKeyed calls add with each keyed table x loads, in the order found
// (a table found twice is added twice), skipping the exported struct
// fields skip names. partial is set for a table found through a Varying
// that chooses between values (rules) one of which holds no keyed table
// (a flat rate, none, an unkeyed table): some policies then read no block
// of it.
func walkKeyed(x any, skip map[string]bool, add func(k KeyedTable, partial bool)) {
	type found struct {
		k       KeyedTable
		partial bool
	}
	// sink collects what a Varying's value finds, while one is walked;
	// nil adds at once.
	var sink *[]found
	emit := func(f found) {
		if sink != nil {
			*sink = append(*sink, f)
			return
		}
		add(f.k, f.partial)
	}
	seen := map[uintptr]bool{}
	kt := reflect.TypeFor[keyedTable]()
	vv := reflect.TypeFor[varyingValues]()
	var walk func(v reflect.Value) (hitSeen bool)
	walk = func(v reflect.Value) (hitSeen bool) {
		if !v.IsValid() || !v.CanInterface() {
			return false
		}
		if v.Type().Implements(kt) {
			if v.Kind() == reflect.Pointer && v.IsNil() {
				return false
			}
			if k, ok := v.Interface().(keyedTable).keyedTable(); ok {
				emit(found{k: k})
			}
			return false
		}
		// A table held by value whose methods are on its pointer (a
		// Varying[AgeRates]'s values): read through a copy.
		if v.Kind() != reflect.Pointer && reflect.PointerTo(v.Type()).Implements(kt) {
			p := reflect.New(v.Type())
			p.Elem().Set(v)
			return walk(p)
		}
		if v.Kind() != reflect.Pointer && v.Type().Implements(vv) {
			values := v.Interface().(varyingValues).valuesAny()
			if len(values) < 2 {
				for _, x := range values {
					hitSeen = walk(reflect.ValueOf(x)) || hitSeen
				}
				return hitSeen
			}
			// Several values: a value holding no keyed table makes every
			// table found here partial.
			outer, partial := sink, false
			var all []found
			for _, x := range values {
				var here []found
				sink = &here
				s := walk(reflect.ValueOf(x))
				hitSeen = hitSeen || s
				if len(here) == 0 && !s {
					partial = true
				}
				all = append(all, here...)
			}
			sink = outer
			for _, f := range all {
				f.partial = f.partial || partial
				emit(f)
			}
			return hitSeen
		}
		switch v.Kind() {
		case reflect.Pointer:
			if v.IsNil() {
				return false
			}
			if seen[v.Pointer()] {
				return true
			}
			seen[v.Pointer()] = true
			return walk(v.Elem())
		case reflect.Interface:
			if !v.IsNil() {
				return walk(v.Elem())
			}
		case reflect.Struct:
			for i := range v.NumField() {
				if f := v.Type().Field(i); f.IsExported() && !skip[f.Name] {
					hitSeen = walk(v.Field(i)) || hitSeen
				}
			}
		case reflect.Slice, reflect.Array:
			if k := v.Type().Elem().Kind(); k <= reflect.Complex128 || k == reflect.String {
				return false
			}
			for i := range v.Len() {
				hitSeen = walk(v.Index(i)) || hitSeen
			}
		case reflect.Map:
			keys := v.MapKeys()
			sort.Slice(keys, func(i, j int) bool { return keys[i].String() < keys[j].String() })
			for _, k := range keys {
				hitSeen = walk(v.MapIndex(k)) || hitSeen
			}
		}
		return hitSeen
	}
	walk(reflect.ValueOf(x))
}
