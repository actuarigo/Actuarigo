// pages/portfolios.js: Assets › Portfolios, as Liabilities ›
// Products and assumptions is for lines: a card per portfolio of the model
// (its name, tags, holdings by kind, par and book value, the projections
// that select it) with Open, Duplicate and Remove, tag filter chips over
// them, and + New portfolio (a name, tags, and its assumptions blank, a
// copy of another portfolio's or based on it: a file that extends it). A
// portfolio exists as soon as it is created: listed as "no holdings yet"
// and left out of runs until a holdings file loads. With none, the page
// offers + New portfolio and the starter portfolio.
//
// The portfolio page (#/portfolio/<name>[/<section>], AM5a, AC2a): the
// kit's frame and an index of three sections, one per page. Classes (the
// default; the old Holdings): its tags (editable), the projections using it
// and the file it is based on, the page's one note (holdings.js incomeNote;
// the yellow line is on the structured classes' pages, AC3c), its asset classes as list rows (name;
// type and record count), each opening its class page, with Add class (New
// asset class, this portfolio chosen; a new portfolio opens it at once).
// The holdings files and the holdings table are each class's Holdings page
// and Assets › Holdings files' (AC4). Ratings and defaults (the rating scheme
// and the default method, one for every portfolio a projection selects)
// and Sales (sale priority): its assumptions file's section of that name
// in the schema-driven form (overrides mode for a file that extends
// another), sale priority varying by holding through the varies-by
// control, by kind, rating, sector, portfolio and the attributes its
// holdings formats declare; Advanced keys on Ratings and defaults. The
// per-holding keys are each class's (pages/classes.js); an old route to a
// section that moved there goes to the class page (classes.js's
// redirect). An old link (?s=holdings, ?s=field-<key>) lands on the
// section holding it.

import { api } from "../api.js";
import { withKept } from "../keptfiles.js";
import { askName } from "../model.js";
import { h, button, modal, toast, basename, field, fill, money } from "../ui.js";
import { pages, shell, reroute } from "../shell.js";
import { menus } from "../menus.js";
import { openDocument } from "./doc.js";
import { removePortfolio, removeButton, whileRunning } from "./remove.js";
import { heldText, incomeNote, portfolioRecords, rowsNote, yellowCount } from "./holdings.js";
import { listRows } from "../kit.js";
import { model } from "../model.js";
import { newAssetClass, recordsWord } from "./classes.js";
import { ruleWords } from "../salepriority.js";
import { sectionNav } from "./sectioned.js";
import { tagChips, tagFilter, tagsInput, TAG } from "../tags.js";

// named are the name dialog's rules for a new portfolio: not one of the
// model's portfolios, nor a name the engine reserves (from the server).
const named = (list) => ({ taken: list.portfolios.map((p) => p.name), reserved: list.reserved.portfolio, why: "it names a sector or an output column" });

// newPortfolio asks for a name, tags and how its assumptions start, creates
// it and opens its page at its holdings.
async function newPortfolio(list) {
  const names = list.portfolios.map((p) => p.name);
  let tags = [], start = "blank", from = names[0] || "";
  const fromBox = h("div", { class: "hidden" }, names.length ? field({ name: "Portfolio", kind: "choice", options: names }, from, (v) => (from = v)) : null);
  const after = [
    h("label", { class: "field" }, h("span", { class: "label", text: "Tags" }), tagsInput([], (t) => (tags = t)),
      h("div", { class: "help", text: "Labels to select by under Assets on a projection's page: a treaty, a legal entity. Optional." })),
    h("div", { class: "field" }, h("span", { class: "label", text: "Assumptions" }),
      field({ name: "Assumptions", kind: "choice", options: names.length ? ["blank", "copy of…", "based on…"] : ["blank"] }, "blank", (v) => { start = v; fromBox.classList.toggle("hidden", v === "blank"); }),
      fromBox,
      h("div", { class: "help", text: "Blank: the defaults (no expense, no defaults). Copy of…: a file of its own, starting as that portfolio's. " +
        "Based on…: a file of its own that inherits every value from that portfolio's, so only what differs is set." }))];
  const n = await askName({ title: "New portfolio", ...named(list), id: "portfolio-name", placeholder: "treaty_a_fw", after,
    check: () => (tags.some((t) => !TAG.test(t)) ? "Tags may use only letters, digits, _ and -" : "") });
  if (!n) return;
  const r = await api.changePortfolios({ action: "create", name: n, tags, start: { "copy of…": "copy", "based on…": "extend" }[start] || "blank", from });
  if (!r.ok) { shell.banner("bad", "Not created:", r.errors); return; }
  shell.changed();
  toast("Created " + n);
  location.hash = "#/portfolio/" + encodeURIComponent(n) + "?s=holdings&add=1";
}

