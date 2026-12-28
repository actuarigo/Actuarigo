// guarantees.js: the UL and IUL secondary guarantees block (SPEC_V11,
// internal/gui/guarantees.go), one block under Features and riders: a line
// on how the guarantees hold the policy; the guarantees, V0b's list item
// editor (lists.js) with a form of its own per guarantee, added kind first
// (Shadow account, Minimum premiums, Specified premium), each collapsed to
// its name and the read-back's summary; then the keys every guarantee
// shares (Tested, While the account value is zero, Lapse while
// guaranteed); then the read-back over the whole list (POST /api/describe,
// the block's key).
//
// A guarantee, open: its name, its test (fixed by its kind), Runs (To age,
// For policy years, For life), the test as a formula in words with a
// worked example, A missed premium, Policy loans (only with policy loans),
// then its kind's inputs: a minimum premium per 1,000 of face or an
// amount, how it accumulates and withdrawals; a specified premium or each
// policy's own; a shadow account's interest and its own charges, in V4's
// charges table (charges.js) with one column. A value that varies by
// policy opens in the varies-by editor. The keys the form does not draw
// (the shadow COI's rate basis) are listed under Also set in the file.

import { h, button, field, fill, clone, decimalText, pctText, rangeEditor, segmented, rateBox, switchInput } from "./ui.js";
import { registerEditor, flat, one, editor, formOf } from "./form.js";
import { leafRow, tableRulesField } from "./itempage.js";
import { row, tablePages, tablePart } from "./kit.js";
import { variesEditor } from "./varies.js";
import { formulaBlock, roundShown, leafSchedule } from "./widgets.js";
import { alsoSet } from "./alsoset.js";
import { summary } from "./charges.js";
import { shell } from "./shell.js";
import { api } from "./api.js";
import { heldDraw, eitherOr } from "./picker.js";
import { BALANCES, pickOnSave } from "./guaranteebalances.js";

const given = (x) => x !== undefined && x !== null && x !== "";
const isObj = (v) => v !== null && typeof v === "object" && !Array.isArray(v);

// LEAD is the line at the top of the block (sgLead).
export const LEAD = "When the account value runs out, the policy stays in force while any guarantee that is still running passes its test.";

// KINDS are the kinds' names on the page and a new guarantee's name.
const KINDS = {
  shadow_account: { label: "Shadow account", name: "sg_shadow" },
  cumulative_premium: { label: "Minimum premiums", name: "sg_minimum" },
  specified_premium: { label: "Specified premium", name: "sg_specified" },
};

// part is one labeled input of a guarantee, data-part its inner key (the
// read-back puts a loader error on it).
const part = (key, label, ...body) => h("div", { class: "field sg-part", "data-part": key }, h("div", { class: "label" }, h("span", { class: "fname", text: label })), h("div", { class: "control" }, ...body));

// BONUS and LOADS are the keys of a shadow account's interest bonus, and of
// its premium load: one, or split at the target.
const BONUS = ["interest_bonus", "interest_bonus_from_year"];
const LOADS = ["premium_load_by_policy_year", "premium_load_up_to_target_by_policy_year", "premium_load_excess_by_policy_year"];

// open are the charges rows opened, by guarantee name and row id.
const open = new Set();

