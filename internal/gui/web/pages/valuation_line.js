// pages/valuation_line.js: a valuation page's line of text (UP1a): a row
// with no input, the basis's words (its note) as a line in its group (the
// Table K line on a US statutory valuation's Assets). Registered as a row
// kind (valuation_kinds.js).
import { rowKind } from "./valuation_kinds.js";

rowKind("line", (r, v) => v.formula(r.note || ""));
