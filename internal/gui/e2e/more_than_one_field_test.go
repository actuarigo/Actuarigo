//go:build e2e

package e2e

// Varies by… › More than one field… (app walk findings 147 and 30): the
// rules editor opens in place, the fields left to pick, on every input that
// offers it; choosing it and adding no rule changes nothing (nothing
// pending, a save writes nothing for the input); a save never drops an
// override the user did not remove nor writes an inherited value as the
// sensitivity's own; rules entered through it save, reopen and run as the
// same rules entered by choosing one field first do (varies.js varyWhole,
// openRules).

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// The fixture: an endowment with a loan rate and an accumulation rate of
// its own, a sensitivity over it naming a loan rate and a three-year
// scheduled premium (the accumulation rate the base's); a UL whose dynamic
// lapse is on, a sensitivity overriding it whole and one overriding one
// number; a preneed with a loan rate. Written by hand (block maps, 1.0):
// a value put back returns the file byte for byte all the same
// (savehistory.go). A part of a sensitivity's block equal to the base's is
// the base's (a save never writes it as the sensitivity's own), so the
// whole override's market rate differs from its base's.
const moreEndow = `format_version: 2
extends: endowment_par.yaml
basis_name: more_endowment
policy_loans:
  charged_rate: 0.07
dividends:
  option: accumulate
  accumulation_rate: 0.037
`

const moreEndowSens = `format_version: 2
extends: ../more_endow.yaml
basis_name: "more endowment named"
policy_loans:
  charged_rate: 0.071
premium:
  type: fixed_pct
  pct_of: face
  pct_by_policy_year: [0.05, 0.04, 0.03]
`

const moreULBase = `format_version: 2
extends: liability_assumptions_ul.yaml
basis_name: more_ul_dynamic_base
lapse:
  dynamic:
    market_rate: {tenor: 5y, scalar: 1.0, spread: -0.01}
    sensitivity: 10
    floor: 0.5
    cap: 3.0
`

const moreULSens = `format_version: 2
extends: ../more_ul.yaml
basis_name: "more ul dynamic"
lapse:
  dynamic:
    market_rate: {tenor: 5y, scalar: 1.0, spread: -0.015}
    sensitivity: 12
    floor: 0.4
    cap: 2.5
`

const moreULPart = `format_version: 2
extends: ../more_ul.yaml
basis_name: more ul partial
lapse:
  dynamic:
    sensitivity: 12
`

const morePreneed = `format_version: 2
extends: liability_assumptions.yaml
basis_name: more_preneed_loans
policy_loans:
  charged_rate: 0.06
`

