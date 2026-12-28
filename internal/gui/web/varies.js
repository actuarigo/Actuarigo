// varies.js: the editor of a value that can vary by policy (a Varying
// field: a list of rules, the first that matches a policy applying). It
// shows "Same for all policies" with the value's own widget, or a table by
// one or two policy characteristics (the built-ins and the layout's
// declared attributes with more than one value in the line's in-force
// file; the others listed, disabled, with why; under them the other
// columns in the file, each with its number of values, picked to declare
// it in place: widgets.js declareColumnAs), with a row for everyone else;
// "more…" opens every rule, a column for each condition they use. A number
// attribute's rows take From and To (inclusive, either open: between,
// at_least, at_most) or exact values ("1, 2"), a row that overlaps one
// above marked so (the first matching rule applies).
// One control, "Varies by [chips ▾]", ticks and unticks the conditions in
// every view (a third opens every rule; unticking merges the rows that
// then share a key, asking first when a value would be lost). A row whose
// key is still blank stays in the table but writes no rule. A field whose rules
// match asset holdings (f.rules "holdings") takes the schema's holding
// conditions (kind, rating, sector, portfolio) and its portfolio's holdings
// formats' attributes instead, and "Vary by something else…" opens the
// first format's attributes step (ctx.holdingsLayouts). Collapsed, it says
// what it varies by. A number assumption may instead be read per record
// from a column of the line's in-force file ("From the in-force file":
// {from_inforce: a, default: d}, through widgets.js's readFrom), unless its
// row says no_record. The form may pass a place for that line
// (ctx.headHost: under the field's name), so every input of a block starts
// on the same edge.

import { h, button, field, fill, modal, clone, vectorFoot, toast, num, splitByComma, howToType, checkNumber, typing, wholeNumber, decimalText, choiceOptions, tableChoices, browseTable } from "./ui.js";
import { registerEditor, one, flat, yearLists } from "./form.js";
import { readFrom, readable, readSummary, canDeclare, declareColumn, declareColumnAs, inforceColumns, attrColumn, readColumn, columnWarningEls, columnFacts, blankChoice } from "./widgets.js";
import { sourceField, shortUnit, menuAt, blankShort, sourceMenu, listWord, listShape, tablePages, tablePick } from "./kit.js";
import { mappedColumn, readerOf } from "./inforcemap.js";
import { readingColumn, pickLanding, losePick, NOT_TAKEN } from "./picker.js";

// The kind of one rule's value: a widget of its own for the plain kinds;
// the block kinds (crediting, MVA, ...) keep their v_ name, which their
// widgets are registered under.
const innerKind = (kind) => ({ v_number: "number", v_vector: "vector", v_vector_ending: "vector", v_text: "text", v_yaml: "yaml", v_choice: "choice" })[kind] || kind;

// flowText writes a value as YAML flow text, from_inforce first.
const keyOrder = (k) => ["from_inforce", "codes", "default", "value"].indexOf(k) + 1 || 9;
function flowText(v) {
  if (Array.isArray(v)) return "[" + v.map(flowText).join(", ") + "]";
  if (v && typeof v === "object") {
    const keys = Object.keys(v).sort((a, b) => keyOrder(a) - keyOrder(b));
    return "{" + keys.map((k) => k + ": " + flowText(v[k])).join(", ") + "}";
  }
  return typeof v === "string" && !/^[\w./-]+$/.test(v) ? JSON.stringify(v) : String(v);
}

// condKeys lists the conditions the rules use.
// readKeys are the keys a read from a table or a column holds beside its
// file or column (and a column's default): a row of a Varies by carries
// them as the file gives them (readRow), whatever row is edited (ACT-458).
const readKeys = ["columns", "between", "past_last_row", "past_last_column", "apply"];
const ruleValueKeys = ["value", "from_inforce", "from_holdings", "default", "from_table", ...readKeys];
// readRow is a read's row source: {table} or {read, default}, keys its
// other keys; null when it is neither, or a column's codes.
const readRow = (m) => {
  const read = m.from_inforce || m.from_holdings;
  if (!m.from_table === !read || m.codes) return null;
  const held = readKeys.filter((k) => m[k] !== undefined && m[k] !== null);
  const keys = held.length ? { keys: clone(Object.fromEntries(held.map((k) => [k, m[k]]))) } : {};
  return m.from_table ? { table: String(m.from_table), ...keys } : { read, ...(m.default !== undefined ? { default: m.default } : {}), ...keys };
};
// mapped reports whether rules read a table for every policy with its
// headings named as fields (columns), which a rule's own table cannot be:
// varying it is refused, the value left as it is.
const mapped = (rules) => Array.isArray(rules) && rules.some((r) => [r && r.raw].flat().some((m) => m && m.from_table && m.columns));
const MAPPED = "This value reads a table through a column mapping; it cannot be varied here. Edit the file, or give the mapping's column the field's own name.";
const condKeys = (rules) => [...new Set(rules.flatMap((r) => Object.keys(r.when || {})))];

// A number attribute's condition as a table row holds it (text): "3..7"
// (between), "8.." (at least), "..2" (at most), "5" or "1, 2" (exact
// values); rangeText reads a rule's, rangeCond writes one.
function rangeText(v) {
  if (v && typeof v === "object" && !Array.isArray(v)) {
    if (Array.isArray(v.between)) return v.between[0] + ".." + v.between[1];
    if (v.at_least !== undefined) return v.at_least + "..";
    if (v.at_most !== undefined) return ".." + v.at_most;
  }
  return Array.isArray(v) ? v.join(", ") : v === undefined || v === null ? "" : String(v);
}
const RANGE = /^(.*?)\.\.(.*)$/;
function rangeCond(text) {
  const t = String(text || "").trim();
  if (!t) return undefined;
  const m = RANGE.exec(t);
  if (!m) { const l = splitByComma(t).filter(Boolean); return l.length === 1 ? l[0] : l; }
  const n = (x) => (Number.isFinite(num(x)) ? num(x) : x);
  const lo = m[1].trim(), hi = m[2].trim();
  if (lo && hi) return lo === hi ? lo : { between: [n(lo), n(hi)] };
  if (lo) return { at_least: n(lo) };
  if (hi) return { at_most: n(hi) };
  return undefined;
}
// agesOf reads an issue age condition: "40-59", or one age.
const agesOf = (text) => { const [lo, hi] = String(text).split(/\s*-\s*/).map(num); return [lo, hi ?? lo]; };
// condBox gives a condition's box (inp) to put as typed; one with a part
// (parts: its texts) that is not a number is marked, and Save refused,
// rather than written as another condition. ageParts are an issue age's
// texts, condParts a number's: a range's ends, or a list of values (a space
// separates none: 1 000 is refused).
const ageParts = (text) => text.split("-");
const condParts = (text) => { const m = RANGE.exec(text); return m ? [m[1], m[2]] : splitByComma(text); };
const RANGE_HINT = "From..to (either may be left open), or values";
// sayHow adds to a marked box how to type its first text that is not a
// number (a list's, or with one, a single value's).
const sayHow = (inp, texts, one) => {
  const how = howToType(texts.find((t) => Number.isNaN(num(t))) ?? "", { one, commas: true });
  if (how) inp.title += ` ${how[0].toUpperCase()}${how.slice(1)}.`;
};
const condBox = (inp, parts, put, hint = "") => {
  const t = checkNumber(inp, (x) => (parts(x).some((p) => Number.isNaN(num(p))) ? NaN : x));
  if (Number.isNaN(t)) { if (parts === condParts) sayHow(inp, parts(inp.value), RANGE.test(inp.value)); return; }
  inp.title = hint;
  put(inp.value.trim());
};
// spans are the numbers a row's condition matches, as [lowest, highest]
// pairs (blank: every number).
function spans(text) {
  const c = rangeCond(text);
  if (c === undefined) return [[-Infinity, Infinity]];
  if (!Array.isArray(c) && typeof c === "object") return [[c.between ? c.between[0] : c.at_least ?? -Infinity, c.between ? c.between[1] : c.at_most ?? Infinity].map(Number)];
  return [].concat(c).map((x) => [Number(x), Number(x)]);
}

// asTable reads rules as a table by one or two conditions, each rule one
// value of each (a list of one; a number attribute's range or values,
// isNum) and a last catch-all; null when they are not such a table.
function asTable(rules, isNum = () => false) {
  const dims = condKeys(rules);
  if (dims.length < 1 || dims.length > 2) return null;
  const rows = [];
  let rest;
  for (const [i, r] of rules.entries()) {
    const w = r.when || {};
    if (!Object.keys(w).length) {
      if (i !== rules.length - 1) return null;
      rest = r.value;
      continue;
    }
    const key = [];
    for (const d of dims) {
      let v = w[d];
      if (isNum(d) && v !== undefined) v = rangeText(v);
      else if (Array.isArray(v)) {
        if (d === "issue_age") v = v.join("-");
        else if (v.length === 1) v = v[0];
        else return null;
      }
      if (v === undefined) return null;
      key.push(String(v));
    }
    rows.push({ key, value: r.value });
  }
  return { dims, rows, rest };
}

// toRules writes a table back as rules.
function toRules(t, isNum = () => false) {
  // A row whose key is still blank everywhere writes no rule (it would be
  // a second catch-all).
  const rules = t.rows.filter((r) => r.key.some((v) => v !== "" && v !== undefined)).map((r) => {
    const when = {};
    t.dims.forEach((d, i) => {
      const v = r.key[i];
      if (v === "" || v === undefined) return;
      if (isNum(d)) {
        const c = rangeCond(v);
        if (c !== undefined) when[d] = c;
      } else if (d === "issue_age") {
        when[d] = agesOf(v);
      } else if (d === "plan" || d === "cohort" || d === "uw_class") when[d] = [v];
      else when[d] = v;
    });
    return { when, value: r.value };
  });
  if (t.rest !== undefined) rules.push({ when: {}, value: t.rest });
  return rules;
}

