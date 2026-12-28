// pages/generators.js: Economics › Generators: the scenario generator
// configs in the model's scenarios folder (next to the projection), each
// opened in the schema-driven form (#/economics/generators/<path>) with a
// Generate panel under it: the size before starting, progress while it
// runs (one generation at a time, in the background), and when done the
// files written and "Use in <the current projection>", which names them as
// the current projection's scenario sets as its Settings page would
// (useScenarioSets), then opens that page's Scenarios card. New asks for a
// name and a generator and writes a config with the defaults; Duplicate
// copies one with its outputs renamed; Remove deletes the config, never the
// scenario files it generated (remove.js). An AIRG config's page has one
// quiet note above the form (regulatorNote).

import { api } from "../api.js";
import { askName } from "../model.js";
import { h, button, field, modal, toast, basename, dirname, fill, clone } from "../ui.js";
import { pages, shell } from "../shell.js";
import { openDocument } from "./doc.js";
import { useScenarioSets, setName } from "./projection_model.js";
import { removeGenerator, removeButton } from "./remove.js";


// The starting curve a new config gets: a U.S. Treasury par curve, to be
// replaced by the valuation date's.
const DEFAULT_CURVE = { "3m": 0.043, "6m": 0.0425, "1y": 0.0415, "2y": 0.04, "3y": 0.0395, "5y": 0.039, "7y": 0.0395, "10y": 0.0405, "20y": 0.044, "30y": 0.045 };

// scenariosDir is the model's scenarios folder: scenarios/ next to the
// projection.
const scenariosDir = (st) => dirname(st.projection) + "/scenarios";

const size = (b) => (b >= 1 << 30 ? (b / (1 << 30)).toFixed(1) + " GB" : b >= 1 << 20 ? (b / (1 << 20)).toFixed(1) + " MB" : Math.max(1, Math.round(b / 1024)) + " kB");

// defaults are a new config's values for a generator, named stem, and a
// config's values when its Generator is changed to another (retype). Its
// date is the generator's own input, pre-filled with today's: no
// projection's or model's date is read (PJ1a §5). A GOES import starts on
// its file's date and curve: only its output is named.
function defaults(generator, stem) {
  if (generator === "goes_import") return { generator, "output.interest": stem + "_interest.yaml" };
  const date = new Date().toISOString().slice(0, 10);
  const v = {
    generator, months: 600, valuation_date: date,
    "starting_curve.rates.type": "par", "starting_curve.rates.compounding": "semiannual", "starting_curve.values": { ...DEFAULT_CURVE },
    "output.interest": stem + "_interest.yaml",
  };
  if (generator === "airg") {
    Object.assign(v, { seed: date.replace(/-/g, "") || "1", scenarios: 1000, "airg.parameters": "default", "airg.mean_reversion_point.value": 0.0375,
      "output.index": stem + "_index.yaml", "output.stats": stem + "_stats.csv" });
  }
  if (generator === "ny7" || generator === "bma_sba") v["deterministic.definition"] = "default";
  if (generator === "bma_sba") {
    // An illustrative flat spot curve, not Treasury par yields or prescribed inputs.
    v["starting_curve.rates.type"] = "spot";
    v["starting_curve.rates.compounding"] = "annual";
    v["starting_curve.values"] = Object.fromEntries(Object.keys(DEFAULT_CURVE).map((tenor) => [tenor, 0.04]));
  }
  if (generator === "forward") v["forward.shifts"] = [0, 0.01, -0.01];
  return v;
}

// rename gives a copy's outputs the copy's stem.
function rename(values, from, to) {
  const out = { ...values };
  for (const k of ["output.interest", "output.index", "output.stats"]) {
    if (typeof out[k] === "string" && out[k]) {
      const b = basename(out[k]);
      out[k] = out[k].slice(0, out[k].length - b.length) + (b.startsWith(from) ? to + b.slice(from.length) : to + "_" + b);
    }
  }
  return out;
}

const openHref = (p) => "#/economics/generators/" + encodeURIComponent(p);

