// ratetable.js: rates from a table file (SPEC_E2b; internal/gui/
// ratetable.go): a list key's rates read through its table key (the
// lapse rates' lapse.rates_table, partial withdrawals' …_table), drawn as
// the table key's row (tableKeyRow: the table source field, its shape and
// warnings), with the file's columns and how each is read (matched by its
// header, a picker when it names no in-force field, written to columns:),
// and the records that find no row and the file's own errors (POST
// /api/rate-table/check; tableCheck). Type rates instead leaves the table
// for the rates themselves, blank. The scale,
// addition, shock and dynamic lapse stay where they are and apply on top.

import { h, fill, pickFile, clone, resolvePath, tableName, tableChoices } from "./ui.js";
import { api } from "./api.js";
import { registerEditor, editor, flat } from "./form.js";
import { variesEditor } from "./varies.js";
import { blankShort, sourceField, sourceMenu, tablePages } from "./kit.js";
import { inforceColumns, readColumn } from "./widgets.js";

// fileOf and columnsOf read a table key's value: a file, or {file,
// columns}.
export const fileOf = (v) => (typeof v === "string" ? v.trim() : v && typeof v === "object" && typeof v.file === "string" ? v.file.trim() : "");
const columnsOf = (v) => (v && typeof v === "object" && v.columns && typeof v.columns === "object" ? { ...v.columns } : {});

// relTo writes a path under dir relative to it (the YAML's folder).
export const relTo = (dir, p) => (dir && p && p.startsWith(dir.replace(/[\\/]$/, "") + "/") ? p.slice(dir.replace(/[\\/]$/, "").length + 1) : p);

// tableCheck is a rate table's check (POST /api/rate-table/check): cols,
// the file's columns and how each is read (matched by its header, a
// picker when it names no in-force field, written to columns:), and warn,
// the records that find no row and the file's own errors (hidden while
// none); asked once drawn, and again by check(). onChecked after each
// answer, given its warning lines.
export function tableCheck({ ctx, tableKey, what, onChecked }) {
  const cols = h("div", { class: "ratetable-cols", "data-table-cols": "" }, h("p", { class: "muted small", text: "Reading the table…" }));
  const warn = h("div", { class: "banner warn ratetable-warn hidden", role: "note", "data-table-warn": "" });
  let asked = 0;
  const check = async () => {
    const v = ctx.values[tableKey];
    if (!ctx.line) { cols.remove(); return; }
    const n = ++asked;
    const r = await api.rateTableCheck({ line: ctx.line, key: tableKey, file: fileOf(v), columns: columnsOf(v) }).catch((e) => ({ error: e.message }));
    if (n !== asked || !cols.isConnected) return;
    if (r.error) { fill(cols); showWarn([r.error]); if (onChecked) onChecked([r.error]); return; }
    fill(cols, columnTable(r));
    const lines = [...r.errors];
    if (r.checked && r.missing > 0) lines.unshift(missText(r));
    showWarn(lines);
    if (onChecked) onChecked(lines);
  };
  const showWarn = (lines) => {
    fill(warn, lines.map((t) => h("div", { text: t })));
    warn.classList.toggle("hidden", !lines.length);
  };
  // columnTable is the file's columns: each column, what it reads, how.
  const columnTable = (r) => {
    if (!r.columns.length) return null;
    const row = (c) => {
      let reads, how;
      switch (c.how) {
        case "year": reads = "policy year"; how = h("span", { class: "ok", text: "the rate's year" }); break;
        case "rate": reads = what; how = null; break;
        case "matched": reads = c.source ? `${c.field} (${c.source})` : c.field; how = h("span", { class: "ok", text: "matched" }); break;
        case "pending": reads = c.header; how = h("span", { class: "muted", text: "matched when an in-force file is chosen" }); break;
        default: { // mapped, unknown: a picker of the line's fields and attributes
          const sel = h("select", { "aria-label": "In-force field read by column " + c.header, "data-table-map": c.header,
            onchange: () => {
              const v = ctx.values[tableKey];
              const columns = { ...columnsOf(v), [c.header]: sel.value };
              ctx.form.setValue(tableKey, { file: fileOf(v), columns }, false);
              check();
            } },
          c.how === "unknown" ? h("option", { value: "", text: "—", selected: true, disabled: true }) : null,
          [...new Set([...(c.field ? [c.field] : []), ...r.options])].map((o) => h("option", { value: o, text: o, selected: o === c.field })));
          reads = sel;
          how = h("span", { class: "muted", text: c.how === "mapped" ? "you picked" : "pick the in-force field it reads" });
        }
      }
      return h("tr", { "data-table-col": c.header, "data-how": c.how }, h("td", {}, h("code", { text: c.header })), h("td", {}, reads), h("td", {}, how));
    };
    return h("table", { class: "ratetable-table" }, h("thead", {}, h("tr", {}, h("th", { text: "Table column" }), h("th", { text: "Reads" }), h("th"))),
      h("tbody", {}, r.columns.map(row)));
  };
  setTimeout(check, 0);
  return { cols, warn, check };
}

