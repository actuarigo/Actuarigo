// treaties.js: a treaty file's treaties as the product page's Reinsurance
// section reads them (pages/reinsurance.js draws them): each treaty's
// share and band as written, the annuity view's one-line summaries, and
// the presets a new treaty starts from. A treaty is the page's value of one
// item of the file's treaties list (api.doc): its keys as the file writes
// them, a varying value (quota_share, the allowance, the rates) as a list
// of rules. The ladder's bands, the shares added up in each, what is
// over-full, the amounts held on one policy and the most kept are the
// engine's (api.reinsuranceCheck, internal/gui/reinsurancecheck.go): no
// band, share-sum or over-full arithmetic is done here. Nothing here reads
// the page or the server.

import { one, flat } from "./form.js";
import { NAME } from "./model.js";
import { pctText } from "./ui.js";

export const COINSURANCE = "coinsurance", MODCO = "modco", YRT = "yrt";

// ceding: a treaty that shares every cash flow (coinsurance, modco), not
// the death claims only (YRT).
export const ceding = (t) => t.form === COINSURANCE || t.form === MODCO;
const has = (v) => v !== undefined && v !== null && v !== "";
// numberOf is a treaty number as one value for every policy: a number as
// written, or its rule list's one value (UI03: every number of a treaty
// may be read per policy, a list of rules on the page); undefined when it
// varies by policy.
export const numberOf = (v) => {
  if (typeof v === "number") return v;
  const x = Array.isArray(v) ? one(v) : undefined;
  return typeof x === "number" ? x : undefined;
};
// shown is a treaty number in words, f its words for one value.
const shown = (v, f) => (numberOf(v) === undefined ? "by policy" : f(numberOf(v)));
// layered: a treaty with a band edge (excess_of_retention, layer_limit).
export const layered = (t) => has(t.excess_of_retention) || has(t.layer_limit);
export const lower = (t) => numberOf(t.excess_of_retention) ?? 0;
export const upper = (t) => numberOf(t.layer_limit) ?? Infinity;

// shareOf is the share of its band a treaty cedes: its quota share, all of
// it (1) for a treaty with an edge given none, 0 for one with neither;
// undefined when the share varies by policy (or is not a number).
export function shareOf(t) {
  if (!has(t.quota_share)) return layered(t) ? 1 : 0;
  const v = Array.isArray(t.quota_share) ? one(t.quota_share) : t.quota_share;
  return typeof v === "number" && isFinite(v) ? v : undefined;
}

// onRetained: a YRT treaty on what the coinsurance and modco treaties leave
// the company (applies_to_retained).
export const onRetained = (t) => t.form === YRT && t.applies_to_retained === true;

// label is a treaty's name on the bars: its reinsurer, else its name.
export const label = (t) => (has(t.reinsurer) ? String(t.reinsurer) : t.name || "treaty");

// amount writes an amount with thousands separators.
export const amount = (x) => (x === Infinity ? "no limit" : Number(x).toLocaleString("en-US", { maximumFractionDigits: 2 }));
// pct writes a share as a percentage ("80%", "2.5%").
export const pct = (x) => pctText(x);

// ---- words ------------------------------------------------------------

export const formWord = (f) => ({ coinsurance: "Coinsurance", modco: "Funds withheld", yrt: "YRT" })[f] || f || "No basis";

// rateWord is a modco rate in words: "4.25%", "the 10y rate + 0.25%".
export function rateWord(r) {
  if (r === undefined || r === null || r === "") return "";
  if (typeof r === "number") return pct(r);
  if (r.tenor === undefined) return pct(r.rate || 0);
  const scalar = r.scalar !== undefined && Number(r.scalar) !== 1 ? r.scalar + " × " : "";
  const spread = Number(r.spread || 0);
  return scalar + "the " + r.tenor + " rate" + (spread ? (spread > 0 ? " + " : " − ") + pct(Math.abs(spread)) : "");
}

// bandWord is a treaty's band in words ("" for the whole policy).
export function bandWord(t) {
  if (!layered(t)) return "";
  if (upper(t) === Infinity) return "from " + amount(lower(t));
  return "from " + amount(lower(t)) + " to " + amount(upper(t));
}

