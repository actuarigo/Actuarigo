// incomeriders.js: Riders › Lifetime income riders on an FDA or FIA
// (SPEC_V10, UI01_4c; internal/gui/incomeriders.go), on the kit. The
// GLWB block is one rider every policy holds (a block of keys: the
// in-force glwb_rider is not read) or a list of named designs, each policy
// holding the one its glwb_rider names.
//
// The Riders page (#/product/<line>/riders, under the glwb master switch):
// one list row per design (its name, or Every policy for the one block;
// the read-back's summary; the policies holding it, from the in-force
// summary's glwb_rider codes as matched in Policy details), Add income
// rider (one rider becomes a list of two, each named), then the read-back.
// A design's sub-page (riders/<n>): its name and in-force codes; Benefit
// base (the bonus on premiums, the roll-up, step-ups); Income (the
// withdrawal share by age at the first withdrawal, or a table by age and
// years waited; when income can start; how it grows; excess withdrawals);
// Fee; Policyholder behavior (who takes income, by age or by policy year;
// the share taken; surrenders by moneyness); More (a legacy key while the
// file sets it); its read-back (POST /api/describe, the design's words
// through the loader). Duplicate and Remove are in the frame's ⋯ menu.
//
// The page holds a design as the schema's items do: inner keys dotted
// (roll_up.rate); a Varying key (utilization_by_policy_year) as rules.

import { h, button, field, fill, clone, rangeEditor, segmented, register, num, typing, heldBefore, decimalText, tableChoices, browseTable } from "./ui.js";
import { registerEditor, flat, one, editor } from "./form.js";
import { kgroup, listRows, readback, row, mutedRow, sourceField, sourceMenu, tablePages, relTable, readPicked } from "./kit.js";
import { inforceColumns, readColumn, attrColumn } from "./widgets.js";
import { varyWhole, variesEditor, varyBy } from "./varies.js";
import { itemKit, itemMenu, policies, leafRules, rulesLeaf, listGroup, rowLine } from "./itempage.js";
import { api } from "./api.js";
import { alsoSet } from "./alsoset.js";
import { eitherOr } from "./picker.js";

const given = (x) => x !== undefined && x !== null && x !== "";
const inline = (...xs) => h("div", { class: "row ir-inline" }, ...xs);
const words = (t) => h("span", { text: t });

// NONE is the glwb_rider value of a policy holding no rider (as a blank).
const NONE = "none";

// yearChosen holds the designs a product page shows By policy year for
// while they give no schedule (picked there, or put back to Default
// there): page state only, never written. The loader reads the key left
// out as no policy taking income (0), so Default there is the key left
// out, never an empty schedule (which it refuses: give at least one
// rate). Keyed by file, field and design (its name in a list), as the
// designs are copied at every draw.
const yearChosen = new Set();
const yearKey = (ctx, f, item, list, n) => [ctx.docPath || ctx.product || "", f.key, list ? (given(item.name) ? "name:" + item.name : "at:" + n) : "one"].join("|");

// isSteps reports whether a value is a plain step table ([{age, value}]),
// not rules varying by policy.
const isSteps = (v) => Array.isArray(v) && (v.length === 0 || (v[0] && typeof v[0] === "object" && "age" in v[0]));

// stepsToRanges reads a step table as a range editor's start and values
// by age (from the first point to the last, each age's value).
function stepsToRanges(steps) {
  if (!steps.length) return { start: 65, values: [] };
  const start = Number(steps[0].age);
  const last = Number(steps[steps.length - 1].age);
  const values = [];
  for (let a = start, i = 0; a <= last; a++) {
    while (i + 1 < steps.length && Number(steps[i + 1].age) <= a) i++;
    values.push(steps[i].value);
  }
  return { start, values };
}

// rangesToSteps writes values by age from start back as a step table: a
// point at the first age and wherever the value changes.
function rangesToSteps(start, values) {
  const out = [];
  values.forEach((v, i) => { if (i === 0 || String(v) !== String(values[i - 1])) out.push({ age: start + i, value: v }); });
  return out;
}

