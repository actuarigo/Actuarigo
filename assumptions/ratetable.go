package assumptions

// Rate tables (SPEC_E1c): lapse rates and partial withdrawal shares read
// from a CSV in long format, beside the vector key they replace:
//
//	lapse:
//	  rates_table: lapse_ul.csv
//	  # or, when a column's header is not the in-force name:
//	  rates_table: {file: lapse_ul.csv, columns: {SEG: issue_state}}
//
//	plan_code,SEG,policy_year,rate
//	UL1,east,1,0.06
//	UL1,east,2,0.05
//
// policy_year and rate are found by name; every other column is a key
// column, naming an in-force field (sex, issue_age, plan_code, uw_class,
// smoker, cohort) or attribute, or mapped to one under columns. A key column
// whose every cell is a number applies "and up": from its value to the next
// larger one. The table is built into the vector key's varies-by rule list
// (one rule per combination, larger number values first), so grouping,
// per-record resolution and compression work as they do for any rule list.
// A record that finds no row runs at the key's blank meaning (TB D10), and
// every such record is reported at the end, one note per table
// (TableMisses).

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"path"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// continuedIssueAge finds the row in the last policy-year column with the
// same attained age as the original row and policy year.
func continuedIssueAge(issueAge, policyYear, lastColumn int) int {
	return issueAge + (policyYear - lastColumn)
}

// rateTableFile is a rate table key: a file, or {file, columns}.
type rateTableFile struct {
	File string
	// Columns maps a table header to the in-force field or attribute it
	// names.
	Columns map[string]string
	// Between is how a table read over time reads between its rows: step
	// ("" or step) or interpolate (attained age only; tableindex.go).
	Between    string
	PastColumn string
	PastRow    string
}

// UnmarshalYAML reads the file name, or the mapping; a rule list is an
// error: the table is what varies.
func (t *rateTableFile) UnmarshalYAML(unmarshal func(any) error) error {
	var raw any
	if err := unmarshal(&raw); err != nil {
		return err
	}
	switch x := raw.(type) {
	case string:
		t.File = strings.TrimSpace(x)
	case []any:
		return errors.New("takes a file, or {file, columns}, and no varies-by rules of its own: the table is what varies")
	case map[string]any:
		for _, k := range slices.Sorted(maps.Keys(x)) {
			if k != "file" && k != "columns" && k != "between" && k != pastLastColumnKey && k != pastLastRowKey {
				return fmt.Errorf("unknown key %q (a rate table takes file, columns, between, past_last_row and past_last_column)", k)
			}
		}
		if b, ok := x["between"]; ok {
			var err error
			if t.Between, err = checkBetween("between", betweenText(b)); err != nil {
				return err
			}
		}
		if past, ok := x[pastLastColumnKey]; ok {
			var err error
			if t.PastColumn, err = pastColumnRule(past); err != nil {
				return err
			}
		}
		if past, ok := x[pastLastRowKey]; ok {
			var err error
			if t.PastRow, err = pastRowRule(past); err != nil {
				return err
			}
		}
		f, ok := x["file"].(string)
		if !ok {
			return errors.New("file: give the table's CSV file")
		}
		t.File = strings.TrimSpace(f)
		if c, ok := x["columns"]; ok && c != nil {
			m, ok := c.(map[string]any)
			if !ok {
				return errors.New("columns: give header: in-force name pairs, for example {SEG: issue_state}")
			}
			t.Columns = map[string]string{}
			for h, v := range m {
				s, ok := v.(string)
				if !ok {
					return fmt.Errorf("columns: %s: give an in-force field or attribute name", h)
				}
				t.Columns[strings.TrimSpace(h)] = strings.TrimSpace(s)
			}
		}
	case nil:
	default:
		return errors.New("give the table's CSV file, or {file, columns}")
	}
	if t.File == "" {
		return errors.New("give the table's CSV file")
	}
	return nil
}

// rateTable is what a rule list built from a table keeps of it, for the
// errors a record gives: the table key, its file as the YAML names it, and
// its key columns.
type rateTable struct {
	key, file string
	cols      []tableCol
	// ruleLines is the file line of each rule loadTable makes, in rule
	// order (a rule of several rows, its first), to name the row by.
	ruleLines []int
	// scalar: one number per combination, from a value column (a number
	// assumption's from_table); else rates by policy_year from a rate
	// column. unbounded: no [0, 1] check (every from_table; the lapse and
	// withdrawal rate tables keep it). text: a scalar table whose value
	// column holds text, as read (a text assumption's from_table, an
	// in-force field's text read from a table: TableRules).
	scalar, unbounded, text bool
	indexed                 bool // whether this file supplies policy index columns
	allowFlat               bool // an over-time pick may be flat by key block
	firstOnly               bool // a once-per-policy assumption can read the first cell of a grid
	firstValue              []TableFirstIndex
	// indexes are the indexes the input reads (nil: yearIndexes), and
	// between how it reads between rows (tableindex.go).
	indexes    []string
	between    string
	pastColumn string
	pastRow    string
	units      string // the input's expected units, when declared
	// monthly: the input reads a table by calendar or projection year
	// month by month (its field's read tag, readMonthly), through
	// ListIndexFor and AtMonth; else at each anniversary (TB1c).
	monthly bool
	// holdings: a table for a holding rule (HoldingRules; holdingtable.go):
	// its key columns are the holding keys and holdings attributes, matched
	// as text, and its rows may step along one holding index (index, its
	// values in each combination's at, interpolated between rows when
	// interp: between: interpolate), each rule's schedule in scheds, in
	// rule order.
	holdings bool
	index    string
	index2   string
	interp   bool
	scheds   []*IndexSchedule
	// textRows are a holdings table of text along an index: each
	// schedule's texts, its Values their positions (loadHoldingTable).
	textRows [][]string
	// valueColumn is the value column's header when a caller names it
	// (LoadHoldingTable); "" for the usual one (valueName).
	valueColumn string
	// ops are the operators applied to each value as it is read
	// (pendingTable.ops); nil for none.
	ops []yamlx.Op
	// blankScaled: a record with no row runs at the key's blank with ops
	// applied, set as the table loads (setBlank keeps it).
	blankScaled bool
	// std is a standard table's spec (TB5, standardtable.go): each
	// combination's rows kept as a dense grid along its indexes
	// (tableCombo.std), read by the input's own type; nil for any other.
	std *stdSpec
}

// tableCol is a key column: its header, the in-force field or attribute
// it names (by rule key: plan for plan_code), and whether it applies "and
// up".
type tableCol struct {
	header, name string
	number       bool
}

// valueName is the value column's header: the caller's, else value for a
// scalar table and rate for a list.
func (t *rateTable) valueName() string {
	switch {
	case t.valueColumn != "":
		return t.valueColumn
	case t.scalar:
		return "value"
	}
	return "rate"
}

// label is the table key and file, the start of its messages.
func (t *rateTable) label() string { return strings.TrimSpace(t.key + " " + t.file) }

// rateTableKey is a table key beside its vector key in the file, with the
// check its rates take.
type rateTableKey struct {
	vector **Varying[[]float64]
	table  *rateTableFile
	// vectorKey and tableKey are the dotted keys, for messages.
	vectorKey, tableKey string
	// indexes are what the table key's field declares (FieldIndexes), and
	// monthly whether it reads month by month (readsMonthly).
	indexes []string
	monthly bool
}

