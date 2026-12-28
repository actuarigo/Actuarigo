//go:build e2e

package e2e

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/chromedp/cdproto/input"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"
	"github.com/goccy/go-yaml"
)

// ACT-436: a box typed over and then typed back saves what it shows. A
// table cell compared with the value it was drawn with, so the original
// typed back was ignored and Save wrote the value typed in between. Every
// kind of control is typed in here with real keys and left with Tab, and
// the files are read from disk.

// tbCase is one control. box is the page's expression for its element, run
// again before each value; setUp (nil for none) brings it on the page once
// the route is open.
type tbCase struct {
	name, route, box string
	setUp            func(e *env)
	a, b             string // two values other than the one it holds
	keep             string // why the box cleared is not tried ("": it is)
}

// tbEl is the element a selector finds.
func tbEl(sel string) string { return "document.querySelector(" + jsString(sel) + ")" }

// tbHeld is what the box holds.
func (e *env) tbHeld(box string) string {
	e.t.Helper()
	var v string
	e.js(`(() => { const i = `+box+`; return i.type === "checkbox" ? String(i.checked) : i.value ?? ""; })()`, &v)
	return v
}

// tbFiles are the model's files but what its runs keep (the store folder).
func (e *env) tbFiles() map[string]string {
	files := moreFiles(e.td)
	for name := range files {
		if strings.Contains(filepath.ToSlash(name), "/store/") {
			delete(files, name)
		}
	}
	return files
}

// tbRestore writes the files back as they were.
func (e *env) tbRestore(files map[string]string) {
	e.t.Helper()
	for name, text := range e.tbFiles() {
		was, ok := files[name]
		var err error
		if !ok {
			err = os.Remove(filepath.Join(e.td, name))
		} else if was != text {
			err = os.WriteFile(filepath.Join(e.td, name), []byte(was), 0o644)
		}
		if err != nil {
			e.t.Fatal(err)
		}
	}
}

// tbSaved types the values one after another in the case's box, on the page
// opened afresh, saves, and gives what the files then hold and what the box
// held when it was opened; the files are put back.
func (e *env) tbSaved(c tbCase, files map[string]string, values ...func(was string) string) (leaves map[string]string, was string) {
	e.t.Helper()
	if e.loaded {
		e.act350Drop()
	}
	e.open(c.route)
	e.reload()
	e.quietPage()
	if c.setUp != nil {
		c.setUp(e)
	}
	e.wait(`!!(` + c.box + `)`)
	was = e.tbHeld(c.box)
	last := was
	for _, v := range values {
		last = v(was)
		e.tbKeys(c.box, last)
	}
	if got := e.tbHeld(c.box); got != last && !(last == "" && c.keep == "") {
		e.t.Errorf("%q typed last, the box shows %q", last, got)
	}
	var unsaved, saved bool
	e.js(`!document.getElementById("unsaved").classList.contains("hidden")`, &unsaved)
	if unsaved {
		// (Structure asks before it writes other files too.)
		e.js(`(() => { clearInterval(window.__yes); window.__yes = setInterval(() => [...document.querySelectorAll("dialog[open] button")].find((b) => b.textContent === "Save")?.click(), 50); return true; })()`, nil)
		if e.js(saveClick, &saved); !saved {
			var said string
			e.js(`document.querySelector("dialog[open]")?.textContent ?? ""`, &said)
			e.t.Errorf("not saved: %s %s", e.banners(), said)
		}
	}
	leaves = tbLeaves(e.tbFiles())
	e.tbRestore(files)
	return leaves, was
}

// tbRun checks each case three ways against the same page with only the
// last value typed: a value and the original again (the files as they
// were), a value and the box cleared, and a value, another, and the first.
func (e *env) tbRun(cases []tbCase) {
	t := e.t
	is := func(x string) func(string) string { return func(string) string { return x } }
	back := func(was string) string { return was }
	for _, c := range cases {
		ok := t.Run(c.name, func(t *testing.T) {
			outer := e.t
			e.t = t
			defer func() { e.t = outer }()
			files := e.tbFiles()
			a, was := e.tbSaved(c, files, is(c.a))
			if tbDiff(tbLeaves(files), a) == "" {
				t.Fatalf("%q typed over %q saves nothing: the case shows nothing", c.a, was)
			}
			if got, _ := e.tbSaved(c, files, is(c.a), back); tbDiff(tbLeaves(files), got) != "" {
				t.Errorf("%q typed, then %q again: saved\n%s", c.a, was, tbDiff(tbLeaves(files), got))
			}
			if got, _ := e.tbSaved(c, files, is(c.a), is(c.b), is(c.a)); tbDiff(a, got) != "" {
				t.Errorf("%q, %q, %q typed: not what %q saves\n%s", c.a, c.b, c.a, c.a, tbDiff(a, got))
			}
			if c.keep == "" {
				want, _ := e.tbSaved(c, files, is(""))
				if got, _ := e.tbSaved(c, files, is(c.a), is("")); tbDiff(want, got) != "" {
					t.Errorf("%q typed, then cleared: not what the box cleared saves\n%s", c.a, tbDiff(want, got))
				}
			}
			e.noErrors(c.name)
		})
		if !ok && e.ctx.Err() != nil {
			t.Fatal("the browser is gone")
		}
	}
}

