// crediting.js: Company set rates › Crediting (SPEC_V15;
// internal/gui/crediting.go), a fixed account's crediting rules as one
// block (an FDA's and a UL's crediting, an ISWL's accumulation rate): how
// often the rate is declared and the guaranteed minimum (each tagged
// Contractual; a MYGA's period in years), an ISWL's guaranteed fund rate
// (def.draws), the current (stub) rate with the in-force file's current
// rates (its "From the in-force file…" pick maps credited_rate through the
// product page's in-force sources), the renewal rate (Declared, Scenario,
// Earned rate or Maintain current: hold_stub), the at-issue rate for new
// business (blank: the renewal rate's) and the ceiling (only while a rate
// reads a scenario or the earned rate). A rate the guaranteed minimum
// lifts is warned under it, counted on the rail. The block's read-back is
// the Go describer's, given what the page knows of the in-force file (the
// $ context keys, the extra below).
//
// Registered as the layout widget "crediting" and as the v_crediting
// editor (one rule's value, and the field drawn on its own while
// searching or in overrides mode).

import { h, button, fill, field, register, rateBox, decimalText, pctText, segmented, checkNumber, switchInput, num, typing, heldBefore, tableChoices, browseTable, tenorWords, ownPart } from "./ui.js";
import { registerEditor, editor, one, flat } from "./form.js";
import { noFileYet, perPolicyHint, inforceColumns, attrColumn, readColumn, columnWarningEls, leafSource } from "./widgets.js";
import { sourceField, formula, blankShort, sourceMenu, dropdown, tablePart, readPicked } from "./kit.js";
import { varyBy, openRules } from "./varies.js";
import { choiceReplaced, readingColumn, heldDraw, losePick, tookAway, lostAway } from "./picker.js";

const CURRENT = "credited_rate";
const given = (x) => x !== undefined && x !== null && x !== "";
const isObj = (v) => v !== null && typeof v === "object" && !Array.isArray(v);
// empty is a value of the rules that says nothing: none, or no key.
const empty = (v) => v == null || (isObj(v) && !Object.keys(v).length);

// kindOf is a rate source's choice: declared, scenario or earned.
const kindOf = (s) => (!isObj(s) ? "declared" : given(s.earned_rate) ? "earned" : given(s.tenor) ? "scenario" : "declared");

// grossOf reports whether an earned source reads the gross earned rate.
const grossOf = (s) => isObj(s) && isObj(s.earned_rate) && s.earned_rate.income === "gross";

// current is what the in-force file holds of current rates, through the
// product page's sources (ctx.inforce) or the page's summary: the column
// read ("" when none), the columns offered, the records, those blank, the
// lowest value and how many records are below floor (null when the
// summary cannot tell); null while no file is read.
function current(ctx, floor) {
  const link = ctx.inforce && ctx.inforce.shown ? ctx.inforce : null;
  const s = (link && link.summary()) || ctx.summary;
  if (!s || s.error) return null;
  const mp = (s.mapped || {})[CURRENT];
  const column = mp && mp.columns && mp.columns.length ? mp.columns.join(", ") : (s.sources || {})[CURRENT] || "";
  const fs = (s.fields || {})[CURRENT] || null;
  let below = null;
  if (fs && fs.counts && !fs.counts_many && given(floor)) {
    below = Object.entries(fs.counts).filter(([v]) => v !== "" && Number(v) < Number(floor)).reduce((a, [, n]) => a + n, 0);
  }
  return { link, column, columns: s.columns || [], list: inforceColumns(s), records: s.records || 0, blanks: fs ? fs.blanks : null,
    min: fs && fs.min != null ? fs.min : null, below };
}

// contractual is the small tag on a contract term's row.
const contractual = () => h("span", { class: "tag gray contractual", text: "Contractual" });

// row is one row of the block: its label (with tags), its control and the
// lines under it, its inner key in data-part (where the read-back puts
// the loader's errors).
const row = (key, label, tags, control, ...under) => h("div", { class: "field", "data-part": key },
  h("span", { class: "label" }, h("span", { text: label }), ...tags.filter(Boolean)), control, ...under.filter(Boolean));

// warning is a line under a rate in the warning color.
const warning = (text) => h("div", { class: "help warn crediting-warn", "data-crediting-warn": "", text });

// floorWarning is a source's warning against the guaranteed minimum:
// a declared rate below it, or the scenario rate or the earned rate below
// which the minimum is credited.
function floorWarning(src, floor) {
  if (!given(floor) || !isObj(src)) return null;
  const f = Number(floor);
  const k = kindOf(src);
  if (k === "declared") return given(src.rate) && Number(src.rate) < f ? `Credited at the ${pctText(f)} minimum` : null;
  const scalar = given(src.scalar) ? Number(src.scalar) : 1;
  if (!(scalar > 0)) return null;
  if (isObj(src.spread)) return null; // each policy's own
  const at = (f - (given(src.spread) ? Number(src.spread) : 0)) / scalar;
  const what = k === "earned" ? "NIER" : `${src.tenor} rate`;
  return `Credited at the ${pctText(f)} minimum when the ${what} is below ${pctText(+at.toPrecision(10))}`;
}

// The remembered inputs of each choice of a rate (renewal, issue), kept
// across redraws and the choices, by the opening of a document (its form's
// values), field key, rate and choice: what was picked on one product's page
// is not another's, and what was discarded is not offered again.
const remembered = new WeakMap();

// memOf is the remembered inputs a value's rows read and write: the field
// key's while the value is drawn once; while it is one rule's among
// several (ctx.ruleIndex, varies.js) the rows' own, so nothing typed in
// one rule's rows reaches another's.
const memOf = (key, ctx) => {
  const fresh = { renewal: {}, issue: {} };
  if (ctx.ruleIndex !== undefined || !ctx.values) return fresh;
  if (!remembered.has(ctx.values)) remembered.set(ctx.values, {});
  return (remembered.get(ctx.values)[key] ||= fresh);
};

// freshSource is a choice's inputs (mem: a key's remembered, which:
// renewal or issue, k the choice): the remembered ones, else its defaults.
const freshSource = (mem, which, k, tenors) => (mem[which][k] ||= k === "declared" ? {} : k === "scenario" ? { tenor: tenors[0] || "5y" } : { earned_rate: "portfolio" });

// cleanSource is a choice's inputs as the file takes them: a scale of 1 and
// a blank spread are left out, a number read per policy (a table, a column)
// as it was picked. base is the base's rate on a sensitivity's page: a scale
// it states is kept at 1 too, or the rate would never be the base's again.
const cleanSource = (k, s, tenors, base) => {
  if (k === "declared") return given(s.rate) ? { rate: s.rate } : {};
  const out = k === "scenario" ? { tenor: s.tenor || tenors[0] || "5y" } : { earned_rate: s.earned_rate || "portfolio" };
  if (given(s.scalar) && (Number(s.scalar) !== 1 || (isObj(base) && given(base.scalar)))) out.scalar = s.scalar;
  if (given(s.spread)) out.spread = s.spread;
  return out;
};

// chosenOf is the choice a rate (which) of the rules v is on now; "" for an
// at-issue rate not set (the renewal rate's).
const chosenOf = (v, which) => (which === "renewal" && v.hold_stub === true ? "hold" : which === "issue" && v[which] === undefined ? "" : kindOf(v[which]));

