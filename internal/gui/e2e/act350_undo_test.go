//go:build e2e

package e2e

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"
)

// ACT-350's follow-up: what a number box goes back to when its text is not
// a number (the last value typed, or the base's, inherited), what is said
// of text left behind, and what a blank is in each box.

const act350Lines = e2eProjection +
	"  - {name: kid, product: fda, inforce: modelpoints_fda.csv, inforce_layout: inforce/actuarigo_fda.yaml, assumptions: kid.yaml, reserve_method: pv_cash_flows}\n"

const act350Kid = "format_version: 2\nextends: liability_assumptions_fda.yaml\nbasis_name: kid\n"

// act350KidEnv is a model with a product, kid, whose file changes the
// fda's: own is what it sets itself.
func act350KidEnv(t *testing.T, own string) *env {
	t.Helper()
	e := newEnvWith(t, act350Lines)
	writeTo(t, filepath.Join(e.td, "kid.yaml"), act350Kid+own)
	return e
}

// act350Append types keys at the end of what the box holds, and leaves it.
func (e *env) act350Append(sel, keys string) {
	e.t.Helper()
	e.js(`(() => { const i = document.querySelector(`+jsString(sel)+`); i.focus(); i.setSelectionRange(i.value.length, i.value.length); })()`, nil)
	if err := chromedp.Run(e.ctx, chromedp.KeyEvent(keys), chromedp.KeyEvent("\t")); err != nil {
		e.t.Fatal(err)
	}
	e.js(`new Promise((r) => setTimeout(r, 60))`, nil)
}

// act350Forget lets go of the text kept with the page's other changes
// left as they are: what the page itself holds is then what Save writes.
func (e *env) act350Forget(other string) {
	e.t.Helper()
	e.js(`import("./mistyped.js").then((m) => { m.forgetAll(); return true; }, () => true)`, nil)
	e.act350To(other)
	e.js(`import("./mistyped.js").then((m) => { m.forgetAll(); return true; }, () => true)`, nil)
}

// act350SaveHidden saves with the text's box hidden by the rail search:
// Save is refused once, saying the text was dropped, and then writes what
// the page holds without it.
func (e *env) act350SaveHidden() {
	e.t.Helper()
	e.railSearch("commission")
	var saved bool
	e.js(saveClick, &saved)
	if !saved {
		if b := e.banners(); !strings.Contains(b, "dropped") {
			e.t.Errorf("Save refused, the page says %q", b)
		}
		e.appFixSave()
	}
}

