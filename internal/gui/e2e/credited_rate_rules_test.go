//go:build e2e

package e2e

import (
	"slices"
	"strings"
	"testing"
)

// ACT-361: the current credited rate given by rules over two fields saves
// each rule's rate and reads it back. A fraction of a month typed in the same
// block's "Rate declared every (months)" is refused, nothing written.
func TestCreditedRateRulesSaveAndReopen(t *testing.T) {
	const field = ".num[data-field='Current credited rate']"
	stubs := func(e *env) []string {
		var got []string
		e.js(`[...document.querySelectorAll("table.rules input[data-key$='crediting.stub']")].map((i) => i.value)`, &got)
		return got
	}
	for _, c := range []struct{ name, route string }{
		{"fda", "/product/fda/crediting"},
		{"fdag", "/product/fdag/crediting"},
		{"rul", "/product/rul/crediting"},
		{"rul sensitivity", "/sensitivity/rates_rul/product/rul/crediting"},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnvWith(t, walkProjection)
			route := c.route
			if strings.HasPrefix(route, "/sensitivity/") {
				e.sn4Create(`{name: "rates_rul", lines: ["rul"]}`)
			}
			before := moreFiles(e.td)
			e.moreOpen(route, field)
			if o := e.more(field, "more"); o.Err != "" || o.Editors != 1 {
				t.Fatalf("More than one field…: %+v", o)
			}
			if r := e.rules(nil, 2, nil, []string{"0.0123", "0.0456"}); r.Err != "" || r.Rules != 3 {
				t.Fatalf("three rules: %+v", r)
			}
			typed := stubs(e)
			e.saveSens("credited rate by rule")
			wrote := moreChanged(before, moreFiles(e.td))
			for _, want := range []string{"stub: {rate: 0.0123}", "stub: {rate: 0.0456}"} {
				if !strings.Contains(wrote, want) {
					t.Errorf("the save did not write %s", want)
				}
			}
			e.coldOpen(route)
			e.wait(`document.querySelectorAll("table.rules input[data-key$='crediting.stub']").length === 3`)
			if got := stubs(e); !slices.Equal(got, typed) || got[0] != "0.0123" || got[1] != "0.0456" {
				t.Errorf("reopened as %q, typed %q", got, typed)
			}

			saved := moreFiles(e.td)
			e.typeIn("table.rules input[aria-label='Rate declared every (months)']", "0.5")
			var ok bool
			e.js(saveClick, &ok)
			if d := moreChanged(saved, moreFiles(e.td)); ok || d != "" {
				t.Errorf("half a month: saved %v, wrote %q", ok, d)
			}
			e.noErrors("credited rate by rule")
		})
	}
}
