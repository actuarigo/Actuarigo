// pages/product.js: one line's assumptions (#/product/<line>/<section>,
// and /<sub> for a sub-page: one section of the product's layout at a
// time, SPEC_UI_v2 §3): the liability document in the form, for the
// line's product type, in the page frame (the crumb, the title, Reset to
// Base and Save in the footer), the index on the left (the sections, the
// active one the pill; Policies with its record count, a switchable
// section Off or On). Moving between sections keeps the one document and
// its unsaved changes (the page's within and go). An old route
// (#/product/<line>, ?s=field-<key>, ?s=feature-<name>, ?s=section-<Title>)
// goes to the section that holds its target, Policies by default. The
// line's in-force file feeds the varies-by choices and the lists' "held
// by" counts. A file that extends another opens in overrides mode.
// Its Reinsurance section is the line's treaties (reinsurance.js: a ladder
// of face bands for a product that takes YRT, a share stack for one that
// does not; presets, a drawer per treaty, Check a policy; a linked
// new-sales line's are its parent's, shown, not edited). A line's own
// nonforfeiture and ledger are projection-file keys, edited as
// text: when it sets any, the Policies page says so in one muted
// line, and a sales plan in the old form (new_business on an in-force
// line) is noted there too. A
// new-sales line's Policies page names its sales plan instead. Done and Back lead to Products
// in this model; Remove in the header removes the line (remove.js). Its
// Policies section (policies.js, UI01_6a) is Policies (rows to the
// In-force file and New sales, the records' totals), In-force file
// (policies/inforce: the file, as of, the load filter, the identity
// fields' mapping grid, the columns the input pages read, the columns not
// used; Re-read file in the footer) and Load filter (policies/filter: the
// line's keep_records, keeprows.js). At the top of the
// first section, one muted note when blanks change something material (no
// deaths, no lapses: zeroNote); on every section, in its place, one muted
// note while the in-force file holds classes a keyed table has no rates
// for (classNote); and, on any section, one red line for a file
// the product points at that cannot be found or read (readiness): nothing
// else is listed or red. Under When a
// policy stops paying (eti_election), a note says when no policy can take
// extended term: an election of 1 with no nonforfeiture basis for the line
// (its own, or the projection's), which the run refuses, with a link to
// the projection page's Nonforfeiture basis row (Liabilities › Cash
// values). Policies' New sales
// row leads to Policies › New sales (policies/new_sales and its sub-pages,
// newsales.js's salesEditor: written by the page's Save through its save
// hook; leaving it with changes asks its own question).

import { leaveTablePage } from "../tablepage.js";
import { api } from "../api.js";
import { pages, shell, reroute } from "../shell.js";
import { h, button, toast, basename, resolvePath, fill, pickFile } from "../ui.js";
import { relTo } from "../picker.js";
import { openDocument, errorItems, scrollToField, setFieldRouter } from "./doc.js";
import { model, salesOnly, noneItems, zeroNoteText, fileError, msgField } from "../model.js";
import { saveLines } from "./assumptions.js";
import { note, fileNote, listRows } from "../kit.js";
import { removeLine, whileRunning } from "./remove.js";
import { salesTaken, salesEditor, salesRow, nbName, SALES_SUBS } from "./newsales.js";
import { openDifferences } from "./differences.js";
import { reinsuranceSection } from "./reinsurance.js";
import { policiesSection, SUBS } from "./policies.js";
import { one, flat } from "../form.js";
import { layoutOf, placeOf } from "../layout.js";
import { resolveSection as resolveAt, keptQuery, sectionFrame, sectionIndex, sectionNav, footButton } from "./sectioned.js";
import { reserveRows } from "./reserverows.js";

const enc = (p) => encodeURIComponent(p);

// OLD_FORM is the note on an in-force line whose sales plan is in the old
// form (new_business on it, run as <name>_nb), shown in the In-force file
// section.
const OLD_FORM = "This product's sales plan is in the old form (new_business on the product, run as its _nb line). Give the plan a product of its own (new_sales_of) in the projection file; the page does not change it.";

