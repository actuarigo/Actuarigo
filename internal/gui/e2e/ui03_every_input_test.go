//go:build e2e && sweep

package e2e

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
)

// UI03 (UI03_standard_source_field): every input a
// user sets on a product page is the standard source field, Default ·
// Value · In-force · Table · Varies by…, unless it was signed off as
// unique (UI03_input_review). The walk opens every section, sub-page and
// item page of the fixture products with every master switch on, opens
// each source menu, and lists every input that falls short.

// uniqueInputs are the sign-offs: a page (a regexp on the route
// after the line) and an input's label (a regexp), with the reason.
var uniqueInputs = []struct{ page, label, why string }{
	{`^policies/new_sales`, `^Sales by year$`, "new-business volume by calendar year, not a per-policy assumption"},
	{`.`, `^(Name|Reinsurer|Basis name|Redetermination CMT series)([A-Z]|$)`, "text, not a number (a small line or Revert to base may follow the label)"},
	{`^policies/inforce$`, `.`, "read-only pointer to where the field is set"},
	{`/(table|coi_table|guaranteed_coi_table|scale_table|rates_table|table:[^/]+)$`, `^cell$`, "the cells are the table itself (TB2b: every field's table page, table:<key>)"},
	{`/(table|coi_table|guaranteed_coi_table|scale_table|rates_table|table:[^/]+)$`, `^(Kind|For)$`, "a table's tags (CL4a item 8): its Kind and For are the table file's header lines, never an assumption of the product"},
	{`^crediting$`, `^Where the file is blank$`, "folds into Current credited rate"},
	{`^modeling$`, `^Discount rate`, "one rate per line (decided 2026-11-06)"},
	{`^riders/<item>$`, `^Surrenders by moneyness$`, "an income rider's surrender factor by moneyness, a lookup table keyed by moneyness; to be dealt with generally, engine and GUI, later (decided 2026-11-06; the product backlog)"},
}

// noDefaultInputs are the inputs the model needs, so a blank has no meaning
// and the menu offers no Default (never a choice the save then refuses);
// the other sources are checked as ever.
var noDefaultInputs = []struct{ page, label, why string }{
	{`^reinsurance/<item>$`, `^Rates$`, "a YRT treaty needs its rates (TestYRTRatesOfferNoDefault)"},
	{`^loans$`, `^Collateral earns`, "the collateral's rate on standard loans has no default (ACT-163)"},
}

// standardSources are the sources the input's menu has to offer.
func standardSources(page, label string) []string {
	five := []string{"Default", "Value", "In-force", "Table", "Varies by"}
	for _, n := range noDefaultInputs {
		if regexp.MustCompile(n.page).MatchString(page) && regexp.MustCompile(n.label).MatchString(label) {
			return five[1:]
		}
	}
	return five
}

// openQuestions are inputs raised in the UI03 PR, not yet signed
// off or converted: the walk logs them (they do not fail it) until the
// question is decided. Each says what was asked.
var openQuestions = []struct{ page, label, asked string }{
	{`^policies/new_sales$`, `^Starts$`, "the sales plan's first month, one setting for the plan: sign off as unique?"},
	{`^policies/new_sales/every_policy$`, `.`, "a new policy has no in-force record: Default is the parent's value, Varies by… a split; In-force and Table shown disabled. Right?"},
	{`^policies/new_sales/model_points$`, `^$`, "the model points grid (the splits): sign off as unique, or each cell the standard field?"},
	// TB4: entries beside the five (D1).
	{`^crediting$`, `^Current credited rate`, "the scenario rate's tenors (5y, …) are entries of the menu beside the five (TB D1): sign off as unique, or move the tenor out of the menu?"},
	{`^(expenses|commissions)/<item>$`, `^Rate$`, "an expense or commission item's rate is one rate or a rate by policy year, never both (EC overview P4): By policy year is in One rate's menu and One rate in the list's (EC2b), each a switch between the two keys, not a grid of the field (TB D1 counts a By … entry as one too many): sign off as unique?"},
	{`^(fixed|strategies)$`, `^Fixed account balance by policy|^[A-Z0-9_]+ balance by policy`, "a strategy's balance at the valuation date is each policy's own: In-force column and File columns… only, no Default, Value, Table or Varies by (TB D1): sign off as unique?"},
}