function variesEditor(f, value, onChange, ctx0) {
  // The head's place is this field's only: the widgets inside get the rest.
  const { headHost, onNone, ...ctx } = ctx0 || {};
  let rules = Array.isArray(value) && value.length ? clone(value) : [{ when: {}, value: clone(f.default) }];
  const schema = ctx.schema || {};
  // The built-in conditions: a policy's, or a holding's.
  const holdings = f.rules === "holdings";
  const builtinDims = (holdings ? schema.holding_rule_dims : schema.rule_dims) || [];
  const dimInfo = (holdings ? schema.holding_rule_dim_fields : schema.rule_dim_fields) || {};
  // An attribute's name on the page is its own, with _ as spaces.
  const dimName = (d) => (dimInfo[d] && dimInfo[d].name) || d.replace(/_/g, " ");
  const summary = ctx.summary;
  // The conditions on offer, counted again when a column is declared.
  let { offered, unoffered, others, notInFile } = choices(schema, summary, builtinDims);
  const recount = () => ({ offered, unoffered, others, notInFile } = choices(schema, summary, builtinDims));
  // A number attribute's rows take ranges (not a holding's).
  const isNum = (d) => !holdings && !!summary && (summary.attr_numbers || []).includes(d);
  const sameText = holdings ? "Same for all holdings" : "Same for all policies";
  // No holdings file to read: the values are typed.
  const noValues = holdings && summary && summary.no_file;
  // more: a line with no in-force file yet says where its columns come
  // from; a portfolio's way to vary by a column (moreHoldings). A line's
  // other columns are in the Varies by list itself.
  const more = () => {
    if (holdings) return moreHoldings();
    if (!ctx.line) return null;
    if (!summary || !summary.inforce) return h("div", { class: "vmore faint small", text: "Choose this line's in-force file to vary by its columns." });
    return null;
  };
  // moreHoldings: a portfolio's way to vary by a column its holdings
  // file does not declare yet: its first holdings format's attributes step.
  const moreHoldings = () => {
    const ls = ctx.holdingsLayouts;
    if (!ls) return null;
    if (!ls.length) return h("div", { class: "vmore faint small", text: "Add a holdings file with a format of its own to vary by its columns." });
    const back = location.hash.split("?")[0] + "?s=" + encodeURIComponent("field-" + f.key);
    return h("div", { class: "vmore small" }, h("a", { class: "muted", "data-vary-more": "",
      href: "#/assets/formats/edit?layout=" + encodeURIComponent(ls[0]) + "&step=attributes&back=" + encodeURIComponent(back),
      title: "Declare a column of the holdings file as an attribute to vary by it.", text: "Vary by something else…" }));
  };
  // ending: a vector that is 0 after its last value (v_vector_ending).
  // nofoot: the vector's foot line is drawn once, under every rule.
  const vector = innerKind(f.kind) === "vector";
  const inner = { ...f, kind: innerKind(f.kind), ending: f.kind === "v_vector_ending", nofoot: vector };
  const box = h("div", { class: "varies" });
  const emit = () => onChange(clone(rules));
  // A rule's value among several (ctx.inRule) is addressed by its place,
  // the field's rules by index (rulesKey[i], ctx.rulePlace: TB3, its lists
  // a table page each); one rule for every policy is the field's own value
  // (its table page reads it so). With no place (a key a widget draws
  // without one), a rule's list keeps its ranges (ui.js rangeEditor).
  const rulesKey = ctx.tableKey !== undefined ? ctx.tableKey : ctx.itemPlace ? ctx.itemPlace + "." + f.key
    : ctx.form && ctx.form.fields && ctx.form.fields.some((g) => g.key === f.key) ? f.key : "";
  // ruleIndex (i) tells a value drawn once per rule which rule's it is
  // (ids of its own: crediting.js segIds).
  // moveRows tells the form a rule of the field itself was removed, added
  // or moved (form.js rowsAt).
  const moveRows = (move) => { if (rulesKey === f.key && ctx.form && ctx.form.moveRows) ctx.form.moveRows(f.key, move); };
  const valueWidget = (v, set, i) => {
    const inRule = rules.length > 1 || !!ctx.legacy;
    if (!inRule) return field(inner, v, set, { ...ctx, inRule });
    const place = rulesKey && i !== undefined && i >= 0 ? `${rulesKey}[${i}]` : "";
    return field(inner, v, set, { ...ctx, inRule, rulePlace: place, tableKey: place, ruleIndex: i });
  };

  // A number read per record from the in-force file ({from_inforce: a,
  // default: d}) is the third view (read, edited in place; before is the
  // number it was, offered back); any other value read from the file
  // (codes, a rule's from_inforce) is not editable here: shown as the file
  // gives it, and saved unchanged.
  const takesRead = f.kind === "v_number" && !f.no_record && !holdings && !!ctx.field && ctx.field.key === f.key;
  let read = takesRead && rules.length === 1 && readable(rules[0].raw) ? { ...rules[0].raw } : null;
  let before;
  const raw = !read && rules.length === 1 && rules[0].raw != null ? rules[0].raw : undefined;
  const attrNames = () => (summary && summary.attr_names) || [];
  // A kit page's source field offers every column of the file (UI01_6c,
  // inforceColumns); elsewhere the attributes, then a column declared now.
  const offersRead = () => takesRead && !!ctx.line && (attrNames().length > 0 || canDeclare(ctx) || (!!ctx.kit && inforceColumns(summary).length > 0));
  // toRead starts reading from the file: the first declared attribute, or
  // a column declared now when there is none.
  async function toRead() {
    let a = attrNames()[0];
    if (!a) {
      a = await declareColumn(ctx);
      if (!a) return;
      recount();
    }
    before = one(rules);
    read = { from_inforce: a };
    rules = [{ when: {}, raw: { ...read } }];
    emit();
    draw();
  }
  // fromRead goes back to one value: the blank cells' value, the number it
  // was, or the default; vary opens the Varies by list.
  function fromRead(vary) {
    const v = read.default ?? before ?? clone(f.default);
    read = null;
    rules = [{ when: {}, value: v }];
    panelOpen = !!vary;
    emit();
    draw();
  }
  // pickColumn declares one of the other columns in the file (c, from
  // choices) and varies by it when the file gives it more than one value;
  // else the list says why it is not offered.
  async function pickColumn(c) {
    const a = await declareColumnAs(ctx, c.col, c.number);
    if (!a) { draw(); return; }
    recount();
    panelOpen = true;
    if (offered.includes(a)) { tick(a); return; }
    const u = unoffered.find((x) => x.dim === a);
    toast(`${dimName(a)}: ${u ? u.why : "not offered"}`);
    draw();
  }

  // The view: one value; a table (tbl, kept across redraws, so a row whose
  // key is still blank stays on the page though it writes no rule); or
  // every rule (full), with a column for each condition the rules use and
  // those ticked that none uses yet (extra).
  let tbl = one(rules) === undefined ? asTable(rules, isNum) : null;
  let full = one(rules) === undefined && !tbl;
  let extra = [];
  // The Varies by list stays open across redraws, on the condition last
  // ticked or unticked.
  let panelOpen = false, focusDim = null;
  // marks are the table rows' "overlaps the row above" notes, set again
  // as the rows change (markOverlaps).
  let marks = [];
  const fromTable = () => { rules = toRules(tbl, isNum); emit(); markOverlaps(); };
  // noRules: the last rule removed, the field is blank again.
  const noRules = () => {
    tbl = null; full = false; extra = []; marks = [];
    if (onNone) return onNone();
    rules = [{ when: {}, value: Array.isArray(f.default) ? [] : null }];
    emit();
    draw();
  };
  const order = (d) => { const i = [...builtinDims, ...((summary && summary.attr_names) || [])].indexOf(d); return i < 0 ? 1e6 : i; };
  const byOrder = (a, b) => order(a) - order(b) || a.localeCompare(b);
  const dimsNow = () => (full ? [...new Set([...condKeys(rules), ...extra])].sort(byOrder) : tbl ? tbl.dims : []);

  // varyControl is "Varies by: [chips ▾]": a list of the offered
  // conditions to tick and untick (the others listed, disabled, with why).
  function varyControl() {
    const on = dimsNow();
    const panel = h("div", { class: "vpanel" + (panelOpen ? "" : " hidden"), role: "group", "aria-label": f.name + ": vary by",
      onkeydown: (e) => { if (e.key === "Escape") { e.preventDefault(); show(false); btn.focus(); } } });
    const show = (open) => { panelOpen = open; panel.classList.toggle("hidden", !open); btn.setAttribute("aria-expanded", String(open)); };
    const btn = h("button", { type: "button", class: "varyby", "aria-haspopup": "true", "aria-expanded": String(panelOpen), "aria-label": f.name + ": varies by",
      // Opening counts the conditions again: another field may have
      // declared a column since this one was drawn.
      onclick: () => {
        if (panelOpen) { show(false); return; }
        recount();
        panelOpen = true;
        focusDim = null;
        draw();
        (headHost || box).querySelector(".vpanel input:not(:disabled)")?.focus();
      } },
    on.length ? on.map((d) => h("span", { class: "chip", "data-dim": d, text: dimName(d).toLowerCase() })) : h("span", { class: "same", text: sameText.toLowerCase() }), h("span", { class: "caret", text: " ▾" }));
    const listed = [...offered, ...on.filter((d) => !offered.includes(d))];
    const off = unoffered.filter((u) => !on.includes(u.dim));
    panel.append(...listed.map((d) => h("label", { class: "row small" },
      h("input", { type: "checkbox", checked: on.includes(d), "data-dim": d, onchange: (e) => (e.target.checked ? tick(d) : untick(d)) }), dimName(d))));
    if (off.length) panel.append(h("div", { class: "unoffered" }, h("div", { class: "faint small", text: holdings ? "Not in the holdings files" : "Not in this line's file" }),
      off.map((u) => h("label", { class: "row small faint" }, h("input", { type: "checkbox", disabled: true, "data-dim": u.dim }), h("span", { text: dimName(u.dim).toLowerCase() + ": " + u.why })))));
    if (noValues) panel.append(h("div", { class: "faint small vnote", text: "Choose a holdings file to see its values" }));
    // The other columns in the file: each with its values, picked to
    // declare it (grayed, with why, when it cannot tell policies apart).
    const cols = !holdings && canDeclare(ctx) ? others : [];
    if (cols.length) panel.append(h("div", { class: "othercols" }, h("div", { class: "faint small", text: "Other columns in the file" }),
      cols.map((c) => h("label", { class: "row small" + (c.why ? " faint" : ""), title: c.why ? "" : "Use this column: it becomes an attribute of the file format" },
        h("input", { type: "checkbox", disabled: !!c.why, "data-col": c.col, onchange: () => { show(false); pickColumn(c); } }),
        h("span", { text: c.col + " · " + (c.why || c.values) })))));
    if (!listed.length && !off.length && !cols.length) return h("span", { text: sameText });
    return h("div", { class: "vary-by" }, h("span", { class: "vlab", text: "Varies by" }), btn, panel);
  }

  // toColumn reads the number from a named attribute (the source field's
  // In-force pick, or a typed @name).
  function toColumn(a) {
    before = one(rules);
    read = { from_inforce: a };
    rules = [{ when: {}, raw: { ...read } }];
    emit();
    draw();
  }
  // sourceOpts: what a kit page's source field offers for a number read
  // per record: every column of the line's file by its header (UI01_6c),
  // a pick read through the attribute reading it, declared now when none
  // does (readColumn).
  const sourceOpts = () => {
    if (!offersRead()) return null;
    const cols = inforceColumns(summary);
    const now = read ? attrColumn(summary, read.from_inforce) : "";
    if (now && !cols.some((c) => c.value === now)) cols.push({ value: now, label: now });
    return { sources: ["value", "inforce"], columns: cols,
      onSource: async (kind, col) => {
        if (kind === "inforce" && col) {
          const a = await readColumn(ctx, col);
          if (!a) { draw(); return; }
          recount();
          toColumn(a);
        } else if (kind === "value" && read) fromRead(false);
      } };
  };
  const draw = () => {
    if (read && ctx.kit) {
      // A kit page: the source field linked to its column, what a blank
      // cell means under it.
      const r = read;
      const header = attrColumn(summary, r.from_inforce);
      const opts = sourceOpts() || { sources: ["value", "inforce"], columns: [{ value: header, label: header }], onSource: (kind) => (kind === "value" ? fromRead(false) : null) };
      const fieldEl = sourceField({ name: f.label || f.name, mode: "inforce", value: header, unit: shortUnit(f), ...opts, inherited: !!ctx.inherited });
      const warns = columnWarningEls(summary, header);
      const head = h("div", { class: "vhead" }, h("div", { class: "vviews row small" }, h("span", { class: "summary", "data-read-summary": "", text: readSummary(r, f.unit) }),
        button(sameText, () => fromRead(false), "link small", { "data-view": "same" }),
        button("Varies by…", () => fromRead(true), "link small", { "data-view": "varies" })));
      const body = readFrom({ ...inner, name: f.label || f.name }, r, () => { recount(); rules = [{ when: {}, raw: { ...r } }]; emit(); draw(); }, ctx, before);
      if (headHost) { fill(headHost, head); fill(box, fieldEl, ...warns, body); } else fill(box, head, fieldEl, ...warns, body);
      return;
    }
    if (read) {
      const r = read;
      const said = h("span", { class: "summary", "data-read-summary": "", text: readSummary(r, f.unit) });
      const head = h("div", { class: "vhead" }, h("div", { class: "vviews row small" }, said,
        button(sameText, () => fromRead(false), "link small", { "data-view": "same" }),
        button("Varies by…", () => fromRead(true), "link small", { "data-view": "varies" })));
      const body = readFrom({ ...inner, name: f.label || f.name }, r, () => { recount(); said.textContent = readSummary(r, f.unit); rules = [{ when: {}, raw: { ...r } }]; emit(); }, ctx, before);
      if (headHost) { fill(headHost, head); fill(box, body); } else fill(box, head, body);
      return;
    }
    if (raw !== undefined) {
      const text = flowText(raw);
      // What the page does not edit here, said as it is: an in-force read
      // with codes, a table file, or something else in the file.
      const tableFile = raw && typeof raw === "object" && typeof raw.from_table === "string" ? String(raw.from_table).split(/[\\/]/).pop() : "";
      const said = raw && typeof raw === "object" && raw.from_inforce ? "Read from the in-force file; edit it in the file"
        : tableFile ? `Read from the table ${tableFile}; edit it in the file` : "Set in the file; edit it in the file";
      const head = h("div", { class: "vhead" }, h("span", { class: "summary", text: said }));
      const body = h("code", { class: "mono small", text });
      if (headHost) { fill(headHost, head); fill(box, body); } else fill(box, head, body);
      return;
    }
    const single = one(rules);
    if (!full && !tbl && single === undefined) { tbl = asTable(rules, isNum); full = !tbl; }
    let head, body;
    if (!full && !tbl) {
      // Under the field's name: one quiet choice, and under it the way to
      // vary by something else.
      // On a kit page the source field's In-force pick replaces the link.
      // (Not a number scaled or added to in overrides mode: its box keeps
      // its operator, and the link.)
      const kitRead = ctx.kit && innerKind(f.kind) === "number" && !f.prefix && !f.after;
      head = h("div", { class: "vhead" }, h("div", { class: "vpick" }, varyControl(),
        offersRead() && !kitRead ? button("From the in-force file", toRead, "link small", { "data-view": "read", title: "Read the number per record from a column of the in-force file" }) : null, more()));
      body = kitRead ? field(inner, single, (v) => { rules = [{ when: {}, value: v }]; emit(); }, { ...ctx, source: sourceOpts() || undefined })
        : valueWidget(single, (v) => { rules = [{ when: {}, value: v }]; emit(); }, 0);
    } else if (tbl) {
      const t = tbl;
      head = h("div", { class: "vhead" }, varyControl(), button("more…", () => { full = true; extra = t.dims.filter((d) => !condKeys(rules).includes(d)); tbl = null; draw(); }, "link small"));
      marks = t.rows.map(() => h("span", { class: "warn small overlap hidden", "data-overlap": "", text: "overlaps the row above" }));
      body = h("div", {}, h("table", { class: "rules" },
        h("tr", {}, t.dims.map((d) => dimHead(d)), h("th", { text: f.name }), h("th")),
        t.rows.map((r, i) => h("tr", {},
          t.dims.map((d, j) => h("td", {}, isNum(d) ? rangeInputs(d, r.key[j], (v) => { r.key[j] = v; fromTable(); }) : condInput(d, r.key[j], (v) => { r.key[j] = v; fromTable(); }))),
          h("td", {}, valueWidget(r.value, (v) => { r.value = v; fromTable(); }, i)),
          h("td", {}, button("✕", () => { if (t.rows[i].key.some((v) => v !== "" && v !== undefined)) { const at = toRules({ dims: t.dims, rows: t.rows.slice(0, i) }, isNum).length; moveRows((rows) => rows.splice(at, 1)); } t.rows.splice(i, 1); if (!t.rows.length && t.rest === undefined) return noRules(); fromTable(); draw(); }, "x", { "aria-label": "remove row" }), marks[i]))),
        h("tr", {}, h("td", { colSpan: t.dims.length, class: "muted", text: holdings ? "Every other holding" : "Everyone else" }),
          h("td", {}, t.rest !== undefined ? valueWidget(t.rest, (v) => { t.rest = v; fromTable(); }, rules.length - 1) : button("+ a value for everyone else", () => { t.rest = clone(t.rows[0] ? t.rows[0].value : f.default); fromTable(); draw(); }, "link small")),
          h("td"))),
      h("div", { class: "row" }, button("+ row", () => { t.rows.push({ key: t.dims.map(() => ""), value: clone(t.rest !== undefined ? t.rest : f.default) }); fromTable(); draw(); }, "small"),
        noValues ? h("span", { class: "faint small vnote", text: "Choose a holdings file to see its values" }) : null));
    } else {
      // Every rule, with a column for each condition the rules use (and
      // those ticked that none uses yet).
      const dims = dimsNow();
      const simpler = one(rules) !== undefined || asTable(rules, isNum);
      head = h("div", { class: "vhead" }, h("span", { class: "summary", text: rules.length + ` rules; the first that matches a ${holdings ? "holding" : "policy"} applies` }), varyControl(),
        simpler ? button("simpler view", () => { full = false; extra = []; tbl = one(rules) === undefined ? asTable(rules, isNum) : null; draw(); }, "link small") : null);
      body = h("div", {}, h("table", { class: "rules" },
        h("tr", {}, dims.map((d) => dimHead(d)), h("th", { text: f.name }), h("th")),
        rules.map((r, i) => h("tr", {},
          dims.map((d) => h("td", {}, condInput(d, condText(d, r.when[d]), (v) => { setCond(r, d, v); emit(); }))),
          h("td", {}, valueWidget(r.value, (v) => { r.value = v; emit(); }, i)),
          h("td", {}, i > 0 ? button("↑", () => { [rules[i - 1], rules[i]] = [rules[i], rules[i - 1]]; moveRows((at) => at.splice(i - 1, 2, at[i], at[i - 1])); emit(); draw(); }, "x", { "aria-label": "move up" }) : null,
            rules.length > 1 || dims.length ? button("✕", () => { rules.splice(i, 1); moveRows((at) => at.splice(i, 1)); if (!rules.length) return noRules(); emit(); draw(); }, "x", { "aria-label": "remove rule" }) : null)))),
      button("+ rule", () => { moveRows((at) => at.push(-1)); rules.push({ when: {}, value: clone(rules[rules.length - 1].value) }); emit(); draw(); }, "small"));
    }
    // A kit page writes "and up" into the grid's key column instead.
    const foot = vector && !ctx.kit ? vectorFoot(inner) : null;
    if (!tbl) marks = [];
    markOverlaps();
    if (headHost) { fill(headHost, head); fill(box, body, foot); } else fill(box, head, body, foot);
    if (panelOpen) (headHost || box).querySelector(`.vpanel input[data-dim="${focusDim}"]`)?.focus();
  };

  // tick varies the value by d too: one value becomes a table by d; a
  // table by one condition takes a second; a third opens every rule.
  function tick(d) {
    focusDim = d;
    if (full) { if (!dimsNow().includes(d)) extra.push(d); draw(); return; }
    if (!tbl) { startTable(d); return; }
    if (tbl.dims.length >= 2) { full = true; extra = [...tbl.dims.filter((x) => !condKeys(rules).includes(x)), d]; tbl = null; draw(); return; }
    tbl.dims.push(d);
    tbl.rows.forEach((r) => r.key.push(""));
    fromTable();
    draw();
  }

  // untick stops varying by d: its column goes; rows (rules) that then
  // share a key keep the first one's value, asking first when that loses
  // a different value. With nothing left, the value is the same for all,
  // the catch-all's (or the first row's).
  async function untick(d) {
    focusDim = d;
    if (full) {
      const was = rules.map((r) => condText(d, r.when[d]));
      const next = rules.map((r) => { const when = { ...r.when }; delete when[d]; return { ...r, when }; });
      const keyOf = (r) => JSON.stringify(Object.keys(r.when).sort().map((k) => [k, r.when[k]]));
      const kept = [], lost = [];
      next.forEach((r, i) => {
        const k = kept.find((x) => keyOf(x.r) === keyOf(r));
        if (!k) kept.push({ r, i }); else if (!same(k.r.value, r.value)) lost.push([was[k.i], was[i]]);
      });
      extra = extra.filter((x) => x !== d);
      if (lost.length && !(await keepFirst(d, lost[0]))) { draw(); return; }
      rules = kept.map((x) => x.r);
      emit();
      if (one(rules) !== undefined) { full = false; tbl = null; extra = []; }
      draw();
      return;
    }
    if (!tbl) return;
    const t = tbl, j = t.dims.indexOf(d);
    if (t.dims.length === 1) {
      const keep = t.rest !== undefined ? t.rest : t.rows[0] && t.rows[0].value;
      const differs = t.rows.filter((r) => r.key.some((x) => x !== "") && !same(r.value, keep));
      if (differs.length && !(await keepFirst(d, null, t.rest !== undefined ? (holdings ? "every other holding" : "everyone else") : t.rows[0].key[0]))) { draw(); return; }
      tbl = null;
      rules = [{ when: {}, value: clone(keep) }];
      emit();
      draw();
      return;
    }
    const rows = [], lost = [];
    for (const r of t.rows) {
      const key = r.key.filter((_, i) => i !== j);
      const k = rows.find((x) => x.key.join("\u0000") === key.join("\u0000"));
      if (!k) rows.push({ key, value: r.value, from: r.key[j] }); else if (!same(k.value, r.value)) lost.push([k.from, r.key[j]]);
    }
    if (lost.length && !(await keepFirst(d, lost[0]))) { draw(); return; }
    t.dims.splice(j, 1);
    t.rows = rows.map(({ key, value }) => ({ key, value }));
    fromTable();
    draw();
  }

  // keepFirst asks before rows with different values become one: "Rows
  // for plan FDA5 and FDA7 have different values; keep FDA5's?" (pair), or,
  // dropping the last condition, whose value to keep for all (whose).
  function keepFirst(d, pair, whose) {
    const n = dimName(d).toLowerCase();
    const show = (x) => (x === "" ? "any" : x);
    const text = pair ? `Rows for ${n} ${show(pair[0])} and ${show(pair[1])} have different values; keep ${show(pair[0])}'s?`
      : `The rows by ${n} have different values; keep ${whose}'s for all?`;
    return modal({ title: "Stop varying by " + n, body: h("p", { text }),
      actions: [{ label: "Cancel" }, { label: `Keep ${pair ? show(pair[0]) : whose}'s`, primary: true, value: true }] });
  }

  // dimHead is a condition's column head, marked when the line's file
  // does not hold it.
  const headName = (d) => dimName(d).charAt(0).toUpperCase() + dimName(d).slice(1);
  const dimHead = (d) => notInFile(d)
    ? h("th", { class: "notinfile", title: "not in this line's in-force file: rules on it never match" }, headName(d), h("span", { class: "warnmark", "aria-label": "not in this line's in-force file: rules on it never match", text: " ⚠" }))
    : isNum(d) && tbl ? h("th", {}, headName(d), h("span", { class: "faint small", text: " from – to" })) : h("th", { text: headName(d) });
  const condText = (d, v) => (isNum(d) ? rangeText(v) : v === undefined ? "" : Array.isArray(v) ? (d === "issue_age" ? v.join("-") : v.join(", ")) : String(v));
  const setCond = (r, d, v) => {
    if (v === "") { delete r.when[d]; return; }
    if (isNum(d)) { const c = rangeCond(v); if (c === undefined) delete r.when[d]; else r.when[d] = c; }
    else if (d === "issue_age") r.when[d] = agesOf(v);
    else if (d === "plan" || d === "cohort" || d === "uw_class") r.when[d] = v.split(/\s*,\s*/).filter(Boolean);
    else if (isAttr(d) || holdings) { const l = v.split(/\s*,\s*/).filter(Boolean); r.when[d] = l.length === 1 ? l[0] : l; }
    else r.when[d] = v;
  };
  // An attribute is any condition but the built-ins: one value, or a list
  // (in the full view, written "a, b").
  const isAttr = (d) => !builtinDims.includes(d);
  // condInput: a select of the file's values when it has a few, else text
  // (an attribute's list of several values, too).
  function condInput(d, v, set) {
    const vals = summary && summary.dims && summary.dims[d] && !summary.dims[d].many ? summary.dims[d].values : null;
    if (isNum(d)) return h("input", { type: "text", value: v || "", placeholder: "3..7, 8.., 1, 2", title: RANGE_HINT, "aria-label": dimName(d), oninput: (e) => condBox(e.target, condParts, set, RANGE_HINT) });
    if (vals && vals.length && d !== "issue_age" && !(isAttr(d) && /,/.test(v || ""))) {
      return h("select", { "aria-label": dimName(d), onchange: (e) => set(e.target.value) }, h("option", { value: "", text: "any" }),
        [...new Set([...vals, v].filter(Boolean))].map((x) => h("option", { value: x, text: x, selected: x === v })));
    }
    return h("input", { type: "text", value: v || "", placeholder: d === "issue_age" ? "40-59" : noValues ? "type a value" : "any", "aria-label": dimName(d), oninput: (e) => (d === "issue_age" ? condBox(e.target, ageParts, set) : set(e.target.value.trim())) });
  }
  // startTable: one row per value of the condition in the file (one row
  // to type a value in when it gives none), and the value as it was for
  // everyone else.
  function startTable(d) {
    const v = one(rules);
    const vals = summary && summary.dims && summary.dims[d] && !summary.dims[d].many ? summary.dims[d].values : [];
    tbl = { dims: [d], rows: (d === "issue_age" || isNum(d) ? [] : vals).map((x) => ({ key: [x], value: clone(v) })), rest: clone(v) };
    if (!tbl.rows.length) tbl.rows.push({ key: [""], value: clone(v) });
    full = false;
    fromTable();
    draw();
  }
  // rangeInputs are a number attribute's From and To in a table row (key
  // v as rangeText writes it; From may list values instead: "1, 2"); set
  // hears the row's key.
  function rangeInputs(d, v, set) {
    const m = RANGE.exec(v || "");
    const exact = !m && !!v && !/,/.test(v);
    const lo = m ? m[1] : v || "", hi = m ? m[2] : exact ? v : "";
    // Read together: a list in From takes no To, so one typed is refused.
    const read = () => {
      const list = splitByComma(from.value), many = list.length > 1;
      let ok = true;
      for (const [inp, texts] of [[from, list], [to, [to.value]]]) {
        if (!Number.isNaN(checkNumber(inp, (x) => (texts.some((t) => Number.isNaN(num(t))) ? NaN : x)))) continue;
        ok = false;
        sayHow(inp, texts, inp === to);
      }
      const a = from.value.trim(), b = to.value.trim();
      if (ok && many && b) { ok = false; to.classList.add("invalid"); to.setAttribute("aria-invalid", "true"); to.title = "Must be blank beside a list — you typed " + b; }
      if (ok) set(many ? list.filter(Boolean).join(", ") : a && a === b ? a : a || b ? a + ".." + b : "");
    };
    const from = h("input", { type: "text", class: "rangein", value: lo, placeholder: "lowest", "aria-label": dimName(d) + " from", "data-from": "", oninput: read });
    const to = h("input", { type: "text", class: "rangein", value: hi, placeholder: "highest", "aria-label": dimName(d) + " to", "data-to": "", oninput: read });
    return h("span", { class: "range", title: "Inclusive at both ends; leave either blank for no limit, or list values in From (1, 2)" }, from, h("span", { class: "faint", text: " – " }), to);
  }

  // markOverlaps marks each table row (by a number attribute) whose
  // conditions overlap a row above it: the first that matches applies.
  function markOverlaps() {
    if (!tbl || !marks.length) return;
    const t = tbl, ruled = (r) => r.key.some((x) => x !== "" && x !== undefined);
    const meets = (d, a, b) => {
      if (!a || !b) return true;
      if (!isNum(d)) return a === b;
      return spans(a).some(([l1, h1]) => spans(b).some(([l2, h2]) => l1 <= h2 && l2 <= h1));
    };
    const numeric = t.dims.some(isNum);
    t.rows.forEach((r, i) => {
      const hit = numeric && ruled(r) && t.rows.slice(0, i).some((p) => ruled(p) && t.dims.every((d, j) => meets(d, p.key[j], r.key[j])));
      if (marks[i]) marks[i].classList.toggle("hidden", !hit);
    });
  }

  draw();
  // Opened from the field picker on a condition it cannot list values for
  // (a range, or no file to read): the table by it, to type them in.
  if (ctx.addVary) tick(ctx.addVary); // + Another field (TB2a): a second field beside the first
  else if (ctx.startVary && one(rules) !== undefined) tick(ctx.startVary);
  else if (ctx.startVary === "") { full = true; tbl = null; draw(); }
  return box;
}

