// pages/listrow.js: the product page's list rows (SPEC_V0c), generalized
// from the Index strategies row (SPEC_I3a, strategiesrow.js, its first
// user). A list group (listrow.go: the catalog's aligned strategies, and
// the groups later specs add) is several entries per record, read one
// column per entry. Its File columns panel:
//   - what the file's headers say (the summary's detection);
//   - How the file holds each policy's items: one column per item (a line
//     per item of the product: its value columns; written as the constant
//     list of the items and columns: on the value lists), or pairs of
//     columns (Number of pairs, then a line per pair: code and value
//     columns, the policies filling it; written as columns: on every
//     list). A layout reading them from one column, | between entries
//     (legacy, kept for old files, never offered first), says so, with a
//     link to switch;
//   - Which item each code is (pairs): each distinct code once, the pairs
//     and policies holding it and an item picker, with a suggestion and
//     why, the meaning of the value column where the item says; Leave
//     these n policies out (leave_out:), Ignore it and keep the policy
//     (ignore:, where the group allows), Add one on its page. The
//     picks are the codes' field's code table (values:), saved with the
//     format, so next quarter's file asks only about new codes;
//   - the checks: the amounts add up to the total, the same item in two
//     pairs, pairs with no code, entries ignored, the rows the pairing
//     rules reject.
// Each code with no item is a thing to confirm on the file card (the run
// is refused until it has one).
//
// A group's own words (listrow.go's Words: the Riders row's "Your file
// holds riders as", SPEC_V9) replace wordsOf's; with offerOne, the legacy
// one-cell form is a third choice, last; with summary "held", the row's
// line counts the items held and the codes ignored ("1,527 riders on
// 1,204 policies: ADB on 820, …"), from the in-force summary.

import { h, button, num, checkNumber, bigMoney } from "../ui.js";

const nf = (n) => Number(n).toLocaleString("en-US");
export const policies = (n) => `${nf(n)} ${n === 1 ? "policy" : "policies"}`;
const cap = (s) => (s ? s[0].toUpperCase() + s.slice(1) : s);

// MAX_PAIRS is the most pairs the row offers (maxStrategyPairs).
export const MAX_PAIRS = 20;

// wordsOf are a group's words on the page: its item, the codes' name
// ("code"; a strategy's "description"), the ids' and attributes' prefix.
export function wordsOf(group, over = {}) {
  const item = group.item, items = group.items;
  return {
    item, items, code: "code", codes: "codes", prefix: "list-" + group.names,
    how: `How the file holds each policy's ${items}`,
    columnsLabel: `One column per ${item}`,
    pairsLabel: "Pairs of columns",
    which: `Which ${item} each code is`,
    oneText: `One column, | between ${items} (legacy)`,
    perId: "list-" + group.names + "-per-item",
    ...(group.words || {}),
    ...over,
  };
}

// unmatchedText is what isn't an item yet: codes (pairs), or items of the
// file the product lacks.
export const unmatchedText = (row, W) => row.form === "pairs"
  ? `${row.unmatched} ${row.unmatched === 1 ? `${W.code} isn't a ${W.item}` : `${W.codes} aren't ${W.items}`} yet`
  : `${row.unmatched} ${row.unmatched === 1 ? `${W.item} in the file isn't` : `${W.items} in the file aren't`} in the product yet`;

// confirmText is the file card's item for codes with no item.
export const confirmText = (row, W) => row.form === "pairs"
  ? `${row.group ? row.group.label : cap(W.items)}: ${row.unmatched} ${row.unmatched === 1 ? `${W.code} has` : `${W.codes} have`} no ${W.item} · ${policies(row.unmatched_policies)}`
  : `${row.group ? row.group.label : cap(W.items)}: ${unmatchedText(row, W)} · ${policies(row.unmatched_policies)}`;

