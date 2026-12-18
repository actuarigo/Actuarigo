package assets

import (
	"strings"

	"github.com/actuarigo/actuarigo/internal/layout"
)

// holdingScope leaves out known foreign segments in a shared portfolio.
// It tracks their IDs for the same treatment in associated input files.
// Unidentified rows and IDs still get the ordinary validation.
type holdingScope struct {
	segments     map[string]bool
	foreign, own map[string]bool
	omitted      int
}

func newHoldingScope(segments map[string]bool) *holdingScope {
	if len(segments) == 0 {
		return nil
	}
	return &holdingScope{segments: segments, foreign: map[string]bool{}, own: map[string]bool{}}
}

func (s *holdingScope) omits(tag, id string) bool {
	if s == nil || !s.segments[strings.TrimSpace(tag)] {
		return false
	}
	if id = strings.TrimSpace(id); id != "" {
		s.foreign[id] = true
	}
	s.omitted++
	return true
}

func (s *holdingScope) keepHoldings(rd *layout.Reader, cat *layout.Catalog) {
	seg, id := cat.Field("segment"), cat.Field("asset_id")
	if s == nil || seg < 0 {
		return
	}
	rd.Keep = func(r *layout.Row) (bool, error) {
		// A usable segment still identifies the entity when other
		// fields of the row fail conversion.
		if r.Bad("segment") {
			return true, nil
		}
		asset := ""
		if !r.Bad("asset_id") {
			asset = r.Fields[id]
		}
		return !s.omits(r.Fields[seg], asset), nil
	}
}

func (s *holdingScope) keepAssociated(rd *layout.Reader, id int) {
	if s == nil || id < 0 {
		return
	}
	rd.Keep = func(r *layout.Row) (bool, error) {
		name := strings.TrimSpace(r.Fields[id])
		// A duplicated ID on an actual held row is not known foreign.
		return r.Bad("asset_id") || s.own[name] || !s.foreign[name], nil
	}
}

func (s *holdingScope) count() int {
	if s == nil {
		return 0
	}
	return s.omitted
}
