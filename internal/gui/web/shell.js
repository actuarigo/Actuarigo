// shell.js: the shell: the hash router (the bar's menus are menus.js), the
// header strip (breadcrumb, file name, the Advanced switch, Save, Done,
// unsaved changes), the left rail (the index: search, the product's name
// and type, the section links, SPEC_UI_v2 §3), the page frame (frame: the
// nav control and crumb, the title, the body, the footer with Save, the
// strip's controls moved into it) and the banners. Leaving a page with unsaved
// changes (a tab, the breadcrumb, Back) asks to save them first. Pages register with
// pages.register(name, render) and get the shell to draw into; app.js loads
// the pages and starts the router.

import { api, setErrorHandler, setCautionHandler } from "./api.js";
import { h, switchInput, fill, modal, button, closeModals, saving } from "./ui.js";
import { tablePicking, columnReading, pickPending, pickVisit, leavePicks, onPicks } from "./picker.js";
import { menus } from "./menus.js";
import { shortcuts } from "./shortcuts.js";
import { menuAt } from "./kit.js";
import { messages, watch, away, noBox, shownAgain, onScreen, forgetAll } from "./mistyped.js";

const $ = (id) => document.getElementById(id);

// ---- Advanced: persisted per viewer; in the strip on a page that offers it
let advanced = false;
try { advanced = localStorage.getItem("actuarigo.advanced") === "1"; } catch (e) { /* private window */ }
const advListeners = new Set();
$("advSwitch").append(switchInput("Advanced", advanced, (on) => {
  advanced = on;
  try { localStorage.setItem("actuarigo.advanced", on ? "1" : "0"); } catch (e) { /* not kept */ }
  advListeners.forEach((f) => f(on));
}));

// ---- banners ------------------------------------------------------------
// Messages come in the page's words from the server (EM_1, messagewords.go):
// the banners say them as they are.
function banner(kind, title, items, opts) {
  const box = h("div", { class: "banner " + kind, role: kind === "bad" ? "alert" : "status" },
    h("button", { type: "button", class: "x", "aria-label": "Dismiss", onclick: () => box.remove() }, "✕"),
    h("strong", { text: title }),
    items && items.length ? h("ul", {}, items.map((it) => h("li", {}, typeof it === "string" ? it : it))) : null);
  if (opts && opts.replace !== false) fill($("banners"), box);
  else $("banners").append(box);
  if (quiet && quiet.isConnected) $("banners").append(quiet); // (last: a refused save is read first)
  return box;
}
setErrorHandler((e) => banner("bad", e.message));
setCautionHandler((text) => banner("warn", text));

// fileBanner(kind, path, title, items, refused): a save's banner about
// one file (the document kind and path it names), in place of any earlier
// one about that file. It lasts until that file next saves and loads
// (clearFile); one saying the file does not load also goes when the page
// moves and the file loads (recheckFiles). refused: the save was not made,
// so the banner stays until a save is.
function fileBanner(kind, path, title, items, refused) {
  clearFile(path);
  const box = banner("bad", title, items);
  box.dataset.saveFile = path;
  box.dataset.saveKind = kind;
  if (refused) box.dataset.saveRefused = "1";
  return box;
}

// clearFile takes away the banners about the file at path.
function clearFile(path) {
  for (const b of $("banners").querySelectorAll("[data-save-file]")) if (b.dataset.saveFile === path) b.remove();
}

// recheckFiles reads each file a banner is about again and takes the
// banner away when the file loads now.
async function recheckFiles() {
  for (const b of [...$("banners").querySelectorAll("[data-save-file]:not([data-save-refused])")]) {
    const d = await api.doc(b.dataset.saveKind, b.dataset.saveFile, "", true).catch(() => null);
    if (d && d.exists && !(d.errors && d.errors.length)) b.remove();
  }
}

// ---- the run panel -------------------------------------------------------
// #runpanel, along the bottom of every page (index.html, after the main
// area, so its buttons come after it in the tab order; sticky, so no
// content hides under it): the run going on, or the last one. The app's
// one poller of the run status (api.runStatus) follows it while a run is in
// progress. One line: "Running <projection> · <progress> · <elapsed>", with
// a queue's "Queue: A, then B", Stop and Show log; or how the last run
// ended (done in, with Open results and the server's run line, the build
// that made the run and when, CL2a; a valuation's "with <n> things
// not calculated"; stopped; didn't finish; a queue's runs
// that didn't run), with Show log and ✕ (hidden until the next run). Show
// log opens the log under it, 200 px, following its end while it grows;
// open or closed is kept for the app's session (in memory), collapsed until
// opened. Esc in the open log closes it. A page's Check result, or its Run
// refused, shows above the line (runPanel.notice). The projection is the
// row whose run file is the status's run_file.
//
// A page that starts a run calls runPanel.follow(); runPanel.onStatus(fn)
// tells fn every status read (Home's rows), and runPanel.status() is the
// last one read.
const PROGRESS_MAX = 80;
const rp = { st: null, log: "", seq: null, since: 0, instance: null, open: false, closedSeq: null, notice: null, timer: null, rows: [], rowsSeq: null, listeners: new Set(), first: null };

// runName names the status's projection: its row in the model's
// projections, else its run file's name.
function runName(runFile) {
  const p = rp.rows.find((q) => q.run_file === runFile);
  return p ? p.name : (runFile || "").split(/[\\/]/).pop().replace(/\.ya?ml$/, "") || "The projection";
}

// whyLink leads to the Home card of the projection named, which says why
// its run failed: the panel says only that it didn't run (a message is
// shown once, EM_1).
const whyLink = (name) => h("a", { href: "#/home?s=" + encodeURIComponent("home-row-" + name), "data-why-run": name, text: "See why" });

// progressOf: the log's last non-empty line, at most PROGRESS_MAX
// characters.
function progressOf(log) {
  const lines = log.split("\n").map((l) => l.trim()).filter(Boolean);
  const last = lines.length ? lines[lines.length - 1] : "";
  return last.length > PROGRESS_MAX ? last.slice(0, PROGRESS_MAX - 1) + "…" : last;
}

// runMeter is the run's progress as the log says it (SPEC_UI_v2 §5):
// the last "N%" the log writes (null: not said, the bar moving), the time
// left from the elapsed time at that share, and the scenarios the run
// projects ("scenarios   12, from …").
const seconds = (d) => { let t = 0; for (const [, n, u] of String(d || "").matchAll(/([\d.]+)(h|ms|m|s)/g)) t += Number(n) * ({ h: 3600, m: 60, s: 1, ms: 0.001 })[u]; return t; };
function runMeter(log, elapsed) {
  const pcts = [...log.matchAll(/(\d{1,3}(?:\.\d+)?)\s?%(?!\s*a year)/g)].map((x) => Number(x[1])).filter((x) => x >= 0 && x <= 100);
  const pct = pcts.length ? pcts[pcts.length - 1] : null;
  const sc = /^scenarios\s+(\d+)/m.exec(log) || /(\d+) scenarios\b/.exec(log);
  const t = seconds(elapsed);
  const left = pct && pct > 0 && pct < 100 && t > 0 ? Math.round((t * (100 - pct)) / pct) : null;
  const leftText = left === null ? "" : left >= 60 ? `${Math.floor(left / 60)}m ${left % 60}s left` : `${left}s left`;
  return { pct, left: leftText, scenarios: sc ? Number(sc[1]) : null };
}
// logLines draws the log, warnings amber and errors red.
function logLines(log) {
  return log.split("\n").flatMap((l, i, a) => {
    const cls = /^\s*warning\b/i.test(l) ? "lw" : /\b(error|failed|refused)\b/i.test(l) ? "le" : null;
    const line = cls ? h("span", { class: cls, text: l }) : document.createTextNode(l);
    return i < a.length - 1 ? [line, document.createTextNode("\n")] : [line];
  });
}

