package layout

import (
	"bufio"
	"encoding/csv"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// Reader streams the rows of a file in a layout, each converted to the
// engine's text form by field number (Row.Fields).
type Reader struct {
	// Accept, when set, turns each row whose fields converted into the
	// caller's record: its error rejects the row, as a conversion error
	// does, except Withheld. It may keep nothing of the Row: the reader
	// reuses it.
	Accept func(row *Row) error
	// Reject, when set, receives each row that fails after the header (at
	// the CSV level, in conversion, in Accept, or as a duplicate key): its
	// line number, the row as read, the reason and the fields it is about
	// (Rejection). Next then skips the row and goes on. Nil stops at the
	// first bad row, with an error naming its line and every bad row after
	// it.
	Reject func(r Rejection)
	// Skip, when set, passes over each row it returns true for, as read
	// (the delimited fields, or the fixed-width line as one item): not
	// converted, accepted or counted, though its line still counts. A
	// reader that splits one file between layouts sets it.
	Skip func(row []string) bool
	// Keep, when set, decides each row whose fields could be cut from it,
	// converted, before Accept: false leaves the row out (not accepted,
	// not rejected, counted in LeftOut), an error rejects it. A row whose
	// fields failed to convert is left out when Keep says so (the fields it
	// tests converted: Row.Bad), else it fails as before. It may keep
	// nothing of the Row: the reader reuses it.
	Keep func(row *Row) (bool, error)
	// Observe, when set, sees every row read after the header whose
	// fields could be cut from it (all but a malformed delimited line),
	// converted, before Accept and whether or not it then converts or is
	// accepted: a field that fails to convert holds its value as read,
	// trimmed. It may keep nothing of the Row: the reader reuses it.
	Observe func(row *Row)
	// Derive, when set, fills in the row's derived fields (Layout.Derived:
	// a field the layout gives by rules or a table, read as blank) once its
	// fields have converted, before Observe, Keep and Accept, so each sees
	// the values. Its error rejects the row, naming the fields it gives
	// (FieldErr). The package reading the records sets it.
	Derive func(row *Row) error

	l       *Layout
	idx     []int   // column index per layout field (delimited files)
	multi   [][]int // column indexes per layout field read from several (delimited files)
	attrIdx []int   // column index per declared attribute (delimited files)
	csv     *CSV
	lines   *bufio.Reader
	fixed   FixedWidthLine
	line    int
	key     int                 // the key field's number (SetKey)
	seen    map[uint64]struct{} // keys read so far; nil checks none
	// named is the field NameRows fills, -1 for none; prefix its names'.
	named  int
	prefix string
	// dataStart is the file's line (row) before the first data row.
	dataStart int
	stats     ReadStats
	// raw is the row's fields as read, by field number, and rawAttrs its
	// declared attributes; both reused across rows.
	raw, rawAttrs []string
	// rawList is, by field number, the cells of each field read from
	// several columns, or its constant list (nil for the others); reused.
	rawList  [][]string
	defaults []string // each field's value when the layout leaves it out
	// codes are the rows' cells, in fields read from several columns, that
	// are not in their code table, counted by value (everyUnknownCode);
	// scanning is set while the reader counts them to the end of the file.
	codes    []codeCount
	scanning bool
	// drop is the row's entries an ignore list drops (nil when the layout
	// ignores none), and ignored the entries dropped in the rows accepted,
	// by field and file value.
	drop    *dropState
	ignored []codeCount
	row     Row
	// onRow, when set, sees each delimited row as read, before conversion.
	onRow func(row []string)
	// onRecord, when set, sees each row's fields as converted (OnRecord).
	onRecord func(get func(field string) string)
	failFast bool
	absent   []AbsentColumn
}

// Row is the row being read, as Accept sees it.
type Row struct {
	// Fields are the row's fields in the engine's text form, by field
	// number: blanks, code tables, scales and date and list formats
	// applied; a field the layout leaves out is its default.
	Fields []string
	attrs  []string
	l      *Layout
	// bad are the fields and attributes that failed to convert (or to be
	// cut from the row) in this row.
	bad []string
}

// Bad reports whether the row's field or attribute name failed to convert.
func (r *Row) Bad(name string) bool { return slices.Contains(r.bad, name) }

// Attribute is the row's declared attribute name as Attributes gives it,
// and whether the layout declares it.
func (r *Row) Attribute(name string) (string, bool) {
	for k, a := range r.l.attrs {
		if a.name != name {
			continue
		}
		v := strings.TrimSpace(r.attrs[k])
		if v == "" && a.blank != nil {
			v = strings.TrimSpace(*a.blank)
		}
		return v, true
	}
	return "", false
}

// Attributes is the row's declared attributes by name: trimmed, a blank one
// its default when the layout gives one. Nil when the layout declares none.
func (r *Row) Attributes() map[string]string {
	if len(r.l.attrs) == 0 {
		return nil
	}
	out := make(map[string]string, len(r.l.attrs))
	for k, a := range r.l.attrs {
		v := strings.TrimSpace(r.attrs[k])
		if v == "" && a.blank != nil {
			v = strings.TrimSpace(*a.blank)
		}
		out[a.name] = v
	}
	return out
}

// OnRecord calls f with each row's fields in the engine's text form (list
// fields separated by |), after conversion and before Accept; a field the
// layout does not map is blank.
func (r *Reader) OnRecord(f func(get func(field string) string)) { r.onRecord = f }

// OnRow calls f with each delimited row as read, before conversion.
func (r *Reader) OnRow(f func(row []string)) { r.onRow = f }

// Stats counts the rows read so far; complete once Next has returned io.EOF.
func (r *Reader) Stats() ReadStats { return r.stats }

// Line is the number of the file's line (row, in a delimited file) last
// read.
func (r *Reader) Line() int { return r.line }

// SetKey makes the field numbered key the rows' key: Unique then fails a
// row whose key an earlier row had. A negative key checks none.
func (r *Reader) SetKey(key int) {
	r.key, r.seen = key, nil
	if key >= 0 {
		r.seen = map[uint64]struct{}{}
	}
}

// NameRows fills the field numbered field, when the layout does not map
// it, with prefix followed by the row's data row number (the first data
// row after the header and the rows to skip is 1): every row then has a
// name for its messages. A layout that maps the field reads it as any
// other.
func (r *Reader) NameRows(field int, prefix string) {
	r.named = -1
	if r.l.mapped(r.l.cat.Fields[field].Name) == nil {
		r.named, r.prefix = field, prefix
	}
}

// DataRow is the data row number of the row last read: 1 for the first
// row after the header and the rows to skip.
func (r *Reader) DataRow() int { return r.line - r.dataStart }

// Unique records the current row's key, and fails, naming the key field,
// when a row Unique passed before had it. Accept calls it once the row is
// otherwise accepted; without a key it passes.
func (r *Reader) Unique() error {
	if r.seen == nil {
		return nil
	}
	v := r.row.Fields[r.key]
	h := fnv.New64a()
	h.Write([]byte(v))
	if _, dup := r.seen[h.Sum64()]; dup {
		name := r.l.cat.Fields[r.key].Name
		return FieldErr(fmt.Errorf("duplicate %s %q", name, v), name)
	}
	r.seen[h.Sum64()] = struct{}{}
	return nil
}

// rowError is a row that failed after the header: a reader with Reject set
// skips it. Other errors (reading the file) stop the reader. values are the
// raw values of the fields err names (FieldError).
type rowError struct {
	records string
	line    int
	err     error
	values  map[string]string
}

func (e *rowError) Error() string { return fmt.Sprintf("%s line %d: %v", e.records, e.line, e.err) }
func (e *rowError) Unwrap() error { return e.err }

// NewReader prepares to read a file in the given layout: it skips the rows
// to skip and reads the header.
func NewReader(in io.Reader, l *Layout) (*Reader, error) {
	return NewReaderWithOptions(in, l, ReaderOptions{})
}

// ReaderOptions configures a read without changing the layout. FailFast stops
// at the first bad row instead of scanning the file to collect every error.
// Default readers retain the engine's existing error collection behavior.
type ReaderOptions struct {
	TrimLeadingSpace bool
	FailFast         bool
	// AbsentColumns reads a column the layout names and the file's header
	// lacks instead of refusing the file: a field reads the column headed
	// with the field's own name (HeaderKey, no alias) when there is one
	// and nothing else the layout reads takes it, else blank; an entry of
	// a field read from several columns, and an attribute, read blank.
	// Absent says which. A file chosen for a format it was not written
	// for (another quarter's) still reads.
	AbsentColumns bool
}

// AbsentColumn is a column the layout names that the file's header lacks
// (ReaderOptions.AbsentColumns): the field or attribute, the heading the
// layout gives, and the file's column read in its place ("": none, so the
// field or attribute reads blank, or the format's value for a blank).
type AbsentColumn struct {
	Name      string
	Attribute bool
	Heading   string
	ReadFrom  string
	// Blank is, when nothing is read in its place, the value the format
	// gives a blank cell (a field's blank:, a list field's blank: for each
	// entry, an attribute's default:), which every record then reads; ""
	// for none, so it reads blank.
	Blank string
}

// ownName is, for each single-column field and each attribute of the
// complete layout l whose column the header lacks, the column it reads in
// its place: the one headed with its own name (HeaderKey, no alias), when
// the header names it once and nothing else l reads takes it (a column
// found by its heading, or given by position, for a field, a list entry or
// an attribute). Fields are resolved in l's order, then attributes. A list
// field's entries have no own name (the name is the list's), so an absent
// entry reads blank. Every reader of a layout
// restricted from l (Only, Without, a copy with constants set) resolves
// against l, so each reads the column the whole format reads.
func ownName(l *Layout, c *CSV) (fields, attrs map[string]int) {
	taken := map[int]bool{}
	take := func(column string, index int) {
		if column == "" {
			taken[index] = true
		} else if i, ok := c.Index(column); ok {
			taken[i] = true
		}
	}
	for _, f := range l.fields {
		switch {
		case f.constant != nil || f.consts != nil:
		case len(f.entries) > 0:
			for _, e := range f.entries {
				take(e.column, e.index)
			}
		default:
			take(f.column, f.index)
		}
	}
	for _, a := range l.attrs {
		if a.constant == nil {
			take(a.column, a.index)
		}
	}
	// own is the column headed with name, when the header names it once
	// and nothing takes it yet; it is then taken.
	own := func(name string) (int, bool) {
		i, ok := c.Index(name)
		if !ok || taken[i] || c.Twice(name) {
			return 0, false
		}
		taken[i] = true
		return i, true
	}
	fields, attrs = map[string]int{}, map[string]int{}
	for _, f := range l.fields {
		if f.column == "" || f.constant != nil || len(f.entries) > 0 {
			continue
		}
		if _, ok := c.Index(f.column); ok {
			continue
		}
		if i, ok := own(f.name); ok {
			fields[f.name] = i
		}
	}
	for _, a := range l.attrs {
		if a.column == "" || a.constant != nil {
			continue
		}
		if _, ok := c.Index(a.column); ok {
			continue
		}
		if i, ok := own(a.name); ok {
			attrs[a.name] = i
		}
	}
	return fields, attrs
}

// Absent are the columns the layout names that the file's header lacks,
// each read from the column headed with its field's name or blank
// (ReaderOptions.AbsentColumns): fields first, in the layout's order;
// nil for none.
func (r *Reader) Absent() []AbsentColumn { return r.absent }

func NewReaderWithOptions(in io.Reader, l *Layout, options ReaderOptions) (*Reader, error) {
	n := len(l.cat.Fields)
	r := &Reader{l: l, idx: make([]int, len(l.fields)), multi: make([][]int, len(l.fields)), attrIdx: make([]int, len(l.attrs)),
		raw: make([]string, n), defaults: make([]string, n), row: Row{Fields: make([]string, n), l: l}, failFast: options.FailFast}
	r.SetKey(-1)
	r.named = -1
	if l.ignores() {
		r.drop = &dropState{at: make([][]int, n)}
	}
	for i, d := range l.cat.Fields {
		r.defaults[i] = d.Default
	}
	if len(l.attrs) > 0 {
		r.rawAttrs = make([]string, len(l.attrs))
		r.row.attrs = r.rawAttrs
	}
	for i, f := range l.fields {
		r.idx[i] = f.index
		switch {
		case f.consts != nil:
			if r.rawList == nil {
				r.rawList = make([][]string, n)
			}
			r.rawList[f.num] = f.consts
		case len(f.entries) > 0:
			if r.rawList == nil {
				r.rawList = make([][]string, n)
			}
			r.rawList[f.num] = make([]string, len(f.entries))
			r.multi[i] = make([]int, len(f.entries))
			for k, e := range f.entries {
				r.multi[i][k] = e.index
			}
		}
	}
	for i, a := range l.attrs {
		r.attrIdx[i] = a.index
	}
	records := l.cat.Records
	if l.FixedWidth {
		r.lines = bufio.NewReaderSize(yamlx.SkipBOM(in), 1<<20)
		for i := 0; i < l.SkipRows; i++ {
			if _, err := r.readLine(); err != nil {
				return nil, fmt.Errorf("%s file: skipping row %d: %w", records, i+1, err)
			}
		}
		r.dataStart = r.line
		return r, nil
	}
	c, err := OpenCSV(in, CSVSpec{Delimiter: l.Delimiter, Header: l.Header, SkipRows: l.SkipRows, TrimLeadingSpace: options.TrimLeadingSpace, ReuseRecord: true})
	if err != nil {
		return nil, fmt.Errorf("%s file: %w", records, err)
	}
	r.csv, r.line = c, c.Records()
	if l.Header {
		var missing, twice []string
		// absent are the single-column fields whose column the header
		// lacks, by the layout's field index (AbsentColumns): each reads
		// the column ownName gives it, else blank.
		var absent []int
		var later []AbsentColumn // list entries, after the fields
		lack := func(i *int, a *field, column, heading string) {
			if !options.AbsentColumns {
				missing = append(missing, fmt.Sprintf("%q (for %s)", column, a.name))
				return
			}
			*i = -1
			got := AbsentColumn{Name: a.name, Heading: heading}
			if a.blank != nil {
				got.Blank = *a.blank // the list's blank applies to each entry
			}
			later = append(later, got)
		}
		for k, f := range l.fields {
			if f.column == "" {
				continue
			}
			if c.Twice(f.column) {
				twice = append(twice, fmt.Sprintf("%q (for %s)", f.column, f.name))
			}
			if i, ok := c.Index(f.column); ok {
				r.idx[k] = i
			} else if options.AbsentColumns {
				r.idx[k] = -1
				absent = append(absent, k)
			} else {
				missing = append(missing, fmt.Sprintf("%q (for %s)", f.column, f.name))
			}
		}
		for k, f := range l.fields {
			for j, e := range f.entries {
				if e.column == "" {
					continue
				}
				if c.Twice(e.column) {
					twice = append(twice, fmt.Sprintf("%q (for %s)", e.column, f.name))
				}
				if i, ok := c.Index(e.column); ok {
					r.multi[k][j] = i
				} else {
					lack(&r.multi[k][j], f, e.column, e.heading)
				}
			}
		}
		var absentAttrs []int
		for k, a := range l.attrs {
			if a.column == "" {
				continue
			}
			if c.Twice(a.column) {
				twice = append(twice, fmt.Sprintf("%q (for attribute %s)", a.column, a.name))
			}
			if i, ok := c.Index(a.column); ok {
				r.attrIdx[k] = i
			} else if options.AbsentColumns {
				r.attrIdx[k] = -1
				absentAttrs = append(absentAttrs, k)
			} else {
				missing = append(missing, fmt.Sprintf("%q (for attribute %s)", a.column, a.name))
			}
		}
		if len(absent) > 0 || len(absentAttrs) > 0 {
			own, ownAttrs := ownName(l.complete(), c)
			for _, k := range absent {
				f := l.fields[k]
				got := AbsentColumn{Name: f.name, Heading: f.heading}
				if f.blank != nil {
					got.Blank = *f.blank
				}
				if i, ok := own[f.name]; ok {
					r.idx[k] = i
					got.ReadFrom, got.Blank = c.Heading(i), ""
				}
				r.absent = append(r.absent, got)
			}
			r.absent = append(r.absent, later...)
			later = nil
			for _, k := range absentAttrs {
				a := l.attrs[k]
				got := AbsentColumn{Name: a.name, Attribute: true, Heading: a.heading}
				if a.blank != nil {
					got.Blank = *a.blank
				}
				if i, ok := ownAttrs[a.name]; ok {
					r.attrIdx[k] = i
					got.ReadFrom, got.Blank = c.Heading(i), ""
				}
				r.absent = append(r.absent, got)
			}
		}
		r.absent = append(r.absent, later...)
		if len(missing) > 0 {
			return nil, MissingColumns(records, missing)
		}
		if len(twice) > 0 {
			return nil, TwiceColumns(records, twice)
		}
	}
	r.dataStart = r.line
	return r, nil
}

func (r *Reader) readLine() (string, error) {
	s, err := r.lines.ReadString('\n')
	if err == io.EOF && s != "" {
		err = nil
	}
	if err != nil {
		return "", err
	}
	r.line++
	return strings.TrimRight(s, "\r\n"), nil
}

// Next reads the next accepted row, or returns io.EOF after the last one.
// With Reject set, a bad row goes to Reject and Next reads on.
func (r *Reader) Next() error {
	for {
		raw, err := r.next()
		if err == nil {
			r.stats.Accepted++
			return nil
		}
		if err == errLeftOut || err == Withheld {
			continue
		}
		if err == errUnknownCode {
			if r.failFast {
				return r.unknownCodesError(nil)
			}
			return r.everyUnknownCode()
		}
		var re *rowError
		if !errors.As(err, &re) {
			return err
		}
		if r.Reject == nil {
			if r.failFast {
				return re
			}
			return r.everyBadRow(re)
		}
		r.stats.Rejected++
		r.Reject(Rejection{Line: re.line, Raw: raw, Reason: re.err.Error(), Fields: ErrFields(re.err), Values: re.values})
	}
}

// MaxRowErrors is how many bad rows an error lists; the rest are counted.
const MaxRowErrors = 50

// everyBadRow reads the rest of the file after a bad row, for a reader
// without Reject, and returns one error listing every bad row (the first
// MaxRowErrors, then a count), so a file is fixed in one pass. A read error
// ends the list and is reported with it.
func (r *Reader) everyBadRow(first *rowError) error {
	errs := []error{first}
	n := 1
	for {
		_, err := r.next()
		if err == nil || err == errLeftOut || err == Withheld {
			continue
		}
		if err == errUnknownCode {
			return r.everyUnknownCode()
		}
		var re *rowError
		if !errors.As(err, &re) {
			if err != io.EOF {
				errs = append(errs, err)
			}
			break
		}
		if n++; n <= MaxRowErrors {
			errs = append(errs, re)
		}
	}
	if n == 1 {
		return errors.Join(errs...)
	}
	if n > MaxRowErrors {
		errs = append(errs, fmt.Errorf("... and %d more bad rows (%d in all)", n-MaxRowErrors, n))
	}
	return fmt.Errorf("%d bad %s rows (run with -reject-rows to skip them):\n%w", n, r.l.cat.Records, errors.Join(errs...))
}

// errLeftOut is next's result for a row Keep left out.
var errLeftOut = errors.New("left out")

// Withheld is Accept's result for a row it holds back to report itself,
// at the end of the read (the in-force reader's records a rate table has
// no row for): the row is neither accepted nor rejected, Reject does not
// see it, and the read goes on.
var Withheld = errors.New("withheld")

// Filtered is Accept's result for a row a record filter passes over (a
// scoped run's records, VB01_5a): neither accepted nor rejected, counted in
// Filtered, and the read goes on.
var Filtered = errors.New("filtered")

// errUnknownCode is next's result for a row holding, in a field read from
// several columns, a value its code table does not have.
var errUnknownCode = errors.New("unknown code")

// codeCount is a value not in a field's code table, and how many cells
// held it.
type codeCount struct {
	field, value string
	cells        int
}

// countCodes adds a row's unknown codes to the reader's counts.
func (r *Reader) countCodes(codes []codeCount) {
	for _, c := range codes {
		k := slices.IndexFunc(r.codes, func(x codeCount) bool { return x.field == c.field && x.value == c.value })
		if k < 0 {
			r.codes = append(r.codes, codeCount{c.field, c.value, 0})
			k = len(r.codes) - 1
		}
		r.codes[k].cells++
	}
}

// everyUnknownCode reads the rest of the file after a row holding a value
// not in the code table of a field read from several columns (an admin
// file's strategy descriptions), counting every such value, and returns one
// error listing them all with the cells holding each: the file's codes are
// fixed in one pass, rather than row by row. It stops the read with or
// without Reject. A read error ends the count and is reported with it.
func (r *Reader) everyUnknownCode() error {
	r.scanning = true
	var readErr error
	for {
		_, err := r.next()
		if err == io.EOF {
			break
		}
		var re *rowError
		if err != nil && err != errUnknownCode && err != errLeftOut && err != Withheld && !errors.As(err, &re) {
			readErr = err
			break
		}
	}
	return r.unknownCodesError(readErr)
}

func (r *Reader) unknownCodesError(readErr error) error {
	var lines []string
	for _, f := range r.l.fields {
		var vals []string
		for _, c := range r.codes {
			if c.field != f.name {
				continue
			}
			cells := "cells"
			if c.cells == 1 {
				cells = "cell"
			}
			vals = append(vals, fmt.Sprintf("%q (%d %s)", c.value, c.cells, cells))
		}
		if len(vals) > 0 {
			lines = append(lines, fmt.Sprintf("  %s: %s", f.name, strings.Join(vals, ", ")))
		}
	}
	err := fmt.Errorf("%s file: values not in their field's values table (add each to the field's values, to its leave_out to leave out the policies holding it, or to its ignore to drop the entry and keep the policy):\n%s", r.l.cat.Records, strings.Join(lines, "\n"))
	return errors.Join(err, readErr)
}

// next reads one row. A row that fails after it was read is a *rowError,
// returned with a copy of the row; a row Keep leaves out is errLeftOut.
func (r *Reader) next() ([]string, error) {
	raw, rawAttrs := r.raw, r.rawAttrs
	var rawRow []string
	var errs FieldErrs
	fail := func(err error) ([]string, error) {
		return rawRow, &rowError{records: r.l.cat.Records, line: r.line, err: err, values: r.l.rawValues(ErrFields(err), raw, r.rawList, rawAttrs)}
	}
	if r.l.FixedWidth {
		var s string
		for {
			var err error
			if s, err = r.readLine(); err != nil {
				return nil, err
			}
			if strings.TrimSpace(s) != "" && (r.Skip == nil || !r.Skip([]string{s})) {
				break
			}
		}
		r.stats.Read++
		rawRow = []string{s}
		r.fixed.Reset(s)
		for _, f := range r.l.fields {
			if f.constant != nil {
				raw[f.num] = *f.constant
				continue
			}
			if f.consts != nil {
				continue // rawList holds them
			}
			if len(f.entries) > 0 {
				cells := r.rawList[f.num]
				for k, e := range f.entries {
					cells[k] = r.fixed.Field(e.start, e.length)
				}
				continue
			}
			raw[f.num] = r.fixed.Field(f.start, f.length)
		}
		for k, a := range r.l.attrs {
			switch {
			case a.constant != nil:
				rawAttrs[k] = *a.constant
			default:
				rawAttrs[k] = r.fixed.Field(a.start, a.length)
			}
		}
	} else {
		var row []string
		var err error
		for {
			row, err = r.csv.Next()
			if err == io.EOF {
				return nil, io.EOF
			}
			r.line = r.csv.Records()
			if err != nil || r.Skip == nil || !r.Skip(row) {
				break
			}
		}
		var pe *csv.ParseError
		if err != nil && !errors.As(err, &pe) {
			return nil, fmt.Errorf("%s line %d: %w", r.l.cat.Records, r.line, err)
		}
		r.stats.Read++
		rawRow = append([]string(nil), row...)
		if err != nil {
			return fail(err)
		}
		if r.onRow != nil {
			r.onRow(row)
		}
		for k, f := range r.l.fields {
			if f.constant != nil {
				raw[f.num] = *f.constant
				continue
			}
			if f.consts != nil {
				continue // rawList holds them
			}
			if len(f.entries) > 0 {
				cells := r.rawList[f.num]
				for j, i := range r.multi[k] {
					var err error
					if cells[j], err = Cell(row, i); err != nil {
						errs.Add(f.name+": "+err.Error(), f.name)
						break
					}
				}
				continue
			}
			var err error
			if raw[f.num], err = Cell(row, r.idx[k]); err != nil {
				errs.Add(f.name+": "+err.Error(), f.name)
			}
		}
		for k, a := range r.l.attrs {
			if a.constant != nil {
				rawAttrs[k] = *a.constant
				continue
			}
			var err error
			if rawAttrs[k], err = Cell(row, r.attrIdx[k]); err != nil {
				errs.Add("attribute "+a.name+": "+err.Error(), a.name)
			}
		}
	}
	col := r.row.Fields
	var codes []codeCount
	cerrs := r.l.convert(raw, r.rawList, col, r.defaults, &codes, r.drop)
	cerrs.Merge(r.l.checkNumberAttrs(rawAttrs))
	cerrs.Merge(r.l.checkAttributeValues(rawAttrs))
	errs.Merge(cerrs)
	if r.named >= 0 {
		col[r.named] = r.prefix + strconv.Itoa(r.DataRow())
	}
	if len(codes) > 0 {
		r.countCodes(codes)
	}
	if r.scanning {
		return nil, nil
	}
	if len(codes) > 0 {
		return nil, errUnknownCode
	}
	if r.Derive != nil {
		if err := r.Derive(&r.row); err != nil {
			errs.Add(err.Error(), ErrFields(err)...)
		}
	}
	if r.Observe != nil {
		r.Observe(&r.row)
	}
	if r.onRecord != nil && cerrs.Empty() {
		r.onRecord(func(name string) string {
			for _, f := range r.l.fields {
				if f.name == name {
					return col[f.num]
				}
			}
			if r.named >= 0 && r.l.cat.Fields[r.named].Name == name {
				return col[r.named]
			}
			return ""
		})
	}
	if r.Keep != nil {
		r.row.bad = append(r.row.bad[:0], errs.fields...)
		keep, err := r.Keep(&r.row)
		if err != nil {
			if errs.Empty() {
				return fail(err)
			}
			errs.Add(err.Error(), ErrFields(err)...)
		} else if !keep {
			r.stats.LeftOut++
			return nil, errLeftOut
		}
	}
	if !errs.Empty() {
		return fail(errs.Joined(""))
	}
	if r.Accept != nil {
		if err := r.Accept(&r.row); err == Withheld {
			return nil, Withheld
		} else if err == Filtered {
			r.stats.Filtered++
			return nil, errLeftOut // passed over as a row Keep leaves out, counted apart
		} else if err != nil {
			return fail(err)
		}
	}
	if r.drop != nil {
		r.countIgnored(r.drop.ignored)
	}
	return nil, nil
}

// dropState is a row's entries to drop: by field number, the positions of
// the entries an ignore list drops (its field's and its aligned fields'),
// and the entries ignored, by field and file value. Reused across rows.
type dropState struct {
	at      [][]int
	ignored []codeCount
}

// IgnoredEntry is a file value a list field's ignore names, and the
// entries holding it dropped from the rows accepted so far.
type IgnoredEntry struct {
	Field, Value string
	Entries      int
}

// countIgnored adds an accepted row's ignored entries to the reader's.
func (r *Reader) countIgnored(row []codeCount) {
	for _, c := range row {
		k := slices.IndexFunc(r.ignored, func(x codeCount) bool { return x.field == c.field && x.value == c.value })
		if k < 0 {
			r.ignored = append(r.ignored, codeCount{c.field, c.value, 0})
			k = len(r.ignored) - 1
		}
		r.ignored[k].cells++
	}
}

// Ignored are the entries the layout's ignore lists dropped from the rows
// accepted so far, by field (in catalog order) and file value (sorted);
// nil for none.
func (r *Reader) Ignored() []IgnoredEntry {
	if len(r.ignored) == 0 {
		return nil
	}
	out := make([]IgnoredEntry, len(r.ignored))
	for i, c := range r.ignored {
		out[i] = IgnoredEntry{Field: c.field, Value: c.value, Entries: c.cells}
	}
	num := func(name string) int { return r.l.cat.Field(name) }
	slices.SortFunc(out, func(a, b IgnoredEntry) int {
		if d := num(a.Field) - num(b.Field); d != 0 {
			return d
		}
		return strings.Compare(a.Value, b.Value)
	})
	return out
}

// isIgnored reports whether the field's ignore names v (trimmed; matched
// without regard to case).
func (f *field) isIgnored(v string) bool {
	return slices.ContainsFunc(f.ignore, func(x string) bool { return strings.EqualFold(x, v) })
}

// mark sets d from a row as read: each entry an ignore list names is
// dropped, with the entries at its position in the fields aligned with
// it, and counted.
func (l *Layout) mark(raw []string, rawList [][]string, d *dropState) {
	for i := range d.at {
		d.at[i] = d.at[i][:0]
	}
	d.ignored = d.ignored[:0]
	for _, f := range l.fields {
		if len(f.ignore) == 0 {
			continue
		}
		var entries []string
		switch {
		case f.multi():
			entries = rawList[f.num]
		case strings.TrimSpace(raw[f.num]) != "":
			entries = strings.Split(strings.TrimSpace(raw[f.num]), f.separator)
		}
		for k, e := range entries {
			if e = strings.TrimSpace(e); e == "" || !f.isIgnored(e) {
				continue
			}
			d.ignored = append(d.ignored, codeCount{field: f.name, value: e, cells: 1})
			for _, n := range f.dropWith {
				if !slices.Contains(d.at[n], k) {
					d.at[n] = append(d.at[n], k)
				}
			}
		}
	}
}

// dropEntries is a list in one cell without the entries at the positions
// given (separated by sep).
func dropEntries(v, sep string, at []int) string {
	parts := strings.Split(v, sep)
	kept := parts[:0]
	for k, p := range parts {
		if !slices.Contains(at, k) {
			kept = append(kept, p)
		}
	}
	return strings.TrimSpace(strings.Join(kept, sep))
}

// rawValues are the raw values, trimmed, of the named fields and declared
// attributes in a row as read (raw and rawAttrs, before code tables); a
// name the layout does not map has none. Nil for no names.
func (l *Layout) rawValues(names []string, raw []string, rawList [][]string, rawAttrs []string) map[string]string {
	if len(names) == 0 {
		return nil
	}
	out := map[string]string{}
	for _, name := range names {
		for _, f := range l.fields {
			switch {
			case f.name != name:
			case f.multi():
				cells := make([]string, len(rawList[f.num]))
				for k, c := range rawList[f.num] {
					cells[k] = strings.TrimSpace(c)
				}
				out[name] = strings.Join(cells, "|")
			default:
				out[name] = strings.TrimSpace(raw[f.num])
			}
		}
		for k, a := range l.attrs {
			if a.name == name && k < len(rawAttrs) {
				out[name] = strings.TrimSpace(rawAttrs[k])
			}
		}
	}
	return out
}

// convert applies blanks, code tables, scaling and date and list formats,
// writing the engine's standard text form of every field into col (the
// default of a field the layout leaves out). Each error names one field; a
// field that fails holds its value as read, trimmed (for Observe).
func (l *Layout) convert(raw []string, rawList [][]string, col, defaults []string, codes *[]codeCount, d *dropState) FieldErrs {
	var errs FieldErrs
	copy(col, defaults)
	var at [][]int // by field number, the entries to drop (ignore:)
	if d != nil {
		l.mark(raw, rawList, d)
		at = d.at
	}
	for _, f := range l.fields {
		var drop []int
		if at != nil {
			drop = at[f.num]
		}
		if f.multi() {
			col[f.num] = f.convertEntries(rawList[f.num], drop, &errs, codes)
			continue
		}
		v := strings.TrimSpace(raw[f.num])
		if len(drop) > 0 && v != "" {
			v = dropEntries(v, f.separator, drop)
		}
		if f.leaveOut != nil && v != "" {
			if e, out := f.leftOut(strings.Split(v, f.separator)); out {
				errs.Add(fmt.Sprintf("%s: %q is set to be left out", f.name, e), f.name)
				col[f.num] = v
				continue
			}
		}
		fromBlank := false
		if v == "" && f.blank != nil {
			v, fromBlank = *f.blank, true // already in engine form: not looked up in values
		}
		if f.values != nil && v != "" && !fromBlank {
			mapped, ok := f.values[v]
			if !ok {
				mapped, ok = f.values[strings.ToUpper(v)]
			}
			if !ok {
				errs.Add(fmt.Sprintf("%s: %q is not in its values table", f.name, v), f.name)
				col[f.num] = v
				continue
			}
			v = strings.TrimSpace(mapped) // the table's engine value, trimmed as a raw value is (a Y/N flag compares it as is)
		}
		switch f.kind {
		case Number:
			if v != "" && !fromBlank && f.scale != 1 { // a blank value is already in engine units: not scaled
				x, err := yamlx.ParseFinite(v)
				if err != nil {
					errs.Add(fmt.Sprintf("%s: %q is not a %s", f.name, v, yamlx.Number(err)), f.name)
					col[f.num] = v
					continue
				}
				if f.values == nil { // mapped values are already in engine units
					v = strconv.FormatFloat(applyScale(x, f.scale), 'g', -1, 64)
				}
			}
		case Date:
			if v != "" {
				parse := func(v string) (time.Time, error) { return time.Parse(f.layout, v) }
				if f.anyDate {
					parse = yamlx.ParseDate
				}
				t, err := parse(v)
				if err != nil {
					errs.Add(fmt.Sprintf("%s: %q does not match its date_format", f.name, v), f.name)
					col[f.num] = v
					continue
				}
				v = t.Format(yamlx.DateLayout)
			}
		case List:
			if v != "" && f.separator != "|" {
				v = strings.ReplaceAll(v, f.separator, "|")
			}
		}
		col[f.num] = v
	}
	return errs
}

// leftOut is the first of a list's entries the field's leave_out names
// (trimmed; matched without regard to case), and whether there is one.
func (f *field) leftOut(entries []string) (string, bool) {
	for _, e := range entries {
		e = strings.TrimSpace(e)
		for _, x := range f.leaveOut {
			if strings.EqualFold(e, x) {
				return e, true
			}
		}
	}
	return "", false
}

// convertEntries is a list field's entries read from several columns (or
// its constant list) in the engine's form, separated by |: each trimmed,
// a blank one its blank value (or kept blank), which is in engine form and
// so is neither looked up nor scaled; any other is either looked up in the
// code table (also in engine units) or scaled. The entries at the positions drop gives (ignore:) are
// left out. An entry leave_out names, or that holds | once converted, is
// the row's error; one the code table does not have is counted in codes
// (everyUnknownCode).
func (f *field) convertEntries(cells []string, drop []int, errs *FieldErrs, codes *[]codeCount) string {
	var b strings.Builder
	pos := 0 // the entry's position in the list read: k less the entries dropped before it
	for k, cell := range cells {
		if len(drop) > 0 && slices.Contains(drop, k) {
			continue
		}
		first := pos == 0
		pos++
		v := strings.TrimSpace(cell)
		fromBlank := false
		if v == "" && f.blank != nil {
			v, fromBlank = strings.TrimSpace(*f.blank), true
		}
		if v != "" && !fromBlank {
			if e, out := f.leftOut([]string{v}); out {
				errs.Add(fmt.Sprintf("%s: %q is set to be left out", f.name, e), f.name)
				continue
			}
			if f.values != nil {
				mapped, ok := f.values[v]
				if !ok {
					mapped, ok = f.values[strings.ToUpper(v)]
				}
				if !ok {
					*codes = append(*codes, codeCount{field: f.name, value: v})
					continue
				}
				v = strings.TrimSpace(mapped)
			}
		}
		if v != "" && !fromBlank && f.scale != 1 {
			x, err := yamlx.ParseFinite(v)
			if err != nil {
				errs.Add(fmt.Sprintf("%s entry %d: %q is not a %s", f.name, k+1, v, yamlx.Number(err)), f.name)
				continue
			}
			if f.values == nil { // mapped values are already in engine units
				v = strconv.FormatFloat(applyScale(x, f.scale), 'g', -1, 64)
			}
		}
		if strings.Contains(v, "|") {
			errs.Add(fmt.Sprintf("%s entry %d: %q holds |, which separates a list's entries", f.name, k+1, v), f.name)
			continue
		}
		if !first {
			b.WriteByte('|')
		}
		b.WriteString(v)
	}
	return b.String()
}

// checkNumberAttrs checks the number attributes' cells in a row as read:
// trimmed, a blank one its default, each must be blank or a finite number.
func (l *Layout) checkNumberAttrs(rawAttrs []string) FieldErrs {
	var errs FieldErrs
	if len(l.numberAttrs) == 0 {
		return errs
	}
	for k, a := range l.attrs {
		if a.kind != Number {
			continue
		}
		v := strings.TrimSpace(rawAttrs[k])
		if v == "" && a.blank != nil {
			v = strings.TrimSpace(*a.blank)
		}
		if v == "" {
			continue
		}
		if _, err := yamlx.ParseFinite(v); err != nil {
			errs.Add(fmt.Sprintf("attribute %s: %q is not a %s (the attribute is kind: number)", a.name, v, yamlx.Number(err)), a.name)
		}
	}
	return errs
}

// checkAttributeValues checks the attributes that list their allowed values
// against a row as read: a cell, trimmed, must be one of them. A blank cell
// is not checked (it takes the attribute's default, or matches as a blank
// does).
func (l *Layout) checkAttributeValues(rawAttrs []string) FieldErrs {
	var errs FieldErrs
	if !l.hasAllowed {
		return errs
	}
	for k, a := range l.attrs {
		if len(a.allowed) == 0 {
			continue
		}
		v := strings.TrimSpace(rawAttrs[k])
		if v == "" || slices.Contains(a.allowed, v) {
			continue
		}
		errs.Add(fmt.Sprintf("%s %q must be %s", a.name, v, orList(a.allowed)), a.name)
	}
	return errs
}

// orList is "A", "A or B" or "A, B or C".
func orList(xs []string) string {
	if len(xs) < 2 {
		return strings.Join(xs, "")
	}
	return strings.Join(xs[:len(xs)-1], ", ") + " or " + xs[len(xs)-1]
}

// applyScale multiplies by scale. A scale of 1/k for a whole number k (0.01,
// 0.0001, ...) divides by k instead, which is correctly rounded: 300 basis
// points become exactly 0.03, the same as reading "0.03".
func applyScale(x, scale float64) float64 {
	if scale < 1 {
		if k := math.Round(1 / scale); k > 1 && math.Abs(1/scale-k) < 1e-9*k {
			return x / k
		}
	}
	return x * scale
}
