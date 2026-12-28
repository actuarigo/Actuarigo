// guaranteebalances.js: the secondary guarantees' openings at the
// valuation date (EM_3), one row per guarantee on Product features: a
// shadow account's "Opening shadow account value · <name>", a minimum or
// specified premium guarantee's "Guarantee premiums paid · <name>" and
// "Guarantee premiums due · <name>". Each is the standard source field
// (UI03: Default · Value · In-force · Table · Varies by…, varies.js
// variedInput) on the guarantee's own key (opening_value, premiums_paid,
// minimum_due: assumptions/secondaryguarantee.go), so every source writes
// the same place: Value a number, In-force {from_inforce} through an
// attribute of the file format (widgets.js readColumn), Table
// {from_table}, Varies by… a rule list. The rows read the guarantees from
// the page's values, so they follow the list as it is edited and saved.
//
// A guarantee added or renamed has its column chosen when the page is
// saved (pickOnSave): with one guarantee of a kind, the column headed by
// the in-force field's own name (shadow_account_value, sg_premiums_paid,
// sg_minimum_due); with several, the column whose header holds the
// guarantee's name (and, where several do, the opening's word: SHADOW,
// PAID, DUE). A header naming another in-force field is never one.
//
// A product with no guarantee of a kind has no row for it. Where the file
// holds the field's own column all the same, Product features says so in
// one quiet note (balanceNote), linking to Secondary guarantees.

import { h, clone } from "./ui.js";
import { note } from "./kit.js";
import { editor } from "./form.js";
import { readColumn } from "./widgets.js";

// PREMIUM are a premium guarantee's openings.
const PREMIUM = [
  { key: "premiums_paid", field: "sg_premiums_paid", label: "Guarantee premiums paid", blank: "rebuilt", hints: ["PAID", "PD"] },
  { key: "minimum_due", field: "sg_minimum_due", label: "Guarantee premiums due", blank: "rebuilt", hints: ["DUE", "MIN"] },
];

// BALANCES are each guarantee kind's openings: the guarantee's key, the
// in-force field holding the same value in guarantee order, the row's
// label, its blank meaning and the words a header carries.
export const BALANCES = {
  shadow_account: [{ key: "opening_value", field: "shadow_account_value", label: "Opening shadow account value", blank: "rebuilt from issue", hints: ["SHADOW", "SA"] }],
  cumulative_premium: PREMIUM,
  specified_premium: PREMIUM,
};

// NOTES are the quiet note's words for a field the file holds with no
// guarantee to read it: what the file has, and the guarantee missing.
const NOTES = [
  { field: "shadow_account_value", kinds: ["shadow_account"], has: "shadow account values", lacks: "shadow account guarantee" },
  { field: "sg_premiums_paid", kinds: ["cumulative_premium", "specified_premium"], has: "guarantee premiums paid", lacks: "minimum or specified premium guarantee" },
  { field: "sg_minimum_due", kinds: ["cumulative_premium", "specified_premium"], has: "guarantee premiums due", lacks: "minimum or specified premium guarantee" },
];

// listKey is a product's guarantees list ("" for a product with none).
export const listKey = (product) => ({ ul: "universal_life.secondary_guarantees", iul: "indexed_universal_life.secondary_guarantees" })[product] || "";

const norm = (s) => String(s || "").toUpperCase().replace(/[^A-Z0-9]/g, "");
const given = (v) => v !== undefined && v !== null && !(Array.isArray(v) && !v.length);

// detectColumn is the header a guarantee's opening is read from ("" for
// none): items the guarantees, item the one, b its opening (BALANCES),
// fields the in-force catalog's names, taken the headers already chosen.
export function detectColumn(headers, items, item, b, fields, taken) {
  const free = headers.filter((x) => !taken.has(x));
  const same = items.filter((x) => (BALANCES[x.kind] || []).some((y) => y.key === b.key));
  // One guarantee of the kind: the field's own name is not ambiguous.
  if (same.length === 1) {
    const own = free.find((x) => norm(x) === norm(b.field));
    if (own) return own;
  }
  const w = norm(item.name);
  if (!w) return "";
  const named = new Set(fields.map(norm));
  let hits = free.filter((x) => !named.has(norm(x)) && norm(x).includes(w));
  if (hits.length > 1) {
    const hinted = hits.filter((x) => { const rest = norm(x).replace(w, ""); return b.hints.some((k) => rest.includes(k)); });
    if (hinted.length) hits = hinted;
  }
  return hits.length === 1 ? hits[0] : "";
}

