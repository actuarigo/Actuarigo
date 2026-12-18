package layout

import (
	"maps"
	"slices"
)

// Snapshot is a detached copy for background readers. Unlike Copy, it also
// owns the catalog, code tables and slices exposed by mapping accessors.
// Take the snapshot before handing the original layout back to an editor.
// Its catalog has its own identity; use Copy for domain catalog dispatch.
func (l *Layout) Snapshot() *Layout {
	c := l.Copy()
	cat := *l.cat
	cat.Fields = slices.Clone(cat.Fields)
	for i := range cat.Fields {
		cat.Fields[i].Choices = slices.Clone(cat.Fields[i].Choices)
		cat.Fields[i].Aliases = slices.Clone(cat.Fields[i].Aliases)
		cat.Fields[i].Fallbacks = slices.Clone(cat.Fields[i].Fallbacks)
	}
	cat.Aligned = slices.Clone(cat.Aligned)
	for i := range cat.Aligned {
		cat.Aligned[i] = slices.Clone(cat.Aligned[i])
	}
	cat.KindExamples = maps.Clone(cat.KindExamples)
	cat.Retired = maps.Clone(cat.Retired)
	c.cat = &cat
	for _, fields := range [][]*field{c.fields, c.attrs} {
		for _, f := range fields {
			if f.constant != nil {
				value := *f.constant
				f.constant = &value
			}
			if f.blank != nil {
				value := *f.blank
				f.blank = &value
			}
			f.values = maps.Clone(f.values)
			f.entries = slices.Clone(f.entries)
			f.consts = slices.Clone(f.consts)
			f.leaveOut = slices.Clone(f.leaveOut)
			f.ignore = slices.Clone(f.ignore)
			f.dropWith = slices.Clone(f.dropWith)
		}
	}
	c.numberAttrs = slices.Clone(c.numberAttrs)
	c.confirmed = slices.Clone(c.confirmed)
	return c
}
