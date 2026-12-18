package projection

// groups.csv: the units records were given, carried from period to period.
// One row per record per rule set (rules, line, id, unit, formed, basis),
// sorted by rules, line, id so the file diffs as text. The table only grows:
// a record that leaves (died, lapsed, matured) stays with its unit, so a
// cohort's history persists. Assign is the sticky assignment: a record found
// in the carried table keeps its unit and formed whatever the rules now say.
// WriteUnits writes to a writer; the caller writes the file atomically
// (createOutput in internal/runner).

import (
	"encoding/csv"
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// FormedInitial is the formed value of units assigned before any period.
const FormedInitial = "initial"

var unitsHeader = []string{"rules", "line", "id", "unit", "formed", "basis"}

// UnitRow is one record's unit.
type UnitRow struct {
	Rules, Line, ID, Unit, Formed, Basis string
}

type unitKey struct{ rules, line, id string }
type unitOwner struct{ rules, id string }

// UnitTable is the carried groups.csv.
type UnitTable struct {
	rows  map[unitKey]UnitRow
	lines map[unitOwner]string // the line an id belongs to, per rule set
}

// NewUnitTable is an empty table.
func NewUnitTable() *UnitTable {
	return &UnitTable{rows: map[unitKey]UnitRow{}, lines: map[unitOwner]string{}}
}

// Len is the number of rows.
func (t *UnitTable) Len() int { return len(t.rows) }

// Get is the row for a record, if the table has it.
func (t *UnitTable) Get(rules, line, id string) (UnitRow, bool) {
	r, ok := t.rows[unitKey{rules, line, id}]
	return r, ok
}

// Put adds a row, or replaces the same record's. A record whose id is
// already in another line of the same rule set is an error (ids are per line).
func (t *UnitTable) Put(r UnitRow) error {
	if strings.TrimSpace(r.ID) == "" {
		return fmt.Errorf("groups: a record has no id")
	}
	if l, ok := t.lines[unitOwner{r.Rules, r.ID}]; ok && l != r.Line {
		return fmt.Errorf("groups: record %s is in line %s and line %s of rules %s: ids are per line", r.ID, l, r.Line, r.Rules)
	}
	t.lines[unitOwner{r.Rules, r.ID}] = r.Line
	t.rows[unitKey{r.Rules, r.Line, r.ID}] = r
	return nil
}

// Rows are the rows sorted by rules, line, id.
func (t *UnitTable) Rows() []UnitRow {
	out := make([]UnitRow, 0, len(t.rows))
	for _, r := range t.rows {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Rules != b.Rules {
			return a.Rules < b.Rules
		}
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		return a.ID < b.ID
	})
	return out
}

// WriteUnits writes t, sorted, with a header.
func WriteUnits(w io.Writer, t *UnitTable) error {
	cw := csv.NewWriter(w)
	if err := cw.Write(unitsHeader); err != nil {
		return err
	}
	for _, r := range t.Rows() {
		if err := cw.Write([]string{r.Rules, r.Line, r.ID, r.Unit, r.Formed, r.Basis}); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

// ReadUnits reads a groups.csv. An empty file is an empty table.
func ReadUnits(r io.Reader) (*UnitTable, error) {
	cr := yamlx.NewCSVReader(r)
	cr.FieldsPerRecord = -1
	t := NewUnitTable()
	head, err := cr.Read()
	if err == io.EOF {
		return t, nil
	}
	if err != nil {
		return nil, fmt.Errorf("groups.csv: %w", err)
	}
	if len(head) != len(unitsHeader) {
		return nil, fmt.Errorf("groups.csv: the header is %s, want %s", strings.Join(head, ","), strings.Join(unitsHeader, ","))
	}
	for i, h := range head {
		if strings.TrimSpace(h) != unitsHeader[i] {
			return nil, fmt.Errorf("groups.csv: column %d is %q, want %q", i+1, h, unitsHeader[i])
		}
	}
	for row := 2; ; row++ {
		rec, err := cr.Read()
		if err == io.EOF {
			return t, nil
		}
		if err != nil {
			return nil, fmt.Errorf("groups.csv: row %d: %w", row, err)
		}
		if len(rec) != len(unitsHeader) {
			return nil, fmt.Errorf("groups.csv: row %d has %d cells, want %d", row, len(rec), len(unitsHeader))
		}
		if err := t.Put(UnitRow{rec[0], rec[1], rec[2], rec[3], rec[4], rec[5]}); err != nil {
			return nil, fmt.Errorf("row %d: %w", row, err)
		}
	}
}

// Assign is the sticky unit of mp on line. A record found in carried keeps
// its unit and formed, whatever the rules now say (and needs no run result);
// a new one gets the rules' label (Label, with yearEnd and results) and
// formed = period. It reads carried and changes nothing: the caller Puts the
// new record's row (Basis is the rules'). A rule set that is not sticky
// ignores carried. carried may be nil.
func (u *UnitRules) Assign(mp *ModelPoint, line *Line, carried *UnitTable, period string, yearEnd MonthDay, results UnitResults) (unit, formed string, err error) {
	return u.AssignAs(mp.ID, mp, line, carried, period, yearEnd, results)
}

// AssignAs is Assign with the row id the record is carried under: mp.ID,
// or a membership of the record of its own (IFRS 17's reinsurance held: a
// record ceded to two treaties is a member of a group of each, one row per
// record and treaty).
func (u *UnitRules) AssignAs(id string, mp *ModelPoint, line *Line, carried *UnitTable, period string, yearEnd MonthDay, results UnitResults) (unit, formed string, err error) {
	ln := ""
	if line != nil {
		ln = line.Name
	}
	if u.sticky {
		if strings.TrimSpace(id) == "" {
			return "", "", fmt.Errorf("line %s has no policy number column: sticky groups need one", ln)
		}
		if carried != nil {
			if other, ok := carried.lines[unitOwner{u.Name, id}]; ok && other != ln {
				return "", "", fmt.Errorf("record %s is in line %s and line %s of rules %s: ids are per line", id, other, ln, u.Name)
			}
			if r, ok := carried.Get(u.Name, ln, id); ok {
				return r.Unit, r.Formed, nil
			}
		}
	}
	unit, err = u.Label(mp, line, yearEnd, results)
	if err != nil {
		return "", "", err
	}
	return unit, period, nil
}