// summary is a treaty's one line: "Funds withheld with Reinsurer A · 80% ·
// from the valuation date · 2.5% ceding commission · 4.25% credited ·
// recapture 2036-12-31".
export function summary(t) {
  const s = shareOf(t);
  const parts = [formWord(t.form) + (has(t.reinsurer) ? " with " + t.reinsurer : ""),
    s === undefined ? "a share that varies by policy" : pct(s) + (layered(t) ? " of the band " + bandWord(t) : "")];
  if (onRetained(t)) parts.push("on what you keep");
  if (t.applies_to === "inforce_only") parts.push("in-force only");
  if (t.applies_to === "new_business_only") parts.push("new business only");
  if (t.applies_to_treaty_field === true) parts.push("records tagged with it");
  if (t.effective === "valuation_date") parts.push("from the valuation date");
  else if (has(t.effective)) parts.push("from " + t.effective);
  if (has(t.initial_ceding_commission_pct_of_ceded_reserve)) parts.push(shown(t.initial_ceding_commission_pct_of_ceded_reserve, pct) + " ceding commission");
  if (has(t.initial_ceding_commission)) parts.push(shown(t.initial_ceding_commission, amount) + " ceding commission per policy");
  if (t.form === MODCO && has(t.modco_rate)) parts.push(rateWord(t.modco_rate) + " credited");
  const allowance = Array.isArray(t.allowance_pct_of_premium_by_policy_year) ? one(t.allowance_pct_of_premium_by_policy_year) : undefined;
  if (Array.isArray(allowance) && allowance.length) parts.push("allowance " + allowance.map(pct).join(", "));
  if (has(t.recapture_after_policy_year)) parts.push("recapture after year " + shown(t.recapture_after_policy_year, String));
  if (has(t.recapture_date)) parts.push("recapture " + t.recapture_date);
  return parts.join(" · ");
}

// ---- new treaties -----------------------------------------------------

// newName is a treaty name from a stem, the first of stem_1, stem_2, …
// the file does not use.
export function newName(stem, taken) {
  const used = new Set(taken);
  for (let i = 1; ; i++) if (!used.has(stem + "_" + i)) return stem + "_" + i;
}

// nameStem is a reinsurer's name as part of a treaty name.
export const nameStem = (s) => String(s || "").trim().toLowerCase().replace(/[^a-z0-9]+/g, "_").replace(/^_+|_+$/g, "");

// nameError says what is wrong with a treaty's name, or "".
export function nameError(name, others) {
  if (!name) return "Give the treaty a name.";
  if (!NAME.test(name)) return "A name may use only letters, digits, _ and -.";
  if (others.includes(name)) return `Another treaty is called ${name}.`;
  return "";
}

const rates = (r) => [{ when: {}, value: { table: r.table || "", scalar: r.scalar ?? 1 } }];
// yrt is a new YRT treaty: nar the line's NAR basis to write (none: the
// default, no key).
const yrt = (name, share, r, nar, extra) => ({ name, form: YRT, ...(share === undefined ? {} : { quota_share: flat(share) }), ...extra, ...(nar ? { nar_basis: nar } : {}), rates: rates(r) });

// The presets' inputs (pages/reinsurance.js draws them): kind share,
// amount, rates (a table and a scalar), allowance (by policy year),
// modco_rate, or reinsurers (a list of {reinsurer, share, rates}, or with
// share_low and share_high). Every input starts blank; example is the gray
// text in a blank share box (a reinsurers input's, by key), never a value.
// The NAR basis is the line's (the section's picker), given to build as c.nar.
const SHARE = (key, name, example) => ({ key, name, kind: "share", example });
// blankAs is an input's value, or what its blank means (an input with
// blank: a blank coinsurance share cedes nothing, 0).
const blankAs = (v, key, blank) => (has(v[key]) ? v[key] : blank);
const REINSURER = { key: "reinsurer", name: "Reinsurer (optional)", kind: "text" };

// by gives a preset's treaties its reinsurer, when one is entered.
const by = (v, ts) => ts.map((t) => (has(v.reinsurer) && String(v.reinsurer).trim() ? order({ ...t, reinsurer: String(v.reinsurer).trim() }) : t));

