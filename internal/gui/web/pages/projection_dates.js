// pages/projection_dates.js: the projection page's Dates, in kit rows
// (PJ3a, D3, P4): this projection's own valuation date, projection horizon
// and cash flow timing, plain fields, each a value of this projection's
// own file and of no other. A blank says what it means in the field.
// Time step, read only, only with Advanced on (every projection is
// monthly).

import { h, field } from "../ui.js";
import { shell } from "../shell.js";
import { kgroup, row } from "../kit.js";
import { DATE_KEYS } from "./projection_model.js";
import { projectionSection } from "./projection_sections.js";

// UNITS: the unit beside a field the schema gives none. ORDER: the rows'.
const UNITS = { horizon_years: "years" };
const ORDER = ["valuation_date", "horizon_years", "cash_flow_timing", "time_step"];

projectionSection("dates", {
  title: "Dates", card: "dates-card",
  ids: () => ["dates-card", ...DATE_KEYS.map((k) => "field-" + k)],
  create(ctx) {
    const { pm, schema } = ctx;
    const defs = ORDER.map((k) => schema.kinds.projection.fields.find((f) => f.key === k)).filter((f) => f && DATE_KEYS.includes(f.key));
    const box = h("div", { class: "kgroups" });
    // dateRow: the field, the help its small print; the value this
    // projection's own (blank: the field's blank meaning or default).
    const dateRow = (f) => {
      if (f.key === "time_step") {
        const r = row(f.name, h("span", { class: "val", text: "Monthly" }), { note: f.help || null, key: f.key, dim: true });
        r.id = "field-" + f.key;
        return r;
      }
      const def = { ...f, unit: f.unit || UNITS[f.key] || "" };
      const value = pm.dateOf(f.key) ?? null;
      const r = row(f.name, field(def, value, (v) => pm.setDate(f.key, v === "" ? null : v), { ...pm.ctxProj, kit: true }), { note: f.help || null, key: f.key });
      r.id = "field-" + f.key;
      return r;
    };
    const drawDates = () => {
      box.replaceChildren(kgroup("Dates", defs.filter((f) => f.section !== "Advanced" || shell.advanced).map(dateRow)) || "");
    };
    ctx.drawDates = drawDates;
    return { draw: () => { drawDates(); return [box]; } };
  },
});
