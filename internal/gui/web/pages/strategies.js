// pages/strategies.js: Assets › Reinvestment strategies: a card per
// strategy of the model (its name, its kind in words, "used by: projections
// …") with Open, Duplicate (copy or extend) and Remove (refused while a
// projection uses it), and + New strategy (a name, the kind, and for a kind
// that buys its first table: the simple corporate ladder or empty).
// Strategies are saved as assumption sets are: several files, each a full
// strategy or a variant of another (extends).
//
// The strategy page (#/strategy/<name>, spec 20b): the kind as three big
// choices (Hold to maturity, Invest new money by weight, Rebalance to a target mix), then only
// that kind's sections, drawn here from the file's values (the document's
// form holds them, so Save, overrides mode and the YAML view are the
// form's):
//
//   - What it buys: a row per bond (templates) with its share of spare
//     cash (weights, cash last); a universe file's rows read-only instead.
//     Change the mix later: rows from a year on, drawn only for a file that
//     has them (spec 23: a schedule is written through Edit as text, the
//     page keeps and edits one, and removing every row drops it). Year 1 is
//     the table; the file's form is the loader's: weights alone, or
//     weights_by_projection_year with the table as its from_year 1 entry.
//   - Target mix (Rebalance to a target mix): a row per bucket, its name, ratings,
//     term from and to, target, which bonds it buys; One slice per bond
//     fills it from What it buys; a note when new money and the targets
//     disagree; Change the targets later, as the mix's, only when present.
//     Rebalancing on one line.
//   - Cash; When cash runs short (Borrow shows its rate, limit and what is
//     sold beyond the limit).
//   - Advanced (collapsed): the universe file and its format (New file
//     format… comes back with layout=, which the page sets as the
//     universe's layout, to save), then the form's Trading, Spreads and
//     Costs of what it buys (blank: the portfolio's, shown).
//
// Switching kinds keeps the other kind's keys aside for the session and
// takes them out of the file; switching back restores them. Before a save
// the page checks the shares and targets make 100%, later rows are from
// year 2 on in order, Borrow has a rate and every bond a rating or a spread:
// the message sits beside the input. A key the page does not show that the
// file sets is listed at the bottom (the YAML view shows it). On the
// Assets menu's pages, the projection that does not read the assets says
// so at the top (incomeNote).

import { api } from "../api.js";
import { askName } from "../model.js";
import { typedName } from "../dom.js";
import { h, button, modal, toast, basename, dirname, field, fill, pickFile, clone, pctText, rateBox, sumsTo, checkNumber, typing, heldBefore, TOLERANCE, tenorWords, wholeNumber, integerDigits, integerPageValue } from "../ui.js";
import { relTo } from "../picker.js";
import { pages, shell, reroute } from "../shell.js";
import { openDocument, openTablePage } from "./doc.js";
import { TABLE_SUB } from "../kit.js";
import { removeStrategy, removeButton, whileRunning } from "./remove.js";
import { incomeNote } from "./holdings.js";

// KINDS are the kinds as three big choices: their names the schema's
// (docmeta.go strategyKindChoices, choiceLabels), their lines here.
const KINDS = [
  { id: "none", help: "Buy nothing. Cash from maturities and coupons stays in cash." },
  { id: "invest_new_money", help: "Invest each month's spare cash across the bonds below, by share. What the portfolio already holds does not count toward the shares." },
  { id: "target_mix", help: "Invest new money by weight, and every so often sell and buy to bring the whole portfolio, what it already holds included, back to the Target mix below." }];

// choiceLabels are a strategy key's options in words, by id: the schema's
// (docmeta.go), the one place they are declared.
const choiceLabels = (schema, key) => Object.fromEntries(((((schema || {}).kinds || {}).strategy || {}).fields || []).find((f) => f.key === key)?.choices?.map((c) => [c.id, c.label]) || []);
const STARTS = [{ id: "ladder", label: "A simple corporate ladder", help: "A-rated bonds of 2, 5, 7, 10 and 20 years, 20% each." },
  { id: "empty", label: "Empty", help: "No bonds yet: add them in the table." }];
const buys = (kind) => kind === "invest_new_money" || kind === "target_mix";

// named are the name dialog's rules for a new strategy: not one of the
// model's strategies, nor none (from the server).
const named = (list) => ({ taken: list.strategies.map((s) => s.name), reserved: list.reserved.strategy, why: "a projection's strategy: none selects no strategy" });

async function newStrategy(list) {
  let kind = "invest_new_money", start = "ladder";
  const startBox = h("div", { class: "field", id: "strategy-start" }, h("span", { class: "label", text: "Start with" }),
    h("div", { class: "stack" }, STARTS.map((k) => h("label", { class: "row radio" },
      h("input", { type: "radio", name: "start", value: k.id, checked: k.id === start, onchange: () => (start = k.id) }),
      h("span", {}, h("strong", { text: k.label }), " ", h("span", { class: "muted small", text: k.help }))))));
  const kindLabels = choiceLabels(await api.schema(), "kind");
  const radios = h("div", { class: "stack" }, KINDS.map((k) => h("label", { class: "row radio" },
    h("input", { type: "radio", name: "kind", value: k.id, checked: k.id === kind, onchange: () => { kind = k.id; startBox.classList.toggle("hidden", !buys(kind)); } }),
    h("span", {}, h("strong", { text: kindLabels[k.id] }), " ", h("span", { class: "muted small", text: k.help })))));
  const n = await askName({ title: "New strategy", ...named(list), id: "strategy-name", placeholder: "core_fixed_income",
    after: [h("div", { class: "field" }, h("span", { class: "label", text: "Kind" }), radios), startBox] });
  if (!n) return;
  const r = await api.changeStrategies({ action: "create", name: n, kind, start: buys(kind) ? start : "" });
  if (!r.ok) { shell.banner("bad", "Not created:", r.errors); return; }
  shell.changed();
  toast("Created " + n);
  location.hash = "#/strategy/" + encodeURIComponent(n);
}

async function duplicate(list, st) {
  let how = "copy";
  const n = await askName({ title: "Duplicate " + st.name, initial: st.name + "_2", ...named(list), action: "Duplicate",
    after: h("div", { class: "field" }, h("span", { class: "label", text: "How" }), field({ name: "How", kind: "choice", options: ["copy", "extend"] }, "copy", (v) => (how = v)),
      h("div", { class: "help", text: "Copy: a file of its own, starting as this one. Extend: a file of its own that inherits every value from this one, so only what differs is set." })) });
  if (!n) return;
  const r = await api.changeStrategies({ action: "duplicate", from: st.name, name: n, how });
  if (!r.ok) { shell.banner("bad", "Not duplicated:", r.errors); return; }
  shell.changed();
  toast("Added " + n);
  reroute();
}

