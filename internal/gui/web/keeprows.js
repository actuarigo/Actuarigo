// keeprows.js: the rows a line uses (its keep_records): the rules in words
// (ruleText, keepChips), whether the editor can draw a line's rules
// (drawable), the status column the layout wizard looks for
// (looksLikeStatus), and the rule editor itself (editKeepRows): a modal on
// a narrow window, a side panel otherwise. Each rule is a field (a field the
// layout maps or an attribute it declares; "A column not used yet…"
// declares one, ui.declareAttribute) and one test. A value test lists the
// field's values from the line's in-force summary (its Counts), each a
// checkbox with its row count: checked is kept. An "is one of" rule's
// unchecked values not yet decided would stop the run, so they are listed
// in a warning box until "I've checked these: leave them out" writes them
// to left_out; Save waits for that. A number test shows the field's range
// (Min, Max). Beside the rules, the rows and totals the rules would keep
// (POST /api/inforce/keep-preview). Save hands the rules to the caller's
// save (the projection file, through saveLines); Use every row hands it
// null (the key removed). The editor imports no page.

import { api } from "./api.js";
import { h, button, modal, fill, declareAttribute, num } from "./ui.js";

// TESTS are the tests a rule can make, as the editor offers them.
const TESTS = [
  ["in", "is one of"], ["not_in", "is not one of"], ["above", "is above"], ["at_least", "is at least"],
  ["below", "is below"], ["at_most", "is at most"], ["between", "is between"], ["blank", "is blank or not"],
];
const TEST_KEYS = TESTS.map(([k]) => k);
const NUMBER_TESTS = ["above", "at_least", "below", "at_most"];
const DECLARE = "\u0000declare";

const label = (field) => String(field).replace(/_/g, " ");
const valueText = (v) => (v === "" ? "(blank)" : v);
const str = (v) => (v === null || v === undefined ? "" : String(v));
const whole = (x) => Math.round(x).toLocaleString("en-US");
const rowsOf = (n) => `${n.toLocaleString("en-US")} ${n === 1 ? "row" : "rows"}`;

// testOf is a rule's test key, or "" when it has none or several.
const testOf = (r) => {
  const keys = TEST_KEYS.filter((k) => r[k] !== undefined && r[k] !== null);
  return keys.length === 1 ? keys[0] : "";
};

// ruleText is a rule (as the projection file holds it) in words, as the
// run log writes it, with spaces for underscores: "status in ACT",
// "account value above 0".
export function ruleText(r) {
  const f = label(r.field || "");
  switch (testOf(r)) {
    case "in": return `${f} in ${(r.in || []).map((v) => valueText(str(v))).join(", ")}`;
    case "not_in": return `${f} not in ${(r.not_in || []).map((v) => valueText(str(v))).join(", ")}`;
    case "between": return `${f} between ${r.between[0] ?? "(blank)"} and ${r.between[1] ?? "(blank)"}`;
    case "blank": return r.blank ? `${f} is blank` : `${f} is not blank`;
    case "": return f;
  }
  const t = testOf(r);
  return `${f} ${t.replace(/_/g, " ")} ${r[t]}`;
}

// keepChips are a line's rules as chips, or "Every row".
export const keepChips = (rules) => (rules && rules.length
  ? rules.map((r) => h("span", { class: "tag", "data-keep-rule": "", text: ruleText(r) }))
  : [h("span", { class: "muted", "data-keep-every": "", text: "Every row" })]);

// drawable reports whether the editor can draw every rule: a field and
// one test it offers, left_out only with in, nothing else.
export function drawable(rules) {
  return (rules || []).every((r) => {
    if (!r || typeof r !== "object" || typeof r.field !== "string") return false;
    const t = testOf(r);
    if (!t) return false;
    const extra = Object.keys(r).filter((k) => k !== "field" && k !== t && !(k === "left_out" && t === "in"));
    if (extra.length) return false;
    if ((t === "in" || t === "not_in") && !Array.isArray(r[t])) return false;
    if (t === "between" && !(Array.isArray(r.between) && r.between.length === 2)) return false;
    return true;
  });
}

// STATUS_HEADERS are the normalized headers of a status column.
const STATUS_HEADERS = ["STATUS", "POLSTATUS", "POLICYSTATUS", "STAT", "STATUSCD", "STATCD"];

// looksLikeStatus reports whether a column header looks like a policy
// status: upper case, letters and digits only, one of STATUS_HEADERS.
export const looksLikeStatus = (header) => STATUS_HEADERS.includes(String(header || "").toUpperCase().replace(/[^A-Z0-9]/g, ""));

