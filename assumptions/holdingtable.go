package assumptions

// Tables on holding rules (TB1b): an asset class key that varies by
// holding (HoldingRules) may read its values from a CSV, as a policy key's
// from_table does (ratetable.go), with the holdings' columns:
//
//	investment_expense: {from_table: inv_exp.csv}
//	defaults:
//	  rate: {from_table: default_rates.csv, between: interpolate}
//
//	rating,value                      # one value per combination
//	AAA,0.0002
//	BBB,0.0015
//
//	rating,years_to_maturity,value    # a value that steps along an index
//	BBB,0,0.0010
//	BBB,5,0.0020
//	BBB,10,0.0030
//
// The key columns are the holding keys (kind, rating, sector, portfolio,
// statement_schedule) and the holdings layouts' attributes, each matched as
// text, as a holding rule matches (matchesHolding); a policy field is an
// error. The value column is value. At most one other column is an index,
// what the value steps along over a holding's life (HoldingIndexes): a row
// applies from its index value until the next row's, the first row before
// it, the last past the end; between: interpolate reads linearly between
// rows, on years_to_maturity only. Which keys take an index is declared on
// the loader's field (its indexes tag, FieldIndexes; a key without one is
// read once per holding and takes none); which class types offer which is
// the asset loader's (assets/holdingindex.go).
// A holding that finds no row runs at the key's blank value: the asset
// loader counts it (HoldingMisses) for the run log.

import (
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/scenarios"
)

// The holding indexes: what a holdings table's rows step along.
const (
	// IndexLoanAge is whole years since the record's origination_date (a
	// mortgage loan's loan year less 1).
	IndexLoanAge = "loan_age"
	// IndexYearsToMaturity is years from the month to the record's
	// maturity_date, in months over 12 (0 at and past maturity).
	IndexYearsToMaturity = "years_to_maturity"
	// IndexTimeHeld is whole years since the holding was bought: its
	// purchase_date (blank: the valuation date), or the projection month a
	// reinvestment bought it.
	IndexTimeHeld = "time_held"
	// IndexTenor is the holding’s remaining maturity in months, written as a tenor label.
	IndexTenor = "tenor"
	// IndexProjectionYear (tableindex.go) is, for a holding, the projection
	// year of the month: 1 for months 1 to 12; IndexCalendarYear the
	// calendar year of the month's end.
)

// TenorIndexPattern and TenorIndexFirst describe the shared tenor editor.
const (
	TenorIndexPattern = `^\s*[1-9][0-9]*\s*[mMyY]\s*$`
	TenorIndexFirst   = "1y"
)

var tenorIndexLabel = regexp.MustCompile(TenorIndexPattern)

// HoldingIndexes are the holding indexes, in the order a page lists them.
var HoldingIndexes = []string{IndexLoanAge, IndexYearsToMaturity, IndexTimeHeld, IndexProjectionYear, IndexCalendarYear, IndexTenor}

// IndexWALAtValuation is a holding's weighted average life in years at the
// valuation date (or at its purchase, for one bought later), frozen for the
// projection: unlike years to maturity it does not move month by month, so
// a value read along it applies in every projection year (EB1b, the
// default cost tables; VM-20 9.F.1.a's factors by rating and WAL). Only a
// table read on its own takes it (LoadHoldingTable with it among its
// indexes): no holding rule declares it, and no page lists it.
const IndexWALAtValuation = "wal_at_valuation"

// holdingTableIndexes are the index columns a holdings table may have: the
// holding indexes and the WAL at valuation.
var holdingTableIndexes = append(slices.Clone(HoldingIndexes), IndexWALAtValuation)

