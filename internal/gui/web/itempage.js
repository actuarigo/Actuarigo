// itempage.js: a list item's sub-page on the kit (UI01_4c: a rider, a
// lifetime income rider, a treaty). itemKit(schema, item, ctx, emit) draws
// the item's inner keys as kit rows by their kind (a text a source field
// on Value, a number a source field with its unit, a number that varies by
// policy the varied input, a choice of up to four segmented and more a
// dropdown, a yes/no segmented, a table file the source field on Table, a
// rider's rate a table source field and its scale, a date its date box,
// anything else its editor in a wide row), each shown only while its depends_on holds and a
// legacy key only while the item sets it. The page composes them into
// groups (kit.js kgroup) and lists (kit.js listRows); itemMenu gives the
// frame's ⋯ menu (Duplicate, Remove) and uniqueName a new item's name. A
// list's page (riders, expenses, commissions): listState (its items, routes
// and writes), listGroup (a group around kit.js listRows), describeItem and
// rowLine (each row's summary, the server's words).

import { itemsMoved } from "./mistyped.js";
import { pickLanding, losePick, tookAway, lostAway, NOT_TAKEN } from "./picker.js";
import { h, field, modal, clone, decimalText, segmented, isVarying } from "./ui.js";
import { editor, one, flat, fieldName, keptRules } from "./form.js";
import { sourceField, row, mutedRow, numRow, dropdown, tablePages, tablePart } from "./kit.js";
import { api } from "./api.js";

const given = (x) => x !== undefined && x !== null && x !== "";
const cap = (s) => s.charAt(0).toUpperCase() + s.slice(1);

// optionsOf are a choice's options as [value, label]: the schema's
// choices' labels, else the option in words.
export const optionsOf = (def) => (def.choices && def.choices.length ? def.choices.map((c) => [c.id, c.label])
  : (def.options || []).map((o) => (typeof o === "string" ? [o, cap(o.replace(/_/g, " "))] : [o.value, o.label || o.value])));

// uniqueName is name, or name_2, name_3, … when the list has it.
export function uniqueName(items, name) {
  const taken = new Set(items.map((x) => x && x.name));
  if (!taken.has(name)) return name;
  for (let i = 2; ; i++) if (!taken.has(`${name}_${i}`)) return `${name}_${i}`;
}

// listGroup is a group whose box is a list (listRows is its own box).
export const listGroup = (heading, list) => h("section", { class: "kgroup", "data-group": heading }, h("div", { class: "gh", text: heading }), list);

// describeItem asks for a list item's words (POST /api/describe, item i
// of the list at key): fn(r) with the loader's answer.
export function describeItem(ctx, key, item, i, fn) {
  api.describe(ctx.product || "", key, item, i, ctx.docPath).then((r) => { if (r) fn(r); }).catch(() => {});
}

// rowLine sets the small line under a list row's name (row i of a
// listRows list): the item's summary.
export function rowLine(list, i, text) {
  const row = list.querySelectorAll("a.row")[i];
  if (!row) return;
  const lbl = row.querySelector(".lbl");
  let sm = lbl.querySelector("small");
  if (!sm) lbl.append((sm = h("small")));
  sm.textContent = text;
}

// listState is a list page's items (a copy, changed in place), the route
// of item n's sub-page (href(n): <section>/<n>; no n, the list's page),
// emit(again) writing the items back (again: the page drawn again) and n,
// the item the route opens (-1: the list's page).
export function listState(value, onChange, ctx, section) {
  const items = Array.isArray(value) ? clone(value) : [];
  const href = (n) => (ctx.subHref ? ctx.subHref(section, n === undefined ? "" : String(n)) : "#");
  const emit = (again) => {
    onChange(clone(items));
    if (again && ctx.form && ctx.form.redraw) ctx.form.redraw();
  };
  const n = /^\d+$/.test(ctx.sub || "") ? Number(ctx.sub) : -1;
  return { items, href, emit, n };
}

// plural counts policies: "212 policies", "1 policy", "No policies".
export const policies = (n) => (n ? `${Number(n).toLocaleString("en-US")} ${n === 1 ? "policy" : "policies"}` : "No policies");

