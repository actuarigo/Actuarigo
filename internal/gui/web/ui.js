// ui.js: the page's building blocks: h() makes elements, store() holds
// state with subscribers, mount() redraws a subtree, and field() returns the
// widget for a schema field's kind. No virtual DOM: a page redraws the part
// it owns when its state changes.

import { api } from "./api.js";
import { sourceField, shortUnit, blankShort, sourceMenu, SOURCE_MENU, sensSwitch } from "./kit.js";

// baseRaw is what the base has for a field on a sensitivity's page: one
// product's value (s.baseValue, a varying field's one rule's), every
// product's when they agree (s.ownValue), else the default (dflt);
// undefined when the products differ.
function baseRaw(s, value, dflt) {
  const one = (v) => (Array.isArray(v) && v.length === 1 && v[0] && typeof v[0] === "object" && "value" in v[0] ? v[0].value : v);
  if (s.every) return s.ownValue !== undefined ? one(s.ownValue) : s.base === (s.ownWord || "each product's own") ? undefined : dflt;
  const b = s.baseValue !== undefined ? one(s.baseValue) : one(value);
  return b === null || b === undefined ? dflt : b;
}
// baseLabel is a pick's or choice's Base words: the label of the base's
// option (P10: never the engine's value, "gpt"), else the state's words.
function baseLabel(s, options, value, dflt) {
  const b = baseRaw(s, value, dflt);
  const o = b === undefined || b === null ? null : (options || []).find((x) => String(typeof x === "object" ? x.value : x) === String(b));
  const byWord = (options || []).find((x) => typeof x === "object" && String(x.value) === String(s.base));
  return (o && (o.label || String(o.value || o))) || (byWord && byWord.label) || s.base || "none";
}

// h(tag, attrs, ...children): attrs set classes (class), text (text),
// listeners (onclick, oninput, ...), aria-/data- attributes and properties.
export function h(tag, attrs, ...children) {
  const el = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs || {})) {
    if (v === undefined || v === null || v === false) continue;
    if (k === "class") el.className = v;
    else if (k === "text") el.textContent = v;
    else if (k.startsWith("on")) el.addEventListener(k.slice(2), v);
    else if (k.startsWith("aria-") || k.startsWith("data-") || k === "for" || k === "role") el.setAttribute(k, v);
    else el[k] = v;
  }
  append(el, children);
  return el;
}

function append(el, children) {
  for (const c of children.flat(Infinity)) {
    if (c === null || c === undefined || c === false) continue;
    el.append(c instanceof Node ? c : document.createTextNode(String(c)));
  }
}

// fill(el, ...children): el's children replaced, nulls and arrays allowed.
export function fill(el, ...children) {
  el.replaceChildren();
  append(el, children);
  return el;
}

// mount(el, render): draws render() into el and returns a function that
// redraws it.
export function mount(el, render) {
  const redraw = () => {
    const out = render();
    el.replaceChildren();
    append(el, [out]);
  };
  redraw();
  return redraw;
}

export const button = (label, onclick, cls, attrs) => h("button", { type: "button", class: cls, onclick, ...attrs }, label);

// openModals are the questions modal() is asking now, each its close.
const openModals = new Set();

// closeModals closes every question still open, as Cancel: the page
// that asked it is gone (shell.js route), so its answer has nothing left
// to change (walk finding 148: Base answered on a page drawn again).
export const closeModals = () => { for (const close of [...openModals]) close(undefined); };

// modal({title, body, actions, wide}): a dialog; resolves to the value of
// the action chosen (undefined when closed).
export function modal({ title, body, actions, wide }) {
  return new Promise((resolve) => {
    const dlg = h("dialog", { class: wide ? "wide" : "", "aria-label": title });
    const close = (v) => { openModals.delete(close); dlg.close(); dlg.remove(); resolve(v); };
    openModals.add(close);
    dlg.append(
      h("div", { class: "dhead" }, h("h2", { text: title }), button("✕", () => close(undefined), "x", { "aria-label": "Close" })),
      h("div", { class: "dbody" }, body),
      h("div", { class: "dfoot" }, (actions || [{ label: "Close" }]).map((a) =>
        button(a.label, async () => { if (a.run && (await a.run()) === false) return; close(a.value); }, a.primary ? "primary" : ""))),
    );
    dlg.addEventListener("cancel", (e) => { e.preventDefault(); close(undefined); });
    document.body.append(dlg);
    dlg.showModal();
  });
}

// askText({title, label, initial}): one line of text asked in the dialog
// (modal): a text box holding initial, Cancel and OK; Enter is OK, Escape
// Cancel. Resolves to the text as typed, or null when canceled. The
// page's own question in place of the browser's prompt box, which a
// desktop window does not show.
export async function askText({ title, label, initial = "" }) {
  const input = h("input", { type: "text", value: initial, "aria-label": label, "data-ask-text": "",
    onkeydown: (e) => { if (e.key === "Enter") { e.preventDefault(); input.closest("dialog")?.querySelector(".dfoot .primary")?.click(); } } });
  const asked = modal({ title, body: h("label", { class: "field" }, h("span", { class: "label", text: label }), input),
    actions: [{ label: "Cancel" }, { label: "OK", primary: true, value: true }] });
  input.focus();
  input.select();
  return (await asked) ? input.value : null;
}

// editText(path, kind): the file's text in a dialog; Save text writes it
// and loads it as kind (POST /api/file). Resolves to the save's answer
// ({ok, errors}), or undefined when canceled.
export async function editText(path, kind) {
  const r = await api.file(path).catch(() => null);
  if (!r || typeof r.content !== "string") return undefined;
  const ta = h("textarea", { value: r.content, spellcheck: false, rows: 30, "aria-label": "File text" });
  const ok = await modal({ title: basename(path), wide: true, body: ta, actions: [{ label: "Cancel" }, { label: "Save text", primary: true, value: true }] });
  if (!ok) return undefined;
  return api.saveFile(path, ta.value, kind);
}

// snake(s): s in lower snake case, as a file or attribute name (a leading
// digit gets c_).
export const snake = (s) => String(s).trim().toLowerCase().replace(/[^a-z0-9]+/g, "_").replace(/^_+|_+$/g, "").replace(/^([0-9])/, "c_$1");

// declareAttribute(ctx, column): a dialog that declares a column of a
// line's in-force file as an attribute in its layout, without the layout
// wizard (POST /api/layouts/attribute). ctx is the line's in-force summary
// (api.summary: layout, line, unused, used_by); the dialog offers the
// columns no field or attribute reads, column first when given, named in
// snake case. Resolves to the new attribute's name, or undefined when
// canceled; the layout's summaries are then read afresh (api.summary).
// opts: the attribute's kind ("number"), copy (the layout copied for the
// line first, askSharedFormat's answer) and error, why the name the page
// chose was refused (shown at once). With opts.copy the dialog does not say
// which other lines read the format: they keep it as it is.
export async function declareAttribute(ctx, column, opts = {}) {
  const cols = ctx.unused || [];
  if (!cols.length) {
    await modal({ title: "Use a column", body: h("p", { text: "Every column of the file is read already." }) });
    return undefined;
  }
  const pick = h("select", { "aria-label": "Column", "data-declare-column": "" }, cols.map((c) => h("option", { value: c, text: c, selected: c === column })));
  const nameOf = (c) => snake(c) || "attr_" + (cols.indexOf(c) + 1);
  const name = h("input", { type: "text", class: "mono", value: nameOf(pick.value), "aria-label": "Attribute name", "data-declare-name": "" });
  let named = false;
  name.addEventListener("input", () => { named = true; });
  pick.addEventListener("change", () => { if (!named) name.value = nameOf(pick.value); });
  const err = h("div", { class: "errtext", role: "alert", text: opts.error || "" });
  const others = opts.copy ? [] : (ctx.used_by || []).filter((l) => l !== ctx.line);
  let out;
  const ok = await modal({
    title: "Use a column",
    body: [
      h("p", { class: "muted small", text: "The column becomes an attribute of the file format: assumptions can then vary by it." }),
      h("label", { class: "row small" }, h("span", { text: "Column" }), pick),
      h("label", { class: "row small" }, h("span", { text: "Name" }), name),
      others.length ? h("p", { class: "muted small", "data-declare-also": "", text: "Also used by: " + others.join(", ") + " (they read the same file format)." }) : null,
      err,
    ],
    actions: [{ label: "Cancel" }, { label: "Use it", primary: true, value: true, run: async () => {
      try {
        const { shell } = await import("./shell.js");
        const request = { layout: ctx.layout, column: pick.value, name: name.value.trim(), line: ctx.line, kind: opts.kind || "", copy: !!opts.copy };
        out = await shell.queueSave(() => api.declareAttribute(request));
        return true;
      } catch (e) {
        err.textContent = e.message;
        return false;
      }
    } }],
  });
  return ok && out ? out.name : undefined;
}

// askSharedFormat asks, before a change to a file format other lines
// (others) read, whether to change it for every product or copy it for
// this one: "all", "copy", or undefined when canceled. With no other line
// it answers "all" without asking.
export async function askSharedFormat(others) {
  if (!others.length) return "all";
  return modal({ title: "Change the file format?", body: h("p", { id: "shared-format", text: `Also used by ${others.join(", ")}.` }),
    actions: [{ label: "Cancel" }, { label: "Copy it for this product only", value: "copy" }, { label: "Change it for every product", primary: true, value: "all" }] });
}

export function toast(msg, kind) {
  let box = document.querySelector(".toasts");
  if (!box) document.body.append((box = h("div", { class: "toasts", role: "status" })));
  const t = h("div", { class: "toast " + (kind || ""), text: msg });
  box.append(t);
  setTimeout(() => t.remove(), kind === "bad" ? 7000 : 3500);
}

// ---- field widgets ----------------------------------------------------

const isAbs = (p) => p.startsWith("/") || /^[A-Za-z]:[\\/]/.test(p) || p.startsWith("\\\\");
export const dirname = (p) => p.slice(0, Math.max(p.lastIndexOf("/"), p.lastIndexOf("\\"))) || "/";
export const basename = (p) => p.slice(Math.max(p.lastIndexOf("/"), p.lastIndexOf("\\")) + 1);
export const resolvePath = (base, p) => (!p || isAbs(p) || !base ? p : base.replace(/[\\/]$/, "") + "/" + p);

