// pages/classes.js: asset classes, the asset side's products (AC2a).
//
// Assets › Asset classes and assumptions (#/assets/classes): a card per
// class (its name, its class type under it, its holdings file and record
// count; Open, Duplicate, Remove), the portfolios as the tag filter, and
// New asset class… (the products list's cards, cardlist.js).
//
// New asset class: New product's dialog (newdialog.js): the class type (the
// kind chooser's rows), the name, the portfolio (one of the model's, or a
// new one by name), how its assumptions start (blank, a copy of another
// class's file, or based on one: a file that extends it; only classes of
// the same type), then the holdings file picker. Picking a file matches its
// columns by header to the type's record and writes its format (POST
// /api/asset-classes, the attach's header match); either way the class
// lands on its Holdings page.
//
// The class page (#/asset/<class>/<section>[/<sub>]): the product page's
// routing, frame and index (sectioned.js) over the class type's layout
// (schema.class_layouts, from assetHomes): the index lists only the
// sections the type has inputs for, by name only; the frame's crumb is
// <class> › <section>, its footer Reset to Base (a file that extends
// another: overrides mode) and Save. The document is the class's
// assumptions file (Save writes it; a class with none gets
// assets/<class>_assumptions.yaml, every character but letters, digits,
// _ and - as _) and its holdings format: a holdings
// field's source field writes the format at once through the page's link
// (ctx.inforce: holdingsLink), as a liability in-force field's row writes
// its line's format. Holdings (AC2b) is the In-force file page's
// analog, drawn whole by the page (holdingsPage, from inforcepage.js,
// the pieces shared with pages/policies.js): File, As of, the identity
// fields' mapping grid, the companion files (each to its own page,
// holdings/<sub>: file, format, records; one the class has none of a
// muted "None" to the picker, POST /api/asset-classes attach_companion;
// an external class's "Cash flows for every scenario" switch), Columns
// used by input pages (from the layout, the placement table: each field
// read from a column on another section, leading to its row; one no
// column feeds, muted), Not used and the read-back; Re-read file in the
// footer. Current balances and Classification are the layout's source
// fields (the small lines the placement table's; the rating's scale the
// link's smallOf, its Value the scale's ratings), then (sectionFoot)
// Classification's declared attributes, one source field each, and each
// page's read-back. The read-backs' words are the summary's (Go,
// describe_holdings.go). Remove in the header takes the class out of its
// portfolio; its files stay.
// An old portfolio section's route (#/portfolio/<name>/<section>, a section
// that moved to the classes) goes to that section of the portfolio's first
// class that has it (shell.js addRedirect).

import { leaveTablePage } from "../tablepage.js";
import { api } from "../api.js";
import { h, button, toast, basename, field, fill, pickFile, resolvePath, switchInput, snake } from "../ui.js";
import { pages, shell, addRedirect } from "../shell.js";
import { model, CLASS_NAME } from "../model.js";
import { tagChips } from "../tags.js";
import { cardList } from "../cardlist.js";
import { readback, fileNote, blankShort, note } from "../kit.js";
import { openDocument, setFieldRouter } from "./doc.js";
import { newDialog } from "./newdialog.js";
import { removeClass, removeButton, whileRunning } from "./remove.js";
import { resolveSection, keptQuery, sectionFrame, sectionIndex, sectionNav, footButton } from "./sectioned.js";
import { placeOf } from "../layout.js";
import { openFormat, sniffColumns, saveFormat, columnSpec, confirmMove } from "../formatwrite.js";
import { readerOf, mappedRow, absentWords } from "../inforcemap.js";
import { plural, lbl, actRow, linkRow as rowTo, group, fileRow as fileRowOf, asOfRow, mappedCol, mappingGrid, layoutHomes, usedRow, unusedRow, noColumnNote, noColumnEntries } from "../inforcepage.js";

const enc = (p) => encodeURIComponent(p);
const classHref = (name, sec, sub) => "#/asset/" + enc(name) + (sec ? "/" + sec + (sub ? "/" + sub : "") : "");

// allClasses are the model's classes, every portfolio's, in model order.
const allClasses = (list) => list.portfolios.flatMap((p) => p.classes || []);

// recordsWord is a record count in words.
export const recordsWord = (n) => `${(n || 0).toLocaleString("en-US")} ${n === 1 ? "record" : "records"}`;

// card is one class: its name, its type under it, its holdings file and
// record count, and Open, Duplicate, Remove.
function card(m, list, c) {
  return h("article", { class: "pcard", "data-class": c.name, "data-tags": c.portfolio },
    h("div", { class: "title" }, h("a", { href: classHref(c.name), text: c.name })),
    h("div", { class: "ptype muted small", text: c.type_label || c.type }),
    h("div", { class: "meta" }, h("div", {}, c.exists ? recordsWord(c.records) + " · " : "", c.exists ? h("code", { text: basename(c.rel) }) : h("span", { class: "faint", text: "no holdings file yet" }))),
    h("div", { class: "ptags" }, ...tagChips([c.portfolio])),
    h("div", { class: "acts" }, button("Open", () => (location.hash = classHref(c.name)), "primary small"),
      button("Duplicate", () => newAssetClass(m, list, { portfolio: c.portfolio, type: c.type, from: c.name, start: "copy of…" }), "small", { "data-duplicate": c.name }),
      whileRunning(removeButton(async () => { if (await removeClass(c.portfolio, c.name, c.file)) render(); }, { "data-remove": c.name }))));
}