// guaranteeForm is a guarantee's open row (lists.js itemBody): item is
// the guarantee's values (Varying ones as rule lists), onChange called
// with it after each change.
function guaranteeForm(schema, item, onChange, ctx) {
  const box = h("div", { class: "fields sg-form", "data-guarantee": item.name || "" });
  const def = (k) => schema.find((f) => f.key === k) || { key: k, name: k, kind: "number" };
  // A Varying key's one value for every policy ({ok, v}); ok false when it
  // varies by policy.
  const sv = (k) => {
    const v = item[k];
    if (v === undefined || v === null) return { ok: true, v: null };
    const d = def(k);
    if (!/^v_/.test(d.kind)) return { ok: true, v };
    const x = one(v);
    return x === undefined ? { ok: false } : { ok: true, v: x };
  };
  // test is the formula block drawn, its example computed again after
  // each change.
  let test = null;
  const changed = () => { onChange(item); if (test) test.update(); };
  const forms = eitherOr(item);
  const set = (k, v) => {
    if (forms.lost(k, def(k).name)) return;
    if (v === undefined || v === null || v === "") delete item[k];
    else item[k] = v;
    changed();
  };
  const setOne = (k, x) => set(k, given(x) ? (/^v_/.test(def(k).kind) ? flat(x) : x) : null);
  // fromTable: a list by policy year read from a CSV table ({from_table}),
  // one for every policy: drawn as any item's (the varied field, its Table
  // opening the key's table page), never as rules.
  const fromTable = (k) => {
    const v = item[k];
    return Array.isArray(v) && v.length === 1 && v[0] && !Object.keys(v[0].when || {}).length && v[0].raw && typeof v[0].raw === "object" && typeof v[0].raw.from_table === "string";
  };
  const tableField = (k, name, unit) => editor("varied")({ ...def(k), kind: "v_vector", name, unit: unit || "", blank: "none", vec_start: 1 }, item[k] ?? null,
    (v) => set(k, v && v.length ? v : null), { ...ctx, name, sub: true, tableKey: placeOf(k) });
  const varies = (k) => variesEditor(def(k), item[k], (v) => { set(k, v); }, ctx);
  // placeOf is a key of the guarantee as its table page names it (its
  // place in the list); listField a list of it as the standard field
  // (widgets.js leafSchedule: Value, a Table opening that page).
  const placeOf = (k) => (ctx.itemPlace ? ctx.itemPlace + "." + k : "");
  const listField = (label, k, xs, put, unit, o = {}) => leafSchedule(label, xs, (x, quiet) => { put(x === null ? null : x); if (!quiet) draw(); }, {
    unit: unit || "", blank: "none", ctx, gridLabel: o.word, shape: o.shape, valueSmall: o.valueSmall, tableHref: placeOf(k) && tablePages.href ? tablePages.href(placeOf(k)) : null,
    listOnly: { columns: "Not read per policy", varies: "The guarantee varies by policy: in the file" } });
  // state: the choices not yet held in a value (a mode picked, nothing
  // typed), kept while the row is open.
  const state = {};
  const kind = item.kind;
  // A sensitivity's page (one product, ctx.sensPart, form.js): a guarantee
  // the base has (by name) has its numbers and how long it runs on Base
  // while they are the base's (SN2b §2).
  const bItem = ctx.sensPart && Array.isArray(ctx.sensBase) ? ctx.sensBase.find((b) => b && b.name === item.name) || null : null;
  const S = (k, words) => (bItem ? ctx.sensPart("sg." + item.name + "." + k, bItem[k], item[k], (x) => set(k, x), words) : null);
  const loans = !!(ctx.form && ctx.form.featureOn && ctx.form.featureOn("policy_loans"));

  // std is a number of the guarantee as the standard source field (UI04):
  // Default · Value · In-force · Table · Varies by…. A Varying key through
  // the varied input on its rules; a plain one through leafRow, written in
  // the file's form (the loader reads it per policy, items.go).
  // (opt.form: the choice it goes with, where another form of the key has its
  // own input.)
  const std = (k, label, unit, blank, opt = {}) => {
    const put = (x) => { if (!opt.form || !forms.lost(opt.form, label)) set(k, x); };
    const d = def(k);
    const sctx = { ...ctx, ...tablePart(placeOf(k)), sub: !!opt.sub, sensitivity: S(k) };
    if (/^v_/.test(d.kind) && editor("varied")) {
      const el = h("div", { class: "krowset sg-std", "data-part": k }, editor("varied")({ ...d, name: label, unit: unit ?? d.unit, blank: blank ?? d.blank }, item[k], (v) => put(v && v.length ? v : null), { ...sctx, name: label }));
      return el;
    }
    const el = leafRow(sctx, k, label, item[k], put, { unit: unit || "", blank: blank || "", sub: !!opt.sub });
    el.dataset.part = k;
    el.classList.add("sg-std");
    return el;
  };
  const num = (k, label, unit, opt = {}) => field({ key: k, name: label, kind: opt.integer ? "integer" : "number", unit }, sv(k).v, (x) => setOne(k, x),
    bItem ? { kit: true, sensitivity: S(k) } : undefined);
  const rate = (k, label, opt = {}) => rateBox(label, sv(k).v, (x) => setOne(k, x), { key: k, share: !!opt.share, unit: opt.unit || "" });

  function runs() {
    const mode = item.lifetime === true ? "life" : given(item.to_policy_year) ? "years" : given(item.to_age) ? "age" : state.runs || "age";
    const n = mode === "years" ? item.to_policy_year : mode === "age" ? item.to_age : null;
    const write = (m, x) => {
      delete item.to_age; delete item.to_policy_year; delete item.lifetime;
      if (m === "life") item.lifetime = true;
      else if (given(x)) item[m === "age" ? "to_age" : "to_policy_year"] = x;
      changed();
    };
    // Runs is what the number means; the number itself the standard
    // field (UI04), its meaning the segment's tooltip.
    const k = mode === "age" ? "to_age" : "to_policy_year";
    return [part("duration", "Runs",
      segmented("Runs", [["age", "To age", "To the policy anniversary at this attained age."], ["years", "For policy years", "To the end of this policy year."], ["life", "For life", "For the life of the policy."]], mode, (m) => { state.runs = m; forms.chose({ age: ["to_age"], years: ["to_policy_year"] }[m] || [], ["to_age", "to_policy_year"]); write(m, n); draw(); },
        { sensitivity: bItem ? (() => {
          const bm = bItem.lifetime === true ? "life" : given(bItem.to_policy_year) ? "years" : "age";
          const same = bm === mode && JSON.stringify([item.to_age, item.to_policy_year, item.lifetime]) === JSON.stringify([bItem.to_age, bItem.to_policy_year, bItem.lifetime]);
          return { state: same ? "base" : "", base: { age: "To age", years: "For policy years", life: "For life" }[bm], pick: () => {
            for (const x of ["to_age", "to_policy_year", "lifetime"]) { if (bItem[x] === undefined) delete item[x]; else item[x] = bItem[x]; }
            state.runs = bm; changed(); draw(); } };
        })() : null })),
      mode === "life" ? null : std(k, mode === "age" ? "To age" : "Policy years", mode === "age" ? "age" : "years", "", { sub: true })];
  }

  // The test in words, and its worked example from the page's values.
  function formula() {
    const ex = () => {
      if (kind === "shadow_account") {
        const r = sv("credited_rate_by_policy_year");
        const c = r.ok && Array.isArray(r.v) && r.v.length ? Number(r.v[0]) : null;
        if (c === null) return "a shadow account of 10,000 with 100 of charges in a month is 9,900 before interest, then credited: it passes while at least 0.";
        const after = 9900 * Math.pow(1 + c, 1 / 12);
        return `a shadow account of 10,000 with 100 of charges in a month, credited at ${pctText(c)} per year: (10,000 − 100) × (1 + ${decimalText(c)})^(1/12) = ${roundShown(after)}, at least 0: passes.`;
      }
      if (kind === "cumulative_premium") {
        const m = sv("minimum_premium_annual");
        const min = m.ok && typeof m.v === "number" ? m.v : null;
        const ir = item.interest_rate, i = Number(typeof ir === "number" ? ir : one(ir)) || 0;
        const due = min === null ? null : min;
        if (due === null) return "premiums of 1,200 a year paid for 5 years against minimum premiums of 1,000 a year due: the premiums paid stay at least the minimum premiums due: passes.";
        const acc = (x) => { let s = 0; for (let k = 0; k < 5; k++) s = (s + x) * (1 + i); return s; };
        const paid = acc(due * 1.2), owed = acc(due);
        return `premiums of ${roundShown(due * 1.2)} a year paid for 5 years against minimum premiums of ${roundShown(due)} a year${i ? `, both accumulated at ${pctText(i)} per year` : ""}: ${roundShown(paid)} ≥ ${roundShown(owed)}: passes.`;
      }
      const s = sv("specified_premium_annual");
      const sp = s.ok && typeof s.v === "number" ? s.v : 1000;
      return `a specified premium of ${roundShown(sp)} a year and ${roundShown(sp * 0.9)} paid each year: after 3 years ${roundShown(sp * 2.7)} paid < ${roundShown(sp * 3)} due: fails.`;
    };
    const lines = {
      shadow_account: ["Passes while the shadow account is at least 0."],
      cumulative_premium: ["Passes while premiums paid − withdrawals, accumulated, ≥ minimum premiums due, accumulated."],
      specified_premium: ["Passes while premiums paid ≥ specified premiums due, with no interest."],
    }[kind] || [];
    test = formulaBlock({ name: "sg-" + kind, lines, example: ex });
    return test;
  }

  function catchUp() {
    return part("catch_up", "A missed premium",
      segmented("A missed premium", [["allowed", "Can be caught up", "A failed test can pass again later, for example once premiums catch up."], ["not_allowed", "Ends the guarantee", "The guarantee is lost the first month its test fails."]],
        item.catch_up || "allowed", (v) => set("catch_up", v)));
  }

  function loansPart() {
    if (!loans) return null;
    return part("loans", "Policy loans",
      segmented("Policy loans", [["subtract", "Count against it", "The loan balance comes off the shadow account or the premiums paid."], ["void", "End the guarantee", "The guarantee is lost the first month a loan is outstanding."], ["ignore", "Are ignored", "Loans are left out of the test."]],
        item.loans, (v) => set("loans", v)));
  }

  // ---- Minimum premiums ----
  function minimumPremiums() {
    const m = sv("minimum_premium_annual");
    if (!m.ok) return [part("minimum_premium_annual", "Minimum premium", varies("minimum_premium_annual"))];
    const mode = isObj(m.v) ? "table" : typeof m.v === "number" ? "amount" : state.minimum || "table";
    // The table or the amount, each the standard field (UI04): the table
    // through the shared table field on {table}, the amount the varied
    // input.
    const premiumPlace = isObj(m.v) ? placeOf("minimum_premium_annual.table") : "";
    const body = mode === "table"
      ? h("div", { class: "krowset sg-std", "data-part": "minimum_premium_annual", "data-table-key": premiumPlace }, row("Minimum premium table",
        tableRulesField({ key: "minimum_premium_annual", name: "Minimum premium table", unit_tab: "per 1,000", blank: "no minimum" }, isObj(m.v) || !given(m.v) ? item.minimum_premium_annual : null,
          // Varied for real (Varies by…: a rule per value), the guarantee is
          // drawn again: its rules in place (TB4, D13).
          (v, redraw) => { if (forms.lost("minimum:table", "Minimum premium table")) return; set("minimum_premium_annual", v); if (redraw && v && one(v) === undefined) draw(); }, { ...ctx, ...tablePart(premiumPlace) }), { sub: true, key: "minimum_premium_annual" }))
      : std("minimum_premium_annual", "Minimum premium", "$ / yr", "none", { sub: true, form: "minimum:amount" });
    const acc = item.accrual || "monthly";
    return [
      part("minimum_premium_kind", "Minimum premium",
        segmented("Minimum premium", [["table", "Per 1,000 of face", "A CSV of annual rates per 1,000 of face by issue age and policy year."], ["amount", "An amount", "An annual amount per policy."]], mode,
          (v) => { state.minimum = v; forms.chose(["minimum:" + v], ["minimum:table", "minimum:amount"]); if (v !== mode) setOne("minimum_premium_annual", null); draw(); })),
      body,
      part("accrual", "Accumulated",
        h("div", { class: "row sg-inline" },
          segmented("Accumulated", [["monthly", "Monthly"], ["annual", "Annually"]], acc, (v) => set("accrual", v)),
          )),
      std("interest_rate", "Interest on premiums", "rate / yr", "no interest", { sub: true }),
      part("withdrawals_reduce_premiums_paid", "Withdrawals count against it",
        segmented("Withdrawals count against it", [[true, "Yes"], [false, "No"]], item.withdrawals_reduce_premiums_paid !== false, (v) => set("withdrawals_reduce_premiums_paid", v))),
    ];
  }

  // ---- Specified premium ----
  function specifiedPremium() {
    // The standard field (UI04): Default is each policy's own specified
    // premium from the in-force file.
    return [std("specified_premium_annual", "Specified premium", "$ / yr", "each policy's own, from the in-force file")];
  }

  // ---- Shadow account ----
  function interest() {
    const c = sv("credited_rate_by_policy_year");
    let credited;
    // (A rate by policy year from a CSV table is the rate by policy year's
    // field, its Table opening the key's table page.)
    if (!c.ok && !(ctx.kit && fromTable("credited_rate_by_policy_year"))) credited = varies("credited_rate_by_policy_year");
    else {
      const mode = isObj(c.v) ? "scenario" : Array.isArray(c.v) ? "years" : state.credited || "years";
      let body;
      if (mode === "years") {
        // The standard field (UI04; TB3: a list by policy year a Table
        // opening its table page), on the rate's rules.
        const d = def("credited_rate_by_policy_year");
        body = editor("varied")({ ...d, kind: "v_vector", name: "Credited rate", unit: "rate / yr", blank: "none", vec_start: 1 }, item.credited_rate_by_policy_year ?? null,
          (v) => { if (!forms.lost("credited:years", "Credited rate")) set("credited_rate_by_policy_year", v && v.length ? v : null); }, { ...ctx, name: "Credited rate", sub: true, tableKey: ctx.itemPlace ? ctx.itemPlace + ".credited_rate_by_policy_year" : "" });
      } else {
        const src = isObj(c.v) ? { ...c.v } : {};
        const put = (k, x) => { if (given(x)) src[k] = x; else delete src[k]; setOne("credited_rate_by_policy_year", Object.keys(src).length ? { ...src } : null); };
        body = h("div", { class: "row sg-inline", "data-sg-source": "" }, h("span", { text: "The" }),
          h("input", { type: "text", class: "narrow", value: src.tenor || "", "aria-label": "Tenor", placeholder: "5y", oninput: (e) => put("tenor", e.target.value.trim()) }),
          h("span", { text: "scenario rate ×" }),
          field({ key: "scalar", name: "Scale on the scenario rate", kind: "number" }, src.scalar ?? null, (x) => put("scalar", x)),
          h("span", { text: "+" }), rateBox("Spread", src.spread ?? null, (x) => put("spread", x), { key: "spread" }), h("span", { text: "per year" }));
      }
      credited = [segmented("Credited rate", [["years", "A rate by policy year"], ["scenario", "A scenario rate"]], mode,
        (v) => { state.credited = v; forms.chose(["credited:" + v], ["credited:years"]); if (v !== mode) setOne("credited_rate_by_policy_year", null); draw(); }), body];
    }
    const bonusOn = given(item.interest_bonus) || given(item.interest_bonus_from_year) || state.bonus;
    return [
      h("h4", { class: "subhead item-subhead", "data-item-group": "Interest", text: "Interest" }),
      part("credited_rate_by_policy_year", "Credited rate", credited),
      part("interest_bonus", "Interest bonus",
        h("div", { class: "row sg-inline" }, switchInput("Interest bonus", bonusOn, (on) => {
          state.bonus = on;
          forms.chose(on ? BONUS : [], BONUS);
          if (!on) { delete item.interest_bonus; delete item.interest_bonus_from_year; onChange(item); }
          draw();
        }))),
      bonusOn ? std("interest_bonus", "Bonus rate", "rate / yr", "none", { sub: true }) : null,
      bonusOn ? std("interest_bonus_from_year", "From policy year", "year", "none", { sub: true }) : null,
      std("negative_balance_rate", "When negative, grows at", "rate / yr", "the credited rate"),
    ];
  }

  // shadowCharges is V4's charges table with one column, Shadow account.
  function shadowCharges() {
    const rows = [];
    const keyOf = (id) => (item.name || "") + "|" + id;
    const row = (id, label, cur, panel) => {
      const k = keyOf(id);
      const pan = h("div", { class: "cpanel" + (open.has(k) ? "" : " hidden"), "data-panel": id });
      const toggle = panel ? button(open.has(k) ? "Done" : "Edit", () => {
        if (open.has(k)) open.delete(k); else open.add(k);
        draw();
      }, "link small", { "data-edit": id, "aria-label": "Edit " + label, "aria-expanded": String(open.has(k)) }) : null;
      if (panel && open.has(k)) fill(pan, panel());
      rows.push(h("div", { class: "cgroup", "data-group-row": id },
        h("div", { class: "crow", "data-row": id }, h("div", { class: "cc cname" }, h("span", { class: "fname", text: label })), h("div", { class: "cc ccur" }, cur), h("div", { class: "cc cact" }, toggle)), pan));
    };
    // A charge by policy year: on a kit page the standard field (TB3: a
    // list by policy year a Table opening its table page, by the
    // guarantee's place); else its summary, the range editor when open.
    const years = (id, label, k, unit) => {
      if (ctx.kit && fromTable(k)) {
        row(id, label, tableField(k, label + ", shadow account", unit), null);
        rows[rows.length - 1].dataset.tableKey = placeOf(k);
        return;
      }
      const v = sv(k);
      if (!v.ok) { row(id, label, h("span", { class: "csum", text: "varies by policy" }), () => varies(k)); return; }
      if (ctx.kit) {
        const el = listField(label + ", shadow account", k, Array.isArray(v.v) ? v.v : v.v == null ? null : [v.v], (x) => setOne(k, x && x.length ? x : null), unit);
        row(id, label, el, null);
        rows[rows.length - 1].dataset.tableKey = placeOf(k);
        return;
      }
      row(id, label, h("span", { class: "csum", text: summary(v.v, "None", !!def(k).rate) }), () => h("div", { class: "cside" },
        rangeEditor({ name: label, cell: "policy year", start: 1, columns: [{ name: label + ", shadow account", label: "Shadow account" + (unit ? " (" + unit + ")" : ""), rate: !!def(k).rate, share: !!def(k).rate }],
          values: [Array.isArray(v.v) ? v.v : []], empty: "None", onChange: (ls) => setOne(k, ls[0].length ? ls[0] : null) }),
        ));
    };
    const single = (id, label, k, input) => {
      const v = sv(k);
      row(id, label, v.ok ? input() : h("span", { class: "csum", text: "varies by policy" }), v.ok ? null : () => varies(k));
    };

    // The cost of insurance: a table (scale, addition) or rates by
    // attained age.
    const byAge = given(item.coi_by_attained_age);
    const coiMode = byAge ? "age" : given(item["coi.table"]) ? "table" : state.coi || "table";
    row("coi", "Cost of insurance", h("span", { class: "csum", text: coiMode === "age" ? "rates by attained age" : (sv("coi.table").ok ? (sv("coi.table").v || "—") : "varies by policy") }), () => {
      const pick = segmented("Cost of insurance", [["table", "A table"], ["age", "Rates by attained age"]], coiMode, (m) => {
        state.coi = m;
        if (m === "age") { delete item["coi.table"]; delete item["coi.scalar"]; delete item["coi.additive"]; delete item["coi.rate_basis"]; }
        else delete item.coi_by_attained_age;
        onChange(item); draw();
      });
      if (coiMode === "age") {
        const a = sv("coi_by_attained_age");
        if (!a.ok) return h("div", { class: "cside" }, pick, varies("coi_by_attained_age"));
        const cur = isObj(a.v) ? a.v : {};
        const start = Number(cur.start_age) || 0;
        const put = (o) => setOne("coi_by_attained_age", { start_age: start, rates: [], ...cur, ...o });
        if (ctx.kit) {
          // The standard field (TB3): rates by attained age a Table opening
          // its table page (its rows the ages from the first), one rate for
          // every age Value.
          const el = listField("COI rates by attained age", "coi_by_attained_age", Array.isArray(cur.rates) ? cur.rates : null, (x) => {
            if (!x || !x.length) return setOne("coi_by_attained_age", null);
            put({ rates: x });
          }, "per 1,000 / yr", { word: "By attained age", shape: (l) => `By attained age · ${l.length} ${l.length === 1 ? "age" : "ages"} from ${start}`, valueSmall: "one rate at every age" });
          return h("div", { class: "cside" }, pick,
            h("div", { class: "row sg-inline", "data-table-key": placeOf("coi_by_attained_age") }, h("span", { text: "Per 1,000 per year" }), el));
        }
        return h("div", { class: "cside" }, pick,
          h("div", { class: "row sg-inline" }, h("span", { text: "From age" }), field({ key: "start_age", name: "From age", kind: "integer" }, cur.start_age ?? 0, (x) => put({ start_age: x }))),
          rangeEditor({ name: "COI rates by attained age", cell: "age", start, columns: [{ name: "COI rate per 1,000 per year", label: "Per 1,000 per year" }],
            values: [Array.isArray(cur.rates) ? cur.rates : []], empty: "None", onChange: (ls) => put({ rates: ls[0] }) }));
      }
      const t = sv("coi.table");
      return h("div", { class: "cside" }, pick,
        h("div", { class: "fields" },
          h("div", { class: "field", "data-part": "coi.table" }, h("div", { class: "label", text: "Shadow COI table" }),
            t.ok ? field({ key: "coi.table", name: "Shadow COI table", kind: "path" }, t.v, (p) => setOne("coi.table", p), ctx) : varies("coi.table")),
          h("div", { class: "fields pair" },
            h("div", { class: "field" }, h("div", { class: "label", text: "Scale" }), sv("coi.scalar").ok ? num("coi.scalar", "Shadow COI scale", "× table") : varies("coi.scalar")),
            h("div", { class: "field" }, h("div", { class: "label", text: "Addition" }), sv("coi.additive").ok ? field({ key: "coi.additive", name: "Shadow COI addition", kind: "number", rate: true, unit: "per 1 of NAR per year" }, sv("coi.additive").v, (x) => setOne("coi.additive", x)) : varies("coi.additive")))));
    });

    // The premium load, or split at the target premium.
    const split = given(item.premium_load_up_to_target_by_policy_year) || given(item.premium_load_excess_by_policy_year) || state.split;
    if (split) {
      years("load_up_to_target", "Premium load up to target", "premium_load_up_to_target_by_policy_year");
      years("load_excess", "Premium load above target", "premium_load_excess_by_policy_year");
    } else years("premium_load", "Premium load", "premium_load_by_policy_year");
    years("per_1000", "Charge per 1,000 of face per month", "per_1000_face_monthly_by_policy_year");

    const splitSwitch = h("div", { class: "row small sg-split", "data-sg-split": "" }, switchInput("Premium load split at the target premium", split, (on) => {
      state.split = on;
      forms.chose(on ? LOADS.slice(1) : LOADS.slice(0, 1), LOADS);
      if (on) delete item.premium_load_by_policy_year;
      else { delete item.premium_load_up_to_target_by_policy_year; delete item.premium_load_excess_by_policy_year; }
      onChange(item); draw();
    }), h("span", { text: "Premium load split at the target premium" }));
    return [
      h("h4", { class: "subhead item-subhead", "data-item-group": "Charges", text: "Charges" }),
      h("div", { class: "field wide block charges sg-charges", "data-part": "coi", "data-sg-charges": item.name || "" },
        h("div", { class: "ctable", role: "table", "aria-label": "Shadow account charges" },
          h("div", { class: "crow chead" }, h("div", { class: "cc cname", text: "Charge" }), h("div", { class: "cc", text: "Shadow account" }), h("div", { class: "cc" })),
          rows),
        h("div", { class: "csplit" }, splitSwitch)),
      // The single charges: the standard field (UI04).
      std("policy_fee_monthly", "Policy fee per month", "$ / mo", "none"),
      std("pct_of_av_annual", "Charge on account value", "rate / yr", "none"),
    ];
  }

  // drawn are the keys the form draws (and coi_on, hidden: both its
  // values give the same result).
  const drawnKeys = () => {
    const common = ["name", "kind", "to_age", "to_policy_year", "lifetime", "catch_up", ...(loans ? ["loans"] : [])];
    const per = {
      shadow_account: ["credited_rate_by_policy_year", "interest_bonus", "interest_bonus_from_year", "negative_balance_rate", "coi.table", "coi.scalar", "coi.additive", "coi_by_attained_age",
        "premium_load_by_policy_year", "premium_load_up_to_target_by_policy_year", "premium_load_excess_by_policy_year", "per_1000_face_monthly_by_policy_year", "policy_fee_monthly", "pct_of_av_annual", "coi_on"],
      cumulative_premium: ["minimum_premium_annual", "accrual", "interest_rate", "withdrawals_reduce_premiums_paid"],
      specified_premium: ["specified_premium_annual"],
    }[kind] || [];
    // The openings at the valuation date are rows on Product features
    // (guaranteebalances.js), one per guarantee.
    per.push(...(BALANCES[kind] || []).map((b) => b.key));
    return new Set([...common, ...per]);
  };

  const draw = heldDraw(drawBox, () => box.isConnected);
  function drawBox() {
    const k = KINDS[kind] || { label: kind };
    const kd = def("kind");
    const kc = (kd.choices || []).find((c) => c.id === kind);
    const nameBox = h("input", { type: "text", value: item.name || "", "aria-label": "Name", oninput: (e) => set("name", e.target.value.trim()) });
    fill(box,
      part("name", "Name", nameBox),
      part("kind", "Test", h("div", { class: "fixed-value", "data-fixed": "kind", text: k.label, title: kc && kc.description ? kc.description : null })),
      runs(),
      h("div", { class: "field wide", "data-part": "test" }, h("div", { class: "label" }, h("span", { class: "fname", text: "The test" })), h("div", { class: "control" }, formula())),
      catchUp(),
      loansPart(),
      ...(kind === "shadow_account" ? [...interest(), ...shadowCharges()] : kind === "cumulative_premium" ? minimumPremiums() : kind === "specified_premium" ? specifiedPremium() : []),
      alsoSet({ value: item, drawn: drawnKeys(), schema, advanced: ctx.advanced, product: ctx.product }));
  }
  drawBox();
  return box;
}

