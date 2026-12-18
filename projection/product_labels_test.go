package projection

import "testing"

// Every product type has its name in words, and only product types do.
func TestProductLabels(t *testing.T) {
	for _, p := range ProductTypes {
		if ProductLabel(p) == "" {
			t.Errorf("product type %s has no label", p)
		}
	}
	if len(productLabels) != len(ProductTypes) {
		t.Errorf("%d labels for %d product types", len(productLabels), len(ProductTypes))
	}
}
