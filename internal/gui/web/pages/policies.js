// pages/policies.js: the product page's Policies section (UI01_6a): the
// Policies page (#/product/<line>/policies: rows to the In-force file and
// New sales, the records' totals as its read-back), the In-force file
// page (policies/inforce) and its Load filter (policies/filter), and the
// link the input pages map their in-force fields through (ctx.inforce).
//
// The In-force file page keeps the record's identity: the File row (its
// records, columns, when it was read; the chevron picks another file,
// matched by header: POST /api/inforce/attach), As of (the projection's
// valuation date), Load filter (off: every record; on: the line's
// keep_records rules, keeprows.js); the identity fields as a mapping grid
// (each field, its column, the first record's value, its blank or odd
// values: a date's snap, the plans, a coded field's codes matched to
// words, a blank's two-way pick); Columns used by input pages (each
// in-force field an input page reads, read only, with a crumb to the row
// that maps it; an input no column feeds is not listed); Other in-force fields
// (those no page reads, mapped here through the source picker); the
// columns not used; the read-back. A new product lands here with what
// was matched by name filled in, and a note naming the identity fields
// to map before it can run.
//
// mapField is the source field's In-force pick on every page
// (inforcemap.js): it writes the format through the layout wizard's open
// and save (/api/layouts/open, /api/layouts/save), asking first whether
// to move a column another field reads, and, when another line reads the
// format, whether to change it for every product or copy it for this one.
// What stops a run (blocking: a needed input with no column, a code not
// matched, a description with no strategy) is the page's "Before this
// product can run".

import { api } from "../api.js";
import { h, button, toast, basename, resolvePath, fill, askSharedFormat, modal, switchInput } from "../ui.js";
import { relTo } from "../picker.js";
import { shell } from "../shell.js";
import { fieldName } from "../form.js";
import { layoutOf } from "../layout.js";
import { readback, note, fileNote, dropdown } from "../kit.js";
import { mappedColumn, readerOf, mappedRow, absentWords } from "../inforcemap.js";
import { BALANCES, balanceRows, balanceNote } from "../guaranteebalances.js";
import { keepChips } from "../keeprows.js";
import { saveLines } from "./assumptions.js";
import { salesTaken, salesShown, salesRow as plansRow } from "./newsales.js";
import { LISTS, strategiesBody, summaryLine, confirmText } from "./strategyfile.js";
import { listBody, wordsOf as listWords, summaryLine as listLine, confirmText as listConfirmText } from "./listrow.js";
import { scrollToField } from "./doc.js";
import { openFormat, sniffColumns, saveFormat, columnSpec, confirmMove } from "../formatwrite.js";
import { isCoded, codeStatus, codeTable, codeSpec, wordsOf, unmatchedText as codesText, usedByLink } from "./codedfields.js";
import { plural, lbl, linkRow, actRow, group, fileRow as fileRowOf, asOfRow as asOfRowOf, mappedCol as mappedColOf, mappingGrid, layoutHomes, usedRow, unusedRow as unusedRowOf, noColumnNote, noColumnEntries, entryValueNotes } from "../inforcepage.js";

// SUBS are the Policies section's sub-pages: In-force file, Load filter.
export const SUBS = ["inforce", "filter"];

// HOMES are the in-force fields an input page's widget reads (the
// layout's in-force rows are found from the layout): by field, its page
// (section), the row's place and label, and its unit.
const HOMES = {
  modal_premium: { section: "premiums", label: "Scheduled premium", where: "Scheduled premium", unit: "$ / mode" },
  premium_mode: { section: "premiums", label: "Premium mode", where: "Scheduled premium", unit: "mode" },
  pay_years: { section: "premiums", label: "Premium-paying years", where: "Scheduled premium", unit: "years" },
  credited_rate: { section: "crediting", label: "Current credited rate", where: "Current rate", unit: "rate / year" },
  loan_balance: { section: "loans", label: "Loan balance", where: "Rates", unit: "$" },
  loan_rate: { section: "loans", label: "Loan rate", where: "Rates", unit: "rate / year" },
  strategy_values: { section: "strategies", label: "Strategy balances", where: "each strategy", unit: "$" },
};

// FILE_LEVEL are the in-force fields of the file itself, not an input of
// a cash flow: they stay on the In-force file page.
const FILE_LEVEL = ["cohort", "block", "treaty", "smoker", "uw_class"];

// HOME is the input page (section ids, the first the product has) a field
// the layout has no row for is mapped on; a field not here goes to Product
// features. A column mapping lives on the page whose cash flow uses it.
const HOME = {
  target_premium: ["premiums"], premium_face: ["premiums"], premium_pattern: ["premiums"], modal_premium_by_policy_year: ["premiums"],
  premium_credit: ["premiums", "dividends"], premium_credit_held: ["premiums", "dividends"],
  // Current balances (CB1): the section's rows are the layout's; these say
  // where a field goes on a page whose layout has no row for it.
  policy_count: ["balances"], premiums_paid: ["balances"],
  surrender_charge_face: ["charges", "premiums"],
  guaranteed_fund: ["crediting"], minimum_cash_value: ["features"],
  dividend_option: ["dividends"], pua_face: ["dividends"], dividend_accumulations: ["dividends"],
  loan_collateral: ["loans"], loan_balance: ["loans"], loan_rate: ["loans"],
  grace_months_in_default: ["lapse"], grace_arrears_fees: ["lapse"], grace_arrears_coi: ["lapse"],
  commission_paid: ["commissions"],
  riders: ["riders"], rider_amounts: ["riders"], rider_life_sex: ["riders"], rider_life_issue_age: ["riders"],
};
for (const n of ["glwb_benefit_base", "glwb_withdrawals_started", "glwb_start_age", "glwb_rider", "glwb_roll_up_years", "glwb_guaranteed_amount", "glwb_utilization_reached", "glwb_roll_up_base",
  "glwb_withdrawing_policies", "glwb_withdrawing_values", "glwb_withdrawing_base", "glwb_withdrawing_amount", "glwb_withdrawing_roll_up_base", "glwb_withdrawing_minimum_cash_value"]) HOME[n] = ["riders", "features"];
// Product features: the face over time, the cover's end, return of
// premium, graded death benefit, post-level term, the secondary
// guarantees' state, ISWL's increased sum assured.
for (const n of ["face_growth", "face_change_policy_year", "face_before_change", "initial_face", "coverage_years", "coverage_to_age",
  "rop_years", "rop_pct", "rop_paid_on", "rop_interest", "graded_pcts", "plt_to_age", "increased_face", "shadow_account_value",
  "sg_status", "sg_specified_premium", "sg_premiums_paid", "sg_minimum_due", "sg_lost_guarantees", "sg_failed_last_test", "sg_deficit"]) HOME[n] = ["features"];
// Extended term and an indexed account's strategy state: Product features, as
// before (a home of their own is an open question, the open questions list 4).
for (const n of ["eti_amount", "eti_expiry_month", "eti_endowment"]) HOME[n] = ["features"];
for (const n of ["strategies", "strategy_premium_allocation", "strategy_current_rates", "strategy_term_returns_to_date", "strategy_average_sum",
  "strategy_average_start", "strategy_average_months", "term_months_elapsed"]) HOME[n] = ["features"];
// The payout annuity's contract terms: it has no Product features page, so
// they are mapped on Policies › In-force file, under Also read from the
// file (the open questions list, 3a).
for (const n of ["benefit_type", "deferral_months", "rated_years", "annuity_form", "annuity_payment", "annuity_frequency", "annuitant_status", "certain_years", "temporary_years", "survivor_pct",
  "reduce_on", "refund_type", "rop_interest", "payments_to_date", "payment_timing", "payment_basis", "first_payment_date", "deferral_death_benefit",
  "cola_type", "cola_rate", "lump_sums", "impairment_basis", "underwritten_life_expectancy", "medical_le_reduction"]) if (!(n in HOME)) HOME[n] = ["features"];

// HOME_GROUP is the group of its input page an in-force field's row goes
// in (UI04: no "From the in-force file" group): the first heading of the
// list the page has (a heading's start matches), else the page's first
// group.
const HOME_GROUP = {
  target_premium: ["Premium load", "Scheduled premium", "Premium"], premium_face: ["Scheduled premium", "Premium"], premium_pattern: ["Scheduled premium", "Premium"],
  modal_premium_by_policy_year: ["Scheduled premium", "Premium"], premium_credit: ["Scheduled premium", "Premium", "Dividend option"], premium_credit_held: ["Scheduled premium", "Premium", "Dividend option"],
  policy_count: ["Current balances"], premiums_paid: ["Current balances"], surrender_charge_face: ["Surrender charge", "Monthly charges"],
  guaranteed_fund: ["Guarantee", "Crediting"], minimum_cash_value: ["Minimum cash value", "Nonforfeiture"],
  dividend_option: ["Dividend option", "Option"], pua_face: ["Dividend option", "Option"], dividend_accumulations: ["Dividend option", "Option"],
  loan_collateral: ["Rates"], grace_months_in_default: ["When a policy"], grace_arrears_fees: ["When a policy"], grace_arrears_coi: ["When a policy"],
  commission_paid: ["Chargebacks", "Commissions"], eti_amount: ["Extended term"], eti_expiry_month: ["Extended term"], eti_endowment: ["Extended term"],
  rop_years: ["Return of premium"], rop_pct: ["Return of premium"], rop_paid_on: ["Return of premium"], rop_interest: ["Return of premium"],
  graded_pcts: ["Graded"], plt_to_age: ["Post-level term"], initial_face: ["Death benefit"], face_growth: ["Death benefit"],
};
for (const n of Object.keys(HOME)) if (/^glwb_/.test(n)) HOME_GROUP[n] = ["Lifetime income riders"];

// homeDeclared says whether an in-force field's home is written down here:
// a widget's (HOMES), an input page's (HOME) or the file's own
// (FILE_LEVEL). Every field of the catalog a product reads that is not
// an identity field or a layout row must be (e2e TestInforceHomeDeclared).
export const homeDeclared = (name) => name in HOMES || name in HOME || FILE_LEVEL.includes(name);

const andList = (xs) => (xs.length <= 1 ? xs.join("") : xs.slice(0, -1).join(", ") + " and " + xs[xs.length - 1]);
const upper = (t) => (t ? String(t).charAt(0).toUpperCase() + String(t).slice(1) : t);

// The GLWB fields are shown under their heading.
// FLOOR_ATTRIBUTE is the attribute an attach reads the guaranteed minimum
// from (floorAttribute, inforcesources.go; a test keeps them the same).
const FLOOR_ATTRIBUTE = "guaranteed_min_rate";
const GLWB_FEATURE = "glwb";
const RETURNS = "strategy_term_returns_to_date";
// UNDERWRITING are the fields an underwritten product always lists, and
// their short names in the things to confirm.
const UNDERWRITING = { smoker: "Smoker", uw_class: "Class" };
// SECOND_LIFE are a term rider's second life fields and their names.
const SECOND_LIFE = { rider_life_sex: "Spouse's sex", rider_life_issue_age: "Spouse's issue age" };

const enc = (p) => encodeURIComponent(p);

// SG_BALANCES are the in-force fields holding the secondary guarantees'
// openings in guarantee order: each opening is set on its guarantee, a
// row per guarantee on Product features (guaranteebalances.js), never as
// a field of its own; a format still reading one keeps reading.
const SG_BALANCES = new Set(Object.values(BALANCES).flat().map((b) => b.field));
const norm = (s) => String(s || "").toUpperCase().replace(/[^A-Z0-9]/g, "");
// nf is a column's value in a range, without losing the file's precision;
// a whole number under 10,000 (a year) has no thousands separator.
const nf = (x) => Number(x).toLocaleString("en-US", { maximumFractionDigits: 6, useGrouping: !(Number.isInteger(Number(x)) && Math.abs(x) < 10000) });
const flatValue = (v) => (Array.isArray(v) ? (v[0] && typeof v[0] === "object" && "value" in v[0] ? v[0].value : v) : v);

// catalog is the in-force catalog's fields, read once.
let catalog = null;
const inforceCatalog = () => (catalog ||= api.layoutCatalogs().then((r) => (r.catalogs.find((c) => !c.asset) || { fields: [] }).fields).catch(() => []));