// duplicate makes a second portfolio: its own copy of the assumptions, the
// same file, or a file that extends them. Its holdings files are not
// copied.
async function duplicate(list, p) {
  let how = "copy";
  const after = [
    h("div", { class: "field" }, h("span", { class: "label", text: "Assumptions" }),
      field({ name: "Assumptions", kind: "choice", options: ["copy", "share", "extend"] }, "copy", (v) => (how = v)),
      h("div", { class: "help", text: "Copy: a file of its own, starting as this portfolio's. Share: both read this portfolio's file. " +
        "Extend: a file of its own that inherits every value from this portfolio's, so only what differs is set." })),
    h("p", { class: "banner info small", text: "Its holdings files are not copied: the new portfolio starts with none. Add its own on its page." })];
  const n = await askName({ title: "Duplicate " + p.name, initial: p.name + "_2", ...named(list), id: "portfolio-name", placeholder: "treaty_a_fw", action: "Duplicate", after });
  if (!n) return;
  const r = await api.changePortfolios({ action: "duplicate", from: p.name, name: n, how });
  if (!r.ok) { shell.banner("bad", "Not duplicated:", r.errors); return; }
  shell.changed();
  toast("Added " + n);
  reroute();
}

// startStarter copies the starter portfolio and strategy beside the model
// (POST /api/assets/starter) and opens its page.
async function startStarter() {
  const ok = await modal({ title: "Start from the starter portfolio?", body: h("div", { class: "stack" },
    h("p", { text: "A small made-up portfolio (a dozen rated bonds, their file format and assumptions) and a strategy (a cash account and two bonds it buys by fixed shares) are copied beside the model, the holdings valued at the projection's valuation date." }),
    h("p", { text: "This projection then runs the strategy, and its financial statements earn the portfolio's projected income instead of a fixed rate." })),
  actions: [{ label: "Cancel" }, { label: "Start", primary: true, value: true }] });
  if (!ok) return;
  const r = await withKept((choice) => api.startAssets(choice), { label: "Folder",
    use: "Use these files: the starter is set up on them as they are, and any of its files that are missing are copied again.",
    save: "Or copy the whole starter into a new folder of the model:" });
  if (r.canceled) return;
  if (!r.ok) { shell.banner("bad", "Not added:", r.errors); return; }
  shell.changed();
  toast("Added the starter portfolio");
  location.hash = "#/portfolio/" + encodeURIComponent(r.portfolio);
}

function card(list, p) {
  return h("article", { class: "pcard", "data-portfolio": p.name, "data-tags": p.tags.join(" ") },
    h("div", { class: "title" }, h("a", { href: "#/portfolio/" + encodeURIComponent(p.name), text: p.name }), ...tagChips(p.tags)),
    h("div", { class: "feats" }, p.complete ? h("span", { class: "small held", text: heldText(p) }) : h("span", { class: "tag warn", title: "Left out of runs until it has a holdings file that loads", text: p.incomplete }),
      p.errors.length ? h("span", { class: "tag warn", title: p.errors.join("\n"), text: "does not load" }) : null, yellowCount(p)),
    h("div", { class: "meta" },
      p.complete ? h("div", { class: "small" }, `Par ${money(p.par)} · book ${money(p.book)}`) : null,
      h("div", { class: "small muted used" }, p.used_by.length ? `in ${p.used_by.length} ${p.used_by.length === 1 ? "projection" : "projections"}` : "in no projection")),
    h("div", { class: "acts" }, button("Open", () => (location.hash = "#/portfolio/" + encodeURIComponent(p.name)), "primary small"),
      button("Duplicate", () => duplicate(list, p), "small", { "data-duplicate": p.name }),
      whileRunning(removeButton(async () => { if (await removePortfolio(p.name)) reroute(); }, { "data-remove": p.name }))));
}

