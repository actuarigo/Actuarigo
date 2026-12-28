// kit.js: the v2 design system's components (SPEC_UI_v2 §4, the classes
// of the UI kit's actuarigo-ui.css, in style.css): the source
// field, the inline grid, the summary row, lists, the read-back, the
// formula line, the page note and the tag. form.js draws every field
// through them by kind (ui.js field: a number is a source field, a list by
// policy year an inline grid); the controls the kit restyles in place
// (segmented .seg and the switch .sw) live in dom.js.

import { h, button, fill, switchInput, segmented, modal } from "./dom.js";
import { num, splitNumbers, listProblem, decimalText, wholeNumber, typing, heldBefore } from "./numbers.js";
import { forget } from "./mistyped.js";
import { pickFile, relTo, tableIntoModel, inModel, pickFrom } from "./picker.js";
import { api } from "./api.js";

// ---- source field (.num: .src, the value, .unit) ------------------------

// SOURCES are the source tab's words.
const SOURCES = { default: "Default", value: "Value", inforce: "In-force", table: "Table", varies: "Varies by" };

// ---- the standard source menu (UI04) ----------------------------------
//
// sourceMenu is every input's source menu, built in this one place: its
// entries, their words and their order. Change the menu here and every
// input follows (a test fails on a menu built anywhere else,
// TestOneSourceMenu). The caller says what the input is now and what it
// offers; it keeps its own pick handler, which reads the entries' values:
// "default", "value", "inforce:<column>", "table:<file>" and "browse"
// (from ui.js tableChoices), "more:Varies by…" and "more:<label>" for
// o.more. It is, everywhere, Default · Value · In-force column › ·
// Table… · — · Varies by… (TB D1): a list by year or by age is a Table
// whose index is that year or age (listShape), never an entry of its own.
//
// o: mode (where the value is now: default, value, inforce, table,
// varies); blank (Default's small line: what blank means); noDefault (no
// Default entry); valueSmall (Value's small line); valueValue (Value's
// value, "value" unless given); columns (the
// in-force columns, ui widgets inforceColumns' {value, label, disabled,
// small}, or false for no In-force column entry at all); columnOn(c) (the
// column the value reads now); noColumns (why the entry is disabled, in
// place of the columns, e.g. "Not read from the in-force file");
// columnsBefore (entries above the columns: a by-year list's families of
// columns). The columns are one entry, "In-force column", whose flyout
// lists them (menuAt's sub-menu, TB2a); tables (ui.js
// tableChoices' entries, with their Table heading; null for none);
// tablesAsIs (keep the tables' values unprefixed); after (entries after
// the tables: a scenario rate); varies (false for no Varies by…, else
// {on, disabled, small}); more ([{label, small}] under the rule, after
// Varies by…).
// Sensitivity mode (SN2a, P2): o.sensitivity (a source field's
// sensitivity state, sourceField) leads the menu with Base (ticked while
// the sensitivity does not change the input; its right side what the base
// has), Scale × and Add + (only where the input takes one) and a rule:
// Base · Scale × · Add + · — · Default · Value · In-force column › ·
// Table… · — · Varies by…. Their values: "base", "scale", "add". Without
// it the menu is as it was.
// Returns {items, opt} for menuAt.
export const SOURCE_MENU = { default: "Default", value: "Value", columns: "In-force column", noFile: "No in-force file yet", table: "Table…", varies: "Varies by…",
  base: "Base", scale: "Scale ×", add: "Add +" };

// OPERATORS_HELP is "Replace, scale or add to the base", the help page the
// menu's Scale × and Add + lead to (their "?").
export const OPERATORS_HELP = "#/help/operators";

// sensHead is sensitivity mode's head of the menu (sourceMenu's, and a
// source field's own menu's: sourceField), mode the field's state now.
function sensHead(s, mode) {
  const items = [{ label: SOURCE_MENU.base, value: "base", on: mode === "base", small: s.base || "", title: s.baseTitle || null }];
  // Scale and Add each lead to the help on them (SN2b §3.3).
  if (s.canScale) items.push({ label: SOURCE_MENU.scale, value: "scale", on: mode === "scale", help: OPERATORS_HELP });
  if (s.canAdd) items.push({ label: SOURCE_MENU.add, value: "add", on: mode === "add", help: OPERATORS_HELP });
  items.push({ rule: true });
  return items;
}

// sensItems are a menu's items in sensitivity mode: the head, then the
// rest, none of them ticked while the field is on Base, Scale or Add, and
// Value alone while a Value waits for its first keystroke.
const sensItems = (s, state, items) => [...sensHead(s, state),
  ...(["base", "scale", "add", "value"].includes(state) ? items.map((it) => (it.rule || it.heading ? it : { ...it, on: state === "value" && it.value === "value" })) : items)];

// LIST_WORDS name what a list key's rows step along, as a field on Table
// says it (TB3): a layout's grid word (f.grid: loanYear, projectionYear),
// else policy year.
export const LIST_WORDS = { policyYear: "By policy year", loanYear: "By loan year", projectionYear: "By projection year", attainedAge: "By attained age" };

// listWord is a list field's index in words: its layout's grid word
// (f.grid), else its own (f.vec_label: "By policy year").
export const listWord = (f) => (f && f.grid && LIST_WORDS[f.grid]) || "By " + ((f && f.vec_label) || "policy year");

// listShape is a list by year on Table in words (TB3, D1): its index and
// its steps ("By policy year · 3 steps", each change of value one), or its
// years when every year differs ("By loan year · 10 years"); unit names
// what a row is (year, age).
export function listShape(word, xs, unit = "year") {
  const list = Array.isArray(xs) ? xs : [];
  if (!list.length) return word;
  let steps = 0;
  list.forEach((x, i) => { if (i === 0 || x !== list[i - 1]) steps++; });
  return steps < list.length ? `${word} · ${steps} ${steps === 1 ? "step" : "steps"}` : `${word} · ${list.length} ${list.length === 1 ? unit : unit + "s"}`;
}
export function sourceMenu(o) {
  const items = [];
  // o.elsewhere: an input this page does not change (a sensitivity's
  // in-force column, a list across products), its one entry saying where
  // it is changed ({label, small}), disabled.
  if (o.elsewhere) items.push({ label: o.elsewhere.label, value: "", disabled: true, small: o.elsewhere.small || "" });
  // (o.own: a setting not typed is each product's own, never the default.)
  if (!o.noDefault) items.push(o.own ? { label: o.own[0].toUpperCase() + o.own.slice(1), value: "default", on: o.mode === "default" }
    : { label: SOURCE_MENU.default, value: "default", on: o.mode === "default", small: o.blank || "" });
  if (!o.noValue) items.push({ label: SOURCE_MENU.value, value: o.valueValue || "value", on: o.mode === "value", small: o.valueSmall || "" });
  const cols = Array.isArray(o.columns) ? o.columns : [];
  if (o.columns !== false) {
    // One entry, its columns in a flyout (TB2a, D2): the column read now
    // on its right; disabled, saying why, with none to pick.
    const before = o.columnsBefore || [];
    const sub = cols.map((c) => ({ label: c.label, value: c.disabled ? "" : "inforce:" + c.value, on: o.columnOn ? !!o.columnOn(c) : !!c.on, disabled: !!c.disabled, small: c.small, title: c.title }));
    const now = sub.find((c) => c.on) || before.find((c) => c.on);
    const why = o.noColumns || (!cols.length && !before.length ? SOURCE_MENU.noFile : "");
    items.push(why ? { label: SOURCE_MENU.columns, value: "", disabled: true, small: why, sub: true }
      : { label: SOURCE_MENU.columns, value: "", on: !!now, now: now ? now.label : "", items: [...before, ...sub], search: `Find a column (${cols.length})`, name: "columns" });
  }
  for (const t of o.tables || []) {
    // Table… (TB2b, D3): the table browser (CL4b), its pick read as a table entry's.
    if (t.drawer) items.push({ ...t, on: o.mode === "table" && !t.drawer.rule ? true : !!t.on, drawer: { ...t.drawer, prefix: o.tablesAsIs ? "" : "table:" } });
    else items.push(o.tablesAsIs || !t.value || t.value === "browse" ? t : { ...t, value: "table:" + t.value });
  }
  items.push(...(o.after || []));
  const tail = [];
  if (o.varies !== false) {
    const v = o.varies || {};
    tail.push({ label: SOURCE_MENU.varies, value: "more:Varies by…", on: !!v.on, disabled: !!v.disabled, small: v.small || "" });
  }
  for (const m of o.more || []) if (m.label !== SOURCE_MENU.varies) tail.push({ label: m.label, value: "more:" + m.label, small: m.small || "" });
  if (tail.length && items.length) items.push({ rule: true });
  items.push(...tail);
  if (o.sensitivity) return { items: sensItems(o.sensitivity, o.sensitivity.state || o.mode, items), opt: { name: "source" } };
  return { items, opt: { name: "source" } };
}

let menus = 0;

// closeMenus closes every open source menu (one is open at a time).
// menuRule places the open menu: its top and left (and a height that fits
// the room) as one rule for its id, in a sheet of the menus' own, the
// page staying styled by classes and rules (no inline style).
const menuSheet = new CSSStyleSheet();
document.adoptedStyleSheets = [...document.adoptedStyleSheets, menuSheet];
// A menu and its open flyout each have a rule (menuRules, by id).
const menuRules = new Map();
const menuRule = (id, decls) => {
  if (decls) menuRules.set(id, `#${id} { right: auto; bottom: auto; margin: 0; ${decls} }`);
  else menuRules.delete(id);
  menuSheet.replaceSync([...menuRules.values()].join("\n"));
};

const closeMenus = () => {
  document.querySelectorAll(".kmenu").forEach((m) => { if (m.unplace) m.unplace(); m.remove(); });
  menuRules.clear();
  menuSheet.replaceSync("");
};
document.addEventListener("mousedown", (e) => { if (!e.target.closest(".kmenu, .num .src, [data-varies-pick]")) closeMenus(); });
// Esc closes every menu, the focus back on the field it opened from.
document.addEventListener("keydown", (e) => {
  if (e.key !== "Escape") return;
  const back = [...document.querySelectorAll(".kmenu")].map((m) => m.anchor).find(Boolean);
  const had = !!document.querySelector(".kmenu");
  closeMenus();
  if (had && back && back.isConnected) back.focus();
});

// arrowKeys moves the focus among a menu's items shown with ↓ and ↑ (from
// its search box, ↓ to the first).
const arrowKeys = (menu, list) => (e) => {
  if (e.key !== "ArrowDown" && e.key !== "ArrowUp") return;
  const bs = [...list.querySelectorAll(":scope > button:not(:disabled):not([hidden])")];
  if (!bs.length) return;
  e.preventDefault();
  const i = bs.indexOf(document.activeElement);
  const next = i < 0 ? (e.key === "ArrowDown" ? 0 : bs.length - 1) : (i + (e.key === "ArrowDown" ? 1 : -1) + bs.length) % bs.length;
  bs[next].focus();
};

// searchBox is a menu's search box over its list of items (menuAt's
// opt.search): it narrows the items by label, the headings and lines going
// with the items under them; Enter picks the first item shown.
function searchBox(list, placeholder) {
  const box = h("input", { type: "search", class: "kmsearch", placeholder, "aria-label": placeholder,
    oninput: () => {
      const q = box.value.trim().toLowerCase();
      // An item shows when its label holds the words; a heading or line
      // while an item under it shows.
      const kids = [...list.children];
      kids.forEach((el, i) => {
        if (el.tagName !== "BUTTON") return;
        el.hidden = !!q && !el.querySelector(".kml").textContent.toLowerCase().includes(q);
      });
      kids.forEach((el, i) => {
        if (el.tagName === "BUTTON") return;
        let j = i + 1;
        while (j < kids.length && kids[j].tagName !== "BUTTON" && !kids[j].classList.contains("kmh")) j++;
        let any = false;
        for (; j < kids.length && kids[j].tagName === "BUTTON"; j++) any = any || !kids[j].hidden;
        el.hidden = !!q && !any;
      });
    },
    onkeydown: (e) => { if (e.key === "Enter") { e.preventDefault(); list.querySelector("button:not(:disabled):not([hidden])")?.click(); } } });
  return box;
}

// refocus puts the focus back on the field a menu opened from once a pick
// is done, unless the pick moved it (a dialog): the same tab, or, when
// the pick drew the field again, the tab with its name in the same row.
function refocus(anchor) {
  const row = anchor.closest("[id]");
  const rowId = row ? row.id : "";
  const label = anchor.getAttribute("aria-label");
  // Watched for a moment: the page may draw the field again after an
  // answer from the server, dropping the focus with the old tab.
  let tries = 0;
  const go = () => {
    const a = document.activeElement;
    if (!a || a === document.body) {
      const to = anchor.isConnected ? anchor
        : rowId && label ? [...(document.getElementById(rowId) || document.createElement("i")).querySelectorAll(".src")].find((x) => x.getAttribute("aria-label") === label) : null;
      if (to) to.focus();
    } else if (!a.closest(".num") && a !== anchor) return; // moved elsewhere on purpose
    if (++tries < 40) setTimeout(go, 50);
  };
  setTimeout(go, 0);
}

// FLY_OPEN and FLY_CLOSE are a flyout's delays on hover (ms): it opens once
// the pointer rests on its entry, and stays while the pointer travels from
// the entry toward it across the items between.
const FLY_OPEN = 150, FLY_CLOSE = 300;

// menuAt opens a menu under an element: items [{label, value, on,
// heading, rule, small, disabled, title, remove}] (a heading a muted line, rule a
// line between items, small the muted words on an item's right: "2 values
// · UL100, UL200"), pick(value) on a choice. opt.search puts a box at the
// top ("Find a field") that narrows the items by label, the headings and
// lines going with the items under them.
// An item with items is a sub-menu (TB2a, D2: In-force column): its entry
// shows it.now (what it reads now, in the mono face) and "›", and opens a
// flyout of its items beside the menu, on whichever side has room, with a
// search box always at its top (it.search, its placeholder) and it.name
// its data-menu: on a short hover, on a click, or with →; ← or leaving it
// closes it; Enter picks, Esc closes every menu, the focus back on the
// field. The flyout's items are drawn (hidden) as the menu opens, so a
// pick reads the same values as a plain item's.
// removeX is an entry's ×: remove {title, run} takes the entry away (a
// recent model off its list), closing any menu, its click going no further
// (value marks it, data-remove).
export const removeX = (remove, value) => h("span", { class: "kmx", role: "button", "data-remove": value, title: remove.title, "aria-label": remove.title, text: "×",
  onclick: (e) => { e.stopPropagation(); closeMenus(); remove.run(); } });

