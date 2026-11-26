package gui

// A read-only value that links to the page it is set on, outside the
// valuation (vinText, Kind vkLinked: "Company strategy", each block's own,
// set in Structure › Entities): its fixed words and the link (UP2d). Drawn
// by web/pages/valuation_assets.js. A place of valuationPlaces; any basis
// could use it.

// vkLinked is a read-only value linking to the page it is set on.
const vkLinked = "linked"

var linkedPlace = valuationPlace{
	Row: func(_ *plainReader, h valuationHome, _ string, _ any, r *valuationRow) {
		r.Value, r.Href = h.Fixed, blockHref
	},
}
