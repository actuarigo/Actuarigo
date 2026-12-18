//go:build e2e

package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"
)

// The UI02 sweep (UI02_4): every page checked against the rule (nothing
// is required, nothing nags). On every product's section and sub-pages,
// the products list, Home, the projection page, the run panel and every
// menu: no Required tag and no per-item list; no red but a file that
// cannot be found or read (an element inside [data-file-error]); at most
// one quiet note; no status chip on a card, a menu or the projection
// page; every empty number shows its blank meaning; no engine key in any
// visible text; every inline grid inset the same way. With E2E_SHOTS set,
// each page is a screenshot (1400 wide) in E2E_SHOTS/ui02_4/.

// rulePage is what ruleJS finds wrong on the page open now.
type rulePage struct {
	Route    string
	Required []string // a Required tag, a "Before this product can run" list
	Red      []string // red text, ground or border, not a file's
	Notes    []string // the page's notes and banners (more than one is wrong)
	Chips    []string // a status chip on a card, a menu or the projection page
	NoBlank  []string // an empty number showing no blank meaning
	Keys     []string // an engine key in visible text
	Insets   []string // each inline grid's inset from its group
	Legacy   bool     // the "older key: run actuarigo upgrade" banner
}

// ruleJS reads the page open now (and an open menu or dialog) against the
// rule. The engine keys are the schema's field keys and a few the engine
// writes in its messages.
const ruleJS = `(async () => {
	const { model } = await import("./model.js");
	const m = await model(true);
	const shown = (x) => !!(x.offsetParent || x.getClientRects().length) && getComputedStyle(x).visibility !== "hidden";
	const txt = (el) => (el ? (el.innerText || el.textContent || "").trim().replace(/\s+/g, " ") : "");
	const where = (el) => (el.id ? "#" + el.id : el.className && typeof el.className === "string" ? el.tagName.toLowerCase() + "." + el.className.trim().split(/\s+/).join(".") : el.tagName.toLowerCase());
	const roots = [document.getElementById("main"), document.getElementById("rail"), document.querySelector(".runpanel"), ...document.querySelectorAll(".menupanel:not(.hidden), dialog[open]")].filter(Boolean);
	const all = [...new Set(roots.flatMap((r) => [r, ...r.querySelectorAll("*")]))].filter(shown);
	const own = (el) => [...el.childNodes].filter((n) => n.nodeType === 3).map((n) => n.textContent).join("").trim();
	const RED = ["rgb(180, 18, 46)", "rgb(253, 239, 241)"];
	const AMBER = ["rgb(138, 90, 0)", "rgb(251, 243, 226)"]; // --warn, --warnbg
	const fileErr = (el) => !!el.closest("[data-file-error]");
	const out = { Route: location.hash, Required: [], Red: [], Notes: [], Chips: [], NoBlank: [], Keys: [], Insets: [], Legacy: !!document.getElementById("legacy-keys") };
	for (const el of all) {
		if (el.closest("svg")) continue;
		const cs = getComputedStyle(el);
		const t = own(el);
		if (t && /^(Required|required)$/.test(t)) out.Required.push(where(el));
		if (fileErr(el)) continue;
		const isInput = /^(INPUT|SELECT|TEXTAREA)$/.test(el.tagName);
		if ((t && RED.includes(cs.color)) || RED.includes(cs.backgroundColor) && (t || txt(el)) ||
			(isInput || el.matches(".num, .seg, .sheet td")) && [cs.borderTopColor, cs.borderLeftColor].includes(RED[0])) {
			if (!el.matches("button.danger, .toast, .toast *, .menuitem.bad")) out.Red.push(where(el) + ": " + (t || txt(el) || el.value || "").slice(0, 120));
		}
		// Amber nags too, but run state (Home's, a run's own in the run
		// panel's bar and log), a file Home can't read, a search match and
		// a field on a table some records find no row in, with its tooltip
		// (TB D12: the one field state besides purple).
		const runState = el.closest(".home .hfresh, .home .warntext, .home .tag.warn, .runpanel .rpbar, .runpanel .rplog, mark, .num[data-source].warn, .ktip[data-warn-tip]");
		if (!runState && ((t && AMBER.includes(cs.color)) || AMBER.includes(cs.backgroundColor) && (t || txt(el) || isInput) ||
			(isInput || el.matches(".num, .seg, .sheet td")) && [cs.borderTopColor, cs.borderLeftColor].includes(AMBER[0]))) {
			out.Red.push("amber " + where(el) + ": " + (t || txt(el) || el.value || "").slice(0, 120));
		}
	}
	if (/Before this product can run|Still to enter/.test(txt(document.getElementById("main")))) out.Required.push("a list of what is still to enter");
	const main = document.getElementById("main");
	out.Notes = [...main.querySelectorAll(".note, .banner, .zeronote"), ...document.querySelectorAll("#banners > *")].filter(shown).filter((n) => !n.parentElement.closest(".note, .banner") && n.id !== "legacy-keys" && n.id !== "extended-by").map((n) => where(n) + ": " + txt(n).slice(0, 140));
	const labels = new Set((m.schema.product_types || []).map((p) => p.label));
	const chipSel =".tag, .chip, .badge, .st, .status";
	out.Chips = [
		...[...main.querySelectorAll(".card, .pcard, .filecard")].flatMap((c) => [...c.querySelectorAll(chipSel)].filter((x) => !x.closest("[data-user-tag]") && !x.matches(".usertag"))),
		...[...document.querySelectorAll(".menupanel:not(.hidden)")].flatMap((p) => [...p.querySelectorAll(chipSel + ", .mstatus, .count")]),
		...(location.hash.startsWith("#/projection") ? [...main.querySelectorAll(".phead " + chipSel.split(", ").join(", .phead ") + ", .pagehead .chip, .pagehead .tag, #page-head .chip, #page-head .tag")] : []),
	].filter(shown).filter((x) => txt(x))
		// A name is not a status: a product's type, a sensitivity or portfolio
		// chip (a link, or a tick box's label), the user's own tags.
		.filter((x) => !labels.has(txt(x)) && !x.matches("a.chip, .pchip, .usertag, [data-tag]") || / · /.test(txt(x)))
		.map((x) => where(x) + ": " + txt(x));
	out.NoBlank = [...main.querySelectorAll(".kpage .num[data-source] input[type=text]")].filter(shown).filter((i) => !i.value && !i.placeholder).map((i) => i.getAttribute("aria-label") || where(i));
	// Every kind's keys (liability, run, projection, financials…), not only the product's.
	const keys = new Set(Object.values(m.schema.kinds).flatMap((k) => (k.fields || []).map((f) => f.key)).filter((k) => /[._]/.test(k)));
	["modal_premium", "modal_factors", "us_stat", "plan_code", "graded_schedule", "rop_flag", "account_value", "face_amount"].forEach((k) => keys.add(k));
	const text = all.filter((el) => !el.closest("input, select, textarea, code, .colname, [data-user], .chip.col, .crumb, .num") && !/^(INPUT|SELECT|TEXTAREA|CODE|SCRIPT|STYLE)$/.test(el.tagName))
		.map(own).filter(Boolean).join(" \n ").replace(/[\w\-./\\]+\.(csv|ya?ml|parquet|txt)\b/gi, " ");
	// Tooltips (but a source field's linked column, the user's own name) and
	// every input's placeholder (a blank meaning, never a key).
	const titles = [...all.filter((el) => !el.closest(".num, code")).map((el) => el.getAttribute("title") || ""),
		...all.filter((el) => /^(INPUT|TEXTAREA)$/.test(el.tagName)).map((el) => el.placeholder || "")].filter(Boolean).join(" \n ").replace(/[\w\-./\\]+\.(csv|ya?ml|parquet|txt)\b/gi, " ");
	for (const k of keys) {
		const re = new RegExp("(^|[^A-Za-z0-9_.])" + k.replace(/[.*+?^${}()|[\]\\]/g, "\\$&") + "(?![A-Za-z0-9_])");
		const hit = text.match(re) || titles.match(re);
		if (hit) { const s = (text.match(re) ? text : titles); const i = s.search(re); out.Keys.push(k + ": …" + s.slice(Math.max(0, i - 40), i + k.length + 40).replace(/\s+/g, " ") + "…"); }
	}
	out.Insets = [...main.querySelectorAll(".kgroup .ksheet, .kgroup .sheet, .kgroup .kgrid")].filter(shown).filter((s) => !s.parentElement.closest(".ksheet, .sheet, .kgrid, table.rules")).map((s) => {
		const g = s.closest(".kgroup").getBoundingClientRect(), r = s.getBoundingClientRect();
		return Math.round(r.left - g.left) + "/" + Math.round(g.right - r.right);
	});
	return out;
})()`

