// modelmenu.js: the open model (MF1b). The top bar's model menu, after the
// Home link (P4): the model's name as a button with a chevron (its folder
// and, when the file says, the version that made it in its tooltip),
// opening the kit's menu: New model…, Open model folder…, the recent
// models other than the open one (name, then the folder in small text,
// each with an × that takes it off the list), Save model as… and Show in
// folder. With no model the button reads "No model" and the menu has New
// model…, Open model folder… and the recents only. Home's start screen
// (startScreen, P7) offers the same actions. Every switch of model goes
// through shell.switchModel (the unsaved-changes guard first). The actions
// are shell.menuAction's (registered here), which the Save and New keys
// and the Mac's File menu (MF2b) call too. New model… and Save model as…
// (MF2a) ask in one dialog (askModel).

import { api } from "./api.js";
import { h, fill, button, modal, pickFile, toast } from "./ui.js";
import { shell, reroute } from "./shell.js";
import { menuAt, kgroup, row, removeX } from "./kit.js";
import { nameProblem } from "./model.js";

// MODEL_NAME is the rule for a new model's name (its folder's): any text
// but / or \ or a control character, not . or .. (makemodel.go
// modelNameProblem, the server's same rule).
export const MODEL_NAME = { re: /^(?!\.{1,2}$)[^\\/\p{Cc}]+$/u, why: "A model's name cannot hold / or \\." };

const dirname = (p) => p.replace(/[\\/][^\\/]*$/, "");

// tooltip is the model button's title: the model's folder, and the
// version of Actuarigo that made it when the file says.
const tooltip = (m) => m.folder + (m.created_with ? "\nMade with Actuarigo " + m.created_with : "");

// openModelFolder asks for a folder (the system's Open dialog in the
// window, the page's own browser elsewhere), starting at the open model's
// folder's parent, else Documents, and opens the model in it. A folder
// with no model says so, once, and offers another; Cancel changes nothing.
export async function openModelFolder() {
  const list = await api.recentModels().catch(() => []);
  const cur = list.find((m) => m.current);
  let start = cur ? dirname(cur.folder) : "~/Documents";
  for (;;) {
    const path = await pickFile({ mode: "dir", title: "Open model folder", start });
    if (!path) return false;
    const r = await shell.switchModel(path);
    if (!r.not_model) return !!r.opened;
    const again = await modal({ title: "Not a model folder",
      body: h("p", { id: "not-model", text: `There is no Actuarigo model in ${r.folder}.` }),
      actions: [{ label: "Cancel" },
        { label: "Make a new model here", value: "new" },
        { label: "Choose another folder", primary: true, value: "again" }] });
    if (again === "new") return newModel({ where: r.folder });
    if (again !== "again") return false;
    start = r.folder;
  }
}

// openRecent opens a recent model; one that turns out not to be a model
// any more is said in the banner.
async function openRecent(m) {
  const r = await shell.switchModel(m.projection);
  if (r.not_model) shell.banner("warn", `There is no Actuarigo model in ${m.folder} any more.`);
  return !!r.opened;
}

// openRecentPath opens the recent model whose projection file is path (the
// Mac's Open Recent, MF2b).
async function openRecentPath(path) {
  if (!path) return false;
  const list = await api.recentModels().catch(() => []);
  return openRecent(list.find((m) => m.projection === path) || { projection: path, folder: dirname(path) });
}

// currentModel is the open model's row of the recent list, or undefined.
const currentModel = async () => (await api.recentModels().catch(() => [])).find((m) => m.current);

// leaveFirst runs the unsaved-changes guard before a dialog that makes a
// model (P10): false when the user stayed. done(made) is called once the
// dialog closes: edits the user discarded and then did not leave for (the
// dialog canceled) are drawn away, so the page shows its file again.
async function leaveFirst() {
  const wasDirty = shell.unsaved;
  if (!(await shell.mayLeave())) return null;
  return (made) => { if (!made && wasDirty) reroute(); };
}

