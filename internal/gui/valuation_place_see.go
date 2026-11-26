package gui

// A read-only pointer to an input set elsewhere on the valuation's page
// (vinSee, Kind vkSee: "Risk margin curve", "Spreads the default cost
// reads"): its value in words and the section it is set in. A setting by
// its name is the close's curve the frame reads (VP2d, scenariosRowValue,
// as before); any other input by "<in>:<key>" is read through that row's
// own place, said as the row says it (a table by its name), "None yet"
// while blank (UP2d). A place of valuationPlaces.

import (
	"slices"
	"strings"
)

// textSeeBlank is what a pointer says of a blank input (as VP2d's curve).
const textSeeBlank = "None yet"

// rowReader reads a row of the page (plainReader.row).
type rowReader interface {
	row(h valuationHome, member string) valuationRow
}

var seePlace = valuationPlace{
	Row: func(p *plainReader, h valuationHome, _ string, _ any, r *valuationRow) {
		if !strings.Contains(h.Key, ":") {
			p.s.scenariosRowValue(p.vc, h, r)
			return
		}
		r.Value = textSeeBlank
		var values []string
		homes := valuationHomesFor(p.vc.regime)
		for _, input := range append([]string{h.Key}, h.SeeAlso...) {
			i := slices.IndexFunc(homes, func(t valuationHome) bool { return homeID(t) == input })
			if i < 0 {
				continue
			}
			t := homes[i]
			r.Href = t.Section
			// Read the row as its page reads it. The interface breaks the
			// initialisation cycle through the places table.
			var rows rowReader = p
			if w := plainValueWords(t, rows.row(t, "").Value); w != "" {
				values = append(values, w)
			}
		}
		if len(values) > 0 {
			r.Value = strings.Join(values, " · ")
		}
	},
}
