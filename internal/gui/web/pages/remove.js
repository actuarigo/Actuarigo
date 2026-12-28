// pages/remove.js: Remove, one pattern everywhere a user adds (spec 16c):
// a Remove button on the row, a dialog that says exactly what happens
// (POST /api/remove's dry run), and nothing deleted from disk unless the
// dialog's box is ticked. A product (removeLine), a generator config
// (removeGenerator), an in-force or asset file format (removeLayout), a
// line's in-force file (unassignInforce, which deletes nothing), an asset
// portfolio (removePortfolio), a reinvestment strategy (removeStrategy) and
// a portfolio's holdings or cash flow file (removeAssetFile, which deletes
// nothing). The Entities page's save asks in the same dialog
// (confirmStructureSave). A Remove button is never grayed out because something uses the
// item: the click says what does (refused, each user a link); only a run in
// progress disables it, with the reason beside it (whileRunning).

import { api } from "../api.js";
import { h, button, modal, toast, basename } from "../ui.js";
import { shell } from "../shell.js";

const NEVER = "In-force data files, file formats, tables and scenario files are never deleted.";

// list is a titled list of names, or nothing when there are none.
const list = (title, names) => (names.length ? h("div", {}, h("p", { class: "small", text: title }),
  h("ul", { class: "plain small removelist" }, names.map((n) => h("li", {}, h("code", { text: n }))))) : null);

// USER_ROUTE is where each kind of user opens.
const USER_ROUTE = { line: "#/product/", sales_mix: "#/product/", portfolio: "#/portfolio/", strategy: "#/strategy/" };
const USER_WORD = { line: "product", sales_mix: "sales mix" };
// USER_PAGE is the page that lists a kind of user with no page of its own.
const USER_PAGE = { block: "#/structure/entities", deal: "#/liabilities/deals" };
const userLink = (u) => [h("a", { href: USER_PAGE[u.kind] || (u.kind === "projection" ? "#/projection/" : USER_ROUTE[u.kind]) + encodeURIComponent(u.name), "data-user": u.name, text: u.name }), ` (${USER_WORD[u.kind] || u.kind})`];

// refused shows why a removal cannot be done now: what uses it, each a
// link ("Used by: fda (product), treaty_a (portfolio). Give them another
// format first."), and any other reason.
const refused = (title, plan) => {
  const users = plan.used_by || [];
  const others = plan.refused.filter((r) => !(users.length && r.startsWith("used by ")));
  return refusedWhy(title, [
    users.length ? h("p", { class: "usedby" }, "Used by: ", users.flatMap((u, i) => [i ? ", " : "", ...userLink(u)]), ". ", plan.used_by_fix || "") : null,
    others.length ? h("div", {}, h("p", { text: "It cannot be removed yet:" }), h("ul", { class: "small refused" }, others.map((r) => h("li", { text: r })))) : null]);
};

// refusedWhy is the dialog saying why something cannot be removed.
export const refusedWhy = (title, body) => modal({ title, body: h("div", { class: "stack refusal" }, body) });

// whileRunning disables a Remove button while a run is in progress (a
// product is not removed during a run), saying so beside it.
export function whileRunning(btn) {
  const note = h("span", { class: "muted small runnote hidden", text: "Not while a run is in progress" });
  api.runStatus(0).then((st) => {
    if (st && st.running) { btn.disabled = true; note.classList.remove("hidden"); }
  }).catch(() => {});
  return h("span", { class: "runguard" }, btn, note);
}

// removeLine removes a product: from the model, every projection that
// lists it and every sensitivity that changes it (and its IFRS 17 entries
// out of every valuation that gives them), with its linked
// new-sales products (their files are kept); the box deletes the files
// only it reads. Resolves true when removed.
export async function removeLine(name) {
  const plan = await api.remove({ kind: "line", name, dry: true });
  const title = `Remove ${name}?`;
  if (plan.refused.length) { await refused(title, plan); return false; }
  const box = h("input", { type: "checkbox", id: "remove-delete-files", "aria-label": "Also delete files only this product uses" });
  const body = h("div", { class: "stack" },
    h("p", { text: `${name} is removed from the model.` }),
    list("Its new sales go with it (their assumptions and sales plan files stay on disk):", plan.linked || []),
    list("It is also taken out of these projections:", plan.projections),
    list("and out of these sensitivities (their override files stay on disk):", plan.sensitivities),
    list("It is also taken out of these blocks:", plan.blocks || []),
    list("Its IFRS 17 entries are also taken out of these valuations:", plan.valuations || []),
    plan.deletable.length ? h("div", {}, h("label", { class: "row" }, box, h("span", { text: "Also delete files only this product uses" })),
      h("ul", { class: "plain small removelist" }, plan.deletable.map((p) => h("li", {}, h("code", { title: p, text: basename(p) })))))
      : h("p", { class: "muted small", text: "Its assumptions and treaties are read by other products or sensitivities, so they are kept." }),
    h("p", { class: "muted small", text: NEVER }));
  const ok = await modal({ title, body, actions: [{ label: "Cancel" }, { label: "Remove", primary: true, value: true }] });
  if (!ok) return false;
  await api.remove({ kind: "line", name, delete_files: box.checked ? plan.deletable : [] });
  shell.changed();
  toast("Removed " + name);
  return true;
}