export function menuAt(anchor, items, pick, opt = {}) {
  closeMenus();
  const id = "kmenu-" + ++menus;
  const host = anchor.closest(".num") || anchor;
  const into = anchor.closest("dialog") || document.body;
  const chose = (v, on) => {
    closeMenus();
    choose(v, on);
    refocus(anchor);
  };
  // (A column is read as it is picked; a table once a file is chosen, which
  // ends in ui.js browseTable.)
  const choose = (v, on) => {
    pickFrom(host, v, on);
    pick(v);
    if (v !== "browse") pickFrom(null);
  };
  const flies = [];
  const plain = (it) => it.heading ? h("div", { class: "kmh", text: it.heading })
    : it.rule ? h("hr", { class: "kmr" })
      : h("button", { type: "button", role: "menuitem", class: it.on ? "on" : "", "data-value": it.value, disabled: !!it.disabled, title: it.title || null,
        onclick: () => (it.drawer ? drawerPick(it.drawer) : chose(it.value, it.on)) }, h("span", { class: "kml", text: it.label }), it.now ? h("small", { class: "kmnow mono", text: it.now }) : it.small ? h("small", { text: it.small }) : null,
        // An entry's help (it.help, a route): its "?", which opens it.
        it.help ? h("span", { class: "kmhelp", role: "link", "data-help": it.help, title: "Help: " + it.label, "aria-label": "Help on " + it.label, text: "?",
          onclick: (e) => { e.stopPropagation(); closeMenus(); location.hash = it.help; } }) : null,
        // An entry's ×: it.remove {title, run}, which takes the entry away
        // (a recent model off its list) and closes the menu, nothing picked.
        it.remove ? removeX(it.remove, it.value) : null);
  // drawerPick opens the table browser (Table…, CL4b): its pick is read as
  // the table entry's ("table:<file>", the file as it is, or "browse");
  // Open the full table and New table… then open the table's page.
  const drawerPick = async (d) => {
    closeMenus();
    pickFrom(host);
    const r = await tableBrowser({ ...d, anchor });
    pickFrom(null);
    if (!r) return;
    // (The table the field already names is no change: nothing to pick.)
    if (r.value && !r.same) choose(r.value);
    if (r.href) setTimeout(() => { location.hash = r.href; }, 0);
    else refocus(anchor);
  };
  const entry = (it) => (it.items ? subEntry(it) : it.sub ? h("button", { type: "button", role: "menuitem", class: "kmsub", "data-sub": it.name || "", disabled: true, title: it.title || null },
    h("span", { class: "kml", text: it.label }), it.small ? h("small", { text: it.small }) : null) : plain(it));
  // subEntry is a sub-menu's entry, its flyout beside the menu.
  const subEntry = (it) => {
    const fid = id + "-f" + flies.length;
    const flist = h("div", { class: "kmitems" }, it.items.map(plain));
    const fly = h("div", { class: "kmenu kfloat kflyout kpicker", id: fid, role: "menu", "data-menu": it.name || null, "aria-label": it.label, hidden: true });
    const box = it.search ? searchBox(flist, it.search) : null;
    if (box) fly.append(box);
    fly.append(flist);
    const btn = h("button", { type: "button", role: "menuitem", class: "kmsub" + (it.on ? " on" : ""), "data-value": it.value || "", "data-sub": it.name || "", disabled: !!it.disabled,
      "aria-haspopup": "menu", "aria-expanded": "false", "aria-controls": fid, title: it.title || null },
    h("span", { class: "kml", text: it.label }), it.now ? h("small", { class: "kmnow mono", text: it.now }) : it.small ? h("small", { text: it.small }) : null, h("span", { class: "kmarrow", "aria-hidden": "true", text: "›" }));
    let openT = 0, closeT = 0;
    const stop = () => { clearTimeout(openT); clearTimeout(closeT); };
    const placeFly = () => {
      if (fly.hidden) return;
      const r = btn.getBoundingClientRect(), mr = m.getBoundingClientRect();
      menuRule(fid, "");
      const edge = 8, gap = 2;
      const w = fly.offsetWidth, ht = Math.min(fly.offsetHeight, innerHeight - 2 * edge);
      let left = mr.right + gap, side = "right";
      if (left + w > innerWidth - edge && mr.left - gap - w >= edge) { left = mr.left - gap - w; side = "left"; }
      left = Math.max(edge, Math.min(left, innerWidth - w - edge));
      const top = Math.max(edge, Math.min(r.top - 5, innerHeight - edge - ht));
      fly.dataset.side = side;
      menuRule(fid, `top: ${top}px; left: ${left}px; max-height: ${innerHeight - 2 * edge}px;`);
    };
    const show = (focus) => {
      stop();
      for (const f of flies) if (f.fly !== fly) f.hide();
      if (fly.hidden) {
        fly.hidden = false;
        btn.setAttribute("aria-expanded", "true");
        placeFly();
      }
      if (focus) (box || flist.querySelector("button:not(:disabled)"))?.focus();
    };
    const hide = () => {
      stop();
      if (fly.hidden) return;
      fly.hidden = true;
      btn.setAttribute("aria-expanded", "false");
      menuRule(fid, "");
      if (fly.contains(document.activeElement)) btn.focus();
    };
    const later = () => { clearTimeout(openT); clearTimeout(closeT); closeT = setTimeout(hide, FLY_CLOSE); };
    btn.addEventListener("click", () => show(true));
    btn.addEventListener("mouseenter", () => { clearTimeout(closeT); if (fly.hidden) openT = setTimeout(() => show(false), FLY_OPEN); });
    btn.addEventListener("mouseleave", later);
    btn.addEventListener("keydown", (e) => { if (e.key === "ArrowRight") { e.preventDefault(); show(true); } });
    fly.addEventListener("mouseenter", stop);
    fly.addEventListener("mouseleave", later);
    fly.addEventListener("keydown", (e) => {
      if (e.key === "ArrowLeft" && !(e.target === box && box.value)) { e.preventDefault(); hide(); btn.focus(); return; }
      arrowKeys(fly, flist)(e);
    });
    fly.anchor = anchor;
    flies.push({ fly, hide, place: placeFly });
    return btn;
  };
  const list = h("div", { class: "kmitems" }, items.map(entry));
  const m = h("div", { class: "kmenu kfloat" + (opt.search ? " kpicker" : ""), id, role: "menu", "data-menu": opt.name || null });
  m.anchor = anchor;
  if (opt.search) m.append(searchBox(list, opt.search));
  m.append(list);
  // Another item hovered: an open flyout closes after its short delay
  // (canceled once the pointer reaches it). Only a pointer that moves:
  // a menu drawn under a resting pointer leaves a flyout opened from the
  // keyboard open.
  list.addEventListener("mousemove", (e) => {
    const b = e.target.closest("button");
    if (b && !b.classList.contains("kmsub")) for (const f of flies) if (!f.fly.hidden) setTimeout(() => { if (!f.fly.matches(":hover")) f.hide(); }, FLY_CLOSE);
  });
  m.addEventListener("keydown", arrowKeys(m, list));
  // Placed under the field by its box on screen (fixed, so no container's
  // layout moves it), above it when there is no room below, and kept there
  // as the page scrolls. Inside a dialog it stays in the dialog, above it.
  into.append(m, ...flies.map((f) => f.fly));
  const place = () => {
    // Its field gone, or the menu removed some other way: this menu only.
    if (!host.isConnected || !m.isConnected) { m.unplace(); m.remove(); flies.forEach((f) => { f.fly.remove(); menuRule(f.fly.id, ""); }); menuRule(id, ""); return; }
    const r = host.getBoundingClientRect();
    menuRule(id, "");
    const gap = 4, edge = 8;
    const w = m.offsetWidth, ht = m.offsetHeight;
    const below = innerHeight - r.bottom - gap - edge, above = r.top - gap - edge;
    let top = r.bottom + gap, max = "";
    if (ht > below && above > below) {
      if (ht > above) max = above;
      top = r.top - gap - Math.min(ht, above);
    } else if (ht > below) max = Math.max(below, 120);
    const left = Math.max(edge, Math.min(r.left, innerWidth - w - edge));
    menuRule(id, `top: ${top}px; left: ${left}px;` + (max === "" ? "" : ` max-height: ${max}px;`));
    flies.forEach((f) => f.place());
  };
  // The listeners and their removal before the first place, which closes
  // the menu at once (through m.unplace) when its field is already gone.
  const onScroll = (e) => { if (!(e.target instanceof Element && e.target.closest(".kmenu"))) place(); };
  addEventListener("scroll", onScroll, true);
  addEventListener("resize", place);
  m.unplace = () => { removeEventListener("scroll", onScroll, true); removeEventListener("resize", place); };
  place();
  (m.querySelector(".kmsearch") || m.querySelector("button:not(:disabled)"))?.focus();
  return m;
}

// ---- a field's table page (TB2b, D3) ----------------------------------
//
// tablePages is how a field reaches its table's page: href(key, query),
// set by the page drawing the form (form.js: the section's table:<key>
// sub-page), null where there is none. separate: the table page is a
// document of its own, not a sub-page of the page's form (a page drawn
// with no layout: the strategy page, a plain document), so a table picked
// but not saved does not reach it: Edit then opens the table the field
// names once the page's changes are saved or discarded (no ?file=):
// the browser's Open the full table (CL4b).
export const tablePages = { href: null, separate: false };

// TABLE_SUB is a field's table page's sub-page id (TB2b, D4): table:<key>,
// on any section, drawn by form.js from the key's field (tablepage.js).
export const TABLE_SUB = /^table:[A-Za-z0-9_.[\]-]+$/;

// tablePart is a part of a block or of an item as its field takes it, by the
// part's own key (riders[0].claim_rate.table): the key New table… opens and
// the arrow's page. "" (a rule's value among several): neither.
export const tablePart = (key) => ({ tableKey: key || "", pageHref: (key && tablePages.href && tablePages.href(key)) || null });

// tableHrefFor is the table page of the field holding el (its row's
// data-key), with the query (file=, new=1), or "" where there is none.
export function tableHrefFor(el, query) {
  const key = tableKeyOf(el);
  return key && tablePages.href ? tablePages.href(key, query || "") : "";
}

// tableKeyOf is the key whose table page a field holding el opens: its
// box's data-table-key (a key a widget draws inside a block or an item,
// by its place: account_value.contract.glwb[1].utilization_by_age; empty
// for none), else its row's data-key.
export function tableKeyOf(el) {
  const row = el && el.closest ? el.closest("[data-table-key], [data-key]") : null;
  return !row ? "" : row.dataset.tableKey !== undefined ? row.dataset.tableKey : row.dataset.key || "";
}

// BROWSER_ROWS are the rows of a chosen table shown in its details.
const BROWSER_ROWS = 6;

// routeOf is the product or asset class the page shows (#/product/<line>,
// #/asset/<class>): the coverage of a picked table is checked for it.
const routeOf = () => {
  const m = /^#\/(product|asset)\/([^/?]+)/.exec(location.hash);
  return m ? { [m[1] === "product" ? "line" : "cls"]: decodeURIComponent(m[2]) } : {};
};

// tableMetadata are a read table's header lines (name, source, units),
// each a muted line (the table page's Table group).
export function tableMetadata(g) {
  const m = g.metadata || {};
  const lines = [m.name && ["Name", m.name], m.source && ["Source", m.source], m.units && ["Units", m.units]]
    .filter(Boolean).map(([label, text]) => h("div", { class: "muted small", ["data-table-meta-" + label.toLowerCase()]: "" }, label + " ", text));
  // Where an import took it from, the server's one quiet line (XL2b).
  if (g.provenance) lines.push(h("div", { class: "muted small", "data-table-provenance": "", text: g.provenance }));
  return lines;
}

// tablePick is how a table chosen for an input is written (o: dir, cur,
// relative, prefix, as tableBrowser's): cur the file the input names now
// (absolute), at its folder (else dir), same(p) whether p is that file
// (however the input spells it: ../assets/spreads.csv is the listed
// /…/assets/spreads.csv), valueOf(p) the value picking p writes: the
// input's own spelling for its own file, so picking it changes nothing;
// with o.relative another file relative to dir (../assets/spreads2.csv).
export function tablePick(o) {
  const dir = o.dir || "";
  const isAbs = (p) => /^([\\/]|[A-Za-z]:)/.test(p);
  const abs = (p) => (!p || isAbs(p) || !dir ? p : dir.replace(/[\\/]$/, "") + "/" + p);
  const cur = abs(o.cur || "");
  const at = cur ? cur.slice(0, Math.max(cur.lastIndexOf("/"), cur.lastIndexOf("\\"))) : dir;
  const norm = (p) => String(p || "").replace(/\\/g, "/").split("/")
    .reduce((out, x) => (x === ".." && out.length > 1 ? out.slice(0, -1) : x === "." ? out : [...out, x]), []).join("/").replace(/^[a-z]:/, (d) => d.toUpperCase());
  const same = (p) => !!cur && norm(p) === norm(cur);
  const relOf = (p) => {
    if (!o.relative || !dir || !isAbs(p)) return p;
    const a = norm(dir).replace(/\/$/, "").split("/"), b = norm(p).split("/");
    let i = 0;
    while (i < a.length && i < b.length - 1 && a[i] === b[i]) i++;
    return i ? [...a.slice(i).map(() => ".."), ...b.slice(i)].join("/") : p;
  };
  const valueOf = (p) => (o.prefix || "") + (same(p) ? o.cur : relOf(p));
  return { cur, at, same, valueOf, norm };
}

// relTable is the path of a table just picked (picker.js tableIntoModel) as a
// file in the folder dir names it: relTo's, and ../ from a folder beside the
// table's when both are in the model, so they move together.
export function relTable(dir, p) {
  const near = relTo(dir, p);
  return near === p && dir && inModel(p) && inModel(dir.replace(/[\\/]*$/, "/")) ? tablePick({ dir, relative: true }).valueOf(p) : near;
}

// readPicked is the read a table just picked (p) gives an input that holds
// held: held whole when it reads that table already (the base's, made a
// sensitivity's own), its columns and other keys kept (ACT-458); else the
// table alone.
export const readPicked = (dir, held, p) => (held && typeof held === "object" && held.from_table && tablePick({ dir: dir || "", cur: String(held.from_table) }).same(p) ? structuredClone(held) : { from_table: relTable(dir, p) });

// previewGrid is a read table's first rows (g, GET /api/table/grid), a
// declared shape's own headings (UP1c: "Weighted average life (years)")
// over its columns, else the file's.
function previewGrid(g) {
  const rows = g.rows.slice(0, BROWSER_ROWS);
  const words = (g.input && g.input.column_words) || {};
  const headOf = (c) => words[String(c).trim().toLowerCase()] || c;
  return h("div", { class: "kbgrid", "data-browser-grid": "" }, h("table", { class: "sheet" }, h("tr", {}, g.header.map((c) => h("th", { text: headOf(c) }))),
    rows.map((r) => h("tr", {}, g.header.map((_, i) => h("td", { text: r[i] ?? "" })))),
    g.rows.length > rows.length ? h("tr", { class: "tail" }, h("td", { colSpan: g.header.length, text: `… ${g.rows.length - rows.length} more rows` })) : null));
}

// usedLinks are a table's Used by places (GET /api/table/grid's used_by,
// each {words, href}), each a link where it has a page; none, the
// server's words ("Nothing in this model yet").
export function usedLinks(uses, none) {
  if (!uses || !uses.length) return [h("span", { "data-used-none": "", text: none || "" })];
  return uses.map((u) => (u.href ? h("a", { href: u.href, "data-use": u.words, text: u.words }) : h("span", { "data-use": u.words, text: u.words })));
}

