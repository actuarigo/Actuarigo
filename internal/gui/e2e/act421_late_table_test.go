//go:build e2e

package e2e

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// act421Tables are the controls that take a table from outside the model, whose
// copy into it can take long: the page, another section of it, the control and
// a value typed in it.
var act421Tables = []struct {
	name, route, away, sel, typed, table string
	setUp                                func(t *testing.T, e *env)
	reach                                func(e *env)
	drops                                bool // opened again, it takes no pick of the page before
}{
	{name: "loan rate", route: "/product/act355_loans/loans", away: "/product/act355_loans/modeling", sel: "[data-loan-rate]", typed: "0.02", table: act355BySex, setUp: act355Pages[0].setUp},
	{name: "current credited rate", route: "/product/fda/crediting", away: "/product/fda/modeling", sel: `[data-part="stub"]`, typed: "0.02", table: act355BySex},
	{name: "guaranteed minimum rate", route: "/product/fda/crediting", away: "/product/fda/modeling", sel: `[data-part="floor"]`, typed: "0.012", table: "sex,value\nM,0.01\nF,0.012\n"},
	{name: "scheduled premium", route: "/product/term/premiums", away: "/product/term/modeling", sel: "[data-scheduled-premium]", typed: "0.02", table: act355ByYear, reach: act355Pages[4].reach},
	{name: "face schedule", route: "/product/term/features/death_benefit", away: "/product/term/modeling", sel: `[id="field-death_benefit"] [data-part="face_by_policy_year"]`, typed: "0.6", table: act355ByYear, setUp: act429Block("death_benefit: {face_by_policy_year: [0.5]}")},
	{name: "cash value share of face", route: "/product/term/features/cash_values", away: "/product/term/modeling", sel: `[id="field-cash_values"] [data-part="by_policy_year"]`, typed: "0.06", table: act355ByYear, setUp: act429Block("cash_values: {pct_of_face: {by_policy_year: [0.05]}}")},
	{name: "in-force field", route: "/product/ul/balances", away: "/product/ul/modeling", sel: `[data-inforce-key="face"]`, typed: "123456", table: "sex,value\nM,100000\nF,120000\n"},
	{name: "lapse scale", route: "/product/fda/lapse", away: "/product/fda/modeling", sel: act421Scale, typed: "0.777", table: act355BySex},
	{name: "improvement rate", route: "/product/preneed/mortality", away: "/product/preneed/modeling", sel: `[data-part="rate"]`, typed: "0.02"},
	{name: "treaty YRT rates", route: "/product/preneed_re/reinsurance/1", away: "/product/preneed_re/modeling", sel: `#treaty-page [data-row="rates"]`, table: act355BySex, drops: true},
}

