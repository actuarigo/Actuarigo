package assumptions

import (
	"fmt"
	"io"
	"math"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// Sex selects a mortality table.
type Sex int

const (
	Male Sex = iota
	Female
)

func (s Sex) String() string {
	if s == Female {
		return "F"
	}
	return "M"
}

// ParseSex accepts "M"/"F" (case-insensitive) or "male"/"female".
// Not yamlx.Choice: it accepts codes and words for each value, not an enum list.
func ParseSex(s string) (Sex, error) {
	switch strings.ToUpper(strings.TrimSpace(s)) {
	case "M", "MALE":
		return Male, nil
	case "F", "FEMALE":
		return Female, nil
	}
	return 0, fmt.Errorf("unknown sex %q", s)
}

// SelectUltimateTable is a view of a generic table of annual decrement
// rates. Native select and attained-age grids keep their rates in the
// order the hot path reads them. Other shapes keep their generic grid and
// bind their time coordinates at policy resolution.
//
// A keyed table has one block per combination of its sex, smoker and
// underwriting class columns. For or ForPolicy selects the policy's block.
type SelectUltimateTable struct {
	Name           string
	MinIssueAge    int
	SelectPeriod   int
	sel            [][]float64                        // [issueAge-MinIssueAge][duration-1]
	ult            []float64                          // ultimate rate for attained age MinIssueAge+SelectPeriod+i
	blocks         *tableBlocks[*SelectUltimateTable] // nil when unkeyed
	holdLastColumn bool
	heldMortality  bool // a held mortality column has no terminal attained age
	grid           *stdGrid
	axes           [2]decrementAxis
	clockNeeded    bool
	calendarNeeded bool
	clockBound     bool
}

// TableKey is what picks a policy's block of a keyed table: its sex,
// smoker status and underwriting class. A blank status or class is the
// composite, matching only a blank cell.
type TableKey struct {
	Sex     Sex
	Smoker  SmokerStatus
	UWClass UWClass
}

// keyColumns says which key columns a keyed table has.
type keyColumns struct{ sex, smoker, class bool }

// mask keeps the fields of k the table has columns for: a table without a
// column serves every value of that field.
func (c keyColumns) mask(k TableKey) TableKey {
	if !c.sex {
		k.Sex = Male
	}
	if !c.smoker {
		k.Smoker = ""
	}
	if !c.class {
		k.UWClass = ""
	}
	return k
}

// describe names the fields of k the table has columns for.
func (c keyColumns) describe(k TableKey) string {
	var parts []string
	if c.sex {
		parts = append(parts, "sex "+k.Sex.String())
	}
	if c.smoker {
		parts = append(parts, fmt.Sprintf("smoker %q", k.Smoker))
	}
	if c.class {
		parts = append(parts, fmt.Sprintf("uw_class %q", k.UWClass))
	}
	return strings.Join(parts, ", ")
}

// phrase is k in words, for the fields the table has columns for among
// those asked: sex and smoker status together ("male nonsmoker"), then the
// class after a comma ("male nonsmoker, super preferred"). A blank status
// or class reads "no smoker status", "no class".
func (c keyColumns) phrase(k TableKey, sex, smoker, class bool) string {
	lead := ""
	if c.sex && sex {
		lead = "male"
		if k.Sex == Female {
			lead = "female"
		}
	}
	if c.smoker && smoker {
		w := string(k.Smoker)
		if w == "" {
			w = "no smoker status"
			if lead != "" {
				lead += ","
			}
		}
		lead = strings.TrimSpace(lead + " " + w)
	}
	if !c.class || !class {
		return lead
	}
	w := "no class"
	if k.UWClass != "" {
		w = strings.ReplaceAll(string(k.UWClass), "_", " ")
	}
	if lead == "" {
		return w
	}
	return lead + ", " + w
}

// Keyed reports whether the table has key columns.
func (t *SelectUltimateTable) Keyed() bool { return t != nil && t.blocks != nil }

// KeyColumns names a keyed table's key columns; nil when unkeyed.
func (t *SelectUltimateTable) KeyColumns() []string {
	if t == nil {
		return nil
	}
	if t.blocks == nil {
		return nil
	}
	return t.blocks.keys
}

// For returns the table a policy with key k reads: its block of a keyed
// table, or else the table itself. A nil table stays nil. A keyed table
// with no block for the policy's combination is an error, never a read of
// another block (no composite fallback).
// input is the key of the input naming the table, for the error
// (*NoBlockError).
func (t *SelectUltimateTable) For(input string, k TableKey) (*SelectUltimateTable, error) {
	if !t.Keyed() {
		return t, nil
	}
	return t.blocks.of(input, k)
}

// ForPolicy chooses the policy's block and places its anniversaries on
// the calendar and projection clocks if the table uses either clock.
func (t *SelectUltimateTable) ForPolicy(input string, p Policy) (*SelectUltimateTable, error) {
	block, err := t.For(input, p.TableKey())
	if err != nil || block == nil || !block.clockNeeded {
		return block, err
	}
	if block.calendarNeeded && p.Clock.Start == 0 {
		return nil, fmt.Errorf("%s: %s needs the policy's calendar and projection dates", input, block.Name)
	}
	bound := *block
	bound.clockBound = true
	for i, axis := range bound.grid.ax {
		switch axis.kind {
		case IndexCalendarYear:
			_, bound.axes[i].offset = axisIndex(byCalendarYear, 0, p)
		case IndexProjectionYear:
			_, bound.axes[i].offset = axisIndex(byProjectionYear, 0, p)
		}
	}
	return &bound, nil
}

// UsesPolicyClock reports whether the table needs a projection clock.
func (t *SelectUltimateTable) UsesPolicyClock() bool {
	if t == nil {
		return false
	}
	if t.Keyed() {
		return slices.ContainsFunc(t.Blocks(), (*SelectUltimateTable).UsesPolicyClock)
	}
	return t.clockNeeded
}

// IsAgeTable reports whether the table has native attained-age or
// issue-age-by-policy-year mortality coordinates.
func (t *SelectUltimateTable) IsAgeTable() bool {
	if t == nil {
		return true
	}
	for _, b := range t.Blocks() {
		if b.grid != nil {
			return false
		}
	}
	return true
}

// decrementAxis places a year on an axis chosen when the table is built.
// Calendar and projection offsets are set once when a policy resolves.
type decrementAxis struct{ age, year, offset int }

func decrementAxisFor(kind string) decrementAxis {
	switch kind {
	case IndexIssueAge:
		return decrementAxis{age: 1}
	case IndexAttainedAge:
		return decrementAxis{age: 1, year: 1}
	case IndexPolicyYear:
		return decrementAxis{year: 1, offset: 1}
	case IndexCalendarYear, IndexProjectionYear:
		return decrementAxis{year: 1}
	}
	return decrementAxis{}
}

func (a decrementAxis) at(issueAge, policyYear int) int {
	return a.age*issueAge + a.year*(policyYear-1) + a.offset
}

// Blocks returns a keyed table's blocks in file order, or the table
// itself when it is unkeyed.
func (t *SelectUltimateTable) Blocks() []*SelectUltimateTable {
	if !t.Keyed() {
		return []*SelectUltimateTable{t}
	}
	return t.blocks.all()
}

// ErrKeyed is the error for a keyed table used where the rates are read
// without a policy to pick the block.
func ErrKeyed(t *SelectUltimateTable) error {
	return fmt.Errorf("%s: a table with key columns (%s) can't be used here, as no policy picks the block; use one file per cell",
		t.Name, strings.Join(t.blocks.keys, ", "))
}

// Qx returns the annual mortality rate for a life issued at issueAge in the
// given 1-based policy year. Ages beyond the table use the last rate.
func (t *SelectUltimateTable) Qx(issueAge, policyYear int) float64 {
	if t.blocks != nil {
		panic(ErrKeyed(t))
	}
	if policyYear < 1 {
		policyYear = 1
	}
	if t.grid != nil {
		if !t.clockBound && t.clockNeeded {
			panic(fmt.Errorf("%s: table dates require policy resolution", t.Name))
		}
		v, _ := t.grid.at(t.axes[0].at(issueAge, policyYear), t.axes[1].at(issueAge, policyYear))
		return v
	}
	if policyYear <= t.SelectPeriod {
		return t.sel[clamp(issueAge-t.MinIssueAge, len(t.sel))][policyYear-1]
	}
	if t.holdLastColumn {
		policyYear = t.SelectPeriod + 1
	}
	return t.ult[clamp(continuedIssueAge(issueAge, policyYear, t.SelectPeriod+1)-t.MinIssueAge, len(t.ult))]
}

// QxStrict is Qx for a table that must cover the policy's issue age: an
// issue age outside the table (the issue ages of a select table, the ages
// of an ultimate-only one) is an error, not the nearest rate. Attained ages
// past the table take its last rate, as in Qx. A keyed table is read
// through For first.
func (t *SelectUltimateTable) QxStrict(issueAge, policyYear int) (float64, error) {
	if t.Keyed() {
		return 0, ErrKeyed(t)
	}
	first, last, bounded := t.issueAges()
	if bounded && (issueAge < first || issueAge > last) {
		return 0, fmt.Errorf("issue age %d is outside the table (issue ages %d to %d)", issueAge, first, last)
	}
	if t.clockNeeded && !t.clockBound {
		return 0, fmt.Errorf("%s: table dates require policy resolution", t.Name)
	}
	return t.Qx(issueAge, policyYear), nil
}

func (t *SelectUltimateTable) ageAxis(kind string) (stdAxis, bool) {
	if t.grid != nil {
		for _, a := range t.grid.ax {
			if a.kind == kind && a.n > 0 {
				return a, true
			}
		}
	}
	return stdAxis{}, false
}

func (t *SelectUltimateTable) issueAges() (first, last int, bounded bool) {
	if t.grid == nil {
		if t.SelectPeriod == 0 {
			return t.MinIssueAge, t.LastAge(), true
		}
		return t.MinIssueAge, t.MinIssueAge + len(t.sel) - 1, true
	}
	for _, kind := range []string{IndexIssueAge, IndexAttainedAge} {
		if a, ok := t.ageAxis(kind); ok {
			return a.first, a.last(), true
		}
	}
	return 0, maxTableAge, false
}

// LastAge is the last tabulated attained age. Older ages still have
// a rate in Qx. Whether a decrement ends there depends on the table's
// shape (Ended).
func (t *SelectUltimateTable) LastAge() int {
	if t.grid != nil {
		if a, ok := t.ageAxis(IndexAttainedAge); ok {
			return a.last()
		}
		return maxTableAge
	}
	return t.MinIssueAge + t.SelectPeriod + len(t.ult) - 1
}

// Ended reports whether a life issued at issueAge has reached the end of
// the table in the 1-based policyYear: its attained age is past the
// table's last age, or the table's rate there is 1. Every decrement read
// from a mortality table is 1 then, whatever adjusts the rate (scalars,
// additives, improvement): ExperienceMortality.Qx, RiderRate.DecrementQ.
func (t *SelectUltimateTable) Ended(issueAge, policyYear int) bool {
	return t.pastLastAge(issueAge, policyYear) || t.Qx(issueAge, policyYear) >= 1
}

func (t *SelectUltimateTable) pastLastAge(issueAge, policyYear int) bool {
	// Holding the last duration does not turn an issue age into a terminal
	// attained age. The looked-up rate can still end the table at 1.
	return !t.heldMortality && issueAge+max(policyYear, 1)-1 > t.LastAge()
}

// mortalityHorizonAge supplies a finite horizon for mortality calculations.
// A held column does not use the last tabulated age as its horizon.
func (t *SelectUltimateTable) mortalityHorizonAge() int {
	if t.heldMortality {
		return maxTableAge
	}
	return t.LastAge()
}

// LastAttainableAge is the first age whose rate is 1, or else the
// mortality calculation's horizon. A keyed table is read through For first.
func (t *SelectUltimateTable) LastAttainableAge(issueAge int) int {
	last := t.mortalityHorizonAge()
	for y := 1; issueAge+y-1 < last; y++ {
		if t.Qx(issueAge, y) >= 1 {
			return issueAge + y - 1
		}
	}
	return last
}

// ScaledQ is the annual rate q × scalar kept within [0, 1], with a rate of
// 1 kept at 1: a table's terminal rate survives the scalar.
func ScaledQ(q, scalar float64) float64 {
	if q >= 1 {
		return 1
	}
	return math.Max(0, math.Min(1, q*scalar))
}

// ReadSelectUltimateCSV reads a generic CSV of annual mortality rates.
func ReadSelectUltimateCSV(name string, r io.Reader) (*SelectUltimateTable, error) {
	return readSelectUltimate(name, r, "", yamlx.TableUnitRate, 1, "", "", "")
}

// ReadCOITableCSV reads a universal life cost of insurance (COI) rate table:
// annual rates per 1,000 of net amount at risk, from 0 to 1,000, in the
// layout of ReadSelectUltimateCSV, key columns included. The YRT rate
// tables of reinsurance treaties are read the same way.
func ReadCOITableCSV(name string, r io.Reader) (*SelectUltimateTable, error) {
	file, between, pastColumn, pastRow := tableRefParts(name)
	return readSelectUltimate(file, r, "COI rate table", yamlx.TableUnitPerThousand, 1000, between, pastColumn, pastRow)
}

// readSelectUltimate builds the mortality view of the generic table's grids.
func readSelectUltimate(name string, r io.Reader, what, units string, maxRate float64, between, past, pastRow string) (*SelectUltimateTable, error) {
	metadata, body, skipped, err := yamlx.TableMetadataReader(r)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	if err := metadata.CheckUnits(units); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	recs, lines, err := readTableBody(body, skipped)
	if err != nil {
		return nil, err
	}
	if len(recs) > 0 {
		header := recs[0]
		legacyColumns := slices.ContainsFunc(header, func(h string) bool {
			switch headerCell(h) {
			case "age", "dur1", "ultimate":
				return true
			}
			return false
		})
		hasValue := slices.ContainsFunc(header, func(h string) bool { return headerCell(h) == "value" })
		if legacyColumns || !hasValue && isOldLayout(header) {
			return nil, fmt.Errorf("%s uses the old layout. Convert it with go run ./tools/convert_select_ultimate", name)
		}
	}
	return decrementRows(name, what, maxRate, between, past, pastRow, units == yamlx.TableUnitRate, metadata, recs, lines)
}

func decrementRows(name, what string, maxRate float64, between, past, pastRow string, mortality bool, metadata TableMetadata, recs [][]string, lines []int) (*SelectUltimateTable, error) {
	if len(recs) == 0 {
		return nil, fmt.Errorf("%s: need a header and at least one row", name)
	}
	header := recs[0]
	policyIndexes := PolicyTableIndexes()
	var indexes []string
	for _, h := range header {
		if ix := headerCell(h); slices.Contains(policyIndexes, ix) {
			indexes = append(indexes, ix)
		}
	}
	if slices.Contains(indexes, IndexIssueAge) && slices.Contains(indexes, IndexPolicyYear) {
		indexes = []string{IndexIssueAge, IndexPolicyYear}
	}
	spec := &stdSpec{decrement: maxRate, indexes: indexes}
	tab := &rateTable{key: what, file: name, unbounded: true, indexes: indexes, std: spec, between: between, pastColumn: past, pastRow: pastRow}
	tab.applyMetadata(metadata)
	combos, err := tableCombos(tab, nil, recs, lines)
	if err != nil {
		return nil, err
	}
	var keys []string
	for _, c := range tab.cols {
		if !slices.Contains(tableKeyColumns, c.name) {
			return nil, fmt.Errorf("%s: unknown key column %q (key columns are sex, smoker and uw_class)", name, c.header)
		}
		keys = append(keys, c.name)
	}
	root := &SelectUltimateTable{Name: name}
	if len(keys) > 0 {
		root.blocks = newTableBlocks[*SelectUltimateTable](name, keys)
	}
	for _, c := range combos {
		g := c.std
		view := &SelectUltimateTable{Name: name}
		ages, cols := g.ax[0].n, g.cols()
		switch {
		case len(indexes) == 0:
			view.ult = make([]float64, flatLastAge+1)
			for i := range view.ult {
				view.ult[i] = g.cells[0]
			}
		case slices.Equal(indexes, []string{IndexIssueAge, IndexPolicyYear}),
			slices.Equal(indexes, []string{IndexAttainedAge}):
			view.MinIssueAge, view.SelectPeriod = g.ax[0].first, cols-1
			view.holdLastColumn = g.ax[1].n > 0 && !g.continueByAge
			view.heldMortality = mortality && view.holdLastColumn
			view.ult, view.sel = make([]float64, max(ages, 1)), make([][]float64, ages)
			for i := range view.ult {
				view.ult[i] = g.cells[(i+1)*cols-1]
				if cols > 1 {
					view.sel[i] = g.cells[i*cols : (i+1)*cols-1 : (i+1)*cols-1]
				}
			}
		default:
			view.grid = g
			for i, axis := range g.ax {
				view.axes[i] = decrementAxisFor(axis.kind)
				if axis.kind == IndexCalendarYear || axis.kind == IndexProjectionYear {
					view.clockNeeded = true
					view.calendarNeeded = view.calendarNeeded || axis.kind == IndexCalendarYear
				}
			}
			view.MinIssueAge, _, _ = view.issueAges()
		}
		if root.blocks == nil {
			return view, nil
		}
		k, err := parseTableKey(keys, c.cells)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		if _, exists := root.blocks.blocks[k]; exists {
			return nil, fmt.Errorf("%s: %s appears twice", name, root.blocks.keyed.describe(k))
		}
		root.blocks.add(k, view)
		root.SelectPeriod = max(root.SelectPeriod, view.SelectPeriod)
	}
	return root, nil
}

// noDeathsTable is the table a basis with no mortality table reads: an
// ultimate table of zero rates at ages 0 to 120, the shipped
// no_mortality.csv built in memory, so a run doesn't depend on the tables
// folder.
func noDeathsTable() *SelectUltimateTable {
	return &SelectUltimateTable{Name: "no mortality table (no deaths)", ult: make([]float64, 121)}
}

// LoadSelectUltimateCSV reads a table from a file, or a flat rate in place
// of one (FlatRate): an ultimate table of that rate at every age.
func LoadSelectUltimateCSV(path string) (*SelectUltimateTable, error) {
	return loadDecrementTable(path, "", yamlx.TableUnitRate, 1)
}

// LoadCOITableCSV reads a COI table or a flat annual rate per 1,000.
func LoadCOITableCSV(path string) (*SelectUltimateTable, error) {
	return loadDecrementTable(path, "COI rate table", yamlx.TableUnitPerThousand, 1000)
}

func loadDecrementTable(ref, what, units string, maxRate float64) (*SelectUltimateTable, error) {
	path, between, past, pastRow := tableRefParts(ref)
	if rate, ok := FlatRate(path); ok {
		rows := flatRecords(rate, 1)
		rows[0][0] = IndexAttainedAge
		lines := make([]int, len(rows))
		for i := range lines {
			lines[i] = i + 1
		}
		return decrementRows(path, what, maxRate, between, past, pastRow, units == yamlx.TableUnitRate, TableMetadata{}, rows, lines)
	}
	f, err := openTable(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return readSelectUltimate(path, f, what, units, maxRate, between, past, pastRow)
}

// TableShape is what a mortality table file holds, for the GUI's words
// about it: its select period (0 for ultimate only), its issue ages (a
// select table's rows) or ages (an ultimate table's), the last attained
// age it has a rate for, and its key columns (sex, smoker, uw_class), each
// over every block of a keyed table.
type TableShape struct {
	SelectPeriod     int
	FirstAge, MaxAge int // issue ages of a select table, ages of an ultimate one
	LastAge          int
	Keys             []string
}

// Shape is what the table holds (TableShape).
func (t *SelectUltimateTable) Shape() TableShape {
	s := TableShape{Keys: t.KeyColumns()}
	for i, b := range t.Blocks() {
		last := b.LastAge()
		_, maxAge, _ := b.issueAges()
		if i == 0 || b.MinIssueAge < s.FirstAge {
			s.FirstAge = b.MinIssueAge
		}
		s.MaxAge, s.LastAge = max(s.MaxAge, maxAge), max(s.LastAge, last)
		s.SelectPeriod = max(s.SelectPeriod, b.SelectPeriod)
	}
	return s
}
