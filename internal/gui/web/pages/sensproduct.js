// pages/sensproduct.js: a sensitivity's liability files on the product
// page's frame (SN2b): #/sensitivity/<name>/product/<line>/<section>[/<sub>]
// one product's override, #/sensitivity/<name>/products/<section>[/<sub>]
// its every-product file. The product page in sensitivity mode (P1): the
// same frame (the crumb "Sensitivities › <name> › <product> › <section>",
// the section's title, the footer's Save), the same index (the sections
// by name only; its head the sensitivity's name and the product, a small
// menu to switch products, the same section kept), one section per page,
// routed by sectioned.js. One product's sections are its own but Policies
// and Reinsurance (a sensitivity changes assumptions, not the in-force
// file or the treaty file's link); every product's are the union of the
// run's products' (GET /api/layout/every). Every field is the standard
// source field in sensitivity mode (form.js, kit.js). The page's one quiet
// note: a changed input some product does not take, else the keys a save
// left out as the base has them. The old routes
// (#/sensitivities/override/<file>?product=…[&all=1]) redirect here.

import { api, ApiError } from "../api.js";
import { pages, shell, addRedirect, route } from "../shell.js";
import { h, resolvePath, dirname, fill, editText, button } from "../ui.js";
import { dropdown } from "../kit.js";
import { model } from "../model.js";
import { sensFile, sensInforce } from "./sensitivities.js";
import { resolveSection, keptQuery, sectionIndex } from "./sectioned.js";
import { notApplied, sensHead, firstChange, sensSections } from "./senssections.js";
import { sensitivityPage } from "./senspage.js";

const enc = (p) => encodeURIComponent(p);

// sensHref is a sensitivity's page for one product (line) or every
// product (line ""), at a section and sub-page.
export const sensHref = (name, line, sec, sub) => "#/sensitivity/" + enc(name) + (line ? "/product/" + enc(line) : "/products") + (sec ? "/" + sec + (sub ? "/" + sub : "") : "");

// NOT_SECTIONS are the product page's sections a sensitivity does not
// have (sensitivity_layout.go notInSensitivity): Current balances is
// in-force data (CB1).
const NOT_SECTIONS = new Set(["policies", "balances", "reinsurance"]);

// sensLayout is one product's layout as a sensitivity draws it: its
// sections but Policies, Reinsurance and a section with nothing to draw.
const sensLayout = (layout) => (layout ? { ...layout, sections: (layout.sections || []).filter((s) => !NOT_SECTIONS.has(s.id) && (s.blocks || []).length) } : layout);

// readSens is the run's sensitivities and the one named: {path, item,
// lines: [[line, file]], all (the every-product file, absolute)}; inFile
// another sensitivities file (?in=: a declared stress's, VB02_2c). (The
// asset pages' too: sensasset.js.)
export async function readSens(m, name, inFile) {
  const path = inFile || (await sensFile(m.st)).path;
  const doc = await api.doc("sensitivities", path, "", true);
  const item = (doc.values.sensitivities || []).find((s) => s.name === name);
  if (!item) return null;
  const sdir = dirname(path);
  const lines = (item.lines || []).filter(([, f]) => typeof f === "string").map(([l, f]) => [l, resolvePath(sdir, f)]);
  return { path, item, lines, all: item.all_lines ? resolvePath(sdir, item.all_lines) : "" };
}

// The old routes: a file's path to its sensitivity's page (the file's
// sensitivity read from the run's sensitivities), the section kept
// (?s=section-…), with the file's line or every product.
addRedirect(async (path) => {
  const mt = /^sensitivities\/override\/(.+)$/.exec(path);
  if (!mt) return null;
  const file = decodeURIComponent(mt[1]);
  const q = new URLSearchParams(location.hash.split("?")[1] || "");
  const m = await model();
  const { path: sp } = await sensFile(m.st);
  const doc = await api.doc("sensitivities", sp, "", true);
  const sdir = dirname(sp);
  for (const s of doc.values.sensitivities || []) {
    const keep = new URLSearchParams();
    for (const k of ["s", "field", "q"]) if (q.get(k)) keep.set(k, q.get(k));
    const tail = keep.toString() ? "?" + keep : "";
    if (s.all_lines && resolvePath(sdir, s.all_lines) === file) return sensHref(s.name, "").slice(2) + tail;
    for (const [l, f] of s.lines || []) if (typeof f === "string" && resolvePath(sdir, f) === file && (!q.get("line") || q.get("line") === l)) return sensHref(s.name, l).slice(2) + tail;
  }
  // A file no sensitivity of the run names: the list.
  return "sensitivities/all";
});

