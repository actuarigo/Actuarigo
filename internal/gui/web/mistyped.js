// Text a number box could not read, kept while its page is open: leaving
// the section, or a redraw, takes the box away, not what was typed in it.
// Back on the page the text is typed into its box again (its own error
// shows); until it is corrected or let go, Save is refused (shell.js
// canSave, refuse). This module imports nothing: the kit, the form and the
// shell all use it.

// The page's own live messages on text it can't read. They say what was
// typed; the note of a value the last save refused (doc.js refusedNote:
// "Must be a whole number. 0.5 is not saved…") does not, and never refuses
// Save: the value may be corrected since.
// (A rate outside the only range its key takes is not put on the page
// either: mortality.js.)
const MESSAGE = /^(Must be (a (number|date|whole number)\b.*|between -1 and 1|blank beside a list) — you typed |Not a number: this value is not saved\.)/;
const messageOf = (el) => (el.matches("input") ? el.title : el.textContent.trim());

// messages are the live ones on screen under root. (A box with a draft of
// its own, form.js bindNumber, answers for itself.)
// whyOf is a message as the end of a sentence on the text: "is not a
// number", "must be between -1 and 1"; howOf how to type it, when a box says so
// ("… is not saved. Type 1.2 for one number, or 1, 2 for two.").
const whyOf = (message) => { const m = /^Must (be .*) — you typed /.exec(message); return !m || /^be a number\b/.test(m[1]) ? "is not a number" : "must " + m[1]; };
const howOf = (message) => { const m = /^Not a number: this value is not saved\. (.)(.*)\.$/.exec(message); return m ? ": " + m[1].toLowerCase() + m[2] : ""; };
export const messages = (root) => [...root.querySelectorAll(".errtext, [data-sens-result], input.invalid[title]")]
  .filter((el) => !el.closest("[data-number-draft]") && el.getClientRects().length && MESSAGE.test(messageOf(el)));

// Each item is one box's text: where it was typed (route, page, name), the
// box now (or as last drawn), and how to find it drawn again (place: the
// rows and fields around it and its label; n: which of the count alike).
// Rows alike are told apart by their order alone, so a change to the rows
// (rowClicked) moves n with the row, or leaves place null: no box is known
// to be the text's any more, and it is never typed into another's.
let items = [];
let page = null, restoring = false;

const ROWS = ["key", "part", "row", "branch", "varied", "line", "list", "field", "range", "col"];
const placeOf = (box) => {
  const at = [box.getAttribute("aria-label") || box.placeholder || ""];
  for (let el = box; el && el !== page.root; el = el.parentElement) for (const k of ROWS) if (el.dataset[k]) at.push(k + "=" + el.dataset[k]);
  return at.join("|");
};
const boxesAt = (place) => [...page.root.querySelectorAll("input")].filter((x) => placeOf(x) === place);
const keysOf = (box) => {
  const keys = [];
  for (let el = box; el && el !== page.root; el = el.parentElement) if (el.dataset.key) keys.push(el.dataset.key);
  return keys;
};
const here = () => location.hash.split("?")[0];

const inputsIn = (el) => [...el.querySelectorAll("input[type=text]")];
// saidBy is the nearest element around the box holding a message on its
// text (the row, the cell), null for none.
const saidBy = (box, said) => {
  for (let el = box.parentElement; el && said.length; el = el === page.root ? null : el.parentElement) if (said.some((m) => el.contains(m))) return el;
  return null;
};
// unread is the box's own message saying its text can't be read ("": it
// can). A list's message names one of its numbers, and carries the whole
// text it is about (data-list-text). One about the
// same text in another box, nearer to that one, is not its own.
function unread(box) {
  const text = box.value.trim();
  if (text === "" || box.closest("[data-number-draft], [data-table-page-of], .ksheet")) return "";
  const live = messages(page.root);
  const said = live.filter((el) => !el.matches("input") && (el.dataset.listText !== undefined ? el.dataset.listText.trim() === text : messageOf(el).endsWith("you typed " + text)));
  const at = saidBy(box, said);
  if (at && !inputsIn(at).some((x) => x !== box && x.value.trim() === text && saidBy(x, said) !== at)) return messageOf(said.find((m) => at.contains(m)));
  return live.includes(box) ? messageOf(box) : "";
}

function drop(gone) {
  items = items.filter((x) => !gone.includes(x));
  if (gone.length && !items.length) page.settled();
}

// note keeps or lets go of the text of a box just typed in.
function note(box, event) {
  const was = items.find((x) => x.box === box);
  const message = unread(box);
  if (!message) return was && drop([was]);
  const why = /— you typed /.test(message) && !message.endsWith("you typed " + box.value.trim()) ? "is not a list of numbers" : whyOf(message);
  if (was) { was.text = box.value; was.event = event; was.why = why; was.how = howOf(message); return; }
  const place = placeOf(box);
  const alike = boxesAt(place);
  items.push({ box, text: box.value, why, how: howOf(message), event, route: here(), page: page.title(), name: box.getAttribute("aria-label") || "", keys: keysOf(box), place, n: alike.indexOf(box), count: alike.length });
  page.kept();
}

