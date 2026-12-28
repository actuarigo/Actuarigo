// pages/sectioned.js: the routing, frame and index of a page drawn one
// section of a layout at a time (SPEC_UI_v2 §3), shared by the product
// page (product.js: a line's assumptions and in-force format) and the
// asset class page (classes.js: a class's assumptions file and holdings
// format). A page gives its layout and its own sub-pages through hooks;
// nothing here knows a line or a class.

import { shell } from "../shell.js";
import { placeOf } from "../layout.js";
import { button } from "../ui.js";
import { TABLE_SUB } from "../kit.js";

// resolveSection is the section and sub-page a route names: its path's
// (args[1] the section; args[2] a block's sub-page, or a listed section's
// item by its place, strategies/2; or one of the page's own sub-pages,
// hooks.ownSub(sec, args) giving it, else null), else an old page
// section's alias (hooks.aliases, by the ?s=section-<Title> it names),
// else where its ?s= target is placed, else hooks.first (when the layout
// has it) or the first section.
export function resolveSection(layout, args, q, hooks = {}) {
  const secs = (layout && layout.sections) || [];
  const sec = secs.find((x) => x.id === args[1]);
  if (sec) {
    const own = hooks.ownSub ? hooks.ownSub(sec, args) : null;
    if (own !== null && own !== undefined) return { section: sec.id, sub: own };
    // A field's table page (TB2b): table:<key>, on any section.
    const sub = args[2] && ((sec.blocks || []).some((b) => b.sub === args[2]) || (sec.listed && /^\d+$/.test(args[2])) || TABLE_SUB.test(args[2])) ? args[2] : "";
    return { section: sec.id, sub };
  }
  const target = q.get("s") || "";
  const alias = target.startsWith("section-") && (hooks.aliases || {})[target.slice(8)];
  if (alias) return { section: alias[0], sub: alias[1] };
  const p = placeOf(layout, target);
  if (p) return p;
  return { section: hooks.first && secs.some((x) => x.id === hooks.first) ? hooks.first : (secs[0] || {}).id || "", sub: "" };
}

// itemLabel is the label a section's layout gives key ("" for none).
const itemLabel = (sec, key) => {
  for (const b of sec.blocks || []) for (const it of b.items || []) if (it.key === key && it.label) return it.label;
  return "";
};

// keptQuery is the route's query, without what an old route meant for the
// setup card (gone: ?setup, ?q, ?back).
export const keptQuery = (q) => {
  const k = new URLSearchParams(q);
  // ?q= was a question with ?setup=1; else it is the search's words.
  if (k.get("setup") === "1") { k.delete("q"); k.delete("back"); }
  k.delete("setup");
  k.delete("start"); // + Add new sales: read once
  const t = k.toString();
  return t ? "?" + t : "";
};

// sectionFrame is the frame of a section or sub-page of the layout:
// o.name the page's name (the crumb's first part, leading to o.home's
// section), o.href(section, sub), o.itemName(section, n) a listed
// section's item's name ("" before it is known); o.ownTitle(a), a page's
// own sub-page's title (null for none). {crumbs, title, back}.
export function sectionFrame(layout, a, o) {
  const sec = (layout.sections || []).find((x) => x.id === a.section) || { id: a.section, title: a.section };
  // A page's own sub-page (o.ownTitle(a), its title: a class's companion
  // file under Holdings), back to its section.
  const own = a.sub && o.ownTitle ? o.ownTitle(a) : null;
  if (own) return { crumbs: [{ label: o.name, href: o.href(o.home) }, { label: sec.title, href: o.href(sec.id) }, { label: own }], title: own, back: { href: o.href(sec.id), label: "‹ Back to " + sec.title } };
  // A field's table page: its title the field's label (o.tableTitle), else
  // "Table".
  const sub = a.sub ? (sec.blocks || []).find((b) => b.sub === a.sub) || (TABLE_SUB.test(a.sub) ? { sub: a.sub, title: (o.tableTitle && o.tableTitle(a.sub.slice(6))) || itemLabel(sec, a.sub.slice(6)) || "Table" } : null) : null;
  const item = a.sub && !sub && sec.listed ? o.itemName(sec, a.sub) : null;
  const crumbs = [{ label: o.name, href: o.href(o.home) }, { label: sec.title, href: o.href(sec.id) }];
  const subTitle = sub ? sub.title || sub.heading || sub.sub : "";
  if (sub) crumbs.push({ label: subTitle });
  if (item !== null) crumbs.push({ label: item });
  return { crumbs, title: sub ? subTitle : item !== null ? item : sec.title,
    back: sub ? { href: o.href(sec.id), label: "‹ Back to " + sec.title } : item !== null ? { href: o.href(sec.id), label: "‹ Back to " + sec.title } : null };
}

