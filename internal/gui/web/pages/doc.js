// pages/doc.js: a document open in the form: any kind, from its schema.
// openDocument is what the product, assets, scenarios and other pages use;
// the routes #/doc/<kind>/<path> (edit) and #/schema-preview/<kind>/<path>
// (read-only, for development) show any file through it.

import { api, ApiError } from "../api.js";
import { h, button, modal, toast, basename, dirname, resolvePath, pickFile, fill, editText, askText } from "../ui.js";
import { prepareTableCopy } from "../tablepage.js";
import { createForm } from "../form.js";
import { pages, shell } from "../shell.js";
import { searcher } from "../search.js";
import { errorKeys, missingText, fileError, msgText, msgField } from "../model.js";
import { layoutOf, walk, withOptionsOf } from "../layout.js";
import { TABLE_SUB } from "../kit.js";

// pageSchema is the schema the open page read (a required input's name).
let pageSchema = null;

// errorText is an error in the page's words (missingText); any other
// error as given. No input is required: a blank is never an error.
function errorText(msg, f, product) {
  return missingText(msg, f, product);
}

// errorKeys is model.js': each field an error names, to the error in the
// page's words.
export { errorKeys };

// fieldRouter, set by a page drawing one section at a time (the product
// page), opens the section holding a key: scrollToField asks it first.
let fieldRouter = null;
export const setFieldRouter = (fn) => { fieldRouter = fn; };

// scrollToField brings a field into view (its section may be far down,
// or another section's page): a key inside a block, the part of its
// field's box that draws it.
export async function scrollToField(key) {
  if (fieldRouter && !document.getElementById("field-" + key)) await fieldRouter(key);
  let el = document.getElementById("field-" + key);
  if (!el) {
    const box = [...document.querySelectorAll("[data-key]")].find((x) => key.startsWith(x.dataset.key + "."));
    el = box ? box.querySelector(`[data-part="${CSS.escape(key.slice(box.dataset.key.length + 1))}"]`) || box : null;
  }
  if (el) el.scrollIntoView({ behavior: "smooth", block: "center" });
}

// errorItems are a save's messages (the server's, in the page's words), each
// once: a message that names a field (its refs) is a link that scrolls to
// it, its inner key when it names one.
export function errorItems(errors, fields, product, values) {
  const seen = new Set();
  const items = [];
  for (const msg of errors || []) {
    const file = fileError(msg, fields, product, values);
    const at = file ? (file.key ? { key: file.key, part: file.key } : null) : msgField(msg, fields);
    const text = file ? file.text : at ? errorText(msgText(msg), fields.find((f) => f.key === at.key), product) : msgText(msg);
    if (seen.has(text)) continue;
    seen.add(text);
    const title = typeof msg === "object" && msg.title ? msg.title : null;
    items.push(at ? h("a", { href: "#", "data-key": at.key, title, onclick: (e) => { e.preventDefault(); scrollToField(at.part); } }, text) : title ? h("span", { title, text }) : text);
  }
  return items;
}

// refusedNote is a value refused for its range at its field, quietly: the
// rule ("Allowed: 0 to 1.") and that the value typed is kept on the page,
// not saved ("Annuitization rate = 5 is outside [0, 1]", the server's).
export function refusedNote(text) {
  const m = /^.*? = (.+?) (is outside \[([^,\]]+), ([^\]]+)\]|must .*)$/.exec(text);
  if (!m) return text + ". Not saved: the page keeps it until you change it.";
  const rule = m[3] !== undefined ? `Allowed: ${m[3]} to ${m[4]}` : m[2].charAt(0).toUpperCase() + m[2].slice(1);
  return `${rule}. ${m[1]} is not saved: the page keeps it until you change it.`;
}

// refusedNotes are a save refused only for values outside their range
// (the server's refused): each a quiet note at its field (refusedNote),
// by key; one the page cannot place is a quiet note at the top.
export function refusedNotes(errors, fields, product) {
  const at = {};
  const loose = [];
  for (const msg of errors || []) {
    const f = msgField(msg, fields);
    if (f && !at[f.key]) at[f.key] = refusedNote(msgText(msg));
    else if (!f) loose.push(msgText(msg));
  }
  if (loose.length) shell.banner("warn", "Not saved:", loose);
  return at;
}

