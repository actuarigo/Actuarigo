import { api, sayFailed, sayCaution } from "./api.js";
import { askText, button, fill, h, modal, toast } from "./dom.js";

export const dirname = (p) => p.slice(0, Math.max(p.lastIndexOf("/"), p.lastIndexOf("\\"))) || "/";
export const basename = (p) => p.slice(Math.max(p.lastIndexOf("/"), p.lastIndexOf("\\")) + 1);

// relTo is a picked file's path as a file in the folder dir names it:
// relative to dir when it is inside it, else as it is. Inside means past dir and a separator: /m/config2/t.csv is not in
// /m/config, and cut to "2/t.csv" would name another file
// (TestNoPrefixPathCut: no page cuts a path itself).
// In a Windows folder (C:\, \\server) the separators \ and / are the
// same, and so is the drive's letter in either case; the relative path is
// written with /, which Windows and a Mac both read. Elsewhere \ is a
// letter of a file's name.
export function relTo(dir, p) {
  if (!dir || !p) return p;
  const windows = /^([A-Za-z]:|\\\\)/.test(dir);
  const norm = (x) => (windows ? x.replace(/\\/g, "/").replace(/^[a-z]:/, (d) => d.toUpperCase()) : x);
  const at = norm(dir).replace(/\/+$/, ""), file = norm(p);
  return file.startsWith(at + "/") ? file.slice(at.length).replace(/^\/+/, "") : p;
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

// modelRoot is the open model's folder, as the last table picked was
// answered with ("" before any).
let modelRoot = "";

// picking and reading are the page's picks not yet in their inputs (null for
// none), tables being copied and in-force columns being read: true once they
// are, false when one was refused or lost. What the page saves waits for them
// (shell.js queuePageSave), and a form is not drawn again meanwhile
// (heldDraw). They are the page's own: leavePicks, as a page is left (shell.js
// route), forgets them, and a late answer is then nobody's.
let picking = null, reading = null, visit = 0, lost = false;
// onPicks: changed() as a pick starts or ends; waiting(on) while one takes
// longer than holdLimit.note (the shell's quiet line). saved(): once the page's
// saves asked for are done. say(text): what became of a pick, in the page's one line.
let told = () => {}, waiting = () => {}, saved = async () => {}, tell = sayCaution, note = 0;
export const onPicks = (on) => { ({ changed: told, waiting, saved, say: tell } = on); };
// sayPick says what became of a pick, after a save that waited for it (a page
// saved clears its lines), unless the page was left meanwhile.
async function sayPick(text) {
  const at = visit;
  await saved();
  if (at === visit) tell(text);
}
const say = () => { if (asking()) note = setTimeout(say, 500); else waiting(true); }; // (not under a question the pick asks)
function changed() {
  told();
  if (picking || reading) { note ||= setTimeout(say, holdLimit.note); return; }
  clearTimeout(note);
  note = 0;
  waiting(false);
}
export const tablePicking = () => picking;
export const pickPending = () => (picking || reading ? Promise.all([picking, reading]) : null);
export const leavePicks = () => { picking = reading = null; lost = false; from = null; visit++; dropAll(); changed(); };
export const pickVisit = () => visit;
// settles is when a pick is in its input: a turn after its answer (ok), and
// after the picks before it; or when it is given up.
const settles = (before, ok) => Promise.race([gone.over, Promise.all([before, ok.then((x) => new Promise((done) => setTimeout(() => done(x && !lost), 0)))]).then((all) => !all.includes(false))]);
// dropAll lets go the picks still on their way: a late answer is not written.
// giveUp says so. (Not that it was not used: a pick that maps an in-force field
// is in the format once the server has written it, and the page then shows it.)
const newGone = () => { const g = {}; g.over = new Promise((r) => { g.end = () => { g.ended = true; r(false); }; }); return g; };
let gone = newGone();
function dropAll() { gone.end(); gone = newGone(); }
function giveUp() {
  dropAll();
  sayPick(`Your pick was not in after ${Math.round(holdLimit.ms / 60_000)} minutes, so the page no longer waits for it. If its input does not show it, pick it again.`);
}
const ended = () => { if (!picking && !reading) lost = false; changed(); };

// losePick: a pick's answer that came after its input was changed is not
// written over the change, and that is said; or, why given, after what the
// input takes was changed.
export function losePick(name, why = "") {
  lost = true;
  sayPick(why ? `Your pick for ${name} was not used: ${why}.` : `${name || "The input"} was changed while your pick for it was being read, so the pick was not used. Pick it again.`);
}

// NOT_TAKEN is losePick's why for an input the page no longer has.
export const NOT_TAKEN = "what is chosen now does not take it";

// pickLanding is whether what runs now is a pick's own write: from its answer
// until the turn it ends in.
let landing = 0;
export const pickLanding = () => landing > 0;

// A choice beside an input that takes the input away takes the picks made in it
// until then away too, though the same choice is made again before they land.
// tookAway(owner, key) is told of it (owner: what stays while the page draws
// its rows again, a block's item or a widget's own object; key: the input, or
// none for all the choice takes); wasAway is whether the pick landing now was
// made before the last such choice, and lostAway says that it was not used. They
// go by when the pick was made, never by the drawing it was made in, so they
// hold as well for a pick written by the row drawn in its place (pickSet).
export const AWAY = "the choice it goes with was changed since";
const away = new WeakMap(); // owner to key to when
let clock = 0, made = 0; // (made: when the pick landing now was)
export function tookAway(owner, key = "") {
  if (!away.has(owner)) away.set(owner, new Map());
  away.get(owner).set(key, ++clock);
}
export const wasAway = (owner, key = "") => pickLanding() && (away.get(owner)?.get(key) || 0) > made;
export function lostAway(owner, key, name) {
  if (!wasAway(owner, key)) return false;
  losePick(name, AWAY);
  return true;
}

// eitherOr is for an input with two forms, each its own keys, of a block's item:
// chose(on, all) as one is chosen (its keys, every form's); lost(k, name) is
// whether a pick landing in k was made before another form was chosen (not used,
// and that said).
export const eitherOr = (item) => ({
  chose(on, all) { for (const k of all) if (!on.includes(k)) tookAway(item, k); },
  lost: (k, name) => lostAway(item, k, name),
});
const lands = (at) => { made = at; landing++; setTimeout(() => { landing--; }, 0); };

// pickFrom is told the input a table or a column is being picked for (kit.js
// menuAt; null: none), for the pick's own copy or read alone. A pick that lands
// over a value typed there meanwhile, with no other section opened, replaces
// it, as it is on the page before any Save; that is said (sayReplaced). A row
// drawn again is the same input: inputOf names it by its place.
// A choice made there meanwhile (v, what was chosen in the menu), a newer pick
// or a source chosen, takes the older pick's place (overtake): a pick once it
// lands, as one canceled or refused is none. The entry the input is on (same)
// is no new choice. A column to vary by, declared first (col:), is a choice
// that lands as a pick does.
let from = null;
export const pickFrom = (el, v = "browse", same = false) => {
  const num = el && el.closest(".num"), picks = /^(browse$|inforce:|col:)/.test(v);
  from = num && picks ? { num, by: v.startsWith("col:") ? "choice" : "pick" } : null;
  if (num && !picks && !same && !/^(more:|$)/.test(v)) for (const p of onTheWay) overtake(p, placeOf(num), "choice");
};
// pickOnBase is whether that input shows the base's value on a sensitivity's
// page: on Base, or not marked as the sensitivity's own (an index strategy's
// fields, a copy of the product's until one changes).
export const pickOnBase = () => /^#\/sensitivity\//.test(location.hash) && ["base", undefined].includes(from?.num.dataset.sens);
const inputOf = (num) => [["data-key", "key"], ["data-part", "part"], ["data-row", "row"], ["data-branch", "branch"]].map(([a, k]) => num.closest(`[${a}]`)?.dataset[k] ?? "").concat(num.dataset.field || "").join("|");
// ownedBy says a list's open row (el) is one item's: {item, has(), name()}. Rows
// alike in two items are told apart by it, and a pick for an item removed
// meanwhile is not used.
const owners = new WeakMap();
export const ownedBy = (el, owner) => owners.set(el, owner);
const ownerOf = (num) => owners.get(num.closest(".item"));
// marks are the marks of an input's row. Two inputs can have one name in a block
// (a renewal rate's Spread and an at-issue rate's): their rows' marks tell them
// apart, there only, as a mark can be words that change.
const marks = (num) => JSON.stringify({ ...num.closest(".row")?.dataset });
const alike = (num) => [...document.querySelectorAll("#main .num")].filter((n) => inputOf(n) === inputOf(num) && ownerOf(n)?.item === ownerOf(num)?.item);
// placeOf is an input as it is told apart when drawn again: twin, whether
// another has its name then; whole is a varied field's own input, not one of its
// rows'.
const placeOf = (num) => ({ at: inputOf(num), owner: ownerOf(num), mark: marks(num), twin: alike(num).some((n) => n !== num), varied: num.closest("[data-varied]")?.dataset.varied, whole: !num.closest("[data-branch], [data-branch-rest]"), name: num.dataset.field || "" });
const samePlace = (a, b) => a.owner?.item === b.owner?.item && a.at === b.at && (!a.twin && !b.twin || a.mark === b.mark);
// (A varied field and a row of it: one replaces the other.)
const covers = (a, b) => samePlace(a, b) || a.owner?.item === b.owner?.item && a.varied !== undefined && a.varied === b.varied && a.whole !== b.whole;
// onTheWay are the picks started from an input and not yet in it, in order,
// each its place, as (what it is once landed, "pick" or "choice") and by (as of
// what has taken its place since).
const onTheWay = new Set();
const overtake = (p, at, by) => { if (covers(at, p)) p.by = by; };
// landsOver takes the place of the picks started before p in its input.
const landsOver = (p) => { for (const old of onTheWay) { if (old === p) return; overtake(old, p, p.as); } };
// stillWanted is whether a pick's answer is to be written: not once its item was
// removed, or another source was chosen for its input, which is said; nor, the
// newer pick being what the input shows, once another was picked there.
function stillWanted(p) {
  if (!p) return true;
  if (p.owner && !p.owner.has()) { p.by = "choice"; losePick(p.name, `${p.owner.name()} was removed`); }
  else if (p.by === "choice") losePick(p.name, "another choice was made there since");
  else if (!p.by) landsOver(p);
  return !p.by;
}
// pickSet is a field's set for a pick in it, asked for as the pick starts. A
// block draws its rows again as one of them changes, and a row drawn before
// writes the block as it was then: the pick is written by the row drawn in its
// place, or, with none, is not used, and that is said. Rows of another drawing
// of the form (form.drawn) are the form's to judge (form.js writes). A set that
// refuses a pick made before a choice beside it changed asks wasAway: the row
// drawn in the place is always the current one.
const sets = new WeakMap();
export const drawnSet = (el, set, form) => sets.set(el, { set, form });
export function pickSet(el, name) {
  const { set, form } = sets.get(el), at = placeOf(el);
  return (x) => {
    if (el.isConnected || form?.drawn && form.drawn() !== form) return set(x);
    const now = [...document.querySelectorAll("#main .num")].filter((n) => sets.get(n)?.form === form && samePlace(placeOf(n), at));
    if (now.length === 1) return sets.get(now[0]).set(x);
    // (An item whose row was closed holds it all the same.)
    if (!now.length && at.owner?.has()) return set(x);
    losePick(name, NOT_TAKEN);
  };
}
export const sayReplaced = (what, where) => sayPick(`The ${what} you picked replaced the ${where}.`);
// choiceReplaced is readingColumn's written where the input shows the column
// while the format reads it, whatever was chosen since.
export const choiceReplaced = () => sayReplaced("column", "choice made there since");
// (Called before the pick's settles: a pick lost is known until that ends.)
// Its place is kept until then (onTheWay), and returned.
function watchTyped(what, ok) {
  if (!from) return null;
  const at = { ...placeOf(from.num), as: from.by };
  from = null;
  onTheWay.add(at);
  let typed = "";
  const heard = (e) => { const num = e.target.closest?.(".num"); if (num && covers(placeOf(num), at)) typed = e.target.value.trim(); };
  document.addEventListener("input", heard, true);
  settles(null, ok).then((used) => {
    document.removeEventListener("input", heard, true);
    onTheWay.delete(at);
    if (used && typed && !at.by) sayReplaced(what, "value typed in " + (at.name || "its input"));
  });
  return at;
}

// readingColumn runs a read of an in-force column just picked (widgets.js
// readColumn) as one of the page's picks: its answer, or nothing once the page
// is left. columnReading is the reads not yet in their inputs, for a save.
// written is for a read that is the write of the file format itself: the
// column is in it whatever was chosen in the input since, so the pick is never
// said to be unused; written is told of such a choice.
export const columnReading = () => reading;
export async function readingColumn(read, written) {
  const at = visit, mine = gone, when = ++clock;
  const answer = read();
  const place = watchTyped("column", answer.then(Boolean, () => false));
  const settled = settles(reading, answer.then(Boolean, () => false));
  reading = settled;
  changed();
  settled.then(() => { if (reading === settled) { reading = null; ended(); } });
  const r = await answer;
  if (at !== visit || mine.ended) return undefined;
  if (r && written && place) { landsOver(place); if (place.by === "choice") written(); }
  else if (r && !stillWanted(place)) return undefined;
  lands(when);
  return r;
}

// heldDraw is draw for a page whose controls hold what they draw (a varied
// field's rows): not while a pick is on its way to one of them, whose answer
// would write over what was typed in the control drawn in its place, nor,
// then, under a menu or a dialog a control opened. It draws once they are done
// (shown: the page is still there), the caret back in its box. A pick has no
// limit of its own, as a slow answer looks like none; a redraw waits for one
// for holdLimit.ms at most from when it is first needed, and then the pick is
// given up.
export const holdLimit = { ms: 300_000, note: 1_000 };
const asking = () => document.querySelector(".kmenu, .kbsheet, dialog[open]");
export function heldDraw(draw, shown) {
  let held = false, needed = false, limit = 0;
  // (Not while the user is answering a dialog of the pick's own.)
  const over = () => { if (asking()) limit = setTimeout(over, 1000); else if (needed && pickPending()) giveUp(); };
  const need = (on) => {
    if (on !== needed) { clearTimeout(limit); if (on) limit = setTimeout(over, holdLimit.ms); }
    needed = on;
  };
  const land = async () => {
    while (pickPending() || asking()) await (pickPending() || new Promise((r) => setTimeout(r, 100)));
    held = false;
    const wanted = needed && shown();
    need(false);
    if (!wanted) return;
    const box = document.activeElement, field = box?.closest?.("[data-key]");
    const at = field && box.matches("input[type=text]") && [box.selectionStart, box.selectionEnd];
    draw();
    if (!at || box.isConnected) return;
    const same = [...document.querySelectorAll(`[data-key="${CSS.escape(field.dataset.key)}"] input[type=text]`)].find((x) => x.getAttribute("aria-label") === box.getAttribute("aria-label"));
    if (same) { same.focus(); same.setSelectionRange(...at); }
  };
  const redraw = () => {
    if (!pickPending()) return draw();
    need(true);
    if (!held) { held = true; land(); }
  };
  redraw.drop = () => need(false); // the page was drawn meanwhile
  return redraw;
}

// tableIntoModel is a table file just picked (absolute; nothing for none)
// as the model reads it: the file itself inside the model's folder, else its
// copy in the model's tables folder (POST /api/tables/pick), said once.
// Nothing when it could not be copied (the banner says why and that the
// input, name, still uses the table it has, uses; amber for what the file
// is, red for one that cannot be found or read) or the page that asked (at) was left meanwhile: nothing
// is said or set on the next one.
export async function tableIntoModel(p, { at = visit, name = "", uses = "" } = {}) {
  if (!p || at !== visit) return undefined;
  const mine = gone, when = ++clock;
  let failed = null;
  const asked = api.tablePick(p).catch((e) => { failed = e; return null; });
  const place = watchTyped("table", asked.then((r) => !!r && !r.refused));
  const settled = settles(picking, asked.then((r) => !!r && !r.refused));
  picking = settled;
  changed();
  settled.then(() => { if (picking === settled) { picking = null; ended(); } });
  const r = await asked;
  if (at !== visit || mine.ended) return undefined;
  if (!r) { sayFailed(failed); return undefined; }
  modelRoot = r.root || "";
  if (r.refused) {
    const kept = /\.csv$/i.test(uses) ? String(uses).replace(/\\/g, "/").replace(/^(\.\.?\/)+/, "") : "";
    sayPick(r.refused + (name && kept ? ` ${name} still uses ${kept}.` : ""));
    return undefined;
  }
  if (r.words) toast(r.words, "", 9000);
  if (!stillWanted(place)) return undefined;
  lands(when);
  return r.file;
}

// inModel is whether the path p is in the open model's folder (known once a
// table has been picked).
export const inModel = (p) => !!modelRoot && relTo(modelRoot, p) !== p;
