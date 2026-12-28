// Field editors consume schema and layout metadata. The form supplies
// the change handler and wraps the result with labels and diagnostics.
import { h, field, isVarying } from "./ui.js";
import { listWord } from "./kit.js";
import { leafSchedule } from "./widgets.js";

const editors = { composite: null, list: null, varies: null, varied: null };

// registerEditor("composite" | "list" | "varies", fn), a decrement's own
// editor ("composite.mortality"), or a layout item's
// widget (a page of its own for one field: "index_strategies"), or a table
// block's (fn(block, entries, ctx): the UL charges, "charges"; the
// commissions' schedule, "commissions"; the expenses in use, "expenses"),
// or a feature's hook, "feature:<name>": fn({on, before (its keys' values
// before), values, docKey, allLines, mark(key)}) after the switch has set
// its keys, to put right a value of another key they shape (the shock
// lapse's rates: lapse.js).
export function registerEditor(kind, fn) { editors[kind] = fn; }
// editor is a registered editor (a widget handing a value on: the varies-by
// editor).
export const editor = (kind) => editors[kind];

// The value a Varying field holds with no rules: one rule for every policy.
export const flat = (v) => [{ when: {}, value: v }];

// tableAtRest is whether a table key's rules are drawn by the standard
// table source field (UI03): blank, one table or flat rate for every
// policy, or one read of in-force codes ({from_inforce, codes}).
export const tableAtRest = (rules) => rules == null || (Array.isArray(rules) && (rules.length === 0 || (rules.length === 1 && rules[0] && Object.keys(rules[0].when || {}).length === 0 &&
  (rules[0].raw == null ? ["string", "number"].includes(typeof rules[0].value) || rules[0].value == null : typeof rules[0].raw === "object" && !!rules[0].raw.from_inforce && !!rules[0].raw.codes))));

// one: a Varying value's single value for every policy, or undefined.
export const one = (rules) => (Array.isArray(rules) && rules.length === 1 && rules[0] && rules[0].raw == null && Object.keys(rules[0].when || {}).length === 0 ? rules[0].value : undefined);

// yearLists reports whether a schedule's rules are each a list by year, or
// give no value (records left at the blank: a sensitivity's row on Base over
// a product that leaves the key blank), one of them at least a list.
export const yearLists = (rules) => Array.isArray(rules) && rules.some((r) => r && Array.isArray(r.value)) &&
  rules.every((r) => r && typeof r === "object" && (Array.isArray(r.value) ? r.raw === undefined : r.value == null && r.raw == null));

// formOf is the form a widget's context is of, one object for as long as the
// page is open (ctx.form is a new one each time the form is drawn).
export const formOf = (ctx) => (ctx.form && ctx.form.id) || ctx.form;

export function fieldEditor(f, value, setF, ctx, { layout, match, advanced, sens, name, vary, redraw }) {
  // A widget drawing other fields too (a sentence over three keys) is
  // not used while searching: each field is drawn on its own.
  // A varied input on a kit page (f.varied): its own rows (variedInput);
  // a choice that can vary (v_choice) always: the choice source field.
  // A varied schedule too (UI03): the standard field, a list by year a
  // Table opening its table page (TB3).
  // (In sensitivity mode a number the product page draws as a pick of
  // its options stays that pick, with Base first; a charge with its
  // guaranteed maximum, f.max, stays its pair, each row the standard
  // field with its own state: charges.js.)
  // Searching too, a number or schedule read whole from a table or a column
  // (the rules editor shows those, but edits none), and one on a
  // sensitivity (the rules editor has no Base).
  const found = !!match && /^v_(number|vector|vector_ending)$/.test(f.kind) && !(f.widget && !f.draws) &&
    (!!sens || (Array.isArray(value) && value.length === 1 && value[0]?.raw != null));
  const varied = !!(((f.varied || (sens && !f.pick && !f.options && !f.max)) && (f.kind === "v_number" || (f.kind === "v_vector" || f.kind === "v_vector_ending") && !f.widget) || f.kind === "v_choice" || found) && layout && editors.varied && (!match || found) && isVarying(f));
  // A table file (UI03): the standard table source field, while it is
  // one table, one flat rate, blank or read by in-force codes (ui.js
  // tableField); its rules editor while it varies by policy.
  const tableOne = !!(layout && f.kind === "v_path" && !f.widget && !match && tableAtRest(value));
  // A plain list by year with a grid word of its own (an asset class's
  // default multiplier by projection year, f.grid): the standard source
  // field (widgets.js leafSchedule, its list only), on Table its table
  // page (TB3).
  // (In sensitivity mode with the field's sensitivity states: an asset
  // stress's multiplier by projection year, SN3a §2.2.)
  if (layout && f.grid && f.kind === "vector" && !match) {
    const ls = leafSchedule(name, value, (x, quiet) => { setF(x === null ? null : x); if (!quiet) redraw(); },
      { unit: f.unit_tab || f.unit || "", blank: f.blank || "", ctx, gridLabel: listWord(f), tableHref: ctx.pageHref, inherited: ctx.inherited, sens,
        listOnly: { columns: "Not read from the holdings file", varies: "The same for every holding" } });
    return { widget: ls, schedule: true };
  }
  let widget;
  if (varied) widget = editors.varied(f, value, setF, { ...ctx, name });
  else if (tableOne) widget = field(f, one(value || []) ?? null, (x) => setF(x === null || x === "" ? null : flat(x)), { ...ctx, tableWhole: true });
  else if (f.widget && editors[f.widget] && !(match && f.draws)) widget = editors[f.widget](f, value, setF, { ...ctx, advanced, varyHost: vary });
  else if (f.item && editors.list) widget = editors.list(f, value, setF, ctx);
  else if (f.item) widget = h("pre", { class: "preview", text: JSON.stringify(value, null, 1) });
  else if (isVarying(f) && editors.varies) widget = editors.varies(f, value, setF, { ...ctx, headHost: vary });
  else if (isVarying(f)) {
    const v = one(value);
    widget = v !== undefined || value == null ? field(f, v, (x) => setF(flat(x)), ctx) : h("div", { class: "muted small", text: "Varies by policy (" + value.length + " rules)" });
  } else widget = field(f, value, setF, ctx);
  const custom = layout && f.widget && editors[f.widget] && !match;
  return { widget, rows: varied || (custom && f.rows), groups: custom && f.groups };
}
