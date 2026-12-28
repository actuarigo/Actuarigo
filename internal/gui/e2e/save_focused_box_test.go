//go:build e2e

package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"
	"github.com/goccy/go-yaml"
)

// ACT-449: Save pressed by the keyboard with the caret still in a box saves
// what the box shows, whatever way the box is read.

// sfType types text over what the box of the page expression el holds, with
// real keys ("" clears it), and leaves the caret in it.
func (e *env) sfType(el, text string) {
	e.t.Helper()
	e.js(`(() => { const i = `+el+`; if (!i) throw new Error("no box"); i.scrollIntoView({ block: "center" }); i.focus(); if (i.select) i.select(); })()`, nil)
	if text == "" {
		text = "\b"
	}
	if err := chromedp.Run(e.ctx, chromedp.KeyEvent(text)); err != nil {
		e.t.Fatal(err)
	}
}

// sfSave presses the Save key and waits for what it does.
func (e *env) sfSave() {
	e.t.Helper()
	e.modKey("s")
	e.sfRest()
}

// sfRest waits until nothing more is asked of the server, what a box asks for
// a moment after it is left among it.
func (e *env) sfRest() {
	e.t.Helper()
	e.js(`new Promise((r) => setTimeout(r, 60))`, nil)
	e.quietPage()
}

func sfEl(sel string) string { return "document.querySelector(" + jsString(sel) + ")" }

// sfText is the text of the model's files, by path: the tables folder beside
// the fixture (a table's edit, its tags) among them, a table named from the
// folder that holds both.
func (e *env) sfText() map[string]string {
	files := moreFiles(e.td)
	for up := filepath.Dir(e.td); up != filepath.Dir(up); up = filepath.Dir(up) {
		if st, err := os.Stat(filepath.Join(up, "tables")); err != nil || !st.IsDir() {
			continue
		}
		rel, _ := filepath.Rel(e.td, filepath.Join(up, "tables"))
		for name, text := range moreFiles(filepath.Join(up, "tables")) {
			files[filepath.Join(rel, name)] = text
		}
		break
	}
	return files
}

// sfFiles are the model's files as what they hold: each value of a YAML file
// by its path, a number by its value; a CSV its text.
func (e *env) sfFiles() map[string]string {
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
		default:
			if r := reflect.ValueOf(v); r.CanInt() {
				v = float64(r.Int())
			} else if r.CanUint() {
				v = float64(r.Uint())
			}
			out[at] = fmt.Sprintf("%#v", v)
		}
	}
	for name, text := range e.sfText() {
		var v any
		if strings.Contains(filepath.ToSlash(name), "/store/") {
			continue
		}
		if strings.HasSuffix(name, ".yaml") && yaml.Unmarshal([]byte(text), &v) == nil {
			walk(name, v)
			continue
		}
		out[name] = text
	}
	return out
}