let render = () => {};

pages.register("assets/classes", async ({ shown }) => {
  const main = shell.main();
  render = async () => {
    const [m, list] = await Promise.all([model(), api.portfolios()]);
    if (!shown()) return;
    shell.setCrumbs([], basename(m.st.projection));
    shell.setActions([button("New asset class…", () => newAssetClass(m, list), "primary", { id: "new-asset-class" })]);
    const classes = allClasses(list);
    fill(main,
      h("div", { class: "row" }, h("h1", { class: "grow", text: "Asset classes in this model" })),
      h("p", { class: "muted", text: "Each asset class is one holdings file of one type on its own assumptions, held in a portfolio. Open one to set its assumptions." }),
      ...cardList({ key: "actuarigo.classPortfolios", items: classes, tagsOf: (c) => [c.portfolio], card: (c) => card(m, list, c),
        empty: "No asset classes yet: New asset class… sets one up." }));
  };
  await render();
});

// STARTS are the dialog's starts as the server names them.
const STARTS = { "blank": "blank", "copy of…": "copy", "based on…": "extend" };

// newAssetClass is New asset class (opts.portfolio chosen, opts.type,
// opts.from and opts.start for a duplicate).
export async function newAssetClass(m, list, opts = {}) {
  const schema = m.schema;
  const types = (schema.class_types || []).filter((t) => t.offered && (!opts.type || t.id === opts.type));
  const classes = allClasses(list);
  let type = types[0].id;
  // Portfolio: an existing one, or a new one by name.
  const NEW = "+ New portfolio";
  const names = list.portfolios.map((p) => p.name);
  // A new portfolio's name starts as one no portfolio has (portfolio,
  // portfolio_2, …); left blank, it is that name: nothing to refuse.
  let fresh = "portfolio";
  for (let k = 2; names.some((n) => n.toLowerCase() === fresh.toLowerCase()); k++) fresh = "portfolio_" + k;
  let portfolio = opts.portfolio || names[0] || NEW, newName = fresh;
  const newBox = h("label", { class: "field" + (portfolio === NEW ? "" : " hidden"), id: "new-portfolio-name" }, h("span", { class: "label", text: "New portfolio's name" }),
    h("input", { type: "text", "aria-label": "New portfolio's name", value: fresh, placeholder: fresh, oninput: (e) => (newName = e.target.value.trim() || fresh) }));
  const portfolioBox = h("div", { class: "field", id: "new-class-portfolio" }, h("span", { class: "label", text: "Portfolio" }),
    field({ name: "Portfolio", kind: "choice", options: [...names, NEW].map((n) => ({ value: n, label: n })) }, portfolio, (v) => { portfolio = v; newBox.classList.toggle("hidden", v !== NEW); }), newBox);
  const sameType = (t = type) => classes.filter((c) => c.type === t && c.assumptions).map((c) => ({ value: c.name, label: c.name }));
  const got = await newDialog({ title: opts.from ? "Duplicate " + opts.from : "New asset class", taken: classes.map((c) => c.name), placeholder: "CML 2026 Q3", rule: { re: CLASS_NAME, why: "One line of text: no line break or tab" },
    typeLabel: "Class type", types, typeRows: true, onType: (v) => { type = v; }, after: [portfolioBox],
    starts: (t) => (sameType(t).length ? ["blank", "copy of…", "based on…"] : ["blank"]), start: opts.start, from: opts.from || "", fromLabel: "From class", sources: () => sameType(),
    startHelp: "Blank: every value blank, at its blank meaning. Copy of…: a file of its own, starting as that class's. " +
      "Based on…: a file of its own that inherits every value from that class's file, so later edits to that class's file flow into the new one. Only classes of the same type are offered." });
  if (!got) return;
  const isNew = portfolio === NEW;
  // Its holdings file, asked next (Cancel: none yet, its File row asks).
  const file = await pickFile({ start: m.dir + "/", title: "Holdings file for " + got.name });
  const r = await api.changeAssetClasses({ action: "create", name: got.name, type: got.type, portfolio: isNew ? newName : portfolio, new_portfolio: isNew,
    start: STARTS[got.start], from: got.from, file: file || "" });
  if (!r.ok) { shell.banner("bad", "Not created:", r.errors); return; }
  shell.changed();
  toast("Created " + got.name);
  if (r.attach_error) shell.banner("warn", `${basename(file)} is not the class's yet:`, [r.attach_error], { replace: false });
  // The class lands on its Holdings page.
  location.hash = classHref(got.name, "holdings");
}