// presets are the tiles of Add treaty, in order: each with the views it is
// offered in, the answer to "What does the reinsurer take?" it sits under
// (choice: yrt, coinsurance or modco) and its tile's words (tile: {title,
// line}; none: a link under the tiles, the retention cap), the forms its treaties take and whether one has a band edge
// (band: a deal's products must all take them), the chips naming what it sets, its inputs, a check of them
// (the words of what is wrong, or "": each value as it is entered; whether
// the treaties fit together is the engine's check), and the treaties it
// writes (build(values, {names, nar})). interview: the interview's answers it
// stands for (Change).
export const presets = [
  { id: "qs_yrt", title: "Quota share on YRT", desc: "The reinsurer takes a share of every policy's death claims, on YRT rates.", views: ["life"], forms: [YRT],
    choice: YRT, tile: { title: "A share", line: "Of every policy's claims." },
    chips: ["YRT", "All policies", "A share of the whole"],
    inputs: [REINSURER, SHARE("share", "Share ceded", 0.5), { key: "rates", name: "YRT rates", kind: "rates" }],
    build: (v, c) => by(v, [yrt(newName("quota_share", c.names), v.share, v.rates, c.nar)]) },
  { id: "yrt_excess", title: "YRT above a retention", desc: "You keep each life up to a retention; the reinsurer takes everything above it.", views: ["life"], forms: [YRT], band: true,
    choice: YRT, tile: { title: "Above a retention", line: "One reinsurer." },
    chips: ["YRT", "All policies", "Everything above a retention"],
    inputs: [REINSURER, { key: "retention", name: "Retention", kind: "amount", unit: "per life" }, { key: "rates", name: "YRT rates", kind: "rates" }],
    build: (v, c) => by(v, [yrt(newName("yrt_excess", c.names), undefined, v.rates, c.nar, { excess_of_retention: v.retention })]) },
  { id: "coins_qs", title: "Coinsurance quota share", desc: "The reinsurer takes a share of every cash flow and of the reserve, and pays an allowance.", views: ["life", "annuity"], forms: [COINSURANCE],
    title_annuity: "Quota share coinsurance",
    choice: COINSURANCE, tile: { title: "A share", line: "Of every policy, from issue." },
    chips: ["Coinsurance", "All policies", "From issue"],
    inputs: [REINSURER, { ...SHARE("share", "Share ceded", "none"), blank: 0 }, { key: "allowance", name: "Allowance by policy year", kind: "allowance" }],
    build: (v, c) => by(v, [{ name: newName("coinsurance", c.names), form: COINSURANCE, quota_share: flat(blankAs(v, "share", 0)), allowance_pct_of_premium_by_policy_year: flat(v.allowance || []) }]) },
  { id: "coins_yrt", title: "Coinsurance + YRT on what you keep", desc: "Coinsure a share, then YRT above a retention on the part you keep (adds two treaties).", views: ["life"], forms: [COINSURANCE, YRT], band: true,
    choice: COINSURANCE, tile: { title: "A share, YRT on the rest", line: "Coinsure a share; YRT above a retention on what you keep." },
    chips: ["Coinsurance", "YRT on what you keep", "Everything above a retention"],
    inputs: [REINSURER, SHARE("share", "Share coinsured", 0.5), { key: "allowance", name: "Allowance by policy year", kind: "allowance" },
      { key: "retention", name: "Retention on what you keep", kind: "amount", unit: "per life" }, { key: "rates", name: "YRT rates", kind: "rates" }],
    build: (v, c) => {
      const coins = { name: newName("coinsurance", c.names), form: COINSURANCE, quota_share: flat(v.share), allowance_pct_of_premium_by_policy_year: flat(v.allowance || []) };
      return by(v, [coins, yrt(newName("yrt_excess", c.names), undefined, v.rates, c.nar, { excess_of_retention: v.retention, applies_to_retained: true })]);
    } },
  { id: "pool", title: "Excess pool", desc: "Everything above a retention, split between several reinsurers, each on its own YRT rates.", views: ["life"], forms: [YRT], band: true,
    choice: YRT, tile: { title: "Excess pool", line: "Several reinsurers above a retention." },
    chips: ["YRT", "All policies", "Everything above a retention", "Several reinsurers"],
    inputs: [{ key: "retention", name: "Retention", kind: "amount", unit: "per life" },
      { key: "reinsurers", name: "Reinsurers", kind: "reinsurers", example: { share: 0.5 } }],
    check: (v) => shareCheck((v.reinsurers || []).map((r) => r.share), "The reinsurers' shares"),
    build: (v, c) => {
      const names = [...c.names];
      return (v.reinsurers || []).map((r) => {
        const t = yrt(newName("pool" + (nameStem(r.reinsurer) ? "_" + nameStem(r.reinsurer) : ""), names), r.share, r.rates || {}, c.nar, { excess_of_retention: v.retention });
        if (has(r.reinsurer)) t.reinsurer = String(r.reinsurer).trim();
        names.push(t.name);
        return order(t);
      });
    } },
  { id: "cap", title: "Retention cap", desc: "Keep a share of every policy up to a limit on one life; the reinsurers take the rest.", views: ["life"], forms: [YRT], band: true,
    choice: YRT,
    chips: ["YRT", "All policies", "A share of a band", "Several reinsurers"],
    inputs: [SHARE("kept", "Your share", 0.1), { key: "most", name: "Your most per life", kind: "amount", unit: "per life" },
      { key: "reinsurers", name: "Reinsurers", kind: "reinsurers", bands: true, example: { share_low: 0.4, share_high: 0.45 } }],
    check: (v) => {
      const k = Number(v.kept);
      if (has(v.kept) && !(k > 0 && k < 1)) return "Your share is between 0 and 1.";
      return shareCheck((v.reinsurers || []).flatMap((r) => [r.share_low, r.share_high]), "The reinsurers' shares");
    },
    note: (v) => (Number(v.kept) > 0 && Number(v.most) > 0 ? `The band's limit: ${amount(capLimit(v))} (your most ÷ your share).` : ""),
    build: (v, c) => {
      const limit = capLimit(v), names = [...c.names], out = [];
      for (const [band, key, edge] of [["low", "share_low", { layer_limit: limit }], ["high", "share_high", { excess_of_retention: limit }]]) {
        (v.reinsurers || []).forEach((r, i) => {
          const stem = "cap_" + (nameStem(r.reinsurer) || String.fromCharCode(97 + i)) + "_" + band;
          const t = yrt(names.includes(stem) ? newName(stem, names) : stem, r[key], r.rates || {}, c.nar, edge);
          if (has(r.reinsurer)) t.reinsurer = String(r.reinsurer).trim();
          names.push(t.name);
          out.push(order(t));
        });
      }
      return out;
    } },
  { id: "fw_block", title: "Funds withheld block deal", desc: "An in-force block ceded on the valuation date; you keep the reserve and credit the reinsurer interest on it.", views: ["life", "annuity"], forms: [MODCO],
    choice: MODCO, tile: { title: "In-force block", line: "Ceded on the valuation date; you keep the reserve and credit the reinsurer interest on it." },
    chips: ["Modco / funds withheld", "In-force only", "Takes effect on the valuation date", "Commission as % of ceded reserve"],
    inputs: [REINSURER, SHARE("share", "Share ceded", 0.5), { key: "modco_rate", name: "Interest credited", kind: "modco_rate" },
      { key: "commission", name: "Ceding commission", kind: "share", unit: "share of ceded reserve" }, { key: "allowance", name: "Allowance by policy year (optional)", kind: "allowance" }],
    build: (v, c) => by(v, [{ name: newName("funds_withheld", c.names), form: MODCO, quota_share: flat(v.share), allowance_pct_of_premium_by_policy_year: flat(v.allowance || []),
      modco_rate: v.modco_rate, effective: "valuation_date", initial_ceding_commission_pct_of_ceded_reserve: v.commission, applies_to: "inforce_only" }]) },
  { id: "coins_block", title: "Coinsurance block deal", desc: "An in-force block coinsured on the valuation date: you pay the ceded reserve and receive a ceding commission.", views: ["life", "annuity"], forms: [COINSURANCE],
    choice: COINSURANCE, tile: { title: "In-force block", line: "Ceded on the valuation date, with a ceding commission." },
    chips: ["Coinsurance", "In-force only", "Takes effect on the valuation date", "Commission as % of ceded reserve"],
    inputs: [REINSURER, SHARE("share", "Share ceded", 0.5), { key: "commission", name: "Ceding commission", kind: "share", unit: "share of ceded reserve" },
      { key: "allowance", name: "Allowance by policy year (optional)", kind: "allowance" }],
    build: (v, c) => by(v, [{ name: newName("coinsurance_block", c.names), form: COINSURANCE, quota_share: flat(v.share), allowance_pct_of_premium_by_policy_year: flat(v.allowance || []),
      effective: "valuation_date", initial_ceding_commission_pct_of_ceded_reserve: v.commission, applies_to: "inforce_only" }]) },
];

