package aoc

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/goccy/go-yaml"

	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// addLayout puts line's rolled layout at lp, the layout file the line
// reads. Several lines may share one layout file, and each line's roll can
// add columns of its own (runner's rolledLayout): a line whose rolled layout
// differs from the one already at lp gets its own file beside it, and
// bindRolledLayouts points the line at it, as if each line had its own copy
// of the layout.
func (r *rolled) addLayout(st *store.Store, set InputSet, line, lp string, body []byte, add addFunc) error {
	h, err := put(st, body)
	if err != nil {
		return err
	}
	if e, ok := r.files[lp]; !ok || e.hash == h {
		return add(lp, body, "layout")
	}
	ext := filepath.Ext(lp)
	own := strings.TrimSuffix(lp, ext) + ".rolled_" + line + ext
	if _, taken := set.files[own]; taken {
		return fmt.Errorf("the expected rung: lines share %s and roll it differently, and %s is already an input: give line %s its own layout file", lp, own, line)
	}
	if err := add(own, body, "layout"); err != nil {
		return err
	}
	if r.lineLayouts == nil {
		r.lineLayouts = map[string]string{}
	}
	r.lineLayouts[line] = own
	return nil
}

// bindRolledLayouts points each line given its own rolled layout
// (addLayout) at it in the rung's model, while the rung still reads that
// rolled layout: once a rung takes the in-force and layouts (actual
// experience), the line reads its own layout file again.
func (r *rolled) bindRolledLayouts(st *store.Store, set InputSet, model string) (InputSet, error) {
	if r == nil {
		return set, nil
	}
	own := map[string]string{}
	for line, path := range r.lineLayouts {
		if e, ok := set.files[path]; ok && e.hash == r.files[path].hash {
			own[line] = path
		}
	}
	if len(own) == 0 {
		return set, nil
	}
	out, found, err := amendNearestList(st, set, model, "lines_of_business", "rolled in-force layouts", func(_ InputSet, path string, lines []any) error {
		dir := filepath.Dir(path)
		for i, l := range lines {
			m, _ := l.(yaml.MapSlice)
			name, _ := rolledYAMLField(m, "name").(string)
			p, ok := own[strings.TrimSpace(name)]
			if !ok {
				continue
			}
			lines[i] = setRolledYAMLField(m, "inforce_layout", yamlx.RelTo(dir, p))
			delete(own, strings.TrimSpace(name))
		}
		if len(own) > 0 {
			return fmt.Errorf("rolled in-force layouts: %d lines have no declaration in %s", len(own), path)
		}
		return nil
	})
	if err != nil {
		return InputSet{}, err
	}
	if !found {
		return InputSet{}, fmt.Errorf("rolled in-force layouts: no products in the model %s", model)
	}
	return out, nil
}