// listInputs are the in-force record's fields that hold a list (premium by
// policy year, one entry per strategy). A file format takes one from
// columns or as one value for every policy, never from rules or a table
// (internal/layout), so their menus offer Default, Value and In-force and
// neither Table nor Varies by. The walk fails on one that offers either.
var listInputs = []struct{ page, label string }{
	{`^features$`, `^(Average so far|Average start level|Graded percentages|Guarantees failing|Guarantees lost|Months averaged|Premium split by strategy)$`},
	{`^premiums$`, `^Premium by policy year$`},
	{`^riders$`, `^GLWB withdrawing values$`},
}

func listInput(page, label string) bool {
	for _, l := range listInputs {
		if regexp.MustCompile(l.page).MatchString(page) && regexp.MustCompile(l.label).MatchString(label) {
			return true
		}
	}
	return false
}

// missingSources is what an input's menu falls short of: each of its
// standardSources it lacks, and "not Table" or "not Varies by" on a list field
// that offers one (listInputs).
func missingSources(page string, in walkInput) []string {
	var missing []string
	list := listInput(page, in.Label)
	for _, w := range standardSources(page, in.Label) {
		offered := slices.Contains(in.Offers, w)
		switch none := list && (w == "Table" || w == "Varies by"); {
		case none && offered:
			missing = append(missing, "not "+w)
		case !none && !offered:
			missing = append(missing, w)
		}
	}
	return missing
}

func openQuestion(page, label string) string {
	for _, q := range openQuestions {
		if regexp.MustCompile(q.page).MatchString(page) && regexp.MustCompile(q.label).MatchString(label) {
			return q.asked
		}
	}
	return ""
}

func signedOff(page, label string) bool {
	for _, u := range uniqueInputs {
		if regexp.MustCompile(u.page).MatchString(page) && regexp.MustCompile(u.label).MatchString(label) {
			return true
		}
	}
	return false
}

