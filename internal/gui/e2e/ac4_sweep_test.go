//go:build e2e && sweep

package e2e

import (
	"fmt"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
)

// AC4 (AC4_sweep): the UI03/UI04 walk over every asset
// class type. On a copy of the coverage starter, New asset class makes one
// class of each of the seven types (each with a holdings file), and one
// Structured class reads a mixed file; the walk then opens every section
// and sub-page of each, and of the coverage and ALM starters' own classes,
// and fails, naming the class type, section and input, unless every input
// offers the five sources, and no other (or is on the unique
// list), the index lists exactly the type's sections in D6's order, the page
// keeps the UI02 rule and every source field's value area has one width
// and one left edge.

// classIndex is each class type's index (the overview's D6 order, AC3b's
// and AC3c's tables).
var classIndex = map[string][]string{
	"Bonds":                     {"Holdings", "Current balances", "Classification", "Principal", "Coupon", "Calls", "Credit", "Investment expenses"},
	"Schedule BA debt":          {"Holdings", "Current balances", "Classification", "Principal", "Coupon", "Calls", "Credit", "Investment expenses"},
	"Commercial mortgage loans": {"Holdings", "Current balances", "Classification", "Principal", "Coupon", "Prepayments", "Credit", "Investment expenses"},
	"CMBS":                      {"Holdings", "Current balances", "Classification", "Principal", "Coupon", "Credit", "Investment expenses"},
	"CLO":                       {"Holdings", "Current balances", "Classification", "Principal", "Coupon", "Calls", "Credit", "Investment expenses"},
	"ABS":                       {"Holdings", "Current balances", "Classification", "Principal", "Coupon", "Calls", "Credit", "Investment expenses"},
	"Structured":                {"Holdings", "Current balances", "Classification", "Principal", "Coupon", "Calls", "Credit", "Investment expenses"},
	"External cash flows":       {"Holdings", "Current balances", "Classification", "Credit", "Investment expenses"},
}

// classUnique are the class pages' sign-offs, as uniqueInputs is the
// product pages': a page (a regexp on the route after the class) and an
// input's label (a regexp), with the reason.
var classUnique = []struct{ page, label, why string }{
	{`^holdings$`, `.`, "the holdings file's own page: the identity grid's file columns, and Columns used by input pages, read-only pointers to the section setting each field"},
	{`^holdings/`, `.`, "a companion file's page: its rows are the file's columns"},
	{`(^|/)table:[^/]+$`, `^cell$`, "the cells are the table itself (TB2b: every field's table page, table:<key>; TB3: a list by year opens it)"},
}

func classSignedOff(page, label string) bool {
	for _, u := range classUnique {
		if regexp.MustCompile(u.page).MatchString(page) && regexp.MustCompile(u.label).MatchString(label) {
			return true
		}
	}
	return false
}

// classWants are the sources an input must offer: the five, on every
// input (TB3: the multiplier by projection year and the CPR by loan year
// left the grid words for Table).
func classWants(page, label string) []string {
	return []string{"Default", "Value", "In-force", "Table", "Varies by"}
}

// alignJS reads every shown source field's value area (the box less its
// source and unit tabs): its left edge and width, by label, and its unit
// tab's words where they do not fit the tab.
const alignJS = `(() => {
	const label = (el) => { const r = el.closest('.row, .field, .krow'); const l = r && r.querySelector('.lbl > span, .lbl, .label .fname, .label'); return (l ? l.textContent : "").trim().replace(/\s+/g, " ").slice(0, 70); };
	return [...document.querySelectorAll('#main .num[data-source]')].filter((n) => n.offsetParent !== null && !n.closest('.kmenu, dialog, .kpaired .pair, .rules, [data-grid-of]')).map((n) => {
		const b = n.getBoundingClientRect(), s = n.querySelector('.src'), u = n.querySelector('.unit');
		const left = s ? s.getBoundingClientRect().right : b.left, right = u ? u.getBoundingClientRect().left : b.right;
		return { label: label(n), left: Math.round(left), width: Math.round(right - left), clipped: u && u.scrollWidth > u.clientWidth + 1 ? u.textContent : "" };
	});
})()`

type alignRow struct {
	Label string `json:"label"`
	Left  int    `json:"left"`
	Width int    `json:"width"`
	// Clipped is the unit tab's text when it does not fit its tab.
	Clipped string `json:"clipped"`
}

// walkCase is one class the walk visits: its name, its type's label, the
// starter it is on and what makes it there.
type walkCase struct {
	class, typ, starter string
	setup               func(t *testing.T, e *env, model string)
	// shot names the class's screenshots (E2E_SHOTS): one class of each
	// type has them, every section and sub-page.
	shot string
}