// summaryLine is a list row's Policy details or values line: {from,
// checks, text, state}: the items the file holds and their amount ("2
// riders · $1.2M"), the checks each {text, state, to} (to: "codes" a code
// that isn't an item, "columns" the File columns), and the state: "ok",
// "warn", "confirm" (a run refused) or "missing".
export function summaryLine(row, W, missing, s) {
  const checks = [];
  let state = "ok";
  const add = (text, st, to) => { checks.push({ text, state: st, to }); if (st === "confirm" || (st === "warn" && state === "ok")) state = st; };
  if (missing || !row || !row.form) {
    if (missing) { add("Needed: choose how the file holds them", "missing", "columns"); state = "missing"; }
    return { from: "Not in the file", checks, state, text: ["Not in the file", ...checks.map((c) => c.text)].join(" · ") };
  }
  let from;
  if (W.summary === "held" && s) from = heldText(row, W, s);
  else if (row.form === "one") from = W.oneText;
  else {
    const n = (row.held || []).length;
    from = `${n} ${n === 1 ? W.item : W.items}` + (row.amount ? ` · ${bigMoney(row.amount)}` : "");
  }
  if (row.unmatched) add(unmatchedText(row, W), "confirm", "codes");
  if (row.ignored) add(`${nf(row.ignored)} ${row.ignored === 1 ? "entry" : "entries"} ignored`, "ok", "");
  if (row.total_rows) {
    if (row.add_up === row.total_rows) add("add up to the total ✓", "ok", "");
    else add(`add up to the total on ${nf(row.add_up)} of ${policies(row.total_rows)}`, "warn", "columns");
  }
  return { from, checks, state, text: [from, ...checks.map((c) => c.text)].join(" · ") };
}

// heldText is a group's items held, from the in-force summary (held_by,
// held_records and ignored, by the group's codes' field): "1,527 riders on
// 1,204 policies: ADB on 820, WP on 612. 14 CHILD riders ignored."; the
// product's items first, in its order.
export function heldText(row, W, s) {
  const names = row.group.names;
  const by = (s.held_by || {})[names] || {};
  const order = (row.items || []).map((b) => b.name);
  const held = Object.keys(by).sort((a, b) => {
    const ia = order.indexOf(a), ib = order.indexOf(b);
    return (ia < 0 ? order.length : ia) - (ib < 0 ? order.length : ib) || (ia < 0 && ib < 0 ? a.localeCompare(b) : 0);
  });
  const total = held.reduce((n, k) => n + by[k], 0);
  const of = (n) => `${nf(n)} ${n === 1 ? W.item : W.items}`;
  let text = total ? `${of(total)} on ${policies((s.held_records || {})[names] || 0)}: ${held.map((k) => `${k} on ${nf(by[k])}`).join(", ")}.` : `No ${W.items} in the file.`;
  const ign = (s.ignored || {})[names] || {};
  const codes = Object.keys(ign).sort();
  if (codes.length) text += " " + codes.map((c) => `${nf(ign[c])} ${c} ${ign[c] === 1 ? W.item : W.items}`).join(", ") + " ignored.";
  return text;
}

