package gui

import (
	"errors"
	"maps"
	"slices"
)

// A nested Base pick copies the displayed value into its enclosing field,
// unlike a top-level pick which removes the override directly. Compare with
// the displayed base first. Never treat a change on disk as a user edit.
type partUpdate struct {
	Base  any  `json:"base"`
	Value any  `json:"value"`
	Own   bool `json:"own"`
}

var errPartConflict = errors.New("The product changed while this sensitivity was open. Cannot safely combine these edits. Your changes are still on the page. Review the product before saving again.")

func (s *Server) refreshParts(req *docReq) (map[string]partUpdate, error) {
	if len(req.OpenedBase)+len(req.OpenedRules) == 0 || req.Extends == "" || req.New || req.Template || req.AllLines || !s.takesRules(req.Kind, req.Path) {
		return nil, nil
	}
	base := s.baseForSave(*req)
	if base == nil && len(req.OpenedBase) == 0 {
		return nil, nil
	}
	if base == nil {
		return nil, errPartConflict
	}
	// All later comparisons in this save must use the same product.
	req.saveBase = base
	updates := map[string]partUpdate{}
	dir := docDir(req.Path)
	req.Values = maps.Clone(req.Values)
	req.Overrides = slices.Clone(req.Overrides)
	for k, opened := range req.OpenedBase {
		f, ok := fieldByKey(k)
		current := base[k]
		_, op := req.Operators[k]
		if !ok || op || slices.Contains(req.Blanked, k) || sameValue(opened, current) {
			continue
		}
		value := req.Values[k]
		own := slices.Contains(req.Overrides, k)
		if own {
			raw, exists, err := readDoc(s.files(), req.Path)
			if err != nil || !exists {
				return nil, errPartConflict
			}
			child, err := docNode(raw, req.Path)
			if err != nil {
				return nil, err
			}
			prior := changesIn(child.At(k), s.baseDocOf(*req).At(k))
			untouched, isUntouched := req.untouchedList(k, child.At(k), opened, current)
			switch {
			case isUntouched:
				value = untouched
			case isNamedList(k) && (child.At(k) == nil || prior != nil):
				moved, changes, err := s.moveItems(*req, k, opened, current, prior)
				if err != nil {
					return nil, err
				}
				if own = len(changes.entries) > 0; own {
					value = moved
					if req.listChanges == nil {
						req.listChanges = map[string]listChanges{}
					}
					req.listChanges[k] = changes
				}
			default:
				// A list held whole replaces the entire field. A complete reset
				// is safe. Preserve an unchanged explicit list. Do not guess
				// how to merge a partial edit with a different product.
				d, err := s.loadDoc(req.Kind, req.Path, req.Product)
				if err != nil {
					return nil, err
				}
				if !slices.Contains(d.Overrides, k) || !sameValue(d.Values[k], value) {
					if equalToBase(f, value, opened, dir) {
						own = false
						break
					}
					if f.Kind == kindVItemList {
						return nil, errPartConflict
					}
					// Rules left on Base move to the product as it is now.
					moved, ok, err := s.rebaseRules(*req, f, value, opened, current, child)
					if err != nil || !ok {
						return nil, errPartConflict
					}
					if moved != nil {
						value = moved
					}
				}
			}
		}
		if !own {
			value = current
			req.Overrides = slices.DeleteFunc(req.Overrides, func(key string) bool { return key == k })
		}
		req.Values[k] = value
		updates[k] = partUpdate{current, value, own}
	}
	sch, err := schemaFor(req.Kind)
	if err != nil {
		return nil, err
	}
	for k, opened := range req.OpenedRules {
		f, ok := ruleDoc{kind: req.Kind, fields: sch.Fields}.field(k)
		_, op := req.Operators[k]
		_, parts := req.OpenedBase[k]
		if !ok || op || parts || f.Kind == kindVItemList || !slices.Contains(req.Overrides, k) || sameValue(opened, base[k]) {
			continue
		}
		value, err := s.moveRules(*req, f, opened, base[k])
		if err != nil {
			return nil, err
		}
		if value != nil {
			req.Values[k] = value
			updates[k] = partUpdate{base[k], value, true}
		}
	}
	return updates, nil
}

// moveRules is a page's value with its rules left on Base read from the
// product now (current), not as the page opened it; nil when none moves.
func (s *Server) moveRules(req docReq, f assumptionField, opened, current any) (any, error) {
	raw, exists, err := readDoc(s.files(), req.Path)
	if err != nil || !exists {
		return nil, err
	}
	doc, err := ruleDoc{kind: req.Kind, path: req.Path}.node(raw)
	if err != nil {
		return nil, err
	}
	moved, ok, err := s.rebaseRules(req, f, req.Values[f.Key], opened, current, doc)
	if err != nil || !ok {
		return nil, nil // as typed
	}
	return moved, nil
}
