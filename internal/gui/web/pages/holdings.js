// pages/holdings.js: Assets › Holdings files: a card per portfolio (a
// chooser over them when there are many), each of its holdings and cash
// flow files a row: what it holds (the record its format reads), its
// format (Edit), rows read, accepted and rejected, its par, book and market
// value (holdings) or assets and scenarios (cash flows), its warnings, and
// Show the first rows, Show in folder, Replace… and Remove (the data file
// stays on disk). The cross-file problems a run checks (external holdings
// without flows, flows without a holding, par mismatches, an ID in two
// files) sit at the top of the card, each count with "show the IDs". Add:
// one button per thing a file can hold (bond holdings, external holdings,
// external cash flows), each picking a file, then a saved format whose
// record fits (those reading the file's header first) or New format…, the
// wizard with the file as its sample and the record already set, which
// comes back here and adds the file (?add=<portfolio>&file=&layout=, the
// wizard appending the layout it saved). What the file holds is asked
// once: by the button. The portfolio page (portfolios.js) shows its own
// card.
//
// AM5a: a schedule, call schedule or penalties file is a sub-row under the
// holdings file it is read beside (the server's under); each card ends in
// the holdings table (every holding as its files give it, read with no
// date: record, shape, rating, par, maturity; WAL, final principal and
// extensions are a run's, PJ1a §5; GET /api/portfolios/holdings), filtered by its Show dropdown; and the page's
// one note (pageNote) is the incomeNote line merged with the yellow line
// (AM3d: the structured holdings rated below A, the count and the
// message, and "Show the N", the table narrowed to them).

import { api } from "../api.js";
import { h, button, modal, toast, basename, pickFile, csvTable, fill, money } from "../ui.js";
import { pages, shell } from "../shell.js";
import { removeAssetFile, whileRunning } from "./remove.js";
import { note, fileNote } from "../kit.js";

// incomeNote is the warning every Assets page draws at its top while the
// current projection does not read the assets: its investment income is
// the fixed rate on reserves (nier), or it has no financial statements
// (none). list is /api/portfolios' answer; "" (the financials do not read)
// and asset_portfolio draw nothing. The pages stay editable.
export const incomeNote = (list) => {
  const why = { nier: "This projection's investment income is a fixed rate on reserves", none: "This projection has no financial statements" }[list && list.income];
  if (!why) return null;
  const go = list.income === "none"
    ? h("a", { href: "#/projection?s=asset-portfolio-card", text: "choose Portfolio under Asset portfolio on the projection's page" })
    : h("a", { href: "#/projection?s=field-investment_income", text: "choose Portfolio under Asset portfolio on the projection's page" });
  return h("p", { class: "banner warn", id: "fixed-rate-note" }, why + ", so a run does not read the asset portfolios or strategies. To project investment income from the assets, ", go, ".");
};

// rowsNote is the portfolio page's quiet note while a run would stop at
// its files' rejected rows (Skip bad records off: the server's rows_note);
// null otherwise.
export function rowsNote(p) {
  if (!p || !p.rows_note) return null;
  const n = note("warn", p.rows_note);
  n.dataset.rowsNote = p.name;
  return n;
}

// pageNote is an Assets page's one note (AM5a): incomeNote's line first,
// then, for each portfolio shown with structured holdings below the yellow
// line, their count, the message and "Show the N" (onShow(p), when given:
// the page's table narrowed to them); null when neither applies.
export function pageNote(list, ps, onShow) {
  const income = incomeNote(list);
  const yellow = (ps || []).filter((p) => p.yellow_line && p.yellow_line.length).map((p) => {
    const n = p.yellow_line.length;
    return h("p", { class: "yellowline", "data-yellow-line": p.name },
      h("strong", { text: `${(ps.length > 1 ? p.name + ": " : "")}${count(n, "structured holding", "structured holdings")} ` }), p.yellow_line_text + ". ",
      onShow ? button(`Show the ${n.toLocaleString()}`, () => onShow(p), "link small", { "data-show-below": p.name }) : null);
  });
  if (!yellow.length) return income;
  const box = h("div", { class: "banner warn", id: "assets-note" });
  if (income) { income.className = ""; box.append(income); }
  box.append(...yellow);
  return box;
}

