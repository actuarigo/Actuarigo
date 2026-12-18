// costitems.js: the Expenses and Commissions pages (EC2b;
// internal/gui/commissions.go), on the kit: each list's items as list
// rows, a sub-page each, built on itempage.js (listState, itemKit,
// itemMenu, uniqueName) as the riders' pages are.
//
// Expenses (#/product/<line>/expenses, the layout's widgetExpenses, a
// groups widget): Acquisition and Maintenance, one row per item by what it
// counts as (its name, the server's one-line summary, a chevron to
// expenses/<n>); the premium tax at the end of Maintenance (a crumb to
// Premiums, or on a SPIA its own row: the form's field, ctx.form.fieldBox);
// Add expense (named Expense, maintenance, per policy, its sub-page
// opened). The layout's own groups follow (All expenses › Scale, the
// read-back).
//
// Commissions (#/product/<line>/commissions, widgetCommissions): one row
// per item, each with its summary and its tag (Heaped, Renewal, Year 1
// heaped: the server's), Add commission; the chargebacks and the read-back
// are the layout's.
//
// An item's sub-page (expenses/<n>, commissions/<n>): Name and, for an
// expense, Counts as; Amount: Charged on (the bases the product takes, the
// layout's item_options), Rate (the standard field: Value, In-force column,
// Table, Varies by…, and By policy year, which writes the rate by policy
// year and opens its table page; its unit by base), an expense's
// Inflation; When: From and To policy year (an acquisition expense has
// none: it is charged at issue or in policy year 1); a commission's
// Treatment: Heaped or renewal and Charged back (while chargebacks are
// on), each drawn once the schema has its key; the read-back (POST
// /api/describe, describeCostItem). Duplicate and Remove are in the
// frame's ⋯ menu.

import { h, fill, segmented } from "./ui.js";
import { registerEditor, editor, flat, one } from "./form.js";
import { kgroup, listRows, readback, row, dropdown, tablePages, LIST_WORDS } from "./kit.js";
import { itemKit, itemMenu, uniqueName, listState, listGroup, describeItem, rowLine } from "./itempage.js";
import { alsoSet } from "./alsoset.js";

const given = (x) => x !== undefined && x !== null && x !== "";

// LISTS are the two pages' words: the section (route), the noun, the new
// item's name and the blank base.
const LISTS = {
  expenses: { section: "expenses", noun: "expense", word: "Expense", blank: "per_policy" },
  commissions: { section: "commissions", noun: "commission", word: "Commission", blank: "premium" },
};

// unitOf is a rate's unit by its base: an amount ($, a year for
// maintenance), a share of premium, an annual rate on a balance.
export function unitOf(base, acquisition) {
  switch (base) {
    case "per_policy": return acquisition ? "$" : "$ / yr";
    case "per_1000_face": return acquisition ? "$ per 1,000" : "$ per 1,000 / yr";
    case "premium": case "premium_up_to_target": case "premium_excess_of_target": return "share";
  }
  return "rate / yr";
}

// rowTag puts a tag beside row i of a list (a commission's Heaped).
function rowTag(list, i, tag) {
  const r = list.querySelectorAll("a.row")[i];
  const val = r && r.querySelector(".val");
  if (val) fill(val, tag ? h("span", { class: "tag", "data-tag": tag, text: tag }) : "");
}

// summaries fills each list's rows' lines (and tags) with the server's
// words: rows, [{list, at, i}] (the list element, the row's place in it,
// the item's in the list).
function summaries(f, items, ctx, rows) {
  for (const { list, at, i } of rows) {
    describeItem(ctx, f.key, items[i], i, (r) => {
      rowLine(list, at, r.summary || (r.errors || []).map((e) => e.message).join("; "));
      if (r.tag) rowTag(list, at, r.tag);
    });
  }
}