// strategyNames are the basis' strategy names, from the form's values.
function strategyNames(values, product) {
  const v = values[product === "iul" ? "indexed_universal_life.strategies" : "fixed_indexed_annuity.strategies"];
  const out = [];
  const walk = (x) => {
    if (Array.isArray(x)) x.forEach(walk);
    else if (x && typeof x === "object") { if (typeof x.name === "string") out.push(x.name); if ("value" in x) walk(x.value); }
  };
  walk(v);
  return [...new Set(out)];
}

// inputsOf is the product's inputs: [{f, why}] with why "" for an input
// listed, else why it is not asked (a column naming it is then not needed).
export function inputsOf({ cat, product, featureOn, values, summary, line, features }) {
  const s = summary || {};
  const mapped = (n) => !!(s.mapped && s.mapped[n]);
  const label = (name) => ((features || []).find((ft) => ft.name === name) || { label: name }).label;
  const out = [];
  for (const f of cat) {
    if (!(f.products || []).includes(product) && !(f.hidden || []).includes(product)) continue;
    let why = "";
    const off = (f.features || []).length && !f.features.some(featureOn) ? f.features : null;
    const fx = (f.fixed || {})[product];
    if (off) why = "not asked: " + off.map(label).join(", ") + " off";
    else if (fx && (flatValue(values[fx.key]) || "") !== fx.unless) why = "not asked: " + fx.why;
    else if (f.other && f.name !== "plan_code" && !(f.asked || []).includes(product) && !mapped(f.name) && !(s.varies || []).includes(f.name)) why = "not asked: no assumption varies by it";
    else if (f.name === "treaty" && !mapped(f.name) && !line.reinsurance) why = "not asked: the product is not reinsured";
    else if (f.name === "commission_paid" && !mapped(f.name) && !featureOn("chargebacks")) why = "not asked: no commission chargebacks";
    else if (f.name === GLWB_RIDER && !mapped(f.name) && !Array.isArray(glwbValue(values, product))) why = "not asked: one income rider, which every policy holds";
    // A field the format reads anyway is listed: its column is used.
    if (why && mapped(f.name) && !off && !fx) why = "";
    out.push({ f: f.name === GLWB_RIDER ? riderField(f, values, product, s) : f, why });
  }
  return out;
}

// GLWB_RIDER is the in-force field naming a policy's income rider design
// (SPEC_V10): a coded field whose values are the product's designs, then
// none.
const GLWB_RIDER = "glwb_rider";

// glwbValue is the product's GLWB block on the page: one block, a list of
// designs, or nothing.
function glwbValue(values, product) {
  const key = { fda: "account_value.contract.glwb", fia: "fixed_indexed_annuity.contract.glwb" }[product];
  return key && values ? values[key] : undefined;
}

// riderField is glwb_rider with its values: the designs on the page (else
// the summary's, from the saved file), then none.
function riderField(f, values, product, s) {
  const v = glwbValue(values, product);
  const names = Array.isArray(v) ? v.map((d) => d && d.name).filter(Boolean) : [];
  const choices = names.length ? [...names, "none"] : (s.choices || {})[GLWB_RIDER] || [];
  return { ...f, choices, choice_words: { none: "No income rider" } };
}

// BY_YEAR are the lists of one entry per policy year (SPEC_V6): read from
// one column per policy year (PREM_Y1, PREM_Y2, …: the format's columns:),
// or, legacy, from one column with the years separated by |.
const BY_YEAR = ["modal_premium_by_policy_year"];

// yearColumns are a file's families of numbered columns, each a header
// stem and its columns in number order from 1 (PREM_Y1 … PREM_Y20), at
// least two; a stem naming the premium first, then the longest.
export function yearColumns(names) {
  const fams = new Map();
  for (const n of names) {
    const m = /^(.*?)(\d+)$/.exec(n);
    if (!m || !m[1]) continue;
    const k = m[1].toUpperCase();
    if (!fams.has(k)) fams.set(k, { stem: m[1], at: new Map() });
    fams.get(k).at.set(Number(m[2]), n);
  }
  const out = [];
  for (const f of fams.values()) {
    const cols = [];
    for (let i = 1; f.at.has(i); i++) cols.push(f.at.get(i));
    if (cols.length >= 2) out.push({ stem: f.stem, cols });
  }
  const prem = (f) => (/PREM/i.test(f.stem) ? 0 : 1);
  return out.sort((a, b) => prem(a) - prem(b) || b.cols.length - a.cols.length);
}

// yearsText is a by-year list's columns in words: "PREM_Y1 … PREM_Y20 · 20
// policy years, one column each".
const yearsText = (cols) => `${cols[0]} … ${cols[cols.length - 1]} · ${cols.length} policy years, one column each`;

// sourceOf is a row's source: {kind, chip, from}.
function sourceOf(f, s, product) {
  const mp = s.mapped && s.mapped[f.name];
  if (mp && mp.columns && mp.columns.length > 1 && BY_YEAR.includes(f.name)) return { kind: "column", chip: "Columns", from: yearsText(mp.columns) };
  if (mp && mp.columns && mp.columns.length === 1 && BY_YEAR.includes(f.name)) return { kind: "column", chip: "Column", from: mp.columns[0] + " · the years separated by | (legacy)" };
  if (mp && mp.columns && mp.columns.length) return { kind: "column", chip: "Column", from: mp.columns.join(", ") };
  if (mp) return { kind: "typed", chip: "Typed", from: "Always " + (mp.value != null ? mp.value : (mp.list || []).join(", ")) };
  if (f.name === "id") return { kind: "row", chip: "Row number", from: "R1, R2, … the row number" };
  if ((f.needed || []).includes(product) || (s.needs_missing || []).includes(f.name)) return { kind: "missing", chip: "Missing", from: "Needed, and not in the file" };
  return { kind: "default", chip: "Not in file", from: defaultText(f, product) };
}

// defaultText is what a field not in the file is, in words: "Taken as 0",
// "Not in the file: the account value".
export function defaultText(f, product) {
  const d = String(((f.defaults || {})[product] || f.default || "")).replace(/\.$/, "");
  if (!d) return "Not in the file: left blank";
  return /^-?[\d.]+$/.test(d) || /^[YN]$/.test(d) ? "Taken as " + d : "Not in the file: " + d[0].toLowerCase() + d.slice(1);
}

// blankMeaning is what a field means when no column feeds it, in words,
// for a product: its declared blank meaning, else its default (UI02_2d);
// "" when none is declared.
export function blankMeaning(f, product) {
  if (!f) return "";
  const d = String((f.blank_by || {})[product] || (f.defaults || {})[product] || f.default || "").replace(/\.$/, "");
  return d === "blank" ? "" : d;
}

// attrUses are the inputs whose rules vary by, or read, each in-force
// attribute: by attribute, the inputs' names (an item's own, the cap of a
// strategy, say; a decrement's part with the decrement's name, "Mortality
// scale"), from the form's values and the liability schema's fields.
export function attrUses(fields, values, product) {
  const out = {};
  const hit = (a, name) => { (out[a] ||= []).includes(name) || out[a].push(name); };
  const scan = (v, name, item) => {
    if (Array.isArray(v)) { v.forEach((x) => scan(x, name, item)); return; }
    if (!v || typeof v !== "object") return;
    if (v.when && typeof v.when === "object") {
      Object.keys(v.when).forEach((a) => hit(a, name));
      scan(v.value, name, item);
      scan(v.raw, name, item);
      return;
    }
    if (typeof v.from_inforce === "string") hit(v.from_inforce, name);
    if (item) { for (const d of item) if (d.key in v) scan(v[d.key], fieldName(d, product), d.item); return; }
    Object.values(v).forEach((x) => scan(x, name, null));
  };
  const nameOf = (f) => (f.composite ? f.composite.charAt(0).toUpperCase() + f.composite.slice(1).replace(/_/g, " ") + " " + fieldName(f, product).toLowerCase() : fieldName(f, product));
  for (const f of fields || []) if (f.key in values) scan(values[f.key], nameOf(f), f.item);
  return out;
}

// checkText is a field's one check line from the summary's counts.
function checkText(fs) {
  if (!fs) return "";
  const parts = [];
  const counts = fs.counts || {};
  const vals = Object.entries(counts).filter(([v]) => v.trim() !== "");
  if (fs.min != null && fs.max != null) parts.push(fs.min === fs.max ? nf(fs.min) : `${nf(fs.min)} – ${nf(fs.max)}`);
  else if (vals.length && vals.length <= 6 && !fs.counts_many) parts.push(vals.sort((a, b) => b[1] - a[1]).map(([v, n]) => `${v} ${n.toLocaleString("en-US")}`).join(" · "));
  else if (fs.many || fs.counts_many) parts.push("many values");
  const blanks = Object.entries(counts).filter(([v]) => v.trim() === "").reduce((a, [, n]) => a + n, 0);
  parts.push(blanks ? `${blanks.toLocaleString("en-US")} blank` : "no blanks");
  return parts.join(" · ");
}

