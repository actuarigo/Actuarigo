// pages/projection.js: a projection's page (#/projection/<name>; with no
// name, the current projection), everything about it, and Check and Run
// in the strip (as the Run page had them: incomplete products left out of
// the run file and saved, a product whose in-force file lacks a field it
// needs refused and opened at the field), their results and refusals in
// the run panel (shell.js), which follows the run.
// Opening it makes the projection current, silently. Top to bottom: a
// read-back of the whole projection in words, rebuilt as values change;
// Products (a tick list, a product with linked new-sales lines one row
// with In-force | New sales | Both); Dates (the model's, or this
// projection's own: "Inherited from <base>", or "only this projection" with
// Use <base>'s); Asset portfolio (A fixed rate, with new sales' own rates,
// or Portfolio: the portfolios pooled, the reinvestment strategy and the
// opening assets' scaling; the statements file's investment income, a
// first choice adding the file); Scenarios (the sets, drawn as the dates,
// the scenarios run, and the run size: records × scenarios × runs, with a
// time from the last run's speed); Basis and statements (the reserve and
// nonforfeiture bases, the statements file's Statements section); the
// sensitivities to run; the output folder (with Advanced on, what the run
// writes); and under Advanced which files the run reads and its workers
// (runFields). The projection's fields here are those the
// menus' registry gives the page (the unlisted item projection). A
// projection whose own file defines lines opens read-only.

import { api } from "../api.js";
import { h, button, toast, basename, dirname, resolvePath, fill, pickFile, field, editText, rateBox, segmented } from "../ui.js";
import { pages, shell, routeShown } from "../shell.js";
import { menus } from "../menus.js";
import { projectionModel, runFields, setName, scenarioCount } from "./projection_model.js";
import { tagChips } from "../tags.js";
import { chooseScenarioFile } from "../scenariosheet.js";
import { menuAt } from "../kit.js";

const NONE = "none", OTHER = "…other";
const ITEM = "projection";

// and: "term", "term and spia", "term, spia and fda".
const and = (nodes) => nodes.flatMap((n, i) => [i === 0 ? null : i === nodes.length - 1 ? " and " : ", ", n]).filter((x) => x !== null);
const b = (text) => h("strong", { text });
// pct: 0.045 as "4.50%".
const pct = (r) => (Number(r) * 100).toFixed(2) + "%";

// assetsLink links to an Assets page, or names it as text when this
// release hides it (scope.go).
const assetsLink = (href, text) => (routeShown(href) ? h("a", { href, text }) : h("span", { text }));