// yellowCount is a portfolio card's one line for the yellow line: the
// count, a link to its Holdings (null with none below the line).
export const yellowCount = (p) => (p.yellow_line && p.yellow_line.length
  ? h("a", { class: "tag warn", "data-yellow-count": p.name, title: p.yellow_line_text, href: "#/assets/holdings?portfolio=" + encodeURIComponent(p.name) + "&show=below",
    text: `${p.yellow_line.length.toLocaleString()} below A` }) : null);

const RECORD_WORDS = { bonds: "Bond", mortgages: "Mortgage loan", structured: "Structured", external: "External" };
const SHAPE_WORDS = { bullet: "bullet", schedule: "schedule", level_payment: "level payment", window: "window" };
const SHOWS = [["all", "All holdings"], ["bonds", "Bonds"], ["mortgages", "Mortgage loans"], ["structured", "Structured"], ["external", "External"], ["below", "Below the yellow line"]];

// holdingsTable is a portfolio's holdings table, read when drawn; show is
// the Show dropdown's first choice (all, a record, below). Its el, and
// show(v): the dropdown set to v.
export function holdingsTable(p, show) {
  let rows = null, total = 0, sbaCategoryMapped = false, want = show || "all";
  const body = h("div", { class: "tablebox" }, h("p", { class: "muted small", text: "Reading the holdings…" }));
  const sel = h("select", { "aria-label": "Show", id: "holdings-show-" + p.name, "data-holdings-show": p.name, onchange: () => { want = sel.value; draw(); } },
    SHOWS.map(([v, l]) => h("option", { value: v, text: l, selected: v === want })));
  const why = h("div", { class: "formula hidden", "data-below-formula": "" },
    "Below the yellow line: a CMBS, CLO or ABS tranche not rated AAA, AA or A (NAIC: designation 2 or worse); NR or a blank rating counts as below.");
  const draw = () => {
    why.classList.toggle("hidden", want !== "below");
    if (!rows) return;
    const shown = rows.filter((r) => want === "all" || (want === "below" ? r.below_line : r.record === want));
    const more = total > rows.length ? h("p", { class: "muted small", text: `The first ${rows.length.toLocaleString()} of ${total.toLocaleString()} holdings.` }) : null;
    fill(body, shown.length ? h("div", { class: "tablewrap" }, h("table", { class: "data holdingstable", "data-holdings-table": p.name },
      h("thead", {}, h("tr", {}, ["Asset", "Record", "Shape", "Rating", "Par", "Maturity", "Block", ...(sbaCategoryMapped ? ["SBA category"] : [])].map((t) => h("th", { text: t })))),
      h("tbody", {}, shown.map((r) => h("tr", { "data-asset": r.id, class: r.below_line ? "below" : null },
        h("td", {}, h("code", { text: r.id })),
        h("td", { text: (RECORD_WORDS[r.record] || r.record) + (r.structure ? " · " + r.structure.toUpperCase() : "") }),
        h("td", { "data-shape": "", text: r.record === "external" ? "—" : (SHAPE_WORDS[r.shape] || r.shape) + (r.schedule_file ? " · file" : "") }),
        h("td", {}, r.rating || "—", r.below_line ? h("span", { class: "tag warn small", title: "Below the yellow line", text: "below A" }) : null),
        h("td", { class: "num", text: money(r.par) }),
        h("td", { "data-maturity": "", text: r.maturity || "—" }),
        h("td", { "data-block": "" }, r.blocks?.length ? h("a", { href: "#/structure", text: r.blocks.join(", ") }) : h("a", { class: "muted", href: "#/structure", title: "Assign it on Structure", text: "none" })),
        sbaCategoryMapped ? h("td", { "data-sba-category": "", text: r.sba_category_text || r.sba_category || "Not categorized" }) : null))))) : h("p", { class: "muted small", text: rows.length ? "No holding of this kind." : "No holdings read." }), more);
  };
  api.holdingsTable(p.name).then((r) => {
    if (r.error) { fill(body, h("p", { class: "muted small", text: "The holdings table is not shown: " + r.error })); return; }
    rows = r.rows; total = r.total; sbaCategoryMapped = !!r.sba_category_mapped;
    draw();
  }, (e) => fill(body, h("p", { class: "errtext small", text: e.message })));
  const el = h("section", { class: "holdingsbox", id: "holdings-table-" + p.name, "data-portfolio": p.name },
    h("div", { class: "row" }, h("h3", { class: "grow", text: "Holdings at the valuation date" }), h("label", { class: "small" }, "Show ", sel)), why, body);
  return { el, show(v) { want = v; sel.value = v; draw(); el.scrollIntoView({ block: "start" }); } };
}

