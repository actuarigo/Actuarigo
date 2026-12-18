// pages/valuation_rollforward.js: Results as a roll-forward (IP2a), for a
// basis whose Results the server declares in that shape
// (valuation_results_rollforward.go; IFRS 17): a line "For" with the
// first dropdown (an entity, its blocks indented beneath it, the treaties
// under their quiet heading) and, once a block is chosen, the second (its
// cohorts, with the kit's search box), each the kit's menu field
// (valuation_chooser.js); the result of the period, a row per amount with
// the server's quiet line beneath; and the roll-forward, the kit's amounts
// table, Closing its total line; the server's one quiet line beneath both
// tables. A pick shows Results on the choice the server's query names
// (its address, so Back returns to the choice before). Every number, word
// and choice is the server's; nothing is added up here.
// Registered as a shape of Results (valuation_kinds.js).
import { h } from "../ui.js";
import { kgroup, row, amountsTable } from "../kit.js";
import { choiceField, chooserLine } from "./valuation_chooser.js";
import { resultsKind } from "./valuation_kinds.js";

resultsKind("roll_forward", (r, v) => {
  const f = r.roll_forward;
  if (!f) return [];
  const chooser = chooserLine({ id: "results-chooser" }, f.for,
    choiceField("results-for", f.for, f.choices || [], f.chosen, (q) => v.pick(q)),
    f.cohorts ? choiceField("results-cohort", f.cohort_word, f.cohorts, f.cohort, (q) => v.pick(q), f.search) : null);
  const period = kgroup(f.period_heading, ...(f.period || []).map((l) => row(l.label, h("span", { class: "val mono vamount", "data-period": l.name, text: (l.cells[0] || {}).text || "" }))));
  const said = f.period_line ? h("p", { class: "vline", "data-period-line": "", text: f.period_line }) : null;
  const box = (...xs) => h("div", { class: "vbox" }, ...xs);
  const steps = f.empty ? h("p", { class: "muted", "data-rollforward-empty": "", text: f.empty })
    : h("div", { "data-results-rollforward": "" }, amountsTable({ columns: f.columns, lines: f.lines, method: false, numeric: (f.columns || []).map((_, i) => i > 0) }));
  const line = f.line && !f.empty ? h("p", { class: "vline", "data-results-page-line": "", text: f.line }) : null;
  return [h("div", { "data-results-for": f.chosen, "data-results-cohort": f.cohort || "" }, chooser), period, said, kgroup(f.heading, box(steps)), line];
});