// newRateTableKey is a rate table key with what its field declares: the
// field named field of the struct s points to (its indexes, FieldIndexes,
// and readsMonthly).
func newRateTableKey(vector **Varying[[]float64], table *rateTableFile, vectorKey, tableKey string, s any, field string) rateTableKey {
	sf, _ := reflect.TypeOf(s).Elem().FieldByName(field)
	return rateTableKey{vector: vector, table: table, vectorKey: vectorKey, tableKey: tableKey, indexes: FieldIndexes(sf), monthly: readsMonthly(sf)}
}

// resolveRateTables reads each table a file gives into its vector key's
// rule list (giving both is an error). Run once, after decoding, before the
// blocks are built, so every loader reads the table as the vector it
// replaces. base is the assumptions file the table names are relative to.
func (f *liabilityFile) resolveRateTables(b *block, base string) {
	var keys []rateTableKey
	if l := f.Lapse; l != nil {
		keys = append(keys, newRateTableKey(&l.Rates, l.RatesTable, "lapse.rates_by_policy_year", "lapse.rates_table", l, "RatesTable"))
	}
	if a := f.AccountValue; a != nil && a.Contract != nil {
		c := &a.Contract.Terms
		keys = append(keys, newRateTableKey(&c.PartialWithdrawal, c.PartialWithdrawalTable, "account_value.contract.partial_withdrawal_by_policy_year", "account_value.contract.partial_withdrawal_table", c, "PartialWithdrawalTable"))
	}
	if a := f.FixedIndexedAnnuity; a != nil && a.Contract != nil {
		c := &a.Contract.Terms
		keys = append(keys, newRateTableKey(&c.PartialWithdrawal, c.PartialWithdrawalTable, fiaKey+".contract.partial_withdrawal_by_policy_year", fiaKey+".contract.partial_withdrawal_table", c, "PartialWithdrawalTable"))
	}
	if u := f.UniversalLife; u != nil {
		keys = append(keys, newRateTableKey(&u.PartialWithdrawal, u.PartialWithdrawalTable, "universal_life.partial_withdrawal_by_policy_year", "universal_life.partial_withdrawal_table", u, "PartialWithdrawalTable"))
	}
	if u := f.IndexedUniversalLife; u != nil {
		keys = append(keys, newRateTableKey(&u.UL.PartialWithdrawal, u.UL.PartialWithdrawalTable, iulKey+".partial_withdrawal_by_policy_year", iulKey+".partial_withdrawal_table", &u.UL, "PartialWithdrawalTable"))
	}
	for _, k := range keys {
		if k.table == nil {
			continue
		}
		if *k.vector != nil {
			b.addf("give %s or %s, not both", k.vectorKey, k.tableKey)
			continue
		}
		v, err := loadRateTableReading(base, k.table, k.tableKey, k.indexes, k.monthly)
		if err != nil {
			b.add(err)
			continue
		}
		*k.vector = &v
	}
}

// loadRateTable reads a rate table into a rule list (see the file comment).
func loadRateTable(base string, t *rateTableFile, key string) (Varying[[]float64], error) {
	return loadRateTableReading(base, t, key, nil, false)
}

// loadRateTableReading is loadRateTable for a key whose field declares the
// indexes it reads (nil: yearIndexes) and whether it reads them month by
// month.
func loadRateTableReading(base string, t *rateTableFile, key string, indexes []string, monthly bool) (Varying[[]float64], error) {
	tab := &rateTable{key: key, file: t.File, between: t.Between, pastColumn: t.PastColumn, pastRow: t.PastRow, units: yamlx.TableUnitRate, indexes: indexes, monthly: monthly}
	label := tab.label()
	r, err := openTableOf(base, t.File)
	if err != nil {
		return Varying[[]float64]{}, fmt.Errorf("%s: %w", key, err)
	}
	defer r.Close()
	recs, lines, err := tab.readRows(r)
	if err != nil {
		return Varying[[]float64]{}, fmt.Errorf("%s: %w", label, err)
	}
	return buildRateTable(tab, t.Columns, recs, lines)
}

// readTableRows reads a CSV's records and the line each starts on, up to
// the row limit. Lines before the header that start with # are a header
// comment (a shipped table's source), skipped.
func readTableRows(r io.Reader) (recs [][]string, lines []int, err error) {
	_, body, skipped, err := yamlx.TableMetadataReader(r)
	if err != nil {
		return nil, nil, err
	}
	return readTableBody(body, skipped)
}

func readTableBody(r io.Reader, skipped int) (recs [][]string, lines []int, err error) {
	cr := yamlx.NewCSVReader(r)
	cr.FieldsPerRecord = -1
	for {
		rec, err := cr.Read()
		if err == io.EOF {
			return recs, lines, nil
		}
		if err != nil {
			return nil, nil, err
		}
		if len(recs) == 0 && yamlx.CommentRecord(rec) {
			continue
		}
		if len(recs) > yamlx.MaxRateTableRows {
			return nil, nil, yamlx.OverLimit("rows", len(recs), yamlx.MaxRateTableRows, "split the table, or vary it by fewer columns")
		}
		line, _ := cr.FieldPos(0)
		recs, lines = append(recs, rec), append(lines, line+skipped)
	}
}

// tableCombo is one combination of key values: its cells (trimmed; a
// number key's as parsed), its rates by policy year, and the line of its
// first row.
type tableCombo struct {
	cells []string
	nums  []float64
	rates []float64
	texts []string // a text table's values (rateTable.text), in file order
	years []int    // the rows' policy years, in file order
	lines []int
	// irows are the rows of a table read along new indexes (anything but
	// policy_year alone, tableindex.go), and ages the list by policy year
	// they make for each issue age (buildAges); nil for any other table.
	irows []indexedRow
	ages  [][]float64
	// tkind and tfirst are a table by calendar or projection year's kind
	// and first year (rates its rows by year from it); 0 for any other.
	tkind  uint8
	tfirst int
	grid   *gridIndex // a table by two indexes but attained age × policy year; nil otherwise
	std    *stdGrid   // a standard table's grid (rateTable.std); nil otherwise
	// at are a holdings table's index values (rateTable.index), in file
	// order.
	at  []float64
	at2 []float64
}

// buildRateTable builds the rule list from the table's records.
func buildRateTable(tab *rateTable, columns map[string]string, recs [][]string, lines []int) (Varying[[]float64], error) {
	combos, err := tableCombos(tab, columns, recs, lines)
	if err != nil {
		return Varying[[]float64]{}, err
	}
	v := Varying[[]float64]{path: tab.key, table: tab}
	for _, c := range combos {
		v.rules = append(v.rules, c.listRule(tab))
	}
	return v, nil
}

