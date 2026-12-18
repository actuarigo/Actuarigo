// globalsearch.js: the magnifier on the bar. It, ⌘K / Ctrl-K anywhere and
// / outside a text field open one search box over the page, which finds
// anything in the model (GET /api/search-index: menu items, every field of
// every document, sections, files, sensitivities, scenarios), matched as
// you type with the rail search's rule (search.js). Results are grouped by
// menu in the bar's order, labels that match first; a field on several
// lines is one row with the lines as chips, a line's chip grayed where the
// field's feature is off there. Choosing a result routes to it with ?s=
// (the element the shell lands on) and, for a field, ?q= (the words, which
// fill the page's rail search). The index is read on the first open and
// again after a save (shell.changed); the query is kept for the session.

import { api } from "./api.js";
import { h, fill } from "./ui.js";
import { shell } from "./shell.js";
import { menus } from "./menus.js";
import { shortcuts } from "./shortcuts.js";
import { words, matchesAll } from "./search.js";
import { model, lineStatus } from "./model.js";

const ROWS = 6; // rows a group shows before "n more"

let entries = null;  // the index, each entry with its group's haystack
let loading = null;  // the read under way
let featuresOn = {}; // line → Set of the features on in its assumptions
let featureLabels = {};
let query = "";      // kept for the session
let expanded = new Set(); // groups showing every row, for this query
let active = -1, chip = -1; // the row chosen with ↑ ↓, and its chip with ← →
let returnTo = null; // what had the focus before the box opened

const box = h("dialog", { class: "gsearch", "aria-label": "Search the model", role: "dialog", "aria-modal": "true" });
const input = h("input", { type: "search", class: "gsinput", placeholder: "Search the model…", "aria-label": "Search the model", role: "combobox",
  "aria-expanded": "true", "aria-controls": "gsresults", "aria-autocomplete": "list", autocomplete: "off", spellcheck: false });
const results = h("div", { class: "gsresults", id: "gsresults", role: "listbox", "aria-label": "Results" });
box.append(h("div", { class: "gshead" }, h("span", { class: "gsicon", "aria-hidden": "true" }, glass()), input), results);
// The box is in the page only while open, so a page's own dialogs are
// the page's only ones.

// glass is the magnifier icon.
function glass() {
  const ns = "http://www.w3.org/2000/svg";
  const svg = document.createElementNS(ns, "svg");
  svg.setAttribute("viewBox", "0 0 20 20");
  svg.setAttribute("width", "18");
  svg.setAttribute("height", "18");
  svg.setAttribute("aria-hidden", "true");
  const c = document.createElementNS(ns, "circle");
  for (const [k, v] of [["cx", "8.5"], ["cy", "8.5"], ["r", "5.5"]]) c.setAttribute(k, v);
  const l = document.createElementNS(ns, "line");
  for (const [k, v] of [["x1", "12.6"], ["y1", "12.6"], ["x2", "17"], ["y2", "17"]]) l.setAttribute(k, v);
  for (const el of [c, l]) {
    el.setAttribute("fill", "none");
    el.setAttribute("stroke", "currentColor");
    el.setAttribute("stroke-width", "1.8");
    el.setAttribute("stroke-linecap", "round");
  }
  svg.append(c, l);
  return svg;
}

// load reads the index (once until the next save), then, in the
// background, which features each line has on.
function load() {
  if (entries || loading) return loading;
  loading = (async () => {
    const r = await api.searchIndex();
    const hay = {};
    for (const e of r.entries) {
      if (e.group && e.haystack) hay[e.group] = e.haystack;
      if (e.group && !e.haystack) e.haystack = hay[e.group] || "";
    }
    entries = r.entries;
    loading = null;
    lineFeatures();
  })().catch((e) => { loading = null; entries = null; throw e; });
  return loading;
}

async function lineFeatures() {
  const m = await model(true).catch(() => null);
  if (!m) return;
  featureLabels = Object.fromEntries(m.schema.features.map((ft) => [ft.name, ft.label]));
  const sts = await Promise.all(m.lines.map((l) => lineStatus(m, l, true).catch(() => null)));
  featuresOn = {};
  m.lines.forEach((l, i) => { if (sts[i]) featuresOn[l.name] = new Set(sts[i].on); });
  if (box.open) {
    // Feature status decorates results without changing the order of rows or chips.
    const at = active, selectedChip = chip;
    draw();
    if (at >= 0) choose(at, selectedChip);
  }
}

// After a save the index is read again: on the next open, or now if open.
shell.onChanged(() => {
  entries = null;
  featuresOn = {};
  if (box.open) load().then(draw, drawError);
});

