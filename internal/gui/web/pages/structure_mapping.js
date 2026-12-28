// Structure › Mapping (ST2a): one table saying, for every product and every
// asset portfolio, its entity and its block. The rows, the choices and
// every translation of a changed row into the structure files are the
// server's (GET /api/structure, POST /api/structure/mapping): the page
// never computes an assignment. Save writes the changed files through
// POST /api/structure.
import { api } from "../api.js";
import { pages, shell } from "../shell.js";
import { leavePicks } from "../picker.js";
import { h, button, fill, toast, pickFile, dirname, basename, modal } from "../ui.js";
import { askName } from "../model.js";
import { confirmStructureSave } from "./remove.js";
import { controlTable, dropdown, readback, note } from "../kit.js";

const KIND = { product: "Product", new_sales: "New sales", portfolio: "Portfolio" };
const KIND_GROUP = { product: "Products", new_sales: "New sales", portfolio: "Portfolios" };
const GROUP_BY = [["entity", "Entity"], ["block", "Block"], ["kind", "Kind"], ["none", "None"]];
const SHOW = [["all", "All"], ["products", "Products"], ["portfolios", "Portfolios"], ["none", "In no entity"]];
// The dropdowns' values for a blank: in no entity, the General block, a
// new block.
const NONE = "@none", GENERAL = "@general", NEW = "@new";
const NO_ENTITY = "In no entity";

// structureRail is the Structure menu's index: its two pages (Entities is
// pages/structure_entities.js).
export function structureRail(data, on) {
  const n = data.entities.length;
  const count = n === 1 ? "1 entity" : n + " entities";
  shell.rail({
    placeholder: "Search structure",
    product: { name: "Structure", type: data.group ? data.group.label + " · " + count : count },
    sections: [{ id: "mapping", label: "Mapping", href: "#/structure/mapping", active: on === "mapping" },
      { id: "entities", label: "Entities", href: "#/structure/entities", active: on === "entities" }],
  });
}