// missText is the warning for records without a row: "3 of 315 records
// find no row (plan code UL99). They run at this input's default, no
// lapses." (TB D10: the run goes ahead; the key values in labels).
function missText(r) {
  const shown = r.combos.slice(0, 3).map((c) => c.words || c.combo || "every record");
  const more = r.combos.length > 3 ? `; and ${r.combos.length - 3} more` : "";
  const of = r.truncated ? `${r.missing} of the first ${r.records} records` : `${r.missing} of ${r.records} records`;
  const find = r.missing === 1 ? "finds" : "find";
  const they = r.missing === 1 ? "It runs" : "They run";
  return `${of} ${find} no row (${shown.join("; ")}${more}). ${they} at this input's default, ${blankShort(r.blank || "none")}.`;
}

// tableKeyRow is a list key's rates from its table key (o.tableKey: the
// lapse rates' lapse.rates_table): the table source field (#name; its
// menu the tables beside it, Choose a table…, Type rates instead: o.key's
// rates back, blank), its shape
// under the label, then the check's warnings, and a chevron to its page
// (o.href; the field itself opens it too, TB D4). o.attrs are the row's
// attributes, o.box the box's; o.unit the value's unit; o.cleared the
// list key's value when the table goes (null: left out), o.before()
// called before the keys change (a feature kept
// on).
export function tableKeyRow(o) {
  const { name, ctx } = o;
  const TABLE = o.tableKey, RATES = o.key;
  const dir = ctx.dir || "";
  const v = ctx.values[TABLE];
  const file = fileOf(v);
  const path = resolvePath(dir, file);
  const small = h("small", { "data-table-shape": "" });
  const warn = h("div", { class: "wtext", "data-table-warn": "" });
  // A file that cannot be read is outlined; the page's one red line says it.
  let unreadable = false;
  // Another file keeps how the table is read (its columns:, its between:
  // TB1a's interpolate).
  const setFile = (p) => {
    const keep = v && typeof v === "object" ? Object.fromEntries(Object.entries(v).filter(([k]) => k !== "file")) : {};
    ctx.form.setValue(TABLE, Object.keys(keep).length ? { file: relTo(dir, p), ...keep } : relTo(dir, p));
  };
  const before = () => { if (o.before) o.before(); };
  const cleared = () => (o.cleared === undefined ? null : clone(o.cleared));
  const back = () => {
    before();
    ctx.form.setValue(TABLE, null, false);
    ctx.form.setValue(RATES, cleared());
  };
  const el = sourceField({ name, mode: "table", value: tableName(file), unit: o.unit || "rate / year", tab: "Table", tableHref: o.href || null,
    menu: async () => {
      // The standard field's sources (UI03): any but Table leaves the table
      // for the rates themselves.
      const cols = inforceColumns(ctx.summary);
      return { items: sourceMenu({ mode: "table", valueValue: "typed", columns: ctx.line ? cols : [],
        tables: await tableChoices(dir, file), tablesAsIs: true }).items,
      pick: async (x) => {
        if (!x) return;
        if (x === "typed" || x === "more:Varies by…") return back();
        if (x === "default") { before(); ctx.form.setValue(TABLE, null, false); return ctx.form.setValue(RATES, cleared()); }
        if (x.startsWith("inforce:")) {
          const a = await readColumn(ctx, x.slice(8));
          if (!a) return;
          before();
          ctx.form.setValue(TABLE, null, false);
          return ctx.form.setValue(RATES, [{ when: {}, raw: { from_inforce: a } }]);
        }
        if (x === "browse") x = await pickFile({ start: path, title: name });
        if (x) setFile(x);
      } };
    } });
  el.classList.add("table");
  el.setAttribute("data-rate-table", TABLE);
  const href = o.href;
  const row = h("div", { class: "row", ...(o.attrs || {}) },
    h("div", { class: "lbl" }, h("span", { text: name }), small, warn), el,
    href ? h("a", { class: "chev", href, "aria-label": name + ": the table", "data-table-chev": "", text: "›" }) : null);
  api.tableGrid(path).then((g) => { if (g && !g.error) small.textContent = g.summary; else if (g) { unreadable = true; el.classList.add("err"); el.setAttribute("data-file-error", ""); } }).catch(() => {});
  if (ctx.line) {
    api.rateTableCheck({ line: ctx.line, key: TABLE, file, columns: v && typeof v === "object" && v.columns ? v.columns : {} }).then((r) => {
      if (!r || !row.isConnected) return;
      if (unreadable || [r.error, ...(r.errors || [])].some((x) => /no such file|cannot be (found|read)/.test(x || ""))) { el.classList.add("err"); el.setAttribute("data-file-error", ""); return; }
      const lines = [...(r.errors || [])];
      if (r.error) lines.unshift(r.error);
      if (r.checked && r.missing > 0) lines.unshift(`${r.missing} of ${r.records} records find no row: they run at the default, ${blankShort(r.blank || "none")}.`);
      warn.textContent = lines.join(" ");
    }).catch(() => {});
  }
  return h("div", { class: "krowset", ...(o.box || {}) }, row);
}

