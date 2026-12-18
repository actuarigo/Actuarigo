package yamlx

import (
	"bufio"
	"bytes"
	"encoding/csv"
	"fmt"
	"io"
	"strings"
)

// CSV input goes through one opener that drops a UTF-8 byte-order mark
// (the project rules, Conventions): Excel's "CSV UTF-8" starts the file with one,
// and the first column's name would otherwise carry it. An archtest forbids
// csv.NewReader outside NewCSVReader.

const bom = "\ufeff"

// TrimBOM removes one initial UTF-8 byte-order mark from a line already read
// from the start of a file.
func TrimBOM(line string) string { return strings.TrimPrefix(line, bom) }

// SkipBOM returns r without a leading UTF-8 byte-order mark (EF BB BF), and
// nothing else changed.
func SkipBOM(r io.Reader) io.Reader {
	br, ok := r.(*bufio.Reader)
	if !ok {
		br = bufio.NewReader(r)
	}
	if b, err := br.Peek(len(bom)); err == nil && bytes.Equal(b, []byte(bom)) {
		br.Discard(len(bom))
	}
	return br
}

// NewCSVReader is csv.NewReader on r without a leading byte-order mark. The
// caller sets its own options (Comma, FieldsPerRecord, TrimLeadingSpace,
// ReuseRecord) as before.
func NewCSVReader(r io.Reader) *csv.Reader {
	return csv.NewReader(SkipBOM(r))
}

// NewCSVLineReader parses a physical line of a CSV sample. The caller has
// already removed the file's optional initial byte-order mark, so a mark
// anywhere on this line is data.
func NewCSVLineReader(line string) *csv.Reader {
	return csv.NewReader(strings.NewReader(line))
}

// HeadedCSV reads a small CSV whose header starts with fixed names
// (tenor,rate; date,rate; rating): the generators' starting curve and rate
// history, the spread table. The names match without regard to case, after
// trimming; cells are trimmed of leading space; whitespace-only lines are
// skipped; a row with too few (or too many) cells is an error naming the
// file, the line and the count expected. Line numbers are the CSV reader's
// own, so they are right after a quoted cell over several lines.
type HeadedCSV struct {
	// Header is the header row as read.
	Header []string
	// Min is the cells a row needs (the header names' count unless set),
	// and Max the most it may have (0: no limit).
	Min, Max int
	r        *csv.Reader
	name     string
	offset   int
}

// ReadHeadedCSV reads the header of a CSV that name names in errors (its
// path; "" when the caller names it), after any lines that start with #
// (a header comment, CommentRecord). A header that does not start with
// names is the error "the header must be " + must.
func ReadHeadedCSV(r io.Reader, name, must string, names ...string) (*HeadedCSV, error) {
	return readHeadedCSV(r, name, must, 0, names...)
}

// ReadHeadedTableCSV separates table metadata before opening a fixed-header CSV.
func ReadHeadedTableCSV(r io.Reader, name, must string, names ...string) (*HeadedCSV, TableMetadata, error) {
	m, body, skipped, err := TableMetadataReader(r)
	if err != nil {
		return nil, m, fmt.Errorf("%s: %w", name, err)
	}
	out, err := readHeadedCSV(body, name, must, skipped, names...)
	return out, m, err
}

func readHeadedCSV(r io.Reader, name, must string, offset int, names ...string) (*HeadedCSV, error) {
	h := &HeadedCSV{r: NewCSVReader(r), name: name, Min: len(names), offset: offset}
	h.r.FieldsPerRecord, h.r.TrimLeadingSpace = -1, true
	head, err := h.r.Read()
	for err == nil && CommentRecord(head) { // a header comment (a shipped table's source)
		head, err = h.r.Read()
	}
	if err == io.EOF {
		return nil, h.Errorf("the file is empty; the header must be %s", must)
	}
	if err != nil {
		return nil, h.wrap(err)
	}
	ok := len(head) >= len(names)
	for i := 0; ok && i < len(names); i++ {
		ok = strings.EqualFold(strings.TrimSpace(head[i]), names[i])
	}
	if !ok {
		return nil, h.Errorf("line %d: the header must be %s", h.Line(), must)
	}
	h.Header = head
	return h, nil
}

// Next is the next row, or io.EOF after the last.
func (h *HeadedCSV) Next() ([]string, error) {
	for {
		row, err := h.r.Read()
		if err == io.EOF {
			return nil, io.EOF
		}
		if err != nil {
			return nil, h.wrap(err)
		}
		if len(row) == 1 && strings.TrimSpace(row[0]) == "" {
			continue
		}
		short, long := len(row) < h.Min, h.Max > 0 && len(row) > h.Max
		switch {
		case (short || long) && h.Min == h.Max:
			return nil, h.Errorf("line %d: the row has %d cells, expected %d", h.Line(), len(row), h.Min)
		case short:
			return nil, h.Errorf("line %d: the row has %d cells, expected at least %d", h.Line(), len(row), h.Min)
		case long:
			return nil, h.Errorf("line %d: the row has %d cells, expected at most %d", h.Line(), len(row), h.Max)
		}
		return row, nil
	}
}

// Line is the line the row last read starts on.
func (h *HeadedCSV) Line() int {
	n, _ := h.r.FieldPos(0)
	return n + h.offset
}

// Errorf is an error about the file: its name (when it has one), then the
// message.
func (h *HeadedCSV) Errorf(format string, a ...any) error {
	return h.wrap(fmt.Errorf(format, a...))
}

func (h *HeadedCSV) wrap(err error) error {
	if h.name == "" {
		return err
	}
	return fmt.Errorf("%s: %w", h.name, err)
}

// CommentRecord reports whether a CSV record read before a file's header
// is a comment line: its first cell starts with #. A header never does, so
// a file that loads today reads the same.
func CommentRecord(rec []string) bool {
	return len(rec) > 0 && strings.HasPrefix(strings.TrimSpace(rec[0]), "#")
}
