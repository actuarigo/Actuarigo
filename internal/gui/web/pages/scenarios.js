// pages/scenarios.js: Economics › Scenario sets, the interest rate and
// index scenario sets in the model's folder (/api/scenario-sets): each
// set's kind, scenarios, tenors or indices, and the projections reading it
// (each linking to its Settings Scenarios card, switching to it), and Use
// in <the current projection>, which names it there as its Settings page
// would (useScenarioSets). No fields: each projection picks its sets on
// Projections › Settings; a set comes from Economics › Generators, or from
// a scenario CSV through Add a set from a file (the Describe this file
// sheet, scenariosheet.js), whose sets offer Edit (SCN_1).

import { api } from "../api.js";
import { h, button, toast, fill, dirname } from "../ui.js";
import { relTo } from "../picker.js";
import { pages, shell, routeShown } from "../shell.js";
import { useScenarioSets } from "./projection_model.js";
import { addSetFromFile, describeFile } from "../scenariosheet.js";

const KIND = { interest: "Interest", index: "Index" };


pages.register("economics/sets", async ({ shown }) => {
  const main = shell.main();
  shell.setCrumbs([]);
  const draw = async () => {
    const [r, list, st] = await Promise.all([api.scenarioSets(), api.projections(true).catch(() => ({ projections: [] })), api.state()]);
    if (!shown()) return;
    // A set's file as the page shows it: relative to the model's folder.
    const dir = dirname(st.projection || "") + "/";
    const fileText = (p) => relTo(dir, p);
    const cur = list.projections.find((p) => p.current);
    const use = async (s) => {
      const name = await useScenarioSets({ [s.kind === "interest" ? "scenarios.interest" : "scenarios.index"]: s.path });
      if (!name) return;
      shell.changed();
      toast(`${name} now reads ${s.name}`);
      await draw();
    };
    // A set the sheet wrote reopens on it.
    const edit = async (s) => {
      const r = await describeFile(s.path, s.kind, true);
      if (!r) return;
      if (r.message) { toast(r.message); return; }
      toast(`Saved ${r.name}`);
      await draw();
    };
    const add = async () => {
      const r = await addSetFromFile(dir);
      if (!r) return;
      if (r.message) { fill(note, r.message); return; }
      fill(note);
      toast(r.reused ? `${r.name} already describes this file` : `Added ${r.name}`);
      await draw();
    };
    const note = h("p", { class: "help", id: "sets-note" });
    const row = (s) => h("tr", { "data-set": s.name, "data-kind": s.kind, "data-path": s.path },
      h("td", {}, h("strong", { text: s.name }), h("div", { class: "small muted mono", text: fileText(s.path) })),
      h("td", { text: KIND[s.kind] }),
      h("td", { class: "num", text: s.error ? "—" : s.count.toLocaleString() }),
      h("td", { class: "small" }, s.error ? h("span", { class: "errtext", text: s.error }) : s.labels.join(", ")),
      h("td", { class: "small readby" }, s.read_by.length ? s.read_by.flatMap((n, i) => [i ? ", " : null,
        h("a", { href: "#/projection/" + encodeURIComponent(n) + "?s=scenarios-card", text: n, "data-projection": n })]).filter(Boolean)
        : h("span", { class: "faint", text: "none" })),
      h("td", { class: "acts" }, cur && !s.error && !s.read_by.includes(cur.name) && !cur.warning
        ? button(`Use in ${cur.name}`, () => use(s), "small", { "data-use": s.name }) : null,
        s.described ? button("Edit", () => edit(s), "small", { "data-edit": s.name }) : null));
    fill(main,
      h("h1", { text: "Scenario sets" }),
      h("p", { class: "muted" }, "The interest rate and index scenario sets in this model's folder. Each projection picks its own on its page's ",
        h("a", { href: "#/projection?s=scenarios-card", text: "Scenarios" }), ", or uses the model's."),
      r.sets.length ? h("div", { class: "card" }, h("div", { class: "tablewrap" }, h("table", { class: "lines sets" },
        h("thead", {}, h("tr", {}, ["Set", "Kind", "Scenarios", "Tenors / indices", "Read by", ""].map((t) => h("th", { text: t })))),
        h("tbody", {}, r.sets.map(row)))))
        : h("p", { class: "muted", text: "No scenario sets in this model's folder yet." }),
      h("p", { class: "small row" }, button("Add a set from a file", add, "small", { id: "add-set-from-file" }),
        routeShown("#/economics/generators") ? h("span", {}, h("a", { href: "#/economics/generators", id: "generate-a-set", text: "Generate a set" }), " (AIRG, forward curve or a custom deterministic set) in Economics › Generators.") : null),
      note);
  };
  await draw();
});