// holdingColumnName is the holding key or holdings attribute a holdings
// table's header names: its columns entry, else the header itself, lower
// case; ok false for a header that is not a name. A policy field is an
// error, as it is in a holding rule.
func holdingColumnName(header string, columns map[string]string, mapped map[string]bool) (name string, ok bool, err error) {
	name = strings.ToLower(header)
	for h, to := range columns {
		if strings.EqualFold(h, header) {
			mapped[h] = true
			name, ok = to, true
			break
		}
	}
	if slices.Contains(holdingRuleKeys, name) {
		return name, true, nil
	}
	if name == "plan_code" || slices.Contains(builtinRuleKeys, name) || name == fromInforceKey {
		return "", false, fmt.Errorf("%s is a policy field; a holdings table's columns are kind, rating, sector, portfolio, statement_schedule or a holdings attribute", name)
	}
	if !attributeName.MatchString(name) {
		if ok {
			return "", false, fmt.Errorf("columns maps it to %q, which is not a holding key or holdings attribute name (lower snake case)", name)
		}
		return "", false, nil
	}
	if err := CheckHoldingAttributeName(name); err != nil {
		return "", false, err
	}
	return name, true, nil
}

// parseIndexCell reads an index cell: a number at least 0 (years to
// maturity), else a whole number: at least 0 for an age, at least 1 for a
// projection year.
func parseIndexCell(index, cell string) (float64, error) {
	s := strings.TrimSpace(cell)
	if index == IndexTenor {
		if !tenorIndexLabel.MatchString(s) {
			return 0, fmt.Errorf("tenor %q must be a whole number of months or years, such as 3m or 10y", s)
		}
		tenor, err := scenarios.ParseTenor(strings.ToLower(strings.Join(strings.Fields(s), "")))
		return float64(tenor.Months), err
	}
	x, err := yamlx.ParseFinite(s)
	if err != nil {
		return 0, fmt.Errorf("%s %q is not a %s", index, s, yamlx.Number(err))
	}
	switch index {
	case IndexYearsToMaturity, IndexWALAtValuation:
		if x < 0 {
			return 0, fmt.Errorf("%s %s is below 0", index, s)
		}
		return x, nil
	case IndexProjectionYear:
		if x < 1 || x != float64(int(x)) {
			return 0, fmt.Errorf("%s %s is not a projection year (1, 2, …)", index, s)
		}
	case IndexCalendarYear:
		if x < 1 || x != float64(int(x)) {
			return 0, fmt.Errorf("%s %s is not a calendar year", index, s)
		}
	default:
		if x < 0 || x != float64(int(x)) {
			return 0, fmt.Errorf("%s %s is not a whole number of years (0, 1, …)", index, s)
		}
	}
	return x, nil
}

// sortIndex puts a holdings combination's values in index order and checks
// each index value is given once.
func (c *tableCombo) sortIndex(t *rateTable) error {
	if t.index2 != "" {
		return c.sortHoldingGrid(t)
	}
	idx := make([]int, len(c.at))
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(i, j int) bool { return c.at[idx[i]] < c.at[idx[j]] })
	at, rates := make([]float64, len(idx)), make([]float64, len(idx))
	for n, i := range idx {
		if n > 0 && c.at[i] == at[n-1] {
			where := t.label()
			if combo := t.comboText(c.cells); combo != "" {
				where += " (" + combo + ")"
			}
			return fmt.Errorf("%s: %s %v is given twice (lines %d and %d)", where, t.index, c.at[i], c.lines[idx[n-1]], c.lines[i])
		}
		at[n], rates[n] = c.at[i], c.rates[i]
	}
	c.at, c.rates = at, rates
	return nil
}

// sortHoldingGrid uses the shared Cartesian grid validation and ordering
// after mapping numeric holding coordinates to their positions.
func (c *tableCombo) sortHoldingGrid(t *rateTable) error {
	x, y := slices.Clone(c.at), slices.Clone(c.at2)
	slices.Sort(x)
	slices.Sort(y)
	x, y = slices.Compact(x), slices.Compact(y)
	if len(x) > yamlx.MaxRateTableRows/len(y) {
		return yamlx.OverLimit("table cells", len(x)*len(y), yamlx.MaxRateTableRows, "use fewer index values")
	}
	rows := *c
	rows.irows = make([]indexedRow, len(c.rates))
	for i, value := range c.rates {
		ix, _ := slices.BinarySearch(x, c.at[i])
		iy, _ := slices.BinarySearch(y, c.at2[i])
		rows.irows[i] = indexedRow{at: [2]int{ix, iy}, value: value, line: c.lines[i]}
	}
	grid, err := t.gridOf(&rows, []tableAxis{{kind: t.index, header: t.index}, {kind: t.index2, header: t.index2}})
	if err != nil {
		return err
	}
	c.at, c.at2, c.rates = x, y, grid.grid
	return nil
}

