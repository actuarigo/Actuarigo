// pages/sensasset.js: a sensitivity's asset stress on the class and
// portfolio pages (SN3a): #/sensitivity/<name>/portfolio/<portfolio>/<section>
// a portfolio's stress, #/sensitivity/<name>/portfolios/<section> its
// every-portfolio file; a class input's section is
// …/class/<type>/<section>[/<sub>]. The pages in sensitivity mode (P1): the
// product and class pages' frame, index and moves (sectioned.js, as
// sensproduct.js has them), one section per page, every input the
// standard source field in sensitivity mode (form.js, kit.js). The layout
// is the server's (GET /api/layout/stress): the portfolio page's sections
// that hold the portfolio file's keys, then each class type the covered
// portfolios hold, on that type's class page layout, with no Holdings,
// Current balances or Classification (a stress changes assumptions, not
// holdings). The index lists those sections, then the class types, the
// open type's sections under it. A class input's In-force column and
// Varies by… read the covered classes' holdings files (only a column
// every file has, through an attribute its format already declares: a
// sensitivity never writes a file the base reads, P9). Read-backs are the
// class describers' with the stress applied (one portfolio: the type's
// first class); on every portfolio one line leading to each portfolio.
// The page's one note: a changed input some covered class does not take,
// else the keys a save left out as the base has them. The old routes
// (#/sensitivities/portfolio/<file>[?all=1]) and SN1b's change rows'
// (…/every-portfolio, …/asset/<class>/<section>) land here.

import { api } from "../api.js";
import { shell, addRedirect, reroute } from "../shell.js";
import { h, fill, resolvePath, dirname } from "../ui.js";
import { model } from "../model.js";
import { dropdown } from "../kit.js";
import { group } from "../inforcepage.js";
import { placeOf } from "../layout.js";
import { sensFile, everySummary, readOnlyInforce } from "./sensitivities.js";
import { readSens, sensRoutes } from "./sensproduct.js";
import { notApplied, sensHead, firstChange, sensSections } from "./senssections.js";
import { METHOD_WORDS } from "./classes.js";
import { ruleWords } from "../salepriority.js";
import { resolveSection, keptQuery } from "./sectioned.js";

const enc = (p) => encodeURIComponent(p);
// inQuery keeps the route's ?in= (a declared stress's own sensitivities
// file) on the crumb to the sensitivity's page (SN3b).
const inQuery = () => { const f = new URLSearchParams(location.hash.split("?")[1] || "").get("in"); return f ? "?in=" + enc(f) : ""; };

// routeOf is a section id as the route writes it: a class type's section
// ("cml.credit") under class/<type>/.
const routeOf = (id) => (id.includes(".") ? "class/" + id.replace(".", "/") : id);

// stressHref is a sensitivity's stress page for one portfolio (portfolio
// "": every portfolio), at a section and sub-page.
export const stressHref = (name, portfolio, sec, sub) => "#/sensitivity/" + enc(name) + (portfolio ? "/portfolio/" + enc(portfolio) : "/portfolios") +
  (sec ? "/" + routeOf(sec) + (sub ? "/" + sub : "") : "");

// sectionOfRoute is the section and sub-page a route's parts after the
// portfolio name: [section, sub], [class, type, section, sub], or SN1b's
// [asset, class, section, sub] (the class's type, typeOf).
function sectionOfRoute(rest, typeOf) {
  if (rest[0] === "class" && rest[1]) return [rest[1] + "." + (rest[2] || ""), rest[3] || ""];
  if (rest[0] === "asset" && rest[1]) { const t = typeOf(rest[1]); return t ? [t + "." + (rest[2] || ""), rest[3] || ""] : ["", ""]; }
  return [rest[0] || "", rest[1] || ""];
}

// stressInforce is what a class input's In-force column and Varies by…
// read: the covered classes' holdings files merged (everySummary: a column
// some file lacks names it; the attributes reading the same header in
// every format; each field's values across the files), read only.
async function stressInforce(classes) {
  const ss = await Promise.all(classes.map((c) => api.classSummary(c.name).catch(() => null)));
  const summary = everySummary(classes, ss);
  if (!summary) return { summary: null, inforce: null };
  summary.holdings = true;
  return { summary, inforce: readOnlyInforce(summary) };
}

