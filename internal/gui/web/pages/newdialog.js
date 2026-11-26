// pages/newdialog.js: the one New dialog that New product (newproduct.js)
// and New asset class (classes.js) open: a type, the name (askName), and
// how its assumptions start (blank, a copy of another's, or based on
// another's: a file that extends it), the "from" choice shown for the last
// two. Each caller gives its types, its own questions (before the name, and
// after it above Assumptions), its starts and where each start may come
// from; it writes the files itself once the dialog returns.

import { h, field, fill } from "../ui.js";
import { askName } from "../model.js";
import { kindPick } from "../lists.js";

// newDialog(o) asks for a new item: o.title, o.taken (names in use),
// o.placeholder; o.typeLabel and o.types ([{id, label, description}]), drawn
// as a dropdown with the chosen type's description under it (o.typeHelpId
// its id), or, with o.typeRows, as the kind chooser's rows (name over a
// muted line, lists.js kindPick); o.onType(type) hears a change; o.before
// (questions after the type) and o.after (questions after the name, above
// Assumptions); o.starts (the start choices, "blank" first; or a function
// of the type chosen), o.sources(start)
// the "from" options a start offers (o.fromLabel their field's name),
// o.rule the name's rule when not NAME ({re, why}: an asset class's),
// o.from the first one chosen, o.start the start first chosen ("blank"
// when not given), o.startHelp the help under them. Returns
// {name, type, start, from}, or null when cancelled.
export async function newDialog(o) {
  const types = o.types;
  let type = types[0].id, start = o.start || "blank", from = o.from || "";
  const desc = h("div", { class: "help", id: o.typeHelpId || null });
  // From: the options the start offers.
  const lineBox = h("div", { class: start === "blank" ? "hidden" : "" });
  const drawFrom = () => {
    const options = o.sources(start);
    if (!options.some((x) => x.value === from)) from = options.length ? options[0].value : "";
    fill(lineBox, options.length ? field({ name: o.fromLabel, kind: "choice", options }, from, (v) => (from = v)) : null);
  };
  drawFrom();
  const describe = () => (desc.textContent = (types.find((p) => p.id === type) || {}).description || "");
  describe();
  // The starts: o.starts, or o.starts(type) for the type chosen (an asset
  // class: copy of… and based on… only when a class of the type has a
  // file to start from), drawn again on a change of type.
  const startsHost = h("span", { class: "starts" });
  const drawStarts = () => {
    const list = typeof o.starts === "function" ? o.starts(type) : o.starts;
    if (!list.includes(start)) { start = list[0]; lineBox.classList.toggle("hidden", start === "blank"); }
    fill(startsHost, field({ name: "Assumptions", kind: "choice", options: list }, start, (v) => { start = v; drawFrom(); lineBox.classList.toggle("hidden", v === "blank"); }));
  };
  const typeChanged = (v) => { type = v; describe(); if (o.onType) o.onType(v); drawStarts(); drawFrom(); };
  const typeBox = o.typeRows
    ? h("div", { class: "field", id: "new-type" }, h("span", { class: "label", text: o.typeLabel }),
      kindPick(types.map((t) => ({ value: t.id, label: t.label, description: t.description || "" })), typeChanged))
    : h("div", { class: "field" }, h("span", { class: "label", text: o.typeLabel }),
      field({ name: o.typeLabel, kind: "choice", choices: types }, type, (v) => { type = v; describe(); if (o.onType) o.onType(v); }), desc);
  if (typeof o.starts === "function") drawStarts();
  const before = [typeBox, ...(o.before || [])];
  const after = [...(o.after || []), h("div", { class: "field" }, h("span", { class: "label", text: "Assumptions" }),
    typeof o.starts === "function" ? startsHost : field({ name: "Assumptions", kind: "choice", options: o.starts }, start, (v) => { start = v; drawFrom(); lineBox.classList.toggle("hidden", v === "blank"); }),
    lineBox,
    h("div", { class: "help", text: o.startHelp }))];
  const n = await askName({ title: o.title, taken: o.taken, placeholder: o.placeholder, before, after, reserved: o.reserved, why: o.why, rule: o.rule });
  if (!n) return null;
  return { name: n, type, start, from };
}