// ---- the table browser (CL4b, P26, P27) -------------------------------
//
// tableBrowser(o) is the one table browser: four columns, each narrowing
// the next (Where: This folder, This model, the Library; Group: the
// library's and the model's tags; Table; Details: the name, where it
// comes from, Tagged, Shape, Used by and the first rows), with one search
// box at its head over every table of every place, whose results take the
// place of the Group and Table columns until it is cleared. Every label,
// count and sentence is the server's (GET /api/tables); the details are the
// table page's own describe call (GET /api/table/grid). It never edits a
// table and never hides one.
//
// Opened from an input (Table… in a source menu, the table page's pick):
// a sheet over the page, "Choose a table" with the input's place beside
// it, opening on the table the input names now (else This folder, This
// model, the Library on the input's declared kind). o: dir (the folder the
// input's file is in), cur (the file it names, as written), prefix,
// relative, noNew (no New table…), own (the input keeps its table in its
// own key: a table listed cannot be used, no Choose a file…), shape, anchor.
// It resolves as the drawer did: Use this table {value, same}; Open the
// full table {value, href, same}; New table… {href}; Choose a file…
// {value: "browse"}; Esc, ✕ or a click outside null. A library table is
// copied into the model first (POST /api/library/use).
//
// The Tables view (o.into, an element: no input behind it): the browser
// fills it, This model and the Library, and opens on This model; a model's
// table's foot opens its table page (the first place that uses it, ?file=
// the table), saying first when more than one place uses it; a library
// table's foot adds it to the model. Add CSV files…, at the foot of the
// Where column, copies a file picked from the disk into the model's tables/
// folder (POST /api/tables/add; the picker picks one file at a time) and
// shows it chosen in its group, with the server's one line on what was
// added. Export to Excel…, beside it, writes every table the model uses to
// one workbook (XL2a): the folder browser opens on the model's folder with
// the server's name for the file; the server's one line says how many
// tables went where, with Show in folder, and each named file left out.
export function tableBrowser(o) {
  document.querySelectorAll(".kbrowser[data-browser=sheet]").forEach((d) => d.close && d.close(null));
  const view = !!o.into;
  const pick = tablePick(o);
  const key = view ? "" : tableKeyOf(o.anchor);
  const route = view ? {} : routeOf();
  let done = () => {};
  const promise = view ? null : new Promise((r) => { done = r; });

  const col = (name, label) => h("div", { class: "kbcol", "data-col": name, role: "listbox", "aria-label": label });
  const where = col("where", "Where"), groups = col("group", "Group"), list = col("table", "Tables"), results = col("results", "Search results");
  const whereFoot = h("div", { class: "kbft" });
  const whereBox = h("div", { class: "kbcolwrap" }, where, whereFoot);
  const details = h("div", { class: "kbdet", "data-col": "details" }, h("p", { class: "muted", text: "" }));
  const search = h("input", { type: "search", class: "kbsearch", "data-browser-search": "", "aria-label": "Search every table", placeholder: "Search every table" });
  const close = view ? null : h("button", { type: "button", class: "kbclose", "data-browser-close": "", "aria-label": "Close", text: "✕", onclick: () => finish(null) });
  const forWords = h("span", { class: "kbfor", "data-browser-for": "" });
  const counts = h("span", { class: "kbcounts", "data-browser-counts": "" });
  const head = h("div", { class: "kbhead" }, view ? counts : [h("b", { class: "kbtitle", text: "Choose a table" }), forWords], search, close);
  const cols = h("div", { class: "kbcols" }, whereBox, groups, list, results, details);
  const addNote = h("p", { class: "kbaddnote", "data-browser-added": "", hidden: true });
  const exportNote = h("div", { class: "kbaddnote", "data-browser-exported": "", hidden: true });
  results.hidden = true;
  const panel = h("div", { class: "kbrowser" + (view ? " kbpage" : " kbsheet"), "data-browser": view ? "view" : "sheet", role: view ? "region" : "dialog",
    "aria-modal": view ? null : "true", "aria-label": view ? "Tables" : "Choose a table" }, head, addNote, exportNote, cols);
  const scrim = view ? null : h("div", { class: "kbscrim", "data-browser-scrim": "" });

  let data = null, place = "", group = "", chosen = null, query = "";
  let marked = new Set(); // the tables an import just wrote, shown chosen
  const added = {}; // the server's words on a library table added to the model, by path
  const words = (k) => (data && data.words && data.words[k]) || "";
  const placeOf = (id) => (data ? data.places.find((p) => p.id === id) : null);

  function finish(r) {
    if (view) return;
    document.removeEventListener("keydown", onKey, true);
    document.removeEventListener("mousedown", onDown, true);
    panel.remove();
    if (scrim) scrim.remove();
    if (!r || !r.href) { const a = o.anchor; if (a && a.isConnected) a.focus(); }
    done(r);
  }
  panel.close = finish;
  const onKey = (e) => {
    if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); finish(null); return; }
    if (e.key !== "ArrowDown" && e.key !== "ArrowUp") return;
    const c = document.activeElement && document.activeElement.closest(".kbcol, .kbft");
    if (!c || !panel.contains(c)) return;
    const box = c.closest(".kbcolwrap") || c;
    const bs = [...box.querySelectorAll("button:not(:disabled)")];
    const i = bs.indexOf(document.activeElement);
    e.preventDefault();
    const b = bs[(i + (e.key === "ArrowDown" ? 1 : -1) + bs.length) % bs.length];
    if (b) { b.focus(); if (b.closest("[data-col=table], [data-col=results]")) b.click(); }
  };
  const onDown = (e) => { if (!panel.contains(e.target) && !e.target.closest("dialog")) finish(null); };

  // The Where column: the places, and from an input New table… and
  // Choose a file… at its foot.
  const drawWhere = () => {
    fill(where, data.places.map((p) => h("button", { type: "button", role: "option", class: "kbi" + (p.id === place && !query.trim() ? " on" : ""), "data-place": p.id,
      onclick: () => { place = p.id; group = firstGroup(p); chosen = null; query = search.value = ""; draw(); } }, h("span", { text: p.label }), h("em", { "aria-hidden": "true", text: "›" }))));
    if (view) {
      fill(whereFoot, data.model ? [h("button", { type: "button", class: "kblink", "data-browser-add-csv": "", text: "Add CSV files…", onclick: addCSV }),
        h("button", { type: "button", class: "kblink", "data-browser-export": "", text: "Export to Excel…", onclick: exportExcel }),
        h("button", { type: "button", class: "kblink", "data-browser-import": "", text: "Import from Excel…", onclick: () => importFrom(false) }),
        h("button", { type: "button", class: "kblink", "data-browser-reimport": "", text: "Re-import from a workbook…", onclick: () => importFrom(true) })] : null);
      return;
    }
    const newHref = o.noNew || !key || !tablePages.href ? "" : tablePages.href(key, "?new=1");
    fill(whereFoot, newHref ? h("button", { type: "button", class: "kblink", "data-browser-new": newHref, text: "New table…", onclick: () => finish({ href: newHref }) }) : null,
      o.own ? null : h("button", { type: "button", class: "kblink", "data-browser-browse": "", "data-value": "browse", text: "Choose a file…", onclick: () => finish({ value: "browse" }) }));
  };
  // addCSV picks a CSV file and adds it to the model's tables folder; the
  // server's line says what was added (and what was not, and why).
  const addCSV = async () => {
    const f = await pickFile({ title: "Add CSV files" });
    if (!f) return;
    const r = await api.tablesAdd([f]).catch(() => null);
    if (!r) return; // the server's reason is in the banner
    // Only the current result's notice shows (12-01 N15).
    exportNote.hidden = true;
    addNote.textContent = r.words || "";
    addNote.hidden = !r.words;
    const first = (r.files || []).find((x) => x.file);
    await load(first ? first.file : "", "model");
  };
  // exportExcel asks where (the folder browser on the model's folder, the
  // server's file name) and writes the workbook; the server's line says
  // what went where, each named file left out on a line of its own.
  const exportExcel = async () => {
    const at = await api.tablesExportStart().catch(() => null);
    if (!at) return; // the server's reason is in the banner
    const to = await pickFile({ start: at.dir, title: "Export to Excel", name: at.name, action: "Export" });
    if (!to) return;
    const r = await api.tablesExport(to.dir, to.name).catch(() => null);
    if (!r) return;
    fill(exportNote, h("span", { "data-export-words": "", text: r.words + " " }),
      h("button", { type: "button", class: "kblink", "data-export-show": "", text: "Show in folder", onclick: () => api.reveal(r.file) }),
      (r.notes || []).map((n) => h("div", { "data-export-note": "", text: n })));
    exportNote.hidden = false;
    addNote.hidden = true;
  };
  // importFrom imports a workbook's tables (XL2b): a re-import first picks
  // the workbook the model's tables came from (the server's list), then the
  // new file; the report opens on a sheet over the page (importReport) and,
  // applied, the browser shows the changed tables chosen, with the
  // server's one line of what was done.
  const importFrom = async (again) => {
    let old = "";
    if (again) {
      old = await pickWorkbook(data.workbooks || [], words);
      if (!old) return;
    }
    const f = await pickFile({ title: again ? "Choose the new copy of " + old : "Import from Excel" });
    if (!f) return;
    const done = await importReport(f, old);
    if (!done) return;
    exportNote.hidden = true;
    addNote.textContent = done.words || "";
    addNote.hidden = !done.words;
    marked = new Set(done.written || []);
    await load((done.written || [])[0] || "", "model");
  };
  const firstGroup = (p) => {
    const t = p.tables.find((x) => x.now);
    if (t) return t.group;
    const g = (p.groups || []).find((x) => !x.heading && p.tables.some((t2) => t2.group === x.id));
    return g ? g.id : "";
  };
  const drawGroups = () => {
    const p = placeOf(place);
    fill(groups, p ? p.groups.map((g) => (g.heading ? h("div", { class: "kbh", text: g.label })
      : h("button", { type: "button", role: "option", class: "kbi" + (g.sub ? " sub" : "") + (g.id === group ? " on" : "") + (g.mono ? " mono" : ""), "data-group": g.id, title: g.mono ? g.label : null,
        onclick: () => { group = g.id; chosen = null; draw(); } }, h("span", { text: g.label }), h("em", { "aria-hidden": "true", text: "›" })))) : null);
  };
  const row = (t, found) => {
    const imported = t.place === "model" && marked.has(t.path);
    const b = h("button", { type: "button", role: "option", class: "kbi" + ((chosen && chosen.path === t.path && chosen.place === t.place) || imported ? " sel" : ""), "data-table": t.path, "data-place-of": t.place,
      "data-imported": imported ? "" : null, title: t.file_name },
    h("span", { class: t.mono ? "mono" : "", text: t.name }), found ? h("small", { "data-found": "", text: t.found }) : null,
    t.small ? h("small", { class: found ? "kbsmall" : "", "data-small": t.small, text: t.small }) : null);
    b.onclick = () => { marked = new Set(); choose(t); };
    b.ondblclick = () => { const u = details.querySelector("[data-browser-use]:not(:disabled)"); if (u) u.click(); };
    return b;
  };
  const drawTables = () => {
    const p = placeOf(place);
    if (!p) { fill(list); return; }
    const ts = p.tables.filter((t) => !group || t.group === group);
    fill(list, ts.length ? ts.map((t) => row(t, false)) : h("p", { class: "muted kbempty", "data-browser-empty": "", text: p.empty || "" }));
  };
  // The search: every table of every place, by name, file name, tag and
  // source (the server's words for each), a file This folder and This
  // model both list said once, under This model.
  const drawResults = () => {
    const q = query.trim().toLowerCase();
    const inModel = new Set((placeOf("model") || { tables: [] }).tables.map((t) => t.path));
    const hits = [];
    for (const p of data.places) for (const t of p.tables) {
      if (p.id !== "model" && p.id !== "library" && inModel.has(t.path)) continue;
      if (t.search.includes(q)) hits.push(t);
    }
    fill(results, hits.length ? hits.map((t) => row(t, true)) : h("p", { class: "muted kbempty", "data-browser-empty": "", text: words("no_results") }));
  };
  const draw = () => {
    const searching = !!query.trim();
    groups.hidden = list.hidden = searching;
    results.hidden = !searching;
    cols.classList.toggle("searching", searching);
    drawWhere();
    if (searching) drawResults();
    else { drawGroups(); drawTables(); }
    if (!chosen) fill(details, h("p", { class: "muted", "data-browser-pick": "", text: words("pick") }));
  };
  search.oninput = () => { query = search.value; draw(); };

  // choose shows a table's details: the table page's describe call, then
  // its foot.
  const choose = async (t) => {
    chosen = t;
    panel.querySelectorAll("[data-table].sel").forEach((b) => b.classList.remove("sel"));
    panel.querySelectorAll(`[data-table="${CSS.escape(t.path)}"][data-place-of="${t.place}"]`).forEach((b) => b.classList.add("sel"));
    const lib = t.place === "library";
    const kv = (label, body, attr) => [h("span", { text: label }), h("div", { [attr]: "" }, body)];
    const shape = h("span", { text: "…" }), used = h("div", { class: "kbused" }, "…");
    const why = h("p", { class: "kbwhy", "data-browser-why": "", hidden: true });
    const note = h("span", { class: "kbnote", "data-browser-note": "" });
    const acts = h("div", { class: "kbacts" }, note);
    const gridBox = h("div", {});
    const provenance = h("p", { class: "muted small", "data-browser-provenance": "", hidden: true });
    fill(details, h("h3", { "data-browser-name": "", text: t.name }), h("p", { "data-browser-where": "", text: t.where }), provenance,
      h("div", { class: "kbkv" }, ...kv("Tagged", t.tagged, "data-browser-tagged"), ...(t.folder ? kv("Folder", t.folder, "data-browser-folder") : []), h("span", { text: "Shape" }), h("div", { "data-browser-shape": "" }, shape),
        h("span", { text: "Used by" }), h("div", { "data-browser-used": "" }, used)), gridBox, why, acts);
    const [g, chk] = await Promise.all([(lib ? api.tableLibraryGrid(t.path) : api.tableGrid(t.path, key, route.cls)).catch((e) => ({ error: String(e.message || e) })),
      !lib && key && route.line ? api.rateTableCheck({ line: route.line, key, file: t.path }).catch(() => null) : Promise.resolve(null)]);
    if (chosen !== t || !panel.isConnected) return;
    if (!g || g.error) {
      shape.textContent = "";
      fill(used);
      why.hidden = false;
      why.textContent = t.missing ? t.small : `${t.file_name} can't be read: ${(g && g.error) || "no answer"}.`;
      foot(t, acts, note, why.textContent, null);
      return;
    }
    shape.textContent = g.shape || g.summary || "";
    provenance.textContent = g.provenance || "";
    provenance.hidden = !g.provenance;
    fill(used, ...usedLinks(g.used_by, words("used_none")));
    gridBox.replaceWith(previewGrid(g));
    const generic = !g.input || !g.input.shape;
    const own = !!o.own || !!(g.input && g.input.own_only);
    const reason = view ? "" : own ? words("own_only") : generic && chk && (chk.errors || []).length ? chk.errors[0] : "";
    if (reason) { why.hidden = false; why.textContent = reason; }
    foot(t, acts, note, reason, g);
  };
  // foot is the details' foot: from an input, Open the full table and Use
  // this table (a library table's note said once); in the Tables view, Open
  // the full table (a shared table's note first) or, for a library table,
  // Add to this model.
  const foot = (t, acts, note, reason, g) => {
    const lib = t.place === "library";
    const btn = (label, attr, primary, run) => h("button", { type: "button", class: primary ? "primary" : "", [attr]: "", text: label, onclick: run });
    if (view) {
      if (lib) {
        note.textContent = added[t.path] || words("read_only");
        acts.append(btn("Add to this model", "data-browser-add", true, async (e) => {
          const b = e.currentTarget;
          b.disabled = true;
          const r = await api.libraryUse(t.path).catch(() => null);
          if (!r) { b.disabled = false; return; }
          added[t.path] = r.words; // said once the details are drawn again
          await load(t.path);
        }));
        return;
      }
      // The first place with a table page opens it; a table used only
      // where no page shows it says so (never that nothing names it).
      const uses = (g && g.used_by) || [];
      const to = uses.find((u) => u.table_href);
      note.textContent = t.missing ? "" : to ? t.shared || "" : uses.length ? [t.shared, words("elsewhere")].filter(Boolean).join(" ") : words("no_page");
      const open = btn("Open the full table", "data-browser-open", true, () => { location.hash = to.table_href + "?file=" + encodeURIComponent(t.path); });
      open.disabled = !to || t.missing;
      acts.append(open);
      return;
    }
    if (lib) note.textContent = (g && g.use_words) || words("use_library");
    const usable = !reason && !!g;
    const open = btn("Open the full table", "data-browser-open", false, () => take(t, true));
    open.disabled = !usable || !key || !tablePages.href || !tablePages.href(key);
    const use = btn("Use this table", "data-browser-use", true, () => take(t, false));
    use.disabled = !usable;
    acts.append(open, use);
  };
  // take uses the chosen table (a library table copied into the model
  // first) and, asked, opens its page.
  const take = async (t, page) => {
    let p = t.path;
    if (t.place === "library") {
      const r = await api.libraryUse(t.path).catch(() => null);
      if (!r) return; // the server's reason is in the banner
      p = r.file;
    }
    const same = pick.same(p);
    // (A table listed from a folder outside the model is copied in too.)
    if (!same && !(p = await tableIntoModel(p))) return;
    if (!page) { finish({ value: pick.valueOf(p), same }); return; }
    const href = key && tablePages.href ? tablePages.href(key, same || tablePages.separate ? "" : "?file=" + encodeURIComponent(p)) : "";
    finish({ value: pick.valueOf(p), href, same });
  };

  // load reads the places (again after Add to this model, keeping what is
  // chosen: keep, a library table's path; after Add CSV files…, in, the
  // place the added file is chosen in, on its group).
  const load = async (keep, inPlace) => {
    const q = view ? { view: 1 } : { folder: pick.at || "", cur: pick.cur || "", key, line: route.line || "", class: route.cls || "" };
    const r = await api.tables(q).catch((e) => ({ error: String(e.message || e) }));
    if (!panel.isConnected) return;
    if (!r || r.error) { fill(details, h("p", { class: "muted", text: (r && r.error) || "" })); return; }
    data = r;
    forWords.textContent = r.for || "";
    counts.textContent = r.counts || "";
    if (keep || inPlace) {
      if (inPlace && placeOf(inPlace)) {
        place = inPlace;
        query = search.value = "";
        const t0 = placeOf(place).tables.find((x) => x.path === keep);
        group = t0 ? t0.group : firstGroup(placeOf(place));
        chosen = null;
      }
      const t = placeOf(place) && placeOf(place).tables.find((x) => x.path === keep);
      draw();
      if (t) choose(t);
      return;
    }
    place = r.open.place;
    group = r.open.group || "";
    draw();
    const now = r.open.path && placeOf(place) ? placeOf(place).tables.find((x) => x.path === r.open.path) : null;
    if (now) choose(now);
    const b = panel.querySelector("[data-col=table] button.sel") || panel.querySelector("[data-col=table] button") || panel.querySelector("[data-col=where] button.on");
    if (b && !view) b.focus();
  };

  fill(details, h("p", { class: "muted", text: "Reading the tables…" }));
  if (view) {
    fill(o.into, panel);
    panel.addEventListener("keydown", onKey);
  } else {
    document.body.append(scrim, panel);
    document.addEventListener("keydown", onKey, true);
    document.addEventListener("mousedown", onDown, true);
    search.focus();
  }
  load();
  return view ? panel : promise;
}