// tbLeaves are a model's files as what they hold: each value of each YAML file by
// its path, a number by its value (0.10 and 0.1 are one, "0.1" is not); a
// CSV its text.
func tbLeaves(files map[string]string) map[string]string {
	out := map[string]string{}
	var walk func(at string, v any)
	walk = func(at string, v any) {
		switch x := v.(type) {
		case map[string]any:
			for k, y := range x {
				walk(at+"."+k, y)
			}
		case []any:
			for i, y := range x {
				walk(fmt.Sprintf("%s[%d]", at, i), y)
			}
		case nil:
			out[at] = "null"
		default:
			if r := reflect.ValueOf(v); r.CanInt() {
				v = float64(r.Int())
			} else if r.CanUint() {
				v = float64(r.Uint())
			}
			out[at] = fmt.Sprintf("%#v", v) // a number and the same number in quotes differ
		}
	}
	for name, text := range files {
		if strings.HasSuffix(name, ".yaml") {
			var v any
			if yaml.Unmarshal([]byte(text), &v) == nil {
				walk(name, v)
				continue
			}
		}
		out[name] = text
	}
	return out
}

// tbDiff names what differs between two readings of the files ("" nothing).
func tbDiff(a, b map[string]string) string {
	var d []string
	cut := func(s string) string { return strings.ReplaceAll(s[:min(len(s), 80)], "\n", " ") }
	for k, v := range a {
		if w, ok := b[k]; !ok {
			d = append(d, k+": "+cut(v)+" -> gone")
		} else if w != v {
			d = append(d, k+": "+cut(v)+" -> "+cut(w))
		}
	}
	for k, v := range b {
		if _, ok := a[k]; !ok {
			d = append(d, k+": new "+cut(v))
		}
	}
	sort.Strings(d)
	return strings.Join(d, "\n")
}

// tbKeys types with real keys into the box the page expression el gives:
// what it holds selected and typed over ("" clears it), the box left with
// Tab.
func (e *env) tbKeys(el, text string) {
	e.t.Helper()
	e.tbFast(el, text)
	// A page that asks the server draws its answer.
	e.quietPage()
}

// tbFast is tbKeys not waiting for the server: only for the redraw a box
// asks for as it is left, which comes after the key.
func (e *env) tbFast(el, text string) {
	e.t.Helper()
	e.js(`(() => { const i = `+el+`; if (!i) throw new Error("no box"); i.scrollIntoView({ block: "center" }); i.focus(); if (i.select) i.select(); })()`, nil)
	if text == "" {
		text = "\b"
	}
	if err := chromedp.Run(e.ctx, chromedp.KeyEvent(text), chromedp.KeyEvent("\t")); err != nil {
		e.t.Fatal(err)
	}
	e.js(`new Promise((r) => setTimeout(r, 40))`, nil)
}

// The kit's table cells (textCell): a number per block, per legal entity
// and per product, a line of rates, an amount per group, and a rating and
// its rate.
func TestCellTypedBack(t *testing.T) {
	for _, m := range []struct {
		fixture string
		cases   []tbCase
	}{
		{"ebs", []tbCase{
			{"per block", "/valuation/ebs/liabilities/lapse_cost", tbEl(aria("Sigma: deal_7")), nil, "0.31", "0.45", ""},
			{"per legal entity", "/valuation/ebs/capital", tbEl(aria("Modified ECR: reinsurer_a")), nil, "6100", "7200", ""},
			{"rating's rate", "/valuation/ebs/assets/costs", tbEl(`[data-row="rules:replace.defaults.by_rating"] tr[data-row="0"] td:nth-child(2) input.ctext`), nil, "0.0123", "0.0234", ""},
			{"rating's name", "/valuation/ebs/assets/costs", tbEl(`[data-row="rules:replace.defaults.by_rating"] tr[data-row="0"] td:nth-child(1) input.ctext`), nil, "BB", "CCC", "a rating with no name is no line of the table"},
		}},
		{"ifrs17", []tbCase{
			{"per product", "/valuation/ifrs17/liabilities", tbEl(`#valuation-page input.ctext[placeholder]`), nil, "0.013", "0.017", ""},
		}},
		{"us_stat_two_entities", []tbCase{
			{"line of rates", "/valuation/a_stat/liabilities", tbEl(`[data-row="block:us_stat.vm20.npr_rates.seed"] input.ctext[data-cell="year"]`), nil, "2019", "2018", ""},
			{"amount by group", "/valuation/a_stat/liabilities/amounts", tbEl(`#valuation-page tr[data-row="a_term/term"] td:nth-child(2) input.ctext`), nil, "123", "456", ""},
			{"entity's jurisdiction", "/structure/entities", tbEl(`input.ctext[data-jurisdiction-of="a"]`), nil, "Bermuda", "Barbados", ""},
			{"entity's year end", "/structure/entities", tbEl(`input.ctext[data-year-end-of="a"]`), nil, "06-30", "09-30", ""},
			{"entity's currency", "/structure/entities", tbEl(`input.ctext[data-currency-of="a"]`), nil, "BMD", "CAD", ""},
			{"entity's name", "/structure/entities", tbEl(`input.ctext[data-entity-name]`), nil, "zed", "zeta", "an entity has a name"},
		}},
	} {
		t.Run(m.fixture, func(t *testing.T) { newReportingFixtureEnv(t, m.fixture).tbRun(m.cases) })
	}
}