// sfDiff names what differs between two readings of the files ("" nothing).
func sfDiff(a, b map[string]string) string {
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

// The case first reported: a valuation's table cell.
func TestSaveKeyInACell(t *testing.T) {
	e := newReportingFixtureEnv(t, "ebs")
	box := sfEl(aria("Sigma: deal_7"))
	e.open("/valuation/ebs/liabilities/lapse_cost")
	e.wait(`!!` + box)
	for _, x := range []string{"0.31", "0.1"} {
		e.sfType(box, x)
		e.sfSave()
		var held string
		e.js(box+`.value`, &held)
		if got := e.sfFiles()["reporting/ebs/reporting/setup.yaml.settings.lapse_sigma.blocks.deal_7"]; got != x || held != x {
			t.Errorf("%s typed and saved: the file holds %s, the box %s", x, got, held)
		}
	}
	e.noErrors("a cell saved by the keyboard")
}

// sfWizard opens the layout wizard on a new format of the vendor's bonds.
func sfWizard(t *testing.T) *env {
	t.Helper()
	e := newEnv(t)
	e.open("/assets/formats/new?record=bond_holdings&sample=" + enc(filepath.Join(e.td, "assets", "vendor_like", "bonds_sp.csv")))
	return e
}

// sfFactor brings the wizard's step 4 on, the par's factor asked for.
func (e *env) sfFactor() string {
	e.t.Helper()
	box := sfEl(aria("par factor"))
	e.wait(`!!document.querySelector('#rail [data-section="wstep-4"]')`)
	e.clickSel(`#rail [data-section="wstep-4"]`)
	e.wait(`!!document.querySelector('[data-scale="par"]')`)
	e.js(`(async () => { `+wizJS+` while (q("#step-3 .tag.suggested")) await click("#step-3 .tag.suggested"); await choose('[data-scale="par"]', "other"); return true; })()`, nil)
	e.js(`new Promise((r) => setTimeout(r, 600))`, nil)
	e.quietPage()
	e.wait(`!!` + box)
	return box
}

// sfFormats is the text of the asset formats a wizard saved.
func (e *env) sfFormats() string {
	files, _ := filepath.Glob(filepath.Join(e.td, "formats", "assets", "*.yaml"))
	held := ""
	for _, f := range files {
		held += string(mustRead(e.t, f))
	}
	return held
}

// The other case first reported: the layout wizard's factor, whose Save
// leaves the page.
func TestSaveKeyInTheWizardsFactor(t *testing.T) {
	e := sfWizard(t)
	box := e.sfFactor()
	e.sfType(box, "1000")
	if err := chromedp.Run(e.ctx, chromedp.KeyEvent("\t")); err != nil {
		t.Fatal(err)
	}
	e.js(`new Promise((r) => setTimeout(r, 600))`, nil) // (the preview, asked for a moment later)
	e.quietPage()
	e.sfType(box, "500")
	e.sfSave()
	e.wait(`!location.hash.startsWith("#/assets/formats/new")`)
	if held := e.sfFormats(); !strings.Contains(held, "scale: 500") {
		t.Errorf("500 typed and saved: the format holds\n%s", held)
	}
	e.noErrors("the wizard's factor")
}

// Step 1's boxes ask the server to read the sample again, and Save waits for
// its answer: the rows to skip, the breaks and a column's name, on a
// fixed-width file.
func TestSaveKeyInTheWizardsFirstStep(t *testing.T) {
	for _, c := range []struct{ name, box, typed, want string }{
		{"rows to skip", "#w-skip", "1", "skip_rows: 1"},
		{"column breaks", "#w-breaks", "10,15,25,35,45,52,62,63,65", "characters 64-65, characters 66-67"},
		{"column name", aria("Name of column 9"), "Desk", "(Desk)"},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			path := filepath.Join(e.td, "assets", "fixed.txt")
			writeTo(t, path, "BOND000000fixed0000500000000050000000004950000.040002029-12-312DESK\n"+
				"BOND000001fixed0001000000000099000000009850000.050002031-06-302DESK\nBOND000002fixed0000500000000050000000004950000.040002029-12-312DESK\n")
			e.open("/assets/formats/new?record=bond_holdings&sample=" + enc(path))
			e.wait(`!!document.getElementById("w-delim")`)
			e.js(`(async () => { `+wizJS+`
				if (!q("#w-breaks")) await choose("#w-delim", "fixed");
				await until(() => q("#w-breaks"), "the breaks");
				await type("#w-breaks", "10,15,25,35,45,52,62,63");
				await until(() => q('[aria-label="Name of column 9"]'), "nine columns");
				await click("[data-next='1']");
				await click("[data-next='2']");
				await click("#w-optional");
				for (const [index, field] of ["asset_id", "coupon_type", "par", "book_value", "market_value", "coupon_rate", "maturity_date", "frequency"].entries()) await choose('[data-from="' + field + '"]', "col:" + index);
				await click("[data-next='3']");
				await click("[data-next='4']");
				await click("[data-next='5']");
				await settled();
				await type("#w-name", "Fixed");
				return true; })()`, nil)
			e.js(`new Promise((r) => setTimeout(r, 600))`, nil)
			e.quietPage()
			e.clickSel(`#rail [data-section="wstep-1"]`)
			e.wait(`document.querySelector(` + jsString(c.box) + `)?.offsetParent != null`)
			e.sfType(sfEl(c.box), c.typed)
			e.sfSave()
			e.wait(`!location.hash.startsWith("#/assets/formats/new")`)
			if held := string(mustRead(t, filepath.Join(e.td, "formats", "assets", "fixed.yaml"))); !strings.Contains(held, c.want) {
				t.Errorf("%q typed and saved: the format does not hold %q\n%s", c.typed, c.want, held)
			}
			e.noErrors(c.name)
		})
	}
}

