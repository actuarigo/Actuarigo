// pages/newsales.js: a product's new sales, Policies › New sales on the kit
// (UI01_6b): #/product/<line>/policies/new_sales, drawn by the product page
// (product.js) through salesEditor, with its sub-pages new_sales/
// every_policy, new_sales/exceptions and new_sales/model_points. On an
// in-force line the page's master switch turns its new sales on or off: a
// linked line (new_sales_of) named <line>_nb, written by Save (the
// assumptions file, the cells file of a table mix, the plan
// sales_<line>.yaml beside the projection, then the line, in that order) and
// removed by Save with the switch off (remove.js's dialog). A new-sales-only
// line (no in-force file) edits its own plan, with no switch. New product ›
// In-force block: No hands its choices to startSalesOnly, which opens the
// same page alone (#/newsales/new?only=1) before the line exists; the old
// routes (#/newsales/new?parent=, #/newsales/edit/<line>) go to the page.
//
// Sales: the amounts' unit (Face amount, Premium, Policies: size), the
// first month (Starts), how sales fall through each year (seasonality: a
// grid of the 12 months' shares when By month), the sales by calendar year
// as an inline grid (the first may be a part year), or by period when the
// plan's issues are not one a year, and Fill… (start at x a year, growing y
// for n years). Mix: Every policy and Exceptions (a mix built from splits:
// the plan's mix every_policy and only), Model points (the splits, or the
// cells file as a table with its Share column and total), and Copy… (the
// parent's in-force issues in a window, grouped: /api/newsales/recent). A
// table mix and a mix built from splits are not converted into each other:
// replacing one asks first. Nothing on the page is required (UI02_2c): blank
// sales are no sales, and a field the mix does not give comes from the
// parent (runner/inherit.go), so Save always saves; it runs the plan
// through the engine's checks (/api/newsales/check), which refuse only what
// cannot be read (a split's shares not adding to 100%), before anything is
// written. Leaving the page with
// changes asks today's question: Discard the changes? (a plan that exists)
// or Cancel these new sales?

import { api } from "../api.js";
import { pages, shell, routeShown } from "../shell.js";
import { leavePicks } from "../picker.js";
import { h, button, modal, toast, fill, basename, resolvePath, num, pctText, pctValue, segmented, switchInput, sumsTo, TOLERANCE, listProblem } from "../ui.js";
import { model, nameProblem } from "../model.js";
import { withKept } from "../keptfiles.js";
import { saveLines, leaveOutOfRuns, STARTS } from "./assumptions.js";
import { removeLine } from "./remove.js";
import { masterSwitch as kitMasterSwitch, sourceField, sheet, summaryRow, linkRow, readback, formula, note, fileNote, kgroup, row, mutedRow, dropdown, numRow, sourceMenu } from "../kit.js";

const enc = encodeURIComponent;

// The files a line's sales are in, beside the projection.
export const planName = (line) => `sales_${line}.yaml`;
export const cellsName = (line) => `sales_${line}_cells.csv`;

// salesHref is a line's Policies › New sales (sub: one of its sub-pages);
// salesHrefOf where a sales line's are edited (a linked line's on its
// parent's page); addSalesHref the page with new sales switched on.
export const salesHref = (lineName, sub) => "#/product/" + enc(lineName) + "/policies/new_sales" + (sub ? "/" + sub : "");
export const salesHrefOf = (line) => salesHref(line.new_sales_of || line.name);
export const addSalesHref = (parent) => salesHref(parent) + "?start=1";

// SALES_SUBS are the page's sub-pages and their titles.
export const SALES_SUBS = { every_policy: "Every policy", exceptions: "Exceptions", model_points: "Model points" };

// salesShown reports whether this release shows new sales (the beta leaves
// them out: scope.go).
export const salesShown = () => routeShown("#/newsales/new");

// salesTaken reports whether a line's page has Policies › New sales: an
// in-force line not selling in the old form (new_business on it), or a
// new-sales-only line; a linked line's are its parent's.
export const salesTaken = (line) => salesShown() && !line.new_sales_of && !(line.new_business && line.inforce);

// nbName is the name of a line's new sales: <line>_nb, numbered when taken.
export const nbName = (m, parent) => {
  let n = parent + "_nb";
  for (let i = 2; m.lines.some((l) => l.name === n); i++) n = `${parent}_nb_${i}`;
  return n;
};

// COPIED starts the plan's comment line naming where a copied mix came from.
const COPIED = "# Kinds of policy copied from ";

// pending is New product's choices for a new-sales-only product
// ({type, name, start, from, source}), for the page it opens.
let pending = null;
export function startSalesOnly(choices) {
  pending = choices;
  location.hash = "#/newsales/new?only=1";
}

const MONTHS = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];
const ym = (y, m) => `${y}-${String(m).padStart(2, "0")}`;
const parseYM = (s) => { const m = /^(\d{4})-(\d{2})$/.exec(String(s || "").trim()); return m ? { y: +m[1], m: +m[2] } : null; };
const monthText = (s) => { const p = parseYM(s); return p ? `${MONTHS[p.m - 1]} ${p.y}` : s; };
const addMonths = (s, n) => { const p = parseYM(s); const k = p.y * 12 + p.m - 1 + n; return ym(Math.floor(k / 12), (k % 12) + 1); };
// amountOf is a typed amount: 0 when blank (blank sales are no sales).
// asTyped is a grid's number: text that is not one stays as typed (the
// grid marks it, and Save is refused: unreadCell).
const asTyped = (v) => { const x = num(v); return Number.isNaN(x) ? v : x; };
const amountOf = (v, months = 1) => { const x = asTyped(v) ?? 0; return typeof x === "number" ? x / months : x; };

// short writes an amount shortly: 50m, 1.5bn, 2,400.
function short(x) {
  const a = Math.abs(x);
  const s = (v, u) => String(Math.round(v * 10) / 10).replace(/\.0$/, "") + u;
  if (a >= 1e9) return s(x / 1e9, "bn");
  if (a >= 1e6) return s(x / 1e6, "m");
  if (a >= 1e4) return s(x / 1e3, "k");
  return Math.round(x).toLocaleString("en-US");
}

// amountText is an amount in a plan's unit: "2,400 policies", "$50m of
// premium", "$50m of face".
export function amountText(x, size) {
  if (size === "annual_premium") return "$" + short(x) + " of premium";
  if (size === "face") return "$" + short(x) + " of face";
  return short(x) + " policies";
}

// lvl is a bar's or heat cell's class for a fraction of the largest: lvl-0
// to lvl-20, in steps of 5% (style.css).
const lvl = (f) => "lvl-" + Math.max(0, Math.min(20, Math.round((f || 0) * 20)));

const pct = (x) => pctText(x);

// ---- the plan's issues ----------------------------------------------------

// fillYears is the grid "Start at x a year, growing y for n years" makes
// from a first month: a part year (start to December) when the start is
// not January, holding x for its months, then n calendar years.
export function fillYears(start, x, y, n) {
  const p = parseYM(start);
  if (!p) return [];
  const out = [];
  let year = p.y;
  if (p.m > 1) {
    const months = 13 - p.m;
    out.push({ year, from: start, to: ym(year, 12), months, amount: (x * months) / 12 });
    year++;
  }
  for (let k = 0; k < n; k++) out.push({ year: year + k, from: ym(year + k, 1), to: ym(year + k, 12), months: 12, amount: x * Math.pow(1 + y, k) });
  return out;
}

const yearLabel = (r) => (r.months < 12 ? `${MONTHS[parseYM(r.from).m - 1]}–Dec ${r.year}` : String(r.year));

// issuesOf is the plan's issues for the Sales step's state: the periods
// table as it is; while the grid matches the fill, the fill's period (and
// its part year before it); once a year is edited, a period per year.
export function issuesOf(sales) {
  const g = (v) => (v ? { growth_per_year: v } : {});
  if (sales.periodsMode) {
    const given = (x) => String(x ?? "").trim() !== "";
    return sales.periods.filter((p) => given(p.from) || given(p.to)).map((p) => ({ from: p.from, to: p.to, ...(p.per === "month" ? { policies_per_month: amountOf(p.amount) } : { policies_per_year: amountOf(p.amount) }), ...g(asTyped(p.growth)) }));
  }
  const years = sales.years;
  if (!years.length) return [];
  if (!sales.edited) {
    const out = [];
    let rest = years;
    if (years[0].months < 12) {
      out.push({ from: years[0].from, to: years[0].to, policies_per_year: sales.fill.x });
      rest = years.slice(1);
    }
    if (rest.length) out.push({ from: rest[0].from, to: rest[rest.length - 1].to, policies_per_year: sales.fill.x, ...g(sales.fill.y) });
    return out;
  }
  return years.map((r) => (r.months < 12 ? { from: r.from, to: r.to, policies_per_month: amountOf(r.amount, r.months) } : { from: r.from, to: r.to, policies_per_year: amountOf(r.amount) }));
}

