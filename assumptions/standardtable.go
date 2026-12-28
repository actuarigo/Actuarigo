package assumptions

// Standard tables (TB5). The tables that once had fixed layouts of their
// own (premium rates per 1,000, the dividend and PUA dividend scales, the
// interest adjustment's reserve and net premium tables, a GLWB's
// withdrawal table, the mortality improvement scale, surrender charges and
// minimum premiums per 1,000, the corridor, bonus cash values and the PUA
// purchase and cash value rates) are read by the generic table reader
// (ratetable.go's tableCombos) in the one standard form: long format, the
// index columns the input declares (the indexes tag on its loader field),
// key columns (any in-force field, as any rate table's), and one value
// column, rate:
//
//	sex,issue_age,policy_year,rate
//	male,35,1,12.5
//	male,35,2,11.0
//	...
//
// Each combination of the key columns' values is a grid along the
// indexes, dense from the first row's index value to the last's, a gap
// stepping from the row before (TB D8; tableindex.go's gridOf and
// cellAt); an index the file has no column for reads the same row at
// every value. Past the rows each index follows the rule its field
// declares (the outside tag): hold (the first row before, the last past,
// the default), stop (a policy outside the rows stops the run with the
// input's own error), or zero (0 outside the rows: a surrender charge
// after its last year). The input keeps its own type (a
// SurrenderChargeTable, a DividendScale, ...) built from the grid, so the
// engine reads it as before; a policy reads the first combination whose
// key cells match it, and one matching none runs at the input's blank
// meaning and is counted (TB D10, TableMisses).
//
// A file in the input's old layout (a column per policy year, duration or
// sex, an age column, no rate column) is refused with a plain message
// naming the file and the columns it should have.

