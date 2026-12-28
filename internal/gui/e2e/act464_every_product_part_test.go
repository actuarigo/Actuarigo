//go:build e2e

package e2e

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/gui"
)

// ACT-464: one part of a block typed on Every product is all the saved file
// holds of it, a block behind a switch or a menu too: nothing the page would
// fill in on a product's own page is written as if typed.
func TestEveryProductPartTyped(t *testing.T) {
	const crediting = "[id='field-account_value.crediting']"
	const mvaField = "[id='field-interest_sensitive_whole_life.market_value_adjustment']"
	const improvement = "[id='field-mortality.improvement']"
	const art = "[id='field-post_level_term.art_premium_per_1000']"
	const modal = "[id='field-post_level_term.art_modal_factors']"
	const cash = "[id='field-cash_values']"
	mva := mvaField + " [data-part=floor]"
	for _, tc := range []struct {
		name, line, section, want string
		base                      string // what takes it back: the field, or its switch (#)
		pick                      func(e *env)
	}{
		{"a guaranteed minimum", "fda", "crediting", "crediting: {floor: 0.015}", crediting, func(e *env) {
			e.sensPick(crediting, "value")
			e.wait(`!!document.querySelector("` + crediting + ` [data-part=floor] .src")`)
			e.sensPick(crediting+" [data-part=floor]", "value")
			e.typeIn(crediting+" [data-part=floor] .num input", "0.015")
		}},
		{"a dynamic lapse's minimum", "fda", "lapse/dynamic", "dynamic: {floor: 0.4}", "#dynamic_lapse", func(e *env) {
			e.pickSwitch("dynamic_lapse", "on")
			e.sensPick("[id='field-lapse.dynamic']", "value")
			e.wait(`!!document.querySelector("[data-dynamic-lapse] [data-dyn=floor] .src")`)
			e.sensPick("[data-dynamic-lapse] [data-dyn=floor]", "value")
			e.typeIn("[data-dynamic-lapse] [data-dyn=floor] input", "0.4")
		}},
		{"an ISWL's MVA floor", "iswl", "features/surrender", "market_value_adjustment: {floor: -0.05}", "#mva", func(e *env) {
			e.pickSwitch("mva", "on")
			e.sensPick(mvaField, "value")
			e.wait(`!!document.querySelector("` + mva + ` .src")`)
			e.sensPick(mva, "value")
			e.typeIn(mva+" .num input", "-0.05")
		}},
		{"an improvement's base year", "term", "mortality", "improvement: {base_year: 2016}", improvement, func(e *env) {
			e.sensPick(improvement, "value")
			e.wait(`!!document.querySelector("` + improvement + ` [data-part=base_year] .src")`)
			e.sensPick(improvement+" [data-part=base_year]", "value")
			e.typeIn("[data-improvement] [data-part=base_year] input", "2016")
		}},
		{"an improvement held at the valuation", "term", "mortality", "improvement: {type: static}", improvement, func(e *env) {
			e.sensPick(improvement, "value")
			e.segIn(improvement, "Improvement", "Static")
		}},
		{"an improvement's rate", "term", "mortality", "improvement: {rate: 0.01, scale: ~}", improvement, func(e *env) {
			e.sensPick(improvement, "value")
			e.wait(`!!document.querySelector("` + improvement + ` [data-part=rate] .src")`)
			e.sensPick(improvement+" [data-part=rate]", "value")
			e.typeIn("[data-improvement] [data-part=rate] input", "0.01")
		}},
		{"an ART scale's start age", "term", "features/post_level_term", "art_premium_per_1000: {start_age: 41}", "#post_level_term", func(e *env) {
			e.pickSwitch("post_level_term", "on")
			e.sensPick(art, "value")
			e.wait(`!!document.querySelector("` + art + ` [data-part=start_age] input")`)
			e.typeIn(art+" [data-part=start_age] input", "41")
		}},
		{"one ART mode factor", "term", "features/post_level_term", "art_modal_factors: {monthly: 0.09}", "#post_level_term", func(e *env) {
			e.pickSwitch("post_level_term", "on")
			e.sensPick(modal, "value")
			e.wait(`!!document.querySelector("` + modal + ` [data-part=monthly] .src")`)
			e.sensPick(modal+" [data-part=monthly]", "value")
			e.typeIn(modal+" [data-part=monthly] input", "0.09")
		}},
		// (A cash value's page shows every setting with a choice made: whole.)
		{"a cash value", "preneed", "features/cash_values", "cash_values:\n  - {value: {pct_of_face: {by_policy_year: [0]}}}", "#cash_values", func(e *env) {
			e.pickSwitch("cash_values", "on")
			e.sensPick(cash, "value")
			e.wait(`!!document.querySelector("` + cash + ` [data-cv]")`)
			e.segIn(cash, "Cash value paid on lapse: design", "Share of face by policy year")
		}},
		{"Value picked for an improvement's rate, nothing typed", "term", "mortality", "", "", func(e *env) {
			e.sensPick(improvement, "value")
			e.wait(`!!document.querySelector("` + improvement + ` [data-part=rate] .src")`)
			e.sensPick(improvement+" [data-part=rate]", "value")
			e.wait(`!!document.querySelector("[data-improvement] [data-part=rate] input")`)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnvWith(t, linesOnly(tc.line))
			file := e.sensFile("part", "")
			start := readText(t, file)
			e.openSens("part", "", file, tc.section)
			tc.pick(e)
			e.saveSens(tc.name)
			got := readText(t, file)
			if tc.want == "" && strings.Contains(got, "improvement") {
				t.Errorf("nothing was typed, and the file holds\n%s", got)
			}
			if !strings.Contains(got, tc.want+"\n") {
				t.Errorf("want %s in\n%s", tc.want, got)
			}
			e.coldOpen(sensRoute("part", "", tc.section))
			e.saveSens("untouched")
			if again := readText(t, file); again != got {
				t.Errorf("an untouched save wrote\n%s", again)
			}
			// Base again, saved: the file as it was.
			if tc.want != "" {
				e.backToBase(tc.base)
				e.saveSens("Base")
				if cleared := readText(t, file); cleared != start {
					t.Errorf("Base, saved, left\n%s", cleared)
				}
			}
			e.noErrors(tc.name)
		})
	}
}

