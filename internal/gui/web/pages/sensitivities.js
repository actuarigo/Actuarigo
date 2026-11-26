// pages/sensitivities.js: All sensitivities (SN3b §2): a kit list row per
// sensitivity, its changes in a few words and its kind in the server's
// words (GET /api/sensitivities/changes; nothing read or described in the
// browser), opening its page (senspage.js), its ⋯ Duplicate, Rename and
// Remove; the filter by kind; the declared stresses' groups above. New
// sensitivity is its own page (newsensitivity.js); a line's file opens on
// the product page in sensitivity mode (sensproduct.js); an asset
// stress's file in the asset form (#/sensitivities/portfolio/…,
// #/sensitivities/strategy/…, #/sensitivities/assets/…, below).

import { api } from "../api.js";
import { h, button, basename, dirname, resolvePath, segmented } from "../ui.js";
import { pages, shell, addRedirect, reroute } from "../shell.js";
import { model } from "../model.js";
import { listRows, TABLE_SUB } from "../kit.js";
import { openDocument, openTablePage } from "./doc.js";
import { attrReading } from "../widgets.js";
import { requiredStressGroups } from "./reporting_stresses.js";
import { sensActions, sensPageHref, unreadNote } from "./senspage.js";

// sensFile is the run's sensitivities file (sensitivities.yaml next to the
// run file when it names none).
export async function sensFile(st) {
  const run = await api.doc("run", st.run_file);
  const rel = run.values.sensitivities;
  return { run, path: rel ? resolvePath(dirname(st.run_file), rel) : dirname(st.run_file) + "/sensitivities.yaml" };
}

const filterKey = "actuarigo.sensFilter";
const getFilter = () => { try { return localStorage.getItem(filterKey) || "all"; } catch (e) { return "all"; } };
const setFilter = (v) => { try { localStorage.setItem(filterKey, v); } catch (e) { /* not kept */ } };

// The kinds of thing a sensitivity can change, in the filter's order (the
// server's: a row's kinds).
const KINDS = [{ id: "liability", label: "Liability" }, { id: "asset", label: "Asset" }];

// list draws the run's sensitivities: a kit list row each, in the file's
// order (the run's), its changes in a few words and its kind (the
// server's: GET /api/sensitivities/changes, one request), opening its
// page (senspage.js); its ⋯ Duplicate, Rename, Remove. The filter by
// kind, kept per viewer, with two kinds. The declared stresses' groups
// above (reporting_stresses.js).
async function list() {
  // The frame first, before anything is read: a route left while this
  // one reads finds it to take down (and this one then draws nothing).
  const frame = shell.frame({ crumbs: [{ label: "Sensitivities" }, { label: "All sensitivities" }], title: "Sensitivities" });
  shell.main().replaceChildren(frame.el);
  shell.setActions([button("New sensitivity…", () => { location.hash = "#/sensitivities/new"; }, "primary")]);
  frame.menu([{ label: "Open the help page", run: () => { location.hash = "#/help/operators"; } }]);
  const m = await model();
  const { path } = await sensFile(m.st);
  const [v, required] = await Promise.all([api.sensitivityChanges(path).catch(() => null), requiredStressGroups(m)]);
  if (!frame.el.isConnected) return;
  if (v && v.file_error) {
    frame.notes.append(unreadNote(v.file_error));
    frame.body.append(...[required].filter(Boolean));
    return;
  }
  const items = (v && v.sensitivities) || [];
  if (!items.length) {
    frame.body.append(...[required, h("p", { class: "muted", id: "sens-empty", text: "No sensitivities yet." })].filter(Boolean));
    return;
  }
  // After a row's Rename or Remove the list is drawn again; a Duplicate
  // opens the copy's page.
  const after = (act, n) => { if (act === "duplicate") location.hash = sensPageHref(n); else reroute(); };
  const rows = listRows({ name: "sensitivities", items: items.map((x) => ({ name: x.name, line: x.summary, state: x.kind, href: sensPageHref(x.name), menu: sensActions(path, x.name, "", after) })) });
  const els = [...rows.querySelectorAll("[data-item]")];
  els.forEach((el, i) => {
    el.dataset.kinds = (items[i].kinds || []).join(" ");
    el.id = "sens-" + items[i].name;
    el.querySelector(".val").classList.add("muted");
    // A file it names that cannot be found: the one red.
    if (items[i].missing) {
      el.dataset.fileError = "";
      el.querySelector(".lbl small").classList.add("errtext");
    }
  });
  // The filter: All and each kind some sensitivity has, with counts; one
  // at a time, kept per viewer; not drawn with fewer than two kinds.
  const counts = Object.fromEntries(KINDS.map((k) => [k.id, items.filter((x) => (x.kinds || []).includes(k.id)).length]));
  const shown = KINDS.filter((k) => counts[k.id] > 0);
  let current = getFilter();
  if ((current !== "all" && !(counts[current] > 0)) || shown.length < 2) current = "all";
  const apply = () => els.forEach((el, i) => el.classList.toggle("hidden", current !== "all" && !(items[i].kinds || []).includes(current)));
  const chips = shown.length < 2 ? null : segmented("Show", [{ id: "all", label: "All" }, ...shown].map((k) => ({ value: k.id, label: `${k.label} ${k.id === "all" ? items.length : counts[k.id]}`, attrs: { "data-kind": k.id } })),
    current, (id) => { current = id; setFilter(id); apply(); }, { class: "sensfilter" });
  apply();
  frame.body.append(...[h("p", { class: "muted", id: "sens-intro", text: "Each reruns the model with one thing changed against the base." }),
    required, chips, h("section", { class: "kgroup", "data-group": "Sensitivities" }, rows)].filter(Boolean));
}