// Portfolios and assumptions' status in the menu: the portfolios not run
// (incomplete) and those that do not load.
menus.status("assets/portfolios", async () => {
  const list = await api.portfolios(true);
  const tags = [];
  const bad = list.portfolios.filter((p) => p.complete && p.errors.length).map((p) => p.name);
  const incomplete = list.portfolios.filter((p) => !p.complete).map((p) => p.name);
  if (bad.length) tags.push({ text: `${bad.length} do not load`, kind: "warn", title: bad.join(", ") });
  if (incomplete.length) tags.push({ text: `${incomplete.length} incomplete`, kind: "warn", title: incomplete.join(", ") });
  const n = bad.length + incomplete.length;
  return { tags, attention: n ? (n === 1 ? "1 portfolio needs attention" : `${n} portfolios need attention`) : "" };
});

pages.register("assets/portfolios", async ({ shown }) => {
  const main = shell.main();
  shell.setCrumbs([]);
  fill(main, h("p", { class: "muted", text: "Reading the portfolios…" }));
  const list = await api.portfolios();
  if (!shown()) return;
  shell.setActions([button("New portfolio…", () => newPortfolio(list), "primary", { id: "new-portfolio" })]);
  const help = h("p", { class: "muted small" }, "Each portfolio is its holdings files and its assumptions. A projection pools the portfolios it selects (by name or tag, under Assets on its page) and runs one strategy. ",
    h("a", { href: "#/help/asset_portfolios", text: "Asset portfolios" }));
  if (!list.portfolios.length) {
    fill(main, h("h1", { text: "Asset portfolios" }), incomeNote(list), help,
      h("div", { class: "card stack", id: "no-portfolios" }, h("p", { text: "No asset portfolios yet: New portfolio… sets one up, or start from the starter portfolio." }),
        h("div", { class: "row" }, button("New portfolio…", () => newPortfolio(list), "primary"), button("Start from the starter portfolio", startStarter, "", { id: "start-starter" }))));
    return;
  }
  const cards = list.portfolios.map((p) => card(list, p));
  const chips = tagFilter("actuarigo.portfolioTags", list.tags, (t) => (t ? list.portfolios.filter((p) => p.tags.includes(t)).length : list.portfolios.length),
    (t) => cards.forEach((c, i) => c.classList.toggle("hidden", t !== "all" && !list.portfolios[i].tags.includes(t))));
  fill(main, h("div", { class: "row" }, h("h1", { class: "grow", text: "Asset portfolios" })), incomeNote(list), help, chips, h("div", { class: "cards" }, cards));
});

// ---- the portfolio page ------------------------------------------------------

// holdingSummary is what varies.js offers a portfolio's rules on: the
// holding conditions and its formats' attributes, every one open; no_file
// when it has no holdings file to read values from.
export const holdingSummary = (schema, p) => {
  const dims = {};
  for (const d of [...(schema.holding_rule_dims || []), ...p.attributes]) dims[d] = { count: 2, values: [], many: true };
  return { dims, attr_names: p.attributes, unmapped: [], no_file: !p.files.some((f) => f.role === "holdings") };
};

// header is the portfolio page's top: tags (saved as they are typed and
// left), who uses it, what it is based on.
function header(list, p) {
  let tags = p.tags;
  const save = () => {
    const submitted = [...tags];
    return shell.queueSave(() => write(submitted));
  };
  const write = async (submitted) => {
    if (submitted.join(",") === p.tags.join(",")) return;
    if (submitted.some((t) => !TAG.test(t))) { toast("Tags may use only letters, digits, _ and -", "bad"); return; }
    const r = await api.changePortfolios({ action: "set_tags", name: p.name, tags: submitted });
    if (!r.ok) { shell.banner("bad", "Tags not saved:", r.errors); return; }
    p.tags = submitted;
    shell.changed();
    if (tags.join(",") === submitted.join(",")) toast("Saved the tags");
  };
  const base = p.based_on ? list.portfolios.find((x) => x.assumptions === p.based_on) : null;
  return h("section", { class: "card portfoliohead", id: "portfolio-head" },
    h("div", { class: "fields" },
      h("label", { class: "field" }, h("span", { class: "label", text: "Tags" }), tagsInput(tags, (t) => (tags = t), { id: "portfolio-tags", onchange: save }),
        h("div", { class: "help", text: "Labels to select by (a treaty, a legal entity); they change no number." }))),
    h("p", { class: "small", id: "used-by" }, h("span", { class: "muted", text: "Used by " }),
      p.used_by.length ? p.used_by.join(", ") : h("span", { class: "muted", text: "no projection" }),
      p.sensitivities.length ? h("span", { class: "muted", text: ` · changed by sensitivities ${p.sensitivities.join(", ")}` }) : null),
    p.based_on ? h("p", { class: "small", id: "based-on-portfolio" }, "Based on ", base ? h("a", { href: "#/portfolio/" + encodeURIComponent(base.name), text: base.name }) : h("code", { text: basename(p.based_on) })) : null);
}

