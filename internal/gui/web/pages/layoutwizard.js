// pages/layoutwizard.js: Assets › File formats › New file format…
// (#/assets/formats/new[?record=&sample=&back=]) and Edit
// (#/assets/formats/edit?layout=[&sample=&back=]): one page, six steps down
// it, each opening when the one above is complete and staying editable: the
// sample file and how it is split, what the file holds, which column gives
// each field, how each value is written (codes, scales, dates, lists), the
// columns the holding rules vary by, and a preview read by the engine's own
// loader and reader before Save. The state is the layout file's own
// structure (fields, attributes, file, name, record), so a layout opened and
// saved unchanged is the same file; the server renders and parses it
// (/api/layouts/preview), and under Advanced its YAML shows, live. back is
// where Save and Cancel return, else the route it was opened from
// (shell.previousRoute), else the list.
//
// Step 2 is what the file holds (a record: bond holdings, external
// holdings, external cash flows, from GET /api/layouts/catalogs), saved as
// the layout's record: in the model's formats/assets/ folder. Opened with
// record= (where the user started already asked it), or on an edit, step 2
// shows the record as text, with "change" on a new format. A new format's
// name starts as the sample file's. The fields the engine does not model yet
// (reserved) are not offered; a layout that maps one says so on step 3, with
// Remove. Bond files get coupon type codes, percent coupons and rating
// presets; cash flow files their fields in groups (keys, flows, balances), a
// sign flip for negative flows, a check against a holdings file and the
// first asset's balances. A wide cash flow file is refused, pointing to
// tools/convert_asset_cashflows.py. A new format's back= route gets
// &layout=<the saved file> (Holdings files' Add buttons then add their file
// through it).
//
// AM5a: an asset file's wizard is drawn on the kit: the page frame (its
// crumb, the step's title, Save in the footer) and the steps as its index,
// one step per page (step=<n> in the route, kept as the user moves; Back
// and Next under each step). What the file holds lists the holdings
// records, then the files read beside one, then the purchase universe, the
// red-line note (assets.StructuredRedLine) under the holdings records and
// on External asset holdings' row. A holdings record's optional fields are
// drawn in groups (wizardField.group): a group that applies only to some
// rows (floating ones, a structure's) shows when the sample has such rows,
// with their count, and is folded into one muted row when it has none; a
// group's unmapped fields fold into one muted row, "Map one ›". A
// structured file's Structure control (its counts) picks which
// structure's groups show (not saved). Each field's row shows its short
// note; the focused row's full help sits in a box under its group. A bond
// file's Sinking funds group ends with the principal schedule file's row
// and its Calls group with the call rule's formula line; "Where the
// schedules are" filters the Sinking funds rows (not saved).
//
// In-force file formats are mapped on a product's Policies › In-force file
// page (pages/policies.js, UI01_6a), not here.

import { api } from "../api.js";
import { typedName } from "../dom.js";
import { h, button, num as typedNumber, checkNumber, toast, basename, fill, pickFile, snake, segmented, askText } from "../ui.js";
import { shell } from "../shell.js";
import { words, matchesAll } from "../search.js";
import { model } from "../model.js";
import { note } from "../kit.js";
import { noColumnNote } from "../inforcepage.js";

const DELIMS = [[",", "comma"], ["|", "pipe"], ["\t", "tab"], [";", "semicolon"]];
const delimChar = (d) => ({ comma: ",", pipe: "|", tab: "\t", "\\t": "\t" })[String(d || "").toLowerCase()] || d || "";
const SCALES = [["1", "as written"], ["0.01", "percent (÷ 100)"], ["0.0001", "basis points (÷ 10,000)"], ["cents", "cents (÷ 100)"], ["1000", "in thousands (× 1,000)"], ["other", "other factor…"]];
// plain is a field's name in words; asset_class is shown as "sector".
const plain = (name) => (name === "asset_class" ? "sector" : name.replace(/_/g, " "));
const cap = (s) => (s ? s[0].toUpperCase() + s.slice(1) : s);
const num = (x) => (Number.isInteger(x) ? String(x) : String(+x.toPrecision(12)));
// Obvious codes for a choice: the file value, upper case → the engine's.
const OBVIOUS = { M: "M", F: "F", MALE: "M", FEMALE: "F", Y: "Y", N: "N", YES: "Y", NO: "N", TRUE: "Y", FALSE: "N", S: "smoker", NS: "nonsmoker" };
// Codes by field, where a field's obvious codes are its own (coupon type).
const CODES = { coupon_type: { FIXED: "fixed", FIX: "fixed", F: "fixed", FXD: "fixed", FLOAT: "float", FLT: "float", FRN: "float", FLOATING: "float", V: "float", VAR: "float", VARIABLE: "float" } };
// The cash flow file's flows (signs can be flipped), the ones whose "Not in
// this file" is 0 every month (a constant: the reader needs them mapped),
// and its balances.
const FLOWS = ["interest", "principal", "scheduled_principal", "prepayment", "default_loss", "recovery"];
const ZERO_OK = ["interest", "principal", "scheduled_principal", "prepayment"];
const BALANCES = ["par_balance", "book_value_balance", "market_value_balance"];
// mostly: more than half of the values pass.
const mostly = (xs, ok) => xs.length > 0 && xs.filter(ok).length * 2 > xs.length;
// normRating is a rating code as the presets look it up (normRating in
// layoutwizard_assets.go).
const normRating = (v) => String(v).trim().toUpperCase().replace(/[−–]/g, "-").replace(/\s+/g, "");
const CASHFLOWS = "external_cashflows";
// The holdings records whose optional fields are drawn in groups (AM5a),
// and the structures a structured file's Structure control offers.
const GROUPED = ["bond_holdings", "mortgage_holdings", "structured_holdings"];
// The asset wizard's index words for its longer step titles.
const RAIL_TITLES = { 4: "How values are written", 5: "Columns to vary by" };
const STRUCTURES = ["cmbs", "clo", "abs"];
// An asset file's rates, written as decimals: only these are offered
// percent (a book value's help mentions accrued interest; a flow is
// interest, not a rate).
const ASSET_RATES = ["coupon_rate", "cap", "floor", "default_rate"];

// The asset records in groups, as What the file holds lists them (AM5a):
// the holdings records, the files read beside one, the purchase universe.
const HOLDINGS_RECORDS = ["bond_holdings", "mortgage_holdings", "structured_holdings", "external_holdings"];
const BESIDE_RECORDS = ["bond_principal_schedule", "bond_call_schedule", "mortgage_penalties", "external_cashflows"];
const RECORD_GROUPS = [["Holdings", HOLDINGS_RECORDS], ["Files read beside a holdings file", BESIDE_RECORDS], ["For a strategy", ["purchase_universe"]]];

// recordChoices is the list of asset records to choose from, in their
// groups (a record in none last), each a radio named name with its one
// line; redLine (assets.StructuredRedLine) under the holdings group and on
// External asset holdings' row. onPick(record) on a change.
export function recordChoices(records, value, name, onPick, redLine, opt = {}) {
  const radio = (c) => h("label", { class: "row radio wrecord" },
    h("input", { type: "radio", name, value: c.record, checked: value === c.record, disabled: !!opt.disabled && value !== c.record, "data-record": c.record, onchange: () => onPick(c.record) }),
    h("span", {}, h("strong", { text: c.name }), h("span", { class: "muted small", text: " — " + c.help }),
      c.record === "external_holdings" && redLine ? h("small", { class: "help redline", "data-red-line": "external", text: redLine }) : null));
  const placed = new Set(RECORD_GROUPS.flatMap(([, rs]) => rs));
  const groups = [...RECORD_GROUPS, ["Other files", records.map((c) => c.record).filter((r) => !placed.has(r))]];
  return h("div", { class: "stack", id: opt.id || null }, groups.map(([title, rs]) => {
    const cs = rs.map((r) => records.find((c) => c.record === r)).filter(Boolean);
    if (!cs.length) return null;
    return h("section", { class: "kgroup", "data-record-group": title }, h("div", { class: "gh", text: title }), h("div", { class: "group stack" }, cs.map(radio),
      title === "Holdings" && redLine ? h("div", { class: "note warn small", "data-red-line": "holdings", text: redLine }) : null));
  }));
}

// railStep is the open wizard's step chooser, for the index's clicks.
let railStep = null;

