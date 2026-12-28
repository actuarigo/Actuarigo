// pages/results.js: a run's outputs: the summaries first (the run's
// aggregate, scenario and sensitivity summaries, ALM metrics, load reports,
// reconciliation), then the whole run's files, then the files by line,
// scenario and sensitivity (anything else under Other); a CSV shows its
// first rows, a workbook (.xlsx) a card that opens it in the spreadsheet
// app; "Open folder" shows it in the file manager. The company's
// statements workbook leads the summaries. The route's ?file=<name> shows
// that file first (the run's own, else the first under a folder), and
// &deal=<name> only that deal's rows (a product's Open the deal's results,
// on reinsurance_deals.csv).

import { api } from "../api.js";
import { h, button, csvTable, fill, basename, whenText } from "../ui.js";
import { relTo } from "../picker.js";
import { pages, shell } from "../shell.js";
import { model } from "../model.js";

// WORKBOOK is the statements workbook a run writes beside its statements.
const WORKBOOK = "financial_statements.xlsx";
const SUMMARIES = ["aggregate_summary.csv", "scenario_summary.csv", "sensitivity_summary.csv", "alm_metrics.csv", "load_report.csv", "opening_reconciliation.csv", "rejected_records.csv"];

// writtenText is when a run folder was written, in the reader's locale.
export const writtenText = whenText;

// #/outputs/latest: the current projection's output folder (or, with
// none, the folder the last run wrote); #/outputs/run/<dir>: that folder.
// Another projection's run folder inside it (output/p2) is left out.
pages.register("outputs/latest", () => results(""));
pages.register("outputs/run", ({ args }) => results(args[0]));

