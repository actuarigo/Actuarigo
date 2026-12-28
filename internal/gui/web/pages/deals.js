// pages/deals.js: Liabilities › Deals (SPEC_47): the model's reinsurance
// deals, one row each (api.deals: the deal files its lines name and those
// in its deals/ folder): its name, the products it covers with their Life
// or Annuity tags, each treaty's form, share and reinsurer, and Open (the
// first treaty's drawer on a product's page; with several products, one
// link each). Delete deal asks first, naming the products, then takes the
// deal off them and deletes its file. The item is in the menu only while
// the model has a deal (menus.status's show).

import { api } from "../api.js";
import { pages, shell } from "../shell.js";
import { menus } from "../menus.js";
import { h, button, fill, modal, toast, basename } from "../ui.js";
import { formWord, shareOf, pct, label, andList, countWord } from "../treaties.js";

const enc = encodeURIComponent;

menus.status("liabilities/deals", async () => {
  const r = await api.deals(true);
  return { show: (r.deals || []).length > 0 };
});

pages.register("liabilities/deals", async ({ shown }) => {
  const main = shell.main();
  shell.setCrumbs([]);
  const draw = async () => {
    const r = await api.deals(true).catch((e) => ({ deals: [], error: e.message }));
    if (!shown()) return;
    const deals = r.deals || [];
    fill(main, h("header", { class: "row" }, h("h1", { class: "grow", text: "Deals" })),
      h("p", { class: "muted small", text: "A deal is a file of treaties shared by several products: its terms are kept once, and each product names it first in its reinsurance. Start one from a product's Reinsurance section: Add treaty, then tick the other products it covers." }),
      r.error ? h("div", { class: "banner bad", text: r.error }) : null,
      deals.length ? h("div", { class: "deal-list", id: "deal-list" }, deals.map((d) => row(d, draw))) : h("p", { class: "muted", id: "no-deals", text: "This model has no deal yet." }));
  };
  await draw();
});

// row is one deal.
function row(d, redraw) {
  const open = (p) => "#/product/" + enc(p.line) + "/reinsurance" + (d.treaties.length ? "?treaty=" + enc(d.treaties[0].name) : "");
  const go = (p, text, cls) => button(text, () => (location.hash = open(p)), cls, { "data-open": p.line });
  const opens = d.products.length === 1 ? [go(d.products[0], "Open", "primary small")]
    : d.products.length ? [h("span", { class: "small muted", text: "Open in:" }), ...d.products.map((p) => go(p, p.line, "small"))] : [];
  return h("article", { class: "card deal", "data-deal": d.name },
    h("header", { class: "row" }, h("h2", { class: "grow", text: d.name }), h("span", { class: "muted small", text: d.rel }),
      button("Delete deal", () => remove(d, redraw), "danger small", { "data-delete-deal": d.name })),
    d.error ? h("p", { class: "help warn", text: basename(d.path) + " cannot be read: " + d.error }) : null,
    h("div", { class: "row chips", "data-deal-products": "" }, d.products.length
      ? d.products.map((p) => h("span", { class: "chip", "data-product": p.line }, p.line + " ", h("span", { class: "tag " + p.view, text: p.view === "life" ? "Life" : "Annuity" })))
      : h("span", { class: "muted small", text: "No product uses it" })),
    d.treaties.length ? h("table", { class: "data" }, h("thead", {}, h("tr", {}, h("th", { text: "Treaty" }), h("th", { text: "Form" }), h("th", { text: "Share" }), h("th", { text: "Reinsurer" }))),
      h("tbody", {}, d.treaties.map((t) => {
        const s = shareOf(t);
        return h("tr", { "data-treaty": t.name }, h("td", { class: "mono", text: t.name }), h("td", { text: formWord(t.form) }),
          h("td", { class: "num", text: s === undefined ? "varies by policy" : pct(s) }), h("td", { text: t.reinsurer ? label(t) : "—" }));
      }))) : null,
    h("div", { class: "row acts" }, opens));
}

// remove asks, naming the products, then deletes the deal: its links and
// its file.
async function remove(d, redraw) {
  const names = d.products.map((p) => p.line);
  const text = names.length === 0 ? `No product uses ${d.name}. Delete its file?`
    : names.length === 1 ? `${d.name} is used by ${names[0]}. Delete it and remove it from ${names[0]}?`
      : `${d.name} is used by ${andList(names)}. Delete it and remove it from ${countWord(names.length)}?`;
  const ok = await modal({ title: "Delete " + d.name + "?", body: h("p", { id: "delete-deal-note", text }),
    actions: [{ label: "Cancel" }, { label: "Delete deal", primary: true, value: true }] });
  if (!ok) return;
  try {
    await api.deleteDeal(d.path);
  } catch (e) {
    toast(e.message);
    return;
  }
  shell.changed();
  toast("Deleted the deal " + d.name);
  await redraw();
}
