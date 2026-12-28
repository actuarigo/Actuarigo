// indexstrategies.js: Index strategies and the Fixed account on the FIA
// and IUL product pages (UI01_3b), on the kit (SPEC_UI_v2 §4).
//
// Index strategies (#/product/<line>/strategies, the layout's
// widgetIndexStrategies, a groups widget): the strategies other than the
// fixed ones as list rows (the name; method · index · term · the current
// rate · Held / Solved), each with a sub-page (strategies/<n>, n its place
// in the list), Add strategy; the new premium allocation by strategy as an
// inline grid (the fixed account included; shares not adding to 1 a row
// validation); an IUL's account value bonus by policy year; how the
// in-force file holds the strategy balances (File columns); the
// read-back. A strategy's sub-page: its name; Crediting
// method (method, index, term); the rows its method takes (cap, monthly
// cap, participation, spread, trigger, specified credit); floor and
// multiplier; At renewal (Held, or the part solved, its guarantee, limit
// and option budget) and Option pricing; its balance (balanceRow: a
// source field on In-force whose pick maps the strategy's amount column,
// UI01_6a); its read-back. Remove
// is in the frame's ⋯ menu.
//
// Fixed account (#/product/<line>/fixed, widgetFixedAccount, the list's
// second view, under a switch its page draws: editors["switch:fixed_account"]):
// the method: fixed strategy's balance (balanceRow), declared rate by policy
// year, floor and ceiling, its share of the new premium allocation and its
// read-back; several fixed strategies are a list, a sub-page each
// (fixed/<n>).
//
// Every control writes its key on change; the page's Save writes the file.
// A change of method drops the keys the new method does not take (kept for
// the session, so going back restores them: the schema's
// strategy_method_keys, assumptions.FIAMethodKeys). The words are the
// loader's (POST /api/describe, internal/gui/indexstrategies.go), asked
// again after each change.

import { itemsMoved } from "./mistyped.js";
import { liveName } from "./dom.js";
import { losePick, tookAway, lostAway, NOT_TAKEN } from "./picker.js";
import { h, button, fill, modal, clone, num, decimalText, pctText, segmented, sumsTo, tenorWords } from "./ui.js";
import { registerEditor, editor, one, flat, keptRules } from "./form.js";
import { sourceField, sheet, listRows, krows, kgroup, row, mutedRow, numRow, dropdown, tablePart } from "./kit.js";
import { unmappedBlank } from "./inforcemap.js";
import { leafRow, itemKit } from "./itempage.js";
import { api } from "./api.js";

// balanceRow is a strategy's balance at the valuation date, each policy's
// own (UI01_6a): with one amount column per strategy (or none yet), a
// source field on In-force whose pick maps the strategy's column (the
// product page's link, ctx.inforce mapStrategy); with pairs of columns
// or one column, how the file holds them, its chevron the File columns.
// Drawn again after each read of the file.
function balanceRow(ctx, label, name) {
  const link = ctx.inforce && ctx.inforce.strategyBalance ? ctx.inforce : null;
  if (!link) return mutedRow(label, "From the in-force file", null);
  const host = h("div", { class: "krowhost", "data-balance-row": name || "" });
  const draw = () => {
    const b = link.strategyBalance(name);
    if (!b.form || b.form === "columns") {
      const cols = (link.columns() || []).map((c) => ({ value: c, label: c }));
      const el = sourceField({ name: label, mode: "inforce", value: b.column || "", blankMeaning: b.column ? undefined : unmappedBlank(ctx, "strategy_values"), unit: "$", sources: ["inforce"], columns: cols,
        more: [{ label: "File columns…", small: "how the file holds the strategies", run: () => link.fileColumns() }],
        onSource: (kind, c) => { if (kind === "inforce" && c) link.mapStrategy(name, c); } });
      el.dataset.inforceKey = "strategy_values";
      el.dataset.mapped = b.column || "";
      host.replaceChildren(row(label, el, { key: "balance", note: b.column ? "" : "nothing points at a column yet" }));
      return;
    }
    host.replaceChildren(h("a", { class: "row", href: "#", "data-row": "balance", onclick: (e) => { e.preventDefault(); link.fileColumns(); } },
      h("div", { class: "lbl" }, h("span", { text: label }), h("small", { text: "In the file as " + b.text })), h("span", { class: "val", text: "File columns" }), h("span", { class: "chev", text: "›" })));
  };
  draw();
  if (link.listen) link.listen(draw, () => host.isConnected);
  return host;
}

// balancesRow is Index strategies' Balances row: how the in-force file
// holds the strategies' balances, its chevron the File columns.
function balancesRow(ctx) {
  const link = ctx.inforce && ctx.inforce.strategyBalance ? ctx.inforce : null;
  if (!link) return mutedRow("Strategy balances by policy", "From the in-force file", null);
  const host = h("div", { class: "krowhost" });
  const draw = () => {
    const row = link.row();
    const how = !row || !row.form ? "nothing points at a column yet" : row.form === "columns" ? "one amount column per strategy" : row.form === "pairs" ? "description and amount pairs" : "one column, | between strategies";
    host.replaceChildren(h("a", { class: "row", href: "#", id: "strategy-balances", onclick: (e) => { e.preventDefault(); link.fileColumns(); } },
      h("div", { class: "lbl" }, h("span", { text: "Strategy balances by policy" }), h("small", { text: how })), h("span", { class: "val", text: "File columns" }), h("span", { class: "chev", text: "›" })));
  };
  draw();
  if (link.listen) link.listen(draw, () => host.isConnected);
  return host;
}

// METHODS are the methods as the Method dropdown names them.
const METHODS = [["cap", "Cap"], ["participation", "Participation"], ["spread", "Spread"], ["trigger", "Trigger"],
  ["monthly_sum", "Monthly sum"], ["specified", "Specified credit"], ["fixed", "Fixed (declared rate)"]];
const methodWord = (m) => (METHODS.find((x) => x[0] === m) || [m, m || "No method"])[1];
const FORMULA = ["cap", "participation", "spread"];
// NOT_SOLVED: the methods the loader takes no renewal block for, and why
// (assumptions fiaMethodKeys: renewal is the formula methods' only).
const NOT_SOLVED = {
  trigger: "A trigger strategy's rate is held: the engine solves only cap, participation and spread strategies.",
  monthly_sum: "A monthly sum strategy's monthly cap is held: the engine solves only cap, participation and spread strategies.",
};
// The part each method's in-force current rate replaces, and its key.
const CURRENT = { cap: ["cap", "cap_by_policy_year"], participation: ["participation", "participation"], spread: ["spread", "spread"],
  trigger: ["trigger rate", "trigger_rate_by_policy_year"], monthly_sum: ["monthly cap", "monthly_cap_by_policy_year"], specified: ["credit", "credit_by_policy_year"] };
const PART_LABEL = { cap: "Cap", participation: "Participation", spread: "Spread" };

// prefixOf is the product's block prefix.
const prefixOf = (product) => (product === "iul" ? "indexed_universal_life." : "fixed_indexed_annuity.");

// Keys a change of method put aside, by document and strategy, kept until
// the page is left. A strategy is known by its name, never its place in
// the list: removing one drops what it put aside (dropStrategyStash), so
// the strategy moving into its place never takes it; a rename carries it.
const stash = new Map();

// strategyStashKey is the stash key of the strategy named name in the
// document at docPath.
const strategyStashKey = (docPath, name) => (docPath || "") + "|strategy:" + (name || "");

// dropStrategyStash forgets what the strategy named name put aside.
function dropStrategyStash(docPath, name) {
  const sk = strategyStashKey(docPath, name);
  for (const k of [...stash.keys()]) if (k === sk || k.startsWith(sk + "|")) stash.delete(k);
}