// holdingsLink is the class page's link to its holdings file and format
// (ctx.inforce, as the product page's link is to a line's in-force file:
// pages/policies.js): the summary as last read (GET
// /api/asset-classes/summary), a field's catalog entry and name, and the
// writes a source field makes: mapField (a column, asking before a
// column another field reads is moved), writeFormat (any change) and
// readColumn (AC3a: a class file key's In-force column, read through an
// attribute of the format, from_holdings in the class file; the one
// already reading the column, else one declared named after its header),
// each through the format's write path (formatwrite.js), the summary read
// again after each. rules is what a class file key's Varies by… and
// In-force column read (varies.js): the holding fields and attributes
// with the file's values and counts, its columns and what a record is
// called, the one object kept and filled again on each read.
function holdingsLink(c, cat, onRead, onDraft, portfolioHref, schema) {
  let s = null, sniffed = null;
  // Only the identity grid on Holdings edits this draft. Source fields
  // on other sections continue to read and edit the saved format.
  const draft = new Map();
  let draftRevision = 0, writingDraft = false;
  const draftSummary = () => {
    if (!s || !draft.size) return s;
    const mapped = { ...s.mapped }, first = { ...s.first }, fields = { ...s.fields };
    for (const [name, col] of draft) {
      if (!col) { delete mapped[name]; delete first[name]; delete fields[name]; continue; }
      const i = sniffed?.columns?.findIndex((c) => c.name === col) ?? -1;
      mapped[name] = { columns: [col] };
      first[name] = [sniffed?.rows?.[0]?.[i] ?? ""];
      fields[name] = { blanks: sniffed?.columns?.[i]?.blanks || 0 };
    }
    const used = new Set([
      ...Object.values(mapped).flatMap((mp) => mp.columns || []),
      ...Object.values(s.attr_columns || {}),
    ]);
    return { ...s, mapped, first, fields, unused: (s.columns || []).filter((col) => !used.has(col)) };
  };
  const rules = { holdings: true, dims: {}, attr_names: [], attr_numbers: [], attr_columns: {}, columns: [], unused: [], unmapped: [], no_file: true };
  const shape = () => {
    for (const k of Object.keys(rules)) delete rules[k];
    Object.assign(rules, { holdings: true, dims: (s && s.dims) || {}, attr_names: (s && s.attr_names) || [], attr_numbers: (s && s.attr_numbers) || [],
      attr_columns: (s && s.attr_columns) || {}, columns: (s && s.exists && s.columns) || [], column_facts: (s && s.column_facts) || {}, unused: (s && s.unused) || [], unmapped: [],
      layout: (s && s.layout) || "", records: (s && s.records) || 0, noun: s && s.noun, no_file: !(s && s.exists) });
  };
  const catField = (n) => (cat || []).find((f) => f.name === n) || null;
  const labelOf = (n) => (catField(n) || {}).label || n;
  // fieldOf is a field's catalog entry, the rating's choices the class's
  // scale (CM1 to CM5 on loans, else the portfolio's scheme); a declared
  // attribute a text or number of its own.
  const fieldOf = (n) => {
    const f = catField(n);
    if (f && n === "rating" && s && s.scale && (s.scale.ratings || []).length) return { ...f, choices: s.scale.ratings };
    if (f) return f;
    if (s && (s.attr_names || []).includes(n)) return { name: n, label: n, kind: (s.attr_numbers || []).includes(n) ? "number" : "text" };
    return null;
  };
  // blankOf is what a field no column feeds means: its row's blank meaning
  // where its home declares one (assetHomes' Blank), else its catalog's,
  // "none" where it declares none.
  const homeBlank = {};
  const walk = (items) => (items || []).forEach((it) => { if (it.kind === "inforce" && it.blank) homeBlank[it.key] = it.blank; walk(it.items); });
  for (const sec of (((schema || {}).class_layouts || {})[c.type] || {}).sections || []) for (const b of sec.blocks || []) walk(b.items);
  const blankOf = (n) => {
    if (homeBlank[n]) return homeBlank[n];
    const f = catField(n) || {}, d = f.default || "";
    if (f.kind === "switch" && (d === "Y" || d === "N")) return d === "Y" ? "Yes" : "No";
    return !d || d === "blank" ? "none" : d;
  };
  // smallOf is a row's small line the page knows (the rating's scale: "CM1
  // to CM5" on loans; on other types the portfolio's scheme, set on its
  // Ratings page).
  const smallOf = (n) => {
    if (n !== "rating" || !s || !s.scale) return "";
    if (!s.scale.portfolio) return s.scale.words || "";
    return [(s.scale.words || "no scheme") + " · ", h("a", { href: portfolioHref, "data-scale-link": "", text: "set on the portfolio" })];
  };
  const load = async () => { s = await api.classSummary(c.name).catch(() => null); shape(); if (onRead) onRead(); return s; };
  const editableFormat = () => {
    if (s && s.layout && !s.layout.startsWith("builtin:")) return true;
    toast("This class's format cannot be changed here: set it up on Assets › File formats.", "bad");
    return false;
  };
  // A source field writes immediately. If the server did not confirm it,
  // keep the edit for Save and check, including across a form redraw.
  const pendingSources = new Map();
  const setSource = (L, name, spec) => {
    if (spec) L.fields[name] = spec;
    else delete L.fields[name];
  };
  const writeSource = (name, spec) => shell.queueSave(async () => {
    pendingSources.set(name, spec);
    return updateFormat((L) => setSource(L, name, spec), () => pendingSources.delete(name));
  });
  const writeFormat = (edit) => shell.queueSave(() => updateFormat(edit));
  const updateFormat = async (edit, committed) => {
    if (!editableFormat()) return false;
    if (s.exists) sniffed ||= await api.layoutSniff({ path: s.inforce }).catch(() => null);
    const L = await openFormat(s.layout, edit);
    if (!(await saveFormat({ path: s.layout, edit: true, sample: s.exists ? s.inforce : "", columns: sniffColumns(sniffed), layout: L, restore: true }))) return false;
    if (committed) committed();
    toast("Saved " + basename(s.layout));
    await load();
    return true;
  };
  const setColumn = (L, name, col) => {
    if (!col) { delete L.fields[name]; return; }
    const old = L.fields[name] && L.fields[name].column === col ? L.fields[name] : {};
    L.fields[name] = columnSpec(old, col, catField(name), sniffed);
  };
  const mapField = async (name, col, stage = false) => {
    if (!s || (stage && !editableFormat())) return false;
    let other = col ? readerOf(stage ? draftSummary() : s, col, name) : "";
    if (other) {
      const ok = await confirmMove(col, labelOf(other), labelOf(name));
      if (!ok) return false;
      if (ok === "both") other = "";
    }
    if (stage) {
      draftRevision++;
      const original = (s.mapped || {})[name];
      if (!writingDraft && ((!original && !col) || (col && mappedCol(s, name) === col))) draft.delete(name);
      else draft.set(name, col);
      if (other) {
        if (writingDraft || (s.mapped || {})[other]) draft.set(other, null);
        else draft.delete(other);
      }
      if (s.exists) sniffed ||= await api.layoutSniff({ path: s.inforce }).catch(() => null);
      onDraft();
      return true;
    }
    return shell.queueSave(() => updateFormat((L) => {
      if (other) setColumn(L, other, null);
      setColumn(L, name, col);
    }, () => pendingSources.delete(name)));
  };
  const saveDraft = async () => {
    const submitted = draftRevision, edits = [...draft];
    writingDraft = true;
    try {
      const ok = await updateFormat((L) => {
        for (const [name, spec] of pendingSources) setSource(L, name, spec);
        for (const [name, col] of edits) setColumn(L, name, col);
      }, () => { pendingSources.clear(); if (submitted === draftRevision) draft.clear(); });
      return ok && submitted === draftRevision;
    } finally {
      writingDraft = false;
    }
  };
  // readColumn reads a column per holding for a class file key: the
  // attribute already reading it, else one declared now in the format
  // (named after the header, a number unless number is false). Resolves to
  // the attribute's name, or undefined.
  const readColumn = async (header, number = true) => {
    if (!s) return undefined;
    const ac = s.attr_columns || {};
    const have = Object.keys(ac).find((a) => String(ac[a]).toLowerCase() === String(header).toLowerCase());
    if (have) return have;
    const taken = new Set([...(cat || []).map((f) => f.name), ...(s.attr_names || []), ...((schema && schema.holding_rule_dims) || []),
      "value", "from_holdings", "codes", "default", "apply", "segment", "block", "entity"]);
    let name = snake(header) || "column";
    for (let k = 2; taken.has(name); k++) name = snake(header) + "_" + k;
    const ok = await writeFormat((L) => { L.attributes ||= {}; L.attributes[name] = number ? { column: header, kind: "number" } : { column: header }; });
    return ok ? name : undefined;
  };
  return {
    load, rules, draftSummary, hasDraft: () => draft.size > 0 || pendingSources.size > 0, saveDraft,
    clearDraft: () => { if (draft.size) { draft.clear(); onDraft(); } },
    mapIdentity: (name, col) => mapField(name, col, true),
    link: { shown: true, noun: "holding", summary: () => s, columns: () => (s && s.columns) || [], labelOf, fieldOf,
      blankOf, smallOf, mapField, writeFormat, writeSource, pendingSources, readColumn, coverage: { portfolio: c.portfolio, class: c.name } },
  };
}