// backToBase picks Base on a field of a sensitivity (its head row's), or on a
// feature's switch (#name).
func (e *env) backToBase(at string) {
	e.t.Helper()
	if sw, ok := strings.CutPrefix(at, "#"); ok {
		e.pickSwitch(sw, "base")
		return
	}
	e.sensPick(at+" [data-sens-head=changed]", "base")
	e.wait(`!!document.querySelector("dialog[open]")`)
	e.js(`[...document.querySelectorAll("dialog[open] button")].find((b) => b.textContent === "Use the base").click()`, nil)
	e.wait(`!document.querySelector("dialog[open]")`)
}

// On the starter as it ships, whose preneed and whole life give the limited
// death benefit by rules and whose MYGA its crediting: a schedule, and a
// crediting block with every setting typed, replace the rules and run; with
// one left out the save is refused, saying which.
func TestEveryProductWholeOverRulesOnStarter(t *testing.T) {
	parallel(t)
	const crediting = "[id='field-account_value.crediting']"
	const limited = "[id='field-limited_death_benefit']"
	dir := t.TempDir()
	model := filepath.Join(dir, "examples", "starter", "model")
	copyExcept(t, filepath.Join("../../..", "examples", "starter", "model"), model, "")
	copyExcept(t, filepath.Join("../../..", "tables"), filepath.Join(dir, "tables"), "")
	td := filepath.Join(model, "config")
	run := filepath.Join(td, "e2e_run.yaml")
	writeTo(t, run, "projection: projections/all_blocks.projection.yaml\nnonforfeiture: none\nfinancials: none\nout: "+filepath.Join(dir, "out")+"\nsensitivities: sensitivities.yaml\n")
	writeTo(t, filepath.Join(td, "sensitivities.yaml"), "format_version: 2\n\nsensitivities:\n")
	e := startServer(t, needChrome(t), td, userDirs{config: filepath.Join(dir, "prefs"), home: dir}, nil, func(s *gui.Server) { s.OpenRunFile(run) })

	file := e.sensFile("limited", "")
	e.openSens("limited", "", file, "features/limited_death_benefit")
	e.sensPick(limited, "value")
	e.wait(`!!document.querySelector("` + limited + ` [data-limited]")`)
	var schedule bool
	e.js(`(() => { const b = document.querySelector("`+limited+` [data-add-schedule]"); if (b) b.click(); return !!document.querySelector("`+limited+` .rangetable"); })()`, &schedule)
	if !schedule {
		t.Fatal("no schedule drawn")
	}
	e.saveSens("a limited death benefit")
	if got := readText(t, file); !strings.Contains(got, "limited_death_benefit:\n  - {value: {periods: [") {
		t.Errorf("a schedule saved as\n%s", got)
	}
	for _, line := range []string{"us_preneed", "us_wl"} {
		if base, sens, err := act171Run(e, line, file); err != nil || len(act171Moved(t, base, sens)) == 0 {
			t.Errorf("%s: %v, or nothing moved", line, err)
		}
	}

	file = e.sensFile("crediting", "")
	start := readText(t, file)
	e.openSens("crediting", "", file, "crediting")
	e.act171Value(crediting, "0.045", "0.04")
	saved, said := e.act171Save()
	t.Logf("two settings: %s", said)
	if saved || readText(t, file) != start || !strings.Contains(said, "(not given: Declared every, Guaranteed minimum rate)") {
		t.Fatalf("two settings over rules: saved %v, said %q", saved, said)
	}
	for part, x := range map[string]string{"guarantee_months": "36", "floor": "0.01"} {
		e.sensPick(crediting+" [data-part="+part+"]", "value")
		e.typeIn(crediting+" [data-part="+part+"] input", x)
	}
	e.saveSens("every setting of the crediting block")
	t.Logf("saved %s", readText(t, file))
	for _, line := range []string{"us_fda", "bm_myga"} {
		if base, sens, err := act171Run(e, line, file); err != nil || len(act171Moved(t, base, sens)) == 0 {
			t.Errorf("%s: %v, or nothing moved", line, err)
		}
	}
	e.noErrors("the starter")
}

