//go:build e2e && sweep

package e2e

// The SN4 walk's page readers (SN4_sweep §1). The
// groups and rows are sweepJS's (sweep_test.go), the value areas alignJS's
// (ac4_sweep_test.go); these read what a sensitivity page adds: its
// switches, its fields' states and menus, its choices, and what it must
// not draw.

// sn4OnJS turns every switch of a sensitivity's page On (Base · On · Off,
// P7), so that the rows under it are walked as the product page's walk
// turns its switches on, and opens a list's items drawn in place (UI04).
// It returns each switch's words and every two-state switch on the page.
const sn4OnJS = `(async () => {
	const sleep = (ms) => new Promise(r => setTimeout(r, ms));
	const until = async (ready, timeout = 500) => { const end = performance.now() + timeout; do { await sleep(0); if (ready()) return; await sleep(10); } while (performance.now() < end); };
	const settled = () => until(() => ` + quiet + `, 20000);
	await settled();
	const txt = (el) => (el ? el.textContent.trim().replace(/\s+/g, " ") : "");
	const label = (el) => { const r = el.closest('.row, .field, .krow, .fhead'); const l = r && (r.querySelector('.lbl > span, .label .fname, .lbl .name') || r.querySelector('.lbl, .label')); return (l ? l.textContent : "").trim().replace(/\s+/g, " ").slice(0, 70); };
	const tried = new Set(), switches = [];
	for (let i = 0; i < 60; i++) {
		const bar = [...document.querySelectorAll('#main [data-sens-switch]')].find((b) => !tried.has(b.getAttribute('aria-label') || b.dataset.seg || ""));
		if (!bar) break;
		const name = bar.getAttribute('aria-label') || bar.dataset.seg || "";
		tried.add(name);
		switches.push({ label: name, options: [...bar.querySelectorAll('label')].map(txt), state: bar.dataset.sensSwitch || "" });
		const on = bar.querySelector('label[data-switch=on]');
		const radio = on && document.getElementById(on.getAttribute('for'));
		// On where the base has it off: its rows drawn (where the base has
		// it on, or on some product, they are drawn on Base already).
		const base = txt(bar.querySelector('label[data-switch=base]'));
		if (bar.dataset.sensSwitch === 'base' && base === 'Base · off' && on && !(radio && radio.disabled)) { on.click(); await settled(); }
	}
	for (const hd of document.querySelectorAll('#main .item .ihead')) { if (!hd.closest('.item').querySelector('.ibody')) { hd.click(); await until(() => !!hd.closest('.item').querySelector('.ibody')); await settled(); } }
	await settled();
	// A switch drawn as on/off only (no Base) breaks P7.
	const two = [...document.querySelectorAll('#main .kpage .switch input[type=checkbox]')].filter((i) => !i.closest('.adv-switch, .kmenu, dialog')).map((i) => label(i) || i.getAttribute('aria-label') || txt(i.closest('label')));
	return { switches, two };
})()`