// Every other kind of box: it hands over each key, or compares with what
// the page holds now.
func TestBoxTypedBack(t *testing.T) {
	e := newEnv(t)
	e.tbRun([]tbCase{
		{"source field", "/product/ul/crediting", tbEl(aria("Guaranteed minimum rate")), nil, "0.015", "0.025", ""},
		{"rate box", "/product/iswl/crediting", tbEl(aria("Current (stub) rate")), nil, "0.045", "0.035", "the field takes no blank"},
		{"table on Default", "/product/fda/valuation", tbEl(aria("Annuitization purchase mortality")), nil, "0.012", "0.013", ""},
		{"year box", "/product/endowment/features", tbEl(aria("Paid at the end of policy year")), nil, "4", "6", "a payment has a year"},
		{"table page cell", "/product/term/lapse/table:lapse.rates_by_policy_year", tbEl(`[data-table-page-of] input.cell[aria-label="Policy year 1"]`), nil, "0.11", "0.12", "a year inside a list has a rate"},
		{"end of a range", "/product/preneed/features/limited_death_benefit", tbEl(`#main input.rto`), nil, "3", "4", "a range that is not the last has an end"},
		{"values by range", "/product/preneed/features/limited_death_benefit", tbEl(`#main input.rv`), nil, "0.35", "0.45", "a blank keeps the number"},
	})
}

// The strategy page's own table: a name and a number.
func TestStrategyBoxTypedBack(t *testing.T) {
	e, _ := newStarterEnv(t, "alm")
	e.tbRun([]tbCase{
		{"name of a bond", "/strategy/starter_fixed", tbEl(aria("Name of bond 1")), nil, "zed", "zeta", "a bond has a name"},
		{"number", "/strategy/starter_fixed", tbEl(`#main input[aria-label^="Term of "]`), nil, "8", "9", "a bond has a term"},
	})
}

// An asset class's list by year, on Default and on Value: cleared it is
// blank, not an empty list, which the loader refuses; so is Value picked
// with none typed.
func TestListByYearTypedBack(t *testing.T) {
	const field = `#main .num[data-field="Multiplier by projection year"]`
	list := tbCase{"", "/asset/Bonds/credit", tbEl(field + " input"), nil, "1.7", "2.5", ""}
	e, model := newStarterEnv(t, "assets_coverage")
	list.name = "on Default"
	e.tbRun([]tbCase{list})
	file := filepath.Join(model, "assets", "bonds_assumptions.yaml")
	blank := string(mustRead(t, file))
	picked := list
	picked.setUp = func(e *env) {
		e.sensPick(field, "value")
		e.quietPage()
	}
	if got, _ := e.tbSaved(picked, e.tbFiles()); tbDiff(tbLeaves(e.tbFiles()), got) != "" {
		t.Errorf("Value picked and none typed: saved %s", tbDiff(tbLeaves(e.tbFiles()), got))
	}
	writeTo(t, file, strings.Replace(blank, "\ndefaults:\n", "\ndefaults:\n  scalar_by_projection_year: [1.5]\n", 1))
	list.name = "on Value"
	e.tbRun([]tbCase{list})
	got, was := e.tbSaved(list, e.tbFiles(), func(string) string { return "" })
	if d := tbDiff(tbLeaves(map[string]string{"x.yaml": blank}), onlyFile(got, "assets/bonds_assumptions.yaml")); was != "1.5" || d != "" {
		t.Errorf("%s cleared: saved %s", was, d)
	}
}

// The same on a stress, over a class with a multiplier of its own: cleared, it
// runs as the page shows it, blank, and not as the class's: the file holds ~,
// as the menu's Default writes, and the page says the same loaded again.
func TestListByYearClearedOnAStress(t *testing.T) {
	const field = `#main .num[data-field="Multiplier by projection year"]`
	for _, c := range []struct{ name, req, portfolio, file string }{
		{"one portfolio", `{name: "up", portfolios: ["coverage"]}`, "coverage", "coverage_up.yaml"},
		{"every portfolio", `{name: "up", all_portfolios: true}`, "", "all_portfolios_up.yaml"},
	} {
		t.Run(c.name, func(t *testing.T) {
			e, model := sn3aEnv(t, "assets_coverage", c.req)
			class := filepath.Join(model, "assets", "bonds_assumptions.yaml")
			writeTo(t, class, strings.Replace(string(mustRead(t, class)), "\ndefaults:\n", "\ndefaults:\n  scalar_by_projection_year: [1.5]\n", 1))
			e.open(stressRoute("up", c.portfolio, "class/bonds/credit"))
			e.wait(`!!document.querySelector(` + jsString(field) + `)`)
			e.sensPick(field, "value")
			e.tbKeys(tbEl(field+" input"), "2.5")
			e.appFixSave()
			e.tbKeys(tbEl(field+" input"), "")
			e.appFixSave()
			if got := string(mustRead(t, filepath.Join(model, "sens", c.file))); !strings.Contains(got, "scalar_by_projection_year: ~") {
				t.Errorf("cleared, the stress holds\n%s", got)
			}
			says := func() (x string) {
				e.quietPage()
				e.js(`document.querySelector(`+jsString(field)+`).querySelector("input")?.placeholder + " | " + [...document.querySelectorAll("[data-readback-for]")].map((r) => r.innerText).join(" ")`, &x)
				return x
			}
			saved := says()
			e.reload()
			e.wait(`!!document.querySelector(` + jsString(field) + `)`)
			if again := says(); again != saved || !strings.HasPrefix(again, "1 |") && !strings.HasPrefix(again, "blank — runs as 1") || strings.Contains(again, "× 1.5") {
				t.Errorf("saved, the page says %q, and loaded again %q", saved, again)
			}
		})
	}
}

