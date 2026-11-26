// pages/valuation_covered.js: two kinds of row (UP2a), registered as row
// kinds (valuation_kinds.js), each one any basis could use.
//
// item_switch: one value of a list setting, a switch per member (on a
// US statutory valuation's Covered business, an entity's election to value
// its 2017 to 2019 issues under VM-20). Its value is the server's (on
// while the member's list holds the value); a change is the member's edit,
// saved with the page.
//
// counts: a legal entity's records counted by reserve method, read only:
// its small print and the way to where blocks are set, the kit's amounts
// table (a line per block, the entity's total), and beneath it the
// server's lines: why the counts are dashes, if they are; the line on the
// reserve method; the close's sentences for the records not valued; new
// sales. Every number, dash and sentence is the server's.
import { h, switchInput } from "../ui.js";
import { amountsTable } from "../kit.js";
import { rowKind } from "./valuation_kinds.js";

rowKind("item_switch", (r, v) => {
  const m = { name: r.member, value: r.value };
  const on = v.memberOf(r, m) === true;
  return v.row(r.label, switchInput(r.label, on, (x) => v.editMember(r.input, r.member, x)), { note: r.small || null, key: r.input + "@" + r.member });
});

rowKind("counts", (r, v) => {
  const t = r.value || {};
  const key = r.input + "@" + r.member;
  const head = v.row(r.label, h("a", { href: t.href, "data-counts-link": "", text: t.link }), { note: r.small || null, key });
  const table = h("div", { class: "row wide", "data-counts": r.member }, amountsTable({ columns: t.columns, numeric: t.numeric, lines: t.lines, method: false }));
  const why = t.why ? v.formula(h("span", { "data-counts-why": "", text: t.why })) : null;
  const notValued = t.not_valued_as ? [" ", h("b", { text: t.not_valued_as }), " ", (t.not_valued || []).map((x, i) => h("span", { "data-not-valued": "", text: (i ? " " : "") + x }))] : null;
  const foot = v.formula(h("span", { "data-counts-foot": "" }, t.foot, notValued, t.new_sales ? h("span", { "data-new-sales": "", text: " " + t.new_sales }) : null));
  return [head, table, why, foot];
});