// listRule is a list table combination's rule: its rates by policy year,
// or, read along new indexes, each issue age's view (rule.ages; the value
// is issue age 0's, which holds every row of a 1-D table).
func (c *tableCombo) listRule(tab *rateTable) rule[[]float64] {
	if c.ages != nil {
		if c.tkind == byIssueAge {
			return rule[[]float64]{when: tab.match(c), value: c.ages[0], ages: c.ages, tkind: c.tkind}
		}
		if c.tkind != byPolicyYear { // by calendar or projection year, read at the anniversary: the views by first row (TB1c); the value starts at the table's first
			return rule[[]float64]{when: tab.match(c), value: c.ages[maxPolicyYears], ages: c.ages, tkind: c.tkind, tfirst: c.tfirst}
		}
		return rule[[]float64]{when: tab.match(c), value: c.ages[0], ages: c.ages}
	}
	if c.tkind != byPolicyYear || c.grid != nil {
		return rule[[]float64]{when: tab.match(c), value: c.rates, tkind: c.tkind, tfirst: c.tfirst, grid: c.grid}
	}
	return rule[[]float64]{when: tab.match(c), value: c.rates}
}

// tableCombos reads the table's records into its combinations, checked
// and in rule order (each one's rates, or a text table's texts).
func tableCombos(tab *rateTable, columns map[string]string, recs [][]string, lines []int) ([]*tableCombo, error) {
	label := tab.label()
	if len(recs) < 2 {
		return nil, fmt.Errorf("%s: need a header and at least one row", label)
	}
	header := recs[0]
	year, rate := -1, -1
	var keyAt []int
	var errs []error
	mapped := map[string]bool{}
	// A list table's index columns (tableindex.go): policy_year alone
	// reads as it always has.
	var axes []tableAxis
	exactKeys := tab.std != nil && tab.std.decrement > 0
	hix, hix2 := -1, -1 // a holdings table's index columns (holdingtable.go)
	if !tab.scalar || tab.firstOnly {
		axes, errs = tab.indexColumns(header, columns)
		tab.indexed = len(axes) > 0
	} else if !tab.holdings && tab.between == betweenInterpolate {
		errs = append(errs, fmt.Errorf("%s: between applies to a table read over time (by attained age); this key takes one value per policy", label))
	}
	if legacyIndex(axes) && tab.std == nil && !tab.scalar && !slices.Contains(tab.indexes, IndexPostLevelYear) {
		year = axes[0].at
	}
	if tab.pastColumn == PastColumnContinueByAge {
		if len(axes) != 2 || !slices.ContainsFunc(axes, func(a tableAxis) bool { return a.kind == IndexIssueAge }) ||
			!slices.ContainsFunc(axes, func(a tableAxis) bool { return a.kind == IndexPolicyYear }) {
			errs = append(errs, fmt.Errorf("%s: Continue by attained age needs issue age and policy year", label))
		} else if axes[0].kind == IndexPolicyYear {
			// Continue shifts the first (issue-age) coordinate. The CSV
			// can list its columns in either order.
			axes[0], axes[1] = axes[1], axes[0]
		}
	}
	for i, h := range header {
		h = strings.TrimSpace(h)
		if slices.ContainsFunc(axes, func(a tableAxis) bool { return a.at == i }) {
			continue
		}
		switch l := strings.ToLower(h); {
		case l == tab.valueName() || tab.firstOnly && len(axes) > 0 && l == "rate" || (tab.allowFlat || exactKeys && len(axes) == 0) && l == "value":
			if rate >= 0 {
				errs = append(errs, fmt.Errorf("%s: more than one value column", label))
			}
			rate = i
			continue
		case tab.holdings && slices.Contains(holdingTableIndexes, l):
			switch {
			case l == tab.index || l == tab.index2:
				errs = append(errs, fmt.Errorf("%s: two columns name %s", label, l))
			case tab.index == "":
				tab.index, hix = l, i
			case tab.index2 == "":
				tab.index2, hix2 = l, i
			default:
				errs = append(errs, fmt.Errorf("%s: a holdings table steps along one or two indexes", label))
			}
			continue
		}
		name, ok, err := tableColumnName(h, columns, mapped)
		if tab.holdings {
			name, ok, err = holdingColumnName(h, columns, mapped)
		}
		switch {
		case err != nil:
			errs = append(errs, fmt.Errorf("%s: column %s: %w", label, h, err))
		case !ok && tab.holdings:
			errs = append(errs, fmt.Errorf("%s: column %s is not a holding key or a holdings attribute. Map it under columns, or declare the column in the holdings file format", label, h))
		case !ok:
			errs = append(errs, fmt.Errorf("%s: column %s is not a field of this product's in-force file. Map it under columns, or declare the column in the file format", label, h))
		default:
			if slices.ContainsFunc(tab.cols, func(c tableCol) bool { return c.name == name }) {
				errs = append(errs, fmt.Errorf("%s: two columns name %s", label, fieldOfRuleKey(name)))
			}
			tab.cols = append(tab.cols, tableCol{header: h, name: name})
			keyAt = append(keyAt, i)
		}
	}
	for _, h := range slices.Sorted(maps.Keys(columns)) {
		if !mapped[h] {
			errs = append(errs, fmt.Errorf("%s: columns maps %s, which the table has no column for", label, h))
		}
	}
	if rate < 0 {
		// A table the input cannot read: a save that names it is refused at
		// its field (yamlx.ValueError), as a value it cannot take is.
		errs = append(errs, yamlx.Worded(fmt.Sprintf("%s: no %s column", label, tab.valueName()),
			&yamlx.ValueError{Key: tab.key, Value: filepath.Base(tab.file), Rule: "has no " + tab.valueName() + " column"}))
	}
	if tab.holdings && tab.text && tab.index2 != "" {
		// A holdings field's text table (FieldRules) steps along one index
		// at most: its rows' positions are the schedule (loadHoldingTable).
		errs = append(errs, fmt.Errorf("%s: a table of text steps along one index: remove its %s column", label, strings.ReplaceAll(tab.index2, "_", " ")))
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	rows := recs[1:]
	// A key column is a number key when every cell is a number; the
	// built-in text characteristics are always text.
	for k, i := range keyAt {
		c := &tab.cols[k]
		if tab.holdings {
			continue // matched as text, as a holding rule matches (matchesHolding)
		}
		c.number = c.name == "issue_age" || !slices.Contains(textBuiltins, c.name)
		for _, row := range rows {
			if i >= len(row) {
				continue
			}
			if _, err := yamlx.ParseFinite(strings.TrimSpace(row[i])); err != nil && strings.TrimSpace(row[i]) != "" {
				c.number = false
			}
		}
		if c.name == "issue_age" && !c.number {
			errs = append(errs, fmt.Errorf("%s: column %s (issue_age) must hold whole numbers", label, c.header))
		}
	}
	var combos []*tableCombo
	index := map[string]*tableCombo{}
	for n, row := range rows {
		line := lines[n+1]
		at := fmt.Sprintf("%s line %d", label, line)
		if len(row) != len(header) {
			errs = append(errs, fmt.Errorf("%s: want %d cells, as the header, has %d", at, len(header), len(row)))
			continue
		}
		cells := make([]string, len(keyAt))
		nums := make([]float64, len(keyAt))
		bad := false
		for k, i := range keyAt {
			c := tab.cols[k]
			s := strings.TrimSpace(row[i])
			if s == "" && !(exactKeys && (c.name == "smoker" || c.name == "uw_class")) {
				errs = append(errs, fmt.Errorf("%s: column %s is blank (every key cell needs a value)", at, c.header))
				bad = true
				continue
			}
			if c.number {
				x, _ := yamlx.ParseFinite(s)
				if c.name == "issue_age" && (x < 0 || x != math.Trunc(x)) {
					errs = append(errs, fmt.Errorf("%s: column %s = %s is not a whole number of years", at, c.header, s))
					bad = true
				}
				nums[k], s = x, strconv.FormatFloat(x, 'g', -1, 64)
			} else if err := checkTextKey(c.name, s); err != nil && s != "" {
				errs = append(errs, fmt.Errorf("%s: column %s: %w", at, c.header, err))
				bad = true
			}
			cells[k] = s
		}
		if bad {
			continue
		}
		combo := tab.comboText(cells)
		at = fmt.Sprintf("%s line %d", label, line)
		if combo != "" {
			at += " (" + combo + ")"
		}
		y := 1 // an unindexed table supplies one value per combination
		var ix, ix2 float64
		var ir indexedRow
		switch {
		case tab.index != "": // a holdings table's index value
			var err error
			if ix, err = parseIndexCell(tab.index, row[hix]); err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", at, err))
				continue
			}
			if hix2 >= 0 {
				ix2, err = parseIndexCell(tab.index2, row[hix2])
				if err != nil {
					errs = append(errs, fmt.Errorf("%s: %w", at, err))
					continue
				}
			}
		case year >= 0:
			var err error
			if y, err = strconv.Atoi(strings.TrimSpace(row[year])); err != nil || y < 1 {
				errs = append(errs, fmt.Errorf("%s: policy_year %q is not a policy year (1, 2, …)", at, strings.TrimSpace(row[year])))
				continue
			}
		case len(axes) > 0: // read along new indexes
			for k, a := range axes {
				var err error
				if ir.at[k], err = indexValue(a, row[a.at]); err != nil {
					errs = append(errs, fmt.Errorf("%s: %w", at, err))
					bad = true
				}
				if exactKeys && a.kind == IndexPolicyYear && ir.at[k] > maxPolicyYears {
					errs = append(errs, fmt.Errorf("%s: %w", at, yamlx.OverLimit("policy year", ir.at[k], maxPolicyYears, "use a policy year within the projection's supported ages")))
					bad = true
				}

			}
			if bad {
				continue
			}
		}
		col := tab.valueName()
		var x float64
		var err error
		if !tab.text {
			x, err = yamlx.ParseFinite(strings.TrimSpace(row[rate]))
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %s %q is not a %s", at, col, strings.TrimSpace(row[rate]), yamlx.Number(err)))
			continue
		}
		if exactKeys && (x < 0 || x > tab.std.decrement) {
			errs = append(errs, fmt.Errorf("%s line %d col %d: bad rate %q", label, line, rate+1, row[rate]))
			continue
		}
		if !tab.unbounded && (x < 0 || x > 1) {
			errs = append(errs, fmt.Errorf("%s: rate %v is outside [0, 1]", at, x))
			continue
		}
		if len(tab.ops) > 0 { // a sensitivity's × or + over the table (SN1a)
			x = yamlx.ApplyOps(x, tab.ops)
		}
		id := strings.Join(cells, "\x00")
		c := index[id]
		if c == nil {
			c = &tableCombo{cells: cells, nums: nums}
			index[id] = c
			combos = append(combos, c)
		}
		c.years, c.lines = append(c.years, y), append(c.lines, line)
		if len(axes) > 0 && year < 0 {
			ir.value, ir.line = x, line
			c.irows = append(c.irows, ir)
		}
		if tab.index != "" {
			c.at = append(c.at, ix)
		}
		if tab.index2 != "" {
			c.at2 = append(c.at2, ix2)
		}
		if tab.text {
			c.texts = append(c.texts, strings.TrimSpace(row[rate]))
			if tab.holdings && tab.index != "" {
				// A text along an index: its row's position, which the index
				// schedule steps along (loadHoldingTable takes the text).
				c.rates = append(c.rates, float64(len(c.texts)-1))
			}
		} else {
			c.rates = append(c.rates, x)
		}
	}
	if len(errs) > 0 {
		return nil, errors.Join(capErrors(errs)...)
	}
	for _, c := range combos {
		var err error
		switch {
		case tab.std != nil:
			err = tab.buildStd(c, axes)
		case c.irows != nil && tab.scalar:
			err = tab.takeFirst(c, axes)
		case c.irows != nil:
			err = tab.buildAges(c, axes)
		case tab.index != "":
			err = c.sortIndex(tab)
		default:
			err = c.sortYears(tab)
		}
		if err != nil {
			errs = append(errs, err)
		}
	}
	errs = append(errs, tab.checkGrid(combos)...)
	errs = append(errs, tab.checkResidual(combos)...)
	if len(errs) > 0 {
		return nil, errors.Join(capErrors(errs)...)
	}
	tab.order(combos)
	return combos, nil
}

