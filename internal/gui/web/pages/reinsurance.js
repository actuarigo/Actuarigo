// pages/reinsurance.js: the product page's Reinsurance section (SPEC_46).
// A product that takes YRT (the feature table's forms, served in the
// schema's reinsurance_products) gets the life view: the line's NAR basis
// picker (one for every YRT treaty on the line), a ladder of bands, each
// split between its treaties and You, with the most you keep on one life
// and a Reinsurers panel; one that does not, the annuity view: a card per
// treaty and who holds what of the cash flows and the reserve. What the
// ladder and the stack draw is the engine's (SPEC_R3): the line's treaty
// set is sent to api.reinsuranceCheck, which answers with the ladders (the
// engine's bands, each with its shares added up and whether it is
// over-full), the engine's errors for the line, each shown next to the
// treaty or band it names (the line's at the top), and Check a policy's
// amounts; a preset's or the drawer's treaties are checked the same way
// before they are saved. Add treaty offers presets, then their terms.
// Save and check writes the staged treaties. Something else is a short
// interview. Each treaty opens in a drawer
// showing only its inputs. Check a policy illustrates the amounts held at
// a few amounts, as the engine cedes them. The
// first treaty writes reinsurance_<line>.yaml next to the projection and
// names it on the line; a line naming a list of files edits its own file
// (the first that is not a deal), the others shown read only. The footer
// names the files, with Edit as text (Advanced): today's treaty editor.
// The route's ?treaty=<name>&field=<key> (the magnifier's treaty fields)
// opens that treaty's drawer at the field.
//
// Shared deals (SPEC_47): with other products in the model, Add treaty
// first asks which products the treaty covers; ticking others makes it a
// deal, written once in deals/<name>.yaml and named first on each ticked
// product (its allowance by product: the most common in the file, the
// others as that product's allowance_overrides). Join an existing deal
// links one. A deal's treaties carry a Shared deal badge and open in the
// same drawer, with a banner naming every product it applies to, the
// allowance by product, and Take this product out of the deal.

import { api } from "../api.js";
import { shell } from "../shell.js";
import { h, button, field, fill, toast, modal, basename, dirname, resolvePath, clone, num, decimalText, typing, showKept, checkNumber, pickFile, tableChoices, browseTable } from "../ui.js";
import { itemsMoved } from "../mistyped.js";
import { one, flat, same, editor } from "../form.js";
import { variesEditor, varyWhole } from "../varies.js";
import { segmented } from "../widgets.js";
import { heldDraw, losePick, pickPending, pickLanding, tookAway, wasAway, NOT_TAKEN } from "../picker.js";
import { masterSwitch, kgroup, listRows, readback, row, numRow, dropdown, note, fileNote, menuAt, sourceField, sourceMenu, tablePages } from "../kit.js";
import { itemKit, leafRow } from "../itempage.js";
import { inforceColumns, readColumn, attrColumn } from "../widgets.js";
import { treatyFiles, treatyNames } from "../model.js";
import { saveLines } from "./assumptions.js";
import {
  YRT, COINSURANCE, MODCO, ceding, layered, label, amount, pct,
  rateWord, summary, newName, nameError, presetsFor, missingInputs,
  presets, choicesFor, dealView, DEAL_ANNUITY_NOTE, offered, takesTreaty, coversWord, dealSlug, splitAllowance, andList,
} from "../treaties.js";

const enc = encodeURIComponent;
const has = (v) => v !== undefined && v !== null && v !== "";
// A treaty's recapture (after a policy year or on a date) and its fees.
const FEE_KEYS = ["recapture_fee", "recapture_fee_pct_of_ceded_reserve"];
const COMMISSION_KEYS = ["initial_ceding_commission", "initial_ceding_commission_pct_of_ceded_reserve"];
const recaptures = (t) => has(t.recapture_after_policy_year) || has(t.recapture_date);
const holdsFee = (t) => FEE_KEYS.some((k) => has(t[k]));
// amountWords are what the amounts under keys hold, in words: "of 0.05",
// "from fee.csv", "varying by policy".
const amountWords = (t, keys) => andList(keys.filter((k) => has(t[k])).map((k) => {
  const x = one(t[k]);
  if (typeof x === "number") return "of " + decimalText(x);
  const raw = (Array.isArray(t[k]) && t[k].length === 1 && t[k][0].raw) || {};
  return raw.from_table ? "from " + basename(raw.from_table) : raw.from_inforce ? "read from the in-force file" : "varying by policy";
}));

// treatyHref is today's treaty editor of a file (new: not yet the line's).
export const treatyHref = (path, line, isNew) => "#/doc/reinsurance/" + enc(path) + "?line=" + enc(line) + (isNew ? "&new=1" : "");

// relTo writes an absolute path relative to a folder (with ../ when it is
// beside it); a relative path is kept as typed.
function relTo(dir, p) {
  if (!p || !/^([A-Za-z]:)?[\\/]/.test(p)) return p;
  const a = dir.replace(/[\\/]+$/, "").split(/[\\/]/), b = p.split(/[\\/]/);
  let i = 0;
  while (i < a.length && i < b.length && a[i] === b[i]) i++;
  if (i < 2) return p;
  return [...a.slice(i).map(() => ".."), ...b.slice(i)].join("/");
}

// infoOf is a product type's reinsurance entry (the schema's
// reinsurance_products, from the feature table); viewOf its view: life
// when it takes YRT, else annuity.
const infoOf = (m, product) => (m.schema.reinsurance_products || {})[product] || { forms: [] };
const viewOf = (m, product) => ((infoOf(m, product).forms || []).includes(YRT) ? "life" : "annuity");

// productsOf are the model's lines naming a treaty file, in the model's
// order (a linked new-sales line's treaties are its parent's): {line,
// product, view}.
function productsOf(m, path) {
  return m.lines.filter((l) => !l.new_sales_of && treatyFiles(l.reinsurance).some((rel) => resolvePath(m.dir, rel) === path))
    .map((l) => ({ line: l.name, product: l.product, view: viewOf(m, l.product) }));
}

// linkItems are a line's reinsurance key as a list's items (a path, or
// {file, allowance_overrides}); linkFile an item's file.
const linkItems = (v) => (Array.isArray(v) ? v.slice() : treatyFiles(v));
const linkFile = (it) => (it && typeof it === "object" ? it.file : it);

// linkOf is a line's item naming a treaty file (undefined: none).
const linkOf = (m, line, path) => linkItems(line.reinsurance).find((it) => resolvePath(m.dir, linkFile(it)) === path);

// overrideOf is a line's allowance override of a treaty of a file.
function overrideOf(m, line, path, name) {
  const it = linkOf(m, line, path);
  return it && typeof it === "object" && it.allowance_overrides ? it.allowance_overrides[name] : undefined;
}

// setOverride writes (value undefined: drops) a line's allowance override
// of a treaty of a file, on its link: a link left with none is its path
// again, and a line naming the file alone keeps its one-file form when it
// has none. Reports whether the line changed.
function setOverride(m, line, path, name, value) {
  const cur = line.reinsurance;
  const items = linkItems(cur);
  const i = items.findIndex((it) => resolvePath(m.dir, linkFile(it)) === path);
  if (i < 0) return false;
  const it = items[i];
  const ov = { ...((typeof it === "object" && it.allowance_overrides) || {}) };
  const before = JSON.stringify(ov);
  if (value === undefined) delete ov[name];
  else ov[name] = value;
  if (JSON.stringify(ov) === before) return false;
  items[i] = Object.keys(ov).length ? { ...(typeof it === "object" ? it : {}), file: linkFile(it), allowance_overrides: ov } : linkFile(it);
  line.reinsurance = !Array.isArray(cur) && items.length === 1 && typeof items[0] === "string" ? items[0] : items;
  return true;
}

// unlink takes a treaty file off a line (a key left naming none is
// dropped).
function unlink(m, line, path) {
  const left = linkItems(line.reinsurance).filter((it) => resolvePath(m.dir, linkFile(it)) !== path);
  if (left.length) line.reinsurance = Array.isArray(line.reinsurance) ? left : left[0];
  else delete line.reinsurance;
}

// tagOf is a product's Life or Annuity tag.
const tagOf = (view) => h("span", { class: "tag " + (view === "life" ? "life" : "annuity"), text: view === "life" ? "Life" : "Annuity" });

// dealBadge is a deal's treaties' badge: Shared deal · n products.
const dealBadge = (file) => h("span", { class: "tag deal", "data-deal-badge": file.deal, title: file.deal + ": " + file.products.map((p) => p.line).join(", "),
  text: "Shared deal · " + file.products.length + " product" + (file.products.length === 1 ? "" : "s") });

// dealResultsHref is the latest run's reinsurance_deals.csv, a deal's rows.
export const dealResultsHref = (deal) => "#/outputs/latest?file=reinsurance_deals.csv&deal=" + enc(deal);

const RETAINED_NOTE = "Ceded from what the company keeps after coinsurance.";

const ANNUITY_NOTE = "Annuities share cash flows and the reserve; there is no face amount, so YRT and retentions don't apply here.";

// reinsuranceSection is the section's element; it reads the line's treaty
// files and draws itself when they come. box.at(sub, hooks) is the page
// for the route's sub-page ("" the section, "<n>" the line's n-th treaty,
// one past the last a new treaty not saved yet), its save hook added
// through hooks.beforeSave; box.itemName(n) a treaty's name, for the
// frame. opts: {href(sub), show(sub) (the route replaced, the page drawn),
// frameMenu(items), retitle()}.
export function reinsuranceSection(m, line, opts = {}) {
  const box = h("div", { class: "reins", id: "reinsurance" });
  box.at = () => box;
  box.itemName = () => "";
  box.opened = () => {};
  if (line.new_sales_of) {
    // A linked line's treaties are its parent's.
    fill(box, kgroup("Treaties", row("Treaty file", h("span", { class: "val" }, treatyNames(line.reinsurance)
      ? h("code", { text: treatyNames(line.reinsurance), title: treatyFiles(line.reinsurance).join("\n") }) : "Not reinsured"),
    { note: "As " + line.new_sales_of + ", whose new sales these are" })));
    return box;
  }
  const info = (m.schema.reinsurance_products || {})[line.product] || { forms: [] };
  const q = new URLSearchParams(location.hash.split("?")[1] || "");
  const fields = (((m.schema.kinds.reinsurance.fields.find((f) => f.key === "treaties") || {}).item) || []);
  const env = { m, line, info, view: (info.forms || []).includes(YRT) ? "life" : "annuity", box, files: [], own: null, summary: null, check: null,
    item: Object.fromEntries(fields.map((f) => [f.key, f])), fields, opts, sub: "", loaded: false, ed: null, draft: null, presets: [], left: new Map(), focus: null,
    route: q.get("treaty") ? { treaty: q.get("treaty"), field: q.get("field") } : null, sample: null };
  box.dataset.view = env.view;
  fill(box, h("p", { class: "muted small", text: "Reading the treaties…" }));
  api.summary({ line: line.name }).then((s) => { env.summary = s; }).catch(() => {});
  box.at = (sub, hooks) => {
    const was = env.sub;
    // <n>, a treaty's page; <n>/table:<key>, one of its lists' table page
    // (TB4: tablepage.js on the treaty's key, treaty.<key>).
    const sm = /^(\d+)(?:\/table:([A-Za-z0-9_]+))?$/.exec(sub || "");
    env.sub = sm ? sm[1] : "";
    env.table = sm && sm[2] ? sm[2] : "";
    if (was !== env.sub) {
      leaveTreaty(env);
    }
    // The page's Save: a table page's own write first (its list set back in
    // the treaty), then the treaty.
    env.tableSaves = [];
    env.open = hooks && hooks.open;
    if (hooks && hooks.beforeSave) hooks.beforeSave(async ({ wrote = [] } = {}) => {
      // A new treaty whose page is open again is still there to save.
      const dropped = [...env.left].filter(([k]) => k !== env.ed?.at.draft).map(([, x]) => x);
      if (dropped.length) {
        const added = dropped.filter((x) => x.isNew);
        shell.banner("bad", "Not saved:", [`The changes to ${droppedNames(dropped)} were dropped when ${dropped.length > 1 ? "their pages were" : "its page was"} left.` +
          (added.length ? ` To keep ${droppedNames(added)}, add ${added.length > 1 ? "them" : "it"} again.` : "") + " Save again to save the rest."]);
        env.left.clear();
        return false;
      }
      for (const fn of env.tableSaves) if ((await fn({ wrote })) === false) return false;
      return saveTreaty(env, wrote);
    });
    if (env.loaded) draw(env);
    return box;
  };
  box.on = () => reinsOn(env);
  box.savePresets = (wrote) => savePresets(env, wrote);
  box.hasPresets = () => env.presets.length > 0;
  box.opened = () => {
    env.opened = true;
    if (env.pending) { const to = env.pending; env.pending = null; env.opts.show(to); }
  };
  // tableTitle is a treaty table page's title: its field's label.
  box.tableTitle = (key) => TABLE_KEYS[key] || key;
  box.itemName = (n) => {
    const list = listed(env);
    const i = Number(n);
    if (i < list.length) return list[i].t.name || "Treaty " + (i + 1);
    return i === list.length && env.draft ? env.draft.name || "New treaty" : "";
  };
  reload(env);
  return box;
}