import (
	"errors"
	"fmt"
	"io"
	"math"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// The rules past an index's rows (an outside tag's values).
const (
	outsideHold uint8 = iota
	outsideStop
	outsideZero
)

// outsideTag is the struct tag an input declares its rules past each
// index's rows in: index:rule pairs, separated by commas
// (outside:"issue_age:stop,policy_year:zero"); an index not named holds.
const outsideTag = "outside"

// outsideRules are the outside tag's rule words.
var outsideRules = map[string]uint8{"hold": outsideHold, "stop": outsideStop, "zero": outsideZero}

// FieldOutside are the rules past each index's rows a loader field
// declares (its outside tag), by index; nil for none (every index holds).
func FieldOutside(sf reflect.StructField) map[string]string {
	tag, ok := sf.Tag.Lookup(outsideTag)
	if !ok {
		return nil
	}
	out := map[string]string{}
	for _, part := range strings.Split(tag, ",") {
		ix, rule, _ := strings.Cut(strings.TrimSpace(part), ":")
		if ix != "" {
			out[strings.TrimSpace(ix)] = strings.TrimSpace(rule)
		}
	}
	return out
}

// stdSpec is how an input reads its standard table: what the table is in
// words (the start of its messages), the indexes its field declares, in
// order, and the rule past each, the bounds of its values, and how its key
// columns and indexes are limited.
type stdSpec struct {
	what    string
	units   string
	indexes []string
	outside map[string]uint8
	// lo and hi bound the values (hi may be +Inf); positive asks above 0.
	lo, hi   float64
	positive bool
	// decrement permits exact key blocks, including blank smoker or class.
	decrement float64
	// bounds say the bounds in words for the error ("from 0 to 1000").
	bounds string
	// sexOnly: the table's only key column may be sex (the improvement
	// scale, which the valuation basis reads by sex alone).
	sexOnly bool
	// oneIndex: the table steps along exactly one of its indexes (bonus
	// cash values: by years to maturity or by attained age).
	oneIndex      bool
	policyIndexes bool // the input reads any policy index in addition to its own
	// flat is the indexes' ranges of a flat rate in place of the file
	// (FlatRate), by index; a flat rate is refused when nil.
	flat map[string][2]int
	// field is the loader field declaring the indexes (stdSpecOf).
	field reflect.StructField
}

// stdSpecOf is spec with the indexes and rules past them the field at
// path (yaml names, through nested structs) of the struct type t declares.
// A field with no indexes tag panics: the declaration is the one source.
func stdSpecOf(t reflect.Type, path string, spec stdSpec, only ...string) *stdSpec {
	sf, ok := yamlField(t, path)
	if !ok {
		panic(fmt.Sprintf("standard table: %s has no field %s", t, path))
	}
	ix := parseIndexes(sf.Tag.Get(indexesTag))
	if len(ix) == 0 {
		panic(fmt.Sprintf("standard table: %s.%s declares no indexes", t, path))
	}
	if len(only) > 0 { // one form of an input whose field declares more (the PUA scale)
		ix = slices.DeleteFunc(ix, func(k string) bool { return !slices.Contains(only, k) })
	}
	spec.indexes, spec.field = ix, sf
	spec.policyIndexes = sf.Tag.Get("index_scope") == "policy"
	spec.outside = map[string]uint8{}
	for k, r := range FieldOutside(sf) {
		rule, ok := outsideRules[r]
		if !ok || !slices.Contains(parseIndexes(sf.Tag.Get(indexesTag)), k) {
			panic(fmt.Sprintf("standard table: %s.%s: outside %s:%s", t, path, k, r))
		}
		spec.outside[k] = rule
	}
	return &spec
}

// yamlField is the field at path (yaml names separated by dots) of the
// struct type t, through pointers and nested structs.
func yamlField(t reflect.Type, path string) (reflect.StructField, bool) {
	name, rest, more := strings.Cut(path, ".")
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct {
		return reflect.StructField{}, false
	}
	for i := range t.NumField() {
		sf := t.Field(i)
		if n, _, _ := strings.Cut(sf.Tag.Get("yaml"), ","); n == name {
			if !more {
				return sf, true
			}
			return yamlField(sf.Type, rest)
		}
	}
	return reflect.StructField{}, false
}

// oldLayout is the hint naming the standard form's columns for an input
// declaring indexes ix: "issue_age, policy_year and rate".
func oldLayout(ix []string, oneIndex bool) string {
	if oneIndex {
		return strings.Join(ix, " or ") + ", and rate"
	}
	return strings.Join(ix, ", ") + " and rate"
}

// stdAxis is an index of a standard table's grid: its kind, its first
// value and how many values it holds (0 when the file has no column for
// it: every value reads the one row), and the rule past its rows.
type stdAxis struct {
	kind  string
	first int
	n     int
	rule  uint8
}

// pos is where value v falls on the axis: its row, or in false when v is
// outside the rows (the row then the nearest, for hold).
func (a stdAxis) pos(v int) (i int, in bool) {
	if a.n == 0 {
		return 0, true
	}
	i = v - a.first
	switch {
	case i < 0:
		return 0, false
	case i >= a.n:
		return a.n - 1, false
	}
	return i, true
}

// last is the axis' last value (its first for a missing column).
func (a stdAxis) last() int { return a.first + max(a.n, 1) - 1 }

// stdGrid is one combination of a standard table: its values on a grid
// along the input's indexes (row-major, first index by second), dense from
// each index's first row to its last.
type stdGrid struct {
	alternative    bool   // the file uses a non-native index or pairing
	name           string // the table's file, as loaded
	ax             [2]stdAxis
	cells          []float64
	continueByAge  bool
	pastRowHold    bool
	pastColumnHold bool
	// keyedBy is a table's combinations, on the grid standing for them
	// when the input's own type is the grid itself (a GLWB's withdrawal
	// table); nil otherwise.
	keyedBy *stdKeyed[*stdGrid]
}

// cols is the second index' length (1 for none).
func (g *stdGrid) cols() int { return max(g.ax[1].n, 1) }

// at is the value at index values x (the first index) and y (the second,
// ignored for a table by one index); out is the index (0 or 1) whose
// rule stops the policy outside its rows, -1 for none. Past a zero rule's
// rows the value is 0; past a hold rule's, the nearest row's.
func (g *stdGrid) at(x, y int) (v float64, out int) {
	if g.continueByAge && y > g.ax[1].last() {
		row := continuedIssueAge(x, y, g.ax[1].last()) - g.ax[0].first
		n := g.cols()
		return g.cells[clamp(row, g.ax[0].n)*n+n-1], -1
	}
	i, in := g.ax[0].pos(x)
	if !in && !(g.pastRowHold && x > g.ax[0].last()) {
		switch g.ax[0].rule {
		case outsideStop:
			return 0, 0
		case outsideZero:
			return 0, -1
		}
	}
	j, in2 := g.ax[1].pos(y)
	if !in2 && !(g.pastColumnHold && y > g.ax[1].last()) {
		switch g.ax[1].rule {
		case outsideStop:
			return 0, 1
		case outsideZero:
			return 0, -1
		}
	}
	return g.cells[i*g.cols()+j], -1
}

// row is the values along the second index at the first index' value x
// (dense from the second index' first row), and whether x is inside the
// rows or held (false only past a stop or zero rule's rows).
func (g *stdGrid) row(x int) ([]float64, bool) {
	i, in := g.ax[0].pos(x)
	if !in && !(g.pastRowHold && x > g.ax[0].last()) && g.ax[0].rule != outsideHold {
		return nil, false
	}
	c := g.cols()
	return g.cells[i*c : (i+1)*c : (i+1)*c], true
}

// span says an index' rows in words: "35 to 60".
func (a stdAxis) span() string {
	return fmt.Sprintf("%d to %d", a.first, a.last())
}

// outsideErr is the error for a value v of the index k outside the rows
// of a table of what: "dividend scale x.csv has no issue_age 80 (it has 35
// to 70)".
func (g *stdGrid) outsideErr(what string, k, v int) error {
	return fmt.Errorf("%s %s has no %s %d (it has %s)", what, g.name, strings.ReplaceAll(g.ax[k].kind, "_", " "), v, g.ax[k].span())
}

// buildStd builds a standard table's combination: its grid (c.std) along
// the input's indexes, from its rows along the file's axes.
func (t *rateTable) buildStd(c *tableCombo, axes []tableAxis) error {
	spec := t.std
	g := &stdGrid{name: t.file, pastRowHold: t.pastRow == PastColumnHold, pastColumnHold: t.pastColumn == PastColumnHold}
	at := t.label()
	if combo := t.comboText(c.cells); combo != "" {
		at += " (" + combo + ")"
	}
	if spec.oneIndex && !spec.policyIndexes && len(axes) != 1 {
		return fmt.Errorf("%s: give one index column, %s", t.label(), strings.Join(spec.indexes, " or "))
	}
	if len(axes) == 0 { // one value per combination: every index value reads it
		if len(c.rates) > 1 {
			return fmt.Errorf("%s: given twice (lines %d and %d)", at, c.lines[0], c.lines[1])
		}
		for k, ix := range spec.indexes {
			if k < 2 {
				g.ax[k] = stdAxis{kind: ix, rule: spec.outside[ix]}
			}
		}
		g.cells = []float64{c.rates[0]}
		c.std = g
		return nil
	}
	ag, err := t.gridOf(c, axes)
	if err != nil {
		return err
	}
	indexes := spec.indexes
	native := len(axes) <= len(indexes) && (!spec.oneIndex || len(axes) == 1)
	for _, a := range axes {
		native = native && slices.Contains(indexes, a.kind)
	}
	if !native {
		g.alternative = true
		indexes = make([]string, len(axes))
		for k, a := range axes {
			indexes[k] = a.kind
		}
	}
	// file[k] is the file's axis of the input's k'th index (-1 for none).
	file := [2]int{-1, -1}
	interp := -1
	for k, ix := range indexes {
		if spec.oneIndex && native {
			k = 0
		}
		if k > 1 {
			break
		}
		for j, a := range axes {
			if a.kind != ix {
				continue
			}
			file[k] = j
			vals := ag.vals[j]
			first := vals[0]
			if ix == IndexPolicyYear { // a list by policy year starts at policy year 1: before the first row, the first (D8)
				first = 1
			}
			g.ax[k] = stdAxis{kind: ix, first: first, n: vals[len(vals)-1] - first + 1, rule: spec.outside[ix]}
			// Attained age when the table has it, else issue age (TB1a: a
			// 2-D table interpolates along attained age only).
			if ix == IndexAttainedAge || (ix == IndexIssueAge && (interp < 0 || axes[interp].kind != IndexAttainedAge)) {
				interp = j
			}
		}
		if file[k] < 0 && !spec.oneIndex {
			g.ax[k] = stdAxis{kind: ix, rule: spec.outside[ix]}
		}
	}
	n0, n1 := max(g.ax[0].n, 1), g.cols()
	if n0 > yamlx.MaxRateTableRows/n1 {
		return yamlx.OverLimit("table cells", n0*n1, yamlx.MaxRateTableRows, "use a smaller index range")
	}
	g.cells = make([]float64, n0*n1)
	for i := range n0 {
		for j := range n1 {
			var p [2]int
			if file[0] >= 0 {
				p[file[0]] = g.ax[0].first + i
			}
			if file[1] >= 0 {
				p[file[1]] = g.ax[1].first + j
			}
			g.cells[i*n1+j] = ag.cellAt(p, interp, t.between == betweenInterpolate)
		}
	}
	g.continueByAge = t.pastColumn == PastColumnContinueByAge && g.ax[0].kind == IndexIssueAge && g.ax[1].kind == IndexPolicyYear
	g.alternative = g.alternative || g.continueByAge
	c.std = g
	return nil
}

// bindAnnual positions the generic grid at each policy anniversary. The
// offsets are resolved once, including issue age and any product-specific axis.
func (g *stdGrid) bindAnnual(p Policy, maturityAge int) stdAnnual {
	row := func(a stdAxis) stdAnnualAxis {
		switch a.kind {
		case IndexIssueAge:
			return stdAnnualAxis{first: p.IssueAge}
		case IndexYearsWaited:
			return stdAnnualAxis{step: 1}
		case IndexYearsToMaturity:
			return stdAnnualAxis{first: maturityAge - p.IssueAge, step: -1}
		default:
			_, off := axisIndex(axisKinds[a.kind], 0, p)
			return stdAnnualAxis{first: off, step: 1}
		}
	}
	return stdAnnual{grid: g, row: row(g.ax[0]), column: row(g.ax[1])}
}

type stdAnnualAxis struct{ first, step int }

func (a stdAnnualAxis) at(year int) int { return a.first + (year-1)*a.step }

type stdAnnual struct {
	grid        *stdGrid
	row, column stdAnnualAxis
}

func (a stdAnnual) at(year int) (float64, int) {
	return a.grid.at(a.row.at(year), a.column.at(year))
}

func (a stdAnnual) rate(what string, year int) (float64, error) {
	x, y := a.row.at(year), a.column.at(year)
	v, outside := a.grid.at(x, y)
	if outside >= 0 {
		return 0, a.grid.outsideErr(what, outside, [2]int{x, y}[outside])
	}
	return v, nil
}

// stdTable is a standard table as read: its rate table (the key columns,
// for the matching and the misses) and its combinations' conditions and
// grids, in rule order.
type stdTable struct {
	tab   *rateTable
	whens []match
	grids []*stdGrid
}

// readStandard reads the standard table at path (or a flat rate in its
// place: FlatRate) for an input read by spec.
func readStandard(path string, spec *stdSpec) (*stdTable, error) {
	path, between, past, row := tableRefParts(path)
	label := spec.what + " " + path
	if rate, ok := FlatRate(path); ok {
		if spec.flat == nil {
			return nil, yamlx.TableOnly(label, spec.what, rate)
		}
		if between == betweenInterpolate || past == PastColumnContinueByAge {
			return nil, fmt.Errorf("%s: a flat rate has no rows for the selected table rule", label)
		}
		if err := spec.check(label, "", rate); err != nil {
			return nil, err
		}
		g := &stdGrid{name: path}
		n := 1
		for k, ix := range spec.indexes {
			g.ax[k] = stdAxis{kind: ix, rule: spec.outside[ix]}
			if r, ok := spec.flat[ix]; ok {
				g.ax[k].first, g.ax[k].n = r[0], r[1]-r[0]+1
				n *= g.ax[k].n
			}
		}
		g.cells = make([]float64, n)
		for i := range g.cells {
			g.cells[i] = rate
		}
		return &stdTable{tab: &rateTable{key: spec.what, file: path, std: spec}, whens: []match{matchAll}, grids: []*stdGrid{g}}, nil
	}
	r, err := openTable(path)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	return parseStandardBetween(path, r, spec, between, past, row)
}

// parseStandard is readStandard on a reader, the table named name.
func parseStandard(path string, r io.Reader, spec *stdSpec) (*stdTable, error) {
	return parseStandardBetween(path, r, spec, "", "", "")
}

// parseStandardBetween is parseStandard read with between (step or
// interpolate).
func parseStandardBetween(path string, r io.Reader, spec *stdSpec, between, past, row string) (*stdTable, error) {
	label := spec.what + " " + path
	indexes := spec.indexes
	if spec.policyIndexes {
		indexes = withPolicyIndexes(slices.Clone(indexes))
	}
	tab := &rateTable{key: spec.what, file: path, unbounded: true, indexes: indexes, std: spec, between: between, pastColumn: past, pastRow: row, units: spec.units}
	recs, lines, err := tab.readRows(r)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", label, err)
	}
	if len(recs) > 0 && isOldLayout(recs[0]) {
		return nil, fmt.Errorf("%s uses the old layout: give its rows as %s columns (any key columns, such as sex, first)", label, oldLayout(spec.indexes, spec.oneIndex))
	}
	combos, err := tableCombos(tab, nil, recs, lines)
	if err != nil {
		return nil, err
	}
	var errs []error
	if spec.sexOnly {
		for _, c := range tab.cols {
			if c.name != "sex" {
				errs = append(errs, fmt.Errorf("%s: column %s: this table varies by sex only (vary the input itself by other fields)", label, c.header))
			}
		}
	}
	out := &stdTable{tab: tab}
	for _, c := range combos {
		for i, x := range c.rates {
			if err := spec.check(label, fmt.Sprintf(" line %d", c.lines[i]), x); err != nil {
				errs = append(errs, err)
			}
		}
		out.whens = append(out.whens, tab.match(c))
		out.grids = append(out.grids, c.std)
	}
	if len(errs) > 0 {
		return nil, errors.Join(capErrors(errs)...)
	}
	return out, nil
}

