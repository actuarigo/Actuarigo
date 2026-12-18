// model.js: the run's model as the pages and libraries read it: model()
// (the projection and its lines, a linked new-sales line's inherited keys
// filled in: inherit), lineStatus() (a line's features and load errors),
// lineIncomplete() (why a line does not load yet, in the page's words:
// errorKeys), lineMode (what a projection runs of a product), salesOnly,
// isNoMortality, isNoLapse, noneItems and zeroNoteText (the experience
// assumptions a product leaves blank or 0: none), and NAME, the rule for a
// name the pages create, with nameProblem and askName, the one dialog that
// asks for one.

import { api } from "./api.js";
import { h, modal, toast, basename, dirname, resolvePath } from "./ui.js";
import { createForm, fieldName } from "./form.js";
import { layoutOf, walk } from "./layout.js";

// NAME is the rule for a new name (a line, a projection, a portfolio, a
// strategy, a sensitivity, a generator config). It must match the server's
// productName (assumptions.go) and projectionName (projections.go);
// TestNameRuleMatchesServer checks.
export const NAME = /^[A-Za-z0-9_-]+$/;

// NAME_MAX is the longest name, in characters (makemodel.go nameMax, the
// server's same limit for a model's name).
export const NAME_MAX = 80;

// CLASS_NAME is the rule for an asset class's name (the loader's,
// projection checkClassName): one line of text, any character but a
// control character, trimmed (askName trims it), unique in the model in
// any case (askName's taken). It must match the server's className
// (assetclasses.go); TestClassNameRuleMatchesServer checks.
export const CLASS_NAME = /^\P{Cc}+$/u;

// nameProblem says why n may not be a new name ("" when it may): it breaks
// NAME, it is one of taken, or one of reserved (the engine's reserved
// words, from the server; why: what they name). Taken and reserved compare
// in any case, as the engine does and as file names do on Windows and
// macOS.
export function nameProblem(n, { taken = [], reserved = [], why = "", rule = null } = {}) {
  const has = (list) => [...list].some((x) => String(x).toLowerCase() === n.toLowerCase());
  // A name is a file or folder name: kept well under what a disk takes
  // (12-09 #10), said before anything is made.
  if ([...n].length > NAME_MAX) return `Too long: a name has at most ${NAME_MAX} characters`;
  if (rule && !rule.re.test(n)) return rule.why;
  if (!rule && !NAME.test(n)) return "Letters, digits, _ and - only";
  if (has(reserved)) return `"${n}" is reserved` + (why ? ": " + why : "");
  if (has(taken)) return `"${n}" is already used`;
  return "";
}

// askName asks for a new name in a dialog (title): a Name box holding
// initial, with the dialog's other parts before and after it (an element
// or a list), and Cancel and the action button (action, "Create"). A name
// nameProblem refuses ({taken, reserved, why}), or check() does (its
// message, checked last), is said in a toast and the dialog stays.
// Resolves to the name, trimmed, or null when canceled.
export async function askName({ title, initial = "", taken, reserved, why, action = "Create", help, placeholder, id, before, after, check, rule }) {
  const input = h("input", { type: "text", value: initial, "aria-label": "Name", id: id || null, placeholder: placeholder || null });
  const body = h("div", { class: "stack" }, before || null,
    h("label", { class: "field" }, h("span", { class: "label", text: "Name" }), input, help ? h("div", { class: "help", text: help }) : null), after || null);
  const ok = await modal({ title, body, actions: [{ label: "Cancel" }, { label: action, primary: true, value: true,
    run: () => {
      const n = input.value.trim();
      const why2 = nameProblem(n, { taken, reserved, why, rule }) || (check ? check(n) : "");
      if (why2) { toast(why2, "bad"); return false; }
    } }] });
  return ok ? input.value.trim() : null;
}

// model reads the run's projection and its lines (quiet: a failure is the
// caller's to show).
export async function model(quiet) {
  const [st, schema] = await Promise.all([api.state(), api.schema()]);
  if (!st.projection || st.model_open === false) throw new Error("No model is open. Open a model folder from Home.");
  const proj = await api.doc("projection", st.projection, "", quiet);
  const lines = proj.values.lines_of_business || [];
  inherit(lines);
  return { st, schema, proj, lines, dir: dirname(st.projection), productLabel: (id) => (schema.product_types.find((p) => p.id === id) || {}).label || id,
    // linkedOf: a line's linked new-sales lines, in model order.
    linkedOf: (name) => lines.filter((l) => l.new_sales_of === name) };
}