// A generator's shifts have no blank: emptied, Save is refused, and the file
// keeps those it had.
func TestGeneratorShiftsEmptied(t *testing.T) {
	e, dir := retypeEnv(t)
	path := filepath.Join(dir, "fw.yaml")
	writeTo(t, path, retypeSaved("forward", "fw"))
	before := string(mustRead(t, path))
	e.reopen("/economics/generators/" + url.PathEscape(path))
	for range 2 {
		e.js(`document.querySelector('[id="field-forward.shifts"] button[aria-label^="Remove"], [id="field-forward.shifts"] button[aria-label^="Merge"]').click()`, nil)
		e.quietPage()
	}
	var saved bool
	if e.js(saveClick, &saved); saved || !strings.Contains(e.banners(), "give at least one shift") {
		t.Errorf("saved %v, the page says %q", saved, e.banners())
	}
	if got := string(mustRead(t, path)); got != before {
		t.Errorf("the refused Save wrote\n%s", got)
	}
}

// onlyFile is one file's leaves, under the name x.yaml.
func onlyFile(leaves map[string]string, name string) map[string]string {
	out := map[string]string{}
	for k, v := range leaves {
		if rest, ok := strings.CutPrefix(k, name); ok {
			out["x.yaml"+rest] = v
		}
	}
	return out
}

// A treaty's date box (the browser's own), typed a segment at a time; the
// rules editor's condition and value; the paste box under a list by range:
// the last value typed is the one saved, whatever came between.
func TestOtherBoxTypedBack(t *testing.T) {
	keys := func(box string, sends []string) func(e *env) {
		return func(e *env) {
			for _, x := range sends {
				e.wait(`!!(` + box + `)`)
				e.js(`(() => { const i = `+box+`; i.scrollIntoView({ block: "center" }); i.focus(); if (i.type !== "date") i.select(); })()`, nil)
				for _, k := range []string{x, "\t"} {
					if err := chromedp.Run(e.ctx, chromedp.KeyEvent(k)); err != nil {
						e.t.Fatal(err)
					}
				}
				e.js(`new Promise((r) => setTimeout(r, 40))`, nil)
				e.quietPage()
			}
		}
	}
	const ldb = "/product/preneed/features/limited_death_benefit" // a schedule for each graded schedule: the rules editor
	e := newEnv(t)
	for _, c := range []struct {
		name, route, box string
		setUp            func(e *env)
		a, b             string
	}{
		{"date", "/product/preneed_re/reinsurance/0", tbEl(`#treaty-page input[aria-label='Takes effect on']`), func(e *env) {
			e.wait(`!!document.querySelector('#treaty-page [data-seg="Takes effect"]')`)
			e.seg("Takes effect", "date")
		}, "06302025", "07312025"},
		{"rule's condition", ldb, tbEl(aria("graded schedule")), nil, "0.10|0.31", "0.10|0.32"},
		{"rule's value", ldb, tbEl(aria("Share of face, policy months 1 to 12")), nil, "0.15", "0.17"},
		{"paste box", ldb, tbEl(aria("Schedule by policy month as a list")), func(e *env) {
			e.wait(`!!document.querySelector("#main [data-paste]")`)
			e.clickSel("#main [data-paste]")
		}, "0.2, 0.4", "0.3, 0.6"},
	} {
		t.Run(c.name, func(t *testing.T) {
			outer := e.t
			e.t = t
			defer func() { e.t = outer }()
			files := e.tbFiles()
			run := func(sends ...string) map[string]string {
				got, _ := e.tbSaved(tbCase{c.name, c.route, `document.getElementById("main")`, func(e *env) {
					if c.setUp != nil {
						c.setUp(e)
					}
					keys(c.box, sends)(e)
				}, "", "", ""}, files)
				return got
			}
			a, b := run(c.a), run(c.b)
			if tbDiff(a, b) == "" || tbDiff(tbLeaves(files), a) == "" {
				t.Fatalf("%q and %q save the same, or nothing: the case shows nothing", c.a, c.b)
			}
			if d := tbDiff(a, run(c.a, c.b, c.a)); d != "" {
				t.Errorf("%q, %q, %q typed: not what %q saves\n%s", c.a, c.b, c.a, c.a, d)
			}
		})
	}
}