// sfCount counts the posts to path in window.__posts, and holds each until
// window.__let() when hold is set.
func (e *env) sfCount(path string, hold bool) {
	e.t.Helper()
	e.js(`(() => { const f = window.fetch; window.__posts = 0; window.__held = []; window.__let = () => { window.__held.splice(0).forEach((go) => go()); };
		window.fetch = (...a) => { if (!(a[1]?.method === "POST" && String(a[0]).split("?")[0] === `+jsString(path)+`)) return f(...a); window.__posts++; return `+fmt.Sprint(hold)+` ? new Promise((r) => window.__held.push(() => r(f(...a)))) : f(...a); }; return true; })()`, nil)
}

func (e *env) sfPosts() (n int) {
	e.t.Helper()
	e.js(`window.__posts`, &n)
	return n
}

const sfJurisdiction = `#main input[data-jurisdiction-of="a"]`

func sfEntities(t *testing.T) *env {
	t.Helper()
	e := newReportingFixtureEnv(t, "us_stat_two_entities")
	e.open("/structure/entities")
	e.wait(`!!` + sfEl(sfJurisdiction))
	return e
}

// Structure's cells ask the server for the change: one request, and the one
// press of the key saves its answer, however late it comes. The key pressed
// twice sends that one request, and one save, only while the box typed in is
// the page's only change: with another, each press asks for a save, the second
// with nothing left to write.
func TestSaveKeyWaitsForTheServer(t *testing.T) {
	held := func(e *env) string {
		return e.sfFiles()["reporting/us_stat_two_entities/entities.yaml.entities[0].jurisdiction"]
	}
	t.Run("answered at once", func(t *testing.T) {
		e := sfEntities(t)
		e.sfCount("/api/structure/entities", false)
		e.sfType(sfEl(sfJurisdiction), "Barbados")
		e.sfSave()
		e.sfRest()
		if n, got := e.sfPosts(), held(e); n != 1 || got != `"Barbados"` {
			t.Errorf("%d requests, the file holds %q", n, got)
		}
		e.noErrors("Entities")
	})
	t.Run("answered late, the key pressed twice", func(t *testing.T) {
		e := sfEntities(t)
		e.sfCount("/api/structure/entities", true)
		e.sfType(sfEl(sfJurisdiction), "Barbados")
		e.modKey("s")
		e.wait(`window.__held.length === 1`)
		e.modKey("s")
		e.js(`(async () => { await new Promise((r) => setTimeout(r, 200)); window.__let(); return true; })()`, nil)
		e.sfRest()
		e.sfRest()
		if n, got := e.sfPosts(), held(e); n != 1 || got != `"Barbados"` {
			t.Errorf("%d requests, the file holds %q", n, got)
		}
		e.noErrors("Entities")
	})
	t.Run("reverted meanwhile", func(t *testing.T) {
		e := sfEntities(t)
		was := e.sfFiles()
		e.sfCount("/api/structure/entities", true)
		e.sfType(sfEl(sfJurisdiction), "Barbados")
		e.modKey("s")
		e.wait(`window.__held.length === 1`)
		e.js(`(() => { document.getElementById("entities-revert").click(); window.__let(); return true; })()`, nil)
		e.sfRest()
		e.sfRest()
		if d := sfDiff(was, e.sfFiles()); d != "" {
			t.Errorf("reverted while Save waited, it wrote\n%s", d)
		}
		e.noErrors("Entities")
	})
	t.Run("a name in use", func(t *testing.T) {
		e := newReportingFixtureEnv(t, "us_stat_two_entities")
		e.open("/structure/entities")
		var names []string
		e.wait(`document.querySelectorAll("#main [data-entity-name]").length > 1`)
		e.js(`[...document.querySelectorAll("#main [data-entity-name]")].map((x) => x.value)`, &names)
		was := e.sfFiles()
		e.sfType(sfEl(`#main [data-entity-name="`+names[0]+`"]`), names[1])
		e.sfSave()
		var said, route string
		e.js(`[...document.querySelectorAll(".toast, .banner")].map((x) => x.textContent).join(" ")`, &said)
		e.js(`location.hash`, &route)
		if d := sfDiff(was, e.sfFiles()); d != "" || said == "" || route != "#/structure/entities" {
			t.Errorf("a name in use: at %s, said %q, wrote\n%s", route, said, d)
		}
		e.noErrors("a name in use")
	})
}