// ageSteps is the step table's widget (the age-range table, decimal
// shares): "From age [65]", then the range editor over ages. o: {name,
// head, label, value, onChange(steps or null)}.
export function ageSteps(o) {
  const box = h("div", { class: "ir-steps", "data-age-steps": o.name });
  let { start, values } = stepsToRanges(isSteps(o.value) ? o.value : []);
  const draw = () => fill(box,
    inline(words("From age"), field({ key: o.name + ".from", name: o.name + " from age", kind: "integer" }, start, (x) => {
      if (!Number.isInteger(x)) return;
      start = x;
      o.onChange(values.length ? rangesToSteps(start, values) : null);
      draw();
    })),
    rangeEditor({ name: o.name, cell: "age", start, head: o.head, columns: [{ name: o.name, label: o.label, rate: true, share: true }], values: [values], empty: "None",
      onChange: (ls) => { values = ls[0]; o.onChange(values.length ? rangesToSteps(start, values) : null); } }));
  draw();
  return box;
}

register("age_steps", (def, value, onChange) => {
  if (given(value) && !isSteps(value)) return h("div", { class: "muted small", text: "Varies by policy: edit it in Advanced." });
  return ageSteps({ name: def.name || def.key, head: "Ages", label: "Share", value, onChange });
});

// stepsField is an income rider's table by attained age as the standard
// source field (UI04): Default (0 at every age), Value (one share at
// every age, [{age: 0, value}]), Table (steps by attained age, a Table
// whose index is that age: TB3, D1, the field opening its table page,
// o.tableKey; or one share per policy from a table, {from_table}),
// In-force (one share per policy from a column, {from_inforce}), Varies
// by… (a table for each value of a field: rules, each a table by age).
// The age is always the attained age, never the issue age (o.ageWord says
// which: "attained age", "attained age at the first withdrawal").
// o: {key, label, ageWord, value, set(v, again), tableKey}.
function stepsField(o, ctx) {
  const v = o.value;
  const isObj = (x) => x && typeof x === "object" && !Array.isArray(x);
  const reads = isObj(v) && given(v.from_inforce);
  const tabled = isObj(v) && given(v.from_table);
  const steps = isSteps(v) ? v : null;
  const varied = Array.isArray(v) && !steps;
  const single = steps && steps.length === 1 && Number(steps[0].age) === 0;
  const listed = !!steps && steps.length > 0 && !single;
  const mode = !given(v) || (steps && !steps.length) ? "default" : reads ? "inforce" : tabled || listed ? "table" : varied ? "varies" : "value";
  const gridWord = "By " + o.ageWord;
  const shown = reads ? attrColumn(ctx.summary, v.from_inforce) || v.from_inforce : tabled ? String(v.from_table)
    : single ? decimalText(steps[0].value) : listed ? `${gridWord} · ${steps.length} ${steps.length === 1 ? "step" : "steps"} from ${steps[0].age}` : mode === "varies" ? "varies by policy" : "";
  const rel = (p) => relTable(ctx.dir, p);
  const set = (x) => o.set(x, true);
  // rulesRow: the varied rules under the field; cur, the rules as edited
  // there (opened again on them).
  let el, rulesRow = null, cur = v;
  const rulesEditor = (start) => variesEditor({ key: o.key, name: o.label, kind: "age_steps" }, leafRules(cur), (x) => { cur = rulesLeaf(x); o.set(cur, false); }, { ...ctx, legacy: true, ...start });
  const uses = (d) => (leafRules(cur) || []).some((r) => r && r.when && d in r.when);
  const menu = async () => {
    const cols = inforceColumns(ctx.summary);
    const { items, opt } = sourceMenu({ mode, blank: "0 at every age", valueSmall: "one share at every age",
      columns: ctx.line ? cols : [], columnOn: (c) => reads && shown === c.value, tables: await tableChoices(ctx.dir || "", tabled ? v.from_table : ""), varies: { on: mode === "varies" } });
    return { items, opt, pick: async (x) => {
      if (!x) return;
      if (x === "default") return set(null);
      if (x === "value") { if (mode !== "value") set([{ age: 0, value: steps && steps.length ? steps[0].value : 0 }]); return; }
      if (x.startsWith("inforce:")) { const a = await readColumn(ctx, x.slice(8)); if (a) set({ from_inforce: a }); return; }
      if (x === "browse") { const p = await browseTable(ctx.dir || "", tabled ? v.from_table : "", o.label); if (p) set(readPicked(ctx.dir, v, p)); return; }
      if (x.startsWith("table:")) return set({ from_table: rel(x.slice(6)) });
      // Varies by…: a table by age for each value of a field, or the rules
      // editor in the row's place (nothing changes until a rule does).
      if (x === "more:Varies by…") {
        // Varied already: the field picked (or every rule, More than one
        // field…) in the rules shown under the field, on its rules.
        if (mode === "varies" && rulesRow) {
          return varyBy(el.querySelector(".src") || el, ctx, null, (next, d) => fill(rulesRow, rulesEditor(d && !uses(d) ? { addVary: d } : { startVary: "" })));
        }
        // (Rules back to the steps it opened on: the field as it was.)
        let now = v;
        const back = (r) => one(r) !== undefined && JSON.stringify(one(r)) === JSON.stringify(steps || []);
        return varyWhole(el.querySelector(".src") || el, ctx, steps || [], { f: { key: o.key, name: o.label, kind: "age_steps" },
          set: (r) => { now = back(r) ? v : rulesLeaf(r); o.set(now, false); }, draw: () => o.set(now, true) });
      }
    } };
  };
  const keep = (x) => o.set(x, false);
  const put = typing((x) => keep(x === null ? null : [{ age: 0, value: x }]), heldBefore(v, keep));
  el = sourceField({ name: o.label, mode, value: shown, unit: "share / yr", blankMeaning: "0 at every age", pick: true, menu,
    tableHref: (listed || tabled) && o.tableKey && tablePages.href ? tablePages.href(o.tableKey) : null,
    onValue: mode === "value" || mode === "default" ? (t) => {
      const x = num(t);
      r.querySelector("[data-row-err]").textContent = Number.isNaN(x) ? `Must be a number — you typed ${t.trim()}` : "";
      el.classList.toggle("err", Number.isNaN(x));
      put(x);
    } : undefined });
  if (listed) el.dataset.list = "";
  const r = row(o.label, el, { key: o.key });
  if (o.tableKey !== undefined) r.dataset.tableKey = o.tableKey || "";
  if (mode !== "varies") return [r];
  // Varied (a table by age for each value of a field): its rules in place
  // under the field, each rule's steps its own (TB4, D13); Varies by…
  // again opens them there (start: a field added, or every rule).
  rulesRow = h("div", { class: "row wide sub", "data-steps-rules": o.key }, rulesEditor({}));
  return [r, rulesRow];
}

