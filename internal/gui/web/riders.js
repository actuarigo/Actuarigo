// riders.js: a rider's rate (SPEC_V9, kind v_rider_rate): its table file
// and scale and, for a premium rate per 1,000, the rate used: at the
// attained age, repriced each year, or at the issue age, level
// (by_issue_age: level). The value is the YAML's {table, scalar,
// by_issue_age}; inside a varies-by rule like any value.

import { h, field, register, segmented, fill, clone } from "./ui.js";
import { kgroup, listRows, readback, row } from "./kit.js";
import { itemKit, itemMenu, uniqueName, policies } from "./itempage.js";
import { registerEditor, flat } from "./form.js";
import { askKind } from "./lists.js";
import { api } from "./api.js";
import { alsoSet } from "./alsoset.js";

register("v_rider_rate", (def, value, onChange, ctx) => {
  const v = value && typeof value === "object" && !("$yaml" in value) ? { ...value } : {};
  const emit = () => {
    const out = { ...v };
    if (out.scalar === undefined || out.scalar === null || out.scalar === "") delete out.scalar;
    if (!out.by_issue_age) delete out.by_issue_age;
    onChange(out);
  };
  const premium = /premium_per_1000$/.test(def.key || "");
  return h("div", { class: "riderrate", "data-rider-rate": def.key },
    h("label", { class: "row small" }, h("span", { class: "muted", text: "Table" }),
      field({ key: def.key + ".table", name: (def.name || "Rate") + " table", kind: "path" }, v.table || "", (p) => { v.table = p; emit(); }, ctx)),
    h("label", { class: "row small" }, h("span", { class: "muted", text: "Scale" }),
      field({ key: def.key + ".scalar", name: (def.name || "Rate") + " scale", kind: "number" }, v.scalar ?? "", (x) => { v.scalar = x; emit(); }, ctx),
      h("span", { class: "muted small", text: "× table (blank: 1)" })),
    premium ? h("div", { class: "row small" }, h("span", { class: "muted", text: "Rate used" }),
      segmented("Rate used", [["attained", "Attained age, each year"], ["level", "Issue age, level"]], v.by_issue_age === "level" ? "level" : "attained",
        (x) => { v.by_issue_age = x === "level" ? "level" : undefined; emit(); })) : null);
});

// ---- the Riders page (UI01_4c) ---------------------------------------------
//
// #/product/<line>/riders, the layout's widgetRiders (a groups widget under
// the section's master switch): one list row per rider (its name; its kind
// and basis in words, the loader's, describeRider's summary; the policies
// holding it, from the in-force summary's rider codes), Add rider (its
// kind asked first), then the read-back. A rider's sub-page (riders/<n>):
// Identity (name, kind, life covered), Claims (the kind's rate and what it
// is per), Premium (charged as a rate per 1,000 or a share of the base
// premium; paid for, mode), Term, After a claim, Commission and expense
// (blank: as base), and its read-back (POST /api/describe). Duplicate and
// Remove are in the frame's ⋯ menu.


const NUMBER_WORDS = ["No", "One", "Two", "Three", "Four", "Five", "Six", "Seven", "Eight", "Nine", "Ten"];
const countWord = (n) => NUMBER_WORDS[n] || String(n);

// heldOf is how many policies hold a rider (null: no in-force file read).
const heldOf = (ctx, name) => {
  const s = ctx.summary;
  if (!s || !s.records) return null;
  return ((s.held_by || {}).riders || {})[name] || 0;
};

// describeItem fills el with an item's words: fn(r) with the loader's
// answer for item i.
function describeItem(ctx, key, item, i, fn) {
  api.describe(ctx.product || "", key, item, i, ctx.docPath).then((r) => { if (r) fn(r); }).catch(() => {});
}

function ridersPage(f, value, onChange, ctx) {
  const items = Array.isArray(value) ? clone(value) : [];
  const href = (n) => (ctx.subHref ? ctx.subHref("riders", n === undefined ? "" : String(n)) : "#");
  const emit = (again) => {
    onChange(clone(items));
    if (again && ctx.form && ctx.form.redraw) ctx.form.redraw();
  };
  const n = /^\d+$/.test(ctx.sub || "") ? Number(ctx.sub) : -1;
  if (n >= 0 && items[n]) return riderPage(f, items, n, ctx, emit, href);
  if (ctx.frameMenu) ctx.frameMenu(null);
  const add = async () => {
    const kf = (f.item || []).find((g) => g.key === "kind");
    const k = await askKind(kf, "Add rider");
    if (k === undefined) return;
    const word = { accidental_death: "ADB", term: "TERM", claim_cost: "WAIVER", accelerated_ci: "CI" }[k] || "RIDER";
    items.push({ name: uniqueName(items, word), kind: k });
    emit(false);
    location.hash = href(items.length - 1);
  };
  const list = listRows({ name: f.key, addLabel: "Add rider", onAdd: add,
    items: items.map((it, i) => { const c = heldOf(ctx, it.name); return { name: it.name || "Rider " + (i + 1), line: "", state: c === null ? "" : policies(c), href: href(i) }; }) });
  // Each row's line: the rider's kind and basis, the loader's words.
  items.forEach((it, i) => describeItem(ctx, f.key, it, i, (r) => {
    const row = list.querySelectorAll("a.row")[i];
    if (!row) return;
    const lbl = row.querySelector(".lbl");
    let sm = lbl.querySelector("small");
    if (!sm) lbl.append((sm = h("small")));
    sm.textContent = r.summary || (r.errors || []).map((e) => e.message).join("; ");
  }));
  const words = readback();
  words.dataset.readback = "riders";
  fill(words, ridersWords(items, ctx));
  return h("div", { class: "kriders", "data-riders": String(items.length) }, h2group("Riders", list), items.length ? kgroup("Read-back", words) : null);
}

