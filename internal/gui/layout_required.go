package gui

// Blank inputs. No input is required (the project rules, "Nothing is required,
// nothing nags"): a blank is a value, and loads at its blank meaning
// (assumptionField.Blank; the loader's). A product page shows a key the
// file leaves out blank, rather than at the field's Default, where its
// blank meaning is not that Default (a layout's BlankStart: no surrender
// charge, no COI, no deaths); a new product leaves those keys out. 2d
// decides how a blank is drawn.

import (
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/goccy/go-yaml"
)

// blankKeys are the fields a product's layout starts blank (BlankStart, a
// part's field too): a new file leaves them out, and one that does not set
// them shows them blank rather than at the field's Default.
func blankKeys(product string) []string {
	l, ok := productLayouts[product]
	if !ok {
		return nil
	}
	var out []string
	l.walk(func(it layoutItem, _ string) {
		if it.BlankStart && it.Kind == itemField && !slices.Contains(out, it.Key) {
			out = append(out, it.Key)
		}
	})
	return out
}

// blankAbsent sets the product's blank-start fields the file (doc, parsed)
// does not give to nil.
func blankAbsent(values map[string]any, product string, doc map[string]any) {
	for _, k := range blankKeys(product) {
		if _, ok := lookup(doc, k); !ok {
			values[k] = nil
		}
	}
}

// presentFeatures are the features whose block the file has though none
// of their fields is set: switched on, still blank (minimum_cash_value:
// {}).
func presentFeatures(doc map[string]any, values map[string]any, product string) []string {
	var out []string
	for _, ft := range features {
		key := featureBlockKey(ft, product)
		if key == "" {
			continue
		}
		if v, ok := lookup(doc, key); !ok || v == nil {
			continue
		}
		held := false
		for _, f := range assumptionFields {
			if f.Feature == ft.Name && f.appliesTo(product) && values[f.Key] != nil {
				held = true
			}
		}
		if !held {
			out = append(out, ft.Name)
		}
	}
	return out
}

// featureBlockKey is the one block a feature owns for a product, whose
// fields are under it ("" when it owns none or several, or is switched by
// a pick).
func featureBlockKey(ft feature, product string) string {
	if ft.Pick != "" || product == "" {
		return ""
	}
	found := ""
	for _, k := range ft.Keys {
		if slices.ContainsFunc(assumptionFields, func(f assumptionField) bool {
			return f.Feature == ft.Name && f.appliesTo(product) && strings.HasPrefix(f.Key, k+".")
		}) {
			if found != "" {
				return ""
			}
			found = k
		}
	}
	return found
}

// parsedDoc is a liability file's YAML as a map, its format version 1
// keys at their new places ({} when it does not parse).
func parsedDoc(raw []byte) map[string]any {
	var doc map[string]any
	if yaml.Unmarshal(raw, &doc) != nil || doc == nil {
		return map[string]any{}
	}
	yamlx.MoveMap(doc, assumptions.UpgradeMoves)
	return doc
}