// same is not form.js's (which ignores key order): a rule's value changed
// only in key order still counts as changed here, as it always has.
const same = (a, b) => JSON.stringify(a) === JSON.stringify(b);

// choices are the conditions a rule can vary by on this line: offered, the
// built-ins then the layout's attributes with more than one value in the
// line's in-force file; unoffered, the others with why ({dim, why}); and
// notInFile(d), a condition the file does not hold (a built-in the layout
// does not map, an attribute it does not declare). With no file to read,
// every built-in is offered and no attribute. builtins are the built-in
// conditions (a holding's, for rules on holdings); the policy's when not
// given.
function choices(schema, summary, builtins = schema.rule_dims || []) {
  // Rules on holdings (an asset class's): the holding fields the class's
  // file reads (summary.dims), not a policy's.
  if (summary && summary.holdings) builtins = (schema.holding_rule_dims || []).filter((d) => summary.dims && d in summary.dims);
  const hasFile = !!(summary && summary.dims);
  if (!hasFile) return { offered: builtins.slice(), unoffered: [], others: [], notInFile: () => false, hasFile };
  const unmapped = summary.unmapped || [];
  const attrs = summary.attr_names || [];
  const offered = [], unoffered = [];
  for (const d of [...builtins, ...attrs]) {
    const v = summary.dims[d];
    if (unmapped.includes(d) || !v) unoffered.push({ dim: d, why: "not in the in-force file" });
    else if (v.count > 1) offered.push(d);
    else unoffered.push({ dim: d, why: v.values.length ? `one value only (${v.values[0]})` : "always blank in the in-force file" });
  }
  const notInFile = (d) => unmapped.includes(d) || (!builtins.includes(d) && !attrs.includes(d));
  return { offered, unoffered, others: otherColumns(summary), notInFile, hasFile };
}

// otherColumns are the line's in-force file's columns no field or
// attribute reads, as the Varies by list offers them: {col, values ("9
// values"), number (every filled cell a number), why (grayed: one value
// only, or always blank)}.
function otherColumns(summary) {
  const dims = summary.unused_dims || {};
  return (summary.unused || []).map((col) => {
    const d = dims[col];
    if (!d) return { col, values: "values not counted", number: false, why: "" };
    const why = d.many ? "" : d.count === 0 ? "always blank in the in-force file" : d.count === 1 ? `one value only (${d.values[0]})` : "";
    return { col, values: d.many ? "many values" : `${d.count} values`, number: d.min !== undefined && d.min !== null, why };
  });
}

// ---- varied inputs on a kit page (SPEC_UI_v2 §4 Varied inputs, UI01_2) --

// dimWords is a condition's name on the page (Plan, Issue state).
function dimWords(schema, d) {
  const info = (schema.rule_dim_fields || {})[d] || (schema.holding_rule_dim_fields || {})[d];
  const n = (info && info.name) || d.replace(/_/g, " ");
  return n.charAt(0).toUpperCase() + n.slice(1);
}

// pickerItems are the field picker's entries (varies_by_pick.html): the
// file's fields with their distinct values ("2 values · UL100, UL200",
// "Issue state · 14 values", "not mapped"), then Derived (issue age, a
// band typed in), then "More than one field…". With no file, no counts.
// builtins are the field's built-in conditions (choices'); holdings marks
// a field whose rules match holdings (f.rules): never a policy's field or
// band, whatever the page has to read.
function pickerItems(schema, summary, builtins = schema.rule_dims || [], holdings = false) {
  const { offered, unoffered } = choices(schema, summary, builtins);
  const count = (d) => {
    const v = summary && summary.dims && summary.dims[d];
    if (!v) return "";
    if (v.many) return "many values";
    const blanks = v.blanks ? ` · ${v.blanks} blank` : "";
    return `${v.count} values` + (v.count <= 3 && v.values.length ? " · " + v.values.join(", ") : "") + blanks;
  };
  const derived = ["issue_age"];
  const items = [{ heading: holdings || (summary && summary.holdings) ? "Holdings fields" : "In-force fields" }];
  for (const d of offered.filter((x) => !derived.includes(x))) items.push({ label: dimWords(schema, d), value: "dim:" + d, small: count(d) });
  for (const u of unoffered.filter((x) => !derived.includes(x.dim))) {
    items.push({ label: dimWords(schema, u.dim), value: "", disabled: true, small: u.why === "not in the in-force file" ? "not mapped" : u.why });
  }
  const der = holdings ? [] : derived.filter((d) => offered.includes(d) || !(summary && summary.dims));
  if (der.length) {
    items.push({ heading: "Derived" });
    for (const d of der) items.push({ label: dimWords(schema, d) + " band", value: "dim:" + d, small: "set the bands ›" });
  }
  // The file's columns nothing reads yet: picked, the column is declared
  // as an attribute (UI01_6a: in place of the layout wizard's step).
  const unused = summary && summary.layout && !summary.draft ? summary.unused || [] : [];
  if (unused.length) {
    items.push({ heading: "Columns not used yet" });
    for (const c of unused) items.push({ label: c, value: "col:" + c, small: "use it ›" });
  }
  items.push({ rule: true }, { label: "More than one field…", value: "more", small: "every rule ›" });
  return items;
}