const PREVIEW_ROWS = 20;
const count = (n, one, many) => `${n.toLocaleString()} ${n === 1 ? one : many}`;

// portfolioRecords are what a portfolio's file can hold, as the layout
// wizard names them ([{record, name, help, role}]: the catalogs with a
// role), read once (again after a failed read).
let recordsRead = null;
export const portfolioRecords = () => (recordsRead ||= api.layoutCatalogs().then((r) => r.catalogs.filter((c) => c.role),
  (err) => { recordsRead = null; throw err; }));

// Built-in formats a legacy file reads through, by record.
const BUILTIN = { legacy_holdings: "builtin:legacy_holdings", legacy_external_cashflows: "builtin:legacy_external_cashflows" };

// heldText is a portfolio's holdings in words: "212 bonds, 14 external".
export function heldText(p) {
  if (!p.files.some((f) => f.role === "holdings")) return "no holdings yet";
  const parts = [];
  if (p.bonds) parts.push(count(p.bonds, "bond", "bonds"));
  if (p.mortgages) parts.push(count(p.mortgages, "mortgage loan", "mortgage loans"));
  if (p.structured) parts.push(`${p.structured.toLocaleString()} structured`);
  if (p.external) parts.push(`${p.external.toLocaleString()} external`);
  return parts.length ? parts.join(", ") : "no holdings read";
}

// preview is a button that shows a CSV's first rows in place.
function preview(path) {
  const box = h("div", { class: "filepreview" });
  const btn = button("Show the first rows", async () => {
    const r = await api.csv(path, PREVIEW_ROWS).catch((e) => ({ error: e.message }));
    fill(box, r.rows && r.rows.length ? csvTable(r.rows) : h("div", { class: "muted small", text: r.error || "The file is empty." }));
    btn.remove();
  }, "small link");
  return [btn, box];
}

// idCount is a cross-file problem: its count, and its IDs on "show the IDs".
function idCount(text, list) {
  if (!list || !list.count) return null;
  const ids = h("code", { class: "small hidden ids", text: list.ids.join(", ") + (list.count > list.ids.length ? `, … (${list.count - list.ids.length} more)` : "") });
  return h("li", {}, `${list.count.toLocaleString()} ${text} `, button("show the IDs", (e) => { ids.classList.remove("hidden"); e.target.remove(); }, "link small"), " ", ids);
}