function card(list, st) {
  const used = st.used_by.length;
  return h("article", { class: "pcard", "data-strategy": st.name },
    h("div", { class: "title" }, h("a", { href: "#/strategy/" + encodeURIComponent(st.name), text: st.name }), st.based_on ? h("span", { class: "tag gray", title: st.based_on, text: "based on " + basename(st.based_on) }) : null),
    h("div", { class: "feats" }, h("span", { class: "small kindtext", text: st.text }), st.errors.length ? h("span", { class: "tag warn", title: st.errors.join("\n"), text: "does not load" }) : null),
    h("div", { class: "meta" }, h("div", { class: "small muted used" }, used ? "Used by " + st.used_by.join(", ") : "Used by no projection")),
    h("div", { class: "acts" }, button("Open", () => (location.hash = "#/strategy/" + encodeURIComponent(st.name)), "primary small"),
      button("Duplicate", () => duplicate(list, st), "small", { "data-duplicate": st.name }),
      whileRunning(removeButton(async () => { if (await removeStrategy(st.name)) reroute(); }, { "data-remove": st.name }))));
}

pages.register("assets/strategies", async ({ shown }) => {
  const main = shell.main();
  shell.setCrumbs([]);
  fill(main, h("p", { class: "muted", text: "Reading the strategies…" }));
  const list = await api.portfolios();
  if (!shown()) return;
  shell.setActions([button("New strategy…", () => newStrategy(list), "primary", { id: "new-strategy" })]);
  fill(main, h("h1", { text: "Reinvestment strategies" }), incomeNote(list),
    h("p", { class: "muted small" }, "What a projection does with its cash: each projection runs one strategy, or none (hold to maturity, keep cash in cash), chosen under Assets on the projection's page. ",
      h("a", { href: "#/help/strategies", text: "Reinvestment strategies" })),
    list.strategies.length ? h("div", { class: "cards" }, list.strategies.map((st) => card(list, st)))
      : h("p", { class: "muted", id: "no-strategies", text: "No strategies yet: New strategy… sets one up. Until then, projections hold to maturity." }));
});

// ---- the strategy page -------------------------------------------------------

// pct writes a share as a percentage ("20%"); a share box reads and
// writes the decimal (0.07), its percent beside it. near1: shares that make
// 100%, by the engine's rule.
const pct = (x) => pctText(x || 0);
const near1 = (t) => sumsTo([t], 1, TOLERANCE.strategyWeights.value);
const sumOf = (m) => Object.values(m || {}).reduce((t, x) => t + (Number(x) || 0), 0);

// The keys only a kind that buys may hold, and those only Rebalance to a target mix
// may: switching to a kind that may not hold them puts them aside.
const BUY_KEYS = ["templates", "weights", "weights_by_projection_year", "shortfall", "beyond_limit", "min_trade", "first_trade", "universe.file", "universe.layout",
  "spreads.method", "spreads.table", "spreads.long_term_table", "spreads.grade_months", "spreads.pbr_rating_table", "spreads.rating_columns", "transaction_costs_bps", "bought_assets.investment_expense", "bought_assets.defaults.rate",
  "bought_assets.defaults.scalar_by_projection_year", "bought_assets.sale_priority", "cash.borrowing_rate", "cash.borrowing_limit_pct", "cash.minimum", "cash.minimum_pct", "cash.maximum_pct"];
const MIX_KEYS = ["buckets", "targets", "targets_by_projection_year", "tolerance", "rebalance_months", "measure"];
// The keys the page draws for each kind (the form's sections under
// Advanced draw the rest that a buying kind shows).
const FORM_KEYS = ["first_trade", "min_trade", "transaction_costs_bps", "cash.maximum_pct", "spreads.method", "spreads.table", "spreads.long_term_table", "spreads.grade_months",
  "spreads.pbr_rating_table", "spreads.rating_columns",
  "bought_assets.investment_expense", "bought_assets.defaults.rate", "bought_assets.defaults.scalar_by_projection_year", "bought_assets.sale_priority"];
const PAGE_KEYS = {
  none: ["kind", "cash.rate"],
  invest_new_money: ["kind", "templates", "weights", "weights_by_projection_year", "cash.rate", "cash.minimum", "cash.minimum_pct", "shortfall", "cash.borrowing_rate",
    "cash.borrowing_limit_pct", "beyond_limit", "universe.file", "universe.layout", ...FORM_KEYS],
};
PAGE_KEYS.target_mix = [...PAGE_KEYS.invest_new_money, ...MIX_KEYS];

// shortfallOf are the ways to raise cash (key shortfall, or beyond_limit:
// the sales only), [{id, label}] in the schema's words and order.
const shortfallOf = (schema, key = "shortfall") => Object.entries(choiceLabels(schema, key)).map(([id, label]) => ({ id, label }));

// steps reads a year-1 mapping and its later changes from the file's two
// forms: key alone, or byYear whose first entry (from_year 1) is year 1.
function steps(v, key, byYear, inner) {
  const list = v[byYear];
  if (Array.isArray(list) && list.length) return { first: clone(list[0][inner]) || {}, later: list.slice(1).map((r) => ({ from_year: r.from_year, [inner]: clone(r[inner]) || {} })) };
  return { first: clone(v[key]) || {}, later: [] };
}

// openStrategy opens a strategy file (the model's, or a sensitivity's
// variant) on the strategy page.
export async function openStrategy(path, opts) {
  const shown = shell.opened();
  const top = h("div", { class: "strategy-page" });
  const advancedForm = h("div", { id: "strategy-form" });
  let page = null;
  const rail = () => {
    const kind = page ? page.form.values().kind : "";
    const secs = ["Kind", ...(buys(kind) ? ["What it buys"] : []), ...(kind === "target_mix" ? ["Target mix", "Rebalancing"] : []), "Cash", ...(buys(kind) ? ["When cash runs short", "Advanced"] : [])];
    return secs.map((s) => ({ id: "section-" + s.replace(/\W+/g, "-"), label: s }));
  };
  const state = await api.state();
  if (!shown()) return;
  const st = { errors: {}, universe: null, stash: {}, costs: null, reportingOn: state.reporting_on === true };
  page = await openDocument({ kind: "strategy", path, reportingState: state, name: opts.name, crumbs: opts.crumbs, back: opts.back, above: top, formHost: advancedForm, rail,
    tablePageHref: opts.tablePageHref,
    only: ["Trading", "Spreads", "Costs of what it buys"],
    sectionBody: (sec) => (sec === "Costs of what it buys" ? costsNote(page, st) : null),
    onChange: () => {},
    check: () => checkPage(page, st, draw),
    afterWrite: () => readUniverse().then(draw) });
  if (!shown()) return;
  const readUniverse = async () => {
    st.universe = await api.strategyUniverse(path).catch(() => null);
    st.costs = st.universe && st.universe.costs;
  };
  page.strategyName = opts.name;
  const draw = () => { if (!shown()) return; drawPage(top, page, st, opts, path, advancedForm, draw, readUniverse); page.drawRail(); };
  // Back from the wizard's New file format… (layout=, the format it
  // saved): the universe file is read through it once saved.
  const q = new URLSearchParams(location.hash.split("?")[1] || "");
  if (q.get("layout")) {
    const l = q.get("layout");
    page.form.setValue("universe.layout", relFrom(dirname(path), l), false);
    q.delete("layout");
    history.replaceState(null, "", location.hash.split("?")[0] + (q.toString() ? "?" + q : ""));
    toast("Save to read it through " + basename(l));
  }
  await readUniverse();
  if (!shown()) return page;
  draw();
  page.form.redraw();
  return page;
}

