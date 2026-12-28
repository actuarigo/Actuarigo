// Structure › Entities (ST2b): the group, the legal entities and their
// blocks, in the kit's control tables. Every change goes to the server
// (POST /api/structure/entities), which translates it into the structure
// documents and answers the renames and removals it made; the page keeps
// those and sends them with Save (POST /api/structure), which keeps every
// other file naming them in step, after saying which in the remove
// dialog's pattern (confirmStructureSave). The page computes nothing.
import { api } from "../api.js";
import { pages, shell } from "../shell.js";
import { leavePicks } from "../picker.js";
import { h, button, fill, toast, switchInput } from "../ui.js";
import { askName, nameProblem } from "../model.js";
import { controlTable, dropdown, row, krows, sourceField, textCell, menuAt } from "../kit.js";
import { structureRail } from "./structure_mapping.js";
import { confirmStructureSave } from "./remove.js";

const NONE = "@none";
// LABEL is the rule for a label: one line of text, blank allowed.
const LABEL = { re: /^\P{Cc}*$/u, why: "One line of text" };

// moreButton is a row's ⋯ menu outside a table (the Group row).
const moreButton = (key, items) => h("button", { type: "button", class: "more", "aria-label": "More", "aria-haspopup": "menu", "data-row-menu": key,
  onclick: (e) => menuAt(e.currentTarget, items.map((x, i) => ({ label: x.label, value: String(i) })), (v) => items[Number(v)].run(), { name: "row-menu" }) }, "⋯");

// askLabel asks for what the pages show for name (its label).
const askLabel = (name, label) => askName({ title: "Show " + name + " as", initial: label || "", action: "Save", rule: LABEL,
  help: "What the pages show for " + name + ". Blank: " + name + "." });