// METHOD_WORDS are the portfolio's default methods as a class's Credit
// names them (read only, set on the portfolio; a stress's Credit too,
// sensasset.js).
export const METHOD_WORDS = { par_decrement: "Comes off the balance", haircut: "Cuts each payment" };

// COMPANION_SUB is a class's companion file's page under Holdings
// (holdings/<id>, the summary's companions' sub).
const COMPANION_SUB = /^(principal_schedule|call_schedule|penalties|cashflows)(_\d+)?$/;

// words are a read-back's runs (the summary's words: Go, describe_holdings.go).
const words = (parts) => (parts || []).map((p) => (p.bold ? h("b", { text: p.text }) : p.text));

// holdingsPage is a class's Holdings, the In-force file page's analog
// (inforcepage.js): the File and As of rows; the identity fields' mapping
// grid (the layout's Record identity and dates); the companion files (each
// to its own page; one the class has none of, "None" to the picker) and an
// external class's switch; the fields another section reads from a column
// (from the layout, the placement table: each to its row) and those it
// reads that no column feeds; the columns not used; the read-back.
function holdingsPage(o) {
  const { s, layout, link } = o;
  const exists = s && s.exists;
  const file = exists ? fileRowOf({ id: "class-file", path: s.inforce, file: basename(s.inforce), records: s.records, columns: (s.columns || []).length, readAt: o.readAt, choose: o.choose })
    : fileRowOf({ id: "class-file", none: "No holdings file yet", noneValue: "None", choose: o.choose });
  const hold = (layout.sections || []).find((x) => x.id === "holdings") || { blocks: [] };
  const items = hold.blocks.flatMap((b) => b.items || []);
  const ids = items.filter((it) => it.kind === "inforce").map((it) => link.fieldOf(it.key) || { name: it.key, label: it.label || it.key });
  const dated = ids.some((f) => f.name === "origination_date");
  const out = [group("", file, asOfRow("class-as-of", "Holdings are current as of the projection's valuation date." + (dated ? " Origination dates snap to the 1st of their month." : "")))];
  if (!s) return out;
  // No file attached yet (the class names a place for one, not on disk):
  // the File row's empty state only, not the new format's check.
  if (s.error && !s.records && (exists || /cannot be (found|read)/.test(s.error))) {
    // Red only for a file that cannot be found or read.
    const lost = /cannot be (found|read)/.exec(s.error);
    out.push(lost ? fileNote(`The holdings file ${basename(s.inforce)} can't be ${lost[1]}.`) : h("p", { class: "muted small", id: "class-file-error", text: s.error }));
  }
  // The fields the format reads from a column this file lacks: one quiet
  // note (they read blank).
  const blankNote = exists ? noColumnNote([...(s.no_column || []).map(link.labelOf), ...(s.no_column_attrs || [])], undefined, noColumnEntries(s, link.labelOf)) : null;
  if (blankNote) out.push(blankNote);
  if (exists) out.push(group("Record identity and dates", mappingGrid({ summary: s, fields: ids, id: "class-identity", mapField: o.mapIdentity,
    readOf: (f, col) => { const mp = (s.mapped || {})[f.name]; return mp && !col ? (mp.value != null ? "Always " + mp.value : mp.columns && mp.columns.length ? mp.columns.join(", ") : "Set in the format") : ""; },
    kindOf: (f, col, read) => (col ? "column" : read ? "typed" : "default"),
    oddCell: (f, read) => {
      if (!read) return "not in the file: " + blankShort(link.blankOf(f.name));
      const parts = [];
      const d = /^(\d{4})-(\d{2})-\d{2}/.exec(((s.first || {})[f.name] || [])[0] || "");
      if (f.kind === "date" && d) parts.push("snaps to ", h("b", { text: `${d[1]}-${d[2]}-01` }));
      const blanks = ((s.fields || {})[f.name] || {}).blanks || 0;
      if (blanks) { if (parts.length) parts.push(" · "); parts.push(h("b", { text: `${blanks.toLocaleString("en-US")} blank` }), " · " + blankShort(link.blankOf(f.name))); }
      return parts.length ? parts : "—";
    } })));
  // Companion files: each file its own page; none, the picker.
  const comps = (s.companions || []).map((cp) => (cp.file
    ? rowTo(cp.label, [cp.about, cp.exists ? plural(cp.records || 0, "record", "records") : "the file can't be found"].join(" · "), basename(cp.file), o.href("holdings", cp.sub), { "data-companion": cp.record, id: "companion-" + cp.sub })
    : actRow(cp.label, cp.about, "None", () => o.chooseCompanion(cp.record, ""), { class: "row dim", "data-companion": cp.record, "data-none": "" })));
  // An external class's cash flows: each file its row, then Add file (each
  // holding's flows are in one file), then the switch.
  if ((s.companions || []).some((cp) => cp.record === "external_cashflows" && cp.file)) comps.push(actRow("Add file", "Flows for more holdings: each holding's flows are in one file", "Choose…", () => o.chooseCompanion("external_cashflows", ""), { id: "add-cashflows" }));
  const every = items.find((it) => it.key === "require_scenario_cashflows");
  if (every && o.form) {
    const sw = switchInput(every.label || "Cash flows for every scenario", !!o.form.values()[every.key], (on) => o.form.setValue(every.key, on ? true : null, false));
    comps.push(h("div", { class: "row", id: "field-" + every.key }, lbl(every.label || "Cash flows for every scenario"), sw));
  }
  out.push(group(s.type === "external" ? "Cash flows" : "Companion files", comps));
  if (!exists) return out;
  // Columns used by input pages: the fields another section's page reads
  // (the layout's in-force rows, from assetHomes), each to its row.
  const homes = layoutHomes(layout, { offers: () => true, labelOf: link.labelOf, skip: ["holdings"], sectionOnly: true });
  const toRow = (x) => o.href(x.section) + "?s=" + encodeURIComponent("inforce-" + x.key);
  out.push(group("Columns used by input pages", homes.map((x) => {
    const mp = (s.mapped || {})[x.key];
    const col = mp && (mp.columns || []).length ? mp.columns.join(", ") : "";
    const absent = absentWords(mp, "holding");
    if (col) return usedRow(x, col, { href: toRow(x), more: absent ? h("span", { "data-absent": x.key, text: " · " + absent }) : null });
    if (mp || x.muted) return null;
    return rowTo(x.label, x.where + " · no column yet", null, toRow(x), { class: "row dim", "data-used": x.key, "data-column": "" });
  })));
  out.push(group("Not used", unusedRow(s.unused || [], (n) => `${plural(n, "column", "columns")} read but ignored. Any input page can point at one of them.`)));
  out.push(group("Read-back", readback(...words((s.words || {}).holdings))));
  return out;
}

