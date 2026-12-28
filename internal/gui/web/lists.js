// lists.js: the editor of a list of named items (riders, income riders,
// secondary guarantees, treaties, templates, sensitivities, lines) and of
// a block of keys (a GLWB rider): a row per item with its name and a
// one-line summary (the field's read-back, POST /api/describe, when it has
// one: f.described), expanding into a form over the item's schema, grouped
// under the sub-headings the layout gives (item_groups), and ending in the
// item's read-back sentence; add (asking an item with a kind for its kind
// first: the kind is then fixed), duplicate, remove and reorder (drag, or
// the arrows). Names a record holds (strategies, riders) show how many
// records of the line's in-force file hold them. Keys an item holds that
// its form does not draw are listed under "Also set in the file".

import { h, button, field, modal, fill, choiceOptions, clone, isVarying, segmented } from "./ui.js";
import { registerEditor, fieldName, defaultFor, one, legacyBanner } from "./form.js";
import { variesEditor } from "./varies.js";
import "./riders.js";
import { alsoSet } from "./alsoset.js";
import { api } from "./api.js";
import { losePick, ownedBy, pickLanding } from "./picker.js";


// itemForm draws an item's fields (keys relative to the item) and calls
// onChange with the item's values when one changes. A block's layout item
// may tag its keys (ctx.tags: a word under a key's name, a GLWB's
// Policyholder behavior); the lists and blocks inside do not get them.
//
// A list item's open row (listEditor) also passes ctx.itemGroups (the
// sub-headings, each with its inner keys: the keys no group names follow
// under none), ctx.fixedKeys (keys shown as text, not inputs: an item's
// kind) and ctx.also (the footer listing the keys the form does not
// draw); ctx.showAll draws every field whatever its dependencies (the
// footer's Advanced editor).
export function itemForm(schema, item, onChange, ctx0) {
  const box = h("div", { class: "fields" });
  const tags = (ctx0 && ctx0.tags) || {};
  const own = ctx0 || {};
  const fixed = new Set(own.fixedKeys || []);
  const ctx = ctx0 && (ctx0.tags || ctx0.fixedKeys || ctx0.itemGroups || ctx0.also || ctx0.showAll)
    ? { ...ctx0, tags: null, fixedKeys: null, itemGroups: null, also: false, showAll: false } : ctx0;
  const visible = (f) => {
    if (own.showAll) return true;
    if (f.legacy && item[f.key] === undefined) return false; // an older key, drawn only while the item sets it
    if (!f.depends_on) return true;
    const d = schema.find((g) => g.key === f.depends_on.key);
    let v = item[f.depends_on.key];
    if (d && isVarying(d)) v = one(v);
    return f.depends_on.values.includes(String(v));
  };
  // A group's pick-one (g.pick: which of its keys are drawn) and its
  // base-or-own choice (g.own), by heading: what the item's values say,
  // else what was last picked here.
  const picked = {};
  const isSet = (k) => item[k] !== undefined;
  const pickOf = (g) => {
    if (picked[g.heading] !== undefined) return picked[g.heading];
    const i = g.pick.options.findIndex((o) => o.keys.some(isSet));
    return i < 0 ? 0 : i;
  };
  const ownOf = (g) => picked[g.heading] ?? g.keys.some(isSet);
  // groupControl is a group's pick-one control (or base-or-own), under its
  // heading; picking clears the keys no longer drawn.
  const groupControl = (g) => {
    const clear = (keys) => { let any = false; for (const k of keys) if (isSet(k)) { delete item[k]; any = true; } if (any) onChange(item); };
    if (g.pick) {
      return h("div", { class: "field", "data-item-pick": g.heading }, h("div", { class: "label", text: g.pick.label }),
        segmented(g.pick.label, g.pick.options.map((o, i) => [i, o.label]), pickOf(g), (i) => {
          picked[g.heading] = i;
          clear(g.pick.options.filter((_, j) => j !== i).flatMap((o) => o.keys.filter((k) => !g.pick.options[i].keys.includes(k))));
          draw();
        }));
    }
    if (g.own) {
      return h("div", { class: "field", "data-item-own": g.heading },
        segmented(g.heading, [[false, g.own.off], [true, g.own.on]], ownOf(g), (on) => {
          picked[g.heading] = on;
          if (!on) clear(g.keys);
          draw();
        }));
    }
    return null;
  };
  // drawnIn are a group's fields drawn: those its pick, its own choice and
  // its needs leave.
  const drawnIn = (g, fs) => fs.filter((f) => {
    if (g.pick) {
      const keys = g.pick.options[pickOf(g)].keys;
      if (g.pick.options.some((o) => o.keys.includes(f.key)) && !keys.includes(f.key)) return false;
    }
    if (g.own && !ownOf(g)) return false;
    const need = (g.needs || {})[f.key];
    return !need || isSet(need) || isSet(f.key);
  });
  // ordered: the fields shown, each group's under its heading, then the
  // others.
  const ordered = (shown) => {
    if (!own.itemGroups || !own.itemGroups.length) return shown;
    const out = [], placed = new Set();
    for (const g of own.itemGroups) {
      const all = g.keys.map((k) => shown.find((f) => f.key === k)).filter(Boolean);
      all.forEach((f) => placed.add(f.key));
      const control = all.length || g.own ? groupControl(g) : null;
      const fs = drawnIn(g, all);
      if (!fs.length && !control) continue;
      out.push(h("h4", { class: "subhead item-subhead", "data-item-group": g.heading, text: g.heading }), control, ...fs);
    }
    // The keys no group names (the item's name and kind) come first, then
    // where the in-force file holds the item, then the groups.
    const rest = shown.filter((f) => !placed.has(f.key));
    return [...rest, own.inforceLine || null, ...out];
  };
  const draw = () => {
    const legacy = schema.some((f) => f.legacy && item[f.key] !== undefined) ? h("div", { class: "banner info", text: legacyBanner }) : null;
    const shown = schema.filter(visible);
    const drawn = new Set(shown.map((f) => f.key));
    const also = own.also ? alsoSet({ value: item, drawn, schema, advanced: ctx.advanced, product: ctx.product,
      edit: (keys) => itemForm(schema.filter((f) => keys.includes(f.key)), item, onChange, { ...ctx, showAll: true }) }) : null;
    fill(box, legacy, ...ordered(shown).map((f) => {
      if (f === null || f instanceof Node) return f;
      if (fixed.has(f.key) && item[f.key] !== undefined) {
        const c = choiceOptions(f).find((o) => o.value === String(item[f.key]));
        return h("div", { class: "field", "data-part": f.key }, h("div", { class: "label" }, fieldName(f, ctx.product),
          ctx.advanced ? h("span", { class: "key", text: f.key }) : null),
        h("div", { class: "fixed-value", "data-fixed": f.key, text: c ? c.label : String(item[f.key]) }));
      }
      const set = (v) => {
        if (v === null || v === undefined || v === "") delete item[f.key];
        else item[f.key] = v;
        onChange(item);
        if (schema.some((g) => g.depends_on && g.depends_on.key === f.key) || (own.itemGroups || []).some((g) => Object.values(g.needs || {}).includes(f.key))) draw();
      };
      let w;
      if (f.item) w = listEditor(f, item[f.key], set, ctx);
      else if (isVarying(f)) w = item[f.key] === undefined
        ? h("div", {}, button("+ set", () => { set([{ when: {}, value: clone(f.default) ?? null }]); draw(); }, "small link"))
        : variesEditor(f, item[f.key], set, ctx);
      else w = field(f, item[f.key], set, own.itemPlace ? { ...ctx, tableKey: own.itemPlace + "." + f.key } : ctx);
      const wide = f.item || /vector|yaml|ref|crediting/.test(f.kind);
      return h("div", { class: "field" + (wide ? " wide" : ""), "data-part": f.key }, h("div", { class: "label" }, fieldName(f, ctx.product),
        tags[f.key] ? h("div", { class: "small muted ptag", text: tags[f.key] }) : null,
        ctx.advanced ? h("span", { class: "key", text: f.key }) : null,
        item[f.key] !== undefined && !f.prefill ? button("clear", () => { set(null); draw(); }, "link small") : null), w,
      f.help ? h("div", { class: "help", text: f.help }) : null);
    }), also);
  };
  draw();
  return box;
}