const logBox = h("pre", { class: "rplog", id: "runpanel-log", tabindex: "0", "aria-label": "Run log",
  onkeydown: (e) => { if (e.key === "Escape") { rp.open = false; drawPanel(); $("runpanel-toggle")?.focus(); } } });

function drawPanel() {
  const box = $("runpanel");
  const st = rp.st;
  const seen = st && st.started && rp.closedSeq !== st.seq;
  const notice = rp.notice ? h("div", { class: "rpnotice " + rp.notice.kind, id: "runpanel-notice", role: rp.notice.kind === "bad" ? "alert" : "status" },
    h("button", { type: "button", class: "x link", "aria-label": "Dismiss", onclick: () => { rp.notice = null; drawPanel(); } }, "✕"),
    rp.notice.node) : null;
  if (!seen && !notice) { box.classList.add("hidden"); box.replaceChildren(); return; }
  box.classList.remove("hidden");
  if (!seen) { fill(box, notice); return; }
  const reportingJob = st.kind === "period" || st.kind === "period_verify" || st.kind === "valuation";
  const name = reportingJob ? st.name : runName(st.run_file);
  const toggle = button(rp.open ? "Hide log ▾" : "Show log ▴", () => { rp.open = !rp.open; drawPanel(); if (rp.open) logBox.focus(); }, "link", { id: "runpanel-toggle", "aria-expanded": rp.open ? "true" : "false", "aria-controls": "runpanel-log" });
  const close = button("✕", () => { rp.closedSeq = st.seq; rp.open = false; drawPanel(); }, "link rpclose", { id: "runpanel-close", "aria-label": "Hide the run panel until the next run", title: "Hide until the next run" });
  const q = st.queue;
  let line, extra = [];
  if (st.running) {
    // A valuation's job: its step in the page's words, from the server
    // (12-01 N09); the log keeps the detail.
    const progress = reportingJob ? st.step || "" : progressOf(rp.log);
    const rest = q && q.active ? q.runs.slice(q.done).map(runName) : [];
    const meter = runMeter(rp.log, st.elapsed);
    line = [h("strong", { class: "rprun", text: "Running " + name }),
      meter.pct === null ? h("span", { class: "rpmeter unknown", role: "progressbar", "aria-label": "Progress" }, h("i"))
        : h("progress", { class: "rpmeter", max: 100, value: meter.pct, "aria-label": "Progress" }),
      meter.pct !== null ? h("span", { class: "rppct", text: Math.round(meter.pct) + "%" }) : null,
      meter.left ? h("span", { class: "rpleft", text: meter.left }) : null,
      meter.scenarios ? h("span", { class: "rpscen", text: meter.scenarios + (meter.scenarios === 1 ? " scenario" : " scenarios") }) : null,
      h("span", { class: "rpprogress", text: [progress, st.elapsed].filter(Boolean).join(" · ") }),
      rest.length > 1 ? h("span", { class: "muted", id: "runpanel-queue", text: "Queue: " + rest.slice(0, -1).join(", ") + ", then " + rest[rest.length - 1] }) : null,
      h("span", { class: "grow" }),
      button("Stop", () => api.stopRun(), "small", { id: "runpanel-stop" }), toggle];
  } else {
    let state;
    // A queue's last run that failed is listed with the others under the
    // line, which then counts the runs.
    const lastFailed = q && st.error && q.failed.some((f) => f.run_file === st.run_file);
    if (lastFailed && !st.stopped) state = h("span", { "data-state": "queue" }, h("strong", { text: "Queue" }), ` done: ${q.done - q.failed.length} of ${q.total} ran`);
    // A file a valuation's run names that cannot be found or read: the
    // one stop (VP3a, P10), said as the file.
    else if (st.error && st.file_error) state = h("span", { class: "rpbad", "data-state": "failed", "data-file-error": "", text: `${name} didn't run: ${st.error}` });
    else if (st.error && reportingJob) state = h("span", { class: "rpbad", "data-state": "failed", text: `${name} didn't finish: ${st.error}` });
    else if (st.error) state = h("span", { class: "rpbad", "data-state": "failed" }, `${name} didn't run · `, whyLink(name));
    else if (st.stopped) state = h("span", { class: "rpwarn", "data-state": "stopped", text: `${name} stopped: ${st.stopped}` });
    // A valuation's close signed off: not run and no failure (VP3a): the
    // server's quiet words and the way forward.
    else if (st.quiet_note) state = h("span", { class: "muted", "data-state": "quiet" }, h("strong", { text: name }), ` · ${st.quiet_note} `,
      st.quiet_href ? h("a", { href: st.quiet_href, id: "runpanel-quiet-link", text: st.quiet_link }) : null);
    // A valuation's run that left things not calculated ends done, with
    // the server's words for them (VP3a, P10: not a failure, not red).
    else if (st.out) state = [h("span", { class: "rpdot", "aria-hidden": "true" }), h("span", { "data-state": "done" }, h("strong", { text: name }), ` done in ${st.elapsed}`,
      st.done_note ? h("span", { "data-done-note": "", text: ", " + st.done_note }) : null),
      h("a", { href: st.result_href || "#/outputs/run/" + encodeURIComponent(st.out), id: "runpanel-results", text: "Open results" }),
      // The build that made the run and when, in the server's words (CL2a).
      st.ran_with ? h("span", { class: "muted", id: "runpanel-ran-with", text: st.ran_with }) : null];
    else state = h("span", { class: "rpbad", "data-state": "failed", text: `${name} didn't run` });
    line = [state, h("span", { class: "grow" }), toggle, close];
    // A queue's runs that failed, but the last, which the line says.
    if (q) extra = q.failed.filter((f) => lastFailed || !(st.error && f.run_file === st.run_file))
      .map((f) => h("div", { class: "rpbad rpfailed", "data-failed": runName(f.run_file) }, `Didn't run: ${runName(f.run_file)} · `, whyLink(runName(f.run_file))));
  }
  // The log follows its end, unless the user has scrolled up in it.
  const atEnd = !logBox.isConnected || logBox.scrollTop + logBox.clientHeight >= logBox.scrollHeight - 4;
  const top = logBox.scrollTop;
  if (logBox.textContent !== rp.log) fill(logBox, ...logLines(rp.log));
  box.classList.toggle("open", rp.open);
  // Drawn again every read: the focus stays on the button it was on.
  const focused = box.contains(document.activeElement) ? document.activeElement.id : "";
  fill(box, notice, h("div", { class: "rpbar", id: "runpanel-bar", "data-running": st.running ? "yes" : "no", "data-seq": String(st.seq) }, ...line.flat()), ...extra, rp.open ? logBox : null);
  if (rp.open) logBox.scrollTop = atEnd ? logBox.scrollHeight : top;
  if (focused && document.activeElement !== $(focused)) $(focused)?.focus();
}