// companionPage is a companion file's own page (holdings/<sub>): its
// file (the picker), its format and its records; Re-read in the footer.
function companionPage(cp, o) {
  const rows = [actRow("File", cp.about, cp.file ? basename(cp.file) : "None", () => o.chooseCompanion(cp.record, cp.rel || ""), { id: "companion-file", title: cp.file || null }),
    cp.layout ? rowTo("Format", "How its columns are read", basename(cp.layout), "#/assets/formats/edit?layout=" + enc(cp.layout), { id: "companion-format" }) : null,
    cp.file ? h("div", { class: "row", id: "companion-records" }, lbl("Records"), h("span", { class: "val", text: cp.exists ? plural(cp.records || 0, "record", "records") : "—" })) : null,
    // A cash flows file: the scenarios it holds paths for, and the
    // holdings with one set only.
    cp.record === "external_cashflows" && cp.file && cp.exists ? h("div", { class: "row", id: "companion-scenarios" }, lbl("Scenarios found", plural(cp.holdings || 0, "holding", "holdings") + " with flows"),
      h("span", { class: "val", text: cp.scenarios ? plural(cp.scenarios, "scenario", "scenarios") + (cp.one_set ? ` · ${plural(cp.one_set, "holding", "holdings")} with one set only` : "") : "One set for every scenario" })) : null];
  const out = [group("", rows)];
  if (cp.file && !cp.exists) out.push(fileNote(`${basename(cp.file)} can't be found.`));
  else if (cp.error) out.push(h("p", { class: "muted small", id: "companion-error", text: cp.error }));
  return out;
}