// renamed is a holdings file with each record's ID given a prefix, so two
// classes of a portfolio never share an ID.
func renamed(body, pre string) string {
	lines := strings.Split(strings.TrimSpace(body), "\n")
	for i := 1; i < len(lines); i++ {
		lines[i] = pre + lines[i]
	}
	return strings.Join(lines, "\n") + "\n"
}

// mixedStructured writes a Structured class (D13) into the coverage
// starter: the CMBS, CLO and ABS files in one, its structure in a column,
// with an assumptions file of its own.
func mixedStructured(t *testing.T, _ *env, model string) {
	read := func(n string) string { raw, _ := os.ReadFile(filepath.Join(model, "assets", n)); return string(raw) }
	var mixed []string
	for i, n := range []string{"cmbs", "clo", "abs"} {
		for j, line := range strings.Split(strings.TrimSpace(read(n+".csv")), "\n") {
			if j == 0 {
				if i == 0 {
					mixed = append(mixed, "structure,"+line)
				}
				continue
			}
			mixed = append(mixed, n+",M"+line)
		}
	}
	os.WriteFile(filepath.Join(model, "assets", "mixed.csv"), []byte(strings.Join(mixed, "\n")+"\n"), 0o644)
	format, _ := os.ReadFile(filepath.Join(model, "formats", "assets", "coverage_clo.yaml"))
	os.WriteFile(filepath.Join(model, "formats", "assets", "mixed.yaml"), []byte(strings.Replace(string(format), "structure: {value: clo}", "structure: {column: structure}", 1)), 0o644)
	os.WriteFile(filepath.Join(model, "assets", "mixed_assumptions.yaml"), []byte(read("structured_assumptions.yaml")), 0o644)
	proj, _ := os.ReadFile(filepath.Join(model, "projection.yaml"))
	at := strings.Index(string(proj), "\nasset_strategies:")
	if at < 0 {
		t.Fatal("the coverage starter has no asset_strategies after its portfolios")
	}
	add := "      - name: Mixed tranches\n        file: assets/mixed.csv\n        layout: formats/assets/mixed.yaml\n        assumptions: assets/mixed_assumptions.yaml\n"
	os.WriteFile(filepath.Join(model, "projection.yaml"), []byte(strings.TrimRight(string(proj[:at]), "\n")+"\n"+add+string(proj[at:])), 0o644)
}

// newClass makes a class of kind named name with New asset class, in the
// coverage portfolio, its holdings file from (a starter file, its IDs
// renamed); an external class's flows file then on its Holdings page.
func newClass(kind, name, from string) func(t *testing.T, e *env, model string) {
	return newClassAs(kind, name, from, "N")
}

// newClassAs is newClass with its holdings' IDs given the prefix pre (and
// its files named for it), so that several new classes can share the
// coverage portfolio (SN4's stress walk).
func newClassAs(kind, name, from, pre string) func(t *testing.T, e *env, model string) {
	stem := "walk_"
	if pre != "N" {
		stem += strings.ToLower(pre) + "_"
	}
	return func(t *testing.T, e *env, model string) {
		write := func(n, body string) string {
			p := filepath.Join(model, "assets", n)
			if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
			return p
		}
		var file string
		if kind == "external" {
			file = write(stem+"vendor.csv", "asset_id,par,book_value,market_value,vendor_duration,apply_defaults,default_rate,rating\nX1,1000,1000,1010,2.5,N,,A\nX2,2000,2000,1990,3.1,Y,0.004,BBB\n")
		} else {
			raw, _ := os.ReadFile(filepath.Join(model, "assets", from))
			file = write(stem+kind+".csv", renamed(string(raw), pre))
		}
		e.open("/assets/classes")
		e.wait(`!!document.getElementById("new-asset-class")`)
		e.clickSel("#new-asset-class")
		e.wait(`document.querySelectorAll('dialog .kind-opt[data-kind]').length === 7`)
		e.js(`(() => { const r = document.querySelector('dialog .kind-opt[data-kind="`+kind+`"] input'); r.click(); r.dispatchEvent(new Event("change")); return true; })()`, nil)
		e.typeIn(`dialog input[aria-label="Name"]`, name)
		e.js(`(() => { const s = document.querySelector('dialog select[aria-label="Portfolio"]'); s.value = "coverage"; s.dispatchEvent(new Event("change")); return true; })()`, nil)
		e.js(`document.querySelector("dialog .dfoot .primary").click()`, nil)
		e.pickPath(file)
		e.wait(`location.hash === ` + jsString("#/asset/"+url.PathEscape(name)+"/holdings") + ` && !!document.getElementById("class-file") && !document.getElementById("class-file").textContent.includes("None")`)
		if kind == "external" {
			flows := write(stem+"vendor_flows.csv", "asset_id,month,scenario,interest,principal\nX1,1,1,5,500\nX1,2,1,3,500\nX2,1,,10,1000\nX2,2,,6,1000\n")
			e.wait(`!!document.querySelector("#holdings-page [data-companion='external_cashflows'][data-none]")`)
			e.clickSel("#holdings-page [data-companion='external_cashflows'][data-none]")
			e.pickPath(flows)
			e.wait(`document.querySelectorAll("#holdings-page [data-companion='external_cashflows']:not([data-none])").length === 1`)
		}
	}
}