// The products indexed accounts are credited on: their index set is used.
const INDEXED = ["fia", "iul"];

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
  const { rv, pv, runF, schema, runPath, runDir, lines, m } = pm;
  const files = await api.runFile(runPath);
  // The Runs menu and the run file's selection, resolved (1a below).
  let scope = await api.projectionScope({ saved: 1 }).catch(() => null);
  const name = pm.cur ? pm.cur.name : basename(runPath).replace(/\.yaml$/, "");

  const savePage = async () => { const ok = (await saveStatements()) && (await pm.save()); if (ok) { toast("Saved"); drawDates(); if (setsTouched) { await api.schema(true); window.dispatchEvent(new HashChangeEvent("hashchange")); } } return ok; };
  if (!pm.readOnly) shell.setSave(savePage, "Save", name);
  // No run state here: Home shows it (UI02: no status chip on the projection page).
  shell.setCrumbs([{ label: "Home", href: "#/home" }, { label: name }]);
  shell.offerAdvanced();
  // Advanced draws the page again (heard from the start: the switch may be
  // used before the page has read everything).
  const off = shell.onAdvanced(() => window.dispatchEvent(new HashChangeEvent("hashchange")));

  // The projection the others inherit from: the one beside the model, on it,
  // under its own name. Removed, values come from the model itself.
  const base = pm.projections.find((p) => p.projection_file === m.st.projection && !p.editable);
  const baseName = base ? base.name : "the model";

  // later redraws what follows every change (the read-back, the run size)
  // once the change is made.
  let pending = false;
  const later = () => {
    if (pending) return;
    pending = true;
    queueMicrotask(() => { pending = false; drawReadback(); drawRunSize(); drawScope(); refreshScope(); });
  };
  const touch = pm.touch;
  pm.touch = (which) => { touch(which); later(); };

  // ---- 2. Dates: the model's, or this projection's own ------------------
  // created_with is read only, on the Advanced card (MF1a).
  const projKeys = menus.shows(ITEM, "projection").keys.filter((k) => !k.startsWith("scenarios.") && k !== "created_with");
  const projTop = schema.kinds.projection.fields.filter((f) => projKeys.includes(f.key));
  const datesBox = h("div", { class: "fields" });
  // inherited: after a value a projection takes from the base, muted; or,
  // for one it changes, "only this projection" and Use <base>'s (value).
  const inherited = (mine, baseText, revert) => (!pm.overriding ? null : mine
    ? h("span", { class: "row small inherit" }, h("span", { class: "tag", text: "only this projection" }), button(`Use ${baseName}'s (${baseText})`, revert, "link small", { "data-revert": "" }))
    : h("span", { class: "muted small inherited", text: `Inherited from ${baseName}` }));
  const dateRow = (f) => {
    const mine = pm.overriding && f.key in pm.own;
    const shownValue = pm.valueOf(f.key) ?? (f.defaulted ? f.default : "");
    return h("div", { class: "field" + (mine ? " own" : ""), id: "field-" + f.key },
      h("span", { class: "label" }, f.name, f.unit ? h("span", { class: "unit", text: f.unit }) : null, shell.advanced ? h("span", { class: "key", text: f.key }) : null),
      h("div", { class: "row" }, field(f, shownValue, (v) => { pm.setOwn(f.key, v === "" ? null : v); }, pm.ctxProj),
        inherited(mine, pv[f.key] ?? (f.defaulted ? f.default : "not set"), () => { pm.revertOwn(f.key); drawDates(); })),
      f.help ? h("div", { class: "help", text: f.help }) : null);
  };
  const drawDates = () => fill(datesBox, projTop.filter((f) => f.section !== "Advanced" || shell.advanced).map(dateRow));
  // On the base, the projections that take its values unless they set
  // their own.
  const heirs = !pm.overriding && !pm.readOnly && pm.cur ? pm.projections.filter((p) => !p.current && !p.warning).map((p) => p.name) : [];
  const datesNote = heirs.length ? h("p", { class: "muted small", id: "dates-heirs", title: heirs.join(", "),
    text: `${heirs[0]}${heirs.length > 1 ? ` and ${heirs.length - 1} more` : ""} inherit${heirs.length === 1 ? "s" : ""} these unless ${heirs.length === 1 ? "it sets its" : "they set their"} own.` }) : null;

  // ---- 4. Scenarios: this projection's sets (its own, or the model's) and
  // the scenarios it runs (the run file's) --------------------------------
  const scenBox = h("div", { class: "fields" });
  const sizeBox = h("div", { id: "run-size", class: "runsize small" });
  let setsTouched = false; // a set changed: the page is drawn again once saved
  const choices = schema.scenario_choices;
  let sets = [];
  const plural = (n, one) => `${Number(n).toLocaleString()} ${one}${n === 1 ? "" : "s"}`;
  // setCount is how many scenarios the set at path holds (null: not known).
  const setCount = (key, path) => {
    const kind = key === "scenarios.interest" ? "interest" : "index";
    if (path && path === choices[kind + "_file"]) return choices[kind + "_count"];
    const s = sets.find((x) => x.path === path);
    return s && !s.error ? s.count : null;
  };
  // describe: "9 scenarios on tenors 3m, 6m, 30y" for the set at path,
  // from the current projection's scenario choices when it is the set it
  // reads, else from the sets in the model's folder.
  const describe = (key, path) => {
    const kind = key === "scenarios.interest" ? "interest" : "index";
    if (path && path === choices[kind + "_file"]) {
      const n = choices[kind + "_count"];
      return kind === "interest" ? `${plural(n, "scenario")} on tenors ${choices.tenors.join(", ")}` : `${plural(n, "scenario")} of ${choices.indices.join(", ")}`;
    }
    const s = sets.find((x) => x.path === path);
    if (!s) return path ? "read when saved" : "";
    if (s.error) return s.error;
    return `${plural(s.count, "scenario")} ${kind === "interest" ? "on tenors" : "of"} ${s.labels.join(", ")}`;
  };
  const browseStart = (key) => {
    const p = pm.pathOf(key);
    if (p) return p;
    const out = sets.find((x) => /\/scenarios\/out\/[^/]+$/.test(x.path));
    return out ? dirname(out.path) : m.dir;
  };
  // indexed: a ticked product credits an index (its index set is read).
  const indexed = () => lines.some((l) => INDEXED.includes(l.product) && pm.included(l.name));
  // A message of the projection's that names a set is that set's row's
  // note, said there only; the rest are the card's box (shown once, EM_1).
  const setNote = (key) => (choices.messages || []).find((x) => (x.refs || []).some((r) => r.key === key || r.key === "projection." + key));
  const boxMessages = () => (choices.messages || (choices.error ? [{ text: choices.error }] : []))
    .filter((x) => !["scenarios.interest", "scenarios.index"].some((k) => (x.refs || []).some((r) => r.key === k || r.key === "projection." + k)))
    .filter((x) => !shownOnRow(x.text));
  const setRow = (key, label) => {
    const mine = pm.overriding && key in pm.own;
    const path = pm.pathOf(key);
    const f = pm.projF[key];
    const head = h("span", { class: "label" }, label, shell.advanced ? h("span", { class: "key", text: key }) : null);
    if (key === "scenarios.index" && !indexed() && !mine) {
      return h("div", { class: "field wide", id: "field-" + key }, head, h("span", { class: "muted", id: "index-none", text: "None needed: no indexed products are ticked" }));
    }
    // Browse takes the scenario CSV (the Describe this file sheet writes
    // its description) or a description file; a wrong file is one line
    // under the row (SCN_1).
    const browse = button("Browse", async () => {
      const r = await chooseScenarioFile(key === "scenarios.interest" ? "interest" : "index", browseStart(key));
      if (!r) return;
      if (r.message) { rowNote[key] = r.message; drawScenarios(); return; }
      delete rowNote[key];
      pm.setOwn(key, r.path);
      setsTouched = true;
      // A set the sheet just wrote is read for its description line.
      if (r.summary || r.reused) sets = (await api.scenarioSets().catch(() => ({ sets }))).sets;
      drawScenarios();
    }, "small", { "data-browse": key, title: "Choose a scenario file (.csv) or its description (.yaml)" });
    // The projection's message about this set (setNote) is the row's line,
    // in place of its description; a wrong file just picked (rowNote) is
    // said under the row as well.
    const note = !setsTouched ? setNote(key) : null;
    return h("div", { class: "field wide" + (mine ? " own" : ""), id: "field-" + key }, head,
      h("div", { class: "row" }, path ? h("strong", { class: "setname", text: setName(path) }) : h("span", { class: "muted setname", text: "None" }),
        path && !note ? h("span", { class: "small muted setdesc", text: " · " + describe(key, path) }) : null, browse,
        inherited(mine, setName(pm.modelPathOf(key)) || "none", () => { pm.revertOwn(key); setsTouched = true; drawScenarios(); })),
      note ? h("div", { class: "help", "data-field-note": key, title: note.title || null, text: note.text }) : null,
      rowNote[key] ? h("div", { class: "help", "data-set-note": key, text: rowNote[key] }) : null);
  };
  // rowNote: a set row's one line on a wrong file picked.
  const rowNote = {};
  // shownOnRow: the projection's error is a set's own, already on its row
  // (the message is shown once).
  const shownOnRow = (msg) => ["scenarios.interest", "scenarios.index"].some((key) => {
    const s = sets.find((x) => x.path === pm.pathOf(key));
    return s && s.error && msg.includes(s.error);
  });
  const drawScenarios = () => {
    const shared = pm.sharedWith();
    const modelRun = pm.valueOf("scenarios.run");
    const warn = pm.overriding || pm.readOnly ? "" : pm.sharingWarning(pm.changedSets());
    const running = h("input", { type: "text", value: rv.scenarios || "", placeholder: modelRun || "1", "aria-label": "Scenarios to run", spellcheck: false,
      oninput: () => { rv.scenarios = running.value.trim() || null; pm.touch("run"); } });
    fill(scenBox,
      setRow("scenarios.interest", "Interest rates"),
      setRow("scenarios.index", "Indices"),
      h("div", { class: "field", id: "field-scenarios" },
        h("span", { class: "label" }, "Scenarios to run", shell.advanced ? h("span", { class: "key", text: "scenarios" }) : null),
        running,
        // With no list anywhere the engine runs scenario 1.
        h("div", { class: "help", id: "field-scenarios.run" }, modelRun ? `Such as 1-9 or 1,3,5; blank runs ${baseName}'s list (${modelRun}).` : "Such as 1-50, 1,3,5 or all; blank runs scenario 1.")),
      warn ? h("p", { class: "banner warn small", id: "scenarios-shared", text: warn }) : null,
      h("p", { class: "small muted", id: "scenarios-also" }, shared.length ? `Also used by: ${shared.join(", ")} · ` : "No other projection reads these sets. · ",
        ...(routeShown("#/economics/generators") ? [h("a", { href: "#/economics/generators", text: "Generate a set" }), " · "] : []),
        h("a", { href: "#/economics/sets", text: "All scenario sets" })),
      boxMessages().length ? h("div", { class: "banner bad small", id: "scenarios-error" }, boxMessages().map((x, i) => [i ? " " : null, h("span", { title: x.title || null, text: x.text })])) : null);
    later();
  };
  // The scenarios a run reads: the count the run list selects of the
  // interest rate set (else the index set).
  const scenariosRun = () => {
    const key = pm.pathOf("scenarios.interest") ? "scenarios.interest" : "scenarios.index";
    const total = setCount(key, pm.pathOf(key));
    return scenarioCount(rv.scenarios || pm.valueOf("scenarios.run") || "1", total);
  };
  pm.scenariosRun = scenariosRun;
  const drawRunSize = () => {
    const s = pm.runSize();
    sizeBox.classList.toggle("warn", s.slow);
    fill(sizeBox, h("strong", { text: "Run size: " }), s.text);
  };

  // ---- 1. Products: the lines this projection runs ----------------------
  const linesBox = h("tbody");
  // A product with linked new-sales lines is one row: its checkbox, then
  // In-force | New sales | Both (Both when ticked).
  const MODES = [["inforce", "In-force"], ["sales", "New sales"], ["both", "Both"]];
  const alsoIn = (l) => pm.projections.filter((p) => !p.current && (!p.lines.length || p.lines.includes(l.name))).map((p) => p.name);
  const drawLines = () => fill(linesBox, pm.products().filter((l) => custom() || inScope(l)).map((l) => {
    const feats = h("span", { class: "feats" }, h("span", { class: "muted small", text: "…" }));
    const linked = pm.linkedOf(l.name);
    const modes = linked.length ? h("select", { class: "modes", "aria-label": "What " + l.name + " runs", "data-modes": l.name, disabled: !pm.mode(l.name),
      onchange: (e) => { pm.setMode(l.name, e.target.value); drawLines(); drawScenarios(); } }, MODES.map(([v, text]) => h("option", { value: v, text, selected: pm.mode(l.name) === v }))) : null;
    const box = h("input", { type: "checkbox", checked: linked.length ? !!pm.mode(l.name) : pm.included(l.name), disabled: !!pm.incomplete[l.name], "aria-label": "Include " + l.name,
      onchange: (e) => { if (linked.length) { pm.setMode(l.name, e.target.checked ? "both" : ""); drawLines(); } else pm.setIncluded(l.name, e.target.checked); drawScenarios(); } });
    const others = alsoIn(l);
    // Everything, an entity or a block: the row, read only (no tick box).
    const ro = !custom();
    const row = h("tr", ro ? { class: "ro", "data-scope-line": l.name } : {},
      ro ? null : h("td", {}, box, modes ? " " : null, modes),
      h("td", {}, h("a", { href: "#/product/" + encodeURIComponent(l.name), text: l.name }), " ", h("span", { class: "tag", text: m.productLabel(l.product) }),
        " ", ...tagChips(l.tags)),
      h("td", {}, h("span", { class: "num" }, pm.counts[l.name] != null ? pm.counts[l.name].toLocaleString() : "…")),
      h("td", {}, feats));
    // A product whose file cannot be found or read cannot run: its box is
    // off (read only: its row), with the reason as its title (no chip, no list; UI02_2b), and a
    // quiet link to where the first reason is set (its message's ref).
    pm.status(l).then((st) => {
      const why = pm.incomplete[l.name] || [];
      const link = why.length ? pm.incompleteLink[l.name] : null;
      if (why.length) {
        box.checked = false;
        box.disabled = true;
        box.title = why.join("\n");
        row.title = ro ? box.title : ""; // read only: the reason on the row
      }
      const cardId = link && /^#\/projection\?s=/.test(link.href) ? link.href.split("?s=")[1] : "";
      const go = link ? h("a", { class: "muted small", href: link.href, "data-why": l.name, title: why[0], text: link.ref.label + " ›",
        onclick: (e) => { const el = cardId && document.getElementById(cardId); if (el) { e.preventDefault(); el.scrollIntoView({ behavior: "smooth", block: "start" }); } } }) : null;
      fill(feats, ...(st === null ? [h("span", { class: "muted small", text: "assumptions cannot be read" })]
        : go ? [go]
        : others.length ? [h("span", { class: "muted small", title: others.join(", "), text: "Also in " + others[0] + (others.length > 1 ? ` and ${others.length - 1} more` : "") })] : []));
    });
    return row;
  }));
  pm.onChange = later;
  // Tag chips over the lines: one ticks every line carrying the tag, or
  // unticks them when every one is ticked.
  const lineTags = [...new Set(lines.flatMap((l) => l.tags || []))].sort();
  const lineChips = h("div", { class: "row tagticks", id: "line-tags" });
  const drawLineChips = () => fill(lineChips, lineTags.length ? h("span", { class: "muted small", text: "Tick by tag:" }) : null, lineTags.map((t) => {
    const tagged = lines.filter((l) => (l.tags || []).includes(t) && !pm.incomplete[l.name]);
    const all = tagged.length > 0 && tagged.every((l) => pm.included(l.name));
    return button((all ? "untick " : "tick ") + t, () => { tagged.forEach((l) => pm.setIncluded(l.name, !all)); drawLines(); drawLineChips(); drawScenarios(); }, "link small" + (all ? " on" : ""), { "data-tag": t });
  }));

  // ---- 1a. Runs: everything, an entity, a block, or Custom (ST3b) -------
  // One menu, the kit's menuAt opened from a field. Every pick is resolved by the server
  // (api.projectionScope: the runner's resolver), never by the page: the
  // products under the menu, the Asset portfolio card's rows and the
  // sentence under them are its answer. An entity or a block writes the
  // run file's entities: or blocks: (the other three lists cleared) and
  // follows Structure › Mapping; Everything clears all four; Custom… is
  // the tick list (lines:, portfolios:). A run file the menu cannot
  // express reads Custom, its products read only, until something is
  // picked.
  const asked = () => ({ entities: (rv.entities || []).join(","), blocks: (rv.blocks || []).join(","), lines: (rv.lines || []).join(","), portfolios: (rv.portfolios || []).join(",") });
  const fallback = { items: [{ value: "all", label: "Everything in the model", closed: "Everything in the model" }, { rule: true }, { value: "custom", label: "Custom…", small: "Tick them yourself" }],
    lines: lines.map((l) => l.name), portfolios: [], readback: "" };
  const savedPick = scope ? scope.pick : (rv.lines && rv.lines.length) || (rv.portfolios && rv.portfolios.length) ? "custom" : "all";
  const savedSel = scope && scope.saved;
  scope = scope || fallback;
  let pick = savedPick;
  let scopeKey = JSON.stringify(asked());
  let customTicks = null; // Custom's lines: and portfolios:, kept while another item is picked (dropped at Save)
  const custom = () => pick === "custom";
  const byStructure = () => /^(entity|block):/.test(pick) || pick === "file";
  const scopeNames = () => scope.lines || [];
  const inScope = (l) => scopeNames().includes(l.name) || pm.linkedOf(l.name).some((x) => scopeNames().includes(x.name));
  const applyScope = () => { pm.scopeLines = byStructure() ? scopeNames() : null; };
  applyScope();
  const setLists = (sel) => { for (const k of ["entities", "blocks", "lines", "portfolios"]) rv[k] = sel[k] || []; };
  const onPick = (v) => {
    if (!v || v === pick) return;
    if (custom()) customTicks = { lines: rv.lines || [], portfolios: rv.portfolios || [] };
    const [kind, name] = v.split(/:(.*)/s);
    if (v === "all") setLists({});
    else if (kind === "entity") setLists({ entities: [name] });
    else if (kind === "block") setLists({ blocks: [name] });
    else if (v === "file") setLists(savedSel || {});
    else if (v === "custom") {
      // Back to the ticks left unsaved, else the products (and the
      // portfolios) the last pick resolved to, ticked.
      const from = customTicks || (pick === "all" ? {} : { lines: scopeNames(), portfolios: byStructure() ? (scope.portfolios || []).map((p) => p.name) : rv.portfolios });
      setLists({ lines: (from.lines || []).length === lines.length ? [] : from.lines, portfolios: from.portfolios });
    }
    pick = v;
    pm.touch("run");
    drawLines();
    drawAssets();
    drawScenarios();
  };
  // refreshScope asks the server for the selection once it changes.
  const refreshScope = async () => {
    const key = JSON.stringify(asked());
    if (key === scopeKey) return;
    scopeKey = key;
    const r = await api.projectionScope(asked()).catch(() => null);
    if (key !== scopeKey || !r) return; // changed again meanwhile
    const wasStructure = !!pm.scopeLines;
    scope = r;
    applyScope();
    drawLines();
    if (wasStructure || byStructure()) drawAssets(); // the selection's portfolios
    drawScenarios();
  };
  const scopeMenu = h("div", { class: "fields", id: "scope-runs" });
  const scopeNote = h("p", { class: "muted small", id: "scope-note" });
  const scopeReadback = h("p", { class: "small", id: "scope-readback" });
  const customBox = h("div", { class: "stack", id: "scope-custom" });
  const linesHead = h("thead");
  // closedText is what the closed field reads: the pick's words, Custom
  // with how many products are ticked.
  const closedText = () => {
    if (pick === "file") return "Custom";
    if (custom()) return `Custom (${plural(scope.products ?? 0, "product")})`;
    const it = scope.items.find((x) => x.value === pick);
    return it ? it.closed : pick;
  };
  // runsItems are the menu's entries, the server's list: the current
  // pick ticked (a run file the menu cannot express ticks Custom…), each
  // count on the right, the blocks indented under their entity.
  const runsItems = () => scope.items.map((it) => (it.rule ? { rule: true }
    : { value: it.value, label: (it.indent ? "\u2003" : "") + it.label, small: it.small, on: it.value === pick || (pick === "file" && it.value === "custom") }));
  const drawScope = () => {
    // The kit's menu (menuAt), opened from a field reading the pick.
    const sel = h("button", { type: "button", class: "dd ddmenu", id: "scope-menu", "aria-label": "Runs", "aria-haspopup": "menu", "data-value": pick, text: closedText(),
      onclick: (e) => menuAt(e.currentTarget, runsItems(), (v) => { onPick(v); drawScope(); }, { name: "runs" }) });
    fill(scopeMenu, h("div", { class: "field wide", id: "field-runs" },
      h("span", { class: "label" }, "Runs", shell.advanced ? h("span", { class: "key", text: "entities, blocks, lines" }) : null), sel));
    fill(linesHead, h("tr", {}, (custom() ? ["", "Product", "Records", ""] : ["Product", "Records", ""]).map((t) => h("th", { text: t }))));
    fill(customBox, custom() ? lineChips : null);
    fill(scopeNote, pick === "file" ? scope.note || "" : "");
    scopeNote.classList.toggle("hidden", pick !== "file" || !scope.note);
    fill(scopeReadback, scope.readback || "");
  };

  // ---- 3. Asset portfolio: the statements file's investment income ------
  // A fixed rate (nier, and new sales' own rates) or the portfolios (the
  // run file's portfolios and strategy, the statements' opening assets).
  const finF = Object.fromEntries(schema.kinds.financials.fields.map((f) => [f.key, f]));
  const assetBox = h("div", { class: "stack" });
  let fin = null, finDirty = false, finError = "";
  const stash = {}; // the keys a switch of asset selection cleared
  const finPath = () => (rv.financials && rv.financials !== NONE ? resolvePath(runDir, rv.financials) : "");
  const finChanged = () => { finDirty = true; shell.setDirty(true); later(); };
  const finRow = (key, ctx, label, unit) => {
    const f = finF[key];
    return h("div", { class: "field", id: "field-" + key },
      h("span", { class: "label" }, label || f.name, (unit ?? f.unit) ? h("span", { class: "unit", text: unit ?? f.unit }) : null, shell.advanced ? h("span", { class: "key", text: key }) : null),
      // The unit is said once, beside the label.
      field(unit != null ? { ...f, unit: "" } : f, fin.doc.values[key] ?? (f.defaulted ? f.default : ""), (v) => { fin.doc.values[key] = v === "" ? null : v; finChanged(); }, ctx));
  };
  // income is the selection: "nier", "asset_portfolio", or "" with no
  // statements file.
  const income = () => (!fin ? "" : fin.doc.values.investment_income === "asset_portfolio" ? "asset_portfolio" : "nier");
  // choose sets the selection: the loader takes nier with a fixed rate
  // only, opening_assets with the portfolios only; the portfolios and
  // strategy stay in the run file. With no statements file, the first
  // choice adds financials.yaml beside the run file, written on Save.
  const choose = async (to) => {
    if (!fin) {
      rv.financials = "financials.yaml";
      pm.touch("run");
      await readStatements();
      if (!fin) return;
    }
    const v = fin.doc.values;
    v.investment_income = to;
    // The other option's key is cleared, kept here until the page closes so
    // switching back restores it.
    const [drop, back] = to === "asset_portfolio" ? ["nier", "opening_assets.scale_to"] : ["opening_assets.scale_to", "nier"];
    if (v[drop] != null) stash[drop] = v[drop];
    v[drop] = null;
    if (v[back] == null && stash[back] != null) v[back] = stash[back];
    finChanged();
    drawAssets();
    drawStatements();
  };

  // nierByLine: a row per new-sales product this projection runs (linked
  // or new sales only), "<product> new sales: Same rate | Own rate", the
  // own rate beside it, writing the statements' nier_by_line.
  const nierByLine = (v) => {
    const sales = lines.filter((l) => l.new_business && !l.inforce && pm.included(l.name));
    if (!sales.length) return [];
    const own = () => v.nier_by_line || {};
    const setOwn = (n, rate) => {
      const x = { ...own() };
      if (rate === null) delete x[n];
      else x[n] = rate;
      v.nier_by_line = Object.keys(x).length ? x : null;
      finChanged();
    };
    return sales.map((l) => {
      const has = own()[l.name] != null;
      // The rate is typed as a decimal (0.045 is 4.5%), its percent beside it.
      const box = rateBox(l.name + "'s own rate", has ? own()[l.name] : null, (x) => { if (x !== null) setOwn(l.name, x); }, { class: "narrow" });
      box.input.setAttribute("data-nier", l.name);
      box.classList.toggle("hidden", !has);
      const pick = (mine) => {
        box.classList.toggle("hidden", !mine);
        if (!mine) { box.setValue(null); setOwn(l.name, null); } else box.input.focus();
      };
      const tog = segmented(l.name + " earns", [{ value: false, label: "Same rate", attrs: { "data-earns": "projection" } },
        { value: true, label: "Own rate", attrs: { "data-earns": "own" } }], has, pick);
      return h("div", { class: "field", "data-line": l.name }, h("span", { class: "label", text: (l.new_sales_of || l.name) + " new sales" }), h("div", { class: "row" }, tog, box));
    });
  };

  // The portfolios pooled: the run file's list; empty pools every complete
  // one, so a selection is never left empty (18a's error says why).
  const assetErr = h("div", { class: "errtext small", id: "portfolios-error", role: "alert" });
  let assetList = null;
  // Under an entity or a block the portfolios are the selection's (the
  // server's), listed read only.
  const scopedPorts = () => (byStructure() ? (scope.portfolios || []).map((p) => p.name) : null);
  const pListed = (n) => (scopedPorts() ? scopedPorts().includes(n) : !(rv.portfolios && rv.portfolios.length) || rv.portfolios.includes(n));
  const pIncluded = (p) => p.complete && pListed(p.name);
  const setPortfolios = (names) => {
    const all = assetList.portfolios.filter((p) => p.complete).map((p) => p.name);
    const cur = all.filter((n) => names.includes(n));
    if (!cur.length) {
      fill(assetErr, "Investment income comes from the asset portfolios, so at least one must stay ticked.");
      return false;
    }
    fill(assetErr);
    rv.portfolios = cur.length === all.length && assetList.portfolios.every((p) => p.complete) ? [] : cur;
    pm.touch("run");
    return true;
  };
  const portfolioRows = (ctx) => {
    const ps = assetList.portfolios;
    const included = () => ps.filter(pIncluded).map((p) => p.name);
    const tags = assetList.tags || [];
    let chipsOrRows = null;
    const chips = ps.length ? h("div", { class: "row pchips" }, ps.map((p) => h("label", { class: "chip pchip" + (p.complete ? "" : " incomplete"), "data-portfolio": p.name, title: p.complete ? "" : p.incomplete + ": left out of runs" },
      h("input", { type: "checkbox", checked: pIncluded(p), disabled: !p.complete, "aria-label": "Include " + p.name,
        onchange: (e) => { const next = e.target.checked ? [...included(), p.name] : included().filter((n) => n !== p.name); if (!setPortfolios(next)) e.target.checked = true; drawAssets(); } }),
      p.complete ? p.name : p.name + " · incomplete")))
      : h("p", { class: "muted small" }, "The model has no asset portfolios. ", assetsLink("#/assets/portfolios", "Assets › Portfolios and assumptions"));
    if (scopedPorts()) {
      const rows = (scope.portfolios || []).length ? h("table", { class: "lines", id: "scope-portfolios" }, h("tbody", {}, scope.portfolios.map((p) => h("tr", { class: "ro", "data-scope-portfolio": p.name },
        h("td", {}, h("a", { href: "#/portfolio/" + encodeURIComponent(p.name), text: p.name })), h("td", { class: "small", text: "From " + p.from })))))
        : h("p", { class: "muted small", id: "scope-portfolios", text: "The selection brings in no portfolios." });
      chipsOrRows = rows;
    }
    const tagRow = !scopedPorts() && tags.length ? h("div", { class: "row tagticks", id: "portfolio-tags" }, h("span", { class: "muted small", text: "Tick by tag:" }), tags.map((t) => {
      const tagged = ps.filter((p) => p.tags.includes(t) && p.complete);
      const all = tagged.length > 0 && tagged.every(pIncluded);
      return button((all ? "untick " : "tick ") + t, () => {
        const names = all ? included().filter((n) => !tagged.some((p) => p.name === n)) : [...new Set([...included(), ...tagged.map((p) => p.name)])];
        setPortfolios(names);
        drawAssets();
      }, "link small" + (all ? " on" : ""), { "data-tag": t });
    })) : null;
    // The strategy: one of the model's, or none.
    const ss = assetList.strategies;
    const cur = rv.strategy && rv.strategy !== "none" ? rv.strategy : "none";
    const strategy = ss.length ? h("select", { "aria-label": "Reinvestment strategy", id: "strategy-select", onchange: (e) => { rv.strategy = e.target.value === "none" ? null : e.target.value; pm.touch("run"); } },
      h("option", { value: "none", text: "None (hold, keep cash in cash)", selected: cur === "none" }),
      ss.map((x) => h("option", { value: x.name, text: `${x.name}: ${x.text}`, selected: x.name === cur })),
      cur !== "none" && !ss.some((x) => x.name === cur) ? h("option", { value: cur, text: cur + " (not in the model)", selected: true }) : null)
      : h("p", { class: "small" }, "None. Add one in ", assetsLink("#/assets/strategies", "Assets › Reinvestment strategies"), ".");
    const v = fin.doc.values;
    const scale = h("div", { class: "field wide", id: "field-opening_assets.scale_to" },
      h("span", { class: "label" }, "Scale opening assets", shell.advanced ? h("span", { class: "key", text: "opening_assets.scale_to" }) : null),
      segmented("Scale opening assets", [["none", "No"], ["liabilities", "To reserves"], ["liabilities_plus_surplus", "To reserves plus surplus"]],
        v["opening_assets.scale_to"] || "none", (x) => { v["opening_assets.scale_to"] = x === "none" ? null : x; finChanged(); }));
    void ctx;
    return [
      h("div", { class: "field wide", id: "field-portfolios" }, h("span", { class: "label" }, "Portfolios", shell.advanced ? h("span", { class: "key", text: "portfolios" }) : null), h("div", { class: "stack" }, chipsOrRows || chips, tagRow, assetErr)),
      h("div", { class: "field wide", id: "field-strategy" }, h("span", { class: "label" }, "Reinvestment strategy", shell.advanced ? h("span", { class: "key", text: "strategy" }) : null), strategy),
      scale];
  };
  // portfolioNote: "2 portfolios, 340 holdings. New sales share the
  // portfolio. · Edit portfolios · Edit strategy".
  const portfolioNote = () => {
    const ps = assetList.portfolios.filter(pIncluded);
    const holdings = ps.reduce((a, p) => a + (p.bonds || 0) + (p.external || 0), 0);
    const sales = lines.some((l) => l.new_business && !l.inforce && pm.included(l.name));
    return h("p", { class: "muted small", id: "portfolio-note" }, `${plural(ps.length, "portfolio")}, ${plural(holdings, "holding")}.` + (sales ? " New sales share the portfolio." : ""),
      " · ", assetsLink("#/assets/portfolios", "Edit portfolios"), " · ", assetsLink(rv.strategy ? "#/strategy/" + encodeURIComponent(rv.strategy) : "#/assets/strategies", "Edit strategy"));
  };
  const drawAssets = async () => {
    const on = income();
    if (on === "asset_portfolio" && !assetList) assetList = await api.portfolios(true).catch(() => ({ portfolios: [], strategies: [], tags: [] }));
    const ctx = fin ? { dir: dirname(fin.path), choices: schema.scenario_choices } : null;
    const v = fin ? fin.doc.values : {};
    const pick = h("div", { class: "field wide", id: "field-investment_income" },
      h("span", { class: "label" }, "Asset selection", shell.advanced ? h("span", { class: "key", text: "investment_income" }) : null),
      segmented("Asset selection", [{ value: "nier", label: "A fixed rate", attrs: { "data-income": "nier" } },
        { value: "asset_portfolio", label: "Portfolio", attrs: { "data-income": "asset_portfolio" } }], on || null, (x) => { if (x !== income()) choose(x); }));
    if (finError) {
      fill(assetBox, h("p", { class: "muted small", id: "financials-error" }, `${basename(finPath())} cannot be read: ${finError}. `,
        shell.advanced ? button("Financials file (text)", editFinancials, "link small") : "Switch Advanced on to edit it as text."));
      return;
    }
    fill(assetBox, h("div", { class: "fields" }, pick),
      !on ? h("p", { class: "muted small", id: "asset-none", text: "Choosing one adds financial statements to this projection." }) : null,
      on === "nier" ? [h("div", { class: "fields optbox", id: "nier-by-line" }, finRow("nier", ctx, "Rate", "per year"), ...nierByLine(v)),
        h("p", { class: "muted small", text: "Earned on the reserves, compounded monthly. No assets are projected." })] : null,
      on === "asset_portfolio" ? [h("div", { class: "fields optbox" }, ...portfolioRows(ctx)), portfolioNote()] : null,
      v.assets ? h("p", { class: "banner warn small", text: `The financial statements file uses an older key, assets (${v.assets}): run actuarigo upgrade to move it.` }) : null);
    later();
  };

  // ---- 5. Basis and statements ------------------------------------------
  // The bases: one dropdown each, from the basis files next to the
  // projection (written relative to the run file).
  const projDir = pm.m.dir;
  const fromRun = (rel) => {
    if (projDir === runDir) return rel;
    const abs = resolvePath(projDir, rel);
    return abs.startsWith(runDir + "/") ? abs.slice(runDir.length + 1) : abs;
  };
  const basis = (key) => {
    const f = runF[key];
    const opts = [{ value: NONE, label: "None" }, ...(files.basis_files[key] || []).map((p) => ({ value: fromRun(p), label: p }))];
    const cur = rv[key] || NONE;
    if (!opts.some((o) => o.value === cur)) opts.push({ value: cur, label: cur });
    const sel = h("select", { "aria-label": f.name, onchange: async () => {
      if (sel.value === OTHER) {
        const p = await pickFile({ start: resolvePath(runDir, rv[key] || "") || runDir, title: f.name });
        if (p) { rv[key] = p; pm.touch("run"); }
        cell.replaceWith(basis(key));
        return;
      }
      rv[key] = sel.value;
      pm.touch("run");
    } }, opts.map((o) => h("option", { value: o.value, text: o.label, selected: o.value === cur })), h("option", { value: OTHER, text: "Other file…" }));
    // A line with a basis of its own keeps it (a key of its entry in the
    // projection file, noted in its product page's In-force file section).
    const own = lines.filter((l) => l[key]).map((l) => h("a", { href: "#/product/" + encodeURIComponent(l.name) + "?s=own-basis", text: l.name }));
    const cell = h("div", {}, sel, own.length ? h("div", { class: "muted small own" }, ...and(own), own.length === 1 ? " uses its own" : " use their own") : null);
    return cell;
  };
  const basisRow = (key) => h("div", { class: "field wide", id: "field-" + key }, h("span", { class: "label" }, runF[key].name, shell.advanced ? h("span", { class: "key", text: key }) : null),
    basis(key), runF[key].help ? h("div", { class: "help", text: runF[key].help }) : null);

  // The statement settings: the statements document's Statements section,
  // read from and saved to the run's statements file.
  const stmtBox = h("div", { class: "fields", id: "statement-settings" });
  const finAdvBox = h("div", { class: "fields" });
  const stmtFields = schema.kinds.financials.fields.filter((f) => f.section === "Statements");
  const readStatements = async () => {
    const path = finPath();
    fin = null;
    finDirty = false;
    finError = "";
    if (path) {
      const doc = await api.doc("financials", path, "", true).catch((e) => ({ error: e.message }));
      if (path !== finPath()) return; // the file changed while it was read
      if (doc.error) finError = doc.error;
      else fin = { path, doc };
      // A file named but not there yet is written on Save.
      if (fin && !doc.exists) finDirty = true;
    }
    drawAssets();
    drawStatements();
  };
  const drawStatements = () => {
    if (!fin) {
      fill(stmtBox, finError ? null : h("p", { class: "muted small", id: "statements-none", text: "Statements are added when you choose an asset selection above." }));
    } else {
      const ctx = { dir: dirname(fin.path), choices: schema.scenario_choices };
      fill(stmtBox, stmtFields.map((f) => h("div", { class: "field", id: "field-" + f.key },
        h("span", { class: "label" }, f.name, f.unit ? h("span", { class: "unit", text: f.unit }) : null, shell.advanced ? h("span", { class: "key", text: f.key }) : null),
        field(f, fin.doc.values[f.key] ?? (f.defaulted ? f.default : ""), (v) => { fin.doc.values[f.key] = v === "" ? null : v; finChanged(); }, ctx),
        f.help ? h("div", { class: "help", text: f.help }) : null)));
    }
    // Under Advanced: the statements file, and the file as text.
    fill(finAdvBox, shell.advanced ? h("div", { class: "field wide", id: "field-financials" }, h("span", { class: "label" }, runF.financials.name, h("span", { class: "key", text: "financials" })),
      h("div", { class: "stack" }, field(runF.financials, rv.financials || NONE, (v) => { rv.financials = v || NONE; pm.touch("run"); readStatements(); }, pm.ctxRun),
        finPath() ? button("Financials file (text)", editFinancials, "small", { id: "financials-text" }) : null)) : null);
  };
  // saveStatements writes the changed statements file (its other keys as
  // they are), or the new one: written even before it loads (a draft),
  // what it still needs then said.
  const saveStatements = async () => {
    if (!finDirty || !fin) return true;
    const r = await api.saveDoc({ kind: "financials", path: fin.path, values: fin.doc.values, draft: !fin.doc.exists });
    if (!r.saved) { shell.banner("bad", basename(fin.path) + " not saved:", r.errors); return false; }
    if (!r.ok) shell.banner("bad", "Saved, but " + basename(fin.path) + " does not load:", r.errors);
    fin.doc.exists = true;
    finDirty = false;
    return true;
  };
  // The statements file as text, for keys the page does not draw.
  const editFinancials = async () => {
    const res = await editText(finPath(), "financials");
    if (!res) return;
    if (!res.ok) shell.banner("bad", "Saved, but the file does not load:", res.errors);
    else toast("Saved");
    shell.changed();
    readStatements();
  };

  // ---- 6. Sensitivities to run ------------------------------------------
  const sensBox = h("div", { class: "stack" });
  const sensNames = pm.sensNames;
  const sensPicked = () => (rv.sensitivities_run && rv.sensitivities_run.length ? rv.sensitivities_run.filter((n) => sensNames.includes(n)) : sensNames);
  const drawSens = () => {
    if (!rv.sensitivities) { fill(sensBox, h("p", { class: "muted small" }, "This projection names no sensitivities file. ", h("a", { href: "#/sensitivities/all", text: "Sensitivities › All sensitivities" }))); return; }
    const on = !pm.skip();
    fill(sensBox,
      segmented("Run sensitivities", [{ value: true, label: "Run sensitivities", attrs: { "data-sens-run": "yes" } }, { value: false, label: "Base only", attrs: { "data-sens-run": "no" } }], on,
        (yes) => { pm.setSkip(!yes); drawSens(); later(); }),
      h("div", { class: "row pchips" }, on ? sensNames.map((n) => h("label", { class: "chip pchip" },
        h("input", { type: "checkbox", checked: sensPicked().includes(n), "aria-label": n, onchange: (e) => {
          let cur = sensPicked().filter((x) => x !== n);
          if (e.target.checked) cur = sensNames.filter((x) => x === n || cur.includes(x));
          rv.sensitivities_run = cur.length === sensNames.length ? [] : cur;
          pm.touch("run");
        } }), n)) : null,
      on && !sensNames.length ? h("span", { class: "muted small", text: "The sensitivities file has none yet." }) : null,
      h("a", { class: "small", href: "#/sensitivities/all", text: "All sensitivities" })));
  };

  // ---- the read-back ----------------------------------------------------
  const readback = h("p", { id: "proj-readback" });
  const drawReadback = () => {
    const words = { inforce: "in-force", sales: "new sales", both: "in-force and new sales" };
    const prods = pm.products().map((l) => [l, pm.mode(l.name)]).filter(([, mode]) => mode)
      .map(([l, mode]) => [b(l.name), ` (${words[mode]})`]);
    const years = pm.valueOf("horizon_years") ?? (pm.projF.horizon_years && pm.projF.horizon_years.default);
    const date = pm.valueOf("valuation_date");
    let asset = null;
    const on = income();
    if (!on && !finError) asset = "with no investment income";
    else if (on === "nier") asset = fin.doc.values.nier != null ? ["earning a fixed ", b(pct(fin.doc.values.nier)), " a year"] : "earning a fixed rate (not set yet)";
    else if (on === "asset_portfolio") {
      const ps = scopedPorts() || (rv.portfolios && rv.portfolios.length ? rv.portfolios : null);
      asset = [ps && !ps.length ? "backed by no portfolio" : ps ? ["backed by the ", ...and(ps.map(b)), ps.length === 1 ? " portfolio" : " portfolios"] : "backed by every portfolio",
        rv.strategy ? [" reinvesting with ", b(rv.strategy)] : " holding cash"];
    }
    const setKey = pm.pathOf("scenarios.interest") ? "scenarios.interest" : pm.pathOf("scenarios.index") ? "scenarios.index" : "";
    const n = scenariosRun();
    const scen = setKey ? ["on ", b(setName(pm.pathOf(setKey))), n != null ? ` (${plural(n, "scenario")})` : ""] : "on no scenario set";
    const res = rv.reserves && rv.reserves !== NONE ? ["with ", b(basename(rv.reserves).replace(/\.yaml$/, "").replace(/_/g, " ")), " reserves"] : "with no reserves";
    const sens = pm.sensitivitiesRun();
    fill(readback, "Projects ", ...(prods.length ? and(prods).flat() : ["no products"]),
      " from ", b(date || "a valuation date not set"), " for ", b(years != null ? plural(Number(years), "year") : "a horizon not set"), ", ",
      ...[asset, ", "].filter(Boolean).flat(2), ...[scen].flat(), ", ", ...[res].flat(), ".",
      sens ? ` Runs ${plural(sens, "sensitivity").replace(/sensitivitys$/, "sensitivities")}.` : "",
      rv.out ? [" Writes to ", h("code", { text: rv.out }), "."] : "");
  };

  // ---- Advanced: which files the run reads ------------------------------
  const openRun = async () => {
    const p = await pickFile({ start: runPath, title: "Run file" });
    if (!p) return;
    await api.selectRunFile(p);
    location.hash = "#/projection";
    window.dispatchEvent(new HashChangeEvent("hashchange"));
  };

  // ---- Check and Run: their results and refusals in the run panel -------
  const panel = shell.runPanel;
  const link = (href, text) => h("a", { href, text });
  const counted = pm.readCounts().then(drawLines);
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
      const names = blocked.map((b) => b.name);
      const who = names.length > 1 ? names.slice(0, -1).join(", ") + " and " + names[names.length - 1] + "'s in-force files have" : names[0] + "'s in-force file has";
      panel.notice("bad", h("span", { id: "run-needs" }, `Not run: ${who} codes, classes or strategy descriptions the product does not match, or a column it reads not mapped. `,
        link(`#/product/${encodeURIComponent(l.name)}/policies/inforce?src=${f}`, "Set it")));
      location.hash = `#/product/${encodeURIComponent(l.name)}/policies/inforce?src=${f}`;
      return false;
    }
    pm.dropIncomplete();
    // A model with no products runs: there is nothing to project, and
    // the run says so (MF1a).
    if (lines.length && !lines.some((l) => pm.included(l.name))) {
      panel.notice("bad", h("span", { id: "run-none", text: custom() ? "No product to run: tick a product under Products." : `No product to run: ${closedText()} holds none. Pick another item under Runs.` }));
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
      : h("div", { id: "check-errors" }, h("strong", { text: "Check found:" }), h("ul", {}, r.errors.map((e) => h("li", { text: e, "data-file-error": /cannot be (found|read)/.test(e) ? "" : null })))));
  };
  const run = async () => {
    if (!(await ready())) return;
    const r = await api.run({ path: runPath, no_save: true, skip_sensitivities: pm.skip() }).catch(() => null);
    if (r) panel.follow();
  };
  const btnRun = button("Run", run, "primary", { id: "proj-run" });
  // Run waits while a run goes on (any page's); Check does not.
  const drawRunBtn = (st) => {
    btnRun.disabled = !!(st && st.running);
    btnRun.title = btnRun.disabled ? "Another run is in progress" : "";
  };
  shell.setActions([button("Check", check, "", { id: "proj-check" }), btnRun]);
  drawRunBtn({ running: panel.running });
  const offRun = panel.onStatus(drawRunBtn);

  const card = (title, id, cls, ...body) => h("section", { class: "card section pcard" + (cls ? " " + cls : ""), id: id || null }, h("header", {}, h("h2", { text: title })), ...body);
  // What the run writes, under the output folder with Advanced on; the
  // rest of the run file's Advanced keys on the Advanced card.
  const OUTPUT_KEYS = ["policy_summary", "detail", "load_report", "seriatim"];
  const advancedKeys = runFields(schema, ITEM, true).filter((k) => k !== "scenarios" && !OUTPUT_KEYS.includes(k));
  const outCard = card("Output", "output-card", "", h("div", { class: "fields" }, pm.row(runF.out, rv, "run", pm.ctxRun),
    shell.advanced ? OUTPUT_KEYS.map((k) => pm.row(runF[k], rv, "run", pm.ctxRun)) : null));
  const body = h("div", { class: "stack" },
    card("Products", "products-card", "liabilities", scopeMenu, customBox,
      h("table", { class: "lines", id: "scope-lines" }, linesHead, linesBox), scopeNote, scopeReadback),
    card("Dates", "dates-card", "", datesNote, datesBox),
    card("Asset portfolio", "asset-portfolio-card", "assets", assetBox),
    card("Scenarios", "scenarios-card", "scenarios", scenBox, sizeBox),
    card("Basis and statements", "basis-card", "", h("div", { class: "fields" }, basisRow("reserves"), basisRow("nonforfeiture")), stmtBox, finAdvBox),
    card("Sensitivities", "field-sensitivities_run", "", sensBox),
    outCard,
    shell.advanced ? card("Advanced", "advanced-card", "", h("div", { class: "fields" }, advancedKeys.map((k) => pm.row(runF[k], rv, "run", pm.ctxRun))),
      // The model's created_with, read only (MF1a, P11).
      pv.created_with ? h("p", { class: "muted small", id: "created-with", text: `${pm.projF.created_with.name}: Actuarigo ${pv.created_with}` }) : null,
      h("div", { class: "row" }, button("Open another run file…", openRun, "small"))) : null);
  fill(main, h("div", { class: "projpage" },
    pm.readOnly ? h("div", { class: "banner warn", id: "proj-readonly" }, h("strong", { text: pm.cur.name + ": " }), pm.cur.warning + ". ",
      h("a", { href: "#/doc/projection/" + encodeURIComponent(pm.cur.projection_file), text: "Open it" })) : null,
    h("section", { class: "card readbackcard" }, readback),
    pm.readOnly ? h("fieldset", { class: "readonly", disabled: true }, body) : body));
  shell.rail({ sections: [["products-card", "Products"], ["dates-card", "Dates"], ["asset-portfolio-card", "Asset portfolio"], ["scenarios-card", "Scenarios"],
    ["basis-card", "Basis and statements"], ["field-sensitivities_run", "Sensitivities"], ["output-card", "Output"], ...(shell.advanced ? [["advanced-card", "Advanced"]] : [])]
    .map(([id, label]) => ({ id, label })) });
  drawDates();
  drawScenarios();
  api.scenarioSets().then((r) => { sets = r.sets; drawScenarios(); }).catch(() => {});
  drawScope();
  drawLines();
  drawLineChips();
  drawSens();
  await readStatements();
  later();
  return { leave: () => { off(); offRun(); } };
});