// fileRow is one of a portfolio's files.
function fileRow(p, f, refresh) {
  const numbers = f.error ? h("div", { class: "errtext small", text: f.error })
    : h("div", { class: "small" },
      `${count(f.rows, "row", "rows")}, ${f.accepted.toLocaleString()} accepted, ${f.rejected.toLocaleString()} rejected`,
      f.role === "holdings" ? ` · par ${money(f.par)}, book ${money(f.book)}, market ${money(f.market)}`
        : ` · ${count(f.assets, "asset", "assets")}, ${f.scenarios ? count(f.scenarios, "scenario", "scenarios") : "one path for every scenario"}`);
  const fmt = f.layout && !f.layout.startsWith("builtin:")
    ? h("a", { href: "#/assets/formats/edit?layout=" + encodeURIComponent(f.layout) + "&back=" + encodeURIComponent("#/assets/holdings?portfolio=" + encodeURIComponent(p.name)), title: f.layout, text: basename(f.layout) })
    : h("span", { class: "muted", text: f.layout ? "built in" : "no format" });
  return h("div", { class: "assetfile", "data-file": f.file, "data-role": f.role },
    h("div", { class: "row" },
      h("code", { class: "grow", title: f.file, text: basename(f.file) }),
      h("span", { class: "tag", "data-record": f.record, text: f.kind || f.record || "unknown" }),
      h("span", { class: "small" }, "format ", fmt)),
    numbers,
    f.warnings && f.warnings.length ? h("div", { class: "banner warn small" }, h("ul", {}, f.warnings.map((w) => h("li", { text: w })))) : null,
    // The rejected rows' reasons: plain text while a run skips them (the
    // card's one note names them when a run stops at them).
    f.rejects && f.rejects.length && !p.rows_note ? h("div", { class: "muted small", "data-rejects": f.file, text: "Rejected: " + f.rejects.join("; ") }) : null,
    h("div", { class: "row acts" },
      f.exists ? preview(f.file) : null,
      f.exists ? button("Show in folder", () => api.reveal(f.file), "small") : null,
      button("Replace…", () => replaceFile(p, f, refresh), "small", { "data-replace": f.file }),
      whileRunning(button("Remove", async () => { if (await removeAssetFile(p.name, f.file)) refresh(); }, "small", { "data-remove-file": f.file }))));
}

// holdingsCard is a portfolio's files, its cross-file problems and Add a
// file….
export function holdingsCard(p, refresh, opts) {
  const pr = p.problems;
  const problems = [idCount("external holdings have no cash flows", pr.no_flows), idCount("cash flow assets have no holding", pr.no_holding),
    idCount("assets' flows are more than 0.01% from the holding's par", pr.par_missing), idCount("asset IDs are in two holdings files", pr.duplicates)].filter(Boolean);
  // Red only for a file that cannot be found or read; the rest quiet.
  const lostFile = (e) => /cannot be (found|read)/.test(e);
  const loadNote = (make, errs) => (errs.length ? make(h("strong", { text: "As a run reads it, it does not load:" }), h("ul", {}, errs.map((e) => h("li", { text: e })))) : null);
  const errors = [loadNote(fileNote, p.errors.filter(lostFile)), loadNote((...c) => note("warn", ...c), p.errors.filter((e) => !lostFile(e)))];
  return h("section", { class: "card holdingscard", id: (opts && opts.id) || "holdings-" + p.name, "data-portfolio": p.name },
    h("header", { class: "row" }, h("h2", { class: "grow" }, opts && opts.title ? opts.title : h("a", { href: "#/portfolio/" + encodeURIComponent(p.name), text: p.name })),
      p.complete ? h("span", { class: "muted small", text: `${heldText(p)} · par ${money(p.par)}, book ${money(p.book)}` }) : h("span", { class: "tag warn", text: p.incomplete })),
    problems.length ? h("div", { class: "banner warn problems" }, h("strong", { text: "These files do not agree:" }), h("ul", {}, problems)) : null,
    errors,
    p.files.length ? h("div", { class: "stack files" }, nested(p.files).map((f) => { const r = fileRow(p, f, refresh); if (f.under) r.classList.add("sub"); return r; }))
      : h("p", { class: "muted", text: "No holdings yet: add the file its assets are read from." }),
    addButtons(p, refresh),
    opts && opts.table ? opts.table.el : null);
}