// A product whose file changes another's: text that is not a number leaves
// an inherited input inherited. The key is not written in the product's
// file with the base's value, which would no longer follow the base.
func TestMistypedNumberStaysInherited(t *testing.T) {
	for _, c := range []struct{ name, route, box, key string }{
		{"number that varies", "/product/kid/lapse", `[id="field-lapse.scalar"] .num input`, "scalar"},
		{"crediting", "/product/kid/crediting", aria("Current credited rate"), "crediting"},
		{"guaranteed minimum", "/product/kid/crediting", aria("Guaranteed minimum rate"), "crediting"},
		{"table on Default", "/product/kid/valuation", aria("Annuitization purchase mortality"), "annuitization_purchase"},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := act350KidEnv(t, "")
			e.open(c.route)
			e.act350Type(c.box, "12x")
			e.act350SaveHidden()
			if got := e.readFile("kid.yaml"); strings.Contains(got, c.key) {
				t.Errorf("the product's own file holds %s, inherited before the mistyped text:\n%s", c.key, got)
			}
		})
	}
	// Set by the file itself, it stays the file's own, at the value it had.
	t.Run("own value", func(t *testing.T) {
		e := act350KidEnv(t, "lapse:\n  scalar: 1.1\n")
		e.open("/product/kid/lapse")
		e.act350Type(`[id="field-lapse.scalar"] .num input`, "12x")
		e.act350SaveHidden()
		if got := e.readFile("kid.yaml"); !strings.Contains(got, "scalar: 1.1\n") {
			t.Errorf("the file's own scale:\n%s", got)
		}
	})
	// A row of a field the base varies by plan.
	t.Run("varied row", func(t *testing.T) {
		e := act350KidEnv(t, "")
		writeTo(t, filepath.Join(e.td, "mid.yaml"), "format_version: 2\nextends: liability_assumptions_fda.yaml\nbasis_name: mid\nlapse:\n  scalar: [{plan: SPDA5, value: 1.1}, {value: 1.2}]\n")
		writeTo(t, filepath.Join(e.td, "kid.yaml"), "format_version: 2\nextends: mid.yaml\nbasis_name: kid\n")
		const field = "[data-varied='lapse.scalar']"
		e.open("/product/kid/lapse")
		e.clickSel(field + " [data-varied-toggle]")
		e.act350Type(field+" [data-branch=SPDA5] .num input", "12x")
		e.act350SaveHidden()
		if got := e.readFile("kid.yaml"); strings.Contains(got, "scalar") {
			t.Errorf("the product's own file holds the base's rules:\n%s", got)
		}
	})
	// A sensitivity's Value: nothing kept typed, nothing written.
	t.Run("sensitivity", func(t *testing.T) {
		e := newEnv(t)
		e.sn4Create(`{name: "act350", lines: ["fda"]}`)
		const field = "[id='field-lapse.scalar']"
		file := "sens/fda_act350.yaml"
		before := e.readFile(file)
		e.open(sensRoute("act350", "fda", "lapse"))
		e.sensPick(field, "value")
		e.act350Type(field+" .num input", "12x")
		e.act350SaveHidden()
		if got := e.readFile(file); got != before {
			t.Errorf("the sensitivity's file changed:\n%s", got)
		}
	})
	// Reset to Base lets go of the text too.
	t.Run("reset", func(t *testing.T) {
		e := act350KidEnv(t, "")
		box := `[id="field-lapse.scalar"] .num input`
		e.open("/product/kid/lapse")
		e.act350Type(box, "1.3")
		e.clickSel("#reset-base")
		was := e.appFixValue(box) // as Reset to Base leaves a number typed
		e.act350Type(box, "12x")
		e.clickSel("#reset-base")
		if got := e.appFixValue(box); got != was {
			t.Errorf("after Reset to Base the box holds %q, want %q", got, was)
		}
		e.appFixSave()
		if got := e.readFile("kid.yaml"); strings.Contains(got, "scalar") {
			t.Errorf("after Reset to Base:\n%s", got)
		}
	})
}

// Text typed after a value was typed and left puts that value back, not
// the one the page was drawn with.
func TestMistypedNumberKeepsLastValue(t *testing.T) {
	e := newEnv(t)
	for _, c := range []struct{ name, route, other, box, good, want string }{
		{"crediting stub rate", "/product/fda/crediting", "/product/fda/modeling", aria("Current credited rate"), "0.06", "0.06"},
		{"number that varies", "/product/fda/lapse", "/product/fda/modeling", `[id="field-lapse.scalar"] .num input`, "1.37", "1.37"},
		{"rate box", "/product/iswl/crediting", "/product/iswl/modeling", aria("Current (stub) rate"), "0.047", "0.047"},
		{"values by range", "/product/preneed/features/limited_death_benefit", "/product/preneed/modeling", `#main input.rv`, "0.36", "0.36"},
		{"projection horizon", "/projection/e2e_run/dates", "/projection/e2e_run/statements", aria("Projection horizon"), "36", "horizon_years: 36"},
	} {
		t.Run(c.name, func(t *testing.T) {
			outer := e.t
			e.t = t
			defer func() { e.t = outer }()
			e.open(c.route)
			files := moreFiles(e.td)
			e.act350Type(c.box, c.good)
			e.act350Append(c.box, "x")
			e.act350Refused(c.box, c.good+"x", files)
			e.act350Forget(c.other)
			e.appFixSave()
			if d := act350Texts(files, moreFiles(e.td)); !strings.Contains(d, c.want) {
				t.Errorf("%s, left, then \"x\" after it: the saved files have no %q:\n%s", c.good, c.want, d)
			}
		})
	}
}