// #/sensitivities/all: the list. Its old ?show=<name> and Home's old
// ?s=sens-<name> open the sensitivity's page.
addRedirect((path) => {
  if (path !== "sensitivities/all") return null;
  const q = new URLSearchParams(location.hash.split("?")[1] || "");
  const n = q.get("show") || (/^sens-/.test(q.get("s") || "") ? q.get("s").slice(5) : "");
  return n ? sensPageHref(n).slice(2) : null;
});
pages.register("sensitivities/all", async () => list());

// sensInforce is what a sensitivity's fields read of the in-force files
// (SN2a §4.3, §4.4): one product, its line's summary (line named by the
// route, else the one line of the product); every product, the lines'
// summaries merged (everySummary). Picking a column reads it through an
// attribute the format already declares: a sensitivity never writes a
// file the base reads (P9), so it declares none.
export async function sensInforce(m, all, product, named) {
  const lines = (m.lines || []).filter((l) => (all ? product.includes(l.product) : l.product === product) && !l.new_sales_of);
  const ls = all ? lines : named ? lines.filter((l) => l.name === named) : lines.length === 1 ? lines : [];
  const ss = await Promise.all(ls.map((l) => api.summary({ line: l.name }).catch(() => null)));
  const summary = all ? everySummary(ls, ss) : ss[0] && !ss[0].error ? ss[0] : null;
  if (!summary) return { summary: null, line: "", inforce: null };
  return { summary, line: all ? "" : ls[0].name, inforce: readOnlyInforce(summary) };
}

// readOnlyInforce is a sensitivity page's link to the files' columns
// (P9): a column is read through an attribute the format already
// declares; one no attribute reads yet is offered greyed, saying so
// (inforceColumns: unread), never offered and refused. (An asset stress's
// too, over its classes' holdings files: sensasset.js.)
export function readOnlyInforce(summary) {
  const readAs = (header) => attrReading(summary, header) || ((summary.attr_names || []).includes(header) ? header : "");
  summary.unread = Object.fromEntries((summary.columns || []).filter((c) => !readAs(c)).map((c) => [c, true]));
  return { readColumn: async (header) => readAs(header) || undefined };
}

// everySummary merges the lines' in-force summaries for an every-product
// page: every column of any file (one some file lacks names it,
// missing_in), the attributes reading the same header in every format,
// and each field to vary by with its values across the files, counted
// over them and per line (by_line, for the row's tooltip).
export function everySummary(ls, ss) {
  const ok = ss.map((s, i) => [ls[i].name, s]).filter(([, s]) => s && !s.error && Array.isArray(s.columns));
  if (!ok.length) return null;
  const columns = [], missing = {}, facts = {};
  for (const [, s] of ok) for (const c of s.columns) if (!columns.includes(c)) columns.push(c);
  for (const c of columns) {
    const lack = ok.filter(([, s]) => !s.columns.includes(c)).map(([n]) => n);
    if (lack.length) missing[c] = lack;
    facts[c] = ok.map(([, s]) => s.column_facts && s.column_facts[c]).find(Boolean);
  }
  const attr = {};
  for (const [a, col] of Object.entries(ok[0][1].attr_columns || {})) if (ok.every(([, s]) => (s.attr_columns || {})[a] === col)) attr[a] = col;
  const dims = {};
  for (const [n, s] of ok) for (const [d, dv] of Object.entries(s.dims || {})) {
    const x = (dims[d] ||= { values: [], counts: {}, by_line: {}, many: false, blanks: 0 });
    x.many = x.many || !!dv.many;
    for (const v of dv.values || []) if (!x.values.includes(v)) x.values.push(v);
    for (const [v, c] of Object.entries(dv.counts || {})) x.counts[v] = (x.counts[v] || 0) + c;
    x.by_line[n] = dv.counts || {};
    x.blanks += dv.blanks || 0;
  }
  for (const x of Object.values(dims)) { x.values.sort(); x.count = x.values.length; }
  const names = (s) => s.attr_names || [];
  return { columns, column_facts: facts, missing_in: missing, attr_columns: attr, attr_names: names(ok[0][1]).filter((a) => ok.every(([, s]) => names(s).includes(a))),
    unmapped: (ok[0][1].unmapped || []).filter((d) => ok.every(([, s]) => (s.unmapped || []).includes(d))),
    attr_numbers: [...new Set(ok.flatMap(([, s]) => s.attr_numbers || []))], dims, records: ok.reduce((t, [, s]) => t + (s.records || 0), 0), lines: ok.map(([n]) => n) };
}

// #/sensitivities/assets/<path>: an asset stress's copy of the asset file,
// in the asset form; Done and Back lead to the list.
// A field's table page (a spread table's, VP1b): <path>/table:<key>, read
// only while the table is the base's (a sensitivity's file).
pages.register("sensitivities/assets", async ({ args }) => {
  const href = (sub) => "#/sensitivities/assets/" + encodeURIComponent(args[0]) + (sub ? "/" + sub : "");
  if (args[1] && TABLE_SUB.test(args[1])) {
    return openTablePage({ kind: "assets", path: args[0], key: args[1].slice(6), href, name: basename(args[0]), sensitivity: true,
      crumbs: [{ label: basename(args[0]), href: href() }], back: { href: href(), label: "‹ Back to " + basename(args[0]) } });
  }
  return openDocument({ kind: "assets", path: args[0], name: basename(args[0]),
    crumbs: [{ label: basename(args[0]) }], tablePageHref: (key) => href("table:" + key),
    back: { href: "#/sensitivities/all", label: "Back to sensitivities" } });
});

// A portfolio stress (#/sensitivities/portfolio/…) and a strategy variant
// (#/sensitivities/strategy/…) open on the sensitivity's pages
// (sensasset.js, SN3a), the old routes redirected there.
