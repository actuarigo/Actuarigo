// scenariosheet.js: Describe this file (SCN_1), the sheet that turns a
// scenario CSV from outside Actuarigo into a scenario set. The server
// sniffs the file (POST /api/scenario-sniff: the scenario and month
// columns, the tenors or indices, percents) and writes the description
// file once the engine's loader has read it (POST /api/scenario-save);
// everything detected is filled in, so a file whose header says it all is
// a confirmation. Used by the projection page's Interest rates and Indices
// rows (chooseScenarioFile) and by Economics › Scenario sets (Add a set
// from a file, Edit).

import { api } from "./api.js";
import { h, fill, modal, basename, pickFile, segmented } from "./ui.js";
import { kgroup, row, dropdown } from "./kit.js";

const plural = (n, one, many) => `${Number(n).toLocaleString()} ${n === 1 ? one : many || one + "s"}`;
const KIND_WORDS = { interest: "interest rate scenarios", index: "index scenarios" };
const ROW_WORDS = { interest: "Interest rates", index: "Indices" };

// summaryText: "3 scenarios · months 0–12 · tenors 3m, 1y, 5y".
export const summaryText = (kind, s) => [plural(s.scenarios, "scenario"), `months ${s.first_month}–${s.last_month}`,
  `${kind === "interest" ? "tenors" : s.labels.length === 1 ? "index" : "indices"} ${s.labels.join(", ")}`].join(" · ");

// describeSheet opens the sheet on a sniff's answer; resolves to the saved
// set ({path, name, summary}), or undefined when canceled.
export function describeSheet(sn) {
  const d = { csv: sn.csv, kind: sn.kind, name: sn.name, delimiter: sn.delimiter, skip_rows: sn.skip_rows, scenario: sn.scenario, time: sn.time,
    columns: sn.columns.map((c) => ({ ...c })), percent: !!sn.percent, rate_type: sn.rate_type || "spot", compounding: sn.compounding || "annual", edit: sn.edit || "" };
  const interest = d.kind === "interest";
  const summary = h("p", { id: "sheet-summary" });
  const err = h("div", { class: "errtext", id: "sheet-error", role: "alert" });
  let seq = 0;
  let saving = false;
  const say = (s, problem) => {
    fill(summary, h("strong", { text: d.name + ": " }), s ? summaryText(d.kind, s) : h("span", { class: "muted", text: "not read yet" }));
    err.textContent = problem || "";
  };
  // check reads the description as it stands (nothing written).
  const check = async () => {
    if (saving) return;
    const n = ++seq;
    const r = await api.scenarioSave({ ...d, dry: true, header: sn.headers }).catch((e) => ({ error: e.message }));
    if (n !== seq) return;
    say(r.summary, r.error);
    if (Array.isArray(r.not_read)) drawNotRead(r.not_read);
  };
  // Not read: the columns the description does not use, as the server
  // says (the sniff's, then each check's for the current choices).
  const notReadBox = h("div");
  const drawNotRead = (left) => {
    fill(notReadBox, left && left.length ? h("p", { class: "muted small", id: "sheet-not-read", text: `Not read: ${left.length === 1 ? "column" : "columns"} ${left.join(", ")}` }) : null);
  };
  const columnSelect = (label, key) => dropdown(label, sn.headers.map((x) => [x, x]), d[key], (v) => { d[key] = v; check(); });
  const text = (label, value, onValue, attrs) => h("input", { type: "text", value: value || "", "aria-label": label, spellcheck: false, ...attrs,
    oninput: (e) => onValue(e.target.value.trim()), onchange: check });
  const colRows = d.columns.map((c) => row(c.column, interest
    ? text(`Tenor of ${c.column}`, c.tenor, (v) => { c.tenor = v; }, { "data-tenor": c.column, class: "narrow" })
    : text(`Index name of ${c.column}`, c.index, (v) => { c.index = v; }, { "data-index": c.column })));
  const more = interest ? h("details", { id: "sheet-more" }, h("summary", { text: "More" }),
    kgroup("", row("Rate type", segmented("Rate type", [["spot", "Spot"], ["par", "Par"]], d.rate_type, (v) => { d.rate_type = v; check(); })),
      row("Compounding", segmented("Compounding", [["annual", "Annual"], ["semiannual", "Semiannual"], ["continuous", "Continuous"]], d.compounding, (v) => { d.compounding = v; check(); })))) : null;
  const body = h("div", { class: "describe-sheet", "data-sheet": d.kind },
    summary,
    sn.note ? h("p", { class: "muted small", id: "sheet-note", text: sn.note }) : null,
    kgroup("",
      row("Name", d.edit ? h("span", { class: "val", text: d.name }) : text("Name", d.name, (v) => { d.name = v; say(null); }, { id: "sheet-name" })),
      row("Scenario column", columnSelect("Scenario column", "scenario")),
      row("Month column", columnSelect("Month column", "time"))),
    kgroup(interest ? "Tenors" : "Indices", ...colRows,
      interest ? row("Rates are", segmented("Rates are", [[false, "Decimals"], [true, "Percents"]], d.percent, (v) => { d.percent = v; check(); })) : null),
    more,
    notReadBox,
    err);
  drawNotRead(sn.not_read);
  say(sn.summary, sn.problem);
  let saved;
  return modal({ title: "Describe this file", wide: true, body,
    actions: [{ label: "Cancel" }, { label: "Save", primary: true, value: "ok", run: async () => {
      if (saving) return false;
      saving = true;
      ++seq; // An earlier preview must not replace a save error.
      const submitted = structuredClone(d);
      const dialog = body.closest("dialog");
      const controls = dialog.querySelectorAll("button:enabled, input:enabled, select:enabled");
      for (const control of controls) control.disabled = true;
      const blockEscape = (e) => { e.preventDefault(); e.stopImmediatePropagation(); };
      dialog.addEventListener("cancel", blockEscape, true);
      const r = await api.scenarioSave(submitted).catch((e) => ({ error: e.message }));
      if (r.error) {
        saving = false;
        dialog.removeEventListener("cancel", blockEscape, true);
        for (const control of controls) control.disabled = false;
        err.textContent = r.error;
        return false;
      }
      saved = r;
      return true;
    } }] }).then((v) => (v === "ok" ? saved : undefined));
}

