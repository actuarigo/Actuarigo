// The In-force and Varies by… sources of a table file's standard field
// (UI03, ui.js tableField), which ui.js can't import (these modules import
// it): the in-force file's columns, the codes dialog, the codes' words and
// the field picker.
//
// In-force reads which table a policy uses from a column of codes: the
// column made an attribute (declared as text when nothing reads it), each
// code mapped to a table file or a flat rate, and any other code to one
// (assumptions/varying.go: {from_inforce: col, codes: {A: a.csv, B:
// 0.002}, default: ...}). A table given inside a block (a rider's rate,
// {table, scalar}) takes no codes: its field writes the same mapping as a
// rule per code (itempage.js tableRulesField).

import { h, button, modal, num, tableHooks, isFlatRate, basename, browseTable, NO_FLAT_RATE } from "./ui.js";
import { tableAtRest, flat } from "./form.js";
import { varyBy, variesEditor } from "./varies.js";
import { attrReading, attrColumn, declareColumnAs } from "./widgets.js";
import { relTable } from "./kit.js";

tableHooks.atRest = tableAtRest;

// columns are the in-force file's columns by header, a column blank in
// every record grayed (codes are text, so a column of no numbers is one).
tableHooks.columns = (ctx) => {
  const s = ctx.summary;
  if (!ctx.line || !s || s.error || !Array.isArray(s.columns)) return [];
  const facts = s.column_facts || {};
  return s.columns.map((c) => (facts[c] && !facts[c].filled ? { value: c, label: c, disabled: true, small: "blank in every record" } : { value: c, label: c }));
};

// shown is a code's table as the page writes it: #name for a file, the
// rate for a flat rate.
const shown = (v) => (v === undefined || v === null || v === "" ? "" : isFlatRate(v) ? String(v) : "#" + basename(String(v)).replace(/\.csv$/i, ""));

// codesWords are the column read and the line under the label: "GI:
// 0.01 · SI: #si · any other: #si".
tableHooks.codesWords = (ctx, raw) => {
  const header = attrColumn(ctx.summary, raw.from_inforce);
  const parts = Object.keys(raw.codes || {}).sort().map((c) => `${c}: ${shown(raw.codes[c])}`);
  if (raw.default !== undefined && raw.default !== null && raw.default !== "") parts.push(`any other: ${shown(raw.default)}`);
  return { header, text: parts.join(" · ") };
};

// codes asks which table each code of the column reads: a row per code
// the file holds (and per code already mapped), each a table file or a
// flat rate, and the table of any other code (blank: such a record stops
// the run). Resolves to the read, or undefined when canceled.
tableHooks.codes = async (ctx, header, raw) => {
  const s = ctx.summary;
  let attr = attrReading(s, header) || ((s && s.attr_names) || []).find((a) => a === header);
  if (!attr) attr = await declareColumnAs(ctx, header, false);
  if (!attr) return undefined;
  const now = raw && raw.from_inforce === attr ? raw : { codes: {} };
  const dim = ctx.summary && ctx.summary.dims && ctx.summary.dims[attr];
  const inFile = dim && !dim.many ? (dim.values || []).map(String).filter((x) => x !== "") : [];
  const names = [...new Set([...inFile, ...Object.keys(now.codes || {})])].sort();
  const dir = ctx.dir || "";
  const rows = h("div", { class: "codes" });
  const entry = (code, v) => {
    const codeIn = h("input", { type: "text", value: code, "aria-label": "Code", "data-code": "", placeholder: "code", spellcheck: false });
    const valIn = h("input", { type: "text", value: v === undefined || v === null ? "" : String(v), "aria-label": `Table for ${code || "the code"}`, "data-code-table": "",
      placeholder: ctx.noFlatRate ? "a table file" : "a table file, or a flat rate", spellcheck: false });
    const pick = button("Choose…", async () => { const p = await browseTable(dir, isFlatRate(valIn.value) ? "" : valIn.value, "Table for " + (codeIn.value || "the code")); if (p) valIn.value = relTable(dir, p); }, "small");
    return h("div", { class: "row", "data-code-row": "" }, codeIn, valIn, pick);
  };
  for (const c of names) rows.append(entry(c, now.codes[c]));
  const other = h("input", { type: "text", value: now.default ?? "", "aria-label": "Any other code", "data-code-default": "", placeholder: "blank: a record with another code stops the run", spellcheck: false });
  // ctx.noFlatRate: the input takes only a table file (the bonus cash
  // value table): a rate typed for a code is said, and the codes not used.
  const flatNote = h("p", { class: "errtext", "data-codes-err": "", hidden: true });
  const body = [h("p", { text: ctx.noFlatRate ? `Which table each code of ${header} reads: a table file.` : `Which table each code of ${header} reads: a table file, or one rate in place of the table.` }), rows,
    button("+ Add a code", () => rows.append(entry("", "")), "link small", { "data-code-add": "" }),
    h("div", { class: "row" }, h("span", { text: "Any other code" }), other), flatNote];
  const flatTyped = () => [...rows.querySelectorAll("[data-code-table]"), other].some((i) => isFlatRate(i.value.trim()));
  const check = () => {
    if (!ctx.noFlatRate || !flatTyped()) return true;
    flatNote.hidden = false;
    flatNote.textContent = NO_FLAT_RATE + " for each code.";
    return false;
  };
  const ok = await modal({ title: "Tables by " + header, wide: true, body, actions: [{ label: "Cancel" }, { label: "Use these", primary: true, value: true, run: check }] });
  if (!ok) return undefined;
  const val = (t) => (isFlatRate(t) ? num(t) : t.trim());
  const codes = {};
  for (const r of rows.querySelectorAll("[data-code-row]")) {
    const c = r.querySelector("[data-code]").value.trim();
    const t = r.querySelector("[data-code-table]").value.trim();
    if (c && t) codes[c] = val(t);
  }
  if (!Object.keys(codes).length) return undefined;
  const out = { from_inforce: attr, codes };
  if (other.value.trim()) out.default = val(other.value.trim());
  return out;
};

// varyBy opens the field picker: a field the file lists gives a branch
// per value, each the table it had; anything else the rules editor in
// place, on the field picked.
tableHooks.varyBy = (anchor, ctx, def, value, box) => {
  varyBy(anchor, ctx, value ?? null, (rules, d) => {
    if (rules) return ctx.form.setValue(def.key, rules);
    box.replaceChildren(variesEditor(def, flat(value ?? null), (v) => ctx.form.setValue(def.key, v, false), { ...ctx, tableWhole: false, legacy: true, startVary: d }));
  });
};
