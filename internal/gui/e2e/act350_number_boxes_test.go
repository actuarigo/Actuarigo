//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"
)

// ACT-350: text that is not a number stays in every number box with its
// error, Save is refused, and no save writes the number the text began
// with: not from the box's own section, not from another one. Typed with
// real keys; the saved files are read from disk.

// act350Type types text key by key over what the box at sel holds, and
// leaves it with Tab.
func (e *env) act350Type(sel, text string) {
	e.t.Helper()
	if text == "" {
		text = "\b"
	}
	e.act350Keys(sel, text, "\t")
}

// act350Refused checks the box still holds text, that the page says it is
// not a number, and that Save is refused with every file as it was.
func (e *env) act350Refused(sel, text string, files map[string]string) {
	e.t.Helper()
	at := func(when string) {
		e.t.Helper()
		var got struct {
			Value string
			Said  bool
		}
		e.js(`(() => { const i = document.querySelector(`+jsString(sel)+`); const says = (x) => x.getClientRects().length > 0 && /^(Must be a (whole )?number|Not a number)/.test(x.matches("input") ? x.title : x.textContent.trim());
			return { value: i ? i.value : "(no box)", said: [...document.querySelectorAll("#main .errtext, #main input.invalid[title], #main [data-sens-result]")].some(says) }; })()`, &got)
		if got.Value != text || !got.Said {
			e.t.Errorf("%q, %s: the box holds %q, an error shown: %v", text, when, got.Value, got.Said)
		}
	}
	at("box left")
	var saved bool
	e.js(saveClick, &saved)
	if saved {
		e.t.Errorf("%q: Save was taken", text)
	}
	at("after Save")
	if d := moreChanged(files, moreFiles(e.td)); d != "" {
		e.t.Fatalf("%q: the refused Save wrote: %s", text, d)
	}
}

// act350Away goes to another section with the text in the box and saves
// there: Save is refused, every file stays as it was, and the page says why
// and goes back to the box, which holds the text; or, where the box is no
// longer drawn (a pick undone with its number), says the text was dropped.
func (e *env) act350Away(other, sel, text string, files map[string]string) {
	e.t.Helper()
	if other == "" { // a page of one section
		return
	}
	var from string
	e.js(`location.hash.slice(1).split("?")[0]`, &from)
	e.act350To(other)
	e.act350Back(from, sel, text, files)
}

func (e *env) act350Back(from, sel, text string, files map[string]string) {
	e.t.Helper()
	var saved bool
	e.js(saveClick, &saved)
	if saved {
		e.t.Errorf("%q in a box of another section: Save was taken", text)
	}
	e.wait(`location.hash.slice(1).split("?")[0] === ` + jsString(from))
	e.wait(`(document.querySelector(` + jsString(sel) + `)?.value ?? "") === ` + jsString(text) + ` || /was dropped/.test(document.getElementById("banners").textContent)`)
	e.quietPage()
	if b := e.banners(); !strings.Contains(b, "“"+text+"”") || !strings.Contains(b, "is not a number") {
		e.t.Errorf("%q, refused from another section, the page says %q", text, b)
	}
	if d := moreChanged(files, moreFiles(e.td)); d != "" {
		e.t.Errorf("%q, saved from another section, wrote: %s", text, d)
	}
}

// act350Drop lets go of the text kept, as Discard does, and leaves the page
// as it is.
func (e *env) act350Drop() {
	e.t.Helper()
	e.js(`import("./shell.js").then(({ shell }) => { shell.setDirty(false); return true; })`, nil)
}

// act350To goes to another section of the page open now.
func (e *env) act350To(other string) {
	e.t.Helper()
	e.js(`location.hash = "#`+other+`"`, nil)
	e.wait(`location.hash.split("?")[0] === "#` + other + `" && !!document.getElementById("page-title")`)
	e.quietPage()
}

// act350Texts is the text of each file changed or new.
func act350Texts(before, after map[string]string) string {
	var b strings.Builder
	for name, text := range after {
		if before[name] != text {
			b.WriteString(name + ":\n" + text + "\n")
		}
	}
	return b.String()
}

func aria(label string) string { return `#main input[aria-label="` + label + `"]` }

