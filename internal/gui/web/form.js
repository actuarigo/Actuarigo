// form.js: the form for any document kind, from its schema alone. A
// liability document is drawn by its product's layout (o.layout,
// layout.js: internal/gui/layout.go), one section at a time (o.section,
// and o.sub, a sub-page of it): a switchable section's master switch
// first (off, nothing else), the page's own body for the section
// (o.sectionBody(id): Policies, Reinsurance), then its blocks, each a kit
// group (.group) under its heading (.gh), a sub-page block a row leading
// to its page (o.subHref); on Modeling, the header fields first. Each
// block's items in order: a field, a feature's chunk (a page switch first,
// its items while on; one under its section's master switch drawn only
// while on, with no switch), an in-force line, a read-back, a sub-page's
// row or a crumb. While searching (o.match),
// every section's matches, each under its section's title. An item with a
// condition (shown_when: a value, or a switch) is drawn only while it
// holds. Every input the
// product takes under its present features is on the page: nothing is
// folded away. No input is required: a blank is a value, never tagged on
// the fields (UI02_2a). Other kinds sit in their schema's
// fixed sections, in page order (o.sections).
// A field that depends on another shows only while that one has one of the
// values. The parts of a decrement in a block go to the decrement editor
// (with its base), a list to the list editor and a varying value to the
// varies-by editor, each registered by its module. Off means gone and
// zero: turning a feature off sets its keys to the registry's none-values
// (or removes them), keeping what they held for the session, so turning it
// back on restores them; turning off one that holds values asks first. A
// feature switched on with its fields still blank stays on (o.on: the
// file's empty block; featuresOn() for the save).
//
// product is a product type, or a list of them (a sensitivity's all-lines
// file: a field shows when any of them takes it). allLines draws the
// all-lines file: a field it does not set reads "each line's own" with Set;
// a set one is marked, with Clear; overrides are the fields it sets.
//
// operators (with overrides): the number fields the file scales or adds to
// instead of replacing, {key: {op: "times" | "plus", operand}}. A number
// field the file sets has a three-way control, Set | × | +; × and + edit
// the operand and say what it makes of the base ("base 0.65 × 1.2 =
// 0.78"; each line's own, in an all-lines file). Set on an all-lines field
// starts a decrement's scale as × and its addition as +. sources (with
// baseValues) name the file of the chain each inherited field comes from,
// by key: an inherited field's tooltip ("from base.yaml"), and the head of
// an operator's line ("from base.yaml; base 0.65 × 1.2 = 0.78").
//
// fieldExtra(f), when set, is an element the page draws under a field's
// help (null for none): a note the page keeps up to date itself.
//
// Sensitivity mode (SN2a): on a sensitivity's page (ctx.sensitivity, with
// overrides) every field is the standard source field in sensitivity
// mode (kit.js sourceField's o.sensitivity: Base, Scale ×,
// Add +, P2–P6) and their features' switches Base · On · Off (kit.js
// sensSwitch, P7), with no Set, Clear, Revert or Set | × | + of overrides
// mode. What the base has comes from the doc: baseValues and sources (one
// product), own and ownOn (every product), baseOn, results (each
// operator's words). blanked() are the keys set to none on purpose
// (Default), for the save's blanked.

import { h, button, switchInput, modal, fill, clone, isVarying, segmented, checkNumber, num, typing, showKept, visitNow, undoing } from "./ui.js";
import { walk, groupId } from "./layout.js";
import { operandOf, masterSwitch as kitMasterSwitch, row as kitRow, tablePages, TABLE_SUB, sensSwitch as kitSensSwitch, blankShort, sourceField, sourceMenu, revertAsked } from "./kit.js";
import { editor, fieldEditor, flat, one } from "./editors.js";
export { editor, registerEditor, flat, one, yearLists, tableAtRest, formOf } from "./editors.js";
import { alsoSet } from "./alsoset.js";
import { pickPending, pickLanding, heldDraw, losePick, tookAway, lostAway, NOT_TAKEN } from "./picker.js";
import { mappedRow, mappedColumn } from "./inforcemap.js";
// The server's api is server here: the form's own api (returned) shadows
// the name.
import { api as server } from "./api.js";

// SENS_KINDS are the kinds the standard field draws in sensitivity mode
// (a number, a list by year, a choice, a table file); any other field (a
// block a widget draws, a list of items) is its widget, on Base until
// changed (sensBase).
// PART_WIDGETS are the widgets drawing a field whole whose parts each
// have their Base on one product (form.js partSens: crediting.js,
// mortality.js, premiums.js, loans.js, features.js; lapse.js draws the
// standard field).
const PART_WIDGETS = new Set(["by_line_rates", "map_rates", "rate_source", "crediting", "improvement", "premium_type", "scheduled_premium", "paying_period", "lapse_rates", "lapse_skew", "policy_loans", "corridor_rows"]);
const SENS_KINDS = new Set(["v_number", "v_vector", "v_vector_ending", "v_choice", "number", "integer", "choice", "bool", "text", "vector", "v_path", "path"]);

// ruleSets reports whether a value (a varies-by rule list, or a plain
// value) has a rule whose value sets inner to want (layout_required.go's
// ruleSets).
export function ruleSets(v, inner, want) {
  const vals = Array.isArray(v) ? v.map((r) => (r && typeof r === "object" && "when" in r ? r.value : r)) : [v];
  return vals.some((x) => x && typeof x === "object" && !Array.isArray(x) && String(x[inner]) === want);
}

// keptRules is a varied input's value as a list item keeps it: null (the
// key left out) for no rules or one rule for every policy with no value;
// otherwise the rules as given: one value, a table, an in-force column or
// rules by policy (a rule with no value among them is that rule's blank).
export const keptRules = (rules) => {
  if (!Array.isArray(rules) || !rules.length) return null;
  const x = one(rules);
  return rules.length === 1 && rules[0] && rules[0].raw == null && Object.keys(rules[0].when || {}).length === 0 && (x === null || x === undefined || x === "") ? null : rules;
};

// A field's starting value when it is turned on or added: a block of keys
// (a GLWB rider) starts as its schema default, when it has one.
export function defaultFor(f) {
  if (f.item && (f.shape === "block" || f.shape === "items")) return f.default && typeof f.default === "object" && !Array.isArray(f.default) ? clone(f.default) : {};
  if (f.item) return f.shape === "v_list" ? flat([]) : [];
  return isVarying(f) ? flat(clone(f.default)) : clone(f.default);
}

// same compares two values as JSON, objects' keys in any order.
const stable = (v) => (Array.isArray(v) ? v.map(stable) : v && typeof v === "object" ? Object.fromEntries(Object.keys(v).sort().map((k) => [k, stable(v[k])])) : v);
export const same = (a, b) => JSON.stringify(stable(a)) === JSON.stringify(stable(b));

// plain value of a field for a dependency test: a Varying field's single
// value.
const plain = (f, v) => (f && isVarying(f) ? one(v) : v);

// shownValue is a field's value in a line of text: a single value as it
// is, a list's values or items, a block's rules or keys in short.
export function shownValue(f, v) {
  if (isVarying(f)) {
    const x = one(v);
    if (x === undefined) return Array.isArray(v) ? `varies by policy (${v.length} rules)` : "set";
    v = x;
  }
  if (v === null || v === undefined || v === "") return "—";
  if (Array.isArray(v)) return v.length && v.every((x) => x === null || typeof x !== "object") ? v.join(", ") : `${v.length} ${v.length === 1 ? "item" : "items"}`;
  if (typeof v === "object") {
    const t = Object.entries(v).map(([k, x]) => k.replace(/_/g, " ") + " " + (x !== null && typeof x === "object" ? "…" : x)).join(", ");
    return t.length > 90 ? t.slice(0, 89) + "…" : t;
  }
  return String(v);
}

// SPREAD_METHOD is the spread method's key, a strategy's or an overlay's.
const SPREAD_METHOD = /(^|\.)spreads\.method$/;

// legacyBanner is the one banner a form shows when the file sets an older
// key (a legacy field).
export const legacyBanner = "This file uses an older key: run actuarigo upgrade to move it.";

// droppedParts are the inputs inside a value (a rate's tenor, scale and
// spread; an index's dividend yield) that v gives and b does not give the
// same, by key; none for a value of one input, or one that varies by policy.
function droppedParts(v, b) {
  const plain = (x) => { const y = Array.isArray(x) && x.length && x.every((r) => r && typeof r === "object" && "when" in r) ? one(x) : x; return y && typeof y === "object" && !Array.isArray(y) ? y : null; };
  const go = (x, y) => Object.keys(x).flatMap((k) => (x[k] === null || x[k] === undefined || same(x[k], (y || {})[k]) ? []
    : x[k] && typeof x[k] === "object" && !Array.isArray(x[k]) && Object.keys(x[k]).length ? go(x[k], (y || {})[k]) : [k]));
  const own = plain(v);
  return own ? [...new Set(go(own, plain(b)))] : [];
}
// partWord is such an input's label, as its row says it.
const PART_WORDS = { scalar: "Scale", spread: "Spread", target_spread: "Target spread", tenor: "Tenor", rate: "Rate", earned_rate: "Earned rate", income: "Earned rate",
  dividend_yield: "Dividend yield", fixed_growth: "Index growth rate", measure: "Index return", name: "Index", table: "Table", by_issue_age: "Rate used" };
const partWord = (k) => PART_WORDS[k] || k[0].toUpperCase() + k.slice(1).replace(/_/g, " ");

export function fieldName(f, product) { return (f.names && f.names[product]) || f.name || f.label || f.key; }