// stateOf is a rule as the editor edits it: for a value test, kept (the
// values checked) and leftOut (an in rule's decided values).
function stateOf(r) {
  const t = testOf(r);
  const s = { field: r.field, test: t, kept: new Set(), leftOut: [], listed: [], number: "", low: "", high: "", blank: true };
  if (t === "in") {
    s.listed = (r.in || []).map(str);
    s.kept = new Set(s.listed);
    s.leftOut = (r.left_out || []).map(str);
  } else if (t === "not_in") {
    s.listed = (r.not_in || []).map(str);
  } else if (t === "between") {
    [s.low, s.high] = r.between.map((x) => String(x ?? ""));
  } else if (t === "blank") {
    s.blank = !!r.blank;
  } else if (t) {
    s.number = String(r[t]);
  }
  return s;
}

// given: a box holding a number (num: blank is null, not a number NaN).
const given = (t) => { const x = num(t); return x !== null && !Number.isNaN(x); };

// emit is a rule as the projection file holds it, or null while it is
// not complete. values are the field's values the editor lists.
function emit(s, values) {
  if (!s.field || !s.test) return null;
  const all = [...new Set([...values, ...s.listed, ...s.leftOut])];
  switch (s.test) {
    case "in": {
      const r = { field: s.field, in: all.filter((v) => s.kept.has(v)) };
      const out = s.leftOut.filter((v) => !s.kept.has(v));
      if (out.length) r.left_out = out;
      return r;
    }
    case "not_in": return { field: s.field, not_in: all.filter((v) => !s.kept.has(v)) };
    case "between": return !given(s.low) || !given(s.high) ? null : { field: s.field, between: [num(s.low), num(s.high)] };
    case "blank": return { field: s.field, blank: s.blank };
  }
  return !given(s.number) ? null : { field: s.field, [s.test]: num(s.number) };
}

// loadValues reads what the editor lists: each field's and attribute's
// values (fields: Counts, Min, Max by name), the attributes, and the
// columns no field reads (for "A column not used yet…"; ctx is what
// ui.declareAttribute takes). From the line's in-force summary, or, with a
// source (the layout wizard's sample and unsaved layout), from the
// preview itself; a source declares no column. {error} when the file
// cannot be read.
async function loadValues(line, source) {
  if (source) {
    const r = await api.keepPreview({ line: line.name, keep_records: [], ...source }).catch((e) => ({ error: e.message }));
    if (r.error) return { error: r.error };
    return { fields: r.fields || {}, attrs: r.attr_names || [], unused: [], ctx: null };
  }
  const s = await api.summary({ line: line.name }).catch(() => null);
  if (!s || s.error) return { error: (s && s.error) || "" };
  const fields = { ...(s.fields || {}) };
  for (const a of s.attr_names || []) fields[a] = (s.dims || {})[a] || {};
  return { fields, attrs: s.attr_names || [], unused: s.unused || [], ctx: s };
}

