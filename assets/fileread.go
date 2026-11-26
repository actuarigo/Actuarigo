package assets

import (
	"bytes"
	"errors"
	"fmt"
	"io"

	"github.com/actuarigo/actuarigo/internal/layout"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// The holdings, cash flow and universe files are read alike: a file read
// through a built-in layout has its header read first (readHeader), to
// leave out the fields it has no column for (absent); then every file's
// rows go through its layout (readRows).

// header is a file's header row as the built-in layouts match it: each
// column's index by its name, trimmed and in lower case (layout.HeaderKey),
// as a layout matches its columns.
type header map[string]int

// readHeader reads body's header row. A column given twice is an error.
// known says which names the file's kind may have; the others are returned
// in the order of the file, for the caller to refuse or warn about.
func readHeader(body []byte, known func(string) bool) (header, []string, error) {
	cr := yamlx.NewCSVReader(bytes.NewReader(body))
	cr.TrimLeadingSpace = true
	head, err := cr.Read()
	if err != nil {
		return nil, nil, fmt.Errorf("header: %w", err)
	}
	h := header{}
	var unknown []string
	for i, name := range head {
		k := layout.HeaderKey(name)
		if _, dup := h[k]; dup {
			return nil, nil, fmt.Errorf("column %q appears twice", k)
		}
		h[k] = i
		if !known(k) {
			unknown = append(unknown, k)
		}
	}
	return h, unknown, nil
}

// has says whether the header has the column name (in lower case).
func (h header) has(name string) bool {
	_, ok := h[name]
	return ok
}

// absent are the fields a built-in layout maps by a column the file's
// header does not have.
func absent(l *layout.Layout, h header) []string {
	var out []string
	for _, m := range l.Mappings() {
		if m.Column != "" && !h.has(layout.HeaderKey(m.Column)) {
			out = append(out, m.Field)
		}
	}
	return out
}

// readRows reads every row of rd: accept takes each good row and reject
// each bad one (nil: a bad row fails the read, listing them). It returns
// the rows' counts.
func readRows(rd *layout.Reader, accept func(*layout.Row) error, reject func(layout.Rejection)) (layout.ReadStats, error) {
	rd.Accept, rd.Reject = accept, reject
	for {
		if err := rd.Next(); err == io.EOF {
			return rd.Stats(), nil
		} else if err != nil {
			return rd.Stats(), err
		}
	}
}

// noRows is the error of a holdings or cash flow read that kept nothing
// ("no " + what), or nil when the file had rows and reject took every one:
// the rejections say why. A purchase universe is stricter (readUniverse).
func noRows(st layout.ReadStats, reject func(layout.Rejection), what string) error {
	if reject != nil && st.Rejected > 0 {
		return nil
	}
	return errors.New("no " + what)
}