// moveStrategyStash carries what a strategy put aside to its new name.
function moveStrategyStash(docPath, from, to) {
  if (from === to) return;
  dropStrategyStash(docPath, to);
  const sk = strategyStashKey(docPath, from), nk = strategyStashKey(docPath, to);
  for (const k of [...stash.keys()]) if (k === sk || k.startsWith(sk + "|")) { stash.set(nk + k.slice(sk.length), stash.get(k)); stash.delete(k); }
}

// ---- reading values ------------------------------------------------------

// plainOf is a Varying value's single value (undefined when it varies or
// is not given).
const plainOf = (v) => (v === null || v === undefined ? undefined : Array.isArray(v) && v.length && v[0] && typeof v[0] === "object" && "when" in v[0] ? one(v) : v);
const given = (it, k) => it[k] !== undefined && it[k] !== null;
// firstOf is a schedule's or a rate's first value, for the list row.
function firstOf(it, k) {
  const v = plainOf(it[k]);
  if (Array.isArray(v)) return v.length ? v[0] : undefined;
  return typeof v === "number" ? v : undefined;
}
const shown = (x) => (x === undefined || x === null || x === "" ? "" : decimalText(x));

// indexName is a strategy's index as named: a column of the index
// scenarios, or how the file gives it otherwise.
function indexName(it) {
  const x = it.index;
  if (x === undefined || x === null || x === "") return "";
  if (typeof x === "string") return x;
  if (x.fixed_growth !== undefined) return "fixed growth " + shown(x.fixed_growth);
  if (x.specified_by_policy_year !== undefined) return "specified returns";
  return String(x.name ?? x.scenario ?? "");
}
const isFixed = (it) => it && it.method === "fixed";
const solvedOf = (it) => plainOf(it["renewal.solve"]) || "";

// lineOf is a strategy's list row line: method · index · term · its
// current rate · Held / Solved.
function lineOf(it) {
  const parts = [methodWord(it.method)];
  const ix = indexName(it);
  if (ix && it.method !== "specified") parts.push(ix);
  // The term, or its blank, 12 months.
  const term = given(it, "term_months") ? plainOf(it.term_months) : 12;
  if (typeof term === "number" && term) parts.push(`${term} months`);
  const cur = CURRENT[it.method];
  if (creditsBudget(it)) parts.push("credit the option budget");
  else if (cur) {
    const x = firstOf(it, cur[1]);
    if (x !== undefined) parts.push(`${cur[0]} ${shown(x)}`);
  }
  if (FORMULA.includes(it.method) || NOT_SOLVED[it.method]) parts.push(solvedOf(it) ? "Solved" : "Held");
  return parts.join(" · ");
}

// uniqueName is name, or name_2, name_3, … when the list has it.
function uniqueName(items, name) {
  const taken = new Set(items.map((x) => x.name));
  if (!taken.has(name)) return name;
  for (let i = 2; ; i++) if (!taken.has(`${name}_${i}`)) return `${name}_${i}`;
}

// ---- the editor's shared state --------------------------------------------

// setup is what both views share for one draw: the items (a copy), the
// field's item schema, writing, and the words.
function setup(f, value, onChange, ctx) {
  const items = Array.isArray(value) ? clone(value) : [];
  const prefix = prefixOf(ctx.product);
  const allocKey = prefix + "default_premium_allocation";
  const form = ctx.form;
  const defOf = (key, over = {}) => ({ ...((f.item || []).find((g) => g.key === key) || { key, name: key, kind: "v_number" }), ...over });
  const href = (sec, n) => (ctx.subHref ? ctx.subHref(sec, n === undefined ? "" : String(n)) : "#");
  // emit writes the list; again draws the page again (a row shown or
  // gone with the change).
  // onEmit's functions run after each change the page does not draw again
  // for (a row following another row's value: the growth row, OB2).
  const followers = [];
  const onEmit = (fn) => followers.push(fn);
  const emit = (again) => {
    onChange(clone(items));
    if (again && form && form.redraw) form.redraw();
    else { describeSoon(); for (const fn of followers) fn(); }
  };
  // The allocation: one share by strategy name ({} while blank), or
  // undefined while it varies by policy.
  const allocValue = () => (form ? form.values()[allocKey] : undefined);
  const alloc = () => {
    const v = allocValue();
    if (v === null || v === undefined) return {};
    const x = plainOf(v);
    if (x === null || x === undefined) return one(v) === null ? {} : undefined; // the key there, blank
    return typeof x === "object" && !Array.isArray(x) ? { ...x } : undefined;
  };
  const setAlloc = (m) => {
    if (!form) return;
    const clean = Object.fromEntries(Object.entries(m).filter(([, x]) => x !== null && x !== undefined && x !== ""));
    form.setValue(allocKey, Object.keys(clean).length ? flat(clean) : null, false);
  };
  // rename moves a strategy's share in the allocation to its new name.
  const rename = (from, to) => {
    const m = alloc();
    if (!m || !(from in m) || from === to) return;
    const next = {};
    for (const [k, x] of Object.entries(m)) next[k === from ? to : k] = x;
    setAlloc(next);
  };
  // The words: each strategy's read-back, summary and errors (the
  // loader's), filled into the elements registered by place.
  let timer = null;
  const wordEls = [];
  const describeSoon = () => { clearTimeout(timer); timer = setTimeout(describe, 120); };
  async function describe() {
    if (!wordEls.length) return;
    const r = await api.describe(ctx.product || "fia", f.key, items).catch(() => null);
    if (!r) return;
    const words = (r.items || []).map((d) => ({ text: d.text || "", errors: (d.errors || []).map((e) => e.message) }));
    for (const w of wordEls) if (w.el.isConnected) w.fill(words);
  }
  const words = (fillFn) => { const el = h("div", { class: "readback", "data-readback": "" }); wordEls.push({ el, fill: (ws) => fillFn(el, ws) }); setTimeout(describe, 0); return el; };
  // sens is a row's state on a sensitivity's page (itempage.js itemKit's:
  // Base while it is the product's strategy's of the same name); null on a
  // product's, or for a strategy the sensitivity adds. words: a choice's as
  // the product has it. base is the product's strategy, {} with none.
  const kits = new Map();
  const kitOf = (it) => {
    if (!kits.has(it)) kits.set(it, itemKit(f.item || [], it, { ...ctx, sensItem: `${f.key}[${items.indexOf(it)}]` }, emit));
    return kits.get(it);
  };
  const base = (it) => kitOf(it).base || {};
  const sens = (it, k, words) => kitOf(it).sensOf(k, words);
  // sensPart is the state of a row that is not one key of the strategy: a
  // part of its index, or a choice several keys make (also: its name, and the
  // keys it takes, for the question Base asks). set puts x back.
  const sensPart = (it, k, bx, x, set, words, also) => (kitOf(it).base ? ctx.sensPart(`${f.key}[${items.indexOf(it)}].${k}`, bx, x, set, words, also) : null);
  // back puts the keys taken (which(k)) back as the product's strategy has them.
  const back = (it, which) => {
    const b = base(it);
    for (const k of new Set([...Object.keys(it), ...Object.keys(b)])) if (which(k)) { if (b[k] === undefined) delete it[k]; else it[k] = clone(b[k]); }
  };
  return { items, base, sens, sensPart, back, prefix, allocKey, form, defOf, href, emit, onEmit, alloc, setAlloc, rename, words, fieldKey: f.key };
}

// ---- schedules and rates of a strategy -----------------------------------

// gridRow is a schedule by policy year (a Varying list) as the standard
// source field (UI03): Default, Value (one rate for every year), By policy
// year (the grid under the field), In-force, Table, Varies by… (varies.js
// variedInput); opt.kind gives the field's kind where the schema's is
// not a list (a fixed strategy's declared rate).
function gridRow(S, ctx, it, key, label, column, opt = {}) {
  const def = S.defOf(key, { name: label, column, vec_start: 1, vec_label: "policy year" });
  if (!/vector/.test(def.kind)) def.kind = "v_vector";
  const set = (v) => {
    const x = one(v);
    if (v === null || (Array.isArray(x) && !x.length)) delete it[key];
    else it[key] = v;
    S.emit(false);
  };
  const ed = editor("varied");
  const rules = given(it, key) ? it[key] : null;
  // Its table page names it by its place: the strategy's in the list (TB3).
  const at = S.items.indexOf(it);
  const el = h("div", { class: "krowset" + (opt.sub ? " subset" : ""), "data-row": key }, ed(def, rules, set, { ...ctx, name: label, sub: !!opt.sub, sensitivity: S.sens(it, key), tableKey: at >= 0 ? `${S.fieldKey}[${at}].${key}` : "" }));
  if (opt.sub) el.querySelectorAll(".row").forEach((r) => r.classList.add("sub"));
  return el;
}