// readStatus reads the status once: the log from where it was, from the
// start for a new run (seq), and the model's projections again when the
// run is one not seen before. One read at a time: a read asked for while
// one is going on is that one.
let reading = null;
function readStatus() {
  reading ||= readOnce().finally(() => { reading = null; });
  return reading;
}
function useRunInstance(instance) {
  if (!instance || instance === rp.instance) return false;
  Object.assign(rp, { instance, st: null, seq: null, since: 0, log: "", closedSeq: null, rows: [], rowsSeq: null });
  return true;
}
async function readOnce() {
  const { since, instance } = rp;
  const st = await api.runStatus(since).catch(() => null);
  if (!st) return null;
  // A job accepted on a restarted server may have overtaken this request.
  if (instance !== rp.instance && st.instance !== rp.instance) return readOnce();
  if (useRunInstance(st.instance) && since) return readOnce();
  if (rp.st && st.seq < rp.st.seq) return null;
  if (st.seq !== rp.seq) {
    if (rp.seq !== null || rp.since) {
      // A new run (or the next of a queue): its log from the start.
      rp.seq = st.seq;
      rp.since = 0;
      rp.log = "";
      return readOnce();
    }
    rp.seq = st.seq;
  }
  rp.log += st.log;
  rp.since = st.next;
  const known = (f) => !f || rp.rows.some((q) => q.run_file === f);
  if (rp.rowsSeq !== st.seq && (!known(st.run_file) || (st.queue && !st.queue.runs.every(known)))) {
    rp.rowsSeq = st.seq;
    const list = await api.projections(true).catch(() => null);
    if (list) rp.rows = list.projections || [];
  }
  rp.st = st;
  drawPanel();
  rp.listeners.forEach((f) => f(st));
  return st;
}

export const runPanel = {
  // follow follows the run going on until it ends (a page started one).
  follow(accepted) {
    rp.notice = null;
    useRunInstance(accepted?.instance);
    // The server has accepted a new job. Do not show the previous job's
    // completion while the first status response for this one is in flight.
    if (accepted && (!rp.st || accepted.seq > rp.st.seq)) {
      rp.log = "";
      rp.st = { started: true, running: true, seq: accepted.seq, kind: accepted.kind, name: accepted.label };
      drawPanel();
      rp.listeners.forEach((f) => f(rp.st));
    }
    if (rp.timer) return;
    const tick = async () => {
      const st = await readStatus();
      rp.timer = st && !st.running ? null : setTimeout(tick, 500);
    };
    rp.timer = setTimeout(tick, 0);
  },
  // status(): the last status read (the first read's, once it is in).
  status: () => (rp.st ? Promise.resolve(rp.st) : rp.first),
  get running() { return !!(rp.st && rp.st.running); },
  onStatus(fn) { rp.listeners.add(fn); return () => rp.listeners.delete(fn); },
  // notice(kind, node): a Check result ("ok") or a refusal ("bad") above
  // the line; null clears it.
  notice(kind, node) { rp.notice = kind ? { kind, node } : null; drawPanel(); },
  // open(on): Show log or Hide log.
  open(on) { rp.open = !!on; drawPanel(); },
};
// The status as the app starts: a run going on is followed, a last run
// shown.
rp.first = readStatus().then((st) => { if (st && st.running) runPanel.follow(); return st; });

// ---- dirty state --------------------------------------------------------
let dirty = false;
let editGeneration = 0;
let dirtySent = null; // the mark last sent to the server (api.unsaved), null before the first
// title is the page's title, the server's (GET /api/state's title, CL3
// item 1): "<model> — Actuarigo", or "Actuarigo" with no model open; read
// on each route, so it follows the model through open, new and switch.
let title = "Actuarigo";
function setDirty(on) {
  if (on) editGeneration++;
  dirty = !!on;
  if (!on) forgetAll();
  tellUnsaved();
  $("unsaved").classList.toggle("hidden", !dirty);
  document.title = (dirty ? "• " : "") + title;
}
// tellUnsaved tells the server what closing the desktop window would lose, as
// beforeunload does a browser: a pick on its way to its input too.
function tellUnsaved() {
  const on = unsaved();
  if (dirtySent !== on) { dirtySent = on; api.unsaved(on).catch(() => {}); }
}
// sayQuiet is the page's one quiet line about picks: why a save that waited for
// one was not made (save), what became of it (pick), or, with neither, that one
// is being read (wait). Each says its part again in place of what it said
// before; another pick started, or a page saved, takes the first two away, as
// the user's × does.
const parts = { save: "", pick: "", wait: "" };
let quiet = null, picksOn = false;
function sayQuiet(part, text) {
  if (quiet && !quiet.isConnected) parts.save = parts.pick = "";
  parts[part] = text;
  quiet?.remove();
  const line = [parts.save, parts.pick].filter(Boolean).join(" ") || parts.wait;
  quiet = line ? banner(parts.pick ? "warn" : "info", line, null, { replace: false }) : null;
}
const saidOver = () => { sayQuiet("save", ""); sayQuiet("pick", ""); };
onPicks({ changed: () => {
  tellUnsaved();
  const on = !!pickPending();
  if (on && !picksOn) saidOver();
  picksOn = on;
}, waiting: (on) => sayQuiet("wait", on ? "Reading the table or column you picked. You can go on working: what you type is kept." : ""),
saved: () => pageSaved(), say: (text) => sayQuiet("pick", text) });
window.addEventListener("beforeunload", (e) => {
  const before = pendingSave;
  leaveBox(); // (what it asks the server for has not been answered)
  if (unsaved() || pendingSave !== before) { e.preventDefault(); e.returnValue = ""; }
});

// ---- outside links ------------------------------------------------------
// A link to an address that is not the program's own opens in the system
// browser (api.openLink), never in the page: in the desktop window it
// would replace the program with no way back. The browser does the same.
document.addEventListener("click", (e) => {
  const a = e.target instanceof Element ? e.target.closest("a[href]") : null;
  if (!a || e.defaultPrevented) return;
  const u = new URL(a.href, location.href);
  if (u.origin === location.origin || !["http:", "https:", "mailto:"].includes(u.protocol)) return;
  e.preventDefault();
  api.openLink(u.href).catch(() => {});
});

// ---- the index's magnifier and the nav control (SPEC_UI_v2 §3, D1) -----
const svg = (paths, attrs) => {
  const el = document.createElementNS("http://www.w3.org/2000/svg", "svg");
  el.setAttribute("viewBox", "0 0 24 24");
  for (const [k, v] of Object.entries({ fill: "none", stroke: "currentColor", "stroke-linecap": "round", "stroke-linejoin": "round", ...attrs })) el.setAttribute(k, v);
  el.setAttribute("aria-hidden", "true");
  el.innerHTML = paths;
  return el;
};
const magnifier = () => svg('<circle cx="10.5" cy="10.5" r="6.5"/><line x1="15.5" y1="15.5" x2="21" y2="21"/>', { "stroke-width": "2.4" });

// The app's own place in the history: each route's index (history.state.i)
// and the furthest one reached, so forward is dimmed when there is none.
const hist = { i: 0, max: 0 };
function noteHistory() {
  const st = history.state;
  if (st && typeof st.i === "number") { hist.i = st.i; return; }
  hist.i = hist.max = hist.i + 1;
  history.replaceState({ ...(st || {}), i: hist.i }, "");
}
const navHalves = {};
function drawNav() {
  if (navHalves.back) navHalves.back.classList.toggle("dis", hist.i <= 1 && !prevHash);
  if (navHalves.fwd) navHalves.fwd.classList.toggle("dis", hist.i >= hist.max);
  navHalves.back?.classList.toggle("on", !navHalves.back.classList.contains("dis"));
  navHalves.fwd?.classList.toggle("on", !navHalves.fwd.classList.contains("dis"));
}
// navControl is D1: one gray well, the live half raised; back goes to the
// previous page in the history, forward is dimmed when there is none.
function navControl() {
  const half = (dir, path, label) => h("button", { type: "button", class: "navh", "aria-label": label, "data-nav": dir,
    onclick: (e) => { if (e.currentTarget.classList.contains("dis")) return; dir === "back" ? history.back() : history.forward(); } },
  svg(path, { "stroke-width": "2.8" }));
  navHalves.back = half("back", '<path d="M15 5l-7 7 7 7"/>', "Back");
  navHalves.fwd = half("fwd", '<path d="M9 5l7 7-7 7"/>', "Forward");
  const el = h("div", { class: "nav", id: "page-nav" }, navHalves.back, navHalves.fwd);
  drawNav();
  return el;
}