// belongsTo is the portfolio's "Belongs to" row (ST3a): its entity and
// block, leading to the block's view; it fills in when the answer arrives.
function belongsTo(name) {
  const box = h("div", { id: "portfolio-belongs-to" });
  api.structurePortfolio(name).then((r) => {
    if (!r || !r.text) return;
    fill(box, h("section", { class: "kgroup", "data-group": "Belongs to" }, listRows({ name: "belongs-to", items: [{ name: "Belongs to", line: r.small, state: r.text, href: r.href }] })));
  }, () => {});
  return box;
}

// The portfolio page's sections, in index order: id (the route's), the
// title, and the assumptions file's sections each draws (Classes, the
// page's own, none).
const SECTIONS = [["classes", "Classes", []], ["ratings", "Ratings and defaults", ["Ratings and defaults"]], ["sales", "Sales", ["Sales and calls"]]];
const ADVANCED = "Advanced";

const sectionHref = (name, id) => "#/portfolio/" + encodeURIComponent(name) + "/" + id;

// sectionOfKey is the page section drawing an assumptions key (Advanced's
// on Ratings and defaults), "" for none.
function sectionOfKey(schema, key) {
  const f = schema.kinds.portfolio.fields.find((x) => x.key === key || key.startsWith(x.key + "."));
  if (!f) return "";
  const s = SECTIONS.find(([, , secs]) => secs.includes(f.section));
  return s ? s[0] : f.section === ADVANCED ? "ratings" : "";
}

// classesGroup is Classes' list: a row per class (its name; its type and
// record count), each opening its class page, and Add class.
function classesGroup(p, onAdd) {
  const items = (p.classes || []).map((c) => ({ name: c.name, line: (c.type_label || c.type) + (c.exists ? " · " + recordsWord(c.records) : " · no holdings file yet"),
    href: "#/asset/" + encodeURIComponent(c.name) }));
  return h("section", { class: "kgroup", id: "portfolio-classes", "data-group": "Classes" }, listRows({ name: "classes", items, addLabel: "Add class", onAdd }));
}

