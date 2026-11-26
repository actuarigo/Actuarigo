// pages/senspage.js: a sensitivity's own page, #/sensitivity/<name>
// (SN3b §1; SN_overview P11), the landing place of every sensitivity:
// from the list, New sensitivity, a crumb, the magnifier, Home. A kit page
// in the frame: Changes (one row per input it changes, linking to its
// field; under an every-product change, muted, what it does to each
// product), Pages (a row per file it has, how many inputs it changes,
// or can have, Add making it; SN3a's Strategy row), a declared
// stress's pairing rows (Required by <basis>), the one quiet note (it
// changes liabilities and assets). Every word is the server's (GET
// /api/sensitivities/changes?name=, sensitivity_page.go). The ⋯ menu:
// Rename, Duplicate, Remove, the help page; the list's ⋯ shares them
// (sensActions). ?in=<file>: a sensitivity of another sensitivities file
// (a declared stress's, VB02_2c).

import { api } from "../api.js";
import { h, button, modal, toast, switchInput } from "../ui.js";
import { shell, reroute } from "../shell.js";
import { model, askName } from "../model.js";
import { kgroup, row, linkRow, mutedRow, note, fileNote } from "../kit.js";
import { sensFile } from "./sensitivities.js";
import { strategyRow, STRATEGY_VARIANT } from "./sensasset.js";

// unreadNote is the one note when the sensitivities file does not read:
// Home's words, the server's reason under them (the one red: a file that
// cannot be read).
export const unreadNote = (why) => {
  const n = fileNote(h("div", { text: "Sensitivities file can't be read" }), why ? h("div", { class: "small", text: why }) : null);
  n.id = "sens-unread";
  return n;
};

const enc = (p) => encodeURIComponent(p);

// sensPageHref is a sensitivity's page (in: another sensitivities file).
export const sensPageHref = (name, inFile) => "#/sensitivity/" + enc(name) + (inFile ? "?in=" + enc(inFile) : "");

// sensItems are the sensitivities of the file at path, as written.
async function sensItems(path) {
  const doc = await api.doc("sensitivities", path, "", true);
  return { doc, items: doc.values.sensitivities || [] };
}

// sensActions are a sensitivity's actions, the page's ⋯ and the list's
// row ⋯: Rename (its files too, when asked), Duplicate (only its name
// asked; the copy's page opened), Remove (its files stay on disk). after
// (the action, the name now) runs once done; by default the page.
export function sensActions(path, name, inFile, after) {
  const done = after || ((act, n) => { location.hash = act === "remove" ? "#/sensitivities/all" : sensPageHref(n, inFile); });
  const rename = async () => {
    const { items } = await sensItems(path);
    let files = true;
    const filesRow = row("Rename its files too", switchInput("Rename its files too", true, (on) => { files = on; }));
    filesRow.querySelector(".lbl").title = "Its files named after it (sens/<product>_" + name + ".yaml) take the new name. Its results go to a folder of the new name on the next run.";
    const n = await askName({ title: "Rename " + name, initial: name, taken: items.map((x) => x.name).filter((x) => x !== name), reserved: ["base"], action: "Rename", id: "sensRename",
      after: h("div", { class: "krowset" }, filesRow), check: (x) => (x === name ? "That is its name now" : "") });
    if (!n) return;
    const r = await api.renameSensitivity({ path, from: name, to: n, files });
    if (!r.ok) { toast((r.errors || []).join(" "), "bad"); return; }
    shell.changed();
    toast("Renamed to " + n);
    done("rename", n);
  };
  const duplicate = async () => {
    const { items } = await sensItems(path);
    const n = await askName({ title: "Duplicate " + name, initial: name + "_2", taken: items.map((x) => x.name), reserved: ["base"], id: "sensDuplicate" });
    if (!n) return;
    const r = await api.createSensitivity({ path, name: n, lines: [], financials: false, from: name });
    if (!r.ok) { toast((r.errors || []).join(" "), "bad"); return; }
    shell.changed();
    toast("Added " + n);
    done("duplicate", n);
  };
  const remove = async () => {
    const ok = await modal({ title: "Remove " + name + "?", body: h("p", { text: "Its files stay on disk." }), actions: [{ label: "Cancel" }, { label: "Remove", primary: true, value: true }] });
    if (!ok) return;
    const { doc, items } = await sensItems(path);
    const r = await api.saveDoc({ kind: "sensitivities", path, values: { ...doc.values, sensitivities: items.filter((x) => x.name !== name) } });
    if (!r.saved || !r.ok) { toast("Not removed", "bad"); return; }
    shell.changed();
    toast("Removed " + name);
    done("remove", name);
  };
  return [{ label: "Duplicate…", run: duplicate }, { label: "Rename…", run: rename }, { label: "Remove…", run: remove }];
}

// pageId is a Pages row's element id.
const pageId = (id) => "page-" + id.replace(/[^A-Za-z0-9_-]/g, "-");

// required are a declared stress's pairing rows (VB02_2c, unchanged): one
// muted group per basis requiring it, "Required by <basis>".
async function required(m, name, path) {
  if (!m.st.reporting_on) return [];
  const r = await api.reportingStresses().catch(() => null);
  return ((r && r.bases) || []).flatMap((b) => (b.stresses || []).filter((s) => s.name === name && (!s.file || s.file === path)).map((s) => {
    const g = kgroup("Required by " + (b.label || b.regime), ...(s.pairs || []).map((p) => mutedRow(p.member || "Scoped products", p.text)),
      ...(s.pairs || []).length ? [] : [mutedRow(s.lines_text || "", "")]);
    if (g) g.dataset.requiredBy = b.regime;
    return g;
  })).filter(Boolean);
}

