// pages/valuation_disclosures.js: a valuation's Disclosures (IP2b), under
// Results, #/valuation/<name>/disclosures[?close=<date>][&entity=<e>
// [&block=<b>|&treaty=<t>]]: the "For" line (Results' chooser,
// valuation_chooser.js: a legal entity, one of its blocks or a treaty of
// reinsurance held; its choice in the page's address, as on Results) and,
// for what it names, the chosen close's tables as the server reads them
// from its files (valuation_cohorts.go), each a group of its own drawn as
// a statement's tables are (valuation_results.js). Every word and figure
// is the server's.
import { h } from "../ui.js";
import { closePage } from "./valuation_closepages.js";
import { choiceField, chooserLine, chosenIn } from "./valuation_chooser.js";
import { statementGroups } from "./valuation_results.js";

// The address's names for what the page shows.
const FOR = ["entity", "block", "treaty"];

closePage("disclosures", ({ data, query, go }) => {
  if (data.empty) return h("p", { class: "muted", id: "disclosures-empty", text: data.empty });
  const views = data.views || [];
  if (!views.length) return null;
  // The choice the address names; else its entity's; else the first.
  const key = chosenIn(data.choices, query, FOR) || chosenIn(data.choices, new URLSearchParams({ entity: query.get("entity") || "" }), FOR);
  const v = views.find((x) => x.key === key) || views[0];
  const chooser = chooserLine({ id: "disclosures-chooser" }, data.for, choiceField("disclosures-for", data.for, data.choices || [], v.key, (x) => go(x === views[0].key ? "" : x)));
  return h("div", { class: "vresults", id: "valuation-disclosures", "data-for": v.key }, chooser,
    v.empty ? h("p", { class: "muted", "data-disclosures-empty": "", text: v.empty }) : statementGroups({ tables: v.tables }));
}, { keep: FOR });