// sectionIndex is the rail's sections, by name only (UI04): o.at the
// route's section, o.searching() whether the rail's search has words,
// o.state(sec) a switchable section's Off or On, kept unseen on its link
// for the tests (shell.rail's data-state).
export const sectionIndex = (layout, o) => (layout.sections || []).map((sec) => ({ id: sec.id, label: sec.title, href: o.href(sec.id), active: !o.searching() && sec.id === o.at().section,
  st: o.state ? o.state(sec) : null }));

// sectionNav is the moves between sections of one document (the shell's
// within): go(hash) draws the section a route names, show(section, sub)
// moves there with a new history entry. o.layout, o.href, o.resolve(parts,
// query) the route's place, o.at() and o.setAt(at) the page's place,
// o.page() the open page (frame, form, clearSearch, drawRail),
// o.frameFor(at); o.before(next, query) runs first (false stays where it
// is), o.after() once the page is drawn. o.skip: the route's parts before
// its id (1, the page's name: #/product/<line>/<section>; a sensitivity's
// page has its name and product before them, sensproduct.js).
export function sectionNav(o) {
  const go = async (hash) => {
    const [path, query] = hash.replace(/^#\/?/, "").split("?");
    const parts = path.split("/").map(decodeURIComponent).slice(o.skip || 1);
    const next = o.resolve(parts, new URLSearchParams(query || ""));
    if (o.before && (await o.before(next, query)) === false) return;
    if (parts[1] !== next.section || (parts[2] || "") !== next.sub) shell.replaceRoute(o.href(next.section, next.sub) + keptQuery(query || ""));
    const at = o.at();
    const moved = next.section !== at.section || next.sub !== at.sub;
    o.setAt(next);
    const page = o.page();
    // Following a search result (its section's link) ends the search, or
    // the form would draw the matches again instead of the page.
    // (A route carrying ?q= is the magnifier's: it keeps its words.)
    if (page.clearSearch && !new URLSearchParams(query || "").get("q")) page.clearSearch({ section: next.section, sub: next.sub });
    const fr = o.frameFor(next);
    page.frame.set(fr.crumbs, fr.title, fr.back);
    page.form.set({ section: next.section, sub: next.sub });
    if (o.after) o.after();
    page.drawRail();
    if (moved) window.scrollTo(0, 0);
  };
  // show moves to a section (a new history entry), drawn at once.
  const show = (sec, sub) => {
    const at = o.at();
    if (sec === at.section && (sub || "") === at.sub) return Promise.resolve();
    shell.pushRoute(o.href(sec, sub));
    return go(o.href(sec, sub));
  };
  return { go, show };
}

// footButton puts a button of the page's own (label, run; id) before
// Save in the frame's footer while on holds, and takes it out when not:
// Re-read file on the product page's In-force file and a class's
// Holdings.
export function footButton(page, on, label, run, id) {
  const foot = page && page.frame && page.frame.foot;
  if (!foot) return;
  const btn = foot.querySelector("#" + id);
  if (on && !btn) foot.querySelector("#btnSave")?.before(button(label, run, "", { id }));
  if (!on && btn) btn.remove();
}