// IndexSchedule is one combination's values along a holding index: At the
// index values, ascending, and Values the value from each. Value reads it.
type IndexSchedule struct {
	Index       string // one of HoldingIndexes
	SecondIndex string
	SecondAt    []float64
	At, Values  []float64
	Interpolate bool // between: interpolate (years to maturity only)
}

// Value is the schedule's value at index value x: the row with the largest
// index value at most x (the first row before it), or linear between the
// rows either side of x when interpolated; the last row past the end.
func (s *IndexSchedule) Value(x float64) float64 {
	return s.ValueAt(x, 0)
}

// ValueAt reads two holding coordinates, ignoring y for a one-axis schedule.
func (s *IndexSchedule) ValueAt(x, y float64) float64 {
	if s.SecondIndex == "" {
		i, j := scheduleBounds(s.At, x, s.Interpolate)
		// Preserve the existing order of operations.
		return scheduleRate(s.At, s.Values, x, i, j)
	}
	i, j := scheduleBounds(s.At, x, s.Interpolate && holdingInterpolates(s.Index))
	lo, hi := scheduleBounds(s.SecondAt, y, s.Interpolate && holdingInterpolates(s.SecondIndex))
	cols := len(s.SecondAt)
	a := scheduleRate(s.SecondAt, s.Values[i*cols:(i+1)*cols], y, lo, hi)
	if i == j {
		return a
	}
	b := scheduleRate(s.SecondAt, s.Values[j*cols:(j+1)*cols], y, lo, hi)
	return a + (b-a)*(x-s.At[i])/(s.At[j]-s.At[i])
}

func scheduleBounds(at []float64, x float64, interpolate bool) (int, int) {
	i := sort.Search(len(at), func(i int) bool { return at[i] > x })
	if i == 0 {
		return 0, 0
	}
	j := i - 1
	if i == len(at) || !interpolate {
		return j, j
	}
	return j, i
}

func scheduleRate(at, rates []float64, x float64, i, j int) float64 {
	a := rates[i]
	if i == j {
		return a
	}
	return a + (rates[j]-a)*(x-at[i])/(at[j]-at[i])
}

func holdingInterpolates(ix string) bool { return ix == IndexYearsToMaturity || ix == IndexTenor }