// relFrom is p relative to the folder dir ("../formats/assets/x.yaml"),
// as the loader resolves it; p itself when they share no folder.
function relFrom(dir, p) {
  const a = dir.replace(/\\/g, "/").split("/").filter(Boolean), b = p.replace(/\\/g, "/").split("/").filter(Boolean);
  let i = 0;
  while (i < a.length && i < b.length - 1 && a[i] === b[i]) i++;
  return i ? [...a.slice(i).map(() => ".."), ...b.slice(i)].join("/") : p;
}

// costsNote is what the strategy's purchases cost when the file leaves a
// cost blank: the portfolio's, worked out for the projection in use.
function costsNote(page, st) {
  const c = st.costs;
  const v = page ? page.form.values() : {};
  const own = ["bought_assets.investment_expense", "bought_assets.defaults.rate", "bought_assets.defaults.scalar_by_projection_year"].filter((k) => v[k] != null);
  const box = h("div", { class: "help", id: "costs-note" },
    c ? h("span", {}, `Blank: what it buys costs what ${c.portfolio}'s holdings cost: investment expense ${rulesText(c.investment_expense)}, default rate ${rulesText(c.default_rate)}` +
      (c.scalars ? `, default multiplier ${c.scalars.join(", ")}` : "") + ". ")
      : h("span", { text: "Blank: what it buys costs what the projection's first portfolio's holdings cost. " }),
    own.length && page ? button("Use the portfolio's", () => { for (const k of own) page.form.setValue(k, null, false); page.form.redraw(); }, "link small", { id: "costs-portfolio" }) : null);
  return box;
}

// rulesText writes rules by holding ([{when, value}]) as "0.10%" or "by
// rating: AAA 0.01%, …, others 0.20%".
function rulesText(rules) {
  if (rules == null) return "none";
  if (!Array.isArray(rules)) return typeof rules === "number" ? pct(rules) : String(rules);
  if (rules.length === 1 && !Object.keys(rules[0].when || {}).length) return pct(rules[0].value);
  const keys = [...new Set(rules.flatMap((r) => Object.keys(r.when || {})))];
  const parts = rules.map((r) => {
    const w = r.when || {};
    const k = Object.values(w).map((x) => (Array.isArray(x) ? x.join("/") : x)).join(" ");
    return (Object.keys(w).length ? k : "others") + " " + (typeof r.value === "number" ? pct(r.value) : JSON.stringify(r.value));
  });
  return "by " + keys.join(" and ") + ": " + parts.join(", ");
}

// switchKind sets the kind, putting aside the keys it may not hold (and
// bringing back those put aside before).
function switchKind(page, st, kind) {
  const form = page.form, v = form.values();
  if (v.kind === kind) return;
  const aside = [...(buys(kind) ? [] : BUY_KEYS), ...(kind === "target_mix" ? [] : MIX_KEYS)];
  for (const k of aside) if (v[k] != null) { st.stash[k] = clone(v[k]); form.setValue(k, null, false); }
  for (const [k, x] of Object.entries(st.stash)) if (!aside.includes(k)) { form.setValue(k, x, false); delete st.stash[k]; }
  form.setValue("kind", kind, false);
  if (buys(kind) && v.shortfall == null) form.setValue("shortfall", "sell_pro_rata", false);
  st.errors = {};
  form.redraw();
}

function drawPage(top, page, st, opts, path, advancedForm, draw, readUniverse) {
  const form = page.form, v = form.values();
  const set = (k, x) => form.setValue(k, x, false);
  const kind = v.kind;
  const err = (id) => (st.errors[id] ? h("div", { class: "errtext", "data-error": id, text: st.errors[id] }) : null);
  const card = (title, ...body) => h("section", { class: "card section", id: "section-" + title.replace(/\W+/g, "-") }, h("header", {}, h("h2", { text: title })), ...body);
  const row = (key, label, control, help) => h("div", { class: "field", id: "field-" + key }, h("div", { class: "label" }, h("span", { class: "fname", text: label })),
    h("div", { class: "control" }, control, err(key), help ? h("div", { class: "help", text: help }) : null));
  const ctx = { choices: (page.schema && page.schema.scenario_choices) || {}, dir: dirname(path) };
  const usedBy = opts.usedBy ? h("p", { class: "small", id: "used-by" }, h("span", { class: "muted", text: "Used by " }), opts.usedBy.length ? opts.usedBy.join(", ") : h("span", { class: "muted", text: "no projection" })) : null;

  // The kind: three big choices.
  const kindLabels = choiceLabels(page.schema, "kind");
  const kinds = card("Kind", h("div", { class: "kindcards", role: "radiogroup", "aria-label": "Kind of strategy", id: "field-kind" }, KINDS.map((k) => ({ ...k, label: kindLabels[k.id] })).map((k) =>
    h("label", { class: "kindcard" + (k.id === kind ? " on" : ""), "data-kind": k.id },
      h("input", { type: "radio", name: "strategy-kind", value: k.id, checked: k.id === kind, onchange: () => { switchKind(page, st, k.id); draw(); } }),
      h("span", { class: "kname", text: k.label }), h("span", { class: "khelp", text: k.help })))),
    !KINDS.some((k) => k.id === kind) && kind ? h("p", { class: "banner warn", text: `This file's kind, ${kind}, is not available in Actuarigo: choose Hold to maturity, Invest new money by weight or Rebalance to a target mix.` }) : null);

  const cashCard = card("Cash",
    row("cash.rate", "Cash rate", field({ key: "cash.rate", name: "Cash rate", kind: "rate_source" }, v["cash.rate"], (x) => set("cash.rate", x), ctx), "What cash earns."),
    buys(kind) ? row("cash.minimum", "Minimum cash", h("div", { class: "row mincash" },
      numInput("Minimum cash amount", v["cash.minimum"], (x) => set("cash.minimum", x)), h("span", { class: "muted", text: "and at least" }),
      shareInput("Minimum cash share", v["cash.minimum_pct"], (x) => set("cash.minimum_pct", x)), h("span", { class: "muted", text: "of assets" })),
    "Cash never invested: the larger of the amount and the share. Blank: none.") : null);

  const parts = [opts.list ? incomeNote(opts.list) : null, usedBy, kinds];
  st.drawMixNote = null;
  if (buys(kind)) {
    parts.push(buysCard(page, st, card, err, draw, kind));
    if (kind === "target_mix") parts.push(bucketsCard(page, st, card, err, draw), rebalanceCard(page, st, card, row));
  }
  parts.push(cashCard);
  if (buys(kind)) {
    parts.push(shortCard(page, st, card, row, ctx, draw));
    parts.push(advancedCard(page, st, card, advancedForm, path, opts, draw, readUniverse));
  }
  const extra = Object.keys(v).filter((k) => v[k] != null && !(PAGE_KEYS[kind] || PAGE_KEYS.invest_new_money).includes(k) && k !== "kind");
  if (extra.length) {
    const sch = page.schema.kinds.strategy;
    const name = (k) => ((sch.fields.find((f) => f.key === k) || {}).name || k);
    parts.push(h("p", { class: "small muted", id: "yaml-only" }, "This file also sets " + extra.map(name).join(", ") +
      ": kept as they are. YAML preview (with Advanced on) shows them."));
  }
  fill(top, parts);
}