// A table picked from outside the model whose copy comes back once the section
// was opened again: a value typed there since stays, and the page says the pick
// was not used; with nothing typed, the table is in. What the page shows is
// what is saved.
func TestLateTableEveryControl(t *testing.T) {
	for _, k := range act421Tables {
		for _, typed := range []bool{true, false} {
			if typed && k.typed == "" {
				continue
			}
			t.Run(k.name+"/"+map[bool]string{true: "typed since", false: "nothing typed"}[typed], func(t *testing.T) {
				e := newEnvWith(t, act355Projection)
				if k.setUp != nil {
					k.setUp(t, e)
				}
				picked := filepath.Join(filepath.Dir(e.td), "act421_late.csv")
				table := k.table
				if table == "" {
					table = act421Scale2(t)
				}
				writeTo(t, picked, table)
				e.open(k.route)
				if k.reach != nil {
					k.reach(e)
				}
				e.wait(`!!document.querySelector(` + jsString(k.sel+" .src") + `)`)
				e.act421HoldPath("/api/tables/pick")
				e.act355Pick(k.sel, picked)
				e.wait(`window.__held > 0 && !document.querySelector("dialog[open]")`)
				e.act421Go(k.away)
				e.act421Go(k.route)
				e.wait(`!!document.querySelector(` + jsString(k.sel+" .src") + `)`)
				box := k.sel + " input:not([readonly])"
				if typed {
					if !e.has(box) {
						e.srcPick(k.sel, "value")
						e.wait(`!!document.querySelector(` + jsString(box) + `)`)
					}
					e.typeIn(box, k.typed)
					e.quietPage()
				}
				e.js(`window.__let()`, nil)
				e.act421Landed()
				shown := e.act421Page()
				has := slices.ContainsFunc(shown, func(s string) bool { return strings.Contains(s, "act421_late") })
				lost := typed || k.drops
				if has == lost {
					t.Errorf("the table is on the page: %v\n%s", has, strings.Join(shown, "\n"))
				}
				if typed && !slices.ContainsFunc(shown, func(s string) bool { return strings.HasSuffix(s, "[value] "+k.typed) }) {
					t.Errorf("%s is not on the page\n%s", k.typed, strings.Join(shown, "\n"))
				}
				if said := strings.Contains(e.banners(), "was not used"); said != lost {
					t.Errorf("the page says the pick was not used: %v", said)
				}
				var ok bool
				if !e.has("#unsaved.hidden") {
					if e.js(saveClick, &ok); !ok {
						t.Errorf("not saved: %s", e.banners())
					}
				}
				shown = e.act421Page()
				e.js(`import("./shell.js").then((m) => { m.shell.setDirty(false); return true; })`, nil)
				e.open("/home")
				e.reload()
				e.open(k.route)
				e.wait(`document.querySelectorAll("#main .num").length > 0`)
				e.quietPage()
				saved := e.act421Page()
				// (Left blank, this row reads Default before the first Save and
				// Value after it, with no pick held too.)
				blank := func(s string) bool { return strings.HasPrefix(s, "Change to the scheduled premium") }
				if shown, saved = slices.DeleteFunc(shown, blank), slices.DeleteFunc(saved, blank); !slices.Equal(saved, shown) {
					t.Errorf("the page showed\n%s\nthe file holds\n%s", strings.Join(shown, "\n"), strings.Join(saved, "\n"))
				}
				e.noErrors(k.name)
			})
		}
	}
}

