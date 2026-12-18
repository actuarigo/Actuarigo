// pages/inforce.js: Liabilities › In-force files: a card per in-force file
// the projection's lines read (a file two lines read is one card; read with
// two layouts, a card per layout): where it is, the layout it is read as,
// the lines using it, its records and rejected rows, its totals, what it
// holds (the varies-by dimensions' values), what each line's assumptions
// vary by that its format does not read, its first rows, and per line
// Use another file… (the line's inforce key, as the Run page's line dialog
// sets it; when no layout reads the file, Map its columns… opens the
// product's Policies › In-force file page on it, UI01_6a), Unassign (the
// line's inforce and inforce_layout cleared, the file kept: remove.js)
// and Edit format (the first line's In-force file page). Each line's rows used: every
// row, or its keep_records' rules with the rows they keep of the rows read
// (POST /api/inforce/keep-preview), a link to the product page's In-force
// file section. Lines with no in-force file are listed last (not the
// new-sales lines, which need none).

import { api } from "../api.js";
import { h, button, toast, basename, dirname, resolvePath, fill, pickFile, csvTable, modal } from "../ui.js";
import { pages, shell, reroute } from "../shell.js";
import { menus } from "../menus.js";
import { model, salesOnly } from "../model.js";
import { saveLines } from "./assumptions.js";
import { needsList } from "./layoutwizard.js";
import { unassignInforce, whileRunning } from "./remove.js";
import { noColumnNote, noColumnEntries } from "../inforcepage.js";

// TOTALS are the totals a card shows (and the product page's In-force
// file section), in order.
export const TOTALS = [["policies", "Policies"], ["face", "Face amount"], ["account_value", "Account value"], ["annual_premium", "Annualized premium"]];
const DIMS = [["sex", "sex"], ["plan", "plan"], ["uw_class", "class"], ["smoker", "smoker"], ["cohort", "cohort"]];
export const whole = (x) => Math.round(x).toLocaleString("en-US");

// files reads each line's summary and groups the lines by (file, layout),
// in line order; lines with no in-force file come back apart.
async function files(m) {
  const withFile = m.lines.filter((l) => l.inforce);
  const sums = await Promise.all(withFile.map((l) => api.summary({ line: l.name }).catch(() => null)));
  const groups = [];
  withFile.forEach((l, i) => {
    const s = sums[i];
    const inforce = (s && s.inforce) || resolvePath(m.dir, l.inforce);
    const layout = (s && s.layout) || resolvePath(m.dir, l.inforce_layout || "");
    let g = groups.find((x) => x.inforce === inforce && x.layout === layout);
    if (!g) groups.push((g = { inforce, layout, summary: s, lines: [], needs: [] }));
    g.lines.push(l);
    if (s && s.missing && s.missing.length) g.needs.push({ line: l.name, missing: s.missing });
  });
  for (const g of groups) {
    g.twin = groups.some((x) => x !== g && x.inforce === g.inforce);
    g.first = groups.find((x) => x.inforce === g.inforce) === g;
  }
  return { groups, none: m.lines.filter((l) => !l.inforce && !salesOnly(l)) }; // a new-sales line has none, and needs none
}

const unreadable = (g) => !g.summary || !!g.summary.error;

menus.status("liabilities/inforce", async () => {
  const m = await model(true);
  const { groups } = await files(m);
  const files1 = (n, what) => `${n} ${n === 1 ? "file" : "files"} ${what}`;
  const rejected = groups.filter((g) => g.summary && !g.summary.error && g.summary.rejected > 0).length;
  const bad = groups.filter(unreadable).length;
  const tags = [];
  if (rejected) tags.push({ text: files1(rejected, "with rejected rows"), kind: "warn" });
  if (bad) tags.push({ text: files1(bad, "cannot be read"), kind: "warn" });
  return { tags, attention: [rejected ? files1(rejected, "with rejected rows") : "", bad ? files1(bad, "cannot be read") : ""].filter(Boolean).join(", ") };
});


// reads reports whether a layout reads a file for a product: it loads and
// accepts at least one record (the wizard's preview, the engine's reader).
async function reads(layoutPath, file, product) {
  const st = await api.layoutOpen(layoutPath).catch(() => null);
  if (!st || !st.layout) return false;
  const p = await api.layoutPreview({ path: file, product, layout: st.layout }).catch(() => null);
  return !!p && !p.errors.length && p.accepted > 0;
}