// describeFile sniffs a CSV (or reopens a described .yaml, edit) and shows
// the sheet. Resolves to {path, name, summary} saved (or the description
// already reading the CSV, reused), {message} when the file cannot be
// described, or undefined when canceled.
export async function describeFile(path, kind, edit) {
  const sn = await api.scenarioSniff({ path, kind, edit: !!edit }).catch((e) => ({ error: e.message }));
  if (sn.error) return { message: sn.error };
  if (sn.existing) return { path: sn.existing, name: basename(sn.existing).replace(/\.yaml$/, ""), reused: true };
  return describeSheet(sn);
}

// chooseScenarioFile is Browse for a scenario set of kind: a .csv opens the
// sheet, a .yaml is taken as it is (a description of the other kind said
// in one line), anything else one line. Resolves to {path} chosen, {message}
// to show under the row, or undefined when nothing was chosen.
export async function chooseScenarioFile(kind, start) {
  const p = await pickFile({ start, title: "Choose a scenario file (.csv) or its description (.yaml)" });
  if (!p) return undefined;
  const name = basename(p);
  if (/\.csv$/i.test(p)) {
    const r = await describeFile(p, kind);
    if (!r) return undefined;
    return r.message ? { message: r.message } : r;
  }
  if (/\.ya?ml$/i.test(p)) {
    const r = await api.scenarioSniff({ path: p, kind }).catch(() => ({}));
    const other = kind === "interest" ? "index" : "interest";
    if (r.layout_kind === other) return { message: `${name} describes ${KIND_WORDS[other]}; choose it under ${ROW_WORDS[other]}.` };
    return { path: p };
  }
  return { message: `${name} isn't a scenario file. Choose the scenario CSV, or its description file.` };
}

// addSetFromFile is Economics › Scenario sets' Add a set from a file: the
// kind (two tiles), the file, the sheet. Resolves as describeFile.
export async function addSetFromFile(start) {
  let kind;
  const tile = (k, title, line) => h("button", { type: "button", class: "tile", "data-kind-tile": k, onclick: () => { kind = k; document.querySelector("dialog .dfoot .primary")?.click(); } },
    h("strong", { text: title }), h("span", { class: "small muted", text: line }));
  const v = await modal({ title: "Add a set from a file", body: h("div", { class: "tiles" },
    tile("interest", "Interest rates", "A rate per scenario, month and tenor"), tile("index", "Indices", "An index level per scenario and month")),
  actions: [{ label: "Cancel" }, { label: "Next", primary: true, value: "ok", run: () => !!kind }] });
  if (v !== "ok" || !kind) return undefined;
  const p = await pickFile({ start, title: "Choose a scenario file (.csv)" });
  if (!p) return undefined;
  if (!/\.csv$/i.test(p)) return { message: `${basename(p)} isn't a scenario file. Choose the scenario CSV.`, kind };
  const r = await describeFile(p, kind);
  return r ? { ...r, kind } : undefined;
}
