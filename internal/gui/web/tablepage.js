// tablepage.js: the table page (UI01_3c, generalized by TB2b, D4): the
// one full-width page of a table for every field on Table, liability and
// asset. Drawn by form.js for a block with table_of (the COI, mortality,
// premium rate, dividend scale and lapse table pages) and for any field's
// table:<key> sub-page (TB2b; ?file= a table file read as the key's, a
// Varies by row's own; ?new=1 a new table).
//
// Its groups, in order: Table (the file, its row opening the drawer to
// pick another, kit.js tableBrowser; Used by: every product, class and key
// naming it, GET /api/table/grid), the block's own items (a COI basis),
// Shape (Rows and Columns: the indexes offered on the product or
// holdings side; Varies by: key-column chips with + Add; Between rows;
// Past the last row and, for issue age × policy year, the last column),
// Values (a switch per varies-by value, then the grid, whose index values
// are cells typed in; rows and columns added and removed), and the
// read-back (shape and ranges, each row's span, how it reads between and
// past rows, and one quiet line when the coverage check finds misses).
//
// How a table is stored (TB2b §3, D6): a list key's (by policy or
// projection year) stays inline in its key while its shape stays that (its
// index, no second index, no varies-by); any other shape becomes a long
// CSV in a tables/ folder beside the assumptions file (named from the file
// and the input), the key a from_table pick. A generic table is written
// back to its CSV in long form with its metadata. Files with no writer
// and previews over the CSV limit use the same grid in read-only mode.
// On a current COI table's page the cells above the
// guaranteed maximum are amber (POST /api/charges/coi-check). The page's
// Save writes the table first (the form's beforeSave hooks), then the
// YAML; leaving with unsaved changes asks first (leaveTablePage).

import { h, button, fill, basename, dirname, resolvePath, pickFile, num, isVarying, modal, segmented } from "./ui.js";
import { registerEditor, flat, one } from "./form.js";
import { menuAt, tableBrowser, coverageOf, blankShort, firstValueWords, tableMetadata, note, usedLinks } from "./kit.js";
import { api } from "./api.js";
import { shell, reroute } from "./shell.js";

// toSavedTable: a new table's page, its table written and the field
// pointing at it, is the page of the file it wrote: its route without
// ?new=1 at once (replaced, so no route change asks to save the page while
// its Save is still running: on a document page the table's route is a
// page of its own, and its redraw would draw a new table again), then,
// once the Save is done (the shell clean), drawn afresh.
const toSavedTable = () => {
  const to = location.hash.split("?")[0];
  history.replaceState(null, "", to);
  const go = (n) => {
    if (location.hash !== to) return;
    if (shell.dirty) { if (n < 100) setTimeout(() => go(n + 1), 50); return; }
    reroute();
  };
  setTimeout(() => go(0), 0);
};

// The rows drawn before "… n more ages".
const FIRST_ROWS = 40;

// INDEX_WORDS name the indexes a table's rows step along (D7).
const INDEX_WORDS = { policy_year: "Policy year", attained_age: "Attained age", calendar_year: "Calendar year", projection_year: "Projection year",
  loan_age: "Loan age", years_to_maturity: "Years to maturity", time_held: "Time held", post_level_year: "Post-level year",
  issue_age: "Issue age", years_waited: "Years waited", tenor: "Tenor", wal_at_valuation: "Weighted average life" };
// OUTSIDE_WORDS say an input's rule past an index's rows (its field's
// outside tag, TB5): stop, zero; any other holds.
const OUTSIDE_WORDS = { stop: "outside the rows the run stops", zero: "0 outside the rows" };
// outsideWords is the Past the last row line of a standard table's input:
// each index's rule, "Holds the last row" when every one holds.
const outsideWords = (inp, used) => {
  const o = inp.outside || {};
  const parts = used.filter((x) => x && OUTSIDE_WORDS[o[x]]).map((x) => indexWords(x) + ": " + OUTSIDE_WORDS[o[x]]);
  const held = used.filter((x) => x && !OUTSIDE_WORDS[o[x]]);
  if (!parts.length) return "Holds the last row";
  return [...parts, ...(held.length ? [held.map(indexWords).join(", ") + ": holds the last row"] : [])].join(" · ");
};
// ownIndexWords are the open table input's own names for its indexes (a
// declared shape's, inp.index_words: a cost table's rows are "Year", VP2c),
// set as its page is drawn.
let ownIndexWords = {};
const indexWords = (x) => ownIndexWords[x] || INDEX_WORDS[x] || String(x || "").replace(/_/g, " ").replace(/^./, (c) => c.toUpperCase());
const lower = (s) => s.replace(/^./, (c) => c.toLowerCase());
// firstIndex is a new row's index value on an index.
const firstIndex0 = (x) => (x === "policy_year" || x === "projection_year" || x === "post_level_year" ? "1" : x === "calendar_year" ? String(new Date().getFullYear()) : "0");

// The open page's unsaved table (leaveTablePage).
let pending = null;

// Save As may commit an inline grid to the form, but must never run the
// original document's side effects or modify its referenced files.
export async function prepareTableCopy() {
  if (!pending?.el.isConnected || !pending.dirty()) return true;
  return pending.prepare();
}

// leaveTablePage asks before a table page's unsaved changes are left
// (the product and class pages' route change): true to leave, the changes
// dropped.
export async function leaveTablePage() {
  if (!pending || !pending.dirty() || !pending.el.isConnected) return true;
  const ok = await modal({ title: "Leave the table?", body: h("p", { text: "Its changes are not saved: leaving drops them." }),
    actions: [{ label: "Keep editing" }, { label: "Leave", primary: true, value: true }] });
  if (ok) pending = null;
  return !!ok;
}

// fileOfValue is the table file a field's value names ("" for none): a
// path, {file, columns}, a rule list's one value or its from_table.
const fileOfValue = (v) => {
  const x = Array.isArray(v) ? (v.length === 1 && v[0] && v[0].raw && typeof v[0].raw === "object" && !Array.isArray(v[0].raw) ? v[0].raw : one(v)) : v;
  if (typeof x === "string") return x;
  if (x && typeof x === "object" && !Array.isArray(x)) return typeof x.file === "string" ? x.file : typeof x.from_table === "string" ? x.from_table : "";
  return "";
};
const pickOfValue = (v) => {
  const x = Array.isArray(v) ? (v.length === 1 && v[0] && v[0].raw ? v[0].raw : one(v)) : v;
  return x && typeof x === "object" && !Array.isArray(x) ? x : {};
};
const CONTINUE = "continue_by_attained_age";
// listOfValue is a list key's value in one of its inline forms (null when
// it is none): a list of numbers by year, an ART scale {start_age, rates},
// a map {year: value}, steps [{age, value}]; a rule list's one value
// (Varies by on nothing); or a list by year per value of one field (TB3,
// D9: the rules [{when: {plan: UL10}, value: [...]}, ..., {when: {},
// value: [...]}] a pivot by plan was, a rule's values several named
// together, plan: [MB20, MB20L]), {form: "years", by: {dim, rules}}.
const isNum = (e) => typeof e === "number" || e === null;
// ANY is the varies-by value of a list per value's Any other.
const ANY = "\u0000any";
const pivotOf = (v) => {
  if (!Array.isArray(v) || !v.length || !v.every((e) => e && typeof e === "object" && "when" in e && Array.isArray(e.value) && e.value.every(isNum) && e.raw === undefined)) return null;
  let dim = "";
  const keys = new Set();
  for (const [i, r] of v.entries()) {
    const ws = Object.keys(r.when || {});
    if (!ws.length) { if (i !== v.length - 1) return null; continue; }
    if (ws.length !== 1 || (dim && ws[0] !== dim)) return null;
    dim = ws[0];
    // One value, or several named together (plan: [MB20, MB20L]).
    const k = r.when[dim];
    const ks = Array.isArray(k) ? k : [k];
    if (dim === "issue_age" || !ks.length || ks.some((x) => x === null || typeof x === "object" || (Array.isArray(k) && typeof x !== "string"))) return null;
    if (keys.has(ks.join(", "))) return null;
    keys.add(ks.join(", "));
  }
  if (!dim) return null;
  return { form: "years", by: { dim, rules: v } };
};
// keyText is a pivot rule's value of its field (ANY for Any other).
const keyText = (r, dim) => { const k = (r.when || {})[dim]; return k === undefined ? ANY : Array.isArray(k) ? k.join(", ") : String(k); };
const listOfValue = (v) => {
  const p = pivotOf(v);
  if (p) return p;
  const x = Array.isArray(v) && v.length && v.every((e) => e && typeof e === "object" && "when" in e) ? (v.length === 1 && Object.keys(v[0].when || {}).length === 0 ? v[0].value ?? v[0].raw : undefined) : v;
  if (Array.isArray(x) && x.length && x.every(isNum)) return { form: "years", list: x };
  // A list by year chosen with no year yet (an item's Rate › By policy
  // year: its one rule's empty list) opens as that list, its first row blank.
  if (Array.isArray(x) && !x.length && x !== v) return { form: "years", list: x };
  if (Array.isArray(x) && x.length && x.every((e) => e && typeof e === "object" && "age" in e && "value" in e)) return { form: "steps", list: x };
  if (x && typeof x === "object" && !Array.isArray(x)) {
    if (Array.isArray(x.rates) && x.rates.every(isNum) && Object.keys(x).every((k) => k === "start_age" || k === "rates")) return { form: "art", list: x.rates, start: Number(x.start_age ?? 0) };
    const ks = Object.keys(x);
    if (ks.length && ks.every((k) => /^\d+$/.test(k) && isNum(x[k]))) return { form: "map", map: x };
  }
  return null;
};