// chooseInforce sets a line's in-force file (the line's inforce key): Use
// another file… and Choose a file… here. A line that has a format keeps
// it, whatever the file holds (owner's decision, 2026-12-15): only which
// file is read changes, and an input whose column the file lacks reads
// blank, named in the card's one quiet note. Rebuilding the format from
// the file's headings is the format wizard's, never a file choice's. A
// line with no format yet is offered the layouts that read the file, or
// Map its columns…, which opens its In-force file page on the file.
export async function chooseInforce(m, line, start) {
  const p = await pickFile({ start: start || m.dir + "/", title: "In-force file for " + line.name });
  if (!p) return;
  const set = async (patch) => {
    const lines = m.lines.map((l) => (l.name === line.name ? { ...l, inforce: relTo(m.dir, p), ...patch } : l));
    return saveLines(m, lines);
  };
  if (line.inforce_layout) {
    if (await set({})) { toast(`${line.name} reads ${basename(p)}`); reroute(); }
    return;
  }
  const all = (await api.layouts().catch(() => ({ layouts: [] }))).layouts.filter((l) => !l.error);
  const ok = [];
  for (const l of all) if (await reads(l.path, p, line.product)) ok.push(l);
  let pick = ok.length ? ok[0].path : "";
  const body = h("div", { class: "stack" },
    h("p", { text: `${line.name} has no file format yet.` }),
    ok.length ? h("div", {}, h("p", { class: "small", text: "These formats read it:" }), ok.map((l) => h("label", { class: "row small" },
      h("input", { type: "radio", name: "fmt", checked: l.path === pick, onchange: () => (pick = l.path) }), l.name || basename(l.path))))
      : h("p", { class: "muted small", text: "No file format reads it: map its columns on the product's In-force file page." }));
  const how = await modal({ title: "How is " + basename(p) + " written?", body,
    actions: [{ label: "Cancel" }, ok.length ? { label: "Use the chosen format", value: "use" } : null, { label: "Map its columns…", primary: true, value: "new" }].filter(Boolean) });
  if (how === "use") {
    if (await set({ inforce_layout: relTo(m.dir, pick) })) { toast(`${line.name} reads ${basename(p)}`); reroute(); }
  } else if (how === "new") {
    // The file is the line's with no format: its In-force file page
    // maps its columns (its identity fields matched by header first).
    if (await set({ inforce_layout: undefined })) location.hash = "#/product/" + encodeURIComponent(line.name) + "/policies/inforce";
  }
}

const relTo = (dir, p) => (p && p.startsWith(dir + "/") ? p.slice(dir.length + 1) : p);

// editFormat is the card's first line's In-force file page, where its
// format is mapped.
const editFormat = (g) => "#/product/" + encodeURIComponent(g.lines[0].name) + "/policies/inforce";

function holds(s) {
  const tags = [];
  if (s.issue_age) tags.push(h("span", { class: "tag gray", "data-dim": "issue_age", text: s.issue_age[0] === s.issue_age[1] ? `issue age ${s.issue_age[0]}` : `issue age ${s.issue_age[0]}–${s.issue_age[1]}` }));
  for (const [k, label] of DIMS) {
    const d = s.dims && s.dims[k];
    if (!d || (!d.many && !d.values.length)) continue;
    tags.push(h("span", { class: "tag gray", "data-dim": k, text: d.many ? `${label}: 50+ values` : `${label}: ${d.values.map((v) => v.replace(/_/g, " ")).join(", ")}` }));
  }
  return tags.length ? tags : [h("span", { class: "muted small", text: "—" })];
}

// rowsUsed is a card's line's rows used: "every row", or "2 rules: 11,824
// of 14,681 rows" once the preview has counted them.
function rowsUsed(l) {
  const rules = l.keep_records || [];
  const link = h("a", { href: "#/product/" + encodeURIComponent(l.name) + "/policies/filter", "data-rows-used": l.name,
    text: rules.length ? `${rules.length} ${rules.length === 1 ? "rule" : "rules"}` : "every row" });
  if (rules.length) {
    api.keepPreview({ line: l.name, keep_records: rules }).then((r) => {
      if (!r.error) link.textContent = `${rules.length} ${rules.length === 1 ? "rule" : "rules"}: ${r.kept.toLocaleString("en-US")} of ${r.read.toLocaleString("en-US")} rows`;
    }).catch(() => {});
  }
  return h("div", { class: "small" }, h("span", { class: "muted", text: (l.name + ": ") }), link);
}

