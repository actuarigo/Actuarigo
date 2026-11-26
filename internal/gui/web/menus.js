// menus.js: the top bar: a menu per entry of the server's registry
// (state.menus, internal/gui/menus.go), drawn from it; which item owns a
// route; the mark on the menu holding the page.
//
// A page module can give an item a status (menus.status): tags beside the
// item's label, and a dot on its menu's label while any item has one. A
// conditional item (the registry's conditional) is hidden until its status
// says show.
//
// A menu opens on a click, never on hover. Its button takes Enter, Space or
// ↓ to open it with focus on its first item; in an open menu ↑ and ↓ move
// (wrapping), Enter follows, ← and → open the neighbouring menu, Esc closes
// it and returns to its button, Tab closes it. With no menu open, ← and →
// move along the bar, which is one tab stop. A click outside closes it, and
// so does following an item. Below 720 px the menus fold into one Menu
// button whose panel lists them as headed groups (style.css shows one or
// the other; the same keys work in it).
//
// The Help (?) menu sits at the bar's right (#helpbar), its own tab stop,
// with the same behaviour; ← and → go round from the bar's last menu to it
// and on to the first. Its items come from help.js (menus.help).

import { h, fill } from "./ui.js";
import { shortcuts } from "./shortcuts.js";

let list = [];
let bar = [];        // the full bar's menus: {id, btn, panel, wrap}
let compact = null;  // the narrow window's Menu
let open = null;     // the menu open now
let help = null;     // the Help menu
let helpItems = [];  // its items: {id, label, description, href, run}
const statuses = {}; // item id → the function that reads its status
let generation = 0;  // the latest refresh; an older one's answer is dropped

const items = (m) => [...m.panel.querySelectorAll("[role=menuitem]")].filter((a) => !a.classList.contains("hidden"));

function setOpen(m, focus) {
  if (open && open !== m) close(open);
  open = m;
  m.panel.classList.remove("hidden");
  m.btn.setAttribute("aria-expanded", "true");
  const its = items(m);
  if (focus === "first" && its.length) its[0].focus();
  if (focus === "last" && its.length) its[its.length - 1].focus();
}

function close(m, toButton) {
  if (!m) return;
  m.panel.classList.add("hidden");
  m.btn.setAttribute("aria-expanded", "false");
  if (open === m) open = null;
  if (toButton) m.btn.focus();
}

// rove makes one of the bar's buttons its tab stop.
function rove(m) {
  bar.forEach((b) => b.btn.setAttribute("tabindex", b === m ? "0" : "-1"));
}

// ring is the menus ← and → go round: the bar's shown menus, then Help.
const ring = () => [...bar.filter((b) => b.btn.offsetParent !== null), help].filter(Boolean);

function neighbour(m, step) {
  const r = ring();
  const i = r.indexOf(m);
  return i < 0 ? null : r[(i + step + r.length) % r.length];
}

// itemLink is an item: a link to its route, or (run) an action.
function itemLink(it) {
  return h("a", { role: "menuitem", class: "menuitem" + (it.conditional ? " hidden" : ""), href: it.href || "#/" + it.id, tabIndex: -1, "data-item": it.id,
    onclick: (e) => {
      if (open) close(open);
      if (it.run) { e.preventDefault(); it.run(); }
    } },
  h("span", { class: "mi-head" }, h("span", { class: "mi-label", text: it.label }), h("span", { class: "mi-tags" })),
  it.description ? h("span", { class: "mi-desc", text: it.description }) : null);
}