// standardWalk is the page walk: for each input, its label, kind and the
// sources its menu offers.
const standardWalk = `(async () => {
	const sleep = (ms) => new Promise(r => setTimeout(r, ms));
 const until = async (ready, timeout = 500) => {
  const end = performance.now() + timeout;
  do { await sleep(0); if (ready()) return; await sleep(10); } while (performance.now() < end);
 };
 const settled = () => until(() => (!window.__e2eNet || (window.__e2eNet.n === 0 && Date.now() - window.__e2eNet.quietSince >= 100)), 20000);

	await settled();
	for (const s of document.querySelectorAll('[data-master]:not(.on) .switch input')) { s.click(); await settled(); }
	await settled();
	// A list's items drawn in place (a secondary guarantee) are opened, so
	// their inputs are walked too (UI04).
	for (const hd of document.querySelectorAll('#main .item .ihead')) { if (!hd.closest('.item').querySelector('.ibody')) { hd.click(); await until(() => !!hd.closest('.item').querySelector('.ibody')); await settled(); } }
	await settled();
	const label = (el) => { const r = el.closest('.row, .field, .krow'); const l = r && r.querySelector('.lbl > span, .lbl, .label .fname, .label'); return (l ? l.textContent : "").trim().replace(/\s+/g, " ").slice(0, 70); };
	// A rule's value inside a Varies by rules editor is unique (Varies by
	// inside Varies by is circular): not walked.
	// A list's ranges under its field where it has no table page (a
	// treaty's allowance, data-list-ranges: TB3, for TB4) are the field's
	// own years, not an input of their own.
	const skip = (el) => el.closest('.kmenu, dialog, .vary-by, .varyby, .rules, [data-branch], [data-branch-rest], [data-list-ranges]');
	const out = [], stray = [];
	// answer is how long a menu or the table drawer has to answer. Both wait
	// for the thing itself and end the moment it is there; one that never
	// comes is recorded on the field (menu, drawer), never passed over: on a
	// busy machine the drawer's list takes longer than until's half second
	// (ACT-257: inputs were dropped without a word). After one that never
	// came the page's others wait half a second, so a dead server ends the
	// walk with its findings, not at the tab's deadline.
	let answer = 20000;
	const closeAll = () => {
		document.querySelectorAll('.kbrowser[data-browser=sheet]').forEach(d => d.close && d.close(null));
		document.querySelectorAll('.kmenu').forEach(m => { m.unplace && m.unplace(); m.remove(); });
	};
	const openMenu = async (src) => {
		closeAll();
		src.click();
		await until(() => document.querySelector('.kmenu:not(.kflyout)'), answer);
		return document.querySelector('.kmenu:not(.kflyout)');
	};
	const entry = (text) => [...document.querySelectorAll('.kmenu:not(.kflyout) > .kmitems > button')].find(b => b.querySelector('.kml')?.textContent === text);
	const hash = location.hash;
	const fields = [...document.querySelectorAll('#main .num[data-source]')].filter(n => !skip(n));
	const varyAt = [];
	for (const n of fields) {
		if (!n.isConnected) continue;
		const src = n.querySelector('.src');
		const offers = [];
		// TB4: the field's state (D11, D12) and what each entry opens (D2,
		// D3, D4).
		const box = n.querySelector("input");
		const st = { source: n.dataset.source || "", tinted: n.classList.contains("linked") && !(n.classList.contains("unmapped") && !n.classList.contains("inh")),
			amber: n.classList.contains("warn"), gray: n.classList.contains("inh") || n.classList.contains("dis"), unmapped: n.classList.contains("unmapped"), text: n.hasAttribute("data-text"),
			empty: n.dataset.source === "value" && !!(box || n.querySelector("select")) && !(box || n.querySelector("select")).value.trim(),
			flyout: "", drawer: "", varies: "", opens: "", menu: "", tableKey: "", newTable: "" };
		// The key of the field's table page, as kit.js tableKeyOf reads it: a
		// field with one is offered New table… in its drawer.
		const keyed = n.closest("[data-table-key], [data-key]");
		st.tableKey = keyed ? keyed.dataset.tableKey ?? keyed.dataset.key ?? "" : "";
		if (st.source === "table") {
			const a = n.querySelector("a[data-table-open]");
			st.opens = a ? a.getAttribute("href") || "" : "-";
		}
		if (src && src.tagName === "BUTTON" && !src.disabled) {
			st.menu = await openMenu(src) ? "opened" : "did not open";
			if (st.menu !== "opened") answer = 500;
			const vals = [...document.querySelectorAll('.kmenu button')].map(b => b.dataset.value || "");
			if (vals.includes("default")) offers.push("Default");
			if (vals.includes("value")) offers.push("Value");
			if (vals.some(v => v.startsWith("inforce:")) || [...document.querySelectorAll('.kmenu .kmh, .kmenu button.kmsub .kml')].some(h => h.textContent === "In-force column")) offers.push("In-force");
			if (vals.some(v => v.startsWith("table:") || v === "browse" || v === "drawer")) offers.push("Table");
			if (vals.includes("more:Varies by…")) offers.push("Varies by");
			// Nothing else: the menu is the five entries, everywhere (TB D1).
			for (const l of document.querySelectorAll('.kmenu:not(.kflyout) > .kmitems > button .kml')) if (!["Default", "Value", "In-force column", "Table…", "Varies by…"].includes(l.textContent)) offers.push("other: " + l.textContent);
			// In-force column › opens its flyout with a search box (D2); with
			// no file it is disabled, saying why.
			const sub = [...document.querySelectorAll('.kmenu:not(.kflyout) button.kmsub')].find(b => b.querySelector('.kml')?.textContent === "In-force column");
			if (sub) {
				if (sub.disabled) st.flyout = "disabled";
				else {
					sub.click(); await until(() => { const f = document.getElementById(sub.getAttribute("aria-controls") || "-"); return f && !f.hidden; });
					const f = document.getElementById(sub.getAttribute("aria-controls") || "-");
					st.flyout = !f || f.hidden ? "not opened" : f.querySelector(".kmsearch") ? "search" : "no search box";
				}
			} else if (offers.includes("In-force")) st.flyout = "columns in the menu";
			// Table… opens the drawer (D3).
			const tb = entry("Table…");
			if (tb && !tb.disabled) {
				tb.click(); await until(() => document.querySelector('.kbrowser[data-browser=sheet], dialog[open]') || location.hash !== hash, answer);
				st.drawer = document.querySelector('.kbrowser[data-browser=sheet]') ? "drawer" : document.querySelector('dialog[open]') ? "a dialog" : location.hash !== hash ? "another page" : "nothing";
				if (st.drawer === "drawer") {
					// Listed once its places are drawn (GET /api/tables answered);
					// the foot, with New table…, is drawn with them.
					const listed = () => !!document.querySelector(".kbrowser[data-browser=sheet] [data-place]");
					await until(listed, answer);
					if (listed()) st.newTable = document.querySelector("[data-browser-new]")?.dataset.browserNew || "";
					else { st.drawer = "a drawer that listed no tables"; answer = 500; }
				}
				document.querySelectorAll('dialog[open]').forEach(d => { const c = [...d.querySelectorAll('button')].find(b => /^(Cancel|Close)$/.test(b.textContent.trim())); if (c) c.click(); else d.close(); });
				if (location.hash !== hash) { location.hash = hash; await sleep(500); }
			}
			closeAll();
			const vb = vals.includes("more:Varies by…");
			if (vb) varyAt.push({ at: out.length, n });
		}
		out.push({ kind: "field", label: label(n), offers, ...st });
		// Every box splits alike: one width, one source tab, one unit tab (UI04).
		const w = (x) => x ? Math.round(x.getBoundingClientRect().width) : 0;
		const size = w(n) + "/" + w(n.querySelector(".src")) + "/" + w(n.querySelector(".unit"));
		if (n.offsetParent !== null && !n.closest(".kpaired .pair") && size !== "320/96/88") stray.push(label(n) + ": box " + size + ", not 320/96/88");
	}
	// A grid on a page is an input that is not the standard field: a list
	// by year is a Table, edited on its table page (TB3, D5).
	for (const g of document.querySelectorAll('#main .ksheet')) {
		if (skip(g)) continue;
		const ttl = g.querySelector('.ttl');
		out.push({ kind: "grid", label: (ttl && ttl.textContent.trim()) || label(g), offers: [] });
	}
	// A range editor (ui.js rangeEditor) is a grid by year too.
	for (const g of document.querySelectorAll('#main .ranges[data-ranges]')) {
		if (skip(g)) continue;
		out.push({ kind: "ranges", label: label(g) || g.dataset.ranges, offers: [] });
	}
	for (const i of document.querySelectorAll('#main input[type=text], #main input:not([type])')) {
		if (skip(i) || i.closest('.num, .ksheet') || i.classList.contains('kmsearch')) continue;
		const cell = i.closest('table.tsheet, .tablepage table');
		out.push({ kind: "plain", label: cell ? "cell" : label(i), offers: [] });
	}
	// A value the code never filled prints as null, undefined or NaN (UI04).
	const tw = document.createTreeWalker(document.getElementById("main"), NodeFilter.SHOW_TEXT);
	for (let t; (t = tw.nextNode());) if (/(^|\s)(null|undefined|NaN)(\s|$)/.test(t.textContent) && !t.parentElement.closest("code, .mono, script, style")) stray.push(label(t.parentElement) + ": " + t.textContent.trim().slice(0, 60));
	const links = [...new Set([...document.querySelectorAll('a[href^="#/product/LINE/"]')].map(a => a.getAttribute("href").slice(1).split("?")[0]))];
	// TB4: a table page drawn on this page (where a field on Table leads).
	const tablePage = !!document.querySelector('#main .ktablepage, #main [data-table-page-of]');
	// Varies by in place (D13): each varied field opened shows its rows,
	// each row's value a source field, the bar, the read-back and Show as
	// rules; it is folded again after.
	const varied = [];
	for (const b of document.querySelectorAll('#main [data-varied]')) {
		if (b.parentElement.closest('.kmenu, dialog, .rules, [data-branch], [data-branch-rest]')) continue;
		const v = { label: label(b.querySelector('.lbl') || b), view: b.dataset.view || "", rows: 0, fields: 0, bar: false, readback: false, rules: false };
		if (v.view === "collapsed") {
			b.querySelector('[data-varied-toggle]')?.click(); await until(() => b.dataset.view !== 'collapsed');
			v.view = b.dataset.view || "";
		}
		if (v.view === "expanded") {
			const rows = [...b.querySelectorAll('[data-branch], [data-branch-rest]')];
			v.rows = rows.length;
			v.fields = rows.filter(r => r.querySelector('.num[data-source]')).length;
			v.bar = !!b.querySelector('[data-varied-bar]');
			v.readback = !!b.querySelector('[data-varied-readback]');
			v.rules = !!b.querySelector('[data-varied-table]');
			b.querySelector('[data-varied-toggle]')?.click(); await until(() => b.dataset.view !== 'expanded');
		}
		varied.push(v);
	}
	// Varies by… on a field opens the field picker in place, under the
	// field (D13): never a dialog or another page. Not a field already
	// varied (its entry is on).
	let redrawn = false; // another page opened: the rest not reached
	// A field drawn again (a varied field opened and folded above) is
	// found again by its name.
	const again = (n) => n.isConnected ? n : [...document.querySelectorAll('#main .num[data-source]')].find(m => !skip(m) && !!n.dataset.field && m.dataset.field === n.dataset.field) || n;
	for (const x of varyAt) {
		const n = (x.n = again(x.n)), src = n.querySelector('.src');
		if (redrawn || !n.isConnected || !src) { out[x.at].varies = "not reached (the page drew again)"; continue; }
		await openMenu(src);
		const vb = [...document.querySelectorAll('.kmenu:not(.kflyout) > .kmitems > button')].find(b => b.dataset.value === "more:Varies by…");
		if (!vb || vb.disabled || vb.classList.contains("on")) { out[x.at].varies = vb && vb.classList.contains("on") ? "on" : "disabled"; closeAll(); continue; }
		const vbox = n.closest('[data-varied]');
		vb.click(); await until(() => document.querySelector('.kmenu[data-menu=varies-by], dialog[open]') || !n.isConnected || location.hash !== hash);
		const pm = document.querySelector('.kmenu[data-menu=varies-by]');
		if (!pm && !n.isConnected && vbox && vbox.isConnected && vbox.dataset.view === "rules") { out[x.at].varies = "the rules editor in place"; closeAll(); continue; }
		out[x.at].varies = pm && pm.anchor && (n.contains(pm.anchor) || pm.anchor.closest('.num') === n || n.closest('.row, .krow, [data-varied]')?.contains(pm.anchor)) ? "picker"
			: pm ? "picker elsewhere" : document.querySelector('dialog[open]') ? "a dialog" : location.hash !== hash ? "another page" : !n.isConnected ? "drew the page again" : "nothing";
		x.picker = out[x.at].varies === "picker";
		closeAll();
		document.querySelectorAll('dialog[open]').forEach(d => { const c = [...d.querySelectorAll('button')].find(b => /^(Cancel|Close)$/.test(b.textContent.trim())); if (c) c.click(); else d.close(); });
		if (location.hash !== hash) { location.hash = hash; await sleep(500); redrawn = true; }
		await sleep(0);
	}
	// One pickable field of each kind (its widget's place, its source, an
	// in-force record's or not) is kept for probeWalk.
	const kindOf = (n) => {
		const host = n.closest('[data-varied], [data-part], [data-table-key], [data-keys], [data-key], [data-row]');
		const attr = host ? [...host.attributes].map(a => a.name).filter(x => /^data-(varied|part|table-key|keys|key|row)$/.test(x))[0] || "" : "";
		return [attr, n.dataset.source, n.dataset.inforceKey ? "inforce" : "", n.dataset.list || ""].join("|");
	};
	const kinds = new Set();
	window.__tb4probes = varyAt.filter(x => x.picker && x.n.isConnected && !kinds.has(kindOf(x.n)) && kinds.add(kindOf(x.n))).map(x => ({ n: x.n, label: out[x.at].label }));
	return { inputs: out, links, stray, tablePage, varied };
})()`

