// mortality.js: the mortality improvement (internal/gui/layout.go
// mortalitySection, UI01_4b). On a kit page its rows (kitImprovement, the
// layout widget "improvement"): Improvement None / Generational / Static
// (None is the improvement feature off), then, while on, Improves by (a
// source field: Value a flat rate, Table a scale), From base year and
// Improvement runs (Without end / To a calendar year: last_year / For N
// years from valuation: years), with the year or the count as a sub-row.
// An improvement varied by policy is the rules editor, each rule's value
// drawn by v_improvement (improvement, below), which also draws the value
// while searching. The rest of the section (the table, scale, addition,
// deaths within the year, the read-back) is the layout's own rows.

import { losePick, tookAway, lostAway, NOT_TAKEN } from "./picker.js";
import { h, field, register, fill, segmented, rateBox, num, typing, decimalText, tableField, tableChoices, browseTable, ownPart } from "./ui.js";
import { registerEditor, editor, one, flat, same } from "./form.js";
import { sourceField, sourceMenu, tablePages } from "./kit.js";
import { kitRow } from "./premiums.js";
import { varyBy, openRules } from "./varies.js";
import { alsoSet } from "./alsoset.js";
import { inforceColumns, attrColumn, readColumn, leafSource } from "./widgets.js";

const given = (x) => x !== undefined && x !== null && x !== "";

// part is one labeled input, data-part its inner key.
const part = (key, label, ...body) => h("div", { class: "field", "data-part": key }, h("span", { class: "label", text: label }), ...body);

// improvement: Improve at A flat rate (rate, per year) or A scale by age
// and year (a scale file); From calendar year (base_year); For N years
// (years, from the valuation date; blank keeps improving); During the
// projection Generational or Frozen at valuation (type). The mode is the
// widget's own, never read back from the value, so a scale path left
// blank stays a scale (written as scale: "" until a file is chosen: the
// save says to choose one); each mode's value is kept aside while the
// other is shown. A last_year the file holds is kept and listed under
// "Also set in the file".
function improvement(def, value, onChange, ctx) {
  const v = { ...(value || { rate: 0, type: "generational", base_year: 2015 }) };
  let mode = v.scale !== undefined ? "scale" : "rate";
  const aside = { rate: v.rate ?? 0, scale: v.scale ?? "" };
  const box = h("div", { class: "improvement", "data-improvement": "" });
  const emit = () => onChange({ ...v });
  const to = (m) => {
    if (m === mode) return;
    aside[mode] = v[mode];
    delete v[mode];
    mode = m;
    v[m] = aside[m] ?? (m === "scale" ? "" : 0);
    emit();
    draw();
  };
  const setKey = (k) => (x) => { if (given(x)) v[k] = x; else delete v[k]; emit(); };
  const draw = () => {
    const type = v.type === "generation" ? "generational" : v.type || "generational";
    fill(box,
      part("source", "Improve at", segmented("Improve at", [["rate", "A flat rate"], ["scale", "A scale by age and year"]], mode, to)),
      mode === "scale"
        ? part("scale", "Scale", field({ key: "scale", name: "Scale", kind: "path" }, v.scale, (x) => { v.scale = x ?? ""; emit(); }, ctx),
          h("div", { class: "help", text: "Rates by attained age and calendar year (SOA MP style). A scale with a sex column reads each policy's own sex." }))
        : part("rate", "Rate", rateBox("Rate", v.rate, (x) => { v.rate = x; emit(); }, { unit: "per year", key: "rate" }),
          h("div", { class: "help", text: "0.01: rates fall 1% a year." })),
      part("base_year", "From calendar year", field({ key: "base_year", name: "From calendar year", kind: "integer" }, v.base_year, setKey("base_year"), ctx),
        h("div", { class: "help", text: "The calendar year the table rates apply to before improvement." })),
      part("years", "For", field({ key: "years", name: "For how many years", kind: "integer", unit: "years from the valuation date" }, v.years, setKey("years"), ctx),
        h("div", { class: "help", text: "Blank: keeps improving. After that, every later year keeps the last year's improvement." })),
      part("type", "During the projection", segmented("During the projection", [["generational", "Generational", "Rates keep improving each calendar year of the projection."],
        ["static", "Frozen at valuation", "Frozen at valuation: rates are improved to the valuation year, then held there."]], type, (x) => { v.type = x; emit(); })),
      alsoSet({ value: v, drawn: new Set(["rate", "scale", "base_year", "years", "type"]), advanced: ctx.advanced, product: ctx.product,
        schema: [{ key: "last_year", name: "Improvement stops after", kind: "integer" }] }));
  };
  draw();
  return box;
}
register("v_improvement", improvement);

// ---- Mortality › Improvement on the kit (UI01_4b) -----------------------