// load reads the line's treaty files: each {rel, path, item (the line's
// list item), doc, values, deal, readOnly}; own is the file new treaties go
// in (null until the first is written).
async function load(env) {
  const { m, line } = env;
  const items = Array.isArray(line.reinsurance) ? line.reinsurance : treatyFiles(line.reinsurance);
  const files = [];
  for (const it of items) {
    const rel = typeof it === "string" ? it : it && it.file;
    if (!rel) continue;
    const path = resolvePath(m.dir, rel);
    const doc = await api.doc("reinsurance", path, "", true).catch((e) => ({ error: e.message, errors: [] }));
    const values = doc.values ? clone(doc.values) : { treaties: [] };
    if (!Array.isArray(values.treaties)) values.treaties = [];
    // A deal is edited in its treaties' drawers, for every product it
    // covers; its bars and the Reinsurers panel show it only.
    const deal = values.deal || "";
    const why = doc.error ? "it cannot be read" : doc.extends_path ? `based on ${basename(doc.extends_path)}` : "";
    files.push({ rel, path, item: it, doc, values, deal, products: deal ? productsOf(m, path) : [], readOnly: !!why, why });
  }
  env.files = files;
  env.own = files.find((f) => !f.readOnly && !f.deal) || null;
}

async function reload(env, generation, destination, confirmed) {
  await load(env);
  // A failed readback must not detach a submitted preset. The successful
  // POST supplies its file-local baseline until the next read succeeds.
  if (confirmed) {
    const f = env.files.find(x => x.path === confirmed.path);
    if (f && (f.doc.error || !f.doc.exists || !f.doc.values || !Array.isArray(f.doc.values.treaties))) {
      f.values = confirmed.values;
      f.deal = f.values.deal || "";
      f.readOnly = false;
      f.why = "";
      if (!f.deal) env.own = f;
    }
  }
  // Once the page has shown treaties it stays On until switched off here:
  // removing the last treaty leaves the section On, empty.
  if (env.files.length) env.forced = true;
  env.check = await engineCheck(env);
  env.loaded = true;
  // A new treaty appends to one file, possibly before other files in
  // the combined list. Only the submitted file and local slot identify it.
  const ed = env.ed;
  const slot = destination || (ed?.at.file && { path: ed.at.file.path, i: ed.at.i });
  const entries = all(env);
  const n = slot ? entries.findIndex(x => x.file.path === slot.path && x.i === slot.i) : -1;
  const move = destination && location.hash === destination.route && env.box.isConnected && n >= 0 && String(n) !== env.sub;
  if (generation !== undefined && generation !== shell.editGeneration && ed) {
    // Keep the live controls (including any table hook) and their draft.
    // Compare the next save with what actually reached disk, even when
    // the user typed the original value back or the treaty was just added.
    const at = entries[n];
    if (at) {
      ed.n = n;
      ed.orig = at.t;
      ed.at = at;
      ed.file = at.file;
      ed.key = at.file.path + "|" + at.i;
      ed.isNew = false;
      if (ed.deal) {
        ed.deal = at.file;
        ed.alw0 = allowanceByProduct(env.m, at.file, at.t);
      }
    }
    if (move) {
      env.sub = String(n); // the same editor under its persisted route
      go(env, env.sub + (env.table ? "/table:" + env.table : ""));
    }
    return;
  }
  env.ed = null;
  if (move) go(env, String(n) + (env.table ? "/table:" + env.table : ""));
  else draw(env);
  // The product's "Before this product can run" lists what the engine
  // refuses (product.js readiness).
  document.dispatchEvent(new CustomEvent("treaty-check", { detail: { line: env.line.name, errors: env.check ? env.check.errors.map((e) => e.text) : [] } }));
}

// ---- the engine's check -------------------------------------------------

// engineCheck is the engine's verdict on the line's treaties as saved
// (face: Check a policy's amounts at it too); null when it cannot be had.
const engineCheck = (env, face) => api.reinsuranceCheck({ line: env.line.name, ...(face ? { face } : {}) }).catch(() => null);

// newFilePath is where the line's first file of its own will be written.
const newFilePath = (env) => env.m.dir + "/reinsurance_" + env.line.name + ".yaml";

// checkWith is the engine's verdict on the line's treaties with a file's
// replaced by treaties (file null: the line's new file), not saved yet.
function checkWith(env, file, treaties) {
  const files = env.files.map((f) => ({ path: f.path, ...(f === file ? { values: { ...f.values, treaties } } : {}) }));
  if (!file) files.push({ path: newFilePath(env), values: { treaties } });
  return api.reinsuranceCheck({ line: env.line.name, files }).catch(() => null);
}

// newErrors are the errors of a check not already in the line's (base).
const newErrors = (base, next) => (next ? next.errors : []).filter((e) => !(base ? base.errors : []).some((b) => b.text === e.text));

// messageBox is an engine message as the section shows it.
const messageBox = (e, attrs) => h("p", { class: "help warn engine-error", "data-engine-error": "", ...attrs, text: e.text });

// lineBasis is the NAR basis a new YRT treaty on the line is written with:
// the one the line's YRT treaties share, else the product's default; ""
// for the default where it is written as no key (a traditional product).
function lineBasis(env) {
  const info = env.info;
  const bases = [...new Set(all(env).filter((x) => x.t.form === YRT).map((x) => x.t.nar_basis || (info.nar_always ? "" : info.nar_basis)))];
  const b = bases.length === 1 && bases[0] ? bases[0] : info.nar_basis;
  return !info.nar_always && b === info.nar_basis ? "" : b || "";
}

// lineRules gives a file's YRT treaties what the line requires (SPEC_R0,
// decisions 2 and 5): beside coinsurance or modco on the line,
// applies_to_retained; on an account value product, the line's NAR basis
// on one that has none. A deal's file, shared with other products, is
// written as given.
function lineRules(env, file, treaties) {
  if (file && file.deal) return treaties;
  const cedes = all(env).some((x) => x.file !== file && ceding(x.t)) || treaties.some(ceding);
  return treaties.map((t) => {
    if (t.form !== YRT) return t;
    const out = { ...t };
    if (cedes && out.applies_to_retained !== true) out.applies_to_retained = true;
    if (env.info.nar_always && !has(out.nar_basis)) out.nar_basis = lineBasis(env) || env.info.nar_basis;
    return out;
  });
}

// all are the line's treaties in the order they apply: {t, file, i}.
const all = (env) => env.files.flatMap((file) => file.values.treaties.map((t, i) => ({ t, file, i })));

// Presets appear beside saved treaties, without joining the list of files
// the product uses. The working copies are kept across its sub-pages.
const listed = (env) => [...all(env), ...env.presets.map((t, i) => ({ t, i, preset: true }))];

// ---- the section page (UI01_4c, on the kit) --------------------------------

// go shows treaty sub's page (opts.show, in place of the route) once the
// product page has opened (box.opened): a route asked for while it opens
// (?treaty=) waits for it.
function go(env, sub) {
  if (env.opened) env.opts.show(sub);
  else env.pending = sub;
}

// draw draws the route's page: the section's, or a treaty's sub-page.
function draw(env) {
  if (env.route) {
    // ?treaty=<name>&field=<key> (the magnifier's treaty fields): that
    // treaty's page, at the field.
    const r = env.route;
    env.route = null;
    clearRoute();
    const i = all(env).findIndex((x) => x.t.name === r.treaty);
    if (r.field === "nar_basis" || i >= 0) {
      const n = i >= 0 ? i : all(env).findIndex((x) => x.t.form === YRT);
      if (n >= 0) { env.focus = { sub: String(n), key: r.field }; go(env, String(n)); return; }
    }
  }
  const n = env.sub === "" ? -1 : Number(env.sub);
  const list = listed(env);
  // The frame names the treaty once the files are read.
  if (n >= 0 && env.opts.retitle) env.opts.retitle();
  if (n >= 0 && (n < list.length || (n === list.length && env.draft))) fill(env.box, env.table && TABLE_KEYS[env.table] ? treatyTablePage(env, n, env.table) : treatyPage(env, n));
  else {
    if (env.opts.frameMenu) env.opts.frameMenu(null);
    fill(env.box, sectionKit(env));
  }
  // The key a route asked for (a search, an error) on treaty n's page:
  // kept while that page is drawn again; another treaty's page drops it.
  if (env.focus && n >= 0 && env.focus.sub !== env.sub) env.focus = null;
  const k = env.focus && n >= 0 ? env.focus.key : null;
  if (k) {
    const at = env.box.querySelector(`[data-keys~="${CSS.escape(k)}"]`);
    if (at) {
      at.classList.add("focus");
      if (!at.dataset.focused) setTimeout(() => { at.scrollIntoView({ block: "center" }); (at.querySelector("input, select, textarea, button") || at).focus(); }, 0);
      at.dataset.focused = "1";
    }
  }
}

// errorNotes are the engine's messages for the line (files that do not
// load first), each a note.
function errorNotes(env, which) {
  const chk = env.check;
  const out = [];
  for (const f of env.files) {
    const errs = chk ? chk.errors.filter((e) => e.file === f.path).map((e) => e.text) : f.doc.error ? [f.doc.error] : f.doc.errors || [];
    if (errs.length) out.push((errs.some((x) => /cannot be (found|read)|no such file/.test(x)) ? fileNote : (...c) => note("err", ...c))(h("span", { class: "reins-errors", "data-file": basename(f.path), text: `${basename(f.path)} does not load: ${errs.join("; ")}` })));
  }
  for (const e of chk ? chk.errors.filter((x) => !x.file && which(x)) : []) out.push(note("err", messageBox(e, e.treaty ? { "data-treaty-error": e.treaty } : {})));
  return out;
}

// sectionKit is the section page: the treaty file, the treaties as list
// rows (a sub-page each) and Add treaty, the share stack on one policy
// (life) or per 100 of the block (annuity), and the read-back.
function sectionKit(env) {
  const list = listed(env);
  const sw = reinsSwitch(env);
  if (!reinsOn(env)) return [sw];
  const out = [sw, h("div", { id: "reins-line-errors" }, errorNotes(env, () => true))];
  if (env.view === "annuity") out.push(h("p", { class: "muted small lnote", id: "reins-annuity-note", text: ANNUITY_NOTE }));
  out.push(kgroup("", fileRow(env)));
  const rows = listRows({ name: "treaties", addLabel: "Add treaty", onAdd: () => addTreaty(env),
    items: list.map((x, i) => ({ name: x.t.name || "Treaty " + (i + 1), line: summary(x.t), href: env.opts.href(String(i)),
      state: x.file?.deal ? "Shared deal" : x.file?.readOnly ? basename(x.file.path) : "" })) });
  rows.querySelectorAll("a.row").forEach((r, i) => { if (list[i]?.file?.deal) r.dataset.dealBadge = list[i].file.deal; });
  const addBtn = rows.querySelector(".addrow");
  if (addBtn) addBtn.id = "add-treaty";
  out.push(h("section", { class: "kgroup", "data-group": "Treaties", id: "reins-list" }, h("div", { class: "gh", text: "Treaties" }), rows));
  const chk = env.check;
  if (chk && chk.varies && chk.varies.length) {
    out.push(note("warn", h("span", { id: "reins-varies", "data-list-reason": "varies",
      text: variesNote(chk) })));
  }
  const saved = all(env);
  if (saved.length) out.push(env.view === "life" ? policyStack(env, saved) : blockStack(env, saved));
  if (list.length) out.push(kgroup("Read-back", readback(h("span", { "data-readback": "reinsurance" }, sectionWords(env, list)))));
  return out;
}

// reinsOn: Reinsurance is On while the line names a treaty file, or the
// switch was turned on here (a new product opens Off). The link lives on the
// line in the projection file, so Off is the line naming no treaty file;
// the treaty files stay on disk.
export const reinsOn = (env) => env.forced || treatyFiles(env.line.reinsurance).length > 0;

// otherProjections are the names of the other projections that run the line
// from a projection file of their own (so Off here leaves their link).
async function otherProjections(line) {
  const r = await api.projections(true).catch(() => null);
  const ps = (r && r.projections) || [];
  const cur = ps.find((p) => p.current);
  return ps.filter((p) => !p.current && (!cur || p.projection_file !== cur.projection_file) && (!(p.lines || []).length || p.lines.includes(line.name))).map((p) => p.name);
}

