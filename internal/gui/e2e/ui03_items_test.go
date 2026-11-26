//go:build e2e && sweep

package e2e

// UI03 on item pages (UI03_standard_source_field):
// the numbers of an index strategy, a fixed account, an income rider and a
// treaty are each the standard source field.

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"
	"testing"
)

// itemPage is a route the walk checks here: a list item's page and the
// sections holding the lists (Index strategies, Fixed account, income
// riders, Reinsurance), the inputs the item package converts.
var itemPage = regexp.MustCompile(`^(strategies|fixed|riders|reinsurance)(/|$)`)

// elsewhere are inputs on those pages another package converts (the full
// walk, TestUI03EveryInputStandard, still lists them): a page regexp and a
// label regexp, with whose they are.
var elsewhere = []struct{ page, label, why string }{
	// A schedule varied by a field draws as a grid with a column per value
	// and no source field (varies.js variedInput's varied-grid view).
	{`^strategies/`, `^Cap, by policy year$`, "varies.js: a vector varied by a field (NDX_CAP's cap by sex)"},
	// Not converted yet (the report says what it takes): an income rider's
	// step tables by age (withdrawal_pct_by_age, utilisation_by_age), drawn
	// as From age and a range of ages, need the step table as a source of a
	// standard field and the loader's number and from_inforce forms for
	// them.
	{`^riders/`, `^(By age|By age at the first withdrawal|)$`, "UI03 items: step tables by age not converted yet"},
}

func drawnElsewhere(page, label string) bool {
	for _, x := range elsewhere {
		if regexp.MustCompile(x.page).MatchString(page) && regexp.MustCompile(x.label).MatchString(label) {
			return true
		}
	}
	return false
}

// TestUI03ItemPagesStandard is TestUI03EveryInputStandard on the item
// pages of the products that have them (FIA, IUL, FDA, preneed
// reinsured): each number offers the five sources, or is on the
// unique list.
func TestUI03ItemPagesStandard(t *testing.T) {
	parallel(t)
	var mu sync.Mutex
	want := []string{"Default", "Value", "In-force", "Table", "Varies by"}
	short := map[string]bool{}
	seen := 0
	t.Run("walk", func(t *testing.T) {
		for _, line := range []string{"fia", "iul", "fda", "preneed_re"} {
			t.Run(line, func(t *testing.T) {
				walkProduct(func() *env { return newEnv(t) }, line, false, func(page string, in walkInput) {
					if !itemPage.MatchString(page) || signedOff(page, in.Label) || drawnElsewhere(page, in.Label) {
						return
					}
					mu.Lock()
					defer mu.Unlock()
					seen++
					var missing []string
					for _, w := range want {
						found := false
						for _, o := range in.Offers {
							found = found || o == w
						}
						if !found {
							missing = append(missing, w)
						}
					}
					if len(missing) > 0 {
						short[fmt.Sprintf("%s · %s (%s): missing %s [%s]", page, in.Label, in.Kind, strings.Join(missing, ", "), line)] = true
					}
				})
			})
		}
	})
	keys := make([]string, 0, len(short))
	for k := range short {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		t.Error(k)
	}
	if seen == 0 {
		t.Error("the walk found no input on an item page")
	}
}