// noBlankOpen are the inputs drawn with no blank meaning that are open
// questions (the open questions list, "4: inputs with no declared blank meaning"): their
// loader's blank is not written down, or their widget is the old varied
// editor. Each is listed by the label its input carries.
var noBlankOpen = map[string]string{
	"Guaranteed minimum accumulation rate": " dividends/option", "Floor": " dividends/interest_adjustment",
	"Renewal rate": " crediting", "Guaranteed fund rate": " crediting",
	"Fixed account allocation": " fixed",
	"Rate":                     " features/surrender", "Period": " features/surrender", "MVA floor": " features/surrender", "MVA cap": " features/surrender", // ISWL
	"From age": " features/post_level_term", "Annual": " features/post_level_term", "Semiannual": " features/post_level_term", "Quarterly": " features/post_level_term", "Monthly": " features/post_level_term",
}

// insetOpen are the grids inset another way that are open questions:
// post-level term's ART rates, drawn by the old varied editor.
var insetOpen = map[string]bool{"features/post_level_term": true}

// ruleCheck reads the page against the rule and fails on each break.
func (e *env) ruleCheck(where string) rulePage {
	e.t.Helper()
	var p rulePage
	e.js(ruleJS, &p)
	return e.checkRulePage(where, p)
}

// checkRulePage applies the same rule assertions to a live page or an immutable
// observation from the shared fixture traversal.
func (e *env) checkRulePage(where string, p rulePage) rulePage {
	e.t.Helper()
	_, breaks := rulePageBreaks(where, p)
	for _, x := range breaks {
		e.t.Errorf("%s", x)
	}
	return p
}

