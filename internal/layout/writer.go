package layout

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// AddedColumn is a field WriteRecords wrote as a column of its own, which a
// layout must map to read the file back (the caller's generated layout).
type AddedColumn struct {
	Field, Column string
}

// WriteRecords writes the rows of a delimited file with a header row that l
// reads (header and rows as read, the rows before the header left out),
// each row with changes[i]'s fields (field name → the engine's text form)
// written over it: through the field's mapping in reverse where the layout
// reads it from one column (its code table and scale undone), else, for a
// field the layout gives a constant, reads from several columns or does
// not map, in a column added at the end (AddedColumn). A field whose value
// the code table has no code for is added too. Every other cell is written
// as read, so a field no change names reads back as it did. The rolled
// snapshot (VB01_3e) writes its records with it.
func (l *Layout) WriteRecords(w io.Writer, header []string, rows [][]string, changes []map[string]string) ([]AddedColumn, error) {
	if l.FixedWidth || !l.Header {
		return nil, errors.New("writing records is supported for delimited files with a header row only")
	}
	if len(changes) != len(rows) {
		return nil, fmt.Errorf("%d rows, %d changes", len(rows), len(changes))
	}
	var names []string // the fields changed, in catalogue order
	for _, ch := range changes {
		for n := range ch {
			if l.cat.Field(n) < 0 {
				return nil, fmt.Errorf("%s is not a field of the catalogue", n)
			}
			if !slices.Contains(names, n) {
				names = append(names, n)
			}
		}
	}
	slices.SortFunc(names, func(a, b string) int { return l.cat.Field(a) - l.cat.Field(b) })
	// Each changed field is written in its own column (index into the row)
	// or in an added one.
	col := map[string]int{}
	var added []AddedColumn
	out := slices.Clone(header)
	for _, n := range names {
		if f := l.mapped(n); f != nil && f.constant == nil && !f.multi() && f.kind != Date && writable(f, changes) {
			if c := f.columnIn(header); c >= 0 {
				col[n] = c
				continue
			}
		}
		name := n
		for slices.ContainsFunc(out, func(h string) bool { return strings.EqualFold(strings.TrimSpace(h), name) }) {
			name = "rolled_" + name
		}
		col[n] = len(out)
		out = append(out, name)
		added = append(added, AddedColumn{Field: n, Column: name})
	}
	cw := csv.NewWriter(w)
	cw.Comma = l.Delimiter
	if err := cw.Write(out); err != nil {
		return nil, err
	}
	for i, row := range rows {
		rec := make([]string, len(out))
		copy(rec, row)
		for n, v := range changes[i] {
			c := col[n]
			if c < len(header) {
				var err error
				if v, err = l.mapped(n).fileText(v); err != nil {
					return nil, fmt.Errorf("%s: %w", n, err)
				}
			}
			rec[c] = v
		}
		if err := cw.Write(rec); err != nil {
			return nil, err
		}
	}
	cw.Flush()
	return added, cw.Error()
}

// columnIn is f's column in a file with header: by its header name, or
// its position; −1 when the header has no such column.
func (f *field) columnIn(header []string) int {
	if f.column != "" {
		return slices.IndexFunc(header, func(h string) bool { return strings.EqualFold(strings.TrimSpace(h), f.column) })
	}
	if f.index >= 0 && f.index < len(header) {
		return f.index
	}
	return -1
}

// writable reports whether every change to f can be written in its column
// through its mapping in reverse (fileText).
func writable(f *field, changes []map[string]string) bool {
	for _, ch := range changes {
		if v, ok := ch[f.name]; ok {
			if _, err := f.fileText(v); err != nil {
				return false
			}
		}
	}
	return true
}

// fileText is the cell that reads as the engine's text v through f: v's
// code in f's code table (the first in order, when several give v), a
// number divided by f's scale, a list's entries each so, joined by its
// separator.
func (f *field) fileText(v string) (string, error) {
	if f.kind == List {
		if v == "" {
			return "", nil
		}
		parts := strings.Split(v, "|")
		for i, p := range parts {
			c, err := f.cellText(p)
			if err != nil {
				return "", err
			}
			parts[i] = c
		}
		return strings.Join(parts, f.separator), nil
	}
	return f.cellText(v)
}

// cellText is one cell's or list entry's file text for the engine's v.
func (f *field) cellText(v string) (string, error) {
	if f.values != nil {
		var codes []string
		for code, ev := range f.values {
			if ev == v {
				codes = append(codes, code)
			}
		}
		if len(codes) == 0 {
			return "", fmt.Errorf("%q has no code in the code table", v)
		}
		slices.Sort(codes)
		return codes[0], nil
	}
	if f.scale != 0 && f.scale != 1 && (f.kind == Number || f.kind == Integer || f.kind == List) && v != "" {
		x, err := yamlx.ParseFinite(v)
		if err != nil {
			return "", err
		}
		return strconv.FormatFloat(x/f.scale, 'g', -1, 64), nil
	}
	return v, nil
}