// checkResidual refuses a table holding one combination twice under two
// spellings of a characteristic the matcher reads as one (M and male,
// "standard plus" and standard_plus, S and smoker; class standard and
// residual standard, read as standard): the second could never match.
func (t *rateTable) checkResidual(combos []*tableCombo) []error {
	if t.holdings { // every key column matches as written
		return nil
	}
	class := -1
	var aliased []int // the columns read through a characteristic's spellings
	for k, c := range t.cols {
		switch c.name {
		case "uw_class":
			class = k
			aliased = append(aliased, k)
		case "sex", "smoker":
			aliased = append(aliased, k)
		}
	}
	if len(aliased) == 0 {
		return nil
	}
	seen := map[string]*tableCombo{}
	var errs []error
	for _, c := range combos {
		cells := slices.Clone(c.cells)
		for _, k := range aliased {
			cells[k] = canonicalTextKey(t.cols[k].name, cells[k])
		}
		id := strings.Join(cells, "\x00")
		f, ok := seen[id]
		if !ok {
			seen[id] = c
			continue
		}
		if class >= 0 && isResidualStandard(f.cells[class]) != isResidualStandard(c.cells[class]) {
			errs = append(errs, fmt.Errorf("%s lines %d and %d: %s and %s are the same combination: residual standard is read as standard, so the table holds the same class twice",
				t.label(), slices.Min(f.lines), slices.Min(c.lines), t.comboText(f.cells), t.comboText(c.cells)))
			continue
		}
		errs = append(errs, fmt.Errorf("%s lines %d and %d: %s and %s are the same combination spelled two ways, so the table holds it twice",
			t.label(), slices.Min(f.lines), slices.Min(c.lines), t.comboText(f.cells), t.comboText(c.cells)))
	}
	return errs
}

// canonicalTextKey is a built-in text key cell as the matcher reads it
// (checkTextKey): one spelling for each sex, class and smoker status. A
// blank cell (any value) stays blank.
func canonicalTextKey(name, s string) string {
	if s == "" {
		return s
	}
	switch name {
	case "sex":
		if x, err := ParseSex(s); err == nil {
			return x.String()
		}
	case "uw_class":
		if x, err := ParseUWClass(s); err == nil {
			return string(x)
		}
	case "smoker":
		if x, err := ParseSmokerStatus(s); err == nil {
			return string(x)
		}
	}
	return s
}

