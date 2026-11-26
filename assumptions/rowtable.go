package assumptions

// A rule's own table (TB2a, D13: a Varies by row read from a table). A rule
// of a rule list may read its value from a table in place of a value, for
// the records its conditions match:
//
//	lapse:
//	  rates_by_policy_year:
//	    - {plan: UL10, value: [0.06]}
//	    - {plan: UL20, from_table: lapse_ul20.csv}            # by policy year, or any index the key declares
//	    - {plan: UL30, from_table: lapse_ul30.csv, between: interpolate}
//	    - {value: [0.05]}
//
// The table is the key's own table form (a list read over time, or one
// value per record), read by the same reader as a whole key's from_table
// (loadTable, with the indexes the key's field declares). Its rows take the
// rule's place in the list, each with the rule's conditions and its own
// (a table may have key columns of its own); then a closing rule with the
// rule's conditions alone: a record the rule matches and no row of the
// table does runs at the key's blank meaning (TB D10), and is counted
// (TableMisses, rowTable). A rule list without from_table loads as before.
// Holding rules (an asset class's keys) take a table for the whole key
// only.

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// decodeRuleTable reads a rule's from_table or between (k) into r.pending.
func (v *Varying[T]) decodeRuleTable(r *rule[T], k string, d *deferred) error {
	if v.holdings {
		return fmt.Errorf("%s: a rule of holdings takes no table of its own; give the table for the whole key", fromTableKey)
	}
	if r.row == nil {
		r.row = &ruleRow{pending: &pendingTable{key: v.path}}
	}
	if k == yamlx.ApplyKey { // a sensitivity's × or + over the rule's table (SN1a)
		ops, err := decodeApply(d)
		r.row.pending.ops = ops
		return err
	}
	if k == "between" || k == pastLastRowKey || k == pastLastColumnKey {
		var x any
		if err := d.un(&x); err != nil {
			return err
		}
		var err error
		switch k {
		case "between":
			r.row.pending.file.Between, err = checkBetween(v.path, betweenText(x))
		case pastLastRowKey:
			r.row.pending.file.PastRow, err = pastRowRule(x)
		case pastLastColumnKey:
			r.row.pending.file.PastColumn, err = pastColumnRule(x)
		}
		return err
	}
	var s string
	if err := d.un(&s); err != nil || strings.TrimSpace(s) == "" {
		return fmt.Errorf("%s takes a file name", fromTableKey)
	}
	r.row.pending.file.File = strings.TrimSpace(s)
	return nil
}

// nameRuleTables names the rules' pending tables key (a table read on its
// own, for the GUI's check: LoadRuleTable).
func (v *Varying[T]) nameRuleTables(key string) {
	for i := range v.rules {
		if p := v.rules[i].row.table(); p != nil {
			p.key = key
		}
	}
}

// hasRowTable reports whether a rule reads, or will read, a table.
func (v *Varying[T]) hasRowTable() bool {
	return len(v.rowTables) > 0 || v.ruleTablePending()
}

// ruleTablePending reports whether a rule's table is still to be read.
func (v *Varying[T]) ruleTablePending() bool {
	for i := range v.rules {
		if v.rules[i].row.table() != nil {
			return true
		}
	}
	return false
}

// loadRowTables reads each rule's pending table into the rule list: the
// table's rows in the rule's place, then its closing rule.
func (v *Varying[T]) loadRowTables(base string) error {
	if !v.ruleTablePending() {
		return nil
	}
	var errs []error
	out := make([]rule[T], 0, len(v.rules))
	var tabs []*rateTable
	var at []int // each table's closing rule, in out
	for i := range v.rules {
		r := &v.rules[i]
		pt := r.row.table()
		if pt == nil {
			out = append(out, *r)
			continue
		}
		sub := Varying[T]{name: v.name, path: v.path, fromTable: pt}
		if err := sub.loadTable(base); err != nil {
			errs = append(errs, err)
			continue
		}
		for j := range sub.rules {
			x := &sub.rules[j]
			w, ok, err := andMatch(r.when, x.when)
			if err != nil {
				errs = append(errs, fmt.Errorf("%s: %s: %w", pt.key, pt.file.File, err))
				break
			}
			if !ok {
				continue // a row the rule's conditions exclude
			}
			x.when = w
			out = append(out, *x)
		}
		out = append(out, rule[T]{when: r.when, row: missRow})
		tabs = append(tabs, sub.table)
		at = append(at, len(out)-1)
	}
	if len(errs) > 0 {
		return errors.Join(errs...)
	}
	whens := make([]match, len(out))
	for i := range out {
		whens[i] = out[i].when
	}
	v.rules = out
	for i, t := range tabs {
		v.rowTables = append(v.rowTables, rowTable{tab: t, whens: whens, closing: at[i]})
	}
	return nil
}