// wire gives a menu its keys and its click.
function wire(m) {
  m.btn.addEventListener("click", (e) => {
    if (e.detail === 0) return; // a click made by Enter or Space: the keys below open it
    if (open === m) close(m);
    else setOpen(m);
  });
  m.btn.addEventListener("keydown", (e) => {
    const k = e.key;
    if (k === "Enter" || k === " " || k === "ArrowDown") { e.preventDefault(); setOpen(m, "first"); }
    else if (k === "ArrowUp") { e.preventDefault(); setOpen(m, "last"); }
    else if (k === "Escape") close(m);
    else if ((k === "ArrowLeft" || k === "ArrowRight") && ring().includes(m)) {
      e.preventDefault();
      const n = neighbour(m, k === "ArrowLeft" ? -1 : 1);
      if (open) close(open);
      rove(n);
      n.btn.focus();
    }
  });
  m.panel.addEventListener("keydown", (e) => {
    const its = items(m);
    const i = its.indexOf(document.activeElement);
    const k = e.key;
    if (k === "ArrowDown" || k === "ArrowUp") {
      e.preventDefault();
      its[(i + (k === "ArrowDown" ? 1 : -1) + its.length) % its.length].focus();
    } else if (k === "Home" || k === "End") {
      e.preventDefault();
      its[k === "Home" ? 0 : its.length - 1].focus();
    } else if (k === "Escape") {
      e.preventDefault();
      close(m, true);
    } else if (k === "Tab") {
      setTimeout(() => close(m), 0);
    } else if ((k === "ArrowLeft" || k === "ArrowRight") && ring().includes(m)) {
      e.preventDefault();
      const n = neighbour(m, k === "ArrowLeft" ? -1 : 1);
      close(m);
      rove(n);
      setOpen(n, "first");
    }
  });
}

// draw draws the bar: the registry's menus but the unlisted ones.
function draw(nav) {
  const shown = list.filter((mn) => !mn.unlisted);
  bar = shown.map((mn, i) => {
    const btn = h("button", { type: "button", class: "menubtn", id: "menubtn-" + mn.id, "data-menu": mn.id, "aria-haspopup": "menu", "aria-expanded": "false",
      "aria-controls": "menu-" + mn.id, tabIndex: i ? -1 : 0 }, h("span", { class: "mlabel", text: mn.label }), h("span", { class: "mdot hidden" }), h("span", { class: "caret", "aria-hidden": "true", text: "▾" }));
    const panel = h("div", { class: "menupanel hidden", role: "menu", id: "menu-" + mn.id, "aria-labelledby": "menubtn-" + mn.id }, mn.items.map(itemLink));
    const wrap = h("div", { class: "menu full" + (i >= shown.length - 2 ? " end" : ""), "data-menu": mn.id }, btn, panel);
    const m = { id: mn.id, label: mn.label, btn, panel, wrap };
    btn.addEventListener("focus", () => rove(m));
    wire(m);
    return m;
  });
  const cbtn = h("button", { type: "button", class: "menubtn", id: "menubtn-compact", "aria-haspopup": "menu", "aria-expanded": "false", "aria-controls": "menu-compact" },
    h("span", { class: "mlabel", text: "Menu" }), h("span", { class: "mdot hidden" }), h("span", { class: "caret", "aria-hidden": "true", text: "▾" }));
  const cpanel = h("div", { class: "menupanel hidden", role: "menu", id: "menu-compact", "aria-labelledby": "menubtn-compact" },
    shown.map((mn) => h("div", { role: "group", class: "mgroup", "data-menu": mn.id, "aria-labelledby": "mgroup-" + mn.id },
      h("div", { class: "mgroup-head", id: "mgroup-" + mn.id, text: mn.label }), mn.items.map(itemLink))));
  compact = { id: "", btn: cbtn, panel: cpanel, wrap: h("div", { class: "menu compact" }, cbtn, cpanel) };
  wire(compact);
  fill(nav, ...bar.map((m) => m.wrap), compact.wrap);
}

// drawHelp draws the ? button and its menu.
function drawHelp(box) {
  const btn = h("button", { type: "button", class: "menubtn helpbtn", id: "helpbtn", "aria-label": "Help", "aria-haspopup": "menu", "aria-expanded": "false", "aria-controls": "menu-help" },
    h("span", { class: "helpicon", "aria-hidden": "true", text: "?" }));
  const panel = h("div", { class: "menupanel hidden", role: "menu", id: "menu-help", "aria-labelledby": "helpbtn" }, helpItems.map(itemLink));
  help = { id: "help", label: "Help", btn, panel, wrap: h("div", { class: "menu end", "data-menu": "help" }, btn, panel) };
  wire(help);
  fill(box, help.wrap);
}

shortcuts.register("Enter, Space or ↓", "Open a menu with its first item chosen (↑: its last)", "On a menu's button");
shortcuts.register("← →", "Move along the bar's menus and Help", "On a closed menu's button");
shortcuts.register("↑ ↓", "Move between the items (Home, End: the first, the last)", "In an open menu");
shortcuts.register("Enter", "Follow the item", "In an open menu");
shortcuts.register("← →", "Open the neighbouring menu", "In an open menu");
shortcuts.register("Esc", "Close the menu, back to its button", "In an open menu");