type act350Box struct {
	name, route, other, box string
	texts                   []string // every one of act344Texts unless given
	never                   string   // for a page whose Save writes its run file whole: what no file then holds (else every file stays as it was)
	good, want              string   // a number that saves ("": none does, on this file), and what the saved files then hold
}

func (e *env) act350Boxes(boxes []act350Box) {
	t := e.t
	for _, c := range boxes {
		ok := t.Run(c.name, func(t *testing.T) {
			outer := e.t
			e.t = t
			defer func() { e.t = outer }()
			e.open(c.route)
			e.wait(`!!document.querySelector(` + jsString(c.box) + `)`)
			files := moreFiles(e.td)
			texts := c.texts
			if texts == nil {
				texts = []string{"12x", "5%"}
			}
			for _, text := range texts {
				e.act350Type(c.box, text)
				e.act350Refused(c.box, text, files)
			}
			e.act350Type(c.box, texts[0])
			if c.never == "" {
				e.act350Away(c.other, c.box, texts[0], files)
			} else {
				e.act350Away(c.other, c.box, texts[0], moreFiles(e.td))
				if d := act350Texts(files, moreFiles(e.td)); strings.Contains(d, c.never) {
					t.Errorf("%q, saved from another section, wrote %q:\n%s", texts[0], c.never, d)
				}
			}
			if got := e.appFixValue(c.box); got != texts[0] {
				t.Errorf("back on the section, the box holds %q, want %q", got, texts[0])
			}
			if c.good == "" {
				e.act350Drop()
				e.reload()
				return
			}
			e.act350Type(c.box, texts[0])
			e.act350Type(c.box, c.good)
			e.appFixSave()
			if d := act350Texts(files, moreFiles(e.td)); !strings.Contains(d, c.want) {
				t.Errorf("%s typed after %q: the saved files have no %q:\n%s", c.good, texts[0], c.want, d)
			}
		})
		if !ok && e.ctx.Err() != nil {
			t.Fatal("the browser is gone")
		}
	}
}

// The product pages: one box of each component that draws a number.
func TestNumberBoxesKeepMistypedText(t *testing.T) {
	e := newEnv(t)
	e.act350Boxes([]act350Box{
		{"crediting stub rate, FDA", "/product/fda/crediting", "/product/fda/modeling", aria("Current credited rate"), act344Texts, "", "0.045", "0.045"},
		{"crediting stub rate, UL", "/product/ul/crediting", "/product/ul/modeling", aria("Where the file is blank"), nil, "", "0.045", "0.045"},
		{"block number", "/product/ul/crediting", "/product/ul/modeling", aria("Guaranteed minimum rate"), nil, "", "0.015", "0.015"},
		{"table on Default", "/product/fda/valuation", "/product/fda/modeling", aria("Annuitization purchase mortality"), act344Texts, "", "0.012", "0.012"},
		{"rate box", "/product/iswl/crediting", "/product/iswl/modeling", aria("Current (stub) rate"), nil, "", "0.045", "0.045"},
		{"year box", "/product/endowment/features", "/product/endowment/modeling", aria("Paid at the end of policy year"), []string{"3x", "3.5"}, "", "4", "policy_year: 4"},
		{"values by range", "/product/preneed/features/limited_death_benefit", "/product/preneed/modeling", `#main input.rv`, []string{"0.2x", "0.2%"}, "", "0.35", "0.35"},
	})
}

// The starter model's pages: an asset class, a strategy, the projection's
// statements, a table of points, and the valuation's rows.
func TestNumberBoxesKeepMistypedTextStarter(t *testing.T) {
	e, _ := starterEnv(t, nil)
	e.act350Boxes([]act350Box{
		{"valuation table row on Default", "/valuation/bermuda_ebs/assets/costs", "/valuation/bermuda_ebs/methodology", aria("Expected loss"), act344Texts, "", "", ""},
		{"valuation number", "/valuation/bermuda_ebs/capital", "/valuation/bermuda_ebs/methodology", aria("Cost of capital rate"), nil, "", "0.065", "0.065"},
		{"strategy rate", "/strategy/a_rated_bonds", "", aria("Minimum cash share"), nil, "", "0.035", "0.035"},
		{"statements number", "/projection/all_blocks/statements", "/projection/all_blocks/dates", aria("Tax reserve"), nil, "", "0.935", "0.935"},
		{"table of points", "/product/us_term/features/post_level_term", "/product/us_term/modeling", aria("jump ratio"), nil, "", "1.25", "1.25"},
	})
}