// choicesOf notes, as the rows are drawn, each rate of v on another choice than
// before: a pick made under the one before is not used, though it is chosen
// again (picker.js tookAway).
const choicesOf = (v) => {
  const was = {};
  return () => { for (const w of ["stub", "renewal", "issue"]) { const k = chosenOf(v, w); if (w in was && was[w] !== k) tookAway(v, w); was[w] = k; } };
};

// sourcePut writes a number of a rate's inputs for its choice k, as they are
// now (a pick may land after another of them was changed): put(name, part, x),
// name the input's. A pick that lands after another choice was made does not
// undo it, and is said not to be used. aside: the rows of a choice not made
// (remembered, not written until it is); base: cleanSource's.
const sourcePut = (v, mem, which, k, tenors, emit, { aside, base } = {}) => (name, part, x) => {
  const on = chosenOf(v, which) === k;
  if (!on && !aside) return losePick(name);
  if (!aside && lostAway(v, which, name)) return undefined;
  const now = which === "stub" ? { ...v.stub } : mem[which][k];
  if (given(x)) now[part] = x; else delete now[part];
  if (!on) return undefined;
  v[which] = cleanSource(k, now, tenors, base);
  return emit();
};

// readsWords is a number read per policy in words: its table or its column.
const readsWords = (x) => String(x.from_table || x.from_inforce || "");
// ceilingText is a ceiling the page lists, in words.
const ceilingText = (x) => (isObj(x) ? readsWords(x) : pctText(x));

// written is the rules as the file takes them: a source left empty is
// left out (the loader names it), hold_stub only when on.
const written = (v) => {
  const out = { ...v };
  for (const k of ["stub", "issue", "renewal"]) if (isObj(out[k]) && !Object.keys(out[k]).length) delete out[k];
  if (out.hold_stub !== true) delete out.hold_stub;
  return out;
};

// floorOf is the rules' guaranteed minimum as one rate (null while it is
// read per policy or not given).
const floorOf = (v) => (isObj(v.floor) || !given(v.floor) ? null : Number(v.floor));

// currentWarning is the in-force file's current rates (cur, current())
// below the guaranteed minimum, in words; null when none is.
function currentWarning(cur, floor) {
  if (!(cur && cur.column && cur.min != null && floor != null && cur.min < floor)) return null;
  return cur.below != null
    ? `${cur.below.toLocaleString("en-US")} ${cur.below === 1 ? "policy's current rate is below the minimum; it is" : "policies' current rate is below the minimum; they are"} credited ${pctText(floor)}`
    : `Some policies' current rate (the lowest ${pctText(cur.min)}) is below the minimum; they are credited ${pctText(floor)}`;
}

// segIds is the id prefix of a rate's choice (renewal, issue): the
// field's key, and the rule's index while the rows are one rule's among
// several (ctx.ruleIndex, varies.js), so each row's radios have ids of
// their own.
const segIds = (which, key, ctx) => which + "-" + key.replace(/\W/g, "_") + (ctx.ruleIndex !== undefined ? "-rule" + ctx.ruleIndex : "");

