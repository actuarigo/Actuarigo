package assets

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"time"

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

var errNoHoldings = errors.New("no holdings")

// noRows is the error of a holdings or cash flow read that kept nothing
// ("no " + what), or nil when the file had rows and reject took every one:
// the rejections say why. A purchase universe is stricter (readUniverse).
func noRows(st layout.ReadStats, reject func(layout.Rejection), what string) error {
	if reject != nil && st.Rejected > 0 {
		return nil
	}
	if what == "holdings" {
		return errNoHoldings
	}
	return errors.New("no " + what)
}

// scheduleKind is what differs between two schedule files read alike (a
// bond_call_schedule and a mortgage_penalties file): one row per asset and
// date, a value checked per row, and the words the messages use.
type scheduleKind[S any] struct {
	cat        *layout.Catalog
	record     string // the record's name, as a layout's catalog gives it
	dateField  string // the row's date column
	valueField string // the row's number column
	noun       string // what an asset ID names: "asset" or "loan"
	rows       string // what a file with no rows lacks ("call schedule rows")
	// check is the value's own test: nil when it is good.
	check func(p float64) error
	// step is a good row as the schedule keeps it, line its line in the file.
	step func(d time.Time, p float64, line int) S
}

// readSchedule reads a schedule file through its layout: one row per asset
// and date, each asset's rows in file order. reject is as for
// ReadBondHoldings.
func readSchedule[S any](r io.Reader, l *layout.Layout, k scheduleKind[S], reject func(layout.Rejection), stats *layout.ReadStats, scope *holdingScope) (map[string][]S, error) {
	cat := k.cat
	if l.Catalog() != cat {
		return nil, fmt.Errorf("layout %q (%s) is a %s layout, not a %s one", l.Name, l.SourceFile, l.Catalog().RecordName(), k.record)
	}
	rd, err := NewRecordReader(r, l)
	if err != nil {
		return nil, err
	}
	scope.keepAssociated(rd, cat.Field("asset_id"))
	out := map[string][]S{}
	seen := map[string]int{} // asset and date -> line
	st, err := readRows(rd, func(row *layout.Row) error {
		get := func(name string) string { return row.Fields[cat.Field(name)] }
		var errs errList
		id := get("asset_id")
		if id == "" {
			errs.addf("asset_id is blank")
		}
		d, err := yamlx.ParseDate(get(k.dateField))
		if err != nil {
			errs.addf("%s %q must be YYYY-MM-DD", k.dateField, get(k.dateField))
		}
		p, err := yamlx.ParseFinite(get(k.valueField))
		if err != nil {
			errs.addf("%s %q is not a %s", k.valueField, get(k.valueField), yamlx.Number(err))
		} else if err := k.check(p); err != nil {
			errs = append(errs, err)
		}
		if err := errors.Join(errs...); err != nil {
			return fmt.Errorf("asset %s: %w", id, err)
		}
		key := id + "\x00" + d.Format(yamlx.DateLayout)
		if first, dup := seen[key]; dup {
			return fmt.Errorf("asset %s: %s %s is given twice (line %d): one row per %s and date", id, k.dateField, d.Format(yamlx.DateLayout), first, k.noun)
		}
		seen[key] = rd.Line()
		out[id] = append(out[id], k.step(d, p, rd.Line()))
		return nil
	}, reject)
	if err != nil {
		return nil, err
	}
	if stats != nil {
		*stats = st
	}
	if len(out) == 0 && st.LeftOut == 0 {
		if err := noRows(st, reject, k.rows); err != nil {
			return nil, err
		}
	}
	return out, nil
}
