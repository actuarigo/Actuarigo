// pages/projection_sensitivities.js: the projection page's Sensitivities,
// in kit rows (PJ3c). Run sensitivities, the kit's switch (the viewer's
// own choice, getSkip and setSkip: off is Base only); while it is on, a
// sub-row per sensitivity of the run's file, each name a link to its page
// and the kit's switch (the run file's sensitivities_run: all on writes no
// list, every one; turning the last one off turns Run sensitivities off).
// With no sensitivities file, or a file with none, one muted row says so.
// Under the group, the link All sensitivities.

import { h, fill, switchInput } from "../ui.js";
import { kgroup, row } from "../kit.js";
import { projectionSection } from "./projection_sections.js";

projectionSection("sensitivities", {
  title: "Sensitivities", card: "field-sensitivities_run",
  ids: () => ["field-sensitivities_run"],
  create(ctx) {
    const { pm, rv } = ctx;
    const box = h("div", { class: "kgroups" });
    const sensNames = pm.sensNames;
    const sensPicked = () => (rv.sensitivities_run && rv.sensitivities_run.length ? rv.sensitivities_run.filter((n) => sensNames.includes(n)) : sensNames);
    const muted = (text, id) => {
      const r = row(text, null, { dim: true });
      r.id = id;
      return r;
    };
    // sensRow: a sensitivity's sub-row, its name a link to its page.
    const sensRow = (n) => row(h("a", { href: "#/sensitivity/" + encodeURIComponent(n), text: n }), switchInput(n, sensPicked().includes(n), (on) => {
      let cur = sensPicked().filter((x) => x !== n);
      if (on) cur = sensNames.filter((x) => x === n || cur.includes(x));
      // An empty run-file list means all: turning the last one off is
      // Base only, the list as it was.
      if (!cur.length) {
        pm.setSkip(true);
        drawSens();
        return;
      }
      rv.sensitivities_run = cur.length === sensNames.length ? [] : cur;
      pm.touch("run");
    }), { sub: true, key: n });
    const drawSens = () => {
      let rows;
      if (!rv.sensitivities) rows = [muted("This projection names no sensitivities file.", "sens-none")];
      else {
        const on = !pm.skip();
        const runRow = row("Run sensitivities", switchInput("Run sensitivities", on, (yes) => { pm.setSkip(!yes); drawSens(); ctx.later(); }), { key: "sens-run" });
        runRow.dataset.sensRun = on ? "yes" : "no";
        rows = [runRow, !sensNames.length ? muted("The sensitivities file has none yet.", "sens-empty") : on ? sensNames.map(sensRow) : null];
      }
      const g = kgroup("Sensitivities", rows);
      g.append(h("p", { class: "gnote", id: "sens-all" }, h("a", { href: "#/sensitivities/all", text: "All sensitivities" })));
      fill(box, g);
    };
    return { draw: () => { drawSens(); return [box]; } };
  },
});
