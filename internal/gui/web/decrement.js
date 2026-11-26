// decrement.js: one editor for every decrement (mortality, lapse, paid-up
// lapse, surrender, COI), its parts in page order: the base rates (a table,
// or rates by policy year), the Scale (× the rates, 1.00 muted until
// changed) and Addition to the rate (0 muted until changed) side by side,
// and each shape part (improvement, the shock lapse at an anniversary:
// lapse.js, the conversion, the secondary guarantee's lapse, post-level
// term) in a box of its own, an optional one with its switch first. The form gives the parts as entries (a field, or a
// feature with its fields), so improvement sits under the table it
// projects, as the page order says. The parts and their names come from the
// schema's composite and role.

import { h, switchInput, clone, isVarying } from "./ui.js";
import { registerEditor, fieldName, flat } from "./form.js";


function decrementEditor(composite, entries, values, set, ctx) {
  const box = h("div", { class: "field wide decrement", id: "composite-" + composite });
  const part = (cls, nodes) => h("div", { class: "part " + cls }, nodes);

  // A shape part with a value of its own: a switch when its value can be
  // left out (an optional key), its fields while on.
  const shape = (f) => {
    const v = values[f.key];
    const optional = !!f.group && f.group === f.key;
    if (!optional) return h("div", { class: "shape" }, ctx.fieldBox(f));
    const on = v !== null && v !== undefined;
    return h("div", { class: "shape", "data-owns": on ? null : f.key },
      h("div", { class: "row" }, switchInput(fieldName(f, ctx.product), on, (yes) => {
        set(f, yes ? (isVarying(f) ? flat(clone(f.default)) : clone(f.default)) : null);
        ctx.form.redraw();
      }), h("span", { class: "name" }, ctx.highlight ? ctx.highlight(fieldName(f, ctx.product)) : fieldName(f, ctx.product))),
      on ? ctx.fieldBox(f) : h("div", { class: "help muted small", text: f.help }));
  };

  let adjust = null; // the Scale and Addition part being filled
  for (const e of entries) {
    if (e.feature) {
      // A feature's switch, first in its box; its fields under it while on.
      const kids = e.fields.map((f) => ctx.fieldBox(f));
      box.append(part("shape", ctx.featureBlock(e.feature, kids, e.item)));
      adjust = null;
      continue;
    }
    const f = e.field;
    if (f.role === "scale" || f.role === "additive") {
      if (!adjust) box.append((adjust = part("adjust", h("div", { class: "fields pair" }))));
      adjust.firstChild.append(ctx.fieldBox(f));
      continue;
    }
    adjust = null;
    box.append(f.role === "base" ? part("base", ctx.fieldBox(f)) : part("shape", shape(f)));
  }
  return box;
}

registerEditor("composite", decrementEditor);