function numInput(label, value, onChange, attrs, read) {
  const put = typing(onChange, heldBefore(value, onChange));
  const inp = h("input", { type: "text", inputMode: "decimal", class: "narrow", value: value ?? "", "aria-label": label, ...(attrs || {}),
    oninput: () => put(checkNumber(inp, read)) });
  return inp;
}
// shareInput is a share typed as a decimal (0.2 is 20%), with its percent
// echo (ui.js rateBox).
function shareInput(label, value, onChange, attrs) {
  return rateBox(label, value, onChange, { share: true, class: "narrow", placeholder: (attrs && attrs.placeholder) || "" });
}
// spreadInput is a spread typed as a decimal (0.015 is 1.5%).
function spreadInput(label, value, onChange, attrs) {
  return rateBox(label, value, onChange, { class: "narrow", placeholder: (attrs && attrs.placeholder) || "" });
}

// patchItem changes item i of the list key, as the form holds it now: an
// edit to a row reads the row after the edits made since the page was
// drawn, so two edits to one row, saved once, are both kept.
// patch is the keys to set (null drops one), or a function of the item
// giving them.
function patchItem(form, key, i, patch) {
  const next = clone(form.values()[key] || []);
  if (!next[i]) return;
  const p = typeof patch === "function" ? patch(next[i]) : patch;
  Object.assign(next[i], p);
  for (const [k, x] of Object.entries(p)) if (x === null || x === undefined || x === "") delete next[i][k];
  form.setValue(key, next, false);
}

// The rows What it buys lists: the file's templates, or the universe file's
// rows (read-only) when it reads one.
const fromFile = (v, st) => !!v["universe.file"] && !!(st.universe && st.universe.file);

