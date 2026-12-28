// loans.js: the product page's Loans (SPEC_V14; UI01_4d). Only each
// policy's balance at the valuation date is projected, grown at the loan
// rate and never repaid. The Rates group's first two rows are this
// widget's: the loan balance at the valuation date (the in-force file's
// loan_balance, a source field on In-force whose pick maps the column,
// UI01_6a) and the loan rate charged, the standard source field (UI03):
// Default, Value (charged_rate), In-force (each record's loan_rate: the
// column picked from the tab's menu is mapped through the product page's
// in-force sources; the rate typed is then a sub-row, a loan's with none,
// blank for 0%; SPEC_V15), Table and Varies by….
// Above the block's read-back, the statements' choice: the projection's
// financials file's policy_loans, saved to that file at once. The words
// are the Go describer's (loans.go), given what the page knows of the
// in-force file and the statements (the $ context keys).

import { policyLoans } from "./choice_binding.js";
import { api } from "./api.js";
import { h, fill, clone, decimalText, num, typing, heldBefore, basename, dirname, resolvePath, tableChoices, browseTable } from "./ui.js";
import { registerEditor, one, flat } from "./form.js";
import { sourceField, blankShort, sourceMenu, relTable } from "./kit.js";
import { inforceColumns, leafSource } from "./widgets.js";
import { varyWhole } from "./varies.js";
import { rateRows } from "./rates.js";
import { kitRow } from "./premiums.js";
import { inforcePick } from "./inforcemap.js";
import { choiceReplaced, readingColumn } from "./picker.js";

const RATE_FIELD = "loan_rate", BALANCE_FIELD = "loan_balance";

// facts are what the in-force file holds of loans, through the product
// page's sources (ctx.inforce): the balance and rate columns (the format's
// words, "" when not read), the policies with a loan and of them those
// with a rate; null while no file is read.
function facts(ctx) {
  const link = ctx.inforce && ctx.inforce.shown ? ctx.inforce : null;
  const s = link ? link.summary() : null;
  if (!s) return null;
  const where = (name) => {
    const mp = (s.mapped || {})[name];
    return mp && mp.columns && mp.columns.length ? mp.columns.join(", ") : "";
  };
  const typed = ((s.mapped || {})[RATE_FIELD] || {}).value;
  return { balance: where(BALANCE_FIELD), rate: where(RATE_FIELD), typed: typed != null && typed !== "" ? typed : null,
    policies: s.loans ? s.loans.policies : null, withRate: s.loans ? s.loans.with_rate : null, columns: inforceColumns(s) };
}

const count = (n, one, many) => `${Number(n).toLocaleString("en-US")} ${n === 1 ? one : many}`;