// loadHoldingTable reads a holding rule's pending from_table into its rule
// list: one rule per combination, its value the combination's (the first
// along an index, its schedule kept in the table's scheds).
func (v *Varying[T]) loadHoldingTable(base string, t *pendingTable) error {
	// A text key (a holdings field given by a table, FieldRules) reads its
	// value column as text, one value per combination.
	text := reflect.TypeFor[T]().Kind() == reflect.String
	if text && len(t.ops) > 0 {
		return fmt.Errorf("%s: a scale or an addition applies to numbers; this table holds text", t.key)
	}
	tab := &rateTable{key: t.key, file: t.file.File, scalar: true, unbounded: true, holdings: true, text: text, valueColumn: t.valueColumn, units: t.units, ops: t.ops, between: t.file.Between, pastRow: t.file.PastRow, pastColumn: t.file.PastColumn}
	r, err := openTableOf(base, t.file.File)
	if err != nil {
		return fmt.Errorf("%s: %w", t.key, err)
	}
	defer r.Close()
	recs, lines, err := tab.readRows(r)
	if err != nil {
		return fmt.Errorf("%s: %w", tab.label(), err)
	}
	combos, err := tableCombos(tab, t.file.Columns, recs, lines)
	if err != nil {
		return err
	}
	interp := tab.between == betweenInterpolate
	for _, index := range []string{tab.index, tab.index2} {
		if index != "" && len(t.indexes) != 0 && !slices.Contains(t.indexes, index) {
			return fmt.Errorf("%s: column %s: this input does not read a table by %s; it reads %s", tab.label(), index, strings.ReplaceAll(index, "_", " "), indexWords(t.indexes))
		}
	}
	if interp && !holdingInterpolates(tab.index) && !holdingInterpolates(tab.index2) {
		return fmt.Errorf("%s: between: interpolate reads between the rows of a years_to_maturity or tenor table", tab.label())
	}
	tab.interp = interp
	if len(t.indexes) == 0 && tab.index != "" {
		for _, c := range combos {
			tab.noteFirstHoldingValue(c)
		}
	}
	out := Varying[T]{name: v.name, path: t.key, table: tab, holdings: true}
	for _, c := range combos {
		tab.ruleLines = append(tab.ruleLines, firstLine(c.lines))
		if text {
			first := c.texts[0]
			if tab.index != "" { // the first row along the index; its schedule steps over the rows' positions
				first = c.texts[int(c.rates[0])]
				if len(t.indexes) != 0 {
					tab.scheds = append(tab.scheds, &IndexSchedule{Index: tab.index, At: c.at, Values: c.rates, Interpolate: false})
					tab.textRows = append(tab.textRows, c.texts)
				}
			}
			x := reflect.ValueOf(first).Convert(reflect.TypeFor[T]()).Interface().(T)
			out.rules = append(out.rules, rule[T]{when: tab.match(c), value: x})
			continue
		}
		x, err := holdingValue[T](c.rates[0])
		if err != nil {
			return fmt.Errorf("%s: %w", tab.label(), err)
		}
		out.rules = append(out.rules, rule[T]{when: tab.match(c), value: x})
		if tab.index != "" && len(t.indexes) != 0 {
			tab.scheds = append(tab.scheds, &IndexSchedule{Index: tab.index, SecondIndex: tab.index2, At: c.at, SecondAt: c.at2, Values: c.rates, Interpolate: tab.interp})
		}
	}
	*v = out
	return nil
}

func (t *rateTable) noteFirstHoldingValue(c *tableCombo) {
	axes := []string{t.index}
	first := []float64{c.at[0]}
	if t.index2 != "" {
		axes, first = append(axes, t.index2), append(first, c.at2[0])
	}
	for i, axis := range axes {
		if i == len(t.firstValue) {
			t.firstValue = append(t.firstValue, TableFirstIndex{Index: strings.ReplaceAll(axis, "_", " "), Value: first[i]})
		} else {
			t.firstValue[i].Value = min(t.firstValue[i].Value, first[i])
		}
	}
}

// LoadHoldingTable reads a holdings table on its own, not under a key's
// from_table, as a holding rule's table is read (loadHoldingTable): its
// key columns the holding keys and holdings attributes, at most one index
// column of indexes, and its values in the column valueColumn ("" for
// value). key names it in messages. Schedule reads a holding's values along
// the index; Validate checks them.
func LoadHoldingTable(path, key, valueColumn string, indexes []string) (HoldingRules[float64], error) {
	return loadHoldingValues(path, key, valueColumn, "", indexes)
}

// LoadHoldingRateTable reads a holdings table whose values are decimal rates.
func LoadHoldingRateTable(path, key, valueColumn string, indexes []string) (HoldingRules[float64], error) {
	return loadHoldingValues(path, key, valueColumn, yamlx.TableUnitRate, indexes)
}

func loadHoldingValues(path, key, valueColumn, units string, indexes []string) (HoldingRules[float64], error) {
	v := Varying[float64]{name: key, path: key, holdings: true}
	t := &pendingTable{key: key, file: rateTableFile{File: path}, indexes: indexes, valueColumn: valueColumn, units: units}
	if err := v.loadHoldingTable("", t); err != nil {
		return HoldingRules[float64]{}, err
	}
	return HoldingRules[float64]{v: v}, nil
}

