// Package tablebook is the table tab format (XL1a; XL_overview D3, D4, D8,
// P1): a table file as one workbook tab and a tab back as a table file,
// and a workbook of tables. It knows nothing of models: a table in (its
// free comment lines, its header lines, its CSV header and rows), a tab
// out, and back. XL2a's export and XL2b's import build on it.
//
// The tab layout:
//
//	row 1      A1 the marker "Actuarigo table"
//	rows 2–12  eleven settings, label in A, value in B (blank for none):
//	           Name, Kind, For, Source, Table date, Prescribed, Units,
//	           Between rows, Past last row, Past last column, Notes
//	row 13     blank
//	row 14     the grid's header
//	row 15 on  the data, from column A
//
// A long table whose last two columns before its rate are indexes is
// written as a grid: its key columns and first index lead, the corner cell
// names both indexes ("Issue age \ Policy year") and the second index's
// values run across. Any other table is its columns as they are, which is
// also the long form an import accepts (D4).
package tablebook

import (
	"bufio"
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// Table is a table file's parts.
type Table struct {
	// Notes are the file's free comment lines (P1), without their "#":
	// the lines before "# actuarigo table: 1" (a VM-20 file's prose and
	// its unvetted note), and any comment line that is no header line.
	Notes []string
	// Metadata are the header lines (yamlx.TableMetadata).
	Metadata yamlx.TableMetadata
	Header   []string
	Rows     [][]string
}

// ParseTable splits a table file's bytes into its parts. A blank record is
// skipped, as the loaders skip it.
func ParseTable(data []byte) (*Table, error) {
	t := &Table{}
	m, body, _, err := yamlx.TableMetadataReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	t.Metadata = m
	// The free comment lines: every comment line before the CSV header that
	// TableMetadataReader did not read as the declaration or a header line.
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 64<<10), len(data)+1)
	declared := false
	for sc.Scan() {
		text := strings.TrimSpace(strings.TrimPrefix(sc.Text(), "\ufeff"))
		if text == "" {
			continue
		}
		if !strings.HasPrefix(text, "#") {
			break
		}
		line := strings.TrimPrefix(text, "#")
		if key, _, ok := strings.Cut(strings.TrimSpace(line), ":"); ok {
			key = strings.ToLower(strings.ReplaceAll(strings.TrimSpace(key), "_", " "))
			if key == "actuarigo table" {
				declared = true
				continue
			}
			if declared {
				continue // a header line (TableMetadataReader refused any other)
			}
		}
		t.Notes = append(t.Notes, strings.TrimPrefix(line, " "))
	}
	cr := yamlx.NewCSVReader(body)
	cr.FieldsPerRecord = -1
	for {
		rec, err := cr.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if blankRecord(rec) {
			continue
		}
		if t.Header == nil {
			t.Header = rec
			continue
		}
		if yamlx.CommentRecord(rec) {
			t.Notes = append(t.Notes, strings.TrimPrefix(strings.TrimPrefix(strings.Join(rec, ","), "#"), " "))
			continue
		}
		t.Rows = append(t.Rows, rec)
	}
	if t.Header == nil {
		return nil, errors.New("the table has no header row")
	}
	for i, r := range t.Rows {
		if len(r) > len(t.Header) {
			return nil, fmt.Errorf("row %d has %d cells, more than the header's %d", i+1, len(r), len(t.Header))
		}
	}
	return t, nil
}

func blankRecord(rec []string) bool {
	for _, c := range rec {
		if strings.TrimSpace(c) != "" {
			return false
		}
	}
	return true
}

// Bytes is the table file: the notes as comment lines, the header lines
// (yamlx.TableMetadata.WriteTo), then the CSV header and rows.
func (t *Table) Bytes() ([]byte, error) {
	var b bytes.Buffer
	for _, n := range t.Notes {
		if strings.ContainsAny(n, "\r\n") {
			return nil, errors.New("a note must fit on one line")
		}
		if n == "" {
			b.WriteString("#\n")
		} else {
			b.WriteString("# " + n + "\n")
		}
	}
	if _, err := t.Metadata.WriteTo(&b); err != nil {
		return nil, err
	}
	w := csv.NewWriter(&b)
	if err := w.Write(t.Header); err != nil {
		return nil, err
	}
	for _, r := range t.Rows {
		if err := w.Write(r); err != nil {
			return nil, err
		}
	}
	w.Flush()
	return b.Bytes(), w.Error()
}

// ColumnWord is a CSV column's name as a tab shows it (the overview's
// naming rule): _ as a space and a capital first letter (issue_age →
// Issue age). A name that is not all lower case letters, digits and _
// (SP500, Asset ID) is shown as it is, so that ColumnName gives it back.
func ColumnWord(name string) string {
	if !lowerName.MatchString(name) {
		return name
	}
	w := strings.ReplaceAll(name, "_", " ")
	return strings.ToUpper(w[:1]) + w[1:]
}

// ColumnName is a tab's column word as the CSV names it: ColumnWord's
// reverse (Issue age → issue_age; also issue age, issue_age). A word that
// ColumnWord would not have written (SP500, Asset ID) is the name as it is.
func ColumnName(word string) string {
	w := strings.TrimSpace(word)
	if !wordName.MatchString(w) {
		return w
	}
	return strings.ToLower(w[:1]) + strings.ReplaceAll(strings.Join(strings.Fields(w[1:]), " "), " ", "_")
}

var (
	lowerName = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	wordName  = regexp.MustCompile(`^[A-Za-z][a-z0-9 ]*$`)
)

// numberRE is a cell's text written as a number: a plain decimal, with an
// optional exponent, and no leading zero before other digits ("01" and
// "+1" stay text: a key that only looks like a number).
var numberRE = regexp.MustCompile(`^-?(0|[1-9][0-9]*)(\.[0-9]+)?([eE][+-]?[0-9]+)?$`)

// asNumber is a cell text's number, and whether it is written as one.
func asNumber(s string) (float64, bool) {
	if !numberRE.MatchString(s) {
		return 0, false
	}
	x, err := yamlx.ParseFinite(s)
	return x, err == nil
}

// asValue is an index's or a rate's number, read as the engine's loaders
// read it (yamlx.ParseFinite, so 01 is 1), and whether it is one.
func asValue(s string) (float64, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false
	}
	x, err := yamlx.ParseFinite(s)
	return x, err == nil
}

// numberText is a number as a table file holds it: its shortest decimal
// form, with no exponent, −0 as 0.
func numberText(x float64) string {
	if x == 0 {
		x = 0
	}
	return strconv.FormatFloat(x, 'f', -1, 64)
}
