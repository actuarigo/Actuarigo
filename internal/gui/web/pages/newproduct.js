// pages/newproduct.js: New product, the dialog that adds a line (on
// Liabilities › Products and assumptions, and Home's "Add your first
// product").

import { api } from "../api.js";
import { saveTransaction } from "../save_transaction.js";
import { h, modal, resolvePath, toast, field, basename, pickFile } from "../ui.js";
import { relTo } from "../picker.js";
import { shell } from "../shell.js";
import { model } from "../model.js";
import { newDialog } from "./newdialog.js";
import { startSalesOnly, salesShown } from "./newsales.js";
import { templatesOf, sourceOptions, runUpdates, saveLines, STARTS } from "./assumptions.js";

// newProduct adds a line: its product type and its name, then its in-force
// file (UI01_6a, the file picker after Create), its assumptions blank (the defaults), a copy of another
// line's, or based on a shared template or another line's (a file that
// extends it; the product may differ: the keys it does not take are left
// out when it loads). The file's columns are matched to the product's
// in-force fields by their headers (POST /api/inforce/attach, the format
// written as the line's), and the product lands on Policies › In-force
// file: the identity fields matched by name filled in, a note naming those
// still to map. With no file chosen it lands there all the same, its File
// row asking for one. A blank product is created as it stands, though it
// does not load until its tables are chosen: its page lists what is left
// to do, and it stays out of runs until then.
export async function newProduct(m) {
  const types = m.schema.new_product_types;
  const templates = await templatesOf();
  const starts = m.lines.length ? ["blank", "copy of…", "based on…"] : templates.length ? ["blank", "based on…"] : ["blank"];
  // In-force block: Yes, or No (new sales only: the steps follow).
  let inforce = true;
  const inforceQ = salesShown() ? h("div", { class: "field", id: "new-inforce" }, h("span", { class: "label", text: "In-force block" }),
    field({ name: "In-force block", kind: "choice", options: ["Yes", "No, new sales only"] }, "Yes", (v) => {
      inforce = v === "Yes";
      // No goes on to the steps: the dialog's button says Next.
      const b = document.querySelector("dialog .dfoot button.primary");
      if (b) b.textContent = inforce ? "Create" : "Next";
    }),
    h("div", { class: "help", text: "No: the product has no policies in force; its sales are set in the steps that follow." })) : null;
  // From: the products for a copy; the shared templates above them for
  // based on.
  const got = await newDialog({ title: "New product", taken: m.lines.map((l) => l.name), placeholder: "my_product",
    typeLabel: "Product type", types, typeHelpId: "product-type-help", before: [inforceQ],
    starts, from: m.lines.length ? m.lines[0].name : "", fromLabel: "From product",
    sources: (start) => (start === "based on…" ? sourceOptions(m, templates) : sourceOptions(m, [])),
    startHelp: "Blank: the defaults, on the no-mortality table (no deaths) until a table is chosen. Copy of…: a file of its own, starting as that product's. " +
        "Based on…: a file of its own that inherits every value from that product's file, so later edits to that product's file flow into the new one." +
        (templates.length ? " Based on… can start from a shared template: the values your team keeps standard." : "") });
  if (!got) return;
  const { name: n, type, start, from } = got;
  if (!inforce) {
    // New sales only: the steps (newsales.js) write the files at Finish.
    const src = start !== "blank" && m.lines.find((l) => l.name === from);
    const template = start === "based on…" && templates.find((t) => t.path === from);
    startSalesOnly({ type, name: n, start, from, source: template ? template.path : src ? src.assumptions : "" });
    return;
  }
  // The server writes the assumptions file and the line (changeProducts):
  // never over a file that exists, nor while a run is in progress.
  let runs;
  try {
    runs = await runUpdates(m.lines.map(l => l.name));
  } catch (err) {
    shell.banner("bad", "Not created.", [err.message]);
    return;
  }
  const create = {
    label: "Product " + n,
    async write() {
      const r = await api.changeProducts({ action: "create", name: n, product: type, start: STARTS[start], from });
      return { ...r, saved: r.ok };
    },
    async reread() {
      const fresh = await api.doc("projection", m.st.projection, "", true);
      const lines = fresh.values?.lines_of_business;
      if (!fresh.exists || !Array.isArray(lines)) return "conflict";
      const line = lines.find(l => l.name === n);
      if (!line) return JSON.stringify(lines) === JSON.stringify(m.lines) ? "unchanged" : "conflict";
      if (line.product !== type || line.assumptions !== "liability_assumptions_" + n + ".yaml") return "conflict";
      const doc = await api.doc("liability", resolvePath(m.dir, line.assumptions), type, true);
      return doc.exists ? "applied" : "conflict";
    },
    done: () => shell.changed(),
  };
  const save = saveTransaction([create, ...runs]);
  let result = await save();
  while (result.pending.length) {
    if (!result.completed.length && result.status === "refused") {
      shell.banner("bad", "Not created.", [result.message]);
      return;
    }
    const retry = await modal({ title: "Save incomplete", body: h("p", { text: result.message }),
      actions: [{ label: "Close" }, { label: "Retry", primary: true, value: true }] });
    if (!retry) {
      shell.banner("bad", result.message);
      return;
    }
    result = await save();
  }
  if (result.status === "saved") toast("Created " + n);
  else await modal({ title: "Saved with issues", body: h("p", { text: result.message }) });
  // Its in-force file, asked next (Cancel: none yet, its File row asks).
  const file = await pickFile({ start: m.dir + "/", title: "In-force file for " + n });
  const attached = file ? await attachFile(type, n, file) : false;
  // The product lands on Policies › In-force file.
  location.hash = "#/product/" + encodeURIComponent(n) + "/policies/inforce" + (attached ? "?attached=1" : "");
}

// attachFile makes file the new line's in-force file, its columns matched
// by header to the product's identity fields (the catalog's identity:
// the other fields are mapped on the pages that read them), the format written
// as the line's; a file with no header row is the line's all the same,
// its In-force file page saying it has no format yet. True when matched.
async function attachFile(product, name, file) {
  const m = await model();
  const cat = await api.layoutCatalogs().then((r) => (r.catalogs.find((c) => !c.asset) || { fields: [] }).fields).catch(() => []);
  const fields = cat.filter((f) => f.identity && ((f.products || []).includes(product) || (f.hidden || []).includes(product))).map((f) => f.name);
  const r = await api.attachInforce({ line: name, inforce: file, fields, strategies: [] }).catch((e) => ({ error: e.message }));
  const rel = (p) => relTo(m.dir, p);
  const lines = m.lines.map((l) => (l.name === name ? { ...l, inforce: rel(file), ...(r.error ? {} : { inforce_layout: rel(r.layout) }) } : l));
  if (!(await saveLines(m, lines))) return false;
  // A file whose headers do not give the required fields lands as a
  // draft (its page names what to map); one with no header row says why.
  if (r.error && /no header row/.test(r.error)) toast(`${basename(file)}: ${r.error}`, "bad");
  return !r.error;
}