// A strategy's names, read on change.
func TestSaveKeyInAStrategysName(t *testing.T) {
	e, model := newStarterEnv(t, "alm")
	e.open("/strategy/starter_fixed")
	box := sfEl(aria("Name of bond 1"))
	e.wait(`!!` + box)
	e.sfType(box, "zed")
	e.sfSave()
	if got := string(mustRead(t, filepath.Join(model, "strategies", "starter_fixed.yaml"))); !strings.Contains(got, "zed") {
		t.Errorf("zed typed and saved: the strategy holds\n%s", got)
	}
	e.noErrors("a bond's name")
}

// A portfolio's tags have no Save: read as they are left, they are written at
// once, by the key too.
func TestSaveKeyInAPortfoliosTags(t *testing.T) {
	e, _ := newStarterEnv(t, "assets_coverage")
	e.open("/assets/portfolios")
	var route string
	e.wait(`!!document.querySelector("#main a[href^='#/portfolio/']")`)
	e.js(`document.querySelector("#main a[href^='#/portfolio/']").getAttribute("href").slice(1)`, &route)
	e.open(route)
	e.wait(`!!document.getElementById("portfolio-tags")`)
	e.sfType(sfEl("#portfolio-tags"), "treaty_z")
	e.sfSave()
	found := false
	for _, text := range moreFiles(e.td) {
		found = found || strings.Contains(text, "treaty_z")
	}
	if !found {
		t.Error("treaty_z typed and saved: no file holds it")
	}
	e.noErrors("a portfolio's tags")
}

// Text that is not a number is refused, said, and saves nothing.
func TestSaveKeyOnTextThatIsNotANumber(t *testing.T) {
	for _, how := range []string{"in the box", "the box left, Save clicked"} {
		t.Run(how, func(t *testing.T) {
			e := sfWizard(t)
			box := e.sfFactor()
			was := e.sfFormats()
			e.sfType(box, "1e")
			if how != "in the box" {
				if err := chromedp.Run(e.ctx, chromedp.KeyEvent("\t")); err != nil {
					t.Fatal(err)
				}
				e.js(`(() => { document.getElementById("w-save") ? document.getElementById("w-save").click() : document.getElementById("btnSave").click(); return true; })()`, nil)
				e.sfRest()
			} else {
				e.sfSave()
			}
			var there, bad bool
			e.js(`location.hash.startsWith("#/assets/formats/new")`, &there)
			e.js(`!!`+box+` && `+box+`.value === "1e"`, &bad)
			var marked bool
			e.js(box+`?.classList.contains("invalid") && `+box+`.getAttribute("aria-invalid") === "true"`, &marked)
			if said := e.banners(); !there || !bad || !marked || !strings.Contains(said, "“1e” in par factor (How each value is written) is not a number") || e.sfFormats() != was {
				t.Errorf("on the page %v, the text kept %v, the box marked %v, said %q", there, bad, marked, said)
			}
			// Corrected, it saves.
			e.sfType(box, "500")
			e.sfSave()
			e.wait(`!location.hash.startsWith("#/assets/formats/new")`)
			if held := e.sfFormats(); !strings.Contains(held, "scale: 500") {
				t.Errorf("corrected to 500: the format holds\n%s", held)
			}
			e.noErrors("the factor corrected")
		})
	}
}

// Such text in the rows to skip is not read as a blank; the box cleared after it
// is.
func TestNumberBoxClearedAfterText(t *testing.T) {
	e := sfWizard(t)
	box := sfEl("#w-skip")
	e.wait(`!!` + box)
	var skip string
	for _, x := range []struct{ typed, want string }{{"1", "1"}, {"1e", "1"}, {"", "0"}} {
		e.sfCount("/api/layouts/sniff", false)
		e.sfType(box, x.typed)
		if err := chromedp.Run(e.ctx, chromedp.KeyEvent("\t")); err != nil {
			t.Fatal(err)
		}
		e.sfRest()
		if x.typed == "1e" {
			if e.js(box+`.value`, &skip); skip != "1e" || e.sfPosts() != 0 {
				t.Errorf("1e typed and left: the box holds %q, the sample read %d times", skip, e.sfPosts())
			}
			continue
		}
		if e.js(box+`.value`, &skip); skip != x.want {
			t.Errorf("%q typed and left: the box holds %q, want %s", x.typed, skip, x.want)
		}
	}
	e.noErrors("the rows to skip")
}

