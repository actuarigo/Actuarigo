// facecash.js: the traditional life products' face amount over time
// (death_benefit, kind v_death_benefit) and cash value paid on lapse
// (cash_values, kind v_cash_value), SPEC_V1. Each is one varies-by rule's
// value, a pick-one of a few designs with only the chosen design's inputs;
// the block's read-back is the Go describers' (facecash.go). Values the
// widgets do not draw (a part's label, a greatest of inside a part) stay
// in the value and are listed under "Also set in the file".

import { h, button, field, register, fill, segmented, rangeEditor } from "./ui.js";
import { api } from "./api.js";
import { model } from "./model.js";
import { alsoSet } from "./alsoset.js";
import { leafSchedule } from "./widgets.js";
import { tablePages } from "./kit.js";
import { leafRow } from "./itempage.js";
import { losePick, pickLanding, tookAway, wasAway } from "./picker.js";

const given = (x) => x !== undefined && x !== null && x !== "";
const isObj = (v) => v !== null && typeof v === "object" && !Array.isArray(v);
// isRead: a list by policy year read per policy ({from_inforce}, {from_table}).
const isRead = (v) => isObj(v) && (given(v.from_inforce) || given(v.from_table));

// lateFor: whether a pick lands after its design was changed (now: the design
// it goes with is the one drawn; own: the widget's, told of each change by
// tookAway), though chosen again since. It is not used, and that is said.
function lateFor(name, now, own) {
  if (now && !wasAway(own)) return false;
  if (pickLanding()) losePick(name, "the design was changed");
  return true;
}

// part is one labeled input, data-part its inner key (the read-back puts
// a loader error on it).
const part = (key, label, ...body) => h("div", { class: "field", "data-part": key }, h("span", { class: "label", text: label }), ...body);

// growthNote names the in-force column the face growth rate is read from,
// with its range and the policies holding one, from the line's summary:
// "Column FACE_GROW, 0 to 0.03, 2,840 policies".
function growthNote(ctx) {
  const s = ctx.summary;
  const src = s && s.sources && s.sources.face_growth;
  const f = s && s.fields && s.fields.face_growth;
  if (!s || !s.inforce) return "The rate is each record's face growth (face_growth) in the in-force file.";
  if (!src) return "The in-force file has no face growth column: every policy's face stays level.";
  const col = String(src).replace(/^column "(.*)"$/, "column $1");
  const range = f && f.min !== undefined && f.min !== null ? (f.min === f.max ? `, ${f.min}` : `, ${f.min} to ${f.max}`) : "";
  const n = (s.records || 0) - ((f && f.blanks) || 0);
  return `${col.charAt(0).toUpperCase() + col.slice(1)}${range}, ${n.toLocaleString("en-US")} ${n === 1 ? "policy" : "policies"}`;
}

