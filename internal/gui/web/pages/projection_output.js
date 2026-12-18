// pages/projection_output.js: the projection page's Output, in kit rows
// (PJ3c). Output: the output folder, a file row (Browse picks a folder,
// written relative to the run file when it is under the run file's
// folder). What the run writes, only with Advanced on: Policy summary,
// Detail for policies, Load report and Seriatim. With Advanced on, each
// row shows its file key after its label.

import { h, fill, pickFile, resolvePath, switchInput } from "../ui.js";
import { shell } from "../shell.js";
import { kgroup, row, fileRow, keyed, sourceField } from "../kit.js";
import { relTo } from "../ratetable.js";
import { projectionSection } from "./projection_sections.js";

// OUTPUT_KEYS are what the run writes, under the output folder with
// Advanced on; the rest of the run file's Advanced keys are Advanced's.
export const OUTPUT_KEYS = ["policy_summary", "detail", "load_report", "seriatim"];

// NOTES: a row's small print where the field's help is not it.
const NOTES = { detail: "Month-by-month detail for these policies", seriatim: "Project every record on its own, with no grouping" };

projectionSection("output", {
  title: "Output", card: "output-card",
  ids: () => ["output-card", "field-out", ...OUTPUT_KEYS.map((k) => "field-" + k)],
  create(ctx) {
    const { pm, rv, runF, runDir } = ctx;
    const box = h("div", { class: "kgroups" });
    const set = (k, v) => { rv[k] = v; pm.touch("run"); };
    const outRow = () => fileRow({ id: "field-out", key: "out", label: keyed(runF.out.name, "out", shell.advanced), title: runF.out.name,
      value: rv.out ? resolvePath(runDir, rv.out) : "", name: rv.out || "", start: runDir,
      browse: (start) => pickFile({ start, mode: "dir", title: runF.out.name }),
      onPick: (p) => { set("out", relTo(runDir, p)); draw(); } });
    // writesRow: one of what the run writes, by its kind.
    const writesRow = (k) => {
      const f = runF[k];
      const v = rv[k] ?? (f.defaulted ? f.default : "");
      let control;
      if (k === "detail") {
        control = sourceField({ name: f.name, value: v || "", text: true, placeholder: "Policy IDs, or all",
          onValue: (t) => set(k, t.trim() || null) });
      } else control = switchInput(f.name, v === true || v === "true", (on) => set(k, on));
      const r = row(keyed(f.name, k, shell.advanced), control, { note: NOTES[k] || null, key: k });
      r.id = "field-" + k;
      return r;
    };
    const draw = () => fill(box, kgroup("Output", outRow()), shell.advanced ? kgroup("What the run writes", OUTPUT_KEYS.map(writesRow)) : null);
    return { draw: () => { draw(); return [box]; } };
  },
});