// boughtSummary is what a strategy variant's Varies by… reads for the
// costs of what it buys (bought_assets' rules on holdings): the fields a
// bond it buys is matched on (assets/strategyfile.go applyBought), each
// with its values: kind bonds, portfolio reinvestment, statement schedule
// D, and each template's rating and asset class (sector; other when
// blank), from the file's templates or else its purchase universe. A field
// with one value is offered grayed, as a line's is (choices). Read only:
// there is no holdings file to declare a column in.
async function boughtSummary(file, doc) {
  let rows = (doc && doc.values && doc.values.templates) || [];
  if (!rows.length) rows = ((await api.strategyUniverse(file).catch(() => null)) || {}).rows || [];
  const dim = (xs) => {
    const values = [...new Set(xs.map((x) => String(x ?? "").trim()).filter(Boolean))].sort();
    return { values, count: values.length, counts: {}, many: false, blanks: 0 };
  };
  return { holdings: true, columns: [], unused: [], unmapped: [], attr_names: [], attr_numbers: [], attr_columns: {},
    dims: { kind: dim(["bonds"]), rating: dim(rows.map((r) => r.rating)), sector: dim(rows.map((r) => r.asset_class || "other")),
      portfolio: dim(["reinvestment"]), statement_schedule: dim(["D"]) } };
}

// The old routes, by a file's path: a stress file's page (?all=1 the
// every-portfolio file), a strategy variant's (#/sensitivities/strategy/),
// and a sensitivity's financials override opened as a document
// (#/doc/financials/, the list's link): the run's sensitivity naming the
// file, its page; a stress or variant no sensitivity names, the list; a
// financials file none names stays where it is.
addRedirect(async (path) => {
  const mt = /^(sensitivities\/portfolio|sensitivities\/strategy|doc\/financials)\/(.+)$/.exec(path);
  if (!mt) return null;
  const file = decodeURIComponent(mt[2]);
  const m = await model();
  const { path: sp } = await sensFile(m.st);
  const doc = await api.doc("sensitivities", sp, "", true).catch(() => null);
  const sdir = dirname(sp);
  const is = (f) => typeof f === "string" && f && resolvePath(sdir, f) === file;
  for (const s of (doc && doc.values.sensitivities) || []) {
    if (mt[1] === "sensitivities/portfolio") {
      if (is(s.all_portfolios)) return stressHref(s.name, "").slice(2);
      for (const [p, f] of s.portfolios || []) if (is(f)) return stressHref(s.name, p).slice(2);
    }
    if (mt[1] === "sensitivities/strategy" && is(s.strategy)) return "sensitivity/" + enc(s.name) + "/strategy";
    if (mt[1] === "doc/financials" && is(s.financials)) return "sensitivity/" + enc(s.name) + "/financials";
  }
  return mt[1] === "doc/financials" ? null : "sensitivities/all";
});