async function results(folder) {
  const shown = shell.opened();
  const main = shell.main();
  const q = new URLSearchParams(location.hash.split("?")[1] || "");
  const want = q.get("file") || "", deal = q.get("deal") || "";
  const noDeal = () => fill(main, h("h1", { text: "Latest run" }), h("p", { class: "muted", id: "deal-no-run" }, "Run the projection to see this deal's results. ", h("a", { href: "#/projection", text: "Open the projection" })));
  let dir = folder;
  if (!dir) dir = (await api.runs().catch(() => ({}))).latest || "";
  if (!dir) {
    const st = await api.runStatus(0).catch(() => null);
    dir = (st && st.out) || "";
  }
  if (!shown()) return;
  shell.setCrumbs([], dir ? basename(dir) : "");
  const noRun = () => fill(main, h("p", { class: "muted" }, "No run yet. ", h("a", { href: "#/projection", text: "Open the projection" })));
  if (!dir) { if (deal) noDeal(); else noRun(); return; }
  const [out, runs, m] = await Promise.all([api.outputs(dir).catch(() => null), api.runs(dir).catch(() => null), model(true).catch(() => null)]);
  if (!shown()) return;
  if (!out || !out.files.length) {
    if (deal) noDeal();
    else if (!folder) noRun();
    else fill(main, h("p", { class: "muted", text: "No outputs in " + dir + " yet: run the model first." }));
    return;
  }
  const row = runs && runs.runs.find((r) => r.dir === runs.dir);
  const nested = (runs ? runs.runs : []).filter((r) => relTo(runs.dir, r.dir) !== r.dir).map((r) => relTo(runs.dir, r.dir) + "/");
  out.files = out.files.filter((f) => !nested.some((n) => f.path.startsWith(n)));
  const wanted = want ? out.files.find((f) => f.path === want) || out.files.find((f) => f.path.endsWith("/" + want)) : null;
  if (deal && !wanted) { noDeal(); return; }
  const preview = h("div");
  const earlierTime = (f) => f.earlier ? h("time", { class: "muted small", dateTime: f.written,
    text: "Earlier run · " + whenText(f.written, true) }) : null;
  const show = async (f, filter) => {
    const rel = f.path;
    if (/\.xlsx$/i.test(rel)) {
      // A workbook never shows as text: it opens in the spreadsheet app.
      const path = dir + "/" + rel;
      const msg = h("p", { class: "muted small", text: "Opens in the spreadsheet app." });
      const open = () => api.open(path).then(() => fill(msg, "Opened in the spreadsheet app."), (e) => {
        msg.className = "banner bad";
        fill(msg, (e && e.message) || "The file could not be opened: use Show in folder.");
      });
      fill(preview, h("div", { class: "card workbook" }, h("header", { class: "row" }, h("h2", { class: "grow", text: rel }),
        earlierTime(f), button("Open", open, "small primary"), button("Show in folder", () => api.reveal(path), "small")), msg));
      preview.scrollIntoView({ behavior: "smooth", block: "start" });
      return;
    }
    fill(preview, h("p", { class: "muted", text: "Reading " + rel + "…" }));
    if (!/\.csv$/i.test(rel)) {
      const r = await api.file(dir + "/" + rel).catch(() => null);
      fill(preview, h("div", { class: "card" }, h("h2", { text: rel }), earlierTime(f), h("pre", { class: "preview", text: r ? r.content : "cannot be read" })));
      return;
    }
    const r = await api.csv(dir + "/" + rel, 200, filter ? "deal" : "", filter || "").catch(() => null);
    fill(preview, h("div", { class: "card", "data-file": rel, "data-filter": filter || "" }, h("header", { class: "row" }, h("h2", { class: "grow", text: rel }),
      earlierTime(f), filter ? h("span", { class: "tag", id: "file-filter", text: "deal: " + filter }) : null, button("Show in folder", () => api.reveal(dir + "/" + rel), "small")),
      r && r.rows.length > (filter ? 1 : 0) ? csvTable(r.rows) : h("p", { class: "muted", text: filter ? "No rows for " + filter + "." : "Empty." }), r && r.note ? h("p", { class: "muted small", text: r.note }) : r && r.more ? h("p", { class: "muted small", text: "The first 200 rows." }) : null));
    preview.scrollIntoView({ behavior: "smooth", block: "start" });
  };
  const link = (f, label) => h("a", { href: "#", onclick: (e) => { e.preventDefault(); show(f); } }, label || f.path, h("span", { class: "faint", text: `  ${(f.size / 1024).toFixed(1)} KB` }), f.earlier ? [" · ", earlierTime(f)] : null);
  const top = out.files.filter((f) => !f.path.includes("/"));
  const workbook = top.find((f) => f.path === WORKBOOK);
  const summaries = SUMMARIES.flatMap((n) => out.files.filter((f) => f.path === n || f.path.endsWith("/" + n) && n !== "aggregate_summary.csv"));

  // Each file below the top goes to its first folder's block; a
  // sensitivity's block is its folder under sensitivities/.
  const folders = {};
  for (const f of out.files) {
    if (!f.path.includes("/")) continue;
    const parts = f.path.split("/");
    const key = parts[0] === "sensitivities" && parts.length > 2 ? "sensitivities/" + parts[1] : parts[0];
    (folders[key] = folders[key] || []).push(f);
  }
  const lineOf = Object.fromEntries((m ? m.lines : []).map((l, i) => [l.name, { ...l, i }]));
  const lines = [], scenarios = [], sensitivities = [], other = [];
  for (const key of Object.keys(folders)) {
    const sc = /^scenario_(\d+)$/.exec(key);
    if (sc) scenarios.push({ key, n: +sc[1] });
    else if (key.startsWith("sensitivities/")) sensitivities.push({ key, name: key.slice("sensitivities/".length) });
    else if (lineOf[key] || folders[key].some((f) => f.path === key + "/aggregate_summary.csv")) lines.push({ key, line: lineOf[key] });
    else other.push({ key });
  }
  lines.sort((a, b) => (a.line ? a.line.i : 1e9) - (b.line ? b.line.i : 1e9) || a.key.localeCompare(b.key));
  scenarios.sort((a, b) => a.n - b.n);
  sensitivities.sort((a, b) => a.name.localeCompare(b.name));
  other.sort((a, b) => a.key.localeCompare(b.key));

  // In scenario mode, the company summaries live in the scenario folders
  // rather than at the top. Keep their ordinary folder links too.
  const scenarioMode = !row?.incomplete && top.some((f) => f.path === "scenario_summary.csv" && !f.earlier);
  const scenarioAggregates = scenarioMode ? scenarios.flatMap(({ key }) =>
    folders[key].filter((f) => f.path === key + "/aggregate_summary.csv" && !f.earlier)) : [];
  const summaryLinks = [...scenarioAggregates, ...summaries];
  const orderedSummaries = [...summaryLinks.filter((f) => !f.earlier), ...summaryLinks.filter((f) => f.earlier)];

  const block = (key, ...title) => h("details", { class: "card" }, h("summary", {}, ...title, h("span", { class: "muted small", text: ` ${folders[key].length} files` })),
    h("div", { class: "outlist" }, folders[key].map((f) => link(f))));
  const group = (name, items, draw) => items.length ? h("section", { class: "outgroup" }, h("h2", { text: name }), items.map(draw)) : null;
  const written = row && writtenText(row.written);
  fill(main,
    h("header", { class: "row" }, h("h1", { class: "grow", text: folder ? basename(dir) : "Latest run" }), button("Open folder", () => api.reveal(dir), "small")),
    h("p", { class: "muted small" }, written ? "Written " + written + " · " : "", dir),
    // The build that made the run and when, in the server's words (CL2a).
    row && row.ran_with ? h("p", { class: "muted small", id: "outputs-ran-with", text: row.ran_with }) : null,
    row && row.incomplete ? h("div", { class: "banner warn", role: "status", text: `This run did not finish (${row.incomplete}): the files here are a mix of this run's and earlier ones.` }) : null,
    h("section", { class: "card section" }, h("header", {}, h("h2", { text: "Summaries" })),
      h("div", { class: "outlist" }, workbook ? link(workbook, "Financial statements (Excel)") : null, orderedSummaries.map((f) => link(f)))),
    h("section", { class: "card section" }, h("header", {}, h("h2", { text: "The whole run" })),
      h("div", { class: "outlist" }, top.filter((f) => !SUMMARIES.includes(f.path) && f !== workbook).map((f) => link(f)))),
    group("Products", lines, (l) => block(l.key, h("strong", { text: l.key }), l.line && l.line.product ? h("span", { class: "tag gray", text: m.productLabel(l.line.product) }) : null)),
    group("Scenarios", scenarios, (s) => block(s.key, h("strong", { text: "Scenario " + s.n }))),
    group("Sensitivities", sensitivities, (s) => block(s.key, h("strong", { text: s.name }))),
    group("Other", other, (o) => block(o.key, h("strong", { text: o.key }))),
    preview);
  const first = wanted || orderedSummaries.find((f) => !f.earlier) || top.find((f) => f !== workbook && !f.earlier);
  if (first) show(first, wanted ? deal : "");
}
