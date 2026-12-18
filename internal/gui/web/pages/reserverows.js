// pages/reserverows.js: a product's reserve method rows (PJ2b), the top of
// its Valuation settings: Reserve in projections (the method, the kit's
// dropdown; with Present value of cash flows, scaling the opening reserve
// to the ledger and what to do for a group the ledger lacks) and Legacy
// US statutory reserve (its settings file, the kit's file row, Browse and
// Clear). They are
// the product's entry in the model's file, as its in-force file is: saved
// with saveLines by the page's Save. Which methods the product can use,
// and what the settings file's row says, is the server's
// (api.productReserve: each method's CheckLine); the page keeps no list.
// A linked new-sales line's are its parent's, shown, not edited.
import { api } from "../api.js";
import { shell } from "../shell.js";
import { h, fill, switchInput, segmented, pickFile, resolvePath, editText, toast, button } from "../ui.js";
import { kgroup, row, formula, note, menuField, fileRow } from "../kit.js";
import { saveLines } from "./assumptions.js";

// KEYS are the product's reserve keys in the model's file.
const KEYS = ["reserve_method", "reserve_anchor", "reserve_anchor_missing_groups", "statutory_basis"];
const METHOD_SMALL = "What a projection holds as this product's reserve";
const STAT_SMALL = "Read by the Legacy US statutory method and by a US statutory valuation";
const VALUATION_LINE = "A valuation uses its own method, whatever is picked here.";
const PV = "pv_cash_flows";
const LEGACY = "us_stat";

// relToDir writes an absolute path relative to dir when it is under it.
const relToDir = (dir, p) => (p && p.startsWith(dir.replace(/[\\/]$/, "") + "/") ? p.slice(dir.replace(/[\\/]$/, "").length + 1) : p);