// (A guard: Ctrl-S that left no box kept the caret too.) The caret goes back
// while the key's save is on its way: to a box read as it
// is typed in, and to a grid's cell, which leaving draws again.
func TestSaveKeyKeepsTheCaret(t *testing.T) {
	e := newEnv(t)
	for _, c := range []struct{ route, box, typed string }{
		{"/product/ul/crediting", aria("Guaranteed minimum rate"), "0.015"},
		{"/product/term/lapse/table:lapse.rates_by_policy_year", `[data-table-page-of] input.cell[aria-label="Policy year 1"]`, "0.11"},
	} {
		e.open(c.route)
		e.reload()
		e.wait(`!!` + sfEl(c.box))
		e.js(`(() => { const f = window.fetch; window.__held = []; window.fetch = (...a) => a[1]?.method === "POST" && /doc|table/.test(String(a[0])) ? new Promise((r) => window.__held.push(() => r(f(...a)))) : f(...a); return true; })()`, nil)
		e.sfType(sfEl(c.box), c.typed)
		e.modKey("s")
		e.wait(`window.__held.length > 0`)
		var there bool
		if e.js(`document.activeElement === `+sfEl(c.box)+` && document.activeElement.selectionStart === `+itoa(len(c.typed)), &there); !there {
			t.Errorf("%s: the caret is not after what was typed", c.route)
		}
		e.js(`(() => { const go = () => window.__held.splice(0).forEach((x) => x()); window.__go = setInterval(go, 20); return true; })()`, nil)
		e.wait(`document.getElementById("unsaved").classList.contains("hidden")`)
	}
	e.noErrors("the caret")
}

// sfBox is a box on the page: its kind (how it is drawn and what it is for),
// label and value, and its place among the page's boxes.
type sfBox struct {
	Kind, Label, Value, Type string
	N                        int
}

// sfBoxes are the page's boxes typed in, left on window.__sf. A kind is what
// the page says of the box: its classes and data attributes, and the control
// around it.
const sfBoxes = `(() => {
	const main = document.getElementById("main");
	const all = [...main.querySelectorAll("input, textarea")].filter((x) => x.getClientRects().length && !x.disabled && !["search", "radio", "hidden", "file", "checkbox", "date"].includes(x.type) && (!x.readOnly || x.dataset.default !== undefined));
	window.__sf = all;
	const kind = (x) => {
		const at = x.tagName === "TEXTAREA" ? "textarea" : x.matches(".ctext") ? "table cell" : x.closest(".ktablepage, [data-table-page-of]") ? "table page" : x.closest(".ksheet") ? "grid" : x.matches(".rto") ? "range end" : x.matches(".rv") ? "range value"
			: x.closest("table.rules, .varyby") ? "rule" : x.dataset.operand !== undefined ? "operand" : x.dataset.default !== undefined ? "source field on Default" : x.closest(".num") ? "source field" : "box";
		// (An attribute's name, not its value: a box per row is one kind.)
		const own = at !== "box" ? "" : x.id ? "#" + x.id : (x.getAttribute("aria-label") || x.placeholder || "").replace(/\d+/g, "n") + (x.classList.length ? "." + x.classList[0] : "");
		const reads = [x.type === "number" ? "number" : x.inputMode, x.closest(".num.table") ? "of a table" : "", ...Object.keys(x.dataset).sort()].filter(Boolean).join(" ");
		return at + (own ? " " + own : "") + (reads ? " (" + reads + ")" : "");
	};
	return all.map((x, i) => ({ Kind: kind(x), Label: x.getAttribute("aria-label") || x.id || "", Value: x.value, Type: x.type, N: i }));
})()`

