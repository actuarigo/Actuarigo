package compile

import (
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// TestProductWordsCoverProducts: every product has its words for a
// sentence saying its records are not valued (UC1a §2.4).
func TestProductWordsCoverProducts(t *testing.T) {
	for _, p := range projection.ProductTypes {
		if w := productWords[p]; w == "" {
			t.Errorf("product %s has no words (%q)", p, w)
		}
	}
	if len(productWords) != len(projection.ProductTypes) {
		t.Errorf("%d products' words for %d products", len(productWords), len(projection.ProductTypes))
	}
}
