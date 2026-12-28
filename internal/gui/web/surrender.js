// surrender.js: What a surrender pays, an FDA's and FIA's (SPEC_V7;
// internal/gui/surrender.go): the block's formula in words with a worked
// example (the minimum cash value's three keys are source fields of their
// own, varies.js variedInput), and
// an FDA's market value adjustment: its one-line summary with Edit,
// opening its terms in place (the formula, the market rate, after the
// period, the limits), its period written from the crediting's guarantee
// period (the loader requires them equal), never asked. The engine pays
//
//   surrender value = free amount + (account value − free amount) × (1 + MVA − surrender charge)
//
// never less than the minimum cash value; the free amount is 0 on a full
// surrender when it is free only as a withdrawal
// (projection.MarketValueAdjusted, MVAOnChargeable). An ISWL's MVA keeps
// the flat fields (widgets.js mva).

import { h, button, fill, register, rateBox, decimalText, pctText, segmented, switchInput, tenorWords, ownPart } from "./ui.js";
import { registerEditor, one } from "./form.js";
import { formulaBlock, roundShown, mva as flatMVA, leafSource } from "./widgets.js";
import { alsoSet } from "./alsoset.js";

const FDA = "account_value.contract.";
const FIA = "fixed_indexed_annuity.contract.";
const CREDITING = "account_value.crediting";
const given = (x) => x !== undefined && x !== null && x !== "";
const isObj = (v) => v !== null && typeof v === "object" && !Array.isArray(v);

// first is a Varying value's value for every policy, else its first
// rule's (a worked example reads one).
const first = (v) => { const x = one(v); if (x !== undefined) return x; return Array.isArray(v) && v[0] && "when" in v[0] ? v[0].value : v; };

// signed is a rate as a percentage, "−10%" (the Go read-backs' shareWord).
const signed = (x) => pctText(x);

// guaranteeMonths is the crediting's guarantee period in months, when
// every rule has the same one; null when it varies or is not set.
export function guaranteeMonths(values) {
  const v = values[CREDITING];
  const rules = Array.isArray(v) ? v : v ? [{ value: v }] : [];
  const ms = [...new Set(rules.map((r) => r && isObj(r.value) ? Number(r.value.guarantee_months) : NaN))];
  return ms.length === 1 && Number.isInteger(ms[0]) && ms[0] > 0 ? ms[0] : null;
}

// link is a link scrolling to the element with id (another block).
const link = (text, id) => h("a", { href: "#", "data-link": id, onclick: (e) => { e.preventDefault(); const t = document.getElementById(id); if (t) t.scrollIntoView({ behavior: "smooth", block: "center" }); } }, text);

// ---- the formula --------------------------------------------------------

const AV = 100000;

// mcvAfter is the minimum cash value after n months from one premium of
// AV, each month grown at the rate and less a twelfth of the fee.
function mcvAfter(pct, rate, fee, n) {
  let v = pct * AV;
  for (let m = 0; m < n; m++) v = Math.max(v * Math.pow(1 + rate, 1 / 12) - fee / 12, 0);
  return v;
}

// surrenderFormula is the block's formula in words, its lines from the
// page's choices (the MVA only while on; the free amount on a
// full surrender; the minimum while on), and a worked example: policy year
// 3, an account value of 100,000, an MVA of +0.01, the page's charge and
// free amount, the minimum cash value after 2 years from a 100,000
// premium.
function surrenderFormula(ctx) {
  const c = (ctx.fields || [])[0] && ctx.fields[0].startsWith(FDA) ? FDA : FIA;
  const values = ctx.values;
  const block = h("div", { class: "surrender-formula", "data-surrender-formula": "" });
  const draw = () => {
    const mvaOn = values[c + "market_value_adjustment"] != null && (!ctx.form || ctx.form.featureOn("mva"));
    const partial = values[c + "free_withdrawal_on_full_surrender"] === false || values[c + "free_withdrawal_on_full_surrender"] === "false";
    const pct = Number(first(values[c + "minimum_cash_value.premium_pct"])) || 0;
    const minOn = pct > 0;
    const lines = [["Surrender value = ", { input: "free amount" }, " + (account value − ", { input: "free amount" }, ") × (1 ", mvaOn ? ["+ ", { input: "MVA" }, " "] : "", "− ", { input: "surrender charge" }, ")"].flat()];
    const constraints = [];
    if (minOn) constraints.push(["never less than the ", { input: "minimum cash value" }]);
    if (partial) constraints.push("on a full surrender the free amount is 0: it is free only as a withdrawal");
    const example = () => {
      const sc = first(values[c + "surrender_charge_by_policy_year"]);
      const charge = Array.isArray(sc) ? Number(sc[2] ?? 0) || 0 : 0;
      const free = partial ? 0 : Number(first(values[c + "free_withdrawal"]) ?? 0) || 0;
      const m = mvaOn ? 0.01 : 0;
      const freeAmt = free * AV;
      const sv = Math.max(0, freeAmt + (AV - freeAmt) * (1 + m - charge));
      let w = `in policy year 3, an account value of 100,000${mvaOn ? " and an MVA of +1%" : ""}: ${roundShown(freeAmt, 0)} + ${roundShown(AV - freeAmt, 0)} × (1 ${mvaOn ? "+ 0.01 " : ""}− ${decimalText(charge)}) = ${roundShown(sv, 0)}`;
      if (minOn) {
        const g = mcvAfter(pct, Number(first(values[c + "minimum_cash_value.rate"])) || 0, Number(first(values[c + "minimum_cash_value.annual_fee"])) || 0, 24);
        w += `; the minimum cash value after 2 years from a 100,000 premium is ${roundShown(g, 0)}, so the surrender pays ${roundShown(Math.max(sv, g), 0)}`;
      }
      return w + ".";
    };
    const f = formulaBlock({ name: "surrender_value", lines, constraints, example });
    fill(block, f);
  };
  draw();
  block.update = draw;
  return block;
}
registerEditor("formula:surrender_value", surrenderFormula);