// check checks a value of the table: within its bounds.
func (s *stdSpec) check(label, line string, x float64) error {
	if x < s.lo || x > s.hi || s.positive && x <= 0 {
		bounds := s.bounds
		if bounds == "" {
			bounds = fmt.Sprintf("from %v to %v", s.lo, s.hi)
			if math.IsInf(s.hi, 1) {
				bounds = fmt.Sprintf("at least %v", s.lo)
			}
			if s.positive {
				bounds = "above 0, " + bounds
			}
		}
		return fmt.Errorf("%s%s: rate %s is outside the table's bounds (%s)", label, line, strconv.FormatFloat(x, 'g', -1, 64), bounds)
	}
	return nil
}

// isOldLayout reports whether a table's header is in a fixed layout of
// before TB5: no rate column, or a column named by a number (a policy year,
// a duration or a calendar year), or a column per sex.
func isOldLayout(header []string) bool {
	hasRate := false
	for _, h := range header {
		c := headerCell(h)
		if c == "rate" {
			hasRate = true
		}
		if _, err := strconv.Atoi(c); err == nil && c != "" {
			return true
		}
	}
	return !hasRate
}

// stdKeyed is a standard table with key columns, as an input's own type T
// reads it: each combination's T, in rule order. A policy reads the first
// whose conditions match it; one matching none reads blank, the input's
// blank meaning (TB D10), and is counted (TableMisses).
type stdKeyed[T any] struct {
	tab   *rateTable
	whens []match
	vals  []T
	blank T
}