// The Rates group's rows (widgetPolicyLoans, a rows widget): the loan
// balance, then the loan rate charged as the standard source field
// (UI03): Default (charged_rate left out: each record's loan_rate, 0% for
// a loan with none), Value (one rate), In-force (the format's
// loan_rate column, picked from the tab's menu and mapped through the
// product page's in-force sources; the rate of a loan with none is then a
// sub-row, the standard field again), Table (the rate read per policy
// from a CSV) and Varies by… (rules). A rate read from the interest
// scenario ({tenor, ...}), read per policy or varying by policy is drawn
// by the rate's own rows (rates.js).
registerEditor("policy_loans", (f, value, onChange, ctx) => {
  const link = ctx.inforce && ctx.inforce.shown ? ctx.inforce : null;
  const box = h("div", { class: "krowset loans", "data-loans": "" });
  let rules = Array.isArray(value) && value.length ? clone(value) : null;
  // one is the rate for every policy (null: left out; undefined: it varies).
  const single = () => (rules === null ? null : one(rules));
  const setHeld = (v) => { rules = v === null || v === undefined || v === "" ? null : flat(v); onChange(rules); };
  // Varies by…: the rate's rules (a rule per value of a field, or the rules
  // editor in the rate's row: nothing changes until a rule does).
  const vary = (at) => varyWhole(at, ctx, single() ?? f.default ?? 0.06, { f: { ...f, name: "Loan rate charged" }, was: rules, inheritKey: ctx.form && ctx.form.fields.some((g) => g.key === f.key) ? f.key : undefined, 
    set: (r) => { rules = r; onChange(rules); }, draw: () => draw() });
  // mapRate maps a column to loan_rate (or, with "", stops reading it).
  const mapRate = async (col) => {
    if (!link) return;
    const ok = await readingColumn(() => link.writeFormat((L) => { if (col) L.fields[RATE_FIELD] = { column: col }; else delete L.fields[RATE_FIELD]; }), choiceReplaced);
    if (ok && !col && single() == null) setHeld(f.default ?? 0.06);
    draw();
  };
  const rel = (p) => relTable(ctx.dir, p);
  // rateField is the loan rate charged as the standard field: mode is
  // default, value or inforce (the format's column shown).
  const rateField = (mode, shown, cols) => {
    const held = single();
    const menu = async () => {
      const tables = await tableChoices(ctx.dir || "", "");
      const { items, opt: mopt } = sourceMenu({ mode, blank: f.blank ? blankShort(f.blank) : "", columns: link ? cols : [], columnOn: (c) => mode === "inforce" && shown === c.value, tables });
      return { items, opt: mopt, pick: async (v) => {
        if (!v) return;
        if (v === "default") { if (mode === "inforce") await mapRate(""); setHeld(null); draw(); return; }
        if (v === "value") { if (mode === "inforce") return mapRate(""); if (held == null) { setHeld(f.default ?? 0.06); draw(); } return; }
        if (v.startsWith("inforce:")) return mapRate(v.slice(8));
        if (v === "browse") { const p = await browseTable(ctx.dir || "", "", "Loan rate charged"); if (p) { setHeld({ rate: { from_table: rel(p) } }); draw(); } return; }
        if (v.startsWith("table:")) { setHeld({ rate: { from_table: rel(v.slice(6)) } }); draw(); return; }
        if (v === "more:Varies by…") return vary(el.querySelector(".src") || el);
      } };
    };
    const err = h("div", { class: "errtext", "data-num-err": "" });
    const put = typing(setHeld, heldBefore(held, setHeld));
    const el = sourceField({ name: "Loan rate charged", mode, value: mode === "inforce" ? shown : decimalText(held), unit: "rate / year",
      blankMeaning: f.blank, inherited: !!ctx.inherited, menu, pick: true,
      // On a sensitivity's page: the field's state (Base while the
      // sensitivity does not change the rate, P3, P5).
      sensitivity: mode === "inforce" ? null : ctx.sensitivity || (ctx.sensPart ? ctx.sensPart("rate", one(ctx.sensBase ?? null) ?? null, held, (x) => { setHeld(x); draw(); },
        typeof one(ctx.sensBase ?? null) === "number" ? decimalText(one(ctx.sensBase)) : undefined) : null),
      onValue: (t) => {
        const x = num(t);
        err.textContent = Number.isNaN(x) ? `Must be a number — you typed ${t.trim()}` : "";
        el.classList.toggle("err", Number.isNaN(x));
        put(x);
      } });
    el.err = err;
    if (el.input) el.input.dataset.rate = "";
    return el;
  };
  const draw = () => {
    const x = facts(ctx);
    const fromFile = !!(x && (x.rate || x.typed != null));
    const cols = (x && x.columns) || [];
    const rows = [];
    // The loan balance: each policy's own, its In-force pick mapping
    // loan_balance to a column of the file format (UI01_6a).
    const bal = inforcePick({ key: BALANCE_FIELD, name: "Loan balance at the valuation date", unit: "$", onMapped: () => draw() }, ctx);
    rows.push(kitRow("Loan balance at the valuation date", bal, { note: x && x.balance && x.policies != null ? count(x.policies, "policy", "policies") + " with a loan" : "",
      attrs: { "data-loan-balance": x ? x.balance : "" } }));
    const held = single();
    if (held === undefined || (held && typeof held === "object")) {
      // A scenario rate, a rate read per policy, or one varying by policy:
      // the rate's own rows.
      const r = rateRows({ ...f, name: "Loan rate charged" }, rules, (next) => { rules = next; onChange(rules); }, ctx, { rateLabel: "Loan rate charged" });
      r.dataset.loanRate = "";
      rows.push(r);
      box.replaceChildren(...rows);
      return;
    }
    if (fromFile) {
      const source = x.rate ? x.rate : `${x.typed} (the format's)`;
      const tab = rateField("inforce", source, cols);
      tab.dataset.loanRead = source;
      rows.push(kitRow("Loan rate charged", tab, { attrs: { "data-loan-rate": "", "data-loan-file": "" } }));
      const known = x.policies != null;
      const missing = known ? x.policies - x.withRate : 0;
      // What a loan with none runs at, said again as the rate is typed.
      const noteOf = (rate) => !known ? "" : missing
        ? `${missing.toLocaleString("en-US")} of ${count(x.policies, "policy", "policies")} with a loan ${missing === 1 ? "has" : "have"} no rate in ${x.rate || "the file"}: ` +
          (rate == null ? "they run at 0%" : "they take this rate")
        : `Every one of the ${count(x.policies, "policy", "policies")} with a loan has its own rate`;
      // The rate of a loan with none (charged_rate): the standard field.
      const one_ = leafSource("Loan rate where a policy has none", held, (y) => {
        if (y && typeof y === "object") { setHeld({ rate: y }); draw(); return; }
        setHeld(y);
        const small = oneRow.querySelector(".lbl small");
        if (small) small.textContent = oneRow.dataset[missing ? "loanMissing" : "loanAll"] = noteOf(y);
      }, { unit: "rate / year", placeholder: "0", ctx, vary });
      const note = noteOf(held);
      const oneRow = kitRow("Where a policy has none", one_,
        { sub: true, note, attrs: { "data-loan-one": "", [missing ? "data-loan-missing" : "data-loan-all"]: note } });
      rows.push(oneRow);
    } else {
      const el = rateField(held == null ? "default" : "value", "", cols);
      const r = kitRow("Loan rate charged", el, { attrs: { "data-loan-rate": "", "data-loan-one": "" } });
      r.querySelector(".lbl").append(el.err);
      rows.push(r);
    }
    box.replaceChildren(...rows);
  };
  draw();
  if (link && link.listen) link.listen(draw, () => box.isConnected);
  return box;
});

