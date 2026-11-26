//go:build e2e

package e2e

import (
	"fmt"
	"slices"
	"testing"
)

// The every-section page (UI01_1): a shared template draws its sections
// on one page from the kit, as the product page's sections are: a kit row
// for each field, set or not, no field outside a kit row, no feature's
// description line; a field the template does not set is on Base (never
// "each line's own · Set"). (Its all-lines sensitivity half is SN4's walk
// now, TestSN4WalkProducts: every section of an every-product sensitivity,
// on the product page's frame.)
func TestSweepAllSectionsPage(t *testing.T) {
	e := newEnv(t)
	check := func(where string) {
		e.t.Helper()
		var p struct {
			Old, Desc, Unset []string
			Base             int
		}
		e.js(`(() => {
			const main = document.getElementById("main");
			const shown = (x) => x.offsetParent !== null;
			const old = [...main.querySelectorAll([".group > .field", ".group > .fields > .field", ".group > .feature > .fields > .field"].map(x => x + ":not(.krow):not(.krows):not(.wide):not(.readonly-line)").join(", "))].filter(shown).map(x => x.dataset.key || x.id);
			const desc = [...main.querySelectorAll(".group .feature > .desc")].filter(shown).map(x => x.textContent);
			return { Old: old, Desc: desc, Unset: [...main.querySelectorAll(".field.unset")].map(x => x.dataset.key), Base: main.querySelectorAll(".num[data-source=base]").length };
		})()`, &p)
		for _, k := range p.Old {
			t.Errorf("%s: %s drawn outside a kit row", where, k)
		}
		for _, d := range p.Desc {
			t.Errorf("%s: a feature's description line: %s", where, d)
		}
		if len(p.Unset) != 0 || p.Base == 0 {
			t.Errorf("%s: fields read each line's own %v, %d on Base", where, p.Unset, p.Base)
		}
	}
	e.open("/liabilities/products")
	e.wait(`!!document.getElementById("templates")`)
	e.click("#templates", "New template…")
	e.wait(`!!document.querySelector("dialog input[aria-label='Name']")`)
	e.typeIn("dialog input[aria-label='Name']", "sweep_tpl")
	e.click("dialog .dfoot", "Create")
	e.wait(`location.hash.includes("template=1") && !!document.getElementById("template") && !!document.querySelector("[id='field-mortality.table']")`)
	e.quietPage()
	e.sweepShot("template", "template")
	check("the template")
	e.noErrors("every-section page")
}

// Search finds each key waves 3-4 moved (UI01_decisions: Modeling's moves,
// COI's rate basis, the NAR and charge bases) under its new section, and
// a route to the key (?s=field-<key>, the search's and the old routes')
// lands on the page drawing it.
func TestSearchFindsMovedKeys(t *testing.T) {
	e := newEnv(t)
	cases := []struct{ line, key, section, page string }{}
	for _, p := range []struct{ line, prefix string }{{"ul", "universal_life."}, {"iul", "indexed_universal_life."}} {
		cases = append(cases,
			struct{ line, key, section, page string }{p.line, "mortality.monthly_conversion", "mortality", "mortality"},
			struct{ line, key, section, page string }{p.line, "lapse.monthly_conversion", "lapse", "lapse"},
			struct{ line, key, section, page string }{p.line, p.prefix + "lapse_trigger", "lapse", "lapse"},
			struct{ line, key, section, page string }{p.line, p.prefix + "grace_period_months", "lapse", "lapse"},
			struct{ line, key, section, page string }{p.line, p.prefix + "coi.rate_basis", "charges", "charges/coi_table"},
			struct{ line, key, section, page string }{p.line, p.prefix + "nar_on", "features", "features/death_benefit"},
			struct{ line, key, section, page string }{p.line, p.prefix + "pct_of_av_on", "charges", "charges"},
			struct{ line, key, section, page string }{p.line, p.prefix + "charges.per_1000_on", "charges", "charges"})
	}
	for _, line := range []string{"fda", "term", "iswl"} {
		cases = append(cases,
			struct{ line, key, section, page string }{line, "mortality.monthly_conversion", "mortality", "mortality"},
			struct{ line, key, section, page string }{line, "lapse.monthly_conversion", "lapse", "lapse"})
	}
	for _, c := range cases {
		e.open("/product/" + c.line + "/premiums")
		e.wait(`!!document.getElementById("search")`)
		var in []string
		e.js(fmt.Sprintf(`(async () => { const i = document.getElementById("search"); i.value = %q; i.dispatchEvent(new Event("input"));
			await new Promise(r => setTimeout(r, 80));
			return [...document.querySelectorAll(".search-section")].filter(s => s.querySelector('[data-key="%s"]')).map(s => s.dataset.section); })()`, c.key, c.key), &in)
		if !slices.Equal(in, []string{c.section}) {
			t.Errorf("%s: searching %s finds it under %v, want %s", c.line, c.key, in, c.section)
		}
		e.open("/product/" + c.line + "?s=field-" + c.key)
		want := "#/product/" + c.line + "/" + c.page
		e.wait(`location.hash.split("?")[0] === ` + jsString(want) + ` && !!document.querySelector('#main [data-key="` + c.key + `"]')`)
	}
	e.noErrors("search moved keys")
}