// askModel is New model's and Save model as's dialog (the kit's modal, as
// New projection's): a Name (MODEL_NAME) and Where, the folder the model
// goes in (its own box, with Choose… opening the folder picker: the
// window's Open dialog, else the page's browser). Create calls make(name,
// where), the server's New model or Save model as; a refusal (a folder
// of that name there already, a run going) is said in a toast and the
// dialog stays. Resolves to make's answer, or null when canceled.
async function askModel({ title, name, where, make }) {
  const nameIn = h("input", { type: "text", value: name || "", "aria-label": "Name", id: "model-name", spellcheck: false });
  const whereIn = h("input", { type: "text", value: where || "", "aria-label": "Where", id: "model-where", class: "mono grow", spellcheck: false });
  const choose = button("Choose…", async () => {
    const p = await pickFile({ mode: "dir", title: "Where", start: whereIn.value });
    if (p) whereIn.value = p;
  }, "small", { id: "model-where-choose" });
  const body = h("div", { class: "stack", id: "model-dialog" },
    h("label", { class: "field" }, h("span", { class: "label", text: "Name" }), nameIn,
      h("div", { class: "help", text: "The model's folder takes this name." })),
    h("div", { class: "field" }, h("span", { class: "label", text: "Where" }), h("div", { class: "path-input" }, whereIn, choose),
      h("div", { class: "help", text: "The folder the model's folder goes in." })));
  let made = null;
  const asked = modal({ title, body, actions: [{ label: "Cancel" }, { label: "Create", primary: true, value: true,
    run: async () => {
      const n = nameIn.value.trim();
      const why = n ? nameProblem(n, { rule: MODEL_NAME }) : "Give the model a name.";
      if (why) { toast(why, "bad"); return false; }
      try {
        made = await make(n, whereIn.value.trim());
      } catch (e) {
        toast(e.message || String(e), "bad");
        return false;
      }
    } }] });
  nameIn.focus();
  nameIn.select();
  return (await asked) ? made : null;
}

// whereFor is where a new model goes unless the user says otherwise: the
// open model's folder's parent, else Documents.
const whereFor = (cur) => (cur ? dirname(cur.folder) : "~/Documents");

// newModel is New model… (D2, P2): the guard, then the dialog (Where from
// opts.where, else whereFor), then the new model opened (switchModel) on
// Home. False when nothing was made.
export async function newModel(opts = {}) {
  const done = await leaveFirst();
  if (!done) return false;
  const where = opts.where || whereFor(await currentModel());
  const r = await askModel({ title: "New model", name: "", where, make: (n, w) => api.newModel(n, w) });
  done(r);
  if (!r) return false;
  await shell.switchModel(r.projection);
  return true;
}

// saveModelAs is Save model as… (D9, P9): the guard, then the dialog (the
// name "<model> copy", beside the model), the copy made; the files it
// still reads where they are listed once, then the copy opened. Nothing
// with no model open.
export async function saveModelAs() {
  const cur = await currentModel();
  if (!cur) return false;
  const done = await leaveFirst();
  if (!done) return false;
  const r = await askModel({ title: "Save model as", name: cur.name + " copy", where: whereFor(cur), make: (n, w) => api.copyModel(n, w) });
  done(r);
  if (!r) return false;
  if (r.outside && r.outside.length) {
    await modal({ title: "Files not copied", body: h("div", { id: "outside-files" },
      h("p", { text: "These files were not copied. The new model still reads them where they are:" }),
      h("ul", {}, r.outside.map((p) => h("li", { class: "mono small", text: p })))),
    actions: [{ label: "OK", primary: true, value: true }] });
  }
  await shell.switchModel(r.projection);
  return true;
}

// showModel is Show in folder: the open model's folder in the system's
// file manager.
async function showModel() {
  const cur = await currentModel();
  if (!cur) return false;
  await api.reveal(cur.folder);
  return true;
}

// forget takes a recent model off the list (its folder stays as it is).
async function forget(m, then) {
  await api.forgetModel(m.projection).catch(() => null);
  if (then) then();
}

// menuItems are the menu's entries (and the start screen's choices).
function menuItems(list, redraw) {
  const cur = list.find((m) => m.current);
  const others = list.filter((m) => !m.current);
  const items = [];
  items.push({ label: "New model…", value: "new" });
  items.push({ label: "Open model folder…", value: "open" });
  if (others.length) {
    items.push({ rule: true });
    others.forEach((m, i) => items.push({ label: m.name, small: m.folder, value: "recent:" + i, title: m.folder,
      remove: { title: "Remove " + m.name + " from this list", run: () => forget(m, redraw) } }));
  }
  if (cur) {
    items.push({ rule: true });
    items.push({ label: "Save model as…", value: "saveas" });
    items.push({ label: "Show in folder", value: "reveal" });
  }
  const pick = (v) => {
    if (v === "new") shell.menuAction("new-model");
    else if (v === "open") shell.menuAction("open-model");
    else if (v === "saveas") shell.menuAction("save-model-as");
    else if (v === "reveal") shell.menuAction("show-model");
    else if (v.startsWith("recent:")) shell.menuAction("open-recent", others[Number(v.slice(7))].projection);
  };
  return { items, pick };
}