// startItem fills a new guarantee once its kind is chosen: a name no
// other guarantee has, and for life.
function startItem(it, items) {
  const base = (KINDS[it.kind] || { name: "sg" }).name;
  const taken = new Set(items.map((x) => x.name));
  let n = base;
  for (let k = 2; taken.has(n); k++) n = base + "_" + k;
  it.name = n;
  it.lifetime = true;
}

// seenNames are, by form, the guarantees' names it has had drawn or
// saved (pickOnSave picks the columns of the others).
const seenNames = new WeakMap();

// guaranteesBlock is the block (a table block's widget: form.js): entries
// are its chunk's, the feature's with its fields while on.
function guaranteesBlock(block, entries, ctx) {
  const e = entries.find((x) => x.feature);
  if (!e) return null;
  const { values } = ctx;
  const list = e.fields.find((f) => f.item);
  const end = (s) => e.fields.find((f) => f.key.endsWith(s));
  const freq = end("test_frequency"), zero = end("zero_av_charges"), deficit = end("deficit_interest_rate");
  const scalar = end("scalar_while_guaranteed"), byYear = end("when_guaranteed_zero_av_by_policy_year");
  const keys = [];
  const walkKeys = (items) => (items || []).forEach((it) => { if (it.key) keys.push(it.key); walkKeys(it.items); });
  walkKeys(block.items);

  // pick is a choice's kit row: its label, the segmented control.
  const pick = (f, label, opts, dflt) => (f ? h("div", { class: "field krow", id: "field-" + f.key, "data-key": f.key },
    h("div", { class: "label lbl" }, h("span", { class: "fname", text: label }), ctx.advanced ? h("span", { class: "key", text: f.key }) : null),
    h("div", { class: "control" }, segmented(label, opts, values[f.key] || dflt, (v) => ctx.set(f, v)))) : null);
  // group is a kit group under its heading.
  const group = (heading, ...rows) => h("section", { class: "kgroup", "data-sg-group": heading }, h("div", { class: "gh" }, h("span", { text: heading })),
    h("div", { class: "group" }, ...rows.filter(Boolean)));

  // unlabeled: the list's box without its name (the group's heading
  // says it).
  const unlabeled = (el) => { const l = el && el.querySelector(":scope > .label"); if (l) l.classList.add("hidden"); return el; };
  // Testing's deficit rate is a sub-row of While the account value is
  // zero, drawn while charges run a deficit.
  const sub = (el) => { if (el) el.classList.add("sub"); return el; };
  // The groups: Guarantees (the list: a row per guarantee, its summary,
  // opening in place), Testing, Lapse while guaranteed, the read-back.
  const holder = h("div", { class: "kgroups sg-block", "data-sg-block": block.table.key });
  const readBack = h("div", { class: "readback block-readback pending", "data-readback-for": block.table.key, id: "readback-" + block.table.key });
  const redraw = () => {
    fill(holder,
      list ? group("Guarantees", unlabeled(ctx.fieldBox(list, { help: "", ctx: { itemBody: guaranteeForm, addLabel: "Add guarantee", kindTitle: "Add a guarantee", startItem, docPath: ctx.docPath } }))) : null,
      group("Testing",
        pick(freq, "Tested", [["monthly", "Monthly"], ["annual", "Annually"]], "monthly"),
        pick(zero, "While the account value is zero", [["waive", "Waive charges"], ["deficit", "Run a deficit"]], "waive"),
        deficit ? sub(ctx.fieldBox(deficit)) : null),
      scalar || byYear ? group("Lapse while guaranteed", scalar ? ctx.fieldBox(scalar) : null, byYear ? ctx.fieldBox(byYear) : null) : null,
      group("Read-back", readBack));
  };
  let timer = null;
  const ask = async () => {
    const v = Object.fromEntries(keys.map((k) => [k, values[k] === undefined ? null : values[k]]));
    // The line (a product's, a sensitivity's): how many of its policies an
    // end read per policy gives none, a record's refusal.
    const res = await api.describeBlock(ctx.product, block.table.key, v, ctx.docPath, ctx.line || "").catch(() => null);
    if (!res || !readBack.isConnected) return;
    fill(readBack, res.text || "", ...(res.errors || []).map((x) => h("div", { class: "errtext", "data-readback-err": "", text: x.message })));
    readBack.classList.toggle("pending", !res.text);
  };
  ctx.onChange((f) => { if (keys.includes(f.key)) { clearTimeout(timer); timer = setTimeout(ask, 150); } });
  // A guarantee added or renamed since the page was drawn has its
  // openings' columns chosen when the page is saved (pickOnSave): seen
  // are the names the page has had saved or drawn.
  if (list && ctx.form) {
    if (!seenNames.has(formOf(ctx))) seenNames.set(formOf(ctx), new Set((values[list.key] || []).map((x) => x && x.name)));
    const seen = seenNames.get(formOf(ctx));
    ctx.beforeSave(async () => {
      const now = values[list.key], generation = shell.editGeneration;
      const out = await pickOnSave(ctx, now, seen);
      if (generation !== shell.editGeneration) return false;
      if (out !== now) ctx.set(list, out);
      for (const x of out || []) if (x && x.name) seen.add(x.name);
      return true;
    });
  }
  redraw();
  setTimeout(ask, 0);
  return holder;
}

registerEditor("secondary_guarantees", guaranteesBlock);
