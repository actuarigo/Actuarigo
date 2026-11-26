// layout.js: a product page's layout (schema.page_layouts, by product
// type: internal/gui/layout.go): its sections (one page each, listed in
// the index), blocks (a group, or a sub-page) and items, where a key or a
// feature is placed (placeOf). No input is required (layout_required.go):
// a blank loads as none.

// layoutOf is the layout a form draws for a product: its own, else the
// fallback's; a list of products (an all-lines file) or none draws every
// field ("").
export const layoutOf = (schema, product) => {
  const all = schema.page_layouts || {};
  return (!Array.isArray(product) && product && all[product]) || all[""] || null;
};

// withOptionsOf is the layout drawn for several products (an
// every-product sensitivity: the shared layout) with each field's option
// labels as the products' own pages give them (the first product's
// layout that labels the key's options): the same words on both pages
// ("Exponential", never "exponential"; SN2a, P10).
export function withOptionsOf(layout, others) {
  if (!layout) return layout;
  const labels = {};
  for (const l of others || []) walk(l, (it) => { if (it.kind === "field" && it.key && it.options && !labels[it.key]) labels[it.key] = it.options; });
  const copy = JSON.parse(JSON.stringify(layout));
  walk(copy, (it) => { if (it.kind === "field" && it.key && !it.options && labels[it.key]) it.options = labels[it.key]; });
  // And their unit tabs ("× rates", "rate / year").
  const units = {};
  for (const l of others || []) walk(l, (it) => { if (it.kind === "field" && it.key && it.unit && !units[it.key]) units[it.key] = it.unit; });
  walk(copy, (it) => { if (it.kind === "field" && it.key && !it.unit && units[it.key]) it.unit = units[it.key]; });
  return copy;
}

// walk calls fn(item, chunk, section, block) on every item, chunks'
// items with their feature's name.
export function walk(layout, fn) {
  const rec = (items, chunk, s, b) => {
    for (const it of items || []) {
      fn(it, chunk, s, b);
      if (it.kind === "feature") rec(it.items, it.feature, s, b);
    }
  };
  for (const s of (layout && layout.sections) || []) for (const b of s.blocks || []) rec(b.items, "", s, b);
}

// placeOf is where a key (field-<key>), a feature's switch
// (feature-<name>) or an old page section (section-<Title>) is placed:
// {section, sub} (sub "" for the section's own page), or null.
export function placeOf(layout, target) {
  if (!layout || !target) return null;
  const secs = layout.sections || [];
  const at = (s, b) => ({ section: s.id, sub: (b && b.sub) || "" });
  if (target.startsWith("section-")) {
    const t = target.slice(8);
    const s = secs.find((x) => x.title.replace(/\W+/g, "-") === t || x.id === t);
    return s ? at(s) : null;
  }
  if (target.startsWith("feature-")) {
    const name = target.slice(8);
    for (const s of secs) {
      if (s.switch === name) return at(s);
      for (const b of s.blocks || []) if (b.switch === name) return at(s, b);
    }
  }
  const key = target.replace(/^(field|feature)-/, "");
  let found = null;
  walk(layout, (it, _c, s, b) => {
    if (found) return;
    if (it.key === key && it.kind !== "view" || it.kind === "feature" && it.feature === key) found = at(s, b);
  });
  if (!found && (layout.header || []).some((it) => it.key === key)) found = { section: "modeling", sub: "" };
  return found;
}

// groupId is a group's (or a page section's) element id.
export const groupId = (title) => "section-" + title.replace(/\W+/g, "-");