// errorRow is the list's load error after a save (two items writing one
// output column: the loader names both), a muted line in a group of its
// own over the list page's groups and under an item's name; null with none.
function errorRow(ctx) {
  return ctx.error ? h("div", { class: "row sub errrow", "data-list-err": "" }, h("div", { class: "errtext", text: ctx.error })) : null;
}
const errorGroup = (ctx) => (ctx.error ? kgroup("", errorRow(ctx)) : null);

// newBase is the base a new item starts on: the first of its schema's
// prefill_with the product offers (lists.js's rule), never the first base
// in the list's order.
function newBase(f) {
  const d = (f.item || []).find((x) => x.key === "charged_on") || {};
  const on = d.options || [];
  return (d.prefill_with || []).find((v) => on.includes(v));
}

// expensesPage is the Expenses page's widget.
function expensesPage(f, value, onChange, ctx) {
  const S = listState(value, onChange, ctx, LISTS.expenses.section);
  if (S.n >= 0 && S.items[S.n]) return itemPage(f, S, ctx, LISTS.expenses);
  if (ctx.frameMenu) ctx.frameMenu(null);
  const add = () => {
    S.items.push({ name: uniqueName(S.items, "Expense"), counts_as: "maintenance", charged_on: newBase(f) || LISTS.expenses.blank });
    S.emit(false);
    location.hash = S.href(S.items.length - 1);
  };
  const rowOf = (i) => ({ name: S.items[i].name || `${LISTS.expenses.word} ${i + 1}`, line: "", href: S.href(i) });
  const acq = [], mnt = [];
  S.items.forEach((it, i) => (it && it.counts_as === "acquisition" ? acq : mnt).push(i));
  // The premium tax, at the end of Maintenance: its row where the page
  // holds it (a SPIA's), else the crumb to Premiums.
  const taxHere = (f.draws || []).includes("expenses.premium_tax");
  const tax = ctx.form && (taxHere ? ctx.form.fieldBox("expenses.premium_tax") : ctx.form.crumbRow && ctx.form.crumbRow("Premium tax", "premiums"));
  const acqList = acq.length ? listRows({ name: f.key + "/acquisition", items: acq.map(rowOf) }) : null;
  const mntList = listRows({ name: f.key + "/maintenance", items: mnt.map(rowOf), after: tax ? [tax] : [], addLabel: "Add expense", onAdd: add });
  mntList.querySelector(".addrow")?.setAttribute("data-add-item", f.key);
  summaries(f, S.items, ctx, [...acq.map((i, at) => ({ list: acqList, at, i })), ...mnt.map((i, at) => ({ list: mntList, at, i }))]);
  return h("div", { class: "kcosts", "data-cost-list": f.key }, errorGroup(ctx), acqList ? listGroup("Acquisition", acqList) : null, listGroup("Maintenance", mntList));
}

// commissionsPage is the Commissions page's widget.
function commissionsPage(f, value, onChange, ctx) {
  const S = listState(value, onChange, ctx, LISTS.commissions.section);
  if (S.n >= 0 && S.items[S.n]) return itemPage(f, S, ctx, LISTS.commissions);
  if (ctx.frameMenu) ctx.frameMenu(null);
  // A new commission is charged on premium, the list's blank (left out),
  // where the product takes it; else (a UL's, an IUL's) on premium up to
  // target: the schema's prefill_with.
  const add = () => {
    const it = { name: uniqueName(S.items, "Commission") };
    const on = newBase(f);
    if (on && on !== LISTS.commissions.blank) it.charged_on = on;
    S.items.push(it);
    S.emit(false);
    location.hash = S.href(S.items.length - 1);
  };
  const list = listRows({ name: f.key, addLabel: "Add commission", onAdd: add,
    items: S.items.map((it, i) => ({ name: it.name || `${LISTS.commissions.word} ${i + 1}`, line: "", href: S.href(i) })) });
  list.querySelector(".addrow")?.setAttribute("data-add-item", f.key);
  summaries(f, S.items, ctx, S.items.map((_, i) => ({ list, at: i, i })));
  return h("div", { class: "kcosts", "data-cost-list": f.key }, errorGroup(ctx), listGroup("Commissions", list));
}