// faceAmount: Level ({face_by_policy_year: [1]}), Grows at each policy's
// rate (face_growth, with only the keys set written), or Set by policy
// year (face_by_policy_year, a multiple of the face at issue, the last
// repeating). Nothing written shows as growth with the engine's defaults
// (monthly compound), writing nothing until changed. The design chosen is
// the widget's own, so a schedule typed back to [1] stays a schedule
// until the page is drawn again.
function faceAmount(def, value, onChange, ctx) {
  const v = isObj(value) ? value : null;
  const sched = v && (Array.isArray(v.face_by_policy_year) || isRead(v.face_by_policy_year)) ? v.face_by_policy_year : null;
  let mode = sched ? (sched.length === 1 && Number(sched[0]) === 1 ? "level" : "schedule") : "growth";
  const growth = v && isObj(v.face_growth) ? { ...v.face_growth } : {};
  const copy = (x) => (Array.isArray(x) ? x.slice() : x);
  let years = sched && mode === "schedule" ? copy(sched) : [1];
  const box = h("div", { class: "facecash", "data-face": "" }), own = {};
  const emit = () => {
    if (mode === "level") return onChange({ face_by_policy_year: [1] });
    if (mode === "schedule") return onChange({ face_by_policy_year: copy(years) });
    const g = {};
    for (const k of ["basis", "step", "to_policy_year", "max_multiple"]) if (given(growth[k])) g[k] = growth[k];
    onChange({ face_growth: g });
  };
  const draw = () => {
    const pick = segmented(def.name + ": design", [
      ["level", "Level", "The face at issue for the life of the policy."],
      ["growth", "Grows at each policy's rate", "Each policy's face grows at its own rate, the face growth in the in-force file."],
      ["schedule", "Set by policy year", "The face is a multiple of the face at issue, by policy year."]], mode, (m) => { tookAway(own); mode = m; emit(); draw(); });
    let body = null;
    if (mode === "growth") {
      // A number given per policy (rules, a column, a table) is the varied
      // input, a row with its own label; one number, the plain field.
      const num = (k, name, def, help) => {
        const said = h("div", { class: "help", text: help });
        if (growth[k] === null || typeof growth[k] !== "object") return part(k, name, field({ key: k, name, ...def }, growth[k], set(k)), said);
        return h("div", { class: "field", "data-part": k }, leafRow(ctx, k, name, growth[k], (x) => { if (!lateFor(name, mode === "growth", own)) set(k)(x); }, { unit: def.unit }), said);
      };
      const set = (k) => (x) => { if (given(x)) growth[k] = x; else delete growth[k]; emit(); };
      body = h("div", { class: "fields", "data-part": "face_growth" },
        h("div", { class: "note small", "data-face-column": "", text: growthNote(ctx) }),
        part("basis", "How it grows", segmented("How it grows", [["compound", "Compound"], ["simple", "Simple"]], growth.basis || "compound", set("basis"))),
        part("step", "Applied", segmented("Applied", [["monthly", "Monthly"], ["annual", "At each anniversary"]], growth.step || "monthly", set("step"))),
        num("to_policy_year", "Stops after policy year", { kind: "integer" }, "Blank: never stops."),
        num("max_multiple", "Never more than", { kind: "number", unit: "× the face at issue" }, "A multiple of the face at issue. Blank: no cap."));
    } else if (mode === "schedule" && (ctx.kit && (ctx.inRule ? ctx.rulePlace : def.key) || isRead(years))) {
      // The standard field (TB3): a list by policy year a Table opening
      // its table page (by its place in the death benefit: a rule's among
      // several by its index, ctx.rulePlace), one multiple for every year
      // Value; left blank, level. With no place a table page reads, the
      // ranges.
      const place = ctx.kit ? (ctx.inRule ? ctx.rulePlace : def.key) : "";
      const key = place ? place + ".face_by_policy_year" : "";
      const el = leafSchedule("Multiple of the face at issue", years, (x, quiet) => { if (lateFor("Multiple of the face at issue", mode === "schedule", own)) return; years = isRead(x) || Array.isArray(x) && x.length ? x : [1]; emit(); if (!quiet) draw(); },
        { unit: "× face at issue", blank: "1, the face at issue", ctx, valueSmall: "one multiple, every year", tableHref: key && tablePages.href ? tablePages.href(key) : null,
          reads: true, varyNote: "The face varies by policy: its Varies by" });
      body = h("div", { "data-part": "face_by_policy_year", "data-table-key": key },
        h("div", { class: "row" }, h("div", { class: "lbl" }, h("span", { text: "Multiple of the face at issue" }), el.err), el),
        h("div", { class: "help vfoot", text: "The last value repeats for later years." }));
    } else if (mode === "schedule") {
      body = h("div", { "data-part": "face_by_policy_year" },
        rangeEditor({ name: "Multiple of the face at issue", cell: "policy year", columns: [{ name: "Multiple of the face at issue", label: "Multiple of the face at issue", first: 1 }],
          values: [years], onChange: (ls) => { years = ls[0]; emit(); } }),
        h("div", { class: "help vfoot", text: "The last value repeats for later years." }));
    }
    fill(box, pick, body);
  };
  draw();
  return box;
}
register("v_death_benefit", faceAmount);