// salesOf reads a plan's issues into the Sales step's state: the fill when
// they are its periods, the grid when each is a calendar year (the first
// may be a part year), else the periods table.
export function salesOf(plan) {
  const issues = plan.issues || [];
  const per = (e) => (e.policies_per_year != null ? "year" : "month");
  const amount = (e) => (e.policies_per_year != null ? e.policies_per_year : e.policies_per_month);
  const out = { size: plan.size || "policies", periodsMode: false, edited: false, years: [], periods: issues.map((e) => ({ from: e.from, to: e.to, amount: amount(e), per: per(e), growth: e.growth_per_year || 0 })),
    fill: { x: 0, y: 0, n: 0 }, start: issues.length ? issues[0].from : "" };
  const season = plan.seasonality;
  out.through = season && season.length === 12 ? "month" : "even";
  out.season = season && season.length === 12 ? season.slice() : Array(12).fill(1 / 12);
  const whole = (e) => parseYM(e.from) && parseYM(e.to) && parseYM(e.from).m === 1 && parseYM(e.to).m === 12;
  const part = (e) => parseYM(e.from) && parseYM(e.to) && parseYM(e.from).m > 1 && parseYM(e.to).m === 12 && parseYM(e.from).y === parseYM(e.to).y;
  // The fill: [part year at x], then one period of whole years at x, growing.
  let i = 0, x = null;
  if (issues.length && part(issues[0]) && issues[0].policies_per_year != null && !issues[0].growth_per_year) { x = issues[0].policies_per_year; i = 1; }
  const main = issues[i];
  if (issues.length === i + 1 && main && whole(main) && main.policies_per_year != null && (x === null || x === main.policies_per_year) &&
      (i === 0 || parseYM(main.from).y === parseYM(issues[0].from).y + 1)) {
    const n = parseYM(main.to).y - parseYM(main.from).y + 1;
    out.fill = { x: main.policies_per_year, y: main.growth_per_year || 0, n };
    out.years = fillYears(out.start, out.fill.x, out.fill.y, n);
    return out;
  }
  if (issues.length === 1 && part(issues[0]) && x !== null) {
    out.fill = { x, y: 0, n: 0 };
    out.years = fillYears(out.start, x, 0, 0);
    return out;
  }
  // A year per period.
  const years = [];
  let ok = issues.length > 0;
  issues.forEach((e, k) => {
    if (!ok) return;
    const f = parseYM(e.from);
    if (k > 0 && !(f && years.length && f.y === years[years.length - 1].year + 1)) { ok = false; return; }
    if (whole(e) && e.policies_per_year != null && !e.growth_per_year) years.push({ year: f.y, from: e.from, to: e.to, months: 12, amount: e.policies_per_year });
    else if (k === 0 && part(e) && e.policies_per_month != null && !e.growth_per_year) years.push({ year: f.y, from: e.from, to: e.to, months: 13 - f.m, amount: e.policies_per_month * (13 - f.m) });
    else ok = false;
  });
  if (ok) {
    out.years = years;
    out.edited = true;
    out.fill = { x: years.length ? years[years.length > 1 ? 1 : 0].amount : 0, y: 0, n: years.filter((r) => r.months === 12).length };
    return out;
  }
  out.periodsMode = true;
  return out;
}

// seasonalityOf is the plan's seasonality: none when even, the 12 months'
// shares (a month left blank has none), or the parent's recent sales' months.
const seasonalityOf = (sales, byMonth) => (sales.through === "month" ? sales.season.map((x) => x ?? 0)
  : sales.through === "recent" && byMonth && byMonth[sales.size] ? byMonth[sales.size] : null);


// salesText is the Sales card's "How much": "$50m of premium a year,
// growing 5%, Jan 2027 – Dec 2031 · evenly".
export function salesText(plan) {
  const s = salesOf(plan);
  const issues = plan.issues || [];
  if (!issues.length) return "No sales yet";
  const span = `${monthText(issues[0].from)} – ${monthText(issues[issues.length - 1].to)}`;
  const through = plan.seasonality ? "by month" : "evenly";
  if (!s.periodsMode && !s.edited) return `${amountText(s.fill.x, s.size)} a year${s.fill.y ? `, growing ${pct(s.fill.y)}` : ""}, ${span} · ${through}`;
  if (!s.periodsMode) return `${amountText(s.years.reduce((t, r) => t + num(r.amount), 0), s.size)} over ${s.years.length} year${s.years.length === 1 ? "" : "s"}, ${span} · ${through}`;
  return `${issues.length} period${issues.length === 1 ? "" : "s"} of sales, ${span} · ${through}`;
}

// ---- the mix ---------------------------------------------------------------

// yq writes a key or value for the plan's YAML: plain when safe, quoted
// otherwise.
const yq = (s) => (/^[A-Za-z0-9_][A-Za-z0-9_.\-]*$/.test(String(s)) && !/^(true|false|yes|no|on|off|null|y|n|~)$/i.test(String(s)) ? String(s) : JSON.stringify(String(s)));

// sumOf is a list's total, leaving out what is not a number.
const sumOf = (xs) => xs.reduce((t, x) => t + (Number.isFinite(x) ? x : 0), 0);

// mixYAML is a built mix as the plan's mix keys, YAML text each
// ({"$text": ...}: their maps keep their order).
function mixYAML(b) {
  const every = Object.entries(b.every).filter(([, v]) => v !== "" && v !== null && v !== undefined);
  const splits = b.splits.map((s) => `${s.field}: {${s.values.map((v) => `${yq(v.v)}: ${v.share}`).join(", ")}}`);
  const only = b.only.filter((o) => o.whenField && o.field).map((o) => `- {when: {${o.whenField}: ${yq(o.whenValue)}}, ${o.field}: [${o.keep.map(yq).join(", ")}]}`);
  return {
    "mix.every_policy": every.length ? { $text: every.map(([k, v]) => `${k}: ${yq(v)}`).join("\n") } : null,
    "mix.splits": splits.length ? { $text: splits.join("\n") } : null,
    "mix.only": only.length ? { $text: only.join("\n") } : null,
  };
}

// bandWidth is the width of the issue age bands a split holds (1, 5 or 10
// years, as Bands of offers): every band that wide but the last, which may
// be cut short; 0 when they are no such bands.
export function bandWidth(values) {
  const spans = values.map((v) => String(v.v ?? "").trim()).filter(Boolean).map((v) => {
    const m = /^(\d+)(?:-(\d+))?$/.exec(v);
    return m ? +(m[2] ?? m[1]) - +m[1] + 1 : 0;
  });
  const last = spans.pop();
  return [1, 5, 10].find((w) => last >= 1 && last <= w && spans.every((x) => x === w)) || 0;
}

// buildOf reads a plan's mix parts into the Build step's state.
function buildOf(mix) {
  const every = Object.fromEntries((mix.every_policy || []).map(([k, v]) => [k, v]));
  const splits = (mix.splits || []).map((s) => ({ field: s.field, values: s.values.map((v, i) => ({ v, share: s.shares[i] })) }));
  const only = (mix.only || []).map((o) => ({ whenField: (o.when[0] || [])[0] || "", whenValue: (o.when[0] || [])[1] || "", field: o.field, keep: o.keep.slice() }));
  return { every, splits, only, band: bandWidth((splits.find((s) => s.field === "issue_age") || { values: [] }).values) };
}

// crossed is a built mix's cells, as the engine crosses them: the first
// split outermost, the product of the shares, each exception removing the
// cells of its condition whose value is not kept and rescaling the rest
// ({n: before the exceptions, cells: [{values, weight}]}).
export function crossed(b) {
  const splits = b.splits.filter((s) => s.values.length);
  let n = 1;
  for (const s of splits) n *= s.values.length;
  if (n > 10000) return { n, cells: null };
  let cells = [{ values: {}, weight: 1 }];
  for (const s of splits) cells = cells.flatMap((c) => s.values.map((v) => ({ values: { ...c.values, [s.field]: v.v }, weight: c.weight * (Number.isFinite(v.share) ? v.share : 0) })));
  for (const o of b.only) {
    if (!o.whenField || !o.field) continue;
    const match = (c) => c.values[o.whenField] === o.whenValue;
    const before = cells.filter(match).reduce((t, c) => t + c.weight, 0);
    const kept = cells.filter((c) => !match(c) || o.keep.includes(c.values[o.field]));
    const after = kept.filter(match).reduce((t, c) => t + c.weight, 0);
    if (after > 0) kept.forEach((c) => { if (match(c)) c.weight *= before / after; });
    cells = kept;
  }
  return { n, cells };
}

// splitWord names a split's values in the readout: "2 plans".
const splitWord = (field, n) => {
  const words = { plan_code: ["plan", "plans"], sex: ["sex", "sexes"], issue_age: ["age", "ages"], smoker: ["smoker status", "smoker statuses"], uw_class: ["class", "classes"] };
  const w = words[field] || [field.replace(/_/g, " ") + " value", field.replace(/_/g, " ") + " values"];
  return `${n} ${n === 1 ? w[0] : w[1]}`;
};

// tableTotal is a table's weights' total (1 when they are shares).
const weightCol = (t) => t.columns.indexOf("weight");
const tableTotal = (t) => t.rows.reduce((s, r) => s + (num(r[weightCol(t)]) || 0), 0);

