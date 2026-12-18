// pages/projection_liabilities.js: the projection page's Liabilities, in
// kit rows (PJ3a). Products: Runs (everything, an entity, a block, or
// Custom, ST3b), then a row per product. Under everything, an entity or a
// block each product the pick brings in is read only (its name a link to
// its page, its type, its tags, its record count), the server's sentence
// the group's muted line; under Custom each product of the model has the
// kit's switch (on: it runs), a product with linked new-sales lines the
// kit's dropdown before its count (In-force · New sales · Both), and "Tick
// by tag:" links follow the group. Cash values: the run's nonforfeiture
// basis, drawn only while a traditional life product runs (D12).

import { h, button, fill, switchInput, resolvePath } from "../ui.js";
import { tagChips } from "../tags.js";
import { kgroup, row, menuField, dropdown, fileRow } from "../kit.js";
import { projectionSection, and } from "./projection_sections.js";

const MODES = [["inforce", "In-force"], ["sales", "New sales"], ["both", "Both"]];

projectionSection("liabilities", {
  title: "Liabilities", card: "products-card", cls: "liabilities",
  ids: () => ["products-card", "scope-menu", "field-runs", "field-entities", "field-blocks", "field-lines", "scope-lines", "scope-custom", "line-tags", "field-nonforfeiture"],
  create(ctx) {
    const { pm, rv, lines, m, sel, runF, runDir } = ctx;
    const custom = () => sel.custom();

    // ---- Products: a row per product --------------------------------------
    // alsoIn: the other projections that run the product.
    const alsoIn = (l) => pm.projections.filter((p) => !p.current && (!p.lines.length || p.lines.includes(l.name))).map((p) => p.name);
    const alsoWords = (others) => "Also in " + others[0] + (others.length > 1 ? ` and ${others.length - 1} more` : "");
    const records = (n) => (n == null ? "…" : `${n.toLocaleString()} record${n === 1 ? "" : "s"}`);
    const productRow = (l) => {
      const ro = !custom();
      const linked = pm.linkedOf(l.name);
      const href = "#/product/" + encodeURIComponent(l.name);
      const label = [h("a", { class: "pname", href, text: l.name }), h("span", { class: "tag gray", text: m.productLabel(l.product) }), ...tagChips(l.tags)];
      const count = h("span", { class: "val", "data-records": l.name, text: records(pm.counts[l.name]) });
      const after = h("span", { class: "val why" });
      const others = alsoIn(l);
      let sw = null, modes = null;
      if (!ro) {
        // The switch: on, it runs (a product with new sales: Both).
        sw = switchInput("Include " + l.name, linked.length ? !!pm.mode(l.name) : pm.included(l.name), (on) => {
          if (linked.length) pm.setMode(l.name, on ? "both" : "");
          else pm.setIncluded(l.name, on);
          drawLines();
          ctx.drawScenarios();
        });
        if (pm.incomplete[l.name]) sw.querySelector("input").disabled = true;
        if (linked.length) {
          modes = dropdown("What " + l.name + " runs", MODES, pm.mode(l.name) || "both", (v) => { pm.setMode(l.name, v); drawLines(); ctx.drawScenarios(); });
          modes.dataset.modes = l.name;
          modes.disabled = !pm.mode(l.name);
        }
      }
      const end = h("span", { class: "rowend" }, modes, count, after, ro ? h("a", { class: "chev", href, "aria-hidden": "true", tabIndex: -1, text: "›" }) : sw);
      const r = row(label, end, { note: others.length ? h("span", { "data-also": l.name, title: others.join(", "), text: alsoWords(others) }) : null, key: l.name });
      if (ro) r.dataset.scopeLine = l.name;
      // A product whose file cannot be found or read cannot run: its switch
      // is off and disabled (read only: the row dim), the reason the row's
      // title (no chip, no list; UI02_2b), and a quiet link to where the
      // first reason is set after the count (its message's ref).
      pm.status(l).then((st) => {
        const why = pm.incomplete[l.name] || [];
        const link = why.length ? pm.incompleteLink[l.name] : null;
        if (why.length) {
          r.classList.add("dim");
          r.title = why.join("\n");
          if (sw) {
            const inp = sw.querySelector("input");
            inp.checked = false;
            inp.disabled = true;
            inp.title = r.title;
            sw.classList.add("off");
          }
          if (modes) modes.disabled = true;
        }
        const cardId = link && /^#\/projection\?s=/.test(link.href) ? link.href.split("?s=")[1] : "";
        const go = link ? h("a", { class: "muted small", href: link.href, "data-why": l.name, title: why[0], text: link.ref.label + " ›",
          onclick: (e) => { const el = cardId && document.getElementById(cardId); if (el) { e.preventDefault(); el.scrollIntoView({ behavior: "smooth", block: "start" }); } } }) : null;
        fill(after, st === null ? "assumptions cannot be read" : go);
      });
      return r;
    };

    // ---- Runs: everything, an entity, a block, or Custom (ST3b) -----------
    // One menu, the kit's menuField. Every pick is resolved by the server
    // (api.projectionScope: the runner's resolver), never by the page: the
    // products under the menu, Assets' rows and the sentence under them are
    // its answer. An entity or a block writes the run file's entities: or
    // blocks: (the other three lists cleared) and follows Structure ›
    // Mapping; Everything clears all four; Custom… is the switches (lines:,
    // portfolios:). A run file the menu cannot express reads Custom, its
    // products read only, until something is picked.
    let customTicks = null; // Custom's lines: and portfolios:, kept while another item is picked (dropped at Save)
    const setLists = (s) => { for (const k of ["entities", "blocks", "lines", "portfolios"]) rv[k] = s[k] || []; };
    const onPick = (v) => {
      if (!v || v === sel.pick) return;
      if (custom()) customTicks = { lines: rv.lines || [], portfolios: rv.portfolios || [] };
      const [kind, name] = v.split(/:(.*)/s);
      if (v === "all") setLists({});
      else if (kind === "entity") setLists({ entities: [name] });
      else if (kind === "block") setLists({ blocks: [name] });
      else if (v === "file") setLists(sel.savedSel || {});
      else if (v === "custom") {
        // Back to the ticks left unsaved, else the products (and the
        // portfolios) the last pick resolved to, ticked (none of them:
        // lines: [none], pm.linesOf).
        const from = customTicks || (sel.pick === "all" ? {} : { lines: pm.linesOf(sel.scopeNames()), portfolios: sel.byStructure() ? (sel.scope.portfolios || []).map((p) => p.name) : rv.portfolios });
        setLists({ lines: from.lines || [], portfolios: from.portfolios });
      }
      sel.pick = v;
      pm.touch("run");
      drawLines();
      ctx.drawAssets();
      ctx.drawScenarios();
    };
    // runsItems are the menu's entries, the server's list: the current
    // pick ticked (a run file the menu cannot express ticks Custom…), each
    // count on the right, the blocks indented under their entity.
    const runsItems = () => sel.scope.items.map((it) => (it.rule ? { rule: true }
      : { value: it.value, label: (it.indent ? "\u2003" : "") + it.label, small: it.small, on: it.value === sel.pick || (sel.pick === "file" && it.value === "custom") }));
    const runsRow = () => {
      const menu = menuField({ id: "scope-menu", label: "Runs", value: sel.pick, text: sel.closedText(), items: runsItems, pick: onPick, name: "runs" });
      const r = row("Runs", menu, { note: /^(entity|block):/.test(sel.pick) ? "Follows Structure › Mapping" : null, key: "runs" });
      r.id = "field-runs";
      return r;
    };
    // mutedLine: the note on a run file the menu cannot express, or the
    // server's sentence, a muted line of the group (hidden while blank).
    const mutedLine = (id, text) => {
      const r = row(text || "", null, { dim: true });
      r.id = id;
      r.classList.toggle("hidden", !text);
      return r;
    };
    // scopeLines: Runs (the group's first row) and the muted lines (its last).
    const scopeLines = () => [runsRow(), mutedLine("scope-note", sel.pick === "file" ? sel.scope.note || "" : ""), mutedLine("scope-readback", sel.scope.readback || "")];

    // ---- Tick by tag: one link per tag, under Custom's group --------------
    // A link ticks every product carrying the tag, or unticks them when
    // every one is ticked.
    const lineTags = [...new Set(lines.flatMap((l) => l.tags || []))].sort();
    const tagLinks = () => h("p", { class: "gnote tagticks", id: "line-tags" }, lineTags.length ? "Tick by tag: " : null, lineTags.map((t) => {
      const tagged = lines.filter((l) => (l.tags || []).includes(t) && !pm.incomplete[l.name]);
      const all = tagged.length > 0 && tagged.every((l) => pm.included(l.name));
      return button((all ? "untick " : "tick ") + t, () => { tagged.forEach((l) => pm.setIncluded(l.name, !all)); drawLines(); ctx.drawScenarios(); }, "link small" + (all ? " on" : ""), { "data-tag": t });
    }));

    // ---- Cash values: the run's nonforfeiture basis (D12) -----------------
    // For the traditional life products (the schema's traditional_life)
    // that set none of their own; Browse starts in the model's folder.
    // Drawn only while one of them runs.
    const traditional = new Set(m.schema.traditional_life || []);
    const runsTraditional = () => lines.some((l) => traditional.has(l.product) && pm.included(l.name));
    const nfValue = () => (rv.nonforfeiture && rv.nonforfeiture !== "none" ? resolvePath(runDir, rv.nonforfeiture) : "");
    // fromRun: a path picked, written relative to the run file.
    const fromRun = (abs) => (abs.startsWith(runDir + "/") ? abs.slice(runDir.length + 1) : abs);
    const setBasis = (v) => { rv.nonforfeiture = v; pm.touch("run"); drawLines(); };
    const cashGroup = () => {
      if (!runsTraditional()) return null;
      // A line with a basis of its own keeps it (a key of its entry in the
      // projection file, noted in its product page's In-force file section).
      const own = lines.filter((l) => l.nonforfeiture).map((l) => h("a", { href: "#/product/" + encodeURIComponent(l.name) + "?s=own-basis", text: l.name }));
      const small = ["For traditional life products that set none of their own",
        own.length ? [h("br"), h("span", { class: "own" }, ...and(own), own.length === 1 ? " uses its own" : " use their own")] : null];
      return kgroup("Cash values", fileRow({ id: "field-nonforfeiture", key: "nonforfeiture", label: runF.nonforfeiture.name, small, value: nfValue(), start: m.dir,
        onPick: (p) => setBasis(fromRun(p)), extra: [nfValue() ? button("Clear", () => setBasis("none"), "link small", { "data-clear": "nonforfeiture" }) : null] }));
    };

    // ---- drawing -----------------------------------------------------------
    // drawLines draws the section again (a pick, a switch, the counts read,
    // the server's answer); drawScope only Runs' rows (after every change).
    const box = h("div", { class: "kgroups" });
    let head = [];
    const drawLines = () => {
      head = scopeLines();
      const rows = pm.products().filter((l) => custom() || sel.inScope(l)).map(productRow);
      const products = kgroup("Products", head[0], rows, head.slice(1));
      if (custom()) products.append(h("div", { id: "scope-custom" }, tagLinks()));
      fill(box, h("div", { id: "scope-lines" }, products), cashGroup());
    };
    const drawScope = () => {
      if (!head.length || !head[0].isConnected) return;
      const now = scopeLines();
      head.forEach((el, i) => el.replaceWith(now[i]));
      head = now;
    };
    ctx.drawLines = drawLines;
    ctx.drawScope = drawScope;
    return { draw: () => { drawLines(); return [box]; } };
  },
});
