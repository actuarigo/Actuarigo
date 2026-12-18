// pages/projection_scenarios.js: the projection page's Scenarios, in kit
// rows (PJ3a; D5, P5: behavior as before): this projection's scenario
// sets (its own, or the model's), each a file row whose Browse takes a
// scenario file or its description, and the scenarios it runs (the run
// file's). Where a pick is from: a set this projection has not picked is
// the model's; one it has picked is only this projection's, with Use the
// model's beside it; on the projection that writes the model's pick
// neither is said. Under the groups, muted, who else reads the sets,
// Generate a set and All scenario sets; a change other projections follow
// is the page's one note before saving. The run size is on Summary.

import { api } from "../api.js";
import { h, button, fill, dirname } from "../ui.js";
import { routeShown } from "../shell.js";
import { setName } from "./projection_model.js";
import { chooseScenarioFile } from "../scenariosheet.js";
import { kgroup, row, fileRow, note, sourceField } from "../kit.js";
import { projectionSection, plural } from "./projection_sections.js";

// The products indexed accounts are credited on: their index set is used.
const INDEXED = ["fia", "iul"];

projectionSection("scenarios", {
  title: "Scenarios", card: "scenarios-card", cls: "scenarios",
  ids: () => ["scenarios-card", "field-scenarios.interest", "field-scenarios.index", "field-scenarios", "field-scenarios.run"],
  create(ctx) {
    const { pm, rv, lines, m, choices } = ctx;
    const box = h("div", { class: "kgroups" });
    // describe: "9 scenarios on tenors 3m, 6m, 30y" for the set at path,
    // from the current projection's scenario choices when it is the set it
    // reads, else from the sets in the model's folder.
    const describe = (key, path) => {
      const kind = key === "scenarios.interest" ? "interest" : "index";
      if (path && path === choices[kind + "_file"]) {
        const n = choices[kind + "_count"];
        return kind === "interest" ? `${plural(n, "scenario")} on tenors ${choices.tenors.join(", ")}` : `${plural(n, "scenario")} of ${choices.indices.join(", ")}`;
      }
      const s = ctx.sets.find((x) => x.path === path);
      if (!s) return path ? "read when saved" : "";
      if (s.error) return s.error;
      return `${plural(s.count, "scenario")} ${kind === "interest" ? "on tenors" : "of"} ${s.labels.join(", ")}`;
    };
    const browseStart = (key) => {
      const p = pm.pathOf(key);
      if (p) return p;
      const out = ctx.sets.find((x) => /\/scenarios\/out\/[^/]+$/.test(x.path));
      return out ? dirname(out.path) : m.dir;
    };
    // indexed: a product that runs credits an index (its index set is read).
    const indexed = () => lines.some((l) => INDEXED.includes(l.product) && pm.included(l.name));
    // A message of the projection's that names a set is that set's row's
    // line, said there only; the rest are the section's box (shown once, EM_1).
    const setNote = (key) => (choices.messages || []).find((x) => (x.refs || []).some((r) => r.key === key || r.key === "projection." + key));
    const boxMessages = () => (choices.messages || (choices.error ? [{ text: choices.error }] : []))
      .filter((x) => !["scenarios.interest", "scenarios.index"].some((k) => (x.refs || []).some((r) => r.key === k || r.key === "projection." + k)))
      .filter((x) => !shownOnRow(x.text));
    // where: where the pick is from (only on a projection that may pick its
    // own): "· the model's", or "· only this projection" and Use the
    // model's (name).
    const where = (key, mine) => {
      if (!pm.overriding) return null;
      if (!mine) return h("span", { class: "where", "data-from": "model" }, " · the model's");
      const model = setName(pm.modelPathOf(key)) || "none";
      return h("span", { class: "where", "data-from": "own" }, " · only this projection · ",
        button(`Use the model's (${model})`, () => { pm.revertOwn(key); ctx.setsTouched = true; drawScenarios(); }, "link small", { "data-revert": "" }));
    };
    const setRow = (key, label) => {
      const mine = pm.overriding && key in pm.own;
      const path = pm.pathOf(key);
      if (key === "scenarios.index" && !indexed() && !mine) {
        const r = row(label, h("span", { class: "val", id: "index-none", text: "None needed: no indexed products run" }), { key });
        r.id = "field-" + key;
        return r;
      }
      // The projection's message about this set (setNote) is the row's
      // line, in place of its description; a wrong file just picked
      // (rowNote) is said under the row as well (SCN_1).
      const msg = !ctx.setsTouched ? setNote(key) : null;
      const desc = path && !msg ? describe(key, path) : "";
      const small = [desc ? h("span", { class: "setdesc", text: desc }) : null, where(key, mine),
        msg ? h("span", { "data-field-note": key, title: msg.title || null, text: msg.text }) : null,
        rowNote[key] ? [h("br"), h("span", { "data-set-note": key, text: rowNote[key] })] : null].filter(Boolean);
      // Browse takes the scenario CSV (the Describe this file sheet writes
      // its description) or a description file.
      let picked = null;
      const r = fileRow({ id: "field-" + key, key, label, value: path, name: setName(path), small,
        browse: async () => {
          const res = await chooseScenarioFile(key === "scenarios.interest" ? "interest" : "index", browseStart(key));
          if (!res) return undefined;
          if (res.message) { rowNote[key] = res.message; drawScenarios(); return undefined; }
          picked = res;
          return res.path;
        },
        onPick: async (p) => {
          delete rowNote[key];
          pm.setOwn(key, p);
          ctx.setsTouched = true;
          // A set the sheet just wrote is read for its description line.
          if (picked && (picked.summary || picked.reused)) ctx.sets = (await api.scenarioSets().catch(() => ({ sets: ctx.sets }))).sets;
          drawScenarios();
        } });
      if (mine) r.classList.add("own");
      r.querySelector("[data-browse]").title = "Choose a scenario file (.csv) or its description (.yaml)";
      return r;
    };
    // rowNote: a set row's one line on a wrong file picked.
    const rowNote = {};
    // shownOnRow: the projection's error is a set's own, already on its row
    // (the message is shown once).
    const shownOnRow = (msg) => ["scenarios.interest", "scenarios.index"].some((key) => {
      const s = ctx.sets.find((x) => x.path === pm.pathOf(key));
      return s && s.error && msg.includes(s.error);
    });
    const drawScenarios = () => {
      const shared = pm.sharedWith();
      const modelRun = pm.valueOf("scenarios.run");
      const warn = pm.overriding || pm.readOnly ? "" : pm.sharingWarning(pm.changedSets());
      const running = sourceField({ name: "Scenarios to run", value: rv.scenarios || "", text: true, placeholder: modelRun || "1",
        onValue: (t) => { rv.scenarios = t.trim() || null; pm.touch("run"); } });
      // With no list anywhere the engine runs scenario 1.
      const runRow = row("Scenarios to run", running, { key: "scenarios",
        note: h("span", { id: "field-scenarios.run", text: modelRun ? `Such as 1-9 or 1,3,5; blank runs the model's list (${modelRun})` : "Such as 1-50, 1,3,5 or all; blank runs scenario 1" }) });
      runRow.id = "field-scenarios";
      const msgs = boxMessages();
      const sets = kgroup("Scenario sets", setRow("scenarios.interest", "Interest rates"), setRow("scenarios.index", "Indices"));
      const run = kgroup("Scenarios to run", runRow);
      run.append(h("p", { class: "gnote", id: "scenarios-also" }, shared.length ? `Also used by: ${shared.join(", ")}. ` : "No other projection reads these sets. ",
        ...(routeShown("#/economics/generators") ? [h("a", { href: "#/economics/generators", text: "Generate a set" }), " "] : []),
        h("a", { href: "#/economics/sets", text: "All scenario sets" })));
      fill(box, warn ? note("warn", h("span", { id: "scenarios-shared", text: warn })) : null,
        msgs.length ? note("err", h("span", { id: "scenarios-error" }, msgs.map((x, i) => [i ? " " : null, h("span", { title: x.title || null, text: x.text })]))) : null,
        sets, run);
      ctx.later();
    };
    ctx.drawScenarios = drawScenarios;
    return { draw: () => { drawScenarios(); return [box]; } };
  },
});