// yesNoValues are a yes/no key's two values as the schema writes them (a
// yes/no, or a choice of two words: heaped and renewal, yes and no).
function yesNoValues(def, yes, no) {
  if (def.kind !== "choice") return [true, false];
  const opts = (def.options || []).map((o) => (typeof o === "string" ? o : o.value));
  const pick = (words) => words.find((w) => opts.includes(w));
  return [pick([yes, "yes", "true"]) ?? yes, pick([no, "no", "false"]) ?? no];
}

// itemPage is one item's sub-page.
function itemPage(f, S, ctx, L) {
  const n = S.n;
  const it = S.items[n];
  const commission = L === LISTS.commissions;
  itemMenu({ ctx, items: S.items, n, noun: L.noun, emit: S.emit, href: S.href, back: S.href() });
  const words = readback();
  words.dataset.readback = L.noun;
  let timer = 0, asked = 0;
  // Only the last request's answer is drawn: an earlier one that comes
  // back later (the item changed meanwhile) is dropped.
  const describe = () => { const me = ++asked; describeItem(ctx, f.key, it, n, (r) => {
    if (me !== asked) return;
    fill(words, r.text || "The " + L.noun + " reads back here once it is complete.", ...(r.errors || []).map((e) => h("div", { class: "errtext", "data-readback-err": e.key || "", text: e.message })));
    words.classList.toggle("pending", !r.text);
  }); };
  const place = f.key + "[" + n + "].";
  // Counts as: Acquisition first, blank Maintenance (the loader's blank).
  // Charged on: blank is the list's blank base (premium, per policy).
  const schema = (f.item || []).map((x) => (x.key === "counts_as" ? { ...x, default: x.default || "maintenance",
    choices: x.choices ? [...x.choices].sort((a, b) => (a.id === "acquisition" ? -1 : b.id === "acquisition" ? 1 : 0)) : x.choices }
    : x.key === "charged_on" && (x.options || []).includes(L.blank) ? { ...x, default: x.default || L.blank } : x));
  const K = itemKit(schema, it, { ...ctx, itemPlace: place, sensIndex: n, sensItem: f.key + "[" + n + "]" }, (again) => { S.emit(again); clearTimeout(timer); timer = setTimeout(describe, 150); });
  const acquisition = !commission && it.counts_as === "acquisition";
  const unit = unitOf(it.charged_on || L.blank, acquisition);
  // Rate: one rate (the standard field, By policy year in its menu), or a
  // rate by policy year from the item's From year (the standard field on
  // its list, its Table the key's table page; One rate in its menu).
  const byYearKey = place + "rate_by_policy_year";
  const toByYear = () => {
    const x = one(it.rate);
    delete it.rate;
    it.rate_by_policy_year = flat(given(x) ? [x] : []);
    S.emit(false);
    if (tablePages.href) location.hash = tablePages.href(byYearKey);
    else S.emit(true);
  };
  const toOne = () => {
    const xs = one(it.rate_by_policy_year);
    delete it.rate_by_policy_year;
    if (Array.isArray(xs) && xs.length) it.rate = flat(xs[0]);
    S.emit(true);
  };
  let rate;
  const byDef = K.def("rate_by_policy_year");
  const ed = editor("varied");
  if (K.given("rate_by_policy_year") && byDef && ed) {
    rate = h("div", { class: "krowset", "data-row": "rate_by_policy_year" },
      ed({ ...byDef, name: "Rate", unit, moreSources: [{ label: "One rate", small: "the same in every policy year", run: toOne }] }, it.rate_by_policy_year,
        (v) => K.set("rate_by_policy_year", v && v.length ? v : flat([]), false), { ...ctx, name: "Rate", tableKey: byYearKey, sensitivity: K.sensOf("rate_by_policy_year") }));
  } else {
    rate = K.rows(["rate"], { rate: { label: "Rate", unit, placeholder: "0", more: byDef ? [{ label: LIST_WORDS.policyYear, small: "a rate for each policy year", run: toByYear }] : undefined } });
  }
  // Treatment (a commission's, EC2a's keys): drawn once the schema has
  // them.
  const treatment = [];
  const heapedDef = commission && K.def("heaped");
  if (heapedDef) {
    const [yes, no] = yesNoValues(heapedDef, "heaped", "renewal");
    const OPTS = [["default", "Default — heaped in policy year 1"], ["heaped", "Heaped"], ["renewal", "Renewal"]];
    const cur = (v) => (v === yes ? "heaped" : v === no ? "renewal" : "default");
    const bs = K.base;
    const st = bs ? K.sensOf("heaped", (OPTS.find((o) => o[0] === cur(bs.heaped)) || [])[1]) : null;
    treatment.push(row("Heaped or renewal", dropdown("Heaped or renewal", OPTS, cur(it.heaped), (v) => K.set("heaped", v === "heaped" ? yes : v === "renewal" ? no : null, false), { sensitivity: st }),
      { key: "heaped", note: "Heaped counts as acquisition in IFRS 17" }));
  }
  const backDef = commission && K.def("charged_back");
  if (backDef && ctx.form && ctx.form.featureOn && ctx.form.featureOn("chargebacks")) {
    const [, no] = yesNoValues(backDef, "yes", "no");
    const YN = [["yes", "Yes"], ["no", "No"]];
    const cur = (v) => (v === no ? "no" : "yes");
    const bs = K.base;
    const st = bs ? K.sensOf("charged_back", cur(bs.charged_back) === "no" ? "No" : "Yes") : null;
    treatment.push(row("Charged back", segmented("Charged back", YN, cur(it.charged_back), (v) => K.set("charged_back", v === "no" ? no : null, false), { sensitivity: st }), { key: "charged_back" }));
  }
  const groups = [
    kgroup("", ...K.rows(commission ? ["name"] : ["name", "counts_as"], {
      name: { note: "Its own column in the outputs", onText: () => ctx.retitle && ctx.retitle() } }), errorRow(ctx)),
    kgroup("Amount", ...K.rows(["charged_on"], { charged_on: { dropdown: true } }), rate,
      ...(commission ? [] : K.rows(["inflation"], { inflation: { unit: "rate / yr", unitTab: "rate / yr", blank: "none" } }))),
    acquisition ? null : kgroup("When", ...K.rows(["from_policy_year", "to_policy_year"], {
      from_policy_year: { unit: "year", unitTab: "year", blank: "from issue" }, to_policy_year: { unit: "year", unitTab: "year", blank: "for life" } })),
    treatment.length ? kgroup("Treatment", ...treatment) : null,
    kgroup("Read-back", words),
  ];
  setTimeout(describe, 0);
  const page = h("div", { class: "kcostitem", "data-cost-item": it.name || "", "data-list": f.key }, groups.filter(Boolean));
  // Keys the item holds that its page does not draw (an acquisition
  // expense's From and To are kept, not shown).
  const drawn = new Set([...page.querySelectorAll("[data-row]")].map((r) => r.dataset.row));
  for (const k of ["rate", "rate_by_policy_year", "from_policy_year", "to_policy_year", "heaped", "charged_back"]) drawn.add(k);
  const also = alsoSet({ value: it, drawn, schema: f.item || [], advanced: ctx.advanced, product: ctx.product });
  if (also) page.lastElementChild.before(kgroup("Also set in the file", h("div", { class: "row" }, also)));
  return page;
}

registerEditor("expense_items", expensesPage);
registerEditor("commission_items", commissionsPage);
