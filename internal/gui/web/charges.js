// charges.js: UL and IUL › COI and charges on the kit (UI01_3c;
// internal/gui/charges.go). Two layout widgets:
//
// paired: a charge and its guaranteed maximum (the item's max key). A
// scalar is two source fields of equal width side by side, the second
// tabbed Max (blank: no guaranteed maximum, as the loader reads it); on a
// kit page each is the standard field (a schedule by policy year a Table
// opening its table page, TB3). Varies by… (the scalar's source menu)
// opens today's rules editor for both keys, as does a value that already
// varies by policy.
//
// coi_max: the guaranteed maximum COI table's row (a table source field
// with its page), then, while current rates are above it somewhere, the
// amber tag "N cells above guaranteed max — capped at guaranteed when run"
// with Show, which opens the current table's page at the first such cell.
// N comes from the server's comparison (POST /api/charges/coi-check), the
// engine's own (projection.COIAgainstMaximum).

import { h, button, field, fill, num, decimalText, pctText } from "./ui.js";
import { registerEditor, editor, flat, one } from "./form.js";
import { sourceField, shortUnit } from "./kit.js";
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

// single is a Varying value's one value for every policy ({ok, v}): ok
// false when it varies by policy or is read from the in-force file.
const single = (v) => {
  if (v === null || v === undefined) return { ok: true, v: null };
  const x = one(v);
  if (x === undefined || (x !== null && typeof x === "object" && !Array.isArray(x))) return { ok: false };
  return { ok: true, v: x };
};

// kitRow is a row: its label (and error line), its controls.
const kitRow = (label, controls, attrs = {}) => h("div", { class: "row", ...attrs },
  h("div", { class: "lbl" }, h("span", { text: label }), h("div", { class: "errtext", "data-num-err": "" })), controls);

// rulesOpen are the paired inputs drawn as rules editors, by key: a
// redraw keeps them.
const rulesOpen = new Set();

function pairedInput(f, value, onChange, ctx) {
  const form = ctx.form;
  const g = form && form.fields.find((x) => x.key === f.max);
  const box = h("div", { class: "krowset kpaired", "data-paired": f.key });
  const name = f.name;
  const maxValue = () => (g ? form.values()[g.key] : null);
  const setMax = (v) => form.setValue(g.key, v, false);
  const a = single(value), b = g ? single(maxValue()) : { ok: true, v: null };
  // The maximum's context: its own field and, in a sensitivity, its own
  // state (Base words, preview, picks, restore), never the charge's.
  const maxCtx = g ? { ...ctx, field: g, ...(form.sensCtx ? form.sensCtx(g.key) : {}) } : null;

  // UI03: the charge and its guaranteed maximum are each the standard
  // source field (Default · Value · In-force · Table · Varies by…), the
  // maximum a sub-row under it.
  const std = editor("varied");
  if (std) {
    box.append(std(f, value, onChange, { ...ctx, name }));
    if (g) {
      const mx = std({ ...g, name: "Guaranteed maximum", blank: g.blank || "none" }, maxValue(), setMax, { ...maxCtx, name: "Guaranteed maximum", sub: true });
      mx.dataset.pair = "max";
      box.append(mx);
    }
    box.dataset.view = "standard";
    return box;
  }

  // The rules editor for both keys (varies by policy).
  const rules = () => {
    const ed = editor("varies");
    const one_ = (def, v, set, label) => h("div", { class: "row wide", "data-pair-rules": def.key },
      h("div", { class: "lbl" }, h("span", { text: label })), ed(def, v, set, { ...(def === g ? maxCtx : ctx), field: def, legacy: true }));
    box.append(one_(f, value, onChange, name),
      g ? one_(g, maxValue(), setMax, "Guaranteed max") : null);
    box.dataset.view = "rules";
  };
  if (rulesOpen.has(f.key) || !a.ok || !b.ok) { rules(); return box; }
  const toRules = () => { rulesOpen.add(f.key); fill(box); rules(); };

  // Two source fields of equal width: Value, and Max (blank: none).
  const say = (el, msg) => {
    el.classList.toggle("err", !!msg);
    const m = box.querySelector("[data-num-err]");
    if (m) m.textContent = msg;
  };
  const check = (t) => {
    const x = num(t);
    if (Number.isNaN(x)) return [x, `Must be a number — you typed ${t.trim()}`];
    if (x !== null && f.share && (x < 0 || x > 1)) return [x, `Must be between 0 and 1 — you typed ${t.trim()}`];
    return [x, ""];
  };
  const unit = shortUnit(f);
  const curEl = sourceField({ name, value: a.v === null ? "" : decimalText(a.v), unit, inherited: !!ctx.inherited, blankMeaning: f.blank,
    placeholder: f.default != null && typeof f.default !== "object" ? String(f.default) : "",
    more: [{ label: "Varies by…", run: () => toRules() }],
    onValue: (t) => { const [x, msg] = check(t); say(curEl, msg); if (!Number.isNaN(x)) onChange(flat(x)); } });
  curEl.dataset.pair = "current";
  const maxEl = g ? sourceField({ name: name + ", guaranteed max", tab: "Max", value: b.v === null ? "" : decimalText(b.v), unit, placeholder: "none",
    inherited: !!(form.inherited && form.inherited(g.key)),
    onValue: (t) => { const [x, msg] = check(t); say(maxEl, msg); if (!Number.isNaN(x)) setMax(x === null ? null : flat(x)); } }) : null;
  if (maxEl) maxEl.dataset.pair = "max";
  box.append(kitRow(name, h("div", { class: "pair" }, curEl, maxEl), { "data-pair-row": f.key }));
  box.dataset.view = "scalar";
  return box;
}

// coiMax draws the guaranteed maximum COI table's row and the tag under
// it, asked again (debounced) after a change to any COI key.
function coiMax(f, value, onChange, ctx) {
  const box = h("div", { class: "krowset", "data-coi-max": f.key });
  const p = f.key.replace(/coi\.guaranteed_table$/, "");
  const label = h("div", { class: "lbl" }, h("span", { text: f.name }));
  const row = h("div", { class: "field row", "data-key": f.key }, label);
  // The guaranteed table's row is the standard table field (UI03): Default,
  // Value (a flat rate per 1,000), In-force codes, Table, Varies by….
  row.append(field({ ...f, unit_tab: f.unit_tab || "per 1,000" }, single(value).v, (x) => { onChange(x === null || x === "" ? null : flat(x)); soon(); }, { ...ctx, tableWhole: true }));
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