// act421Scale2 is a shipped improvement scale, as a file.
func act421Scale2(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile("../../../tables/USA_Improvements/scale_g2_anb.csv")
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// act421Go opens another section of the product's page and waits for it to be
// drawn: a route is taken once the writes before it are done.
func (e *env) act421Go(route string) {
	e.t.Helper()
	e.js(`(location.hash = `+jsString("#"+route)+`, true)`, nil)
	e.wait(`document.querySelector("#main .kpage")?.dataset.section === ` + jsString(strings.Split(route, "/")[3]) + ` && !/^Opening/.test(document.getElementById("main").textContent)`)
}

// The choice a pick was started under changed while it is read: the
// improvement's type, where the rate reads the same under either; its switch
// off, and a treaty's form, which take no such pick: it is not used, and that
// is said.
func TestPickAfterChoiceChanged(t *testing.T) {
	for _, c := range []struct {
		name, route, sel, col string
		change                func(e *env)
		used                  bool
		asks                  string // the question a column asks first ("": none)
	}{
		{"improvement type", "/product/preneed/mortality", `[data-part="rate"]`, "issue_age", func(e *env) { e.segIn("#main", "Improvement", "Static") }, true, "Change it for every product"},
		{"improvement off", "/product/preneed/mortality", `[data-part="rate"]`, "issue_age", func(e *env) {
			e.segIn("#main", "Improvement", "None")
			e.wait(`!!document.querySelector("dialog[open] .dfoot .primary")`)
			e.clickSel("dialog[open] .dfoot .primary")
		}, false, "Change it for every product"},
		{"treaty form", "/product/preneed_re/reinsurance/1", `#treaty-page [data-row="rates"]`, "issue_age", func(e *env) { e.segIn("#treaty-page", "Form", "Coinsurance") }, false, "Change it for every product"},
	} {
		for _, kind := range []string{"column", "table"} {
			t.Run(c.name+"/"+kind, func(t *testing.T) {
				e := newEnv(t)
				picked := filepath.Join(filepath.Dir(e.td), "act421_late.csv")
				writeTo(t, picked, act421Scale2(t))
				e.open(c.route)
				e.wait(`!!document.querySelector(` + jsString(c.sel+" .src") + `)`)
				e.act421Hold()
				if kind == "table" {
					e.act355Pick(c.sel, picked)
					e.wait(`!document.querySelector("dialog[open]")`)
				} else {
					e.srcPick(c.sel, "inforce:"+c.col)
					e.act421Answer(c.asks)
				}
				e.wait(`import("./picker.js").then((m) => !!m.pickPending())`)
				c.change(e)
				e.act378Release()
				e.act421Landed()
				shown := e.act421Page()
				has := slices.ContainsFunc(shown, func(s string) bool {
					return strings.Contains(s, "act421_late") || strings.HasSuffix(s, "[inforce] "+c.col)
				})
				said := strings.Contains(e.banners(), "was not used")
				if why := map[string]string{"treaty form": "the treaty's form was changed", "improvement off": "improvement was turned off"}[c.name]; !strings.Contains(e.banners(), why) {
					t.Errorf("the page does not say %q: %q", why, e.banners())
				}
				if has != c.used || said == c.used {
					t.Errorf("the pick is used: %v, and said not to be: %v; want used: %v\n%s", has, said, c.used, strings.Join(shown, "\n"))
				}
				var ok bool
				if e.js(saveClick, &ok); !ok {
					t.Fatalf("not saved: %s", e.banners())
				}
				shown = e.act421Page()
				e.open("/home")
				e.open(c.route)
				e.wait(`document.querySelectorAll("#main .num").length > 0`)
				e.quietPage()
				if saved := e.act421Page(); !slices.Equal(saved, shown) {
					t.Errorf("the page showed\n%s\nthe file holds\n%s", strings.Join(shown, "\n"), strings.Join(saved, "\n"))
				}
			})
		}
	}
}

// A table picked on a table's page and still being copied when another is
// picked there, on the page opened again: the newer choice stays, and the page
// says the older was not used. Product, treaty and valuation pages.
func TestNewerTableStays(t *testing.T) {
	for _, c := range []struct {
		name, route, away, table string
		open                     func(t *testing.T) *env
	}{
		{"product", lapsePage, "/product/term/mortality", "policy_year,rate\n1,0.21\n2,0.22\n", termLapseCSV},
		{"treaty", "/product/preneed_re/reinsurance/1/table:rates", "/product/preneed_re/modeling", "", newEnv},
		{"valuation", "/valuation/ebs/scenarios/table:sba_curve", "/valuation/ebs/scenarios", "", func(t *testing.T) *env { return newModelEnv(t, "e2e_run.yaml", ebsRunFile, ownTableFixture) }},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := c.open(t)
			const pick, name = "#main [data-table-file] [data-table-pick]", "[data-table-name]"
			goTo := func(route string, page bool) {
				e.js(`(location.hash = `+jsString("#"+route)+`, true)`, nil)
				e.wait(`location.hash.split("?")[0] === ` + jsString("#"+route) + ` && !!document.querySelector("` + pick + `") === ` + map[bool]string{true: "true", false: "false"}[page])
			}
			e.open(c.route)
			e.wait(`!!document.querySelector("` + pick + `")`)
			e.quietPage()
			table := c.table
			if table == "" { // the page's own table
				var file string
				e.js(`document.querySelector("`+name+`").textContent`, &file)
				table = act421Find(t, e.td, file)
			}
			older, newer := filepath.Join(filepath.Dir(e.td), "act421_older.csv"), filepath.Join(filepath.Dir(e.td), "act421_newer.csv")
			writeTo(t, older, table)
			writeTo(t, newer, table+"\n")
			browse := func(path string) {
				e.clickSel(pick)
				e.wait(`!!document.querySelector(".kbrowser [data-browser-browse]")`)
				e.clickSel(".kbrowser [data-browser-browse]")
				e.pickPath(path)
				e.wait(`!document.querySelector("dialog[open]")`)
			}
			e.js(`(() => { const f = window.fetch, wait = new Promise((r) => { window.__let = () => { r(); return true; }; }); window.__held = 0;
				window.fetch = async (...a) => { if (a[0] === "/api/tables/pick" && String(a[1].body).includes("act421_older")) { window.__held++; await wait; } const r = await f(...a); if (a[0] === "/api/tables/pick" && String(a[1].body).includes("act421_newer")) window.__newer = true; return r; }; return true; })()`, nil)
			browse(older)
			e.wait(`window.__held === 1`)
			goTo(c.away, false)
			goTo(c.route, true)
			e.quietPage()
			browse(newer)
			e.wait(`window.__newer`) // (its own copy is in; the page waits for the older)
			e.js(`window.__let()`, nil)
			e.act421Landed()
			var shown string
			e.js(`document.querySelector("`+name+`").textContent`, &shown)
			if shown != "act421_newer.csv" {
				t.Errorf("the page shows %s, not the newer table", shown)
			}
			if !strings.Contains(e.banners(), "was not used") {
				t.Errorf("nothing says the older pick was not used: %q", e.banners())
			}
			var ok bool
			if e.js(saveClick, &ok); !ok {
				t.Fatalf("not saved: %s", e.banners())
			}
			goTo(c.away, false)
			e.reload()
			goTo(c.route, true)
			e.quietPage()
			e.js(`document.querySelector("`+name+`").textContent`, &shown)
			if shown != "act421_newer.csv" {
				t.Errorf("the file has %s, not the newer table", shown)
			}
		})
	}
}