// ---- the market value adjustment ------------------------------------------

// The MVA's formulas in words, by formula, and the example's inputs.
const MVA_LINES = {
  standard: ["MVA = ((1 + ", { input: "crediting rate" }, ") ÷ (1 + ", { input: "market rate" }, ")) to the power of the ", { input: "years left" }, " − 1"],
  linear: ["MVA = (", { input: "crediting rate" }, " − ", { input: "market rate" }, ") × ", { input: "years left" }],
};
const EX = { i: 0.045, j: 0.055, n: 3 };
const mvaOf = (formula, i, j, n) => (formula === "linear" ? (i - j) * n : Math.pow((1 + i) / (1 + j), n) - 1);
const four = (x) => signed(+x.toFixed(4));

// mvaSummary is the MVA's one line: "On: 5-year period, 5y scenario rate
// + 0.5%, between −10% and 10%".
export function mvaSummary(v, months) {
  const p = given(months) ? months : v.period_months;
  const parts = [];
  if (given(p)) parts.push(Number(p) % 12 === 0 ? `${Number(p) / 12}-year period` : `${p}-month period`);
  if (v.formula === "linear") parts.push("linear");
  const m = isObj(v.market_rate) ? v.market_rate : null;
  if (m && given(m.tenor)) parts.push(`${m.tenor} scenario rate${Number(m.spread) ? (Number(m.spread) > 0 ? " + " : " − ") + pctText(Math.abs(Number(m.spread))) : ""}`);
  else if (m && given(m.rate)) parts.push(`a fixed ${pctText(m.rate)}`);
  else parts.push("market rate not set");
  if (given(v.floor) && given(v.cap)) parts.push(`between ${signed(v.floor)} and ${signed(v.cap)}`);
  else if (given(v.floor)) parts.push(`at least ${signed(v.floor)}`);
  else if (given(v.cap)) parts.push(`at most ${signed(v.cap)}`);
  if (v.limit_to_surrender_charge) parts.push("within the surrender charge");
  if (v.renews === false) parts.push("none after the period");
  return "On: " + parts.join(", ");
}

// The MVAs opened for editing, by field key, across the page's redraws.
const opened = new Set();

// part is one labeled input of the MVA's terms, data-part its inner key
// (a loader error goes on it); label is text, or text and its tag.
const part = (key, label, ...body) => h("div", { class: "field", "data-part": key }, h("span", { class: "label" }, ...[].concat(label)), ...body);

