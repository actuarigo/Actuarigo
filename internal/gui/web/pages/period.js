// Unreachable since VP3c (no app.js import; #/period/ redirects to Home): kept for the series that rebuilds sign-off and the analysis of change on a valuation's page (P1).
// A reporting period displays the immutable snapshot and the engine's graph,
// requirements and results. The existing run panel owns all job polling.
import { api } from "../api.js";
import { pages, shell, runPanel } from "../shell.js";
import { h, fill, button, modal, toast, pickFile, dirname, csvTable, whenText } from "../ui.js";
import { readback, lanes, waterfall, scenarioTable, note } from "../kit.js";

import { aocSections } from "./period_aoc.js";

const enc = encodeURIComponent;
const href = (date, query = "") => "#/period/" + enc(date) + query;
const section = (id, title, ...body) => h("section", { id, class: "card" }, h("h2", { text: title }), body);
const textNotes = (notes) => (notes || []).map((text) => h("p", { class: "kr-note", text }));
// A result's owner in words ("Entity company", "Block deal_7"), and a path
// part's heading: the engine's level and the user's own names only.
const ownerText = (level, member) => member ? (level ? level[0].toUpperCase() + level.slice(1) + " " : "") + member : "";
const partTitle = (name) => name === "path.csv" ? "By year" : name.replace(/\.csv$/, "").replaceAll("_", " ");

