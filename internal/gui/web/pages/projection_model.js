// pages/projection_model.js: the current projection as its page
// (projection.js) sees it: the run file and the model (the projection file
// holding the lines), the projection's own dates (in its own projection
// file, never the model's: saved with that file's document, the file
// written first through /api/projections' own action when it has none),
// and its scenario sets (a projection in projections/ may pick its own in
// that file, written through /api/projections; a change to the model's
// scenario sets that other projections use is confirmed first, naming
// them); touch and save, the lines
// included in the run and those left out until their assumptions load
// (incomplete), the record counts, the run size and the per-viewer "Run
// sensitivities" switch. Each page reads its own on render and saves its
// own changes.

import { saveTransaction } from "../save_transaction.js";
import { documentStep } from "../save_document.js";
import { api } from "../api.js";
import { h, modal, toast, basename, dirname, resolvePath } from "../ui.js";
import { shell } from "../shell.js";
import { menus } from "../menus.js";
import { model, lineIncomplete, lineMode } from "../model.js";

// DATE_KEYS are a projection's dates: its own, in its own projection file
// (projection.DateKeys).
export const DATE_KEYS = ["valuation_date", "horizon_years", "time_step", "cash_flow_timing"];

// NO_LINES in a run file's lines: names no line (runner.NoLines): lines:
// [none] runs no products, where lines: [] runs every one.
export const NO_LINES = "none";

// runFields(schema, item, advanced) are the run-file keys a Projections
// page draws (the menus' registry, menus.shows: each on exactly one,
// TestShowsCoverEveryField), those under Advanced or the others. The
// projection page holds which files the run reads, Run how the run is
// carried out.
export const runFields = (schema, item, adv) => {
  const sec = Object.fromEntries(schema.kinds.run.fields.map((f) => [f.key, f.section]));
  return menus.shows(item, "run").keys.filter((k) => (sec[k] === "Advanced") === adv);
};

// cleanPath drops a path's "." and "dir/.." parts.
export const cleanPath = (p) => {
  const out = [];
  for (const part of String(p).split("/")) {
    if (part === ".") continue;
    if (part === ".." && out.length && out[out.length - 1] !== ".." && out[out.length - 1] !== "") out.pop();
    else out.push(part);
  }
  return out.join("/");
};

// setName is a scenario set's name as the server gives it (setName,
// projections.go): the layout file's name without .yaml and the _interest
// or _index the generators add.
export const setName = (path) => {
  if (!path) return "";
  const n = basename(path).replace(/\.yaml$/, "");
  const t = n.replace(/_(interest|index)$/, "");
  return t || n;
};

// scenarioCount is how many scenarios a run list ("1-50", "1,3,5", "all")
// selects of a set of total (null when the total is not known, or the
// list does not read).
export const scenarioCount = (spec, total) => {
  const text = String(spec ?? "").trim().toLowerCase();
  if (text === "all") return total ?? null;
  const got = new Set();
  for (const part of text.split(",").map((x) => x.trim()).filter(Boolean)) {
    const r = /^(\d+)(?:\s*-\s*(\d+))?$/.exec(part);
    if (!r) return null;
    const lo = Number(r[1]), hi = Number(r[2] ?? r[1]);
    for (let n = lo; n <= hi && got.size <= 1e6; n++) if (total == null || n <= total) got.add(n);
  }
  return got.size || null;
};

// bigNumber: "61.7 million", "1.2 billion", "20,550".
const bigNumber = (n) => (n >= 1e9 ? `${(n / 1e9).toFixed(1)} billion` : n >= 1e6 ? `${(n / 1e6).toFixed(1)} million` : Math.round(n).toLocaleString());

// duration: minutes under an hour, quarter hours above ("About 12
// minutes", "About 1 hour 15 minutes", "About 4 hours").
const duration = (sec) => {
  if (sec < 3600) {
    const m = Math.max(1, Math.round(sec / 60));
    return `${m} minute${m === 1 ? "" : "s"}`;
  }
  const q = Math.round(sec / 900);
  const hours = Math.floor(q / 4), mins = (q % 4) * 15;
  return `${hours} hour${hours === 1 ? "" : "s"}` + (mins ? ` ${mins} minutes` : "");
};