// unframe puts the strip's controls back and hides the frame.
function unframe() {
  if (!document.body.classList.contains("framed")) return;
  document.body.classList.remove("framed");
  const strip = $("strip");
  const save = $("btnSave");
  strip.insertBefore($("unsaved"), save.parentNode === strip ? save : $("btnDone"));
  strip.insertBefore($("stripActions"), $("btnDone"));
  strip.insertBefore($("advSwitch"), $("btnDone"));
  strip.insertBefore(save, $("btnDone"));
}

// ---- the shell pages draw into -------------------------------------------
// saveFn saves the page (true once saved); docName names what it saves,
// for the question asked on leaving.
let saveFn = null, doneFn = null, docName = "", saveLabel = "Save";

// Serialize the open document's whole save, including table writes. Each
// caller gets its own result. A failure must not poison the next request.
let pendingSave = null;
function queueSave(write) {
  saving(); // what is saved is what the box holds from here on
  const result = (pendingSave || Promise.resolve()).then(write);
  const clear = () => { if (pendingSave === done) pendingSave = null; };
  const done = result.then(clear, clear);
  pendingSave = done;
  return result;
}
// queuePageSave queues the page's own save (Save, Done, Save as…, before a
// run), which writes what its fields hold: it waits for a table or a column
// just picked. A control that writes at once (queueSave) has nothing to do
// with the pick and never waits for it.
// It waits for the columns being read as it is asked for before it takes its
// place in the queue: what a pick writes itself (the in-force format, a name)
// is queued whenever the pick gets to it, and never behind this save.
// Its turn come once the page was canceled, reverted or left (leavePicks), it
// writes nothing. pageSave is the last of these saves, until it is done.
let pageSave = null;
const queuePageSave = (save, columns = columnReading()) => {
  const at = pickVisit();
  const write = async () => {
    if (at !== pickVisit()) return false;
    const ok = await save();
    if (ok === true) saidOver();
    return ok;
  };
  if (columns) readingColumn(1);
  const result = columns ? waitColumns(columns).then((ok) => ok && queueSave(async () => ((await waitPick()) && maySave() ? write() : false)))
    : queueSave(async () => (!tablePicking() ? write() : (await waitPick()) && maySave() ? write() : false)); // (text typed meanwhile)
  const clear = () => { if (pageSave === done) pageSave = null; };
  const done = result.then(clear, clear);
  pageSave = done;
  return result;
};
// savesDone is once every save and write asked for is done; pageSaved, every
// save of the page (a column's own write may never be answered).
async function savesDone() {
  while (pageSave || pendingSave) await (pageSave || pendingSave);
}
async function pageSaved() {
  while (pageSave) await pageSave;
}
// waitColumns is true once the columns are in their inputs; false, said, when
// one is not to be. Save reads Reading… from its press until then (columnSaves,
// the saves that wait).
let columnSaves = 0;
const readingColumn = (by) => { columnSaves += by; drawSave(); };
async function waitColumns(columns) {
  if (!columns) return true;
  const at = pickVisit();
  const got = await untilLeaving(columns);
  readingColumn(-1);
  if (got !== true && at === pickVisit()) sayQuiet("save", got === "left" ? "Not saved: the column was still being read. Save again."
    : "Not saved: the column you picked is not in its field. Save again to save the rest.");
  return got === true;
}
// drainSaves waits for the writes on their way before a route is taken; not
// for a column that takes long: after leaveAfter ms what waits for one
// (untilLeaving: its own write, a save) is let go, and "left".
export const leaveAfter = { ms: 3_000 };
let leave = null, leaving = null;
const stay = () => { leaving = new Promise((r) => { leave = () => r("left"); }); };
stay();
const untilLeaving = (p) => Promise.race([p, leaving]);
async function drainSaves() {
  await stopWaiting();
  const limit = setTimeout(() => { leave(); stopWait?.(); }, leaveAfter.ms); // (a table a save came to wait for since, too)
  await savesDone();
  clearTimeout(limit);
  stay();
}
// endWaits ends the saves that wait for a pick, which say so; the picks stay
// (a Cancel that asks first, and can be answered with Keep editing).
async function endWaits() {
  leave();
  stay();
  await stopWaiting();
}
// waitPicks is true once every pick is in its input.
async function waitPicks() {
  if (columnReading() && !(await columnReading())) return false;
  return waitPick();
}
// waitPick is true once the table just picked is in its input, Save reading
// Copying… meanwhile; false when it was refused (the banner says why), or when
// a route was taken while it waits (stopWaiting): a copy that takes long
// never holds the user on the page, and what was not saved is said.
let stopWait = null;
const drawSave = () => {
  $("btnSave").textContent = stopWait ? "Copying…" : columnSaves ? "Reading…" : saveLabel;
  $("btnSave").disabled = !!stopWait || columnSaves > 0;
};
async function waitPick() {
  if (!tablePicking()) return true;
  const stopped = new Promise((r) => { stopWait = () => r("stopped"); });
  drawSave();
  try {
    while (tablePicking()) {
      const got = await Promise.race([tablePicking(), stopped]);
      if (got === "stopped") sayQuiet("save", "Not saved: the table was still being copied into the model. Save again.");
      if (got !== true) return false;
    }
    return true;
  } finally {
    stopWait = null;
    drawSave();
  }
}
// stopWaiting ends a save's wait for a table, once what asked for it has
// been told.
async function stopWaiting() {
  while (stopWait) { // (each save queued behind it too)
    stopWait();
    await new Promise((r) => setTimeout(r, 0));
  }
}
// unsaved: the page has changes not saved, a table being copied or a
// column being read for it among them.
const unsaved = () => dirty || !!pickPending();
// Numeric controls keep unparseable text in the input until it is
// corrected. Their page values still hold the last valid edit. Do not
// save those values and redraw the page over that text.
// Text whose box is not on screen (another section's, one a redraw left
// out) refuses it too: mistyped.js keeps it.
function canSave() {
  return !messages($("main")).length && !away().length;
}
// maySave is canSave for a save asked for: refused for text off screen, it
// says which and goes to it. Text the page has no box for any more is said
// once, all of it together; the next save goes on without it.
let refusal = null;
const sayUnread = (text) => { refusal?.remove(); refusal = banner("bad", "Not saved:", [text]); };
// said is one sentence on the texts, however many: the first two by name.
const said = (xs) => {
  const names = xs.slice(0, 2).map((x) => `${x.text.trim() ? "“" + x.text.trim() + "”" : "A blank"} in ${x.name || "a box"}${x.page ? " (" + x.page + ")" : ""}`).join(" and ") + (xs.length > 2 ? ` and ${xs.length - 2} more` : "");
  return names + " " + (xs.length === 1 ? xs[0].why : xs.every((x) => x.why === "is not a number") ? "are not numbers" : "cannot be saved as typed");
};
const wrongText = (xs) => said(xs) + (xs.length === 1 ? xs[0].how : "") + (xs.every((x) => !x.text.trim()) ? ". Fill it in, then save again." : xs.length > 1 ? ". Correct or clear them, then save again." : ". Correct it or clear it, then save again.");
const droppedText = (xs) => said(xs) + (xs.length > 1 ? " and were dropped: the fields are as they were before. Save again to save the rest." : " and was dropped: the field is as it was before. Save again to save the rest.");
function maySave() {
  saving();
  if (canSave()) { refusal?.remove(); refusal = null; return true; }
  if (messages($("main")).length) {
    // A list typed as text says which of its numbers, and what to type.
    const list = messages($("main")).find((el) => el.hasAttribute("data-list-err"));
    if (list) { sayUnread(list.textContent + ". Then save again."); return false; }
    const xs = onScreen();
    sayUnread(xs.length ? wrongText(xs) : "A box on this page holds text that is not a number. Correct it or clear it, then save again.");
    return false;
  }
  const gone = noBox(away());
  if (gone.length) { sayUnread(droppedText(gone)); return false; }
  const { route } = away()[0], there = away().filter((x) => x.route === route);
  sayUnread(wrongText(there));
  location.hash = route;
  shownAgain(route).then(() => {
    if (location.hash.split("?")[0] !== route) return;
    // (One of them back in its box: the sentence stands, and the next Save
    // says what became of the others.)
    if (there.some((x) => x.box.isConnected)) return;
    const lost = noBox(away().filter((x) => x.route === route));
    if (lost.length) sayUnread(droppedText(lost));
  });
  return false;
}
// byText is the edit that marked the page changed when it was such text alone
// (0: none): the text gone and nothing else changed since, neither is the page.
let byText = 0;
watch({ root: $("main"), title: () => document.getElementById("page-title")?.textContent.trim() || "",
  kept: () => { if (!saveFn) return; const clean = !dirty; setDirty(true); if (clean) byText = editGeneration; },
  settled: () => { refusal?.remove(); refusal = null; if (dirty && byText === editGeneration) setDirty(false); byText = 0; } });
