package gui

import (
	"slices"
	"testing"

	"github.com/actuarigo/actuarigo/assets"
)

// SN1b §2.2: which asset fields take Scale and Add is the loader's
// declaration (assets.NumericKeys over each kind's shape), as a liability
// field's is assumptions.NumericKeys'; every number key is a field of its
// kind's schema, and no other field is marked.
func TestAssetOperatorsMatchLoader(t *testing.T) {
	for kind, shape := range assetShapes {
		sch, err := schemaFor(kind)
		if err != nil {
			t.Fatal(err)
		}
		var marked, want []string
		for _, f := range sch.Fields {
			if f.Operator {
				marked = append(marked, f.Key)
			}
		}
		for _, k := range assets.NumericKeys(shape) {
			want = append(want, k.Key)
		}
		if !slices.Equal(marked, want) {
			t.Errorf("%s: fields marked Operator %v, the loader's number keys %v", kind, marked, want)
		}
	}
	// The stress takes every number key a class or a portfolio file does.
	stress, _ := schemaFor(docPortfolioStress)
	for _, kind := range []docKind{docAssetClass, docPortfolio} {
		sch, _ := schemaFor(kind)
		for _, f := range sch.Fields {
			if i := slices.IndexFunc(stress.Fields, func(g assumptionField) bool { return g.Key == f.Key }); f.Operator && (i < 0 || !stress.Fields[i].Operator) {
				t.Errorf("%s takes an operator on a %s and not in a stress", f.Key, kind)
			}
		}
	}
}