// reserveRows is the rows' box for line of the model m. opts.red(text) is
// the page's one red line (readiness): the settings file when it cannot
// be found or read, "" for none. Returns {at() (the box, drawn afresh),
// save() (false when the model's file was not saved), dirty()}.
export function reserveRows(m, line, opts = {}) {
  const box = h("div", { class: "reserve-rows", id: "product-reserve" });
  const pick = (l) => Object.fromEntries(KEYS.map((k) => [k, l[k] || ""]));
  let saved = pick(line);
  let draft = { ...saved };
  let info = null;
  const parent = line.new_sales_of ? m.lines.find((l) => l.name === line.new_sales_of) : null;

  const red = () => opts.red && opts.red(info && info.statutory && info.statutory.error ? info.statutory.error : "");
  // The first answer draws the rows: a route landing on one of them
  // (?s=statutory-basis, a table's Used by or the search) lands then.
  const ask = (picked) => api.productReserve(line.name, picked).then((r) => {
    const first = !info;
    info = r; red(); draw();
    if (first && box.isConnected) shell.land();
  }, () => {});
  const dirty = () => KEYS.some((k) => draft[k] !== saved[k]);
  const edit = (patch) => {
    Object.assign(draft, patch);
    if (draft.reserve_method !== PV) draft.reserve_anchor = "";
    if (!draft.reserve_anchor) draft.reserve_anchor_missing_groups = "";
    shell.setDirty(true);
    draw();
  };
  const labelOf = (v) => {
    const all = [...((info && info.methods) || []), ...((info && info.refused) || [])];
    const c = all.find((x) => x.value === v);
    return c ? c.label : v || "None";
  };

  // methodRows: the method, its sub-rows, the valuation's line.
  const methodRows = () => {
    const v = draft.reserve_method;
    const refused = ((info && info.refused) || []).find((x) => x.value === v && v);
    const field = menuField({ id: "reserve-method", label: "Reserve method", value: v, text: labelOf(v), name: "reserve-method",
      items: () => ((info && info.methods) || []).map((c) => ({ label: c.label, value: c.value, small: c.small || null, on: c.value === v })),
      pick: (x) => { if (x !== draft.reserve_method) edit({ reserve_method: x }); } });
    const rows = [row("Reserve method", field, { note: refused ? refused.small : METHOD_SMALL, key: "reserve_method" })];
    if (v === PV) {
      const sw = switchInput("Scale the opening reserve to the ledger", draft.reserve_anchor === "ledger", (on) => edit({ reserve_anchor: on ? "ledger" : "" }));
      sw.id = "reserve-anchor";
      rows.push(row("Scale the opening reserve to the ledger", sw, { sub: true, key: "reserve_anchor" }));
      if (draft.reserve_anchor) {
        rows.push(row("A group the ledger lacks", segmented("A group the ledger lacks", [["error", "Stops the run"], ["unscaled", "Left unscaled"]],
          draft.reserve_anchor_missing_groups || "error", (x) => edit({ reserve_anchor_missing_groups: x === "error" ? "" : x }), { idPrefix: "reserve-missing" }),
        { sub: true, key: "reserve_anchor_missing_groups" }));
      }
    }
    rows.push(formula(VALUATION_LINE));
    return rows;
  };

  // statRows: the settings file (Edit as text with Advanced on), and the
  // program's refusal of a file it reads but does not understand.
  const statRows = () => {
    const v = draft.statutory_basis;
    const abs = v ? resolvePath(m.dir, v) : "";
    const st = info && info.statutory;
    const asText = shell.advanced && v && !(st && st.error) ? button("Edit as text", async () => {
      const res = await editText(abs, "statutory_basis");
      if (!res) return;
      toast(res.ok ? "Saved" : "Saved, but the settings file does not load");
      ask(draft.statutory_basis);
    }, "link", { "data-edit-text": "statutory_basis" }) : null;
    // Clear names no settings file (None).
    const clear = v ? button("Clear", () => { edit({ statutory_basis: "" }); ask(""); }, "link", { "data-clear": "statutory_basis" }) : null;
    const el = fileRow({ id: "statutory-basis", key: "statutory_basis", label: "Settings file", small: STAT_SMALL, value: v, none: "None",
      title: "Legacy US statutory settings file", start: m.dir, extra: [clear, asText],
      browse: (start) => pickFile({ start: start === v ? abs : start, title: "Legacy US statutory settings file" }),
      onPick: (path) => { edit({ statutory_basis: relToDir(m.dir, path) }); ask(draft.statutory_basis); } });
    return [el, st && st.note ? formula(st.note) : null];
  };

  // linkedRows: a linked new-sales line's, its parent's, read only.
  const linkedRows = () => {
    const as = "As " + parent.name + ", whose new sales these are";
    return [kgroup("Reserve in projections", row("Reserve method", h("span", { class: "val", id: "reserve-method", text: labelOf(parent.reserve_method || "") }), { note: as }), formula(VALUATION_LINE)),
      info && info.legacy ? kgroup("Legacy US statutory reserve", row("Settings file", h("span", { class: "val", text: parent.statutory_basis || "None" }), { note: as })) : null];
  };

  const draw = () => {
    if (!info) { fill(box); return; }
    if (parent) { fill(box, ...linkedRows()); return; }
    const unvetted = draft.reserve_method === LEGACY ? note("muted", m.schema.unvetted_note) : null;
    if (unvetted) unvetted.dataset.unvetted = "";
    fill(box, unvetted, kgroup("Reserve in projections", ...methodRows()), info.legacy ? kgroup("Legacy US statutory reserve", ...statRows()) : null);
  };

  ask();
  return {
    at: () => { draw(); return box; },
    dirty,
    // save writes the draft to the line's entry in the model's file
    // (blank keys left out). Publish only the acknowledged settings.
    async save() {
      if (parent || !dirty()) return true;
      const submitted = { ...draft };
      const apply = (target) => {
        for (const k of KEYS) if (submitted[k]) target[k] = submitted[k]; else delete target[k];
        return target;
      };
      if (!(await saveLines(m, m.lines.map(l => l === line ? apply({ ...l }) : l)))) return false;
      apply(line);
      saved = submitted;
      return true;
    },
  };
}