// rulesAny reports whether a value, plain or a varying value's rules, has
// one that passes test (a rule read from the in-force file may).
const rulesAny = (v, test) => (Array.isArray(v) ? v.some((r) => r && (r.raw != null || test(r.value))) : test(v));

// etiNote is extended term's note (SPEC_V2): shown while the line elects
// extended term (eti_election 1, for any policy) with no nonforfeiture
// basis, whose term NSPs price it (runNF: the projection's basis, "" until
// read). Its link opens the current projection's page at Liabilities'
// Nonforfeiture basis row: the projection's basis is what a line without
// its own uses.
export const ETI_NO_BASIS = "Extended term needs a nonforfeiture basis, and this projection has none. As it stands, the run is refused: no policy can take extended term.";
const BASIS_ROW = "field-nonforfeiture";
function etiNote(m, line) {
  const link = h("a", { href: "#/projection?s=" + BASIS_ROW, "data-goto": "projection-basis", text: "Choose one on the projection page" });
  api.projections().then((r) => {
    const cur = (r.projections || []).find((p) => p.current);
    if (cur) link.href = "#/projection/" + enc(cur.name) + "?s=" + BASIS_ROW;
  }).catch(() => {});
  const el = h("div", { class: "help warn errtext hidden", id: "eti-no-nonforfeiture" }, h("span", { text: ETI_NO_BASIS + " " }), link, ".");
  let values = {}, runNF = "";
  const update = () => {
    const nf = line.nonforfeiture || runNF;
    const none = !nf || nf === "none";
    const elects = rulesAny(values.eti_election, (x) => Number(x) === 1);
    el.classList.toggle("hidden", !(none && elects));
  };
  // The projection's basis, which a line without its own uses.
  api.doc("run", m.st.run_file, "", true).then((run) => { runNF = run.values.nonforfeiture || ""; update(); }).catch(() => {});
  return { el, update, setValues: (v) => { values = v || {}; update(); } };
}

// zeroNote is the one quiet note at the top of the product's first section
// (SPEC_E1b, UI02_2b): what the run treats as none, from the page's values
// as they stand (noneItems): "This product projects no deaths and no
// lapses: the mortality table and lapse rates are blank." A muted kit note,
// no list, no link; hidden while nothing is none, and on every section but
// the first (setFirst).
function zeroNote(m, line) {
  const el = note("muted", "");
  el.id = "zero-note";
  el.classList.add("zero-note", "hidden");
  let text = "", first = true, held = false;
  // On a file based on another, the Based on box is the page's one note:
  // this note's sentence is said in it (doc.js #based-on), not beside it.
  const draw = () => {
    const show = !!text && first && !held;
    const host = document.getElementById("based-on");
    if (host) {
      let part = host.querySelector("[data-zero-note]");
      if (!part && show) host.insertBefore((part = h("span", { "data-zero-note": "" })), host.querySelector(":scope > a"));
      if (part) part.textContent = show ? text + " " : "";
    }
    el.textContent = text;
    el.classList.toggle("hidden", !show || !!host);
  };
  return {
    el,
    setValues: (values) => { text = zeroNoteText(noneItems(m.schema, line.product, values || {})); draw(); },
    setFirst: (b) => { first = b; draw(); },
    // setHeld: another note shows at the top (the class note), so this
    // one does not.
    setHeld: (b) => { held = b; draw(); },
  };
}

// classNote is the one quiet note at the top of every section of the
// product's page while its in-force file holds sex, smoker or class
// values a keyed table its assumptions read has no rates for (EM_2b; the
// summary's class_note, read with each read of the file and the basis as
// saved): its words, each table linked to its input and "Policies ›
// In-force file" to the class row. The run is refused at load; nothing
// blocks a save. While it shows, the zero note does not (one note).
function classNote(line, zero) {
  const el = note("muted", "");
  el.id = "class-note";
  el.classList.add("hidden");
  return {
    el,
    set(s) {
      const n = s && s.class_note;
      fill(el, ...(n ? n.parts.map((p) => (p.href ? h("a", { href: p.href.replace("{line}", enc(line.name)), text: p.text }) : p.text)) : []));
      el.dataset.policies = n ? n.policies : "";
      el.classList.toggle("hidden", !n);
      zero.setHeld(!!n);
    },
  };
}

