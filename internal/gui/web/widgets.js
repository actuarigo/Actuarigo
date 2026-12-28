// widgets.js: the widgets for values that are small blocks of their own: a
// rate source, a market value adjustment (dynamic lapse:
// lapse.js), an ART scale, an index reference, a corridor, name -> number
// maps and ordered name -> file pairs. Each edits a plain object and calls
// onChange with a copy. Labels here are the parts' plain names; the values'
// keys are the file's.

import { liveName } from "./dom.js";
import { h, button, field, register, listHooks, yamlInput, fill, declareAttribute, askSharedFormat, snake, num, typing, heldBefore, labelErr, pctText, checkNumber, segmented, toast, decimalText, tableChoices, browseTable, tenorWords, ownPart } from "./ui.js";
import { sourceField, blankShort, sourceMenu, listShape, listWord, tablePages, tablePart, relTable, readPicked } from "./kit.js";
import { api } from "./api.js";
import { shell } from "./shell.js";
import { readingColumn, drawnSet, pickSet } from "./picker.js";
import { one } from "./editors.js";

// sub(parts, obj, onChange, ctx): a small form over an object's keys. parts:
// [key, name, kind, extra]; extra.shown is what a key left out means (shown,
// not written), extra.help a line under the input, extra.note a line above
// it. A number of a block-valued assumption (ctx.field a v_ kind) may be
// read from the in-force file instead (leafNumber). base: on a sensitivity's
// page, the base's block (baseBlock): each number part is on Base while it is
// the base's (form.js partSens).
function sub(parts, obj, onChange, ctx, base) {
  const v = { ...(obj || {}) };
  const set = (k, x) => {
    if (x === null || x === "" || x === undefined) delete v[k];
    else v[k] = x;
    onChange({ ...v });
  };
  const leaves = ctx && ctx.field && /^v_/.test(ctx.field.kind);
  // partKey is a list part's key as its table page names it: the block's
  // place (ctx.tableKey: blockPlace) and the part's, or the block's own for
  // a part that is the whole table (extra.whole: an ART scale's rates); ""
  // with no place a table page reads (the part's ranges, then).
  const partKey = (key, extra) => {
    const base = ctx && ctx.tableKey ? ctx.tableKey : "";
    return !base ? "" : extra && extra.whole ? base : base + "." + key;
  };
  const inner = ctx;
  // On every product a choice not made is each product's own: none is marked.
  const unmarked = !!ownPart(ctx);
  // On a kit page, a number part is the standard source field (UI03,
  // leafSource): Default, Value, a column, a table, Varies by… (the whole
  // block, through its own field above).
  const box = h("div", { class: "fields" });
  const draw = () => fill(box, parts.map(([key, name, kind, extra]) => {
    const std = ctx && ctx.kit && /^(number|integer)$/.test(kind);
    const sched = ctx && ctx.kit && kind === "vector" && !!partKey(key, extra);
    const varyNote = "the whole block varies by policy: its Varies by";
    const el = std ? leafSource(name, v[key], (x, quiet) => {
      const was = typeof v[key] === "number" || v[key] === undefined;
      set(key, x);
      if (quiet) return;
      if (typeof x !== "number" || !was) draw();
    }, { place: partKey(key, extra), beside: (extra && extra.beside) || "", unit: (extra && extra.unit) || "", blank: (extra && extra.blank) || (extra && extra.shown != null ? String(extra.shown) : ""), ctx, varyNote,
      sens: base ? ctx.sensPart(key, base[key], v[key], (x) => set(key, x), typeof base[key] === "number" ? decimalText(base[key]) : undefined) : null,
      ...(kind === "integer" ? { show: (x) => String(x) } : {}) })
      : sched ? leafSchedule(name, v[key], (x, quiet) => { set(key, x); if (!quiet) draw(); },
        { unit: (extra && extra.unit) || "", blank: (extra && extra.blank) || "none", ctx, varyNote, reads: !!(extra && extra.reads), gridLabel: (extra && extra.word) || (extra && extra.vec_label ? "By " + extra.vec_label : "By policy year"),
          tableHref: tablePages.href && partKey(key, extra) ? tablePages.href(partKey(key, extra)) : null })
        : null;
    return h("div", { class: "field", "data-part": key, "data-table-key": sched ? partKey(key, extra) : null }, h("span", { class: "label" }, h("span", { text: name }), el ? el.err : null),
      extra && extra.note ? h("div", { class: "note small", text: extra.note }) : null,
      el || field({ key, name, kind: leaves && /^(number|integer)$/.test(kind) ? "leaf_number" : kind, num_kind: kind, unmarked, ...(extra || {}) }, v[key] ?? (unmarked ? undefined : extra && extra.shown), (x) => set(key, x),
        kind === "vector" ? { ...inner, inRule: true } : kind === "rate_source" ? { ...inner, tableKey: partKey(key, extra) } : inner), // a list with no table page: its ranges
      extra && extra.help ? h("div", { class: "help", text: extra.help }) : null);
  }));
  draw();
  return box;
}

// baseBlock is the block the base has for a field drawn whole on one
// product's sensitivity page ({} where the base has none); null elsewhere,
// for a rule among several, and where the base's own varies by policy.
const baseBlock = (ctx) => {
  if (!ctx || !ctx.sensPart || ctx.inRule) return null;
  const b = Array.isArray(ctx.sensBase) ? one(ctx.sensBase) : ctx.sensBase ?? {};
  return b !== null && typeof b === "object" ? b : null;
};

// blockPlace is ctx for a block's parts with its place as a table page
// names it (ctx.tableKey): a widget's own, else the block's field's key
// when the block is that field's whole value (not a rule's among several,
// not a block inside an item); else none.
const blockPlace = (def, ctx) => ({ ...ctx, tableKey: ctx.tableKey !== undefined ? ctx.tableKey : ctx.field && def && ctx.field.key === def.key && !ctx.inRule ? def.key : "" });

// newColumn is the pickers' entry for a column of the file not used yet
// (declareColumn); canDeclare says whether a line's file has one.
export const newColumn = "\u0000new";
export const newColumnText = "A column not used yet…";
export const canDeclare = (ctx) => !!(ctx.line && ctx.summary && ctx.summary.layout && (ctx.summary.unused || []).length);

// declareColumn declares a column the line's in-force file has but nothing
// reads as an attribute (ui.declareAttribute), without leaving the page,
// then reads the line's summary afresh into ctx.summary (the object every
// field of the page holds). Resolves to the attribute's name, or undefined.
export async function declareColumn(ctx) {
  const name = await declareAttribute({ ...ctx.summary, line: ctx.line });
  if (!name) return undefined;
  return readingColumn(async () => { await summaryAfresh(ctx, false); return name; });
}

