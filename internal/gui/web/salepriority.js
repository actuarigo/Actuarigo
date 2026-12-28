// salepriority.js: a portfolio's sale priority (sale_priority: rules by
// holding, each a tier, 1 sold first, or never) on the kit, drawn alike
// on the portfolio page and a stress's (SN3a §2.2): its list of rules as
// the riders' list is (kit.js listRows: one row per rule, the holdings it
// applies to and its tier; Add rule), each rule a sub-page (sales/<n>,
// its section listed) of kit rows (itempage.js itemKit): one source field
// per holding condition (kind, rating, sector, portfolio, statement
// schedule, an attribute the rule reads; blank: any) and the tier. On a
// sensitivity's page every row of a base rule is on Base until changed
// (form.js partSens); a changed rule makes the list the sensitivity's own
// (a list replaces the base's whole), said once, and Base in the frame's
// ⋯ menu puts the base's back. The help is the label's tooltip, never a
// paragraph.

import { h, clone, num } from "./ui.js";
import { listRows } from "./kit.js";
import { itemKit, itemMenu } from "./itempage.js";
import { registerEditor, same } from "./form.js";
import { h2group } from "./riders.js";

const given = (x) => x !== undefined && x !== null && x !== "";

// dimsOf are the conditions a rule's page offers: the holding keys, then
// the attributes the rules read.
const dimsOf = (ctx, rules) => {
  const keys = [...((ctx.schema && ctx.schema.holding_rule_dims) || [])];
  for (const r of rules) for (const k of Object.keys((r && r.when) || {})) if (!keys.includes(k)) keys.push(k);
  return keys;
};
const dimName = (ctx, k) => ((((ctx.schema || {}).holding_rule_dim_fields || {})[k]) || {}).name || k;

// ruleWords is a rule in words: the holdings it applies to ("Kind
// mortgages · Rating AAA, AA"), or every other holding (no condition).
export function ruleWords(rule, ctx, last) {
  const w = Object.entries((rule && rule.when) || {}).filter(([, v]) => given(v) && !(Array.isArray(v) && !v.length));
  if (!w.length) return last ? "Every other holding" : "Every holding";
  return w.map(([k, v]) => dimName(ctx, k) + " " + (Array.isArray(v) ? v.join(", ") : v)).join(" · ");
}
const tierWords = (v) => (v === "never" ? "Never sold" : given(v) ? "Tier " + v : "");

// itemOf is a rule as its page's item (each condition its values joined,
// the tier as text); ruleOf the item back as the rule.
const itemOf = (rule) => {
  const it = {};
  for (const [k, v] of Object.entries((rule && rule.when) || {})) if (given(v)) it[k] = Array.isArray(v) ? v.join(", ") : String(v);
  if (rule && given(rule.value)) it.value = String(rule.value);
  return it;
};
const ruleOf = (it, dims) => {
  const when = {};
  for (const k of dims) if (given(it[k])) when[k] = String(it[k]).split(",").map((x) => x.trim()).filter(Boolean);
  const t = String(it.value ?? "").trim();
  return { when, value: t === "" ? null : /^\d+$/.test(t) ? num(t) : t };
};

function salePriority(f, value, onChange, ctx) {
  const rules = Array.isArray(value) ? clone(value) : [];
  const base = Array.isArray(ctx.sensBase) ? ctx.sensBase : null;
  const sec = ctx.section || "sales";
  const href = (n) => (ctx.subHref ? ctx.subHref(sec, n === undefined ? "" : String(n)) : "#");
  const emit = (again) => {
    onChange(rules.length ? clone(rules) : null);
    if (again && ctx.form && ctx.form.redraw) ctx.form.redraw();
  };
  const n = /^\d+$/.test(ctx.sub || "") ? Number(ctx.sub) : -1;
  if (n >= 0 && rules[n]) return rulePage(f, rules, n, ctx, emit, href, base);
  // One portfolio's sensitivity: a list it changes is its own whole, said
  // once; Base, in the frame's ⋯ menu, puts the base's back.
  const own = !!(ctx.sensPart && base && !same(rules, base));
  if (ctx.frameMenu) ctx.frameMenu(own ? [{ label: "Base: the base's sale priority", run: () => ctx.form.sensRevert(f.key) }] : null);
  const last = (i) => i === rules.length - 1;
  // Add rule: a tier for some holdings, before the rule for every other
  // holding; its page opens to say which.
  const add = () => {
    const at = rules.length && !Object.keys(rules[rules.length - 1].when || {}).length ? rules.length - 1 : rules.length;
    rules.splice(at, 0, { when: {}, value: 1 });
    emit(false);
    location.hash = href(at);
  };
  const list = listRows({ name: f.key, addLabel: "Add rule", onAdd: add,
    items: rules.map((r, i) => ({ name: ruleWords(r, ctx, last(i) && rules.length > 1), line: "", state: tierWords(r.value), href: href(i) })) });
  return h("div", { class: "kgroups", "data-sale-priority": String(rules.length) },
    own ? h("p", { class: "muted small", "data-sens-list": "", text: "This sensitivity has its own sale priority." }) : null,
    h2group(f.name || "Sale priority", list));
}

// rulePage is one rule's sub-page: its conditions and its tier, each a
// kit row; Duplicate and Remove in the frame's ⋯ menu.
function rulePage(f, rules, n, ctx, emit, back, base) {
  const dims = dimsOf(ctx, [...rules, ...(base || [])]);
  const item = itemOf(rules[n]);
  itemMenu({ ctx, items: rules, n, noun: "rule", emit, href: back, back: back() });
  const schema = [...dims.map((k) => ({ key: k, name: dimName(ctx, k), kind: "text" })), { key: "value", name: "Tier", kind: "text" }];
  const K = itemKit(schema, item, { ...ctx, sensBase: base ? base.map(itemOf) : undefined, sensIndex: n, sensItem: f.key + "[" + n + "]" }, (again) => {
    rules[n] = ruleOf(item, dims);
    emit(again);
  });
  return h("div", { class: "kgroups", "data-sale-rule": String(n) },
    h2group("Holdings it applies to", h("div", { class: "group" }, ...K.rows(dims, Object.fromEntries(dims.map((k) => [k, { placeholder: "any" }]))))),
    h2group("Sold", h("div", { class: "group" }, ...K.rows(["value"], { value: { placeholder: "1, 2, … or never", note: "1 is sold first; never is never sold" } }))));
}

registerEditor("priority_rules", salePriority);
