// pages/valuation_choicemenu.js: a choice of one item from a list (kind
// choice_menu), any basis's, drawn with the app's dropdown, the kit's
// menuField (kit.js): the closed field reads the choice's name, or while
// blank the blank's words (r.blank) in the placeholder's muted look; a
// choice is purple, as any field off its blank. Its menu lists the blank
// first, then each choice in full (its label). The line under the label is
// the row's small print while blank, the chosen entry's own words once one
// is chosen (each choice's description, the server's: the Index scenarios
// row's set, its paths and its indices). Registered as a row kind
// (valuation_kinds.js).
import { rowKind } from "./valuation_kinds.js";
import { menuField } from "../kit.js";

rowKind("choice_menu", (r, v) => {
  const value = v.valueOf(r) ?? "";
  const options = r.options || [];
  const chosen = options.find((o) => o.value === value);
  const pick = (x) => { if (x !== value) { v.edit(r.input, x === "" ? null : x); v.draw(); } };
  const items = () => [{ label: r.blank, value: "", on: value === "" }, ...options.map((o) => ({ label: o.label, value: o.value, on: o.value === value }))];
  const field = menuField({ label: r.label, value, text: value === "" ? r.blank : chosen ? chosen.name || chosen.label : value, items, pick, name: r.input });
  field.classList.add(value === "" ? "blank" : "set");
  const small = value === "" ? r.small : chosen ? chosen.description || chosen.label : r.small;
  const el = v.row(r.label, field, { note: small || null, key: r.input });
  el.dataset.choiceMenu = r.input;
  return v.withNote(r, el);
});