// pickWorkbook asks which workbook a re-import brings in again (D9): the
// workbooks the model's tables record (GET /api/tables' workbooks, each
// {name, words}), the first chosen. Resolves to its file name, or "" when
// canceled; with none, says so (the server's words).
async function pickWorkbook(list, words) {
  if (!list.length) {
    await modal({ title: "Re-import from a workbook", body: h("p", { "data-reimport-none": "", text: words("reimport_none") }) });
    return "";
  }
  let pick = list[0].name;
  const rows = list.map((w, i) => h("label", { class: "kimpick", "data-reimport-workbook": w.name },
    h("input", { type: "radio", name: "kimpick", value: w.name, checked: i === 0, onchange: () => { pick = w.name; } }),
    h("span", { class: "kimname", text: w.name }), h("small", { class: "muted", text: w.words })));
  const ok = await modal({ title: "Re-import from a workbook", body: [h("p", { text: words("reimport_pick") }), h("div", { class: "kimpicks" }, rows)],
    actions: [{ label: "Cancel" }, { label: "Choose the new file…", primary: true, value: true }] });
  return ok ? pick : "";
}

// importReport shows what importing the workbook at path would do (POST
// /api/tables/import; old: the old workbook's file name for a re-import),
// on a sheet over the page: the server's sections as given, "Your edits to
// these tables will be lost" first in its own amber box (D10), the
// unchanged tables' names behind a disclosure, and at its foot Cancel and
// the server's apply button ("Import 5 tables", "Re-import and overwrite 3
// edited tables"). Applying writes it (POST /api/tables/import/apply, the
// overwrite chosen by that button, for the edited tables it showed; a
// table edited meanwhile writes nothing and the report opens again).
// Resolves to the apply's answer ({words, written}), or null when canceled
// or nothing was applied.
export async function importReport(path, old) {
  const r = await api.tablesImport(path, old).catch(() => null);
  if (!r) return null; // the server's reason is in the banner
  const body = h("div", { class: "kimreport", "data-import-report": "" });
  for (const s of r.sections || []) {
    const lines = h("ul", { class: "kimlines" }, (s.lines || []).map((l) => h("li", { "data-import-line": l.text },
      h("span", { text: l.text }), ...(l.sub || []).map((x) => h("div", { class: "kimsub", text: x })))));
    const more = s.more && s.more.length
      ? h("details", { class: "kimmore", "data-import-more": "" }, h("summary", { text: "Their names" }), h("ul", { class: "kimlines" }, s.more.map((m) => h("li", { text: m }))))
      : null;
    const parts = [h("h3", { text: s.heading }), lines, more];
    body.append(s.loud ? Object.assign(note("warn", ...parts), { className: "note warn kimloud" }) : h("section", { class: "kimsec" }, ...parts));
    body.lastChild.dataset.importSection = s.id;
  }
  if (r.nothing) body.append(h("p", { class: "muted", "data-import-nothing": "", text: r.nothing }));
  let res = null;
  // The apply names the edited tables this report showed: any other set
  // found then (a table edited meanwhile) writes nothing, and the report is
  // shown again.
  const edited = (r.tabs || []).filter((t) => t.category === "edited").map((t) => t.file);
  const apply = async () => {
    res = await api.tablesImportApply(path, old, edited).catch(() => null);
    return !!res; // a refusal keeps the sheet open, its reason in the banner
  };
  const actions = r.button ? [{ label: "Cancel" }, { label: r.button, primary: true, value: true, run: apply }] : [{ label: "Close" }];
  const done = await modal({ title: r.title, wide: true, body, actions });
  if (done && res && res.reopen) return importReport(path, old);
  return done && res && !res.stopped ? res : null;
}