// stressPage draws #/sensitivity/<name>/portfolio[s]/… (args: the route
// after #/sensitivity/).
async function stressPage(args) {
  const shown = shell.opened();
  const name = args[0] || "";
  const every = args[1] === "portfolios" || args[1] === "every-portfolio";
  const portfolio = every ? "" : args[2] || "";
  const q0 = new URLSearchParams(location.hash.split("?")[1] || "");
  const inFile = q0.get("in") || "";
  const m = await model();
  const sens = await readSens(m, name, inFile);
  if (!sens) throw new Error("The run has no sensitivity " + name + ".");
  const r = await api.stressLayout(name, portfolio, inFile);
  if (!shown()) return;
  const layout = r.layout;
  const types = r.types || [];
  const typeOfSec = (id) => types.find((t) => id.startsWith(t.id + ".")) || null;
  const typeOfClass = (c) => (types.find((t) => t.classes.some((x) => x.name === c)) || {}).id || "";
  const secOf = (id) => (layout.sections || []).find((s) => s.id === id) || null;
  const firstOf = (t) => ((layout.sections || []).find((s) => s.id.startsWith(t.id + ".")) || {}).id || "";
  const href = (sec, sub) => stressHref(name, portfolio, sec, sub);
  // The route's own parts: [id, section, sub] (sectioned.js), from the
  // page's (a class type's section, SN1b's class route).
  const resolve = (parts, q) => {
    const [sec, sub] = sectionOfRoute(parts.slice(1), typeOfClass);
    return resolveSection(layout, [parts[0], sec, sub], q, {});
  };
  // ?field=<key> (the sensitivity's changes' rows): the section holding it.
  if (q0.get("field") && !q0.get("s")) q0.set("s", "field-" + q0.get("field"));
  q0.delete("field");
  const rest = args.slice(every ? 2 : 3);
  const doc = await (every ? api.allLinesDoc(r.file, true, "portfolio_stress") : api.doc("portfolio_stress", r.file, "", true)).catch(() => null);
  if (!shown()) return;
  const first = !rest.length && !q0.get("s") ? firstChange(layout, doc) : null;
  if (first) rest.push(...routeOf(first.section).split("/"));
  const at = resolve(["x", ...rest], q0);
  shell.replaceRoute(href(at.section, at.sub) + keptQuery(q0));
  const who = every ? "Every portfolio" : portfolio;
  let page = null;
  const form = () => page && page.form;
  // The index: the portfolio's sections, then each class type, the open
  // type's sections under it.
  const index = (a, searching) => {
    const on = searching ? null : typeOfSec(a.section);
    const out = [];
    for (const s of layout.sections || []) {
      const t = typeOfSec(s.id);
      if (!t) { out.push({ id: s.id, label: s.title, href: href(s.id), active: !searching && s.id === a.section }); continue; }
      if (firstOf(t) === s.id) out.push({ id: "type-" + t.id, label: t.label, href: href(s.id), active: false });
      if (on && on.id === t.id) out.push({ id: s.id, label: s.title, href: href(s.id), active: !searching && s.id === a.section, sub: true });
    }
    return out;
  };
  const files = [...(sens.item.all_portfolios ? [["", "Every portfolio"]] : []), ...(sens.item.portfolios || []).filter(([, f]) => typeof f === "string").map(([p]) => [p, p])];
  const railTop = sensHead(name, { attr: "data-sens-place", who: "", text: every ? who : who + " · Asset portfolio", menu: { id: "sens-portfolios", label: "Other portfolios ▾",
    items: files.map(([p, label]) => ({ label, value: p || "*", on: p === portfolio })),
    pick: (v) => { location.hash = stressHref(name, v === "*" ? "" : v, page ? page.at().section : at.section); } } });
  // A row set on another section of the page (the portfolio's default
  // method on a class type's Credit; a key an earlier type draws): its
  // value in the page's words and its section.
  const methodOf = () => {
    const own = doc && doc.own && doc.own["defaults.method"];
    // The form's once open (sensSections draws it again before it hands
    // the page back: then the stress's own file's values, its base's).
    const v = (form() ? form().values()["defaults.method"] : null) || (doc && ((doc.values || {})["defaults.method"] || (doc.base_values || {})["defaults.method"])) || (own && own.same ? own.value : null);
    return v ? METHOD_WORDS[v] || "Not set" : every && own && !own.same ? "each portfolio's own" : "Not set";
  };
  const elsewhere = (key) => {
    const p = placeOf(layout, "field-" + key);
    if (!p) return null;
    if (key === "defaults.method") return { text: methodOf(), href: href(p.section) };
    const t = typeOfSec(p.section), s = secOf(p.section);
    return { text: (t ? t.label + " › " : "") + (s ? s.title : ""), href: href(p.section, p.sub) };
  };
  const here = () => (page ? page.at() : at);
  // The class a type's read-back and formula words read (one portfolio:
  // the type's first class).
  const assetClass = () => { const t = typeOfSec(here().section); return t && t.classes[0] ? t.classes[0].name : ""; };
  // Every portfolio: read-backs are each portfolio's; one with a stress
  // of its own in this sensitivity opens on its page, another on its own.
  const perProduct = () => h("span", { class: "per-product" }, (r.portfolios || []).flatMap((p, i) => {
    const a = here();
    const own = (sens.item.portfolios || []).some(([x]) => x === p);
    const t = typeOfSec(a.section);
    const cls = t ? t.classes.find((c) => c.portfolio === p) : null;
    const base = t ? (cls ? "#/asset/" + enc(cls.name) + "/" + a.section.split(".")[1] : null) : "#/portfolio/" + enc(p) + "/" + a.section;
    const to = own ? stressHref(name, p, a.section, a.sub) : base;
    return to ? [i ? " · " : "", h("a", { href: to, text: p })] : [];
  }));
  const read = await stressInforce(types.flatMap((t) => t.classes));
  if (!shown()) return;
  // A sale priority rule's sub-page: the holdings it applies to.
  const itemName = (sec, n, form) => {
    const rules = form ? form.values().sale_priority : null;
    return Array.isArray(rules) && rules[Number(n)] ? ruleWords(rules[Number(n)], { schema: m.schema }, Number(n) === rules.length - 1 && rules.length > 1) : "";
  };
  page = await sensSections({ name, who, layout, href, skip: every ? 2 : 3, resolve, at, index, railTop, base: stressHref(name, portfolio), redraw: true, itemName,
    mid: (a) => { const t = typeOfSec(a.section); return t ? [{ label: t.label, href: href(firstOf(t)) }] : []; },
    note: (f, words) => notApplied(layout, f.overrides() || [], words, "A class"),
    doc: () => ({ kind: "portfolio_stress", path: r.file, allLines: every, summary: read.summary, inforce: read.inforce, assetClass: every ? "" : assetClass, elsewhere,
      perWords: "Read-backs are per portfolio: open a portfolio", perProduct }) });
  return page;
}