// openWizard draws the wizard: edit, the layout file to change (else new).
export async function openWizard({ edit, query }) {
  const shown = shell.opened();
  const main = shell.main();
  shell.setCrumbs([{ label: edit ? "Edit " + basename(edit) : "New file format" }]);
  shell.offerAdvanced();
  fill(main, h("p", { class: "muted", text: "Opening…" }));
  const m = await model();
  const layouts = (await api.assetLayouts()).layouts;
  const cats = await api.layoutCatalogs();
  const records = cats.catalogs.filter((c) => c.asset);
  const opened = await api.layoutOpen(edit || "", !edit ? (records.find((c) => c.record === query.get("record")) || records[0]).record : undefined);
  if (!shown()) return;

  // ---- the state ------------------------------------------------------
  const L = opened.layout || { name: "", file: { type: "" }, fields: {}, attributes: {} };
  L.fields = L.fields || {};
  L.attributes = L.attributes || {};
  L.record = opened.record;
  const W = {
    record: opened.record, holdings: "", holdingsLayout: "",
    sample: query.get("sample") || "",
    catalog: opened.fields, sniff: null, preview: null,
    sniffReq: {}, suggested: new Set(), scaleKind: {}, optSearch: "", showOptional: false,
    fileName: edit ? basename(edit) : "",
    // recordFixed: the record came with the route (asked where the user
    // started); nameAuto: the name is still the one made from the sample.
    recordFixed: !edit && !!query.get("record"), nameAuto: !edit,
    // declined: fields the user set to "Not in this file", not suggested
    // again; openGroups: the optional fields' groups open (AM5a).
    declined: new Set(), openGroups: new Set(),
    // period: what the user said each cash flow row's period is, date or
    // month ("": what the format maps), kept while its column is not chosen.
    period: "",
  };
  if (edit) {
    const f = L.file || {};
    W.sniffReq = { type: f.type, delimiter: f.type === "delimited" ? delimChar(f.delimiter || ",") : "", skip_rows: f.skip_rows || 0, header: f.type === "delimited" ? !!f.header : undefined };
    if (f.type === "fixed_width") W.sniffReq.breaks = fixedBreaks(L);
  }

  const sections = {};
  const page = h("div", { class: "stack wizard" });
  const yamlBox = h("pre", { class: "mono small yamlpanel" });
  const titles = {};
  const step = (n, title, sub) => (titles[n] = title, sections[n] = h("section", { class: "card wstep", id: "step-" + n, "data-step": n },
    h("header", {}, h("h2", {}, h("span", { class: "stepno", text: n }), " ", title), sub ? h("p", { class: "muted small", text: sub }) : null), h("div", { class: "wbody" }), h("div", { class: "row wnav" })));
  [step(1, "Sample file", "A file in this format: its first rows show how it is written."),
    step(2, "What the file holds", "Saved in the format: every file in it is read as this kind of record."),
    step(3, "Match the fields", "Which column gives each field."),
    step(4, "How each value is written"),
    step(5, "Columns to vary assumptions by"),
    step(6, "Check and save")].forEach((s) => page.append(s));
  const yamlCard = h("section", { class: "card hidden", id: "w-yaml" }, h("header", {}, h("h2", { text: "The file being built" })), yamlBox);
  // An asset file's wizard: the kit's frame, one step per page (AM5a).
  const stepOf = (v) => (v === "attributes" ? 5 : Math.min(6, Math.max(1, parseInt(v, 10) || 1)));
  W.step = stepOf(query.get("step"));
  const frameCrumbs = () => [{ label: "File formats", href: "#/assets/formats" }, { label: edit ? "Edit " + basename(edit) : "New file format" }];
  const frame = shell.frame({ crumbs: frameCrumbs(), title: "" });
  if (frame) {
    page.classList.add("paged");
    fill(frame.body, page, yamlCard);
    fill(main, frame.el);
  } else fill(main, page, yamlCard);
  const body = (n) => sections[n].querySelector(".wbody");
  const dirty = () => { shell.setDirty(true); schedule(); };
  const save = () => shell.queuePageSave(writeFormat);
  shell.setSave(save, "Save", "the file format");
  // Where Save and Cancel go back to: the back= route; else the route the
  // wizard was opened from, unless that is a File formats page itself or
  // there is none (a reload or a direct link); else (back "") the formats
  // list.
  const backArg = query.get("back") || "";
  const prev = shell.previousRoute();
  const back = backArg.startsWith("#/") ? backArg
    : prev.startsWith("#/") && !/^#\/(liabilities|assets)\/formats(\/|\?|$)/.test(prev) ? prev : "";
  const home = "#/assets/formats";
  shell.setActions([button("Cancel", () => (location.hash = back || home), "small")]);

  // ---- columns ----------------------------------------------------------
  const cols = () => (W.sniff ? W.sniff.columns : []);
  const fixed = () => W.sniff && W.sniff.file_type === "fixed_width";
  const header = () => W.sniff && W.sniff.header;
  // colOf is the column a spec reads, or null.
  const colOf = (sp) => {
    if (!sp || sp.value !== undefined) return null;
    if (sp.column !== undefined) return cols().find((c) => c.name.trim().toLowerCase() === String(sp.column).trim().toLowerCase()) || null;
    if (sp.position !== undefined) return cols()[sp.position - 1] || null;
    if (sp.start !== undefined) return cols().find((c) => c.start === sp.start && c.length === sp.length) || null;
    return null;
  };
  // multiOf is a list field read from several columns or given a constant
  // list: the wizard keeps it as the file has it, read-only (set on the
  // product page).
  const multiOf = (sp) => !!(sp && (sp.columns || sp.positions || sp.value_list));
  const multiText = (sp) => sp.value_list ? "always " + sp.value_list.join(" | ")
    : "columns " + (sp.positions || sp.columns.map((c) => (typeof c === "object" ? `${c.start}–${c.start + c.length - 1}` : c))).join(", ");
  const sourceOf = (c) => (fixed() ? { start: c.start, length: c.length } : header() ? { column: c.name } : { position: c.index + 1 });
  const setSource = (sp, c) => {
    ["column", "position", "start", "length", "value"].forEach((k) => delete sp[k]);
    Object.assign(sp, c ? sourceOf(c) : { value: "" });
  };
  const colLabel = (c) => c.name + (c.samples.length ? "  —  " + c.samples.slice(0, 3).join(", ") : "  —  (blank)");
  // absentOf is what the preview says an input whose column the sample
  // lacks reads instead (read_from, blank), or null; colFor the column an
  // input reads: its own, else the one headed with its own name that the
  // reader takes in its place (the run reads the same).
  const absentOf = (name, attribute) => ((W.preview && W.preview.absent) || []).find((a) => a.name === name && !!a.attribute === !!attribute) || null;
  const colFor = (name, sp, attribute) => {
    const c = colOf(sp);
    if (c) return c;
    const a = absentOf(name, attribute);
    return a && a.read_from ? cols().find((x) => x.name.trim().toLowerCase() === a.read_from.trim().toLowerCase()) || null : null;
  };
  const noun = () => (!W.record || W.record === "in_force" ? "policy" : "holding");

  // suggest matches, in a new layout, the fields not yet matched to the
  // columns whose header names them, tagged "suggested" until confirmed.
  function suggest() {
    if (edit || !W.sniff || W.sniff.error) return;
    for (const [name, idx] of Object.entries(W.sniff.suggest)) {
      const f = W.catalog.find((x) => x.name === name);
      if (!f || L.fields[name] || f.reserved || W.declined.has(name)) continue;
      const sp = {};
      setSource(sp, cols()[idx]);
      applyPresets(f, sp, cols()[idx]);
      L.fields[name] = sp;
      W.suggested.add(name);
    }
    // A cash flow file reads date or month, and principal or its split.
    if (W.record === CASHFLOWS) {
      const drop = (n) => { if (W.suggested.has(n)) { delete L.fields[n]; W.suggested.delete(n); } };
      if (W.period || (L.fields.date && L.fields.month)) drop(W.period === "month" ? "date" : "month");
      if (L.fields.principal && (L.fields.scheduled_principal || L.fields.prepayment)) { drop("scheduled_principal"); drop("prepayment"); }
    }
  }

  // suggestName names a new format after its sample file: the file's name
  // without its extension, _ and - as spaces, and " format" when a format
  // already has that name (or its file name).
  function suggestName() {
    if (edit || !W.nameAuto || !W.sample) return;
    let n = basename(W.sample).replace(/\.[^.]*$/, "").replace(/[_-]+/g, " ").replace(/\s+/g, " ").trim();
    if (!n) return;
    const clash = (x) => layouts.some((l) => (l.name || "").trim().toLowerCase() === x.toLowerCase() || basename(l.path) === snake(x) + ".yaml");
    if (clash(n)) n += " format";
    L.name = n;
    W.fileName = snake(n) + ".yaml";
  }

  // ---- step 1 -------------------------------------------------------------
  // (Queued, as a write is: a save asked for meanwhile waits for it.)
  const resniff = () => shell.queueSave(() => shell.untilLeaving(readSample()));
  async function readSample() {
    const req = { path: W.sample, ...W.sniffReq, record: W.record };
    const prev = W.sniff;
    W.sniff = await api.layoutSniff(req);
    // The layout's file block follows what the sample is read as.
    const s = W.sniff;
    const before = JSON.stringify(L.file);
    if (s.file_type === "delimited") {
      const d = DELIMS.find(([c]) => c === s.delimiter);
      const cur = delimChar(L.file.delimiter || (L.file.type === "delimited" ? "," : ""));
      L.file = { type: "delimited", delimiter: cur === s.delimiter && L.file.delimiter ? L.file.delimiter : d ? d[0] : s.delimiter, header: s.header };
      if (L.file.delimiter === "\t") L.file.delimiter = "tab";
    } else {
      L.file = { type: "fixed_width" };
    }
    if (s.skip_rows) L.file.skip_rows = s.skip_rows;
    if (JSON.stringify(L.file) !== before && prev) shell.setDirty(true);
    suggestName();
    suggest();
    drawAll();
    schedule();
  }

  function drawStep1() {
    const b = body(1);
    const pick = button(W.sample ? "Choose another file…" : "Choose the file…", async () => {
      const p = await pickFile({ start: W.sample || m.dir + "/", title: "A sample asset file" });
      if (!p) return;
      W.sample = p;
      // A new layout starts afresh on another file.
      if (!edit) { W.sniffReq = {}; L.fields = {}; L.attributes = {}; W.suggested.clear(); W.period = ""; }
      await resniff();
    }, W.sample ? "small" : "primary");
    if (!W.sample || !W.sniff) { fill(b, h("div", { class: "row" }, W.sample ? h("code", { text: W.sample }) : h("span", { class: "muted", text: "No file chosen." }), pick)); return; }
    const s = W.sniff;
    if (s.error) { fill(b, h("div", { class: "row" }, h("code", { text: W.sample }), pick), h("div", { class: "banner bad", text: s.error })); return; }
    const set = (patch) => { Object.assign(W.sniffReq, patch); resniff(); };
    const sepSel = h("select", { "aria-label": "Columns separated by", id: "w-delim", onchange: () => {
      const v = sepSel.value;
      if (v === "fixed") set({ type: "fixed_width", delimiter: "", header: undefined });
      else if (v === "other") askText({ title: "Columns separated by", label: "The character between columns" }).then((c) => { if (c) set({ type: "delimited", delimiter: c[0] }); else drawStep1(); });
      else set({ type: "delimited", delimiter: v });
    } }, DELIMS.map(([c, n]) => h("option", { value: c, text: n, selected: s.file_type === "delimited" && s.delimiter === c })),
    s.file_type === "delimited" && !DELIMS.some(([c]) => c === s.delimiter) ? h("option", { value: s.delimiter, text: JSON.stringify(s.delimiter), selected: true }) : null,
    h("option", { value: "other", text: "other…" }), h("option", { value: "fixed", text: "fixed width", selected: s.file_type === "fixed_width" }));
    const skip = h("input", { type: "text", inputMode: "numeric", value: String(s.skip_rows), class: "narrow", id: "w-skip", "aria-label": "Rows to skip before the data", onchange: () => { const x = checkNumber(skip); if (!Number.isNaN(x)) set({ skip_rows: Math.max(0, Math.trunc(x || 0)) }); } });
    const hdr = s.file_type === "delimited" ? h("select", { id: "w-header", "aria-label": "First row is column names", onchange: () => set({ header: hdr.value === "yes" }) },
      h("option", { value: "yes", text: "yes", selected: s.header }), h("option", { value: "no", text: "no", selected: !s.header })) : null;
    const guessNote = (k, shown) => (s.guess && s.guess[k] !== undefined && s.guess[k] !== shown ? h("span", { class: "faint small", text: ` (guessed ${typeof s.guess[k] === "boolean" ? (s.guess[k] ? "yes" : "no") : JSON.stringify(s.guess[k])})` }) : null);
    const controls = h("div", { class: "wcontrols" },
      h("label", { class: "row" }, h("span", { text: "Columns separated by" }), sepSel),
      h("label", { class: "row" }, h("span", { text: "Rows to skip before the data" }), skip, guessNote("skip_rows", s.skip_rows)),
      hdr ? h("label", { class: "row" }, h("span", { text: "First row is column names" }), hdr, guessNote("header", s.header)) : null);
    const lines = s.lines.map((l, i) => ({ text: l, skipped: i < s.skip_rows, header: s.header && i === s.skip_rows }));
    const sample = s.file_type === "fixed_width" ? fixedGrid(s, lines) : delimitedTable(s, lines);
    const wide = s.wide ? h("div", { class: "banner bad", id: "w-wide" }, h("strong", { text: "This file looks wide: a column for each date or period." }),
      " The wizard reads long files, one row per asset and date. Convert it first with ", h("code", { text: "tools/convert_asset_cashflows.py" }),
      " (", h("a", { href: "#/help/external_cashflows", text: "External cash flow files" }), "), then choose the long file it writes.") : null;
    fill(b, h("div", { class: "row" }, h("code", { class: "small", text: W.sample }), pick), controls, wide, sample,
      h("p", { class: "muted small", text: `${s.records.toLocaleString("en-US")} data rows${s.truncated ? " (the first only)" : ""}.` }));
  }

  function delimitedTable(s, lines) {
    const d = s.delimiter;
    const split = (t) => t.split(d);
    const n = Math.max(1, s.columns.length);
    return h("div", { class: "tablewrap" }, h("table", { class: "data wsample" }, h("tbody", {}, lines.map((l) => h("tr", { class: l.skipped ? "skipped" : l.header ? "hdr" : "" },
      l.skipped ? h("td", { colSpan: n, class: "mono small" }, h("div", { class: "struck", text: l.text })) : split(l.text).map((c) => h(l.header ? "th" : "td", { class: "mono small", text: c })))))));
  }

  // fixedGrid is the first rows in monospace under a character ruler, cut
  // at the breaks: a click between characters adds a break, a click on a
  // break removes it, a break dragged moves. Each column has a name box
  // under the rows.
  function fixedGrid(s, lines) {
    const breaks = [...(W.sniffReq.breaks || [])];
    const width = Math.max(s.width, 10);
    let ruler = "";
    for (let i = 1; i <= width; i++) ruler += i % 10 === 0 ? String((i / 10) % 10) : i % 5 === 0 ? "+" : ".";
    // cut splits a line at the breaks, each piece a span (a break's piece
    // marked at its left edge).
    const glyphs = [];
    const cut = (text) => {
      const t = Array.from(text);
      const at = [0, ...breaks, width];
      return at.slice(0, -1).map((a, i) => {
        const end = at[i + 1];
        const chars = t.slice(a, end);
        const padded = chars.join("") + " ".repeat(Math.max(0, end - a - chars.length));
        const runs = padded.match(/[\x20-\x7E]+|[^\x20-\x7E]/gu) || [];
        return h("span", { class: i ? "fwcol brk" : "fwcol" }, runs.map((c) => {
          const code = c.charCodeAt(0);
          if (code >= 32 && code < 127) return c; // keep printable ASCII runs as text
          const ink = h("span", { class: "fwink", text: c });
          const slot = h("span", { class: "fwchar" }, ink);
          glyphs.push({ slot, ink });
          return slot;
        }));
      });
    };
    const rulerLine = h("div", { class: "fwline ruler" }, cut(ruler));
    const grid = h("div", { class: "fwgrid", id: "w-fwgrid" }, rulerLine,
      lines.map((l) => h("div", { class: "fwline" + (l.skipped ? " skipped" : "") }, cut(l.text))));
    // Round down to a fitting class in 5% steps, so even wide fallback
    // glyphs remain whole inside a ruler slot.
    if (glyphs.length) requestAnimationFrame(() => {
      const fits = glyphs.map(({ slot, ink }) => Math.floor(20 * slot.getBoundingClientRect().width / ink.getBoundingClientRect().width));
      glyphs.forEach(({ ink }, i) => {
        if (fits[i] < 20) ink.classList.add("fwfit-" + Math.max(1, fits[i]));
      });
    });
    const commit = (list) => { W.sniffReq.breaks = [...new Set(list)].filter((x) => x > 0 && x < width).sort((a, b) => a - b); resniff(); };
    const at = (e) => { const r = rulerLine.getBoundingClientRect(); return Math.round(((e.clientX - r.left) / r.width) * width); };
    let from = null;
    grid.addEventListener("mousedown", (e) => { e.preventDefault(); const x = at(e); from = breaks.includes(x) ? x : null; grid.classList.toggle("dragging", from !== null); });
    grid.addEventListener("mouseup", (e) => {
      const x = at(e);
      grid.classList.remove("dragging");
      if (from !== null) commit(x === from ? breaks.filter((y) => y !== from) : [...breaks.filter((y) => y !== from), x]);
      else if (x > 0 && x < width) commit([...breaks, x]);
      from = null;
    });
    const typed = h("input", { type: "text", id: "w-breaks", class: "mono", value: breaks.join(", "), "aria-label": "Column breaks (character positions)", placeholder: "e.g. 18, 23, 25",
      onchange: () => {
        // (One that is not a whole number marks the box, and none is used:
        // the breaks after it are places in the line.)
        const list = checkNumber(typed, (t) => { const xs = t.split(/[\s,]+/).filter(Boolean).map(typedNumber); return xs.every(Number.isInteger) ? xs : NaN; });
        if (Array.isArray(list)) commit(list);
      } });
    const names = s.columns.map((c, i) => h("label", { class: "fwname" }, h("span", { class: "small muted", text: `${c.start}–${c.start + c.length - 1}` }),
      h("input", { type: "text", value: (W.sniffReq.names || [])[i] || "", placeholder: `Column ${i + 1}`, "aria-label": `Name of column ${i + 1}`, onchange: (e) => {
        const n = [...(W.sniffReq.names || [])];
        while (n.length < s.columns.length) n.push("");
        n[i] = e.target.value;
        W.sniffReq.names = n;
        resniff();
      } })));
    return h("div", { class: "stack" }, h("div", { class: "fwwrap" }, grid),
      h("label", { class: "row small" }, h("span", { text: "Column breaks (character positions)" }), typed, h("span", { class: "muted", text: "(or click between characters above)" })),
      s.columns.length ? h("div", { class: "fwnames" }, names) : h("p", { class: "muted small", text: "Place a break between each pair of columns." }));
  }

  // ---- step 2 -------------------------------------------------------------
  // drawStep2 is what the file holds. A new
  // format starts its fields afresh on another record; an edited one keeps
  // its record.
  function drawStep2() {
    const links = h("p", { class: "muted small" }, h("a", { href: "#/help/asset_formats", text: "Asset file formats" }), W.record === CASHFLOWS ? [" · ", h("a", { href: "#/help/external_cashflows", text: "External cash flow files" })] : null);
    // Asked already (the route's record=), or an edit's: shown as text.
    if (W.recordFixed || edit) {
      const c = records.find((x) => x.record === W.record) || { name: W.record, help: "" };
      fill(body(2), h("div", { class: "row", id: "w-record" },
        h("strong", { "data-record-fixed": W.record, text: c.name }), h("span", { class: "muted small", text: c.help }),
        edit ? h("span", { class: "muted small", text: "· an edited format keeps what it holds" })
          : [h("span", { class: "muted", text: "·" }), button("change", () => { W.recordFixed = false; drawStep2(); }, "link small", { id: "w-record-change" })]), links);
      return;
    }
    const radios = recordChoices(records, W.record, "w-record", async (rec) => {
      const o = await api.layoutOpen("", rec);
      W.record = L.record = rec;
      W.catalog = o.fields;
      L.fields = {}; L.attributes = {}; W.suggested.clear(); W.scaleKind = {}; W.period = "";
      dirty();
      await resniff();
    }, cats.red_line, { id: "w-records", disabled: !!edit });
    fill(body(2), radios, links);
  }

  // ---- step 3 -------------------------------------------------------------
  // The fields offered: every field but a reserved one (not modeled
  // yet); needed: those every row must give.
  const catalog = () => W.catalog.filter((f) => !f.reserved);
  const isNeeded = (f) => f.required;
  const needed = () => catalog().filter(isNeeded);
  const fieldErrors = (step, name) => (W.preview ? W.preview.errors.filter((e) => e.step === step && e.field === name) : []);
  const errBox = (errs) => (errs.length ? h("div", { class: "werr small" }, errs.map((e) => h("div", { text: e.message }))) : null);
  // rejFlag is a field's rejected rows in the preview: those whose reason
  // names it, with the first one's line and reason (the title: its reason).
  const rejFlag = (name) => {
    const n = W.preview && W.preview.by_field[name];
    if (!n) return null;
    const r = W.preview.rejects.find((x) => (x.fields || []).includes(name));
    return h("div", { class: "werr small", "data-rejects": name, title: W.preview.reasons[name] || "" },
      `${n.toLocaleString("en-US")} rows rejected`, r ? `: line ${r.line}, ${r.reason}` : "");
  };
  // codeFlag is the rows rejected naming a code field with the code v.
  const codeFlag = (name, v) => {
    const n = W.preview && W.preview.by_value[name] && W.preview.by_value[name][v];
    return n ? h("span", { class: "werr small", "data-code-rejects": v, text: `${n.toLocaleString("en-US")} rows rejected: ${W.preview.value_reasons[name][v]}` }) : null;
  };

  // applyPresets fills how a newly matched column's values are written:
  // codes that are already the engine's or obvious, percent for a rate
  // written above 1, the one date format that reads it, a list's separator.
  function applyPresets(f, sp, c) {
    if (!c) return;
    delete sp.values; delete sp.blank; delete sp.scale; delete sp.date_format; delete sp.separator;
    if (f.choices && !c.many) {
      const lc = f.choices.map((x) => x.toLowerCase());
      const isEngine = (v) => lc.includes(v.toLowerCase()) || (f.kind === "text" && f.choices.includes("M") && /^(male|female)$/i.test(v));
      if (!c.values.every(isEngine)) {
        sp.values = {};
        for (const v of c.values) {
          const i = lc.indexOf(v.toLowerCase());
          const o = (CODES[f.name] || OBVIOUS)[v.toUpperCase()];
          if (i >= 0) sp.values[v] = f.choices[i];
          else if (o && f.choices.includes(o)) sp.values[v] = o;
        }
      }
      if (f.kind === "switch" && c.blank > 0) sp.blank = "N";
    }
    const above1 = (v) => Math.abs(+v) > 1;
    if (f.kind === "number" && ASSET_RATES.includes(f.name) && c.number && c.samples.length && mostly(c.samples.filter((v) => +v !== 0), above1)) {
      sp.scale = 0.01;
      W.scaleKind[f.name] = "check";
    }
    if (f.kind === "date" && c.dates.length === 1) sp.date_format = c.dates[0];
    if (f.name === "rating" && !c.many) {
      // The preset that knows most of the column's codes, when one knows
      // them all (else the user picks one).
      const best = cats.rating_presets.map((p) => [p, c.values.filter((v) => p.codes[normRating(v)]).length]).sort((a, b) => b[1] - a[1])[0];
      const asIs = c.values.every((v) => best && Object.values(best[0].codes).includes(v));
      if (best && best[1] === c.values.length && c.values.length && !asIs) applyRating(best[0], sp, c);
    }
    if (f.kind === "list") {
      const seps = ["|", "/", ";", ",", " "].filter((x) => x !== delimChar(L.file.delimiter) && c.values.some((v) => v.includes(x)));
      if (seps.length && seps[0] !== "|") sp.separator = seps[0];
    }
  }

  // fieldRow is a field's choice of column. A cash flow file's flow that
  // the reader needs mapped reads "Not in this file" as 0 every month.
  function fieldRow(f) {
    const sp = L.fields[f.name];
    if (multiOf(sp)) {
      return h("div", { class: "wfield", id: "w-field-" + f.name, "data-field": f.name, "data-multi": f.name },
        h("div", { class: "wlabel" }, h("span", { class: "wname", text: f.label }), shell.advanced ? h("span", { class: "key mono small", text: f.name }) : null),
        h("div", { class: "wcontrol" }, h("div", { class: "row" }, h("span", { class: "mono small", text: multiText(sp) })),
          h("div", { class: "whelp muted small", text: "Set on the product page." }), errBox(fieldErrors(3, f.name)), rejFlag(f.name)));
    }
    // A column the format names that the sample lacks: the reader reads
    // the column headed with the field's own name in its place (shown as
    // that column), or the format's value for a blank, or blank; the
    // mapping is kept (saving leaves it as it is) and said beside it.
    const a = sp && sp.column !== undefined && !colOf(sp) ? absentOf(f.name) : null;
    const c = colFor(f.name, sp);
    const zeroOk = W.record === CASHFLOWS && ZERO_OK.includes(f.name);
    const mode = !sp ? "none" : zeroOk && sp.value === "0" ? "none" : sp.value !== undefined ? "value" : c ? "col:" + c.index : "missing";
    const sel = h("select", { "aria-label": "From for " + f.name, "data-from": f.name, onchange: () => {
      const v = sel.value;
      W.suggested.delete(f.name);
      if (v === "none") W.declined.add(f.name); else W.declined.delete(f.name);
      if (v === "none" && zeroOk) L.fields[f.name] = { value: "0" };
      else if (v === "none") delete L.fields[f.name];
      else if (v === "value") { L.fields[f.name] = { value: "" }; }
      else if (v.startsWith("col:")) {
        const col = cols()[+v.slice(4)];
        const nsp = {};
        setSource(nsp, col);
        applyPresets(f, nsp, col);
        L.fields[f.name] = nsp;
      }
      dirty();
      drawAll();
    } },
    h("option", { value: "missing", text: sp && sp.column !== undefined ? `${sp.column} (not in this file)` : "— choose —", disabled: true, selected: mode === "missing" && !!sp }),
    !isNeeded(f) || zeroOk ? h("option", { value: "none", text: "Not in this file", selected: mode === "none" }) : h("option", { value: "none", text: "— choose —", selected: mode === "none" }),
    cols().map((col) => h("option", { value: "col:" + col.index, text: colLabel(col), selected: mode === "col:" + col.index })),
    h("option", { value: "value", text: "Same for every record", selected: mode === "value" }));
    const value = mode === "value" ? (f.choices ? h("select", { "aria-label": "Value of " + f.name, onchange: (e) => { sp.value = e.target.value; dirty(); } },
      h("option", { value: "", text: "(blank)" }), f.choices.map((x) => h("option", { value: x, text: x, selected: sp.value === x })))
      : h("input", { type: "text", value: sp.value, "aria-label": "Value of " + f.name, class: "narrow", oninput: (e) => { sp.value = e.target.value; dirty(); } })) : null;
    const tag = W.suggested.has(f.name) ? h("button", { type: "button", class: "tag suggested", title: "Suggested from the column's name: click to confirm", onclick: () => { W.suggested.delete(f.name); drawStep3(); } }, "suggested ✓") : null;
    const absentLine = a ? h("div", { class: "muted small", "data-field-absent": f.name,
      text: a.read_from ? `Column ${a.heading} isn't in this file, so it reads ${a.read_from}, the column headed with its name.`
        : a.blank ? `Column ${a.heading} isn't in this file, so every ${noun()} reads ${a.blank}, the format's value for a blank.`
        : `Column ${a.heading} isn't in this file, so it reads as blank.` }) : null;
    const missing = mode === "none" && zeroOk ? h("span", { class: "muted small", text: f.label + ": 0 every month" })
      : mode === "none" && !isNeeded(f) ? h("span", { class: "muted small", "data-default": f.name, text: f.label + ": " + f.default }) : null;
    return h("div", { class: "wfield", id: "w-field-" + f.name, "data-field": f.name },
      h("div", { class: "wlabel" }, h("span", { class: "wname", text: f.label }), shell.advanced ? h("span", { class: "key mono small", text: f.name }) : null),
      // "Needed" is what — choose — already says.
      h("div", { class: "wcontrol" }, h("div", { class: "row" }, sel, value, tag, missing), absentLine, h("div", { class: "whelp muted small", text: f.help }),
        errBox(fieldErrors(3, f.name).filter((e) => !/is needed/.test(e.message))), rejFlag(f.name)));
  }

  function drawStep3() {
    if (W.record === CASHFLOWS) { drawFlowsStep(); return; }
    const need = needed();
    const opt = catalog().filter((f) => !need.includes(f));
    // A field the engine does not model yet, mapped by a layout saved
    // before: each row with a value in its column is rejected.
    const reserved = W.catalog.filter((f) => f.reserved && L.fields[f.name]).map((f) => {
      const sp = L.fields[f.name], c = colOf(sp);
      const from = c ? c.name : sp.column !== undefined ? String(sp.column) : sp.value !== undefined ? `the value ${JSON.stringify(sp.value)}` : "a column";
      return h("div", { class: "banner warn small", "data-reserved": f.name },
        `This format reads ${from} as ${plain(f.name)}, which Actuarigo doesn't model yet: each row with a value is rejected. Remove it? `,
        button("Remove", () => { delete L.fields[f.name]; dirty(); drawAll(); }, "small", { "data-remove-reserved": f.name }));
    });
    const ws = words(W.optSearch);
    const match = (f) => !ws.length || matchesAll(ws, (f.name + " " + plain(f.name) + " " + f.label + " " + f.help).toLowerCase());
    const shown = opt.filter(match);
    const mapped = opt.filter((f) => L.fields[f.name]).length;
    const search = h("input", { type: "search", placeholder: "Search the optional fields", value: W.optSearch, "aria-label": "Search the optional fields", id: "w-optsearch",
      oninput: () => { W.optSearch = search.value; drawStep3(); const s = document.getElementById("w-optsearch"); s.focus(); s.setSelectionRange(s.value.length, s.value.length); } });
    const general = W.preview ? W.preview.errors.filter((e) => e.step === 3 && !e.field) : [];
    const toggle = button((W.showOptional ? "▾ " : "▸ ") + `Optional (${mapped} of ${opt.length} in this file)`, () => { W.showOptional = !W.showOptional; drawStep3(); }, "link", { id: "w-optional" });
    // None for an in-force file: no in-force field is required (UI02_2a).
    const neededHead = need.length ? [h("h3", { text: "Needed" }), h("p", { class: "muted small", text: "Every row must give these." })] : [];
    // A holdings record's optional fields in their groups (AM5a).
    if (GROUPED.includes(W.record)) {
      const all = button((W.showOptional ? "▾ " : "▸ ") + `Every optional field (${mapped} of ${opt.length} in this file)`, () => { W.showOptional = !W.showOptional; drawStep3(); }, "link small", { id: "w-optional" });
      fill(body(3), errBox(general), reserved, neededHead, ...neededRows(need), h("h3", { text: "Optional" }), structureControl(), ...groupedFields(opt), h("div", { class: "row" }, all));
      return;
    }
    fill(body(3), errBox(general), reserved, neededHead, need.map(fieldRow),
      h("div", { class: "row" }, toggle, W.showOptional ? search : null),
      W.showOptional ? h("div", {}, shown.length ? shown.map(fieldRow) : h("p", { class: "muted small", text: "No optional field matches." })) : null);
  }

  // ---- a holdings record's groups (AM5a) -------------------------------------
  // rowsWhere counts the sample's rows a group applies to: its coupon type
  // (float) or structure (cmbs, clo, abs) as the format reads it, codes
  // and all; null when the file does not say (no column, too many values).
  function rowsWhere(when) {
    const key = when === "float" ? "coupon_type" : "structure";
    const sp = L.fields[key], c = colOf(sp);
    if (!c) return sp && sp.value !== undefined ? (String(sp.value).toLowerCase() === when ? W.sniff.records : 0) : null;
    if (c.many || !c.counts) return null;
    let n = 0;
    for (const v of c.values) {
      const eng = sp.values && sp.values[v] !== undefined ? sp.values[v] : v;
      if (String(eng).trim().toLowerCase() === when) n += c.counts[v] || 0;
    }
    return n;
  }
  // structureControl is a structured file's Structure control: CMBS, CLO
  // and ABS with the file's counts, choosing whose fields show (not saved).
  function structureControl() {
    if (W.record !== "structured_holdings") return null;
    const counts = STRUCTURES.map((x) => [x, rowsWhere(x)]);
    if (!W.structure) W.structure = (counts.find(([, n]) => n > 0) || counts[0])[0];
    return h("div", { class: "row", id: "w-structure" }, h("span", { class: "muted small", text: "Structure" }),
      segmented("Structure", counts.map(([x, n]) => ({ value: x, label: x.toUpperCase() + (n != null ? ` · ${n.toLocaleString("en-US")}` : ""), attrs: { "data-structure": x } })), W.structure,
        (x) => { W.structure = x; drawStep3(); }, { idPrefix: "w-structure" }));
  }
  // shortHelp is a field's help to its first sentence: its row's note.
  const shortHelp = (t) => { const m2 = String(t || "").match(/^.*?\.(\s|$)/); return m2 ? m2[0].trim() : t; };
  // shortRow is a field's row with its short note, its full help shown in
  // helpBox while the row has the focus.
  function shortRow(f, helpBox) {
    const r = fieldRow(f);
    const help = r.querySelector(".whelp");
    if (help) help.textContent = shortHelp(f.help);
    r.addEventListener("focusin", () => { fill(helpBox, h("strong", { text: fieldLabel(f) + ". " }), f.help); helpBox.classList.remove("hidden"); });
    return r;
  }
  // neededRows are the needed fields' rows, short notes and a help box.
  function neededRows(need) {
    const box = h("div", { class: "whelpbox hidden", "data-help-box": "Needed" });
    return [...need.map((f) => shortRow(f, box)), box];
  }
  // groupedFields are the optional fields in their groups: a group that
  // applies to some rows only shows when the sample has them, else one
  // muted row; its unmapped fields fold into one muted row (Map one ›),
  // open with Every optional field or once Map one is clicked.
  function groupedFields(opt) {
    const order = [];
    for (const f of opt) { const g = f.group || "Other fields"; if (!order.includes(g)) order.push(g); }
    return order.map((g) => {
      const fs = opt.filter((f) => (f.group || "Other fields") === g);
      const when = fs[0].when || "";
      const on = fs.filter((f) => L.fields[f.name]);
      const n = when ? rowsWhere(when) : null;
      if (STRUCTURES.includes(when) && W.record === "structured_holdings" && when !== W.structure && !W.showOptional) return null;
      const id = "w-group-" + g.replace(/\W+/g, "-");
      const applies = !when || n === null || n > 0;
      if (!applies && !W.showOptional) {
        return h("div", { class: "row dim wfold", "data-fold": g }, h("span", { text: g }), h("span", { class: "muted small", text: "· none in the file" }));
      }
      const open = W.showOptional || W.openGroups.has(id);
      const off = fs.filter((f) => !L.fields[f.name]);
      const helpBox = h("div", { class: "whelpbox hidden", "data-help-box": g });
      const row = (f) => {
        const r = shortRow(f, helpBox);
        if (f.name === "make_whole_spread") r.querySelector(".wcontrol .row").append(h("span", { class: "tag gray small", text: "loaded and ignored" }));
        if (f.name === "rating" && W.record === "structured_holdings" && W.preview && W.preview.assets && W.preview.assets.yellow_line) {
          r.querySelector(".wcontrol").append(h("div", { class: "muted small", "data-yellow-rows": "", text: `${W.preview.assets.yellow_line.toLocaleString("en-US")} ${cats.yellow_line}` }));
        }
        return r;
      };
      const extra = g === "Sinking funds" ? sinkExtras() : g === "Calls" ? [h("div", { class: "formula", text: "Called on a coupon date on or after its call date when its clean value (its remaining flows on the scenario curve plus its spread) > call price × par × (1 + the portfolio's call threshold)." })] : [];
      const sinkHidden = g === "Sinking funds" && W.schedWhere === "file";
      return h("section", { class: "wgroup kgroup", id, "data-group": g },
        h("div", { class: "gh", text: g + (when && n ? ` · ${n.toLocaleString("en-US")} in the file` : "") }),
        sinkHidden ? null : on.map(row),
        sinkHidden ? null : open ? off.map(row) : off.length ? h("div", { class: "row dim wfold", "data-fold-more": g },
          h("span", { class: "muted small", text: `${off.length} more not in this file` }), button("Map one ›", () => { W.openGroups.add(id); drawStep3(); }, "link small", { "data-map-one": g })) : null,
        ...extra, helpBox);
    });
  }
  // sinkExtras are the Sinking funds group's "Where the schedules are"
  // (rows shown: on the row, the schedule file, both; not saved) and the
  // principal schedule file's row: the portfolio's (the Holdings › Add
  // the wizard came from), with its bond count, or where one comes from.
  function sinkExtras() {
    const where = W.schedWhere || "both";
    const seg = h("div", { class: "row", id: "w-sched-where" }, h("span", { class: "muted small", text: "Where the schedules are" }),
      segmented("Where the schedules are", [["row", "On the row"], ["file", "Schedule file"], ["both", "Both"]].map(([v, l]) => ({ value: v, label: l, attrs: { "data-sched-where": v } })), where,
        (v) => { W.schedWhere = v; drawStep3(); }, { idPrefix: "w-sched-where" }));
    const files = W.scheduleFiles || [];
    const fileRow = where === "row" ? null : files.length ? files.map((f) => h("div", { class: "row", "data-schedule-file": f.file },
      h("span", { text: "Schedule file" }), h("span", { class: "muted small", text: `${basename(f.file)} · ${f.assets.toLocaleString("en-US")} ${f.assets === 1 ? "bond" : "bonds"}` })))
      : h("div", { class: "row dim", "data-schedule-file": "" }, h("span", { text: "Schedule file" }),
        h("span", { class: "muted small", text: "An irregular schedule comes in a bond principal schedule file (one row per bond and date), added on Holdings beside this file. A bond is in one or the other, never both." }));
    return [seg, fileRow];
  }

  // drawFlowsStep is a cash flow file's step 3, in groups: the keys (the
  // asset, date or month, the scenario), the flows (principal as a total
  // or split) and the balances, for reconciliation only.
  function drawFlowsStep() {
    const F = (n) => W.catalog.find((f) => f.name === n);
    const general = W.preview ? W.preview.errors.filter((e) => e.step === 3 && !e.field) : [];
    const time = W.period || (L.fields.month && !L.fields.date ? "month" : "date");
    const split = !!(L.fields.scheduled_principal || L.fields.prepayment);
    const radio = (name, value, label, on, set) => h("label", { class: "row small" },
      h("input", { type: "radio", name, value, checked: on, "data-choice": name + ":" + value, onchange: () => { set(); dirty(); drawAll(); } }), h("span", { text: label }));
    const timeChoice = h("div", { class: "row", id: "w-time" }, h("span", { class: "small", text: "Each row's period is a" }),
      radio("w-time", "date", "date", time === "date", () => { W.period = "date"; delete L.fields.month; }),
      radio("w-time", "month", "projection month (1, 2, …)", time === "month", () => { W.period = "month"; delete L.fields.date; }));
    const splitChoice = h("div", { class: "row", id: "w-split" }, h("span", { class: "small", text: "Principal is" }),
      radio("w-split", "total", "one total", !split, () => { delete L.fields.scheduled_principal; delete L.fields.prepayment; }),
      radio("w-split", "split", "split: scheduled and prepaid", split, () => {
        delete L.fields.principal;
        for (const n of ["scheduled_principal", "prepayment"]) if (!L.fields[n]) L.fields[n] = { value: "0" };
      }));
    const scenario = fieldRow(F("scenario"));
    scenario.append(h("p", { class: "muted small wnote", text: "Numbered paths must line up with your projection's scenario numbers. Actuarigo checks only that each asset has every scenario 1..N; it can't check they are the same scenarios." }));
    fill(body(3), errBox(general),
      h("h3", { text: "Keys" }), fieldRow(F("asset_id")), timeChoice, fieldRow(F(time)), scenario,
      h("h3", { text: "Flows" }), h("p", { class: "muted small", text: "Received in the month. \"Not in this file\" is read as zero." }),
      fieldRow(F("interest")), splitChoice, (split ? ["scheduled_principal", "prepayment"] : ["principal"]).map((n) => fieldRow(F(n))),
      fieldRow(F("default_loss")), fieldRow(F("recovery")),
      h("h3", { text: "Balances (optional, for reconciliation only)" }), h("p", { class: "muted small", text: "Compared with the engine's at each date in external_reconciliation.csv; no projected number depends on them." }),
      BALANCES.map((n) => fieldRow(F(n))));
  }

  // ---- step 4 -------------------------------------------------------------
  const conv = (v, scale) => (isNaN(+v) ? v + " → not a number" : `${v} → ${num(+v * scale)}`);

  // applyRating sets a rating column's code table from a preset: each code
  // it knows (the others left for the user), and blank its unrated grade.
  function applyRating(p, sp, c) {
    sp.values = {};
    for (const v of c.values) { const g = p.codes[normRating(v)]; if (g) sp.values[v] = g; }
    if (p.blank && c.blank > 0) sp.blank = p.blank; else delete sp.blank;
  }

  // ratingRow is the rating's code table: as written, or each code onto a
  // grade, from a preset or typed; notches combine into the grades.
  function ratingRow(f, sp, c) {
    if (c.many) return [h("p", { class: "werr small", text: `${c.name} has more than 50 different values: it cannot be a rating code.` })];
    const preset = h("select", { "aria-label": "Rating preset", id: "w-rating-preset", onchange: () => {
      const p = cats.rating_presets.find((x) => x.id === preset.value);
      if (p) applyRating(p, sp, c); else { delete sp.values; delete sp.blank; }
      dirty(); drawStep4();
    } }, h("option", { value: "", text: "Use a preset…" }), h("option", { value: "none", text: "As written (no code table)" }),
    cats.rating_presets.map((p) => h("option", { value: p.id, text: p.label })));
    const rows = c.values.map((v) => {
      const inp = h("input", { type: "text", class: "narrow mono", value: sp.values ? sp.values[v] ?? "" : "", placeholder: sp.values ? "— not set —" : v, "aria-label": `rating code ${v}`, "data-code": v, onchange: () => {
        if (!sp.values) { sp.values = {}; for (const x of c.values) sp.values[x] = x; }
        if (inp.value.trim()) sp.values[v] = inp.value.trim(); else delete sp.values[v];
        dirty(); drawStep4();
      } });
      return h("tr", {}, h("td", { class: "mono", text: v }), h("td", { text: "→" }), h("td", {}, inp), h("td", {}, codeFlag(f.name, v)));
    });
    const blank = h("input", { type: "text", class: "narrow mono", value: sp.blank ?? "", placeholder: "(no rating)", "aria-label": "rating blank means", "data-blank": f.name, onchange: () => {
      if (blank.value.trim()) sp.blank = blank.value.trim(); else delete sp.blank;
      dirty();
    } });
    return [h("div", { class: "row small" }, preset, h("span", { class: "muted", text: sp.values ? "Each code onto your portfolio's ratings.scheme" : "Read as written" })),
      h("table", { class: "codes", id: "w-rating-codes" }, h("tbody", {}, rows)),
      h("div", { class: "row small" }, h("span", { text: "Blank means" }), blank),
      h("p", { class: "muted small", id: "w-notches", text: "Notches are combined into the scheme's grades; assumptions can't tell A+ from A−." })];
  }

  function howRow(f) {
    const sp = L.fields[f.name];
    const c = colOf(sp);
    const parts = [];
    const rej = rejFlag(f.name);
    if (f.name === "rating") {
      parts.push(...ratingRow(f, sp, c));
    } else if (f.choices) {
      if (c.many) parts.push(h("p", { class: "werr small", text: `${c.name} has more than 50 different values: it cannot be a code field.` }));
      else {
        const table = sp.values || null;
        const rows = c.values.map((v) => {
          const cur = table ? table[v] : f.choices.find((x) => x.toLowerCase() === v.toLowerCase()) || (/^male$/i.test(v) ? "M" : /^female$/i.test(v) ? "F" : "");
          const s = h("select", { "aria-label": `${f.name} code ${v}`, "data-code": v, onchange: () => {
            if (!sp.values) { sp.values = {}; for (const x of c.values) { const e = f.choices.find((y) => y.toLowerCase() === x.toLowerCase()); if (e) sp.values[x] = e; } }
            if (s.value) sp.values[v] = s.value; else delete sp.values[v];
            dirty(); drawStep4();
          } }, h("option", { value: "", text: "— not set —" }), f.choices.map((x) => h("option", { value: x, text: x, selected: cur === x })));
          return h("tr", {}, h("td", { class: "mono", text: v }), h("td", { text: "→" }), h("td", {}, s), h("td", {}, codeFlag(f.name, v)));
        });
        const blankSel = h("select", { "aria-label": `${f.name} blank means`, "data-blank": f.name, onchange: () => { if (blankSel.value === "\u0000") delete sp.blank; else sp.blank = blankSel.value; dirty(); } },
          h("option", { value: "\u0000", text: f.kind === "switch" ? "(not allowed)" : "(blank)", selected: sp.blank === undefined }),
          f.choices.map((x) => h("option", { value: x, text: x, selected: sp.blank === x })));
        const filled = f.kind === "switch" ? button("Yes when this column is filled in", () => {
          sp.values = Object.fromEntries(c.values.map((v) => [v, "Y"]));
          sp.blank = "N";
          dirty(); drawStep4();
        }, "small", { "data-filled": f.name }) : null;
        const isFilled = f.kind === "switch" && sp.values && c.values.length && c.values.every((v) => sp.values[v] === "Y") && sp.blank === "N";
        parts.push(h("table", { class: "codes" }, h("tbody", {}, rows)),
          h("div", { class: "row small" }, h("span", { text: "Blank means" }), blankSel, filled),
          isFilled ? h("p", { class: "muted small", text: "Yes for every value this file holds: a new code in a later file will be rejected." }) : null);
      }
    } else if (f.kind === "number") {
      const scale = sp.scale ?? 1;
      let kind = W.scaleKind[f.name] === "cents" ? "cents" : String(scale);
      if (kind === "0.01" && !ASSET_RATES.includes(f.name) && W.scaleKind[f.name] !== "percent") kind = "cents";
      const scales = W.record === CASHFLOWS && FLOWS.includes(f.name) ? [...SCALES.slice(0, -1), ["-1", "outflows as negatives (× −1)"], SCALES[SCALES.length - 1]] : SCALES;
      if (!scales.some(([k]) => k === kind)) kind = "other";
      // A cash flow file whose flows are mostly negative writes them as
      // outflows: a scale of −1 flips them.
      // (Its distinct values when it has few: a loss column is mostly 0.)
      const negative = W.record === CASHFLOWS && FLOWS.includes(f.name) && scale > 0 && mostly((c.many ? c.samples : c.values).filter((v) => +v !== 0), (v) => +v < 0);
      const flip = negative ? button("Outflows are negative in this file: flip signs", () => { sp.scale = -scale; W.scaleKind[f.name] = ""; dirty(); drawStep4(); }, "small", { "data-flip": f.name }) : null;
      // (Left blank, the factor is 1: as written. 0 is not taken; text that is
      // no number stays in the box, marked, and Save is refused.)
      const other = h("input", { type: "text", inputMode: "decimal", class: "narrow", value: String(scale), "aria-label": `${f.name} factor`, onchange: () => { const x = checkNumber(other) ?? 1; if (Number.isNaN(x)) return; if (x && x !== scale) { sp.scale = x; if (x === 1) delete sp.scale; dirty(); } drawStep4(); } });
      const sel = h("select", { "aria-label": `${f.name} written as`, "data-scale": f.name, onchange: () => {
        const v = sel.value;
        W.scaleKind[f.name] = v === "cents" ? "cents" : v === "0.01" ? "percent" : "";
        if (v === "other") { W.scaleKind[f.name] = "other"; drawStep4(); return; }
        const x = v === "cents" ? 0.01 : +v;
        if (x === 1) delete sp.scale; else sp.scale = x;
        dirty(); drawStep4();
      } }, scales.map(([k, label]) => h("option", { value: k, text: label, selected: (W.scaleKind[f.name] === "other" ? "other" : kind) === k })));
      parts.push(h("div", { class: "row small" }, h("span", { text: "Written as" }), sel, W.scaleKind[f.name] === "other" || kind === "other" ? other : null,
        W.scaleKind[f.name] === "check" ? h("span", { class: "tag warn", title: "Its values are mostly above 1: written as percent?", text: "check" }) : null, flip),
        h("div", { class: "muted small mono", text: c.samples.slice(0, 4).map((v) => conv(v, sp.scale ?? 1)).join("   ") }));
    } else if (f.kind === "date") {
      // The formats that read every value first, then the others.
      const current = sp.date_format || "YYYY-MM-DD";
      const opts = [...c.dates, ...opened.date_formats.filter((x) => !c.dates.includes(x))];
      if (!opts.includes(current)) opts.unshift(current);
      parts.push(h("div", { class: "row small" }, h("span", { text: "Dates written" }),
        h("select", { "aria-label": `${f.name} date format`, "data-date": f.name, onchange: (e) => { sp.date_format = e.target.value; dirty(); drawStep4(); } },
          opts.map((x) => h("option", { value: x, text: x + (c.dates.includes(x) ? "" : " (does not read every value)"), selected: x === current })))),
        !c.dates.length ? h("p", { class: "werr small", text: "No format reads every value in the column." }) : null,
        c.dates.length > 1 ? h("table", { class: "codes small" }, h("tbody", {}, c.samples.slice(0, 3).map((v) => h("tr", {}, h("td", { class: "mono", text: v }),
          c.dates.map((df) => h("td", { class: "mono", text: `${df}: ${readDate(v, df)}` })))))) : null);
    } else if (f.kind === "list") {
      const sel = h("select", { "aria-label": `${f.name} separator`, "data-sep": f.name, onchange: () => { if (sel.value === "|") delete sp.separator; else sp.separator = sel.value; dirty(); drawStep4(); } },
        ["|", "/", ";", ",", " ", "+"].filter((x) => x !== delimChar(L.file.delimiter) || fixed()).map((x) => h("option", { value: x, text: x === " " ? "space" : x, selected: (sp.separator || "|") === x })));
      parts.push(h("div", { class: "row small" }, h("span", { text: "Items separated by" }), sel), h("div", { class: "muted small mono", text: c.samples.slice(0, 3).join("   ") }));
    }
    return h("div", { class: "wfield", id: "w-how-" + f.name, "data-how": f.name },
      h("div", { class: "wlabel" }, h("span", { text: f.label }), h("span", { class: "muted small", text: "from " + c.name })),
      h("div", { class: "wcontrol" }, parts, errBox(fieldErrors(4, f.name)), rej));
  }

  function drawStep4() {
    const rows = catalog().filter((f) => { const c = colOf(L.fields[f.name]); return c && (f.choices || ["number", "date", "list"].includes(f.kind) || f.name === "rating"); });
    const general = W.preview ? W.preview.errors.filter((e) => e.step === 4 && !rows.some((f) => f.name === e.field)) : [];
    fill(body(4), errBox(general), rows.length ? rows.map(howRow) : h("p", { class: "muted small", text: "Nothing to set: every value is written as the engine reads it." }));
  }

  // ---- step 5 -------------------------------------------------------------
  function drawStep5() {
    const inUse = new Set();
    for (const [n, sp] of Object.entries(L.fields)) { const c = colFor(n, sp); if (c) inUse.add(c.index); }
    const attrOf = (c) => Object.entries(L.attributes).find(([n, sp]) => colFor(n, sp, true) === c);
    const free = cols().filter((c) => !inUse.has(c.index));
    const fieldNames = new Set(W.catalog.map((f) => f.name));
    const rows = free.map((c) => {
      const a = attrOf(c);
      const tick = h("input", { type: "checkbox", checked: !!a, "aria-label": "Use " + c.name + " to vary assumptions", "data-attr": c.name, onchange: () => {
        if (tick.checked) {
          let n = snake(c.name) || "attr_" + (c.index + 1);
          if (fieldNames.has(n)) n = "file_" + n;
          while (L.attributes[n]) n += "_2";
          L.attributes[n] = sourceOf(c);
        } else if (a) delete L.attributes[a[0]];
        dirty(); drawStep5();
      } });
      const name = a ? h("input", { type: "text", class: "narrow mono", value: a[0], "aria-label": "Attribute name for " + c.name, onchange: (e) => {
        const n = typedName(e.target, a[0], Object.keys(L.attributes));
        if (!n || n === a[0]) return;
        L.attributes[n] = L.attributes[a[0]];
        delete L.attributes[a[0]];
        dirty(); drawStep5();
      } }) : null;
      const blank = a ? h("input", { type: "text", class: "narrow", value: a[1].default ?? "", placeholder: "(blank)", "aria-label": "Blank means for " + c.name, onchange: (e) => {
        if (e.target.value === "") delete a[1].default; else a[1].default = e.target.value;
        dirty();
      } }) : null;
      return h("tr", { "data-column": c.name }, h("td", {}, tick), h("td", {}, h("strong", { text: c.name }), h("div", { class: "muted small", text: c.many ? "50+ values" : c.values.slice(0, 6).join(", ") })),
        h("td", {}, name, a ? errBox(fieldErrors(5, a[0])) : null, a ? rejFlag(a[0]) : null), h("td", {}, blank ? h("label", { class: "row small" }, h("span", { text: "Blank means" }), blank) : null));
    });
    // An attribute reading no column of the sample: a value; the format's
    // value for a blank, its column not in the file; or blank.
    const others = Object.entries(L.attributes).filter(([n, sp]) => !colFor(n, sp, true)).map(([n, sp]) => {
      const a = absentOf(n, true);
      const why = sp.value !== undefined ? ` — always ${sp.value}`
        : a && a.blank ? ` — its column ${a.heading} isn't in this file, so every ${noun()} reads ${a.blank}, the format's value for a blank`
        : " — its column is not in this file, so it reads as blank";
      return h("li", { class: "small", "data-attr-absent": n }, h("code", { text: n }), why);
    });
    const intro = W.record === CASHFLOWS ? "Not used in a cash flow file: the holding rules read the holdings file's columns. Declare them in its format."
        : "The holding rules can then vary by them, e.g. issuer type, NAIC designation, portfolio manager.";
    fill(body(5), h("p", { class: "muted small", text: intro }),
      rows.length ? h("table", { class: "wattrs" }, h("tbody", {}, rows)) : h("p", { class: "muted small", text: "Every column is used above." }),
      others.length ? h("ul", { class: "plain" }, others) : null,
      errBox(W.preview ? W.preview.errors.filter((e) => e.step === 5 && !Object.keys(L.attributes).includes(e.field)) : []));
  }

  // ---- step 6 -------------------------------------------------------------
  function drawStep6() {
    const p = W.preview;
    const b = body(6);
    const status = !p ? h("p", { class: "muted", text: "Reading the sample…" }) : null;
    let summary = null, rejects = null, records = null, totals = null;
    if (p) {
      const loadErrs = p.errors;
      summary = h("div", { class: "row", id: "w-counts" },
        h("span", {}, h("strong", { class: "num", "data-read": "", text: p.read.toLocaleString("en-US") }), " read"),
        h("span", {}, h("strong", { class: "num", "data-accepted": "", text: p.accepted.toLocaleString("en-US") }), " accepted"),
        p.rejected ? h("span", { class: "tag warn", "data-rejected": "", text: `${p.rejected.toLocaleString("en-US")} rejected` }) : h("span", { class: "tag gray", "data-rejected": "", text: "0 rejected" }),
        p.truncated ? h("span", { class: "muted small", text: "(the first records only)" }) : null);
      if (loadErrs.length) summary = [h("div", { class: "banner bad" }, h("strong", { text: "The format does not load yet:" }), h("ul", {}, loadErrs.map((e) => h("li", { text: (e.field && !/is needed/.test(e.message) ? plain(e.field) + ": " : "") + e.message })))), summary];
      // The rejected rows are the step's one quiet note: the count, and
      // the reason in words (one row's inline, more rows' under a summary).
      const columns = (r) => [...new Set(Object.values(r.columns || {}))];
      const line = (r) => `Line ${r.line}${columns(r).length ? (columns(r).length > 1 ? ", columns " : ", column ") + columns(r).join(", ") : ""}: ${r.words || r.reason}`;
      const counted = `${p.rejected.toLocaleString("en-US")} of ${p.read.toLocaleString("en-US")} ${p.read === 1 ? "row" : "rows"} would be rejected`;
      if (p.rejected) {
        rejects = p.rejects.length === 1 && p.rejected === 1 ? note("warn", `${counted}. ${line(p.rejects[0])}`)
          : note("warn", `${counted}.`, p.rejects.length ? h("details", { class: "wrejects" }, h("summary", { class: "small", text: `The first ${p.rejects.length} rejected rows` }),
            h("ul", { class: "plain small" }, p.rejects.map((r) => h("li", { text: line(r) })))) : null);
        rejects.id = "w-rejects-note";
      }
      if (p.rows.length) {
        const keys = [...catalog().map((f) => f.name).filter((n) => L.fields[n]), ...Object.keys(L.attributes).sort()];
        records = h("div", { class: "tablewrap" }, h("table", { class: "data small", id: "w-records" },
          h("thead", {}, h("tr", {}, keys.map((k) => h("th", { text: shell.advanced ? k : plain(k) })))),
          h("tbody", {}, p.rows.map((r) => h("tr", {}, keys.map((k) => h("td", { class: "mono", text: r[k] ?? "" })))))));
      }
      totals = assetSummary(p.assets);
    }
    // The inputs whose column the sample lacks and that read blank: the
    // one quiet note (the run reads the format: never an error).
    let blankNote = null;
    if (p) {
      const blank = (p.absent || []).filter((a) => !a.read_from && !a.blank);
      const labelOf = (n) => (W.catalog.find((f) => f.name === n) || { label: plain(n) }).label;
      const entries = [];
      for (const a of blank.filter((x) => x.entry)) {
        const e = entries.find((x) => x.name === a.name);
        if (e) e.columns.push(a.heading); else entries.push({ name: a.name, label: labelOf(a.name), columns: [a.heading] });
      }
      blankNote = noColumnNote([...new Set(blank.filter((a) => !a.entry && !a.attribute).map((a) => labelOf(a.name))), ...new Set(blank.filter((a) => a.attribute).map((a) => a.name))], "w-no-column-note", entries);
    }
    const name = h("input", { type: "text", value: L.name, id: "w-name", "aria-label": "Name of the format", placeholder: "e.g. Custodian bond holdings", oninput: () => {
      const auto = !edit && (W.fileName === "" || W.fileName === snake(L.name) + ".yaml");
      W.nameAuto = false;
      L.name = name.value;
      if (auto) { W.fileName = snake(L.name) ? snake(L.name) + ".yaml" : ""; file.value = W.fileName; }
      dirty();
    } });
    const file = h("input", { type: "text", value: W.fileName, id: "w-file", class: "mono", disabled: !!edit, "aria-label": "File name", placeholder: "name.yaml", oninput: () => { W.fileName = file.value.trim(); shell.setDirty(true); } });
    const taken = new Set(layouts.map((l) => basename(l.path)));
    const blocked = !p || p.errors.length > 0;
    const saveBtn = button("Save", () => shell.maySave() && save(), "primary", { id: "w-save", disabled: blocked });
    fill(b, status, summary, blankNote, totals, W.record === CASHFLOWS ? holdingsCheck(p) : null, rejects, records,
      h("div", { class: "fields wsave" },
        h("label", { class: "row" }, h("span", { class: "wlab", text: "Name" }), name),
        h("label", { class: "row" }, h("span", { class: "wlab", text: "File" }), h("span", { class: "muted small mono", text: "formats/assets/" }), file,
          !edit && taken.has(W.fileName) ? h("span", { class: "werr small", text: "taken: choose another name" }) : null)),
      h("div", { class: "row" }, saveBtn, blocked && p ? h("span", { class: "muted small", text: "Save once the format loads." }) : null));
  }

  // assetSummary is an asset file's load summary: the holdings by kind and
  // sector with their par, book and market value, or the cash flow file's
  // assets, scenarios and flows (the first scenario's), and its warnings.
  function assetSummary(a) {
    if (!a) return null;
    const n = (x) => Math.round(x).toLocaleString("en-US");
    const warn = a.warnings && a.warnings.length ? h("ul", { class: "plain small muted", id: "w-warnings" }, a.warnings.map((w) => h("li", { text: w }))) : null;
    if (a.holdings && a.holdings.length) {
      const sum = (k) => a.holdings.reduce((t, x) => t + x[k], 0);
      return [h("div", { class: "tablewrap" }, h("table", { class: "data small", id: "w-asset-summary" },
        h("thead", {}, h("tr", {}, ["Kind", "Sector", "Rows", "Par", "Book value", "Market value"].map((t) => h("th", { text: t })))),
        h("tbody", {}, a.holdings.map((x) => h("tr", { "data-sector": x.class || "other" }, h("td", { text: x.kind }), h("td", { text: x.class || "other" }),
          h("td", { class: "num", text: n(x.count) }), h("td", { class: "num", text: n(x.par) }), h("td", { class: "num", text: n(x.book) }), h("td", { class: "num", text: n(x.market) })))),
        h("tfoot", {}, h("tr", {}, h("td", { text: "Total" }), h("td"), h("td", { class: "num", text: n(sum("count")) }),
          h("td", { class: "num", "data-total": "par", text: n(sum("par")) }), h("td", { class: "num", "data-total": "book_value", text: n(sum("book")) }), h("td", { class: "num", "data-total": "market_value", text: n(sum("market")) }))))), warn];
    }
    if (a.flows) {
      const labels = { interest: "Interest", principal: "Principal", prepayment: "of which prepaid", default_loss: "Default loss", recovery: "Recovery" };
      return [h("div", { class: "totals row", id: "w-flow-summary" },
        h("span", { class: "total" }, h("span", { class: "muted small", text: "Assets " }), h("strong", { class: "num", "data-assets": "", text: n(a.flows.assets) })),
        h("span", { class: "total" }, h("span", { class: "muted small", text: "Scenarios " }), h("strong", { class: "num", "data-scenarios": "", text: a.flows.scenarios ? n(a.flows.scenarios) : "one path" })),
        Object.entries(labels).filter(([k]) => a.flows.totals[k]).map(([k, label]) => h("span", { class: "total", "data-total": k }, h("span", { class: "muted small", text: label + " " }), h("strong", { class: "num", text: n(a.flows.totals[k]) })))),
      a.flows.scenarios ? h("p", { class: "muted small", text: "Totals on scenario 1's paths." }) : null,
      reconcileTable(a.reconcile), warn];
    }
    return warn;
  }

  // reconcileTable is the first asset with a balance: the file's balances
  // against the engine's par at its first three dates.
  function reconcileTable(r) {
    if (!r || !r.rows.length) return null;
    const n = (x) => (x === null || x === undefined ? "—" : Math.round(x).toLocaleString("en-US"));
    return h("div", { class: "stack", id: "w-reconcile" }, h("h3", { text: "Balances: " + r.asset }),
      h("p", { class: "muted small", text: `Engine par: opening par ${n(r.opening_par)}${r.from_flows ? " (the flows' total: check against a holdings file to use the holding's)" : ""} less the principal, recovery and default loss to date. Book and market value are compared after a run, in external_reconciliation.csv.` }),
      h("table", { class: "data small" }, h("thead", {}, h("tr", {}, ["Month", "Date", "Par (engine)", "Par (file)", "Book value (file)", "Market value (file)"].map((t) => h("th", { text: t })))),
        h("tbody", {}, r.rows.map((x) => h("tr", {}, h("td", { class: "num", text: x.month || "—" }), h("td", { class: "mono", text: x.date || "—" }), h("td", { class: "num", text: n(x.engine_par) }),
          h("td", { class: "num", text: n(x.par) }), h("td", { class: "num", text: n(x.book) }), h("td", { class: "num", text: n(x.market) }))))));
  }

  // holdingsCheck is "Check against holdings…": a holdings file and its
  // format, and what the preview found between the two files.
  function holdingsCheck(p) {
    const formats = [...layouts.filter((l) => l.record === "external_holdings" && !l.error).map((l) => [l.path, l.name || basename(l.path)]), ["builtin:legacy_holdings", "Legacy holdings CSV (built in)"]];
    if (!W.holdingsLayout) W.holdingsLayout = formats[0][0];
    const pick = button(W.holdings ? "Choose another holdings file…" : "Check against holdings…", async () => {
      const f = await pickFile({ start: W.holdings || W.sample, title: "The external holdings file" });
      if (!f) return;
      W.holdings = f;
      drawStep6();
      schedule();
    }, "small", { id: "w-check" });
    const fmt = W.holdings ? h("select", { "aria-label": "Holdings file format", id: "w-holdings-format", onchange: (e) => { W.holdingsLayout = e.target.value; schedule(); } },
      formats.map(([v, label]) => h("option", { value: v, text: label, selected: v === W.holdingsLayout }))) : null;
    const c = p && p.assets && p.assets.check;
    const list = (key, label) => {
      const x = c[key];
      return h("li", { "data-check": key, class: x.count ? "werr" : "" }, h("strong", { text: x.count.toLocaleString("en-US") }), " " + label,
        x.count ? h("span", { class: "mono muted", text: ": " + x.ids.join(", ") + (x.count > x.ids.length ? ", …" : "") }) : null);
    };
    const found = !c ? null : c.error ? h("div", { class: "banner bad", text: c.error }) : h("ul", { class: "plain small", id: "w-check-result" },
      h("li", {}, h("strong", { text: c.matched.toLocaleString("en-US") }), " assets in both files"),
      list("no_flows", "holdings with no cash flows"), list("no_holding", "assets with cash flows but no holding"),
      list("par_missing", "assets whose principal, recovery and default loss are more than 0.01% from the holding's par"));
    return h("div", { class: "stack wcheck" }, h("div", { class: "row" }, pick, W.holdings ? h("code", { class: "small", text: W.holdings }) : null, fmt), found);
  }

  // ---- drawing, the preview ---------------------------------------------
  const complete = () => {
    const s1 = !!(W.sniff && !W.sniff.error && cols().length && !W.sniff.wide);
    // A field the format reads from a column counts, the sample's or not:
    // one the sample lacks reads its own-name column, its value for a
    // blank, or blank (the step-6 note says), never a stop.
    const mappedOk = (n) => L.fields[n] && (L.fields[n].value !== undefined || colOf(L.fields[n]) || multiOf(L.fields[n]) || L.fields[n].column !== undefined);
    const s3 = s1 && needed().every((f) => mappedOk(f.name)) &&
      (W.record !== CASHFLOWS || ((mappedOk("date") || mappedOk("month")) && (mappedOk("principal") || mappedOk("scheduled_principal") || mappedOk("prepayment"))));
    return { 1: true, 2: s1, 3: s1, 4: s3, 5: s3, 6: s3 };
  };
  // goStep shows step n alone (an asset file's wizard): the frame's title,
  // the index's active step, the route's step=.
  function goStep(n) {
    if (!frame) return;
    W.step = n;
    const q = new URLSearchParams(location.hash.split("?")[1] || "");
    q.set("step", String(n));
    shell.replaceRoute(location.hash.split("?")[0] + "?" + q);
    drawFrame();
    window.scrollTo(0, 0);
  }
  // drawFrame marks the step shown and draws the index and each step's
  // Back and Next (Next while the next step is open).
  function drawFrame() {
    if (!frame) return;
    const open = complete();
    for (const n of [1, 2, 3, 4, 5, 6]) {
      sections[n].classList.toggle("cur", n === W.step);
      fill(sections[n].querySelector(".wnav"), n > 1 ? button("‹ " + titles[n - 1], () => goStep(n - 1), "small", { "data-back": n }) : null, h("span", { class: "grow" }),
        n < 6 ? button(titles[n + 1] + " ›", () => goStep(n + 1), open[n + 1] ? "primary small" : "small", { "data-next": n, disabled: !open[n + 1] }) : null);
    }
    frame.set(frameCrumbs(), titles[W.step]);
    const rec = records.find((c) => c.record === W.record);
    shell.rail({ product: { name: L.name || (edit ? basename(edit) : "New file format"), type: rec ? rec.name : "" },
      sections: [1, 2, 3, 4, 5, 6].map((n) => ({ id: "wstep-" + n, label: n + ". " + (RAIL_TITLES[n] || titles[n]), active: n === W.step })) });
    const rail = document.getElementById("rail");
    // The rail outlives the page: its one listener steps the wizard open
    // now (railStep), not the one that was open when it was added.
    railStep = goStep;
    if (rail && !rail.dataset.wizard) {
      rail.dataset.wizard = "1";
      rail.addEventListener("click", (e) => {
        const a = e.target.closest("[data-section^='wstep-']");
        if (!a) return;
        e.preventDefault();
        e.stopPropagation();
        railStep(+a.dataset.section.slice(6));
      }, true);
    }
  }
  function drawAll() {
    const open = complete();
    for (const n of [1, 2, 3, 4, 5, 6]) {
      sections[n].classList.toggle("closed", !open[n]);
      if (!open[n]) { fill(body(n), h("p", { class: "faint small", text: "Opens when the step above is complete." })); continue; }
      ({ 1: drawStep1, 2: drawStep2, 3: drawStep3, 4: drawStep4, 5: drawStep5, 6: drawStep6 })[n]();
    }
    fill(yamlBox, W.preview ? W.preview.yaml : "");
    yamlCard.classList.toggle("hidden", !shell.advanced);
    drawFrame();
  }
  let timer = null, seq = 0;
  function schedule() {
    clearTimeout(timer);
    timer = setTimeout(runPreview, 250);
  }
  async function runPreview() {
    if (!W.sniff || W.sniff.error) return;
    const mine = ++seq;
    const p = await api.layoutPreview({ path: W.sample, product: "", layout: L, layout_path: edit || "",
      holdings: W.holdings, holdings_layout: W.holdings ? W.holdingsLayout : "" }).catch((e) => ({ errors: [{ step: 6, message: e.message }], rows: [], rejects: [], by_field: {}, by_value: {}, reasons: {}, value_reasons: {}, totals: {}, yaml: "", needs: [] }));
    if (mine !== seq) return;
    W.preview = p;
    showPreview(mine, p);
  }
  // showPreview draws the steps again on a preview: not under a box being
  // typed in, whose text the page does not hold yet, but once it is left (by
  // the mouse: once its button is let go, or what is pressed is drawn again
  // under it and the click lost). A box with an id is held as it is typed, and
  // focused again.
  function showPreview(mine, p) {
    if (mine !== seq || !shown()) return;
    const at = document.activeElement;
    if (at && !at.id && at.matches("#main input:not([type=checkbox], [type=radio]), #main textarea")) {
      const later = () => setTimeout(() => showPreview(mine, p), 0);
      at.addEventListener("blur", () => (document.querySelector(":active") ? document.addEventListener("pointerup", later, { once: true }) : later()), { once: true });
      return;
    }
    const focus = at && at.id;
    for (const n of [3, 4, 5, 6]) if (complete()[n]) ({ 3: drawStep3, 4: drawStep4, 5: drawStep5, 6: drawStep6 })[n]();
    fill(yamlBox, p.yaml);
    drawFrame();
    if (focus && document.getElementById(focus)) document.getElementById(focus).focus();
  }

  // ---- saving -------------------------------------------------------------
  let created = "";
  async function writeFormat() {
    const generation = shell.editGeneration;
    if (!W.preview || W.preview.errors.length) { toast("The format does not load yet", "bad"); return false; }
    if (!L.name.trim()) { toast("Give the format a name", "bad"); document.getElementById("w-name")?.focus(); return false; }
    let path = edit;
    if (!edit) {
      let fn = W.fileName || snake(L.name) + ".yaml";
      if (!fn.endsWith(".yaml")) fn += ".yaml";
      path = m.dir + "/formats/assets/" + fn;
    }
    // The server names the columns the saved file does not read.
    const columns = cols().map((c) => ({ name: c.name, start: c.start, length: c.length }));
    const r = await api.layoutSave({ path, edit: !!edit || created === path, sample: W.sample, product: "", columns, layout: L }).catch(() => null);
    if (r && HOLDINGS_RECORDS.includes(L.record) && r.ok !== true) {
      shell.banner("bad", "Not saved:", [r.error || "The format save was not confirmed. Try again."]);
      return false;
    }
    if (!r || !r.ok) return false;
    created = path;
    if (generation !== shell.editGeneration) return false;
    shell.setDirty(false);
    shell.changed();
    toast("Saved " + basename(path));
    // A new format set up for a file (Holdings files' Add buttons) goes
    // back with the layout it saved, which adds the file.
    const withLayout = (to) => to + (to.includes("?") ? "&" : "?") + "layout=" + encodeURIComponent(path);
    location.hash = back ? (!edit ? withLayout(back) : back) : withLayout(home);
    return true;
  }

  // ---- open ---------------------------------------------------------------
  // A bond file set up from a portfolio's Holdings › Add: its principal
  // schedule files, for the Sinking funds group's row.
  const addTo = new URLSearchParams((back.split("?")[1]) || "").get("add");
  if (addTo) {
    const list = await api.portfolios(true).catch(() => null);
    const p = list && list.portfolios.find((x) => x.name === addTo);
    W.scheduleFiles = p ? p.files.filter((f) => f.record === "bond_principal_schedule").map((f) => ({ file: f.file, assets: f.assets })) : [];
  }
  const offAdvanced = shell.onAdvanced(() => drawAll());
  if (W.sample) await resniff();
  else drawAll();
  shell.setDirty(false);
  return { leave: () => { clearTimeout(timer); offAdvanced(); } };
}