// capLimit is a retention cap's band edge: your most ÷ your share.
const capLimit = (v) => Math.round((Number(v.most) / Number(v.kept)) * 1e6) / 1e6;

// shareCheck says when values are not shares; "" when each is one (a blank
// one is missing, not wrong: missingInputs names it).
function shareCheck(shares, what) {
  return shares.some((s) => has(s) && isNaN(Number(s)) || Number(s) < 0 || Number(s) > 1) ? what + " are each a share from 0 to 1." : "";
}

// order writes a treaty's keys in the order the file lists them: name,
// form, reinsurer, then the rest.
function order(t) {
  const { name, form, reinsurer, ...rest } = t;
  return { name, form, ...(reinsurer === undefined ? {} : { reinsurer }), ...rest };
}

// CHOICES are the answers to Add treaty's "What does the reinsurer take?",
// by view: an annuity has no death claims to cede on their own.
const ALL_CHOICES = [[YRT, "Death claims (YRT)"], [COINSURANCE, "Whole policy (coinsurance)"], [MODCO, "Whole policy, you keep assets (modco/FW)"]];
export const choicesFor = (view) => ALL_CHOICES.filter(([c]) => view === "life" || c !== YRT);

// presetsFor are the tiles of a view, with their titles there.
export const presetsFor = (view) => presets.filter((p) => p.views.includes(view)).map((p) => ({ ...p, title: (view === "annuity" && p.title_annuity) || p.title }));

