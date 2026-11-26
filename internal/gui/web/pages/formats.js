// pages/formats.js: Liabilities › File formats: a card per in-force layout
// (the projection's inforce/ folder and any a line names elsewhere), used
// ones first: its name, file, the lines using it, and a table of where each
// field is read and how (GET /api/layouts, read by the engine's own layout
// loader). The optional fields it leaves out are listed with what they then
// are, and what its lines' assumptions vary by that it does not read. A
// format is set up from its product's Policies › In-force file page and
// the input pages that read its columns (UI01_6a: the wizard's product
// steps are gone): a card's Edit format opens its first product's
// In-force file page, as do the old wizard routes
// (#/liabilities/formats/new?line=, /edit?layout=); Remove deletes a
// format no line uses, and on a used one says which lines use it
// (remove.js); under Advanced, Edit as text.
//
// Assets › File formats, the same for asset layouts: a card per layout in
// the model's formats/assets/ folder (its name, what it holds, the files
// read through it, "used by: <portfolio> (file)", where each field is read),
// each with Edit format (the same wizard, #/assets/formats/edit),
// Duplicate and Remove (which, while a file is read through it, says who
// reads it); New file format… asks what the file holds first (the wizard
// then shows it, fixed); and the built-in layouts of the
// legacy files, listed as Built in, read only (GET /api/layouts/assets).

import { api } from "../api.js";
import { h, button, toast, modal, basename, dirname, fill, editText } from "../ui.js";
import { pages, shell, reroute } from "../shell.js";
import { menus } from "../menus.js";
import { model } from "../model.js";
import { openWizard, needsList, recordChoices } from "./layoutwizard.js";

// inforceHref is a product's Policies › In-force file page.
const inforceHref = (line) => "#/product/" + encodeURIComponent(line) + "/policies/inforce";
import { removeLayout, removeButton } from "./remove.js";
import { incomeNote } from "./holdings.js";

const cap = (s) => (s ? s[0].toUpperCase() + s.slice(1) : s);

function fileLine(l) {
  if (l.file_type === "fixed_width") return "Fixed width";
  return `Delimited (${l.delimiter}), ${l.header ? "with a header row" : "no header row"}`;
}

async function editLayout(path) {
  const res = await editText(path, "inforce_layout");
  if (!res) return;
  if (!res.ok) shell.banner("bad", "Saved, but the file format does not load:", res.errors);
  else toast("Saved");
  shell.changed();
  reroute();
}

function card(m, l) {
  const byName = Object.fromEntries(m.lines.map((x) => [x.name, x]));
  const users = l.lines.length ? l.lines.map((n) => h("span", { class: "user" }, h("a", { href: "#/product/" + encodeURIComponent(n), text: n }), " ",
    byName[n] ? h("span", { class: "tag", text: m.productLabel(byName[n].product) }) : null)) : [h("span", { class: "muted", text: "no product" })];
  const table = l.error ? h("div", { class: "banner bad", text: l.error }) : h("div", { class: "fmtwrap" }, h("table", { class: "rules fmt" },
    h("thead", {}, h("tr", {}, ["Field", "From", "Read as"].map((t) => h("th", { text: t })))),
    h("tbody", {}, l.fields.map((f) => h("tr", { "data-field": f.field },
      h("td", { title: cap(f.help) }, f.label, shell.advanced ? h("div", { class: "key mono small", text: f.field }) : null),
      h("td", { class: "mono small", text: f.source }),
      h("td", { class: "small" }, f.extras.length ? f.extras.join("; ") : h("span", { class: "faint", text: "as written" })))))));
  const missing = !l.error && l.missing.length ? h("details", { class: "missing" }, h("summary", { class: "small", text: `Not in this file (${l.missing.length} optional fields), so:` }),
    h("ul", { class: "plain small" }, l.missing.map((f) => h("li", { "data-field": f.field, title: cap(f.help) }, h("span", { text: f.label + ": " }), h("span", { class: "muted", text: f.default }))))) : null;
  return h("section", { class: "card fmtcard", id: "layout-" + basename(l.path), "data-path": l.path, "data-name": l.name || "" },
    h("header", { class: "row" },
      h("div", { class: "grow" }, h("h2", { text: l.name || basename(l.path) }), h("div", { class: "muted small" }, h("span", { class: "mono", text: basename(l.path) }), l.error ? "" : " · " + fileLine(l))),
      l.error || !l.lines.length ? null : button("Edit format", () => (location.hash = inforceHref(l.lines[0])), "primary", { "data-edit": l.path }),
      shell.advanced ? button("Edit as text", () => editLayout(l.path), "small") : null,
      removeButton(async () => { if (await removeLayout(l.path, l.name)) reroute(); }, { "data-remove": l.path })),
    h("div", { class: "small users" }, h("span", { class: "muted", text: "Used by " }), users),
    l.needs && l.needs.length ? h("div", { class: "banner warn needs" }, h("strong", { text: "Its products' assumptions use what it does not read:" }), needsList(l.needs)) : null,
    table, missing);
}