// blankShort is a blank meaning as an empty field shows it, keeping its
// sense (UI02_4): up to its first bracket or semicolon ("none (a rate of
// 0)" is "none"); whole when that fits in BLANK_MAX characters ("0, or the
// sum of the strategy values"); a bare head before a colon ("none: a policy
// runs to the end of the mortality table") gives way to what follows it;
// else cut at the last comma or colon that fits ("a rate of 0, re-declared
// every month"), or with an ellipsis (the field clips what does not fit).
// The full text is its tooltip.
const BLANK_MAX = 48;
// PICK starts the text of an in-force source no column feeds yet.
const PICK = "pick a column";
export function blankShort(text) {
  const t = String(text || "").trim().replace(/\.$/, "");
  let s = t.split(/ \(|;/)[0].trim();
  const bare = s.match(/^(none|0|1|yes|no):\s+(.+)$/);
  if (bare) s = bare[2];
  if (s.length <= BLANK_MAX) return s;
  const cut = Math.max(s.lastIndexOf(", ", BLANK_MAX), s.lastIndexOf(": ", BLANK_MAX));
  if (cut > 0) return s.slice(0, cut);
  return s.slice(0, BLANK_MAX - 1).trimEnd() + "…";
}

// SENS_TABS are a source field's tab words in sensitivity mode's own
// states.
const SENS_TABS = { base: "Base", scale: "Scale ×", add: "Add +", value: "Value" };

// operandOf reads an operand as typed: a number, "10%" as 0.1 (said so in
// the result line: "× 0.1", never read as 1.1); blank is no operand (x
// null); bad when it is not a number.
export function operandOf(text) {
  const t = String(text ?? "").trim();
  if (t === "") return { x: null, bad: false };
  const pct = /%$/.test(t);
  const x = num(pct ? t.slice(0, -1) : t);
  if (x === null || Number.isNaN(x)) return { x: null, bad: true };
  return { x: pct ? x / 100 : x, bad: false };
}

// opIdentity: an operand that changes nothing (Scale 1, Add 0; blank).
const opIdentity = (state, x) => x === null || (state === "scale" ? x === 1 : x === 0);

// baseWords is a sensitivity state with its Base words filled: the base's
// own (s.base), else the field's text at rest (a column's or a table's
// name, a typed value, its blank meaning).
function baseWords(s, o) {
  if (s.base) return s;
  const rest = o.value != null && String(o.value) !== "" ? String(o.value) : o.blankMeaning ? blankShort(o.blankMeaning) : o.defaultText || "none";
  return { ...s, base: rest, state: s.state };
}

// revertAsked asks before Base drops what the field holds (as Varies by's
// × asks). along are the names of the inputs that go back with it.
export const revertAsked = (name, along = []) => modal({ title: "Back to the base?", body: h("p", { text: along.length
  ? `${[name || "This input", ...along.slice(0, -1)].join(", ")} and ${along[along.length - 1]} go back to the base's values: what this sensitivity sets for them is dropped.`
  : `${name || "This input"} goes back to the base's value: what this sensitivity sets for it is dropped.` }),
  actions: [{ label: "Cancel" }, { label: "Use the base", primary: true, value: true }] });

// sourceField(o) is the default input of a scalar: a 260px box with its
// source tab (o.sources: which of value, inforce, table it offers; a tab
// with one source is a plain label), the value or the linked name (mono,
// cut with an ellipsis, the full name its title) and its unit tab. o.mode
// is the source now ("value" | "inforce" | "table"), o.value the number as
// typed (value) or the name (in-force column, table); o.columns the
// in-force file's columns, o.tables the model's named tables (each
// {value, label}, or a string), o.more extra menu items ([{label, run}]).
// o.onValue(text) on each edit of a typed value (its error, a string, from
// o.check(text)); o.onSource(mode, name) on a source picked from the tab's
// menu or typed as a token: @name an in-force column, #name a table.
// States: linked (the source is not Default, a typed Value included:
// tinted, TB2a D11; not a typed name or month, o.text), inherited
// (o.inherited: gray, value muted), error (o.error: red border; its
// message is the row's, under the label), disabled (o.disabled).
// The choice source field (UI01_4e): with o.options ([{value, label}]),
// Value is a dropdown of the choice's options in the field's body, not a
// number box; o.onValue(value) on a pick ("" for none, while o.blank names
// the empty entry). A column entry may be {value, label, disabled, small}
// (widgets.js inforceColumns), listed in the In-force column flyout.
// A blank (UI02_2d): o.blankMeaning is the field's declared blank meaning
// (its schema row's Blank: "none", "no deaths", "0"). An empty field shows
// its short form (blankShort) in muted text; a typed value, 0 included, is
// in ink. It stands in for o.placeholder, and for the name of a linked
// source that is not set (an unmapped in-force column, a table with no
// file). One place decides a blank: this function. o.wideUnit: a unit
// written in full words ("share of the reserve"): its tab wider and the
// box wider by that and 40px more, so a blank's words in full fit in the
// value's box ("Blank: the reserve itself"); every wide tab is one width,
// so wide rows line up with each other.
// Amber (TB2a, D12): o.tableHref, the table's own page where it has one
// (the tooltip's "Open the table"). o.coverage, on a field on Table, is the coverage
// check's request (POST /api/rate-table/check: {line, key, file, columns,
// shape, between}, or an asset class's {portfolio, class, key, file});
// when the check finds records with no row the field draws the warn
// state (warnField). Asked once the field is drawn, never blocking it.
// o.own: the words for a setting not typed that is each product's own (ui.js
// ownPart), said in place of Default, its tab Base.
// Sensitivity mode (SN2a, P2–P6): o.sensitivity is the field's state on a
// sensitivity's page, s, read as the field is drawn:
//   s.state: "base" (the sensitivity does not change it: grayed, the base's
//     value read only), "scale" or "add" (the box holds the operand),
//     "value" (Value picked, nothing typed yet: an empty box), or "" (the
//     field's own source, o.mode: a Value, Default (blanked on purpose),
//     an In-force column, a Table, Varies by);
//   s.base: what the base has, in words ("6%", "each product's own"); ""
//     draws the field's own text at rest (o.value, or its blank meaning)
//     as Base; s.baseTitle its tooltip ("from liability_assumptions.yaml",
//     each product's own);
//   s.canScale, s.canAdd: the menu offers Scale ×, Add +; s.operand the
//     operand now, s.unit Add's unit (else o.unit), s.result the words for
//     the operator now (the server's), s.ask(op, x) a promise of the words
//     for another operand (asked debounced as it is typed);
//   s.every: an every-product page (Value starts blank, "type a value for
//     every product"); s.same(text): a typed Value equal to the base's
//     (drawn untinted, nothing written: P6);
//   s.lose: going back to Base loses a typed value, rules or a table pick
//     (asks first); s.along the names of the inputs that go back with it
//     and lose theirs (asked too); s.pick(v) takes "base", "scale", "add", "value",
//     "default" (none, on purpose); s.operandSet(x) each operand typed.
// Tinted (.linked) when and only when the sensitivity changes the input
// (P5): any state but Base, but an operator equal to its identity or a
// Value equal to the base's. el.note is the row's small line on Scale and
// Add (the result), placed under the row's label once drawn.
// Returns the element, with el.input the value's box (null when linked).
export function sourceField(o) {
  const s = o.sensitivity || null;
  const sst = s ? s.state || "" : "";
  const mode = o.mode || "value";
  // Default (UI03): the key left blank, showing what blank means, read
  // only and untinted; picking Value types one.
  const dflt = mode === "default";
  const linked = mode !== "value" && !dflt;
  // Purple means set (TB2a, D11): every source but Default, a typed Value
  // included (its box stays editable inside the tint); an empty Value box
  // is blank, white as Default is.
  // o.text: a typed name or month (a deal name, a start month), not a
  // number or a rate: its typed Value stays untinted (decided 2026-11-09:
  // purple for numbers and rates only, for now).
  const filled = (x) => String(x ?? "").trim() !== "" && !o.text;
  // In a sensitivity a typed Value equal to the base's changes nothing.
  const sameAsBase = (x) => !!(s && s.same && s.same(String(x ?? "")));
  const opState = sst === "scale" || sst === "add";
  const tinted = s && sst ? opState && !opIdentity(sst, operandOf(s.operand).x)
    : s && dflt ? true
      : linked || (mode === "value" && filled(o.value) && !sameAsBase(o.value));
  const offers = (o.sources || ["value"]).filter((s) => SOURCES[s]);
  const el = h("div", { class: "num" + (tinted ? " linked" : "") + (o.inherited && !s ? " inh" : "") + (o.error ? " err" : "") + (o.disabled ? " dis" : "") + (o.wideUnit ? " wideunit" : ""),
    "data-source": sst || mode, "data-field": o.name || null, "data-text": o.text ? "" : null, "data-sens": s ? sst || mode : null });
  const names = (list) => (list || []).map((x) => (typeof x === "string" ? { value: x, label: x } : x));
  // sensPick is a menu's pick in sensitivity mode: Base, Scale, Add,
  // Default, and Value from Base, Scale or Add are the page's (s.pick);
  // the rest the field's own.
  // (Any pick lets go of text the box could not read.)
  const sensPick = (pick) => (!s ? (v) => { if (v) forget(el); return pick(v); } : async (v) => {
    if (!v) return;
    if (v === "base") {
      if (sst === "base") return;
      const along = s.along || [];
      if ((s.lose || along.length) && !(await revertAsked(o.name, along))) return;
      forget(el);
      return s.pick("base", true);
    }
    forget(el);
    if (v === "scale" || v === "add") return sst === v ? undefined : s.pick(v);
    if (v === "default") return s.pick("default");
    if (v === "value" && (["base", "scale", "add"].includes(sst) || (!sst && dflt))) return s.pick("value");
    return pick(v);
  });
  const pickSource = (anchor) => {
    const ts = names(o.tables);
    const { items, opt } = sourceMenu({ mode, noDefault: !s, noValue: !offers.includes("value"), columns: offers.includes("inforce") ? names(o.columns) : false,
      columnOn: (c) => mode === "inforce" && o.value === c.value, blank: o.blankMeaning ? blankShort(o.blankMeaning) : "",
      tables: offers.includes("table") ? [{ heading: "Table" }, ...(ts.length ? ts.map((t) => ({ label: t.label, value: "table:" + t.value, on: mode === "table" && o.value === t.value, title: t.value })) : [{ label: "No tables yet", value: "", disabled: true }])] : null,
      tablesAsIs: true, varies: (o.more || []).some((x) => x.label === SOURCE_MENU.varies) ? { small: ((o.more || []).find((x) => x.label === SOURCE_MENU.varies) || {}).small } : false, more: o.more || [],
      sensitivity: s ? baseWords(s, o) : null });
    menuAt(anchor, items, sensPick((v) => {
      if (!v) return;
      if (v === "value") return o.onSource && o.onSource("value", "");
      if (v.startsWith("more:")) return (o.more || []).find((x) => "more:" + x.label === v)?.run(anchor);
      const [kind, ...rest] = v.split(":");
      o.onSource && o.onSource(kind, rest.join(":"));
    }), opt);
  };
  // openMenu opens the tab's menu (from the tab, or a Base field's value).
  const openMenu = async (at) => {
    if (!o.menu) return pickSource(at);
    const m = await o.menu();
    menuAt(at, s ? sensItems(baseWords(s, o), sst || mode, m.items) : m.items, sensPick(m.pick), m.opt || {});
  };
  // o.menu(): the tab's own menu ({items, pick}), read when it opens (a
  // table file's: the tables beside it); o.tab the tab's word.
  // o.pick: a menu even with one source (an In-force pick's columns).
  const menued = offers.length > 1 || (o.more || []).length || o.menu || o.pick || s;
  const tabWord = sst ? SENS_TABS[sst] : o.tab || (dflt && o.own ? SENS_TABS.base : SOURCES[mode]);
  const tabText = tabWord + (menued ? " ▾" : "");
  const tab = menued
    ? h("button", { type: "button", class: "src", "aria-haspopup": "menu", "aria-label": (o.name || "Value") + ": source", disabled: !!o.disabled,
      onclick: (e) => openMenu(e.currentTarget) }, tabText)
    : h("span", { class: "src", text: o.tab || SOURCES[mode] });
  el.append(tab);
  let input = null;
  if (sst === "base") {
    // Base (P3): the base's value, read only and grayed; nothing to type
    // yet, so clicking it (or Enter on it) opens the menu.
    const w = baseWords(s, o);
    // A list by year on Base (o.tableHref): its words open its table
    // page, as the same list's do on the product; the tab has the menu.
    const v = o.tableHref ? h("a", { class: "txt sbase", href: o.tableHref, title: w.baseTitle || null, "data-base": "", "data-table-open": "", text: w.base }) : h("span", { class: "txt sbase", role: "button", tabIndex: 0, "aria-haspopup": "menu", "aria-label": (o.name || "Value") + ": base, " + w.base,
      title: w.baseTitle || null, "data-base": "", text: w.base,
      onclick: (e) => openMenu(e.currentTarget), onkeydown: (e) => { if (e.key === "Enter" || e.key === " " || e.key === "ArrowDown") { e.preventDefault(); openMenu(e.currentTarget); } } });
    el.append(v);
  } else if (opState) {
    // Scale × or Add + (P4): the operand in the box, the result the row's
    // small line (the server's words, asked as it is typed).
    const note = h("small", { class: "help sresult", "data-sens-result": "" });
    const said = (x, text) => { note.textContent = opIdentity(sst, x) ? "no change yet" : text || ""; };
    said(operandOf(s.operand).x, s.result);
    let timer = 0, asked = 0;
    // Undone, the operand and its words are as they were.
    const was = operandOf(s.operand).x;
    const put = typing((x) => s.operandSet && s.operandSet(x), () => s.operandSet && s.operandSet(was));
    const undo = () => {
      put(NaN);
      const x = operandOf(s.operand).x;
      if (s.ask && !opIdentity(sst, x)) s.ask(sst === "scale" ? "times" : "plus", x).catch(() => null);
    };
    input = h("input", { type: "text", inputMode: "decimal", value: s.operand ?? (sst === "scale" ? "1" : "0"), spellcheck: false, disabled: !!o.disabled,
      "aria-label": (o.name || "Value") + (sst === "scale" ? ": scale by" : ": add"), "data-operand": sst,
      oninput: () => {
        const { x, bad } = operandOf(input.value);
        el.classList.toggle("err", bad);
        if (bad) { clearTimeout(timer); note.classList.remove("pending"); note.textContent = `Must be a number — you typed ${input.value.trim()}`; asked++; return undo(); }
        put(x);
        el.classList.toggle("linked", !opIdentity(sst, x));
        clearTimeout(timer);
        if (opIdentity(sst, x)) { asked++; note.classList.remove("pending"); return said(x); }
        // While asked, the line keeps its last words, muted.
        note.classList.add("pending");
        const n = ++asked;
        timer = setTimeout(async () => {
          const text = s.ask ? await s.ask(sst === "scale" ? "times" : "plus", x).catch(() => null) : null;
          if (n !== asked) return;
          note.classList.remove("pending");
          if (text != null) said(x, text);
        }, 200);
      } });
    el.append(input);
    el.note = note;
  } else if (sst === "value" && !o.options) {
    // Value picked, nothing typed yet (P6): an empty box; typed, it is the
    // field's Value (o.onValue); left blank, the field is on Base again.
    input = h("input", { type: "text", inputMode: "decimal", value: "", spellcheck: false, disabled: !!o.disabled, "aria-label": o.name || "Value",
      placeholder: s.every ? "type a value for every product" : o.blankMeaning ? blankShort(o.blankMeaning) : "",
      oninput: () => { el.classList.toggle("linked", filled(input.value) && !sameAsBase(input.value)); o.onValue && o.onValue(input.value); },
      onblur: () => { if (input.value.trim() === "") setTimeout(() => { if (el.isConnected && s.state === "value") s.pick("base"); }, 0); } });
    el.append(input);
  } else if (dflt && sst !== "value") {
    // The default, read only; typing in the box starts a Value (the tab
    // turns to Value), so the default itself is never edited.
    const contract = o.blankDefault;
    const effect = contract ? contract.value + (contract.help ? " (" + contract.help + ")" : "") : "";
    const text = o.own ? o.own : contract ? "blank — runs as " + effect : o.defaultText || (o.blankMeaning ? blankShort(o.blankMeaning) : "none");
    input = h("input", { type: "text", inputMode: "decimal", value: "", readOnly: true, placeholder: text, "aria-label": o.name || "Value", "data-default": "",
      title: o.own ? `${o.own[0].toUpperCase() + o.own.slice(1)}. Type a value to set it on every product; for none, type 0.` : contract ? text : "Default" + (o.blankMeaning ? ": " + o.blankMeaning : "") + ". Type to give a value.", disabled: !!o.disabled, spellcheck: false,
      onfocus: () => { input.readOnly = false; },
      onblur: () => { if (input.value.trim() === "") input.readOnly = true; },
      oninput: () => {
        el.classList.toggle("linked", filled(input.value));
        if (el.dataset.source === "default" && input.value.trim() !== "") {
          el.dataset.source = "value";
          const t = el.querySelector(".src");
          if (t) t.firstChild.textContent = SOURCES.value + (menued ? " ▾" : "");
          delete el.dataset.blank;
        }
        o.onValue && o.onValue(input.value);
      } });
    el.dataset.blank = "";
    el.append(input);
  } else if ((!linked || sst === "value") && o.options) {
    el.classList.add("choice");
    const opts = names(o.options);
    // (Value picked in a sensitivity, nothing chosen yet: as the number
    // box, the field is on Base again when it is left so.)
    const cur = sst === "value" ? "" : o.value ?? "";
    if (cur !== "" && !opts.some((x) => x.value === cur)) opts.push({ value: cur, label: cur.replace(/_/g, " ") });
    input = h("select", { "aria-label": o.name || "Value", disabled: !!o.disabled, "aria-invalid": o.error ? "true" : null,
      onchange: () => o.onValue && o.onValue(input.value) },
      [...(o.blank !== undefined || cur === "" ? [h("option", { value: "", text: o.blank || (o.blankMeaning ? blankShort(o.blankMeaning) : "—") })] : []), ...opts.map((x) => h("option", { value: x.value, text: x.label }))]);
    input.value = cur;
    if (cur === "") input.classList.add("blank");
    if (sst === "value") input.addEventListener("blur", () => { if (input.value === "") setTimeout(() => { if (el.isConnected && s.state === "value") s.pick("base"); }, 0); });
    input.addEventListener("change", () => { input.classList.toggle("blank", input.value === ""); el.classList.toggle("linked", input.value !== ""); });
    el.append(input);
  } else if (linked) {
    // An in-force source with no column is an open choice, not a value:
    // it says so first (then what blank means), untinted.
    const unpicked = mode === "inforce" && !o.value;
    if (unpicked) el.classList.add("unmapped");
    const blankText = unpicked ? PICK + (o.blankMeaning ? " · " + blankShort(o.blankMeaning) : "")
      : !o.value && o.blankMeaning ? blankShort(o.blankMeaning) : "";
    // A field on Table opens its table's page when clicked (TB2b, D4).
    const opens = mode === "table" && o.tableHref && o.value;
    el.append(h(opens ? "a" : "span", { class: "txt" + (blankText ? " blank" : ""), href: opens ? o.tableHref : null, "data-table-open": opens ? "" : null,
      title: opens ? o.value + " · open the table" : o.value || (o.blankMeaning && blankText ? (unpicked ? "Pick the column it is read from. " : "") + "Blank: " + o.blankMeaning : unpicked ? "Pick the column it is read from" : ""), "data-linked": o.value || "", text: o.value || blankText }));
    if (blankText) el.dataset.blank = "";
  } else {
    input = h("input", { type: "text", inputMode: "decimal", value: o.value ?? "", "aria-label": o.name || "Value", placeholder: o.blankMeaning ? blankShort(o.blankMeaning) : o.placeholder || "",
      title: o.blankMeaning ? "Blank: " + o.blankMeaning : null, disabled: !!o.disabled, spellcheck: false, "aria-invalid": o.error ? "true" : null,
      oninput: () => {
        const t = input.value.trim();
        el.classList.toggle("linked", filled(t) && !sameAsBase(t));
        if (/^[@#]/.test(t)) return; // a token: picked on Enter or leaving the box
        o.onValue && o.onValue(input.value);
      },
      onkeydown: (e) => { if (e.key === "Enter") token(); },
      onchange: () => token() });
    // token reads a typed @column or #table.
    const token = () => {
      const t = input.value.trim();
      const m = /^([@#])(.+)$/.exec(t);
      if (!m) return;
      const kind = m[1] === "@" ? "inforce" : "table";
      if (!offers.includes(kind)) return;
      o.onSource && o.onSource(kind, m[2].trim());
    };
    el.append(input);
  }
  // The unit tab is always there, empty when there is no unit, so every
  // box splits alike (UI04).
  const unit = sst === "scale" ? "×" : sst === "add" ? s.unit || o.unit || "" : o.unit || "";
  el.append(h("span", { class: "unit", text: unit, title: unit.length > 12 ? unit : null }));
  el.input = input;
  // The result line under the row's label, unless the caller placed it:
  // the row's one small line while it shows (any note of the row's own
  // hidden meanwhile).
  if (el.note) {
    queueMicrotask(() => {
      if (!el.isConnected || el.note.isConnected) return;
      const row = el.closest(".row, .krow");
      const lbl = row && row.querySelector(":scope > .lbl");
      if (!lbl) return;
      lbl.querySelectorAll(":scope > small[data-note], :scope > small.help[data-note]").forEach((x) => { x.hidden = true; });
      lbl.append(el.note);
    });
  }
  if ((mode === "table" || o.tableCoverage) && o.coverage && o.coverage.file) {
    coverageOf(o.coverage).then((r) => { if (r && (r.first_value_only?.length || (r.checked && r.missing > 0)) && el.isConnected) warnField(el, r, o); });
  }
  return el;
}

// coverageOf is the coverage check's answer for a request (null when it
// fails), asked once for the same request within a moment: a page draws
// its fields again on each edit, and the server keeps its own answers by
// the files' times.
const coverageAsked = new Map();
const COVERAGE_KEEP = 3000;
export function coverageOf(req) {
  const k = JSON.stringify(req);
  const had = coverageAsked.get(k);
  if (had && Date.now() - had.at < COVERAGE_KEEP) return had.p;
  const p = api.rateTableCheck(req).catch(() => null);
  coverageAsked.set(k, { at: Date.now(), p });
  if (coverageAsked.size > 64) coverageAsked.delete(coverageAsked.keys().next().value);
  return p;
}

// coverageWords are a check's words on a field with records missing
// their row (D12): "12 of 4,310 policies find no row in lapse_ul.csv:
// plan UL30. They run at this input's default, 0%." as runs [text, bold].
// The key values are the check's words (labels, never key names); what
// they run at is the field's declared blank meaning, else the check's;
// o.noRow, what they are where that is not the blank ("not ceded").
export function coverageWords(r, o) {
  const holdings = !!(o.coverage && o.coverage.portfolio);
  const nouns = holdings ? ["holding", "holdings"] : ["policy", "policies"];
  const n = (x) => Number(x || 0).toLocaleString("en-US");
  const head = `${n(r.missing)} of ${n(r.records)} ${r.records === 1 ? nouns[0] : nouns[1]} ${r.missing === 1 ? "finds" : "find"} no row`;
  const file = r.first_value_only?.length ? "this table" : String(o.coverage.file || r.file || "").split(/[\\/]/).pop();
  const combos = (r.combos || []).map((c) => c.words || c.combo).filter(Boolean);
  const shown = combos.slice(0, 3);
  const runs = [[head, true], [" in " + file + (shown.length ? ": " : ".")]];
  shown.forEach((c, i) => { if (i) runs.push(["; "]); runs.push([c, true]); });
  if (combos.length > shown.length) runs.push([` and ${combos.length - shown.length} more`]);
  if (shown.length) runs.push(["."]);
  const blank = o.blankMeaning || o.defaultText || r.blank || "none";
  runs.push([o.noRow ? ` They are ${o.noRow}.` : ` They run at this input's default, ${blankShort(blank)}.`]);
  return runs;
}

export function firstValueWords(r, label, holdings = false) {
  const first = r.first_value_only || [];
  if (!first.length) return "";
  const words = (s) => s.replace(/_/g, " ");
  const describe = ({ index, value }) => words(index) + " " + (index === "tenor" ? (value % 12 === 0 ? value / 12 + "y" : value + "m") : value);
  return `This table is by ${first.map(({ index }) => words(index)).join(" and ")}, but ${label} is read once per ${holdings ? "holding" : "policy"}: only its first value (${first.map(describe).join(", ")}) is used.`;
}

let tips = 0;
// warnField draws the warn state on a source field (D12): the warn tint
// on the field, its tab and unit, a "!" inside it (role img, so the state
// does not rest on color alone), and a tooltip on hover and on keyboard
// focus (the field focusable, the words its description). A field state
// only: no note, nothing that stops a run.
function warnField(el, r, o) {
  const holdings = !!(o.coverage && o.coverage.portfolio);
  const id = "ktip-" + ++tips;
  const runs = r.missing > 0 ? coverageWords(r, o) : [];
  const first = firstValueWords(r, o.name, holdings);
  const words = () => [...runs.map(([t, b]) => (b ? h("b", { text: t }) : t)), first ? h("div", { text: first }) : null];
  el.classList.add("warn");
  el.dataset.warn = String(r.missing || 0);
  el.tabIndex = 0;
  el.setAttribute("aria-describedby", id);
  const glyph = h("span", { class: "kwarn", role: "img", "aria-label": r.missing ? (holdings ? "Some holdings find no row" : "Some policies find no row") : "Only the first table value is used", text: "!" });
  const unit = el.querySelector(".unit");
  el.insertBefore(glyph, unit);
  el.append(h("span", { class: "vh", id, "data-warn-words": "", text: [runs.map(([t]) => t).join(""), first].filter(Boolean).join(" ") }));
  let tip = null;
  const show = () => {
    if (tip) return;
    tip = h("div", { class: "ktip", id: id + "-v", role: "tooltip", "data-warn-tip": "" }, ...words(),
      o.tableHref ? h("div", { class: "ktiplink" }, h("a", { href: o.tableHref, "data-warn-open": "", text: "Open the table" })) : null);
    tip.addEventListener("mouseleave", later);
    document.body.append(tip);
    const b = el.getBoundingClientRect();
    const w = tip.offsetWidth, ht = tip.offsetHeight, edge = 8;
    const top = b.bottom + 6 + ht > innerHeight - edge ? b.top - 6 - ht : b.bottom + 6;
    const left = Math.max(edge, Math.min(b.right - w, innerWidth - w - edge));
    menuRule(tip.id, `top: ${top}px; left: ${left}px;`);
  };
  const hide = () => { if (!tip) return; menuRule(tip.id, ""); tip.remove(); tip = null; };
  const later = () => setTimeout(() => { if (tip && !tip.matches(":hover") && !el.matches(":hover") && !el.contains(document.activeElement)) hide(); }, 200);
  el.addEventListener("mouseenter", show);
  // Leaving the field for its tooltip (its link) keeps it: hidden a moment
  // later unless the pointer is on one of them, or the field has focus.
  el.addEventListener("mouseleave", later);
  el.addEventListener("focusin", show);
  el.addEventListener("focusout", (e) => { if (!el.contains(e.relatedTarget)) hide(); });
  el.addEventListener("keydown", (e) => { if (e.key === "Escape") hide(); });
}

// shortUnit is a field's unit as the unit tab writes it: short words
// (SPEC_UI_v2 §4: rate / year, $ / mode, years, ×, share).
export function shortUnit(def) {
  if (def.unit_tab) return def.unit_tab; // the layout's own word for this page
  const u = String(def.unit || "").trim();
  if (!u) return def.rate ? "rate / year" : "";
  if (/^× /.test(u) || u === "×") return "×";
  if (/^share/.test(u)) return "share";
  if (/^(annual|per year|a year)$/.test(u)) return "rate / year";
  if (/^years?$/.test(u)) return "years";
  if (u.length > 16) return u.split(/\s+/).slice(0, 2).join(" ");
  return u;
}

// ---- inline grid (.sheetwrap .sheet, .thead, .tb) -----------------------

// sheet(o) is the inline grid of a schedule (SPEC_UI_v2 §4): row numbers,
// grid lines, a key column (o.keyLabel, "Policy year"; keys from o.start,
// the last row "n and up" unless o.ending), value columns (o.columns,
// [{label}]), direct cell edit, Tab to the next cell, a blank last row that
// adds a row once typed in, paste from a spreadsheet filling down. Its
// head: the title (o.title); its toolbar: Paste · Long / Wide · Show as
// text. It is no field's value (a list by year on a field is a Table, its
// table page: TB3): New sales' grids, a reporting setting per block. o.keys,
// when given, are the rows' keys as named (a strategy's
// name: the allocation by strategy): one row each, no blank row added.
// o.values are the
// lists by key, one per column; o.onChange(lists) after each edit, a
// column's trailing blanks dropped. An empty schedule is the grid with its
// blank first row. o.keyText(i) names row i's key in place of the numbers
// (a calendar year; with o.ending, keyText(rows) + " and up" the tail's);
// o.noKey draws no key column (a table of model points); a column with
// text: true holds words as typed (a plan code), never marked bad.
export function sheet(o) {
  const cols = o.columns && o.columns.length ? o.columns : [{ label: o.valueLabel || "Value" }];
  const start = o.start ?? 1;
  const wrap = h("div", { class: "ksheet", "data-sheet": o.name || "" });
  let lists = cols.map((c, i) => (Array.isArray(o.values && o.values[i]) ? o.values[i].slice() : []));
  let wide = false, text = false;
  const named = Array.isArray(o.keys);
  const n = () => (named ? o.keys.length : Math.max(0, ...lists.map((l) => l.length)));
  const shown = (x) => (x === null || x === undefined || x === "" ? "" : String(typeof x === "number" ? +x.toPrecision(12) : x));
  const emit = () => {
    const out = lists.map((l) => { const c = l.slice(); while (c.length && (c[c.length - 1] === null || c[c.length - 1] === undefined || c[c.length - 1] === "")) c.pop(); return c; });
    o.onChange && o.onChange(out);
  };
  const keyText = (i, rows) => {
    if (named) return String(o.keys[i] ?? "");
    if (o.keyText) return String(o.keyText(i));
    const k = start + i;
    return !o.ending && i === rows - 1 && rows > 0 ? `${k} and up` : String(k);
  };
  const setCell = (ci, ri, t) => {
    const l = lists[ci];
    while (l.length <= ri) l.push(null);
    if (cols[ci].text) { l[ri] = t.trim() === "" ? null : t.trim(); return; }
    const x = t.trim() === "" ? null : num(t);
    l[ri] = x === null || Number.isNaN(x) ? (t.trim() === "" ? null : t) : x;
  };
  const keyCell = (ri, rows, last) => h("td", { class: "k", text: last ? "" : keyText(ri, rows) });
  // paste fills down from the cell: rows by line, columns by tab.
  const paste = (ci, ri, data) => {
    const lines = data.replace(/\r/g, "").split("\n").filter((x, i, a) => x !== "" || i < a.length - 1);
    lines.forEach((line, dr) => line.split("\t").forEach((cell, dc) => { if (ci + dc < cols.length) setCell(ci + dc, ri + dr, cell); }));
    emit();
    draw();
  };
  const cell = (ci, ri, last) => {
    const v = lists[ci][ri];
    let mark = () => {};
    const inp = h("input", { type: "text", inputMode: cols[ci].text ? "text" : "decimal", class: "cell" + (cols[ci].text ? " txt" : ""), value: shown(v), spellcheck: false,
      placeholder: o.placeholder ? o.placeholder(ri,ci) : "",
      "aria-label": `${cols[ci].label || o.name}, ${named ? String(o.keys[ri] ?? "") : (o.keyLabel || "row") + " " + (start + ri)}`, "data-row": String(ri), "data-col": String(ci),
      oninput: () => {
        setCell(ci, ri, inp.value);
        mark();
        emit();
        if (last && inp.value.trim() !== "") { draw(); focusCell(ci, ri, true); }
      },
      onpaste: (e) => {
        const t = e.clipboardData && e.clipboardData.getData("text");
        if (!t || !/[\n\t]/.test(t.trim())) return;
        e.preventDefault();
        paste(ci, ri, t);
      },
      onblur: () => { if (!last) draw(); },
      onkeydown: (e) => {
        if (e.key === "Enter" || e.key === "ArrowDown") { e.preventDefault(); focusCell(ci, ri + 1); }
        else if (e.key === "ArrowUp") { e.preventDefault(); focusCell(ci, ri - 1); }
      } });
    const td = h("td", {}, inp);
    // Text in a number column that is not a number: the cell tinted, Save
    // refused (mistyped.js) while it is there.
    mark = () => {
      const x = (lists[ci] || [])[ri];
      const err = !cols[ci].text && x !== null && x !== undefined && typeof x !== "number";
      td.classList.toggle("bad", err);
      inp.classList.toggle("invalid", err);
      if (err) inp.setAttribute("aria-invalid", "true"); else inp.removeAttribute("aria-invalid");
      inp.title = err ? "Not a number: this value is not saved." : "";
    };
    mark();
    return td;
  };
  // focusCell focuses a cell and selects its text (moving between cells);
  // atEnd puts the caret after it instead, for the cell being typed in
  // when typing adds a row and the grid is redrawn under the caret.
  const focusCell = (ci, ri, atEnd) => {
    const el = wrap.querySelector(`input.cell[data-row="${ri}"][data-col="${ci}"]`);
    if (!el) return;
    el.focus();
    if (atEnd) el.setSelectionRange(el.value.length, el.value.length);
    else if (el.select) el.select();
  };
  const toolbar = () => h("div", { class: "tb" },
    button("Paste", () => { text = true; draw(); wrap.querySelector("textarea")?.focus(); }, "link", { "data-sheet-paste": "" }),
    h("span", { text: "·" }),
    button(wide ? "Long" : "Wide", () => { wide = !wide; draw(); }, "link", { "data-sheet-shape": "", "aria-pressed": String(wide) }),
    h("span", { text: "·" }),
    button(text ? "Show as grid" : "Show as text", () => { text = !text; draw(); }, "link", { "data-sheet-text": "" }));
  // One column: a comma list on one line (as a spreadsheet column pasted
  // reads); more: a row a line, tab between columns.
  const asText = () => {
    const rows = n();
    if (cols.length === 1) return lists[0].slice(0, rows).map(shown).join(", ");
    const lines = [];
    for (let r = 0; r < rows; r++) lines.push(lists.map((l) => shown(l[r])).join("\t"));
    return lines.join("\n");
  };
  const draw = () => {
    const rows = n();
    const head = h("div", { class: "thead" }, h("span", { class: "ttl", text: o.title || "" }));
    let body;
    if (text) {
      // Text that is not a number is kept, and said under the box: Save is
      // refused while it is there. A blank cell keeps its place.
      const err = h("div", { class: "errtext", "data-sheet-err": "", "data-list-err": "" });
      const say = () => {
        err.textContent = "";
        const typed = ta.value.split("\n").filter((l) => l.trim() !== "");
        for (let r = 0; r < n() && !err.textContent; r++) for (const [ci, c] of cols.entries()) {
          if (!c.text && !err.textContent) err.textContent = listProblem([lists[ci][r]], () => ` in ${c.label || o.name || "the list"}, row ${r + 1}`, { one: cols.length > 1 && !!typed[r]?.includes("\t") });
        }
      };
      const read = () => {
        if (ta.value === was) return;
        was = ta.value;
        const rows = cols.length === 1 ? splitNumbers(ta.value).map((x) => [x])
          : ta.value.replace(/\r/g, "").split("\n").filter((l) => l.trim() !== "").map((l) => (l.includes("\t") ? l.split("\t") : splitNumbers(l)));
        lists = cols.map(() => []);
        rows.forEach((cells, r) => cols.forEach((_, ci) => setCell(ci, r, cells[ci] ?? "")));
        say();
        emit();
      };
      const ta = h("textarea", { class: "mono sheettext", rows: cols.length === 1 ? 2 : Math.min(12, Math.max(3, rows + 1)), value: asText(), spellcheck: false, "aria-label": (o.name || "Schedule") + " as text",
        onchange: read });
      let was = ta.value;
      ta.addEventListener("keep", read); // Ctrl-S with the caret still in it
      say();
      body = [ta, err];
    } else if (wide) {
      const keys = Array.from({ length: rows + (named ? 0 : 1) }, (_, i) => (i < rows ? keyText(i, rows) : ""));
      body = h("table", { class: "sheet wide", role: "grid", "aria-label": o.name || "Schedule" },
        h("tr", {}, h("th", { class: "k", text: o.keyLabel || "" }), keys.map((k) => h("th", { text: k }))),
        cols.map((c, ci) => h("tr", {}, h("td", { class: "k", text: c.label || "" }), keys.map((_, ri) => cell(ci, ri, ri === rows)))));
    } else {
      const trs = [];
      for (let ri = 0; ri <= rows - (named ? 1 : 0); ri++) {
        const last = ri === rows;
        // A schedule that stops (o.ending): "n and up" at 0, read only,
        // before the blank row.
        if (last && o.ending && rows > 0) trs.push(h("tr", { class: "tail", "data-tail": "" }, h("td", { class: "rn" }),
          o.noKey ? null : h("td", { class: "k", text: `${o.keyText ? o.keyText(rows) : start + rows} and up` }), cols.map(() => h("td", { class: "zero", text: "0" }))));
        trs.push(h("tr", { class: last ? "blank" : "" }, h("td", { class: "rn", text: String(ri + 1) }),
          o.noKey ? null : keyCell(ri, rows, last), cols.map((_, ci) => cell(ci, ri, last))));
      }
      body = h("table", { class: "sheet", role: "grid", "aria-label": o.name || "Schedule" },
        h("tr", {}, h("th", { class: "rn" }), o.noKey ? null : h("th", { class: "k", text: o.keyLabel || "" }), cols.map((c) => h("th", { class: c.text ? "t" : null, text: c.label || "" }))), trs);
    }
    fill(wrap, head, toolbar(), h("div", { class: "sheetwrap" }, body));
  };
  draw();
  wrap.redraw = draw;
  return wrap;
}

// ---- summary row, lists ---------------------------------------------------

// summaryRow(o) is a table that does not fit inline (SPEC_UI_v2 §4): its
// name, a muted summary ("48 rows · by plan, sex · 1.000 → 0.850"), Edit
// and a chevron; o.href its full-width page, or o.onEdit.
export const summaryRow = (o) => h(o.href ? "a" : "div", { class: "row summary-row", href: o.href || null, "data-summary-row": o.name || "" },
  h("span", { class: "lbl", text: o.name || "" }), h("span", { class: "val", text: o.summary || "" }),
  o.onEdit ? button("Edit", o.onEdit, "link") : h("span", { class: "link", text: "Edit" }), h("span", { class: "chev", "aria-hidden": "true", text: "›" }));

// linkRow(o) is a row leading to a sub-page: its label (o.label) with a
// muted summary under it (o.small), its state (o.state: On, Off) and a
// chevron; o.href the sub-page.
export const linkRow = (o) => h("a", { class: "row link-row", href: o.href || "#", "data-sub": o.name || null },
  h("span", { class: "lbl" }, h("span", { text: o.label || "" }), o.small ? h("small", { text: o.small }) : null),
  h("span", { class: "val", "data-state": "", text: o.state || "" }), h("span", { class: "chev", "aria-hidden": "true", text: "›" }));

// listRows(o) is a list (riders, strategies, treaties, expenses): one row
// per item (o.items, [{name, line, state, tag, href, menu}]: a two-line
// label, its state or its tag (a commission's Heaped) and a chevron, the
// row a link; with it.menu ([{label, run}]) its ⋯ beside the link, the row
// a box holding both), then the list's other rows (o.after: the premium
// tax among the expenses), then an Add row in accent (o.addLabel, o.onAdd).
const listItem = (it) => {
  const parts = [h("span", { class: "lbl" }, h("span", { text: it.name }), it.line ? h("small", { text: it.line }) : null),
    h("span", { class: "val" }, it.tag ? h("span", { class: "tag", "data-tag": it.tag, text: it.tag }) : it.state || ""), h("span", { class: "chev", "aria-hidden": "true", text: "›" })];
  if (!it.menu) return h("a", { class: "row two", href: it.href || "#", "data-item": it.name }, ...parts);
  return h("div", { class: "row two withmore", "data-item": it.name }, h("a", { class: "rowlink", href: it.href || "#" }, ...parts), rowMore(it.name, it.menu));
};
export const listRows = (o) => h("div", { class: "group klist", "data-list": o.name || "" },
  (o.items || []).map(listItem), ...(o.after || []),
  o.onAdd ? h("button", { type: "button", class: "row addrow", onclick: o.onAdd }, o.addLabel || "Add") : null);

// rowMore is a list row's ⋯: its menu (items [{label, run}]), opened
// without following the row's link.
const rowMore = (name, items) => h("button", { type: "button", class: "more rowmore", "aria-label": "More for " + name, "aria-haspopup": "menu", "data-row-more": name,
  onclick: (e) => {
    e.preventDefault();
    e.stopPropagation();
    menuAt(e.currentTarget, items.map((x, i) => ({ label: x.label, value: String(i) })), (v) => items[Number(v)].run(), { name: "row-more" });
  } }, "⋯");

// ---- prose: read-back, formula, page note, tag ---------------------------

// readback is the last group's paragraph; formula a muted line inside a
// group; note the page's one note (kind warn or err); tag a traveling
// label (unvetted, from Base).
export const readback = (...children) => h("div", { class: "readback" }, ...children);
export const formula = (...children) => h("div", { class: "formula" }, ...children);
export const note = (kind, ...children) => h("div", { class: "note " + kind, role: kind === "err" ? "alert" : "note" }, ...children);
// fileNote is the one red a page may show (UI02_4): a file the run points
// at that cannot be found or read. Any other note("err") or ("warn") is
// drawn muted (style.css, "nothing nags").
export const fileNote = (...children) => h("div", { class: "note err", role: "alert", "data-file-error": "" }, ...children);
export const tag = (text) => h("span", { class: "tag kwarn", text });

// ---- kit rows (a page drawing its own groups: index strategies, riders, treaties)

// krows is a group's box of rows (the rows widgets' .field.krows).
export const krows = (...rows) => h("div", { class: "field krows" }, h("div", { class: "krowset" }, ...rows));
// kgroup is a group: its heading above its box.
export const kgroup = (heading, ...rows) => {
  const shownRows = rows.flat().filter(Boolean);
  if (!shownRows.length) return null;
  return h("section", { class: "kgroup", "data-group": heading || "" }, heading ? h("div", { class: "gh", text: heading }) : null,
    h("div", { class: "group" }, krows(...shownRows)));
};
// row is a kit row: its label (a note, an error under it) and its control.
// A wide row (an inline grid) has no label of its own: the grid's title
// is its label. The label and the note are text, or nodes (a link, a
// pill; a link in the small print).
export const row = (label, control, opt = {}) => h("div", { class: "row" + (opt.sub ? " sub" : "") + (opt.wide ? " wide" : "") + (opt.dim ? " dim" : ""), "data-row": opt.key || null },
  opt.wide ? h("div", { class: "errtext", "data-row-err": "", text: opt.error || "" })
    : h("div", { class: "lbl" }, h("span", {}, label), opt.note && (!Array.isArray(opt.note) || opt.note.length) ? h("small", {}, opt.note) : null, h("div", { class: "errtext", "data-row-err": "", text: opt.error || "" })),
  control);
// keyed is a row's label with its file key after it while on (Advanced
// on, as the product pages show it: form.js), else the label alone.
export const keyed = (label, key, on) => (on && key ? [label, h("span", { class: "key", text: key })] : label);
// mutedRow is a row set elsewhere: its why and a crumb in the control's
// place.
export const mutedRow = (label, text, href) => h("div", { class: "row dim", "data-muted": label },
  h("div", { class: "lbl" }, h("span", { text: label })), h("span", { class: "val" }, href ? h("a", { href, text }) : text));

// numRow is a number that does not vary by policy (a term, a floor): a
// source field on Value. opt.name: the control's name where the label
// holds nodes (a file key after it: keyed); opt.wideUnit: a unit in full
// words (sourceField's o.wideUnit).
export function numRow(label, value, onValue, opt = {}) {
  let el;
  const r = row(label, null, opt);
  const shown = opt.whole ? String(value) : decimalText(value) || String(value);
  const put = typing(onValue, heldBefore(value, onValue, opt.sensitivity));
  el = sourceField({ name: opt.name || label, value: value === undefined || value === null ? "" : shown, unit: opt.unit || "", wideUnit: !!opt.wideUnit, placeholder: opt.placeholder || "",
    // On a sensitivity's page (a list item's number): its state.
    sensitivity: opt.sensitivity || null,
    onValue: (t) => {
      const x = opt.whole ? wholeNumber(t, opt.exact) : num(t);
      const err = r.querySelector("[data-row-err]");
      if (Number.isNaN(x)) { err.textContent = `Must be a number — you typed ${t.trim()}`; el.classList.add("err"); return put(x); }
      if (x !== null && opt.share && (x < 0 || x > 1)) { err.textContent = `Must be between 0 and 1 — you typed ${t.trim()}`; el.classList.add("err"); }
      else { err.textContent = ""; el.classList.remove("err"); }
      put(x);
    } });
  r.append(el);
  return r;
}

// fileRow(o) is a row naming a file: its label (o.label) and small print
// (o.small), the file's name in a box that is not typed in (o.value, a
// path: its name shown, the path its tooltip; blank: o.none, "None" unless
// given) and Browse, which asks o.browse(start) for a path (start: o.value,
// else o.start, the folder to open) and gives o.onPick(path) the one
// picked; o.browse defaults to the file picker (ui.js pickFile, titled
// o.title). o.error is a file that cannot be found or read: the page's one
// red line, under the label (data-file-error); a page that shows its red
// elsewhere leaves it out. o.extra: nodes after Browse (Edit as text).
// o.id names the row, o.key its data-row. o.name: the words shown for the
// file in place of its file name (a scenario set's name); o.small may hold
// nodes (a link). The picker's title is o.title, else o.label.
export function fileRow(o) {
  const v = o.value || "";
  const name = h("span", { class: "kfile" + (v ? "" : " none"), "data-file-name": "", title: v || null, text: v ? o.name || v.slice(Math.max(v.lastIndexOf("/"), v.lastIndexOf("\\")) + 1) : o.none || "None" });
  const browse = button("Browse", async () => {
    const start = v || o.start || "";
    const path = await (o.browse ? o.browse(start) : pickFile({ start, title: o.title || o.label }));
    if (path) o.onPick(path);
  }, "", { "data-browse": o.key || "" });
  const r = row(o.label, h("span", { class: "kfilectl" }, name, browse, ...(o.extra || []).filter(Boolean)), { note: o.small || null, key: o.key || null, error: o.error || "" });
  r.classList.add("kfilerow");
  if (o.id) r.id = o.id;
  if (o.error) r.setAttribute("data-file-error", "");
  return r;
}

// menuField is a field reading a pick that opens the kit's menu (menuAt)
// in place of the browser's select (ST3b's Runs field): o {label (its
// aria-label), value (data-value), text (what the closed field reads), id,
// items() (the menu's entries, read as it opens), pick(value), name (the
// menu's data-menu), search (a search box at the menu's top, its
// placeholder)}.
export function menuField(o) {
  return h("button", { type: "button", class: "dd ddmenu", id: o.id || null, "aria-label": o.label, "aria-haspopup": "menu", "data-value": o.value, text: o.text,
    onclick: (e) => menuAt(e.currentTarget, o.items(), o.pick, o.search ? { name: o.name, search: o.search } : { name: o.name }) });
}

// dropdown is a row's dropdown (more than four options): options [value,
// label]; a value no option holds is shown as its own.
export function dropdown(label, options, value, onPick, opt = {}) {
  // On a sensitivity's page (opt.sensitivity: {state, base, pick}): Base
  // first, "Base · <the base's choice>", chosen while it is the base's.
  const s = opt.sensitivity;
  if (s) {
    const onBase = s.state === "base";
    const sel = h("select", { class: "dd" + (onBase ? "" : " linked"), "aria-label": label, "data-sens-choice": onBase ? "base" : "",
      onchange: () => (sel.value === "\u0000base" ? s.pick("base") : onPick(sel.value)) },
    h("option", { value: "\u0000base", text: "Base · " + (s.base || "none"), "data-seg-base": "" }), options.map(([v, l]) => h("option", { value: v, text: l })));
    sel.value = onBase ? "\u0000base" : String(value ?? "");
    return sel;
  }
  const opts = options.slice();
  if (value !== undefined && value !== null && value !== "" && !opts.some((o) => o[0] === value)) opts.unshift([value, String(value)]);
  const sel = h("select", { class: "dd", "aria-label": label, onchange: () => onPick(sel.value) },
    value === undefined || value === null || value === "" ? h("option", { value: "", text: "Choose…", selected: true, disabled: true }) : null,
    opts.map(([v, l]) => h("option", { value: v, text: l, selected: v === value })));
  return sel;
}

// ---- control table (ST2a) ------------------------------------------------

// controlTable(o) is a table whose cells hold kit controls (a dropdown, a
// switch, a text input) or text: the structure pages' one table (ST2a),
// in the kit's hairline style. o: {name (data-table), columns: [{label,
// align: "right"}], rows}. A row is {group: "heading"} (a group-header
// row across the table; href makes its heading a link), or {key (data-row), cells: [node | text | null,
// one per column], small: [text | null, one per column] (a muted line
// under a cell), readOnly (the muted look: set elsewhere), href (a
// read-only row's chevron link), menu: [{label, run}] (the row menu, ⋯)}.
// o.add: {label, run, id} is an Add row below the rows, in accent (ST2b).
export function controlTable(o) {
  const cols = o.columns || [];
  const span = cols.length + 1;
  const td = (c, x, small) => h("td", { class: c.align === "right" ? "r" : null }, x, small ? h("small", { text: small }) : null);
  const tail = (r) => {
    if (r.readOnly && r.href) return h("td", { class: "chev" }, h("a", { href: r.href, "aria-label": "Open", text: "›" }));
    const items = (r.menu || []).filter(Boolean);
    if (!items.length) return h("td", { class: "rowmenu" });
    return h("td", { class: "rowmenu" }, h("button", { type: "button", class: "more", "aria-label": "More", "aria-haspopup": "menu", "data-row-menu": r.key || "",
      onclick: (e) => menuAt(e.currentTarget, items.map((x, i) => ({ label: x.label, value: String(i) })), (v) => items[Number(v)].run(), { name: "row-menu" }) }, "⋯"));
  };
  const tr = (r) => r.group !== undefined
    ? h("tr", { class: "grp", "data-group-row": r.group }, h("td", { colSpan: span }, r.href ? h("a", { href: r.href, text: r.group }) : r.group))
    : h("tr", { class: r.readOnly ? "ro" : null, "data-row": r.key || null, "data-read-only": r.readOnly ? "" : null },
      cols.map((c, i) => td(c, r.cells ? r.cells[i] : null, r.small ? r.small[i] : null)), tail(r));
  return h("div", { class: "group ctable-box" }, h("table", { class: "tbl ctable", "data-table": o.name || "" },
    h("thead", {}, h("tr", {}, cols.map((c) => h("th", { scope: "col", class: c.align === "right" ? "r" : null, text: c.label || "" })), h("th", { scope: "col" }))),
    h("tbody", {}, (o.rows || []).map(tr),
      o.add ? h("tr", { class: "addrow" }, h("td", { colSpan: span }, h("button", { type: "button", class: "link", id: o.add.id || null, onclick: o.add.run, text: o.add.label }))) : null)));
}

// textCell is a control table's text cell (ST2b): its value typed in,
// onCommit(text) when the box is left or Enter is pressed with a value other
// than the last one committed (first, the one drawn): one typed back is
// committed too. A caller that does not take the value puts back what the
// box held before it returns, and that is then what it compares with; one that
// asks first (the server, a dialog) draws the cell again. opt: {placeholder, suggest: [values offered as the box is typed
// in], attrs}.
let textCellLists = 0;
export function textCell(label, value, onCommit, opt = {}) {
  let was = value ?? "";
  const list = opt.suggest && opt.suggest.length ? h("datalist", { id: "ctext-list-" + ++textCellLists }, opt.suggest.map((v) => h("option", { value: v }))) : null;
  const input = h("input", { type: "text", class: "ctext", value: was, "aria-label": label, placeholder: opt.placeholder || "", spellcheck: false, ...(opt.attrs || {}),
    onkeydown: (e) => { if (e.key === "Enter") input.blur(); },
    onchange: () => { const text = input.value.trim(); if (text !== was) { onCommit(text); was = input.value.trim(); } } });
  if (!list) return input;
  input.setAttribute("list", list.id); // list is read only as a property
  return h("span", { class: "ctext-wrap" }, input, list);
}

// ---- reporting (VB02_1a): data in, elements out; no requirements or valuation logic ----

const reportNumber = (x) => typeof x === "number" ? decimalText(x) : String(x ?? "—");
const reportTag = (value) => value ? h("span", { class: "kr-note", text: value.text || String(value) }) : null;
const reportValue = (value, href) => h("td", { class: "kr-number", "data-value": value === undefined || value === null ? null : String(value), title: value === undefined || value === null ? null : String(value) }, href ? h("a", { href, text: reportNumber(value) }) : reportNumber(value));
// amountCell is an amount the server wrote ({value, text}): its text, the
// engine's value kept on the cell; a value not calculated a dash.
// (UP3: a cell's reason, c.reason, is why it holds no amount, in a few
// words in the amount's place, quiet; a cell marked c.sets is the one that
// sets its line's result, shaded.)
const amountCell = (c) => h("td", { class: "kr-number" + (c.reason ? " kr-reason" : "") + (c.sets ? " kr-sets" : ""), "data-value": c.value === undefined || c.value === null ? null : String(c.value), title: c.value === undefined || c.value === null ? null : String(c.value), "data-sets": c.sets ? "" : null, text: c.text ?? "—" });
// (A heading may be {text, cls}: its own class, UP3.)
const reportTable = (cls, headings, rows) => h("div", { class: "kr-scroll" }, h("table", { class: "kr-table " + cls },
  h("thead", {}, h("tr", {}, headings.map((x) => typeof x === "object" && x ? h("th", { scope: "col", class: x.cls || null, text: x.text }) : h("th", { scope: "col", text: x })))), h("tbody", {}, rows)));

// waterfall({columns, rows}): columns are current, or prior/current/change.
// Rows supply label, operator, current (or value), prior, change, total,
// href (node provenance), optional tag:{text,kind}, and note. Amounts and
// changes come from the server; the component never computes a balance.
export function waterfall(o = {}) {
  const columns = o.columns || ["current"];
  const headings = { prior: "Prior", current: "Current", change: "Change" };
  return reportTable("kr-waterfall", ["", "Component", ...columns.map((c) => headings[c] || c)], (o.rows || []).map((r, i) =>
    h("tr", { class: r.total ? "kr-total" : "", "data-component": r.label },
      h("td", { class: "kr-operator", text: r.operator ?? (r.total ? "=" : i ? "+" : "") }),
      h("th", { scope: "row" }, r.label, r.tag ? [" ", reportTag(r.tag)] : null, r.note ? h("small", { class: "kr-note", text: r.note }) : null),
      columns.map((c) => reportValue(c === "current" ? r.current ?? r.value : r[c], r.href)))));
}

const progressStages = ["Snapshot", "Runs", "Derived", "Compose", "Balances"];
// lanes({lanes,onNode}): lane {label,sublane,nodes}; node
// {id,label,stage,state,notes,shared,gated,members}. A node with members is
// a collapsed fan-out. Its button expands the member nodes; each member's
// own button calls onNode(id). States are words as well as colored dots.
export function lanes(o = {}) {
  const node = (n) => {
    const state = n.state || "waiting";
    const box = h("div", { class: "kr-node" + (n.shared ? " shared" : "") + (n.gated || state === "skipped" ? " gated" : ""), "data-state": state, "data-node": n.id });
    if (n.members?.length) {
      const members = h("div", { class: "kr-members", hidden: true }, n.members.map(node));
      const toggle = button("", () => {
        members.hidden = !members.hidden;
        toggle.setAttribute("aria-expanded", String(!members.hidden));
      }, "kr-fanout", { "aria-expanded": "false" });
      toggle.append(h("span", { class: "kr-state" }, h("span", { class: "kr-dot", "aria-hidden": "true" }), state),
        h("span", { class: "kr-node-label", text: (n.label || "Members") + " · " + n.members.length }));
      box.append(toggle, members);
    } else {
      box.append(h("button", { type: "button", class: "kr-node-link", onclick: () => o.onNode?.(n.id) },
        h("span", { class: "kr-state" }, h("span", { class: "kr-dot", "aria-hidden": "true" }), state),
        h("span", { class: "kr-node-label", text: n.label || n.id })));
    }
    if (n.notes) box.append(h("small", { class: "kr-note", text: Array.isArray(n.notes) ? n.notes.join(" · ") : n.notes }));
    return box;
  };
  return h("div", { class: "kr-scroll" }, h("table", { class: "kr-table kr-lanes" },
    h("thead", {}, h("tr", {}, h("th", { scope: "col", text: "Lane" }), progressStages.map((s) => h("th", { scope: "col", text: s })))),
    h("tbody", {}, (o.lanes || []).map((l) => h("tr", { class: l.sublane ? "kr-sublane" : "" },
      h("th", { scope: "row", text: l.label }), progressStages.map((s) => h("td", {}, (l.nodes || []).filter((n) => String(n.stage).toLowerCase() === s.toLowerCase()).map(node))))))));
}

// timeline({cells, first, show, earlier, later, onPick}) (CL1a): a
// valuation's closes side by side, the oldest on the left, each cell its
// date, its state in words and its total, all the server's; the chosen cell
// (c.chosen) tinted as a chosen item is, no color for a state. It shows
// show of them from first; a quiet Earlier at its left end and Later at its
// right step the window back and forward by one close. A click on a cell
// is onPick(date).
export function timeline(o = {}) {
  const cells = o.cells || [];
  const show = Math.min(o.show || cells.length, cells.length);
  let first = Math.max(0, Math.min(o.first || 0, cells.length - show));
  const nav = h("nav", { class: "kr-timeline", "aria-label": o.label || "Closes" });
  const step = (by, label, id) => h("button", { type: "button", class: "link kr-step", "data-step": id, text: label, onclick: () => { first += by; draw(); } });
  const cell = (c) => h("button", { type: "button", class: "kr-period" + (c.chosen ? " on" : ""), "data-close": c.date, "aria-pressed": c.chosen ? "true" : "false",
    onclick: () => { if (o.onPick) o.onPick(c.date); } },
  h("strong", { text: c.date }), h("small", { "data-close-state": "", text: c.state }), h("span", { class: "kr-total", "data-close-total": "", text: c.total }));
  const draw = () => fill(nav, first > 0 ? step(-1, o.earlier || "Earlier", "earlier") : null,
    h("div", { class: "kr-cells" }, cells.slice(first, first + show).map(cell)),
    first + show < cells.length ? step(1, o.later || "Later", "later") : null);
  draw();
  return nav;
}

// requirementsNote({sentence}): the engine's single quiet material-consequence note.
// o.items (VP3b): each thing not calculated {text, href, link}, the
// server's sentence and its link's words to where its input is entered;
// o.inline draws them as lines of the page's one note (no note of their
// own).
export function requirementsNote(o = {}) {
  const items = (o.items || []).map((i) => h("p", { class: "kr-requirement", "data-requirement": "" }, i.text,
    i.href ? [" ", h("a", { href: i.href, "data-requirement-link": i.href, text: i.link })] : null));
  if (!items.length) return o.sentence ? note("muted", o.sentence) : null;
  const body = [o.sentence ? h("p", { text: o.sentence }) : null, ...items];
  return o.inline ? h("div", { class: "kr-requirements", "data-requirements": "" }, ...body) : note("muted", ...body);
}

// scenarioTable({rows,summary}): each row {number,name,value,binding,href}.
// Binding flags and values are read from the solve, never inferred here.
// o.columns (VP3b): the name's and the value's headings, a row's value
// written as its text (r.text, the server's) and the binding one marked
// by the word o.binding beside its name.
export function scenarioTable(o = {}) {
  if (o.columns) return h("div", { class: "kr-scenarios" }, reportTable("kr-scenario-table kr-named", ["", ...o.columns], (o.rows || []).map((r) =>
    h("tr", { class: r.binding ? "kr-binding" : "", "data-scenario": r.number, "data-binding": r.binding ? "true" : "false" },
      h("th", { scope: "row", class: "kr-index", text: r.number }), h("td", {}, h("span", { text: r.name }), r.binding ? h("span", { class: "kr-binding-word", text: o.binding || "binding" }) : null),
      amountCell(r)))),
    o.summary ? h("p", { class: "kr-note", text: o.summary }) : null);
  return h("div", { class: "kr-scenarios" }, reportTable("kr-scenario-table", ["Scenario", "Name", "Value", ""], (o.rows || []).map((r) =>
    h("tr", { class: r.binding ? "kr-binding" : "", "data-scenario": r.number, "data-binding": r.binding ? "true" : "false" },
      h("th", { scope: "row", text: r.number }), h("td", { text: r.name }), reportValue(r.value, r.href), h("td", { text: r.binding ? "Binding" : "" })))),
    o.summary ? h("p", { class: "kr-note", text: o.summary }) : null);
}

// amountsTable({columns, lines}) (VP3b): a table of amounts the server
// wrote, a line each: {kind: "block" | "total" | "entity", label, method,
// cells: [{value, text}]}; the first two columns the line's label and its
// method, an entity's line a heading over its lines. Numbered as a kit
// table is; nothing added up here. o.method false: no method column, the
// cells straight after the label (UP2a's records by reserve method).
// o.numeric (UP3): a flag per column (o.columns' order), true where the
// column holds amounts (it and its heading right aligned) and false where
// it holds words (a test's result, left aligned, as written); given, the
// headings align by it. A line of kind "quiet" is a quieter line beneath
// a total (the credit and the reserve before reinsurance), unnumbered;
// with l.sub it is an "of which" line, a part of the line above it, drawn
// as that line's sub-line (indented, kr-sub, data-sub) and in no sum.
// (CL1b) o.numbered false: no numbers' column; a line's l.small is a quiet
// line under its label (what a step of the analysis of change changed).
// (IP2b) A line's l.href makes its label a link, drawn as the label: the
// line opens that page (the row is clickable, kr-linked).
export function amountsTable(o = {}) {
  const cols = o.columns || [];
  const first = o.method === false ? 1 : 2;
  const numbered = o.numbered !== false;
  const heads = o.numeric ? cols.map((c, i) => ({ text: c, cls: o.numeric[i] ? "kr-num" : "kr-text" })) : cols;
  const cell = (c, j) => o.numeric && o.numeric[j + first] === false ? h("td", { class: "kr-word", text: c.text || "" }) : amountCell(c);
  let n = 0;
  return reportTable("kr-amounts" + (o.numeric ? " kr-aligned" : ""), numbered ? ["", ...heads] : heads, (o.lines || []).map((l) => l.kind === "entity"
    ? h("tr", { class: "kr-group", "data-entity": l.name || "" }, h("th", { scope: "rowgroup", colSpan: cols.length + (numbered ? 1 : 0), text: l.label }))
    : h("tr", { class: (l.kind === "total" ? "kr-total" : l.kind === "quiet" ? "kr-quiet" : "") + (l.sub ? " kr-sub" : "") + (l.href ? " kr-linked" : ""), "data-line": l.kind, "data-name": l.name || "", "data-sub": l.sub ? "" : null },
      numbered ? h("th", { scope: "row", class: "kr-index", text: l.kind === "total" || l.kind === "quiet" ? "" : String(++n) }) : null,
      h("td", { class: "kr-label" }, l.href ? h("a", { href: l.href, "data-line-link": "", text: l.label }) : l.label, l.small ? h("small", { class: "kr-note", "data-small": "", text: l.small }) : null), o.method === false ? null : h("td", { text: l.method || "" }),
      (l.cells || []).map(cell))));
}

// movementsTable({components,rows,showBasisName}): canonical row identity and basis name,
// values keyed by component, opening/closing markers and binding-switch
// note. residual and residualKind are the engine's closing-row read-back.
export function movementsTable(o = {}) {
  const components = o.components || [];
  const showBasisName = o.showBasisName !== false;
  return reportTable("kr-movements", ["Movement", ...(showBasisName ? ["Basis name"] : []), ...components], (o.rows || []).map((r) => h("tr", {
    class: r.opening ? "kr-opening" : r.closing ? "kr-total" : "", "data-movement": r.label },
    h("th", { scope: "row" }, showBasisName ? r.label : (r.name || r.label), r.note ? h("small", { class: "kr-note", text: r.note }) : null,
      r.closing && r.residual !== undefined ? [" ", reportTag({ text: "residual " + (r.residual === 0 ? "0.0" : reportNumber(r.residual)), kind: r.residualKind || (r.residual === 0 ? "ok" : "warn") })] : null),
    showBasisName ? h("td", { text: r.name || "" }) : null, components.map((c) => reportValue(r.values?.[c], r.href)))));
}

// masterSwitch is a switchable section's (or sub-page's) master switch, the
// kit's one: a row in a group of its own with the label, an optional small
// line and the switch. o: {name (the feature, the row's id and
// data-master), label, on, onChange(on), small, owns (the keys it owns while
// off: a route's field link lands on it)}. The form's master switch, New
// sales' and Reinsurance's are this row.
// o.sensitivity (SN2a, P7): the switch on a sensitivity's page, the three
// states of sensSwitch in the switch's place.
export function masterSwitch(o) {
  return h("section", { class: "kgroup" }, h("div", { class: "group" },
    h("div", { class: "row master" + (o.on ? " on" : ""), id: "feature-" + o.name, "data-master": o.name, "data-owns": o.on ? null : o.owns || null },
      h("div", { class: "lbl" }, h("span", { text: o.label }), o.small ? h("small", { text: o.small }) : null),
      o.sensitivity ? sensSwitch(o.label, o.sensitivity) : switchInput(o.label, o.on, o.onChange))));
}

// sensSwitch is a feature's switch on a sensitivity's page (SN2a, P7): the
// kit's segmented Base · On · Off. s: {state ("base" | "on" | "off"),
// base (what the base has: "on", "off", "on for 2 of 3"), title (each
// product's, the tooltip), pick(state)}. Base writes nothing; On and Off
// are the sensitivity's own (tinted, P5).
// (s.noOff: why Off is not offered, its tooltip; SN3a.)
export function sensSwitch(label, s) {
  const bar = segmented(label, [{ value: "base", label: "Base · " + (s.base || "off"), title: s.title || null, attrs: { "data-switch": "base" } },
    { value: "on", label: "On", attrs: { "data-switch": "on" } }, { value: "off", label: "Off", disabled: !!s.noOff, title: s.noOff || null, attrs: { "data-switch": "off" } }],
  s.state || "base", (v) => s.pick(v), { class: "sswitch" + (s.state && s.state !== "base" ? " linked" : "") });
  bar.dataset.sensSwitch = s.state || "base";
  return bar;
}