// removeGenerator deletes a generator config, never what it generated.
export async function removeGenerator(path) {
  const plan = await api.remove({ kind: "generator", path, dry: true });
  const name = basename(path).replace(/\.ya?ml$/, "");
  if (plan.refused.length) { await refused(`Remove ${name}?`, plan); return false; }
  const ok = await modal({ title: `Remove ${name}?`, body: h("p", { text: `Remove ${name}? Scenario files it generated are kept.` }),
    actions: [{ label: "Cancel" }, { label: "Remove", primary: true, value: true }] });
  if (!ok) return false;
  await api.remove({ kind: "generator", path });
  shell.changed();
  toast("Removed " + name);
  return true;
}

// removeLayout deletes a file format no line (or portfolio) uses.
export async function removeLayout(path, name, asset) {
  const plan = await api.remove({ kind: "layout", path, dry: true });
  const title = `Remove ${name || basename(path)}?`;
  if (plan.refused.length) { await refused(title, plan); return false; }
  const ok = await modal({ title, body: h("p", { text: `${basename(path)} is deleted. No ${asset ? "portfolio or strategy" : "product"} reads its files with it.` }),
    actions: [{ label: "Cancel" }, { label: "Remove", primary: true, value: true }] });
  if (!ok) return false;
  await api.remove({ kind: "layout", path });
  shell.changed();
  toast("Removed " + basename(path));
  return true;
}

// unassignInforce clears a line's in-force file and layout; the line is
// then left out of runs until it has one. The data file is kept.
export async function unassignInforce(line, file) {
  const plan = await api.remove({ kind: "inforce", name: line, dry: true });
  const title = `Unassign ${basename(file)} from ${line}?`;
  if (plan.refused.length) { await refused(title, plan); return false; }
  const ok = await modal({ title, body: h("div", { class: "stack" },
    h("p", { text: `${line} no longer reads ${basename(file)}; the file itself is kept. ${line} is left out of runs until it has an in-force file again.` }),
    list("It is left out of these projections:", plan.projections)),
  actions: [{ label: "Cancel" }, { label: "Unassign", primary: true, value: true }] });
  if (!ok) return false;
  await api.remove({ kind: "inforce", name: line });
  shell.changed();
  toast(`${line} has no in-force file`);
  return true;
}

// deleteBox is the "also delete" box over the files a plan may delete, or
// the line saying they are kept.
function deleteBox(plan, label, kept) {
  const box = h("input", { type: "checkbox", id: "remove-delete-files", "aria-label": label });
  const el = plan.deletable.length ? h("div", {}, h("label", { class: "row" }, box, h("span", { text: label })),
    h("ul", { class: "plain small removelist" }, plan.deletable.map((p) => h("li", {}, h("code", { title: p, text: basename(p) })))))
    : h("p", { class: "muted small", text: kept });
  return { el, files: () => (box.checked ? plan.deletable : []) };
}

const ASSET_NEVER = "Holdings, cash flow and universe data files are never deleted.";

// removePortfolio removes an asset portfolio: from the model, its
// segments, every projection that selects it and every sensitivity that changes it; the box
// deletes its assumptions file when nothing else reads it. Refused while a
// projection selects it alone (an empty list means every portfolio).
export async function removePortfolio(name) {
  const plan = await api.remove({ kind: "portfolio", name, dry: true });
  const title = `Remove ${name}?`;
  if (plan.refused.length) { await refused(title, plan); return false; }
  const del = deleteBox(plan, "Also delete its assumptions file", "Its assumptions file is read by another portfolio or a sensitivity, so it is kept.");
  const ok = await modal({ title, body: h("div", { class: "stack" },
    h("p", { text: `${name} is removed from the model.` }),
    list("It is also taken out of these projections' portfolios:", plan.projections),
    list("and out of these sensitivities (their override files stay on disk):", plan.sensitivities),
    list("It is also taken out of these segments:", plan.segments || []),
    list("These segments held nothing else, so they go with it (a block using one is left with none):", plan.segments_gone || []),
    del.el, h("p", { class: "muted small", text: ASSET_NEVER })),
  actions: [{ label: "Cancel" }, { label: "Remove", primary: true, value: true }] });
  if (!ok) return false;
  await api.remove({ kind: "portfolio", name, delete_files: del.files() });
  shell.changed();
  toast("Removed " + name);
  return true;
}

