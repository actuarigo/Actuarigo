package assumptions

// Indexes of a table read over time (TB1a, D7 and D8): what the rows of a
// list table step along. A list table (rates by policy year: a *_table
// key, or a from_table on a list key) finds its index columns by header
// name among policy_year, attained_age, calendar_year and projection_year;
// every other column is a key column, as before. A file with only
// policy_year reads exactly as it always has (rows 1, 2, … with no gaps,
// the last held or ended as the key's reader says). Any other index, or
// two of them (long format: one row per pair, every pair of the grid
// present), is a new form:
//
//	sex,attained_age,rate              # by attained age, 1-D
//	male,40,0.010
//	male,60,0.020
//
//	attained_age,calendar_year,rate    # any two indexes, 2-D
//	40,2026,0.05
//	40,2028,0.03
//	...
//
// A row applies from its index value until the next row's; before the
// first row the first applies; past the last row the last holds. With
// between: interpolate (beside from_table, or in a *_table mapping),
// attained age reads linearly between the rows' ages; anywhere else
// interpolate is an error.
//
// Attained age is the engine's own: issue age + policy year − 1, the
// convention mortality reads (assumptions/mortality.go). It steps at the
// policy anniversary, as policy year does, so an attained-age table is
// read through the same per-policy list by policy year: each issue age's
// view of the rows, built once when the table loads (rule.ages) and shared
// by every policy of that issue age, with no allocation per policy.
//
// Calendar year and projection year step part-way through a policy year,
// so a list read along one is read month by month through the one
// accessor (ListIndex, RepeatingVector.AtMonth): the table's rows by year,
// dense from its first index value to its last, and, for each policy, the
// shift and offset that put its month k on its row (ListIndexFor, from
// the policy's clock): calendar year of month m as the engine dates its
// months (calYearOf), projection year (m − 1)/12 + 1 from the valuation
// date. Those are the inputs read month by month, which say so on their
// field (read:"monthly", readsMonthly). Every other input is computed
// once per policy year (an annual rate spread over the year's months, a
// crediting term's start, a dividend declared at the anniversary, the
// reserves' annual steps) and reads such a table at each anniversary, as
// a list by policy year (TB1c, anniversaryViews below). A list offset
// from policy year 1 (a trail from policy year 2, a list by post-level
// year) is read with its offset (Varying.ForFrom).