// newConfig asks for a name (not one of the folder's files', used) and a
// generator, and writes a config with the defaults: never over a file
// (new: the server refuses one that exists).
async function newConfig(st, gens, used) {
  let gen = gens[0].name;
  const desc = h("div", { class: "help" });
  const describe = () => (desc.textContent = (gens.find((g) => g.name === gen) || {}).about || "");
  describe();
  const before = h("div", { class: "field" }, h("span", { class: "label", text: "Generator" }),
    field({ name: "Generator", kind: "choice", choices: gens.map((g) => ({ id: g.name, label: g.label, description: g.about })) }, gen, (x) => { gen = x; describe(); }), desc);
  const stem = await askName({ title: "New scenario generator", taken: used, placeholder: "airg_2026q1", before });
  if (!stem) return;
  const path = scenariosDir(st) + "/" + stem + ".yaml";
  const r = await api.saveDoc({ kind: "generator", path, values: defaults(gen, stem), new: true });
  if (!r.saved) { shell.banner("bad", "Not created:", r.errors); return; }
  shell.changed();
  toast("Created " + stem);
  location.hash = openHref(path);
}

// duplicate copies a config under a new name (as newConfig's), its
// outputs renamed after it.
async function duplicate(c, used) {
  const from = basename(c.path).replace(/\.ya?ml$/, "");
  const to = await askName({ title: "Duplicate " + c.name, initial: from + "_2", taken: used, action: "Duplicate",
    help: "The copy writes its own output files, named after it." });
  if (!to) return;
  const doc = await api.doc("generator", c.path);
  const path = dirname(c.path) + "/" + to + ".yaml";
  const r = await api.saveDoc({ kind: "generator", path, values: rename(doc.values, from, to), new: true });
  if (!r.saved) { shell.banner("bad", "Not added:", r.errors); return; }
  toast("Added " + to);
  location.hash = openHref(path);
}

async function list() {
  const shown = shell.opened();
  const main = shell.main();
  shell.setCrumbs([]);
  const st = await api.state();
  const dir = scenariosDir(st);
  const res = await api.generators(dir);
  if (!shown()) return;
  const rows = res.configs;
  fill(main,
    h("h1", { text: "Generators" }),
    h("p", { class: "muted", text: "Generate interest rate (and, for the AIRG, fund) scenarios in the files a run reads, then name them in this projection's scenarios." }),
    h("div", { class: "row" }, button("New generator…", () => newConfig(st, res.generators, res.used), "primary")),
    rows.length ? h("div", { class: "card" }, h("div", { class: "tablewrap" }, h("table", { class: "rules generators" },
      h("thead", {}, h("tr", {}, ["Name", "Generator", "Writes", ""].map((t) => h("th", { text: t })))),
      h("tbody", {}, rows.map((c) => h("tr", {},
        h("td", {}, h("a", { href: openHref(c.path), text: c.name })),
        h("td", {}, c.error ? h("span", { class: "tag warn", title: c.error, text: "does not load" }) : ((res.generators.find((g) => g.name === c.generator) || {}).label || c.generator)),
        h("td", { class: "muted small", text: c.interest ? basename(c.interest) : "—" }),
        h("td", { class: "acts" }, button("Duplicate", () => duplicate(c, res.used), "small"),
          removeButton(async () => { if (await removeGenerator(c.path)) list(); }, { "data-remove": c.name }))))))))
      : h("p", { class: "muted", text: "No generators yet: New generator… sets one up." }));
}