// ---- cash value paid on lapse --------------------------------------------

// NONE is a cash value of nothing: a share of face of 0 (the loader has no
// kind of its own for it).
const NONE = () => ({ pct_of_face: { by_policy_year: [0] } });
const NF = () => ({ nonforfeiture_minimum: {} });

// cvKind is a cash value's design: none (a share of face of 0 every
// year), nf, pct, combine (greatest_of, least_of), or other (a value the
// widget does not draw); "" for nothing written.
function cvKind(v) {
  if (!isObj(v)) return "";
  const keys = Object.keys(v);
  if (keys.length !== 1) return "other";
  const [k] = keys;
  if (k === "nonforfeiture_minimum") return "nf";
  if (k === "pct_of_face") {
    const xs = isObj(v.pct_of_face) && Array.isArray(v.pct_of_face.by_policy_year) ? v.pct_of_face.by_policy_year : [];
    return xs.length && xs.every((x) => Number(x) === 0) && !given(v.pct_of_face.label) ? "none" : "pct";
  }
  if (k === "greatest_of" || k === "least_of") return Array.isArray(v[k]) ? "combine" : "other";
  return "other";
}

// The line's nonforfeiture basis (its own, else the projection's), read
// once per drawing of the page: {file, from: "product" | "projection",
// note: the unvetted sentence}, file "" for none; null when it cannot be read (no line).
const bases = new Map();
function basisOf(lineName) {
  if (!lineName) return Promise.resolve(null);
  if (!bases.has(lineName)) {
    bases.set(lineName, (async () => {
      const m = await model(true);
      const line = m.lines.find((l) => l.name === lineName);
      const note = m.schema.unvetted_note;
      if (line && given(line.nonforfeiture) && line.nonforfeiture !== "none") return { file: line.nonforfeiture, from: "product", note };
      const run = await api.doc("run", m.st.run_file, "", true);
      const nf = run && run.values && run.values.nonforfeiture;
      return given(nf) && nf !== "none" ? { file: nf, from: "projection", note } : { file: "", from: "", note };
    })().catch(() => null));
    setTimeout(() => bases.delete(lineName), 3000);
  }
  return bases.get(lineName);
}

// nfNote is the nonforfeiture minimum's note: the basis it comes from and
// where it is set (the projection page's Liabilities › Cash values), tagged not yet vetted (the US SNFL
// basis, the only nonforfeiture regime the engine has; the tag's title is
// the schema's unvetted_note, the one unvetted sentence); with none, that
// the run stops.
function nfNote(ctx) {
  const el = h("div", { class: "note small", "data-cv-basis": "" });
  const where = () => h("a", { href: "#/projection?s=field-nonforfeiture" }, "Liabilities › Cash values on the projection page");
  fill(el, "From the nonforfeiture basis set under ", where(), ".");
  basisOf(ctx.line).then((b) => {
    if (!b) return;
    if (!b.file) {
      el.classList.add("warn");
      fill(el, "No nonforfeiture basis for this product or the projection: the run stops on a lapse's minimum. Choose one under ", where(), ".");
      return;
    }
    fill(el, `From the nonforfeiture basis ${b.file}${b.from === "projection" ? " (the projection's)" : ""}, set under `, where(), ". ",
      h("span", { class: "tag warn", "data-not-vetted": "", title: b.note, text: "not yet vetted" }));
  });
  return el;
}

