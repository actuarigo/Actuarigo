// premiums.js: the Premiums section's rows widgets on the kit (UI01_2,
// UI01_4e; internal/gui/premiums.go): the premium type, the scheduled
// premium and the paying period; UL's and IUL's Premium paid formula (the
// read-back extra premium_paid, PP_1). The section's read-back is
// premiums.go's, the formula's lines premiumpaid.go's.

import { h, segmented, choiceOptions, num, typing, decimalText, tableChoices, browseTable } from "./ui.js";
import { registerEditor, editor, one, flat } from "./form.js";
import { sourceField, blankShort, sourceMenu, listShape, tablePages, tablePart, relTable } from "./kit.js";
import { mappedColumn, mappedRow, readerOf, unmappedBlank } from "./inforcemap.js";
import { variedInput, varyWhole } from "./varies.js";
import { heldDraw, lostAway, losePick, readingColumn, tookAway, NOT_TAKEN } from "./picker.js";
import { formulaBlock } from "./widgets.js";

// PREMIUM_FIELD is the in-force field of each policy's premium.
const PREMIUM_FIELD = "modal_premium";

// optionsOf are a field's options as the layout names them for this
// product ({value, label, description}), else the field's own.
const optionsOf = (f) => (Array.isArray(f.options) && f.options.length && typeof f.options[0] === "object" ? f.options : choiceOptions(f));

// held are the keys a change of premium type cleared, by document, kept
// until the page is left, so going back to a type restores them (the
// modal factors the page does not draw among them): each its value and
// whether the file took it from its base then (restored as inherited, so
// a later change to the base still reaches the file).
const held = new Map();

// ---- UL › Premiums on the kit (UI01_2) ---------------------------------

// The keys a change of premium type holds and clears, by the type they
// belong to: a share's list (fixed_pct only) and the change by policy year
// (not with fixed_pct).
// TYPE_KEYS are the keys a premium type holds; KEPT_BY the types each is
// kept under (the multiple by policy year: every type but a share). A
// share's base (pct_of) goes with the share: another type naming it does
// not load.
const TYPE_KEYS = { fixed_pct: ["premium.pct_by_policy_year", "premium.pct_of"], fixed_amount: ["premium.scale_by_policy_year"],
  rate_per_1000: ["premium.rate_table", "premium.policy_fee_annual", "premium.modal_factors"] };
const KEPT_BY = { "premium.scale_by_policy_year": ["fixed_amount", "rate_per_1000"] };

// choosePremiumType sets premium.type to v from any of the page's
// controls (the Premium type row, the Scheduled premium's source): the
// other type's keys held (kept until the page is left, so going back
// restores them) and cleared, this type's restored, a share's base its
// first when the file gives none; then the page is drawn again.
function choosePremiumType(v, ctx) {
  const form = ctx.form;
  if (!form) return;
  // What the file set itself as this session first found it on disk (the
  // server's; undefined when not known: then as before, every key
  // written as the choice leaves it). A file that did not set the type
  // then: back to the type it had (its base's, or the loader's
  // fixed_amount with no base), the type and the keys this choice clears
  // are left to the base, or out, as the file was; a file that set it
  // keeps it (a pin), as does every key it set itself.
  const tf = form.fields.find((g) => g.key === "premium.type");
  const dflt = String((tf && tf.default) ?? "fixed_amount");
  const baseType = form.baseValue ? form.baseValue("premium.type") : undefined;
  const over = baseType !== undefined;
  const own = (k) => (form.ownAtFirst ? form.ownAtFirst(k) : undefined);
  const back = own("premium.type") === false && (over ? String(baseType ?? dflt) : dflt) === v;
  const vals = form.values();
  const keep = held.get(ctx.docPath) || {};
  held.set(ctx.docPath, keep);
  tookAway(keep, "type");
  for (const [type, keys] of Object.entries(TYPE_KEYS)) {
    for (const k of keys) {
      if (!form.fields.some((g) => g.key === k)) continue;
      const cur = vals[k];
      const none = cur === null || cur === undefined;
      if ((KEPT_BY[k] || [type]).includes(v)) {
        if (none && keep[k] !== undefined) {
          if (keep[k].inherited) form.inherit(k);
          else form.setValue(k, keep[k].v, false);
        }
      } else if (!none) {
        keep[k] = { v: cur, inherited: !!form.isOwn && form.isOwn(k) === false };
        if (back && over && own(k) === false) form.inherit(k);
        else form.setValue(k, null, false);
      } else if (back && keep[k] !== undefined && keep[k].inherited) form.inherit(k);
    }
  }
  const of = form.fields.find((g) => g.key === "premium.pct_of");
  const bases = of && v === "fixed_pct" ? optionsOf(of) : [];
  if (bases.length && !bases.some((b) => b.value === String(vals["premium.pct_of"]))) form.setValue("premium.pct_of", bases[0].value, false);
  if (back) {
    if (over) {
      form.inherit("premium.type");
      form.redraw();
    } else form.setValue("premium.type", null);
    return;
  }
  form.setValue("premium.type", v);
}