var sfDate = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// sfOthers are other values of the same sort, tried until one is taken.
func sfOthers(v string) []string {
	if sfDate.MatchString(v) {
		return []string{"2027-02-28"}
	}
	if v == "" {
		return []string{"7", "0.02", "zed"}
	}
	if n, err := strconv.Atoi(v); err == nil {
		return []string{strconv.Itoa(n + 1), "0.02"}
	}
	if x, err := strconv.ParseFloat(v, 64); err == nil {
		return []string{strconv.FormatFloat(x*1.1, 'g', 6, 64)}
	}
	return []string{v + "x", "BB"}
}

// sfPage types in a box of each kind on the page and saves it twice: the box
// left first, and the caret still in it. The files are the same both times.
// not are the boxes whose value, left, saves nothing (a filter, a value the
// page refuses), and why.
func (e *env) sfPage(route string, saved map[string]int, not map[string]string) {
	e.t.Helper()
	before, was := e.sfText(), e.sfFiles()
	var boxes, now []sfBox
	e.js(sfBoxes, &boxes)
	done := map[string]bool{}
	for _, b := range boxes {
		if done[b.Kind] {
			continue
		}
		done[b.Kind] = true
		el := fmt.Sprintf(`window.__sf[%d]`, b.N)
		try := func(other string, leave bool) (map[string]string, string, bool) {
			// (A page may fill its boxes a moment after it is drawn.)
			same := func() bool {
				e.js(sfBoxes, &now)
				return len(now) == len(boxes) && now[b.N].Kind == b.Kind && now[b.N].Value == b.Value
			}
			for i := 0; i < 20 && !same(); i++ {
				e.js(`new Promise((r) => setTimeout(r, 100))`, nil)
			}
			if !same() {
				e.t.Errorf("%s: %s %q is not as it was: %q, and now %v", route, b.Kind, b.Label, b.Value, now[min(b.N, len(now)):min(b.N+1, len(now))])
				return nil, "", false
			}
			e.sfType(el, other)
			if leave {
				e.js(`(() => { document.activeElement.blur(); return true; })()`, nil)
				e.sfRest()
				e.sfRest()
			}
			e.sfSave()
			var said string
			// (Structure asks before it writes other files too.)
			e.js(`(async () => { const d = document.querySelector("dialog[open]"); if (!d) return ""; const said = d.textContent, b = [...d.querySelectorAll("button")].find((x) => x.textContent === "Save"); if (b) b.click(); else [...d.querySelectorAll("button")].find((x) => x.textContent === "Cancel")?.click(); await new Promise((r) => setTimeout(r, 100)); return said; })()`, &said)
			e.sfRest()
			said += e.banners()
			files := e.sfFiles()
			// (What the page then shows, too, box by box, none with the caret in
			// it: a table's name is its whole path while it is typed in.)
			e.js(`(() => { document.activeElement.blur(); return true; })()`, nil)
			e.sfRest()
			e.js(sfBoxes, &now)
			for _, x := range now {
				files[fmt.Sprintf("the page's box %d, %s", x.N, x.Label)] = x.Value
			}
			for name, text := range e.sfText() {
				old, ok := before[name]
				var err error
				if !ok {
					err = os.Remove(filepath.Join(e.td, name))
				} else if old != text {
					err = os.WriteFile(filepath.Join(e.td, name), []byte(old), 0o644)
				}
				if err != nil {
					e.t.Fatal(err)
				}
			}
			e.act350Drop()
			e.open(route)
			e.reload()
			e.sfRest()
			return files, said, true
		}
		var other, said string
		var left map[string]string
		for _, other = range sfOthers(b.Value) {
			ok := false
			if left, said, ok = try(other, true); !ok {
				return
			}
			if sfDiff(was, left) != "" {
				break
			}
		}
		inBox, saidIn, ok := try(other, false)
		if !ok {
			return
		}
		if sfDiff(was, left) == "" {
			not[route+": "+b.Kind+" "+b.Label] = said
			if sfDiff(was, inBox) == "" {
				continue
			}
		}
		saved[b.Kind]++
		if d := sfDiff(left, inBox); d != "" {
			what := "saved otherwise"
			if sfDiff(was, inBox) == "" {
				what = "NOT SAVED"
			}
			e.t.Errorf("%s | %s | %q: %q typed | %s\n%s\n%s", route, b.Kind, b.Label, other, what, saidIn, d)
		}
	}
	e.errors = nil // (a refusal's own)
}