// placeIn is a strategy's key as its table page names it: by the
// strategy's place in the list.
const placeIn = (S, it, key) => (S.items.includes(it) ? `${S.fieldKey}[${S.items.indexOf(it)}].${key}` : "");

// variedRow is a number the loader can vary by policy (a v_number): the
// varied input (varies.js variedInput), or a typed number while no
// varied editor is registered.
function variedRow(S, ctx, it, key, label, opt = {}) {
  const def = S.defOf(key, { name: label, unit: opt.unit || "", kind: "v_number", share: !!opt.share });
  const set = (v) => {
    const k = keptRules(v);
    if (k === null) delete it[key];
    else it[key] = k;
    S.emit(false);
  };
  const ed = editor("varied");
  if (!ed) return numRow(label, plainOf(it[key]), (x) => set(flat(x)), { ...opt, key, sensitivity: S.sens(it, key) });
  const el = h("div", { class: "krowset" + (opt.sub ? " subset" : ""), "data-row": key }, ed(def, given(it, key) ? it[key] : null, set, { ...ctx, ...tablePart(placeIn(S, it, key)), name: label, sensitivity: S.sens(it, key) }));
  if (opt.sub) el.querySelectorAll(".row").forEach((r) => r.classList.add("sub"));
  return el;
}

// eitherRow is a part given as one rate (scalar, a v_number) or by policy
// year (vector): the one in use, and the link to the other form.
function eitherRow(S, ctx, it, scalar, vector, label, opt = {}) {
  const byYear = given(it, vector);
  const swap = button(byYear ? "One rate for every year" : "By policy year", () => {
    if (byYear) {
      const x = firstOf(it, vector);
      delete it[vector];
      if (x !== undefined) it[scalar] = flat(x);
    } else {
      const x = plainOf(it[scalar]);
      delete it[scalar];
      it[vector] = flat(typeof x === "number" ? [x] : []);
    }
    S.emit(true);
  }, "link", { "data-swap": scalar });
  const main = byYear ? gridRow(S, ctx, it, vector, label + ", by policy year", label, opt) : variedRow(S, ctx, it, scalar, label, opt);
  return [main, h("div", { class: "row sub" }, h("div", { class: "lbl" }, swap))];
}

// tenorPick is a tenor of the interest rate scenarios, as a dropdown of
// the tenors in words (ui.js tenorWords; the column name is saved).
const tenorPick = (ctx, label, value, onPick) => {
  const tenors = (ctx.choices && ctx.choices.tenors) || [];
  return dropdown(label, tenors.map((t) => [t, tenorWords(t)]), value, onPick);
};

// earnedRows are an earned rate less a target spread (b: {earned_rate,
// target_spread}, put(b) after a change, redraw for a change of rows):
// the asset pool's earned rate, net (portfolio) or gross ({income:
// gross}), or a tenor of the interest rate scenarios; then the spread.
function earnedRows(S, ctx, b, put, opt = {}) {
  const er = b.earned_rate;
  const kind = er === "portfolio" || (er && typeof er === "object" && er.income === "net") ? "net"
    : er && typeof er === "object" && er.income === "gross" ? "gross" : "tenor";
  const rows = [row("Earned rate", segmented(opt.label || "Earned rate", [["net", "Portfolio, net"], ["gross", "Portfolio, gross"], ["tenor", "Scenario rate"]], kind, (v) => {
    b.earned_rate = v === "net" ? "portfolio" : v === "gross" ? { income: "gross" } : {};
    put(b, true);
  }), { sub: opt.sub, key: opt.key ? opt.key + ".earned_rate" : null })];
  if (kind === "tenor") {
    const x = er && typeof er === "object" ? er : {};
    rows.push(row("Tenor", tenorPick(ctx, "Earned rate tenor", x.tenor, (v) => { b.earned_rate = { ...x, tenor: v }; put(b, true); }), { sub: opt.sub, note: x.tenor ? "" : "Blank: an earned rate of 0" }));
  }
  rows.push(numRow("Target spread", b.target_spread, (x) => { if (x === null) delete b.target_spread; else b.target_spread = x; put(b); },
    { sub: opt.sub, unit: "rate / year", placeholder: "0", key: opt.key ? opt.key + ".target_spread" : null }));
  return rows;
}

// rateRows are a tenor of the interest rate scenarios, scaled, plus a
// spread (r: {tenor, scalar, spread}, put(again) after a change, again
// when the rows change). A tenor not chosen is the rate's blank, 0.
// opt.perPolicy: the scale and spread are the standard field (leafRow: a
// block's numbers the loader reads per policy, a fixed strategy's
// declared rate).
const rateRows = (ctx, r, put, opt = {}) => {
  const part = (k, label, unit, blank) => {
    const set = (x) => { if (x === null) delete r[k]; else r[k] = x; put(); };
    return opt.perPolicy ? leafRow({ ...ctx, ...tablePart(opt.place ? opt.place + "." + k : "") }, "declared_rate_by_policy_year." + k, label, r[k], set, { sub: opt.sub, unit, blank })
      : numRow(label, r[k], set, { sub: opt.sub, unit, placeholder: blank });
  };
  return [row(opt.label || "Scenario tenor", tenorPick(ctx, opt.label ? opt.label + " tenor" : "Scenario tenor", r.tenor, (v) => { r.tenor = v; put(true); }), { sub: opt.sub, key: opt.key || null, note: r.tenor ? "" : "Blank: a rate of 0" }),
    part("scalar", "Scale", "×", "1"), part("spread", "Spread", "rate", "0")];
};

// tenorMonths is a tenor label's months (5y 60, 3m 3), or 0 for a column
// name that is not one.
const tenorMonths = (t) => { const m = /^([1-9][0-9]*)([ym])$/.exec(String(t ?? "").trim()); return m ? Number(m[1]) * (m[2] === "y" ? 12 : 1) : 0; };

// growthText is the rate a strategy crediting its option budget grows the
// budget at over a term of months (OB2, projection/renewal.go
// budgetGrowth): the scenario rate for a tenor of the term's length, read
// between the file's columns (tenors, the projection's interest rate
// scenarios) where it has none of that length and at the nearest outside
// them; no growth without interest rate scenarios.
function growthText(tenors, months) {
  const cols = (tenors || []).map((t) => tenorMonths(t)).filter((m) => m > 0).sort((a, b) => a - b);
  if (!cols.length) return "No growth: the projection has no interest rate scenarios";
  if (!(months > 0)) return "The scenario rate for each policy's term, its length";
  const adj = (m) => (m % 12 === 0 ? `${m / 12} year` : `${m} month`);
  if (cols.includes(months)) return `The ${adj(months)} scenario rate, the term's length`;
  if (months < cols[0] || months > cols[cols.length - 1]) return `The ${adj(months < cols[0] ? cols[0] : cols[cols.length - 1])} scenario rate, the nearest to the term's length`;
  const hi = cols.findIndex((m) => m > months);
  return `The ${adj(months)} scenario rate, between the ${adj(cols[hi - 1])} and ${adj(cols[hi])} columns`;
}

