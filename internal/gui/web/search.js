// search.js: as-you-type search over a form's fields: each word of the
// query must appear in the field's name, help, section, feature or key.
// The form shows the matches (a match inside an off feature greyed, with a
// way to turn it on), the rail their counts, and highlight() marks the
// words. An empty query (Escape, ✕) shows everything again. The magnifier
// on the bar (globalsearch.js) matches with the same rule (words,
// matchesAll) on the server's index, whose field haystacks are the parts
// haystack() joins here.

import { h } from "./ui.js";

// words is a query's words, lower case.
export const words = (q) => String(q || "").trim().toLowerCase().split(/\s+/).filter(Boolean);

// matchesAll reports whether every word appears in a (lower case) haystack.
export const matchesAll = (ws, hay) => ws.every((w) => hay.includes(w));

export function searcher(schema) {
  const features = Object.fromEntries((schema.features || []).map((f) => [f.name, f]));
  const s = {
    query: "",
    words: [],
    set(q) {
      s.query = q.trim();
      s.words = words(s.query);
    },
    haystack(f) {
      const ft = f.feature && features[f.feature];
      return [f.name, f.label, f.help, f.section, f.key, f.terms, ft && ft.label, ...Object.values(f.names || {}),
        ...(f.item || []).map((i) => i.name)].filter(Boolean).join(" ").toLowerCase();
    },
    // match(fields) is the form's filter: null (no search) or a predicate.
    match() {
      if (!s.words.length) return null;
      return (f) => matchesAll(s.words, s.haystack(f));
    },
    matchFeature: (ft) => s.words.length && matchesAll(s.words, (ft.label + " " + ft.description).toLowerCase()),
    // highlight(text) marks the query's words in a text.
    highlight(text) {
      if (!s.words.length || !text) return text;
      const re = new RegExp("(" + s.words.map((w) => w.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")).join("|") + ")", "ig");
      const out = [];
      let last = 0;
      for (const m of String(text).matchAll(re)) {
        out.push(text.slice(last, m.index), h("mark", { text: m[0] }));
        last = m.index + m[0].length;
      }
      out.push(text.slice(last));
      return h("span", {}, out);
    },
  };
  return s;
}
