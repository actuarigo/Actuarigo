// features.js: Product features' own widget (UI01_3d,
// internal/gui/features.go): a UL's or IUL's corridor on its Death
// benefit page, GPT / Table / None, and while Table its corridor factors'
// table as a sub-row (the source field on Table). GPT's factors are the
// engine's IRC §7702(d) table: nothing is shown for them.

import { h, segmented, field } from "./ui.js";
import { registerEditor } from "./form.js";
import { kitRow } from "./premiums.js";

const word = (v) => v === "gpt" || v === "none";

// corridorRows is the corridor's rows widget (layout widget corridor_rows):
// value gpt, none or a table file. Table with no file chosen yet writes
// nothing until one is.
function corridorRows(f, value, onChange, ctx) {
  const given = value !== null && value !== undefined && value !== "";
  // A table's {file, between} (TB5) is a table too.
  const ref = value && typeof value === "object" && !Array.isArray(value) && typeof value.file === "string" ? value : null;
  let cur = ref ? ref.file : given ? String(value) : String(f.default || "gpt");
  if (word(cur.toLowerCase())) cur = cur.toLowerCase();
  let table = ref || (word(cur) ? "" : cur);
  const box = h("div", { class: "krowset", "data-corridor": "" });
  const draw = () => {
    const isTable = !word(cur);
    // A sensitivity's page (one product): Base first, the base's corridor.
    const CH = [["gpt", "GPT"], ["table", "Table"], ["none", "None"]];
    const bv = ctx.sensBase, bs = bv === null || bv === undefined || bv === "" ? String(f.default || "gpt").toLowerCase() : typeof bv === "object" ? "table" : String(bv).toLowerCase();
    const bWord = word(bs) ? bs : "table";
    const sens = ctx.sensPart && ctx.form ? ctx.sensPart("corridor", bWord, isTable ? "table" : cur, () => ctx.form.sensRevert(f.key), (CH.find(([k]) => k === bWord) || [])[1]) : null;
    const seg = segmented(f.name, CH, isTable ? "table" : cur, (v) => {
      if (v === "table") {
        cur = typeof table === "object" ? table.file : table;
        if (table) onChange(table);
      } else {
        cur = v;
        onChange(v);
      }
      draw();
    }, { sensitivity: sens && { ...sens, pick: (v) => (v === "base" ? ctx.form.sensRevert(f.key) : sens.pick(v)) } });
    const rows = [kitRow(f.name, seg)];
    if (isTable) {
      const t = field({ ...f, kind: "v_path", name: "Corridor factors" }, table, (x) => { table = x; cur = typeof x === "object" && x ? x.file : x; onChange(x); }, { ...ctx, kit: true });
      rows.push(kitRow("Corridor factors", t, { sub: true, attrs: { "data-corridor-table": "" } }));
    }
    box.replaceChildren(...rows);
  };
  draw();
  return box;
}

registerEditor("corridor_rows", corridorRows);