// The check of every page (the walk, sweep tag) on a few with the kinds of box
// it found at fault: a table's cell, a name and a group the server is asked
// about, an in-force field on Default, a table's name and the end of a range.
func TestSaveKeyOnAFewPages(t *testing.T) {
	for _, m := range []struct {
		name   string
		env    func(t *testing.T) *env
		routes []string
		boxes  int
	}{
		{"structure", func(t *testing.T) *env { return groupModelEnv(t, true) }, []string{"/structure/entities"}, 5},
		{"products", newEnv, []string{"/product/ul/balances", "/product/term/mortality", "/product/preneed/features/limited_death_benefit"}, 5},
	} {
		t.Run(m.name, func(t *testing.T) {
			e := m.env(t)
			saved := map[string]int{}
			for _, route := range m.routes {
				e.open(route)
				e.sfRest()
				e.sfPage(route, saved, map[string]string{})
			}
			n := 0
			for _, x := range saved {
				n += x
			}
			if n < m.boxes {
				t.Errorf("%d boxes saved, want at least %d: %v", n, m.boxes, saved)
			}
		})
	}
}

// Another page asked for with the caret still in the box: the edit is asked
// about, as it is once the box is left, whether the box is read at once or the
// server is asked. Discard writes nothing, Save the value.
func TestLeaveWithTheCaretInTheBox(t *testing.T) {
	for _, c := range []struct{ name, fixture, route, box, typed string }{
		{"a cell", "ebs", "/valuation/ebs/liabilities/lapse_cost", aria("Sigma: deal_7"), "0.31"},
		{"the server asked", "us_stat_two_entities", "/structure/entities", sfJurisdiction, "Barbados"},
	} {
		for _, how := range []string{"history.back()", `location.hash = "#/liabilities/products"`, `import("./shell.js").then(({ shell }) => { shell.mayLeave().then((go) => { if (go) location.hash = "#/home"; }); })`} {
			t.Run(c.name+", "+strings.Fields(how)[0], func(t *testing.T) {
				e := newReportingFixtureEnv(t, c.fixture)
				e.open("/home")
				for _, answer := range []string{"Discard", "Save"} {
					e.js(`(location.hash = "#`+c.route+`", true)`, nil)
					e.wait(`!!` + sfEl(c.box))
					e.sfRest()
					was := e.sfFiles()
					e.sfType(sfEl(c.box), c.typed)
					e.js(`(`+how+`, true)`, nil)
					e.wait(`!!document.querySelector("dialog[open]")`)
					if text := e.dialogText(); !strings.Contains(text, "Save changes to") {
						t.Fatalf("asked %q", text)
					}
					e.click("dialog .dfoot", answer)
					e.wait(`location.hash.split("?")[0] !== "#` + c.route + `" && !document.querySelector("dialog[open]")`)
					e.sfRest()
					// (A late answer marked the page gone to.)
					var marked bool
					if e.js(`!document.getElementById("unsaved").classList.contains("hidden")`, &marked); marked {
						t.Errorf("%s: the page gone to is marked unsaved", answer)
					}
					if d := sfDiff(was, e.sfFiles()); (d != "") != (answer == "Save") || answer == "Save" && !strings.Contains(d, c.typed) {
						t.Errorf("%s: the files\n%s", answer, d)
					}
				}
				e.noErrors(c.name)
			})
		}
		t.Run(c.name+", the tab closed", func(t *testing.T) {
			e := newReportingFixtureEnv(t, c.fixture)
			e.open(c.route)
			e.wait(`!!` + sfEl(c.box))
			const asks = `(() => { const ev = new Event("beforeunload", { cancelable: true }); window.dispatchEvent(ev); return ev.defaultPrevented; })()`
			var before, after bool
			e.js(asks, &before)
			e.sfType(sfEl(c.box), c.typed)
			if e.js(asks, &after); before || !after {
				t.Errorf("closing asks %v before the edit and %v with it in the box", before, after)
			}
		})
	}
}

