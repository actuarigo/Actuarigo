// pages/valuations_home.js: Home's Valuations section (VP2a, D6, D7) and
// the "New valuation" dialog (D8). The section is drawn above the
// projections only when the model lists a valuation: one row per
// valuation in the model's order, with its name over its basis, entities
// and blocks, the current close's date over the previous one, its status,
// the basis's headline result and Run; the whole row opens the
// valuation's page (#/valuation/<name>). Under the rows, one line carries
// the bases' notes. Each row's ⋯ menu (homemenu.js, Home's) renames
// (askName) and removes it. Every word, date and status is the server's
// (GET /api/home's valuations, internal/gui/valuations_home.go); the page
// shows them. Run runs the valuation's current close (runValuation, VP3a,
// shared with its Results page): progress in the run panel; a row whose
// close is signed off offers New close… instead (CL1a).

import { api } from "../api.js";
import { h, button, modal, toast, segmented } from "../ui.js";
import { kgroup, row, fileNote } from "../kit.js";
import { shell } from "../shell.js";
import { askName, nameProblem, NAME } from "../model.js";
import { homeMenu, freshDot } from "./homemenu.js";

// TONES are a status's dot by its state (the projections' colors).
export const TONES = { up_to_date: "ok", out_of_date: "warn", running: "ok", not_run: "none", signed_off: "ok", failed: "warn" };

// runValuation runs the valuation name's current close (or the re-opened
// close dated close) on its inputs as saved (POST /api/valuation/run) and
// follows it in the run panel. A run already going on is the panel's quiet
// note in the server's words ("a run is in progress: …"), as a
// projection's; true when it started.
export async function runValuation(name, close) {
  let accepted;
  try {
    accepted = await api.runValuation(name, close);
  } catch (e) {
    if (e.status === 409) shell.runPanel.notice("info", h("span", { id: "run-busy", text: e.message }));
    else toast(e.message);
    return false;
  }
  shell.runPanel.follow(accepted);
  shell.changed();
  return true;
}

// runButton is a valuation's Run: disabled while any run goes on, its
// title then saying so, as the projection page's Run.
const RUN_BUSY = "Another run is in progress";
export function runButton(label, run, attrs) {
  const b = button("Run", run, "small primary", { ...attrs, "data-run-valuation": attrs["data-run-valuation"], "data-title": "Run " + label });
  drawRunButton(b, shell.runPanel.running);
  watchRuns();
  return b;
}
const drawRunButton = (b, running) => { b.disabled = running; b.title = running ? RUN_BUSY : b.dataset.title; };
let watching = false;
function watchRuns() {
  if (watching) return;
  watching = true;
  shell.runPanel.onStatus((st) => document.querySelectorAll("[data-run-valuation]").forEach((b) => drawRunButton(b, !!st.running)));
}

const COLUMNS = ["Valuation", "Valuation date", "Status", "Result"];

// change makes one change to the model's valuations and reads Home again.
async function change(req, done) {
  try {
    await api.changeValuations(req);
  } catch (e) {
    toast(e.message);
    return false;
  }
  toast(done);
  shell.changed();
  return true;
}

// valuationsSection is Home's Valuations section for home (GET /api/home),
// null when the model lists no valuation.
export function valuationsSection(home) {
  const rows = home.valuations || [];
  if (!rows.length) return null;
  const names = rows.map((v) => v.name);
  const rename = async (v) => {
    const to = await askName({ title: "Rename " + v.label, initial: v.name, taken: names.filter((n) => n !== v.name), action: "Rename", id: "valuation-rename" });
    if (to && to !== v.name) await change({ action: "rename", name: v.name, to }, "Renamed to " + to);
  };
  const remove = async (v) => {
    const ok = await modal({ title: `Remove ${v.label}?`, body: h("p", { text: "It comes off this model's list. Its files and results stay where they are." }),
      actions: [{ label: "Cancel" }, { label: "Remove", primary: true, value: true }] });
    if (ok) await change({ action: "remove", name: v.name }, "Removed " + v.label);
  };
  const open = (v) => () => { location.hash = v.href; };
  const valuationRow = (v) => {
    const menu = homeMenu(v.name, [
      { label: "Open", desc: "", attrs: { "data-act": "open", href: v.href } },
      { label: "Rename…", desc: "", act: () => rename(v), attrs: { "data-act": "rename" } },
      { label: "Remove…", desc: "", act: () => remove(v), attrs: { "data-act": "remove", class: "menuitem bad" } }]);
    const art = h("article", { class: "vrow card", id: "home-valuation-" + v.name, "data-valuation": v.name },
      h("div", { class: "vgrid" },
        h("div", { class: "hcell" },
          h("div", { class: "row hnamerow" }, h("a", { class: "hname", href: v.href, text: v.label }), menu),
          h("div", { class: "muted small", "data-valuation-sub": "", text: v.sub || "" }),
          // A file the list names that cannot be found or read: the kit's
          // file note, the one red; any other problem muted.
          v.error ? (v.file_error ? fileNote(v.error) : h("div", { class: "muted small", "data-valuation-error": "", text: v.error })) : null,
          v.shared_in ? h("div", { class: "muted small", "data-shared-in": "" }, v.shared_in.text + " ", h("a", { href: v.shared_in.href, text: v.shared_in.link })) : null),
        h("div", { class: "hcell" }, v.date ? h("div", { class: "vdate", text: v.date }) : null, h("div", { class: "muted small", "data-date-sub": "", text: v.date_sub })),
        // A status the server cannot say (the model does not load) is not
        // drawn.
        h("div", { class: "hcell small" }, v.status ? freshDot(TONES[v.state] || "none", v.state, v.status, v.why) : null),
        h("div", { class: "hcell" }, v.headline
          ? [h("div", { "data-headline": "", text: v.headline }), h("a", { href: v.results, "data-results": v.name, text: "Open results →" })]
          : h("span", { class: "muted", text: "—" })),
        // A signed-off close is not run again (CL1a, P7): New close…,
        // which opens the valuation's dialog, in Run's place; one that
        // needs to run again, Results' sentence, its link to Results
        // (where Re-open… is).
        h("div", { class: "hcell vrun" }, v.new_close
          ? button(v.new_close_label, () => { location.hash = v.new_close; }, "small", { "data-new-close": v.name })
          : v.reopen
            ? h("a", { class: "small", href: v.reopen, "data-reopen-close": v.name, text: v.reopen_label })
            : runButton(v.label, () => runValuation(v.name), { "data-run-valuation": v.name }))));
    // The whole row opens the valuation's page; its links, buttons and
    // menu do their own thing.
    art.addEventListener("click", (e) => {
      if (e.target.closest("a, button, .hmenuwrap")) return;
      open(v)();
    });
    return art;
  };
  return h("section", { id: "home-valuations", class: "hvaluations" },
    h("h2", { text: "Valuations" }),
    h("div", { class: "vgrid vhead", "aria-hidden": "true" }, COLUMNS.map((c) => h("div", { class: "hcol", text: c })), h("div")),
    rows.map(valuationRow),
    home.valuation_note ? h("p", { class: "muted small", id: "home-valuation-note", text: home.valuation_note }) : null);
}