// sn4FieldsJS reads a sensitivity's page as walked (after sn4OnJS): each
// source field's key, label, state, Base words and menu (opened, read,
// closed); each choice and whether it offers Base first; whatever §1 says
// the page must not draw; inputs that are not the standard field; the
// links within the sensitivity (PREFIX).
const sn4FieldsJS = `(async () => {
	const sleep = (ms) => new Promise(r => setTimeout(r, ms));
	const until = async (ready, timeout = 800) => { const end = performance.now() + timeout; do { await sleep(0); if (ready()) return; await sleep(10); } while (performance.now() < end); };
	const txt = (el) => (el ? el.textContent.trim().replace(/\s+/g, " ") : "");
	const shown = (x) => !!(x.offsetParent || x.getClientRects().length);
	const label = (el) => { const r = el.closest('.row, .field, .krow, .fhead'); const l = r && (r.querySelector('.lbl > span, .label .fname, .lbl .name') || r.querySelector('.lbl, .label')); return (l ? l.textContent : "").trim().replace(/\s+/g, " ").slice(0, 70); };
	const skip = (el) => el.closest('.kmenu, dialog, .vary-by, .varyby, .rules, [data-branch], [data-branch-rest], [data-list-ranges]');
	const closeAll = () => { document.querySelectorAll('.kbrowser[data-browser=sheet]').forEach(d => d.close && d.close(null)); document.querySelectorAll('.kmenu').forEach(m => { m.unplace && m.unplace(); m.remove(); }); };
	const main = document.getElementById('main');
	const kpage = main.querySelector('.kpage') || main;
	const fields = [];
	for (const n of [...kpage.querySelectorAll('.num[data-source]')].filter((n) => !skip(n) && shown(n))) {
		const keyEl = n.closest('[data-key]');
		const f = { key: keyEl ? keyEl.dataset.key : "", label: label(n), source: n.dataset.source || "", sens: n.dataset.sens || "", linked: n.classList.contains('linked'),
			grayed: !!n.querySelector('.sbase'), baseText: txt(n.querySelector('.sbase')), menu: [], noMenu: false,
			// A Value box left empty is blank (P6: nothing written until typed).
			text: n.hasAttribute('data-text'),
			named: !!n.closest('[data-by-line] [data-part]'),
			empty: n.dataset.source === 'value' && !!n.querySelector('input, select') && !n.querySelector('input, select').value.trim() };
		const src = n.querySelector('.src');
		if (!src || src.tagName !== 'BUTTON' || src.disabled) f.noMenu = true;
		else {
			closeAll();
			src.click();
			await until(() => document.querySelector('.kmenu:not(.kflyout) .kmitems'));
			const m = document.querySelector('.kmenu:not(.kflyout) .kmitems');
			f.menu = m ? [...m.children].map((b) => b.tagName === 'HR' ? '—' : b.tagName === 'BUTTON' ? txt(b.querySelector('.kml')) : '').filter(Boolean) : [];
			closeAll();
		}
		fields.push(f);
	}
	// A choice: the kit's segmented control or dropdown, Base first.
	const choices = [];
	// A choice in an inert part of the page (a base table's axes, read
	// only) is not one the page offers.
	for (const s of kpage.querySelectorAll('.seg[role=radiogroup]:not(.sswitch)')) {
		if (skip(s) || s.closest('.num, [inert]') || !shown(s)) continue;
		choices.push({ label: s.getAttribute('aria-label') || label(s), base: !!s.querySelector('[data-seg-base]'), kind: 'segmented' });
	}
	for (const s of kpage.querySelectorAll('select')) {
		if (skip(s) || s.closest('.num, [inert]') || !shown(s)) continue;
		choices.push({ label: s.getAttribute('aria-label') || label(s), base: !!(s.options[0] && s.options[0].hasAttribute('data-seg-base')), kind: 'dropdown' });
	}
	// What the page must not draw (§1).
	const old = [];
	for (const el of kpage.querySelectorAll('.opmode, .operand, .unset, .field.unset')) if (shown(el)) old.push('the old operator or unset control: ' + (label(el) || el.className));
	for (const el of kpage.querySelectorAll('a, button')) { const t = txt(el); if (shown(el) && /^(Set|Clear)$/.test(t)) old.push('a ' + t + ' link: ' + label(el)); if (shown(el) && /^\+ Add a range$|^Paste a column$/.test(t)) old.push(t + ': ' + label(el)); }
	for (const el of kpage.querySelectorAll('textarea')) if (shown(el)) old.push('a text area: ' + label(el));
	const words = [[/from Base/, 'a "from Base" tag'], [/each line's own/, '"each line\'s own"'], [/Varies by: same for all/, 'the "Varies by: same for all" dropdown'], [/\+ Add a range/, '"+ Add a range"']];
	const tw = document.createTreeWalker(kpage, NodeFilter.SHOW_TEXT);
	for (let t; (t = tw.nextNode());) { if (!shown(t.parentElement) || t.parentElement.closest('.kmenu, script, style')) continue; for (const [re, what] of words) if (re.test(t.textContent)) old.push(what + ': ' + (label(t.parentElement) || t.textContent.trim().slice(0, 60))); }
	for (const el of kpage.querySelectorAll('[title]')) { if (/each line's own/.test(el.title)) old.push('"each line\'s own" in a tooltip: ' + label(el)); }
	// An input that is not the standard field: a plain box, a grid, a
	// range editor.
	const plain = [];
	for (const i of kpage.querySelectorAll('input[type=text], input:not([type]), input[type=number]')) {
		if (skip(i) || i.closest('.num, .ksheet, [inert]') || i.classList.contains('kmsearch') || !shown(i)) continue;
		const cell = i.closest('table.tsheet, .tablepage table');
		plain.push({ label: cell ? 'cell' : label(i), kind: 'plain' });
	}
	for (const g of kpage.querySelectorAll('.ksheet')) if (!skip(g) && shown(g)) { const ttl = g.querySelector('.ttl'); plain.push({ label: (ttl && txt(ttl)) || label(g), kind: 'grid' }); }
	for (const g of kpage.querySelectorAll('.ranges[data-ranges]')) if (!skip(g) && shown(g)) plain.push({ label: label(g) || g.dataset.ranges, kind: 'ranges' });
	const links = [...new Set([...document.querySelectorAll('#main a[href^="PREFIX"], #rail a[href^="PREFIX"]')].map(a => a.getAttribute("href").slice(1).split("?")[0]))];
	return { fields, choices, old, plain, links, route: location.hash.split("?")[0], crumb: txt(document.getElementById('page-crumb')) };
})()`

