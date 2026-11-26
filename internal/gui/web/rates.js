// rates.js: a rate with a floor on the standard source field (UI03): the
// dividend accumulation rate, the interest adjustment's dividend rate and,
// through loans.js, the loan rate (kind v_rate, assumptions/flooredrate.go).
// The rate is a block: a fixed rate, or a tenor of the interest rate
// scenarios × a scale + a spread, with a floor. Its numbers are each the
// standard field (widgets.js leafSource: Default, Value, a column, a
// table); Varies by… varies the whole block (varies.js varyBy), and a
// block that varies by policy is the rules editor, each rule's value the
// rate widget (widgets.js rate, registered here as v_rate).
//
// rateRows(f, value, onChange, ctx) draws the rows: value is the field's
// rules (null: the key left out, its Default); onChange gets the rules
// (flat for one value) or null.

import { h, field, fill, clone, segmented, register, tenorWords } from "./ui.js";
import { registerEditor, one, flat, editor } from "./form.js";
import { leafSource } from "./widgets.js";
import { varyBy } from "./varies.js";
import { kitRow } from "./premiums.js";
import { dropdown } from "./kit.js";

const given = (x) => x !== undefined && x !== null && x !== "";

// A rule's value (inside the rules editor): the rate widget as it is.
register("v_rate", (def, value, onChange, ctx) => field({ ...def, kind: "rate" }, value, onChange, ctx));

// written is a block as the file holds it: a plain rate as the number,
// anything else the map; null when nothing is set (the key left out).
function written(v) {
  const out = {};
  for (const [k, x] of Object.entries(v)) if (given(x)) out[k] = x;
  const keys = Object.keys(out);
  if (!keys.length) return null;
  if (keys.length === 1 && typeof out.rate === "number") return out.rate;
  return out;
}

// blockOf is one rule's value as the parts' object.
const blockOf = (x) => (x && typeof x === "object" && !Array.isArray(x) ? clone(x) : given(x) ? { rate: x } : {});