// ownBasisNote is the In-force file section's muted line when the line
// sets a nonforfeiture basis or ledger of its own (keys of the projection
// file, not of this page), naming only the ones set; null when it sets
// none.
function ownBasisNote(line) {
  const set = [["nonforfeiture", "nonforfeiture basis"], ["ledger", "ledger"]]
    .filter(([k]) => line[k]).map(([k, word]) => `${word} (${line[k]})`);
  if (!set.length) return null;
  const list = set.length === 1 ? set[0] : set.slice(0, -1).join(", ") + " and " + set[set.length - 1];
  return h("p", { class: "muted small", id: "own-basis", text: `This product uses its own ${list}, set in the projection file.` });
}

// inforceNotes are the In-force file section's notes under its body: the
// line's own basis, and a sales plan in the old form.
const inforceNotes = (line) => [ownBasisNote(line),
  line.new_business && line.inforce ? h("p", { class: "help warn", id: "old-form-plan", text: OLD_FORM }) : null];

// readiness is the product page's one red line: a file the product points
// at that cannot be found or read (the load errors of its file, after a
// save or on opening), in the page's words and with a link to its field.
// Nothing else is red on a product page (UI02_2b); set({errors}), and
// set({own}): the page's own red lines, each a text (the legacy US
// statutory settings file, a key of the model's file: reserverows.js).
export function readiness(m, line, getValues) {
  const fields = m.schema.kinds.liability.fields;
  const el = h("section", { class: "readiness hidden", id: "readiness", "aria-label": "A file this product needs" });
  let last = [], own = [];
  const draw = (errors) => {
    last = errors;
    const values = getValues ? getValues() : null;
    // Red only for a file (UI02_4): any other load error is the field's
    // muted line (errorKeys, after a save), and one that names no field
    // a muted note here.
    const files = (errors || []).filter((e) => fileError(e, fields, line.product, values));
    // A message at a field is that field's line, not repeated here.
    const loose = (errors || []).filter((e) => !files.includes(e) && !msgField(e, fields));
    const items = [...own, ...errorItems(files, fields, line.product, values)];
    const others = errorItems(loose, fields, line.product, values);
    el.dataset.count = items.length;
    el.classList.toggle("hidden", !items.length && !others.length);
    const join = (xs, item) => xs.flatMap((x, i) => [i ? " " : null, h("span", { "data-item": item }, x)]);
    fill(el, items.length ? fileNote(...join(items, "error"))
      : others.length ? note("muted", ...join(others, "other")) : null);
  };
  return { el, set: (o) => { if (o.own) own = o.own; if (o.errors || o.own) draw(o.errors || last); }, redraw: () => draw(last) };
}

// saveKeepRows writes a line's keep_records (null: every row, the key
// removed) to the model.
export async function saveKeepRows(m, line, rules) {
  return shell.queueSave(async () => {
    const next = { ...line };
    if (rules?.length) next.keep_records = rules;
    else delete next.keep_records;
    if (!(await saveLines(m, m.lines.map(l => l === line ? next : l)))) return false;
    if (rules?.length) line.keep_records = rules;
    else delete line.keep_records;
    toast(rules?.length ? `${line.name} uses the rows its rules keep` : `${line.name} uses every row`);
    return true;
  });
}

// salesBody is a new-sales line's Policies page: nothing in force; its
// New sales row leads to the plan (Policies › New sales).
function salesBody(m, line, sales) {
  return h("div", { class: "inforce-file", id: "inforce-file" }, h("p", { class: "muted", id: "new-sales-inforce" }, "New sales: no in-force file. Its policies are the sales plan's, ",
    h("code", { text: basename(line.new_business), title: line.new_business }),
    line.new_sales_of ? [", issued as new sales of ", h("a", { href: "#/product/" + enc(line.new_sales_of), text: line.new_sales_of }), "."] : "."),
  sales ? h("section", { class: "kgroup", id: "group-New-sales" }, h("div", { class: "group" }, salesRow(m, line))) : null,
  inforceNotes(line));
}