// showErrors puts a save's errors at the top (errorItems). finish shows
// them as what is left to do on an incomplete file ("To finish this
// product:"), not as a failure.
export function showErrors(errors, fields, product, title, finish) {
  if (!errors || !errors.length) return;
  const box = shell.banner(finish ? "warn" : "bad", title || "The file does not load:", errorItems(errors, fields, product));
  if (finish) box.classList.add("finish");
  return errorKeys(errors, fields, product);
}

// openDocument({kind, path, product, readOnly, crumbs, fresh, name, back,
// sectionBody, sectionExtra, only, below, actions}) opens a document in the shell and
// returns the page (leave()). back: {href, label}, where Done (save if there
// are changes, then go) and the link at the top of the page lead; name: what
// the page is called when leaving it unsaved asks to save. only: the
// sections shown (and listed in the rail), of the kind's own sections; Save
// still writes the whole file, so the sections not shown stay as they are.
// above: what the page shows over the form (under its banners); below:
// what it shows under the form; onChange(): called on every edit; check():
// false refuses a save (the page says why); beforeSave(): document-wide work
// on explicit saves only, after the active section's save hooks. hasDrafts()
// keeps the unsaved mark on later automatic writes. afterWrite(r): after every
// save that wrote the file, loading or not (afterSave: one that loads);
// inforce: the product page's in-force sources' link
// (inforcesources.js), for the strategy page; holdingsLayouts: a portfolio's
// holdings formats, for a varies-by field on holdings ("Vary by something
// else…" opens the first one's attributes step); actions(): buttons the
// page's strip shows before the Advanced tools. The route's ?q= (words, from
// the magnifier on the bar) fills the rail search before the first draw,
// so the page opens narrowed to the matches, as if they were typed.
// top(form): an element placed above the form's first section, given the
// form's API (the product page's notes). query: the rail search's words in
// place of the route's ?q= (a page whose q means something else).
// formHost: where the form goes, when the page places it itself (the
// strategy page's Advanced); rail(): the rail's sections, [{id, label}],
// when the page draws sections of its own. railTop: an element at the top
// of the rail, above its search. finishPanel(errors): a product's file
// (kind liability with line) hands what it lacks to this, on opening and
// after every save that writes it ([] once it loads), in place of the "To
// finish this product:" banner. ownsSection(id): a section the page draws
// whole through sectionBody (its fields not drawn but searched);
// sectionFoot(id): the page's own groups after a section's layout groups.
// leadSections and footSections: a page's
// own sections (drawn through sectionBody) before and after the layout's
// groups; railCount(section): the rail's count beside a section, when
// not searching. layout: the layout the form draws (a liability file's
// product's when not given; a function is given the schema); self: the
// page's own name, left out of "Changes here also apply to".
// allLines opens a sensitivity's all-lines file (liability; product the
// list of the run's line products) or all-portfolios file (portfolio):
// only the values it sets, each marked, with Clear; the others read "each
// line's own".
// template opens a shared template (a liability file in the model's
// shared/ folder) as an all-lines file is opened: only the values it sets,
// with Clear, and Set on the fields every product takes (the others are not
// drawn unless it sets them); a save writes only those, with no extends,
// and asks first when products extend it. A template whose YAML extends
// another opens as any file that does.
// inforceLine (a sensitivity's page, SN2a): the line whose in-force file
// the fields read (its columns, its values to vary by), with no product
// page's to-do list; summary the page's in-force summary (an
// every-product sensitivity's, merged over the lines: sensitivities.js).
export async function openDocument(opts) {
  const { kind, path, readOnly, allLines } = opts;
  const product = opts.product || "";
  const one = Array.isArray(product) ? "" : product; // the product a check or a name reads
  const main = shell.main();
  fill(main, h("p", { class: "muted", text: "Opening…" }));
  const purchaseDocument = kind === "strategy";
  const [schema, doc, reportingState] = await Promise.all([api.schema(), opts.template ? api.templateDoc(path) : allLines ? api.allLinesDoc(path, false, kind) : api.doc(kind, path, one), purchaseDocument ? (opts.reportingState || api.state()) : null]);
  if (!schema.kinds[kind]) throw new Error("unknown document kind " + kind);
  pageSchema = schema;
  const template = !!doc.template;
  // The layout the form draws one section at a time: the page's
  // (opts.layout, or opts.layout(schema): an asset class's), else a
  // liability file's product's.
  const layout = opts.layout !== undefined ? (typeof opts.layout === "function" ? opts.layout(schema) : opts.layout)
    : kind === "liability" ? (Array.isArray(product) ? withOptionsOf(layoutOf(schema, product), product.map((p) => layoutOf(schema, p)))
      // A shared template: every product's option labels (never the
      // engine's "exponential").
      : opts.template ? withOptionsOf(layoutOf(schema, ""), Object.values(schema.page_layouts || {})) : layoutOf(schema, product)) : null;
  const accepted = groupedSchema(template ? templateSchema(schema.kinds[kind], doc) : schema.kinds[kind], layout, schema.picks);
  // Rendering is gated; accepted values remain in doc.values and are saved
  // intact. Existing tags never turn reporting controls on by themselves.
  const sch = purchaseDocument && reportingState?.reporting_on !== true ? { ...accepted, fields: accepted.fields.map((field) => field.key === "templates" ? { ...field, item: (field.item || []).filter((item) => item.key !== "sba_category") } : field) } : accepted;
  const summary = opts.summary || (kind === "liability" && opts.line ? await api.summary({ line: opts.line }).catch(() => null) : null);
  const values = doc.values;
  let errors = errorKeys(doc.messages || doc.errors, sch.fields, one);
  // A product's file that does not load yet (a new product started blank)
  // opens as any other; what it lacks is listed as what is left to do.
  const finish = kind === "liability" && !!opts.line;
  const visibleSchema = purchaseDocument && reportingState?.reporting_on !== true ? { ...schema, kinds: { ...schema.kinds, [kind]: sch } } : schema;
  const search = searcher(visibleSchema);
  search.set(opts.query ?? (new URLSearchParams(location.hash.split("?")[1] || "").get("q") || ""));
  // loaderErrors: the loader's errors whole, from the open or the last
  // save (the strategy page puts each on its part's row).
  const ctx = { dir: dirname(path), choices: schema.scenario_choices, summary, schema, docPath: path, product: one, line: opts.line || opts.inforceLine || "", holdingsLayouts: opts.holdingsLayouts, newBusiness: !!opts.newBusiness,
    loaderErrors: doc.errors || [], inforce: opts.inforce || null,
    // An asset class's page: the class (its read-backs' words read its
    // holdings file) and the values set on other pages (elsewhere(key)).
    // (A stress's page: the class its section's type reads, asked as
    // each section is drawn: opts.assetClass a function.)
    get assetClass() { return typeof opts.assetClass === "function" ? opts.assetClass() : opts.assetClass || ""; }, elsewhere: opts.elsewhere || null,
    // A page widget drawing a sub-page of its own (a strategy's): the
    // frame's crumb and title again (retitle), the ⋯ menu's items
    // (frameMenu([{label, run}]), null for none).
    retitle: opts.retitle || null, frameMenu: opts.frameMenu || null,
    // A sensitivity's file (SN1a §5): a table changed on its page is the
    // sensitivity's own copy, never the base's file.
    sensitivity: opts.sensitivity ? path : "",
    // An every-product sensitivity's way to a product's page (its
    // read-backs are per product, SN2b §2.2; an every-portfolio stress's
    // per portfolio, perWords).
    perProduct: opts.perProduct || null, perWords: opts.perWords || "",
    // A table page opened on a page of its own (openTablePage).
    tableOnly: !!opts.tableOnly };
  // A product on the no-mortality table says so beside its Mortality
  // heading, for as long as the table is that one.
  // The Mortality heading's label; on a product's page the zero note says
  // it instead (SPEC_E1b).
  // A liability file is drawn by its product's layout, one section at a
  // time (opts.section, opts.sub).
  const form = createForm({
    schema: sch, values, features: kind === "asset_class" || kind === "portfolio_stress" ? [...schema.features, ...(schema.class_features || [])] : schema.features, picks: schema.picks, sections: sectionsShown(sch, schema, opts.only), product, advanced: shell.advanced,
    layout, on: doc.on || [], section: opts.section || "", sub: opts.sub || "", sectionHref: opts.sectionHref, subHref: opts.subHref, tablePageHref: opts.tablePageHref,
    overrides: doc.extends_path || allLines || template ? doc.overrides || [] : null, operators: doc.operators, baseValues: doc.base_values, first: doc.first, sources: doc.sources, docKey: kind + ":" + path,
    // What the base has, for sensitivity mode (SN1a §3, SN2a).
    own: doc.own, ownOn: doc.own_on, baseOn: doc.base_on, results: doc.result, byClass: doc.by_class,
    // An operator applies only to a value the base sets (P8): not a
    // liability file's (its blank runs as its default).
    opNeedsBase: kind !== "liability",
    allLines: allLines || template, template,
    errors, ctx, onDirty: () => { !readOnly && shell.setDirty(true); if (opts.onChange) opts.onChange(); }, onRedraw: () => drawRail(), onWarnings: () => drawRail(),
    match: search.match(sch.fields), matchFeature: search.matchFeature, highlight: search.highlight,
    sectionExtra: (sec) => (opts.sectionExtra ? opts.sectionExtra(sec) : null),
    sectionBody: opts.sectionBody, fieldExtra: opts.fieldExtra, leadSections: opts.leadSections, footSections: opts.footSections,
    ownsSection: opts.ownsSection, sectionFoot: opts.sectionFoot,
  });

  const formBox = h("div");
  const previewBox = h("div", { class: "hidden" });
  const head = [];
  // A sensitivity's page on the product page's frame (sensproduct.js,
  // SN2b §3): none of the banners explaining a file; the page's one note
  // is its own.
  const sensPage = !!(opts.sensitivity && opts.frame);
  const baseHref = doc.extends_path && "#/doc/" + kind + "/" + encodeURIComponent(doc.extends_path) + (doc.base_template ? "?template=1" : product ? "?product=" + product : "");
  if (doc.extends_path && opts.line) {
    // A product's file: Open goes to the first line on the base, else the
    // base itself.
    head.push(h("div", { class: "banner info", id: "based-on" }, h("strong", { text: `Based on ${basename(doc.extends_path)}. ` }),
      "Every value not marked comes from it (each value's tooltip names its file); the marked ones are this file's own. ",
      h("a", { href: doc.base_line ? "#/product/" + encodeURIComponent(doc.base_line) : baseHref, title: doc.base_line ? "The product " + doc.base_line : doc.extends_path }, "Open")));
  } else if (doc.extends_path && !sensPage) {
    head.push(h("div", { class: "banner info" }, h("strong", { text: "This file changes another. " }),
      `Every value not marked comes from ${basename(doc.extends_path)}; the marked ones are this file's own. `,
      h("a", { href: baseHref }, "Open the base")));
  }
  if (template) {
    head.push(h("div", { class: "banner info", id: "template" }, h("strong", { text: "A shared template. " }),
      "A product based on it inherits every value set here, unless it sets its own. It sets only values every product takes; a value not set reads \"each product's own\"."));
  }
  // The others reading this file (opts.self, the page's own name, left
  // out: an asset class sharing its file).
  const users = (doc.extended_by || []).filter((n) => n !== opts.self);
  if (users.length) {
    head.push(h("div", { class: "banner info", id: "extended-by" }, `Changes here also apply to ${andList(users)}.`));
  }
  if (allLines && !sensPage) {
    head.push(h("div", { class: "banner info" }, h("strong", { text: "Changes every product. " }),
      "A product that does not take a value is left alone. A value set here replaces each product's own; a number set to × or + scales or adds to each product's own instead (a product's own override in the same sensitivity still wins). ",
      h("a", { href: "#/help/operators", text: "Replace, scale or add to the base" })));
  }
  if (!doc.exists && !sensPage) head.push(h("div", { class: "banner info", text: "A new file: Save writes it." }));
  if (doc.format_version && doc.format_version < (doc.current_version || schema.format_version) && doc.exists) {
    const older = `This file is in an older format (version ${doc.format_version}); saving writes it in the current one.`;
    // A product's file based on another: the Based on box is the page's
    // one note, and says this too.
    const based = head.find((x) => x.id === "based-on");
    if (based) based.insertBefore(h("span", { "data-older-format": "", text: older + " " }), based.querySelector("a"));
    else head.push(h("div", { class: "banner warn", text: older }));
  }
  if (finish && opts.finishPanel) opts.finishPanel(doc.messages || doc.errors || []);
  // (A table page opened on a page of its own, openTablePage: only what
  // concerns the table, said by the table page; not the file's other
  // errors, whose page is the file's.)
  else if (doc.errors && doc.errors.length && !opts.tableOnly) showErrors(doc.messages || doc.errors, sch.fields, one, finish ? "To finish this product:" : undefined, finish);

  // railCount is a section's count on the rail: the page's, and the
  // warnings its blocks count (a charge above its maximum).
  const railCount = (s) => {
    const own = opts.railCount ? opts.railCount(s) : null;
    const w = form.warningCount(s);
    const warned = w ? `${w} ${w === 1 ? "warning" : "warnings"}` : "";
    return own != null && warned ? own + " · " + warned : warned || own;
  };
  const drawRail = () => {
    shell.rail({
      keepSearch: true, query: search.query, top: opts.railTop, product: opts.railProduct,
      sections: opts.rail ? opts.rail() : form.visibleSections().map((s) => ({ id: "section-" + s.replace(/\W+/g, "-"), label: s, count: search.query ? form.matchCount(s) : railCount(s), warn: !search.query && form.warningCount(s) > 0, dim: search.query && !form.matchCount(s) })),
      onSearch: (q) => {
        search.set(q);
        form.set({ match: search.match(sch.fields), matchFeature: search.matchFeature, highlight: search.highlight });
        if (opts.onSearched) opts.onSearched(); // the page's title says it is showing results
        // Enter opens the first result's section.
        // (clearSearch, below, ends the search once a result is followed.)
      },
      onEnter: () => { const a = document.querySelector(".search-section h2 a"); if (a) a.click(); },
    });
  };

  // A request carries what the file sets: an override's base and keys, or
  // an all-lines file's keys.
  const own = (req) => {
    if (doc.extends_path) { req.extends = doc.extends_path; req.overrides = form.overrides(); req.operators = form.operators(); }
    if (allLines) { req.all_lines = true; req.overrides = form.overrides(); req.operators = form.operators(); }
    // The keys set to none on purpose (Default in a sensitivity, SN1a §1.1).
    if (opts.sensitivity && form.blanked().length) req.blanked = form.blanked();
    if (template) { req.template = true; req.overrides = form.overrides(); }
    return req;
  };

  let left = false;
  function save(rewrite, explicit = false) {
    return shell.queueSave(() => write(rewrite, explicit)).catch((err) => {
      if (err instanceof ApiError) return false; // api.js already showed the failure
      throw err;
    });
  }

  async function write(rewrite, explicit) {
    if (left) return false;
    if (!shell.canSave()) return false;
    // A holdings-only draft belongs to its format file. A programmatic
    // assumptions save leaves it pending for the explicit Save button.
    if (explicit && opts.saveDraft && opts.hasDrafts()) {
      if (!(await opts.saveDraft())) return false;
      if (!shell.dirty) { shell.changed(); return true; }
    }
    if (opts.check && opts.check() === false) return false;
    if (template && doc.extended_by && doc.extended_by.length && !(await confirmUsers(doc.extended_by))) return false;
    if (!(await form.beforeSave())) return false;
    // The table hook can itself set a form value. From here on a new
    // edit belongs to a later save, including edits during other checks.
    const generation = shell.editGeneration;
    const stale = () => left || generation !== shell.editGeneration || !shell.canSave();
    if (explicit && opts.beforeSave && (await opts.beforeSave()) === false) return false;
    if (stale()) return false;
    const req = own({ kind, path, product: one, values: form.values(), rewrite: !!rewrite });
    if (kind === "liability") req.on = form.featuresOn();
    if (kind === "liability" && ctx.line) req.line = ctx.line; // a value per policy a record can refuse is checked on its records
    const submitted = opts.onPersisted && structuredClone(req.values);
    const r = await api.saveDoc(req);
    if (r.saved && opts.onPersisted) opts.onPersisted(submitted);
    // A redraw (including a refusal's field errors) would replace a
    // newer draft. A stale result must not authorize navigation either.
    if (stale()) {
      if (r.saved) shell.changed();
      return false;
    }
    shell.clearBanners();
    ctx.loaderErrors = r.errors || [];
    if (!r.saved && r.refused) { errors = refusedNotes(r.messages || r.errors, sch.fields, one); form.set({ errors, quiet: errors }); return false; }
    if (!r.saved) { errors = showErrors(r.messages || r.errors, sch.fields, one, "Not saved:"); form.set({ errors: errors || {} }); return false; }
    // A follow-up attachment is part of this write. Do not clear
    // dirty or report success until it is confirmed.
    if (r.ok && opts.attach) {
      let attached = false;
      try {
        attached = await opts.attach();
      } finally {
        if (!attached) shell.setDirty(true);
      }
      if (!attached) return false;
    }
    if (stale()) return false;
    if (!opts.hasDrafts?.()) shell.setDirty(false);
    shell.changed();
    if (opts.afterWrite) await opts.afterWrite(r);
    if (stale()) return false;
    if (!r.ok && finish && opts.finishPanel) {
      opts.finishPanel(r.messages || r.errors || []);
      errors = errorKeys(r.messages || r.errors, sch.fields, one);
      form.set({ errors });
      toast("Saved");
      return true;
    }
    if (!r.ok && opts.tableOnly) { toast("Saved"); return true; }
    if (!r.ok) { errors = showErrors(r.messages || r.errors, sch.fields, one, finish ? "Saved. To finish this product:" : "Saved, but the file does not load:", finish); form.set({ errors: errors || {} }); return true; }
    if (finish && opts.finishPanel) opts.finishPanel([]);
    form.set({ errors: {} });
    doc.exists = true;
    // A file several products share (by name, or through a link) is saved
    // as that one file: the toast names the others it changes for.
    const others = (r.shared_with || []).filter((n) => n !== opts.line);
    toast((r.mode === "patched" ? "Saved: the changed values only" : "Saved") + (others.length ? ". Also used by " + others.join(", ") + "." : ""));
    if (opts.afterSave) await opts.afterSave(r);
    return !stale();
  }

  async function preview() {
    const r = await api.previewDoc(own({ kind, path, product: one, values: form.values(), ...(kind === "liability" ? { on: form.featuresOn() } : {}) }));
    fill(previewBox, h("div", { class: "card" }, h("header", { class: "row" }, h("h2", { class: "grow", text: "The file as it would be saved" }), button("Refresh", preview, "small")),
      r.errors && r.errors.length ? h("div", { class: "banner bad" }, r.errors.join("\n")) : h("pre", { class: "preview", text: r.yaml })));
  }

  // Keep the read, dialog and write together. A structured write queued
  // behind a successful text edit would use the old form until the reload.
  function editAsText() {
    return shell.queueSave(async () => {
      if (left) return;
      if (shell.dirty) {
        toast("Save or discard your changes before editing the file as text.");
        return;
      }
      main.inert = true;
      try {
        await writeText();
      } finally {
        main.inert = false;
      }
    });
  }

  async function writeText() {
    const res = await editText(path, kind === "liability" ? "assumptions" : kind);
    if (!res || left) return;
    left = true;
    if (!res.ok) shell.banner("bad", "Saved, but the file does not load:", res.errors);
    else toast("Saved");
    shell.setDirty(false);
    shell.changed();
    route();
  }

  const saveAs = () => shell.queueSave(writeCopy);
  async function writeCopy() {
    const target = await pickFile({ start: path, mode: "dir", title: "Folder for the copy" });
    if (!target) return;
    const name = await askText({ title: "Save as", label: "File name", initial: basename(path).replace(/\.yaml$/, "_copy.yaml") });
    if (!name || left || !shell.canSave()) return;
    if (!(await prepareTableCopy()) || left) return;
    const req = own({ kind, path: target + "/" + name, product: one, values: form.values(), rewrite: true, new: true });
    const r = await api.saveDoc(req);
    shell.clearBanners();
    // A copy that would not load is not written: the loader's errors, no toast.
    if (!r.saved) showErrors(r.messages || r.errors, sch.fields, one, "Not saved as " + name + ":");
    else if (!r.ok) showErrors(r.messages || r.errors, sch.fields, one, "Saved as " + name + ", but the file does not load:");
    else toast("Saved as " + name);
  }

  const route = () => window.dispatchEvent(new HashChangeEvent("hashchange"));

  const advancedTools = () => [...(opts.actions && !readOnly ? opts.actions() : []), ...(shell.advanced && !readOnly ? [
    button("YAML preview", () => { previewBox.classList.toggle("hidden"); if (!previewBox.classList.contains("hidden")) preview(); }, "small"),
    allLines ? null : button("Edit as text", editAsText, "small"), button("Save as…", saveAs, "small")].filter(Boolean) : [])];

  const draw = () => {
    shell.setActions(advancedTools());
    form.set({ advanced: shell.advanced });
  };
  const off = shell.onAdvanced(draw);

  shell.setCrumbs(opts.crumbs || [{ label: sch.label || opts.kind }], basename(path));
  shell.offerAdvanced();
  if (!readOnly) shell.setSave(() => save(false, true), "Save and check", opts.name || basename(path));
  // Done: saves when there are changes, then goes back (it stays while the
  // save fails).
  if (!readOnly && opts.back && !opts.frame) shell.setDone(async () => { if (shell.dirty && !(await save(false, true))) return; location.hash = opts.back.href; });
  shell.setActions(advancedTools());
  const back = opts.back && !opts.frame ? h("a", { class: "back", href: opts.back.href, text: "← " + opts.back.label }) : null;
  const formPart = readOnly ? h("fieldset", { class: "readonly", disabled: true }, formBox) : formBox;
  if (opts.formHost) opts.formHost.append(formPart);
  const top = opts.top ? opts.top(form) : null;
  // A framed page (the product page): the frame's crumb and title, its
  // notes above the body, Reset to Base and Save in its footer.
  let frame = null;
  if (opts.frame) {
    frame = shell.frame(opts.frame);
    if (doc.extends_path && !readOnly) {
      frame.foot.querySelector("#btnSave").before(button("Reset to Base", () => {
        const n = form.resetSection();
        toast(n ? `Reset to Base · ${n} ${n === 1 ? "input" : "inputs"}` : "Nothing here differs from the base");
      }, "", { id: "reset-base" }));
    }
    fill(frame.body, ...head, opts.above || null, opts.formHost ? null : formPart, opts.below || null, previewBox);
    if (top) frame.notes.append(top);
    fill(main, frame.el);
  } else fill(main, back, ...head, opts.above || null, opts.formHost ? null : top, opts.formHost ? null : formPart, opts.below || null, previewBox);
  form.mount(formBox);
  drawRail();
  // clearSearch ends the rail search (a result was followed): the box
  // empties and the form shows its section's page, not the matches.
  const clearSearch = () => {
    if (!search.query) return;
    search.set("");
    const box = document.getElementById("search");
    if (box) box.value = "";
    form.set({ match: null, matchFeature: search.matchFeature, highlight: search.highlight });
  };
  return { form, save, drawRail, clearSearch, schema, frame, search, leave: () => { left = true; off(); } };
}