// The page keeps the text over its own redraws.
func TestMistypedTextDrawnAgain(t *testing.T) {
	e := newEnv(t)
	box := aria("Current credited rate")
	e.open("/product/fda/crediting")
	files := moreFiles(e.td)
	e.act350Type(box, "12x")
	for _, r := range redraws[1:] {
		r.run(e)
		if got := e.appFixValue(box); got != "12x" {
			t.Errorf("%s: the box holds %q", r.name, got)
		}
		e.act350Refused(box, "12x", files)
	}
	// Still in the search's results: Save says so and is refused once.
	e.railSearch("commission")
	var saved bool
	e.js(saveClick, &saved)
	if b := e.banners(); saved || !strings.Contains(b, "“12x” in Current credited rate") {
		t.Errorf("saved %v with the box hidden by the search: %q", saved, b)
	}
	if d := moreChanged(files, moreFiles(e.td)); d != "" {
		t.Errorf("the refused save wrote %s", d)
	}
	e.wait(`/Save again/.test(document.getElementById("banners").textContent)`)
	e.appFixSave()
	if d := act350Texts(files, moreFiles(e.td)); strings.Contains(d, "12") && strings.Contains(d, "rate: 12") {
		t.Errorf("saved again:\n%s", d)
	}
}

// Another source picked for the field lets go of its text: nothing is
// said, and Save goes on.
func TestMistypedTextLetGoByPick(t *testing.T) {
	e := newEnv(t)
	field := `[id="field-lapse.scalar"]`
	e.open("/product/fda/lapse")
	e.act350Type(field+" .num input", "12x")
	e.sensPick(field, "default")
	e.act350To("/product/fda/modeling")
	e.appFixSave()
	if b := e.banners(); strings.Contains(b, "12x") {
		t.Errorf("said after the pick: %q", b)
	}
}

// A blank, "-" on the way to -3 and "0." on the way to 0.5, in a box of
// each component: what the file then holds, or, where the loader takes no
// blank, that the box shows the value it keeps.
func TestNumberBoxBlankAndPartial(t *testing.T) {
	e := newEnvWith(t, act350Lines)
	writeTo(t, filepath.Join(e.td, "kid.yaml"), act350Kid+"lapse:\n  scalar: 1.1\n")
	for _, c := range []struct {
		name, route, box string
		blank            string // the text a box left blank shows
		gone             string // a line the saved file no longer has
	}{
		{"number that varies", "/product/kid/lapse", `[id="field-lapse.scalar"] .num input`, "", "scalar: 1.1"},
		{"crediting stub rate", "/product/fda/crediting", aria("Current credited rate"), "", "rate: 0.0425"},
		{"block number", "/product/ul/crediting", aria("Guaranteed minimum rate"), "", ""},
		{"rate box", "/product/iswl/crediting", aria("Current (stub) rate"), "", ""},
		{"table on Default", "/product/fda/valuation", aria("Annuitization purchase mortality"), "", ""},
		{"projection horizon", "/projection/e2e_run/dates", aria("Projection horizon"), "", ""},
		// A list by year has no blank: the loader reads one as 0.
		{"values by range", "/product/preneed/features/limited_death_benefit", `#main input.rv`, "kept", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			outer := e.t
			e.t = t
			defer func() { e.t = outer }()
			e.open(c.route)
			files := moreFiles(e.td)
			was := e.appFixValue(c.box)
			e.act350Keys(c.box, "-", "3", "\t")
			if got := e.appFixValue(c.box); got != "-3" {
				t.Errorf(`"-" then "3": the box holds %q`, got)
			}
			e.act350Keys(c.box, "0", ".", "5", "\t")
			if got := e.appFixValue(c.box); got != "0.5" {
				t.Errorf(`"0." then "5": the box holds %q`, got)
			}
			e.act350Keys(c.box, "0", ".", "\t")
			var ok bool
			e.js(`import("./shell.js").then(({ shell }) => shell.canSave())`, &ok)
			if !ok {
				t.Error(`"0." is refused; it is the number 0`)
			}
			if c.blank == "kept" {
				e.act350Type(c.box, was)
			}
			e.act350Type(c.box, "")
			if got, want := e.appFixValue(c.box), map[string]string{"": "", "kept": was}[c.blank]; got != want {
				t.Errorf("left blank, the box shows %q, want %q", got, want)
			}
			e.appFixSave()
			after := moreFiles(e.td)
			if d := act350Texts(files, after); c.gone != "" && strings.Contains(d, c.gone) || c.blank == "kept" && d != "" {
				t.Errorf("left blank (it held %q), the files changed:\n%s", was, d)
			}
		})
	}
}