// The menu item says how many formats lack what their lines' assumptions
// vary by.
menus.status("liabilities/formats", async () => {
  const r = await api.layouts(true); // quiet: a status read (none with no model open)
  const n = r.layouts.filter((l) => l.needs && l.needs.length).length;
  if (!n) return { tags: [] };
  const text = n === 1 ? "1 format is missing fields its assumptions use" : `${n} formats are missing fields their assumptions use`;
  return { tags: [{ text, kind: "warn" }], attention: text };
});

pages.register("liabilities/formats", async ({ args }) => {
  if (args[0] === "new" || args[0] === "edit") {
    // The wizard's old routes: the product's In-force file page (line=, or
    // the first product reading the layout), else this list.
    const q = new URLSearchParams(location.hash.split("?")[1] || "");
    let to = q.get("line") ? inforceHref(q.get("line")) : "";
    if (!to && q.get("layout")) {
      const r = await api.layouts().catch(() => ({ layouts: [] }));
      const l = (r.layouts || []).find((x) => x.path === q.get("layout"));
      if (l && l.lines.length) to = inforceHref(l.lines[0]);
    }
    shell.replaceRoute(to || "#/liabilities/formats");
    reroute();
    return;
  }
  const main = shell.main();
  shell.setCrumbs([]);
  shell.offerAdvanced();
  shell.setActions([]);
  fill(main, h("p", { class: "muted", text: "Opening…" }));
  const [m, r] = await Promise.all([model(), api.layouts()]);
  const list = [...r.layouts.filter((l) => l.lines.length), ...r.layouts.filter((l) => !l.lines.length)];
  fill(main, h("div", { class: "stack" }, list.length ? list.map((l) => card(m, l)) : h("p", { class: "muted", text: "No in-force file formats yet: a product's Policies › In-force file page sets one up from its file." })));
  const want = new URLSearchParams(location.hash.split("?")[1] || "").get("layout");
  const target = want && [...main.querySelectorAll(".card.fmtcard")].find((c) => c.dataset.path === want);
  if (target) { target.classList.add("target"); target.scrollIntoView({ block: "start" }); }
  const off = shell.onAdvanced(reroute);
  return { leave: off };
});

// usedBy is who reads files through an asset layout.
const usedBy = (l) => (l.used_by.length ? l.used_by.map((u) => h("span", { class: "user" },
  u.portfolio ? h("a", { href: "#/portfolio/" + encodeURIComponent(u.portfolio), text: u.portfolio }) : h("a", { href: "#/strategy/" + encodeURIComponent(u.strategy), text: "strategy " + u.strategy }),
  " ", h("span", { class: "muted", text: `(${u.file})` }))) : [h("span", { class: "muted", text: "no portfolio" })]);

// duplicateAssetLayout copies an asset layout under a new name, beside it.
async function duplicateAssetLayout(l) {
  const input = h("input", { type: "text", value: (l.name || basename(l.path).replace(/\.yaml$/, "")) + " (copy)", "aria-label": "Name" });
  const ok = await modal({ title: "Duplicate " + (l.name || l.file), body: h("label", { class: "field" }, h("span", { class: "label", text: "Name" }), input),
    actions: [{ label: "Cancel" }, { label: "Duplicate", primary: true, value: true, run: () => { if (!input.value.trim()) { toast("Give it a name", "bad"); return false; } } }] });
  if (!ok) return;
  const name = input.value.trim();
  const file = name.toLowerCase().replace(/[^a-z0-9]+/g, "_").replace(/^_+|_+$/g, "") + ".yaml";
  const r = await api.file(l.path);
  const text = /^name:.*$/m.test(r.content) ? r.content.replace(/^name:.*$/m, "name: " + JSON.stringify(name)) : "name: " + JSON.stringify(name) + "\n" + r.content;
  const res = await api.saveFile(dirname(l.path) + "/" + file, text, "asset_layout");
  if (res && res.ok === false) { shell.banner("bad", "Not added:", res.errors); return; }
  shell.changed();
  toast("Added " + file);
  reroute();
}

