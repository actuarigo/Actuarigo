// Structure › Mapping › a block (ST3a): the block as a balance sheet, read
// only. Two columns, Liabilities and Assets, each a kit group of rows (a
// product's or a portfolio's size and its count, linking to its page); a
// column totals only when every row is the same measure. The server sends
// the whole view with every number formatted (GET /api/structure/block):
// the page draws what it is sent and edits nothing; "Change in Mapping"
// leads to Mapping on this block.
import { api } from "../api.js";
import { pages, shell } from "../shell.js";
import { h, button, fill } from "../ui.js";
import { row, listRows, fileNote } from "../kit.js";
import { structureRail } from "./structure_mapping.js";

// column is one of the two groups: its heading and the measure's word, the
// rows (a row whose file cannot be read carries the file note, no amount)
// and, when there is one, the total.
function column(c, id) {
  const items = c.rows.map((r) => ({ name: r.name, line: r.small, state: r.text, href: r.href }));
  const list = listRows({ name: id, items });
  list.querySelectorAll("a.row").forEach((a, i) => {
    a.setAttribute("data-measure", c.rows[i].measure);
    if (c.rows[i].error) a.after(fileNote(c.rows[i].error));
  });
  if (!c.rows.length) list.append(h("div", { class: "row dim" }, h("div", { class: "lbl", text: "None" })));
  if (c.total) list.append(row("Total", h("span", { class: "val total", "data-total": id, text: c.total }), { key: "total-" + id }));
  return h("section", { class: "kgroup bcol", "data-group": c.title },
    h("div", { class: "gh" }, h("span", { text: c.title }), c.rows.length ? h("span", { class: "bmeasure", "data-heading": id, text: c.heading }) : null), list);
}

pages.register("structure/block", async ({ args, shown }) => {
  const name = args[0];
  const main = shell.main();
  const frame = shell.frame({ title: name, crumbs: [{ label: "Structure" }, { label: "Mapping", href: "#/structure/mapping" }, { label: name }] });
  fill(main, frame.el);
  let data, saved;
  try {
    [data, saved] = await Promise.all([api.structureBlock(name), api.structure()]);
  } catch (e) {
    if (!shown()) return;
    fill(frame.body, h("p", { class: "muted" }, "The model has no block " + name + ". ", h("a", { href: "#/structure/entities", text: "Entities" })));
    return;
  }
  if (!shown()) return;
  structureRail(saved, "mapping");
  frame.set([{ label: "Structure" }, { label: "Mapping", href: "#/structure/mapping" }, { label: data.name }], data.name, null);
  fill(frame.body,
    h("p", { class: "small bheader", id: "block-header", text: data.header }),
    data.source ? h("p", { class: "small bsource", id: "block-source", text: data.source }) : null,
    h("div", { class: "bs", id: "block-view" }, column(data.liabilities, "liabilities"), column(data.assets, "assets")));
  shell.setActions([button("Change in Mapping", () => { location.hash = data.change_href; }, "", { id: "block-change" })]);
});
