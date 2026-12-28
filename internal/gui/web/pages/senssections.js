// pages/senssections.js: a sensitivity's file drawn one section at a time on
// the product page's frame (SN2b, SN3a), the one body every sensitivity
// page shares: a product's (sensproduct.js), a portfolio stress's and the
// financials' (sensasset.js). The crumb "Sensitivities › <name> › <who>
// [› …] › <section>", the index and its head (the sensitivity, the file's
// place, a small menu to its other files), the moves between sections
// (sectioned.js), the page's one quiet note, the form (openDocument, in
// sensitivity mode) and its save's "Left out, as the base has them".

import { shell } from "../shell.js";
import { h } from "../ui.js";
import { note, menuAt } from "../kit.js";
import { placeOf, walk } from "../layout.js";
import { leaveTablePage } from "../tablepage.js";
import { openDocument, setFieldRouter } from "./doc.js";
import { sectionFrame, sectionNav } from "./sectioned.js";

const enc = (p) => encodeURIComponent(p);
// inQuery keeps the route's ?in= (a declared stress's own sensitivities
// file) on the crumb to the sensitivity's page (SN3b).
const inQuery = () => { const f = new URLSearchParams(location.hash.split("?")[1] || "").get("in"); return f ? "?in=" + enc(f) : ""; };

// sectionOnly is a row's name that says nothing away from its section ("Its
// terms", a market value adjustment's).
const sectionOnly = (name) => /^Its /.test(name || "");

// notApplied is the every-product page's one note: a changed input some
// product does not take (its row's takers), else "". who: what is left
// alone (an asset stress's page: "A class", sensasset.js).
export function notApplied(layout, overrides, nameOf, who = "A product") {
  const said = [];
  walk(layout, (it) => {
    if (it.kind === "field" && it.takers && overrides.includes(it.key) && !said.some((x) => x.key === it.key)) said.push({ key: it.key, text: (it.label && !sectionOnly(it.label) ? it.label : nameOf(it.key)) + ": " + it.takers });
  });
  return said.length ? who + " that does not take an input is left alone (" + said.map((x) => x.text).join("; ") + ")." : "";
}

// mergedNote says which inputs of an every-product file have settings each
// product runs at its own value, shown on Base (keys, the server's
// merged_parts: {key, label, none: the products without it, not changed, need:
// what would add it}), else "".
function mergedNote(parts) {
  if (!parts.length) return "";
  const none = parts.filter((p) => p.none).map((p) => ` ${p.label}: not changed on ${p.none.join(", ")}, which ${p.none.length === 1 ? "has" : "have"} none${p.need ? "; to add it, also give " + p.need.join(", ") : ""}.`);
  return parts.map((p) => p.label).join(", ") + ": a setting on Base is each product's own." + none.join("");
}

// sensNote is a sensitivity page's one quiet note: text() its words
// (the every-product page's notApplied), else the keys a save left out as
// the base has them (setLeft); hidden with neither.
export function sensNote(text) {
  const el = note("muted", "");
  el.id = "sens-note";
  el.classList.add("hidden");
  let left = "";
  const draw = () => {
    const t = text();
    el.textContent = t || left;
    el.classList.toggle("hidden", !(t || left));
  };
  return { el, draw, setLeft: (t) => { left = t; draw(); } };
}

// sensHead is the index's head: the sensitivity's name, the file's place
// (o.text; o.attr its data- attribute, valued o.who) and, with more than
// one file, a small menu to switch between them (o.menu: {id, label,
// items, pick}).
export function sensHead(name, o) {
  const m = o.menu;
  const switcher = m && m.items.length > 1 ? h("button", { type: "button", class: "link small", id: m.id, "aria-haspopup": "menu", text: m.label,
    onclick: (e) => menuAt(e.currentTarget, m.items, m.pick, { name: m.id }) }) : null;
  return h("div", { class: "product sens-head", id: "sens-head" }, h("b", { text: name }), h("span", { [o.attr || "data-sens-place"]: o.who ?? "", text: o.text }), switcher);
}

// firstChange is where a route naming no section opens: the section
// holding the file's first change in the layout's order (decided in SN2b),
// keys skip left out; null when it changes nothing yet (the first
// section).
export function firstChange(layout, doc, skip = []) {
  const rank = (p) => (layout.sections || []).findIndex((s) => s.id === p.section);
  return ((doc && doc.overrides) || []).filter((k) => !skip.includes(k)).map((k) => placeOf(layout, "field-" + k)).filter((p) => p && rank(p) >= 0)
    .sort((a, b) => rank(a) - rank(b))[0] || null;
}