// typeOf is the page's premium type (its default while not written).
const typeOf = (ctx) => {
  const v = ctx.values && ctx.values["premium.type"];
  return v === null || v === undefined || v === "" ? "fixed_amount" : String(v);
};

// kitRow is a row of a rows widget: its label (and note), its control.
export const kitRow = (label, control, opt = {}) => h("div", { class: "row" + (opt.sub ? " sub" : ""), ...(opt.attrs || {}) },
  h("div", { class: "lbl" }, h("span", { text: label }), opt.note ? h("small", { text: opt.note }) : null, opt.error ? h("div", { class: "errtext", text: opt.error }) : null),
  control);

// premiumType is the Premium type row: a pick-one of the product's
// premium sources (premiumSources, short words), changing the type
// through choosePremiumType.
function premiumType(f, value, onChange, ctx) {
  const opts = optionsOf(f);
  const v = value === null || value === undefined || value === "" ? f.default || "fixed_amount" : String(value);
  if (!opts.some((o) => o.value === v)) opts.push({ value: v, label: v.replace(/_/g, " ") });
  // A sensitivity's page (SN2b): Base first, the base's type.
  const s = ctx.sensitivity;
  const bv = s && s.baseValue != null ? String(s.baseValue) : f.default || "fixed_amount";
  const sens = s ? { state: s.state === "base" ? "base" : "", base: s.base || (opts.find((o) => o.value === bv) || {}).label || bv.replace(/_/g, " "), title: s.baseTitle, pick: s.pick } : null;
  return kitRow(f.name, segmented(f.name, opts.map((o) => ({ value: o.value, label: o.label })), v, (x) => (ctx.form ? choosePremiumType(x, ctx) : onChange(x)), { sensitivity: sens }));
}

// fileColumns are the in-force file's columns for a source field's
// In-force pick (the product page's link, else the page's summary), each
// saying which field another column is read for.
const fileColumns = (ctx, key) => {
  const link = ctx.inforce && ctx.inforce.summary ? ctx.inforce : null;
  const s = (link && link.summary()) || ctx.summary;
  return ((s && s.columns) || []).map((c) => { const o = readerOf(s, c, key); return { value: c, label: c, small: o ? "read for " + (link && link.labelOf ? link.labelOf(o) : o) : "" }; });
};