// pickedDim is the field a picker's pick varies by ("dim:smoker"): a
// column not used yet ("col:CHANNEL") declared as an attribute first
// (widgets.js declareColumnAs, the summary read again); "" when the
// declaration was canceled.
async function pickedDim(v, ctx) {
  if (!v.startsWith("col:")) return v.replace(/^dim:/, "");
  const col = v.slice(4);
  const dims = (ctx.summary && ctx.summary.unused_dims) || {};
  const d = dims[col];
  const number = !!(d && d.values && d.values.length && d.values.every((x) => x === "" || Number.isFinite(Number(x))));
  return (await declareColumnAs(ctx, col, number)) || "";
}

// branchesBy are a value's rules varied by d: one branch per value of d in
// the line's file, each the value it had (so varying changes no number by
// itself), and no fallback while every record has one of them (records
// with a blank cell: a fallback at that value too); null when the file
// lists none (a range, or no file): the rules table is the way to type them.
function branchesBy(d, v, summary, isNum) {
  const dv = summary && summary.dims && summary.dims[d];
  if (!dv || dv.many || !dv.values.length || isNum(d) || d === "issue_age") return null;
  return toRules({ dims: [d], rows: dv.values.map((x) => ({ key: [x], value: clone(v) })), rest: dv.counts && dv.counts[""] > 0 ? clone(v) : undefined }, isNum);
}

// oneDim reads rules as branches by one condition and a fallback
// ({dim, rows: [{key, value}], rest}), or null.
function oneDim(rules, isNum) {
  if (one(rules) !== undefined) return null;
  const t = asTable(rules, isNum);
  return t && t.dims.length === 1 ? { dim: t.dims[0], rows: t.rows.map((r) => ({ key: r.key[0], value: r.value })), rest: t.rest } : null;
}

// stopVarying collapses branches to one value: at once when they hold one
// value; else it asks which branch's to keep (keepLabel, values), resolving
// to the value kept, or undefined when canceled.
async function stopVarying(name, dimName, branches) {
  const distinct = branches.filter((b, i) => branches.findIndex((c) => same(c.value, b.value)) === i);
  if (distinct.length <= 1) return { value: clone(branches[0] ? branches[0].value : null) };
  const sel = h("select", { "aria-label": "Branch to keep", "data-keep-branch": "" }, distinct.map((b, i) => h("option", { value: String(i), text: b.label })));
  const ok = await modal({ title: "Stop varying by " + dimName.toLowerCase(), body: h("div", { class: "stack" },
    h("p", { text: `The ${dimName.toLowerCase()} branches of ${name} differ. Keep which one for every policy?` }), sel),
  actions: [{ label: "Cancel" }, { label: "Keep it", primary: true, value: true }] });
  return ok ? { value: clone(distinct[Number(sel.value)].value) } : undefined;
}

// open are the varied inputs drawn expanded, by key: a redraw keeps them.
const open = new Set();

// variedInput is a varied number on a kit page (SPEC_UI_v2 §4; mockups
// varies_by_pick, varies_by_c_and_rule): one value is a source field whose
// menu has "Varies by…" under a rule, opening the field picker; varied by
// one field it is one row at rest (C: the summary "varies by plan · 2
// values" and a down-chevron) that expands in place (A: the chip "varies
// by plan ×", a source field per value, "Any other plan" last, blank:
// none, then "show as table"); the chip collapses it back, asking which
// branch to keep when they differ. Anything else (several conditions, a
// number read from the file, "show as table", "More than one field…") is
// the rules editor (variesEditor). ctx.sub draws the one value as a
// sub-row (a rows widget's: the paying period's stop age).
// valuePickedOf is a form's keys whose Value was picked with its box
// still empty: on Value, not the Default a file's own key: ~ is drawn as.
// Held by the form (one document on one page), so another page or file
// with the same key is not affected; a field with no form keeps its own.
const valuePickedOf = (ctx) => (ctx.form ? (ctx.form.valuePicked ||= new Set()) : new Set());

