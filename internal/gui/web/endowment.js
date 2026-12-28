// endowment.js: the endowment's survival benefits (SPEC_V12), drawn in
// Contractual terms › Benefits: a payment table per varies-by rule (the
// varies-by editor over schedules), each row a payment at the end of a
// policy year as a share of face, ✕ per row, + Add a payment, "Every N
// years…" (fills a regular pattern), and a total row, "Total before
// maturity", which checks the engine's rule while the death benefit falls
// by the share paid (face_after_survival_benefit: reduced): the survival
// benefits then add up to at most 1. A rule whose schedule is empty is
// none for its policies, and reads "None". The block's read-back is the
// Go describer's (endowment.go).

import { h, button, fill, register, rateBox, num, typing, heldBefore, checkNumber, decimalText, pctText } from "./ui.js";
import { registerEditor } from "./form.js";
import { variesEditor } from "./varies.js";

// AFTER is the death benefit after a survival benefit: the total's check
// reads it.
const AFTER = "endowment.face_after_survival_benefit";

const YEAR = "Paid at the end of policy year";
const SHARE = "Share of face";

// The widget of the layout item (widgetSurvivalBenefits): the varies-by
// editor, each rule's value a payment table.
registerEditor("survival_benefits", (f, value, onChange, ctx) =>
  variesEditor({ ...f, kind: "v_survival_benefits" }, value, onChange, ctx));

// sumOf is the shares' total, blanks counted as 0.
const sumOf = (rows) => rows.reduce((t, r) => t + (Number.isFinite(Number(r.pct_of_face)) && r.pct_of_face !== null && r.pct_of_face !== "" ? Number(r.pct_of_face) : 0), 0);

// yearBox is a whole number box: onValue(x) with the number, or null when
// blank; text that is not a whole number marks the box and is not written.
function yearBox(label, value, onValue, onDone, attrs = {}) {
  const read = (t) => { const x = num(t); return x === null || Number.isNaN(x) || Number.isInteger(x) ? x : NaN; };
  const put = typing(onValue, heldBefore(value, onValue));
  const inp = h("input", { type: "text", class: "inp year", inputMode: "numeric", value: value ?? "", "aria-label": label, ...attrs,
    oninput: () => put(checkNumber(inp, read)),
    onchange: () => onDone && onDone() });
  return inp;
}

