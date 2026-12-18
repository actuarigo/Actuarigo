// pages/runs.js: every run folder the app can find, newest first (the run
// file's output folder, the folders next to it, each projection's output
// folder and every folder a run from this app wrote), with the projection
// that wrote it; a row opens the folder (#/outputs/run/<dir>, which this
// item owns on the bar).

import { api } from "../api.js";
import { h, button, fill, basename, dirname } from "../ui.js";
import { pages, shell } from "../shell.js";
import { writtenText } from "./results.js";

// ranges writes scenario numbers as "1–3, 5"; none is "—".
const ranges = (ns) => {
  const out = [];
  for (let i = 0; i < ns.length; i++) {
    let j = i;
    while (j + 1 < ns.length && ns[j + 1] === ns[j] + 1) j++;
    out.push(j > i ? `${ns[i]}–${ns[j]}` : String(ns[i]));
    i = j;
  }
  return out.join(", ") || "—";
};

pages.register("outputs/runs", async () => {
  const main = shell.main();
  shell.setCrumbs([]);
  const res = await api.runs().catch(() => null);
  const runs = (res && res.runs) || [];
  if (!runs.length) {
    fill(main, h("h1", { text: "All runs" }), h("p", { class: "muted" }, "No run yet. ", h("a", { href: "#/home", text: "Run a projection from Home" })));
    return;
  }
  const open = (r) => { location.hash = "#/outputs/run/" + encodeURIComponent(r.dir); };
  fill(main,
    h("h1", { text: "All runs" }),
    runs.length === 1 ? h("p", { class: "muted small", text: "Each run replaces the files in its output folder. To keep a run, choose a new output folder on the projection's page before the next run, or duplicate the projection on Home." }) : null,
    h("div", { class: "card outgroup" }, h("div", { class: "tablewrap" }, h("table", { class: "rules runs" },
      h("thead", {}, h("tr", {}, ["Written", "Projection", "Folder", "Products", "Scenarios", "Sensitivities", ""].map((t) => h("th", { text: t })))),
      h("tbody", {}, runs.map((r) => h("tr", { onclick: () => open(r) },
        h("td", {}, writtenText(r.written), r.incomplete ? h("div", { class: "tag warn", title: r.incomplete, text: "incomplete: " + r.incomplete }) : null),
        h("td", { class: "projection", text: r.projection || "—" }),
        h("td", {}, h("a", { href: "#/outputs/run/" + encodeURIComponent(r.dir), onclick: (e) => e.stopPropagation(), text: basename(r.dir) }),
          r.dir === res.latest ? h("span", { class: "tag", text: "latest" }) : null,
          h("div", { class: "muted small", text: dirname(r.dir) })),
        h("td", { text: r.lines.join(", ") || "—" }),
        h("td", { text: r.scenarios.length ? ranges(r.scenarios) : r.scenario_count ? String(r.scenario_count) : "—" }),
        h("td", { title: r.sensitivities.join(", "), text: r.sensitivities.length ? String(r.sensitivities.length) : "—" }),
        h("td", {}, button("Open folder", (e) => { e.stopPropagation(); api.reveal(r.dir); }, "small")))))))));
});