// probeWalk varies for real the field standardWalk kept on the page (its
// edit stays unsaved): the first field the picker offers is picked, and
// the field shows its rows in place, a source field each, or says what
// it shows instead (TB4, D13). Run after the page's other checks.
const probeWalk = `(async () => {
	const sleep = (ms) => new Promise(r => setTimeout(r, ms));
 const until = async (ready, timeout = 500) => {
  const end = performance.now() + timeout;
  do { await sleep(0); if (ready()) return; await sleep(10); } while (performance.now() < end);
 };
 const settled = () => until(() => (!window.__e2eNet || (window.__e2eNet.n === 0 && Date.now() - window.__e2eNet.quietSince >= 100)), 20000);

	const hash = location.hash;
	const closeAll = () => {
		document.querySelectorAll('.kbrowser[data-browser=sheet]').forEach(d => d.close && d.close(null));
		document.querySelectorAll('.kmenu').forEach(m => { m.unplace && m.unplace(); m.remove(); });
	};
	const openMenu = async (src) => {
		closeAll();
		src.click();
  await until(() => !src.isConnected || src.disabled || document.querySelector('.kmenu:not(.kflyout)'));
		return document.querySelector('.kmenu:not(.kflyout)');
	};
	// Each field kept (one of each kind) is varied for real (its edit
	// stays unsaved): the first field the picker offers is picked, and the
	// field shows its rows in place, a source field each, or says what it
	// shows instead.
	const out = [];
	for (const first of window.__tb4probes || []) {
		if (location.hash !== hash) break;
		if (!first.n.isConnected) first.n = [...document.querySelectorAll('#main .num[data-source]')].find(m => !!first.n.dataset.field && m.dataset.field === first.n.dataset.field) || first.n;
		if (!first.n.isConnected || !first.n.querySelector('.src')) continue;
		let probe = null;
		await openMenu(first.n.querySelector('.src'));
		const varies = [...document.querySelectorAll('.kmenu:not(.kflyout) > .kmitems > button')].find(b => b.dataset.value === "more:Varies by…");
  varies?.click();
  await until(() => !varies || varies.disabled || varies.classList.contains("on") ||
   document.querySelector('.kmenu[data-menu=varies-by], dialog[open]') || !first.n.isConnected || location.hash !== hash);
		// A field of the file, never "More than one field…" or a column not
		// used yet (picking one declares it in the format, on disk).
		const dim = [...document.querySelectorAll('.kmenu[data-menu=varies-by] button')].find(b => b.dataset.value && b.dataset.value !== "more" && !/^col:/.test(b.dataset.value) && !b.disabled && !/ band$/.test(b.querySelector('.kml')?.textContent || ""));
		probe = { label: first.label, inforce: !!first.n.dataset.inforceKey, dim: dim ? dim.querySelector('.kml').textContent : "", result: "" };
		if (!dim) { probe.result = "no field to pick"; closeAll(); }
		else if (!/\d+ values?|many values/.test(dim.querySelector('small')?.textContent || "")) { probe.result = "no values in the file to make rows of"; closeAll(); }
		else {
			const before = new Set(document.querySelectorAll('#main *'));
			dim.click();
			const fresh = (sel) => [...document.querySelectorAll(sel)].filter(e => !before.has(e) && !e.closest('.kmenu'));
			// Pivot keeps its wrapper: the new table field, not that existing
			// wrapper, is the fresh outcome we wait for and inspect below.
			const outcome = '#main [data-branch], #main [data-branch-rest], #main [data-varied][data-view=pivot], #main [data-varied][data-view=pivot] .num[data-source=table], #main .rules, #main .vary-by, #main .varyby';
			for (let i = 0; i < 80 && !fresh(outcome).length && !document.querySelector('dialog[open]') && location.hash === hash; i++) await sleep(50);
			await settled();
			const rows = fresh('#main [data-branch], #main [data-branch-rest]').filter(r => !r.closest('.rules, .varies'));
			const rules = fresh('#main table.rules, #main .rules');
			probe.result = rows.length ? (rows.every(r => r.querySelector('.num[data-source]')) ? "rows in place" : "rows in place, not every row a source field")
				: fresh('#main [data-varied][data-view=pivot] .num[data-source=table]').length ? "a table varying by the field"
				: rules.length ? "the rules editor in place" + (rules.every(r => [...r.querySelectorAll('tbody tr, .rule')].every(x => x.querySelector('.num[data-source], [data-table-std]'))) ? ", a source field per rule" : "")
				: fresh('#main .vary-by, #main .varyby').length ? "the rules editor in place"
				: document.querySelector('dialog[open]') ? "a dialog" : location.hash !== hash ? "another page" : "nothing seen";
			document.querySelectorAll('dialog[open]').forEach(d => { const c = [...d.querySelectorAll('button')].find(b => /^(Cancel|Close)$/.test(b.textContent.trim())); if (c) c.click(); else d.close(); });
			await settled();
		}
		out.push(probe);
	}
	return out;
})()`

