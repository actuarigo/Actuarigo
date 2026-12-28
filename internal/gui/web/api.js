// api.js: the page's one seam to the server. Every request goes through
// call(); no other module calls fetch (a test checks). A build that runs the
// server's handlers in the browser (WebAssembly) replaces call() and nothing
// else. Errors are {status, message, field?}, shown through one banner.

const token = new URLSearchParams(location.search).get("t") || "";

export class ApiError extends Error {
  constructor(status, message, field, permission) {
    super(message);
    this.status = status;
    this.field = field;
    this.permission = !!permission; // the disk refused access (browse)
  }
}

let onError = (e) => console.error(e);

// setErrorHandler sets who shows a failed request (the shell's banner).
export function setErrorHandler(fn) { onError = fn; }
// setCautionHandler sets who shows a choice the program could not take (the
// shell's amber banner), sayCaution's text.
let onCaution = (text) => console.warn(text);
export function setCautionHandler(fn) { onCaution = fn; }
export const sayCaution = (text) => onCaution(text);
// sayFailed shows a quiet request's failure, for a caller that asks first
// whether its page is still the one shown.
export const sayFailed = (e) => onError(e);

async function call(method, url, body, quiet) {
  let res;
  try {
    res = await fetch(url, {
      method,
      headers: { "X-Token": token, "Content-Type": "application/json" },
      body: body === undefined ? undefined : JSON.stringify(body),
    });
  } catch (e) {
    const err = new ApiError(0, "Lost connection to Actuarigo. Restart the app.");
    if (!quiet) onError(err);
    throw err;
  }
  const data = await res.json().catch(() => ({}));
  if (!res.ok) {
    const err = new ApiError(res.status, (data && data.error) || res.statusText, data && data.field, data && data.permission);
    if (!quiet) onError(err);
    throw err;
  }
  return data;
}

const qs = (params) => {
  const p = new URLSearchParams();
  for (const [k, v] of Object.entries(params || {})) if (v !== undefined && v !== null && v !== "") p.set(k, v);
  return p.toString();
};
const get = (url, params, quiet) => call("GET", url + "?" + qs(params), undefined, quiet);
// text is a GET answered with a file, not JSON (Structure › Mapping's
// Export CSV), its body as text.
async function text(url) {
  let res;
  try {
    res = await fetch(url, { headers: { "X-Token": token } });
  } catch (e) {
    const err = new ApiError(0, "Lost connection to Actuarigo. Restart the app.");
    onError(err);
    throw err;
  }
  if (!res.ok) {
    const data = await res.json().catch(() => ({}));
    const err = new ApiError(res.status, (data && data.error) || res.statusText);
    onError(err);
    throw err;
  }
  return res.text();
}
const post = (url, body, quiet) => call("POST", url, body, quiet);

let schemaCache = null;

// tabId is this page's random id, made when it loads.
const tabId = (crypto.randomUUID && crypto.randomUUID()) || Math.random().toString(36).slice(2) + Date.now().toString(36);