// scheduledPremium draws the Scheduled premium (UI01_2): a source field,
// In-force while each policy pays its record's modal premium (the column
// the in-force file maps; it is set on Policies), Value while the premium
// is a share of the face or account value (typed: the same share in every
// year), with its base as a sub-row; a share that changes by policy year
// is a Table by policy year, opening its table page (TB3). Picking the
// other source changes the
// premium type; picking a column maps modal_premium to it (UI01_6a: the
// product page's link, inforcemap.js).
function scheduledPremium(f, value, onChange, ctx) {
  const type = typeOf(ctx);
  const link = ctx.inforce && ctx.inforce.mapField ? ctx.inforce : null;
  const onSource = async (kind, col) => {
    const want = kind === "inforce" ? "fixed_amount" : "fixed_pct";
    if (want !== type) choosePremiumType(want, ctx);
    if (kind === "inforce" && col && link && (await readingColumn(() => link.mapField(PREMIUM_FIELD, col), () => {})) && ctx.form) ctx.form.redraw();
  };
  const box = h("div", { class: "krowset", "data-scheduled-premium": type });
  // UI03: the standard field's menu over the premium's two forms: In-force
  // (each policy's modal premium, fixed_amount) or a share (fixed_pct):
  // Default, Value, a table (a share by policy year among them: TB3) or
  // Varies by… for the share.
  const toPct = (v) => { if (type !== "fixed_pct") choosePremiumType("fixed_pct", ctx); onChange(v); if (ctx.form) ctx.form.redraw(); };
  const premiumMenu = async (mode, cur) => {
    const cols = fileColumns(ctx, PREMIUM_FIELD);
    const tables = await tableChoices(ctx.dir || "", "");
    const { items, opt: mopt } = sourceMenu({ mode, blank: f.blank ? blankShort(f.blank) : "", valueSmall: "a share, every year",
      columns: cols, columnOn: (c) => mode === "inforce" && c.value === cur, tables });
    const rel = (p) => relTable(ctx.dir, p);
    return { items, opt: mopt, pick: async (v) => {
      if (!v) return;
      if (v.startsWith("inforce:")) return onSource("inforce", v.slice(8));
      if (v === "default") return toPct(null);
      if (v === "value") return mode === "value" ? undefined : toPct(mode === "table" && Array.isArray(one(value)) && one(value).length ? flat([one(value)[0]]) : null);
      if (v === "browse") { const p = await browseTable(ctx.dir || "", "", f.name); if (p && typeOf(ctx) !== type) losePick(f.name, NOT_TAKEN); else if (p && !lostAway(held.get(ctx.docPath) || {}, "type", f.name)) toPct([{ when: {}, raw: { from_table: rel(p) } }]); return; }
      if (v.startsWith("table:")) return toPct([{ when: {}, raw: { from_table: rel(v.slice(6)) } }]);
      // Varies by…: the share's rules (the premium a share once one is set).
      if (v === "more:Varies by…") return varyWhole(box.querySelector(".src"), ctx, Array.isArray(one(value)) ? one(value) : [], { f, was: value,
        set: (r) => (typeOf(ctx) === "fixed_pct" ? onChange(r) : toPct(r)), draw: () => ctx.form && ctx.form.redraw() });
    } };
  };
  if (type !== "fixed_pct") {
    const s = (link && link.summary()) || ctx.summary;
    const col = mappedColumn(s, PREMIUM_FIELD);
    // On a sensitivity's page the column is the base's in-force file's,
    // read only (P9: a sensitivity never writes a file the base reads).
    const sensRead = ctx.sensitivity ? { state: "base", base: col || "not in the file", canScale: false, canAdd: false, every: !!ctx.sensitivity.every, pick: () => {} } : null;
    const el = sourceField({ name: f.name, mode: "inforce", value: col, blankMeaning: col ? undefined : unmappedBlank(ctx, PREMIUM_FIELD), unit: "$ / mode",
      menu: sensRead ? async () => ({ items: sourceMenu({ mode: "inforce", noDefault: true, noValue: true, columns: false, varies: false, elsewhere: { label: "Change on the product's In-force page" } }).items, pick: () => {} }) : () => premiumMenu("inforce", col), pick: true, inherited: !!ctx.inherited, sensitivity: sensRead });
    el.dataset.inforceKey = PREMIUM_FIELD;
    el.dataset.mapped = col;
    box.append(kitRow(f.name, el));
    return box;
  }
  const rules = Array.isArray(value) ? value : value == null ? flat([]) : value;
  const list = one(rules);
  if (list === undefined) {
    // Varied, or from a table: the standard field for the share's key.
    const std = editor("varied");
    const pf = ctx.form && ctx.form.fields.find((g) => g.key === "premium.pct_by_policy_year");
    if (std && pf) { box.append(std({ ...pf, name: f.name }, value, onChange, { ...ctx, ...tablePart(pf.key), field: pf, name: f.name })); return box; }
    box.append(kitRow(f.name, h("span", { class: "val", text: "Varies by policy · set in the file" })));
    return box;
  }
  const xs = Array.isArray(list) ? list : [];
  // A share by policy year (a list of years) is a Table (TB3, D1): its
  // shape the field's text, the field opening the key's table page.
  const listed = xs.length > 1;
  // (Cleared, the share is left out, as Default is: a rule with an empty
  // list is one the file's save refuses.)
  const write = (ys) => onChange(ys.length ? flat(ys) : null);
  const draw = () => {
    // A share outside 0 to 1, or not a number, is said under the label.
    const errEl = h("div", { class: "errtext", "data-num-err": "" });
    const was = xs.slice();
    const set = (ys) => { xs.splice(0, xs.length, ...ys); write(xs.slice()); };
    const put = typing((x) => set(x === null ? [] : [x]), () => set(was));
    const el = sourceField({ name: f.name, mode: listed ? "table" : "value", value: listed ? listShape("By policy year", xs) : xs.length === 1 ? decimalText(xs[0]) : "", unit: "share",
      placeholder: "share, e.g. 0.02", menu: () => premiumMenu(listed ? "table" : "value", null), pick: true, inherited: !!ctx.inherited,
      tableHref: listed && tablePages.href ? tablePages.href(f.key) : null,
      onValue: (t) => {
        const x = num(t);
        const msg = Number.isNaN(x) ? `Must be a number — you typed ${t.trim()}` : x !== null && (x < 0 || x > 1) ? `Must be between 0 and 1 — you typed ${t.trim()}` : "";
        errEl.textContent = msg;
        el.classList.toggle("err", !!msg);
        put(x);
      } });
    const row = kitRow(f.name, el, { attrs: { "data-scheduled-row": "" } });
    row.querySelector(".lbl").append(errEl);
    const of = ctx.form && ctx.form.fields.find((g) => g.key === "premium.pct_of");
    const ofV = ctx.values && ctx.values["premium.pct_of"];
    const rows = [row];
    if (of) rows.push(kitRow(of.name || "Share of", segmented(of.name || "Share of", optionsOf(of).map((o) => [o.value, o.label]), ofV == null ? undefined : String(ofV),
      (v) => ctx.form.setValue("premium.pct_of", v, false)), { sub: true, attrs: { "data-premium-of": "" } }));
    if (listed) el.dataset.list = "";
    box.replaceChildren(...rows);
  };
  draw();
  return box;
}