// clone is a deep copy of a JSON value (undefined and null pass through).
export const clone = (v) => (v === undefined || v === null ? v : JSON.parse(JSON.stringify(v)));
// isVarying reports whether a field is a varies-by field (its value a rule
// list); a strategy list's items vary, the list itself does not.
export const isVarying = (f) => /^v_/.test(f.kind) && f.kind !== "v_item_list";
// money is an amount rounded to whole units, with thousands separators.
export const money = (x) => Math.round(x || 0).toLocaleString();

// whenText is a moment (an ISO time, UTC or not) in the reader's locale and
// time zone, in words ("7 Nov 2026, 14:05"); "" when it is not a time.
// Include seconds when distinguishing times within a minute.
export const whenText = (iso, seconds = false) => {
  const d = new Date(iso);
  return !iso || isNaN(d) || d.getFullYear() < 1900 ? "" : d.toLocaleString(undefined, { dateStyle: "medium", timeStyle: seconds ? "medium" : "short" });
};
// bigMoney is an amount in short: $124.6M, $57.6K, $950.
export function bigMoney(x) {
  const v = Number(x) || 0, a = Math.abs(v);
  const sh = (d, u) => "$" + (v / d).toLocaleString("en-US", { minimumFractionDigits: 1, maximumFractionDigits: 1 }) + u;
  if (a >= 1e9) return sh(1e9, "B");
  if (a >= 1e6) return sh(1e6, "M");
  if (a >= 1e4) return sh(1e3, "K");
  return "$" + Math.round(v).toLocaleString("en-US");
}