// × and + in a file that changes another take a number (yamlx.ParseOp): a
// box left blank shows the one it keeps; text is refused and undone.
func TestNumberBoxOperandInOverrideFile(t *testing.T) {
	e := act350KidEnv(t, "lapse:\n  scalar: 1.1\n")
	route := "/doc/liability/" + url.PathEscape(filepath.Join(e.td, "kid.yaml"))
	for _, c := range []struct{ op, good, want string }{{"times", "1.25", "times: 1.25"}, {"plus", "0.15", "plus: 0.15"}} {
		e.open(route)
		e.wait(`!!document.querySelector("[id='field-lapse.scalar'] [data-op=` + c.op + `]")`)
		e.clickSel(`[id='field-lapse.scalar'] [data-op=` + c.op + `]`)
		box := `[id='field-lapse.scalar'] .operand input`
		e.wait(`!!document.querySelector("` + box + `")`)
		files := moreFiles(e.td)
		e.act350Type(box, "12x")
		e.act350Refused(box, "12x", files)
		e.act350Type(box, c.good)
		e.act350Type(box, "")
		if got := e.appFixValue(box); got != c.good {
			t.Errorf("%s left blank shows %q, want %q", c.op, got, c.good)
		}
		e.act350Append(box, "x")
		e.act350Refused(box, c.good+"x", files)
		e.act350Type(box, c.good)
		e.appFixSave()
		if got := e.readFile("kid.yaml"); !strings.Contains(got, c.want) {
			t.Errorf("the saved file has no %q:\n%s", c.want, got)
		}
	}
}

// A product's own earned rate, for its new sales.
func TestNumberBoxOwnEarnedRate(t *testing.T) {
	e := newEnvWith(t, salesProjection+"  - {name: fda_new_sales, new_sales_of: fda, new_business: nb_fda.yaml, assumptions: liability_assumptions_fda_new_sales.yaml}\n")
	writeTo(t, filepath.Join(e.td, "liability_assumptions_fda_new_sales.yaml"), "extends: liability_assumptions_fda.yaml\nbasis_name: fda_new_sales\nexpenses:\n  premium_tax: 0.03\n")
	const route, box = "/projections/settings?s=assets", `#nier-by-line [data-nier='fda_new_sales']`
	open := func() {
		e.open(route)
		e.wait(`!!document.querySelector("#nier-by-line [data-line='fda_new_sales']")`)
	}
	open()
	e.clickSel(`#nier-by-line [data-line='fda_new_sales'] [data-earns='own']`)
	files := moreFiles(e.td)
	for _, text := range act344Texts {
		e.act350Type(box, text)
		e.act350Refused(box, text, files)
	}
	e.act350Type(box, "0.0525")
	e.appFixSave()
	if got := e.readFile("financials.yaml"); !strings.Contains(got, "fda_new_sales: 0.0525") {
		t.Fatalf("the financials:\n%s", got)
	}
	// Left blank, it has no rate of its own: the same rate, no entry.
	open()
	e.act350Type(box, "")
	e.appFixSave()
	if got := e.readFile("financials.yaml"); strings.Contains(got, "fda_new_sales") {
		t.Errorf("left blank, the financials:\n%s", got)
	}
}

// A treaty's one rate left blank: the loader takes no YRT treaty without
// rates, so the box shows the rate it keeps.
func TestNumberBoxTreatyRateBlank(t *testing.T) {
	e := newEnv(t)
	const rates = `#main .num[data-field="YRT rates"]`
	e.open("/product/preneed_re/reinsurance/1")
	e.wait(`!!document.querySelector(` + jsString(rates) + `)`)
	e.sensPick(rates, "value")
	e.wait(`document.querySelector(` + jsString(rates) + `).dataset.source === "value"`)
	e.act350Type(rates+" input", "2.5")
	e.act350Type(rates+" input", "")
	if got := e.appFixValue(rates + " input"); got != "2.5" {
		t.Errorf("left blank, the box shows %q, want the rate it keeps, 2.5", got)
	}
	files := moreFiles(e.td)
	e.appFixSave()
	if d := act350Texts(files, moreFiles(e.td)); !strings.Contains(d, "2.5") {
		t.Errorf("the saved treaty has no 2.5:\n%s", d)
	}
}

