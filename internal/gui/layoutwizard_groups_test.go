package gui

import (
	"slices"
	"testing"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/internal/layout"
)

// Every optional field of the bond, mortgage and structured holdings
// records is in one mapping page group (AM5a), and every group names only
// the record's own optional fields.
func TestAssetFieldGroups(t *testing.T) {
	for _, cat := range []*layout.Catalogue{assets.BondHoldingsCatalogue(), assets.MortgageHoldingsCatalogue(), assets.StructuredHoldingsCatalogue()} {
		rec := cat.RecordName()
		optional := map[string]bool{}
		for _, f := range cat.Fields {
			if !f.Required {
				optional[f.Name] = true
			}
		}
		seen := map[string]int{}
		for _, g := range assetFieldGroups[rec] {
			for _, n := range g.fields {
				if !optional[n] {
					t.Errorf("%s: group %q names %s, not an optional field of the record", rec, g.title, n)
				}
				seen[n]++
			}
			if g.when != "" && g.when != "float" && !slices.Contains(assets.Structures, g.when) {
				t.Errorf("%s: group %q applies when %q", rec, g.title, g.when)
			}
		}
		for n := range optional {
			if seen[n] != 1 {
				t.Errorf("%s: %s is in %d groups, want 1", rec, n, seen[n])
			}
		}
	}
}

// A list by year given as one number (prepayment.cpr's constant CPR,
// which its loader takes) is written back as that number (AM5a); a list
// as a list; anything else is refused.
func TestEmitVectorOneNumber(t *testing.T) {
	for _, c := range []struct {
		in   any
		want string
	}{{0.06, "0.06"}, {[]any{0.0, 0.02, 0.05}, "[0, 0.02, 0.05]"}, {nil, "[]"}} {
		got, err := emitVector(c.in)
		if err != nil || got != c.want {
			t.Errorf("emitVector(%v) = %q, %v; want %q", c.in, got, err, c.want)
		}
	}
	if _, err := emitVector("x"); err == nil {
		t.Error("a word is written as a list")
	}
}
