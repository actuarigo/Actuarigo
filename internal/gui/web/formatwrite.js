// formatwrite.js: writing a file format (the layout wizard's save path)
// from an input page's source field, the pieces the product page's link
// (pages/policies.js, a line's in-force format) and the asset class page's
// (pages/classes.js, a class's holdings format) both use: the format opened
// and changed, the file's columns as the save checks them, the save, and a
// field's spec when it is read from a column.

import { api } from "./api.js";
import { shell } from "./shell.js";
import { h, modal } from "./ui.js";
import { isCoded } from "./pages/codedfields.js";

// openFormat opens the format at path and changes it (edit(L), on its
// state; L.fields always an object): the state to save.
export async function openFormat(path, edit) {
  const opened = await api.layoutOpen(path);
  const L = opened.layout;
  L.fields = L.fields || {};
  edit(L);
  return L;
}

// sniffColumns are a file's columns from its sniff, as the save checks
// them ([] without a sniff).
export const sniffColumns = (sniffed) => (sniffed ? sniffed.columns.map((c) => ({ name: c.name, start: c.start, length: c.length })) : []);

// saveFormat saves a format's state L at path (edit: over the file there;
// sample: the data file it is checked against, "" for none; restore: an
// asset class page's save, where a field put back plainly to the column it
// had takes back its code table, scale and blank, columnmemory.go): false,
// said in a banner, when it is not saved.
export async function saveFormat({ path, edit, sample, columns, layout, restore }) {
  const r = await api.layoutSave({ path, edit, sample, product: "", columns, layout, restore_columns: !!restore }).catch((e) => ({ error: e.message }));
  if (!r || r.error || (restore && r.ok !== true)) {
    shell.banner("bad", "Not saved:", [r?.error || "The format save was not confirmed. Try again."]);
    return false;
  }
  return true;
}

// confirmMove asks before a column read for another field (other, its
// name) is read for this one (name): true moves it, "both" reads it for
// both, false leaves it.
export const confirmMove = (col, other, name) => modal({ title: "Move the column?", body: h("p", { id: "move-column", text: `${col} is read for ${other}. Read it for ${name} instead? ${other} is then not mapped.` }),
  actions: [{ label: "Cancel" }, { label: "Read it for both", value: "both" }, { label: "Move it", primary: true, value: true }] });

// columnSpec is field f's spec read from column col, from its spec now
// (old: kept when it already reads col, so its code table, scale and
// blank stay): the column, a date's format from the sniff, no code table
// on a coded field newly read from a column.
export function columnSpec(old, col, f, sniffed) {
  const sp = { ...old, column: col };
  delete sp.value; delete sp.position; delete sp.start; delete sp.length; delete sp.columns; delete sp.value_list;
  if (f && f.kind === "date" && !sp.date_format) {
    const c = sniffed && sniffed.columns.find((x) => x.name === col);
    if (c && c.dates && c.dates.length) sp.date_format = c.dates[0];
  }
  if (f && isCoded(f) && !old.column) delete sp.values;
  return sp;
}
