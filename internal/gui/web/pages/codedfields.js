// pages/codedfields.js: a coded in-force field's codes on the product page
// (SPEC_V0c). A coded field (one value per record from a fixed set: sex,
// smoker, premium mode, dividend option, annuity form, rider life sex ...)
// read from a column shows, on its Policy details row, whether every code
// the file holds is matched, and its source picker opens to the code
// table: each distinct code with its policies and a dropdown of the
// field's values in plain words (the catalogue's choice_words), a
// suggestion where the code reads as a value (marked "suggested"), the
// codes not matched in red, and a row for what a blank cell means. Saving
// writes the layout's values: (and blank:) for the field, the content step
// 4 of the layout wizard writes. The summary's codes (codedfields.go) say
// what the file holds and which codes are matched.

import { h } from "../ui.js";

const nf = (n) => Number(n).toLocaleString("en-US");
const policies = (n) => `${nf(n)} ${n === 1 ? "policy" : "policies"}`;

// isCoded reports whether a catalogue field is a coded field.
export const isCoded = (f) => f.kind === "text" && (f.choices || []).length > 0;

// wordsOf is a value of the field in plain words.
export const wordsOf = (f, v) => ((f.choice_words || {})[v]) || v;

// unmatchedText is the thing to confirm for a field's codes not matched.
export const unmatchedText = (f, cf) =>
  `${f.label}: ${cf.unmatched} ${cf.unmatched === 1 ? "code" : "codes"} not matched · ${policies(cf.unmatched_policies)}`;

// codeStatus is the row's check on its codes: every code matched, or the
// codes not matched (red), which opens the code table.
export function codeStatus(f, cf, open) {
  if (!cf) return null;
  if (cf.many) return h("span", { class: "warn", "data-codes": f.name, text: `${cf.column} has more than 50 different values: it cannot be a code field` });
  if (cf.unmatched) {
    const names = cf.codes.filter((c) => c.unmatched).map((c) => c.code);
    return h("a", { href: "#", class: "bad", "data-codes": f.name, "data-unmatched": String(cf.unmatched), onclick: (e) => { e.preventDefault(); open(); } },
      `${cf.unmatched} ${cf.unmatched === 1 ? "code" : "codes"} not matched: ${names.slice(0, 3).join(", ")}${names.length > 3 ? ", …" : ""}`);
  }
  const n = cf.codes.length;
  return h("span", { class: "ok", "data-codes": f.name, "data-unmatched": "0", text: `${n} ${n === 1 ? "code" : "codes"} matched` });
}

// codeTable({f, cf, codes, state, defaultText}) is the source picker's code
// table: cf the summary's codes for the column the format reads (null for
// another column, codes then that column's values as sniffed, with no
// counts); state holds the picks ({picks: {code: value}, blank}) across
// redraws. Each code: as written (red while not matched), its policies,
// the value it reads as, a suggestion selected and marked "suggested".
export function codeTable({ f, cf, codes, state, defaultText }) {
  state.picks ||= {};
  const rows = (cf ? cf.codes : (codes || []).map((code) => ({ code, policies: null, value: matchOf(f, code), unmatched: !matchOf(f, code) })));
  const body = rows.map((c) => {
    if (!(c.code in state.picks)) state.picks[c.code] = c.value || c.suggest || "";
    const cur = state.picks[c.code];
    const suggested = !c.value && c.suggest && cur === c.suggest;
    const open = c.unmatched && !cur;
    const sel = h("select", { "aria-label": `${f.label}: code ${c.code}`, "data-code": c.code, onchange: (e) => { state.picks[c.code] = e.target.value; state.changed = true; tr.classList.toggle("bad", c.unmatched && !e.target.value); tag.classList.toggle("off", !(e.target.value === c.suggest && !c.value)); } },
      h("option", { value: "", selected: !cur, text: "Choose a value" }),
      (f.choices || []).map((v) => h("option", { value: v, selected: cur === v, text: wordsOf(f, v) })));
    const tag = h("span", { class: "tag" + (suggested ? "" : " off"), "data-suggested": c.code, text: "suggested" });
    const tr = h("tr", { class: open || (c.unmatched && !cur) ? "bad" : "", "data-code-row": c.code, "data-unmatched": c.unmatched ? "1" : "0" },
      h("td", { class: "mono" + (c.unmatched ? " unmatched" : ""), text: c.code }),
      h("td", { class: "num small", text: c.policies == null ? "—" : nf(c.policies) }),
      h("td", { text: "→" }),
      h("td", {}, sel, " ", tag),
      h("td", { class: "small" + (c.unmatched ? " bad" : " muted"), text: c.unmatched ? "not matched" : "" }));
    return tr;
  });
  if (state.blank === undefined) state.blank = cf && cf.blank ? cf.blank : "";
  const blankSel = h("select", { "aria-label": `${f.label}: a blank cell`, "data-code-blank": f.name, onchange: (e) => { state.blank = e.target.value; state.changed = true; } },
    h("option", { value: "", selected: !state.blank, text: defaultText }),
    (f.choices || []).map((v) => h("option", { value: v, selected: state.blank === v, text: wordsOf(f, v) })));
  const blanks = cf ? cf.blanks : null;
  return h("div", { class: "stack small", id: "code-table", "data-code-table": f.name },
    h("span", { text: "Each code in the file" }),
    h("table", { class: "codes codetable" }, h("thead", {}, h("tr", {}, ["Code", "Policies", "", "Reads as", ""].map((t) => h("th", { class: "small muted", text: t })))),
      h("tbody", {}, body,
        h("tr", { "data-code-row": "" }, h("td", { class: "muted", text: "(blank)" }), h("td", { class: "num small", text: blanks == null ? "—" : nf(blanks) }), h("td", { text: "→" }), h("td", {}, blankSel), h("td", {})))),
    cf ? null : h("p", { class: "muted small", text: "Save to see the policies holding each code." }));
}

// matchOf is the value a code reads as with no code table, as far as the
// page can tell: the value it names (without regard to case).
function matchOf(f, code) {
  return (f.choices || []).find((v) => v.toLowerCase() === String(code).toLowerCase()) || "";
}

// codeSpec writes the picks into a field's spec: values: every code with a
// value (unless each reads as itself and the format had no table), blank:
// the blank row's value (none: the field's default).
export function codeSpec(sp, state) {
  const picks = Object.entries(state.picks || {}).filter(([, v]) => v);
  const identity = picks.every(([code, v]) => code === v);
  if (picks.length && (!identity || (sp.values && Object.keys(sp.values).length))) sp.values = Object.fromEntries(picks);
  else if (identity && !(sp.values && Object.keys(sp.values).length)) delete sp.values;
  if (state.blank) sp.blank = state.blank; else delete sp.blank;
  return sp;
}

// usedByLink is the row's link to the block that uses the field ("Used by
// Dividends ›"): use {label, open} the caller passes.
export const usedByLink = (f, use) => use ? h("a", { href: "#", class: "small", "data-used-by": f.name, onclick: (e) => { e.preventDefault(); use.open(); } }, `Used by ${use.label} ›`) : null;
