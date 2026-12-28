// pages/differences.js: a linked new-sales line's page (#/product/<line>,
// product.js hands it over; ?full=1 opens the full page instead): its
// sales (the Sales card, newsales.js), the investment income it earns, and
// only the inputs its own assumptions file sets over its parent's
// (overrides mode's own keys, basis_name aside): a row each with its
// category, the parent's value (read-only, as the field's widget shows
// it), → and the new-sales value in the field's own widget (the varies
// editor for a value that varies by rule), and ✕ (back to the parent's: the
// override is removed). A feature its parent has on and the file switches
// off is one row, "Off for new sales". Change another input for new sales
// searches the liability fields the product takes with the rail search's
// matching rule; picking one adds its row at the parent's value. Save
// writes the file in overrides mode (a row equal to the parent's is
// dropped); the dirty mark, the leave-page guard and the session's stash
// (a row removed and added again comes back as it was) behave as on the
// product page. The readiness list (product.js) stays.

import { api } from "../api.js";
import { shell } from "../shell.js";
import { heldDraw, leavePicks } from "../picker.js";
import { h, button, toast, fill, clone, isVarying, field, resolvePath, basename, pctText } from "../ui.js";
import { createForm, same } from "../form.js";
import { variesEditor } from "../varies.js";
import { words, matchesAll, searcher } from "../search.js";
import { layoutOf, walk } from "../layout.js";
import { salesCard } from "./newsales.js";
import { readiness } from "./product.js";
import { removeLine, whileRunning } from "./remove.js";

const enc = encodeURIComponent;

// stash keeps, for the session, a row's value when it is removed, so
// adding it again restores it (by file, then key).
const stash = new Map();

// incomeLine is the line on the investment income a new-sales line earns,
// with a link to where it is set (Projections › Settings).
async function incomeLine(m, line) {
  const el = h("p", { class: "muted", id: "nier-line", text: "…" });
  try {
    const run = await api.doc("run", m.st.run_file, "", true);
    const fin = run.values.financials;
    const where = h("a", { href: "#/projection?s=asset-portfolio-card", text: "set on the projection's Asset portfolio" });
    const proj = basename(m.st.run_file).replace(/\.yaml$/, "");
    if (!fin || fin === "none") { fill(el, "No financial statements in this projection, so no investment income."); return el; }
    const f = await api.doc("financials", resolvePath(m.dir, fin), "", true);
    const v = f.values;
    if (v.investment_income === "asset_portfolio") { fill(el, "Shares the asset portfolio's investment income (", where, ")."); return el; }
    const rate = (x) => pctText(x);
    const own = v.nier_by_line && v.nier_by_line[line.name];
    fill(el, own != null ? `Earns its own rate (${rate(own)}) in ${proj} (` : `Earns the projection's rate (${v.nier != null ? rate(v.nier) : "—"}) (`, where, ").");
  } catch (e) {
    fill(el, "The investment income cannot be read.");
  }
  return el;
}

// readOnly is a widget made read-only: its inputs disabled.
function readOnly(el) {
  for (const x of el.querySelectorAll("input, select, button, textarea")) x.disabled = true;
  el.classList.add("readonly");
  return el;
}

