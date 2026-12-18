// pages/tables.js: the Tables view (CL4b item 4, P26): the table browser
// (kit.js tableBrowser) filling the page with no input behind it: This
// model (its tables by tag, a blank tag filled from its folder, where each
// is used; Add CSV files… copies one in) and the Library (by
// tag), opening on This model. A model's table opens on its table page to
// change it once for every place that uses it; a library table is read
// only here and Add to this model copies it into the model's tables/
// folder. One page, two ways in: Liabilities › Tables and Assets ›
// Tables (menus.go); with no model open no menu offers it (the start
// screen, shell.js).

import { h, fill } from "../ui.js";
import { pages, shell } from "../shell.js";
import { tableBrowser } from "../kit.js";

function tablesView() {
  const main = shell.main();
  shell.setCrumbs([]);
  const host = h("div", { class: "kbhost", "data-tables-view": "" });
  fill(main, h("h1", { text: "Tables" }), host);
  tableBrowser({ into: host });
}

pages.register("liabilities/tables", tablesView);
pages.register("assets/tables", tablesView);