// of is the T a policy reads.
func (k *stdKeyed[T]) of(p Policy) T {
	for i, w := range k.whens {
		if w.matches(p) {
			return k.vals[i]
		}
	}
	return k.blank
}

// all are the combinations' T, in rule order.
func (k *stdKeyed[T]) all() []T { return k.vals }

func (k *stdKeyed[T]) rateTable() *rateTable { return k.tab }

func (k *stdKeyed[T]) matchesAny(p Policy) bool {
	return slices.ContainsFunc(k.whens, func(w match) bool { return w.matches(p) })
}

// uses are the in-force attributes the key columns name (the run's check
// against the layout), and builtins the built-in characteristics.
func (k *stdKeyed[T]) uses() []AttributeUse { return k.tab.uses() }

func (k *stdKeyed[T]) builtins() []AttributeUse {
	var out []AttributeUse
	for _, c := range k.tab.cols {
		if slices.Contains(builtinRuleKeys, c.name) {
			out = append(out, AttributeUse{Key: k.tab.key, Attribute: fieldOfRuleKey(c.name)})
		}
	}
	return out
}

// stdTabled is a standard table with key columns, as the attribute walk
// sees it (AttributeUsesOf, TableMisses).
type stdTabled interface {
	tabled
	uses() []AttributeUse
	builtins() []AttributeUse
}