function buysCard(page, st, card, err, draw, kind) {
  // quiet is a refusal said at its input in a muted line, not red: a bond's
  // term the program cannot buy (checkPage, ACT-56).
  const quiet = (id) => (st.errors[id] ? h("div", { class: "help", "data-error": id, text: st.errors[id] }) : null);
  const form = page.form, v = form.values();
  const set = (k, x) => form.setValue(k, x, false);
  const file = fromFile(v, st);
  const uRows = file ? st.universe.rows || [] : [];
  const templates = v.templates || [];
  const names = file ? uRows.map((r) => r.name) : templates.map((t) => t.name);
  const mix = steps(v, "weights", "weights_by_projection_year", "weights");
  const colWeight = (name) => { const r = uRows.find((x) => x.name === name); return r && r.weight != null && !(name in mix.first) ? r.weight : null; };
  // writeMix writes the year-1 shares and the later changes in the file's
  // form: weights alone, or weights_by_projection_year from year 1.
  const writeMix = () => {
    const first = Object.keys(mix.first).length ? mix.first : null;
    if (mix.later.length) {
      if (v.weights != null) set("weights", null);
      set("weights_by_projection_year", [{ from_year: 1, weights: first || {} }, ...mix.later]);
    } else {
      if (v.weights_by_projection_year != null) set("weights_by_projection_year", null);
      set("weights", first);
    }
  };
  const total = () => sumOf(mix.first) + names.reduce((t, n) => t + (colWeight(n) || 0), 0);
  const totalBox = h("div", { class: "small total", id: "weights-total" });
  const drawTotal = () => {
    const t = total();
    const msg = near1(t) ? `Shares add up to 100%` : `Shares add up to ${pct(t)}: ${pct(Math.abs(1 - t))} ${t < 1 ? "short" : "over"}`;
    fill(totalBox, h("span", { class: near1(t) ? "ok" : "errtext", text: msg }), err("weights-total"));
  };
  const share = (name) => {
    const cw = colWeight(name);
    if (cw != null) return h("td", { class: "num", title: "From the file's share column" }, pct(cw));
    return h("td", {}, shareInput("Share of " + name, mix.first[name], (x) => {
      if (x === null) delete mix.first[name]; else mix.first[name] = x;
      writeMix(); drawTotal();
      if (st.drawMixNote) st.drawMixNote();
    }));
  };
  const setT = (i, patch) => patchItem(form, "templates", i, patch);
  // The bonds as the form holds them now: an event reads these, never the
  // list the card was drawn from (an edit since would be missed).
  const liveT = () => form.values().templates || [];
  // rename moves a bond's name everywhere it is used: the shares, the later
  // shares and the buckets that buy it.
  const rename = (i, to) => {
    const from = liveT()[i].name;
    if (!to || to === from) return;
    const ren = (m) => { if (m && from in m) { m[to] = m[from]; delete m[from]; } };
    ren(mix.first);
    mix.later.forEach((r) => ren(r.weights));
    setT(i, { name: to });
    writeMix();
    if (Array.isArray(v.buckets)) set("buckets", v.buckets.map((b) => ({ ...b, templates: (b.templates || []).map((t) => (t === from ? to : t)) })));
    draw();
  };
  const removeRow = (i) => {
    const name = liveT()[i].name;
    delete mix.first[name];
    mix.later.forEach((r) => delete r.weights[name]);
    set("templates", liveT().filter((_, j) => j !== i));
    writeMix();
    if (Array.isArray(v.buckets)) set("buckets", v.buckets.map((b) => ({ ...b, templates: (b.templates || []).filter((t) => t !== name) })));
    draw();
  };
  const addRow = () => {
    const now = liveT();
    let n = now.length + 1;
    while (names.includes("bond_" + n) || now.some((t) => t.name === "bond_" + n)) n++;
    set("templates", [...clone(now), { name: "bond_" + n, term_years: 10, frequency: 2, rating: "A" }]);
    draw();
  };
  const sch = page.schema.kinds.strategy;
  const item = (sch.fields.find((f) => f.key === "templates") || {}).item || [];
  // The sectors in the schema's words (docmeta.go sectorChoices).
  const sf = item.find((f) => f.key === "asset_class") || {};
  const sectors = sf.choices && sf.choices.length ? sf.choices.map((c) => ({ id: c.id, label: c.label })) : sf.options || [];
  const sbaField = item.find((f) => f.key === "sba_category") || {};
  const sbaCategories = sbaField.choices || sbaField.options || [];
  const sbaWord = (v) => (sbaCategories.find((o) => (o.id ?? o) === v) || {}).label || v;
  const tenors = (page.schema.scenario_choices && page.schema.scenario_choices.tenors) || [];
  const sel = (label, options, value, onChange, blank) => {
    const s = h("select", { "aria-label": label, onchange: () => onChange(s.value) },
      blank !== undefined ? h("option", { value: "", text: blank, selected: !value }) : null,
      options.map((o) => h("option", { value: o.id ?? o, text: o.label ?? String(o).replace(/_/g, " "), selected: String(o.id ?? o) === String(value ?? "") })));
    return s;
  };
  const tRow = (t, i) => {
    // An item's nested keys come flat: floating.index.
    const floating = !!t["floating.index"];
    const name = h("input", { type: "text", value: t.name || "", "aria-label": "Name of bond " + (i + 1), class: "name", onchange: () => rename(i, typedName(name, t.name || "", ["cash", ...names, ...liveT().filter((_, j) => j !== i).map((x) => x.name || "")].filter((x) => x !== t.name))) });
    const coupon = h("div", { class: "row tight" }, sel("Coupon of " + t.name, [{ id: "fixed", label: "fixed" }, { id: "floating", label: "floating" }], floating ? "floating" : "fixed",
      (x) => { setT(i, { "floating.index": x === "floating" ? tenors[0] || "3m" : null }); draw(); }),
    floating ? h("span", { class: "muted small", text: "on" }) : null,
    floating ? sel("Tenor of " + t.name, (tenors.includes(t["floating.index"]) ? tenors : [...tenors, t["floating.index"]]).map((x) => ({ id: x, label: tenorWords(x) })), t["floating.index"], (x) => setT(i, { "floating.index": x })) : null);
    return h("tr", { "data-row": t.name },
      h("td", {}, name, err("row-" + i)),
      h("td", {}, numInput("Term of " + t.name, t.term_years, (x) => setT(i, { term_years: x })), quiet("term-" + i)),
      h("td", {}, h("input", { type: "text", class: "narrow", value: t.rating || "", "aria-label": "Rating of " + t.name, oninput: (e) => setT(i, { rating: e.target.value.trim() || null }) })),
      h("td", {}, sel("Coupons a year of " + t.name, ["1", "2", "4", "12"], t.frequency, (x) => setT(i, { frequency: Number(x) }))),
      h("td", {}, coupon),
      h("td", {}, spreadInput("Spread of " + t.name, t.spread, (x) => setT(i, { spread: x }), { placeholder: "table" })),
      h("td", {}, sel("Sector of " + t.name, sectors, t.asset_class, (x) => setT(i, { asset_class: x || null }), "—")),
      st.reportingOn ? h("td", {}, sel("SBA category of " + t.name, sbaCategories, t.sba_category, (x) => setT(i, { sba_category: x || null }), "Not categorized")) : null,
      share(t.name),
      h("td", {}, button("✕", () => removeRow(i), "link small", { "aria-label": "Remove " + t.name, title: "Remove this bond" })));
  };
  const uRow = (r) => h("tr", { "data-row": r.name }, h("td", { text: r.name }), h("td", { text: r.term_years }), h("td", { text: r.rating || "" }), h("td", { text: r.frequency || "" }),
    h("td", { text: r.coupon_type || "fixed" }), h("td", { text: r.spread == null ? "table" : pct(r.spread) }), h("td", { text: r.asset_class || "" }), st.reportingOn ? h("td", { text: r.sba_category ? sbaWord(r.sba_category) : "Not categorized" }) : null, share(r.name), h("td"));
  const cashRow = h("tr", { "data-row": "cash", class: "cashrow" }, h("td", { text: "Cash" }), h("td", { colSpan: st.reportingOn ? 7 : 6, class: "muted small", text: "kept in cash" }), share("cash"), h("td"));
  const head = ["Name", "Term (years)", "Rating", "Coupons a year", "Coupon", "Spread", "Sector", ...(st.reportingOn ? ["SBA category"] : []), kind === "target_mix" ? "New money" : "Share", ""];
  const table = h("div", { class: "tablewrap" }, h("table", { class: "data edit buys", id: "buys-table" },
    h("thead", {}, h("tr", {}, head.map((c) => h("th", { text: c })))),
    h("tbody", {}, file ? uRows.map(uRow) : templates.map(tRow), cashRow)));
  drawTotal();
  const moveHere = async () => {
    const ok = await modal({ title: "Set the shares here?", body: h("p", { text: "The shares move from the file's share column to this strategy file, by row name. Its format then stops reading the column; the file itself is not changed." }),
      actions: [{ label: "Cancel" }, { label: "Move them here", primary: true, value: true }] });
    if (!ok) return;
    if (shell.unsaved && !(await page.save())) return;
    const r = await api.changeStrategies({ action: "move_weights", name: page.strategyName });
    if (!r.ok) { shell.banner("bad", "Not moved:", r.errors); return; }
    shell.changed();
    toast("The shares are in the strategy file");
    reroute();
  };
  const fromCol = file && uRows.some((r) => r.weight != null);
  return card("What it buys",
    file ? h("p", { class: "small", id: "buys-from-file" }, "From ", h("code", { text: basename(st.universe.file) }), " · Edit in Advanced") : null,
    file && st.universe.error ? h("div", { class: "banner bad", text: st.universe.error }) : null,
    h("div", { id: "field-templates" }, h("div", { id: "field-weights" }, table)),
    h("div", { class: "row" }, file ? null : button("+ Add a bond", addRow, "small", { id: "add-bond" }), totalBox),
    fromCol ? h("div", { class: "row small" }, h("span", { class: "muted", text: "Shares from the file's share column are shown as it gives them. " }), button("Move them here…", moveHere, "link small", { id: "move-weights" })) : null,
    h("p", { class: "help", text: kind === "target_mix" ? "Between rebalances, each month's spare cash is invested by these shares, cash included; together they make 100%." : "Each month's spare cash is invested by these shares, cash included; together they make 100%." }),
    laterBox(page, st, err, draw, "weights", names, mix, writeMix, "mix"));
}