// INHERITED are the keys a linked new-sales line (new_sales_of) takes from
// its parent; assumptions only when it names none.
const INHERITED = ["product", "inforce_layout", "reinsurance", "assumptions"];

// inherit gives each linked line, for reading, its parent's values of the
// keys it does not write: as accessors that are not enumerable, so a save
// (JSON) or a copy ({...line}) leaves them out, and a page that sets one
// gives the line its own value of it (the projection file then says it).
function inherit(lines) {
  for (const l of lines) {
    const parent = l.new_sales_of && lines.find((p) => p.name === l.new_sales_of);
    if (!parent) continue;
    for (const k of INHERITED) {
      if (l[k] !== undefined && l[k] !== null && l[k] !== "") continue;
      Object.defineProperty(l, k, { enumerable: false, configurable: true, get: () => parent[k],
        set(v) { Object.defineProperty(this, k, { value: v, writable: true, enumerable: true, configurable: true }); } });
    }
  }
}

// treatyFiles are the treaty files a line's reinsurance key names: none,
// its one file, or a list's files (each a path or {file,
// allowance_overrides}); treatyNames is their names, for reading.
export const treatyFiles = (v) => (Array.isArray(v) ? v.map((x) => (x && typeof x === "object" ? x.file : x)).filter((x) => typeof x === "string" && x)
  : typeof v === "string" && v && v !== "none" ? [v] : []);
export const treatyNames = (v) => treatyFiles(v).map(basename).join(", ");

// salesOnly reports whether a line projects a sales plan and nothing in
// force: a linked new-sales line or a new-sales-only line.
export const salesOnly = (l) => !!l.new_business && !l.inforce;

// lineStatus reads a line's assumptions: the features they switch on (on:
// their names, features: their labels), and
// the loader's errors while the file does not load (a product started
// blank and not finished); null when the file cannot be read at all
// (quiet: not said in a banner).
export async function lineStatus(m, line, quiet) {
  if (!line.assumptions) return { features: [], on: [], errors: [] };
  const doc = await api.doc("liability", resolvePath(m.dir, line.assumptions), line.product, quiet).catch(() => null);
  if (!doc) return null;
  const form = createForm({ schema: m.schema.kinds.liability, values: doc.values, features: m.schema.features, product: line.product, sections: [] });
  const on = m.schema.features.filter((ft) => !ft.page && form.featureOn(ft.name));
  const errors = doc.exists ? doc.messages || doc.errors || [] : [];
  return { features: on.map((ft) => ft.label), on: on.map((ft) => ft.name), errors, values: doc.values, runError: doc.run_error,
    noMortality: isNoMortality(doc.values["mortality.table"]), noLapse: isNoLapse(m.schema, line.product, doc.values) };
}

// lineMode is what a projection runs of a product (inRun(name): the
// projection runs that line): with linked new-sales lines, "both",
// "inforce" (the line alone), "sales" (its new sales alone); without, the
// line, as "sales" on a new-sales-only line; "" when it runs neither. The
// server's productMode (home.go) is the same rule.
export function lineMode(lines, inRun, name) {
  const l = lines.find((x) => x.name === name);
  const linked = lines.filter((x) => x.new_sales_of === name);
  if (!linked.length) return !l || !inRun(name) ? "" : salesOnly(l) ? "sales" : "inforce";
  const own = inRun(name), sales = linked.some((x) => inRun(x.name));
  return own && sales ? "both" : own ? "inforce" : sales ? "sales" : "";
}

// A key the loader found missing: "<file>: missing required key "k"".
const MISSING = /missing required key/;

// missingText is a key the file is missing in the page's words ("Mortality
// table: choose a table file"); any other error as given.
export function missingText(msg, f, product) {
  if (!f || !MISSING.test(msg)) return msg;
  const what = f.kind === "v_path" ? "choose a table file" : /path/.test(f.kind) ? "choose a file" : "enter a value";
  return fieldName(f, product) + ": " + what;
}

// Engine messages come from the server in the page's words (EM_1,
// messagewords.go uiMessage): {text, title, refs}, refs the inputs the
// message names, each {key, label, where, href}. The page shows the text
// as it is and links a message to its input by its refs; it holds no map
// of keys of its own. A response's errors are the texts, its messages the
// same in order with their refs.

// msgText is a message's text (a server message, or a text).
export const msgText = (m) => (typeof m === "string" ? m : (m && m.text) || "");