// off reports whether an entry's feature is off on its line.
const off = (e) => !!(e.feature && e.line && featuresOn[e.line] && !featuresOn[e.line].has(e.feature));
const turnOn = (e) => `Turn on ${featureLabels[e.feature] || e.feature} to use this`;

// rank orders a row by its label: the whole label, then its start, then
// anywhere in it, then the rest (a match in the help or key).
function rank(title, ws) {
  const t = title.toLowerCase(), q = ws.join(" ");
  if (t === q) return 0;
  if (t.startsWith(q)) return 1;
  if (matchesAll(ws, t)) return 2;
  return 3;
}

// matched is the matching entries as rows, grouped by menu in the bar's
// order: [{menu, rows: [{title, detail, entries}]}].
function matched(ws) {
  const adv = shell.advanced;
  const byGroup = new Map();
  entries.forEach((e, i) => {
    if ((e.advanced && !adv) || !matchesAll(ws, e.haystack)) return;
    const key = e.menu + "|" + (e.group || e.kind + "|" + e.route);
    let row = byGroup.get(key);
    if (!row) byGroup.set(key, (row = { menu: e.menu, title: e.title, detail: e.detail || "", entries: [], first: i, rank: rank(e.title, ws) }));
    row.entries.push(e);
  });
  const rows = [...byGroup.values()].sort((a, b) => a.rank - b.rank || a.first - b.first);
  return menus.list.map((m) => ({ menu: m, rows: rows.filter((r) => r.menu === m.id) })).filter((g) => g.rows.length);
}

