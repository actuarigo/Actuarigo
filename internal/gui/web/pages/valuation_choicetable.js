// pages/valuation_choicetable.js: a choice table (IP2c §1, kind
// choice_table), any basis's: a group's members a line each, in the kit's
// control table, one column the row's choice for the member (the kit's
// dropdown of the row's options, the blank shown as its blank value), a
// member whose choice is not given read only in the server's words, a
// cell that opens a page a link. Above the table the row's small print,
// beneath it the row's note and the server's quiet line (t.foot). A
// change is the member's edit, saved with the page. Every heading, cell
// and line is the server's. Registered as a row kind (valuation_kinds.js).
import { h } from "../ui.js";
import { controlTable, dropdown, formula } from "../kit.js";
import { rowKind } from "./valuation_kinds.js";

rowKind("choice_table", (r, v) => {
  const t = r.value || {};
  const options = (r.options || []).map((o) => [o.value, o.label]);
  const cell = (line, c, i) => {
    if (i === t.choice) {
      if (!line.name) return h("span", { "data-fixed": "", text: line.fixed || "" });
      const val = v.memberOf(r, { name: line.name, value: line.value || "" }) || r.blank_value || "";
      return dropdown(t.columns[i] + ": " + line.name, options, val, (x) => { v.editMember(r.input, line.name, x === r.blank_value ? null : x); });
    }
    return c.href ? h("a", { href: c.href, text: c.text }) : c.text;
  };
  const table = h("div", { class: "row wide", "data-choice-table": r.input + "@" + (r.member || "") },
    controlTable({ name: r.input, columns: (t.columns || []).map((label) => ({ label })),
      rows: (t.lines || []).map((line, n) => ({ key: line.name || "line" + n, readOnly: !line.name, cells: (line.cells || []).map((c, i) => cell(line, c, i)) })) }));
  return [r.small ? formula(r.small) : null, table, r.note ? formula(r.note) : null, t.foot ? formula(h("span", { "data-choice-foot": "", text: t.foot })) : null];
});
