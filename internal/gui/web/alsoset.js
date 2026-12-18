// alsoset.js: the "Also set in the file" footer any block can end with
// (SPEC_V0b): the keys its value holds that the block does not draw,
// listed by name with their values in words, read only. With Advanced on, the
// caller's editor shows them editable through the generic form; off, a
// link turns Advanced on. Extracted from the strategy page.

import { h, button, choiceOptions } from "./ui.js";
import { shownValue, fieldName } from "./form.js";

// alsoSet({value, drawn, schema, advanced, edit, product}): the footer, or
// null when the block draws every key value holds. drawn is a Set of the
// keys drawn; schema the value's fields (keys relative to it), for names
// and values in words; edit(keys), with Advanced on, is the element that
// edits them (none: the footer only lists them).
export function alsoSet({ value, drawn, schema, advanced, edit, product }) {
  if (!value || typeof value !== "object") return null;
  const keys = Object.keys(value).filter((k) => !drawn.has(k) && value[k] !== undefined && value[k] !== null);
  if (!keys.length) return null;
  const defOf = (k) => (schema || []).find((f) => f.key === k);
  // Each key in the page's words: its field's name (else the key's last
  // part as words) and its value, a choice by its option's label; never
  // the key itself.
  const words = (k) => String(k).split(".").pop().replace(/_/g, " ");
  const entry = (k) => {
    const f = defOf(k);
    const opt = f && (f.choices || f.options) ? choiceOptions(f).find((o) => o.value === String(value[k])) : null;
    const v = opt ? opt.label : f ? shownValue(f, value[k]) : typeof value[k] === "object" ? JSON.stringify(value[k]) : String(value[k]);
    return h("span", { class: "also-item", "data-also-key": k }, (f ? fieldName(f, product) : words(k)) + " ",
      h("span", { class: "muted", text: v.length > 60 ? v.slice(0, 59) + "…" : v }));
  };
  const items = [];
  keys.forEach((k, i) => { if (i) items.push("; "); items.push(entry(k)); });
  return h("div", { class: "also small", "data-also": keys.join(",") }, h("span", { class: "muted", text: "Also set in the file: " }), ...items, " ",
    advanced ? (edit ? h("div", { class: "also-edit" }, edit(keys)) : null)
      : button("Show in Advanced", () => { const a = document.querySelector("#advSwitch input"); if (a && !a.checked) a.click(); }, "link small"));
}