// growthRow is a strategy crediting its option budget's read-only row
// under Crediting term: the rate its budget grows at (growthText), in the
// muted style of a value set elsewhere, following the term as it is
// edited (S.onEmit). A blank term is its blank, 12 months.
function growthRow(S, ctx, it) {
  const months = () => { const x = plainOf(it.term_months); return x === undefined ? 12 : typeof x === "number" ? x : NaN; };
  const text = () => growthText((ctx.choices && ctx.choices.tenors) || [], months());
  const el = mutedRow("Credit grows over the term at", text(), null);
  el.dataset.growth = "";
  const val = el.querySelector(".val");
  S.onEmit(() => { if (val.isConnected) val.textContent = text(); });
  return el;
}

// ---- the method's rows -------------------------------------------------------

// changeMethod sets a strategy's method: the keys the new one does not
// take put aside, those it takes put back (methodKeys, the schema's).
function changeMethod(S, ctx, it, m) {
  const keys = ((ctx.schema && ctx.schema.strategy_method_keys) || {})[m];
  const sk = strategyStashKey(ctx.docPath, it.name);
  const kept = stash.get(sk) || {};
  stash.set(sk, kept);
  const from = it.method;
  it.method = m;
  if (keys) {
    // A renewal is put aside by what it means, never crossing to or from a
    // specified strategy: there it is the budget the strategy credits,
    // elsewhere what a renewal solves.
    const meaning = (x) => (x === "specified" ? "budget" : "solve");
    const renewalKept = (x) => {
      const rk = sk + "|renewal:" + meaning(x);
      if (!stash.has(rk)) stash.set(rk, {});
      return stash.get(rk);
    };
    const isRenewal = (k) => k.startsWith("renewal.");
    const takes = (k) => k === "name" || k === "method" || keys.includes(k);
    const aside = renewalKept(from);
    for (const k of Object.keys(it)) {
      if (isRenewal(k)) { aside[k] = it[k]; delete it[k]; }
      else if (!takes(k)) { kept[k] = it[k]; delete it[k]; }
    }
    for (const [k, v] of Object.entries(kept)) if (takes(k) && !given(it, k)) { it[k] = v; delete kept[k]; }
    if (keys.includes("renewal")) {
      const back = renewalKept(m);
      for (const [k, v] of Object.entries(back)) { it[k] = v; delete back[k]; }
    }
  }
}

// methodGroups are a strategy's sub-page groups after its name.
function methodGroups(S, ctx, it, i) {
  const m = it.method;
  const out = [];
  // The index: a column of the index scenarios (with a dividend yield
  // for a total-return index), or a fixed growth rate a year; how its
  // return is measured (the formula methods).
  const FIXED_GROWTH = "__fixed_growth";
  const indexRows = () => {
    const indices = (ctx.choices && ctx.choices.indices) || [];
    const x = it.index;
    const obj = x && typeof x === "object" ? x : null;
    const growth = !!obj && obj.fixed_growth !== undefined;
    const specified = !!obj && obj.specified_by_policy_year !== undefined;
    const name = indexName(it);
    // writeIndex keeps a mapping only while it says more than the name.
    const writeIndex = (y) => {
      const keys = Object.keys(y).filter((k) => y[k] !== undefined && y[k] !== null);
      // (The product's index in another spelling, {scenario: SP500}, is kept
      // as the product writes it.)
      const say = (z) => JSON.stringify([z.name ?? z.scenario ?? "", z.measure || "point_to_point", z.dividend_yield ?? null, z.fixed_growth ?? null, z.specified_by_policy_year ?? null]);
      const b = S.base(it).index;
      if (b && say(typeof b === "object" ? b : { name: b }) === say(y)) { it.index = clone(b); return; }
      it.index = keys.length === 1 && keys[0] === "name" ? y.name : Object.fromEntries(keys.map((k) => [k, y[k]]));
    };
    // (Read as it is now: a pick can land after another index was chosen.)
    const now = () => (it.index && typeof it.index === "object" ? it.index : null);
    const grows = () => now()?.fixed_growth !== undefined;
    const named = () => { const o = now(); return o && !grows() && o.specified_by_policy_year === undefined ? { ...o, name: o.name ?? o.scenario, scenario: undefined } : { name: typeof it.index === "string" ? it.index : undefined }; };
    const sel = dropdown("Index", [...indices.map((v) => [v, v]), [FIXED_GROWTH, "A fixed growth rate"]], growth ? FIXED_GROWTH : specified ? "" : name, (v) => {
      tookAway(it, v === FIXED_GROWTH ? "dividend_yield" : "fixed_growth");
      if (v === FIXED_GROWTH) writeIndex({ fixed_growth: 0, measure: obj ? obj.measure : undefined });
      else writeIndex({ ...(growth || specified ? { measure: obj.measure } : named()), name: v });
      S.emit(true);
    }, { sensitivity: S.sensPart(it, "index.name", indexName(S.base(it)), name, () => { S.back(it, (k) => k === "index"); S.emit(true); }, indexName(S.base(it)) || "none", { name: "Index", takes: (k) => k === "index" }) });
    // On a sensitivity: a part of the index is the product's while its index
    // has it.
    const bIndex = S.base(it).index && typeof S.base(it).index === "object" ? S.base(it).index : {};
    const part = (k, x, set, words) => S.sensPart(it, "index." + k, bIndex[k] ?? null, x ?? null, set, words);
    const blankNote = !name && !growth ? "Blank: an index that never moves" : "";
    const rows = [row("Index", sel, { key: "index", note: specified ? `Set in the file: ${name}` : !indices.length ? "The projection names no index scenarios" + (blankNote ? " · " + blankNote : "") : blankNote })];
    if (growth) rows.push(leafRow({ ...ctx, ...tablePart(placeIn(S, it, "index.fixed_growth")), sensitivity: part("fixed_growth", obj.fixed_growth, (g) => { writeIndex({ ...now(), fixed_growth: g ?? 0 }); S.emit(true); }) }, "index.fixed_growth", "Index growth rate", obj.fixed_growth, (g) => { if (!grows()) return losePick("Index growth rate", NOT_TAKEN); if (lostAway(it, "fixed_growth", "Index growth rate")) return; writeIndex({ ...now(), fixed_growth: g === null ? 0 : g }); S.emit(false); }, { sub: true, unit: "rate / year" }));
    if (!growth && !specified && name) {
      rows.push(leafRow({ ...ctx, ...tablePart(obj ? placeIn(S, it, "index.dividend_yield") : ""), sensitivity: part("dividend_yield", obj ? obj.dividend_yield : null, (d) => { writeIndex({ ...named(), dividend_yield: d ?? undefined }); S.emit(true); }) }, "index.dividend_yield", "Dividend yield", obj ? obj.dividend_yield : undefined, (d) => { if (grows()) return losePick("Dividend yield", NOT_TAKEN); if (lostAway(it, "dividend_yield", "Dividend yield")) return; writeIndex({ ...named(), dividend_yield: d === null || d === 0 ? undefined : d }); S.emit(false); },
        { sub: true, unit: "rate / year", blank: "0 (a price index)" }));
    }
    if (FORMULA.includes(m) && !specified) {
      const measure = (obj && obj.measure) || "point_to_point";
      const MEASURES = [["point_to_point", "Point to point"], ["monthly_average", "Monthly average"]];
      const bm = bIndex.measure || "point_to_point";
      const toMeasure = (v, again) => { writeIndex({ ...(grows() ? now() : named()), measure: v === "point_to_point" ? undefined : v }); S.emit(again); };
      rows.push(row("Index return", segmented("Index return", MEASURES, measure, (v) => toMeasure(v, false),
        { sensitivity: S.sensPart(it, "index.measure", bm, measure, () => toMeasure(bm, true), MEASURES.find(([k]) => k === bm)?.[1]) }), { key: "index.measure" }));
    }
    return rows;
  };
  out.push(kgroup("Crediting method",
    row("Method", dropdown("Method", METHODS, m, (v) => {
      changeMethod(S, ctx, it, v);
      S.emit(true);
      // A fixed strategy is the Fixed account's.
      if (v === "fixed") location.hash = S.href("fixed");
    }, { sensitivity: S.sensPart(it, "method", S.base(it).method, m, (v) => {
      changeMethod(S, ctx, it, v);
      // (What the other method did not take is the product's again.)
      S.back(it, (k) => k !== "name" && k !== "method" && !given(it, k));
      S.emit(true);
    }, methodWord(S.base(it).method)) }), { key: "method" }),
    m !== "specified" ? indexRows() : null,
    variedRow(S, ctx, it, "term_months", "Crediting term", { unit: "months" }),
    creditsBudget(it) ? growthRow(S, ctx, it) : null));
  if (m === "cap") out.push(kgroup("Cap", gridRow(S, ctx, it, "cap_by_policy_year", "Cap, by policy year", "Cap")));
  if (m === "monthly_sum") out.push(kgroup("Monthly cap", gridRow(S, ctx, it, "monthly_cap_by_policy_year", "Monthly cap, by policy year", "Monthly cap")));
  if (FORMULA.includes(m)) {
    // The cap is optional on participation and spread (a cap method's is
    // its own group).
    if (m !== "cap") {
      // (On a sensitivity a cap the product has keeps its row, with its Base.)
      const capped = given(it, "cap_by_policy_year") || given(S.base(it), "cap_by_policy_year");
      out.push(kgroup("Cap", capped ? gridRow(S, ctx, it, "cap_by_policy_year", "Cap, by policy year", "Cap")
        : h("div", { class: "row" }, h("div", { class: "lbl" }, h("span", { text: "No cap" })), button("Add a cap", () => { it.cap_by_policy_year = flat([]); S.emit(true); }, "link", { "data-add-cap": "" })),
      capped ? h("div", { class: "row sub" }, h("div", { class: "lbl" }, button("No cap", () => { delete it.cap_by_policy_year; S.emit(true); }, "link", { "data-no-cap": "" }))) : null));
    }
    out.push(kgroup("Participation", eitherRow(S, ctx, it, "participation", "participation_by_policy_year", "Participation rate", { unit: "×" })));
    if (m === "spread" || [it, S.base(it)].some((x) => given(x, "spread") || given(x, "spread_by_policy_year"))) {
      const applies = plainOf(it.spread_applies);
      const APPLIES = [["before_participation", "Before participation"], ["after_participation", "After participation"]];
      const bApplies = plainOf(S.base(it).spread_applies);
      out.push(kgroup("Spread", eitherRow(S, ctx, it, "spread", "spread_by_policy_year", "Spread", { unit: "rate" }),
        row("Spread applies", segmented("Spread applies", APPLIES, applies, (v) => { it.spread_applies = v; S.emit(false); },
          { sensitivity: S.sens(it, "spread_applies", APPLIES.find(([k]) => k === bApplies)?.[1] || "not set") }), { key: "spread_applies" })));
    } else {
      out.push(kgroup("Spread", h("div", { class: "row" }, h("div", { class: "lbl" }, h("span", { text: "No spread" })),
        button("Add a spread", () => { it.spread = flat(0); S.emit(true); }, "link", { "data-add-spread": "" }))));
    }
  }
  if (m === "trigger") {
    out.push(kgroup("Trigger", gridRow(S, ctx, it, "trigger_rate_by_policy_year", "Trigger rate, by policy year", "Trigger rate"),
      variedRow(S, ctx, it, "trigger_level", "Trigger level", { unit: "return" })));
  }
  if (m === "specified") out.push(kgroup("Specified credit", creditIsRow(S, it), creditsBudget(it) ? null : gridRow(S, ctx, it, "credit_by_policy_year", "Credit, by policy year", "Credit")));
  out.push(kgroup("Floor and multiplier",
    variedRow(S, ctx, it, "floor", "Index credit floor", { unit: "rate" }),
    gridRow(S, ctx, it, "credit_multiplier_by_policy_year", "Index credit multiplier, by policy year", "Multiplier")));
  if (m !== "specified") out.push(...renewalGroups(S, ctx, it));
  else if (creditsBudget(it)) out.push(kgroup("Option budget", budgetRows(S, ctx, it)));
  else out.push(kgroup("Option budget", gridRow(S, ctx, it, "option_budget_pct_by_policy_year", "Option budget, by policy year", "Share of account value")));
  return out;
}