// A click outside the open menu closes it.
document.addEventListener("click", (e) => { if (open && !open.wrap.contains(e.target)) close(open); });
window.addEventListener("hashchange", () => open && close(open));

export const menus = {
  // init(list) takes the registry from /api/state and draws the bar.
  init(l) {
    list = l || [];
    const nav = document.getElementById("menubar");
    if (nav) draw(nav);
    const box = document.getElementById("helpbar");
    if (box) drawHelp(box);
  },
  // help(items) sets the Help menu's items (help.js, before init).
  help(items) { helpItems = items; },
  get list() { return list; },
  // shows(itemID, kind) is what the item's page draws of a document kind
  // (the registry's Shows): {sections, keys}, each a list (empty: all).
  shows(itemID, kind) {
    const it = list.flatMap((m) => m.items).find((x) => x.id === itemID);
    const parts = ((it && it.shows) || []).filter((sh) => sh.kind === kind);
    return { sections: parts.flatMap((sh) => sh.sections || []), keys: parts.flatMap((sh) => sh.keys || []) };
  },
  // owner(name, path) is the {menu, item} that owns a page: the item whose
  // id is the page's name, else the one with the longest route prefix
  // (also) the path starts with; null for a page no menu holds.
  owner(name, path) {
    let best = null, len = -1;
    for (const m of list) {
      for (const it of m.items) {
        if (it.id === name) return { menu: m, item: it };
        for (const a of it.also || []) {
          if ((path + "/").startsWith(a) && a.length > len) { best = { menu: m, item: it }; len = a.length; }
        }
      }
    }
    return best;
  },
  // status(itemID, fn): fn resolves to the item's status, {tags: [{text,
  // kind, title}], attention: "2 products need attention", show} (attention
  // names the problem on the menu's dot, lit by a tag that is not grey: a
  // grey tag is a plain label; show: a conditional item is drawn).
  status(itemID, fn) { statuses[itemID] = fn; },
  // refresh() reads every status again (at start and after a save); the
  // bar does not wait for it.
  async refresh() {
    const gen = ++generation;
    const got = await Promise.all(Object.entries(statuses).map(([id, fn]) => Promise.resolve().then(fn).catch(() => null).then((st) => [id, st])));
    if (gen !== generation) return;
    const byItem = Object.fromEntries(got);
    for (const [id, st] of got) {
      if (list.some((mn) => mn.items.some((it) => it.id === id && it.conditional))) {
        document.querySelectorAll(`.menubar [data-item="${id}"]`).forEach((a) => a.classList.toggle("hidden", !(st && st.show)));
      }
      document.querySelectorAll(`.menubar [data-item="${id}"] .mi-tags`).forEach((box) => fill(box,
        ((st && st.tags) || []).map((t) => h("span", { class: "tag " + (t.kind || "grey"), text: t.text, title: t.title || "" }))));
    }
    const all = [];
    for (const m of bar) {
      const say = list.find((x) => x.id === m.id).items.map((it) => byItem[it.id]).filter((st) => st && st.tags && st.tags.some((t) => t.kind && t.kind !== "grey")).map((st) => st.attention || "needs attention");
      m.btn.querySelector(".mdot").classList.toggle("hidden", !say.length);
      if (say.length) m.btn.setAttribute("aria-label", `${m.label}: ${say.join("; ")}`);
      else m.btn.removeAttribute("aria-label");
      if (say.length) all.push(`${m.label}: ${say.join("; ")}`);
    }
    if (compact) {
      compact.btn.querySelector(".mdot").classList.toggle("hidden", !all.length);
      if (all.length) compact.btn.setAttribute("aria-label", "Menu. " + all.join(". "));
      else compact.btn.removeAttribute("aria-label");
    }
  },
  // mark(owner) marks the menu holding the page and its item.
  mark(owner) {
    const menu = owner ? owner.menu.id : "", item = owner ? owner.item.id : "";
    document.querySelectorAll(".menubar .menu.full").forEach((w) => w.classList.toggle("active", w.dataset.menu === menu));
    document.querySelectorAll(".menubar .mgroup").forEach((g) => g.classList.toggle("active", g.dataset.menu === menu));
    document.querySelectorAll(".menubar [role=menuitem]").forEach((a) => {
      if (a.dataset.item === item) a.setAttribute("aria-current", "page");
      else a.removeAttribute("aria-current");
    });
  },
};