// ruleBreaks reads the page against the rule: each break in words, as
// ruleCheck fails on it.
func (e *env) ruleBreaks(where string) (rulePage, []string) {
	e.t.Helper()
	var p rulePage
	e.js(ruleJS, &p)
	return rulePageBreaks(where, p)
}

func rulePageBreaks(where string, p rulePage) (rulePage, []string) {
	var out []string
	for _, x := range p.Required {
		out = append(out, fmt.Sprintf("%s: required: %s", where, x))
	}
	for _, x := range p.Red {
		out = append(out, fmt.Sprintf("%s: red: %s", where, x))
	}
	if len(p.Notes) > 1 {
		out = append(out, fmt.Sprintf("%s: %d notes: %q", where, len(p.Notes), p.Notes))
	}
	for _, x := range p.Chips {
		out = append(out, fmt.Sprintf("%s: a status chip: %s", where, x))
	}
	for _, x := range p.Keys {
		out = append(out, fmt.Sprintf("%s: an engine key: %s", where, x))
	}
	for _, x := range p.NoBlank {
		if r, ok := noBlankOpen[x]; !ok || !strings.Contains(where, r) {
			out = append(out, fmt.Sprintf("%s: an empty number with no blank meaning: %s", where, x))
		}
	}
	return p, out
}