// stdHolder is a value of an input's own type read from a standard table:
// its tables with key columns (none for a table without).
type stdHolder interface{ standardTables() []stdTabled }

// standardOf builds an input's value from a standard table: each
// combination's T by build; a table with no key columns is its one
// combination's T, any other the T head makes for its combinations
// (stdKeyed), a policy matching none reading blank.
func standardOf[T any](st *stdTable, build func(*stdGrid) (T, error), blank T, head func(*stdKeyed[T]) T) (T, error) {
	vals := make([]T, len(st.grids))
	for i, g := range st.grids {
		v, err := build(g)
		if err != nil {
			var zero T
			return zero, err
		}
		vals[i] = v
	}
	if len(st.tab.cols) == 0 {
		return vals[0], nil
	}
	return head(&stdKeyed[T]{tab: st.tab, whens: st.whens, vals: vals, blank: blank}), nil
}

// keyedTables is a stdKeyed as a list for standardTables (none when nil).
func keyedTables[T any](k *stdKeyed[T]) []stdTabled {
	if k == nil {
		return nil
	}
	return []stdTabled{k}
}

// standardTablesIn are the standard tables with key columns held by x (a
// Varying's value: an input's own type, or a struct holding one in an
// exported field).
func standardTablesIn(x any) []stdTabled {
	var out []stdTabled
	h := reflect.TypeFor[stdHolder]()
	var walk func(v reflect.Value, depth int)
	walk = func(v reflect.Value, depth int) {
		if !v.IsValid() || depth > 4 {
			return
		}
		if v.CanInterface() && v.Type().Implements(h) {
			if v.Kind() == reflect.Pointer && v.IsNil() {
				return
			}
			out = append(out, v.Interface().(stdHolder).standardTables()...)
			return
		}
		switch v.Kind() {
		case reflect.Pointer:
			if !v.IsNil() {
				walk(v.Elem(), depth+1)
			}
		case reflect.Struct:
			if v.CanAddr() && reflect.PointerTo(v.Type()).Implements(h) {
				out = append(out, v.Addr().Interface().(stdHolder).standardTables()...)
				return
			}
			for i := range v.NumField() {
				if v.Type().Field(i).IsExported() {
					walk(v.Field(i), depth+1)
				}
			}
		}
	}
	walk(reflect.ValueOf(x), 0)
	return out
}