// One number of a dynamic lapse typed over an FDA and a UL that have none:
// neither runs on the numbers left out as 0. The page names them, and gives
// no worked example with numbers nobody typed; the run is the base's.
func TestEveryProductPartOverNone(t *testing.T) {
	e := newEnvWith(t, linesOnly("fda", "ul"))
	file := e.sensFile("part", "")
	e.openSens("part", "", file, "lapse/dynamic")
	e.pickSwitch("dynamic_lapse", "on")
	e.sensPick("[id='field-lapse.dynamic']", "value")
	e.wait(`!!document.querySelector("[data-dynamic-lapse] [data-dyn=sensitivity] .src")`)
	e.sensPick("[data-dynamic-lapse] [data-dyn=sensitivity]", "value")
	e.typeIn("[data-dynamic-lapse] [data-dyn=sensitivity] input", "40")
	e.saveSens("a sensitivity alone")
	note := func() (text string) {
		e.js(`(() => { const n = document.getElementById("sens-note"); return n.classList.contains("hidden") ? "" : n.textContent; })()`, &text)
		return text
	}
	const want = "Dynamic lapse: a setting on Base is each product's own. Dynamic lapse: not changed on fda, ul, which have none; to add it, also give Market rate, Minimum multiple, Maximum multiple."
	if got := note(); got != want {
		t.Errorf("the note after the save: %q, want %q", got, want)
	}
	var example string
	e.js(`document.querySelector("[data-dynamic-lapse] [data-formula-example]").textContent`, &example)
	if example != "" {
		t.Errorf("an example of numbers not typed: %q", example)
	}
	e.coldOpen(sensRoute("part", "", "lapse/dynamic"))
	if got := note(); got != want {
		t.Errorf("the note on open: %q, want %q", got, want)
	}
	e.screenshot("act464_note")
	for _, line := range []string{"fda", "ul"} {
		base, sens, err := act171Run(e, line, file)
		if err != nil {
			t.Fatal(err)
		}
		if moved := act171Moved(t, base, sens); len(moved) > 0 {
			t.Errorf("%s: %v moved", line, moved)
		}
	}

	// A guaranteed minimum alone: no choice of renewal rate is marked, and
	// the formula says whose rate it is.
	file = e.sensFile("floor", "")
	const crediting = "[id='field-account_value.crediting']"
	e.openSens("floor", "", file, "crediting")
	e.sensPick(crediting, "value")
	e.wait(`!!document.querySelector("` + crediting + ` [data-part=floor] .src")`)
	e.sensPick(crediting+" [data-part=floor]", "value")
	e.typeIn(crediting+" [data-part=floor] .num input", "0.015")
	var formula string
	e.js(`document.querySelector("`+crediting+` [data-crediting-formula]").textContent`, &formula)
	if !strings.Contains(formula, "Renewal rate = each product's own") {
		t.Errorf("the formula: %q", formula)
	}
	if got := e.segChosen(crediting, "Renewal rate is"); got != "" {
		t.Errorf("the renewal rate is marked %q", got)
	}
	e.typeIn(crediting+" .num[data-field='Renewal rate'] input", "0.04")
	e.js(`document.querySelector("`+crediting+` [data-crediting-formula]").textContent`, &formula)
	if !strings.Contains(formula, "Renewal rate = 4%") {
		t.Errorf("the formula, a rate typed: %q", formula)
	}
	e.noErrors("parts over none")
}