// summaryOf is an item's one-line summary: its choice fields, then its first
// few other values.
function summaryOf(schema, item) {
  const parts = [];
  for (const f of schema) {
    if (f.key === "name" || item[f.key] === undefined) continue;
    let v = item[f.key];
    if (isVarying(f)) v = one(v) !== undefined ? one(v) : "varies";
    if (typeof v === "object") v = Array.isArray(v) ? "[" + v.slice(0, 4).join(", ") + (v.length > 4 ? ", …" : "") + "]" : v.name || "…";
    const c = f.kind === "choice" && choiceOptions(f).find((o) => o.value === String(v));
    if (c) v = c.label;
    parts.push(fieldName(f) + " " + v);
    if (parts.length >= 4) break;
  }
  return parts.join(" · ");
}

// heldBy counts the records holding an item, for the lists records name.
function heldBy(f, name, ctx) {
  const leaf = f.key.slice(f.key.lastIndexOf(".") + 1);
  const s = ctx.summary;
  if (!s || !s.held_by || !(leaf in s.held_by || leaf === "strategies" || leaf === "riders") || !name) return null;
  if (!s.records) return null;
  const n = (s.held_by[leaf] || {})[name] || 0;
  return h("span", { class: "held" + (n ? "" : " none"), text: n ? `held by ${n} record${n === 1 ? "" : "s"}` : "not held by any record" });
}