// StandardInput is an input read from a standard table, as the GUI's
// table page sees it (StandardInputOf): its name in words, the indexes its
// field declares (in order) and the rule past each (hold, stop or zero;
// an index not named holds), and how its table is limited.
type StandardInput struct {
	ID      string
	Label   string
	Units   string
	Indexes []string
	Outside map[string]string
	// SexOnly: the table's one key column may be sex (the improvement
	// scale); OneIndex: it steps along exactly one of its indexes (bonus
	// cash values).
	SexOnly, OneIndex bool
	// FlatRate: a number may stand in for the file (every form of the
	// input reads one, stdSpec.flat); else only a table file loads, in
	// place of the file or as any varies-by rule's value.
	FlatRate bool
}

// standardInput is a standard table input: the keys naming it (dotted, as
// the GUI names them) and the specs reading it (one per form).
type standardInput struct {
	id, label string
	keys      *regexp.Regexp
	specs     []*stdSpec
}

// standardInputs are every input read from a standard table, by the keys
// naming them, matched in order (TestStandardInputsListed checks every
// spec is listed).
var standardInputs = []standardInput{
	{"premium_rates", "Premium rates per 1,000", regexp.MustCompile(`(^|\.)premium\.rate_table$`), []*stdSpec{premiumRateSpec}},
	{"dividend_scale", "Dividend scale", regexp.MustCompile(`^dividends\.scale\.table$`), []*stdSpec{scaleSpec}},
	{"pua_scale", "PUA dividend scale", regexp.MustCompile(`^dividends\.pua_scale\.table$`), []*stdSpec{puaScaleSpec, puaScaleAgeSpec}},
	{"reserve_table", "Interest adjustment reserve table", regexp.MustCompile(`interest_adjustment\.base\.table$`), []*stdSpec{reserveTableSpec}},
	{"net_premium_table", "Interest adjustment net premium table", regexp.MustCompile(`interest_adjustment\.base\.net_premium\.table$`), []*stdSpec{netPremiumSpec}},
	{"glwb_withdrawal", "GLWB withdrawal by attained age and years waited", regexp.MustCompile(`glwb(\[\d*\])?\.withdrawal_pct_table$`), []*stdSpec{glwbWithdrawalSpec}},
	{"improvement_scale", "Mortality improvement scale", regexp.MustCompile(`improvement(\[\d*\])?\.scale$`), []*stdSpec{improvementSpec}},
	{"surrender_charges", "Surrender charges per 1,000", regexp.MustCompile(`surrender_charge_per_1000\.table$`), []*stdSpec{scSpec}},
	{"corridor", "Corridor factors", regexp.MustCompile(`(^|\.)corridor(\.table)?$`), []*stdSpec{corridorSpec}},
	{"minimum_premiums", "Minimum premiums per 1,000", regexp.MustCompile(`minimum_premium_annual(\[\d*\])?\.table$`), []*stdSpec{minimumPremiumSpec}},
	{"bonus_cash_values", "Bonus cash values", regexp.MustCompile(`bonus\.cash_value_rate\.table$`), []*stdSpec{bonusCVSpec}},
	{"pua_rates", "Paid-up addition purchase and cash value rates", regexp.MustCompile(`(pua_purchase_rate|pua_cash_value_rate)\.table$`), []*stdSpec{puaRateSpec}},
}

