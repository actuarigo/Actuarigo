// pages/assumptions.js: "Products in this model": a card per line of the
// projection (its name, its product type as a tag, its tags, the features
// its assumptions switch on, its records and in-force file, its treaties;
// a linked new-sales line's card directly under its parent's, indented,
// titled "<parent> · new sales" with its plan and how many inputs it
// changes, a new-sales-only line's tagged "New sales only"),
// with Open, Duplicate, Remove (remove.js) and "New product…", and tag
// filter chips over them (cardlist.js, shared with Assets › Asset classes
// and assumptions). Lines are written through the projection document. Below
// them, the shared templates (the model's shared/ folder, templates.go): a
// card each, with Open and "New template…"; New product's "based on…" and
// Duplicate's "extend" offer them above the products.

import { api } from "../api.js";
import { h, button, toast, basename, field, fill } from "../ui.js";
import { pages, shell } from "../shell.js";
import { menus } from "../menus.js";
import { removeLine, removeButton, whileRunning } from "./remove.js";
import { tagChips } from "../tags.js";
import { cardList } from "../cardlist.js";
import { model, lineStatus, salesOnly, treatyNames, askName } from "../model.js";
import { addSalesHref, salesHrefOf, salesShown } from "./newsales.js";
import { newProduct } from "./newproduct.js";

// saveLines writes the projection's lines.
export async function saveLines(m, lines) {
  const values = { ...m.proj.values, lines_of_business: lines };
  const r = await api.saveDoc({ kind: "projection", path: m.st.projection, values });
  if (!r.saved || !r.ok) shell.banner("bad", "Not saved:", r.errors);
  if (r.saved) shell.changed();
  return r.saved;
}

// leaveOutOfRuns keeps a new line out of every projection's runs until it
// has an in-force file: a run file whose lines list is empty (every line,
// with no entity or block selected) names the others; one that lists its lines does not list the new one.
// Only the listed projections are read: with none (or the list not read)
// there is nothing to update, and no run file is written (MF1a, D6).
export async function leaveOutOfRuns(m, names) {
  const list = await api.projections(true).catch(() => null);
  const runs = list ? list.projections.map((p) => p.run_file) : [];
  for (const path of runs) {
    const run = await api.doc("run", path, "", true).catch(() => null);
    if (!run || !run.exists) continue;
    const cur = run.values.lines;
    if (cur && cur.length) continue;
    // A selection by entity or block stays living: no lines beside it
    // (the run leaves out a product with no in-force file).
    if ((run.values.entities || []).length || (run.values.blocks || []).length) continue;
    run.values.lines = names;
    await api.saveDoc({ kind: "run", path, values: run.values });
  }
}

// salesMeta is a new-sales line's meta: its plan's summary and, on a
// linked line, "Same as fda except 3 inputs". A plan that cannot be read
// shows nothing here (the sales page says so).
function salesMeta(meta, line) {
  fill(meta, h("span", { class: "muted small", text: "…" }));
  api.newSales(line.name).then((r) => fill(meta,
    r.plan ? h("div", { class: "plan" }, r.plan) : null,
    line.new_sales_of ? h("div", { class: "same" }, `Same as ${line.new_sales_of}` + (r.own_inputs ? ` except ${r.own_inputs} input${r.own_inputs === 1 ? "" : "s"}` : "")) : null))
    .catch(() => fill(meta));
}

// order is the cards' order: each in-force line, then its linked lines,
// then the next (a linked line whose parent is missing stays where it is).
function order(lines) {
  const out = [];
  for (const l of lines) {
    if (l.new_sales_of && lines.some((p) => p.name === l.new_sales_of)) continue;
    out.push(l);
    out.push(...lines.filter((x) => x.new_sales_of === l.name));
  }
  return out;
}