// pctBody edits a share of face by policy year (o, pct_of_face's body):
// the shares as ranges (decimals), then whether a year's value holds for
// the year or grows monthly to it. Its label, when the file gives one, is
// listed under "Also set in the file". ctx.late: whether a pick now landing in
// the shares is not used (cashValue's).
function pctBody(o, onChange, ctx) {
  const v = { ...o };
  const emit = () => { const out = { ...v }; if (!out.interpolate) delete out.interpolate; onChange(out); };
  const foot = h("div", { class: "help vfoot" });
  const sayFoot = () => { foot.textContent = v.interpolate ? "Values are year-end values; the last repeats." : "Each value holds for the whole policy year; the last repeats."; };
  sayFoot();
  // On a kit page the shares are the standard field (UI03, leafSchedule).
  const box = h("div", { "data-part": "by_policy_year" });
  const drawShares = () => {
    // Off a kit page, or a rule's among several (no place a table page
    // reads): the ranges.
    if ((!ctx.kit || !ctx.cvPlace) && !isRead(v.by_policy_year)) {
      fill(box, rangeEditor({ name: "Share of face", cell: "policy year", columns: [{ name: "Share of face", label: "Share of face", rate: true, share: true }],
        values: [Array.isArray(v.by_policy_year) ? v.by_policy_year : []], onChange: (ls) => { v.by_policy_year = ls[0]; emit(); } }), foot);
      return;
    }
    // Its table page names it by its place in the cash value (TB3). A part
    // of a greater or lesser of holds a list only: the loader reads no
    // number of a part per policy.
    const key = ctx.cvPlace ? ctx.cvPlace + ".pct_of_face.by_policy_year" : "";
    const el = leafSchedule("Share of face", v.by_policy_year, (x, quiet) => { if (ctx.late && ctx.late()) return; if (x === null) delete v.by_policy_year; else v.by_policy_year = x; emit(); if (!quiet) drawShares(); },
      { unit: "share", blank: "none", ctx, reads: !ctx.cvPart, varyNote: "the cash values vary by policy: their Varies by", tableHref: key && tablePages.href ? tablePages.href(key) : null });
    fill(box, h("div", { class: "row", "data-table-key": key }, h("div", { class: "lbl" }, h("span", { text: "Share of face" }), el.err), el), foot);
  };
  drawShares();
  return h("div", { class: "fields cvpct" },
    box,
    part("interpolate", "Within a policy year", segmented("Within a policy year", [[false, "Held for the year"], [true, "Grows monthly to the year-end value"]], !!v.interpolate,
      (x) => { v.interpolate = x; sayFoot(); emit(); })),
    alsoSet({ value: v, drawn: new Set(["by_policy_year", "interpolate"]), schema: [], advanced: ctx.advanced, product: ctx.product }));
}

// single is the body of a nonforfeiture minimum or a share of face (a
// whole value, or a part of a greater or lesser of).
function single(kind, v, onChange, ctx) {
  if (kind === "nf") return h("div", {}, nfNote(ctx), alsoSet({ value: v.nonforfeiture_minimum, drawn: new Set(), schema: [], advanced: ctx.advanced, product: ctx.product }));
  return pctBody(v.pct_of_face || { by_policy_year: [0] }, (x) => onChange({ pct_of_face: x }), ctx);
}

