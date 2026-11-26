package gui

import (
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// TestBalancesSection: every product's Current balances (CB1) is second,
// after Policies, and holds exactly the balance fields the product reads,
// in the section's order; none of them is drawn on another section.
func TestBalancesSection(t *testing.T) {
	for _, p := range projection.ProductTypes {
		l := layoutFor(p)
		var want []string
		for _, f := range balanceFields {
			if projection.OffersField(p, f.Key) {
				want = append(want, f.Key)
			}
		}
		if len(want) == 0 {
			t.Errorf("%s reads none of the balance fields", p)
			continue
		}
		if len(l.Sections) < 2 || l.Sections[1].ID != secBalances || l.Sections[1].Title != "Current balances" {
			t.Errorf("%s: Current balances is not second", p)
			continue
		}
		var got []string
		for _, b := range l.Sections[1].Blocks {
			for _, it := range b.Items {
				got = append(got, it.Key)
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: Current balances holds %v, want %v", p, got, want)
		}
		for _, sec := range l.Sections[2:] {
			var walk func([]layoutItem)
			walk = func(items []layoutItem) {
				for _, it := range items {
					if it.Kind == itemInforce && slices.Contains(want, it.Key) {
						t.Errorf("%s: %s is also on %s", p, it.Key, sec.Title)
					}
					walk(it.Items)
				}
			}
			for _, b := range sec.Blocks {
				walk(b.Items)
			}
		}
	}
	// The page of no product (a file opened on its own) has none.
	if slices.ContainsFunc(layoutFor("").Sections, func(s layoutSection) bool { return s.ID == secBalances }) {
		t.Error("the page of no product has Current balances")
	}
}

// TestBalancesHelp: the face says it is the base sum assured, and where
// ISWL's increased sum assured and UL's death benefit option are; an
// indexed product's blank account value is its strategy values' sum.
func TestBalancesHelp(t *testing.T) {
	help := func(p, key string) string {
		for _, b := range layoutFor(p).Sections[1].Blocks {
			for _, it := range b.Items {
				if it.Key == key {
					return it.Help
				}
			}
		}
		return ""
	}
	for p, part := range map[string]string{
		projection.ProductTerm: "base sum assured", projection.ProductISWL: "increased sum assured",
		projection.ProductUL: "death benefit option", projection.ProductIUL: "death benefit option",
	} {
		if h := help(p, "face"); !strings.Contains(h, part) {
			t.Errorf("%s: face's help %q, want it to say %q", p, h, part)
		}
	}
	for _, p := range []string{projection.ProductFIA, projection.ProductIUL} {
		if h := help(p, "account_value"); !strings.Contains(h, "strategy values") {
			t.Errorf("%s: account value's help %q", p, h)
		}
	}
	if h := help(projection.ProductFDA, "account_value"); h != "" {
		t.Errorf("FDA: account value's help %q, want none", h)
	}
}
