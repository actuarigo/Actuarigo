// inforcepage.js: the pieces of a page that owns one records file, shared
// by the product page's Policies › In-force file (pages/policies.js, a
// line's in-force file) and an asset class's Holdings (pages/classes.js,
// the class's holdings file): the File row, the As of row, the identity
// fields' mapping grid, the input pages' rows reading a column ("Columns
// used by input pages", from a layout's in-force rows: the placement
// table), the columns not used. Each takes the file's summary (columns,
// mapped, first) and the catalog's fields; nothing here knows a line or
// a class.

import { h } from "./ui.js";
import { sourceField } from "./kit.js";

// plural is a count and its noun: "1 record", "412 records".
export const plural = (n, one, many) => `${Number(n).toLocaleString("en-US")} ${n === 1 ? one : many}`;

const chev = () => h("span", { class: "chev", "aria-hidden": "true", text: "›" });

// lbl is a row's label and its small line (text or nodes).
export const lbl = (label, small) => h("div", { class: "lbl" }, h("span", { text: label }), small ? h("small", {}, small) : null);

// linkRow is a row leading to href (a chevron on its right).
export const linkRow = (label, small, val, href, attrs = {}) => h("a", { class: "row", href, ...attrs }, lbl(label, small), val != null ? h("span", { class: "val", text: val }) : null, chev());

// actRow is a row whose chevron runs fn.
export const actRow = (label, small, val, fn, attrs = {}) => h("a", { class: "row", href: "#", ...attrs, onclick: (e) => { e.preventDefault(); fn(); } }, lbl(label, small), val != null ? h("span", { class: "val", text: val }) : null, chev());

// group is a heading over a box of rows (none: no group).
export const group = (heading, ...rows) => {
  const shown = rows.flat().filter(Boolean);
  if (!shown.length) return null;
  return h("section", { class: "kgroup", "data-group": heading || "" }, heading ? h("div", { class: "gh", text: heading }) : null, h("div", { class: "group" }, shown));
};

// fileRow is the File row: o.none the small line of a page with no file
// yet (its value o.noneValue, else "Choose a file…"); else o.file's name, its records
// (o.records; null before the file is read), columns, when it was read
// (o.readAt) and o.also, a last part; the chevron runs o.choose.
export function fileRow(o) {
  if (o.none) return actRow("File", o.none, o.noneValue || "Choose a file…", () => o.choose(), { id: o.id });
  const when = o.readAt ? o.readAt.toLocaleDateString("en-GB", { day: "numeric", month: "short", year: "numeric" }) : "";
  const small = o.records == null ? "" : [plural(o.records || 0, "record", "records"), o.columns ? plural(o.columns, "column", "columns") : "", when ? "read " + when : "",
    o.also || ""].filter(Boolean).join(" · ");
  return actRow("File", small, o.file, () => o.choose(), { id: o.id, title: o.path });
}

// asOfRow is the As of row: the convention the records are read on, in
// words (text), with no date: a page outside a projection reads none.
export const asOfRow = (id, text) => h("div", { class: "row", id }, lbl("As of", text));

// mappedCol is the one column the summary's format reads a field from
// ("" for none, or several).
export const mappedCol = (s, name) => { const mp = s && (s.mapped || {})[name]; return mp && mp.columns && mp.columns.length === 1 ? mp.columns[0] : ""; };

// mappingGrid is the identity fields' mapping grid: each of o.fields, the
// column it reads (a dropdown; o.mapField(name, column or null) updates the
// mapping, false when nothing changed), the first record's value and
// its blank or odd values (o.oddCell(f, read)). o.readOf(f) is how a field
// read other than from one column is read ("" for a column or none),
// o.kindOf(f, col, read) its row's source kind, o.smallOf(f) a line under
// its name.
export function mappingGrid(o) {
  const s = o.summary;
  const cols = s.columns || [];
  const trs = o.fields.map((f) => {
    const col = mappedCol(s, f.name);
    const read = o.readOf(f, col);
    const sel = h("select", { class: "mapsel", "aria-label": "File column for " + f.label, "data-map": f.name, disabled: !!read,
      onchange: async (e) => { if (!(await o.mapField(f.name, e.target.value || null))) e.target.value = col; } },
      h("option", { value: "", text: read || "not mapped" }), cols.map((c) => h("option", { value: c, text: c })));
    sel.value = col;
    const first = col ? ((s.first || {})[f.name] || [])[0] ?? "" : "";
    return h("tr", { "data-identity": f.name, id: "src-" + f.name, "data-src": f.name, "data-kind": o.kindOf(f, col, read), class: col || read ? "" : "none" },
      h("td", { class: "f" }, f.label, o.smallOf ? o.smallOf(f) : null),
      h("td", { class: "c" + (col || read ? "" : " none") }, sel),
      h("td", { class: "s", "data-first": f.name, text: first }),
      h("td", { class: "n" + (col || read ? "" : " muted"), "data-odd": f.name }, o.oddCell(f, col || read)));
  });
  return h("div", { class: "sheetwrap mapwrap" }, h("table", { class: "map", id: o.id || "identity-grid" },
    h("thead", {}, h("tr", {}, h("th", { text: "Field" }), h("th", { text: "File column" }), h("th", { class: "s", text: "First record" }), h("th", { text: "Blank or odd values" }))),
    h("tbody", {}, trs)));
}

