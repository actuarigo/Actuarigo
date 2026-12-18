// inforcemap.js: the in-force fields an input page reads per policy (the
// face, the account value, the loan balance, the premiums paid to date,
// the premium-paying years, a death benefit option), each the standard
// source field (UI03): Default (not mapped: the field's blank meaning),
// Value (one value for every record, the format's value:), In-force (a
// column of the file; a column another field reads says which), Table (a
// CSV keyed by other in-force fields, the format's from_table) and Varies
// by… (values by one in-force field, the format's rule list). Every pick
// writes the product's file format through the product page's link
// (ctx.inforce, pages/policies.js: mapField for a column, the layout
// wizard's save path, asking before a column read for another field is
// moved; writeFormat for the rest). Without the link (a file opened
// outside the product page) the field is shown, not changed.

import { h, modal, num, dirname, tableChoices, browseTable, segmented } from "./ui.js";
import { sourceField, menuAt, blankShort, sourceMenu, SOURCE_MENU } from "./kit.js";

// NOT_MAPPED is the field's text for a field the format does not read,
// without a blank meaning.
export const NOT_MAPPED = "not mapped";

// unmappedBlank is what a field no column feeds means, for the muted text
// of its source field (UI02_2d): its blank meaning through the product
// page's link, else "not mapped", in muted text, not violet.
export const unmappedBlank = (ctx, key) => (ctx && ctx.inforce && ctx.inforce.blankOf && ctx.inforce.blankOf(key)) || NOT_MAPPED;

// mappedColumn is the column the format reads a field from ("" when it
// reads none; the columns, comma separated, of a field read from several).
export function mappedColumn(s, key) {
  const mp = s && s.mapped && s.mapped[key];
  if (mp && mp.columns && mp.columns.length) return mp.columns.join(", ");
  if (mp && mp.value != null) return "always " + mp.value;
  if (mp && mp.table) return "table " + mp.table;
  if (mp && mp.rules) return "rules by policy";
  return "";
}

// absentWords is what a field or attribute reads when its format's column is not in
// the file and the format gives a value for a blank (the summary's absent,
// absent_columns and blank): every record reads that value (a list: in
// the entries whose columns are not there). "" for any other.
export function absentWords(mp, noun = "policy") {
  if (!mp || !mp.absent || mp.blank == null) return "";
  const cols = (mp.absent_columns || []).length ? mp.absent_columns : mp.columns || [];
  const which = cols.length === 1 ? `Column ${cols[0]} isn't` : `Columns ${cols.join(", ")} aren't`;
  // A list read from several columns: only those entries read the value.
  const place = (mp.columns || []).length > 1 ? (cols.length === 1 ? " in its place" : " in their place") : "";
  return `${which} in this file, so every ${noun} reads ${mp.blank}${place}, the format's value for a blank.`;
}

// readerOf is the field another field's column is read for (its name),
// "" for a column no field reads.
export function readerOf(s, col, except) {
  for (const [name, mp] of Object.entries((s && s.mapped) || {})) {
    if (name !== except && mp && (mp.columns || []).includes(col)) return name;
  }
  return "";
}

// sourceOf is where the format gives a field now: default (not mapped),
// value, inforce (a column), table or varies (rules).
function sourceOf(mp) {
  if (!mp) return "default";
  if ((mp.columns || []).length) return "inforce";
  if (mp.rules) return "varies";
  if (mp.table) return "table";
  if (mp.value != null) return "value";
  return "inforce";
}

// ruleField is the in-force field a rule's key names (plan: plan_code).
const ruleField = (k) => (k === "plan" ? "plan_code" : k);

// simpleRules reads a rule list of the form Varies by… writes (one key,
// one value each, then everyone else) as {by, rows: {value: x}, rest};
// null for any other.
function simpleRules(rules) {
  if (!Array.isArray(rules) || !rules.length) return null;
  let by = "";
  const rows = {};
  let rest = null;
  for (const [i, r] of rules.entries()) {
    if (!r || typeof r !== "object") return null;
    const keys = Object.keys(r).filter((k) => k !== "value");
    if (!("value" in r)) return null;
    if (!keys.length) { if (i !== rules.length - 1) return null; rest = r.value; continue; }
    if (keys.length !== 1 || (by && keys[0] !== by)) return null;
    by = keys[0];
    let v = r[by];
    if (by === "issue_age" && Array.isArray(v) && v.length === 2 && v[0] === v[1]) v = v[0];
    if (Array.isArray(v) || (v && typeof v === "object")) return null;
    rows[String(v)] = r.value;
  }
  return { by, rows, rest };
}