function card(m, g, layoutNames, labelOf = (n) => n) {
  const s = g.summary;
  const layoutName = layoutNames[g.layout] || basename(g.layout || "") || "no file format";
  const fact = (label, ...value) => [h("dt", { text: label }), h("dd", {}, ...value)];
  const preview = h("div");
  const showRows = button("Show the first rows", async () => {
    if (preview.childNodes.length) { fill(preview); showRows.textContent = "Show the first rows"; return; }
    const r = await api.csv(g.inforce, 20).catch((e) => ({ error: e.message }));
    fill(preview, r.rows && r.rows.length ? csvTable(r.rows) : h("div", { class: "muted small", text: r.error || "The file is empty." }));
    showRows.textContent = "Hide the rows";
  }, "small");
  let records;
  if (!s) records = [h("span", { class: "tag warn", text: "cannot be read" })];
  else if (s.error) records = [h("span", { class: "tag warn", text: "cannot be read" }), " ", h("span", { class: "small", text: s.error })];
  else records = [h("span", { class: "num", "data-records": "", text: s.records.toLocaleString("en-US") }), s.truncated ? h("span", { class: "muted small", text: " (the first records only)" }) : null,
    s.rejected ? [" ", h("span", { class: "tag warn", text: `${s.rejected.toLocaleString("en-US")} rejected` }), s.first_reject ? h("div", { class: "small muted", text: "First: " + s.first_reject }) : null] : null];
  const totals = s && !s.error ? TOTALS.filter(([k]) => s.totals && s.totals[k]).map(([k, label]) =>
    h("span", { class: "total", "data-total": k }, h("span", { class: "muted small", text: label + " " }), h("strong", { class: "num", text: whole(s.totals[k]) }))) : [];
  // Its id (the first card of a file read twice) is where the magnifier
  // lands for the file's name.
  return h("section", { class: "card ifile", id: g.first ? "inforce-" + basename(g.inforce) : null, "data-file": basename(g.inforce), "data-layout": g.layout },
    h("header", { class: "row" },
      h("div", { class: "grow" }, h("h2", { text: basename(g.inforce) + (g.twin ? ` read as ${layoutName}` : "") }), h("div", { class: "muted small mono", text: dirname(g.inforce) })),
      button("Show in folder", () => api.reveal(g.inforce), "small")),
    h("dl", { class: "facts" },
      fact("Read as", g.layout ? h("a", { href: "#/liabilities/formats?layout=" + encodeURIComponent(g.layout), text: layoutName }) : h("span", { class: "muted", text: "no file format" })),
      fact("Used by", g.lines.map((l) => h("span", { class: "user" }, h("a", { href: "#/product/" + encodeURIComponent(l.name), text: l.name }), " ", h("span", { class: "tag", text: m.productLabel(l.product) })))),
      fact("Records", ...records),
      g.layout ? fact("Rows used", g.lines.map(rowsUsed)) : null,
      totals.length ? fact("Totals", h("div", { class: "totals" }, totals)) : null,
      s && !s.error ? fact("What it holds", h("div", { class: "feats" }, holds(s))) : null,
      fact("Change it", g.lines.map((l) => button(g.lines.length > 1 ? `Use another file for ${l.name}…` : "Use another file…", () => chooseInforce(m, l, g.inforce), "small")),
        g.lines.map((l) => whileRunning(button(g.lines.length > 1 ? `Unassign from ${l.name}` : "Unassign", async () => { if (await unassignInforce(l.name, g.inforce)) reroute(); }, "small", { "data-unassign": l.name }))),
        g.layout ? button("Edit format", () => (location.hash = editFormat(g)), "small", { "data-edit-format": g.layout }) : null)),
    // The inputs its format reads from a column this file lacks: one
    // quiet note (they read blank).
    s && !s.error ? noColumnNote([...(s.no_column || []).map(labelOf), ...(s.no_column_attrs || [])], "no-column-" + basename(g.inforce), noColumnEntries(s, labelOf)) : null,
    g.needs.length ? h("div", { class: "banner warn needs" }, h("strong", { text: "The assumptions use what its format does not read:" }), needsList(g.needs)) : null,
    h("div", { class: "row" }, showRows), preview);
}

pages.register("liabilities/inforce", async () => {
  const main = shell.main();
  shell.setCrumbs([]);
  fill(main, h("p", { class: "muted", text: "Opening…" }));
  const m = await model();
  const [{ groups, none }, lay, cats] = await Promise.all([files(m), api.layouts().catch(() => ({ layouts: [] })), api.layoutCatalogs().catch(() => ({ catalogs: [] }))]);
  const fields = ((cats.catalogs || []).find((c) => !c.asset) || { fields: [] }).fields;
  const labelOf = (n) => (fields.find((f) => f.name === n) || { label: n }).label;
  const layoutNames = Object.fromEntries((lay.layouts || []).filter((l) => l.name).map((l) => [l.path, l.name]));
  fill(main, h("div", { class: "stack ifiles" },
    groups.length ? groups.map((g) => card(m, g, layoutNames, labelOf)) : h("p", { class: "muted", text: "No line reads an in-force file yet." }),
    none.length ? h("section", { class: "card nofile" }, h("header", {}, h("h2", { text: "Lines with no in-force file" })),
      h("ul", { class: "plain" }, none.map((l) => h("li", { class: "row", "data-line": l.name },
        h("span", {}, h("a", { href: "#/product/" + encodeURIComponent(l.name), text: l.name }), ": ", h("span", { class: "muted", text: "no in-force file yet" })),
        button("Choose a file…", () => chooseInforce(m, l), "small"))))) : null));
});