// panel is the Generate panel under a config's form.
function panel(path, page) {
  const box = h("section", { class: "card section", id: "generate-panel" });
  let timer = null;
  let mode, revision = 0, errorBanner, unsavedMode = false;
  const stop = () => { if (timer) clearTimeout(timer); timer = null; };

  // The current projection's name, for the Use in button.
  const curName = api.projections(true).then((l) => (l.projections.find((p) => p.current) || {}).name).catch(() => null);
  const useButton = (s) => {
    const b = button("Use in this projection", () => useInProjection(s), "primary", { id: "btn-use-set" });
    curName.then((n) => { if (n) b.textContent = "Use in " + n; });
    return b;
  };
  const done = (s) => h("div", { class: "stack" },
    h("div", { class: "banner ok", text: `Generated ${s.scenarios} scenarios of ${s.months} months in ${s.seconds.toFixed(1)} s.` }),
    h("div", { class: "small" }, "Interest rates: ", h("code", { text: s.interest })),
    s.index ? h("div", { class: "small" }, "Index levels: ", h("code", { text: s.index })) : null,
    s.stats ? h("div", { class: "small" }, "Statistics: ", h("code", { text: s.stats })) : null,
    h("div", { class: "row" }, useButton(s), button("Open folder", () => api.reveal(dirname(s.interest)), "small")));

  const refused = (r) => shell.banner(r.name_in_use ? "info" : "bad", "Not generated:", r.errors && r.errors.length ? r.errors : [r.error]);

  const poll = async (current, fromClick = false) => {
    const st = await api.generateStatus().catch(() => null);
    if (current !== revision || !st || st.path !== path || st.generator !== mode) return;
    if (st.running) {
      const pct = st.total ? Math.round((100 * st.done) / st.total) : 0;
      fill(status, h("div", { class: "small", text: `Generating: ${st.done} of ${st.total} scenarios (${pct}%)` }),
        h("progress", { max: st.total || 1, value: st.done, "aria-label": "Progress", class: "genprogress" }));
      timer = setTimeout(() => poll(current, fromClick), 400);
      return;
    }
    if (st.error) {
      fill(status);
      if (!st.name_in_use || fromClick) errorBanner = refused(st);
    } else if (st.summary && !st.summary.nothing && !nothing) fill(status, done(st.summary));
  };

  const status = h("div", { id: "generate-status" });
  const plan = h("div", { class: "small muted", id: "generate-plan" });

  const go = h("div", { class: "row" }, button("Generate", () => generate(), "primary", { id: "btn-generate" }));
  let nothing = false; // the config imports nothing: no Generate, no set to use

  const describe = async () => {
    const current = revision;
    const r = await api.generate({ path, dry: true });
    if (current !== revision) return null;
    if (!r.ok) { fill(plan, "The generator does not load yet: save it and see the errors above."); return null; }
    const p = r.plan;
    if (p.generator !== mode) return null;
    unsavedMode = false;
    // Nothing to import (a GOES file not named, or with no start date): one
    // plain line, and nothing to generate or to use in the projection.
    nothing = !!p.nothing;
    go.classList.toggle("hidden", nothing);
    if (p.nothing) { fill(plan, h("div", { id: "generate-nothing", text: p.note })); fill(status); return p; }
    fill(plan, `${p.scenarios} scenarios × ${p.months + 1} months × ${p.tenors.length} tenors (${p.tenors.join(", ")})` +
      (p.indices.length ? `, ${p.indices.length} ${p.indices.length === 1 ? "index" : "indices"}` : "") + `, about ${size(p.estimated_bytes)} of CSV; rates ${p.rates}` +
      (p.mrp ? `; mean reversion point ${(p.mrp * 100).toFixed(2)}%` : "") + ".");
    // Where a history's mean reversion point came from; a warning when its latest December stood in.
    if (p.mrp_note) plan.append(h("div", { id: "generate-mrp", class: p.mrp_warn ? "warn" : "", "data-mrp-warn": p.mrp_warn ? "1" : null, text: p.mrp_note }));
    // An imported set: the date it starts on and where that came from, and
    // what is assumed of the file's layout, where something is.
    if (p.start_note) plan.append(h("div", { id: "generate-start", text: p.start_note }));
    if (p.assumed) plan.append(h("div", { id: "generate-assumed", text: p.assumed }));
    return p;
  };

  const generate = async () => {
    const current = revision;
    if (shell.unsaved && !(await page.save(false))) return;
    if (current !== revision) return;
    shell.clearBanners();
    const r0 = await api.generate({ path, dry: true });
    if (current !== revision) return;
    if (!r0.ok) { errorBanner = refused(r0); return; }
    const p = r0.plan;
    if (p.nothing) { describe(); return; }
    if (p.scenarios > 1000) {
      const go = await modal({ title: `Generate ${p.scenarios} scenarios?`, body: h("p", { text: `This writes about ${size(p.estimated_bytes)} and may take a few minutes.` }),
        actions: [{ label: "Cancel" }, { label: "Generate", primary: true, value: true }] });
      if (!go || current !== revision) return;
    }
    const r = await api.generate({ path });
    if (current !== revision) return;
    if (!r.ok) { errorBanner = refused(r); return; }
    stop();
    poll(current, true);
  };

  fill(box, h("header", {}, h("h2", { text: "Generate" })), plan, go, status);
  // A result belongs to the choice that produced it, not just the file.
  // Invalidate both the visible panel and any in-flight replies on a switch.
  const invalidate = () => {
    revision++;
    stop();
    errorBanner?.remove();
    fill(status);
    fill(plan);
  };
  const update = (values, opening = false) => {
    if (opening) {
      mode = values.generator;
      const current = revision;
      describe().then(() => poll(current));
      return;
    }
    if (values.generator !== mode) {
      mode = values.generator;
      invalidate();
      unsavedMode = true;
      nothing = false;
      go.classList.remove("hidden");
    }
    if (unsavedMode && mode === "goes_import") {
      const blank = !values.file;
      go.classList.toggle("hidden", blank);
      if (blank) fill(plan, h("div", { id: "generate-nothing", text: "No GOES file is named, so nothing is imported or written." }));
      else if (plan.querySelector("#generate-nothing")) fill(plan);
    }
  };
  return { box, leave: invalidate, refresh: describe, update };
}