// columnWrite runs a column's write (its answer) after the page's writes
// before it, or now while the page is saving. A page being left does not wait
// for one that takes long (shell.untilLeaving).
async function columnWrite(write, inSave) {
  if (inSave) return write();
  let answer;
  await shell.queueSave(() => shell.untilLeaving(answer = write()));
  return answer;
}

// declareColumnAs declares one column of the line's in-force file as an
// attribute with no dialog (the Varies by list's other columns): named
// after its header in snake case (QNQ: qnq), kind: number when every
// filled cell is a number. When another line reads the format it asks
// first (askSharedFormat): change it for every product, or copy it for
// this one. A name the server refuses (one taken, or a header that makes
// no name) opens the dialog on that column, saying why. Resolves to the
// attribute's name, or undefined.
export const declareColumnAs = (ctx, column, number) => readingColumn(() => declareColumnAsNow(ctx, column, number));
async function declareColumnAsNow(ctx, column, number) {
  // An asset class's page: its link declares the column in the class's
  // holdings format.
  if (ctx.inforce && ctx.inforce.readColumn) return ctx.inforce.readColumn(column, number);
  const s = ctx.summary;
  const where = await askSharedFormat((s.used_by || []).filter((l) => l !== ctx.line));
  if (!where) return undefined;
  const opts = { kind: number ? "number" : "", copy: where === "copy" };
  let name = snake(column);
  try {
    await columnWrite(() => api.declareAttribute({ layout: s.layout, column, name, line: ctx.line, ...opts }));
  } catch (e) {
    name = await declareAttribute({ ...s, line: ctx.line }, column, { ...opts, error: e.message });
    if (!name) return undefined;
  }
  await summaryAfresh(ctx, opts.copy);
  return name;
}

// inforceColumns is the In-force part of a number input's source menu
// (UI01_6c §1): every column of the line's in-force file, in file order,
// by its header, with its type on the right (TB2a, D2: number, text, date,
// from the summary's column facts); a column with no numbers (every filled
// cell fails to read as one) or none filled is listed grayed with why.
// Entries are sourceField's {value, label, disabled, small, title}; []
// with no file.
export function inforceColumns(summary) {
  const s = summary;
  if (!s || s.error || !Array.isArray(s.columns)) return [];
  const facts = s.column_facts || {};
  return s.columns.map((c) => {
    const f = facts[c];
    // An every-product sensitivity's summary (SN2a §4.3): a column some
    // product's file lacks is grayed, naming the first.
    const lack = s.missing_in && s.missing_in[c];
    // ("not in the file of Commercial mortgage loans": a name that ends
    // in s takes no 's.)
    if (lack && lack.length) return { value: c, label: c, disabled: true, small: `not in the file of ${lack[0]}` };
    if (f && !f.filled) return { value: c, label: c, disabled: true, small: "blank in every record" };
    if (f && f.not_numbers >= f.filled) return { value: c, label: c, disabled: true, small: f.dates >= f.filled ? "date" : "text", title: "Not numbers: this input reads a number" };
    // A sensitivity's page reads only a column the format already reads
    // (it never changes the format, P9).
    if (s.unread && s.unread[c]) return { value: c, label: c, disabled: true, small: "not read yet", title: "Read it on the product's In-force page first: a sensitivity does not change the in-force format" };
    return { value: c, label: c, small: f ? "number" : "" };
  });
}

// attrColumn is the header an attribute reads (the summary's
// attr_columns), else its own name.
export const attrColumn = (summary, a) => (summary && summary.attr_columns && summary.attr_columns[a]) || a;

// attrReading is the declared attribute reading a column, by header
// (case aside), "" when none does.
export function attrReading(summary, header) {
  const ac = (summary && summary.attr_columns) || {};
  const h0 = String(header).toLowerCase();
  return Object.keys(ac).find((a) => String(ac[a]).toLowerCase() === h0) || "";
}

// readColumn makes a picked column (a header, from inforceColumns)
// readable per policy and resolves to the attribute reading it (UI01_6c
// §2): the attribute already reading it, else one declared now with no
// dialog (kind: number, named by the server from the header), alongside
// the standard field that reads it when one does. When another line
// reads the format it asks first (askSharedFormat). Undefined when
// canceled or refused (a toast says why).
export const readColumn = (ctx, header, inSave = false) => readingColumn(() => readColumnNow(ctx, header, inSave));
async function readColumnNow(ctx, header, inSave) {
  // An asset class's page: its link reads the column through an attribute
  // of the class's holdings format (from_holdings in its file).
  if (ctx.inforce && ctx.inforce.readColumn) return ctx.inforce.readColumn(header, true);
  const s = ctx.summary;
  const have = attrReading(s, header) || ((s && s.attr_names) || []).find((a) => a === header);
  if (have) return have;
  if (!ctx.line || !s || !s.layout) return undefined;
  const where = await askSharedFormat((s.used_by || []).filter((l) => l !== ctx.line));
  if (!where) return undefined;
  let r;
  try {
    r = await columnWrite(() => api.declareAttribute({ layout: s.layout, column: header, line: ctx.line, kind: "number", alongside: true, copy: where === "copy" }), inSave);
  } catch (e) {
    toast(e.message);
    return undefined;
  }
  await summaryAfresh(ctx, where === "copy");
  return r && r.name;
}

// columnWarnings are the lines under a row while its input reads a
// column (UI01_6c §3), from the file's own cells: the records that are
// not numbers (up to three named; the run stops on them), and, for a
// column a standard field reads through a scale or a code table, that the
// attribute reads the cell as written. Both are warnings, never errors.
export function columnWarnings(summary, header) {
  const f = summary && summary.column_facts && summary.column_facts[header];
  if (!f) return [];
  const out = [];
  if (f.not_numbers > 0 && f.not_numbers < f.filled) {
    const total = (f.filled + f.blanks).toLocaleString("en-US");
    const vals = (f.not_number_values || []).length ? ` (${f.not_number_values.join(", ")})` : "";
    out.push(`${f.not_numbers.toLocaleString("en-US")} of ${total} records are not numbers${vals}: the run stops on them`);
  }
  if (f.field && f.converted && f.example) {
    out.push(`Read as the file writes it (${f.example}), not as ${f.field.replace(/_/g, " ")} reads it (${f.read_as})`);
  }
  return out;
}

// columnWarningEls are columnWarnings as the row's warning lines.
export const columnWarningEls = (summary, header) => columnWarnings(summary, header).map((t) => h("div", { class: "help warn", "data-column-warn": "", text: t }));

