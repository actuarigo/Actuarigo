// pages/valuation_results.js: a statement's tables on a valuation's
// Results (UP3), for a basis whose Results the server declares as its
// statement's tables (valuation_results_statement.go; US statutory):
// each table a group of its own under the server's heading, the kit's
// amounts table with its columns aligned as the server says (amounts
// right, words left), its quieter lines beneath a total, a cell's reason
// in its amount's place and the cell that sets its line's result shaded,
// the server's line beneath; then the line on the investment strategies.
// Every number, word and mark is the server's; nothing is added up here.
import { h } from "../ui.js";
import { kgroup, amountsTable } from "../kit.js";

// statementGroups are the groups for r (GET /api/valuation's results).
export function statementGroups(r) {
  const box = (...xs) => h("div", { class: "vbox" }, ...xs);
  const groups = (r.tables || []).map((t) => kgroup(t.heading, box(
    h("div", { "data-results-table": t.id, "data-entity": t.entity }, amountsTable({ columns: t.columns, numeric: t.numeric, lines: t.lines, method: false })),
    t.line ? h("p", { class: "vline", "data-results-line": t.id, text: t.line }) : null)));
  if (r.alternative) groups.push(kgroup(r.alternative_heading, box(h("p", { class: "vline", "data-results-alternative": "", text: r.alternative }))));
  return groups;
}