// moreEnv is the fixture's model, open.
func moreEnv(t *testing.T) *env {
	t.Helper()
	parallel(t)
	bin := needChrome(t)
	dir := t.TempDir()
	td := filepath.Join(dir, "testdata")
	copyInputs(t, td, filepath.Join(dir, "tables"))
	completeFDAFixtures(t, td)
	completePreneedFixtures(t, td)
	completeFIAFixture(t, td)
	completeULFixtures(t, td)
	proj := strings.Replace(e2eProjection, "assumptions: liability_assumptions_endowment.yaml", "assumptions: more_endow.yaml", 1)
	proj = strings.Replace(proj, "{name: preneed, product: preneed, inforce: modelpoints.csv, inforce_layout: inforce/actuarigo_standard.yaml, assumptions: liability_assumptions.yaml,",
		"{name: preneed, product: preneed, inforce: modelpoints.csv, inforce_layout: inforce/actuarigo_standard.yaml, assumptions: more_preneed.yaml,", 1)
	proj = strings.Replace(proj, "assumptions: liability_assumptions_ul.yaml,", "assumptions: more_ul.yaml,", 1)
	w := func(name, text string) {
		if err := os.WriteFile(filepath.Join(td, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	w("more_endow.yaml", moreEndow)
	w("more_preneed.yaml", morePreneed)
	w("more_ul.yaml", moreULBase)
	w("sens/more_endow_named.yaml", moreEndowSens)
	w("sens/more_ul_dyn.yaml", moreULSens)
	w("sens/more_ul_part.yaml", moreULPart)
	sens, _ := os.ReadFile(filepath.Join(td, "sensitivities.yaml"))
	s := strings.Replace(string(sens), "sensitivities:\n", "sensitivities:\n  - name: endow_named\n    lines:\n      endowment: sens/more_endow_named.yaml\n"+
		"  - name: ul_dyn\n    lines:\n      ul: sens/more_ul_dyn.yaml\n  - name: ul_part\n    lines:\n      ul: sens/more_ul_part.yaml\n", 1)
	w("sensitivities.yaml", s)
	w("e2e_projection.yaml", proj)
	w("e2e_run.yaml", "projection: e2e_projection.yaml\nnonforfeiture: none\nfinancials: financials.yaml\nout: "+filepath.Join(dir, "out")+"\nsensitivities: sensitivities.yaml\n")
	return startEnvSetUp(t, bin, dir, nil, 8*time.Minute, nil)
}

// moreJS chooses Varies by… then More than one field… (or the picker's
// entry PICK) on the field FIELD (an expression giving its .num) and says
// what came of it: the rules editors drawn new (each marked
// data-more-editor), whether the page has changes to save, and Err when a
// step was not offered (Step names it: "varies", "more").
const moreJS = `(async () => {
	const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
	const until = async (f, ms = 3000) => { const end = Date.now() + ms; for (;;) { const x = f(); if (x || Date.now() > end) return x; await sleep(25); } };
	const closeAll = () => document.querySelectorAll(".kmenu").forEach((m) => { m.unplace && m.unplace(); m.remove(); });
	closeAll();
	document.querySelectorAll("[data-more-editor]").forEach((x) => x.removeAttribute("data-more-editor"));
	const n = FIELD;
	if (!n) return { err: "no such field", step: "field" };
	const src = n.querySelector(".src");
	if (!src || src.tagName !== "BUTTON" || src.disabled) return { err: "no source menu", step: "varies" };
	const before = new Set(document.querySelectorAll("#main .varies"));
	src.scrollIntoView({ block: "center" });
	src.click();
	const vb = await until(() => [...document.querySelectorAll(".kmenu:not(.kflyout) button")].find((b) => b.dataset.value === "more:Varies by…"), 1500);
	if (!vb || vb.disabled || vb.classList.contains("on")) { closeAll(); return { err: vb ? (vb.disabled ? "Varies by… disabled" : "varied already") : "no Varies by…", step: "varies" }; }
	vb.click();
	const pick = await until(() => document.querySelector(".kmenu[data-menu=varies-by] button[data-value=" + JSON.stringify(PICK) + "]"));
	if (!pick || pick.disabled) { closeAll(); return { err: "no " + PICK + " in the field picker", step: "more" }; }
	pick.click();
	await until(() => [...document.querySelectorAll("#main .varies")].some((v) => !before.has(v)), 2000);
	await sleep(150);
	const fresh = [...document.querySelectorAll("#main .varies")].filter((v) => !before.has(v));
	fresh.forEach((v) => v.setAttribute("data-more-editor", ""));
	return { editors: fresh.length, unsaved: !document.getElementById("unsaved").classList.contains("hidden"), menus: document.querySelectorAll(".kmenu").length };
})()`

type moreOut struct {
	Err, Step string
	Editors   int
	Unsaved   bool
	Menus     int
}

// more runs moreJS on the field at sel (a field's .num, or a row holding
// one) with the picker's entry pick ("more": More than one field…).
func (e *env) more(sel, pick string) moreOut {
	e.t.Helper()
	field := `(() => { const x = document.querySelector(` + jsString(sel) + `); return x && (x.matches(".num") ? x : x.querySelector(".num[data-source]")); })()`
	var o moreOut
	e.js(strings.ReplaceAll(strings.ReplaceAll(moreJS, "FIELD", field), "PICK", jsString(pick)), &o)
	return o
}

// ruleBoxJS finds the box a rate is typed in, in a rule's value cell: a
// crediting block's current rate (its first box is a number of months, which
// takes no rate), else the value's first number.
const ruleBoxJS = `((cell) => {
	const boxes = [...cell.querySelectorAll("input")].filter((x) => (x.type === "text" || !x.getAttribute("type")) && !x.disabled);
	return boxes.find((x) => /crediting\.stub$/.test(x.dataset.key || "")) || boxes[0];
})`

// rulesJS enters rules in the editor moreJS marked: the fields DIMS ticked
// (those not shown yet; null: two the file offers), ADD rules added, then
// each rule's conditions (CONDS: per rule, field: text; null: the first
// rule on both fields, the second on the first) and its value's first
// number (VALS: per rule, "" to leave it; ruleBoxJS). A select takes the text as its
// value, or the option at the index #n. Says the rules' count and the
// fields shown, or Err.
const rulesJS = `(async () => {
	const ruleBox = ` + ruleBoxJS + `;
	const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
	const add = ADD, vals = VALS;
	let dims = DIMS, conds = CONDS;
	const ed = () => {
		const m = document.querySelector("#main [data-more-editor]");
		if (m && m.isConnected) return m;
		// Drawn again by its page (a premium type switched): the rules editor
		// of the field now.
		const x = [...document.querySelectorAll("#main .varies")].find((v) => v.querySelector("table.rules"));
		if (x) x.setAttribute("data-more-editor", "");
		return x || null;
	};
	// The editor's head: its own, or drawn beside it under the field's
	// name (a crediting block's, an improvement's: headHost).
	const hd = () => { const v = ed(); const h = v && v.parentElement && v.parentElement.querySelector(":scope > .lbl .vary"); return h && h.querySelector(".varyby") ? h : v; };
	const shown = () => { const v = hd(); return v ? [...v.querySelectorAll(".varyby .chip[data-dim]")].map((c) => c.dataset.dim) : []; };
	if (!ed()) return { err: "no rules editor" };
	// No fields given: two the line's file offers (sex and issue age when
	// it offers them), the first rule on the first value of each, the
	// second on the second value of the first.
	if (dims === null) {
		const offered = [...hd().querySelectorAll(".vpanel input[data-dim]:not(:disabled)")].map((x) => x.dataset.dim);
		dims = ["sex", "issue_age"].every((d) => offered.includes(d)) ? ["sex", "issue_age"] : offered.slice(0, 2);
	}
	// A table view: every rule (more…).
	const moreLink = [...hd().querySelectorAll("button")].find((b) => b.textContent === "more…");
	if (moreLink) { moreLink.click(); await sleep(50); }
	// The fields ticked (again after a page drew the editor anew: a
	// premium's type switched at the first rule).
	const ensure = async () => {
		for (const d of dims) {
			if (shown().includes(d)) continue;
			const v = hd();
			if (!v.querySelector(".vpanel:not(.hidden)")) { v.querySelector(".varyby").click(); await sleep(30); }
			const box = hd().querySelector(".vpanel input[data-dim=" + JSON.stringify(d) + "]");
			if (!box || box.disabled) return "field " + d + " not offered";
			box.click();
			await sleep(50);
		}
		if (hd().querySelector(".vpanel:not(.hidden)")) { hd().querySelector(".varyby").click(); await sleep(30); }
		return "";
	};
	const bad = await ensure();
	if (bad) return { err: bad, offered: [...hd().querySelectorAll(".vpanel input[data-dim]:not(:disabled)")].map((x) => x.dataset.dim) };
	for (let i = 0; i < add; i++) {
		const b = [...ed().querySelectorAll("button")].find((x) => x.textContent === "+ rule");
		if (!b) return { err: "no + rule" };
		b.click();
		await sleep(80);
	}
	const set = (el, text) => {
		if (el.tagName === "SELECT") {
			const m = /^#(\d+)$/.exec(text);
			const opts = [...el.options].filter((o) => o.value);
			el.value = m ? (opts[Math.min(+m[1], opts.length - 1)] || {}).value || "" : text;
		} else {
			// A typed field's #n: an issue age band, a range's From, a value.
			const m = /^#(\d+)$/.exec(text);
			el.value = !m ? text : el.placeholder === "40-59" ? ["40-59", "60-80"][+m[1]] || "81-99" : el.dataset.from !== undefined ? String(+m[1] + 1) : "v" + m[1];
		}
		el.dispatchEvent(new Event("input", { bubbles: true }));
		el.dispatchEvent(new Event("change", { bubbles: true }));
	};
	const rows = () => [...ed().querySelectorAll("table.rules > tr, table.rules > tbody > tr")].slice(1);
	const bad2 = await ensure();
	if (bad2) return { err: bad2 };
	if (conds === null) conds = dims.length ? [Object.fromEntries(dims.map((d) => [d, "#0"])), { [dims[0]]: "#1" }] : [];
	for (let i = 0; i < conds.length; i++) {
		for (const [d, text] of Object.entries(conds[i] || {})) {
			const at = shown().indexOf(d);
			const r = rows()[i];
			if (at < 0 || !r) return { err: "no cell for rule " + i + " " + d, shown: shown(), rules: rows().length };
			const el = r.children[at].querySelector("select, input");
			set(el, text);
			await sleep(40);
		}
	}
	for (let i = 0; i < vals.length; i++) {
		if (!vals[i]) continue;
		const r = rows()[i];
		const cell = r && r.children[shown().length];
		const el = cell && ruleBox(cell);
		if (!el) continue; // a value with no number to type (a choice): left as it was
		el.focus();
		set(el, vals[i]);
		el.blur();
		await sleep(60);
	}
	await sleep(150);
	return { rules: rows().length, shown: shown(), unsaved: !document.getElementById("unsaved").classList.contains("hidden") };
})()`

type rulesOut struct {
	Err     string
	Rules   int
	Shown   []string
	Offered []string
	Unsaved bool
}

// rules runs rulesJS (dims or conds nil: rulesJS's own choice).
func (e *env) rules(dims []string, add int, conds []map[string]string, vals []string) rulesOut {
	e.t.Helper()
	j := func(x any) string { b, _ := json.Marshal(x); return string(b) }
	if vals == nil {
		vals = []string{}
	}
	js := strings.NewReplacer("DIMS", j(dims), "ADD", j(add), "CONDS", j(conds), "VALS", j(vals)).Replace(rulesJS)
	var o rulesOut
	e.js(js, &o)
	return o
}

// moreCase is an input of the findings: its page, its field, the file its
// page saves.
type moreCase struct{ name, route, sel, file string }

const moreDyn = `[data-dynamic-lapse] [data-dyn='%s']`

var moreCases = func() []moreCase {
	acc := `[data-rate="dividends.accumulation_rate"] [data-rate-part=rate]`
	cs := []moreCase{
		{"147 UL sensitivity › Dynamic lapse › Sensitivity", "/sensitivity/ul_dyn/product/ul/lapse/dynamic", strings.Replace(moreDyn, "%s", "sensitivity", 1), "sens/more_ul_dyn.yaml"},
		{"147 UL sensitivity (one number overridden) › Dynamic lapse › Sensitivity", "/sensitivity/ul_part/product/ul/lapse/dynamic", strings.Replace(moreDyn, "%s", "sensitivity", 1), "sens/more_ul_part.yaml"},
		{"30 Endowment sensitivity › Accumulation rate", "/sensitivity/endow_named/product/endowment/dividends/option", acc, "sens/more_endow_named.yaml"},
		{"30 Endowment sensitivity › Loan rate charged", "/sensitivity/endow_named/product/endowment/loans", "[data-loan-rate]", "sens/more_endow_named.yaml"},
		{"30 Endowment sensitivity › Scheduled premium (a three-year table)", "/sensitivity/endow_named/product/endowment/premiums", "[data-scheduled-premium]", "sens/more_endow_named.yaml"},
		{"30 Preneed › Scheduled premium (In-force)", "/product/preneed/premiums", "[data-scheduled-premium]", "more_preneed.yaml"},
		{"30 Preneed › Loan rate charged", "/product/preneed/loans", "[data-loan-rate]", "more_preneed.yaml"},
	}
	for _, k := range []string{"scalar", "spread", "sensitivity", "floor", "cap"} {
		cs = append(cs, moreCase{"30 UL › Dynamic lapse › " + k, "/product/ul/lapse/dynamic", strings.Replace(moreDyn, "%s", k, 1), "more_ul.yaml"})
	}
	return cs
}()

// moreOpen opens route afresh (a reload: nothing of the last case kept).
func (e *env) moreOpen(route, sel string) {
	e.t.Helper()
	e.open(route)
	e.reload()
	e.wait(`!!document.querySelector(` + jsString(sel+" .src") + `)`)
}

// Findings 147 and 30, decision 1 and 2: More than one field… opens the
// rules editor in place on each input the findings name, nothing pending;
// Save then writes nothing (every file of the model as it was), and the
// page reopens as it was.
func TestMoreThanOneFieldOpensRules(t *testing.T) {
	e := moreEnv(t)
	for _, c := range moreCases {
		before := moreFiles(e.td)
		e.moreOpen(c.route, c.sel)
		was := e.moreShown(c.sel)
		o := e.more(c.sel, "more")
		if o.Err != "" {
			t.Errorf("%s: %s", c.name, o.Err)
			continue
		}
		if o.Editors != 1 || o.Menus != 0 {
			t.Errorf("%s: More than one field… opened %d rules editors (want 1; menus left open %d)", c.name, o.Editors, o.Menus)
		}
		if o.Unsaved {
			t.Errorf("%s: More than one field… with no rule added left changes to save", c.name)
		}
		var saved bool
		e.js(saveClick, &saved)
		if d := moreChanged(before, moreFiles(e.td)); d != "" {
			t.Errorf("%s: Save after More than one field… with no rule wrote %s", c.name, d)
		}
		e.moreOpen(c.route, c.sel)
		if now := e.moreShown(c.sel); now != was {
			t.Errorf("%s: reopened as %q, was %q", c.name, now, was)
		}
	}
}

// A band picked first (Issue age): the rules editor by issue age, nothing
// pending, a save writing nothing (the same opening).
func TestMoreBandOpensRules(t *testing.T) {
	e := moreEnv(t)
	for _, c := range []moreCase{moreCases[0], moreCases[3], moreCases[6]} {
		before := moreFiles(e.td)
		e.moreOpen(c.route, c.sel)
		o := e.more(c.sel, "dim:issue_age")
		if o.Err != "" || o.Editors != 1 || o.Unsaved {
			t.Errorf("%s: Issue age picked first: %+v (want one rules editor, nothing to save)", c.name, o)
		}
		var rows int
		e.js(`document.querySelectorAll("#main [data-more-editor] table.rules [data-from], #main [data-more-editor] table.rules input[placeholder='40-59']").length`, &rows)
		if rows == 0 {
			t.Errorf("%s: Issue age picked first: no issue age to type", c.name)
		}
		var saved bool
		e.js(saveClick, &saved)
		if d := moreChanged(before, moreFiles(e.td)); d != "" {
			t.Errorf("%s: Save after Issue age with no row typed wrote %s", c.name, d)
		}
	}
}

// Decision 3 on 147 and 30: More than one field… then Save keeps the
// sensitivity's dynamic lapse override as it was, and writes nothing of
// the accumulation rate (the base's) into the sensitivity; a rule added
// and taken away again leaves the file as it was too.
func TestMoreThanOneFieldKeepsOverrides(t *testing.T) {
	e := moreEnv(t)
	for _, c := range []moreCase{moreCases[0], moreCases[1], moreCases[2]} {
		e.moreOpen(c.route, c.sel)
		e.more(c.sel, "more")
		var saved bool
		e.js(saveClick, &saved)
		got := e.readFile(c.file)
		switch {
		case strings.Contains(c.file, "ul_dyn") && got != moreULSens,
			strings.Contains(c.file, "ul_part") && got != moreULPart:
			t.Errorf("%s: the dynamic lapse override after Save:\n%s", c.name, got)
		case strings.Contains(c.file, "endow") && (got != moreEndowSens || strings.Contains(got, "accumulation")):
			t.Errorf("%s: the sensitivity's file after Save:\n%s", c.name, got)
		}
		// A rule added, then taken away.
		e.moreOpen(c.route, c.sel)
		e.more(c.sel, "more")
		if r := e.rules([]string{}, 1, []map[string]string{}, nil); r.Err != "" || r.Rules != 2 {
			t.Errorf("%s: + rule: %+v", c.name, r)
		}
		e.js(`(async () => { const b = [...document.querySelectorAll("#main [data-more-editor] button[aria-label='remove rule']")].pop(); b.click(); await new Promise((r) => setTimeout(r, 200)); return true; })()`, nil)
		e.js(saveClick, &saved)
		if now := e.readFile(c.file); now != got {
			t.Errorf("%s: a rule added and removed, then Save:\n%s", c.name, now)
		}
	}
}

// Decision 4 (c): rules over sex and issue age entered through More than
// one field… save, reopen and run, and give the projection the same rules
// entered by choosing Sex first give, on a UL sensitivity's dynamic lapse
// and an endowment sensitivity's accumulation rate.
func TestMoreThanOneFieldRulesRun(t *testing.T) {
	e := moreEnv(t)
	type rc struct {
		c        moreCase
		line     string
		assumpts string // the line's assumptions as the projection names them
		x, y     string
	}
	for _, r := range []rc{
		{moreCases[0], "ul", "assumptions: more_ul.yaml,", "-0.02", "0.01"},
		{moreCases[2], "endowment", "assumptions: more_endow.yaml,", "0.051", "0.02"},
	} {
		orig := e.readFile(r.c.file)
		enter := func(pick string) string {
			e.moreOpen(r.c.route, r.c.sel)
			if o := e.more(r.c.sel, pick); o.Err != "" || o.Editors != 1 {
				t.Fatalf("%s: %s: %+v", r.c.name, pick, o)
			}
			add := 2
			if pick != "more" {
				add = 1 // a rule per sex in the file already
			}
			got := e.rules([]string{"sex", "issue_age"}, add,
				[]map[string]string{{"sex": "#0", "issue_age": "40-59"}, {"sex": "#1"}}, []string{r.x, r.y})
			if got.Err != "" || got.Rules != 3 || !got.Unsaved {
				t.Fatalf("%s: %s: rules %+v", r.c.name, pick, got)
			}
			var saved bool
			e.js(saveClick, &saved)
			if !saved {
				t.Fatalf("%s: %s: not saved", r.c.name, pick)
			}
			text := e.readFile(r.c.file)
			// Reopened: the rules, varied by both fields.
			e.open(r.c.route)
			e.reload()
			e.wait(`!!document.querySelector("#main .varies")`)
			var dims []string
			e.js(`[...document.querySelectorAll("#main .varies .varyby .chip[data-dim], #main [data-varied] [data-dim]")].map((c) => c.dataset.dim)`, &dims)
			if !strings.Contains(strings.Join(dims, ","), "sex") || !strings.Contains(strings.Join(dims, ","), "issue_age") {
				t.Errorf("%s: %s: reopened varying by %v", r.c.name, pick, dims)
			}
			os.WriteFile(filepath.Join(e.td, r.c.file), []byte(orig), 0o644)
			return text
		}
		viaMore := enter("more")
		viaSex := enter("dim:sex")
		if viaMore != viaSex {
			t.Errorf("%s: the rules through More than one field…:\n%s\nthrough Sex first:\n%s", r.c.name, viaMore, viaSex)
		}
		if !strings.Contains(viaMore, "issue_age") || !strings.Contains(viaMore, "sex") {
			t.Errorf("%s: no rules over sex and issue age saved:\n%s", r.c.name, viaMore)
		}
		run := func(text string) map[string]string {
			os.WriteFile(filepath.Join(e.td, r.c.file), []byte(text), 0o644)
			return e.moreRun(r.line, r.assumpts, r.c.file)
		}
		a, b, base := run(viaMore), run(viaSex), run(orig)
		os.WriteFile(filepath.Join(e.td, r.c.file), []byte(orig), 0o644)
		if len(a) == 0 {
			t.Fatalf("%s: the run wrote nothing", r.c.name)
		}
		same, moved := true, false
		for k, v := range a {
			if b[k] != v {
				same = false
				t.Errorf("%s: %s differs between the two ways of entering the rules", r.c.name, k)
			}
			if base[k] != v {
				moved = true
			}
		}
		if same && !moved {
			t.Errorf("%s: the rules did not reach the projection (every output as without them)", r.c.name)
		}
	}
}

// moreRun runs line alone with the sensitivity's file as its assumptions
// (it extends the line's own), and gives each output file's text.
func (e *env) moreRun(line, assumpts, file string) map[string]string {
	e.t.Helper()
	var spec string
	for _, l := range strings.Split(e.readFile("e2e_projection.yaml"), "\n") {
		if strings.Contains(l, "{name: "+line+",") {
			spec = strings.Replace(l, assumpts, "assumptions: "+file+",", 1)
		}
	}
	proj := e.readFile("e2e_projection.yaml")
	head := proj[:strings.Index(proj, "lines_of_business:")]
	p := filepath.Join(e.td, "more_run_"+line+".yaml")
	if err := os.WriteFile(p, []byte(head+"lines_of_business:\n"+spec+"\n"), 0o644); err != nil {
		e.t.Fatal(err)
	}
	out, err := os.MkdirTemp(e.t.TempDir(), "run")
	if err != nil {
		e.t.Fatal(err)
	}
	if err := runner.Run(context.Background(), runner.Options{Projection: p, Nonforfeiture: "none", Financials: "none", Out: out, Workers: 2, Batch: 100}); err != nil {
		e.t.Fatalf("run %s on %s: %v", line, file, err)
	}
	got := map[string]string{}
	filepath.Walk(out, func(path string, info os.FileInfo, err error) error {
		// (run_inputs.csv records the inputs' times: not an output.)
		if err != nil || info.IsDir() || !strings.HasSuffix(path, ".csv") || info.Name() == "run_inputs.csv" {
			return nil
		}
		raw, _ := os.ReadFile(path)
		rel, _ := filepath.Rel(out, path)
		got[rel] = string(raw)
		return nil
	})
	os.Remove(p)
	return got
}

// Finding 14 (Whole life › Mortality › Improvement, the same widget on
// every life product): Issue age band picked first under Improves by opens
// the rules by issue age, a band and a rate typed save as rules.
func TestMoreImprovementBandFirst(t *testing.T) {
	e := moreEnv(t)
	route := "/product/preneed/mortality"
	e.open(route)
	e.wait(`!!document.querySelector("[data-improvement-type]")`)
	// Generational, when not on yet.
	e.js(`(async () => { const r = document.querySelector("[data-improvement-type] label[data-value=generational]"); if (r && document.querySelector("[data-improvement-type]").dataset.improvementType !== "generational") { r.click(); await new Promise((x) => setTimeout(x, 400)); } return true; })()`, nil)
	var saved bool
	e.js(saveClick, &saved)
	e.moreOpen(route, "[data-part=rate], [data-part=scale]")
	file := e.lineFile("preneed")
	before := e.readFile(file)
	o := e.more("[data-part=rate], [data-part=scale]", "dim:issue_age")
	if o.Err != "" || o.Editors != 1 || o.Unsaved {
		t.Fatalf("Improves by › Varies by… › Issue age: %+v (want the rules by issue age, nothing to save)", o)
	}
	var cell bool
	e.js(`(() => { const i = document.querySelector("#main [data-more-editor] table.rules input[placeholder='40-59'], #main [data-more-editor] table.rules [data-from]"); if (!i) return false; i.value = "40-59"; i.dispatchEvent(new Event("input", { bubbles: true })); return true; })()`, &cell)
	if !cell {
		t.Fatal("no issue age to type after Issue age band")
	}
	e.js(`(() => { const r = document.querySelector("#main [data-more-editor] table.rules tr:nth-child(2) td:nth-child(2) input[type=text], #main [data-more-editor] table.rules tr:nth-child(2) td:nth-child(2) input:not([type])"); if (!r) return false; r.value = "0.007"; r.dispatchEvent(new Event("input", { bubbles: true })); r.dispatchEvent(new Event("change", { bubbles: true })); return true; })()`, nil)
	e.js(saveClick, &saved)
	after := e.readFile(file)
	if after == before || !strings.Contains(after, "issue_age") {
		t.Errorf("Issue age band and a rate typed, then Save: the file\n%s", after)
	}
}

// lineFile is the assumptions file of line (relative to td).
func (e *env) lineFile(line string) string {
	for _, l := range strings.Split(e.readFile("e2e_projection.yaml"), "\n") {
		if strings.Contains(l, "{name: "+line+",") {
			_, a, _ := strings.Cut(l, "assumptions: ")
			a, _, _ = strings.Cut(a, ",")
			return strings.TrimSuffix(strings.TrimSpace(a), "}")
		}
	}
	e.t.Fatalf("no line %s", line)
	return ""
}

// moreShown is a field's source and what it shows.
func (e *env) moreShown(sel string) string {
	var s string
	e.js(`(() => { const b = document.querySelector(`+jsString(sel)+`); if (!b) return "(gone)"; const n = b.matches(".num") ? b : b.querySelector(".num") || b; const src = (n.querySelector(".src") || {}).textContent || ""; const i = n.querySelector("input"); const t = n.querySelector(".txt, .val"); return src.trim() + " | " + (i ? i.value : t ? t.textContent : ""); })()`, &s)
	return s
}

// moreFiles is every YAML and CSV file of the model (relative path: its
// size and time; the text read when they differ).
func moreFiles(dir string) map[string]string {
	out := map[string]string{}
	filepath.Walk(dir, func(p string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() || !(strings.HasSuffix(p, ".yaml") || strings.HasSuffix(p, ".csv")) {
			return nil
		}
		r, _ := filepath.Rel(dir, p)
		raw, _ := os.ReadFile(p)
		out[r] = string(raw)
		return nil
	})
	return out
}

// moreChanged names the files that differ ("" none).
func moreChanged(a, b map[string]string) string {
	var d []string
	for k, v := range b {
		if w, ok := a[k]; !ok {
			d = append(d, k+" (new)")
		} else if w != v {
			d = append(d, k+":\n"+v)
		}
	}
	for k := range a {
		if _, ok := b[k]; !ok {
			d = append(d, k+" (gone)")
		}
	}
	return strings.Join(d, "\n")
}

// foldJS puts rules back to one value through the page: in the rules
// editor that varies by DIMS, each rule (or row) removed but the last,
// the value for everyone else (the value the field had), so the rules
// fold to it. Says how many it removed.
const foldJS = `(async () => {
	const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
	const dims = DIMS;
	// The editor varying by every field of DIMS, marked: a rule removed
	// can take a field's column with it.
	const b = [...document.querySelectorAll("#main .varyby")].find((x) => dims.every((d) => x.querySelector('.chip[data-dim="' + d + '"]')));
	const v0 = b && (b.closest(".varies") || (b.closest(".row") && b.closest(".row").querySelector(".varies")));
	if (v0) v0.setAttribute("data-more-fold", "");
	const ed = () => document.querySelector("#main [data-more-fold]");
	let n = 0;
	for (let i = 0; i < 12; i++) {
		const v = ed();
		const x = v && v.querySelector("button[aria-label='remove rule'], button[aria-label='remove row']");
		if (!x) break;
		x.click();
		n++;
		await sleep(150);
	}
	await sleep(200);
	return n;
})()`

// fold runs foldJS over dims.
func (e *env) fold(dims []string) int {
	e.t.Helper()
	b, _ := json.Marshal(dims)
	var n int
	e.js(strings.Replace(foldJS, "DIMS", string(b), 1), &n)
	return n
}

// morePick chooses the entry whose value is value ("base", "default",
// "value", "inforce:<column>") on the field at expr (its .num).
func (e *env) morePick(expr, value string) bool {
	e.t.Helper()
	var ok bool
	e.js(`(async () => {
		const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
		const n = `+expr+`;
		const src = n && n.querySelector(".src");
		if (!src || src.disabled) return false;
		src.click();
		const want = `+jsString(value)+`;
		for (let i = 0; i < 40; i++) {
			await sleep(30);
			let b = [...document.querySelectorAll(".kmenu button")].find((x) => x.dataset.value === want);
			if (!b && want.startsWith("inforce:")) {
				const sub = [...document.querySelectorAll(".kmenu button.kmsub")].find((x) => (x.querySelector(".kml") || {}).textContent === "In-force column");
				if (sub && !sub.disabled && sub.getAttribute("aria-expanded") !== "true") sub.click();
			}
			if (b && !b.disabled) { b.click(); await sleep(250); return true; }
		}
		document.querySelectorAll(".kmenu").forEach((m) => m.remove());
		return false;
	})()`, &ok)
	return ok
}

// moreFieldState is a field's source word, its text (or its box's) and
// whether the file takes it from its base (grayed, not in a sensitivity).
func (e *env) moreFieldState(expr string) (src, text string, inh bool) {
	e.t.Helper()
	var s struct {
		Src, Text string
		Inh       bool
	}
	e.js(`(() => { const n = `+expr+`; if (!n) return { Src: "(gone)", Text: "" }; const i = n.querySelector("input"); const t = n.querySelector(".txt, .val, .sbase");
		return { Src: ((n.querySelector(".src") || {}).textContent || "").replace("▾", "").trim(), Text: i ? i.value : t ? t.textContent.trim() : "", Inh: n.classList.contains("inh") }; })()`, &s)
	return s.Src, s.Text, s.Inh
}

// moreRestore puts the field at expr (on route, varied by dims) back
// through the page, as a user would, until back (the model's files as
// they were): its rules removed down to the value for everyone else
// (foldJS), Save; the source it had (src, text) picked again from its
// menu (Base, Default, In-force column, Value and the number typed), Save.
// Says what it did.
func (e *env) moreRestore(route, expr string, dims []string, src, text string, back func() bool) string {
	e.t.Helper()
	reopen := func(sel string) {
		e.open(route)
		e.reload()
		e.wait(`!!document.querySelector(` + jsString(sel) + `)`)
	}
	reopen("#main .varies, #main [data-varied]")
	n := e.fold(dims)
	var saved bool
	e.js(saveClick, &saved)
	did := fmt.Sprintf("%d rules removed, saved %v", n, saved)
	if back() {
		return did
	}
	reopen("#main .num[data-source], #main .varies")
	now, nowText, _ := e.moreFieldState(expr)
	if pick := map[string]string{"Base": "base", "Default": "default", "Value": "value", "In-force": "inforce:" + text}[src]; pick != "" && now != "(gone)" &&
		(now != src || src == "Value" && nowText != text) {
		if now == src || e.morePick(expr, pick) {
			if now != src && pick == "inforce:modal_premium" && e.sharedFormatAsked() {
				e.keepSharedPremiumFormat()
			}
			if src == "Value" {
				e.js(`(() => { const n = `+expr+`; const i = n && n.querySelector("input"); if (!i) return false; i.focus(); i.value = `+jsString(text)+`; i.dispatchEvent(new Event("input", { bubbles: true })); i.dispatchEvent(new Event("change", { bubbles: true })); i.blur(); return true; })()`, nil)
			}
			e.js(saveClick, &saved)
			did += fmt.Sprintf("; %s picked again, saved %v", pick, saved)
			if back() {
				return did
			}
		} else {
			did += fmt.Sprintf("; %s not offered (the field shows %s %q)", pick, now, nowText)
		}
	}
	return did
}

// Decision 4 and (b) on the findings' inputs: three rules over two fields
// entered through More than one field…, saved, reopened, then put back
// through the page (moreRestore): every file of the model byte for byte
// as the page wrote it opened and saved untouched.
func TestMoreThanOneFieldRestores(t *testing.T) {
	e := moreEnv(t)
	for _, c := range moreCases {
		// The original: the file as the page writes it opened and saved
		// untouched (the every-field replay's canonical, through the page).
		e.moreOpen(c.route, c.sel)
		path := filepath.Join(e.td, c.file)
		if msg := e.saveDocument(path); msg != "" {
			t.Fatalf("%s untouched: %s", c.name, msg)
		}
		before := moreFiles(e.td)
		e.moreOpen(c.route, c.sel)
		expr := `(() => { const x = document.querySelector(` + jsString(c.sel) + `); return x && (x.matches(".num") ? x : x.querySelector(".num[data-source]")); })()`
		src, text, _ := e.moreFieldState(expr)
		if o := e.more(c.sel, "more"); o.Err != "" || o.Editors != 1 {
			t.Errorf("%s: %+v", c.name, o)
			continue
		}
		values := []string{"0.0123", "0.0456"}
		// Moving from an in-force amount to a share leaves no share for
		// everyone else. An empty fallback makes the whole file unloadable.
		if c.route == "/product/preneed/premiums" {
			values = append(values, "0.0234")
		}
		r := e.rules(nil, 2, nil, values)
		if r.Err != "" || r.Rules != 3 {
			t.Fatalf("%s: three rules: %+v", c.name, r)
		}
		if msg := e.saveDocument(path); msg != "" {
			t.Fatalf("%s: %s", c.name, msg)
		}
		if moreChanged(before, moreFiles(e.td)) == "" {
			t.Fatalf("%s: no change after save", c.name)
		}
		if len(values) == 3 && !strings.Contains(e.readFile(c.file), "value: [0.0234]") {
			t.Fatal("the premium fallback was not saved")
		}
		did := e.moreRestore(c.route, expr, r.Shown, src, text, func() bool { return moreChanged(before, moreFiles(e.td)) == "" })
		if d := moreChanged(before, moreFiles(e.td)); d != "" {
			t.Errorf("%s: put back through the page (%s, from %s %q): %s", c.name, did, src, text, d)
			for k, v := range before {
				os.WriteFile(filepath.Join(e.td, k), []byte(v), 0o644)
			}
		}
	}
}
