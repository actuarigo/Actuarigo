// pages/home.js: Home (#/home), the model at a glance and the app's
// landing page: one row per projection (/api/home, /api/projections'
// order), reading left to right: the projection (its dates, its last run,
// Run), its liabilities (the products it runs, by mode, with their
// records, an incomplete product tagged with its first reason), its
// assets (the investment income, portfolios and strategy), its economic
// scenarios and its results, with the sensitivities it runs under the
// row. Nothing is edited here: every card opens the page where that thing
// is edited: the projection's own page (#/projection/<name>, which makes
// it current) for its name, its assets and its scenarios; for the others,
// a row not the current projection made current first
// (shell.switchProjection; canceled, nothing happens). Nothing says which
// projection is current (the server lists it first). Each row's ⋯ menu
// (rowMenu) opens the projection's page, and duplicates, renames (a
// projection in projections/ only) and removes it (always offered: when it
// cannot be done it says why); a read-only row (a projection file that
// lists its own products) is tagged "edit as text". Run runs a row's
// run file as the projection page's Run does, with the viewer's
// sensitivities choice, followed in the run panel (shell.js), whose poller
// Home reads too; while a run is in progress (any page's) the other rows' Run
// waits, and a row with an incomplete product cannot run (Home never
// drops a line from a run file). Each row says whether its results still
// match its inputs (freshness: up to date, out of date naming the first
// file that changed, not run, didn't finish, or untracked), and "Run
// what's out of date" in the heading runs every row that needs it whose
// products are all complete, one after another on the server
// (api.runQueue), in the rows' order. Below the rows, New projection
// (newprojection.js), which opens the new projection's page, and beside it
// New valuation (valuations_home.js, VP2a), whose Valuations section sits
// above the projections when the model lists one; the heading's count
// line is the server's (home.summary). A model with no products offers New product
// (newproduct.js) above them. The chevrons between the cards and the
// "Also used by" lines are each one class on the page (chevrons,
// also-used), to take off. With no model open, Home is the start screen
// (modelmenu.js startScreen, MF1b).

import { api } from "../api.js";
import { h, button, fill, pctText, modal, toast } from "../ui.js";
import { pages, shell, routeShown } from "../shell.js";
import { model, lineIncomplete } from "../model.js";
import { writtenText } from "./results.js";
import { getSkip } from "./projection_model.js";
import { newProjection, askProjectionName } from "./newprojection.js";
import { refusedWhy } from "./remove.js";
import { newProduct } from "./newproduct.js";
import { valuationsSection, newValuation } from "./valuations_home.js";
import { homeMenu, freshDot, freshWords } from "./homemenu.js";
import { startScreen } from "../modelmenu.js";

// The browser fallback's note, once closed, stays closed for the session
// (sessionStorage; this page's memory when that is not kept).
let windowNoteShut = false;
const WINDOW_NOTE_KEY = "actuarigo.windowNoteClosed";
function windowNoteClosed() {
  try { return windowNoteShut || sessionStorage.getItem(WINDOW_NOTE_KEY) === "1"; } catch (e) { return windowNoteShut; }
}
function closeWindowNote() {
  windowNoteShut = true;
  try { sessionStorage.setItem(WINDOW_NOTE_KEY, "1"); } catch (e) { /* not kept */ }
}

// MAX_PRODUCTS is how many products a row shows before "+ n more".
const MAX_PRODUCTS = 4;

// The column icons: 24 px stroke paths.
const ICONS = {
  projection: ["M4 5h16v14H4z", "M4 9h16", "M9 9v10"],
  liabilities: ["M7 3h7l4 4v14H7z", "M14 3v4h4", "M10 12h5", "M10 16h5"],
  assets: ["M4 18h16", "M6 18V11", "M10 18V7", "M14 18v-9", "M18 18V5"],
  scenarios: ["M3 17c3-1 4-8 7-8s3 5 6 5 3-6 5-7", "M3 21h18"],
  results: ["M5 4h14v16H5z", "M8 9h8", "M8 13h8", "M8 17h5"],
};