// itemMenu is a sub-page's ⋯ menu: Duplicate (a copy after it, opened)
// and Remove (asked first). o: {ctx, items, n, noun, emit, href(n),
// back, removeText, onRemove}.
export function itemMenu(o) {
  if (!o.ctx.frameMenu) return;
  const it = o.items[o.n];
  const duplicate = () => {
    const copy = clone(it);
    copy.name = uniqueName(o.items, (it.name || o.noun.toUpperCase()) + "_COPY");
    o.items.splice(o.n + 1, 0, copy);
    itemsMoved(false);
    o.emit(false);
    location.hash = o.href(o.n + 1);
  };
  const remove = async () => {
    const ok = await modal({ title: `Remove ${it.name || "this " + o.noun}?`, body: h("p", { text: o.removeText || "It is removed from the file when you save." }),
      actions: [{ label: "Cancel" }, { label: "Remove", primary: true, value: true }] });
    if (!ok) return;
    if (o.onRemove) o.onRemove(it);
    o.items.splice(o.n, 1);
    itemsMoved(true);
    o.emit(false);
    location.hash = o.back;
  };
  o.ctx.frameMenu([{ label: "Duplicate", run: duplicate }, { label: "Remove " + o.noun, run: remove }]);
}

// itemKit is the rows of one item. schema: the list's item fields; item:
// the item (changed in place); emit(again): the item changed (again: the
// page is drawn again, a row shown or gone with the change).
export function itemKit(schema, item, ctx, emit) {
  const def = (k) => schema.find((f) => f.key === k);
  // On a sensitivity's page (one product, ctx.sensPart, form.js): an item
  // the base has (its list's item of the same name, else at the same
  // place; a block every policy holds, the base's block) has each row on
  // Base while it is the base's (SN2b §2: a base item's sub-page in
  // sensitivity mode); an item this sensitivity adds has none.
  const bItem = (() => {
    if (!ctx.sensPart || ctx.sensBase === undefined || ctx.sensBase === null) return null;
    const b = ctx.sensBase;
    if (!Array.isArray(b)) return typeof b === "object" ? b : null;
    return b.find((x) => x && item && x.name !== undefined && x.name === item.name) || (item && item.name === undefined ? b[ctx.sensIndex ?? -1] : null) || null;
  })();
  const sensOf = (k, words) => (bItem ? ctx.sensPart((ctx.sensItem || "item") + "." + k, bItem[k], item[k], (x) => set(k, x, true), words) : null);
  const labelOf = (opts, v) => ((opts.find((o) => String(o[0]) === String(v)) || [])[1]);
  // visible: shown while its depends_on holds; a legacy key while set.
  const visible = (f) => {
    if (!f) return false;
    if (f.legacy && !given(item[f.key])) return false;
    if (!f.depends_on) return true;
    const d = def(f.depends_on.key);
    let v = item[f.depends_on.key];
    if (d && isVarying(d)) v = one(v);
    return f.depends_on.values.includes(String(v));
  };
  // dependents: a change of k shows or hides another row.
  const dependents = (k) => schema.some((g) => g.depends_on && g.depends_on.key === k);
  const set = (k, v, again) => {
    // (ctx.gone: a late pick of a page since opened again, a treaty's.)
    const f = def(k);
    if (ctx.gone && ctx.gone(f?.name, k)) return;
    // (Or of a key the choice made meanwhile does not take, or did not.)
    if (f?.depends_on && pickLanding() && !visible(f)) return losePick(fieldName(f, ctx.product), NOT_TAKEN);
    if (f?.depends_on && lostAway(item, k, fieldName(f, ctx.product))) return;
    // Rules (a table's, a number's) folded back to one with no value for
    // every policy are no value: the key left out, as cleared (keptRules).
    if (Array.isArray(v) && v.length && v.every((r) => r && typeof r === "object" && !Array.isArray(r) && "when" in r)) v = keptRules(v);
    if (v === null || v === undefined || v === "") delete item[k];
    else item[k] = v;
    // Keys whose depends_on no longer holds are dropped (the loader
    // refuses them).
    if (dependents(k)) for (const g of schema) if (g.depends_on && g.depends_on.key === k && given(item[g.key]) && !visible(g)) delete item[g.key];
    if (dependents(k)) for (const g of schema) if (g.depends_on && g.depends_on.key === k && !visible(g)) tookAway(item, g.key);
    emit(!!again || dependents(k));
  };
  // partOf is a key's own table page, by its place in the item
  // (ctx.itemPlace: riders[0].); none where the item has no place.
  const partOf = (k) => tablePart(ctx.itemPlace ? ctx.itemPlace + k : "");
  // text is a text key's source field on Value.
  const text = (f, label, opt) => {
    // (On Base, a blank base reads as the field's placeholder: a sale
    // priority rule's "any".)
    const el = sourceField({ name: label, value: item[f.key] ?? "", tab: "Value", text: true, placeholder: opt.placeholder || "",
      sensitivity: sensOf(f.key, bItem && !given(bItem[f.key]) && opt.placeholder ? opt.placeholder : undefined),
      onValue: (t) => { set(f.key, t.trim(), false); if (opt.onText) opt.onText(t.trim()); } });
    el.classList.add("text");
    return row(label, el, { key: f.key, note: opt.note });
  };
  // varied is a number the loader can vary by policy: the varied input,
  // else a source field on its one value.
  const varied = (f, label, opt) => {
    const d = { ...f, name: label, unit: opt.unit || f.unit || "", unit_tab: opt.unitTab || f.unit_tab, placeholder: opt.placeholder, blank_words: opt.blank, moreSources: opt.more };
    const ed = editor("varied");
    // A table, an in-force column or rules by policy are kept as chosen;
    // only no value for every policy leaves the key out.
    const put = (v) => set(f.key, keptRules(v), false);
    if (!ed) return numRow(label, one(item[f.key]), (x) => put(flat(x)), { unit: d.unit, placeholder: opt.placeholder, key: f.key, whole: f.whole_scalar });
    return h("div", { class: "krowset", "data-row": f.key }, ed(d, given(item[f.key]) ? item[f.key] : null, put, { ...ctx, ...partOf(f.key), name: label, sensitivity: sensOf(f.key) }));
  };
  // riderRate is a rider's rate ({table, scalar, by_issue_age}): the
  // table the standard table field (UI04: Default · Value · In-force ·
  // Table · Varies by…, ui.js tableField on the rate's rules, each rule's
  // table), its scale and, for a premium, the rate used, both the rate's
  // own (kept on every rule). Each value is written {table, scalar,
  // by_issue_age}.
  const riderRate = (f, label, opt) => {
    const raw = item[f.key];
    const isObj = (x) => x && typeof x === "object" && !Array.isArray(x);
    const first = Array.isArray(raw) && raw.length && raw[0].raw == null ? raw[0].value : null;
    const extras = {};
    if (isObj(first)) { if (given(first.scalar)) extras.scalar = first.scalar; if (first.by_issue_age) extras.by_issue_age = first.by_issue_age; }
    const tbl = tableRulesField({ key: f.key, coverageKey: "riders[]." + f.key + ".table", name: label, unit_tab: opt.unit || "table", blank: f.blank || "none" }, raw, (v, redraw) => set(f.key, v, redraw), { ...ctx, ...partOf(f.key + ".table"), sensitivity: sensOf(f.key) }, extras);
    const out = [row(label, tbl, { key: f.key, note: opt.note })];
    // New table… names the rate's table only while the rate is one table.
    out[0].dataset.tableKey = isObj(first) && raw.length === 1 ? partOf(f.key + ".table").tableKey : "";
    const rewrite = () => set(f.key, tableRulesField.rewrite(item[f.key], extras), false);
    // The scale, only while the file gives one (blank: 1).
    // The standard field (UI03: the loader reads a block's number per
    // policy, assumptions blockleaves.go).
    if (given(extras.scalar)) {
      const setScale = (x) => { if (x === null) delete extras.scalar; else extras.scalar = x; rewrite(); };
      const b0 = bItem && Array.isArray(bItem[f.key]) && bItem[f.key].length && bItem[f.key][0].raw == null ? bItem[f.key][0].value : null;
      const bScale = b0 && typeof b0 === "object" ? b0.scalar : undefined;
      const st = bItem ? ctx.sensPart((ctx.sensItem || "item") + "." + f.key + ".scalar", bScale, extras.scalar, setScale, given(bScale) ? decimalText(bScale) : undefined) : null;
      out.push(leafRow({ ...ctx, ...(raw.length === 1 ? partOf(f.key + ".scalar") : tablePart("")), sensitivity: st }, f.key + ".scalar", "Scale", extras.scalar, setScale, { sub: true, unit: "× table", blank: "1" }));
    }
    if (opt.rateUsed) {
      const RU = [["attained", "Attained age, each year"], ["level", "Issue age, level"]];
      const toRU = (x) => { if (x === "level") extras.by_issue_age = "level"; else delete extras.by_issue_age; rewrite(); };
      const bRaw = bItem ? bItem[f.key] : undefined;
      const bFirst = Array.isArray(bRaw) && bRaw.length && bRaw[0].raw == null ? bRaw[0].value : null;
      const bRU = bItem ? (isObj(bFirst) && bFirst.by_issue_age === "level" ? "level" : "attained") : null;
      const cur = extras.by_issue_age === "level" ? "level" : "attained";
      const st = bItem ? ctx.sensPart((ctx.sensItem || "item") + "." + f.key + ".by_issue_age", bRU, cur, (x) => toRU(x), labelOf(RU, bRU)) : null;
      out.push(row("Rate used", segmented(label + ": rate used", RU, cur, toRU, { sensitivity: st }), { sub: true, key: f.key + ".by_issue_age" }));
    }
    return out;
  };
  // rowOf is one key's row(s), or null when it is not shown. opt: {label,
  // unit, unitTab (a varied number's unit word as given, never shortened),
  // placeholder, blank (a varied number's words while blank: "none", "for
  // life"), note, dropdown, rateUsed, onText, more: a varied number's own
  // source menu entries, [{label, small, run(at)}]}.
  const rowOf = (k, opt = {}) => {
    const f = def(k);
    if (!visible(f)) return null;
    const label = opt.label || fieldName(f, ctx.product);
    if (f.kind === "text") return text(f, label, opt);
    if (f.kind === "v_rider_rate") return riderRate(f, label, opt);
    if (f.kind === "v_number") return varied(f, label, opt);
    if (f.kind === "number" || f.kind === "integer") {
      const whole = f.kind === "integer";
      return numRow(label, item[k], (x) => set(k, x, false), { unit: opt.unit ?? f.unit ?? "", placeholder: opt.placeholder || "", key: k, note: opt.note, share: f.share, whole, exact: f.exact_integer,
        sensitivity: sensOf(k, bItem && given(bItem[k]) ? (whole ? String(bItem[k]) : decimalText(bItem[k])) : undefined) });
    }
    if (f.kind === "choice") {
      const opts = optionsOf(f);
      const pick = (v) => set(k, v, true);
      const st = sensOf(k, bItem ? labelOf(opts, bItem[k] ?? f.default) || "none" : undefined);
      const ctl = opt.dropdown || opts.length > 4 ? dropdown(label, opts, item[k] ?? f.default, pick, { sensitivity: st }) : segmented(label, opts, item[k] ?? f.default, pick, { sensitivity: st });
      return row(label, ctl, { key: k, note: opt.note });
    }
    if (f.kind === "date") return row(label, field({ ...f, name: label }, item[k], (v) => set(k, v, false), ctx), { key: k, note: opt.note });
    // A yes/no left out is drawn as the run has it (f.default, the loader's
    // own); where it is each product's own (ctx.ownBlanks), neither is marked.
    if (f.kind === "bool") return row(label, field({ ...f, name: label, unmarked: !!ctx.ownBlanks }, item[k] ?? (ctx.ownBlanks ? undefined : f.default), (v) => set(k, v, true), { ...ctx, kit: true, sensitivity: sensOf(k) }), { key: k, note: opt.note });
    if (f.kind === "path" || f.kind === "v_path") {
      // Its table's page is the key's own, by its place in the item
      // (ctx.itemPlace: a GLWB's withdrawal_pct_table), never the item's.
      const pageHref = ctx.itemPlace !== undefined && tablePages.href ? tablePages.href(ctx.itemPlace + k) : ctx.pageHref;
      return row(label, field({ ...f, name: label, kind: "v_path" }, one(item[k]) ?? item[k] ?? "", (p) => set(k, p ? (f.kind === "v_path" ? flat(p) : p) : null, false), { ...ctx, kit: true, pageHref, sensitivity: sensOf(k) }), { key: k, note: opt.note });
    }
    // Anything else (a schedule, a list, a block in YAML): its own editor
    // in a wide row under its label.
    // (They name a place inside the item as <item>.<key>.)
    const at = { ...ctx, ...partOf(k), itemPlace: ctx.itemPlace ? ctx.itemPlace.replace(/\.$/, "") : ctx.itemPlace };
    const ed = f.item && editor("list") ? editor("list")(f, item[k], (v) => set(k, v, false), at)
      : isVarying(f) && editor("varies") ? editor("varies")(f, given(item[k]) ? item[k] : flat(f.kind === "v_vector" ? [] : null), (v) => set(k, v, false), { ...at, legacy: true })
        : field({ ...f, name: label }, item[k], (v) => set(k, v, false), at);
    return h("div", { class: "row wide", "data-row": k }, h("div", { class: "lbl" }, h("span", { text: label }), opt.note ? h("small", { text: opt.note }) : null), h("div", { class: "control" }, ed));
  };
  // rows are several keys' rows (opts by key), the hidden left out.
  const rows = (keys, opts = {}) => keys.flatMap((k) => { const r = rowOf(k, opts[k] || {}); return r ? [r].flat() : []; });
  // base: the base's item (null off a sensitivity's page, or for an item
  // it adds); sensOf(k, words) a row's state there.
  return { def, visible, set, row: rowOf, rows, given: (k) => given(item[k]), base: bItem, sensOf };
}