// The read-back's extra (the layout's read_back extra policy_loans): the
// statements' choice, and the page's context for the words.
registerEditor("extra:policy_loans", (ctx) => {
  const link = ctx.inforce && ctx.inforce.shown ? ctx.inforce : null;
  const el = h("div", { class: "row loan-statements", id: "field-loan-statements", "data-loan-statements": "" });
  let fin = null; // {path, doc} of the projection's financials file; false without one
  let treatment;
  const lbl = (small) => h("div", { class: "lbl" }, h("span", { text: treatment?.field.name ?? "In the financial statements" }), small ? h("small", {}, small) : null);
  const draw = () => {
    if (fin === null) { fill(el, lbl("Reading the projection's settings…")); return; }
    if (fin === false) {
      fill(el, lbl(h("span", { "data-loan-no-statements": "" }, "This projection writes no financial statements: choose an asset selection on ",
        h("a", { href: "#/projection?s=asset-portfolio-card", text: "the projection's Asset portfolio" }))));
      return;
    }
    const control = treatment.bind(fin, {
      mode: ctx.sensitivity ? "readonly" : "immediate", changed: ctx.again, idPrefix: "loan-statements",
    });
    if (ctx.sensitivity) control.dataset.loanStatementsBase = "";
    fill(el, lbl(ctx.sensitivity ? `Set in ${basename(fin.path)} for every product; a sensitivity does not change it`
      : `Saved in ${basename(fin.path)}, for every product in this projection`), control);
  };
  (async () => {
    try {
      treatment = policyLoans(await api.schema());
      const st = await api.state();
      const run = st.run_file ? await api.doc("run", st.run_file, "", true) : null;
      const p = run && run.values.financials;
      if (!p || p === "none") { fin = false; } else {
        const path = resolvePath(dirname(st.run_file), p);
        const doc = await api.doc("financials", path, "", true);
        fin = doc && doc.exists !== false && !doc.error ? { path, doc } : false;
      }
    } catch { fin = false; }
    draw();
    ctx.again();
  })();
  draw();
  if (link && link.listen) link.listen(() => ctx.again(), () => el.isConnected);
  return {
    el,
    // context is what the words read beside the block's values.
    context: () => {
      const x = facts(ctx);
      const out = { "$statements.policy_loans": fin ? treatment.read(fin.doc.values) : "" };
      if (x && x.policies != null) Object.assign(out, { "$loans.policies": x.policies, "$loans.with_rate": x.withRate });
      out["$loans.rate_column"] = x ? x.rate || (x.typed != null ? "format" : "") : "";
      return out;
    },
  };
});