// tb4Probe runs probeWalk on the page open now.
func (e *env) tb4Probe() []walkProbe {
	var p []walkProbe
	e.js(probeWalk, &p)
	return p
}

type walkInput struct {
	Kind, Label string
	Offers      []string
	// TB4: the field's source and state, and what its entries open.
	Source         string `json:"source"`
	Tinted, Amber  bool
	Gray, Empty    bool   // inherited or disabled (gray); a Value box left empty (blank, as Default)
	Unmapped       bool   // an In-force column not picked yet (an open choice, untinted: TB2a)
	Text           bool   // a typed name or month: untinted on Value (decided 2026-11-09)
	Flyout, Drawer string // "search", "disabled" (no file); "drawer"; else what opened
	Varies         string // "picker" (in place), "on", "disabled", else what opened
	Opens          string // a field on Table: its table page's link ("-" none)
	Menu           string // the source menu: "opened", "did not open", "" (none: no source to pick)
	TableKey       string // the key of the field's table page ("" none: no New table…)
	NewTable       string // the route from the drawer's New table button
}

// walkVaried is a varied field opened in place (D13).
type walkVaried struct {
	Label, View          string
	Rows, Fields         int
	Bar, Readback, Rules bool
}

// walkProbe is one field a page varied for real (D13).
type walkProbe struct {
	Label, Dim, Result string
	Inforce            bool // an in-force record's field (a holding's, a policy's): its mapping in the file format
}

