// Unreachable since VP3c (no app.js import; #/period/ redirects to Home): kept for the series that rebuilds sign-off and the analysis of change on a valuation's page (P1).
// Selection and presentation of engine readbacks only.
import { h, fill, button } from "../ui.js";
import { movementsTable, note } from "../kit.js";

const amount = (value) => h("span", {
  class: "kr-number", "data-value": value ?? "",
  title: value == null ? "Not computed" : String(value),
  text: value == null ? "—" : value.toLocaleString(undefined, { maximumSignificantDigits: 12 }),
});
const card = (id, title, ...body) => h("section", { id, class: "card" }, h("h2", { text: title }), body);
const table = (labels, rows) => h("div", { class: "kr-scroll" }, h("table", { class: "kr-table" },
  h("thead", {}, h("tr", {}, labels.map((text) => h("th", { text })))), h("tbody", {}, rows)));
const primaryRoles = ["In-force", "Assets", "Assumptions", "Curves and shocks"];
const ownerKey = (owner) => owner.level + "/" + owner.member;
const ownerText = (level, member) => member ? (level ? level[0].toUpperCase() + level.slice(1) + " " : "") + member : "";

function inputDetails(row) {
  return h("details", {}, h("summary", { class: "kr-note", text: "Inputs" }),
    row.roles.map((role) => h("div", { "data-role-detail": role.role },
      h(role.changed || role.selected ? "strong" : "span", { text: role.role + " · " + (role.summary || "—") }),
      role.inputs.map((input) => h("p", { class: "kr-note", title: input.hash },
        h("code", { text: input.file }), " · " + input.origin)))),
    null);
}

function ladderView(basis, onNodes, selection) {
  const available = basis.rows.find((row) => row.row === "closing")?.totals || [];
  const owners = [...available].sort((a, b) => (a.level === "entity" ? 0 : 1) - (b.level === "entity" ? 0 : 1));
  const holder = h("div");
  const picker = h("select", {
    "aria-label": "Ladder total for", "data-ladder-owner": basis.basis,
    onchange: () => { selection["owner:" + basis.basis] = picker.value; draw(); },
  }, owners.map((owner) => h("option", { value: ownerKey(owner), text: ownerText(owner.level, owner.member) })));
  if (owners.some((owner) => ownerKey(owner) === selection["owner:" + basis.basis])) picker.value = selection["owner:" + basis.basis];
  const roles = (basis.roles || []).filter((role) => primaryRoles.includes(role));
  const draw = () => {
    const owner = owners.find((candidate) => ownerKey(candidate) === picker.value);
    fill(holder, table(["Step", ...roles, owner?.label || "Total", "Movement", "Binding", "Progress"], basis.rows.map((row) => {
      const total = row.totals.find((candidate) => ownerKey(candidate) === picker.value);
      const bindings = row.bindings.filter((binding) => {
        if (!owner) return true;
        if (owner.level === "block") return binding.block === owner.member;
        return owner.level !== "entity" || binding.entity === owner.member;
      });
      return h("tr", { "data-rung": row.row },
        h("th", {}, row.name, inputDetails(row)),
        roles.map((name) => {
          const role = row.roles.find((candidate) => candidate.role === name);
          return h("td", { "data-role": name, "data-changed": role?.changed },
            h(role?.changed || role?.selected ? "strong" : "span", { text: role?.summary || "—" }));
        }),
        h("td", { "data-rung-total": total?.member || "" }, amount(total?.value),
          row.row === "closing" && total?.residual != null ? h("span", {
            class: "kr-note", "data-residual": total.residual,
            text: "residual " + (total.residual === 0 ? "0.0" : String(total.residual)),
          }) : null),
        h("td", {}, amount(total?.movement)),
        h("td", {}, bindings.map((binding) => h("div", { "data-binding-block": binding.block, title: binding.component },
          binding.block + ": ", h("strong", { text: binding.text })))),
        h("td", {}, row.node_ids?.length ? button("Show steps", () => onNodes(row), "link", { "data-rung-nodes": row.row })
          : h("span", { class: "kr-note", text: row.row === "opening" ? "Prior results" : "No separate steps" })));
    })));
  };
  draw();
  return h("div", { "data-aoc-basis": basis.basis }, h("h3", { text: basis.label || basis.basis }),
    h("label", { class: "row" }, "Total for ", picker), holder);
}