// Form state for one document: build it with createForm and draw with
// form.render().
export function createForm(opts) {
  const o = { advanced: false, product: "", errors: {}, ...opts };
  // A list of products (an all-lines file): a field any of them takes;
  // product names and checks that read one product read none.
  const productList = Array.isArray(o.product) ? o.product : null;
  if (productList) o.product = "";
  const { schema, values } = o;
  const layout = o.layout || null;
  // A layout's field item gives its field this product's label, help and
  // option labels; one that starts blank (blank_start) adds no default:
  // blank is its value. A field's blank meaning (f.blank) ends its help.
  const itemOf = {};
  if (layout) {
    walk({ sections: [...layout.sections, { title: "", blocks: [{ items: layout.header || [] }] }] }, (it) => {
      if (it.kind === "field" && !itemOf[it.key]) itemOf[it.key] = it;
    });
  }
  // valueConds are the layout's value conditions (shown_when with a key:
  // some rule of the key's value sets an inner key, a limited death
  // benefit paying accidental deaths the full face): a change to the key
  // redraws the page when one of them comes to hold or stops holding.
  const valueConds = [];
  if (layout) walk(layout, (it) => { if (it.shown_when && it.shown_when.key && !valueConds.some((w) => JSON.stringify(w) === JSON.stringify(it.shown_when))) valueConds.push(it.shown_when); });
  const shaped = (f) => {
    const it = itemOf[f.key];
    if (!it) return f;
    const g = { ...f };
    // The layout is the product's: its label wins over a product's name.
    if (it.label) { g.name = it.label; g.names = null; }
    // The layout's own line under a kit row's label (a value summary or a
    // qualifier: "For present values"); a field's help is its tooltip.
    if (it.help) { g.help = it.help; g.note = it.help; }
    if (it.options) g.options = it.options;
    if (it.muted) g.muted = true;
    if (it.widget) g.widget = it.widget;
    if (it.block) g.block = true;
    if (it.read_back) g.read_back = true;
    if (it.item_groups) g.item_groups = it.item_groups;
    // A list's item choices this product narrows (an expense item's
    // bases): the options, and their labels, it takes.
    // (In the layout's order of the options: the pages' order of bases.)
    if (it.item_options && g.item) g.item = g.item.map((x) => (it.item_options[x.key] ? { ...x, options: it.item_options[x.key], choices: x.choices && it.item_options[x.key].map((id) => x.choices.find((c) => c.id === id)).filter(Boolean) } : x));
    if (it.column) g.column = it.column;
    if (it.after) g.after = it.after;
    if (it.draws) g.draws = it.draws;
    // The other keys a field's widget reads (the shock grid's surrender
    // charge).
    if (it.kind === "field" && it.fields) g.reads = it.fields;
    if (it.pick) g.pick = true;
    if (it.indent) g.indent = true;
    if (it.varied) g.varied = true;
    // A schedule's index word, its shape on Table (an asset class's by
    // loan year or by projection year: kit.js LIST_WORDS).
    if (it.grid) g.grid = it.grid;
    // The gray example an empty field shows (an asset class's balloon
    // extension: 0.01), its blank meaning still its tooltip.
    if (it.hint) g.hint = it.hint;
    if (it.rows) g.rows = true;
    if (it.groups) g.groups = true;
    if (it.max) g.max = it.max;
    if (it.replaces) g.replaces = it.replaces;
    if (it.table_page) g.table_page = it.table_page;
    // An every-product sensitivity's row some products do not take: which
    // (its tooltip, SN2b §1.5).
    if (it.takers) g.takers = it.takers;
    if (it.unit) g.unit_tab = it.unit;
    if (it.dropdown) g.dropdown = true;
    if (it.quiet) g.quiet = true;
    if (it.toggle) g.toggle = true;
    if (it.table_file) g.table_file = true;
    if (it.guarantee_years) g.guarantee_years = it.guarantee_years;
    // A key that starts blank adds no default of its own: blank is its
    // value, at its blank meaning (no input is required).
    // A number whose blank meaning is its default shows that default, muted.
    if (it.blank_start) {
      if (g.blank === undefined && typeof g.default === "number") g.blank = String(g.default);
      g.default = null;
      g.blank_start = true; // cleared, it is left out again (varies.js)
    }
    return g;
  };
  // blankHelp ends a field's help with its blank meaning ("Blank: none."),
  // unless its help already says it.
  const blankHelp = (f) => (f.blank && !/\bBlank:/.test(f.help || "") ? { ...f, help: ((f.help || "") + " Blank: " + f.blank + ".").trim() } : f);
  const fields = schema.fields.slice().sort((a, b) => a.order - b.order).map(blankHelp).map(shaped);
  const byKey = Object.fromEntries(fields.map((f) => [f.key, f]));
  // tablePlace says whether key names a value one table can hold: a field
  // that is no block (no_table_page: a crediting, the riders), or a place
  // inside a field. Only such a key has a table page, by the arrow or New
  // table…: on a block's own key it would write one table over the block.
  const tablePlace = (key) => (byKey[key] ? !byKey[key].no_table_page : fields.some((f) => key.startsWith(f.key + ".") || key.startsWith(f.key + "[")));
  const features = (o.features || []).filter((ft) => fields.some((f) => f.feature === ft.name));
  const dependedOn = new Set(fields.filter((f) => f.depends_on).map((f) => f.depends_on.key));
  // droppedHeld: what a field its choice no longer takes held when
  // syncDropped took it out (depends_on.drop), for the choice coming back
  // in this session; forgotten once the field itself is acted on.
  const droppedHeld = new Map();
  const readLines = new Set(); // the read-back lines drawn (readBackLine)
  const overrides = o.overrides ? new Set(o.overrides) : null;
  // firstOwn: the keys the file set itself as this session first found
  // it on disk (the server's doc.first; null when not known).
  const firstOwn = o.first ? new Set(o.first.own || []) : null;
  const ops = overrides ? { ...(o.operators || {}) } : {};
  // Sensitivity mode (SN2a): blanked, the keys set to none on purpose
  // (Default); pendingValue, the keys whose Value waits for a keystroke
  // (nothing written meanwhile, P6); results, each operator's words.
  // A shared template is drawn by the same mode (P14): Base reads each
  // product's own, no Scale or Add (a template sets values).
  // pickedOn: every product's features switched On with nothing typed.
  const pickedOn = new Set();
  const sensDoc = !!(overrides && layout && ((o.ctx && o.ctx.sensitivity) || o.template));
  const blanked = new Set();
  const pendingValue = new Set();
  // openTables are the table pages a sensitivity has opened for change
  // ("Change it in this sensitivity", tablepage.js) whose key it does not
  // set yet: nothing is written until a cell is typed. Base closes it.
  const openTables = new Set();
  const results = { ...(o.results || {}) };
  let root = null;

  const takes = (f) => !f.products || f.products.length === 0 || (productList ? f.products.some((p) => productList.includes(p)) : !o.product || f.products.includes(o.product));
  const featureFields = (name) => fields.filter((f) => f.feature === name && takes(f));
  const noneOf = (ft, key) => (ft.none && key in ft.none ? ft.none[key] : undefined);
  // Some item lists (a survival-benefit schedule) are themselves
  // varied, unlike a plain list whose individual items vary.
  const featureRules = (f) => isVarying(f) || f.shape === "v_list";
  const isNone = (ft, f) => {
    const v = values[f.key];
    if (v === null || v === undefined) return true;
    const none = noneOf(ft, f.key);
    if (none === undefined) return false;
    return JSON.stringify(featureRules(f) ? one(v) : v) === JSON.stringify(none);
  };
  // A feature is on while a key it owns is not at its none-value, or since
  // it was turned on here (its defaults may be its none-values).
  const sessionOn = new Set(o.on || []);
  // A feature with ft.all (an asset class's balloon extension) is on only
  // while every one of those keys holds a value.
  // (Every product's sensitivity: a key it does not set is each product's
  // own, not held on the page: on while the base has the feature on for
  // some product, so a Default on one of its keys leaves it on. Not a list
  // feature, whose Off writes its list alone, its other keys left out.)
  // (A sensitivity: a feature whose fields have maximums of their own, the
  // load split at target's, is on while one of those maximums is the
  // sensitivity's own: its rows stay where they are reached.)
  // (A number of it scaled or added to has no value here, and is on.)
  const featureOn = (ft) => sessionOn.has(ft.name) || (!ft.all && !!overrides && featureFields(ft.name).some((f) => ops[f.key] && overrides.has(f.key))) || maxOwn(ft) || partDefault(ft) || (ft.all ? ft.all.every((k) => byKey[k] && !isNone(ft, byKey[k])) : featureFields(ft.name).some((f) => !isNone(ft, f)))
    || (sensDoc && !!o.allLines && !ft.all && !ft.list && (((oo) => !!(oo && (oo.on || !oo.same)))((o.ownOn || {})[ft.name])) && featureFields(ft.name).some((f) => !overrides.has(f.key)));
  const featureOf = (name) => features.find((ft) => ft.name === name);
  // maxOwn: a maximum of the feature's fields (f.max) is the sensitivity's own.
  const maxOwn = (ft) => sensDoc && featureFields(ft.name).some((f) => f.max && overrides.has(f.max));
  // partDefault: a sensitivity's Default on a stand-in feature's fields
  // (one of them, or all: each part blank, the key they stand in for still
  // replaced): still on. Its own Off is not Default (offStandIns).
  const partDefault = (ft) => sensDoc && standInOnly(ft) && featureFields(ft.name).some((f) => overrides.has(f.key) && blanked.has(f.key));
  // standInOnly: every field of the feature stands in place of another key
  // (f.replaces: the load split at target): On alone changes nothing.
  const standInOnly = (ft) => featureFields(ft.name).length > 0 && featureFields(ft.name).every((f) => f.replaces);
  // unsetMaxima puts the feature's fields' maximums back to the base's.
  const unsetMaxima = (fs) => { for (const f of fs) if (f.max && byKey[f.max]) { const m = f.max; overrides.delete(m); delete ops[m]; blanked.delete(m); pendingValue.delete(m); openTables.delete(m); values[m] = clone(baseOf(m)); } };
  const depOK = (f) => {
    if (!f.depends_on) return true;
    const d = byKey[f.depends_on.key];
    let v = plain(d, values[f.depends_on.key]);
    if ((v === null || v === undefined) && d) v = plain(d, defaultFor(d));
    return f.depends_on.values.includes(String(v));
  };
  // A number typed (the jump table's) draws the form again only when it
  // shows or hides a field depending on it: a redraw takes the box from
  // under the caret, its first digit then the value. depsHeld is depsNow
  // when the form was last drawn.
  const typedKind = (f) => /^(v_)?(number|integer|vector|jump_table)/.test(f.kind);
  const depsNow = () => fields.filter((f) => f.depends_on).map(depOK).join();
  let depsHeld = "";
  const featureOK = (f) => !f.feature || !featureOf(f.feature) || featureOn(featureOf(f.feature));
  const nonDefault = (f) => {
    const v = values[f.key];
    return v !== null && v !== undefined && !same(v, defaultFor(f));
  };
  // The schema's picks (the expenses' and commissions' kinds): a pick's
  // field is drawn while one of its fields holds a value other than the
  // default, or always for a layout item that is unpicked.
  const picks = (o.picks || []).filter((p) => (p.feature ? !!featureOf(p.feature) : p.keys.some((k) => byKey[k])));
  const pickOf = (id) => picks.find((p) => p.id === id);
  const pickOn = (p) => (p.feature ? featureOn(featureOf(p.feature)) : p.keys.some((k) => byKey[k] && takes(byKey[k]) && nonDefault(byKey[k])));
  const pickOK = (f) => !f.pick || !pickOf(f.pick) || pickOn(pickOf(f.pick)) || !!o.match;
  // An all-lines file names no basis: each line's keeps its own name. A
  // legacy field (an older key, or a choice with one option) is drawn only
  // while the file sets it to something other than its default.
  const legacySet = (f) => f.legacy && takes(f) && nonDefault(f);
  const candidate = (f) => takes(f) && depOK(f) && (!f.legacy || legacySet(f)) && (o.advanced || f.section !== "Advanced") && !(o.allLines && f.key === "basis_name");
  const visible = (f) => candidate(f) && featureOK(f) && pickOK(f);
  const matches = (f) => !o.match || o.match(f);
  // A feature's switch sits in its home section: the registry's, Riders and
  // guarantees for a list feature, else the section of its first field.
  const homeOf = (ft) => ft.home || (ft.list ? "Riders and guarantees" : (featureFields(ft.name)[0] || {}).section);
  // watchers hear every change (a table block keeping its statuses up to
  // date); cleared at each draw, which registers them again.
  const watchers = new Set();
  // warns are the warnings a block counts on the rail (a charge above its
  // maximum), by id: {group, n}.
  const warns = {};
  const setWarn = (id, group, n) => {
    const was = warns[id] ? warns[id].n : 0;
    if (n) warns[id] = { group, n };
    else delete warns[id];
    if (was !== n && o.onWarnings) o.onWarnings();
  };
  // What a switch or a choice takes out, kept for its undoing on this page
  // (ACT-97): in this form alone, never written, gone with it.
  // heldOn: by feature turned off here, what its keys held while on, and
  // how Off left them; heldOff: by feature turned on here, what its keys
  // held while off; heldBy: by key a stand-in took out (f.replaces), or by
  // method or bonus kind left, what it held.
  const heldOn = new Map(), heldOff = new Map(), heldBy = new Map();
  const stateOf = (k) => ({ value: clone(values[k]), own: !!overrides && overrides.has(k), blank: blanked.has(k), op: ops[k] ? { ...ops[k] } : null });
  const statesOf = (fs) => new Map(fs.map((f) => [f.key, stateOf(f.key)]));
  // putBack puts keys back as they were: a value the file did not set
  // itself is the base's again, never a copy of it.
  function putBack(states) {
    for (const [k, was] of states) {
      values[k] = clone(overrides && !was.own && !every ? baseOf(k) : was.value) ?? null;
      delete ops[k]; blanked.delete(k); pendingValue.delete(k); openTables.delete(k);
      if (!overrides) continue;
      if (was.own) overrides.add(k); else overrides.delete(k);
      if (was.blank) blanked.add(k);
      if (was.op) ops[k] = was.op;
    }
  }
  // withMaxima: a feature's fields and their maximums (f.max), which its
  // switch takes out with them.
  const withMaxima = (fs) => [...fs, ...fs.map((f) => f.max && byKey[f.max]).filter(Boolean)];
  // offHeld: what turning the feature on again puts back, while its keys
  // are as Off left them (not once a sensitivity's Base was picked since).
  const offHeld = (ft) => {
    const h = heldOn.get(ft.name);
    return h && same([...statesOf(withMaxima(featureFields(ft.name)))], h.left) ? h.states : null;
  };
  // filled: the field holds something (a cleared varied box is one blank rule).
  const filled = (f) => values[f.key] != null && !(isVarying(f) && one(values[f.key]) === null);
  // replace takes out, on a product's page, the key f stands in place of;
  // unreplace puts each back once nothing stands in its place.
  function replace(f) {
    const r = byKey[f.replaces];
    if (!heldBy.has(r.key)) heldBy.set(r.key, statesOf([r]));
    discard(r);
  }
  function unreplace() {
    for (const r of standIns) {
      if (!heldBy.has(r) || fields.some((g) => g.replaces === r && (filled(g) || (g.feature && featureOn(featureOf(g.feature)))))) continue;
      putBack(heldBy.get(r));
      heldBy.delete(r);
    }
  }

  // Remove local settings outright. Only an inherited setting needs a
  // removal in the child file. Keep neither operators nor pending edits.
  function discard(f, inherit = false) {
    const k = f.key;
    values[k] = inherit ? clone(baseOf(k)) : null;
    if (!overrides) return;
    delete ops[k]; blanked.delete(k); pendingValue.delete(k); openTables.delete(k);
    if (!inherit && (every || sourceOf(f))) overrides.add(k);
    else overrides.delete(k);
  }

  // Resetting an explicit choice to the same base value changes only
  // its source. Independent terms still apply until the choice changes.
  // draws counts the times the form was drawn; edits, those each key was set.
  let draws = 0;
  const edits = {};
  // drawing is the form as drawn now. A pick can come back to a control drawn
  // before another section was opened, which holds the field as it was then:
  // its write (writes: whether it was made) is not made over a change made to
  // the field since, and that is said; made, the page is drawn again. form is
  // the form as the drawing's widgets have it; what is kept across drawings by
  // form is kept by its id, the form itself (editors.js formOf).
  // (gone marks those fields as the choice is made: one made again before the
  // pick lands does not bring it back either.)
  const gone = () => { if (pickPending()) for (const f of fields) if (!depOK(f) || !featureOK(f)) tookAway(api, f.key); };
  const newDrawing = () => {
    const at = draws, known = { ...edits };
    // (A field gone meanwhile, its feature switched off or the choice it goes
    // with changed, takes no pick: the pick would bring it back.)
    const off = new Set(features.filter((ft) => !featureOn(ft)).map((ft) => ft.name));
    const were = new Set(fields.filter((f) => takes(f) && depOK(f) && !off.has(f.feature)).map((f) => f.key));
    // (A maximum's row is its field's: f.max.)
    const rowOf = (k) => fields.find((g) => g.max === k) || byKey[k];
    const writes = (k, write) => {
      const late = at !== draws && pickPending(), f = rowOf(k);
      if (f && pickLanding() && were.has(f.key) && !(depOK(f) && featureOK(f))) { losePick(fieldName(f, o.product), featureOK(f) ? NOT_TAKEN : `${featureOf(f.feature).label} was turned off`); return false; }
      if (f && were.has(f.key) && lostAway(api, f.key, fieldName(f, o.product))) return false;
      if (late && edits[k] !== known[k]) { losePick(byKey[k] ? fieldName(byKey[k], o.product) : ""); redraw(); return false; }
      write();
      known[k] = edits[k];
      if (late) redraw();
      return true;
    };
    const form = Object.create(api, { id: { value: api }, setValue: { value: (k, v, again) => { writes(k, () => api.setValue(k, v, again)); } } });
    return { form, writes };
  };
  const setIn = ({ writes }) => (g, v) => { writes(g.key, () => set(g, v)); };
  let drawing = null;
  // openedRows is how many rules an edited field held as it opened, and
  // rowsAt which of them each of its rules now is (-1: a new one), kept by
  // the rules editor (moveRows): the save says which rules were removed.
  const openedRows = {}, rowsAt = {};
  function assign(k, v) {
    edits[k] = (edits[k] || 0) + 1;
    const previous = values[k];
    if (!(k in openedRows)) openedRows[k] = Array.isArray(previous) ? previous.length : 0;
    values[k] = v;
    if (previous !== v) dividendChoice(k, previous);
    strategyChoice(k, previous);
  }

  // strategyChoice follows a strategy's pick: its kind (kindSwitched) and
  // its spread method (methodSwitched; an asset overlay's too).
  function strategyChoice(k, previous) {
    if ((previous ?? "") === (values[k] ?? "")) return;
    if (k === "kind" && sensDoc && !every) kindSwitched(previous, values[k]);
    if (SPREAD_METHOD.test(k)) methodSwitched(k, previous ?? "", values[k] ?? "");
  }
  // letGo clears a field the choice does not take: the file's own setting
  // goes, and one the base sets is removed in a sensitivity (key: ~) while
  // the choice is not the base's: every key of a block the base sets one of
  // (bought_assets), so the save removes the block (strategyblocks.go).
  const inBase = (g) => sourceOf(g) || (/^(bought_assets|universe)\./.test(g.key) && fields.some((x) => x.key.startsWith(g.key.split(".")[0] + ".") && sourceOf(x)));
  const letGo = (g, asBase) => {
    if (sensDoc && (asBase || !inBase(g))) return discard(g, true);
    discard(g);
    if (sensDoc) { overrides.add(g.key); blanked.add(g.key); }
  };
  // kindSwitched (a strategy variant's kind, ACT-183): the settings the
  // loader refuses under the new kind are put aside, the variant's own and
  // the base's, and those put aside for the old kind come back: as they were
  // on this page, else the base's. What the loader takes under every kind
  // (accepted) stays as it is: a run may read it (negative cash is charged
  // the borrowing rate under Hold to maturity too).
  function kindSwitched(from, to) {
    const asBase = to === baseOf("kind");
    const takesIt = (g, kind) => g.depends_on.values.includes(String(kind));
    const accepted = (g) => /^(templates$|spreads\.|transaction_costs_bps$|cash\.)/.test(g.key);
    for (const g of fields) {
      if (!g.depends_on || g.depends_on.key !== "kind" || accepted(g)) continue;
      const at = "kind|" + g.key;
      if (!takesIt(g, to)) {
        if (takesIt(g, from) && overrides.has(g.key)) heldBy.set(at, statesOf([g]));
        letGo(g, asBase);
      } else if (!takesIt(g, from)) {
        if (heldBy.has(at)) putBack(heldBy.get(at));
        else if (blanked.has(g.key)) discard(g, true);
        heldBy.delete(at);
      }
    }
  }
  // methodSwitched (ACT-177): each spread method keeps its own tables while
  // this form is open, so going back brings them back; with none
  // kept, the base's method takes the base's, and any other loses only the
  // settings it does not read: going back to the ordinary spreads, VM-20's
  // two tables too (in a shape only it reads), unless picked since the page
  // was opened.
  const openedTables = Object.fromEntries(fields.filter((g) => /(^|\.)spreads\.(long_term_)?table$/.test(g.key)).map((g) => [g.key, clone(values[g.key])]));
  function methodSwitched(k, from, to) {
    const own = { "": ["grade_months"], vm20: ["pbr_rating_table", "rating_columns"] };
    const at = (m) => k + "|" + m;
    const near = (x) => byKey[k.slice(0, -"method".length) + x];
    const all = ["table", "long_term_table", ...Object.values(own).flat()].map(near).filter(Boolean);
    const kept = heldBy.get(at(to));
    const asBase = !!overrides && !every && to === (baseOf(k) ?? "");
    heldBy.set(at(from), statesOf(all));
    if (kept) { for (const g of all) o.drafts?.discard(g.key); return putBack(kept); }
    for (const g of all) {
      if (asBase) discard(g, true);
      else if (values[g.key] != null && (to === "" && same(values[g.key], openedTables[g.key]) || Object.entries(own).some(([m, xs]) => m !== to && xs.map(near).includes(g)))) letGo(g, false);
    }
  }

  // methodNote says, while VM-20's spreads are chosen, which settings of the
  // ordinary ones going back will ask for again: those put aside on this
  // page, once it is left; a file opened on VM-20 names none of them. ""
  // where Base brings them back, or none was set.
  function methodNote(k) {
    if (values[k] !== "vm20" || sensDoc && !every && !baseOf(k)) return "";
    const kept = heldBy.get(k + "|");
    const names = ["table", "long_term_table", "grade_months"].map((x) => byKey[k.slice(0, -"method".length) + x])
      .filter((g) => g && (!kept || (kept.get(g.key) || {}).value != null)).map((g) => fieldName(g, o.product));
    if (!names.length) return "";
    const list = names.length > 1 ? names.slice(0, -1).join(", ") + " and " + names.at(-1) : names[0];
    return kept ? `Once you save and leave this page, going back to spreads by rating and years to maturity means entering these again: ${list}.`
      : `This file does not keep the settings of spreads by rating and years to maturity. Going back to them means entering those you need again: ${list}.`;
  }

  // dividendChoice takes out the terms of the method or bonus kind left
  // (previous), and puts back those of the one chosen, left on this page.
  function dividendChoice(k, previous) {
    const left = k + "|" + previous, chosen = k + "|" + values[k];
    if (k === "dividends.method") {
      heldBy.set(left, statesOf(fields.filter((g) => g.method && g.method === previous)));
      const backToBase = overrides && values[k] === baseOf(k);
      for (const g of fields) {
        if (!g.method) continue;
        if (backToBase) discard(g, true);
        else if (g.method !== values[k]) discard(g);
      }
      if (heldBy.has(chosen)) putBack(heldBy.get(chosen));
      sessionOn.delete("dividend_interest_adjustment");
    }
    if (k === "dividends.bonus.kind") {
      const attached = byKey["dividends.bonus.rate_on_bonuses_by_policy_year"];
      const key = "dividends.bonus.rate_by_declaration";
      if (previous === "super_compound") heldBy.set(left, new Map([attached.key, key].map((x) => [x, stateOf(x)])));
      if (overrides && values[k] === baseOf(k)) discard(attached, true);
      else if (values[k] !== "super_compound") discard(attached);
      // A dated declaration also has an attached-bonus rate. Keep
      // its date and ordinary rate when changing the bonus kind.
      const rows = one(values[key]);
      const ordinary = (rs) => rs.map(({ rate_on_bonuses, ...rest }) => rest);
      if (values[k] !== "super_compound" && Array.isArray(rows) && rows.some((r) => r.rate_on_bonuses != null)) {
        values[key] = flat(ordinary(rows));
        overrides?.add(key);
      }
      const held = heldBy.get(chosen);
      if (held) {
        // Declarations edited meanwhile stay as edited, each with the
        // attached rate its date had.
        const was = one(held.get(key).value);
        const edited = Array.isArray(rows) && Array.isArray(was) && !same(rows, ordinary(was));
        putBack(edited ? new Map([[attached.key, held.get(attached.key)]]) : held);
        if (edited) values[key] = flat(rows.map((r) => {
          const x = was.find((w) => w.from === r.from);
          return x && x.rate_on_bonuses != null ? { ...r, rate_on_bonuses: x.rate_on_bonuses } : r;
        }));
      }
    }
  }

  // atVisit: the keys the file set itself, and those on Default, when the
  // stay in the box typed in now began (numbers.js visitNow). undoKey puts a
  // key back to that once the text there is not a number: one inherited is
  // inherited again, never the base's value as the file's own.
  let atVisit = null;
  const undoKey = (k) => {
    if (atVisit.blank.has(k)) blanked.add(k);
    if (atVisit.own.has(k)) return;
    overrides.delete(k);
    values[k] = clone(baseOf(k));
  };
  const changed = (f) => {
    if (overrides && (!atVisit || atVisit.visit !== visitNow())) atVisit = { visit: visitNow(), own: new Set(overrides), blank: new Set(blanked) };
    if (!sensDoc && f.replaces && filled(f)) replace(f);
    if (overrides && !overrides.has(f.key)) overrides.add(f.key);
    // Typed in: a Value no longer waits, a Default no longer blanks.
    if (values[f.key] != null) { pendingValue.delete(f.key); blanked.delete(f.key); }
    // A key another follows, wherever that one is drawn ("after:<key>":
    // the MVA's period follows the crediting's guarantee period, though
    // they are on different pages): it writes the other in the same turn.
    const after = editor("after:" + f.key);
    if (after) for (const k of after({ values }) || []) if (byKey[k]) { if (overrides) overrides.add(k); if (overrides && undoing()) undoKey(k); for (const w of watchers) w(byKey[k]); }
    if (overrides && undoing()) undoKey(f.key);
    for (const w of watchers) w(f);
    if (!sensDoc) unreplace();
    syncReplaced();
    gone();
    o.onDirty && o.onDirty();
    for (const rb of readBacks) if (rb.keys.has(f.key)) rb.soon();
    if ((dependedOn.has(f.key) && (!typedKind(f) || depsNow() !== depsHeld)) || valueCondsMoved(f.key) || SPREAD_METHOD.test(f.key)) redraw();
    for (const r of readLines) r.soon(); // a line's words may read another field (extended term's amount)
  };
  const set = (f, v) => { assign(f.key, v); changed(f); };

  // toggleFeature switches a feature, from its switch or a page's own
  // control (a section's master switch): one code path. Turning off a feature
  // that holds values (a field not at its default, a list's items) asks
  // first, listing them; in overrides mode it names the file inherited
  // ones come from. Resolves to false when the user stayed.
  async function toggleFeature(ft, on) {
    const fs = featureFields(ft.name);
    const before = Object.fromEntries(fs.map((f) => [f.key, clone(values[f.key])]));
    if (!on) {
      // A list's items are held; its feature's other fields (a secondary
      // guarantee's lapses) when not at their defaults.
      // In sensitivity mode only what the sensitivity itself changes.
      const held = fs.filter((f) => (ft.list && f.item ? Array.isArray(values[f.key]) && values[f.key].length > 0 : nonDefault(f)) && !(sensFeature(ft) && !overrides.has(f.key)));
      if (held.length) {
        const from = overrides ? [...new Set(held.filter((f) => !overrides.has(f.key)).map(sourceOf).filter(Boolean))] : [];
        const ok = await modal({ title: `Turn off ${ft.label}?`, body: h("div", { class: "stack", id: "turn-off" },
          h("p", { text: ft.list ? "This removes its items from the file:" : "It holds values other than the defaults:" }),
          h("ul", { class: "plain small held" }, held.map((f) => h("li", { "data-key": f.key }, h("strong", { text: fieldName(f, o.product) }), ": " + shownValue(f, values[f.key])))),
          ft.name === "minimum_cash_value" ? h("p", { text: "To run with this off, leave the minimum cash value blank in the in-force file." }) : null,
          from.length ? h("p", { class: "inherited", text: `They come from ${from.join(" and ")}: turning ${ft.label} off here changes this product only, not ${from.length > 1 ? "those files" : "that file"}.` }) : null,
          h("p", { text: `They are kept until you leave the page, so turning ${ft.label} back on before then restores them.` })),
        actions: [{ label: "Cancel" }, { label: "Turn off", primary: true, value: true }] });
        if (!ok) { redraw(); return false; }
      }
      const states = statesOf(withMaxima(fs));
      for (const f of withMaxima(fs)) o.drafts?.discard(f.key);
      // A sensitivity's own maximums of the fields go back to the base's
      // (none is left with no row to reach it).
      if (sensDoc) unsetMaxima(fs);
      for (const f of fs) {
        if (ft.name === "minimum_cash_value" || (!sensDoc && ft.name === "premium_load_at_target")) {
          discard(f);
          if (f.max && byKey[f.max]) discard(byKey[f.max]);
          continue;
        }
        const none = noneOf(ft, f.key);
        values[f.key] = none === undefined ? null : featureRules(f) ? flat(clone(none)) : clone(none);
        overrides && overrides.add(f.key);
        delete ops[f.key]; // an operator would keep the block on
        // Off is not Default: a stand-in switched off puts back what it
        // stood in for (syncReplaced), and a key the file blanked is off
        // with its block (block: ~), not written alone (ACT-158).
        if (sensDoc) blanked.delete(f.key);
      }
      // Turned on here: off as it was, its keys the file's own or not as
      // they were then.
      // (But an item list left blank stays the empty list Off writes, the
      // file's "none".)
      if (heldOff.has(ft.name)) {
        const was = heldOff.get(ft.name);
        if (!overrides) for (const f of fs) if (f.item && Array.isArray(noneOf(ft, f.key)) && was.get(f.key).value == null) was.delete(f.key);
        putBack(was);
        heldOff.delete(ft.name);
      }
      heldOn.set(ft.name, { states });
    } else {
      const saved = offHeld(ft);
      if (!sensDoc) heldOff.set(ft.name, statesOf(withMaxima(fs)));
      if (!sensDoc && ft.name === "premium_load_at_target") {
        for (const f of fs) if (f.replaces) replace(f);
      }
      const inheritMinimum = ft.name === "minimum_cash_value" && !saved && fs.some(sourceOf);
      for (const f of saved ? [] : fs) {
        if (inheritMinimum) {
          discard(f, true);
          continue;
        }
        // A legacy key (a hook at its one value, a retired key the loader
        // takes only at none) is left out, not written at its default.
        values[f.key] = f.legacy ? null : startsEmpty(f) ? flat({}) : defaultFor(f);
        // (A sensitivity's blank starts on Base, not as its Default.)
        if (sensDoc && values[f.key] == null) overrides.delete(f.key);
        else overrides && overrides.add(f.key);
        blanked.delete(f.key);
      }
      if (saved) {
        putBack(saved);
        // A maximum put back stands in place of the single one again.
        if (!sensDoc) for (const f of withMaxima(fs)) if (f.replaces && filled(f)) replace(f);
      }
      if (sensDoc && !withMaxima(fs).some((f) => overrides.has(f.key))) pickedOn.add(ft.name);
      // A key that applies only with another's value (the deficit rate,
      // with charges run as a deficit) is not written while that does not
      // hold: the loader refuses it. Restored values too: a key hidden by
      // a choice (a reserve table under a cash value base) is left out.
      // (Put back, an inherited one is written as none.)
      for (const f of fs) if (!depOK(f)) {
        if (saved && overrides && sourceOf(f)) overrides.add(f.key);
        values[f.key] = null;
      }
      // Just switched on, its blank fields are Value boxes to type in, not
      // the Default a file's own key: ~ opens on (varies.js valuePickedOf).
      if (!saved && !inheritMinimum) { api.valuePicked ||= new Set(); for (const f of fs) if (isVarying(f)) api.valuePicked.add(f.key); }
      sessionOn.add(ft.name);
    }
    if (!on) sessionOn.delete(ft.name);
    if (!sensDoc) unreplace();
    // A feature whose keys shape another's value (the shock lapse, the
    // rates: lapse.js) puts that value right, through its hook.
    const hook = editor("feature:" + ft.name);
    if (hook) hook({ on, before, values, docKey: o.docKey, allLines: !!o.allLines, mark: (k) => overrides && overrides.add(k) });
    syncReplaced();
    if (!on) heldOn.get(ft.name).left = [...statesOf(withMaxima(fs))];
    gone();
    o.onDirty && o.onDirty();
    redraw();
    return true;
  }

  // featureBlock is a feature's block: its switch first, its description,
  // and, while on, its fields (children). Off, it owns its fields' places
  // (data-owns): a route's ?s=field-<key> lands on it (shell.js).
  const owns = (ft) => featureFields(ft.name).map((f) => f.key).join(" ");
  function featureBlock(ft, children, item) {
    const on = featureOn(ft);
    // The layout may name the switch for this product (a skew's "Shock
    // lapse at an anniversary").
    const label = (item && item.label) || ft.label;
    // A feature under its section's master switch: no switch here.
    // While searching, an off feature under its section's master switch
    // shows its switch, as any feature's.
    if (item && item.master && (on || !o.match)) {
      // Its fields' widgets drawing whole groups (the riders' list, dynamic
      // lapse's): the groups bare, in no box of the block's, beside the
      // page's groups.
      const kids = (children || []).filter(Boolean);
      if (layout && kids.length && kids.every((c) => c.classList && c.classList.contains("kgroups"))) {
        return h("div", { class: "kgroups master", "data-feature": ft.name }, kids);
      }
      return h("div", { class: "feature on master", "data-feature": ft.name },
        children && children.length ? h("div", { class: "fields" }, children) : null);
    }
    // On a kit page: a row, its label and the switch (the description is
    // the label's tooltip, UI01_decisions Rule 5); its fields sub-rows.
    if (layout) {
      // A sensitivity's switch: Base · On · Off (kit.js sensSwitch), the
      // feature's rows drawn as the base has them while on Base.
      const sw = sensFeature(ft) ? switchSens(ft) : null;
      const shown = sw ? sw.drawn : on;
      const active = sw ? sw.on : on;
      return h("div", { class: "feature" + (active ? " on" : ""), id: "feature-" + ft.name, "data-owns": shown ? null : owns(ft) },
        h("div", { class: "fhead row" }, h("div", { class: "lbl", title: ft.description || null }, h("span", { class: "name", text: label }),
          o.advanced ? h("small", {}, h("code", { class: "faint", text: ft.keys.join(", ") })) : null),
        sw ? kitSensSwitch(label, sw) : switchInput(label, on, (v) => toggleFeature(ft, v))),
        shown && children && children.length ? h("div", { class: "fields" }, children) : null);
    }
    return h("div", { class: "feature" + (on ? " on" : ""), id: "feature-" + ft.name, "data-owns": on ? null : owns(ft) },
      h("div", { class: "fhead" }, switchInput(label, on, (v) => toggleFeature(ft, v)), h("span", { class: "name", text: label }),
        o.advanced ? h("code", { class: "small faint", text: ft.keys.join(", ") }) : null),
      item && item.quiet ? null : h("p", { class: "desc", text: ft.description }),
      on && children && children.length ? h("div", { class: "fields" }, children) : null);
  }

  // fieldBox draws one field as a row: its name on the left (with the
  // varies-by choice under it), its widget, then its error and help. A
  // field whose value is a block of its own (crediting, MVA, ...) has its
  // name above and the block's rows under it, on the same edge as the
  // section's. opt: {wrap: the value written, from the widget's; ctx: more
  // for the widget; help}.
  function fieldBox(f, opt = {}) {
    const el = fieldRow(f, opt);
    if (!sensDoc || !el || !el.dataset) return el;
    // A field its widget draws whole (a block, a list): on Base until the
    // sensitivity changes it, then tinted (P5); while searching, a field
    // the sensitivity changes says so.
    const changed = overrides.has(f.key) || pendingValue.has(f.key);
    if (!sensOn(f)) { el.dataset.sens = changed ? "changed" : "base"; el.classList.toggle("sens-changed", changed); }
    // One product: a list the sensitivity changes is its own whole (the
    // engine's merge: a list replaces the line's whole), said once; Reset
    // to Base puts the base's back.
    if (!every && f.item && overrides.has(f.key) && !o.match) {
      el.prepend(h("p", { class: "muted small", "data-sens-list": "", text: "This sensitivity has its own list of " + fieldName(f, o.product).toLowerCase() + "." }));
      // Base, in the list's ⋯ menu (the frame's, on the list's page),
      // puts the base's list back.
      if (o.ctx && o.ctx.frameMenu && !/^\d+$/.test(o.sub || "")) o.ctx.frameMenu([{ label: "Base: the base's " + fieldName(f, o.product).toLowerCase(), run: () => api.sensRevert(f.key) }]);
    }
    // One product: a field its widget draws whole with no Base of its own
    // for its parts (the limited death benefit's schedule) has a head row:
    // on Base while the sensitivity does not change it, Base in its menu
    // putting the base's back.
    if (!every && !sensOn(f) && !f.groups && !o.match && !/^\d+$/.test(o.sub || "") && !(f.widget && PART_WIDGETS.has(f.widget))) el.prepend(sensHeadRow(f, changed));
    // Every product: a crediting block or the mortality improvement the
    // sensitivity changes keeps its Base in the same head row (on Base it is
    // sensBaseRow's).
    if (every && changed && (f.widget === "crediting" || f.widget === "improvement")) el.prepend(sensHeadRow(f, changed));
    const lbl = f.takers ? el.querySelector(".lbl, .label") : null;
    if (lbl) { lbl.title = (lbl.title ? lbl.title + " · " : "") + f.takers; lbl.dataset.takers = f.takers; }
    if (o.match && overrides.has(f.key)) el.querySelector(".lbl, .label")?.append(h("small", { class: "tag sens-word", "data-sens-changed": "", text: "changed" }));
    return el;
  }
  function fieldRow(f, opt = {}) {
    // Only super compound declarations can set a rate on attached bonuses.
    if (f.key === "dividends.bonus.rate_by_declaration" && values["dividends.bonus.kind"] !== "super_compound") {
      f = { ...f, item: f.item.filter((part) => part.key !== "rate_on_bonuses") };
    }
    const sens = sensOn(f) ? sensFor(f) : null;
    // Every product: a field drawn whole by its widget is on Base, the
    // products' own, until a value is typed (sensBaseRow).
    if (sensDoc && !sens && every && !pendingValue.has(f.key)) {
      if (!overrides.has(f.key)) return sensBaseRow(f);
      // Default marks a key blanked. Shared Off sets its value to null
      // directly, before a reload reads the same null as Default.
      if (f.kind === "v_mva" && (blanked.has(f.key) || (sensEvery && values[f.key] == null))) return sensBaseRow(f, "default");
    }
    // An every-portfolio file (asset stresses, until SN3a puts them on the
    // class pages): each portfolio's own, Set.
    if (!sensDoc && o.allLines && overrides && !overrides.has(f.key)) return unsetBox(f);
    const name = fieldName(f, o.product);
    const err = o.errors[f.key];
    // A value refused for its range is a quiet note at the field (doc.js
    // refusedNotes), not an error: no red.
    const quietErr = !!(err && o.quiet && o.quiet[f.key]);
    const errClass = quietErr ? " refused" : err ? " error" : "";
    const errText = (t) => h("div", { class: "errtext" + (quietErr ? " quiet" : ""), "data-refused": quietErr ? "" : null, text: t });
    const vary = h("div", { class: "vary" });
    // A widget counts its warnings on its group's rail line (warn); a
    // crediting block shows its guarantee period in years while its
    // condition holds (a MYGA).
    const group = Object.keys(groupKeys).find((g) => groupKeys[g].has(f.key));
    const ctx = { product: o.product, allLines: !!o.allLines, ...o.ctx, values, form: drawing.form, field: f, kit: !!layout,
      blockStart: startsEmpty(f) ? {} : undefined,
      // eachOwn: what a block leaves out is each product's own.
      eachOwn: sensDoc && every && !o.template,
      // ownPart: the words for a setting not typed of a block each product's
      // own fills in (ui.js ownPart); none for one the file gives as rules,
      // which replaces a product's whole (o.wholeParts).
      ownPart: sensDoc && every && !o.template && f.merges && !wholeParts.has(f.key) ? ownWord : "",
      leftParts: edits[f.key] === leftAt[f.key] ? leftParts[f.key] : undefined,
      inherited: !!(overrides && !sensDoc && !overrides.has(f.key) && sourceOf(f)),
      warn: (id, n) => setWarn(id, group, n), years: f.guarantee_years ? holds(f.guarantee_years) : false,
      // krows: the widget draws its own kit rows (f.rows on a kit page).
      krows: !!(f.rows && layout && !o.match),
      // The route drawn (a listed section's item, o.sub "2": its sub-page).
      section: o.section || "", sub: o.sub || "", subHref: o.subHref || null, sectionHref: o.sectionHref || null,
      // A table file with a page of its own: its chevron's route.
      tableHref: f.table_page && o.subHref && layout ? o.subHref(current().sec.id, f.table_page) : null,
      // Every field's table page (TB2b, D4): table:<key> on this section.
      // (A form with no layout: the page's own route to a field's table
      // page, o.tablePageHref, for a table of a declared shape.)
      pageHref: !tablePlace(f.key) ? null : o.subHref && layout ? o.subHref(current().sec.id, "table:" + f.key) : !layout && f.table_shape && o.tablePageHref ? o.tablePageHref(f.key) : null,
      // Sensitivity mode (SN2a): the field's state, kit.js sourceField's;
      // a widget drawing the field whole, its parts' (partSens) and the
      // base's value (sensBase), on one product.
      ...sensCtx(f, sens),
      // The field's load error after a save, for a widget drawing whole
      // groups, with no row of the field's own to hold it (the cost lists').
      error: err || "", ...(opt.ctx || {}) };
    // A V block ends in its read-back, asked again after each change.
    const readBack = f.read_back ? readBackLine(f) : null;
    const { writes } = drawing;
    const setF = (v) => {
      if (!writes(f.key, () => set(f, opt.wrap ? opt.wrap(v) : v))) return;
      if (opt.onSet) opt.onSet();
      if (readBack) readBack.soon();
    };
    let { widget, schedule, rows, groups } = fieldEditor(f, values[f.key], setF, ctx,
      { layout, match: o.match, advanced: o.advanced, sens, name, vary, redraw });
    if (schedule) {
      const from = sensDoc ? "" : sourceOf(f), over = overrides && overrides.has(f.key);
      const lbl = h("div", { class: "lbl" }, h("span", { class: "fname", text: name }), widget.err);
      if (from && !over) { lbl.append(h("span", { class: "tag inh", "data-inherited": "", text: "from Base" })); lbl.title = "from " + from; }
      return h("div", { class: "field krows" + errClass + (over ? " overridden" : ""), id: opt.id || "field-" + f.key, "data-key": f.key, "data-table-key": tablePlace(f.key) ? null : "", "data-from": from && !over ? from : null },
        h("div", { class: "krowset" }, h("div", { class: "row" }, lbl, widget)));
    }
    // A widget drawing its own rows (a row and its sub-rows, f.rows): the
    // rows in place of the field's one row.
    if (rows) {
      const from = sensDoc ? "" : sourceOf(f), over = overrides && overrides.has(f.key);
      const el = h("div", { class: "field krows" + errClass + (over ? " overridden" : ""), id: opt.id || "field-" + f.key, "data-key": f.key, "data-table-key": tablePlace(f.key) ? null : "", "data-from": from && !over ? from : null }, widget,
        err ? h("div", { class: "row sub errrow" }, errText(err)) : null);
      // Inherited: "from Base" beside the first row's label, the file its
      // tooltip.
      const lbl = from && !over ? el.querySelector(".row .lbl") : null;
      if (lbl) { lbl.append(h("span", { class: "tag inh", "data-inherited": "", text: "from Base" })); lbl.title = "from " + from; }
      // A sub-row (f.indent): its first row indented.
      const first = f.indent ? el.querySelector(".row") : null;
      if (first) first.classList.add("sub");
      return el;
    }
    // A widget drawing whole groups (f.groups: the index strategies' list,
    // allocation and read-back): bare, its groups beside the page's.
    if (groups) {
      const from = sensDoc ? "" : sourceOf(f), over = overrides && overrides.has(f.key);
      return h("div", { class: "kgroups", id: opt.id || "field-" + f.key, "data-key": f.key, "data-table-key": tablePlace(f.key) ? null : "", "data-from": from && !over ? from : null }, widget);
    }
    const block = !!f.block;
    // A table file with a page of its own is a row like any scalar's.
    // (So is a table of a declared shape, on any page.)
    const wide = block || f.item || (/vector|yaml|path/.test(f.kind) && !(((layout && (f.table_page || f.table_file)) || f.table_shape) && !o.match));
    // A page of its own says what it holds; a quiet field's label says it
    // (its help the label's tooltip).
    const help = opt.help !== undefined ? opt.help : f.widget || f.quiet ? "" : f.help;
    const over = overrides && overrides.has(f.key) && !sensDoc;
    const opMode = over && f.operator ? opControl(f, name) : null;
    if (opMode && ops[f.key]) widget = operandBox(f, name);
    const from = sensDoc ? "" : sourceOf(f);
    // A scalar on a kit page: one row, its note and error under the label.
    const kitLabel = !!layout && !wide;
    // A kit row's line under its label is the layout's note only (a value
    // summary or a qualifier); the field's help is the label's tooltip.
    const kitNote = kitLabel && help ? (f.note && opt.help === undefined ? f.note : "") : "";
    const back = SPREAD_METHOD.test(f.key) ? methodNote(f.key) : "";
    const backNote = back ? h("small", { class: "help", "data-method-note": "", text: back }) : null;
    const fromText = !from ? "" : !over ? "from " + from : ops[f.key] ? opResult(f, ops[f.key]) : "";
    const row = h("div", { class: "field" + (kitLabel ? " krow" : "") + (kitLabel && f.indent ? " sub" : "") + (wide ? " wide" : "") + (block ? " block" : "") + errClass + (over ? " overridden" : "") + (f.muted ? " muted-default" : ""), id: opt.id || "field-" + f.key, "data-key": f.key, "data-table-key": tablePlace(f.key) ? null : "",
      "data-from": from && !over ? from : null },
      h("div", { class: "label lbl", title: fromText || (kitLabel && !kitNote ? f.help : f.quiet && f.help) || null }, h("span", { class: "fname" }, o.highlight ? o.highlight(name) : name),
        f.unit && !/number|integer/.test(f.kind) && !kitLabel ? h("span", { class: "unit", text: f.unit }) : null,
        from && !over ? h("span", { class: "tag inh", "data-inherited": "", text: "from Base" }) : null,
        o.advanced ? h("span", { class: "key", text: f.key }) : null,
        over && o.allLines ? button("Clear", () => { o.drafts?.discard(f.key); overrides.delete(f.key); delete ops[f.key]; values[f.key] = null; o.onDirty && o.onDirty(); redraw(); }, "link small") : null,
        over && o.baseValues ? button("Revert to base", () => { o.drafts?.discard(f.key); overrides.delete(f.key); delete ops[f.key]; values[f.key] = clone(o.baseValues[f.key]); o.onDirty && o.onDirty(); redraw(); }, "link small") : null,
        // A kit row: its error and its one note under the label.
        kitLabel && err ? errText(err) : null,
        kitNote ? h("small", { class: "help", "data-note": "" }, o.highlight ? o.highlight(kitNote) : kitNote) : null,
        kitLabel ? backNote : null,
        ops[f.key] ? null : vary),
      h("div", { class: "control" }, opMode, widget,
        !kitLabel && err ? errText(err) : null,
        readBack ? readBack.el : null,
        !kitLabel && help ? h("div", { class: "help" }, o.highlight ? o.highlight(help) : help) : null,
        kitLabel ? null : backNote,
        o.fieldExtra ? o.fieldExtra(f) : null));
    if (o.drafts && f.key === "discount_rate" && f.kind === "number" && layout && !opMode) {
      bindNumber(row, widget.input, f.key);
    }
    return row;
  }

  // The standard source field does not call setF for invalid input. Capture
  // before its handler can redraw, but leave valid edits to the normal setter.
  function bindNumber(row, input, key) {
    // A Default box starts read-only and becomes editable on focus.
    if (!input || input.disabled) return;
    const operand = input.hasAttribute("data-operand");
    const read = operand ? (text) => {
      const { bad, x } = operandOf(text);
      return bad ? NaN : x;
    } : undefined;
    const draft = o.drafts.field(key, operand ? ops[key].operand : values[key]);
    row.dataset.numberDraft = "";
    if (draft.dirty) input.value = draft.raw;
    if (draft.state === "invalid") {
      input.setAttribute("aria-invalid", "true");
      const note = h("div", { class: "errtext", text: `Must be a number — you typed ${draft.raw.trim()}` });
      row.querySelector(".lbl").append(note);
      input.addEventListener("input", () => note.remove(), { once: true });
    }
    input.addEventListener("input", () => {
      o.drafts.edit(key, input.value, read);
      if (o.drafts.field(key).state === "invalid") {
        input.setAttribute("aria-invalid", "true");
        o.onDirty?.();
      } else input.removeAttribute("aria-invalid");
    }, { capture: true });
  }

  // readBackLine is a V block's read-back: the field's value in words
  // (POST /api/describe), asked when drawn and, debounced, after each
  // change; each loader error on its inner key's row (data-part), the
  // others under the words.
  function readBackLine(f) {
    if (sensEvery) { const el = perProduct(f.key); return { el, soon: () => {} }; }
    const el = h("div", { class: "readback pending", "data-readback-for": f.key });
    let timer = null;
    // asked counts the questions sent: an answer to an older one, come
    // back after a newer was sent, is dropped (the newer one's words win).
    let asked = 0;
    const ask = async () => {
      if (!el.isConnected) { readLines.delete(line); return; }
      const n = ++asked;
      const r = await server.describe(o.product, f.key, applied(f.key), undefined, undefined, sensDoc ? appliedAll() : values).catch(() => null);
      if (n !== asked || !r || !el.isConnected) return;
      const box = el.closest(".field");
      if (box) box.querySelectorAll("[data-readback-err]").forEach((e) => e.remove());
      const loose = [];
      for (const e of r.errors || []) {
        const row = e.key && box ? box.querySelector(`[data-part="${CSS.escape(e.key)}"]`) : null;
        if (row) row.append(h("div", { class: "errtext", "data-readback-err": "", text: e.message }));
        else loose.push(e.message);
      }
      fill(el, r.text || "", ...loose.map((m) => h("div", { class: "errtext", "data-readback-err": "", text: m })));
      el.classList.toggle("pending", !r.text);
    };
    const soon = () => { clearTimeout(timer); timer = setTimeout(ask, 150); };
    setTimeout(ask, 0);
    const line = { el, soon };
    readLines.add(line);
    return line;
  }

  // named are a read-back's words with the user's own names they hold
  // (r.names: an in-force column's header) drawn as such (.colname).
  const named = (text, names) => {
    const ns = (names || []).filter(Boolean);
    if (!ns.length) return [text];
    const re = new RegExp("(" + ns.map((n) => n.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")).join("|") + ")");
    return text.split(re).map((part, i) => (i % 2 ? h("span", { class: "colname", text: part }) : part)).filter((x) => x !== "");
  };

  // readBacks are the block read-backs drawn (blockReadBack), each with
  // the keys it reads: a change to one asks it again. A widget watching
  // another field's value (api.watch) is one too.
  let readBacks = [];

  // blockReadBack is a block's read-back over several fields (a layout
  // item read_back: lapse.go's, surrender.go's): the words of its key's
  // describer for the values of its fields, by key, asked when drawn and,
  // debounced, after a change to any of them; each loader error under the
  // field it names (its key), the others under the words. A formula
  // (it.formula: a browser formula, editor("formula:" + name)(ctx)
  // returning a formula block with update()) is drawn above the words and
  // computed again with them; the keys it.also names, while the file sets
  // them, under the words (Also set in the file).
  function blockReadBack(it) {
    // Every product: read-backs are per product (SN2b §2.2), said once:
    // a group's formula line (an asset class's, words per class) is not
    // drawn (SN3a §2.3).
    if (sensEvery) return it.kind === "formula" ? null : perProduct(it.key);
    const keys = new Set(it.fields || []);
    // A formula line (it.kind formula: an asset class's) is the kit's
    // formula at the end of its group, its words the describer's too.
    const el = it.kind === "formula" ? h("div", { class: "formula pending", "data-formula-for": it.key, id: "formula-" + it.key.replace(/\W+/g, "-") })
      : h("div", { class: "readback block-readback pending", "data-readback-for": it.key, id: "readback-" + it.key });
    const make = it.formula && editor("formula:" + it.formula);
    const formula = make ? make({ ...o.ctx, values, product: o.product, form: drawing.form, fields: [...keys] }) : null;
    // An extra (it.extra: editor("extra:" + name)(ctx) returning {el,
    // context}) is drawn above the words; its context() is more of the
    // page's (what the in-force file holds), sent with the block's values,
    // and ctx.again() asks the words again when it changes.
    const makeExtra = it.extra && editor("extra:" + it.extra);
    const extra = makeExtra ? makeExtra({ ...o.ctx, values, product: o.product, form: drawing.form, fields: [...keys], again: () => soon() }) : null;
    // The keys the block does not draw, while the file sets them.
    // (Not on a sensitivity's page: those keys are the base file's, P10.)
    const also = sensDoc ? [] : (it.also || []).filter((k) => byKey[k] && takes(byKey[k]));
    const foot = also.length ? alsoSet({ value: Object.fromEntries(also.map((k) => [k, values[k] ?? null])), drawn: new Set(), schema: also.map((k) => byKey[k]),
      advanced: o.advanced, product: o.product }) : null;
    let timer = null;
    // asked counts the questions sent: an answer to an older one, come
    // back after a newer was sent, is dropped (the newer one's words win).
    let asked = 0;
    const ask = async () => {
      const n = ++asked;
      const value = { ...Object.fromEntries([...keys].filter((k) => byKey[k] && takes(byKey[k])).map((k) => [k, applied(k)])), ...(extra && extra.context ? extra.context() : {}) };
      // The document and line: a rates table's file and the line's records
      // (an asset class's page: the class, its holdings file).
      const r = await server.describeBlock(o.product, it.key, value, o.ctx && o.ctx.docPath, o.ctx && o.ctx.line, o.ctx && o.ctx.assetClass).catch(() => null);
      if (n !== asked || !r || !el.isConnected) return;
      if (root) root.querySelectorAll("[data-block-err]").forEach((e) => e.remove());
      const loose = [];
      for (const e of r.errors || []) {
        const box = e.key && keys.has(e.key) && root ? root.querySelector(`[id="field-${CSS.escape(e.key)}"]`) : null;
        // A table file's row that already says why it can't be read says
        // it once; a kit row's error is under its label.
        if (box && box.querySelector("[data-table-err]")) continue;
        const row = box && (box.classList.contains("krow") ? box.querySelector(":scope > .lbl") : box.querySelector(":scope > .control"));
        if (row) row.append(h("div", { class: "errtext", "data-readback-err": "", "data-block-err": "", text: e.message }));
        else loose.push(e.message);
      }
      // Words in runs, some bold (an asset class's), else the text with
      // its column names marked.
      const said = r.words && r.words.length ? r.words.map((p) => (p.bold ? h("b", { text: p.text }) : p.text)) : named(r.text || "", r.names);
      // (A formula's words are one run of text: the kit's formula box lays
      // out its children as lines.)
      fill(el, ...(it.kind === "formula" ? [h("span", { "data-formula-words": "" }, ...said)] : said), ...loose.map((m) => h("div", { class: "errtext", "data-readback-err": "", text: m })));
      el.classList.toggle("pending", !r.text);
      // A formula line with no words (a method not set) is not drawn.
      if (it.kind === "formula") el.hidden = !r.text;
    };
    const soon = () => { if (formula) formula.update(); clearTimeout(timer); timer = setTimeout(ask, 150); };
    readBacks.push({ keys, soon, el });
    setTimeout(ask, 0);
    const end = formula || extra ? h("div", { class: "block-end" }, formula, extra ? extra.el : null, el) : el;
    return foot ? [end, foot] : end;
  }

  // drawnBy are the fields a drawn widget draws besides its own (layout
  // draws), not drawn on their own; none while searching.
  // A chunk's widgets count too (a paired input under a switch draws its
  // maximum, placed beside the switch).
  const drawsOf = (items) => (items || []).flatMap((it) => (it.kind === "feature" ? drawsOf(it.items || []) : it.kind === "field" && it.draws && byKey[it.key] && byKey[it.key].widget ? it.draws : []));
  const drawnBy = (items) => new Set(o.match ? [] : drawsOf(items));

  // ---- Sensitivity mode (SN2a) ----

  // sensEvery: an every-product sensitivity's page (not a template).
  const sensEvery = !!(o.allLines && o.ctx && o.ctx.sensitivity);
  // perProduct is an every-product page's read-back: the words are each
  // product's (SN2b §2.2), with the page's way to a product's page
  // (o.ctx.perProduct).
  // (An every-portfolio stress's: per portfolio, o.ctx.perWords.)
  const perProduct = (key) => h("div", { class: "readback muted", "data-readback-for": key, "data-per-product": "" },
    (o.ctx && o.ctx.perWords) || "Read-backs are per product: open a product", o.ctx && o.ctx.perProduct ? [" ", o.ctx.perProduct()] : ".");
  // applied is a key's value with the sensitivity's operator applied (one
  // product's read-back describes the base with the sensitivity applied,
  // SN2b §2.2): each number of the value scaled or added to.
  // classBase is, on a stress over one portfolio (o.byClass), the value
  // of the class a read-back's words read (o.ctx.assetClass), else
  // undefined: what the class runs where the stress does not change it.
  const classBase = (k) => {
    const c = o.byClass && o.byClass[k] && o.ctx && o.ctx.assetClass;
    const b = c ? (o.byClass[k].by_class || []).find((x) => x.class === c) : null;
    return b ? b.value ?? null : undefined;
  };
  const applied = (k) => {
    let x = values[k] ?? null;
    const op = sensDoc && overrides.has(k) ? ops[k] : null;
    if (!op) return sensDoc && !overrides.has(k) && classBase(k) !== undefined ? classBase(k) : x;
    // The operator applies to the base's value (its default when the base
    // sets none: a scale's 1, an addition's 0).
    const f = byKey[k];
    x = classBase(k) !== undefined ? classBase(k) : baseOf(k);
    if ((x === null || x === undefined) && f && f.kind === "v_number" && f.rules !== "holdings" && f.blank_default && !f.blank_default.from && blankNumber(f) === null) return x ?? null; // blank in words: not changed
    if (x === null || x === undefined) x = f ? (isVarying(f) ? one(defaultFor(f)) : f.default) ?? null : null;
    if (x === null || x === undefined) x = op.op === "times" ? 1 : 0;
    if (f && isVarying(f) && !Array.isArray(x)) x = flat(x);
    const one1 = (n) => (typeof n === "number" ? (op.op === "times" ? n * op.operand : n + op.operand) : n);
    const each = (v) => (Array.isArray(v) ? v.map((r) => (r && typeof r === "object" && !Array.isArray(r) && "when" in r ? { ...r, value: each(r.raw == null ? r.value ?? blankNumber(f) : r.value) } : each(r))) : one1(v));
    return each(x);
  };
  // partSens is the sensitivity state of one part of a field its widget
  // draws whole (a crediting block's rates, a choice in it; kit.js
  // sourceField's, ui.js segmented's), on one product: on Base while the
  // part is the base's (bx, its words text), until Value is picked or it
  // is changed; Base sets the part back to the base's (set). id names the
  // part on the page (the field's key and the part's label). Null on every
  // product (its block is on Base whole, sensBaseRow) and out of it.
  const openParts = new Set();
  // A row's Base pick copies a value into a larger field. Keep the
  // comparison point across section changes until the save succeeds.
  const partKeys = new Set();
  // The fields of a list's items the sensitivity's file gives (heldItems:
  // list, item's name, fields; list_changes.go) are its own even while they
  // match the base: not on Base until Base is picked, which releases them
  // (releasedItems, sent with the save). A block with no name is "".
  let heldItems = clone(o.heldItems || {});
  let wholeParts = new Set(o.wholeParts || []);
  // leftParts are the settings the file as saved leaves to each product, by
  // key, until the key is edited (leftAt: its edits then): a save clears a
  // scale and a spread beside the tenor typed.
  let leftParts = {}, leftAt = {};
  const readLeft = (merged) => { leftParts = Object.fromEntries((merged || []).map((p) => [p.key, p.left || []])); leftAt = { ...edits }; };
  readLeft(o.mergedParts);
  let releasedItems = {}, keptItems = {};
  // partOf is a part's item and field (dotted): riders[2].claim_rate,
  // sg.<name>.to_age, a block's own roll_up.rate.
  const partOf = (key, id) => {
    const v = values[key];
    if (Array.isArray(v)) {
      const m = /\[(\d+)\]\.?(.*)$/.exec(id.startsWith(key) ? id.slice(key.length) : "");
      if (m) return { name: String((v[Number(m[1])] || {}).name ?? ""), field: m[2] };
      const it = v.filter((x) => x && id.startsWith("sg." + x.name + ".")).sort((x, y) => y.name.length - x.name.length)[0];
      return it ? { name: it.name, field: id.slice(it.name.length + 4) } : null;
    }
    return { name: "", field: id.startsWith(key + ".") ? id.slice(key.length + 1) : id.replace(/^item\./, "") };
  };
  const inside = (field, of) => field === of || field.startsWith(of + ".");
  // heldIn are the held fields of a part (or that it is in), those released
  // left out; a rule list's with its rules still held.
  const heldIn = (key, id) => {
    const p = (heldItems[key] || releasedItems[key]) && partOf(key, id);
    if (!p) return [];
    const gone = (releasedItems[key] || {})[p.name] || {};
    return ((heldItems[key] || {})[p.name] || []).filter((x) => inside(x.field, p.field) || inside(p.field, x.field))
      .filter((x) => !Object.keys(gone).some((f) => inside(x.field, f) && !gone[f].length))
      .map((x) => (x.rules ? { ...x, rules: x.rules.filter((r) => !(gone[x.field] || []).includes(r.id)) } : x))
      .filter((x) => !x.rules || x.rules.length);
  };
  const noteItem = (into, key, name, field, ids) => { const at = ((into[key] = into[key] || {})[name] = into[key][name] || {}); at[field] = ids.length && (!at[field] || at[field].length) ? [...new Set([...(at[field] || []), ...ids])] : []; };
  // (Base picked in a list the file holds whole is said too: the save then
  // writes the list as its changes, though its value may not move.)
  const release = (key, id) => { const p = partOf(key, id); if (p && copiedLists.has(key)) noteItem(releasedItems, key, p.name, p.field, []); if (p) for (const x of heldIn(key, id)) noteItem(releasedItems, key, p.name, inside(x.field, p.field) ? x.field : p.field, []); };
  // heldRow are the held rules of a part's row (dim; k null for Any other);
  // a part held as one value holds every row. No dim: the rule for every
  // other record alone.
  const rowRule = (r, dim, k) => (dim === null ? r.id === REST_RULE : k === null ? !(dim in r.when) : [].concat(r.when[dim] ?? []).map(String).includes(String(k)));
  const heldRow = (key, id, dim, k) => heldIn(key, id).flatMap((x) => (x.rules || []).filter((r) => rowRule(r, dim, k)).map((r) => ({ field: x.field, id: r.id })));
  const releaseRow = (key, id, dim, k) => { const p = partOf(key, id); if (p && copiedLists.has(key)) noteItem(releasedItems, key, p.name, p.field, []); if (p) for (const r of heldRow(key, id, dim, k)) noteItem(releasedItems, key, p.name, r.field, [r.id]); };
  // A rule of a varied field the sensitivity holds of its own is its own
  // too while the product says the same: not on Base until Base is picked
  // for it. A row's rules are those with its value of the field the rows
  // vary by (dim; key null for the rest).
  const heldRules = clone(o.heldRules || {});
  const releasedRules = {};
  const rulesHeld = (k) => (heldRules[k] || []).filter((r) => !(releasedRules[k] || []).includes(r.id));
  const releaseRules = (k, rules = rulesHeld(k)) => { if (rules.length) releasedRules[k] = [...(releasedRules[k] || []), ...rules.map((r) => r.id)]; };
  const rowRules = (k, dim, key) => rulesHeld(k).filter(({ when }) => (key === null ? !(dim in when) : [].concat(when[dim] ?? []).map(String).includes(String(key))));
  // Any other put on Default is the sensitivity's own rule for every other
  // record ("{}": no condition), though the product is blank or at the
  // default now (sent with the save, kept).
  const REST_RULE = "{}";
  const keptRest = new Set();
  const keepRest = (k, on) => { if (!on) return void keptRest.delete(k); keptRest.add(k); if (releasedRules[k]) releasedRules[k] = releasedRules[k].filter((id) => id !== REST_RULE); };
  const rulesOf = (k) => ({
    own: (dim, key) => key === null && keptRest.has(k) || rowRules(k, dim, key).length > 0,
    release: (dim, key) => { if (key === null) keepRest(k, false); releaseRules(k, rowRules(k, dim, key)); },
    // keep: Any other is on Default (on), or holds a value or its base's.
    // was: it was blank, so a blank rule the file holds for it goes too.
    keep: (on, was) => { keepRest(k, on); if (!on && was) releaseRules(k, rulesHeld(k).filter((r) => r.id === REST_RULE)); },
    // single: the field takes one value again, so Any other is no rule.
    single: (dim) => { keepRest(k, false); releaseRules(k, rowRules(k, dim, null)); },
  });
  // copiedLists are the lists (commissions, riders, ...) the sensitivity's
  // file holds whole (it adds, removes or renames an item, or an earlier
  // version wrote it): a copy the product's later changes do not reach, so
  // no part of one is on Base, though it is the product's now. A part put
  // back to Base (basedParts) takes the product's value, and is the copy's
  // again once saved; the list is on Base when all of it is the product's.
  const copiedLists = new Set();
  const basedParts = new Set();
  const markCopied = (k) => { if (byKey[k] && byKey[k].kind === "v_item_list") copiedLists.add(k); };
  if (o.baseValues && !o.allLines) for (const k of overrides || []) if (!heldItems[k]) markCopied(k);
  // rebase is a key put back to Base whole.
  const rebase = (k) => { edits[k] = (edits[k] || 0) + 1; keptRest.delete(k); releaseRules(k); copiedLists.delete(k); delete keptItems[k];
    for (const [name, fields] of Object.entries(heldItems[k] || {})) for (const x of fields) noteItem(releasedItems, k, name, x.field, []); };
  // keptParts are the parts of a list's items whose Any other was put on
  // Default: the item's own before the save too (keptItems, sent with it).
  const keptParts = new Set();
  const keepPart = (key, id, on) => {
    keptParts[on ? "add" : "delete"](key + ":" + id);
    const p = partOf(key, id);
    if (!p) return;
    if (on) noteItem(keptItems, key, p.name, p.field, [REST_RULE]);
    else if ((keptItems[key] || {})[p.name]) delete keptItems[key][p.name][p.field];
  };
  // goesWith is what a part put on Base takes with it (an item's field's
  // held_with: a commission's rate and what it is charged on, a cap and the
  // strategy's term), as the save lets go of them (yamlx.HoldItemKeys): a
  // number's keys that are not the base's, with every number given for them; a
  // key's numbers, all when the key was not the base's, else those equal to
  // it; and so on from each number of the sensitivity's own that goes. A key
  // held at the base's value goes once no number of its own is left. along are
  // the names of those that lose a value, for the question asked first,
  // whichever of them is picked. A value of several inputs (a rate: its
  // tenor, scale and spread) names those of its parts it drops. also ({name,
  // takes(k)}) is a choice that several of the item's keys make: its name, and
  // the keys it puts back. Null for a part that has none.
  const goesWith = (key, id, also) => {
    const p = partOf(key, id), f = byKey[key], v = values[key], b = baseOf(key);
    const byName = (list) => (Array.isArray(list) ? list.find((x) => x && x.name === p.name) : list);
    const it = p && byName(v), bIt = p && byName(b);
    const field = p && (f.item || []).find((g) => inside(p.field, g.key));
    if (!field && !also || !it || !bIt || typeof it !== "object") return null;
    const at = id.slice(0, id.length - p.field.length);
    const theirs = (k) => same(it[k] ?? null, bIt[k] ?? null);
    const own = (k) => !theirs(k) || heldIn(key, at + k).length > 0;
    const keysOf = (k) => f.item.find((g) => g.key === k)?.held_with || [];
    const numbers = (k) => f.item.filter((g) => (g.held_with || []).includes(k)).map((g) => g.key);
    const back = new Set();
    const follow = (k, picked) => {
      if (picked || own(k)) for (const s of keysOf(k)) if (!theirs(s)) add(s);
      for (const n of numbers(k)) if (!theirs(k) || theirs(n)) add(n);
    };
    const add = (k) => { if (!back.has(k)) { back.add(k); follow(k, false); } };
    const start = field ? field.key : "";
    if (field) follow(start, true);
    if (also) for (const g of f.item) if (also.takes(g.key) && own(g.key)) add(g.key);
    const whole = p.field === start || !!also && also.takes(start);
    const gone = (k) => back.has(k) || k === start && whole;
    for (const s of new Set([start, ...back].flatMap(keysOf))) if (own(s) && numbers(s).every((n) => gone(n) || !own(n))) back.add(s);
    const parts = field && whole ? droppedParts(it[start], bIt[start]).filter((k) => start + "." + k !== p.field).map(partWord) : [];
    const along = [...parts, ...f.item.filter((g) => back.has(g.key) && g.key !== start && !theirs(g.key)).map((g) => fieldName(g, o.product))];
    return { p, start, name: also?.name || fieldName(field, o.product), at, byName, bIt, back, along };
  };
  // letGoOf puts back what goes with a part put on Base (goesWith), each on
  // Base on the page at once. Told before the part changes; the function it
  // gives does it after: true when a value moved.
  const letGoOf = (key, id, also) => {
    const w = goesWith(key, id, also);
    if (!w) return () => false;
    const { p, start, at, byName, bIt, back } = w;
    return () => {
      const now = byName(values[key]);
      let moved = false;
      for (const k of back) {
        if (k !== start) {
          if (!same(now[k] ?? null, bIt[k] ?? null)) { moved = true; if (bIt[k] === undefined) delete now[k]; else now[k] = clone(bIt[k]); }
          keepPart(key, at + k, false);
          basedParts.add(key + ":" + at + k);
        }
        noteItem(releasedItems, key, p.name, k, []);
        openParts.delete(key + ":" + at + k);
      }
      return moved;
    };
  };
  const partSens = (key) => (id, bx, x, setPart, text, also) => {
    partKeys.add(key);
    const pid = key + ":" + id;
    const copied = (at) => copiedLists.has(key) && !basedParts.has(pid) && !basedParts.has(at);
    const rowAt = (dim, k) => pid + ":" + dim + ":" + k;
    const back = () => { keepPart(key, id, false); release(key, id); basedParts.add(pid); openParts.delete(pid); const after = letGoOf(key, id, also); setPart(clone(bx ?? null)); if (after()) redraw(); };
    const atBase = same(x ?? null, bx ?? null) && !openParts.has(pid) && !heldIn(key, id).length && !copied(pid);
    const words = text !== undefined ? text : bx === null || bx === undefined ? "" : typeof bx === "number" ? String(bx) : typeof bx === "string" ? bx : "";
    return {
      // opened: Value was picked on the base's own value, nothing typed yet.
      state: atBase ? "base" : "", opened: !atBase && openParts.has(pid) && same(x ?? null, bx ?? null), base: words, baseTitle: sourceOf(byKey[key] || {}) ? "from " + sourceOf(byKey[key]) : "", canScale: false, canAdd: false, every: false,
      // As a field's (the varied input's rows read them).
      baseValue: bx, baseSet: bx !== null && bx !== undefined, rules: {
        own: (dim, k) => k === null && keptParts.has(pid) || copied(rowAt(dim, k)) || heldRow(key, id, dim, k).length > 0 || heldIn(key, id).some((x) => !x.rules) && !basedParts.has(rowAt(dim, k)),
        release: (dim, k) => { if (k === null) keepPart(key, id, false); releaseRow(key, id, dim, k); basedParts.add(rowAt(dim, k)); },
        keep: (on, was) => { keepPart(key, id, on); if (!on && was) releaseRow(key, id, null, null); },
        single: () => keepPart(key, id, false),
      }, unset: back,
      same: (t) => typeof bx === "number" && num(t) === bx,
      lose: !same(x ?? null, bx ?? null),
      get along() { return goesWith(key, id, also)?.along || []; },
      // asked: the control asked already (kit.js sourceField); a choice's
      // asks here when another input goes back with it.
      pick: async (v, asked) => {
        if (v === "base") {
          const w = asked ? null : goesWith(key, id, also);
          if (w && w.along.length && !(await revertAsked(w.name, w.along))) return redraw();
          back();
        } else if (v === "value") { openParts.add(pid); }
        else if (v === "default") { openParts.add(pid); setPart(null); }
        redraw();
      },
    };
  };
  // sensCtx is a field's sensitivity state as its widget is given it
  // (ctx): its own (sensFor), its parts' (partSens) and the base's value
  // (baseOf), on one product. sens: the field's state, when read already.
  const sensCtx = (f, sens = sensOn(f) ? sensFor(f) : null) => ({
    sensitivity: sens, sensPart: sensDoc && !every ? partSens(f.key) : null, sensBase: sensDoc && !every ? baseOf(f.key) : undefined,
  });
  const appliedAll = () => Object.fromEntries(Object.keys(values).map((k) => [k, applied(k)]));

  // sensOn: a field drawn as the standard field in sensitivity mode (its
  // kind's; its widget, when it has one, is given the state: ctx).
  const sensOn = (f) => sensDoc && SENS_KINDS.has(f.kind);
  // sensFeature: a feature whose switch is Base · On · Off.
  const sensFeature = (ft) => sensDoc && featureFields(ft.name).length > 0;
  const every = !!o.allLines;
  // startsEmpty: a block whose settings are set one by one on every product
  // (parts) starts with nothing filled in, what is not typed being each
  // product's own.
  const startsEmpty = (f) => sensDoc && every && !o.template && f.parts;
  const baseOf = (k) => (every || !o.baseValues ? null : o.baseValues[k] ?? null);
  // ownWord is the base's words where the products differ, read from
  // what the base is told (an every-portfolio stress's own is by
  // portfolio: each portfolio's own); spread is a key whose base differs
  // class by class on one portfolio (o.byClass, SN3a), its words each
  // class's own. The field's state carries it (sensFor's ownWord).
  const ownWord = Object.values(o.own || {}).some((x) => x && x.by_portfolio) ? "each portfolio's own" : "each product's own";
  const spread = (k) => (!every && o.byClass && o.byClass[k] && !o.byClass[k].same ? o.byClass[k] : null);
  // scalable: a number Scale and Add apply to (P8). A file whose loader
  // applies an operator to nothing but a value the base sets (o.opNeedsBase:
  // a financials override, a stress, a strategy variant; not a liability
  // file, whose blank runs as its default) offers neither where its base
  // sets none (on one portfolio, unless its classes each set their own,
  // every one of them).
  // A liability list, or a number marked operator_base, has no default to
  // apply to: neither is offered where the base (every product's, for
  // every product) gives none or an empty one
  // (listUnset; noList: no rule of a value holds a list with entries,
  // or a source of one, a table or a column: its raw).
  const noList = (v) => v === null || v === undefined || (Array.isArray(v) ? v.every(noList) : typeof v === "object" && "value" in v && !v.raw && noList(v.value));
  const listUnset = (f) => !o.opNeedsBase && (f.operator_base || /vector/.test(f.kind)) && (every ? !!((o.own || {})[f.key] || {}).unset : !sourceOf(f) || noList(baseOf(f.key)));
  const scalable = (f) => !!f.operator && !listUnset(f) && !(o.opNeedsBase && !every && (baseOf(f.key) === null || baseOf(f.key) === undefined) && !(spread(f.key) && byOf(spread(f.key)).every((b) => b.value !== null && b.value !== undefined)));
  // classWords are, on one portfolio's stress, the classes' one value of
  // a key in the server's words ("0.1%"), "" when they say none.
  const classWords = (k) => { const b = !every && o.byClass && o.byClass[k]; return b && b.same && b.text && b.text !== "none" ? b.text : ""; };
  // byOf is a base's list of products (or classes, by portfolio).
  const byOf = (x) => (x && (x.by_product || x.by_portfolio || x.by_class)) || [];
  // listed is each product's words, at most eight ("fda 6% · ul 4% · and
  // 3 more"); an asset class's, its portfolio and name.
  const listed = (by, word) => {
    const xs = (by || []).map((b) => `${b.line || [b.portfolio, b.class].filter(Boolean).join(" ")} ${word(b)}`);
    return xs.slice(0, 8).join(" · ") + (xs.length > 8 ? ` · and ${xs.length - 8} more` : "");
  };
  // baseNumber is a base's one number (a list's one year), else undefined.
  const baseNumber = (f) => {
    let b = baseOf(f.key);
    if (isVarying(f)) b = one(b);
    if (Array.isArray(b) && b.length === 1) b = b[0];
    return typeof b === "number" ? b : undefined;
  };
  // blankWords are a blank field's words as the product page says them
  // ("blank — runs as 1", or its blank meaning); "" for none.
  const blankWords = (f) => (f.blank_default ? "blank — runs as " + f.blank_default.value : f.blank ? blankShort(f.blank) : "");
  // sensFor is a field's sensitivity state (kit.js sourceField), read as
  // the field is drawn.
  function sensFor(f) {
    const k = f.key;
    const own = every ? (o.own || {})[k] : null;
    const identity = (op) => op && ((op.op === "times" && op.operand === 1) || (op.op === "plus" && op.operand === 0));
    return {
      get state() {
        if (pendingValue.has(k)) return "value";
        if (!overrides.has(k)) return "base";
        return ops[k] ? (ops[k].op === "times" ? "scale" : "add") : "";
      },
      // Every product: the one value when they agree, else each
      // product's own, listed in the tooltip (the server's words). One
      // product: the field's own text at rest, its file in the tooltip.
      // (One product: a key no file of the chain sets is the default,
      // said as the product page says a blank: "blank — runs as 1".)
      // Every product agreeing on a blank (the server's "none") reads the
      // field's blank as the product page does too.
      base: every ? (own && own.same ? (own.text && own.text !== "none" ? own.text : blankWords(f) || "none") : ownWord)
        : spread(k) ? "each class's own" : classWords(k) || (!sourceOf(f) ? blankWords(f) : ""),
      ownWord: every ? ownWord : spread(k) ? "each class's own" : undefined,
      // baseSet: one product's base chain sets the key (else its base is
      // the blank, and a varied field's rows fall back to it: varies.js).
      baseSet: !every && !!sourceOf(f),
      baseTitle: every ? (own && !own.same ? listed(byOf(own), (b) => b.text) : "") : spread(k) ? listed(byOf(spread(k)), (b) => b.text) : sourceOf(f) ? "from " + sourceOf(f) : "",
      canScale: scalable(f), canAdd: scalable(f), every,
      // The base's value as the page holds it (one product): a varied
      // field's rows start from its rules (varies.js).
      get baseValue() { return baseOf(k); },
      // Every product's value when they agree (a choice's Base words: its
      // option's label, never the engine's value).
      ownValue: own && own.same ? own.value : undefined,
      get operand() { return ops[k] ? String(ops[k].operand) : undefined; },
      get result() { return results[k] || ""; },
      same: (t) => {
        const b = baseNumber(f);
        const x = num(t);
        return !every && b !== undefined && x !== null && !Number.isNaN(x) && Math.abs(x - b) < 1e-12;
      },
      get lose() {
        if (!overrides.has(k) || blanked.has(k)) return false;
        if (ops[k]) return !identity(ops[k]);
        return every || !same(values[k], baseOf(k));
      },
      pick: (v) => sensPick(f, v),
      // unset: the field is the base's again, with no redraw (a varied
      // field's rows, none typed: varies.js). It changes the page where the
      // sensitivity set the field, as a Base pick does (sensPick).
      rules: rulesOf(k),
      unset: () => { const wasSet = overrides.has(k); rebase(k); droppedHeld.delete(k); overrides.delete(k); delete ops[k]; blanked.delete(k); pendingValue.delete(k); openTables.delete(k); values[k] = clone(baseOf(k)); syncReplaced(); if (wasSet) o.onDirty && o.onDirty(); },
      operandSet: (x) => { if (!ops[k]) return; ops[k].operand = x === null ? (ops[k].op === "times" ? 1 : 0) : x; changed(f); },
      ask: async (op, x) => {
        const r = await server.sensitivityResult({ key: k, op, operand: x, base: baseOf(k), every, path: every ? o.path : "" }).catch(() => null);
        if (r && r.text && ops[k] && ops[k].operand === x) results[k] = r.text;
        return r ? r.text : null;
      },
    };
  }
  // sensPick applies a pick from a field's sensitivity head (Base, Scale,
  // Add, Value from those, Default).
  function sensPick(f, v) {
    o.drafts?.discard(f.key);
    const k = f.key;
    droppedHeld.delete(k);
    const base = clone(baseOf(k));
    // The page is changed only by Default or by leaving what the
    // sensitivity set: Base, Scale at 1, Add at 0 and a Value not typed
    // write nothing.
    const wasSet = overrides.has(k), previous = values[k];
    // ownBlank: the sensitivity's own blank (Default, or key: ~ in its file).
    const ownBlank = wasSet && blanked.has(k) && !ops[k];
    pendingValue.delete(k);
    if (v !== "default") blanked.delete(k);
    if (v !== "value") rebase(k);
    if (v === "base") {
      dropTables(k);
      overrides.delete(k); delete ops[k]; openTables.delete(k); assign(k, base);
    } else if (v === "scale" || v === "add") {
      overrides.add(k); ops[k] = { op: v === "scale" ? "times" : "plus", operand: v === "scale" ? 1 : 0 }; values[k] = base;
    } else if (v === "default") {
      overrides.add(k); delete ops[k]; blanked.add(k); values[k] = null;
      strategyChoice(k, previous);
    } else if (v === "value") {
      delete ops[k];
      // One product: the base's value to start from, when it is one;
      // else (every product, or rules, a list or a table) an empty box.
      if (!every && baseNumber(f) !== undefined) { overrides.add(k); values[k] = base; }
      else if (!every && (f.kind === "choice" || f.kind === "v_choice") && base != null) { overrides.add(k); values[k] = base; }
      else {
        // An own blank stays one until something is typed: the box is as
        // empty as it was, so the run is not to go back to the base's.
        if (ownBlank) blanked.add(k); else overrides.delete(k);
        pendingValue.add(k); values[k] = null;
      }
    }
    syncReplaced();
    if (v === "default" || wasSet) o.onDirty && o.onDirty();
    redraw();
  }
  // syncDropped takes out of the file a field whose choice no longer takes
  // it (depends_on.drop: the loader refuses the field set beside that
  // choice, a deficit rate with charges waived): a value of the file's own
  // is removed, an inherited one written as none (key: ~), so the file
  // loads and runs what the page shows. Back on the choice in this
  // session, with the field as syncDropped left it, what it held returns.
  // Called on each change the user makes, as syncReplaced; never on
  // opening a page.
  function syncDropped() {
    for (const g of fields) {
      if (!g.depends_on || !g.depends_on.drop || !takes(g)) continue;
      const k = g.key;
      const inherited = !!overrides && baseOf(k) != null;
      // left: the field as syncDropped leaves it.
      const left = values[k] == null && !ops[k] && (!overrides || (inherited ? overrides.has(k) && blanked.has(k) : !overrides.has(k)));
      if (!depOK(g)) {
        if (left) continue;
        if (!droppedHeld.has(k)) droppedHeld.set(k, { value: clone(values[k]), own: !!overrides && overrides.has(k), blank: blanked.has(k), op: ops[k] ? { ...ops[k] } : null });
        o.drafts?.discard(k);
        delete ops[k]; pendingValue.delete(k); openTables.delete(k); values[k] = null;
        if (!overrides) continue;
        if (inherited) { overrides.add(k); blanked.add(k); } else { overrides.delete(k); blanked.delete(k); }
      } else if (droppedHeld.has(k)) {
        const was = droppedHeld.get(k);
        droppedHeld.delete(k);
        if (!left) continue;
        values[k] = clone(was.value);
        if (!overrides) continue;
        if (was.own) overrides.add(k); else overrides.delete(k);
        if (was.blank) blanked.add(k); else blanked.delete(k);
        if (was.op) ops[k] = was.op;
      }
    }
  }
  // syncReplaced keeps, in a sensitivity, each key a field stands in place
  // of (f.replaces: the single premium load, while a load split at target
  // is the sensitivity's own) blank while one of its stand-ins holds a
  // value of the sensitivity's own (key: ~, where the base sets it, or on
  // every product), and puts it back as it was once none does. Only a key
  // blanked so (byStandIn: here, or in the file beside a stand-in of its
  // own) is put back: a Default picked on the key itself stays. Called on
  // each change the user makes, never on opening a page: a file is drawn
  // as it is.
  const standIns = new Set(fields.filter((g) => g.replaces && byKey[g.replaces]).map((g) => g.replaces));
  const ownValue = (g) => overrides && overrides.has(g.key) && !blanked.has(g.key) && values[g.key] != null;
  // standing: a stand-in for r holds a value of its own, or Default on
  // some of them but not all (Default on every one is the file's Off).
  // standing: a stand-in for r holds a value of its own or Default (each
  // part blank is still the split, r replaced); a stand-in switched Off is
  // neither (none, not blanked).
  const standing = (r) => fields.some((g) => g.replaces === r && (ownValue(g) || (overrides.has(g.key) && blanked.has(g.key))));
  const allDefault = (r) => fields.filter((g) => g.replaces === r).every((g) => overrides.has(g.key) && blanked.has(g.key));
  const byStandIn = new Map();
  function syncReplaced() {
    syncDropped();
    if (!sensDoc) return;
    for (const r of standIns) {
      const off = overrides.has(r) && blanked.has(r);
      // (Where the base sets r, or this sensitivity does: its own value is
      // kept, to come back exactly.)
      // (Default on every stand-in writes r ~ even where nothing sets it:
      // the file then tells Default on each part from the switch's Off.)
      if (standing(r) && !off && (every || sourceOf(byKey[r]) || overrides.has(r) || allDefault(r))) {
        byStandIn.set(r, { over: overrides.has(r), value: clone(values[r]), op: ops[r] ? { ...ops[r] } : null });
        overrides.add(r); delete ops[r]; pendingValue.delete(r); blanked.add(r); values[r] = null;
      } else if (!standing(r) && off && byStandIn.has(r)) {
        const was = byStandIn.get(r);
        byStandIn.delete(r);
        blanked.delete(r);
        if (was && was.over) { values[r] = was.value; if (was.op) ops[r] = was.op; }
        else { overrides.delete(r); delete ops[r]; values[r] = clone(baseOf(r)); }
      }
    }
  }
  // One portfolio's stress: a class key the stress does not set holds the
  // base's (its classes' one value, SN1b §3.1), as a product's override
  // holds its chain's: the field on Base shows it.
  if (sensDoc && !every && o.byClass && o.baseValues) {
    for (const k of Object.keys(o.byClass)) if (!overrides.has(k) && values[k] == null && o.baseValues[k] != null) values[k] = clone(o.baseValues[k]);
  }
  // A key the file already sets to none (key: ~) is on Default, blanked
  // on purpose: tinted, and sent as blanked on every save so an edit
  // elsewhere keeps it (SN1a §1.1).
  if (sensDoc) {
    for (const k of overrides) {
      const v = values[k];
      if (ops[k] || !byKey[k] || !(v === null || v === undefined || (isVarying(byKey[k]) && Array.isArray(v) && one(v) === null))) continue;
      blanked.add(k);
      if (sensOn(byKey[k])) values[k] = null;
    }
  }
  // A file's split with every part ~ and the key it stands in for not ~ is
  // the switch's Off (the key the base's again): its parts are none, not
  // Default. With the key ~ too it is Default on each part, the key
  // replaced: blanked for its stand-ins.
  if (sensDoc) for (const r of standIns) {
    const gs = fields.filter((g) => g.replaces === r);
    if (!(overrides.has(r) && blanked.has(r)) && gs.every((g) => overrides.has(g.key) && blanked.has(g.key))) for (const g of gs) blanked.delete(g.key);
    if (overrides.has(r) && blanked.has(r) && standing(r)) byStandIn.set(r, null);
  }

  // switchSens is a feature's sensitivity switch (kit.js sensSwitch):
  // Base while the sensitivity sets none of its keys. The effective
  // state (on) and visibility of the source rows (drawn) can differ.
  function switchSens(ft) {
    const fs = featureFields(ft.name);
    const set = fs.some((f) => overrides.has(f.key) || (f.max && overrides.has(f.max)));
    // Every product, On with nothing typed (pickedOn): its rows drawn, each
    // on Base; nothing written but the switch where the base has it off
    // (P6, P7; SN2a's open defect 3).
    const state = !set ? (pickedOn.has(ft.name) ? "on" : "base") : featureOn(ft) ? "on" : "off";
    // (One portfolio's stress: its classes' states, o.ownOn, SN3a.)
    const oo = every || o.byClass ? (o.ownOn || {})[ft.name] : null;
    const baseOn = every || oo ? !!(oo && (oo.on || !oo.same)) : (o.baseOn || []).includes(ft.name);
    const n = byOf(oo).filter((b) => b.on).length;
    const base = o.template ? "each product's own" : every || oo ? (!oo ? "off" : oo.same ? (oo.on ? "on" : "off") : `on for ${n} of ${byOf(oo).length}`) : baseOn ? "on" : "off";
    const on = state === "base" ? baseOn : state === "on";
    // The shared Off and Default on every MVA row write the same nulls.
    // Keep each product's source accessible even when none has an MVA.
    const showDefaults = sensEvery && ft.name === "mva" && state === "off";
    return {
      state, base, on, drawn: on || showDefaults,
      title: oo && !oo.same ? listed(byOf(oo), (b) => (b.on ? "on" : "off")) : "",
      // A feature a sensitivity cannot switch off where the base has it on
      // (ft.keeps_on: an asset class's balloon extension): Off not offered.
      noOff: ft.keeps_on && baseOn && state !== "off" ? ft.keeps_on : "",
      pick: async (v) => {
        if (v === state) return;
        pickedOn.delete(ft.name);
        // On again after Off on this page: the sensitivity's own as it was.
        if (v === "on" && offHeld(ft)) return toggleFeature(ft, true);
        // Every product, Off in the file: On with nothing typed is as from
        // Base, its rows each product's own (switchedoff.go).
        if (every && v === "on" && set && !featureOn(ft)) {
          for (const f of fs) { overrides.delete(f.key); delete ops[f.key]; blanked.delete(f.key); pendingValue.delete(f.key); openTables.delete(f.key); values[f.key] = clone(baseOf(f.key)); }
        }
        // (One product too, for a feature that only stands in for another
        // key: its On alone writes nothing, its rows each on Base.)
        if ((every || standInOnly(ft)) && v === "on" && !fs.some((f) => overrides.has(f.key))) {
          pickedOn.add(ft.name);
          if (!(oo && oo.same && oo.on)) sessionOn.add(ft.name);
          o.onDirty && o.onDirty();
          return redraw();
        }
        if (every && v === "base") sessionOn.delete(ft.name);
        if (v === "base") {
          for (const f of fs) { overrides.delete(f.key); delete ops[f.key]; blanked.delete(f.key); pendingValue.delete(f.key); openTables.delete(f.key); values[f.key] = clone(baseOf(f.key)); }
          unsetMaxima(fs);
          sessionOn.delete(ft.name);
          syncReplaced();
          o.onDirty && o.onDirty();
          return redraw();
        }
        if (v === "on" && !every && (baseOn || featureOn(ft))) {
          // On where the base (or the file) has it on: its values as they
          // are, editable; from a file that switched it off (block: ~),
          // the base's. Only the keys that apply as it stands (a dividend
          // method's own) and hold a value become the sensitivity's own:
          // a blank or another method's key is never written as a
          // placeholder (key: ~), which the loader may refuse and the page
          // would reopen as Default (ACT-158). With none, On is the base's.
          // (Turned off earlier on this page, On went back above: offHeld.)
          if (!featureOn(ft)) {
            for (const f of fs) {
              values[f.key] = clone(baseOf(f.key)); overrides.delete(f.key); delete ops[f.key];
              pendingValue.delete(f.key); openTables.delete(f.key);
            }
          }
          for (const f of fs) blanked.delete(f.key);
          let own = 0;
          for (const f of fs) if (depOK(f) && values[f.key] !== null && values[f.key] !== undefined) { overrides.add(f.key); own++; }
          if (!own) pickedOn.add(ft.name);
          sessionOn.add(ft.name);
          syncReplaced();
          o.onDirty && o.onDirty();
          return redraw();
        }
        if (v === "on" && featureOn(ft)) { for (const f of fs) overrides.add(f.key); sessionOn.add(ft.name); syncReplaced(); o.onDirty && o.onDirty(); return redraw(); }
        return toggleFeature(ft, v === "on");
      },
    };
  }

  // sensHeadRow is the head row of a field its widget draws whole
  // (fieldBox): "In this sensitivity" (on every product, where a section
  // has several blocks, the field's name), on Base or the sensitivity's own.
  // On every product Base takes back the other keys the widget draws too
  // (f.draws: ISWL's guaranteed fund rate), hidden once the block is on Base.
  function sensHeadRow(f, changed) {
    const st = { state: changed ? "" : "base", base: every ? ownWord : "as the base has it", every, canScale: false, canAdd: false, lose: changed && !(every && pendingValue.has(f.key)),
      pick: (v) => {
        if (v !== "base") return;
        if (every) for (const k of f.draws || []) if (overrides.has(k)) api.sensRevert(k);
        api.sensRevert(f.key);
      } };
    const el = sourceField({ name: fieldName(f, o.product), mode: changed ? "inforce" : "value", tab: changed ? "Changed" : undefined, value: changed ? "this sensitivity's own" : "", sensitivity: st, pick: true,
      menu: async () => ({ items: sourceMenu({ mode: "base", noDefault: true, noValue: true, columns: false, varies: false, elsewhere: { label: "Change it below" } }).items, pick: () => {} }) });
    // Base says what the base has (P3): the describer's words for the
    // base's value, once read.
    if (!changed) {
      server.describe(o.product, f.key, baseOf(f.key), undefined, undefined, o.baseValues || values).then((r) => {
        const t = el.querySelector(".sbase");
        if (r && r.text && t) { t.textContent = r.text; t.title = r.text; }
      }).catch(() => {});
    }
    return h("div", { class: "row sens-head", "data-sens-head": changed ? "changed" : "base" }, h("div", { class: "lbl" }, h("span", { text: every ? fieldName(f, o.product) : "In this sensitivity" })), el);
  }

  // sensBaseRow is, on an every-product page, a field its widget draws
  // whole (a block, a list) that the sensitivity does not change: the
  // standard field on Base, the products' own (the server's words, P3);
  // Value draws the product page's widget, blank, nothing written until
  // something is typed (P6); Default blanks it on purpose. A list is not
  // merged across products: read only, changed on a product (§2).
  function sensBaseRow(f, mode = "base") {
    const k = f.key;
    const name = fieldName(f, o.product);
    const own = (o.own || {})[k];
    const list = !!f.item;
    const st = { state: mode === "base" ? "base" : "", every: true, canScale: false, canAdd: false, ownWord,
      base: own && own.same ? (own.text && own.text !== "none" ? own.text : blankWords(f) || "none") : ownWord,
      baseTitle: own && !own.same ? listed(byOf(own), (b) => b.text) : "",
      pick: (v) => sensPick(f, v) };
    const el = sourceField({ name, unit: f.unit_tab || "", sensitivity: st, mode, pick: true,
      menu: async () => ({ items: list ? sourceMenu({ mode: "base", noDefault: true, noValue: true, columns: false, varies: false, elsewhere: { label: "Change on a product", small: "a list is each product's own" } }).items
        : sourceMenu({ mode, columns: false, varies: false, blank: blankWords(f) }).items, pick: () => {} }) });
    // A block has no scalar to type. Value opens its editor.
    if (mode === "default") el.input.replaceWith(h("span", { class: "txt", text: blankWords(f) }));
    const row = h("div", { class: "field krow", id: "field-" + k, "data-key": k, "data-sens": mode },
      h("div", { class: "label lbl", title: f.help || null }, h("span", { class: "fname" }, o.highlight ? o.highlight(name) : name),
        list ? h("small", { class: "help", "data-note": "", text: "Change on a product" }) : null),
      h("div", { class: "control" }, el));
    return row;
  }

  // unsetBox is a field an all-lines file does not set: each line keeps its
  // own value until Set gives the field one (its default) for every line.
  function unsetBox(f) {
    const name = fieldName(f, o.product);
    const setIt = () => {
      overrides.add(f.key);
      values[f.key] = defaultFor(f);
      // Stress one thing: a decrement's scale starts as ×, its addition as +.
      if (f.operator && f.role === "scale") ops[f.key] = { op: "times", operand: 1 };
      if (f.operator && f.role === "additive") ops[f.key] = { op: "plus", operand: 0 };
      o.onDirty && o.onDirty();
      redraw();
    };
    // On a kit page (a sensitivity's every-section page, a template): a
    // kit row, its help the label's tooltip.
    if (layout) {
      return h("div", { class: "field krow unset", id: "field-" + f.key, "data-key": f.key },
        h("div", { class: "label lbl", title: f.help || null }, h("span", { class: "fname" }, o.highlight ? o.highlight(name) : name),
          o.advanced ? h("span", { class: "key", text: f.key }) : null),
        h("div", { class: "control" }, h("div", { class: "row" }, h("span", { class: "muted", text: o.ownWord || "each line's own" }),
          button("Set", setIt, "link small", { "aria-label": "Set " + name }))));
    }
    return h("div", { class: "field unset", id: "field-" + f.key, "data-key": f.key },
      h("div", { class: "label" }, h("span", { class: "fname" }, o.highlight ? o.highlight(name) : name),
        f.unit && !/number|integer/.test(f.kind) ? h("span", { class: "unit", text: f.unit }) : null,
        o.advanced ? h("span", { class: "key", text: f.key }) : null),
      h("div", { class: "control" }, h("div", { class: "row" }, h("span", { class: "muted", text: o.ownWord || "each line's own" }),
        button("Set", setIt, "link small", { "aria-label": "Set " + name })),
        f.help ? h("div", { class: "help" }, o.highlight ? o.highlight(f.help) : f.help) : null));
  }

  // opControl is a number field's Set | × | + (the file replaces the base's
  // value, scales it or adds to it).
  function opControl(f, name) {
    const cur = ops[f.key] ? ops[f.key].op : "set";
    const pick = (mode) => {
      if (mode === cur) return;
      if (mode === "set") {
        delete ops[f.key];
        if (o.allLines || values[f.key] == null) values[f.key] = defaultFor(f);
      } else ops[f.key] = { op: mode, operand: mode === "times" ? 1 : 0 };
      o.onDirty && o.onDirty();
      redraw();
    };
    const b = (mode, text, title) => ({ value: mode, label: text, title, attrs: { "data-op": mode } });
    return segmented("How this file changes " + name, [b("set", "Set", "Replace the base's value"), b("times", "×", "Scale the base's value"), b("plus", "+", "Add to the base's value")],
      cur, pick, { class: "opmode" });
  }

  // operandBox is the operand of a field's × or +, and what it makes of
  // the base's value.
  function operandBox(f, name) {
    const op = ops[f.key];
    const says = h("div", { class: "help opresult", text: opResult(f, op) });
    const was = op.operand;
    const set = (x) => { op.operand = x; says.textContent = opResult(f, op); changed(f); };
    // (Left blank, the operand is as it was, and the box shows it: the
    // loader reads no × or + without a number, yamlx.ParseOp.)
    const put = typing(set, () => set(was));
    const inp = h("input", { type: "text", inputMode: "decimal", value: String(op.operand), "aria-label": (op.op === "times" ? "Scale " : "Add to ") + name + " by",
      oninput: () => put(checkNumber(inp) ?? NaN) });
    showKept(inp, () => String(op.operand));
    return h("div", { class: "operand" }, h("div", { class: "num-input" }, h("span", { class: "opsym", text: op.op === "times" ? "×" : "+" }), inp), says);
  }

  // sourceOf is the file of the chain a field's base value comes from, in
  // overrides mode; "" when no base sets it (the default) or out of it.
  const sourceOf = (f) => (o.baseValues && o.sources && o.sources[f.key]) || "";

  // opResult says what an operator makes of the base: "base 0.65 × 1.2 =
  // 0.78", each rule's result, or each line's own in an all-lines file;
  // headed by the base's file when the chain names it ("from base.yaml; ").
  function opResult(f, op) {
    const from = sourceOf(f);
    return (from ? `from ${from}; ` : "") + opBase(f, op);
  }

  // blankNumber is the number a rule left blank stands for under an
  // operator (the loader's own: assumptions.blankNumber), null for none.
  function blankNumber(f) {
    const b = f && f.kind === "v_number" && f.rules !== "holdings" && f.blank_default ? f.blank_default.value : "";
    return b === "" || !Number.isFinite(Number(b)) ? null : Number(b);
  }

  function opBase(f, op) {
    const sym = op.op === "times" ? "×" : "+";
    const apply = (x) => (op.op === "times" ? x * op.operand : x + op.operand);
    const by = `${sym} ${op.operand}`;
    if (o.allLines) return `${o.ownWord || "each line's own"} ${by}`;
    let base = o.baseValues ? o.baseValues[f.key] : undefined;
    if (base == null) {
      const d = isVarying(f) ? one(defaultFor(f)) : f.default;
      return typeof d === "number" ? `default ${d} ${by} = ${apply(d)}` : `the default ${by}`;
    }
    const each = (xs) => xs.map((x) => (typeof x === "number" ? apply(x) : x)).join(", ");
    if (isVarying(f)) {
      const x = one(base);
      if (x === undefined) {
        if (!Array.isArray(base) || base.some((r) => r.raw != null || r.value === undefined)) return `each record's value ${by}`;
        return `each rule ${by}: ` + base.map((r) => (Array.isArray(r.value) ? "[" + each(r.value) + "]" : (r.value ?? blankNumber(f)) === null ? "blank" : apply(r.value ?? blankNumber(f)))).join(", ");
      }
      base = x;
    }
    if (Array.isArray(base)) return `each value ${by}: [${each(base)}]`;
    if (typeof base === "number") return `base ${base} ${by} = ${apply(base)}`;
    return `the base's value ${by}`;
  }

  // ---- The layout (a liability document) ----

  const takesFeature = (name) => featureFields(name).length > 0;

  const chunkOn = (name) => { const ft = featureOf(name); return !!ft && featureOn(ft); };
  // valueIs: a key's value (its default when not given; a Varying
  // field's one value) is one of w.value's a|b, or, with w.varies, varies
  // by policy.
  const valueIs = (w) => {
    const f = byKey[w.key];
    let v = values[w.key];
    if ((v === null || v === undefined) && f) v = defaultFor(f);
    if (f && isVarying(f)) {
      const x = one(v);
      if (x === undefined) return Array.isArray(v) && v.length > 0 && !!w.varies;
      v = x;
    }
    return v !== null && v !== undefined && String(w.value).split("|").includes(String(v));
  };
  // holds: a layout condition (shown_when) holds: a switch on (off, with
  // w.off), or a value (inside a rule with w.inner: ruleSets).
  const holds = (w) => !w || (w.key ? (w.inner ? ruleSets(values[w.key], w.inner, w.value) : valueIs(w)) : w.feature ? chunkOn(w.feature) !== !!w.off : true);
  // condsHeld is what the value conditions said when the page was last
  // drawn; valueCondsMoved, whether a change to key moved one.
  let condsHeld = null;
  const condsNow = () => valueConds.map((w) => holds(w)).join();
  const valueCondsMoved = (key) => {
    if (!valueConds.some((w) => w.key === key)) return false;
    const now = condsNow();
    if (now === condsHeld) return false;
    condsHeld = now;
    return true;
  };

  // inforceName is an in-force line's name: the layout's label.
  const inforceName = (it) => it.label || it.key;

  // inforceLine is a read-only line: what the product reads from the
  // in-force file for a field (its premium), by the column that holds it;
  // a coded field (the premium mode) with the share of policies on each
  // value, another the values found (the premium-paying years), and a link
  // to its row in Policy details.
  function inforceLine(it) {
    const name = inforceName(it);
    const s = (o.ctx && o.ctx.inforce && o.ctx.inforce.summary && o.ctx.inforce.summary()) || (o.ctx && o.ctx.summary);
    const col = s && s.sources && s.sources[it.key];
    const fs = s && s.fields && s.fields[it.key];
    let text = "Each policy's own, from the in-force file" + (col ? ` (${col})` : "");
    if (s && s.inforce && it.key !== "modal_premium") {
      const counts = fs && fs.counts ? Object.entries(fs.counts).filter(([, c]) => c > 0).sort((a, b) => b[1] - a[1]) : [];
      // The share of the records read (of the values counted, while a
      // needed field is not mapped and no record is read).
      const n = s.records || counts.reduce((a, [, c]) => a + c, 0);
      const pct = (c) => `${Math.round((100 * c) / Math.max(n, 1))}%`;
      // A number's values found, in order (premium-paying years: 10, 20,
      // 30); a code's with the share of policies on each (annual 50%).
      const numeric = fs && fs.min != null;
      const vals = counts.map(([v]) => v).filter((v) => v !== "");
      const amount = (x) => Number(x).toLocaleString("en-US", { maximumFractionDigits: 2 });
      const found = numeric && it.unit === "$" ? (fs.min === fs.max ? amount(fs.min) : `${amount(fs.min)} to ${amount(fs.max)}`)
        : numeric ? (vals.length && !fs.counts_many ? vals.sort((a, b) => Number(a) - Number(b)).join(", ") : `${fs.min} to ${fs.max}`)
        : counts.length && !fs.counts_many ? counts.map(([v, c]) => `${v === "" ? "blank" : v} ${pct(c)}`).join(", ")
          : fs && fs.values && fs.values.length && !fs.many ? fs.values.join(", ") : "";
      text = !col ? "Not in the in-force file" : String(col).replace(/^column "(.*)"$/, "Column $1") + (found ? " · " + found : "");
    }
    const row = () => document.getElementById("src-" + it.key);
    const link = s && s.inforce ? h("a", { href: "#", class: "small", "data-inforce-link": it.key, onclick: (e) => {
      e.preventDefault();
      const r = row();
      if (r) { r.scrollIntoView({ behavior: "smooth", block: "center" }); r.classList.add("flash"); setTimeout(() => r.classList.remove("flash"), 1500); }
    } }, "Policy details ›") : null;
    // A kit page: the source field on In-force (UI01_6a), its pick
    // mapping the field to a column of the line's file format, the values
    // found under the label; a sub-row under the row above with
    // it.indent.
    // A field the file is read for but no page sets (it.muted: a rolled
    // snapshot writes it, an asset class's Already extended and Default
    // survival): a muted kit row naming where it is read from, no source
    // menu.
    // A field the class type fixes in its format (it.fixed: Schedule BA
    // debt's statement schedule): the value, muted, "set by the class
    // type".
    if (layout && !o.match && it.muted) {
      // Drawn only while the format reads it (it.only_mapped: Already
      // extended).
      if (it.only_mapped && !mappedColumn(s, it.key)) return null;
      const fixed = it.fixed && s && s.mapped && s.mapped[it.key] && s.mapped[it.key].value != null ? s.mapped[it.key].value : null;
      const where = it.fixed ? (fixed != null ? fixed + " · " : "") + "set by the class type" : mappedColumn(s, it.key) || "not in the file";
      const el = kitRow(name, h("span", { class: "val", "data-readonly-value": "", text: where }), { dim: true, key: "readonly-" + it.key, note: it.fixed ? "" : it.help || "Written by a rolled snapshot" });
      el.id = "inforce-" + it.key;
      return el;
    }
    // A sensitivity's page: what the base's in-force file is read for, on
    // Base and read only (P9: a sensitivity never writes a file the base
    // reads; the column is changed on the product's In-force page).
    if (layout && sensDoc && !o.match) {
      const col = mappedColumn(s, it.key) || "";
      const el = sourceField({ name, mode: "inforce", value: col, unit: it.unit || "", pick: true,
        sensitivity: { state: "base", base: col || (every ? "each product's own" : "not in the file"), canScale: false, canAdd: false, every, pick: () => {} },
        menu: async () => ({ items: sourceMenu({ mode: "inforce", noDefault: true, noValue: true, columns: false, varies: false, elsewhere: { label: "Change on the product's In-force page" } }).items, pick: () => {} }) });
      return h("div", { class: "field krow", id: "inforce-" + it.key, "data-inforce": it.key, "data-sens": "base" },
        h("div", { class: "label lbl" }, h("span", { class: "fname", text: name })), h("div", { class: "control" }, el));
    }
    if (layout && !o.match) {
      const i = text.indexOf(" · ");
      // The row's small line: the link's (an asset class's rating scale),
      // else the layout's (it.help: an asset class's "Each holding's
      // spread is solved to match it"), else the values found.
      const link = o.ctx && o.ctx.inforce;
      const small = (link && link.smallOf && link.smallOf(it.key)) || it.help || (i >= 0 ? text.slice(i + 3) : "");
      // The unit tab follows another field's constant (it.unit_if: a sink
      // amount is a share when its basis says so).
      const uf = it.unit_if, basis = uf && s && s.mapped && s.mapped[uf.key];
      const unit = uf && basis && basis.value === uf.value ? uf.unit : it.unit || "";
      return mappedRow({ key: it.key, name, unit, small, sub: !!it.indent, options: it.options || null, onMapped: () => redraw() }, o.ctx);
    }
    return h("div", { class: "field readonly-line", id: "inforce-" + it.key, "data-inforce": it.key },
      h("div", { class: "label" }, h("span", { class: "fname", text: name })),
      h("div", { class: "control" }, h("span", { class: "muted", "data-inforce-text": "", text }), link ? [" ", link] : null));
  }

  // crumbRow is an input set on another section's page: a muted row, its
  // label and "Set on <section> ›" leading there (UI01_decisions Rule 7);
  // or to a sub-page of it (it.sub_page: an asset class's companion file),
  // its words it.crumb, its small line it.help.
  function crumbRow(it) {
    const sec = (layout.sections || []).find((x) => x.id === it.sub);
    const title = sec ? sec.title : it.sub;
    const href = it.sub_page && o.subHref ? o.subHref(it.sub, it.sub_page) : o.sectionHref ? o.sectionHref(it.sub) : "#";
    return h("a", { class: "row readonly-line balance dim", "data-crumb": it.sub + (it.sub_page ? "/" + it.sub_page : ""), href },
      h("div", { class: "lbl" }, h("span", { class: "fname", text: it.label }), it.help ? h("small", { text: it.help }) : null),
      h("span", { class: "val", text: it.crumb || "Set on " + title + " ›" }));
  }

  // elsewhereRow is a value set on another page, read only (an asset
  // class's Defaulted principal, the portfolio's default method): its
  // label and small line, the value's words and the page it is set on
  // (o.ctx.elsewhere(key) → {text, href}), the whole row leading there.
  function elsewhereRow(it) {
    const at = (o.ctx && o.ctx.elsewhere && o.ctx.elsewhere(it.key)) || { text: "—", href: null };
    return h(at.href ? "a" : "div", { class: "row readonly-line balance dim", "data-elsewhere": it.key, id: "elsewhere-" + it.key.replace(/\W+/g, "-"), href: at.href || null },
      h("div", { class: "lbl" }, h("span", { class: "fname", text: it.label }), it.help ? h("small", { text: it.help }) : null),
      h("span", { class: "val", "data-elsewhere-value": "", text: at.text + (at.href ? " ›" : "") }));
  }

  // entriesOf turns a block's items into the entries drawn: a field, a
  // feature's chunk (its fields while on; a switch drawn while
  // another feature is on), an in-force line, a read-back, a sub-page's
  // row or a crumb, each only
  // while its condition holds. secTitle: the section's title, which a
  // search matches an in-force row by too, as it does a field (CB1:
  // Current balances holds only in-force rows).
  function entriesOf(items, secTitle) {
    const out = [];
    const others = drawnBy(items);
    for (const it of items) {
      if (it.kind === "field") {
        const f = byKey[it.key];
        // A rows widget draws its field in either state of its depends_on
        // (the scheduled premium: In-force or a share): its own rows say.
        const cand = !!f && (it.rows && !o.match ? takes(f) && (!f.legacy || legacySet(f)) : candidate(f));
        // A rows widget drawing its feature's switch (it.switches: the
        // mortality improvement's None) is drawn while the feature is off.
        const switched = !!it.switches && it.switches === f?.feature;
        if (!f || others.has(it.key) || !cand || !matches(f) || !holds(it.shown_when) || !(featureOK(f) || switched) || !(it.unpicked || pickOK(f))) continue;
        out.push({ field: f, item: it });
      } else if (it.kind === "feature") {
        const ft = featureOf(it.feature);
        if (!ft || !takesFeature(ft.name) || !holds(it.shown_when)) continue;
        // A chunk's read-back (a block within the chunk: policy loans')
        // ends it, drawn after its fields.
        const rbs = (it.items || []).filter((x) => x.kind === "read_back" && !o.match && byKey[x.key] && takes(byKey[x.key]));
        const kids = (it.items || []).filter((x) => x.kind !== "read_back").map((x) => ({ f: byKey[x.key], x })).filter(({ f }) => f && takes(f));
        if (o.match && !(o.matchFeature && o.matchFeature(ft)) && !kids.some(({ f }) => matches(f))) continue;
        if (it.master && !featureShown(ft) && !o.match) continue;
        // A sub-block's heading goes with its first item drawn.
        let head = "";
        const shown = [];
        const theirs = drawnBy(it.items || []);
        for (const k of featureShown(ft) ? kids : []) {
          if (k.x.subhead) head = k.x.subhead;
          if (theirs.has(k.f.key) || !candidate(k.f) || !holds(k.x.shown_when) || (o.match && !matches(k.f))) continue;
          shown.push({ ...k, head });
          head = "";
        }
        out.push({ feature: ft, item: it, field: kids.length ? kids[0].f : null, fields: shown.map(({ f }) => f), items: shown.map(({ x }) => x), heads: shown.map(({ head: hd }) => hd),
          readBacks: featureShown(ft) && shown.length ? rbs : [] });
      } else if (it.kind === "inforce" && holds(it.shown_when) && (!o.match || o.match({ key: it.key, name: inforceName(it), section: secTitle || "" }))) out.push({ inforce: it });
      else if ((it.kind === "read_back" || it.kind === "formula") && !o.match && readBackTaken(it) && holds(it.shown_when)) out.push({ readBack: it });
      // A value set on another page (an asset class's default method).
      else if (it.kind === "elsewhere" && !o.match && layout) out.push({ elsewhere: it });
      // Another view of a field placed elsewhere (the Fixed account's of
      // the strategies), by its widget; not while searching (the field is
      // found where it is placed).
      else if (it.kind === "view" && !o.match && byKey[it.key] && takes(byKey[it.key]) && editor(it.widget)) out.push({ view: it, field: byKey[it.key] });
      else if (it.kind === "sub" && !o.match && it.sub && holds(it.shown_when)) out.push({ subLink: it });
      // A row set on another section's page: a muted crumb (not while
      // searching: the field is found where it is placed).
      else if (it.kind === "crumb" && !o.match && layout) out.push({ crumb: it });
    }
    return out;
  }

  // readBackTaken: a read-back is drawn when the product takes its key, or,
  // for a page's read-back (a key that is no field: features:<prefix>),
  // one of its fields.
  // An asset class's read-back or formula line may read no key of the
  // file (its holdings' words: o.ctx.assetClass).
  const readBackTaken = (it) => (byKey[it.key] ? takes(byKey[it.key]) : (it.fields || []).some((k) => byKey[k] && takes(byKey[k])) || (!(it.fields || []).length && !!(o.ctx && o.ctx.assetClass)));

  // drawEntries draws a block's entries, a decrement's parts going to the
  // decrement editor at its first, when the block holds its base (a
  // conversion placed alone is a field of its own).
  function drawEntries(list) {
    const parts = [];
    const done = new Set();
    for (const e of list) {
      if (done.has(e)) continue;
      const c = e.field && e.field.composite;
      // A decrement may have an editor of its own ("composite.mortality").
      const composite = c && (editor("composite." + c) || editor("composite"));
      // Not on a kit page whose base is a table source field with a page of
      // its own (COI and charges), or a grid that varies by (Lapse; in
      // overrides mode the decrement's editor, with its operators): each
      // part is a row of its own there.
      // In sensitivity mode each part is a row of its own, as on the
      // product's page.
      if (composite && list.some((x) => !x.feature && x.field && x.field.composite === c && x.field.role === "base" && !x.field.table_page && !(layout && !o.match && !overrides && x.field.varied) && !sensOn(x.field))) {
        const group = list.filter((x) => x.field && x.field.composite === c);
        group.forEach((x) => done.add(x));
        parts.push(composite(c, group, values, setIn(drawing), { ...o.ctx, values, product: o.product, advanced: o.advanced, fieldBox, featureBlock, highlight: o.highlight, form: drawing.form }));
        continue;
      }
      done.add(e);
      parts.push(e.view ? fieldBox({ ...e.field, widget: e.view.widget, groups: true, draws: null, read_back: false, rows: false, varied: false }, { id: "view-" + e.view.widget })
        : e.crumb ? crumbRow(e.crumb) : e.elsewhere ? elsewhereRow(e.elsewhere)
        : e.inforce ? inforceLine(e.inforce) : e.readBack ? blockReadBack(e.readBack) : e.subLink ? subLinkFor(e.subLink.sub)
        : e.feature ? featureBlock(e.feature, [...e.fields.flatMap((f, i) => [e.heads[i] ? h("h4", { class: "subhead chunk-subhead", text: e.heads[i] }) : null, fieldBox(f, itemOpt(e.items[i]))].filter(Boolean)),
          ...(e.readBacks || []).flatMap((rb) => [blockReadBack(rb)].flat().filter(Boolean))], e.item)
        : fieldBox(e.field, itemOpt(e.item)));
    }
    return parts.filter(Boolean);
  }

  // itemOpt is what a layout item gives its field's box: its block's
  // tags.
  const itemOpt = (it) => (it && it.tags ? { ctx: { tags: it.tags } } : {});

  // inItem reports whether a table page's key is inside a named item of a
  // list field (expenses.items[2].rate_by_policy_year), not a field of its
  // own: the path tablepage.js keyPlace sets through.
  // (A list whose items are rules, the lifetime income riders, keys its
  // item's table by the field and the item's key:
  // fixed_indexed_annuity.contract.glwb.utilization_by_policy_year.)
  const inItem = (k) => !byKey[k] && fields.some((x) => x.item && (k.startsWith(x.key + "[") || k.startsWith(x.key + ".")));

  // tableCtx is what a table block's widget gets (g its group, b the
  // block): the values and set (a field's value, or each of several,
  // redrawing nothing), the field and feature boxes, onChange(fn)
  // (fn(field) after each change), warn(id, n) (n warnings counted on the
  // group's rail line), a condition (holds), the varies-by editor
  // of one field (varies(f, onSet, headHost)), the block's read-back
  // (tableReadBack: readBack(keys), {el, soon}), the product, the document
  // and the page's context.
  const tableCtx = (g, b) => ({ ...o.ctx, values, product: o.product, advanced: o.advanced, form: drawing.form, highlight: o.highlight,
    // A sensitivity's table page (P3, P9): base while the sensitivity sets
    // nothing of the key (the base's table, or each product's or
    // portfolio's own on every one: ownWord), change() to edit it here.
    // A named item's table on one product (expenses.items[2].rate_by_policy_year)
    // is edited as it opens, the item the sensitivity's own or the base's:
    // a cell typed makes the list the sensitivity's on Save (walk finding
    // 51). (A shared template, P14, sets values of its own: not this.)
    sensTable: sensDoc && !o.template ? (f) => ({ item: inItem(f.key) && !every, base: !(inItem(f.key) && !every) && !overrides.has(f.key) && !pendingValue.has(f.key) && !openTables.has(f.key), every, own: every ? ownWord : "",
      change: () => { openTables.add(f.key); redraw(); } }) : null,
    set: (f, v) => set(f, v), fieldBox, featureBlock, onChange: (fn) => watchers.add(fn), warn: (id, n) => setWarn(id, g.title, n),
    holds, featureOf, featureOn,
    varies: (f, onSet, headHost, { writes } = drawing) => editor("varies")(f, values[f.key], (v) => { if (writes(f.key, () => set(f, v)) && onSet) onSet(v); }, { ...o.ctx, values, form: drawing.form, field: f, headHost }),
    readBack: (keys) => tableReadBack(b.table.key, keys), subHref: o.subHref, sectionId: g.id,
    dirty: () => { o.onDirty && o.onDirty(); }, ...hooksOf(b.table_of || b.table.key) });

  // tableReadBack is a table block's read-back: the block's words (POST
  // /api/describe, its key and the page's values of keys), asked when drawn
  // and, debounced, after each change (soon); each loader error on its
  // key's row (data-part), the others under the words.
  function tableReadBack(key, keys) {
    const el = h("div", { class: "readback pending", "data-readback-for": key });
    let timer = null;
    const ask = async () => {
      const vs = Object.fromEntries(keys().map((k) => [k, values[k] ?? null]));
      const r = await server.describeBlock(o.product, key, vs).catch(() => null);
      if (!r || !el.isConnected) return;
      const box = el.closest("[data-table]");
      if (box) box.querySelectorAll("[data-readback-err]").forEach((e) => e.remove());
      const loose = [];
      for (const e of r.errors || []) {
        const row = e.key && box ? box.querySelector(`[data-part="${CSS.escape(e.key)}"]`) : null;
        if (row) row.append(h("div", { class: "errtext", "data-readback-err": "", text: e.message }));
        else loose.push(e.message);
      }
      fill(el, r.text || "", ...loose.map((m) => h("div", { class: "errtext", "data-readback-err": "", text: m })));
      el.classList.toggle("pending", !r.text);
    };
    const soon = () => { clearTimeout(timer); timer = setTimeout(ask, 150); };
    setTimeout(ask, 0);
    return { el, soon };
  }

  // blockParts are a block's parts drawn (null when none is): a table
  // block (the UL charges, the commissions, the expenses) is its widget's,
  // but in overrides mode and while searching, where its fields are drawn
  // one by one.
  function blockParts(sec, b) {
    if (b.advanced && !o.advanced) return null;
    const list = entriesOf(b.items || [], sec.title);
    // (A sensitivity's page draws the product page's table widget too, its
    // fields each in sensitivity mode through fieldBox; other overrides
    // mode draws them one by one.)
    const tabled = b.table && editor(b.table.widget) && (!overrides || sensDoc) && !o.match && list.length;
    const parts = tabled ? [editor(b.table.widget)(b, list, tableCtx(sec, b))].filter(Boolean) : drawEntries(list);
    return parts.length ? parts : null;
  }

  // groupEl is a block as a kit group: its heading above it (.gh), its
  // note, its parts in the box (.group).
  const groupEl = (b, parts, id) => h("section", { class: "kgroup", id: id || (b.heading ? "group-" + b.heading.replace(/\W+/g, "-") : null), "data-block": b.heading || "" },
    b.heading ? h("div", { class: "gh" }, h("span", { text: b.heading }), o.sectionExtra ? o.sectionExtra(b.heading) : null) : null,
    b.note ? h("p", { class: "gnote bnote", text: b.note }) : null,
    h("div", { class: "group" }, parts));

  // blockEl is a block on a kit page: its group (groupEl), or, for a
  // block whose widget draws its own groups (b.groups: the crediting
  // rates), its parts as they are (searching, the groups are not drawn).
  const blockEl = (b, parts) => (b.groups && !o.match
    ? h("div", { class: "kgroups", id: b.heading ? "group-" + b.heading.replace(/\W+/g, "-") : null, "data-block": b.heading || "" }, parts)
    : groupEl(b, parts));

  // wrapped is a block's parts in its group (groupEl), or as they are
  // when its widgets draw whole groups (.kgroups).
  // (a block with b.groups: blockEl).
  const wrapped = (b, parts) => (!b.groups && parts.every((p) => p && p.classList && p.classList.contains("kgroups")) ? parts : [blockEl(b, parts)]);

  // pageSwitch is a section's switch its page draws itself (a layout's
  // pageSwitches: the fixed account), editor("switch:<name>") = {on(values),
  // toggle(on, {values, form}) resolving to false when the user stayed}:
  // the master switch's row, as masterSwitch draws one.
  const pageSwitchOf = (name) => (name && !featureOf(name) ? editor("switch:" + name) || null : null);
  function pageSwitch(ps, name, label) {
    const on = ps.on(values);
    return kitMasterSwitch({ name, label, on, onChange: async (v) => { await ps.toggle(v, { values, form: drawing.form, product: o.product, docKey: o.docKey }); redraw(); } });
  }

  // masterSwitch heads a switchable section or sub-page: the feature's
  // switch in a group of its own (its label only: the page says the rest).
  // Off, it owns its fields' places (data-owns): a route's ?s=field-<key>
  // lands on it.
  function masterSwitch(ft, label) {
    const sw = sensFeature(ft) ? switchSens(ft) : null;
    const on = sw ? sw.on : featureOn(ft);
    return kitMasterSwitch({ name: ft.name, label: label || ft.label, on, owns: owns(ft), onChange: (v) => toggleFeature(ft, v), sensitivity: sw });
  }
  // featureShown tells the layout whether to include the feature's rows.
  const featureShown = (ft) => (sensFeature(ft) ? switchSens(ft).drawn : featureOn(ft));

  // pageSec is the section whose page is drawn (its sub-page rows' routes).
  let pageSec = null;

  // subKeys are the keys a sub-page's blocks draw or read (its summary's
  // values).
  const subKeys = (sec, id) => {
    const ks = new Set();
    const rec = (items) => { for (const it of items || []) { if (it.key) ks.add(it.key); for (const k of [...(it.fields || []), ...(it.draws || [])]) ks.add(k); rec(it.items); } };
    for (const b of sec.blocks || []) if (b.sub === id) rec(b.items);
    return [...ks].filter((k) => byKey[k] && takes(byKey[k]));
  };

  // subLink is a sub-page's row on its section's page: its title, its
  // summary under it (b.summary's words, POST /api/describe, while the
  // sub-page is on), On or Off under a master switch (the page's state, not
  // the index's), and a chevron.
  function subLink(sec, b) {
    const ft = b.switch && featureOf(b.switch);
    // A sensitivity's switch says Base and what the base has.
    const sw = ft && sensFeature(ft) ? switchSens(ft) : null;
    const on = sw ? sw.on : !ft || featureOn(ft);
    const word = !ft ? "" : sw && sw.state === "base" ? "Base · " + sw.base : on ? "On" : "Off";
    const small = h("small", { "data-summary": b.sub });
    const el = h("a", { class: "row link-row", href: o.subHref ? o.subHref(sec.id, b.sub) : "#", "data-sub": b.sub },
      h("span", { class: "lbl" }, h("span", { text: b.title || b.heading || b.sub }), small),
      h("span", { class: "val", "data-state": "", text: word }), h("span", { class: "chev", "aria-hidden": "true", text: "›" }));
    // (Every product: the summary would describe the file, not a product.)
    if (b.summary && on && !sensEvery) {
      const vals = Object.fromEntries(subKeys(sec, b.sub).map((k) => [k, applied(k)]));
      server.describeBlock(o.product, b.summary, vals, o.ctx && o.ctx.docPath, o.ctx && o.ctx.line)
        .then((r) => { if (r && r.text) small.textContent = r.text; }).catch(() => {});
    }
    return el;
  }

  // subLinkFor is a sub-page row placed in a group (an itemSub): drawn on
  // a section's own page only.
  const subLinkFor = (id) => {
    if (!pageSec || !o.section) return null;
    const b = (pageSec.blocks || []).find((x) => x.sub === id);
    return b ? subLink(pageSec, b) : null;
  };

  // subRows are a section's sub-pages as one group of rows.
  const subRows = (sec, bs) => h("section", { class: "kgroup subpages" }, h("div", { class: "group" }, bs.map((b) => subLink(sec, b))));

  // headerGroup: the header fields (the basis name), on Modeling.
  const headerGroup = () => {
    const head = (layout.header || []).map((it) => byKey[it.key]).filter((f) => f && candidate(f) && matches(f)).map((f) => fieldBox(f));
    return head.length ? h("section", { class: "kgroup", id: "page-header" }, h("div", { class: "gh", text: "Basis" }), h("div", { class: "group" }, head)) : null;
  };

  // sectionPage draws one section (sec), or its sub-page (sub, its first
  // block): a master switch first (off: nothing else), then the page's own
  // body, the header fields on Modeling, the blocks and the sub-page rows.
  // A sub-page is its blocks (one, under no heading: the page's title is
  // its heading; several, each a group under its heading: subPage). A
  // sub-page placed as a row in a group (itemSub) is not listed again.
  function sectionPage(sec, sub) {
    pageSec = sec;
    const out = [];
    if (sub) {
      // A table file's page (sub.table_of): the table page's own groups,
      // the block's items (its rate basis) in its first.
      if (sub.table_of && editor("table_page") && (byKey[sub.table_of] || sub.generic)) {
        const list = entriesOf(sub.items || []);
        // A key drawn inside a widget (a GLWB design's withdrawal table) has
        // no field of its own: its page names it by its key.
        // (An item's key by its own label, as its row has it.)
        const at = fields.find((x) => x.item && sub.table_of.startsWith(x.key + "[")), inner = at && at.item.find((g) => sub.table_of.replace(/^.*?\[\d+\]\.?/, "") === g.key);
        const f = byKey[sub.table_of] || { key: sub.table_of, name: inner && inner.name || sub.table_of.split(".").pop().replace(/_/g, " ").replace(/^./, (c) => c.toUpperCase()), kind: "path" };
        return [editor("table_page")(sub, f, drawEntries(list), tableCtx(sec, sub))].filter(Boolean);
      }
      const ft = sub.switch && featureOf(sub.switch);
      if (ft) out.push(masterSwitch(ft, sub.title || sub.heading));
      if (ft && !featureShown(ft)) return out;
      for (const b of (sec.blocks || []).filter((x) => x.sub === sub.sub)) {
        const shown = sub.title ? b : { ...b, heading: "" };
        const parts = blockParts(sec, shown);
        if (parts) out.push(...wrapped(shown, parts));
      }
      return out;
    }
    const ft = sec.switch && featureOf(sec.switch);
    // A listed section's item (riders/2): its page, under no master switch.
    const item = sec.listed && /^\d+$/.test(o.sub || "");
    if (ft && !item) out.push(masterSwitch(ft, sec.title));
    if (ft && !featureShown(ft) && !item) return out;
    const ps = pageSwitchOf(sec.switch);
    if (ps) out.push(pageSwitch(ps, sec.switch, sec.title));
    if (ps && !ps.on(values)) return out;
    const own = o.sectionBody ? o.sectionBody(sec.id, hooksOf("section:" + sec.id)) : null;
    if (own) out.push(own);
    // A section the page draws whole (an asset class's Holdings): its
    // body alone; its fields are still found by the rail's search.
    if (own && o.ownsSection && o.ownsSection(sec.id)) return out;
    if (sec.id === "modeling") out.push(headerGroup());
    const linked = new Set();
    for (const b of sec.blocks || []) for (const it of b.items || []) if (it.kind === "sub") linked.add(it.sub);
    const listed = new Set();
    let subs = [];
    const flush = () => { if (subs.length) out.push(subRows(sec, subs)); subs = []; };
    for (const b of sec.blocks || []) {
      if (b.sub && b.table_of) continue; // a table's page: its source field's chevron leads there
      // A listed section's item: its page is its list's widget's alone
      // (the Commissions page's chargebacks are not on a commission's).
      if (item && !holdsList(b)) continue;
      if (b.sub) {
        if (!linked.has(b.sub) && !listed.has(b.sub)) subs.push(b);
        listed.add(b.sub);
        continue;
      }
      flush();
      const parts = blockParts(sec, b);
      if (parts) out.push(...wrapped(b, parts));
    }
    flush();
    // The in-force fields whose cash flow this page holds and that have no
    // row above: each a standard in-force field in the page's own groups
    // (policies.js otherInforce; UI04); none on a listed section's item
    // (the commission paid to date is the Commissions page's, not a
    // commission's).
    const inf = o.ctx && o.ctx.inforce;
    if (inf && inf.otherInforce && !o.match && !item) out.push(inf.otherInforce(sec.id, o.ctx));
    // The page's own groups after the layout's (an asset class's declared
    // attributes and read-back: o.sectionFoot).
    if (o.sectionFoot && !o.match) out.push(o.sectionFoot(sec.id));
    return out.filter(Boolean);
  }

  // holdsList reports whether a block holds a listed section's list: a
  // widget drawing whole groups, in a chunk or not.
  const holdsList = (b) => (b.items || []).some((it) => it.groups || (it.items || []).some((x) => x.groups));

  // allSections draws every section on one page (a liability file opened
  // outside the product page: a sensitivity's override, a template), each
  // under its title, its sub-pages' groups in place; the page's own
  // sections (Policies, Reinsurance) drawn only when the page gives a body.
  function allSections() {
    const out = [];
    pageSec = null;
    for (const sec of layout.sections) {
      const parts = [];
      const ft = sec.switch && featureOf(sec.switch);
      if (ft) parts.push(masterSwitch(ft, sec.title));
      const ps = pageSwitchOf(sec.switch);
      if (ps) parts.push(pageSwitch(ps, sec.switch, sec.title));
      if ((!ft || featureOn(ft)) && (!ps || ps.on(values))) {
        const own = o.sectionBody ? o.sectionBody(sec.id) : null;
        if (own) parts.push(own);
        if (sec.id === "modeling") parts.push(headerGroup());
        const off = new Set();
        for (const b of sec.blocks || []) {
          if (b.sub && off.has(b.sub)) continue;
          const sft = b.sub && b.switch && featureOf(b.switch);
          if (sft) parts.push(masterSwitch(sft, b.title || b.heading));
          if (sft && !featureShown(sft)) { off.add(b.sub); continue; }
          const p = blockParts(sec, b);
          if (p) parts.push(...wrapped(sft && !b.title ? { ...b, heading: "" } : b, p));
        }
      }
      const shown = parts.filter(Boolean);
      if (!shown.length) continue;
      drawn.push(sec.title);
      out.push(h("section", { class: "card section group ksection", id: groupId(sec.title), "data-group": sec.id },
        h("header", {}, h("h2", { text: sec.title }), o.sectionExtra ? o.sectionExtra(sec.title) : null), shown));
    }
    return out;
  }

  // searchPage draws every section's matches, each under its section's
  // title (a link to it).
  function searchPage() {
    const out = [];
    const head = headerGroup();
    if (head) out.push(head);
    for (const sec of layout.sections) {
      const parts = [];
      for (const b of sec.blocks || []) {
        // A sub-page under its master switch, off: the switch, when one
        // of its fields matches (a route lands on it, data-owns).
        const sft = b.sub && b.switch && featureOf(b.switch);
        if (sft && !featureOn(sft)) {
          if (featureFields(sft.name).some((f) => matches(f))) parts.push(masterSwitch(sft, b.title || b.heading));
          continue;
        }
        const p = blockParts(sec, b);
        if (p) parts.push(groupEl(b, p));
      }
      if (parts.length) {
        drawn.push(sec.title);
        out.push(h("div", { class: "search-section", id: groupId(sec.title), "data-section": sec.id },
          h("h2", {}, o.sectionHref ? h("a", { href: o.sectionHref(sec.id), text: sec.title }) : sec.title), parts));
      }
    }
    return out;
  }

  // drawn: the sections the last render drew.
  let drawn = [];
  // saveHooks run before a save (a table page writing its CSV), by what
  // each saves (its key, its section): one resolving false stops the save.
  // They outlive a redraw, which may not draw their owner (the rail's
  // search); an owner drawn again puts its own in its place.
  const saveHooks = new Map();
  // hooksOf is what an owner registers its hook with: beforeSave(fn, id),
  // id naming each hook when it has several; open(), whether this document
  // is still the page's.
  const hooksOf = (owner) => ({ beforeSave: (fn, id) => saveHooks.set(id || owner, fn), open: () => !!root && root.isConnected });
  // dropTables drops the cells typed on key's table page, or on a table
  // page inside it, and not saved (every one's with no key): whether there
  // were any.
  const dropTables = (key) => [...saveHooks].filter(([id, fn]) => fn.drop && (!key || id === key || /^[.[|]/.test(id.startsWith(key) ? id.slice(key.length) : "")) && fn.drop()).length > 0;
  // groupKeys are each section's keys, for the match counts.
  const groupKeys = {};
  walk(layout, (it, _c, g) => {
    const keys = (groupKeys[g.title] ||= new Set());
    if (it.key && it.kind !== "view") keys.add(it.key);
  });

  // current is the section drawn ({sec, sub}): o.section's (else the
  // first), its sub-page o.sub's.
  const current = () => {
    const secs = layout.sections || [];
    const sec = secs.find((x) => x.id === o.section) || secs[0];
    // A field's table page (table:<key>, TB2b): a sub-page of any section,
    // the table page of the key's field (a block's own only for a file
    // named, the Tables page's link: the file is edited, never the block).
    const sub = sec && o.sub ? (sec.blocks || []).find((b) => b.sub === o.sub) || (TABLE_SUB.test(o.sub) && (tablePlace(o.sub.slice(6)) || /[?&]file=/.test(location.hash)) ? { sub: o.sub, table_of: o.sub.slice(6), items: [], generic: true } : null) : null;
    return { sec, sub };
  };

  function renderLayout(legacy) {
    // A field's table page (kit.js tableBrowser's Open the full table and New table…).
    tablePages.href = layout && o.subHref ? (key, q) => (tablePlace(key) ? o.subHref(current().sec.id, "table:" + key) + (q || "") : "") : null;
    tablePages.separate = false;
    readBacks = [];
    drawn = [];
    let body;
    if (o.match) body = searchPage();
    else if (!o.section) body = allSections();
    else {
      const { sec, sub } = current();
      if (sec) drawn.push(sec.title);
      // The section's page, in one element named for it (section-<Title>).
      const parts = sec ? sectionPage(sec, sub) : [];
      body = parts.length ? [h("div", { class: "kpage", id: groupId(sec.title), "data-section": sec.id, "data-sub": sub ? sub.sub : null }, parts)] : [];
    }
    // The layout's one line (a SPIA's: where its contract terms come
    // from), at the top of each page.
    const note = layout.note && !o.match ? h("p", { class: "muted lnote", id: "layout-note", text: layout.note }) : null;
    return h("div", { class: "form kit" }, legacy, note,
      body.length ? body : h("p", { class: "muted", text: o.match ? "Nothing matches the search." : "This page has nothing to edit." }));
  }

  // ---- Sections (the other kinds) ----

  // entries lays a section out in page order: each field shown, and each
  // feature homed here as one entry at its first field, holding the
  // feature's fields that follow it.
  function entries(sec, secFields) {
    const out = [];
    const anchored = new Set();
    for (const f of secFields) {
      if (!candidate(f)) continue;
      const ft = f.feature && featureOf(f.feature);
      if (ft && homeOf(ft) === sec && !anchored.has(ft.name) && (!o.match || o.matchFeature?.(ft) || featureFields(ft.name).some(matches))) {
        anchored.add(ft.name);
        out.push({ feature: ft, field: f, fields: [] });
      }
      if (!visible(f) || !matches(f)) continue;
      const last = out[out.length - 1];
      if (ft && last && last.feature === ft) last.fields.push(f);
      else out.push({ field: f });
    }
    return out;
  }

  // draw turns a section's entries into parts, with the fields' blocks'
  // sub-headings.
  function draw(list) {
    const parts = [];
    let block = "";
    for (const e of list) {
      const f = e.field;
      if (f && f.block_heading && f.block_heading !== block) {
        parts.push(h("h3", { class: "subhead", text: f.block_heading }));
        block = f.block_heading;
      }
      parts.push(e.feature ? featureBlock(e.feature, e.fields.map((g) => fieldBox(g))) : fieldBox(f));
    }
    return parts;
  }

  function sectionBox(sec, secFields) {
    const list = entries(sec, secFields);
    // A page may give a section a body of its own (the product page's
    // Reinsurance), drawn above the fields.
    const extraBody = o.sectionBody ? o.sectionBody(sec) : null;
    if (!list.length && !extraBody) return null;
    return h("section", { class: "card section", id: groupId(sec) },
      h("header", {}, h("h2", { text: sec }), o.sectionExtra ? o.sectionExtra(sec) : null),
      extraBody,
      list.length ? h("div", { class: "fields" }, draw(list)) : null);
  }

  function render() {
    condsHeld = condsNow();
    depsHeld = depsNow();
    watchers.clear();
    // One banner, however many older keys the file sets.
    // (Not on a sensitivity's page: the older key is the base file's.)
    const legacy = !sensDoc && fields.some(legacySet) ? h("div", { class: "banner info", id: "legacy-keys", text: legacyBanner }) : null;
    if (layout) return renderLayout(legacy);
    // A page with no layout that gives its fields' table pages a route
    // (o.tablePageHref: the strategy page's): the drawer's Edit and New
    // table… lead there; with none they are off (never the route an
    // earlier page left, which may be another file's).
    tablePages.href = o.tablePageHref ? (key, q) => (tablePlace(key) ? o.tablePageHref(key) + (q || "") : "") : null;
    tablePages.separate = !!o.tablePageHref;
    const secs = (o.sections || []).map((sec) => [sec, sectionBox(sec, fields.filter((f) => f.section === sec))]).filter(([, el]) => el);
    drawn = secs.map(([t]) => t);
    return h("div", { class: "form" }, legacy, secs.length ? secs.map(([, el]) => el) : h("p", { class: "muted", text: o.match ? "Nothing matches the search." : "This document has nothing to edit." }));
  }

  // redraw draws the form again, held back while a pick is on its way
  // (picker.js heldDraw). Another section asked for (moved) is drawn at once,
  // and the redraw held for the one left is not needed.
  const redraw = heldDraw(drawForm, () => !!root && root.isConnected);
  const moved = () => { redraw.drop(); drawForm(); };
  function drawForm() {
    if (!root) return;
    const y = window.scrollY;
    draws++;
    drawing = newDrawing();
    fill(root, render());
    window.scrollTo(0, y);
    o.onRedraw && o.onRedraw();
  }

  // newIdentity: an operator at its identity this page added (one the file
  // already holds is kept, so a save with no edit writes the same bytes).
  const newIdentity = (k) => {
    const x = ops[k];
    if (!x || !((x.op === "times" && x.operand === 1) || (x.op === "plus" && x.operand === 0))) return false;
    const was = (o.operators || {})[k];
    return !(was && was.op === x.op && was.operand === x.operand);
  };
  const api = {
    mount(el) { root = el; moved(); },
    // drawn is the form as its widgets have it now (drawing), for a page's own
    // control drawn with them.
    drawn: () => drawing.form,
    redraw,
    // A set of errors without quiet ones ends the quiet notes (o.quiet:
    // values refused for their range, said at their fields, not in red).
    set: (opts2) => { Object.assign(o, opts2); if ("errors" in opts2 && !("quiet" in opts2)) o.quiet = {}; if ("section" in opts2 || "match" in opts2) moved(); else redraw(); },
    values: () => values,
    partBases: () => Object.fromEntries([...partKeys].map((k) => [k, baseOf(k)])),
    // Rules left on Base are sent as the product gave them: the base of a
    // varied value goes too.
    ruleBases: () => Object.fromEntries((every ? [] : [...overrides]).filter((k) => !partKeys.has(k) && byKey[k] && Array.isArray(values[k]) && isVarying(byKey[k]) && one(values[k]) === undefined).map((k) => [k, baseOf(k)])),
    // releasedItems: held fields of a list's items put back to Base since the
    // last save, keptItems rows put on Default; saved clears them.
    releasedItems: () => releasedItems,
    keptItems: () => keptItems,
    releasedRules: () => releasedRules,
    // moveRows: the rules editor removes, adds or moves a rule of a field,
    // the same in the list given (rowsAt).
    moveRows: (k, move) => {
      if (!(k in openedRows)) openedRows[k] = Array.isArray(values[k]) ? values[k].length : 0;
      move(rowsAt[k] = rowsAt[k] || Array.from({ length: openedRows[k] }, (_, i) => i));
    },
    // removedRows: the rules removed since the file opened, by their places
    // then; a field whose rules changed another way is left out.
    removedRows: () => Object.fromEntries(Object.entries(rowsAt).filter(([k, at]) => Array.isArray(values[k]) && values[k].length === at.length)
      .map(([k, at]) => [k, Array.from({ length: openedRows[k] }, (_, i) => i).filter((i) => !at.includes(i))]).filter(([, gone]) => gone.length)),
    // keptRules: the rules put on Default since the last save; saved holds
    // them as the file's own.
    keptRules: () => Object.fromEntries([...keptRest].filter((k) => overrides && overrides.has(k) && Array.isArray(values[k])).map((k) => [k, [REST_RULE]])),
    // saved: the file is written. items are its lists given as changes now
    // (heldItems); a list it sets another way is whole. whole are the blocks
    // it gives as rules now (wholeParts).
    saved(items, whole, merged) { wholeParts = new Set(whole || []); readLeft(merged); for (const k of keptRest) if (!rulesHeld(k).some((r) => r.id === REST_RULE)) { heldRules[k] = [...(heldRules[k] || []), { id: REST_RULE, when: {} }]; releasedRules[k] = (releasedRules[k] || []).filter((id) => id !== REST_RULE); } keptRest.clear();
      heldItems = clone(items || {}); releasedItems = {}; keptItems = {}; keptParts.clear(); for (const k of Object.keys(releasedRules)) { heldRules[k] = rulesHeld(k); delete releasedRules[k]; }
      basedParts.clear();
      if (o.baseValues && !every) for (const k of overrides || []) {
        if (heldItems[k] || same(values[k] ?? null, baseOf(k))) copiedLists.delete(k);
        else markCopied(k);
      }
      for (const held of [openedRows, rowsAt]) for (const k of Object.keys(held)) delete held[k];
    },
    refreshParts(updates) {
      for (const [k, update] of Object.entries(updates)) {
        o.baseValues[k] = update.base;
        values[k] = update.value;
        if (!update.own) overrides.delete(k);
      }
    },
    // toBase puts the keys a save left out of the file, none here, back to
    // the base's, as the file reads (the server's leftToBase).
    toBase(keys) { for (const k of keys) { rebase(k); overrides.delete(k); blanked.delete(k); values[k] = clone(baseOf(k)); } },
    // sensRevert puts a key back to the base's (a widget's Base pick on a
    // sensitivity's page: the sensitivity no longer changes it, nor the
    // feature it belongs to); baseOn, whether the base has a feature on.
    // baseValue is what the file's base gives a key (undefined: the file
    // has no base, or every product's page); inherit puts the key back to
    // it, no longer the file's own (a page's control choosing what the
    // base has: the premium's type). False when the file has no base.
    baseValue: (key) => (overrides && o.baseValues && !every ? o.baseValues[key] ?? null : undefined),
    // ownAtFirst: whether the file set key itself as this session first
    // found it on disk (its own then, a pin to keep); undefined when not
    // known.
    ownAtFirst: (key) => (firstOwn ? firstOwn.has(key) : undefined),
    // isOwn: whether the file sets key itself now (undefined: a file over
    // no base, where every key is its own).
    isOwn: (key) => (overrides ? overrides.has(key) : undefined),
    inherit(key) {
      if (!overrides || !o.baseValues || every) return false;
      o.drafts?.discard(key);
      dropTables(key);
      droppedHeld.delete(key);
      rebase(key);
      overrides.delete(key); delete ops[key]; blanked.delete(key); pendingValue.delete(key); openTables.delete(key);
      values[key] = clone(o.baseValues[key] ?? null);
      syncDropped();
      o.onDirty && o.onDirty();
      return true;
    },
    sensRevert(key) {
      if (!sensDoc) return;
      o.drafts?.discard(key);
      dropTables(key);
      droppedHeld.delete(key);
      overrides.delete(key); delete ops[key]; blanked.delete(key); pendingValue.delete(key); openTables.delete(key);
      rebase(key);
      const previous = values[key];
      values[key] = clone(baseOf(key));
      strategyChoice(key, previous);
      const f = byKey[key], ft = f && f.feature && featureOf(f.feature);
      if (ft && !featureFields(ft.name).some((g) => overrides.has(g.key))) sessionOn.delete(ft.name);
      syncReplaced();
      o.onDirty && o.onDirty();
      redraw();
    },
    baseOn: (name) => (every ? !!((o.ownOn || {})[name] || {}).on : (o.baseOn || []).includes(name)),
    // fieldOf is a field's schema by key (undefined when the form has
    // none): a page's own control drawing a field of the form.
    fieldOf: (key) => byKey[key],
    // sensCtx is a field's own sensitivity state for a widget drawing it
    // beside another (a charge's guaranteed maximum, charges.js): never
    // the other's. Empty when the form has no such field.
    sensCtx: (key) => (byKey[key] ? sensCtx(byKey[key]) : {}),
    // setValue sets a field from outside the form (a page's own control):
    // marked set (an override) as an edit is; redraw: false leaves the
    // form as drawn (the control is the page's).
    setValue(key, v, redraw_ = true) {
      assign(key, v);
      if (byKey[key]) changed(byKey[key]);
      if (redraw_) redraw();
    },
    // In sensitivity mode a Scale or Add left at its identity (1, 0) is
    // not sent (P6), unless the file holds it already.
    overrides: () => (overrides ? [...overrides].filter((k) => !newIdentity(k)) : undefined),
    // operators: the fields of overrides the file scales or adds to.
    operators: () => Object.fromEntries(Object.entries(ops).filter(([k]) => overrides && overrides.has(k) && !newIdentity(k))),
    // blanked: the keys set to none on purpose (Default in a sensitivity).
    blanked: () => [...blanked].filter((k) => {
      // Default on both ages switches off the grade-off block as a unit.
      const group = "mortality.rated_age_grade_off";
      if (byKey[k]?.group === group && blanked.has(group + ".start_age") && blanked.has(group + ".end_age")) return false;
      return overrides && overrides.has(k);
    }),
    // visibleSections: the sections drawn, in page order.
    visibleSections: () => drawn,
    // warningCount: the warnings a group's blocks count (warn), for its
    // rail line.
    warningCount: (sec) => Object.values(warns).filter((w) => w.group === sec).reduce((a, w) => a + w.n, 0),
    matchCount: (sec) => fields.filter((f) => (layout ? groupKeys[sec] && groupKeys[sec].has(f.key) : f.section === sec) && takes(f) && matches(f)).length,
    // keepOn holds a feature on for this session: a widget emptying a key of
    // a master switch's section (the withdrawals back to the grid) must not
    // switch the section off under the user.
    keepOn: (name) => { const ft = featureOf(name); if (ft) sessionOn.add(ft.name); },
    featureOn: (name) => { const ft = featureOf(name); if (ft) return featureOn(ft); const ps = pageSwitchOf(name); return ps ? ps.on(values) : false; },
    // resetSection: in overrides mode, the fields the section shown sets
    // back to the base's values (Reset to Base); the count reset.
    resetSection() {
      if (!overrides || !o.baseValues || !layout) return 0;
      const { sec, sub } = current();
      // A rider table is a nested value, not an item in the page layout.
      // The document API gives us one block or an array of named designs.
      const riderTable = sub?.table_of?.match(/^(fixed_indexed_annuity\.contract\.glwb)(?:\[(\d+)\])?\.(utilization_by_age|utilization_by_policy_year|withdrawal_pct_by_age)$/);
      if (riderTable && sensDoc && !every) {
        const [, key, index, field] = riderTable;
        const riders = values[key], base = baseOf(key);
        const rider = index === undefined ? riders : riders?.[index];
        if (!rider || Array.isArray(rider)) return 0;
        // A single base block covers every policy. In a list the loader
        // trims names before matching, independently of design order.
        const designName = (r, i) => r.name?.trim() || `design_${Number(i) + 1}`;
        const original = Array.isArray(base)
          ? index !== undefined && base.find((r, i) => designName(r, i) === designName(rider, index))
          : base;
        // The two sources of each schedule are mutually exclusive. If the
        // sensitivity switched sources, removing just the visible one
        // would leave the design with no schedule.
        const sources = field === "withdrawal_pct_by_age"
          ? ["withdrawal_pct_by_age", "withdrawal_pct_table"]
          : ["utilization_by_age", "utilization_by_policy_year"];
        const typed = dropTables(sub.table_of);
        if (!original || !overrides.has(key) || sources.every((k) => same(rider[k], original[k]))) {
          if (!typed) return 0;
          redraw();
          return 1;
        }
        const restored = { ...rider };
        for (const k of sources) {
          if (k in original) restored[k] = clone(original[k]);
          else delete restored[k];
        }
        const next = index === undefined ? restored : riders.slice();
        if (index !== undefined) next[index] = restored;
        // Compare names as the loader does, but preserve the spelling in
        // the sensitivity while it still has other edits.
        const comparable = (v) => Array.isArray(v) ? v.map((r, i) => ({ ...r, name: designName(r, i) })) : v;
        if (same(comparable(next), comparable(base))) api.sensRevert(key);
        else { set(byKey[key], next); redraw(); }
        return 1;
      }
      const keys = new Set();
      walk({ sections: [{ ...sec, blocks: sub ? [sub] : sec.blocks }] }, (it) => { if (it.key) keys.add(it.key); });
      let n = 0, text = false; // text: some a box could not read, let go
      // A strategy's kind and spread method first: the settings that follow
      // them (strategyChoice) are then reset as the rest are.
      const first = (k) => k === "kind" || SPREAD_METHOD.test(k);
      for (const k of [...keys].sort((a, b) => first(b) - first(a))) {
        droppedHeld.delete(k);
        if (o.drafts?.discard(k)) text = true;
        if (!overrides.has(k)) continue;
        rebase(k);
        const previous = values[k];
        overrides.delete(k); delete ops[k]; values[k] = clone(o.baseValues[k]); n++;
        strategyChoice(k, previous);
      }
      if (n) { dropTables(); o.onDirty && o.onDirty(); }
      if (n || text) redraw();
      return n || Number(text);
    },
    // warningsIn: the warnings a section's blocks count (warn).
    warningsIn: (title) => Object.values(warns).filter((w) => w.group === title).reduce((a, w) => a + w.n, 0),
    // onChange(fn) calls fn(key) on each change to a field, at once (before
    // the form redraws; a watcher): a widget that follows another field
    // writes its own value in the same turn, so a save never sees the one
    // without the other. Until the form is drawn again; it returns the call
    // that stops it.
    onChange: (fn) => { const w = (f) => fn(f.key); watchers.add(w); return () => watchers.delete(w); },
    // featuresOn: the features on, for a save (a liability file keeps one
    // switched on with its fields blank).
    featuresOn: () => features.filter(featureOn).map((ft) => ft.name),
    // toggleFeature resolves to false when the user stayed (Cancel).
    toggleFeature: (name, on) => toggleFeature(featureOf(name), on),
    // inherited: in overrides mode, the file a field's value comes from
    // when the file does not set it itself ("" otherwise).
    inherited: (key) => (overrides && byKey[key] && !overrides.has(key) ? sourceOf(byKey[key]) : ""),
    // watch(keys, fn): fn() after a change to any of keys (a widget whose
    // check reads another field: the survival benefits' total), until the
    // page is drawn again.
    watch: (keys, fn) => { readBacks.push({ keys: new Set(keys), soon: fn }); },
    // beforeSave runs the page's save hooks (a table page's CSV): false
    // when one of them stops the save. Each adds to wrote what it wrote, in
    // words, for a save that stops after it, and to made the table files it
    // wrote: {receipt, words, undo()}, the page as it was before; it awaits
    // checkFirst before it writes one.
    async beforeSave(wrote = [], made = [], checkFirst = undefined) {
      for (const fn of [...saveHooks.values()]) if ((await fn({ wrote, made, checkFirst })) === false) return false;
      return true;
    },
    // fieldBox draws a field of the form where a widget places it (its
    // groups' rows: the premium tax in the expenses' Maintenance), as the
    // form draws it: its sensitivity state, its error; null when the
    // product does not take it.
    fieldBox: (key) => (byKey[key] && takes(byKey[key]) ? fieldBox(byKey[key]) : null),
    // crumbRow is a muted row for an input set on another section's page
    // (the premium tax, set on Premiums), where a widget places it.
    crumbRow: (label, section) => crumbRow({ label, sub: section }),
    fields,
  };
  drawing = newDrawing();
  return api;
}
