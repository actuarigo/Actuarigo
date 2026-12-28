// pages/valuation_groups.js: a valuation's groups of blocks (UP2c), the
// kinds of row of Liabilities' three group subpages, each a kind any basis
// could use (registered in valuation_kinds.js):
//
//   yes_no         a yes or no the file holds, drawn as its two-way choice
//   group_table    the groups the engine forms, a line each: the group,
//                  the business it tests together, and a column for each
//                  group_marks row of its group; "Combine groups…" (the
//                  kit's dialog: a name and a tick for each block) and a
//                  combined group's "Take apart" in its row's menu
//   group_marks    a column of the group_table (drawn by it)
//   block_groups   named sets of blocks: a name, a tick per block (a
//                  column each); added and removed
//   group_numbers  a number per group, the group's rows of this kind one
//                  table (a column each)
//
// Everything said is the server's (GET /api/valuation, valuation_place_
// groups.go): the groups, their words, what applies to each, the counts
// and the words of the controls (a row's parts). A change is an edit of
// the row's members by name, saved by the page's Save; a group the page
// has combined and not saved yet is listed with the blocks ticked, and the
// lines of the groups it takes in are left out, until the server's
// answer to Save lists the groups again.
import { rowKind } from "./valuation_kinds.js";
import { h, segmented, switchInput, modal } from "../ui.js";
import { nameInUse } from "../dom.js";
import { kgroup, row, controlTable, textCell, blankShort } from "../kit.js";
import { uniqueName } from "../itempage.js";
import { askName } from "../model.js";

// word is a row's word by key (its parts).
const word = (r, k) => ((r.parts || []).find((p) => p.value === k) || {}).label || "";

// siblings are the rows of r's group of a kind, on its section or subpage.
const siblings = (r, v, kind) => {
  const groups = [...v.sec.groups, ...(v.sec.subs || []).flatMap((x) => x.groups)];
  const g = groups.find((x) => x.rows.includes(r));
  return g ? g.rows.filter((x) => x.kind === kind) : [];
};

// pending are the names a row's members were edited by on this page that
// the server does not list (a group combined, a set added), while their
// edit stands: by the page's data, then the row's input.
const pendingNames = new WeakMap();
const NONE = {};
const edited = (r, v, name) => v.memberOf(r, { name, value: NONE }) !== NONE;
const standing = (r, v, name) => edited(r, v, name) && v.memberOf(r, { name }) !== null; // not removed again
const pending = (r, v) => {
  let byInput = pendingNames.get(v.data);
  if (!byInput) pendingNames.set(v.data, (byInput = new Map()));
  if (!byInput.has(r.input)) byInput.set(r.input, []);
  const names = byInput.get(r.input);
  const kept = names.filter((n) => standing(r, v, n) && !(r.members || []).some((m) => m.name === n));
  names.splice(0, names.length, ...kept);
  return names;
};
const addPending = (r, v, name) => { const names = pending(r, v); if (!names.includes(name)) names.push(name); };

// blocksOf are a member's blocks as edited (null: taken apart).
const blocksOf = (r, v, m) => {
  const e = v.memberOf(r, { name: m.name, value: NONE });
  return e === NONE ? (m.blocks || []).map((b) => b.name) : e;
};

// namesIn are the names in use: the row's members not taken apart, and
// those pending. taken says a name typed is one of them as the file holds
// it (the server writes a "/" as "-") or as its result files are named
// (sameNames: valuation_place_groups.go SameGroupName); own:
// the set being named, not counted.
const namesIn = (r, v) => [...(r.members || []).filter((m) => blocksOf(r, v, m) !== null).map((m) => m.name), ...pending(r, v)];
export const sameNames = [(n) => n.trim().replaceAll("/", "-").replaceAll("=", "-"), (n) => n.trim().replaceAll("/", "__").replaceAll("=", "-")];
const taken = (r, v, name, own) => sameNames.map((as) => nameInUse(name, namesIn(r, v).filter((n) => n !== own), as)).find(Boolean) || "";

// yes_no: the two-way choice, its blank the row's blank value.
rowKind("yes_no", (r, v) => {
  const val = v.valueOf(r) ?? r.blank_value ?? "";
  const ctl = segmented(r.label, (r.options || []).map((o) => [o.value, o.label]), String(val), (x) => { v.edit(r.input, x); v.draw(); });
  return v.withNote(r, row(r.label, ctl, { note: r.small || null, key: r.input }));
});

// group_marks: drawn as a column of its group's table.
rowKind("group_marks", () => null);

// markCell is a group's mark: its words where the mark does not apply,
// else the kit's two-way choice (a blank the first option).
const markCell = (c, v, g) => {
  const m = (c.members || []).find((x) => x.name === g.name);
  if (!m) return { cell: h("span", { class: "muted", "data-mark": c.input, text: c.blank || "" }) };
  if (m.small) return { cell: h("span", { class: "muted", "data-mark": c.input, "data-fixed": "", text: m.small }) };
  const val = v.memberOf(c, m) ?? "";
  return { cell: segmented(c.label + ": " + g.label, (c.options || []).map((o) => [o.value, o.label]), String(val), (x) => v.editMember(c.input, g.name, x === "" ? null : x)) };
};