function variedInput(f, value, write, ctx) {
  const valuePicked = valuePickedOf(ctx);
  // A sensitivity's page (SN2a): the field's sensitivity state (kit.js
  // sourceField), read as it is drawn; on Base, Scale, Add or a Value not
  // typed yet the field is one row (drawSens).
  // A part of a field drawn whole (form.js partSens), Value picked over a
  // base that is a list by year: the same empty box a field has then, the
  // base kept until something is typed. Over rules, the rules' rows open.
  const years = one(value);
  let untyped = !!(ctx.sensitivity && ctx.sensitivity.opened && Array.isArray(years) && years.length > 1);
  const onChange = (v) => { untyped = false; write(v); };
  const sens = untyped ? Object.create(ctx.sensitivity, { state: { get: () => (untyped ? "value" : "") } }) : ctx.sensitivity || null;
  const schema = ctx.schema || {};
  const summary = ctx.summary;
  const name = ctx.name || f.name;
  const isNum = (d) => !!summary && (summary.attr_numbers || []).includes(d);
  // The field picker's built-in conditions: a policy's, or a holding's
  // (f.rules), as the rules editor's (variesEditor).
  const holdings = f.rules === "holdings";
  const builtinDims = (holdings ? schema.holding_rule_dims : schema.rule_dims) || [];
  // A choice (v_choice, UI01_4e): its rows are choice source fields, and
  // its key left out (rules null) is the in-force field it stands in for
  // (f.inforce: premium.mode's premium_mode), the source field on In-force.
  const choice = f.kind === "v_choice";
  // A schedule by policy year (UI03): Value is one number for every year;
  // a list of years is a Table by policy year (TB3, D1), its page the
  // key's table page (tablePages: ctx.tableKey, the key's place where a
  // widget draws it inside a block or an item, else the field's own key).
  const vector = f.kind === "v_vector" || f.kind === "v_vector_ending";
  const tableKey = ctx.tableKey !== undefined ? ctx.tableKey : ctx.form && ctx.form.fields && ctx.form.fields.some((g) => g.key === f.key) ? f.key : "";
  const listHref = vector && tableKey && tablePages.href ? tablePages.href(tableKey) : null;
  // noPage is a schedule's years where it has no table page (a key outside
  // the product's form: a treaty's allowance): its ranges under the field
  // (ui.js rangeEditor), so it stays editable.
  const noPage = (xs) => (!vector || listHref ? null : h("div", { class: "row sub wide", "data-list-ranges": "" },
    field({ ...f, kind: "vector", ending: f.kind === "v_vector_ending", nofoot: true }, xs, (l) => { rules = flat(l); emit(); }, { ...ctx, inRule: true })));
  const opts = choice ? (Array.isArray(f.options) && f.options.length && typeof f.options[0] === "object" ? f.options : choiceOptions(f)) : null;
  // The key left out: Default (UI03), the loader's own blank, except a
  // choice standing in for an in-force field (null: that field, In-force).
  let rules = Array.isArray(value) && value.length && !untyped ? clone(value) : choice ? (f.inforce ? null : [{ when: {}, value: clone(f.default) }]) : [];
  const box = h("div", { class: "krowset varied", "data-varied": f.key, "data-table-key": tableKey });
  // The row's small line: the layout's (f.note: an asset class's "Charged
  // each month on book value").
  const note = f.note || "";
  // coverageReq is the coverage check's request for a table pick ({from_table,
  // columns, between}: TB2a's amber field): an asset class key's against
  // the class's holdings (its link names the portfolio and class), else
  // the line's records; null with neither.
  const coverageReq = (raw) => {
    const file = String(raw.from_table || "");
    if (ctx.inforce && ctx.inforce.coverage) return { ...ctx.inforce.coverage, key: f.key, file };
    if (!ctx.line) return null;
    return { line: ctx.line, key: f.key, file, columns: raw.columns || undefined, between: raw.between || undefined, shape: vector ? "list" : choice ? "text" : "number" };
  };
  // A branch's records in the file ("168 loans": an asset class's
  // summary names its records, summary.noun).
  const recordsOf = (d, k) => {
    const dv = summary && summary.dims && summary.dims[d];
    const n = dv && dv.counts ? dv.counts[String(k)] : undefined;
    if (n === undefined || !summary.noun) return "";
    return `${n.toLocaleString("en-US")} ${n === 1 ? summary.noun[0] : summary.noun[1]}`;
  };
  // Default (no rules) and a choice's in-force field (null) leave the key
  // out of the file.
  const emit = () => onChange(rules === null || rules.length === 0 ? null : clone(rules));
  const unit = shortUnit(f);
  // inforceSource is a choice's In-force pick: the file's columns, the
  // in-force field's own first; picking one leaves the key out (each
  // policy's own) and maps the in-force field to that column (UI01_6a:
  // the product page's link, ctx.inforce mapField).
  const link = ctx.inforce && ctx.inforce.mapField ? ctx.inforce : null;
  const fileSummary = () => (link && link.summary()) || summary;
  const inforceCol = () => mappedColumn(fileSummary(), f.inforce) || f.inforce;
  const inforceSource = () => {
    if (!choice || !f.inforce) return {};
    const s = fileSummary();
    const cur = mappedColumn(s, f.inforce);
    const others = ((s && s.columns) || []).filter((c) => c !== cur).map((c) => {
      const o = readerOf(s, c, f.inforce);
      return { value: c, label: c, disabled: !link, small: o ? "read for " + (link && link.labelOf ? link.labelOf(o) : o) : "" };
    });
    return { menu: () => choiceMenu([{ value: inforceCol(), label: inforceCol() }, ...others], cur), pick: true };
  };
  // choiceSourceMenu is a choice's menu wherever it is drawn: with the
  // in-force field's columns when it stands in for one, else the file's.
  const choiceSourceMenu = () => (f.inforce ? inforceSource().menu() : choiceMenu(inforceColumns(summary), null));
  // choiceMenu is a choice's standard menu (UI03): Default (blank: the
  // in-force field it stands in for, each policy's own), Value, the
  // columns (mapping the in-force field), a table of codes ({from_table},
  // its value column text), Varies by….
  const choiceMenu = async (cols, cur) => {
    const tabledNow = Array.isArray(rules) && rules.length === 1 && rules[0].raw && rules[0].raw.from_table;
    const tables = await tableChoices(ctx.dir || "", tabledNow || "");
    const { items, opt: mopt } = sourceMenu({ mode: rules === null ? "default" : one(rules || []) !== undefined && !tabledNow ? "value" : "", blank: f.blank ? blankShort(f.blank) : f.inforce ? "each policy's own, from the in-force file" : "",
      columns: cols, columnOn: (c) => rules === null && c.value === cur, tables });
    return { items, opt: mopt, pick: async (v) => {
      if (!v) return;
      if (v === "default") { rules = f.inforce ? null : []; open.delete(f.key); emit(); return draw(); }
      if (v === "value") { if (rules === null || tabledNow) { rules = flat(commonValue()); emit(); draw(); } return; }
      if (v.startsWith("inforce:")) {
        const col = v.slice(8);
        let since = false; // another choice made here since is kept
        if (link && col !== cur && col !== f.inforce && !(await readingColumn(() => link.mapField(f.inforce, col), () => { since = true; }))) return;
        if (!since) { rules = null; open.delete(f.key); emit(); }
        return draw();
      }
      if (v === "browse") { const p = await browseTable(ctx.dir || "", tabledNow || "", name); if (p) { rules = [{ when: {}, raw: readFor(p) }]; emit(); draw(); } return; }
      if (v.startsWith("table:")) { rules = [{ when: {}, raw: { from_table: relTable(v.slice(6)) } }]; emit(); return draw(); }
      if (v === "more:Varies by…") return mapped(rules) || mapped(baseRules()) ? toast(MAPPED, "bad") : picker(box.querySelector(".src"), commonValue());
    } };
  };
  // commonValue is the in-force field's most common value (a mode the
  // options hold), else the first option: a choice's value when it stops
  // coming from the file.
  const commonValue = () => {
    const fs = summary && summary.fields && summary.fields[f.inforce];
    const counts = fs && fs.counts ? Object.entries(fs.counts).filter(([v]) => opts.some((o) => o.value === v)).sort((a, b) => b[1] - a[1]) : [];
    return counts.length ? counts[0][0] : opts.length ? opts[0].value : null;
  };
  // legacy hands the field to the rules editor (start: a condition to
  // vary by, over the one value base; "" for every rule).
  const legacy = (start, base) => {
    varied = null;
    if (outside) { outside.abort(); outside = null; }
    // Back to one value (Value picked over a column read from the file,
    // the rules merged to one): the varied input again. Asked to vary by a
    // condition (start), the editor stays while it still has a row to type
    // the condition in: a row with none typed yet writes no rule.
    const hear = (v, own = v) => {
      // Folded back to an empty list on a key that starts blank: left out
      // again, as when cleared (numberRow below).
      // From Scale or Add: the rules replace the operator.
      if (sens && sens.unset && (sens.state === "scale" || sens.state === "add")) sens.unset();
      rules = v;
      onChange(vector && f.blank_start && Array.isArray(one(v)) && !one(v).length ? [] : v && v.length ? v : null);
      if (one(own) !== undefined) setTimeout(() => box.isConnected && !(start && el.querySelector("[aria-label='remove row']")) && draw(), 0);
    };
    const onNone = () => { rules = []; open.delete(f.key); emit(); draw(); };
    const el = start ? openRules(f, base ?? f.default, hear, ctx.form && ctx.form.fields.some((g) => g.key === f.key) ? { ...ctx, onNone, inheritKey: f.key } : { ...ctx, onNone }, start, rules)
      : variesEditor(f, rules, (v) => hear(v), { ...ctx, legacy: true, startVary: start, onNone });
    box.replaceChildren(h("div", { class: "row wide" }, h("div", { class: "lbl" }, h("span", { text: name })), el));
    box.dataset.view = "rules";
  };
  const check = (t, whole) => {
    const x = whole ? wholeNumber(t) : num(t);
    if (Number.isNaN(x)) return [x, `Must be a number — you typed ${t.trim()}`];
    if (x !== null && f.share && (x < 0 || x > 1)) return [x, `Must be between 0 and 1 — you typed ${t.trim()}`];
    return [x, ""];
  };
  // mistyped: a box holds text that is not a number. The rows are then left
  // as drawn, the text and its error with them (Save is refused while the
  // error shows: shell.js canSave), never drawn again from the last value.
  const mistyped = () => [...box.querySelectorAll(".num.err input")].some((i) => Number.isNaN(num(i.value)));
  // numberRow is a row's source field on a value: its error under label;
  // a choice's the choice source field (blank: none, as a number's).
  const numberRow = (label, small, v, set, opt = {}) => {
    const put = typing(set, () => set(v ?? null));
    const err = h("div", { class: "errtext", "data-num-err": "" });
    const el = choice ? sourceField({ name: opt.aria || label, value: v === null || v === undefined ? "" : String(v), options: opts, unit,
      blank: opt.placeholder ? "none" : undefined, blankMeaning: opt.placeholder ? undefined : f.blank, inherited: !!opt.inh || !!ctx.inherited, more: opt.more, sensitivity: sensOwn(), ...(opt.source || {}),
      onValue: (x) => set(x === "" ? null : x) }) : sourceField({ name: opt.aria || label, value: v === null || v === undefined ? "" : f.whole_scalar ? String(v) : decimalText(v), unit, placeholder: opt.placeholder || "", blankMeaning: opt.placeholder ? undefined : f.blank,
      inherited: !!opt.inh || !!ctx.inherited, more: opt.more, sensitivity: sensOwn(), ...(opt.source || {}),
      onValue: (t) => { const [x, msg] = check(t, f.whole_scalar); err.textContent = msg; el.classList.toggle("err", !!msg); put(x); } });
    return h("div", { class: "row" + (opt.sub ? " sub" : ""), ...(opt.attrs || {}) },
      h("div", { class: "lbl" }, h("span", { text: label }), small ? h("small", { text: small }) : null, err), el);
  };
  // pick varies by d from the field picker.
  const pick = async (v, base) => {
    if (!v) return;
    if (v === "more") return legacy("");
    const d = await pickedDim(v, ctx);
    if (!d) return;
    // A sensitivity: the rows in place, each on Base, nothing written
    // until one is typed (SN2a §4.4, P6).
    if (sens && sensRows(d, base)) return;
    const next = branchesBy(d, base, summary, isNum);
    if (!next) return legacy(d, base);
    rules = next;
    open.add(f.key);
    emit();
    draw();
  };
  const picker = (anchor, base) => menuAt(anchor, pickerItems(schema, summary, builtinDims, holdings), (v) => pick(v, base), { search: "Find a field", name: "varies-by" });
  // variesHead is a varied value's source field (UI03): on Varies by, its
  // text what it varies by (the summary), its menu the standard one.
  // (In a sensitivity the head of rows drawn open is on Varies by
  // whatever the field's state: its rows say what is Base.)
  const variesHead = (sum) => {
    const hs = sens ? Object.create(sens, { state: { get: () => "" } }) : null;
    const el = sourceField({ name, mode: "varies", value: sum, unit, inherited: !!ctx.inherited, menu: () => standardMenu("varies", null), pick: true, sensitivity: hs });
    const t = el.querySelector(".txt");
    if (t) t.dataset.variedSummary = "";
    return el;
  };
  // standardMenu is the standard field's menu (UI03): Default, Value, the
  // in-force file's columns, the tables beside the file, Varies by….
  // mode and cur say where the value is now.
  // relTable is a table picked as the file writes it: relative to the
  // file's folder (ctx.dir) when under it; on a sensitivity's page, a
  // table elsewhere relative too (../tables/x.csv: the file the product
  // page names, never a full folder path), its file being in a folder of
  // its own.
  const relTable = (p) => tablePick({ dir: ctx.dir || "", relative: true }).valueOf(p);
  // readFor is the read a picked table gives the field: the one it has, whole,
  // for its own table (kit.js readPicked).
  const readFor = (p) => {
    const held = rules && rules.length === 1 ? rules[0].raw : null;
    return held && held.from_table && tablePick({ dir: ctx.dir || "", cur: String(held.from_table) }).same(p) ? clone(held) : { from_table: relTable(p) };
  };
  // A schedule on Table in this file (a list, or a list per value of a
  // field: mode "list", "pivot") is a Table in the menu; picked from it,
  // Value is one number again (a pivot's branches collapsed, as Varies
  // by's), Varies by… the rules (a pivot's) or the field picker.
  const standardMenu = async (mode0, cur) => {
    const asTable = mode0 === "list" || mode0 === "pivot";
    const mode = mode0 === "pivot" ? "varies" : mode0;
    const cols = inforceColumns(summary);
    // Read per record: a line's in-force file, or an asset class's
    // holdings file (its link declares the column: from_holdings).
    const canRead = (f.kind === "v_number" || vector) && !f.no_record && (!!ctx.line || !!(ctx.inforce && ctx.inforce.readColumn));
    const tables = await tableChoices(ctx.dir || "", mode === "table" ? cur : "");
    // f.moreSources: entries of the def's own after Varies by… ([{label,
    // small, run(at)}]: a cost item's rate's By policy year).
    // f.no_default: a key the engine has no default for (the collateral's
    // rate on standard loans): no Default, which would not run.
    const { items, opt: mopt } = sourceMenu({ mode: asTable ? "table" : mode, noDefault: !!f.no_default, blank: f.blank ? blankShort(f.blank) : "", valueSmall: vector ? "every year" : "",
      columns: canRead ? cols : [], noColumns: !canRead && ctx.line ? "Not read from the in-force file" : "", columnOn: (c) => mode === "inforce" && cur === c.value, tables,
      more: f.moreSources || [] });
    const at = () => box.querySelector(".src");
    return { items, opt: mopt, pick: async (v) => {
      if (!v) return;
      if (v === "default") { varied = null; valuePicked.delete(f.key); rules = []; emit(); return draw(); }
      if (v === "value" && mode === "varies") {
        // One value for every policy: the branches' one, else the one asked
        // for (stopVarying).
        const t = oneDim(rules, isNum);
        const branches = t ? [...t.rows.map((r) => ({ label: r.key, value: r.value })), ...(t.rest !== undefined ? [{ label: "Any other", value: t.rest }] : [])]
          : vector ? rules.map((r) => ({ label: Object.values(r.when || {}).flat().join(", ") || "Any other", value: r.value })) : [];
        const kept = branches.length ? await stopVarying(name, t ? dimWords(schema, t.dim) : "field", branches) : { value: null };
        if (!kept) return;
        varied = null;
        rules = flat(kept.value); open.delete(f.key); emit(); return draw();
      }
      if (v === "value") {
        if (mode !== "value") { valuePicked.add(f.key); rules = vector ? flat(mode0 === "list" && Array.isArray(cur) && cur.length ? [cur[0]] : []) : flat(null); emit(); draw(); box.querySelector("input")?.focus(); }
        return;
      }
      if (v === "more:Varies by…") {
        if (mapped(rules) || mapped(baseRules())) return toast(MAPPED, "bad");
        // A sensitivity on a value the base varies by one field: its rows
        // in place, each on Base (SN2a §4.4).
        if (sens && (mode0 === "pivot" || mode === "varies") && sensRows("", null)) return;
        if (mode0 === "pivot") return legacy(""); // a list per value: the rules editor, every condition
        if (mode === "varies") return legacy(); // varied already: the rules editor, every condition
        // A schedule's branches start from its list (none: no years).
        return picker(at(), mode === "value" || mode0 === "list" ? cur : vector ? (Array.isArray(cur) ? cur : []) : null);
      }
      const own = (f.moreSources || []).find((m) => "more:" + m.label === v);
      if (own) return own.run(at());
      if (v === "browse") { const p = await browseTable(ctx.dir || "", mode === "table" ? cur : "", name); if (p) { rules = [{ when: {}, raw: readFor(p) }]; emit(); draw(); } return; }
      if (v.startsWith("table:")) { rules = [{ when: {}, raw: { from_table: relTable(v.slice(6)) } }]; emit(); return draw(); }
      if (v.startsWith("inforce:")) {
        const a = await readColumn(ctx, v.slice(8));
        if (!a) return;
        const keep = mode === "inforce" && rules[0].raw.default != null ? { default: rules[0].raw.default } : {};
        rules = [{ when: {}, raw: { from_inforce: a, ...keep } }]; emit(); return draw();
      }
    } };
  };
  // ---- Varies by, opened in place (TB2a, D13) ----------------------
  //
  // A value varied by one field is its rows under the field: one per
  // value of the field (a rule each, its records in the file), then Any
  // other (the values that fall into it named under it), "+ Row for" a
  // value of the file with no row, each row's value the standard source
  // field (Value, an In-force column), the read-back, and Show as rules
  // (the full rule list). A branch table is {dim, rows: [{key, src}],
  // rest: src | undefined}, a src {value}, or a read (readRow): {table}, or
  // {read, default}, an In-force column read per record (a rule's
  // from_inforce; from_holdings on an asset class).
  const holdingsRules = !!(summary && summary.holdings);
  const readKey = holdingsRules ? "from_holdings" : "from_inforce";
  const nounsOf = () => (summary && summary.noun && summary.noun[1] ? summary.noun : holdingsRules ? ["holding", "holdings"] : ["policy", "policies"]);
  const countOf = (d, k) => {
    const dv = summary && summary.dims && summary.dims[d];
    return dv && dv.counts ? dv.counts[String(k)] : undefined;
  };
  const recordWords = (n) => `${Number(n).toLocaleString("en-US")} ${n === 1 ? nounsOf()[0] : nounsOf()[1]}`;
  // rawBranches reads a rule list the page holds whole (a rule reading a
  // column: rules[0].raw) as a branch table by one field; null when it is
  // not one (several fields, codes, a table, a range).
  const rawBranches = (raw) => {
    if (!Array.isArray(raw) || !raw.length) return null;
    let dim = "";
    const rows = [];
    let rest;
    for (const [i, m] of raw.entries()) {
      if (!m || typeof m !== "object" || Array.isArray(m)) return null;
      const conds = Object.keys(m).filter((k) => !ruleValueKeys.includes(k));
      const src = "value" in m ? (m.from_inforce || m.from_holdings || m.from_table ? null : { value: m.value }) : readRow(m);
      if (!src || (src.value !== undefined && (typeof src.value === "object" && src.value !== null))) return null;
      if (!conds.length) {
        if (i !== raw.length - 1) return null;
        rest = src;
        continue;
      }
      if (conds.length > 1 || (dim && conds[0] !== dim)) return null;
      dim = conds[0];
      let k = m[dim];
      if (Array.isArray(k)) { if (k.length !== 1) return null; k = k[0]; }
      if (k === null || typeof k === "object" || isNum(dim) || dim === "issue_age") return null;
      rows.push({ key: String(k), src });
    }
    return dim ? { dim, rows, rest } : null;
  };
  // writeBranches writes a branch table back: plain rules while every row
  // is a value, else the rule list whole (a rule reading a column).
  // condOf is a row's conditions as the file writes them ({plan: UL20}).
  const condOf = (dim, key) => {
    const w = toRules({ dims: [dim], rows: [{ key: [key], value: 0 }] }, isNum)[0].when;
    return Object.fromEntries(Object.entries(w).map(([k, v]) => [k, Array.isArray(v) && v.length === 1 ? v[0] : v]));
  };
  // baseRulesFor are the base's rules for the records whose field dim is
  // key, as the file writes them, in the base's order: each rule with the
  // row's condition added (one naming another value of dim left out),
  // ending at the first that takes every such record.
  const baseRulesFor = (dim, key) => {
    const valueKeys = [...ruleValueKeys, "codes"];
    const flat = (w) => Object.fromEntries(Object.entries(w || {}).map(([k, x]) => [k, Array.isArray(x) && x.length === 1 ? x[0] : x]));
    const rules = [];
    for (const r of baseRules()) {
      if (r.raw == null) { rules.push({ when: flat(r.when), body: { value: clone(r.value) } }); continue; }
      for (const m of Array.isArray(r.raw) ? r.raw : [r.raw]) {
        const when = { ...flat(r.when) }, body = {};
        for (const [k, x] of Object.entries(m)) (valueKeys.includes(k) ? body : when)[k] = clone(x);
        rules.push({ when, body });
      }
    }
    const cond = condOf(dim, key);
    const out = [];
    for (const { when, body } of rules) {
      if (dim in when) {
        const vs = Array.isArray(when[dim]) ? when[dim].map(String) : [String(when[dim])];
        if (!vs.includes(String(cond[dim]))) continue;
      }
      out.push({ ...when, ...cond, ...body });
      if (Object.keys(when).every((k) => k === dim)) break;
    }
    return out;
  };
  // restDefault is Any other put on Default: a rule with no value, or no
  // rule where the field's rules take no blank one (an asset holding's
  // blank can be the portfolio's own value).
  const restDefault = () => (holdingsRules ? undefined : blankSrc());
  // uncovered: records of the file fall into no row of bt (another value
  // of the field, or a blank cell). Not known without the file: false.
  const uncovered = (bt) => {
    const dv = summary && summary.dims && summary.dims[bt.dim];
    if (!dv || holdingsRules) return false;
    return !!dv.many || countOf(bt.dim, "") > 0 || dv.values.some((x) => x !== "" && !bt.rows.some((r) => String(r.key) === String(x)));
  };
  const writeBranches = (bt0) => {
    // A sensitivity writes only the rows typed (not on Base), then the
    // base's own rules for every other record ("as the base's rule"); no
    // row typed, the field is the base's again and nothing is written.
    let bt = bt0, fallback = null, expanded = [];
    if (sens) {
      const typed = bt0.rows.filter((r) => !rowOnBase(r.key, r.src));
      const rest = bt0.rest !== undefined && !rowOnBase(REST, bt0.rest) ? bt0.rest : undefined;
      if (!typed.length && rest === undefined) {
        rules = baseRules().length ? clone(baseRules()) : [];
        if (sens.unset) sens.unset();
        return;
      }
      // One product over a base that gives the field: a row on Base (or
      // typed as the base) is the base's value for its records, written
      // so: the rules replace the base's whole, and the row shows the
      // base's value, which then runs. Over a base leaving it blank, a row
      // on Base is that blank: only the typed rows are written.
      branchDim = bt0.dim;
      let rows = sens.every || !baseRules().length ? typed : bt0.rows.map((r) => ({ key: r.key, src: r.src === undefined ? baseSrcOf(r.key) : r.src }));
      // A row on Base where the base's rules vary by another field (or by
      // more than one): with any other on Base, no rule, so its records
      // fall through to the base's rules after; with any other typed, the
      // base's rules for the row's records, each one's own, ahead of it.
      const own = rows.filter((r) => r.src && r.src.base);
      rows = rows.filter((r) => !(r.src && r.src.base));
      if (own.length && rest !== undefined) expanded = own.flatMap((r) => baseRulesFor(bt0.dim, r.key));
      bt = { dim: bt0.dim, rows, rest };
      if (rest === undefined && baseRules().length) fallback = baseRules();
    }
    // Any other shown at Default while records of the file match no row:
    // written as a last rule with no value, so they run at the default.
    // Left out, the run would stop at the first of them.
    if (bt.rest === undefined && !fallback && uncovered(bt)) {
      bt = { ...bt, rest: blankSrc() };
      if (!sens) bt0.rest = bt.rest;
    }
    const valueOnly = (src) => src.read === undefined && src.table === undefined;
    const plain = bt.rows.every((r) => valueOnly(r.src)) && (bt.rest === undefined || valueOnly(bt.rest));
    const plainBase = !fallback || fallback.every((r) => r.raw == null);
    if (plain && plainBase && !expanded.length) {
      rules = toRules({ dims: [bt.dim], rows: bt.rows.map((r) => ({ key: [r.key], value: r.src.value })), rest: bt.rest ? bt.rest.value : undefined }, isNum);
      if (fallback) rules.push(...clone(fallback));
    } else {
      const body = (src) => (src.table !== undefined ? { from_table: src.table, ...src.keys }
        : src.read !== undefined ? { [readKey]: src.read, ...(src.default !== undefined ? { default: src.default } : {}), ...src.keys } : { value: src.value });
      const list = bt.rows.map((r) => ({ ...condOf(bt.dim, r.key), ...body(r.src) }));
      list.push(...expanded);
      if (bt.rest) list.push(body(bt.rest));
      // The base's rules after, as the file writes them.
      for (const r of fallback || []) {
        if (r.raw != null) { list.push(...(Array.isArray(r.raw) ? clone(r.raw) : [clone(r.raw)])); continue; }
        const w = Object.fromEntries(Object.entries(r.when || {}).map(([k, x]) => [k, Array.isArray(x) && x.length === 1 ? x[0] : x]));
        list.push({ ...w, value: clone(r.value) });
      }
      // Rows a file already holds over such a base (mapped): drawn again as
      // they were, nothing written.
      if (mapped([{ raw: list }])) {
        toast(MAPPED, "bad");
        setTimeout(() => box.isConnected && draw(), 0);
        return;
      }
      rules = [{ when: {}, raw: list }];
    }
    emit();
  };
  // branchField is a row's value as the standard source field: Value, an
  // In-force column (the flyout) or a Table (the rule's own table: amber
  // when records the row matches find no row in it); Any other also
  // Default (restDefault). Holding rules take a table for the whole key
  // only. cond: the row's conditions (none for Any other).
  const branchField = (src, set, aria, rest, cond, rowSens, key) => {
    const reads = src && src.read !== undefined;
    const tabled = src && src.table !== undefined;
    const v = src ? src.value : undefined;
    const unset = !reads && !tabled && (v === null || v === undefined || (Array.isArray(v) && !v.length));
    if (choice) {
      const el = sourceField({ name: aria, value: v === null || v === undefined ? "" : String(v), options: opts, unit, blank: rest ? "none" : undefined, blankMeaning: rest ? undefined : f.blank,
        inherited: !!ctx.inherited, onValue: (x) => set(x === "" && rest ? restDefault() : { value: x === "" ? null : x }, false) });
      el.err = null;
      return el;
    }
    // A list by year (a row of a schedule varied by one field: SN2a): a
    // Table by policy year, its words the list's shape.
    // One year typed is a Value (as restOf reads it at rest), two or more
    // a list on Table.
    const listed = vector && Array.isArray(v) && v.length > 1;
    // Any other put on Default on a sensitivity says so, as a field does.
    const dflt = rest && src && unset && rowSens && !rowSens.state;
    const mode = reads ? "inforce" : tabled || listed ? "table" : dflt ? "default" : "value";
    const err = h("div", { class: "errtext", "data-num-err": "" });
    // (A sensitivity's row on Value: until a number is typed, or once it is
    // undone, the row is the base's and is not written.)
    const wait = (on) => rowSens && rowSens.wait(on);
    const put = typing((x) => { wait(false); set(x === null && rest ? restDefault() : { value: vector ? (x === null ? [] : [x]) : x }, false); }, () => { wait(true); set(src, false, true); });
    const canRead = f.kind === "v_number" && !f.no_record && (!!ctx.line || !!(ctx.inforce && ctx.inforce.readColumn));
    const menu = async () => {
      const tables = holdingsRules ? [{ heading: "Table" }, { label: "For every holding only", value: "", disabled: true, small: "pick Table on the field" }]
        : await tableChoices(ctx.dir || "", tabled ? src.table : "", { noNew: true });
      const { items, opt: mopt } = sourceMenu({ mode: rest && unset ? "default" : mode, noDefault: !rest || !!f.no_default, blank: f.blank ? blankShort(f.blank) : "", columns: canRead ? inforceColumns(summary) : [],
        noColumns: !canRead && ctx.line ? "Not read from the in-force file" : "", columnOn: (c) => reads && attrColumn(summary, src.read) === c.value,
        tables, varies: false, more: vector && !listed && rowPage(key) ? [{ label: listWord(f), small: "a number for each year" }] : [] });
      return { items, opt: mopt, pick: async (x) => {
        if (!x) return;
        if (x === "default") return set(restDefault(), true);
        if (x === "more:" + listWord(f)) { const to = rowPage(key); if (to) location.hash = to; return; }
        // A sensitivity's own row holding a list: an empty box until typed, as from Base.
        if (x === "value" && listed && rowSens) return rowSens.pick("value");
        if (x === "value") { if (reads || tabled) set({ value: reads && src.default !== undefined ? src.default : null }, true); return; }
        // (The row's own table picked again keeps the row's read whole.)
        const take = (p) => set(tabled && tablePick({ dir: ctx.dir || "", cur: src.table }).same(p) ? src : { table: relTable(p) }, true);
        if (x === "browse") { const p = await browseTable(ctx.dir || "", tabled ? src.table : "", name); if (p) take(p); return; }
        if (x.startsWith("table:")) return take(x.slice(6));
        if (x.startsWith("inforce:")) {
          const a = await readColumn(ctx, x.slice(8));
          if (a) set({ read: a, ...(reads && src.default !== undefined ? { default: src.default } : {}) }, true);
        }
      } };
    };
    const coverage = tabled && ctx.line && cond ? { line: ctx.line, key: f.key, file: src.table, shape: "number", columns: src.keys?.columns, between: src.keys?.between, ...(cond ? { rule: cond } : {}) } : null;
    const el = sourceField({ name: aria, mode, value: reads ? attrColumn(summary, src.read) || src.read : tabled ? src.table : listed ? listShape(listWord(f), v) : v === null || v === undefined || (Array.isArray(v) && !v.length) ? "" : decimalText(Array.isArray(v) ? v[0] : v), unit,
      placeholder: rest && !src ? "blank: none" : "", blankMeaning: rest && !src ? undefined : f.blank, inherited: !!ctx.inherited, menu, pick: true, coverage, noRow: f.blank_default?.no_row, sensitivity: rowSens || null,
      // The row's own table's page (TB2b: the file read as the key's).
      tableHref: tabled && ctx.pageHref ? ctx.pageHref + "?file=" + encodeURIComponent(src.table) : listed ? rowPage(key) : ctx.tableHref || null,
      // What a record with no row runs at, in the tooltip: the field's own
      // default where it declares no blank meaning (the scalar's 1).
      defaultText: f.blank ? undefined : f.hint || (f.default != null && typeof f.default !== "object" ? String(f.default) : undefined),
      onValue: (t) => { const [x, msg] = check(t); err.textContent = msg; el.classList.toggle("err", !!msg); put(x); } });
    el.err = err;
    return el;
  };
  // rowPage is the table page of a row's list by year (key: REST for Any
  // other), opened on that row's; null where the rules hold no list of its
  // own (a row still the product's): the page would edit another's.
  const rowPage = (key) => {
    if (!listHref || !rules || listsByOne(rules) !== branchDim) return null;
    const held = rules.some(({ when }) => { const k = (when || {})[branchDim]; return key === REST ? k === undefined : k !== undefined && [].concat(k).join(", ") === String(key); });
    return held ? listHref + (key === REST ? "?any=1" : "?for=" + encodeURIComponent(key)) : null;
  };
  // branchWords is a row's clause in the read-back.
  const branchWords = (src) => (src === undefined ? "none" : src.base ? "the base's own, " + (baseDim() ? "by " + dimWords(schema, baseDim()).toLowerCase() : "by its rules") : src.table !== undefined ? `the table ${String(src.table).split(/[\\/]/).pop()}`
    : src.read !== undefined ? `each ${nounsOf()[0]}'s ${attrColumn(summary, src.read) || src.read} column`
    : src.value === null || src.value === undefined || (Array.isArray(src.value) && !src.value.length) ? "blank"
      : Array.isArray(src.value) ? listShape(listWord(f), src.value).toLowerCase() : decimalText(src.value) + (unit ? " " + unit : ""));
  // A row's sensitivity state (SN2a §4.4): every row starts on Base, the
  // base's value for its records: one product, the base's rule for the
  // row's value, else the base's rule for any other, its one value, or
  // blank; every product, each product's own. A row on Base is never
  // written (writeBranches). Value from Base is an empty box until typed;
  // Default, a rule with no value.
  const REST = "\u0000rest";
  // branchDim is the field the rows drawn vary by (drawBranches).
  let branchDim = "";
  const pendingRows = new Set();
  // waitingRows are the pending rows whose typed number was undone.
  const waitingRows = new Set();
  const blankSrc = () => ({ value: vector ? [] : null });
  // baseRules are the base's rules as the page holds them (one product;
  // none on every product, or when the base leaves the key blank).
  const baseRules = () => {
    const b = sens && !sens.every && sens.baseSet !== false ? sens.baseValue : null;
    return Array.isArray(b) ? b : [];
  };
  // baseDim is the one field the base's rules vary by: "" for one value
  // or one read for every policy, null when they vary by more than one
  // field or in another shape.
  const baseDim = () => {
    const b = baseRules();
    if (!b.length || one(b) !== undefined) return "";
    if (b.length === 1 && b[0].raw && typeof b[0].raw === "object" && !Array.isArray(b[0].raw) && !Object.keys(b[0].when || {}).length) return "";
    const rb = b.length === 1 && b[0].raw != null ? rawBranches(b[0].raw) : null;
    if (rb) return rb.dim;
    const t = oneDim(b, isNum);
    return t ? t.dim : null;
  };
  // BASE_OWN is a row's source on Base where the base's rules vary by
  // another field than the rows (or by more than one): the base has no
  // one value for the row's records, so the row is the base's rules for
  // them, whatever they give each one (writeBranches).
  const BASE_OWN = { base: true };
  const baseSrcOf = (key) => {
    const b = baseRules();
    if (!b.length) return blankSrc();
    const bd = baseDim();
    if (bd !== "" && bd !== branchDim) return clone(BASE_OWN);
    const single = one(b);
    if (single !== undefined) return single === null ? blankSrc() : { value: clone(single) };
    // A base read from a table or a column for every policy: that read,
    // for each row's records.
    const whole = b.length === 1 && b[0].raw && typeof b[0].raw === "object" && !Array.isArray(b[0].raw) && !Object.keys(b[0].when || {}).length ? b[0].raw : null;
    const read = whole && readRow(whole);
    if (read) return read;
    const rb = b.length === 1 && b[0].raw != null ? rawBranches(b[0].raw) : null;
    const t = rb ? null : oneDim(b, isNum);
    const rows = rb ? rb.rows : t ? t.rows.map((x) => ({ key: x.key, src: { value: x.value } })) : [];
    const rest = rb ? rb.rest : t && t.rest !== undefined ? { value: t.rest } : undefined;
    const hit = key === REST ? null : rows.find((x) => String(x.key) === String(key));
    return clone(hit ? hit.src : rest || blankSrc());
  };
  // rowOnBase: a row whose value is the base's for its records.
  // One the sensitivity holds of its own is not on Base (form.js rulesOf).
  const ownRow = (key) => !!(sens && sens.rules) && sens.rules.own(branchDim, key === REST ? null : key);
  // noValue: a row with a source that gives nothing, Default on Any other.
  const noValue = (src) => !!src && src.read === undefined && src.table === undefined && !src.base && (src.value === null || src.value === undefined || (Array.isArray(src.value) && !src.value.length));
  const keepRest = (on, was) => { if (sens && sens.rules && sens.rules.keep) sens.rules.keep(on && !f.no_default, was); };
  const rowOnBase = (key, src) => !ownRow(key) && (waitingRows.has(key) || !pendingRows.has(key) && (src === undefined ? key === REST : same(src, baseSrcOf(key))));
  // sensRows opens the rows in place on a sensitivity (dim d; "" for the
  // field the base's rules vary by): one per value of the field in the
  // in-force file (or the base's rows), each on Base, or on the value the
  // field holds now when the sensitivity sets one (cur). False when there
  // is nothing to draw rows for.
  const sensRows = (d, cur) => {
    const t = baseRules().length ? oneDim(baseRules(), isNum) : null;
    const dim = d || (t && t.dim) || "";
    if (!dim) return false;
    const dv = summary && summary.dims && summary.dims[dim];
    const keys = [...(t && t.dim === dim ? t.rows.map((r) => String(r.key)) : []), ...(dv && !dv.many ? dv.values.map(String) : [])].filter((k, i, xs) => k !== "" && xs.indexOf(k) === i);
    if (!keys.length) return false;
    const own = sens.state === "" && cur != null && !(Array.isArray(cur) && !cur.length);
    // From Scale or Add: the rows replace the operator.
    if ((sens.state === "scale" || sens.state === "add") && sens.unset) sens.unset();
    pendingRows.clear();
    waitingRows.clear();
    open.add(f.key);
    branchDim = dim;
    drawBranches({ dim, rows: keys.map((k) => ({ key: k, src: own ? { value: clone(cur) } : baseSrcOf(k) })), rest: undefined });
    return true;
  };
  const rowSensOf = (bt, r, key) => {
    const bs = baseSrcOf(key);
    const redraw = () => drawBranches(bt);
    return {
      // Every product, once a row is typed: a rule list replaces each
      // product's own, so the rows not typed run blank and are drawn so,
      // not as Base (SN2a's open defect 1: what will run, P3).
      get state() {
        if (pendingRows.has(key)) return "value";
        const typed = sens.every && (bt.rows.some((x) => !rowOnBase(x.key, x.src)) || !rowOnBase(REST, bt.rest));
        return rowOnBase(key, r.src) && !typed ? "base" : "";
      },
      base: sens.every ? sens.base || sens.ownWord || "each product's own" : bs.value === null || (Array.isArray(bs.value) && !bs.value.length) ? (sens.base || (f.blank ? blankShort(f.blank) : "none")) : branchWords(bs),
      canScale: false, canAdd: false, every: !!sens.every,
      get lose() { return !rowOnBase(key, r.src); },
      wait: (on) => { if (on && pendingRows.has(key)) waitingRows.add(key); else waitingRows.delete(key); },
      pick: (v) => {
        pendingRows.delete(key);
        waitingRows.delete(key);
        // Any other on Default is this file's own, not Base, whatever the
        // product gives now. (On Value, it stays as it is until typed.)
        if (key === REST && v !== "value") keepRest(v === "default");
        if (v === "base") { if (sens.rules) sens.rules.release(branchDim, key === REST ? null : key); r.src = key === REST ? undefined : clone(bs); }
        else if (v === "value") { pendingRows.add(key); return redraw(); }
        else if (v === "default") r.src = key === REST ? restDefault() : blankSrc();
        writeBranches(bt);
        redraw();
      },
    };
  };
  let outside = null;
  // varied is the rows the value varies by now (null once it stopped, or its
  // rules are edited whole): a pick landing in a row of others is not used.
  let varied = null;
  const drawBranches = (bt) => {
    branchDim = bt.dim;
    varied = bt;
    if (outside) { outside.abort(); outside = null; }
    // A value written after the rows typed (the base's rules after them)
    // is a row only once: the first that matches applies.
    if (sens) bt.rows = bt.rows.filter((r, i) => bt.rows.findIndex((x) => String(x.key) === String(r.key)) === i);
    const dn = dimWords(schema, bt.dim);
    const dl = dn.toLowerCase();
    const nr = bt.rows.length + (bt.rest !== undefined ? 1 : 0);
    const sum = `${dn} · ${nr} ${nr === 1 ? "rule" : "rules"}`;
    const isOpen = open.has(f.key);
    // A sensitivity with no row typed: the field is still the base's; folded
    // it is on Base again, and open its head is untinted (P5).
    const untyped = !!sens && bt.rows.every((r) => rowOnBase(r.key, r.src)) && rowOnBase(REST, bt.rest);
    const toggle = () => { if (open.has(f.key)) open.delete(f.key); else open.add(f.key); if (untyped && !open.has(f.key)) return draw(); drawBranches(bt); };
    const head = variesHead(sum);
    if (untyped) { head.classList.remove("linked"); head.dataset.untyped = ""; }
    const txt = head.querySelector(".txt");
    if (txt) {
      txt.classList.add("vtoggle");
      txt.setAttribute("role", "button");
      txt.tabIndex = 0;
      txt.setAttribute("aria-expanded", String(isOpen));
      txt.addEventListener("click", toggle);
      txt.addEventListener("keydown", (e) => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); toggle(); } });
    }
    const chev = h("button", { type: "button", class: "chev", "aria-expanded": String(isOpen), "aria-label": name + (isOpen ? ": hide the values" : ": show the values"), "data-varied-toggle": "", onclick: toggle, text: isOpen ? "⌃" : "⌄" });
    const headRow = h("div", { class: "row vhead-row", "data-varied-row": "" }, h("div", { class: "lbl", text: name }), head, chev);
    if (!isOpen) {
      box.dataset.view = "collapsed";
      box.replaceChildren(headRow);
      return;
    }
    box.dataset.view = "expanded";
    // Clicking outside the rows folds them (a menu, tooltip or dialog of
    // theirs aside).
    outside = new AbortController();
    const sig = outside.signal;
    setTimeout(() => document.addEventListener("mousedown", (e) => {
      if (!box.isConnected) { outside && outside.abort(); return; }
      if (box.contains(e.target) || e.target.closest(".kmenu, .ktip, dialog, .toast") || mistyped()) return;
      open.delete(f.key);
      if (sens && bt.rows.every((r) => rowOnBase(r.key, r.src)) && rowOnBase(REST, bt.rest)) return draw();
      drawBranches(bt);
    }, { signal: sig }), 0);
    // Any other cleared is on Default as picked is; undo (back) puts it as it
    // was drawn.
    const restOwn = ownRow(REST) && noValue(bt.rest);
    const set = (r, rest) => (src, redraw, back) => {
      if (varied !== bt && pickLanding()) return losePick(name, NOT_TAKEN);
      if (rest) keepRest(back ? restOwn : noValue(src), noValue(r.src));
      r.src = src;
      writeBranches(bt);
      if (redraw) drawBranches(bt);
    };
    const dv = summary && summary.dims && summary.dims[bt.dim];
    const fileVals = dv && !dv.many ? dv.values : null;
    const others = fileVals ? fileVals.filter((x) => !bt.rows.some((r) => String(r.key) === String(x))) : null;
    const chip = h("span", { class: "chip", "data-varied-chip": bt.dim }, dn,
      h("button", { type: "button", class: "chipx", "aria-label": "Stop varying by " + dl, "data-varied-collapse": "", onclick: async () => {
        const vals = [...bt.rows.map((r) => ({ label: r.key, value: r.src.value ?? null })), ...(bt.rest !== undefined ? [{ label: "Any other " + dl, value: bt.rest.value ?? null }] : [])];
        const kept = await stopVarying(name, dn, vals);
        if (!kept) return;
        // One value now: Any other is on Default again only when picked.
        if (sens && sens.rules && sens.rules.single) sens.rules.single(bt.dim);
        varied = null;
        rules = flat(kept.value);
        open.delete(f.key);
        emit();
        draw();
      } }, "×"));
    const another = button("+ Another field", () => menuAt(another, pickerItems(schema, summary, builtinDims, holdings).filter((x) => x.value !== "dim:" + bt.dim), async (v) => {
      if (!v) return;
      if (v === "more") return legacy("");
      const d = await pickedDim(v, ctx);
      if (d) legacyAdd(d);
    }, { search: "Find a field", name: "varies-by" }), "link", { "data-varied-another": "" });
    const bar = h("div", { class: "row sub wide vbar", "data-varied-bar": "" },
      h("div", { class: "vbarline" }, h("span", { class: "vbarlbl", text: "Varies by" }), chip, another),
      h("small", { class: "vbarnote", text: `The first row that matches a ${nounsOf()[0]} applies.` }));
    const label = (k) => String(k).charAt(0).toUpperCase() + String(k).slice(1);
    const rowEl = (r) => {
      const n = countOf(bt.dim, r.key);
      const el = branchField(r.src, set(r), `${name}, ${dl} ${r.key}`, false, condOf(bt.dim, r.key), sens ? rowSensOf(bt, r, r.key) : null, r.key);
      // Over every product's file (SN2a §4.4): each product's count the
      // tooltip.
      const byLine = summary && summary.dims && summary.dims[bt.dim] && summary.dims[bt.dim].by_line;
      const per = byLine ? Object.entries(byLine).map(([l, cs]) => `${l} ${recordWords(cs[String(r.key)] || 0)}`).join(" · ") : "";
      return h("div", { class: "row sub", "data-branch": r.key }, h("div", { class: "lbl" }, h("span", { text: label(r.key) }), n !== undefined ? h("small", { text: recordWords(n), title: per || null, "data-per-line": per || null }) : null, el.err), el);
    };
    const restRow = () => {
      const r = { get src() { return bt.rest; }, set src(x) { bt.rest = x; } };
      const el = branchField(bt.rest, set(r, true), `${name}, any other ${dl}`, true, undefined, sens ? rowSensOf(bt, r, REST) : null, REST);
      const blanks = countOf(bt.dim, "") || 0;
      const named = (others || []).map((x) => { const n = countOf(bt.dim, x); return n !== undefined ? `${x} · ${recordWords(n)}` : x; });
      if (blanks > 0) named.push(`blank · ${recordWords(blanks)}`);
      const small = others === null ? `Records whose ${dl} is none of the above` : named.length ? named.join(", ") : "None in the file today";
      return h("div", { class: "row sub", "data-branch-rest": "" }, h("div", { class: "lbl" }, h("span", { text: "Any other " + dl }), h("small", { text: small }), el.err), el);
    };
    const adds = (others || []).map((x) => button("+ Row for " + x, () => {
      const like = sens ? baseSrcOf(String(x)) : bt.rest !== undefined ? clone(bt.rest) : { value: typeof f.default === "number" ? f.default : null };
      bt.rows.push({ key: String(x), src: like });
      writeBranches(bt);
      drawBranches(bt);
    }, "link", { "data-row-for": String(x) }));
    // A row on Base (a sensitivity) reads as the base's.
    // On every product a rule list replaces each product's own whole: once
    // a row is typed, the others run blank, and the words say so.
    const own = (sens && sens.ownWord) || "each product's own";
    const words = (k, src) => (sens && rowOnBase(k, src) ? (!sens.every ? "as the base" : untyped ? own : "blank (a rule list replaces " + own + ")") : branchWords(src));
    const clause = (k, src) => `For ${k}, ${words(k, src)}.`;
    const said = [...bt.rows.map((r) => clause(r.key, r.src)),
      bt.rest !== undefined || (others && others.length) || sens ? `For any other ${dl}${others && others.length ? " (" + others.join(", ") + ")" : ""}, ${words(REST, bt.rest)}.` : ""].filter(Boolean).join(" ");
    fill(box, headRow, bar, ...bt.rows.map(rowEl), restRow(),
      ...(adds.length ? [h("div", { class: "row sub vadds" }, h("div", { class: "lbl" }, ...adds))] : []),
      h("div", { class: "row sub wide" }, h("p", { class: "readback vread", "data-varied-readback": "", text: said })),
      // (Not on a sensitivity's page: the rules editor has no Base, SN2b §2.1.)
      sens ? null : h("div", { class: "row sub" }, h("div", { class: "lbl" }, button("Show as rules", () => legacy(), "link", { "data-varied-table": "" }))));
  };
  // legacyAdd hands the field to the rules editor with another field to
  // vary by (+ Another field).
  const legacyAdd = (d) => {
    varied = null;
    if (outside) { outside.abort(); outside = null; }
    const el = variesEditor(f, rules, (v) => { rules = v; onChange(v); if (one(v) !== undefined) setTimeout(() => box.isConnected && draw(), 0); }, { ...ctx, legacy: true, addVary: d, onNone: () => { rules = []; open.delete(f.key); emit(); draw(); } });
    box.replaceChildren(h("div", { class: "row wide" }, h("div", { class: "lbl" }, h("span", { text: name })), el));
    box.dataset.view = "rules";
  };
  // restOf is how the value is drawn at rest (the field's source and its
  // text, and the standard menu's mode and value for it): what Base shows
  // on one product, where the value the page holds is the base's.
  // rs: another rule list drawn the same way (the base's: sensOwn).
  const restOf = (rs = rules) => {
    if (rs === null) return { mode: "inforce", value: inforceCol(), menu: null };
    if (!rs.length) return { mode: "default", value: "", menu: ["default", null] };
    const raw = rs.length === 1 && rs[0].raw != null && Object.keys(rs[0].when || {}).length === 0 ? rs[0].raw : null;
    if (raw && typeof raw === "object" && raw.from_inforce && !raw.codes) return { mode: "inforce", value: attrColumn(summary, raw.from_inforce) || raw.from_inforce, menu: ["inforce", attrColumn(summary, raw.from_inforce) || raw.from_inforce] };
    if (raw && typeof raw === "object" && raw.from_table) return { mode: "table", value: String(raw.from_table), menu: ["table", String(raw.from_table)] };
    const single = one(rs);
    if (single !== undefined && choice) return { mode: "value", value: single == null ? "" : String((opts.find((x) => x.value === single) || {}).label || single), menu: null };
    if (single !== undefined && vector) {
      const xs = Array.isArray(single) ? single : [];
      return xs.length > 1 ? { mode: "table", value: listShape(listWord(f), xs), menu: ["list", xs] } : { mode: "value", value: xs.length ? decimalText(xs[0]) : "", menu: ["value", xs] };
    }
    if (single !== undefined) return { mode: "value", value: single == null ? "" : f.whole_scalar ? String(single) : decimalText(single), menu: ["value", single] };
    const dim = vector ? listsByOne(rs) : "";
    if (dim) return { mode: "table", value: `${listWord(f)} · varies by ${dimWords(schema, dim).toLowerCase()}`, menu: ["pivot", null] };
    const t = !vector ? oneDim(rs, isNum) : null;
    const n = t ? t.rows.length + (t.rest !== undefined ? 1 : 0) : rs.length;
    return { mode: "varies", value: `${t ? dimWords(schema, t.dim) : "Varies by"} · ${n} ${n === 1 ? "rule" : "rules"}`, menu: ["varies", null] };
  };
  // sensOwn is the sensitivity state a field drawn on its own source (a
  // Value, Default, a column, a table the sensitivity sets) is drawn
  // with: its Base words the base's value at rest, never the field's own
  // text (kit.js baseWords' fallback), which is the sensitivity's.
  const sensOwn = () => {
    if (!sens || sens.base || sens.every || !sens.baseSet) return sens;
    const b = sens.baseValue;
    const r = restOf(Array.isArray(b) ? b : b == null ? [] : [{ when: {}, value: b }]);
    return r.value ? Object.create(sens, { base: { value: r.value } }) : sens;
  };
  // drawSens draws the field on Base, Scale, Add or a Value waiting for
  // its first keystroke: one row, its menu the standard one (with the
  // sensitivity's head: kit.js); typed in, the field is drawn as any.
  const drawSens = () => {
    const r = restOf();
    box.dataset.view = "sens";
    // Undone, the field is the base's again.
    const was = rules;
    const put = typing((x) => { rules = x === null ? [] : flat(vector ? [x] : x); emit(); }, () => { rules = was; if (sens.unset) sens.unset(); else emit(); });
    const err = h("div", { class: "errtext", "data-num-err": "" });
    const el = sourceField({ name, mode: choice && sens.state === "value" ? "value" : r.mode, value: r.value, unit, blankMeaning: f.blank, options: choice ? opts : undefined,
      defaultText: f.blank ? undefined : f.default != null && typeof f.default !== "object" ? String(f.default) : undefined, sensitivity: sens, pick: true,
      // A list by year on Base opens its table page, as on a product.
      tableHref: vector && r.mode === "table" ? listHref : null,
      menu: () => (choice ? choiceSourceMenu() : standardMenu(...(r.menu || ["value", null]))),
      onValue: (t) => {
        if (choice) { if (t !== "") { rules = flat(t); emit(); setTimeout(() => box.isConnected && draw(), 0); } return; }
        const [x, msg] = check(t, f.whole_scalar && sens.state === "value");
        err.textContent = msg;
        el.classList.toggle("err", !!msg);
        put(x);
      } });
    if (el.input && sens.state === "value") el.input.addEventListener("blur", () => setTimeout(() => { if (box.isConnected && !sens.state && !mistyped()) draw(); }, 0));
    box.replaceChildren(h("div", { class: "row" + (ctx.sub ? " sub" : ""), "data-sens-row": "" }, h("div", { class: "lbl" }, h("span", { text: name }), note ? h("small", { "data-note": "", text: note }) : null, err), el));
  };
  const draw = () => {
    box.dataset.view = "";
    if (outside) { outside.abort(); outside = null; }
    if (sens && sens.state) return drawSens();
    if (rules === null) {
      // From the in-force file: the field's column, linked.
      box.dataset.view = "inforce";
      const el = sourceField({ name, mode: "inforce", value: inforceCol(), unit, inherited: !!ctx.inherited, sensitivity: sens, ...inforceSource(),
        more: [{ label: "Varies by…", run: (at) => picker(at, commonValue()) }] });
      const fs = summary && summary.fields && summary.fields[f.inforce];
      const n = (summary && summary.records) || 0;
      const counts = fs && fs.counts && !fs.counts_many ? Object.entries(fs.counts).filter(([, c]) => c > 0).sort((a, b) => b[1] - a[1]) : [];
      const small = counts.length ? counts.map(([v, c]) => `${v === "" ? "blank" : v} ${Math.round((100 * c) / Math.max(n, 1))}%`).join(", ") : "";
      box.replaceChildren(h("div", { class: "row", "data-inforce-source": f.inforce }, h("div", { class: "lbl" }, h("span", { text: name }), small ? h("small", { text: small }) : null), el));
      return;
    }
    const single = one(rules);
    // The standard source field (UI03): Default, Value, In-force, Table,
    // Varies by… on one box, whichever of them the value is now.
    const raw = rules.length === 1 && rules[0].raw != null && Object.keys(rules[0].when || {}).length === 0 ? rules[0].raw : null;
    const reads = raw && typeof raw === "object" && raw.from_inforce && !raw.codes;
    const tabled = raw && typeof raw === "object" && raw.from_table;
    // A file's own key set to none (key: ~, a Default saved over a base
    // file: the base's value removed) is on Default too, as a key left out.
    const blankOwn = !choice && !valuePicked.has(f.key) && rules.length === 1 && rules[0].raw == null && Object.keys(rules[0].when || {}).length === 0 && rules[0].value == null;
    const none = rules.length === 0 || blankOwn;
    if ((!choice && (none || reads)) || tabled) {
      box.dataset.view = none ? "default" : reads ? "inforce" : "table";
      const mode = none ? "default" : reads ? "inforce" : "table";
      const value = reads ? attrColumn(summary, raw.from_inforce) || raw.from_inforce : tabled ? String(raw.from_table) : "";
      const err = h("div", { class: "errtext", "data-num-err": "" });
      const was = rules;
      const put = typing((x) => { rules = x === null ? [] : flat(vector ? [x] : x); emit(); }, () => { rules = was; emit(); });
      // f.hint: the gray example an empty field shows (a balloon
      // extension's 0.01), its blank meaning still the tooltip.
      // f.blank_words: the page's own words for the blank (an item page's
      // "for life"), in place of the schema's.
      // A schedule's table file opens the key's own table page (listHref:
      // an item's key, not its list's).
      const el = sourceField({ name, mode, value, unit, blankMeaning: f.blank, blankDefault: f.blank_words ? undefined : f.blank_default, defaultText: f.blank_words || f.hint || (f.blank ? undefined : f.default != null && typeof f.default !== "object" ? String(f.default) : undefined),
        inherited: !!ctx.inherited, menu: () => (choice ? choiceSourceMenu() : standardMenu(mode, value)), pick: true, coverage: tabled ? coverageReq(raw) : null, noRow: f.blank_default?.no_row, tableHref: (tabled && listHref) || ctx.tableHref || ctx.pageHref || null, sensitivity: sensOwn(),
        // Typing in the Default box gives a Value (kit.js): the rest of the
        // field follows when the box is left.
        onValue: mode === "default" ? (t) => {
          const [x, msg] = check(t, f.whole_scalar);
          err.textContent = msg;
          el.classList.toggle("err", !!msg);
          // A schedule's value is a list: one number for every year.
          put(x);
        } : undefined });
      if (mode === "default" && el.input) el.input.addEventListener("blur", () => { if (rules.length) setTimeout(() => box.isConnected && !mistyped() && draw(), 0); });
      // In-force: what the column holds, its warnings, and what a blank
      // cell means (stop the run, or a value), under the field.
      const under = [];
      if (reads) {
        const facts = columnFacts(summary, raw.from_inforce, f.unit);
        if (facts && (facts.range || facts.bad)) under.push(h("small", { "data-read-facts": "", text: [facts.range ? "In the file: " + facts.range : "", facts.bad ? `${facts.bad.toLocaleString()} ${facts.bad === 1 ? "cell is not a number" : "cells are not numbers"}: ${facts.badValues.join(", ")}` : ""].filter(Boolean).join(" · ") }));
        under.push(...columnWarningEls(summary, value));
      }
      const row = h("div", { class: "row" + (ctx.sub ? " sub" : "") }, h("div", { class: "lbl" }, h("span", { text: name }), note ? h("small", { "data-note": "", text: note }) : null, ...under, err), el);
      const blank = reads ? blankChoice(f, rules[0].raw, columnFacts(summary, raw.from_inforce, f.unit), f.default, () => { emit(); }, ctx) : null;
      fill(box, row, blank ? h("div", { class: "row sub wide", "data-read-blanks": "" }, blank) : null);
      return;
    }
    if (rules.length === 1 && rules[0].raw != null) {
      const rt = !choice && !vector ? rawBranches(rules[0].raw) : null;
      return rt ? drawBranches(rt) : legacy();
    }
    // A sensitivity's rows (typed rows, then the base's): drawn as rows in
    // place, a schedule's too (SN2a §4.4).
    if (sens && single === undefined && !choice) {
      const t = oneDim(rules, isNum);
      if (t) return drawBranches({ dim: t.dim, rows: t.rows.map((r) => ({ key: String(r.key), src: { value: r.value } })), rest: t.rest === undefined ? undefined : { value: t.rest } });
    }
    if (vector && single !== undefined) {
      const xs = Array.isArray(single) ? single : [];
      if (xs.length > 1) {
        // A list of years: a Table by policy year (TB3, D1), its shape the
        // field's text, the field opening its table page.
        box.dataset.view = "list";
        const head = sourceField({ name, mode: "table", value: listShape(listWord(f), xs), unit, tableHref: listHref,
          inherited: !!ctx.inherited, menu: () => standardMenu("list", xs), pick: true, sensitivity: sensOwn() });
        head.dataset.list = "";
        box.replaceChildren(h("div", { class: "row" + (ctx.sub ? " sub" : "") }, h("div", { class: "lbl" }, h("span", { text: name }), note ? h("small", { "data-note": "", text: note }) : null), head), ...[noPage(xs)].filter(Boolean));
        return;
      }
      box.dataset.view = "one";
      // An empty list is none, said in the box (its blank meaning, else
      // "none"); a key that starts blank (f.blank_start) is left out again
      // once cleared (Default: its blank meaning).
      box.replaceChildren(numberRow(name, note, xs.length ? xs[0] : null, (x) => { rules = x === null && f.blank_start ? [] : flat(x === null ? [] : [x]); emit(); },
        { aria: name, source: { menu: () => standardMenu("value", one(rules) ?? []) }, sub: !!ctx.sub, placeholder: f.blank ? undefined : "none" }), ...[noPage(xs)].filter(Boolean));
      return;
    }
    if (single !== undefined) {
      box.dataset.view = "one";
      // In-force: the number read per record from one of the line's
      // attributes ({from_inforce}), drawn by the rules editor's kit view.
      // Every column of the file (UI01_6c): a pick read through the
      // attribute reading it, declared now when none does.
      const cols = inforceColumns(summary);
      const reads = f.kind === "v_number" && !f.no_record && !!ctx.line && cols.length > 0;
      const source = choice ? { menu: choiceSourceMenu, pick: true } : reads ? { sources: ["value", "inforce"], columns: cols,
        onSource: async (kind, col) => {
          if (kind !== "inforce" || !col) return;
          const a = await readColumn(ctx, col);
          if (!a) return;
          rules = [{ when: {}, raw: { from_inforce: a } }]; emit(); legacy();
        } } : {};
      const std = choice ? source : { menu: () => standardMenu("value", single) };
      // Blank (a switch just turned on): its example as the hint
      // (f.hint), never a value.
      box.replaceChildren(numberRow(name, note, single, (x) => { rules = flat(x); emit(); },
        { aria: name, source: std, sub: !!ctx.sub, placeholder: single == null && f.hint ? f.hint : undefined, more: choice ? [{ label: "Varies by…", run: (at) => picker(at, single) }] : [] }));
      return;
    }
    if (vector) {
      // A list per value of one field: a Table by policy year that varies
      // by that field (TB3, D9), opening its table page; else the rules.
      const dim = listsByOne(rules);
      if (!dim) return legacy();
      box.dataset.view = "pivot";
      const head = sourceField({ name, mode: "table", value: `${listWord(f)} · varies by ${dimWords(schema, dim).toLowerCase()}`, unit, tableHref: listHref,
        inherited: !!ctx.inherited, menu: () => standardMenu("pivot", null), pick: true, sensitivity: sensOwn() });
      head.dataset.list = "pivot";
      box.replaceChildren(h("div", { class: "row" + (ctx.sub ? " sub" : "") }, h("div", { class: "lbl" }, h("span", { text: name }), note ? h("small", { "data-note": "", text: note }) : null), head));
      return;
    }
    const t = oneDim(rules, isNum);
    if (!t) return legacy();
    return drawBranches({ dim: t.dim, rows: t.rows.map((r) => ({ key: r.key, src: { value: r.value } })), rest: t.rest === undefined ? undefined : { value: t.rest } });
  };
  draw();
  return box;
}