async function entitiesPage() {
  const shown = shell.opened();
  let saved = await api.structure();
  if (!shown()) return;
  let data = saved;
  let edits = []; // the renames and removals since the last save
  const changed = new Set();
  const frame = shell.frame({ title: "Entities", crumbs: [{ label: "Structure" }, { label: "Entities" }] });
  fill(shell.main(), frame.el);
  structureRail(saved, "entities");

  const view = () => data.entities_view;
  const change = (ch) => shell.queueSave(async () => {
    let r;
    try {
      r = await api.structureEntities({ documents: data.documents, change: ch });
    } catch (e) {
      draw(); // the server's reason is in the banner; the cell goes back
      return;
    }
    for (const k of r.changed || []) changed.add(k);
    edits = edits.concat(r.edits || []);
    data = r;
    shell.setDirty(changed.size > 0);
    draw();
  });
  // badName says why a typed name cannot be used (own: its present name).
  const badName = (n, own) => nameProblem(n, { taken: view().taken.filter((x) => x !== own) });
  const entityLabel = (name) => (view().entities.find((e) => e.name === name) || {}).label || name;

  const groupGroup = () => {
    const g = view().group;
    const f = sourceField({ name: "Group", value: g ? g.name : "", text: true, tab: "Name", placeholder: "No group" });
    f.input.id = "group-name";
    f.input.addEventListener("change", () => {
      const n = f.input.value.trim();
      const why = n && badName(n, g && g.name);
      if (why) { toast(why, "bad"); draw(); return; }
      change({ op: "group", name: n, label: g ? g.label : "" });
    });
    const menu = g ? moreButton("group", [{ label: "Show as…", run: async () => {
      const l = await askLabel(g.name, g.label);
      if (l !== null) change({ op: "group", name: g.name, label: l });
    } }]) : null;
    const r = row("Group", h("div", { class: "ctl" }, f, menu), { note: "Every entity below consolidates into it", key: "group" });
    r.classList.add("erow");
    return h("section", { class: "kgroup", "data-group": "Group" }, h("div", { class: "group" }, krows(r)));
  };

  const entityRow = (e) => ({
    key: "entity:" + e.name,
    cells: [
      textCell("Entity " + e.name, e.name, (n) => {
        const why = badName(n, e.name);
        if (why) { toast(why, "bad"); draw(); return; }
        change({ op: "rename_entity", name: e.name, to: n });
      }, { attrs: { "data-entity-name": e.name } }),
      textCell("Jurisdiction of " + e.name, e.jurisdiction, (v) => change({ op: "set_entity", name: e.name, field: "jurisdiction", value: v }),
        { suggest: view().jurisdictions.filter((j) => j !== e.jurisdiction), attrs: { "data-jurisdiction-of": e.name } }),
      textCell("Year end of " + e.name, e.year_end, (v) => change({ op: "set_entity", name: e.name, field: "year_end", value: v }),
        { placeholder: "12-31", attrs: { "data-year-end-of": e.name, "aria-invalid": e.year_end_error ? "true" : null } }),
      textCell("Currency of " + e.name, e.currency, (v) => change({ op: "set_entity", name: e.name, field: "currency", value: v }), { attrs: { "data-currency-of": e.name } }),
    ],
    small: [e.label !== e.name ? "Shown as " + e.label : null, null, e.year_end_error || null, null],
    menu: [
      { label: "Show as…", run: async () => {
        const l = await askLabel(e.name, e.own_label);
        if (l !== null) change({ op: "set_entity", name: e.name, field: "label", value: l });
      } },
      view().entities.length > 1 ? { label: "Remove", run: () => change({ op: "remove_entity", name: e.name }) } : null],
  });

  const mappingLink = (b, n) => h("a", { class: "count", href: "#/structure/mapping?block=" + encodeURIComponent(b.name), text: String(n) });
  const blockRow = (b) => {
    const muted = (text) => h("span", { class: "muted", text });
    const fixed = b.read_only || b.general;
    return {
      key: "block:" + b.name,
      readOnly: b.read_only,
      href: b.read_only ? "#/liabilities/deals" : null,
      cells: [
        h("a", { "data-block-name": b.name, href: "#/structure/block/" + encodeURIComponent(b.name), text: b.general ? "General" : b.name }),
        fixed ? muted(entityLabel(b.entity)) : (() => {
          const sel = dropdown("Entity of " + b.name, view().entities.map((e) => [e.name, e.label]), b.entity,
            (v) => change({ op: "set_block", name: b.name, field: "entity", value: v }));
          sel.setAttribute("data-entity-of", b.name);
          return sel;
        })(),
        b.read_only ? muted(b.standalone ? "Standalone" : "Pooled") : (() => {
          const sw = switchInput("Standalone: " + b.name, b.standalone, (on) => change({ op: "set_block", name: b.name, field: "standalone", value: String(on) }));
          sw.setAttribute("data-standalone-of", b.name);
          return sw;
        })(),
        b.read_only ? muted(b.strategy || "None") : (() => {
          const sel = dropdown("Reinvestment strategy of " + b.name, [[NONE, "None"], ...view().strategies.map((x) => [x, x])], b.strategy || NONE,
            (v) => change({ op: "set_block", name: b.name, field: "strategy", value: v === NONE ? "" : v }));
          sel.classList.toggle("blank", !b.strategy);
          sel.setAttribute("data-strategy-of", b.name);
          return sel;
        })(),
        mappingLink(b, b.products),
        mappingLink(b, b.portfolios),
      ],
      small: [b.read_only ? b.source : null, null, null, null, null, null],
      menu: fixed ? null : [
        { label: "Rename", run: async () => {
          const n = await askName({ title: "Rename " + b.name, initial: b.name, action: "Rename", taken: view().taken.filter((x) => x !== b.name) });
          if (n && n !== b.name) change({ op: "rename_block", name: b.name, to: n });
        } },
        { label: "Remove", run: () => change({ op: "remove_block", name: b.name }) }],
    };
  };

  const addEntity = async () => {
    const n = await askName({ title: "New entity", taken: view().taken, action: "Add" });
    if (n) change({ op: "add_entity", name: n });
  };
  const addBlock = async () => {
    const ents = view().entities;
    const pick = dropdown("Entity", ents.map((e) => [e.name, e.label]), ents.length ? ents[0].name : "", () => {});
    pick.id = "new-block-entity";
    const n = await askName({ title: "New block", taken: view().taken, action: "Add",
      after: h("label", { class: "field" }, h("span", { class: "label", text: "Entity" }), pick) });
    if (n) change({ op: "add_block", name: n, entity: pick.value });
  };

  const section = (title, table) => h("section", { class: "kgroup", "data-group": title }, h("div", { class: "gh", text: title }), table);
  const draw = () => {
    fill(frame.body,
      groupGroup(),
      section("Legal entities", controlTable({ name: "entities", columns: [{ label: "Entity" }, { label: "Jurisdiction" }, { label: "Year end" }, { label: "Currency" }],
        rows: view().entities.map(entityRow), add: { label: "Add an entity", run: addEntity, id: "add-entity" } })),
      section("Blocks", controlTable({ name: "blocks", columns: [{ label: "Block" }, { label: "Entity" }, { label: "Standalone" }, { label: "Reinvestment strategy" },
        { label: "Products", align: "right" }, { label: "Portfolios", align: "right" }],
      rows: view().blocks.map(blockRow), add: { label: "Add a block", run: addBlock, id: "add-block" } })));
  };
  shell.setActions([button("Revert", () => (leavePicks(), shell.queueSave(() => {
    data = saved; edits = []; changed.clear(); shell.setDirty(false); draw();
  })), "", { id: "entities-revert" })]);
  shell.setSave(() => shell.queuePageSave(async () => {
    const documents = Object.fromEntries([...changed].map((kind) => [kind, data.documents[kind]]));
    const dry = await api.saveStructure({ documents, edits, dry: true });
    if (!(await confirmStructureSave(dry.plan))) return false;
    saved = data = await api.saveStructure({ documents, edits });
    edits = []; changed.clear();
    shell.setDirty(false); shell.changed(); structureRail(saved, "entities"); draw(); toast("Structure saved");
    return true;
  }), "Save", "Structure");
  draw();
}

pages.register("structure/entities", entitiesPage);