// rowMiss reports whether the rule a policy takes closes a rule's table
// (no row for it).
func (v Varying[T]) rowMiss(p Policy) bool {
	for i := range v.rules {
		if v.rules[i].when.matches(p) {
			return v.rules[i].row.isMiss()
		}
	}
	return false
}

// ruleRow is a rule's own table: pending, its from_table decoded and not
// yet read; miss, the closing rule after the table's rows.
type ruleRow struct {
	pending *pendingTable
	miss    bool
}

// missRow marks every closing rule.
var missRow = &ruleRow{miss: true}

func (x *ruleRow) isMiss() bool { return x != nil && x.miss }

func (x *ruleRow) table() *pendingTable {
	if x == nil {
		return nil
	}
	return x.pending
}

// rowTable is a rule's table, read, as TableMisses sees it: a record misses
// it when the first rule it matches is the table's closing rule.
type rowTable struct {
	tab     *rateTable
	whens   []match // the rule list's conditions, in order
	closing int     // the table's closing rule
}

func (t rowTable) rateTable() *rateTable { return t.tab }

func (t rowTable) matchesAny(p Policy) bool {
	for i, w := range t.whens {
		if w.matches(p) {
			return i != t.closing
		}
	}
	return true
}

// andMatch is the conditions of a and of b at once; ok false when no
// record can meet both. An error for a condition both give on a number
// attribute in different forms.
func andMatch(a, b match) (match, bool, error) {
	m := a
	if b.sex != nil {
		if a.sex != nil && *a.sex != *b.sex {
			return m, false, nil
		}
		m.sex = b.sex
	}
	if b.smoker != nil {
		if a.smoker != nil && *a.smoker != *b.smoker {
			return m, false, nil
		}
		m.smoker = b.smoker
	}
	if b.ageMax >= 0 {
		if a.ageMax < 0 {
			m.ageMin, m.ageMax = b.ageMin, b.ageMax
		} else {
			m.ageMin, m.ageMax = max(a.ageMin, b.ageMin), min(a.ageMax, b.ageMax)
			if m.ageMin > m.ageMax {
				return m, false, nil
			}
		}
	}
	var ok bool
	if m.plans, ok = both(a.plans, b.plans); !ok {
		return m, false, nil
	}
	if m.cohorts, ok = both(a.cohorts, b.cohorts); !ok {
		return m, false, nil
	}
	if m.classes, ok = both(a.classes, b.classes); !ok {
		return m, false, nil
	}
	if len(b.attrs) > 0 {
		m.attrs = map[string][]string{}
		for k, x := range a.attrs {
			m.attrs[k] = x
		}
		m.attrNums = map[string][]float64{}
		for k, x := range a.attrNums {
			m.attrNums[k] = x
		}
		for k, x := range b.attrs {
			if m.attrs[k], ok = both(a.attrs[k], x); !ok {
				return m, false, nil
			}
			if _, inA := a.attrs[k]; inA {
				m.attrNums[k] = slices.DeleteFunc(slices.Clone(a.attrNums[k]), func(f float64) bool { return !slices.Contains(b.attrNums[k], f) })
			} else if b.attrNums[k] != nil {
				m.attrNums[k] = b.attrNums[k]
			}
		}
	}
	if len(b.ranges) > 0 {
		m.ranges = map[string]numRange{}
		for k, g := range a.ranges {
			m.ranges[k] = g
		}
		for k, g := range b.ranges {
			if _, ok := a.attrs[k]; ok {
				return m, false, fmt.Errorf("%s is a condition of the rule and a number column of its table", k)
			}
			if h, ok := m.ranges[k]; ok {
				g = numRange{lo: math.Max(g.lo, h.lo), hi: math.Min(g.hi, h.hi)}
				if g.lo > g.hi {
					return m, false, nil
				}
			}
			m.ranges[k] = g
		}
	}
	for k := range a.ranges {
		if _, ok := b.attrs[k]; ok {
			return m, false, fmt.Errorf("%s is a range of the rule and a column of its table", k)
		}
	}
	return m, true, nil
}

// both is the values in a and in b (either alone when the other is empty:
// any value); ok false when both give values and share none.
func both[E comparable](a, b []E) ([]E, bool) {
	switch {
	case len(b) == 0:
		return a, true
	case len(a) == 0:
		return b, true
	}
	out := slices.DeleteFunc(slices.Clone(a), func(x E) bool { return !slices.Contains(b, x) })
	return out, len(out) > 0
}