pages.register("asset", async ({ args, shown }) => {
  const name = args[0];
  const main = shell.main();
  fill(main, h("p", { class: "muted", text: "Opening…" }));
  const [m, list, cats] = await Promise.all([model(), api.portfolios(), api.layoutCatalogs().catch(() => ({ catalogs: [] }))]);
  if (!shown()) return;
  const c = allClasses(list).find((x) => x.name === name);
  if (!c) { fill(main, h("p", { class: "muted" }, `The model has no asset class ${name}. `, h("a", { href: "#/assets/classes", text: "Asset classes and assumptions" }))); return; }
  const p = list.portfolios.find((x) => x.name === c.portfolio);
  const layout = (m.schema.class_layouts || {})[c.type];
  if (!layout) { fill(main, h("p", { class: "muted", text: `${name}'s class type is not known: give it a type in the model.` })); return; }
  const typeLabel = c.type_label || c.type;
  const href = (sec, sub) => classHref(name, sec, sub);
  const q0 = new URLSearchParams(location.hash.split("?")[1] || "");
  // Holdings' own sub-pages: a companion file's (holdings/<sub>).
  const hooks = { first: "holdings", ownSub: (sec, a) => (sec.id === "holdings" && COMPANION_SUB.test(a[2] || "") ? a[2] : null) };
  let at = resolveSection(layout, args, q0, hooks);
  if (args[1] !== at.section || (args[2] || "") !== at.sub) shell.replaceRoute(href(at.section, at.sub) + keptQuery(q0));
  let page = null, form = null;
  const searching = () => !!(page && page.search && page.search.query);
  const companionAt = (a) => (a.section === "holdings" && a.sub ? ((holdings.link.summary() || {}).companions || []).find((x) => x.sub === a.sub) || null : null);
  const frameFor = (a) => sectionFrame(layout, a, { name, home: "holdings", href, itemName: () => "",
    ownTitle: (x) => (x.section === "holdings" && COMPANION_SUB.test(x.sub) ? (companionAt(x) || {}).label || "Companion file" : null) });
  const reframe = () => {
    if (!page || !page.frame) return;
    const fr = searching() ? { crumbs: [{ label: name, href: href(at.section, at.sub) }, { label: "Search results" }], title: "Search results", back: null } : frameFor(at);
    page.frame.set(fr.crumbs, fr.title, fr.back);
  };
  const index = () => sectionIndex(layout, { href, searching, at: () => at });
  // footFor puts Re-read file in the footer on Holdings and a companion's page.
  const footFor = () => footButton(page, at.section === "holdings", "Re-read file", reread, "reread-file");
  const { go, show } = sectionNav({ href, resolve: (parts, q) => resolveSection(layout, parts, q, hooks), at: () => at, setAt: (x) => { at = x; }, page: () => page, frameFor, after: () => footFor(),
    // Leaving a table page with its changes asks first (TB2b).
    before: async (next) => {
      if (next.section !== at.section || next.sub !== at.sub) {
        if (!(await leaveTablePage())) { shell.replaceRoute(href(at.section, at.sub)); return false; }
        holdings.clearDraft();
      }
      return true;
    } });
  const unroute = setFieldRouter(async (key) => {
    const pl = placeOf(layout, "field-" + key);
    if (pl) await show(pl.section, pl.sub);
  });
  // The holdings file and format (the page's link), read before the form
  // is drawn and again after each write; the Holdings page, a companion's
  // page and the read-backs (and Classification's attributes) drawn
  // again on each read.
  const cat = ((cats.catalogs || []).find((x) => x.record === (m.schema.class_types.find((t) => t.id === c.type) || {}).record) || {}).fields || [];
  const hosts = { holdings: h("div", { class: "policies", id: "holdings-page" }), companion: h("div", { class: "policies", id: "companion-page" }),
    balances: h("div", { id: "balances-foot" }), classification: h("div", { id: "classification-foot" }), note: h("div", { id: "class-note" }) };
  let readAt = null;
  const portfolioRatings = "#/portfolio/" + enc(c.portfolio) + "/ratings";
  const holdings = holdingsLink(c, cat, () => { readAt = new Date(); draw(); if (form) form.redraw(); }, draw, portfolioRatings, m.schema);
  // attach is a file picked for the class (its holdings file, or a
  // companion of record at the file at it replaces), saving the page's
  // changes first: a class or companion that has a format keeps it (only
  // the file changes); one with none gets its columns matched by header
  // and its format written.
  const attach = async (title, req, done) => {
    if (shell.unsaved && page && !(await page.save(false))) return;
    const f = await pickFile({ start: m.dir + "/", title });
    if (!f) return;
    const r = await api.changeAssetClasses({ ...req, name, file: f });
    if (!r.ok) { shell.banner("bad", "Not attached:", r.errors); return; }
    shell.changed();
    toast(r.kept ? `${name} reads ${basename(f)}` : `${name} reads ${basename(f)}: ${Object.keys(r.matched || {}).length} fields matched`);
    await done();
  };
  const chooseFile = () => attach("Holdings file for " + name, { action: "attach" }, async () => window.dispatchEvent(new HashChangeEvent("hashchange")));
  const chooseCompanion = (record, at0) => attach("Companion file for " + name, { action: "attach_companion", record, at: at0 }, async () => { await holdings.load(); reframe(); });
  const reread = async () => {
    await holdings.load();
    const cp = companionAt(at);
    toast("Read " + basename(cp ? cp.file || "" : (holdings.link.summary() || {}).inforce || c.file));
  };
  const ctx = { inforce: holdings.link };
  const pageOpts = () => ({ s: holdings.draftSummary(), layout, link: holdings.link, mapIdentity: holdings.mapIdentity, readAt, href, choose: chooseFile, chooseCompanion, form });
  // drawCompanion draws the route's companion page (the route moves within
  // the page: drawn when shown).
  const drawCompanion = () => {
    const cp = companionAt(at);
    return fill(hosts.companion, cp ? companionPage(cp, pageOpts()) : h("p", { class: "muted", text: "This class has no such file." }));
  };
  function draw() {
    const s = holdings.link.summary();
    fill(hosts.holdings, holdingsPage(pageOpts()));
    drawCompanion();
    fill(hosts.balances, s ? group("Read-back", readback(...words((s.words || {}).balances))) : null);
    // Classification: the format's declared attributes, one source field
    // each under Attributes, then the read-back.
    const attrs = ((s && s.attr_names) || []).map((a) => mappedRow({ key: a, name: a, attribute: true, onMapped: () => {} }, ctx));
    fill(hosts.classification, group("Attributes", attrs), s ? group("Read-back", readback(...words((s.words || {}).classification))) : null);
    // The page's one note: a structured class's tranches rated below A (AM3d's
    // yellow line), on every section of the class.
    fill(hosts.note, s && s.yellow_text ? yellowNote(s.yellow_text) : null);
  }
  // yellowNote is the yellow line's note, with the way to externally
  // projected cash flows: New asset class preset to External cash flows.
  const yellowNote = (text) => {
    const el = note("warn", text + ". ",
      h("a", { href: "#", "data-yellow-external": "", text: "Set up an external cash flows class", onclick: async (e) => {
        e.preventDefault();
        newAssetClass(await model(), await api.portfolios(), { portfolio: c.portfolio, type: "external" });
      } }));
    el.dataset.yellowLine = name;
    return el;
  };
  await holdings.load();
  if (!shown()) { unroute(); return; }
  // The class's assumptions file: its own, else one Save writes and the
  // class then names.
  let own = !!c.assumptions;
  const path = own ? c.assumptions : resolvePath(m.dir, "assets/" + name.replace(/[^A-Za-z0-9_-]/g, "_") + "_assumptions.yaml");
  const schema = await api.schema();
  if (!shown()) { unroute(); return; }
  page = await openDocument({
    kind: "asset_class", path, name, layout, self: name, summary: holdings.rules, holdingsLayouts: p.layouts, assetClass: name,
    // The portfolio's default method on Credit, read only, to its page.
    elsewhere: (key) => (key === "defaults.method" ? { text: METHOD_WORDS[(holdings.link.summary() || {}).method] || "Not set", href: portfolioRatings } : null),
    crumbs: [{ label: name + " · " + typeLabel }], back: { href: "#/assets/classes", label: "Back to asset classes" },
    frame: frameFor(at), section: at.section, sub: at.sub, subHref: (sec, sub) => href(sec, sub), sectionHref: (sec) => href(sec),
    sectionBody: (sec) => (sec === "holdings" ? (at.sub ? drawCompanion() : hosts.holdings) : null),
    ownsSection: (sec) => sec === "holdings",
    top: () => hosts.note,
    sectionFoot: (sec) => (sec === "balances" || sec === "classification" ? hosts[sec] : null),
    rail: index, railProduct: { name, type: typeLabel },
    inforce: holdings.link, retitle: () => reframe(), onSearched: () => reframe(), onChange: () => { if (page) page.drawRail(); },
    saveDraft: holdings.saveDraft,
    hasDrafts: holdings.hasDraft,
    attach: async () => {
      if (own) return true;
      const r = await api.changeAssetClasses({ action: "set_assumptions", name, assumptions: path });
      if (!r.ok) shell.banner("bad", "Saved, but the class does not name the file yet:", r.errors);
      else { own = true; shell.changed(); }
      return r.ok;
    },
    actions: () => [whileRunning(button("Remove", async () => {
      if (await removeClass(c.portfolio, name, c.file)) { shell.setDirty(false); location.hash = "#/assets/classes"; }
    }, "small", { id: "remove-class" }))],
  });
  if (!shown()) { unroute(); return; }
  form = page.form;
  draw();
  page.drawRail();
  footFor();
  const leave = page.leave;
  const base = classHref(name);
  return { ...page, go, leave: () => { unroute(); leave(); },
    within: (hash) => hash.split("?")[0] === base || hash.split("?")[0].startsWith(base + "/") };
});