// rowClicked notes a click that removes, moves or adds a row, before the
// page acts on it; rowChanged applies it once the row is gone or redrawn (a
// removal may ask first).
const ROW = "tr, .rrow, .sb-row, .cvpart, .item, .kgroup";
let change = null;
function rowClicked(e) {
  change = null;
  const b = items.length && e.target.closest?.("button");
  if (!b || !page.root.contains(b)) return;
  const word = b.getAttribute("aria-label") || b.textContent;
  if (/^(\+|add\b)/i.test(b.textContent.trim())) { change = { add: true }; return; }
  const row = b.closest(ROW);
  if (!row) return;
  if (/^(remove|merge)\b/i.test(word)) change = { row, gone: items.filter((x) => row.contains(x.box)), after: items.filter((x) => !row.contains(x.box)).map((x) => {
    const inRow = inputsIn(row).filter((i) => placeOf(i) === x.place);
    return { x, count: inRow.length, before: inRow.filter((i) => i.compareDocumentPosition(x.box) & Node.DOCUMENT_POSITION_FOLLOWING).length };
  }) };
  else if (/^move\b/i.test(word)) change = { row, lost: items.filter((x) => row.parentElement.contains(x.box)) };
}
function rowChanged() {
  if (!change || change.add || change.row.isConnected) return;
  const { gone, after, lost } = change;
  change = null;
  for (const x of lost || []) x.place = null;
  for (const { x, count, before } of after || []) { x.count -= count; x.n -= before; }
  if (gone) drop(gone);
}

// restore types the text again into each box drawn in place of its own.
const waiting = () => items.filter((x) => x.place !== null && x.route === here() && !x.box.isConnected);
function restore() {
  rowChanged();
  for (const x of waiting()) {
    const alike = boxesAt(x.place);
    if (alike.length > x.count && change?.add) x.count = alike.length; // added at the end
    if (alike.length !== x.count) { if (alike.length) setTimeout(() => { if (waiting().includes(x) && boxesAt(x.place).length) x.place = null; }, 0); continue; }
    const box = alike[x.n];
    if (!box || box.disabled) continue;
    x.box = box;
    box.value = x.text;
    // (A box drawn just now may place its message a moment later.)
    restoring = true;
    try {
      box.dispatchEvent(new Event("input", { bubbles: true }));
      if (x.event === "change") box.dispatchEvent(new Event("change", { bubbles: true }));
    } finally { restoring = false; }
    setTimeout(() => { if (box.isConnected && items.includes(x)) note(box, x.event); }, 0);
  }
}

// watch(p) starts it on the page's root: p {root, title() the page's name,
// kept() on text newly kept, settled() once none is}.
export function watch(p) {
  page = p;
  for (const event of ["input", "change"]) {
    p.root.addEventListener(event, (e) => { if (!restoring && e.target.matches?.("input[type=text]")) note(e.target, event); });
  }
  document.addEventListener("click", rowClicked, true);
  p.root.addEventListener("drop", (e) => { const row = e.target.closest?.(ROW); change = row ? { row, lost: items.filter((x) => row.parentElement.contains(x.box)) } : null; }, true);
  new MutationObserver(() => { if (items.length) restore(); }).observe(p.root, { childList: true, subtree: true });
}

// forget lets go of the text in a field (a key, or an element around the
// box): the user picked something else for it. True when there was any.
export function forget(of) {
  const gone = items.filter((x) => (typeof of === "string" ? x.keys.includes(of) : of.contains(x.box)));
  if (gone.length) drop(gone);
  return gone.length > 0;
}
export const forgetAll = () => { if (items.length) drop(items); };

// itemsMoved: an item with a page of its own (its route's last number) was
// removed (gone) or copied from that page. Its text goes with it; the pages
// after it are other items' now, so text on them has no box.
export function itemsMoved(gone) {
  const at = here(), path = at.split("/"), n = path.length - 1; // n: the item's number
  if (gone) drop(items.filter((x) => x.route === at));
  for (const x of items) {
    const to = x.route.split("/");
    if (/^\d+$/.test(to[n] || "") && Number(to[n]) > Number(path[n]) && path.every((part, i) => i === n || to[i] === part)) { x.place = null; x.route = at; }
  }
}

// silent are the texts on screen whose box alone says, by its tint and its
// tooltip, that they are not saved (a grid's cell, typed or pasted): a
// refused Save says it in words.
const silent = () => {
  const live = messages(page.root);
  return live.filter((el) => el.matches("input") && !live.some((m) => m !== el && !m.matches("input") && el.parentElement.contains(m)))
    .map((box) => ({ box, text: box.value, name: box.getAttribute("aria-label") || "", page: page.title(), why: whyOf(messageOf(box)), how: howOf(messageOf(box)) }));
};
// onScreen are the texts whose boxes are on screen, those said beside the
// box as well, in the page's order: a refused Save names them at the top.
export const onScreen = () => {
  const quiet = silent();
  const kept = items.filter((x) => x.box.isConnected && x.box.getClientRects().length && x.box.value === x.text && !quiet.some((q) => q.box === x.box));
  return [...quiet, ...kept].sort((a, b) => (a.box.compareDocumentPosition(b.box) & Node.DOCUMENT_POSITION_FOLLOWING ? -1 : 1));
};

// away are the texts kept whose box is not on screen: a box may have been
// set since by the page itself, which lets its text go.
export function away() {
  drop(items.filter((x) => x.box.isConnected && x.box.value !== x.text));
  return items.filter((x) => !x.box.isConnected || !x.box.getClientRects().length);
}
// noBox: of these, the texts with no box to go back to, let go of.
export function noBox(xs) {
  const gone = xs.filter((x) => x.place === null || x.route === here());
  drop(gone);
  return gone;
}
// shownAgain waits for the boxes of route, up to two seconds after it is
// asked for, and brings the first into view.
export async function shownAgain(route) {
  const missing = () => away().filter((x) => x.route === route);
  for (let i = 0; i < 40 && here() === route && missing().length; i++) await new Promise((r) => setTimeout(r, 50));
  items.find((x) => x.route === route && x.box.isConnected)?.box.scrollIntoView({ block: "center" });
}