// sn4ItemsJS opens a page's list items drawn in place, as the walks do
// (UI04), on the product or class page the sensitivity mirrors.
const sn4ItemsJS = `(async () => {
	const sleep = (ms) => new Promise(r => setTimeout(r, ms));
	const until = async (ready, timeout = 500) => { const end = performance.now() + timeout; do { await sleep(0); if (ready()) return; await sleep(10); } while (performance.now() < end); };
	for (const hd of document.querySelectorAll('#main .item .ihead')) { if (!hd.closest('.item').querySelector('.ibody')) { hd.click(); await until(() => !!hd.closest('.item').querySelector('.ibody')); } }
	await until(() => ` + quiet + `, 20000);
	return [...new Set([...document.querySelectorAll('#main a[href^="PREFIX"], #rail a[href^="PREFIX"]')].map(a => a.getAttribute("href").slice(1).split("?")[0]))];
})()`

// sn4AlignJS is alignJS (ac4_sweep_test.go) measured from the page's
// sections' right edge, not the window's: a page tall enough for a
// scrollbar draws every row the scrollbar's width to the left, and a
// sensitivity page and the product page it mirrors are not the same
// height. Left is the value area's left edge less the section's right
// edge.
const sn4AlignJS = `(() => {
	const label = (el) => { const r = el.closest('.row, .field, .krow'); const l = r && (r.querySelector('.lbl > span, .label .fname') || r.querySelector('.lbl, .label')); return (l ? l.textContent : "").trim().replace(/\s+/g, " ").slice(0, 70); };
	const page = document.querySelector('#main .kpage');
	if (!page) return [];
	const edge = page.getBoundingClientRect().right;
	return [...page.querySelectorAll('.num[data-source]')].filter((n) => n.offsetParent !== null && !n.closest('.kmenu, dialog, .kpaired .pair, .rules, [data-grid-of]')).map((n) => {
		const b = n.getBoundingClientRect(), s = n.querySelector('.src'), u = n.querySelector('.unit');
		const left = s ? s.getBoundingClientRect().right : b.left, right = u ? u.getBoundingClientRect().left : b.right;
		return { label: label(n), left: Math.round(left - edge), width: Math.round(right - left), clipped: "" };
	});
})()`

// sn4AlignAnyJS is sn4AlignJS on a page that is not a kit section (the
// strategy page, a document's page): each value area measured from its
// section's (or its group's) right edge.
const sn4AlignAnyJS = `(() => {
	const label = (el) => { const r = el.closest('.row, .field, .krow'); const l = r && (r.querySelector('.lbl > span, .label .fname') || r.querySelector('.lbl, .label')); return (l ? l.textContent : "").trim().replace(/\s+/g, " ").slice(0, 70); };
	return [...document.querySelectorAll('#main .num[data-source]')].filter((n) => n.offsetParent !== null && !n.closest('.kmenu, dialog, .kpaired .pair, .rules, [data-grid-of]')).map((n) => {
		const g = n.closest('.kpage') || n.closest('.kgroup') || document.getElementById('main');
		const edge = g.getBoundingClientRect().right;
		const b = n.getBoundingClientRect(), s = n.querySelector('.src'), u = n.querySelector('.unit');
		const left = s ? s.getBoundingClientRect().right : b.left, right = u ? u.getBoundingClientRect().left : b.right;
		return { label: label(n), left: Math.round(left - edge), width: Math.round(right - left), clipped: "" };
	});
})()`