// editKeepRows opens the rule editor on a line's rules: {m, line, save,
// prefill, source}; prefill is a rule to start from when the line has none
// (the layout wizard's status rule, nothing ticked), source the wizard's
// {inforce, layout} when the line does not read the file through a saved
// format yet. save(rules) writes them (null: every row) and resolves true
// when saved. Resolves to whether it saved.
export async function editKeepRows({ m, line, save, prefill, source }) {
  const current = line.keep_records || [];
  if (!drawable(current)) {
    await modal({ title: `Rows ${line.name} uses`, body: [
      h("p", { "data-keep-refused": "", text: "Edit keep_records in the projection file: its rules go beyond what this editor draws." }),
      h("p", {}, h("a", { href: "#/doc/projection/" + encodeURIComponent(m.st.projection), text: "Open the projection file" }),
        h("span", { class: "muted small", text: " (Advanced › Edit as text shows its YAML)" })),
    ] });
    return false;
  }
  let vals = await loadValues(line, source);
  if (vals.error !== undefined) {
    await modal({ title: `Rows ${line.name} uses`, body: h("p", { text: "The in-force file cannot be read" + (vals.error ? ": " + vals.error : ".") }) });
    return false;
  }
  const rules = (current.length ? current : prefill ? [prefill] : []).map(stateOf);
  if (!rules.length) rules.push(stateOf({ field: "" }));

  // The field's values' row counts and range.
  const info = (f) => vals.fields[f] || null;
  const valuesOf = (f) => Object.keys((info(f) || {}).counts || {}).sort((a, b) => (a === "" ? 1 : b === "" ? -1 : a.localeCompare(b)));
  const countOf = (f, v) => ((info(f) || {}).counts || {})[v] || 0;
  // A not_in rule keeps every value it does not list.
  for (const s of rules) if (s.test === "not_in") s.kept = new Set(valuesOf(s.field).filter((v) => !s.listed.includes(v)));
  const fieldOptions = () => [
    ...Object.keys(vals.fields).filter((f) => !vals.attrs.includes(f)).sort().map((f) => [f, label(f)]),
    ...vals.attrs.map((a) => [a, label(a) + " (attribute)"]),
  ];

  const wideNow = window.innerWidth >= 1000;
  const dlg = h("dialog", { class: "keeprows" + (wideNow ? " side" : ""), "aria-label": `Rows ${line.name} uses` });
  const rulesBox = h("div", { class: "keep-rules" });
  const totalsBox = h("div", { class: "keep-totals", "aria-live": "polite" });
  const saveBtn = button("Save", () => doSave(), "primary", { "data-keep-save": "" });
  let resolveFn;
  const done = new Promise((r) => (resolveFn = r));
  const close = (v) => { dlg.close(); dlg.remove(); resolveFn(v); };
  const doSave = async () => {
    const out = rules.map((s) => emit(s, valuesOf(s.field)));
    if (out.some((r) => !r)) return;
    if (await save(out)) close(true);
  };
  const everyRow = async () => { if (await save(null)) close(true); };

  // undecided is an in rule's values neither kept nor left out.
  const undecided = (s) => (s.test === "in" ? valuesOf(s.field).filter((v) => !s.kept.has(v) && !s.leftOut.includes(v)) : []);

  const chooseField = async (s, v) => {
    if (v === DECLARE) {
      const name = await declareAttribute(vals.ctx);
      if (name) {
        const fresh = await loadValues(line, source);
        if (fresh.error === undefined) vals = fresh;
        setField(s, name);
      }
      draw();
      return;
    }
    setField(s, v);
    draw();
  };
  const setField = (s, f) => {
    const fi = info(f);
    Object.assign(s, stateOf({ field: f }));
    s.test = fi && fi.min != null && !(fi.counts && Object.keys(fi.counts).length <= 10) ? "above" : "in";
  };
  const setTest = (s, t) => {
    if ((t === "in" || t === "not_in") && (s.test === "in" || s.test === "not_in")) { s.test = t; return; }
    const f = s.field;
    Object.assign(s, stateOf({ field: f }));
    s.test = t;
    if (t === "not_in") s.kept = new Set(valuesOf(f)); // nothing left out yet
  };

  const ruleRow = (s, i) => {
    // Text a number box cannot read leaves Save waiting: why, once it is left.
    const why = h("p", { class: "muted small hidden", "data-keep-unread": i });
    const unread = (e) => { const bad = e.target.validity.badInput; e.target.classList.toggle("invalid", bad); why.classList.toggle("hidden", !bad); why.textContent = bad ? `The text in ${e.target.getAttribute("aria-label")} is not a number.` : ""; };
    const fieldPick = h("select", { "aria-label": "Field", "data-keep-field": i, onchange: (e) => chooseField(s, e.target.value) },
      h("option", { value: "", text: "Choose a field…", selected: !s.field }),
      fieldOptions().map(([v, t]) => h("option", { value: v, text: t, selected: v === s.field })),
      vals.unused.length ? h("option", { value: DECLARE, text: "A column not used yet…" }) : null);
    const testPick = h("select", { "aria-label": "Test", "data-keep-test": i, disabled: !s.field, onchange: (e) => { setTest(s, e.target.value); draw(); } },
      TESTS.map(([k, t]) => h("option", { value: k, text: t, selected: k === s.test })));
    const fi = info(s.field);
    let value = null;
    if (s.field && (s.test === "in" || s.test === "not_in")) {
      const vs = [...new Set([...valuesOf(s.field), ...s.listed])];
      value = h("div", { class: "keep-values" },
        vs.length ? vs.map((v) => h("label", { class: "row small", "data-keep-value": v },
          h("input", { type: "checkbox", checked: s.kept.has(v), onchange: (e) => {
            if (e.target.checked) { s.kept.add(v); s.leftOut = s.leftOut.filter((x) => x !== v); } else s.kept.delete(v);
            draw();
          } }),
          h("span", { class: v === "" ? "muted" : "mono", text: valueText(v) }), h("span", { class: "muted num", text: rowsOf(countOf(s.field, v)) })))
          : h("p", { class: "muted small", text: "No values read from the file." }),
        fi && fi.counts_many ? h("p", { class: "muted small", text: "The file has more values than are listed here." }) : null,
        h("p", { class: "muted small", text: "Checked: kept." }));
      const open = undecided(s);
      if (open.length) {
        value.append(h("div", { class: "banner warn", "data-keep-undecided": i },
          h("p", { text: "These values have no decision yet and would stop the run: " + open.map((v) => `${valueText(v)} (${rowsOf(countOf(s.field, v))})`).join(", ") }),
          button("I've checked these: leave them out", () => { s.leftOut.push(...open); draw(); }, "small", { "data-keep-confirm": i })));
      }
    } else if (s.field && s.test === "between") {
      value = h("div", { class: "row" },
        h("input", { type: "number", value: s.low, "aria-label": "Low", "data-keep-low": i, oninput: (e) => { s.low = e.target.value; changed(); }, onblur: unread }),
        h("span", { text: "and" }),
        h("input", { type: "number", value: s.high, "aria-label": "High", "data-keep-high": i, oninput: (e) => { s.high = e.target.value; changed(); }, onblur: unread }));
    } else if (s.field && s.test === "blank") {
      value = h("select", { "aria-label": "Blank", "data-keep-blank": i, onchange: (e) => { s.blank = e.target.value === "1"; changed(); } },
        h("option", { value: "1", text: "keep blank cells only", selected: s.blank }), h("option", { value: "0", text: "keep the cells that are not blank", selected: !s.blank }));
    } else if (s.field && NUMBER_TESTS.includes(s.test)) {
      value = h("input", { type: "number", value: s.number, "aria-label": "Value", "data-keep-number": i, oninput: (e) => { s.number = e.target.value; changed(); }, onblur: unread });
    }
    const range = s.field && fi && fi.min != null && s.test !== "in" && s.test !== "not_in" && s.test !== "blank"
      ? h("div", { class: "muted small", "data-keep-range": i, text: `In the file: ${fi.min.toLocaleString("en-US")} to ${fi.max.toLocaleString("en-US")}` }) : null;
    return h("div", { class: "keep-rule card", "data-keep-rule-row": i },
      h("div", { class: "row" }, h("span", { class: "muted small", text: i ? "and" : "Keep rows where" }), fieldPick, testPick,
        button("Remove", () => { rules.splice(i, 1); draw(); }, "small", { "aria-label": "Remove rule " + (i + 1) })),
      value, why, range);
  };

  let timer = null, seq = 0;
  const preview = async () => {
    const out = rules.map((s) => emit(s, valuesOf(s.field)));
    if (!out.length || out.some((r) => !r)) { fill(totalsBox, h("p", { class: "muted small", text: "Finish the rules to see the rows they keep." })); return; }
    const n = ++seq;
    const r = await api.keepPreview({ line: line.name, keep_records: out, ...(source || {}) }).catch((e) => ({ error: e.message }));
    if (n !== seq) return;
    if (r.error) { fill(totalsBox, h("p", { class: "errtext", text: r.error })); return; }
    const row = (k, v, attrs) => h("tr", attrs || {}, h("td", { text: k }), h("td", { class: "num", text: v }));
    fill(totalsBox,
      h("h3", { text: "Rows" + (r.truncated ? " (first 200,000 rows)" : "") }),
      h("table", { class: "keep-counts" },
        row("Read", r.read.toLocaleString("en-US"), { "data-keep-read": "" }),
        r.left_out.map((c, i) => row("Left out by " + label(r.rules[i]), c.toLocaleString("en-US"), { "data-keep-left": i })),
        r.undecided ? row("Not decided", r.undecided.toLocaleString("en-US"), { "data-keep-open": "" }) : null,
        row("Kept", r.kept.toLocaleString("en-US"), { "data-keep-kept": "" })),
      r.totals.length ? [h("h3", { text: "Totals, file vs. kept" }), h("table", { class: "keep-sums" },
        h("tr", {}, h("th", {}), h("th", { text: "File" }), h("th", { text: "Kept" })),
        r.totals.map((t) => h("tr", { "data-keep-total": t.field }, h("td", { text: t.label || label(t.field) }), h("td", { class: "num", text: whole(t.file) }), h("td", { class: "num", text: whole(t.kept) }))))] : null);
  };
  const changed = () => {
    saveBtn.disabled = rules.some((s) => !emit(s, valuesOf(s.field)) || undecided(s).length);
    clearTimeout(timer);
    timer = setTimeout(preview, 250);
  };
  const draw = () => {
    fill(rulesBox, rules.map(ruleRow), button("Add a rule", () => { rules.push(stateOf({ field: "" })); draw(); }, "small", { "data-keep-add": "" }));
    changed();
  };

  dlg.append(
    h("div", { class: "dhead" }, h("h2", { text: `Rows ${line.name} uses` }), button("✕", () => close(false), "x", { "aria-label": "Close" })),
    h("div", { class: "dbody keep-body" }, h("div", {}, h("p", { class: "muted small", text: "The rules apply in order; a row a rule leaves out is not projected." }), rulesBox), totalsBox),
    h("div", { class: "dfoot" }, button("Use every row", everyRow, "", { "data-keep-every-row": "" }), h("span", { class: "grow" }), button("Cancel", () => close(false)), saveBtn));
  dlg.addEventListener("cancel", (e) => { e.preventDefault(); close(false); });
  document.body.append(dlg);
  dlg.showModal();
  draw();
  return done;
}