// openTablePage opens the table page (tablepage.js, TB2b) of a field on a
// page with no layout of its own (the strategy page; VP1b): the document through a layout of one section, drawn at the
// field's table:<key> sub-page, so it is the page every field on Table
// reaches, saved by the page's Save. o: {kind, path, key, href(sub) the
// owning page's route to a table page of its, name, crumbs before the
// table's, back {href, label}, rail() the rail's sections, sensitivity (a
// sensitivity's file: a table the base reads is shown read only)}.
export async function openTablePage(o) {
  const schema = await api.schema();
  const f = ((schema.kinds[o.kind] || {}).fields || []).find((x) => x.key === o.key);
  // o.title: the owning page's own label for the field (a valuation's
  // row, VP2c); o.railProduct: the rail's head; o.above: an element above
  // the table (a valuation's unvetted note);
  // o.readOnly: shown, never saved (a shipped table's page).
  const title = o.title || (f ? f.label || f.name : "Table");
  return openDocument({ kind: o.kind, path: o.path, name: o.name, sensitivity: !!o.sensitivity, tableOnly: true,
    layout: { sections: [{ id: "table", title, blocks: [] }] }, section: "table", sub: "table:" + o.key,
    subHref: (_sec, sub) => o.href(sub), tablePageHref: (key) => o.href("table:" + key),
    readOnly: !!o.readOnly, frame: { crumbs: [...(o.crumbs || []), { label: title }], title, back: o.back }, rail: o.rail, railProduct: o.railProduct, above: o.above || null });
}