// An MVA typed on Every product over an FDA that has none: no choice is marked
// before it is made, a floor alone leaves the FDA as it is and the note says
// what is missing, and what the page then shows chosen is in the file and runs.
func TestEveryProductAddsMVA(t *testing.T) {
	const mva = "[id='field-account_value.contract.market_value_adjustment']"
	e := newEnvWith(t, linesOnly("fda", "ul"))
	file := e.sensFile("mva", "")
	e.openSens("mva", "", file, "features/mva")
	e.pickSwitch("mva", "on")
	e.sensPick(mva, "value")
	e.wait(`!!document.querySelector("` + mva + ` [data-mva-terms]")`)
	for _, group := range []string{"MVA formula", "After the period"} {
		if got := e.segChosen(mva, group); got != "" {
			t.Errorf("%s is marked %q before a choice", group, got)
		}
	}
	number := func(key, x string) {
		e.sensPick(mva+" [data-key="+key+"]", "value")
		e.typeIn(mva+" input[data-key="+key+"]", x)
	}
	number("floor", "-0.1")
	e.saveSens("a floor alone")
	var note string
	e.js(`document.getElementById("sens-note").textContent`, &note)
	if want := "Market value adjustment: a setting on Base is each product's own. Market value adjustment: not changed on fda, which has none; to add it, also give After the period, Market rate, MVA cap. A product that does not take an input is left alone (Market value adjustment: fda; not ul)."; note != want {
		t.Errorf("the note: %q, want %q", note, want)
	}
	e.screenshot("act464_mva_note")
	number("cap", "0.1")
	e.js(`(() => { const s = document.querySelector("`+mva+` select[data-key='market_rate.tenor']"); s.value = "5y"; s.dispatchEvent(new Event("change", { bubbles: true })); })()`, nil)
	e.segIn(mva, "After the period", "A new period starts")
	e.saveSens("the whole MVA")
	got := readText(t, file)
	for _, want := range []string{"renews: true", "tenor: 5y", "floor: -0.1", "cap: 0.1"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %s in\n%s", want, got)
		}
	}
	e.js(`document.getElementById("sens-note").textContent`, &note)
	if strings.Contains(note, "not changed") {
		t.Errorf("the note, every setting given: %q", note)
	}
	if base, sens, err := act171Run(e, "fda", file); err != nil || len(act171Moved(t, base, sens)) == 0 {
		t.Errorf("the MVA is not added: %v, or nothing moved", err)
	}
	e.coldOpen(sensRoute("mva", "", "features/mva"))
	e.saveSens("untouched")
	if again := readText(t, file); again != got {
		t.Errorf("an untouched save wrote\n%s", again)
	}
	e.noErrors("an MVA added")
}