// num reads a typed number: null when blank (saved as no value, never 0),
// the number when the text is a finite number, NaN otherwise (the box is
// marked invalid and nothing is saved: checkNumber).
export function num(text) {
  const s = String(text ?? "").trim();
  if (s === "") return null;
  const x = Number(s);
  return Number.isFinite(x) ? x : NaN;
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

// integerDigits returns a BigInt for an integer used in browser arithmetic.
export function integerDigits(value) {
  const text = String(value ?? "").trim();
  if (!text) return null;
  try { return BigInt(text); } catch { /* try decimal or scientific notation */ }
  const m = /^([+-]?)([0-9]*)(?:\.([0-9]*))?(?:[eE]([+-]?[0-9]+))?$/.exec(text);
  if (!m) return null;
  const digits = m[2] + (m[3] || "");
  if (!digits) return null;
  const exponent = Number(m[4] || 0) - (m[3] || "").length;
  if (/^0+$/.test(digits)) return 0n;
  if (exponent > 19 || exponent < -digits.length) return null;
  const end = digits.length + exponent;
  if (exponent < 0 && !/^0*$/.test(digits.slice(end))) return null;
  return BigInt((m[1] || "") + (exponent < 0 ? digits.slice(0, end) : digits + "0".repeat(exponent)));
}

// integerPageValue uses an ordinary number while a browser can hold it
// exactly, and decimal text otherwise. BigInt itself cannot go through JSON.
export function integerPageValue(n) {
  if (n === null) return null;
  const x = Number(n);
  return Number.isSafeInteger(x) ? x : n.toString();
}

const wholeNumberField = (def) => def.kind === "integer" || def.exact_integer;

// pctText shows a share as a percentage, to at most 4 decimal places with
// trailing zeros dropped: 0.0833333 is "8.3333%", 0.07 "7%" (sign false:
// "8.3333", for a box with % beside it). Blank for no number. Only the text
// is rounded: values are kept and saved at full precision.
export function pctText(x, sign = true) {
  if (x === null || x === undefined || x === "" || !Number.isFinite(Number(x))) return "";
  // The one percentage formatter, as Go's shareWord (the read-backs): to
  // four decimals, no zeros added, a minus sign in words; the box echo
  // (sign false) keeps the ASCII minus it is typed with.
  const p = Math.round(Number(x) * 1e6) / 1e4;
  const t = String(p === 0 ? 0 : p);
  return sign ? t.replace("-", "−") + "%" : t;
}

// decimalText is a number as a rate box shows it: the decimal itself, to
// 12 significant digits (0.1 is "0.1", never "10").
// tenorWords is a tenor of the interest rate scenarios, as the file names
// its column ("1y", "3m"), in words: "1 year", "3 months". A column name
// that is not a whole number of months or years is shown as it is. Every
// tenor dropdown shows it (OB2); the value saved is still the column name.
export const tenorWords = (t) => {
  const m = /^([1-9][0-9]*)([ym])$/.exec(String(t ?? "").trim());
  return m ? `${m[1]} ${m[2] === "y" ? "year" : "month"}${m[1] === "1" ? "" : "s"}` : String(t ?? "");
};

export const decimalText = (x) => (x === null || x === undefined || x === "" || !Number.isFinite(Number(x)) ? "" : String(+Number(x).toPrecision(12)));

// per1000Text is an annual rate per 1,000 lives, an addition to mortality's
// echo: 0.0005 is "0.5 per 1,000 per year".
export const per1000Text = (x) => `${+(Number(x) * 1000).toFixed(6)} per 1,000 per year`;

// rateEcho fits a rate or share box (inp, the user typing decimals: 0.1 is
// 10%) with its muted percent beside it ("= 10%", pctText) and, for a
// share (opt.share), the hint a value above 1 gets ("1.5 is 150%: did you
// mean 0.015?", with a one-click fix that types the decimal into the box,
// firing its input event). Rates above 1 are legal: nothing is blocked.
// opt.per1000: the echo reads per 1,000 per year (per1000Text), not a
// percent.
// Returns {echo, hint, update}; update() redraws both from the box's text
// (called on every input; call it after setting inp.value yourself).
export function rateEcho(inp, opt = {}) {
  const echo = h("span", { class: "pct-echo", "data-pct-echo": "" });
  const hint = h("span", { class: "rate-hint hidden", role: "note", "data-rate-hint": "" });
  const update = () => {
    const x = num(inp.value);
    const ok = x !== null && !Number.isNaN(x);
    echo.textContent = !ok ? "" : opt.per1000 ? "= " + per1000Text(x) : "= " + pctText(x);
    if (opt.share && ok && x > 1) {
      const fix = decimalText(x / 100);
      fill(hint, `${decimalText(x)} is ${pctText(x)}: did you mean ${fix}? `,
        button("Use " + fix, () => { inp.value = fix; inp.dispatchEvent(new Event("input")); inp.dispatchEvent(new Event("change")); }, "link small", { "data-rate-fix": "" }));
      hint.classList.remove("hidden");
    } else {
      hint.replaceChildren();
      hint.classList.add("hidden");
    }
  };
  inp.addEventListener("input", update);
  update();
  return { echo, hint, update };
}

// rateBox is a rate or share typed as a decimal (0.1 is 10%), with its
// percent echo and hint (rateEcho): onValue(x) on every input, x the number
// or null when blank; text that is not a number marks the box (checkNumber)
// and is not written. opt: share (the hint above 1), key (data-key),
// placeholder, class (the input's), unit (a muted word after the echo).
// The element returned holds the input; its setValue(x) shows a value
// written elsewhere (the other box of the same rate), without onValue.
export function rateBox(label, value, onValue, opt = {}) {
  const inp = h("input", { type: "text", class: "inp rate" + (opt.class ? " " + opt.class : ""), inputMode: "decimal", value: decimalText(value), "aria-label": label,
    placeholder: opt.placeholder || "", "data-key": opt.key || null, "data-rate": "",
    oninput: () => { const x = checkNumber(inp); if (!Number.isNaN(x)) onValue(x); } });
  const r = rateEcho(inp, opt);
  const box = h("span", { class: "ratebox" }, inp, r.echo, opt.unit ? h("span", { class: "unit", text: opt.unit }) : null, r.hint);
  box.input = inp;
  box.setValue = (x) => { inp.value = decimalText(x); r.update(); };
  return box;
}

// pctValue reads a typed percentage back as a share ("7" or "7%" is 0.07):
// null when blank, NaN when not a number, as num.
export function pctValue(text) {
  const x = num(String(text ?? "").trim().replace(/%$/, ""));
  return x === null || Number.isNaN(x) ? x : +(x / 100).toPrecision(15);
}

// checkNumber marks a number box invalid while its text is not a number
// (read: num, or pctValue for a percentage), with the message in msg when
// given; it returns what read gives, so a caller saves only a number or
// null.
export function checkNumber(inp, read = num, msg) {
  const x = read(inp.value);
  const bad = Number.isNaN(x);
  inp.classList.toggle("invalid", bad);
  if (bad) inp.setAttribute("aria-invalid", "true");
  else inp.removeAttribute("aria-invalid");
  inp.title = bad ? NOT_A_NUMBER : "";
  if (msg) msg.textContent = bad ? NOT_A_NUMBER : "";
  return x;
}
const NOT_A_NUMBER = "Not a number: this value is not saved.";

// TOLERANCE is the rounding each "shares add up to 100%" check allows,
// the engine's for the same input: mirrors names the Go file and constant,
// and TestToleranceTableMatchesEngine keeps the two equal. The new-sales
// cells table has none: the engine takes any positive weights.
export const TOLERANCE = {
  seasonality: { value: 1e-9, mirrors: "internal/runner/newbusiness.go seasonalityTolerance" },
  planSplits: { value: 1e-9, mirrors: "internal/runner/planmix.go splitTolerance" },
  strategyWeights: { value: 1e-9, mirrors: "assets/strategy.go weightTolerance" },
};

// sumsTo reports whether values (shares) add up to total within tolerance
// (a TOLERANCE entry's value); a value that is not a number fails it.
export function sumsTo(values, total, tolerance) {
  let sum = 0;
  for (const v of values) {
    const x = typeof v === "number" ? v : num(v);
    if (x === null || !Number.isFinite(x)) return false;
    sum += x;
  }
  return Math.abs(sum - total) <= tolerance;
}

// lastDir is the folder the picker last listed: it opens there next time
// (within the session) unless the field already has a file.
let lastDir = "";

// pickFile({start, mode, title}): the file browser; resolves to an absolute
// path, or undefined. start is the field's file (its folder opens, the file
// picked) or a folder to open when the picker has not been used yet. Above
// the list: the shortcuts (the model folder, Home, Desktop, Documents,
// Downloads, the drives on Windows) and a box for a typed or pasted path
// (~ is home; a folder opens, a file opens its folder and is picked). A
// folder that cannot be listed says so inside the dialog and the list stays
// where it was. Keyboard: every row answers Enter (a folder opens, a file
// is chosen), the arrows move between rows, Backspace goes up. In the
// desktop window the system's own Open dialog answers instead, opened at
// the same place (DW4: api.pick); the page's browser is for a browser tab
// and for a window whose dialog fails.
//
// With name (a file to write, XL2a's Export to Excel…): a folder is picked
// (mode dir) with a File name box under the list filled with name, the
// primary button labeled action; it resolves to {dir, name}, or undefined.
// The desktop window's own folder dialog is followed by the name, asked.
export async function pickFile({ start, mode, title, name, action }) {
  mode = name !== undefined ? "dir" : mode || "file";
  // A field's file opens its folder with it picked; else the last folder.
  const hasFile = mode !== "dir" && start && !/[\\/]$/.test(start) && /\.[^.\\/]+$/.test(basename(start));
  const first = hasFile || !lastDir ? start || "" : lastDir;
  try {
    const r = await api.pick(title || "Choose a file", mode, first);
    if (r && r.native) {
      if (!r.path) return undefined;
      lastDir = mode === "dir" ? r.path : dirname(r.path);
      if (name === undefined) return r.path;
      const n = await askText({ title: title || "File name", label: "File name", initial: name });
      return n === null ? undefined : { dir: r.path, name: n };
    }
  } catch (e) { /* the page's own browser, below */ }
  let chosen, cur = null;
  const where = h("code", { class: "small muted" });
  const err = h("div", { class: "werr small pick-error hidden", role: "alert" });
  const places = h("div", { class: "row places", role: "group", "aria-label": "Places" });
  const list = h("div", { class: "browser", role: "listbox", "aria-label": "Files" });
  const goBox = h("input", { type: "text", class: "mono grow", placeholder: "Go to a folder or file", "aria-label": "Go to a folder or file", spellcheck: false,
    onkeydown: (e) => { if (e.key === "Enter") { e.preventDefault(); e.stopPropagation(); goTo(); } } });
  const say = (e, dir) => {
    const name = basename(String(dir || "").replace(/[\\/]+$/, "")) || dir;
    err.textContent = e.permission
      ? `Actuarigo is not allowed to open ${name}. On a Mac, allow it under System Settings › Privacy & Security › Files and Folders (or Full Disk Access), then try again.`
      : e.message;
    err.classList.remove("hidden");
  };
  const rows = () => [...list.querySelectorAll(".entry")];
  const pick = (r, e) => {
    chosen = r.dir + r.sep + e.name;
    rows().forEach((x) => x.classList.toggle("sel", x.dataset.name === e.name && !x.classList.contains("up")));
  };
  const up = () => cur && cur.parent && load(cur.parent, { focus: true });
  const load = async (dir, { focus, exact } = {}) => {
    let r;
    try {
      r = await api.browse(dir, mode, true, exact);
    } catch (e) {
      say(e, dir);
      return false;
    }
    err.classList.add("hidden");
    cur = r;
    lastDir = r.dir;
    where.textContent = r.dir;
    if (!places.childNodes.length) fill(places, (r.places || []).map((p) => button(p.label, () => load(p.path, { focus: true }), "small", { title: p.path, "data-place": p.label })));
    const row = (cls, label, attrs) => h("div", { class: "entry " + cls, tabIndex: 0, role: "option", ...attrs }, label);
    fill(list,
      r.parent ? row("dir up", "↑ Up to " + r.parent_name, { onclick: up, onkeydown: (e) => { if (e.key === "Enter") { e.preventDefault(); up(); } } }) : null,
      (r.entries || []).map((e) => row(e.dir ? "dir" : "", e.name, { "data-name": e.name,
        onclick: () => (e.dir ? load(r.dir + r.sep + e.name, { focus: true }) : pick(r, e)),
        ondblclick: () => { if (!e.dir) { pick(r, e); dlgDone(); } },
        onkeydown: (k) => {
          if (k.key !== "Enter") return;
          k.preventDefault();
          if (e.dir) load(r.dir + r.sep + e.name, { focus: true });
          else { pick(r, e); dlgDone(); }
        } })));
    chosen = mode === "dir" ? r.dir : undefined;
    if (r.file && mode !== "dir") {
      const e = (r.entries || []).find((x) => x.name === r.file);
      if (e) { pick(r, e); rows().find((x) => x.dataset.name === r.file)?.scrollIntoView({ block: "nearest" }); }
    }
    if (focus) (rows().find((x) => x.classList.contains("sel")) || rows()[0])?.focus();
    return true;
  };
  const goTo = async () => {
    const p = goBox.value.trim();
    if (p && (await load(p, { exact: true, focus: true }))) goBox.value = "";
  };
  list.addEventListener("keydown", (e) => {
    const all = rows(), i = all.indexOf(document.activeElement);
    if (e.key === "Backspace") { e.preventDefault(); up(); }
    else if (e.key === "ArrowDown" && i < all.length - 1) { e.preventDefault(); all[i + 1].focus(); }
    else if (e.key === "ArrowUp" && i > 0) { e.preventDefault(); all[i - 1].focus(); }
  });
  let dlgDone = () => {};
  const nameBox = name === undefined ? null : h("input", { type: "text", class: "mono grow", value: name, "aria-label": "File name", "data-pick-name": "", spellcheck: false,
    onkeydown: (e) => { if (e.key === "Enter") { e.preventDefault(); e.stopPropagation(); dlgDone(); } } });
  const p = modal({ title: title || "Choose a file", wide: true, body: [places, h("div", { class: "row" }, goBox, button("Go", goTo, "small")), where, err, list,
    nameBox ? h("label", { class: "row pick-name" }, h("span", { text: "File name" }), nameBox) : null],
    actions: [{ label: "Cancel" }, { label: action || "Choose", primary: true, value: "ok" }] });
  dlgDone = () => document.querySelector("dialog .dfoot .primary")?.click();
  if (!(await load(first, { focus: true })) && first) await load("", { focus: true });
  if (nameBox) { nameBox.focus(); nameBox.setSelectionRange(0, Math.max(0, name.lastIndexOf(".")) || name.length); }
  if ((await p) !== "ok") return undefined;
  return nameBox ? { dir: chosen, name: nameBox.value } : chosen;
}

// numberInput is a number box. A rate or share (def.rate, from its unit
// in schema.go) is typed as a decimal, with its percent echo beside it
// and, for a share (def.share), the hint above 1 (rateEcho).
// Its gray text is def.placeholder, else the field's default.
function numberInput(def, value, onChange) {
  const muted = def.role === "scale" || def.role === "additive";
  const inp = h("input", { type: "text", inputMode: "decimal", value: value ?? "", "aria-label": def.name, placeholder: def.placeholder ?? (def.default != null && typeof def.default !== "object" ? String(def.default) : ""),
    "data-rate": def.rate ? "" : null,
    oninput: () => {
      wrap.classList.remove("muted-value");
      const x = checkNumber(inp, wholeNumberField(def) ? (t) => wholeNumber(t, def.exact_integer) : num, msg);
      if (!Number.isNaN(x)) onChange(x);
    } });
  const neutral = (def.role === "scale" && Number(value) === 1) || (def.role === "additive" && Number(value) === 0);
  const msg = h("span", { class: "errtext" });
  const r = def.rate || def.per_1000 ? rateEcho(inp, { share: def.share, per1000: def.per_1000 }) : null;
  // def.after ends the box's sentence (a layout's: "of the account value
  // per year, free of the charge"), in place of its unit.
  const tail = def.after ? h("span", { class: "after", "data-after": "", text: def.after }) : def.unit ? h("span", { class: "unit", text: def.unit }) : null;
  const wrap = h("div", { class: "num-input" + (def.after ? " sentence" : "") + (muted && neutral ? " muted-value" : "") }, def.prefix ? h("span", { class: "opsym", text: def.prefix }) : null, inp, r ? r.echo : null, tail, msg, r ? r.hint : null);
  return wrap;
}

// numberField is a number on a kit page: the source field, Value only
// (a Varying field's in-force source is varies.js'), its unit in the unit
// tab. A text that is not a number, or a share outside 0 to 1, is its
// error, said under the row's label: "Must be between 0 and 1 — you typed
// 1.30".
function numberField(def, value, onChange, ctx) {
  let el;
  const say = (msg) => {
    el.classList.toggle("err", !!msg);
    // The nearest row: a kit row (.row) or a form field (.field), never a
    // group around several rows (12-09 #23), and its own label.
    const row = el.closest(".row, .field");
    const host = row ? row.querySelector(":scope > .lbl") || row : el.parentNode;
    if (!host) return;
    let m = host.querySelector(":scope > .errtext[data-num-err]");
    if (!msg) { if (m) m.remove(); return; }
    if (!m) host.append((m = h("div", { class: "errtext", "data-num-err": "" })));
    m.textContent = msg;
  };
  const opts = ctx.source || {};
  const shown = wholeNumberField(def) ? String(value) : decimalText(value) || String(value);
  el = sourceField({ name: def.name, value: value === null || value === undefined ? "" : shown, unit: shortUnit(def),
    blankMeaning: def.blank, placeholder: def.placeholder ?? (def.default != null && typeof def.default !== "object" ? String(def.default) : ""),
    sources: opts.sources, columns: opts.columns, more: opts.more, inherited: !!ctx.inherited, disabled: !!def.disabled,
    onSource: opts.onSource, sensitivity: ctx.sensitivity || null,
    onValue: (t) => {
      const x = wholeNumberField(def) ? wholeNumber(t, def.exact_integer) : num(t);
      if (Number.isNaN(x)) return say(`Must be a number — you typed ${t.trim()}`);
      if (x !== null && def.share && (x < 0 || x > 1)) say(`Must be between 0 and 1 — you typed ${t.trim()}`);
      else say("");
      onChange(x);
    } });
  if (el.input && def.rate) el.input.dataset.rate = "";
  return el;
}

// tableField is a table file on a kit page (a v_path): the source field
// on Table, the file named #name (its path the title, typed in place on
// focus), picked from the tab's menu (the tables beside the current one,
// or Browse…) or typed (#name: name.csv beside the current one). With a
// page of its own (ctx.tableHref) a chevron leads to it, and the row's
// small line is the table's shape ("sex × smoker × age · 2 × 2 × 81"), or
// its error under the label when the file can't be read.
export const tableName = (p) => (p ? "#" + basename(String(p)).replace(/\.csv$/i, "") : "");

// tableChoices are a table source's menu items: Table… (TB2b, D3), the
// table browser (kit.js tableBrowser, CL4b: this folder, the model and
// the library, from cur's folder, dir the file's), New table… and Choose
// a file… ("browse"; picked with browseTable); its pick reads as a table
// entry's ("table:<file>", or the file itself with tablesAsIs). o.noNew: no New table… (a rule's own
// table, whose page cannot write the rule); o.own: the input keeps its
// table in its own key (a file listed cannot be used, no Browse…).
export async function tableChoices(dir, cur, o = {}) {
  return [{ label: SOURCE_MENU.table, value: "drawer", drawer: { dir, cur: cur || "", noNew: !!o.noNew, rule: !!o.noNew, own: !!o.own, relative: !!o.relative, shape: o.shape || "" }, now: cur ? basename(String(cur)) : "" }];
}

// browseTable asks for a table file from the file picker (null when none).
export const browseTable = (dir, cur, title) => pickFile({ start: resolvePath(dir, cur) || dir, title });

// fileSource is a table source field on Table (tableField's): ctx may
// also give named (#name without a page of its own), toValue() ("Value"
// first in the tab's menu: the source becomes a typed value) and more
// ([{label, run(anchor)}] after a rule: Varies by…). std, when given, is
// the standard field's menu (tableField): {items(cur), pick(v, anchor)},
// pick true when it took the item.
function fileSource(def, value, onChange, ctx, std) {
  const dir = ctx.dir || "";
  let cur = value ?? "";
  // Named #name only with a page of its own (COI and charges) or when
  // asked (ctx.named); elsewhere the path as written.
  const named = !!ctx.tableHref || !!ctx.named;
  const shown = (p) => (named ? tableName(p) : p);
  const set = (p) => { cur = p; if (el.input) { el.input.value = shown(p); el.input.title = p; } onChange(p); look(); };
  const browse = async () => {
    const p = await browseTable(dir, cur, def.name);
    if (p) set(p);
  };
  const more = ctx.more || [];
  // The coverage check of a table on a line's records (TB2a, D12: the
  // amber field), a standard table's included (TB5).
  const coverage = ctx.line && def.key && cur && !isFlatRate(cur) ? { line: ctx.line, key: def.key, file: cur, between: ctx.tableBetween || undefined } : null;
  const el = sourceField({ name: def.name, value: shown(cur), unit: def.unit_tab || "table", tab: "Table", inherited: !!ctx.inherited, blankMeaning: def.blank, coverage, tableCoverage: !!coverage,
    sensitivity: ctx.sensitivity || null,
    onValue: (t) => { if (!named || (el.input && document.activeElement === el.input)) { cur = named ? t.trim() : t; el.input.title = cur; onChange(cur); } },
    menu: async () => ({
      // The standard menu (kit.js sourceMenu): ctx.extra's Default and
      // In-force (the improvement scale's, UI03), Value with ctx.toValue,
      // the tables as files, ctx.more.
      items: std ? await std.items(cur) : sourceMenu({ mode: "table", noDefault: !ctx.extra, blank: ctx.extra ? ctx.extra.blank : "", noValue: !ctx.toValue,
        columns: ctx.extra ? ctx.extra.columns : false, tables: await tableChoices(dir, cur), tablesAsIs: true,
        varies: more.some((x) => x.label === "Varies by…") ? {} : false, more }).items,
      opt: std ? std.opt : undefined,
      pick: async (v) => {
        if (!v) return;
        if (std && (await std.pick(v, el.querySelector(".src")))) return;
        // ctx.extra: the caller's own items (the improvement scale's
        // Default and In-force, UI03), lead before Value, after it.
        if (ctx.extra && (await ctx.extra.pick(v))) return;
        if (v === "browse") return browse();
        if (v === "value") return ctx.toValue();
        if (v.startsWith("more:")) return more.find((x) => "more:" + x.label === v)?.run(el.querySelector(".src"));
        set(v);
      } }) });
  // On a sensitivity's page a table on Base is not tinted (P5).
  el.classList.add("table");
  if (!(ctx.sensitivity && ctx.sensitivity.state === "base")) el.classList.add("linked");
  if (el.input && !named) { el.input.inputMode = "text"; if (cur) el.input.title = cur; if (!def.blank) el.input.placeholder = "table file"; }
  if (el.input && named) {
    const inp = el.input;
    inp.inputMode = "text"; if (cur) inp.title = cur; if (!def.blank) inp.placeholder = "table file";
    inp.addEventListener("focus", () => { inp.value = cur; });
    inp.addEventListener("blur", () => {
      const t = inp.value.trim();
      // #name: the table of that name beside the current one.
      if (/^#.+/.test(t)) {
        const name = t.slice(1).trim();
        const file = /\.csv$/i.test(name) ? name : name + ".csv";
        const i = Math.max(cur.lastIndexOf("/"), cur.lastIndexOf("\\"));
        set(i >= 0 ? cur.slice(0, i + 1) + file : file);
        return;
      }
      inp.value = tableName(cur);
      look();
    });
  }
  // The row's small line: the table's shape, or why it can't be read
  // (with a page of its own, or a table of a declared shape: its words
  // the server's for that shape, "years to maturity · 4 rows · by rating").
  const look = async () => {
    if (!ctx.tableHref && !def.table_shape) return;
    // Its own row: a kit row in a group's row set (several table rows in
    // one group each say their own), else its field.
    const row = el.closest(".krowset > .row") || el.closest(".field");
    const lbl = row && row.querySelector(".lbl");
    if (!lbl) return;
    lbl.querySelectorAll("[data-table-summary], [data-table-err]").forEach((x) => x.remove());
    if (!cur) return;
    const g = await api.tableGrid(resolvePath(dir, cur), def.table_shape ? def.key : "").catch(() => null);
    if (!g || !el.isConnected) return;
    lbl.querySelectorAll("[data-table-summary], [data-table-err]").forEach((x) => x.remove());
    if (g.error) {
      el.classList.add("err");
      el.setAttribute("data-file-error", ""); // the one red a page may show (UI02_4)
      lbl.querySelectorAll("[data-block-err]").forEach((x) => x.remove()); // the read-back's, said once here
      // The field keeps its red outline; the page's one red line says why
      // (UI02_2b). The empty marker stops the read-back saying it again.
      lbl.append(h("span", { "data-table-err": "", hidden: true }));
    } else {
      el.classList.remove("err");
      el.removeAttribute("data-file-error");
      lbl.append(h("small", { "data-table-summary": "", text: g.summary }));
    }
  };
  // Every field on Table reaches its table's page (TB2b, D4): a chevron,
  // the file shown as written.
  if (!ctx.tableHref && def.table_shape) setTimeout(look, 0);
  if (!ctx.tableHref && ctx.pageHref && cur) return h("div", { class: "tsrc", "data-table-source": def.key || "" }, el,
    h("a", { class: "chev", href: ctx.pageHref, "data-table-page": def.key || "", "aria-label": def.name + ": open the table", text: "›" }));
  if (!ctx.tableHref) return el;
  setTimeout(look, 0);
  return h("div", { class: "tsrc", "data-table-source": def.key || "" }, el,
    h("a", { class: "chev", href: ctx.tableHref, "data-table-page": def.key || "", "aria-label": def.name + ": open the table", text: "›" }));
}

// isFlatRate is whether a table key's value is a flat rate (UI03): a
// number in place of the file name, one rate used in place of the whole
// table (assumptions.FlatRate), in the table's own unit.
export const isFlatRate = (v) => (typeof v === "number" ? Number.isFinite(v) : typeof v === "string" && /^\s*[-+]?(\d+(\.\d*)?|\.\d+)([eE][-+]?\d+)?\s*$/.test(v));

// tableHooks are what a table field's In-force and Varies by… sources
// need from modules that import this one (set by tablesource.js):
// columns(ctx) the in-force file's columns as source menu entries;
// codes(ctx, header, raw) resolving to the {from_inforce, codes,
// default} read (the column picked, its codes mapped to tables or flat
// rates), undefined when canceled; codesWords(ctx, raw) the column's
// header and the line under the label; varyBy(anchor, ctx, def, value,
// box) the field picker; atRest(rules) form.js' tableAtRest.
export const tableHooks = {};

// tableField is a table file on a kit page (a v_path): the standard
// source field (UI03), Default · Value · In-force · Table · Varies by….
// Default leaves the key blank (its blank meaning shown); Value is a flat
// rate, one number in place of the whole table (written as a number);
// In-force reads which table a policy uses from a column of codes
// ({from_inforce, codes, default}); Table is the file itself (fileSource:
// #name, its page's chevron and shape); Varies by… the rules by in-force
// field. In-force, Varies by… and Default need the key's whole value:
// ctx.tableWhole with ctx.form and ctx.values (the form's table row and
// the COI maximum's), the In-force and Varies by… only for a key that
// varies by policy (v_path). Elsewhere (a rule's table in the rules
// editor) Value and Table; with ctx.toValue (the improvement's scale) the
// table source as it was.
export function tableField(def, value, onChange, ctx) {
  // A standard table's {file, between} (TB5): its file shown, the mapping
  // kept while the file stays.
  const ref = value && typeof value === "object" && !Array.isArray(value) && typeof value.file === "string" ? value : null;
  if (ref) {
    value = ref.file;
    const inner = onChange;
    onChange = (p) => inner(p === ref.file ? ref : p);
    ctx = { ...ctx, tableBetween: ref.between };
  }
  if (ctx.toValue) return fileSource(def, value, onChange, ctx, null);
  const whole = !!(ctx.tableWhole && ctx.form && ctx.values && def.key && (!tableHooks.atRest || tableHooks.atRest(ctx.values[def.key])));
  const varying = whole && def.kind === "v_path";
  const rules = whole ? ctx.values[def.key] : null;
  const raw = Array.isArray(rules) && rules.length === 1 && rules[0] && rules[0].raw && typeof rules[0].raw === "object" ? rules[0].raw : null;
  const codes = varying && raw && raw.from_inforce && raw.codes ? raw : null;
  const blank = (v) => v === null || v === undefined || String(v).trim() === "";
  let cur = value;
  // ctx.blankAs: what a blank shows as where the key has no Default
  // ("value": an empty Value box, the statements' earned rate), else Table.
  let mode = codes ? "inforce" : blank(cur) ? (whole ? "default" : ctx.blankAs || "table") : isFlatRate(cur) ? "value" : "table";
  const box = h("div", { class: "tstd", "data-table-std": def.key || "", "data-table-mode": mode });
  const per1000 = /per 1,?000/i.test(`${def.name || ""} ${def.label || ""} ${def.help || ""}`);
  // def.value_unit: the unit a typed Value is in, where the input names
  // its own ("per year": the statements' earned rate).
  const valueUnit = def.value_unit || (per1000 ? "per 1,000" : "rate");
  const items = async (path) => {
    const cols = varying && tableHooks.columns ? tableHooks.columns(ctx) : [];
    // The standard menu (kit.js sourceMenu); the tables' values are the
    // files themselves, picked as they are.
    // A table of a declared shape takes no flat rate (a spread table is
    // read by rating and years to maturity).
    return sourceMenu({ mode, noDefault: !whole, noValue: !!def.table_shape, blank: def.blank ? blankShort(def.blank) : "none", valueSmall: "one rate for the whole table",
      columns: varying ? cols : false, columnOn: (c) => mode === "inforce" && codes && c.value === codesHeader(),
      // (A table of a declared shape: a file picked is written relative
      // to the field's folder, as its file is spelled.)
      tables: await tableChoices(ctx.dir || "", mode === "table" ? path : "", { relative: !!def.table_shape, shape: def.table_shape || "" }), tablesAsIs: true, varies: varying ? {} : false, more: ctx.more || [] }).items;
  };
  const codesHeader = () => (codes && tableHooks.codesWords ? tableHooks.codesWords(ctx, codes).header : codes ? codes.from_inforce : "");
  const redraw = (m) => { mode = m; box.dataset.tableMode = m; draw(); };
  const pick = async (v, anchor) => {
    if (!v) return true;
    if (v === "default") { cur = null; onChange(null); redraw("default"); return true; }
    if (v === "value") {
      if (mode !== "value") { cur = null; onChange(null); redraw("value"); box.querySelector("input")?.focus(); }
      return true;
    }
    if (v.startsWith("inforce:")) {
      const r = tableHooks.codes && (await tableHooks.codes(ctx, v.slice(8), codes));
      if (r) ctx.form.setValue(def.key, [{ when: {}, raw: r }]);
      return true;
    }
    if (v === "more:Varies by…") { if (tableHooks.varyBy) tableHooks.varyBy(anchor, ctx, def, mode === "inforce" ? null : cur, box); return true; }
    if (v.startsWith("more:")) { (ctx.more || []).find((x) => "more:" + x.label === v)?.run(anchor); return true; }
    if (mode !== "table") {
      // A table picked from another source: the file itself.
      const set = (p) => { cur = p; onChange(p); redraw("table"); };
      if (v === "browse") { const p = await browseTable(ctx.dir || "", "", def.name); if (p) set(p); return true; }
      set(v);
      return true;
    }
    return false; // fileSource's own: a table beside the current one, or Choose a table…
  };
  const std = { items, pick, opt: { name: "source", search: undefined } };
  const menu = async () => ({ items: await items(""), pick: (v) => pick(v, box.querySelector(".src")), opt: std.opt });
  const draw = () => {
    if (mode === "table") return box.replaceChildren(fileSource(def, cur, (p) => { cur = p; onChange(p); }, ctx, std));
    let el;
    const err = (msg) => {
      el.classList.toggle("err", !!msg);
      const row = box.closest(".field");
      const host = row ? row.querySelector(".lbl") || row : null;
      if (!host) return;
      let m = host.querySelector(":scope > .errtext[data-num-err]");
      if (!msg) { if (m) m.remove(); return; }
      if (!m) host.append((m = h("div", { class: "errtext", "data-num-err": "" })));
      m.textContent = msg;
    };
    const typed = (t) => {
      const x = num(t);
      // A file name typed (a path, or ending .csv) is the table itself:
      // Table, as picked from the menu.
      if (Number.isNaN(x) && /[\\/]|\.csv$/i.test(t.trim())) { err(""); cur = t.trim(); onChange(cur); return; }
      if (Number.isNaN(x)) return err(`Must be a number — you typed ${t.trim()}`);
      err("");
      cur = x;
      onChange(x);
    };
    if (mode === "inforce") {
      const w = tableHooks.codesWords ? tableHooks.codesWords(ctx, codes) : { header: codes.from_inforce, text: "" };
      el = sourceField({ name: def.name, mode: "inforce", value: w.header, tab: "In-force", inherited: !!ctx.inherited, menu, pick: true, sensitivity: ctx.sensitivity || null });
      box.replaceChildren(el);
      // The codes, under the label, and Edit codes.
      setTimeout(() => {
        const lbl = box.closest(".field") && box.closest(".field").querySelector(".lbl");
        if (!lbl || !box.isConnected) return;
        lbl.querySelectorAll("[data-table-codes]").forEach((x) => x.remove());
        lbl.append(h("small", { "data-table-codes": "" }, w.text + " ",
          button("Edit codes", async () => { const r = tableHooks.codes && (await tableHooks.codes(ctx, w.header, codes)); if (r) ctx.form.setValue(def.key, [{ when: {}, raw: r }]); }, "link small", { "data-table-edit-codes": "" })));
      }, 0);
      return;
    }
    // Default: the blank meaning, typing starts a Value; Value: the flat
    // rate.
    el = sourceField({ name: def.name, mode, value: mode === "value" ? decimalText(cur) || (cur ?? "") : "", unit: mode === "value" ? valueUnit : def.unit_tab || "table",
      blankMeaning: def.blank, inherited: !!ctx.inherited, menu, pick: true, sensitivity: ctx.sensitivity || null,
      onValue: (t) => { if (mode === "default" && String(t).trim() === "") return; typed(t); } });
    if (mode === "default" && el.input) el.input.addEventListener("blur", () => { if (!blank(cur)) setTimeout(() => box.isConnected && redraw("value"), 0); });
    if (mode === "value" && el.input) el.input.dataset.flatRate = "";
    // A Default that is a table of its own (ctx.defaultHref: a shipped
    // table's page, VP2c) carries the chevron to it, as a table does.
    if (mode === "default" && ctx.defaultHref) {
      box.replaceChildren(h("div", { class: "tsrc", "data-table-source": def.key || "" }, el,
        h("a", { class: "chev", href: ctx.defaultHref, "data-table-page": def.key || "", "data-table-default": "", "aria-label": def.name + ": open the table", text: "›" })));
      return;
    }
    box.replaceChildren(el);
  };
  draw();
  return box;
}

// vectorFoot is the line under a list by year, from its kind: the last
// value repeats (def.ending: 0 after the last), and, for a list that may be
// empty and whose help gives no Blank: of its own, that no values is none.
// The helps leave it to this line.
export function vectorFoot(def) {
  const mayBeEmpty = (def.default == null || (Array.isArray(def.default) && def.default.length === 0)) && !/\bBlank:/.test(def.help || "");
  return h("div", { class: "help vfoot", text: (def.ending ? "0 after the last year." : "The last value repeats for later years.") + (mayBeEmpty ? " No values: none." : "") });
}

// vectorInput is a list by year, edited as ranges (rangeEditor): its
// years named by def.vec_label (policy year, projection year, year, age)
// from def.vec_start, a new list starting at def.first (1 for a
// multiplier), 0 after the last (def.ending) or the last repeating; its
// foot line (vectorFoot) under it unless def.nofoot (a varies-by table
// draws one for all its rows); def.column heads its value column (a
// layout's: "Lapse rate per year", "% of account value").
function vectorInput(def, value, onChange, ctx) {
  // One number where a list by year is read (a constant CPR, which its
  // loader takes: AM5a) is its one value, every year on.
  if (typeof value === "number") value = [value];
  // A schedule on a kit page is the standard field (TB3, D1: a list of
  // years a Table opening its table page, listHooks.field); a rule's list
  // inside the rules editor (ctx.inRule) by its place (ctx.rulePlace), else
  // its ranges.
  if (ctx && ctx.kit && (!ctx.inRule || ctx.rulePlace) && listHooks.field) return listHooks.field(def, value, onChange, ctx);
  const ed = rangeEditor({ name: def.name, cell: def.vec_label || "year", start: def.vec_start || 1, ending: !!def.ending,
    columns: [{ name: def.name, label: def.column, rate: def.rate, share: def.share, first: def.first ?? 0 }],
    values: [Array.isArray(value) ? value : []], empty: def.empty || "None", onChange: (ls) => onChange(ls[0]) });
  return def.nofoot ? ed : h("div", {}, ed, vectorFoot(def));
}

// listHooks is what a list by year on a kit page needs from a module that
// imports this one (set by widgets.js): field(def, value, onChange, ctx),
// the standard field over the list (leafSchedule).
export const listHooks = {};

// cap is s with its first letter upper case.
const cap = (s) => s.charAt(0).toUpperCase() + s.slice(1);
// plural is a year word's plural: policy year, policy years; age, ages.
const plural = (w) => w + "s";

// rangeEditor edits values by year (policy year, projection year, age) as
// ranges: "Policy years 1 to 3 | 0.05", "4 to 9 | 0.04", "10 on | 0.03".
// The first range starts at o.start; each range starts the year after the
// one above ends (read only); the last is open ("10 on": its value
// repeats) unless o.ending (0 after the last: an "n on: 0" row, read
// only). Several value columns side by side (o.columns, [{name, label,
// rate, share, first}]: a rate or share is typed as a decimal, with its
// percent echo); ranges break wherever any column changes. o.computed are
// read-only columns, [{label, value(row values) -> number or text}]. Per
// row: Split (in two) and ✕ (merged into the range above; the only range
// removed). Under the table: + Add a range, Show every year (one row per
// year, and back), Paste a column / Paste columns (values per year, one
// column per value column, from a spreadsheet: equal consecutive values
// collapse into ranges). A run of six or more years that each differ (a
// surrender charge grading down) shows its middle years on one line
// ("Policy years 3 to 6: 0.05, 0.04, 0.03, 0.02 — show"). o.head names
// the years' column ("Leaves in policy years"; else Policy years). o.values are the
// plain lists by year, one per column, as the file holds them; o.onChange
// gets them after each edit (the open range written once). With no years,
// o.empty ("None") and + Add a range.
//
// Ranges mode (o.ranges, for a schedule held as periods, not by year: the
// limited death benefit's by policy month): o.ranges are the rows as
// given, [{to (null: open), v: [a value per column]}], and o.onRanges gets
// them after each edit, nothing collapsed or folded, and no Show every
// year. o.through names a column of its own for each row's end ("Through
// month"), beside the range read only ("1–6", "25+"); the last row's may
// be left blank (open: it runs to the end), and while it is not, o.tail is
// a read-only row after it ("Full face, with growth"). A row's end not
// after the row above, or blank above the last, is said in place, in
// words, and not written. o.step is how far past the last row + Add a
// range (o.addLabel) goes. A column with choice ([[value, label], ...])
// is a pick-one control (segmented). o.rowError(values) is a row's error
// in words ("" for none), shown in place. o.pasteFirst names a paste of
// the first column only (the others take their first). o.openLast keeps
// the last row open (attained age bands). Over 12 rows, the
// table scrolls inside its box, its header kept in view.
export function rangeEditor(o) {
  const cols = o.columns && o.columns.length ? o.columns : [{ name: o.name }];
  const start = o.start ?? 1;
  const cell = o.cell || "year";
  const many = cols.length > 1;
  const direct = !!o.ranges;
  const oneColumn = !many || !!o.pasteFirst; // pasted as one column
  const box = h("div", { class: "ranges", "data-ranges": o.name });
  let everyYear = false, unfold = false, pasting = false;
  const same = (a, b) => a.length === b.length && a.every((x, i) => String(x) === String(b[i]));

  // fromLists reads the lists into ranges, each {to (null: open), v: [a
  // value per column]}, collapsed unless every year is shown.
  const fromLists = (lists, collapse) => {
    const n = Math.max(0, ...lists.map((l) => l.length));
    const out = [];
    for (let y = 0; y < n; y++) {
      const v = lists.map((l) => (y < l.length ? l[y] : o.ending ? 0 : l.length ? l[l.length - 1] : 0));
      const last = out[out.length - 1];
      if (collapse && last && same(last.v, v)) last.to = start + y;
      else out.push({ to: start + y, v });
    }
    if (out.length && !o.ending && !direct) out[out.length - 1].to = null;
    return out;
  };
  let rows = direct ? o.ranges.map((r) => ({ to: r.to ?? null, v: r.v.slice() }))
    : fromLists(cols.map((c, i) => (o.values && Array.isArray(o.values[i]) ? o.values[i].slice() : [])), true);
  const fromOf = (i) => (i === 0 ? start : rows[i - 1].to + 1);
  // toLists writes the ranges as the lists by year; with the last value
  // repeating, years before the open range that hold its values are
  // written once with it, so typing year by year and pasting the same
  // column write the same list.
  const toLists = () => {
    const ls = cols.map((c, ci) => rows.flatMap((r, i) => Array(r.to === null ? 1 : r.to - fromOf(i) + 1).fill(r.v[ci])));
    if (!o.ending) {
      const tuple = (y) => ls.map((l) => String(l[y]));
      let n = ls[0] ? ls[0].length : 0;
      while (n > 1 && same(tuple(n - 1), tuple(n - 2))) n--;
      ls.forEach((l) => l.splice(n));
    }
    return ls;
  };
  // o.openLast (ranges mode): the last row is always open (attained age
  // bands).
  const openLast = () => { if (direct && o.openLast && rows.length) rows[rows.length - 1].to = null; };
  openLast();
  const emit = () => (direct ? o.onRanges(rows.map((r) => ({ to: r.to, v: r.v.slice() }))) : o.onChange(toLists()));
  const change = () => { openLast(); emit(); draw(); };

  const yearsText = (f, t) => (t === null ? `${plural(cell)} ${f} on` : t === f ? `${cell} ${f}` : `${plural(cell)} ${f} to ${t}`);
  const shown = (x) => (typeof x === "number" ? decimalText(x) : String(x ?? ""));
  const valueCell = (r, i, ci, onValue = () => {}) => {
    const c = cols[ci];
    const f = fromOf(i);
    if (c.choice) {
      return h("div", { class: "rc rval rchoice" }, segmented(`${c.name || o.name}, ${yearsText(f, r.to)}`, c.choice, r.v[ci] ?? c.first,
        (x) => { r.v[ci] = x; emit(); comp(); onValue(); }, { class: "small" }));
    }
    const inp = h("input", { type: "text", inputMode: "decimal", class: "rv", value: shown(r.v[ci]), "data-col": ci,
      "aria-label": `${c.name || o.name}, ${yearsText(f, r.to)}`,
      oninput: () => { const x = checkNumber(inp); if (x !== null && !Number.isNaN(x)) { r.v[ci] = x; emit(); comp(); onValue(); } } });
    const echo = c.rate ? rateEcho(inp, { share: c.share }) : null;
    return h("div", { class: "rc rval" }, inp, echo ? [echo.echo, echo.hint] : null);
  };
  let comp = () => {};
  // throughCells, in ranges mode with o.through, are a row's range (read
  // only) and its end: blank only on the last row (open); an end not after
  // the row above, or blank above the last, is said in err and not written.
  const throughCells = (r, i, err) => {
    const f = fromOf(i);
    const last = i === rows.length - 1;
    const range = r.to === null ? `${f}+` : r.to === f ? String(f) : `${f}–${r.to}`;
    const inp = h("input", { type: "text", inputMode: "numeric", class: "rto", value: r.to === null ? "" : String(r.to), "aria-label": `${o.through}, ${plural(cell)} from ${f}`,
      placeholder: last ? "end" : "",
      onchange: () => {
        const text = inp.value.trim();
        const t = Number(text);
        const bad = (m) => { inp.classList.add("invalid"); inp.setAttribute("aria-invalid", "true"); err.say("to", m); };
        if (text === "" && !last) return bad(`${o.through} is blank above the last row: only the last row may be left blank, to run to the end of the policy.`);
        if (text !== "" && (!Number.isInteger(t) || t < f)) {
          return bad(i === 0 ? `${o.through} must be a whole number, 1 or more.` : `${o.through} ${text} is not after the row above (month ${f - 1}).`);
        }
        r.to = text === "" ? null : t;
        // The rows below start after it: those it now covers are removed.
        while (r.to !== null && rows[i + 1] && rows[i + 1].to !== null && rows[i + 1].to <= r.to) rows.splice(i + 1, 1);
        change();
      } });
    return [h("div", { class: "rc ryears", "data-months": range }, range), h("div", { class: "rc ryears" }, inp)];
  };
  const toCell = (r, i) => {
    const f = fromOf(i);
    if (r.to === null) return h("div", { class: "rc ryears" }, h("span", { class: "rfrom", text: String(f) }), h("span", { class: "muted", text: " on" }));
    const inp = h("input", { type: "text", inputMode: "numeric", class: "rto", value: String(r.to), "aria-label": `${o.name}, ${plural(cell)} from ${f}: to`,
      onchange: () => {
        const t = Number(inp.value.trim());
        if (!Number.isInteger(t) || t < f) { inp.classList.add("invalid"); inp.title = `A whole number from ${f}`; return; }
        r.to = t;
        // The ranges below start after it: those it now covers are merged in.
        while (rows[i + 1] && rows[i + 1].to !== null && rows[i + 1].to <= t) rows.splice(i + 1, 1);
        change();
      } });
    return h("div", { class: "rc ryears" }, h("span", { class: "rfrom", text: String(f) }), h("span", { class: "muted", text: " to " }), inp);
  };
  const split = (i) => {
    const r = rows[i], f = fromOf(i);
    if (r.to === null) rows.splice(i, 0, { to: f, v: r.v.slice() });
    else if (r.to > f) rows.splice(i, 1, { to: Math.floor((f + r.to) / 2), v: r.v.slice() }, { to: r.to, v: r.v.slice() });
    change();
  };
  const merge = (i) => {
    if (i === 0) rows.splice(0, 1);
    else { rows[i - 1].to = rows[i].to; rows.splice(i, 1); }
    change();
  };
  const add = () => {
    const firsts = cols.map((c) => c.first ?? o.first ?? 0);
    const step = o.step || 1;
    if (direct) {
      const L = rows[rows.length - 1];
      if (!L) rows.push({ to: start + step - 1, v: firsts });
      else if (L.to === null) { L.to = fromOf(rows.length - 1) + step - 1; rows.push({ to: null, v: L.v.slice() }); }
      else rows.push({ to: L.to + step, v: L.v.slice() });
      change();
      return;
    }
    if (!rows.length) rows.push({ to: o.ending ? start : null, v: firsts });
    else {
      const L = rows[rows.length - 1];
      if (L.to === null) { L.to = fromOf(rows.length - 1); rows.push({ to: null, v: L.v.slice() }); }
      else rows.push({ to: L.to + 1, v: L.v.slice() });
    }
    change();
  };
  // rowErr is a row's errors in words, in place: its end's (said by
  // throughCells) and o.rowError's on its values.
  const rowErr = (r) => {
    const el = h("div", { class: "rc rerr errtext", "data-row-error": "" });
    const said = {};
    const show = () => { el.textContent = Object.values(said).filter(Boolean).join(" "); };
    el.say = (k, m) => { said[k] = m; show(); };
    el.check = () => { if (o.rowError) el.say("row", o.rowError(r.v) || ""); };
    el.check();
    return el;
  };
  const row = (r, i) => {
    const f = fromOf(i);
    const splittable = r.to === null || r.to > f;
    const err = direct ? rowErr(r) : null;
    const tds = cols.map((c, ci) => valueCell(r, i, ci, () => err && err.check()));
    const cs = (o.computed || []).map((k) => h("div", { class: "rc rcomp num" }));
    const remove = direct
      ? button("✕", () => { rows.splice(i, 1); change(); }, "x", { "aria-label": `Remove ${yearsText(f, r.to)}`, "data-merge": String(f) })
      : i > 0 || rows.length === 1 ? button("✕", () => merge(i), "x", { "aria-label": i > 0 ? `Merge ${yearsText(f, r.to)} into the range above` : `Remove ${yearsText(f, r.to)}`, "data-merge": String(f) }) : null;
    return { tr: h("div", { class: "rrow", "data-range": String(f) }, direct && o.through ? throughCells(r, i, err) : toCell(r, i), tds, cs,
      h("div", { class: "rc ract" },
        splittable ? button("Split", () => split(i), "link small", { "aria-label": `Split ${yearsText(f, r.to)}`, "data-split": String(f) }) : null,
        remove), err), cs, r };
  };
  // folds are the runs of six or more single years each differing, their
  // middle years (all but the first two and the last) on one line.
  const folds = () => {
    const out = [];
    if (everyYear || unfold || direct) return out;
    let i = 0;
    while (i < rows.length) {
      let j = i;
      while (j < rows.length && rows[j].to !== null && rows[j].to === fromOf(j)) j++;
      if (j - i >= 6) out.push([i + 2, j - 2]);
      i = j + 1;
    }
    return out;
  };
  const listText = () => toLists()[0].map(shown).join(", ");
  const columnsText = () => { const ls = toLists(); return (ls[0] || []).map((_, y) => ls.map((l) => shown(l[y])).join("\t")).join("\n"); };
  const readPaste = (text) => {
    const lines = String(text).replace(/\r/g, "").split("\n").map((l) => l.trim()).filter(Boolean);
    let lists;
    if (oneColumn) {
      const first = lines.flatMap((l) => l.split(/[\s,;]+/)).filter(Boolean).map(num);
      lists = cols.map((c, ci) => (ci === 0 ? first : first.map(() => c.first ?? 0)));
    }
    else lists = cols.map((c, ci) => lines.map((l) => num(l.split(/\t|[\s,;]+/).filter(Boolean)[ci])));
    if (lists.some((l) => l.some((x) => x === null || (typeof x === "number" && Number.isNaN(x))))) return null;
    return lists;
  };
  const pasteBox = () => {
    const apply = (el) => {
      const ls = checkNumber(el, (t) => readPaste(t) || NaN);
      if (Number.isNaN(ls)) return;
      rows = fromLists(ls, !everyYear);
      change();
    };
    if (oneColumn) {
      // A spreadsheet column pasted into the one-line box keeps its years
      // apart: its line breaks become commas.
      const inp = h("input", { type: "text", class: "mono" + (pasting ? "" : " hidden"), value: listText(), "aria-label": o.name + " as a list", spellcheck: false,
        onchange: (e) => apply(e.target),
        onpaste: (e) => {
          const t = e.clipboardData && e.clipboardData.getData("text");
          if (!t || !/[\n\t]/.test(t)) return;
          e.preventDefault();
          inp.setRangeText(t.replace(/\r/g, "").trim().split(/[\n\t]+/).join(", "), inp.selectionStart, inp.selectionEnd, "end");
        } });
      return inp;
    }
    return h("textarea", { class: "mono" + (pasting ? "" : " hidden"), rows: 6, value: columnsText(), "aria-label": o.name + " as columns", spellcheck: false, onchange: (e) => apply(e.target) });
  };
  const draw = () => {
    const fs = folds();
    const body = [];
    const comps = [];
    for (let i = 0; i < rows.length; i++) {
      const fd = fs.find(([a]) => a === i);
      if (fd) {
        const [a, b] = fd;
        const vals = rows.slice(a, b + 1).map((r) => r.v.map(shown).join(" / ")).join(", ");
        body.push(h("div", { class: "rrow rfold", "data-fold": `${fromOf(a)}-${rows[b].to}` },
          h("div", { class: "rc rfoldtext" }, h("span", {}, `${cap(plural(cell))} ${fromOf(a)} to ${rows[b].to}: ${vals} — `,
            button("show", () => { unfold = true; draw(); }, "link small", { "data-unfold": "" })))));
        i = b;
        continue;
      }
      const x = row(rows[i], i);
      body.push(x.tr);
      comps.push(x);
    }
    comp = () => comps.forEach((x) => x.cs.forEach((td, k) => { const v = o.computed[k].value(x.r.v); td.textContent = typeof v === "number" ? decimalText(v) : String(v ?? ""); }));
    comp();
    const L = rows[rows.length - 1];
    const tail = o.ending && rows.length ? h("div", { class: "rrow rtail", "data-range": String(rows[rows.length - 1].to + 1) },
      h("div", { class: "rc ryears" }, h("span", { text: String(rows[rows.length - 1].to + 1) }), h("span", { class: "muted", text: " on" })),
      cols.map(() => h("div", { class: "rc rval muted", text: "0" })), (o.computed || []).map(() => h("div", { class: "rc" })), h("div", { class: "rc" }))
      : direct && o.tail && L && L.to !== null ? h("div", { class: "rrow rtail", "data-range": String(L.to + 1), "data-tail": "" },
        h("div", { class: "rc ryears", text: `${L.to + 1}+` }), o.through ? h("div", { class: "rc" }) : null,
        h("div", { class: "rc", text: o.tail }), cols.slice(1).map(() => h("div", { class: "rc" })), (o.computed || []).map(() => h("div", { class: "rc" })), h("div", { class: "rc" })) : null;
    const head = h("div", { class: "rrow rhead" }, h("div", { class: "rc", text: o.head || cap(plural(cell)) }), direct && o.through ? h("div", { class: "rc", text: o.through }) : null,
      cols.map((c) => h("div", { class: "rc", text: c.label || "" })), (o.computed || []).map((k) => h("div", { class: "rc", text: k.label })), h("div", { class: "rc" }));
    const paste = pasteBox();
    const table = h("div", { class: "rangetable", role: "table", "aria-label": o.name }, head, body, tail);
    fill(box,
      rows.length ? (rows.length > 12 ? h("div", { class: "rscroll", "data-scroll": "" }, table) : table) : h("div", { class: "muted small rempty", text: o.empty || "None" }),
      h("div", { class: "row rfoot" },
        button(o.addLabel || "+ Add a range", add, "small", { "data-add-range": "" }),
        rows.length && !direct ? button(everyYear ? "Show ranges" : "Show every year", () => { everyYear = !everyYear; rows = fromLists(toLists(), !everyYear); draw(); }, "link small", { "aria-pressed": String(everyYear), "data-every-year": "" }) : null,
        button(o.pasteFirst || (many ? "Paste columns" : "Paste a column"), () => { pasting = !pasting; paste.classList.toggle("hidden", !pasting); if (pasting) paste.focus(); }, "link small", { "data-paste": "" })),
      paste);
  };
  draw();
  return box;
}

function pathInput(def, value, onChange, ctx) {
  const inp = h("input", { type: "text", value: value ?? "", "aria-label": def.name, placeholder: def.placeholder || "file, relative to this file", spellcheck: false, oninput: () => onChange(inp.value) });
  const preview = h("div");
  const browse = button("Browse", async () => {
    const p = await pickFile({ start: resolvePath(ctx.dir, inp.value) || ctx.dir, title: def.name });
    if (p) { inp.value = p; onChange(p); }
  }, "small");
  const show = def.kind === "v_path" || /\.csv$/i.test(inp.value || "") ? button("Preview", async () => {
    const path = resolvePath(ctx.dir, inp.value);
    const r = await api.csv(path, 12).catch((e) => ({ error: e.message }));
    fill(preview, r.rows ? csvTable(r.rows) : h("div", { class: "muted small", text: r.error || "cannot read the file" }));
  }, "small link") : null;
  return h("div", {}, h("div", { class: "path-input" }, inp, browse, show), preview);
}

export const csvTable = (rows) => h("div", { class: "tablewrap" }, h("table", { class: "data" },
  h("thead", {}, h("tr", {}, rows[0].map((c) => h("th", { text: c })))),
  h("tbody", {}, rows.slice(1).map((r) => h("tr", {}, r.map((c) => h("td", { text: c })))))));

const toFlow = (v) => (v === null || v === undefined ? "" : typeof v === "string" ? v : JSON.stringify(v));

// yamlInput edits a value with no widget of its own as YAML (or JSON) text,
// sent as {$yaml: text} for the server to read.
export function yamlInput(def, value, onChange) {
  const ta = h("textarea", { value: toFlow(value), spellcheck: false, "aria-label": def.name, placeholder: def.blank ? blankShort(def.blank) : "", // never the key (UI02_4)
    oninput: () => onChange(ta.value.trim() === "" ? null : { $yaml: ta.value }) });
  return ta;
}

// choiceOptions are a choice field's options as {value, label, group}: the
// schema's choices (the product types: {id, label, group}), or its options,
// each a string (shown with spaces for _) or already {value, label, group}.
export function choiceOptions(def) {
  if (def.choices) return def.choices.map((c) => ({ value: c.id, label: c.label, group: c.group }));
  return (def.options || []).map((o) => (typeof o === "string" ? { value: o, label: o.replace(/_/g, " ") } : { label: o.value, ...o }));
}

const widgets = {};

// register(kind, fn) adds a widget for a kind (widgets.js, decrement.js).
export function register(kind, fn) { widgets[kind] = fn; }

// field(def, value, onChange, ctx): the input for one value of a field (a
// Varying field's value inside one rule: varies.js wraps it).
export function field(def, value, onChange, ctx) {
  const kind = (def.kind || "text").replace(/^v_(number|vector|text)$/, "$1");
  if (widgets[def.kind]) return widgets[def.kind](def, value, onChange, ctx || {});
  switch (kind) {
    case "number": case "integer":
      // A number with a few named values (a layout's pick: eti_election's 0 or 1) is a pick-one.
      if (def.pick && def.options && def.options.length) {
        // In a sensitivity Base first, its words the base's pick (as a
        // choice's, below).
        const s = ctx && ctx.sensitivity;
        const sens = s ? { state: s.state === "base" ? "base" : "", base: baseLabel(s, def.options, value, def.default), title: s.baseTitle, pick: s.pick } : null;
        return segmented(def.name, def.options.map((o) => [Number(o.value), o.label]), value === undefined || value === null || value === "" ? undefined : Number(value), onChange, { sensitivity: sens });
      }
      if (ctx && ctx.kit && !def.after && !def.prefix) return numberField(def, value, onChange, ctx);
      return numberInput(def, value, onChange);
    case "bool": {
      // A yes/no left blank is no.
      const on = value === true || value === "true";
      const off = !on;
      // A layout may name the two answers for its page (options true and
      // false: "No, withdrawals only").
      // In a sensitivity (SN2b): Base · On · Off in the switch's place, a
      // yes/no's Base first.
      const s = ctx && ctx.sensitivity;
      if (s) {
        const said0 = (v, d) => ((def.options || []).find((o) => (typeof o === "object" ? o.value : o) === String(v)) || {}).label || d;
        const words = { true: def.toggle ? "on" : said0(true, "Yes"), false: def.toggle ? "off" : said0(false, "No") };
        const bRaw = baseRaw(s, value, def.default);
        const base = bRaw === undefined ? s.base || words.false : words[String(bRaw === true || bRaw === "true")];
        if (def.toggle && ctx.kit) return sensSwitch(def.name, { state: s.state === "base" ? "base" : on ? "on" : "off", base, title: s.baseTitle, pick: (v) => {
          if (v === "base") return s.pick("base");
          onChange(v === "on");
          if (ctx.form && ctx.form.redraw) ctx.form.redraw();
        } });
        return segmented(def.name, [[true, words.true], [false, words.false]], on ? true : off ? false : undefined, onChange,
          { sensitivity: { state: s.state === "base" ? "base" : "", base, title: s.baseTitle, pick: s.pick } });
      }
      // A layout's toggle (def.toggle): a switch on a kit page.
      if (def.toggle && ctx && ctx.kit) return switchInput(def.name, on, onChange);
      const said = (v, d) => ((def.options || []).find((o) => (typeof o === "object" ? o.value : o) === String(v)) || {}).label || d;
      return segmented(def.name, [[true, said(true, "Yes")], [false, said(false, "No")]], on ? true : off ? false : undefined, onChange);
    }
    case "choice": {
      const opts = choiceOptions(def);
      // A layout's pick (def.pick): the options side by side, the field's
      // default chosen while nothing is written.
      // In a sensitivity (SN2a) Base first, its words the base's choice.
      const s = ctx && ctx.sensitivity;
      // Base's words are the base's choice (s.baseValue, one product), never
      // the value the page holds now.
      const baseChoice = s && (s.baseValue !== undefined ? s.baseValue : value) != null ? (s.baseValue !== undefined ? s.baseValue : value) : def.default;
      const sens = s ? { state: s.state === "base" ? "base" : "", base: s.every ? baseLabel(s, opts, value, def.default) : (opts.find((o) => o.value === String(baseChoice ?? "")) || {}).label || baseLabel(s, opts, value, def.default), title: s.baseTitle, pick: s.pick } : null;
      if (def.pick || (ctx && ctx.kit && !def.dropdown && opts.length <= 4 && !opts.some((o) => o.group))) return segmented(def.name, opts.map((o) => [o.value, o.label]), value ?? def.default, onChange, { sensitivity: sens });
      const option = (o) => h("option", { value: o.value, text: o.label, selected: o.value === String(value) });
      // Options with a group go under one <optgroup> per group, in order.
      const parts = [];
      for (const o of opts) {
        if (!o.group) { parts.push(option(o)); continue; }
        let g = parts.find((p) => p.tagName === "OPTGROUP" && p.label === o.group);
        if (!g) parts.push((g = h("optgroup", { label: o.group })));
        g.append(option(o));
      }
      // In a sensitivity Base first, "Base · <the base's choice>", chosen
      // while the sensitivity does not change it (SN2b §2).
      if (sens) {
        const onBase = sens.state === "base";
        const sel = h("select", { class: "dd" + (onBase ? "" : " linked"), "aria-label": def.name, "data-sens-choice": onBase ? "base" : "",
          onchange: () => (sel.value === SEG_BASE ? sens.pick("base") : onChange(sel.value)) },
        h("option", { value: SEG_BASE, text: "Base · " + sens.base, selected: onBase, "data-seg-base": "" }), parts);
        sel.value = onBase ? SEG_BASE : String(value ?? "");
        return sel;
      }
      const sel = h("select", { class: "dd", "aria-label": def.name, onchange: () => onChange(sel.value) },
        !opts.some((o) => o.value === String(value)) ? h("option", { value: value ?? "", text: value ?? "—" }) : null, parts);
      return sel;
    }
    case "date":
      return h("input", { type: "date", value: value ?? "", "aria-label": def.name, onchange: (e) => onChange(e.target.value) });
    case "path": case "v_path":
      // A table of a declared shape (def.table_shape: a spread table) is
      // the standard field on any page, a kit page or not (VP1b).
      if (ctx && ctx.kit && (def.kind === "v_path" || def.table_file)) return tableField(def, value, onChange, ctx);
      if (def.table_shape) return tableField(def, value, onChange, ctx || {});
      return pathInput(def, value, onChange, ctx || {});
    case "vector":
      return vectorInput(def, value, onChange, ctx);
    case "text_list": {
      const inp = h("input", { type: "text", value: (value || []).join(", "), "aria-label": def.name, oninput: () => onChange(inp.value.split(/[\s,]+/).filter(Boolean)) });
      return inp;
    }
    case "text": {
      // On a sensitivity's page (the basis name): the source field on Base,
      // its words the base's text (P3); typed, the sensitivity's own.
      if (ctx && ctx.sensitivity && !Array.isArray(value)) {
        const s = ctx.sensitivity;
        const bt = s.every ? s.base : String(s.baseValue ?? value ?? "");
        return sourceField({ name: def.name, value: s.state === "base" ? bt : value ?? "", text: true, tab: "Value", sensitivity: { ...s, base: bt || s.base || "none" },
          onValue: (t) => onChange(t) });
      }
      const inp = h("input", { type: "text", value: Array.isArray(value) ? value.join(", ") : value ?? "", "aria-label": def.name, placeholder: def.blank ? blankShort(def.blank) : "", oninput: () => onChange(inp.value) });
      return inp;
    }
  }
  return yamlInput(def, value, onChange);
}

// segmented(name, options, value, onPick, opt) is the pick-one control:
// one of a few options, a radio group drawn as one bar (styled once, .seg
// in style.css), the arrow keys moving between options. options are
// [value, label, description?] or {value, label, description, title,
// content (nodes in place of the label), disabled, attrs (on the label)};
// value is the option chosen (none matching: none chosen, as a required
// yes/no not answered yet); onPick(value) gets the option's own value
// (not its text). A description is shown under the control while its
// option is chosen. name labels the group (aria-label, data-seg). The
// element returned has set(value), choosing an option without onPick.
// opt.class adds classes to the bar; opt.idPrefix names each radio
// PREFIX-value (else the ids are the control's own).
// Sensitivity mode (SN2a, P2, P7): opt.sensitivity ({state, base, title,
// pick}) puts "Base · <what the base has>" first, chosen while the
// sensitivity does not change the choice (state "base"; picking it calls
// pick("base")); any other option chosen is the sensitivity's own, and the
// bar is tinted (.linked, P5).
let segs = 0;
export const SEG_BASE = "\u0000base";
export function segmented(name, options, value, onPick, opt = {}) {
  const sens = opt.sensitivity;
  if (sens) {
    const onBase = sens.state === "base";
    const el = segmented(name, [{ value: SEG_BASE, label: "Base · " + (sens.base || "as the base has it"), title: sens.title || null, attrs: { "data-seg-base": "" } }, ...options],
      onBase ? SEG_BASE : value, (v) => {
        (el.querySelector(".seg") || el).classList.toggle("linked", v !== SEG_BASE);
        return v === SEG_BASE ? sens.pick("base") : onPick(v);
      }, { ...opt, sensitivity: null, class: ((opt.class || "") + " sseg" + (onBase ? "" : " linked")).trim() });
    return el;
  }
  const group = "seg-" + ++segs;
  const opts = options.map((o) => (Array.isArray(o) ? { value: o[0], label: o[1], description: o[2] } : o));
  const desc = opts.some((o) => o.description) ? h("div", { class: "help seg-desc", "data-seg-desc": "" }) : null;
  const say = (v) => {
    if (!desc) return;
    const o = opts.find((x) => x.value === v);
    desc.textContent = (o && o.description) || "";
    desc.classList.toggle("hidden", !desc.textContent);
  };
  const bar = h("div", { class: "seg" + (opt.class ? " " + opt.class : ""), role: "radiogroup", "aria-label": name, "data-seg": name });
  opts.forEach((o, i) => {
    const id = opt.idPrefix ? opt.idPrefix + "-" + String(o.value) : group + "-" + i;
    const r = h("input", { type: "radio", name: group, id, value: String(o.value), checked: o.value === value, disabled: !!o.disabled,
      onchange: () => { say(o.value); onPick(o.value); } });
    bar.append(r, h("label", { for: id, title: o.title, "data-value": String(o.value), ...(o.attrs || {}) }, o.content ?? o.label));
  });
  const set = (v) => {
    bar.querySelectorAll("input[type=radio]").forEach((r, i) => { r.checked = opts[i].value === v; });
    say(v);
  };
  say(value);
  if (!desc) { bar.set = set; return bar; }
  const wrap = h("div", { class: "segwrap" }, bar, desc);
  wrap.set = set;
  return wrap;
}

// Yes/No switch with a label, for feature toggles and Advanced.
export function switchInput(label, on, onChange) {
  const inp = h("input", { type: "checkbox", checked: !!on, "aria-label": label, onchange: () => { inp.parentNode.classList.toggle("off", !inp.checked); onChange(inp.checked); } });
  return h("label", { class: "switch sw" + (on ? "" : " off") }, inp, h("span"));
}