// drawButton draws the top bar's model button from the recent list.
async function drawButton() {
  const bar = document.getElementById("modelbar");
  if (!bar) return;
  const list = await api.recentModels().catch(() => []);
  const cur = list.find((m) => m.current);
  const btn = h("button", { type: "button", class: "menubtn modelbtn", id: "modelbtn", "aria-haspopup": "menu", "aria-expanded": "false",
    title: cur ? tooltip(cur) : "No model is open", "data-model": cur ? cur.name : "",
    onclick: async (e) => {
      const clicked = e.currentTarget;
      const fresh = await api.recentModels().catch(() => list);
      // The button may have been drawn again while the list was read (a
      // redraw after × or a switch): the menu opens under the one shown.
      const at = clicked.isConnected ? clicked : document.getElementById("modelbtn") || clicked;
      const { items, pick } = menuItems(fresh, drawButton);
      menuAt(at, items, pick, { name: "model" }).classList.add("modelmenu");
    } },
  h("span", { class: "mname", text: cur ? cur.name : "No model" }), h("span", { class: "caret", "aria-hidden": "true", text: "▾" }));
  fill(bar, btn);
}

// initModelMenu draws the model button and draws it again on each switch,
// and registers the model actions with shell.menuAction.
export function initModelMenu() {
  shell.registerMenuAction("new-model", () => newModel());
  shell.registerMenuAction("open-model", () => openModelFolder());
  shell.registerMenuAction("save-model-as", () => saveModelAs());
  shell.registerMenuAction("show-model", () => showModel());
  shell.registerMenuAction("open-recent", (path) => openRecentPath(path));
  // recent-changed: the list changed outside the page (the Mac's Clear
  // Menu, CL3 item 6): the model button and the start screen drawn again.
  shell.registerMenuAction("recent-changed", async () => {
    const main = shell.main(), shown = shell.opened();
    await drawButton();
    if (shown() && document.getElementById("home-start")) await startScreen(main, shown);
    return true;
  });
  drawButton();
  shell.onModel(drawButton);
}

// startScreen is Home with no model open (CL3 item 0, the mockup
// cl3_start_screen): the heading, then two lists side by side on the
// kit's group and rows. Start: New model…, Open model folder… and the
// model in the program's own folder (the starter, or "Open <name>"), each
// row the action shell.menuAction runs. Recent: the recent models, newest
// first, each with its folder under its name and the ×; the whole row
// opens the model; a gone one grayed, "Folder not found" where it would
// open, opening nothing. Every word is the server's (GET
// /api/models/start); -model's "no model there" is its note, said in the
// banner as opening a recent model that is not one says it.
export async function startScreen(main, shown) {
  const st = await api.startScreen();
  if (!shown()) return; // another page was opened meanwhile
  if (st.note) shell.banner("warn", st.note);
  const redraw = () => { if (shown()) startScreen(main, shown); };
  // opens makes a kit row the button it is: a click or Enter runs it.
  const opens = (el, run) => {
    Object.assign(el, { tabIndex: 0, onclick: run, onkeydown: (e) => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); run(); } } });
    el.setAttribute("role", "button");
    el.classList.add("startrow");
    return el;
  };
  const startRows = st.start.map((r) => {
    const el = opens(row(r.label, null, { note: r.small }), () => shell.menuAction(r.action, r.projection || null));
    el.dataset.start = r.starter ? "starter" : r.action;
    return el;
  });
  const recentRows = st.recent.length ? st.recent.map((r) => {
    const ctl = h("span", { class: "startctl" }, r.gone ? h("span", { class: "val", text: r.state }) : null,
      removeX({ title: r.remove, run: () => forget(r, () => { redraw(); drawButton(); }) }, r.projection));
    const el = row(r.name, ctl, { note: r.folder, dim: r.gone });
    el.dataset.recent = r.name;
    if (r.gone) el.dataset.gone = "";
    else opens(el, () => shell.menuAction("open-recent", r.projection));
    el.title = r.folder;
    return el;
  }) : [row(st.empty, null, { dim: true, key: "no-recent" })];
  fill(main, h("div", { class: "start", id: "home-start" }, h("h1", { text: st.heading }),
    h("div", { class: "startcols" },
      h("div", { class: "startcol", "data-col": "start" }, kgroup(st.start_column, ...startRows)),
      h("div", { class: "startcol", "data-col": "recent" }, kgroup(st.recent_column, ...recentRows)))));
}