// summaryAfresh reads the line's summary again into ctx.summary (the object
// every field of the page holds) and tells the page (the product page's
// columns not used) the line's file format changed; moved: the line now
// reads a copy of it (the model changed).
async function summaryAfresh(ctx, moved) {
  const s = ctx.summary;
  const fresh = await api.summary({ line: ctx.line }).catch(() => null);
  if (fresh) {
    for (const k of Object.keys(s)) delete s[k];
    Object.assign(s, fresh);
  }
  if (moved) shell.changed();
  window.dispatchEvent(new CustomEvent("inforce-format", { detail: { line: ctx.line } }));
}

// noFileYet: the page's line has no in-force file yet (not one that cannot
// be read); perPolicyHint is the line under an input that is read per
// policy from one.
export const noFileYet = (ctx) => !!(ctx && ctx.summary && ctx.summary.no_file);
export const perPolicyHint = () => h("div", { class: "help muted small", "data-per-policy-hint": "", text: "Can be read per policy once an in-force file is chosen." });

// isRead: a value read per record from an in-force attribute,
// {from_inforce: a, default: d}; readable: one this page edits (no codes,
// no other keys).
export const isRead = (v) => v !== null && typeof v === "object" && !Array.isArray(v) && "from_inforce" in v;
export const readable = (v) => isRead(v) && typeof v.from_inforce === "string" && Object.keys(v).every((k) => k === "from_inforce" || k === "default") && (v.default === undefined || typeof v.default === "number");

// shownNumber is a number in its unit: a rate as a percentage.
const shownNumber = (x, unit) => (unit === "annual" && !isNaN(Number(x)) ? pctText(x) : String(x));
const plain = (x, unit) => (unit === "annual" ? shownNumber(x, unit) : Number(x).toLocaleString(undefined, { maximumFractionDigits: 6 }));
const withUnit = (text, unit) => (unit && unit !== "annual" ? text + " " + unit : text);

// readSummary is a read value's one line: "From the in-force file:
// FLOOR_RATE (blank: stop)"; with the line's summary, the attribute's
// column header where it differs from the attribute's name.
export const readSummary = (r, unit, summary) => {
  const col = summary && summary.attr_columns && summary.attr_columns[r.from_inforce];
  return `From the in-force file: ${col || r.from_inforce || "?"} (blank: ${r.default === undefined || r.default === null ? "stop" : shownNumber(r.default, unit)})`;
};

// columnFacts are what an attribute's column holds, from the line's summary
// (counts over every row read): rows, blanks (cells blank or spaces), the
// range of its numbers in the field's unit, and the cells that are not
// numbers (up to three named); null when the summary does not have it.
export function columnFacts(summary, attr, unit) {
  const d = summary && summary.dims && summary.dims[attr];
  if (!d || !d.counts) return null;
  const rows = (summary.records || 0) + (summary.rejected || 0);
  let blanks = 0, bad = 0;
  const badValues = [];
  for (const [v, n] of Object.entries(d.counts)) {
    if (v.trim() === "") { blanks += n; continue; }
    if (d.min === undefined && isNaN(Number(v.trim()))) { bad += n; if (badValues.length < 3) badValues.push(v.trim()); }
  }
  const range = d.min === undefined ? "" : withUnit(d.min === d.max ? plain(d.min, unit) : plain(d.min, unit) + " – " + plain(d.max, unit), unit);
  return { rows, blanks, range, bad, badValues, atLeast: !!d.counts_many };
}

let radios = 0;

// blankChoice is what a blank cell of a read column means, written into
// r (r.default, absent: stop the run, the loader's meaning): with blank
// cells in the file, a boxed choice with the count ("14 of 14,681 rows
// have no floor in FLOOR_RATE. For those rows: ( ) Stop the run and list
// them ( ) Use this value"); with none, a muted line and the same choice,
// folded, for a later file; with no file to count, the choice. fallback
// fills the value's input (the number the field held) without choosing it.
// def.blankRead: what a blank with no value means for this input, where it
// is not a stop ({long, short}: a guarantee's opening is rebuilt from issue).
export function blankChoice(def, r, facts, fallback, changed, ctx) {
  const without = def.blankRead || { long: "Stop the run and list them", short: "stop the run" };
  const name = "readblank" + ++radios;
  let typed = r.default ?? fallback;
  const useIt = r.default !== undefined && r.default !== null;
  const stop = h("input", { type: "radio", name, value: "stop", checked: !useIt, "data-blank": "stop", onchange: () => { delete r.default; changed(); } });
  const use = h("input", { type: "radio", name, value: "use", checked: useIt, "data-blank": "use", onchange: () => {
    if (typed === null || typed === undefined || typed === "") delete r.default; else r.default = typed;
    changed();
  } });
  const value = field({ ...def, name: def.name + ": value for a blank cell", default: undefined }, typed, (x) => {
    typed = x;
    if (x === null || x === undefined || x === "") { delete r.default; changed(); return; }
    use.checked = true;
    r.default = x;
    changed();
  }, ctx);
  const choice = h("div", { class: "readchoice" },
    h("label", { class: "row small" }, stop, h("span", { text: without.long })),
    h("label", { class: "row small" }, use, h("span", { text: "Use this value:" }), value));
  if (!facts) return h("div", { class: "readblank", "data-read-blank": "" }, h("div", { class: "small muted", text: "For a record whose cell is blank:" }), choice);
  if (!facts.blanks) {
    const later = h("details", { class: "readlater small" }, h("summary", { text: "If a later file has blanks: " + (useIt ? "use a value" : without.short) }), choice);
    choice.addEventListener("change", () => { later.querySelector("summary").textContent = "If a later file has blanks: " + (use.checked ? "use a value" : without.short); });
    return h("div", { class: "readblank", "data-read-blank": "none" }, h("div", { class: "small muted", "data-no-blanks": "", text: "No blank cells in this file" }), later);
  }
  const what = (def.name || "value").toLowerCase();
  return h("div", { class: "readblank boxed", "data-read-blank": String(facts.blanks) },
    h("div", { class: "small", text: `${facts.blanks.toLocaleString()} of ${facts.rows.toLocaleString()} rows have no ${what} in ${r.from_inforce}. For those rows:` }),
    choice);
}