const changeListeners = new Set();
$("btnSave").addEventListener("click", () => { leaveBox(); if (saveFn) saveFn(); });

// ---- the box being typed in, as a save or another page is asked for --------
// Some boxes are read as they are typed in, others only once they are left.
// leaveBox leaves the box typed in, the caret still in it (Ctrl-S, the
// browser's back), so that each is read in its own way, by its own code,
// before the page asks what has changed; the caret then goes back, to the box
// drawn in its place if it was drawn again. What the box asks the server for is
// queued (queueSave), and Save waits for it. It returns what puts the caret back,
// for a caller that draws the page again after it.
let typedIn = null;
$("main").addEventListener("input", (e) => { typedIn = e.target; }, true);
function leaveBox() {
  const box = typedIn;
  typedIn = null;
  if (!box || box !== document.activeElement) return () => {};
  const alike = () => [...$("main").querySelectorAll(box.tagName)].filter((x) => x.id === box.id && x.getAttribute("aria-label") === box.getAttribute("aria-label"));
  const n = alike().indexOf(box);
  const { selectionStart: from, selectionEnd: to } = box; // (null: a box with no caret)
  box.blur();
  const back = () => {
    const now = box.isConnected ? box : alike()[n];
    if (!now || document.activeElement !== document.body) return; // (or the page has put the caret elsewhere)
    now.focus({ preventScroll: true });
    if (from != null) now.setSelectionRange(from, to);
  };
  back();
  return back;
}
$("btnDone").addEventListener("click", () => doneFn && doneFn());

export const shell = {
  get advanced() { return advanced; },
  // land(): the route's ?s= brought into view again, for a page whose
  // rows arrive after it is drawn (the product's reserve rows).
  land,
  onAdvanced(fn) { advListeners.add(fn); return () => advListeners.delete(fn); },
  banner,
  fileBanner,
  clearFile,
  recheckFiles,
  clearBanners() { $("banners").replaceChildren(); },
  setDirty,
  // askToLeave(): the unsaved-changes question (Save, Discard, Cancel), for
  // a page action that would leave its edits (true: go on).
  askToLeave,
  get dirty() { return dirty; },
  get unsaved() { return unsaved(); },
  get editGeneration() { return editGeneration; },
  queueSave,
  queuePageSave,
  endWaits,
  untilLeaving,
  // crumbs: [{label, href}], the page's own part when it is deeper than
  // its menu item, the last the page itself, or {node} (a tag after it);
  // file: a file name. The shell puts the owning menu (plain) and item (a
  // link) before them, unless the menu is unlisted.
  setCrumbs(crumbs, file) {
    const all = ownerNow && !ownerNow.menu.unlisted ? [{ label: ownerNow.menu.label, menu: true }, { label: ownerNow.item.label, href: "#/" + ownerNow.item.id }, ...crumbs] : crumbs;
    fill($("crumbs"), ...[...all.flatMap((c, i) => [i && !c.node ? h("span", { class: "sep", text: "›" }) : null,
      c.node ? c.node : c.menu ? h("span", { class: "menu", text: c.label }) : c.href ? h("a", { href: c.href, text: c.label }) : h("strong", { text: c.label })]),
    file ? h("span", { class: "file", text: file, title: file }) : null].filter(Boolean));
  },
  // changed(): a page saved a file; the menus' statuses are read again,
  // and onChanged's listeners told (the magnifier's index).
  changed() { menus.refresh(); changeListeners.forEach((f) => f()); },
  onChanged(fn) { changeListeners.add(fn); return () => changeListeners.delete(fn); },
  // offerAdvanced(): the page has Advanced content; the switch shows in the
  // strip until the next page.
  offerAdvanced() { $("advSwitch").classList.remove("hidden"); },
  // setSave(fn, label, name): fn saves and resolves to true once saved;
  // name is what the leave question calls it.
  canSave,
  maySave,
  setSave(fn, label, name) {
    saveFn = fn ? (...args) => maySave() && fn(...args) : null;
    docName = name || "";
    $("btnSave").classList.toggle("hidden", !fn);
    saveLabel = label || "Save";
    drawSave();
  },
  // setDone(fn): the Done button beside Save (null hides it).
  setDone(fn) {
    doneFn = fn;
    $("btnDone").classList.toggle("hidden", !fn);
  },
  setActions(nodes) { fill($("stripActions"), ...(nodes || []).filter(Boolean)); },
  // rail({sections: [{id, label, href, active, st}], product: {name,
  // type}, query, onSearch, placeholder, top}) draws the index (.idx):
  // the search field (its drawn magnifier), the product's name and type,
  // then a link per section, the active one the violet pill, its name
  // only: no status word or count is shown beside it (decided in UI04). A
  // section's switch state is kept unseen on the link (data-state, st) for
  // the tests. A section with href goes
  // there; one without scrolls to its element (a page of several sections
  // on one page). top: an element above the search. rail(null) hides it.
  rail(opts) {
    $("layout").classList.toggle("norail", !opts);
    $("rail").classList.toggle("hidden", !opts);
    if (!opts) { $("rail").replaceChildren(); return; }
    let input = $("search");
    if (!input || !opts.keepSearch) {
      input = h("input", { type: "search", id: "search", placeholder: opts.placeholder || "Search inputs", "aria-label": (opts.placeholder || "Search inputs").replace(/…$/, ""), value: opts.query || "",
        oninput: () => opts.onSearch && opts.onSearch(input.value),
        onkeydown: (e) => {
          if (e.key === "Escape") { input.value = ""; opts.onSearch && opts.onSearch(""); }
          else if (e.key === "Enter" && opts.onEnter) { e.preventDefault(); opts.onEnter(); }
        } });
    }
    let box = input.closest(".search");
    if (!box) box = h("label", { class: "search" }, magnifier(), input);
    const product = opts.product ? h("div", { class: "product" }, h("b", { text: opts.product.name }), h("span", { text: opts.product.type || "" })) : null;
    // (A section under another, s.sub: an asset stress's class type's,
    // pages/sensasset.js; s.rule, a divider above it: a valuation's Results
    // and its sections, pages/valuation.js.)
    const nav = h("nav", { class: "list" }, (opts.sections || []).map((s) => h("a", { href: s.href || "#" + location.hash.slice(1).split("?")[0] + "?s=" + s.id, class: [s.active ? "on" : "", s.sub ? "sub" : "", s.rule ? "rule" : ""].join(" ").trim() || null,
      "aria-current": s.active ? "page" : null, "data-section": s.id, "data-state": s.st || null,
      onclick: s.href ? null : (e) => { e.preventDefault(); const t = document.getElementById(s.id); t && t.scrollIntoView({ behavior: "smooth", block: "start" }); } },
    h("span", { text: s.label }))));
    // A kept search box stays in the rail while the rest is drawn again:
    // taking it out of the page would drop its focus at each key typed.
    $("rail").classList.add("idx");
    if (opts.onSearch && box.parentNode === $("rail")) {
      [...$("rail").childNodes].forEach((c) => c !== box && c.remove());
      if (opts.top) box.before(opts.top);
      box.after(...[product, nav].filter(Boolean));
    } else fill($("rail"), ...[opts.top || null, opts.onSearch ? box : null, product, nav].filter(Boolean));
  },
  // frame({crumbs: [{label, href}], title, back}) is the page frame
  // (SPEC_UI_v2 §3): the nav control (back and forward through the
  // history) and the crumb, the title, the body, the footer (the page's
  // actions on the left; Back, back.href, on a sub-page; Save). The strip
  // is hidden while a frame is drawn: its Save, unsaved mark, actions and
  // Advanced switch move into the footer, back to the strip on the next
  // route. Returns {el, body, foot, notes, set(crumbs, title, back),
  // menu(items)}: the ⋯ at the right of the crumb row, items [{label, run}]
  // (a sub-page's Remove), none until set and again after each set.
  frame(o) {
    document.body.classList.add("framed");
    const crumb = h("div", { class: "crumb", id: "page-crumb" });
    const title = h("h1", { id: "page-title" });
    const notes = h("div", { class: "pagenotes", id: "page-notes" });
    const body = h("div", { class: "pbody" });
    const left = h("div", { class: "fleft" }, $("stripActions"), $("advSwitch"));
    const backBox = h("span", { class: "fback" });
    const foot = h("div", { class: "foot", id: "page-foot" }, left, h("span", { class: "grow" }), $("unsaved"), backBox, $("btnSave"));
    const moreBox = h("span", { class: "fmore", id: "page-more" });
    const el = h("div", { class: "pframe" }, h("div", { class: "top" }, navControl(), crumb, h("span", { class: "grow" }), moreBox), title, notes, body, foot);
    const menu = (items) => {
      const list = (items || []).filter(Boolean);
      fill(moreBox, list.length ? h("button", { type: "button", class: "more", "aria-label": "More", "aria-haspopup": "menu", "data-page-more": "",
        onclick: (e) => menuAt(e.currentTarget, list.map((x, i) => ({ label: x.label, value: String(i) })), (v) => list[Number(v)].run(), { name: "page-more" }) }, "⋯") : null);
    };
    const set = (crumbs, t, back) => {
      menu(null);
      // The product's name first, in ink; the section and sub-page after
      // it, muted (the mockups' UL Block › Premiums).
      fill(crumb, ...(crumbs || []).flatMap((c, i) => [i ? h("span", { class: "sep", text: " › " }) : null,
        i === 0 ? h(c.href ? "a" : "b", { class: "home", href: c.href || null, text: c.label })
          : c.href && i < crumbs.length - 1 ? h("a", { href: c.href, text: c.label }) : h("span", { class: "here", text: c.label })]));
      title.textContent = t || "";
      fill(backBox, back ? h("a", { class: "button", href: back.href, id: "page-back", role: "button", text: back.label || "Back" }) : null);
      drawNav();
    };
    set(o.crumbs, o.title, o.back);
    return { el, body, foot, notes, set, menu };
  },
  main: () => $("main"),
  opened: () => opened(),
  runPanel,
};