// sensRoutes are a sensitivity's other pages, by the route's part after
// its name (sensasset.js: portfolio, portfolios; the strategy, the
// financials): #/sensitivity/<name>/<part>/….
export const sensRoutes = {};

pages.register("sensitivity", async ({ args, shown }) => {
  if (sensRoutes[args[1]]) return sensRoutes[args[1]](args);
  const name = args[0] || "";
  // #/sensitivity/<name>: its own page (SN3b, senspage.js).
  if (!args[1]) return sensitivityPage(name, new URLSearchParams(location.hash.split("?")[1] || "").get("in") || "");
  const m = await model();
  const sens = await readSens(m, name, new URLSearchParams(location.hash.split("?")[1] || "").get("in") || "");
  if (!shown()) return;
  if (!sens) throw new Error("The run has no sensitivity " + name + ".");
  const every = args[1] === "products";
  const lineName = every ? "" : args[1] === "product" ? args[2] || "" : "";
  if (args[1] !== "products" && args[1] !== "product") throw new Error("No such page.");
  const line = every ? null : m.lines.find((l) => l.name === lineName);
  if (!every && !line) throw new Error("The model has no product " + lineName + ".");
  const entry = every ? null : sens.lines.find(([l]) => l === lineName);
  if (!every && !entry) throw new Error(name + " does not change " + lineName + ".");
  if (every && !sens.all) throw new Error(name + " does not change every product.");
  const file = every ? sens.all : entry[1];
  // The products of the run (the every-product page's), in its order.
  const products = [...new Set(m.lines.map((l) => l.product))];
  // One product's: its layout with a sensitivity's own groups (the
  // server's, UP1b: prudent-estimate mortality), never its own page's.
  const layout = sensLayout((await api.everyLayout(every ? "" : lineName)).layout);
  if (!shown()) return;
  // The route's own parts: [id, section, sub] (sectioned.js), id the
  // line, or "products".
  const skip = every ? 2 : 3;
  const parts = every ? ["products", ...args.slice(2)] : [lineName, ...args.slice(3)];
  const href = (sec, sub) => sensHref(name, lineName, sec, sub);
  const q0 = new URLSearchParams(location.hash.split("?")[1] || "");
  // ?field=<key> (the sensitivity's changes' rows): the section holding it.
  if (q0.get("field") && !q0.get("s")) q0.set("s", "field-" + q0.get("field"));
  // A route naming no section (the list's, New sensitivity's, a declared
  // stress's): the section holding the sensitivity's first change in the
  // product's section order (a lapse stress opens Lapse; decided in SN2b);
  // changing nothing yet, the first section.
  const named = parts[1] || "";
  if (!parts[1] && !q0.get("s")) {
    const doc = await (every ? api.allLinesDoc(file, true) : api.doc("liability", file, line.product, true)).catch(() => null);
    if (!shown()) return;
    const best = firstChange(layout, doc, ["basis_name"]);
    if (best) parts[1] = best.section;
  }
  const at = resolveSection(layout, parts, q0, {});
  if (named !== at.section || (parts[2] || "") !== at.sub) shell.replaceRoute(href(at.section, at.sub) + keptQuery(q0));
  const who = every ? "Every product" : lineName;
  const kind = every ? "" : m.productLabel(line.product);
  const itemName = (sec, n, form) => {
    let it = (((sec.blocks || [])[0] || {}).items || [])[0];
    while (it && !it.key && it.items) it = it.items[0];
    const v = form && it ? form.values()[it.key] : null;
    if (v && typeof v === "object" && !Array.isArray(v)) return Number(n) === 0 ? "Every policy" : "";
    const x = Array.isArray(v) ? v[Number(n)] : null;
    return x ? String(x.name || "") || "Item " + (Number(n) + 1) : "";
  };
  const switchState = (form) => (sec) => (sec.switch && form && form.featureOn ? (form.featureOn(sec.switch) ? "On" : "Off") : null);
  const index = (a, searching, form) => sectionIndex(layout, { href, searching: () => searching, at: () => a, state: switchState(form) });
  // The index's head: the sensitivity, the product and its type; with
  // several files, a small menu to switch between them (the same section).
  let page = null;
  const others = [...(sens.all ? [["", "Every product"]] : []), ...sens.lines.map(([l]) => [l, l])];
  const railTop = sensHead(name, { attr: "data-sens-product", who, text: every ? who : who + " · " + kind, menu: { id: "sens-products", label: "Other products ▾",
    items: others.map(([l, label]) => ({ label, value: l || "*", on: l === lineName })),
    pick: (v) => { const a = page ? page.at() : at; location.hash = sensHref(name, v === "*" ? "" : v, a.section, a.sub); } } });
  const read = every ? await sensInforce(m, true, products, "") : await sensInforce(m, false, line.product, lineName);
  if (!shown()) return;
  page = await sensSections({ name, who, layout, href, skip, resolve: (ps, q) => resolveSection(layout, ps, q, {}), at, itemName, index, railTop, base: sensHref(name, lineName),
    // The one quiet note: a changed input some product does not take.
    note: (form, words) => (every ? notApplied(layout, form.overrides() || [], words) : ""),
    doc: (here) => ({ kind: "liability", path: file, product: every ? products : line.product, allLines: every,
      summary: read.summary, inforceLine: read.line, inforce: read.inforce,
      // Every product: a section's read-back is each product's; the
      // products the sensitivity has a file for open on its page, the
      // others on their own (the base's).
      perProduct: () => h("span", { class: "per-product" }, m.lines.filter((l) => !l.new_sales_of).flatMap((l, i) => [i ? " · " : "",
        h("a", { href: sens.lines.some(([x]) => x === l.name) ? sensHref(name, l.name, here().section, here().sub) : "#/product/" + enc(l.name) + "/" + here().section, text: l.name })])) }) }).catch((err) => {
    if (!shown() || every || !(err instanceof ApiError) || err.status !== 409) throw err;
    return repairLost(file, err.message, shown);
  });
  return page;
});

