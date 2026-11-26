// pages/valuation_dated.js: a scenario set read from a file published for
// one date (UP2e, kind dated_scenario_file): the frame's scenario file row
// (valuation.js scenarioFileRow, v.scenarioFile), its choice the server's
// (r.options; a menu closed with nothing picked leaves the row as it is):
// the file another row holds ("same:<input>", offered while that row
// holds one and this row another), a file picked as it is ("pick"), or
// none (""). What the row says, the file picked included, is the
// server's (POST /api/valuation/scenario-file with the row's input).
// Registered as a row kind (valuation_kinds.js).
import { rowKind } from "./valuation_kinds.js";
import { api } from "../api.js";
import { pickFile } from "../ui.js";
import { menuAt } from "../kit.js";

rowKind("dated_scenario_file", (r, v) => v.scenarioFile(r, {
  choose: (start, el) => new Promise((done) => {
    const mine = v.current(r.input);
    const shared = (o) => (o.value.startsWith("same:") ? v.current(o.value.slice(5)) : "");
    const items = (r.options || []).filter((o) => (o.value.startsWith("same:") ? shared(o) && shared(o) !== mine : o.value !== "" || mine));
    menuAt(el, items.map((o) => ({ label: o.label, value: o.value })), async (x) => {
      if (x === "") return done({ path: "", said: { name: "", small: r.words || "", error: "" } });
      const path = x === "pick" ? await pickFile({ start, title: items.find((o) => o.value === "pick").label }) : x.startsWith("same:") ? shared({ value: x }) : x;
      if (!path) return done(undefined);
      done({ path, said: await api.valuationScenarioFile(v.name, path, r.input).catch((e) => ({ name: "", small: "", error: String(e.message || e) })) });
    }, { name: "dated-file" });
  }),
}));