// listsByOne is the field a schedule's rules vary by when each is a list
// by year (or none: yearLists) on one value, or a few named together, of
// that one field (plan: [MB20, MB20L]), Any other last: a table that varies
// by the field (TB3, D9; tablepage.js reads it so); "" for any other rules.
function listsByOne(rules) {
  if (!yearLists(rules)) return "";
  let dim = "";
  const seen = new Set();
  for (const [i, r] of rules.entries()) {
    const ws = Object.keys(r.when || {});
    if (!ws.length) { if (i !== rules.length - 1) return ""; continue; }
    if (ws.length !== 1 || (dim && ws[0] !== dim) || ws[0] === "issue_age") return "";
    dim = ws[0];
    const k = r.when[dim];
    const ks = Array.isArray(k) ? k : [k];
    if (!ks.length || ks.some((x) => x === null || typeof x === "object" || (Array.isArray(k) && typeof x !== "string")) || seen.has(ks.join(", "))) return "";
    seen.add(ks.join(", "));
  }
  return dim;
}

// varyBy opens the field picker under anchor for a value that varies as a
// whole (a block: the crediting rules, whose one rate's "Varies by…"
// varies the block): a field picked whose file values are listed gives
// done(rules, d), a branch per value each the value it had; anything else
// (several fields, a band, a field the file does not list) done(null, d)
// with the field to start the rules editor on ("" for every rule).
function varyBy(anchor, ctx, value, done) {
  const summary = ctx.summary;
  const isNum = (d) => !!summary && (summary.attr_numbers || []).includes(d);
  menuAt(anchor, pickerItems(ctx.schema || {}, summary), async (v) => {
    if (!v) return;
    if (v === "more") return done(null, "");
    const d = await pickedDim(v, ctx);
    if (!d) return;
    const next = branchesBy(d, value, summary, isNum);
    return next ? done(next, d) : done(null, d);
  }, { search: "Find a field", name: "varies-by" });
}