sensRoutes.portfolio = stressPage;
sensRoutes.portfolios = stressPage;
sensRoutes["every-portfolio"] = stressPage;

// #/sensitivity/<name>/financials/<section> (SN3a §4): a sensitivity's
// financials override on the financials file's sections, in sensitivity
// mode.
sensRoutes.financials = async (args) => {
  const shown = shell.opened();
  const name = args[0] || "";
  const q0 = new URLSearchParams(location.hash.split("?")[1] || "");
  const m = await model();
  const sens = await readSens(m, name, q0.get("in") || "");
  if (!sens) throw new Error("The run has no sensitivity " + name + ".");
  if (!sens.item.financials) throw new Error(name + " does not change the financial statements.");
  const file = resolvePath(dirname(sens.path), sens.item.financials);
  const layout = (await api.financialsLayout()).layout;
  if (!shown()) return;
  const href = (sec, sub) => "#/sensitivity/" + enc(name) + "/financials" + (sec ? "/" + sec + (sub ? "/" + sub : "") : "");
  const resolve = (parts, q) => resolveSection(layout, parts, q, {});
  if (q0.get("field") && !q0.get("s")) q0.set("s", "field-" + q0.get("field"));
  q0.delete("field");
  const rest = args.slice(2);
  const doc = await api.doc("financials", file, "", true).catch(() => null);
  if (!shown()) return;
  const first = !rest.length && !q0.get("s") ? firstChange(layout, doc) : null;
  if (first) rest.push(first.section);
  const at = resolve(["financials", ...rest], q0);
  shell.replaceRoute(href(at.section, at.sub) + keptQuery(q0));
  return sensSections({ name, who: "Financial statements", layout, href, skip: 2, resolve, at, base: href(),
    index: (a, searching) => (layout.sections || []).map((s) => ({ id: s.id, label: s.title, href: href(s.id), active: !searching && s.id === a.section })),
    railTop: sensHead(name, { text: "Financial statements" }),
    doc: () => ({ kind: "financials", path: file }) });
};

// VARIANT is the strategy row's choice of a variant of the projection's.
const VARIANT = "*variant";
// STRATEGY_VARIANT is the choice of a variant (strategyRow's data-strategy,
// strategyChoices' value), for the pages placing the row.
export const STRATEGY_VARIANT = VARIANT;

// strategyChoices are the strategy row's choices besides Base: the
// model's strategies and none, but the projection's own (base: Base is
// it), and a variant of the projection's, offered only while the
// projection runs one of the model's (or the sensitivity has a variant).
export const strategyChoices = (list, base, variant) => [...(list.strategies || []).filter((x) => x.name !== base).map((x) => [x.name, x.name]),
  ...(base !== "none" ? [["none", "None (hold, keep cash in cash)"]] : []),
  ...((list.strategies || []).some((x) => x.name === base) || variant ? [[VARIANT, "A variant of the projection's"]] : [])];

// strategyRow is a sensitivity's strategy (SN3a §3.2): the kit's dropdown
// with Base first (the projection's own, never written), then the
// model's other strategies, none and a variant of the projection's; its
// small line "starter_fixed → ladder_10y". done() after a change is
// saved. (The sensitivity's own page places it too, SN3b.)
export async function strategyRow(m, sens, done) {
  const [list, { run }] = await Promise.all([api.portfolios(), sensFile(m.st)]);
  // A blank run strategy is none.
  const base = String(run.values.strategy || "").trim() || "none";
  const s = String(sens.item.strategy || "");
  const variant = !!s && s !== "none" && !(list.strategies || []).some((x) => x.name === s);
  const now = !s || s === base ? "" : variant ? VARIANT : s;
  const opts = strategyChoices(list, base, variant);
  const labelOf = (v) => (opts.find(([x]) => x === v) || [v, v])[1];
  // Returning to Base (or the original strategy) while a write is in
  // flight is another selection. Only the final response may reroute.
  let revision = 0;
  const select = (value) => {
    const submitted = ++revision;
    const req = value === VARIANT ? { variant: true } : value ? { strategy: value } : {};
    return shell.queueSave(async () => {
      const r = await api.sensStrategy({ path: sens.path, name: sens.item.name, ...req });
      if (!r?.ok) { if (r) shell.banner("bad", "Not changed:", r.errors); return; }
      shell.changed();
      if (submitted === revision) done();
    });
  };
  const baseWords = base === "none" ? "None (hold, keep cash in cash)" : base;
  const dd = dropdown("Strategy", opts, now, select,
    { sensitivity: { state: now ? "own" : "base", base: baseWords, pick: () => select("") } });
  const small = h("small", { "data-strategy-change": "", text: now ? baseWords + " → " + (variant ? "a variant of " + base : labelOf(now)) : "" });
  return h("div", { class: "row", id: "sens-strategy", "data-strategy": now || "base" }, h("div", { class: "lbl" }, h("span", { text: "Strategy" }), small), dd);
}