// keyPlace is where a table's key lives in the form's values: its own
// field, or (a key inside a block or a list's item: a GLWB's withdrawal
// steps, glwb[1].utilization_by_age) its field and the path under it;
// get() its value, set(v) a new one, in the value's own form (a rule list
// stays one).
function keyPlace(f, ctx) {
  const fields = (ctx.form && ctx.form.fields) || (ctx.schema && ctx.schema.fields);
  if (!fields || fields.some((x) => x.key === f.key)) return { get: () => ctx.values[f.key], set: (v) => ctx.set(f, v) };
  const parent = fields.filter((x) => f.key.startsWith(x.key + ".") || f.key.startsWith(x.key + "[")).sort((a, b) => b.key.length - a.key.length)[0];
  if (!parent) return { get: () => ctx.values[f.key], set: (v) => ctx.set(f, v) };
  // The path's steps: a key, or [n] a list's item.
  const sub = [...f.key.slice(parent.key.length).matchAll(/\.([^.[\]]+)|\[(\d+)\]/g)].map((m) => (m[2] !== undefined ? Number(m[2]) : m[1]));
  // A block's value: the object, or a rule list's one value or raw.
  const root = (v) => (Array.isArray(v) && v.length === 1 && v[0] && typeof v[0] === "object" && "when" in v[0] ? v[0].value ?? v[0].raw : v);
  const isRules = (v) => Array.isArray(v) && v.length > 0 && v.every((e) => e && typeof e === "object" && "when" in e);
  // A rule's place (death_benefit[1].face_by_policy_year: the field's rule
  // list by index, TB3): the rules themselves, each rule's value stepped
  // into.
  const rulesFirst = typeof sub[0] === "number" && isRules(ctx.values[parent.key]);
  const start = (v) => (rulesFirst ? v : root(v));
  const ruleAt = (o, k) => (typeof k === "number" && isRules(o) && o[k] && typeof o[k] === "object" ? o[k] : null);
  // An item's varied key (an expense's rate by policy year) names a table
  // file as its loader reads one: {from_table: file} (fileRule).
  const leaf = sub[sub.length - 1];
  const leafDef = typeof leaf === "string" ? (parent.item || []).find((g) => g.key === leaf) : null;
  return {
    fileRule: !!leafDef && /^v_/.test(leafDef.kind || "") && leafDef.kind !== "v_path",
    get: () => sub.reduce((o, k) => { const rl = ruleAt(o, k); return rl ? rl.value ?? rl.raw : o && typeof o === "object" ? o[k] : undefined; }, start(ctx.values[parent.key])),
    set: (x) => {
      const whole = JSON.parse(JSON.stringify(ctx.values[parent.key] ?? {}));
      const r = start(whole) || {};
      let o = r;
      sub.slice(0, -1).forEach((k, i) => {
        const rl = ruleAt(o, k);
        if (rl) { o = rl.value = rl.value && typeof rl.value === "object" ? rl.value : {}; return; }
        o = o[k] = o[k] && typeof o[k] === "object" ? o[k] : typeof sub[i + 1] === "number" ? [] : {};
      });
      const last = sub[sub.length - 1];
      const rl = ruleAt(o, last);
      // A list's own value as a rule list (an item's varied schedule: its
      // item schema's v_ kind, or a rule list now) is written back as one.
      const def = typeof last === "string" ? (parent.item || []).find((g) => g.key === last) : null;
      if (rl) rl.value = x;
      else o[last] = (isRules(o[last]) || (def && /^v_/.test(def.kind || ""))) && !isRules(x) ? flat(x) : x;
      ctx.set(parent, rulesFirst ? whole : whole === r || !Array.isArray(whole) ? r : whole);
    },
  };
}