// openRules is the rules editor varyBy's (null, d) opens over value, one
// value for every policy: started on the field d ("" for More than one
// field…: every rule, the fields left to pick). Opening it changes
// nothing: set(x, rules) hears the editor only once its rules differ from
// the value it opened on (a field ticked, a row whose key is still blank,
// write nothing); rules back to that value after a change are set as was,
// the field as it was held (when given). rules are the editor's own.
function openRules(f, value, set, ctx, d, was) {
  const opening = flat(clone(value));
  let moved = false;
  // The form's key the rules are (ctx.inheritKey), when the file took it
  // from its base as the editor opened: back to the opening value, it is
  // the base's again (inherited, not written as the file's own).
  const key = ctx.inheritKey;
  const inherited = !!key && !!ctx.form && !!ctx.form.isOwn && ctx.form.isOwn(key) === false;
  return variesEditor(f, opening, (r) => {
    const back = same(r, opening);
    if (!moved && back) return;
    moved = true;
    set(back && was !== undefined ? clone(was) : r, r);
    if (back && inherited) ctx.form.inherit(key);
  }, { ...ctx, legacy: true, startVary: d });
}

// varyWhole is Varies by… on a value a page draws itself that varies as a
// whole (varyBy): a field whose values the file lists, a rule per value
// (o.set(rules), then o.draw()); anything else (More than one field…, a
// band, a field the file does not list) the rules editor (openRules) in
// place of the anchor's row, or filling o.into, under o.f's name. The
// editor's rules reach o.set as they change; back to one value for every
// policy, o.draw() draws the value again. o.f is the field the editor
// edits (its kind the rule's value's), o.was the field as it is held,
// o.inheritKey the form's key it is (openRules: inherited again when put
// back).
function varyWhole(anchor, ctx, value, o) {
  varyBy(anchor, ctx, value, (next, d) => {
    if (next) { o.set(next); o.draw(); return; }
    const el = openRules(o.f, value, (x, r) => { o.set(x); if (one(r) !== undefined) o.draw(); }, o.inheritKey ? { ...ctx, inheritKey: o.inheritKey } : ctx, d, o.was);
    const row = h("div", { class: "row wide", "data-vary-rules": "" }, h("div", { class: "lbl" }, h("span", { text: o.f.name || "" })), el);
    if (o.into) fill(o.into, row);
    else (anchor.closest(".row") || anchor).replaceWith(row);
  });
}

registerEditor("varies", variesEditor);
registerEditor("varied", variedInput);
export { variesEditor, variedInput, choices, varyBy, openRules, varyWhole };
