package gui

// A key under the valuation file's own block for its basis (vinBlock, by
// its dotted path: us_stat.vm20.npr_rates.seed): read from the file as the
// engine merges it, a path through a list giving each item's value under
// its name; saved through the valuation's file as its top-level keys are
// (UP1a). A place of valuationPlaces.

var blockPlace = valuationPlace{
	Read: func(p *plainReader, h valuationHome, _ string) any {
		return lookupEntries(p.fileDoc(), h.Key)
	},
	Save: func(sv *valuationSaving, h valuationHome, _ string, v any) error {
		putPath(sv.file, h.Key, v)
		return nil
	},
}
