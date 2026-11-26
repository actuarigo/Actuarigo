package runner

// The ledger: a line's booked opening values by group, from the company's
// books, named on the line in projection.yaml (ledger:). It is a CSV with a
// header: group (required; the line's output group key, the plan code) and
// any of policies, face, reserve and cash_value. It feeds the opening
// reconciliation (reconcile.go) and, when the line's reserve basis anchors,
// the reserve anchoring (anchor.go).

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// Ledger measures, in the order of the reconciliation's columns.
const (
	ledgerPolicies = iota
	ledgerFace
	ledgerReserve
	ledgerCashValue
	nLedgerMeasures
)

// ledgerColumns are the measure columns a ledger can have.
var ledgerColumns = [nLedgerMeasures]string{"policies", "face", "reserve", "cash_value"}

// Ledger is a line's booked opening values by group.
type Ledger struct {
	Path string
	// Has reports which measure columns the file has.
	Has [nLedgerMeasures]bool
	// Groups are the groups in file order.
	Groups []string
	rows   map[string]*ledgerRow
}

// ledgerRow is one group's values; a blank cell is not given.
type ledgerRow [nLedgerMeasures]*float64

// Value returns a group's booked value of a measure, and whether the ledger
// gives it.
func (l *Ledger) Value(group string, measure int) (float64, bool) {
	r := l.rows[group]
	if r == nil || r[measure] == nil {
		return 0, false
	}
	return *r[measure], true
}

// HasGroup reports whether the ledger has a row for the group.
func (l *Ledger) HasGroup(group string) bool { return l.rows[group] != nil }

// LoadLedger reads a ledger CSV strictly: the header must name group and
// only the known measure columns, each once; every group is non-blank and
// given once; a value is a plain decimal number (no thousands separators,
// currency signs or percentages) or blank.
func LoadLedger(path string) (*Ledger, error) {
	f, err := yamlx.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	l, err := readLedger(f)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	l.Path = path
	return l, nil
}

func readLedger(r io.Reader) (*Ledger, error) {
	cr := yamlx.NewCSVReader(r)
	head, err := cr.Read()
	if err == io.EOF {
		return nil, errors.New("the file is empty: give a header with group and any of " + strings.Join(ledgerColumns[:], ", "))
	}
	if err != nil {
		return nil, fmt.Errorf("reading the header: %w", err)
	}
	l := &Ledger{rows: map[string]*ledgerRow{}}
	groupCol := -1
	measureOf := make([]int, len(head)) // column -> measure, or -1 for group
	var errs []error
	seen := map[string]bool{}
	for i, h := range head {
		name := strings.ToLower(strings.TrimSpace(h))
		if i == 0 {
			name = strings.TrimPrefix(name, "\ufeff") // a byte order mark from a spreadsheet
		}
		if seen[name] {
			errs = append(errs, fmt.Errorf("header: column %q is given twice", name))
			continue
		}
		seen[name] = true
		if name == "group" {
			groupCol, measureOf[i] = i, -1
			continue
		}
		m := -1
		for k, c := range ledgerColumns {
			if c == name {
				m = k
			}
		}
		if m < 0 {
			errs = append(errs, fmt.Errorf("header: unknown column %q (columns are group, %s)", h, strings.Join(ledgerColumns[:], ", ")))
			continue
		}
		measureOf[i], l.Has[m] = m, true
	}
	if groupCol < 0 {
		errs = append(errs, errors.New(`header: missing required column "group"`))
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	for {
		rec, err := cr.Read()
		if err == io.EOF {
			break
		}
		line, _ := cr.FieldPos(0)
		if err != nil {
			return nil, err
		}
		where := fmt.Sprintf("line %d", line)
		group := projection.GroupKeyOf(strings.TrimSpace(rec[groupCol]))
		switch {
		case group == "":
			errs = append(errs, fmt.Errorf("%s: group is blank", where))
			continue
		case l.rows[group] != nil:
			errs = append(errs, fmt.Errorf("%s: group %q is given twice", where, projection.GroupLabel(group)))
			continue
		}
		row := &ledgerRow{}
		for i, cell := range rec {
			m := measureOf[i]
			if m < 0 {
				continue
			}
			v := strings.TrimSpace(cell)
			if v == "" {
				continue
			}
			x, err := yamlx.ParseFinite(v)
			if err != nil {
				errs = append(errs, fmt.Errorf("%s: %s %q is not a %s (write 1234.56, with no thousands separators)", where, ledgerColumns[m], v, yamlx.Number(err)))
				continue
			}
			row[m] = &x
		}
		l.rows[group] = row
		l.Groups = append(l.Groups, group)
	}
	return l, errors.Join(errs...)
}

// loadLedgers loads each line's ledger, once per file, and checks the lines
// that anchor their reserves have one with a reserve column.
func loadLedgers(lines []projection.Line, sh shared) (map[string]*Ledger, error) {
	byPath := map[string]*Ledger{}
	out := map[string]*Ledger{}
	var errs []error
	for _, l := range lines {
		anchors := sh.anchorsLine(l.Name)
		if l.Ledger == "" {
			if anchors {
				errs = append(errs, fmt.Errorf("line %s: its reserve basis %s anchors to the ledger (anchor: ledger), but the line has no ledger: give it one in the projection YAML (ledger:)", l.Name, sh.resBasis[l.Name].SourceFile))
			}
			continue
		}
		led, ok := byPath[l.Ledger]
		if !ok {
			var err error
			if led, err = LoadLedger(l.Ledger); err != nil {
				errs = append(errs, fmt.Errorf("line %s: ledger: %w", l.Name, err))
				continue
			}
			byPath[l.Ledger] = led
		}
		if anchors && !led.Has[ledgerReserve] {
			errs = append(errs, fmt.Errorf("line %s: its reserves anchor to the ledger, but %s has no reserve column", l.Name, l.Ledger))
		}
		out[l.Name] = led
	}
	return out, errors.Join(errs...)
}
