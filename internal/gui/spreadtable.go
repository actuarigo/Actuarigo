package gui

// A table of a declared shape (VP1b): a path key whose row declares the
// table it names (meta.Table, served as assumptionField.TableShape) is the
// standard source field on Table on any page that places it, and its table
// page reads and writes that shape. One shape today, the spread table
// (EF1b: rating, years_to_maturity, value; assets.LoadSpreadTable): rows by
// years to maturity, varied by rating, always read in a straight line
// between rows. The key's saved value stays the table's file name: nothing
// in the key says how the table is read.
//
// Declared once: the rows of spreads.table and spreads.long_term_table
// (the strategy file's, and the asset keys' copied onto the asset rules'
// replace. keys); TestSpreadTablesDeclared fails on a spread input
// drawn without the declaration.

import (
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/regimes"
)

// tableSpread is the spread table's shape (meta.Table); tableCost a
// default or downgrade cost table's (VP2c: rating, projection_year, rate,
// read through assumptions.LoadHoldingTable by the asset side's default
// costs; rows by year, each held until the next, the last for every later
// year; varied by rating).
const (
	tableSpread = "spread"
	tableCost   = "cost"
)

// tableShapes are the declared shapes by key, read from every document
// schema's rows (a key declared in two kinds the same way).
var tableShapes = sync.OnceValue(func() map[string]string {
	out := map[string]string{}
	for _, sch := range documentSchemas {
		for _, f := range sch.Fields {
			if f.TableShape != "" {
				out[f.Key] = f.TableShape
			}
		}
	}
	// A valuation's curves (VP2d): declared on their rows of the placement
	// table, by the setting naming each (a table page's key there).
	for _, h := range valuationHomes {
		if h.Table == tableCurve {
			out[h.Key] = h.Table
		}
	}
	return out
})

// tableShapeOf is the shape key's row declares ("" for none).
func tableShapeOf(key string) string { return tableShapes()[key] }

// inputOfShape is the table page's input for a key of a declared shape.
func inputOfShape(key, shape string) tableInput {
	in := tableInput{Key: key, Indexes: []string{}, Interpolate: []string{}, Writable: true, Shape: shape, Units: yamlx.TableUnitRate}
	if shapedInput(&in, shape) { // the yearly averages, a cost or a spread by WAL (UP1c)
		return in
	}
	switch shape {
	case tableSpread:
		ytm := assumptions.IndexYearsToMaturity
		in.Format, in.Label, in.Generic, in.Holdings = "generic", "Spread table", true, true
		in.Indexes, in.Interpolate, in.Default, in.OneIndex = []string{ytm}, []string{ytm, assumptions.IndexTenor}, ytm, true
		in.KeyColumns = []string{"rating"}
		in.Value, in.ValueLabel = "value", "Annual spread"
		in.Between, in.BetweenLabel = "interpolate", "In a straight line, always"
		in.BetweenWords = "always read in a straight line between the rows; before the first row and past the last, the nearest row holds"
	case tableCost:
		py := assumptions.IndexProjectionYear
		in.Format, in.Label, in.Generic, in.Holdings = "generic", "Cost table", true, true
		in.Indexes, in.Default, in.OneIndex = []string{py}, py, true
		in.KeyColumns = []string{"rating"}
		in.Value, in.ValueLabel = "rate", "Annual rate"
		in.Between, in.BetweenLabel = "step", "Each row until the next"
		in.BetweenWords = "each row holds from its year until the next row's; past the last row, the last holds"
		in.IndexWords, in.RowsNote = map[string]string{py: textCostRowsName}, textCostRows
	case tableCurve:
		// A curve (P3, VP2d): rows by tenor (3m, 10y: whole months or
		// years, scenarios.ParseTenor), one spot rate; read in the term in
		// a straight line between tenors, flat past the last
		// (scenarios.AnnualSpots).
		in.Format, in.Label = "generic", "Curve"
		in.Indexes, in.Interpolate, in.Default, in.OneIndex = []string{curveIndex}, []string{curveIndex}, curveIndex, true
		in.Value, in.ValueLabel = "rate", "Spot rate"
		in.Between, in.BetweenLabel = "interpolate", "In a straight line, always"
		in.BetweenWords = "read in a straight line in the term between the tenors; before the first tenor its rate holds, and past the last the last holds"
		in.IndexPattern, in.IndexFirst = assumptions.TenorIndexPattern, assumptions.TenorIndexFirst
		// A new curve's table is for the basis whose row reads it.
		for _, h := range valuationHomes {
			if h.Table == tableCurve && h.Key == key {
				in.NewFor = regimes.Label(h.Basis)
				break
			}
		}
	}
	return in
}

// gridOfShape fills a table grid read for a key of a declared shape: a
// spread table's ratings (its key column) and its small line ("years to
// maturity · 4 rows · by rating"), or, for a file in the layout read
// before EF1b, the loader's one message as its error.
func gridOfShape(g *tableGrid, key, shape string) {
	if shapedGrid(g, shape) { // the yearly averages, a cost or a spread by WAL (UP1c)
		return
	}
	if shape == tableCurve {
		// A curve's words are its row's small print (the valuation's
		// server, "Spot rates · 5 tenors"): none of the field's own.
		g.Summary = ""
		return
	}
	if (shape != tableSpread && shape != tableCost) || g.Error != "" {
		return
	}
	index, words := assumptions.IndexYearsToMaturity, "years to maturity"
	if shape == tableCost {
		index, words = assumptions.IndexProjectionYear, "years"
	} else if err := assets.OldSpreadLayout(g.Path, spreadKey(key)); err != nil {
		g.Error = uiErr(err)
		return
	}
	col := func(name string) int {
		return slices.IndexFunc(g.Header, func(c string) bool { return strings.EqualFold(strings.TrimSpace(c), name) })
	}
	r, y := col("rating"), col(index)
	if r < 0 || y < 0 {
		return // another layout (VM-20's benchmark tables): as any table
	}
	k := tableKey{Col: r, Name: strings.TrimSpace(g.Header[r]), Values: []string{}}
	years := map[string]bool{}
	for _, row := range g.Rows {
		if r < len(row) && !slices.Contains(k.Values, row[r]) {
			k.Values = append(k.Values, row[r])
		}
		if y < len(row) {
			years[strings.TrimSpace(row[y])] = true
		}
	}
	g.Keys = []tableKey{k}
	n := len(years)
	g.Summary = fmt.Sprintf("%s · %d %s · by rating", words, n, map[bool]string{true: "row", false: "rows"}[n == 1])
}

// spreadKey is the engine's name of a spread table key (spreads.table),
// whatever file holds it (an asset rules file's replace.spreads.table).
func spreadKey(key string) string {
	if i := strings.Index(key, "spreads."); i > 0 {
		return key[i:]
	}
	return key
}