// pointsTable is a table of points ([{moneyness, value}], each value from
// its point): rows of the two boxes and ✕, "+ Add a point", "None" when
// empty. As the loader reads them, a point with no value is o.blank, shown
// in its box, and one with no place (o.atKey) is not used, which is said.
function pointsTable(o) {
  const box = h("div", { class: "ir-points", "data-points": o.name });
  const rows = Array.isArray(o.value) ? clone(o.value) : [];
  const unused = h("div", { class: "muted small", "data-points-unused": "" });
  const say = () => {
    const n = rows.filter((r) => !given(r[o.atKey])).length;
    unused.textContent = n ? `${n === 1 ? "One point is" : n + " points are"} not used: the ${o.at.toLowerCase()} is blank.` : "";
  };
  const emit = () => { o.onChange(rows.length ? clone(rows) : null); say(); };
  const draw = () => fill(box,
    rows.length ? h("table", { class: "codes ir-pts" },
      h("thead", {}, h("tr", {}, h("th", { class: "small muted", text: o.at }), h("th", { class: "small muted", text: o.label }), h("th", {}))),
      h("tbody", {}, rows.map((r, i) => h("tr", { "data-point": String(i) },
        h("td", {}, field({ key: o.name + ".at", name: `${o.at} ${i + 1}`, kind: "number" }, r[o.atKey], (x) => { r[o.atKey] = x; emit(); })),
        h("td", {}, field({ key: o.name + ".value", name: `${o.label} ${i + 1}`, kind: "number", placeholder: o.blank }, r.value, (x) => { r.value = x; emit(); })),
        h("td", {}, button("✕", () => { rows.splice(i, 1); emit(); draw(); }, "x", { "aria-label": "Remove point " + (i + 1) })))))) : h("span", { class: "muted small", "data-points-none": "", text: "None" }),
    unused,
    button("+ Add a point", () => { const last = rows[rows.length - 1]; rows.push({ [o.atKey]: last ? Number(last[o.atKey]) + 0.5 : 1, value: 1 }); emit(); draw(); }, "small link", { "data-add-point": o.name }));
  draw();
  say();
  return box;
}

