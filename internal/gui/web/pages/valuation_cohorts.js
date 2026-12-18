// pages/valuation_cohorts.js: a valuation's Cohorts (IP2b), under Results,
// #/valuation/<name>/cohorts[?close=<date>][&entity=<e>&block=<b>]: the
// chosen close's cohorts as the server reads them from its files
// (valuation_cohorts.go). The Show line: the menu field of every block or
// one (valuation_chooser.js; its choice in the page's address, as on
// Results) and a search box narrowing the
// rows as the user types (search.js's one matching rule on the words the
// server gives each row); the table (the kit's amounts table, drawn in
// full: each row opens Results on its cohort), the line beneath it; then
// the table of reinsurance held. Every word and figure is the server's.
import { h } from "../ui.js";
import { kgroup, amountsTable } from "../kit.js";
import { words, matchesAll } from "../search.js";
import { closePage } from "./valuation_closepages.js";
import { choiceField, chooserLine, chosenIn } from "./valuation_chooser.js";

// The address's names for the block shown.
const SHOW = ["entity", "block"];

// typed is the search box's words: kept while the page is drawn again,
// for the valuation typedIn (another valuation's Cohorts starts empty).
let typed = "";
let typedIn = "";

// linesTable is a table's lines drawn under show (undefined: every line)
// and the search's words ws (only the lines the search reads: while a
// search is active no total is drawn, the page adding nothing up).
const linesTable = (t, show, ws) => {
  const lines = t.lines.filter((l) => (show === undefined || !l.shows || l.shows.includes(show)) && (!ws.length || (l.find && matchesAll(ws, l.find.toLowerCase()))));
  const table = amountsTable({ columns: t.columns, numeric: t.numeric, lines, method: false });
  // A row opens its page (its label's link) wherever it is clicked.
  for (const tr of table.querySelectorAll("tr[data-name]")) {
    const a = tr.querySelector("a[data-line-link]");
    if (a) tr.onclick = (e) => { if (!e.target.closest("a")) a.click(); };
  }
  return table;
};

closePage("cohorts", ({ data, name, query, go }) => {
  if (name !== typedIn) [typed, typedIn] = ["", name];
  if (data.empty) return h("p", { class: "muted", id: "cohorts-empty", text: data.empty });
  const show = chosenIn(data.choices, query, SHOW);
  const box = (...xs) => h("div", { class: "vbox" }, ...xs);
  const groups = [];
  let rows = null;
  if (data.table) {
    rows = h("div", { "data-cohorts": show }, linesTable(data.table, show, words(typed)));
    const search = h("input", { type: "search", value: typed, placeholder: data.search, "aria-label": data.search, "data-cohorts-search": "",
      oninput: () => { typed = search.value; rows.replaceChildren(linesTable(data.table, show, words(typed))); } });
    const f = data.foot;
    const foot = f ? h("p", { class: "vline", id: "cohorts-foot" }, f.text,
      f.term ? [" ", h("strong", { text: f.term }), " ", f.words, " ", h("a", { href: f.href, "data-cohorts-link": "", text: f.link }), f.after] : null) : null;
    groups.push(chooserLine({ id: "cohorts-show" }, data.show, choiceField("cohorts-block", data.show, data.choices || [], show, (v) => go(v)), search));
    groups.push(kgroup(data.table.heading, box(rows, foot)));
  }
  if (data.held) groups.push(kgroup(data.held.heading, box(h("div", { "data-cohorts-held": "" }, linesTable(data.held, undefined, [])))));
  return h("div", { class: "vresults", id: "valuation-cohorts" }, ...groups);
}, { keep: SHOW });