function componentView(group) {
  return h("div", { "data-aoc-member": group.member, "data-level": group.level },
    h("h3", { text: ownerText(group.level, group.member) }),
    group.endpoint_components?.length ? h("p", { class: "kr-note", text: group.endpoint_components.join(", ") + " are valued at the endpoints only; their movements appear on the unwind and closing adjustments." }) : null,

    movementsTable({ ...group, showBasisName: false }),
    null);
}

function costsView(basis, onNode) {
  return h("div", { "data-aoc-costs": basis.basis }, h("h3", { text: basis.label || basis.basis }),
    table(["Step", "Projections", "Solves", "Reused results", "Observed time"], basis.rows.map((row) => h("tr", { "data-cost-rung": row.row },
      h("th", {}, row.name),
      h("td", {}, row.cost ? [h("div", { text: "Changed: " + ((row.cost.lines || []).join(", ") || "none") }),
        h("div", { "data-cached-lines": "", text: "Reused: " + ((row.cost.cached_lines || []).join(", ") || "none") })] : "Not run"),
      h("td", {}, row.cost ? String(row.cost.solves) : "—",
        (row.solve_notes || []).map((solve) => h("div", {}, button(solve.label || "Read solve", () => onNode(solve.node), "link", { title: solve.text }))),
        row.omitted?.length ? h("details", {}, h("summary", { class: "kr-note", text: "Endpoint steps omitted" }), h("p", { class: "kr-note", text: row.omitted.join(", ") })) : null),
      h("td", { text: row.cost ? row.cost.reused : "—" }),
      h("td", {}, row.elapsed || "No separate timing", row.runtime?.length ? h("details", {},
        h("summary", { text: "Observed execution" }), row.runtime.map((event) => h("p", {}, button(event.title || "Result", () => onNode(event.id), "link"), " · " + event.state))) : null)))));
}

export function aocSections(data, onNodes, onNode, selection = {}) {
  if (!(data?.ladders || []).length) return [card("period-aoc-ladder", "Analysis of change",
    h("p", {class:"kr-note",text: data?.reason || "Analysis of change is unavailable for this period."}))];
  const ladders = [], components = [], costs = [];
  for (const basis of data.ladders) {
    ladders.push(ladderView(basis, onNodes, selection));
    const entityGroups = (basis.groups || []).filter((group) => group.level === "entity");
    const blockGroups = (basis.groups || []).filter((group) => group.level !== "entity");
    const selected = h("div");
    const picker = h("select", { "aria-label": "Analysis of change block", onchange: () => { selection["block:" + basis.basis] = picker.value; fill(selected,
      blockGroups.filter((group) => group.member === picker.value).map(componentView)); } },
    blockGroups.map((group) => h("option", { value: group.member, text: group.member })));
    if (blockGroups.some((group) => group.member === selection["block:" + basis.basis])) picker.value = selection["block:" + basis.basis];
    if (blockGroups.length) fill(selected, componentView(blockGroups.find((group) => group.member === picker.value) || blockGroups[0]));
    components.push(h("div", { "data-aoc-components": basis.basis }, h("h3", { text: basis.label || basis.basis }),
      entityGroups.map(componentView), blockGroups.length ? [h("label", {}, "Block ", picker), selected] : null));
    costs.push(costsView(basis, onNode));
  }
  return [card("period-aoc-ladder", "Analysis of change › Ladder", ladders),
    card("period-aoc-components", "Components", components),
    card("period-aoc-costs", "Costs", h("p", { class: "kr-note", text: "Changed and reused counts compare keys with the preceding rung. Times and solve iterations are observations from this run; shared nodes can execute in another lane." }), costs)];
}
