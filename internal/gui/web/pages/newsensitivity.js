// pages/newsensitivity.js: #/sensitivities/new (SN3b §3), a kit page in
// the frame: the name (the next free one to start with, selected), what it
// changes (liability assumptions or asset portfolios) and, for
// liabilities, Every product (one every-product file, the default) or
// Choose products (a switch each); for assets, Every portfolio, Choose
// portfolios (a switch each) or Strategy (a model's, none, or a variant of
// the projection's: a file extending it). Every explanation is its
// label's tooltip. Create never refuses (P12): a name that cannot be used
// says why in its row and Create uses the next free one; nothing ticked
// makes a sensitivity that changes nothing yet. Create opens the one
// target's first section when there is exactly one, else the
// sensitivity's page (senspage.js).

import { api } from "../api.js";
import { h, button, switchInput, segmented } from "../ui.js";
import { pages, shell } from "../shell.js";
import { model, nameProblem } from "../model.js";
import { kgroup, row, dropdown, fileNote } from "../kit.js";
import { sensFile } from "./sensitivities.js";
import { sensHref } from "./sensproduct.js";
import { sensPageHref, unreadNote } from "./senspage.js";
import { stressHref, strategyChoices, STRATEGY_VARIANT } from "./sensasset.js";

const enc = (p) => encodeURIComponent(p);

// tip puts a row's explanation on its label (UI01: no help line under a
// control).
const tip = (r, text) => { r.querySelector(".lbl").title = text; return r; };

// nextFree is the first sensitivity_<n> not taken.
const nextFree = (taken) => {
  for (let i = 1; ; i++) if (!nameProblem("sensitivity_" + i, { taken, reserved: ["base"] })) return "sensitivity_" + i;
};