shortcuts.register("Esc", "Clear the search", "In the rail's search box");

// ---- the current projection -------------------------------------------
// switchProjection makes another run file the current projection and draws
// the page again on it (redraw: false, a page making its own projection
// current before it draws); unsaved changes are asked about first (false:
// the user stayed).
async function switchProjection(runFile, opts) {
  if (!(await mayLeave())) return false;
  await api.selectRunFile(runFile);
  await api.schema(true);
  shell.changed();
  if (!opts || opts.redraw !== false) await route();
  return true;
}
shell.switchProjection = switchProjection;

// mayLeave is the unsaved-changes guard switching projection or model
// runs first: with unsaved changes, askToLeave (false: the user stayed).
async function mayLeave() {
  leaveBox();
  await drainSaves();
  if (!unsaved()) return true;
  if (!(await confirmLeave())) return false;
  setDirty(false);
  return true;
}

// switchModel opens the model at path (a model folder, or a recent
// model's projection file; MF1b) and draws Home on it, after
// switchProjection's guard: unsaved changes are asked about first. It
// resolves to {opened: true}, {stayed: true} (the user kept editing, or the
// server refused: a run going, said in the banner), or the server's
// {not_model, folder} when path holds no model (nothing changed, nothing
// asked). The listeners of onModel are told of a switch (the top bar's
// model menu).
async function switchModel(path) {
  const found = await api.openModel(path, true);
  if (found.not_model) return found;
  if (!(await mayLeave())) return { stayed: true };
  try {
    await api.openModel(path);
  } catch (e) {
    return { stayed: true };
  }
  await api.schema(true);
  shell.changed();
  modelListeners.forEach((f) => f());
  if (location.hash === "#/home") await route();
  else location.hash = "#/home";
  return { opened: true };
}
const modelListeners = new Set();
shell.switchModel = switchModel;
shell.onModel = (fn) => { modelListeners.add(fn); return () => modelListeners.delete(fn); };
// mayLeave(): the unsaved-changes guard, for an action that leaves the
// model (New model…, Save model as…, MF2a): false when the user stayed.
shell.mayLeave = mayLeave;

// ---- the File actions and their keys (MF2a, D8, P8) -----------------------
// menuAction(name, arg) is the one way in to the File actions, for the
// keys below, the model menu (modelmenu.js) and the Mac's File menu (MF2b,
// which calls it from the window): "save" (the page's own Save,
// saveNow), "new-model", "open-model", "save-model-as", "show-model" and
// "open-recent" (arg: the projection file of a recent model). The model
// actions are registered by modelmenu.js (registerMenuAction), each with
// its own guard and dialog. One action runs at a time: a second call while
// one is going does nothing. A call for the action the other way in ran a
// moment ago (the menu, then the key it passed on; or the key, then the
// menu) is the same press, and does nothing more.
const menuActions = { save: () => saveNow() };
let acting = false;
const lastRun = { name: "", via: "", at: 0 };
const SAME_PRESS_MS = 500;
async function runAction(name, arg, via) {
  const fn = menuActions[name];
  if (!fn) return false;
  const now = Date.now();
  if (lastRun.name === name && lastRun.via !== via && now - lastRun.at < SAME_PRESS_MS) return false;
  Object.assign(lastRun, { name, via, at: now });
  if (acting) return false;
  acting = true;
  try {
    return (await fn(arg ?? null)) !== false;
  } finally {
    acting = false;
  }
}
shell.menuAction = (name, arg) => runAction(name, arg, "menu");
shell.registerMenuAction = (name, fn) => { menuActions[name] = fn; };

