package gui

// What a line's assumptions vary by that its in-force layout lacks: a
// built-in characteristic (underwriting class, smoker status …) the layout
// does not map, whose rules then never match, or an in-force attribute it
// does not declare, which stops the run. Shown in the layout wizard's
// closing step (the preview), on the File formats cards and their menu
// item's status (/api/layouts), and on the In-force files cards (the
// line's summary).

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// missingChar is one characteristic a line's basis varies by that its
// layout lacks.
type missingChar struct {
	Name   string `json:"name"`  // the in-force field (uw_class) or attribute (channel)
	Label  string `json:"label"` // as the page says it: underwriting class, channel
	Kind   string `json:"kind"`  // field or attribute
	Effect string `json:"effect"`
}

// lineNeeds is what one line's basis needs that the layout lacks.
type lineNeeds struct {
	Line    string        `json:"line"`
	Missing []missingChar `json:"missing"`
}

// characteristicLabels are the built-in characteristics' names on the
// page, by in-force field.
var characteristicLabels = map[string]string{"sex": "sex", "issue_age": "issue age", "plan_code": "plan", "uw_class": "underwriting class", "smoker": "smoker status", "cohort": "cohort"}

// basisUses loads a line's basis, as the run does (the projection's
// scenarios), for the characteristics and attributes its rules use; false
// when it does not load. c is the cache it is read through (nil: none).
func basisUses(c *parseCache, proj string, l lineForm) (assumptions.Attributes, bool) {
	if l.Assumptions == "" {
		return assumptions.Attributes{}, false
	}
	b, err := c.runBasis(proj, resolve(filepath.Dir(proj), l.Assumptions))
	if err != nil {
		return assumptions.Attributes{}, false
	}
	return assumptions.AttributeUsesOf(b), true
}

// missingFrom is what uses names that layout lacks: the built-in
// characteristics it does not map, then the attributes it does not declare.
func missingFrom(uses assumptions.Attributes, layout *projection.InforceLayout) []missingChar {
	out := []missingChar{}
	for _, f := range uses.BuiltinNames() {
		if !layout.Maps(f) {
			label := characteristicLabels[f]
			out = append(out, missingChar{Name: f, Label: label, Kind: "field", Effect: "the rules on " + label + " never match; every record takes the others"})
		}
	}
	declared := layout.Attributes()
	for _, a := range uses.Names() {
		if !slices.Contains(declared, a) {
			label := strings.ReplaceAll(a, "_", " ")
			out = append(out, missingChar{Name: a, Label: label, Kind: "attribute", Effect: "the run will stop: the assumptions vary by " + label})
		}
	}
	return out
}

// needsOf is, for each of the lines named (in the projection's order),
// what its basis needs that layout lacks; lines needing nothing, or whose
// basis does not load, are left out. c is the cache the bases are read
// through (nil: none).
func needsOf(c *parseCache, proj string, lines []lineForm, names []string, layout *projection.InforceLayout) []lineNeeds {
	out := []lineNeeds{}
	for _, l := range lines {
		if !slices.Contains(names, l.Name) {
			continue
		}
		uses, ok := basisUses(c, proj, l)
		if !ok {
			continue
		}
		if m := missingFrom(uses, layout); len(m) > 0 {
			out = append(out, lineNeeds{Line: l.Name, Missing: m})
		}
	}
	return out
}