// msgField is the field of fields a message names: its first ref that is
// a field or an inner key of one ({key: the field's key, part: the ref's
// key}); null when none (a text has no refs).
export function msgField(m, fields) {
  for (const r of (m && typeof m === "object" && m.refs) || []) {
    const f = fields.find((x) => x.key === r.key) || fields.find((x) => r.key.startsWith(x.key + "."));
    if (f) return { key: f.key, part: r.key };
  }
  return null;
}

// refHref is the route to a ref's input, its {line} filled in from ctx
// ({line}); "" when the input has no page or the route needs a line ctx
// lacks.
export function refHref(r, ctx = {}) {
  const href = (r && r.href) || "";
  if (!href.includes("{line}")) return href;
  return ctx.line ? href.replaceAll("{line}", encodeURIComponent(ctx.line)) : "";
}

// msgLink is the first of a message's refs with a page: {ref, href}, or
// null.
export function msgLink(m, ctx) {
  for (const r of (m && typeof m === "object" && m.refs) || []) {
    const href = refHref(r, ctx);
    if (href) return { ref: r, href };
  }
  return null;
}

// fileError is a "the file <path> cannot be found / read" message (the
// server's FileError) in the page's words: "The mortality table file can't
// be found: ../../../tables/USA_Mortality/x.csv", naming the field by its
// label and the path as the product's file writes it (found by the field
// value the absolute path ends with); {text, key} (key: the field, "" when
// none is found), or null for any other message. No absolute path or
// operating-system text survives (UI02_2b).
export function fileError(msg, fields, product, values) {
  msg = msgText(msg);
  const m = msg.match(/the file (.+?) cannot be (found|read)/);
  if (!m) return null;
  const abs = m[1].replace(/\\/g, "/");
  let best = null;
  const visit = (key, v) => {
    if (typeof v === "string") {
      const norm = v.replace(/\\/g, "/").replace(/^(\.{1,2}\/)+/, "");
      if (norm && (abs === norm || abs.endsWith("/" + norm)) && (!best || norm.length > best.norm.length)) best = { key, written: v, norm };
    } else if (Array.isArray(v)) v.forEach((x) => visit(key, x));
    else if (v && typeof v === "object") Object.values(v).forEach((x) => visit(key, x));
  };
  Object.entries(values || {}).forEach(([k, v]) => visit(k, v));
  const f = best && fields.find((x) => x.key === best.key);
  if (!best) return { key: "", text: `A file can't be ${m[2]}: ${abs.split("/").slice(-2).join("/")}` };
  const label = f ? fieldName(f, product) : best.key;
  const lc = label.length > 1 && label[1] === label[1].toUpperCase() && label[1] !== label[1].toLowerCase() ? label : label[0].toLowerCase() + label.slice(1);
  return { key: f ? f.key : "", text: `The ${lc} file can't be ${m[2]}: ${best.written}` };
}

// errorKeys maps each field a message names (its refs, msgField) to the
// message, for the inline messages and the scroll-to links; errors are a
// response's messages (a text names no field).
export function errorKeys(errors, fields, product) {
  const out = {};
  for (const msg of errors || []) {
    const at = msgField(msg, fields);
    if (at && !out[at.key]) out[at.key] = missingText(msgText(msg), fields.find((f) => f.key === at.key), product);
  }
  return out;
}

// lineIncomplete reads a line's assumptions (lineStatus) and says why they
// do not load yet: {status, reasons, link} (reasons: the messages' texts,
// a field's in its words, errorKeys; [] for a line that loads, or one
// whose file cannot be read at all, status null; link: where the first
// reason is set, msgLink, or null). A line whose treaties the
// engine refuses (api.reinsuranceCheck: a file that does not load, the
// treaty-set rules, an over-full band) is incomplete too, with the
// engine's messages: a run does not start on it.
export async function lineIncomplete(m, line, quiet) {
  const [status, treaties] = await Promise.all([lineStatus(m, line, quiet), treatyErrors(line)]);
  let reasons = [], link = null;
  if (status && status.errors.length) {
    const fields = m.schema.kinds.liability.fields;
    const files = status.errors.map((e) => fileError(e, fields, line.product, status.values));
    const rest = status.errors.filter((e, i) => !files[i]);
    const why = Object.values(errorKeys(rest, fields, line.product));
    reasons = [...files.filter(Boolean).map((x) => x.text), ...(why.length ? why : rest.map(msgText))];
    const first = rest.find((e) => msgLink(e, { line: line.name }));
    link = first && !files.some(Boolean) ? msgLink(first, { line: line.name }) : null;
  }
  return { status, reasons: [...reasons, ...treaties], link };
}

