// pages/valuation_savefile.js: a save_file row (IP2c §2.2), any basis's:
// a button that writes a file the server makes (a blank file to fill in)
// to where the user chooses: the folder browser on the row's folder with
// the name the server offers, then POST /api/valuation/save-file. The
// server's one line says what went where, with Show in folder, beneath
// the row. Registered as a row kind (valuation_kinds.js).
import { h, pickFile } from "../ui.js";
import { api } from "../api.js";
import { formula } from "../kit.js";
import { rowKind } from "./valuation_kinds.js";

rowKind("save_file", (r, v) => {
  const at = r.value || {};
  // The server's line goes beneath the row, so the row keeps its label
  // readable however long the folder's path (it wraps there).
  const said = h("span", { "data-saved-file": "" });
  const line = formula(said);
  line.classList.add("hidden"); // shown once a file is saved
  const save = async () => {
    const to = await pickFile({ start: at.dir, title: r.action_label.replace(/…$/, ""), name: at.name, action: "Save" });
    if (!to) return;
    const done = await api.valuationSaveFile(v.name, r.input, to.dir, to.name).catch(() => null);
    if (!done) return; // the server's reason is in the banner
    said.replaceChildren(h("span", { text: done.words + " " }),
      h("button", { type: "button", class: "kblink", "data-saved-show": "", text: "Show in folder", onclick: () => api.reveal(done.file) }));
    line.classList.remove("hidden");
  };
  const el = v.row(r.label, h("span", { class: "val" }, h("button", { type: "button", class: "link", "data-save-file": r.input, onclick: save, text: r.action_label })),
    { note: r.small || null, key: r.input });
  return [el, line];
});
