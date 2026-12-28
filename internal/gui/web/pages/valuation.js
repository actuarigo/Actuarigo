// pages/valuation.js: a valuation's page (VP1), #/valuation/<name>[/<section>
// [/<sub>]], on the asset class page's frame: the rail (the valuation's
// name, "<basis> valuation · close <date>", Results, a divider, the
// sections), the crumb, grouped rows, Save and Reset, the basis's note
// above the first group. Each section is drawn from the server's placement
// table alone (GET /api/valuation, valuation.go): its groups, rows, labels,
// small print, units and blank meanings, the current close's date in a
// per-close group's heading. A row is the standard field (ui.js field on a
// kit page); a row per block or per entity the kit's control table with
// control cells. Save sends the changed inputs (POST /api/valuation); the
// server writes each into the file it belongs to. The page computes
// nothing.
//
// VP2c: a section's subpages (#/valuation/<name>/<section>/<sub>: Assets ›
// Default and downgrade costs, Reinvestment › Reinvestment strategy), each
// reached from a row of its own whose words on the right are the server's;
// a row's line of the basis's text beneath it; a row drawn only while
// another input holds one of some values (show_when), or read only while
// one is blank (needs); a table row's table page (#/valuation/<name>/
// <section>/table:<key>: the standard table page, openTablePage, on the
// valuation's rules file); "Copy from another valuation…" in the footer of
// Assets and Reinvestment (POST /api/valuation/copy).

// VP2d: a section's line under its title (the server's subtitle); a row's
// line of the basis's text beneath it (r.note); a row drawn only while
// another input holds one of some values (show_when); the nine scenarios'
// two-way choice and the scenario file (the model's scenario import,
// scenariosheet.js chooseScenarioFile, its words the server's); a curve,
// the standard table field on a declared shape (r.table_shape), whose
// table page (#/valuation/<name>/<section>/table:<key>) is the standard
// table page (tablepage.js, the "table_page" editor) drawn in this page
// and saved by its Save: the table first, then the inputs; a read-only
// row pointing to where an input is set (kit.js linkRow).

// VP3b: Results, the current close's result as its last run left it, all
// of it the server's (valuation_results.go): the line under the title
// (the valuation date, when it ran, its status); never run, running or a
// last run not finished one sentence; else what was not calculated as
// lines of the page's one note (kit.js requirementsNote, each reason
// linking to its section), the technical provisions (kit.js amountsTable),
// each scenario-based block's scenarios chosen by block (kit.js
// scenarioTable) with what its solve left out, and the run's other lines
// under "This run". Its footer New close… and Run. Nothing is added up
// here.

// CL1a: under Results' title, the strip of the valuation's closes (kit.js
// timeline, the server's cells: date, state in words, total); a click on a
// cell chooses that close (kept in the route, ?close=<date>, so Back
// returns to it) and Results below shows it, read again from the server.
// The foot follows the chosen close: New close… and Run for the current
// close, Sign off…, Check and Re-open… where the server offers them, or the
// server's one sentence in their place. Sign off… and Re-open… are the
// kit's dialog in the server's words; Check runs in the run panel and its
// outcome is the server's line under the strip. While the current close
// is signed off, each input section has the server's line at its head and
// the close's dated values (a group the server marks read only) are shown,
// not edited.

// CL1b: the Analysis of change (#/valuation/<name>/change[?close=<date>]),
// under Results in the rail: the same strip, choosing the close it shows
// against the close before it; the server's line under the title; the
// basis's note; the steps' table for the entity's total or one block (the
// chooser), or the server's one sentence when there is nothing to show
// (changeEl). Nothing is added up here.

// IP2a: Results of a shape of its own (the server's results.shape: a
// roll-forward) drawn by the function registered for it
// (valuation_kinds.js resultsKind). What it shows within the close (its
// view: the route's query beside ?close=, the server's words for a choice)
// is part of the address as the close is: a pick is a new entry in the
// history, and choosing another close keeps it.

// CL1d: what changed since the last close. On the Analysis of change, each
// step's line opens the inputs that differ between the two closes which
// that step swaps (the server's list, or its one sentence), the inputs no
// step swaps under the table's last line; on Results, What changed opens
// the whole list (changedEl). Each input opens its rows: a setting's
// label and its value at each close, or a data file's rows, size and
// shape (inputsList). All of it the server's.


import { api } from "../api.js";
import { pages, shell } from "../shell.js";
import { h, fill, field, switchInput, segmented, modal, toast, resolvePath, dirname } from "../ui.js";
import { typedName } from "../dom.js";
import { kgroup, krows, row, mutedRow, linkRow, note, controlTable, textCell, dropdown, blankShort, sourceField, fileNote, formula, tablePages, TABLE_SUB, requirementsNote, scenarioTable, amountsTable, timeline } from "../kit.js";
import { editor } from "../form.js";
import { leaveTablePage } from "../tablepage.js";
import { chooseScenarioFile } from "../scenariosheet.js";
import { searcher } from "../search.js";
import { resolveSection, sectionFrame, sectionIndex, sectionNav, footButton } from "./sectioned.js";
import { openTablePage } from "./doc.js";
import { freshDot } from "./homemenu.js";
import { TONES, runValuation, runButton } from "./valuations_home.js";
import { rowKinds, resultsKinds } from "./valuation_kinds.js";
import { statementGroups } from "./valuation_results.js";
import { closePageOf } from "./valuation_closepages.js";
// The row kinds drawn in files of their own (valuation_kinds.js): one line
// each.
import "./valuation_line.js";
import "./valuation_covered.js";
import "./valuation_groups.js";
import "./valuation_dated.js";
import "./valuation_liabilities.js";
import "./valuation_assets.js";
// The shapes of Results drawn in files of their own (valuation_kinds.js
// resultsKind): one line each.
import "./valuation_rollforward.js";
// The sections under Results drawn in files of their own
// (valuation_closepages.js): one line each.
import "./valuation_cohorts.js";
import "./valuation_disclosures.js";
import "./valuation_file.js";
import "./valuation_choicemenu.js";
import "./valuation_choicetable.js";
import "./valuation_savefile.js";
import "./valuation_amounts.js";
import "./valuation_members.js";

const enc = encodeURIComponent;

// inPageTable says whether a row is a table drawn and edited within the
// valuation's page and saved by its Save: a curve's (VP2d), or another
// the server marks so (r.in_page: a table of the close, UP2d).
const inPageTable = (r) => r.kind === "table" && (r.table_shape === "curve" || !!r.in_page);
// curveTablePage says whether a section's sub (table:<key>) is such a
// table's page (inPageTable), not a rules table's (VP2c: openTablePage, a
// page of its own).
const curveTablePage = (data, sub) => TABLE_SUB.test(sub || "") && data.sections.some((s) => s.groups.some((g) => g.rows.some((r) => inPageTable(r) && r.input.replace(/^[a-z_]+:/, "") === sub.slice(6))));
export const valuationHref = (name, sec, sub) => "#/valuation/" + enc(name) + (sec ? "/" + enc(sec) : "") + (sub ? "/" + (TABLE_SUB.test(sub) ? sub : enc(sub)) : "");

// tableKey is a table row's key as its table page names it (its input
// without "<in>:").
const tableKey = (input) => input.replace(/^[a-z_]+:/, "");

// defOf is a row as the standard field's definition (ui.js field).
const defOf = (r) => ({
  key: r.kind === "table" ? tableKey(r.input) : r.input, name: r.label, label: r.label, unit: r.unit || "", unit_tab: r.unit || undefined, blank: r.blank || "",
  kind: r.kind === "rate" || r.kind === "number" ? "number" : r.kind === "table" ? "path" : r.kind,
  rate: r.kind === "rate", table_file: r.kind === "table", table_shape: r.table_shape || "", toggle: r.kind === "bool", options: r.options || [],
});

// cellText is a member's value as a text cell shows it.
const cellText = (v) => (v === null || v === undefined ? "" : String(v));

// The sections whose footer offers "Copy from another valuation…" (D23).
const COPY_SECTIONS = ["assets", "reinvestment"];