// fdaMVA is an FDA's market value adjustment: its summary and Edit, and
// open, its terms. Its period is the crediting's guarantee period, written
// whenever the value is and when the guarantee period changes.
function fdaMVA(def, value, onChange, ctx) {
  const v = isObj(value) ? { ...value } : {};
  // asRun is the terms with each choice the file leaves out as the run has it
  // (def.part_blanks, the loader's own); on every product (ownPart) a
  // choice left out is each product's own, so it stays out.
  const asRun = () => ({ ...(ownPart(ctx) ? {} : def.part_blanks), ...Object.fromEntries(Object.entries(v).filter(([, x]) => given(x))) });
  const values = ctx.values || {};
  const box = h("div", { class: "mva", "data-mva": "" });
  let months = guaranteeMonths(values);
  const emit = () => {
    if (months) v.period_months = months;
    onChange({ ...v });
  };
  const key = def.key + "|" + (ctx.rule ?? "");
  if (!isObj(v.market_rate) || !given(v.market_rate.tenor ?? v.market_rate.rate)) opened.add(key);
  const draw = () => {
    const open = opened.has(key);
    const summary = h("div", { class: "row mvasum" }, h("span", { class: "summary", "data-mva-summary": "", text: mvaSummary(asRun(), months) }),
      button(open ? "Done" : "Edit", () => { if (open) opened.delete(key); else opened.add(key); draw(); }, "link small", { "data-mva-edit": "" }));
    fill(box, summary, open ? terms() : null);
  };
  const terms = () => {
    const formula = asRun().formula === "linear" ? "linear" : "standard";
    // On every product (ownPart) a choice not made is each product's
    // own: none is marked, so that the one picked is written.
    const marked = (key, blank) => (ownPart(ctx) && !given(v[key]) ? undefined : blank);
    const example = () => {
      const a = mvaOf(formula, EX.i, EX.j, EX.n), b = mvaOf(formula === "linear" ? "standard" : "linear", EX.i, EX.j, EX.n);
      return `crediting rate ${pctText(EX.i)}, market rate ${pctText(EX.j)}, ${EX.n} years left: MVA = ${four(a)} (${formula}; ${formula === "linear" ? "standard" : "linear"}: ${four(b)}).`;
    };
    const fb = formulaBlock({ name: "mva", lines: [MVA_LINES[formula]], example });
    const m = isObj(v.market_rate) ? { ...v.market_rate } : {};
    const tenors = (ctx.choices && ctx.choices.tenors) || [];
    const tenorOpts = [...new Set([...(tenors.length ? tenors : ["5y"]), ...(given(m.tenor) ? [m.tenor] : [])])];
    const setMarket = () => { v.market_rate = { ...m }; emit(); fill(sum(), mvaSummary(asRun(), months)); };
    const sum = () => box.querySelector("[data-mva-summary]");
    const tenor = h("select", { "aria-label": "Market rate tenor", "data-key": "market_rate.tenor", onchange: () => { m.tenor = tenor.value; delete m.rate; if (!given(m.scalar)) m.scalar = 1; setMarket(); } },
      !given(m.tenor) ? h("option", { value: "", text: ownPart(ctx) || "—" }) : null, tenorOpts.map((t) => h("option", { value: t, text: tenorWords(t), selected: t === m.tenor })));
    // The spread and the limits: the standard field (UI03, leafSource); the
    // whole MVA varies by policy above it.
    // (Its own table page by its key in the MVA; none in a rule among several.)
    const at = (k) => (ctx.field && ctx.field.key === def.key && !ctx.inRule ? def.key + "." + k : "");
    const leaf = (label, x, set, blank, k, beside) => leafSource(label, x, (y, quiet) => {
      const was = !isObj(x);
      set(y);
      if (!quiet && !(typeof y === "number" && was)) draw();
    }, { place: at(k), beside, unit: "rate / year", blank, ctx, varyNote: "the whole MVA varies by policy: its Varies by" });
    const spread = leaf("Market rate spread", m.spread, (x) => { if (given(x)) m.spread = x; else delete m.spread; if (!given(m.tenor)) { m.tenor = tenorOpts[0]; delete m.rate; } setMarket(); }, "0", "market_rate.spread", given(m.tenor) || given(m.rate) ? "market_rate.spread" : "");
    spread.dataset.key = "market_rate.spread";
    if (spread.input) spread.input.dataset.key = "market_rate.spread";
    const limit = (k, label) => {
      const el = leaf(label, v[k], (x) => { if (given(x)) v[k] = x; else delete v[k]; emit(); fill(sum(), mvaSummary(asRun(), months)); }, "no limit", k);
      el.dataset.key = k;
      if (el.input) el.input.dataset.key = k;
      return el;
    };
    // The charge limit is a switch; on every product neither answer is
    // marked until one is picked.
    const LIMIT = "Never more than the year's surrender charge, either way";
    const setLimit = (on) => { v.limit_to_surrender_charge = on; emit(); fill(sum(), mvaSummary(asRun(), months)); };
    const limited = ownPart(ctx) ? segmented(LIMIT, [[true, "Yes"], [false, "No"]], marked("limit_to_surrender_charge", v.limit_to_surrender_charge), setLimit)
      : switchInput(LIMIT, !!asRun().limit_to_surrender_charge, setLimit);
    // The market rate's scale and a fixed rate are the file's only.
    const undrawn = {};
    if (given(m.scalar) && Number(m.scalar) !== 1) undrawn["market_rate.scalar"] = m.scalar;
    if (given(m.rate)) undrawn["market_rate.rate"] = m.rate;
    const yearsLeft = months ? `${decimalText(months / 12)} ${months === 12 ? "year" : "years"} from issue` : null;
    return h("div", { class: "fields mvaterms", "data-mva-terms": "" },
      part("formula", "Formula", segmented("MVA formula", [["standard", "Standard"], ["linear", "Linear"]], marked("formula", formula), (x) => { v.formula = x; emit(); draw(); })),
      fb,
      part("crediting", "Crediting rate", h("div", { class: "help" }, "The rate declared for the current guarantee period (", link("Crediting rates", "field-" + CREDITING), ").")),
      part("market_rate", "Market rate", h("div", { class: "sentence" }, tenor, h("span", { text: " scenario rate + " }), spread)),
      part("period_months", "Years left", h("div", { class: "help", "data-years-left": "" },
        yearsLeft ? ["In the guarantee period: " + yearsLeft + " (", link("Crediting", "field-" + CREDITING), ")."]
          : ["The crediting's guarantee period varies by policy or is not set: set it under ", link("Crediting", "field-" + CREDITING),
            given(v.period_months) ? `; the file's MVA period is ${v.period_months} months.` : "."])),
      part("renews", "After the period", segmented("After the period", [[true, "A new period starts"], [false, "No MVA"]], marked("renews", asRun().renews), (x) => { v.renews = x; emit(); fill(sum(), mvaSummary(asRun(), months)); })),
      part("floor", "Limits", h("div", { class: "sentence" }, h("span", { text: "Between " }), limit("floor", "MVA floor"), h("span", { text: " and " }), limit("cap", "MVA cap")),
        h("div", { class: "help", text: ownPart(ctx) ? `Blank: ${ownPart(ctx)}.` : "Blank: no limit." })),
      part("limit_to_surrender_charge", "", h("div", { class: "row" }, limited, h("span", { text: LIMIT }))),
      h("div", { class: "note small", "data-mva-note": "", text: "No MVA on partial withdrawals or on the free amount." }),
      alsoSet({ value: undrawn, drawn: new Set(), schema: [], advanced: ctx.advanced, product: ctx.product }));
  };
  // The period follows the guarantee period: now, and at once when the
  // crediting changes (the guarantee period typed under Crediting
  // guarantees), told by the form in the same turn as the change, so a
  // save never has the one without the other (the form drops the listener
  // when it draws again).
  const sync = () => {
    const now = guaranteeMonths(values);
    if (now === months && (!now || Number(v.period_months) === now)) return;
    months = now;
    if (months && touched()) emit();
    draw();
  };
  // An MVA just switched on (no market rate yet) holds its default until
  // edited: turning it off again asks nothing.
  const touched = () => isObj(v.market_rate);
  // (A period left out is the guarantee period already: nothing to write.)
  if (months && given(v.period_months) && Number(v.period_months) !== months && touched()) emit();
  draw();
  if (ctx.form && ctx.form.onChange) ctx.form.onChange((k) => { if (k === CREDITING && box.isConnected) sync(); });
  return box;
}

// The FDA's MVA period follows the crediting's guarantee period whether
// or not the MVA is drawn (they are on different pages: Crediting rates,
// Product features › Market value adjustment): an MVA with a market rate
// set takes the new period. Returns the keys it wrote.
registerEditor("after:" + CREDITING, ({ values }) => {
  const key = FDA + "market_value_adjustment";
  const months = guaranteeMonths(values);
  const cur = values[key];
  if (!months || cur === null || cur === undefined) return [];
  const follow = (v) => (isObj(v) && isObj(v.market_rate) && Number(v.period_months) !== months ? { ...v, period_months: months } : v);
  const next = Array.isArray(cur) ? cur.map((r) => (r && "value" in r ? { ...r, value: follow(r.value) } : r)) : follow(cur);
  if (JSON.stringify(next) === JSON.stringify(cur)) return [];
  values[key] = next;
  return [key];
});

// The FDA follows its crediting guarantee period. The FIA edits its period
// and reference rate directly, using the shared MVA fields.
register("v_mva", (def, value, onChange, ctx) => {
  if (def.key?.startsWith(FDA)) return fdaMVA(def, value, onChange, ctx || {});
  return flatMVA(def, value, onChange, ctx);
});