// walkPage is what standardWalk returns for a page.
type walkPage struct {
	Inputs    []walkInput  `json:"inputs"`
	Links     []string     `json:"links"`
	Stray     []string     `json:"stray"`
	TablePage bool         `json:"tablePage"`
	Varied    []walkVaried `json:"varied"`
	Probes    []walkProbe  `json:"probes"`
}

// walkProduct visits every page of line reachable from its Policies page
// (New sales' pages last, on their own: its editor stays drawn after it).
// A fresh model and tab every 20 pages (newE), so that no one keeps past
// its deadline on a product of many pages.
// pageSeen, when given, has each page's whole answer (TB4), with its env
// and its route.
func walkProduct(newE func() *env, line string, salesOnly bool, found func(page string, in walkInput), pageSeen ...func(e *env, route, rel string, p walkPage)) {
	e := newE()
	e.open("/product/" + line + "/policies")
	pages := []string{"/product/" + line + "/policies"}
	seen := map[string]bool{}
	for i := 0; i < len(pages) && len(seen) < 150; i++ {
		p := pages[i]
		if seen[p] || strings.Contains(p, "new_sales") != salesOnly && !strings.HasSuffix(p, "/policies") {
			continue
		}
		seen[p] = true
		if len(seen)%20 == 0 {
			e = newE()
			e.open(p)
		}
		e.walkRoute(p)
		var res walkPage
		e.js(strings.ReplaceAll(standardWalk, "LINE", line), &res)
		pages = append(pages, res.Links...)
		rel := strings.TrimPrefix(p, "/product/"+line+"/")
		rel = regexp.MustCompile(`/\d+(/|$)`).ReplaceAllString(rel, "/<item>$1")
		for _, in := range res.Inputs {
			found(rel, in)
		}
		for _, x := range res.Stray {
			found(rel, walkInput{Kind: "stray", Label: x})
		}
		for _, f := range pageSeen {
			f(e, p, rel, res)
		}
	}
	e.t.Logf("walk routes: product %s sales=%v: %v", line, salesOnly, slices.Sorted(maps.Keys(seen)))
}