// FEATURE is the improvement's feature (schema.go): None is it off.
const FEATURE = "improvement";

// SCALE is the scale's own key, the file inside the improvement: its table
// page shows the scale and sets only it, the type and years beside it kept.
const PLACE = "mortality.improvement.";
const SCALE = PLACE + "scale";

// held keeps, by document, what a choice set aside (the flat rate while a
// scale is chosen, the last year while the count is, ...) and the
// Improvement runs choice while its year or count is still blank, so
// going back restores them until the page is left.
const held = new Map();

function kitImprovement(f, value, onChange, ctx) {
  const key = (ctx.field && ctx.field.key) || f.key;
  const form = ctx.form;
  const keep = held.get(ctx.docPath) || {};
  held.set(ctx.docPath, keep);
  const box = h("div", { class: "krowset", "data-improvement": "" });
  let rules = value;
  let start = null; // the field the rules editor starts varying by
  let opened = false; // Value picked on every product, its rate not typed yet: nothing to save
  const gone = (name, k = "improvement") => lostAway(keep, "improvement", name) || lostAway(keep, k, name);
  const isOn = () => (form ? form.featureOn(FEATURE) : true);
  // (ctx.blockStart, on every product: nothing filled in, a part not given is each product's.)
  const base = () => ({ ...(ctx.blockStart || f.default || { rate: 0, type: "generational", base_year: 2015 }) });

  // pick is the Improvement row's choice: None turns the feature off (the
  // form asks first when it holds values); Generational or Static turn it
  // on, then set the type.
  const pick = async (x) => {
    if (x === "none") {
      if (form && isOn() && !(await form.toggleFeature(FEATURE, false))) draw();
      return;
    }
    if (form && !isOn()) {
      if (!(await form.toggleFeature(FEATURE, true))) return;
      const v = one(form.values()[key]) ?? base();
      form.setValue(key, flat({ ...v, type: x }));
      return;
    }
    const v = one(rules) ?? base();
    rules = flat({ ...v, type: x });
    onChange(rules);
    draw();
  };

  const draw = () => {
    const on = isOn();
    const single = start === null && (rules == null || one(rules) !== undefined);
    if (!on || !single) tookAway(keep, "improvement");
    const v = { ...(one(rules) ?? base()) };
    const type = !on ? "none" : v.type === "static" ? "static" : "generational";
    // A sensitivity's page (SN2b §2): Base first, the base's choice; its
    // rows on Base while they are the base's (ctx.sensPart).
    const bv0 = ctx.sensPart ? one(ctx.sensBase) : undefined;
    const bv = bv0 && typeof bv0 === "object" ? bv0 : {};
    const btype = ctx.sensPart && form ? (!form.baseOn(FEATURE) ? "none" : bv.type === "static" ? "static" : "generational") : null;
    const WORDS = { none: "None", generational: "Generational", static: "Static" };
    const choice = segmented("Improvement", [["none", "None"], ["generational", "Generational"], ["static", "Static"]], on && single && ownPart(ctx) && !given(v.type) ? undefined : type, pick,
      btype ? { sensitivity: { state: type === btype && same(rules ?? null, ctx.sensBase ?? null) ? "base" : "", base: WORDS[btype], pick: () => form.sensRevert(key) } } : {});
    const ps = (id, bx, x, set, show = String) => (ctx.sensPart ? ctx.sensPart(id, bx, x, set, given(bx) && typeof bx !== "object" ? show(bx) : undefined) : null);
    const rows = [kitRow(f.name || "Improvement", choice, { attrs: { "data-improvement-type": type } })];
    if (!on) { box.replaceChildren(...rows); return; }
    if (!single) {
      const head = h("div", { class: "vary" });
      // Opened from Varies by… (start): nothing changes until a rule does
      // (varies.js openRules).
      const ed = start !== null ? openRules({ ...f, widget: undefined }, v, (x, r) => {
        rules = x;
        start = null;
        onChange(x);
        if (one(r) !== undefined) setTimeout(() => box.isConnected && draw(), 0);
      }, { ...ctx, field: f, headHost: head, inheritKey: f.key }, start, rules) : editor("varies")({ ...f, widget: undefined }, rules, (x) => {
        rules = x;
        onChange(x);
        if (one(x) !== undefined) setTimeout(() => box.isConnected && draw(), 0);
      }, { ...ctx, field: f, legacy: true, headHost: head });
      rows.push(h("div", { class: "row wide", "data-improvement-rules": "" }, h("div", { class: "lbl" }, h("span", { text: "Varies by policy" }), head), ed));
      box.replaceChildren(...rows);
      return;
    }
    const write = () => { rules = flat({ ...v }); onChange(rules); };
    // landed writes a pick once it is read, into the improvement as it is
    // then: its other rows can have been set, and drawn, meanwhile. Switched
    // off, or varied, it takes none.
    // (Nor one made before either, though on again since: gone.)
    const landed = (edit) => {
      if (!isOn()) { losePick(f.name || "Improvement", "improvement was turned off"); return; }
      if (start !== null || (rules != null && one(rules) === undefined)) { losePick(f.name || "Improvement", NOT_TAKEN); return; }
      if (gone(f.name || "Improvement")) return;
      const x = { ...(one(rules) ?? base()) };
      edit(x);
      rules = flat(x);
      onChange(rules);
      draw();
    };
    const inherited = !!ctx.inherited;
    // Varies by… (the source menus' last entry): the whole improvement
    // varies, a branch per value of the field picked, or the rules editor.
    const more = [{ label: "Varies by…", run: (at) => varyBy(at, ctx, { ...v }, (next, d) => {
      if (next) { rules = next; onChange(rules); }
      start = next ? null : d;
      draw();
    }) }];

    // Improves by: Value a flat rate, Table a scale.
    const toScale = (p) => {
      keep.rate = v.rate;
      delete v.rate;
      v.scale = p ?? keep.scale ?? "";
      write();
      draw();
    };
    const toRate = () => {
      keep.scale = v.scale;
      delete v.scale;
      if (keep.rate != null || !ctx.blockStart) v.rate = keep.rate ?? 0; else opened = true;
      write();
      draw();
    };
    let by;
    const errEl = h("div", { class: "errtext", "data-num-err": "" });
    if (v.scale !== undefined) {
      // The standard field's other sources (UI03): Default (none) and a
      // column (the rate per policy).
      const cols = inforceColumns(ctx.summary);
      const extra = {
        blank: "0", columns: ctx.line ? cols : [],
        pick: async (p) => {
          if (p === "browse") { const q = await browseTable(ctx.dir || "", v.scale, "Improves by"); if (q) landed((x) => { delete x.rate; x.scale = q; }); return true; }
          if (p === "default") { keep.scale = v.scale; delete v.scale; delete v.rate; write(); draw(); return true; }
          if (p.startsWith("inforce:")) { const a = await readColumn(ctx, p.slice(8)); if (a) landed((x) => { keep.scale = x.scale; delete x.scale; x.rate = { from_inforce: a }; }); return true; }
          return false;
        } };
      // Its key is the standard input's: the table check reads it as the
      // run does, by attained age, never as a number read once per policy.
      by = tableField({ key: SCALE, name: "Improves by", kind: "v_path", unit_tab: "scale" }, v.scale, (p) => { v.scale = p ?? ""; write(); },
        { ...ctx, tableHref: null, pageHref: tablePages.href ? tablePages.href(SCALE) : null, named: true, toValue: toRate, more, extra });
    } else {
      // UI03: Default (blank: 0), Value, In-force (the rate per policy from
      // a column), Table (a scale), Varies by….
      const reads = v.rate && typeof v.rate === "object" && v.rate.from_inforce;
      const mode = reads ? "inforce" : (v.rate === undefined || v.rate === null) && !opened ? "default" : "value";
      const cols = inforceColumns(ctx.summary);
      const rateWas = v.rate;
      const put = typing((x) => { if (x === null && ctx.blockStart) delete v.rate; else v.rate = x ?? 0; write(); }, () => { if (rateWas === undefined) delete v.rate; else v.rate = rateWas; write(); });
      by = sourceField({ name: "Improves by", mode, value: reads ? attrColumn(ctx.summary, v.rate.from_inforce) || v.rate.from_inforce : mode === "value" && given(v.rate) ? decimalText(v.rate) : "", unit: "rate / year", inherited, own: ownPart(ctx), blankMeaning: ownPart(ctx) || "0",
        sensitivity: reads ? null : ps("rate", bv.rate, v.rate, (x) => { if (x === null || x === undefined) delete v.rate; else v.rate = x; write(); }, decimalText),
        menu: async () => ({
          items: sourceMenu({ mode, own: ownPart(ctx), blank: "0", columns: ctx.line ? cols : [], tables: await tableChoices(ctx.dir || "", keep.scale || ""), tablesAsIs: true,
            varies: more.some((x) => x.label === "Varies by…") ? {} : false, more }).items,
          pick: async (p) => {
            if (!p) return;
            if (p === "value") { if (mode !== "value") { if (ctx.blockStart) { opened = true; delete v.rate; } else v.rate = 0; write(); draw(); } return; }
            opened = false;
            if (p === "default") { delete v.rate; write(); return draw(); }
            if (p.startsWith("inforce:")) { const a = await readColumn(ctx, p.slice(8)); if (a) landed((x) => { x.rate = { from_inforce: a }; }); return; }
            if (p.startsWith("more:")) return more[0].run(by.querySelector(".src"));
            if (p === "browse") { const q = await browseTable(ctx.dir || "", keep.scale || "", "Improvement scale", ""); if (q) landed((x) => { keep.rate = x.rate; delete x.rate; x.scale = q; }); return; }
            toScale(p);
          } }),
        onValue: (t) => {
          const x = num(t);
          const msg = Number.isNaN(x) ? `Must be a number — you typed ${t.trim()}` : x !== null && (x <= -1 || x >= 1) ? `Must be between -1 and 1 — you typed ${t.trim()}` : "";
          errEl.textContent = msg;
          by.classList.toggle("err", !!msg);
          put(msg ? NaN : x);
        } });
    }
    const byRow = kitRow("Improves by", by, { sub: true, attrs: { "data-part": v.scale !== undefined ? "scale" : "rate", "data-table-key": v.scale !== undefined ? SCALE : "" } });
    byRow.querySelector(".lbl").append(errEl);
    rows.push(byRow);

    // From base year: the standard field (UI03, leafSource).
    {
      const el = leafSource("From base year", v.base_year, (x, quiet) => {
        if (gone("From base year")) return;
        const was = typeof v.base_year === "number" || v.base_year === undefined;
        if (x === null || x === undefined) delete v.base_year; else v.base_year = x;
        write();
        if (!quiet && (typeof x !== "number" || !was)) draw();
      }, { place: key + ".base_year", unit: "year", blank: "2015", inherited, ctx, vary: more[0].run, show: (x) => String(x),
        sens: ps("base_year", bv.base_year, v.base_year, (x) => { if (x === null || x === undefined) delete v.base_year; else v.base_year = x; write(); }) });
      const row = kitRow("From base year", el, { sub: true, attrs: { "data-part": "base_year" } });
      row.querySelector(".lbl").append(el.err);
      rows.push(row);
    }

    // Improvement runs: without end, to a calendar year (last_year), for
    // N years from valuation (years); a basis gives one or neither.
    const runs = given(v.last_year) ? "year" : given(v.years) ? "years" : keep.runs || "end";
    const toRuns = (m) => {
      for (const [mode, k] of [["year", "last_year"], ["years", "years"]]) {
        if (mode !== m) tookAway(keep, k);
        if (mode === m) { if (!given(v[k]) && given(keep[k])) v[k] = keep[k]; } else if (given(v[k])) { keep[k] = v[k]; delete v[k]; }
      }
      keep.runs = m;
      write();
      draw();
      box.querySelector("[data-part=" + (m === "year" ? "last_year" : "years") + "] input")?.focus();
    };
    // (On every product no end typed is each product's own.)
    const RUNS = [["end", ownPart(ctx) ? "Each product's own" : "Without end"], ["year", "To a calendar year"], ["years", "For N years from valuation"]];
    const bRuns = given(bv.last_year) ? "year" : given(bv.years) ? "years" : "end";
    const runsSens = ps("runs", bRuns, runs, () => { for (const k of ["last_year", "years"]) { if (given(bv[k])) v[k] = bv[k]; else delete v[k]; } keep.runs = bRuns; write(); }, () => (RUNS.find(([k]) => k === bRuns) || [])[1]);
    rows.push(kitRow("Improvement runs", segmented("Improvement runs", RUNS, runs, toRuns, { sensitivity: runsSens }),
      { sub: true, attrs: { "data-part": "runs", "data-runs": runs } }));
    // The run's end: the standard field (UI03, leafSource).
    const leafRow = (label, key, unit, blank) => {
      const el = leafSource(label, v[key], (x, quiet) => {
        if (gone(label, key)) return;
        const was = typeof v[key] === "number" || v[key] === undefined;
        if (x === null || x === undefined) delete v[key]; else v[key] = x;
        write();
        if (!quiet && (typeof x !== "number" || !was)) draw();
      }, { place: PLACE + key, unit, blank, inherited, ctx, vary: more[0].run, show: (x) => String(x),
        sens: ps(key, bv[key], v[key], (x) => { if (x === null || x === undefined) delete v[key]; else v[key] = x; write(); }) });
      const row = kitRow(label, el, { sub: true, attrs: { "data-part": key } });
      row.classList.add("sub2");
      row.querySelector(".lbl").append(el.err);
      return row;
    };
    if (runs === "year") rows.push(leafRow("Last calendar year", "last_year", "year", "without end"));
    else if (runs === "years") rows.push(leafRow("Years from valuation", "years", "years", "without end"));
    box.replaceChildren(...rows);
  };
  draw();
  return box;
}

registerEditor("improvement", kitImprovement);