// The same on an FIA and an ISWL, whose MVA is drawn as plain rows: Renews is
// marked only once it is chosen, and every setting the note asks for adds it.
func TestEveryProductAddsPlainMVA(t *testing.T) {
	for _, c := range []struct {
		line, section, key string
		numbers            [][2]string
		need               string
	}{
		{"fia", "features/mva", "fixed_indexed_annuity.contract.market_value_adjustment",
			[][2]string{{"floor", "-0.1"}, {"cap", "0.1"}, {"period_months", "60"}, {"reference_rate", "0.03"}}, "Period, Renews, Market rate, MVA cap, Reference rate"},
		{"iswl", "features/surrender", "interest_sensitive_whole_life.market_value_adjustment",
			[][2]string{{"floor", "-0.1"}, {"cap", "0.1"}}, "Renews, Market rate, MVA cap"},
	} {
		t.Run(c.line, func(t *testing.T) {
			mva := "[id='field-" + c.key + "']"
			e := newEnvWith(t, linesOnly(c.line))
			file := e.sensFile("mva", "")
			e.openSens("mva", "", file, c.section)
			e.pickSwitch("mva", "on")
			e.sensPick(mva, "value")
			e.wait(`!!document.querySelector("` + mva + ` [data-part=floor] .src")`)
			if got := e.segChosen(mva, "Renews"); got != "" {
				t.Errorf("Renews is marked %q before a choice", got)
			}
			note := func() (text string) {
				e.js(`document.getElementById("sens-note").textContent`, &text)
				return text
			}
			for i, n := range c.numbers {
				e.sensPick(mva+" [data-part="+n[0]+"]", "value")
				e.typeIn(mva+" [data-part="+n[0]+"] .num input", n[1])
				if i > 0 {
					continue
				}
				e.saveSens("a floor alone")
				if want := "not changed on " + c.line + ", which has none; to add it, also give " + c.need + "."; !strings.Contains(note(), want) {
					t.Errorf("the note: %q, want %q", note(), want)
				}
			}
			e.segIn(mva, "Market rate: source", "From scenarios")
			e.segIn(mva, "Renews", "Yes")
			e.saveSens("the whole MVA")
			got := readText(t, file)
			for _, want := range []string{"renews: true", "tenor: "} {
				if !strings.Contains(got, want) {
					t.Errorf("no %s in\n%s", want, got)
				}
			}
			for _, n := range c.numbers {
				if !strings.Contains(got, n[0]+": "+n[1]) {
					t.Errorf("no %s: %s in\n%s", n[0], n[1], got)
				}
			}
			if strings.Contains(note(), "not changed") {
				t.Errorf("the note, every setting given: %q", note())
			}
			if base, sens, err := act171Run(e, c.line, file); err != nil || len(act171Moved(t, base, sens)) == 0 {
				t.Errorf("the MVA is not added: %v, or nothing moved", err)
			}
			e.noErrors("an MVA added")
		})
	}
}