// holdingValue is a holdings table's number as the key's value: the number,
// a list by year of it alone (prepayment.cpr's YearList), or a value type
// built from it (FromNumber: a sale tier).
func holdingValue[T any](x float64) (T, error) {
	if l, ok := any(YearList{x}).(T); ok {
		return l, nil
	}
	return Varying[T]{}.convert(x)
}

// loadTable reads a pending from_table into the rules (Varying.loadTable).
func (h *HoldingRules[T]) loadTable(base string) error { return h.v.loadTable(base) }

// pendingTables are the tables still pending (pendingTabler,
// PendingTables).
func (h *HoldingRules[T]) pendingTables() []error { return h.v.pendingTables() }

// declareIndexes gives a pending table the indexes its field declares
// (its indexes tag; none for a key read once per holding).
func (h *HoldingRules[T]) declareIndexes(ix []string) { h.v.declareIndexes(ix) }

// Table is the file the rules were read from (from_table; the first, where
// rules have tables of their own), "" for rules written in the YAML.
func (h HoldingRules[T]) Table() string {
	if ts := h.tables(); len(ts) > 0 {
		return ts[0].file
	}
	return ""
}

// Index is the holding index the table's rows step along (HoldingIndexes),
// "" for none: one value per holding.
func (h HoldingRules[T]) Index() string {
	if h.v.table == nil {
		return ""
	}
	return h.v.table.index
}

// Indexes lists the tables' axes when the input reads over time.
func (h HoldingRules[T]) Indexes() []string {
	var out []string
	for _, t := range h.tables() {
		if t.scheds == nil {
			continue
		}
		for _, ix := range []string{t.index, t.index2} {
			if ix != "" && !slices.Contains(out, ix) {
				out = append(out, ix)
			}
		}
	}
	return out
}

// FirstValueOnly reports any holding axes reduced to their first cell.
func (h HoldingRules[T]) FirstValueOnly() []TableFirstIndex {
	if h.v.table == nil {
		return nil
	}
	return slices.Clone(h.v.table.firstValue)
}

// TableBetween gives the table's between-rows rule (blank when neither the
// file nor its pick specifies one).
func (h HoldingRules[T]) TableBetween() string {
	if h.v.table == nil {
		return ""
	}
	return h.v.table.between
}

// Schedule is the holding's values along the table's index: the schedule
// of the first rule that matches it; nil when the table has no index or no
// row for the holding.
func (h HoldingRules[T]) Schedule(x Holding) *IndexSchedule {
	t, i := h.rowFor(x)
	if t == nil || i < 0 || t.scheds == nil {
		return nil
	}
	return t.scheds[i]
}

// rowFor is the table that gives the holding's rule, the key's own or its
// rule's, and the rule's place in it: -1 where the table has no row for the
// holding; a nil table where a rule of the YAML takes it, or none does.
func (h HoldingRules[T]) rowFor(x Holding) (*rateTable, int) {
	i := slices.IndexFunc(h.v.rules, func(r rule[T]) bool { return r.when.matchesHolding(x) })
	if h.v.table != nil {
		return h.v.table, i
	}
	for _, t := range h.v.rowTables {
		switch {
		case i == t.closing:
			return t.tab, -1
		case i >= t.first && i < t.closing:
			return t.tab, t.rows[i-t.first]
		}
	}
	return nil, -1
}

// tables are the tables the rules were read from: the key's own, or its
// rules'.
func (h HoldingRules[T]) tables() []*rateTable {
	if h.v.table != nil {
		return []*rateTable{h.v.table}
	}
	var out []*rateTable
	for _, t := range h.v.rowTables {
		out = append(out, t.tab)
	}
	return out
}

// ScheduleText is a table of text's schedule for the holding (Schedule)
// and its texts: the schedule's value along the index is the position of
// the text that applies. nil for none.
func (h HoldingRules[T]) ScheduleText(x Holding) (*IndexSchedule, []string) {
	t, i := h.rowFor(x)
	if t == nil || i < 0 || t.textRows == nil {
		return nil, nil
	}
	return t.scheds[i], t.textRows[i]
}