// listEditor draws a list field. ctx may give the open row's body
// (itemBody(schema, item, onChange, ctx), in place of itemForm: a list with
// a form of its own, the secondary guarantees), the add button's label
// (addLabel), the kind question's title (kindTitle), and startItem(item,
// items), filling a new item's values once its kind is chosen.
export function listEditor(f, value, onChange, ctx) {
  if (f.shape === "block") {
    const item = clone(value) || {};
    return h("div", { class: "item" }, h("div", { class: "ibody" }, itemForm(f.item, item, (it) => onChange(clone(it)), { ...ctx, also: true })));
  }
  if (f.shape === "v_list") {
    // A list that can vary by policy: the varies-by editor over lists.
    return variesEditor({ ...f, kind: "v_items" }, value, onChange, { ...ctx, listOf: f });
  }
  const items = Array.isArray(value) ? clone(value) : [];
  const open = new Set();
  const box = h("div", { class: "list", "data-list": f.key });
  // (A pick landing in a list drawn again since from newer items, in the same
  // drawing of the form, would write the items as they were then.)
  const emit = () => {
    const f1 = ctx.form;
    if (pickLanding() && !box.isConnected && !(f1?.drawn && f1.drawn() !== f1)) return losePick(fieldName(f, ctx.product));
    onChange(clone(items));
  };
  const kf = kindFieldOf(f);
  let dragFrom = -1;
  // The read-back (f.described): each item's words, asked when its row is
  // drawn and, debounced, after each change; put in its row without
  // drawing it again (a box being typed in keeps its focus).
  const words = new WeakMap(); // by item
  const timers = {};
  const describe = async (i) => {
    const it = items[i];
    const r = await api.describe(ctx.product || "", f.key, it, i, ctx.docPath).catch(() => null);
    if (!r || items[i] !== it) return;
    words.set(it, r);
    fillWords(i);
  };
  const describeSoon = (i) => { if (!f.described) return; clearTimeout(timers[i]); timers[i] = setTimeout(() => describe(i), 150); };
  const fillWords = (i) => {
    const row = box.querySelector(`:scope > .item[data-index="${i}"]`);
    const w = words.get(items[i]);
    if (!row || !w) return;
    const sum = row.querySelector(":scope > .ihead .sum");
    if (sum) sum.textContent = w.summary || w.sub || "";
    const rb = row.querySelector(":scope > .ibody > [data-item-readback]");
    if (!rb) return;
    row.querySelectorAll(":scope > .ibody [data-readback-err]").forEach((e) => e.remove());
    const loose = [];
    for (const e of w.errors || []) {
      const part = e.key ? row.querySelector(`:scope > .ibody > .fields > [data-part="${CSS.escape(e.key)}"]`) : null;
      if (part) part.append(h("div", { class: "errtext", "data-readback-err": "", text: e.message }));
      else loose.push(e.message);
    }
    fill(rb, w.text || "The item reads back here once it is complete.", ...loose.map((m) => h("div", { class: "errtext", "data-readback-err": "", text: m })));
    rb.classList.toggle("pending", !w.text);
  };
  const nameOf = (it, i) => it.name || (f.item[0] && it[f.item[0].key]) || `item ${i + 1}`;
  // landed draws the item's open row again: a pick just landed from the row
  // drawn before (closed, moved or opened again since) is not in the one shown.
  // Text being typed in it is kept as typed ("0.0" on the way to 0.05).
  const landed = (it) => {
    const i = items.indexOf(it), old = box.children[i], at = document.activeElement;
    if (!open.has(i)) return;
    const alike = (row) => [...row.querySelectorAll("input")].filter((x) => x.getAttribute("aria-label") === at.getAttribute("aria-label"));
    const typing = old.contains(at) && at.matches("input") ? { n: alike(old).indexOf(at), text: at.value, sel: [at.selectionStart, at.selectionEnd] } : null;
    old.replaceWith(rowOf(it, i));
    fillWords(i);
    const same = typing && alike(box.children[i])[typing.n];
    if (!same) return;
    same.focus();
    if (same.type !== "text") return;
    if (same.value !== typing.text) {
      same.value = typing.text;
      // (Heard once the pick's own write is over; a box read as it is left has
      // had no change of its own.)
      setTimeout(() => same.dispatchEvent(new Event("input", { bubbles: true })), 0);
      same.addEventListener("blur", () => same.dispatchEvent(new Event("change", { bubbles: true })), { once: true });
    }
    same.setSelectionRange(...typing.sel);
  };
  const rowOf = (it, i) => {
      const name = nameOf(it, i);
      const row = h("div", { class: "item", draggable: true, "data-index": i, "data-item": String(name),
        ondragstart: () => { dragFrom = i; row.classList.add("dragging"); },
        ondragend: () => row.classList.remove("dragging"),
        ondragover: (e) => { e.preventDefault(); row.classList.add("dropover"); },
        ondragleave: () => row.classList.remove("dropover"),
        ondrop: (e) => { e.preventDefault(); row.classList.remove("dropover"); if (dragFrom >= 0 && dragFrom !== i) { const [x] = items.splice(dragFrom, 1); items.splice(i, 0, x); emit(); draw(); } } },
      h("div", { class: "ihead", onclick: (e) => { if (e.target.closest("button")) return; open.has(i) ? open.delete(i) : open.add(i); draw(); } },
        h("span", { class: "handle", text: "⋮⋮", "aria-hidden": "true" }), h("span", { class: "name", text: String(name) }),
        h("span", { class: "sum", text: f.described ? (words.has(it) && (words.get(it).summary || words.get(it).sub)) || "" : summaryOf(f.item, it) }), heldBy(f, it.name, ctx),
        i > 0 ? button("↑", () => { [items[i - 1], items[i]] = [items[i], items[i - 1]]; emit(); draw(); }, "x", { "aria-label": "move " + name + " up" }) : null,
        i < items.length - 1 ? button("↓", () => { [items[i + 1], items[i]] = [items[i], items[i + 1]]; emit(); draw(); }, "x", { "aria-label": "move " + name + " down" }) : null,
        button("Duplicate", () => { const c = clone(it); if (c.name) c.name = copyName(c.name, items); items.splice(i + 1, 0, c); open.clear(); open.add(i + 1); emit(); draw(); }, "small"),
        button("Remove", async () => {
          const ok = await modal({ title: "Remove " + name + "?", body: h("p", { text: "It is removed from the file when you save." }), actions: [{ label: "Cancel" }, { label: "Remove", primary: true, value: true }] });
          if (ok) { items.splice(i, 1); open.clear(); emit(); draw(); }
        }, "small")),
      open.has(i) ? h("div", { class: "ibody" },
        (ctx.itemBody || itemForm)(f.item, it, () => { emit(); describeSoon(items.indexOf(it)); if (pickLanding() && !row.isConnected) landed(it); }, { ...ctx, itemBody: null, fixedKeys: kf ? [kf.key] : null, itemGroups: f.item_groups, also: true, inforceLine: inforceLine(f, it, ctx),
          // The item's place, as a table page names a key inside it (TB3).
          itemPlace: (ctx.itemPlace ? ctx.itemPlace + "." : "") + f.key + "[" + i + "]" }),
        f.described ? h("div", { class: "readback pending", "data-item-readback": String(name) }) : null) : null);
      ownedBy(row, { item: it, has: () => items.includes(it), name: () => String(nameOf(it, i)) });
      return row;
  };
  // A list the file leaves to its base: added to there (baselists.go).
  const from = !ctx.itemPlace && !items.length && ctx.baseList && ctx.baseList(f.key);
  const draw = () => {
    if (from) return fill(box, h("div", { class: "row" }, h("a", { href: from.href, "data-base-list": f.key }, `Add it in ${from.name}`)));
    fill(box, ...items.map(rowOf), h("div", { class: "row" }, button(ctx.addLabel || "+ Add", async () => {
      const it = {};
      if (kf) {
        const k = await askKind(kf, ctx.kindTitle || "Add " + (fieldName(f, ctx.product) || "an item").replace(/s$/, "").toLowerCase());
        if (k === undefined) return;
        it[kf.key] = k;
      }
      if (ctx.startItem) ctx.startItem(it, items);
      for (const g of f.item) if (g.prefill && it[g.key] === undefined) it[g.key] = isVarying(g) ? [{ when: {}, value: clone(g.default) ?? 0 }] : g.options ? ((g.prefill_with || []).find((v) => g.options.includes(v)) ?? g.options[0]) : g.kind === "text" ? "" : clone(g.default) ?? null;
      items.push(it);
      open.clear();
      open.add(items.length - 1);
      emit();
      draw();
    }, "small", { "data-add": f.key }), items.length ? null : h("span", { class: "muted small", text: "None yet." })));
    if (f.described) items.forEach((it, i) => { fillWords(i); describeSoon(i); });
  };
  draw();
  return box;
}

