package runner

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// fixed formats a number in an output file with the given decimals: a value
// within 1e-9 of 0 (an amount left by rounding once the policies have gone)
// is 0, and a value that rounds to 0 never shows a sign, so no file prints
// -0.000000.
func fixed(x float64, decimals int) string {
	if math.Abs(x) < 1e-9 {
		x = 0
	}
	s := strconv.FormatFloat(x, 'f', decimals, 64)
	if strings.HasPrefix(s, "-") && strings.Trim(s[1:], "0.") == "" {
		return s[1:]
	}
	return s
}

// outFile is an output file being written: to <name>.tmp in its own folder,
// renamed to its name by Close, so an output file is never half-written. A
// file a run does not rewrite stays as it was, and so does one whose writing
// fails or is aborted (Abort removes the temp file). Every output file goes
// through createOutput (an archtest checks).
//
// A CSV file refuses a cell that is not a finite number (cellCheck): the
// write that holds it fails, so the file is dropped as on any failed run,
// and the run fails naming the file, the row and the column. The
// projection's check (projection.NonFiniteError) should stop the run
// first; this is the backstop for every output file.
type outFile struct {
	*os.File
	path  string
	done  bool
	cells *cellCheck // a CSV file's; nil for any other
}

// tmpSuffix is what a file being written is named with.
const tmpSuffix = ".tmp"

// outputCreated, when set (by a test), sees each output file's path as it
// is started.
var outputCreated func(path string)

// createOutput starts writing the output file at path.
func createOutput(path string) (*outFile, error) {
	if outputCreated != nil {
		outputCreated(path)
	}
	f, err := os.Create(path + tmpSuffix)
	if err != nil {
		return nil, err
	}
	o := &outFile{File: f, path: path}
	if strings.EqualFold(filepath.Ext(path), ".csv") {
		o.cells = &cellCheck{file: outputName(path), lineStart: true}
	}
	return o, nil
}

// outputName is an output file as a message names it: the file and its
// folder (a line's, a scenario's).
func outputName(path string) string {
	dir := filepath.Base(filepath.Dir(path))
	if dir == "." || dir == string(filepath.Separator) {
		return filepath.Base(path)
	}
	return dir + "/" + filepath.Base(path)
}

// Write writes p to the file, or fails, writing nothing of p, on a CSV
// cell in it that is not a finite number.
func (o *outFile) Write(p []byte) (int, error) {
	if o.cells != nil {
		if err := o.cells.scan(p); err != nil {
			return 0, err
		}
	}
	return o.File.Write(p)
}

// WriteString is Write of s.
func (o *outFile) WriteString(s string) (int, error) { return o.Write([]byte(s)) }

// ReadFrom copies r through Write (io.Copy would otherwise use the os.File's).
func (o *outFile) ReadFrom(r io.Reader) (int64, error) {
	return io.Copy(struct{ io.Writer }{o}, r)
}

// Close finishes the file: it closes the temp file and renames it to the
// file's name. On an error the temp file is removed. A second Close, or a
// Close after Abort, does nothing.
func (o *outFile) Close() error {
	if o == nil || o.done {
		return nil
	}
	o.done = true
	err := o.File.Close()
	if err == nil && o.cells != nil {
		err = o.cells.finish() // a last row with no line end
	}
	if err == nil {
		err = os.Rename(o.File.Name(), o.path)
	}
	if err != nil {
		os.Remove(o.File.Name())
	} else {
		recordWrittenOutput(o.path)
	}
	return err
}

// Abort drops the file: it closes and removes the temp file, leaving any
// earlier file of that name as it was. It does nothing after Close.
func (o *outFile) Abort() {
	if o == nil || o.done {
		return
	}
	o.done = true
	o.File.Close()
	os.Remove(o.File.Name())
}

// flushClose flushes w and finishes f, or aborts f when w had an error.
func flushClose(w *csv.Writer, f *outFile) error {
	w.Flush()
	if err := w.Error(); err != nil {
		f.Abort()
		return err
	}
	return f.Close()
}