// The boxes no test typed in before: an income rider's one share at every
// age, the scheduled premium's share, the dynamic lapse block in the rules
// editor, and the guarantee months of an older crediting block.
func TestNumberBoxesInOtherBlocks(t *testing.T) {
	t.Run("income rider share", func(t *testing.T) {
		e := newEnvWith(t, e2eProjection+"  - {name: ride, product: fia, inforce: modelpoints_fia_glwb.csv, inforce_layout: inforce/actuarigo_fia_glwb.yaml, assumptions: ride.yaml, reserve_method: pv_cash_flows}\n")
		head, _, ok := strings.Cut(e.readFile("fia_glwb.yaml"), "    glwb:\n")
		if !ok {
			t.Fatal("fia_glwb.yaml: no income rider")
		}
		writeTo(t, filepath.Join(e.td, "ride.yaml"), head+"    glwb:\n      withdrawal_pct_by_age: [{age: 0, value: 0.05}]\n      utilization_by_age: [{age: 0, value: 0.4}]\n      fee_pct: 0.0095\n")
		e.act350Boxes([]act350Box{
			{"withdrawal share", "/product/ride/riders/0", "/product/ride/modeling", aria("By attained age at the first withdrawal"), act344Texts, "", "0.055", "0.055"},
			{"utilization share", "/product/ride/riders/0", "/product/ride/modeling", aria("By attained age"), nil, "", "0.45", "0.45"},
		})
	})
	t.Run("scheduled premium share", func(t *testing.T) {
		e := moreEnv(t)
		writeTo(t, filepath.Join(e.td, "more_endow.yaml"), moreEndow+"premium:\n  type: fixed_pct\n  pct_of: face\n  pct_by_policy_year: [0.05]\n")
		e.act350Boxes([]act350Box{{"share", "/product/endowment/premiums", "/product/endowment/modeling", `#main [data-scheduled-premium] [data-scheduled-row] .num input`, act344Texts, "", "0.045", "0.045"}})
	})
	t.Run("dynamic lapse by rule", func(t *testing.T) {
		e := moreEnv(t)
		writeTo(t, filepath.Join(e.td, "more_ul.yaml"), "format_version: 2\nextends: liability_assumptions_ul.yaml\nbasis_name: more_ul\nlapse:\n  dynamic:\n    - {sex: female, value: {market_rate: {tenor: 5y, scalar: 1.0, spread: -0.01}, sensitivity: 10, floor: 0.5, cap: 3.0}}\n    - {value: {market_rate: {tenor: 5y, scalar: 1.0, spread: -0.01}, sensitivity: 11, floor: 0.5, cap: 3.0}}\n")
		e.act350Boxes([]act350Box{
			{"dynamic scale", "/product/ul/lapse/dynamic", "/product/ul/modeling", `#main [data-dyn="sensitivity"]`, nil, "", "9", "sensitivity: 9"},
			{"spread", "/product/ul/lapse/dynamic", "/product/ul/modeling", aria("Market rate: spread"), nil, "", "-0.02", "spread: -0.02"},
		})
	})
	t.Run("guarantee months", func(t *testing.T) {
		e := newEnv(t)
		e.act350Boxes([]act350Box{{"rate declared every", "/product/iswl/crediting", "/product/iswl/modeling", aria("Rate declared every (months)"), []string{"12x", "5.5", "5%"}, "", "6", "guarantee_months: 6"}})
	})
}

// The scenario generators' settings pages.
func TestNumberBoxesOnGeneratorPage(t *testing.T) {
	e, _, _ := scenarioSetsEnv(t)
	dir := e.genConfigs()
	route := "/economics/generators/" + url.PathEscape(filepath.Join(dir, "ny7_shape.config.yaml"))
	e.act350Boxes([]act350Box{
		{"months", route, "", `#main [id="field-months"] input`, act344Texts, "", "180", "months: 180"},
		{"equity return", route, "", `#main [id="field-deterministic.equity.return_per_year"] input`, nil, "", "0.035", "return_per_year: 0.035"},
	})
	if raw, err := os.ReadFile(filepath.Join(dir, "ny7_shape.config.yaml")); err != nil || strings.Contains(string(raw), "12") && strings.Contains(string(raw), "months: 12\n") {
		t.Errorf("the generator's file: %v\n%s", err, raw)
	}
}