// reinsSwitch is the section's master switch, the kit's. Turning it off
// asks first when the line names treaty files; only the product's link goes.
function reinsSwitch(env) {
  const { m, line } = env;
  return masterSwitch({ name: "reinsurance", label: "Reinsurance", on: reinsOn(env), onChange: async (on) => {
    if (on) { env.forced = true; if (env.opts.onState) env.opts.onState(); draw(env); return; }
    const named = treatyFiles(line.reinsurance);
    if (named.length) {
      // Each projection chooses its own: other projections running this
      // product from a projection file of their own keep their setting.
      const others = await otherProjections(line);
      const ok = await modal({ title: "Turn off Reinsurance?", body: h("div", { class: "stack", id: "turn-off" },
        h("p", { text: "This product stops using its treaty files:" }),
        h("ul", { class: "plain small held" }, named.map((f) => h("li", { text: basename(f) }))),
        h("p", { text: "The files themselves are kept; only this product's link to them goes." }),
        others.length ? h("p", { id: "turn-off-others", text: `Only this projection stops reinsuring it; ${others.join(" and ")} ${others.length === 1 ? "keeps its own" : "keep their own"} setting.` }) : null),
      actions: [{ label: "Cancel" }, { label: "Turn off", primary: true, value: true }] });
      if (!ok) { draw(env); return; }
      delete line.reinsurance;
      if (!(await saveLines(m, m.lines))) { await reload(env); return; }
      shell.changed();
    }
    env.forced = false;
    env.presets = [];
    if (env.opts.onState) env.opts.onState();
    named.length ? await reload(env) : draw(env);
  } });
}

// fileRow is the Treaty file row: the files the line names and a chevron
// to pick another, or edit one as text.
function fileRow(env) {
  const { m, line } = env;
  const names = env.files.map((f) => basename(f.path) + (f.readOnly ? ` (${f.why}, shown here, not edited)` : f.deal ? ` (the deal ${f.deal})` : ""));
  const pick = async (anchor) => {
    const items = [{ label: "Choose a treaty file…", value: "pick" }];
    if (env.own) items.push({ label: "Edit " + basename(env.own.path) + " as text", value: "text" });
    if (Array.isArray(line.reinsurance)) items.push({ label: "Edit the list of files", value: "list" });
    if (env.files.length) items.push({ rule: true }, { label: "Not reinsured", value: "none" });
    menuAt(anchor, items, async (v) => {
      if (v === "text") location.hash = treatyHref(env.own.path, line.name);
      else if (v === "list") location.hash = "#/doc/projection/" + enc(m.st.projection);
      else if (v === "none") { for (const f of env.files.slice()) await stopReinsuring(env, f); }
      else if (v === "pick") {
        const p = await pickFile({ start: m.dir + "/", title: "Treaty file for " + line.name });
        if (!p) return;
        line.reinsurance = relTo(m.dir, p);
        if (await saveLines(m, m.lines)) { toast("Reinsured: " + basename(p)); shell.changed(); }
        await reload(env);
      }
    });
  };
  const btn = h("a", { href: "#", class: "row link-row", id: "reins-file", "data-keys": "file", onclick: (e) => { e.preventDefault(); pick(e.currentTarget); } },
    h("span", { class: "lbl" }, h("span", { text: "Treaty file" })), h("span", { class: "val", id: "reins-foot", text: names.length ? names.join(", ") : "Not reinsured" }),
    h("span", { class: "chev", "aria-hidden": "true", text: "›" }));
  return btn;
}

// sectionWords is the section's read-back: each treaty in words, and the
// most kept on one life (the engine's).
function sectionWords(env, list) {
  const out = list.map((x) => h("span", { "data-treaty-words": x.t.name }, h("strong", { text: x.t.name }), ": " + summary(x.t) + ". "));
  if (env.check && env.check.most) out.push(h("span", { class: "most", id: "reins-most", text: env.check.most + "." }));
  return out;
}

// policyStack is "On a <size> policy": what each reinsurer holds of one
// policy and what the company keeps, as the engine cedes it, at one of the
// engine's sample faces (the largest first) or one typed.
function policyStack(env, list) {
  const chk = env.check;
  const box = h("div", { class: "group", id: "check-policy" });
  const sec = h("section", { class: "kgroup", "data-group": "On a policy", id: "reins-stack" }, h("div", { class: "gh", id: "stack-head", text: "On a policy" }), box);
  if (!chk || chk.varies.length || !chk.samples || !chk.samples.length) {
    fill(box, h("div", { class: "row" }, h("span", { class: "muted small", "data-list-reason": chk && chk.varies.length ? "varies" : "load",
      text: chk && chk.varies.length ? "Not drawn: a share varies by policy, so the amounts depend on the policy." : "Not drawn: the treaties do not load." })));
    return sec;
  }
  const faces = chk.samples;
  const show = async (x) => {
    env.sample = x;
    sec.querySelector(".gh").textContent = "On a " + amount(x) + " policy";
    const r = await engineCheck(env, x);
    if (env.sample !== x || !r || !r.held) return;
    const held = r.held;
    const segs = held.rows.map((p) => ({ w: p.share, cls: color(list, (list.find((t) => label(t.t) === p.label || t.t.name === p.label) || {}).t), label: p.label + " " + amount(Math.round(p.amount)), share: p.share, said: true,
      treaty: (list.find((t) => t.t.name === p.label || label(t.t) === p.label) || {}).t }));
    segs.unshift({ w: held.kept.share, cls: "you", label: "Kept " + amount(Math.round(held.kept.amount)), share: held.kept.share, said: true });
    fill(table, bar(env, list, segs), h("table", { class: "data", id: "check-table", "data-face": String(x) }, h("tbody", {}, [...held.rows, held.kept].map((p) => h("tr", { "data-holder": p.label },
      h("td", { text: p.label }), h("td", { class: "num", "data-amount": "", text: amount(Math.round(p.amount * 100) / 100) }), h("td", { class: "num", text: pct(p.share) }))))));
  };
  const table = h("div", { class: "stackbox" });
  const custom = h("input", { type: "text", inputMode: "decimal", "aria-label": "Face amount", placeholder: "another face", onchange: () => { const v = checkNumber(custom); if (v > 0) show(v); } });
  const at = env.sample && faces.includes(env.sample) ? env.sample : faces[faces.length - 1];
  fill(box, h("div", { class: "row wide" }, table),
    row("Face", h("span", { class: "kface" }, segmented("Face", faces.map((x) => [x, amount(x)]), at, (x) => show(x)), custom), { key: "face" }));
  show(env.sample && !faces.includes(env.sample) ? env.sample : at);
  return sec;
}

// blockStack is the annuity view's stack: who holds what of the cash flows
// and the reserve, per 100 of the block, as the engine splits it.
function blockStack(env, list) {
  const chk = env.check;
  const stack = chk && chk.stack;
  const body = [];
  if (!stack) {
    body.push(h("div", { class: "row" }, h("span", { class: "muted small", "data-list-reason": chk && chk.varies.length ? "varies" : "load",
      text: chk && chk.varies.length ? "Who holds what is not drawn: a share varies by policy." : "Not drawn: the treaties do not load." })));
  } else {
    const shared = stack.treaties.map((p) => ({ ...p, t: (list.find((x) => x.t.name === p.name) || {}).t })).filter((p) => p.t);
    const flows = [...shared.map(({ t, share }) => ({ w: share, cls: color(list, t), label: label(t), share, treaty: t })), { w: stack.kept, cls: "you", label: "You", share: stack.kept }];
    const reserve = shared.map(({ t, share }) => {
      const n = amount(share * 100);
      const rate = t.form === MODCO && has(t.modco_rate) ? " · earns it " + rateWord(t.modco_rate) : "";
      return t.form === MODCO ? { w: share, cls: "withheld " + color(list, t), label: `You hold ${n} for ${label(t)}${rate}`, share, treaty: t, said: true }
        : { w: share, cls: color(list, t), label: `${label(t)} holds ${n}`, share, treaty: t, said: true };
    });
    reserve.push({ w: stack.kept, cls: "you", label: "You hold " + amount(stack.kept * 100), share: stack.kept, said: true });
    body.push(h("div", { class: "row wide", id: "who-holds" }, h("div", { class: "stackbox" },
      h("div", { class: "small muted", text: "Premiums, surrenders, deaths and annuitizations" }), bar(env, list, flows),
      h("div", { class: "small muted", text: "The reserve and its assets" }), h("div", { id: "reserve-bar" }, bar(env, list, reserve)))));
  }
  return h("section", { class: "kgroup", "data-group": "Per 100 of the block", id: "share-stack" }, h("div", { class: "gh", text: "Per 100 of the block" }), h("div", { class: "group" }, body));
}

// openTreaty opens a treaty's page (at: {t, file, i} or {draft}); opts.focus
// a key to land on.
function openTreatyPage(env, at, opts = {}) {
  if (!at) return;
  const list = listed(env);
  const focus = (sub) => { env.focus = opts.focus ? { sub, key: opts.focus } : null; };
  if (at.draft) {
    focus(String(list.length));
    env.draft = clone(at.draft);
    env.draftNamed = opts.named !== false;
    env.draftFilled = !!opts.filled;
    env.ed = null;
    location.hash = env.opts.href(String(list.length));
    return;
  }
  const n = list.findIndex((x) => x.file === at.file && x.i === at.i);
  focus(String(n));
  if (n >= 0) location.hash = env.opts.href(String(n));
}
const openTreaty = (env, list, t) => openTreatyPage(env, list.find((x) => x.t === t));

// ---- a treaty's page ------------------------------------------------------

// edOf is the page's working copy of treaty n (the line's n-th, or the
// draft one past the last), kept while the page is on it.
function edOf(env, n) {
  const list = listed(env);
  const at = list[n] || { draft: env.draft };
  const key = at.preset ? "preset|" + at.i : at.draft ? "draft" : at.file.path + "|" + at.i;
  if (env.ed && env.ed.key === key) return env.ed;
  const isNew = !!(at.draft || at.preset);
  const file = isNew ? env.own : at.file;
  const readOnly = !isNew && at.file.readOnly;
  const orig = isNew ? null : at.t;
  const t = at.preset ? at.t : clone(isNew ? at.draft : orig);
  const deal = !isNew && !readOnly && at.file.deal ? at.file : null;
  env.ed = { key, env, at, n, isNew, file, readOnly, orig, t, others: list.filter((x) => x.t !== (orig || t)).map((x) => x.t), deal, named: !!at.preset || !isNew || env.draftNamed !== false,
    dir: file ? dirname(file.path) : env.m.dir, view: deal && deal.products.length ? dealView(deal.products) : env.view, dealName: deal ? deal.deal : "",
    alw: deal ? allowanceByProduct(env.m, deal, orig) : null, units: {}, live: null };
  env.ed.alw0 = env.ed.alw && clone(env.ed.alw);
  return env.ed;
}

// changed reports whether the page's treaty differs from the file's.
const changed = (ed) => ed.isNew || !same(ed.t, ed.orig) || (ed.deal && ed.dealName.trim() !== ed.deal.deal) || !same(ed.alw, ed.alw0);

// droppedNames are the treaties dropped, by name, those with none counted.
const droppedNames = (dropped) => {
  const names = dropped.map((x) => x.name);
  const blank = names.filter((x) => !x).length;
  return [...names.filter(Boolean), ...(blank ? [blank > 1 ? blank + " new treaties" : "a new treaty"] : [])].join(", ");
};

// leaveTreaty closes the treaty's page. Left with changes it drops them, a
// new treaty whole, and the next Save says so; one opened and left with
// nothing entered goes without a word. The new treaty stays the draft as
// entered, for the browser's Back.
function leaveTreaty(env) {
  const ed = env.ed;
  env.ed = null;
  if (!ed || ed.at.preset || ed.readOnly) return;
  if (!ed.isNew) {
    if (changed(ed)) env.left.set(ed.key, { name: ed.orig.name || "" });
    return;
  }
  if (!env.draftFilled && same(ed.t, ed.opened)) return;
  env.left.delete(ed.at.draft);
  env.draft = ed.t;
  env.draftFilled = true;
  env.left.set(env.draft, { name: ed.t.name || "", isNew: true });
}

// saveTreaty is the page's save hook: the treaty as edited written to its
// file (a deal's allowance by product on its products' links). Resolves
// false when the loader refuses it (the page's save stops).
async function saveTreaty(env, wrote) {
  const generation = shell.editGeneration;
  const ed = env.ed;
  if (!ed || ed.at.preset || ed.readOnly || !changed(ed)) return true;
  const { t, deal, file, orig, isNew } = ed;
  if (!prepareTreaty(t, ed.others.map((x) => x.name))) return false;
  if (deal && !ed.dealName.trim()) { shell.banner("bad", "Not saved:", ["Give the deal a name."]); return false; }
  const renamed = deal && ed.dealName.trim() !== deal.deal;
  const pending = deal && { ...env.m, lines: clone(env.m.lines) };
  const links = deal && dealLinks(pending, deal, orig.name, ed, ed.alw0);
  const commitLinks = async () => {
    if (!links) return true;
    if (!(await saveLines(env.m, pending.lines))) return false;
    for (const l of pending.lines) {
      const current = env.m.lines.find(x => x.name === l.name);
      if (current && l.reinsurance !== undefined) current.reinsurance = l.reinsurance;
    }
    return true;
  };
  const ts = file ? clone(file.values.treaties) : [];
  if (isNew) ts.push(t);
  else ts[ed.at.i] = t;
  const r = await writeTreaties(env, file, ts, renamed ? { deal: ed.dealName.trim() } : undefined, commitLinks);
  if (r.errors && !r.saved) { shell.banner("bad", "Not saved:", r.errors); return false; }
  wrote.push("the treaty " + t.name);
  if (isNew) { env.left.delete(env.draft); env.draft = null; }
  if (r.errors) shell.banner("bad", "Saved, but the file does not load:", r.errors);
  return generation === shell.editGeneration;
}