// StandardInputOf is the standard table input key names (a dotted key, as
// the GUI names it), and whether it is one.
func StandardInputOf(key string) (StandardInput, bool) {
	for _, in := range standardInputs {
		if !in.keys.MatchString(key) {
			continue
		}
		sf := in.specs[0].field
		out := StandardInput{ID: in.id, Label: in.label, Units: in.specs[0].units, Indexes: parseIndexes(sf.Tag.Get(indexesTag)), Outside: FieldOutside(sf), FlatRate: true}
		for _, s := range in.specs {
			out.FlatRate = out.FlatRate && s.flat != nil
			out.SexOnly = out.SexOnly || s.sexOnly
			out.OneIndex = out.OneIndex || s.oneIndex && !s.policyIndexes
			if s.policyIndexes {
				out.Indexes = withPolicyIndexes(out.Indexes)
			}
		}
		return out, true
	}
	return StandardInput{}, false
}

// StandardIndexes are the indexes only a standard table steps along
// (issue age, years waited, years to maturity), beside TableIndexes.
func StandardIndexes() []string { return slices.Clone(standardIndexes) }

// LoadStandardTable reads the table at path (with between: step or
// interpolate) as the standard table input key names reads it (any of its
// forms), for the GUI's check: the table, whose records without a row are
// tallied as the run tallies them (RateTable.Misses), or why it does not
// load.
func LoadStandardTable(key, path, between string) (*RateTable, error) {
	between, err := checkBetween(key, between)
	if err != nil {
		return nil, err
	}
	for _, in := range standardInputs {
		if !in.keys.MatchString(key) {
			continue
		}
		file, _ := splitTableRef(path)
		path = encodeTableRef(file, between)
		var first error
		for _, s := range in.specs {
			st, err := readStandard(path, s)
			if err == nil {
				return &RateTable{v: &stdKeyed[*stdGrid]{tab: st.tab, whens: st.whens, vals: st.grids}}, nil
			}
			if first == nil {
				first = err
			}
		}
		return nil, first
	}
	return nil, fmt.Errorf("%s does not read a standard table", key)
}

// A standard table's key names its file, or, in the mapping form the rate
// table keys take, {file: x.csv, between: interpolate} (TB5): between rows
// the table then reads linearly along its attained or issue age (D8). The
// file name is the key's value as before; the mapping is carried through
// the loaders as the file name with the between after a NUL (a byte no
// file name holds), split again where the table is read (readStandard,
// TablePath). A plain file name reads stepping, as always.