// creditingRows draws one value's rows: value the crediting rules (a
// plain object), onChange(rules) with a copy; ctx the widget's context
// (years: the period in years; warn(id, n): the block's warnings on the
// rail; values and form, for def.draws: an ISWL's guaranteed fund rate
// key).
function creditingRows(def, value, onChange, ctx) {
  const v = isObj(value) ? { ...value } : {};
  const key = (ctx.field && ctx.field.key) || def.key || "crediting";
  const tenors = (ctx.choices && ctx.choices.tenors) || [];
  const box = h("div", { class: "crediting fields", "data-crediting": key });
  const mem = memOf(key, ctx);
  let stubShown = false;
  let issueShown = !!ctx.newBusiness || v.issue !== undefined;
  // slots are the warning lines under the rates, filled by warnAll after
  // each change (the block is not drawn again while typing).
  let slots = {};
  const warnAll = () => {
    const floor = floorOf(v);
    const cur = current(ctx, floor);
    const n = { stub: floorWarning(v.stub, floor), renewal: v.hold_stub === true ? null : floorWarning(v.renewal, floor), issue: issueShown ? floorWarning(v.issue, floor) : null, current: currentWarning(cur, floor) };
    let count = 0;
    for (const [k, el] of Object.entries(slots)) {
      if (!el) continue;
      fill(el, n[k] ? warning(n[k]) : null);
      if (n[k]) count++;
    }
    if (ctx.warn) ctx.warn("crediting:" + key, count);
  };
  // emit writes the rules: a source left empty is left out (the loader
  // names it), hold_stub only when on.
  const emit = () => {
    onChange(written(v));
    warnAll();
  };

  // perPolicy is a number each policy has its own of (picked from a table or
  // a column) as the standard field, which names its source; null for one
  // number, drawn in its box.
  const perPolicy = (name, x, set, opt) => {
    if (!isObj(x)) return null;
    const el = leafSource(name, x, set, { ctx, varyNote: "these rules already vary by policy", redraw: () => redraw(), ...opt });
    return h("span", { class: "row" }, el, el.err);
  };

  // source draws the inputs of a rate (which) for its choice k (declared,
  // scenario, earned) from the object s; aside: a choice not made (sourcePut).
  const source = (name, which, k, s, aside) => {
    const was = s.spread;
    const put = sourcePut(v, mem, which, k, tenors, emit, { aside });
    const setRate = (x) => put(name, "rate", x);
    if (k === "declared") return perPolicy(name, s.rate, setRate) || rateBox(name, s.rate, setRate, { key: key + "." + name });
    const setSpread = (x) => put(name + ": spread", "spread", x);
    const type = typing(setSpread, () => setSpread(was));
    const spread = perPolicy(name + ": spread", s.spread, setSpread, { blank: "0" }) || h("input", { type: "text", class: "inp narrow", inputMode: "decimal", value: given(s.spread) ? decimalText(s.spread) : "", placeholder: "0", "aria-label": name + ": spread", "data-spread": "",
      oninput: (e) => type(checkNumber(e.target)) });
    if (k === "scenario") {
      const sel = h("select", { "aria-label": name + ": tenor", "data-tenor": "", onchange: () => put(name + ": tenor", "tenor", sel.value) },
        [...new Set([s.tenor, ...(tenors.length ? tenors : ["5y"])].filter(Boolean))].map((t) => h("option", { value: t, text: tenorWords(t), selected: t === s.tenor })));
      return h("span", { class: "row crediting-src" }, sel, h("span", { text: " scenario rate + " }), spread);
    }
    const inc = h("select", { "aria-label": name + ": earned rate", "data-income": "", onchange: () => put(name + ": earned rate", "earned_rate", inc.value === "gross" ? { portfolio: "ALL", income: "gross" } : "portfolio") },
      h("option", { value: "net", text: "Net", selected: !grossOf(s) }), h("option", { value: "gross", text: "Gross", selected: grossOf(s) }));
    return h("span", { class: "row crediting-src" }, h("span", { text: "NIER " }), inc, h("span", { text: " + " }), spread);
  };
  const fresh = (which, k) => freshSource(mem, which, k, tenors);
  const clean = (k, s) => cleanSource(k, s, tenors);
  // others is the muted line of the other choices' inputs ("Earned rate
  // shows: NIER + [−0.015]"): what each would credit if picked, editable,
  // not written; a declared rate only once typed.
  const others = (which, chosen, choices) => {
    const parts = [];
    for (const [k, label] of choices) {
      if (k === chosen || k === "hold") continue;
      const s = fresh(which, k);
      if (k === "declared" && !given(s.rate)) continue;
      parts.push(h("span", { class: "row", "data-shows": k }, h("span", { text: label + " shows: " }), source(label + " (" + which + ")", which, k, s, true)));
    }
    return parts.length ? h("div", { class: "crediting-others muted small", "data-others": which }, ...parts) : null;
  };
  // scaleNote is a scale the page does not draw, set in the file.
  const scaleNote = (s) => (isObj(s) && given(s.scalar) && Number(s.scalar) !== 1 && kindOf(s) !== "declared"
    ? h("div", { class: "help muted small", "data-also-scalar": "" }, `Also set in the file: ${isObj(s.scalar) ? "each policy's scale" : "scale " + decimalText(s.scalar)} × the rate`) : null);
  const slot = (k) => (slots[k] = h("div", { "data-warn-slot": k }));

  const choices = choicesOf(v);
  const draw = () => {
    choices();
    slots = {};
    const cur = current(ctx, floorOf(v));
    const fromFile = !!(cur && cur.column);
    const allGiven = fromFile && cur.records > 0 && cur.blanks === 0;

    // 1. Rate declared every n months (a MYGA: guaranteed for n years,
    // shown and typed as years, written × 12).
    const years = !!ctx.years;
    // A number of months is whole: a fraction is said under the box and
    // not written, the value before the edit kept (as a number box's text
    // that is not a number).
    const gmErr = h("div", { class: "errtext", "data-num-err": "" });
    const gmWas = v.guarantee_months;
    const gmPut = typing((x) => { if (given(x)) v.guarantee_months = x; else delete v.guarantee_months; emit(); },
      () => { if (given(gmWas)) v.guarantee_months = gmWas; else delete v.guarantee_months; emit(); });
    const gmInput = h("input", { type: "text", class: "inp narrow", inputMode: "numeric", "aria-label": years ? "Rate guaranteed for (years)" : "Rate declared every (months)",
      value: !given(v.guarantee_months) ? "" : String(years ? v.guarantee_months / 12 : v.guarantee_months),
      oninput: () => {
        const t = gmInput.value.trim();
        const n = num(t);
        const msg = Number.isNaN(n) ? `Must be a number — you typed ${t}` : t !== "" && !years && !Number.isInteger(n) ? `Must be a whole number of months — you typed ${t}` : "";
        gmErr.textContent = msg;
        gmInput.classList.toggle("invalid", !!msg);
        gmPut(msg ? NaN : t === "" ? null : years ? Math.round(n * 12) : n);
      } });
    const gm = row("guarantee_months", years ? "Rate guaranteed for" : "Rate declared every", [contractual()],
      perPolicy("Rate declared every", v.guarantee_months, (x) => { if (given(x)) v.guarantee_months = x; else delete v.guarantee_months; emit(); }, { unit: "months", blank: "every month" })
        || h("span", { class: "row" }, gmInput, h("span", { class: "muted", text: years ? " years" : " months, from issue" })), gmErr);

    // 2. Guaranteed minimum: a decimal rate, or read per record from an
    // in-force attribute (leaf_number, widgets.js).
    // mem.floor is the number it was, offered back while it is read.
    if (given(v.floor) && !isObj(v.floor)) mem.floor = v.floor;
    const setFloor = (x) => { if (given(x) && !isObj(x)) mem.floor = x; if (given(x)) v.floor = x; else delete v.floor; emit(); };
    const floorRow = row("floor", "Guaranteed minimum", [contractual()],
      isObj(v.floor) && given(v.floor.from_table) ? perPolicy("Guaranteed minimum", v.floor, setFloor, { blank: "0" }) : field({ key: "floor", name: "Guaranteed minimum", kind: "leaf_number", num_kind: "number", unit: "annual", rate: true, before: mem.floor }, v.floor,
        setFloor, ctx));

    // An ISWL's guaranteed fund rate (another key, def.draws), here
    // while the rules are one value (else above them: credBlock).
    const fund = ctx.fundHere ? fundRow(def, ctx) : null;

    // 3. The current (stub) rate, and the in-force file's current rates:
    // the box is then the rate of a policy whose cell is blank.
    let stubRow;
    if (allGiven && !stubShown) {
      stubRow = row("stub", "Current (stub) rate", [], h("div", { class: "stubfold small muted", "data-stub-folded": "" },
        `not used: every policy has a current rate (${cur.column}) · `, button("show", () => { stubShown = true; draw(); }, "link small")), slot("current"));
    } else {
      const stub = isObj(v.stub) ? v.stub : {};
      const setStub = (x) => sourcePut(v, mem, "stub", "declared", tenors, emit)("Current (stub) rate", "rate", x);
      const stubInput = kindOf(stub) === "scenario"
        ? h("span", { class: "row" }, source("Current (stub) rate", "stub", "scenario", stub),
          button("Use one rate", () => { v.stub = {}; emit(); draw(); }, "link small", { "data-stub-one": "" }))
        : perPolicy("Current (stub) rate", stub.rate, setStub, { blank: "0" })
          || rateBox("Current (stub) rate", stub.rate, setStub, { key: key + ".stub" });
      const pick = !cur || !cur.link ? null : fromFile
        ? h("div", { class: "leafread small", "data-stub-read": "" },
          h("span", { class: "summary", text: `From the in-force file: ${cur.column} (blank: ${given(stub.rate) ? pctText(stub.rate) : "stop"})` }), " ",
          button("Use one number", async () => { if (await cur.link.writeFormat((L) => { delete L.fields[CURRENT]; })) draw(); }, "link small", { "data-stub-one-number": "" }))
        : cur.columns.length ? h("div", { class: "leafsrc small" }, h("select", { class: "leafpick", "aria-label": "Current (stub) rate: from the in-force file", "data-stub-pick": "",
          onchange: async (e) => {
            const col = e.target.value;
            if (!col) return;
            if (!(await (cur.link.mapField ? cur.link.mapField(CURRENT, col) : cur.link.writeFormat((L) => { L.fields[CURRENT] = { column: col }; })))) e.target.value = "";
            draw();
          } }, h("option", { value: "", text: "From the in-force file…" }), cur.columns.map((c) => h("option", { value: c, text: c })))) : null;
      stubRow = row("stub", "Current (stub) rate", [], stubInput,
        fromFile ? h("div", { class: "help", text: "For a policy whose current rate is blank in the in-force file." }) : null, pick,
        noFileYet(ctx) ? perPolicyHint() : null, slot("stub"), slot("current"));
    }

    // 4. The renewal rate.
    const hold = v.hold_stub === true;
    const renKind = hold ? "hold" : kindOf(v.renewal);
    const renChoices = [["declared", "Declared"], ["scenario", "Scenario"], ["earned", "Earned rate"], ["hold", "Maintain current"]];
    const renewal = !hold ? (mem.renewal[renKind] = isObj(v.renewal) ? { ...v.renewal } : fresh("renewal", renKind)) : null;
    const renSeg = segmented("Renewal rate", renChoices, renKind, (k) => {
      if (k === "hold") { v.hold_stub = true; delete v.renewal; } else { delete v.hold_stub; v.renewal = clean(k, fresh("renewal", k)); }
      emit(); draw();
    }, { idPrefix: segIds("renewal", key, ctx) });
    const renRow = row("renewal", "Renewal rate", [], renSeg,
      hold ? h("div", { class: "help", text: "Each policy keeps its current rate (from the in-force file, else the current (stub) rate) for the whole projection." })
        : source("Renewal rate", "renewal", renKind, renewal),
      hold ? null : others("renewal", renKind, renChoices), scaleNote(v.renewal), slot("renewal"));

    // 5. The at-issue rate for new business; blank: the renewal rate's.
    let issueRow;
    if (!issueShown) {
      issueRow = row("issue", "At issue rate for new business", [], h("div", { class: "small muted", "data-issue-folded": "" },
        hold ? "not set: a policy issued in the projection needs one · " : "same as renewal · ",
        button("set", () => { issueShown = true; v.issue = hold ? {} : clean(renKind, renewal); emit(); draw(); }, "link small")));
    } else {
      const issKind = kindOf(v.issue);
      const issChoices = [["declared", "Declared"], ["scenario", "Scenario"], ["earned", "Earned rate"]];
      const issue = (mem.issue[issKind] = isObj(v.issue) ? { ...v.issue } : fresh("issue", issKind));
      const issSeg = segmented("At issue rate for new business", issChoices, issKind, (k) => { v.issue = clean(k, fresh("issue", k)); emit(); draw(); },
        { idPrefix: segIds("issue", key, ctx) });
      issueRow = row("issue", "At issue rate for new business", [], issSeg,
        source("At issue rate for new business", "issue", issKind, issue),
        others("issue", issKind, issChoices), scaleNote(v.issue), slot("issue"),
        !ctx.newBusiness ? h("div", { class: "row" }, button("Same as renewal", () => { delete v.issue; issueShown = false; emit(); draw(); }, "link small", { "data-issue-clear": "" })) : null);
    }

    // 6. The ceiling: only while a rate reads a scenario or the earned
    // rate; one a file gives with every rate declared is listed.
    const reads = [hold ? null : v.renewal, issueShown ? v.issue : null, v.stub].some((x) => ["scenario", "earned"].includes(kindOf(x)));
    const setCeiling = (x) => { if (given(x)) v.ceiling = x; else delete v.ceiling; emit(); };
    const ceilingRow = reads
      ? row("ceiling", "Ceiling", [], perPolicy("Ceiling", v.ceiling, setCeiling, { blank: "none" }) || rateBox("Ceiling", v.ceiling, setCeiling, { unit: "per year", key: key + ".ceiling" }),
        h("div", { class: "help", text: "Blank: no ceiling." }))
      : given(v.ceiling) ? h("div", { class: "help muted small", "data-also-ceiling": "" }, `Also set in the file: a ceiling of ${ceilingText(v.ceiling)} · `,
        button("remove", () => { delete v.ceiling; emit(); draw(); }, "link small")) : null;

    fill(box, gm, floorRow, fund, stubRow, renRow, issueRow, ceilingRow);
    warnAll();
  };
  const redraw = heldDraw(draw, () => box.isConnected);
  draw();
  const link = ctx.inforce && ctx.inforce.shown ? ctx.inforce : null;
  if (link && link.listen) link.listen(draw, () => box.isConnected);
  return box;
}