// templateSchema is the liability schema as a template's form draws it:
// the fields every product takes (doc.template_keys) and any other the file
// sets, none with × or + (a template has no base to scale).
function templateSchema(sch, doc) {
  const keys = new Set([...(doc.template_keys || []), ...(doc.overrides || [])]);
  return { ...sch, fields: sch.fields.filter((f) => keys.has(f.key)).map((f) => ({ ...f, operator: false })) };
}

// groupedSchema is a liability schema with each field's section the
// section its product's layout places it in, for the rail search to match
// a section's name.
function groupedSchema(sch, layout, picks) {
  if (!layout) return sch;
  const group = {};
  walk(layout, (it, _c, g) => {
    if (it.key && !group[it.key]) group[it.key] = g.title;
    if (it.kind === "picks") for (const p of picks || []) if (p.list === it.list) for (const k of p.keys || []) group[k] ||= g.title;
  });
  return { ...sch, fields: sch.fields.map((f) => (group[f.key] ? { ...f, section: group[f.key] } : f)) };
}

// confirmUsers asks before a template's save changes the products based
// on it.
function confirmUsers(users) {
  const n = users.length;
  return modal({ title: "Save the template?", body: h("p", { id: "template-users", text: `This changes ${n} ${n === 1 ? "product" : "products"}: ${andList(users)}.` }),
    actions: [{ label: "Cancel" }, { label: "Save", primary: true, value: true }] });
}

