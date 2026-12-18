// pages/projection_sections.js: the projection page's sections (PJ2a). The
// page (projection.js) draws the frame, the rail, Summary, Check and Run;
// each input section is a file of its own under web/pages/ that calls
// projectionSection once, plus one `import` line in projection.js, so two
// specs redrawing two sections never edit the same function.
//
//   // web/pages/projection_dates.js
//   import { projectionSection } from "./projection_sections.js";
//   projectionSection("dates", { title: "Dates", card: "dates-card",
//     ids: () => ["field-valuation_date"], create: (ctx) => ({ draw: () => [...] }) });
//
// title is the rail's and the frame's name; card the element id the
// section's body is drawn in (today's card's, so an old ?s=<card> lands
// on it); cls the section's class; ids(schema) the element ids an old link
// (?s=<id>) or a search result names that the section holds; advanced
// true for a section drawn only with Advanced on. Every section is drawn
// in kit groups (kit.js kgroup), its body not in a card. create(ctx) runs once
// when the page opens, with the page's shared state (projection.js ctx),
// and returns { draw(), foot }: draw the section's body, drawn again each
// time the section is shown or Advanced is switched; foot (optional) its
// own footer buttons, [{ id, label, run }], before Reset while it is shown. A section may set its own
// redraws on ctx (ctx.drawAssets …) for another to call.

import { h } from "../ui.js";
import { routeShown } from "../shell.js";

// projectionSections are the registered sections, by id.
export const projectionSections = new Map();

// projectionSection registers a section of the projection page.
export const projectionSection = (id, o) => {
  if (projectionSections.has(id)) throw new Error("projection section " + id + " is registered twice");
  projectionSections.set(id, o);
};

// ---- words the sections and Summary share --------------------------------

export const NONE = "none", OTHER = "…other";
// ITEM is the menus' unlisted item whose Shows the page draws (menus.go).
export const ITEM = "projection";

// and: "term", "term and spia", "term, spia and fda".
export const and = (nodes) => nodes.flatMap((n, i) => [i === 0 ? null : i === nodes.length - 1 ? " and " : ", ", n]).filter((x) => x !== null);
export const b = (text) => h("strong", { text });
// pct: 0.045 as "4.50%".
export const pct = (r) => (Number(r) * 100).toFixed(2) + "%";
export const plural = (n, one) => `${Number(n).toLocaleString()} ${one}${n === 1 ? "" : "s"}`;

// assetsLink links to an Assets page, or names it as text when this
// release hides it (scope.go).
export const assetsLink = (href, text) => (routeShown(href) ? h("a", { href, text }) : h("span", { text }));