// fundRow is an ISWL's guaranteed fund rate (def.draws), a key of its own
// written through the form; null without one.
function fundRow(def, ctx) {
  const fundKey = (def.draws || [])[0];
  if (!fundKey || !ctx.form) return null;
  // A number that can vary by policy (v_number) is a rule list in the
  // form: its one value here, written back as one.
  const v = (ctx.values || {})[fundKey];
  const listed = Array.isArray(v);
  return row("guaranteed_rate", "Guaranteed fund rate", [contractual()],
    rateBox("Guaranteed fund rate", listed ? one(v) : v, (x) => ctx.form.setValue(fundKey, listed && x !== null && x !== undefined ? flat(x) : x, false), { unit: "per year", key: fundKey }),
    h("div", { class: "help", text: "The guaranteed fund grows at this rate; it is a separate fund, not a minimum on the rate above." }));
}

// ---- Crediting rates on the kit (UI01_3a; mockup ul_crediting_page) ----

// The renewal and at-issue rates' choices.
const RENEWAL_CHOICES = [["declared", "Declared"], ["scenario", "Scenario"], ["earned", "Earned rate"], ["hold", "Maintain current"]];
const ISSUE_CHOICES = RENEWAL_CHOICES.slice(0, 3);

// kgroup is one of the page's groups: its heading and its rows.
const kgroup = (id, heading, ...rows) => h("section", { class: "kgroup", "data-cgroup": id },
  h("div", { class: "gh" }, h("span", { text: heading })), h("div", { class: "group" }, ...rows.flat().filter(Boolean)));

// krow is a kit row: its label, a note (a value summary or a source) and
// the slots under it (its validation), its control; part its inner key.
const krow = (part, label, control, opt = {}) => h("div", { class: "row" + (opt.sub ? " sub" : "") + (opt.dim ? " dim" : ""), "data-part": part || null, ...(opt.attrs || {}) },
  h("div", { class: "lbl" }, h("span", { text: label }), opt.note ? h("small", { text: opt.note }) : null, ...(opt.under || [])), control);

// numRow is a row whose control is a source field on a typed number: x
// the number, set(x) after each edit (null when blank), a number it cannot
// read said under the label. opt: unit, sub, part, note, placeholder,
// more (the source menu's other entries), show / read (the number as
// shown and typed: a MYGA's years), attrs, under, inherited.
function plainNumRow(label, x, set, opt = {}) {
  const err = h("div", { class: "errtext", "data-num-err": "" });
  const show = opt.show || decimalText;
  const put = typing((v) => set(v === null ? null : opt.read ? opt.read(v) : v), heldBefore(x, set, opt.sens));
  const el = sourceField({ name: label, value: given(x) ? show(x) : "", unit: opt.unit ?? "rate / year", placeholder: opt.placeholder || "", blankMeaning: opt.placeholder ? undefined : opt.blank, more: opt.more, inherited: !!opt.inherited, sensitivity: opt.sens || null,
    onValue: (t) => {
      const v = num(t);
      const msg = Number.isNaN(v) ? `Must be a number — you typed ${t.trim()}` : "";
      err.textContent = msg;
      el.classList.toggle("err", !!msg);
      put(v);
    } });
  return krow(opt.part, label, el, { ...opt, under: [err, ...(opt.under || [])] });
}

// fundKit is an ISWL's guaranteed fund rate on the kit (def.draws): the
// full source field (Value, In-force column, Varies by…: varies.js
// variedInput) while the key can vary by policy (v_number), else a typed
// number; written through the form. On a sensitivity's page it has its own
// state (Base and its words), never the block's.
// leafRow is a block's number as the standard source field (widgets.js
// leafSource) in a kit row, its error under the label.
function leafRow(label, x, set, opt = {}) {
  const el = leafSource(label, x, set, opt);
  return krow(opt.part, label, el, { ...opt, under: [el.err, ...(opt.under || [])] });
}