// A table row of the valuation page: a number typed on Default and rubbed
// out again leaves the row blank, not on the last digit.
func TestValuationTableRowClearedIsBlank(t *testing.T) {
	e, _ := starterEnv(t, nil)
	const box = `#main input[aria-label="Expected loss"]`
	e.open("/valuation/bermuda_ebs/assets/costs")
	e.wait(`!!document.querySelector(` + jsString(box) + `)`)
	files := moreFiles(e.td)
	e.act350Keys(box, "5", "\b", "\t")
	if got := e.appFixValue(box); got != "" {
		t.Errorf("cleared, the box holds %q", got)
	}
	e.appFixSave()
	if d := moreChanged(files, moreFiles(e.td)); strings.Contains(d, "expected_loss_table: 5") {
		t.Errorf("the saved files hold the number cleared: %s", d)
	}
}

// act350Keys presses keys in the box at sel, one after another.
func (e *env) act350Keys(sel string, keys ...string) {
	e.t.Helper()
	e.wait(`!!document.querySelector(` + jsString(sel) + `)`)
	e.js(`(() => { const i = document.querySelector(`+jsString(sel)+`); i.scrollIntoView({ block: "center" }); i.focus(); i.select(); })()`, nil)
	for _, k := range keys {
		if err := chromedp.Run(e.ctx, chromedp.KeyEvent(k)); err != nil {
			e.t.Fatal(err)
		}
	}
	// The redraw a box asks for as it is left comes after the key.
	e.js(`new Promise((r) => setTimeout(r, 60))`, nil)
}

// The valuation's own table on Default (the Moody's series), whose key
// takes what the row gives: saved from another section, never the 5 of
// "5%".
func TestMistypedNumberOnValuationTable(t *testing.T) {
	e, _ := starterEnv(t, nil)
	const field = `#main .num[data-field="Moody's monthly average yields"]`
	e.open("/valuation/us_stat/liabilities")
	e.wait(`!!document.querySelector(` + jsString(field) + `)`)
	files := moreFiles(e.td)
	e.sensPick(field, "default")
	e.act350Type(field+" input", "5%")
	e.act350Refused(field+" input", "5%", files)
	e.act350Away("/valuation/us_stat/methodology", field+" input", "5%", moreFiles(e.td))
	if d := moreChanged(files, moreFiles(e.td)); strings.Contains(d, ": 5\n") {
		t.Errorf("saved from another section, the files hold 5: %s", d)
	}
}

// A treaty's one rate per 1,000 and the loan rate said nothing of text
// that is not a number, and saved the number it began with.
func TestMistypedNumberSaidWhereNothingWas(t *testing.T) {
	e := newEnvWith(t, e2eProjection+"  - {name: loans, product: ul, inforce: modelpoints_ul_loans.csv, inforce_layout: inforce/actuarigo_ul_loans.yaml, assumptions: ul_loans.yaml, reserve_method: pv_cash_flows}\n")
	const rates = `#main .num[data-field="YRT rates"]`
	e.open("/product/preneed_re/reinsurance/1")
	e.wait(`!!document.querySelector(` + jsString(rates) + `)`)
	files := moreFiles(e.td)
	e.sensPick(rates, "value")
	e.wait(`document.querySelector(` + jsString(rates) + `).dataset.source === "value"`)
	for _, text := range act344Texts {
		e.act350Type(rates+" input", text)
		e.act350Refused(rates+" input", text, files)
	}
	e.act350Type(rates+" input", "2.5")
	e.appFixSave()
	if d := moreChanged(files, moreFiles(e.td)); !strings.Contains(d, "2.5") {
		t.Errorf("the saved treaty has no 2.5: %s", d)
	}
	e.act350Boxes([]act350Box{
		{"loan rate", "/product/loans/loans", "/product/loans/modeling", `#main [data-loan-rate] input, #main [data-loan-one] input`, act344Texts, "", "0.055", "0.055"},
	})
}