function icon(kind) {
  const ns = "http://www.w3.org/2000/svg";
  const svg = document.createElementNS(ns, "svg");
  svg.setAttribute("viewBox", "0 0 24 24");
  svg.setAttribute("class", "hicon " + kind);
  svg.setAttribute("aria-hidden", "true");
  for (const d of ICONS[kind]) {
    const p = document.createElementNS(ns, "path");
    p.setAttribute("d", d);
    svg.append(p);
  }
  return svg;
}

const COLUMNS = [["projection", "Projection"], ["liabilities", "Liabilities"], ["assets", "Assets"], ["scenarios", "Economic scenarios"], ["results", "Results"]];

const plural = (n, one, many) => `${n.toLocaleString()} ${n === 1 ? one : many}`;
const pct = (r) => pctText(r);

// alsoText: "Also used by Life", "Also used by Life and 2 more" (every
// name in its title).
const alsoText = (names) => h("div", { class: "alsoin muted small", title: names.join(", "),
  text: "Also used by " + names[0] + (names.length > 1 ? ` and ${names.length - 1} more` : "") });

// scenarioCount: "1,000 scenarios", "scenarios 1–50 of 1,000".
const scenarioCount = (sc) => (sc.count === sc.total ? plural(sc.total, "scenario", "scenarios")
  : `scenario${sc.count === 1 ? "" : "s"} ${sc.run.replace(/-/g, "–")} of ${sc.total.toLocaleString()}`);

// incomplete and records are read once per line for every row.
let incompleteOf = {}, recordsOf = {}, summaryFor = {};