// creditsBudget reports whether a specified strategy credits its option
// budget: it has a renewal, whose budget is its only key (assumptions
// FIAStrategy.CreditsBudget).
const creditsBudget = (it) => it.method === "specified" && Object.keys(it).some((k) => k.startsWith("renewal.") && given(it, k));

// creditIsRow is a specified strategy's Credit is: Specified (its credit
// by policy year) or The option budget (renewal.budget). Choosing the
// budget takes the credit by policy year out and gives the budget its
// first form, Specified; choosing Specified takes the renewal out.
function creditIsRow(S, it) {
  return row("Credit is", segmented("Credit is", [["specified", "Specified"], ["budget", "The option budget"]], creditsBudget(it) ? "budget" : "specified", (v) => {
    if (v === "budget") {
      delete it.credit_by_policy_year;
      // Blank (a budget of 0), unless the option budget is typed by policy
      // year, which it then credits.
      it["renewal.budget"] = flat(given(it, "option_budget_pct_by_policy_year") ? "specified" : {});
    } else {
      for (const k of Object.keys(it)) if (k.startsWith("renewal.")) delete it[k];
    }
    S.emit(true);
  }, { sensitivity: S.sensPart(it, "credit_is", creditsBudget(S.base(it)), creditsBudget(it),
    () => { S.back(it, (k) => k === "credit_by_policy_year" || k.startsWith("renewal.")); S.emit(true); }, creditsBudget(S.base(it)) ? "The option budget" : "Specified",
    { name: "Credit is", takes: (k) => k === "credit_by_policy_year" || k.startsWith("renewal.") }) }), { key: "renewal" });
}

// budgetOf is a renewal's option budget as the segmented control names
// it: specified, earned, rate; "" blank (a budget of 0); other (varies by
// policy, or a form it does not draw).
function budgetOf(it) {
  const v = it["renewal.budget"];
  if (!given(it, "renewal.budget")) return { kind: "" };
  const b = plainOf(v);
  if (b && typeof b === "object" && !Array.isArray(b) && !Object.keys(b).length) return { kind: "" };
  if (b === "specified") return { kind: "specified" };
  if (b && typeof b === "object" && b.earned_rate !== undefined) return { kind: "earned", b };
  if (b && typeof b === "object" && b.rate && typeof b.rate === "object") return { kind: "rate", b };
  return { kind: "other" };
}

// budgetRows are a renewal's option budget rows: Option budget is
// (Specified, Earned rate less spread, Scenario rate) and the rows under it.
function budgetRows(S, ctx, it) {
  const rows = [];
  const bud = budgetOf(it);
  const setBudget = (b) => { it["renewal.budget"] = flat(b); };
  if (bud.kind === "other") rows.push(mutedRow("Option budget is", "Set in the file", null));
  else {
    const BUDGETS = [["specified", "Specified"], ["earned", "Earned rate less spread"], ["rate", "Scenario rate"]];
    rows.push(row("Option budget is", segmented("Option budget is", BUDGETS, bud.kind, (v) => {
      if (v === "specified") setBudget("specified");
      if (v === "earned") setBudget({ earned_rate: {} });
      if (v === "rate") setBudget({ rate: {} });
      if (v !== "specified") delete it.option_budget_pct_by_policy_year;
      S.emit(true);
    }, { sensitivity: S.sens(it, "renewal.budget", BUDGETS.find(([k]) => k === budgetOf(S.base(it)).kind)?.[1] || "a budget of 0") }), { sub: true, key: "renewal.budget", note: bud.kind === "" ? "Blank: a budget of 0" : "" }));
  }
  if (bud.kind === "specified") rows.push(gridRow(S, ctx, it, "option_budget_pct_by_policy_year", "Option budget, by policy year", "Share of account value", { sub: true }));
  if (bud.kind === "earned") rows.push(...earnedRows(S, ctx, clone(bud.b), (b, again) => { setBudget(b); S.emit(!!again); }, { sub: true, key: "renewal.budget" }));
  if (bud.kind === "rate") {
    const b = clone(bud.b);
    rows.push(...rateRows(ctx, b.rate, (again) => { setBudget(b); S.emit(!!again); }, { sub: true, key: "renewal.budget.rate" }));
  }
  return rows;
}