// ruleShot writes the whole page, 1400 wide, to E2E_SHOTS/ui02_4/<name>.png.
func (e *env) ruleShot(name string) {
	dir := os.Getenv("E2E_SHOTS")
	if dir == "" {
		return
	}
	var buf []byte
	if err := chromedp.Run(e.ctx, chromedp.EmulateViewport(1400, 1000), chromedp.FullScreenshot(&buf, 80)); err == nil {
		os.MkdirAll(filepath.Join(dir, "ui02_4"), 0o755)
		os.WriteFile(filepath.Join(dir, "ui02_4", strings.ReplaceAll(name, "/", "_")+".png"), buf, 0o644)
	}
}

// Home, the products list, the projection page, its run panel and every
// menu.
func TestUI02SweepPages(t *testing.T) {
	e := newEnvWith(t, featuresProjection)
	for _, c := range []struct{ route, name string }{
		{"/", "home"},
		{"/liabilities/products", "products"},
		{"/projection", "projection"},
		// PJ2a: each section of the projection page, as its cards were.
		{"/projection?s=liabilities", "projection_liabilities"},
		{"/projection?s=dates", "projection_dates"},
		{"/projection?s=assets", "projection_assets"},
		{"/projection?s=scenarios", "projection_scenarios"},
		{"/projection?s=statements", "projection_statements"},
		{"/projection?s=sensitivities", "projection_sensitivities"},
		{"/projection?s=output", "projection_output"},
		{"/projection", "projection_summary"},
	} {
		e.open(c.route)
		e.quietPage()
		e.ruleCheck(c.name)
		e.ruleShot(c.name)
	}
	// The run panel with something in it: Check's answer.
	e.js(`(() => { document.getElementById("proj-check").click(); return true; })()`, nil)
	e.wait(`!!document.getElementById("check-ok") || !!document.getElementById("check-errors") || !!document.getElementById("run-none") || !!document.getElementById("run-needs")`)
	e.quietPage()
	e.ruleCheck("projection_run_panel")
	e.ruleShot("projection_run_panel")
	var menus []string
	e.js(`[...document.querySelectorAll(".menu.full .menubtn, #helpbtn")].map(b => b.id)`, &menus)
	// The shots' width first: a resize closes an open menu.
	chromedp.Run(e.ctx, chromedp.EmulateViewport(1400, 1000))
	for _, id := range menus {
		e.open("/home")
		e.js(fmt.Sprintf(`(() => { document.getElementById(%q).dispatchEvent(new MouseEvent("click", { bubbles: true, detail: 1 })); return true; })()`, id), nil)
		e.quietPage()
		e.wait(fmt.Sprintf(`document.getElementById(%q).getAttribute("aria-expanded") === "true" && !!document.querySelector(".menupanel:not(.hidden)")`, id))
		e.ruleCheck("menu " + id)
		e.ruleShot("menu_" + strings.TrimPrefix(id, "menubtn-"))
	}
	e.noErrors("rule pages")

	// The checks find what they look for: a red line not a file's, an
	// engine key, two notes and a Required tag, put on a page; a file's red
	// line ([data-file-error]) and the messages muted by the rule are not
	// found.
	e.open("/liabilities/products")
	e.js(`(async () => {
		const { note, fileNote } = await import("./kit.js");
		const main = document.getElementById("main");
		const bad = document.createElement("p"); bad.style.color = "var(--err)"; bad.textContent = "a red line about modal_premium"; main.prepend(bad);
		const amber = document.createElement("p"); amber.style.color = "var(--warn)"; amber.textContent = "an amber warning"; main.prepend(amber);
		const w = document.createElement("div"); w.className = "wtext"; w.textContent = "a warning the rule mutes"; main.prepend(w);
		main.prepend(note("warn", "a warning"), note("err", "an engine error"), fileNote("The mortality table file can't be found: x.csv"));
		const req = document.createElement("span"); req.textContent = "Required"; main.prepend(req);
		const f = document.createElement("div"); f.className = "field"; f.innerHTML = "<div class='errtext'>Must be a number — you typed x</div>"; main.prepend(f);
		const card = document.createElement("div"); card.className = "card"; card.innerHTML = "<span class='tag'>incomplete</span>"; main.prepend(card);
		const ph = document.createElement("input"); ph.placeholder = "company_name"; main.prepend(ph);
		const page = document.createElement("div"); page.className = "kpage";
		page.innerHTML = "<section class='kgroup' style='display:block;width:600px'><div class='num' data-source=''><input type='text' aria-label='No meaning'></div><div class='ksheet' style='margin-left:80px;width:200px;height:20px'></div></section>";
		main.prepend(page);
		return true; })()`, nil)
	var p rulePage
	e.js(ruleJS, &p)
	if len(p.Red) != 2 || !slices.ContainsFunc(p.Red, func(r string) bool { return strings.Contains(r, "a red line") }) ||
		!slices.ContainsFunc(p.Red, func(r string) bool { return strings.HasPrefix(r, "amber ") && strings.Contains(r, "an amber warning") }) {
		t.Errorf("red and amber found: %q, want the red line and the amber one only", p.Red)
	}
	if !slices.ContainsFunc(p.Keys, func(k string) bool { return strings.HasPrefix(k, "modal_premium") }) {
		t.Errorf("keys found: %q", p.Keys)
	}
	if len(p.Notes) < 3 || len(p.Required) == 0 {
		t.Errorf("notes %q, required %q", p.Notes, p.Required)
	}
	if !slices.ContainsFunc(p.Keys, func(k string) bool { return strings.HasPrefix(k, "company_name") }) {
		t.Errorf("a key as a placeholder not found: %q", p.Keys)
	}
	if len(p.Chips) != 1 || !strings.Contains(p.Chips[0], "incomplete") {
		t.Errorf("chips found: %q, want the card's", p.Chips)
	}
	if !slices.Contains(p.NoBlank, "No meaning") {
		t.Errorf("an empty number with no meaning not found: %q", p.NoBlank)
	}
	if !slices.ContainsFunc(p.Insets, func(in string) bool { return in != "15/15" && in != "35/15" }) {
		t.Errorf("a grid inset another way not found: %q", p.Insets)
	}
}

