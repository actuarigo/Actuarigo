// pages/valuation_kinds.js: the valuation page's row kinds (UP1a). A kind
// of row the frame does not draw itself (pages/valuation.js rowEl) is drawn
// by the function registered here for it: a page spec adds its kinds in a
// file of its own under web/ that calls rowKind for each, and one line in
// valuation.js imports that file. No two specs edit the same function.
//
//   // web/pages/valuation_counts.js
//   import { rowKind } from "./valuation_kinds.js";
//   rowKind("counts", (r, v) => v.row(r.label, ..., { note: r.small }));
//
//   // web/pages/valuation.js, beside the other kinds' imports
//   import "./valuation_counts.js";
//
// A drawing function takes the row as the server sends it (GET
// /api/valuation: its input, label, small print, value, words, members …)
// and the page's view v (valuation.js rowView): the section, the page's
// data, the edits (valueOf, edit, memberOf, editMember, current), draw to
// draw the page again, href, the page's words W, and the kit's row pieces
// the frame uses (row, withNote, membersTable). It returns an element, a
// list of elements, or null. Like every row it computes nothing: what it
// says is the server's.
//
// A kind is a kind any basis could use, never one basis's own.

// rowKinds are the registered kinds and their drawing functions.
export const rowKinds = new Map();

// rowKind registers the drawing function of a kind of row.
export const rowKind = (kind, draw) => {
  if (rowKinds.has(kind)) throw new Error("row kind " + kind + " is registered twice");
  rowKinds.set(kind, draw);
};

// (IP2a) Results of a shape of their own: the server names the shape
// (results.shape) and the function registered here for it draws Results'
// groups, in a file of its own under web/pages/ imported by one line in
// valuation.js. It takes the results as the server sends them and the
// page's view v: pick(query), which shows Results on the choice the
// server's query names (a new entry in the history), and href(query), that
// choice's address. It returns a list of elements.

// resultsKinds are the registered shapes of Results and their drawings.
export const resultsKinds = new Map();

// resultsKind registers the drawing of a shape of Results.
export const resultsKind = (shape, draw) => {
  if (resultsKinds.has(shape)) throw new Error("results shape " + shape + " is registered twice");
  resultsKinds.set(shape, draw);
};