// rulesWords is a rule list in a few words: "by plan", "3 rules".
function rulesWords(rules, label) {
  const s = simpleRules(rules);
  if (s && s.by) return "by " + label(ruleField(s.by)).toLowerCase();
  return `${(rules || []).length} ${(rules || []).length === 1 ? "rule" : "rules"}`;
}

// inforcePick is an in-force field's standard source field: o.key the
// field, o.name its label, o.unit the unit tab, ctx the form's context
// (ctx.inforce the link, ctx.summary the page's summary). A pick writes
// the format; o.onMapped hears a write. o.attribute: o.key is a declared
// attribute of the format (an asset class's Classification): read from a
// column or one value (Value, In-force column; the summary's
// attr_mapped), written to the format's attributes, its kind and default
// kept.
export function inforcePick(o, ctx) {
  const link = ctx && ctx.inforce && ctx.inforce.mapField ? ctx.inforce : null;
  const s = (link && link.summary && link.summary()) || (ctx && ctx.summary) || null;
  const attr = !!o.attribute;
  const mp = attr ? (s && s.attr_mapped ? s.attr_mapped[o.key] || null : null) : s && s.mapped ? s.mapped[o.key] : null;
  const label = (name) => (link && link.labelOf ? link.labelOf(name) : name);
  const def = (link && link.fieldOf && link.fieldOf(o.key)) || {};
  // o.options: the choice's labels on this page (an asset class's Fixed,
  // Floating), else its catalog values as they are.
  const options = o.options && o.options.length ? o.options : (def.choices || []).length ? def.choices.map((c) => ({ value: c, label: c }))
    : def.kind === "switch" ? [{ value: "Y", label: "Yes" }, { value: "N", label: "No" }] : null;
  // A blank that is one of the choices reads as its label.
  const blank0 = unmappedBlank(ctx, o.key);
  const blank = ((options || []).find((x) => x.value === blank0) || {}).label || blank0;
  const col = mp && (mp.columns || []).length ? mp.columns.join(", ") : "";
  // The format's folder: a table's path is written relative to it.
  const dir = s && s.layout ? dirname(s.layout) : "";
  const rel = (p) => (dir && p.startsWith(dir) ? p.slice(dir.length).replace(/^[\\/]+/, "") : p);
  const done = (ok, x) => { if (ok && o.onMapped) o.onMapped(x); return ok; };
  const write = async (spec) => {
    if (!link || !link.writeFormat) return false;
    if (attr) {
      return done(await link.writeFormat((L) => {
        L.attributes ||= {};
        const old = L.attributes[o.key] || {};
        const keep = {};
        if (old.kind) keep.kind = old.kind;
        if (old.default !== undefined) keep.default = old.default;
        if (spec) L.attributes[o.key] = { ...spec, ...keep };
      }), "");
    }
    return done(await link.writeFormat((L) => { if (spec) L.fields[o.key] = spec; else delete L.fields[o.key]; }), "");
  };
  const map = async (c) => link && (attr ? (c ? write({ column: c }) : false) : done(await link.mapField(o.key, c), c));
  let mode = sourceOf(mp);
  let el;
  // swap puts a field drawn again in place of the one shown (and its
  // error line in the row's label).
  const swap = (next) => {
    if (el.errEl && el.errEl.isConnected) el.errEl.replaceWith(next.errEl);
    el.replaceWith(next);
    el = next;
  };
  // check reads a typed value: [the text to write, its error].
  const check = (t) => {
    const x = String(t ?? "").trim();
    if (options || def.kind === "text") return [x, ""];
    const n = num(x);
    if (Number.isNaN(n)) return [x, `Must be a number — you typed ${x}`];
    if (n !== null && def.kind === "integer" && !Number.isInteger(n)) return [x, `Must be a whole number — you typed ${x}`];
    return [n === null ? "" : String(n), ""];
  };
  const commit = async (t) => {
    const [x, msg] = check(t);
    if (msg) return;
    if (x === "") { if (mode !== "default") await write(null); return; }
    if (mp && mp.value != null && String(mp.value) === x && !(mp.columns || []).length) return;
    await write({ value: x });
  };
  const menu = async () => {
    const fams = link && link.yearFamilies ? link.yearFamilies(o.key) : [];
    const cols = ((s && s.columns) || []).map((c) => {
      const other = readerOf(s, c, o.key);
      return { label: c, value: c, on: mode === "inforce" && col === c, small: other ? "read for " + label(other) : "" };
    });
    const tables = attr ? null : link ? await tableChoices(dir, mode === "table" ? mp.table : "") : [{ heading: "Table" }, { label: "No tables yet", value: "", disabled: true }];
    // A list by policy year may read one column per year (PREM_Y1,
    // PREM_Y2, …): each family of numbered columns the file holds, above
    // the columns (the standard menu, kit.js sourceMenu).
    const { items, opt: mopt } = sourceMenu({ mode, blank: blankShort(blank), valueSmall: "every policy", columns: cols,
      columnsBefore: fams.map((fm, i) => ({ label: `${fm.cols[0]} … ${fm.cols[fm.cols.length - 1]}`, value: "years:" + i, small: `one column per policy year (${fm.cols.length})`,
        on: !!(mp && (mp.columns || []).join() === fm.cols.join()) })), tables, varies: attr ? false : { on: mode === "varies" }, noDefault: attr });
    return { items, opt: mopt, pick: async (v) => {
      if (!v || !link) return;
      if (v === "default") return mode === "default" ? undefined : (mp && (mp.columns || []).length ? map(null) : write(null));
      if (v === "value") {
        if (mode === "value") return;
        mode = "value";
        swap(draw(""));
        (el.querySelector("input, select"))?.focus();
        return;
      }
      if (v.startsWith("inforce:")) return map(v.slice(8));
      if (v.startsWith("years:")) { const fm = fams[Number(v.slice(6))]; if (fm) await write({ columns: fm.cols.slice() }); return; }
      if (v === "browse") { const p = await browseTable(dir, mode === "table" ? mp.table : "", o.name); if (p) await write({ from_table: rel(p) }); return; }
      if (v.startsWith("table:")) return write({ from_table: rel(v.slice(6)) });
      if (v === "more:Varies by…") return variesBy(el.querySelector(".src") || el);
    } };
  };
  // variesBy picks the in-force field the value varies by, then asks the
  // value for each of its values in the file and for everyone else.
  const variesBy = (anchor) => {
    const dims = Object.entries((s && s.dims) || {}).filter(([, d]) => d && d.count > 0);
    const now = simpleRules(mp && mp.rules);
    const items = dims.length ? dims.map(([k, d]) => ({ label: label(ruleField(k)), value: k, on: now && now.by === k, disabled: d.many,
      small: d.many ? "too many values" : `${d.count} ${d.count === 1 ? "value" : "values"}` }))
      : [{ label: SOURCE_MENU.noFile, value: "", disabled: true }];
    menuAt(anchor, items, (k) => k && askValues(k, now && now.by === k ? now : null), { search: "Find a field", name: "varies-by" });
  };
  const askValues = async (by, now) => {
    const d = s.dims[by];
    const vals = (d.values || []).filter((v) => v !== "");
    const boxes = new Map();
    const box = (key, v) => {
      const cur = v === undefined || v === null ? "" : String(v);
      const input = options ? h("select", { "aria-label": key, "data-vary-value": key },
        [h("option", { value: "", text: blankShort(blank) }), ...options.map((x) => h("option", { value: x.value, text: x.label }))])
        : h("input", { type: "text", inputMode: "decimal", value: cur, placeholder: blankShort(blank), "aria-label": key, "data-vary-value": key, spellcheck: false });
      input.value = cur;
      boxes.set(key, input);
      return input;
    };
    const rows = vals.map((v) => h("div", { class: "row" }, h("div", { class: "lbl" }, h("span", { text: v })), box(v, now ? now.rows[v] : undefined)));
    const rest = h("div", { class: "row" }, h("div", { class: "lbl" }, h("span", { text: "Everyone else" }), h("small", { text: "blank: " + blankShort(blank) })), box("", now ? now.rest : undefined));
    const err = h("div", { class: "errtext", "data-vary-err": "" });
    const ok = await modal({ title: `${o.name} · by ${label(ruleField(by)).toLowerCase()}`, body: h("div", { class: "vary-values", "data-vary-by": by }, ...rows, rest, err),
      actions: [{ label: "Cancel" }, { label: "Save", primary: true, value: true, run: () => {
        for (const [k, i] of boxes) { const [, m] = check(i.value); if (m) { err.textContent = (k || "Everyone else") + ": " + m; return false; } }
        return true;
      } }] });
    if (!ok) return;
    const out = [];
    const val = (t) => { const [x] = check(t); return options || def.kind === "text" ? x : Number(x); };
    for (const v of vals) {
      const t = boxes.get(v).value.trim();
      if (t === "") continue;
      out.push({ [by]: by === "issue_age" ? [Number(v), Number(v)] : v, value: val(t) });
    }
    const r = boxes.get("").value.trim();
    if (r !== "") out.push({ value: val(r) });
    await write(out.length ? { rules: out } : null);
  };
  const draw = (value) => {
    const err = h("div", { class: "errtext", "data-num-err": "" });
    const common = { name: o.name, unit: o.unit || "", blankMeaning: blank, pick: !!link, disabled: !link && !s, inherited: !!(ctx && ctx.inherited), menu };
    let f;
    if (mode === "default" || mode === "value") {
      const typed = (t) => { const [, msg] = check(t); err.textContent = msg; f.classList.toggle("err", !!msg); };
      f = sourceField({ ...common, mode, value: mode === "value" ? value : "", options: mode === "value" ? options : null,
        onValue: (t) => { typed(t); if (options) commit(t); } });
      if (f.input && !options) f.input.addEventListener("change", () => commit(f.input.value));
      if (mode === "default" && options) {
        // A choice typed from Default: the dropdown, empty.
        f.input && f.input.addEventListener("focus", () => { mode = "value"; swap(draw("")); el.querySelector("select")?.focus(); }, { once: true });
      }
    } else if (mode === "inforce") {
      f = sourceField({ ...common, mode, value: col, blankMeaning: col ? undefined : blank });
      // The column is not in this file: what every policy reads instead,
      // quiet, under the label.
      const words = absentWords(mp, (ctx && ctx.inforce && ctx.inforce.noun) || "policy");
      if (words) {
        f.errEl = h("div", { class: "help", "data-absent": o.key, text: words });
        f.dataset.inforceKey = o.key;
        f.dataset.mapped = col;
        f.dataset.inforceSource = mode;
        return f;
      }
    } else if (mode === "table") {
      f = sourceField({ ...common, mode, value: mp.table });
    } else {
      f = sourceField({ ...common, mode: "table", tab: "Varies by", value: rulesWords(mp.rules, label) });
      f.dataset.varies = "";
    }
    f.dataset.inforceKey = o.key;
    f.dataset.mapped = col;
    f.dataset.inforceSource = mode;
    if (mode === "default" || (mode === "inforce" && !col)) f.classList.add("unmapped");
    f.errEl = err;
    return f;
  };
  el = draw(mode === "value" ? String(mp.value) : "");
  return el;
}