function fundKit(fundKey, ctx, inherited) {
  const label = "Guaranteed fund rate";
  const fd = ctx.form.fieldOf ? ctx.form.fieldOf(fundKey) : null;
  const ed = editor("varied");
  const v = (ctx.values || {})[fundKey];
  if (ed && fd && fd.kind === "v_number") {
    return h("div", { class: "krowset", "data-part": "guaranteed_rate", "data-key": fundKey },
      ed({ ...fd, name: label }, v, (x) => ctx.form.setValue(fundKey, x, false), { ...ctx, ...tablePart(fundKey), field: fd, name: label, inherited, ...(ctx.form.sensCtx ? ctx.form.sensCtx(fundKey) : {}) }));
  }
  return plainNumRow(label, Array.isArray(v) ? one(v) : v, (x) => ctx.form.setValue(fundKey, x, false), { part: "guaranteed_rate", inherited });
}

// tenorAdjective is a tenor as an adjective: 5y is 5-year, 3m 3-month.
const tenorAdjective = (t) => String(t || "").replace(/^(\d+)y$/, "$1-year").replace(/^(\d+)m$/, "$1-month");

// formulaParts is a rate source in words for the formula line: [the rate
// (bold), the spread] ("the 5-year scenario rate", " − 1%").
function formulaParts(k, s) {
  if (k === "declared") return [isObj(s.rate) ? "each policy's declared rate" : given(s.rate) ? pctText(s.rate) : "the declared rate", ""];
  let w = k === "earned" ? (grossOf(s) ? "the gross earned rate" : "the net earned rate") : `the ${tenorAdjective(s.tenor)} scenario rate`;
  if (isObj(s.scalar)) w = `each policy's scale × ${w}`;
  else if (given(s.scalar) && Number(s.scalar) !== 1) w = `${decimalText(s.scalar)} × ${w}`;
  if (isObj(s.spread)) return [w, " + each policy's spread"];
  const sp = given(s.spread) ? Number(s.spread) : 0;
  return [w, sp < 0 ? ` − ${pctText(-sp)}` : sp > 0 ? ` + ${pctText(sp)}` : ""];
}

// kitWarning is a row validation in the warning color (SPEC_UI_v2 §5).
const kitWarning = (text) => h("div", { class: "wtext", "data-crediting-warn": "", text });

// kitCurrentWarning is the in-force file's current rates below the
// guaranteed minimum (UI01_3a: "N records below the guaranteed minimum —
// lifted to it when run"); null when none is.
function kitCurrentWarning(cur, floor) {
  if (!currentWarning(cur, floor)) return null;
  if (cur.below == null) return `Some records below the guaranteed minimum (the lowest ${pctText(cur.min)}) — lifted to it when run`;
  return `${cur.below.toLocaleString("en-US")} ${cur.below === 1 ? "record" : "records"} below the guaranteed minimum — lifted to it when run`;
}