// A change to an item the product no longer has (or has twice) has no safe
// effective value. Keep the normal form closed: the change is given another
// item of the product, or dropped, and only the sensitivity file is written.
async function repairLost(file, message, shown) {
  const { lost } = await api.lostItem(file);
  if (!shown()) return;
  shell.clearBanners();
  const controls = [];
  const act = async (fn) => {
    for (const c of controls) c.disabled = true;
    try {
      const result = await shell.queueSave(() => controls[0].isConnected && fn());
      if (!result) return;
      if (result.ok) shell.changed();
      if (!controls[0].isConnected) return;
      if (!result.ok) shell.banner("bad", result.saved ? "Saved, but the file does not load:" : "Not saved:", result.errors);
      else await route();
    } catch (err) {
      if (!(err instanceof ApiError)) throw err;
    } finally {
      for (const c of controls) c.disabled = false;
    }
  };
  const repair = (to) => act(() => api.repairLostItem({ path: file, key: lost.key, name: lost.name, item: lost.item, to }));
  const text = button("Edit sensitivity as text", () => act(async () => {
    const r = await editText(file, "assumptions");
    return r && { ...r, saved: true };
  }), "small", { "data-repair-text": "" });
  controls.push(text);
  let pick = null;
  if (lost && lost.names.length) {
    pick = dropdown("Change this " + lost.noun + " instead", lost.names.map((n) => [n, n]), "", (v) => { if (v) return repair(v); });
    pick.setAttribute("data-repair-pick", "");
    controls.push(pick);
  }
  const drop = lost ? button("Drop this change", () => repair(""), "small", { "data-repair-drop": "" }) : null;
  if (drop) controls.push(drop);
  fill(shell.main(), h("div", { class: "card", "data-repair-item": lost ? lost.key : "" },
    h("h2", { text: !lost ? "Check this sensitivity" : lost.name ? "Check the " + lost.noun + " \u201c" + lost.name + "\u201d" : "Check a change with no name" }),
    h("p", { role: "alert", text: lost ? lost.text : message }),
    pick ? h("p", {}, "If it was renamed, pick the " + lost.noun + " this change is for: ", pick) : null,
    drop ? h("p", {}, "If it was removed: ", drop) : null,
    text));
}
