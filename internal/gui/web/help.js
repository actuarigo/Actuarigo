// help.js: the Help (?) menu and its pages, which belong to no bar menu
// (crumbs "Help › <page>"): Quick start (#/help/quickstart, the
// documentation's quick_start.md, drawn as Product documentation draws a
// document), Replace, scale or add to the base
// (#/help/operators, web/help/operators.md), Asset file formats and External
// cash flow files (#/help/asset_formats, #/help/external_cashflows, linked
// from Assets › File formats and its wizard), Asset portfolios, Strategies
// and reinvestment and Choosing what a projection includes
// (#/help/asset_portfolios, #/help/strategies, #/help/projection_includes,
// linked from the Assets pages and Settings), Product documentation (#/help/docs, the index's
// documents that are embedded; #/help/docs/<name>, one embedded document, its ## headings in
// the rail), Keyboard shortcuts (#/help/shortcuts, from shortcuts.js) and
// About Actuarigo (a dialog). Everything is served by the app: a link out
// of the embedded files shows its target as text, never as a link. A
// document's images are the embedded ones under img/, served at
// /help/img/<file> (help.go); any other image is its alt text.

import { api } from "./api.js";
import { pages, shell } from "./shell.js";
import { menus } from "./menus.js";
import { shortcuts } from "./shortcuts.js";
import { h, modal } from "./ui.js";
import { render, cells } from "./markdown.js";
import { model } from "./model.js";

let docList = null;
// docs is the embedded documents, [{name, title, product}], read once.
const docs = async () => docList || (docList = await api.help());

const enc = (name) => name.split("/").map(encodeURIComponent).join("/");
export const docHref = (name, anchor) => "#/help/docs/" + enc(name) + (anchor ? "?s=" + encodeURIComponent(anchor) : "");

const crumbs = (...rest) => [{ label: "Help", menu: true }, ...rest];

// resolve is a relative link's file from a document in dir; null above the
// documentation's folder.
function resolve(dir, file) {
  const out = [];
  for (const p of (dir + file).split("/")) {
    if (p === "..") { if (!out.length) return null; out.pop(); }
    else if (p !== "." && p !== "") out.push(p);
  }
  return out.join("/");
}

// scrollTo brings an element of the document into view.
function scrollTo(id) {
  const el = id && document.getElementById(id);
  if (el) el.scrollIntoView({ block: "start" });
}

// linker is what a document's links become: #anchor scrolls within the
// page (its href the page's route with ?s=, for a new tab); #/route is an
// app route (the quick start); a link to an embedded file opens it in
// Help; anything else is its text followed by the target, muted.
function linker(self, dir, embedded) {
  return (target, kids) => {
    if (target.startsWith("#/")) return null;
    if (target.startsWith("#")) {
      const id = decodeURIComponent(target.slice(1));
      return h("a", { href: self + "?s=" + encodeURIComponent(id), "data-anchor": id, onclick: (e) => { e.preventDefault(); scrollTo(id); } }, kids);
    }
    if (!/^[a-z][a-z0-9+.-]*:/i.test(target)) {
      const [file, frag] = target.split("#");
      const name = resolve(dir, file);
      if (name && embedded.has(name)) return h("a", { href: docHref(name, frag) }, kids);
    }
    return h("span", { class: "md-offline" }, kids, " ", h("code", { class: "muted", text: target }));
  };
}

// atQuery scrolls to the route's ?s= once the page is drawn.
function atQuery() {
  const s = new URLSearchParams(location.hash.split("?")[1] || "").get("s");
  if (s) requestAnimationFrame(() => scrollTo(s));
}

// appPage registers one of the app's own help pages (web/help/<file>).
function appPage(id, label, file) {
  pages.register(id, async ({ shown }) => {
    shell.setCrumbs(crumbs({ label }));
    const doc = await api.help(file, "app");
    if (!shown()) return;
    shell.main().append(h("article", { class: "card helpdoc" }, render(doc.text, { link: linker("#/" + id, "", new Set()) })));
    atQuery();
  });
}
pages.register("help/quickstart", () => docPage("quick_start.md", crumbs({ label: "Quick start" })));
appPage("help/operators", "Replace, scale or add to the base", "operators.md");
appPage("help/asset_formats", "Asset file formats", "asset_formats.md");
appPage("help/external_cashflows", "External cash flow files", "external_cashflows.md");
appPage("help/asset_portfolios", "Asset portfolios", "asset_portfolios.md");
appPage("help/strategies", "Reinvestment strategies", "strategies.md");
appPage("help/projection_includes", "Choosing what a projection includes", "projection_includes.md");

pages.register("help/docs", async ({ args }) => (args.length ? docPage(args.join("/")) : listPage()));