export const api = {
  reportingStresses: () => get("/api/reporting/stresses"),
  // A valuation's page (VP1), by its name; quiet: an unknown name is the
  // page's own "not found".
  // close: the close chosen on Results (CL1a), the current close when blank.
  // (IP2a) view: Results' choice within the close, a query ("entity=…").
  valuation: (name, close, view) => get("/api/valuation", { ...Object.fromEntries(new URLSearchParams(view || "")), name, close }, true),
  saveValuation: (name, req) => post("/api/valuation?" + qs({ name }), req),
  // Home's valuations (VP2a): New valuation's offer, and Create, Rename and
  // Remove ({action, name, to, basis, entities, date}); quiet: the dialog
  // says a refusal itself.
  valuationOffer: () => get("/api/valuations/new", {}, true),
  changeValuations: (req) => post("/api/valuations", req, true),
  // New close… (VP2b): {date, dry}; {problem} when refused or dry, else {date}.
  newClose: (name, req) => post("/api/valuation/close?" + qs({ name }), req),
  // Copy from another valuation… (VP2c): this valuation's asset rules a
  // copy of from's, their tables copied beside them.
  copyValuation: (name, from) => post("/api/valuation/copy?" + qs({ name }), { from }),
  // A scenario file picked on a valuation's Scenarios and rates (VP2d),
  // not saved yet: {name, small, error} in the server's words.
  valuationScenarioFile: (name, path, input) => post("/api/valuation/scenario-file?" + qs({ name }), { path, input }, true),
  // A file picked on a valuation's file row (IP2c), not saved yet:
  // {name, small, line, error} in the row's words.
  valuationFile: (name, path, input) => post("/api/valuation/file?" + qs({ name }), { path, input }, true),
  valuationSaveFile: (name, input, dir, file) => post("/api/valuation/save-file?" + qs({ name }), { input, dir, name: file }),
  // A curve's table as its table page is about to write it (VP2d),
  // checked as a picked table is: {problem} in the row's words, "" for none.
  valuationCurveCheck: (name, input, path, header, rows) => post("/api/valuation/curve-check?" + qs({ name }), { input, path, header, rows }),
  // runValuation(name, close) runs the valuation's current close (or the
  // re-opened close dated close) on its inputs as saved (VP3a); its
  // progress is the run status's (kind "valuation").
  // Quiet: a run in progress is said in the run panel, as a note.
  runValuation: (name, close) => post("/api/valuation/run?" + qs({ name, close }), {}, true),
  // A valuation's Sign off…, Re-open… and Check on its Results (CL1a),
  // each on the close date of the valuation named; quiet: the dialog says
  // a refusal.
  signClose: (valuation, date, by) => post(`/api/reporting/periods/${encodeURIComponent(date)}/sign?` + qs({ valuation }), { by }, true),
  reopenClose: (valuation, date, reason) => post(`/api/reporting/periods/${encodeURIComponent(date)}/reopen?` + qs({ valuation }), { reason }, true),
  checkClose: (valuation, date) => post(`/api/reporting/periods/${encodeURIComponent(date)}/verify?` + qs({ valuation }), {}, true),
	structure: () => get("/api/structure"),
	saveStructure: (documents) => post("/api/structure", documents),
	checkStructure: () => post("/api/structure/check", {}),
	// Structure › Mapping (ST2a): rows changed, or a CSV file read, into the
	// documents (nothing written); the export as CSV text.
	structureMapping: (req) => post("/api/structure/mapping", req),
	structureBlock: (name) => get("/api/structure/block", {name}, true), // quiet: the page says what is missing
	structureEntities: (req) => post("/api/structure/entities", req),
	structureMappingCSV: () => text("/api/structure/mapping.csv"),
	// Export CSV: the same file written by the server into dir ({path}).
	exportStructureMapping: (dir) => post("/api/structure/mapping/export", { dir }),
	structurePortfolio: (portfolio) => get("/api/structure/product", {portfolio}, true), // the same row, a portfolio's
	structureProduct: (line) => get("/api/structure/product", {line}, true), // quiet: a read-back that fills in
	// productReserve: the reserve methods a product can use and its legacy
	// settings file's row (PJ2b); statutoryBasis, a file picked and not
	// saved yet ("" for none), else the line's.
	productReserve: (line, statutoryBasis) => get("/api/product/reserve", statutoryBasis === undefined ? {line} : {line, picked: 1, statutory_basis: statutoryBasis}, true),
  token,
  state: () => get("/api/state"),
  // The schema of every document kind, the feature registry and what the
  // page fills its dropdowns from; read once.
  schema: async (fresh) => {
    if (!schemaCache || fresh) schemaCache = await get("/api/schema");
    return schemaCache;
  },
  // quiet: a failure is the caller's to show (a status read in the background).
  doc: (kind, path, product, quiet) => get("/api/doc", { kind, path, product }, quiet),
  saveDoc: (req) => post("/api/doc", req),
  previewDoc: (req) => post("/api/doc/preview", req, true),
  // checkDocFirst: only the file's check as it is, before a save writes a
  // table: {before}, its receipt.
  checkDocFirst: (req) => post("/api/doc/preview", { ...req, check: true }),
  // createSensitivity({path, name, lines, financials, all_lines,
  // all_portfolios, portfolios, strategy, strategy_variant, from}): a new
  // sensitivity with an override file per line (or portfolio) it changes.
  createSensitivity: (req) => post("/api/sensitivities/create", req),
  // What each sensitivity's all-lines file does on the run's lines, by
  // name: the lines it is not applied to, and the values it replaces.
  sensitivityEffects: (path) => get("/api/sensitivities/effects", { path }, true),
  // sensitivityChanges: every input one sensitivity changes, in words (SN1a §4.2).
  // With name, its page (SN3b: rows with their effects, summary, kind,
  // note, pages, strategy); without, the list's rows ({sensitivities:
  // [{name, summary, kinds, kind}]}).
  sensitivityChanges: (path, name) => get("/api/sensitivities/changes", { path, name }, true),
  // sensitivityTarget({path, name, target, line, portfolio, strategy}):
  // a file added to a sensitivity, or its strategy changed ({ok, href}).
  sensitivityTarget: (req) => post("/api/sensitivities/target", req),
  // renameSensitivity({path, from, to, files}): its name, and its files
  // when asked.
  // lostItem: a sensitivity's change to a list's item its product no longer
  // has ({lost: {text, noun, key, name, item, names}}, or null), and its
  // repair ({path, key, name, item, to}; to blank drops the change).
  lostItem: (path) => get("/api/sensitivities/lost-item", { path }),
  repairLostItem: (req) => post("/api/sensitivities/lost-item", req),
  renameSensitivity: (req) => post("/api/sensitivities/rename", req),
  // everyLayout: the every-product sensitivity's page, the union of the
  // run's products' layouts (SN2b §1.5); everyLayout(line) one product's
  // sensitivity page, its layout with a sensitivity's own groups (UP1b).
  everyLayout: (line) => get("/api/layout/every", line ? { line } : {}, true),
  sensitivityAssetScope: (path, name) => get("/api/sensitivities/asset-scope", { path, name }, true),
  // stressLayout: a portfolio stress's page (SN3a): the layout, the class
  // types and their classes, the file (portfolio "": every portfolio;
  // path another sensitivities file). financialsLayout: the financials
  // file's sections. sensStrategy({name, strategy, variant}): the strategy
  // a sensitivity runs.
  stressLayout: (name, portfolio, path) => get("/api/layout/stress", { name, portfolio, path }),
  financialsLayout: () => get("/api/layout/financials", {}, true),
  // strategyLayout: a strategy variant's page in a sensitivity (SN3a §3.1).
  strategyLayout: () => get("/api/layout/strategy", {}, true),
  sensStrategy: (req) => post("/api/sensitivities/strategy", req),
  // sensitivityResult({key, op, operand, base, every, path}): what a Scale or Add
  // being typed makes of the base, in the server's words ({text}; SN2a §3.2).
  sensitivityResult: (req) => post("/api/sensitivities/result", req, true),
  // A sensitivity's all-lines file (kind portfolio: its all-portfolios
  // file): only the values it sets.
  allLinesDoc: (path, quiet, kind) => get("/api/doc", { kind: kind || "liability", path, all_lines: "1" }, quiet),
  // A shared template (a liability file in the model's shared/ folder):
  // only the values it sets, with the fields it may set (template_keys).
  templateDoc: (path, quiet) => get("/api/doc", { kind: "liability", path, template: "1" }, quiet),
  // templates(): the model's shared templates ({dir, templates: [{path,
  // name, basis_name, keys, used_by, error}]}).
  templates: (quiet) => get("/api/templates", {}, quiet),
  summary: (params) => get("/api/inforce/summary", params, true),
  // newSales(line): a new-sales line's card ({line, parent, plan (its
  // summary, "$50m a year from Jan 2027"), plan_error, own_inputs}); quiet.
  newSales: (line) => get("/api/new-sales", { line }, true),
  // The new-sales steps (pages/newsales.js): recentIssues({line, months,
  // from, to, group, size}): the policies a parent issued in a window
  // counted back from the newest issue date in the file, grouped, with the groups as cells
  // ({has_recent, records, policies, premium, face, first, last, fields,
  // groups, columns, rows, common, truncated, max_records}); salesPlan(path, line):
  // a plan's keys in order ({plan, columns, rows, shared_with}); salesCheck({line,
  // parent, product, assumptions, values, cells}): a plan not yet written
  // through the engine's checks ({ok, errors, warnings, cells, years,
  // projection, first, last}); salesFields(product): the in-force fields
  // the steps offer ({needed, one_of, characteristics}).
  recentIssues: (params) => get("/api/newsales/recent", params, true),
  salesPlan: (path, line) => get("/api/newsales/plan", { path, line }, true),
  saveSalesPlan: (req) => post("/api/newsales/plan", req, true),
  salesCheck: (req) => post("/api/newsales/check", req, true),
  salesFields: (product) => get("/api/newsales/fields", { product }, true),
  // keepPreview({line, keep_records}): what rules on the rows a line uses
  // do with its file ({read, left_out (by rule), kept, undecided, rules,
  // totals: [{field, label, file, kept}], truncated, error}); quiet.
  keepPreview: (req) => post("/api/inforce/keep-preview", req, true),
  // attachInforce({line, inforce, fields, strategies}): a line that has a
  // format keeps it ({layout, kept: true}); one with none gets the file's
  // columns matched to the product's inputs by header and its format
  // written ({layout, matched, unused}); the projection file is the
  // caller's to save.
  attachInforce: (req) => post("/api/inforce/attach", req, true),
  // The in-force layouts the projection can read, in plain words.
  layouts: (quiet) => get("/api/layouts", {}, quiet),
  // The asset layouts in the model's formats/assets/ folder, and the
  // built-in ones (read only).
  assetLayouts: () => get("/api/layouts/assets"),
  duplicateAssetLayout: (source, path, name) => post("/api/layouts/duplicate", { source, path, name }, true),
  // The records a layout can read ({catalogs: [{record, name, help,
  // asset, fields}], rating_presets}).
  layoutCatalogs: () => get("/api/layouts/catalogs"),
  // The layout wizard: an existing layout as its state and the catalog
  // (path "" for the record's catalog alone), a sample file's guesses ({path, type, delimiter,
  // skip_rows, header, breaks, names, record}), the sample read through the layout
  // being built ({path, product, layout, holdings, holdings_layout}), and saving it ({path, edit,
  // sample, product, columns, layout}: columns, the sample's as sniffed,
  // for the file's "not used" comment).
  layoutOpen: (path, record) => get("/api/layouts/open", { path, record }),
  layoutSniff: (req) => post("/api/layouts/sniff", req),
  layoutPreview: (req) => post("/api/layouts/preview", req, true),
  layoutSave: (req) => post("/api/layouts/save", req),
  // declareAttribute({layout, column, name, line}): a column of the file
  // declared as an attribute in its layout ({ok, name, summary}: the line's
  // summary as it now is, with a line); the caller shows a failure.
  declareAttribute: (req) => post("/api/layouts/attribute", req, true),
  // startAssets(): the starter asset portfolio and strategy copied beside
  // the model and listed there ({ok, errors, portfolio, changed}).
  startAssets: (req) => post("/api/assets/starter", req || {}),
  // portfolios(): the model's asset portfolios (what each holds, file by
  // file, the cross-file problems, who uses it) and strategies ({model,
  // portfolios, strategies, tags, line_tags, income}).
  portfolios: (quiet) => get("/api/portfolios", {}, quiet),
  // changePortfolios({action: create|duplicate|set_tags|add_file|replace_file,
  // name, tags, start, from, how, file, layout, old}): {ok, errors, list}.
  changePortfolios: (req) => post("/api/portfolios", req),
  // holdingsTable(name): a portfolio's holdings as its files give them,
  // read undated ({rows: [{id, record, shape, schedule_file, structure,
  // rating, par, maturity, below_line, blocks}],
  // total, yellow_line_text, error}).
  holdingsTable: (name) => get("/api/portfolios/holdings", { name }, true),
  // changeProducts({action: create|assumptions|duplicate, name, product,
  // start, from, parent, how, base, treaties}): a new or duplicated
  // product's files (and line), written by the server ({ok, errors,
  // assumptions: the new file as the projection writes it}).
  changeProducts: (req) => post("/api/products", req),
  // changeAssetClasses({action: create|attach|set_assumptions, name, type,
  // portfolio, new_portfolio, start, from, file, assumptions}): New asset
  // class, a class's holdings file attached (a class that has a format
  // keeps it: kept), its assumptions file named ({ok, errors, assumptions,
  // layout, matched, kept, attach_error}).
  changeAssetClasses: (req) => post("/api/asset-classes", req),
  // classSummary(name): a class's holdings file in its format ({inforce,
  // layout, exists, records, columns, mapped, unused, error}); quiet.
  classSummary: (name) => get("/api/asset-classes/summary", { name }, true),
  // changeStrategies({action: create|duplicate|move_weights, name, kind, from, how}):
  // {ok, errors, list}.
  changeStrategies: (req) => post("/api/strategies", req),
  // strategyUniverse(path): a strategy file's purchase universe ({file,
  // layout, builtin, rows: [{name, term_years, coupon_type, frequency,
  // rating, spread, asset_class, weight, bucket}], error}).
  strategyUniverse: (path) => get("/api/strategies/universe", { path }, true),
  // describe(product, key, value, index, path, values): a field's value in words, read
  // back through its loader ({text, summary, sub, parts: {inner key: text},
  // errors: [{key, message}]}; a whole list without index: items, one each
  // in order); with index, value is that item of the list; path the
  // document (the tables an item reads); values, the page's other values
  // a field's words also read (extended term's amount); quiet.
  describe: (product, key, value, index, path, values) => post("/api/describe", {
    product, key, value, ...(index === undefined ? {} : { index, path: path || "" }), ...(values ? { values } : {}),
  }, true),
  // describeBlock(product, key, values, path, line, cls): a block of several fields
  // drawn as one (the UL charges table, the commissions schedule, the
  // expenses table: key its table's key; the Mortality block: "mortality")
  // in words, from the page's values by key; path the document (files
  // relative to it); line the product's (a rate table's words on its
  // in-force records) ({text, parts, errors}); quiet.
  describeBlock: (product, key, values, path, line, cls) => post("/api/describe", { product, key, value: values, path, ...(line ? { line } : {}), ...(cls ? { class: cls } : {}) }, true),
  // coiCheck(path, product, values): a UL or IUL's current COI rates against
  // the guaranteed maximum table's, as the projection compares them
  // ({status: above | at | below | none | unchecked | "", text, ages:
  // [[from, to]] attained ages above, cells, count}); quiet.
  // content: the current table's text as the table page holds it.
  coiCheck: (path, product, values, content) => post("/api/charges/coi-check", { path, product, value: values, ...(content ? { content } : {}) }, true),
  // tableGrid(path): a table file as the table page shows it ({path, name,
  // header, rows, keys: [{col, name, values}], age, select, summary,
  // too_large, used_by: [{line, class, key, label}], shape, error}); quiet.
  // key (and cls, an asset class's name): the input reading it, its
  // tableInput as input (TB2b). A reference and its folder let the server
  // report whether that reference names this same file.
  tableGrid: (path, key, cls, reference) => get("/api/table/grid", { path, side: /^#\/valuation\//.test(location.hash) ? "holdings" : undefined, ...(key ? { key } : {}), ...(cls ? { class: cls } : {}), ...reference }, true),
  // tableInput(key, cls): what an input's table may be (TB2b: {key, format:
  // list | generic | a dedicated format, label, writable, read_only,
  // indexes, interpolate, default, list_index, value, rows, columns,
  // holdings}); quiet.
  tableInput: (key, cls) => get("/api/table/input", { key, side: /^#\/valuation\//.test(location.hash) ? "holdings" : undefined, ...(cls ? { class: cls } : {}) }, true),
  // library(): the tables shipped with the program (CL4a, GET /api/library):
  // {kinds: [{kind, label}], tables: [{path, name, kind, kind_label, for,
  // source, date, sha256, shape, in_model, same, file}], model}; quiet.
  library: () => get("/api/library", {}, true),
  // libraryUse(path, from): a library table copied into the open model's
  // tables/ folder at its path (never over a file there): {file, link (from
  // the file from, absolute), state: copied | in_model | own, words}.
  libraryUse: (path, from) => post("/api/library/use", { path, ...(from ? { from } : {}) }),
  // tableWrite(path, key, header, rows): a table written in its own format
  // (unchanged records keep their text; a format with no writer refused):
  // {ok, path}.
  // tableWrite: forSensitivity, the sensitivity's file, writes the
  // sensitivity's own copy of the table (SN1a §5); the answer names it.
  tableWrite: (path, key, header, rows, forSensitivity, metadata) => post("/api/table/write", { path, key, header, rows, metadata, ...(forSensitivity ? { for_sensitivity: forSensitivity } : {}) }),
  // tableTakeBack(made): a save that wrote tables (made, their writes'
  // receipts) ended without its document written: the files it created are
  // removed, and those saveDoc found keep the document from loading are as
  // they were ({undone}, their receipts).
  tableTakeBack: (made) => post("/api/table/take-back", { made }),
  // tableCheck(path, key, header, rows, name): a table of a checked shape
  // (UP1c) read through its shape's reader before it is written: {problem}
  // in words ("" when it can be saved) and its read-back {words, summary,
  // through}; name says a table not yet written ("The new table").
  tableCheck: (path, key, header, rows, name) => post("/api/table/check", { path, key, header, rows, ...(name ? { name } : {}) }),
  // tables(q): the table browser's places (CL4b, GET /api/tables): for an
  // input {folder, cur, key, line, class}, for the Tables view {view: 1}.
  tables: (q) => get("/api/tables", q, true),
  // tablesAdd(files, folder): CSV files (absolute) copied into the open
  // model's tables/ folder (D16; a taken name gets _2, never over a file):
  // {files: [{source, name, file, link, state: copied | renamed | in_model
  // | refused, reason, words}], words, refused}.
  tablesAdd: (files, folder) => post("/api/tables/add", { files, ...(folder ? { folder } : {}) }),
  // tablePick(file): a table picked for an input (absolute): {file, root,
  // words, refused}, the file itself inside the model's folder root, else its
  // copy in the model's tables folder, words saying so; refused is why one
  // was not copied for what it is (not a CSV, too large).
  // Quiet: the picker says it (picker.js tableIntoModel).
  tablePick: (file) => post("/api/tables/pick", { file }, true),
  // Export to Excel… (XL2a): where the folder browser opens and the name it
  // offers there ({dir, name}); the workbook written into dir as name (a
  // taken name gets " (2)"): {file, tabs, words, notes}.
  tablesExportStart: (dir) => get("/api/tables/export", { dir }),
  tablesExport: (dir, name) => post("/api/tables/export", { dir, name }),
  // tablesImport(workbook, old): what importing the workbook (absolute)
  // into the open model would do, its report in words (XL2b; old: the old
  // workbook's file name for a re-import); nothing is written.
  tablesImport: (workbook, old) => post("/api/tables/import", { workbook, ...(old ? { old } : {}) }),
  // tablesImportApply(workbook, old, edited): the import written; with
  // tables edited in Actuarigo among them only when they are edited (their
  // files, as the report shown named them), which it then overwrites;
  // another set writes nothing ({stopped, reopen}).
  tablesImportApply: (workbook, old, edited) => post("/api/tables/import/apply", { workbook, ...(old ? { old } : {}), edited, ...(edited.length ? { overwrite_edits: true } : {}) }),
  // tableLibraryGrid(path): a library table as the table page reads one
  // (its embedded bytes; Used by the model's copy's).
  tableLibraryGrid: (path) => get("/api/table/grid", { path, library: 1 }, true),
  // tableDescribe(path): what a mortality table file is, read by the
  // engine's table reader ({text, error}); quiet.
  tableDescribe: (path) => get("/api/table/describe", { path }, true),
  // deals(): the model's reinsurance deals ({dir, deals: [{path, rel, name,
  // products: [{line, product, view}], treaties, error}]}): the deal files
  // its lines name and those in its deals/ folder.
  deals: (quiet) => get("/api/deals", {}, quiet),
  // deleteDeal(path): the deal's links taken off every line, then its
  // file deleted ({ok, changed}).
  deleteDeal: (path) => post("/api/deals", { action: "delete", path }, true),
  // reinsuranceCheck({line, files, face}): the engine's verdict on a
  // line's treaty set (files: [{path, values}] as the page has them, values
  // unsaved edits; none: the files as saved): {ok, errors: [{text, treaty,
  // ladder, band, file}], ladders: [{amount, when, kept, ceded_below,
  // bands: [{lower, upper, total, kept, over, treaties: [{name, share,
  // proportional}]}]}], varies, stack, samples, most, held}; quiet.
  reinsuranceCheck: (req) => post("/api/reinsurance/check", req, true),
  // rateTableCheck({line, key, file, columns}): a rate table (lapse or
  // withdrawals) against the line's in-force file: {file, columns:
  // [{header, how: matched | mapped | unknown | pending | year | rate,
  // field, source}], options, errors, no_file, checked, records, missing,
  // combos: [{combo, words, records, ids}], truncated, blank}; quiet.
  // Also any key's from_table pick ({line, key, file, columns, shape:
  // list | number | text, between}) and an asset class key's ({portfolio,
  // class, key, file}): TB2a's amber field.
  rateTableCheck: (req) => post("/api/rate-table/check", req, true),
  // help(): the embedded documentation, [{name, title, product}];
  // help(name): one file's {name, text}; set "app": the app's own help
  // (web/help/) instead of the actuarial documentation.
  help: (doc, set) => get("/api/help", { doc, set }),
  // searchIndex(): everything the magnifier finds, {entries: [{kind, menu,
  // item, title, detail, haystack, route, line, feature, advanced, group}]};
  // an entry after the first of its group leaves out the group's haystack.
  searchIndex: () => get("/api/search-index", {}, true),
  // The scenario generator configs in a folder ({dir, configs: [{path,
  // name, generator, interest, error}], used: the names of the folder's
  // files, generators: [{name, label, about}]}),
  // a generation's plan ({path, dry: true}) or its start ({path,
  // scenarios?}): {ok, plan} or {ok: false, errors}; and its status
  // ({running, path, done, total, error, errors, summary}).
  generators: (dir) => get("/api/generators", { dir }),
  generate: (req) => post("/api/generate", req),
  generateStatus: () => get("/api/generate/status", {}, true),
  // runFile(path) reads a run file; selectRunFile(path) also makes it the
  // current projection (saved in the preferences). Both {path, run, exists,
  // projection_path, layouts, projection, ...}.
  runFile: (path) => get("/api/run-file", { path }),
  selectRunFile: (path) => post("/api/run-file", { path }),
  // Model folders (MF1b). openModel(path, dry): the model in path opened
  // ({opened, model}), or {not_model, folder} when it holds none (nothing
  // changed); dry only says which (quiet). Refused while a run is going,
  // in the banner. recentModels(): [{name, folder, projection, current,
  // created_with}], the open model first; forgetModel(projection) takes
  // one off that list (the folder is never touched).
  openModel: (path, dry) => post("/api/models/open", { path, dry: !!dry }, !!dry),
  recentModels: () => get("/api/models/recent", {}, true),
  forgetModel: (projection) => post("/api/models/recent", { remove: projection }),
  // startScreen(): the start screen with no model open (CL3), every word
  // the server's: {heading, start_column, recent_column, start: [{label,
  // small, action, projection, starter}], recent: [{name, folder,
  // projection, gone, state, remove}], empty, note}.
  startScreen: () => get("/api/models/start", {}, true),
  // newModel(name, where) and copyModel(name, where): New model and Save
  // model as (MF2a), {projection, outside}; quiet, the dialog says why.
  newModel: (name, where) => post("/api/models/new", { name, where }, true),
  copyModel: (name, where) => post("/api/models/copy", { name, where }, true),
  // projections(): the model's projections, the current first ({model,
  // projections: [{name, run_file, projection_file, own_keys, lines,
  // valuation_date, scenarios, interest_file, index_file, interest_set,
  // index_set, own_scenarios, sensitivities, sensitivities_run, out,
  // last_run, warning, current, editable, removable, remove_why}],
  // shared_with: {run_file: [names]}}).
  projections: (quiet) => get("/api/projections", {}, quiet),
  // projectionScope(params): the Runs menu of the current projection's
  // model and a selection resolved by the runner (ST3b): params entities,
  // blocks, lines, portfolios (comma-separated), or saved: 1 for the run
  // file's own ({items, pick, closed, lines, products, portfolios,
  // readback, note, saved}).
  projectionScope: (params) => get("/api/projection/scope", params, true),
  // home(): the model's projections as Home reads them ({model,
  // projections: [{name, run_file, current, valuation_date, horizon_years,
  // products: [{line, product, label, mode, sales_lines, also_in}],
  // every_line, assets: {income, nier_rate, nier_table, portfolios, every_portfolio,
  // strategy, also_in, error}, scenarios: {interest_set, index_set, run,
  // count, total, also_in, error}, sensitivities, sensitivities_error, out,
  // last_run, freshness: {state: not_run|failed|untracked|out_of_date|
  // up_to_date, updated, changes: [{file, role, how}], more, first, title},
  // warning}], error}).
  home: () => get("/api/home"),
  // scenarioSets(): the scenario sets in the model's folder ({sets: [{path,
  // name, kind: interest|index, count, labels, read_by, error}]}).
  scenarioSets: () => get("/api/scenario-sets", {}),
  // scenarioSniff({path, kind: interest|index, edit}): a scenario CSV's
  // proposed description ({csv, kind, name, delimiter, skip_rows, scenario,
  // time, columns: [{column, tenor|index}], percent, rate_type, compounding,
  // edit, headers, not_read, detected, note, summary: {scenarios,
  // first_month, last_month, labels}, problem, existing, error}); a .yaml
  // without edit: its kind as a layout ({layout_kind}).
  scenarioSniff: (req) => post("/api/scenario-sniff", req, true),
  // scenarioSave(description): writes the description once the loader has
  // read it ({path, name, summary}, or {error} in plain words).
  scenarioSave: (req) => post("/api/scenario-save", req, true),
  // changeProjections({action: create|duplicate|rename|remove|detach|override,
  // run_file, name, lines, set, unset}): the new list.
  changeProjections: (req) => post("/api/projections", req, req.action === "rename"),
  // remove({kind: line|generator|layout|inforce|portfolio|strategy|asset_file, name|path, delete_files,
  // dry}): what a removal does ({projections, sensitivities, deletable,
  // refused, used_by: [{name, kind}], used_by_fix}; dry: the plan only),
  // else does it ({…, changed}).
  remove: (req) => post("/api/remove", req, !!req.dry),
  check: (req) => post("/api/check", req),
  run: (req) => post("/api/run", req),
  // runQueue({runs: [{path, skip_sensitivities}]}) runs each in turn;
  // runStatus then has queue: {runs, done, total, current, failed:
  // [{run_file, error}], active}, kept until the next run starts.
  runQueue: (req) => post("/api/run/queue", req),
  runStatus: (since) => get("/api/run/status", { since }, true),
  stopRun: () => post("/api/run/stop"),
  // browse(dir, mode, quiet, exact): a folder for the file picker ({dir,
  // parent, parent_name, file, entries, sep, home, places}); dir may start
  // with ~ and may name a file; exact: a dir that does not exist is an error.
  browse: (dir, mode, quiet, exact) => get("/api/browse", { dir, mode, exact: exact ? 1 : "" }, quiet),
  file: (path) => get("/api/file", { path }),
  saveFile: (path, content, kind) => post("/api/file", { path, content, kind }),
  // csv(path, limit, column, value): the file's first rows (with column
  // and value: the header and the rows whose column holds the value).
  csv: (path, limit, column, value) => get("/api/csv", { path, limit, column, value }, true),
  outputs: (dir) => get("/api/outputs", { dir }, true),
  // runs(dir): the run folders, newest first ({latest, dir, runs}), with
  // dir among them when it is one (dir comes back absolute).
  runs: (dir) => get("/api/runs", { dir }, true),
  reveal: (path) => post("/api/reveal", { path }),
  // open(path): opens a run's workbook (.xlsx) with the system's default
  // application; quiet, so the page says what failed beside the file.
  open: (path) => post("/api/open", { path }, true),
  // ping and bye carry the page's tab id: the app quits when every tab
  // has said bye (or gone quiet), not when one of several closes.
  ping: () => post("/api/ping", { id: tabId }, true),
  // The page's unsaved mark, sent when it changes (shell.js's setDirty):
  // the desktop window's title and close question read it (DW1).
  unsaved: (on) => post("/api/unsaved", { unsaved: on }, true),
  // openLink(url): a link to an outside address, opened in the system
  // browser (shell.js's click rule, DW2a), never in the page's window.
  openLink: (url) => post("/api/open-link", { url }),
  // pick(title, mode, start): the desktop window's own Open dialog (DW4):
  // {native: false} with none (a browser tab), else {native: true, path},
  // path "" on Cancel. Quiet: the page's own picker opens on any failure.
  pick: (title, mode, start) => post("/api/pick", { title, mode, start }, true),
  bye: () => navigator.sendBeacon("/api/bye?t=" + encodeURIComponent(token) + "&id=" + encodeURIComponent(tabId)),
};