// OLD_PORTFOLIO_SECTIONS are the portfolio page's sections that moved to
// the classes (AC2a), and the class page's sections that now hold them,
// in the order looked for.
const OLD_PORTFOLIO_SECTIONS = { prepayment: ["prepayments", "principal"], expenses: ["expenses"], external: ["holdings"] };

// An old route to a portfolio section that moved to the classes goes to
// that section of the portfolio's first class that has it (an external
// class for External assets), else to the portfolio's Classes.
addRedirect(async (path) => {
  const mt = /^portfolio\/([^/]+)\/([^/]+)$/.exec(path);
  if (!mt || !OLD_PORTFOLIO_SECTIONS[mt[2]]) return null;
  const name = decodeURIComponent(mt[1]);
  const [list, schema] = await Promise.all([api.portfolios(true).catch(() => null), api.schema()]);
  const p = list && list.portfolios.find((x) => x.name === name);
  if (!p) return null;
  const want = OLD_PORTFOLIO_SECTIONS[mt[2]];
  for (const id of want) {
    const c = (p.classes || []).find((x) => (mt[2] !== "external" || x.type === "external") && (((schema.class_layouts || {})[x.type] || {}).sections || []).some((s) => s.id === id));
    if (c) return "asset/" + enc(c.name) + "/" + id;
  }
  return "portfolio/" + enc(name) + "/classes";
});