// laterBox is a mapping's later changes: a row per From year with a value
// per name and cash (key "weights"), or per bucket (key "targets"). Drawn
// only when the file has some (the page offers no new schedule); removing
// every row drops the key and the box with it.
function laterBox(page, st, err, draw, key, names, steps_, write, word) {
  if (!steps_.later.length) return null;
  const cols = key === "weights" ? [...names, "cash"] : names;
  const add = () => {
    const last = steps_.later[steps_.later.length - 1];
    steps_.later.push({ from_year: integerPageValue((integerDigits(last.from_year) || 1n) + 1n), [key]: clone(last[key]) || {} });
    write(); draw();
  };
  const id = key === "weights" ? "later-mix" : "later-targets";
  const body = h("div", { class: "tablewrap" }, h("table", { class: "data edit later" },
    h("thead", {}, h("tr", {}, h("th", { text: "From year" }), cols.map((c) => h("th", { text: c === "cash" ? "Cash" : c })), h("th", { text: "Total" }), h("th"))),
    h("tbody", {}, steps_.later.map((r, i) => {
      const tot = h("td", { class: "num", text: pct(sumOf(r[key])) });
      return h("tr", { "data-from": r.from_year },
        h("td", {}, h("input", { type: "text", inputMode: "numeric", class: "narrow", value: r.from_year ?? "", "aria-label": "From year of change " + (i + 1),
          oninput: (e) => { r.from_year = integerPageValue(integerDigits(e.target.value)); write(); } }), err(id + "-" + i)),
        cols.map((c) => h("td", {}, shareInput(`${c} from change ${i + 1}`, r[key][c], (x) => {
          if (x === null) delete r[key][c]; else r[key][c] = x;
          write(); tot.textContent = pct(sumOf(r[key]));
        }))), tot,
        h("td", {}, button("✕", () => { steps_.later.splice(i, 1); write(); draw(); }, "link small", { "aria-label": "Remove change " + (i + 1) })));
    }))));
  const from = steps_.later[0].from_year ?? "?";
  const title = word === "mix" ? "Change the mix later" : "Change the targets later";
  return h("div", { class: "later", id: "field-" + key + "_by_projection_year" },
    h("h3", { class: "subhead", text: title }),
    h("p", { class: "help", id: id + "-note", text: `This file changes the ${word === "mix" ? "shares" : "targets"} from year ${from}. Remove every row to drop the schedule.` }),
    body, button("+ " + title, add, "link small", { id: id + "-add" }));
}

function bucketsCard(page, st, card, err, draw) {
  const form = page.form, v = form.values();
  const set = (k, x) => form.setValue(k, x, false);
  const buckets = v.buckets || [];
  const file = fromFile(v, st);
  const rowNames = file ? (st.universe.rows || []).map((r) => r.name) : (v.templates || []).map((t) => t.name);
  const tg = steps(v, "targets", "targets_by_projection_year", "targets");
  const writeTargets = () => {
    const first = Object.keys(tg.first).length ? tg.first : null;
    if (tg.later.length) {
      if (v.targets != null) set("targets", null);
      set("targets_by_projection_year", [{ from_year: 1, targets: first || {} }, ...tg.later]);
    } else {
      if (v.targets_by_projection_year != null) set("targets_by_projection_year", null);
      set("targets", first);
    }
  };
  const setB = (i, patch) => patchItem(form, "buckets", i, patch);
  // The buckets and bonds as the form holds them now, for events (as
  // liveT in buysCard).
  const liveB = () => form.values().buckets || [];
  const liveT = () => (form.values().templates || []).filter((t) => t.name);
  const rename = (i, to) => {
    const from = liveB()[i].name;
    if (!to || to === from) return;
    const ren = (m) => { if (m && from in m) { m[to] = m[from]; delete m[from]; } };
    ren(tg.first);
    tg.later.forEach((r) => ren(r.targets));
    setB(i, { name: to });
    writeTargets();
    draw();
  };
  const totalBox = h("div", { class: "small total", id: "targets-total" });
  const drawTotal = () => {
    const t = sumOf(tg.first);
    fill(totalBox, h("span", { class: near1(t) ? "ok" : "errtext", text: near1(t) ? "Targets add up to 100%" : `Targets add up to ${pct(t)}: ${pct(Math.abs(1 - t))} ${t < 1 ? "short" : "over"}` }), err("targets-total"));
  };
  drawTotal();
  const uBuckets = file ? (st.universe.rows || []).filter((r) => r.bucket) : [];
  const bRow = (b, i) => {
    const band = b.term_band || [];
    const name = h("input", { type: "text", class: "name", value: b.name || "", "aria-label": "Name of bucket " + (i + 1), onchange: () => rename(i, typedName(name, b.name || "", liveB().filter((_, j) => j !== i).map((x) => x.name || ""))) });
    const fromUni = uBuckets.filter((r) => r.bucket === b.name).map((r) => r.name);
    const buysCell = h("div", { class: "buyslist" }, rowNames.map((n) => {
      const on = (b.templates || []).includes(n) || fromUni.includes(n);
      return h("label", { class: "row tight small" }, h("input", { type: "checkbox", checked: on, disabled: fromUni.includes(n), "aria-label": `${b.name} buys ${n}`,
        onchange: (e) => { setB(i, (cur) => { const ts = (cur.templates || []).filter((t) => t !== n); if (e.target.checked) ts.push(n); return { templates: ts }; }); drawNote(); } }), n);
    }));
    const setBand = (k, x) => setB(i, (cur) => { const was = cur.term_band || [], nb = [was[0] ?? 0, was[1] ?? 100]; nb[k] = x ?? (k === 0 ? 0 : 100); return { term_band: nb }; });
    return h("tr", { "data-bucket": b.name },
      h("td", {}, name),
      h("td", {}, h("input", { type: "text", class: "narrow", value: (b.ratings || []).join(", "), placeholder: "any", "aria-label": "Ratings of " + b.name,
        oninput: (e) => { const rs = e.target.value.split(/[\s,]+/).filter(Boolean); setB(i, { ratings: rs.length ? rs : null }); } })),
      h("td", {}, numInput("Term from of " + b.name, band[0], (x) => setBand(0, x))),
      h("td", {}, numInput("Term to of " + b.name, band[1], (x) => setBand(1, x))),
      h("td", {}, shareInput("Target of " + b.name, tg.first[b.name], (x) => { if (x === null) delete tg.first[b.name]; else tg.first[b.name] = x; writeTargets(); drawTotal(); drawNote(); })),
      h("td", {}, buysCell),
      h("td", {}, button("✕", () => {
        delete tg.first[b.name];
        tg.later.forEach((r) => delete r.targets[b.name]);
        set("buckets", liveB().filter((_, j) => j !== i));
        writeTargets(); draw();
      }, "link small", { "aria-label": "Remove bucket " + b.name })));
  };
  const add = () => {
    const now = liveB();
    let n = now.length + 1;
    while (now.some((b) => b.name === "bucket_" + n)) n++;
    set("buckets", [...clone(now), { name: "bucket_" + n, term_band: [0, 100], templates: [] }]);
    draw();
  };
  // perBond makes the Target mix one bucket per bond of the table: its
  // rating, a term band from 0 to its term (shortest first, so each bond
  // lands in its own bucket when bought), a target of its new-money share
  // (scaled up to make 100% when What it buys keeps a share in cash).
  const templates = (v.templates || []).filter((t) => t.name);
  const perBond = async () => {
    const was = liveB().length;
    if (was && !(await modal({ title: "Replace the buckets?", body: h("p", { text: `The ${was === 1 ? "bucket" : was + " buckets"} of the Target mix give way to one per bond of What it buys.` }),
      actions: [{ label: "Cancel" }, { label: "Replace", primary: true, value: true }] }))) return;
    const shares = steps(form.values(), "weights", "weights_by_projection_year", "weights").first;
    const bonds = 1 - (Number(shares.cash) || 0);
    const order = liveT().map((t, i) => ({ t, i })).sort((a, b) => (Number(a.t.term_years) || 0) - (Number(b.t.term_years) || 0) || a.i - b.i).map((x) => x.t);
    set("buckets", order.map((t) => ({ name: t.name, ...(t.rating ? { ratings: [t.rating] } : {}), term_band: [0, Number(t.term_years) || 100], templates: [t.name] })));
    tg.first = Object.fromEntries(order.map((t) => [t.name, bonds > 0 ? +((Number(shares[t.name]) || 0) / bonds).toPrecision(15) : 0]));
    writeTargets();
    draw();
  };
  // The note when new money and the targets pull apart: every bond is
  // bought by exactly one bucket and a bucket's target is more than 5
  // points from the new-money shares of the bonds it buys.
  const noteBox = h("p", { class: "help hidden", id: "mix-note", text: "New money and the target mix disagree: in other months the portfolio drifts toward What it buys, and each rebalancing brings it back." });
  const drawNote = () => {
    const cur = form.values(), bs = cur.buckets || [];
    const shares = steps(cur, "weights", "weights_by_projection_year", "weights").first;
    const buyers = (n) => bs.filter((b) => (b.templates || []).includes(n)).length;
    const bonds = liveT();
    const one = !file && bonds.length > 0 && bonds.every((t) => buyers(t.name) === 1);
    const apart = one && bs.some((b) => (b.templates || []).length && Math.abs((Number(tg.first[b.name]) || 0) - (b.templates || []).reduce((t, n) => t + (Number(shares[n]) || 0), 0)) > 0.05 + 1e-9);
    noteBox.classList.toggle("hidden", !apart);
  };
  st.drawMixNote = drawNote;
  drawNote();
  return card("Target mix",
    h("p", { class: "help", text: "Each row is a bucket: the portfolio's bonds of these ratings with this many years left, and the share of the portfolio's value they should hold. At each rebalancing, a bucket above its target sells some of its bonds; one below buys the bonds ticked under Buys, in equal amounts. In other months, new money follows What it buys." }),
    h("div", { class: "tablewrap", id: "field-buckets" }, h("table", { class: "data edit buckets", id: "buckets-table" },
      h("thead", {}, h("tr", {}, ["Name", "Ratings", "Term from", "Term to", "Target", "Buys", ""].map((c) => h("th", { text: c })))),
      h("tbody", {}, buckets.map(bRow)))),
    h("div", { class: "row", id: "field-targets" }, button("+ Add a bucket", add, "small", { id: "add-bucket" }),
      !file && templates.length && !tg.later.length ? button("One bucket per bond, targets as in What it buys", perBond, "link small", { id: "per-bond" }) : null, totalBox),
    noteBox,
    laterBox(page, st, err, draw, "targets", buckets.map((b) => b.name), tg, writeTargets, "targets"));
}