// capErrors keeps the first MaxDecodeErrors of a table's errors, then a
// count.
func capErrors(errs []error) []error {
	if len(errs) <= yamlx.MaxDecodeErrors {
		return errs
	}
	return append(errs[:yamlx.MaxDecodeErrors:yamlx.MaxDecodeErrors], fmt.Errorf("... and %d more", len(errs)-yamlx.MaxDecodeErrors))
}

// textBuiltins are the built-in characteristics a key column matches as
// text, by rule key: never "and up".
var textBuiltins = []string{"sex", "plan", "uw_class", "smoker", "cohort"}

// tableColumnName is the rule key a header names: its columns entry, else
// the header itself, lower case; ok false for a header that is not a name.
func tableColumnName(header string, columns map[string]string, mapped map[string]bool) (name string, ok bool, err error) {
	name = strings.ToLower(header)
	for h, to := range columns {
		if strings.EqualFold(h, header) {
			mapped[h] = true
			name, ok = to, true
			break
		}
	}
	if name == "plan_code" {
		name = "plan"
	}
	if slices.Contains(builtinRuleKeys, name) {
		return name, true, nil
	}
	if !attributeName.MatchString(name) {
		if ok {
			return "", false, fmt.Errorf("columns maps it to %q, which is not an in-force field or attribute name (lower snake case)", name)
		}
		return "", false, nil
	}
	if err := CheckAttributeName(name); err != nil {
		return "", false, err
	}
	return name, true, nil
}

// fieldOfRuleKey is a rule key's in-force field name (plan: plan_code).
func fieldOfRuleKey(k string) string {
	if i := slices.Index(builtinRuleKeys, k); i >= 0 {
		return builtinFields[i]
	}
	return k
}

// checkTextKey checks a built-in text key's cell reads as the
// characteristic (sex, class, smoker status).
func checkTextKey(name, s string) error {
	var err error
	switch name {
	case "sex":
		_, err = ParseSex(s)
	case "uw_class":
		_, err = ParseUWClass(s)
	case "smoker":
		_, err = ParseSmokerStatus(s)
	}
	return err
}

// comboText names a combination by its key columns: "plan_code UL1, SEG
// east".
func (t *rateTable) comboText(cells []string) string {
	parts := make([]string, len(cells))
	for i, s := range cells {
		parts[i] = t.cols[i].header + " " + s
	}
	return strings.Join(parts, ", ")
}

// sortYears puts a combination's rates in policy year order and checks
// the years are 1, 2, … each once.
func (c *tableCombo) sortYears(t *rateTable) error {
	idx := make([]int, len(c.years))
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(i, j int) bool { return c.years[idx[i]] < c.years[idx[j]] })
	rates := make([]float64, len(idx))
	at := t.label()
	if combo := t.comboText(c.cells); combo != "" {
		at += " (" + combo + ")"
	}
	for n, i := range idx {
		switch y := c.years[i]; {
		case y == n && (t.scalar || !t.indexed):
			return fmt.Errorf("%s: given twice (lines %d and %d)", at, c.lines[idx[n-1]], c.lines[i])
		case y == n:
			return fmt.Errorf("%s: policy_year %d is given twice (lines %d and %d)", at, y, c.lines[idx[n-1]], c.lines[i])
		case y != n+1:
			return fmt.Errorf("%s: policy_year %d is missing (the years run 1, 2, … with no gaps)", at, n+1)
		}
		if !t.text {
			rates[n] = c.rates[i]
		}
	}
	if !t.text {
		c.rates = rates
	}
	return nil
}

// checkGrid checks that, within each combination of text keys, the number
// keys form a full grid: every value of one with every value of another.
func (t *rateTable) checkGrid(combos []*tableCombo) []error {
	var numCols []int
	for k, c := range t.cols {
		if c.number {
			numCols = append(numCols, k)
		}
	}
	if len(numCols) < 2 {
		return nil
	}
	textOf := func(c *tableCombo) string {
		var parts []string
		for k, s := range c.cells {
			if !t.cols[k].number {
				parts = append(parts, s)
			}
		}
		return strings.Join(parts, "\x00")
	}
	groups := map[string][]*tableCombo{}
	var order []string
	for _, c := range combos {
		g := textOf(c)
		if _, ok := groups[g]; !ok {
			order = append(order, g)
		}
		groups[g] = append(groups[g], c)
	}
	var errs []error
	for _, g := range order {
		cs := groups[g]
		have := map[string]bool{}
		values := make([][]string, len(numCols))
		for _, c := range cs {
			var key []string
			for n, k := range numCols {
				key = append(key, c.cells[k])
				if !slices.Contains(values[n], c.cells[k]) {
					values[n] = append(values[n], c.cells[k])
				}
			}
			have[strings.Join(key, "\x00")] = true
		}
		// Every tuple of the values: the grid.
		tuple := make([]string, len(numCols))
		var walk func(n int)
		walk = func(n int) {
			if len(errs) >= yamlx.MaxDecodeErrors {
				return
			}
			if n == len(numCols) {
				if !have[strings.Join(tuple, "\x00")] {
					cells := slices.Clone(cs[0].cells)
					for m, k := range numCols {
						cells[k] = tuple[m]
					}
					errs = append(errs, fmt.Errorf("%s: no rows for %s: the number columns must form a full grid (every value of one with every value of another)", t.label(), t.comboText(cells)))
				}
				return
			}
			for _, s := range values[n] {
				tuple[n] = s
				walk(n + 1)
			}
		}
		walk(0)
	}
	return errs
}

// order sorts the combinations so that first-match rules give "and up":
// for each number key, larger values first (text keys keep file order).
func (t *rateTable) order(combos []*tableCombo) {
	sort.SliceStable(combos, func(i, j int) bool {
		for k, c := range t.cols {
			if !c.number {
				continue
			}
			if a, b := combos[i].nums[k], combos[j].nums[k]; a != b {
				return a > b
			}
		}
		return false
	})
}

// match is the rule's condition for a combination: each text key
// exactly, each number key from its value up.
func (t *rateTable) match(c *tableCombo) match {
	m := matchAll
	for k, col := range t.cols {
		s := c.cells[k]
		if t.holdings { // every key column as text (matchesHolding)
			if m.attrs == nil {
				m.attrs = map[string][]string{}
			}
			m.attrs[col.name] = []string{s}
			continue
		}
		switch col.name {
		case "sex":
			sex, _ := ParseSex(s)
			m.sex = &sex
		case "issue_age":
			m.ageMin, m.ageMax = int(c.nums[k]), math.MaxInt32
		case "plan":
			m.plans = []string{s}
		case "uw_class":
			class, _ := ParseUWClass(s)
			m.classes = []UWClass{class}
		case "smoker":
			st, _ := ParseSmokerStatus(s)
			m.smoker = &st
		case "cohort":
			m.cohorts = []string{s}
		default:
			if col.number {
				if m.ranges == nil {
					m.ranges = map[string]numRange{}
				}
				m.ranges[col.name] = numRange{lo: c.nums[k], hi: math.Inf(1)}
				continue
			}
			if m.attrs == nil {
				m.attrs = map[string][]string{}
			}
			m.attrs[col.name] = []string{s}
			if x, err := yamlx.ParseFinite(s); err == nil {
				if m.attrNums == nil {
					m.attrNums = map[string][]float64{}
				}
				m.attrNums[col.name] = []float64{x}
			}
		}
	}
	return m
}