// The page left for another with text behind in a section of it: Save in
// the question asked is refused, and the page goes back to the box.
func TestMistypedTextLeavingThePage(t *testing.T) {
	e := newEnv(t)
	box := aria("Current credited rate")
	e.open("/product/fda/crediting")
	files := moreFiles(e.td)
	e.act350Type(box, "x")
	e.act350To("/product/fda/modeling")
	e.js(`location.hash = "#/liabilities/products"`, nil)
	e.wait(`!!document.querySelector("dialog[open]")`)
	e.click("dialog .dfoot", "Save")
	e.wait(`location.hash === "#/product/fda/crediting" && document.querySelector(` + jsString(box) + `)?.value === "x"`)
	if b := e.banners(); !strings.Contains(b, "“x” in Current credited rate") {
		t.Errorf("the page says %q", b)
	}
	e.js(`location.hash = "#/liabilities/products"`, nil)
	e.wait(`!!document.querySelector("dialog[open]")`)
	e.click("dialog .dfoot", "Discard")
	e.wait(`location.hash === "#/liabilities/products"`)
	if d := moreChanged(files, moreFiles(e.td)); d != "" {
		t.Errorf("wrote %s", d)
	}
}

// Rows alike: the text stays with its own row when another is removed, goes
// with its row when that is, and never turns up in another.
func TestMistypedTextStaysWithItsRow(t *testing.T) {
	e, config := starterEnv(t, nil)
	e.open("/product/us_term/features/post_level_term")
	table := `document.querySelector('#main input[aria-label="shock lapse"]').closest("table")`
	e.wait(`!!document.querySelector('#main input[aria-label="shock lapse"]')`)
	add := func() {
		e.js(`(() => { `+table+`.parentElement.querySelector(":scope > button").click(); return true; })()`, nil)
	}
	remove := func(row int) {
		e.js(`(() => { `+table+`.querySelectorAll("button[aria-label=remove]")[`+itoa(row)+`].click(); return true; })()`, nil)
		e.js(`new Promise((r) => setTimeout(r, 100))`, nil)
	}
	values := func() (out string) {
		e.js(`[...`+table+`.querySelectorAll('input[aria-label="shock lapse"]')].map((i) => i.value).join(" ")`, &out)
		return
	}
	var n int
	e.js(table+`.querySelectorAll("button[aria-label=remove]").length`, &n)
	for ; n < 4; n++ {
		add()
	}
	for ; n > 4; n-- {
		remove(n - 1)
	}
	box := func(row int) string {
		e.js(`(() => { document.querySelectorAll("[data-at-row]").forEach((x) => x.removeAttribute("data-at-row")); `+table+`.querySelectorAll('input[aria-label="shock lapse"]')[`+itoa(row)+`].setAttribute("data-at-row", ""); return true; })()`, nil)
		return "#main input[data-at-row]"
	}
	for i, x := range []string{"0.11", "0.12", "0.13", "0.14"} {
		e.act350Type(box(i), x)
		e.act350Type(`#main tr:has(> td > input[data-at-row]) input[aria-label="jump ratio"]`, itoa(i+2))
	}
	files := moreFiles(config)
	e.act350Type(box(2), "5%")
	remove(0)
	if got := values(); got != "0.12 5% 0.14" {
		t.Errorf("the row above removed: %q, want %q", got, "0.12 5% 0.14")
	}
	add()
	e.js(`new Promise((r) => setTimeout(r, 100))`, nil)
	if got := values(); got != "0.12 5% 0.14 0" {
		t.Errorf("a row added: %q, want %q", got, "0.12 5% 0.14 0")
	}
	remove(1)
	if got := values(); got != "0.12 0.14 0" {
		t.Errorf("its own row removed: %q, want %q", got, "0.12 0.14 0")
	}
	add()
	e.js(`new Promise((r) => setTimeout(r, 100))`, nil)
	if got := values(); got != "0.12 0.14 0 0" {
		t.Errorf("a row added after that: %q, want %q", got, "0.12 0.14 0 0")
	}
	remove(3)
	remove(2)
	var saved bool
	if e.js(saveClick, &saved); !saved {
		t.Fatalf("not saved: %s", e.banners())
	}
	if d := act350Texts(files, moreFiles(config)); strings.Contains(d, ", 5]") || !strings.Contains(d, "0.12") {
		t.Errorf("the saved files:\n%s", d)
	}
}

// A box's error is its own: a number that reads the same as another box's
// mistyped text is a number, and Save is not refused over it.
func TestSameTextInAnotherBoxIsItsOwn(t *testing.T) {
	e := newEnv(t)
	// (Months are whole; a rate need not be.)
	wrong, right := aria("Rate declared every (months)"), aria("Current (stub) rate")
	e.open("/product/iswl/crediting")
	was := e.appFixValue(wrong)
	e.act350Type(wrong, "0.5")
	e.act350Type(right, "0.5")
	e.act350Type(wrong, was)
	e.act350To("/product/iswl/modeling")
	e.appFixSave()
	if got := e.readFile("liability_assumptions_iswl.yaml"); !strings.Contains(got, "rate: 0.5") {
		t.Errorf("the rate typed is not in the file:\n%s", got)
	}
}