pages.register("sensitivities/new", async () => {
  // The frame first, before anything is read: a route left while this
  // one reads finds it to take down (and this one then draws nothing).
  const frame = shell.frame({ crumbs: [{ label: "Sensitivities", href: "#/sensitivities/all" }, { label: "New sensitivity" }], title: "New sensitivity" });
  shell.main().replaceChildren(frame.el);
  const m = await model();
  const { path, run } = await sensFile(m.st);
  const [doc, listed, assets] = await Promise.all([api.doc("sensitivities", path, "", true).catch(() => null), api.sensitivityChanges(path).catch(() => null),
    api.portfolios(true).catch(() => ({ portfolios: [], strategies: [] }))]);
  if (!frame.el.isConnected) return;
  // The sensitivities file does not read: said once, as Home says it.
  const unread = listed && listed.file_error;
  if (unread) frame.notes.append(unreadNote(unread));
  const taken = (((doc && doc.values) || {}).sensitivities || []).map((s) => s.name);
  const free = nextFree(taken);

  // The name: the next free one, selected, so typing replaces it.
  const nameRow = row("Name", null);
  const small = h("small", { "data-name-note": "" });
  nameRow.querySelector(".lbl span").after(small);
  const name = h("input", { type: "text", class: "ctext", id: "sensName", "aria-label": "Name", autocomplete: "off", spellcheck: false, value: free,
    oninput: () => say() });
  nameRow.append(name);
  tip(nameRow, "Letters, digits, _ and -; not one already used.");
  const problem = () => {
    const n = name.value.trim();
    return n ? nameProblem(n, { taken, reserved: ["base"] }) : "Blank";
  };
  const say = () => {
    const p = problem();
    small.textContent = p ? p + " · Create uses " + free : "";
  };

  let stress = "liability", every = true, assetWay = "every";
  const ticks = new Set(), pticks = new Set();
  const show = () => {
    lineGroup.classList.toggle("hidden", stress !== "liability");
    assetGroup.classList.toggle("hidden", stress !== "asset");
    lineRows.forEach((r) => r.classList.toggle("hidden", every));
    portRows.forEach((r) => r.classList.toggle("hidden", assetWay !== "choose"));
    if (stratRow) stratRow.classList.toggle("hidden", assetWay !== "strategy");
  };
  const what = tip(row("What it changes", segmented("What it changes", [{ value: "liability", label: "Liability assumptions", attrs: { "data-stress": "liability" } },
    { value: "asset", label: "Asset portfolios", attrs: { "data-stress": "asset" } }], "liability", (v) => { stress = v; show(); })),
  "Scenarios are set for the whole projection on Economics › Scenarios; a different set of scenarios is a different projection.");

  // Liabilities: every product, or the products chosen.
  const which = tip(row("Which products", segmented("Which products", [{ value: true, label: "Every product", attrs: { "data-every": "1" } }, { value: false, label: "Choose products", attrs: { "data-every": "0" } }],
    true, (v) => { every = v; show(); })), "Every product: one file over every product's assumptions; a product that does not take a value is left alone. Choose products: a file per product.");
  const lineRows = m.lines.map((l) => {
    const r = row(l.name, switchInput(l.name, false, (on) => (on ? ticks.add(l.name) : ticks.delete(l.name))), { note: m.productLabel(l.product), sub: true });
    r.dataset.line = l.name;
    return r;
  });
  const lineGroup = kgroup("Products", which, ...lineRows) || h("section");
  lineGroup.id = "lineTicks";

  // Assets: every portfolio, the portfolios chosen, or another strategy;
  // none in the model: said before Create.
  // The strategy choices are the page's Strategy row's (SN3a's
  // strategyChoices): the model's but the projection's own (a blank one is
  // none), none, and a variant while it runs one of the model's.
  const runStrategy = String(((run && run.values) || {}).strategy || "").trim() || "none";
  const strategies = strategyChoices(assets, runStrategy, false);
  let strategy = (strategies[0] || [""])[0];
  let stratRow = null, portRows = [], assetGroup;
  if (!assets.portfolios.length) {
    const r = row("This model has no asset portfolio yet", h("span", { class: "val" }, h("a", { href: "#/assets/portfolios", text: "Assets ›" })), { dim: true, key: "no-portfolio" });
    assetGroup = kgroup("Assets", r);
  } else {
    const way = tip(row("Which assets", segmented("Which assets", [{ value: "every", label: "Every portfolio", attrs: { "data-way": "every" } }, { value: "choose", label: "Choose portfolios", attrs: { "data-way": "choose" } },
      { value: "strategy", label: "Strategy", attrs: { "data-way": "strategy" } }], "every", (v) => { assetWay = v; show(); })),
    "Every portfolio: one file over the assumptions of every portfolio the projection selects. Choose portfolios: a file per portfolio, based on its assumptions. Strategy: one of the model's, or a variant of this projection's.");
    portRows = assets.portfolios.map((p) => {
      const r = row(p.name, switchInput(p.name, false, (on) => (on ? pticks.add(p.name) : pticks.delete(p.name))), { sub: true });
      r.dataset.portfolio = p.name;
      return r;
    });
    const dd = dropdown("Strategy", strategies, strategy, (v) => { strategy = v; });
    dd.id = "sensStrategy";
    stratRow = row("Strategy", dd, { sub: true });
    assetGroup = kgroup("Assets", way, ...portRows, stratRow);
  }
  assetGroup.id = "portfolioTicks";

  const create = async () => {
    const typed = name.value.trim();
    const n = problem() ? free : typed;
    const lines = every ? [] : m.lines.map((l) => l.name).filter((l) => ticks.has(l));
    const picked = assets.portfolios.map((p) => p.name).filter((p) => pticks.has(p));
    let req = { path, name: n, lines: [], financials: false };
    if (stress === "liability") req = every ? { ...req, all_lines: true } : { ...req, lines };
    else if (assets.portfolios.length) {
      if (assetWay === "every") req.all_portfolios = true;
      else if (assetWay === "choose") req.portfolios = picked;
      else if (strategy === STRATEGY_VARIANT) req.strategy_variant = true;
      else req.strategy = strategy;
    }
    const r = await api.createSensitivity(req);
    if (!r.ok) {
      // Why it was not made (the file it would be added to does not
      // read): the page's one note.
      frame.notes.replaceChildren(unread ? unreadNote(unread) : fileNote(...(r.errors || []).map((t) => h("div", { text: t }))));
      return;
    }
    shell.changed();
    const s = r.sensitivity;
    // Exactly one target: its first section; else the sensitivity's page.
    const targets = (s.all_lines ? 1 : 0) + (s.line_order || []).length + (s.all_portfolios ? 1 : 0) + (s.portfolio_order || []).length + (s.strategy_file && req.strategy_variant ? 1 : 0);
    const nothing = !req.all_lines && !req.lines.length && !req.all_portfolios && !(req.portfolios || []).length && !req.strategy_variant && !req.strategy;
    if (targets !== 1 || nothing) location.hash = sensPageHref(n);
    else if (s.all_lines) location.hash = sensHref(n, "");
    else if ((s.line_order || []).length) location.hash = sensHref(n, s.line_order[0]);
    else if (s.all_portfolios) location.hash = stressHref(n, "");
    else if ((s.portfolio_order || []).length) location.hash = stressHref(n, s.portfolio_order[0]);
    else location.hash = "#/sensitivity/" + enc(n) + "/strategy";
  };

  frame.body.append(kgroup("", nameRow, what), lineGroup, assetGroup);
  shell.setActions([button("Create", create, "primary", { id: "sensCreate" }), h("a", { href: "#/sensitivities/all", class: "button", text: "Cancel" })]);
  show();
  say();
  name.focus();
  name.select();
});