// cashValue: None, Nonforfeiture minimum, Share of face by policy year,
// or Greater or lesser of (each part one of the two before; a part the
// widget does not draw, a greatest of inside it, is listed under "Also set
// in the file" and kept). Nothing written shows as the nonforfeiture
// minimum when the line has a nonforfeiture basis, else None, as the
// engine reads it, writing nothing until changed.
function cashValue(def, value, onChange, ctx) {
  let kind = cvKind(value);
  let cur = isObj(value) ? value : null;
  // The shares typed, kept across a switch of design.
  let shares = kind === "pct" ? cur.pct_of_face : { by_policy_year: [0] };
  const box = h("div", { class: "facecash", "data-cv": "" }), own = {};
  const set = (v) => { cur = v; onChange(v); };
  const choose = (k) => {
    tookAway(own);
    kind = k;
    if (k === "none") set(NONE());
    else if (k === "nf") set(NF());
    else if (k === "pct") set({ pct_of_face: { ...shares } });
    else if (k === "combine") set({ greatest_of: [NF(), { pct_of_face: { ...shares } }] });
    draw();
  };
  let shown = kind;
  const draw = () => {
    shown = kind || shown || "nf";
    const opts = [["none", "None", "A lapse is paid nothing."], ["nf", "Nonforfeiture minimum", "The minimum cash value of the line's nonforfeiture basis."],
      ["pct", "Share of face by policy year", "A cash value table: a share of the face by policy year."],
      ["combine", "Greater or lesser of", "The greater, or the lesser, of a few cash values."]];
    if (kind === "other") opts.push(["other", "Set in the file"]);
    const pick = segmented(def.name + ": design", opts, shown, choose);
    let body = null;
    if (kind === "other") body = alsoSet({ value: cur, drawn: new Set(), schema: [], advanced: ctx.advanced, product: ctx.product });
    // at: where the cash value is, as a table page names a key inside it.
    const at = { ...ctx, cvPlace: ctx.inRule ? ctx.rulePlace || "" : def.key || "" };
    if (kind === "combine") body = combine(cur, set, at);
    else if (shown === "nf") body = single("nf", cur || NF(), set, at);
    else if (shown === "pct") body = single("pct", cur, (x) => { shares = x.pct_of_face; set(x); }, { ...at, late: () => lateFor("Share of face", shown === "pct", own) });
    fill(box, pick, body);
  };
  // Nothing written: shown as the engine reads it, once the line's basis
  // is known.
  if (!kind) {
    shown = "nf";
    basisOf(ctx.line).then((b) => { if (!kind && b && !b.file) { shown = "none"; draw(); } });
  }
  draw();
  return box;
}

// combine edits a greater or lesser of: Pays the Greater / Lesser, then
// its parts, each a nonforfeiture minimum or a share of face, with Remove,
// and + Add a part. One level only: a part that is itself a greater or
// lesser of is kept as the file holds it, listed under "Also set in the
// file".
function combine(v, onChange, ctx) {
  let which = "least_of" in v ? "least_of" : "greatest_of";
  const parts = (v[which] || []).map((p) => (isObj(p) ? { ...p } : p));
  const box = h("div", { class: "fields cvcombine", "data-part": which });
  const emit = () => onChange({ [which]: parts.map((p) => p) });
  const draw = () => {
    const rows = parts.map((p, i) => {
      const k = cvKind(p);
      const remove = button("Remove", () => { parts.splice(i, 1); emit(); draw(); }, "link small", { "data-cv-remove": String(i), "aria-label": "Remove part " + (i + 1) });
      if (k !== "nf" && k !== "pct" && k !== "none") {
        return h("div", { class: "cvpart", "data-cv-part": String(i), "data-cv-nested": "" },
          h("div", { class: "row small" }, h("span", { class: "muted", text: "Part " + (i + 1) }), remove),
          alsoSet({ value: p, drawn: new Set(), schema: [], advanced: ctx.advanced, product: ctx.product }));
      }
      const pk = k === "nf" ? "nf" : "pct";
      const pick = segmented("Part " + (i + 1), [["nf", "Nonforfeiture minimum"], ["pct", "Share of face by policy year"]], pk, (x) => {
        parts[i] = x === "nf" ? NF() : { pct_of_face: { by_policy_year: [0] } };
        emit();
        draw();
      });
      return h("div", { class: "cvpart", "data-cv-part": String(i) },
        h("div", { class: "row small" }, h("span", { class: "muted", text: "Part " + (i + 1) }), remove),
        pick, single(pk, p, (x) => { parts[i] = x; emit(); }, { ...ctx, cvPart: true, cvPlace: ctx.cvPlace ? `${ctx.cvPlace}.${which}[${i}]` : "" }));
    });
    fill(box,
      part(which, "Pays the", segmented("Pays the", [["greatest_of", "Greater"], ["least_of", "Lesser"]], which, (x) => { which = x; emit(); })),
      rows,
      button("+ Add a part", () => { parts.push(parts.some((p) => cvKind(p) === "nf") ? { pct_of_face: { by_policy_year: [0] } } : NF()); emit(); draw(); }, "small", { "data-cv-add": "" }));
  };
  draw();
  return box;
}
register("v_cash_value", cashValue);