// A sensitivity: Scale's operand, and a row of a field varied by rows, on
// Value with nothing kept typed. Before the first number nothing is
// written; nor is it once the number is undone (a sensitivity on one
// product got a copy of the base's rules, one on every product a blank
// rule in place of each product's own).
func TestMistypedNumberOnSensitivityRows(t *testing.T) {
	e, model := sn2aEnv(t)
	const scale, add, rates = "[id='field-lapse.scalar']", "[id='field-lapse.additive']", "[id='field-lapse.rates_by_policy_year']"
	for _, c := range []struct {
		name, line, field, good, want string
		pickDim                       bool
	}{
		// The base's rates vary by plan: its rules are there to copy.
		{"lapse_fda", "fda", rates, "0.07", "0.07", false},
		{"lapse_all", "", add, "0.02", "{plan: SPDA5, value: 0.02}", true},
	} {
		route, other := sensRoute(c.name, c.line, "lapse"), sensRoute(c.name, c.line, "mortality")
		rows := func() {
			e.open(route)
			e.wait(`!!document.querySelector("` + c.field + ` .num[data-source=base]")`)
			e.sensPick(c.field, "more:Varies by…")
			if c.pickDim {
				e.wait(`!!document.querySelector(".kmenu[data-menu=varies-by] button[data-value='dim:plan']:not(:disabled)")`)
				e.clickSel(".kmenu[data-menu=varies-by] button[data-value='dim:plan']")
			}
			e.wait(`document.querySelector("` + c.field + ` [data-varied]").dataset.view === "expanded"`)
			e.sensPick(c.field+" [data-branch=SPDA5]", "value")
			e.wait(`!!document.querySelector("` + c.field + ` [data-branch=SPDA5] .num input")`)
		}
		box := c.field + " [data-branch=SPDA5] .num input"
		rows()
		files := moreFiles(model)
		for _, text := range act344Texts {
			e.act350Type(box, text)
			e.act350Refused(box, text, files)
		}
		e.act350Type(box, act344Texts[0])
		e.act350Away(other, box, act344Texts[0], files)
		rows()
		e.act350Type(box, "5%")
		e.act350Type(box, c.good)
		e.appFixSave()
		if d := moreChanged(files, moreFiles(model)); !strings.Contains(d, c.want) {
			t.Errorf("%s: %s typed after \"5%%\": the saved files have no %q:\n%s", c.name, c.good, c.want, d)
		}
	}
	// Scale's operand: "10%" is 0.1 there, by design; the rest are not
	// numbers.
	e.open(sensRoute("lapse_fda", "fda", "lapse"))
	e.wait(`!!document.querySelector("` + scale + ` .num[data-source=base]")`)
	e.sensPick(scale, "scale")
	const box = scale + " input[data-operand]"
	e.wait(`!!document.querySelector("` + box + `")`)
	files := moreFiles(model)
	for _, text := range []string{"12x", "1,000", "1e3x", "0.05.1", "abc", "-"} {
		e.act350Type(box, text)
		e.act350Refused(box, text, files)
	}
	e.act350Type(box, "12x")
	e.act350Away(sensRoute("lapse_fda", "fda", "mortality"), box, "12x", files)
}

// The in-force file read while a number is typed: the page draws its
// inputs again only when the box is left, so no key is lost.
func TestNumberTypedWhileFileIsRead(t *testing.T) {
	e := newEnv(t)
	e.open("/liabilities/products")
	// (The Policies section's read is held; the form's own is answered.)
	e.js(`(() => { const f = window.fetch; window.__held = []; window.fetch = (...a) => String(a[0]).includes("/api/inforce/summary") && /policies\.js/.test(new Error().stack) ? new Promise((r) => window.__held.push(() => r(f(...a)))) : f(...a); })()`, nil)
	e.js(`location.hash = "#/product/ul/crediting"`, nil)
	box := aria("Guaranteed minimum rate")
	e.wait(`window.__held.length > 0 && !!document.querySelector(` + jsString(box) + `)`)
	e.js(`(() => { const i = document.querySelector(`+jsString(box)+`); i.dataset.first = ""; i.focus(); i.select(); })()`, nil)
	key := func(k string) {
		t.Helper()
		if err := chromedp.Run(e.ctx, chromedp.KeyEvent(k)); err != nil {
			t.Fatal(err)
		}
	}
	key("0.0")
	e.js(`(async () => { window.__held.forEach((g) => g()); await new Promise((r) => setTimeout(r, 1500)); })()`, nil)
	key("15")
	if got := e.appFixValue(box); got != "0.015" {
		t.Errorf("typed 0.015 while the file was read: the box holds %q", got)
	}
	key("\t")
	e.wait(`!document.querySelector(` + jsString(box+"[data-first]") + `)`)
	if got := e.appFixValue(box); got != "0.015" {
		t.Errorf("drawn again, the box holds %q", got)
	}
}

