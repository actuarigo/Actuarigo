// lapse.js: the Lapse (Surrenders) section's widgets (UI01_4a; internal/
// gui/lapse.go; mockups ul_lapse_page, ul_dynamic_lapse_subpage).
//
// lapse_rates: the base rates by policy year, lapse.rates_by_policy_year,
// the standard field (varies.js variedInput): a list by policy year, or a
// list per value of a field (plan as Varies by, D9), is a Table opening
// its table page (tablepage.js; TB3). With the rates table
// (lapse.rates_table) the row is the table source field (#name, its shape
// under the label, its warnings), a chevron to its full-width page; Type
// rates instead clears the table and brings the rates back.
//
// lapse_skew: the shock lapse's share of each policy year's lapses in its
// first month, lapse.skew_by_policy_year as the file holds it, the same
// standard field; varied by the field the surrender charge varies by, its
// small line each value's surrender charge length ("UL100 · 10-year SC",
// POST /api/describe lapse:sc_years).
//
// dynamic_lapse: the dynamic lapse sub-page's groups, Market rate
// (scenario tenor, × the tenor's rate, spread) and Response (sensitivity,
// minimum and maximum multiple), then the formula and its worked example;
// a value varying by policy is the rules editor (v_dynamic_lapse, the
// rows of one rule).

import { h, fill, clone, checkNumber, typing, rateBox, register, pctText, tenorWords, ownPart } from "./ui.js";
import { registerEditor, editor, flat, one, fieldName } from "./form.js";
import { variesEditor, varyWhole } from "./varies.js";
import { alsoSet } from "./alsoset.js";
import { formulaBlock, roundShown, leafSource } from "./widgets.js";
import { shell } from "./shell.js";
import { menuAt } from "./kit.js";
import { api } from "./api.js";
import { fileOf, tableKeyRow } from "./ratetable.js";

const RATES = "lapse.rates_by_policy_year";
const TABLE = "lapse.rates_table";

// verbOf is the section's verb: surrender on a deferred annuity's page
// (its rates are surrender rates), lapse elsewhere.
const verbOf = (ctx) => (ctx.product === "fda" || ctx.product === "fia" ? "surrender" : "lapse");

// lapseRates draws the base rates: the standard field (UI03: Default,
// Value, In-force, Table, Varies by…; a list by policy year, or one per
// value of a field, a Table opening its table page: TB3), or the table
// they come from (lapse.rates_table: ratetable.js tableKeyRow). An
// all-lines file edits the rates as they are.
function lapseRates(f, value, onChange, ctx0) {
  const { varyHost, ...ctx } = ctx0;
  const name = fieldName(f, ctx.product);
  const def = { ...f, name, rate: true, vec_label: f.vec_label || "policy year" };
  const std = editor("varied");
  if (!ctx.kit || !std) return variesEditor(def, value, onChange, ctx);
  if (fileOf(ctx.values[TABLE])) return tableKeyRow({ name, ctx, key: RATES, tableKey: TABLE, href: ctx.subHref ? ctx.subHref(ctx.section || "lapse", "rates_table") : null, attrs: { "data-lapse-table": fileOf(ctx.values[TABLE]) }, box: { "data-lapse-rates": "table" } });
  return h("div", { class: "krowset", "data-lapse-rates": "" }, std({ ...def, kind: f.kind || "v_vector" }, value, onChange, { ...ctx, name }));
}

// scWords are the surrender charge lengths asked, by document: field →
// value → words.
const scWords = new Map();