// treatyMenu is the frame's ⋯ menu on a treaty's page: Remove (from the
// file, or from the deal for all its products), and a deal's results and
// Take this product out of the deal.
function treatyMenu(env, ed) {
  if (!env.opts.frameMenu) return;
  if (ed.isNew) {
    env.opts.frameMenu([{ label: "Discard this treaty", run: () => {
      if (ed.at.preset) env.presets.splice(ed.at.i, 1);
      else { env.left.delete(env.draft); env.draft = null; }
      env.ed = null;
      if (!env.presets.length) shell.setDirty(false);
      location.hash = env.opts.href("");
    } }]);
    return;
  }
  if (ed.readOnly) { env.opts.frameMenu(null); return; }
  const back = () => { env.ed = null; location.hash = env.opts.href(""); };
  const remove = async () => {
    if (ed.deal) { if (await removeFromDeal(env, ed.at)) back(); return; }
    const file = ed.file;
    const last = file.values.treaties.length === 1;
    const ok = await modal({ title: `Remove ${ed.orig.name}?`, body: h("p", { text: last ? `It is the last treaty of ${basename(file.path)}: the product then stops naming the file, which is kept as it is.` : `It is taken out of ${basename(file.path)}.` }),
      actions: [{ label: "Cancel" }, { label: "Remove treaty", primary: true, value: true }] });
    if (!ok) return;
    itemsMoved(true);
    back();
    if (last) { await stopReinsuring(env, file); return; }
    const ts = clone(file.values.treaties);
    ts.splice(ed.at.i, 1);
    const r = await writeTreaties(env, file, ts);
    if (r.errors && !r.saved) { shell.banner("bad", "Not removed:", r.errors); return; }
    toast("Removed " + ed.orig.name);
  };
  const items = [{ label: ed.deal ? "Remove treaty from the deal" : "Remove treaty", run: remove }];
  if (ed.deal) {
    items.push({ label: "Open the deal's results", run: () => { location.hash = dealResultsHref(ed.deal.deal); } },
      { label: "Take this product out of the deal", run: async () => { back(); await leaveDeal(env, ed.deal); } });
  }
  env.opts.frameMenu(items);
}

// treatyPage is treaty n's sub-page: Identity, What it covers (its share
// and edges, then the ladder of bands from the engine's check), YRT, Modco,
// Allowances, Recapture, More (every other key the treaty takes) and its
// read-back, each row by its key's kind. A deal's treaty is edited for
// every product the deal covers (its banner names them; its allowance by
// product). Every change marks the page unsaved and asks the engine again,
// the treaty as entered; Save writes the file.
// TABLE_KEYS are the treaty keys with a table page of their own, by
// their labels.
const TABLE_KEYS = { rates: "YRT rates", allowance_pct_of_premium_by_policy_year: "Expense allowance, by policy year" };

// treatyTables routes a treaty key's table page (treaty.<key>, as
// tablepage.js and the drawer name it) to treaty n's sub-page; any other
// key to the product page's own.
function treatyTables(env, n) {
  const base = tablePages.href && tablePages.href.base ? tablePages.href.base : tablePages.href;
  const href = (key, q) => (key.startsWith("treaty.") ? env.opts.href(n + "/table:" + key.slice(7)) + (q || "") : base ? base(key, q) : "");
  href.base = base;
  tablePages.href = href;
}

// treatyTablePage is a treaty's list's table page: the one table page
// (tablepage.js) on the treaty's key, treaty.<key>: the YRT rates' table
// file (its select-and-ultimate format) or the allowance by policy year
// (inline in the treaty, in its own form). Save writes the table, then the
// treaty; untouched, neither changes.
function treatyTablePage(env, n, key) {
  const ed = edOf(env, n);
  const { t } = ed;
  treatyTables(env, n);
  const yrt = key === "rates";
  // (The treaty's as it is when asked: it can be set again on a page drawn
  // after this one.)
  const objNow = () => (Array.isArray(t.rates) ? one(t.rates) : undefined);
  const valueNow = () => { const obj = yrt ? objNow() : null; return yrt ? (obj && typeof obj === "object" ? obj.table || "" : "") : has(t[key]) ? t[key] : null; };
  const f = yrt ? { key: "treaty.rates", name: TABLE_KEYS.rates, kind: "path" }
    : { ...env.item[key], key: "treaty." + key, name: TABLE_KEYS[key], kind: "v_vector", vec_start: 1, vec_label: "policy year" };
  const values = { get [f.key]() { return valueNow(); } };
  const ctx = { dir: ed.dir, schema: env.m.schema, summary: env.summary, line: env.line.name, product: env.line.product, docPath: ed.file ? ed.file.path : "", kit: true,
    values, form: { fields: [{ key: f.key }], redraw: () => draw(env) },
    set: (_, v) => {
      if (ed.readOnly) return;
      const obj = objNow();
      if (yrt) set(t, "rates", flat({ table: relTo(ed.dir, String(v)), scalar: obj && obj.scalar !== undefined ? obj.scalar : 1 }));
      else t[key] = v;
      shell.setDirty(true);
    },
    dirty: () => shell.setDirty(true), owner: ed, open: env.open, beforeSave: (fn) => { env.tableSaves = [fn]; } };
  const tp = editor("table_page");
  return h("div", { class: "ktreaty", id: "treaty-table-page", "data-treaty": t.name || "" },
    tp({ generic: true, sub: "table:" + f.key, table_of: f.key, items: [] }, f, null, ctx));
}

function treatyPage(env, n) {
  const ed = edOf(env, n);
  const { t } = ed;
  treatyTables(env, n);
  ed.tableHref = (key) => env.opts.href(n + "/table:" + key);
  const life = ed.view === "life";
  treatyMenu(env, ed);
  const ctx = { dir: ed.dir, choices: env.m.schema.scenario_choices, schema: env.m.schema, summary: env.summary, line: env.line.name, product: env.line.product, kit: true,
    // gone: a pick that comes back once the treaty was opened again is not
    // written, as the page then shown does not have it; that is said.
    gone: (name) => { if (ed.page === page || !pickPending()) return false; losePick(name); return true; } };
  const page = h("div", { class: "ktreaty", id: "treaty-page", "data-treaty": t.name || "", "data-form": t.form || "" });
  ed.page = page;
  const live = h("div", { id: "treaty-check" });
  const words = readback();
  words.dataset.readback = "treaty";
  let timer = 0, asked = 0;
  const recheck = () => {
    clearTimeout(timer);
    const k = ++asked;
    if (ed.readOnly || !t.form) return;
    // The loader checks complete files. Don't show its missing-key errors
    // while a custom draft (Something else) is still blank: no share or
    // band, a YRT treaty's rates, a modco treaty's interest credited.
    const rates = Array.isArray(t.rates) ? one(t.rates) : t.rates;
    if (ed.at.draft && env.draftNamed === false && ((!has(t.quota_share) && !layered(t)) ||
      (t.form === MODCO && !has(t.modco_rate)) || (t.form === YRT && !(rates && typeof rates === "object" && has(rates.table))))) {
      ed.live = null;
      fill(live);
      fill(ladderBox, ladder(env, ed, env.check));
      return;
    }
    timer = setTimeout(async () => {
      const ts = ed.file ? clone(ed.file.values.treaties) : [];
      if (ed.at.preset) ts.push(...env.presets);
      else {
        if (ed.isNew) ts.push(clone(t));
        else ts[ed.at.i] = clone(t);
        if (ed.file === env.own) ts.push(...env.presets);
      }
      const r = await checkWith(env, ed.file, lineRules(env, ed.file, ts));
      if (k !== asked || !page.isConnected) return;
      ed.live = r;
      fill(live, newErrors(env.check, r).map((e) => note("err", messageBox(e))));
      fill(ladderBox, ladder(env, ed, r));
      fill(words, summary(t) + ".");
    }, 250);
  };
  const edited = (again) => {
    if (ed.readOnly) return;
    shell.setDirty(true);
    if (again) { redraw(); return; }
    sayFees();
    recheck();
    fill(words, summary(t) + ".");
  };
  const K = itemKit(env.fields, t, ctx, edited);
  // A recapture fee with no recapture is kept in the file and not used (the
  // loader takes it so), as is one as a share of the ceded reserve on YRT,
  // which cedes none: said once, under the fees.
  const feeNote = h("div", { class: "krowset" });
  const sayFees = () => {
    const said = holdsFee(t) && !recaptures(t) ? "The recapture fee is not used until a recapture year or date is given."
      : t.form === "yrt" && has(t.recapture_fee_pct_of_ceded_reserve) ? "A recapture fee as a share of the ceded reserve is not used on a YRT treaty: it cedes no reserve." : "";
    fill(feeNote, said ? h("div", { class: "row dim", "data-recapture-fee-unused": "" }, h("div", { class: "lbl" }, h("small", { text: said }))) : null);
  };
  const ladderBox = h("div", { class: "kladder", id: "ladder" });
  const redraw = heldDraw(() => drawTreaty(), () => page.isConnected);
  const drawTreaty = () => {
    const groups = [];
    if (ed.deal) groups.push(note("warn", dealBanner(env, ed.deal)));
    if (ed.readOnly) groups.push(note("warn", h("span", { text: `${basename(ed.at.file.path)} is ${ed.at.file.why}: shown here, not edited.` })));
    const over = !ed.isNew && !ed.deal && ed.at.file.item && typeof ed.at.file.item === "object" && (ed.at.file.item.allowance_overrides || {})[ed.orig.name];
    if (over) groups.push(note("warn", h("span", { id: "allowance-override", text: `This product overrides the allowance of ${ed.orig.name} (the projection's allowance_overrides): ${JSON.stringify(over)}. Edit it in Advanced, on the projection file.` })));
    groups.push(errorNotes(env, (e) => e.treaty && e.treaty === (ed.orig || {}).name));
    groups.push(live);
    // Identity.
    const name = K.row("name", { onText: () => { ed.named = true; if (env.opts.retitle) env.opts.retitle(); } });
    const formRow = row("Form", segmented("Form", formOptions(ed), t.form, (v) => { setForm(ed, v); edited(true); }), { key: "form" });
    groups.push(kgroup("", ed.deal ? dealNameRow(ed) : null, name, formRow, K.row("reinsurer", { placeholder: "optional" })));
    // What it covers.
    const banded = layered(t);
    const edges = life || env.info.takes_retention;
    const cover = [K.row("quota_share", { label: banded ? "Share of the band" : "Share ceded", unit: "share" })];
    if (edges) cover.push(...K.rows(["excess_of_retention", "layer_limit"], { excess_of_retention: { label: "Above", placeholder: "0" }, layer_limit: { label: "Up to", placeholder: "no limit" } }));
    if (t.form === YRT && banded) {
      // The default: constant beside coinsurance or modco on what you keep,
      // or where the product's death benefit always varies; otherwise it
      // depends on the policy, and no choice is shown as made.
      const dflt = (t.applies_to_retained === true && ed.others.some(ceding)) ? "constant" : env.info.retention_default || null;
      if (!has(t.retention_basis)) {
        cover.push(row("Retention follows the amount at risk", segmented("Retention basis", (env.item.retention_basis.choices || []).map((c) => [c.id, c.label]), dflt, (v) => { t.retention_basis = v; edited(false); }),
          { key: "retention_basis", note: dflt ? "The default" : "The default depends on the policy" }));
        if (!dflt && env.info.retention_default_note) cover.push(h("div", { class: "row wide help", "data-retention-default": "", text: env.info.retention_default_note }));
      } else cover.push(K.row("retention_basis"));
    }
    cover.push(h("div", { class: "row wide" }, ladderBox));
    groups.push(kgroup("What it covers", ...cover));
    // YRT.
    if (t.form === YRT) {
      const yrt = [ratesRow(ed, ctx, edited), narRow(env, ed, edited)];
      if (ed.others.some(ceding)) { t.applies_to_retained = true; yrt.push(row("Works on", h("span", { class: "val", id: "retained-note", text: RETAINED_NOTE }), { key: "applies_to_retained" })); }
      else yrt.push(K.row("applies_to_retained"));
      yrt.push(K.row("rates_not_guaranteed"));
      groups.push(kgroup("YRT", ...yrt));
    }
    // Modco.
    // Modco: the interest credited on the reserve withheld (a rate, or a
    // scenario rate), as the presets write it.
    if (t.form === MODCO) {
      groups.push(kgroup("Modco", row("Interest credited", field({ key: "modco_rate", name: "Interest credited", kind: "rate" }, t.modco_rate, (v) => { set(t, "modco_rate", v); edited(false); }, ctx),
        { key: "modco_rate" })));
    }
    // Allowances.
    if (ceding(t)) {
      const alw = [];
      if (ed.alw) alw.push(h("div", { class: "row wide", "data-keys": "allowance_pct_of_premium_by_policy_year" }, h("div", { class: "lbl" }, h("span", { text: "Allowance by product" })),
        allowanceTable(ed.deal.products, ed.alw, (l, v) => { ed.alw[l] = v; edited(false); })));
      else alw.push(allowanceRow(ed, ctx, edited));
      alw.push(...K.rows(["initial_ceding_commission", "initial_ceding_commission_pct_of_ceded_reserve", "expense_charges", "experience_refund"],
        { initial_ceding_commission: { placeholder: "none" }, initial_ceding_commission_pct_of_ceded_reserve: { placeholder: "none" } }));
      groups.push(kgroup("Allowances", ...alw));
    }
    // Recapture.
    sayFees();
    groups.push(kgroup("Recapture", ...K.rows(["recapture_after_policy_year", "recapture_date", ...FEE_KEYS],
      { recapture_after_policy_year: { placeholder: "never" }, recapture_fee: { placeholder: "none" }, recapture_fee_pct_of_ceded_reserve: { placeholder: "none" } }), feeNote));
    // More: every other key the treaty takes.
    groups.push(kgroup("More", ceding(t) ? effectiveRow(ed, edited) : null,
      row("Covers", segmented("Covers", COVERS, coversOf(t), (v) => { setCovers(t, v); edited(false); }), { key: "applies_to" }),
      ...K.rows(["per_policy_annual", "new_business_only", "counterparty_haircut"], { per_policy_annual: { placeholder: "none" } })));
    fill(words, t.form ? summary(t) + "." : "The treaty reads back here once it has a form.");
    groups.push(kgroup("Read-back", words));
    fill(page, groups.flat().filter(Boolean));
    page.dataset.form = t.form || "";
    // data-keys: a search or an error lands on any key a row writes.
    page.querySelectorAll(".row[data-row], .krowset[data-row]").forEach((r) => { if (!r.dataset.keys) r.dataset.keys = r.dataset.row; });
    if (ed.readOnly) page.querySelectorAll("input, select, textarea, button").forEach((x) => { if (!x.closest(".kmenu")) x.disabled = true; });
    fill(ladderBox, ladder(env, ed, ed.live || env.check));
    recheck();
  };
  drawTreaty();
  // As its page opens it: the draw sets some keys itself (Works on).
  if (!ed.opened) ed.opened = clone(t);
  return page;
}

