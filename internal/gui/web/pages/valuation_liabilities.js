// pages/valuation_liabilities.js: a valuation page's row kinds for
// Liabilities (UP2b), each a kind any basis could use, registered as row
// kinds (valuation_kinds.js). Every word, value and link is the server's
// (valuation_place_liabilities.go); nothing is worked out here.
//
//   rate_line    one line of cells (its members: each cell's heading, value
//                and blank), the kit's small table of text cells, each cell
//                saved as a member of the row;
//   sensitivity  one of the model's sensitivities by name, the blank meaning first,
//                with "Open" to the chosen one's page beside it and the
//                server's line beneath (a sensitivity no longer in the
//                model);
//   products     the products a subpage lists, read only, each a row to its
//                Valuation settings with its reserve basis in words.
import { rowKind } from "./valuation_kinds.js";
import { h, field } from "../ui.js";
import { controlTable, textCell, linkRow, blankShort } from "../kit.js";

const text = (x) => (x === null || x === undefined ? "" : String(x));

rowKind("rate_line", (r, v) => {
  const cells = r.members || [];
  const table = controlTable({ name: r.input, columns: cells.map((m) => ({ label: m.label, align: "right" })),
    rows: [{ key: "line", cells: cells.map((m) => textCell(r.label + ": " + m.label, text(v.memberOf(r, m)), (x) => v.editMember(r.input, m.name, x === "" ? null : x),
      { placeholder: blankShort(m.blank), attrs: { "data-cell": m.name } })) }] });
  const el = h("div", { class: "row wide", "data-row": r.input }, h("div", { class: "lbl" }, h("span", { text: r.label }), r.small ? h("small", { text: r.small }) : null), table);
  return v.withNote(r, el);
});

rowKind("sensitivity", (r, v) => {
  const now = text(v.valueOf(r));
  const pick = field({ key: r.input, name: r.label, label: r.label, kind: "choice", dropdown: true, options: r.options || [] }, now, (x) => { v.edit(r.input, x === "" ? null : x); v.draw(); }, { kit: true });
  const link = now && r.links && r.links[now] ? h("a", { href: r.links[now], class: "small", "data-sensitivity-open": now, text: "Open" }) : null;
  const el = v.row(r.label, h("div", { class: "strategy-choice" }, pick, link ? " " : null, link), { note: r.small || null, key: r.input });
  return v.withNote(r, el);
});

rowKind("products", (r) => {
  const ms = r.members || [];
  if (!ms.length) return h("p", { class: "muted", "data-empty": "", text: r.empty || "" });
  return ms.map((m) => {
    const el = linkRow({ label: m.label, small: m.small, state: text(m.value), href: (r.links || {})[m.name], name: m.name });
    el.dataset.product = m.name;
    return el;
  });
});