// Every table on Default of the product pages, and the post-level term
// policy fee (a number that can vary by policy, drawn in the rules editor's
// own box): typed, the section left, saved from another section.
func TestNumberBoxesOnEveryProductTable(t *testing.T) {
	e := newEnv(t)
	texts := []string{"12x", "5%"}
	var boxes []act350Box
	for _, c := range []struct{ line, section, label, good string }{
		// (The file gives the charge by policy year: the loader takes one or
		// the other, so no number saves here.)
		{"iswl", "features/surrender", "Surrender charge per 1,000 table", ""},
		{"ul", "charges", "Guaranteed maximum COI rates", "3.25"},
		{"iul", "charges", "Guaranteed maximum COI rates", "3.25"},
		{"fda", "features/minimum_cash_value", "Maturity income mortality", "0.0125"},
		{"fia", "features/minimum_cash_value", "Maturity income mortality", "0.0125"},
		{"fda", "valuation", "Annuitization purchase mortality", "0.0135"},
		{"fia", "valuation", "Annuitization purchase mortality", "0.0135"},
	} {
		boxes = append(boxes, act350Box{c.line + ", " + c.label, "/product/" + c.line + "/" + c.section, "/product/" + c.line + "/modeling", aria(c.label), texts, "", c.good, c.good})
	}
	e.act350Boxes(boxes)
}

func TestNumberBoxPostLevelPolicyFee(t *testing.T) {
	e, _ := starterEnv(t, func(config string) {
		p := filepath.Join(config, "assumptions", "term.yaml")
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		text := strings.Replace(string(raw), "\npost_level_term:\n", "\npost_level_term:\n  jump_ratio_basis: per_1000_excluding_fee\n", 1)
		if text == string(raw) {
			t.Fatal("term.yaml: no post_level_term block")
		}
		os.WriteFile(p, []byte(text), 0o644)
	})
	e.act350Boxes([]act350Box{{"policy fee", "/product/us_term/features/post_level_term", "/product/us_term/modeling", aria("Level premium policy fee"), act344Texts, "", "72.5", "72.5"}})
}

// A sensitivity's fields put on Value, the box blank or at the base's
// number: the SPIA's mortality table and its grading toward the industry
// table, and the FDA's two tables.
func TestMistypedNumberOnSensitivityValue(t *testing.T) {
	e := newEnv(t)
	e.sn4Create(`{name: "act350", lines: ["spia", "fda"]}`)
	for _, c := range []struct{ line, section, label, good string }{
		{"spia", "mortality", "Mortality table", "0.0125"},
		{"spia", "mortality", "Credibility", "0.35"},
		{"spia", "mortality", "Company rates alone through", "9"},
		{"spia", "mortality", "Last duration with 50 or more claims", "8"},
		{"spia", "mortality", "Grading ends at", "21"},
		{"fda", "features/minimum_cash_value", "Maturity income mortality", "0.0125"},
		{"fda", "valuation", "Annuitization purchase mortality", "0.0135"},
	} {
		t.Run(c.line+", "+c.label, func(t *testing.T) {
			outer := e.t
			e.t = t
			defer func() { e.t = outer }()
			route, other := sensRoute("act350", c.line, c.section), sensRoute("act350", c.line, "modeling")
			field := `#main .num[data-field="` + c.label + `"]`
			value := func() {
				e.open(route)
				e.wait(`!!document.querySelector(` + jsString(field) + `)`)
				e.sensPick(field, "value")
				e.wait(`!!document.querySelector(` + jsString(field+" input") + `)`)
			}
			files := moreFiles(e.td)
			for _, text := range []string{"12x", "5%"} {
				value()
				e.act350Type(field+" input", text)
				e.act350Refused(field+" input", text, files)
				e.act350Away(other, field+" input", text, files)
			}
			value()
			e.act350Type(field+" input", "12x")
			e.act350Type(field+" input", c.good)
			e.appFixSave()
			if d := moreChanged(files, moreFiles(e.td)); !strings.Contains(d, ": "+c.good) {
				t.Errorf("%s typed after \"12x\": the saved files have no %s:\n%s", c.good, c.good, d)
			}
		})
	}
}