// variesNote says which shares the bands are drawn at when a share varies by
// policy: the largest, or those of the policy ceding the most of each band
// when the policies were read, or none for a treaty whose share no policy it covers gives.
function variesNote(chk) {
  const unread = chk.unread || [];
  if (unread.length) return `Drawn without ${andList(unread)}: no policy ${unread.length === 1 ? "it covers gives its share" : "they cover gives their shares"}.`;
  const has = `${andList(chk.varies)} ${chk.varies.length === 1 ? "has a share that varies" : "have shares that vary"} by policy.`;
  return (chk.on_policies ? "Each band is drawn for the policy that cedes the most of it: " : "Drawn at the largest share: ") + has;
}

// ladder is the bands of the ladders this treaty is in, as the engine
// gives them (chk: the check with the treaty as entered): each band's
// range, its treaties' shares and what is kept, red when over-full.
function ladder(env, ed, chk) {
  if (!chk || !chk.ladders) return h("span", { class: "muted small", text: "The bands are drawn once the treaties load." });
  const name = ed.t.name;
  const list = all(env);
  const rows = [];
  chk.ladders.forEach((l, i) => {
    if (!l.bands.some((b) => b.treaties.some((p) => p.name === name))) return;
    const retained = l.amount === "retained";
    for (const b of l.bands) {
      const word = rangeWord(b, retained);
      const parts = b.treaties.map((p) => `${p.name === name ? "this treaty" : p.name} ${p.unread ? "(share not read)" : pct(p.share)}`);
      const segs = b.treaties.map((p) => ({ w: p.share, cls: p.name === name ? "c0" : color(list, (list.find((x) => x.t.name === p.name) || {}).t), label: p.name, share: p.share }));
      segs.push({ w: b.kept, cls: "you", label: "Kept", share: b.kept });
      const err = chk.errors.find((e) => e.ladder === i && e.band === b.lower);
      rows.push(h("div", { class: "kband" + (b.over ? " over" : ""), "data-band": word, "data-ladder": i, "data-amount": l.amount, "data-filler": b.filler ? "" : null,
        "data-lower": String(b.lower), "data-upper": b.upper == null ? "" : String(b.upper),
        "data-total": String(b.total), "data-shares": b.treaties.map((p) => p.name + " " + String(p.share)).join(", "), "data-over": b.over ? "" : null },
      bar(env, list, segs), h("span", { class: "small", text: `${word} · ${parts.join(", ") || "no treaty"}, kept ${pct(b.kept)}` }),
      b.over ? h("div", { class: "errtext", "data-band-error": word, text: err ? err.text : `Cedes ${pct(b.total)}: more than all of it.` }) : null));
    }
  });
  if (!rows.length) return h("span", { class: "muted small", text: "Not in a band yet." });
  if (chk.most) rows.push(h("div", { class: "small muted", text: chk.most + "." }));
  return rows;
}

// dealNameRow renames the deal: its deal: key only (the file keeps its
// name).
function dealNameRow(ed) {
  const el = sourceField({ name: "Deal name", value: ed.dealName, tab: "Value", text: true, onValue: (v) => { ed.dealName = v; shell.setDirty(true); } });
  el.classList.add("text");
  return row("Deal name", el, { key: "deal", note: "Renaming it keeps the file's name" });
}

// ratesRow is a YRT treaty's rates as the standard source field (UI03),
// with no Default (a YRT treaty needs its rates): Value (one rate per 1,000 in place of the table),
// In-force (each policy's rate from a column), Table (the rate table
// itself, then its Scale, itself the standard field: itempage.js leafRow),
// Varies by… (the rules editor, as rates that vary by policy keep).
function ratesRow(ed, ctx, edited) {
  const t = ed.t;
  const rules = Array.isArray(t.rates) ? t.rates : null;
  const v = rules ? one(rules) : undefined;
  const raw = rules && rules.length === 1 && rules[0].raw != null ? rules[0].raw : null;
  const varied = ed.ratesVaried || (rules && rules.length && v === undefined && raw === null);
  if (varied) {
    return h("div", { class: "row wide", "data-keys": "rates", "data-row": "rates" }, h("div", { class: "lbl" }, h("span", { text: "YRT rates" })),
      variesEditor(ed.env.item.rates, t.rates || flat({ table: "", scalar: 1 }), (x) => { setRates(t, x, ctx); edited(false); }, ctx));
  }
  const obj = v && typeof v === "object" ? v : null;
  const rate = typeof v === "number" ? v : obj && obj.rate !== undefined ? obj.rate : undefined;
  const blank = !rules || !rules.length;
  const mode = blank ? "value" : raw && raw.from_inforce !== undefined ? "inforce" : rate !== undefined ? "value" : "table";
  const shownText = mode === "inforce" ? attrColumn(ctx.summary, raw.from_inforce) : mode === "table" ? (obj && obj.table) || "" : mode === "value" && !blank ? String(rate) : "";
  const put = (x) => { setRates(t, x, ctx); edited(true); };
  // held is the rate table as it is once a pick lands: its other part can have
  // been set meanwhile.
  const held = () => { const x = one(t.rates); return x && typeof x === "object" ? x : null; };
  const menu = async () => {
    const cols = inforceColumns(ctx.summary);
    const tables = await tableChoices(ed.dir || "", mode === "table" ? shownText : "");
    const { items, opt: mopt } = sourceMenu({ mode, noDefault: true, valueSmall: "one rate per 1,000", columns: ctx.line ? cols : [],
      columnOn: (c) => mode === "inforce" && raw.from_inforce === c.value, tables });
    return { items, opt: mopt, pick: async (x) => {
      if (!x) return;
      if (x === "value") return mode === "value" && !blank ? undefined : put(flat(1));
      if (x === "browse") { const pth = await browseTable(ed.dir || "", mode === "table" ? shownText : "", "YRT rates"); if (pth) put(flat({ table: relTo(ed.dir, pth), scalar: held()?.scalar ?? 1 })); return; }
      if (x.startsWith("table:")) return put(flat({ table: relTo(ed.dir, x.slice(6)), scalar: obj && obj.scalar !== undefined ? obj.scalar : 1 }));
      if (x.startsWith("inforce:")) { const at = await readColumn(ctx, x.slice(8)); if (at) put([{ when: {}, raw: { from_inforce: at } }]); return; }
      // Varies by… (D13): the field picker in place; a field the file
      // lists gives a rule per value, each the rates as they are; anything
      // else the rules editor in the row's place (nothing changes until a
      // rule does).
      if (x === "more:Varies by…") return varyWhole(el.querySelector(".src") || el, ctx, obj || (rate !== undefined ? rate : { table: "", scalar: 1 }), {
        f: { ...ed.env.item.rates, name: "YRT rates" }, was: t.rates ?? null,
        set: (r) => { setRates(t, r, ctx); ed.ratesVaried = Array.isArray(r) && one(r) === undefined; edited(false); }, draw: () => edited(true) });
    } };
  };
  const keep = (x) => { setRates(t, x, ctx); edited(false); };
  // (Left blank, the rates are as they were, and the box shows them: the
  // loader refuses a YRT treaty with no rates, treaty.go.)
  const typed = typing((x) => keep(flat(x)), () => keep(rules ?? null));
  const el = sourceField({ name: "YRT rates", mode, value: shownText, unit: "per 1,000", menu, pick: true,
    tableHref: mode === "table" && shownText && ed.tableHref ? ed.tableHref("rates") : null,
    onValue: (txt) => {
      const x = num(txt);
      out[0].querySelector("[data-row-err]").textContent = Number.isNaN(x) ? `Must be a number — you typed ${txt.trim()}` : "";
      el.classList.toggle("err", Number.isNaN(x));
      typed(x ?? NaN);
    } });
  if (el.input && rate !== undefined) {
    const now = () => { const x = one(t.rates); return x && typeof x === "object" ? x.rate : x; };
    showKept(el.input, () => String(now() ?? ""), () => el.classList.toggle("linked", el.input.value !== ""));
  }
  const out = [row("Rates", el, { key: "rates" })];
  if (mode === "table") {
    out.push(leafRow(ctx, "rates.scalar", "Scale", obj ? obj.scalar : undefined, (x) => { if (t.form === YRT && !held()) return losePick("Scale", NOT_TAKEN); setRates(t, flat({ ...held(), scalar: x === null ? 1 : x }), ctx); edited(false); },
      { sub: true, unit: "× table", blank: "1" }));
  }
  return out;
}

// narRow is the net amount at risk: the line's, for every YRT treaty on it
// (the engine requires one basis per line), from the product's choices.
// Picking one writes it on this treaty and the line's other YRT treaties
// in its file; on an account value product it is written, the default
// included, elsewhere the default as no key.
function narRow(env, ed, edited) {
  const info = env.info;
  if (!(info.nar_choices || []).length) return null;
  const t = ed.t;
  const cur = t.nar_basis || (info.nar_always ? "" : info.nar_basis);
  const choices = info.nar_choices.map((c) => [c.id, c.label]);
  if (cur && !choices.some((c) => c[0] === cur)) {
    const c = ((env.item.nar_basis && env.item.nar_basis.choices) || []).find((x) => x.id === cur);
    choices.push([cur, (c ? c.label : cur) + " (as written)"]);
  }
  const others = all(env).filter((x) => x.t.form === YRT && x.t !== ed.orig && x.file === ed.file && !x.file.readOnly && !x.file.deal);
  const pick = (v) => {
    if (!info.nar_always && v === info.nar_basis) delete t.nar_basis;
    else t.nar_basis = v;
    for (const x of others) {
      if (!info.nar_always && v === info.nar_basis) delete x.t.nar_basis;
      else x.t.nar_basis = v;
    }
    edited(false);
  };
  const ctl = dropdown("Net amount at risk", choices, cur, pick);
  const r = row("Net amount at risk", ctl, { key: "nar_basis", note: "For every YRT treaty on this product" });
  r.id = "nar-basis";
  r.title = info.nar_help || "";
  return r;
}

// allowanceRow is the allowance by policy year: the inline grid.
function allowanceRow(ed, ctx, edited) {
  const t = ed.t;
  const f = { ...ed.env.item.allowance_pct_of_premium_by_policy_year, name: "Expense allowance, by policy year", vec_start: 1, vec_label: "policy year" };
  const rules = has(t.allowance_pct_of_premium_by_policy_year) ? t.allowance_pct_of_premium_by_policy_year : flat([]);
  // (A pick can land after the form was changed to one that takes none.)
  const put = (v) => { if (!ceding(t)) return formTakesNone(f.name); if (ctx.gone(f.name)) return; t.allowance_pct_of_premium_by_policy_year = v; edited(false); };
  // The standard field (UI03): Value one share for every year, By policy
  // year the grid under the field (varies.js variedInput).
  const ed2 = editor("varied");
  if (ed2) return h("div", { class: "krowset", "data-keys": "allowance_pct_of_premium_by_policy_year", "data-row": "allowance_pct_of_premium_by_policy_year" },
    ed2({ ...f, kind: /vector/.test(f.kind || "") ? f.kind : "v_vector" }, has(t.allowance_pct_of_premium_by_policy_year) ? t.allowance_pct_of_premium_by_policy_year : null, (v) => put(v === null ? flat([]) : v),
      { ...ctx, name: f.name, tableKey: "treaty.allowance_pct_of_premium_by_policy_year" }));
  const g = variesEditor(f, rules, put, { ...ctx, legacy: true });
  return h("div", { class: "row wide", "data-keys": "allowance_pct_of_premium_by_policy_year" }, g);
}