// The layout wizard's factor: typed and typed back, and cleared, which is as
// written (a factor of 1); 0 is not taken. Text that is no number stays in the
// box, marked, and Save is refused; the number typed back, it is as it was.
func TestWizardFactorTypedBack(t *testing.T) {
	e := newEnv(t)
	e.open("/assets/formats/new?record=bond_holdings&sample=" + enc(filepath.Join(e.td, "assets", "vendor_like", "bonds_sp.csv")))
	const box = `#main input[aria-label="par factor"]`
	e.wait(`!!document.querySelector('#rail [data-section="wstep-4"]')`)
	e.clickSel(`#rail [data-section="wstep-4"]`)
	e.wait(`!!document.querySelector('[data-scale="par"]')`)
	e.js(`(async () => { `+wizJS+` await choose('[data-scale="par"]', "other"); return true; })()`, nil)
	e.wait(`!!document.querySelector(` + jsString(box) + `)`)
	const back = 6 // 1000 typed back over 5e
	for i, c := range []struct{ typed, want string }{{"1000", "1000"}, {"1", "1"}, {"250", "250"}, {"0", "250"}, {"1000", "1000"}, {"5e", "5e"}, {"1000", "1000"}, {"", "1"}} {
		if c.typed == "5e" { // (nothing else changed on the page)
			e.act350Drop()
		}
		e.tbKeys(tbEl(box), c.typed)
		if got := e.tbHeld(tbEl(box)); got != c.want {
			t.Errorf("%q typed: the box holds %q, want %q", c.typed, got, c.want)
		}
		var marked, unsaved bool
		e.js(tbEl(box)+`.classList.contains("invalid")`, &marked)
		e.js(`!document.getElementById("unsaved").classList.contains("hidden")`, &unsaved)
		if marked != (c.typed == "5e") {
			t.Errorf("%q typed: the box marked %v", c.typed, marked)
		}
		if c.typed == "5e" {
			files := e.tbFiles()
			e.js(`(document.getElementById("btnSave").click(), true)`, nil)
			e.quietPage()
			if said := e.banners(); !strings.Contains(said, "“5e” in par factor") || tbDiff(files, e.tbFiles()) != "" {
				t.Errorf("5e: Save says %q, and wrote %s", said, tbDiff(files, e.tbFiles()))
			}
		}
		if i == back && unsaved {
			t.Error("1000 typed back over 5e: the page is marked unsaved")
		}
	}
	e.noErrors("the wizard's factor")
}

// The wizard's preview, answered while a box is being typed in, leaves the
// box alone until it is left: it drew the steps again, and the text went.
func TestWizardPreviewLeavesTypingAlone(t *testing.T) {
	e := newEnv(t)
	e.open("/assets/formats/new?record=bond_holdings&sample=" + enc(filepath.Join(e.td, "assets", "vendor_like", "bonds_sp.csv")))
	const box = `#main input[aria-label="par factor"]`
	e.wait(`!!document.querySelector('#rail [data-section="wstep-4"]')`)
	e.clickSel(`#rail [data-section="wstep-4"]`)
	e.wait(`!!document.querySelector('[data-scale="par"]')`)
	// (settled: the page's first preview, asked for 250 ms after it opens, has
	// answered, so it is not counted among the held.)
	e.js(`(async () => { `+wizJS+` await choose('[data-scale="par"]', "other"); await settled(); return true; })()`, nil)
	// The previews held until let go; what each asks for, kept.
	e.js(`(() => { const f = window.fetch; window.__held = []; window.__scales = []; window.fetch = (...a) => { if (!/layout.*preview|preview.*layout/i.test(String(a[0]))) return f(...a); window.__scales.push(JSON.parse(a[1].body).layout.fields.par.scale ?? 1); return new Promise((r) => window.__held.push(() => r(f(...a)))); }; return true; })()`, nil)
	letGo := func(n int) {
		t.Helper()
		e.wait(`window.__held.length === ` + itoa(n))
		e.js(`(async () => { window.__held[`+itoa(n-1)+`](); await new Promise((r) => setTimeout(r, 1200)); return true; })()`, nil)
	}
	e.tbFast(tbEl(box), "250")
	e.wait(`window.__held.length === 1`)
	e.js(`(() => { const i = `+tbEl(box)+`; i.focus(); i.select(); return true; })()`, nil)
	if err := chromedp.Run(e.ctx, chromedp.KeyEvent("10")); err != nil {
		t.Fatal(err)
	}
	letGo(1)
	if got := e.tbHeld(tbEl(box)); got != "10" {
		t.Errorf("the preview answered while 1000 was typed: the box holds %q, want 10", got)
	}
	if err := chromedp.Run(e.ctx, chromedp.KeyEvent("00"), chromedp.KeyEvent("\t")); err != nil {
		t.Fatal(err)
	}
	letGo(2)
	var scale string
	e.js(`String(window.__scales.at(-1))`, &scale)
	if got := e.tbHeld(tbEl(box)); got != "1000" || scale != "1000" {
		t.Errorf("1000 typed over 250: the box holds %q and the format %q", got, scale)
	}
	e.noErrors("the wizard's preview")
}