// missingInputs names a preset's inputs not filled in yet (an input whose
// blank means a value, blank, is never missing).
export function missingInputs(p, v) {
  const out = [];
  for (const i of p.inputs) {
    const x = v[i.key];
    if (/optional/.test(i.name) || i.blank !== undefined) continue;
    const shares = (r) => (i.bands ? [r.share_low, r.share_high] : [r.share]);
    if (i.kind === "rates" ? !(x && has(x.table)) : i.kind === "reinsurers" ? !(x || []).length || x.some((r) => !(r.rates && has(r.rates.table)) || !shares(r).every(has)) : i.kind === "allowance" ? false : !has(x)) out.push(i.name);
  }
  return out;
}

// ---- deals --------------------------------------------------------------

// A deal (SPEC_47) is a treaty file with a deal: name, named by several
// products. Its products are {line, product, view}: view life when the
// product takes YRT, else annuity.

// dealView is the view a deal's treaties are edited in: life when every
// product is, else annuity (no YRT, no retention or band).
export const dealView = (products) => (products.every((p) => p.view === "life") ? "life" : "annuity");

// DEAL_ANNUITY_NOTE is why a deal with an annuity product offers no YRT.
export const DEAL_ANNUITY_NOTE = "YRT and retentions aren't offered because the deal includes an annuity product, which has no face amount. Add those to a life product on its own.";

// offered reports whether a preset can go in a deal of products, each
// product's reinsurance entry (the schema's reinsurance_products) in infos.
export const offered = (p, infos) => infos.every((i) => (p.forms || []).every((f) => (i.forms || []).includes(f)) && (!p.band || i.takes_retention));

// takesTreaty reports whether a product (its reinsurance entry) can take
// a treaty: its form, and any band edge on its face.
export const takesTreaty = (info, t) => (info.forms || []).includes(t.form) && (!layered(t) || !!info.takes_retention);

// coversWord is the deal's line under the tick list: "Covers 3 products:
// life and annuity".
export function coversWord(products) {
  const kinds = [...new Set(products.map((p) => p.view))].sort((a, b) => (a === "life" ? -1 : b === "life" ? 1 : 0));
  return `Covers ${products.length} product${products.length === 1 ? "" : "s"}: ${kinds.join(" and ")}`;
}

// dealSlug is a deal's file name from its name: closed_block_2026.
export const dealSlug = (name) => nameStem(name);

// mostCommon is the value given most often, compared as written (ties:
// prefer when it is among them, else the first).
export function mostCommon(values, prefer) {
  const n = new Map();
  for (const v of values) {
    const k = JSON.stringify(v);
    n.set(k, (n.get(k) || 0) + 1);
  }
  let best = values[0], most = 0;
  for (const v of values) {
    const c = n.get(JSON.stringify(v));
    if (c > most) { best = v; most = c; }
  }
  return prefer !== undefined && n.get(JSON.stringify(prefer)) === most ? prefer : best;
}

// splitAllowance is a deal's allowance from one per product ({line:
// vector}, in order): the most common in the deal file (default; ties:
// prefer, the file's value now, else the first) and the others as the
// products' overrides ({line: vector}, the lines that differ).
export function splitAllowance(byLine, order, prefer) {
  const vals = order.map((l) => byLine[l] || []);
  const dflt = mostCommon(vals, prefer);
  const overrides = {};
  order.forEach((l, i) => { if (JSON.stringify(vals[i]) !== JSON.stringify(dflt)) overrides[l] = vals[i]; });
  return { default: dflt, overrides };
}

// countWord is "both" for two, "all three" (four, …) for more.
export const countWord = (n) => (n === 2 ? "both" : "all " + (["", "one", "two", "three", "four", "five", "six", "seven", "eight", "nine", "ten"][n] || n));

// andList joins names: "a", "a and b", "a, b and c".
export const andList = (xs) => (xs.length < 2 ? xs.join("") : xs.slice(0, -1).join(", ") + " and " + xs[xs.length - 1]);