import (
	"fmt"
	"maps"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// The index columns of a table read over time.
const (
	IndexPolicyYear     = "policy_year"
	IndexAttainedAge    = "attained_age"
	IndexCalendarYear   = "calendar_year"
	IndexProjectionYear = "projection_year"
	IndexPostLevelYear  = "post_level_year"
)

// tableIndexes are every index column a list table can have, in order.
var tableIndexes = []string{IndexPolicyYear, IndexAttainedAge, IndexCalendarYear, IndexProjectionYear}

// PolicyTableIndexes are the indexes available on the liability side.
func PolicyTableIndexes() []string { return append(slices.Clone(tableIndexes), IndexIssueAge) }

// IsTableIndex reports whether a table's header cell names an index its
// rows can step along: a policy's (PolicyTableIndexes) or a holding's
// (HoldingIndexes), or one of extra (a standard table's own indexes,
// TB5). Any case, surrounding spaces ignored. The GUI's table page and
// the workbook tab format (internal/tablebook) both read it.
func IsTableIndex(c string, extra ...string) bool {
	c = strings.ToLower(strings.TrimSpace(c))
	return slices.Contains(PolicyTableIndexes(), c) || slices.Contains(HoldingIndexes, c) || slices.Contains(extra, c)
}

// The indexes only a standard table reads (TB5, standardtable.go), each
// where its input declares it: issue age (the policy's issue age, fixed
// for its life), years waited (whole policy years before a GLWB's first
// withdrawal) and years to maturity (whole policy years to the policy's
// maturity, IndexYearsToMaturity). Elsewhere a column of that name is a
// key column, as before (issue_age matching "and up").
const (
	IndexIssueAge    = "issue_age"
	IndexYearsWaited = "years_waited"
)

// standardIndexes are the indexes a standard table may step along beside
// tableIndexes, each only where its input declares it.
var standardIndexes = []string{IndexIssueAge, IndexYearsWaited, IndexYearsToMaturity, IndexPostLevelYear}

// interpolatedIndexes are the indexes between: interpolate reads linearly
// between the rows of (D8).
var interpolatedIndexes = []string{IndexAttainedAge, IndexIssueAge}

// yearIndexes are the indexes the engine reads at the policy anniversary,
// through the list by policy year itself: what an input declares when it
// declines calendar and projection year, and what a table reads that no
// field declares anything for (a block leaf's, a table read on its own).
var yearIndexes = []string{IndexPolicyYear, IndexAttainedAge}

// maxTableAge is the last attained age an attained-age table is built
// out to (and the largest issue age with a view of its own): the largest
// maturity age a basis takes. Past it the last age's value holds for a
// list read as repeating; a list read as ending ends there.
const maxTableAge = 150

// Between rows: step (the default) or interpolate.
const (
	betweenStep        = "step"
	betweenInterpolate = "interpolate"
)

// indexesTag is the struct tag an input declares its indexes in.
const indexesTag = "indexes"

// overTimeTypes are the value types the generic table reader builds into
// a list by policy year: an input of one is read over time.
var overTimeTypes = []reflect.Type{reflect.TypeFor[Varying[[]float64]](), reflect.TypeFor[Varying[yearRatesFile]](), reflect.TypeFor[rateTableFile](), reflect.TypeFor[Varying[artFile]]()}

// FieldIndexes are the indexes a loader field reads its table along: its
// indexes tag (a comma-separated list), else all four (TableIndexes) for
// an input the generic reader builds over time (a list by policy year, or
// a rate table key); nil for any other field. An input that cannot read
// one declines it in its tag, saying why beside it. The declaration lives here, on the
// loader's field, and the GUI's schema reads it (a field's indexes).
func FieldIndexes(sf reflect.StructField) []string {
	t := sf.Type
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	scope := sf.Tag.Get("index_scope")
	if scope == "holdings" {
		return slices.Clone(HoldingIndexes)
	}
	if slices.Contains(overTimeTypes, t) || scope == "policy" {
		return withPolicyIndexes(parseIndexes(sf.Tag.Get(indexesTag)))
	}
	return parseIndexes(sf.Tag.Get(indexesTag))
}

// withPolicyIndexes keeps an input's own axes and adds every policy axis.
func withPolicyIndexes(own []string) []string {
	for _, index := range PolicyTableIndexes() {
		if !slices.Contains(own, index) {
			own = append(own, index)
		}
	}
	return own
}

// parseIndexes reads an indexes tag.
func parseIndexes(tag string) []string {
	var out []string
	for _, s := range strings.Split(tag, ",") {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// TableIndexes are every index a table can step along (D7), in order.
func TableIndexes() []string { return slices.Clone(tableIndexes) }

// OverTimeKeys are the liability assumptions file's inputs read over time,
// by dotted key (lists keyed by their FileShapes key: strategies.cap_by_
// policy_year), with the indexes each declares (FieldIndexes).
func OverTimeKeys() map[string][]string {
	out := map[string][]string{}
	var walk func(t reflect.Type, prefix string)
	walk = func(t reflect.Type, prefix string) {
		for i := range t.NumField() {
			sf := t.Field(i)
			name, _, _ := strings.Cut(sf.Tag.Get("yaml"), ",")
			if !sf.IsExported() || name == "-" {
				continue
			}
			if strings.Contains(sf.Tag.Get("yaml"), ",inline") {
				walk(sf.Type, prefix)
				continue
			}
			if name == "" {
				continue
			}
			if ix := FieldIndexes(sf); ix != nil {
				out[prefix+name] = ix
				continue
			}
			ft := sf.Type
			for ft.Kind() == reflect.Pointer {
				ft = ft.Elem()
			}
			if ft.Kind() == reflect.Struct && !strings.HasPrefix(ft.Name(), "Varying[") {
				walk(ft, prefix+name+".")
			}
		}
	}
	walk(reflect.TypeFor[liabilityFile](), "")
	for k, shape := range FileShapes() {
		walk(reflect.TypeOf(shape), k+".")
	}
	return out
}

// readTag is the struct tag an input read month by month declares itself
// in (read:"monthly", readMonthly): it reads a table by calendar or
// projection year at each month's row, through ListIndexFor and AtMonth
// at its read site. Any other input reads such a table at each policy
// anniversary (anniversaryViews), as a list by policy year (TB1c).
const (
	readTag     = "read"
	readMonthly = "monthly"
)

// readsMonthly reports whether a field reads its table month by month (its
// read tag).
func readsMonthly(sf reflect.StructField) bool { return sf.Tag.Get(readTag) == readMonthly }

// monthlyReader is an input whose pending table is read month by month
// (resolveTables reads the read tag).
type monthlyReader interface{ readMonthly() }

func (v *Varying[T]) readMonthly() {
	if v.fromTable != nil {
		v.fromTable.monthly = true
	}
	for i := range v.rules {
		if p := v.rules[i].row.table(); p != nil {
			p.monthly = true
		}
	}
}

// declaredIndexes is an input whose pending table takes the indexes its
// field declares (resolveTables reads the tag).
type declaredIndexes interface{ declareIndexes([]string) }

func (v *Varying[T]) declareIndexes(ix []string) {
	if v.fromTable != nil {
		v.fromTable.indexes = ix
	}
	for i := range v.rules {
		if p := v.rules[i].row.table(); p != nil {
			p.indexes = ix
		}
	}
}

// checkBetween checks a between option's value.
func checkBetween(key, s string) (string, error) {
	switch s = strings.TrimSpace(s); s {
	case "", betweenStep, betweenInterpolate:
		return s, nil
	}
	return "", fmt.Errorf("%s: between is step or interpolate, not %q", key, s)
}

// betweenText is a decoded between value as text; blank for none (a blank
// is the default, step).
func betweenText(x any) string {
	if x == nil {
		return ""
	}
	return fmt.Sprint(x)
}

// tableAxis is an index column of a list table: its kind (policy_year,
// attained_age, ...), header and position.
type tableAxis struct {
	kind, header string
	at           int
}

// indexColumns finds a list table's index columns (by header name) and
// checks them against what the input reads and its between option.
func (t *rateTable) indexColumns(header []string, columns map[string]string) (axes []tableAxis, errs []error) {
	for i, h := range header {
		h = strings.TrimSpace(h)
		l := strings.ToLower(h)
		if l == IndexIssueAge && slices.ContainsFunc(slices.Collect(maps.Keys(columns)), func(k string) bool { return strings.EqualFold(k, h) }) {
			continue // an explicitly mapped issue age remains a key column
		}
		if !slices.Contains(tableIndexes, l) && !(slices.Contains(standardIndexes, l) && slices.Contains(t.indexes, l)) && !(t.firstOnly && l == IndexIssueAge) {
			continue
		}
		if slices.ContainsFunc(axes, func(a tableAxis) bool { return a.kind == l }) {
			errs = append(errs, fmt.Errorf("%s: two columns name %s", t.label(), l))
			continue
		}
		axes = append(axes, tableAxis{kind: l, header: strings.TrimSpace(h), at: i})
	}
	reads := t.indexes
	if reads == nil {
		reads = yearIndexes
	}
	for _, a := range axes {
		if !t.firstOnly && !slices.Contains(reads, a.kind) {
			errs = append(errs, fmt.Errorf("%s: column %s: this input does not read a table by %s; it reads %s", t.label(), a.header, strings.ReplaceAll(a.kind, "_", " "), indexWords(reads)))
		}
	}
	if t.firstOnly && len(axes) == 0 && t.between == betweenInterpolate {
		errs = append(errs, fmt.Errorf("%s: between applies to a table read over time (by attained age)", t.label()))
		return axes, errs
	}
	if len(axes) > 2 {
		errs = append(errs, fmt.Errorf("%s: %d index columns; a table steps along one or two (%s)", t.label(), len(axes), indexWords(reads)))
	}
	if t.between == betweenInterpolate && !slices.ContainsFunc(axes, func(a tableAxis) bool { return slices.Contains(interpolatedIndexes, a.kind) }) {
		if t.firstOnly || slices.Contains(t.indexes, IndexIssueAge) {
			errs = append(errs, fmt.Errorf("%s: between: interpolate reads between the rows' attained or issue ages, and the table has no attained_age or issue_age column", t.label()))
		} else {
			errs = append(errs, fmt.Errorf("%s: between: interpolate reads between the rows' attained ages, and the table has no attained_age column", t.label()))
		}
	}
	return axes, errs
}

// indexWords lists indexes in words: "policy year or attained age".
func indexWords(ix []string) string {
	words := make([]string, len(ix))
	for i, k := range ix {
		words[i] = strings.ReplaceAll(k, "_", " ")
	}
	if len(words) < 2 {
		return strings.Join(words, "")
	}
	return strings.Join(words[:len(words)-1], ", ") + " or " + words[len(words)-1]
}

// legacyIndex reports whether the axes are today's: policy_year alone,
// read 1, 2, … with no gaps (D6).
func legacyIndex(axes []tableAxis) bool {
	return len(axes) == 1 && axes[0].kind == IndexPolicyYear
}

// indexValue reads a row's index cell: a whole number, a policy year from
// 1, an attained age from 0 to maxTableAge.
func indexValue(a tableAxis, cell string) (int, error) {
	s := strings.TrimSpace(cell)
	n, err := strconv.Atoi(s)
	switch {
	case err != nil:
		return 0, fmt.Errorf("%s %q is not a whole number", a.header, s)
	case a.kind == IndexAttainedAge && (n < 0 || n > maxTableAge):
		return 0, fmt.Errorf("%s %d is not an attained age from 0 to %d", a.header, n, maxTableAge)
	case a.kind == IndexIssueAge && (n < 0 || n > maxTableAge):
		return 0, fmt.Errorf("%s %d is not an issue age from 0 to %d", a.header, n, maxTableAge)
	case (a.kind == IndexYearsWaited || a.kind == IndexYearsToMaturity) && (n < 0 || n > maxTableAge):
		return 0, fmt.Errorf("%s %d is not a whole number of years from 0 to %d", a.header, n, maxTableAge)
	case (a.kind == IndexPolicyYear || a.kind == IndexPostLevelYear) && n < 1:
		return 0, fmt.Errorf("%s %q is not a policy year (1, 2, …)", a.header, s)
	case (a.kind == IndexPolicyYear || a.kind == IndexPostLevelYear) && n > yamlx.MaxHorizonYears:
		return 0, yamlx.OverLimit(a.header, n, yamlx.MaxHorizonYears, "use a smaller index value")
	case a.kind == IndexProjectionYear && (n < 1 || n > yamlx.MaxHorizonYears):
		return 0, fmt.Errorf("%s %q is not a projection year (1 to %d)", a.header, s, yamlx.MaxHorizonYears)
	case a.kind == IndexCalendarYear && (n < minCalendarYear || n > maxCalendarYear):
		return 0, fmt.Errorf("%s %q is not a calendar year (%d to %d)", a.header, s, minCalendarYear, maxCalendarYear)
	}
	return n, nil
}

// indexedRow is a row of a table read along new indexes: its index values
// (by axis) and value.
type indexedRow struct {
	at    [2]int
	value float64
	line  int
}

// buildAges builds a combination's views by issue age (tableCombo.ages)
// from its rows along the axes: for issue age a, the list by policy year
// whose year y is the table at attained age a + y − 1 (and, for a 2-D
// table, policy year y). Rows step (hold before the first and past the
// last), attained age interpolating with between: interpolate. It checks
// the rows: each index value pair once, and every pair of the grid there.
func (t *rateTable) buildAges(c *tableCombo, axes []tableAxis) error {
	ag, err := t.gridOf(c, axes)
	if err != nil {
		return err
	}
	vals, grid := ag.vals, ag.grid
	// age is the axis of attained age (-1 for none), year policy year's.
	age, year := -1, -1
	for k, a := range axes {
		switch a.kind {
		case IndexAttainedAge:
			age = k
		case IndexPolicyYear:
			year = k
		}
	}
	if k := axes[0].kind; len(axes) == 1 && (k == IndexCalendarYear || k == IndexProjectionYear) {
		// By year from the first row's to the last's, each row until the
		// next; the policy's month finds its row through its ListIndex.
		first, last := vals[0][0], vals[0][len(vals[0])-1]
		c.rates = make([]float64, last-first+1)
		for y := range c.rates {
			c.rates[y] = grid[sort.SearchInts(vals[0], first+y+1)-1]
		}
		c.tkind, c.tfirst = timeKinds[k], first
		if !t.monthly { // read at each anniversary: the policies' views of the rows (TB1c)
			c.ages = anniversaryViews(c.rates)
		}
		return nil
	}
	interp := t.between == betweenInterpolate
	interpAxis := age // attained age when the table has it (TB1a), else issue age
	for k, a := range axes {
		if a.kind == IndexIssueAge && age < 0 {
			interpAxis = k
		}
	}
	cellAt := func(at [2]int) float64 { return ag.cellAt(at, interpAxis, interp) }
	if len(axes) == 1 && axes[0].kind == IndexIssueAge {
		c.ages = make([][]float64, maxTableAge+1)
		for a := range c.ages {
			rates := make([]float64, maxPolicyYears)
			rate := cellAt([2]int{a})
			for i := range rates {
				rates[i] = rate
			}
			c.ages[a] = rates
		}
		c.tkind = byIssueAge
		return nil
	}
	if len(axes) == 1 && axes[0].kind == IndexPostLevelYear {
		last := vals[0][len(vals[0])-1]
		if last > yamlx.MaxHorizonYears {
			return yamlx.OverLimit("post-level year", last, yamlx.MaxHorizonYears, "")
		}
		c.rates = make([]float64, last)
		for y := range c.rates {
			c.rates[y] = cellAt([2]int{y + 1})
		}
		return nil
	}
	absoluteYear := slices.Contains(t.indexes, IndexPostLevelYear)
	if len(axes) == 1 && axes[0].kind == IndexPolicyYear {
		first, last := vals[0][0], vals[0][len(vals[0])-1]
		c.rates = make([]float64, last-first+1)
		for i := range c.rates {
			c.rates[i] = cellAt([2]int{first + i})
		}
		c.grid = &gridIndex{kinds: [2]uint8{byPolicyYear, byPolicyYear}, first: [2]int{first, 1}, cols: 1, rows: c.rates, anniversary: true, absoluteYear: true}
		return nil
	}
	if len(axes) == 2 && (age < 0 || year < 0 || absoluteYear) {
		// Any other pair: a grid by year on each axis, from its first row's
		// value to its last, read month by month through the policy's
		// ListIndex (both axes placed by ListIndexFor).
		first := [2]int{vals[0][0], vals[1][0]}
		n1, cols := vals[0][len(vals[0])-1]-first[0]+1, vals[1][len(vals[1])-1]-first[1]+1
		if n1 > yamlx.MaxRateTableRows/cols {
			return yamlx.OverLimit("table cells", n1*cols, yamlx.MaxRateTableRows, "use a smaller index range")
		}
		c.rates = make([]float64, n1*cols)
		for i := range n1 {
			for j := range cols {
				c.rates[i*cols+j] = cellAt([2]int{first[0] + i, first[1] + j})
			}
		}
		c.grid = &gridIndex{kinds: [2]uint8{axisKinds[axes[0].kind], axisKinds[axes[1].kind]}, first: first, cols: cols, continueByAge: t.pastColumn == PastColumnContinueByAge}
		if !t.monthly { // read at each anniversary: each policy's list, built from the rows (TB1c)
			c.grid.anniversary, c.grid.rows, c.grid.absoluteYear = true, c.rates, absoluteYear
		}
		return nil
	}
	// cell is the table at attained age x and policy year y.
	cell := func(x, y int) float64 {
		var at [2]int
		for k := range axes {
			at[k] = y
			if k == age {
				at[k] = x
			}
		}
		return cellAt(at)
	}
	c.ages = make([][]float64, maxTableAge+1)
	switch {
	case year < 0: // attained age alone: each issue age's view of one list by age
		dense := make([]float64, maxTableAge+1)
		for x := range dense {
			dense[x] = cell(x, 0)
		}
		for a := range c.ages {
			c.ages[a] = dense[a:]
		}
	default: // attained age × policy year: each issue age's diagonal
		for a := range c.ages {
			list := make([]float64, maxTableAge-a+1)
			for y := range list {
				list[y] = cell(a+y, y+1)
			}
			c.ages[a] = list
		}
	}
	return nil
}

// axisGrid is a combination's rows along its axes: each axis' values,
// sorted, and the grid of values (row-major: first axis by second; n2 the
// second axis' length, 1 for one axis).
type axisGrid struct {
	axes      []tableAxis
	vals      [][]int
	n2        int
	grid      []float64
	firstLine int
}

// gridOf checks a combination's rows along the axes (each index value pair
// once, and, by two indexes, every pair of the grid there) and builds its
// grid.
func (t *rateTable) gridOf(c *tableCombo, axes []tableAxis) (*axisGrid, error) {
	at := t.label()
	if combo := t.comboText(c.cells); combo != "" {
		at += " (" + combo + ")"
	}
	// The axes' values, sorted, and the grid of values.
	vals := make([][]int, len(axes))
	for _, r := range c.irows {
		for k := range axes {
			if !slices.Contains(vals[k], r.at[k]) {
				vals[k] = append(vals[k], r.at[k])
			}
		}
	}
	for k := range vals {
		sort.Ints(vals[k])
	}
	n2 := 1
	if len(axes) == 2 {
		n2 = len(vals[1])
	}
	grid := make([]float64, len(vals[0])*n2)
	seen := make([]int, len(grid)) // the line of the row, 0 for none
	for _, r := range c.irows {
		i := sort.SearchInts(vals[0], r.at[0]) * n2
		if len(axes) == 2 {
			i += sort.SearchInts(vals[1], r.at[1])
		}
		if seen[i] != 0 {
			return nil, fmt.Errorf("%s: %s is given twice (lines %d and %d)", at, axisText(axes, r.at), seen[i], r.line)
		}
		seen[i], grid[i] = r.line, r.value
	}
	if len(axes) == 2 {
		for i := range seen {
			if seen[i] == 0 {
				return nil, fmt.Errorf("%s: no row for %s: the index columns must form a full grid (every %s with every %s)", at,
					axisText(axes, [2]int{vals[0][i/n2], vals[1][i%n2]}), axes[0].header, axes[1].header)
			}
		}
	}
	return &axisGrid{axes: axes, vals: vals, n2: n2, grid: grid, firstLine: seen[0]}, nil
}

// takeFirst reduces a once-per-policy table to the lowest cell in each key block.
func (t *rateTable) takeFirst(c *tableCombo, axes []tableAxis) error {
	g, err := t.gridOf(c, axes)
	if err != nil {
		return err
	}
	if t.firstValue == nil {
		for k, axis := range axes {
			t.firstValue = append(t.firstValue, TableFirstIndex{Index: strings.ReplaceAll(axis.kind, "_", " "), Value: float64(g.vals[k][0])})
		}
	} else {
		for k := range axes {
			t.firstValue[k].Value = min(t.firstValue[k].Value, float64(g.vals[k][0]))
		}
	}
	if t.text {
		c.texts = c.texts[slices.Index(c.lines, g.firstLine):][:1]
	} else {
		c.rates = g.grid[:1]
	}
	return nil
}

// cellAt is the grid at index values at (by axis): each axis steps (the
// first row before the first, the last past the last), the axis interp
// (-1 for none) interpolating linearly between its rows when interpolate
// is set.
func (g *axisGrid) cellAt(at [2]int, interp int, interpolate bool) float64 {
	var i [2]int
	var w float64 // the weight on the next row along interp, interpolating
	for k := range g.axes {
		p := at[k]
		j := sort.SearchInts(g.vals[k], p+1) - 1 // the last row at or before p
		if j < 0 {
			j = 0 // before the first row: the first
		}
		if k == interp && interpolate && j+1 < len(g.vals[k]) && p > g.vals[k][j] {
			w = float64(p-g.vals[k][j]) / float64(g.vals[k][j+1]-g.vals[k][j])
		}
		i[k] = j
	}
	idx := func(i [2]int) int {
		if len(g.axes) == 2 {
			return i[0]*g.n2 + i[1]
		}
		return i[0]
	}
	v := g.grid[idx(i)]
	if w > 0 {
		next := i
		next[interp]++
		v += w * (g.grid[idx(next)] - v)
	}
	return v
}

// axisText names a row by its index values: "attained_age 45, policy_year
// 3".
func axisText(axes []tableAxis, at [2]int) string {
	parts := make([]string, len(axes))
	for k, a := range axes {
		parts[k] = a.header + " " + strconv.Itoa(at[k])
	}
	return strings.Join(parts, ", ")
}

// The kinds of a list read month by month (rule.tkind): none (by policy
// year), by calendar year, by projection year; and, on a grid's axis (a
// table by two indexes but attained age × policy year, gridIndex), by
// attained age.
const (
	byPolicyYear uint8 = iota
	byCalendarYear
	byProjectionYear
	byAttainedAge
	byIssueAge
	byPostLevelYear
)

var timeKinds = map[string]uint8{IndexCalendarYear: byCalendarYear, IndexProjectionYear: byProjectionYear}

// axisKinds are a grid axis' kinds, by index.
var axisKinds = map[string]uint8{IndexPolicyYear: byPolicyYear, IndexAttainedAge: byAttainedAge, IndexCalendarYear: byCalendarYear, IndexProjectionYear: byProjectionYear, IndexIssueAge: byIssueAge, IndexPostLevelYear: byPostLevelYear}

// gridIndex is a table by two indexes, any pair but attained age × policy
// year (rule.ages): its rows by year on each axis, dense from the axis'
// first value (the rule's value, row-major: first axis by second), the
// axes' kinds and first values, and the second axis' length.
type gridIndex struct {
	kinds [2]uint8
	first [2]int
	cols  int
	// anniversary: an input read once per policy year (TB1c), whose list
	// by policy year For builds for each policy from rows (the rule's
	// value) at its anniversaries (anniversaryList); false for one read
	// month by month.
	anniversary   bool
	absoluteYear  bool
	continueByAge bool
	rows          []float64
}

// axisIndex is where policy month k falls on an axis of kind kind whose
// first row is first, for a policy p: k reads row (k + shift)/12 + off.
func axisIndex(kind uint8, first int, p Policy) (shift, off int) {
	var c0 int // policy month 0's month in the index's own count, in years × 12
	switch kind {
	case byCalendarYear:
		c0 = p.Clock.Start - p.Clock.Duration
	case byProjectionYear:
		c0 = -p.Clock.Duration + 12 // projection year 1 is months 0 to 11
	case byPostLevelYear:
		c0 = 12 - p.LevelMonths
	case byAttainedAge:
		c0 = 12 * p.IssueAge // attained age issue age + policy year − 1
	default:
		c0 = 12 // policy year k/12 + 1
	}
	// k + c0 = 12q + (k + shift) with 0 <= shift < 12: the year is
	// (k + shift)/12 + q for every k >= 0.
	shift = ((c0 % 12) + 12) % 12
	q := (c0 - shift) / 12
	return shift, q - first
}

// The calendar years a table's rows may name.
const (
	minCalendarYear = 1800
	maxCalendarYear = 2400
)

// ageView is the rule's value for an issue age (rule.ages): the view built
// for it, the last for an issue age past maxTableAge.
func ageView[T any](ages []T, issueAge int) T {
	return ages[min(max(issueAge, 0), len(ages)-1)]
}

// mapAges converts each issue age's view with f (mapVarying, loadTable's
// value types); the first error.
func mapAges[T, U any](ages []T, f func(T) (U, error)) ([]U, error) {
	if ages == nil {
		return nil, nil
	}
	out := make([]U, len(ages))
	for a, x := range ages {
		u, err := f(x)
		if err != nil {
			return nil, err
		}
		out[a] = u
	}
	return out, nil
}

// checkAges runs check on each issue age's view, up to the first that
// fails: the views of one table share their rows, so one error says it.
func checkAges[T any](ages []T, check func(T) error) []error {
	for _, x := range ages {
		if err := check(x); err != nil {
			return []error{err}
		}
	}
	return nil
}

// ListIndexFor is the resolver of the one accessor for a policy's list
// (ListIndex): where the policy's months fall in the list v gives it, set
// up once per policy beside the list's own For. The zero ListIndex (policy
// year) but for a table by calendar or projection year, whose rows the
// policy's clock (Policy.Clock) places: policy month k falls in calendar
// month c0 + k (c0 = Start − Duration), calendar year (c0 + k)/12, and in
// projection year (k − Duration)/12 + 1; the row is that year less the
// table's first, so before the table its first row applies and past it
// its last (AtMonth clamps).
func ListIndexFor(v Varying[[]float64], p Policy) ListIndex {
	for _, r := range v.rules {
		if !r.when.matches(p) {
			continue
		}
		if r.ages != nil || r.grid != nil && r.grid.anniversary {
			return ListIndex{} // read at the anniversary: For gives the list by policy year
		}
		if g := r.grid; g != nil { // two indexes: each axis placed
			return g.listIndex(p)
		}
		if r.tkind == byPolicyYear {
			return ListIndex{}
		}
		shift, off := axisIndex(r.tkind, r.tfirst, p)
		return ListIndex{shift: int32(shift), off: int32(off)}
	}
	return ListIndex{} // no row: the key's blank meaning, by policy year
}

// listIndex places a policy's months on a grid's two axes (ListIndexFor).
func (g *gridIndex) listIndex(p Policy) ListIndex {
	s1, o1 := axisIndex(g.kinds[0], g.first[0], p)
	s2, o2 := axisIndex(g.kinds[1], g.first[1], p)
	ix := ListIndex{shift: int32(s1), off: int32(o1), shift2: int32(s2), off2: int32(o2), cols: int32(g.cols)}
	if g.kinds[0] == byIssueAge {
		ix.shift, ix.off = fixedListAxis, int32(p.IssueAge-g.first[0])
	}
	if g.kinds[1] == byIssueAge {
		ix.shift2, ix.off2 = fixedListAxis, int32(p.IssueAge-g.first[1])
	}
	if g.continueByAge {
		ix.cols = -ix.cols
	}
	return ix
}

// Read at the anniversary (TB1c). An input the engine reads once per
// policy year (an annual rate spread over the year's months, a crediting
// term's rate, a dividend, a charge the reserves step yearly) reads a
// table by calendar or projection year, for policy year y, at the row in
// force at the start of that policy year: the row the accessor gives its
// anniversary month, RepeatingVector.AtMonth(ix, 12(y − 1)), with ix the
// policy's ListIndexFor. Every index advances by one at each anniversary,
// so the policy's list by policy year is the table's rows from the row of
// its first anniversary on: the first row before the table (a policy year
// that began before the valuation date reads projection year 1's), the
// last held past it. The engine reads that list where it reads any list
// by policy year (At, [y − 1]), with no change at the read site and no
// branch in the month loop.
//
// A table by one of these indexes is shared: its rows padded with the
// first row before and the last after (anniversaryViews), and each
// policy's list a view of maxPolicyYears of them, chosen once per policy
// by the row its first anniversary falls on (anniversaryView), with no
// allocation per policy. A table by two indexes (attained age × calendar
// year, …) has one list per pair of starting rows, too many to share:
// For builds the policy's list from the rows when its basis is resolved
// (anniversaryList), once per policy.

// maxPolicyYears is the length of a policy's list read at the
// anniversary: every policy year a policy can have (issue age 0 to age
// maxTableAge).
const maxPolicyYears = maxTableAge + 1

// anniversaryViews are the views of a table's rows by year (from its
// first) that policies read at their anniversaries: view j is the list by
// policy year of a policy whose first anniversary falls on row j −
// maxPolicyYears, each element the row AtMonth gives that anniversary.
func anniversaryViews(rows []float64) [][]float64 {
	pad := make([]float64, len(rows)+2*maxPolicyYears-1)
	from := ListIndex{off: -maxPolicyYears} // pad[i] is row i − maxPolicyYears, clamped
	for i := range pad {
		pad[i] = RepeatingVector(rows).AtMonth(from, 12*i)
	}
	views := make([][]float64, len(rows)+maxPolicyYears)
	for j := range views {
		views[j] = pad[j : j+maxPolicyYears : j+maxPolicyYears]
	}
	return views
}

// anniversaryView is the view a policy reads (anniversaryViews), of n,
// for a table along kind whose first row is first: the row of the
// anniversary its list's first value applies from (policy month from, 0
// for a list from policy year 1: AtMonth's row), clamped to the views.
func anniversaryView(kind uint8, first, n int, p Policy, from int) int {
	shift, off := axisIndex(kind, first, p) // month k reads row (k + shift)/12 + off
	return min(max((from+shift)/12+off+maxPolicyYears, 0), n-1)
}

// ListRun is a sequence of a list's values a policy steps along in time,
// in order (ListRuns): a list by policy year; or a line of a table by two
// indexes read month by month, along one of its axes (Along names it), as
// every index advances with the policy's time.
type ListRun struct {
	Values []float64
	Along  string // "" for a list by policy year; else the axis, in words
}

// ListRuns are the runs of every value the file gives (Values): each rule's
// list, or for a table by two indexes read month by month (a grid) each
// row along its second axis and each column along its first, rather than
// the grid's cells in file order. A check of how a list moves over time
// (a cumulative rate) runs over these.
func ListRuns(v Varying[[]float64]) []ListRun {
	var out []ListRun
	for _, r := range v.rules {
		if !r.hasValue() {
			continue
		}
		g := r.grid
		if g == nil || g.anniversary || g.cols == 0 {
			out = append(out, ListRun{Values: r.value})
			continue
		}
		n := len(r.value) / g.cols
		for i := range n {
			out = append(out, ListRun{Values: r.value[i*g.cols : (i+1)*g.cols], Along: kindWords[g.kinds[1]]})
		}
		for j := range g.cols {
			col := make([]float64, n)
			for i := range n {
				col[i] = r.value[i*g.cols+j]
			}
			out = append(out, ListRun{Values: col, Along: kindWords[g.kinds[0]]})
		}
	}
	return out
}

// kindWords name an axis' kind.
var kindWords = map[uint8]string{byPolicyYear: "policy year", byAttainedAge: "attained age", byCalendarYear: "calendar year", byProjectionYear: "projection year"}

// anniversaryLister is a value type built from a list by policy year
// (declared_rate_by_policy_year's YearRates) that takes a policy's list
// read at the anniversary from a table by two indexes (For).
type anniversaryLister interface{ setAnniversaryList([]float64) }

func (f *yearRatesFile) setAnniversaryList(xs []float64) { f.byYear = xs }
func (f *artFile) setAnniversaryList(xs []float64)       { f.Rates, f.policyYear = xs, true }
func (f *ARTScale) setAnniversaryList(xs []float64)      { f.Rates, f.policyYear = xs, true }
func (f *AgeRates) setAnniversaryList(xs []float64)      { f.Rates, f.std = xs, annualAgeRates }
func (r *YearRates) setAnniversaryList(xs []float64)     { r.ByPolicyYear = xs }

// setAnniversaryList sets *out, a list by policy year or a value type built
// from one, to a policy's list xs; false for any other type (nothing set).
// With xs nil it only reports whether the type takes one.
func setAnniversaryList[T any](out *T, xs []float64) bool {
	switch o := any(out).(type) {
	case *[]float64:
		if xs != nil {
			*o = xs
		}
	case anniversaryLister:
		if xs != nil {
			o.setAnniversaryList(xs)
		}
	default:
		return false
	}
	return true
}

// anniversaryList is a policy's list by policy year from a table by two
// indexes read at the anniversary: element y − 1 the row AtMonth gives
// policy year y's anniversary month. For a list whose first value applies
// from policy month from (ForFrom), element i is read at policy month
// from + 12i, but along a policy_year axis at the list's own position
// i + 1, as a table by policy year alone reads.
func (g *gridIndex) anniversaryList(p Policy, from int) []float64 {
	ix := g.listIndex(p)
	if g.kinds[0] == byPolicyYear && !g.absoluteYear {
		ix.off -= int32(from / 12)
	}
	if g.kinds[1] == byPolicyYear && !g.absoluteYear {
		ix.off2 -= int32(from / 12)
	}
	out := make([]float64, maxPolicyYears)
	for y := range out {
		out[y] = RepeatingVector(g.rows).AtMonth(ix, from+12*y)
	}
	return out
}

// BlockKeys are the liability assumptions file's keys whose value is a block
// of parts or a list of items (an improvement's {scale, type, base_year}, a
// crediting, the riders), by dotted key, read from the loader's own types: one
// table file can never stand for the whole value.
func BlockKeys() map[string]bool {
	out := map[string]bool{}
	var walk func(t reflect.Type, prefix string)
	walk = func(t reflect.Type, prefix string) {
		for i := range t.NumField() {
			sf := t.Field(i)
			name, opts, _ := strings.Cut(sf.Tag.Get("yaml"), ",")
			if !sf.IsExported() || name == "-" {
				continue
			}
			ft := bare(sf.Type)
			if strings.Contains(opts, "inline") {
				walk(ft, prefix)
				continue
			}
			if name == "" {
				continue
			}
			varying := strings.HasPrefix(ft.Name(), "Varying[")
			if varying {
				rules, _ := ft.FieldByName("rules")
				value, _ := rules.Type.Elem().FieldByName("value")
				ft = bare(value.Type)
			}
			switch ft.Kind() {
			case reflect.Struct:
				out[prefix+name] = true
				if !varying {
					walk(ft, prefix+name+".")
				}
			case reflect.Slice:
				switch bare(ft.Elem()).Kind() {
				case reflect.Struct, reflect.Slice, reflect.Array, reflect.Map:
					out[prefix+name] = true
				}
			case reflect.Map:
				out[prefix+name] = true
			}
		}
	}
	walk(reflect.TypeFor[liabilityFile](), "")
	return out
}

// bare is a type under its pointers.
func bare(t reflect.Type) reflect.Type {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	return t
}
