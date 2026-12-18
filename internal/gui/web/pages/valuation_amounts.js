// pages/valuation_amounts.js: an amounts row (IP2c §2.3), any basis's: a
// read-only table of amounts the server reads and words, in the kit's
// amounts table (a group heading line over its lines), with the row's
// small print above and its note beneath, and the server's quiet line
// under them; a table with no lines is the server's one line in its
// place, or nothing. Registered as a row kind (valuation_kinds.js).
import { h } from "../ui.js";
import { amountsTable, formula } from "../kit.js";
import { rowKind } from "./valuation_kinds.js";

rowKind("amounts", (r) => {
  const t = r.value || {};
  if (!(t.lines || []).length) return t.empty ? formula(h("span", { "data-amounts-empty": r.input, text: t.empty })) : null;
  return [r.small ? formula(r.small) : null,
    h("div", { class: "row wide", "data-amounts": r.input }, amountsTable({ columns: t.columns, numeric: t.numeric, lines: t.lines, method: false })),
    r.note ? formula(r.note) : null,
    t.foot ? formula(h("span", { "data-amounts-foot": "", text: t.foot })) : null];
});