// walkCases are the classes walked: the coverage starter's five as they
// ship, a Structured class, one class of each type made with New asset
// class, the ALM starter's bonds.
var walkCases = []walkCase{
	{class: "Bonds", typ: "Bonds", starter: "assets_coverage", shot: "ac4_bonds"},
	{class: "Commercial mortgage loans", typ: "Commercial mortgage loans", starter: "assets_coverage", shot: "ac4_cml"},
	{class: "CMBS tranches", typ: "CMBS", starter: "assets_coverage", shot: "ac4_cmbs"},
	{class: "CLO tranches", typ: "CLO", starter: "assets_coverage", shot: "ac4_clo"},
	{class: "ABS tranches", typ: "ABS", starter: "assets_coverage", shot: "ac4_abs"},
	{class: "Mixed tranches", typ: "Structured", starter: "assets_coverage", setup: mixedStructured, shot: "ac4_structured"},
	{class: "New bonds", typ: "Bonds", starter: "assets_coverage", setup: newClass("bonds", "New bonds", "bonds.csv")},
	{class: "New loans", typ: "Commercial mortgage loans", starter: "assets_coverage", setup: newClass("cml", "New loans", "mortgages.csv")},
	{class: "New CMBS", typ: "CMBS", starter: "assets_coverage", setup: newClass("cmbs", "New CMBS", "cmbs.csv")},
	{class: "New CLO", typ: "CLO", starter: "assets_coverage", setup: newClass("clo", "New CLO", "clo.csv")},
	{class: "New ABS", typ: "ABS", starter: "assets_coverage", setup: newClass("abs", "New ABS", "abs.csv")},
	{class: "New BA debt", typ: "Schedule BA debt", starter: "assets_coverage", setup: newClass("schedule_ba", "New BA debt", "bonds.csv"), shot: "ac4_schedule_ba"},
	{class: "New vendor assets", typ: "External cash flows", starter: "assets_coverage", setup: newClass("external", "New vendor assets", ""), shot: "ac4_external"},
	{class: "Bonds", typ: "Bonds", starter: "alm"},
}

// classPage is what the walk finds on one page of a class.
type classPage struct {
	index  []string
	inputs []walkInput
	align  [][]alignRow // as opened, then with every switch on
	page   walkPage     // the walk's whole answer (TB4)
	route  string
}

// walkClass visits every section and sub-page of class (its index and the
// links its pages draw within it): on each, the UI02 rule and the
// alignment as the page opens, then with every switch on (the UI03 walk,
// which also opens every source menu).
// A fresh env (fresh, on the same files) every few pages, so that no tab
// keeps past its deadline.
func walkClass(e *env, fresh func() *env, where, class, shot string, seen func(page string, p classPage)) {
	prefix := "/asset/" + url.PathEscape(class) + "/"
	walk := strings.ReplaceAll(standardWalk, "#/product/LINE/", "#"+prefix)
	pages := []string{prefix + "holdings"}
	done := map[string]bool{}
	e.open("/assets/classes")
	for i := 0; i < len(pages) && len(done) < 40; i++ {
		p := pages[i]
		if done[p] {
			continue
		}
		done[p] = true
		if len(done)%4 == 0 {
			e.noErrors(where)
			e = fresh()
			e.open("/assets/classes")
		}
		e.walkRoute(p)
		e.wait(`!!document.querySelector("#main .kpage, #main #holdings-page") && !document.querySelector("[data-readback-for].pending, [data-formula-for].pending:not([hidden])")`)
		e.quietPage()
		rel := strings.TrimPrefix(p, prefix)
		var cp classPage
		e.js(`[...document.querySelectorAll("#rail [data-section]")].map((a) => a.textContent.trim())`, &cp.index)
		var sections []string
		e.js(`[...document.querySelectorAll("#rail [data-section]")].map((a) => a.getAttribute("href")).filter(Boolean).map((x) => x.slice(1).split("?")[0])`, &sections)
		pages = append(pages, sections...)
		if shot != "" {
			e.kitShot(shot + "_" + strings.ReplaceAll(rel, "/", "_"))
		}
		e.ruleCheck(where + " · " + rel)
		var opened []alignRow
		e.js(alignJS, &opened)
		// A section's feature switches (the balloon extension's) on, as the
		// walk turns its master switches on: their rows are walked too.
		e.js(`(async () => { for (const s of document.querySelectorAll('#main .feature:not(.on) > .fhead input[type=checkbox]')) { s.click(); await new Promise((r) => setTimeout(r, 80)); } return true; })()`, nil)
		var res walkPage
		e.js(walk, &res)
		pages = append(pages, res.Links...)
		cp.inputs = res.Inputs
		cp.page, cp.route = res, p
		for _, x := range res.Stray {
			cp.inputs = append(cp.inputs, walkInput{Kind: "stray", Label: x})
		}
		// With every switch on, the rows under them.
		e.wait(`!document.querySelector("[data-readback-for].pending, [data-formula-for].pending:not([hidden])")`)
		e.ruleCheck(where + " · " + rel + " (switches on)")
		cp.page.Probes = e.tb4Probe()
		var on []alignRow
		e.js(alignJS, &on)
		cp.align = [][]alignRow{opened, on}
		seen(rel, cp)
	}
	e.noErrors(where)
	e.t.Logf("walk routes: class %s: %v", where, slices.Sorted(maps.Keys(done)))
}