// sectionsShown are the sections a document's form draws: the kind's own
// (else the liability list), only those named in only when it is given.
function sectionsShown(sch, schema, only) {
  const all = sch.sections || schema.sections;
  return only ? all.filter((s) => only.includes(s)) : all;
}

// #/doc/<kind>/<path>?product=&s=: any document, editable; s, an element
// to land on (the shell scrolls to it).
pages.register("doc", async ({ args }) => {
  const [kind, path] = args;
  const q = new URLSearchParams(location.hash.split("?")[1] || "");
  // A product's treaties, opened from its page: back to it (product.js).
  if (kind === "reinsurance" && q.get("line")) return (await import("./product.js")).openTreaties(path, q.get("line"), q.get("new") === "1");
  // The run's financials: every key is on Projections › Settings, so the
  // file opens whole, with the way back there. Another financials file (a
  // sensitivity's) shows whole too.
  // A shared template, from Products and assumptions: back to it.
  if (kind === "liability" && q.get("template") === "1") {
    return openDocument({ kind, path, template: true, name: basename(path), crumbs: [{ label: "Shared templates" }],
      back: { href: "#/liabilities/products", label: "Products and assumptions" } });
  }
  if (kind === "financials" && (await runFinancials()) === cleanPath(path)) {
    return openDocument({ kind, path, crumbs: [{ label: "Financial statements" }], back: { href: "#/projection?s=basis-card", label: "Projection" } });
  }
  // An asset class's assumptions file (AC1), until its class pages
  // (AC2a): its holding rules read as holdings' rules, with no file's
  // values to show.
  if (kind === "asset_class") {
    const schema = await api.schema();
    const dims = {};
    for (const d of schema.holding_rule_dims || []) dims[d] = { count: 2, values: [], many: true };
    return openDocument({ kind, path, name: basename(path), crumbs: [{ label: basename(path) }], holdingsLayouts: [],
      summary: { dims, attr_names: [], unmapped: [], no_file: true } });
  }
  // A field's table page of its own (a spread table's, VP1b):
  // #/doc/<kind>/<path>/table:<key>, back to the file.
  const href = (sub) => "#/doc/" + kind + "/" + encodeURIComponent(path) + (sub ? "/" + sub : "");
  if (args[2] && TABLE_SUB.test(args[2])) {
    return openTablePage({ kind, path, key: args[2].slice(6), href, name: basename(path),
      crumbs: [{ label: basename(path), href: href() }], back: { href: href(), label: "‹ Back to " + basename(path) } });
  }
  // The crumb is the document's own label ("Liability assumptions"), never
  // its kind's key (12-09 #13).
  return openDocument({ kind, path, product: q.get("product") || "", tablePageHref: (key) => href("table:" + key) });
});

// runFinancials is the run's financials file (absolute), or "".
async function runFinancials() {
  const st = await api.state();
  const run = await api.doc("run", st.run_file, "", true).catch(() => null);
  const fin = run && run.values.financials;
  return fin && fin !== "none" ? cleanPath(resolvePath(dirname(st.run_file), fin)) : "";
}

// andList writes names as "A", "A and B", "A, B and C".
const andList = (xs) => (xs.length < 2 ? xs.join("") : xs.slice(0, -1).join(", ") + " and " + xs[xs.length - 1]);

// cleanPath drops a path's . and .. parts.
const cleanPath = (p) => p.split("/").reduce((out, part) => (part === ".." && out.length > 1 ? out.slice(0, -1) : part === "." ? out : [...out, part]), []).join("/");

// #/schema-preview/<kind>/<path>: a document shown read-only through the
// form, for development.
pages.register("schema-preview", async ({ args }) => {
  const [kind, path] = args;
  return openDocument({ kind, path, readOnly: true, crumbs: [{ label: "Schema preview" }, { label: kind }] });
});