// #/sensitivity/<name>/strategy[/<section>] (SN3a §3): the strategy the
// sensitivity runs, its row (strategyRow) heading the page; a variant of
// the projection's on the strategy's sections in sensitivity mode, one
// per page (GET /api/layout/strategy: each key the standard field with
// Base, its lists item by item, the list rule), on the sensitivity's
// frame (sensSections); another of the model's strategies, or none, the
// row alone.
sensRoutes.strategy = async (args) => {
  const shown = shell.opened();
  const name = args[0] || "";
  const q0 = new URLSearchParams(location.hash.split("?")[1] || "");
  const m = await model();
  const sens = await readSens(m, name, q0.get("in") || "");
  if (!sens) throw new Error("The run has no sensitivity " + name + ".");
  const row = await strategyRow(m, sens, () => { shell.replaceRoute("#/sensitivity/" + enc(name) + "/strategy"); reroute(); });
  const s = String(sens.item.strategy || "");
  const list = await api.portfolios();
  if (!shown()) return;
  const variant = !!s && s !== "none" && !(list.strategies || []).some((x) => x.name === s);
  const href = (sec, sub) => "#/sensitivity/" + enc(name) + "/strategy" + (sec ? "/" + sec + (sub ? "/" + sub : "") : "");
  if (!variant) {
    shell.replaceRoute(href());
    const frame = shell.frame({ crumbs: [{ label: "Sensitivities", href: "#/sensitivities/all" }, { label: name, href: "#/sensitivity/" + enc(name) + inQuery() }, { label: "Strategy" }], title: "Strategy" });
    fill(frame.body, group("", row));
    fill(shell.main(), frame.el);
    shell.rail({ sections: [{ id: "strategy", label: "Strategy", href: href(), active: true }], top: sensHead(name, { text: "Strategy" }) });
    return null;
  }
  const file = resolvePath(dirname(sens.path), s);
  const layout = (await api.strategyLayout()).layout;
  const resolve = (parts, q) => resolveSection(layout, parts, q, {});
  if (q0.get("field") && !q0.get("s")) q0.set("s", "field-" + q0.get("field"));
  q0.delete("field");
  const rest = args.slice(2);
  const doc = await api.doc("strategy", file, "", true).catch(() => null);
  const summary = await boughtSummary(file, doc);
  if (!shown()) return;
  const first = !rest.length && !q0.get("s") ? firstChange(layout, doc) : null;
  if (first) rest.push(first.section);
  const at = resolve(["strategy", ...rest], q0);
  shell.replaceRoute(href(at.section, at.sub) + keptQuery(q0));
  // The index: the kind's sections (a key the kind does not take is not
  // drawn: its section is left out).
  const kind = () => (doc && doc.values && doc.values.kind) || "";
  const takes = (sec) => (sec.blocks || []).some((b) => (b.items || []).some((it) => {
    const f = ((m.schema.kinds.strategy || {}).fields || []).find((g) => g.key === it.key);
    return !f || !f.depends_on || f.depends_on.values.includes(String(kind()));
  }));
  return sensSections({ name, who: "Strategy", layout, href, skip: 2, resolve, at, base: href(), lead: group("", row),
    itemName: (sec, n, form) => { const rules = form ? form.values()["bought_assets.sale_priority"] : null; return Array.isArray(rules) && rules[Number(n)] ? ruleWords(rules[Number(n)], { schema: m.schema }, Number(n) === rules.length - 1 && rules.length > 1) : ""; },
    index: (a, searching) => (layout.sections || []).filter(takes).map((x) => ({ id: x.id, label: x.title, href: href(x.id), active: !searching && x.id === a.section })),
    railTop: sensHead(name, { text: "Strategy · a variant of the projection's" }),
    doc: () => ({ kind: "strategy", path: file, summary }) });
};