// tableRulesField is a value given as {table, ...} (a rider's rate, a
// guarantee's minimum premium table) as the standard table field (UI04:
// ui.js tableField on the value's rules, each rule's table: Default ·
// Value · In-force · Table · Varies by…). d: {key, name, unit_tab,
// blank}; raw the key's rules as the item holds them; write(rules, redraw)
// sets them (null: left out); extras the other keys of each value
// ({scalar, by_issue_age}), kept on every rule and every code. Each value
// is written {table, ...extras}, the form the loader reads; a code mapping
// (In-force) as a rule per code (codeRules), since the loader takes no
// codes on a block.
export function tableRulesField(d, raw, write, ctx, extras = {}) {
  const tables = tableRulesField.tables(raw);
  const back = (v) => tableRulesField.values(v, extras);
  const shim = { setValue: (k, v, redraw = true) => write(back(v), redraw), values: () => ({ [d.key]: tables }) };
  const def = { ...d, kind: "v_path" };
  const ed = editor("varies");
  const atRest = !given(raw) || one(tables) !== undefined || (Array.isArray(tables) && tables.length === 1 && tables[0].raw && tables[0].raw.from_inforce);
  return atRest || !ed ? field(def, one(tables) ?? "", (p) => write(given(p) ? back(flat(p)) : null, false), { ...ctx, kit: true, tableWhole: true, form: shim, values: { [d.key]: tables } })
    : ed(def, tables, (v) => write(back(v), false), { ...ctx, legacy: true });
}
{
  const isObj = (x) => x && typeof x === "object" && !Array.isArray(x);
  const tableOf = (x) => (isObj(x) && "table" in x ? x.table : x);
  // A rule's value (or a code's, read from the in-force file) as its
  // table, and back as {table, ...extras}.
  const mapRaw = (raw, fn) => (isObj(raw) && isObj(raw.codes) ? { ...raw, codes: Object.fromEntries(Object.entries(raw.codes).map(([c, v]) => [c, fn(v)])), ...(given(raw.default) ? { default: fn(raw.default) } : {}) } : raw);
  tableRulesField.tables = (rules) => (Array.isArray(rules) ? rules.map((r) => (r.raw != null ? { ...r, raw: mapRaw(r.raw, tableOf) } : { ...r, value: tableOf(r.value) })) : rules);
  // codeRules is a code mapping ({from_inforce, codes, default}: the
  // In-force codes dialog's, or a file's) as the rule list the loader
  // reads for a value given as a block: a rule per code, in code order,
  // matching the attribute's code, then any other code's (none: a record
  // with another code stops the run, as with codes). The loader maps codes
  // only for one number or text (assumptions/varying.go CodesFormError).
  const codeRules = (raw, w) => [
    ...Object.keys(raw.codes).sort().filter((c) => given(raw.codes[c])).map((c) => ({ when: { [raw.from_inforce]: c }, value: w(raw.codes[c]) })),
    ...(given(raw.default) ? [{ when: {}, value: w(raw.default) }] : []),
  ];
  tableRulesField.values = (rules, extras) => {
    const w = (v) => (given(v) ? { table: v, ...extras } : v);
    if (!Array.isArray(rules) || !rules.length) return null;
    return rules.flatMap((r) => (r.raw == null ? [{ ...r, value: w(r.value) }]
      : isObj(r.raw) && r.raw.from_inforce && isObj(r.raw.codes) ? codeRules(r.raw, w) : [{ ...r, raw: mapRaw(r.raw, w) }]));
  };
  tableRulesField.rewrite = (rules, extras) => tableRulesField.values(tableRulesField.tables(rules), extras);
}