// saveNow presses the open page's Save (shell.setSave's button, in the
// strip or the frame's footer) when the page has unsaved changes and the
// button is shown and enabled; else, and while a dialog is open, nothing.
// The box typed in is read first, and what it asked the server for is waited
// for before the page is said to have no changes; a Cancel or a route taken
// meanwhile ends the wait (leavePicks, endWaits).
async function saveNow() {
  const b = $("btnSave"), at = pickVisit();
  if (document.querySelector("dialog[open]")) return false;
  leaveBox();
  while (!unsaved() && pendingSave) if ((await untilLeaving(pendingSave)) === "left") return false;
  if (at !== pickVisit() || !unsaved() || !saveFn || document.querySelector("dialog[open]") || b.classList.contains("hidden") || b.disabled) return false;
  b.click();
  return true;
}

// inWindow: the page is in the desktop window (GET /api/state's window,
// set by app.js); a browser keeps Ctrl+N and Cmd+N for itself, and the
// page does not try to take them there.
let inWindow = false;
shell.setInWindow = (on) => { inWindow = !!on; };
const onMac = /mac|iphone|ipad/i.test((navigator.userAgentData && navigator.userAgentData.platform) || navigator.platform || navigator.userAgent);

// The keys: Save is Cmd+S on the Mac and Ctrl+S elsewhere, New model Cmd+N
// or Ctrl+N (in the window only). Every press handled is prevented, so the
// browser's own Save page as never opens, and the Mac's File menu (MF2b),
// which the window hands the key to only when the page has not prevented
// it, does not run the action a second time.
document.addEventListener("keydown", (e) => {
  const mod = onMac ? e.metaKey && !e.ctrlKey : e.ctrlKey && !e.metaKey;
  if (!mod || e.altKey || e.shiftKey) return;
  const k = (e.key || "").toLowerCase();
  if (k === "s") {
    e.preventDefault();
    runAction("save", null, "key");
  } else if (k === "n" && inWindow) {
    e.preventDefault();
    runAction("new-model", null, "key");
  }
});
shortcuts.register(onMac ? "⌘S" : "Ctrl-S", "Save the page", "Anywhere, when the page has changes");
shortcuts.register(onMac ? "⌘N" : "Ctrl-N", "New model…", "In Actuarigo's window (a browser keeps it for a new window)");
// bannerAfter(hash, kind, text): a banner shown once the page at hash has
// drawn (a page sending the user elsewhere says why there).
let after = null;
shell.bannerAfter = (hash, kind, text) => { after = { hash, kind, text }; };
// previousRoute is the route open before the current one ("" when the page
// was loaded on this one: a reload or a direct link). A redirect replaces
// the route it came from, and a leave refused at the unsaved-changes
// prompt keeps the current one, so neither changes it.
shell.previousRoute = () => prevHash;
// pushRoute goes to a route a page draws itself (current.within): a new
// history entry, drawn by the page's go, not the router.
shell.pushRoute = (hash) => {
  if (from0() !== hash) prevHash = from0();
  history.pushState({ i: hist.i + 1 }, "", hash);
  hist.i = hist.max = hist.i + 1;
  lastHash = location.hash;
  drawNav();
};
const from0 = () => lastHash;
// replaceRoute replaces the current route in the history without drawing
// it (a page resolving an old route to its own).
shell.replaceRoute = (hash) => {
  history.replaceState({ ...(history.state || {}), i: hist.i }, "", hash);
  lastHash = location.hash;
};

// ---- pages and the router ------------------------------------------------
const registry = {};
export const pages = {
  register(name, render) { registry[name] = render; },
};

let current = null;
let lastHash = location.hash;
let prevHash = "";
let ownerNow = null;