// payingPeriod draws the Paying period (UI01_2): Fixed years (each
// policy's pay_years in the in-force file, a sub-row saying so) or To age
// (universal_life.premium_stop_age, its age a sub-row: the varied input,
// varies.js variedInput, so the age is a value, an in-force column or
// varies by a field). A UL record must give pay_years above 1 (ul.go), so
// a lifetime premium is pay_years reaching maturity, not a choice here.
function payingPeriod(f, value, onChange, ctx) {
  // The stop age's rules (a plain number from an older page as one value);
  // 0, or blank, for every policy is no stop age.
  let rules = Array.isArray(value) && value.length ? value : flat(Number(value) || 0);
  const none = () => { const x = one(rules); return x !== undefined && !(Number(x) > 0); };
  let to = !none();
  const box = h("div", { class: "krowset", "data-paying-period": "" });
  const redraw = heldDraw(() => draw(), () => box.isConnected);
  const draw = () => {
    const seg = segmented(f.name, [["fixed", "Fixed years"], ["age", "To age"]], to ? "age" : "fixed", (v) => {
      to = v === "age";
      if (!to) { rules = flat(0); onChange(rules); }
      redraw();
      if (to) box.querySelector("[data-stop-age] input")?.focus();
    });
    const rows = [kitRow(f.name, seg)];
    if (to) {
      const label = "Stops at the anniversary at age";
      const el = variedInput({ ...f, name: label }, none() ? flat(null) : rules, (v) => {
        if (!to) return; // (a pick that lands after Fixed years was chosen)
        rules = v === null || one(v) === null ? flat(0) : v;
        onChange(rules);
      }, { ...ctx, name: label, sub: true });
      el.dataset.stopAge = "";
      rows.push(el);
    }
    // The years each policy pays: its record's pay_years, mapped here.
    const s = (ctx.inforce && ctx.inforce.summary && ctx.inforce.summary()) || ctx.summary;
    const fs = s && s.fields && s.fields.pay_years;
    const vals = fs && fs.counts && !fs.counts_many ? Object.keys(fs.counts).filter((v) => v !== "").sort((a, b) => a - b) : [];
    const found = vals.length ? vals.join(", ") : fs && fs.min != null ? `${fs.min} to ${fs.max}` : "";
    // (Read whether or not premiums stop at an age: the in-force file
    // gives each policy's paying years.)
    const r = mappedRow({ key: "pay_years", name: to ? "Years in the in-force file" : "Years", unit: "years", small: found, sub: true, onMapped: () => redraw() }, ctx);
    r.dataset.payYears = "";
    rows.push(r);
    box.replaceChildren(...rows);
  };
  draw();
  // (Drawn again before a pick of its years was in the format: it is told.)
  if (ctx.inforce && ctx.inforce.listen) ctx.inforce.listen(redraw, () => box.isConnected);
  return box;
}