function rebalanceCard(page, st, card, row) {
  const form = page.form, v = form.values();
  const set = (k, x) => form.setValue(k, x, false);
  const measure = h("select", { "aria-label": "Measured at", onchange: () => set("measure", measure.value) },
    [["market", "market value"], ["book", "book value"]].map(([id, label]) => h("option", { value: id, text: label, selected: (v.measure || "market") === id })));
  return card("Rebalancing", h("div", { class: "row rebalance", id: "field-tolerance" },
    h("span", { text: "Every" }), h("span", { id: "field-rebalance_months" }, numInput("Rebalance every (months)", v.rebalance_months, (x) => set("rebalance_months", x), { placeholder: "12" }, wholeNumber)),
    h("span", { text: "months, when a bucket is more than" }), shareInput("Tolerance", v.tolerance, (x) => set("tolerance", x)),
    h("span", { text: "off target, measured at" }), h("span", { id: "field-measure" }, measure)),
  st.errors.tolerance ? h("div", { class: "errtext", text: st.errors.tolerance }) : null,
  h("p", { class: "help", text: "How often the buckets are checked, how far one may drift before it is traded back (0.05 is 5 points of the portfolio's value), and whether shares are of market or book value. Only Rebalance to a target mix rebalances." }));
}

function shortCard(page, st, card, row, ctx, draw) {
  const form = page.form, v = form.values();
  const set = (k, x) => form.setValue(k, x, false);
  const cur = v.shortfall || "sell_pro_rata";
  const choices = h("div", { class: "stack", role: "radiogroup", "aria-label": "When cash runs short" }, shortfallOf(page.schema).map((x) => h("label", { class: "row radio" },
    h("input", { type: "radio", name: "shortfall", value: x.id, checked: x.id === cur, onchange: () => {
      set("shortfall", x.id);
      if (x.id !== "borrow") { set("cash.borrowing_limit_pct", null); set("beyond_limit", null); }
      draw();
    } }), h("span", { text: x.label }))));
  const borrow = cur === "borrow";
  return card("When cash runs short", h("div", { id: "field-shortfall" }, choices),
    h("p", { class: "help", text: "What the strategy does when cash falls below its minimum: sell bonds (some of each, by term, or by gain or loss) or borrow." }),
    borrow ? h("div", { class: "fields", id: "borrow" },
      row("cash.borrowing_rate", "Borrowing rate", field({ key: "cash.borrowing_rate", name: "Borrowing rate", kind: "rate_source" }, v["cash.borrowing_rate"], (x) => set("cash.borrowing_rate", x), ctx), "What borrowed cash costs."),
      row("cash.borrowing_limit_pct", "Borrowing limit", h("div", { class: "row" }, shareInput("Borrowing limit", v["cash.borrowing_limit_pct"], (x) => {
        set("cash.borrowing_limit_pct", x);
        if (x === null && v.beyond_limit != null) set("beyond_limit", null);
      }), h("span", { class: "muted", text: "of assets" })), "The most it borrows. Blank: no limit."),
      row("beyond_limit", "Beyond the limit", (() => {
        const s = h("select", { "aria-label": "Beyond the limit", onchange: () => set("beyond_limit", s.value || null) },
          h("option", { value: "", text: "—", selected: !v.beyond_limit }), shortfallOf(page.schema, "beyond_limit").map((x) => h("option", { value: x.id, text: x.label, selected: v.beyond_limit === x.id })));
        return s;
      })(), "With a limit: how it raises the cash it needs beyond it.")) : null);
}