// heldCounts are the policies holding each design, from the in-force
// summary's glwb_rider codes (as matched in Policy details), and those
// holding none (blank or none); null without a file reading glwb_rider.
function heldCounts(ctx) {
  const cf = ctx.summary && ctx.summary.codes && ctx.summary.codes.glwb_rider;
  if (!cf) return null;
  const by = {};
  let none = cf.blanks || 0, unmatched = 0;
  for (const c of cf.codes || []) {
    if (c.unmatched || !c.value) unmatched += c.policies;
    else if (String(c.value).toLowerCase() === NONE) none += c.policies;
    else by[c.value] = (by[c.value] || 0) + c.policies;
  }
  return { by, none, unmatched };
}

// codesOf are the file's codes matched to a design.
function codesOf(ctx, name) {
  const cf = ctx.summary && ctx.summary.codes && ctx.summary.codes.glwb_rider;
  return cf ? (cf.codes || []).filter((c) => c.value === name).map((c) => c.code) : [];
}

// newName is a name no design has: base, else base2, base3, ...
function newName(base, designs) {
  const taken = new Set(designs.map((d) => d.name));
  let n = base;
  for (let k = 2; taken.has(n); k++) n = base + k;
  return n;
}

// ---- the kit pages (UI01_4c) ---------------------------------------------

// varies is a key's muted row while it varies by policy (set in the file).
const varies = (label, key) => { const r = mutedRow(label, "Varies by policy · set in the file", null); r.dataset.row = key; return r; };

const wide = (label, key, ...body) => h("div", { class: "row wide", "data-row": key }, h("div", { class: "lbl" }, h("span", { text: label })), h("div", { class: "control" }, ...body));
const group = listGroup;

// incomeRiders is the Riders page of an FDA or FIA (the layout item's
// widget, a groups widget): value the field's (a block, or a list of
// designs), onChange with the new value.
function incomeRiders(f, value, onChange, ctx) {
  let list = Array.isArray(value);
  const designs = list ? clone(value) : value && typeof value === "object" ? [clone(value)] : [];
  const href = (n) => (ctx.subHref ? ctx.subHref("riders", n === undefined ? "" : String(n)) : "#");
  const emit = (again) => {
    onChange(list ? clone(designs) : clone(designs[0] || null));
    if (again && ctx.form && ctx.form.redraw) ctx.form.redraw();
  };
  const n = /^\d+$/.test(ctx.sub || "") ? Number(ctx.sub) : -1;
  if (n >= 0 && designs[n]) return designPage(f, designs, n, list, ctx, emit, href);
  if (ctx.frameMenu) ctx.frameMenu(null);
  const counts = heldCounts(ctx);
  const add = () => {
    if (!designs.length) designs.push({}); // the first: one rider every policy holds
    else if (!list) { // one rider becomes the first of a list: each named
      const first = designs[0];
      if (!first.name) first.name = "INC1";
      designs[0] = first;
      designs.push({ name: newName("INC", [first, { name: "INC" }]) });
      list = true;
    } else designs.push({ name: newName("INC" + (designs.length + 1), designs) });
    emit(false);
    location.hash = href(designs.length - 1);
  };
  const rows = listRows({ name: f.key, addLabel: "Add income rider", onAdd: add,
    items: designs.map((d, i) => {
      const c = !counts ? null : list ? counts.by[d.name] || 0 : ctx.summary.records;
      return { name: list ? d.name || `Rider ${i + 1}` : "Every policy", line: "", state: c === null ? "" : policies(c), href: href(i) };
    }) });
  const words = readback();
  words.dataset.readback = "income-riders";
  const said = [];
  designs.forEach((d, i) => api.describe(ctx.product || "", f.key, d, i, ctx.docPath).then((r) => {
    if (!r) return;
    rowLine(rows, i, r.summary || (r.errors || []).map((e) => e.message).join("; "));
    said[i] = r.text || "";
    fill(words, ...designs.map((_, j) => (said[j] ? h("p", { text: said[j] }) : null)),
      counts && list ? h("p", { "data-none": String(counts.none) }, `${policies(counts.none)} hold no income rider.`) : null);
  }).catch(() => {}));
  const unmatched = counts && counts.unmatched ? h("div", { class: "note warn", "data-ir-unmatched": String(counts.unmatched), text: `${policies(counts.unmatched)} hold a code not matched to a rider yet: match it on Policies › Income rider.` }) : null;
  return h("div", { class: "kincome", "data-income-riders": f.key, "data-form": list ? "list" : "one" }, unmatched,
    group("Lifetime income riders", rows), designs.length ? kgroup("Read-back", words) : null);
}