function card(m, line, i) {
  const meta = h("div", { class: "meta" });
  const linked = !!line.new_sales_of;
  if (salesOnly(line)) salesMeta(meta, line);
  else api.summary({ line: line.name }).then((s) => {
    fill(meta,
      h("div", {}, s && s.records ? `${s.records.toLocaleString()} records · ` : "", line.inforce ? h("code", { text: basename(line.inforce) }) : h("span", { class: "faint", text: "no in-force file yet" })));
  }).catch(() => {});
  const href = "#/product/" + encodeURIComponent(line.name);
  const title = linked
    ? h("div", { class: "title" }, h("a", { href, text: line.new_sales_of + " · new sales" }), h("span", { class: "muted small linename", text: line.name }))
    : h("div", { class: "title" }, h("a", { href, text: line.name }));
  const kind = linked ? null : h("div", { class: "ptype muted small", text: m.productLabel(line.product) });
  const tags = (line.tags || []).length ? h("div", { class: "ptags" }, ...tagChips(line.tags)) : null;
  return h("article", { class: "pcard" + (linked ? " linked" : ""), "data-line": line.name, "data-tags": (line.tags || []).join(" "), "data-parent": line.new_sales_of || null },
    title, kind, meta, tags,
    h("div", { class: "acts" }, button("Open", () => (location.hash = "#/product/" + encodeURIComponent(line.name)), "primary small"),
      salesOnly(line) && salesShown() ? button("Edit sales", () => (location.hash = salesHrefOf(line)), "small", { "data-edit-sales": line.name }) : null,
      !salesOnly(line) && !line.new_business && salesShown() && !m.linkedOf(line.name).length
        ? button("+ Add new sales", () => (location.hash = addSalesHref(line.name)), "small", { "data-add-sales": line.name }) : null,
      button("Duplicate", () => duplicate(m, line), "small"),
      whileRunning(removeButton(async () => { if (await removeLine(line.name)) render(); }, { "data-remove": line.name }))));
}

// templatesOf are the model's shared templates that can be read ([] when
// there are none, or the list cannot be read).
export async function templatesOf() {
  const r = await api.templates(true).catch(() => null);
  return r ? r.templates.filter((t) => !t.error) : [];
}

// sourceOptions are the files a new file can be based on: the shared
// templates (their path) above the products (their name), each group
// headed only when there are templates.
export function sourceOptions(m, templates) {
  const group = templates.length ? "Products" : undefined;
  return [...templates.map((t) => ({ value: t.path, label: t.name, group: "Templates" })), ...m.lines.map((l) => ({ value: l.name, label: l.name, group }))];
}

// duplicate makes a second line of the same product: its own name, and its
// own copy of the assumptions (or the same file, or a file that extends
// this line's or a shared template) and of the treaties (or none; a list
// of treaty files is kept as it is, or none). The server writes the files
// and the line (changeProducts, newproducts.go): never over a file that
// exists, nor while a run is in progress.
async function duplicate(m, line) {
  const templates = await templatesOf();
  const list = Array.isArray(line.reinsurance) && line.reinsurance.length > 0;
  let how = "copy", copyTreaty = !!treatyNames(line.reinsurance), from = line.name;
  const fromBox = h("div", { class: "hidden" }, templates.length
    ? field({ name: "Extend", kind: "choice", options: sourceOptions(m, templates) }, from, (v) => (from = v)) : null);
  const after = [
    h("div", { class: "field" }, h("span", { class: "label", text: "Assumptions" }),
      field({ name: "Assumptions", kind: "choice", options: ["copy", "share", "extend"] }, "copy", (v) => { how = v; fromBox.classList.toggle("hidden", v !== "extend"); }),
      fromBox,
      h("div", { class: "help", text: "Copy: a file of its own, starting as this product's. Share: both products read this product's file. " +
        "Extend: a file of its own that starts empty and inherits every value from this product's file, so later edits to this product's file flow into the new one." +
        (templates.length ? " Extend can start from a shared template instead." : "") })),
    treatyNames(line.reinsurance) ? h("div", { class: "field" }, h("span", { class: "label", text: "Treaties" }),
      field({ name: "Treaties", kind: "choice", options: list ? ["same files", "none"] : ["copy", "none"] }, list ? "same files" : "copy", (v) => (copyTreaty = v !== "none"))) : null];
  const n = await askName({ title: "Duplicate " + line.name, initial: line.name + "_2", taken: m.lines.map((l) => l.name), action: "Duplicate", after });
  if (!n) return;
  const r = await api.changeProducts({ action: "duplicate", from: line.name, name: n, how, base: how === "extend" ? from : "", treaties: copyTreaty });
  if (!r.ok) { shell.banner("bad", "Not duplicated:", r.errors); return; }
  shell.changed();
  toast("Added " + n);
  render();
}

