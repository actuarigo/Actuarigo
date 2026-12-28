package assumptions

// A rate table read on its own, for the product page's check (the GUI's
// POST /api/rate-table/check, SPEC_E2b): the table through the loader
// (loadRateTable), its key columns, and the records it has no row for,
// tallied as the run tallies them (TableMisses).

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/goccy/go-yaml"
)

// RateTable is a rate table loaded as a run loads it.
type RateTable struct {
	v tabled
	// texts are a table of text's values (FromTableText), a rule's own
	// table's among them; nil for a table of numbers.
	texts []string
}

// RateTableColumn is a key column: its header, the in-force field or
// attribute it reads (plan_code, not the rule key plan), and whether it
// applies "and up".
type RateTableColumn struct {
	Header, Field string
	Number        bool
}

// LoadRateTable reads the table file (as the YAML at base names it) for
// the table key, its headers mapped by columns, with the loader's errors.
func LoadRateTable(base, file, key string, columns map[string]string) (*RateTable, error) {
	v, err := loadRateTableReading(base, &rateTableFile{File: file, Columns: columns}, key, OverTimeKeys()[key], false)
	if err != nil {
		return nil, err
	}
	return &RateTable{v: v}, nil
}

// Shapes of a from_table pick read for the check (LoadFromTable).
const (
	FromTableList   = "list"   // a list read over time (rates by policy year, or another index)
	FromTableNumber = "number" // one number per record
	FromTableText   = "text"   // one text per record (a choice)
)

// LoadFromTable reads a from_table pick on key ({from_table: file,
// columns, between}, as the YAML at base names it) as a run reads it, for
// the GUI's check of the records without a row (TB2a): shape is
// FromTableList, FromTableNumber or FromTableText; indexes are the ones
// the input's field declares for a list (nil: policy year and attained
// age). The loader's errors are the run's.
func LoadFromTable(base, file, key, shape string, indexes []string, columns map[string]string, between string) (*RateTable, error) {
	between, err := checkBetween(key, between)
	if err != nil {
		return nil, err
	}
	pt := &pendingTable{key: key, file: rateTableFile{File: file, Columns: columns, Between: between}, indexes: indexes, allowFlat: strings.HasSuffix(key, "withdrawal_pct_by_age") || strings.HasSuffix(key, "utilization_by_age")}
	blank, _ := NumericBlank(key)
	pt.units = blank.TableUnits()
	switch shape {
	case FromTableList:
		v := Varying[[]float64]{path: key, fromTable: pt}
		if err := v.loadTable(base); err != nil {
			return nil, err
		}
		return &RateTable{v: v}, nil
	case FromTableText:
		v := Varying[string]{path: key, fromTable: pt}
		if err := v.loadTable(base); err != nil {
			return nil, err
		}
		return &RateTable{v: v, texts: v.Values()}, nil
	}
	v := Varying[float64]{path: key, fromTable: pt}
	if err := v.loadTable(base); err != nil {
		return nil, err
	}
	return &RateTable{v: v}, nil
}

// LoadRuleTable reads a rule's own table (TB2a: a Varies by row on Table):
// the rule's conditions (rule, as a file writes them: {plan: UL20}) and
// {from_table: file, between}, read as LoadFromTable reads a key's. Its
// check counts only the records the rule matches (Applies).
func LoadRuleTable(base, file, key, shape string, indexes []string, rule map[string]any, between string) (*RateTable, error) {
	item := map[string]any{}
	for k, v := range rule {
		item[k] = v
	}
	item[fromTableKey] = file
	if between != "" {
		item["between"] = between
	}
	text, err := yaml.Marshal([]any{item})
	if err != nil {
		return nil, err
	}
	load := func(v interface {
		declareIndexes([]string)
		declareTableUnits(string)
		loadTable(string) error
		nameRuleTables(string)
	}, rows func() []rowTable) (*RateTable, error) {
		v.nameRuleTables(key)
		blank, _ := NumericBlank(key)
		v.declareTableUnits(blank.TableUnits())
		if indexes != nil {
			v.declareIndexes(indexes)
		}
		if err := v.loadTable(base); err != nil {
			return nil, err
		}
		if rs := rows(); len(rs) == 1 {
			return &RateTable{v: rs[0]}, nil
		}
		return nil, fmt.Errorf("%s: the rule reads no table", key)
	}
	switch shape {
	case FromTableList:
		var v Varying[[]float64]
		if err := yamlUnmarshalAt(text, key, &v); err != nil {
			return nil, err
		}
		return load(&v, func() []rowTable { return v.rowTables })
	case FromTableText:
		var v Varying[string]
		if err := yamlUnmarshalAt(text, key, &v); err != nil {
			return nil, err
		}
		t, err := load(&v, func() []rowTable { return v.rowTables })
		if err != nil {
			return nil, err
		}
		t.texts = v.Values() // the rows the rule's conditions leave in
		return t, nil
	}
	var v Varying[float64]
	if err := yamlUnmarshalAt(text, key, &v); err != nil {
		return nil, err
	}
	return load(&v, func() []rowTable { return v.rowTables })
}