// effectiveRow is when a coinsurance or modco treaty takes effect: always
// (from issue), at the valuation date (an in-force block ceded), or on a
// date.
function effectiveRow(ed, edited) {
  const t = ed.t;
  const mode = has(t.effective) ? (t.effective === "valuation_date" ? "valuation_date" : "date") : ed.units.effective === "date" ? "date" : "always";
  // A ceding commission is paid when a treaty starts: always in force, it has
  // none. One given is put aside, the row says so, and it comes back with a
  // start, unless another was given since.
  const seg = segmented("Takes effect", [["always", "Always"], ["valuation_date", "The valuation date"], ["date", "A date"]], mode, (v) => {
    ed.units.effective = v;
    if (v !== "always" && ed.commission) {
      if (!COMMISSION_KEYS.some((k) => has(t[k]))) Object.assign(t, ed.commission);
      ed.commission = null;
    }
    if (v === "always") {
      const held = Object.fromEntries(COMMISSION_KEYS.filter((k) => has(t[k])).map((k) => [k, t[k]]));
      if (Object.keys(held).length) ed.commission = held;
      delete t.effective;
      for (const k of COMMISSION_KEYS) delete t[k];
    }
    else if (v === "valuation_date") t.effective = "valuation_date";
    else if (t.effective === "valuation_date") delete t.effective;
    edited(true);
  });
  const out = [row("Takes effect", seg, { key: "effective", note: mode === "always" && ed.commission ? `A ceding commission is used only with a start. The commission ${amountWords(ed.commission, COMMISSION_KEYS)} will not be saved without one.` : null })];
  if (mode === "date") out.push(row("On", field({ key: "effective", name: "Takes effect on", kind: "date" }, t.effective, (v) => { set(t, "effective", v); edited(false); }), { sub: true, key: "effective.date" }));
  return out;
}

// rangeWord is a band's range in words.
function rangeWord(b, retained) {
  const of = retained ? " of what you keep" : "";
  if (b.lower === 0 && b.upper == null) return retained ? "All of what you keep" : "From the first dollar";
  if (b.lower === 0) return "Up to " + amount(b.upper) + of;
  if (b.upper == null) return "From " + amount(b.lower) + " up" + of;
  return "From " + amount(b.lower) + " to " + amount(b.upper) + of;
}

// The bar colors: a treaty's place among the line's treaties, cycled.
const color = (list, t) => "c" + (list.findIndex((x) => x.t === t) % 6);

let hatches = 0;

// bar is a split bar (an SVG, its widths attributes) and its legend; a
// treaty's part opens its page.
function bar(env, list, segs) {
  const ns = "http://www.w3.org/2000/svg";
  const svg = document.createElementNS(ns, "svg");
  svg.setAttribute("viewBox", "0 0 100 10");
  svg.setAttribute("preserveAspectRatio", "none");
  svg.setAttribute("class", "sharebar");
  svg.setAttribute("aria-hidden", "true");
  // The part already ceded below (YRT on what you keep) is hatched out.
  const hatch = "hatch-" + ++hatches;
  const pattern = document.createElementNS(ns, "pattern");
  for (const [k, v] of [["id", hatch], ["width", "2"], ["height", "2"], ["patternUnits", "userSpaceOnUse"], ["patternTransform", "rotate(45)"]]) pattern.setAttribute(k, v);
  const stripe = document.createElementNS(ns, "rect");
  for (const [k, v] of [["width", "1"], ["height", "2"], ["class", "stripe"]]) stripe.setAttribute(k, v);
  pattern.append(stripe);
  const defs = document.createElementNS(ns, "defs");
  defs.append(pattern);
  svg.append(defs);
  let x = 0;
  for (const s of segs) {
    if (s.w <= 0) continue;
    const r = document.createElementNS(ns, "rect");
    r.setAttribute("x", String(x * 100));
    r.setAttribute("y", "0");
    r.setAttribute("width", String(Math.min(s.w, 1 - x) * 100));
    r.setAttribute("height", "10");
    r.setAttribute("class", s.cls);
    if (s.cls === "ceded") r.setAttribute("fill", `url(#${hatch})`);
    const title = document.createElementNS(ns, "title");
    title.textContent = s.label + " " + pct(s.share);
    r.append(title);
    if (s.treaty) r.addEventListener("click", () => openTreaty(env, list, s.treaty));
    svg.append(r);
    x += s.w;
  }
  const text = (s) => (s.said ? s.label : s.label + " " + pct(s.share));
  const legend = h("div", { class: "bar-legend small" }, segs.filter((s) => s.w > 0 || s.cls === "you").map((s) => s.treaty
    ? h("button", { type: "button", class: "key " + s.cls, "data-treaty": s.treaty.name, onclick: () => openTreaty(env, list, s.treaty) }, text(s))
    : h("span", { class: "key " + s.cls, "data-key": s.cls }, text(s))));
  return h("div", { class: "barbox" }, svg, legend);
}

// ---- writing ------------------------------------------------------------

function prepareTreaty(t, names) {
  const bad = nameError(t.name, names);
  if (bad) { shell.banner("bad", "Not saved:", [bad]); return false; }
  return true;
}

// A preset's Add button only stages it. The product's save commits the
// batch, even if the user has moved to another section of this product.
async function savePresets(env, wrote = []) {
  if (!env.presets.length) return true;
  const names = all(env).map((x) => x.t.name);
  for (const t of env.presets) {
    if (!prepareTreaty(t, names)) return false;
    names.push(t.name);
  }
  const count = env.presets.length;
  const added = env.presets.map((t) => t.name);
  const r = await writeTreaties(env, env.own, [...(env.own ? env.own.values.treaties : []), ...env.presets], undefined,
    () => { env.presets.splice(0, count); });
  if (r.errors && !r.saved) { shell.banner("bad", "Not saved:", r.errors); return false; }
  wrote.push((count > 1 ? "the treaties " : "the treaty ") + added.join(", "));
  if (r.errors) shell.banner("bad", "Saved, but the file does not load:", r.errors);
  return true;
}

// writeTreaties saves a file's treaties (file null: the line has none of
// its own yet, so reinsurance_<line>.yaml is written next to the projection
// and named on the line), then reads the files again and redraws.
// Resolves to {} or {errors}: a save the loader refuses is not written.
// extra: other keys of the file to write (a deal's name). afterWrite runs
// once the file is written and linked, before the list is reloaded. The YRT
// treaties are written with what the line requires of them (lineRules).
async function writeTreaties(env, file, treaties, extra, afterWrite) {
  const { m, line } = env;
  const generation = shell.editGeneration;
  const added = env.ed?.isNew ? treaties.indexOf(env.ed.t) : -1;
  treaties = lineRules(env, file, clone(treaties));
  const here = env.opts.href(env.sub + (env.table ? "/table:" + env.table : ""));
  const route = location.hash.split("?")[0] === here.split("?")[0] ? location.hash : null;
  let target = file || env.unlinked;
  if (!target) {
    // reinsurance_<line>.yaml, or _2, _3, … when a file of that name is
    // there already (another product's, perhaps): never written over.
    let path = "";
    for (let n = 1; !path; n++) {
      const p = m.dir + "/reinsurance_" + line.name + (n > 1 ? "_" + n : "") + ".yaml";
      const doc = await api.doc("reinsurance", p, "", true);
      if (doc.error) return { errors: [doc.error] };
      if (!doc.exists) path = p;
    }
    target = { path, rel: relTo(m.dir, path), values: { treaties: [] }, fresh: true };
  }
  const values = { ...target.values, ...extra, treaties };
  const r = await api.saveDoc({ kind: "reinsurance", path: target.path, values });
  if (!r.saved) return { errors: r.errors };
  if (target.fresh) {
    env.unlinked = target;
    const cur = line.reinsurance;
    const reinsurance = Array.isArray(cur) ? [...cur, target.rel] : treatyFiles(cur).length ? [cur, target.rel] : target.rel;
    if (!(await saveLines(m, m.lines.map(l => l === line ? { ...l, reinsurance } : l)))) return { errors: [`${basename(target.path)} is written, but the product does not name it: the model was not saved.`] };
    line.reinsurance = reinsurance;
    env.unlinked = null;
    toast("Reinsured: " + basename(target.path));
  }
  if (afterWrite && (await afterWrite()) === false) return { errors: ["The treaty was written but the model was not saved. Save again to retry."] };
  shell.changed();
  await reload(env, generation, added < 0 ? null : { path: target.path, i: added, route }, { path: target.path, values });
  return r.ok ? {} : { errors: r.errors, saved: true };
}

// stopReinsuring takes a file off the line (the file is kept).
async function stopReinsuring(env, file) {
  const { m, line } = env;
  if (Array.isArray(line.reinsurance)) {
    const rest = line.reinsurance.filter((it) => it !== file.item);
    if (rest.length) line.reinsurance = rest;
    else delete line.reinsurance;
  } else delete line.reinsurance;
  if (await saveLines(m, m.lines)) toast(line.reinsurance ? "Stopped using " + basename(file.path) : "Not reinsured");
  await reload(env);
}

// ---- deals ----------------------------------------------------------------

// dealBanner names the deal and every product it applies to.
function dealBanner(env, deal) {
  return h("div", { class: "deal-banner", id: "deal-banner" },
    h("p", { id: "deal-banner-text" }, h("strong", { text: deal.deal }), ". Changes here apply to every product in the deal:"),
    h("div", { class: "row chips", id: "deal-products" }, deal.products.map((p) => h("span", { class: "chip", "data-deal-product": p.line },
      p.line === env.line.name ? h("strong", { text: p.line }) : h("a", { href: "#/product/" + enc(p.line), text: p.line }), " ", tagOf(p.view)))));
}

// allowanceByProduct is a deal treaty's allowance by product ({line:
// vector}: the product's override, else the deal's), or null when one is
// not a plain list by year (a varies-by rule: edited in the deal's own
// value, as any treaty's) or the treaty takes none.
function allowanceByProduct(m, deal, t) {
  if (!t || t.form === YRT || !deal.products.length) return null;
  const own = t.allowance_pct_of_premium_by_policy_year === undefined ? [] : one(t.allowance_pct_of_premium_by_policy_year);
  if (!Array.isArray(own)) return null;
  const out = {};
  for (const p of deal.products) {
    const o = overrideOf(m, m.lines.find((l) => l.name === p.line), deal.path, t.name);
    if (o !== undefined && !Array.isArray(o)) return null;
    out[p.line] = clone(o !== undefined ? o : own);
  }
  return out;
}

// allowanceTable is an allowance by product: a row each, its Life or
// Annuity tag and its list by policy year.
function allowanceTable(products, values, onChange) {
  return h("table", { class: "rules allowance-table", id: "allowance-table" },
    h("thead", {}, h("tr", {}, h("th", { text: "Product" }), h("th", { text: "Allowance by policy year" }))),
    h("tbody", {}, products.map((p) => h("tr", { "data-allowance-row": p.line },
      h("td", {}, h("span", { text: p.line + " " }), tagOf(p.view)),
      h("td", {}, field({ key: "allowance." + p.line, name: "Allowance: " + p.line, kind: "vector", vec_start: 1, vec_label: "policy year", nofoot: true }, values[p.line], (v) => onChange(p.line, v || [])))))));
}

// dealLinks writes a deal treaty's allowance by product (when changed: the
// most common in the treaty, the others on the products' links) and, when
// it is renamed or no longer takes an allowance (YRT), its overrides on the
// links; reports whether a line changed.
function dealLinks(m, deal, name, ed, alw0) {
  const t = ed.t;
  const lineOf = (p) => m.lines.find((l) => l.name === p.line);
  let changed = false;
  const prods = deal.products.filter(lineOf);
  if (t.form === YRT) {
    for (const p of prods) changed = setOverride(m, lineOf(p), deal.path, name, undefined) || changed;
    return changed;
  }
  if (ed.alw && !same(ed.alw, alw0)) {
    const own = one(t.allowance_pct_of_premium_by_policy_year);
    const sp = splitAllowance(ed.alw, prods.map((p) => p.line), Array.isArray(own) ? own : undefined);
    t.allowance_pct_of_premium_by_policy_year = flat(sp.default);
    for (const p of prods) {
      changed = setOverride(m, lineOf(p), deal.path, name, undefined) || changed;
      if (sp.overrides[p.line] !== undefined) changed = setOverride(m, lineOf(p), deal.path, t.name, sp.overrides[p.line]) || changed;
    }
    return changed;
  }
  if (t.name !== name) {
    for (const p of prods) {
      const o = overrideOf(m, lineOf(p), deal.path, name);
      if (o === undefined) continue;
      setOverride(m, lineOf(p), deal.path, name, undefined);
      setOverride(m, lineOf(p), deal.path, t.name, o);
      changed = true;
    }
  }
  return changed;
}