// policiesSection({m, line, onChange, focus, uses, attached}) is a line's
// Policies section: body(sub) its pages, link the input pages' view of the
// file (ctx.inforce), attach, blocking, and the summary's reads. focus: a
// field whose source picker opens once read (?src=); attached: the page
// was opened just after a file was attached (the note says what was
// matched by name).
export function policiesSection({ m, line, onChange, onFirstRead, focus, uses, attached }) {
  const shown = !!(line.inforce && line.inforce_layout);
  let form = null, s = null, cat = null, sniffed = null, layoutsInfo = null;
  let rows = [], confirm = [], notAsked = [];
  // The File columns panel: open (its drawer), and its own state (the form
  // and the pairs or columns being set), kept across redraws until the
  // summary is read again.
  let fileCols = null, stratState = {};
  // A list group's File columns panel (listrow.js): its drawer and state,
  // by the group's codes' field.
  let listCols = null, listState = {};
  // heard: the strategy list's (indexstrategies.js) hearing each read.
  let heard = null;
  // listeners hear each read of the summary (link.listen: the policy
  // loans block, loans.js), while drawn.
  const listeners = new Set();
  const layoutPath = () => (s && s.layout) || resolvePath(m.dir, line.inforce_layout);
  const filePath = () => (s && s.inforce) || resolvePath(m.dir, line.inforce);

  // whenLeft runs fn, which draws the inputs again, at once, or once the
  // box being typed in is left: never under the caret, nor over text that
  // is not a number.
  const whenLeft = (fn) => {
    if (!document.activeElement?.matches("#main input:not([type=checkbox], [type=radio]), #main textarea") && shell.canSave()) return fn();
    document.getElementById("main").addEventListener("focusout", () => setTimeout(() => whenLeft(fn), 0), { once: true });
  };

  async function load() {
    if (!shown) { cat = await inforceCatalog(); if (line.inforce) await loadDraft(); else drawPages(); return; }
    [s, cat] = await Promise.all([api.summary({ line: line.name }).catch(() => null), inforceCatalog()]);
    const first = !readAt;
    readAt = new Date();
    stratState = {}, listState = {};
    draw();
    // The input pages' In-force picks, drawn before the file was read.
    whenLeft(() => {
      if (first && onFirstRead) onFirstRead();
      for (const fn of listeners) fn();
    });
    if (focus) { const f = focus; focus = null; setTimeout(() => openAt(f), 0); }
  }

  // ---- a file with no format yet (draft) ----------------------------
  // No field is required (a blank sex, issue age or issue date runs at its
  // blank meaning), so attaching a file writes its format at once; a line
  // has no format only when the attach could not write one (a file with no
  // header row, say). Until then the page reads the file's sniff: the
  // identity fields matched by header (the catalog's aliases) are the
  // draft's, the summary a stand-in made from the sniff (draftSummary);
  // mapping a field writes the format (createFormat).
  let draft = null;
  async function loadDraft() {
    sniffed = await api.layoutSniff({ path: filePath() }).catch((e) => ({ error: e.message }));
    draft = { fields: {} };
    if (sniffed && !sniffed.error && sniffed.file_type === "delimited" && sniffed.header) {
      for (const f of cat.filter((x) => x.identity)) {
        const i = (sniffed.suggest || {})[f.name];
        if (i != null && sniffed.columns[i]) draft.fields[f.name] = sniffed.columns[i].name;
      }
      s = draftSummary();
    } else {
      draft.error = sniffed && sniffed.error ? sniffed.error : "the file has no header row to map its columns by";
    }
    const first = !readAt;
    readAt = new Date();
    if (form) compute();
    drawPages();
    if (onChange) onChange();
    if (first && onFirstRead) onFirstRead();
  }
  // draftSummary is the summary's stand-in for a draft: the file's records
  // and columns, the draft's mappings, each column's first value.
  function draftSummary() {
    const cols = sniffed.columns || [];
    const at = (name) => cols.find((c) => c.name === name);
    const mapped = {}, first = {}, fields = {};
    for (const [f, col] of Object.entries(draft.fields)) {
      const c = at(col);
      mapped[f] = { columns: [col] };
      first[f] = c && c.samples && c.samples.length ? [c.samples[0]] : [];
      if (c && !c.many) fields[f] = { values: c.values || [], blanks: c.blanks || 0 };
    }
    const used = new Set(Object.values(draft.fields));
    return { draft: true, inforce: filePath(), records: sniffed.records || 0, columns: cols.map((c) => c.name), mapped, first, fields,
      unused: cols.map((c) => c.name).filter((n) => !used.has(n)), codes: {}, totals: {}, needs_missing: [] };
  }
  // createFormat writes the draft as the line's format, once it maps a
  // field, and opens the page again on it.
  let created = "", creating = false, mappingRevision = 0;
  async function createFormat(revision) {
    if (revision !== mappingRevision) return false;
    layoutsInfo ||= await api.layouts().catch(() => ({ layouts: [] }));
    if (revision !== mappingRevision) return false;
    const taken = new Set((layoutsInfo.layouts || []).map((l) => l.path));
    let path = "";
    for (let n = 1; ; n++) {
      path = m.dir + "/inforce/" + line.name + (n > 1 ? "_format_" + n : "_format") + ".yaml";
      if (!taken.has(path)) break;
    }
    const L = { name: line.name + " in-force file", file: { type: "delimited", delimiter: sniffed.delimiter, header: true, skip_rows: sniffed.skip_rows || 0 }, fields: {}, attributes: {} };
    for (const [f, col] of Object.entries(draft.fields)) {
      const sp = { column: col };
      const c = (sniffed.columns || []).find((x) => x.name === col);
      if ((catField(f) || {}).kind === "date" && c && c.dates && c.dates.length) sp.date_format = c.dates[0];
      L.fields[f] = sp;
    }
    if (created) path = created;
    creating = !created;
    const r = await api.layoutSave({ path, edit: !!created, sample: "", product: "", columns: (sniffed.columns || []).map((c) => ({ name: c.name })), layout: L }).catch((e) => ({ error: e.message }));
    creating = false;
    if (!r || r.error) { shell.banner("bad", "Not saved:", [r ? r.error : "the format could not be saved"]); return false; }
    created = path;
    // A newer draft (even an empty one) must edit this file before linking it.
    if (revision !== mappingRevision) return false;
    const lines = m.lines.map((l) => (l.name === line.name ? { ...l, inforce_layout: relTo(m.dir, path) } : l));
    if (!(await saveLines(m, lines))) return false;
    line.inforce_layout = relTo(m.dir, path);
    if (revision !== mappingRevision) return false;
    toast("Saved " + basename(path));
    const to = pageHref("inforce") + "?attached=1";
    if (location.hash === to) window.dispatchEvent(new HashChangeEvent("hashchange"));
    else location.hash = to;
    return true;
  }
  // mapDraft maps a field in the draft (moving a column another field
  // reads, asked first); the format is written once it maps a field.
  async function mapDraft(name, col) {
    const other = col ? Object.keys(draft.fields).find((k) => k !== name && draft.fields[k] === col) : "";
    if (other) {
      const ok = await modal({ title: "Move the column?", body: h("p", { id: "move-column", text: `${col} is read for ${labelOf(other)}. Read it for ${labelOf(name)} instead? ${labelOf(other)} is then not mapped.` }),
        actions: [{ label: "Cancel" }, { label: "Move it", primary: true, value: true }] });
      if (!ok) return false;
      delete draft.fields[other];
    }
    if (col) draft.fields[name] = col; else delete draft.fields[name];
    s = draftSummary();
    const revision = ++mappingRevision;
    if (Object.keys(draft.fields).length || creating || created) return shell.queueSave(() => createFormat(revision));
    if (form) compute();
    drawPages();
    if (onChange) onChange();
    return true;
  }

  // compute sets rows, confirm and notAsked from the summary and the form.
  function compute() {
    rows = [], confirm = [], notAsked = [];
    if (!s || !cat || !form) return;
    const values = form.values();
    const list = inputsOf({ cat, product: line.product, featureOn: (n) => form.featureOn(n), values, summary: s, line, features: m.schema.features });
    const confirmed = new Set(s.defaults_confirmed || []);
    let strat = null;
    const groupRows = new Map();
    for (const { f: f0, why: why0 } of list) {
      const { f, why } = secondLife(f0, why0);
      if (why) { notAsked.push({ f, why }); continue; }
      // A list group's lists (listrow.js): one row, where the first of
      // them is, in its codes' field's section.
      const lr = listOf(f.name);
      if (lr) {
        let g = groupRows.get(lr.group.names);
        if (!g) {
          const nf0 = (cat || []).find((x) => x.name === lr.group.names) || f;
          g = { kind: "list", group: lr.group, f: { name: lr.group.names, label: lr.group.label }, checks: [], head: "", lists: [] };
          groupRows.set(lr.group.names, g);
          rows.push(g);
        }
        g.lists.push(f);
        continue;
      }
      // The strategy lists: one row, where the first of them is.
      if (LISTS.includes(f.name)) {
        if (!strat) { strat = { kind: "strategies", f: { name: "strategies", label: "Index strategies" }, checks: [], head: "", lists: [] }; rows.push(strat); }
        strat.lists.push(f);
        continue;
      }
      const src = sourceOf(f, s, line.product);
      const checks = (s.checks || []).filter((c) => c.field === f.name);
      const r = { f, src, checks,
        head: (f.features || []).includes(GLWB_FEATURE) ? "Lifetime withdrawal benefit" : "" };
      if (src.kind === "missing") r.confirm = { kind: "needed", text: `${f.label}: needed, and not in the file. The run cannot start.` };
      // A coded field's codes (codedfields.js): one not matched stops a run.
      const cf = isCoded(f) && src.kind === "column" ? (s.codes || {})[f.name] : null;
      if (cf) {
        r.codes = cf;
        if (cf.unmatched && !r.confirm) r.confirm = { kind: "code", text: codesText(f, cf) };
      }
      if (f.name in UNDERWRITING) underwritingConfirm(r, confirmed);
      if (r.confirm) confirm.push(r);
      rows.push(r);
    }
    if (strat) strategiesConfirm(strat, confirmed);
    for (const g of groupRows.values()) listConfirm(g);
  }

  // secondLife is a rider's second life field as listed: asked only while
  // a term rider on a second life is defined (or the format reads it),
  // named for it ("Spouse's sex (TERM_SPOUSE)").
  function secondLife(f, why) {
    const label = SECOND_LIFE[f.name];
    if (!label || why) return { f, why };
    const riders = ((s.lists || {}).riders || {}).items || [];
    const on = riders.filter((it) => it.second_life).map((it) => it.name);
    if (!on.length) return (s.mapped || {})[f.name] ? { f, why } : { f, why: "not asked: no rider on a second life" };
    return { f: { ...f, label: `${label} (${on.join(", ")})` }, why };
  }

  // listOf is the list group row a field is a list of (s.lists), or null.
  function listOf(name) {
    return Object.values((s && s.lists) || {}).find((r) => r.group && (r.group.fields || []).includes(name)) || null;
  }

  // listConfirm sets a list group row's source and its things to confirm:
  // its lists needed and not in the file, codes with no item (both stop a
  // run).
  function listConfirm(r) {
    const row = s.lists[r.group.names] || {};
    const W = listWords(r.group);
    const missing = r.lists.some((f) => sourceOf(f, s, line.product).kind === "missing");
    r.missing = missing;
    r.src = missing ? { kind: "missing", chip: "Missing" } : row.form === "pairs" ? { kind: "column", chip: "Pairs" }
      : row.form === "columns" ? { kind: "column", chip: "Columns" } : row.form === "one" ? { kind: "column", chip: "Column" } : { kind: "default", chip: "Not in file" };
    r.confirm = null;
    const add = (c) => { r.confirm ||= c; confirm.push({ f: { name: r.group.names }, confirm: c }); };
    if (missing) add({ kind: "needed", text: `${r.group.label}: needed, and not in the file. The run cannot start.` });
    if (row.unmatched) add({ kind: "list", text: listConfirmText(row, W) });
  }

  // underwritingConfirm sets a smoker or class row's thing to confirm
  // (codes not matched are the coded field's, above): not in the file, the
  // keyed tables the basis loads by it: with no composite block
  // the run would stop (Missing, from needs_missing); with one, every
  // policy reads the composite rates, to confirm unless confirmed.
  function underwritingConfirm(r, confirmed) {
    const name = UNDERWRITING[r.f.name];
    if (r.src.kind !== "default" && r.src.kind !== "missing") return;
    const keyed = (s.tables || []).filter((t) => (t.keys || []).includes(r.f.name));
    if (!keyed.length) return;
    const files = (ts) => ts.map((t) => basename(t.name)).join(" and ");
    const none = keyed.filter((t) => !(t.composite || []).includes(r.f.name));
    if (none.length) {
      r.src = { kind: "missing", chip: "Missing", from: "Needed: a table has no composite rates" };
      r.confirm = { kind: "needed", text: `${name} is not in the file and ${files(none)} ${none.length === 1 ? "has" : "have"} no composite rates: the run would stop.` };
      return;
    }
    if (confirmed.has(r.f.name)) return;
    r.confirm = { kind: "default", text: `${name} is not in the file: every policy reads the composite rates of ${files(keyed)}.`, choose: "Choose column", fine: "Composite is right" };
  }

  // strategiesConfirm sets the strategies row's source and its things to
  // confirm: the lists needed and not in the file, descriptions with no
  // strategy (both stop a run), and the returns to date taken as 0 while
  // policies are mid-term.
  function strategiesConfirm(r, confirmed) {
    const row = s.strategies || {};
    const missing = r.lists.some((f) => sourceOf(f, s, line.product).kind === "missing");
    r.missing = missing;
    r.src = missing ? { kind: "missing", chip: "Missing" } : row.form === "pairs" ? { kind: "column", chip: "Pairs" }
      : row.form === "columns" ? { kind: "column", chip: "Columns" } : row.form === "one" ? { kind: "column", chip: "Column" } : { kind: "default", chip: "Not in file" };
    r.confirms = [];
    const add = (name, c) => { r.confirms.push(c); confirm.push({ f: { name }, confirm: c }); };
    if (missing) add("strategies", { kind: "needed", text: "Index strategies: needed, and not in the file. The run cannot start." });
    if (row.unmatched) add("strategies", { kind: "strategy", text: confirmText(row) });
    const ret = r.lists.find((f) => f.name === RETURNS);
    r.returnsNote = "";
    if (ret && !(s.mapped || {})[RETURNS] && s.mid_term > 0 && !confirmed.has(RETURNS)) {
      const mid = `${s.mid_term.toLocaleString("en-US")} ${s.mid_term === 1 ? "policy" : "policies"} mid-term`;
      add(RETURNS, { kind: "default", text: `${ret.label} taken as 0: ${mid}` });
      r.returnsNote = `return to date taken as 0 · ${mid}`;
    }
    r.confirm = r.confirms[0] || null;
  }

  function draw() {
    compute();
    drawPages();
    if (fileCols) drawFileColumns();
    if (listCols) drawListColumns();
    if (onChange) onChange();
    if (heard) heard();
  }

  // ---- the pages: Policies, In-force file, Load filter ---------------
  // Each page's host is drawn again on each read of the summary; the
  // product page puts the host of the route's page in its frame.
  const hosts = { "": h("div", { class: "policies", id: "policies-page" }), inforce: h("div", { class: "policies", id: "inforce-page" }),
    filter: h("div", { class: "policies", id: "filter-page" }) };
  // The records are current as of the valuation date of the projection
  // that runs them: the page reads no projection's date (PJ1a §5).
  let readAt = null, notes = () => [];

  function drawPages() {
    fill(hosts[""], policiesPage());
    fill(hosts.inforce, inforcePage());
    fill(hosts.filter, filterPage());
  }

  const P = line.product;
  // The rows and groups (plural, lbl, linkRow, actRow, group) are the
  // records file page's, shared with an asset class's Holdings
  // (inforcepage.js).
  const catField = (name) => (cat || []).find((f) => f.name === name) || null;
  const labelOf = (name) => (catField(name) || { label: name === "strategies" ? "Index strategies" : name }).label;
  const mappedCol = (name) => mappedColOf(s, name);
  const isMapped = (name) => !!(s && (s.mapped || {})[name]);
  const amount = (x) => {
    const a = Math.abs(x || 0);
    const short = (d, w) => `${(x / d).toLocaleString("en-US", { maximumFractionDigits: 1 })} ${w}`;
    return a >= 1e9 ? short(1e9, "billion") : a >= 1e6 ? short(1e6, "million") : Math.round(x || 0).toLocaleString("en-US");
  };
  const plans = () => { const fs = s && (s.fields || {}).plan_code; return fs && !fs.many ? (fs.values || []).filter((v) => v !== "") : null; };
  const countWords = (n) => ["no", "one", "two", "three", "four", "five", "six", "seven", "eight", "nine", "ten"][n] || n.toLocaleString("en-US");

  // identityFields are the record's identity fields this product reads
  // (the catalog's identity, in its order): smoker and class on an
  // underwritten product (asked), else while the format reads them.
  function identityFields() {
    return (cat || []).filter((f) => f.identity && ((f.products || []).includes(P) || (f.hidden || []).includes(P)) &&
      (!f.other || f.name === "plan_code" || (f.asked || []).includes(P) || isMapped(f.name))).sort((a, b) => a.identity - b.identity);
  }
  // homes are the in-force fields an input page of this product reads
  // (UI01_6a: their mapping is set there): the layout's in-force rows,
  // then the fields a page's widget reads (HOMES), each {key, label,
  // section, sub, where, unit}.
  function homes() {
    // A field the product reads only when a format maps it (hidden: an
    // FDA's pay_years) is no page's input.
    const offers = (k) => { const f = catField(k); return !cat || (f && ((f.products || []).includes(P) || ((f.hidden || []).includes(P) && isMapped(k)))); };
    return layoutHomes(layoutOf(m.schema, P), { offers, labelOf, extra: HOMES });
  }
  // crumbWord is the page a field is mapped on: its sub-page's title, else
  // its section's.
  const crumbWord = (x) => (x.sub ? x.where.split(" › ")[1] || x.where : x.where.split(" › ")[0]);
  const homeHref = (x) => "#/product/" + enc(line.name) + "/" + x.section + (x.sub ? "/" + x.sub : "");

  // homeSectionOf is the input page whose cash flow reads an in-force
  // field the layout has no row for (HOME: the first of its pages this
  // product has), "" for a field of the file itself (FILE_LEVEL).
  function homeSectionOf(name) {
    if (FILE_LEVEL.includes(name)) return "";
    const have = new Set(((layoutOf(m.schema, P) || {}).sections || []).map((x) => x.id));
    return (HOME[name] || ["features"]).find((id) => have.has(id)) || "";
  }

  // notReadWords: the read-back while the file's records are not read.
  const notReadWords = () => (line.inforce ? ["The in-force file's policies can't be read yet: map its identity fields on In-force file."] : ["No policies in force: choose an in-force file."]);

  // BALANCE_WORDS are Current balances' fields in its read-back: the
  // summary's total each sums, and its words.
  const BALANCE_WORDS = { policy_count: ["policies", "policies"], face: ["face", "face"], account_value: ["account_value", "account value"], premiums_paid: ["premiums_paid", "premiums paid to date"] };

  // balanceWords is Current balances' read-back (CB1): the records, then
  // the total of each of the section's fields (the layout's rows, in
  // order); those no column is picked for in a sentence of their own, "no
  // column picked" (the file may still have one of that name).
  function balanceWords() {
    if (!(s && !s.error && !s.draft && s.records)) return notReadWords();
    const sec = (((layoutOf(m.schema, P) || {}).sections) || []).find((x) => x.id === "balances");
    const keys = [];
    for (const b of (sec && sec.blocks) || []) for (const it of b.items || []) if (it.kind === "inforce" && BALANCE_WORDS[it.key]) keys.push(it.key);
    const t = s.totals || {};
    const given = keys.filter((k) => BALANCE_WORDS[k][0] in t), missing = keys.filter((k) => !(BALANCE_WORDS[k][0] in t));
    const list = (xs) => xs.flatMap((x, i) => [i === 0 ? "" : i === xs.length - 1 ? " and " : ", ", ...x]);
    const out = [h("b", { text: plural(s.records, "record", "records") })];
    if (given.length) out.push(": ", ...list(given.map((k) => [h("b", { text: amount(t[BALANCE_WORDS[k][0]]) }), " " + BALANCE_WORDS[k][1]])));
    out.push(".");
    if (missing.length) {
      const words = missing.map((k) => BALANCE_WORDS[k][1]);
      words[0] = words[0][0].toUpperCase() + words[0].slice(1);
      out.push(" ", ...list(words.map((w) => [w])), ": no column picked.");
    }
    return out;
  }

  // ---- Policies ------------------------------------------------------
  function policiesPage() {
    const linked = m.linkedOf(line.name);
    const salesOn = linked.length > 0 || !!line.new_business;
    const file = line.inforce ? basename(filePath()) : "";
    const fileSmall = !line.inforce ? "No in-force file yet"
      : !s ? file : (s.error && !s.records) || s.draft ? `${file} · ${s.draft ? plural(s.records || 0, "record", "records") + " · " : ""}its identity fields are not mapped yet`
        : `${file} · ${plural(s.records || 0, "record", "records")}`;
    const salesSmall = linked.length ? "Sold as " + linked.map((l) => l.name).join(", ") : line.new_business ? "The product's own sales plan (" + basename(line.new_business) + ")" : "No new sales";
    // Policies › New sales (UI01_6b) when the build shows it; else the
    // linked line's page, or the state alone; no row in a build without
    // new sales (the beta) for a line with none.
    const salesHref = linked.length ? "#/product/" + enc(linked[0].name) : null;
    const salesRow = salesTaken(line) ? plansRow(m, line) : salesHref ? linkRow("New sales", salesSmall, salesOn ? "On" : "Off", salesHref, { id: "policies-new-sales" })
      : salesShown() || salesOn ? h("div", { class: "row", id: "policies-new-sales" }, lbl("New sales", salesSmall), h("span", { class: "val", text: salesOn ? "On" : "Off" })) : null;
    // The totals are Current balances' read-back (CB1, balanceWords).
    const ps = plans();
    const rb = s && !s.error && !s.draft && s.records ? [h("b", { text: plural(s.records, "policy", "policies") }), " in force" + (ps && ps.length ? ` in ${countWords(ps.length)} plan${ps.length === 1 ? "" : "s"}` : ""), "."]
      : notReadWords();
    return [group("", linkRow("In-force file", fileSmall, null, pageHref("inforce"), { id: "policies-inforce" }), salesRow),
      group("Read-back", readback(...rb)), ...notes()];
  }

  // ---- In-force file -------------------------------------------------
  function inforcePage() {
    const out = [];
    if (attached && shown && s && cat && !s.error && !s.draft) out.push(attachedNote(s));
    // The inputs the format reads from a column this file lacks: one
    // quiet note (they read blank).
    const blankNote = shown && s && cat && !s.draft ? noColumnNote([...(s.no_column || []).map(labelOf), ...(s.no_column_attrs || [])], undefined, noColumnEntries(s, labelOf)) : null;
    if (blankNote) out.push(blankNote);
    // A list's entries whose columns the file lacks, read as the format's
    // value for a blank.
    if (shown && s && cat && !s.draft) out.push(...entryValueNotes(s, labelOf));
    out.push(group("", fileRow(), asOfRow(), linkRow("Load filter", "Rules for which records this product takes from the file", (line.keep_records || []).length ? "On" : "Off", pageHref("filter"), { id: "inforce-load-filter" })));
    if (P === "spia") {
      const sw = switchInput("Allow repeated policy IDs", !!line.allow_duplicate_ids, (on) => shell.queueSave(async () => {
        const next = { ...line };
        if (on) next.allow_duplicate_ids = true; else delete next.allow_duplicate_ids;
        if (await saveLines(m, m.lines.map(l => l === line ? next : l))) {
          if (on) line.allow_duplicate_ids = true; else delete line.allow_duplicate_ids;
        }
        await load();
      }));
      sw.id = "allow-duplicate-ids";
      out.push(group("Benefit streams", h("div", { class: "row" }, lbl("Allow repeated policy IDs"), sw),
        readback("Each record is a separate benefit stream. Valuations and scoped runs require a unique ID for each stream.")));
    }
    if (!line.inforce) return out;
    if (!shown && (!draft || draft.error)) {
      out.push(note("warn", `${basename(filePath())} can't be mapped yet: ${draft && draft.error ? draft.error : "reading it…"}.`));
      return out;
    }
    if (!s || !cat) { out.push(h("p", { class: "muted small", text: "Reading the in-force file…" })); return out; }
    if (s.error && !s.records) {
      // Red only for a file that cannot be found or read; any other message is quiet.
      const lost = /cannot be (found|read)/.exec(s.error);
      out.push(lost ? fileNote(`The in-force file ${basename(filePath())} can't be ${lost[1]}.`) : h("p", { class: "muted small", id: "inforce-error", text: s.error }));
    }
    out.push(group("Record identity and dates", identityGrid()));
    out.push(group("Columns used by input pages", ...usedRows()));
    out.push(group("Also read from the file", ...otherRows((n) => !homeSectionOf(n), true)));
    out.push(group("Not used", unusedRow()));
    out.push(group("Read-back", readback(...inforceWords())));
    return out;
  }

  // attachedNote is the green note after an attach: "Matched 17 of 22
  // columns by their headers, including the current rate (CUR_RATE) and
  // the guaranteed minimum (GUAR_RATE). 5 columns aren't used yet."
  function attachedNote(s) {
    const cols = (s.columns || []).length, unused = (s.unused || []).length;
    const cur = s.mapped && s.mapped.credited_rate && (s.mapped.credited_rate.columns || []).join(", ");
    const floor = s.attr_columns && s.attr_columns[FLOOR_ATTRIBUTE];
    const named = [cur ? `the current rate (${cur})` : "", floor ? `the guaranteed minimum (${floor})` : ""].filter(Boolean);
    const text = `Matched ${(cols - unused).toLocaleString("en-US")} of ${cols.toLocaleString("en-US")} columns by their headers` +
      (named.length ? ", including " + named.join(" and ") : "") + "." +
      (unused ? ` ${unused.toLocaleString("en-US")} ${unused === 1 ? "column isn't" : "columns aren't"} used yet.` : "");
    return h("p", { class: "banner ok attached-note", id: "attached-note", role: "note", text });
  }

  function fileRow() {
    if (!line.inforce) return fileRowOf({ id: "inforce-file", none: "No in-force file yet", choose: () => chooseFile() });
    const others = ((s && s.used_by) || []).filter((n) => n !== line.name);
    return fileRowOf({ id: "inforce-file", path: filePath(), file: basename(filePath()), records: s ? s.records || 0 : null, columns: s ? (s.columns || []).length : 0, readAt,
      also: others.length ? "its format also read by " + others.join(", ") : "", choose: () => chooseFile() });
  }

  function asOfRow() {
    return asOfRowOf("inforce-as-of", "Records are current as of the projection's valuation date. Issue dates snap to the 1st.");
  }

  // identityGrid is the record identity's mapping grid: each field, the
  // column it reads (a dropdown; not mapped), the first record's value
  // and its blank or odd values.
  function identityGrid() {
    return mappingGrid({ summary: s, fields: identityFields(), mapField,
      readOf: (f, col) => (isMapped(f.name) && !col ? sourceOf(f, s, P).from : ""),
      kindOf: (f, col, read) => { const r = rows.find((x) => x.f.name === f.name); return r && r.src ? r.src.kind : col ? "column" : read ? "typed" : "default"; },
      smallOf: (f) => (f.other && f.name !== "plan_code" ? h("small", { text: "optional on life products" }) : null), oddCell });
  }

  // oddCell is a field's blank or odd values: what not mapping it means; a
  // date's snap; the plans; a coded field's codes (each matched to a
  // word) and its blanks with the two-way pick.
  function oddCell(f, col) {
    const needed = (f.needed || []).includes(P);
    if (!col) {
      if (f.name === "id") return "each policy is named R and its row number";
      if (f.name === "smoker") return "assumptions won't vary by smoker status";
      if (f.name === "uw_class") return "mortality won't vary by class";
      return defaultText(f, P);
    }
    const fs = (s.fields || {})[f.name] || {};
    const parts = [];
    const absent = absentWords((s.mapped || {})[f.name]);
    if (absent) return h("span", { "data-absent": f.name, text: absent });
    if (f.kind === "date") {
      const d = /^(\d{4})-(\d{2})-\d{2}/.exec(((s.first || {})[f.name] || [])[0] || "");
      if (d) parts.push("snaps to ", h("b", { text: `${d[1]}-${d[2]}-01` }));
    }
    if (f.name === "plan_code") {
      const ps = plans();
      if (ps && ps.length) parts.push(`${plural(ps.length, "plan", "plans")}: ${ps.slice(0, 4).join(", ")}${ps.length > 4 ? ", …" : ""}`);
    }
    const cf = isCoded(f) ? (s.codes || {})[f.name] : null;
    if (cf) {
      if (cf.unmatched) parts.push(codeStatus(f, cf, () => openCodes(f.name)));
      else if (!cf.coded && classNoted(f.name)) parts.push(h("a", { href: "#", "data-codes": f.name, "data-unmatched": "0", onclick: (e) => { e.preventDefault(); openCodes(f.name); } }, "codes ›"));
      else if (cf.coded) parts.push(h("a", { href: "#", "data-codes": f.name, "data-unmatched": "0", onclick: (e) => { e.preventDefault(); openCodes(f.name); } },
        `codes: ${cf.codes.slice(0, 3).map((c) => `${c.code} → ${wordsOf(f, c.value)}`).join(", ")}${cf.codes.length > 3 ? ", …" : ""}`));
    }
    const blanks = cf ? cf.blanks : fs.blanks || ((fs.counts || {})[""] || 0);
    if (blanks) {
      if (parts.length) parts.push(" · ");
      parts.push(h("b", { text: `${blanks.toLocaleString("en-US")} blank` }), " ");
      if (needed) parts.push("rejected");
      else if (cf) parts.push(blankPick(f, cf));
      else parts.push("taken as " + defaultText(f, P).replace(/^Taken as /, "").replace(/^Not in the file: /, ""));
    }
    return parts.length ? parts : "—";
  }

  // blankPick is a coded field's two-way pick for a blank cell: its
  // default, or the field's other value (written as blank:).
  function blankPick(f, cf) {
    const dflt = String(((f.defaults || {})[P] || f.default || "")).replace(/\.$/, "");
    const choices = f.choices || [];
    const base = choices.find((c) => c.toLowerCase() === dflt.toLowerCase()) || choices[0];
    const other = choices.find((c) => c !== base);
    const cur = cf.blank || "";
    const opt = (v, text) => h("button", { type: "button", class: (cur === v || (!cur && v === "")) ? "on" : "", "data-blank-pick": v || "default",
      onclick: () => writeFormat((L) => { const sp = L.fields[f.name]; if (!sp) return; if (v) sp.blank = v; else delete sp.blank; }) }, text);
    return h("span", { class: "pick", "data-blank": f.name }, opt("", wordsOf(f, base)), other ? opt(other, wordsOf(f, other)) : null);
  }

  // usedRows are the in-force fields some input page reads: each with
  // its source field (read only here) and a crumb to the row setting it;
  // one no column feeds is left out (its own page says so).
  function usedRows() {
    return homes().map((x) => {
      // The strategy balances: how the file holds the strategies and their
      // checks, the File columns from the button, each strategy's page
      // from the chevron.
      if (x.key === "strategy_values") {
        const r = rows.find((y) => y.kind === "strategies");
        if (r || (s.strategies && s.strategies.form)) {
          const sl = summaryLine(s.strategies, r && r.missing, r ? r.returnsNote : "");
          return h("div", { class: "row" + (r && r.confirm ? " review" : ""), id: "src-strategies", "data-used": x.key, "data-column": sl.from,
            "data-kind": r ? r.src.kind : "column", "data-state": sl.state, "data-strategies-line": sl.text },
            lbl(x.label, sl.text), button("File columns", () => openFileColumns(), "small", { "data-chip": "strategies" }),
            h("a", { class: "chev", href: homeHref(x), "aria-label": x.label + ": " + x.where, text: "›" }));
        }
      }
      const col = mappedColumn(s, x.key);
      // An input no column feeds is not listed: its own page says so.
      if (!col) return null;
      const f = catField(x.key);
      const cf = f && isCoded(f) ? (s.codes || {})[x.key] : null;
      // The column is not in this file: what every policy reads instead.
      const absent = absentWords((s.mapped || {})[x.key]);
      return usedRow(x, col, { href: homeHref(x),
        more: [absent ? h("span", { "data-absent": x.key, text: " · " + absent }) : null,
          cf ? [" · ", cf.unmatched ? codeStatus(f, cf, () => openCodes(x.key)) : h("a", { href: "#", "data-codes": x.key, onclick: (e) => { e.preventDefault(); openCodes(x.key); } }, "codes ›")] : null] });
    });
  }

  // otherRows are the in-force fields the layout has no row for, those
  // wanted(name) picks: each mapped one with its source picker (Change…),
  // then, with mapMore, a dropdown to map another. The In-force file page
  // takes the file's own (HOME has no page for them) and the dropdown; an
  // input page takes its own, each a row with its picker (otherInforce).
  function otherRows(wanted, mapMore) {
    const home = new Set(homes().map((x) => x.key));
    const ids = new Set(identityFields().map((f) => f.name));
    const mine = rows.filter((r) => !ids.has(r.f.name) && !home.has(r.f.name) && r.kind !== "strategies" && wanted(r.kind === "list" ? r.group.names : r.f.name));
    // An input page lists every field of its own, read or not, each with
    // its picker; the In-force file page lists those read, then the rest
    // in Map another field.
    const shownRows = mapMore ? mine.filter((r) => r.kind === "list" || r.src.kind !== "default") : mine;
    // The fields not read yet, and those no assumption varies by (a
    // cohort), offered in Map another field.
    const rest = [...mine.filter((r) => r.kind !== "list" && r.src.kind === "default" && !SG_BALANCES.has(r.f.name)),
      ...notAsked.filter((x) => /no assumption varies by it/.test(x.why) && !ids.has(x.f.name) && !home.has(x.f.name) && wanted(x.f.name)).map((x) => ({ f: x.f, src: sourceOf(x.f, s, P), checks: [] }))];
    // Each row: its label, how it is read, and its chip (the source picker,
    // or a list's File columns); a list's Define link to the block defining
    // its items.
    const chipBtn = (name, text, fn) => h("button", { type: "button", class: "chip src-" + text.toLowerCase().replace(/\W+/g, "-"), "data-chip": name, onclick: (e) => { e.stopPropagation(); fn(); } }, text);
    const out = shownRows.map((r) => {
      if (r.kind === "list") {
        const row = s.lists[r.group.names];
        const W = listWords(r.group);
        const sl = listLine(row, W, r.missing, s);
        const open = () => openListColumns(r.group.names);
        return h("div", { class: "row" + (r.confirm ? " review" : ""), id: "src-" + r.group.names, "data-other": r.group.names, "data-src": r.group.names, "data-kind": r.src.kind,
          "data-state": sl.state, "data-list-line": sl.text },
          h("div", { class: "lbl" }, h("span", { class: "fname", text: r.group.label }), h("small", { "data-list-from": r.group.names, text: sl.text })),
          W.defineText ? h("a", { href: "#", class: "small", "data-define": r.group.names, onclick: (e) => { e.preventDefault(); defineItem(r.group.names); } }, W.defineText + " ›") : null,
          h("span", { class: "val", text: r.src.chip }), chipBtn(r.group.names, "File columns", open));
      }
      const cf = r.codes;
      const codes = cf ? codeStatus(r.f, cf, () => openPicker(r)) : null;
      return h("div", { class: "row" + (r.confirm ? " review" : ""), id: "src-" + r.f.name, "data-other": r.f.name, "data-src": r.f.name, "data-kind": r.src.kind },
        h("div", { class: "lbl" }, h("span", { class: "fname", text: r.f.label }), h("small", {}, r.src.chip, codes ? [" · ", codes] : null,
          absentWords((s.mapped || {})[r.f.name]) ? h("span", { "data-absent": r.f.name, text: " · " + absentWords((s.mapped || {})[r.f.name]) }) : null)),
        h("span", { class: "val", text: r.src.from }), chipBtn(r.f.name, "Change…", () => openPicker(r)));
    });
    if (mapMore && rest.length) {
      const sel = dropdown("Map another field", rest.map((r) => [r.f.name, r.f.label]), "", (v) => { const r = rest.find((x) => x.f.name === v); if (r) openPicker(r); });
      sel.id = "map-another";
      out.push(h("div", { class: "row" }, lbl("Map another field"), sel));
    }
    return out;
  }

  // unusedRow is the columns read but ignored, in one row, and the
  // columns read as attributes with the inputs using each.
  function unusedRow() {
    const unused = s.unused || [];
    const uses = form ? attrUses(m.schema.kinds.liability.fields, form.values(), P) : {};
    const attrs = (s.attr_names || []).filter((a) => (s.attr_columns || {})[a] && uses[a]);
    return [unusedRowOf(unused, (n) => `${plural(n, "column", "columns")} not used yet. Any input page can point at one of them.`),
    // The columns read as attributes, each with the inputs that vary by it.
    attrs.length ? h("div", { class: "row dim tall", id: "attribute-columns" }, h("div", { class: "lbl" },
      h("span", { text: "Columns assumptions vary by" }),
      h("small", {}, attrs.flatMap((a, i) => [i ? " · " : "", h("span", { "data-attr-column": s.attr_columns[a], "data-attr": a,
        text: `${s.attr_columns[a]}${s.attr_columns[a].toLowerCase() === a ? "" : ` (as ${a})`}: used by: ` + uses[a].join(", ") }),
        // Its column is not in this file: what every policy reads instead.
        (s.attr_blank || {})[a] != null ? h("span", { "data-absent": a, text: " · " + absentWords({ absent: true, columns: [s.attr_columns[a]], blank: s.attr_blank[a] }) }) : null])))) : null];
  }

  // inforceWords is the In-force file page's read-back.
  function inforceWords() {
    const file = basename(filePath());
    const ps = plans();
    const out = [h("b", { text: plural(s.records || 0, "policy", "policies") }), ` from ${file}` + (ps && ps.length ? `, in ${countWords(ps.length)} plan${ps.length === 1 ? "" : "s"}` : "") + "."];
    for (const f of identityFields()) {
      const cf = isCoded(f) && mappedCol(f.name) ? (s.codes || {})[f.name] : null;
      if (cf && cf.blanks && !(f.needed || []).includes(P)) {
        const v = cf.blank || String(((f.defaults || {})[P] || f.default || "")).replace(/\.$/, "");
        out.push(` ${plural(cf.blanks, "record", "records")} with no ${f.label.toLowerCase()} ${cf.blanks === 1 ? "is" : "are"} treated as ${String(wordsOf(f, v)).toLowerCase()}.`);
      }
    }
    if (s.rejected) out.push(` ${plural(s.rejected, "row is", "rows are")} rejected.`);
    const hs = homes();
    const fed = hs.filter((x) => mappedColumn(s, x.key) || (x.key === "strategy_values" && s.strategies && s.strategies.form));
    out.push(` ${upper(countWords(fed.length))} ${fed.length === 1 ? "column feeds" : "columns feed"} input pages.`);
    return out;
  }

  // ---- Load filter -----------------------------------------------------
  function filterPage() {
    const rules = line.keep_records || [];
    const on = rules.length > 0;
    const sw = switchInput("Load filter", on, async (v) => {
      if (v) { if (!(await rowsUsed())) drawPages(); return; }
      const ok = await modal({ title: "Turn the load filter off?", body: h("p", { text: `${line.name} then takes every record of the file.` }),
        actions: [{ label: "Cancel" }, { label: "Turn it off", primary: true, value: true }] });
      if (!ok) { drawPages(); return; }
      const { saveKeepRows } = await import("./product.js");
      if (await saveKeepRows(m, line, null)) load(); else drawPages();
    });
    sw.id = "load-filter-switch";
    const out = [group("", h("div", { class: "row master" }, lbl("Load filter"), sw))];
    // The rules (keeprows.js): Every row while off; Choose rows… turns
    // the filter on.
    out.push(group("Rules", h("div", { class: "row tall", id: "load-filter-rules" }, h("div", { class: "lbl" }, h("span", { class: "rules", id: "rows-used" }, keepChips(rules))),
      button(on ? "Edit rules…" : "Choose rows…", () => rowsUsed(), "small", { id: "keep-rows" }))));
    out.push(group("Read-back", readback(on ? `${line.name} takes the records its ${rules.length === 1 ? "rule keeps" : rules.length + " rules keep"} from ${line.inforce ? basename(filePath()) : "its file"}.`
      : `${line.name} takes every record of ${line.inforce ? basename(filePath()) : "its file"}.`)));
    return out;
  }

  const pageHref = (sub) => "#/product/" + enc(line.name) + "/policies" + (sub ? "/" + sub : "");

  async function rowsUsed() {
    const { editKeepRows } = await import("../keeprows.js");
    const { saveKeepRows } = await import("./product.js");
    const ok = await editKeepRows({ m, line, save: (rules) => saveKeepRows(m, line, rules) });
    if (ok) await load();
    return ok;
  }

  // classNoted reports whether the product's class note (the file's
  // classes a keyed table has no rates for) names the field as the one to
  // map: its codes can then be read as other classes.
  const classNoted = (name) => !!(s && s.class_note && s.class_note.field === name);

  // openCodes opens a coded field's code table: each code the file holds
  // matched to a word, and what a blank cell reads as.
  async function openCodes(name) {
    const f = catField(name);
    const cf = (s.codes || {})[name];
    if (!f || !cf) return;
    const state = {};
    const needed = (f.needed || []).includes(P);
    await modal({ title: f.label + " · codes", body: codeTable({ f, cf, codes: [], state, defaultText: needed ? "Not allowed: the row is rejected" : defaultText(f, P) }),
      actions: [{ label: "Cancel" }, { label: "Save", primary: true, value: true, run: () => writeFormat((L) => { const sp = L.fields[name]; if (sp) codeSpec(sp, state); }) }] });
  }

  // mapField maps an in-force field to a column of the file (null: not
  // mapped), writing the format; a column another field reads is moved,
  // asked first. False when nothing was written.
  async function mapField(name, col) {
    if (draft && !draft.error && s) return mapDraft(name, col);
    if (!shown || !s) { toast(line.inforce ? "Re-read the in-force file first: it has no file format yet." : "Choose the product's in-force file first, on Policies › In-force file.", "bad"); return false; }
    let other = col ? readerOf(s, col, name) : "";
    if (other) {
      const mp = s.mapped[other];
      if ((mp.columns || []).length > 1) { toast(`${col} is one of the columns ${labelOf(other)} reads: change it there.`, "bad"); return false; }
      // A column may feed two fields (the premium face from the face):
      // Read it for both keeps the other field's mapping (UI04).
      const ok = await confirmMove(col, labelOf(other), labelOf(name));
      if (!ok) return false;
      if (ok === "both") other = "";
    }
    sniffed ||= await api.layoutSniff({ path: filePath() }).catch(() => null);
    const f = catField(name);
    return writeFormat((L) => {
      if (other) delete L.fields[other];
      if (!col) { delete L.fields[name]; return; }
      const old = L.fields[name] && L.fields[name].column === col ? L.fields[name] : {};
      L.fields[name] = columnSpec(old, col, f, sniffed);
    });
  }

  // mapStrategy maps a strategy's amount to a column (one amount column
  // per strategy: the strategies list and strategy_values' columns),
  // asking first to move a column another field reads. False when nothing
  // was written.
  async function mapStrategy(name, col) {
    if (!shown || !s) { toast("Choose the product's in-force file first, on Policies › In-force file.", "bad"); return false; }
    const row = s.strategies || {};
    if (row.form && row.form !== "columns") { openFileColumns(); return false; }
    const other = readerOf(s, col, "strategy_values");
    if (other) {
      if (((s.mapped[other] || {}).columns || []).length > 1) { toast(`${col} is one of the columns ${labelOf(other)} reads: change it there.`, "bad"); return false; }
      const ok = await modal({ title: "Move the column?", body: h("p", { id: "move-column", text: `${col} is read for ${labelOf(other)}. Read it for ${name} instead? ${labelOf(other)} is then not mapped.` }),
        actions: [{ label: "Cancel" }, { label: "Move it", primary: true, value: true }] });
      if (!ok) return false;
    }
    return writeFormat((L) => {
      if (other) delete L.fields[other];
      const st = L.fields.strategies || {}, sv = L.fields.strategy_values || {};
      const names = (st.value_list || []).slice(), cols = (sv.columns || []).slice();
      const i = names.indexOf(name);
      if (i < 0) { names.push(name); cols.push(col); } else cols[i] = col;
      L.fields.strategies = { value_list: names };
      L.fields.strategy_values = { ...sv, columns: cols };
    });
  }

  // strategyBalance is a strategy's balance column (columns form), or how
  // the file holds the strategies' balances: {column, form, text}.
  function strategyBalance(name) {
    const row = s && s.strategies;
    if (!row || !row.form) return { column: "", form: "", text: "nothing points at a column yet" };
    if (row.form === "columns") {
      const c = (row.per_strategy || []).find((x) => x.strategy === name);
      return { column: c ? c.amount || "" : "", form: row.form, text: c && c.amount ? c.amount : "no column for this strategy" };
    }
    return { column: "", form: row.form, text: row.form === "pairs" ? "description and amount pairs" : "one column, | between strategies" };
  }

  // defineItem goes to the block defining a group's items (Features and
  // riders › Riders), closing the File columns drawer.
  function defineItem(names) {
    listCols?.close();
    scrollToField(names);
  }

  // openListColumns opens a list group's File columns panel in a drawer:
  // how the file holds its items, the pairs' columns, which item each
  // code is, the checks.
  function openListColumns(names) {
    if (!s || !(s.lists || {})[names]) return;
    document.querySelector("dialog.filecols")?.remove();
    const row = s.lists[names];
    const dlg = h("dialog", { class: "drawer filecols", "aria-label": "File columns", id: "list-columns", "data-list": names });
    const body = h("div", { class: "dbody" });
    const close = () => { dlg.close(); dlg.remove(); listCols = null; };
    dlg.addEventListener("close", () => { if (listCols && listCols.dlg === dlg) listCols = null; dlg.remove(); });
    dlg.append(h("div", { class: "dhead" }, h("h2", { text: `${row.group.label} · File columns` }), button("×", close, "small", { "aria-label": "Close" })), body);
    listCols = { dlg, body, close, names };
    drawListColumns();
    document.body.append(dlg);
    dlg.showModal();
  }

  function drawListColumns() {
    const row = (s.lists || {})[listCols.names];
    if (!row) { listCols.close(); return; }
    const W = listWords(row.group);
    const names = (row.items || []).map((b) => b.name);
    const state = (listState[listCols.names] ||= {});
    fill(listCols.body,
      h("p", { class: "muted small row" }, h("code", { text: basename(filePath()) }), ` · ${(s.records || 0).toLocaleString("en-US")} policies` + (names.length ? ` · product ${W.items}: ${names.join(", ")}` : ""),
        row.unmatched ? h("span", { class: "warn small", "data-to-resolve": "" }, `${row.unmatched} ${row.form === "pairs" ? (row.unmatched === 1 ? "code" : "codes") : row.unmatched === 1 ? W.item : W.items} to resolve before running`) : null),
      listBody({ s, row, line, state, save: writeFormat, redraw: drawListColumns, W, addItem: () => defineItem(listCols.names) }));
  }

  // ---- File columns ------------------------------------------------------
  // openFileColumns opens SPEC_I3a's panel in a drawer: how the file holds
  // the strategies, the pairs' columns, which strategy each description is,
  // the checks; at: "descriptions" scrolls to the descriptions' table.
  function openFileColumns(at) {
    if (!s) return;
    document.querySelector("dialog.filecols")?.remove();
    const dlg = h("dialog", { class: "drawer filecols", "aria-label": "File columns", id: "file-columns" });
    const body = h("div", { class: "dbody" });
    const close = () => { dlg.close(); dlg.remove(); fileCols = null; };
    dlg.addEventListener("close", () => { if (fileCols && fileCols.dlg === dlg) fileCols = null; dlg.remove(); });
    dlg.append(h("div", { class: "dhead" }, h("h2", { text: "Index strategies · File columns" }), button("×", close, "small", { "aria-label": "Close" })), body);
    fileCols = { dlg, body, close };
    drawFileColumns();
    document.body.append(dlg);
    dlg.showModal();
    if (at === "descriptions") document.getElementById("strat-descriptions")?.scrollIntoView({ block: "start" });
  }

  function drawFileColumns() {
    const row = s.strategies || {};
    const names = (row.basis || []).map((b) => b.name);
    const toResolve = row.unmatched ? h("span", { class: "warn small", "data-to-resolve": "" }, `${row.unmatched} ${row.form === "pairs" ? (row.unmatched === 1 ? "description" : "descriptions") : row.unmatched === 1 ? "strategy" : "strategies"} to resolve before running`) : null;
    fill(fileCols.body,
      h("p", { class: "muted small row" }, h("code", { text: basename(filePath()) }), ` · ${(s.records || 0).toLocaleString("en-US")} policies` + (names.length ? ` · product strategies: ${names.join(", ")}` : ""), toResolve),
      ...entryValueNotes({ mapped: Object.fromEntries(Object.entries(s.mapped || {}).filter(([f]) => f.startsWith("strategy_"))) }, labelOf),
      strategiesBody({ s, line, state: stratState, save: writeFormat, redraw: drawFileColumns, addStrategy: () => { fileCols.close(); location.hash = "#/product/" + encodeURIComponent(line.name) + "/strategies"; } }));
  }

  // ---- writing the format ---------------------------------------------
  // writeFormat changes the format (edit(L), on its state) and saves it:
  // for every product reading it, or, asked when another line reads it, as
  // a copy for this product.
  const writeFormat = (edit) => shell.queueSave(() => updateFormat(edit));
  async function updateFormat(edit) {
    layoutsInfo ||= await api.layouts().catch(() => ({ layouts: [] }));
    const info = (layoutsInfo.layouts || []).find((l) => l.path === layoutPath());
    const others = (s.used_by || (info && info.lines) || []).filter((n) => n !== line.name);
    const where = await askSharedFormat(others);
    if (!where) return false;
    const L = await openFormat(layoutPath(), edit);
    sniffed ||= await api.layoutSniff({ path: filePath() }).catch(() => null);
    const columns = sniffColumns(sniffed);
    let path = layoutPath();
    if (where === "copy") {
      const taken = new Set((layoutsInfo.layouts || []).map((l) => l.path));
      for (let n = 1; ; n++) {
        path = m.dir + "/inforce/" + line.name + (n > 1 ? "_format_" + n : "_format") + ".yaml";
        if (!taken.has(path) && path !== layoutPath()) break;
      }
      L.name = line.name + " in-force file";
    }
    // While a strategy description (or a list group's code) has no item
    // the file does not read (SPEC_I1a): the format is saved unchecked
    // against it, the row showing what it reads.
    const sample = (s.strategies && s.strategies.unmatched) || Object.values(s.lists || {}).some((r) => r.unmatched) ? "" : filePath();
    if (!(await saveFormat({ path, edit: where !== "copy", sample, columns, layout: L }))) return false;
    if (where === "copy") {
      const layout = relTo(m.dir, path);
      if (!(await saveLines(m, m.lines.map(l => l === line ? { ...l, inforce_layout: layout } : l)))) return false;
      line.inforce_layout = layout;
      layoutsInfo = null;
    }
    toast("Saved " + basename(path));
    await load();
    return true;
  }

  async function confirmDefault(name) {
    await writeFormat((L) => { L.defaults_confirmed = [...new Set([...(L.defaults_confirmed || []), name])]; });
  }

  // ---- the source picker ------------------------------------------------
  // openAt opens where a field is mapped: an identity field's row in the
  // grid, an input page's row (its page), the File columns of a list, else
  // the field's source picker.
  function openAt(name) {
    const lr = listOf(name);
    if (lr) { openListColumns(lr.group.names); return; }
    if (LISTS.includes(name)) {
      // How the file holds them, what is left to resolve and their
      // columns: File columns.
      openFileColumns();
      return;
    }
    const home = homes().find((x) => x.key === name);
    if (home) { location.hash = homeHref(home); return; }
    const cf = s && (s.codes || {})[name];
    // A coded identity field with a code not matched, or the class note's
    // field (classes a keyed table has no rates for, EM_2b): its codes.
    if (cf && (cf.unmatched || classNoted(name)) && identityFields().some((f) => f.name === name)) { openCodes(name); return; }
    const sel = document.querySelector(`select[data-map="${name}"]`);
    if (sel) { sel.scrollIntoView({ behavior: "smooth", block: "center" }); sel.focus(); return; }
    const r = rows.find((x) => x.f.name === name);
    if (r) openPicker(r);
  }

  async function openPicker(r) {
    document.querySelector("dialog.drawer")?.remove();
    sniffed ||= await api.layoutSniff({ path: filePath() }).catch(() => null);
    if (BY_YEAR.includes(r.f.name)) { openYearsPicker(r); return; }
    const f = r.f;
    const cols = sniffed ? sniffed.columns : [];
    // Ordered as the attach matches (headerColumn): the name or an alias,
    // then a fallback heading, then a header containing the name.
    const want = [norm(f.name), ...(f.aliases || [])];
    const best = (c) => (want.includes(norm(c.name)) ? 0 : (f.fallbacks || []).includes(norm(c.name)) ? 1 : norm(c.name).includes(norm(f.name)) ? 2 : 3);
    const ordered = [...cols].sort((a, b) => best(a) - best(b) || a.index - b.index);
    const mp = (s.mapped || {})[f.name];
    const multi = mp && mp.columns && mp.columns.length > 1;
    const balance = f.section === "values";
    const needed = r.src.kind === "missing" || (f.needed || []).includes(line.product);
    const st = { how: r.src.kind === "column" ? "column" : r.src.kind === "typed" ? "typed" : "default", column: mp && mp.columns ? mp.columns[0] : (ordered[0] || {}).name,
      value: mp && mp.value != null ? mp.value : "", scale: mp && mp.scale ? mp.scale : 1, blank: mp && mp.blank != null ? "value" : "fallback", blankValue: mp && mp.blank != null ? mp.blank : "" };
    // A coded field's code table (codedfields.js): the picks, by column.
    const coded = isCoded(f);
    const codeState = {};
    const codesFor = (col) => (codeState[col] ||= {});
    const summaryCodes = (col) => (mp && mp.columns && mp.columns[0] === col ? (s.codes || {})[f.name] || null : null);
    const dlg = h("dialog", { class: "drawer srcpicker", "aria-label": "Source of " + f.label, "data-picker": f.name });
    const body = h("div", { class: "dbody" });
    const err = h("div", { class: "werr", role: "alert" });
    const radio = (value, label, opts = {}) => h("label", { class: "row small" + (opts.disabled ? " muted" : "") },
      h("input", { type: "radio", name: "srchow", value, checked: st.how === value, disabled: !!opts.disabled, "data-how": value, onchange: () => { st.how = value; redraw(); } }),
      h("span", {}, label, opts.why ? h("span", { class: "muted", text: " — " + opts.why }) : null));
    const colFacts = (name) => {
      const c = cols.find((x) => x.name === name);
      if (!c) return null;
      return h("div", { class: "muted small", id: "picker-facts" }, `First rows: ${c.samples.slice(0, 3).join(", ") || "—"}`,
        c.min != null ? ` · ${nf(c.min)} – ${nf(c.max)}` : "", ` · ${(c.blanks || 0).toLocaleString("en-US")} blank`);
    };
    function redraw() {
      const used = new Set((sniffed && s.unused) ? cols.map((c) => c.name).filter((n) => !s.unused.includes(n)) : []);
      const select = h("select", { "aria-label": "Column for " + f.name, id: "picker-column", disabled: st.how !== "column", onchange: (e) => { st.column = e.target.value; redraw(); } },
        ordered.map((c) => h("option", { value: c.name, selected: c.name === st.column, text: c.name + (used.has(c.name) && !(mp && (mp.columns || []).includes(c.name)) ? " (read for another input)" : "") })));
      const shared = (s.used_by || []).filter((n) => n !== line.name);
      fill(body,
        shared.length ? h("p", { class: "help warn", id: "picker-shared", text: `Also used by ${shared.join(", ")}.` }) : null,
        multi ? h("p", { class: "help", text: `Read from columns ${mp.columns.join(", ")}, one entry each. Change them in the file format.` }) : [
          radio("column", "A column of the file"),
          h("div", { class: "indent" }, select, st.how === "column" ? colFacts(st.column) : null),
          needed ? radio("default", "Not in the file", { disabled: true, why: "every record must give it" }) : radio("default", defaultText(f, line.product)),
          radio("typed", "The same for every record", balance ? { disabled: true, why: "a balance is each policy's own" } : {}),
          st.how === "typed" ? h("div", { class: "indent" }, h("input", { type: "text", id: "picker-value", value: st.value, "aria-label": "Value of " + f.name, oninput: (e) => (st.value = e.target.value) })) : null,
          st.how === "column" && f.kind === "number" ? h("div", { class: "stack small" }, h("span", { text: "Amounts in the file are" }),
            h("label", { class: "row" }, h("input", { type: "radio", name: "srcscale", checked: st.scale === 1, "data-scale": "1", onchange: () => (st.scale = 1) }), "units"),
            h("label", { class: "row" }, h("input", { type: "radio", name: "srcscale", checked: st.scale === 1000, "data-scale": "1000", onchange: () => (st.scale = 1000) }), "thousands"),
            h("label", { class: "row" }, h("input", { type: "radio", name: "srcscale", checked: st.scale === 0.01, "data-scale": "0.01", onchange: () => (st.scale = 0.01) }), "percent (÷ 100)")) : null,
          st.how === "column" && coded ? codeTable({ f, cf: summaryCodes(st.column), codes: ((cols.find((c) => c.name === st.column) || {}).values) || [], state: codesFor(st.column),
            defaultText: needed ? "Not allowed: the row is rejected" : defaultText(f, line.product) }) : null,
          st.how === "column" && !coded ? h("div", { class: "stack small" }, h("span", { text: "When a cell is blank" }),
            h("label", { class: "row" }, h("input", { type: "radio", name: "srcblank", checked: st.blank === "fallback", "data-blank": "fallback", onchange: () => (st.blank = "fallback") }),
              needed ? "the row is rejected" : defaultText(f, line.product)),
            h("label", { class: "row" }, h("input", { type: "radio", name: "srcblank", checked: st.blank === "value", "data-blank": "value", onchange: () => (st.blank = "value") }), "use this value:",
              h("input", { type: "text", class: "narrow", id: "picker-blank", value: st.blankValue, "aria-label": "Value for a blank cell", oninput: (e) => { st.blankValue = e.target.value; st.blank = "value"; } }))) : null,
        ], err);
    }
    const close = () => { dlg.close(); dlg.remove(); };
    const save = async () => {
      if (multi) { close(); return; }
      if (st.how === "typed" && String(st.value).trim() === "") { err.textContent = "Enter the value."; return; }
      const ok = await writeFormat((L) => {
        if (st.how === "default") { delete L.fields[f.name]; return; }
        if (st.how === "typed") { L.fields[f.name] = { value: String(st.value).trim() }; return; }
        const old = L.fields[f.name] && L.fields[f.name].column === st.column ? L.fields[f.name] : {};
        const sp = { ...old, column: st.column };
        delete sp.value; delete sp.position; delete sp.start; delete sp.length;
        if (f.kind === "number") { if (st.scale === 1) delete sp.scale; else sp.scale = st.scale; }
        if (coded) {
          // A new column's codes are its own: the old column's table goes.
          if (!old.column) delete sp.values;
          codeSpec(sp, codesFor(st.column));
        } else if (st.blank === "value" && String(st.blankValue).trim() !== "") sp.blank = String(st.blankValue).trim(); else delete sp.blank;
        if (f.kind === "date" && !sp.date_format) {
          const c = cols.find((x) => x.name === st.column);
          if (c && c.dates && c.dates.length) sp.date_format = c.dates[0];
        }
        L.fields[f.name] = sp;
      });
      if (ok) close();
    };
    dlg.append(h("div", { class: "dhead" }, h("h2", { text: f.label }), button("×", close, "small", { "aria-label": "Close" })),
      h("p", { class: "muted small dnote", text: f.help }, " ", usedByLink(f, (uses || {})[f.name] && { ...uses[f.name], open: () => { close(); uses[f.name].open(); } })), body,
      h("div", { class: "dfoot" }, button("Cancel", close, "small"), button("Save", save, "primary small", { id: "picker-save" })));
    redraw();
    document.body.append(dlg);
    dlg.showModal();
  }

  // openYearsPicker is a by-year list's source picker (BY_YEAR): one
  // column per policy year, a family of numbered columns found from the
  // headers (PREM_Y1, PREM_Y2, …), first; one column with the years
  // separated by |, legacy; or not in the file.
  function openYearsPicker(r) {
    const f = r.f;
    const cols = sniffed ? sniffed.columns : [];
    const fams = yearColumns(cols.map((c) => c.name));
    const mp = (s.mapped || {})[f.name];
    const read = mp && mp.columns ? mp.columns : [];
    const fromFile = read.length > 1 ? fams.findIndex((x) => x.cols.join() === read.join()) : -1;
    const st = { how: read.length > 1 ? "years" : read.length === 1 ? "column" : fams.length ? "years" : "default",
      fam: Math.max(fromFile, 0), column: read.length === 1 ? read[0] : (cols[0] || {}).name };
    const dlg = h("dialog", { class: "drawer srcpicker", "aria-label": "Source of " + f.label, "data-picker": f.name });
    const body = h("div", { class: "dbody" });
    const radio = (value, label, opts = {}) => h("label", { class: "row small" + (opts.disabled ? " muted" : "") },
      h("input", { type: "radio", name: "srchow", value, checked: st.how === value, disabled: !!opts.disabled, "data-how": value, onchange: () => { st.how = value; redraw(); } }),
      h("span", {}, label, opts.why ? h("span", { class: "muted", text: " — " + opts.why }) : null));
    // A family read that the headers no longer hold in order is shown as read.
    const families = fromFile < 0 && read.length > 1 ? [{ stem: "", cols: read }, ...fams] : fams;
    function redraw() {
      const fam = families[st.fam];
      fill(body,
        radio("years", "One column per policy year", families.length ? {} : { disabled: true, why: "no numbered columns in the file (PREM_Y1, PREM_Y2, …)" }),
        families.length ? h("div", { class: "indent stack small" },
          families.length > 1 ? h("select", { id: "picker-years", "aria-label": "Columns for " + f.label, disabled: st.how !== "years", onchange: (e) => { st.fam = Number(e.target.value); redraw(); } },
            families.map((x, i) => h("option", { value: String(i), selected: i === st.fam, text: yearsText(x.cols) }))) : null,
          fam ? h("div", { class: "muted", id: "picker-year-columns", "data-columns": fam.cols.join(","), text: fam.cols.map((c, i) => `Year ${i + 1}: ${c}`).join(" · ") }) : null,
          h("div", { class: "help", text: "Each policy's premium per payment in each policy year; the last column's repeats after it. A policy's every column needs a value." })) : null,
        radio("column", "One column, the years separated by | (legacy)"),
        st.how === "column" ? h("div", { class: "indent" }, h("select", { "aria-label": "Column for " + f.name, id: "picker-column", onchange: (e) => { st.column = e.target.value; } },
          cols.map((c) => h("option", { value: c.name, selected: c.name === st.column, text: c.name })))) : null,
        radio("default", defaultText(f, line.product)));
    }
    const close = () => { dlg.close(); dlg.remove(); };
    const save = async () => {
      const ok = await writeFormat((L) => {
        if (st.how === "default") { delete L.fields[f.name]; return; }
        if (st.how === "years") { L.fields[f.name] = { columns: families[st.fam].cols.slice() }; return; }
        L.fields[f.name] = { column: st.column };
      });
      if (ok) close();
    };
    dlg.append(h("div", { class: "dhead" }, h("h2", { text: f.label }), button("×", close, "small", { "aria-label": "Close" })),
      h("p", { class: "muted small dnote", text: f.help }), body,
      h("div", { class: "dfoot" }, button("Cancel", close, "small"), button("Save", save, "primary small", { id: "picker-save" })));
    redraw();
    document.body.append(dlg);
    dlg.showModal();
  }

  // ---- attaching a file ------------------------------------------------
  // attach makes the file the line's. A line that has a format keeps it,
  // unchanged: only which file is read changes (the server's answer is
  // {layout, kept}). A line with none gets a format written for the
  // file, its columns matched to the inputs by header: the server's
  // answer ({layout, matched, unused, floor_attribute, floor_key}), with
  // error set when it cannot (no header row): the caller then sets the
  // format up in the wizard.
  async function attach(path) {
    cat ||= await inforceCatalog();
    const values = form ? form.values() : {};
    const list = inputsOf({ cat, product: line.product, featureOn: (n) => (form ? form.featureOn(n) : false), values, summary: null, line, features: m.schema.features });
    // Smoker, class and cohort are matched by header on every product,
    // listed or not: a column named for one is never a wrong guess, and a
    // field the format reads is listed (inputsOf).
    const fields = [...new Set([...list.filter((x) => !x.why).map((x) => x.f.name), ...["smoker", "uw_class", "cohort"].filter((n) => cat.some((f) => f.name === n))])];
    const r = await api.attachInforce({ line: line.name, inforce: path, fields, strategies: strategyNames(values, line.product) }).catch((e) => ({ error: e.message }));
    if (r.error) return r;
    const lines = m.lines.map((l) => (l.name !== line.name ? l : r.kept ? { ...l, inforce: relTo(m.dir, path) } : { ...l, inforce: relTo(m.dir, path), inforce_layout: relTo(m.dir, r.layout) }));
    if (!(await saveLines(m, lines))) return { error: "the model was not saved" };
    Object.assign(line, lines.find(l => l.name === line.name));
    toast(r.kept ? `${line.name} reads ${basename(path)}` : `${line.name} reads ${basename(path)}: ${Object.keys(r.matched).length} inputs matched`);
    return r;
  }

  // A column declared from a field's Varies by list (widgets.js) changes
  // the format: read the summary again, while this page is up.
  const onFormat = (e) => {
    if (!document.body.contains(hosts.inforce) && !document.body.contains(hosts[""]) && s && !listeners.size) { window.removeEventListener("inforce-format", onFormat); return; }
    if (!e.detail || e.detail.line !== line.name) return;
    // Copied for this product only: the line now reads the copy.
    load().then(() => { if (s && s.layout && resolvePath(m.dir, line.inforce_layout) !== s.layout) line.inforce_layout = relTo(m.dir, s.layout); });
  };
  if (shown) window.addEventListener("inforce-format", onFormat);

  let chooseFile = () => {};
  return {
    shown,
    setForm: (f) => { form = f; load(); },
    setChooseFile: (fn) => { chooseFile = fn; },
    // setNotes: the Policies page's notes under its groups (the line's own
    // bases, a sales plan in the old form), from the product page.
    setNotes: (fn) => { notes = fn; drawPages(); },
    refresh: () => { if (s) draw(); else drawPages(); },
    // body is a Policies page's host: "" Policies, inforce, filter.
    body: (sub) => hosts[sub || ""] || null,
    // (None while a needed field is not mapped: the policies can't be read.)
    records: () => (s && !s.draft && !(s.needs_missing || []).length && s.records != null ? s.records : null),
    attach, openAt,
    reload: () => load(),
    // link is the input pages' view of the file (ctx.inforce): the summary
    // as last read; mapField(field, column) the source field's In-force
    // pick (inforcemap.js); labelOf a field's name; the strategies'
    // balances (strategyBalance, fileColumns(at): indexstrategies.js);
    // onRead(fn) (the strategy list, drawn last) hears each read;
    // writeFormat, confirmDefault.
    link: {
      shown,
      summary: () => s,
      row: () => (s && s.strategies) || null,
      columns: () => (s && s.columns) || [],
      confirmed: (name) => !!(s && (s.defaults_confirmed || []).includes(name)),
      onRead: (fn) => { heard = fn; },
      register: () => {},
      writeFormat: (edit) => writeFormat(edit),
      mapField: (name, col) => mapField(name, col),
      labelOf: (name) => labelOf(name),
      // fieldOf is a field's catalog entry (its kind and choices), for
      // the source field's Value (inforcemap.js).
      fieldOf: (name) => catField(name),
      // fieldNames are the catalog's fields, by name (a guarantee's
      // column is never another field's: guaranteebalances.js).
      fieldNames: () => (cat || []).map((f) => f.name),
      blankOf: (name) => blankMeaning(catField(name), P),
      strategyBalance: (name) => strategyBalance(name),
      mapStrategy: (name, col) => mapStrategy(name, col),
      confirmDefault: (name) => confirmDefault(name),
      // otherInforce places an input page's in-force fields that have no
      // layout row (HOME: the page whose cash flow reads them) as rows in
      // the page's own groups (HOME_GROUP), each the standard in-force
      // source field (inforcemap.js mappedRow: Default · Value · In-force ·
      // Table · Varies by…; UI04: no "From the in-force file" group, no
      // Change… picker). It returns an empty anchor; the rows are placed
      // once the page is drawn and again after each read of the summary.
      otherInforce: (section, ctx) => {
        const host = h("span", { class: "hidden", "data-other-inforce": section });
        const place = () => {
          const page = host.parentElement;
          if (!page) return;
          page.querySelectorAll("[data-placed-inforce]").forEach((r) => r.remove());
          const rs = s && cat && line.inforce ? rows.filter((r) => r.kind !== "list" && r.kind !== "strategies" && homeSectionOf(r.f.name) === section
            && !SG_BALANCES.has(r.f.name) && !identityFields().some((f) => f.name === r.f.name) && !homes().some((x) => x.key === r.f.name)) : [];
          const groups = [...page.querySelectorAll(":scope > .kgroup, :scope > .kgroups > .kgroup")].filter((g) => !/^Read-back$/.test(((g.querySelector(":scope > .gh") || {}).textContent || "").trim()));
          const headOf = (g) => ((g.querySelector(":scope > .gh") || {}).textContent || "").trim().toLowerCase();
          // A list of columns (the riders' codes and amounts) keeps its
          // File columns row: it is not a number.
          const lists = s && cat && line.inforce ? otherRows((n) => homeSectionOf(n) === section, false).filter((el) => el.hasAttribute("data-list-line")) : [];
          // The secondary guarantees' openings: a row per guarantee, among
          // the guarantees' other state, read from the page's values (the
          // list as edited and saved); a column of theirs with no guarantee
          // to read it, one quiet note above the groups.
          if (section === "features") {
            const sg = balanceRows(form, { ...(ctx || {}), inforce: ctx && ctx.inforce ? ctx.inforce : null }, P);
            const g = groups[0];
            for (const el of sg) {
              el.dataset.placedInforce = el.dataset.sgBalance;
              if (g) (g.querySelector(":scope > .group") || g).append(el);
              else page.append(h("section", { class: "kgroup", "data-placed-inforce": el.dataset.sgBalance }, h("div", { class: "group" }, el)));
            }
            const n = line.inforce ? balanceNote(form, { ...(ctx || {}), inforce: ctx && ctx.inforce ? ctx.inforce : null }, P, "#/product/" + enc(line.name) + "/features/secondary_guarantees") : null;
            if (n) {
              n.dataset.placedInforce = "sg-note";
              if (groups[0]) groups[0].before(n);
              else page.prepend(n);
            }
          }
          for (const el of lists) {
            el.dataset.placedInforce = el.dataset.other;
            const g = groups.find((x) => headOf(x).startsWith((HOME_GROUP[el.dataset.other] || [""])[0].toLowerCase())) || groups[0];
            if (g) (g.querySelector(":scope > .group") || g).append(el);
            else page.append(h("section", { class: "kgroup", "data-placed-inforce": el.dataset.other }, h("div", { class: "group" }, el)));
          }
          for (const r of rs) {
            const want = (HOME_GROUP[r.f.name] || []).map((x) => x.toLowerCase());
            let g = null;
            for (const w of want) { g = groups.find((x) => headOf(x).startsWith(w)); if (g) break; }
            g = g || groups[0];
            const row = mappedRow({ key: r.f.name, name: r.f.label, unit: r.f.unit || "", onMapped: () => load() }, { ...(ctx || {}), inforce: ctx && ctx.inforce ? ctx.inforce : null });
            row.dataset.placedInforce = r.f.name;
            if (g) (g.querySelector(":scope > .group") || g).append(row);
            else page.append(h("section", { class: "kgroup", "data-placed-inforce": r.f.name }, h("div", { class: "group" }, row)));
          }
        };
        setTimeout(place, 0);
        const w = () => { if (!host.isConnected) { listeners.delete(w); return; } place(); };
        listeners.add(w);
        return host;
      },
      // yearFamilies are the families of numbered columns a list by policy
      // year may read, one column per year (yearColumns); none for any
      // other field.
      yearFamilies: (name) => (BY_YEAR.includes(name) && s ? yearColumns(s.columns || []) : []),
      fileColumns: (at) => openFileColumns(at),
      // openAt(field) opens where a field is mapped; listen(fn) calls fn
      // after each read of the summary, until alive() is false (a block
      // no longer drawn).
      openAt: (name) => openAt(name),
      listen: (fn, alive) => { const w = () => { if (!alive()) { listeners.delete(w); return; } fn(); }; listeners.add(w); },
      // balancesFoot is Current balances' Read-back group (CB1), drawn
      // again after each read of the summary while on the page.
      balancesFoot: () => {
        const host = h("div", { "data-balances-readback": "" });
        const draw1 = () => fill(host, group("Read-back", readback(...balanceWords())));
        draw1();
        let seen = false;
        const w = () => { if (host.isConnected) seen = true; else if (seen) { listeners.delete(w); return; } draw1(); };
        listeners.add(w);
        return host;
      },
    },
    // blocking: what stops a run: the needed inputs not in the file, the
    // descriptions with no strategy, the codes not matched; each {name,
    // text}.
    blocking: () => confirm.filter((r) => ["needed", "strategy", "code", "list"].includes(r.confirm.kind)).map((r) => ({ name: r.f.name, text: r.confirm.text })),
    // columnLink is a coded field's link back from the block using it
    // ("Column DIVOPT ›"), opening its row; null while the file does not
    // read it from a column.
    columnLink: (name) => {
      const mp = s && (s.mapped || {})[name];
      if (!mp || !mp.columns || mp.columns.length !== 1) return null;
      return h("a", { href: pageHref("inforce") + "?src=" + enc(name), class: "small", "data-column-link": name }, `Column ${mp.columns[0]} ›`);
    },
  };
}