export function rateRows(f, value, onChange, ctx, o = {}) {
  const box = h("div", { class: "krowset rate-rows", "data-rate": f.key });
  let rules = Array.isArray(value) && value.length ? clone(value) : null;
  const emit = () => onChange(rules);
  const tenors = (ctx.choices && ctx.choices.tenors) || [];
  const draw = () => {
    const single = rules === null ? {} : one(rules);
    if (single === undefined) {
      // Varies by policy: the rules editor, each rule the rate widget.
      fill(box, h("div", { class: "row wide", "data-rate-varied": "" }, editor("varies")(f, rules, (r) => { rules = r; emit(); }, ctx)));
      return;
    }
    // On a sensitivity's page (o.sens: a strategy's cash rate, SN3a) each
    // part has its Base: the base's block's (form.js partSens). The value
    // shown is the base's block with the sensitivity's parts over it (a
    // part it blanks, null, gone); a save writes only the parts it
    // changes (the file merges them over the base's), a part it drops
    // as none.
    const bv = o.sens && ctx.sensPart ? blockOf(one(Array.isArray(ctx.sensBase) ? ctx.sensBase : given(ctx.sensBase) ? flat(ctx.sensBase) : []) ?? null) : null;
    const v = bv ? Object.assign(clone(bv), blockOf(single)) : blockOf(single);
    if (bv) for (const k of Object.keys(v)) if (v[k] === null) delete v[k];
    const changedParts = () => {
      const d = {};
      for (const k of new Set([...Object.keys(v), ...Object.keys(bv)])) if (JSON.stringify(v[k] ?? null) !== JSON.stringify(bv[k] ?? null)) d[k] = v[k] ?? null;
      return d;
    };
    const put = (redraw) => {
      const w = written(v);
      rules = w === null ? null : flat(w);
      if (bv) {
        const d = changedParts();
        onChange(Object.keys(d).length ? flat(d) : rules);
      } else emit();
      if (redraw) draw();
    };
    const vary = (at) => varyBy(at, ctx, written(v) ?? 0, (next) => { rules = next || flat(written(v) ?? 0); emit(); draw(); });
    const partOf = (key, words) => (bv ? ctx.sensPart(key, bv[key] ?? null, v[key] ?? null, (x) => { if (given(x)) v[key] = x; else delete v[key]; put(true); }, words) : null);
    // leaf is a number of the block as the standard field.
    const leaf = (key, label, blank, unit, sub) => {
      const el = leafSource(label, v[key], (x) => {
        const was = typeof v[key] === "number" || v[key] === undefined;
        if (given(x)) v[key] = x; else delete v[key];
        put(typeof x !== "number" || !was);
      }, { unit, blank, ctx, vary, varyNote: "", sens: partOf(key, typeof (bv || {})[key] === "number" ? String(bv[key]) : undefined) });
      return kitRow(label, el, { sub, error: undefined, attrs: { "data-part": key, "data-rate-part": key } });
    };
    const isTenor = given(v.tenor);
    const rows = [];
    if (o.lead) rows.push(...o.lead);
    // (On a sensitivity's page, Base first: the base's way, its block back.)
    const bTenor = bv ? given(bv.tenor) : false;
    const srcSens = bv ? ctx.sensPart("source", bTenor ? "tenor" : "rate", isTenor ? "tenor" : "rate", () => { for (const k of Object.keys(v)) delete v[k]; Object.assign(v, clone(bv)); put(true); },
      bTenor ? "From the scenarios" : "A fixed rate") : null;
    const source = segmented(f.name + ": source", [["rate", "A fixed rate"], ["tenor", "From the scenarios"]], isTenor ? "tenor" : "rate", (m) => {
      if (m === "rate") { delete v.tenor; delete v.scalar; delete v.spread; } else { delete v.rate; v.tenor = tenors[0] || "5y"; }
      put(true);
    }, srcSens ? { sensitivity: srcSens } : undefined);
    rows.push(kitRow(o.sourceLabel || "Rate is", source, { attrs: { "data-rate-part": "source" } }));
    if (isTenor) {
      const opts = [...new Set([v.tenor, ...tenors])];
      // On a sensitivity's page the tenor is the kit's choice, Base first.
      const tSens = bv ? ctx.sensPart("tenor", bv.tenor ?? null, v.tenor ?? null, (x) => { if (given(x)) v.tenor = x; else delete v.tenor; put(true); }, given(bv.tenor) ? String(bv.tenor) : undefined) : null;
      const pick = tSens ? dropdown(f.name + ": tenor", opts.map((t) => [t, tenorWords(t)]), v.tenor, (t) => { v.tenor = t; put(true); }, { sensitivity: tSens })
        : h("select", { "aria-label": f.name + ": tenor", "data-key": "tenor", onchange: (e) => { v.tenor = e.target.value; put(false); } },
          opts.map((t) => h("option", { value: t, text: tenorWords(t), selected: t === v.tenor })));
      rows.push(kitRow(o.tenorLabel || "Scenario tenor", pick, { sub: true, attrs: { "data-rate-part": "tenor" } }));
      rows.push(leaf("scalar", "× the tenor's rate", "1", "×", true));
      rows.push(leaf("spread", "Spread", "0", "rate / year", true));
    } else {
      rows.push(leaf("rate", o.rateLabel || f.name, o.blank ?? f.blank ?? "0", "rate / year", true));
    }
    if (f.floor) rows.push(leaf("floor", f.floor.name, "no floor", "rate / year", true));
    fill(box, ...rows);
  };
  draw();
  return box;
}

registerEditor("rate_rows", rateRows);

// rate_source: a rate given as a fixed rate or a scenario tenor's (a
// strategy's cash and borrowing rates, kind rate_source: a number or
// {tenor, scalar, spread}) as rateRows draws a v_rate's, its parts each
// with their Base on a sensitivity's page (SN3a §3.1).
registerEditor("rate_source", (f, value, onChange, ctx) => rateRows({ ...f, floor: null }, given(value) ? flat(value) : null,
  (rules) => onChange(rules === null ? null : one(rules) ?? null), ctx, { sens: true }));
