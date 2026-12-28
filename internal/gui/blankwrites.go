package gui

import (
	"errors"
	"maps"
	"slices"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/financials"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// blankWritten writes each blank of a field with BlankWrites (its Default,
// a blank rule of its rules) as that value while the field shows: its
// declared blank meaning, for a key the loader needs given there. Left out,
// the key would leave a file that does not load (the flat multiple method
// without its multiples), though the page said Default. Written, the file
// runs at the Default the page showed: Saved means used.
//
// A sensitivity's Default on such a field (blanked: key: ~ over the base)
// is its own value of that meaning, not the base's: it stays the
// sensitivity's own. A key left to the base (not among Overrides), a key
// with an operator and a key inside a block kept switched off are not
// touched; nor is a field whose DependsOn does not hold, which the file
// leaves out as before.
//
// A key the file holds (raw) put back to a base that gives none
// (Revert to base, Base) cannot be written: the file would not load, and
// writing the blank's meaning would not be the base's. The save is refused
// before anything is written, in the field's words.
func blankWritten(sch documentSchema, req docReq, raw []byte, keptOff func(string) bool) (docReq, error) {
	cloned := false
	var base *yamlx.Node
	var errs []error
	for _, f := range sch.Fields {
		if f.BlankWrites == nil || keptOff(f.Key) || !depOK(f, req.Values) {
			continue
		}
		if _, op := req.Operators[f.Key]; op {
			continue
		}
		blanked := slices.Contains(req.Blanked, f.Key)
		if req.Extends != "" && !blanked && !slices.Contains(req.Overrides, f.Key) {
			// The base's: refused when the file gives it now and the base
			// gives none.
			if _, had := lookup(parsedDoc(raw), f.Key); !had {
				continue
			}
			if base == nil {
				base, _, _, _ = yamlx.LoadMergedWith(req.Extends, assumptions.Options(nil))
			}
			if base == nil || base.At(f.Key) == nil {
				errs = append(errs, errors.New(f.Label+": the base file gives none to take back, and the method chosen needs one. Choose Default or give a value."))
			}
			continue
		}
		v, ok := blankRulesWritten(req.Values[f.Key], blanked, f.BlankWrites)
		if !ok {
			continue
		}
		if !cloned {
			req.Values = maps.Clone(req.Values)
			req.Blanked = slices.Clone(req.Blanked)
			req.Overrides = slices.Clone(req.Overrides)
			cloned = true
		}
		req.Values[f.Key] = v
		req.Blanked = slices.DeleteFunc(req.Blanked, func(k string) bool { return k == f.Key })
		if req.Extends != "" && !slices.Contains(req.Overrides, f.Key) {
			req.Overrides = append(req.Overrides, f.Key)
		}
	}
	return req, errors.Join(errs...)
}

// blankRulesWritten is v (the page's value: nil, or its varies-by rules)
// with each blank written as w: nil or blanked is one rule for every
// policy, w; a rule whose value is blank (none, or an empty list) is that
// rule at w. ok is false when v has no blank.
func blankRulesWritten(v any, blanked bool, w any) (any, bool) {
	every := []any{map[string]any{"when": map[string]any{}, "value": w}}
	if v == nil || blanked {
		return every, true
	}
	list, isList := v.([]any)
	if !isList {
		return v, false
	}
	if len(list) == 0 {
		return every, true
	}
	out := slices.Clone(list)
	changed := false
	for i, r := range list {
		m, isMap := r.(map[string]any)
		if !isMap || m["raw"] != nil {
			continue
		}
		if !blankValueOf(m["value"]) {
			continue
		}
		m = maps.Clone(m)
		m["value"] = w
		out[i] = m
		changed = true
	}
	return out, changed
}

// blankValueOf reports whether a rule's value is blank: none, or an
// empty list.
func blankValueOf(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case []any:
		return len(x) == 0
	}
	return false
}

// earnedRateWritten is a sensitivity's financial statements with a blank
// earned rate written as the 0 it means: the loader needs the rate given while
// the statements earn a fixed one.
func earnedRateWritten(req docReq) docReq {
	const key = "nier"
	if req.Kind != docFinancials || !slices.Contains(req.Blanked, key) || req.Values["investment_income"] == financials.IncomeAssetPortfolio {
		return req
	}
	req.Values = maps.Clone(req.Values)
	req.Values[key] = 0.0
	req.Blanked = slices.DeleteFunc(slices.Clone(req.Blanked), func(k string) bool { return k == key })
	if !slices.Contains(req.Overrides, key) {
		req.Overrides = append(slices.Clone(req.Overrides), key)
	}
	return req
}
