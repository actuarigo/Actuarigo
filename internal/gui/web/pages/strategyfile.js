// pages/strategyfile.js: how the in-force file holds an FIA's or IUL's
// index strategies (SPEC_I3a), for the product page's link (policies.js):
// the File columns panel, opened from each strategy's balance row on its
// sub-page and on Fixed account (UI01_6a: the strategy balances live on
// the strategies' pages), and the words of the file's strategies:
//   - what the file's headers say (the summary's detection);
//   - How the file holds each policy's strategies: one amount column per
//     strategy (a line per strategy of the product: amount, current rate
//     and return to date columns; written as the constant strategies list
//     and columns: on the others), or pairs of columns (Number of pairs,
//     then a line per pair: description, amount, current rate, return to
//     date, the policies filling it; written as columns: on every list).
//     A layout reading them from one column, | between strategies, says
//     so, with a link to switch;
//   - Which strategy each description is (pairs): each distinct
//     description once, the pairs and policies holding it and a strategy
//     picker, with a suggestion and why; Leave these n policies out
//     (leave_out:) and Add one on its page. The picks are the
//     strategies field's code table (values:), saved with the format, so
//     next quarter's file asks only about new descriptions;
//   - the checks: the pairs add up to the account value, the same strategy
//     in two pairs, pairs with no description, the rows the pairing rules
//     reject.
// Each description with no strategy stops a run ("Before this product can
// run").

import { bigMoney } from "../ui.js";
import { scrollToField } from "./doc.js";
import { listBody, wordsOf } from "./listrow.js";

// LISTS are the strategy lists the row reads and writes, in pair order:
// description (the strategy), amount, current rate, return to date.
export const LISTS = ["strategies", "strategy_values", "strategy_current_rates", "strategy_term_returns_to_date"];
const RETURNS = "strategy_term_returns_to_date";

const nf = (n) => Number(n).toLocaleString("en-US");
export const policies = (n) => `${nf(n)} ${n === 1 ? "policy" : "policies"}`;

// unmatchedText is what isn't a strategy yet: descriptions (pairs), or
// strategies of the file the product lacks.
export const unmatchedText = (row) => row.form === "pairs"
  ? `${row.unmatched} ${row.unmatched === 1 ? "description isn't a strategy" : "descriptions aren't strategies"} yet`
  : `${row.unmatched} ${row.unmatched === 1 ? "strategy in the file isn't" : "strategies in the file aren't"} in the product yet`;

// summaryLine is the Policy values line: {from, checks, text, state}:
// from the strategies the file holds and their amount ("3 strategies ·
// $124.6M"), the checks each {text, state, to} (to: the item a link opens:
// "strategies" a description that isn't a strategy, RETURNS the returns to
// date, "columns" the File columns), and the state: "ok", "warn",
// "confirm" (a run refused) or "missing".
export function summaryLine(row, missing, returnsNote) {
  const checks = [];
  let state = "ok";
  const add = (text, st, to) => { checks.push({ text, state: st, to }); if (st === "confirm" || (st === "warn" && state === "ok")) state = st; };
  if (missing || !row || !row.form) {
    if (missing) { add("Needed: choose how the file holds them", "missing", "columns"); state = "missing"; }
    return { from: "Not in the file", checks, state, text: ["Not in the file", ...checks.map((c) => c.text)].join(" · ") };
  }
  let from;
  if (row.form === "one") from = "One column, | between strategies";
  else {
    const n = (row.held || []).length;
    from = `${n} ${n === 1 ? "strategy" : "strategies"} · ${bigMoney(row.amount)}`;
  }
  if (row.unmatched) add(unmatchedText(row), "confirm", "strategies");
  if (row.av_rows) {
    if (row.add_up === row.av_rows) add("add up to the account value ✓", "ok", "");
    else add(`add up to the account value on ${nf(row.add_up)} of ${policies(row.av_rows)}`, "warn", "columns");
  }
  if (returnsNote) add(returnsNote, "warn", RETURNS);
  return { from, checks, state, text: [from, ...checks.map((c) => c.text)].join(" · ") };
}

// confirmText is the file card's item for descriptions with no strategy.
export const confirmText = (row) => row.form === "pairs"
  ? `Index strategies: ${row.unmatched} ${row.unmatched === 1 ? "description has" : "descriptions have"} no strategy · ${policies(row.unmatched_policies)}`
  : `Index strategies: ${unmatchedText(row)} · ${policies(row.unmatched_policies)}`;

// STRATEGIES is the strategies' list group (listrow.go's strategiesGroup),
// in the list row's words: the lists and their columns' names.
export const STRATEGIES = {
  names: "strategies", label: "Index strategies", item: "strategy", items: "strategies", total: "account_value",
  values: [
    { field: "strategy_values", role: "amount", label: "Amount column", none: "None: holds nothing" },
    { field: "strategy_current_rates", role: "rate", label: "Current rate column", none: "None: typed rate" },
    { field: RETURNS, role: "return", label: "Return to date column", none: "None: 0" },
  ],
};

// WORDS are the strategies row's words on the File columns panel
// (listrow.js wordsOf): descriptions, its ids and attributes.
const WORDS = wordsOf(STRATEGIES, {
  code: "description", codes: "descriptions", prefix: "strat", perId: "strat-per-strategy", codesId: "strat-descriptions", bodyId: "strategies-body",
  checkAttr: "data-strat-check", howAttr: "data-strathow", pairsClass: "cols6", perClass: "cols4", total: "the account value",
  columnsLabel: "One amount column per strategy", which: "Which strategy each description is", oneText: "One column, | between strategies",
});

// asList is the strategies row in the list row's words (listrow.go's
// listRow, of which the summary's strategies row is a view).
function asList(row) {
  const col = (c) => ({ item: c.strategy, amount: c.amount, rate: c.rate, return: c.return });
  return {
    ...row, group: STRATEGIES, per_item: (row.per_strategy || []).map(col), items: row.basis || [], total_rows: row.av_rows, no_item: row.no_strategy,
    codes: (row.descriptions || []).map((d) => ({ ...d, item: d.strategy, not_defined: d.not_in_basis })),
    detected: row.detected ? { ...row.detected, columns: (row.detected.columns || []).map(col) } : null,
  };
}

// strategiesBody({s, line, state, save, redraw, addStrategy}) is the File
// columns panel (listrow.js listBody on the strategies): s the line's
// summary, state the panel's own (kept across redraws: the choice of form
// and the pairs or columns being set), save(edit) writes the format
// (policies.js writeFormat), redraw() draws it again, addStrategy()
// Add one on its page.
export function strategiesBody({ s, line, state, save, redraw, addStrategy }) {
  const row = asList(s.strategies || { form: "", basis: [], descriptions: [], rejected: [] });
  const strategyKey = line.product === "iul" ? "indexed_universal_life.strategies" : "fixed_indexed_annuity.strategies";
  return listBody({ s, row, line, state, save, redraw, W: WORDS, addItem: () => (addStrategy ? addStrategy() : scrollToField(strategyKey)) });
}