// createAssumptions writes a new product's assumptions file
// (liability_assumptions_<name>.yaml) and nothing else: blank (the
// defaults, a draft), a copy of another line's, or based on a shared
// template or another line's (a file that extends it, a draft); with
// parent, a file that extends the parent line's (linked new sales). The
// server writes it (changeProducts), never over a file that exists. Its
// path as the projection writes it, null when it is not saved (said in a
// banner).
export async function createAssumptions(m, type, n, start, from, parent) {
  const r = await api.changeProducts({ action: "assumptions", name: n, product: type, start: STARTS[start] || start, from, parent: parent || "" });
  if (!r.ok) { shell.banner("bad", "Not created:", r.errors); return null; }
  return r.assumptions;
}

// STARTS are New product's choices as the server names them.
export const STARTS = { "blank": "blank", "copy of…": "copy", "based on…": "extend" };

// templateHref is a shared template's page.
const templateHref = (path) => "#/doc/liability/" + encodeURIComponent(path) + "?template=1";

// templateCard is a shared template: its name, what it sets, who uses it.
function templateCard(m, t) {
  const fields = m.schema.kinds.liability.fields;
  const label = (k) => { const f = fields.find((x) => x.key === k); return f ? f.name || f.label || k : k; };
  const names = t.keys.map(label);
  const sets = names.length > 4 ? names.slice(0, 4).join(", ") + ` and ${names.length - 4} more` : names.join(", ");
  return h("article", { class: "pcard", "data-template": t.name },
    h("div", { class: "title" }, h("a", { href: templateHref(t.path), text: t.name }), h("span", { class: "tag grey", text: "template" })),
    h("div", { class: "meta" }, t.error ? h("span", { class: "tag warn", title: t.error, text: "cannot be read" }) : names.length ? "Sets " + sets : "Sets no values yet"),
    h("div", { class: "meta used-by" }, t.used_by.length ? "Used by: " + t.used_by.join(", ") : "Not used by a product yet"),
    h("div", { class: "acts" }, button("Open", () => (location.hash = templateHref(t.path)), "primary small")));
}

// newTemplate writes shared/<name>.yaml with its basis name only and opens it.
async function newTemplate(dir, taken) {
  const n = await askName({ title: "New template", taken, placeholder: "standard_expenses",
    after: h("div", { class: "help", text: "A file in the model's shared folder. Set the values your team keeps standard in it (decrements, expenses); products based on it inherit them." }) });
  if (!n) return;
  const path = dir + "/" + n + ".yaml";
  const r = await api.saveDoc({ kind: "liability", path, template: true, values: { basis_name: n }, overrides: ["basis_name"], new: true });
  if (!r.saved) { shell.banner("bad", "Not created:", r.errors); return; }
  shell.changed();
  location.hash = templateHref(path);
}

let render = () => {};

pages.register("liabilities/products", async () => {
  const main = shell.main();
  render = async () => {
    const [m, tl] = await Promise.all([model(), api.templates(true).catch(() => null)]);
    const templates = tl ? tl.templates : [];
    const dir = (tl && tl.dir) || m.dir + "/shared";
    shell.setCrumbs([], basename(m.st.projection));
    shell.setActions([button("New product…", () => newProduct(m), "primary")]);
    const list = cardList({ key: "actuarigo.lineTags", items: order(m.lines), tagsOf: (l) => l.tags || [], card: (l, i) => card(m, l, i),
      empty: "No products yet: New product… sets one up." });
    fill(main,
      h("div", { class: "row" }, h("h1", { class: "grow", text: "Products in this model" })),
      h("p", { class: "muted", text: "Each product is a block of policies on its own assumptions. Open one to set its assumptions." }),
      ...list,
      h("section", { id: "templates", class: "stack" },
        h("div", { class: "row" }, h("h2", { class: "grow", text: "Shared templates" }), button("New template…", () => newTemplate(dir, templates.map((t) => t.name)), "small")),
        h("p", { class: "muted", text: "Values your team keeps standard, such as decrements and expenses, for products to be based on (New product › Assumptions › based on…). A template sets only values every product takes." }),
        templates.length ? h("div", { class: "cards" }, templates.map((t) => templateCard(m, t))) : h("p", { class: "muted", text: "No templates yet: New template… makes one." })));
  };
  await render();
});