// paymentTable is one schedule: [{policy_year, pct_of_face}], in
// increasing policy years (a year typed is put in its place when the box
// is left). Keys a payment holds beside the two are kept.
function paymentTable(def, value, onChange, ctx) {
  let rows = (Array.isArray(value) ? value : []).map((r) => ({ ...r }));
  const box = h("div", { class: "survival", "data-survival": "" });
  // A payment is written once it has both its year and its share: a row
  // still blank (a payment just added) is the page's alone, so the loader
  // never sees it half given.
  const given = (x) => x !== undefined && x !== null && x !== "";
  // One that had both and has one cleared is left out too, and the page
  // says so.
  const whole = (r) => given(r.policy_year) && given(r.pct_of_face);
  const had = new WeakSet(rows.filter(whole));
  const leftOut = h("div", { class: "muted small", "data-sb-left-out": "" });
  const sayLeft = () => {
    const n = rows.filter((r) => had.has(r) && !whole(r)).length;
    leftOut.textContent = n ? `${n === 1 ? "One payment is" : n + " payments are"} left out when saved: the year or the share is blank.` : "";
  };
  const emit = () => {
    onChange(rows.filter(whole).map((r) => ({ ...r })));
    rows.filter(whole).forEach((r) => had.add(r));
    sayLeft();
  };
  const reduced = () => ((ctx.values && ctx.values[AFTER]) || "unchanged") === "reduced";
  let every = null; // the pattern helper's inputs while open
  const total = h("div", { class: "sb-total", "data-sb-total": "" });
  const err = h("div", { class: "errtext hidden", "data-sb-error": "" });
  const sayTotal = () => {
    const t = +sumOf(rows).toPrecision(12);
    const over = reduced() && t > 1 + 1e-12;
    fill(total, h("span", { class: "sb-cell sb-year muted", text: "Total before maturity" }),
      h("span", { class: "sb-cell sb-share" }, h("span", { class: "mono", "data-sb-sum": "", text: decimalText(t) }), h("span", { class: "pct-echo", text: "= " + pctText(t) })));
    err.textContent = over ? `The survival benefits add up to ${pctText(t)} of the face: with the death benefit falling by the share paid, they must add up to at most 100%.` : "";
    err.classList.toggle("hidden", !over || !rows.length);
    total.classList.toggle("error", over);
  };
  if (ctx.form && ctx.form.watch) ctx.form.watch([AFTER], () => { if (box.isConnected) sayTotal(); });
  const sort = () => {
    const sorted = rows.slice().sort((a, b) => (a.policy_year ?? Infinity) - (b.policy_year ?? Infinity));
    if (sorted.some((r, i) => r !== rows[i])) { rows = sorted; emit(); draw(); }
  };
  // add is the next payment: the gap of the last two after the last (5
  // after the first), at the last one's share.
  const add = () => {
    const n = rows.length;
    const last = n ? rows[n - 1] : null;
    const gap = n > 1 && Number.isInteger(last.policy_year) && Number.isInteger(rows[n - 2].policy_year) ? last.policy_year - rows[n - 2].policy_year : 5;
    rows.push({ policy_year: last && Number.isInteger(last.policy_year) ? last.policy_year + Math.max(gap, 1) : 5, pct_of_face: last ? last.pct_of_face ?? null : null });
    emit();
    draw();
  };
  // fillPattern writes every n years from year n to year until, share
  // each, in place of the payments.
  const fillPattern = (n, share, until) => {
    rows = [];
    for (let y = n; y <= until; y += n) rows.push({ policy_year: y, pct_of_face: share });
    every = null;
    emit();
    draw();
  };
  const patternForm = () => {
    const v = every;
    const ok = () => Number.isInteger(v.n) && v.n >= 1 && Number.isInteger(v.until) && v.until >= v.n && v.share !== null && Number.isFinite(v.share);
    const go = button("Fill", () => { if (ok()) fillPattern(v.n, v.share, v.until); }, "small", { "data-sb-fill": "" });
    const check = () => { go.disabled = !ok(); };
    const f = h("div", { class: "sb-every row", "data-sb-pattern": "" },
      h("span", { text: "Every" }), yearBox("Every how many years", v.n, (x) => { v.n = x; check(); }, null, { "data-sb-every-n": "" }), h("span", { text: "years," }),
      rateBox("Share of face each", v.share, (x) => { v.share = x; check(); }, { share: true, key: "every-share" }), h("span", { text: "each, until year" }),
      yearBox("Until policy year", v.until, (x) => { v.until = x; check(); }, null, { "data-sb-every-until": "" }),
      go, button("Cancel", () => { every = null; draw(); }, "link small"),
      rows.length ? h("div", { class: "help", text: "Fill replaces the payments above." }) : null);
    check();
    return f;
  };
  const draw = () => {
    const head = h("div", { class: "sb-row sb-head" }, h("span", { class: "sb-cell sb-year", text: YEAR }), h("span", { class: "sb-cell sb-share", text: SHARE }), h("span", { class: "sb-cell sb-x" }));
    const body = rows.length ? rows.map((r, i) => h("div", { class: "sb-row", "data-sb-row": String(i) },
      h("span", { class: "sb-cell sb-year" }, yearBox(YEAR, r.policy_year, (x) => { r.policy_year = x; emit(); }, sort)),
      h("span", { class: "sb-cell sb-share" }, rateBox(SHARE, r.pct_of_face, (x) => { r.pct_of_face = x; emit(); sayTotal(); }, { share: true })),
      h("span", { class: "sb-cell sb-x" }, button("✕", () => { rows.splice(i, 1); emit(); draw(); }, "x", { "aria-label": "Remove the payment at the end of policy year " + (r.policy_year ?? "") }))))
      : [h("div", { class: "sb-row sb-none muted", "data-sb-none": "", text: "None: nothing is paid before maturity." })];
    sayTotal();
    sayLeft();
    fill(box, h("div", { class: "sb-table" }, head, ...body, rows.length ? total : null), leftOut, err,
      h("div", { class: "row small sb-actions" },
        button("+ Add a payment", add, "small", { "data-sb-add": "" }),
        every ? null : button("Every N years…", () => {
          const n = rows.length > 1 && Number.isInteger(rows[0].policy_year) && Number.isInteger(rows[1].policy_year) ? rows[1].policy_year - rows[0].policy_year : 5;
          every = { n, share: rows.length ? rows[0].pct_of_face ?? null : null, until: rows.length && Number.isInteger(rows[rows.length - 1].policy_year) ? rows[rows.length - 1].policy_year : 3 * n };
          draw();
        }, "small", { "data-sb-every": "" })),
      every ? patternForm() : null,
      h("div", { class: "help", text: "Share of face is the face at that time, after Face amount over time." }));
  };
  draw();
  return box;
}
register("v_survival_benefits", paymentTable);