// group_table: the groups, a column per mark, Combine groups….
rowKind("group_table", (r, v) => {
  const marks = siblings(r, v, "group_marks");
  const members = r.members || [];
  // The groups the page combined and has not saved: each with its
  // blocks ticked; the lines of the blocks they take in left out.
  const combined = [
    ...members.filter((m) => m.covered && blocksOf(r, v, m) && edited(r, v, m.name)).map((m) => ({ name: m.name, blocks: blocksOf(r, v, m) })),
    ...pending(r, v).map((n) => ({ name: n, blocks: v.memberOf(r, { name: n }) || [] })),
  ].filter((x) => x.blocks.length);
  const covered = new Set(combined.flatMap((x) => x.blocks));
  const lines = [];
  for (const m of members) {
    if (blocksOf(r, v, m) === null) continue; // taken apart
    if (combined.some((x) => x.name === m.name)) continue;
    if ((m.blocks || []).length && m.blocks.every((b) => covered.has(b.name))) continue;
    lines.push({ key: m.name, label: m.label, business: m.small, named: m.covered, saved: true, renamed: m.renamed, blocks: blocksOf(r, v, m) });
  }
  for (const x of combined) {
    const label = (b) => ((r.options || []).find((o) => o.value === b) || {}).label || b;
    lines.push({ key: x.name, label: x.name, business: x.blocks.map(label).join(", "), named: true, saved: false });
  }
  const takeApart = (name) => { v.editMember(r.input, name, null); v.draw(); };
  // A group shown under a name of its own, another having its name in the
  // file: named here (it has no elections or amounts yet to keep).
  const rename = async (g) => {
    const next = await askName({ title: word(r, "rename_title"), initial: g.key, action: word(r, "rename_ok"), check: (n) => taken(r, v, n, g.key) });
    if (!next || next === g.key) return;
    takeApart(g.key);
    v.editMember(r.input, next, g.blocks);
    addPending(r, v, next);
    v.draw();
  };
  const table = controlTable({ name: r.input,
    columns: [{ label: word(r, "group") }, { label: r.label }, ...marks.map((c) => ({ label: c.label }))],
    rows: lines.map((g) => {
      // A group not saved yet: each mark its blank, no control.
      const cells = marks.map((c) => (g.saved ? markCell(c, v, { name: g.key, label: g.label }) : { cell: h("span", { class: "muted", "data-mark": c.input, text: c.blank || "" }) }));
      return { key: g.key, cells: [g.label, g.business, ...cells.map((x) => x.cell)],
        menu: g.named ? [...(g.renamed ? [{ label: word(r, "rename"), run: () => rename(g) }] : []), { label: word(r, "take_apart"), run: () => takeApart(g.key) }] : [] };
    }),
    add: { label: word(r, "combine"), id: "combine-groups", run: () => combine(r, v) } });
  return h("div", { class: "row wide", "data-row": r.input },
    h("div", { class: "lbl" }, h("small", { class: "muted", "data-group-count": "", text: word(r, "count") })), table);
});

// combine is Combine groups…: the kit's dialog, a name and a tick for each
// block; Combine edits the row's members by the name.
// offered says whether a block (an option) may be ticked beside those
// ticked: the server's key of which blocks go together (its description:
// the legal entity) is theirs, or none is ticked.
const offered = (r, o, ticked) => {
  const with1 = (r.options || []).find((x) => ticked.includes(x.value));
  return !with1 || (with1.description || "") === (o.description || "");
};

async function combine(r, v) {
  // The kit's dialog as "New valuation" draws it: a name, and a tick for
  // each block (its entities' ticks); once one is ticked, only the blocks
  // that may go with it are offered.
  const name = h("input", { type: "text", "aria-label": word(r, "name"), spellcheck: false, "data-combine-name": "" });
  const boxes = () => [...ticks.querySelectorAll("input[data-block]")];
  const offer = () => {
    const on = boxes().filter((x) => x.checked).map((x) => x.dataset.block);
    for (const x of boxes()) x.disabled = !x.checked && !offered(r, (r.options || []).find((o) => o.value === x.dataset.block) || {}, on);
  };
  const ticks = h("div", { class: "ventities", "data-combine-blocks": "" }, (r.options || []).map((o) =>
    h("label", { class: "ventity" }, h("span", { text: o.label }), h("input", { type: "checkbox", "data-block": o.value, "aria-label": word(r, "blocks") + ": " + o.label, onchange: offer }))));
  const said = h("div", { class: "errtext", role: "alert", "data-name-taken": "" });
  let made = null;
  await modal({ title: word(r, "title"), body: h("div", { class: "vnewbody" }, kgroup("", row(word(r, "name"), name, { note: word(r, "name_case") }), row(word(r, "blocks"), ticks)), said),
    actions: [{ label: word(r, "cancel") }, { label: word(r, "ok"), primary: true, value: true, run: () => {
      const n = name.value.trim();
      const blocks = [...ticks.querySelectorAll("input[data-block]")].filter((x) => x.checked).map((x) => x.dataset.block);
      // A group taken apart and not saved yet still has its name in the
      // file, with its elections and amounts: not another's until saved.
      said.textContent = taken(r, v, n) || nameInUse(n, (r.members || []).filter((m) => m.covered).map((m) => m.name));
      if (!n || !blocks.length || said.textContent) return false;
      made = { name: n, blocks };
    } }] });
  if (!made) return;
  v.editMember(r.input, made.name, made.blocks);
  if (!(r.members || []).some((m) => m.name === made.name)) addPending(r, v, made.name);
  v.draw();
}

