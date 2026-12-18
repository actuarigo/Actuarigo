// pages/valuation_dated.js: a scenario set read from a file published for
// one date (UP2e, kind dated_scenario_file): the frame's scenario file row
// (valuation.js scenarioFileRow, v.scenarioFile), its choice the server's
// (valuation_filechoice.js): the file another row holds, a file picked as
// it is, or none. What the row says, the file picked included, is the
// server's (POST /api/valuation/scenario-file with the row's input).
// Registered as a row kind (valuation_kinds.js).
import { rowKind } from "./valuation_kinds.js";
import { api } from "../api.js";
import { fileChoice } from "./valuation_filechoice.js";

rowKind("dated_scenario_file", (r, v) => v.scenarioFile(r, {
  choose: fileChoice(r, v, (path) => api.valuationScenarioFile(v.name, path, r.input), "dated-file"),
}));