// leafRules is a number of a block the page holds as the file does (a
// number, {from_inforce, default}, {from_table}, a rule list) as the rules
// the varied input takes; rulesLeaf is the inverse (null: left out).
export function leafRules(x) {
  if (x === undefined || x === null || x === "") return null;
  // Rules some of which read a table or a column (a row on Base whose base
  // reads one): the list as the file writes it, read whole.
  if (Array.isArray(x) && x.some((r) => r && typeof r === "object" && (r.from_table || r.from_inforce || r.from_holdings))) return [{ when: {}, raw: x }];
  if (Array.isArray(x)) return x.map((r) => { const { value, ...when } = r || {}; return { when, value }; });
  if (typeof x === "object") return [{ when: {}, raw: x }];
  return flat(x);
}
export function rulesLeaf(v) {
  if (!Array.isArray(v) || !v.length) return null;
  if (v.length === 1 && v[0].raw != null) return v[0].raw;
  const x = one(v);
  if (x !== undefined) return x;
  return v.map((r) => ({ ...(r.when || {}), value: r.value }));
}

// leafRow is a number inside a block the file gives as a mapping (a
// strategy's index, a fixed strategy's scenario rate, a treaty's rates) as the standard
// source field (UI03): the varied input on the leaf's rules, written back
// in the file's form (the loader reads it per policy, assumptions
// blockleaves.go).
export function leafRow(ctx, key, label, x, set, opt = {}) {
  const ed = editor("varied");
  if (!ed) return numRow(label, typeof x === "number" ? x : undefined, set, { sub: opt.sub, unit: opt.unit, placeholder: opt.blank, key });
  const def = { key, name: label, kind: "v_number", unit: opt.unit || "", blank: opt.blank };
  // On a sensitivity, the base's leaf as the varied input reads a value
  // (its rules: a table or a column the base reads it from, each row on
  // Base that read).
  const s = ctx.sensitivity;
  const sens = s && s.baseSet && !Array.isArray(s.baseValue) ? Object.create(s, { baseValue: { value: leafRules(s.baseValue) } }) : s;
  const el = h("div", { class: "krowset" + (opt.sub ? " subset" : ""), "data-row": key }, ed(def, leafRules(x), (v) => set(rulesLeaf(v)), { ...ctx, name: label, sub: !!opt.sub, sensitivity: sens }));
  if (opt.sub) el.querySelectorAll(".row").forEach((r) => r.classList.add("sub"));
  return el;
}

// shownNumber is a number as the list rows write it.
export const shownNumber = (x) => (given(x) ? decimalText(x) : "");
