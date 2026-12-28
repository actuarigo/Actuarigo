// DOM helpers and native controls shared by the kit and schema fields.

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

// nameInUse says a name typed for an item is one that names (the other
// items' names) already holds, "" when it is free: the one check of a name
// typed in place, where the items are kept by name and a second item of a
// name would write over the first (a new name asked in a dialog: model.js
// nameProblem). The server says the same words (valuation_place_groups.go
// textNameTaken; TestNameInUseWords). saved: a name as the file will hold
// it, when that is not as typed.
export function nameInUse(name, names, saved = (x) => String(x).trim()) {
  return name !== "" && [...names].some((x) => saved(x) === saved(name)) ? `${name} is already in use. Type another name.` : "";
}

// typedName reads a name typed in input for an item called was: the name to
// take, or was when another item (names) has it, which is said beneath at
// (the input, unless given). The box then goes back to was; live, while the
// name is still being typed, it is left as typed.
export function typedName(input, was, names, { live = false, at = input } = {}) {
  const name = input.value.trim();
  const said = name === was ? "" : nameInUse(name, names);
  let el = at.nextElementSibling;
  if (!el || !el.matches("[data-name-taken]")) el = null;
  if (!said) {
    if (el) el.remove();
    return name;
  }
  if (!el) at.after((el = h("small", { class: "errtext", role: "alert", "data-name-taken": "" })));
  el.textContent = said;
  if (!live) input.value = was;
  return was;
}

// liveName wires a name box whose name is taken as it is typed (its
// listener returned, for the box's input event): get and set the item's
// name, names() the other items'. While the box holds another item's name,
// on the way to a longer one or to stay, the item keeps the name it had
// when the box was entered, so no save finds two of a name.
export function liveName(input, { get, set, names, at = input }) {
  let was = get();
  input.addEventListener("focus", () => { was = get(); });
  input.addEventListener("change", () => { was = typedName(input, was, names(), { at }); });
  return () => {
    const name = typedName(input, was, names(), { live: true, at });
    if (name !== get()) set(name);
  };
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

// toast shows msg for a moment (ms) at the page's foot, stopping nothing.
export function toast(msg, kind, ms) {
  let box = document.querySelector(".toasts");
  if (!box) document.body.append((box = h("div", { class: "toasts", role: "status" })));
  const t = h("div", { class: "toast " + (kind || ""), text: msg });
  box.append(t);
  setTimeout(() => t.remove(), ms || (kind === "bad" ? 7000 : 3500));
}
