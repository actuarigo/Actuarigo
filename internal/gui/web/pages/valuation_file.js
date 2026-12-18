// pages/valuation_file.js: a file row (IP2c §0.3, kind file), any
// basis's: a file the run reads that the model does not otherwise import
// (a close's actuals). The frame's file row (valuation.js scenarioFileRow,
// v.scenarioFile): the file's name on the right and, under the label, its
// small print with its count of rows; a file that cannot be found or read
// the page's one red line. Its choice is the shared file choice
// (valuation_filechoice.js: a file picked as it is, or none). What the
// row says is the server's (POST /api/valuation/file with the row's
// input): a file the program does not understand has its refusal as the
// line beneath the row, the saved file's from the page (r.note), a file
// picked and not saved yet from the server's answer. A row of a group
// drawn per legal entity (r.member, IP2d) is that entity's own file: its
// value and edit the member's. Registered as a row kind
// (valuation_kinds.js).
import { rowKind } from "./valuation_kinds.js";
import { api } from "../api.js";
import { formula } from "../kit.js";
import { fileChoice } from "./valuation_filechoice.js";

rowKind("file", (r, v) => {
  // The line the server said of a file picked, kept on the row while
  // that file is the row's unsaved value.
  const say = (path) => api.valuationFile(v.name, path, r.input).then((said) => { r.picked = { path, line: said.line || "" }; return said; });
  const own = r.member ? { key: r.input + "@" + r.member, value: () => v.memberOf(r, { name: r.member, value: r.value }), set: (x) => v.editMember(r.input, r.member, x) } : {};
  const [el, note] = v.scenarioFile(r, { choose: fileChoice(r, v, say, "file"), ...own });
  el.dataset.fileRow = r.input;
  if (r.member) el.dataset.member = r.member;
  const value = r.member ? own.value() : v.valueOf(r);
  const picked = r.picked && value === r.picked.path && value !== r.value ? r.picked : null;
  if (picked) return [el, picked.line ? formula(picked.line) : null];
  return [el, value === r.value ? note : null];
});
