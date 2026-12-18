// pages/projection.js: a projection's page (#/projection/<name>[/<section>];
// with no name, the current projection), on the frame the product, asset
// class and valuation pages use (PJ2a): the rail (the projection's name,
// "Projection", Summary, a rule, then Liabilities, Dates, Assets,
// Scenarios, Statements, Sensitivities, Output, and Advanced with Advanced
// on), one section a page, the footer. Opening it makes the projection
// current, silently.
//
// Summary: the projection's name; Home's words for its last run and
// freshness (homemenu.js freshWords), muted; a read-back of the whole
// projection in words, rebuilt as values change, each part a link to the
// section that sets it (Custom with no product ticked: a plain line
// saying so under it); This run's run size (records × scenarios × runs,
// with a time from the last run's speed); and in its footer Open results
// (with a finished run), Check and Run (as the Run page had them:
// unsaved changes on any section saved first, incomplete products left
// out of the run file and saved, a product whose in-force file lacks a
// field it needs refused and opened at the field), their results and
// refusals in the run panel (shell.js), which follows the run. No Save
// on Summary.
//
// Each input section is a file of its own (projection_sections.js
// projectionSection), its body drawn in the frame under its title, with
// Reset and Save in its footer; Save saves the page's changes (the
// projection's files and the statements file). The page is one document:
// moving between its sections keeps unsaved changes; leaving it asks. An
// old link's ?s=<card or field id> lands on the section that holds it, at
// the row. The projection's fields are those the menus' registry gives
// the page (the unlisted item projection). A projection whose own file
// defines lines opens read-only: today's sentence the page's one note,
// every section's controls disabled.

import { api } from "../api.js";
import { h, toast, basename, resolvePath, fill, editText } from "../ui.js";
import { pages, shell } from "../shell.js";
import { projectionModel, setName, scenarioCount } from "./projection_model.js";
import { kgroup, row, readback, note, linkRow, tablePages, TABLE_SUB } from "../kit.js";
import { openTablePage } from "./doc.js";
import { searcher } from "../search.js";
import { resolveSection, sectionFrame, sectionIndex, sectionNav, footButton } from "./sectioned.js";
import { freshWords } from "./homemenu.js";
import { msgLink } from "../model.js";
import { projectionSections, and, b, pct, plural, NONE } from "./projection_sections.js";
import "./projection_liabilities.js";
import "./projection_dates.js";
import "./projection_assets.js";
import "./projection_scenarios.js";
import "./projection_statements.js";
import "./projection_sensitivities.js";
import "./projection_output.js";
import "./projection_advanced.js";

// ORDER is the rail's order after Summary (D2: Liabilities and Assets, as
// the top bar and the valuation's rail say them).
const ORDER = ["liabilities", "dates", "assets", "scenarios", "statements", "sensitivities", "output", "advanced"];