// writeCSV writes the output file at path: header, then what rows writes.
// The file is dropped when rows returns an error, or writing fails.
func writeCSV(path string, header []string, rows func(w *csv.Writer) error) error {
	f, err := createOutput(path)
	if err != nil {
		return err
	}
	w := csv.NewWriter(f)
	w.Write(header)
	if err := rows(w); err != nil {
		f.Abort()
		return err
	}
	return flushClose(w, f)
}

// csvOut is an output CSV file written over a run (rows added as they come)
// and finished by close or dropped by abort, whichever comes first.
type csvOut struct {
	f      *outFile
	w      *csv.Writer
	closed bool
}

// newCSVOut starts writing the output file at path.
func newCSVOut(path string) (csvOut, error) {
	f, err := createOutput(path)
	if err != nil {
		return csvOut{}, err
	}
	return csvOut{f: f, w: csv.NewWriter(f)}, nil
}

// abort drops the file unless it was closed.
func (c *csvOut) abort() {
	if !c.closed {
		c.closed = true
		c.f.Abort()
	}
}

// close finishes the file; nothing once closed or aborted.
func (c *csvOut) close() error {
	if c.closed {
		return nil
	}
	c.closed = true
	return flushClose(c.w, c.f)
}

// outputWatch records the output files completed under a folder while it
// is watched (watchOutputs), so a scenario or sensitivity that fails can
// remove exactly what this run wrote, and nothing else in its folder.
type outputWatch struct {
	dir   string
	mu    sync.Mutex
	paths []string
}

// watches are the folders being watched.
var watches struct {
	mu   sync.Mutex
	list []*outputWatch
}

// watchOutputs starts recording the output files completed under dir; stop
// ends it.
func watchOutputs(dir string) (w *outputWatch, stop func()) {
	w = &outputWatch{dir: filepath.Clean(dir)}
	watches.mu.Lock()
	watches.list = append(watches.list, w)
	watches.mu.Unlock()
	return w, func() {
		watches.mu.Lock()
		defer watches.mu.Unlock()
		watches.list = slices.DeleteFunc(watches.list, func(x *outputWatch) bool { return x == w })
	}
}

// recordWrittenOutput records a replaced file in each watch whose folder
// holds it. A file whose replacement failed or was aborted is not recorded.
func recordWrittenOutput(path string) {
	watches.mu.Lock()
	defer watches.mu.Unlock()
	path = filepath.Clean(path)
	for _, w := range watches.list {
		if strings.HasPrefix(path, w.dir+string(filepath.Separator)) {
			w.mu.Lock()
			w.paths = append(w.paths, path)
			w.mu.Unlock()
		}
	}
}

// remove removes the files recorded, then the folders in existed's keys
// that did not exist before (existed false) and are left empty, deepest
// first. Close and Abort clean up temp files; anything else stays.
func (w *outputWatch) remove(existed map[string]bool) error {
	w.mu.Lock()
	paths := slices.Clone(w.paths)
	w.mu.Unlock()
	for _, p := range paths {
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	dirs := slices.Collect(maps.Keys(existed))
	slices.SortFunc(dirs, func(a, b string) int { return len(b) - len(a) })
	for _, d := range dirs {
		if existed[d] {
			continue
		}
		if ents, err := os.ReadDir(d); err == nil && len(ents) == 0 {
			if err := os.Remove(d); err != nil {
				return err
			}
		}
	}
	return nil
}

// existing reports, for each folder, whether it exists now.
func existing(dirs ...string) map[string]bool {
	out := map[string]bool{}
	for _, d := range dirs {
		_, err := os.Stat(d)
		out[filepath.Clean(d)] = err == nil
	}
	return out
}

// WriteCSVFile writes a CSV output file outside a run (a reporting close's
// per-record file, US4: vm20_reserves.csv) through createOutput: its comment
// lines first ("# " each), then the header and the rows; the file is renamed
// into place only when complete.
func WriteCSVFile(path string, comments []string, header []string, rows [][]string) (err error) {
	f, err := createOutput(path)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			f.Abort()
		}
	}()
	for _, c := range comments {
		if _, err := f.WriteString("# " + c + "\n"); err != nil {
			return err
		}
	}
	w := csv.NewWriter(f)
	if err := w.Write(header); err != nil {
		return err
	}
	if err := w.WriteAll(rows); err != nil {
		return err
	}
	return f.Close()
}