const skipKey =(run) => "actuarigo.skipSens." + run;
export const getSkip = (run) => { try { return localStorage.getItem(skipKey(run)) === "1"; } catch (e) { return false; } };
export const setSkip = (run, on) => { try { localStorage.setItem(skipKey(run), on ? "1" : "0"); } catch (e) { /* not kept */ } };

// projectionModel reads the run file and its projection. onChange is
// called when what the estimate counts changes (a line ticked, a line found
// incomplete, the record counts read).
export async function projectionModel() {
  const m = await model();
  const schema = m.schema;
  const runPath = m.st.run_file;
  const [runDoc, list] = await Promise.all([api.doc("run", runPath), api.projections()]);
  const rv = runDoc.values, pv = m.proj.values;
  const cur = list.projections.find((p) => p.current) || null;
  const runDir = dirname(runPath);
  // A projection in projections/ changes the model's dates and scenario
  // sets in a file of its own; the run file beside the model edits the
  // model.
  const overriding = !!cur && cur.editable && !cur.warning;
  const own = {};
  // The scenario sets a projection may pick for itself (the override
  // action's keys).
  const ownKeys = ["scenarios.interest", "scenarios.index"];
  // Its dates: those its own projection file sets (DATE_KEYS), never
  // another file's.
  const dates = {};
  const hasOwnFile = !!cur && cur.projection_file !== m.st.projection;
  if (hasOwnFile) {
    const od = await api.doc("projection", cur.projection_file, "", true).catch(() => null);
    if (od) {
      for (const k of ownKeys) if (od.values[k] !== undefined && od.values[k] !== null) own[k] = od.values[k];
      for (const k of DATE_KEYS) if (od.values[k] !== undefined && od.values[k] !== null) dates[k] = od.values[k];
    }
  } else if (cur) {
    // A projection whose run file names the model's file directly reads
    // that file's dates as its own (the file it names).
    for (const k of DATE_KEYS) if (pv[k] !== undefined && pv[k] !== null) dates[k] = pv[k];
  }
  // The scenario sets as paths are compared: the model's are relative to
  // it, this projection's own to its own file.
  const ownDir = cur && cur.projection_file !== m.st.projection ? dirname(cur.projection_file) : runDir;
  const absIn = (dir, v) => (v ? cleanPath(resolvePath(dir, v)) : "");
  const changedModelSets = new Set();
  const runF = Object.fromEntries(schema.kinds.run.fields.map((f) => [f.key, f]));
  const projF = Object.fromEntries(schema.kinds.projection.fields.map((f) => [f.key, f]));
  const lines = pv.lines_of_business || [];
  const dirty = new Map();
  let retry, plannedAt, notice, refreshRun = false;
  let skipSens = getSkip(runPath);

  // An override can create a projection file and repoint the run.
  // Keep that link even if a later dates write fails.
  async function readRunLink() {
    const rd = await api.doc("run", runPath).catch(() => null);
    if (!rd?.values?.projection) return false;
    rv.projection = rd.values.projection;
    refreshRun = false;
    return true;
  }

  function ownStep(action, done) {
    const set = Object.fromEntries(ownKeys.filter(k => k in own).map(k => [k, pm.pathOf(k)]));
    const unset = ownKeys.filter(k => !(k in own));
    const row = list => list.projections.find(p => p.run_file === runPath);
    const state = p => JSON.stringify([p.projection_file, p.own_keys, p.interest_file, p.index_file]);
    const before = state(cur);
    let now;
    return {
      label: action === "own" ? "Projection file" : "Scenario settings",
      async write() {
        // An earlier override in this plan may already have created it.
        if (action === "own" && cur.projection_file !== m.st.projection) {
          now = cur;
          return { saved: true, ok: true };
        }
        const list = await api.changeProjections({ action, run_file: runPath, set, unset });
        now = row(list);
        if (now) return { saved: true, ok: !list.errors?.length, errors: list.errors || [] };
      },
      async reread() {
        now = row(await api.projections(true));
        if (!now || now.warning) return "conflict";
        let applied = now.projection_file === cur.own_file;
        if (action === "override") {
          // own_keys lists top-level blocks. Read the individual set
          // paths from the file to distinguish inheritance from a copy.
          const path = now.projection_file;
          const doc = await api.doc("projection", path, "", true);
          if (!doc.exists || !doc.values) return "conflict";
          applied = ownKeys.every(k => {
            const value = path === m.st.projection ? "" : absIn(dirname(path), doc.values[k]);
            return value === (set[k] || "");
          });
        }
        return applied ? "applied" : state(now) === before ? "unchanged" : "conflict";
      },
      done(receipt) {
        if (receipt?.ok === false) shell.fileBanner("projection", now.projection_file, "Scenario settings saved, but the file does not load:", receipt.errors);
        Object.assign(cur, now);
        refreshRun = true;
        done?.();
      },
    };
  }

  function planSave(statements, generation) {
    const steps = statements ? [statements] : [];
    const current = () => generation === shell.editGeneration;
    const clear = key => () => {
      if (dirty.get(key) <= generation) {
        dirty.delete(key);
        if (key === "proj") changedModelSets.clear();
      }
    };
    if (dirty.has("proj")) {
      const step = documentStep("Model", { kind: "projection", path: m.st.projection, values: structuredClone(pv) }, clear("proj"));
      const why = pm.sharingWarning([...changedModelSets]);
      if (why) step.approve = () => modal({ title: "Change the model's scenario sets?", body: h("p", { id: "sharing-warning", text: why }),
        actions: [{ label: "Cancel" }, { label: "Change them", primary: true, value: true }] });
      steps.push(step);
    }
    if (dirty.has("run")) steps.push(documentStep("Run", {
      kind: "run", path: runPath, values: structuredClone(rv),
    }, clear("run")));
    if (dirty.has("own")) steps.push(ownStep("override", clear("own")));
    if (dirty.has("dates") && cur) {
      if (cur.projection_file === m.st.projection) {
        steps.push(ownStep("own"));
      }
      const edits = Object.fromEntries(DATE_KEYS.map(k => [k, dates[k] ?? null]));
      steps.push(documentStep("Dates", async () => {
        const path = cur.projection_file;
        const doc = await api.doc("projection", path, "", true);
        if (!doc.exists || !doc.values || path === m.st.projection) throw new Error("Cannot read the projection's own file.");
        return { kind: "projection", path, values: { ...doc.values, ...edits } };
      }, clear("dates")));
    }
    return saveTransaction(steps, current);
  }

  const pm = {
    m, schema, runPath, runDir, rv, pv, runF, projF, lines, cur, projections: list.projections, overriding, own,
    readOnly: !!(cur && cur.warning),
    lineItem: Object.fromEntries((projF.lines_of_business.item || []).map((f) => [f.key, f])),
    ctxRun: { dir: runDir, choices: schema.scenario_choices },
    ctxProj: { dir: m.dir, choices: schema.scenario_choices },
    onChange: () => {},
    touch(which) {
      shell.setDirty(true);
      dirty.set(which, shell.editGeneration);
    },
    // valueOf is a model key's value in this projection: its own, else
    // the model's.
    valueOf: (key) => (key in own ? own[key] : pv[key]),
    // dateOf is one of this projection's dates (DATE_KEYS), undefined
    // when blank; setDate changes it (null: blank).
    dateOf: (key) => dates[key],
    setDate(key, v) {
      if (v === null || v === undefined || v === "") delete dates[key];
      else dates[key] = v;
      pm.touch("dates");
    },
    // pathOf is a scenario set's file in this projection, absolute ("" for
    // none).
    pathOf: (key) => (key in own ? absIn(ownDir, own[key]) : absIn(m.dir, pv[key])),
    modelPathOf: (key) => absIn(m.dir, pv[key]),
    // setOwn changes a model key for this projection: its own value when
    // it overrides (none when it equals the model's), else the model's. A
    // scenario set is an absolute path.
    setOwn(key, v) {
      const isSet = key.startsWith("scenarios.");
      if (!overriding) {
        if (isSet) changedModelSets.add(key);
        pv[key] = v;
        pm.touch("proj");
        return;
      }
      const same = isSet ? absIn(ownDir, v) === absIn(m.dir, pv[key]) : String(v ?? "") === String(pv[key] ?? "");
      if (v === null || v === undefined || same) delete own[key];
      else own[key] = v;
      pm.touch("own");
    },
    revertOwn(key) { delete own[key]; pm.touch("own"); },
    // changedSets are the model's scenario set keys changed, not saved.
    changedSets: () => [...changedModelSets],
    // inheriting are the other projections that read the model's scenario
    // sets (none of their own), when keys changes.
    inheriting: (keys) => keys.length ? list.projections.filter((p) => !p.current && !p.warning && !p.own_scenarios).map((p) => p.name) : [],
    // sharedWith are the other projections reading the same scenario sets.
    sharedWith: () => (cur && list.shared_with && list.shared_with[cur.run_file]) || [],
    // sharingWarning: "Changing this changes 2 other projections that use
    // the model's scenarios: plan, sba_q4." ("" when none would change).
    sharingWarning(keys) {
      const names = pm.inheriting(keys);
      return names.length ? `Changing this changes ${names.length} other projection${names.length === 1 ? "" : "s"} that use${names.length === 1 ? "s" : ""} the model's scenarios: ${names.join(", ")}.` : "";
    },
    async save(statementStep) {
      // A changed draft needs a new confirmation. First resolve any lost
      // response from the old plan, without sending its remaining writes.
      const generation = shell.editGeneration;
      if (retry && plannedAt !== generation) {
        const old = await retry();
        if (old.status === "unknown") return false;
        retry = null;
      }
      if (refreshRun && !(await readRunLink())) return false;
      if (generation !== shell.editGeneration) return false;
      if (!retry) {
        plannedAt = generation;
        retry = planSave(statementStep?.(), generation);
      }
      const result = await retry();
      notice?.remove();
      if (result.status === "canceled") {
        retry = null;
        toast(result.message);
        return false;
      }
      if (result.pending.length) {
        if (result.status !== "edited") notice = shell.banner("bad", result.message);
        return false;
      }
      retry = null;
      pm.diagnostics = result.status === "diagnostics";
      if (refreshRun && !(await readRunLink())) return false;
      if (generation !== shell.editGeneration) return false;
      if (dirty.has("skip")) setSkip(runPath, skipSens);
      dirty.clear();
      shell.setDirty(false);
      shell.changed();
      return true;
    },

    // ---- the lines ------------------------------------------------------
    // A line whose assumptions do not load yet (a product not finished) is
    // listed, unticked, with the reason; Run and Check leave it out.
    incomplete: {},
    // incompleteLink: where an incomplete line's first reason is set
    // ({ref, href}, model.js msgLink), when it names an input with a page.
    incompleteLink: {},
    counts: {},
    // scopeLines are the lines an entity or block picked on the Runs
    // menu resolves to (the server's, ST3b), null under Everything and
    // Custom, where the run file's lines: say.
    scopeLines: null,
    listed: (name) => (pm.scopeLines ? pm.scopeLines.includes(name) : !(rv.lines && rv.lines.length) || rv.lines.includes(name)),
    included: (name) => pm.listed(name) && !pm.incomplete[name],
    setIncluded(name, on) { pm.setNames({ [name]: on }); },
    // setNames ticks ({name: true}) and unticks lines at once, writing the
    // run file's lines: (linesOf).
    setNames(set) {
      let cur = rv.lines && rv.lines.length ? [...rv.lines] : lines.map((l) => l.name);
      for (const [name, on] of Object.entries(set)) cur = on ? [...new Set([...cur, name])] : cur.filter((n) => n !== name);
      rv.lines = pm.linesOf(cur);
      pm.touch("run");
      pm.onChange();
    },
    // linesOf is the run file's lines: for the lines ticked: in model
    // order, [] when every line is ticked, [none] when none is (Custom
    // with nothing ticked never reads as everything).
    linesOf(ticked) {
      const names = lines.map((l) => l.name).filter((n) => ticked.includes(n));
      return names.length === lines.length ? [] : names.length ? names : [NO_LINES];
    },
    // ---- new sales ----------------------------------------------------
    // A product with linked new-sales lines (new_sales_of) is one row: its
    // in-force, its new sales, or both (mode). products are the rows: the
    // lines but the linked lines whose parent is in the model.
    linkedOf: (name) => lines.filter((l) => l.new_sales_of === name),
    products: () => lines.filter((l) => !(l.new_sales_of && lines.some((p) => p.name === l.new_sales_of))),
    // mode is "inforce", "sales", "both", or "" when neither runs.
    mode: (name) => lineMode(lines, pm.included, name),
    setMode(name, mode) {
      const set = { [name]: mode === "inforce" || mode === "both" };
      for (const l of pm.linkedOf(name)) set[l.name] = mode === "sales" || mode === "both";
      pm.setNames(set);
    },
    // An entity or block is not rewritten: the run leaves out a product
    // whose files do not load, and says so in its log.
    dropIncomplete: () => pm.scopeLines ? null : lines.filter((l) => pm.incomplete[l.name] && pm.listed(l.name)).forEach((l) => pm.setIncluded(l.name, false)),
    // status(l) reads a line's assumptions once (lineStatus), noting the
    // line incomplete, with the reasons, while they do not load.
    status(l) {
      if (!statuses[l.name]) statuses[l.name] = lineIncomplete(m, l).then(({ status, reasons, link }) => {
        if (reasons.length) {
          pm.incomplete[l.name] = reasons;
          pm.incompleteLink[l.name] = link;
          pm.onChange();
        }
        return status;
      });
      return statuses[l.name];
    },
    statuses: () => Promise.all(lines.map((l) => pm.status(l))),
    // readCounts reads each line's record count, and the fields its
    // product needs that its in-force format does not read (needs: the
    // run cannot start).
    needs: {},
    readCounts: () => Promise.all(lines.map((l) => api.summary({ line: l.name }).then((s) => {
      pm.counts[l.name] = s && s.records ? s.records : 0;
      // ... the index strategies' descriptions with no strategy, the
      // classes a keyed table has no rates for (its class row), the coded
      // fields with codes not matched (codedfields.js) and the list groups'
      // codes with no item (listrow.js).
      pm.needs[l.name] = [...((s && s.needs_missing) || []), ...(s && s.strategies && s.strategies.unmatched ? ["strategies"] : []),
        ...(s && s.class_note ? [s.class_note.field] : []), // classes a keyed table has no rates for (EM_2b)
        ...Object.entries((s && s.codes) || {}).filter(([, c]) => c.unmatched).map(([f]) => f),
        ...Object.entries((s && s.lists) || {}).filter(([, r]) => r.unmatched).map(([f]) => f)];
    }).catch(() => (pm.counts[l.name] = 0))))
      .then(() => pm.onChange()),

    // ---- sensitivities --------------------------------------------------
    skip: () => skipSens,
    setSkip: (on) => { skipSens = on; pm.touch("skip"); pm.onChange(); },
    // sensitivityNames: the names in the run's sensitivities file ([] for
    // none or a file that does not read).
    async sensitivityNames() {
      if (!rv.sensitivities) return [];
      const sd = await api.doc("sensitivities", resolvePath(runDir, rv.sensitivities), "", true).catch(() => null);
      return ((sd && sd.values.sensitivities) || []).map((s) => s.name);
    },

    // The run size's parts: the scenarios the run list selects (null: not
    // known) and the sensitivities that will run; the projection page
    // sets its own, from what it shows unsaved.
    scenariosRun: () => {
      const c = schema.scenario_choices;
      return scenarioCount(runningText(pm), c.interest_file ? c.interest_count : c.index_file ? c.index_count : null);
    },
    sensNames: [],
    sensitivitiesRun: () => (pm.skip() || !rv.sensitivities ? 0 : (rv.sensitivities_run && rv.sensitivities_run.length ? rv.sensitivities_run.filter((n) => pm.sensNames.includes(n)) : pm.sensNames).length),
    // runSize: {text, slow}: "20,550 records × 1,000 scenarios × 3 runs
    // (the base and 2 sensitivities) = 61.7 million policy projections.
    // About 4 hours, at this projection's last run speed." (records: the
    // ticked products'; the time from the last finished run's policy
    // projections a second); slow when that is over an hour.
    runSize() {
      const recs = lines.filter((l) => pm.included(l.name)).reduce((a, l) => a + (pm.counts[l.name] || 0), 0);
      const scen = pm.scenariosRun();
      const sens = pm.sensitivitiesRun();
      const runs = 1 + sens;
      const plural = (n, one, many) => `${n.toLocaleString()} ${n === 1 ? one : many}`;
      const total = scen == null ? null : recs * scen * runs;
      let text = `${plural(recs, "record", "records")} × ${scen == null ? "? scenarios" : plural(scen, "scenario", "scenarios")} × ${plural(runs, "run", "runs")}` +
        (sens ? ` (the base and ${plural(sens, "sensitivity", "sensitivities")})` : " (the base)") +
        (total == null ? "." : ` = ${bigNumber(total)} policy projection${total === 1 ? "" : "s"}.`);
      const lr = cur && cur.last_run;
      const speed = lr && !lr.incomplete && lr.policy_projections && lr.seconds ? lr.policy_projections / lr.seconds : 0;
      let slow = false;
      if (speed && total != null) {
        const sec = total / speed;
        slow = sec > 3600;
        text += ` About ${duration(sec)}, at this projection's last run speed.`;
      } else text += " Time unknown until the first run.";
      return { text, slow };
    },
    estimate: () => pm.runSize().text,

  };
  const statuses = {};
  pm.sensNames = await pm.sensitivityNames();
  return pm;
}

