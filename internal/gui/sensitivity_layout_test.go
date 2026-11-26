package gui

import (
	"slices"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// TestEveryProductLayout: the every-product page is the union of the run's
// products' layouts (SN2b §1.5): sections in the rule's order, each once,
// no Policies or Reinsurance; a group and a row once; a row some products
// do not take says which; the first product's section title wins.
func TestEveryProductLayout(t *testing.T) {
	lines := []everyLine{{"fda", projection.ProductFDA}, {"ul", projection.ProductUL}, {"term", projection.ProductTerm}}
	l := everyLayout(lines)
	rank := map[string]int{}
	for i, s := range sectionInfo {
		rank[s.ID] = i
	}
	last := -1
	seen := map[string]bool{}
	for _, sec := range l.Sections {
		if notInSensitivity(sec.ID) {
			t.Errorf("section %s on a sensitivity's page", sec.ID)
		}
		if seen[sec.ID] || rank[sec.ID] <= last {
			t.Errorf("section %s twice or out of order", sec.ID)
		}
		seen[sec.ID], last = true, rank[sec.ID]
		groups := map[string]bool{}
		for _, b := range sec.Blocks {
			if groups[blockID(b)] {
				t.Errorf("%s: group %q twice", sec.ID, b.Heading)
			}
			groups[blockID(b)] = true
		}
	}
	// Each section any product has is there.
	for _, ln := range lines {
		for _, sec := range layoutFor(ln.Product).Sections {
			if !notInSensitivity(sec.ID) && !seen[sec.ID] {
				t.Errorf("%s's section %s left out", ln.Product, sec.ID)
			}
		}
	}
	// A key once; its takers.
	keys := map[string]int{}
	takers := map[string]string{}
	l.walk(func(it layoutItem, _ string) {
		if it.Kind == itemField && it.Key != "" {
			keys[it.Key]++
			takers[it.Key] = it.Takers
		}
	})
	for k, n := range keys {
		if n > 1 && k != "" {
			// A key may be placed twice on one product's own page (a view and
			// its field are different kinds); a field row twice is a defect.
			own := 0
			for _, ln := range lines {
				c := 0
				layoutFor(ln.Product).walk(func(it layoutItem, _ string) {
					if it.Kind == itemField && it.Key == k {
						c++
					}
				})
				own = max(own, c)
			}
			if n > own {
				t.Errorf("%s drawn %d times", k, n)
			}
		}
	}
	if got := takers["lapse.rates_by_policy_year"]; got != "" {
		t.Errorf("lapse rates, every product takes them: %q", got)
	}
	var some string
	for k, tk := range takers {
		if tk != "" {
			some = k
			break
		}
	}
	if some == "" {
		t.Fatal("no row says some products do not take it")
	}
	// Products titling a section differently (an FDA's Surrenders, a UL's
	// Lapse): the title a product page shows by default, Lapse; an FDA
	// alone keeps its own.
	i := slices.IndexFunc(l.Sections, func(s layoutSection) bool { return s.ID == secLapse })
	if i < 0 || l.Sections[i].Title != "Lapse" {
		t.Errorf("Lapse's title over fda, ul and term: %q", l.Sections[i].Title)
	}
	fdaTitle := ""
	for _, s := range layoutFor(projection.ProductFDA).Sections {
		if s.ID == secLapse {
			fdaTitle = s.Title
		}
	}
	fda := everyLayout([]everyLine{{"fda", projection.ProductFDA}})
	if j := slices.IndexFunc(fda.Sections, func(s layoutSection) bool { return s.ID == secLapse }); j < 0 || fda.Sections[j].Title != fdaTitle {
		t.Errorf("an FDA alone: Lapse's title %q, want %q", fda.Sections[j].Title, fdaTitle)
	}
	// A takers text names both sides.
	if got := takersText([]string{"fda", "ul"}, []string{"fda", "ul", "term"}); got != "fda, ul; not term" {
		t.Errorf("takers: %q", got)
	}
}

// TestEveryProductLayoutOneProduct: a run of one product's every-product
// page is that product's page but Policies and Reinsurance, block for
// block (read-backs and sub-page rows kept), with a sensitivity's own
// groups (layout_sensitivity.go, UP1b).
func TestEveryProductLayoutOneProduct(t *testing.T) {
	for _, p := range projection.ProductTypes {
		l := everyLayout([]everyLine{{"x", p}})
		var want []layoutSection
		for _, s := range withSensitivity(layoutFor(p), p).Sections {
			if !notInSensitivity(s.ID) {
				want = append(want, s)
			}
		}
		if len(l.Sections) != len(want) {
			t.Errorf("%s: %d sections, want %d", p, len(l.Sections), len(want))
			continue
		}
		for i, s := range want {
			if len(l.Sections[i].Blocks) != len(s.Blocks) {
				t.Errorf("%s %s: %d blocks, want %d", p, s.ID, len(l.Sections[i].Blocks), len(s.Blocks))
			}
		}
	}
}