// yamlUnmarshalAt decodes text into v, its messages naming key.
func yamlUnmarshalAt(text []byte, key string, v any) error {
	if err := yamlx.Unmarshal(text, v); err != nil {
		return fmt.Errorf("%s: %w", key, err)
	}
	return nil
}

// Applies reports whether the table applies to a policy: a rule's table to
// the records the rule matches, any other to every record.
func (t *RateTable) Applies(p Policy) bool {
	if r, ok := t.v.(rowTable); ok {
		return r.whens[r.closing].matches(p)
	}
	return true
}

// CheckChoices is an error for each value of a table of text (FromTableText)
// that is not one of a choice's options, as its loader refuses it
// (yamlx.Choice), a rule's own table (LoadRuleTable) included; nil for a
// table of numbers.
func (t *RateTable) CheckChoices(key string, options []string) error {
	seen := map[string]bool{}
	var errs []error
	for _, x := range t.texts {
		if !seen[x] {
			seen[x] = true
			_, err := yamlx.Choice(key, x, options...)
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// TableFirstIndex names an index and its lowest value across key blocks.
type TableFirstIndex struct {
	Index string  `json:"index"`
	Value float64 `json:"value"`
}

// FirstValueOnly reports the axes of a once-per-policy table.
func (t *RateTable) FirstValueOnly() []TableFirstIndex {
	return slices.Clone(t.v.rateTable().firstValue)
}

// Columns are the table's key columns, in file order.
func (t *RateTable) Columns() []RateTableColumn {
	var out []RateTableColumn
	for _, c := range t.v.rateTable().cols {
		out = append(out, RateTableColumn{Header: c.header, Field: fieldOfRuleKey(c.name), Number: c.number})
	}
	return out
}

// Misses is a tally of the records the table has no row for (Add, then
// Summary or Err).
func (t *RateTable) Misses() *TableMisses {
	return &TableMisses{tables: []tabled{t.v}, tally: []*tableMiss{{counts: map[string]int{}, ids: map[string][]string{}}}}
}

// TableMissCombo is one combination of key values records found no row
// for: its words ("plan_code UL99, issue_state NV"), its records and up to
// three of their policy ids.
type TableMissCombo struct {
	Combo   string   `json:"combo"`
	Records int      `json:"records"`
	IDs     []string `json:"ids"`
}

// Summary is the first table's records without a row and their
// combinations, in the order first seen.
func (m *TableMisses) Summary() (records int, combos []TableMissCombo) {
	if m == nil || len(m.tally) == 0 {
		return 0, nil
	}
	x := m.tally[0]
	for _, c := range x.combos {
		ids := x.ids[c]
		combos = append(combos, TableMissCombo{Combo: c, Records: x.counts[c], IDs: slices.Clone(ids[:min(len(ids), maxMissIDs)])})
	}
	return x.records, combos
}

// RateTableField is the in-force field or attribute a table header names
// as the loader reads it, unmapped: the header lower case; builtin when it
// is one of the built-in characteristics (sex, issue_age, plan_code,
// uw_class, smoker, cohort); ok false for a header that is not a name.
func RateTableField(header string) (field string, builtin, ok bool) {
	name, ok, err := tableColumnName(strings.TrimSpace(header), nil, map[string]bool{})
	if err != nil || !ok {
		return "", false, false
	}
	return fieldOfRuleKey(name), slices.Contains(builtinRuleKeys, name), true
}

// RateTableBuiltins are the built-in in-force fields a key column can
// name.
func RateTableBuiltins() []string { return slices.Clone(builtinFields) }