// newAssetFormat asks what the file holds, then opens the wizard.
async function newAssetFormat() {
  const cats = await api.layoutCatalogues();
  const records = cats.catalogues.filter((c) => c.asset);
  let rec = records[0].record;
  const ok = await modal({ title: "New file format", body: h("div", { class: "stack" }, h("p", { text: "What does the file hold?" }),
    recordChoices(records, rec, "record", (r) => (rec = r), cats.red_line)),
  actions: [{ label: "Cancel" }, { label: "Next", primary: true, value: true }] });
  if (ok) location.hash = "#/assets/formats/new?record=" + encodeURIComponent(rec);
}

// assetCard is an asset layout: a file's, with Edit format, Duplicate and
// Remove, or a built-in one, read only, with its YAML.
function assetCard(l) {
  const table = l.error ? h("div", { class: "banner bad", text: l.error }) : h("div", { class: "fmtwrap" }, h("table", { class: "rules fmt" },
    h("thead", {}, h("tr", {}, ["Field", "From", "Read as"].map((t) => h("th", { text: t })))),
    h("tbody", {}, l.fields.map((f) => h("tr", { "data-field": f.field },
      h("td", { title: f.help }, f.label, shell.advanced ? h("div", { class: "key mono small", text: f.field }) : null),
      h("td", { class: "mono small", text: f.source }),
      h("td", { class: "small" }, f.extras.length ? f.extras.join("; ") : h("span", { class: "faint", text: "as written" })))))));
  return h("section", { class: "card fmtcard", id: "asset-layout-" + l.file, "data-path": l.path || "", "data-builtin": l.builtin ? l.file : null },
    h("header", { class: "row" },
      h("div", { class: "grow" }, h("h2", { text: l.name || l.file }), h("div", { class: "muted small" },
        l.kind ? h("span", { class: "tag", "data-record": l.record, text: l.kind }) : null, " ", h("span", { class: "mono", text: l.builtin ? "built in: " + l.file : l.file }),
        l.file_type === "fixed_width" ? " · Fixed width" : "")),
      l.builtin ? h("span", { class: "tag grey", text: "Built in" })
        : l.error ? null : button("Edit format", () => (location.hash = "#/assets/formats/edit?layout=" + encodeURIComponent(l.path)), "primary", { "data-edit": l.path }),
      l.builtin || l.error ? null : button("Duplicate", () => duplicateAssetLayout(l), "small", { "data-duplicate": l.path }),
      l.builtin ? null : removeButton(async () => { if (await removeLayout(l.path, l.name, true)) reroute(); }, { "data-remove": l.path })),
    l.builtin ? null : h("div", { class: "small users" }, h("span", { class: "muted", text: "Used by " }), usedBy(l)),
    table, l.builtin ? h("details", {}, h("summary", { class: "small", text: "The file format as text" }), h("pre", { class: "mono small", text: l.text })) : null);
}

pages.register("assets/formats", async ({ args }) => {
  if (args[0] === "new" || args[0] === "edit") {
    const q = new URLSearchParams(location.hash.split("?")[1] || "");
    return openWizard({ edit: args[0] === "edit" ? q.get("layout") : "", query: q });
  }
  const main = shell.main();
  shell.setCrumbs([]);
  shell.offerAdvanced();
  shell.setActions([button("New file format…", newAssetFormat, "primary", { id: "new-asset-format" })]);
  fill(main, h("p", { class: "muted", text: "Opening…" }));
  const [r, list] = await Promise.all([api.assetLayouts(), api.portfolios().catch(() => null)]);
  fill(main, h("div", { class: "stack" }, incomeNote(list),
    h("p", { class: "muted small" }, "How the bond holdings, external assets, external cash flow and what-it-buys files are read. ",
      h("a", { href: "#/help/asset_formats", text: "Asset file formats" }), " · ", h("a", { href: "#/help/external_cashflows", text: "External cash flow files" })),
    r.layouts.length ? r.layouts.map(assetCard) : h("p", { class: "muted", id: "no-asset-formats", text: "No asset file formats yet: New file format… sets one up from a sample file." }),
    h("h2", { text: "Built-in formats" }),
    h("p", { class: "muted small", text: "Holdings, cash flow and what-it-buys CSVs whose headers are Actuarigo's own column names are read through these. They cannot be changed." }),
    r.builtin.map(assetCard)));
  const want = new URLSearchParams(location.hash.split("?")[1] || "").get("layout");
  const target = want && [...main.querySelectorAll(".card.fmtcard")].find((c) => c.dataset.path === want);
  if (target) { target.classList.add("target"); target.scrollIntoView({ block: "start" }); }
  const off = shell.onAdvanced(reroute);
  return { leave: off };
});