// csvCell quotes a cell when it needs it.
const csvCell = (c) => (/[",\n\r]/.test(c) ? '"' + c.replace(/"/g, '""') + '"' : c);

// itemFromYear is the first policy year of the list item a key is in
// (expenses.items[2].rate_by_policy_year: item 2's from_policy_year, as
// the open page holds it), when one value for every policy above 1; else
// 0.
function itemFromYear(key, values) {
  const m = /^(.+)\[(\d+)\]\.(\w+_)?by_policy_year$/.exec(key);
  if (!m) return 0;
  const list = one(values[m[1]]) ?? values[m[1]];
  const item = Array.isArray(list) ? list[Number(m[2])] : null;
  const v = item ? item.from_policy_year : undefined;
  const x = Array.isArray(v) ? one(v) : v;
  return Number.isInteger(x) && x > 1 ? x : 0;
}

function tablePage(block, f, itemParts, ctx) {
  const dir = ctx.dir || "";
  const q = new URLSearchParams(location.hash.split("?")[1] || "");
  const fileParam = block.generic ? q.get("file") || "" : "";
  const isNew = !!block.generic && q.get("new") === "1";
  const place = keyPlace(f, ctx);
  const value = place.get();
  const ref = fileOfValue(value);
  const rel = isNew ? "" : fileParam || ref;
  const list = !isNew && !fileParam ? listOfValue(value) : null;
  const path = rel ? resolvePath(dir, rel) : "";
  const cls = ((/^#\/asset\/([^/?]+)/.exec(location.hash) || [])[1] || "") ? decodeURIComponent(/^#\/asset\/([^/?]+)/.exec(location.hash)[1]) : "";
  const page = h("div", { class: "ktablepage", "data-table-page-of": f.key, "data-table-source": isNew ? "new" : list ? "inline" : rel ? "file" : "none" });
  const p = f.key.replace(/coi\.(guaranteed_)?table$/, "");
  const current = /(^|\.)coi\.table$/.test(f.key) && /^(universal_life|indexed_universal_life)\.$/.test(p);

  // fileRule is the key's value naming table file r ({from_table}, as a
  // varied key names one), with rule's settings; keep: the reading rule's
  // own settings (columns, between) kept too, for a copy of the same
  // table. A named item's varied key is set through its item (keyPlace),
  // never as a key of its own.
  const fileRaw = Array.isArray(value) && value.length === 1 && value[0] && value[0].raw && typeof value[0].raw === "object" && !Array.isArray(value[0].raw) ? value[0].raw : {};
  const fileRule = (r, rule, keep) => [{ when: {}, raw: { ...(keep ? fileRaw : {}), from_table: r, ...(rule || {}) } }];
  // setFile sets the field to another table file, in the field's own form
  // (keep: the same table copied, its reading rule kept).
  let replaced = false;
  const setFile = (v, keep) => {
    replaced = true;
    const r = /^([\\/]|[A-Za-z]:)/.test(v) && dir && v.startsWith(dir.replace(/[\\/]$/, "") + "/") ? v.slice(dir.replace(/[\\/]$/, "").length + 1) : v;
    if (place.fileRule) place.set(fileRule(r, null, keep));
    else if (f.kind === "v_path" || f.kind === "path" || f.kind === "corridor") place.set(isVarying(f) ? flat(r) : r);
    else if (f.kind === "rate_table") place.set(value && typeof value === "object" && !Array.isArray(value) && value.columns ? { file: r, columns: value.columns } : r);
    else place.set(fileRule(r));
  };
  // pickTable opens the table browser to set the field to another table.
  const pickTable = async (anchor) => {
    const r = await tableBrowser({ anchor, dir, cur: rel, noNew: true, shape: f.table_shape || "" });
    if (!r || !r.value) return;
    let v = r.value;
    if (v === "browse") v = await pickFile({ start: path || dir, title: f.name });
    if (!v) return;
    setFile(v);
    if (block.generic && (fileParam || isNew)) location.hash = location.hash.split("?")[0];
    ctx.form.redraw();
  };
  // Where the table is used (CL4b item 5): one line under the page's
  // title, each place a link (the browser's Used by), so a change to a
  // shared table shows what follows it.
  const used = h("p", { class: "kusedline muted small", "data-used-by": "" });
  const fileRow = h("div", { class: "row", "data-table-file": "" },
    h("div", { class: "lbl" }, h("span", { text: "Table" })),
    h("span", { class: "val mono", "data-table-name": "", text: rel ? basename(rel) : list ? "In this file, by " + lower(indexWords(listIndexWord(f.key))) : isNew ? "New table" : "No table yet" }),
    h("button", { type: "button", class: "chev", "aria-label": "Pick another table", "data-table-pick": "", onclick: (e) => pickTable(e.currentTarget), text: "›" }));
  // Where the table's tags go (CL4a), after its header's lines.
  const tagsAt = document.createComment("tags");
  const head = h("section", { class: "kgroup", "data-group": "Table" }, h("div", { class: "group" }, fileRow, tagsAt, itemParts));
  const shapeBox = h("div", { class: "group", "data-table-shape": "" });
  const shapeGroup = h("section", { class: "kgroup", "data-group": "Shape" }, h("div", { class: "gh", text: "Shape" }), shapeBox);
  const gridHead = h("div", { class: "gh" }, h("span", { "data-grid-title": "", text: "Values" }));
  const gridBox = h("div", { class: "group kgridbox" });
  const readBack = h("div", { class: "readback", "data-table-readback": "" });
  const quiet = h("p", { class: "muted small", "data-table-coverage": "", hidden: true });
  const valuesBox = h("section", { class: "kgroup", "data-group": "Values" }, gridHead, gridBox);
  page.append(used, head, shapeGroup, valuesBox,
    h("section", { class: "kgroup", "data-group": "Read-back" }, h("div", { class: "gh", text: "Read-back" }), h("div", { class: "group" }, readBack, quiet)));
  // A sensitivity's page (P9, SN2b §5): a table file the base reads is
  // shown read only until "Change it in this sensitivity" copies it into
  // the sensitivity's folder (SN1a §5's copy) and the field reads the
  // copy, tinted; a table the sensitivity owns (in its folder) is edited.
  const sensFile = typeof ctx.sensitivity === "string" ? ctx.sensitivity : "";
  const clean = (p) => p.replace(/\\/g, "/").split("/").reduce((out, x) => (x === ".." && out.length > 1 ? out.slice(0, -1) : x === "." ? out : [...out, x]), []).join("/");
  const owned = (p) => !!p && clean(p).startsWith(clean(dirname(sensFile)).replace(/\/$/, "") + "/");
  if (sensFile && path && !owned(path)) {
    const copy = button("Change it in this sensitivity", async () => {
      copy.disabled = true;
      const g = await api.tableGrid(path, f.key, cls).catch(() => null);
      const r = g && !g.error ? await api.tableWrite(path, f.key, g.header, g.rows, sensFile).catch(() => null) : null;
      copy.disabled = false;
      if (!r || !r.rel) return;
      setFile(r.rel, true);
      ctx.form.redraw();
    }, "", { "data-sens-copy": "" });
    page.dataset.readOnly = "";
    page.dataset.sensBase = "";
    // Its shape and values are shown, not edited.
    shapeGroup.inert = true;
    valuesBox.inert = true;
    fileRow.after(h("div", { class: "row", "data-sens-base-table": "" }, h("div", { class: "lbl" }, h("span", { text: "The base's table" }),
      h("small", { text: "Read only: a sensitivity never changes a file the base reads." })), copy));
  }
  // The same on a key the base writes in its own file (a list by year) or
  // leaves without a table (ctx.sensTable): while the sensitivity sets
  // none of it, the base's, read only, until "Change it in this
  // sensitivity" opens it here (nothing written until a cell is typed).
  const sensTable = ctx.sensTable && !path && !isNew ? ctx.sensTable(f) : null;
  // A named item's table on a sensitivity: edited here as on the product.
  if (sensTable && sensTable.item) page.dataset.sensItem = "";
  if (sensTable && sensTable.base) {
    const change = button("Change it in this sensitivity", () => sensTable.change(), "", { "data-sens-copy": "" });
    page.dataset.readOnly = "";
    page.dataset.sensBase = "";
    shapeGroup.inert = true;
    valuesBox.inert = true;
    const words = sensTable.every ? `Read only: ${sensTable.own}, until it is changed in this sensitivity.`
      : list ? "Read only: the base's own, until it is changed in this sensitivity." : "The base has none. Read only until it is changed in this sensitivity.";
    fileRow.after(h("div", { class: "row", "data-sens-base-table": "" }, h("div", { class: "lbl" }, h("span", { text: sensTable.every ? "The base's tables" : "The base's table" }),
      h("small", { text: words })), change));
  }

  (async () => {
    const [input, g] = await Promise.all([api.tableInput(f.key, cls).catch(() => null),
      path ? api.tableGrid(path, f.key, cls, fileParam && ref ? { reference: ref, reference_dir: dir } : undefined).catch((e) => ({ error: String(e.message || e) })) : Promise.resolve(null)]);
    if (!page.isConnected) return;
    const inp = input || { format: "generic", writable: true, indexes: [], interpolate: [], default: "", value: "rate" };
    // A list by policy year inside a list's item that sets its first year
    // (an expense's or commission's rate by policy year, from its From):
    // its rows start at that year.
    const from = itemFromYear(f.key, ctx.values || {});
    if (from && inp.list_index === "policy_year" && inp.list_form === "years") inp.list_start = from;
    ownIndexWords = inp.index_words || {};
    checkedShape = !!inp.checked;
    if (g && !g.error) {
      const uses = g.used_by || [];
      if (ctx.sourceOnly) used.textContent = ctx.sourceWords || "";
      else if (uses.length) fill(used, "Used by ", ...usedLinks(uses).flatMap((a, i) => (i ? [", ", a] : [a])));
      else used.textContent = "Used by: nothing in this model yet";
      // A table shipped with the program is named in words (VP2c), never
      // by the program's own file.
      if (g.label) { const n = fileRow.querySelector("[data-table-name]"); n.textContent = g.label; n.classList.remove("mono"); n.dataset.tableShipped = ""; used.textContent = g.used_words || used.textContent; }
    } else if (!path) used.textContent = list ? "Written in this assumptions file" : "Saved with the page";
    if (g && g.error) {
      quiet.hidden = false;
      quiet.dataset.tableErr = "";
      quiet.textContent = g.error;
      modelPage(null, { ...inp, writable: false });
      return;
    }
    if (g) fileRow.after(...tableMetadata(g));
    modelPage(g, inp);
  })();

  // newName is a new table's file: tables/<file>_<input>.csv beside the
  // assumptions file, a number added when taken.
  const newName = async () => {
    // A page that names its own tables (a valuation's curves, VP2d):
    // where it says.
    if (ctx.newTable) return ctx.newTable(f);
    const doc = ctx.docPath || "";
    const stem = basename(doc).replace(/\.ya?ml$/i, "").replace(/[^A-Za-z0-9_-]+/g, "_") || "table";
    const input = f.key.replace(/_by_(policy|projection|calendar|loan)_year$|_by_(attained_)?age$|_table$/, "").split(".")
      .filter((x) => !/^(contract|account_value|universal_life|indexed_universal_life|fixed_indexed_annuity|interest_sensitive_whole_life)$/.test(x)).join("_");
    const folder = (dir || dirname(doc)).replace(/[\\/]$/, "") + "/tables";
    const r = await api.browse(folder, "file", true, true).catch(() => null);
    const norm = (x) => String(x || "").replace(/\\/g, "/").replace(/\/$/, "");
    const taken = new Set(r && norm(r.dir) === norm(folder) ? (r.entries || []).map((e) => e.name.toLowerCase()) : []);
    let name = `${stem}_${input}.csv`;
    for (let n = 2; taken.has(name.toLowerCase()); n++) name = `${stem}_${input}_${n}.csv`;
    return { abs: folder + "/" + name, rel: "tables/" + name };
  };

  // writeOwn writes a table the page opened from a file; on a
  // sensitivity's page (ctx.sensitivity, its file) as the sensitivity's
  // own copy (SN1a §5, P9: the base's file is never written), the field
  // then pointing at the copy: the answer's path is where it was written,
  // its rel the copy's name as the YAML writes it.
  const writeOwn = (abs, header, rows, metadata) => api.tableWrite(abs, f.key, header, rows, ctx.sensitivity || "", metadata).catch(() => null);
  // refused: the page's own check of a table about to be written
  // (ctx.checkTable, a valuation's curve: the server's), true when it
  // refuses, so nothing is written.
  // A table of a checked shape (UP1c: inp.checked) is read by the server
  // through its shape's reader first; refused (a percent typed for a
  // decimal), nothing is written, the edits stay and one quiet line at the
  // page's head says why, in the server's words.
  let checkedShape = false, refusedLine = null;
  const refused = async (abs, header, rows) => {
    if (ctx.checkTable) return (await ctx.checkTable(abs, header, rows)) === false;
    if (!checkedShape) return false;
    const r = await api.tableCheck(abs, f.key, header, rows).catch(() => null);
    if (refusedLine) refusedLine.remove();
    refusedLine = null;
    if (!r) return true; // the server's reason is in the banner
    if (!r.problem) return false;
    refusedLine = note("warn", "Not saved: " + r.problem);
    refusedLine.dataset.tableRefused = "";
    fileRow.after(refusedLine);
    return true;
  };

  function modelPage(g, inp) {
    let valueCol = inp.value || "rate";
    const fields = pickOfValue(value);
    const declared = g?.metadata || {};
    const sameReference = !!g?.same_reference;
    const rules = isNew || (fileParam && !sameReference) ? {} : fields;
    const changedRules = new Set();
    const pastWords = () => {
      if (inp.ending && storeAs().kind === "inline") return "0 after the last row";
      const pastRow = rules.past_last_row || declared.past_last_row;
      const pastColumn = changedRules.has("past_last_column") ? M.pastColumn : rules.past_last_column || declared.past_last_column;
      return outsideWords(inp, [pastRow ? "" : M.rowIdx, pastColumn ? "" : M.colIdx]);
    };
    const M = { rowIdx: "", colIdx: "", keys: [], between: rules.between || declared.between || inp.between || "step",
      pastColumn: rules.past_last_column || declared.past_last_column || "hold", slices: [] };
    // The table's tags (CL4a): Kind (the server's list, Other while
    // blank) and For (text), saved as its two header lines by the table's
    // own write. Nothing asks for them: a table saved with none has none.
    // A list written inline in its key has no header lines, so no tags.
    // A tag the header leaves blank and the table's folder under tables/
    // gives (D15, the server's folder_tags) is shown with "from its
    // folder" beside it, in the quiet text; choosing a kind or typing a
    // For writes it into the header, and it then wins.
    const tags = { kind: declared.kind || "", for: declared.for || "" };
    const ft = g?.folder_tags || {};
    const changedTags = new Set();
    // A new table of an input that says what its tables are for (a
    // valuation's curve: its basis) opens with that For, written on save.
    if (isNew && inp.new_for && !tags.for) { tags.for = inp.new_for; changedTags.add("for"); }
    if (!list) {
      const kinds = (inp.tag_kinds || []).map((k) => [k.kind, k.label]);
      const fromFolder = (which) => h("span", { class: "muted small kfromfolder", "data-tag-from-folder": which, text: ft.from_folder || "" });
      const kindFrom = !tags.kind && ft.kind ? fromFolder("kind") : null;
      const forFrom = !tags.for && ft.for ? fromFolder("for") : null;
      const kindPick = select("Kind", kinds, tags.kind || (kindFrom ? ft.kind : "") || "other", (v) => { tags.kind = v; changedTags.add("kind"); if (kindFrom) kindFrom.remove(); touch(); }, "data-table-kind");
      const forBox = h("input", { type: "text", class: "dd", "aria-label": "For", value: tags.for || (forFrom ? ft.for : ""), placeholder: "life, annuity, VM-20…", "data-table-for": "",
        oninput: (e) => { tags.for = e.target.value; changedTags.add("for"); if (forFrom) forFrom.remove(); touch(); } });
      const tagRow = (label, control, from) => h("div", { class: "row", "data-table-tag": label }, h("div", { class: "lbl" }, h("span", { text: label })), control, from);
      tagsAt.after(tagRow("Kind", kindPick, kindFrom), tagRow("For", forBox, forFrom));
    }
    const once = () => !M.rowIdx && !M.colIdx;
    const axes = [...(inp.indexes || [])];
    const axisOption = (x) => [x, axes.includes(x) ? INDEX_WORDS[x] : x === "table_columns" && inp.columns ? inp.columns : indexWords(x)];
    const tenorLabel = inp.index_pattern ? new RegExp(inp.index_pattern) : null;
    const tenorText = (x) => String(x ?? "").replace(/\s+/g, "").toLowerCase();
    const tenorKey = (x) => tenorLabel?.test(x) ? Number.parseInt(x, 10) * (tenorText(x).endsWith("y") ? 12 : 1) : null;
    const idxKey = (r, axis) => axis === "rating" ? String(r).trim() || null
      : axis === "tenor" ? tenorKey(String(r ?? "")) : isNumber(r) ? Number(r) : null;
    const firstIndex = (x) => x === inp.list_index && inp.list_form === "years" ? String(inp.list_start)
      : x === "tenor" ? inp.index_first : x === "rating" ? "" : firstIndex0(x);
    const fixedInterpolation = inp.between === "interpolate";
    const canInterpolate = () => (inp.interpolate || []).some((axis) => axis === M.rowIdx || axis === M.colIdx);
    const betweenChoices = () => canInterpolate() ? [["step", "Step"], ["interpolate", "Interpolate"]]
      : fixedInterpolation ? [["interpolate", "Interpolate"]] : [["step", "Step"]];
    const continueChoice = () => M.rowIdx === "issue_age" && M.colIdx === "policy_year";
    const ultimate = () => continueChoice() && M.pastColumn === CONTINUE;
    const legacyTenors = new Map();
    let wide = false, wideRow = -1, wideValues = [];
    const long = !g || longReadable(g, inp);
    const readOnly = !inp.writable || !!g?.too_large || (!!g && !long && !inp.add_rows);
    if (readOnly) page.dataset.readOnly = "";
    // A table shown read only, and the base's table on a sensitivity (P9:
    // a sensitivity never writes a file the base reads): its tags are
    // shown, not edited.
    if (readOnly || "sensBase" in page.dataset) head.querySelectorAll("[data-table-tag] select, [data-table-tag] input").forEach((el) => { el.disabled = true; });
    page.dataset.tableFormat = inp.add_rows ? "generic" : inp.format;
    if (list && inp.list_index) fileRow.querySelector("[data-table-name]").textContent = "In this file, by " + lower(indexWords(inp.list_index));
    let header0 = null;
    if (list) {
      M.rowIdx = inp.list_index || "";
      const rs = [], vs = [];
      const txt = (x) => (x === null || x === undefined ? "" : String(x));
      if (list.form === "map") {
        // Calendar years, each held until the next: one row each.
        for (const k of Object.keys(list.map).sort((a, b) => Number(a) - Number(b))) { rs.push(k); vs.push([txt(list.map[k])]); }
      } else if (list.form === "steps") {
        for (const e of list.list) { rs.push(txt(e.age)); vs.push([txt(e.value)]); }
      } else if (list.by) {
        // A list by year per value of a field (a pivot by plan, D9): a
        // slice each, Any other last; its shape fixed while it stays in
        // this file.
        const d = list.by.dim;
        M.keys = [d];
        M.fixed = true;
        for (const r of list.by.rules) {
          const one = { k: { [d]: keyText(r, d) }, rows: [], cols: [""], v: [], rule: r };
          yearRows(r.value, inp.list_start ?? 1, one.rows, one.v);
          M.slices.push(one);
        }
      } else {
        // A list by year or age: each change of value is a row; the last is
        // kept as a row of its own, so the list comes back exactly.
        yearRows(list.list, list.form === "art" ? list.start : inp.list_start ?? 1, rs, vs);
        if (!rs.length) { rs.push(String(inp.list_start ?? 1)); vs.push([""]); }
      }
      if (!list.by) M.slices.push({ k: {}, rows: rs, cols: [""], v: vs });
    } else if (g) {
      header0 = g.header.slice();
      const hd = g.header.map((x) => String(x).trim().toLowerCase());
      let ix = hd.map((x, i) => [x, i]).filter(([x]) => isIndexOf(inp)(x)).map(([, i]) => i);
      let vi = hd.indexOf(valueCol);
      if (vi < 0) vi = hd.indexOf("rate") >= 0 ? hd.indexOf("rate") : hd.indexOf("value");
      if (vi >= 0) valueCol = hd[vi];
      const spread = inp.shape === "spread" && hd.includes("rating");
      const legacySpread = spread && !hd.includes("tenor") && hd.includes("years_to_maturity");
      if (spread) {
        ix = [hd.indexOf("rating"), hd.indexOf(legacySpread ? "years_to_maturity" : "tenor")].filter((i) => i >= 0);
      } else if (M.pastColumn === CONTINUE && hd.includes("issue_age") && hd.includes("policy_year")) {
        ix = [hd.indexOf("issue_age"), hd.indexOf("policy_year")];
      }
      wide = !long;
      if (wide) {
        wideRow = ix[0] ?? g.age;
        wideValues = hd.map((_, i) => i).filter((i) => i !== wideRow && !g.keys.some((k) => k.col === i));
      }
      const kc = wide ? g.keys.map((k) => k.col) : hd.map((_, i) => i).filter((i) => i !== vi && !ix.includes(i));
      M.rowIdx = spread ? "rating" : hd[ix[0] ?? wideRow] || "";
      M.colIdx = spread ? "tenor" : hd[ix[1]] || (wide && wideValues.length > 1 ? "table_columns" : "");
      if (wide && !M.rowIdx && g.rows.length > 1) M.rowIdx = "table_rows";
      M.keys = kc.map((i) => g.header[i].trim());
      for (const [row, r] of g.rows.entries()) {
        const k = Object.fromEntries(kc.map((i) => [g.header[i].trim(), r[i] ?? ""]));
        let slice = M.slices.find((x) => sameKeys(x.k, k));
        if (!slice) M.slices.push((slice = { k, rows: [], cols: [], v: [] }));
        const rv = M.rowIdx === "table_rows" ? String(row + 1) : String(r[ix[0] ?? wideRow] ?? "");
        if (wide) {
          slice.cols = wideValues.map((i) => g.header[i]);
          slice.rows.push(rv);
          slice.v.push(wideValues.map((i) => String(r[i] ?? "")));
          continue;
        }
        let cv = String(r[ix[1]] ?? "");
        if (legacySpread) {
          const months = Number(cv) * 12;
          const label = months > 0 && Number.isInteger(months) ? (months % 12 ? months + "m" : months / 12 + "y") : cv;
          legacyTenors.set(label, cv);
          cv = label;
        }
        let ci = slice.cols.indexOf(cv);
        if (ci < 0) { slice.cols.push(cv); slice.v.forEach((x) => x.push("")); ci = slice.cols.length - 1; }
        let ri = slice.rows.indexOf(rv);
        if (ri < 0) { slice.rows.push(rv); slice.v.push(slice.cols.map(() => "")); ri = slice.rows.length - 1; }
        slice.v[ri][ci] = String(r[vi] ?? "");
      }
    } else if (isNew && inp.shape === "curve") {
      // A new curve opens with its rows by tenor, the one index it takes.
      M.rowIdx = inp.default || "tenor";
    }
    for (const slice of M.slices) {
      if (M.rowIdx && M.rowIdx !== "rating") {
        const position = (v) => M.rowIdx === "tenor" ? g?.tenors?.[v.trim()] ?? 0 : Number(v);
        const order = slice.rows.map((_, i) => i).sort((a, b) => position(slice.rows[a]) - position(slice.rows[b]));
        slice.rows = order.map((i) => slice.rows[i]);
        slice.v = order.map((i) => slice.v[i]);
      }
      if (M.colIdx && !wide) {
        const position = (v) => M.colIdx === "tenor" ? g?.tenors?.[(legacyTenors.get(v) ?? v).trim()] ?? 0 : Number(v);
        const order = slice.cols.map((_, i) => i).sort((a, b) => position(slice.cols[a]) - position(slice.cols[b]));
        slice.cols = order.map((i) => slice.cols[i]);
        slice.v = slice.v.map((row) => order.map((i) => row[i]));
      }
    }
    if (!M.slices.length) {
      M.slices.push({ k: {}, rows: [M.rowIdx ? firstIndex(M.rowIdx) : ""], cols: [M.colIdx ? firstIndex(M.colIdx) : ""], v: [[""]] });
    }
    let dirty = false, at = 0, all = false, above = new Set(), overCount = 0, checkedWords = g?.words || "";
    let coiNote = "";
    pending = { el: page, dirty: () => dirty, prepare: () => saveTable({ copy: true }) };
    let revision = 0, allocated = null;
    const touch = () => { revision++; dirty = true; ctx.dirty(); words(); scheduleCheck(); };
    const S = () => M.slices[Math.min(at, M.slices.length - 1)];

    // ---- Shape ----
    const dimsOf = () => (ctx.summary && ctx.summary.dims) || {};
    // A varies-by column is named as the reader names it: the plan's
    // plan_code (a rule's plan), the other fields by their own names.
    const header = (d) => (d === "plan" && !inp.holdings ? "plan_code" : d);
    const dimOf = (c) => (c === "plan_code" && !inp.holdings ? "plan" : c);
    const candidates = () => [...new Set([...(inp.holdings ? ["rating"] : []), ...Object.keys(dimsOf())])].filter((d) => d !== "issue_age").map(header).filter((c) => !M.keys.includes(c));
    const valuesOf = (c) => {
      const dv = dimsOf()[dimOf(c)];
      const vs = dv ? (dv.counts ? Object.keys(dv.counts) : dv.values || []) : [];
      return vs.filter((x) => x !== "");
    };
    const addKey = async (d) => {
      let vs = valuesOf(d);
      if (!vs.length) {
        const box = h("input", { type: "text", "aria-label": "Values", placeholder: "UL10, UL20", "data-varies-values": "" });
        const ok = await modal({ title: "Varies by " + d.replace(/_/g, " "), body: h("div", {}, h("p", { text: "The values it takes, separated by commas:" }), box),
          actions: [{ label: "Cancel" }, { label: "Add", primary: true, value: true }] });
        if (!ok) return;
        vs = box.value.split(",").map((x) => x.trim()).filter(Boolean);
        if (!vs.length) return;
      }
      const next = [];
      for (const s of M.slices) for (const x of vs) next.push({ k: { ...s.k, [d]: x }, rows: s.rows.slice(), cols: s.cols.slice(), v: s.v.map((r) => r.slice()) });
      M.keys.push(d);
      M.slices = next;
      at = 0;
      touch();
      drawAll();
    };
    const dropKey = (d) => {
      const keep = S().k[d];
      M.keys = M.keys.filter((x) => x !== d);
      M.slices = M.slices.filter((s) => s.k[d] === keep).map((s) => { const k = { ...s.k }; delete k[d]; return { ...s, k }; });
      at = 0;
      touch();
      drawAll();
    };
    const useAxes = () => {
      if (!canInterpolate() && !fixedInterpolation && M.between === "interpolate") { M.between = "step"; changedRules.add("between"); }
      if (!continueChoice() && M.pastColumn !== "hold") { M.pastColumn = "hold"; changedRules.add("past_last_column"); }
      touch();
      drawAll();
    };
    const setRowIdx = (x) => {
      if (x === M.rowIdx) return;
      const old = M.rowIdx;
      M.rowIdx = x;
      if (old === "" && x) M.slices.forEach((s) => { s.rows[0] = firstIndex(x); });
      if (!g && inp.add_rows && x === "projection_year") {
        wide = true;
        header0 = inp.new_header.slice();
        wideRow = header0.indexOf(inp.rows);
        wideValues = header0.map((_, i) => i).filter((i) => i !== wideRow);
        M.colIdx = "table_columns";
        M.slices.forEach((s) => {
          s.cols = wideValues.map((i) => header0[i]);
          s.v = s.rows.map(() => s.cols.map(() => ""));
        });
      }
      if (!x) M.slices.forEach((s) => { s.rows = [""]; s.v = [s.v[0]]; });
      if (x && M.colIdx === x) setColIdx("");
      else useAxes();
    };
    const setColIdx = (x) => {
      if (x === M.colIdx) return;
      if (!x) M.slices.forEach((s) => { s.cols = [""]; s.v = s.v.map((r) => [r[0] ?? ""]); });
      else if (!M.colIdx) M.slices.forEach((s) => { s.cols = [firstIndex(x)]; });
      M.colIdx = x;
      if (x && M.rowIdx === x) setRowIdx("");
      else useAxes();
    };
    const drawShape = () => {
      const opts = (current) => [["", "None"], ...axes.map(axisOption), ...(current && !axes.includes(current) ? [axisOption(current)] : [])];
      const lock = readOnly || M.fixed || wide;
      const axis = (label, value, set, attr) => {
        const picker = select(label, opts(value), value, set, attr);
        picker.disabled = lock;
        return picker;
      };
      fill(shapeBox,
        row("Rows", axis("Rows", M.rowIdx, setRowIdx, "data-shape-rows"), g ? inp.rows_note || null : null),
        // A table of its declared indexes only (inp.indexes_only): no
        // Columns or Varies by while it has none to show.
        inp.indexes_only && !M.colIdx ? null : row("Columns", axis("Columns", M.colIdx, setColIdx, "data-shape-cols")),
        inp.indexes_only && !M.keys.length ? null : row("Varies by", h("span", { class: "chips", "data-shape-keys": "" },
          M.keys.map((d) => h("span", { class: "chip kchip", "data-varies-key": d }, d.replace(/_/g, " "), " ",
            h("button", { type: "button", class: "link", "aria-label": "Stop varying by " + d.replace(/_/g, " "), "data-varies-drop": d, disabled: lock, text: "×", onclick: () => dropKey(d) }))),
          h("button", { type: "button", class: "link", "data-varies-add": "", disabled: lock, text: "+ Add", onclick: (e) => {
            const cs = candidates();
            menuAt(e.currentTarget, [{ heading: inp.holdings ? "Holdings fields" : "In-force fields" },
              ...cs.map((d) => ({ label: d.replace(/_/g, " "), value: d, small: valuesOf(d).slice(0, 3).join(", ") })),
              { label: "Another field…", value: "\u0000other" }], async (d) => {
              if (d === "\u0000other") {
                const box = h("input", { type: "text", "aria-label": "Field", placeholder: "a field of the file", "data-varies-field": "" });
                const ok = await modal({ title: "Varies by", body: h("div", {}, h("p", { text: "The field, as the in-force file's format names it:" }), box), actions: [{ label: "Cancel" }, { label: "Next", primary: true, value: true }] });
                if (!ok || !box.value.trim()) return;
                d = box.value.trim().toLowerCase().replace(/[^a-z0-9_]+/g, "_");
              }
              if (d && !M.keys.includes(d)) addKey(d);
            }, { name: "varies-add" });
          } }))),
        row("Between rows", select("Between rows", betweenChoices(),
          M.between === "nearest" ? "step" : M.between, (v) => {
            if (v !== "step" && !(v === "interpolate" && (canInterpolate() || fixedInterpolation))) return;
            M.between = v; changedRules.add("between"); touch();
          }, "data-shape-between")),
        row("Past the last row", h("span", { class: "val", "data-shape-past": "", text: pastWords() })),
        continueChoice() ? row("Past the last column", select("Past the last column",
          [["hold", "Holds the last column"], [CONTINUE, "Continue by attained age"]], M.pastColumn,
          (v) => { M.pastColumn = v; changedRules.add("past_last_column"); touch(); drawGrid(); }, "data-shape-past-column")) : null);
      if (lock) shapeBox.querySelectorAll("select").forEach((el) => { el.disabled = true; });
    };

    // ---- Values ----
    const drawSwitch = () => {
      if (!M.keys.length) return null;
      return h("div", { class: "kswitch", "data-values-switch": "" }, M.keys.map((d) => {
        const vals = [...new Set(M.slices.map((s) => s.k[d]))];
        return segmented(d.replace(/_/g, " "), vals.map((x) => [x, valueWord(d, x)]), S().k[d], (x) => {
          const want = { ...S().k, [d]: x };
          const i = M.slices.findIndex((s) => sameKeys(s.k, want));
          at = i >= 0 ? i : M.slices.findIndex((s) => s.k[d] === x);
          drawGrid();
        }, { idPrefix: "tb-sw-" + d });
      }));
    };
    const bad = (td, text, needed) => { const x = num(text); td.classList.toggle("bad", (needed && text.trim() === "") || (text.trim() !== "" && (x === null || Number.isNaN(x)))); };
    const colKey = (text) => legacyTenors.has(text) ? Number(legacyTenors.get(text)) * 12 : idxKey(text, M.colIdx);
    const badIndex = (td, text, axis) => td.classList.toggle("bad", idxKey(text, axis) === null);
    const colHeading = (c) => inp.column_words?.[String(c).toLowerCase()] || c;
    const drawGrid = () => {
      const s = S();
      const two = !!M.colIdx;
      const lim = all || q.has("cell") ? s.rows.length : Math.min(s.rows.length, FIRST_ROWS);
      const head = h("tr", {}, h("th", { class: "rn" }), !M.rowIdx ? null : h("th", { class: "k", text: indexWords(M.rowIdx) + (two ? " \\ " + lower(indexWords(M.colIdx)) : "") }),
        s.cols.map((c, j) => wide ? h("th", { text: colHeading(c) }) : two ? h("th", { class: "kc" }, ultimate() && j === s.cols.length - 1 ? h("span", { text: "Ultimate" }) : null, h("input", { type: "text", class: "cell", inputMode: "decimal", value: c, readOnly, "aria-label": indexWords(M.colIdx) + ", column " + (j + 1), "data-col-index": String(j),
          oninput: (e) => { s.cols[j] = e.target.value.trim(); e.target.parentNode.classList.toggle("bad", colKey(s.cols[j]) === null); touch(); } }),
        !readOnly && s.cols.length > 1 ? h("button", { type: "button", class: "link small", "aria-label": "Remove column " + (j + 1), "data-col-drop": String(j), text: "×", onclick: () => { s.cols.splice(j, 1); s.v.forEach((r) => r.splice(j, 1)); touch(); drawGrid(); } }) : null)
          : h("th", { text: inp.value_label || (once() ? "Value" : valueCol === "rate" ? "Rate" : "Value") })),
        two && !wide && !readOnly ? h("th", {}, button("+ Column", () => { const last = Number(s.cols[s.cols.length - 1]); s.cols.push(Number.isFinite(last) && s.cols[s.cols.length - 1] !== "" ? String(last + 1) : ""); s.v.forEach((r) => r.push("")); touch(); drawGrid(); }, "link small", { "data-col-add": "" })) : null);
      const rowsEl = s.rows.slice(0, lim).map((r, i) => h("tr", { "data-table-row": String(i) }, h("td", { class: "rn", text: String(i + 1) }),
        !M.rowIdx ? null : h("td", { class: "k" }, h("input", { type: "text", class: "cell", inputMode: "decimal", value: r, readOnly, "aria-label": indexWords(M.rowIdx) + ", row " + (i + 1), "data-index-cell": "", "data-row": String(i),
          oninput: (e) => { s.rows[i] = e.target.value.trim(); badIndex(e.target.parentNode, e.target.value, M.rowIdx); touch(); } })),
        s.cols.map((c, j) => h("td", { "data-over": above.has(coiCell(r, c)) ? "" : null }, h("input", { type: "text", class: "cell", inputMode: "decimal", value: s.v[i][j] ?? "", readOnly, spellcheck: false,
          "aria-label": (!M.rowIdx ? "Value" : indexWords(M.rowIdx) + " " + r) + (two ? ", " + lower(indexWords(M.colIdx)) + " " + s.cols[j] : ""), "data-row": String(i), "data-col": String(j + (wide ? 1 : 0)),
          oninput: (e) => { s.v[i][j] = e.target.value.trim(); bad(e.target.parentNode, e.target.value, false); touch(); } }))),
        !readOnly && !!M.rowIdx && s.rows.length > 1 ? h("td", { class: "rx" }, h("button", { type: "button", class: "link small", "aria-label": "Remove row " + (i + 1), "data-row-drop": String(i), text: "×",
          onclick: () => { s.rows.splice(i, 1); s.v.splice(i, 1); touch(); drawGrid(); } })) : null));
      const more = s.rows.length > lim ? h("tr", { class: "more" }, h("td", { class: "rn" }), h("td", { colSpan: s.cols.length + 1 }, button(`… ${s.rows.length - lim} more rows`, () => { all = true; drawGrid(); }, "link", { "data-more-rows": "" }))) : null;
      const table = h("table", { class: "sheet tsheet", role: "grid", "aria-label": f.name }, head, rowsEl, more);
      gridHead.firstChild.textContent = ["Values", ...M.keys.map((d) => valueWord(d, s.k[d]))].join(" · ");
      fill(gridBox, drawSwitch(), readOnly ? h("p", { class: "muted small", "data-too-large": g?.too_large ? "" : null, "data-read-only": "",
        text: g?.too_large ? "This table is too large to edit here. Its first rows are shown." : inp.read_only || "This table is shown read only." }) : null, h("div", { class: "sheetwrap" }, table),
        readOnly || !M.rowIdx ? null : h("div", { class: "tb" }, button("+ Row", () => {
          const lastText = s.rows[s.rows.length - 1];
          const last = Number(lastText);
          s.rows.push(lastText !== "" && Number.isFinite(last) ? String(last + 1) : "");
          s.v.push(s.cols.map(() => ""));
          all = true;
          touch();
          drawGrid();
          const cells = gridBox.querySelectorAll("[data-index-cell]");
          cells[cells.length - 1]?.focus();
        }, "link small", { "data-row-add": "" })));
    };

    // ---- Read-back ----
    const spans = (rs) => {
      const xs = rs.map(Number).filter((x, i) => rs[i] !== "" && Number.isFinite(x)).sort((a, b) => a - b);
      return xs.map((x, i) => (i === xs.length - 1 ? `${x} on` : xs[i + 1] - 1 > x ? `${x} covers ${x}–${xs[i + 1] - 1}` : `${x}`));
    };
    const range = (xs, axis) => axis === "tenor" || axis === "rating" ? rangeOfLabels(xs) : range0(xs);
    // rangeOfLabels is a labeled index's first and last row as typed.
    const rangeOfLabels = (xs) => { const t = xs.filter((x) => x !== ""); return !t.length ? "" : t.length === 1 ? t[0] : `${t[0]}–${t[t.length - 1]}`; };
    const range0 = (xs) => { const n =xs.filter((x) => x !== "").map(Number).filter(Number.isFinite); return !n.length ? "" : Math.min(...n) === Math.max(...n) ? String(n[0]) : `${Math.min(...n)}–${Math.max(...n)}`; };
    // clean is the table Save writes (nothing is refused, UI02): the grid
    // without the rows and columns whose index is blank, not a number or
    // repeated (the first kept), nor the rows with a value that is blank or
    // not a number, so the file written always loads. left counts what it
    // leaves out; bad marks the index cells left out, by slice.
    const isNumber = (x) => String(x ?? "").trim() !== "" && !Number.isNaN(Number(x)) && Number.isFinite(Number(x));
    const clean = () => {
      let left = 0;
      const bad = new Map();
      const slices = [];
      for (const s of M.slices) {
        const seen = new Set();
        const okCol = s.cols.map((c) => {
          if (!M.colIdx || wide) return true;
          const key = colKey(c);
          const ok = key !== null && !seen.has(key);
          if (ok) seen.add(key); else left++;
          return ok;
        });
        seen.clear();
        const badRows = new Set();
        const rows = [], v = [];
        s.rows.forEach((r, i) => {
          const key = wide && wideRow < 0 ? r : idxKey(r, M.rowIdx);
          const idxOk = !M.rowIdx || (key !== null && !seen.has(key));
          const valsOk = inp.shape === "spread" ? s.cols.some((_, j) => okCol[j] && isNumber(s.v[i][j]))
            : s.cols.every((_, j) => !okCol[j] || isNumber(s.v[i][j]));
          if (idxOk && M.rowIdx) seen.add(key);
          if (!idxOk) badRows.add(i);
          if (!idxOk || !valsOk) { left++; return; }
          rows.push(r);
          v.push(s.v[i].filter((_, j) => okCol[j]));
        });
        bad.set(s, badRows);
        if (rows.length) slices.push({ k: s.k, rows, cols: s.cols.filter((_, j) => okCol[j]), v });
      }
      return { m: { ...M, slices }, left, bad };
    };
    // storeAs is where Save writes the table: inline in the list key while
    // the shape stays that (its index, no columns, no varies-by, step);
    // else the CSV (the file opened, or a new one under tables/).
    const listShaped = () => inp.format === "list" && M.rowIdx === inp.list_index && !M.colIdx && !M.keys.length && M.between !== "interpolate";
    const storeAs = () => {
      if (M.fixed) return { kind: "inline", words: `Saved in this assumptions file, as its list by ${lower(indexWords(M.rowIdx))} per ${M.keys[0].replace(/_/g, " ")}.` };
      if (!path && !allocated && listShaped()) return { kind: "inline", words: `Saved in this assumptions file, as its list by ${lower(indexWords(M.rowIdx))}.` };
      // (A table read from where it cannot be written, ctx.sourceOnly: Save
      // writes it as a new table.)
      if (path && !ctx.sourceOnly && g && g.label) return { kind: "file", words: g.used_words || "" }; // a shipped table: never its file
      if (path && !ctx.sourceOnly) return { kind: "file", words: `Saved to ${basename(path)}.` };
      return { kind: "new", words: ctx.newTableWords || "Saved as a new table file in the tables folder beside this assumptions file." };
    };
    const words = () => {
      const lines = M.slices.map((s) => {
        const who = M.keys.length ? M.keys.map((d) => (s.k[d] === ANY ? valueWord(d, ANY) : `${d.replace(/_/g, " ")} ${s.k[d] || "(blank)"}`)).join(", ") + ": " : "";
        if (once()) return `${who}one value, ${s.v[0] && s.v[0][0] !== "" ? s.v[0][0] : "blank"}.`;
        const rowsW = M.rowIdx ? `Rows: ${lower(indexWords(M.rowIdx))} ${range(s.rows, M.rowIdx)}`.trim() : "Rows: none";
        const colsRange = ultimate() ? range(s.cols.slice(0, -1), M.colIdx) : range(s.cols, M.colIdx);
        const colsW = M.colIdx ? ` · Columns: ${lower(indexWords(M.colIdx))}${colsRange ? " " + colsRange : ""}${ultimate() ? ", then ultimate by attained age" : ""}` : "";
        const rowSpans = M.rowIdx === "tenor" || M.rowIdx === "rating" ? [] : spans(s.rows);
        const between = M.between === "interpolate" ? "read linearly between the rows" : "each row applies until the next" + (rowSpans.length ? ` (${rowSpans.join(", ")})` : "");
        if (checkedWords) return checkedWords;
        if (g && inp.between_words && M.between === inp.between) return `${who}${rowsW}${colsW}. ${inp.between_words}.`;
        return `${who}${rowsW}${colsW}; ${between}; ${lower(pastWords())}.`;
      });
      const store = storeAs();
      page.dataset.tableStore = store.kind;
      const { left, bad } = clean();
      const out = bad.get(S()) || new Set();
      gridBox.querySelectorAll("[data-index-cell]").forEach((x) => x.parentNode.classList.toggle("bad", out.has(Number(x.dataset.row))));
      fill(readBack, ...lines.map((l) => h("div", { "data-readback-line": "", text: checkedWords ? l : l.replace(/^./, (c) => c.toUpperCase()) })),
        // The file's own source line (a shipped table's), as written.
        g && g.source ? h("div", { "data-table-source-line": "", text: g.source }) : null,
        overCount ? h("div", { text: `${overCount} ${overCount === 1 ? "cell across the table exceeds" : "cells across the table exceed"} the guaranteed maximum and ${overCount === 1 ? "is" : "are"} capped at it when run.` }) : null,
        coiNote ? h("div", { class: "muted small", "data-coi-check": "", text: coiNote }) : null,
        h("div", { class: "muted small", "data-table-store": store.kind, text: store.words }),
        // What Save leaves out, in one quiet line (never a red one).
        !readOnly && left && M.slices.some((x) => x.v.some((r) => r.some((c) => c !== ""))) ? h("div", { class: "muted small", "data-table-left-out": String(left),
          text: `${left === 1 ? "One row or column is" : left + " rows or columns are"} left out when saved: an index blank, not a number or repeated, or a value blank or not a number.` }) : null);
    };
    const drawAll = () => { drawShape(); drawGrid(); words(); };
    if (path && (ctx.line || ctx.coverage?.portfolio)) {
      const req = ctx.coverage?.portfolio ? { ...ctx.coverage, key: f.key, file: rel }
        : { line: ctx.line, key: f.key, file: rel, columns: fields.columns, between: rules.between,
          past_last_row: rules.past_last_row, past_last_column: rules.past_last_column };
      coverageOf(req).then((r) => {
        if (!r || !page.isConnected) return;
        const lines = [];
        if (r.checked && r.missing > 0) lines.push(`${r.missing.toLocaleString("en-US")} of ${r.records.toLocaleString("en-US")} policies find no row in this table. They run at the input's default, ${blankShort(f.blank || r.blank || "none")}.`);
        const first = firstValueWords(r, f.name, !!req.portfolio);
        if (first) lines.push(first);
        if (!lines.length) return;
        quiet.hidden = false;
        quiet.textContent = lines.join(" ");
      });
    }

    // ---- Save ----
    // csvTable is the table in long form: the varies-by fields, the row
    // and column indexes, the value; in the opened file's column order.
    const csvTable = (m) => {
      const legacy = legacyTenors.size && M.colIdx === "tenor";
      const col = legacy ? "years_to_maturity" : M.colIdx;
      const cols = [...M.keys, ...(M.rowIdx ? [M.rowIdx] : []), ...(col ? [col] : []), valueCol];
      const same = header0 && header0.length === cols.length && cols.every((c) => header0.some((x) => x.trim().toLowerCase() === c.toLowerCase()));
      const header = wide ? header0.slice() : same ? header0.slice() : cols;
      const at2 = (name) => header.findIndex((x) => x.trim().toLowerCase() === name.toLowerCase());
      const rows = [];
      for (const s of m.slices) s.rows.forEach((r, i) => {
        if (wide) {
          const out = header.map(() => "");
          for (const d of M.keys) out[at2(d)] = s.k[d] ?? "";
          if (wideRow >= 0) out[wideRow] = r;
          wideValues.forEach((c, j) => { out[c] = s.v[i][j]; });
          rows.push(out);
          return;
        }
        s.cols.forEach((c, j) => {
          if (inp.shape === "spread" && !isNumber(s.v[i][j])) return;
          const out = header.map(() => "");
          for (const d of M.keys) out[at2(d)] = s.k[d] ?? "";
          if (M.rowIdx) out[at2(M.rowIdx)] = M.rowIdx === "tenor" ? tenorText(r) : r;
          if (col) out[at2(col)] = legacy ? legacyTenors.get(c) ?? String(tenorKey(c) / 12) : col === "tenor" ? tenorText(c) : c;
          out[at2(valueCol)] = s.v[i][j] ?? "";
          rows.push(out);
        });
      });
      if (same && !wide) {
        const val = at2(valueCol);
        const recordKey = (row) => JSON.stringify(row.filter((_, i) => i !== val));
        const originalOrder = new Map(g.rows.map((row, i) => [recordKey(row), i]));
        rows.sort((a, b) => (originalOrder.get(recordKey(a)) ?? Infinity) - (originalOrder.get(recordKey(b)) ?? Infinity));
      }
      return { header, rows };
    };
    const reading = () => ({
      between: M.between === "nearest" ? "step" : M.between,
      past_last_row: rules.past_last_row || declared.past_last_row || "hold",
      past_last_column: M.pastColumn,
    });
    const metadata = (target) => {
      const result = { ...declared };
      const legacy = !Object.keys(declared).length;
      if (legacy) {
        result.name = basename(target).replace(/\.csv$/i, "").replace(/[_-]+/g, " ");
        result.source = (g?.source || "").replace(/^Source:\s*/i, "") || (g ? "Source not provided" : "User supplied");
        const unit = `${f.unit || ""} ${f.name || ""} ${f.help || ""}`;
        result.units = inp.units || (/per 1,?000/i.test(unit) ? "per 1,000" : /multiple/i.test(unit) ? "multiple" : /amount|currency/i.test(unit) ? "amount" : "rate");
      }
      for (const [k, v] of Object.entries(reading())) {
        if (rules[k]) continue;
        // A standard field can supply an outside rule. A blank metadata
        // rule preserves that field's existing behavior.
        const axis = k === "past_last_column" ? M.colIdx : M.rowIdx;
        if (k !== "between" && inp.outside?.[axis] && !changedRules.has(k) && !declared[k]) continue;
        if (changedRules.has(k) || legacy) result[k] = v;
      }
      // The tags as changed (CL4a): Other picked on a table with no kind
      // writes none (unless its folder gives one: then Other is written,
      // and wins).
      for (const k of changedTags) {
        const v = String(tags[k] || "").trim();
        if (k === "kind" && v === "other" && !declared.kind && !ft.kind) delete result.kind;
        else result[k] = v;
      }
      return result;
    };
    const coiCell = (r, c) => Number(r) + "," + Number(c || 1);
    let timer, asked = 0;
    const scheduleCheck = () => {
      window.clearTimeout(timer);
      timer = setTimeout(async () => {
        const n = ++asked;
        if (current && path) {
          const keys = ["coi.table", "coi.guaranteed_table", "coi.scalar", "coi.additive", "coi.rating", "coi.flat_extra", "coi.rate_basis", "coi.guaranteed_rate_basis"].map((k) => p + k);
          const vals = Object.fromEntries(keys.map((k) => [k, ctx.values[k] ?? null]));
          const t = csvTable(clean().m);
          const content = dirty ? "# actuarigo table: 1\n# past last column: " + M.pastColumn + "\n" + [t.header, ...t.rows].map((r) => r.map((c) => csvCell(String(c ?? ""))).join(",")).join("\n") + "\n" : "";
          const result = await api.coiCheck(ctx.docPath, ctx.product, vals, content).catch(() => null);
          if (n !== asked || !page.isConnected) return;
          coiNote = result?.status === "unchecked" ? result.text : "";
          overCount = result?.grid?.length || 0;
          above = new Set((result?.grid || []).map(([r, c]) => coiCell(Number(S().rows[0]) + r, c + 1)));
          gridBox.querySelectorAll("[data-col]").forEach((input) => input.parentNode.toggleAttribute("data-over",
            above.has(coiCell(S().rows[Number(input.dataset.row)], S().cols[Number(input.dataset.col)]))));
          words();
          if (q.has("cell") && !dirty) gridBox.querySelector(`tr[data-table-row="${Number(q.get("cell").split(",")[0])}"]`)?.scrollIntoView({ block: "center" });
        }
        if (inp.checked && dirty && wide) {
          const t = csvTable(clean().m);
          const r = await api.tableCheck(path || "", f.key, t.header, t.rows, path ? "" : "The new table").catch(() => null);
          if (n !== asked || !page.isConnected) return;
          checkedWords = r?.words || "";
          words();
        }
      }, 150);
    };
    drawAll();
    scheduleCheck();
    // expand is the list a list-shaped table writes: year y (from 1)
    // takes the row with the largest index at or below it, the first row
    // before it; to the last row's year.
    const expand = (m, s0) => {
      const s = s0 || m.slices[0];
      const n = (v) => { const x = num(String(v ?? "")); return x === null || Number.isNaN(x) ? null : x; };
      const xs = s.rows.map((r, i) => [Number(r), s.v[i][0]]).filter(([x]) => Number.isFinite(x)).sort((a, b) => a[0] - b[0]);
      const form = inp.list_form || "years";
      // The key's own form: a map and steps keep their rows (each held
      // until the next); a list or an ART scale is dense, each year or age
      // the row at or before it, from the list's start (or the first row's
      // age) to the last row's.
      if (form === "map") return Object.fromEntries(xs.map(([x, v]) => [String(x), n(v)]));
      if (form === "steps") return xs.map(([x, v]) => ({ age: x, value: n(v) }));
      if (!xs.length) return form === "art" ? { start_age: 0, rates: [] } : [];
      const from = form === "art" ? xs[0][0] : inp.list_start ?? 1;
      const out = [];
      for (let y = from; y <= xs[xs.length - 1][0]; y++) {
        let v = xs[0][1];
        for (const [x, w] of xs) if (x <= y) v = w;
        out.push(n(v));
      }
      return form === "art" ? { start_age: from, rates: out } : out;
    };
    async function saveTable({ copy = false } = {}) {
      if (copy && f.key.startsWith("treaty.")) {
        toast("Save the treaty before copying the product.");
        return false;
      }
      if (!dirty || readOnly || replaced) return true;
      const { m } = clean();
      const store = storeAs();
      // Nothing valid to write: the field stays as it was (the page's line
      // says what was left out).
      if (!m.slices.length) {
        if (copy) { toast("Enter a table value before making a copy."); return false; }
        dirty = false;
        return true;
      }
      if (store.kind === "inline" && M.fixed) {
        // Each rule as it was, its list the slice's (a slice left with no
        // row keeps its own).
        const rules = M.slices.map((s0) => { const c = m.slices.find((x) => x.k === s0.k); return { ...s0.rule, value: c ? expand(m, c) : s0.rule.value }; });
        place.set(rules);
        dirty = false;
        return true;
      }
      if (store.kind === "inline") {
        const l = expand(m);
        place.set(isVarying(f) ? flat(l) : l);
        dirty = false;
        if (isNew) toSavedTable();
        return true;
      }
      const fileRequiredAxis = inp.shape === "curve" ? "tenor"
        : inp.shape === "cost" ? "projection_year" : inp.shape !== "spread" && inp.one_index ? inp.default : "";
      const indexed = [M.rowIdx, M.colIdx];
      const spreadAxis = indexed.some((x) => x === "tenor" || x === "years_to_maturity");
      const spreadRating = indexed.includes("rating") || M.keys.includes("rating");
      // A list's own table file (the key reads it: {from_table}) is
      // written back as that file; any other table of a list key would be
      // a new file the key does not read.
      if ((inp.format === "list" && !inp.generic && store.kind !== "file") || (fileRequiredAxis && !indexed.includes(fileRequiredAxis)) ||
          (inp.shape === "spread" && (!spreadAxis || !spreadRating))) {
        quiet.hidden = false;
        quiet.textContent = inp.format === "list" ? `This input saves a list by ${lower(indexWords(inp.list_index))}.`
          : inp.shape === "spread" ? "A spread table needs ratings and tenors." : `This table needs an index by ${lower(indexWords(fileRequiredAxis))}.`;
        return false;
      }
      if (copy) {
        shell.banner("bad", "Save the edited table before making a copy of the document.", []);
        return false;
      }
      const writing = revision, generation = shell.editGeneration;
      const t = csvTable(m);
      const target = allocated || (store.kind === "file" ? { abs: path, rel } : await newName());
      if (await refused(target.abs, t.header, t.rows)) return false;
      const r = store.kind === "file" ? await writeOwn(target.abs, t.header, t.rows, metadata(target.abs)) : await api.tableWrite(target.abs, f.key, t.header, t.rows, "", metadata(target.abs)).catch(() => null);
      if (!r) return false;
      // Retain the allocated file (including a sensitivity copy) until
      // the latest grid has been written and can be attached to the form.
      const copied = store.kind === "file" && !!r.rel && r.path !== path;
      if (copied) { target.abs = r.path; target.rel = r.rel; }
      allocated = target;
      if (writing !== revision || generation !== shell.editGeneration || replaced || !page.isConnected) return false;
      dirty = false;
      // A rule on the reference outranks the CSV. When the Tables browser
      // opened that same referenced file, patch only its existing
      // overrides and preserve the file path, match, and other settings.
      if (fileParam && sameReference && store.kind === "file" && !copied) {
        const edits = [...changedRules].filter((k) => rules[k]);
        if (edits.length) {
          const next = reading();
          const pick = { ...fields, ...Object.fromEntries(edits.map((k) => [k, next[k]])) };
          if (Array.isArray(value)) {
            const v = value[0];
            place.set([{ ...v, [v.raw ? "raw" : "value"]: pick }]);
          } else place.set(pick);
        }
      } else if (!fileParam || store.kind === "new") {
        const m = reading();
        const rule = {};
        for (const k of ["between", "past_last_row", "past_last_column"]) {
          if (rules[k] || changedRules.has(k)) rule[k] = m[k];
        }
        // These fields name a path; their reader takes the rule from the file.
        const pathOnly = !!inp.shape || f.key.startsWith("treaty.");
        // (A named item's table written back to the file it reads, its
        // reading rule as it was: the item is left as it is.)
        if (place.fileRule) { if (store.kind !== "file" || copied || changedRules.size) place.set(fileRule(target.rel, rule, true)); }
        else if (pathOnly) {
          if (store.kind !== "file" || copied) place.set(isVarying(f) ? flat(target.rel) : target.rel);
        } else if (f.kind === "rate_table") {
          const pick = { ...(fields.columns ? { columns: fields.columns } : {}), ...rule };
          place.set(Object.keys(pick).length ? { file: target.rel, ...pick } : target.rel);
        } else if (f.kind === "v_path" || f.kind === "path" || f.kind === "corridor") {
          const ref = Object.keys(rule).length ? { file: target.rel, ...rule } : target.rel;
          place.set(isVarying(f) ? flat(ref) : ref);
        } else place.set(fileRule(target.rel, rule));
      }
      // A new table's page now shows the file it wrote.
      if (store.kind === "new") toSavedTable();
      return true;
    }
    ctx.beforeSave(saveTable);
  }
  return page;
}

// yearRows reads a list by year (or age) from start as rows: each change
// of value is a row; the last is kept as a row of its own, so the list
// comes back exactly.
function yearRows(list, start, rs, vs) {
  const txt = (x) => (x === null || x === undefined ? "" : String(x));
  list.forEach((x, i) => { if (i === 0 || x !== list[i - 1] || i === list.length - 1) { rs.push(String(start + i)); vs.push([txt(x)]); } });
}

// valueWord is a varies-by value as the page says it: Any other for ANY.
const valueWord = (d, x) => (x === ANY ? "Any other " + d.replace(/_/g, " ") : x ? x.charAt(0).toUpperCase() + x.slice(1) : "(blank)");

// listIndexWord is a list key's index by its name.
const listIndexWord = (key) => (/_by_projection_year$/.test(key) ? "projection_year" : "policy_year");

// sameKeys reports whether two varies-by values are the same.
const sameKeys = (a, b) => Object.keys(a).length === Object.keys(b).length && Object.keys(a).every((k) => a[k] === b[k]);

const isIndexOf = (inp) => (x) => (inp.indexes || []).includes(x) || x === inp.default || x === inp.default_columns
  || x in (inp.outside || {}) || x in (inp.index_words || {});

// longReadable reports whether a file reads as a long table of the input:
// at most two of its declared indexes and a value column (else it is
// shown as written, read only).
function longReadable(g, inp) {
  const hd = g.header.map((x) => String(x).trim().toLowerCase());
  const ix = hd.filter(isIndexOf(inp));
  if (ix.length > 2) return false;
  return hd.includes(inp.value || "rate") || hd.includes("rate") || hd.includes("value");
}

// row is one row of the page's groups.
function row(label, control, note) {
  return h("div", { class: "row", "data-shape-row": label }, h("div", { class: "lbl" }, h("span", { text: label }), note ? h("small", { text: note }) : null), control);
}

// select is an index picker.
function select(label, options, value, onPick, attr) {
  const sel = h("select", { class: "dd", "aria-label": label, [attr]: "", onchange: () => onPick(sel.value) },
    options.map(([v, l]) => h("option", { value: v, text: l, selected: v === value })));
  return sel;
}

registerEditor("table_page", tablePage);