// kitGroups draws one value of the crediting rules as the page's groups
// (Current rate, Renewal rate, Guarantee, New sales): value the rules (a
// plain object), onChange(rules) with a copy; vary(rules, start) when the
// Declared renewal rate's "Varies by…" varies the block (rules, or null
// and the field to start the rules editor on).
function kitGroups(def, value, onChange, ctx, vary) {
  // Every number of the block is the standard field (UI03), but a blank
  // cell's value under a column read ("Where the file is blank": opt.plain).
  const blockVary = vary ? (at) => varyBy(at, ctx, written(v), (rules, start) => vary(rules, start)) : null;
  // at is a number's own key in the block, for its table's page; none in a
  // rule among several (ctx.inRule).
  const at = (k) => (ctx.field && ctx.field.key === def.key && !ctx.inRule ? def.key + "." + k : "");
  const numRow = (label, x, set, opt = {}) => (opt.plain ? plainNumRow(label, x, set, opt) : leafRow(label, x, set, { ...opt, ctx, vary: blockVary, redraw: () => redraw() }));
  const v = isObj(value) ? { ...value } : {};
  // A sensitivity's page (SN2b §2): each number its own field, on Base
  // while it is the base's (ctx.sensPart, form.js); bv the base's rules.
  const bv0 = ctx.sensBase !== undefined ? one(ctx.sensBase) : undefined;
  const bv = isObj(bv0) ? bv0 : {};
  const ps = (id, bx, x, set, show = decimalText, blank = undefined) => (ctx.sensPart ? ctx.sensPart(id, bx, x, set, isObj(bx) ? readsWords(bx) : given(bx) ? show(bx) : blank) : null);
  const bpart = (which) => (isObj(bv[which]) ? bv[which] : {});
  const key = (ctx.field && ctx.field.key) || def.key || "crediting";
  const tenors = (ctx.choices && ctx.choices.tenors) || [];
  const mem = memOf(key, ctx);
  const box = h("div", { class: "kcredrows" });
  const inherited = !!ctx.inherited;
  let slots = {};
  let formulaEl = null;
  const slot = (k) => (slots[k] = h("div", { "data-warn-slot": k }));
  const warnAll = () => {
    const floor = floorOf(v);
    const cur = current(ctx, floor);
    const n = { stub: cur && cur.column ? kitCurrentWarning(cur, floor) : floorWarning(v.stub, floor),
      renewal: v.hold_stub === true ? null : floorWarning(v.renewal, floor), issue: v.issue !== undefined ? floorWarning(v.issue, floor) : null };
    let count = 0;
    for (const [k, el] of Object.entries(slots)) {
      if (!el) continue;
      fill(el, n[k] ? kitWarning(n[k]) : null);
      if (n[k]) count++;
    }
    if (ctx.warn) ctx.warn("crediting:" + key, count);
  };
  // unset: no renewal rate typed on every product (ownPart): each
  // product's own, so no choice is marked and the formula says so.
  const unset = () => !!ownPart(ctx) && v.hold_stub !== true && !(isObj(v.renewal) && Object.values(v.renewal).some(given));
  // renewalFormula is the renewal rate's formula line, in words.
  const renewalFormula = () => {
    const months = given(v.guarantee_months) ? Number(v.guarantee_months) : null;
    const every = months ? (ctx.years ? `, set every ${decimalText(months / 12)} ${months === 12 ? "year" : "years"}` : `, set every ${months} ${months === 1 ? "month" : "months"}`) : "";
    if (v.hold_stub === true) return ["Renewal rate = ", h("b", { text: "each policy's current rate" }), ", kept for the whole projection."];
    if (unset()) return ["Renewal rate = ", h("b", { text: "each product's own" }), every + "."];
    const k = kindOf(v.renewal);
    const [w, sp] = formulaParts(k, isObj(v.renewal) ? v.renewal : {});
    return ["Renewal rate = ", h("b", { text: w }), sp, every + "."];
  };
  const emit = () => {
    onChange(written(v));
    warnAll();
    if (formulaEl) fill(formulaEl, ...renewalFormula());
  };

  // sourceRows are a rate's sub-rows for its choice k, its numbers read
  // from s: Declared its rate; Scenario the tenor, the
  // scale and the spread; Earned rate net or gross, the scale and the
  // spread.
  const sourceRows = (which, label, k, s, opt = {}) => {
    const put = sourcePut(v, mem, which, k, tenors, emit, { base: bv[which] });
    if (k === "declared") {
      const setRate = (x) => put(label, "rate", x);
      return [numRow(label, s.rate, setRate,
        { sub: true, blank: opt.blank || "0", inherited, more: opt.more, place: at(which + ".rate"), attrs: { "data-rate-of": which }, sens: ps(which + ".rate", bpart(which).rate, s.rate, setRate) })];
    }
    const rows = [];
    if (k === "scenario") {
      const tenOpts = [...new Set([s.tenor, bpart(which).tenor, ...(tenors.length ? tenors : ["5y"])].filter(Boolean))];
      // On a sensitivity's page, Base first (the base's tenor).
      const tSens = ps(which + ".tenor", bpart(which).tenor, s.tenor, (x) => put(label + ": tenor", "tenor", x), String);
      const sel = tSens ? dropdown(label + ": tenor", tenOpts.map((t) => [t, tenorWords(t)]), s.tenor, (t) => put(label + ": tenor", "tenor", t), { sensitivity: tSens })
        : h("select", { class: "dd", "aria-label": label + ": tenor", "data-tenor": "", onchange: () => put(label + ": tenor", "tenor", sel.value) },
          tenOpts.filter((t) => t !== bpart(which).tenor || t === s.tenor || tenors.includes(t)).map((t) => h("option", { value: t, text: tenorWords(t), selected: t === s.tenor })));
      if (tSens) sel.dataset.tenor = "";
      rows.push(krow(null, "Tenor", sel, { sub: true, attrs: { "data-tenor-of": which } }));
    } else {
      rows.push(krow(null, "Net of defaults, investment expenses and gains or losses", switchInput(label + ": net", !grossOf(s), (on) => put(label + ": net", "earned_rate", on ? "portfolio" : { portfolio: "ALL", income: "gross" })), { sub: true, attrs: { "data-net-of": which } }));
    }
    const setScalar = (x) => put(label + ": × the rate", "scalar", x);
    const setSpread = (x) => put(label + ": spread", "spread", x);
    rows.push(numRow("× the rate", s.scalar, setScalar,
      { sub: true, beside: which + ".scalar", unit: "×", blank: "1", inherited, place: at(which + ".scalar"), attrs: { "data-scalar-of": which }, sens: ps(which + ".scalar", bpart(which).scalar, s.scalar, setScalar, decimalText, "1") }));
    rows.push(numRow("Spread", s.spread, setSpread, { sub: true, beside: which + ".spread", blank: "0", inherited, place: at(which + ".spread"), attrs: { "data-spread-of": which }, sens: ps(which + ".spread", bpart(which).spread, s.spread, setSpread, decimalText, "0") }));
    return rows;
  };

  const choices = choicesOf(v);
  const draw = () => {
    choices();
    slots = {};
    const floor = floorOf(v);
    const cur = current(ctx, floor);
    const fromFile = !!(cur && cur.column);

    // Current rate: the current (stub) rate, In-force while the format
    // maps credited_rate (its blank cells then the rate typed below it),
    // a value, or a scenario rate picked from the source menu.
    const stub = isObj(v.stub) ? v.stub : {};
    const scen = kindOf(stub) === "scenario";
    // UI03: Default (no stub rate: 0), and the rate from a table.
    const stubTable = isObj(stub.rate) && given(stub.rate.from_table);
    const mode = fromFile ? "inforce" : scen ? "scenario" : stubTable ? "table" : !given(stub.rate) ? "default" : "value";
    if (given(stub.rate) && !isObj(stub.rate)) mem.stubRate = stub.rate;
    const unread = async () => (!fromFile || (await readingColumn(() => cur.link.writeFormat((L) => { delete L.fields[CURRENT]; }))));
    const stubMenu = async () => {
      // A column read on a page with no in-force sources of its own (a
      // sensitivity's, which never changes the format, P9): another source
      // would run for the file's blanks alone, so none is offered.
      if (fromFile && !cur.link) {
        const { items, opt: mopt } = sourceMenu({ mode, noDefault: true, noValue: true, columns: false, varies: { disabled: !blockVary }, elsewhere: { label: "Change on the product's In-force page" } });
        return { items, opt: mopt, pick: async (x) => (x === "more:Varies by…" && blockVary ? blockVary(stubEl.querySelector(".src")) : undefined) };
      }
      // On the product page (its in-force sources): the file's columns,
      // or a line saying there is no file yet; after the tables, a tenor
      // of the scenarios (the standard menu, kit.js sourceMenu).
      const cols = cur && cur.link ? cur.list : [];
      const { items, opt: mopt } = sourceMenu({ mode, own: ownPart(ctx), blank: "0", columns: (cur && cur.link) || noFileYet(ctx) ? cols : false, columnOn: (c) => fromFile && cur.column === c.value,
        tables: await tableChoices(ctx.dir || "", stubTable ? stub.rate.from_table : ""),
        after: [{ heading: "Scenario rate" }, ...[...new Set([...(tenors.length ? tenors : ["5y"]), ...(scen ? [stub.tenor] : [])])].map((t) => ({ label: tenorWords(t), value: "tenor:" + t, on: mode === "scenario" && stub.tenor === t }))],
        varies: { disabled: !blockVary } });
      return { items, opt: mopt, pick: async (x) => {
        if (!x) return;
        if (x === "more:Varies by…") return blockVary && blockVary(stubEl.querySelector(".src"));
        if (x === "default") { if (!(await unread())) return; v.stub = {}; emit(); return draw(); }
        if (x === "browse" || x.startsWith("table:")) {
          const was = chosenOf(v, "stub");
          const p = x === "browse" ? await browseTable(ctx.dir || "", stubTable ? stub.rate.from_table : "", "Current credited rate") : x.slice(6);
          if (!p || !(await unread())) return;
          // (Another choice made while the table was read stays.)
          if (chosenOf(v, "stub") !== was) return losePick("Current credited rate");
          if (lostAway(v, "stub", "Current credited rate")) return;
          v.stub = { rate: readPicked(ctx.dir, stub.rate, p) }; emit(); return draw();
        }
        const [kind, ...rest] = x.split(":");
        const name = rest.join(":");
        if (kind === "inforce") {
          // The pick maps credited_rate (policies.js mapField: a column
          // another field reads is moved, asked first).
          await readingColumn(() => (cur.link.mapField ? cur.link.mapField(CURRENT, name) : cur.link.writeFormat((L) => { L.fields[CURRENT] = { column: name }; })), choiceReplaced);
        } else if (kind === "value") {
          if (!(await unread())) return;
          if (scen) v.stub = given(mem.stubRate) ? { rate: mem.stubRate } : {};
        } else if (kind === "tenor") {
          if (!(await unread())) return;
          v.stub = cleanSource("scenario", { ...stub, tenor: name }, tenors);
        }
        emit();
        draw();
      } };
    };
    const stubErr = h("div", { class: "errtext", "data-num-err": "" });
    const bstub = bpart("stub");
    const stubSens = !fromFile && !scen && !stubTable && !isObj(bstub.rate) ? ps("stub.rate", bstub.rate, stub.rate, (x) => sourcePut(v, mem, "stub", "declared", tenors, emit)("Current credited rate", "rate", x)) : null;
    const stubWas = v.stub;
    const putStub = typing((x) => { v.stub = x === null ? {} : { rate: x }; emit(); }, () => { if (stubWas === undefined) delete v.stub; else v.stub = stubWas; emit(); });
    const stubEl = sourceField({ name: "Current credited rate", mode, tab: scen && !fromFile ? "Scenario" : undefined, sensitivity: stubSens,
      value: fromFile ? cur.column : scen ? stub.tenor : stubTable ? String(stub.rate.from_table) : given(stub.rate) ? decimalText(stub.rate) : "", unit: "rate / year", inherited, own: ownPart(ctx), blankMeaning: fromFile || scen ? undefined : ownPart(ctx) || "0",
      menu: async () => stubMenu(),
      onValue: (t) => {
        const x = num(t);
        stubErr.textContent = Number.isNaN(x) ? `Must be a number — you typed ${t.trim()}` : "";
        stubEl.classList.toggle("err", Number.isNaN(x));
        putStub(x);
      } });
    const blanks = fromFile && cur.blanks != null ? cur.blanks : null;
    const stubRows = [krow("stub", "Current credited rate", stubEl, { under: [stubErr, slot("stub")],
      note: fromFile && blanks ? `${blanks.toLocaleString("en-US")} of ${cur.records.toLocaleString("en-US")} records blank` : "" })];
    if (fromFile) {
      stubRows.push(numRow("Where the file is blank", scen ? null : stub.rate, (x) => { v.stub = given(x) ? { rate: x } : {}; emit(); },
        { sub: true, inherited, plain: true, placeholder: scen ? "the " + stub.tenor + " scenario rate" : "", attrs: { "data-stub-blank": "" } }));
    } else if (scen) {
      const putStubSource = sourcePut(v, mem, "stub", "scenario", tenors, emit);
      stubRows.push(numRow("Spread", stub.spread, (x) => putStubSource("Current credited rate: spread", "spread", x),
        { sub: true, beside: "stub.spread", blank: "0", inherited, place: at("stub.spread"), attrs: { "data-spread-of": "stub" } }));
    }
    const years = !!ctx.years;
    const setMonths = (x) => { if (given(x)) v.guarantee_months = x; else delete v.guarantee_months; emit(); };
    const showMonths = years ? (m) => String(m / 12) : (m) => String(m);
    const declared = numRow("Declared every", v.guarantee_months, setMonths,
      { part: "guarantee_months", place: at("guarantee_months"), unit: years ? "years" : "months", inherited, blank: "every month", show: showMonths, read: years ? (y) => Math.round(y * 12) : (m) => m,
        sens: ps("guarantee_months", bv.guarantee_months, v.guarantee_months, setMonths, showMonths) });

    // Renewal rate.
    const hold = v.hold_stub === true;
    const renKind = hold ? "hold" : kindOf(v.renewal);
    const renewal = !hold ? (mem.renewal[renKind] = isObj(v.renewal) ? { ...v.renewal } : freshSource(mem, "renewal", renKind, tenors)) : null;
    const renSeg = segmented("Renewal rate is", RENEWAL_CHOICES, unset() ? undefined : renKind, (k) => {
      if (k === "hold") { v.hold_stub = true; delete v.renewal; } else { delete v.hold_stub; v.renewal = cleanSource(k, freshSource(mem, "renewal", k, tenors), tenors); }
      emit(); draw();
    }, { idPrefix: segIds("krenewal", key, ctx),
      sensitivity: (() => {
        const bk = bv.hold_stub === true ? "hold" : kindOf(bv.renewal);
        const st = ctx.sensPart && ctx.sensPart("renewal.kind", bk, renKind, () => { if (bv.hold_stub === true) { v.hold_stub = true; delete v.renewal; } else { delete v.hold_stub; if (bv.renewal !== undefined) v.renewal = JSON.parse(JSON.stringify(bv.renewal)); else delete v.renewal; } emit(); },
          (RENEWAL_CHOICES.find(([k]) => k === bk) || [])[1] || "");
        return st && { ...st, state: renKind === bk ? "base" : "" };
      })() });
    // The Declared rate varies (the block as a whole, by one field).
    const varies = vary ? [{ label: "Varies by…", run: (at) => varyBy(at, ctx, written(v), (rules, start) => vary(rules, start)) }] : undefined;
    formulaEl = formula(...renewalFormula());
    formulaEl.dataset.creditingFormula = "";
    const renewalRows = [krow("renewal", "Renewal rate is", renSeg, { under: [slot("renewal")] }),
      hold ? [] : sourceRows("renewal", "Renewal rate", renKind, renewal, { more: varies }),
      formulaEl];

    // Guarantee: an ISWL's guaranteed fund rate, the guaranteed minimum (a
    // rate, or read per policy from an in-force attribute, its blank cells
    // the rate under it), the ceiling while a rate reads a scenario or the
    // earned rate.
    const fundKey = (def.draws || [])[0];
    const fund = fundKey && ctx.form ? fundKit(fundKey, ctx, inherited) : null;
    // The In-force list is every column of the file (UI01_6c): a column
    // picked is read through the attribute reading it, declared now when
    // none does (readColumn); the tab shows its header.
    const floorRead = isObj(v.floor) && given(v.floor.from_inforce);
    const floorCol = floorRead ? attrColumn(ctx.summary, v.floor.from_inforce) : "";
    const floorCols = inforceColumns(ctx.summary);
    if (floorRead && !floorCols.some((c) => c.value === floorCol)) floorCols.push({ value: floorCol, label: floorCol });
    if (given(v.floor) && !isObj(v.floor)) mem.floor = v.floor;
    // The standard field (UI03, leafSource): Default (0), Value, a column,
    // a table, Varies by… (the block).
    const floorEl = leafSource("Guaranteed minimum rate", v.floor, (x, quiet) => {
      const was = !isObj(v.floor);
      if (x === null || x === undefined) delete v.floor; else v.floor = x;
      if (typeof x === "number") mem.floor = x;
      emit();
      if (!quiet && (typeof x !== "number" || !was)) draw();
    }, { place: at("floor"), unit: "rate / year", blank: "0", inherited, ctx, vary: blockVary,
      sens: !floorRead && !isObj(bv.floor) ? ps("floor", bv.floor, v.floor, (x) => { if (x === null || x === undefined) delete v.floor; else v.floor = x; emit(); }) : null });
    const floorErr = floorEl.err;
    const floorRows = [krow("floor", "Guaranteed minimum rate", floorEl, { under: [floorErr, ...(floorRead ? columnWarningEls(ctx.summary, floorCol) : [])] })];
    if (floorRead) {
      floorRows.push(numRow("Where the file is blank", v.floor.default, (x) => { if (given(x)) v.floor.default = x; else delete v.floor.default; emit(); },
        { sub: true, inherited, plain: true, placeholder: "blank: stop the run", attrs: { "data-floor-blank": "" } }));
    }
    const issueOn = v.issue !== undefined;
    const reads = [hold ? null : v.renewal, issueOn ? v.issue : null, v.stub].some((x) => ["scenario", "earned"].includes(kindOf(x)));
    const ceiling = reads
      ? numRow("Ceiling", v.ceiling, (x) => { if (given(x)) v.ceiling = x; else delete v.ceiling; emit(); }, { part: "ceiling", place: at("ceiling"), inherited, placeholder: "blank: none",
        sens: ps("ceiling", bv.ceiling, v.ceiling, (x) => { if (given(x)) v.ceiling = x; else delete v.ceiling; emit(); }) })
      : given(v.ceiling) ? krow("ceiling", "Ceiling", h("span", { class: "val", "data-also-ceiling": "" }, `${ceilingText(v.ceiling)} · set in the file · `,
        button("remove", () => { delete v.ceiling; emit(); draw(); }, "link")), { dim: true }) : null;

    // New sales: the at-issue rate (blank: the renewal rate's); a muted
    // row while the line has no new sales and the file sets none.
    let issueRows;
    const nb = !!ctx.newBusiness;
    if (!nb && !issueOn) {
      const href = ctx.line ? "#/product/" + encodeURIComponent(ctx.line) + "/policies" : null;
      issueRows = [krow("issue", "At-issue rate for new sales", h(href ? "a" : "span", { class: "val", href, "data-new-sales-off": "", text: "New sales is off · Policies ›" }), { dim: true })];
    } else {
      const issKind = issueOn ? kindOf(v.issue) : undefined;
      const issue = issueOn ? (mem.issue[issKind] = isObj(v.issue) ? { ...v.issue } : freshSource(mem, "issue", issKind, tenors)) : null;
      // Base first on a sensitivity's page: the base's at-issue choice.
      const bIss = bv.issue !== undefined ? kindOf(bv.issue) : undefined;
      const issSens = ctx.sensPart ? ctx.sensPart("issue.kind", bIss ?? null, issKind ?? null, () => { if (bv.issue === undefined) delete v.issue; else v.issue = JSON.parse(JSON.stringify(bv.issue)); emit(); },
        bIss ? (ISSUE_CHOICES.find(([k]) => k === bIss) || [])[1] : "Same as renewal") : null;
      const issSeg = segmented("At-issue rate for new sales", ISSUE_CHOICES, issKind, (k) => { v.issue = cleanSource(k, freshSource(mem, "issue", k, tenors), tenors); emit(); draw(); },
        { idPrefix: segIds("kissue", key, ctx), sensitivity: issSens });
      issueRows = [krow("issue", "At-issue rate for new sales", issSeg, { under: [slot("issue")], note: issueOn ? "" : hold ? "Not set: give one for policies issued in the projection" : ownPart(ctx) ? "Each product's own" : "Same as renewal" })];
      if (issueOn) {
        issueRows.push(...sourceRows("issue", "At-issue rate", issKind, issue, { blank: hold ? "none" : "the renewal rate" }));
        issueRows.push(h("div", { class: "row sub" }, h("div", { class: "lbl" },
          button(ownPart(ctx) ? "Each product's own" : "Same as renewal", () => { delete v.issue; emit(); draw(); }, "link", { "data-issue-clear": "" }))));
      }
    }

    fill(box,
      kgroup("current", "Current rate", stubRows, declared),
      kgroup("renewal", "Renewal rate", renewalRows),
      kgroup("guarantee", "Guarantee", fund, floorRows, ceiling),
      kgroup("new_sales", "New sales", issueRows));
    warnAll();
  };
  // (Drawn once the picks on their way are in the rows they were made in.)
  const redraw = heldDraw(draw, () => box.isConnected);
  draw();
  box.redraw = draw;
  return box;
}