// renewalGroups are At renewal and, while a part is solved, Option
// pricing.
function renewalGroups(S, ctx, it) {
  const m = it.method;
  const why = NOT_SOLVED[m];
  const solved = why ? "" : solvedOf(it);
  const parts = [m, ...["cap", "participation", "spread"].filter((p) => p !== m && (p === "cap" ? given(it, "cap_by_policy_year") : given(it, p) || given(it, p + "_by_policy_year")))]
    .filter((p) => PART_LABEL[p]);
  const options = [{ value: "", label: "None" }, ...(why ? ["cap"] : parts).map((p) => ({ value: p, label: PART_LABEL[p] }))].map((o) => ({ ...o, disabled: !!why && o.value !== "" }));
  const pick = segmented("Solved at renewal", options, solved, (v) => {
    if (!v) { for (const k of Object.keys(it)) if (k.startsWith("renewal.")) delete it[k]; }
    else {
      it["renewal.solve"] = v;
      // No budget filled in: blank, a budget of 0, unless the strategy
      // already has its option budget typed by policy year, which it reads.
      if (!given(it, "renewal.budget") && given(it, "option_budget_pct_by_policy_year")) it["renewal.budget"] = flat("specified");
    }
    S.emit(true);
  }, { sensitivity: S.sensPart(it, "renewal.solve", solvedOf(S.base(it)), solved, () => { S.back(it, (k) => k.startsWith("renewal.")); S.emit(true); }, PART_LABEL[solvedOf(S.base(it))] || "None",
    { name: "Solved at renewal", takes: (k) => k.startsWith("renewal.") }) });
  const rows = [row("Solved at renewal", pick, { key: "renewal.solve", note: why || "" })];
  if (!solved) {
    rows.push(gridRow(S, ctx, it, "option_budget_pct_by_policy_year", "Option budget, by policy year", "Share of account value", { sub: true }));
    return [kgroup("At renewal", rows)];
  }
  rows.push(variedRow(S, ctx, it, "renewal.guaranteed", "Guaranteed", { sub: true, unit: "rate" }));
  rows.push(variedRow(S, ctx, it, "renewal.limit", "Company limit", { sub: true, unit: "rate" }));
  rows.push(...budgetRows(S, ctx, it));
  // Option pricing.
  const tenors = (ctx.choices && ctx.choices.tenors) || [];
  const rf = it["renewal.pricing.risk_free"] && typeof it["renewal.pricing.risk_free"] === "object" ? it["renewal.pricing.risk_free"] : null;
  const typed = !!rf && rf.tenor === undefined;
  const RATE = "__rate";
  const rfRows = [row("Risk-free rate", dropdown("Risk-free rate", [...tenors.map((t) => [t, tenorWords(t) + " scenario rate"]), [RATE, "A typed rate"]], typed ? RATE : rf ? rf.tenor : undefined, (v) => {
    it["renewal.pricing.risk_free"] = v === RATE ? { rate: 0 } : { tenor: v };
    S.emit(true);
  }, { sensitivity: S.sens(it, "renewal.pricing.risk_free", (() => { const b = S.base(it)["renewal.pricing.risk_free"]; return !b ? "none" : b.tenor !== undefined ? tenorWords(b.tenor) + " scenario rate" : "A typed rate"; })()) }), { key: "renewal.pricing.risk_free" })];
  if (typed) rfRows.push(numRow("Rate", rf.rate, (x) => { it["renewal.pricing.risk_free"] = { rate: x === null ? 0 : x }; S.emit(false); }, { sub: true, unit: "rate / year" }));
  return [kgroup("At renewal", rows), kgroup("Option pricing",
    variedRow(S, ctx, it, "renewal.pricing.volatility", "Volatility", { unit: "σ / year" }),
    rfRows,
    variedRow(S, ctx, it, "renewal.pricing.dividend_yield", "Dividend yield for pricing", { unit: "rate / year" }))];
}

// ---- the read-back ---------------------------------------------------------

// fillWords puts the words of the strategies at places in el: each its
// name and words, the loader's errors under them.
function fillWords(el, ws, items, places) {
  const one1 = places.length === 1;
  fill(el, ...places.map((i) => {
    const w = ws[i] || { text: "", errors: [] };
    const name = items[i] ? items[i].name : "";
    return h("div", { "data-words": name },
      one1 ? null : h("b", { text: (name || "A strategy") + ": " }), w.text || (w.errors.length ? "" : "—"),
      ...w.errors.map((e) => h("div", { class: "errtext", text: e })));
  }));
}

// ---- Index strategies ------------------------------------------------------

function indexStrategies(f, value, onChange, ctx) {
  const S = setup(f, value, onChange, ctx);
  const { items } = S;
  const n = /^\d+$/.test(ctx.sub || "") ? Number(ctx.sub) : -1;
  if (n >= 0 && items[n] && !isFixed(items[n])) return strategyPage(S, ctx, n, "strategies");
  if (ctx.frameMenu) ctx.frameMenu(null);
  const index = items.map((it, i) => ({ it, i })).filter((x) => !isFixed(x.it));
  const add = () => {
    // The kind only: the name, the term, the index and every rate at their
    // blanks (a blank name: the list and crumb say "Strategy n", the
    // loader names it by its place).
    const it = { method: "cap" };
    items.push(it);
    S.emit(false);
    location.hash = S.href("strategies", items.length - 1);
  };
  const list = listRows({ name: f.key, items: index.map(({ it, i }) => ({ name: it.name || "Strategy " + (i + 1), line: lineOf(it), href: S.href("strategies", i) })),
    addLabel: "Add strategy", onAdd: add });
  list.querySelector(".addrow")?.setAttribute("data-add-strategy", "");
  const groups = [h("section", { class: "kgroup", "data-group": "Strategies" }, h("div", { class: "gh", text: "Strategies" }), list)];
  groups.push(allocationGroup(S, ctx));
  // The IUL's account value bonus, and any other key the widget draws
  // (the hedge's two: Hedging, hedgeGroup).
  const hedgeKeys = [S.prefix + "hedge.cash_flows", S.prefix + "hedge.term_in_progress_payoff"];
  for (const k of (f.draws || []).filter((k) => k !== S.allocKey && !hedgeKeys.includes(k))) {
    const def = S.form && S.form.fields.find((g) => g.key === k);
    if (!def) continue;
    const label = /account_value_bonus/.test(k) ? "Account value bonus, by policy year" : def.name;
    const v = S.form.values()[k];
    const set = (x) => S.form.setValue(k, x, false);
    // The standard field (UI03): Value one rate for every year, By policy
    // year the grid.
    const ed = editor("varied");
    if (ed && /vector/.test(def.kind)) {
      groups.push(kgroup(label.replace(/, by policy year$/, ""), h("div", { class: "krowset", "data-row": k }, ed({ ...def, name: label, column: "Bonus rate" }, v, set, { ...ctx, name: label }))));
      continue;
    }
    const g = editor("varies")(def, v, set, { ...ctx, legacy: true });
    groups.push(kgroup(label.replace(/, by policy year$/, ""), row(label, g, { wide: true, key: k })));
  }
  if ((f.draws || []).includes(hedgeKeys[0])) groups.push(hedgeGroup(S, hedgeKeys));
  groups.push(kgroup("Balances", balancesRow(ctx)));
  groups.push(kgroup("Read-back", S.words((el, ws) => fillWords(el, ws, items, index.map((x) => x.i)))));
  return h("div", { class: "kstrats", "data-index-strategies": f.key }, groups.filter(Boolean));
}