// Previews answered out of order, and Save with the steps not yet drawn: the
// newest answer is the one shown, and Save clicked sends what was typed last.
func TestWizardPreviewOrderAndSave(t *testing.T) {
	const box = `#main input[aria-label="par factor"]`
	e := newEnv(t)
	e.open("/assets/formats/new?record=bond_holdings&sample=" + enc(filepath.Join(e.td, "assets", "vendor_like", "bonds_sp.csv")))
	e.wait(`!!document.querySelector('#rail [data-section="wstep-4"]')`)
	e.clickSel(`#rail [data-section="wstep-4"]`)
	e.wait(`!!document.querySelector('[data-scale="par"]')`)
	e.js(`(async () => { `+wizJS+` while (q("#step-3 .tag.suggested")) await click("#step-3 .tag.suggested"); await choose('[data-scale="par"]', "other"); return true; })()`, nil)
	e.quietPage()
	e.js(`new Promise((r) => setTimeout(r, 600))`, nil)
	e.quietPage()
	e.js(`(() => { const f = window.fetch; window.__held = []; window.fetch = (...a) => /layouts\/preview/.test(String(a[0])) ? new Promise((r) => window.__held.push(() => r(f(...a)))) : f(...a); return true; })()`, nil)
	e.tbFast(tbEl(box), "250")
	e.wait(`window.__held.length === 1`)
	e.tbFast(tbEl(box), "1000")
	e.wait(`window.__held.length === 2`)
	// The newer answered first, then the older.
	for _, i := range []string{"1", "0"} {
		e.js(`(async () => { window.__held[`+i+`](); await new Promise((r) => setTimeout(r, 700)); return true; })()`, nil)
		var yaml string
		e.js(`document.querySelector(".yamlpanel").textContent`, &yaml)
		if got := e.tbHeld(tbEl(box)); got != "1000" || !strings.Contains(yaml, "scale: 1000") {
			t.Errorf("preview %s answered: the box holds %q, the layout shown\n%s", i, got, yaml)
		}
	}
	// Typed again, and saved before any preview of it is answered.
	e.tbFast(tbEl(box), "500")
	e.js(`document.getElementById("w-save").click()`, nil)
	e.wait(`!location.hash.startsWith("#/assets/formats/new")`)
	files, _ := filepath.Glob(filepath.Join(e.td, "formats", "assets", "*.yaml"))
	held := ""
	for _, f := range files {
		held += string(mustRead(t, f))
	}
	if !strings.Contains(held, "scale: 500") {
		t.Errorf("500 typed and saved: the format holds\n%s", held)
	}
}

// Another step pressed with the mouse from a box typed in, a preview waiting
// for the box to be left: the steps are drawn again once the button is let
// go, so the click is not lost.
func TestWizardStepPressedFromABox(t *testing.T) {
	e := newEnv(t)
	e.open("/assets/formats/new?record=bond_holdings&sample=" + enc(filepath.Join(e.td, "assets", "vendor_like", "bonds_sp.csv")))
	const box, step = `#main input[aria-label="par factor"]`, `#rail [data-section="wstep-3"]`
	e.wait(`!!document.querySelector('#rail [data-section="wstep-4"]')`)
	e.clickSel(`#rail [data-section="wstep-4"]`)
	e.wait(`!!document.querySelector('[data-scale="par"]')`)
	e.js(`(async () => { `+wizJS+` await choose('[data-scale="par"]', "other"); return true; })()`, nil)
	e.js(`new Promise((r) => setTimeout(r, 600))`, nil)
	e.quietPage()
	// The preview of the factor typed is held, the caret put back in the box,
	// and only then is it answered: it waits, the box not drawn again.
	e.js(`(() => { const f = window.fetch; window.__held = []; window.fetch = (...a) => /layouts\/preview/.test(String(a[0])) ? new Promise((r) => window.__held.push(async () => { const x = await f(...a); r(x); return x; })) : f(...a); return true; })()`, nil)
	e.tbFast(tbEl(box), "250")
	e.wait(`window.__held.length === 1`)
	var waits bool
	e.js(`(async () => { const i = window.__box = `+tbEl(box)+`; i.focus(); await window.__held[0](); await new Promise((r) => setTimeout(r, 300)); return i.isConnected && document.activeElement === i; })()`, &waits)
	if !waits {
		t.Fatal("the preview answered with the caret in the box drew the box again")
	}
	x, y := e.center(step)
	press := func(typ input.MouseType) {
		t.Helper()
		if err := chromedp.Run(e.ctx, input.DispatchMouseEvent(typ, x, y).WithButton(input.Left).WithClickCount(1)); err != nil {
			t.Fatal(err)
		}
	}
	press(input.MousePressed)
	e.js(`new Promise((r) => setTimeout(r, 150))`, nil) // as long as a finger takes
	var held bool
	if e.js(`window.__box.isConnected`, &held); !held {
		t.Error("the steps were drawn again with the button still down")
	}
	press(input.MouseReleased)
	e.wait(`document.getElementById("step-3").offsetParent !== null`)
	e.wait(`!window.__box.isConnected`) // and the steps are drawn on the preview
	if got := e.tbHeld(tbEl(box)); got != "250" {
		t.Errorf("the box holds %q", got)
	}
	e.noErrors("a step pressed")
}

// The end of a range above the last row, which takes no blank (ACT-383):
// typed and then cleared, Save is refused, and no file holds the value typed.
func TestRangeEndCleared(t *testing.T) {
	e := newEnv(t)
	box := tbEl(aria("Through month, policy months from 1"))
	e.open("/product/preneed/features/limited_death_benefit")
	e.wait(`!!` + box)
	files := e.tbFiles()
	e.tbKeys(box, "11")
	e.tbKeys(box, "")
	var saved bool
	if e.js(saveClick, &saved); saved {
		t.Error("saved with the end of a range cleared")
	}
	if d := tbDiff(tbLeaves(files), tbLeaves(e.tbFiles())); d != "" {
		t.Errorf("the refused Save wrote %s", d)
	}
}

