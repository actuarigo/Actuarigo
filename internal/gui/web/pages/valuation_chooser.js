// pages/valuation_chooser.js: the valuation pages' choosers (IP2a §2.2;
// IP2b's Cohorts and Disclosures draw them too): a line with its label and
// one or more fields, each the kit's menu field on the server's entries
// ({value, label, indent, heading}: a heading quiet, an entry under the
// one before it indented, the one chosen ticked). Every entry and word is
// the server's.
import { h } from "../ui.js";
import { menuField } from "../kit.js";

// choiceField is the field id (its aria-label label) on the entries list,
// on the one chosen; pick(value) on a pick; search a search box at the
// menu's top, its placeholder.
export function choiceField(id, label, list, on, pick, search) {
  // An entry's value: "" where the server gives none (Cohorts' Every block).
  const val = (c) => c.value || "";
  const items = () => list.map((c) => (c.heading ? { heading: c.label } : { value: val(c), label: (c.indent ? " " : "") + c.label, on: val(c) === on }));
  const text = (list.find((c) => !c.heading && val(c) === on) || {}).label || "";
  return menuField({ id, label, value: on, text, items, pick, name: id, search });
}

// chooserLine is the line: its label and its fields (null ones left out).
export const chooserLine = (attrs, label, ...fields) => h("div", { class: "chooser vfor", ...attrs }, h("span", { class: "vfor-label", text: label }), ...fields);

// chosenIn is the value of the entry of list whose address names what
// query names under keys (entity, block, treaty: each the same, or both
// none); "" when no entry does.
export function chosenIn(list, query, keys) {
  const same = (c) => { const p = new URLSearchParams(c.value || ""); return keys.every((k) => (p.get(k) || "") === (query.get(k) || "")); };
  return ((list || []).find((c) => !c.heading && same(c)) || {}).value || "";
}
