// num reads a typed number: null when blank (saved as no value, never 0),
// the number when the text is a finite number, NaN otherwise (the box is
// marked invalid and nothing is saved: checkNumber). It takes what the
// loaders do (yamlx.ParseFinite): digits, a point, an exponent; not the
// 0x10 or 0b1 that Number reads.
const DECIMAL = /^[+-]?(\d+\.?\d*|\.\d+)(e[+-]?\d+)?$/i;
export function num(text) {
  const s = String(text ?? "").trim();
  if (s === "") return null;
  const x = DECIMAL.test(s) ? Number(s) : NaN;
  return Number.isFinite(x) ? x : NaN;
}

// splitNumbers is a list of numbers typed or pasted as text, a text for each
// (num reads them), "" for a blank between two separators and for a blank
// line, which keeps its place (one at the end is dropped). A space, a new
// line, a semicolon, or a comma with a space or the line's end after it,
// separates; a comma with anything else after it is part of the number, so
// 1,000 is one text, which num refuses, and never 1 and 0. So is the hard
// space some spreadsheets write between thousands.
export function splitNumbers(text) {
  const s = String(text ?? "").replace(/\r/g, "").replace(/(?:[ \t\n;]|,(?=[ \t\n;,]|$))+$/g, "");
  const lines = s.replace(/(^|\n)[ \t]*(?=\n)/g, "$1\u0002").replace(/^[ \t]+/, "");
  return s === "" ? [] : lines.replace(/[ \t\n]*(?:;|,(?=[ \t\n]|$))[ \t\n]*/g, "\u0001").replace(/[ \t\n]+/g, "\u0001").split("\u0001").map((x) => (x === "\u0002" ? "" : x));
}

// splitByComma is a list of numbers where a space separates nothing (a
// rule's condition, a bucket's term band): only a comma with a space or the
// line's end after it, or a new line, does. 1 000 and 1 2 are one text each,
// which num refuses. Blanks as in splitNumbers.
export function splitByComma(text) {
  const s = String(text ?? "").replace(/\r/g, "").replace(/(?:[ \t\n]|,(?=[ \t\n,]|$))+$/g, "");
  return s === "" ? [] : s.split(/,(?=[ \t\n]|$)|\n/).map((x) => x.trim());
}

// howToType says how to type a text that is not a number as one, or as the
// values it may stand for ("": nothing to add). one: it is in a place for
// one value, so no way to type two is said; commas: the box is read by
// splitByComma.
export function howToType(text, { one = false, commas = false } = {}) {
  const t = String(text).trim();
  const how = one ? "" : commas ? "separate values with a comma and a space" : "separate values with a space, a new line or a comma and a space";
  const and = how && ", and " + how;
  // One comma between two whole numbers (10,15) is a decimal comma or two
  // values: both are said. (0,05 and 1,000 can only be one number.)
  const two = /^([+-]?(?:0|[1-9]\d*)),(0|[1-9]\d*)$/.exec(t);
  if (two) return `type ${two[2].length === 3 ? two[1] + two[2] : two[1] + "." + two[2]}` + (one ? "" : ` for one number, or ${two[1]}, ${two[2]} for two`);
  if (/^[+-]?[1-9]\d{0,2}([, \u00a0\u202f]\d{3})+(\.\d+)?$/.test(t)) return `type ${t.replace(/[^\d.+-]/g, "")}${and}`;
  if (/^[+-]?\d+,\d+$/.test(t)) return `type ${t.replace(",", ".")}${and}`;
  return /[,\s]/.test(t) ? how : "";
}

// listProblem says why texts of a list cannot be saved, naming the first
// that is not a number and what to type ("": every one reads). A blank is
// not its business unless the list has no meaning for one (noBlank).
// where(i): " in Share, row 2" (" in place 2 of the list"); one, commas as
// howToType's.
export function listProblem(texts, where = (i) => ` in place ${i + 1} of the list`, { noBlank = false, one = false, commas = false } = {}) {
  const gap = noBlank ? texts.findIndex((t) => String(t ?? "").trim() === "") : -1;
  const i = texts.findIndex((t) => typeof t !== "number" && Number.isNaN(num(t)));
  if (gap >= 0 && (i < 0 || gap < i)) return `Must be a number${where(gap)} — you typed a blank`;
  if (i < 0) return "";
  const t = String(texts[i]).trim(), how = howToType(t, { one, commas });
  return `Must be a number${where(i)} — you typed ${t}${how && ": " + how}`;
}

// visit counts the stays in a box: entering or leaving one, or a save,
// starts another. What a box held when a stay began is what text that is
// not a number puts back.
let visit = 0, undone = false;
export const newVisit = () => { visit++; };
// saving: a save, asked for with the caret still in a box (Ctrl-S): a box
// left blank that takes none shows what it keeps (showKept).
export const saving = () => {
  newVisit();
  const el = typeof document !== "undefined" && document.activeElement;
  if (el && el.matches("input, textarea")) el.dispatchEvent(new Event("keep"));
};
export const visitNow = () => visit;
if (typeof document !== "undefined") for (const e of ["focusin", "focusout"]) document.addEventListener(e, newVisit, true);
// undoing: the change being made is typing's undo, not an edit (form.js
// changed: a key inherited before the stay is inherited again).
export const undoing = () => undone;

// typing gives a number box's edits to put, a number (null: blank) at a
// time. Text that stops being a number puts back what the field held when
// the box was entered: the last number typed in an earlier stay (never this
// one's: "0.06" of "0.06x" may be only the way to the text), else undo's,
// what it held when drawn. The page never holds the number the text began
// with ("12" of "12x"), whatever is drawn or saved next.
// put.reset(): the field was set from elsewhere.
export function typing(put, undo) {
  let at = -1, moved = false, last, held = null;
  const edit = (x) => {
    if (at !== visit) { if (moved) held = { x: last }; moved = false; at = visit; }
    if (!Number.isNaN(x)) { moved = true; last = x; put(x); return; }
    if (!moved) return;
    moved = false;
    undone = true;
    try { if (held) put(held.x); else undo(); } finally { undone = false; }
  };
  edit.reset = () => { moved = false; held = null; };
  return edit;
}

// showKept: a box whose field takes no blank shows the value it keeps once
// left blank (text(): that value's; after(): what is drawn from it).
export function showKept(inp, text, after) {
  const show = () => { if (inp.value.trim() === "") { inp.value = text(); if (after) after(); } };
  inp.addEventListener("blur", show);
  inp.addEventListener("keep", show);
}

// heldBefore is typing's undo for a field holding value, set by set. A
// sensitivity's Value not typed yet (sens, the field's state) is the base's
// again: nothing is written.
export function heldBefore(value, set, sens) {
  const waiting = !!(sens && sens.state === "value" && sens.unset);
  return () => (waiting ? sens.unset() : set(value === "" ? null : value ?? null));
}

// wholeNumber keeps long decimal integers as text. Ordinary whole-number
// fields keep their existing numeric values when the digits fit safely.
export function wholeNumber(text, exact) {
  const s = text.trim();
  if (s === "") return null;
  if (/^[+-]?\d+$/.test(s) && (exact || !Number.isSafeInteger(Number(s)))) return s;
  const x = num(s);
  return !Number.isNaN(x) && (exact || Number.isInteger(x) && !Number.isSafeInteger(x)) ? s : x;
}

export const decimalText = (x) => (x === null || x === undefined || x === "" || !Number.isFinite(Number(x)) ? "" : String(+Number(x).toPrecision(12)));
