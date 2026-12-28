// Package adequacy describes the optional US statutory close analysis.
// These calculations have not been vetted. Do not rely on them for valuation reporting.
package adequacy

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

const Key = "asset_adequacy"

type Election struct {
	Enabled    bool                `yaml:"enabled" json:"enabled" blank:"false" blankclass:"feature"`
	Sets       []string            `yaml:"sets" json:"sets"`
	Pools      map[string]Pool     `yaml:"pools" json:"pools"`
	Aggregates map[string][]string `yaml:"aggregates" json:"aggregates"`
	Detail     bool                `yaml:"detail" json:"detail" blank:"false" blankclass:"feature"`
}
type Pool struct {
	Blocks []string `yaml:"blocks" json:"blocks"`
}
type Files map[string]string

func PathKeys() []string {
	var keys []string
	for _, name := range slices.Sorted(maps.Keys(Headers)) {
		keys = append(keys, "at_close.*."+Key+".*."+name)
	}
	return keys
}

func Dated(dir string, raw any) (map[string]Files, error) {
	if raw == nil {
		return nil, nil
	}
	values, ok := raw.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("expected an entity map")
	}
	out := map[string]Files{}
	for _, entity := range slices.Sorted(maps.Keys(values)) {
		fields, ok := values[entity].(map[string]any)
		if strings.TrimSpace(entity) == "" || (!ok && values[entity] != nil) {
			return nil, fmt.Errorf("%q: expected an entity and its files", entity)
		}
		paths := Files{}
		for _, k := range slices.Sorted(maps.Keys(fields)) {
			path, ok := fields[k].(string)
			if Headers[k] == "" || (!ok && fields[k] != nil) {
				return nil, fmt.Errorf("%s: %s: expected a known file key and CSV path", entity, k)
			}
			if path = strings.TrimSpace(path); path != "" {
				paths[k] = yamlx.Resolve(dir, path)
			}
		}
		out[entity] = paths
	}
	return out, nil
}

func unique(ids []string, seen map[string]bool) error {
	for _, id := range ids {
		if strings.TrimSpace(id) == "" || seen[id] {
			return fmt.Errorf("blank or repeated ID %q", id)
		}
		seen[id] = true
	}
	return nil
}

func (e Election) Validate() error {
	if err := unique(e.Sets, map[string]bool{}); err != nil {
		return fmt.Errorf("sets: %w", err)
	}
	blocks := map[string]bool{}
	names := map[string]bool{"@entity": true, "@outside": true}
	for _, id := range slices.Sorted(maps.Keys(e.Pools)) {
		if err := unique([]string{id}, names); err != nil {
			return err
		}
		if len(e.Pools[id].Blocks) == 0 {
			return fmt.Errorf("pool %s needs blocks", id)
		}
		if err := unique(e.Pools[id].Blocks, blocks); err != nil {
			return fmt.Errorf("pool %s: %w", id, err)
		}
	}
	for _, id := range slices.Sorted(maps.Keys(e.Aggregates)) {
		if err := unique([]string{id}, names); err != nil {
			return err
		}
		if len(e.Aggregates[id]) == 0 {
			return fmt.Errorf("aggregate %s needs pools", id)
		}
		if err := unique(e.Aggregates[id], map[string]bool{}); err != nil {
			return fmt.Errorf("aggregate %s: %w", id, err)
		}
	}
	return nil
}

// Resolve uses the close's held structure. Dedicated pools take the block
// name and shared pools take the segment name.
func (e Election) Resolve(entity string, st *projection.Structure) (Election, error) {
	if st == nil || !slices.ContainsFunc(st.Entities, func(v projection.Entity) bool { return v.Name == entity }) {
		return e, fmt.Errorf("entity %q is not held", entity)
	}
	segments := map[string]string{}
	groups := map[string][]string{}
	for _, b := range st.Blocks {
		if b.Entity != entity {
			continue
		}
		segments[b.Name] = b.Segment
		if b.Segment != "" {
			groups[b.Segment] = append(groups[b.Segment], b.Name)
		}
	}
	if len(e.Pools) == 0 {
		e.Pools = map[string]Pool{}
		for _, b := range slices.Sorted(maps.Keys(segments)) {
			id, list := b, []string{b}
			if group := groups[segments[b]]; len(group) > 1 {
				if group[0] != b {
					continue
				}
				id, list = segments[b], group
			}
			if _, exists := e.Pools[id]; exists {
				return e, fmt.Errorf("ambiguous default pool %q", id)
			}
			e.Pools[id] = Pool{Blocks: list}
		}
	}
	if err := e.Validate(); err != nil {
		return e, err
	}
	for _, id := range slices.Sorted(maps.Keys(e.Pools)) {
		blocks := e.Pools[id].Blocks
		for _, b := range blocks {
			if seg, ok := segments[b]; !ok || seg != segments[blocks[0]] || (seg == "" && len(blocks) > 1) {
				return e, fmt.Errorf("pool %s: block %q must belong to the entity and the same segment", id, b)
			}
		}
	}
	for _, id := range slices.Sorted(maps.Keys(e.Aggregates)) {
		for _, pool := range e.Aggregates[id] {
			if _, ok := e.Pools[pool]; !ok {
				return e, fmt.Errorf("aggregate %s: unknown pool %q", id, pool)
			}
		}
	}
	return e, nil
}