func TestUI03EveryInputStandard(t *testing.T) {
	parallel(t)
	// TB4: the series' field checks and the UI02 rule on every page walked.
	sw := newTB4Sweep()
	// Each product walked on its own model, in parallel; every input that
	// falls short reported once, with the products it is on.
	var mu sync.Mutex
	short := map[string]map[string]bool{} // "page · label (kind): missing" -> lines
	asked := map[string]string{}          // inputs on the open questions
	check := func(line string) func(string, walkInput) {
		return func(page string, in walkInput) {
			if in.Kind == "stray" {
				mu.Lock()
				if short[page+" · prints "+in.Label] == nil {
					short[page+" · prints "+in.Label] = map[string]bool{}
				}
				short[page+" · prints "+in.Label][line] = true
				mu.Unlock()
				return
			}
			if signedOff(page, in.Label) {
				return
			}
			if q := openQuestion(page, in.Label); q != "" {
				mu.Lock()
				asked[page+" · "+in.Label] = q
				mu.Unlock()
				return
			}
			missing := missingSources(page, in)
			// The five (TB D1): a grid entry (By policy year, By attained
			// age, …) is one too many; any other entry is logged for the
			// review (TB3's report: "File columns…" on the strategy
			// balances).
			for _, o := range in.Offers {
				x := strings.TrimPrefix(o, "other: ")
				if x == o {
					continue
				}
				if strings.HasPrefix(x, "By ") {
					missing = append(missing, "not "+x)
				} else {
					mu.Lock()
					asked[page+" · "+in.Label+" · "+x] = "an entry beyond the five (TB D1)"
					mu.Unlock()
				}
			}
			if len(missing) == 0 {
				return
			}
			k := fmt.Sprintf("%s · %s (%s): missing %s", page, in.Label, in.Kind, strings.Join(missing, ", "))
			mu.Lock()
			if short[k] == nil {
				short[k] = map[string]bool{}
			}
			short[k][line] = true
			mu.Unlock()
		}
	}
	type walk struct {
		line  string
		par   bool // the participating whole life model
		sales bool // New sales' pages
	}
	walks := []walk{{line: "wl", par: true}, {line: "ul", sales: true}}
	for _, l := range []string{"preneed", "term", "spia", "fda", "ul", "ulsg", "fia", "iul", "iswl", "endowment", "preneed_re", "rterm", "rpre", "rwl", "rul", "fiag", "fdag"} {
		walks = append(walks, walk{line: l})
	}
	t.Run("walk", func(t *testing.T) {
		parallel(t)
		// Cleanup runs after every parallel product walk has finished.
		t.Cleanup(func() {
			keys := make([]string, 0, len(short))
			for k := range short {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				var lines []string
				for l := range short[k] {
					lines = append(lines, l)
				}
				sort.Strings(lines)
				t.Errorf("%s [%s]", k, strings.Join(lines, ", "))
			}
			if len(keys) > 0 {
				t.Logf("%d inputs are not the standard field (UI03)", len(keys))
			}
			for _, k := range slices.Sorted(maps.Keys(asked)) {
				t.Logf("open question (UI03): %s: %s", k, asked[k])
			}
			sw.report(t)
		})
		for _, w := range walks {
			t.Run(fmt.Sprintf("%s/sales=%v", w.line, w.sales), func(t *testing.T) {
				// newEnv runs the walk in parallel with the others (marked
				// once per test however often it is called).
				newE := func() *env {
					if w.par {
						return newParEnv(t)
					}
					return newEnvWith(t, walkProjection)
				}
				c := check(w.line)
				walkProduct(newE, w.line, w.sales, func(page string, in walkInput) {
					sw.field(w.line, page, in, tb4Waived(page, in.Label)...)
					c(page, in)
				}, func(e *env, route, rel string, p walkPage) {
					sw.rules(e, w.line, rel)
					p.Probes = e.tb4Probe()
					sw.page(w.line, route, rel, p)
				})
			})
		}
	})
}