// kitCrediting is the crediting rules on a kit page (ctx.krows): one value
// drawn as the page's groups (kitGroups); rules (the block varied by
// policy) the rules editor as today, each rule's value drawn by
// v_crediting, with an ISWL's guaranteed fund rate above it.
function kitCrediting(f, value, onChange, ctx) {
  const key = (ctx.field && ctx.field.key) || f.key;
  const box = h("div", { class: "kcrediting", "data-crediting": key });
  let rules = value;
  let start = null; // the field the rules editor starts varying by
  const draw = () => {
    if (start === null && (rules == null || one(rules) !== undefined)) {
      // Rules that say nothing, from rules that said nothing (a
      // sensitivity's Value with nothing typed), are no change: written,
      // they would read as rules with every rate blank.
      // (Nor is a pick that lands after Varies by… was chosen written over
      // the rules editor drawn in the groups' place.)
      const groups = kitGroups(f, one(rules), (x) => { if (box.isConnected && !box.contains(groups)) return losePick("Crediting"); if (empty(x) && empty(one(rules))) return; rules = flat(x); onChange(rules); }, { ...ctx, field: f },
        (next, d) => { if (next) { rules = next; onChange(rules); } start = next ? null : d; draw(); });
      fill(box, groups);
      box.dataset.view = "one";
      return;
    }
    const head = h("div", { class: "vary" });
    // Opened from Varies by… (start): nothing changes until a rule does
    // (varies.js openRules).
    const ed = start !== null ? openRules({ ...f, widget: undefined }, one(rules) ?? {}, (x, r) => {
      rules = x;
      start = null;
      onChange(x);
      if (one(r) !== undefined) setTimeout(() => box.isConnected && draw(), 0);
    }, { ...ctx, field: f, headHost: head, inheritKey: f.key }, start, rules) : editor("varies")({ ...f, widget: undefined }, rules, (x) => {
      rules = x;
      onChange(x);
      if (one(x) !== undefined) setTimeout(() => box.isConnected && draw(), 0);
    }, { ...ctx, field: f, legacy: true, headHost: head });
    const fundKey = (f.draws || [])[0];
    const fund = fundKey && ctx.form ? fundKit(fundKey, ctx, !!ctx.inherited) : null;
    fill(box, fund ? kgroup("guarantee", "Guarantee", fund) : null,
      kgroup("rules", "Crediting", h("div", { class: "row wide", "data-crediting-rules": "" }, h("div", { class: "lbl" }, h("span", { text: "Varies by policy" }), head), ed)));
    box.dataset.view = "rules";
  };
  draw();
  const link = ctx.inforce && ctx.inforce.shown ? ctx.inforce : null;
  if (link && link.listen) {
    // (Drawn once a column being read for one of its rows is in it.)
    const again = heldDraw(() => { if (box.dataset.view === "one") draw(); }, () => box.isConnected);
    link.listen(again, () => box.isConnected);
  }
  return box;
}