// Ctrl-S (Command-S) with the caret still in a box just emptied, where the
// loader takes no blank: the box shows the value saved.
func TestNumberBoxBlankKeyboardSave(t *testing.T) {
	e := newEnv(t)
	box := `#main input.rv`
	e.open("/product/preneed/features/limited_death_benefit")
	e.act350Type(box, "0.37")
	e.js(`(() => { const i = document.querySelector(`+jsString(box)+`); i.focus(); i.select(); return true; })()`, nil)
	if err := chromedp.Run(e.ctx, chromedp.KeyEvent("\b")); err != nil {
		t.Fatal(err)
	}
	// What the box shows as the save is sent.
	e.js(`(() => { const f = window.fetch; window.fetch = (...a) => { if (/\/api\/doc/.test(String(a[0])) && a[1]?.method === "POST") window.__sent = document.querySelector(`+jsString(box)+`).value; return f(...a); }; return true; })()`, nil)
	e.modKey("s")
	e.wait(`document.getElementById("unsaved").classList.contains("hidden")`)
	var sent string
	if e.js(`window.__sent ?? "(no save sent)"`, &sent); sent != "0.37" {
		t.Errorf("the save sent with the caret in the emptied box: it shows %q, want 0.37", sent)
	}
	if got := e.appFixValue(box); got != "0.37" {
		t.Errorf("saved with the caret in the emptied box: it shows %q, want 0.37", got)
	}
	if got := e.readFile("liability_assumptions.yaml"); !strings.Contains(got, "0.37") {
		t.Errorf("the saved file has no 0.37:\n%s", got)
	}
}

// Two boxes the page no longer draws: one refusal names both.
func TestTwoMistypedTextsSaidTogether(t *testing.T) {
	e := newEnv(t)
	e.open("/product/fda/crediting")
	e.act350Type(aria("Current credited rate"), "12x")
	e.act350Type(aria("Guaranteed minimum rate"), "5%")
	e.railSearch("commission")
	var saved bool
	e.js(saveClick, &saved)
	if b := e.banners(); saved || !strings.Contains(b, "“12x” in Current credited rate") || !strings.Contains(b, "“5%” in Guaranteed minimum rate") {
		t.Errorf("saved %v, the page says %q", saved, b)
	}
	e.appFixSave()
}

// Items with a page each: one removed, the pages after it are other
// items'. Text left on such a page is dropped and said, never typed into
// the item now there; text on a page before it stays.
func TestMistypedTextWhenAnItemIsRemoved(t *testing.T) {
	e := newEnv(t)
	rate := aria("Rate")
	route := func(i int) string { return "/product/fia/expenses/" + itoa(i) }
	e.open(route(0))
	e.act350Type(rate, "12x")
	e.act350To(route(2))
	e.act350Type(rate, "5%")
	e.act350To(route(1))
	e.js(`document.querySelector("[data-page-more]").click()`, nil)
	e.wait(`!!document.querySelector(".kmenu[data-menu=page-more]")`)
	e.js(`[...document.querySelectorAll(".kmenu[data-menu=page-more] button")].find((b) => /^Remove /.test(b.textContent)).click()`, nil)
	e.wait(`!!document.querySelector("dialog[open]")`)
	e.click("dialog .dfoot", "Remove")
	e.wait(`location.hash === "#/product/fia/expenses"`)
	e.quietPage()
	for i, want := range []string{"12x", ""} {
		e.act350To(route(i))
		e.wait(`!!document.querySelector(` + jsString(rate) + `)`)
		if got := e.appFixValue(rate); want != "" && got != want || want == "" && got == "5%" {
			t.Errorf("item %d's box holds %q", i, got)
		}
	}
	var saved bool
	e.js(saveClick, &saved)
	if b := e.banners(); saved || !strings.Contains(b, "“5%”") || !strings.Contains(b, "dropped") || strings.Contains(b, "“12x”") {
		t.Errorf("saved %v, the page says %q", saved, b)
	}
}