// premiumSource is where the in-force file reads each policy's scheduled
// premium, as the source field names it: {source: "column:<name>",
// "value:<x>", "table:<file>", "rules" or "" (not read), zero: every value
// read is 0 or blank, byYear: the file gives a record its own premiums by
// policy year}.
function premiumSource(ctx) {
  const link = ctx.inforce && ctx.inforce.summary ? ctx.inforce : null;
  const s = (link && link.summary()) || ctx.summary;
  if (!s || s.error) return { source: "", zero: false, byYear: false };
  const mp = (s.mapped || {})[PREMIUM_FIELD];
  let source = "";
  if (mp && mp.columns && mp.columns.length) source = "column:" + mp.columns.join(", ");
  else if (mp && mp.value != null) source = "value:" + mp.value;
  else if (mp && mp.table) source = "table:" + mp.table;
  else if (mp && mp.rules) source = "rules";
  const fs = (s.fields || {})[PREMIUM_FIELD];
  const zero = !!source && (mp.value != null ? Number(mp.value) === 0
    : !!fs && (fs.min === 0 && fs.max === 0 || fs.min == null && s.records > 0 && fs.blanks === s.records));
  const by = (s.mapped || {}).modal_premium_by_policy_year;
  return { source, zero, byYear: !!(by && ((by.columns && by.columns.length) || by.value != null || by.table || by.rules)) };
}

// The Premium paid block's read-back extra (premiumpaid.go): the engine's
// formula in words, above the value of each factor (the describer's
// lines); the page's context, where each policy's premium is read, for
// those words, asked again when the in-force mapping changes.
registerEditor("extra:premium_paid", (ctx) => {
  const el = formulaBlock({ name: "premium_paid",
    lines: [["Premium paid on each due date = ", { input: "scheduled premium" }, " × ", { input: "change for the policy year" }, " × ", { input: "share of policies paying" }, "."]] });
  const link = ctx.inforce && ctx.inforce.shown ? ctx.inforce : null;
  if (link && link.listen) link.listen(() => ctx.again(), () => el.isConnected);
  return {
    el,
    context: () => {
      const src = premiumSource(ctx);
      return { "$premium.source": src.source, "$premium.zero": src.zero, "$premium.by_year": src.byYear };
    },
  };
});

registerEditor("premium_type", premiumType);
registerEditor("scheduled_premium", scheduledPremium);
registerEditor("paying_period", payingPeriod);
