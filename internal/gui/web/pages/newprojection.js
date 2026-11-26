// pages/newprojection.js: New projection, the dialog that adds a
// projection (on Home), and askProjectionName, the name it and Home's
// Duplicate and Rename ask for.

import { api } from "../api.js";
import { h, toast } from "../ui.js";
import { shell } from "../shell.js";
import { askName } from "../model.js";

// askProjectionName asks for a projection's name (a new one, unique;
// askName); null when cancelled. after: more of the dialog's body.
export const askProjectionName = (title, initial, taken, action, after) => askName({ title, initial, taken, action, after, placeholder: "p2",
  help: "Letters, digits, _ and -; not already used. Its settings are saved under this name, and a new projection's output folder takes it too." });

// newProjection asks for a new projection's name and products (m: the
// model; rows: the projections) and creates it, a copy of the current one
// on those products, made current (with no projection yet, the defaults);
// its name, or null when cancelled or not created. The caller goes on from there.
export async function newProjection(m, rows) {
  let picked = m.lines.map((l) => l.name);
  const boxes = h("div", { class: "stack", id: "new-lines" }, m.lines.map((l) => h("label", { class: "row small" },
    h("input", { type: "checkbox", checked: true, "aria-label": l.name, onchange: (e) => {
      picked = e.target.checked ? m.lines.map((x) => x.name).filter((n) => n === l.name || picked.includes(n)) : picked.filter((n) => n !== l.name);
    } }), l.name, " ", h("span", { class: "tag", text: m.productLabel(l.product) }))));
  const extra = h("div", { class: "field" }, h("span", { class: "label", text: "Products" }), boxes,
    h("div", { class: "help", text: "The products it runs. All ticked: every product, the ones added later too." }));
  const n = await askProjectionName("New projection", "", rows.map((p) => p.name), "Create", extra);
  if (!n) return null;
  if (!picked.length && m.lines.length) { toast("Tick at least one product", "bad"); return null; }
  const r = await api.changeProjections({ action: "create", name: n, lines: picked.length === m.lines.length ? [] : picked }).catch(() => null);
  if (!r) return null;
  await api.schema(true);
  shell.changed();
  toast("Created " + n);
  return n;
}