// setText: "bma_sba_2026q3 (9 interest rate scenarios)", the current
// projection's set of a kind as schema.scenario_choices describes it ("" for
// none).
const setText = (c, kind) => {
  const n = Number(c[kind + "_count"] || 0);
  return !c[kind + "_file"] ? "" : kind === "interest" ? `${c.interest_set} (${n.toLocaleString()} interest rate scenario${n === 1 ? "" : "s"})`
    : `${c.index_set} (${n.toLocaleString()} index scenario${n === 1 ? "" : "s"})`;
};

// runningText is the scenarios this projection runs: the run file's list,
// else the model's scenarios.run, else 1.
export const runningText = (pm) => pm.rv.scenarios || pm.schema.scenario_choices.run || "1";

// scenarioNote: "bma_sba_2026q3 (9 interest rate scenarios),
// plan_2026_indices (1 index scenario); running 1-9."
export function scenarioNote(pm) {
  const c = pm.schema.scenario_choices;
  if (c.error) return c.error;
  const sets = [setText(c, "interest"), setText(c, "index")].filter(Boolean);
  return (sets.length ? sets.join(", ") : "No scenario sets") + `; running ${runningText(pm)}.`;
}

// useScenarioSets names scenario sets ({"scenarios.interest": path,
// "scenarios.index": path or null}, absolute) in the current projection as
// its Settings page would: its own on a projection in projections/, else
// the model's (confirmed when others inherit them). The projection's name
// when saved, else null.
export async function useScenarioSets(sets) {
  const pm = await projectionModel();
  if (pm.readOnly) { toast(`${pm.cur.name} is edited as text: ${pm.cur.warning}`, "bad"); return null; }
  for (const [k, v] of Object.entries(sets)) pm.setOwn(k, v || null);
  if (!(await shell.queueSave(() => pm.save()))) return null;
  await api.schema(true);
  return pm.cur ? pm.cur.name : basename(pm.runPath).replace(/\.yaml$/, "");
}
