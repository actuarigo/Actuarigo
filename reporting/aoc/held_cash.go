package aoc

import (
	"fmt"
	"reflect"
	"slices"

	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/goccy/go-yaml"
)

// restoreHeldCash changes only the standalone cash fields that the expected
// snapshot actually rolled. Other structure remains at its existing rung.
func (r *rolled) restoreHeldCash(st *store.Store, held, current InputSet) (InputSet, []string, error) {
	if len(r.cashFields) == 0 {
		return held, nil, nil
	}
	out := held.clone()
	var notes []string
	paths := make([]string, 0, len(r.cashFields))
	for path := range r.cashFields {
		paths = append(paths, path)
	}
	slices.Sort(paths)
	for _, path := range paths {
		old, ok := held.files[path]
		if !ok {
			return held, nil, fmt.Errorf("held cash state file %s is missing", path)
		}
		own, ok := current.files[path]
		if !ok {
			notes = append(notes, fmt.Sprintf("cash: prior state %s retained until closing because its current structure destination changed; no cash transfer inferred", path))
			continue
		}
		names := slices.Clone(r.cashFields[path])
		if r.actualCash != nil {
			names = slices.DeleteFunc(names, func(name string) bool {
				if r.actualCash[name] {
					return false
				}
				notes = append(notes, fmt.Sprintf("cash: segment %s retains prior rolled cash until closing because its membership changed; no cash transfer inferred", name))
				return true
			})
		}
		if len(names) == 0 {
			continue
		}
		before, e := blobBytes(st, old.hash)
		if e != nil {
			return held, nil, e
		}
		source, e := blobBytes(st, own.hash)
		if e != nil {
			return held, nil, e
		}
		body, e := restoreCashFields(before, source, names)
		if e != nil {
			return held, nil, fmt.Errorf("cash state %s: %w", path, e)
		}
		h, e := put(st, body)
		if e != nil {
			return held, nil, e
		}
		old.hash = h
		out.files[path] = old
		notes = append(notes, fmt.Sprintf("cash: %s's standalone opening_cash presence/value restored from this period for segments %v; other structure retained", path, names))
	}
	return out, notes, nil
}

func restoreCashFields(held, current []byte, names []string) ([]byte, error) {
	if len(names) == 0 {
		return held, nil
	}
	decode := func(body []byte) (yaml.MapSlice, []any, int, error) {
		var doc yaml.MapSlice
		if e := yamlx.Unmarshal(body, &doc, yaml.UseOrderedMap()); e != nil {
			return nil, nil, 0, e
		}
		i := slices.IndexFunc(doc, func(x yaml.MapItem) bool { return x.Key == "segments" })
		if i < 0 {
			return nil, nil, 0, fmt.Errorf("segment declaration is missing")
		}
		list, ok := doc[i].Value.([]any)
		if !ok {
			return nil, nil, 0, fmt.Errorf("invalid segment list")
		}
		return doc, list, i, nil
	}
	dst, rows, at, e := decode(held)
	if e != nil {
		return nil, e
	}
	sourceDoc, source, _, e := decode(current)
	if e != nil {
		return nil, e
	}
	member := func(rows []any, name string) (yaml.MapSlice, int, error) {
		var found yaml.MapSlice
		at := -1
		for i, row := range rows {
			m, ok := row.(yaml.MapSlice)
			if !ok {
				return nil, 0, fmt.Errorf("invalid segment row")
			}
			for _, field := range m {
				if field.Key == "name" && field.Value == name {
					if at >= 0 {
						return nil, 0, fmt.Errorf("segment %s is ambiguous", name)
					}
					found, at = m, i
				}
			}
		}
		if at < 0 {
			return nil, 0, fmt.Errorf("segment %s is missing or renamed", name)
		}
		return found, at, nil
	}
	field := func(m yaml.MapSlice, key string) (any, int) {
		for i, f := range m {
			if f.Key == key {
				return f.Value, i
			}
		}
		return nil, -1
	}
	for _, name := range names {
		target, j, e := member(rows, name)
		if e != nil {
			return nil, e
		}
		own, _, e := member(source, name)
		if e != nil {
			return nil, e
		}
		for _, key := range []string{"entity", "portfolios", "where"} {
			a, _ := field(target, key)
			b, _ := field(own, key)
			if !reflect.DeepEqual(a, b) {
				return nil, fmt.Errorf("segment %s changes %s; cash membership cannot be mapped implicitly", name, key)
			}
		}
		value, from := field(own, "opening_cash")
		_, to := field(target, "opening_cash")
		switch {
		case from < 0 && to >= 0:
			target = slices.Delete(target, to, to+1)
		case from >= 0 && to < 0:
			target = append(target, yaml.MapItem{Key: "opening_cash", Value: value})
		case from >= 0:
			target[to].Value = value
		}
		rows[j] = target
	}
	dst[at].Value = rows
	// When cash was the only difference, retain the current file's exact
	// bytes too: its content identity must not change from serialization.
	if reflect.DeepEqual(dst, sourceDoc) {
		return current, nil
	}
	return yaml.Marshal(dst)
}