pages.register("projection", async ({ args }) => {
  const main = shell.main();
  // ---- which projection: the one named, made current first --------------
  if (args[0]) {
    const list = await api.projections(true);
    const want = list.projections.find((p) => p.name === args[0]);
    if (!want) {
      shell.bannerAfter("#/home", "warn", `No projection named ${args[0]}.`);
      location.replace("#/home");
      return null;
    }
    if (!want.current && !(await shell.switchProjection(want.run_file, { redraw: false }))) {
      history.back();
      return null;
    }
  }
  const pm = await projectionModel();
  // No name and no current projection (every one removed): Home, which
  // offers New projection.
  if (!args[0] && !pm.cur) {
    location.replace("#/home");
    return null;
  }
  const { rv, runF, schema, runPath, runDir, lines } = pm;
  const files = await api.runFile(runPath);
  // The Runs menu and the run file's selection, resolved (Liabilities).
  const scope0 = await api.projectionScope({ saved: 1 }).catch(() => null);
  const name = pm.cur ? pm.cur.name : basename(runPath).replace(/\.yaml$/, "");
  const base = "#/projection/" + encodeURIComponent(name);
  const href = (sec) => base + (sec && sec !== "summary" ? "/" + sec : "");
  // The fixed rate's table page (Assets' Rate on a table, PJ3b): the
  // standard table page on the statements file, in this projection's
  // rail, saved by its own Save.
  if (args[1] === "assets" && TABLE_SUB.test(args[2] || "")) {
    const fin = rv.financials && rv.financials !== NONE ? resolvePath(runDir, rv.financials) : "";
    if (!fin) { location.replace(href("assets")); return null; }
    tablePages.href = (k, q) => href("assets") + "/table:" + k + (q || "");
    tablePages.separate = true;
    const rail = () => [{ id: "summary", label: "Summary", href: href("summary") }, ...ORDER.filter((id) => projectionSections.has(id) && (!projectionSections.get(id).advanced || shell.advanced))
      .map((id) => ({ id, label: projectionSections.get(id).title, href: href(id), active: id === "assets", rule: id === ORDER[0] }))];
    return openTablePage({ kind: "financials", path: fin, key: args[2].slice(6), href: (sub) => href("assets") + "/" + sub, name, title: "Rate",
      crumbs: [{ label: name, href: href("summary") }, { label: "Assets", href: href("assets") }], back: { href: href("assets"), label: "‹ Back to Assets" },
      rail, railProduct: { name, type: "Projection" } });
  }

  // ctx is the page's shared state, handed to each section (create(ctx)).
  // The redraws a section sets (ctx.drawLines …) start as no-ops.
  const noop = () => {};
  const ctx = { pm, rv, pv: pm.pv, runF, schema, runPath, runDir, lines, m: pm.m, files, name,
    choices: schema.scenario_choices, sets: [], setsTouched: false,
    drawLines: noop, drawScope: noop, drawDates: noop, drawAssets: noop, drawScenarios: noop, drawStatements: noop };

  const savePage = () => shell.queueSave(async () => {
    const generation = shell.editGeneration;
    if (!shell.canSave() || !(await saveStatements()) || generation !== shell.editGeneration || !(await pm.save())) return false;
    if (generation !== shell.editGeneration) return false;
    toast("Saved");
    ctx.drawDates();
    if (ctx.setsTouched) {
      await api.schema(true);
      if (generation !== shell.editGeneration) return false;
      window.dispatchEvent(new HashChangeEvent("hashchange"));
    }
    return true;
  });
  if (!pm.readOnly) shell.setSave(savePage, "Save", name);
  // No run state in the strip: Summary's line, Home's words (UI02: no status chip).
  shell.setCrumbs([{ label: "Home", href: "#/home" }, { label: name }]);
  shell.offerAdvanced();

  // later redraws what follows every change (the read-back, the run size)
  // once the change is made.
  let pending = false;
  const later = () => {
    if (pending) return;
    pending = true;
    queueMicrotask(() => { pending = false; drawReadback(); drawRunSize(); ctx.drawScope(); refreshScope(); });
  };
  ctx.later = later;
  const touch = pm.touch;
  pm.touch = (which) => { touch(which); later(); };

  // ---- the scenario sets: how many scenarios a run reads ----------------
  // setCount is how many scenarios the set at path holds (null: not known).
  const setCount = (key, path) => {
    const kind = key === "scenarios.interest" ? "interest" : "index";
    if (path && path === ctx.choices[kind + "_file"]) return ctx.choices[kind + "_count"];
    const s = ctx.sets.find((x) => x.path === path);
    return s && !s.error ? s.count : null;
  };
  // The scenarios a run reads: the count the run list selects of the
  // interest rate set (else the index set).
  const scenariosRun = () => {
    const key = pm.pathOf("scenarios.interest") ? "scenarios.interest" : "scenarios.index";
    const total = setCount(key, pm.pathOf(key));
    return scenarioCount(rv.scenarios || pm.valueOf("scenarios.run") || "1", total);
  };
  pm.scenariosRun = scenariosRun;

  // ---- the selection: Runs' pick, resolved by the server (ST3b) ---------
  // Liabilities draws the menu and its products; Assets the selection's
  // portfolios; the read-back and Check and Run read it too.
  const asked = () => ({ entities: (rv.entities || []).join(","), blocks: (rv.blocks || []).join(","), lines: (rv.lines || []).join(","), portfolios: (rv.portfolios || []).join(",") });
  const fallback = { items: [{ value: "all", label: "Everything in the model", closed: "Everything in the model" }, { rule: true }, { value: "custom", label: "Custom…", small: "Tick them yourself" }],
    lines: lines.map((l) => l.name), portfolios: [], readback: "" };
  const sel = {
    scope: scope0 || fallback,
    pick: scope0 ? scope0.pick : (rv.lines && rv.lines.length) || (rv.portfolios && rv.portfolios.length) ? "custom" : "all",
    savedSel: scope0 && scope0.saved,
    custom: () => sel.pick === "custom",
    byStructure: () => /^(entity|block):/.test(sel.pick) || sel.pick === "file",
    scopeNames: () => sel.scope.lines || [],
    inScope: (l) => sel.scopeNames().includes(l.name) || pm.linkedOf(l.name).some((x) => sel.scopeNames().includes(x.name)),
    // scopedPorts: under an entity or a block the portfolios are the
    // selection's (the server's).
    scopedPorts: () => (sel.byStructure() ? (sel.scope.portfolios || []).map((p) => p.name) : null),
    // closedText is what the closed field reads: the pick's words, Custom
    // with how many products are ticked.
    closedText: () => {
      if (sel.pick === "file") return "Custom";
      if (sel.custom()) return `Custom (${plural(sel.scope.products ?? 0, "product")})`;
      const it = sel.scope.items.find((x) => x.value === sel.pick);
      return it ? it.closed : sel.pick;
    },
  };
  ctx.sel = sel;
  const applyScope = () => { pm.scopeLines = sel.byStructure() ? sel.scopeNames() : null; };
  applyScope();
  let scopeKey = JSON.stringify(asked());
  // refreshScope asks the server for the selection once it changes.
  const refreshScope = async () => {
    const key = JSON.stringify(asked());
    if (key === scopeKey) return;
    scopeKey = key;
    const r = await api.projectionScope(asked()).catch(() => null);
    if (key !== scopeKey || !r) return; // changed again meanwhile
    const wasStructure = !!pm.scopeLines;
    sel.scope = r;
    applyScope();
    ctx.drawLines();
    if (wasStructure || sel.byStructure()) ctx.drawAssets(); // the selection's portfolios
    ctx.drawScenarios();
  };

  // ---- the statements file: Assets' investment income, Statements' rows --
  let finDirty = false;
  ctx.fin = null;
  ctx.finError = "";
  ctx.finPath = () => (rv.financials && rv.financials !== NONE ? resolvePath(runDir, rv.financials) : "");
  ctx.finChanged = () => { finDirty = true; shell.setDirty(true); later(); };
  // income is the selection: "nier", "asset_portfolio", or "" with no
  // statements file.
  ctx.income = () => (!ctx.fin ? "" : ctx.fin.doc.values.investment_income === "asset_portfolio" ? "asset_portfolio" : "nier");
  ctx.readStatements = async () => {
    const path = ctx.finPath();
    ctx.fin = null;
    finDirty = false;
    ctx.finError = "";
    if (path) {
      const doc = await api.doc("financials", path, "", true).catch((e) => ({ error: e.message }));
      if (path !== ctx.finPath()) return; // the file changed while it was read
      if (doc.error) ctx.finError = doc.error;
      else ctx.fin = { path, doc };
      // A file named but not there yet is written on Save.
      if (ctx.fin && !doc.exists) finDirty = true;
    }
    ctx.drawAssets();
    ctx.drawStatements();
  };
  // saveStatements writes the changed statements file (its other keys as
  // they are), or the new one: written even before it loads (a draft),
  // what it still needs then said.
  const saveStatements = async () => {
    const fin = ctx.fin, generation = shell.editGeneration;
    if (!finDirty || !fin) return true;
    const r = await api.saveDoc({ kind: "financials", path: fin.path, values: fin.doc.values, draft: !fin.doc.exists });
    if (!r.saved) { shell.fileBanner("financials", fin.path, basename(fin.path) + " not saved:", r.errors, true); return false; }
    if (!r.ok) shell.fileBanner("financials", fin.path, "Saved, but " + basename(fin.path) + " does not load:", r.errors);
    else shell.clearFile(fin.path);
    fin.doc.exists = true;
    if (fin !== ctx.fin || generation !== shell.editGeneration) return false;
    finDirty = false;
    return true;
  };
  // The statements file as text, for keys the page does not draw.
  ctx.editFinancials = () => shell.queueSave(async () => {
    if (finDirty) { toast("Save your statement changes before editing as text."); return; }
    const res = await editText(ctx.finPath(), "financials");
    if (!res) return;
    if (!res.ok) shell.fileBanner("financials", ctx.finPath(), "Saved, but the file does not load:", res.errors);
    else { shell.clearFile(ctx.finPath()); toast("Saved"); }
    shell.changed();
    await ctx.readStatements();
  });

  // ---- the sections: each built once, drawn when shown -------------------
  const built = {};
  for (const id of ORDER) {
    const s = projectionSections.get(id);
    if (s) built[id] = s.create(ctx);
  }
  pm.onChange = later;
  // A section's own footer buttons (create's foot: [{ id, label, run }]),
  // before Reset, shown only on it.
  const sectionFoot = ORDER.flatMap((id) => ((built[id] && built[id].foot) || []).map((f) => ({ ...f, sec: id })));

  // ---- Summary: the read-back -------------------------------------------
  // go(sec, ...nodes): a part of the read-back, a link to the section
  // that sets it.
  const go = (sec, ...nodes) => h("a", { href: href(sec), "data-readback-link": sec }, ...nodes);
  const readbackEl = readback();
  readbackEl.id = "proj-readback";
  // noneEl: Custom with no product ticked, one plain muted line under the
  // read-back (owner's decision: it stays Custom, saved as lines: [none];
  // no note, no red).
  const noneEl = row("No product is selected.", null, { dim: true });
  noneEl.id = "proj-none";
  const drawReadback = () => {
    noneEl.classList.toggle("hidden", !(sel.custom() && lines.length && !lines.some((l) => pm.listed(l.name))));
    const words = { inforce: "in-force", sales: "new sales", both: "in-force and new sales" };
    const prods = pm.products().map((l) => [l, pm.mode(l.name)]).filter(([, mode]) => mode)
      .map(([l, mode]) => [b(l.name), ` (${words[mode]})`]);
    const years = pm.dateOf("horizon_years") ?? (pm.projF.horizon_years && pm.projF.horizon_years.default);
    const date = pm.dateOf("valuation_date");
    const fin = ctx.fin;
    let asset = null;
    const on = ctx.income();
    if (!on && !ctx.finError) asset = "with no investment income";
    else if (on === "nier") {
      // A number, or a table by projection year ({from_table: file}).
      const r = fin.doc.values.nier, t = r && typeof r === "object" ? r.from_table : "";
      asset = t ? ["earning a rate by projection year from the table ", b(basename(String(t)).replace(/\.csv$/i, ""))]
        : r != null ? ["earning a fixed ", b(pct(r)), " a year"] : "earning a fixed rate (not set yet)";
    }
    else if (on === "asset_portfolio") {
      const ps = sel.scopedPorts() || (rv.portfolios && rv.portfolios.length ? rv.portfolios : null);
      asset = [ps && !ps.length ? "backed by no portfolio" : ps ? ["backed by the ", ...and(ps.map(b)), ps.length === 1 ? " portfolio" : " portfolios"] : "backed by every portfolio",
        rv.strategy ? [" reinvesting with ", b(rv.strategy)] : " holding cash"];
    }
    const setKey = pm.pathOf("scenarios.interest") ? "scenarios.interest" : pm.pathOf("scenarios.index") ? "scenarios.index" : "";
    const n = scenariosRun();
    const scen = setKey ? ["on ", b(setName(pm.pathOf(setKey))), n != null ? ` (${plural(n, "scenario")})` : ""] : "on no scenario set";
    const sens = pm.sensitivitiesRun();
    fill(readbackEl, "Projects ", go("liabilities", ...(prods.length ? and(prods).flat() : ["no products"])),
      " from ", go("dates", b(date || "a valuation date not set")), " for ", go("dates", b(years != null ? plural(Number(years), "year") : "a horizon not set")), ", ",
      ...(asset ? [go("assets", ...[asset].flat(2)), ", "] : [", "]), go("scenarios", ...[scen].flat()), ".",
      sens ? [" ", go("sensitivities", `Runs ${plural(sens, "sensitivity").replace(/sensitivitys$/, "sensitivities")}.`)] : "",
      rv.out ? [" Writes to ", go("output", h("code", { text: rv.out })), "."] : "");
  };

  // ---- Summary: This run, the run size ----------------------------------
  const sizeVal = h("span", { class: "val runsizeval", id: "run-size" });
  const drawRunSize = () => {
    const s = pm.runSize();
    sizeVal.classList.toggle("warn", s.slow);
    fill(sizeVal, s.text);
  };

  // ---- Summary: the last run, in Home's words ----------------------------
  const freshEl = h("p", { class: "muted", "data-subtitle": "", id: "proj-fresh" });
  let lastRun = null; // the projection's finished run's folder, for Open results
  const readFresh = async () => {
    const home = await api.home().catch(() => null);
    const p = home && (home.projections || []).find((x) => x.name === name);
    if (!p) return;
    fill(freshEl, freshWords(p)[1]);
    lastRun = p.last_run && p.freshness.state !== "failed" ? p.last_run.dir : null;
    drawFoot();
  };

  // ---- Check and Run: their results and refusals in the run panel -------
  const panel = shell.runPanel;
  const link = (to, text) => h("a", { href: to, text });
  const counted = pm.readCounts().then(() => ctx.drawLines());
  // ready leaves the incomplete lines out of the run file and saves it;
  // false when nothing is left to run or the save failed.
  const ready = async () => {
    panel.notice(null); // the last Check's or refusal's, gone
    await Promise.all([pm.statuses(), counted]);
    // A product whose in-force file lacks a field it needs, or holds index
    // strategy descriptions with no strategy, cannot start: the run is
    // refused and its page opens at the field's row.
    const blocked = lines.filter((l) => pm.included(l.name) && (pm.needs[l.name] || []).length);
    if (blocked.length) {
      const l = blocked[0], f = pm.needs[l.name][0];
      // One sentence, no list (UI02_4; muted, style.css): the products, and
      // a link to the first one's field.
      const names = blocked.map((x) => x.name);
      const who = names.length > 1 ? names.slice(0, -1).join(", ") + " and " + names[names.length - 1] + "'s in-force files have" : names[0] + "'s in-force file has";
      panel.notice("bad", h("span", { id: "run-needs" }, `Not run: ${who} codes, classes or strategy descriptions the product does not match, or a column it reads not mapped. `,
        link(`#/product/${encodeURIComponent(l.name)}/policies/inforce?src=${f}`, "Set it")));
      location.hash = `#/product/${encodeURIComponent(l.name)}/policies/inforce?src=${f}`;
      return false;
    }
    // Keep the reason for a product the scope names before dropping
    // incomplete products. A product that cannot load is not an empty scope.
    const incomplete = lines.find((l) => pm.listed(l.name) && pm.incomplete[l.name]?.length);
    pm.dropIncomplete();
    // A model with no products runs: there is nothing to project, and
    // the run says so (MF1a).
    if (lines.length && !lines.some((l) => pm.included(l.name))) {
      const reason = incomplete && ((await pm.status(incomplete))?.runError || pm.incomplete[incomplete.name][0]);
      const text = incomplete ? `Not run: ${incomplete.name} · ${reason}`
        : sel.custom() ? "No product to run: tick a product under Products." : `No product to run: ${sel.closedText()} holds none. Pick another item under Runs.`;
      panel.notice("bad", h("span", { id: "run-none", text }));
      return false;
    }
    return !shell.dirty || (await savePage());
  };
  const check = async () => {
    if (!(await ready())) return;
    panel.notice("info", h("span", { text: "Checking…" }));
    const r = await api.check({ path: runPath, no_save: true, skip_sensitivities: pm.skip() }).catch(() => null);
    if (!r) { panel.notice(null); return; }
    panel.notice(r.ok ? "ok" : "bad", r.ok ? h("span", { id: "check-ok", text: "The run checks: every product, its assumptions and every file load." })
      : h("div", { id: "check-errors" }, h("strong", { text: "Check found:" }), h("ul", {}, r.errors.map((e, i) => {
        // A message naming a place with a page links there (model.js msgLink).
        const ln = msgLink((r.messages || [])[i]);
        return h("li", { "data-file-error": /cannot be (found|read)/.test(e) ? "" : null }, e,
          ln ? h("span", {}, " ", h("a", { href: ln.href, "data-check-link": "", text: ln.ref.label + " ›" })) : null);
      }))));
  };
  const run = async () => {
    if (!(await ready())) return;
    const r = await api.run({ path: runPath, no_save: true, skip_sensitivities: pm.skip() }).catch(() => null);
    if (r) panel.follow();
  };

  // ---- the frame ---------------------------------------------------------
  // layout is the sections as sectioned.js reads them: each holds, as its
  // items, the ids an old link or a search result names (placeOf).
  const shownIds = () => ORDER.filter((id) => projectionSections.has(id) && (!projectionSections.get(id).advanced || shell.advanced));
  const layoutOf = () => ({ sections: [{ id: "summary", title: "Summary", blocks: [] },
    ...shownIds().map((id) => {
      const s = projectionSections.get(id);
      return { id, title: s.title, blocks: [{ items: [id, ...s.ids(schema)].map((x) => ({ kind: "field", key: x.replace(/^field-/, "") })) }] };
    })] });
  let layout = layoutOf();
  const hooks = { first: "summary" };
  let at = resolveSection(layout, args, new URLSearchParams(location.hash.split("?")[1] || ""), hooks);
  const frameFor = (a) => {
    const fr = sectionFrame(layout, a, { name, home: "summary", href, itemName: () => "" });
    if (a.section === "summary") fr.title = name;
    return fr;
  };
  const search = searcher({ features: [] });
  const searching = () => !!search.query;

  // ---- the footer: Summary's Open results, Check and Run; a section's
  // Reset and Save ----------------------------------------------------------
  const reset = () => { shell.setDirty(false); window.dispatchEvent(new HashChangeEvent("hashchange")); };
  // Run waits while a run goes on (any page's); Check does not.
  const drawRunBtn = (st) => {
    const btn = frame.foot.querySelector("#proj-run");
    if (!btn) return;
    btn.disabled = !!(st && st.running);
    btn.title = btn.disabled ? "Another run is in progress" : "";
  };
  const drawFoot = () => {
    const summary = at.section === "summary" && !searching();
    for (const f of sectionFoot) footButton(page, at.section === f.sec && !searching() && !pm.readOnly, f.label, f.run, f.id);
    footButton(page, !summary && !pm.readOnly, "Reset", reset, "proj-reset");
    footButton(page, summary && !!lastRun, "Open results", () => { location.hash = "#/outputs/run/" + encodeURIComponent(lastRun); }, "proj-open-results");
    footButton(page, summary, "Check", check, "proj-check");
    footButton(page, summary, "Run", run, "proj-run");
    const foot = frame.foot;
    for (const id of [...sectionFoot.map((f) => f.id), "proj-reset", "proj-open-results", "proj-check", "proj-run"]) {
      const el = foot.querySelector("#" + id);
      if (el) foot.querySelector("#btnSave")?.before(el);
    }
    foot.querySelector("#proj-run")?.classList.add("primary");
    drawRunBtn({ running: panel.running });
    // No Save on Summary (its Check and Run save first); leaving the page
    // with changes still asks, and saves through it.
    foot.querySelector("#btnSave")?.classList.toggle("hidden", pm.readOnly || summary);
  };

  // ---- the rail's search: the page's inputs, each a link to its row ------
  const fieldNames = {};
  for (const k of ["financials", "run", "projection"]) for (const f of schema.kinds[k].fields) fieldNames[f.key] = f;
  const inputs = () => shownIds().flatMap((id) => {
    const s = projectionSections.get(id);
    return s.ids(schema).filter((x) => x.startsWith("field-")).map((x) => {
      const key = x.slice(6), f = fieldNames[key] || {};
      return { id, key, f: { name: key === "runs" ? "Runs" : f.name || "", help: f.help || "", section: s.title, key } };
    }).filter((x) => x.f.name);
  });
  const searchEl = () => {
    const match = search.match();
    const found = inputs().filter((x) => match(x.f));
    const bySection = shownIds().map((id) => [id, found.filter((x) => x.id === id)]).filter(([, xs]) => xs.length);
    return bySection.length ? bySection.map(([id, xs]) => h("div", { class: "search-section" }, h("h2", {}, h("a", { href: href(id), text: projectionSections.get(id).title })),
      kgroup("", ...xs.map((x) => linkRow({ label: x.f.name, href: href(id) + "?s=field-" + x.key, name: x.key })))))
      : h("p", { class: "muted", text: "No input matches." });
  };

  // ---- drawing -----------------------------------------------------------
  // Read before the first drawing: the statements file. A route left while
  // the page read draws nothing (the frame would take the shell's Save).
  await ctx.readStatements();
  const path0 = location.hash.split("?")[0];
  if (path0 !== "#/projection" && !path0.startsWith("#/projection/")) return null;
  const frame = shell.frame(frameFor(at));
  fill(main, frame.el);
  const body = h("div", { class: "kpage", id: "projection-page", "data-projection": name });
  frame.body.append(body);
  // A read-only projection: today's sentence, the page's one note.
  if (pm.readOnly) frame.notes.append(note("warn", h("span", { id: "proj-readonly" }, h("strong", { text: pm.cur.name + ": " }), pm.cur.warning + ". ",
    h("a", { href: "#/doc/projection/" + encodeURIComponent(pm.cur.projection_file), text: "Open it" }))));
  const summaryEl = () => [freshEl, kgroup("", readbackEl, noneEl), kgroup("This run", row("Run size", sizeVal))];
  const draw = () => {
    if (searching()) { fill(body, searchEl()); drawFoot(); return; }
    if (at.section === "summary") fill(body, summaryEl());
    else {
      const s = projectionSections.get(at.section);
      const card = h("section", { class: "ksection" + (s.cls ? " " + s.cls : ""), id: s.card }, ...[built[at.section].draw()].flat());
      fill(body, h("div", { class: "projpage" }, pm.readOnly ? h("fieldset", { class: "readonly", disabled: true }, card) : card));
    }
    drawFoot();
  };
  const drawRail = () => shell.rail({
    keepSearch: true, query: search.query, product: { name, type: "Projection" },
    sections: sectionIndex(layout, { href, searching, at: () => at }).map((s) => ({ ...s, rule: s.id === ORDER.find((id) => layout.sections.some((x) => x.id === id)) })),
    onSearch: (q) => {
      search.set(q);
      const fr = searching() ? { crumbs: [{ label: name, href: href(at.section) }, { label: "Search results" }], title: "Search results", back: null } : frameFor(at);
      frame.set(fr.crumbs, fr.title, fr.back);
      draw();
      drawRail();
    },
    onEnter: () => { const a = body.querySelector(".search-section a.row"); if (a) a.click(); },
  });
  const page = { frame, form: { set: () => draw() }, clearSearch: () => { if (search.query) { search.set(""); const s = document.getElementById("search"); if (s) s.value = ""; } }, drawRail };
  // Moving to another section: a save's banner about a file that loads
  // now does not follow.
  const nav = sectionNav({ href, resolve: (parts, q) => resolveSection(layout, parts, q, hooks), at: () => at, setAt: (x) => { at = x; }, page: () => page, frameFor, after: () => { shell.recheckFiles(); } });
  // Advanced draws the open section again in place, its edits kept, as on
  // a product page; the rail gains or loses Advanced.
  const off = shell.onAdvanced(() => {
    layout = layoutOf();
    if (!layout.sections.some((x) => x.id === at.section)) {
      at = { section: "summary", sub: "" };
      shell.replaceRoute(href("summary"));
      const fr = frameFor(at);
      frame.set(fr.crumbs, fr.title, fr.back);
    }
    draw();
    drawRail();
  });

  draw();
  drawRail();
  api.scenarioSets().then((r) => { ctx.sets = r.sets; ctx.drawScenarios(); }).catch(() => {});
  readFresh();
  later();
  // A run ending: Summary's line and Open results read again.
  let wasRunning = panel.running;
  const offRun = panel.onStatus((st) => {
    drawRunBtn(st);
    if (wasRunning && !st.running) readFresh();
    wasRunning = !!st.running;
  });
  // Open another run file… (Advanced) leaves this projection: the route
  // is drawn afresh, not within.
  let left = false;
  ctx.leave = () => { left = true; };
  return {
    go: nav.go,
    // A table page is a page of its own (openTablePage): drawn afresh.
    within: (hash) => { if (left) return false; const p = hash.split("?")[0]; return !/\/table:/.test(p) && (p === "#/projection" || p === base || p.startsWith(base + "/")); },
    leave: () => { off(); offRun(); },
  };
});