// sensitivityPage draws #/sensitivity/<name> (inFile: ?in=).
export async function sensitivityPage(name, inFile) {
  // The frame first, before anything is read: a route left while this
  // one reads finds it to take down (and this one then draws nothing).
  const crumbs = [{ label: "Sensitivities", href: "#/sensitivities/all" }, { label: name }];
  const frame = shell.frame({ crumbs, title: name });
  shell.main().replaceChildren(frame.el);
  const m = await model();
  const path = inFile || (await sensFile(m.st)).path;
  const v = await api.sensitivityChanges(path, name).catch(() => null);
  const req = await required(m, name, path);
  if (!frame.el.isConnected) return null;
  if (v && v.file_error) {
    frame.notes.append(unreadNote(v.file_error));
    return null;
  }
  if (!v || !v.rows) {
    frame.body.append(h("p", { class: "muted" }, "The run has no sensitivity " + name + ". ", h("a", { href: "#/sensitivities/all", text: "All sensitivities" })));
    return null;
  }
  // A route under this sensitivity keeps ?in=.
  const withIn = (href) => (!inFile || !href || !href.startsWith("#/sensitivity/") ? href : href + (href.includes("?") ? "&" : "?") + "in=" + enc(inFile));

  // Changes: a row per input, its where and section under its label, the
  // change on the right; an every-product change's effects muted under it.
  const changeRows = v.rows.flatMap((r) => {
    const small = [...new Set([r.where, r.section].filter(Boolean))].join(" · ");
    const el = r.href ? linkRow({ label: r.label, small, state: r.text, href: withIn(r.href) }) : row(r.label, h("span", { class: "val", text: r.text }), { note: small });
    el.dataset.change = r.key || r.label;
    el.dataset.where = r.where;
    return [el, ...(r.effects || []).map((t) => {
      const e = row(t, null, { sub: true, dim: true });
      e.dataset.effect = r.key || r.label;
      return e;
    })];
  });
  // Nothing changed: said, unless a file it names is missing (the note
  // says that instead).
  const changes = kgroup("Changes", changeRows.length ? changeRows : v.stop ? [] : [row("Changes nothing yet.", null, { dim: true, key: "nothing" })]);

  // Pages: what it changes, or can (Add makes the file, as New
  // sensitivity does, and opens it); the Strategy row after the
  // portfolios.
  const add = async (p) => {
    const r = await api.sensitivityTarget({ path, name, ...p.add });
    if (!r.ok) { toast((r.errors || []).join(" "), "bad"); return; }
    shell.changed();
    location.hash = withIn(r.href);
  };
  const pageRow = (p) => {
    let el;
    if (p.missing) {
      // A file it names that cannot be found: the one red.
      el = row(p.label, h("span", { class: "val errtext", text: p.text }), { note: p.small });
      el.dataset.fileError = "";
    } else if (p.href) el = linkRow({ label: p.label, small: p.small, state: p.text, href: withIn(p.href) });
    else el = row(p.label, h("span", { class: "val" }, h("span", { class: "muted", text: p.text + " · " }),
      p.add ? button("Add ›", () => add(p), "link", { "data-add": p.id }) : null), { note: p.small });
    el.dataset.page = p.id;
    el.id = pageId(p.id);
    return el;
  };
  // The Strategy row: SN3a's (sensasset.js strategyRow: Base first, the
  // projection's own never offered), its small line what it runs instead;
  // a variant's sections on its own page (Open ›).
  const pages = v.pages || [];
  let stratEl = null;
  if (pages.some((p) => p.id === "strategy")) {
    const { items } = await sensItems(path);
    const item = items.find((x) => x.name === name);
    if (item) {
      stratEl = await strategyRow(m, { path, item }, () => reroute());
      const open = pages.find((p) => p.id === "strategy").href;
      if (stratEl.dataset.strategy === STRATEGY_VARIANT) stratEl.append(h("a", { href: withIn(open), class: "small", "data-strategy-open": "", text: "Open ›" }));
      stratEl.dataset.page = "strategy";
      stratEl.id = pageId("strategy");
    }
  }
  if (!frame.el.isConnected) return null;
  const rows = [], index = [];
  for (const p of pages) {
    if (p.id === "strategy" && !stratEl) continue;
    rows.push(p.id === "strategy" ? stratEl : pageRow(p));
    index.push({ id: pageId(p.id), label: p.label, href: p.href ? withIn(p.href) : null });
  }
  const pageGroup = kgroup("Pages", rows);

  // The one note: it changes both kinds; a file that cannot be read.
  const msgs = [...(v.messages || []).map((x) => (typeof x === "string" ? x : x.text || "")), v.stop].filter(Boolean);
  // One note: a file's problem, else it changes both kinds.
  if (msgs.length) frame.notes.append(fileNote(...msgs.map((t) => h("div", { text: t }))));
  else if (v.note) frame.notes.append(note("muted", v.note));

  // (UP2b) The valuations that take it as their prudent estimate, each a
  // row to the valuation's Liabilities: the server's words.
  const used = (v.used_by || []).map((u) => {
    const el = linkRow({ label: u.text, href: u.href });
    el.dataset.usedBy = u.href;
    return el;
  });
  frame.body.append(changes || "", pageGroup || "", kgroup("", used) || "", ...req);
  frame.menu([...sensActions(path, name, inFile), { label: "Open the help page", run: () => { location.hash = "#/help/operators"; } }]);
  // The index: its name, then its pages by name.
  shell.rail({ product: { name, type: "" }, sections: index });
  return null;
}