// inforceLine is where the line's in-force file holds an item of a list a
// list group reads (the riders: "In the in-force file: code ADB01"), from
// the summary's list row, with a link to its File columns on Policies ›
// In-force file; null
// for a list no group reads, or a line with no file.
function inforceLine(f, it, ctx) {
  const leaf = f.key.slice(f.key.lastIndexOf(".") + 1);
  const row = ctx.summary && ctx.summary.lists && ctx.summary.lists[leaf];
  if (!row || !it.name) return null;
  let text;
  if (row.form === "pairs") {
    const codes = (row.codes || []).filter((d) => d.item === it.name && !d.ignored && !d.left_out).map((d) => d.value);
    text = codes.length ? `${codes.length === 1 ? "code" : "codes"} ${codes.join(", ")}` : "no code yet";
  } else if (row.form === "columns") {
    const c = (row.per_item || []).find((x) => x.item === it.name);
    text = c ? `column ${c.amount}` : "no column yet";
  } else if (row.form === "one") text = `code ${it.name}`;
  else text = "not read yet";
  // Its File columns on Policies › In-force file (the product page's link).
  const to = () => { if (ctx.inforce && ctx.inforce.openAt) ctx.inforce.openAt(leaf); };
  return h("div", { class: "small", "data-inforce-line": it.name }, h("span", { class: "muted", text: "In the in-force file: " }), h("span", { class: "mono", text }), " ",
    h("a", { href: "#", "data-inforce-row": leaf, onclick: (e) => { e.preventDefault(); to(); } }, `${row.group ? row.group.label : "Its"} row ›`));
}