// readFrom edits a value read per record from the in-force file, r
// ({from_inforce, default}, changed in place; changed() after each edit):
// the attribute (the line's declared ones, then a column not used yet,
// declared in place), what its column holds, and what a blank cell means.
// fallback is the number the field held before.
export function readFrom(def, r, changed, ctx, fallback) {
  const box = h("div", { class: "readfrom" });
  const draw = () => {
    const attrs = (ctx.summary && ctx.summary.attr_names) || [];
    const sel = h("select", { "aria-label": def.name + ": in-force attribute", "data-read-attr": "", onchange: async (e) => {
      if (e.target.value === newColumn) {
        const a = await declareColumn(ctx);
        if (a) { r.from_inforce = a; changed(); }
        draw();
        return;
      }
      r.from_inforce = e.target.value;
      changed();
      draw();
    } }, [...new Set([...attrs, r.from_inforce].filter(Boolean))].map((a) => h("option", { value: a, text: a, selected: a === r.from_inforce })),
    canDeclare(ctx) ? h("option", { value: newColumn, text: newColumnText }) : null);
    const facts = columnFacts(ctx.summary, r.from_inforce, def.unit);
    const holds = !facts ? null : h("div", { class: "small muted readfacts", "data-read-facts": "" },
      facts.range ? h("span", { "data-read-range": "", text: "In the file: " + facts.range }) : null,
      facts.bad ? h("span", { "data-read-bad": "", text: `${facts.atLeast ? "At least " : ""}${facts.bad.toLocaleString()} ${facts.bad === 1 ? "cell is not a number" : "cells are not numbers"}: ${facts.badValues.join(", ")}` }) : null,
      !facts.range && !facts.bad ? h("span", { text: "Every cell is blank" }) : null);
    fill(box, h("label", { class: "row small" }, h("span", { text: "Attribute" }), sel), holds, blankChoice(def, r, facts, fallback, changed, ctx));
  };
  draw();
  return box;
}

// leafNumber: a number inside a block (the crediting floor, a rate source's
// spread, ...), or read per record from one of the line's in-force
// attributes, {from_inforce: a, default: d}, d for a blank cell (none: a
// blank cell is the record's error). def.num_kind is number or integer;
// def.before, the number it was before it was read (offered back), when
// the widget is drawn again while it reads.
// With no in-force file yet (the summary's no_file), a muted line under it
// says it can be read per policy once one is chosen (perPolicyHint).
function leafNumber(def, value, onChange, ctx) {
  const num = { ...def, kind: def.num_kind || "number" };
  const attrs = (ctx.summary && ctx.summary.attr_names) || [];
  if (noFileYet(ctx) && !isRead(value)) return h("div", { class: "leaf" }, field(num, value, onChange, ctx), perPolicyHint());
  if (!attrs.length && !canDeclare(ctx) && !isRead(value)) return field(num, value, onChange, ctx);
  const box = h("div", { class: "leaf" });
  let cur = isRead(value) ? { ...value } : value;
  let before = isRead(value) ? def.before : value;
  const draw = () => {
    if (isRead(cur)) {
      const r = cur;
      const said = h("span", { class: "summary", text: readSummary(r, def.unit, ctx.summary) });
      fill(box, h("div", { class: "leafread" }, said,
        readFrom(num, r, () => { said.textContent = readSummary(r, def.unit, ctx.summary); onChange({ ...r }); }, ctx, before),
        h("div", { class: "row small" }, button("Use one number", () => { cur = r.default ?? before ?? null; onChange(cur); draw(); }, "link small"))));
      return;
    }
    const read = (a) => {
      before = cur;
      cur = { from_inforce: a };
      onChange({ ...cur });
      draw();
    };
    const pick = attrs.length || canDeclare(ctx) ? h("select", { class: "leafpick", "aria-label": def.name + ": from the in-force file", onchange: async (e) => {
      const v = e.target.value;
      if (!v) return;
      if (v === newColumn) {
        const a = await declareColumn(ctx);
        if (a) read(a); else draw();
        return;
      }
      read(v);
    } }, h("option", { value: "", text: "From the in-force file…" }), attrs.map((a) => h("option", { value: a, text: a })),
    canDeclare(ctx) ? h("option", { value: newColumn, text: newColumnText }) : null) : null;
    fill(box, field(num, cur, (x) => { cur = x; onChange(x); }, ctx), h("div", { class: "leafsrc small" }, pick));
  };
  draw();
  return box;
}
register("leaf_number", leafNumber);

// rateSource: a specified rate, or a tenor of the interest rate scenarios.
// A value left blank (a loan rate given by policy year instead) shows blank;
// def.blanks ({rate, scalar, spread}) are the parts' blank meanings where the
// loader declares them (an MVA's market rate).
// The line under it (rateSourceHelp) says so once, so the helps do not;
// def.nohelp leaves it to a widget drawing several.
export const rateSourceHelp = "A fixed annual rate, or a tenor of the interest rate scenarios, scaled, plus a spread.";
function rateSource(def, value, onChange, ctx) {
  const v = value && typeof value === "object" ? value : value != null ? { rate: value } : {};
  const box = h("div");
  const tenors = (ctx.choices && ctx.choices.tenors) || [];
  const blank = (k) => (def.blanks && def.blanks[k] ? { blank: def.blanks[k] } : {});
  const draw = () => {
    const isTenor = v.tenor !== undefined;
    const mode = segmented(def.name + ": source", [["rate", "Rate"], ["tenor", "From scenarios"]], isTenor ? "tenor" : ownPart(ctx) && (v.rate === undefined || v.rate === null) ? undefined : "rate", (m) => {
      if (m === "rate") { delete v.tenor; delete v.scalar; delete v.spread; v.rate = v.rate ?? 0; } else { delete v.rate; v.tenor = tenors[0] || "5y"; }
      onChange({ ...v }); draw();
    });
    const body = isTenor
      ? sub([["tenor", "Tenor", "choice", { options: (tenors.length ? tenors : [v.tenor]).map((t) => ({ value: t, label: tenorWords(t) })) }], ["scalar", "Scale", "number", { beside: "scalar", unit: "×", ...blank("scalar") }], ["spread", "Spread", "number", { beside: "spread", unit: "annual", rate: true, ...blank("spread") }]], v, (x) => { Object.assign(v, x); for (const k of Object.keys(v)) if (!(k in x)) delete v[k]; onChange({ ...v }); }, ctx)
      : sub([["rate", "Rate", "number", { unit: "annual", rate: true, ...blank("rate") }]], v, (x) => { v.rate = x.rate; onChange({ ...v }); }, ctx);
    fill(box, mode, body, def.nohelp ? null : h("div", { class: "help", text: rateSourceHelp }));
  };
  draw();
  return box;
}
register("rate_source", rateSource);

// rate: a rate source written as a number when it is a plain rate, with an
// optional floor drawn as a part of its own (def.floor names it).
function rate(def, value, onChange, ctx) {
  const v = value && typeof value === "object" ? { ...value } : value != null ? { rate: value } : {};
  const floor = v.floor;
  delete v.floor;
  let cur = { src: v, floor };
  const emit = () => {
    const out = { ...cur.src };
    if (cur.floor !== undefined && cur.floor !== null && cur.floor !== "") out.floor = cur.floor;
    onChange(out.tenor === undefined && out.floor === undefined ? out.rate : out);
  };
  const src = rateSource(def, v, (x) => { cur.src = x; emit(); }, ctx);
  if (!def.floor) return src;
  return h("div", {}, src, h("div", { class: "fields" }, h("div", { class: "field" },
    h("span", { class: "label", text: def.floor.name }),
    field({ key: "floor", name: def.floor.name, kind: "number", unit: "annual", rate: true }, floor, (x) => { cur.floor = x; emit(); }, ctx),
    h("div", { class: "help", text: def.floor.help }))));
}
register("rate", rate);

