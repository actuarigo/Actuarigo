package gui

import (
	"slices"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// Valuation settings (UI02_3b) is on every product, after Reinsurance and
// before Modeling (TestSectionOrder); the FDA's and the FIA's hold the four
// valuation-only inputs (the statutory terms the deferred annuities share),
// every other product's the muted line.
func TestValuationSettings(t *testing.T) {
	for _, p := range projection.ProductTypes {
		l := layoutFor(p)
		var sec *layoutSection
		for i, s := range l.Sections {
			if s.ID == secValuation {
				sec = &l.Sections[i]
			}
		}
		if sec == nil {
			t.Errorf("%s: no Valuation settings section", p)
			continue
		}
		var keys []string
		for _, b := range sec.Blocks {
			for _, it := range b.Items {
				keys = append(keys, it.Key)
			}
		}
		c := map[string]string{projection.ProductFDA: fdaContract, projection.ProductFIA: fiaContract}[p]
		if c == "" {
			if len(keys) != 0 {
				t.Errorf("%s: valuation keys %v", p, keys)
			}
			continue
		}
		want := []string{c + "annuitization_purchase.mortality", c + "annuitization_purchase.rate", c + "annuitization_purchase.current_rates_if_better", c + "future_premium_rate_guarantee"}
		if !slices.Equal(keys, want) {
			t.Errorf("%s valuation keys %v", p, keys)
		}
		for _, s := range l.Sections {
			if s.ID != secAnnuitization {
				continue
			}
			for _, b := range s.Blocks {
				for _, it := range b.Items {
					if slices.Contains(want, it.Key) {
						t.Errorf("%s: Annuitization still draws %s", p, it.Key)
					}
				}
			}
		}
	}
}
