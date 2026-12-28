// pages/projection_statements.js: the projection page's Statements (PJ3b,
// P1), drawn in kit rows: the statements file's Statements section
// (initial surplus, the income tax, policy loans, the company name and the
// units), and with Advanced on the statements file itself, a file row with
// Edit as text. No reserve row (the reserve method is the product's, PJ1b)
// and no nonforfeiture row (Liabilities', PJ3a). With no statements file,
// one muted row saying how they are added, leading to Assets.

import { h, field, choiceOptions, dirname, segmented } from "../ui.js";
import { relTo } from "../picker.js";
import { shell } from "../shell.js";
import { kgroup, row, mutedRow, numRow, dropdown, fileRow } from "../kit.js";
import { projectionSection, NONE } from "./projection_sections.js";
import { ASSET_KEYS } from "./projection_assets.js";

// ROWS are the Statements rows, in order, each with what the page says of
// it: its unit, what a blank means, its small print; wide: its unit in
// full words (the kit's wide unit tab).
const ROWS = [
  ["initial_surplus", { unit: "$" }],
  ["tax.rate", { blank: "no tax", wide: true }],
  ["tax.tax_reserve_factor", { blank: "the reserve itself", wide: true }],
  ["policy_loans", { binding: true }],
  ["company_name", { small: "Printed at the top of the statements workbook" }],
  ["statement_units", { dropdown: true }],
];

// upper: "thousands" as "Thousands".
const upper = (s) => String(s).replace(/^./, (c) => c.toUpperCase());

projectionSection("statements", {
  title: "Statements", card: "basis-card",
  // Every key of the statements file but Assets' lands here: its
  // Statements section's rows, the rest under the file (Advanced).
  ids: (schema) => ["basis-card", "field-financials", "statement-settings",
    ...schema.kinds.financials.fields.filter((f) => !ASSET_KEYS.includes(f.key)).map((f) => "field-" + f.key)],
  create(ctx) {
    const { pm, rv, runF, schema, runDir } = ctx;
    const finF = Object.fromEntries(schema.kinds.financials.fields.map((f) => [f.key, f]));
    // rowOf is a Statements row, its id the key's (an old ?s=field-<key>
    // lands on it), drawn by its kind: a number, a pick of a few side by
    // side, the units in the kit's dropdown, the company's name as text.
    const rowOf = (key, o) => {
      const f = finF[key];
      if (!f) return null;
      const v = ctx.fin.doc.values;
      const set = (x) => { v[key] = x === "" || x === undefined ? null : x; ctx.finChanged(); };
      const cur = v[key] ?? (f.defaulted ? f.default : null);
      const opts = () => choiceOptions(f).map((c) => [c.value, upper(c.label)]);
      let r;
      if (o.binding) r = row(f.name, ctx.policyLoans.bind(ctx.fin, { mode: pm.readOnly ? "readonly" : "staged", changed: ctx.finChanged }), { key });
      else if (f.kind === "number") r = numRow(f.name, cur, set, { unit: o.unit ?? f.unit ?? "", placeholder: o.blank ? "Blank: " + o.blank : "", key, note: o.small || null, wideUnit: !!o.wide });
      else if (f.kind === "choice" && o.dropdown) r = row(f.name, dropdown(f.name, opts(), cur, set), { key });
      else if (f.kind === "choice") r = row(f.name, segmented(f.name, opts(), cur ?? undefined, set), { key });
      else r = row(f.name, field(f, cur ?? "", set, { kit: true, dir: dirname(ctx.fin.path) }), { key, note: o.small || null });
      r.id = "field-" + key;
      return r;
    };
    // With Advanced on: the statements file (the run file's financials),
    // Browse picking another, and the file as text.
    const fileGroup = () => {
      if (!shell.advanced) return null;
      const path = ctx.finPath();
      return kgroup("Statements file", fileRow({ id: "field-financials", key: "financials", label: runF.financials.name, value: path, start: runDir,
        onPick: (p) => { rv.financials = relTo(runDir, p) || NONE; pm.touch("run"); ctx.readStatements(); },
        extra: [path ? h("button", { type: "button", class: "link", id: "financials-text", onclick: ctx.editFinancials, text: "Edit as text" }) : null] }));
    };
    const body = h("div", { id: "statement-settings" });
    const drawStatements = () => {
      let rows;
      if (ctx.fin) rows = ROWS.map(([k, o]) => rowOf(k, o));
      else if (!ctx.finError) {
        // No statements file (one that cannot be read is Assets' note).
        const none = mutedRow("Statements are added when you choose an asset selection under Assets.", "Assets", "#/projection/" + encodeURIComponent(ctx.name) + "/assets");
        none.id = "statements-none";
        rows = [none];
      }
      body.replaceChildren(...[rows ? kgroup("Statements", ...rows) : null, fileGroup()].filter(Boolean));
    };
    ctx.drawStatements = drawStatements;
    return { draw: () => { drawStatements(); return [body]; } };
  },
});
