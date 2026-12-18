package modeltables

// The import's report in words (XL2b item 4; D10, D11, D12): one list of
// sections, in order, that the GUI and the command line show as given.

import (
	"strings"

	"github.com/actuarigo/actuarigo/internal/tablebook"
)

// The report's section ids.
const (
	SecEdited     = "edited"
	SecWorkbook   = "workbook"
	SecUnreadable = "unreadable"
	SecSeveral    = "several"
	SecNew        = "new"
	SecReshaped   = "reshaped"
	SecChanged    = "changed"
	SecUnchanged  = "unchanged"
	SecSkipped    = "skipped"
	SecGone       = "gone"
)

// EditedHeading is the loud section's heading when the tables have edits
// to protect (D10), rather than changes that could not be verified.
const EditedHeading = "Your edits to these tables will be lost"

const reviewOverwriteHeading = "Review before overwriting these tables"

// sections are the report's sections (D11, D10, D12): the edits that
// would be lost (only when there are any); the workbook's facts; can't be
// read and several matches; new, reshaped, values changed and unchanged
// (a count, the names on request); then the tabs skipped and, for a
// re-import, the model's tables no longer in the workbook.
func sections(rep *ImportReport, wb *tablebook.Workbook, skipped, external, prescribed, gone []string) []ReportSection {
	var out []ReportSection
	add := func(s ReportSection) {
		if len(s.Lines) > 0 {
			out = append(out, s)
		}
	}
	of := func(cat string) []ImportTab {
		var ts []ImportTab
		for _, t := range rep.Tabs {
			if t.Category == cat {
				ts = append(ts, t)
			}
		}
		return ts
	}
	usedLine := func(t ImportTab) []string {
		if !rep.uses {
			return nil
		}
		if len(t.UsedBy) == 0 {
			return []string{"Used by: nothing in this model names it."}
		}
		return []string{"Used by: " + strings.Join(t.UsedBy, "; ") + "."}
	}
	named := func(t ImportTab) string {
		if t.Link == "" {
			return t.Name
		}
		return t.Name + " (" + t.Link + ")"
	}

	// 1. Tables that need approval to overwrite.
	edited := ReportSection{ID: SecEdited, Heading: EditedHeading, Loud: true}
	if rep.HasUnverifiedChanges() {
		edited.Heading = reviewOverwriteHeading
	}
	for _, t := range of(CatEdited) {
		sub := []string{t.Why}
		if t.Change != "" {
			sub = append(sub, "From the workbook: "+lowerFirst(t.Change))
		}
		sub = append(sub, usedLine(t)...)
		edited.Lines = append(edited.Lines, ReportLine{Text: named(t), Sub: sub, File: t.File})
	}
	add(edited)

	// 2. The workbook's facts (D12).
	facts := ReportSection{ID: SecWorkbook, Heading: "The workbook"}
	if wb.ManualCalc {
		facts.Lines = append(facts.Lines, ReportLine{Text: "Saved with calculation set to manual: values may be out of date."})
	}
	if len(external) > 0 {
		facts.Lines = append(facts.Lines, ReportLine{Text: "Tabs that pull from other workbooks: " + strings.Join(external, ", ") + "."})
	} else if wb.ExternalLinks {
		facts.Lines = append(facts.Lines, ReportLine{Text: "The workbook links to other workbooks."})
	}
	add(facts)

	// 3. Can't be read; several matches.
	unreadable := ReportSection{ID: SecUnreadable, Heading: "Can't be read"}
	for _, t := range of(CatUnreadable) {
		unreadable.Lines = append(unreadable.Lines, ReportLine{Text: t.Why})
	}
	add(unreadable)
	several := ReportSection{ID: SecSeveral, Heading: "Several matches"}
	for _, t := range of(CatSeveral) {
		several.Lines = append(several.Lines, ReportLine{Text: t.Name, Sub: []string{t.Why}})
	}
	add(several)

	// 4. New; reshaped; values changed; unchanged.
	news := ReportSection{ID: SecNew, Heading: "New"}
	for _, t := range of(CatNew) {
		l := ReportLine{Text: t.Name + ", added as " + t.Link, File: t.File}
		if t.Note != "" {
			l.Sub = []string{t.Note}
		}
		news.Lines = append(news.Lines, l)
	}
	add(news)
	reshaped := ReportSection{ID: SecReshaped, Heading: "Reshaped"}
	for _, t := range of(CatReshaped) {
		reshaped.Lines = append(reshaped.Lines, ReportLine{Text: named(t), Sub: append([]string{t.Change}, usedLine(t)...), File: t.File})
	}
	add(reshaped)
	changed := ReportSection{ID: SecChanged, Heading: "Values changed"}
	for _, t := range of(CatChanged) {
		changed.Lines = append(changed.Lines, ReportLine{Text: named(t), Sub: []string{t.Change}, File: t.File})
	}
	add(changed)
	if ts := of(CatUnchanged); len(ts) > 0 {
		s := ReportSection{ID: SecUnchanged, Heading: "Unchanged", Lines: []ReportLine{{Text: countOf(len(ts), "table is", "tables are") + " the same as in the model."}}}
		if rep.Moved > 0 {
			moves := "Their record moves to " + rep.Workbook + " (only the lines that say where they were imported from)."
			if rep.Moved < len(ts) {
				moves = "The record of " + countOf(rep.Moved, "of them", "of them") + " moves to " + rep.Workbook + " (only the lines that say where they were imported from)."
			}
			s.Lines[0].Sub = []string{moves}
		}
		for _, t := range ts {
			s.More = append(s.More, named(t))
		}
		add(s)
	}

	// 5. Skipped; no longer in the workbook.
	skip := ReportSection{ID: SecSkipped, Heading: "Skipped"}
	if len(skipped) > 0 {
		skip.Lines = append(skip.Lines, ReportLine{Text: "Tabs with no Actuarigo table marker in A1: " + strings.Join(skipped, ", ") + "."})
	}
	if len(prescribed) > 0 {
		skip.Lines = append(skip.Lines, ReportLine{Text: "Prescribed tables the program ships: left out (" + strings.Join(prescribed, ", ") + ")."})
	}
	add(skip)
	if len(gone) > 0 {
		add(ReportSection{ID: SecGone, Heading: "No longer in the workbook", Lines: []ReportLine{{Text: "Left as they are: " + strings.Join(gone, ", ") + "."}}})
	}
	if out == nil {
		out = []ReportSection{}
	}
	return out
}

func lowerFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToLower(s[:1]) + s[1:]
}