pages.register("period", async ({ args }) => {
  const state = await api.state();
  if (!state.reporting_on) { location.hash = "#/home"; return; }
  const date = args[0];
  if (!date) { location.hash = "#/reporting/periods"; return; }
  const query = new URLSearchParams(location.hash.split("?")[1] || "");
  const frame = shell.frame({ title: date, crumbs: [{ label: "Home", href: "#/home" }, { label: date }], back: { label: "Periods", href: "#/reporting/periods" } });
  fill(shell.main(), frame.el);
  const actions = h("span", {class:"row", id:"period-actions"});
  frame.el.querySelector(".top").insertBefore(actions, frame.el.querySelector("#page-more"));
  let facts, graph, results, movements, progressFilter, left = false, reading = false, reread = false, job = await runPanel.status(), drawer, verifyLog = "", verifySeq, dismissedVerifySeq;
  const aocSelection = {}, openRungs = new Set();
  const dismissVerify = () => { dismissedVerifySeq = job?.seq; verifyLog = ""; };
  const protect = (fn) => async () => { try { await fn(); } catch (e) { toast(e.message, "bad"); } };
  const link = (id, label) => h("a", { href: href(date, "?node=" + enc(id)), onclick: (e) => { e.preventDefault(); e.stopPropagation(); protect(() => showNode(id))(); }, text: label });
  const pathTables = (parts) => Object.entries(parts || {}).map(([name, rows]) => h("div", { "data-path": name }, h("h3", { text: partTitle(name) }), csvTable(rows.length && !Array.isArray(rows[0]) ? [["Time", "Value"], ...rows.map((row) => [row.label || (row.month != null ? "Month " + row.month : row.year), row.value])] : rows)));

  const capitalEvidence = (evidence) => evidence ? h("div", {"data-capital-evidence":""},
    h("p", {class:"kr-note",text:"CoC rate: " + evidence.rate + " · ECR at valuation: " + evidence.capital}),
    evidence.payment_months ? csvTable([["Capital month", "Payment month", "Modified capital", "Discount factor", "Charge weight"], ...evidence.payment_months.map((month, i) => [evidence.capital_months?.[i], month, evidence.modified_capital?.[i], evidence.discount_factors?.[i], evidence.charge_weights?.[i]])]) : null) : null;

  async function showNode(id) {
    let meta = graph?.nodes.find((n) => n.id === id);
    let node, written = true;
    try { node = await api.reportingNode(date, id); }
    catch (e) { if (e.status !== 404) throw e; written = false; node = { id, notes: meta?.notes || [], scalars: [] }; }
    meta ||= graph?.nodes.find((n) => n.id === (node.canonical_id || node.id));
    drawer?.remove();
    const close = () => { drawer?.close(); drawer?.remove(); drawer = null; };
    // Plain words only (UI02): the node's title and each value's label come
    // from the plan; its id, alias, key and engine sit in closed details.
    const values = (node.scalars || []).length ? h("table", { class: "kr-table", "data-node-scalars": "" }, h("thead", {}, h("tr", {}, ["Value", "For", "Amount"].map((text) => h("th", { text })))),
      h("tbody", {}, node.scalars.map((s) => h("tr", {}, h("th", { text: s.label || s.name }), h("td", { text: s.owner || "—" }), h("td", { class: "kr-number", text: s.value }))))) : null;
    const scenarios = (results?.bases || []).flatMap((b) => b.details || []).find((d) => d.node === id && d.kind === "scenarios");
    const titleOf = (nodeId) => graph?.nodes.find((n) => n.id === (graph.aliases?.[nodeId] || nodeId))?.title || graph?.nodes.find((n) => n.id === nodeId)?.label || "Another result";
    const tech = node.technical || { id: node.id };
    drawer = h("dialog", { class: "drawer", "aria-label": "Where this result comes from", "data-node-drawer": id },
      h("div", { class: "dhead" }, h("h2", { text: node.title || meta?.title || meta?.label || "Result" }), button("✕", close, "x", { "aria-label": "Close" })),
      h("div", { class: "dbody" }, written ? null : h("p", { class: "kr-note", text: "Not written by this period's run." }), values,
        textNotes(node.notes), meta?.skipped_reason || meta?.gated ? h("p", {class:"kr-note",text:meta.skipped_reason || "Not needed with the current settings."}) : null,
        scenarios ? scenarioTable(scenarios.table) : null,
        !scenarios && node.scenarios ? csvTable([["Scenario", "Name", ...(node.scenarios.columns || [])], ...node.scenarios.rows.map((r) => [r.scenario, r.name || "", ...r.values])]) : null,
        node.path_not_computed ? h("p",{class:"kr-note",text:node.path_not_computed}) : null, pathTables(node.parts),
        (meta?.reads || []).length ? h("div", {}, h("h3", { text: "Reads" }), meta.reads.map((read) => h("p", {}, link(read, titleOf(read))))) : null,
        h("details", { "data-node-technical": "" }, h("summary", { class: "kr-note", text: "Technical details" }),
          h("p", { class: "kr-note" }, h("code", { text: tech.id })),
          tech.requested_id ? h("p", { class: "kr-note" }, "Requested as ", h("code", { text: tech.requested_id })) : null,
          tech.key ? h("p", { class: "kr-note" }, "Cache key ", h("code", { text: tech.key })) : null,
          tech.engine ? h("p", { class: "kr-note" }, h("code", { text: tech.engine })) : null)),
      h("div", { class: "dfoot" }, button("Close", close)));
    drawer.addEventListener("cancel", (e) => { e.preventDefault(); close(); });
    document.body.append(drawer); drawer.showModal();
  }

  async function changeInputs() {
    const setup = await api.reportingSetup(date);
    const files = structuredClone(facts.bound_inputs || {});
    const box = h("div", { class: "stack" });
    const drawSources = () => fill(box, h("p", { text: "Refresh takes a new input snapshot. Run again before signing. Existing results remain visible until that run completes." }),
      (setup.sources || []).map((source) => {
        const paths = files[source.role] ?? source.files ?? [];
        const choose = protect(async () => { const picked = await pickFile({ start: paths[0] || dirname(state.projection), title: source.label }); if (picked) { files[source.role] = [picked]; drawSources(); } });
        return h("div", { "data-input-role": source.role }, h("strong", { text: source.label }), h("p", { class: "kr-note", text: source.origin }),
          paths.map((path) => h("p", {}, h("code", { text: path }))),
          source.can_bind ? button(paths.length ? "Change file…" : "Choose file…", choose, "small", { "data-bind-role": source.role }) : null,
          source.can_bind && paths.length ? button("Add file…", protect(async () => { const picked = await pickFile({ start: paths[0], title: source.label }); if (picked) { files[source.role] = [...paths, picked]; drawSources(); } }), "small") : null);
      }));
    drawSources();
    const choice = await modal({ title: "Change period inputs", body: box, wide: true, actions: [{ label: "Cancel" }, { label: "Edit model dates", value: "dates" }, { label: "Refresh inputs", primary: true, run: async () => {
      try { await api.refreshReportingPeriod(date, { files }); dismissVerify(); await load(); shell.changed(); return true; }
      catch (e) { toast(e.message, "bad"); return false; }
    } }] });
    if (choice === "dates") location.hash = "#/doc/projection/" + enc(state.projection) + "?s=field-valuation_date";
  }

  async function run() {
    if (facts.inputs_changed?.length) {
      const yes = await modal({ title: "Refresh changed inputs and re-run?", body: h("div", {}, h("p", { text: "Take the current files into a new snapshot, then re-run what changed." }), facts.inputs_changed.map((c) => h("p", {}, h("code", { text: c.file }), " · " + c.role))), actions: [{ label: "Cancel" }, { label: "Refresh and run", primary: true, value: true }] });
      if (!yes) return;
      await api.refreshReportingPeriod(date, { files: facts.bound_inputs || {} }); dismissVerify();
    }
    await api.runReportingPeriod(date); runPanel.follow(); runPanel.open(true); await load();
  }
  async function sign() {
    const by = h("input", { type: "text", "aria-label": "Signed by" });
    const error = h("p", { class: "kr-note", role: "status" });
    await modal({ title: "Sign off " + facts.label, body: h("div", { class: "stack" }, h("p", { text: "Freeze the inputs by hash, reporting setup, engine version and results. The next period opens from this signed close." }), h("label", {}, "Signed by", by), error), actions: [{ label: "Cancel" }, { label: "Sign off", primary: true, run: async () => {
      try { await api.signReportingPeriod(date, { by: by.value }); dismissVerify(); await load(); shell.changed(); }
      catch (e) { error.textContent = e.message; return false; }
    } }] });
  }
  async function reopen() {
    const reason = h("textarea", { "aria-label": "Reason for re-opening", rows: 3 });
    const error = h("p", { class: "kr-note", role: "status" });
    await modal({ title: "Re-open " + facts.label, body: h("div", { class: "stack" }, h("label", {}, "Reason for re-opening", reason), error), actions: [{ label: "Cancel" }, { label: "Re-open", primary: true, run: async () => {
      try { await api.reopenReportingPeriod(date, { reason: reason.value }); dismissVerify(); await load(); shell.changed(); }
      catch (e) { error.textContent = e.message; return false; }
    } }] });
  }

  function progress() {
    const groups = new Map();
    for (const node of (graph?.nodes || []).filter((node)=>progressFilter ? progressFilter.node_ids.includes(node.id) : !node.lane?.startsWith("aoc/"))) {
      const sublane = node.member?.startsWith("block=") && node.sub_lane === "block";
      const key = node.lane + (sublane ? "/" + node.member : "");
      if (!groups.has(key)) groups.set(key, { label: (node.lane === "shared" ? "Shared" : facts.basis_views.find((b) => b.regime === node.lane)?.label || node.lane) + (sublane ? " · " + node.member.slice(6) : ""), sublane, nodes: [] });
      groups.get(key).nodes.push(node);
    }
    const rows = [...groups.entries()].sort(([a], [b]) => a === "shared" ? -1 : b === "shared" ? 1 : a.localeCompare(b)).map(([, value]) => value);
    const nodeAction=(id)=>protect(()=>showNode(id))();
    return h("div",{},progressFilter ? h("p",{},progressFilter.name," · ",button("Show all lanes",()=>{progressFilter=null;draw();},"link")) : null,lanes({lanes:rows,onNode:nodeAction}),!progressFilter ? (graph?.aoc_lanes || []).map((basis)=>h("div",{},h("h3",{text:"Analysis of change · "+basis.label}),basis.rows.filter((row)=>row.node_ids?.length).map((row)=>h("details",{"data-aoc-lane":row.row,open:openRungs.has(basis.basis+"/"+row.row),ontoggle:(e)=>{const key=basis.basis+"/"+row.row;if(e.currentTarget.open)openRungs.add(key);else openRungs.delete(key);}},h("summary",{text:row.name}),lanes({lanes:[{label:row.name,nodes:(graph?.nodes || []).filter((node)=>row.node_ids.includes(node.id))}],onNode:nodeAction}))))) : null);

  }

  function draw() {
    if (left || !facts) return;
    frame.set([{ label: "Home", href: "#/home" }, { label: facts.label || date }], facts.label || date, { label: "Periods", href: "#/reporting/periods" });
    document.querySelector("#page-crumb").append(h("span", { class: "kr-note", id: "period-status", text: runPanel.running && job?.kind === "period" && job.name === "Period " + date ? graph.progress_text : facts.state }));
    frame.menu(facts.signed ? [{ label: "Re-open", run: protect(reopen) }] : []);
    const runButton = button(facts.inputs_changed?.length ? "Re-run what changed" : "Run", protect(run), "primary", { id: "period-run", disabled: !facts.open || runPanel.running, title: (facts.inputs_changed || []).map((c) => c.role + ": " + c.file).join("\n") });
    const signButton = button("Sign off", protect(sign), "", { id: "period-sign" });
    shell.setActions(null);
    fill(actions,runButton,signButton);
    const explanations = [...new Set([...(facts.basis_views || []).map((basis)=>basis.note), facts.quiet_note].filter(Boolean))];
    fill(frame.notes, explanations.length ? note("muted", explanations.join(". ")) : null);
    const rb = facts.readback;
    const sections = [{ id: "period-progress", label: "Progress" }, { id: "period-results", label: "Results" }, ...(facts.basis_views || []).map((b) => ({ id: "period-results-" + b.regime, label: b.label })), { id: "period-close", label: "Close › Sign-off" }];
    const hasMovements=(facts.basis_views || []).some((basis)=>basis.movements?.length);
    if(hasMovements)sections.splice(sections.length-1,0,{id:"period-aoc-ladder",label:"Analysis of change › Ladder"},{id:"period-aoc-components",label:"Components"},{id:"period-aoc-costs",label:"Costs"});
    shell.rail({ sections });
    const resultCards = (results?.bases || []).map((basis) => section("period-results-" + basis.regime, basis.label || basis.regime,

      (basis.waterfall || []).sort((a, b) => (a.level === "entity" ? 0 : 1) - (b.level === "entity" ? 0 : 1)).map((group) => h("div", { "data-waterfall-member": group.member, "data-level": group.level }, h("h3", { text: ownerText(group.level, group.member) }), waterfall({ columns: facts.prior && facts.prior !== "none" ? ["prior", "current", "change"] : ["current"], rows: [...group.components.map((row) => ({ ...row, current: row.value, href: href(date, "?node=" + enc(row.node)) })), { ...group.total, current: group.total.value, href: href(date, "?node=" + enc(group.total.node)), total: true }] }))),
      (basis.details || []).filter((detail) => !detail.stress).map((detail) => h("div", { "data-result-detail": detail.kind, "data-member": detail.member }, detail.kind === "scenarios" ? [h("h3", {}, detail.member ? ownerText(detail.level, detail.member) + " · " : null, link(detail.node, detail.label)), scenarioTable(detail.table), null] : detail.kind === "cost_of_capital" ? [h("h3", {}, "Risk margin detail · ", link(detail.node, ownerText(detail.level, detail.member) || detail.label)), capitalEvidence(detail.readback), pathTables(detail.parts)] : detail.kind === "deficit" ? h("p", {class:"kr-note"}, link(detail.node, detail.text)) : h("p", { class: "kr-note" }, link(detail.node, detail.text))))));
    const verifyJob = job?.kind === "period_verify" && job.name === "Verify period " + date && !!facts.signed && job.seq !== dismissedVerifySeq && (!job.result_signed || job.result_signed === facts.signed);
    const verifiedSummary = verifyJob && job.result_signed === facts.signed ? job.result_summary : "";
    const verifyText = verifyJob ? job.running ? "Verify is running…" : job.error || job.stopped || verifiedSummary || "Verify finished." : "";
    const verifyDetails = verifyJob ? verifyLog || job.log || "" : "";
    fill(frame.body,
      readback("Report ", h("strong", { text: rb.scope }), " as of ", h("strong", { text: rb.date }), " on ", h("strong", { text: rb.bases }), rb.prior ? [", rolling forward from ", h("strong", { text: rb.prior })] : null, ".",
        h("p", { class: "kr-note" }, "Inputs taken " + (whenText(facts.snapshot_date) || facts.snapshot_date) + " · ", button("Change…", protect(changeInputs), "link", { id: "period-change", disabled: !facts.open || runPanel.running }))),
      section("period-progress", "Progress", progress()),
      h("div", { id: "period-results" }, resultCards),
      hasMovements ? aocSections(movements,(row)=>{progressFilter=row;draw();document.getElementById("period-progress")?.scrollIntoView();},(id)=>protect(()=>showNode(id))(),aocSelection) : null,
      section("period-close", "Sign-off", h("p", { text: "Signing freezes the inputs by hash, reporting setup, engine version and results. The next period opens from this signed close." }),
        facts.signed ? h("p", { id: "period-signed", text: "Signed by " + facts.signed_by + " on " + (whenText(facts.signed_at) || facts.signed_at) + "." }) : null,
        facts.signed || facts.engine ? h("details", { "data-period-technical": "" }, h("summary", { class: "kr-note", text: "Technical details" }), facts.engine ? h("p", { class: "kr-note" }, "Engine ", h("code", { text: facts.engine })) : null, facts.signed ? h("p", { class: "kr-note" }, "Signed hash ", h("code", { text: facts.signed })) : null) : null,
        button("Verify", protect(async () => { dismissVerify(); draw(); await api.reportingVerify(date); runPanel.follow(); runPanel.open(false); }), "", { id: "period-verify", disabled: !facts.signed || runPanel.running }),
        h("p", { id: "period-verify-result", class: "kr-note", text: verifyText }),
        verifyDetails ? h("details", { id: "period-verify-details" }, h("summary", { text: "Execution details" }), h("pre", { class: "kr-note", text: verifyDetails })) : null));
  }

  frame.el.addEventListener("click", (e) => {
    const anchor = e.target.closest("a");
    if (!anchor?.getAttribute("href")?.startsWith(href(date, "?node="))) return;
    e.preventDefault(); protect(() => showNode(new URLSearchParams(anchor.hash.split("?")[1]).get("node")))();
  });
  async function load(onlyGraph = false) {
    if (left) return;
    if (reading) { reread = true; return; }
    reading = true;
    try {
      if (onlyGraph) graph = await api.reportingGraph(date);
      else [facts, graph, results, movements] = await Promise.all([api.reportingPeriod(date), api.reportingGraph(date), api.reportingResults(date), api.reportingMovements(date)]);
      draw();
    } finally { reading = false; if (reread && !left) { reread = false; await load(); } }
  }
  const stop = runPanel.onStatus((next) => { const wasRunning = job?.running; job = next; if (next.kind === "period_verify" && next.name === "Verify period " + date) { if (verifySeq !== next.seq) { verifySeq = next.seq; verifyLog = ""; } verifyLog += next.log || ""; } protect(async () => { if (next.running || wasRunning) await load(!!next.running); else draw(); })(); });
  await load();
  if (query.has("inputs")) await changeInputs();
  if (query.get("node")) await showNode(query.get("node"));
  const target = args[1] === "results" && args[2] ? "period-results-" + args[2] : args[1] ? "period-" + args[1] : "";
  if (target) document.getElementById(target)?.scrollIntoView();
  return { leave() { left = true; stop(); drawer?.remove(); } };
});
