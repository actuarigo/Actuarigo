package gui

// Choosing a holdings field's original column again on a class page (walk
// finding 97, Done means e). A class page's source field writes a column as
// the column alone (formatwrite.js columnSpec keeps the spec it replaces
// only when that spec read the same column), so a mapping that had a code
// table, a scale, a blank, a note or a block form and was given a table,
// rules or a value would come back without them. A class page's save
// (saveLayoutReq.RestoreColumns) keeps the column mapping it moves off in
// the format itself, as comment lines just under the entry that replaced
// it (a table, rules or a typed value), each "# before: " and one of its
// lines as written:
//
//	fields:
//	  rating: [{grp: G1, value: AA}, {value: A}]
//	  # before: rating: {column: rating, values: {AAA: AAA, AA: AA}}   # my codes
//
// and, when a later class-page save maps the field plainly to that column
// again, writes those lines back in place of the entry and the comment: the
// format is then as it was (when that format loads; else the column alone).
// Another table, rules or a value keep the comment; any other mapping drops
// it. Only lines directly under such an entry that read as that field's
// mapping alone are the app's (keptSpec); every other comment, "# before:"
// or not, is left byte for byte, and no in-force format is touched. The
// loader reads no comment, so nothing else sees it; a format copied
// anywhere carries it, and a user who deletes or breaks it gets the column
// alone. Assets › File formats saves without RestoreColumns: its column is
// the column alone, and a field it does not change keeps its lines.

import (
	"regexp"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/assets"
)

// markerWord starts each kept line: "# before: " after the entry's
// indent, then the line less that indent ("# before:" alone for a blank
// line).
const markerWord = "# before:"

// columnMarks are the kept column mappings a class page's save writes:
// verbatim, the fields put back (each its original entry's lines, written
// in place of the entry), and kept, the fields given a table, rules or a
// value with the column mapping they had (written under their entries).
type columnMarks struct {
	verbatim, kept map[string]string
}

// fieldEntry is where field's entry is in a format's lines (the fields
// block's key line, to the last line indented under it), ok false when the
// block has no such key; indent is the entry's.
func fieldEntry(lines []string, field string) (from, to int, indent string, ok bool) {
	in := false
	key := regexp.MustCompile(`^( +)` + regexp.QuoteMeta(field) + `:(?:\s|$)`)
	for i, l := range lines {
		if l != "" && l != "\r" && l[0] != ' ' && l[0] != '#' {
			in, indent = strings.HasPrefix(l, "fields:"), ""
			continue
		}
		t := strings.TrimSpace(l)
		if !in || t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		lead := l[:len(l)-len(strings.TrimLeft(l, " "))]
		if indent == "" {
			indent = lead
		}
		if m := key.FindStringSubmatch(l); m == nil || m[1] != indent {
			continue
		}
		to = i
		for j := i + 1; j < len(lines); j++ {
			n := lines[j]
			if strings.TrimSpace(n) == "" {
				continue
			}
			if len(n)-len(strings.TrimLeft(n, " ")) <= len(indent) {
				break
			}
			to = j
		}
		return i, to, indent, true
	}
	return 0, 0, "", false
}

// fieldText is field's entry in a format's text, its lines as written; ""
// when the fields block has none.
func fieldText(raw []byte, field string) string {
	lines := strings.Split(string(raw), "\n")
	from, to, _, ok := fieldEntry(lines, field)
	if !ok {
		return ""
	}
	return strings.Join(lines[from:to+1], "\n")
}

// keptText is the text of the "# before:" lines under field's entry, as
// the lines they keep, "" for none; keptLines says whether they are the
// app's.
func keptText(raw []byte, field string) string {
	lines := strings.Split(string(raw), "\n")
	_, to, indent, ok := fieldEntry(lines, field)
	if !ok {
		return ""
	}
	var out []string
	for _, l := range lines[to+1:] {
		rest, ok := strings.CutPrefix(l, indent+markerWord)
		if !ok {
			break
		}
		if rest == "" {
			out = append(out, "")
		} else {
			out = append(out, indent+strings.TrimPrefix(rest, " "))
		}
	}
	return strings.Join(out, "\n")
}

// markerLines are text's lines as kept under an entry of the given indent.
func markerLines(text, indent string) []string {
	var out []string
	for _, l := range strings.Split(text, "\n") {
		if l == "" {
			out = append(out, indent+markerWord)
			continue
		}
		out = append(out, indent+markerWord+" "+strings.TrimPrefix(l, indent))
	}
	return out
}

// keptLines is where field's kept lines are under its entry in a format's
// lines (from, to inclusive), ok false when none read as the app's: lines
// directly under the entry, each "# before:", that read together as that
// field's mapping alone (keptSpec).
func keptLines(lines []string, field string) (from, to int, ok bool) {
	_, end, indent, found := fieldEntry(lines, field)
	if !found {
		return 0, 0, false
	}
	n := 0
	for _, l := range lines[end+1:] {
		rest, ok := strings.CutPrefix(l, indent+markerWord)
		if !ok {
			break
		}
		if rest != "" && rest[0] != ' ' {
			return 0, 0, false // not as the app writes them (markerLines)
		}
		n++
	}
	if n == 0 {
		return 0, 0, false
	}
	if keptSpec(keptText([]byte(strings.Join(lines, "\n")), field), field) == nil {
		return 0, 0, false
	}
	return end + 1, end + n, true
}