// pickOnSave chooses the columns of the guarantees added or renamed since
// the page was drawn (their names not in seen) whose openings are not
// set: each declared an attribute of the file format, read from_inforce.
// It returns the list with the picks (the same list when none).
export async function pickOnSave(ctx, list, seen) {
  const link = ctx.inforce || null;
  const s = (link && link.summary && link.summary()) || ctx.summary || null;
  const headers = (s && s.columns) || [];
  if (!headers.length || !Array.isArray(list)) return list;
  const fields = link && link.fieldNames ? link.fieldNames() : [];
  const taken = new Set();
  let out = list;
  for (const [i, item] of list.entries()) {
    if (!item || seen.has(item.name)) continue;
    for (const b of BALANCES[item.kind] || []) {
      if (given(item[b.key])) continue;
      const col = detectColumn(headers, list, item, b, fields, taken);
      if (!col) continue;
      taken.add(col);
      const a = await readColumn({ ...ctx, summary: (link && link.summary && link.summary()) || ctx.summary }, col, true);
      if (!a) continue;
      if (out === list) out = clone(list);
      out[i][b.key] = [{ when: {}, raw: { from_inforce: a } }];
    }
  }
  return out;
}

// balanceRows are the rows of the product's guarantees' openings, in the
// list's order: form the page's form (a change sets the list again,
// form.setValue), ctx its context (ctx.inforce the product page's link).
export function balanceRows(form, ctx, product) {
  const key = listKey(product);
  const list = key && form ? form.values()[key] : null;
  if (!Array.isArray(list) || !editor("varied")) return [];
  const link = ctx && ctx.inforce;
  const s = (link && link.summary && link.summary()) || (ctx && ctx.summary) || null;
  const rows = [], now = form.drawn ? form.drawn() : form;
  for (const [i, item] of list.entries()) {
    if (!item || !item.name) continue;
    for (const b of BALANCES[item.kind] || []) {
      // A format still reading the field (shadow_account_value: {columns:
      // [...]}) gives the opening when the guarantee does not.
      const mp = s && s.mapped ? s.mapped[b.field] : null;
      const legacy = mp && (mp.columns || []).length ? "from " + mp.columns.join(", ") : "";
      const def = { key: `${key}[${i}].${b.key}`, name: `${b.label} · ${item.name}`, kind: "v_number", unit: "$", blank: legacy || b.blank,
        blankRead: { long: "Rebuild it from issue", short: "rebuild it from issue" } };
      const set = (v) => {
        const all = clone(form.values()[key] || []);
        const it = all.find((x) => x && x.name === item.name);
        if (!it) return;
        if (given(v)) it[b.key] = v;
        else delete it[b.key];
        now.setValue(key, all, false);
        // (The rows are drawn again as the format is read again: a pick landing
        // then is not in the row shown.)
        if (!el.isConnected) form.redraw();
      };
      const el = editor("varied")(def, item[b.key], set, { ...ctx, summary: s || (ctx && ctx.summary), name: def.name });
      rows.push(h("div", { class: "field krows sg-balance", "data-sg-balance": item.name + ":" + b.key, "data-sg-field": b.field }, el));
    }
  }
  return rows;
}

// balanceNote is the page's quiet note when the file holds a balance's
// own column and the product has no guarantee to read it (null when
// none): the first such field's.
export function balanceNote(form, ctx, product, subHref) {
  const key = listKey(product);
  const link = ctx && ctx.inforce;
  const s = (link && link.summary && link.summary()) || (ctx && ctx.summary) || null;
  if (!key || !s) return null;
  const list = (form && form.values()[key]) || [];
  const kinds = new Set((Array.isArray(list) ? list : []).filter((x) => x && x.name).map((x) => x.kind));
  const headers = new Set((s.columns || []).map(norm));
  const n = NOTES.find((x) => headers.has(norm(x.field)) && !x.kinds.some((k) => kinds.has(k)));
  if (!n) return null;
  const el = note("muted", `The in-force file has ${n.has}, but this product has no ${n.lacks}. `,
    h("a", { href: subHref, "data-sg-note-link": "" }, "Secondary guarantees ›"));
  el.id = "sg-balance-note";
  el.dataset.sgNote = n.field;
  return el;
}
