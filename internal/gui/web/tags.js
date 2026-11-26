// tags.js: tags as chips (labels for selection: a treaty, a legal entity),
// and the filter by tag the Assets and Liabilities lists share, the one
// pattern All sensitivities' filter uses: All and each tag, one at a time,
// kept per viewer, not drawn with fewer than two choices.

import { h, segmented } from "./ui.js";

// tagChips are an item's tags, as small grey tags.
export const tagChips = (tags) => (tags || []).map((t) => h("span", { class: "tag grey tagchip", "data-tag": t, text: t }));

// tagFilter(key, tags, counts, apply): the chips over a list; key names the
// viewer's kept choice, tags the tags offered, counts(tag) how many items
// carry one (null for All), apply(tag) shows the items carrying it ("all"
// for every item). Null when there are no tags to filter by.
export function tagFilter(key, tags, counts, apply) {
  if (!tags.length) return null;
  const get = () => { try { return localStorage.getItem(key) || "all"; } catch (e) { return "all"; } };
  const set = (v) => { try { localStorage.setItem(key, v); } catch (e) { /* not kept */ } };
  let current = get();
  if (current !== "all" && !tags.includes(current)) current = "all";
  const chips = segmented("Show by tag", ["all", ...tags].map((t) => ({ value: t, label: `${t === "all" ? "All" : t} ${counts(t === "all" ? null : t)}`, attrs: { "data-tag": t } })),
    current, (t) => { current = t; set(t); apply(t); }, { class: "tagfilter" });
  apply(current);
  return chips;
}

// tagsInput is a text box of tags, written "a, b"; onChange gets the list.
export function tagsInput(tags, onChange, attrs) {
  const inp = h("input", { type: "text", value: (tags || []).join(", "), placeholder: "treaty_a, reinsurer_a", "aria-label": "Tags", ...attrs,
    oninput: () => onChange(inp.value.split(/[\s,]+/).filter(Boolean)) });
  return inp;
}

// TAG is what a tag may hold.
export const TAG = /^[A-Za-z0-9_-]+$/;