// layoutHomes are the fields a layout's input pages read from the file:
// its in-force rows, in page order, each {key, label, section, sub, where,
// unit, muted}; o.offers(key) the fields to take, o.labelOf(key) a field's
// name where the row has none, o.extra the fields a page's widget reads
// ({key: {section, label, where, unit}}), o.skip the sections left out,
// o.sectionOnly: where is the section's title alone.
export function layoutHomes(layout, o) {
  const out = [], seen = new Set();
  const add = (x) => { if (!seen.has(x.key)) { seen.add(x.key); out.push(x); } };
  for (const sec of (layout && layout.sections) || []) {
    if ((o.skip || []).includes(sec.id)) continue;
    const visit = (items, b) => {
      for (const it of items || []) {
        if (it.kind === "inforce" && it.key && o.offers(it.key)) {
          const x = { key: it.key, label: it.label || o.labelOf(it.key), section: sec.id, sub: b.sub || "", unit: it.unit || "", where: o.sectionOnly ? sec.title : [sec.title, b.title || b.heading].filter(Boolean).join(" › ") };
          if (o.sectionOnly) x.muted = !!it.muted;
          add(x);
        }
        visit(it.items, b);
      }
    };
    for (const b of sec.blocks || []) visit(b.items, b);
    for (const [key, x] of Object.entries(o.extra || {})) {
      if (x.section === sec.id && o.offers(key)) add({ key, label: x.label, section: sec.id, sub: "", unit: x.unit, where: sec.title + (x.where ? " › " + x.where : "") });
    }
  }
  return out;
}

// usedRow is a field an input page reads from column col: its name, the
// page (x.where) and o.more after it, its source field read only, and the
// chevron to the row that sets it (o.href).
export const usedRow = (x, col, o) => h("div", { class: "row", "data-used": x.key, "data-column": col },
  h("div", { class: "lbl" }, h("span", { text: x.label }), h("small", {}, x.where, o.more || null)),
  sourceField({ name: x.label, mode: "inforce", value: col, unit: x.unit, sources: ["inforce"] }),
  h("a", { class: "chev", href: o.href, "aria-label": x.label + ": " + x.where, text: "›" }));

// unusedRow is the file's columns no field reads, in one muted row, and
// o.note(n) under them ("" for none).
export function unusedRow(unused, note) {
  const sep = (xs) => xs.flatMap((x, i) => (i ? [", ", x] : [x]));
  return h("div", { class: "row dim tall", id: "unused-columns" }, h("div", { class: "lbl" },
    h("span", { "data-unused-list": "" }, unused.length ? sep(unused.map((c) => h("span", { "data-unused": c, text: c }))) : "Every column of the file is read."),
    unused.length ? h("small", { text: note(unused.length) }) : null));
}

// noColumnNote is the page's one quiet note on the inputs its format reads
// from a column the file chosen lacks (the summary's no_column, by label,
// and no_column_attrs, by name): each reads blank; and on a list's entries
// whose columns the file lacks (entries: [{label, columns}], the summary's
// no_column_entries): those entries read blank, the list's others are
// read. Null for none. A format is kept when another file is chosen
// (owner's decision), so a column a later file drops is said here, never
// by a red or a stop.
export function noColumnNote(labels, id = "no-column-note", entries = []) {
  if (!labels.length && !entries.length) return null;
  const and = (xs) => (xs.length < 2 ? xs[0] : xs.slice(0, -1).join(", ") + " and " + xs[xs.length - 1]);
  const parts = [];
  if (labels.length) {
    const one = labels.length === 1;
    parts.push(`${and(labels)} ${one ? "has" : "have"} no column in this file, so ${one ? "it reads" : "they read"} as blank.`);
  }
  if (entries.length) {
    const cols = entries.flatMap((e) => e.columns.map((c) => `${c} of ${e.label}`));
    const one = cols.length === 1;
    parts.push(`${one ? "Column" : "Columns"} ${and(cols)} ${one ? "isn't" : "aren't"} in this file, so ${one ? "that entry reads" : "those entries read"} as blank.`);
  }
  return h("p", { class: "muted small", id, role: "note", "data-no-column": [...labels, ...entries.map((e) => e.label)].join("|"),
    text: parts.join(" ") });
}

// noColumnEntries are a summary's no_column_entries as noColumnNote takes
// them, each list by its label (labelOf).
export const noColumnEntries = (s, labelOf) => Object.entries((s && s.no_column_entries) || {}).map(([f, columns]) => ({ label: labelOf(f), columns }));

// entryValueNotes are, for each list read from several columns of which
// the file lacks some, where the format gives a value for a blank (the
// summary's mapped: absent, absent_columns, blank), one quiet line: "Column
// CR_FIXED_Q4 of Strategy current rates isn't in this file, so that entry
// reads 0.02, the format's value for a blank." Its other entries are read.
export function entryValueNotes(s, labelOf) {
  return Object.entries((s && s.mapped) || {}).filter(([, mp]) => mp && mp.absent && mp.blank != null && (mp.columns || []).length > 1)
    .map(([f, mp]) => {
      const cols = mp.absent_columns || [];
      const one = cols.length === 1;
      const names = cols.length < 2 ? cols[0] : cols.slice(0, -1).join(", ") + " and " + cols[cols.length - 1];
      return h("p", { class: "muted small", role: "note", "data-entry-value": f,
        text: `${one ? "Column" : "Columns"} ${names} of ${labelOf(f)} ${one ? "isn't" : "aren't"} in this file, so ${one ? "that entry reads" : "those entries read"} ${mp.blank}, the format's value for a blank.` });
    });
}