// treatyErrors are the engine's messages on a line's treaties as saved ([]
// for none, a line with no treaties of its own, or no answer).
async function treatyErrors(line) {
  if (line.new_sales_of || !treatyFiles(line.reinsurance).length) return [];
  const r = await api.reinsuranceCheck({ line: line.name }).catch(() => null);
  return r ? r.errors.map((e) => e.text) : [];
}

// noMortalityFile: a table value that is the shipped no_mortality.csv.
const noMortalityFile = (v) => typeof v === "string" && /(^|[\\/])no_mortality\.csv$/i.test(v.trim());

// isNoMortality reports whether a mortality table value (a rule list)
// is blank (no deaths, SPEC_E1b) or picks the shipped no_mortality.csv for
// some policy.
export const isNoMortality = (rules) => noneState(rules, noMortalityFile) === "blank" ||
  (Array.isArray(rules) && rules.some((r) => r && noMortalityFile(r.value)));

// noneState reads an experience assumption's value (a rule list) as none:
// "blank" when no rule gives a value, "zero" when every rule's value is
// blank or none (isNone) and one is not blank, else "" (some policy has
// one, or a rule reads the in-force file).
function noneState(rules, isNone) {
  const rs = rules == null ? [] : Array.isArray(rules) && (!rules.length || (rules[0] && typeof rules[0] === "object" && "when" in rules[0])) ? rules : [{ value: rules }];
  const blankValue = (v) => v == null || (typeof v === "string" && v.trim() === "") || (Array.isArray(v) && !v.length);
  if (rs.some((r) => !r || r.raw != null)) return "";
  if (rs.every((r) => blankValue(r.value))) return "blank";
  return rs.every((r) => blankValue(r.value) || isNone(r.value)) ? "zero" : "";
}

// allZero: a vector of rates that are all 0.
const allZero = (v) => Array.isArray(v) && v.every((x) => x !== null && x !== "" && Number(x) === 0);

// noneItems are the experience assumptions a product's page values leave
// none (SPEC_E1b), in the zero note's order, each {effect, subject,
// plural, state: "blank" | "zero"}: no deaths (the mortality table blank,
// or no_mortality.csv for every rule), no lapses or, on an annuity, no
// surrenders (the lapse rates blank or all 0 for every rule, and no rate
// table). UL's and IUL's share of policies paying is not one (PP_1): blank
// is every premium paid, and an entered 0 is the user's own value. Only
// the items the product's layout draws.
export function noneItems(schema, product, values) {
  const keys = new Set();
  walk(layoutOf(schema, product), (it) => it.key && keys.add(it.key));
  const out = [];
  const add = (key, effect, subject, plural, isNone, extra = true) => {
    if (!keys.has(key) || !extra) return;
    const state = noneState(values[key], isNone);
    if (state) out.push({ effect, subject, plural, state });
  };
  add("mortality.table", "no deaths", "mortality table", false, noMortalityFile);
  const annuity = product === "fda" || product === "fia";
  add("lapse.rates_by_policy_year", annuity ? "no surrenders" : "no lapses", annuity ? "surrender rates" : "lapse rates", true, allZero, !values["lapse.rates_table"]);
  return out;
}

// isNoLapse reports whether a product's page values project no lapses (or
// surrenders): the zero note's rule (noneItems).
export const isNoLapse = (schema, product, values) => noneItems(schema, product, values).some((x) => x.effect === "no lapses" || x.effect === "no surrenders");

// zeroNoteText is the zero note's sentence for noneItems ("" for none): "This
// product projects no deaths and no lapses: the mortality table and lapse
// rates are blank." Items in the same state share a verb, "are 0" for
// zeros; the shipped no_mortality.csv is named.
export function zeroNoteText(items) {
  if (!items.length) return "";
  const join = (xs) => (xs.length < 2 ? xs.join("") : xs.slice(0, -1).join(", ") + " and " + xs[xs.length - 1]);
  const states = [];
  for (const it of items) {
    const st = it.subject === "mortality table" && it.state === "zero" ? "file" : it.state;
    let g = states.find((x) => x.st === st);
    if (!g) states.push((g = { st, items: [] }));
    g.items.push(it);
  }
  const clause = (g) => {
    const plural = g.items.length > 1 || g.items[0].plural;
    const what = g.st === "file" ? "no_mortality.csv" : g.st === "blank" ? "blank" : "0";
    return "the " + join(g.items.map((x) => x.subject)) + (plural ? " are " : " is ") + what;
  };
  return `This product projects ${join(items.map((x) => x.effect))}: ${join(states.map(clause))}.`;
}