// tableRefSep separates a table's file from its between in a key's value.
const tableRefSep = "\x00"

const (
	pastLastRowKey          = "past_last_row"
	pastLastColumnKey       = "past_last_column"
	PastColumnHold          = "hold"
	PastColumnContinueByAge = yamlx.PastColumnContinueByAge
)

func pastColumnRule(v any) (string, error) {
	if v == nil {
		return "", nil
	}
	return yamlx.Choice(pastLastColumnKey, betweenText(v), PastColumnHold, PastColumnContinueByAge)
}

func pastRowRule(v any) (string, error) {
	if v == nil {
		return "", nil
	}
	return yamlx.Choice(pastLastRowKey, betweenText(v), PastColumnHold)
}

func tableRefParts(s string) (file, between, pastColumn, pastRow string) {
	file, options := splitTableRef(s)
	between, ends, _ := strings.Cut(options, tableRefSep)
	pastColumn, pastRow, _ = strings.Cut(ends, tableRefSep)
	return file, between, pastColumn, pastRow
}

// encodeTableRef is a table key's value for file read with between ("" or
// step: the file alone).
func encodeTableRef(file, between string) string {
	if between == "" {
		return file
	}
	return file + tableRefSep + between
}

// splitTableRef is a table key's value as its file and between.
func splitTableRef(s string) (file, between string) {
	file, between, _ = strings.Cut(s, tableRefSep)
	return file, between
}

// tableRefOf reads a decoded {file, between} mapping as a table key's
// value; ok false for any other value.
func tableRefOf(raw any) (ref string, ok bool, err error) {
	m, isMap := raw.(map[string]any)
	if !isMap {
		return "", false, nil
	}
	f, has := m["file"]
	if !has {
		return "", false, nil
	}
	for k := range m {
		if k != "file" && k != "between" && k != pastLastColumnKey && k != pastLastRowKey {
			return "", true, fmt.Errorf("unknown key %q (a table takes file, between, %s and %s)", k, pastLastRowKey, pastLastColumnKey)
		}
	}
	file, isText := f.(string)
	if !isText || strings.TrimSpace(file) == "" {
		return "", true, errors.New("file: give the table's CSV file")
	}
	between, err := checkBetween("between", betweenText(m["between"]))
	if err != nil {
		return "", true, err
	}
	past, err := pastColumnRule(m[pastLastColumnKey])
	if err != nil {
		return "", true, err
	}
	row, err := pastRowRule(m[pastLastRowKey])
	if err != nil {
		return "", true, err
	}
	if past != "" || row != "" {
		between += tableRefSep + past
		if row != "" {
			between += tableRefSep + row
		}
	}
	return encodeTableRef(strings.TrimSpace(file), between), true, nil
}

// tableRef is a standard table key that names one table for every policy
// (a corridor, a GLWB's withdrawal table, an improvement scale, the
// interest adjustment's tables, a minimum premium table): its file, or
// {file, between}.
type TableRef string

// tableRef is the internal spelling for a table pick.
type tableRef = TableRef

// Filename gives the path without any per-rule override values.
func (r TableRef) Filename() string {
	file, _ := splitTableRef(string(r))
	return file
}

func (r *TableRef) UnmarshalYAML(unmarshal func(any) error) error {
	var raw any
	if err := unmarshal(&raw); err != nil {
		return err
	}
	ref, ok, err := tableRefOf(raw)
	if err != nil {
		return err
	}
	if !ok {
		var s string
		if err := unmarshal(&s); err != nil {
			return errors.New("give the table's CSV file, or {file, between, past_last_column}")
		}
		ref = s
	}
	*r = tableRef(ref)
	return nil
}

// tablePaths is a standard table key's files as the loaders read them: each
// rule's file (a {file, between} carried in it, splitTableRef); nil for a
// key left out. Only a key declared a table (its field's type: tableRef)
// takes the mapping; any other text key refuses it, as it always has.
func tablePaths(v *Varying[tableRef]) *Varying[string] {
	if v == nil {
		return nil
	}
	out, _ := mapVarying(*v, func(r tableRef) (string, error) { return string(r), nil })
	return &out
}