// useInProjection names a generated set as the current projection's
// scenario sets, as its Settings page would, then opens that page's
// Scenarios card.
async function useInProjection(s) {
  const sets = { "scenarios.interest": s.interest };
  if (s.index) sets["scenarios.index"] = s.index;
  const name = await useScenarioSets(sets);
  if (!name) return;
  shell.changed();
  toast(`${name} now reads ${[s.interest, s.index].filter(Boolean).map(setName).join(" and ")}`);
  location.hash = "#/projection?s=scenarios-card";
}

// regulatorNote is the page's one note, for a generator that follows a
// regulator's published generator with random numbers of its own (the
// AIRG: rng.go, the settled decision on the generators' random numbers):
// its scenario k is not the published generator's scenario k. The other
// generators are deterministic, or import the published scenarios (GOES).
const regulatorNote = {
  airg: "Scenario 5 generated here is not scenario 5 of the Academy's generator: the distribution is matched, the random numbers are not. Where the Academy's exact scenarios are needed, load its own scenario file as the projection's scenario set.",
};

pages.register("economics/generators", async ({ args }) => {
  if (!args.length || !args[0]) return list();
  const path = args[0];
  let p = null;
  let page = null;
  // The note follows the form's Generator, as it is edited.
  const note = h("p", { class: "muted small hidden", id: "generator-note" });
  const showNote = () => {
    const text = page ? regulatorNote[page.form.values().generator] : "";
    note.textContent = text || "";
    note.classList.toggle("hidden", !text);
  };
  // Changing the Generator starts the new one from its own defaults, every
  // field, shared ones (the starting curve) included: nothing typed under
  // another generator is carried into it, and the previous one's settings
  // leave the file on Save (owner's decision). Back to the generator the
  // file holds, the file's values return.
  const stem = basename(path).replace(/\.ya?ml$/i, "");
  let saved = null, shown = null;
  const retype = () => {
    const v = page.form.values();
    if (v.generator === shown) return;
    shown = v.generator;
    const fresh = shown === saved.generator ? clone(saved) : defaults(shown, stem);
    for (const k of Object.keys(v)) v[k] = null;
    Object.assign(v, fresh);
  };
  page = await openDocument({
    kind: "generator", path, crumbs: [], name: basename(path),
    back: { href: "#/economics/generators", label: "Generators" },
    above: note,
    below: (p = panel(path, { save: (x) => page.save(x) })).box,
    onPersisted: (submitted) => { saved = submitted; },
    afterSave: () => p.refresh(),
    onChange: () => { if (page) retype(); showNote(); if (page) p.update(page.form.values()); },
  });
  if (!page) { p.leave(); return; } // left while it was read
  saved = clone(page.form.values());
  shown = saved.generator;
  showNote();
  p.update(page.form.values(), true);
  return { ...page, leave: () => { page.leave(); p.leave(); } };
});