// deleteDealFile shows the refusal without changing the treaty page.
async function deleteDealFile(path) {
  try {
    await api.deleteDeal(path);
    return true;
  } catch (e) {
    toast(e.message);
    return false;
  }
}

// leaveDeal takes this product out of a deal: its link only. When no
// product names the deal any more, it asks whether to delete its file.
async function leaveDeal(env, deal) {
  const { m, line } = env;
  unlink(m, line, deal.path);
  if (!(await saveLines(m, m.lines))) { await reload(env); return; }
  toast(`${line.name} is out of ${deal.deal}`);
  if (!productsOf(m, deal.path).length) {
    const del = await modal({ title: "Delete the deal's file?", body: h("p", { id: "deal-orphan", text: `No product uses ${deal.deal} now. Delete its file?` }),
      actions: [{ label: "Keep", value: false }, { label: "Delete", primary: true, value: true }] });
    if (del && await deleteDealFile(deal.path)) {
      shell.changed();
      toast("Deleted " + basename(deal.path));
    }
  }
  await reload(env);
}

// removeFromDeal takes a treaty out of a deal, for all its products, after
// a confirm naming them: the deal's last treaty deletes the deal (its
// links and its file). Resolves to whether it was removed.
async function removeFromDeal(env, at) {
  const { m } = env;
  const deal = at.file, name = at.t.name, names = deal.products.map((p) => p.line);
  const last = deal.values.treaties.length === 1;
  const ok = await modal({ title: `Remove ${name} from the deal?`, body: h("p", { id: "deal-remove-note", text: last
    ? `It is the last treaty of ${deal.deal}: the deal is deleted, and taken off ${andList(names)}.`
    : `It is taken out of ${deal.deal}, for all its products: ${andList(names)}.` }),
  actions: [{ label: "Cancel" }, { label: "Remove treaty", primary: true, value: true }] });
  if (!ok) return false;
  if (last) {
    if (!(await deleteDealFile(deal.path))) return false;
    toast("Deleted the deal " + deal.deal);
    for (const l of m.lines) unlink(m, l, deal.path);
    shell.changed();
    await reload(env);
    return true;
  }
  const ts = clone(deal.values.treaties);
  ts.splice(at.i, 1);
  const r = await writeTreaties(env, deal, ts);
  if (r.errors && !r.saved) { shell.banner("bad", "Not removed:", r.errors); return false; }
  let changed = false;
  for (const p of deal.products) {
    const l = m.lines.find((x) => x.name === p.line);
    if (l) changed = setOverride(m, l, deal.path, name, undefined) || changed;
  }
  if (changed) { await saveLines(m, m.lines); await reload(env); }
  toast(`Removed ${name} from ${deal.deal}`);
  return true;
}

// clearRoute drops the route's ?treaty= and ?field= (the page they opened
// is shown), without routing again.
function clearRoute() {
  const [path, query] = location.hash.split("?");
  const q = new URLSearchParams(query || "");
  if (!q.has("treaty") && !q.has("field")) return;
  q.delete("treaty");
  q.delete("field");
  history.replaceState(null, "", "#" + path.slice(1) + (q.toString() ? "?" + q : ""));
}

// takes reports whether a treaty of a form takes a key (the schema's
// depends_on on form: the loader refuses the key on the other forms).
const takes = (ed, key, form) => {
  const f = ed.env.item[key];
  return !(f && f.depends_on && f.depends_on.key === "form") || f.depends_on.values.includes(form ?? ed.t.form);
};

// setForm changes a treaty's form: the keys the new form does not take are
// dropped, the ones it needs started (an allowance, the NAR basis).
function setForm(ed, form) {
  const t = ed.t;
  t.form = form;
  for (const k of Object.keys(ed.env.item)) if (!takes(ed, k, form)) { delete t[k]; tookAway(t, k); }
  if (form === YRT) {
    delete t.effective;
    const nar = lineBasis(ed.env);
    if (!has(t.nar_basis) && nar) t.nar_basis = nar;
    if (ed.view !== "life") { delete t.excess_of_retention; delete t.layer_limit; }
  } else {
    if (!has(t.allowance_pct_of_premium_by_policy_year)) t.allowance_pct_of_premium_by_policy_year = flat([]);
    if (t.retention_basis === "constant") delete t.retention_basis;
  }
  if (!ed.named) t.name = newName(form === MODCO ? "funds_withheld" : form === YRT ? "yrt" : "coinsurance", ed.others.map((x) => x.name));
}

const set = (t, k, v) => { if (v === null || v === undefined || v === "") delete t[k]; else t[k] = v; };
// formTakesNone says that a pick now landing was not used, as the form was
// changed to one that does not take it.
const formTakesNone = (name) => { if (pickLanding()) losePick(name, "the treaty's form was changed"); };
// setRates sets a YRT treaty's rates: a pick can land after the form was
// changed to one that takes none (YRT chosen again since or not), or the treaty
// opened again (ctx.gone); it is not used, and that is said.
const setRates = (t, v, ctx) => {
  if (t.form !== YRT || wasAway(t, "rates")) return formTakesNone("YRT rates");
  if (!ctx.gone("YRT rates")) set(t, "rates", v);
};

// coversOf is the Covers choice of a treaty.
const coversOf = (t) => (t.applies_to_treaty_field === true ? "tagged" : t.applies_to || "all");
const COVERS = [["all", "All"], ["inforce_only", "In-force only"], ["new_business_only", "New business only"], ["tagged", "Records tagged with it"]];
function setCovers(t, v) {
  delete t.applies_to_treaty_field;
  delete t.applies_to;
  if (v === "tagged") t.applies_to_treaty_field = true;
  else if (v !== "all") t.applies_to = v;
}

// formOptions are the bases a treaty may take in the view (a deal's: what
// every product it covers takes).
const FORM_ORDER = [YRT, COINSURANCE, MODCO];
const formOptions = (ed) => (ed.env.item.form.choices || []).map((c) => [c.id, c.id === MODCO ? "Modco" : c.label]).filter(([id]) => ed.view === "life" || id !== YRT || ed.t.form === YRT)
  .sort((a, b) => FORM_ORDER.indexOf(a[0]) - FORM_ORDER.indexOf(b[0]));

// ---- Add treaty: presets, then terms -------------------------------------

// addTreaty is Add treaty. Its first step says which products the treaty
// covers (this one; the link opens the tick list of the model's others,
// and ticking some makes a deal, whose tiles are the presets every ticked
// product takes and whose terms ask the allowance by product), asks what
// the reinsurer takes, and shows that answer's tiles, with the retention
// cap, Join an existing deal (this product alone: the model's deals it can
// take) and Something else as links under them.
function addTreaty(env) {
  const { m, line } = env;
  document.querySelector("dialog.presets")?.remove();
  const dlg = h("dialog", { class: "wide presets", "aria-label": "Add treaty" });
  const close = () => { dlg.close(); dlg.remove(); };
  const head = h("h2", { text: "Add treaty" });
  const body = h("div", { class: "dbody" });
  const foot = h("div", { class: "dfoot" });
  dlg.append(h("div", { class: "dhead" }, head, button("✕", close, "x", { "aria-label": "Close" })), body, foot);
  dlg.addEventListener("cancel", (e) => { e.preventDefault(); close(); });
  // The products it may cover: this one (fixed), then the model's others
  // (a linked new-sales line's treaties are its parent's).
  const cover = [line, ...m.lines.filter((l) => l !== line && !l.new_sales_of)];
  const ticked = new Set([line.name]);
  const st = { dealName: line.name + " deal", deals: null, picking: false, choice: undefined };
  const tickedLines = () => cover.filter((l) => ticked.has(l.name));
  const prods = () => tickedLines().map((l) => ({ line: l.name, product: l.product, view: viewOf(m, l.product) }));
  const isDeal = () => ticked.size > 1;
  api.deals(true).then((r) => { st.deals = r.deals || []; if (tilesBox.isConnected && !isDeal()) drawTiles(); }).catch(() => { st.deals = []; });
  const joinable = () => (st.deals || []).filter((d) => !d.error && d.treaties.length && !d.products.some((p) => p.line === line.name) &&
    d.treaties.every((t) => takesTreaty(env.info, t)) && !d.treaties.some((t) => all(env).some((x) => x.t.name === t.name)));

  const tilesBox = h("div", { id: "preset-step" });
  const coverBox = h("div", { id: "cover-box" });
  const covers = h("p", { class: "small", id: "deal-covers" });
  const dealName = () => h("label", { class: "field block", "data-input": "deal" }, h("span", { class: "label", text: "Deal name" }),
    h("input", { type: "text", value: st.dealName, "aria-label": "Deal name", oninput: (e) => { st.dealName = e.target.value; } }));
  const nameBox = h("div", { id: "deal-name-box" });
  const coverPanel = () => {
    const onTick = () => {
      covers.textContent = coversWord(prods());
      fill(nameBox, isDeal() ? dealName() : null);
      drawTiles();
    };
    const rows = cover.map((l) => {
      const fixed = l === line;
      const cb = h("input", { type: "checkbox", checked: ticked.has(l.name), disabled: fixed, "aria-label": "Covers " + l.name,
        onchange: () => { if (cb.checked) ticked.add(l.name); else ticked.delete(l.name); onTick(); } });
      return h("label", { class: "cover-row row", "data-cover": l.name }, cb, h("strong", { text: l.name }), h("span", { class: "muted small", text: m.productLabel(l.product) }), tagOf(viewOf(m, l.product)),
        fixed ? h("span", { class: "muted small", text: "this product" }) : null);
    });
    covers.textContent = coversWord(prods());
    fill(nameBox, isDeal() ? dealName() : null);
    return h("div", { class: "deal-cover", id: "deal-cover" }, h("h3", { text: "Does this treaty cover other products too?" }), h("div", { class: "cover-list" }, rows), nameBox, covers);
  };
  // coversLine is the one line above the question: this product only, or
  // the deal's products, with the link that opens the tick list in place.
  const coversLine = () => {
    const link = (text) => button(text, () => { st.picking = true; drawCover(); }, "link", { id: "cover-link" });
    const names = tickedLines().map((l) => l.name);
    return h("p", { class: "covers-line", id: "covers-line" }, "Covers ", ...(isDeal() ? [andList(names), " · ", link("Change")]
      : [h("strong", { text: line.name }), " only · ", link("Add other products to make a deal")]));
  };
  const drawCover = () => fill(coverBox, cover.length < 2 ? null : st.picking ? coverPanel() : coversLine());
  const tile = (p, disabled) => h("button", { type: "button", class: "tile", "data-preset": p.id, disabled: !!disabled, onclick: () => terms(p) },
    h("strong", { text: p.tile.title }), h("span", { class: "small muted", text: p.tile.line }));
  const linkTo = (id, text, onclick, disabled) => button(text, onclick, "link", { "data-preset": id, disabled: !!disabled });
  const drawTiles = () => {
    // A deal with an annuity product takes the annuity view's choices; its
    // presets the products can't all take are shown disabled, with why.
    const deal = isDeal(), infos = tickedLines().map((l) => infoOf(m, l.product));
    const view = deal ? dealView(prods()) : env.view;
    const choices = choicesFor(view);
    if (!choices.some(([c]) => c === st.choice)) st.choice = choices[0][0];
    const list = (deal ? presets.map((p) => ({ ...p, title: (view === "annuity" && p.title_annuity) || p.title })) : presetsFor(view));
    const off = deal ? list.filter((p) => !offered(p, infos)) : [];
    const shown = list.filter((p) => p.tile && p.choice === st.choice);
    const cap = list.find((p) => p.id === "cap");
    const join = deal ? [] : joinable();
    const links = [
      st.choice === YRT && cap ? linkTo("cap", "Retention cap", () => terms(cap), off.includes(cap)) : null,
      join.length ? linkTo("join", "Join an existing deal", () => joinList(join)) : null,
      deal ? null : linkTo("other", "Something else", () => interview(null)),
    ].filter(Boolean);
    fill(tilesBox, h("h3", { class: "take-q", text: "What does the reinsurer take?" }),
      segmented("What does the reinsurer take?", choices, st.choice, (c) => { st.choice = c; drawTiles(); }, { idPrefix: "reins-take", class: "take" }),
      off.length ? h("p", { class: "help warn", id: "deal-notice", text: view === "annuity" ? DEAL_ANNUITY_NOTE : "Retentions and bands aren't offered: a product in the deal can't hold one on its face." }) : null,
      h("div", { class: "tiles", id: "preset-tiles" }, shown.map((p) => tile(p, off.includes(p)))),
      links.length ? h("p", { class: "small tile-links", id: "preset-links" }, links.flatMap((l, i) => (i ? [h("span", { class: "muted", text: " · " }), l] : [l]))) : null);
  };
  const tiles = () => {
    head.textContent = "Add treaty";
    drawCover();
    fill(body, coverBox, tilesBox);
    drawTiles();
    fill(foot, button("Cancel", close));
  };
  // filled: terms were entered for the draft, which now waits for Save.
  const interview = (draft, filled) => {
    close();
    const t = draft || {};
    if (!draft) setForm({ t, env, view: env.view, others: listed(env).map((x) => x.t), named: false }, st.choice);
    openTreatyPage(env, { draft: t }, { named: !!draft, filled });
    if (filled) shell.setDirty(true);
  };
  const joinList = (ds) => {
    head.textContent = "Join an existing deal";
    fill(body, h("p", { class: "muted small", text: "The deals whose every treaty this product can take. Joining links the deal first on this product; its terms stay one file, shared." }),
      h("div", { class: "join-list", id: "join-list" }, ds.map((d) => h("div", { class: "card join", "data-join-deal": d.name },
        h("div", { class: "row" }, h("strong", { class: "grow", text: d.name }), button("Join", () => join(d), "primary small", { "data-join": d.rel })),
        h("div", { class: "row chips" }, d.products.length ? d.products.map((p) => h("span", { class: "chip" }, p.line + " ", tagOf(p.view))) : h("span", { class: "muted small", text: "No product uses it yet" })),
        d.treaties.map((t) => h("div", { class: "small muted", text: t.name + ": " + summary(t) }))))));
    fill(foot, button("Back", tiles), h("span", { class: "grow" }), button("Cancel", close));
  };
  const join = async (d) => {
    line.reinsurance = [d.rel, ...linkItems(line.reinsurance)];
    if (!(await saveLines(m, m.lines))) return;
    close();
    toast(`${line.name} joined ${d.name}`);
    await reload(env);
    // The product's allowance row, in the drawer of the deal's first
    // treaty that takes one.
    const at = all(env).find((x) => x.file.path === d.path && x.t.form !== YRT);
    if (at) openTreatyPage(env, at, { focus: "allowance_pct_of_premium_by_policy_year" });
  };
  const terms = (p) => {
    head.textContent = p.title;
    const deal = isDeal();
    const vals = {};
    // Every input starts blank; a reinsurers input with two blank rows.
    for (const i of p.inputs) vals[i.key] = i.kind === "rates" ? { table: "", scalar: 1 } : i.kind === "reinsurers" ? [{}, {}] : undefined;
    const ctx = () => ({ names: listed(env).map((x) => x.t.name), nar: lineBasis(env) });
    // ask is the engine's verdict on the line with the preset's treaties
    // added: the errors they would add (null: no answer).
    const ask = async () => {
      const made = p.build(vals, ctx());
      const r = await checkWith(env, env.own, lineRules(env, env.own, [...(env.own ? env.own.values.treaties : []), ...env.presets, ...made]));
      return r ? { errors: newErrors(env.check, r), most: r.most } : null;
    };
    // A deal's allowance is by product (a row each), else the preset's.
    const alw = Object.fromEntries(tickedLines().map((l) => [l.name, []]));
    const byProduct = deal && p.inputs.some((i) => i.kind === "allowance");
    const err = h("div", { class: "werr", role: "alert", id: "preset-errors" });
    const note = h("div", { class: "help", id: "preset-note" });
    const add = button(deal ? "Create deal" : p.inputs.some((i) => i.kind === "reinsurers") || p.id === "coins_yrt" ? "Add treaties" : "Add treaty", async () => {
      const missing = missingInputs(p, vals);
      if (missing.length) { err.textContent = "Still to enter: " + missing.join(", ") + "."; return; }
      if (p.check && p.check(vals)) { err.textContent = p.check(vals); return; }
      add.disabled = true;
      if (!deal) {
        // An answer about values changed since (update) is dropped.
        clearTimeout(timer);
        const n = ++asked;
        err.textContent = "";
        const r = await ask();
        if (n !== asked) { add.disabled = false; return; }
        if (r && r.errors.length) { add.disabled = false; err.textContent = r.errors.map((e) => e.text).join(" "); return; }
      }
      if (deal) {
        const msg = await createDeal(env, p, vals, byProduct ? alw : null, tickedLines(), st.dealName);
        add.disabled = false;
        if (msg) { err.textContent = msg; return; }
        close();
        return;
      }
      env.presets.push(...p.build(vals, ctx()));
      close();
      shell.setDirty(true);
      draw(env);
    }, "primary", { id: deal ? "create-deal" : "preset-add" });
    // update checks each value as entered, then (shortly after, with every
    // input filled in) the treaties with the engine.
    let timer = 0, asked = 0;
    const update = () => {
      err.textContent = p.check ? p.check(vals) : "";
      note.textContent = p.note ? p.note(vals) : "";
      clearTimeout(timer);
      const n = ++asked;
      if (deal || err.textContent || missingInputs(p, vals).length) return;
      timer = setTimeout(async () => {
        const r = await ask();
        if (n !== asked || !r || !dlg.isConnected) return;
        if (!err.textContent) err.textContent = r.errors.map((e) => e.text).join(" ");
        if (r.most && p.id === "cap") note.textContent = [p.note ? p.note(vals) : "", r.most + "."].filter(Boolean).join(" ");
      }, 250);
    };
    const dir = env.own ? dirname(env.own.path) : env.m.dir;
    const change = deal ? null : button("Change", () => {
      const first = p.build(vals, ctx())[0];
      interview(first, entered(vals));
    }, "link small", { id: "preset-change" });
    const inputs = p.inputs.filter((i) => !(byProduct && i.kind === "allowance")).map((i) => presetInput(env, i, vals, update, dir));
    fill(body, h("div", { class: "row chips", id: "preset-chips" }, p.chips.map((c) => h("span", { class: "tag", text: c })), change),
      deal ? dealName() : null,
      h("div", { class: "fields" }, inputs,
        byProduct ? h("div", { class: "field block", "data-input": "allowance" }, h("span", { class: "label", text: "Allowance by product" }),
          allowanceTable(prods(), alw, (l, v) => { alw[l] = v; }),
          h("div", { class: "help", text: "If every row is the same it is written once in the deal; otherwise the most common goes in the deal and the others on their products. No values: none." })) : null),
      note, err);
    fill(foot, button("Back", tiles), deal ? h("span", { class: "small", id: "deal-foot", text: "Saved as a shared deal and linked to: " + tickedLines().map((l) => l.name).join(", ") }) : null,
      h("span", { class: "grow" }), button("Cancel", close), add);
    update();
  };
  tiles();
  document.body.append(dlg);
  dlg.showModal();
}

