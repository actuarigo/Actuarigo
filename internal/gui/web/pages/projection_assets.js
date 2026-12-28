// pages/projection_assets.js: the projection page's Assets (PJ3b), drawn
// in kit rows: the statements file's investment income. Asset selection:
// A fixed rate (nier, the standard source field: a number or a table by
// projection year, PJ1c; each new-sales product's own rate) or Portfolio
// (the run file's portfolios and strategy, the statements' opening assets'
// scaling). With no statements file neither is chosen, and the first
// choice adds the file, written on Save.

import { api } from "../api.js";
import { h, button, basename, dirname, num, typing, decimalText, segmented, switchInput, tableField } from "../ui.js";
import { shell, routeShown } from "../shell.js";
import { losePick, tookAway, lostAway, NOT_TAKEN } from "../picker.js";
import { kgroup, row, mutedRow, linkRow, formula, note, fileNote, dropdown, sourceField, tablePages } from "../kit.js";
import { projectionSection, plural, assetsLink } from "./projection_sections.js";

// ASSET_KEYS are the statements file's keys this section draws; the rest
// of the file is Statements'.
export const ASSET_KEYS = ["investment_income", "nier", "nier_by_line", "opening_assets.scale_to"];

// RATE is the fixed rate's field as the standard source field draws it:
// Value (a number) or a table by projection year, each per year.
const RATE = { key: "nier", name: "Rate", unit_tab: "per year", value_unit: "per year" };

// tableOf is the file a rate's {from_table: file} names ("" for a number
// or none).
const tableOf = (v) => (v && typeof v === "object" && !Array.isArray(v) && typeof v.from_table === "string" ? v.from_table : "");