export async function openDifferences(m, line) {
  const shown = shell.opened();
  const parent = m.lines.find((l) => l.name === line.new_sales_of);
  const path = resolvePath(m.dir, line.assumptions);
  const doc = await api.doc("liability", path, line.product);
  if (!shown()) return;
  if (!doc.extends_path) {
    // Not a file of its own over the parent's: the full page.
    location.replace("#/product/" + enc(line.name) + "?full=1");
    return null;
  }
  const schema = m.schema.kinds.liability;
  const fields = schema.fields.filter((f) => !f.products || f.products.includes(line.product));
  const byKey = Object.fromEntries(fields.map((f) => [f.key, f]));
  // The category of each field: its section on the product's page.
  // A pick list's fields go with it; a field the layout does not place,
  // with the fields of its section that it does.
  const groupOf = {}, bySection = {};
  walk(layoutOf(m.schema, line.product), (it, chunk, g) => {
    if (it.key) groupOf[it.key] = g.title;
    if (it.list) for (const f of fields) if (f.key.startsWith(it.list + ".") && !groupOf[f.key]) groupOf[f.key] = g.title;
  });
  for (const f of fields) if (groupOf[f.key] && !bySection[f.section]) bySection[f.section] = groupOf[f.key];
  const category = (k) => groupOf[k] || (byKey[k] && bySection[byKey[k].section]) || "Modeling";
  const base = doc.base_values || {};
  const values = clone(doc.values);
  const ops = { ...(doc.operators || {}) };
  // The rows: the file's own keys but basis_name, in its order.
  let rows = (doc.overrides || []).filter((k) => k !== "basis_name" && byKey[k]);
  const extra = (doc.overrides || []).filter((k) => k === "basis_name" || !byKey[k]);
  const fileStash = stash.get(path) || new Map();
  stash.set(path, fileStash);
  // Features: on in the parent, off here, as one row each.
  const formOf = (vals) => createForm({ schema, values: clone(vals), features: m.schema.features, product: line.product, sections: [] });
  const offFeatures = () => {
    const mine = formOf(values), theirs = formOf(base);
    return m.schema.features.filter((ft) => !ft.page && theirs.featureOn(ft.name) && !mine.featureOn(ft.name) && (ft.keys || []).some((k) => rows.includes(k) || k.startsWith && rows.some((r) => r.startsWith(k + "."))));
  };
  let dirty = false;
  const touch = () => { dirty = true; shell.setDirty(true); };
  // The parent's in-force file feeds the varies-by choices.
  const summary = parent.inforce ? await api.summary({ line: parent.name }).catch(() => null) : null;
  const ctx = { dir: m.dir, choices: m.schema.scenario_choices, schema: m.schema, summary, docPath: path, line: line.name, product: line.product, newBusiness: true };

  const list = h("div", { class: "diffs", id: "diffs" });
  const heading = h("h2", { id: "diffs-heading" });
  const draw = heldDraw(() => drawRows(), () => list.isConnected);
  const drawRows = () => {
    const off = offFeatures();
    const offKeys = new Set(off.flatMap((ft) => rows.filter((r) => (ft.keys || []).some((k) => r === k || r.startsWith(k + ".")))));
    const shown = rows.filter((k) => !offKeys.has(k));
    const n = shown.length + off.length;
    heading.textContent = `Differences from ${parent.name}` + (n ? ` · ${n} input${n === 1 ? "" : "s"}` : "");
    const chip = (k) => h("span", { class: "tag gray cat", text: category(k) });
    fill(list, n === 0 ? h("p", { class: "muted", id: "no-diffs", text: `No differences: new sales use ${parent.name}'s assumptions.` }) : [
      ...off.map((ft) => h("div", { class: "diff off", "data-feature": ft.name },
        h("div", { class: "dname" }, h("strong", { text: ft.label }), chip((ft.keys || [])[0] || "")),
        h("div", { class: "dthem muted", text: "On for " + parent.name }), h("span", { class: "arrow", text: "→" }),
        h("div", { class: "dme", text: "Off for new sales" }),
        button("✕", () => { for (const k of offKeys) if ((ft.keys || []).some((x) => k === x || k.startsWith(x + "."))) drop(k); draw(); }, "small", { "aria-label": "Back to " + parent.name + "'s: " + ft.label }))),
      ...shown.map((k) => row(k, chip))]);
  };
  const drop = (k) => {
    fileStash.set(k, clone(values[k]));
    rows = rows.filter((x) => x !== k);
    values[k] = clone(base[k]);
    delete ops[k];
    touch();
  };
  const widgetFor = (f, v, onChange) => {
    if (isVarying(f)) return variesEditor(f, v, onChange, { ...ctx, values, field: f, headHost: h("div") });
    return field(f, v, onChange, { ...ctx, values, field: f });
  };
  function row(k, chip) {
    const f = byKey[k];
    const theirs = readOnly(widgetFor(f, clone(base[k]), () => {}));
    const mine = widgetFor(f, values[k], (v) => { values[k] = v; delete ops[k]; touch(); });
    // A value that is a block of its own (crediting, a decrement) is wide:
    // the parent's above, the new sales' under it.
    const wide = isVarying(f) || f.item || f.block || f.kind === "vector" || f.kind === "yaml";
    return h("div", { class: "diff" + (wide ? " wide" : ""), "data-key": k, id: "diff-" + k },
      h("div", { class: "dname" }, h("strong", { text: f.name || f.label || k }), chip(k), shell.advanced ? h("code", { class: "small faint", text: k }) : null),
      h("div", { class: "dthem", title: parent.name + "'s value" }, wide ? h("div", { class: "muted small", text: parent.name }) : null, theirs),
      h("span", { class: "arrow", text: wide ? "↓" : "→" }),
      h("div", { class: "dme" }, wide ? h("div", { class: "muted small", text: "New sales" }) : null, mine),
      button("✕", () => { drop(k); draw(); }, "small", { "aria-label": "Back to " + parent.name + "'s: " + (f.name || k) }));
  }

  // Change another input: the rail search's rule over the product's fields.
  const s = searcher(m.schema);
  const results = h("div", { class: "diff-results", id: "diff-results" });
  const shownValue = (f, v) => {
    if (v === null || v === undefined) return "—";
    if (isVarying(f) && Array.isArray(v)) return v.length === 1 && Object.keys(v[0].when || {}).length === 0 ? short(v[0].value) : `varies by policy (${v.length} rules)`;
    return short(v);
  };
  const short = (v) => { const t = typeof v === "object" ? JSON.stringify(v) : String(v); return t.length > 60 ? t.slice(0, 57) + "…" : t; };
  const search = h("input", { type: "search", id: "diff-search", placeholder: "Search inputs…", "aria-label": "Change another input for new sales",
    oninput: () => {
      const ws = words(search.value);
      if (!ws.length) { fill(results); return; }
      const hits = fields.filter((f) => !rows.includes(f.key) && f.key !== "basis_name" && !f.item && matchesAll(ws, s.haystack(f))).slice(0, 12);
      fill(results, hits.length ? hits.map((f) => h("button", { type: "button", class: "diff-hit", "data-hit": f.key, onclick: () => add(f.key) },
        h("strong", { text: f.name || f.label }), h("span", { class: "tag gray cat", text: category(f.key) }), h("span", { class: "muted small", text: `${parent.name}: ${shownValue(f, base[f.key])}` })))
        : h("p", { class: "muted small", text: "No input matches." }));
    } });
  const add = (k) => {
    rows.push(k);
    values[k] = fileStash.has(k) ? fileStash.get(k) : clone(base[k]);
    search.value = "";
    fill(results);
    touch();
    draw();
    const el = document.getElementById("diff-" + k);
    if (el) el.scrollIntoView({ block: "center" });
  };

  const save = () => shell.queuePageSave(async () => {
    const generation = shell.editGeneration;
    // A row set back to the parent's value is not an override.
    const own = rows.filter((k) => !same(values[k], base[k]) || ops[k]);
    const overrides = [...extra, ...own];
    const operators = Object.fromEntries(Object.entries(ops).filter(([k]) => own.includes(k)));
    const r = await api.saveDoc({ kind: "liability", path, product: line.product, extends: doc.extends_path, overrides, operators, values });
    if (!r.saved) { shell.banner("bad", "Not saved:", r.errors); return false; }
    if (generation !== shell.editGeneration) return false;
    rows = own;
    dirty = false;
    shell.setDirty(false);
    shell.changed();
    ready.set({ errors: r.messages || r.errors || [] });
    toast("Saved " + basename(path));
    draw();
    return true;
  });
  // (A save waiting for a pick ends with it: nothing is written after Cancel.)
  const cancel = () => { leavePicks(); return shell.queueSave(() => { shell.setDirty(false); location.hash = "#/liabilities/products"; }); };

  const ready = readiness(m, line, () => {});
  ready.set({ errors: doc.messages || doc.errors || [], values: doc.values });
  const income = await incomeLine(m, line);
  if (!shown()) return;
  shell.setCrumbs([{ label: `${parent.name} · new sales` }], basename(path));
  shell.setSave(save, "Save", basename(path));
  shell.setActions([whileRunning(button("Remove", async () => {
    if (await removeLine(line.name)) { shell.setDirty(false); location.hash = "#/liabilities/products"; }
  }, "small", { id: "remove-product" }))]);
  drawRows();
  fill(shell.main(), h("div", { class: "differences stack" },
    h("div", { class: "phead" }, h("h1", {}, `${parent.name} · new sales`, h("span", { class: "muted linename", text: " " + line.name })),
      h("p", { class: "muted" }, "Sold on ", h("a", { href: "#/product/" + enc(parent.name), text: parent.name }), "'s assumptions, reserves and reinsurance, except the differences below.")),
    ready.el,
    salesCard(m, line),
    h("div", { class: "card stack" }, h("h2", { text: "Investment income" }), income),
    h("div", { class: "card stack" }, heading, list,
      h("div", { class: "stack diff-add" }, h("h3", { text: "Change another input for new sales" }), search, results)),
    h("div", { class: "row" }, h("a", { href: "#/product/" + enc(parent.name), id: "see-parent", text: `See all of ${parent.name}'s assumptions ›` }),
      h("a", { href: "#/product/" + enc(line.name) + "?full=1", id: "show-full", text: "Show the full page" }),
      h("span", { class: "grow" }), button("Cancel", cancel, "", { id: "diff-cancel" }))));
  return { leave: () => {} };
}