// lapseSkew draws the shock's share by policy year: the standard field
// (a list by policy year, or one per value of a field, a Table opening
// its table page: TB3); varied by the field the surrender charge varies
// by, its small line each value's surrender charge length ("UL100 ·
// 10-year SC").
function lapseSkew(f, value, onChange, ctx0) {
  const { varyHost, ...ctx } = ctx0;
  const name = fieldName(f, ctx.product);
  const def = { ...f, name, share: true, vec_label: f.vec_label || "policy year" };
  const std = editor("varied");
  if (!ctx.kit || !std) return variesEditor(def, value, onChange, ctx);
  const memo = ctx.docPath || "";
  const notes = scWords.get(memo) || {};
  scWords.set(memo, notes);
  const host = h("div", { class: "krowset", "data-lapse-skew": "" });
  let cur = value;
  // dimOf is the field the rules vary by (one only), "" for none.
  const dimOf = (rules) => {
    const ds = new Set((rules || []).flatMap((r) => Object.keys(r.when || {})));
    return ds.size === 1 ? [...ds][0] : "";
  };
  const valuesOf = (rules, d) => (rules || []).map((r) => (r.when || {})[d]).filter((x) => x !== undefined).flatMap((x) => (Array.isArray(x) ? x : [x])).map(String);
  const said = () => { const d = dimOf(cur); return valuesOf(cur, d).map((x) => ((notes[d] || {})[x] ? x + " · " + notes[d][x] : "")).filter(Boolean).join(", "); };
  let drawn = "";
  const draw = () => {
    drawn = said();
    fill(host, std({ ...def, kind: f.kind || "v_vector", note: drawn }, cur, (v) => { cur = v; onChange(v); ask(); }, { ...ctx, name }));
  };
  const ask = async () => {
    const d = dimOf(cur);
    if (!d) return;
    const vals = valuesOf(cur, d);
    const keys = f.reads || [];
    const body = { by: d, values: vals, ...Object.fromEntries(keys.map((k) => [k, ctx.values[k] ?? null])) };
    const r = await api.describeBlock(ctx.product, "lapse:sc_years", body, ctx.docPath, ctx.line).catch(() => null);
    if (!r || !host.isConnected) return;
    notes[d] = { ...(notes[d] || {}), ...(r.parts || {}) };
    // Drawn again with the words, but not under a caret being typed in.
    const typing = document.activeElement && document.activeElement.matches("input, textarea") && host.contains(document.activeElement);
    if (said() !== drawn && !typing) draw();
  };
  draw();
  setTimeout(ask, 0);
  return host;
}

// The dynamic lapse's tenors' words: 5y "5 years", 6m "6 months".
const tenorText = (t) => (t ? tenorWords(t) : "—"); // the shared words (ui.js tenorWords)

// dynamicGroups is the dynamic lapse sub-page (one value for every
// policy): Market rate, Response with the formula, as kit groups; a value
// varying by policy, the rules editor.
function dynamicGroups(f, value, onChange, ctx) {
  // Varied for real (Varies by… on any of its numbers) or back to one
  // value, the sub-page is drawn again in its place (TB4, D13).
  let el = null;
  const again = (x) => { const next = dynamicBody(f, x, onChange, ctx, again); if (el && el.isConnected) el.replaceWith(next); el = next; };
  el = dynamicBody(f, value, onChange, ctx, again);
  return el;
}

