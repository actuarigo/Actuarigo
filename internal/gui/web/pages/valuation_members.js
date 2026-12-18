// pages/valuation_members.js: a member table (IP2d, kind member_table)
// and a member's field (kind member_field), any basis's.
//
// A member table is a group's rows of that kind drawn as one table at the
// first of them: the frame's members table (valuation.js membersTable,
// the rows joined, a column each), a line per member (r.members, its
// heading r.member_head), each column's cells drawn by its cell kind
// (r.cell; memberCells: a tick, a dropdown, a number, a cell per part,
// quiet by r.cell_when, a member's fixed words). Above the table the
// rows' small print; beneath it their notes and the server's quiet line
// (r.foot). A change is the member's edit, saved with the page.
//
// A member field is one legal entity's own value of a row in a group
// drawn per entity (r.member): the frame's standard field for its cell
// kind, its edit the member's.
//
// Every heading, cell and line is the server's. Registered as row kinds
// (valuation_kinds.js).
import { h } from "../ui.js";
import { rowKind } from "./valuation_kinds.js";

// groupColumns are the member table rows of r's group, in its order.
const groupColumns = (r, sec) => {
  for (const g of [...sec.groups, ...(sec.subs || []).flatMap((x) => x.groups)]) {
    if (g.rows.includes(r)) return g.rows.filter((x) => x.kind === "member_table");
  }
  return [r];
};

rowKind("member_table", (r, v) => {
  const cols = groupColumns(r, v.sec);
  if (cols[0] !== r) return null;
  const table = h("div", { class: "row wide", "data-member-table": cols.map((c) => c.input).join(" ") }, v.membersTable(r, cols));
  const lines = (k) => cols.map((c) => c[k]).filter(Boolean);
  return [...lines("small").map((x) => v.formula(x)), table, ...lines("note").map((x) => v.formula(x)), ...lines("foot").map((x) => v.formula(h("span", { "data-member-foot": "", text: x })))];
});

rowKind("member_field", (r, v) => {
  const m = { name: r.member, value: r.value };
  const own = v.memberOf(r, m);
  const el = v.row(r.label, v.field(r, own, (x) => v.editMember(r.input, r.member, x === undefined || x === "" ? null : x)), { note: r.small || null, key: r.input + "@" + r.member });
  return v.withNote(r, el);
});