// The widget: the value goes to the varies-by editor, each rule's value
// drawn by v_crediting. The guaranteed fund rate (one key, not the rules')
// is drawn in the rows while the rules are one value, else above them.
// On a kit page (ctx.krows) the page's groups (kitCrediting).
function credBlock(f, value, onChange, ctx) {
  if (ctx.krows) return kitCrediting(f, value, onChange, ctx);
  const varies = editor("varies");
  const single = value == null || one(value) !== undefined;
  const inner = { ...ctx, field: f, fundHere: single };
  if (!varies) return creditingRows(f, one(value), (x) => onChange(flat(x)), inner);
  const ed = varies({ ...f, widget: undefined }, value, onChange, { ...inner, headHost: ctx.varyHost });
  return single ? ed : h("div", { class: "stack" }, fundRow(f, ctx), ed);
}

registerEditor("crediting", credBlock);
register("v_crediting", creditingRows);

// The read-back's extra (the layout's read_back extra crediting): no
// control of its own; the page's context for the words.
registerEditor("extra:crediting", (ctx) => {
  const el = h("span", { class: "hidden", "data-crediting-extra": "" });
  const link = ctx.inforce && ctx.inforce.shown ? ctx.inforce : null;
  if (link && link.listen) link.listen(() => ctx.again(), () => el.isConnected);
  return {
    el,
    context: () => {
      const cur = current(ctx, null);
      const out = { "$crediting.current_column": cur ? cur.column : "" };
      if (cur && cur.blanks != null) out["$crediting.current_blanks"] = cur.blanks;
      return out;
    },
  };
});