// hedgeWords is the Hedging group's read-back: whether the hedge's cash
// flows are in the projection, and whether the payoff of the options held
// at the valuation date is.
function hedgeWords(on, held) {
  if (!on) return "The hedge's cash flows are not in the projection: the option budget is reported, and no option is bought or pays off.";
  return "The hedge's cash flows are in the projection: each index strategy buys its term's options at its option budget at the term's start, " +
    "and they pay the credited rate less the floor, on the strategy's value at the term's start, at its end. Fixed strategies are not hedged, and the hedge is not ceded. " +
    (held ? "The payoff of the options held at the valuation date is included, on each strategy's value then."
      : "The payoff of the options held at the valuation date is not included.");
}

// hedgeGroup is Hedging (OB2, assumptions/hedge.go): Hedge cash flows,
// Off or On; with On, Payoff of options held at the valuation date, Not
// included or Included. Off and Not included are the blanks: choosing
// them takes the keys out (Off takes out both), so the saved file has no
// hedge keys with the hedge off.
function hedgeGroup(S, [onKey, heldKey]) {
  const values = () => (S.form ? S.form.values() : {});
  const on = plainOf(values()[onKey]) === true;
  const held = plainOf(values()[heldKey]) === true;
  const set = (k, x) => { if (S.form) S.form.setValue(k, x, false); };
  const words = h("div", { class: "readback", "data-hedge-readback": "", text: hedgeWords(on, held) });
  const redraw = () => { if (S.form && S.form.redraw) S.form.redraw(); };
  const rows = [row("Hedge cash flows", segmented("Hedge cash flows", [["off", "Off"], ["on", "On"]], on ? "on" : "off", (v) => {
    if (v === "on") set(onKey, true);
    else { set(onKey, null); set(heldKey, null); }
    redraw();
  }), { key: onKey })];
  if (on) {
    rows.push(row("Payoff of options held at the valuation date", segmented("Payoff of options held at the valuation date", [["no", "Not included"], ["yes", "Included"]], held ? "yes" : "no", (v) => {
      set(heldKey, v === "yes" ? true : null);
      words.textContent = hedgeWords(true, v === "yes");
    }), { key: heldKey, sub: true }));
  }
  return kgroup("Hedging", ...rows, words);
}

// allocationGroup is the new premium allocation by strategy: one share
// per strategy (the fixed account's included), each the standard source
// field (UI03: a number, read per policy from the in-force file or a
// table, or varied by a field: leafRow); shares typed that do not add to
// 1 a row validation (the loader refuses them, assumptions
// checkAllocation, at its 1e-9; a share given per policy is checked for
// each policy when the line runs).
function allocationGroup(S, ctx) {
  const label = "New premium allocation, by strategy";
  const m = S.alloc();
  if (m === undefined) return kgroup("Allocation", mutedRow(label, "Varies by policy · set in the file", null));
  const names = S.items.map((x) => x.name).filter(Boolean);
  const err = h("div", { class: "errtext", "data-alloc-err": "" });
  const check = (mm) => {
    const xs = Object.values(mm).filter((x) => x !== null && x !== undefined && x !== "");
    if (xs.some((x) => typeof x !== "number")) { err.textContent = ""; return; }
    const sum = xs.reduce((a, x) => a + (Number(x) || 0), 0);
    err.textContent = xs.length && !sumsTo(xs, 1, 1e-9) ? `Shares add up to ${pctText(sum)} — they must add up to 100%` : "";
  };
  const rows = names.map((k) => leafRow({ ...ctx, ...tablePart("") }, "default_premium_allocation." + k, k, m[k], (x) => {
    const mm = S.alloc() || {};
    if (x === null) delete mm[k]; else mm[k] = x;
    check(mm);
    S.setAlloc(mm);
  }, { unit: "share", blank: "no share" }));
  check(m);
  return kgroup("Allocation", h("div", { class: "row wide", "data-row": "default_premium_allocation" }, h("div", { class: "lbl" }, h("span", { text: label })), err), ...rows);
}

// strategyPage is one strategy's sub-page (n its place in the list): its
// name, its method's groups, its balance and its words; Remove in the
// frame's ⋯ menu (sec: the section it is listed in).
function strategyPage(S, ctx, n, sec) {
  const it = S.items[n];
  const remove = async () => {
    const ok = await modal({ title: `Remove ${it.name || "this strategy"}?`, body: h("p", { text: "It goes from the product's strategies, and from the new premium allocation." }),
      actions: [{ label: "Cancel" }, { label: "Remove", primary: true, value: true }] });
    if (!ok) return;
    const m = S.alloc();
    if (m && it.name in m) { delete m[it.name]; S.setAlloc(m); }
    dropStrategyStash(ctx.docPath, it.name);
    S.items.splice(n, 1);
    itemsMoved(true);
    S.emit(false);
    location.hash = S.href(sec);
  };
  // Duplicate: a copy after it, named NAME_COPY, opened.
  const duplicate = () => {
    const copy = clone(it);
    if (it.name) copy.name = uniqueName(S.items, it.name + "_COPY");
    S.items.splice(n + 1, 0, copy);
    itemsMoved(false);
    S.emit(false);
    location.hash = S.href(sec, n + 1);
  };
  if (ctx.frameMenu) ctx.frameMenu([{ label: "Duplicate", run: duplicate }, { label: sec === "fixed" ? "Remove fixed account" : "Remove strategy", run: remove }]);
  let was = it.name;
  const nameField = sourceField({ name: "Name", value: it.name || "", tab: "Value",
    onValue: () => typed() });
  // The allocation holds a share by name: another strategy's is not taken.
  const typed = liveName(nameField.input, { get: () => it.name || "", names: () => S.items.filter((x) => x !== it).map((x) => x.name || ""), at: nameField,
    set: (v) => {
      S.rename(was, v);
      moveStrategyStash(ctx.docPath, was, v);
      was = v;
      it.name = v;
      S.emit(false);
      if (ctx.retitle) ctx.retitle();
    } });
  nameField.classList.add("text");
  const groups = [kgroup("", row("Name", nameField, { key: "name" }))];
  groups.push(...(isFixed(it) ? fixedGroups(S, ctx, it) : methodGroups(S, ctx, it, n)));
  groups.push(kgroup("Balance", balanceRow(ctx, isFixed(it) ? "Fixed account balance by policy" : "Balance in this strategy", it.name)));
  groups.push(kgroup("Read-back", S.words((el, ws) => fillWords(el, ws, S.items, [n]))));
  return h("div", { class: "kstrat", "data-strategy": it.name || "", "data-method": it.method || "" }, groups.filter(Boolean));
}

// ---- Fixed account -------------------------------------------------------------

// declaredOf is a fixed strategy's declared rate and its kind: by policy
// year, a scenario rate, or an earned rate less a target spread (the
// loader's yearRatesFile).
function declaredOf(it) {
  const dr = it.declared_rate_by_policy_year;
  // Read per policy (In-force, Table) or varied by a field, each rule a
  // list or no value (yearLists): the grid's standard field shows it.
  const perPolicy = Array.isArray(dr) && dr.length > 0 && one(dr) === undefined && dr.every((x) => x && (x.raw != null || x.value == null || Array.isArray(x.value)));
  const declared = given(it, "declared_rate_by_policy_year") ? plainOf(dr) : [];
  const kind = perPolicy || Array.isArray(declared) ? "years" : declared && typeof declared === "object" && declared.earned_rate !== undefined ? "earned"
    : declared && typeof declared === "object" && declared.tenor !== undefined ? "rate" : declared && typeof declared === "object" && Object.keys(declared).length === 1 && declared.rate !== undefined ? "typed" : "other";
  return { kind, declared };
}
const DECLARED = [["years", "By policy year"], ["rate", "A scenario rate"], ["earned", "Earned rate less spread"]];
const declaredWord = (kind) => (DECLARED.find(([k]) => k === (kind === "typed" ? "years" : kind)) || [])[1] || "set in the file";

