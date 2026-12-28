package gui

import (
	"maps"
	"slices"
)

// switchedOnBlank writes each key left blank of a feature switched on
// (req.On) as the feature's OnBlank, the declared meaning of that blank:
// its none-value would read as Off, so the switch the save reported On
// would reopen Off. writeOn does the same for a feature with a block of
// its own, written empty. A feature another of its keys keeps on (a
// withdrawals table) is left as it is: never both keys.
//
// A product's file only, on its own or over a base file (there, a key the
// file itself sets). A sensitivity's On with nothing typed has no blank of
// its own: it is the base's value (leaveOut), as are a template's and an
// every-product file's keys.
func (s *Server) switchedOnBlank(req docReq) docReq {
	if req.Kind != docLiability || req.AllLines || req.Template || req.Extends != "" && s.sensitivityOverride(req.Path) {
		return req
	}
	cloned := false
	for _, ft := range features {
		if len(ft.OnBlank) == 0 || !slices.Contains(req.On, ft.Name) || keptOn(ft, req) {
			continue
		}
		for _, f := range assumptionFields {
			w, ok := ft.OnBlank[f.Key]
			if !ok || !f.appliesTo(req.Product) || slices.Contains(req.Blanked, f.Key) ||
				req.Extends != "" && !slices.Contains(req.Overrides, f.Key) {
				continue
			}
			if _, op := req.Operators[f.Key]; op {
				continue
			}
			if !cloned {
				req.Values, cloned = maps.Clone(req.Values), true
			}
			req.Values[f.Key] = []any{map[string]any{"when": map[string]any{}, "value": w}}
		}
	}
	return req
}

// keptOn reports whether a value the save writes keeps a feature on when
// the file is read again.
func keptOn(ft feature, req docReq) bool {
	return slices.ContainsFunc(assumptionFields, func(f assumptionField) bool {
		v := req.Values[f.Key]
		return f.Feature == ft.Name && f.appliesTo(req.Product) && !noneValue(ft, f, v) && !omitted(f, v, "")
	})
}
