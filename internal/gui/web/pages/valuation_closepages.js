// pages/valuation_closepages.js: the sections of a valuation's page that
// sit under Results and read the chosen close's own files (IP2b: Cohorts
// and Disclosures), each drawn in a file of its own that registers its
// drawing here with one call, as a kind of row registers with rowKind
// (valuation_kinds.js). The page (valuation.js) gives such a section what
// the Analysis of change has: the closes strip (choosing a close shows
// that close's page), the section's line under its title, the basis's
// note, and a footer with none of Results' buttons. The section's own part
// is the server's (GET /api/valuation's pages[<section id>]).
//
// closePage(id, draw, opt): draw(ctx) is the section's body, ctx {data
// (the section's part of the page's answer), name (the valuation's),
// query (the route's query), go(query) (the same section on another
// query: a new entry in the history, so Back returns to the choice
// before)}. opt.keep are the query's keys the strip keeps when another
// close is chosen (a choice the other close may have too).
const pages = new Map();

export const closePage = (id, draw, opt = {}) => { pages.set(id, { draw, keep: opt.keep || [] }); };

// closePageOf is a section's drawing, null for a section that has none.
export const closePageOf = (id) => pages.get(id) || null;