// mva: a market value adjustment as flat fields: an ISWL's (registered as
// v_mva by surrender.js, which draws an FDA's). A choice the file leaves out
// is drawn as the run has it (def.part_blanks, the loader's own).
const mvaFormula = ["formula", "MVA formula", "choice", {
  options: [{ value: "standard", label: "Standard (compound)" }, { value: "linear", label: "Linear" }],
  help: "Standard compounds the rate difference over the years left; linear multiplies it by the years left. The two are close for small changes and few years, and drift apart as the years left grow." }];
const mvaLimit = ["limit_to_surrender_charge", "Limit the MVA to the surrender charge", "bool", {
  help: "The adjustment cannot be larger, up or down, than the surrender charge for the policy year, so it ends when the surrender charge ends." }];
export const mva = (def, value, onChange, ctx) => {
  const indexed = def.key === "fixed_indexed_annuity.contract.market_value_adjustment";
  const deferred = indexed || (def.default && "formula" in def.default);
  const period = { unit: "months", blank: indexed ? "12 months" : "the guarantee period" };
  const reference = ["reference_rate", "Reference rate", "number", { unit: "annual", blank: "the fixed account’s guaranteed rate, or no adjustment when there is no fixed account",
    help: "Blank: the fixed account’s guaranteed rate. With neither, there is no adjustment." }];
  const asRun = ([key, name, kind, extra]) => [key, name, kind, { ...extra, shown: (def.part_blanks || {})[key] }];
  return sub([...(deferred ? [mvaFormula, mvaLimit].map(asRun) : []),
    ["period_months", "Period", "integer", period], asRun(["renews", "Renews", "bool"]),
    ...(indexed ? [reference] : []), ["market_rate", "Market rate", "rate_source", { blanks: { rate: "no adjustment", scalar: "1", spread: "0" } }],
    ["floor", "MVA floor", "number", { blank: "no limit" }], ["cap", "MVA cap", "number", { blank: "no limit" }]], value, onChange, blockPlace(def, ctx), baseBlock(ctx));
};
// modalFactors: an ART premium's factor for each mode; a mode left blank
// splits the annual premium evenly.
const modalFactors = (def, value, onChange, ctx) => sub([["annual", "Annual", "number", { unit: "× annual" }], ["semiannual", "Semiannual", "number", { unit: "× annual" }],
  ["quarterly", "Quarterly", "number", { unit: "× annual" }], ["monthly", "Monthly", "number", { unit: "× annual" }]], value, onChange, blockPlace(def, ctx));

// rowTable is a small table of rows, each a list of cells, with ✕ on each
// row and "+ add" under them. columns are {label (the header; none: no
// header row), name (the cell's aria-label), kind: "text", "number" (read
// with num: blank is null, text that is not a number marks the cell invalid
// and is not saved) or "custom" (cell(row, set) draws it), blank (a new
// row's value), unique (a text no other row may have: the rows are kept by
// it)}. onChange(rows) gets a copy of the rows after each edit, and after
// "+ add" unless emitOnAdd is false (a new row waits until it is edited).
export function rowTable({ columns, rows, onChange, emitOnAdd = true }) {
  const box = h("div", { class: "rowtable" });
  const emit = () => onChange(rows.map((r) => r.slice()));
  const cell = (r, i, c) => {
    if (c.kind === "custom") return c.cell(r, (x) => { r[i] = x; emit(); });
    const msg = h("span", { class: "errtext" });
    const was = r[i];
    const set = (x) => { r[i] = x; emit(); };
    const put = typing(set, () => set(was));
    const inp = h("input", { type: "text", value: r[i] ?? "", "aria-label": c.name, ...(c.kind === "number" ? { inputMode: "decimal" } : {}),
      oninput: (e) => {
        if (named) return named();
        if (c.kind !== "number") { r[i] = e.target.value; emit(); return; }
        put(checkNumber(e.target, num, msg));
      } });
    const named = c.unique ? liveName(inp, { get: () => r[i] ?? "", set, names: () => rows.filter((x) => x !== r).map((x) => x[i]) }) : null;
    return [inp, msg];
  };
  const draw = () => fill(box, h("table", { class: "rules" },
    columns.some((c) => c.label) ? h("tr", {}, columns.map((c) => h("th", { text: c.label || "" })), h("th")) : null,
    rows.map((r) => h("tr", {}, columns.map((c, i) => h("td", {}, cell(r, i, c))),
      h("td", {}, button("✕", () => { rows.splice(rows.indexOf(r), 1); emit(); draw(); }, "x", { "aria-label": "remove" }))))),
  button("+ add", () => { rows.push(columns.map((c) => c.blank)); if (emitOnAdd) emit(); draw(); }, "small"));
  draw();
  return box;
}

// jumpTable: [jump ratio, shock lapse] points, a two-column table.
function jumpTable(def, value, onChange) {
  return rowTable({ columns: [{ label: "Jump ratio", name: "jump ratio", kind: "number", blank: 0 }, { label: "Shock lapse", name: "shock lapse", kind: "number", blank: 0 }],
    rows: (Array.isArray(value) ? value : []).map((p) => p.slice()), onChange });
}

const art = (def, value, onChange, ctx) => sub([["start_age", "From age", "integer"], ["rates", "Rates per 1,000 by attained age", "vector", { vec_start: (value && value.start_age) || 0, vec_label: "age", word: "By attained age", whole: true }]], value, onChange, blockPlace(def, ctx));