function advancedCard(page, st, card, advancedForm, path, opts, draw, readUniverse) {
  const form = page.form, v = form.values();
  const u = st.universe;
  // help is a key's help as the schema gives it, the one string.
  const help = (k) => (page.schema.kinds.strategy.fields.find((f) => f.key === k) || {}).help || "";
  const choose = async () => {
    const f = await pickFile({ start: u && u.file, title: "File of what it buys (CSV)" });
    if (!f) return;
    if (!v["universe.layout"]) form.setValue("universe.layout", "builtin:purchase_universe", false);
    form.setValue("universe.file", relTo(dirname(path), f), false);
    // The table's bonds and their shares are put aside while the file is read.
    for (const k of ["templates", "weights", "weights_by_projection_year"]) if (v[k] != null) { st.stash[k] = clone(v[k]); form.setValue(k, null, false); }
    toast("Save to read it");
    draw();
  };
  const remove = () => {
    form.setValue("universe.layout", null, false);
    form.setValue("universe.file", null, false);
    for (const k of ["templates", "weights", "weights_by_projection_year"]) if (st.stash[k] !== undefined) { form.setValue(k, st.stash[k], false); delete st.stash[k]; }
    toast("Save to stop reading it");
    draw();
  };
  const has = !!v["universe.file"];
  const fileLine = h("div", { class: "row" },
    has ? h("code", { class: "grow", title: (u && u.file) || v["universe.file"], text: basename((u && u.file) || v["universe.file"]) }) : h("span", { class: "muted grow", text: "None: it buys the bonds in the table." }),
    button(has ? "Replace…" : "Choose…", choose, "small", { id: "universe-choose" }),
    has ? button("Remove", remove, "small", { id: "universe-remove" }) : null);
  const fmt = u && u.file ? h("div", { class: "small" }, "Format: ", u.builtin ? h("span", { text: "built in (Actuarigo's own column names) · " }) : null,
    u.builtin || !u.layout ? h("a", { href: "#/assets/formats/new?record=purchase_universe&sample=" + encodeURIComponent(u.file) + "&back=" + encodeURIComponent(location.hash), text: "New file format…" })
      : h("a", { href: "#/assets/formats/edit?layout=" + encodeURIComponent(u.layout), text: basename(u.layout) })) : null;
  const fileCard = h("section", { class: "card section", id: "section-Read-from-a-file" }, h("header", {}, h("h2", { text: "Read from a file" })),
    h("div", { class: "field wide", id: "field-universe.file" }, h("div", { class: "label" }, h("span", { class: "fname", text: "File of what it buys" })),
      h("div", { class: "control" }, fileLine, fmt, h("div", { class: "help", text: help("universe.file") }))),
    h("div", { id: "field-universe.layout" }));
  const open = !!st.advancedOpen;
  const body = h("div", { class: open ? "" : "hidden", id: "advanced-body" }, fileCard, advancedForm);
  const toggle = button((open ? "▾ " : "▸ ") + "Advanced", () => { st.advancedOpen = !st.advancedOpen; body.classList.toggle("hidden", !st.advancedOpen); toggle.textContent = (st.advancedOpen ? "▾ " : "▸ ") + "Advanced"; toggle.setAttribute("aria-expanded", String(!!st.advancedOpen)); },
    "link", { id: "advanced-toggle", "aria-expanded": String(open) });
  return h("section", { class: "advanced-strategy", id: "section-Advanced" }, h("div", { class: "row" }, toggle,
    h("span", { class: "muted small", text: "Read from a file, first trade, smallest trade, trading costs, spread tables, costs of what it buys" })), body);
}

// checkPage checks the page before a save: shares and targets make 100%,
// later rows are from year 2 on in increasing order and every bond has
// a rating or a spread. Each message sits beside its input.
function checkPage(page, st, draw) {
  const v = page.form.values();
  const e = {};
  // A file chosen but not read yet (Save reads it): the server checks it.
  const unread = !!v["universe.file"] && !fromFile(v, st);
  if (buys(v.kind) && !unread) {
    const file = fromFile(v, st);
    const uRows = file ? st.universe.rows || [] : [];
    const mix = steps(v, "weights", "weights_by_projection_year", "weights");
    const col = uRows.reduce((t, r) => t + (r.weight != null && !(r.name in mix.first) ? r.weight : 0), 0);
    if (!near1(sumOf(mix.first) + col)) e["weights-total"] = "The shares, with cash, must add up to 100%.";
    laterChecks(mix.later, "weights", "later-mix", e);
    if (!file) (v.templates || []).forEach((t, i) => {
      if (!t.name) e["row-" + i] = "Give the bond a name.";
      else if (!t.rating && t.spread == null) e["row-" + i] = "Give it a rating or a spread.";
      if (!wholeTerm(t)) e["term-" + i] = "Term must be a whole number of coupon periods";
    });
    if (v.kind === "target_mix") {
      const tg = steps(v, "targets", "targets_by_projection_year", "targets");
      if (!near1(sumOf(tg.first))) e["targets-total"] = "The targets must add up to 100%.";
      laterChecks(tg.later, "targets", "later-targets", e);
      if (v.tolerance == null) e.tolerance = "Give how far off target a bucket may be.";
    }
  }
  st.errors = e;
  draw();
  if (!Object.keys(e).length) return true;
  const first = document.querySelector("[data-error]");
  if (first) first.scrollIntoView({ behavior: "smooth", block: "center" });
  return false;
}

// wholeTerm reports whether a bond's term is a whole number of months and
// of its coupon periods, as the program reads a template (assets
// templates.go); a term or frequency not given or not a number is not this
// check's.
function wholeTerm(t) {
  const years = t.term_years, freq = Number(t.frequency);
  if (typeof years !== "number" || !(years > 0)) return true;
  const months = years * 12, whole = Math.round(months);
  if (Math.abs(months - whole) > 1e-9 || whole < 1) return false;
  return ![1, 2, 4, 12].includes(freq) || whole % (12 / freq) === 0;
}

function laterChecks(later, key, id, e) {
  let prev = 1n;
  later.forEach((r, i) => {
    const year = integerDigits(r.from_year);
    if (year === null || year < 2n) e[id + "-" + i] = "From year 2 or later: the table is year 1.";
    else if (year <= prev) e[id + "-" + i] = `After year ${prev}: the rows go in order.`;
    else if (!near1(sumOf(r[key]))) e[id + "-" + i] = `This row adds up to ${pct(sumOf(r[key]))}, not 100%.`;
    if (year !== null && year > prev) prev = year;
  });
}

pages.register("strategy", async ({ args, shown }) => {
  const name = args[0];
  const main = shell.main();
  fill(main, h("p", { class: "muted", text: "Opening…" }));
  const list = await api.portfolios();
  if (!shown()) return;
  const st = list.strategies.find((x) => x.name === name);
  shell.setCrumbs([{ label: name }]);
  if (!st) { fill(main, h("p", { class: "muted" }, `The model has no strategy ${name}. `, h("a", { href: "#/assets/strategies", text: "Reinvestment strategies" }))); return; }
  // A field's table page (a spread table's: the standard table page,
  // VP1b): #/strategy/<name>/table:<key>.
  const href = (sub) => "#/strategy/" + encodeURIComponent(name) + (sub ? "/" + sub : "");
  if (args[1] && TABLE_SUB.test(args[1])) {
    return openTablePage({ kind: "strategy", path: st.file, key: args[1].slice(6), href, name,
      crumbs: [{ label: name, href: href() }], back: { href: href(), label: "‹ Back to " + name } });
  }
  return openStrategy(st.file, { name, crumbs: [{ label: name }], usedBy: st.used_by, list, tablePageHref: (key) => href("table:" + key) });
});
