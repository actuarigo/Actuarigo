// Shared pieces of the valuation bases that choose a valuation table by
// issue date (the SNFL nonforfeiture basis, us_snfl_nonforfeiture.go; the
// US statutory reserve basis, us_stat_basis.go): the valuation table
// loader, issue-date ranges and their lookup, and a cache so each table
// file is read once per basis file.
package reserves

import (
	"fmt"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// loadValuationTable reads a valuation mortality table. A valuation
// table must end with q = 1 in each block.
func loadValuationTable(path string) (*assumptions.SelectUltimateTable, error) {
	return checkValuationTable(assumptions.LoadSelectUltimateCSV(path))
}

func checkValuationTable(t *assumptions.SelectUltimateTable, err error) (*assumptions.SelectUltimateTable, error) {
	if err != nil {
		return nil, err
	}
	if !t.IsAgeTable() {
		return nil, fmt.Errorf("%s: valuation mortality needs a table by attained age or issue age and policy year", t.Name)
	}
	for _, b := range t.Blocks() {
		if lastQ(b) != 1 {
			return nil, fmt.Errorf("%s: a valuation table must end with q = 1", t.Name)
		}
	}
	return t, nil
}

// lastQ is a table's ultimate rate at its last age.
func lastQ(t *assumptions.SelectUltimateTable) float64 {
	return t.Qx(t.LastAge()-t.SelectPeriod, t.SelectPeriod+1)
}

// valuationTables caches the valuation tables a basis file reads, by
// resolved path.
type valuationTables map[string]*assumptions.SelectUltimateTable

// load reads the table at rel (relative to cfgPath) once, and returns it
// with its resolved path.
func (c valuationTables) load(cfgPath string, rel assumptions.TableRef) (*assumptions.SelectUltimateTable, string, error) {
	ref := assumptions.TablePath(cfgPath, string(rel))
	p := assumptions.TableRef(ref).Filename()
	if c[ref] == nil {
		t, err := loadValuationTable(ref)
		if err != nil {
			return nil, p, err
		}
		c[ref] = t
	}
	return c[ref], p, nil
}

// issueDates is a band's issue-date range, both ends inclusive.
type issueDates struct {
	from, to time.Time
}

// parseIssueDates reads a band's issued_from and issued_to; k names a key
// of the band in the errors.
func parseIssueDates(k func(string) string, from, to string) (issueDates, []error) {
	var d issueDates
	var errs []error
	var err error
	if d.from, err = yamlx.ParseDate(from); err != nil {
		errs = append(errs, fmt.Errorf("%s: %w", k("issued_from"), err))
	}
	if d.to, err = yamlx.ParseDate(to); err != nil {
		errs = append(errs, fmt.Errorf("%s: %w", k("issued_to"), err))
	}
	if d.to.Before(d.from) {
		errs = append(errs, fmt.Errorf("%s is before issued_from", k("issued_to")))
	}
	return d, errs
}

// covers reports whether issue is in the range (both ends inclusive).
func (d issueDates) covers(issue time.Time) bool {
	return !issue.Before(d.from) && !issue.After(d.to)
}

// overlaps reports whether two ranges share a day.
func (d issueDates) overlaps(o issueDates) bool {
	return !d.from.After(o.to) && !o.from.After(d.to)
}

// overlapErr is band i of the list key overlapping band j.
func overlapErr(key string, i, j int) error {
	return fmt.Errorf("%s[%d] overlaps %s[%d]", key, i, key, j)
}

// noBandErr is an issue date no band covers.
func noBandErr(issue time.Time) error {
	return fmt.Errorf("no valuation band covers issue date %s", issue.Format(yamlx.DateLayout))
}