// NoRow reports whether the holding's value is a table's, the key's own or a
// rule's, with no row for it, which then runs at the key's blank value, and counts it in m
// (nil counts nothing).
func (h HoldingRules[T]) NoRow(x Holding, m *HoldingMisses) bool {
	t, i := h.rowFor(x)
	if t == nil || i >= 0 {
		return false
	}
	m.add(t, x)
	return true
}

// validateSchedules runs check on each value along an index after the
// first (the rule's own value, which Validate checks).
func (h *HoldingRules[T]) validateSchedules(check func(T) error) []error {
	var errs []error
	for _, t := range h.tables() {
		errs = append(errs, validateSchedules(t, check)...)
	}
	return errs
}

func validateSchedules[T any](t *rateTable, check func(T) error) []error {
	var errs []error
	for _, s := range t.scheds {
		for j := 1; j < len(s.Values); j++ {
			x, err := holdingValue[T](s.Values[j])
			if err == nil {
				err = check(x)
			}
			if err != nil {
				at := ""
				if n := len(s.SecondAt); n > 0 {
					at = fmt.Sprintf("%s %v, %s %v", s.Index, s.At[j/n], s.SecondIndex, s.SecondAt[j%n])
				} else {
					at = fmt.Sprintf("%s %v", s.Index, s.At[j])
				}
				errs = append(errs, fmt.Errorf("%s, %s: %w", t.label(), at, err))
			}
		}
	}
	return capErrors(errs)
}

// holdingCombo names a holding by a holdings table's key columns, as the
// holding holds them: "rating BB, issuer_type private".
func (t *rateTable) holdingCombo(x Holding) string {
	parts := make([]string, len(t.cols))
	for i, c := range t.cols {
		s := x.field(c.name)
		if s == "" {
			s = "(blank)"
		}
		parts[i] = c.name + " " + s
	}
	return strings.Join(parts, ", ")
}

// HoldingMisses tallies the holdings a holdings table has no row for, one
// tally per table (NoRow), for the run log (Notes) and the GUI (Summary).
type HoldingMisses struct {
	tables []*rateTable
	tally  []*tableMiss
}

// add counts holding x in table t's tally.
func (m *HoldingMisses) add(t *rateTable, x Holding) {
	if m == nil {
		return
	}
	i := slices.Index(m.tables, t)
	if i < 0 {
		i = len(m.tables)
		m.tables = append(m.tables, t)
		m.tally = append(m.tally, &tableMiss{counts: map[string]int{}, ids: map[string][]string{}})
	}
	m.tally[i].add(t.holdingCombo(x), x.ID)
}

// Notes are the run log's lines, one per table some holding found no row
// in:
//
//	inv_exp.csv: 3 holdings have no row (rating BB); they ran at the default.
func (m *HoldingMisses) Notes() []string {
	if m == nil {
		return nil
	}
	var out []string
	for i, t := range m.tables {
		out = append(out, m.tally[i].note(t.file, "holding", "holdings"))
	}
	return out
}

// HoldingTableMiss is one holdings table's holdings without a row: the key
// and file, how many, and by combination (up to three holding IDs each).
type HoldingTableMiss struct {
	Key     string           `json:"key"`
	File    string           `json:"file"`
	Missing int              `json:"missing"`
	Combos  []TableMissCombo `json:"combos"`
}

// Summary is each table's holdings without a row, in the order first
// seen.
func (m *HoldingMisses) Summary() []HoldingTableMiss {
	if m == nil {
		return nil
	}
	out := make([]HoldingTableMiss, len(m.tables))
	for i, t := range m.tables {
		x := m.tally[i]
		out[i] = HoldingTableMiss{Key: t.key, File: t.file, Missing: x.records}
		for _, c := range x.combos {
			ids := x.ids[c]
			out[i].Combos = append(out[i].Combos, TableMissCombo{Combo: c, Records: x.counts[c], IDs: slices.Clone(ids[:min(len(ids), maxMissIDs)])})
		}
	}
	return out
}