projectionSection("assets", {
  title: "Assets", card: "asset-portfolio-card", cls: "assets",
  ids: () => ["asset-portfolio-card", "field-portfolios", "field-strategy", ...ASSET_KEYS.map((k) => "field-" + k), "nier-by-line"],
  create(ctx) {
    const { pm, rv, lines, sel, name } = ctx;
    const body = h("div", { class: "kassets" });
    const stash = {}; // the keys a switch of asset selection cleared
    // The rate's table page, a page of this projection's (projection.js,
    // openTablePage): the field's chevron, and the table browser's Open
    // the full table and New table….
    const tableHref = (key, q) => "#/projection/" + encodeURIComponent(name) + "/assets/table:" + key + (q || "");

    // choose sets the selection: the loader takes nier with a fixed rate
    // only, opening_assets with the portfolios only; the portfolios and
    // strategy stay in the run file. With no statements file, the first
    // choice adds financials.yaml beside the run file, written on Save.
    const choose = async (to) => {
      if (!ctx.fin) {
        rv.financials = "financials.yaml";
        pm.touch("run");
        await ctx.readStatements();
        if (!ctx.fin) return;
      }
      const v = ctx.fin.doc.values;
      v.investment_income = to;
      if (to !== "nier") tookAway(stash, "nier");
      // The other option's key is cleared, kept here until the page closes so
      // switching back restores it.
      const [drop, back] = to === "asset_portfolio" ? ["nier", "opening_assets.scale_to"] : ["opening_assets.scale_to", "nier"];
      if (v[drop] != null) stash[drop] = v[drop];
      v[drop] = null;
      if (v[back] == null && stash[back] != null) v[back] = stash[back];
      ctx.finChanged();
      drawAssets();
      ctx.drawStatements();
    };

    // rateRow is Rate: the standard source field, Value · Table… only; a
    // number written as a number, a table as {from_table: file}.
    const rateRow = (v) => {
      const file = tableOf(v.nier);
      const field = tableField(RATE, file || v.nier, (x) => {
        // (A table can land after the asset selection was changed.)
        if (ctx.income() !== "nier") { losePick("Rate", NOT_TAKEN); return; }
        if (lostAway(stash, "nier", "Rate")) return;
        v.nier = x === null || x === undefined || x === "" ? null : typeof x === "number" ? x : { from_table: String(x) };
        ctx.finChanged();
        if (!field.isConnected) drawAssets();
      }, { dir: dirname(ctx.fin.path), tableHref: tableHref("nier"), blankAs: "value" });
      const r = row("Rate", field, { key: "nier", note: "By projection year" });
      r.id = "field-nier";
      r.dataset.key = "nier"; // the field's table page (kit.js tableKeyOf)
      return r;
    };

    // nierByLine: a row per new-sales product this projection runs (linked
    // or new sales only), "<product> new sales: Same rate | Own rate", the
    // own rate beside it while Own rate, writing the statements'
    // nier_by_line (a plain number, P7).
    const nierByLine = (v) => {
      const sales = lines.filter((l) => l.new_business && !l.inforce && pm.included(l.name));
      const own = () => v.nier_by_line || {};
      const setOwn = (n, rate) => {
        const x = { ...own() };
        if (rate === null) delete x[n];
        else x[n] = rate;
        v.nier_by_line = Object.keys(x).length ? x : null;
        ctx.finChanged();
      };
      return sales.map((l) => {
        const has = own()[l.name] != null;
        const r = row((l.new_sales_of || l.name) + " new sales", null, { key: "nier_by_line." + l.name });
        r.dataset.line = l.name;
        // (Left blank, there is no rate of its own: the same rate. The
        // loader takes the product's entry left out, statements.go
        // nier_by_line.)
        const was = own()[l.name] ?? null;
        const put = typing((x) => setOwn(l.name, x), () => setOwn(l.name, was));
        const box = sourceField({ name: l.name + "'s own rate", value: has ? decimalText(own()[l.name]) : "", unit: "per year",
          onValue: (t) => {
            const x = num(t);
            const err = r.querySelector("[data-row-err]");
            box.classList.toggle("err", Number.isNaN(x));
            err.textContent = Number.isNaN(x) ? `Must be a number — you typed ${t.trim()}` : "";
            put(x);
          } });
        box.input.setAttribute("data-nier", l.name);
        box.classList.toggle("hidden", !has);
        const pick = (mine) => {
          box.classList.toggle("hidden", !mine);
          if (!mine) { box.input.value = ""; box.classList.remove("linked"); setOwn(l.name, null); } else box.input.focus();
        };
        const tog = segmented(l.name + " earns", [{ value: false, label: "Same rate", attrs: { "data-earns": "projection" } },
          { value: true, label: "Own rate", attrs: { "data-earns": "own" } }], has, pick);
        r.append(h("span", { class: "kpair" }, tog, box));
        return r;
      });
    };

    // ---- Portfolio: the portfolios pooled, the reinvestment ---------------
    // The run file's list; empty pools every complete one, so a selection
    // is never left empty (18a's error says why).
    const assetErr = h("div", { class: "gnote", id: "portfolios-error", role: "alert" });
    let assetList = null;
    // Under an entity or a block the portfolios are the selection's (the
    // server's), listed read only.
    const scopedPorts = () => sel.scopedPorts();
    const pListed = (n) => (scopedPorts() ? scopedPorts().includes(n) : !(rv.portfolios && rv.portfolios.length) || rv.portfolios.includes(n));
    const pIncluded = (p) => p.complete && pListed(p.name);
    const holdingsOf = (p) => (p ? (p.bonds || 0) + (p.external || 0) : 0);
    const setPortfolios = (names) => {
      const all = assetList.portfolios.filter((p) => p.complete).map((p) => p.name);
      const cur = all.filter((n) => names.includes(n));
      if (!cur.length) {
        assetErr.textContent = "Investment income comes from the asset portfolios, so at least one must stay ticked.";
        return false;
      }
      assetErr.textContent = "";
      rv.portfolios = cur.length === all.length && assetList.portfolios.every((p) => p.complete) ? [] : cur;
      pm.touch("run");
      return true;
    };
    const portfoliosGroup = () => {
      const ps = assetList.portfolios;
      const included = () => ps.filter(pIncluded).map((p) => p.name);
      let rows, under = null;
      if (scopedPorts()) {
        // An entity or a block: its portfolios, read only, each leading to
        // its page.
        const sp = sel.scope.portfolios || [];
        rows = sp.map((p) => {
          const n = holdingsOf(ps.find((x) => x.name === p.name));
          const small = "From " + p.from + (n ? " · " + plural(n, "holding") : "");
          const href = "#/portfolio/" + encodeURIComponent(p.name);
          const r = routeShown(href) ? linkRow({ label: p.name, small, href, name: p.name }) : row(p.name, null, { note: small });
          r.dataset.scopePortfolio = p.name;
          return r;
        });
        if (!sp.length) {
          rows = [mutedRow("The selection brings in no portfolios.", "")];
          rows[0].id = "scope-portfolios";
        }
      } else if (!ps.length) {
        rows = [mutedRow("The model has no asset portfolios.", "Assets › Portfolios and assumptions", routeShown("#/assets/portfolios") ? "#/assets/portfolios" : null)];
      } else {
        // Everything or Custom: a switch each (on: pooled); an incomplete
        // one dim, off and disabled, why as its title.
        rows = ps.map((p) => {
          const sw = switchInput("Include " + p.name, pIncluded(p), (on) => {
            const next = on ? [...included(), p.name] : included().filter((n) => n !== p.name);
            if (!setPortfolios(next)) sw.querySelector("input").checked = true;
            drawAssets();
          });
          if (!p.complete) sw.querySelector("input").disabled = true;
          const r = row(p.name, sw, { key: p.name, dim: !p.complete, note: p.complete ? plural(holdingsOf(p), "holding") : "Incomplete: left out of runs" });
          r.dataset.portfolio = p.name;
          if (!p.complete) r.title = p.incomplete + ": left out of runs";
          return r;
        });
        // Tick by tag: links under the group.
        const tags = assetList.tags || [];
        if (tags.length) under = h("div", { class: "gnote tagticks", id: "portfolio-tags" }, h("span", { text: "Tick by tag:" }), tags.map((t) => {
          const tagged = ps.filter((p) => p.tags.includes(t) && p.complete);
          const all = tagged.length > 0 && tagged.every(pIncluded);
          return button((all ? "untick " : "tick ") + t, () => {
            const names = all ? included().filter((n) => !tagged.some((p) => p.name === n)) : [...new Set([...included(), ...tagged.map((p) => p.name)])];
            setPortfolios(names);
            drawAssets();
          }, "link small" + (all ? " on" : ""), { "data-tag": t });
        }));
      }
      const g = kgroup("Portfolios", ...rows);
      g.id = "field-portfolios";
      g.append(...[under, assetErr].filter(Boolean));
      return g;
    };
    const reinvestGroup = () => {
      const ss = assetList.strategies;
      const cur = rv.strategy && rv.strategy !== "none" ? rv.strategy : "none";
      let strategy;
      if (ss.length) {
        const opts = [["none", "None (hold, keep cash in cash)"], ...ss.map((x) => [x.name, `${x.name}: ${x.text}`])];
        if (cur !== "none" && !ss.some((x) => x.name === cur)) opts.push([cur, cur + " (not in the model)"]);
        const dd = dropdown("Reinvestment strategy", opts, cur, (x) => { rv.strategy = x === "none" ? null : x; pm.touch("run"); });
        dd.id = "strategy-select";
        strategy = row("Reinvestment strategy", dd, { key: "strategy" });
      } else {
        const href = "#/assets/strategies";
        strategy = mutedRow("Reinvestment strategy", "None. Add one in Assets › Reinvestment strategies", routeShown(href) ? href : null);
      }
      strategy.id = "field-strategy";
      const v = ctx.fin.doc.values;
      const scale = row("Scale opening assets", segmented("Scale opening assets", [["none", "No"], ["liabilities", "To reserves"], ["liabilities_plus_surplus", "To reserves plus surplus"]],
        v["opening_assets.scale_to"] || "none", (x) => { v["opening_assets.scale_to"] = x === "none" ? null : x; ctx.finChanged(); }), { key: "opening_assets.scale_to" });
      scale.id = "field-opening_assets.scale_to";
      return kgroup("Reinvestment", strategy, scale);
    };
    // portfolioNote: "2 portfolios, 340 holdings. New sales share the
    // portfolio." then Edit portfolios and Edit strategy.
    const portfolioNote = () => {
      const ps = assetList.portfolios.filter(pIncluded);
      const holdings = ps.reduce((a, p) => a + holdingsOf(p), 0);
      const sales = lines.some((l) => l.new_business && !l.inforce && pm.included(l.name));
      return h("p", { class: "gnote pnote", id: "portfolio-note" }, `${plural(ps.length, "portfolio")}, ${plural(holdings, "holding")}.` + (sales ? " New sales share the portfolio." : ""),
        " ", assetsLink("#/assets/portfolios", "Edit portfolios"), " ", assetsLink(rv.strategy ? "#/strategy/" + encodeURIComponent(rv.strategy) : "#/assets/strategies", "Edit strategy"));
    };

    const drawAssets = async () => {
      const on = ctx.income();
      if (on === "asset_portfolio" && !assetList) assetList = await api.portfolios(true).catch(() => ({ portfolios: [], strategies: [], tags: [] }));
      tablePages.href = tableHref;
      tablePages.separate = true;
      if (ctx.finError) {
        // A statements file that cannot be read: the page's one red line.
        body.replaceChildren(fileNote(h("span", { id: "financials-error" }, `${basename(ctx.finPath())} cannot be read: ${ctx.finError}. `,
          shell.advanced ? button("Edit it as text", ctx.editFinancials, "link") : "Switch Advanced on to edit it as text.")));
        return;
      }
      const v = ctx.fin ? ctx.fin.doc.values : {};
      const pick = segmented("Asset selection", [{ value: "nier", label: "A fixed rate", attrs: { "data-income": "nier" } },
        { value: "asset_portfolio", label: "Portfolio", attrs: { "data-income": "asset_portfolio" } }], on || null, (x) => { if (x !== ctx.income()) choose(x); });
      const pickRow = row("Asset selection", pick, { key: "investment_income" });
      pickRow.id = "field-investment_income";
      const line = (id, text) => { const f = formula(text); if (id) f.id = id; return f; };
      const income = kgroup("Investment income", pickRow,
        !on ? line("asset-none", "Choosing one adds financial statements to this projection.") : null,
        on === "nier" ? [rateRow(v), ...nierByLine(v), line("", "Earned on the reserves, compounded monthly. No assets are projected.")] : null);
      if (on === "nier") income.id = "nier-by-line";
      body.replaceChildren(...[
        v.assets ? note("warn", `The financial statements file uses an older key, assets (${v.assets}): run actuarigo upgrade to move it.`) : null,
        income,
        on === "asset_portfolio" ? [portfoliosGroup(), reinvestGroup(), portfolioNote()] : null].flat().filter(Boolean));
      ctx.later();
    };
    ctx.drawAssets = drawAssets;
    return { draw: () => { drawAssets(); return [body]; } };
  },
});