pages.register("portfolio", async ({ args, shown }) => {
  const name = args[0];
  const main = shell.main();
  fill(main, h("p", { class: "muted", text: "Opening…" }));
  const [list, schema] = await Promise.all([api.portfolios(), api.schema(), portfolioRecords()]);
  if (!shown()) return;
  const p = list.portfolios.find((x) => x.name === name);
  shell.setCrumbs([{ label: name }]);
  if (!p) { fill(main, h("p", { class: "muted" }, `The model has no portfolio ${name}. `, h("a", { href: "#/assets/portfolios", text: "Portfolios" }))); return; }
  const q = new URLSearchParams(location.hash.split("?")[1] || "");
  // An old link: ?s=holdings, ?s=field-<key>, a section's old id.
  const s0 = q.get("s") || "";
  let sec = args[1] === "holdings" ? "classes" : args[1] || "";
  if (!sec && s0.startsWith("field-")) sec = sectionOfKey(schema, s0.slice(6));
  if (!SECTIONS.some(([id]) => id === sec)) sec = "classes";
  // A sale priority rule's page (sales/<n>, SN3a).
  let sub = sec === "sales" && /^\d+$/.test(args[2] || "") ? args[2] : "";
  if (args[1] !== sec && (args[1] || sec !== "classes")) shell.replaceRoute(sectionHref(name, sec) + (s0 ? "?s=" + encodeURIComponent(s0) : ""));
  const [, title] = SECTIONS.find(([id]) => id === sec);
  const crumbs = [{ label: name, href: sectionHref(name, "classes") }, { label: title, href: sub ? sectionHref(name, sec) : null }];
  const rail = () => SECTIONS.map(([id, t]) => ({ id, label: t, href: sectionHref(name, id), active: id === sec }));
  const railProduct = { name, type: "Asset portfolio" };
  if (sec === "classes") {
    const add = async () => newAssetClass(await model(), list, { portfolio: name });
    const frame = shell.frame({ crumbs, title });
    fill(frame.body, header(list, p), belongsTo(name), classesGroup(p, add));
    frame.notes.append(incomeNote(list) || rowsNote(p) || "");
    fill(main, frame.el);
    shell.rail({ sections: rail(), product: railProduct });
    // A new portfolio (?add=1): its first class, through New asset class.
    if (q.get("add") === "1" && !(p.classes || []).length) add();
    return;
  }
  if (!p.assumptions) {
    const frame = shell.frame({ crumbs, title });
    fill(frame.body, h("p", { class: "muted", text: "This portfolio names no assumptions file." }));
    fill(main, frame.el);
    shell.rail({ sections: rail(), product: railProduct });
    return;
  }
  // Its sections on the kit, as a stress draws them (schema.portfolio_layout:
  // sale priority's rules a list, each rule a sub-page; SN3a).
  const layout = schema.portfolio_layout;
  // frameAt is the frame of Sales or of rule n (its title the rule in
  // words, from the rules as the page holds them, saved or not).
  const frameAt = (n, rules) => {
    if (!n) return { crumbs: [crumbs[0], { label: title }], title, back: null };
    const ruleTitle = Array.isArray(rules) && rules[Number(n)] ? ruleWords(rules[Number(n)], { schema }, Number(n) === rules.length - 1 && rules.length > 1) : "";
    return { crumbs: [crumbs[0], { label: title, href: sectionHref(name, sec) }, { label: ruleTitle }], title: ruleTitle, back: { href: sectionHref(name, sec), label: "‹ Back to " + title } };
  };
  const rules = sub ? await api.doc("portfolio", p.assumptions, "", true).then((d) => d.values.sale_priority).catch(() => null) : null;
  if (!shown()) return;
  // A rule the file does not have (one added, discarded, then Back):
  // Sales instead.
  if (sub && !(Array.isArray(rules) && rules[Number(sub)])) { sub = ""; shell.replaceRoute(sectionHref(name, sec)); }
  const page = await openDocument({ kind: "portfolio", path: p.assumptions, name: p.name, crumbs: [{ label: name }, { label: title }], frame: frameAt(sub, rules),
    layout, section: sec, sub, sectionHref: (s) => sectionHref(name, s), subHref: (s, n) => sectionHref(name, s) + (n ? "/" + n : ""),
    summary: holdingSummary(schema, p), holdingsLayouts: p.layouts,
    rail, railProduct, top: () => incomeNote(list) || rowsNote(p) });
  if (!shown()) return;
  if (sec !== "sales") return page;
  // Sales and its rules' pages are one document, as a product's sections
  // are (the shell's within, sectionNav's go): Add rule, a rule's row and
  // Back to Sales move between them keeping the unsaved changes; leaving
  // asks. A rule the page does not hold is Sales.
  const salesBase = sectionHref(name, sec);
  let at = { section: sec, sub };
  const ruleAt = (n) => { const r = page.form.values().sale_priority; return /^\d+$/.test(n || "") && Array.isArray(r) && r[Number(n)] ? n : ""; };
  const { go } = sectionNav({ href: (s, n) => sectionHref(name, s) + (n ? "/" + n : ""), resolve: (parts) => ({ section: sec, sub: ruleAt(parts[2]) }),
    at: () => at, setAt: (x) => { at = x; }, page: () => page, frameFor: (a) => frameAt(a.sub, page.form.values().sale_priority) });
  const within = (hash) => { const r = hash.split("?")[0]; return r === salesBase || (r.startsWith(salesBase + "/") && /^\d+$/.test(r.slice(salesBase.length + 1))); };
  return { ...page, go, within };
});
