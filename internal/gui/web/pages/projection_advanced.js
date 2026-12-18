// pages/projection_advanced.js: the projection page's Advanced, drawn only
// with Advanced on, in kit rows (PJ3c, P12): the run file's Advanced keys
// but what it writes (Output's) and the scenarios to run (Scenarios'), in
// the menus' order, each a kit row by its kind (the files the run reads
// and the result store file rows, the worker count a whole number, Skip
// bad records today's Yes/No), each showing its file key after its label;
// then the model's Created with, read only, when the model has it. Open
// another run file… is the footer's, before Reset.

import { api } from "../api.js";
import { h, fill, field, pickFile, resolvePath, button } from "../ui.js";
import { kgroup, row, fileRow, numRow, keyed } from "../kit.js";
import { relTo } from "../ratetable.js";
import { runFields } from "./projection_model.js";
import { projectionSection, ITEM } from "./projection_sections.js";
import { OUTPUT_KEYS } from "./projection_output.js";

// advancedKeys are the run file's Advanced keys this section draws.
const advancedKeys = (schema) => runFields(schema, ITEM, true).filter((k) => k !== "scenarios" && !OUTPUT_KEYS.includes(k));

// FOLDERS: the path keys that name a folder, not a file. CLEARS: the path
// keys whose blank means something (none), so a Clear link follows Browse.
const FOLDERS = ["store"];
const CLEARS = ["sensitivities", "store"];

projectionSection("advanced", {
  title: "Advanced", card: "advanced-card", advanced: true,
  ids: (schema) => ["advanced-card", "created-with", "field-created_with", ...advancedKeys(schema).map((k) => "field-" + k)],
  create(ctx) {
    const { pm, pv, rv, runF, schema, runPath, runDir } = ctx;
    const box = h("div", { class: "kgroups" });
    const set = (k, v) => { rv[k] = v; pm.touch("run"); };
    // advRow: one key, a kit row by its kind.
    const advRow = (k) => {
      const f = runF[k];
      const label = keyed(f.name, k, true);
      let r;
      if (/path/.test(f.kind || "")) {
        const folder = FOLDERS.includes(k);
        r = fileRow({ key: k, label, title: f.name, small: f.help || null, value: rv[k] ? resolvePath(runDir, rv[k]) : "", start: runDir,
          browse: folder ? (start) => pickFile({ start, mode: "dir", title: f.name }) : null,
          onPick: (p) => { set(k, relTo(runDir, p)); draw(); },
          extra: [CLEARS.includes(k) && rv[k] ? button("Clear", () => { set(k, null); draw(); }, "link small", { "data-clear": k }) : null] });
      } else if (/number|integer/.test(f.kind || "")) {
        r = numRow(label, rv[k] ?? "", (x) => set(k, x), { whole: true, name: f.name, note: f.help || null, key: k, placeholder: f.default != null ? String(f.default) : "" });
      } else {
        r = row(label, field(f, rv[k] ?? (f.defaulted ? f.default : ""), (v) => set(k, v === "" ? null : v), { ...pm.ctxRun, kit: true }), { note: f.help || null, key: k });
      }
      r.id = "field-" + k;
      return r;
    };
    // Created with: the model's, read only (MF1a).
    const createdRow = () => {
      if (!pv.created_with) return null;
      const r = row(keyed(pm.projF.created_with.name, "created_with", true), h("span", { class: "val", id: "created-with", text: "Actuarigo " + pv.created_with }), { key: "created_with" });
      r.id = "field-created_with";
      return r;
    };
    const draw = () => fill(box, kgroup("Advanced", advancedKeys(schema).map(advRow), createdRow()));
    // Open another run file…: the footer's, before Reset.
    const openRun = async () => {
      const p = await pickFile({ start: runPath, title: "Run file" });
      if (!p) return;
      await api.selectRunFile(p);
      ctx.leave();
      location.hash = "#/projection";
      window.dispatchEvent(new HashChangeEvent("hashchange"));
    };
    return {
      draw: () => { draw(); return [box]; },
      foot: [{ id: "proj-open-run", label: "Open another run file…", run: openRun }],
    };
  },
});