// listBody({s, row, line, state, save, redraw, addItem, W}) is the File
// columns panel of a list row: s the line's summary (its columns), row the
// group's row (listrow.go's words; the group in row.group), state the
// panel's own (kept across redraws: the choice of form and the pairs or
// columns being set), save(edit) writes the format (inforcesources.js
// writeFormat), redraw() draws it again, addItem() Add one in Product
// setup, W the group's words (wordsOf).
export function listBody({ s, row, line, state, save, redraw, addItem, W }) {
  const group = row.group;
  const values = group.values || [];
  const cols = s.columns || [];
  const items = (row.items || []).map((b) => b.name);
  const meaning = Object.fromEntries((row.items || []).filter((b) => b.meaning).map((b) => [b.name, b.meaning]));
  const det = row.detected || null;
  const P = W.prefix;
  const amountRole = (values[0] || {}).role || "amount";
  // The form shown: the layout's, or, when it reads none (or reads them
  // from one column), what the headers say, pairs where they say both.
  if (!state.how) {
    state.how = W.offerOne && row.form === "one" ? "one" : row.form === "pairs" || row.form === "columns" ? row.form : det && det.form === "columns" ? "columns" : det && det.pairs && det.pairs.length ? "pairs" : row.form === "one" ? "" : "pairs";
  }
  if (!state.pairs) {
    state.pairs = row.form === "pairs" ? row.pairs.map((p) => ({ ...p })) : det && det.pairs && det.pairs.length ? det.pairs.map((p) => ({ ...p })) : [{ description: "", amount: "" }];
  }
  if (!state.perItem) {
    const have = new Map((row.form === "columns" ? row.per_item : (det && det.columns) || []).map((c) => [c.item, c]));
    state.perItem = items.map((n) => ({ item: n, amount: "", rate: "", return: "", ...(have.get(n) || {}) }));
    for (const [n, c] of have) if (!items.includes(n)) state.perItem.push({ ...c });
  }
  const err = h("div", { class: "werr", role: "alert", id: P + "-error" });
  // select is a column picker. A column the format names that the file
  // lacks stays chosen (Save columns keeps it), said so beside it, with
  // what the entry reads: the field's value for a blank (field: the list
  // it is an entry of), else blank. Never red: the run reads the format.
  const select = (value, none, onchange, attrs = {}, field = "") => {
    const absent = !!value && !cols.includes(value);
    const sel = h("select", { ...attrs, onchange: (e) => onchange(e.target.value) },
      h("option", { value: "", selected: !value, text: none }),
      absent ? h("option", { value, selected: true, text: value + " (not in this file)" }) : null,
      cols.map((c) => h("option", { value: c, selected: c === value, text: c })));
    if (!absent) return sel;
    const blank = ((s.mapped || {})[field] || {}).blank;
    return h("span", { class: "stack" }, sel, h("span", { class: "muted small", "data-entry-absent": value,
      text: blank != null ? `isn't in this file, so that entry reads ${blank}, the format's value for a blank` : "isn't in this file, so that entry reads as blank" }));
  };
  // grid is a table's class: the strategies' own (cols4, cols6), else by
  // its kind and the number of value columns (pairs1, per1 ...).
  const grid = (kind, cls) => ({ class: "strattable " + (cls || kind + Math.min(3, Math.max(1, values.length))) });

  // ---- how the file holds them ----------------------------------------
  const radio = (value, label) => h("label", { class: "row small" },
    h("input", { type: "radio", name: P + "how-" + line.name, value, checked: state.how === value, [W.howAttr || `data-${P}-how`]: value, onchange: () => { state.how = value; redraw(); } }), label);
  const one = row.form === "one" && !W.offerOne ? h("p", { class: "help", id: P + "-one" }, `${W.oneText} (${((s.mapped || {})[group.names] || {}).columns ? s.mapped[group.names].columns.join(", ") : "a constant"}). `,
    h("a", { href: "#", "data-switch": "pairs", onclick: (e) => { e.preventDefault(); state.how = "pairs"; redraw(); } }, "Switch to pairs of columns"), " or ",
    h("a", { href: "#", "data-switch": "columns", onclick: (e) => { e.preventDefault(); state.how = "columns"; redraw(); } }, W.columnsLabel.replace(/^One/, "one"))) : null;

  let table = null;
  // With the meanings' column (W.meaningLabel), each item's line says what
  // its value column holds.
  const meanCol = !!W.meaningLabel && values.length === 1;
  if (state.how === "columns") {
    table = h("div", { ...grid("per", meanCol ? "per2" : W.perClass), id: W.perId },
      [cap(W.item), ...values.map((v) => v.label), ...(meanCol ? [W.meaningLabel] : [])].map((t) => h("span", { class: "sthead", text: t })),
      state.perItem.flatMap((c, i) => [
        h("span", { class: "mono", text: c.item, title: meaning[c.item] || "" }),
        ...values.map((v) => select(c[v.role], v.none, (x) => { c[v.role] = x; }, { "aria-label": `${v.label} of ${c.item}`, "data-per": i, "data-role": v.role }, v.field)),
        ...(meanCol ? [h("span", { class: "small muted", "data-per-meaning": c.item, text: meaning[c.item] || "—" })] : []),
      ]));
  } else if (state.how === "one") {
    // The legacy form: one column, | between entries (NAME or NAME=amount).
    const mp = (s.mapped || {})[group.names] || {};
    state.oneColumn ??= (mp.columns || [])[0] || "";
    table = h("label", { class: "row small" }, "Column",
      select(state.oneColumn, "Choose a column", (x) => { state.oneColumn = x; }, { id: P + "-one-column", "aria-label": `${cap(W.items)} column` }));
  } else if (state.how === "pairs") {
    const setCount = (n) => {
      n = Math.max(1, Math.min(MAX_PAIRS, Math.round(num(n) || 1)));
      while (state.pairs.length < n) state.pairs.push({ description: "", amount: "" });
      state.pairs.length = n;
      redraw();
    };
    table = h("div", { class: "stack" },
      h("label", { class: "row small" }, "Number of pairs",
        h("input", { type: "text", inputMode: "numeric", class: "narrow", id: P + "-npairs", value: String(state.pairs.length), onchange: (e) => { if (!Number.isNaN(checkNumber(e.target))) setCount(e.target.value); } })),
      h("div", { ...grid("pairs", W.pairsClass), id: P + "-pairs" },
        ["Pair", cap(W.code) + " column", ...values.map((v) => v.label), "Policies"].map((t) => h("span", { class: "sthead", text: t })),
        state.pairs.flatMap((p, i) => [
          h("span", { text: String(i + 1) }),
          select(p.description, "Choose a column", (v) => { p.description = v; }, { "aria-label": `${cap(W.code)} column of pair ${i + 1}`, "data-pair": i, "data-role": "description" }, group.names),
          ...values.map((v) => select(p[v.role], v.role === amountRole ? "Choose a column" : v.none, (x) => { p[v.role] = x; }, { "aria-label": `${v.label} of pair ${i + 1}`, "data-pair": i, "data-role": v.role }, v.field)),
          h("span", { class: "num small", "data-filled": i, text: filledOf(row, p) }),
        ])));
  }

  // saveColumns writes the form shown: the lists' columns, the codes'
  // table, leave_out and ignore kept for pairs.
  const saveColumns = async () => {
    err.textContent = "";
    const lists = {};
    const [amount, ...others] = values;
    if (state.how === "pairs") {
      const ps = state.pairs, count = document.getElementById(P + "-npairs");
      if (count?.matches(".invalid")) { err.textContent = `“${count.value.trim()}” in Number of pairs is not a number.`; return; }
      if (ps.some((p) => !p.description || (amount && !p[amount.role]))) { err.textContent = `Choose a ${W.code} and an amount column for every pair.`; return; }
      lists[group.names] = ps.map((p) => p.description);
      if (amount) lists[amount.field] = ps.map((p) => p[amount.role]);
      for (const v of others) {
        const n = ps.filter((p) => p[v.role]).length;
        if (n && n < ps.length) { err.textContent = `Give a ${v.label.replace(/ column$/, "").toLowerCase()} column for every pair, or for none.`; return; }
        lists[v.field] = n ? ps.map((p) => p[v.role]) : null;
      }
    } else if (state.how === "columns") {
      const held = state.perItem.filter((c) => amount && c[amount.role]);
      if (!held.length) { err.textContent = `Choose the amount column of at least one ${W.item}.`; return; }
      lists[group.names] = held.map((c) => c.item);
      lists[amount.field] = held.map((c) => c[amount.role]);
      for (const v of others) {
        const n = held.filter((c) => c[v.role]).length;
        if (n && n < held.length) { err.textContent = `Give a ${v.label.replace(/ column$/, "").toLowerCase()} column for every ${W.item} with an amount, or for none.`; return; }
        lists[v.field] = n ? held.map((c) => c[v.role]) : null;
      }
    } else if (state.how === "one") {
      if (!state.oneColumn) { err.textContent = "Choose the column."; return; }
    } else return;
    await save((L) => {
      const old = L.fields[group.names] || {};
      const clean = (sp) => { for (const k of ["column", "position", "start", "length", "value", "value_list", "columns", "positions", "separator"]) delete sp[k]; return sp; };
      if (state.how === "one") {
        const sp = { column: state.oneColumn, separator: "|" };
        for (const k of ["values", "leave_out", "ignore"]) if (old[k] && Object.keys(old[k]).length) sp[k] = old[k];
        L.fields[group.names] = sp;
        for (const v of values) delete L.fields[v.field];
        return;
      }
      if (state.how === "pairs") {
        const sp = { columns: lists[group.names] };
        if (old.values && Object.keys(old.values).length) sp.values = old.values;
        if (old.leave_out && old.leave_out.length) sp.leave_out = old.leave_out;
        if (old.ignore && old.ignore.length) sp.ignore = old.ignore;
        L.fields[group.names] = sp;
      } else {
        L.fields[group.names] = { value_list: lists[group.names] };
      }
      // The value lists: their columns, each one's scale and blank kept.
      for (const v of values) {
        if (!lists[v.field]) { delete L.fields[v.field]; continue; }
        const sp = clean({ ...(L.fields[v.field] || {}) });
        delete sp.values; delete sp.leave_out; delete sp.ignore;
        L.fields[v.field] = { ...sp, columns: lists[v.field] };
      }
    });
  };

  // ---- which item each code is ------------------------------------------
  const without = (xs, v) => (xs || []).filter((x) => String(x).toLowerCase() !== v.toLowerCase());
  const pick = async (value, choice) => {
    await save((L) => {
      const sp = L.fields[group.names] || (L.fields[group.names] = {});
      const table = { ...(sp.values || {}) };
      // A first pick keeps the codes matched by their names: with a table,
      // a code not in it is no item's.
      if (!Object.keys(table).length) for (const d of row.codes || []) if (d.item && !d.left_out && !d.ignored) table[d.value] = d.item;
      let leave = without(sp.leave_out, value), ignore = without(sp.ignore, value);
      delete table[value];
      if (choice === "__leave") leave = [...leave, value];
      else if (choice === "__ignore") ignore = [...ignore, value];
      else if (choice) table[value] = choice;
      if (Object.keys(table).length) sp.values = table; else delete sp.values;
      if (leave.length) sp.leave_out = leave; else delete sp.leave_out;
      if (ignore.length) sp.ignore = ignore; else delete sp.ignore;
    });
  };
  const codes = row.form === "pairs" || (W.offerOne && row.form === "one" && (row.codes || []).length) ? h("div", { class: "stack", id: W.codesId || P + "-codes" },
    h("h4", { text: W.which }),
    (row.codes || []).length ? h("div", { class: "strattable cols4" },
      [cap(W.code), "Pairs", "Policies", cap(W.item)].map((t) => h("span", { class: "sthead", text: t })),
      row.codes.flatMap((d) => {
        const cur = d.left_out ? "__leave" : d.ignored ? "__ignore" : d.item || "";
        const sel = h("select", { "aria-label": `${cap(W.item)} of ${d.value}`, "data-desc": d.value, onchange: (e) => pick(d.value, e.target.value) },
          h("option", { value: "", selected: !cur, text: `Choose a ${W.item}` }),
          items.map((n) => h("option", { value: n, selected: cur === n, text: n })),
          d.item && !items.includes(d.item) ? h("option", { value: d.item, selected: true, text: d.item + " (not in the product)" }) : null,
          h("option", { value: "__leave", selected: cur === "__leave", text: `Leave these ${policies(d.policies)} out` }),
          group.ignorable ? h("option", { value: "__ignore", selected: cur === "__ignore", text: `Ignore this ${W.code}: keep the ${d.policies === 1 ? "policy" : "policies"}` }) : null);
        return [
          h("span", { class: "mono" + (d.pending ? " warn" : ""), text: d.value, "data-desc-row": d.value, "data-pending": d.pending ? "1" : "0" }),
          h("span", { class: "num", text: String(d.pairs) }),
          h("span", { class: "num", text: nf(d.policies) }),
          h("span", { class: "stack" }, h("span", { class: "row" }, sel, d.pending ? h("a", { href: "#", class: "small", "data-add-strategy": d.value, "data-add-item": d.value, onclick: (e) => { e.preventDefault(); if (addItem) addItem(); } }, "Add one on its page") : null),
            d.pending && d.suggest ? h("span", { class: "small muted", "data-suggest": d.value }, `Suggested: ${d.suggest}${d.why ? " (" + d.why + ")" : ""} `,
              button("Use it", () => pick(d.value, d.suggest), "small", { "data-use": d.value })) : null,
            d.item && meaning[d.item] ? h("span", { class: "small muted", "data-meaning": d.value, text: W.meaningLabel ? `${W.meaningLabel} ${meaning[d.item]}` : `Its ${(values[0] || { label: "value" }).label.replace(/ column$/, "").toLowerCase()} column: ${meaning[d.item]}` }) : null,
            d.left_out ? h("span", { class: "small muted", text: "Rejected rows: a run stops at them unless it skips bad records (Advanced on the projection's page)." }) : null,
            d.ignored ? h("span", { class: "small muted", text: `Its entries are dropped; the policies are kept.` }) : null),
        ];
      })) : h("p", { class: "muted small", text: `No ${W.codes} in the file.` })) : null;

  // ---- the checks -------------------------------------------------------
  const checks = [];
  const check = (cls, id, text) => checks.push(h("li", { class: cls, [W.checkAttr || "data-list-check"]: id, text }));
  if (row.total_rows) {
    const all = row.add_up === row.total_rows;
    check(all ? "ok" : "warn", "add_up", `The ${row.form === "pairs" ? "pairs" : "amounts"} add up to ${W.total || "the total"} on ${nf(row.add_up)} of ${policies(row.total_rows)}`);
  }
  if (row.twice) check("muted", "twice", `The same ${W.item} in two pairs on ${policies(row.twice)}: added together`);
  if (row.skipped) check("muted", "skipped", `${nf(row.skipped)} empty ${row.skipped === 1 ? "pair" : "pairs"} (no ${W.code}, no amount) skipped`);
  if (row.no_item) check("bad", "no_strategy", `${policies(row.no_item)} hold an amount in a pair with no ${W.code}: rejected`);
  if (row.ignored) check("muted", "ignored", `${nf(row.ignored)} ${row.ignored === 1 ? "entry" : "entries"} ignored: dropped, the policies kept`);
  for (const r of row.rejected || []) check("bad", "rejected", `Rejected, ${policies(r.count)}: ${r.text}`);
  if (row.left_out) check("muted", "left_out", `${policies(row.left_out)} left out (Leave these policies out)`);

  return h("div", { class: "stratbody", id: W.bodyId || P + "-body" },
    // "Nothing found from the headers" is said only while the layout reads
    // no form either: beside a mapping in place it would contradict it.
    det && (det.form || !row.form) ? h("p", { class: "help", id: P + "-detected", "data-detected": det.form || "none", text: det.text }) : null,
    W.defineText && addItem ? h("p", { class: "small" }, h("a", { href: "#", id: P + "-define", "data-define": group.names, onclick: (e) => { e.preventDefault(); addItem(); } }, W.defineText + " ›")) : null,
    h("h4", { text: W.how }),
    one,
    h("div", { class: "row", role: "radiogroup", "aria-label": W.how }, radio("columns", W.columnsLabel), radio("pairs", W.pairsLabel), W.offerOne ? radio("one", W.oneText) : null),
    table,
    table ? h("div", { class: "row" }, button("Save columns", saveColumns, "small primary", { id: P + "-save-columns" })) : null,
    err,
    codes,
    checks.length ? [h("h4", { text: "Checks" }), h("ul", { class: "plain small stratchecks" }, checks)] : null);
}

// filledOf is a pair's policies, from the summary when the layout reads
// that pair.
function filledOf(row, p) {
  const q = (row.pairs || []).find((x) => x.description === p.description && x.amount === p.amount);
  return q ? nf(q.filled) : "—";
}