// nested are a portfolio's files, each schedule, call schedule and
// penalties file right after the holdings file it is read beside.
function nested(files) {
  const out = [];
  for (const f of files.filter((x) => !x.under || !files.some((y) => y.file === x.under))) {
    out.push(f, ...files.filter((x) => x.under && x.under === f.file));
  }
  return out;
}

// addButtons are a card's "Add" buttons, one per record a portfolio's file
// can hold.
function addButtons(p, refresh) {
  const row = h("div", { class: "row addfiles" }, h("span", { class: "muted small", text: "Add" }));
  portfolioRecords().then((recs) => row.append(...recs.map((r, i) => button(r.name + "…", () => addFile(p, refresh, r.record), !p.files.length && i === 0 ? "primary small" : "small",
    { "data-add": p.name, "data-add-record": r.record, title: r.help }))));
  return row;
}

// formatChoice asks for a format whose record fits a file: the saved ones
// (those reading the file's header first), the built-in legacy one, or New
// format…; resolves to a layout path, a built-in name, "new" or undefined.
async function formatChoice(file, rec) {
  const [r, head] = await Promise.all([api.assetLayouts(), api.csv(file, 1).catch(() => null)]);
  const header = new Set(((head && head.rows && head.rows[0]) || []).map((c) => String(c).trim().toLowerCase()));
  const reads = (l) => l.fields.filter((f) => header.has(String(f.source).trim().toLowerCase())).length;
  const fit = r.layouts.filter((l) => l.record === rec.record && !l.error).map((l) => ({ l, n: reads(l) })).sort((a, b) => b.n - a.n);
  let pick = fit.length ? fit[0].l.path : "new";
  const opts = [...fit.map(({ l, n }) => ({ value: l.path, label: `${l.name || l.file}${n ? ` (reads ${n} of its columns)` : ""}` })),
    ...(rec.role === "holdings" ? [{ value: BUILTIN.legacy_holdings, label: "Built in: Actuarigo's own column names" }] : [{ value: BUILTIN.legacy_external_cashflows, label: "Built in: Actuarigo's own column names" }]),
    { value: "new", label: "New file format…" }];
  const sel = h("select", { "aria-label": "Format", id: "add-format", onchange: () => (pick = sel.value) }, opts.map((o) => h("option", { value: o.value, text: o.label, selected: o.value === pick })));
  const ok = await modal({ title: "Its format", body: h("div", { class: "stack" },
    h("p", { text: `How ${basename(file)}'s columns are read. A saved format that reads ${rec.name.toLowerCase()} files, or a new one set up from this file.` }), sel),
  actions: [{ label: "Cancel" }, { label: "Choose", primary: true, value: true }] });
  return ok ? pick : undefined;
}

// addFile: pick a file holding record (bond holdings when not given), its
// format; adds it to the portfolio, or opens the wizard for a new format
// with the record set.
export async function addFile(p, refresh, record) {
  const recs = await portfolioRecords();
  const rec = recs.find((r) => r.record === record) || recs[0];
  const file = await pickFile({ title: `${rec.name} for ${p.name}` });
  if (!file) return;
  const layout = await formatChoice(file, rec);
  if (!layout) return;
  if (layout === "new") {
    const back = "#/assets/holdings?add=" + encodeURIComponent(p.name) + "&file=" + encodeURIComponent(file);
    location.hash = "#/assets/formats/new?record=" + rec.record + "&sample=" + encodeURIComponent(file) + "&back=" + encodeURIComponent(back);
    return;
  }
  await addWith(p.name, file, layout, refresh);
}

// addWith adds a file through a format.
async function addWith(name, file, layout, refresh) {
  const r = await api.changePortfolios({ action: "add_file", name, file, layout });
  if (!r.ok) { shell.banner("bad", `${basename(file)} was not added:`, r.errors); return; }
  shell.changed();
  toast(`Added ${basename(file)} to ${name}`);
  refresh();
}