// dynamicBody is dynamicGroups' page for value; again(x) draws it anew.
function dynamicBody(f, value, onChange, ctx, again) {
  const single = one(value);
  if (value != null && single === undefined) {
    return h("section", { class: "kgroup" }, h("div", { class: "group" }, h("div", { class: "row wide" }, variesEditor(f, value, onChange, ctx))));
  }
  const v = clone(single && typeof single === "object" ? single : ctx.blockStart || f.default || {});
  const m = v.market_rate && typeof v.market_rate === "object" ? v.market_rate : v.market_rate != null ? { rate: v.market_rate } : {};
  v.market_rate = m;
  let fb = null;
  const sens = h("small", { "data-dyn-small": "sensitivity" });
  const sayK = () => { const k = ctx.blockStart && v.sensitivity === undefined ? NaN : Number(v.sensitivity ?? 0); sens.textContent = Number.isFinite(k) ? `${roundShown(k, 4)} adds ${roundShown(k, 4)}% to the rate for each 1% gap` : ""; };
  // cur is the value as held: typed here, or set by Varies by… (the rules
  // editor's, drawn again once they are one value for every policy).
  let cur = value;
  const emit = () => { cur = flat(clone(v)); onChange(cur); sayK(); if (fb) fb.update(); };
  // numberRow is a row's standard source field over obj[key] (UI03,
  // widgets.js leafSource; blank: deleted); Varies by… the whole block.
  const blankOf = { scalar: "1", spread: "0", sensitivity: "0", floor: "0", cap: "no limit" }; // as the loader reads each left out
  const numberRow = (obj, key, label, unit, small) => {
    const el = leafSource(label, obj[key], (x, quiet) => {
      const was = typeof obj[key] === "number" || obj[key] === undefined;
      if (x === null || x === undefined) delete obj[key]; else obj[key] = x;
      emit();
      // A typed number keeps the box (and its caret); a new source redraws.
      if (!quiet && (typeof x !== "number" || !was)) render();
    },
      { place: f.key + (obj === m ? ".market_rate." : ".") + key, beside: obj === m && m.tenor ? "market_rate." + key : "", unit, ctx, blank: blankOf[key], vary: (at) => varyWhole(at, ctx, clone(v), { f, was: cur, into: box, inheritKey: ctx.form && ctx.form.fields.some((g) => g.key === f.key) ? f.key : undefined,
        set: (x) => { cur = x; onChange(x); }, draw: () => again(cur) }) });
    return h("div", { class: "row", "data-part": key, "data-dyn": key }, h("div", { class: "lbl" }, h("span", { text: label }), small || null, el.err), el);
  };
  const tenors = [...new Set([...(m.tenor ? [m.tenor] : []), ...((ctx.choices && ctx.choices.tenors) || [])])];
  const tval = h("span", { class: "val", "data-dyn-tenor": "", text: m.tenor ? tenorText(m.tenor) : ownPart(ctx) || "—" });
  const tenorRow = h("a", { class: "row", href: "#", "data-part": "market_rate.tenor", "data-dyn": "tenor",
    onclick: (e) => {
      e.preventDefault();
      menuAt(e.currentTarget, tenors.map((t) => ({ label: tenorText(t), value: t, on: t === m.tenor, small: t })), (t) => {
        if (!t) return;
        const first = !m.tenor; // the scale and spread are drawn with a tenor
        m.tenor = t; delete m.rate; tval.textContent = tenorText(t); emit();
        if (first) render();
      }, { name: "tenor" });
    } }, h("span", { class: "lbl", text: "Scenario tenor" }), tval, h("span", { class: "chev", "aria-hidden": "true", text: "›" }));
  // A number read per policy (a column, a table) shows the example at its
  // default.
  const n = (x, d) => (typeof x === "number" ? x : d);
  const vals = () => ({ k: n(v.sensitivity, 0), lo: n(v.floor, 0), hi: n(v.cap, Infinity) });
  fb = formulaBlock({ name: "dynamic_lapse",
    lines: ["Surrender rate = base surrender rate × dynamic multiple", ["Dynamic multiple = 1 + ", { input: "dynamic scale" }, " × (", { input: "market rate" }, " − credited rate)"]],
    constraints: [["kept between the ", { input: "dynamic minimum" }, " and the ", { input: "dynamic maximum" }]],
    example: () => {
      // (On every product a number not typed is each product's own.)
      if (ctx.blockStart && ["sensitivity", "floor", "cap"].some((k) => typeof v[k] !== "number")) return "";
      const { k, lo, hi } = vals();
      const gap = +(EXAMPLE_MARKET - EXAMPLE_CREDITED).toFixed(10);
      const mult = 1 + k * gap, held = Math.min(hi, Math.max(lo, mult));
      const b = exampleBase(ctx.values || {});
      return `market rate ${pctText(EXAMPLE_MARKET)}, credited rate ${pctText(EXAMPLE_CREDITED)}: dynamic multiple = 1 + ${roundShown(k, 4)} × ${pctText(gap)} = ${mult.toFixed(2)}`
        + (held !== mult ? `, kept at ${held.toFixed(2)}` : "") + `; ${pctText(b)} becomes ${pctText(b)} × ${held.toFixed(2)} = ${pctText(b * held)}.`;
    } });
  sayK();
  const group = (heading, ...rows) => h("section", { class: "kgroup", "data-block": heading }, h("div", { class: "gh", text: heading }), h("div", { class: "group" }, rows));
  const box = h("div", { class: "kgroups", "data-dynamic-lapse": "" });
  // render draws the groups again (a number's source changed). The scale
  // and the spread are a tenor's: the loader takes neither without one, so
  // with none each is drawn only where the file gives it, to be cleared.
  const drawn = (k) => !!m.tenor || (m[k] !== undefined && m[k] !== null);
  const render = () => fill(box,
    group("Market rate", tenorRow, drawn("scalar") ? numberRow(m, "scalar", "× the tenor's rate", "×") : null, drawn("spread") ? numberRow(m, "spread", "Spread", "rate / year") : null),
    group("Response", numberRow(v, "sensitivity", "Sensitivity", "per unit gap", sens), numberRow(v, "floor", "Minimum multiple", "×"), numberRow(v, "cap", "Maximum multiple", "×"), fb));
  render();
  return box;
}