// recordCombo names a record by the table's key columns, as the record
// holds them: "plan_code UL99, issue_state NV".
func (t *rateTable) recordCombo(p Policy) string {
	parts := make([]string, len(t.cols))
	for i, c := range t.cols {
		var s string
		switch c.name {
		case "sex":
			s = p.Sex.String()
		case "issue_age":
			s = strconv.Itoa(p.IssueAge)
		case "plan":
			s = p.PlanCode
		case "uw_class":
			s = string(p.UWClass)
		case "smoker":
			s = string(p.Smoker)
		case "cohort":
			s = p.Cohort
		default:
			s = p.Attrs[c.name]
		}
		if s == "" {
			s = "(blank)"
		}
		parts[i] = fieldOfRuleKey(c.name) + " " + s
	}
	return strings.Join(parts, ", ")
}

// uses are the attributes a table's key columns name, at the table key
// with the header, for the run's check against the layout.
func (t *rateTable) uses() []AttributeUse {
	var out []AttributeUse
	for _, c := range t.cols {
		if slices.Contains(builtinRuleKeys, c.name) || t.holdings && slices.Contains(holdingRuleKeys, c.name) {
			continue
		}
		out = append(out, AttributeUse{Key: t.key, Attribute: c.name, Range: c.number, Table: t.file, Column: c.header})
	}
	return out
}

// tabled is a Varying built from a rate table, as TableMisses sees it.
type tabled interface {
	rateTable() *rateTable
	matchesAny(Policy) bool
}

func (v Varying[T]) rateTable() *rateTable { return v.table }

// tableHolder is an assumption that reads rate tables, as the attribute
// walk collects them for TableMisses: its own and its block leaves'.
type tableHolder interface{ readTables() []tabled }

func (v Varying[T]) readTables() []tabled {
	var out []tabled
	if v.table != nil {
		out = append(out, v)
	}
	for _, t := range v.rowTables {
		out = append(out, t)
	}
	for _, r := range v.rules {
		out = append(out, leafTables(r.leaves)...)
		for _, t := range standardTablesIn(r.value) { // a value read from a standard table (TB5)
			out = append(out, t)
		}
	}
	return out
}

// TableFiles are the files the assumption's values were read from (its
// from_table, its rules'), as openTableOf resolves them against base; for
// loaders in other packages that keep an assumption's files.
func (v Varying[T]) TableFiles(base string) []string {
	var out []string
	for _, t := range v.readTables() {
		out = append(out, yamlx.Rel(base, t.rateTable().file))
	}
	return out
}

// matchesAny reports whether a rule matches the policy.
func (v Varying[T]) matchesAny(p Policy) bool {
	i := slices.IndexFunc(v.rules, func(r rule[T]) bool { return r.when.matches(p) })
	return i >= 0 && !v.rules[i].row.isStop()
}

// TableMisses tallies the records that find no row in a rate table, for
// one note per table at the end of the read (Notes).
//
// It also counts, for a list item's leaf left out when blank
// (ItemReads.LeaveOut), the records its read gives no value (leftOut), for
// one note per leaf: such a record runs at the item's blank meaning.
type TableMisses struct {
	tables []tabled
	tally  []*tableMiss
	left   []leftOutSource
	nLeft  []int
}

// leftOutSource is a leaf left out when blank: its words (naming the leaf
// and its item), what that means, and whether a policy's read gives none.
type leftOutSource struct {
	key, meaning string
	of           func(Policy) bool
}

// leftOutHolder is an assumption with leaves left out when blank (an item
// read per policy: ItemPolicy), as the attribute walk collects them.
type leftOutHolder interface{ leftOutSources() []leftOutSource }

// tableMiss is one table's records without a row, by combination in the
// order first seen.
type tableMiss struct {
	records int
	combos  []string
	counts  map[string]int
	ids     map[string][]string
}

// maxMissCombos and maxMissIDs are how many combinations, and policies of
// each, a table's message lists.
const (
	maxMissCombos = 5
	maxMissIDs    = 3
)

// TableMisses is the tally for the attributes' rate tables; nil when they
// read none.
func (a Attributes) TableMisses() *TableMisses {
	if len(a.tables) == 0 && len(a.leftOut) == 0 {
		return nil
	}
	m := &TableMisses{left: a.leftOut, nLeft: make([]int, len(a.leftOut))}
	for _, t := range a.tables {
		if !slices.ContainsFunc(m.tables, func(x tabled) bool { return x.rateTable() == t.rateTable() }) {
			m.tables = append(m.tables, t)
			m.tally = append(m.tally, &tableMiss{counts: map[string]int{}, ids: map[string][]string{}})
		}
	}
	return m
}

// Add records the policy (id) in each table it finds no row in, and
// reports whether there was one.
func (m *TableMisses) Add(p Policy, id string) bool {
	missed := false
	for i, t := range m.tables {
		if t.matchesAny(p) {
			continue
		}
		missed = true
		m.tally[i].add(t.rateTable().recordCombo(p), id)
	}
	for i, l := range m.left {
		if l.of(p) {
			m.nLeft[i]++
		}
	}
	return missed
}

// add counts one record (id) of combination combo without a row.
func (x *tableMiss) add(combo, id string) {
	x.records++
	if x.counts[combo] == 0 {
		x.combos = append(x.combos, combo)
	}
	x.counts[combo]++
	if len(x.ids[combo]) < maxMissIDs+1 {
		x.ids[combo] = append(x.ids[combo], id)
	}
}

// Notes are the run log's information for every table some record found
// no row in, one each; none when every record found its row. A record with
// no row runs at the key's blank meaning (TB D10): counted here, never
// held back.
//
//	lapse_ul.csv: 12 records have no row (plan_code UL30); they ran at the
//	default.
func (m *TableMisses) Notes() []string {
	if m == nil {
		return nil
	}
	var out []string
	for i, t := range m.tables {
		x := m.tally[i]
		if x.records == 0 {
			continue
		}
		out = append(out, x.note(t.rateTable().file, "record", "records"))
	}
	for i, l := range m.left {
		if n := m.nLeft[i]; n > 0 {
			out = append(out, fmt.Sprintf("%s: %d %s give none (a blank cell, no rule that matches, no table row, or 0): %s", l.key, n, plural(n, "record", "records"), l.meaning))
		}
	}
	return out
}