// newValuation asks for a new valuation's name, basis, legal entities and
// first valuation date (D8) and creates it (POST /api/valuations), then
// opens its Covered business. Nothing is required: a blank name takes the
// basis's label, no entity ticked means every entity; a blank date is
// asked for in words (no date is offered: a valuation's dates are its
// own). Each row's words and blank meaning are the
// server's (offer.rows, the declared homes); a refusal is said in the
// dialog, which stays open.
export async function newValuation() {
  let offer;
  try { offer = await api.valuationOffer(); } catch (e) { toast(e.message); return; }
  if (!offer.bases.length) { toast(offer.no_basis); return; }
  let basis = offer.bases[0];
  const words = offer.rows;
  const name = h("input", { type: "text", "aria-label": words.name.label, id: "new-valuation-name", placeholder: basis.label, title: "Blank: " + words.name.blank });
  const date = h("input", { type: "text", "aria-label": words.date.label, id: "new-valuation-date", placeholder: "YYYY-MM-DD", inputmode: "numeric", class: "vdatein", title: "Blank: " + words.date.blank });
  const entities = h("div", { class: "ventities", id: "new-valuation-entities" });
  // What Create covers with nothing ticked, the blank's meaning (the server's words).
  const noneTicked = h("small", { class: "muted", id: "new-valuation-none-ticked" });
  const why = h("p", { class: "muted small vwhy", id: "new-valuation-why", role: "status" });
  // The chosen basis's unvetted note (the server's, its plan's vetting:),
  // the dialog's one quiet line.
  const vetting = h("p", { class: "muted small", id: "new-valuation-note", "data-unvetted": "" });
  const sayNote = () => { vetting.textContent = basis.note || ""; vetting.hidden = !basis.note; };
  sayNote();
  const drawEntities = () => {
    entities.replaceChildren(...offer.entities.map((e) => {
      const held = basis.held[e.name] || "";
      const box = held ? null : h("input", { type: "checkbox", "data-entity": e.name, "aria-label": e.label,
        checked: offer.implied || basis.ticked.includes(e.name), disabled: offer.implied, onchange: () => sayNone() });
      return h("label", { class: "ventity" }, held ? h("small", { class: "muted", "data-held": e.name, text: held }) : null, h("span", { text: e.label }), box);
    }), noneTicked);
    sayNone();
  };
  const sayNone = () => {
    const any = [...entities.querySelectorAll("input[data-entity]")].some((x) => x.checked);
    noneTicked.textContent = any ? "" : basis.none_ticked;
  };
  drawEntities();
  const basisPick = segmented("Basis", offer.bases.map((b) => [b.id, b.label]), basis.id, (id) => {
    basis = offer.bases.find((b) => b.id === id);
    name.placeholder = basis.label;
    sayNote();
    drawEntities();
  });
  const body = kgroup("",
    row(words.name.label, name),
    row(words.basis.label, basisPick),
    row(words.entities.label, entities, { note: words.entities.small }),
    row(words.date.label, date, { note: words.date.small }));
  let made = null, typed = "";
  await modal({ title: "New valuation", body: h("div", { class: "vnewbody" }, body, vetting, why), actions: [{ label: "Cancel" }, { label: "Create", primary: true, value: true,
    run: async () => {
      const n = name.value.trim();
      typed = n;
      const problem = n ? nameProblem(n, { taken: offer.taken, rule: { re: NAME, why: "Letters, digits, _ and - only" } }) : "";
      why.textContent = problem;
      if (problem) return false;
      const ticked = offer.implied ? [] : [...entities.querySelectorAll("input[data-entity]")].filter((x) => x.checked).map((x) => x.dataset.entity);
      try {
        made = await api.changeValuations({ action: "create", name: n, basis: basis.id, entities: ticked, date: date.value.trim() });
      } catch (e) {
        why.textContent = e.message;
        return false;
      }
    } }] });
  if (!made) return;
  // The valuation's name as typed; a blank one as its pages name it.
  if (made.note) toast(made.note);
  else toast("Added " + (typed || made.label || made.name));
  shell.changed();
  location.hash = made.href;
}
