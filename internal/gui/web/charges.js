// charges.js: UL and IUL › COI and charges on the kit (UI01_3c;
// internal/gui/charges.go). Two layout widgets:
//
// paired: a charge and its guaranteed maximum (the item's max key),
// each is the standard field (a schedule by policy year a Table opening
// its table page, TB3), the maximum a sub-row under the charge (blank: no
// guaranteed maximum, as the loader reads it).
//
// coi_max: the guaranteed maximum COI table's row (a table source field
// with its page), then, while current rates are above it somewhere, the
// amber tag "N cells above guaranteed max — capped at guaranteed when run"
// with Show, which opens the current table's page at the first such cell.
// N comes from the server's comparison (POST /api/charges/coi-check), the
// engine's own (projection.COIAgainstMaximum).

import { h, field, fill, decimalText, pctText } from "./ui.js";
import { registerEditor, editor, flat, one, tableAtRest } from "./form.js";
import { fieldEditor } from "./editors.js";
import { sourceField, sourceMenu, blankShort, tablePart } from "./kit.js";
import { api } from "./api.js";

// summary is a list by policy year in one line: "0.06 years 1–10, then
// 0.03", "0.05 every year"; none: empty's words (the secondary guarantees'
// read-back lines, guarantees.js).
export function summary(v, empty, rate = false) {
  const word = rate ? pctText : decimalText;
  if (!Array.isArray(v) || !v.length) return empty;
  const runs = [];
  v.forEach((x, i) => {
    const last = runs[runs.length - 1];
    if (last && String(last.v) === String(x)) last.to = i + 1;
    else runs.push({ v: x, from: i + 1, to: i + 1 });
  });
  if (runs.length === 1) return word(runs[0].v) + " every year";
  const head = runs.slice(0, -1).map((r) => `${word(r.v)} ${r.from === r.to ? "year " + r.from : `years ${r.from}–${r.to}`}`);
  const show = head.length > 3 ? [...head.slice(0, 3), "…"] : head;
  return show.join(", ") + ", then " + word(runs[runs.length - 1].v);
}

function pairedInput(f, value, onChange, ctx) {
  const form = ctx.form;
  const g = form && form.fields.find((x) => x.key === f.max);
  const box = h("div", { class: "krowset kpaired", "data-paired": f.key });
  const name = f.name;
  const maxValue = () => (g ? form.values()[g.key] : null);
  const setMax = (v) => form.setValue(g.key, v, false);
  // The maximum's context: its own field and table page and, in a sensitivity, its own
  // state (Base words, preview, picks, restore), never the charge's.
  const maxCtx = g ? { ...ctx, ...tablePart(g.key), field: g, ...(form.sensCtx ? form.sensCtx(g.key) : {}) } : null;

  // UI03: the charge and its guaranteed maximum are each the standard
  // source field (Default · Value · In-force · Table · Varies by…), the
  // maximum a sub-row under it.
  const std = editor("varied");
  box.append(std(f, value, onChange, { ...ctx, name }));
  if (g) {
    const mx = std({ ...g, name: "Guaranteed maximum", blank: g.blank || "none" }, maxValue(), setMax, { ...maxCtx, name: "Guaranteed maximum", sub: true });
    mx.dataset.pair = "max";
    box.append(mx);
  }
  box.dataset.view = "standard";
  return box;
}

// coiMax draws the guaranteed maximum COI table's row and the tag under
// it, asked again (debounced) after a change to any COI key.
function coiMax(f, value, onChange, ctx) {
  const box = h("div", { class: "krowset", "data-coi-max": f.key });
  const p = f.key.replace(/coi\.guaranteed_table$/, "");
  const label = h("div", { class: "lbl" }, h("span", { text: f.name }));
  const row = h("div", { class: "field row", "data-key": f.key }, label);
  // The guaranteed table's row is the field's own editor, as the current
  // table's: the standard table field (UI03: Default, Value (a flat rate
  // per 1,000), In-force codes, Table, Varies by…), or, while the table
  // varies by policy, its rules.
  const vary = h("div", { class: "vary" });
  label.append(vary);
  // On a sensitivity the rules' way back to Base, or to none (Default).
  if (ctx.sensitivity && !tableAtRest(value)) {
    box.append(h("div", { class: "row", "data-coi-max-source": "" }, h("div", { class: "lbl" }, h("span", { text: f.name })),
      sourceField({ name: f.name, mode: "varies", value: `${value.length} ${value.length === 1 ? "rule" : "rules"}`, unit: f.unit_tab || "per 1,000", sensitivity: ctx.sensitivity, pick: true,
        menu: async () => ({ items: sourceMenu({ mode: "varies", blank: blankShort(f.blank || "none"), noValue: true, columns: false, varies: { on: true } }).items, pick: () => {} }) })));
    label.firstChild.textContent = "";
  }
  row.append(fieldEditor({ ...f, widget: undefined, unit_tab: f.unit_tab || "per 1,000" }, value, (x) => { onChange(x); soon(); }, ctx, { layout: true, name: f.name, vary }).widget);
  const tagRow = h("div", { class: "row overmax hidden", "data-over-max": "" });
  box.append(row, tagRow);
  const keys = ["coi.table", "coi.guaranteed_table", "coi.scalar", "coi.additive", "coi.rating", "coi.flat_extra", "coi.rate_basis", "coi.guaranteed_rate_basis"].map((k) => p + k);
  let timer = null, asked = 0;
  const ask = async () => {
    const n = ++asked;
    const vals = Object.fromEntries(keys.map((k) => [k, ctx.values[k] ?? null]));
    const r = await api.coiCheck(ctx.docPath, ctx.product, vals).catch(() => null);
    if (n !== asked || !r || !box.isConnected) return;
    const cells = (r.grid || []).length;
    ctx.warn && ctx.warn("coi-max:" + f.key, cells ? 1 : 0);
    tagRow.classList.toggle("hidden", !cells);
    if (!cells) { fill(tagRow); return; }
    const first = r.grid[0];
    const cur = ctx.tableHref ? ctx.tableHref.replace(/guaranteed_coi_table$/, "coi_table") : null;
    fill(tagRow, h("span", { class: "tag kwarn", "data-over-count": String(cells), text: `${cells} ${cells === 1 ? "cell" : "cells"} above guaranteed max — capped at guaranteed when run` }),
      cur ? h("a", { class: "link", href: `${cur}?cell=${first[0]},${first[1]}`, "data-over-show": "", text: "Show" }) : null);
  };
  const soon = () => { clearTimeout(timer); timer = setTimeout(ask, 150); };
  if (ctx.form) ctx.form.onChange((k) => { if (keys.includes(k)) soon(); });
  setTimeout(ask, 0);
  return box;
}

registerEditor("paired", pairedInput);
registerEditor("coi_max", coiMax);