// withoutKept is a format's text with the app's own kept lines taken out:
// those under each field old gives by a table, rules or a value (keptLines).
// Every other line, a comment of the user's included, stays as it is.
func withoutKept(raw []byte, old *layoutState) []byte {
	lines := strings.Split(string(raw), "\n")
	for field, sp := range old.Fields {
		if !derivedSpec(sp) {
			continue
		}
		if from, to, ok := keptLines(lines, field); ok {
			lines = append(lines[:from], lines[to+1:]...)
		}
	}
	return []byte(strings.Join(lines, "\n"))
}

// apply writes the marks into a format's text just patched: each field put
// back as its original lines, each kept mapping under its field's entry.
func (m *columnMarks) apply(raw []byte) []byte {
	lines := strings.Split(string(raw), "\n")
	for field, text := range m.verbatim {
		if from, to, _, ok := fieldEntry(lines, field); ok && text != "" {
			lines = append(lines[:from], append(strings.Split(text, "\n"), lines[to+1:]...)...)
		}
	}
	for field, text := range m.kept {
		if _, to, indent, ok := fieldEntry(lines, field); ok && text != "" {
			lines = append(lines[:to+1], append(markerLines(text, indent), lines[to+1:]...)...)
		}
	}
	return []byte(strings.Join(lines, "\n"))
}

// plainColumn reports whether sp reads one column with nothing of its own
// a page's column pick does not write (a code table, scale, blank,
// separator, leave_out or ignore; a date format the pick may guess).
func plainColumn(sp *specState) bool {
	return sp != nil && sp.Column != nil && sp.Values == nil && sp.Scale == nil && sp.Blank == nil && sp.Separator == nil &&
		sp.LeaveOut == nil && sp.Ignore == nil && sp.Rules == nil && sp.FromTable == nil
}

// readsColumn reports whether sp reads column col.
func readsColumn(sp *specState, col string) bool {
	return sp != nil && sp.Column != nil && *sp.Column == col
}

// keptSpec is field's spec in a kept mapping's lines; nil when they do not
// read as that one field alone (a hand edit that names another field, or
// does not read: the column is then written alone).
func keptSpec(text, field string) *specState {
	st, err := fromYAML([]byte("fields:\n"+text+"\n"), "kept")
	if err != nil || len(st.Fields) != 1 || len(st.Attributes) != 0 {
		return nil
	}
	return st.Fields[field]
}

// carriedMarks are the kept column mappings a save without RestoreColumns
// (Assets › File formats) carries over in a holdings format: each field
// old and now give by a table, rules or a value keeps its own (keptLines),
// so a change to another field (a field below deleted, which would take
// the kept lines as its leading comments) leaves them with their field.
// nil when raw keeps none, or for any other format.
func carriedMarks(raw []byte, old, now *layoutState) *columnMarks {
	if !slices.Contains(holdingsRecords, old.Record) || !strings.Contains(string(raw), markerWord) {
		return nil
	}
	lines := strings.Split(string(raw), "\n")
	m := &columnMarks{verbatim: map[string]string{}, kept: map[string]string{}}
	for field, sp := range now.Fields {
		if !derivedSpec(sp) || !derivedSpec(old.Fields[field]) {
			continue
		}
		if _, _, ok := keptLines(lines, field); ok {
			m.kept[field] = keptText(raw, field)
		}
	}
	return m
}

// derivedSpec reports whether sp gives its field without a column: a
// table, rules or a value.
func derivedSpec(sp *specState) bool {
	return sp != nil && sp.Column == nil && sp.Columns == nil && sp.Positions == nil && sp.Start == nil
}

// columnMarksOf is what a class page's save of now over a format that held
// old (its text was) keeps and puts back:
//   - a field mapped plainly to a column whose kept mapping reads that
//     column, and did not read it before, takes the kept mapping (its spec
//     in now, its lines put back);
//   - a field given a table, rules or a value keeps the column mapping it
//     moves off, or the one kept under it already;
//   - any other field keeps nothing.
func columnMarksOf(old *layoutState, was []byte, now *layoutState, path string) *columnMarks {
	m := &columnMarks{verbatim: map[string]string{}, kept: map[string]string{}}
	lines := strings.Split(string(was), "\n")
	fields := map[string]bool{}
	for f := range old.Fields {
		fields[f] = true
	}
	for f := range now.Fields {
		fields[f] = true
	}
	for field := range fields {
		before, after := old.Fields[field], now.Fields[field]
		kept := ""
		if _, _, ok := keptLines(lines, field); ok && derivedSpec(before) {
			kept = keptText(was, field) // the app's own, under a table, rules or a value
		}
		switch {
		case plainColumn(after):
			if kept == "" || readsColumn(before, *after.Column) {
				continue
			}
			if sp := keptSpec(kept, field); readsColumn(sp, *after.Column) && restoredLoads(was, old, field, kept, path) {
				now.Fields[field] = sp
				m.verbatim[field] = kept
			}
		case derivedSpec(after):
			if before != nil && before.Column != nil {
				m.kept[field] = fieldText(was, field) // moved off its column now
			} else if kept != "" {
				m.kept[field] = kept // another table or rules: kept on
			}
		}
	}
	return m
}

// restoredLoads reports whether the format was, with field's entry and its
// kept lines put back as kept (old the state it reads as), loads through
// the asset loader: a kept mapping edited by hand into one that would not
// is not put back (the column is then written alone).
func restoredLoads(was []byte, old *layoutState, field, kept, path string) bool {
	m := &columnMarks{verbatim: map[string]string{field: kept}}
	out := m.apply(withoutKept(was, old))
	_, err := assets.ParseLayout(out, path)
	return err == nil
}