func TestAC4WalkAssetClasses(t *testing.T) {
	parallel(t)
	// TB4: the series' field checks on every class page.
	sw := newTB4Sweep()
	var mu sync.Mutex
	short := map[string]bool{}
	found := map[string][]string{} // every input walked: "type · page · label" -> offers
	dump := os.Getenv("AC4_DUMP") != ""
	t.Run("walk", func(t *testing.T) {
		for _, c := range walkCases {
			where := c.starter + "/" + c.class + " (" + c.typ + ")"
			t.Run(c.starter+"/"+c.class, func(t *testing.T) {
				e, model := newStarterEnv(t, c.starter)
				if c.setup != nil {
					c.setup(t, e, model)
				}
				walkClass(e, func() *env { return startStarter(t, model) }, where, c.class, c.shot, func(page string, p classPage) {
					if !slices.Equal(p.index, classIndex[c.typ]) {
						t.Errorf("%s · %s: the index %q, want %q", where, page, p.index, classIndex[c.typ])
					}
					for _, rows := range p.align {
						for _, r := range rows {
							if r.Clipped != "" {
								t.Errorf("%s · %s: %s's unit %q does not fit its tab", where, page, r.Label, r.Clipped)
							}
						}
						for _, r := range rows[min(1, len(rows)):] {
							if r.Left != rows[0].Left || r.Width != rows[0].Width {
								t.Errorf("%s · %s: %s's value area at %d, %d wide; %s's at %d, %d wide (UI04 §3)", where, page, r.Label, r.Left, r.Width, rows[0].Label, rows[0].Left, rows[0].Width)
							}
						}
					}
					sw.page(where, p.route, page, p.page)
					for _, in := range p.inputs {
						sw.field(where, page, in)
					}
					mu.Lock()
					defer mu.Unlock()
					for _, in := range p.inputs {
						if in.Kind == "stray" {
							short[fmt.Sprintf("%s · %s · prints %s", c.typ, page, in.Label)] = true
							continue
						}
						found[fmt.Sprintf("%s · %s · %s (%s)", c.typ, page, in.Label, in.Kind)] = in.Offers
						if classSignedOff(page, in.Label) {
							continue
						}
						var missing []string
						for _, w := range classWants(page, in.Label) {
							if !slices.Contains(in.Offers, w) {
								missing = append(missing, w)
							}
						}
						for _, o := range in.Offers {
							if strings.HasPrefix(o, "other: ") {
								missing = append(missing, "not "+strings.TrimPrefix(o, "other: "))
							}
						}
						if len(missing) > 0 {
							short[fmt.Sprintf("%s · %s · %s (%s): missing %s", c.typ, page, in.Label, in.Kind, strings.Join(missing, ", "))] = true
						}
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
		t.Errorf("%s", k)
	}
	if dump {
		all := make([]string, 0, len(found))
		for k := range found {
			all = append(all, k)
		}
		sort.Strings(all)
		for _, k := range all {
			t.Logf("walked: %s: %v", k, found[k])
		}
	}
	if len(found) < 100 {
		t.Errorf("the walk found only %d inputs", len(found))
	}
	sw.report(t)
}
