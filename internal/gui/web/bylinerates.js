// bylinerates.js: a number per name, written as a map of name to number:
// the financials' earned rate by product (nier_by_line, by_line_rates: a
// row per line of the run, the layout item's options) and a strategy's
// mix (weights by bond, targets by bucket: map_rates, the names those of
// the list its layout item's Fields name). A row per name, each the
// standard source field (widgets.js leafSource; on a sensitivity's page
// with its Base, form.js partSens: what the base gives the name). The map
// is written with the names given a number only; none, the key left out.
// Its loaders read a number per name and nothing else (map[string]float64),
// so a row offers no column, table or rules (NUMBER_ONLY).

import { h, fill, clone, pctText, decimalText } from "./ui.js";
import { registerEditor } from "./form.js";
import { leafSource } from "./widgets.js";
import { kitRow } from "./premiums.js";

const NUMBER_ONLY = { columns: false, tables: false, varies: false };

// mapRows draws o.names' rows over the map o.value; o.set(map) gets it
// back (null: none). o: unit, blank, ctx, base (the base's map, on a
// sensitivity's page), id (its parts' prefix), words(x) a base number in
// words.
export function mapRows(o) {
  const box = h("div", { class: "krowset", "data-by-line": o.key || "" });
  const v = o.value && typeof o.value === "object" && !Array.isArray(o.value) ? clone(o.value) : {};
  const base = o.base && typeof o.base === "object" && !Array.isArray(o.base) ? o.base : {};
  const ctx = o.ctx || {};
  const names = [...o.names, ...Object.keys(v).filter((n) => !o.names.includes(n))];
  const emit = () => o.set(Object.keys(v).length ? clone(v) : null);
  const put = (n, x) => { if (x === null || x === undefined || x === "") delete v[n]; else v[n] = x; emit(); };
  const words = o.words || decimalText;
  const draw = () => fill(box, ...names.map((n) => {
    const sens = ctx.sensPart ? ctx.sensPart((o.id || "") + n, base[n] ?? null, v[n] ?? null, (x) => { put(n, x); draw(); }, typeof base[n] === "number" ? words(base[n]) : undefined) : null;
    const el = leafSource(n, v[n] ?? null, (x) => put(n, x), { unit: o.unit, blank: o.blank, ctx, sens, only: NUMBER_ONLY, redraw: draw });
    return kitRow(n, el, { attrs: { "data-part": n } });
  }));
  draw();
  return box;
}

// The earned rate by product: a row per line of the run.
registerEditor("by_line_rates", (f, value, onChange, ctx) => mapRows({ key: f.key, names: (f.options || []).map((o) => (o && typeof o === "object" ? o.value : o)),
  value, set: onChange, unit: "rate / year", blank: "the net investment earned rate", ctx, base: ctx.sensBase, words: pctText }));

// namesOf are the names of a list's items (a strategy's bonds, its
// buckets).
export const namesOf = (list) => (Array.isArray(list) ? list.map((x) => x && x.name).filter(Boolean) : []);

// A strategy's mix: a share per bond or bucket (the list f.reads names).
registerEditor("map_rates", (f, value, onChange, ctx) => mapRows({ key: f.key, names: namesOf((ctx.values || {})[(f.reads || [])[0]]),
  value, set: onChange, unit: f.unit_tab || "share", blank: "none", ctx, base: ctx.sensBase }));