// The projection's own pages: its dates, its run settings (Workers, with
// Advanced on) and its statements.
func TestNumberBoxesOnProjectionPages(t *testing.T) {
	e := newEnv(t)
	const run = "/projection/e2e_run/"
	e.open(run + "dates")
	e.wait(`!!document.querySelector("#advSwitch input")`)
	e.advanced(true)
	defer e.advanced(false)
	e.act350Boxes([]act350Box{
		{"projection horizon", run + "dates", run + "statements", aria("Projection horizon"), act344Texts, "horizon_years: 12", "35", "horizon_years: 35"},
		{"workers", run + "advanced", run + "dates", aria("Workers"), act344Texts, "workers: 12", "3", "workers: 3"},
		{"initial surplus", run + "statements", run + "dates", aria("Initial surplus"), act344Texts, "initial_surplus: 12", "350", "initial_surplus: 350"},
		{"income tax rate", run + "statements", run + "dates", aria("Income tax rate"), nil, "", "0.215", "0.215"},
		{"tax reserve", run + "statements", run + "dates", aria("Tax reserve"), nil, "", "0.935", "0.935"},
		{"earned rate", run + "assets", run + "dates", aria("Rate"), nil, "", "0.0465", "0.0465"},
	})
}

// A value the server refuses is noted at its field; corrected, it saves:
// the note is about the value refused, not the one now in the box. (A
// whole number's rule, and the same note in the words of the page's own
// live errors.)
func TestRefusedValueCorrectedSaves(t *testing.T) {
	e := newEnv(t)
	const file = "liability_assumptions_iul.yaml"
	box := `#main .num[data-field="Stops at the anniversary at age"] input`
	e.open("/product/iul/premiums")
	e.wait(`!!document.querySelector(` + jsString(box) + `)`)
	files := moreFiles(e.td)
	e.act350Type(box, "90.5")
	var saved bool
	e.js(saveClick, &saved)
	if saved {
		t.Fatal("90.5 saved where a whole number is read")
	}
	if d := moreChanged(files, moreFiles(e.td)); d != "" {
		t.Fatalf("the refused save wrote: %s", d)
	}
	var note string
	e.js(`document.querySelector("#main [data-refused]")?.textContent ?? ""`, &note)
	if !strings.HasPrefix(note, "Must be a whole number. 90.5 is not saved") {
		t.Fatalf("the server's note at the field: %q", note)
	}
	// The note as each engine rule could word it (doc.js refusedNote).
	var refuses []string
	e.js(`(async () => {
		const [{ shell }, { refusedNote }] = await Promise.all([import("./shell.js"), import("./pages/doc.js")]);
		const el = document.querySelector("#main [data-refused]"), was = el.textContent, out = [];
		for (const rule of ["must be a number", "must be a date, YYYY-MM-DD", "must be a whole number of years", "must not be negative", "is outside [0, 1]"]) {
			el.textContent = refusedNote("Claims = x9 " + rule);
			if (!shell.canSave()) out.push(el.textContent);
		}
		el.textContent = was;
		return out;
	})()`, &refuses)
	if len(refuses) > 0 {
		t.Errorf("Save refused by a note about a value already refused: %q", refuses)
	}
	e.act350Type(box, "90")
	e.appFixSave()
	if got := e.readFile(file); !strings.Contains(got, "premium_stop_age: 90\n") {
		t.Errorf("the corrected value is not in the file:\n%s", got)
	}
}