// cellCheck reads a CSV output file as it is written (RFC 4180, as
// encoding/csv writes it: fields quoted when they need it, quotes doubled,
// lines ending in \n) and refuses a cell the program wrote as a number that
// is not finite: NaN, +Inf, -Inf or Inf. A column of text is never checked:
// one the header names as text (textColumns: a record's id, a plan code, a
// line, a name), or one holding a cell that is text anywhere in the file
// (an in-force attribute), so a record whose id is Inf runs as before. A
// suspect cell is the file's error when the file is closed (finish), the
// whole column read. Comment lines ("# ...") before the header are passed
// over. It holds the header, the current row's identifying columns
// (identifyingColumns) and the first suspect cell of each column, no more.
type cellCheck struct {
	file        string
	header      []string // nil until the header row ends
	headerNames []string // the header's names read so far
	ids         []int    // the header's identifying columns, in its order
	row         int      // data rows ended
	col         int      // the field being read
	field       []byte
	quoted      bool // the field started with a quote
	inQuote     bool
	quoteEnd    bool // a quote inside a quoted field: its end, or the first of a doubled quote
	comment     bool
	lineStart   bool
	idVals      [][]byte  // the row's identifying columns' values, in ids' order
	text        []bool    // by column: text, never checked
	suspects    []suspect // the first suspect cell of each column, in row order
	err         error
}

// suspect is a cell that is not a finite number in a column not known, as
// yet, to be text: its column and its refusal, built when it is seen.
type suspect struct {
	col int
	err error
}

// textColumns are the columns the header names as text: identifiers,
// labels and names, never a number the program wrote.
var textColumns = []string{"id", "record", "record_id", "policy_id", "model_point", "plan_code", "line", "line_of_business", "group", "unit",
	"treaty", "treaties", "name", "names", "sensitivity", "cohort", "sex", "smoker", "uw_class", "block", "entity", "segment", "member",
	"owner", "level", "product", "reserve_method", "mortality_table", "basis", "status", "note", "notes", "warning", "message", "file", "path"}

// identifyingColumns are the columns an error names a row by, where a file
// has them.
var identifyingColumns = []string{"line", "line_of_business", "sensitivity", "scenario", "id", "record", "model_point", "plan_code", "group", "unit", "treaty", "month", "year"}

// maxKeep is the most of a field kept: a header name or an identifying
// value; a longer field is never a number's text.
const maxKeep = 256

// scan reads p, the next bytes of the file.
func (c *cellCheck) scan(p []byte) error {
	if c.err != nil {
		return c.err
	}
	for _, b := range p {
		if c.comment {
			if b == '\n' {
				c.comment, c.lineStart = false, true
			}
			continue
		}
		if c.lineStart {
			c.lineStart = false
			if c.header == nil && b == '#' {
				c.comment = true
				continue
			}
		}
		if c.inQuote {
			switch {
			case c.quoteEnd && b == '"':
				c.keep(b)
				c.quoteEnd = false
				continue
			case c.quoteEnd:
				c.inQuote, c.quoteEnd = false, false // the field's closing quote: b is read below
			case b == '"':
				c.quoteEnd = true
				continue
			default:
				c.keep(b)
				continue
			}
		}
		switch b {
		case ',':
			c.endField()
		case '\n':
			c.endField()
			c.endRow()
			if c.err != nil {
				return c.err
			}
		case '\r':
		case '"':
			if len(c.field) == 0 && !c.quoted {
				c.quoted, c.inQuote = true, true
				continue
			}
			c.keep(b)
		default:
			c.keep(b)
		}
	}
	return nil
}