// A scheduled premium's share cleared is left out, as Default is: the file
// is written and what the product still needs is listed, never refused.
func TestScheduledShareCleared(t *testing.T) {
	e := newEnv(t)
	box := tbEl(`[data-scheduled-row] .num input`)
	pick := func(value string, typed ...string) func(e *env) {
		return func(e *env) {
			e.wait(`!!document.querySelector("[data-scheduled-premium] .num .src")`)
			e.sensPick(`[data-scheduled-premium] .num`, value)
			e.quietPage()
			for _, x := range typed {
				e.tbKeys(box, x)
			}
			e.js(`document.getElementById("btnSave").click()`, nil)
			e.wait(`document.getElementById("unsaved").classList.contains("hidden")`)
		}
	}
	files := e.tbFiles()
	want, _ := e.tbSaved(tbCase{"", "/product/ul/premiums", box, pick("default"), "", "", ""}, files)
	if want["liability_assumptions_ul.yaml.premium.type"] != `"fixed_pct"` {
		t.Fatalf("Default did not make the premium a share: %q", want["liability_assumptions_ul.yaml.premium.type"])
	}
	for name, p := range map[string]func(e *env){"cleared": pick("value", "0.02", ""), "never typed": pick("value")} {
		if got, _ := e.tbSaved(tbCase{"", "/product/ul/premiums", box, p, "", "", ""}, files); tbDiff(want, got) != "" {
			t.Errorf("the share %s: not what Default saves\n%s", name, tbDiff(want, got))
		}
	}
	e.errors = nil
}

// What the file says, not only what it means: the number is unquoted, and the
// comments and the other keys are as they were. A cell that was blank under
// the setting's one value for every block, typed in and cleared, too.
func TestCellTypedBackText(t *testing.T) {
	const box = `#main input[aria-label="Sigma: deal_7"]`
	const own = "  lapse_sigma: {blocks: {deal_7: 0.10}}"
	for _, c := range []struct {
		name, held string // the setting's line
		values     []string
	}{
		{"its own value", own, []string{"0.31", "0.1"}},
		{"blank", "", []string{"0.31", ""}},
		{"one value for every block", "  lapse_sigma: 0.10", nil}, // the value it shows, over 0.31
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newReportingFixtureEnv(t, "ebs")
			file := filepath.Join(e.td, "reporting", "ebs", "reporting", "setup.yaml")
			before := string(mustRead(t, file))
			if !strings.Contains(before, own+"\n") {
				t.Fatal("the fixture's lapse sigma is written another way")
			}
			held := c.held
			if held != "" {
				held += "\n"
			}
			before = strings.Replace(before, own+"\n", held, 1)
			writeTo(t, file, before)
			e.open("/valuation/ebs/liabilities/lapse_cost")
			e.wait(`!!` + tbEl(box))
			was := e.tbHeld(tbEl(box))
			values := c.values
			if values == nil {
				values = []string{"0.31", was}
			}
			for _, x := range values {
				e.tbKeys(tbEl(box), x)
			}
			e.saved()
			after := string(mustRead(t, file))
			t.Logf("the box held %q", was)
			if d := tbDiff(tbLeaves(map[string]string{"s.yaml": before}), tbLeaves(map[string]string{"s.yaml": after})); d != "" {
				t.Errorf("saved %s", d)
			}
			if strings.Contains(after, "0.31") || strings.Contains(after, `"0.1`) {
				t.Errorf("the file holds 0.31 or a number in quotes:\n%s", after)
			}
			// Every line but the setting's own.
			rest := func(text string) (out []string) {
				for _, l := range strings.Split(text, "\n") {
					if x := strings.TrimSpace(l); !strings.HasPrefix(x, "lapse_sigma") && x != "blocks:" && !strings.HasPrefix(x, "deal_7: 0.1") {
						out = append(out, l)
					}
				}
				return out
			}
			if a, b := strings.Join(rest(before), "\n"), strings.Join(rest(after), "\n"); a != b {
				t.Errorf("the rest of the file changed: %q", lineDiff([]byte(a), []byte(b)))
			}
		})
	}
}

// Choices: another picked and the first again, by the keyboard.
func TestChoicePickedBack(t *testing.T) {
	for _, c := range []struct {
		name        string
		env         func(t *testing.T) *env
		route, box  string
		there, back string
	}{
		{"dropdown", newEnv, "/product/iul/fixed/7", tbEl(`#main select[aria-label="Scenario rate tenor"]`), kb.ArrowDown, kb.ArrowUp},
		{"switch", func(t *testing.T) *env { return newReportingFixtureEnv(t, "ebs") }, "/structure/entities", tbEl(`#main tr[data-row^="block:"] input[type=checkbox]:not(:disabled)`), " ", " "},
		{"two-way choice", func(t *testing.T) *env { return newReportingFixtureEnv(t, "ebs") }, "/valuation/ebs/liabilities", tbEl(`[data-table="setting:bel_method"] tr[data-row="deal_7"] input:checked`), kb.ArrowRight, kb.ArrowLeft},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := c.env(t)
			files := e.tbFiles()
			run := func(keys ...string) map[string]string {
				k := tbCase{c.name, c.route, c.box, func(e *env) {
					e.wait(`!!(` + c.box + `)`)
					for _, x := range keys {
						e.js(c.box+`.focus()`, nil)
						if err := chromedp.Run(e.ctx, chromedp.KeyEvent(x)); err != nil {
							t.Fatal(err)
						}
						e.js(`new Promise((r) => setTimeout(r, 40))`, nil)
						e.quietPage()
					}
				}, "", "", ""}
				got, _ := e.tbSaved(k, files)
				return got
			}
			if tbDiff(tbLeaves(files), run(c.there)) == "" {
				t.Fatal("the other choice saves nothing: the case shows nothing")
			}
			if d := tbDiff(tbLeaves(files), run(c.there, c.back)); d != "" {
				t.Errorf("the first choice again: saved\n%s", d)
			}
			e.noErrors(c.name)
		})
	}
}