// The worked example's market and credited rates (SPEC_V3).
const EXAMPLE_MARKET = 0.065, EXAMPLE_CREDITED = 0.045;

// exampleBase is the worked example's base rate: the open-ended range's
// (the last year's) of the rates, the first rule's when they vary by
// policy.
function exampleBase(values) {
  const rates = values[RATES];
  const r = Array.isArray(rates) && rates[0] ? rates[0].value : null;
  return Array.isArray(r) && r.length ? r[r.length - 1] : 0;
}

// dynamicLapse is dynamic lapse (one varies-by rule's value): the market
// rate, a tenor of the interest rate scenarios plus a spread; the dynamic
// scale (a number), minimum and maximum; then the formula in words, its
// example computed from the page's values (the scale, the limits and the
// open-ended year's base rate). The market rate's scale, when not 1, and a
// fixed market rate are file-only: listed under Also set in the file.
function dynamicLapse(def, value, onChange, ctx) {
  const v = clone(value && typeof value === "object" ? value : {});
  const m = v.market_rate && typeof v.market_rate === "object" ? v.market_rate : v.market_rate != null ? { rate: v.market_rate } : {};
  v.market_rate = m;
  let fb = null;
  const emit = () => { onChange(clone(v)); if (fb) fb.update(); };
  const row = (key, name, ...control) => h("div", { class: "field", "data-part": key }, h("span", { class: "label" }, h("span", { text: name })),
    h("div", { class: "row dynrow" }, control));
  const tenors = [...new Set([...(m.tenor ? [m.tenor] : []), ...((ctx.choices && ctx.choices.tenors) || [])])];
  const tenor = h("select", { "aria-label": "Market rate: tenor", "data-dyn": "tenor", onchange: () => { m.tenor = tenor.value; delete m.rate; plus.hidden = !m.tenor; emit(); } },
    m.tenor ? null : h("option", { value: "", text: "—" }), tenors.map((t) => h("option", { value: t, text: tenorWords(t), selected: t === m.tenor })));
  const spread = rateBox("Market rate: spread", m.spread ?? 0, (x) => { if (x === null) delete m.spread; else m.spread = x; emit(); });
  // The spread is a tenor's: with none it is drawn only where the file
  // gives it, to be cleared.
  const plus = h("span", {}, h("span", { class: "muted", text: " scenario rate + " }), spread);
  plus.hidden = !m.tenor && (m.spread === undefined || m.spread === null);
  // setIn sets a key of the block (null: left out); numberIn its box's
  // edits, undone to what it held.
  const setIn = (o, key, x) => { if (x === null || x === undefined) delete o[key]; else o[key] = x; emit(); };
  const numberIn = (o, key) => { const was = o[key]; return typing((x) => setIn(o, key, x), () => setIn(o, key, was)); };
  const number = (key, name, shown) => {
    const put = numberIn(v, key);
    const inp = h("input", { type: "text", inputMode: "decimal", class: "inp", value: v[key] ?? "", placeholder: String(shown), "aria-label": name, "data-dyn": key,
      oninput: () => put(checkNumber(inp)) });
    return inp;
  };
  // A number read per policy (a column, a table) shows the example at its
  // default.
  const n = (x, d) => (typeof x === "number" ? x : d);
  const vals = () => ({ k: n(v.sensitivity, 0), lo: n(v.floor, 0), hi: n(v.cap, Infinity) });
  fb = formulaBlock({ name: "dynamic_lapse",
    lines: ["Surrender rate = base surrender rate × dynamic multiple", ["Dynamic multiple = 1 + ", { input: "dynamic scale" }, " × (", { input: "market rate" }, " − credited rate)"]],
    constraints: [["kept between the ", { input: "dynamic minimum" }, " and the ", { input: "dynamic maximum" }]],
    example: () => {
      const { k, lo, hi } = vals();
      const gap = +(EXAMPLE_MARKET - EXAMPLE_CREDITED).toFixed(10);
      const mult = 1 + k * gap, held = Math.min(hi, Math.max(lo, mult));
      const b = exampleBase(ctx.values || {});
      return `market rate ${pctText(EXAMPLE_MARKET)}, credited rate ${pctText(EXAMPLE_CREDITED)}: dynamic multiple = 1 + ${roundShown(k, 4)} × ${pctText(gap)} = ${mult.toFixed(2)}`
        + (held !== mult ? `, kept at ${held.toFixed(2)}` : "") + `; ${pctText(b)} becomes ${pctText(b)} × ${held.toFixed(2)} = ${pctText(b * held)}.`;
    } });
  // File-only: the market rate's scale when not 1, a fixed market rate.
  const extra = {};
  if (m.scalar !== undefined && m.scalar !== null && Number(m.scalar) !== 1) extra["market_rate.scalar"] = m.scalar;
  if (m.rate !== undefined && m.tenor === undefined) extra["market_rate.rate"] = m.rate;
  const also = alsoSet({ value: extra, drawn: new Set(), product: ctx.product,
    schema: [{ key: "market_rate.scalar", name: "Market rate scale", kind: "number" }, { key: "market_rate.rate", name: "Fixed market rate", kind: "number" }],
    advanced: shell.advanced, edit: (keys) => h("div", { class: "fields" }, keys.map((k) => {
      const inner = k.slice("market_rate.".length);
      const put = numberIn(m, inner);
      const inp = h("input", { type: "text", inputMode: "decimal", class: "inp", value: m[inner] ?? "", "aria-label": k,
        oninput: () => put(checkNumber(inp)) });
      return row(k, k === "market_rate.scalar" ? "Market rate scale" : "Fixed market rate", inp);
    })) });
  return h("div", { class: "dynlapse", "data-dynamic-lapse": "" },
    h("div", { class: "fields" },
      row("market_rate", "Market rate", tenor, plus),
      row("sensitivity", "Dynamic scale", number("sensitivity", "Dynamic scale", 0)),
      row("floor", "Dynamic minimum", number("floor", "Dynamic minimum", 0)),
      row("cap", "Dynamic maximum", number("cap", "Dynamic maximum", "no limit"))),
    fb, also);
}

register("v_dynamic_lapse", dynamicLapse);
registerEditor("lapse_rates", lapseRates);
registerEditor("lapse_skew", lapseSkew);
registerEditor("dynamic_lapse", dynamicGroups);