func (c *cellCheck) keep(b byte) {
	if len(c.field) < maxKeep {
		c.field = append(c.field, b)
	}
}

// startedRow reports whether a row has begun and not ended.
func (c *cellCheck) startedRow() bool { return c.col > 0 || len(c.field) > 0 || c.quoted }

// endField ends the field being read.
func (c *cellCheck) endField() {
	if c.header == nil {
		c.headerNames = append(c.headerNames, string(c.field))
	} else {
		if k := slices.Index(c.ids, c.col); k >= 0 {
			c.idVals[k] = append(c.idVals[k][:0], c.field...)
		}
		if c.col >= len(c.text) {
			c.text = append(c.text, make([]bool, c.col+1-len(c.text))...)
		}
		switch {
		case c.text[c.col]:
		case !c.quoted && notFiniteText(c.field):
			if !slices.ContainsFunc(c.suspects, func(s suspect) bool { return s.col == c.col }) {
				c.suspects = append(c.suspects, suspect{c.col, c.error(c.columnName(c.col), string(c.field))})
			}
		case isText(c.field):
			c.text[c.col] = true
		}
	}
	c.col++
	c.field, c.quoted, c.inQuote, c.quoteEnd = c.field[:0], false, false, false
}

// endRow ends the row: the header's sets the identifying columns; a data
// row with a cell that is not finite is the file's error.
func (c *cellCheck) endRow() {
	if c.header == nil {
		c.header, c.headerNames = c.headerNames, nil
		for _, name := range identifyingColumns {
			if i := slices.Index(c.header, name); i >= 0 {
				c.ids = append(c.ids, i)
			}
		}
		slices.Sort(c.ids)
		c.idVals = make([][]byte, len(c.ids))
		c.text = make([]bool, len(c.header))
		for i, name := range c.header {
			c.text[i] = slices.Contains(textColumns, name)
		}
	} else {
		c.row++
		for k := range c.idVals {
			c.idVals[k] = c.idVals[k][:0]
		}
	}
	c.col, c.lineStart = 0, true
}

// finish ends a last row written with no line end.
func (c *cellCheck) finish() error {
	if c.err == nil && c.startedRow() {
		c.endField()
		c.endRow()
	}
	if c.err == nil {
		for _, s := range c.suspects {
			if s.col >= len(c.text) || !c.text[s.col] {
				c.err = s.err
				break
			}
		}
	}
	return c.err
}

// columnName is column i's name in the header, or its number.
func (c *cellCheck) columnName(i int) string {
	if i < len(c.header) && c.header[i] != "" {
		return c.header[i]
	}
	return "column " + strconv.Itoa(i+1)
}

// error is the refusal of the current row's cell of column, holding text:
// the file, the row (from 1, after the header) and its identifying columns
// (those read so far: they come first in every output file), the column
// and the text.
func (c *cellCheck) error(column, text string) error {
	var ids []string
	for k, i := range c.ids {
		if v := c.idVals[k]; len(v) > 0 {
			ids = append(ids, c.header[i]+" "+string(v))
		}
	}
	where := fmt.Sprintf("row %d", c.row+1)
	if len(ids) > 0 {
		where += " (" + strings.Join(ids, ", ") + ")"
	}
	return fmt.Errorf("%s, %s: %s = %s %s, so the file is not written", c.file, where, column, text, yamlx.ErrNotFinite)
}

// isText reports whether a cell is text: not empty, and not the text of a
// number (digits, a sign, a point, an exponent; a date reads so too).
func isText(b []byte) bool {
	for _, x := range b {
		if !('0' <= x && x <= '9' || x == '+' || x == '-' || x == '.' || x == 'e' || x == 'E') {
			return true
		}
	}
	return false
}

// notFiniteText reports whether a cell is the text of a number that is not
// finite, as strconv and fmt format one.
func notFiniteText(b []byte) bool {
	switch string(b) {
	case "NaN", "+Inf", "-Inf", "Inf":
		return true
	}
	return false
}