// A sensitivity's boxes: Scale's and Add's operand and Value's number.
func TestSensitivityBoxTypedBack(t *testing.T) {
	e := newEnv(t)
	e.sn4Create(`{name: "act436", lines: ["fda"]}`)
	const scale = "[id='field-lapse.scalar']"
	route := sensRoute("act436", "fda", "lapse")
	pick := func(value, typed string) func(e *env) {
		return func(e *env) {
			e.wait(`!!document.querySelector("` + scale + ` .num[data-source=base]")`)
			e.sensPick(scale, value)
			e.wait(`!!document.querySelector("` + scale + ` .num input")`)
			// The box holds a number of its own, typed before.
			e.tbKeys(tbEl(scale+" .num input"), typed)
		}
	}
	for _, c := range []struct{ name, source, held, a string }{{"operand", "scale", "1.1", "1.3"}, {"added", "add", "0.01", "0.03"}, {"value", "value", "0.9", "0.7"}} {
		t.Run(c.name, func(t *testing.T) {
			outer := e.t
			e.t = t
			defer func() { e.t = outer }()
			files := e.tbFiles()
			k := tbCase{c.name, route, tbEl(scale + " .num input"), pick(c.source, c.held), c.a, "", ""}
			want, _ := e.tbSaved(k, files)
			mid, _ := e.tbSaved(k, files, func(string) string { return c.a })
			got, _ := e.tbSaved(k, files, func(string) string { return c.a }, func(string) string { return c.held })
			if tbDiff(want, mid) == "" {
				t.Fatalf("%s saves what %s does: the case shows nothing", c.a, c.held)
			}
			if d := tbDiff(want, got); d != "" {
				t.Errorf("%s, then %s again: saved\n%s", c.a, c.held, d)
			}
		})
	}
}

// New sales' grid: a cell, and the grid shown as text.
func TestGridTypedBack(t *testing.T) {
	e, _ := act383Sales(t, act383Years)
	const grid = `#ns-sales [data-sheet="Sales by year"]`
	open := func(e *env) { e.wait(`!!document.querySelector("#ns-sales [data-sheet]")`) }
	e.tbRun([]tbCase{
		{"cell", "/product/fda/policies/new_sales", tbEl(grid + ` input[data-row="1"]`), open, "210", "220", ""},
		{"as text", "/product/fda/policies/new_sales", tbEl(grid + ` textarea`), func(e *env) {
			open(e)
			e.clickSel(grid + " [data-sheet-text]")
		}, "100, 210, 300", "100, 220, 300", "the plan needs a year of sales"},
	})
}

// A box that writes the in-force format as it is left, typed in again
// before that write is answered: slow, and slow and then refused. The box
// and the format agree, on the page and once it is loaded again.
func TestInforceBoxTypedBackWhileSaving(t *testing.T) {
	e := newEnv(t)
	box := tbEl(aria("Premiums paid to date"))
	for _, c := range []struct {
		name   string
		file   string // what the format holds for every policy ("": nothing)
		refuse int    // how many of the writes, the first ones, are refused
		values []string
		want   string
	}{
		{"cleared", "", 0, []string{"7", ""}, ""},
		{"typed back", "9", 0, []string{"7", "9"}, "9"},
		{"and once more", "9", 0, []string{"7", "9", "7"}, "7"},
		{"the first refused", "", 1, []string{"7", "9"}, "9"},
		{"the first refused, typed again", "", 1, []string{"7", "9", "7"}, "7"},
	} {
		t.Run(c.name, func(t *testing.T) {
			outer := e.t
			e.t = t
			defer func() { e.t = outer }()
			files := moreFiles(e.td)
			defer e.tbRestore(files)
			e.open("/product/iul/balances")
			e.reload()
			e.wait(`!!(` + box + `)`)
			if c.file != "" {
				e.tbKeys(box, c.file)
				e.wait(box + `?.value === ` + jsString(c.file))
			}
			e.js(`(() => { const f = window.fetch; window.__writes = 0; window.__done = 0; window.fetch = async (...a) => { if (!/layout.*save|save.*layout/i.test(String(a[0]))) return f(...a); const n = ++window.__writes; await new Promise((r) => setTimeout(r, 700)); const r = n <= `+itoa(c.refuse)+` ? new Response(JSON.stringify({ error: "refused by the test" }), { status: 400, headers: { "Content-Type": "application/json" } }) : await f(...a); window.__done++; return r; }; return true; })()`, nil)
			for _, v := range c.values {
				e.tbFast(box, v)
			}
			e.wait(`window.__done === ` + itoa(len(c.values)))
			e.quietPage()
			agree := func(when string) {
				t.Helper()
				held := e.tbHeld(box)
				got := strings.Trim(tbLeaves(moreFiles(e.td))["inforce/actuarigo_iul.yaml.fields.premiums_paid.value"], `"`) // (a format's value is text)
				if got != c.want || held != c.want {
					t.Errorf("%q typed, %s: the format holds %q and the box %q, want %q", c.values, when, got, held, c.want)
				}
			}
			agree("the writes answered")
			e.act350Drop()
			e.reload()
			e.wait(`!!(` + box + `)`)
			agree("the page loaded again")
			e.errors = nil // the refusal is the test's own
		})
	}
}