// needsList lists, per line, what its assumptions vary by that a format
// lacks ({line, missing: [{name, label, kind, effect}]}), and what follows.
export function needsList(needs) {
  return h("ul", { class: "plain small needs" }, (needs || []).flatMap((n) => n.missing.map((x) =>
    h("li", { "data-line": n.line, "data-missing": x.name }, h("strong", { text: n.line }), `: varies by ${x.label}, which the format ${x.kind === "field" ? "does not map" : "does not declare"}: `,
      h("span", { class: "muted", text: x.effect })))));
}

// fixedBreaks are the column breaks of a fixed-width layout: where each
// field or attribute it reads starts and ends.
function fixedBreaks(L) {
  const out = new Set();
  for (const sp of [...Object.values(L.fields || {}), ...Object.values(L.attributes || {})]) {
    if (sp.start === undefined) continue;
    out.add(sp.start - 1);
    out.add(sp.start - 1 + sp.length);
  }
  out.delete(0);
  return [...out].sort((a, b) => a - b);
}

// readDate is a date as the engine reads it under a format, or "—".
function readDate(v, f) {
  const at = (tok) => f.indexOf(tok);
  const y = at("YYYY"), mo = at("MM"), d = at("DD");
  if (v.length !== f.length) return "—";
  const Y = v.slice(y, y + 4), M = v.slice(mo, mo + 2), D = v.slice(d, d + 2);
  return `${Y}-${M}-${D}`;
}
