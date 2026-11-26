// cardlist.js: a list page's cards and the tag filter over them, the one
// piece the products list (Liabilities › Products and assumptions) and the
// asset class list (Assets › Asset classes and assumptions) draw: one card
// per item, the chips filtering them by tag (tags.js tagFilter, kept per
// viewer under key), and the page's empty text when there is no item.

import { h } from "./ui.js";
import { tagFilter } from "./tags.js";

// cardList({key, items, tagsOf, card, empty}): items, each drawn by
// card(item, i); tagsOf(item) its tags (the filter's choices, in sorted
// order); empty the muted line shown when there is no item. Returns
// [chips (null with no tag), the cards or the empty line].
export function cardList({ key, items, tagsOf, card, empty }) {
  const cards = items.map((x, i) => card(x, i));
  const tags = [...new Set(items.flatMap((x) => tagsOf(x) || []))].sort();
  const chips = tagFilter(key, tags, (t) => (t ? items.filter((x) => (tagsOf(x) || []).includes(t)).length : items.length),
    (t) => cards.forEach((c, i) => c.classList.toggle("hidden", t !== "all" && !(tagsOf(items[i]) || []).includes(t))));
  return [chips, items.length ? h("div", { class: "cards" }, cards) : h("p", { class: "muted", text: empty })];
}