// readFloor sets the crediting rules' guaranteed minimum (r.floor_key) to
// read per policy from the attribute an attach declared (r.floor_attribute),
// the floor as typed for a blank cell (none when it was blank), as the
// current rate's pick reads credited_rate; false, left alone, when the
// rules vary by policy or the floor already reads from the file.
function readFloor(form, r) {
  const v = form.values()[r.floor_key];
  const rules = v == null ? {} : one(v);
  if (!rules || typeof rules !== "object" || Array.isArray(rules)) return false;
  const f = rules.floor;
  if (f !== null && typeof f === "object") return false;
  const floor = { from_inforce: r.floor_attribute };
  if (f !== undefined && f !== null && f !== "") floor.default = f;
  form.setValue(r.floor_key, flat({ ...rules, floor }), false);
  return true;
}

// ITEM_WORD names a listed section's item without a name.
const ITEM_WORD = { strategies: "Strategy", fixed: "Strategy", riders: "Rider", reinsurance: "Treaty", expenses: "Expense", commissions: "Commission" };

// SECTION_ALIASES are old page sections' ids (section-<Title>) and the
// product page's own parts, and the section that now holds them.
const SECTION_ALIASES = { "In-force-file": ["policies", "inforce"], "Policy-details": ["policies", "inforce"], "Policy-values": ["policies", "inforce"], "Columns-this-product-doesn-t-use": ["policies", "inforce"], Reinsurance: ["reinsurance", ""] };

// resolveSection is the section and sub-page a route names (sectioned.js):
// the product page's own sub-pages are Policies › New sales (new_sales and
// new_sales/<sub>, when the page has it: sales) and Policies' own
// (policies.js SUBS: In-force file, Load filter); else Policies.
function resolveSection(layout, args, q, sales) {
  return resolveAt(layout, args, q, { aliases: SECTION_ALIASES, first: "policies", ownSub: (sec, a) => {
    if (sec.id === "policies" && sales && a[2] === "new_sales") return SALES_SUBS[a[3]] ? "new_sales/" + a[3] : "new_sales";
    // A treaty's list's table page (TB4): reinsurance/<n>/table:<key>.
    if (sec.id === "reinsurance" && /^\d+$/.test(a[2] || "") && /^table:[A-Za-z0-9_]+$/.test(a[3] || "")) return a[2] + "/" + a[3];
    return sec.id === "policies" && SUBS.includes(a[2]) ? a[2] : null;
  } });
}