// highlight marks the query's words in a text.
function highlight(text, ws) {
  if (!ws.length) return text;
  const re = new RegExp("(" + ws.map((w) => w.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")).join("|") + ")", "ig");
  const out = [];
  let last = 0;
  for (const m of String(text).matchAll(re)) {
    out.push(text.slice(last, m.index), h("mark", { text: m[0] }));
    last = m.index + m[0].length;
  }
  out.push(text.slice(last));
  return out;
}

// go routes to an entry: its route, and for a field the words, so the
// page's rail search narrows to it (not a treaty's field: its page is the
// treaty's, which the rail search does not draw; nor an exact one, a key
// the rail search does not list, landed on itself). The page open already
// routes again.
function go(e) {
  let to = e.route;
  if (e.kind === "field" && !e.exact && query.trim() && !/[?&]treaty=/.test(to)) to += (to.includes("?") ? "&" : "?") + "q=" + encodeURIComponent(query.trim());
  returnTo = null;
  close();
  if (location.hash === to) window.dispatchEvent(new HashChangeEvent("hashchange"));
  else location.hash = to;
}

function rowNode(r, id, ws) {
  const lines = [...new Set(r.entries.map((e) => e.line).filter(Boolean))];
  const chips = lines.length > 1 ? r.entries.filter((e, i) => e.line && r.entries.findIndex((x) => x.line === e.line) === i) : [];
  const allOff = r.entries.every(off);
  const detail = r.detail + (lines.length === 1 ? (r.detail ? " · " : "") + lines[0] : "");
  const node = h("div", { class: "gsrow" + (allOff ? " grayed" : ""), role: "option", id, "aria-selected": "false", title: allOff ? turnOn(r.entries[0]) : null,
    onclick: () => go(r.entries[0]) },
  h("span", { class: "gstitle" }, highlight(r.title, ws)),
  detail ? h("span", { class: "gsdetail", text: detail }) : null,
  chips.length ? h("span", { class: "gschips" }, chips.map((e, i) => h("span", { class: "gschip" + (off(e) ? " off" : ""), id: id + "-c" + i, role: "option", "aria-selected": "false",
    title: off(e) ? turnOn(e) : "Open on " + e.line, "data-line": e.line, onclick: (ev) => { ev.stopPropagation(); go(e); } }, e.line))) : null);
  node.entries = r.entries;
  node.chips = chips;
  return node;
}

function draw() {
  const ws = words(query);
  active = -1;
  chip = -1;
  input.removeAttribute("aria-activedescendant");
  if (!ws.length) return fill(results, h("p", { class: "gsnote muted", text: "Find any field, file, product, sensitivity or scenario in this model." }));
  if (!entries) return fill(results, h("p", { class: "gsnote muted", text: "Reading the model…" }));
  const groups = matched(ws);
  if (!groups.length) return fill(results, h("p", { class: "gsnote", text: `Nothing in this model matches "${query.trim()}".` }));
  let n = 0;
  fill(results, groups.map((g) => {
    const all = expanded.has(g.menu.id);
    const shown = all ? g.rows : g.rows.slice(0, ROWS);
    const more = g.rows.length - shown.length;
    return h("div", { class: "gsgroup", role: "group", "aria-labelledby": "gs-" + g.menu.id, "data-menu": g.menu.id },
      h("div", { class: "gsgrouphead", id: "gs-" + g.menu.id, text: g.menu.label }),
      shown.map((r) => rowNode(r, "gs-row-" + n++, ws)),
      more > 0 ? h("button", { type: "button", class: "gsmore link small", id: "gs-more-" + g.menu.id, tabIndex: -1, onclick: () => expand(g.menu.id) }, `${more} more`) : null);
  }));
}

function drawError(e) {
  fill(results, h("p", { class: "gsnote bad", text: "The model cannot be searched: " + (e && e.message ? e.message : e) }));
}

function expand(id) {
  const at = active;
  expanded.add(id);
  draw();
  if (at >= 0) choose(at);
  input.focus();
}

const rows = () => [...results.querySelectorAll(".gsrow, .gsmore")];

// choose marks the row at i (and its chip c) as the one Enter opens.
function choose(i, c = -1) {
  const all = rows();
  all.forEach((r) => { r.classList.remove("active"); r.setAttribute("aria-selected", "false"); });
  results.querySelectorAll(".gschip.active").forEach((x) => { x.classList.remove("active"); x.setAttribute("aria-selected", "false"); });
  active = Math.max(-1, Math.min(i, all.length - 1));
  chip = c;
  if (active < 0) return input.removeAttribute("aria-activedescendant");
  const row = all[active];
  const target = chip >= 0 && row.chips ? row.querySelectorAll(".gschip")[chip] : row;
  row.classList.add("active");
  target.classList.add("active");
  target.setAttribute("aria-selected", "true");
  input.setAttribute("aria-activedescendant", target.id);
  row.scrollIntoView({ block: "nearest" });
}

input.addEventListener("input", () => {
  query = input.value;
  expanded = new Set();
  draw();
});

input.addEventListener("keydown", (e) => {
  const all = rows();
  const row = all[active];
  const nChips = row && row.chips ? row.chips.length : 0;
  switch (e.key) {
    case "ArrowDown":
      e.preventDefault();
      choose(active + 1);
      break;
    case "ArrowUp":
      e.preventDefault();
      choose(active - 1);
      break;
    case "ArrowRight":
    case "ArrowLeft":
      if (!nChips) return;
      e.preventDefault();
      choose(active, Math.max(-1, Math.min(nChips - 1, chip + (e.key === "ArrowRight" ? 1 : -1))));
      break;
    case "Enter": {
      e.preventDefault();
      const target = row || all[0];
      if (!target) return;
      if (target.classList.contains("gsmore")) target.click();
      else go(chip >= 0 && target.chips[chip] ? target.chips[chip] : target.entries[0]);
      break;
    }
    case "Escape":
      e.preventDefault();
      close();
      break;
  }
});

// The dialog's own Esc (a cancel) closes it the same way.
box.addEventListener("cancel", (e) => { e.preventDefault(); close(); });
box.addEventListener("click", (e) => { if (e.target === box) close(); }); // the backdrop

// open shows the box, focused, with the last query and its results.
export function open() {
  if (box.open) { input.focus(); input.select(); return; }
  returnTo = document.activeElement;
  input.value = query;
  document.body.append(box);
  box.showModal();
  input.focus();
  input.select();
  draw();
  const p = load();
  if (p) p.then(draw, drawError);
}

function close() {
  if (!box.open) return;
  box.close();
  box.remove();
  if (returnTo && returnTo.isConnected && returnTo.focus) returnTo.focus();
  returnTo = null;
}

// typing reports whether a key goes to a text field, select or editable
// element (where / types a slash).
const typing = (t) => !!(t && t.closest && (t.closest("input, textarea, select, [contenteditable]") || t.isContentEditable));

document.addEventListener("keydown", (e) => {
  if ((e.metaKey || e.ctrlKey) && !e.altKey && !e.shiftKey && e.key.toLowerCase() === "k") {
    e.preventDefault();
    open();
  } else if (e.key === "/" && !e.metaKey && !e.ctrlKey && !e.altKey && !typing(e.target) && !document.querySelector("dialog[open]")) {
    e.preventDefault();
    open();
  }
});

const btn = document.getElementById("searchbtn");
if (btn) {
  btn.append(glass());
  btn.addEventListener("click", open);
}

shortcuts.register("⌘K or Ctrl-K", "Search the model", "Anywhere");
shortcuts.register("/", "Search the model", "Outside a text field");
shortcuts.register("↑ ↓", "Move through the results", "In the model search");
shortcuts.register("← →", "Move through a result's lines", "In the model search");
shortcuts.register("Enter", "Open the result", "In the model search");
shortcuts.register("Esc", "Close the search, back to where you were", "In the model search");