pages.register("home", async ({ shown }) => {
  const main = shell.main();
  shell.setCrumbs([]);
  let alive = true;
  incompleteOf = {};
  recordsOf = {};
  summaryFor = {};
  let m;
  try {
    m = await model(true);
  } catch (e) {
    // No model open: the start screen (MF1b, P7); an open model that
    // does not read says why.
    const st = await api.state().catch(() => ({}));
    if (!shown()) return;
    if (st.model_open) fill(main, h("div", { class: "home" }, h("h1", { text: "Home" }), h("div", { class: "card", id: "home-error" }, h("p", { text: e.message }))));
    else await startScreen(main, shown);
    return;
  }

  // ---- the run: which row runs, how long it has run --------------------
  let running = null; // the run status while a run is in progress
  // queue is the last queue's status (st.queue), while it runs and after,
  // until another run starts: its failures stay on their rows.
  let queue = null;
  // lastFailed is the last single run's failure ({run_file, error}): its row says why.
  let lastFailed = null;

  // onRun follows the run through the run panel's poller (shell.js), which
  // also says how it ended: a queue's run that ended redraws its row, the
  // end of the run every row.
  const onRun = async (st) => {
    if (!alive) return;
    const was = queue;
    queue = st.queue || null;
    // A single run that failed: its card says why (the panel only that it
    // didn't run, EM_1).
    lastFailed = !st.running && st.error && !st.queue && st.kind !== "period" && st.kind !== "period_verify" && st.kind !== "valuation" ? { run_file: st.run_file, error: st.error } : null;
    if (st.running) {
      running = st;
      if (queue && was && queue.done !== was.done) await redraw(true);
      else drawRun();
      return;
    }
    if (!running) {
      // A valuation's run that ended before a read saw it running (VP3a):
      // its row read again all the same.
      if (st.kind === "valuation" && st.seq !== endedSeq) {
        endedSeq = st.seq;
        await redraw();
      }
      return;
    }
    running = null;
    endedSeq = st.seq;
    await redraw();
  };
  let endedSeq = null;

  // ---- links: a row not current is made current first ------------------
  const go = (p, href) => async (e) => {
    if (p.current) return;
    e.preventDefault();
    if (await shell.switchProjection(p.run_file)) location.hash = href;
  };
  const link = (p, href, attrs, ...children) => h("a", { href, ...attrs, onclick: go(p, href) }, ...children);
  // page is the row's projection page, at an anchor: it makes the
  // projection current itself.
  const page = (p, anchor) => "#/projection/" + encodeURIComponent(p.name) + (anchor ? "?s=" + anchor : "");
  const pageLink = (p, anchor, attrs, ...children) => h("a", { href: page(p, anchor), ...attrs }, ...children);
  // A page this release leaves out is named as text.
  const maybe = (p, href, attrs, ...children) => (routeShown(href) ? link(p, href, attrs, ...children) : h("span", attrs, ...children));

  let home = null;
  const runBoxes = {}; // run file → its Run box
  const rowState = {}; // run file → {p, blocked: line or "", known: blocked is read}
  let queueBox = null; // the heading's "Run what's out of date"

  // linesRun are the lines a projection runs of one of its products.
  const linesRun = (prod) => {
    const l = m.lines.find((x) => x.name === prod.line);
    const own = prod.mode !== "sales" || !m.linkedOf(prod.line).length;
    return [...(own && l ? [l] : []), ...prod.sales_lines.map((n) => m.lines.find((x) => x.name === n)).filter(Boolean)];
  };
  // summaryOf is a line's in-force summary, read once: its records, and
  // its classes a keyed table has no rates for (class_note, EM_2b), which
  // the run refuses, so the row can't run, as for an incomplete product.
  const summaryOf = (l) => (summaryFor[l.name] ||= api.summary({ line: l.name }).catch(() => null));
  const incomplete = (l) => (incompleteOf[l.name] ||= Promise.all([lineIncomplete(m, l, true).then((r) => r.reasons).catch(() => []),
    l.inforce ? summaryOf(l) : null]).then(([why, s]) => [...why, ...(s && s.class_note ? [s.class_note.short] : [])]));
  // records: the records the run projects, after the line's load filter
  // (keep_records) when it has one.
  const records = (l) => (recordsOf[l.name] ||= (l.keep_records || []).length
    ? api.keepPreview({ line: l.name, keep_records: l.keep_records }).then((r) => (r && !r.error ? r.kept : 0)).catch(() => 0)
    : summaryOf(l).then((s) => (s && s.records ? s.records : 0)));

  // drawRun draws each row's Run: Running… and Stop on the row running,
  // Waiting on a row a queue runs later, Run elsewhere (waiting while
  // another runs, or blocked by an incomplete product); and the heading's
  // Run what's out of date.
  const drawRun = () => {
    const active = queue && queue.active ? queue : null;
    for (const [run, box] of Object.entries(runBoxes)) {
      const { p, blocked, reason, pastEnd } = rowState[run];
      const failed = (queue && queue.failed.find((f) => f.run_file === run)) || (lastFailed && lastFailed.run_file === run ? lastFailed : null);
      const note = failed && !(active && active.current === run) ? h("div", { class: "tag warn", title: failed.error, text: "Didn't run: " + failed.error }) : null;
      if (active ? active.current === run : running && (running.run_file ? running.run_file === run : running.out === p.out)) {
        fill(box, h("span", { class: "running", text: `Running… ${running ? running.elapsed : ""}` }), " ",
          button("Stop", () => api.stopRun(), "link", { "data-stop": p.name }));
        continue;
      }
      if (active && active.runs.indexOf(run) > active.done) {
        fill(box, h("span", { class: "muted", "data-waiting": p.name, text: "Waiting" }));
        continue;
      }
      // pastEnd: the scenarios card's one note says why; the row adds none.
      const why = running ? "Another run is in progress" : pastEnd ? "Can't run: " + reason : blocked ? `Can't run ${blocked}${reason ? ": " + reason : ""}` : "";
      fill(box, button("Run", () => runRow(p), "small primary", { "data-run": p.name, disabled: !!why, title: why || `Run ${p.name}` }), note,
        !why.startsWith("Another") && blocked && reason && !pastEnd ? h("div", { class: "muted small", "data-cant-run": p.name, text: "Can't run: " + reason }) : null);
    }
    drawQueue();
  };
  // needsRun: a row whose results do not match its inputs, or that has none.
  const needsRun = (p) => p.freshness.state !== "up_to_date";
  // drawQueue draws Run what's out of date (n): the rows that need a run
  // and can run, and the ones it skips for an incomplete product.
  const drawQueue = () => {
    if (!queueBox || !home) return;
    const rows = home.projections.map((p) => rowState[p.run_file]).filter((r) => r && needsRun(r.p));
    const known = rows.every((r) => r.known);
    const runs = rows.filter((r) => !r.blocked).map((r) => r.p);
    // A row whose scenarios go past the set's end is left out, said once
    // on its scenarios card, not again here.
    const skips = rows.filter((r) => r.blocked && !r.pastEnd);
    const why = running ? "Another run is in progress" : !known ? "Reading the products…" : "";
    fill(queueBox,
      runs.length || skips.length || !known || rows.some((r) => r.pastEnd) ? button(`Run what's out of date (${runs.length})`, () => runQueue(runs), "primary", { id: "home-run-queue", disabled: !!why || !runs.length, title: why })
        : button("Projections are up to date", null, "", { id: "home-run-queue", disabled: true }),
      known && skips.length ? h("div", { class: "muted small", id: "home-skips", text: "Skips " + skips.map((r) => `${r.p.name}: ${r.reason ? r.reason[0].toLowerCase() + r.reason.slice(1) : `${r.blocked} can't run`}`).join("; ") }) : null);
  };
  const runQueue = async (rows) => {
    const r = await api.runQueue({ runs: rows.map((p) => ({ path: p.run_file, skip_sensitivities: getSkip(p.run_file) })) }).catch(() => null);
    if (!r || !alive) return;
    running = { elapsed: "0s" };
    queue = { runs: rows.map((p) => p.run_file), done: 0, total: rows.length, current: "", failed: [], active: true };
    drawRun();
    shell.runPanel.follow();
  };
  const runRow = async (p) => {
    const r = await api.run({ path: p.run_file, no_save: true, skip_sensitivities: getSkip(p.run_file) }).catch(() => null);
    if (!r || !alive) return;
    running = { out: p.out, run_file: p.run_file, elapsed: "0s" };
    queue = null;
    drawRun();
    shell.runPanel.follow();
  };

  // ---- the cards -------------------------------------------------------
  // freshText: the row's status, a dot and its words (the color never
  // alone): green up to date, amber out of date, didn't finish or
  // untracked, gray not run.
  const freshText = (p) => {
    const [tone, text] = freshWords(p);
    return freshDot(tone, p.freshness.state, text, p.freshness.title);
  };
  // ---- the row's ⋯ menu --------------------------------------------------
  // change makes one change to the model's projections
  // (api.changeProjections) and reads Home again.
  const change = async (req, done) => {
    const r = await api.changeProjections(req).catch((e) => {
      if (req.action === "rename") toast(e.message);
      return null;
    });
    if (!r) return;
    toast(done);
    shell.changed();
  };
  const names = () => home.projections.map((q) => q.name);
  const duplicate = async (p) => {
    const n = await askProjectionName("Duplicate " + p.name, p.name + "_2", names(), "Duplicate");
    if (n) await change({ action: "duplicate", run_file: p.run_file, name: n }, "Added " + n);
  };
  const rename = async (p) => {
    const n = await askProjectionName("Rename " + p.name, p.name, names(), "Rename");
    if (n) await change({ action: "rename", run_file: p.run_file, name: n }, "Renamed to " + n);
  };
  const remove = async (p) => {
    if (!p.removable) { await refusedWhy(`Remove ${p.name}?`, h("p", { class: "removewhy", text: p.remove_why })); return; }
    const last = home.projections.length === 1;
    const ok = await modal({ title: `Remove ${p.name}?`, body: h("p", { text: last ? "Its output folder is kept. It is the only projection: the model and its products stay, and you can add a new projection from Home." : "Its output folder is kept." }),
      actions: [{ label: "Cancel" }, { label: "Remove", primary: true, value: true }] });
    if (ok) await change({ action: "remove", run_file: p.run_file }, "Removed " + p.name);
  };
  // rowMenu is the ⋯ button beside a row's name and its menu (homemenu.js):
  // Open to the page, the others run.
  const rowMenu = (p) => homeMenu(p.name, [
    { label: "Open", desc: "Products, dates, assets, scenarios", attrs: { "data-act": "open", href: page(p, "") } },
    { label: "Duplicate…", desc: "", act: () => duplicate(p), attrs: { "data-act": "duplicate" } },
    { label: "Rename…", desc: "", act: () => rename(p), attrs: { "data-act": "rename" } },
    { label: "Remove…", desc: "", act: () => remove(p), attrs: { "data-act": "remove", class: "menuitem bad" } }]);

  const projectionCell = (p) => {
    const status = freshText(p);
    const box = h("div", { class: "hrun" });
    runBoxes[p.run_file] = box;
    return h("div", { class: "hcell hproj" },
      h("div", { class: "row hnamerow" }, pageLink(p, "", { class: "hname", text: p.name }), rowMenu(p)),
      p.warning ? h("div", {}, h("span", { class: "tag warn", "data-readonly": p.name, title: p.warning, text: "edit as text" })) : null,
      // A blank date or horizon draws nothing (MF1a).
      h("div", { class: "muted small", text: [p.valuation_date ? `Valued ${p.valuation_date}` : "", p.horizon_years ? plural(p.horizon_years, "year", "years") : ""].filter(Boolean).join(" · ") }),
      h("div", { class: "small hstatus" }, status),
      box);
  };

  const productLine = (p, prod) => {
    const mode = prod.mode === "both" ? "+ new sales" : prod.mode === "sales" ? (m.linkedOf(prod.line).length ? "new sales only" : "new sales") : "";
    const recs = h("span", { class: "muted small hrecs" });
    const l = m.lines.find((x) => x.name === prod.line);
    if (l && prod.mode !== "sales") records(l).then((n) => alive && fill(recs, plural(n, "record", "records")));
    return link(p, "#/product/" + encodeURIComponent(prod.line), { class: "hprod", "data-product": prod.line },
      h("span", { class: "hprodname", text: prod.line }), h("span", { class: "muted small", text: prod.label }),
      mode ? h("span", { class: "small hmode", text: mode }) : null, recs);
  };

  const liabilitiesCard = (p) => {
    const items = p.products.map((prod) => productLine(p, prod));
    const more = items.length > MAX_PRODUCTS ? button(`+ ${items.length - MAX_PRODUCTS} more`, (e) => {
      items.slice(MAX_PRODUCTS).forEach((a) => a.classList.remove("hidden"));
      e.target.remove();
    }, "link small hmore") : null;
    items.slice(MAX_PRODUCTS).forEach((a) => a.classList.add("hidden"));
    const also = [...new Set(p.products.flatMap((x) => x.also_in))];
    // A projection on an entity or a block (ST3b): that name, with the
    // products it resolves to now as its small line.
    if (p.scope) {
      return h("div", { class: "hcell hcard liabilities" },
        pageLink(p, "products-card", { class: "hprod", "data-scope": p.scope.label, title: p.products.map((x) => x.line).join(", ") },
          h("span", { class: "hprodname", text: p.scope.label }), h("span", { class: "muted small", text: plural(p.scope.products, "product", "products") })),
        also.length ? alsoText(home.projections.filter((q) => also.includes(q.name)).map((q) => q.name)) : null,
        h("span", { class: "chev", "aria-hidden": "true", text: "›" }));
    }
    return h("div", { class: "hcell hcard liabilities" },
      items.length ? h("div", { class: "hprods" }, items, more)
        : h("p", { class: "muted small", text: m.lines.length ? "No products" : "No products yet" }),
      also.length ? alsoText(home.projections.filter((q) => also.includes(q.name)).map((q) => q.name)) : null,
      h("span", { class: "chev", "aria-hidden": "true", text: "›" }));
  };

  const assetsCard = (p) => {
    const a = p.assets;
    let body;
    if (a.error) body = h("span", { class: "tag warn", title: a.error, text: "Financials can't be read" });
    else if (a.income === "asset_portfolio") {
      body = [
        a.every_portfolio ? h("div", { title: a.portfolios.join(", ") }, maybe(p, "#/assets/portfolios", {}, "Every portfolio"))
          : h("div", { class: "hlist" }, a.portfolios.map((n, i) => [i ? ", " : null, maybe(p, "#/portfolio/" + encodeURIComponent(n), { "data-portfolio": n }, n)])),
        a.strategy ? h("div", { class: "small" }, "Reinvests with ", maybe(p, "#/strategy/" + encodeURIComponent(a.strategy), { "data-strategy": a.strategy }, a.strategy))
          : h("div", { class: "muted small", text: "No reinvestment strategy" }),
      ];
    } else if (a.income === "nier") {
      body = [h("div", {}, pageLink(p, "asset-portfolio-card", { "data-income": "nier" }, "Fixed earned rate " + (a.nier_rate != null ? pct(a.nier_rate) : a.nier_table ? "from the table " + a.nier_table : ""))),
        h("div", { class: "muted small", text: "No asset portfolio" })];
    } else body = pageLink(p, "asset-portfolio-card", { class: "muted", "data-income": "none" }, "No investment income");
    return h("div", { class: "hcell hcard assets" }, body, a.also_in.length ? alsoText(a.also_in) : null,
      h("span", { class: "chev", "aria-hidden": "true", text: "›" }));
  };

  const scenariosCard = (p) => {
    const sc = p.scenarios;
    // past_end: the set reads but the chosen scenarios go past its end;
    // its words stand where the count would, quietly.
    const body = sc.error && !sc.past_end ? h("span", { class: "tag warn", title: sc.error, text: "Scenario set can't be read" })
      : !sc.interest_set && !sc.index_set ? h("span", { class: "muted", text: "No scenario set" })
      : [sc.interest_set ? h("div", {}, h("strong", { text: sc.interest_set })) : null,
        sc.past_end ? h("div", { class: "muted small", "data-past-end": "", text: sc.error })
          : sc.total ? h("div", { class: "small", text: scenarioCount(sc) }) : null,
        sc.index_set && sc.interest_set ? h("div", { class: "small" }, "Index: ", sc.index_set) : sc.index_set ? h("div", {}, h("strong", { text: sc.index_set })) : null];
    return h("div", { class: "hcell hcard scenarios" },
      pageLink(p, "scenarios-card", { class: "hcardlink", "data-scenarios": p.name }, body),
      sc.also_in.length ? alsoText(sc.also_in) : null,
      h("span", { class: "chev", "aria-hidden": "true", text: "›" }));
  };

  const resultsCard = (p) => {
    const lr = p.last_run;
    const stale = ["out_of_date", "untracked"].includes(p.freshness.state);
    return h("div", { class: "hcell hcard results" }, lr
      ? [stale ? h("div", { class: "small warntext", "data-stale": p.name, text: "Results are out of date" }) : null,
        link(p, "#/outputs/run/" + encodeURIComponent(lr.dir), { "data-results": p.name }, stale ? "Open last results →" : "Open results →"),
        h("div", { class: "muted small", text: writtenText(lr.written) })]
      : h("span", { class: "muted", text: "No results yet" }));
  };

  const sensStrip = (p) => h("div", { class: "hsens small" }, h("span", { class: "muted", text: "Sensitivities" }),
    p.sensitivities_error ? h("span", { class: "tag warn", title: p.sensitivities_error, text: "Sensitivities file can't be read" })
      : p.sensitivities.length ? p.sensitivities.map((n) => link(p, "#/sensitivity/" + encodeURIComponent(n), { class: "chip", "data-sens": n }, n))
      : h("span", { class: "muted", text: "None" }),
    link(p, "#/sensitivities/new", { class: "hadd" }, "+ Add"));

  const row = (p) => {
    rowState[p.run_file] = { p, blocked: "", known: false };
    // Run waits for every product it runs to be read; an incomplete one
    // blocks it.
    Promise.all(p.products.flatMap((prod) => linesRun(prod).map((l) => incomplete(l).then((why) => (why.length ? { name: l.name, why: why[0] } : null))))).then((found) => {
      if (!alive) return;
      const first = found.find(Boolean);
      // Scenarios past the set's end: the run stops there, and a product
      // read without the scenarios would only give a misleading reason.
      if (p.scenarios.past_end) Object.assign(rowState[p.run_file], { blocked: "scenarios", reason: p.scenarios.error, pastEnd: true, known: true });
      else Object.assign(rowState[p.run_file], { blocked: first ? first.name : "", reason: first ? first.why : "", known: true });
      drawRun();
    });
    return h("article", { class: "hrow card", id: "home-row-" + p.name, "data-projection": p.name },
      h("div", { class: "hgrid" }, projectionCell(p), liabilitiesCard(p), assetsCard(p), scenariosCard(p), resultsCard(p)),
      sensStrip(p));
  };

  // The one note when the program opened in the browser because its own
  // window could not start (DW1): shown until closed, then not again this
  // session.
  const windowNote = () => {
    if (!home.window_note || windowNoteClosed()) return null;
    const box = h("p", { class: "muted small", id: "home-window-note" },
      home.window_note, " ",
      h("button", { type: "button", class: "x", "aria-label": "Dismiss", onclick: () => { closeWindowNote(); box.remove(); } }, "✕"));
    return box;
  };

  // ---- the page --------------------------------------------------------
  const draw = () => {
    for (const k of Object.keys(runBoxes)) delete runBoxes[k];
    const rows = home.projections;
    // The valuations above the projections (VP2a), when the model lists one.
    const valuations = valuationsSection(home);
    queueBox = h("div", { class: "hqueue" });
    fill(main, h("div", { class: "home chevrons also-used" },
      h("div", { class: "row hhead1" }, h("div", { class: "grow" }, h("h1", { text: home.model || "Home" }), h("div", { class: "muted small", id: "home-summary", text: home.summary })), queueBox),
      windowNote(),
      valuations,
      valuations ? h("h2", { text: "Projections" }) : null,
      h("p", { class: "muted", text: "Each projection reads left to right: what it projects, what backs it, which scenarios, and what comes out." }),
      home.error ? h("div", { class: "banner bad", text: home.error }) : null,
      !m.lines.length ? h("div", { class: "card hfirst", id: "home-first-product" }, h("h2", { text: "Add your first product" }),
        h("p", { class: "muted", text: "A product is a block of policies on its own assumptions. Every projection below runs it once it is set up." }),
        button("New product…", () => newProduct(m), "primary")) : null,
      rows.length ? h("div", { class: "hgrid hhead", "aria-hidden": "true" }, COLUMNS.map(([k, label]) => h("div", { class: "hcol " + k }, icon(k), h("span", { text: label })))) : null,
      // No projection (a new model, or every one removed): the products
      // stay; a projection runs them.
      !rows.length && m.lines.length ? h("div", { class: "card hfirst", id: "home-no-projections" }, h("h2", { text: "No projections yet" }),
        h("p", { class: "muted", text: "A projection runs some of the model's products on its own dates, scenarios and basis. Add one to run them." })) : null,
      rows.map(row),
      // New projection, and beside it New valuation (VP2a: always, but in
      // a build that hides the Assets menu, P13).
      h("div", { class: "hnewrow" + (home.new_valuation ? " two" : "") },
        button(rows.length ? "+ New projection" : "Add a projection", async () => {
          const n = await newProjection(m, rows);
          if (n) location.hash = "#/projection/" + encodeURIComponent(n);
        }, "hnew", { id: "home-new-projection" }),
        home.new_valuation ? button("+ New valuation", () => newValuation(), "hnew", { id: "home-new-valuation" }) : null)));
    drawRun();
  };
  // redraw reads Home again; light (a queue's run ended) keeps the
  // products as they were read.
  let redraws = 0;
  const redraw = async (light) => {
    const read = ++redraws;
    const got = await api.home().catch(() => null);
    if (!alive || !got || read !== redraws) return;
    if (!light) {
      // Product lists and records may have changed: read them again.
      const nextModel = await model(true).catch(() => m);
      if (!alive || read !== redraws) return;
      m = nextModel;
      incompleteOf = {};
      recordsOf = {};
      summaryFor = {};
    }
    if (alive && read === redraws) {
      home = got;
      draw();
    }
  };

  home = await api.home();
  const st = await shell.runPanel.status();
  if (!shown()) return;
  queue = (st && st.queue) || null;
  if (st && st.running) running = st;
  endedSeq = st ? st.seq : null;
  if (st && !st.running && st.error && !st.queue && st.kind !== "period" && st.kind !== "period_verify" && st.kind !== "valuation") lastFailed = { run_file: st.run_file, error: st.error };
  draw();
  const offRun = shell.runPanel.onStatus(onRun);
  const off = shell.onChanged(() => alive && redraw());
  return { leave: () => { alive = false; offRun(); if (off) off(); } };
});