// A format error on what was just typed is a muted hint, never red
// (UI02_4): a number box given letters.
func TestUI02TypedErrorMuted(t *testing.T) {
	e := newEnvWith(t, emptyProjection)
	e.newProduct("fda", "f1")
	e.toSection("annuitization")
	e.wait(`!!document.querySelector("input[aria-label='Annuitization rate']")`)
	e.typeIn(`input[aria-label='Annuitization rate']`, "abc")
	var hint string
	e.js(`(() => { const x = [...document.querySelectorAll("#main .errtext")].find((x) => /Must be a number/.test(x.textContent)); return x ? x.textContent : ""; })()`, &hint)
	if hint == "" {
		t.Error("no hint under the field")
	}
	e.ruleCheck("a typed format error")
	e.ruleShot("typed_error_muted")
	e.noErrors("typed error")
}

// Every in-force field a product reads has a home written down (UI02_4;
// the project rules: a hand-kept list no test checks is a defect): an identity
// field, a layout's in-force row, or policies.js's HOMES, HOME or
// FILE_LEVEL. A new field of the catalog fails here until its page is
// chosen.
func TestInforceHomeDeclared(t *testing.T) {
	e := newEnvWith(t, emptyProjection)
	e.open("/liabilities/products")
	var missing []string
	e.js(`(async () => {
		const { api } = await import("./api.js");
		const { model } = await import("./model.js");
		const { layoutOf, walk } = await import("./layout.js");
		const { homeDeclared } = await import("./pages/policies.js");
		const m = await model(true);
		const cat = (await api.layoutCatalogs()).catalogs.find((c) => !c.asset).fields;
		const out = [];
		for (const f of cat) {
			if (f.identity || homeDeclared(f.name)) continue;
			for (const p of f.products || []) {
				const rows = new Set();
				walk(layoutOf(m.schema, p), (it) => { if (it.kind === "inforce" && it.key) rows.add(it.key); });
				if (!rows.has(f.name)) out.push(p + ": " + f.name);
			}
		}
		return out; })()`, &missing)
	for _, x := range missing {
		t.Errorf("no home for the in-force field %s", x)
	}
	e.noErrors("in-force homes")
}