// replaceFile reads another file in a file's place, through its format.
async function replaceFile(p, f, refresh) {
  const file = await pickFile({ start: f.file, title: `In place of ${basename(f.file)}` });
  if (!file || file === f.file) return;
  const r = await api.changePortfolios({ action: "replace_file", name: p.name, old: f.file, file, layout: f.layout });
  if (!r.ok) { shell.banner("bad", `${basename(file)} was not read in its place:`, r.errors); return; }
  shell.changed();
  toast(`${p.name} reads ${basename(file)}`);
  refresh();
}

// The menu item says how many portfolios' files do not agree or load.
pages.register("assets/holdings", async ({ shown }) => {
  const main = shell.main();
  shell.setCrumbs([]);
  const q = new URLSearchParams(location.hash.split("?")[1] || "");
  // Back from the wizard's New format…: add the file through it.
  if (q.get("add") && q.get("file") && q.get("layout")) {
    // Its address goes first: Back to it, or a reload, would add it again.
    history.replaceState(null, "", "#/assets/holdings?portfolio=" + encodeURIComponent(q.get("add")));
    const r = await api.changePortfolios({ action: "add_file", name: q.get("add"), file: q.get("file"), layout: q.get("layout") });
    if (r.ok) { shell.changed(); toast(`Added ${basename(q.get("file"))} to ${q.get("add")}`); }
    else if (shown()) shell.banner("bad", `${basename(q.get("file"))} was not added:`, r.errors);
    if (!shown()) return;
  }
  const draw = async () => {
    fill(main, h("p", { class: "muted", text: "Reading the holdings…" }));
    const [list] = await Promise.all([api.portfolios(), portfolioRecords()]);
    if (!shown()) return;
    const want = new URLSearchParams(location.hash.split("?")[1] || "").get("portfolio") || "";
    const intro = h("p", { class: "muted small", id: "holdings-note" }, "Holdings files are the assets held at the valuation date. What a projection buys later is a reinvestment strategy's (",
      h("a", { href: "#/assets/strategies", text: "Reinvestment strategies" }), ").");
    if (!list.portfolios.length) {
      fill(main, h("h1", { text: "Holdings files" }), incomeNote(list), intro, h("p", { class: "muted" }, "No asset portfolios yet: ", h("a", { href: "#/assets/portfolios", text: "Portfolios and assumptions" }), " adds one."));
      return;
    }
    // Many portfolios: one at a time, chosen at the top.
    const many = list.portfolios.length > 4;
    let chosen = many ? (list.portfolios.find((p) => p.name === want) || list.portfolios[0]).name : "";
    const cards = h("div", { class: "stack" });
    const note = h("div");
    const show = new URLSearchParams(location.hash.split("?")[1] || "").get("show") || "";
    const tables = {};
    const drawCards = () => {
      const ps = list.portfolios.filter((p) => !many || p.name === chosen);
      for (const p of ps) tables[p.name] = holdingsTable(p, p.name === want ? show : "");
      fill(cards, ps.map((p) => holdingsCard(p, draw, { table: tables[p.name] })));
      fill(note, pageNote(list, ps, (p) => tables[p.name] && tables[p.name].show("below")));
    };
    const chooser = many ? h("select", { "aria-label": "Portfolio", id: "portfolio-chooser", onchange: (e) => { chosen = e.target.value; drawCards(); } },
      list.portfolios.map((p) => h("option", { value: p.name, text: p.name, selected: p.name === chosen }))) : null;
    fill(main, h("h1", { text: "Holdings files" }), note, intro, chooser ? h("label", { class: "row" }, "Portfolio ", chooser) : null, cards);
    drawCards();
    const target = want && !many && document.getElementById("holdings-" + want);
    if (target) { target.classList.add("target"); target.scrollIntoView({ block: "start" }); }
  };
  await draw();
});