// mappedRow is an in-force field's row on a kit page: its label, the
// values found under it (o.small), and its source field.
export function mappedRow(o, ctx) {
  const pick = inforcePick(o, ctx);
  // o.small: text, or nodes (an asset class's rating scale with its link).
  const small = !o.small ? null : typeof o.small === "string" ? h("small", { text: o.small }) : h("small", {}, o.small);
  const row = h("div", { class: "row" + (o.sub ? " sub" : ""), id: "inforce-" + o.key, "data-inforce": o.key, "data-inforce-source": o.key },
    h("div", { class: "lbl" }, h("span", { class: "fname", text: o.name }), small, pick.errEl), pick);
  const sc = scaleRow(o, ctx);
  if (!sc) return row;
  const box = h("div", { class: "krowset", "data-inforce-set": o.key }, row, sc);
  return box;
}

// scaleRow is a number read from a column: the amounts' scale (units,
// thousands, percent ÷ 100), the format's scale:, a sub-row under the
// field (UI04: what the old source picker asked, kept with the standard
// field). null when the field is not a number read from one column.
function scaleRow(o, ctx) {
  const link = ctx && ctx.inforce && ctx.inforce.writeFormat ? ctx.inforce : null;
  const s = (link && link.summary && link.summary()) || null;
  const mp = s && s.mapped ? s.mapped[o.key] : null;
  const def = (link && link.fieldOf && link.fieldOf(o.key)) || {};
  if (!link || !mp || !mp.columns || mp.columns.length !== 1 || def.kind !== "number") return null;
  const cur = mp.scale || 1;
  const opts = [[1, "Units"], [1000, "Thousands"], [0.01, "Percent ÷ 100"]];
  const seg = segmented(o.name + ": amounts in the file are", opts, cur, async (v) => {
    const ok = await link.writeFormat((L) => { const f = L.fields[o.key]; if (!f) return; if (v === 1) delete f.scale; else f.scale = v; });
    if (ok && o.onMapped) o.onMapped();
  });
  return h("div", { class: "row sub", "data-inforce-scale": o.key }, h("div", { class: "lbl" }, h("span", { text: "Amounts in the file are" })), seg);
}