// withdrawals draws a product's partial withdrawals on its page (UI01_4d;
// the layout's withdrawals widget): the standard field (varies.js
// variedInput: a list by policy year, or one per value of a field, a
// Table opening its table page: TB3). A file read through the table key
// (…_table) is the table key's row (tableKeyRow: the table source field,
// opening the table's page, its shape and warnings), its columns and how
// each is read under it; any other source clears it (never both keys).
// Outside a kit page, the rates as the rules editor draws them.
function withdrawals(f, value, onChange, ctx0) {
  const { varyHost, ...rest } = ctx0;
  const ctx = { ...rest, headHost: varyHost };
  const tableKey = f.key.replace(/_by_policy_year$/, "_table");
  const std = editor("varied");
  if (!ctx.kit || !std) return variesEditor(f, value, onChange, ctx);
  const file = fileOf(ctx.values[tableKey]);
  // The row has no label column on a kit page (a rows widget): the rules
  // editor, past the field's Varies by…, draws its head itself.
  const { headHost, ...own } = ctx;
  if (!file) return h("div", { class: "withdrawals krowset", "data-withdrawals": "grid" }, std({ ...f, kind: f.kind || "v_vector" }, value, onChange, own));
  const keepOn = () => { if (ctx.form.keepOn) ctx.form.keepOn("partial_withdrawals"); };
  const row = tableKeyRow({ name: "Withdrawals from a table", ctx, key: f.key, tableKey, unit: "share / year",
    href: tablePages.href ? tablePages.href(tableKey) : null, attrs: { "data-table-file": "" }, cleared: flat([]), before: keepOn,
    box: { "data-withdrawals": "table", "data-rate-table": tableKey } });
  row.classList.add("withdrawals", "ratetable");
  const { cols } = tableCheck({ ctx, tableKey, what: "the withdrawal share" });
  row.append(cols);
  return row;
}

registerEditor("withdrawals", withdrawals);

// rateTableColumns is a rate table's columns and warnings on its table
// page (a view of the table key, UI01_4a): how each column is read, the
// records that find no row.
function rateTableColumns(f, value, onChange, ctx) {
  const what = /^lapse\./.test(f.key) ? (ctx.product === "fda" || ctx.product === "fia" ? "the surrender rate" : "the lapse rate") : "the rate";
  if (!fileOf(ctx.values[f.key])) return null;
  const tc = tableCheck({ ctx, tableKey: f.key, what });
  return h("div", { class: "row wide ratetable", "data-rate-table": f.key }, tc.cols, tc.warn);
}

registerEditor("rate_table_columns", rateTableColumns);