// csvOf is a table as a cells file.
function csvOf(t) {
  const q = (v) => (/[",\n]/.test(String(v ?? "")) ? `"${String(v).replace(/"/g, '""')}"` : String(v ?? ""));
  return [t.columns, ...t.rows].map((r) => r.map(q).join(",")).join("\n") + "\n";
}

// mixText is the Sales card's "What gets sold".
export function mixText(plan, rows, copied) {
  if (plan.mix) {
    const c = crossed(buildOf(plan.mix));
    const n = c.cells ? c.cells.length : c.n;
    return `built from ${plan.mix.splits.length} split${plan.mix.splits.length === 1 ? "" : "s"}, ${n.toLocaleString("en-US")} kind${n === 1 ? "" : "s"} of policy`;
  }
  const n = rows.length;
  if (copied) return `${n.toLocaleString("en-US")} kind${n === 1 ? "" : "s"} of policy, copied from ${copied}`;
  return `a table of ${n.toLocaleString("en-US")} kind${n === 1 ? "" : "s"} of policy`;
}

// recentSplits are the parent's sales grouped by plan, sex and issue age
// band (GET /api/newsales/recent's groups) as the default mix's splits:
// each field's shares, its values in order (issue ages by band); null for
// no groups.
export function recentSplits(groups) {
  if (!groups || !groups.length) return null;
  const by = {};
  for (const g of groups) {
    for (const [f, v] of Object.entries(g.values || {})) {
      const m = (by[f] = by[f] || new Map());
      m.set(v, (m.get(v) || 0) + (g.share || 0));
    }
  }
  const low = (v) => parseInt(String(v), 10);
  const out = {};
  for (const [f, m] of Object.entries(by)) {
    const total = [...m.values()].reduce((a, x) => a + x, 0);
    if (!(total > 0)) continue;
    const values = [...m.entries()].map(([v, share]) => ({ v, share: share / total }));
    values.sort((a, b) => (f === "issue_age" ? low(a.v) - low(b.v) : String(a.v).localeCompare(String(b.v))));
    out[f] = values;
  }
  return out;
}

// ---- the page -----------------------------------------------------------


// ---- the page ------------------------------------------------------------

// B is a value in a read-back, in ink.
const B = (t) => h("b", { text: t });

// framesOf are n calendar years from a first month (YYYY-MM): a part year
// to December when it is not January, then whole years.
const framesOf = (start, n) => {
  const p = parseYM(start);
  if (!p) return [];
  const out = [];
  for (let i = 0, y = p.y; i < n; i++, y++) {
    out.push(i === 0 && p.m > 1 ? { year: y, from: start, to: ym(y, 12), months: 13 - p.m } : { year: y, from: ym(y, 1), to: ym(y, 12), months: 12 });
  }
  return out;
};

// salesEditor is Policies › New sales: o.m the model, o.parent the in-force
// line selling (its master switch; null on a new-sales-only line), o.line
// the sales line when it exists, o.product, o.name (the new line's name),
// o.assumptions, o.choices (New product's, before a new-sales-only line
// exists), o.start (switched on as the page opens), o.href(sub) a
// sub-page's route. at(sub, hooks) draws the page or a sub-page into the
// one element it returns (its state kept while the product page moves
// between sections), hooks.beforeSave(save) the page's Save writing it.
export function salesEditor(o) {
  const m = o.m;
  const parent = o.parent || null;
  let line = o.line || null;
  let creating = false, unlinked = null;
  const product = o.product;
  let name = line ? line.name : o.name; // another when the user names the files (withKept)
  let linking = false, finishRuns = false;
  const changedRuns = new Map();

  // Only a receipt for this creation can undo it. Failed cancellation
  // remains dirty and retries the same files, even after unlink succeeds.
  let receipt = "";
  // The user chose files kept from earlier sales, which hold other sales
  // than the page: keptAt is the revision that choice replaced (-1: none),
  // which no save writes over them, and reread says the page still shows it.
  let keptAt = -1, reread = false;
  const dropKept = () => { keptAt = -1; reread = false; };
  // showKept has the page read again once its line reads the kept files.
  const showKept = () => {
    if (!reread || !line) return false;
    reread = false;
    sales = null;
    loaded = null;
    return true;
  };
  async function cancelFiles() {
    if (!receipt) return true;
    const r = await api.saveSalesPlan({ cancel: receipt });
    if (!r.ok) return fail("Could not cancel these sales.", r.errors);
    receipt = "";
    unlinked = null;
    dropKept();
    return true;
  }

  function linked() {
    linking = false;
    line = unlinked;
    unlinked = null;
    m.lines.push(line);
    finishRuns = true;
  }

  // An HTTP failure can arrive after the server committed the projection.
  // Resolve that uncertainty before accepting either switch position.
  async function reconcileLink() {
    const doc = await api.doc("projection", m.st.projection);
    const lines = doc.values?.lines_of_business;
    if (doc.error || !Array.isArray(lines)) return false;
    const found = lines.find(l => l.name === name);
    if (found) {
      if (found.new_business !== unlinked.new_business || found.assumptions !== unlinked.assumptions) {
        return fail("The sales line changed on disk.", [name]);
      }
      linked();
    } else linking = false;
    return true;
  }

  async function finishCreation() {
    if (on) await leaveOutOfRuns(m.lines.filter(l => l.name !== name).map(l => l.name), changedRuns);
    if (!on) {
      if (await unlink()) await cancelFiles();
      return false;
    }
    if (receipt) {
      // Confirmation only drops the server's rollback receipt.
      api.saveSalesPlan({ confirm: receipt }).catch(() => {});
      receipt = "";
    }
    changedRuns.clear();
    finishRuns = false;
    reloaded = true;
    return true;
  }
  const switchable = !!parent;
  const host = h("div", { class: "nsales", id: "new-sales" });
  let sub = "";
  let on = !!line || !!o.start || !switchable;
  let dirty = !line && !!o.start, revision = 0;
  let cleanShell = !shell.dirty;
  let reloaded = false;
  let errors = [], errTitle = "";
  const planPath = () => (line ? resolvePath(m.dir, line.new_business) : "");

  // State, read by load.
  let fields = { needed: [], characteristics: [], one_of: [] }, hasRecent = false, common = {};
  const byMonth = {};
  let sales, way, table, copied, build, orig, buildTouched, copy, firstYearPolicies = null;
  let sharedWith = [];
  const allFields = () => [...fields.needed, ...fields.characteristics];
  const label = (f) => {
    if (f === "modal_premium") return premiumLabel();
    if (f === "weight") return "Share";
    const c = allFields().find((x) => x.name === f);
    return c ? c.label || f : f === "face" ? "Face amount" : f.charAt(0).toUpperCase() + f.slice(1).replace(/_/g, " ");
  };
  const premiumMode = () => (build.every.premium_mode || common.premium_mode || "");
  const premiumLabel = () => (premiumMode() === "single" || (!premiumMode() && ["fda", "fia", "spia"].includes(product)) ? "Single premium" : "Scheduled premium");
  const bands = (lo, hi, w) => {
    const out = [];
    for (let a = lo; a <= hi; a += w) out.push({ v: w === 1 ? String(a) : `${a}-${Math.min(a + w - 1, hi)}`, share: 0 });
    out.forEach((v) => (v.share = 1 / out.length));
    return out;
  };
  // seeds are the parent's sales as the default mix's splits, by the
  // plan's unit (recentSplits): its recent sales (24 months), else every
  // policy it holds; null when it holds none (or there is no parent).
  const seeds = {};
  const seedFor = async (size) => {
    if (!parent || !parent.inforce) return null;
    if (!(size in seeds)) {
      const read = async (months) => ((await api.recentIssues({ line: parent.name, months, size, group: "plan_code,sex,issue_age:5" }).catch(() => null)) || {}).groups || [];
      let groups = await read(24);
      if (!groups.length) groups = await read(0);
      seeds[size] = recentSplits(groups);
    }
    return seeds[size];
  };
  // defaultBuild is the mix a new plan starts from: the parent's sales by
  // plan, sex and issue age (seeds), else an even split of both sexes at
  // ages 40 to 79.
  const defaultBuild = () => {
    const every = {};
    const b = { every, splits: [], only: [], band: 5 };
    const seed = seeds[sales.size] || seeds.policies;
    if (seed) {
      for (const f of ["plan_code", "sex", "issue_age"]) if (seed[f]) b.splits.push({ field: f, values: seed[f].map((x) => ({ ...x })) });
      return b;
    }
    b.splits.push({ field: "plan_code", values: [{ v: common.plan_code || "", share: 1 }] });
    b.splits.push({ field: "sex", values: [{ v: "M", share: 0.5 }, { v: "F", share: 0.5 }] });
    b.splits.push({ field: "issue_age", values: bands(40, 79, 5) });
    // Every other field comes from the parent, else its blank meaning
    // (runner/inherit.go): Every policy holds only what overrides it.
    return b;
  };
  const ensureByMonth = async (size) => {
    if (!byMonth[size] && parent && parent.inforce) byMonth[size] = ((await api.recentIssues({ line: parent.name, months: 24, size }).catch(() => null)) || {}).by_month;
    return byMonth[size];
  };

  const load = async () => {
    const [f, recent0] = await Promise.all([api.salesFields(product), parent && parent.inforce ? api.recentIssues({ line: parent.name, months: 24 }).catch(() => null) : null]);
    fields = f;
    hasRecent = !!(recent0 && recent0.has_recent);
    byMonth.policies = recent0 && recent0.by_month;
    common = (recent0 && recent0.common) || {};
    // No start month is offered: a page outside a projection reads no
    // projection's months (the plan's own Starts is given).
    sales = { size: "policies", start: "", fill: { x: 0, y: 0, n: 5 }, years: [], edited: false, periodsMode: false, periods: [], through: "even", season: Array(12).fill(1 / 12) };
    way = "build";
    table = null; copied = ""; orig = {}; buildTouched = false;
    copy = { window: "24", from: "", to: "", group: { plan_code: true, sex: true, issue_age: true }, band: 5, data: null };
    await seedFor("policies");
    build = defaultBuild();
    if (line) {
      const r = await api.salesPlan(planPath(), line.name);
      if (!r) throw new Error("The sales plan " + basename(planPath()) + " cannot be read.");
      sharedWith = r.shared_with || [];
      sales = { ...sales, ...salesOf(r.plan) };
      if (sales.years.length === 0 && !sales.periodsMode) sales.years = fillYears(sales.start, num(sales.fill.x) || 0, sales.fill.y, sales.fill.n);
      buildTouched = true;
      if (r.plan.mix) build = buildOf(r.plan.mix);
      else {
        way = "table";
        table = { columns: r.columns.slice(), rows: r.rows.map((x) => x.slice()) };
        orig = { cells: r.plan.cells, layout: r.plan.cells_layout };
      }
      const raw = await api.file(planPath()).catch(() => null);
      const line0 = raw && raw.content.split("\n").find((l) => l.startsWith(COPIED));
      copied = line0 ? line0.slice(COPIED.length).replace(/\.$/, "") : "";
      check().then(() => refreshReadback()).catch(() => {});
    }
  };
  let loaded = null, failed = null;
  const ready = () => (loaded = loaded || load().catch((e) => { failed = e.message; }));

  const touch = () => {
    revision++;
    if (!dirty && !shell.dirty) cleanShell = true;
    dirty = true;
    shell.setDirty(true);
  };
  const touchB = () => { buildTouched = true; touch(); };

  // ---- the plan, checked and written ------------------------------------
  const cleanTable = () => ({ columns: table.columns, rows: table.rows.filter((r) => r.some((x) => String(x ?? "").trim() !== "")) });
  // noTable: a table with no rows, written as no cells (one kind of policy,
  // every field from the parent).
  const noTable = () => way !== "build" && (!table || !cleanTable().rows.length);
  // unreadCell is the first text a grid of these sales holds in place of a
  // number, in words ("": none), on whichever page it was typed or pasted.
  const unreadCell = () => {
    const grids = [];
    if (sales.periodsMode) grids.push(["Amount", "sales by period", sales.periods.map((p) => p.amount)], ["Growth a year", "sales by period", sales.periods.map((p) => p.growth)]);
    else if (sales.edited) grids.push([unitWord() + " sold", "sales by year", sales.years.map((r) => r.amount)]);
    if (sales.through === "month") grids.push(["Share of the year", "share of each month", sales.season]);
    if (way === "build") for (const s of build.splits) grids.push(["Share", label(s.field), s.values.map((v) => v.share)]);
    else if (table) grids.push(["Share", "model points", table.rows.map((r) => r[weightCol(table)])]);
    for (const [column, grid, xs] of grids) {
      const i = xs.findIndex((x) => Number.isNaN(num(x)));
      if (i >= 0) return `“${String(xs[i]).trim()}” in ${column}, row ${i + 1} of ${grid}, is not a number. Correct it or clear it, then save again.`;
    }
    return "";
  };
  const values = () => {
    const v = { size: sales.size, issues: issuesOf(sales), seasonality: seasonalityOf(sales, byMonth), cells: null, cells_layout: null, "mix.every_policy": null, "mix.splits": null, "mix.only": null };
    if (way === "build") Object.assign(v, mixYAML(build));
    else if (!noTable()) Object.assign(v, { cells: orig.cells || cellsName(name), cells_layout: orig.cells ? orig.layout || null : "builtin:standard" });
    return v;
  };
  const check = async () => {
    const pp = planPath();
    const r = await api.salesCheck({ line: name, parent: parent ? parent.name : "", product, assumptions: (line && line.assumptions) || o.assumptions || "", values: values(), cells: way === "build" || noTable() ? "" : csvOf(cleanTable()),
      plan_dir: pp ? pp.slice(0, pp.lastIndexOf("/")) : m.dir, layout: (line && line.inforce_layout) || (parent && parent.inforce_layout) || "" }).catch((e) => ({ ok: false, errors: [e.message] }));
    if (r.ok) {
      const full = (r.years || []).find((y) => y.months === 12);
      firstYearPolicies = full ? full.policies : null;
    }
    return r;
  };
  // Save the plan and the cells together. A new line also needs an
  // assumptions file before it can be added to the model.
  // Files kept from earlier sales are never written over: withKept asks.
  const writePlan = async (create) => {
    const send = async (choice) => {
      if (create && choice.name) name = choice.name;
      // No edit may start on what the choice drops (save lets go).
      if (choice.use_kept) { host.inert = true; keptAt = revision; }
      // Keep the rollback key even if the server commits and the response
      // never arrives. The next Save cancels this attempt before retrying.
      const provisional = !!create && !!parent;
      if (provisional) {
        const id = crypto.getRandomValues(new Uint8Array(16));
        receipt = "sale-" + Array.from(id, b => b.toString(16).padStart(2, "0")).join("");
      }
      return api.saveSalesPlan({ line: name, path: planPath() || m.dir + "/" + planName(name), create, provisional, request_id: provisional ? receipt : undefined, values: values(),
        cells: way === "build" || noTable() ? "" : csvOf(cleanTable()), copied: way === "table" ? copied : "",
        use_kept: choice.use_kept, cells_name: create ? undefined : choice.name })
        .catch((e) => ({ ok: false, errors: [e.message] }));
    };
    const r = await withKept(send, create ? { label: "Name", taken: m.lines.map((l) => l.name),
      use: "Use these files: the sales they hold come back, and what is on this page is not saved.",
      save: "Or save the sales on this page under another name:" }
      : { label: "File name", use: "Use this file: the model points it holds come back, and the ones on this page are not saved.",
        save: "Or save the model points on this page in a file of another name:" });
    reread = r.ok && !!r.choice.use_kept;
    if (!reread) keptAt = -1;
    if (r.canceled) return null;
    if (!r.ok) { shell.banner("bad", "The sales plan was not saved:", r.errors); return null; }
    return r;
  };
  // (Not drawn, while the rail's search shows its results: said at the
  // page's top.)
  const fail = (title, items) => { errTitle = title; errors = items; draw(); if (!host.isConnected) shell.banner("bad", title, items); window.scrollTo(0, 0); return false; };

  // Keep the shared collection in sync with each acknowledged write.
  // A failed or thrown rollback leaves the new line linked and retryable.
  async function unlink() {
    if (finishRuns) {
      for (const [path, values] of changedRuns) {
        const r = await api.saveDoc({ kind: "run", path, values: { lines: null, ...values } });
        if (!r.saved) return false;
        changedRuns.delete(path);
      }
      if (!(await saveLines(m, m.lines.filter(l => l.name !== name)))) return false;
      unlinked = line;
      finishRuns = false;
    } else {
      if (!(await removeLine(name))) return false;
      reloaded = true;
    }
    const i = m.lines.findIndex(l => l.name === name);
    if (i >= 0) m.lines.splice(i, 1);
    line = null;
    return true;
  }

  // save writes the new sales (Save: the product page's hook, or the page
  // alone): nothing when unchanged; the line removed when switched off; the
  // plan checked by the engine, then written, a new line's files first.
  async function save({ wrote = [] } = {}) {
    try {
      return await saveSales(wrote);
    } finally {
      host.inert = false;
      if (showKept()) draw();
    }
  }
  async function saveSales(wrote) {
    if (!dirty) return true;
    const submitted = revision;
    if (linking && !(await reconcileLink())) return false;
    await ready();
    if (submitted !== revision) return false;
    if (switchable && !on) {
      if (line) {
        if (!(await unlink())) return false;
        wrote.push("new sales switched off");
      }
      if (!(await cancelFiles())) return false;
      dropKept();
      if (submitted !== revision) return false;
      dirty = false;
      return true;
    }
    const text = unreadCell();
    if (text) return fail("Not saved:", [text]);
    if (!line && !(await cancelFiles())) return false;
    const r = await check();
    if (submitted !== revision) return false;
    if (!r.ok) return fail("Not saved yet: the run could not read these sales.", r.errors);
    errors = [];
    if (line) {
      if (finishRuns && !(await finishCreation())) return false;
      if (keptAt !== revision && !(await writePlan())) return false;
      toast("Saved " + basename(planPath()));
    } else {
      const bad = nameProblem(name, { taken: m.lines.map((l) => l.name) });
      if (bad) return fail("The name:", [bad]);
      const create = parent ? { parent: parent.name }
        : { product, start: STARTS[o.choices.start], from: o.choices.from };
      // The plan and the link to it are separate writes. Keep the plan
      // for a retry and never accept an obsolete switch position.
      creating = true;
      try {
        // Edited since the kept files were chosen: the choice is asked again.
        if (keptAt >= 0 && keptAt !== revision) { unlinked = null; dropKept(); }
        const written = unlinked && keptAt === revision ? { ok: true } : await writePlan(unlinked ? undefined : create);
        if (!written) return false;
        if (written.receipt) receipt = written.receipt;
        unlinked ||= { name, ...(parent ? { new_sales_of: parent.name } : { product }), new_business: planName(name), assumptions: written.assumptions };
        if (!on) { await cancelFiles(); return false; }
        linking = true;
        try {
          if (await saveLines(m, [...m.lines, unlinked])) linked();
          else { linking = false; return false; }
        } catch (err) {
          if (!(await reconcileLink()) || !line) throw err;
        }
        if (!(await finishCreation())) return false;
      } finally {
        creating = false;
      }
      toast(parent ? `${parent.name} sells new business as ${name}` : "Created " + name);
    }
    wrote.push("the new sales " + name);
    shell.changed();
    // Only the checked plan and cells were written. Keep a later edit
    // dirty, without redrawing it from the acknowledged plan. An edit made
    // before the kept files were chosen was dropped by that choice.
    if (submitted !== revision && keptAt !== revision) return false;
    dirty = false;
    showKept();
    draw();
    return true;
  }

  // confirmLeave asks today's question before the page's changes are left:
  // true to leave (the changes dropped).
  async function confirmLeave() {
    if (!dirty) return true;
    if (creating) return false;
    const editing = !!line;
    const ok = await modal({ title: editing ? "Discard the changes?" : "Cancel these new sales?",
      body: h("p", { text: editing ? "The plan stays as it was." : "Cancel the new sales and leave the model as it was?" }),
      actions: [{ label: "Keep editing" }, { label: editing ? "Discard" : "Cancel new sales", primary: true, value: true }] });
    if (!ok) return false;
    if (linking && !(await reconcileLink())) return false;
    if (!line && !(await cancelFiles())) return false;
    discard();
    return true;
  }
  function discard() {
    dirty = false;
    dropKept();
    sales = null;
    on = !!line || !switchable;
    errors = [];
    loaded = null;
    if (cleanShell) shell.setDirty(false);
  }

  // ---- the read-back ------------------------------------------------------
  const unitWord = () => (sales.size === "policies" ? "Policies" : sales.size === "face" ? "Face amount" : premiumLabel());
  const throughWords = () => (sales.through === "month" ? "by month through each year" : sales.through === "recent" ? "through each year like recent sales" : "spread evenly through each year");
  const pointsCount = () => (way === "build" ? (crossed(build).cells || []).length : table ? cleanTable().rows.length : 0);
  const mixWords = () => {
    const n = pointsCount();
    const pts = `${n.toLocaleString("en-US")} model point${n === 1 ? "" : "s"}`;
    if (way === "build") return [" across ", B(pts), ` built from ${build.splits.length} split${build.splits.length === 1 ? "" : "s"}`];
    if (copied) return [" across ", B(pts), " copied from " + copied];
    return [" across ", B(pts), " from a table"];
  };
  const salesWords = () => {
    const issues = issuesOf(sales).filter((e) => parseYM(e.from) && parseYM(e.to));
    if (!issues.length) return ["No sales yet."];
    const from = B(monthText(issues[0].from)), to = B(monthText(issues[issues.length - 1].to));
    let what;
    if (sales.periodsMode) what = ["From ", from, " to ", to, ", ", B(`${issues.length} period${issues.length === 1 ? "" : "s"}`), " of sales"];
    else if (!sales.edited) what = ["From ", from, " to ", to, ", ", B(amountText(num(sales.fill.x) || 0, sales.size)), " a year", sales.fill.y ? [", growing ", B(pct(sales.fill.y)), " a year"] : ""];
    else {
      const total = sales.years.reduce((t, r) => t + (num(r.amount) || 0), 0);
      const last = sales.years[sales.years.length - 1];
      what = ["From ", from, " to ", to, ", ", B(amountText(total, sales.size)), ` over ${sales.years.length} year${sales.years.length === 1 ? "" : "s"}`,
        sales.years.length > 1 ? [", ", B(amountText(num(last.amount) || 0, sales.size)), ` in ${last.year}`] : ""];
    }
    return [...what, ", " + throughWords(), ...mixWords(), firstYearPolicies !== null && sales.size !== "policies" ? [": about ", B(Math.round(firstYearPolicies).toLocaleString("en-US") + " policies"), " in the first full year"] : "", "."];
  };
  let readbackEl = null;
  const refreshReadback = () => { if (readbackEl && sales) fill(readbackEl, ...salesWords().flat(2)); };

  // ---- the page -----------------------------------------------------------
  const errorNote = () => (errors.length ? note("warn", h("strong", { text: errTitle }), h("ul", { id: "ns-errors" }, errors.map((x) => h("li", { text: x })))) : null);
  const muted = (labelText) => mutedRow(labelText, "Only on a mix built from splits · Model points ›", o.href("model_points"));

  function masterRow() {
    return kitMasterSwitch({ name: "new_sales", label: "New sales", on, small: `Projects policies sold after the valuation date as their own line, ${name}`,
      onChange: (v) => {
        on = v;
        if (!v && !line && !creating && !linking && !receipt) { revision++; dirty = false; if (cleanShell) shell.setDirty(false); } else touch();
        draw();
      } });
  }

  function startRow() {
    const r = row("Starts", null, { key: "start" });
    const f = sourceField({ name: "Starts", value: sales.start, unit: "month", text: true, placeholder: "YYYY-MM",
      onValue: (t) => {
        const err = r.querySelector("[data-row-err]");
        const v = t.trim();
        if (!parseYM(v)) { err.textContent = v ? `Must be a month, YYYY-MM — you typed ${v}` : ""; f.classList.toggle("err", !!v); return; }
        err.textContent = "";
        f.classList.remove("err");
        sales.start = v;
        // A new plan with nothing filled yet keeps its empty grid: the start
        // typed draws as the start once offered did.
        const untouched = !sales.edited && !sales.years.length && !num(sales.fill.x);
        if (!sales.periodsMode && !untouched) sales.years = sales.edited ? framesOf(v, sales.years.length).map((fr, i) => ({ ...fr, amount: sales.years[i].amount })) : fillYears(v, num(sales.fill.x) || 0, sales.fill.y, sales.fill.n);
        touch();
        drawGrid();
        refreshReadback();
      } });
    r.append(f);
    return r;
  }

  let gridHost = null;
  function drawGrid() {
    if (!gridHost) return;
    if (sales.periodsMode) {
      const ps = sales.periods;
      fill(gridHost, sheet({ name: "Sales by period", title: "Sales by period", keyLabel: "Period", noKey: true,
        columns: [{ label: "From", text: true }, { label: "To", text: true }, { label: "Amount" }, { label: "Per", text: true }, { label: "Growth a year" }],
        values: [ps.map((p) => p.from), ps.map((p) => p.to), ps.map((p) => asTyped(p.amount)), ps.map((p) => p.per), ps.map((p) => asTyped(p.growth) ?? 0)],
        onChange: (ls) => {
          const n = Math.max(0, ...ls.map((l) => l.length));
          sales.periods = Array.from({ length: n }, (_, i) => ({ from: ls[0][i] || "", to: ls[1][i] || "", amount: ls[2][i] ?? "", per: ls[3][i] === "month" ? "month" : "year", growth: ls[4][i] || 0 }));
          touch();
          refreshReadback();
        } }));
      return;
    }
    if (!parseYM(sales.start)) { fill(gridHost, h("p", { class: "muted small", id: "ns-years", text: "Sales by year: give the month they start." })); return; }
    const keyOf = (i) => { const fr = framesOf(sales.start, i + 1)[i]; return fr ? yearLabel(fr) : ""; };
    fill(gridHost, sheet({ name: "Sales by year", title: "Sales by year", keyLabel: "Year", keyText: keyOf, ending: true,
      columns: [{ label: unitWord() + " sold" }], values: [sales.years.map((r) => asTyped(r.amount))],
      onChange: (ls) => {
        const v = ls[0];
        sales.years = framesOf(sales.start, v.length).map((fr, i) => ({ ...fr, amount: v[i] ?? null }));
        sales.edited = true;
        touch();
        refreshReadback();
      } }));
  }

  function seasonGrid() {
    const total = h("span", { id: "ns-season-total", text: `Total ${pctText(sumOf(sales.season))}` });
    const g = sheet({ name: "Share of each month", title: "Share of each month", keyLabel: "Month", keys: MONTHS, columns: [{ label: "Share of the year" }], values: [sales.season],
      onChange: (ls) => {
        sales.season = MONTHS.map((_, i) => (ls[0][i] === undefined ? null : ls[0][i]));
        total.textContent = `Total ${pctText(sumOf(sales.season))}`;
        touch();
      } });
    g.id = "ns-season";
    return [row("", g, { wide: true }), formula(total)];
  }

  async function fillDialog() {
    if (!parseYM(sales.start)) { toast("Give the month sales start first.", "bad"); return; }
    const f = { x: num(sales.fill.x) || null, y: sales.fill.y || 0, n: sales.fill.n || 5 };
    const unit = sales.size === "policies" ? "policies / year" : "$ / year";
    const body = h("div", { class: "kpage" }, kgroup("", numRow("Start at", f.x, (v) => (f.x = v), { unit }), numRow("Growing", f.y, (v) => (f.y = v), { unit: "rate / year" }),
      numRow("For", f.n, (v) => (f.n = v), { unit: "years" })));
    const ok = await modal({ title: "Fill the years", body, actions: [{ label: "Cancel" }, { label: "Fill", primary: true, value: true, run: () => !body.querySelector(".num.err") }] });
    if (!ok) return;
    const ok2 = (x) => x !== null && !Number.isNaN(x);
    sales.fill = { x: ok2(f.x) ? f.x : 0, y: ok2(f.y) ? f.y : 0, n: ok2(f.n) ? Math.max(0, Math.round(f.n)) : 0 };
    sales.years = fillYears(sales.start, sales.fill.x, sales.fill.y, sales.fill.n);
    sales.edited = false;
    sales.periodsMode = false;
    touch();
    draw();
  }

  function salesGroup() {
    const opts = [["even", "Spread evenly"], ["month", "By month"]];
    if (hasRecent) opts.push(["recent", "Like recent sales"]);
    gridHost = h("div", { class: "nsgrid" });
    drawGrid();
    const recent = sales.through === "recent" && byMonth[sales.size] ? byMonth[sales.size].map((x, i) => `${MONTHS[i]} ${pct(x)}`).join(" · ") : "";
    const g = kgroup("Sales",
      row("Amounts are in", segmented("Amounts are in", [["face", "Face amount"], ["annual_premium", "Premium"], ["policies", "Policies"]], sales.size, async (v) => {
        sales.size = v; copy.data = null; touch();
        // An untouched mix starts again on the unit chosen.
        if (way === "build" && !buildTouched) { await seedFor(v); if (way === "build" && !buildTouched) build = defaultBuild(); }
        if (sales.through === "recent") await ensureByMonth(v);
        draw();
      })),
      startRow(),
      row("Through each year", segmented("Through each year", opts, sales.through, async (v) => {
        sales.through = v; touch();
        if (v === "recent") await ensureByMonth(sales.size);
        draw();
      }), { note: recent }),
      sales.through === "month" ? seasonGrid() : null,
      row("", gridHost, { wide: true }),
      row("Fill the years", button("Fill…", fillDialog, "link", { id: "fill-years" })));
    g.id = "ns-sales";
    return g;
  }

  // fromParent is what a blank field of the mix takes, in words.
  const fromParent = () => (parent ? "From " + parent.name : "");
  const everySummary = () => {
    const used = new Set(build.splits.map((s) => s.field));
    const set = fields.needed.filter((f) => !used.has(f.name) && String(build.every[f.name] ?? "").trim() !== "");
    const words = set.slice(0, 3).map((f) => `${label(f.name)} ${build.every[f.name]}`).join(" · ") + (set.length > 3 ? " · …" : "");
    return words || fromParent();
  };
  const pointsSummary = () => {
    const n = pointsCount();
    const pts = `${n.toLocaleString("en-US")} model point${n === 1 ? "" : "s"}`;
    if (way === "build") return `${pts} · by ${build.splits.map((s) => label(s.field)).join(" × ") || "nothing"}`;
    if (!n) return "No model points yet";
    const cols = table.columns.filter((c) => c !== "weight").slice(0, 3).map(label);
    return `${pts} · by ${cols.join(", ")}${copied ? " · copied from " + copied : ""}`;
  };

  function mixGroup() {
    const built = way === "build";
    const g = kgroup("Mix",
      built ? linkRow({ label: "Every policy", small: everySummary(), href: o.href("every_policy"), name: "every_policy" }) : muted("Every policy"),
      built ? linkRow({ label: "Exceptions", small: build.only.length ? `${build.only.length} exception${build.only.length === 1 ? "" : "s"}` : "None", href: o.href("exceptions"), name: "exceptions" }) : muted("Exceptions"),
      summaryRow({ name: "Model points", summary: pointsSummary(), href: o.href("model_points") }),
      parent && parent.inforce ? row("Copy the mix from the in-force file", button("Copy…", copyDialog, "link", { id: "copy-mix" })) : null);
    g.id = "ns-mix";
    return g;
  }

  function mainView() {
    const out = [errorNote()];
    if (switchable) out.push(masterRow());
    if (!on) return out;
    readbackEl = readback();
    out.push(salesGroup(), mixGroup(), kgroup("Read-back", readbackEl));
    refreshReadback();
    return out;
  }

  // ---- Every policy, Exceptions -------------------------------------------
  function everyView() {
    if (way !== "build") return [kgroup("", muted("Every policy"))];
    const used = new Set(build.splits.map((s) => s.field));
    const rows = fields.needed.filter((f) => !used.has(f.name)).map((f) => {
      const l = label(f.name);
      const v = build.every[f.name] ?? "";
      // The standard field's menu (UI03): Default (blank: from the parent
      // line), Value, Varies by… (a split, on Model points); a new policy
      // has no in-force record of its own, so In-force and Table say so.
      const menu = () => ({ items: sourceMenu({ mode: v === "" ? "default" : "value", blank: fromParent() || "", noColumns: "A new policy has no in-force record: Default takes the parent's",
        tables: [{ heading: "Table" }, { label: "Split it by a field instead: Varies by…", value: "", disabled: true }], varies: { small: "a split, on Model points" } }).items,
      pick: (x) => {
        if (x === "default") { delete build.every[f.name]; touchB(); draw(); }
        else if (x === "more:Varies by…") location.hash = o.href("model_points");
        else if (x === "value") el.input?.focus();
      } });
      const el = f.choices && f.choices.length
        ? sourceField({ name: l, value: String(v), options: f.choices.map((c) => ({ value: c, label: c })), blank: fromParent() || "—", menu, onValue: (x) => { build.every[f.name] = x; touchB(); } })
        : sourceField({ name: l, value: String(v), blankMeaning: fromParent(), menu, onValue: (t) => { build.every[f.name] = t.trim(); touchB(); } });
      el.input.dataset.every = f.name;
      return row(l, el, { key: f.name });
    });
    const g = rows.length ? kgroup("", rows) : kgroup("", mutedRow("Every policy", "Every field is set by a split · Model points ›", o.href("model_points")));
    g.id = "ns-every";
    return [errorNote(), g];
  }

  function exceptionsView() {
    if (way !== "build") return [kgroup("", muted("Exceptions"))];
    const splitOpts = build.splits.map((s) => [s.field, label(s.field)]);
    const valuesOf = (f) => ((build.splits.find((s) => s.field === f) || { values: [] }).values.map((v) => v.v)).filter((v) => v !== "");
    const groups = build.only.map((x, i) => {
      const g = kgroup(`Exception ${i + 1}`,
        row("When", dropdown("Exception split", splitOpts, x.whenField, (v) => { x.whenField = v; x.whenValue = ""; touchB(); draw(); })),
        row("Is", dropdown("Exception value", valuesOf(x.whenField).map((v) => [v, v]), x.whenValue, (v) => { x.whenValue = v; touchB(); draw(); })),
        row("Sold only with", dropdown("Kept split", splitOpts, x.field, (v) => { x.field = v; x.keep = []; touchB(); draw(); })),
        row("Values kept", h("div", { class: "nsticks" }, valuesOf(x.field).map((v) => h("label", {}, h("input", { type: "checkbox", checked: x.keep.includes(v), "data-keep": v,
          onchange: (e) => { x.keep = e.target.checked ? [...x.keep, v] : x.keep.filter((k) => k !== v); touchB(); } }), v)))),
        row("", button("Remove exception", () => { build.only.splice(i, 1); touchB(); draw(); }, "link", { "aria-label": "Remove exception " + (i + 1) })));
      g.dataset.exception = String(i);
      return g;
    });
    const add = h("section", { class: "kgroup" }, h("div", { class: "group klist" }, h("button", { type: "button", class: "row addrow", id: "add-exception",
      onclick: () => { build.only.push({ whenField: build.splits[0] ? build.splits[0].field : "", whenValue: "", field: "", keep: [] }); touchB(); draw(); } }, "Add exception")));
    return [errorNote(), ...groups, add];
  }

  // ---- Model points ------------------------------------------------------
  const confirmReplace = (r) => modal({ title: `Replace the ${r.n.toLocaleString("en-US")} model points ${r.what}?`,
    body: h("p", { text: "A table and a mix built from splits are not converted into each other: the mix starts again." }),
    actions: [{ label: "Cancel" }, { label: "Replace", primary: true, value: true }] });
  const replacing = () => (way === "table" && table && cleanTable().rows.length ? { n: cleanTable().rows.length, what: copied ? "copied from the in-force file" : "in the table" }
    : way === "build" && buildTouched && pointsCount() ? { n: pointsCount(), what: "built from splits" } : null);

  async function pickWay(v) {
    if (v === way) return;
    const r = replacing();
    if (r && !(await confirmReplace(r))) { draw(); return; }
    if (v === "build") { table = null; copied = ""; orig = {}; } else { build = defaultBuild(); buildTouched = false; }
    way = v;
    if (v === "table" && !table) table = { columns: [...new Set(["plan_code", "sex", "issue_age", ...fields.needed.map((f) => f.name), "weight"])], rows: [] };
    touch();
    draw();
  }

  function tableGroups() {
    const wc = weightCol(table);
    const cols = table.columns;
    const total = h("span", { id: "share-total", text: pctText(tableTotal(table)) });
    const points = (n) => `${n.toLocaleString("en-US")} model point${n === 1 ? "" : "s"}`;
    const count = h("span", { id: "points-count", text: points(cleanTable().rows.length) });
    const g = sheet({ name: "Model points", title: copied ? "Copied from " + copied : "", noKey: true,
      columns: cols.map((c) => (c === "weight" ? { label: "Share" } : { label: label(c), text: true })),
      values: cols.map((c, k) => table.rows.map((r) => (k === wc ? asTyped(r[k]) : r[k] === "" ? null : r[k]))),
      onChange: (ls) => {
        const n = Math.max(0, ...ls.map((l) => l.length));
        table.rows = Array.from({ length: n }, (_, i) => cols.map((c, k) => (ls[k][i] === null || ls[k][i] === undefined ? "" : String(ls[k][i]))));
        total.textContent = pctText(tableTotal(table));
        count.textContent = points(cleanTable().rows.length);
        touch();
      } });
    g.id = "mix-table";
    return [kgroup("", row("", g, { wide: true }), formula("Total ", total, " · ", count)),
      kgroup("", row("Paste from Excel", button("Paste…", () => paste(), "link", { id: "paste" })),
        row("Rescale the shares to 100%", button("Rescale", () => {
          const t = tableTotal(table);
          if (t > 0) table.rows.forEach((r) => { if (r.some((x) => String(x ?? "").trim() !== "")) r[wc] = String((num(r[wc]) || 0) / t); });
          touch();
          draw();
        }, "link", { id: "rescale" })))];
  }

  function splitGroups() {
    const used = new Set(build.splits.map((s) => s.field));
    const addable = fields.characteristics.map((f) => f.name).filter((f) => !used.has(f));
    for (const f of ["modal_premium", "face"]) if (!used.has(f) && !addable.includes(f)) addable.push(f);
    const out = build.splits.map((s, i) => {
      const isAge = s.field === "issue_age";
      const title = label(s.field);
      const total = h("span", { class: "total" });
      const showTotal = () => {
        const shares = s.values.map((v) => v.share);
        total.textContent = `Total ${pctText(sumOf(shares))}`;
        total.classList.toggle("errtext", !sumsTo(shares, 1, TOLERANCE.planSplits.value));
      };
      showTotal();
      const g = sheet({ name: title, noKey: true, columns: [{ label: title, text: true }, { label: "Share" }], values: [s.values.map((v) => v.v), s.values.map((v) => v.share)],
        onChange: (ls) => {
          const n = Math.max(ls[0].length, ls[1].length);
          s.values = Array.from({ length: n }, (_, j) => ({ v: ls[0][j] == null ? "" : String(ls[0][j]), share: ls[1][j] ?? null }));
          showTotal();
          touchB();
          drawReadout();
        } });
      const sec = kgroup(title, row("", g, { wide: true }), formula(total),
        isAge ? row("Bands of", dropdown("Band width", [["1", "1"], ["5", "5"], ["10", "10"]], build.band ? String(build.band) : "", (w) => {
          const ages = s.values.map((v) => v.v.split("-").map(Number)).flat().filter((x) => !isNaN(x));
          s.values = bands(ages.length ? Math.min(...ages) : 40, ages.length ? Math.max(...ages) : 79, +w);
          build.band = +w;
          touchB();
          draw();
        })) : null,
        row("", button("Remove split", () => { build.splits.splice(i, 1); touchB(); draw(); }, "link", { "data-remove-split": s.field })));
      sec.classList.add("ns-split");
      sec.dataset.split = s.field;
      return sec;
    });
    if (addable.length) out.push(kgroup("", row("Add a split", dropdown("Add a split", addable.map((f) => [f, label(f)]), "", (f) => {
      if (f === "issue_age") build.band = 5;
      build.splits.push({ field: f, values: f === "issue_age" ? bands(40, 79, 5) : [{ v: build.every[f] || "", share: 1 }] });
      delete build.every[f];
      touchB();
      draw();
    }))));
    readoutEl = h("div", { id: "ns-readout" });
    drawReadout();
    out.push(kgroup("", readoutEl));
    return out;
  }
  let readoutEl = null;
  function drawReadout() {
    if (!readoutEl) return;
    const c = crossed(build);
    const top = c.cells ? [...c.cells].sort((a, b) => b.weight - a.weight).slice(0, 3) : [];
    const desc = (cell) => build.splits.map((s) => `${s.field === "issue_age" ? "age " : ""}${cell.values[s.field]}`).join(", ");
    fill(readoutEl, c.cells === null ? formula(`${c.n.toLocaleString("en-US")} model points: at most 10,000.`)
      : [formula(build.splits.map((s) => splitWord(s.field, s.values.length)).join(" × ") + ` = ${c.n.toLocaleString("en-US")} model points` +
        (c.cells.length !== c.n ? `, ${c.cells.length.toLocaleString("en-US")} after the exceptions` : "")),
      top.length ? formula("Largest: " + top.map((x) => `${desc(x)} ${pct(x.weight)}`).join("; ") + " ",
        h("a", { href: "#", id: "see-all", onclick: (e) => { e.preventDefault(); seeAll(c.cells); } }, "See all")) : null]);
  }

  function seeAll(cells) {
    const cols = build.splits.map((s) => s.field);
    modal({ title: `${cells.length.toLocaleString("en-US")} model points`, wide: true, body: h("div", { class: "tablewrap" }, h("table", { class: "data", id: "crossed-table" },
      h("thead", {}, h("tr", {}, cols.map((c) => h("th", { text: label(c) })), h("th", { text: "Share" }))),
      h("tbody", {}, cells.map((c) => h("tr", {}, cols.map((k) => h("td", { text: c.values[k] })), h("td", { class: "num", text: pct(c.weight) })))))), actions: [{ label: "Close" }] });
  }

  function pointsView() {
    const out = [errorNote(), kgroup("", row("Model points are", segmented("Model points are", [["build", "Built from splits"], ["table", "A table"]], way, pickWay)))];
    out.push(...(way === "table" ? tableGroups() : splitGroups()));
    return out;
  }

  // paste reads tab-separated rows with a header row, its columns matched
  // by name to the in-force fields (or their labels); a share column
  // (Share, Share %, weight) gives each row's weight: decimals, or
  // percentages written with their sign.
  async function paste() {
    const text = h("textarea", { rows: 10, class: "wide", id: "paste-text", "aria-label": "Rows from Excel" });
    const ok = await modal({ title: "Paste from Excel", body: h("div", { class: "stack" }, h("p", { class: "help", text: "Copy the rows from Excel with their header row, and paste them here. Columns are matched to the in-force fields by name." }), text),
      actions: [{ label: "Cancel" }, { label: "Paste", primary: true, value: true }] });
    if (!ok) return;
    const lines = text.value.replace(/\r/g, "").split("\n").filter((l) => l.trim() !== "");
    if (lines.length < 2) { toast("Paste a header row and at least one row.", "bad"); return; }
    const cat = (m.schema.inforce_fields || []);
    const byLabel = Object.fromEntries(allFields().map((f) => [String(f.label || "").toLowerCase(), f.name]));
    const head = lines[0].split("\t").map((x) => x.trim());
    const cols = [], bad = [];
    let shareAt = -1;
    head.forEach((c, i) => {
      const k = c.toLowerCase();
      if (["share %", "share", "weight", "share%"].includes(k)) { shareAt = i; cols.push("weight"); return; }
      const f = cat.includes(k) ? k : byLabel[k] || (cat.includes(k.replace(/\s+/g, "_")) ? k.replace(/\s+/g, "_") : null);
      if (!f) bad.push(c);
      cols.push(f);
    });
    if (bad.length) { toast("Not an in-force field: " + bad.join(", "), "bad"); return; }
    if (shareAt < 0) { toast("The rows need a share column (Share).", "bad"); return; }
    // A share is a decimal (0.25); a cell Excel copies with its percent
    // sign ("25%") is that percentage; a blank one is none. Text that is
    // not a number is refused, never read as 0.
    const wrong = listProblem(lines.slice(1).map((l) => (l.split("\t")[shareAt] || "").trim().replace(/\s*%$/, "")), (i) => ` in ${head[shareAt]}, row ${i + 1}`, { one: true });
    if (wrong) { toast(wrong + ". Nothing was pasted.", "bad"); return; }
    const shareOf = (t) => (/%\s*$/.test(t || "") ? pctValue(t) : num(t)) || 0;
    table = { columns: cols, rows: lines.slice(1).map((l) => { const v = l.split("\t").map((x) => x.trim()); return cols.map((c, i) => (i === shareAt ? String(shareOf(v[i])) : v[i] ?? "")); }) };
    touch();
    draw();
  }

  // ---- the copy dialog ---------------------------------------------------
  const recentNote = (r) => (r && r.truncated ? ` (from the first ${r.max_records.toLocaleString("en-US")} policies)` : "");
  const windowText = () => (copy.window === "any" ? "at any time" : copy.window === "between" ? `between ${monthText(copy.from)} and ${monthText(copy.to)}` : `in the last ${copy.window} months`);

  async function copyDialog() {
    const box = h("div", { class: "newsales kpage", id: "ns-copy" });
    const read = async () => {
      const group = Object.entries(copy.group).filter(([, v]) => v).map(([f]) => (f === "issue_age" ? `issue_age:${copy.band}` : f)).join(",");
      const params = { line: parent.name, group, size: sales.size };
      if (copy.window === "between") Object.assign(params, { from: copy.from, to: copy.to });
      else params.months = copy.window === "any" ? 0 : copy.window;
      copy.data = await api.recentIssues(params).catch((e) => ({ error: e.message }));
      drawC();
    };
    const month = (labelText, key) => sourceField({ name: labelText, value: copy[key], unit: "month", text: true, placeholder: "YYYY-MM",
      onValue: (t) => { copy[key] = t.trim(); if (parseYM(copy.from) && parseYM(copy.to)) read(); } });
    const drawC = () => {
      const r = copy.data;
      const ticks = r && r.fields ? r.fields.map((f) => h("label", {},
        h("input", { type: "checkbox", checked: !!copy.group[f.field], "data-group": f.field, onchange: (e) => { copy.group[f.field] = e.target.checked; read(); } }),
        h("span", { text: f.field === "issue_age" ? "Issue age" : f.label || f.field }))) : [];
      fill(box,
        kgroup("",
          row("Use policies issued", segmented("Use policies issued", [["12", "Last 12 months"], ["24", "Last 24 months"], ["between", "Between"], ["any", "At any time"]], copy.window,
            (v) => { copy.window = v; if (v !== "between") read(); else drawC(); }), { note: "Counted back from the newest issue date in the in-force file" }),
          copy.window === "between" ? [row("From", month("From", "from"), { sub: true }), row("To", month("To", "to"), { sub: true })] : null,
          row("Group by", h("div", { class: "nsticks", id: "copy-group" }, ticks)),
          copy.group.issue_age ? row("Issue age bands", dropdown("Band width", [["1", "1 year"], ["5", "5 years"], ["10", "10 years"]], String(copy.band), (w) => { copy.band = +w; read(); }), { sub: true }) : null),
        !r ? h("p", { class: "muted", text: "Reading…" }) : r.error ? h("p", { class: "muted", text: r.error })
          : !r.records ? h("p", { class: "muted", text: `No policies issued ${windowText()}.` })
            : [h("p", { id: "copy-summary" }, `${Math.round(r.policies).toLocaleString("en-US")} policies · $${short(r.premium)} premium, issued ${monthText(r.first)} – ${monthText(r.last)}${recentNote(r)}`), heatMap(r)]);
      const band = box.querySelector("select[aria-label='Band width']");
      if (band) band.id = "copy-band";
    };
    if (!copy.data) read();
    drawC();
    const ok = await modal({ title: "Copy the mix from the in-force file", wide: true, body: box,
      actions: [{ label: "Cancel" }, { label: "Use this mix", primary: true, value: true,
        run: () => { const r = copy.data; if (!r || r.error || !r.records) { toast("There are no policies to copy.", "bad"); return false; } return true; } }] });
    if (!ok) return;
    const r = copy.data;
    const rep = replacing();
    if (rep && !(await confirmReplace(rep))) return;
    orig = {};
    table = { columns: r.columns.slice(), rows: r.rows.map((x) => x.slice()) };
    copied = `${Math.round(r.policies).toLocaleString("en-US")} policies issued ${windowText()}`;
    way = "table";
    touch();
    draw();
  }

  // heatMap: issue age down, the other grouped fields across, % in each
  // cell, with row and column totals.
  function heatMap(r) {
    const others = Object.keys(r.groups[0] ? r.groups[0].values : {}).filter((k) => k !== "issue_age");
    const colKey = (g) => others.map((k) => g.values[k]).join(" · ") || "All";
    const rowKey = (g) => g.values.issue_age || "All ages";
    const cols = [...new Set(r.groups.map(colKey))], rows = [...new Set(r.groups.map(rowKey))];
    const at = new Map(r.groups.map((g) => [rowKey(g) + "\u0000" + colKey(g), g.share]));
    const rowT = (rk) => cols.reduce((s, ck) => s + (at.get(rk + "\u0000" + ck) || 0), 0);
    const colT = (ck) => rows.reduce((s, rk) => s + (at.get(rk + "\u0000" + ck) || 0), 0);
    const max = Math.max(...r.groups.map((g) => g.share), 1e-9);
    const cell = (v) => h("td", { class: "num heat " + (v ? lvl(v / max) : ""), text: v ? pct(v) : "" });
    return h("div", { class: "tablewrap" }, h("table", { class: "data heatmap", id: "copy-heatmap" },
      h("thead", {}, h("tr", {}, h("th", { text: r.groups[0] && r.groups[0].values.issue_age ? "Issue age" : "" }), cols.map((c) => h("th", { text: c })), h("th", { text: "Total" }))),
      h("tbody", {}, rows.map((rk) => h("tr", {}, h("th", { text: rk }), cols.map((ck) => cell(at.get(rk + "\u0000" + ck))), h("td", { class: "num", text: pct(rowT(rk)) })))),
      h("tfoot", {}, h("tr", {}, h("th", { text: "Total" }), cols.map((ck) => h("td", { class: "num", text: pct(colT(ck)) })), h("td", { class: "num", text: "100%" })))));
  }

  // ---- drawing -------------------------------------------------------------
  function draw() {
    if (failed) { fill(host, fileNote(failed)); return; }
    if (!sales) {
      fill(host, h("p", { class: "muted small", text: "Reading…" }));
      ready().then(() => { if (sales || failed) draw(); });
      return;
    }
    if (dirty && !shell.dirty) shell.setDirty(true);
    readbackEl = null; readoutEl = null; gridHost = null;
    const view = (sub === "every_policy" ? everyView() : sub === "exceptions" ? exceptionsView() : sub === "model_points" ? pointsView() : mainView()).flat().filter(Boolean);
    if (on && sharedWith.length) {
      const text = "This sales mix is also used by " + sharedWith.join(", ") + ".";
      const existing = view.find((el) => el.classList.contains("note"));
      if (existing) existing.prepend(h("p", { text }));
      else view.unshift(note("muted", text));
    }
    fill(host, ...view);
  }

  return {
    at(s, hooks) {
      sub = s || "";
      if (hooks) hooks.beforeSave(save);
      draw();
      return host;
    },
    save,
    confirmLeave,
    // turnOn switches new sales on (+ Add new sales).
    turnOn() { if (!on) { on = true; touch(); draw(); } },
    get dirty() { return dirty; },
    get on() { return on; },
    get name() { return name; },
    // reloaded: a save made or removed the line (the page is drawn again).
    takeReloaded() { const r = reloaded; reloaded = false; return r; },
  };
}

// planSummary is a sales line's plan in words ({how, what}), or null when
// it cannot be read.
export async function planSummary(m, line) {
  const path = resolvePath(m.dir, line.new_business);
  const [r, f] = await Promise.all([api.salesPlan(path).catch(() => null), api.file(path).catch(() => null)]);
  if (!r) return null;
  const copiedLine = f && f.content.split("\n").find((l) => l.startsWith(COPIED));
  const copied = copiedLine ? copiedLine.slice(COPIED.length).replace(/\.$/, "") : "";
  return { how: salesText(r.plan), what: mixText(r.plan, r.rows || [], copied) };
}

// salesRow is Policies' New sales row: the plan in words under its label,
// On or Off for an in-force line, and a chevron to the page.
export function salesRow(m, line) {
  const linked = line.inforce || !line.new_business ? m.linkedOf(line.name)[0] : line;
  const el = linkRow({ label: "New sales", small: linked ? "Reading…" : "", state: line.new_business && !line.inforce ? "" : linked ? "On" : "Off", href: salesHref(line.name), name: "new_sales" });
  el.id = "policies-new-sales";
  if (linked) planSummary(m, linked).then((s) => { el.querySelector("small").textContent = s ? `${s.how} · ${s.what}` : "The sales plan cannot be read"; }).catch(() => {});
  return el;
}

// salesCard is the Sales card on a linked line's differences page: how
// much, what gets sold, with Edit to Policies › New sales.
export function salesCard(m, line) {
  const el = h("div", { class: "card stack", id: "sales-card" }, h("h2", { text: "Sales" }), h("p", { class: "muted small", text: "Reading…" }));
  planSummary(m, line).then((s) => {
    if (!s) { fill(el, h("h2", { text: "Sales" }), h("p", { class: "tag warn", "data-file-error": "", text: "The sales plan cannot be read" })); return; }
    fill(el, h("h2", { text: "Sales" }),
      h("div", { class: "row", id: "sales-how-much" }, h("span", { class: "grow" }, h("strong", { text: "How much: " }), s.how),
        salesShown() ? h("a", { href: salesHrefOf(line), id: "edit-sales", text: "Edit sales" }) : null),
      h("div", { class: "row", id: "sales-what" }, h("span", { class: "grow" }, h("strong", { text: "What gets sold: " }), s.what),
        salesShown() ? h("a", { href: salesHref(line.new_sales_of || line.name, "model_points"), id: "edit-mix", text: "Edit mix" }) : null));
  }).catch(() => fill(el, h("h2", { text: "Sales" }), h("p", { class: "tag warn", "data-file-error": "", text: "The sales plan cannot be read" })));
  return el;
}

// The old routes go to Policies › New sales; #/newsales/new?only=1 is the
// page alone for a new-sales-only product New product has not made yet,
// its Save making it.
pages.register("newsales", async ({ args, shown }) => {
  const m = await model();
  if (!shown()) return;
  const q = new URLSearchParams(location.hash.split("?")[1] || "");
  if (args[0] === "edit") {
    const l = m.lines.find((x) => x.name === args[1]);
    if (!l) throw new Error("The model has no product " + args[1] + ".");
    shell.replaceRoute(salesHrefOf(l));
    window.dispatchEvent(new HashChangeEvent("hashchange"));
    return null;
  }
  if (q.get("only") !== "1") {
    const p = m.lines.find((x) => x.name === q.get("parent"));
    if (!p) throw new Error("The model has no product " + q.get("parent") + ".");
    shell.replaceRoute(addSalesHref(p.name));
    window.dispatchEvent(new HashChangeEvent("hashchange"));
    return null;
  }
  if (!pending) { location.hash = "#/liabilities/products"; return null; }
  const choices = pending;
  pending = null;
  const base = "#/newsales/new?only=1";
  const ed = salesEditor({ m, product: choices.type, name: choices.name, assumptions: choices.source || "", choices, start: true,
    href: (s) => base + (s ? "&sub=" + s : "") });
  const frameOf = (s) => ({ crumbs: [{ label: choices.name }, { label: "Policies" }, ...(s ? [{ label: "New sales", href: base }, { label: SALES_SUBS[s] }] : [{ label: "New sales" }])],
    title: s ? SALES_SUBS[s] : "New sales", back: s ? { href: base, label: "‹ Back to New sales" } : null });
  shell.rail({ product: { name: choices.name, type: m.productLabel(choices.type) }, sections: [{ id: "policies", label: "Policies", href: base, active: true }] });
  let closed = false;
  const cancel = async () => { await shell.endWaits(); return shell.queueSave(async () => {
    if (closed) return;
    if (ed.dirty && !(await ed.confirmLeave())) return;
    closed = true;
    leavePicks();
    shell.setDirty(false);
    location.hash = "#/liabilities/products";
  }); };
  shell.setActions([button("Cancel", cancel, "", { id: "ns-cancel" })]);
  shell.setSave(() => shell.queuePageSave(async () => {
    if (closed || !(await ed.save())) return false;
    closed = true;
    shell.setDirty(false);
    location.hash = "#/product/" + enc(ed.name);
    return true;
  }), "Save", choices.name);
  const frame = shell.frame(frameOf(""));
  fill(frame.body, ed.at(""));
  fill(shell.main(), frame.el);
  return {
    within: (hash) => hash.startsWith(base),
    go: async (hash) => {
      const s = new URLSearchParams(hash.split("?")[1] || "").get("sub") || "";
      const fr = frameOf(SALES_SUBS[s] ? s : "");
      frame.set(fr.crumbs, fr.title, fr.back);
      ed.at(SALES_SUBS[s] ? s : "");
      window.scrollTo(0, 0);
    },
    leave: () => {},
  };
});