// indexRef: an index of the projection's index scenarios (the dropdown is
// the index file's columns), with its measure and, for a total-return
// index, a dividend yield; a fixed growth rate a year, with its measure; or
// specified returns by policy year.
function indexRef(def, value, onChange, ctx) {
  const indices = (ctx.choices && ctx.choices.indices) || [];
  const v = typeof value === "string" ? { name: value } : { ...(value || {}) };
  if (v.scenario && !v.name) v.name = v.scenario;
  const box = h("div");
  const given = (x) => x !== undefined && x !== null && x !== "";
  const source = () => v.specified_by_policy_year !== undefined ? "specified" : v.fixed_growth !== undefined ? "fixed" : "index";
  const emit = () => {
    if (source() === "specified") return onChange({ specified_by_policy_year: v.specified_by_policy_year });
    const out = source() === "fixed" ? { fixed_growth: v.fixed_growth } : { name: v.name };
    if (v.measure && v.measure !== "point_to_point") out.measure = v.measure;
    if (source() === "index" && given(v.dividend_yield)) out.dividend_yield = v.dividend_yield;
    onChange(source() === "index" && Object.keys(out).length === 1 ? v.name : out);
  };
  const to = (src) => {
    delete v.specified_by_policy_year;
    delete v.fixed_growth;
    if (src === "index") v.name = v.name || indices[0] || "";
    if (src === "fixed") v.fixed_growth = "";
    if (src === "specified") v.specified_by_policy_year = [];
    emit();
    draw();
  };
  const measure = ["measure", "Measure", "choice", { options: ["point_to_point", "monthly_average"] }];
  const draw = () => {
    const src = source();
    fill(box,
      segmented(def.name + ": source", [["index", "Index"], ["fixed", "Fixed growth"], ["specified", "Specified returns"]], src, to),
      src === "specified" ? sub([["specified_by_policy_year", "Returns by policy year", "vector", { reads: true }]], v, (x) => { v.specified_by_policy_year = x.specified_by_policy_year || []; emit(); }, blockPlace(def, ctx))
        : src === "fixed" ? sub([["fixed_growth", "Growth per year", "number", { rate: true, help: "The index grows at this annual effective rate, every year and in every scenario: its level is (1 + growth)^(months/12) from the projection start. No index scenarios needed." }],
          measure], v, (x) => { v.fixed_growth = x.fixed_growth; v.measure = x.measure; emit(); }, ctx)
        : sub([["name", "Index", "choice", { options: indices.includes(v.name) || !v.name ? indices : [v.name, ...indices] }],
          measure,
          ["dividend_yield", "Dividend yield", "number", { rate: true, help: "For a total-return index: the annual dividend yield taken off its levels, (1 − yield)^(months/12) from the term's start. Blank: a price index." }]],
        v, (x) => { v.name = x.name; v.measure = x.measure; v.dividend_yield = x.dividend_yield; emit(); }, ctx));
  };
  draw();
  return box;
}

function corridor(def, value, onChange, ctx) {
  const word = value === "gpt" || value === "none";
  const box = h("div");
  const draw = (val) => {
    const isFile = !(val === "gpt" || val === "none");
    fill(box, segmented(def.name, [["gpt", "GPT"], ["none", "None"], ["", "Table"]], isFile ? "" : val, (x) => { onChange(x); draw(x); }),
    isFile ? field({ ...def, kind: "path", is_table: true }, val, onChange, ctx) : null);
  };
  draw(word ? value : value ?? "gpt");
  return box;
}

// nameNumbers: a map of name -> number (strategy weights, default rates by
// rating, a premium allocation, a curve's rates by tenor). Tenors (3m, 10y)
// are shown in term order.
const TENOR = /^(\d+)([my])$/;
const termOf = (k) => { const m = TENOR.exec(k); return m ? Number(m[1]) * (m[2] === "y" ? 12 : 1) : NaN; };
function nameNumbers(def, value, onChange) {
  const rows = Object.entries(value || {});
  if (rows.length && rows.every(([k]) => TENOR.test(k))) rows.sort((a, b) => termOf(a[0]) - termOf(b[0]));
  return rowTable({ columns: [{ name: "name", kind: "text", blank: "", unique: true }, { name: "value", kind: "number", blank: 0 }], rows, emitOnAdd: false,
    onChange: (rs) => onChange(Object.fromEntries(rs.filter(([k, v]) => k !== "" && v !== null))) });
}

// pairs: ordered name -> file (a sensitivity's lines).
function pairs(def, value, onChange, ctx) {
  const value1 = (r, set) => (typeof r[1] === "string" ? field({ key: "file", name: "file", kind: "path" }, r[1], set, ctx) : yamlInput({ name: "value" }, r[1], set));
  return rowTable({ columns: [{ name: "line", kind: "text", blank: "", unique: true }, { name: "file", kind: "custom", cell: value1, blank: "" }], rows: (value || []).map((p) => p.slice()), emitOnAdd: false,
    onChange: (rs) => onChange(rs.filter((r) => r[0])) });
}

register("v_art", art);
register("v_modal_factors", modalFactors);
register("v_jump_table", jumpTable);
register("index_ref", indexRef);
register("corridor", corridor);
register("map", nameNumbers);
register("pairs", pairs);

// formulaBlock is a calculation in words: the formula, one line per
// equation, then its constraints ("kept between the dynamic minimum and
// the dynamic maximum"), then one worked example computed live from the
// page's values. o.lines and o.constraints are lines, each a string or a
// list of parts: a string, or {input: "Name"}, an input named exactly as
// its label on the page (drawn as a name, never a letter symbol).
// o.example() returns the example line (text or parts, its numbers
// rounded for display: roundShown), from the caller's example values (an
// age, a gap, an account value) and the page's current values; it is
// computed again by update(), and on every input or change inside
// o.watch (the block's inputs) when given. Returns the block, with
// update().
export function formulaBlock(o) {
  const part = (p) => (p && typeof p === "object" && "input" in p ? h("span", { class: "fname", "data-input-name": p.input, text: p.input }) : String(p ?? ""));
  const line = (l, cls) => h("div", { class: cls }, (Array.isArray(l) ? l : [l]).map(part));
  const ex = h("div", { class: "fexample", "data-formula-example": "" });
  const box = h("div", { class: "formula", "data-formula": o.name || "" },
    (o.lines || []).map((l) => line(l, "feq")),
    (o.constraints || []).map((l) => line(l, "fcons")),
    o.example ? ex : null);
  box.update = () => {
    if (!o.example) return;
    let v;
    try { v = o.example(); } catch (e) { v = ""; }
    fill(ex, v === "" || v === null || v === undefined ? null : [h("span", { class: "muted", text: "For example: " }), (Array.isArray(v) ? v : [v]).map(part)]);
  };
  box.update();
  // Captured: an input event need not bubble to reach the block.
  if (o.watch) for (const ev of ["input", "change"]) o.watch.addEventListener(ev, () => box.update(), true);
  return box;
}

// roundShown is a number for a worked example: to d decimals (2), with
// thousands separators, trailing zeros dropped.
export const roundShown = (x, d = 2) => (Number.isFinite(Number(x)) ? Number(x).toLocaleString("en-US", { maximumFractionDigits: d }) : "");

// segmented, the pick-one control, is ui.js's (the yes/no field draws it
// too), exported here for the pages.
export { segmented };

