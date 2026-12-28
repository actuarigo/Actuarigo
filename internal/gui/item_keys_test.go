package gui

import (
	"slices"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// choicesWithNoNumber are the choices of a list's items that give no number
// its meaning, with why.
var choicesWithNoNumber = map[string]string{
	"commissions.items.heaped":       "which years a chargeback and a report count, not what the rate is",
	"commissions.items.charged_back": "whether the amount is charged back, not what it is",
	"riders.acceleration":            "how a claim pays the death benefit; the incidence is a rate of claims either way",
	"riders.premiums_after_claim":    "whether premiums go on after a claim",
	"riders.premium_mode":            "how often the premium is paid; its rate is annual",
	"secondary_guarantees.catch_up":  "whether missed premiums can be paid late",
	"secondary_guarantees.loans":     "what a loan does to the test",
	"secondary_guarantees.coi_on":    "the amount at risk; the COI is a rate on it either way",
	"secondary_guarantees.accrual":   "when the minimum premium falls due; its amount is annual",
	"glwb.ratchet":                   "whether the benefit base steps up",
	"glwb.excess_treatment":          "what an excess withdrawal does to the base",
	"glwb.lives":                     "one choice today",
	"glwb.income_increase":           "whether income rises with credited interest",
	"glwb.fee_timing":                "when the fee is taken; its rate is annual",
}

// Every choice of a named list's item is named by the tag of a number it
// gives a meaning to, or listed above: a new one fails here until placed. A
// number shown for some kinds of item alone names the kind's key, and every
// key a tag names is one of the item's.
func TestItemChoicesPlaced(t *testing.T) {
	listed := map[string]bool{}
	for _, f := range liabilitySchema().Fields {
		if !isNamedList(f.Key) {
			continue
		}
		keys := assumptions.ItemKeys(f.Key)
		if len(keys) == 0 {
			t.Errorf("%s: no field of its items names a key", f.Key)
		}
		has := func(key string) bool {
			return slices.ContainsFunc(f.Item, func(g assumptionField) bool { return g.Key == key })
		}
		named := map[string]bool{}
		for field, k := range keys {
			if !has(field) {
				t.Errorf("%s: a tag on %s, not a field of the page's items", f.Key, field)
			}
			for _, key := range k.All() {
				named[key] = true
				if !has(key) {
					t.Errorf("%s: %s names %s, which the items do not have", f.Key, field, key)
				}
			}
		}
		for _, g := range f.Item {
			if d := g.DependsOn; d != nil && isVarying(g.Kind) && !slices.Contains(keys[g.Key].Kind, d.Key) {
				t.Errorf("%s: %s is shown by %s, which its kindby tag does not name", f.Key, g.Key, d.Key)
			}
			if g.Kind != kindChoice {
				continue
			}
			at := listKey(f.Key) + "." + g.Key
			why := choicesWithNoNumber[at]
			listed[at] = true
			if named[g.Key] == (why != "") {
				t.Errorf("%s: the choice %s is %s: name it in the tag of each number it gives a meaning to (assumptions, itemkeys.go), or list it with why it gives none", f.Key, g.Key,
					map[bool]string{true: "both named and listed", false: "neither named nor listed"}[named[g.Key]])
			}
		}
	}
	for at := range choicesWithNoNumber {
		if !listed[at] {
			t.Errorf("%s is no choice of an item", at)
		}
	}
}
