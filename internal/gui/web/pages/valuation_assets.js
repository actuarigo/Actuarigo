// pages/valuation_assets.js: a valuation page's read-only value that links
// to the page it is set on, outside the valuation (UP2d, kind linked: the
// company strategy on a US statutory valuation's Reinvestment, each
// block's own, set in Structure › Entities): the kit's link row, its value
// and link the server's (r.value, r.href). Registered as a row kind
// (valuation_kinds.js).
import { rowKind } from "./valuation_kinds.js";
import { linkRow } from "../kit.js";

rowKind("linked", (r, v) => {
  const el = linkRow({ label: r.label, small: r.small, state: String(r.value ?? ""), href: r.href, name: r.input });
  el.dataset.row = r.input;
  return v.withNote(r, el);
});
