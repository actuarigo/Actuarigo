package layout

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// The rules of a delimited file, for every reader of one: the record
// files' Reader and the scenario files (scenarios.readTable). A delimiter
// may be a word; skip_rows counts CSV records; header names match without
// regard to case, after trimming; a whitespace-only line is skipped.

// Delimiter reads a file.delimiter: one character, or a word for one (tab
// or \t, comma, pipe).
func Delimiter(s string) (rune, error) {
	d := s
	switch strings.ToLower(s) {
	case "tab", `\t`:
		d = "\t"
	case "comma":
		d = ","
	case "pipe":
		d = "|"
	}
	if r := []rune(d); len(r) == 1 && d != `"` && d != "\n" && d != "\r" {
		return r[0], nil
	}
	return 0, fmt.Errorf("file.delimiter %q must be a single character (or tab, comma, pipe)", s)
}

// SkipRows checks a file.skip_rows.
func SkipRows(n int) error { return yamlx.NonNegativeInt("file.skip_rows", n) }

// Column is a delimited file's column: by header name, or by position.
type Column struct {
	// Heading is the header name as the layout gives it, trimmed; "" for a
	// column given by position.
	Heading string
	// Index is the 0-based column: the position's, or the header's once
	// found (CSV.Find).
	Index int
}

// ColumnAt checks a column given by header name (column) or by 1-based
// position, exactly one of them, in a file with or without a header row.
func ColumnAt(column *string, position *int, header bool) (Column, error) {
	switch {
	case (column == nil) == (position == nil):
		return Column{}, errors.New("give exactly one of column (a header name) or position (a 1-based column number)")
	case column != nil:
		if !header {
			return Column{}, errors.New("column names need file.header: true; use position instead")
		}
		return Column{Heading: strings.TrimSpace(*column), Index: -1}, nil
	default:
		if err := yamlx.AtLeastInt("position", *position, 1); err != nil {
			return Column{}, yamlx.Hint(err, "positions are 1-based")
		}
		return Column{Index: *position - 1}, nil
	}
}

// HeaderKey is a header name as it is matched: trimmed, in lower case. The
// asset readers' header pre-read matches by it too.
func HeaderKey(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

// CSVSpec is how a delimited file is read.
type CSVSpec struct {
	Delimiter rune
	Header    bool // the first record after SkipRows names the columns
	SkipRows  int  // CSV records to skip first
	// TrimLeadingSpace and ReuseRecord are the csv.Reader's.
	TrimLeadingSpace, ReuseRecord bool
}

// CSV reads a delimited file's records under a CSVSpec.
type CSV struct {
	r       *csv.Reader
	header  map[string]int
	twice   map[string]bool // header keys named more than once
	names   []string        // the header's headings as the file gives them
	records int
}

// OpenCSV skips the records to skip and reads the header. Its errors name
// neither the file nor its kind: the caller prefixes them ("in-force file:
// ").
func OpenCSV(in io.Reader, s CSVSpec) (*CSV, error) {
	c := &CSV{r: yamlx.NewCSVReader(in)}
	c.r.Comma, c.r.FieldsPerRecord = s.Delimiter, -1
	c.r.TrimLeadingSpace, c.r.ReuseRecord = s.TrimLeadingSpace, s.ReuseRecord
	for i := 0; i < s.SkipRows; i++ {
		if _, err := c.r.Read(); err != nil {
			return nil, fmt.Errorf("skipping row %d: %w", i+1, err)
		}
		c.records++
	}
	if s.Header {
		row, err := c.r.Read()
		switch {
		case errors.Is(err, io.EOF) && c.records == 0:
			return nil, errors.New("the file is empty: it has no header row naming its columns")
		case errors.Is(err, io.EOF):
			return nil, fmt.Errorf("the file has no header row naming its columns after the %d rows it skips", c.records)
		case err != nil:
			return nil, fmt.Errorf("reading header: %w", err)
		}
		c.records++
		c.header = make(map[string]int, len(row))
		c.names = slices.Clone(row)
		for i, h := range row {
			k := HeaderKey(h)
			if _, ok := c.header[k]; ok {
				if c.twice == nil {
					c.twice = map[string]bool{}
				}
				c.twice[k] = true // a reader refuses a lookup of k (Twice)
			}
			c.header[k] = i
		}
	}
	return c, nil
}

// Index is the 0-based column of a header name, and whether the header has
// it.
func (c *CSV) Index(heading string) (int, bool) {
	i, ok := c.header[HeaderKey(heading)]
	return i, ok
}

// Heading is the header's i-th heading as the file gives it, trimmed.
func (c *CSV) Heading(i int) string {
	if i < 0 || i >= len(c.names) {
		return ""
	}
	return strings.TrimSpace(c.names[i])
}

// Twice reports whether the header names a heading more than once (in any
// case, around spaces): which column it means is ambiguous, so a reader
// refuses it (TwiceColumns) rather than taking either.
func (c *CSV) Twice(heading string) bool { return c.twice[HeaderKey(heading)] }

// TwiceColumns is the error for the header names a file's header gives more
// than once, each as "\"name\" (for its use)"; records names the file's
// kind ("in-force").
func TwiceColumns(records string, twice []string) error {
	return fmt.Errorf("%s file header names column %s more than once, so which column to read is ambiguous", records, strings.Join(twice, ", "))
}

// Find sets a column given by name to its index in the header, and
// reports whether the header has it; a column given by position is found.
func (c *CSV) Find(col *Column) bool {
	if col.Heading == "" {
		return true
	}
	i, ok := c.Index(col.Heading)
	if ok {
		col.Index = i
	}
	return ok
}

// MissingColumns is the error for the header names a file's header lacks,
// each as "\"name\" (for its use)"; records names the file's kind
// ("in-force").
func MissingColumns(records string, missing []string) error {
	return fmt.Errorf("%s file header has no column %s", records, strings.Join(missing, ", "))
}

// Next reads the next record, passing over a whitespace-only line, or
// returns io.EOF after the last. A record the CSV reader cannot split is
// its error (a *csv.ParseError), with the record as far as read.
func (c *CSV) Next() ([]string, error) {
	for {
		row, err := c.r.Read()
		if err == io.EOF {
			return nil, io.EOF
		}
		c.records++
		if err == nil && len(row) == 1 && strings.TrimSpace(row[0]) == "" {
			continue
		}
		return row, err
	}
}

// Records counts the records read so far: those skipped, the header and
// the whitespace-only lines included.
func (c *CSV) Records() int { return c.records }

// Line is the file line the record Next last returned starts on (after a
// record it could not split, the line it failed on is in the error).
func (c *CSV) Line() int {
	n, _ := c.r.FieldPos(0)
	return n
}

// Cell is a delimited row's 0-based cell i, or an error when the row is
// shorter.
func Cell(row []string, i int) (string, error) {
	if i < 0 {
		return "", nil // a column the file lacks, read blank (ReaderOptions.AbsentColumns)
	}
	if i >= len(row) {
		return "", fmt.Errorf("the row has %d columns, expected column %d", len(row), i+1)
	}
	return row[i], nil
}