pages.register("product", async ({ args, shown }) => {
  const name = args[0];
  const m = await model();
  if (!shown()) return;
  const line = m.lines.find((l) => l.name === name);
  if (!line) throw new Error("The model has no product " + name + ".");
  const q0 = new URLSearchParams(location.hash.split("?")[1] || "");
  // A linked new-sales line: only its sales and its differences from its
  // parent (differences.js); ?full=1 is every input.
  const ownFile = Object.keys(line).includes("assumptions") && !!line.assumptions; // written, not its parent's (model.js inherit)
  if (line.new_sales_of && ownFile && m.lines.some((l) => l.name === line.new_sales_of) && q0.get("full") !== "1") return openDifferences(m, line);
  const layout = layoutOf(m.schema, line.product);
  const base = "#/product/" + enc(line.name);
  const href = (sec, sub) => base + "/" + sec + (sub ? "/" + sub : "");
  // Policies › New sales: an in-force line's linked line (its master
  // switch), or a new-sales-only line's own plan.
  const sales = salesTaken(line) ? salesEditor(line.inforce || !line.new_business
    ? { m, parent: line, line: m.linkedOf(line.name)[0] || null, product: line.product, name: nbName(m, line.name), assumptions: line.assumptions, start: q0.get("start") === "1", href: (sub) => href("policies", "new_sales" + (sub ? "/" + sub : "")) }
    : { m, line, product: line.product, href: (sub) => href("policies", "new_sales" + (sub ? "/" + sub : "")) }) : null;
  const salesSub = (sub) => (sub && sub.startsWith("new_sales") ? sub.slice("new_sales/".length) : null);
  let at = resolveSection(layout, args, q0, sales);
  // An old or bare route becomes the section's own, its query kept.
  if (args[1] !== at.section || (args[2] || "") !== at.sub) shell.replaceRoute(href(at.section, at.sub) + keptQuery(q0));
  // Reinsurance: its treaties' pages are reinsurance/<n>, with the frame's
  // ⋯ menu; a treaty's edits are saved by the page's Save (its hook).
  const reins = reinsuranceSection(m, line, { href: (sub) => href("reinsurance", sub),
    show: (sub) => { shell.replaceRoute(href("reinsurance", sub)); return go(href("reinsurance", sub)); }, frameMenu: (items) => at.section === "reinsurance" && !searching() && page && page.frame && page.frame.menu(items), retitle: () => reframe(), onState: () => { if (page) page.drawRail(); } });
  const note = etiNote(m, line);
  let form = null, page = null;
  const q1 = new URLSearchParams(location.hash.split("?")[1] || "");
  // The Policies section (policies.js): Policies, In-force file, Load
  // filter, and the input pages' link to the file; ?src= a field to open.
  // A coded field's block ("Used by Dividends ›" on its source picker) and
  // the block's link back to its column ("Column DIVOPT ›"), by the field
  // the link is drawn under.
  const uses = { dividend_option: { label: "Dividends", open: () => scrollToField("dividends.option") },
    glwb_rider: { label: "Lifetime income riders", open: () => scrollToField(line.product === "fia" ? "fixed_indexed_annuity.contract.glwb" : "account_value.contract.glwb") } };
  const backLinks = { "dividends.option": h("span", { class: "help", "data-column-back": "dividend_option" }) };
  const zero = zeroNote(m, line);
  const classes = classNote(line, zero);
  const srcs = policiesSection({ m, line, focus: q1.get("src"), uses, attached: q1.get("attached") === "1", onFirstRead: () => { if (form && at.section !== "policies") form.redraw(); }, onChange: () => {
    for (const el of Object.values(backLinks)) fill(el, srcs.columnLink(el.dataset.columnBack));
    classes.set(srcs.link.summary());
    if (page) page.drawRail();
  } });
  srcs.setNotes(() => inforceNotes(line));
  // Choosing a file saves the page's changes first. A line that has a
  // format keeps it (only the file read changes). A line with none:
  // matches its columns to the fields by header and writes its format, reads the guaranteed
  // minimum from the column matched for it (saved), and reroutes to the
  // In-force file page with ?attached=1: its note on what is left to map.
  // A file the attach cannot write a format for (no header row to match
  // columns by) is the line's all the same, with no format: its page says
  // why and maps it (policies.js's draft).
  const attachFile = async (p) => {
    const r = await shell.queueSave(async () => {
      const result = await srcs.attach(p);
      if (!result.error) return result;
      const rel = relTo(m.dir, p);
      const lines = m.lines.map((l) => { if (l.name !== line.name) return l; const x = { ...l, inforce: rel }; delete x.inforce_layout; return x; });
      if (!(await saveLines(m, lines))) return null;
      line.inforce = rel;
      delete line.inforce_layout;
      return result;
    });
    if (!r) return false;
    if (r.floor_attribute && form && readFloor(form, r)) await page.save(false);
    const q = new URLSearchParams(location.hash.split("?")[1] || "");
    // A kept format matched nothing: no note on what was matched.
    q.set("attached", r.kept ? "kept" : "1");
    const to = href("policies", "inforce") + "?" + q;
    if (location.hash === to) window.dispatchEvent(new HashChangeEvent("hashchange"));
    else location.hash = to;
    return true;
  };
  const chooseFile = async () => {
    if (shell.unsaved && page && !(await page.save(false))) return;
    const p = await pickFile({ start: m.dir + "/", title: "In-force file for " + line.name });
    if (p) await attachFile(p);
  };
  srcs.setChooseFile(chooseFile);
  // Re-read file (the In-force file page's footer): the summary read
  // again; a file with no format yet is matched by header.
  const reread = async () => {
    await srcs.reload();
    toast("Read " + basename(line.inforce || ""));
  };
  const ready = readiness(m, line, () => (form ? form.values() : null));
  const isFirst = () => at.section === ((layout.sections || [])[0] || {}).id && !at.sub;
  // policiesBody is the route's Policies page: a new-sales line's sales,
  // else Policies, In-force file or Load filter.
  const policiesBody = () => (salesOnly(line) ? salesBody(m, line, sales) : srcs.body(at.sub));
  // onItem: the route is a listed section's item's sub-page (a strategy's,
  // a rider's, an expense's, a treaty's), whose ⋯ menu removes the item:
  // the product's Remove is not in its footer there (it read as removing
  // the item).
  const onItem = () => /^\d+$/.test(at.sub || "");
  // footFor puts Re-read file in the footer on the In-force file page, and
  // shows the product's Remove off an item's sub-page.
  const footFor = () => {
    footButton(page, at.section === "policies" && at.sub === "inforce" && !!line.inforce, "Re-read file", reread, "reread-file");
    const rm = document.getElementById("remove-product");
    if (rm) (rm.closest(".runguard") || rm).classList.toggle("hidden", onItem());
  };
  // The records, for Policies' place in the index.
  const recordsOf = () => srcs.records();
  const sectionOf = (id) => (layout.sections || []).find((x) => x.id === id);
  // itemName is a listed section's item's name (a strategy's), by its
  // place in the list its first item draws ("" before the form is drawn).
  const itemName = (sec, n) => {
    if (sec.id === "reinsurance") return reins.itemName(n);
    let it = (((sec.blocks || [])[0] || {}).items || [])[0];
    while (it && !it.key && it.items) it = it.items[0]; // a chunk's first field (the riders, under their switch)
    const v = form && it ? form.values()[it.key] : null;
    // One block every policy holds (a lifetime income rider) is item 0.
    if (v && typeof v === "object" && !Array.isArray(v)) return Number(n) === 0 ? "Every policy" : "";
    const x = Array.isArray(v) ? v[Number(n)] : null;
    return x ? String(x.name || "") || ITEM_WORD[sec.id] + " " + (Number(n) + 1) : "";
  };
  // POLICY_PAGES are Policies' sub-pages' titles, each with the pages
  // above it in the crumb.
  const POLICY_PAGES = { inforce: { title: "In-force file", above: [] }, filter: { title: "Load filter", above: [["inforce", "In-force file"]] } };
  const frameFor = (a) => {
    const ns = salesSub(a.sub);
    if (a.section === "policies" && ns !== null) {
      const crumbs = [{ label: line.name, href: href("policies") }, { label: "Policies", href: href("policies") }, { label: "New sales", href: href("policies", "new_sales") }];
      if (ns) crumbs.push({ label: SALES_SUBS[ns] });
      return { crumbs, title: ns ? SALES_SUBS[ns] : "New sales", back: ns ? { href: href("policies", "new_sales"), label: "‹ Back to New sales" } : { href: href("policies"), label: "‹ Back to Policies" } };
    }
    const sec = sectionOf(a.section) || { id: a.section, title: a.section };
    // A treaty's list's table page: under its treaty, back to it.
    const tm = a.section === "reinsurance" ? /^(\d+)\/table:(.+)$/.exec(a.sub || "") : null;
    if (tm) {
      const title = reins.tableTitle ? reins.tableTitle(tm[2]) : "Table";
      return { crumbs: [{ label: line.name, href: href("policies") }, { label: sec.title, href: href(sec.id) }, { label: reins.itemName(tm[1]) || "Treaty", href: href(sec.id, tm[1]) }, { label: title }],
        title, back: { href: href(sec.id, tm[1]), label: "‹ Back to " + (reins.itemName(tm[1]) || "the treaty") } };
    }
    const own = a.section === "policies" && POLICY_PAGES[a.sub];
    if (own) {
      const crumbs = [{ label: line.name, href: href("policies") }, { label: sec.title, href: href(sec.id) },
        ...own.above.map(([sub, label]) => ({ label, href: href(sec.id, sub) })), { label: own.title }];
      const up = own.above.length ? own.above[own.above.length - 1] : null;
      return { crumbs, title: own.title, back: up ? { href: href(sec.id, up[0]), label: "‹ Back to " + up[1] } : { href: href(sec.id), label: "‹ Back to " + sec.title } };
    }
    return sectionFrame(layout, a, { name: line.name, home: "policies", href, itemName });
  };
  // reframe draws the frame's crumb and title again (a strategy renamed).
  // searching: the rail's search has words, so the page shows matches from
  // every section, not the section the route names.
  const searching = () => !!(page && page.search && page.search.query);
  const reframe = () => {
    if (!page || !page.frame) return;
    const fr = searching() ? { crumbs: [{ label: line.name, href: href(at.section, at.sub) }, { label: "Search results" }], title: "Search results", back: null } : frameFor(at);
    page.frame.set(fr.crumbs, fr.title, fr.back);
  };
  // index is the rail's sections, by name only (UI04); a switchable
  // section's Off or On, read live from the form, is kept unseen on its
  // link for the tests (shell.rail's data-state).
  const switchState = (sec) => (sec.id === "reinsurance" ? (reins.on ? (reins.on() ? "On" : "Off") : null) : sec.switch && form && form.featureOn ? (form.featureOn(sec.switch) ? "On" : "Off") : null);
  const index = () => sectionIndex(layout, { href, searching, at: () => at, state: switchState });
  // go draws another section of the same document (the shell's within);
  // show moves there with a new history entry (sectioned.js).
  const { go, show } = sectionNav({ href, resolve: (parts, q) => resolveSection(layout, parts, q, sales), at: () => at, setAt: (x) => { at = x; },
    page: () => page, frameFor,
    before: async (next, query) => {
      // Leaving a table page with its changes asks first (TB2b).
      if ((next.section !== at.section || next.sub !== at.sub) && !(await leaveTablePage())) { shell.replaceRoute(href(at.section, at.sub)); return false; }
      // Leaving Policies › New sales with its changes asks first (staying
      // puts its route back).
      if (sales && salesSub(at.sub) !== null && salesSub(next.sub) === null && !(await sales.confirmLeave())) { shell.replaceRoute(href(at.section, at.sub)); return false; }
      if (sales && new URLSearchParams(query || "").get("start") === "1") sales.turnOn();
      return true;
    },
    after: () => { zero.setFirst(isFirst()); footFor(); } });
  // A field asked for (an error's link, a column's "Used by") on another
  // section's page opens that section first.
  const unroute = setFieldRouter(async (key) => {
    const p = placeOf(layout, "field-" + key);
    if (p) await show(p.section, p.sub);
  });
  const fr0 = frameFor(at);
  // Valuation settings' first groups, the product's reserve method and its
  // legacy US statutory settings file (PJ2b, reserverows.js), saved by the
  // page's Save with the model's file; a settings file that cannot be found
  // or read is the page's red line.
  const reserve = reserveRows(m, line, { red: (text) => ready.set({ own: text ? [text] : [] }) });
  // Valuation settings' last group, "Belongs to" (ST3a): the entity and
  // block the product is in, always shown. It fills in when the answer
  // arrives: the page never waits for it (it loads the model).
  const belongsBox = h("div", { id: "product-belongs-to" });
  api.structureProduct(line.name).then((r) => {
    if (!r || !r.text) return;
    fill(belongsBox, h("section", { class: "kgroup", "data-group": "Belongs to" }, listRows({ name: "belongs-to", items: [{ name: "Belongs to", line: r.small, state: r.text, href: r.href }] })));
  }, () => {});
  page = await openDocument({
    kind: "liability", path: resolvePath(m.dir, line.assumptions), product: line.product, line: line.name, name: line.name, newBusiness: !!line.new_business,
    crumbs: [{ label: line.name + " · " + (line.new_sales_of ? "new sales of " + line.new_sales_of : m.productLabel(line.product)) }],
    back: { href: "#/liabilities/products", label: "Back to products" },
    frame: fr0, section: at.section, sub: at.sub, subHref: (sec, sub) => href(sec, sub), sectionHref: (sec) => href(sec),
    sectionBody: (sec, hooks) => (sec === "reinsurance" ? reins.at(at.sub, hooks) : sec === "policies" ? (sales && salesSub(at.sub) !== null ? sales.at(salesSub(at.sub), hooks) : policiesBody()) : sec === "valuation" ? reserve.at() : null),
    // Current balances' read-back, the records' totals (CB1); Valuation
    // settings' Belongs to, after the product's own blocks.
    sectionFoot: (sec) => (sec === "balances" ? srcs.link.balancesFoot() : sec === "valuation" ? belongsBox : null),
    rail: index, railProduct: { name: line.name, type: line.new_sales_of ? "New sales of " + line.new_sales_of : m.productLabel(line.product) },
    finishPanel: (errors) => ready.set({ errors }),
    // The page's Save also writes the reserve rows (the model's file).
    beforeSave: async (wrote) => (!reins.savePresets || (await reins.savePresets(wrote)) !== false) && reserve.save(wrote), hasDrafts: () => !!(reins.hasPresets && reins.hasPresets()) || reserve.dirty(),
    // The strategy page reads the in-force file through the sources
    // (SPEC_C3), read again once the file is saved: the strategies it holds
    // are checked against the basis as saved.
    // A save that made or removed the new sales' line draws the page afresh.
    inforce: srcs.link, afterWrite: () => { srcs.reload(); if (sales && sales.takeReloaded()) setTimeout(reroute, 0); },
    // A listed section's sub-page (a strategy's) names its item in the
    // crumb and title, and has a ⋯ menu (Remove).
    retitle: () => reframe(), onSearched: () => reframe(), frameMenu: (items) => page && page.frame && page.frame.menu(items),
    fieldExtra: (f) => (f.key === "eti_election" ? note.el : backLinks[f.key] || null),
    onChange: () => { if (form) { note.setValues(form.values()); zero.setValues(form.values()); } srcs.refresh(); if (page) page.drawRail(); },
    top: () => h("div", { class: "stack" }, ready.el, classes.el, zero.el),
    actions: () => {
      const rm = whileRunning(button("Remove", async () => {
        if (await removeLine(line.name)) { shell.setDirty(false); location.hash = "#/liabilities/products"; }
      }, "small", { id: "remove-product" }));
      rm.classList.toggle("hidden", onItem());
      return [rm];
    },
  });
  if (!shown()) { unroute(); return; }
  form = page.form;
  ready.redraw();
  reins.opened();
  // The item's name, now the values are read (a strategy's sub-page).
  if (at.sub) { reframe(); form.redraw(); }
  srcs.setForm(form);
  footFor();
  note.setValues(form.values());
  zero.setValues(form.values());
  zero.setFirst(isFirst());
  page.drawRail();
  const leave = page.leave;
  return { ...page, go, leave: () => { unroute(); leave(); },
    // within: a route to this line's page stays on it (same document).
    // A route asking for a fresh page (?attached=1 after a file is
    // chosen, ?full=1) draws it afresh.
    // So does leaving one (its note on what was matched is shown once).
    within: (hash) => (hash.split("?")[0] === base || hash.split("?")[0].startsWith(base + "/")) && !/[?&](attached|full)=/.test(hash) && q1.get("attached") !== "1" };
});

// A product's treaties (#/doc/reinsurance/<path>?line=<line>[&new=1]): the
// treaty editor, back to the product; a new file becomes the line's once it
// is saved and loads.
export async function openTreaties(path, lineName, isNew) {
  const shown = shell.opened();
  const m = await model();
  if (!shown()) return;
  const line = m.lines.find((l) => l.name === lineName);
  if (!line) throw new Error("The model has no product " + lineName + ".");
  return openDocument({
    kind: "reinsurance", path, name: basename(path),
    crumbs: [{ label: line.name, href: "#/product/" + enc(line.name) + "/reinsurance" }, { label: "Treaties" }],
    back: { href: "#/product/" + enc(line.name) + "/reinsurance", label: "Back to " + line.name },
    attach: async () => {
      if (!isNew) return true;
      const reinsurance = relTo(m.dir, path);
      if (!(await saveLines(m, m.lines.map(l => l === line ? { ...l, reinsurance } : l)))) return false;
      line.reinsurance = reinsurance;
      return true;
    },
    afterSave: () => {
      if (isNew) location.hash = "#/product/" + enc(line.name) + "/reinsurance";
    },
  });
}