// kindFieldOf is a list item's kind (a choice keyed kind), when it has one:
// Add asks for it first, and it is then fixed for the item.
function kindFieldOf(f) {
  return (f.item || []).find((g) => g.key === "kind" && g.kind === "choice" && (g.options || g.choices)) || null;
}

// askKind asks which kind a new item is: each kind's plain name and its
// one line (the kind field's choices); resolves to the kind, or undefined
// when canceled.
export async function askKind(kf, title) {
  const opts = kf.choices && kf.choices.length ? kf.choices.map((c) => ({ value: c.id, label: c.label, description: c.description || "" }))
    : choiceOptions(kf).map((o) => ({ ...o, description: "" }));
  let chosen = opts[0].value;
  const body = kindPick(opts, (v) => { chosen = v; });
  const ok = await modal({ title, body, actions: [{ label: "Cancel" }, { label: "Add", primary: true, value: true }] });
  return ok ? chosen : undefined;
}

// kindPick is the kind chooser's rows (UI04 §5): one row per kind, its
// name over a muted line, the whole row clickable, the first chosen;
// onChange(value) hears a pick. Shared by Add rider, Add a guarantee and
// New asset class's class type (newdialog.js).
export function kindPick(opts, onChange) {
  return h("div", { class: "kind-pick", role: "radiogroup", "aria-label": "Kind" },
    opts.map((o, i) => h("label", { class: "kind-opt", "data-kind": o.value },
      h("input", { type: "radio", name: "kind-pick", value: o.value, checked: i === 0, onchange: () => onChange(o.value) }),
      h("span", { class: "kind-text" }, h("span", { class: "kind-name", text: o.label }), o.description ? h("span", { class: "kind-desc", text: o.description }) : null))));
}

// copyName is a duplicate's name: NAME_COPY, else NAME_COPY2, ..., one no
// item of the list has.
function copyName(name, items) {
  const taken = new Set(items.map((x) => x.name));
  let n = name + "_COPY";
  for (let k = 2; taken.has(n); k++) n = name + "_COPY" + k;
  return n;
}

registerEditor("list", listEditor);

// A list varying by policy: each rule's value is a list of items.
import { register } from "./ui.js";
register("v_items", (def, value, onChange, ctx) => listEditor({ ...ctx.listOf, shape: "list" }, value, onChange, ctx));

// A name -> value map that can vary (an IUL's default premium allocation,
// a bonus declared from a date): one map for every policy. Its help is the
// field's own (def.help, on its row), never a note written here.
register("v_item_list", (def, value, onChange, ctx) => {
  const m = one(value);
  return field({ ...def, kind: "map" }, m || {}, (x) => onChange(Object.keys(x).length ? [{ when: {}, value: x }] : null), ctx);
});