// fixedGroups are a fixed strategy's groups: Declared rate (by policy
// year, the floor and the ceiling) and Allocation (its share of the new
// premium allocation).
function fixedGroups(S, ctx, it) {
  const { kind, declared } = declaredOf(it);
  const put = (d, again) => { it.declared_rate_by_policy_year = flat(d); S.emit(!!again); };
  const rate = [];
  if (kind === "other") rate.push(mutedRow("Declared rate", "Varies by policy · set in the file", null));
  else {
    rate.push(row("Declared rate is", segmented("Declared rate is", DECLARED, kind === "typed" ? "years" : kind, (v) => {
      // Nothing filled in: by policy year blank (a rate of 0, or the typed
      // rate kept), a scenario rate with no tenor chosen, an earned rate
      // with its target spread blank.
      if (v === "years" && kind !== "typed") { delete it.declared_rate_by_policy_year; S.emit(true); return; }
      put(v === "years" ? [declared.rate] : v === "rate" ? { tenor: "" } : { earned_rate: "portfolio" }, true);
    }, { sensitivity: kind === "years" ? null : S.sens(it, "declared_rate_by_policy_year", declaredWord(declaredOf(S.base(it)).kind)) }), { key: "declared_rate_by_policy_year" }));
    if (kind === "years" || kind === "typed") rate.push(gridRow(S, ctx, it, "declared_rate_by_policy_year", "Declared rate, by policy year", "Declared rate", { sub: true }));
    if (kind === "rate") { const d = clone(declared); rate.push(...rateRows(ctx, d, (again) => put(d, again), { sub: true, label: "Scenario rate", perPolicy: true, place: placeIn(S, it, "declared_rate_by_policy_year") })); }
    if (kind === "earned") rate.push(...earnedRows(S, ctx, clone(declared), put, { sub: true }));
  }
  const m = S.alloc();
  const share = m === undefined ? mutedRow("Fixed account allocation", "Varies by policy · set in the file", null)
    : leafRow({ ...ctx, ...tablePart("") }, "default_premium_allocation", "Fixed account allocation", m[it.name], (x) => {
      const mm = S.alloc() || {};
      if (x === null) delete mm[it.name]; else mm[it.name] = x;
      S.setAlloc(mm);
      S.emit(false);
    }, { unit: "share", blank: "no share" });
  return [kgroup("Declared rate", ...rate,
    variedRow(S, ctx, it, "floor", "Floor", { unit: "rate / year" }),
    variedRow(S, ctx, it, "ceiling", "Ceiling", { unit: "rate / year" })),
  kgroup("Allocation", share)];
}

function fixedAccount(f, value, onChange, ctx) {
  const S = setup(f, value, onChange, ctx);
  const fixed = S.items.map((it, i) => ({ it, i })).filter((x) => isFixed(x.it));
  const n = /^\d+$/.test(ctx.sub || "") ? Number(ctx.sub) : -1;
  if (n >= 0 && isFixed(S.items[n])) return h("div", { class: "fixedacct", "data-fixed-account": "" }, strategyPage(S, ctx, n, "fixed"));
  if (ctx.frameMenu) ctx.frameMenu(null);
  if (fixed.length === 1) {
    const { it, i } = fixed[0];
    const words = S.words((el, ws) => {
      const m = S.alloc();
      const sh = m && typeof m[it.name] === "number" ? m[it.name] : null;
      fillWords(el, ws, S.items, [i]);
      if (sh !== null) (el.querySelector("[data-words]") || el).append(h("span", { "data-alloc-words": "" }, ` ${+(sh * 100).toPrecision(6)}% of each new premium goes to it.`));
    });
    return h("div", { class: "fixedacct", "data-fixed-account": "", "data-strategy": it.name || "" },
      kgroup("Balance", balanceRow(ctx, "Fixed account balance by policy", it.name)),
      ...fixedGroups(S, ctx, it), kgroup("Read-back", words));
  }
  const add = () => {
    S.items.push({ name: uniqueName(S.items, "FIXED"), method: "fixed" });
    S.emit(false);
    location.hash = S.href("fixed", S.items.length - 1);
  };
  const list = listRows({ name: f.key + ":fixed", items: fixed.map(({ it, i }) => ({ name: it.name || "Fixed " + (i + 1), line: lineFixed(it), href: S.href("fixed", i) })),
    addLabel: "Add fixed account", onAdd: add });
  return h("div", { class: "fixedacct", "data-fixed-account": "" },
    h("section", { class: "kgroup", "data-group": "Fixed accounts" }, h("div", { class: "gh", text: "Fixed accounts" }), list),
    kgroup("Read-back", S.words((el, ws) => fillWords(el, ws, S.items, fixed.map((x) => x.i)))));
}

// lineFixed is a fixed strategy's list row line: its first declared rate
// and floor.
function lineFixed(it) {
  const x = firstOf(it, "declared_rate_by_policy_year");
  return ["Declared rate" + (x !== undefined ? " " + shown(x) : ""), typeof plainOf(it.floor) === "number" ? "floor " + shown(plainOf(it.floor)) : given(it, "floor") ? "floor by policy" : null].filter(Boolean).join(" · ");
}

// The Fixed account's switch: on while the list holds a fixed strategy.
// On adds one (FIXED, declared at 0); off removes the fixed strategies,
// asking first when the allocation gives them a share.
const strategiesOf = (values, product) => {
  const v = values[prefixOf(product) + "strategies"];
  return Array.isArray(v) ? v : [];
};
registerEditor("switch:fixed_account", {
  on: (values) => ["fixed_indexed_annuity.strategies", "indexed_universal_life.strategies"].some((k) => Array.isArray(values[k]) && values[k].some(isFixed)),
  async toggle(on, { values, form, product, docKey }) {
    const key = prefixOf(product) + "strategies";
    const items = clone(strategiesOf(values, product));
    const allocKey = prefixOf(product) + "default_premium_allocation";
    const sk = (docKey || "") + "|fixed_account";
    if (on) {
      // Back on before the page is left: the fixed strategies turned off,
      // at their places, and the allocation as it was.
      const kept = stash.get(sk);
      stash.delete(sk);
      if (kept) {
        for (const { at, it } of kept.fixed) items.splice(Math.min(at, items.length), 0, it);
        form.setValue(key, items, false);
        if (kept.alloc !== undefined) form.setValue(allocKey, kept.alloc, false);
        return true;
      }
      items.push({ name: uniqueName(items, "FIXED"), method: "fixed" });
      form.setValue(key, items, false);
      return true;
    }
    const fixed = items.filter(isFixed).map((x) => x.name);
    const a = plainOf(values[allocKey]);
    const held = a && typeof a === "object" ? fixed.filter((nm) => Number(a[nm]) > 0) : [];
    if (held.length) {
      const ok = await modal({ title: "Turn off the fixed account?", body: h("div", { class: "stack", id: "turn-off" },
        h("p", { text: "The new premium allocation gives it a share:" }),
        h("ul", { class: "plain small held" }, held.map((nm) => h("li", { "data-key": nm }, h("strong", { text: nm }), ": " + shown(a[nm])))),
        h("p", { text: "Turning it off removes the fixed strategy and its share from the file." })),
      actions: [{ label: "Cancel" }, { label: "Turn off", primary: true, value: true }] });
      if (!ok) return false;
    }
    stash.set(sk, { fixed: items.map((it, at) => ({ at, it })).filter((x) => isFixed(x.it)), alloc: clone(values[allocKey]) });
    if (a && typeof a === "object") {
      const next = Object.fromEntries(Object.entries(a).filter(([k]) => !fixed.includes(k)));
      form.setValue(allocKey, Object.keys(next).length ? flat(next) : null, false);
    }
    form.setValue(key, items.filter((x) => !isFixed(x)), false);
    return true;
  },
});

registerEditor("index_strategies", indexStrategies);
registerEditor("fixed_account", fixedAccount);