async function mappingPage() {
  const shown = shell.opened();
  let saved = await api.structure();
  if (!shown()) return;
  let data = saved, groupBy = "entity", show = "all", importNote = "";
  // ?block=<name> (the Entities page's counts, ST2b): grouped by block,
  // that block's group opened (marked and scrolled to).
  let openBlock = new URLSearchParams(location.hash.split("?")[1] || "").get("block");
  if (openBlock) groupBy = "block";
  const changed = new Set();
  const frame = shell.frame({ title: "Mapping", crumbs: [{ label: "Structure" }, { label: "Mapping" }] });
  fill(shell.main(), frame.el);
  structureRail(saved, "mapping");

  const entityLabel = (name) => (data.choices.entities.find((e) => e.name === name) || {}).label || name;
  const take = (r) => {
    for (const k of r.changed || []) changed.add(k);
    data = r;
    importNote = r.note || "";
    shell.setDirty(changed.size > 0);
    draw();
  };
  const change = (ch) => shell.queueSave(async () => take(await api.structureMapping({ documents: data.documents, changes: [ch] })));
  const muted = (text) => h("span", { class: "muted", text });

  const entityCell = (r) => {
    if (r.read_only || r.follows) return muted(r.entity ? entityLabel(r.entity) : "None");
    const opts = data.choices.entities.map((e) => [e.name, e.label]);
    if (data.choices.none) opts.push([NONE, "None"]);
    const sel = dropdown("Entity for " + r.item, opts, r.entity || NONE,
      (v) => change({ item: r.item, kind: r.kind, entity: v === NONE ? "" : v, block: "" })); // an entity change resets the block to General
    sel.classList.toggle("blank", !r.entity || data.choices.implicit);
    sel.setAttribute("data-entity-of", r.item);
    return sel;
  };
  const blockCell = (r) => {
    if (r.read_only) return muted(r.block || "General");
    if (r.follows) return muted(r.entity ? r.block || "General" : "None");
    if (!r.entity) {
      const sel = dropdown("Block for " + r.item, [[NONE, "None"]], NONE, () => {});
      sel.disabled = true;
      sel.classList.add("blank");
      sel.setAttribute("data-block-of", r.item);
      return sel;
    }
    const opts = [[GENERAL, "General"], ...(data.choices.blocks[r.entity] || []).map((b) => [b, b]), [NEW, "New block…"]];
    const sel = dropdown("Block for " + r.item, opts, r.block || GENERAL, async (v) => {
      if (v !== NEW) return change({ item: r.item, kind: r.kind, entity: r.entity, block: v === GENERAL ? "" : v });
      const name = await askName({ title: "New block", taken: data.choices.taken });
      if (!name) { draw(); return; }
      return change({ item: r.item, kind: r.kind, entity: r.entity, block: name });
    });
    sel.classList.toggle("blank", !r.block || data.choices.implicit);
    sel.setAttribute("data-block-of", r.item);
    return sel;
  };
  const tableRow = (r) => ({
    key: r.kind + ":" + r.item,
    readOnly: r.read_only,
    href: r.read_only ? r.href : null,
    cells: [r.read_only ? r.item : h("a", { href: r.href, text: r.item }), h("span", { class: "mkind", text: KIND[r.kind] || r.kind }), entityCell(r), blockCell(r)],
    small: [r.read_only ? r.source : r.follows ? "Follows " + r.follows : null, null, null, null],
    menu: r.read_only ? null : [
      { label: "Open", run: () => { location.hash = r.href; } },
      r.kind === "new_sales" && r.follows ? { label: "Set on its own", run: () => change({ item: r.item, kind: r.kind, own: true }) } : null,
      r.kind === "new_sales" && !r.follows ? { label: "Follow " + r.of, run: () => change({ item: r.item, kind: r.kind, follow: true }) } : null],
  });
  // blockHref is the block view of the block a row is in, when grouped by
  // block and the Entities view names it (a split portfolio is in several).
  const blockHref = (r) => {
    if (groupBy !== "block" || !r.entity || (r.blocks || []).length > 1) return null;
    const b = ((data.entities_view || {}).blocks || []).find((x) => x.entity === r.entity && (r.block ? x.name === r.block : x.general));
    return b ? "#/structure/block/" + encodeURIComponent(b.name) : null;
  };
  // groupOf is a row's group under Group by (its heading; "" for none).
  const groupOf = (r) => {
    if (groupBy === "none") return "";
    if (groupBy === "kind") return KIND_GROUP[r.kind];
    if (!r.entity) return NO_ENTITY;
    if (groupBy === "entity") return entityLabel(r.entity);
    return (r.block || "General") + " · " + entityLabel(r.entity);
  };
  const listed = (r) => show === "all" || (show === "products" ? r.kind !== "portfolio" : show === "portfolios" ? r.kind === "portfolio" : !r.entity);

  // Export CSV: the server writes the file into a folder picked in the
  // program's own folder browser (a desktop window does not download),
  // then the page offers Show in folder.
  const exportCSV = async () => {
    const dir = await pickFile({ start: dirname(data.files.blocks || ""), mode: "dir", title: "Folder for the mapping file (.csv)" });
    if (!dir) return;
    const r = await api.exportStructureMapping(dir);
    const show = await modal({ title: "Mapping exported", body: h("p", { id: "mapping-exported", text: `${basename(r.path)} is saved in ${dirname(r.path)}.` }),
      actions: [{ label: "Close" }, { label: "Show in folder", primary: true, value: true }] });
    if (show) api.reveal(r.path);
  };
  const importCSV = async () => {
    const p = await pickFile({ start: dirname(data.files.blocks || ""), title: "Choose a mapping file (.csv)" });
    if (!p) return;
    await shell.queueSave(async () => take(await api.structureMapping({ documents: data.documents, csv: p })));
  };

  const draw = () => {
    const rows = data.rows.filter(listed);
    const groups = [];
    for (const r of rows) {
      const g = groupOf(r);
      let at = groups.find((x) => x.name === g);
      if (!at) groups.push(at = { name: g, rows: [], href: blockHref(r) });
      at.rows.push(r);
    }
    // The entities in their order, then anything else, In no entity last.
    const order = (g) => g.name === NO_ENTITY ? 1e6 : groupBy === "entity" ? data.choices.entities.findIndex((e) => e.label === g.name) >>> 0 : 0;
    groups.sort((a, b) => order(a) - order(b));
    const toolbar = h("div", { class: "mtoolbar", id: "mapping-toolbar" },
      h("label", { class: "mfilter" }, "Group by ", dropdown("Group by", GROUP_BY, groupBy, (v) => { groupBy = v; draw(); })),
      h("label", { class: "mfilter" }, "Show ", dropdown("Show", SHOW, show, (v) => { show = v; draw(); })),
      h("span", { class: "grow" }),
      button("Import CSV", importCSV, "", { id: "mapping-import" }),
      button("Export CSV", exportCSV, "", { id: "mapping-export" }));
    const one = importNote || data.stop_note;
    fill(frame.body,
      // The one note: what the import skipped, or what stops a run.
      one ? note("muted", one) : null,
      toolbar,
      controlTable({ name: "mapping", columns: [{ label: "Item" }, { label: "Kind" }, { label: "Entity" }, { label: "Block" }],
        rows: groups.flatMap((g) => [g.name ? { group: g.name, href: g.href } : null, ...g.rows.map(tableRow)].filter(Boolean)) }),
      data.choices.implicit ? h("p", { class: "small" }, h("a", { href: "#/structure/entities", id: "add-entity", text: "Add an entity" })) : null,
      h("section", { class: "kgroup", "data-group": "Read-back" }, h("div", { class: "gh", text: "Read-back" }),
        h("div", { class: "group" }, readback(h("span", { id: "mapping-readback", text: data.readback })))));
    if (openBlock && groupBy === "block") {
      const b = ((data.entities_view || {}).blocks || []).find((x) => x.name === openBlock);
      const heading = b ? (b.general ? "General" : b.name) + " · " + entityLabel(b.entity) : null;
      const at = heading && [...frame.body.querySelectorAll("tr[data-group-row]")].find((x) => x.dataset.groupRow === heading);
      if (at) {
        at.classList.add("open");
        at.setAttribute("data-open", "");
        at.scrollIntoView({ block: "start" });
      }
      openBlock = null; // once, as the page opens
    }
  };
  shell.setActions([button("Revert", () => (leavePicks(), shell.queueSave(() => {
    data = saved; changed.clear(); importNote = ""; shell.setDirty(false); draw();
  })), "", { id: "mapping-revert" })]);
  shell.setSave(() => shell.queuePageSave(async () => {
    const documents = Object.fromEntries([...changed].map((kind) => [kind, data.documents[kind]]));
    const dry = await api.saveStructure({ documents, dry: true });
    if (!(await confirmStructureSave(dry.plan))) return false;
    saved = data = await api.saveStructure({ documents });
    changed.clear(); importNote = "";
    shell.setDirty(false); shell.changed(); draw(); toast("Structure saved");
    return true;
  }), "Save", "Structure");
  draw();
}

pages.register("structure/mapping", mappingPage);