// act421Find is the text of the one file of that name under dir, or in the
// shipped tables.
func act421Find(t *testing.T, dir, name string) string {
	t.Helper()
	var text string
	for _, root := range []string{dir, "../../../testdata", "../../../tables"} {
		filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() && d.Name() == name && text == "" {
				raw, _ := os.ReadFile(p)
				text = string(raw)
			}
			return nil
		})
	}
	if text == "" {
		t.Fatalf("no file %q", name)
	}
	return text
}

// Cells typed in a table's page after another table is picked there, no
// section opened: the table picked is in, and the page says what it replaced.
func TestTableReplacesCellsTypedSince(t *testing.T) {
	e := termLapseCSV(t)
	picked := filepath.Join(filepath.Dir(e.td), "act421_other.csv")
	writeTo(t, picked, "policy_year,rate\n1,0.21\n2,0.22\n")
	e.open(lapsePage)
	e.wait(`!!document.querySelector("` + act348Cell + `")`)
	e.act421HoldPath("/api/tables/pick")
	e.clickSel("#main [data-table-file] [data-table-pick]")
	e.wait(`!!document.querySelector(".kbrowser [data-browser-browse]")`)
	e.clickSel(".kbrowser [data-browser-browse]")
	e.pickPath(picked)
	e.wait(`window.__held > 0 && !document.querySelector("dialog[open]")`)
	e.typeIn(act348Cell, "0.33")
	e.js(`window.__let()`, nil)
	e.act421Landed()
	var cell string
	e.js(`document.querySelector("`+act348Cell+`").value`, &cell)
	if cell != "0.21" || !strings.Contains(e.banners(), "you picked replaced the cells typed") {
		t.Errorf("the cell reads %s, and the page says %q", cell, e.banners())
	}
}