// Text on the way to a number is not marked while it is typed, nor the page.
func TestNumberNotMarkedAsItIsTyped(t *testing.T) {
	e := sfWizard(t)
	box := e.sfFactor()
	e.act350Drop()
	for _, x := range []string{"-", "1e", "."} {
		e.sfType(box, x)
		e.sfRest()
		var marked, unsaved bool
		e.js(box+`.classList.contains("invalid")`, &marked)
		e.js(`!document.getElementById("unsaved").classList.contains("hidden")`, &unsaved)
		if marked || unsaved {
			t.Errorf("%q being typed: the box marked %v, the page unsaved %v", x, marked, unsaved)
		}
	}
	e.noErrors("a number being typed")
}

// The keep-rows dialog, outside the page and with a Save of its own, marks the
// box and says why that Save waits.
func TestKeepRowsSaysWhatIsNotANumber(t *testing.T) {
	e := newEnvWith(t, e2eProjection+keepLine)
	e.open("/product/spda_a/policies/filter")
	e.wait(`!!document.querySelector("#rows-used [data-keep-every]")`)
	e.clickSel("#keep-rows")
	e.keepDialog()
	e.keepPick(`data-keep-field="0"`, "issue_age")
	e.keepPick(`data-keep-test="0"`, "between")
	e.wait(`!!document.querySelector('dialog.keeprows [data-keep-low="0"]')`)
	low := `document.querySelector('dialog.keeprows [data-keep-low="0"]')`
	said := func() (s string) {
		e.js(`document.querySelector("dialog.keeprows [data-keep-unread]:not(.hidden)")?.textContent || ""`, &s)
		return s
	}
	files := moreFiles(e.td)
	for _, c := range []struct{ typed, want string }{{"1e", "The text in Low is not a number."}, {"40", ""}} {
		e.sfType(low, c.typed)
		if s := said(); c.typed == "1e" && s != "" {
			t.Errorf("said as it is typed: %q", s)
		}
		if err := chromedp.Run(e.ctx, chromedp.KeyEvent("\t")); err != nil {
			t.Fatal(err)
		}
		if s := said(); s != c.want {
			t.Errorf("%q typed and left: said %q, want %q", c.typed, s, c.want)
		}
		var marked, kept, waits bool
		e.js(low+`.classList.contains("invalid")`, &marked)
		e.js(low+`.validity.badInput`, &kept)
		if marked != (c.want != "") || kept != marked {
			t.Errorf("%q typed and left: the box marked %v, its text kept %v", c.typed, marked, kept)
		}
		if marked {
			if e.js(`(() => { const b = document.querySelector("dialog.keeprows [data-keep-save]"); b.click(); return b.disabled; })()`, &waits); !waits || moreChanged(files, moreFiles(e.td)) != "" {
				t.Errorf("Save waits %v, and wrote %s", waits, moreChanged(files, moreFiles(e.td)))
			}
		}
	}
	e.noErrors("the rule editor")
}

// A page writing its own address while a box is typed in, as its drawers and
// tabs do, reads nothing half typed; an address changed on the same page keeps
// the box, the caret and what is typed next.
func TestAddressUnderAHalfTypedBox(t *testing.T) {
	for _, how := range []string{`history.replaceState(null, "", location.hash + "?s=x")`, `location.hash = location.hash + "?s=x"`} {
		t.Run(strings.Fields(how)[0], func(t *testing.T) {
			e := newReportingFixtureEnv(t, "ebs")
			box := sfEl(aria("Sigma: deal_7"))
			e.open("/valuation/ebs/liabilities/lapse_cost")
			e.wait(`!!` + box)
			e.sfType(box, "0.3")
			e.js(`(`+how+`, true)`, nil)
			e.sfRest()
			var unsaved bool
			e.js(`!document.getElementById("unsaved").classList.contains("hidden")`, &unsaved)
			if strings.HasPrefix(how, "history") && unsaved {
				t.Error("0.3, half typed, was read")
			}
			if err := chromedp.Run(e.ctx, chromedp.KeyEvent("1")); err != nil {
				t.Fatal(err)
			}
			e.sfSave()
			if got := e.sfFiles()["reporting/ebs/reporting/setup.yaml.settings.lapse_sigma.blocks.deal_7"]; got != "0.31" {
				t.Errorf("0.31 typed across the change of address: the file holds %s", got)
			}
			e.noErrors("a change of address")
		})
	}
}