// offeredSwitch is the kit's switch, off and not to be ticked where the
// block may not go with the set's others.
const offeredSwitch = (label, on, can, onChange) => {
  const el = switchInput(label, on, onChange);
  if (!on && !can) el.querySelector("input").disabled = true;
  return el;
};

// block_groups: named sets of blocks, a tick per block, added and removed.
// A set added has a name of its own from the start (set, set_2), so its
// ticks have a set to be saved in; a name another set has is not taken, and
// is said beneath the name.
const refusedName = new WeakMap(); // {input, set, said}: the last name not taken, by the page's data
rowKind("block_groups", (r, v) => {
  const sets = [
    ...(r.members || []).map((m) => ({ name: m.name, blocks: blocksOf(r, v, m) })).filter((x) => x.blocks !== null),
    ...pending(r, v).map((n) => ({ name: n, blocks: v.memberOf(r, { name: n }) || [] })),
  ];
  const refused = refusedName.get(v.data);
  const saidOf = (s) => (refused && refused.input === r.input && refused.set === s.name ? refused.said : null);
  const put = (name, blocks) => {
    refusedName.delete(v.data); // the refusal said beneath a name goes with the next edit
    v.editMember(r.input, name, blocks);
    if (!(r.members || []).some((m) => m.name === name)) addPending(r, v, name);
  };
  const tick = (s, b, on) => {
    // A block is in one set at most: ticked here, it leaves the others.
    if (on) for (const o of sets) if (o !== s && o.blocks.includes(b)) put(o.name, o.blocks.filter((x) => x !== b));
    put(s.name, on ? [...s.blocks, b] : s.blocks.filter((x) => x !== b));
    v.draw();
  };
  const rename = (s, next) => {
    const said = taken(r, v, next, s.name);
    refusedName.delete(v.data);
    if (said) refusedName.set(v.data, { input: r.input, set: s.name, said });
    else if (next) {
      v.editMember(r.input, s.name, null);
      put(next, s.blocks);
    }
    v.draw(); // (a name cleared: the set keeps the one it has)
  };
  const remove = (s) => { refusedName.delete(v.data); v.editMember(r.input, s.name, null); v.draw(); };
  const add = () => { put(uniqueName(namesIn(r, v).map((name) => ({ name })), word(r, "set")), []); v.draw(); };
  // A column per block, its tick in each set.
  const table = controlTable({ name: r.input,
    columns: [{ label: word(r, "name") }, ...(r.options || []).map((o) => ({ label: o.label }))],
    rows: sets.map((s, i) => ({ key: s.name, small: [saidOf(s) || (s.blocks.length ? null : word(r, "no_block"))], cells: [
      textCell(word(r, "name") + " " + (i + 1), s.name, (x) => rename(s, x)),
      ...(r.options || []).map((o) => h("span", { "data-block": o.value },
        offeredSwitch(word(r, "blocks") + ": " + o.label + " in " + s.name, s.blocks.includes(o.value), offered(r, o, s.blocks), (on) => tick(s, o.value, on))))],
    menu: [{ label: word(r, "remove"), run: () => remove(s) }] })),
    add: { label: word(r, "add"), id: "add-set", run: add } });
  const empty = sets.length ? null : h("p", { class: "muted", "data-sub-empty": "", text: r.blank });
  return v.withNote(r, h("div", { class: "row wide", "data-row": r.input }, h("div", { class: "lbl" }, h("span", { text: r.label }), sets.length ? h("small", { class: "muted", "data-name-case": "", text: word(r, "name_case") }) : null), empty, table));
});

// group_numbers: the group's rows of this kind one table, a line per
// group, a column per row; the first row draws it.
rowKind("group_numbers", (r, v) => {
  const cols = siblings(r, v, "group_numbers");
  if (cols[0] !== r) return null;
  const table = controlTable({ name: cols.map((c) => c.input).join(" "),
    columns: [{ label: word(r, "group") }, ...cols.map((c) => ({ label: c.label, align: "right" }))],
    rows: (r.members || []).map((g) => ({ key: g.name,
      cells: [g.label, ...cols.map((c) => {
        const m = (c.members || []).find((x) => x.name === g.name) || { name: g.name, value: null, blank: c.blank };
        const val = v.memberOf(c, m);
        return textCell(c.label + ": " + g.label, val === null || val === undefined ? "" : String(val), (x) => v.editMember(c.input, g.name, x === "" ? null : x), { placeholder: blankShort(m.blank) });
      })],
      small: [g.small || null, ...cols.map(() => null)] })) });
  return h("div", { class: "row wide", "data-row": r.input }, table);
});
