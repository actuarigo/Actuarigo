//go:build e2e

package e2e

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A projection and a treaty file that extend another leave their lists to it:
// the page has no Add, and one line that says where to add, a link to that
// file, whose own Add is there. A projection's own products take one more, as
// before.
func TestListsLeftToTheBase(t *testing.T) {
	e, model := newStarterEnv(t, "assets_coverage")
	at := func(f string) string { return filepath.Join(model, f) }
	product := "lines_of_business:\n  - {name: mine, product: fda, inforce: inforce.csv, inforce_layout: inforce_layout.yaml, assumptions: liability_assumptions.yaml}\n"
	child, own := "format_version: 2\nextends: projection.yaml\nhorizon_years: 20\n", "format_version: 2\nextends: projection.yaml\n"+product
	writeTo(t, at("child.yaml"), child)
	writeTo(t, at("own.yaml"), own)
	writeTo(t, at("treaties.yaml"), "format_version: 2\ntreaties:\n  - {name: first, form: coinsurance, quota_share: 0.4, allowance_pct_of_premium_by_policy_year: [0.1]}\n")
	writeTo(t, at("treaty_child.yaml"), "format_version: 2\nextends: treaties.yaml\n")
	open := func(kind, f string) {
		t.Helper()
		e.coldOpen("/doc/" + kind + "/" + url.PathEscape(at(f)))
	}
	count := func(sel string) (n int) {
		t.Helper()
		e.js(`document.querySelectorAll(`+jsString(sel)+`).length`, &n)
		return n
	}
	for _, c := range []struct{ kind, file, base, key string }{
		{"projection", "child.yaml", "projection.yaml", "lines_of_business"},
		{"projection", "child.yaml", "projection.yaml", "asset_portfolios"},
		{"projection", "child.yaml", "projection.yaml", "asset_strategies"},
		{"projection", "own.yaml", "projection.yaml", "asset_portfolios"},
		{"projection", "own.yaml", "projection.yaml", "asset_strategies"},
		{"reinsurance", "treaty_child.yaml", "treaties.yaml", "treaties"},
	} {
		open(c.kind, c.file)
		var says string
		e.js(`document.querySelector('[data-list="`+c.key+`"]').innerText`, &says)
		if strings.TrimSpace(says) != "Add it in "+c.base || count(`[data-add="`+c.key+`"]`) != 0 {
			t.Errorf("%s, %s: the page says %q, Add there %d", c.file, c.key, says, count(`[data-add="`+c.key+`"]`))
		}
		e.js(`document.querySelector('[data-base-list="`+c.key+`"]').click()`, nil)
		e.quietPage()
		if count(`[data-list="`+c.key+`"] .item`) == 0 || count(`[data-add="`+c.key+`"]`) != 1 {
			t.Errorf("%s, %s: the link leads to no list to add to", c.file, c.key)
		}
	}
	open("projection", "own.yaml")
	e.js(`document.querySelector('[data-add="lines_of_business"]').click()`, nil)
	if n := count(`[data-list="lines_of_business"] > .item`); n != 2 {
		t.Errorf("Add beside the projection's own product: %d products", n)
	}
	if got := kb8Read(t, at("child.yaml")); got != child {
		t.Errorf("opened alone, the file changed:\n%s", got)
	}
	e.noErrors("lists left to the base")
}

// Structure › Mapping opens the segments file from the row of a portfolio it
// splits. One that extends another shows no Add there, but the link to its
// base, whose own Add is there.
func TestSegmentsLeftToTheBase(t *testing.T) {
	const child = "extends: segments_base.yaml\n"
	var file string
	e := newModelEnv(t, "structure/group/run.yaml", "", func(td string) {
		file = filepath.Join(td, "structure", "group", "segments.yaml")
		if err := os.Rename(file, filepath.Join(filepath.Dir(file), "segments_base.yaml")); err != nil {
			t.Fatal(err)
		}
		writeTo(t, file, child)
	})
	e.coldOpen("/structure/mapping")
	e.js(`[...document.querySelectorAll("tr, .tr, a")].find((x) => (x.getAttribute("href") || "").startsWith("#/doc/segments/")).click()`, nil)
	e.quietPage()
	read := func() (says string, add int) {
		t.Helper()
		e.js(`(document.querySelector('[data-list="segments"]') || {}).innerText || ""`, &says)
		e.js(`document.querySelectorAll('[data-add="segments"]').length`, &add)
		return says, add
	}
	if says, add := read(); !strings.HasSuffix(strings.TrimSpace(says), "Add it in segments_base.yaml") || add != 0 {
		t.Errorf("the segments page says %q, Add there %d", says, add)
	}
	e.js(`document.querySelector('[data-base-list="segments"]').click()`, nil)
	e.quietPage()
	if says, add := read(); !strings.Contains(says, "us_life") || add != 1 {
		t.Errorf("the base's page says %q, Add there %d", says, add)
	}
	if got := kb8Read(t, file); got != child {
		t.Errorf("opened alone, the file changed:\n%s", got)
	}
	e.noErrors("segments left to the base")
}