// designPage is one design's sub-page.
function designPage(f, designs, n, list, ctx, emit, back) {
  const item = designs[n];
  itemMenu({ ctx, items: designs, n, noun: "income rider", emit, href: back, back: back(),
    removeText: "Policies whose in-force code is matched to it then hold no income rider until matched again. It is removed from the file when you save." });
  // One rider every policy holds: Remove takes the block away (the
  // switch's), so its menu is Duplicate only, which names both.
  if (!list && ctx.frameMenu) ctx.frameMenu(null);
  const words = readback();
  words.dataset.readback = "income-rider";
  let timer = 0;
  const describe = () => api.describe(ctx.product || "", f.key, item, n, ctx.docPath).then((r) => {
    if (!r) return;
    fill(words, r.text || "The rider reads back here once it is complete.", ...(r.errors || []).map((e) => h("div", { class: "errtext", "data-readback-err": e.key || "", text: e.message })));
    words.classList.toggle("pending", !r.text);
  }).catch(() => {});
  // place is where the design's keys are, as the table page names them
  // (a list's design by its place in the list).
  const place = f.key + (list ? `[${n}]` : "") + ".";
  const forms = eitherOr(item), PCT = ["withdrawal_pct_by_age", "withdrawal_pct_table"], USE = ["utilization_by_age", "utilization_by_policy_year"];
  // On every product one rider for every policy merges into each product's own:
  // a yes/no left out is each product's (ownBlanks). A list replaces theirs.
  const K = itemKit(f.item || [], item, { ...ctx, ownBlanks: !!ctx.eachOwn && !list, gone: (name, k) => forms.lost(k, name), itemPlace: place, sensIndex: n, sensItem: place }, (again) => { emit(again); clearTimeout(timer); timer = setTimeout(describe, 150); });
  const set = (k, v, again) => K.set(k, v, again);
  // Income: by age at the first withdrawal, or a table.
  const table = given(item.withdrawal_pct_table);
  const pctRow = row("Withdrawal % of the base", segmented("Withdrawal % of the base", [["age", "By attained age"], ["table", "From a table"]], table ? "table" : "age", (v) => {
    forms.chose([PCT[v === "table" ? 1 : 0]], PCT);
    if (v === "table") { delete item.withdrawal_pct_by_age; item.withdrawal_pct_table = ""; }
    else delete item.withdrawal_pct_table;
    emit(true);
  }), { key: "withdrawal_pct" });
  const pctBody = table || item.withdrawal_pct_table === ""
    ? K.rows(["withdrawal_pct_table"], { withdrawal_pct_table: { label: "Withdrawal % table" } })
    : stepsField({ key: "withdrawal_pct_by_age", label: "By attained age at the first withdrawal", ageWord: "attained age at the first withdrawal", colLabel: "Share per year",
      value: item.withdrawal_pct_by_age, set: (s, again) => set("withdrawal_pct_by_age", s, again), tableKey: place + "withdrawal_pct_by_age" }, ctx);
  // Who takes income: by age, or by policy year.
  // On a sensitivity's page a key left out is the base's, so it keeps
  // its own form there; on a product's, By policy year with no schedule
  // is page state (yearChosen) and the file leaves the key out.
  const sensPage = !!ctx.sensPart;
  const yk = yearKey(ctx, f, item, list, n);
  const byYear = given(item.utilization_by_policy_year) || (!sensPage && yearChosen.has(yk));
  const useRow = row("Share taking income", segmented("Share taking income", [["age", "By attained age"], ["year", "By policy year"]], byYear ? "year" : "age", (v) => {
    forms.chose([USE[v === "year" ? 1 : 0]], USE);
    if (v === "year") { delete item.utilization_by_age; if (sensPage) item.utilization_by_policy_year = flat([]); else yearChosen.add(yk); }
    else { delete item.utilization_by_policy_year; yearChosen.delete(yk); }
    emit(true);
  }), { key: "utilization" });
  let useBody;
  if (byYear) {
    // The standard field (UI04): Default · Value · By policy year (the
    // grid) · In-force · Table · Varies by…, the varied input on the
    // schedule's rules.
    const d = (f.item || []).find((x) => x.key === "utilization_by_policy_year") || { key: "utilization_by_policy_year", kind: "v_vector" };
    const ed = editor("varied");
    useBody = ed ? h("div", { class: "krowset", "data-row": "utilization_by_policy_year" }, ed({ ...d, name: "By policy year", unit: "share", share: true }, given(item.utilization_by_policy_year) ? item.utilization_by_policy_year : null,
      (v) => {
        if (sensPage) return set("utilization_by_policy_year", v && v.length ? v : flat([]), false);
        // No rules, or one for every policy with no rate (Value picked,
        // its box empty): no schedule, the key left out.
        const x = v && v.length ? one(v) : [];
        const none = x !== undefined && (x === null || (Array.isArray(x) && !x.length));
        if (none) yearChosen.add(yk);
        set("utilization_by_policy_year", none ? null : v, false);
      }, { ...ctx, name: "By policy year", sub: true, tableKey: place + "utilization_by_policy_year" }))
      : varies("By policy year", "utilization_by_policy_year");
  } else {
    useBody = stepsField({ key: "utilization_by_age", label: "By attained age", ageWord: "attained age", colLabel: "Share taking income (cumulative)",
      value: item.utilization_by_age, set: (s, again) => set("utilization_by_age", s, again), tableKey: place + "utilization_by_age" }, ctx);
  }
  const codes = codesOf(ctx, item.name);
  const groups = [
    list ? kgroup("", ...K.rows(["name"], { name: { note: codes.length ? `In the in-force file: ${codes.length === 1 ? "code" : "codes"} ${codes.join(", ")}` : "The in-force file's income rider codes are matched to this",
      onText: () => ctx.retitle && ctx.retitle() } })) : null,
    kgroup("Benefit base", ...K.rows(["benefit_base_bonus_pct", "benefit_base_bonus_months", "roll_up.rate", "roll_up.type", "roll_up.multiplier", "roll_up.years", "roll_up.from", "roll_up.until_first_withdrawal", "ratchet", "ratchet_after_withdrawals"], {
      benefit_base_bonus_pct: { placeholder: "none" }, benefit_base_bonus_months: { placeholder: "12" }, "roll_up.rate": { placeholder: "0" }, "roll_up.type": { dropdown: true }, fee_years: { placeholder: "for life" } })),
    kgroup("Income", pctRow, ...pctBody, ...K.rows(["income_available.min_age", "income_available.after_policy_years", "income_increase", "excess_treatment"], {
      "income_available.min_age": { unit: "age", placeholder: "any age" }, "income_available.after_policy_years": { placeholder: "from issue" } })),
    kgroup("Fee", ...K.rows(["fee_pct", "fee_base", "fee_years", "fee_timing"], { fee_years: { placeholder: "for life" } })),
    kgroup("Policyholder behavior", useRow, useBody, ...K.rows(["efficiency"], { efficiency: { placeholder: "1" } }),
      wide("Surrenders by moneyness", "lapse_factor_by_moneyness", pointsTable({ name: "lapse_factor_by_moneyness", at: "Moneyness", atKey: "moneyness", label: "× the surrender rate", blank: "1", value: item.lapse_factor_by_moneyness, onChange: (v) => set("lapse_factor_by_moneyness", v) }))),
    kgroup("More", ...K.rows(["lives"])),
    kgroup("Read-back", words),
  ];
  setTimeout(describe, 0);
  const page = h("div", { class: "kincome", "data-design": item.name || "" }, groups.filter(Boolean));
  const drawn = new Set([...page.querySelectorAll("[data-row]")].map((r) => r.dataset.row));
  const also = alsoSet({ value: item, drawn, schema: f.item || [], advanced: ctx.advanced, product: ctx.product });
  if (also) page.lastElementChild.before(kgroup("Also set in the file", h("div", { class: "row" }, also)));
  return page;
}

registerEditor("income_riders", incomeRiders);