// Old routes (bookmarks from before the menus, Projections › Lines and
// Projections › Settings, now the projection page, Projections › All
// projections, now Home, Projections › Run, now the projection page with
// the run panel's log open (?run=1), Assets, now Asset classes and
// assumptions, Economics › Scenarios, now Scenario sets, and Reporting ›
// Structure, now Structure › Mapping, ST2a; every other route of the old
// Reporting menu and a period's page, now Home, where each valuation is,
// VP3c, P12) and where they now are; a redirect keeps the rest of the
// path and the query.
const REDIRECTS = [[/^assumptions$/, "liabilities/products"], [/^run$/, "projection?run=1"], [/^projections\/run$/, "projection?run=1"], [/^results$/, "outputs/latest"],
  [/^results\//, "outputs/run/"], [/^assets$/, "assets/classes"], [/^scenarios$/, "economics/sets"], [/^sensitivities$/, "sensitivities/all"],
  [/^projections\/lines$/, "projection"], [/^projections\/settings$/, "projection"], [/^projections\/all$/, "home"], [/^economics\/scenarios$/, "economics/sets"],
  [/^reporting\/structure$/, "structure/mapping"], [/^structure$/, "structure/mapping"], [/^reporting(\/.*)?$/, "home"], [/^period(\/.*)?$/, "home"]];

// lateRedirects are the redirects an old route's new place needs the model
// for (addRedirect: a portfolio section that moved to the asset classes,
// pages/classes.js): fn(path) gives the new route (path and query), or
// null; the first that gives one wins, its route replacing the old in the
// history.
const lateRedirects = [];
export function addRedirect(fn) { lateRedirects.push(fn); }

// hiddenRoutes are the route prefixes of the pages this release leaves out
// (scope.go, from /api/state); a route to one goes to Home and says so
// (notInRelease).
let hiddenRoutes = [];
let notInRelease = false;
export function setHiddenRoutes(list) { hiddenRoutes = list || []; }
const isHidden = (path) => hiddenRoutes.some((r) => path === r.replace(/\/$/, "") || path.startsWith(r.endsWith("/") ? r : r + "/"));

// routeShown reports whether a link's page (#/<route>) is in this release:
// a page links to a hidden one as text only.
export const routeShown = (href) => !isHidden(href.replace(/^#\//, "").split("?")[0]);

// reroute draws the page of the current route again.
export const reroute = () => window.dispatchEvent(new HashChangeEvent("hashchange"));

// redirect replaces an old or empty route with its new one in the history
// (so Back does not return to it): an empty one is Home; the hash as it now
// is.
function redirect() {
  const raw = location.hash.replace(/^#\/?/, "");
  const q = raw.indexOf("?");
  const path = q < 0 ? raw : raw.slice(0, q);
  let query = q < 0 ? "" : raw.slice(q);
  let to = path ? null : "home";
  for (const [re, by] of REDIRECTS) if (!to && re.test(path)) to = path.replace(re, by);
  // A redirect's own query (?run=1) goes before the route's.
  if (to && to.includes("?")) {
    query = to.slice(to.indexOf("?")) + (query ? "&" + query.slice(1) : "");
    to = to.slice(0, to.indexOf("?"));
  }
  if (isHidden(to || path)) {
    to = "home";
    query = "";
    notInRelease = true;
  }
  if (to) {
    history.replaceState(history.state, "", "#/" + to + query);
    lastHash = location.hash;
  }
  return to ? to : path;
}

// markHome marks the bar's Home link while Home is open (Home is no menu:
// menus.mark leaves every menu unmarked there).
function markHome(on) {
  const a = $("homelink");
  if (!a) return;
  a.classList.toggle("active", on);
  if (on) a.setAttribute("aria-current", "page");
  else a.removeAttribute("aria-current");
}

// page is the longest registered name the path's first one or two segments
// make, and the rest of the path as its args.
function page(path) {
  const parts = path.split("/").map(decodeURIComponent);
  for (const n of [2, 1]) {
    const name = parts.slice(0, n).join("/");
    if (parts.length >= n && registry[name]) return { name, args: parts.slice(n) };
  }
  return { name: parts[0], args: [] };
}

// routeSeq counts route() calls: one overtaken by a newer while it read
// the state draws nothing (CL3: the read sits between clearing the page
// left and drawing the next), and a page overtaken while it was read is
// left at once: the newer page keeps its own leave and sections.
let routeSeq = 0;
// opened gives shown(): true until another page is opened. A page asks it
// after each await, before it draws: the newer page may hold edits not
// saved, and the frame would take its Save (ACT-357). render is given it;
// what a page calls takes its own (shell.opened) before its first await.
const opened = (seq = routeSeq) => () => seq === routeSeq;

export async function route() {
  const seq = ++routeSeq;
  // The page left is gone from here on: a route taken while the next one
  // is read is never handed to it (its within and go).
  if (current && current.leave) current.leave();
  current = null;
  leavePicks();
  let path = redirect();
  for (const fn of lateRedirects) {
    const to = await Promise.resolve(fn(path)).catch(() => null);
    if (seq !== routeSeq) return;
    if (!to) continue;
    history.replaceState(history.state, "", "#/" + to);
    lastHash = location.hash;
    path = to.split("?")[0];
    break;
  }
  // A question the page left was asking goes with it (as Cancel).
  closeModals();
  unframe();
  shell.clearBanners();
  shell.setSave(null);
  shell.setDone(null);
  shell.setActions(null);
  shell.setDirty(false);
  shell.rail(null);
  $("advSwitch").classList.add("hidden");
  shell.setCrumbs([]);
  $("main").replaceChildren();
  // With no model open (CL3 item 0) the top bar shows the name, the model
  // button and Help only (body.nomodel), and every page but Help lands on
  // Home, the start screen: a model removed on the disk ends there too.
  // (Read once the page left is cleared, so nothing of it shows meanwhile.)
  const st = await api.state().catch(() => null);
  if (seq !== routeSeq) return;
  const open = !st || st.model_open !== false;
  document.body.classList.toggle("nomodel", !open);
  if (st && st.title) title = st.title;
  shell.setDirty(false);
  if (!open && path.split("/")[0] !== "home" && path.split("/")[0] !== "help") {
    history.replaceState(history.state, "", "#/home");
    lastHash = location.hash;
    path = "home";
  }
  const routed = location.hash.split("?")[0];
  const { name, args } = page(path);
  const render = registry[name];
  ownerNow = menus.owner(name, path);
  menus.mark(ownerNow);
  markHome(name === "home");
  if (!render) {
    $("main").append(h("p", { class: "muted", text: "No such page." }));
    return;
  }
  try {
    const drawn = (await render({ args, shell, shown: opened(seq) })) || null;
    if (seq !== routeSeq) {
      if (drawn && drawn.leave) drawn.leave();
      return;
    }
    current = drawn;
  } catch (e) {
    if (seq !== routeSeq) return;
    banner("bad", e.message || String(e));
  }
  // ?run=1 (Projections › Run's old route): the run panel's log opened.
  if (new URLSearchParams(location.hash.split("?")[1] || "").get("run") === "1") runPanel.open(true);
  if (notInRelease) {
    notInRelease = false;
    banner("warn", "That page is not in this release.", null, { replace: false });
  }
  if (after && routed === after.hash && location.hash.split("?")[0] === routed) {
    banner(after.kind, after.text, null, { replace: false });
    after = null;
  }
  land();
}

// land brings the route's ?s= (an element id) into view, centered, and
// outlines it briefly. A field the page does not draw (its feature off)
// lands on what owns its place (data-owns: the feature's switch). A
// route's ?field=<key> (a sensitivity's change row, SN3b §1.1) lands on
// the field and focuses it.
function land() {
  const q = new URLSearchParams(location.hash.split("?")[1] || "");
  const field = !q.get("s") && q.get("field");
  const s = q.get("s") || (field ? "field-" + field : "");
  if (!s) return;
  let el = document.getElementById(s);
  if (!el && s.startsWith("field-")) el = [...$("main").querySelectorAll("[data-owns]")].find((x) => x.dataset.owns.split(" ").includes(s.slice(6)));
  // A kit row keyed by its input (kit.js row's key: a valuation's rows).
  if (!el && field) el = $("main").querySelector(`[data-row="${CSS.escape(field)}"]`);
  if (!el) return;
  // Taller than the window (a section), its top under the bar instead.
  el.scrollIntoView({ block: el.getBoundingClientRect().height > innerHeight * 0.6 ? "start" : "center" });
  el.classList.remove("landed");
  void el.offsetWidth; // restart the outline's animation
  el.classList.add("landed");
  setTimeout(() => el.classList.remove("landed"), 2400);
  if (field) {
    const f = el.matches("input, select, textarea, button") ? el : el.querySelector("input:not([type=hidden]):not([disabled]), select:not([disabled]), textarea, button:not([disabled])");
    if (f) f.focus({ preventScroll: true });
  }
}

// askToLeave: "Save changes to <name>?" Save (and leave once saved),
// Discard (leave) or Cancel (stay); true to leave.
async function askToLeave() {
  const answer = await modal({ title: docName ? `Save changes to ${docName}?` : "Save the changes?",
    body: h("p", { text: "You have changes that are not saved." }),
    actions: [{ label: "Cancel" }, { label: "Discard", value: "discard" }, { label: "Save", primary: true, value: "save" }] });
  // (Discard forgets a pick still on its way too.)
  if (answer === "discard") { leavePicks(); return true; }
  // A page with no Save of its own writes the pick as it lands: once it
  // has, there is nothing left to save.
  if (answer === "save" && (saveFn || pickPending())) {
    const saved = await (saveFn ? saveFn() : waitPicks());
    await savesDone();
    return saved === true && !dirty;
  }
  return false;
}

let asking = false;
async function confirmLeave() {
  if (asking) return false;
  asking = true;
  try {
    return await askToLeave();
  } catch (e) {
    banner("bad", e?.message || String(e));
    return false;
  } finally {
    asking = false;
  }
}

window.addEventListener("hashchange", async (ev) => {
  // A section change can tear down the table and its save hook. Drain
  // queued writes before deciding whether there are still edits to leave.
  const destination = location.hash;
  const back = leaveBox();
  await drainSaves();
  if (location.hash !== destination) return;
  // The route left: the event's (a page may have replaced its own hash,
  // as Holdings files does after adding a file), else the one last routed.
  const from = ev.oldURL ? new URL(ev.oldURL).hash : lastHash;
  // A page that draws the new route itself (the product page's sections:
  // one document, its unsaved changes kept) goes there without leaving.
  // A redraw asked for (the same route dispatched again) draws it afresh.
  if (current && current.within && location.hash !== from && current.within(location.hash)) {
    if (from !== location.hash) prevHash = from;
    lastHash = location.hash;
    noteHistory();
    await current.go(location.hash);
    drawNav();
    land();
    if (from.split("?")[0] === location.hash.split("?")[0]) back(); // (the same page, drawn again under the caret)
    return;
  }
  if (unsaved()) {
    const target = location.hash;
    history.replaceState(null, "", lastHash);
    if (!(await confirmLeave())) return;
    setDirty(false);
    history.replaceState(null, "", target);
  }
  if (from !== location.hash) prevHash = from;
  lastHash = location.hash;
  noteHistory();
  route();
});