// sensSections opens a sensitivity's file on the frame. o: name (the
// sensitivity), who (the file's place in the crumb: a product, "Every
// portfolio", "Financial statements"), layout, href(section, sub), skip
// and resolve(parts, query) (sectioned.js's), at (the route's place),
// itemName(section, n) a listed section's item's name, mid(at) crumbs
// between who and the section (a class type), index(at, searching, form)
// the index's entries, railTop, note(form, fieldWords) the one note's
// words, redraw (draw the form again once open, not only on a sub-page:
// rows read the form), lead (a row above the note), base (the routes the
// page draws itself), doc(here)
// openDocument's own options (kind, path, …; here() the page's place now).
// Returns the page, with at() its place.
export async function sensSections(o) {
  const shown = shell.opened();
  const { name, who, layout, href } = o;
  let at = o.at, page = null, form = null, merged = [];
  const head = [{ label: "Sensitivities", href: "#/sensitivities/all" }, { label: name, href: "#/sensitivity/" + enc(name) + inQuery() }];
  const itemName = o.itemName || (() => "");
  const frameFor = (a) => {
    const fr = sectionFrame(layout, a, { name: who, home: (layout.sections[0] || {}).id, href, itemName: (sec, n) => itemName(sec, n, form) });
    return { ...fr, crumbs: [...head, fr.crumbs[0], ...(o.mid ? o.mid(a) : []), ...fr.crumbs.slice(1)] };
  };
  const searching = () => !!(page && page.search && page.search.query);
  const reframe = () => {
    if (!page || !page.frame) return;
    const fr = searching() ? { crumbs: [...head, { label: who, href: href(at.section, at.sub) }, { label: "Search results" }], title: "Search results", back: null } : frameFor(at);
    page.frame.set(fr.crumbs, fr.title, fr.back);
  };
  const { go, show } = sectionNav({ href, skip: o.skip, resolve: o.resolve, at: () => at, setAt: (x) => { at = x; },
    page: () => page, frameFor,
    before: async (next) => {
      if ((next.section !== at.section || next.sub !== at.sub) && !(await leaveTablePage())) { shell.replaceRoute(href(at.section, at.sub)); return false; }
      return true;
    },
    after: () => notes.draw() });
  const unroute = setFieldRouter(async (key) => {
    const p = placeOf(layout, "field-" + key);
    if (p) await show(p.section, p.sub);
  });
  // fieldWords is a key's name on the page (never the key), or its label
  // where the name says nothing away from its section ("Its terms").
  const fieldWords = (k) => { const f = form && form.fieldOf(k); return f ? (sectionOnly(f.name) ? f.label : f.name || f.label) || "an input" : "an input"; };
  const notes = sensNote(() => (form ? [mergedNote(merged), o.note ? o.note(form, fieldWords) : ""].filter(Boolean).join(" ") : ""));
  page = await openDocument({ ...o.doc(() => at), sensitivity: true, layout,
    name: name + " · " + who, frame: frameFor(at), crumbs: [{ label: name + " · " + who }], section: at.section, sub: at.sub,
    subHref: (sec, sub) => href(sec, sub), sectionHref: (sec) => href(sec),
    rail: () => o.index(at, searching(), form), railTop: o.railTop, retitle: () => reframe(), onSearched: () => reframe(),
    frameMenu: (items) => page && page.frame && page.frame.menu(items),
    onChange: () => { notes.draw(); if (page) page.drawRail(); },
    afterWrite: (r) => { merged = (r && r.merged_parts) || []; notes.setLeft(r && r.dropped && r.dropped.length ? "Left out, as the base has them: " + r.dropped.map((d) => d.label || fieldWords(d.key)).join(", ") + "." : ""); },
    // (o.lead: a row heading every section, above the note: a strategy
    // variant's strategy row.)
    top: () => (o.lead ? h("div", {}, o.lead, notes.el) : notes.el),
  }).catch((e) => { unroute(); throw e; });
  if (!shown()) { unroute(); return; }
  form = page.form;
  merged = page.mergedParts;
  if (o.redraw || at.sub) { reframe(); form.redraw(); }
  notes.draw();
  page.drawRail();
  const leave = page.leave;
  return { ...page, at: () => at, go, leave: () => { unroute(); leave(); },
    within: (hash) => hash.split("?")[0] === o.base || hash.split("?")[0].startsWith(o.base + "/") };
}