pages.register("valuation", async ({ args, shown }) => {
  const name = args[0] || "";
  const main = shell.main();
  fill(main, h("p", { class: "muted", text: "Opening…" }));
  let data;
  // asked is the close the page read Results for (the route's ?close=,
  // "" for the current close).
  const routeQuery = () => new URLSearchParams(location.hash.split("?")[1] || "");
  let asked = routeQuery().get("close") || "";
  // (IP2a) view is Results' choice within the close, as the route's query
  // holds it (all but ?close= and the landing's own words).
  const viewOf = (q) => { const k = new URLSearchParams(q || ""); for (const x of ["close", "new_close", "field", "q"]) k.delete(x); return k.toString(); };
  let view = viewOf(location.hash.split("?")[1]);
  try {
    data = await api.valuation(name, asked, view);
  } catch (e) {
    if (!shown()) return;
    // An unknown name: the kit's plain "not found", with a way Home. Any
    // other failure is a file that cannot be read, named in the server's
    // words (the one red, kit.js fileNote).
    if (e.status === 404) fill(main, h("p", { class: "muted", "data-not-found": "" }, `The model has no valuation ${name}. `, h("a", { href: "#/", text: "Home" })));
    else fill(main, fileNote(e.message || String(e)));
    return;
  }
  if (!shown()) return;
  const href = (sec, sub) => valuationHref(name, sec, sub);
  // (CL1b) The rail's divider above the section the server marks (the
  // first of the inputs, under Results and the Analysis of change).
  // (IP2b) A section under another (s.under: Cohorts under Results)
  // indented beneath it.
  const railSections = (at) => data.sections.map((s) => ({ id: s.id, label: s.title, href: href(s.id), active: s.id === at, rule: !!s.rule, sub: !!s.under }));

  // A table row's table page: the standard table page (VP1b's
  // openTablePage) on the document the row's table is named in, in the
  // valuation's rail: the valuation's SBA asset rules file, or, for a key
  // of the valuation file's own block (block:, UP2b), the valuation's own
  // file. (A curve's table page is drawn in this page: curveTablePage.)
  if (args[2] && TABLE_SUB.test(args[2]) && !curveTablePage(data, args[2])) {
    const key = args[2].slice(6);
    const sec = data.sections.find((s) => s.id === args[1]) || data.sections[0];
    // The row, on the section's page or one of its subpages.
    const inSub = (sec.subs || []).find((x) => x.groups.some((g) => g.rows.some((y) => tableKey(y.input) === key))) || null;
    const r = (inSub ? inSub.groups : sec.groups).flatMap((g) => g.rows).find((x) => tableKey(x.input) === key);
    const subOf = inSub ? { value: inSub.id, label: inSub.title } : null;
    const backHref = href(sec.id, subOf ? subOf.value : "");
    const backLabel = subOf ? subOf.label : sec.title;
    const own = !!r && r.input.startsWith("block:");
    // A row on Default whose blank is a shipped table (the cost tables):
    // the basis's own rules' table, read only, its source in the read-back.
    const shipped = (r && !own && (r.value === null || r.value === undefined) && r.table_shape === "cost") ? data.base_rules_file : "";
    const doc = own ? { kind: "valuation", path: data.file } : { kind: "asset_overlay", path: shipped || data.rules_file };
    if (!r || !doc.path) { location.hash = backHref; return; }
    tablePages.href = (k, q) => href(sec.id, "table:" + k) + (q || "");
    tablePages.separate = true;
    return openTablePage({ kind: doc.kind, path: doc.path, readOnly: !!shipped, key, href: (sub) => href(sec.id, sub), name: data.label, title: r.label,
      above: data.note ? note("warn", data.note) : null,
      crumbs: [{ label: data.label, href: href(data.first) }, { label: sec.title, href: href(sec.id) }, ...(subOf ? [{ label: subOf.label, href: backHref }] : [])],
      back: { href: backHref, label: "‹ Back to " + backLabel }, rail: () => railSections(sec.id), railProduct: { name: data.label, type: data.subtitle } });
  }

  // edits: the changed inputs since the last save, by input; members by
  // input and member.
  let edits = { values: {}, members: {} };
  const changed = () => Object.keys(edits.values).length + Object.keys(edits.members).length > 0;
  // A section's subpages are its layout's blocks with a sub (sectioned.js
  // routes and titles them).
  const layoutOf = () => ({ sections: data.sections.map((s) => ({ id: s.id, title: s.title, blocks: (s.subs || []).map((x) => ({ sub: x.id, title: x.title })) })) });
  let layout = layoutOf();
  const hooks = () => ({ first: data.first });
  const q0 = new URLSearchParams(location.hash.split("?")[1] || "");
  let at = resolveSection(layout, args, q0, hooks());
  if (args[1] !== at.section || (args[2] || "") !== at.sub) shell.replaceRoute(href(at.section, at.sub));

  const search = searcher({ features: [] });
  const searching = () => !!search.query;
  // A table page's title: its row's label.
  const tableRow = (key) => { for (const s of data.sections) for (const g of s.groups) for (const r of g.rows) if (inPageTable(r) && tableKey(r.input) === key) return r; return null; };
  // (IP2b) A section under another: that section in the crumb before it.
  const frameFor = (a) => {
    const fr = sectionFrame(layout, a, { name: data.label, home: data.first, href, itemName: () => "", tableTitle: (key) => (tableRow(key) || {}).label || "" });
    const sec = data.sections.find((s) => s.id === a.section);
    const parent = sec && sec.under && data.sections.find((s) => s.id === sec.under);
    if (parent) fr.crumbs.splice(1, 0, { label: parent.title, href: href(parent.id) });
    return fr;
  };
  const frame = shell.frame(frameFor(at));
  fill(main, frame.el);
  const body = h("div", { class: "kpage", id: "valuation-page", "data-valuation": name });
  frame.body.append(body);
  // A table row's drawer opens its table page in this page (Edit: the
  // table the field names; New table…), saved by the page's Save.
  tablePages.href = (k, q) => href(at.section, "table:" + k) + (q || "");
  tablePages.separate = true;
  // The open table page's save hooks (its CSV written before the inputs)
  // and whether its grid was changed.
  const tableHooks = new Set();
  let tableDirty = false;
  const dropTable = () => { tableHooks.clear(); tableDirty = false; };

  // The rows' values: an edit, else the saved one.
  const valueOf = (r) => (r.input in edits.values ? edits.values[r.input] : r.value);
  const memberOf = (r, m) => {
    const e = edits.members[r.input];
    return e && m.name in e ? e[m.name] : m.value;
  };
  const edit = (input, v) => { edits.values[input] = v; shell.setDirty(true); };
  const editMember = (input, m, v) => { (edits.members[input] ||= {})[m] = v; shell.setDirty(true); };
  // current is another input's value as a condition reads it ("" blank).
  // groupsIn are a section's groups and its subpages'.
  const groupsIn = (s) => [...s.groups, ...(s.subs || []).flatMap((x) => x.groups)];
  const rowOf = (input) => { for (const s of data.sections) for (const g of groupsIn(s)) for (const r of g.rows) if (r.input === input) return r; return null; };
  const current = (input) => { const r = rowOf(input); const v = r ? valueOf(r) : null; return v === null || v === undefined ? "" : String(v); };
  const applies = (r) => !r.show_when || r.show_when.values.includes(current(r.show_when.input));
  const need = (r) => (r.needs || []).find((n) => (n.values ? !n.values.includes(current(n.input)) : current(n.input) === ""));
  // noteOf is the row's line beneath: by its own value where it has one
  // per value (the cost method's), else its one line.
  const noteOf = (r) => (r.notes ? r.notes[current(r.input)] ?? r.notes[""] : r.note);
  const W = (k, ...xs) => xs.reduce((t, x) => t.replace(/%[sd]/, String(x)), (data.words || {})[k] || "");

  // entitiesTable: the model's legal entities, each with its tick ("In
  // <valuation>" beside it for one another valuation on the basis
  // values: ticking it moves it here, P5), and under each ticked entity
  // its blocks, read only, each leading to Structure › Entities. With none
  // declared, the one implied entity with the model's products.
  const entitiesTable = (r) => {
    const covered = () => (r.input in edits.values ? edits.values[r.input] : r.members.filter((m) => m.covered).map((m) => m.name));
    const rows = [];
    for (const m of r.members) {
      const on = covered().includes(m.name);
      rows.push({ key: m.name, cells: [m.label, m.count || "", h("span", { class: "covered" }, m.small ? h("small", { class: "muted", "data-held": "", text: m.small }) : null,
        switchInput("Covered: " + m.label, on, (tick) => {
          const next = covered().filter((x) => x !== m.name);
          if (tick) next.push(m.name);
          edit(r.input, r.members.map((x) => x.name).filter((x) => next.includes(x)));
          draw();
        }))] });
      if (on) for (const b of m.blocks || []) rows.push({ key: m.name + "/" + b.name, readOnly: true, href: b.href, cells: [b.name, b.products, null], small: [b.kind, null, null] });
    }
    return h("div", { class: "entities" }, controlTable({ name: r.input, columns: [{ label: "Legal entity" }, { label: "Products" }, { label: "Covered", align: "right" }], rows }),
      r.foot ? h("p", { class: "muted small", "data-foot": "" }, r.foot + " ", h("a", { href: r.foot_href, text: r.foot_link })) : null);
  };

  // memberCell is a member's control: a choice the kit's two-way choice
  // (a blank the file's default, shown as its unselected default; the
  // blank's meaning beneath when there is none), anything else the
  // standard cell with the blank's meaning grayed in it.
  const memberCell = (r, m) => {
    const v = memberOf(r, m);
    const label = r.label + ": " + m.label;
    if (r.kind !== "choice") return { cell: textCell(label, cellText(v), (x) => editMember(r.input, m.name, x === "" ? null : x), { placeholder: blankShort(m.blank) }) };
    const blank = v === null || v === undefined || v === "";
    const dflt = blank && m.default !== undefined && m.default !== null ? String(m.default) : null;
    const opts = (r.options || []).map((o) => ({ value: o.value, label: o.label, attrs: o.value === dflt ? { "data-blank-default": "", title: "Blank: " + m.blank } : {} }));
    return { cell: segmented(label, opts, blank ? undefined : String(v), (x) => editMember(r.input, m.name, x)), small: blank && dflt === null ? "Blank: " + m.blank : null };
  };

  // (IP2d) memberCells are a column's cells for a member where the column
  // gives its cell kind (c.cell: a tick, a dropdown, a number; a cell for
  // each of its parts, c.parts, typing in one clearing the other): a
  // blank shows what it runs as (m.default, its words m.blank) as the kit
  // shows an inherited value; a member's fixed words (m.fixed) in place of
  // its control; a cell quiet, its value (else its blank) in words, while
  // another column's value for the member (cols: the table's columns) is
  // none of c.cell_when's values. A column another reads draws the page
  // again when changed.
  const isBlankValue = (x) => x === null || x === undefined || x === "";
  const memberCells = (c, m, cols) => {
    const runsAs = (col) => { const cm = (col.members || []).find((x) => x.name === m.name) || m; const x = memberOf(col, cm); return isBlankValue(x) ? cm.default : x; };
    const w = c.cell_when;
    const other = w && cols.find((x) => x.input === w.input);
    const parts = c.parts || [null];
    const label = c.label + ": " + m.label;
    const own = memberOf(c, m);
    if (m.fixed) return parts.map(() => ({ cell: h("span", { "data-fixed": "", text: m.fixed }) }));
    if (other && !w.values.includes(cellText(runsAs(other)))) {
      const words = (x) => (c.options || []).find((o) => o.value === cellText(x))?.label ?? cellText(x);
      return parts.map((p) => ({ cell: h("span", { class: "muted", "data-quiet": "", text: p ? cellText(own && own[p.value]) : isBlankValue(own) ? m.blank || "" : words(own) }) }));
    }
    const read = cols.some((x) => x.cell_when && x.cell_when.input === c.input);
    const set = (x, again) => { editMember(c.input, m.name, x); if (again || read) draw(); };
    if (c.parts) {
      return c.parts.map((p) => ({ cell: textCell(label + " · " + p.label, cellText(own && typeof own === "object" ? own[p.value] : undefined),
        (x) => set(x === "" ? null : { [p.value]: x }, true), { placeholder: m.blank || "" }) }));
    }
    if (c.cell === "bool") {
      const on = isBlankValue(own) ? m.default : own;
      return [{ cell: switchInput(label, on === true || on === "true", (x) => set(x)) }];
    }
    if (c.cell === "choice") {
      const sel = dropdown(label, (c.options || []).map((o) => [o.value, o.label]), isBlankValue(own) ? cellText(m.default) : String(own), (x) => set(x));
      if (isBlankValue(own)) sel.classList.add("blank");
      return [{ cell: sel }];
    }
    return [{ cell: textCell(label, cellText(own), (x) => set(x === "" ? null : x), { placeholder: m.blank || "" }) }];
  };

  // membersTable: a row per block or entity, with the kit's control cells;
  // rows joined (r.joined) are one table, a column each.
  // (IP2d: a row per member of r.member_head's heading, a product too; a
  // column giving its cell kind drawn by memberCells.)
  const membersTable = (r, joined) => {
    const cols = joined || [r];
    const align = (c) => (c.cell ? (c.cell === "rate" || c.cell === "number" ? "right" : null) : c.kind === "choice" ? null : "right");
    return controlTable({ name: cols.map((c) => c.input).join(" "),
      columns: [{ label: r.member_head || (r.per === "entity" ? "Legal entity" : "Block") },
        ...cols.flatMap((c) => (c.parts ? c.parts.map((p) => ({ label: p.label, align: "right" })) : [{ label: joined ? c.label : c.column || c.label, align: align(c) }]))],
      rows: (r.members || []).map((m) => {
        const cells = cols.flatMap((c) => { const cm = (c.members || []).find((x) => x.name === m.name) || m; return c.cell ? memberCells(c, cm, cols) : [memberCell(c, cm)]; });
        return { key: m.name, cells: [m.label, ...cells.map((x) => x.cell)], small: [m.small || null, ...cells.map((x) => x.small ?? null)] };
      }) });
  };

  // fileSaid: a scenario file picked and not saved yet, in the server's
  // words ({name, small, error}), by input.
  const fileSaid = {};

  // scenariosRow is the nine scenarios' source: the kit's two-way choice;
  // its line (the server's) while they are built.
  const scenariosRow = (r) => {
    const v = valueOf(r) ?? r.blank_value ?? "";
    const el = row(r.label, segmented(r.label, (r.options || []).map((o) => [o.value, o.label]), v, (x) => { edit(r.input, x); draw(); }, { idPrefix: "vp-scenarios" }), { note: r.small || null, key: r.input });
    return v === r.blank_value && r.note ? [el, formula(r.note)] : el;
  };

  // scenarioFileRow is the scenario file: its name on the right (the
  // server's), what it holds beneath its label; choosing one is the
  // model's scenario import (SCN_1's picker and sheet). A row kind of its
  // own (valuation_kinds.js) may give how: choose(start, el), its own
  // choice ({path}, a path "" for none, with said its words; {message};
  // undefined), in place of the import.
  // (IP2d) how may also give key, the row's own name for its file picked
  // (a legal entity's row: input@entity), and value() and set(path), its
  // value and its edit, in place of the row's input's.
  const scenarioFileRow = (r, how = {}) => {
    const key = how.key || r.input;
    const said = fileSaid[key] || { name: r.value_name || "", small: r.small || "", error: r.error || "" };
    // (No file named: the row's small print is its blank's words.)
    const blankSmall = r.value ? "" : r.small || "";
    const el = linkRow({ label: r.label, small: said.small || (said.name ? "" : blankSmall), state: said.name || W("choose_file"), href: "#", name: r.input });
    el.dataset.row = r.input;
    el.addEventListener("click", async (e) => {
      e.preventDefault();
      const v = how.value ? how.value() : valueOf(r);
      const got = await (how.choose ? how.choose(v ? dirname(v) : data.dir, el) : chooseScenarioFile("interest", v ? dirname(v) : data.dir));
      if (!got) return;
      if (got.message) { fileSaid[key] = { name: "", small: "", error: got.message }; draw(); return; }
      if (how.set) how.set(got.path || null);
      else edit(r.input, got.path || null);
      fileSaid[key] = got.said || await api.valuationScenarioFile(name, got.path).catch((x) => ({ name: "", small: "", error: String(x.message || x) }));
      draw();
    });
    redLine(el, said.error || fileRefused(r.input), r.input);
    return [el, r.note ? formula(r.note) : null];
  };

  // fileRefused is what the last save refused for a row as a file that
  // cannot be found or read ("" for none).
  const fileRefused = (input) => (refusedNow.find((x) => x.file && x.input === input) || {}).text || "";
  // redLine puts a row's one red line, a file that cannot be found or
  // read (the server's words), under its label: the page's one red
  // (data-file-error), not a note of its own; the same words once a page
  // (the close's curves file refusing each input it holds: on the first).
  const redSaid = new Set();
  const redLine = (el, text, input) => {
    if (!text || redSaid.has(text)) return;
    redSaid.add(text);
    const lbl = el.querySelector(".lbl");
    if (lbl) lbl.append(h("small", { class: "errtext", role: "alert", "data-file-error": "", "data-red-line": input, text }));
  };

  // curveRow is a curve: the standard table field on its declared shape,
  // shown by the table's name (#risk_free), the drawer in the close's
  // curve tables' folder (or the table's own); a saved table's chevron to
  // its table page.
  // (A curve given by its rates in the curves file: its value is its place
  // there, r.inline; its tables are picked in the close's folder.)
  const inlineNow = (r) => r.inline && valueOf(r) === r.value;
  const curveDir = (r) => { const v = valueOf(r); return v && !inlineNow(r) ? dirname(v) : data.curves_dir || data.dir; };
  const curveRow = (r) => {
    const v = valueOf(r);
    const dir = curveDir(r);
    const key = tableKey(r.input);
    const ctx = { kit: true, dir, named: true, pageHref: v ? href(at.section, "table:" + key) : null };
    const ctl = field(defOf(r), v, (x) => { edit(r.input, x === undefined || x === null || x === "" ? null : resolvePath(dir, x)); draw(); }, ctx);
    const el = row(r.label, ctl, { note: r.small || null, key: r.input });
    el.dataset.tableKey = key;
    redLine(el, r.error || fileRefused(r.input), r.input);
    // What the last save made of a change to it (a blank not kept: what
    // the run reads), the server's words, else the basis's line.
    const line = (data.said || {})[r.input] || (r.notes?.[current(r.input)] ?? r.note);
    return [el, line ? formula(line) : null];
  };

  // tablePageEl is a table row's table page: the standard table page
  // (tablepage.js) on the row's value, its Save the page's (the table
  // written first, then the row's value with the other inputs).
  const tablePageEl = (key) => {
    const r = tableRow(key);
    if (!r) return h("p", { class: "muted", text: W("no_table") });
    tableHooks.clear();
    const f = { key, name: r.label, label: r.label, kind: "path", table_shape: r.table_shape, blank: r.blank || "" };
    const dir = curveDir(r);
    // A curve given as rates, or a table outside this close's own folder
    // (carried from an earlier close): its Save writes a new table of this
    // close's and points the curve at it (the answer to question 26).
    const copy = inlineNow(r) || (r.copy_on_save && valueOf(r) === r.value);
    const opened = valueOf(r) ?? null;
    const ctx = { dir, owner: edits, open: () => body.isConnected, values: { get [key]() { return r.input in edits.values ? edits.values[r.input] : opened; } }, docPath: "", tableOnly: true, sourceOnly: copy, sourceWords: copy ? r.source_words || "" : "",
      set: (_f, x) => { edit(r.input, x === undefined || x === null || x === "" ? null : resolvePath(dir, String(x))); },
      form: { fields: [f], redraw: () => draw() }, beforeSave: (fn) => tableHooks.add(fn), dirty: () => { tableDirty = true; shell.setDirty(true); },
      newTable: () => { const p = (data.new_tables || {})[key] || r.new_table; return { abs: p, rel: p }; },
      newTableWords: W("new_table_saved") };
    // A curve's table is checked by the server as a picked table is, before
    // it is written (the same file edited in place reaches no other check);
    // refused, nothing is written, the edits stay and the page's note says
    // why in the row's words.
    if (r.table_shape === "curve") ctx.checkTable = async (abs, header, rows) => {
      const res = await api.valuationCurveCheck(name, r.input, abs, header, rows).catch(() => null);
      if (!res) return false; // the server's reason is in the banner
      if (!res.problem) return true;
      refusedNow = [{ input: r.input, text: res.problem }];
      const n = noteEl();
      if (tableNote && tableNote.isConnected) tableNote.replaceWith(n);
      else body.prepend(n);
      tableNote = n;
      return false;
    };
    const el = editor("table_page")({ sub: "table:" + key, table_of: key, items: [], generic: true }, f, null, ctx);
    // The same grid drawn again, its cells not saved, is back with its hook;
    // a new one adds its own once it is read.
    tableDirty = tableHooks.size > 0;
    return el;
  };

  // ratingsTable: a rating and its annual rate a line (a map in the file),
  // a line added and removed; the whole map is the row's value.
  const ratingsTable = (r) => {
    const v = valueOf(r) || {};
    const lines = Object.keys(v).sort().map((k) => [k, v[k]]);
    const put = () => edit(r.input, Object.fromEntries(lines.filter(([k]) => String(k).trim() !== "").map(([k, x]) => [String(k).trim(), x === "" || x === null ? null : x])));
    const box = h("div", { class: "ratings-box" });
    // A rating another line has is not taken: the map holds one rate each.
    const ratingCell = (ln, i) => {
      const cell = textCell(r.label + ": " + W("rating_n", i + 1), cellText(ln[0]), () => {
        const next = typedName(cell, cellText(ln[0]), lines.filter((x) => x !== ln).map(([k]) => cellText(k)));
        if (next === cellText(ln[0])) return;
        ln[0] = next;
        put();
        cell.replaceWith(ratingCell(ln, i)); // a cell of the new name: typed back, the old one is an edit again
      });
      return cell;
    };
    const drawLines = () => fill(box, controlTable({ name: r.input, columns: [{ label: W("rating") }, { label: r.column, align: "right" }],
      rows: lines.map((ln, i) => ({ key: String(i), cells: [
        ratingCell(ln, i),
        textCell(r.label + ": " + (ln[0] || W("rating_n", i + 1)), cellText(ln[1]), (x) => { ln[1] = x === "" ? null : x; put(); })],
      menu: [{ label: W("remove"), run: () => { lines.splice(i, 1); put(); drawLines(); } }] })),
      add: { label: W("add_rating"), id: "add-rating", run: () => { lines.push(["", null]); drawLines(); box.querySelector("tbody tr:nth-last-child(2) input")?.focus(); } } }));
    drawLines();
    return box;
  };

  // strategyChoice: one choice, each block's own or one of the model's
  // strategies by name, with a link to that strategy's page.
  const strategyChoice = (r) => {
    const v = cellText(valueOf(r));
    const link = r.links && r.links[v] ? h("a", { href: r.links[v], "data-strategy-link": v, text: W("open_strategy", v) }) : null;
    return h("div", { class: "strategy-choice" }, dropdown(r.label, (r.options || []).map((o) => [o.value, o.label]), v, (x) => { edit(r.input, x); draw(); }), link);
  };

  // rowView is what a row kind's drawing function is given (valuation_kinds.js).
  // (IP2d) field(r, value, onPick) is the frame's standard field for a
  // row, drawn as its cell kind (r.cell) where it has one.
  const rowView = (sec) => ({ sec, data, name, href, W, valueOf, edit, memberOf, editMember, current, draw: () => draw(),
    row, formula, withNote: (r, el) => { const line = noteOf(r); return line ? [el, formula(line)] : el; }, membersTable, scenarioFile: scenarioFileRow,
    field: (r, value, onPick) => field(defOf({ ...r, kind: r.cell || r.kind }), value, onPick, { kit: true, dir: data.dir, named: true }) });

  // rowEl is one row of a group (sec its section), with its line beneath.
  const rowEl = (r, sec) => {
    if (!applies(r)) return null;
    const line = inPageTable(r) ? (r.notes?.[current(r.input)] ?? r.note) : noteOf(r);
    const withNote = (el) => (line ? [el, formula(line)] : el);
    // Read only while an input it needs is blank (or holds none of the
    // values it needs): the first such need's words.
    const n = need(r);
    if (n) {
      const el = row(r.label, h("span", { class: "val", "data-needs": n.input, text: n.blank }), { note: r.small || null, key: r.input, dim: true });
      return withNote(el);
    }
    // A kind drawn in a file of its own (valuation_kinds.js).
    const own = rowKinds.get(r.kind);
    if (own) return own(r, rowView(sec));
    // A row whose kind no page draws yet (UP1a): plain and read only, its
    // saved value in the server's words.
    if (r.plain) return withNote(row(r.label, h("span", { class: "val", "data-plain": "", text: r.words || "" }), { note: r.small || null, key: r.member ? r.input + "@" + r.member : r.input, dim: true }));
    if (r.kind === "entities") return row(r.label, entitiesTable(r), { wide: true, key: r.input });
    // A subpage's row: its count, or what it holds in words, on the right,
    // opening it.
    if (r.kind === "sub") return withNote(linkRow({ label: r.label, small: r.small, state: r.value || "", href: href(sec.id, r.sub), name: r.sub }));
    if (r.kind === "scenarios") return scenariosRow(r);
    if (r.kind === "scenario_file") return scenarioFileRow(r);
    if (inPageTable(r)) return curveRow(r);
    // A read-only pointer to where an input is set: its value and the way
    // there.
    if (r.kind === "see") {
      const el = linkRow({ label: r.label, small: r.small, state: String(r.value ?? ""), href: href(r.href), name: r.input });
      el.dataset.row = r.input;
      return el;
    }
    // The best estimate liability's table is its group's only row: the
    // group's heading names it (no label of its own).
    if (r.per && r.kind === "choice") return row(r.label, membersTable(r), { wide: true, key: r.input });
    // A table of the close's values per entity: its group's heading names
    // it; each member's carried words beneath its name; the basis's line
    // beneath the table.
    if (r.per && r.per_close) return withNote(row(r.label, membersTable(r), { wide: true, key: r.input }));
    if (r.per) {
      const el = h("div", { class: "row wide", "data-row": r.input }, h("div", { class: "lbl" }, h("span", { text: r.label }), r.small ? h("small", { text: r.small }) : null),
        (r.members || []).length || !r.empty ? membersTable(r) : h("p", { class: "muted", "data-empty": "", text: r.empty }));
      return withNote(el);
    }
    // The current close's date, read only, with New close… beside it.
    if (r.action === "new_close") return row(r.label, h("span", { class: "val" }, h("span", { class: "mono", "data-close-date": "", text: String(r.value ?? "") }), " ",
      h("button", { type: "button", class: "link", id: "new-close", onclick: newClose, text: r.action_label })), { note: r.small || null, key: r.input });
    if (r.kind === "ratings") return withNote(h("div", { class: "row wide", "data-row": r.input }, h("div", { class: "lbl" }, h("span", { text: r.label })), ratingsTable(r)));
    if (r.read_only) {
      const el = row(r.label, h("span", { class: "val", text: String(r.value ?? "") }), { note: r.small || null, key: r.input, dim: true });
      return withNote(el);
    }
    if (r.kind === "strategy") return withNote(row(r.label, strategyChoice(r), { note: r.small || null, key: r.input }));
    const v = valueOf(r);
    // A name (a curve's) is the source field on Value, untinted (kit.js
    // sourceField's o.text); anything else ui.js field's standard field, a
    // table shown by its name (#name, ctx.named), never the path of a file
    // the user does not see (D14); a saved table's chevron to its table
    // page.
    const onPick = (x) => { edit(r.input, x === undefined ? null : x); if (dependents.has(r.input)) draw(); };
    // (A table named in the valuation's own file, block:, opens its page
    // there, UP2b.)
    const docOf = (x) => (x.input.startsWith("block:") ? data.file : data.rules_file);
    const ctx = { kit: true, dir: data.dir, named: true, pageHref: r.kind === "table" && r.value && v === r.value && docOf(r) ? href(at.section, "table:" + tableKey(r.input)) : null };
    // A table's whole value is the row's own: its source menu offers
    // Default (the row's blank: the shipped table, each portfolio's own),
    // as an item page's table does (itempage.js).
    // (Every table row may be left blank, a table named or not: its Default,
    // the row's blank, is always the way back.)
    const atRest = (x) => (x !== null && x !== undefined ? [{ when: {}, value: x }] : null);
    if (r.kind === "table") Object.assign(ctx, { tableWhole: true, form: { setValue: () => {} }, values: { [tableKey(r.input)]: atRest(v) } });
    // A cost table on Default opens the shipped table, read only.
    if (r.kind === "table" && r.table_shape === "cost" && (r.value === null || r.value === undefined) && (v === null || v === undefined) && data.base_rules_file) ctx.defaultHref = href(at.section, "table:" + tableKey(r.input));
    const ctl = r.kind === "text" ? sourceField({ name: r.label, value: v ?? "", text: true, tab: "Value", blankMeaning: r.blank, onValue: (t) => edit(r.input, t.trim() === "" ? null : t.trim()) })
      : field(defOf(r), r.kind === "bool" ? (v ?? r.blank_value) === true : r.kind === "choice" ? (v ?? r.blank_value) : v, onPick, ctx);
    const el = row(r.label, ctl, { note: r.small || null, key: r.input });
    if (r.kind === "table") el.dataset.tableKey = tableKey(r.input);
    return withNote(el);
  };
  // dependents are the inputs another row's show_when or needs reads: a
  // change to one redraws the page.
  const dependents = new Set();
  const noteDependents = () => {
    dependents.clear();
    for (const s of data.sections) for (const g of groupsIn(s)) for (const r of g.rows) {
      if (r.show_when) dependents.add(r.show_when.input);
      for (const n of r.needs || []) dependents.add(n.input);
    }
  };
  noteDependents();

  // The basis's note; under it what the last save refused, in the server's
  // words (a file that cannot be found or read is said on its row instead,
  // the page's one red: redLine).
  let refusedNow = [];
  // tableNote: the note above an open table page (replaced in place when
  // its table is refused, so the grid and its edits stay).
  let tableNote = null;
  // (IP2d) sec: the section shown, whose quiet line (sec.note, the
  // server's) is a line of the same note.
  const noteEl = (onResults, sec) => {
    const quiet = refusedNow.filter((x) => !x.file);
    // (One quiet note: the refusals are a line of the basis's note; on
    // Results, what was not calculated too, VP3b.)
    const said = quiet.length ? h("div", { id: "valuation-refused", text: "Not saved: " + quiet.map((x) => x.text).join(" ") }) : null;
    const missing = onResults && data.results ? requirementsNote({ items: data.results.missing || [], inline: true }) : null;
    // (CL1a) The close before the current one not signed off: a line of
    // the same note, choosing that close.
    const u = onResults && data.closes && data.closes.unsigned;
    // (A close that measured nothing for want of it: one plain sentence.)
    const unsigned = u && u.plain ? h("p", { "data-unsigned": u.date, "data-close-waits": u.date, text: u.text })
      : u ? h("p", { "data-unsigned": u.date }, h("a", { href: closeHref(u.date), onclick: (e) => { e.preventDefault(); choose(u.date); }, text: u.text })) : null;
    const quietLine = sec && sec.note ? h("p", { "data-section-note": sec.id, text: sec.note }) : null;
    return data.note || said || missing || unsigned || quietLine ? note("warn", data.note || "", said, missing, unsigned, quietLine) : null;
  };
  // statusEl is Results' status line (VP3a): the server's status, as
  // Home's row says it, and Run.
  const statusEl = () => {
    const st = data.status || {};
    return h("div", { class: "row vrunstatus", id: "valuation-status" }, freshDot(TONES[st.state] || "none", st.state, st.status || "", st.why),
      h("span", { class: "grow" }), runButton(data.label, run, { "data-run-valuation": name, id: "valuation-run" }));
  };
  // resultsEl is Results' summary (VP3b): the server's sentence when
  // there is nothing to show, else its groups and the run's lines.
  let chosen = "";
  const resultsEl = () => {
    const r = data.results;
    if (r.empty) return h("p", { class: "muted", id: "results-empty", text: r.empty });
    const box = (...xs) => h("div", { class: "vbox" }, ...xs);
    const groups = [];
    if ((r.lines || []).length) groups.push(kgroup(r.heading, box(amountsTable({ columns: r.columns, lines: r.lines }))));
    groups.push(...statementGroups(r));
    // (IP2a) A shape of Results of its own: its drawing's groups.
    const own = r.shape ? resultsKinds.get(r.shape) : null;
    if (own) groups.push(...own(r, { pick: pickView, href: viewHref }).filter(Boolean));
    const sc = r.scenarios || [];
    if (sc.length) {
      if (!sc.some((x) => x.block === chosen)) chosen = sc[0].block;
      const c = sc.find((x) => x.block === chosen);
      const pick = segmented(r.scenario_heading, sc.map((x) => [x.block, x.label]), chosen, (v) => { chosen = v; draw(); }, { idPrefix: "vp-results-block" });
      pick.dataset.resultsChooser = "";
      groups.push(kgroup(c.heading, box(
        h("div", { class: "chooser" }, pick, h("span", { class: "grow" }), c.holdings ? h("span", { class: "muted small", "data-holdings": "", text: c.holdings }) : null),
        h("div", { "data-results-scenarios": c.block }, scenarioTable({ columns: r.scenario_columns, binding: r.binding, rows: c.rows })),
        c.line ? h("p", { class: "vline", "data-results-line": "", text: c.line }) : null)));
    }
    // (Walk 15) This run: the server's lines in its order, then the lines
    // the same at every close once, folded under the server's words.
    const standing = (r.this_run_standing || []).length ? h("details", { "data-this-run-standing": "" }, h("summary", { text: r.this_run_standing_heading }),
      h("ul", {}, r.this_run_standing.map((x) => h("li", { text: x })))) : null;
    const run = (r.this_run || []).length || standing ? h("div", { class: "thisrun", id: "results-this-run" }, h("h3", { text: r.this_run_heading }),
      (r.this_run || []).length ? h("ul", {}, r.this_run.map((x) => h("li", { text: x }))) : null, standing) : null;
    return h("div", { class: "vresults", id: "valuation-results" }, ...groups, run);
  };
  // changeEl is the Analysis of change (CL1b): the server's one sentence
  // when there is nothing to show (its link to Results on the earlier
  // close, or Run); else the group of the steps' table with the chooser
  // of whose change it shows above it (the kit's segmented choice, its
  // menu where the entries do not fit on one line), the binding
  // scenarios that changed, and the line on whether it adds up with the
  // close's movements.csv. All of it the server's; nothing added up here.
  let changeChosen = "";
  const changeEl = () => {
    const c = data.change;
    if (!c) return null;
    if (c.empty) return h("p", { class: "muted", id: "change-empty" }, c.empty,
      c.href ? [" ", h("a", { href: c.href, "data-change-link": "", text: c.link })] : null,
      c.run ? [" ", runButton(data.label, run, { "data-run-valuation": name, id: "change-run" })] : null);
    const views = c.views || [];
    if (!views.length) return null;
    if (!views.some((v) => v.key === changeChosen)) changeChosen = views[0].key;
    const v = views.find((x) => x.key === changeChosen);
    const choices = (c.choices || []).map((x) => [x.value, x.label]);
    const pickIt = (x) => { changeChosen = x; draw(); };
    const pick = segmented(c.chooser, choices, changeChosen, pickIt, { idPrefix: "vp-change" });
    pick.dataset.changeChooser = "";
    const chooser = h("div", { class: "chooser", id: "change-chooser" }, pick);
    // Entries that do not fit on one line (the segmented choice wraps,
    // seen once it is laid out and whenever its size changes): the same
    // choice as the kit's menu.
    const watch = new ResizeObserver(() => {
      if (!pick.isConnected) { watch.disconnect(); return; }
      const labels = pick.querySelectorAll("label");
      if (labels.length < 2 || labels[labels.length - 1].offsetTop <= labels[0].offsetTop) return;
      watch.disconnect();
      const menu = dropdown(c.chooser, choices, changeChosen, pickIt);
      menu.dataset.changeChooser = "";
      fill(chooser, menu);
    });
    watch.observe(pick);
    const box = (...xs) => h("div", { class: "vbox" }, ...xs);
    const steps = amountsTable({ columns: c.columns, lines: v.lines, method: false, numbered: false, numeric: [false, true, true] });
    stepInputs(steps, c.inputs);
    return h("div", { class: "vresults", id: "valuation-change" },
      kgroup(c.heading, box(chooser,
        h("div", { "data-change-view": v.key }, steps),
        (v.bindings || []).map((b) => h("p", { class: "vline", "data-change-binding": "", text: b })))),
      h("p", { class: "vchange-foot", id: "change-foot" }, h("span", { "data-change-foot": "", text: v.foot || "" }), c.file ? [" ", h("a", { href: "#", "data-change-file": "", text: c.file,
        // Shown in its folder (the Outputs page's Show in folder); the
        // page stays where it is.
        onclick: (e) => { e.preventDefault(); api.reveal(c.file_path).catch(() => {}); } })] : null));
  };
  // inputsList is the inputs that differ (CL1d), those of keys from the
  // server's list: each its name (its file, in the monospace face) and how
  // it differs, opening its rows (the input, its value at each close; a
  // key with no label in the monospace face) or its one sentence.
  const inputsList = (list, keys) => h("ul", { class: "vinputs" }, keys.map((k) => list.inputs.find((x) => x.key === k)).filter(Boolean).map((x) => {
    const head = [x.name ? h("span", { class: "vin-name", text: x.name }) : null, h("span", { class: "mono vin-file", text: x.file }), h("span", { class: "vin-change", text: x.change })];
    const rows = (x.rows || []).length ? amountsTable({ columns: list.columns, method: false, numbered: false, numeric: [false, false, false],
      lines: x.rows.map((r) => ({ kind: "block", name: r.label, label: r.mono ? h("span", { class: "mono", text: r.label }) : r.label, cells: [{ text: r.was }, { text: r.now }] })) }) : null;
    const said = x.note ? h("p", { class: "muted", "data-input-note": "", text: x.note }) : null;
    if (!rows && !said) return h("li", { "data-input": x.key, "data-state": x.state }, h("div", { class: "vin-head" }, ...head));
    return h("li", { "data-input": x.key, "data-state": x.state }, h("details", {}, h("summary", { class: "vin-head" }, ...head), h("div", { class: "vin-body", "data-input-rows": "" }, rows, said)));
  }));
  // stepInputs gives each step's line of the Analysis of change's table
  // (and its last line, the inputs no step swaps) the server's toggle,
  // which opens a line beneath it with the step's inputs or its sentence.
  const stepInputs = (table, ins) => {
    if (!ins) return;
    for (const tr of table.querySelectorAll("tr[data-name]")) {
      const keys = ins.steps[tr.dataset.name];
      if (!keys) continue;
      const cell = tr.querySelector(".kr-label");
      const btn = h("button", { type: "button", class: "link vin-toggle", "data-step-inputs": tr.dataset.name, "aria-expanded": "false", text: ins.toggle });
      btn.onclick = () => {
        const open = tr.nextElementSibling && tr.nextElementSibling.dataset.stepList === tr.dataset.name;
        if (open) { tr.nextElementSibling.remove(); btn.setAttribute("aria-expanded", "false"); return; }
        const body = keys.length ? inputsList(ins.list, keys) : h("p", { class: "muted", text: ins.step_none });
        tr.after(h("tr", { class: "vin-row", "data-step-list": tr.dataset.name }, h("td", { colSpan: tr.children.length }, body)));
        btn.setAttribute("aria-expanded", "true");
      };
      cell.append(h("div", { class: "vin-toggle-line" }, btn));
    }
  };
  // changedEl is Results' What changed (CL1d), for a close with a close
  // before it: the link opens the whole list (or the server's sentence)
  // beneath it.
  const changedEl = () => {
    const ch = data.closes && data.closes.changed;
    if (!ch) return null;
    const box = h("div", { class: "vchanged", id: "results-changed" });
    const link = h("button", { type: "button", class: "link", "data-changed-link": "", "aria-expanded": "false", text: ch.link });
    link.onclick = () => {
      const open = box.querySelector("[data-changed-list]");
      if (open) { open.remove(); link.setAttribute("aria-expanded", "false"); return; }
      box.append(h("div", { "data-changed-list": "" }, h("h3", { text: ch.heading }),
        ch.empty ? h("p", { class: "muted", text: ch.empty }) : inputsList(ch, ch.inputs.map((x) => x.key))));
      link.setAttribute("aria-expanded", "true");
    };
    box.append(link);
    return box;
  };
  // resultsFoot is Results' footer (VP3b): New close… and Run; Save only
  // while another section has unsaved changes, no Reset. Another section
  // its own footer back.
  // (CL1b) The Analysis of change (change): Results' footer with none of
  // its buttons (its Run is beside its sentence).
  const resultsFoot = (on, change) => {
    const foot = frame.foot;
    if (!foot) return;
    // (CL1a) What the server offers for the close chosen; with no close,
    // New close… and Run as before.
    const f = change ? {} : (data.closes && data.closes.foot) || { new_close: true, run: true };
    shell.setSave(on && !changed() ? null : save, "Save", data.label);
    footButton(page, !on, "Reset", reset, "valuation-reset");
    footButton(page, on && !!f.new_close, W("new_close_link"), newClose, "results-new-close");
    const btn = foot.querySelector("#valuation-run");
    if (on && f.run && !btn) {
      const b = runButton(data.label, run, { "data-run-valuation": name, id: "valuation-run" });
      b.classList.remove("small");
      foot.querySelector("#btnSave")?.before(b);
    }
    if ((!on || !f.run) && btn) btn.remove();
    footButton(page, on && !!f.sign, W("sign_button"), signOff, "results-sign");
    footButton(page, on && !!f.check, W("check_button"), check, "results-check");
    footButton(page, on && !!f.reopen, W("reopen_button"), reopen, "results-reopen");
    // (VX3) The chosen close's results workbook, on Results and every
    // section under it: Open in Excel and Show in folder.
    const wb = on && data.closes && data.closes.foot && data.closes.foot.workbook;
    for (const id of ["results-open-workbook", "results-show-workbook"]) foot.querySelector("#" + id)?.remove();
    footButton(page, !!wb, W("open_workbook"), () => api.open(wb).catch((e) => toast(e.message)), "results-open-workbook");
    footButton(page, !!wb, W("show_workbook"), () => api.reveal(wb), "results-show-workbook");
    foot.querySelector("#results-sign")?.classList.add("primary");
    // The server's one sentence where a button would be.
    foot.querySelector("#results-foot-sentence")?.remove();
    if (on && f.sentence) foot.querySelector("#btnSave")?.before(h("span", { class: "vfoot-sentence", id: "results-foot-sentence" }, f.sentence,
      f.link ? [" ", h("a", { href: f.href, "data-foot-link": "", text: f.link })] : null));
    // In one order, whatever was drawn before.
    for (const id of ["results-foot-sentence", "results-open-workbook", "results-show-workbook", "results-new-close", "valuation-run", "results-check", "results-reopen", "results-sign"]) {
      const el = foot.querySelector("#" + id);
      if (el) foot.querySelector("#btnSave")?.before(el);
    }
  };
  // closeHref is Results (or, CL1b, the Analysis of change: sec) on a
  // close (the current one with no ?close=).
  // (IP2a) Results keeps its view. (IP2b) A section under Results with a
  // drawing of its own (valuation_closepages.js): the choices of its route
  // it keeps.
  const closeHref = (date, sec = "results") => {
    const q = new URLSearchParams(sec === "results" ? view : "");
    if (date && data.closes && date !== data.closes.current) q.set("close", date);
    const cp = closePageOf(sec);
    if (cp) for (const k of cp.keep) { const v = routeQuery().get(k); if (v) q.set(k, v); }
    const t = q.toString();
    return href(sec) + (t ? "?" + t : "");
  };
  // viewHref is Results on the close shown with the view query names (the
  // server's); pickView shows it, a new entry in the history.
  const viewHref = (query) => {
    const q = new URLSearchParams(query || "");
    if (asked) q.set("close", asked);
    const t = q.toString();
    return href("results") + (t ? "?" + t : "");
  };
  const pickView = (query) => {
    const target = viewHref(query);
    if (location.hash === target) return;
    shell.pushRoute(target);
    go(target);
  };
  // choose shows a close chosen in the strip (or the note): a new entry
  // in the history, so Back returns to the close shown before. On the
  // Analysis of change the strip chooses the close it shows.
  const choose = (date) => {
    const target = closeHref(date, at.section === "change" || closePageOf(at.section) ? at.section : "results");
    if (location.hash === target) return;
    shell.pushRoute(target);
    go(target);
  };
  // readClose reads Results for the close close ("" the current one) and
  // takes what the server says of it: the strip, the foot, the subtitle,
  // the results; the inputs and their edits stay.
  const readClose = async (close, v = view) => {
    const fresh = await api.valuation(name, close, v).catch(() => null);
    if (!fresh) return false;
    asked = close;
    view = v;
    takeResults(fresh);
    return true;
  };
  const takeResults = (fresh) => {
    data.status = fresh.status;
    data.results = fresh.results;
    data.closes = fresh.closes;
    data.change = fresh.change;
    data.pages = fresh.pages;
    for (const sec of data.sections) {
      if (sec.id !== "results" && sec.id !== "change" && !closePageOf(sec.id)) continue;
      const next = fresh.sections.find((s) => s.id === sec.id);
      if (next) sec.subtitle = next.subtitle;
    }
  };
  // afterClose reads the page again after a close changed (signed,
  // re-opened): its input sections' line and read-only values too.
  const afterClose = async (said) => {
    let fresh;
    try { fresh = await api.valuation(name, asked, view); } catch (e) { return; }
    data = fresh;
    layout = layoutOf();
    noteDependents();
    shell.changed();
    toast(said);
    draw();
    drawRail();
  };
  // askFirst asks about unsaved changes first (Save or Discard), as Run.
  const askFirst = async () => {
    if (changed() || shell.unsaved) {
      if (!(await shell.askToLeave())) return false;
      if (changed()) reset();
    }
    return true;
  };
  // signOff is Sign off…: the name to record, the
  // name last used filled in, may be left blank; the server's sentence on
  // what signing does. A refusal is said in the dialog in the server's
  // words.
  async function signOff() {
    const d = data.closes && data.closes.sign;
    if (!d || !(await askFirst())) return;
    const date = data.closes.chosen;
    const input = h("input", { type: "text", value: d.value || "", "aria-label": d.label, spellcheck: false, "data-sign-name": "" });
    const problem = h("p", { class: "muted", "data-close-problem": "" });
    const done = await modal({ title: d.title, body: h("div", { class: "newclose" },
      krows(row(d.label, input, { note: d.small })), problem, h("p", { class: "muted", "data-close-sentence": "", text: d.sentence })),
    actions: [{ label: d.cancel }, { label: d.action, primary: true, value: true, run: async () => {
      try { await api.signClose(name, date, input.value); } catch (e) { problem.textContent = e.message; return false; }
    } }] });
    if (done) await afterClose(W("signed"));
  }
  // reopen is Re-open…: a reason, may be left blank;
  // the server's sentence names the later closes that will need to run
  // again.
  async function reopen() {
    const d = data.closes && data.closes.reopen;
    if (!d || !(await askFirst())) return;
    const date = data.closes.chosen;
    const input = h("input", { type: "text", placeholder: d.placeholder || "", "aria-label": d.label, "data-reopen-reason": "" });
    const problem = h("p", { class: "muted", "data-close-problem": "" });
    const done = await modal({ title: d.title, body: h("div", { class: "newclose" },
      krows(row(d.label, input, { note: d.small })), problem, h("p", { class: "muted", "data-close-sentence": "", text: d.sentence })),
    actions: [{ label: d.cancel }, { label: d.action, primary: true, value: true, run: async () => {
      try { await api.reopenClose(name, date, input.value); } catch (e) { problem.textContent = e.message; return false; }
    } }] });
    if (done) await afterClose(W("reopened"));
  }
  // check is Check: the chosen close checked against what was signed, in
  // the run panel; its outcome is the server's line under the strip.
  async function check() {
    if (!data.closes) return;
    let accepted;
    try { accepted = await api.checkClose(name, data.closes.chosen); } catch (e) {
      if (e.status === 409) shell.runPanel.notice("info", h("span", { id: "run-busy", text: e.message }));
      else toast(e.message);
      return;
    }
    shell.runPanel.follow(accepted);
    shell.runPanel.open(false);
  }
  // run is Results' Run: unsaved changes asked about first (Save or
  // Discard, the page's own question, as New close…), then the close run
  // on its inputs as saved: the close chosen when it is an earlier,
  // re-opened one (the server offers Run for it), else the current one.
  async function run() {
    if (changed() || shell.unsaved) {
      if (!(await shell.askToLeave())) return;
      if (changed()) reset();
    }
    const c = data.closes;
    await runValuation(name, c && c.foot && c.foot.run && c.chosen !== c.current ? c.chosen : undefined);
  }
  // groupsOf draws groups: the joined per-member rows of a group one table
  // (the lapse cost subpage's), every other row its own.
  const groupsOf = (sec, groups) => (groups || []).map((g) => {
    const joined = g.rows.filter((r) => r.joined && r.per);
    const rows = g.rows.filter((r) => !(r.joined && r.per)).map((r) => rowEl(r, sec));
    if (joined.length) rows.unshift(row("", membersTable(joined[0], joined), { wide: true, key: joined.map((r) => r.input).join(" ") }));
    const el = kgroup(g.heading, ...rows);
    // (CL1a) A signed close's dated values: shown, not edited.
    if (el && g.read_only) { el.inert = true; el.dataset.readOnly = ""; }
    return el;
  });

  // subOf draws a subpage: its groups and the line beneath them, or its
  // one sentence when it lists no member.
  const subOf = (sec, sub) => {
    const listed = sub.groups.some((g) => g.rows.some((r) => !r.per || (r.members || []).length));
    if (!listed) return [h("p", { class: "muted", "data-sub-empty": "", text: sub.empty })];
    return [...groupsOf(sec, sub.groups), sub.foot ? h("p", { class: "muted small", "data-sub-foot": "", text: sub.foot }) : null];
  };

  // allRows are every row with its section, for the rail's search (the
  // one matching rule, search.js); a subpage's rows too.
  const allRows = () => data.sections.flatMap((s) => [...s.groups, ...(s.subs || []).flatMap((x) => x.groups)].flatMap((g) => g.rows.map((r) => ({ sec: s, group: g, r, f: { name: r.label, help: r.small || "", section: s.title, terms: g.heading, key: r.input } }))));

  // The footer's "Copy from another valuation…", before Reset, on Assets
  // and Reinvestment when the model has another valuation on the basis.
  const copyButton = () => {
    const on = !searching() && !at.sub && COPY_SECTIONS.includes(at.section) && (data.copy_from || []).length > 0;
    footButton(page, on, W("copy_button"), copy, "valuation-copy");
    const btn = frame.foot && frame.foot.querySelector("#valuation-copy");
    const reset = frame.foot && frame.foot.querySelector("#valuation-reset");
    if (btn && reset && btn.nextElementSibling !== reset) reset.before(btn);
  };
  const copy = async () => {
    let from = data.copy_from[0].value;
    const pick = dropdown(W("copy_from"), data.copy_from.map((c) => [c.value, c.label]), from, (v) => { from = v; });
    pick.dataset.copyFrom = "";
    let next = null;
    const ok = await modal({ title: W("copy_title"), body: [
      h("label", { class: "row small" }, h("span", { text: W("copy_from") }), pick),
      h("p", { class: "muted small", "data-copy-note": "", text: data.copy_note || "" })],
    actions: [{ label: W("cancel") }, { label: W("copy"), primary: true, value: true, run: async () => {
      try { next = await api.copyValuation(name, from); } catch (e) { return false; }
      return true;
    } }] });
    if (!ok || !next) return;
    // What Copy replaced: the rules and the phase-in; other edits stay.
    for (const k of Object.keys(edits.values)) if (k.startsWith("rules:")) delete edits.values[k];
    delete edits.members["setting:dd_downgrade_share"];
    data = next;
    asked = "";
    view = "";
    layout = layoutOf();
    noteDependents();
    shell.setDirty(changed());
    shell.changed();
    toast(W("copied"));
    draw();
    drawRail();
  };

  // closeBody is a section's drawing (valuation_closepages.js) on its
  // part of the server's answer, null while the server has none.
  const closeBody = (sec, cp) => {
    const part = data.pages && data.pages[sec.id];
    if (!part) return null;
    const go = (query) => {
      const q = new URLSearchParams(query);
      const close = routeQuery().get("close");
      if (close) q.set("close", close);
      const t = q.toString();
      const target = href(sec.id) + (t ? "?" + t : "");
      if (location.hash === target) return;
      shell.pushRoute(target);
      draw();
    };
    return cp.draw({ data: part, name, query: routeQuery(), go });
  };
  const draw = () => {
    redSaid.clear();
    if (searching()) {
      const match = search.match();
      const found = allRows().filter((x) => match(x.f));
      const bySection = data.sections.map((s) => [s, found.filter((x) => x.sec === s)]).filter(([, xs]) => xs.length);
      fill(body, noteEl(), bySection.length ? bySection.map(([s, xs]) => h("div", { class: "search-section" }, h("h2", {}, h("a", { href: href(s.id), text: s.title })),
        kgroup("", ...xs.map((x) => rowEl(x.r, x.sec))))) : h("p", { class: "muted", text: "No input matches." }));
      copyButton();
      return;
    }
    const sec = data.sections.find((s) => s.id === at.section) || data.sections[0];
    // A table row's table page, else the section or a subpage: the
    // section's line under the title (the server's), its groups.
    if (TABLE_SUB.test(at.sub || "")) {
      tableNote = noteEl();
      fill(body, tableNote, tablePageEl(at.sub.slice(6)));
      return;
    }
    const sub = at.sub && (sec.subs || []).find((x) => x.id === at.sub);
    const results = sec.id === "results" && !sub && !!data.results;
    // (CL1b) The Analysis of change: the same strip, its line, the basis's
    // note and its table. (IP2b) A section under Results with a drawing of
    // its own: the same, its body its drawing's.
    const change = sec.id === "change" && !sub;
    const closePage = !sub && closePageOf(sec.id);
    const onStrip = change || !!closePage;
    const subtitleText = sub ? sub.subtitle : sec.subtitle;
    const subtitle = subtitleText ? h("p", { class: "muted", "data-subtitle": "", id: results ? "valuation-status" : change ? "change-subtitle" : null, text: subtitleText }) : null;
    // (CL1a) Results: the strip under the title and Check's line; an input
    // section: the signed close's line at its head.
    const c = (results || onStrip) && data.closes;
    const strip = c ? timeline({ ...c, label: "Closes", onPick: choose }) : null;
    const checked = results && c && c.check ? h("p", { class: "vcheck", id: "valuation-check", text: c.check }) : null;
    const signedNote = sec.id !== "results" && !onStrip && data.signed_note ? h("p", { class: "muted", "data-signed-note": "", text: data.signed_note }) : null;
    const sharedNote = data.shared_note ? h("p", { class: "muted", "data-shared-note": "", text: data.shared_note }) : null;
    const sharedIn = data.shared_in ? h("p", { class: "muted", "data-shared-in": "" }, data.shared_in.text + " ", h("a", { href: data.shared_in.href, text: data.shared_in.link })) : null;
    fill(body, strip, checked, sharedNote, sharedIn, signedNote, subtitle, noteEl(results, sec), results ? changedEl() : null, sec.id === "results" && !sub && !data.results ? statusEl() : null, results ? resultsEl() : null, change ? changeEl() : null, closePage ? closeBody(sec, closePage) : null, ...(sub ? subOf(sec, sub) : groupsOf(sec, sec.groups)));
    resultsFoot(results || onStrip, onStrip);
    copyButton();
  };

  // newClose is New close… (D11), the kit's dialog: one field, the new
  // close's valuation date, pre-filled by the server; the sentence on what
  // the close starts with beneath it. A date the server refuses is said in
  // the dialog in its words and Create does nothing; a close made, the
  // page is read again on it.
  async function newClose() {
    // Unsaved changes are the current close's: asked about first (Save or
    // Discard, the page's own question), never carried to the new close.
    if (changed() || shell.unsaved) {
      if (!(await shell.askToLeave())) return;
      if (changed()) reset();
    }
    const nc = data.new_close;
    const input = h("input", { type: "text", class: "mono", value: nc.date, "aria-label": nc.label, spellcheck: false, "data-close-input": "" });
    const problem = h("p", { class: "muted", "data-close-problem": "" });
    let asked = 0;
    const check = async () => {
      const n = ++asked;
      const r = await api.newClose(name, { date: input.value, dry: true }).catch(() => ({ problem: "" }));
      if (n === asked) problem.textContent = r.problem || "";
    };
    input.addEventListener("input", check);
    const made = await modal({ title: nc.title, body: h("div", { class: "newclose" },
      krows(row(nc.label, input, { note: nc.small })), problem, h("p", { class: "muted", "data-close-sentence": "", text: nc.sentence })),
    actions: [{ label: "Cancel" }, { label: nc.create, primary: true, value: true, run: async () => {
      const r = await api.newClose(name, { date: input.value }).catch(() => null);
      if (!r) return false; // the server's reason is in the banner
      if (r.problem) { problem.textContent = r.problem; return false; }
    } }] });
    if (!made) return;
    try { data = await api.valuation(name); } catch (e) { return; }
    asked = "";
    view = "";
    if (location.hash !== href(at.section, at.sub)) shell.replaceRoute(href(at.section, at.sub));
    layout = layoutOf();
    edits = { values: {}, members: {} };
    dropTable();
    // (VP2d) The last save's refusals and picked files were the old close's.
    refusedNow = [];
    for (const k of Object.keys(fileSaid)) delete fileSaid[k];
    shell.setDirty(false);
    shell.changed();
    toast("New close made");
    draw();
    drawRail();
  }

  const drawRail = () => shown() && shell.rail({
    keepSearch: true, query: search.query, product: { name: data.label, type: data.subtitle },
    sections: sectionIndex(layout, { href, searching, at: () => at }).map((s, i) => ({ ...s, rule: !!(data.sections[i] || {}).rule, sub: !!(data.sections[i] || {}).under })),
    onSearch: (q) => {
      search.set(q);
      const fr = searching() ? { crumbs: [{ label: data.label, href: href(at.section) }, { label: "Search results" }], title: "Search results", back: null } : frameFor(at);
      frame.set(fr.crumbs, fr.title, fr.back);
      draw();
      drawRail();
    },
    onEnter: () => { const a = body.querySelector(".search-section h2 a"); if (a) a.click(); },
  });

  const reset = () => {
    edits = { values: {}, members: {} };
    dropTable();
    refusedNow = [];
    for (const k of Object.keys(fileSaid)) delete fileSaid[k];
    shell.setDirty(false);
    draw();
  };
  const save = () => shell.queuePageSave(async () => {
    // An open table page writes its table first (its file, and the row's
    // value when it is a new one).
    const wrote = tableDirty;
    for (const fn of [...tableHooks]) if ((await fn()) === false) return false;
    tableDirty = false;
    const generation = shell.editGeneration;
    // A file the page puts right (its note) is written as shown by a Save
    // with nothing else changed.
    if (!changed() && !data.shared_note) {
      if (wrote) {
        const fresh = await api.valuation(name);
        if (generation !== shell.editGeneration) return false;
        data = fresh;
        shell.setDirty(false); shell.changed(); toast("Saved");
        asked = ""; view = ""; draw(); return true;
      }
      toast("Nothing to save");
      return true;
    }
    let next;
    try {
      // known: the members the page listed of each row edited, so a name it
      // did not know the file has is refused, never written over.
      const known = Object.fromEntries(Object.keys(edits.members).map((input) => [input, ((rowOf(input) || {}).members || []).map((m) => m.name)]));
      next = await api.saveValuation(name, { ...edits, known });
    } catch (e) {
      return false; // the server's reason is in the banner; the edits stay
    }
    if (generation !== shell.editGeneration) return false;
    data = next;
    asked = "";
    view = "";
    layout = layoutOf();
    noteDependents();
    // A change the server refused stays on the page, its reason said in
    // the server's words; the rest is saved.
    const kept = { values: {}, members: {} };
    for (const x of next.refused || []) {
      for (const input of [x.input, ...(x.keep || [])]) {
        if (input in edits.values) kept.values[input] = edits.values[input];
        if (input in edits.members) kept.members[input] = edits.members[input];
      }
    }
    edits = kept;
    for (const k of Object.keys(fileSaid)) if (!(k in kept.values)) delete fileSaid[k];
    shell.setDirty(changed());
    shell.changed();
    refusedNow = next.refused || [];
    if (!refusedNow.length) toast("Saved");
    draw();
    drawRail();
    return true;
  });
  shell.setSave(save, "Save", data.label);
  const page = { frame, form: { set: () => draw() }, clearSearch: () => { if (search.query) { search.set(""); const s = document.getElementById("search"); if (s) s.value = ""; } }, drawRail };
  // Leaving a table page with its grid changed asks first; Leave drops its
  // changes: its save hooks and its dirty mark go with it, so the next
  // Save writes only the inputs.
  const before = async (next, query) => {
    // (CL1a) Results on another close (the route's ?close=): read first;
    // (CL1b) the Analysis of change too.
    const onClose = next.section === "results" || next.section === "change" || !!closePageOf(next.section);
    const close = (onClose && new URLSearchParams(query || "").get("close")) || "";
    // (IP2a) Results' view too.
    const v = next.section === "results" ? viewOf(query) : view;
    if (onClose && (close !== asked || v !== view)) {
      await readClose(close, v);
      // (IF4 I) A cohort another close named otherwise (its name follows
      // its measure): the address takes this close's name for it.
      const named = new URLSearchParams(v).get("cohort");
      const now = new URLSearchParams(data.results?.roll_forward?.cohort || "").get("cohort");
      if (next.section === "results" && named && now && now !== named) {
        const q = new URLSearchParams(v);
        q.set("cohort", now);
        view = q.toString();
        shell.replaceRoute(viewHref(view));
      }
    }
    if (!TABLE_SUB.test(at.sub || "")) return true;
    if (!(await leaveTablePage())) return false;
    if (tableDirty) shell.setDirty(changed());
    dropTable();
    return true;
  };
  const { go } = sectionNav({ href, resolve: (parts, q) => resolveSection(layout, parts, q, hooks()), at: () => at, setAt: (x) => { at = x; }, page: () => page, frameFor, before });
  footButton(page, true, "Reset", reset, "valuation-reset");
  draw();
  drawRail();
  // (CL1a) Home's New close… on a signed-off row: the dialog, open.
  if (routeQuery().get("new_close")) {
    shell.replaceRoute(href(at.section));
    newClose();
  }
  // A run starting or ending (or a new run seen already ended): the
  // status read again, the edits kept; only the latest read is shown.
  const known = await shell.runPanel.status().catch(() => null);
  if (!shown()) return;
  let wasRunning = shell.runPanel.running, lastSeq = known ? known.seq : null, reads = 0;
  const offRun = shell.runPanel.onStatus(async (st) => {
    if (!!st.running === wasRunning && st.seq === lastSeq) return;
    wasRunning = !!st.running;
    lastSeq = st.seq;
    const n = ++reads;
    const readFrom = data;
    const fresh = await api.valuation(name, asked, view).catch(() => null);
    if (!shown() || !fresh || n !== reads || data !== readFrom) return;
    data.status = fresh.status;
    data.results = fresh.results;
    data.closes = fresh.closes;
    data.change = fresh.change;
    data.pages = fresh.pages;
    // Read-only rows are refreshed from disk, and a row marked refresh (its
    // value partly the close's, its edits held apart). Keep editable rows
    // and their unsaved values, including the grid on an open table page.
    const fromDisk = (r) => r.read_only || r.refresh;
    const refreshGroups = (groups, next) => {
      const key = (r) => JSON.stringify([r.input, r.member]);
      const rows = new Map(next.flatMap((g) => g.rows.filter(fromDisk).map((r) => [key(r), r])));
      let changed = false;
      for (const g of groups) {
        g.rows = g.rows.map((r) => {
          const fresh = fromDisk(r) && rows.get(key(r));
          if (!fresh || JSON.stringify(fresh) === JSON.stringify(r)) return r;
          changed = true;
          return fresh;
        });
      }
      return changed;
    };
    let redraw = false;
    for (const sec of data.sections) {
      const next = fresh.sections.find((s) => s.id === sec.id);
      if (!next) continue;
      const onClose = sec.id === "results" || sec.id === "change" || !!closePageOf(sec.id);
      if (onClose) sec.subtitle = next.subtitle;
      const changed = refreshGroups(sec.groups, next.groups);
      if (sec.id === at.section && !at.sub && (changed || onClose)) redraw = true;
      for (const sub of sec.subs || []) {
        const newer = (next.subs || []).find((s) => s.id === sub.id);
        if (newer && refreshGroups(sub.groups, newer.groups) && sec.id === at.section && sub.id === at.sub) redraw = true;
      }
    }
    if (redraw && !searching()) draw();
  });
  const base = valuationHref(name);
  // A rules table's page is a page of its own (openTablePage): not
  // within; a curve's is.
  return { go, within: (hash) => { const p = hash.split("?")[0]; return (p === base || p.startsWith(base + "/")) && (!/\/table:/.test(p) || curveTablePage(data, p.slice(p.lastIndexOf("/") + 1))); }, leave: offRun };
});