// h2group is a group whose box is a list (listRows is its own box).
export const h2group = (heading, list) => h("section", { class: "kgroup", "data-group": heading }, h("div", { class: "gh", text: heading }), list);

// ridersWords is the page's read-back: the riders and the policies holding
// each.
function ridersWords(items, ctx) {
  const named = items.map((it) => { const c = heldOf(ctx, it.name); return { name: it.name || "a rider", n: c }; });
  const one = (x, first) => [strong(x.name), x.n === null ? "" : x.n ? ` on ${first ? policies(x.n) : Number(x.n).toLocaleString("en-US")}` : " on no policy"];
  const parts = [`${countWord(items.length)} rider${items.length === 1 ? "" : "s"}: `];
  named.forEach((x, i) => {
    if (i > 0) parts.push(i === named.length - 1 ? " and " : ", ");
    parts.push(...one(x, i === 0));
  });
  parts.push(", matched by the in-force file's rider codes. " + (items.length === 1 ? "Its premiums and claims are" : "Their premiums and claims are") + " added to the base policy's.");
  return parts;
}

const strong = (t) => h("strong", { text: t });

// riderPage is one rider's sub-page.
function riderPage(f, items, n, ctx, emit, back) {
  const it = items[n];
  itemMenu({ ctx, items, n, noun: "rider", emit, href: back, back: back(), removeText: "Policies whose in-force code is matched to it then hold no rider until matched again. It is removed from the file when you save." });
  const words = readback();
  words.dataset.readback = "rider";
  let timer = 0;
  const describe = () => describeItem(ctx, f.key, it, n, (r) => {
    fill(words, r.text || "The rider reads back here once it is complete.", ...(r.errors || []).map((e) => h("div", { class: "errtext", text: e.message })));
    words.classList.toggle("pending", !r.text);
  });
  const K = itemKit(f.item || [], it, { ...ctx, sensIndex: n, sensItem: f.key + "[" + n + "]" }, (again) => { emit(again); clearTimeout(timer); timer = setTimeout(describe, 150); });
  // Premium: a rate per 1,000 or a share of the base premium (picking one
  // clears the other).
  const share = K.given("premium_pct_of_base_premium") && !K.given("premium_per_1000");
  // On a sensitivity's page, Base first: the base rider's way (SN2b §2).
  const bs = K.base;
  const CH = [["rate", "A rate per 1,000"], ["share", "A share of the base premium"]];
  const bShare = bs ? bs.premium_pct_of_base_premium != null && bs.premium_per_1000 == null : false;
  const chSens = bs && ctx.sensPart ? ctx.sensPart(f.key + "[" + n + "].charged_as", bShare ? "share" : "rate", share ? "share" : "rate", () => {
    for (const k of ["premium_per_1000", "premium_mode", "premium_pct_of_base_premium"]) { if (bs[k] === undefined) delete it[k]; else it[k] = JSON.parse(JSON.stringify(bs[k])); }
    emit(true);
  }, bShare ? CH[1][1] : CH[0][1]) : null;
  const charged = row("Charged as", segmented("Charged as", CH, share ? "share" : "rate", (v) => {
    if (v === "share") { delete it.premium_per_1000; delete it.premium_mode; if (!K.given("premium_pct_of_base_premium")) it.premium_pct_of_base_premium = flat(0); }
    else delete it.premium_pct_of_base_premium;
    emit(true);
  }, { sensitivity: chSens }), { key: "charged_as" });
  const groups = [
    kgroup("", ...K.rows(["name", "kind", "life"], {
      name: { note: "The in-force file's rider codes are matched to this", onText: () => ctx.retitle && ctx.retitle() },
      kind: { dropdown: true }, life: {} })),
    kgroup("Claims", ...K.rows(["claim_rate", "claim_cost_per_1000", "incidence", "acceleration", "mortality", "benefit_basis"],
      { mortality: { note: "Blank: the base's mortality on the second life" } })),
    kgroup("Premium", charged, ...K.rows(share ? ["premium_pct_of_base_premium", "premium_years"] : ["premium_per_1000", "premium_years", "premium_mode"], {
      premium_per_1000: { rateUsed: true, unit: "per 1,000" }, premium_years: { placeholder: "as long as it covers" }, premium_mode: { dropdown: true } })),
    kgroup("Term", ...K.rows(["to_age", "term_years"], { to_age: { unit: "age", placeholder: "no limit" }, term_years: { placeholder: "no limit" } })),
    kgroup("After a claim", ...K.rows(["premiums_after_claim", "residual_death_benefit"])),
    kgroup("Commission and expense", ...K.rows(["commission_pct_of_premium", "expense_pct_of_premium"], {
      commission_pct_of_premium: { placeholder: "as base" }, expense_pct_of_premium: { placeholder: "as base" } })),
    kgroup("Read-back", words),
  ];
  setTimeout(describe, 0);
  const page = h("div", { class: "krider", "data-rider": it.name || "", "data-kind": it.kind || "" }, groups.filter(Boolean));
  // Keys the rider holds that its page does not draw (another kind's).
  const drawn = new Set([...page.querySelectorAll("[data-row]")].map((r) => r.dataset.row.split(".")[0]));
  const also = alsoSet({ value: it, drawn, schema: f.item || [], advanced: ctx.advanced, product: ctx.product });
  if (also) page.lastElementChild.before(kgroup("Also set in the file", h("div", { class: "row" }, also)));
  return page;
}

registerEditor("riders", ridersPage);
