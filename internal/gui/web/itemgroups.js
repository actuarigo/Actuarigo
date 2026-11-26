// itemgroups.js: a list of items drawn as kit groups, one per item
// (item_groups: a strategy variant's bonds, mixes by year and buckets in a
// sensitivity, SN3a §3.1): each item's keys as kit rows (itempage.js
// itemKit: a text, a number, a choice … each the standard source field),
// a list of words or numbers in the item as a text row (comma between
// them), a share per name (a mix by year's weights and targets) a row per
// bond or bucket (bylinerates.js mapRows); Remove under each, Add after
// them. On a sensitivity's page every row of a base item is on Base until
// changed (form.js partSens, the base's item of the same name, else at
// the same place); a changed item makes the list the sensitivity's own (a
// list replaces the base's whole), said once, and Base in the frame's ⋯
// menu puts the base's back.

import { h, clone } from "./ui.js";
import { kgroup } from "./kit.js";
import { itemKit, uniqueName } from "./itempage.js";
import { registerEditor, same } from "./form.js";
import { mapRows, namesOf } from "./bylinerates.js";

const given = (x) => x !== undefined && x !== null && x !== "";
// LISTS are an item's keys held as lists, drawn as text.
const LISTS = new Set(["text_list", "vector"]);
// NAMES are the list whose names a mix's map is by: weights by bond,
// targets by bucket.
const NAMES = { weights: "templates", targets: "buckets" };
// WORDS are a list's words: what its items are (the list rule's line) and
// its Add row's; another list says its name.
const WORDS = { templates: ["bonds", "Add bond"], weights_by_projection_year: ["later mixes", "Add a later mix"],
  targets_by_projection_year: ["later targets", "Add later targets"], buckets: ["buckets", "Add bucket"] };

// viewOf is an item as its rows edit it (a list joined); back the item
// again from its view.
const viewOf = (schema, it) => {
  const v = { ...(it || {}) };
  for (const g of schema) if (LISTS.has(g.kind) && Array.isArray(v[g.key])) v[g.key] = v[g.key].join(", ");
  return v;
};
const back = (schema, view) => {
  const it = {};
  for (const [k, x] of Object.entries(view)) {
    const g = schema.find((s) => s.key === k);
    if (!given(x)) continue;
    if (g && LISTS.has(g.kind) && typeof x === "string") {
      const xs = x.split(",").map((s) => s.trim()).filter(Boolean);
      it[k] = g.kind === "vector" ? xs.map(Number) : xs;
    } else it[k] = x;
  }
  return it;
};

function itemGroups(f, value, onChange, ctx) {
  const items = Array.isArray(value) ? clone(value) : [];
  const schema = f.item || [];
  const base = Array.isArray(ctx.sensBase) ? ctx.sensBase : null;
  const named = schema.some((g) => g.key === "name");
  const [noun, addWord] = WORDS[f.key] || [(f.name || "items").toLowerCase(), "Add"];
  const emit = (again) => {
    onChange(items.length ? clone(items) : null);
    if (again && ctx.form && ctx.form.redraw) ctx.form.redraw();
  };
  const own = !!(ctx.sensPart && base && !same(items, base));
  if (own && ctx.frameMenu) ctx.frameMenu([{ label: "Base: the base's " + noun, run: () => ctx.form.sensRevert(f.key) }]);
  const titleOf = (it, i) => (it && it.name) || (it && given(it.from_year) ? "From year " + it.from_year : (f.name || "Item") + " " + (i + 1));
  const kitSchema = schema.filter((g) => g.kind !== "map").map((g) => (LISTS.has(g.kind) ? { ...g, kind: "text" } : g));
  const groups = items.map((it, i) => {
    const view = viewOf(schema, it);
    const K = itemKit(kitSchema, view, { ...ctx, sensBase: base ? base.map((b) => viewOf(schema, b)) : undefined, sensIndex: i, sensItem: f.key + "[" + i + "]" }, (again) => {
      items[i] = { ...back(schema, view), ...Object.fromEntries(schema.filter((g) => g.kind === "map" && items[i][g.key] !== undefined).map((g) => [g.key, items[i][g.key]])) };
      emit(again);
    });
    const rows = K.rows(kitSchema.map((g) => g.key));
    // A mix in the item: a share per bond or bucket.
    for (const g of schema.filter((x) => x.kind === "map")) {
      const bi = base ? base.find((b) => b && it && ((given(b.name) && b.name === it.name) || (given(b.from_year) && b.from_year === it.from_year))) : null;
      rows.push(h("div", { class: "row wide", "data-row": g.key }, h("div", { class: "lbl" }, h("span", { text: g.name || g.key })),
        mapRows({ key: g.key, names: namesOf((ctx.values || {})[NAMES[g.key]]), value: it[g.key], unit: "share", blank: "none", ctx, base: bi ? bi[g.key] : null, id: i + "." + g.key + ".",
          set: (m) => { if (m === null) delete items[i][g.key]; else items[i][g.key] = m; emit(false); } })));
    }
    rows.push(h("div", { class: "row" }, h("button", { type: "button", class: "link small", "data-remove-item": String(i), onclick: () => { items.splice(i, 1); emit(true); } }, "Remove " + titleOf(it, i))));
    return kgroup(titleOf(it, i), ...rows);
  });
  const add = () => {
    items.push(named ? { name: uniqueName(items, noun.replace(/s$/, "").split(" ")[0].toUpperCase()) } : {});
    emit(true);
  };
  return h("div", { class: "kgroups", "data-item-groups": f.key },
    own ? h("p", { class: "muted small", "data-sens-list": "", text: "This sensitivity has its own " + noun + "." }) : null,
    ...groups, h("section", { class: "kgroup" }, h("div", { class: "group klist" }, h("button", { type: "button", class: "row addrow", onclick: add }, addWord))));
}

registerEditor("item_groups", itemGroups);