// pairedValue is one value with a unit switch, for keys of which a file
// holds one or none (a ceding commission per policy or as a share of the
// ceded reserve; a recapture after a policy year or on a date): def.units
// [{key, label, kind, unit}] (kind number, integer or date), def.none the
// label of holding none (no option without it). obj is the object holding
// the keys; onChange(obj) is called with a copy in which the unit chosen
// holds the value and every other unit's key is deleted, so the file never
// holds two, and the unit chosen (its key, "" for none). Switching the unit
// moves the value when it fits the new kind. With no key set, def.current
// is the unit shown (one chosen before a redraw, no value typed yet).
export function pairedValue(def, obj, onChange) {
  const v = { ...(obj || {}) };
  const keys = def.units.map((u) => u.key);
  let cur = def.units.find((u) => v[u.key] !== undefined && v[u.key] !== null && v[u.key] !== "") || def.units.find((u) => u.key === def.current);
  if (!cur && !def.none) cur = def.units[0];
  const box = h("div", { class: "paired", "data-paired": def.name });
  const emit = (unit, value) => {
    for (const k of keys) delete v[k];
    if (unit && value !== undefined && value !== null && value !== "") v[unit.key] = value;
    onChange({ ...v }, unit ? unit.key : "");
  };
  const draw = () => {
    const opts = [...(def.none ? [["", def.none]] : []), ...def.units.map((u) => [u.key, u.label])];
    const value = cur ? v[cur.key] : undefined;
    const input = cur ? field({ key: cur.key, name: def.name + " (" + cur.label + ")", kind: cur.kind || "number", unit: cur.unit, rate: cur.rate, share: cur.share }, value, (x) => emit(cur, x)) : null;
    fill(box, segmented(def.name, opts, cur ? cur.key : "", (k) => {
      const was = cur ? v[cur.key] : undefined;
      cur = def.units.find((u) => u.key === k);
      const fits = cur && was !== undefined && (cur.kind || "number") === ((def.units.find((u) => u.key in v) || {}).kind || "number");
      emit(cur, fits ? was : undefined);
      draw();
    }), input);
  };
  draw();
  return box;
}

// sayErr says a leaf's error on its own line (el.err), or under the row's
// label where the caller did not place that line.
const sayErr = (el, msg) => {
  if (!el.err.isConnected) return labelErr(el, msg);
  el.err.textContent = msg;
  el.classList.toggle("err", !!msg);
};

// leafSource is a number inside a block as the standard source field (UI03):
// Default (the leaf left out), Value, In-force ({from_inforce: a,
// default}), Table ({from_table: file}), Varies by… (the whole block,
// opt.vary). x is the leaf as the block holds it; set(x) its new value
// (null: left out). opt: unit, placeholder or blank (the Default's text),
// show / read, inherited, more, vary(anchor), ctx (summary, line, dir);
// set(x, true) puts back what the leaf held when the text typed stops being
// a number: the caller keeps the box as it is drawn, its text and error.
// opt.only, a leaf that takes fewer sources ({noDefault, columns: false,
// tables: false, varies: false}: those left out of its menu, a strategy's
// cash rate's). opt.redraw draws the caller's rows again once a source was
// picked from the menu (not after a number typed: the caret stays), so the
// field shows what was picked.
// opt.place, the leaf's own key (account_value.crediting.renewal.spread): on
// a table its text opens the table's page, and New table… starts one there.
// Returns the field; el.err is its error line, for under the label.
export function leafSource(label, x, set, opt = {}) {
  const take = (y) => { set(y); if (opt.redraw) opt.redraw(); };
  const given = (y) => y !== undefined && y !== null && y !== "";
  const isObj = (y) => y !== null && typeof y === "object" && !Array.isArray(y);
  const ctx = opt.ctx || {};
  const own = ownPart(ctx, opt.beside); // (opt.beside: ui.js ownPart)
  if (own) opt = { ...opt, blank: own, placeholder: "", defaultText: "" };
  const err = h("div", { class: "errtext", "data-num-err": "" });
  const show = opt.show || decimalText;
  const reads = isObj(x) && given(x.from_inforce);
  const tabled = isObj(x) && given(x.from_table);
  const mode = reads ? "inforce" : tabled ? "table" : given(x) ? "value" : opt.placeholder || opt.blank || opt.defaultText ? "default" : "value";
  const shown = reads ? attrColumn(ctx.summary, x.from_inforce) || x.from_inforce : tabled ? String(x.from_table) : given(x) ? show(x) : "";
  const menu = async () => {
    const only = opt.only || {};
    const cols = inforceColumns(ctx.summary);
    const tables = only.tables === false ? [] : await tableChoices(ctx.dir || "", tabled ? x.from_table : "");
    const ownVary = (opt.more || []).some((m) => m.label === "Varies by…");
    const { items, opt: mopt } = sourceMenu({ mode, own, noDefault: !!only.noDefault, blank: opt.blank ? blankShort(opt.blank) : opt.placeholder ? opt.placeholder.replace(/^blank: /, "") : "",
      columns: only.columns === false ? false : ctx.line ? cols : [], columnOn: (c) => reads && shown === c.value, tables,
      varies: only.varies === false ? false : ownVary ? {} : { disabled: !opt.vary, small: opt.vary ? "" : opt.varyNote || "" }, more: opt.more || [] });
    const rel = (p) => relTable(ctx.dir, p);
    return { items, opt: mopt, pick: async (v) => {
      if (!v) return;
      if (v === "default") return take(null);
      if (v === "value") { if (mode !== "value") take(reads && given(x.default) ? x.default : null); return; }
      const late = pickSet(el, label);
      if (v === "browse") { const p = await browseTable(ctx.dir || "", tabled ? x.from_table : "", label); if (p) late(readPicked(ctx.dir, x, p)); return; }
      if (v.startsWith("table:")) return take({ from_table: rel(v.slice(6)) });
      if (v.startsWith("inforce:")) { const a = await readColumn(ctx, v.slice(8)); if (a) late({ from_inforce: a, ...(reads && given(x.default) ? { default: x.default } : {}) }); return; }
      if (v.startsWith("more:")) {
        const m = (opt.more || []).find((y) => "more:" + y.label === v);
        const at = el.querySelector(".src");
        return m ? m.run(at) : opt.vary && opt.vary(at);
      }
    } };
  };
  const put = typing((v) => set(v === null ? null : opt.read ? opt.read(v) : v), heldBefore(x, (y) => set(y, true), opt.sens));
  const el = sourceField({ name: label, mode, value: shown, own, unit: opt.unit ?? "rate / year", placeholder: opt.placeholder || "", blankMeaning: opt.placeholder ? undefined : opt.blank,
    defaultText: opt.placeholder ? opt.placeholder.replace(/^blank: /, "") : opt.defaultText, inherited: !!opt.inherited, menu, pick: true,
    tableHref: tabled ? tablePart(opt.place).pageHref : null,
    // A part of a block on a sensitivity's page (form.js partSens).
    sensitivity: opt.sens || null,
    onValue: (t) => {
      const v = num(t);
      const msg = Number.isNaN(v) ? `Must be a number — you typed ${t.trim()}` : "";
      sayErr(el, msg);
      put(v);
    } });
  if (opt.place !== undefined) el.dataset.tableKey = opt.place;
  el.err = err;
  drawnSet(el, take, ctx.form);
  return el;
}

