// app.js: loads the shell and the pages, and starts the router.

import { api } from "./api.js";
import { route, shell, setHiddenRoutes } from "./shell.js";
import { menus } from "./menus.js";
import { initModelMenu } from "./modelmenu.js";
import "./widgets.js";
import "./facecash.js";
import "./limiteddb.js";
import "./surrender.js";
import "./endowment.js";
import "./loans.js";
import "./rates.js";
import "./bylinerates.js";
import "./salepriority.js";
import "./itemgroups.js";
import "./crediting.js";
import "./varies.js";
import "./decrement.js";
import "./lapse.js";
import "./mortality.js";
import "./premiums.js";
import "./features.js";
import "./lists.js";
import "./indexstrategies.js";
import "./charges.js";
import "./tablepage.js";
import "./tablesource.js";
import "./guarantees.js";
import "./incomeriders.js";
import "./costitems.js";
import "./pages/doc.js";
import "./pages/valuation.js";
import "./pages/home.js";
import "./pages/assumptions.js";
import "./pages/product.js";
import "./pages/newsales.js";
import "./pages/inforce.js";
import "./pages/formats.js";
import "./pages/deals.js";
import "./pages/structure_mapping.js";
import "./pages/structure_entities.js";
import "./pages/structure_block.js";
import "./pages/sensitivities.js";
import "./pages/newsensitivity.js";
import "./pages/sensproduct.js";
import "./pages/sensasset.js";
import "./pages/portfolios.js";
import "./pages/classes.js";
import "./pages/holdings.js";
import "./pages/strategies.js";
import "./pages/tables.js";
import "./pages/scenarios.js";
import "./pages/generators.js";
import "./pages/projection.js";
import "./pages/results.js";
import "./pages/runs.js";
import "./help.js";
import "./globalsearch.js";

// Keep the app alive while the page is open; say goodbye when it closes.
// A page restored from the back/forward cache said bye as it left, so it
// pings again on coming back. A failed ping means the app has quit.
let closedShown = false;
const ping = () => api.ping().then(() => { closedShown = false; }, (e) => {
  if (e.status === 0 && !closedShown) {
    closedShown = true;
    shell.banner("bad", "Actuarigo has closed. Start it again to continue.");
  }
});
setInterval(ping, 20000);
ping();
window.addEventListener("pagehide", () => api.bye());
window.addEventListener("pageshow", (e) => { if (e.persisted) ping(); });

// The bar's menus come with the state; the router needs them to say which
// menu holds a page, and the routes this release leaves out (scope.go).
const st = await api.state().catch(() => ({}));
const sch = await api.schema().catch(() => null);
menus.init(st.menus);
setHiddenRoutes(st.hidden_routes);
menus.refresh();
shell.setInWindow(st.window);
initModelMenu();
route();