// note is the run log's line for a table (file) some records (one, many:
// what they are, "record" or "holding") found no row in.
func (x *tableMiss) note(file, one, many string) string {
	var parts []string
	for n, c := range x.combos {
		if n == maxMissCombos {
			parts = append(parts, fmt.Sprintf("and %d more %s", len(x.combos)-n, plural(len(x.combos)-n, "combination", "combinations")))
			break
		}
		what := c
		if what == "" {
			what = "every " + one
		}
		if len(x.combos) > 1 {
			what += fmt.Sprintf(": %d", x.counts[c])
		}
		parts = append(parts, what)
	}
	have, ran := many+" have", "they ran"
	if x.records == 1 {
		have, ran = one+" has", "it ran"
	}
	return fmt.Sprintf("%s: %d %s no row (%s); %s at the default.", path.Base(filepath.ToSlash(file)), x.records, have, strings.Join(parts, "; "), ran)
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// Tables named by a number or a schedule (from_table, UI03): any number
// assumption, or list by policy year, may read its value per policy from a
// CSV keyed by in-force fields, as the rate tables above do:
//
//	key: {from_table: rates.csv}
//	key: {from_table: rates.csv, columns: {SEG: issue_state}}
//
//	plan_code,sex,value          # a number: one value column
//	A1,male,0.012
//
//	plan_code,policy_year,rate   # a list by policy year: policy_year, rate
//	A1,1,0.05
//
//	plan_code,value              # a text (Varying[string]): the value as written
//	A1,B
//
// The table is decoded as a pending file (Varying.fromTable) and read, once
// the file's folder is known, by resolveTables: into the same rule list a
// rate table builds, so grouping, per-record resolution and the misses
// report work as they do for any table. No [0, 1] check: the values are
// whatever the assumption takes, and its own Validate checks them.

// fromTableKey is the mapping form's key.
const fromTableKey = "from_table"

// tableLoader is a Varying holding a pending from_table, as the walk sees
// it.
type tableLoader interface{ loadTable(base string) error }

// loadTable reads a pending from_table into the rule list (nothing when
// none is pending).
func (v *Varying[T]) loadTable(base string) error {
	// A block's number leaves read from a table (blockleaves.go).
	var errs []error
	for i := range v.rules {
		for j := range v.rules[i].leaves {
			l := &v.rules[i].leaves[j]
			if err := l.loadRuleTables(base); err != nil {
				errs = append(errs, err)
			}
			if l.pending == nil {
				continue
			}
			if l.vector { // a list by policy year: policy_year, rate
				var lv Varying[[]float64]
				lv.fromTable = l.pending
				l.pending = nil
				if err := lv.loadTable(base); err != nil {
					errs = append(errs, err)
					continue
				}
				l.vtable = &lv
				continue
			}
			var lv Varying[float64]
			if !l.idle {
				lv.path = v.path + "." + l.key // its own blank, for the operators over its table
			}
			lv.fromTable = l.pending
			l.pending = nil
			if err := lv.loadTable(base); err != nil {
				errs = append(errs, err)
				continue
			}
			l.table = &lv
		}
	}
	if len(errs) > 0 {
		return errors.Join(errs...)
	}
	if err := v.loadRowTables(base); err != nil { // the rules' own tables (rowtable.go)
		return err
	}
	t := v.fromTable
	if t == nil {
		return nil
	}
	v.fromTable = nil
	if v.holdings {
		return v.loadHoldingTable(base, t) // holdingtable.go
	}
	var zero T
	// A number, a text, a list by policy year, or a value type built from a
	// number (FromNumber: a YRT rate) or a list (FromList: rates by policy
	// year).
	_, num := any(zero).(float64)
	text := reflect.TypeFor[T]().Kind() == reflect.String // a text, or a table key's file (tableRef)
	_, list := any(zero).([]float64)
	fromList, hasList := any(zero).(interface{ FromList([]float64) (T, error) })
	fromNum, hasNum := any(zero).(interface{ FromNumber(float64) (T, error) })
	if !num && !list && !text && !hasList && !hasNum {
		return fmt.Errorf("%s: %s takes a number, a text or a list by policy year; this key's value is none of them", t.key, fromTableKey)
	}
	scalar := num || text || !list && !hasList && hasNum
	if text && len(t.ops) > 0 {
		return fmt.Errorf("%s: times/plus apply to numbers; this key's table holds text", t.key)
	}
	tab := &rateTable{key: t.key, file: t.file.File, scalar: scalar, firstOnly: scalar, allowFlat: t.allowFlat, unbounded: true, text: text, indexes: t.indexes, between: t.file.Between, pastColumn: t.file.PastColumn, pastRow: t.file.PastRow, monthly: t.monthly, ops: t.ops, units: t.units}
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
	out := Varying[T]{name: v.name, path: t.key, table: tab}
	for _, c := range combos {
		var x T
		var ages []T
		switch {
		case text:
			x = reflect.ValueOf(c.texts[0]).Convert(reflect.TypeFor[T]()).Interface().(T)
		case num:
			x = any(c.rates[0]).(T)
		case list:
			r := c.listRule(tab)
			x, ages = any(r.value).(T), any(r.ages).([]T)
		case hasList:
			r := c.listRule(tab)
			if r.ages == nil && (r.grid == nil && r.tkind != byPolicyYear || r.grid != nil && !r.grid.anniversary) { // read through its own type, never month by month
				return fmt.Errorf("%s: this input reads its table at each policy anniversary, not month by month", tab.label())
			}
			if x, err = fromList.FromList(r.value); err == nil {
				ages, err = mapAges(r.ages, fromList.FromList)
			}
			if err != nil {
				return fmt.Errorf("%s: %w", tab.label(), err)
			}
		default:
			if x, err = fromNum.FromNumber(c.rates[0]); err != nil {
				return fmt.Errorf("%s: %w", tab.label(), err)
			}
		}
		var tkind uint8
		var tfirst int
		var grid *gridIndex
		if list || hasList {
			r := c.listRule(tab)
			tkind, tfirst, grid = r.tkind, r.tfirst, r.grid
		}
		tab.ruleLines = append(tab.ruleLines, firstLine(c.lines))
		out.rules = append(out.rules, rule[T]{when: tab.match(c), value: x, ages: ages, tkind: tkind, tfirst: tfirst, grid: grid})
	}
	if num && len(t.ops) > 0 { // a record with no row: the key's blank, scaled where it is a number
		if b, ok := blankNumber(v.path); ok {
			x := any(yamlx.ApplyOps(b, t.ops)).(T)
			out.blank, tab.blankScaled = &x, true
		}
	}
	*v = out
	return nil
}

// firstLine is the first of a rule's file lines, 0 for none.
func firstLine(lines []int) int {
	if len(lines) == 0 {
		return 0
	}
	return lines[0]
}

// pendingTable is a from_table decoded and not yet read: the key, for
// messages, and the file.
type pendingTable struct {
	allowFlat bool
	key       string
	file      rateTableFile
	// indexes are the indexes the input's field declares (FieldIndexes,
	// set by resolveTables); nil: yearIndexes. monthly: the field reads
	// them month by month (readsMonthly); else at each anniversary.
	indexes []string
	monthly bool
	// valueColumn is the value column's header a holdings table read on
	// its own names (LoadHoldingTable); "" for value.
	valueColumn string
	units       string
	// ops are the operators a file merged over the table's applies to each
	// value it gives (apply, kept by yamlx operators.go: SN1a), in chain
	// order; nil for none.
	ops []yamlx.Op
}

// decodeFromTable reads the mapping form {from_table: file, columns: {...}}.
func (v *Varying[T]) decodeFromTable(m map[string]any) error {
	f := rateTableFile{}
	var apply []yamlx.Op
	for k, x := range m {
		switch k {
		case fromTableKey:
			s, ok := x.(string)
			if !ok || strings.TrimSpace(s) == "" {
				return fmt.Errorf("%s: %s takes a file name", v.path, fromTableKey)
			}
			f.File = strings.TrimSpace(s)
		case "columns":
			cm, ok := x.(map[string]any)
			if !ok {
				return fmt.Errorf("%s: columns maps a table header to an in-force field or attribute", v.path)
			}
			f.Columns = map[string]string{}
			for h, n := range cm {
				f.Columns[h] = strings.TrimSpace(fmt.Sprint(n))
			}
		case "between":
			var err error
			if f.Between, err = checkBetween(v.path, betweenText(x)); err != nil {
				return err
			}
		case pastLastColumnKey:
			var err error
			if f.PastColumn, err = pastColumnRule(x); err != nil {
				return err
			}
		case pastLastRowKey:
			var err error
			if f.PastRow, err = pastRowRule(x); err != nil {
				return err
			}
		case yamlx.ApplyKey: // the operators a file merged over this one applies (yamlx operators.go)
			ops, ok, err := opsOf(x, yamlx.ApplyKey)
			if err != nil {
				return fmt.Errorf("%s: %w", v.path, err)
			}
			if _, isList := x.([]any); !ok || !isList {
				return fmt.Errorf("%s: %s must be a list of operators ([{times: x}, {plus: y}])", v.path, yamlx.ApplyKey)
			}
			apply = ops
		default:
			return fmt.Errorf("%s: unknown key %q with %s (the keys are %s, columns, between, past_last_row and past_last_column)", v.path, k, fromTableKey, fromTableKey)
		}
	}
	v.rules = nil
	v.fromTable = &pendingTable{key: v.path, file: f, ops: apply}
	return nil
}

// resolveTables reads every pending from_table under x (a pointer to a
// decoded file), relative to base.
func resolveTables(x any, base string) []error {
	var errs []error
	loader := reflect.TypeFor[tableLoader]()
	var walk func(v reflect.Value)
	walk = func(v reflect.Value) {
		if !v.IsValid() {
			return
		}
		if v.CanAddr() && v.Addr().Type().Implements(loader) {
			if err := v.Addr().Interface().(tableLoader).loadTable(base); err != nil {
				errs = append(errs, err)
			}
			return
		}
		switch v.Kind() {
		case reflect.Pointer, reflect.Interface:
			if !v.IsNil() {
				walk(v.Elem())
			}
		case reflect.Struct:
			for i := range v.NumField() {
				sf := v.Type().Field(i)
				if !sf.IsExported() {
					continue
				}
				ix, units := FieldIndexes(sf), yamlx.BlankOf(sf).TableUnits()
				if ix != nil || units != "" {
					declare(v.Field(i), ix, readsMonthly(sf), units)
				}
				walk(v.Field(i))
			}
		case reflect.Slice, reflect.Array:
			if k := v.Type().Elem().Kind(); k <= reflect.Complex128 || k == reflect.String {
				return
			}
			for i := range v.Len() {
				walk(v.Index(i))
			}
		}
	}
	walk(reflect.ValueOf(x))
	return errs
}

// declare gives a field's pending table its indexes, reading frequency, and units.
func declare(f reflect.Value, ix []string, monthly bool, units string) {
	if f.Kind() == reflect.Pointer {
		if f.IsNil() {
			return
		}
		f = f.Elem()
	}
	if f.CanAddr() {
		if d, ok := f.Addr().Interface().(declaredIndexes); ix != nil && ok {
			d.declareIndexes(ix)
		}
		if m, ok := f.Addr().Interface().(monthlyReader); ix != nil && ok && monthly {
			m.readMonthly()
		}
		if u, ok := f.Addr().Interface().(interface{ declareTableUnits(string) }); units != "" && ok {
			u.declareTableUnits(units)
		}
	}
}

// pendingTabler is a value holding pending from_tables, as the guard's walk
// sees it (PendingTables): one error per table still pending. Every type
// that keeps a Varying in an unexported field (where neither walk can
// reach) implements it beside tableLoader (TestPendingWalkReachesWrappers).
type pendingTabler interface{ pendingTables() []error }

// pendingTables are the from_tables the Varying still holds unread: its
// own, and its block leaves'.
func (v *Varying[T]) pendingTables() []error {
	var errs []error
	if v.fromTable != nil {
		errs = append(errs, v.fromTable.notRead())
	}
	for i := range v.rules {
		errs = append(errs, pendingLeaves(v.rules[i].leaves)...)
		if p := v.rules[i].row.table(); p != nil {
			errs = append(errs, p.notRead())
		}
	}
	return errs
}

// pendingLeaves are the block leaves' from_tables still unread.
func pendingLeaves(leaves []leafRead) []error {
	var errs []error
	for _, l := range leaves {
		if l.pending != nil {
			errs = append(errs, l.pending.notRead())
		}
		if l.rules {
			errs = append(errs, l.table.pendingTables()...)
		}
	}
	return errs
}

// notRead is the guard's error for a table nothing read.
func (t *pendingTable) notRead() error {
	return fmt.Errorf("%s: the table %s was not read", t.key, t.file.File)
}

// PendingTables reports every from_table under x (a decoded file, by
// pointer) that is still pending after loading: one error per table,
// naming the key and the file. A pending table leaves its key's rules
// empty, so the key would load as absent and the table be silently
// ignored (the AC3a bug); every loader that reads assumption values calls
// this after its last resolveTables. The walk reaches what resolveTables
// reaches (exported fields, through pointers, slices and interfaces), the
// types that hold Varyings unexported (pendingTabler), and maps.
func PendingTables(x any) []error {
	var errs []error
	guard := reflect.TypeFor[pendingTabler]()
	var walk func(v reflect.Value)
	walk = func(v reflect.Value) {
		if !v.IsValid() {
			return
		}
		if v.Type().Implements(guard) && v.Kind() == reflect.Pointer {
			if !v.IsNil() {
				errs = append(errs, v.Interface().(pendingTabler).pendingTables()...)
			}
			return
		}
		if v.Kind() != reflect.Pointer && reflect.PointerTo(v.Type()).Implements(guard) {
			if !v.CanAddr() { // a map's value: a copy to ask
				c := reflect.New(v.Type())
				c.Elem().Set(v)
				v = c.Elem()
			}
			errs = append(errs, v.Addr().Interface().(pendingTabler).pendingTables()...)
			return
		}
		switch v.Kind() {
		case reflect.Pointer, reflect.Interface:
			if !v.IsNil() {
				walk(v.Elem())
			}
		case reflect.Struct:
			for i := range v.NumField() {
				if v.Type().Field(i).IsExported() {
					walk(v.Field(i))
				}
			}
		case reflect.Slice, reflect.Array:
			if k := v.Type().Elem().Kind(); k <= reflect.Complex128 || k == reflect.String {
				return
			}
			for i := range v.Len() {
				walk(v.Index(i))
			}
		case reflect.Map:
			if k := v.Type().Elem().Kind(); k <= reflect.Complex128 || k == reflect.String {
				return
			}
			keys := v.MapKeys()
			sort.Slice(keys, func(i, j int) bool { return fmt.Sprint(keys[i]) < fmt.Sprint(keys[j]) })
			for _, k := range keys {
				walk(v.MapIndex(k))
			}
		}
	}
	walk(reflect.ValueOf(x))
	return errs
}