// A list by year that is a field's own value on a kit page (ui.js
// vectorInput: a list that does not vary by policy) is leafSchedule over
// it, its index the field's (def.vec_label), its table page the key's
// (ctx.tableKey, else the field's own key): a list only, read neither per
// record nor from a file.
listHooks.field = (def, value, onChange, ctx) => {
  const key = ctx.tableKey !== undefined ? ctx.tableKey : ctx.form && ctx.form.fields && ctx.form.fields.some((g) => g.key === def.key) ? def.key : "";
  // No place a table page reads: the list's ranges, editable as before.
  if (!key) return field(def, value, onChange, { ...ctx, inRule: true });
  // A pick from the menu (Default, Value, a table) draws the field again
  // at what was picked, its error line in the same place; a number typed
  // (quiet) does not, so the caret stays.
  const box = h("div", { class: "lsched", "data-table-key": key });
  const draw = (v) => {
    const el = leafSchedule(def.name, v, (x, quiet) => { onChange(x); if (!quiet) draw(x); }, { unit: shortUnitOf(def), blank: def.blank || "none", ctx, gridLabel: listWord(def),
      tableHref: key && tablePages.href ? tablePages.href(key) : null, inherited: !!ctx.inherited,
      listOnly: { columns: "Not read per record", varies: "The same for every record" } });
    if (box.err && box.err.isConnected) box.err.replaceWith(el.err);
    box.replaceChildren(el);
    box.err = el.err;
  };
  draw(value);
  return box;
};
const shortUnitOf = (def) => def.unit_tab || (def.rate ? "rate / year" : def.share ? "share" : "");

// leafSchedule is a list by policy year inside a block as the standard
// source field (UI03): Default (left out), Value (one number for every
// year), Table (a list of years, by policy year: TB3, D1, its shape the
// field's text, the field opening its table page, opt.tableHref; or
// {from_table: file}, by policy year), In-force ({from_inforce: a}: that
// number every year), Varies by… (the whole block, opt.vary; else
// opt.varyNote). opt.gridLabel names the index (By projection year).
// A key holds a list only unless opt.reads says its loader and its save
// take a column or a table file there too (TestBlockListSources): In-force
// and Varies by… are disabled, saying why (opt.listOnly's words), and a
// table is only its own (New table…: the drawer's own). opt.shape(list) words a
// list's shape in place of listShape's; opt.valueSmall Value's small line. xs is the leaf as the block holds it; set(xs)
// its new value (null: left out). opt: unit, blank, ctx, sens (its
// sensitivity state). Returns the field; el.err its error line.
export function leafSchedule(label, xs, set, opt = {}) {
  const given = (y) => y !== undefined && y !== null && y !== "";
  const isObj = (y) => y !== null && typeof y === "object" && !Array.isArray(y);
  const ctx = opt.ctx || {};
  const own = ownPart(ctx);
  if (own) opt = { ...opt, blank: own };
  const only = opt.reads ? null : { columns: "Not read per policy", varies: opt.varyNote || "", ...(opt.listOnly || {}) };
  const err = h("div", { class: "errtext", "data-num-err": "" });
  const reads = isObj(xs) && given(xs.from_inforce);
  const tabled = isObj(xs) && given(xs.from_table);
  const list = Array.isArray(xs) ? xs : null;
  const listed = !!list && list.length > 1;
  const mode = reads ? "inforce" : tabled || listed ? "table" : !list ? "default" : "value";
  const word = opt.gridLabel || "By policy year";
  const shown = reads ? attrColumn(ctx.summary, xs.from_inforce) || xs.from_inforce : tabled ? String(xs.from_table)
    : listed ? (opt.shape ? opt.shape(list) : listShape(word, list)) : list && list.length ? decimalText(list[0]) : "";
  const rel = (p) => relTable(ctx.dir, p);
  const menu = async () => {
    const cols = inforceColumns(ctx.summary);
    const tables = await tableChoices(ctx.dir || "", tabled ? xs.from_table : "", { own: !!only });
    const { items, opt: mopt } = sourceMenu({ mode, own, blank: opt.blank || "", valueSmall: opt.valueSmall || "every year",
      columns: only ? [] : ctx.line ? cols : [], noColumns: only ? only.columns : "", columnOn: (c) => reads && shown === c.value, tables,
      varies: only ? { disabled: true, small: only.varies } : { disabled: !opt.vary, small: opt.vary ? "" : opt.varyNote || "" } });
    return { items, opt: mopt, pick: async (v) => {
      if (!v) return;
      if (v === "default") return set(null);
      if (v === "value") { if (mode !== "value") set(list && list.length ? [list[0]] : []); return; }
      if (only && (v === "browse" || v.startsWith("table:"))) return; // its own list only: New table…
      const late = pickSet(el, label);
      if (v === "browse") { const p = await browseTable(ctx.dir || "", tabled ? xs.from_table : "", label); if (p) late(readPicked(ctx.dir, xs, p)); return; }
      if (v.startsWith("table:")) return set({ from_table: rel(v.slice(6)) });
      if (v.startsWith("inforce:")) { const a = await readColumn(ctx, v.slice(8)); if (a) late({ from_inforce: a }); return; }
      if (v === "more:Varies by…" && opt.vary) return opt.vary(el.querySelector(".src"));
    } };
  };
  const put = typing((x) => set(x === null ? [] : [x], true), heldBefore(xs, (y) => set(y, true), opt.sens)); // typed: quiet (no redraw under the caret)
  const el = sourceField({ name: label, mode, value: shown, own, unit: opt.unit || "", blankMeaning: opt.blank || "none", inherited: !!opt.inherited, menu, pick: true,
    tableHref: listed ? opt.tableHref || null : null,
    // A field's own list on a sensitivity's page (form.js sensFor: an
    // asset stress's multiplier by projection year, SN3a §2.2).
    sensitivity: opt.sens || null,
    onValue: (t) => {
      const x = num(t);
      const msg = Number.isNaN(x) ? `Must be a number — you typed ${t.trim()}` : "";
      sayErr(el, msg);
      put(x);
    } });
  if (listed) el.dataset.list = "";
  el.err = err;
  drawnSet(el, set, ctx.form);
  return el;
}
