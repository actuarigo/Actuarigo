package gui

import (
	"fmt"
	"path/filepath"
	"slices"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// A projection, treaty or structure file (entities, blocks, segments) that
// extends another shows only what it holds itself. A list replaces its base's whole, so an item added where
// the page shows none (a product, portfolio, strategy, treaty or segment)
// would drop every one of the base's. The page says where to add it instead,
// and no save writes it.

// baseLists are the lists of such a file that it leaves to the files it
// extends, by key: the file that gives each. raw is the file's text. A list
// it sets itself, to none (~, []) too, is its own.
func baseLists(files Files, kind docKind, path string, raw []byte) map[string]string {
	if !slices.Contains([]docKind{docProjection, docReinsurance, docSegments, docBlocks, docEntities}, kind) || !yamlx.HasExtends(raw) {
		return nil
	}
	sch, err := schemaFor(kind)
	if err != nil {
		return nil
	}
	own, out := parsedDoc(raw), map[string]string{}
	for _, f := range sch.Fields {
		if _, set := own[f.Key]; set || len(f.Item) == 0 {
			continue
		}
		for _, b := range projectionChain(files, path)[1:] {
			v, set := yamlTop(files, b)[f.Key]
			if !set {
				continue
			}
			if l, _ := v.([]any); len(l) > 0 {
				out[f.Key] = b
			}
			break
		}
	}
	return out
}

// baseListRefused is the refusal of a save that gives a file a list it
// leaves to its base, raw the file as it is.
func (s *Server) baseListRefused(req docReq, raw []byte) error {
	for key, base := range baseLists(s.files(), req.Kind, req.Path, raw) {
		if l, _ := req.Values[key].([]any); len(l) == 0 {
			continue
		}
		name := key
		if sch, err := schemaFor(req.Kind); err == nil {
			for _, f := range sch.Fields {
				if f.Key == key {
					name = f.Name
				}
			}
		}
		return fmt.Errorf("%s: %s takes these from %s, and one added here would replace them all. Add it in %s. For a list of its own instead, type the list in %s with a text editor", name, filepath.Base(req.Path), filepath.Base(base), filepath.Base(base), filepath.Base(req.Path))
	}
	return nil
}