// createDeal writes a deal: deals/<slug of its name>.yaml beside the
// projection, with its name and the preset's treaties (named apart from
// every ticked product's), then names it first on each ticked line, with
// the allowance overrides where a product's allowance is not the deal's;
// the projection saved once. Resolves to what is wrong, or "".
async function createDeal(env, p, vals, alw, lines, dealName) {
  const { m } = env;
  const name = String(dealName || "").trim();
  if (!name) return "Give the deal a name.";
  const slug = dealSlug(name);
  if (!slug) return "A deal's name needs a letter or a digit.";
  const path = m.dir + "/deals/" + slug + ".yaml";
  const doc = await api.doc("reinsurance", path, "", true).catch(() => ({ exists: true }));
  if (doc.exists) return `deals/${slug}.yaml is taken: give the deal another name.`;
  const taken = [];
  for (const l of lines) {
    for (const rel of treatyFiles(l.reinsurance)) {
      const d = await api.doc("reinsurance", resolvePath(m.dir, rel), "", true).catch(() => null);
      for (const t of (d && d.values && d.values.treaties) || []) taken.push(t.name);
    }
  }
  let made = p.build(vals, { names: taken, nar: lineBasis(env) });
  const split = alw ? splitAllowance(alw, lines.map((l) => l.name)) : null;
  if (split) made = made.map((t) => (t.form !== YRT ? { ...t, allowance_pct_of_premium_by_policy_year: flat(split.default) } : t));
  const r = await api.saveDoc({ kind: "reinsurance", path, values: { deal: name, treaties: made } });
  if (!r.saved) return "Not created: " + (r.errors || []).join("; ");
  const rel = relTo(m.dir, path);
  for (const l of lines) {
    const o = split && split.overrides[l.name];
    const link = o !== undefined && o !== null ? { file: rel, allowance_overrides: Object.fromEntries(made.filter((t) => t.form !== YRT).map((t) => [t.name, o])) } : rel;
    l.reinsurance = [link, ...linkItems(l.reinsurance)];
  }
  if (!(await saveLines(m, m.lines))) return `deals/${slug}.yaml is written, but the products do not name it: the model was not saved.`;
  toast(`Created the deal ${name}, for ${andList(lines.map((l) => l.name))}`);
  await reload(env);
  if (!r.ok) shell.banner("bad", "Saved, but the deal does not load:", r.errors);
  return "";
}

// entered reports whether a preset's inputs hold an answer: a cleared one is
// blank again, and a rate table's scalar of 1 is what the row starts with.
const entered = (x, key) => (x && typeof x === "object" ? Object.entries(x).some(([k, y]) => entered(y, k)) : has(x) && !(key === "scalar" && x === 1));

// presetInput is one input of a preset's terms.
function presetInput(env, i, vals, update, dir) {
  const ctx = { dir, choices: env.m.schema.scenario_choices };
  const setv = (v) => { vals[i.key] = v; update(); };
  const wrap = (w) => h("div", { class: "field block", "data-input": i.key }, h("span", { class: "label", text: i.name }), w);
  switch (i.kind) {
    case "text": return wrap(h("input", { type: "text", value: vals[i.key] || "", "aria-label": i.name, oninput: (e) => setv(e.target.value) }));
    case "share": return wrap(field({ key: i.key, name: i.name, kind: "number", unit: i.unit || "share", rate: true, share: true, placeholder: i.example === undefined ? "" : String(i.example) }, vals[i.key], setv));
    case "amount": return wrap(field({ key: i.key, name: i.name, kind: "number", unit: i.unit }, vals[i.key], setv));
    case "allowance": return wrap(field({ key: i.key, name: i.name, kind: "vector", vec_start: 1, vec_label: "policy year" }, vals[i.key], setv));
    case "modco_rate": return wrap(field({ key: i.key, name: i.name, kind: "rate" }, vals[i.key], setv, ctx));
    case "rates": return wrap(ratesPair(i.name, vals[i.key], (r) => setv(r), dir, ctx));
    case "reinsurers": return wrap(reinsurersInput(i, vals, update, dir, ctx));
  }
  return null;
}

// ratesPair is a rate table and its scalar, as a preset asks them.
function ratesPair(name, r, onChange, dir, ctx) {
  const cur = { ...(r || {}) };
  return h("div", { class: "row" },
    h("div", { class: "grow" }, field({ key: "table", name: name + " table", kind: "path", is_table: true }, cur.table, (x) => { cur.table = relTo(dir, (x || "").trim()); onChange({ ...cur }); }, ctx)),
    h("span", { class: "muted", text: "×" }),
    field({ key: "scalar", name: name + " scalar", kind: "number", unit: "×" }, cur.scalar, (x) => { cur.scalar = x; onChange({ ...cur }); }));
}

// reinsurersInput: the reinsurers of a pool or a cap, a row each.
function reinsurersInput(i, vals, update, dir, ctx) {
  const box = h("div", { class: "reinsurer-rows" });
  const draw = () => {
    const rs = vals[i.key];
    fill(box, h("table", { class: "rules" },
      h("thead", {}, h("tr", {}, h("th", { text: "Reinsurer" }), ...(i.bands ? [h("th", { text: "Share below the limit" }), h("th", { text: "Share above it" })] : [h("th", { text: "Share" })]), h("th", { text: "Rates" }), h("th"))),
      h("tbody", {}, rs.map((r, n) => {
        // A share that is not a number is kept as NaN, so the preset's check
        // refuses it while the cell is marked.
        const num = (key, label) => h("td", {}, h("input", { type: "text", inputMode: "decimal", value: r[key] ?? "", "aria-label": `Reinsurer ${n + 1} ${label}`,
          placeholder: i.example && i.example[key] !== undefined ? String(i.example[key]) : "",
          oninput: (e) => { r[key] = checkNumber(e.target) ?? undefined; update(); } }));
        return h("tr", { "data-reinsurer-row": n + 1 },
          h("td", {}, h("input", { type: "text", value: r.reinsurer || "", "aria-label": `Reinsurer ${n + 1} name`, placeholder: "Reinsurer " + String.fromCharCode(65 + n), oninput: (e) => { r.reinsurer = e.target.value; update(); } })),
          ...(i.bands ? [num("share_low", "share below"), num("share_high", "share above")] : [num("share", "share")]),
          h("td", {}, ratesPair(`Reinsurer ${n + 1} rates`, r.rates || { scalar: 1 }, (x) => { r.rates = x; update(); }, dir, ctx)),
          h("td", {}, rs.length > 1 ? button("✕", () => { rs.splice(n, 1); draw(); update(); }, "x", { "aria-label": "Remove reinsurer " + (n + 1) }) : null));
      }))),
    button("Add reinsurer", () => { rs.push({}); draw(); update(); }, "small"));
  };
  if (!Array.isArray(vals[i.key])) vals[i.key] = [];
  for (const r of vals[i.key]) if (!r.rates) r.rates = { scalar: 1 };
  draw();
  return box;
}