// listPage is the index's table of documents (its "## Documents"), in its
// order: each row whose document the app embeds, linked to it, with what
// the index says it holds. A row for a document not written yet, or one
// the menu does not show, is left out.
async function listPage() {
  const shown = shell.opened();
  shell.setCrumbs(crumbs({ label: "Product documentation" }));
  const [list, index] = await Promise.all([docs(), api.help("README.md")]);
  if (!shown()) return;
  const byName = Object.fromEntries(list.map((d) => [d.name, d]));
  const lines = index.text.split("\n");
  const at = lines.findIndex((l) => /^##\s+Documents\s*$/.test(l));
  const rows = [];
  if (at >= 0) {
    let i = at + 1;
    while (i < lines.length && !lines[i].trim().startsWith("|")) i++;
    for (i += 2; i < lines.length && lines[i].trim().startsWith("|"); i++) {
      const r = cells(lines[i]);
      const m = (r[0] || "").match(/\]\(([^)#]+)/);
      const d = m && byName[resolve("", m[1])];
      if (d) rows.push([d, (r[1] || "").replace(/<!--.*?-->/g, "").trim()]);
    }
  }
  shell.main().append(h("section", { class: "card section helpdoc" },
    h("header", {}, h("h2", { text: "Product documentation" })),
    h("p", { class: "muted", text: "What the model calculates, product by product, the valuation bases and the assets, and their limitations." }),
    h("div", { class: "md-tablewrap" }, h("table", { class: "md-table helplist" },
      h("thead", {}, h("tr", {}, h("th", { text: "Document" }), h("th", { text: "What it holds" }))),
      h("tbody", {}, rows.map(([d, holds]) => h("tr", { "data-products": d.product || "", "data-doc": d.name },
        h("td", {}, h("a", { href: docHref(d.name), text: d.title })), h("td", { text: holds })))))),
    byName["README.md"] ? h("p", {}, h("a", { href: docHref("README.md"), text: "The documentation's index" })) : null));
}

// imager is what a document's images become: an image under img/ beside
// the documents, from the app; any other, its alt text (null).
function imager(dir) {
  return (target, alt) => {
    if (/^[a-z][a-z0-9+.-]*:/i.test(target)) return null;
    const name = resolve(dir, target);
    if (!name || !/^img\/[A-Za-z0-9_.-]+\.png$/.test(name)) return null;
    return h("img", { class: "md-img", src: "/help/" + name, alt, loading: "lazy" });
  };
}

// docPage is one embedded document, its ## headings in the rail (the rail
// search filters them); at, the crumbs when it is not opened from Product
// documentation (the Quick start).
async function docPage(name, at) {
  const shown = shell.opened();
  const [list, doc] = await Promise.all([docs(), api.help(name)]);
  if (!shown()) return;
  const embedded = new Set(list.map((d) => d.name));
  const title = (list.find((d) => d.name === name) || {}).title || name;
  shell.setCrumbs(at || crumbs({ label: "Product documentation", href: "#/help/docs" }, { label: title }));
  const dir = name.includes("/") ? name.slice(0, name.lastIndexOf("/") + 1) : "";
  const self = at ? "#" + location.hash.slice(1).split("?")[0] : docHref(name);
  const article = h("article", { class: "card helpdoc" }, render(doc.text, { link: linker(self, dir, embedded), image: imager(dir) }));
  shell.main().append(article);
  const heads = [...article.querySelectorAll("h2")].map((el) => ({ id: el.id, label: el.textContent }));
  let first = true;
  const rail = (q) => {
    const words = q.toLowerCase().split(/\s+/).filter(Boolean);
    shell.rail({ sections: heads.filter((s) => words.every((w) => s.label.toLowerCase().includes(w))), query: q, onSearch: rail, keepSearch: !first, placeholder: "Search headings…" });
    first = false;
  };
  rail("");
  atQuery();
}

pages.register("help/shortcuts", async () => {
  shell.setCrumbs(crumbs({ label: "Keyboard shortcuts" }));
  shell.main().append(h("section", { class: "card section" },
    h("header", {}, h("h2", { text: "Keyboard shortcuts" })),
    h("table", { class: "rules shortcuts" },
      h("thead", {}, h("tr", {}, h("th", { text: "Keys" }), h("th", { text: "What it does" }), h("th", { text: "Where" }))),
      h("tbody", {}, shortcuts.list.map((s) => h("tr", {}, h("td", {}, h("kbd", { text: s.keys })), h("td", { text: s.what }), h("td", { class: "muted", text: s.where })))))));
});

async function about() {
  const a = (await api.state()).about || {};
  await modal({ title: "About Actuarigo", body: h("div", { class: "stack about" },
    h("p", {}, h("strong", { text: "Actuarigo " + (a.version || "dev") })),
    a.build ? h("p", { class: "muted", id: "about-build", text: a.build }) : null,

    a.copyright ? h("p", { text: a.copyright }) : null,
    a.license ? h("p", { class: "muted", text: a.license }) : null,
    a.notices ? h("p", { class: "muted", text: a.notices }) : null) });
}

// productDocs opens the document of the product page open now, else the
// list (also for a product with no document yet).
async function productDocs() {
  let to = "#/help/docs";
  const m = location.hash.match(/^#\/product\/([^?/]+)/);
  if (m) {
    const name = decodeURIComponent(m[1]);
    const line = await model(true).then((md) => md.lines.find((l) => l.name === name)).catch(() => null);
    const doc = line && (await docs()).find((d) => d.product && d.product === line.product);
    if (doc) to = docHref(doc.name);
  }
  location.hash = to;
}

menus.help([
  { id: "help/quickstart", label: "Quick start", description: "Open the starter model, run it, and start a model of your own" },
  { id: "help/operators", label: "Replace, scale or add to the base", description: "Sensitivities that set a number, or scale or add to the base's" },
  { id: "help/docs", label: "Product documentation", description: "What the model calculates, product by product", run: productDocs },
  { id: "help/shortcuts", label: "Keyboard shortcuts" },
  { id: "help/about", label: "About Actuarigo", description: "Version and license", href: "#", run: about },
]);