// removeStrategy removes a strategy no projection or sensitivity uses; the
// box deletes its file when nothing else reads it.
export async function removeStrategy(name) {
  const plan = await api.remove({ kind: "strategy", name, dry: true });
  const title = `Remove ${name}?`;
  if (plan.refused.length) { await refused(title, plan); return false; }
  const del = deleteBox(plan, "Also delete its file", "Its file is read by another strategy or a sensitivity, so it is kept.");
  const ok = await modal({ title, body: h("div", { class: "stack" }, h("p", { text: `${name} is removed from the model's strategies.` }), del.el,
    h("p", { class: "muted small", text: "Its purchase universe file is never deleted." })),
  actions: [{ label: "Cancel" }, { label: "Remove", primary: true, value: true }] });
  if (!ok) return false;
  await api.remove({ kind: "strategy", name, delete_files: del.files() });
  shell.changed();
  toast("Removed " + name);
  return true;
}

// removeAssetFile takes a holdings or cash flow file out of a portfolio;
// the file stays on disk.
export async function removeAssetFile(portfolio, file) {
  const plan = await api.remove({ kind: "asset_file", name: portfolio, path: file, dry: true });
  const title = `Remove ${basename(file)} from ${portfolio}?`;
  if (plan.refused.length) { await refused(title, plan); return false; }
  const ok = await modal({ title, body: h("div", { class: "stack" },
    h("p", { text: `${portfolio} no longer reads ${basename(file)}. The file itself stays on disk.` }),
    list(`${portfolio} is then left with no holdings file, so it is taken out of these projections' portfolios:`, plan.projections)),
  actions: [{ label: "Cancel" }, { label: "Remove", primary: true, value: true }] });
  if (!ok) return false;
  await api.remove({ kind: "asset_file", name: portfolio, path: file });
  shell.changed();
  toast(`Removed ${basename(file)} from ${portfolio}`);
  return true;
}

// removeClass takes an asset class out of its portfolio (its holdings
// file's removal: the class goes with it); its files stay on disk.
export async function removeClass(portfolio, name, file) {
  const plan = await api.remove({ kind: "asset_file", name: portfolio, path: file, dry: true });
  const title = `Remove ${name}?`;
  if (plan.refused.length) { await refused(title, plan); return false; }
  const ok = await modal({ title, body: h("div", { class: "stack" },
    h("p", { text: `${name} is taken out of ${portfolio}. Its holdings file, format and assumptions file stay on disk.` }),
    list(`${portfolio} is then left with no holdings, so it is taken out of these projections' portfolios:`, plan.projections)),
  actions: [{ label: "Cancel" }, { label: "Remove", primary: true, value: true }] });
  if (!ok) return false;
  await api.remove({ kind: "asset_file", name: portfolio, path: file });
  shell.changed();
  toast("Removed " + name);
  return true;
}

// confirmStructureSave asks before a structure save that also rewrites
// other files (ST2b: a renamed or removed entity or block kept in step),
// POST /api/structure's dry run being plan: its one sentence ("This also
// updates 2 projections and the valuation settings.") and Save, or why it
// cannot be saved as it is. Resolves true to go ahead; true at once when
// the save touches only the structure files.
export async function confirmStructureSave(plan) {
  const title = "Save the structure?";
  if (plan && plan.refused && plan.refused.length) {
    await refusedWhy(title, [h("p", { text: "It cannot be saved yet:" }), h("ul", { class: "small refused" }, plan.refused.map((r) => h("li", { text: r })))]);
    return false;
  }
  if (!plan || !plan.also) return true;
  return !!(await modal({ title, body: h("div", { class: "stack" }, h("p", { id: "structure-save-also", text: plan.also })),
    actions: [{ label: "Cancel" }, { label: "Save", primary: true, value: true }] }));
}

// removeButton is a small Remove button.
export const removeButton = (onclick, attrs) => button("Remove", onclick, "small", attrs);
