package assumptions

import (
	"errors"
	"fmt"
	"math"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/goccy/go-yaml/ast"
)

// Varying is an assumption that is either one value for every policy or a
// list of rules, each matching on policy attributes. In YAML:
//
//	key: 0.5                        # every policy
//
//	key:                            # first matching rule applies
//	  - {sex: male, issue_age: [0, 59], value: 0.4}
//	  - {plan: [A1, A2], smoker: smoker, value: 0.3}
//	  - {uw_class: [preferred, super_preferred], value: 0.25}
//	  - {mort_table: [SI, FU], value: 0.35}   # an in-force attribute
//	  - {value: 0.2}                  # everyone else
//
// A rule may set any of sex (male/female or M/F), issue_age ([min, max],
// inclusive), plan (one code or a list), uw_class (one class or a list),
// smoker (smoker or nonsmoker) and cohort (one or a list); keys it leaves out
// match every policy. Every other key is an in-force attribute the line's
// layout declares (attributes:), one value or a list, matched exactly as
// text. On an attribute the layout declares kind: number, the values
// compare as numbers (3 matches a cell holding 3.0), and a rule may give a
// range instead, inclusive at both ends:
//
//	key:
//	  - {qnq: {between: [3, 7]}, value: 0.9}   # 3 <= qnq <= 7
//	  - {qnq: {at_least: 8}, value: 0.8}       # also at_most: x
//	  - {value: 1.0}
//
// A blank cell never matches a range. A policy that matches no rule is an
// error, so a rule set never silently falls back to zero.
//
// A number can also be read from an in-force attribute, per record
// (from_inforce), for the whole assumption or in place of a rule's value,
// with a default for a blank cell:
//
//	key: {from_inforce: mort_adj, default: 1.0}
//	key:
//	  - {plan: A1, from_inforce: lapse_adj}
//	  - {value: 1.0}
//
// and any assumption whose values are one number or text can map an
// attribute's codes to values: one rule per code, then a catch-all to
// default (a code, or a value) when given:
//
//	key: {from_inforce: mort_table, codes: {GI: tables/gi.csv, SI: tables/si.csv}, default: SI}
//
// The same rule list and value forms vary an asset assumption by holding
// (HoldingRules, ForHolding; holding.go): rules on kind, rating, sector,
// portfolio and the holdings attributes, values read from_holdings. Only
// the matching differs; For's path is the policy's alone.
type Varying[T any] struct {
	name  string // YAML key, for error messages
	path  string // the key as decoded (the document path), for an assumption on in-force attributes whose name is not set
	rules []rule[T]
	// rowTables are the rules' own tables, read (rowtable.go): for the
	// records each has no row for (TableMisses).
	rowTables []rowTable
	// conv turns a number read from an in-force attribute (from_inforce)
	// into the assumption's value: the loader's conversions (MapVarying)
	// and checks (Validate), in order. nil is the number itself (T is
	// float64: the loader allows from_inforce on nothing else).
	conv func(float64) (T, error)
	// codesOf is the attribute a rule set made from codes reads, for the
	// error when a code has no rule; "" otherwise.
	codesOf string
	// pending is an operator (or a chain of them) the file merged over an
	// absent base ({times: x}; yamlx operators.go), for the loader's
	// default step (orDefault); nil otherwise.
	pending *pendingOps
	// holdings is set for rules on asset holdings (HoldingRules): their
	// conditions match a Holding (ForHolding), their reads are
	// from_holdings, and a policy key is an error. Fixed when decoded.
	holdings bool
	// blankUnset: a blank in-force attribute read with no default means
	// the value is not given (Given), not an error, also in the record's
	// check (checkPolicy). Set by BlankUnset.
	blankUnset bool
	// unmatchedBlank: a policy no rule matches runs at the key's blank
	// meaning (blank), not an error (a part of the premium load split at
	// target: blankWhenUnmatched).
	unmatchedBlank bool
	// fromTable is a from_table decoded and not yet read (resolveTables,
	// ratetable.go); nil otherwise.
	fromTable *pendingTable
	// table is the rate table the rules were built from (ratetable.go),
	// for the tally of the records it has no row for; nil otherwise.
	table *rateTable
	// blank is the key's blank meaning, the value a record a table has no
	// row for runs at (TB D10): what the loader gives with the key left
	// out (optional's default); nil is T's zero (a key read with given).
	blank *T
}

// pendingOps are the operators a key's file applies to a base that does not
// set the key. The loader applies them to the key's default (orDefault),
// once, through any copy of the Varying; a key whose loader has no default
// is left with them unused, an error (unusedOperators).
type pendingOps struct {
	key  string
	ops  []yamlx.Op
	used bool
	note string // the run log's line, once used
}

type rule[T any] struct {
	when  match
	value T // a from_inforce rule's default, when it has one
	// from is the attribute a from_inforce rule reads the value from; ""
	// for a rule with a value.
	from       string
	hasDefault bool
	// tkind is a list table by calendar or projection year's kind (beside
	// tfirst below; kept here, beside hasDefault, so the rule packs in 256
	// bytes).
	tkind      uint8
	blankValue bool // a missing or null rule value, distinct from explicit zero
	// blankMeant: the rule's value is the key's blank meaning, put there
	// by the loader (blankDefault) for a rule with no value or a read with
	// no default: never refused by the key's checks (Validate).
	blankMeant bool
	// leaves are the block's numbers read from in-force attributes
	// (blockleaves.go), and read the policy's value made from them: value
	// (the block with the leaves' defaults) with each leaf set, through
	// the loader's conversions and checks. Both nil for any other rule.
	leaves []leafRead
	read   func(Policy) (T, error)
	// ages is the value by issue age of a table read along attained age
	// (tableindex.go): each issue age's list by policy year, built when
	// the table loads and shared by the policies of that age; nil for
	// any other rule. value is issue age 0's. With tkind set, it is the
	// views of a table by calendar or projection year read at the
	// anniversary (anniversaryViews, TB1c), by the row of the policy's
	// first anniversary; value starts at the table's first row.
	ages []T
	// tkind and tfirst are a list table by calendar or projection year's
	// kind and first year (value its rows by year from it), which
	// ListIndexFor places for each policy (or, with ages, which picks the
	// policy's view); 0 for any other rule.
	tfirst int
	grid   *gridIndex // a table by two indexes read month by month; nil otherwise
	// row is a rule's own table (TB2a, rowtable.go): its from_table
	// pending, or the closing rule after its rows; nil for any other rule.
	row *ruleRow
}

// match is the policy attributes a rule applies to.
type match struct {
	sex            *Sex
	ageMin, ageMax int // inclusive; ageMax < 0 means any age
	plans          []string
	classes        []UWClass
	smoker         *SmokerStatus
	cohorts        []string
	attrs          map[string][]string // in-force attributes: name -> values; a holding rule's keys and holdings attributes (matchesHolding)
	// attrNums are attrs' values that are numbers, by attribute, compared
	// with a number attribute's cell (Policy.Numbers).
	attrNums map[string][]float64
	ranges   map[string]numRange // in-force number attributes matched on a range
}

// numRange is a rule's range on a number attribute: lo <= the cell <= hi,
// an open end infinite.
type numRange struct{ lo, hi float64 }

// contains reports whether a cell, as text, is a number in the range; a
// blank cell, or one not a number, is not.
func (g numRange) contains(cell string) bool {
	x, err := yamlx.ParseFinite(strings.TrimSpace(cell))
	return err == nil && x >= g.lo && x <= g.hi
}

var matchAll = match{ageMax: -1}

func (m match) matches(p Policy) bool {
	if !((m.sex == nil || *m.sex == p.Sex) &&
		(m.ageMax < 0 || (p.IssueAge >= m.ageMin && p.IssueAge <= m.ageMax)) &&
		(len(m.plans) == 0 || slices.Contains(m.plans, p.PlanCode)) &&
		(len(m.classes) == 0 || slices.Contains(m.classes, p.UWClass)) &&
		(m.smoker == nil || *m.smoker == p.Smoker) &&
		(len(m.cohorts) == 0 || slices.Contains(m.cohorts, p.Cohort))) {
		return false
	}
	for a, vals := range m.attrs {
		cell := p.Attrs[a]
		if slices.Contains(vals, cell) {
			continue
		}
		if !slices.Contains(p.Numbers, a) {
			return false
		}
		x, err := yamlx.ParseFinite(strings.TrimSpace(cell))
		if err != nil || !slices.Contains(m.attrNums[a], x) {
			return false
		}
	}
	for a, g := range m.ranges {
		if !g.contains(p.Attrs[a]) {
			return false
		}
	}
	return true
}

func (m match) isAll() bool {
	return m.sex == nil && m.ageMax < 0 && len(m.plans) == 0 && len(m.classes) == 0 && m.smoker == nil && len(m.cohorts) == 0 && len(m.attrs) == 0 && len(m.ranges) == 0
}

// matchesHolding is matches for a holding rule, whose conditions are all in
// attrs: the holding keys (kind, rating, sector, portfolio) and the
// holdings attributes. The policy fields are never set on one (decodeRule).
func (m match) matchesHolding(h Holding) bool {
	for a, vals := range m.attrs {
		if !slices.Contains(vals, h.field(a)) {
			return false
		}
	}
	return true
}

// Flat returns an assumption with the same value for every policy.
func Flat[T any](v T) Varying[T] {
	return Varying[T]{rules: []rule[T]{{when: matchAll, value: v}}}
}

// key is the assumption's YAML key for messages: its name, else the key it
// was decoded at.
func (v Varying[T]) key() string {
	if v.name != "" {
		return v.name
	}
	return v.path
}

// Key is the assumption's YAML key for messages (key): what a keyed
// table's error names as its input (SelectUltimateTable.For).
func (v Varying[T]) Key() string { return v.key() }

// For returns the value for a policy: the first rule that matches it. The
// zero Varying (no rules, as built in code rather than loaded) gives T's zero
// value; a loaded rule list always has at least one rule. A from_inforce
// rule reads the policy's attribute: a blank one takes the rule's default
// (an error without one), and a number goes through the loader's
// conversions and checks.
func (v Varying[T]) For(p Policy) (T, error) { return v.ForFrom(p, 0) }

// ForFrom is For for a list whose first value is not policy year 1's: from
// is the policy month its first value applies from (12 for a list from
// policy year 2, a trail commission; the level term's months for a list by
// post-level year). A table along attained age, calendar year or
// projection year reads each value at that value's own policy year (its
// first at policy month from, then a year apart), so the list keeps its
// offset. A list typed in the YAML keeps its own positions, and so does a
// table by policy year alone (its policy year 1 is the list's first value)
// but on a list by post-level year: there a table's post_level_year counts
// from the end of the level term, as a typed list does, and its policy_year
// is the policy's own year.
func (v Varying[T]) ForFrom(p Policy, from int) (T, error) {
	var zero T
	if len(v.rules) == 0 {
		return zero, nil
	}
	for _, r := range v.rules {
		if !r.when.matches(p) {
			continue
		}
		if r.row.isMiss() || r.row.isLeft() { // a rule's table has no row: the key's blank meaning (TB D10)
			return v.blankValue(), nil
		}
		if r.row.isStop() { // the base's rules have none for it
			v.codesOf = r.row.codes
			break
		}
		if r.ages != nil { // chosen once per policy: its issue age's view (TB1a)
			if r.tkind == byIssueAge {
				return ageView(r.ages, p.IssueAge), nil
			}
			if r.tkind != byPolicyYear { // or its first anniversary's, by calendar or projection year (TB1c)
				return r.ages[anniversaryView(r.tkind, r.tfirst, len(r.ages), p, from)], nil
			}
			return ageView(r.ages, p.IssueAge+from/12), nil // the attained age at its first value
		}
		if g := r.grid; g != nil && g.anniversary { // two indexes read at the anniversary: the policy's list (TB1c)
			out := r.value
			if setAnniversaryList(&out, g.anniversaryList(p, from)) {
				return out, nil
			}
			return zero, fmt.Errorf("%s: a table by two indexes is read here as a list by policy year only", v.key())
		}
		if r.read != nil {
			t, err := r.read(p)
			if err != nil {
				return zero, fmt.Errorf("%s: %w", v.key(), err)
			}
			return t, nil
		}
		if r.from == "" {
			return r.value, nil
		}
		s := p.Attrs[r.from]
		if s == "" {
			if r.hasDefault {
				return r.value, nil
			}
			return zero, fmt.Errorf("%s: in-force attribute %s is blank, and from_inforce has no default", v.key(), r.from)
		}
		x, err := yamlx.ParseFinite(s)
		if err != nil {
			return zero, fmt.Errorf("%s: in-force attribute %s = %q is not a %s", v.key(), r.from, s, yamlx.Number(err))
		}
		t, err := v.convert(x)
		if err != nil {
			return zero, fmt.Errorf("%s: in-force attribute %s = %q: %w", v.key(), r.from, s, err)
		}
		return t, nil
	}
	if v.codesOf != "" {
		return zero, fmt.Errorf("%s: in-force attribute %s = %q is not in codes, and there is no default", v.key(), v.codesOf, p.Attrs[v.codesOf])
	}
	if v.table != nil { // no row: the key's blank meaning (TB D10), tallied by TableMisses
		return v.blankValue(), nil
	}
	if v.unmatchedBlank {
		return v.blankValue(), nil
	}
	return zero, fmt.Errorf("%s: no rule matches %v", v.key(), p)
}

// blankWhenUnmatched makes a policy no rule matches run at def, the key's
// blank meaning, as a blank never stops a run (a premium load part: a
// rule list giving some policies a part, the others none).
func (v *Varying[T]) blankWhenUnmatched(def T) {
	v.unmatchedBlank, v.blank = true, &def
}

// unmatched reports whether rules are given and none matches p (and no
// table or codes give p a value): for p the key is as left out.
func (v Varying[T]) unmatched(p Policy) bool {
	if len(v.rules) == 0 || v.table != nil || v.codesOf != "" {
		return false
	}
	for i := range v.rules {
		if v.rules[i].when.matches(p) {
			return v.rules[i].row.isStop()
		}
	}
	return true
}

// BlankUnset is the assumption with a blank in-force attribute read with
// no default taken as not given (Given), in the record's check too.
func (v Varying[T]) BlankUnset() Varying[T] {
	v.blankUnset = true
	return v
}

// Given is For for an assumption whose blank is a value of its own (a
// secondary guarantee's opening, rebuilt when not given): nil when the
// assumption is unset (the zero Varying), gives the policy no value
// (asLeftOut), or the rule matching it reads a blank in-force attribute and
// has no default; else the value.
func (v Varying[T]) Given(p Policy) (*T, error) {
	if len(v.rules) == 0 {
		return nil, nil
	}
	for _, r := range v.rules {
		if !r.when.matches(p) {
			continue
		}
		if r.from != "" && r.read == nil && !r.hasDefault && p.Attrs[r.from] == "" {
			return nil, nil
		}
		break
	}
	if v.blank == nil && v.asLeftOut(p) {
		return nil, nil // a rule with no value, or no table row: as the key left out (TB D10)
	}
	t, err := v.For(p)
	if err != nil {
		return nil, err
	}
	return &t, nil
}

// noValueFor reports whether the rule p matches is one with no value (a
// rule written without value, or with value: null, and no read of its
// own; blankDefault keeps it known as such, blankMeant): for p the key is
// as left out, its own blank meaning. A rule that gives a value, the
// blank's own number among them, is that value.
func (v Varying[T]) noValueFor(p Policy) bool {
	for i := range v.rules {
		if r := &v.rules[i]; r.when.matches(p) {
			return (r.blankValue || r.blankMeant) && r.from == "" && r.row == nil && r.read == nil && r.ages == nil && r.grid == nil && r.leaves == nil
		}
	}
	return false
}

// asLeftOut reports whether p runs as with the key left out, on a key
// whose blank is another input's value or none rather than a number: its
// rule has no value (noValueFor), or the table read, the key's or its
// rule's own, has no row for p (TB D10), or a sensitivity leaves p to a base
// without the key (leftOutFor). Not one whose blank is a number an operator
// scaled: that number is p's value.
func (v Varying[T]) asLeftOut(p Policy) bool {
	return v.leftOutFor(p) || v.noValueFor(p) || v.rowMiss(p) || v.table != nil && !v.table.blankScaled && !v.matchesAny(p)
}

// blankRulesAs gives each rule with no value def, the key's blank meaning
// where the zero of T is not (a list by policy year's: an empty list is
// none, the key left out is a rate of 0), kept known as a rule with no
// value (blankMeant).
func (v *Varying[T]) blankRulesAs(def T) {
	for i := range v.rules {
		if r := &v.rules[i]; r.blankValue && r.from == "" && r.row == nil && r.read == nil && r.ages == nil && r.grid == nil && r.leaves == nil {
			r.value, r.blankValue, r.blankMeant = def, false, true
		}
	}
}

// blankReadsAs is blankRulesAs for the reads: a record whose in-force cell
// is blank, where the file gives no default, and one a table has no row for
// take def. Called after optional, which gives them the list left out.
func (v *Varying[T]) blankReadsAs(def T) {
	for i := range v.rules {
		if r := &v.rules[i]; r.from != "" && r.blankMeant {
			r.value = def
		}
	}
	v.setBlank(def)
}

// NoValueFor is noValueFor for a key read outside this package (a treaty's
// share: a rule with no value is the share as left out, all of its layer).
func (v Varying[T]) NoValueFor(p Policy) bool { return v.noValueFor(p) }

// HasNoValue reports whether some rule has no value (noValueFor).
func (v Varying[T]) HasNoValue() bool {
	for i := range v.rules {
		if r := &v.rules[i]; (r.blankValue || r.blankMeant) && r.from == "" && r.row == nil && r.read == nil && r.ages == nil && r.grid == nil && r.leaves == nil {
			return true
		}
	}
	return false
}

// blankValue is the key's blank meaning (blank), the value of a record a
// table has no row for.
func (v Varying[T]) blankValue() T {
	if v.blank != nil {
		return *v.blank
	}
	var zero T
	return zero
}

// plain is the value of a rule list that is one value for every policy (a
// plain value, or Flat): what For gives each policy, without its rule loop.
// ok is false for any other list.
func (v *Varying[T]) plain() (x T, ok bool) {
	if len(v.rules) != 1 || v.table != nil || v.fromTable != nil || len(v.rowTables) > 0 {
		return x, false
	}
	r := &v.rules[0]
	if !r.when.isAll() || len(r.when.attrNums) > 0 || r.row != nil || r.ages != nil || r.grid != nil || r.read != nil || r.leaves != nil || r.from != "" {
		return x, false
	}
	return r.value, true
}

// forBlank is For, with def for a record a table has no row for when the
// key's blank meaning is given at the read (scalarFor's 1) rather than by
// the loader (blank).
func (v Varying[T]) forBlank(p Policy, def T) (T, error) {
	if v.table != nil && v.blank == nil && !v.matchesAny(p) {
		return def, nil
	}
	if v.blank == nil && v.rowMiss(p) {
		return def, nil
	}
	return v.For(p)
}

// setBlank records the key's blank meaning, for a key built from a table
// (TB D10); nothing for any other key.
func (v *Varying[T]) setBlank(def T) {
	if v.table != nil && !v.table.blankScaled || len(v.rowTables) > 0 {
		if x, ok := any(def).(float64); ok && v.table != nil && len(v.table.ops) > 0 && blankFrom(v.path) {
			def = any(yamlx.ApplyOps(x, v.table.ops)).(T)
		}
		v.blank = &def
	}
}

// ForHolding returns the value for an asset holding: the first rule that
// matches it, as For does for a policy, on rules decoded for holdings
// (HoldingRules). A from_holdings rule reads the holding's attribute. A
// single value (Flat, or a plain value) is the value for every holding;
// rules on policies are an error.
func (v Varying[T]) ForHolding(h Holding) (T, error) {
	var zero T
	if len(v.rules) == 0 {
		return zero, nil
	}
	if !v.holdings && !v.IsFlat() {
		return zero, fmt.Errorf("%s: its rules match policies, not holdings", v.key())
	}
	for _, r := range v.rules {
		if !r.when.matchesHolding(h) {
			continue
		}
		if r.holdingLeftOut() {
			return v.blankValue(), nil
		}
		if r.row.isStop() { // the base's rules have none for it
			v.codesOf = r.row.codes
			break
		}
		if r.from == "" {
			return r.value, nil
		}
		s := h.Attrs[r.from]
		if s == "" {
			if r.hasDefault {
				return r.value, nil
			}
			return zero, fmt.Errorf("%s: %s: holdings attribute %s is blank, and from_holdings has no default", v.key(), h.where(), r.from)
		}
		x, err := yamlx.ParseFinite(s)
		if err != nil {
			return zero, fmt.Errorf("%s: %s: holdings attribute %s = %q is not a %s", v.key(), h.where(), r.from, s, yamlx.Number(err))
		}
		t, err := v.convert(x)
		if err != nil {
			return zero, fmt.Errorf("%s: %s: holdings attribute %s = %q: %w", v.key(), h.where(), r.from, s, err)
		}
		return t, nil
	}
	if v.codesOf != "" {
		return zero, fmt.Errorf("%s: %s: %s = %q is not in codes, and there is no default", v.key(), h.where(), v.codesOf, h.field(v.codesOf))
	}
	return zero, fmt.Errorf("%s: no rule matches %v", v.key(), h)
}

// convert is a number read from an attribute as the assumption's value.
func (v Varying[T]) convert(x float64) (T, error) {
	if v.conv != nil {
		return v.conv(x)
	}
	var zero T
	if n, ok := any(zero).(interface{ FromNumber(float64) (T, error) }); ok {
		return n.FromNumber(x) // a value type with its own check of a number (assets' sale_priority tier)
	}
	t, ok := any(x).(T)
	if !ok {
		// A list by policy year (UI03): the column's number for every year.
		if l, ok := any([]float64{x}).(T); ok {
			return l, nil
		}
		return t, errors.New("takes no number from the in-force file") // the loader allows from_inforce only on a number
	}
	return t, nil
}

// Values returns every value the assumption can take that the file gives,
// in rule order: each rule's value, and a from_inforce rule's default (the
// values it reads from the in-force file are checked per record: Validate).
// A block whose numbers read the in-force file gives its value with the
// leaves' defaults (0 for a leaf without one: its shape, for the checks on
// what the block holds; Validate checks only blocks whose every leaf has a
// default).
func (v Varying[T]) Values() []T {
	out := make([]T, 0, len(v.rules))
	for _, r := range v.rules {
		if !r.hasValue() {
			continue
		}
		out = append(out, r.value)
	}
	return out
}

// CompleteValues is Values without the blocks holding 0 (or no list) in
// place of a number only the records or a table give (placeholder): the
// values a check on a whole block can read before any policy is known.
func (v Varying[T]) CompleteValues() []T {
	out := make([]T, 0, len(v.rules))
	for _, r := range v.rules {
		if r.hasValue() && !r.placeholder() {
			out = append(out, r.value)
		}
	}
	return out
}

// hasValue reports whether the rule has a value the file gives: not a
// from_inforce read without a default.
func (r rule[T]) hasValue() bool {
	return !r.row.isMiss() && !r.row.isStop() && !r.row.isLeft() && !(r.from != "" && !r.hasDefault)
}

// placeholder reports whether the rule's value is a block with a leaf read
// from the in-force file without a default, which holds 0 in its place:
// a shape, not a value any record takes.
func (r rule[T]) placeholder() bool { return !allDefaults(r.leaves) }

// IsSet reports whether the assumption has rules (the zero Varying has
// none).
func (v Varying[T]) IsSet() bool { return len(v.rules) > 0 }

// IsFlat reports whether the assumption is a single value for every policy.
func (v Varying[T]) IsFlat() bool {
	return len(v.rules) == 1 && v.rules[0].when.isAll() && v.rules[0].from == "" && v.rules[0].read == nil && v.rules[0].ages == nil && v.rules[0].tkind == byPolicyYear && v.rules[0].grid == nil
}

// Source is where the assumption's value comes from per policy, for its
// words: one in-force attribute (Column, a rule list of one rule that
// reads one for every policy), a table (Table, a value or a rule read
// from one: its file, also while the file is still to be read), else rules
// (Rules, matching on Fields). The zero ReadSource for one value for every
// policy, or none. A default is given for a value that is a number, or a
// list by policy year of one number or none (0).
func (v Varying[T]) Source() ReadSource {
	if v.fromTable != nil {
		return ReadSource{Table: v.fromTable.file.File}
	}
	if !v.IsSet() || v.IsFlat() {
		return ReadSource{}
	}
	if v.table != nil {
		return ReadSource{Table: v.table.file}
	}
	if len(v.rules) == 1 && v.rules[0].when.isAll() {
		r := v.rules[0]
		if r.from != "" && r.read == nil && v.codesOf == "" {
			s := ReadSource{Column: r.from}
			if x, ok := defaultNumber(r.value); ok && r.hasDefault {
				s.Default, s.HasDefault = x, true
			}
			return s
		}
	}
	return ReadSource{Rules: true, Fields: v.Attributes()}
}

// defaultNumber is a read's default as the one number it is, for its words;
// ok false for a value that is not one number.
func defaultNumber(v any) (x float64, ok bool) {
	switch d := v.(type) {
	case float64:
		return d, true
	case []float64:
		switch len(d) {
		case 0:
			return 0, true
		case 1:
			return d[0], true
		}
	}
	return 0, false
}

// ReadsInforce reports whether a rule reads its value from an in-force
// attribute (from_inforce).
func (v Varying[T]) ReadsInforce() bool {
	return slices.ContainsFunc(v.rules, func(r rule[T]) bool { return r.from != "" || r.read != nil })
}

// rename rewrites the assumption's key in its messages with f: its name
// and path, and the errors of the checks it runs on each value read from an
// in-force attribute (Validate), which name the key as its loader wrote it.
func (v *Varying[T]) rename(f func(string) string) {
	v.name, v.path = f(v.name), f(v.path)
	if v.table != nil {
		t := *v.table
		t.key = f(t.key)
		v.table = &t
	}
	wrap := func(err error) error {
		if err == nil {
			return nil
		}
		return renamedError{msg: f(err.Error()), err: err}
	}
	if conv := v.conv; conv != nil {
		v.conv = func(x float64) (T, error) {
			t, err := conv(x)
			return t, wrap(err)
		}
	}
	if slices.ContainsFunc(v.rules, func(r rule[T]) bool { return r.read != nil }) {
		v.rules = slices.Clone(v.rules) // a copy of the Varying keeps its own reads
		for i, r := range v.rules {
			if read := r.read; read != nil {
				v.rules[i].read = func(p Policy) (T, error) {
					t, err := read(p)
					return t, wrap(err)
				}
			}
		}
	}
}

// renamedError is an error with its message rewritten (rename), still
// wrapping the original.
type renamedError struct {
	msg string
	err error
}

func (e renamedError) Error() string { return e.msg }
func (e renamedError) Unwrap() error { return e.err }

// Validate runs check on every value the file gives (Values) and returns
// the failures; it also keeps check, to run on each value read from an
// in-force attribute (from_inforce), so that a record's value fails the
// same check (a record error).
func (v *Varying[T]) Validate(check func(T) error) []error {
	var errs []error
	for _, r := range v.rules {
		if !r.hasValue() || r.placeholder() || r.blankMeant || v.holdings && r.holdingLeftOut() {
			continue
		}
		if r.ages != nil { // every issue age's view (a 2-D table's differ)
			errs = append(errs, checkAges(r.ages, check)...)
			continue
		}
		if err := check(r.value); err != nil {
			errs = append(errs, err)
		}
	}
	if slices.ContainsFunc(v.rules, func(r rule[T]) bool { return r.read != nil }) {
		v.rules = slices.Clone(v.rules) // a copy of the Varying keeps its own reads
		for i, r := range v.rules {
			if r.read == nil {
				continue
			}
			read := r.read
			v.rules[i].read = func(p Policy) (T, error) {
				t, err := read(p)
				if err != nil {
					return t, err
				}
				if err := check(t); err != nil {
					return t, fmt.Errorf("%s: %w", leafNote(r.leaves, p), err)
				}
				return t, nil
			}
		}
	}
	if v.ReadsInforce() {
		prev := Varying[T]{conv: v.conv}
		v.conv = func(x float64) (T, error) {
			t, err := prev.convert(x)
			if err == nil {
				err = check(t)
			}
			return t, err
		}
	}
	return errs
}

// mapVarying converts each rule's value with f, keeping the rules. Errors
// name the rule they came from when there is more than one. A from_inforce
// rule without a default has no value to convert: f applies to each value
// read for it instead.
func mapVarying[T, U any](v Varying[T], f func(T) (U, error)) (Varying[U], error) {
	out := Varying[U]{name: v.name, path: v.path, codesOf: v.codesOf, holdings: v.holdings, fromTable: v.fromTable, table: v.table, rowTables: v.rowTables, rules: make([]rule[U], len(v.rules))}
	if v.blank != nil { // the blank meaning converted as the values are; dropped if it does not convert
		if u, err := f(*v.blank); err == nil {
			out.blank = &u
		}
	}
	var errs []error
	for i, r := range v.rules {
		out.rules[i] = rule[U]{when: r.when, from: r.from, hasDefault: r.hasDefault, leaves: r.leaves, tkind: r.tkind, tfirst: r.tfirst, grid: r.grid, row: r.row, blankValue: r.blankValue, blankMeant: r.blankMeant}
		if r.read != nil {
			read, leaves := r.read, r.leaves
			out.rules[i].read = func(p Policy) (U, error) {
				t, err := read(p)
				if err != nil {
					var zero U
					return zero, err
				}
				u, err := f(t)
				if err != nil {
					return u, fmt.Errorf("%s: %w", leafNote(leaves, p), err)
				}
				return u, nil
			}
		}
		if !r.hasValue() {
			continue
		}
		u, err := f(r.value)
		if g := r.grid; err == nil && g != nil && g.anniversary { // For builds each policy's list from the rows (anniversaryList)
			if xs, list := any(u).([]float64); list && len(xs) == len(g.rows) {
				h := *g
				h.rows = xs // the rows as converted
				out.rules[i].grid = &h
			} else if !setAnniversaryList(&u, nil) {
				err = errors.New("a table by two indexes is read here as a list by policy year only")
			}
		}
		if err == nil && r.ages != nil {
			out.rules[i].ages, err = mapAges(r.ages, f)
		}
		if r.placeholder() {
			err = nil // checked per record (read)
		}
		if err != nil {
			if len(v.rules) > 1 {
				err = fmt.Errorf("rule %d: %w", i+1, err)
			}
			errs = append(errs, err)
		}
		out.rules[i].value = u
	}
	if v.ReadsInforce() {
		out.conv = func(x float64) (U, error) {
			t, err := v.convert(x)
			if err != nil {
				var zero U
				return zero, err
			}
			return f(t)
		}
	}
	return out, errors.Join(errs...)
}

// mapGiven is mapVarying for a key whose blank is none: a rule with no
// value gives its policies the zero U, as the key left out does, where f
// refuses an empty value. With no rule that has one, the key is left out.
func mapGiven[T, U any](v Varying[T], f func(T) (U, error)) (Varying[U], error) {
	given := v
	given.rules = slices.DeleteFunc(slices.Clone(v.rules), func(r rule[T]) bool { return r.blankValue })
	switch len(given.rules) {
	case len(v.rules):
		return mapVarying(v, f)
	case 0:
		return Varying[U]{name: v.name, path: v.path}, nil
	}
	out, err := mapVarying(given, f)
	for i, r := range v.rules {
		if r.blankValue {
			out.rules = slices.Insert(out.rules, i, rule[U]{when: r.when, blankValue: true})
		}
	}
	return out, err
}

// Rule keys: the built-in policy attributes and the keys of a value. Every
// other key in a rule is an in-force attribute. A rule on holdings
// (HoldingRules) matches the holding keys instead, and reads from_holdings.
var (
	builtinRuleKeys = []string{"sex", "issue_age", "plan", "uw_class", "smoker", "cohort"}
	valueRuleKeys   = []string{"value", "from_inforce", "codes", "default", yamlx.ApplyKey, yamlx.FromBaseKey}
	holdingRuleKeys = []string{"kind", "rating", "sector", "portfolio", "statement_schedule"}
)

// ruleWord is a rule condition's value in one spelling, as decodeRule reads
// it, for the rules a file leaves to its base (yamlx rulelinks.go). Any
// other key's value is its text, as match.matches compares it.
func ruleWord(key, text string) string {
	switch key {
	case "sex":
		if x, err := ParseSex(text); err == nil {
			return x.String()
		}
	case "smoker":
		if x, err := ParseSmokerStatus(text); err == nil {
			return string(x)
		}
	case "uw_class":
		if x, err := ParseUWClass(text); err == nil {
			return string(x)
		}
	}
	return text
}

// The keys a rule reads a value from, for policies and for holdings.
const (
	fromInforceKey  = "from_inforce"
	fromHoldingsKey = "from_holdings"
)

// ReservedRuleKeys are the keys a rule reads itself, which an in-force
// attribute cannot be named.
func ReservedRuleKeys() []string { return append(slices.Clone(builtinRuleKeys), valueRuleKeys...) }

// BuiltinRuleKeys are the built-in policy characteristics a rule matches
// on, by rule key, in rule order (a copy).
func BuiltinRuleKeys() []string { return slices.Clone(builtinRuleKeys) }

// BuiltinRuleFields are the same characteristics by in-force field, in the
// same order as BuiltinRuleKeys (a copy).
func BuiltinRuleFields() []string { return slices.Clone(builtinFields) }

// HoldingRuleKeys are the holding keys a rule on holdings (HoldingRules)
// matches on, in rule order (a copy).
func HoldingRuleKeys() []string { return slices.Clone(holdingRuleKeys) }

// structureColumns are the tag columns structure reserves (VB01_2c): an
// attribute cannot be named one. The field itself is segment on holdings
// and block on in-force; entity follows from block or segment.
var structureColumns = []string{"segment", "block", "entity"}

var attributeName = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

// ReservedHoldingRuleKeys are the keys a holding rule reads itself, which a
// holdings attribute cannot be named: the holding keys and the keys of a
// value.
func ReservedHoldingRuleKeys() []string {
	return append(slices.Clone(holdingRuleKeys), "value", fromHoldingsKey, "codes", "default", yamlx.ApplyKey)
}

// CheckAttributeName checks an in-force attribute's name: lower snake case
// and not a reserved rule key, nor a holding rule's key (a policy rule
// naming one is an error).
func CheckAttributeName(name string) error {
	if !attributeName.MatchString(name) {
		return fmt.Errorf("attribute name %q must be lower snake case (a-z, 0-9 and _, starting with a letter)", name)
	}
	if slices.Contains(structureColumns, name) {
		return fmt.Errorf("attribute name %q is a reserved column: block, entity and segment are the structure's (VB01_2c)", name)
	}
	if slices.Contains(ReservedRuleKeys(), name) {
		return fmt.Errorf("attribute name %q is a reserved rule key (%s)", name, strings.Join(ReservedRuleKeys(), ", "))
	}
	if slices.Contains(holdingRuleKeys, name) || name == fromHoldingsKey {
		return fmt.Errorf("attribute name %q is a holding rule's key (%s, %s)", name, strings.Join(holdingRuleKeys, ", "), fromHoldingsKey)
	}
	return nil
}

// CheckHoldingAttributeName checks a holdings attribute's name: lower snake
// case, not a reserved holding rule key, nor a policy rule's key (a holding
// rule naming one is an error).
func CheckHoldingAttributeName(name string) error {
	if !attributeName.MatchString(name) {
		return fmt.Errorf("attribute name %q must be lower snake case (a-z, 0-9 and _, starting with a letter)", name)
	}
	if slices.Contains(structureColumns, name) {
		return fmt.Errorf("attribute name %q is a reserved column: map it as the Segment field", name)
	}
	if slices.Contains(ReservedHoldingRuleKeys(), name) {
		return fmt.Errorf("attribute name %q is a reserved rule key (%s)", name, strings.Join(ReservedHoldingRuleKeys(), ", "))
	}
	if slices.Contains(builtinRuleKeys, name) || name == fromInforceKey {
		return fmt.Errorf("attribute name %q is a policy rule's key (%s, %s)", name, strings.Join(builtinRuleKeys, ", "), fromInforceKey)
	}
	return nil
}

// readKey is the key a rule reads a value from: from_inforce, or
// from_holdings for rules on holdings.
func (v *Varying[T]) readKey() string {
	if v.holdings {
		return fromHoldingsKey
	}
	return fromInforceKey
}

// fileWord names the file a read's cell is in, for messages.
func (v *Varying[T]) fileWord() string {
	if v.holdings {
		return "holdings"
	}
	return "in-force"
}

// subjects names what the rules match, for messages.
func (v *Varying[T]) subjects() string {
	if v.holdings {
		return "holdings"
	}
	return "policies"
}

// checkReadName checks the attribute a from_inforce (from_holdings) read
// names.
func (v *Varying[T]) checkReadName(name string) error {
	if v.holdings {
		return CheckHoldingAttributeName(name)
	}
	return CheckAttributeName(name)
}

// wrongSubject is the error for a rule key of the other subject: a policy
// key in a holding rule, or a holding key in a policy rule; nil for any
// other key.
func (v *Varying[T]) wrongSubject(k string) error {
	switch {
	case v.holdings && (slices.Contains(builtinRuleKeys, k) || k == fromInforceKey):
		return fmt.Errorf("%s is a policy field; holding rules match kind, rating, sector, portfolio, statement_schedule or a holdings attribute (and read %s)", k, fromHoldingsKey)
	case !v.holdings && (slices.Contains(holdingRuleKeys, k) || k == fromHoldingsKey):
		return fmt.Errorf("%s is a holding field; policy rules match sex, issue_age, plan, uw_class, smoker, cohort or an in-force attribute (and read %s)", k, fromInforceKey)
	}
	return nil
}

// deferred is one value of a rule, decoded later into its key's type (so
// that the keys a rule holds can be read first; errors keep their place in
// the file).
type deferred struct{ un func(any) error }

func (d *deferred) UnmarshalYAML(un func(any) error) error {
	d.un = wholeNumbers(un)
	return nil
}

// wholeNumbers wraps a decoder callback so that a fraction decoded into a
// whole-number field (an issue age of 30.5, a base year of 2017.5) is an
// error at its key, not silently dropped: the callback bypasses yamlx.Decode's
// check.
func wholeNumbers(un func(any) error) func(any) error {
	return func(x any) error {
		if err := un(x); err != nil {
			return err
		}
		if _, ok := x.(*nodeOf); ok {
			return nil
		}
		var n nodeOf
		if un(&n) != nil {
			return nil
		}
		if err := yamlx.WholeNumbersAt(n.n, x); err != nil {
			return err
		}
		return yamlx.BlankItemsAt(n.n, x)
	}
}

// nodeOf captures the node a value was decoded from, for its path.
type nodeOf struct{ n ast.Node }

func (x *nodeOf) UnmarshalYAML(n ast.Node) error {
	x.n = n
	return nil
}

// UnmarshalYAML accepts a plain value, a list of rules, or a mapping with
// from_inforce (the whole assumption read from an in-force attribute, or
// its codes mapped to values).
func (v *Varying[T]) UnmarshalYAML(unmarshal func(any) error) error {
	err := v.decode(wholeNumbers(unmarshal))
	for i := range v.rules {
		for _, l := range v.rules[i].leaves {
			if l.rules && l.table.ruleTablePending() { // its own blank, for the operators over the tables its rules name
				l.table.path = v.path + "." + l.key
				if l.idle { // no number to reach: left out
					l.table.path = ""
				}
			}
		}
	}
	if v.fromTable == nil && !v.hasRowTable() && len(v.attributeUses()) == 0 && len(v.builtinNames()) == 0 {
		v.path = "" // kept only to name an assumption on attributes or characteristics (and so a basis read twice compares equal)
	}
	return err
}

func (v *Varying[T]) decode(unmarshal func(any) error) error {
	var node nodeOf
	if err := unmarshal(&node); err == nil && node.n != nil {
		v.path = strings.TrimPrefix(node.n.GetPath(), "$.")
	}
	var raw any
	if err := unmarshal(&raw); err != nil {
		return err
	}
	if m, ok := raw.(map[string]any); ok {
		if _, table := m[fromTableKey]; table {
			return v.decodeFromTable(m)
		}
		_, inforce := m[fromInforceKey]
		_, holdings := m[fromHoldingsKey]
		if inforce || holdings {
			return v.decodeFromInforce(unmarshal)
		}
	}
	if ops, ok, err := opsOf(raw, v.path); ok {
		// An operator over an absent base, left for the default step.
		v.rules = nil
		v.pending = &pendingOps{key: v.path, ops: ops}
		return err
	}
	if !isRuleList(raw) {
		var x T
		var leaves []leafRead
		var err error
		if v.holdings {
			err = unmarshal(&x)
		} else {
			leaves, err = decodeBlock(unmarshal, &x)
		}
		if err != nil {
			return err
		}
		path, holdings := v.path, v.holdings
		*v = Flat(x)
		v.path, v.holdings = path, holdings
		v.rules[0].blankValue = raw == nil
		v.rules[0].setLeaves(leaves)
		return nil
	}
	var items []map[string]*deferred
	if err := unmarshal(&items); err != nil {
		return err
	}
	var errs []error
	fail := func(i int, err error) { errs = append(errs, fmt.Errorf("rule %d: %w", i+1, err)) }
	v.rules = make([]rule[T], len(items))
	var applies [][]yamlx.Op // each from_inforce rule's operators
	for i, item := range items {
		r, ops, err := v.decodeRule(item)
		if err != nil {
			fail(i, err)
		}
		if p := r.row.table(); p != nil {
			p.key = fmt.Sprintf("%s rule %d", v.path, i+1)
		}
		v.rules[i] = r
		if r.from != "" {
			applies = append(applies, ops)
		}
	}
	if len(v.rules) == 0 {
		errs = append(errs, errors.New("rule list is empty"))
	}
	if len(errs) == 0 {
		errs = append(errs, residualRules(v.rules, items)...)
	}
	for _, ops := range applies[min(1, len(applies)):] {
		if !slices.Equal(ops, applies[0]) {
			errs = append(errs, fmt.Errorf("%s: every %s rule takes the same %s (the operators a file merged over this one applies)", yamlx.ApplyKey, v.readKey(), yamlx.ApplyKey))
			break
		}
	}
	if len(applies) > 0 && len(applies[0]) > 0 {
		v.setApply(applies[0])
	}
	if i := slices.IndexFunc(v.rules, func(r rule[T]) bool { return r.row.scaled() != nil }); i >= 0 {
		v.pending = &pendingOps{key: v.path, ops: v.rules[i].row.scaled()}
	}
	return errors.Join(errs...)
}

// residualRules refuses a rule list in which a rule naming residual
// standard follows one naming standard (or the other way round) with the
// same other conditions and a class list covering it: residual standard
// is read as standard, so the later rule can never match.
func residualRules[T any](rules []rule[T], items []map[string]*deferred) []error {
	residual := make([]bool, len(rules)) // the rule names a class as residual standard
	standard := make([]bool, len(rules)) // the rule names standard as standard
	found := false
	for i, item := range items {
		d := item["uw_class"]
		if d == nil {
			continue
		}
		vals, err := decodeOneOrMany(d, "uw_class")
		if err != nil {
			continue
		}
		for _, c := range vals {
			if isResidualStandard(c) {
				residual[i], found = true, true
			} else if uc, err := ParseUWClass(c); err == nil && uc == Standard {
				standard[i] = true
			}
		}
	}
	if !found {
		return nil
	}
	var errs []error
	for j := range rules {
		for i := range j {
			if !(residual[i] && standard[j] || standard[i] && residual[j]) {
				continue
			}
			if !coversClasses(rules[i].when.classes, rules[j].when.classes) || !sameBesidesClass(rules[i].when, rules[j].when) {
				continue
			}
			names := map[bool]string{true: "residual standard", false: "standard"}
			errs = append(errs, fmt.Errorf("rule %d can never match: rule %d names the class as %s and rule %d as %s, with the same conditions otherwise; residual standard is read as standard, so rule %d takes every policy rule %d would",
				j+1, i+1, names[residual[i]], j+1, names[residual[j]], i+1, j+1))
			break
		}
	}
	return errs
}

// coversClasses reports whether every class of b is one of a's.
func coversClasses(a, b []UWClass) bool {
	for _, c := range b {
		if !slices.Contains(a, c) {
			return false
		}
	}
	return true
}

// sameBesidesClass reports whether two rules' conditions are the same
// apart from their classes.
func sameBesidesClass(a, b match) bool {
	a.classes, b.classes = nil, nil
	return reflect.DeepEqual(a, b)
}

// setApply makes the operators a from_inforce read keeps (apply, yamlx
// operators.go) the first of its conversions: each record's value goes
// through them before the loader's conversions and checks.
func (v *Varying[T]) setApply(ops []yamlx.Op) {
	v.conv = func(x float64) (T, error) {
		t, ok := any(yamlx.ApplyOps(x, ops)).(T)
		if !ok {
			return t, errors.New("takes no number from the in-force file") // from_inforce is for a number only
		}
		return t, nil
	}
}

// opsOf reads a decoded value that is an operator, or a list of them (a
// chain over an absent base): ok is false for any other value.
func opsOf(raw any, key string) (ops []yamlx.Op, ok bool, err error) {
	one := func(x any) (yamlx.Op, bool, error) {
		m, isMap := x.(map[string]any)
		if !isMap || len(m) == 0 {
			return yamlx.Op{}, false, nil
		}
		for k := range m {
			if k != yamlx.TimesKey && k != yamlx.PlusKey {
				return yamlx.Op{}, false, nil
			}
		}
		if len(m) != 1 {
			return yamlx.Op{}, true, fmt.Errorf("%s: one operator per key (times or plus); chain files to combine", key)
		}
		for k, val := range m {
			var f float64
			switch n := val.(type) {
			case float64:
				f = n
			case int64:
				f = float64(n)
			case uint64:
				f = float64(n)
			case int:
				f = float64(n)
			default:
				return yamlx.Op{}, true, fmt.Errorf("%s: %s: the operand must be one number", key, k)
			}
			return yamlx.Op{Times: k == yamlx.TimesKey, Operand: f, Text: yamlx.FormatNumber(f)}, true, nil
		}
		return yamlx.Op{}, false, nil
	}
	switch x := raw.(type) {
	case map[string]any:
		o, ok, err := one(x)
		if !ok || err != nil {
			return nil, ok, err
		}
		return []yamlx.Op{o}, true, nil
	case []any:
		if len(x) == 0 {
			return nil, false, nil
		}
		for _, it := range x {
			o, ok, err := one(it)
			if !ok || err != nil {
				return nil, err != nil, err // a list of other things
			}
			ops = append(ops, o)
		}
		return ops, true, nil
	}
	return nil, false, nil
}

// decodeApply reads a from_inforce read's apply: a list of operators.
func decodeApply(d *deferred) ([]yamlx.Op, error) {
	var raw any
	if err := d.un(&raw); err != nil {
		return nil, err
	}
	if list, isList := raw.([]any); isList && len(list) > 0 {
		if ops, ok, err := opsOf(raw, yamlx.ApplyKey); ok {
			return ops, err
		}
	}
	return nil, fmt.Errorf("%s must be a list of operators ([{times: x}, {plus: y}])", yamlx.ApplyKey)
}

// orDefault applies operators left over an absent base (pending) to the
// key's default, which a loader with one gives here: the key becomes the
// default × or + the operands, for every policy, or for those a
// sensitivity's rules leave to such a base (ruleRow.ops). A blank declared
// in words (never stops, another input's value) stands for no number and is
// left as it is. Without pending it does nothing.
func (v *Varying[T]) orDefault(def T) {
	p := v.pending
	if p == nil || p.used {
		return
	}
	x, ok := any(def).(float64)
	if !ok {
		return // a key that is not one number has no default to scale
	}
	y := yamlx.ApplyOps(x, p.ops)
	note := fmt.Sprintf("%s %s %s = %s (the default; the base does not set it)", p.key, yamlx.FormatNumber(x), yamlx.OpsText(p.ops), yamlx.FormatNumber(y))
	unscaled := false
	if b, ok := NumericBlank(p.key); ok {
		if _, number := b.Number(); !number && b.From == "" { // the blank stands for no number: left alone
			unscaled = true
			y, note = x, fmt.Sprintf("%s: %s does not change it (blank: %s)", p.key, yamlx.OpsText(p.ops), b.Value)
		}
	}
	t, _ := any(y).(T)
	if len(v.rules) > 0 {
		for i := range v.rules {
			if r := &v.rules[i]; r.row.scaled() != nil {
				r.value, r.row, r.blankValue, r.blankMeant = t, nil, false, unscaled
			}
		}
	} else {
		name, path, holdings := v.name, v.path, v.holdings
		*v = Flat(t)
		v.name, v.path, v.pending, v.holdings = name, path, p, holdings
		v.rules[0].blankMeant = unscaled
	}
	p.used = true
	p.note = note
}

// operatorState is a Varying's pending operators, for the loader's walk of
// a decoded file (unusedOperators).
func (v *Varying[T]) operatorState() *pendingOps { return v.pending }

// HasPending reports whether the key is an operator over an absent base
// still waiting for its default.
func (v Varying[T]) HasPending() bool { return v.pending != nil && !v.pending.used }

// decodeRule reads one rule: its conditions, and its value or the
// attribute it reads the value from.
func (v *Varying[T]) decodeRule(item map[string]*deferred) (rule[T], []yamlx.Op, error) {
	var errs []error
	var ops []yamlx.Op
	hasApply := false
	r := rule[T]{when: matchAll}
	keys := make([]string, 0, len(item))
	for k := range item {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	hasValue, stops := false, false
	var dflt *deferred
	// A rule's own table (TB2a): from_table, and between beside it (with
	// no from_table, between is read as it always was).
	_, tabled := item[fromTableKey]
	for _, k := range keys {
		d := item[k]
		if d == nil { // key: with nothing after it
			d = &deferred{un: func(any) error { return nil }}
		}
		if err := v.wrongSubject(k); err != nil {
			errs = append(errs, err)
			continue
		}
		if tabled && (k == fromTableKey || k == "between" || k == pastLastRowKey || k == pastLastColumnKey || k == yamlx.ApplyKey) {
			if err := v.decodeRuleTable(&r, k, d); err != nil {
				errs = append(errs, err)
			}
			continue
		}
		switch k {
		case "value":
			var err error
			var raw any
			if d.un(&raw) == nil {
				r.blankValue = raw == nil
			}
			if v.holdings {
				err = d.un(&r.value)
			} else {
				r.leaves, err = decodeBlock(d.un, &r.value)
			}
			if err != nil {
				errs = append(errs, err)
			}
			hasValue = true
		case fromInforceKey, fromHoldingsKey:
			var s string
			if err := d.un(&s); err != nil {
				errs = append(errs, err)
			}
			r.from = strings.TrimSpace(s)
		case "default":
			dflt = d
		case yamlx.FromBaseKey: // written by a link's merge only (yamlx.LeftOut)
			var raw any
			err := d.un(&raw)
			codes, ok := raw.(string)
			if err != nil || !ok {
				errs = append(errs, fmt.Errorf("%s leaves a rule to the base: it goes in a file that extends one", yamlx.FromBaseKey))
			}
			r.row = &ruleRow{stop: codes != yamlx.LeftOut, left: codes == yamlx.LeftOut, codes: codes}
			stops = true
		case yamlx.ApplyKey:
			var err error
			if ops, err = decodeApply(d); err != nil {
				errs = append(errs, err)
			}
			hasApply = true
		case "codes":
			errs = append(errs, fmt.Errorf("codes goes in the mapping form, {%s: <attribute>, codes: {...}}, not in a rule", v.readKey()))
		case "kind", "rating", "sector", "portfolio", "statement_schedule": // a holding rule's keys (wrongSubject refuses them on policies)
			vals, err := decodeOneOrMany(d, k)
			if err != nil {
				errs = append(errs, err)
				continue
			}
			if k == "kind" {
				for _, x := range vals {
					if !slices.Contains(HoldingKinds, x) {
						errs = append(errs, yamlx.ChoiceError("kind", x, HoldingKinds...))
					}
				}
			}
			if r.when.attrs == nil {
				r.when.attrs = map[string][]string{}
			}
			r.when.attrs[k] = vals
		case "sex":
			var s string
			if err := d.un(&s); err != nil {
				errs = append(errs, err)
				continue
			}
			sex, err := ParseSex(s)
			if err != nil {
				errs = append(errs, err)
			}
			r.when.sex = &sex
		case "issue_age":
			var ages []int
			if err := d.un(&ages); err != nil {
				errs = append(errs, err)
				continue
			}
			if len(ages) != 2 || ages[0] < 0 || ages[0] > ages[1] {
				errs = append(errs, errors.New("issue_age must be [min, max] with 0 <= min <= max"))
			} else {
				r.when.ageMin, r.when.ageMax = ages[0], ages[1]
			}
		case "plan", "cohort", "uw_class":
			vals, err := decodeOneOrMany(d, k)
			if err != nil {
				errs = append(errs, err)
				continue
			}
			if len(vals) == 0 {
				// Not the key left out (every policy): a rule for no policy.
				errs = append(errs, fmt.Errorf("%s: [] names no %s; leave %s out for every policy", k, k, k))
				continue
			}
			switch k {
			case "plan":
				r.when.plans = vals
			case "cohort":
				r.when.cohorts = vals
			default:
				for _, c := range vals {
					class, err := ParseUWClass(c)
					if err != nil {
						errs = append(errs, err)
					}
					r.when.classes = append(r.when.classes, class)
				}
			}
		case "smoker":
			var s string
			if err := d.un(&s); err != nil {
				errs = append(errs, err)
				continue
			}
			st, err := ParseSmokerStatus(s)
			if err != nil {
				errs = append(errs, err)
			}
			r.when.smoker = &st
		default:
			// An in-force attribute, which the run checks the line's
			// layout declares (a holdings attribute, for holdings).
			if !attributeName.MatchString(k) {
				what := "an in-force attribute"
				if v.holdings {
					what = "a holdings attribute"
				}
				errs = append(errs, fmt.Errorf("unknown key %q (%s's name is lower snake case)", k, what))
				continue
			}
			if g, ok, err := decodeRange(d, k); ok {
				if err != nil {
					errs = append(errs, err)
					continue
				}
				if v.holdings {
					errs = append(errs, fmt.Errorf("%s: a range (between, at_least, at_most) matches an in-force number attribute; holding rules match exact values", k))
					continue
				}
				if r.when.ranges == nil {
					r.when.ranges = map[string]numRange{}
				}
				r.when.ranges[k] = g
				continue
			}
			vals, err := decodeOneOrMany(d, k)
			if err != nil {
				errs = append(errs, err)
				continue
			}
			if r.when.attrs == nil {
				r.when.attrs = map[string][]string{}
			}
			r.when.attrs[k] = vals
			for _, s := range vals {
				if x, err := yamlx.ParseFinite(s); err == nil {
					if r.when.attrNums == nil {
						r.when.attrNums = map[string][]float64{}
					}
					r.when.attrNums[k] = append(r.when.attrNums[k], x)
				}
			}
		}
	}
	read := v.readKey()
	switch {
	case stops:
		if hasApply && r.row.left {
			r.row.ops, hasApply = ops, false // a scaling of the key's default (orDefault)
		}
	case tabled && (hasValue || r.from != "" || dflt != nil || hasApply):
		errs = append(errs, fmt.Errorf("give %s alone: not with value, %s or default", fromTableKey, read))
		dflt, hasApply = nil, false
	case hasValue && r.from != "":
		errs = append(errs, fmt.Errorf("give value or %s, not both", read))
	case !hasValue && r.from == "":
		r.blankValue = true
	case r.from != "":
		if err := v.takesFromInforce(); err != nil {
			errs = append(errs, err)
		} else if err := v.checkReadName(r.from); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", read, err))
		}
	}
	if dflt != nil {
		if r.from == "" {
			errs = append(errs, fmt.Errorf("default goes with %s (the value for a blank %s cell)", read, v.fileWord()))
		} else if err := dflt.un(&r.value); err != nil {
			errs = append(errs, err)
		} else {
			var raw any
			r.hasDefault = dflt.un(&raw) != nil || raw != nil
		}
	}
	if hasApply && r.from == "" {
		errs = append(errs, fmt.Errorf("%s goes with %s (the operators applied to each record's value)", yamlx.ApplyKey, read))
	}
	r.setLeaves(r.leaves)
	return r, ops, errors.Join(errs...)
}

// setLeaves gives a rule the block leaves it reads from the in-force file
// (decodeBlock), its value being the block with their defaults; nil leaves
// leave the rule as it is.
func (r *rule[T]) setLeaves(leaves []leafRead) {
	if len(leaves) == 0 {
		return
	}
	base := r.value
	r.leaves = leaves
	r.read = func(p Policy) (T, error) { return readLeaves(base, leaves, p) }
}

// takesFromInforce reports whether the assumption can read a number from
// an in-force attribute: only a number assumption can, or a value type that
// converts a number through its own check (FromNumber, convert).
func (v *Varying[T]) takesFromInforce() error {
	var zero T
	if _, ok := any(zero).(float64); ok {
		return nil
	}
	// A list by policy year reads one number per policy, for every year
	// (UI03).
	if _, ok := any(zero).([]float64); ok {
		return nil
	}
	if _, ok := any(zero).(interface{ FromNumber(float64) (T, error) }); ok {
		return nil
	}
	return fmt.Errorf("%s takes %s only for a number or a list by policy year; for text use codes (%s with codes)", v.path, v.readKey(), v.readKey())
}

// decodeFromInforce reads the mapping form: {from_inforce: a, default: d}
// (the whole assumption read from attribute a) or {from_inforce: a, codes:
// {...}, default: d} (rules on a's codes).
func (v *Varying[T]) decodeFromInforce(unmarshal func(any) error) error {
	var m map[string]*deferred
	if err := unmarshal(&m); err != nil {
		return err
	}
	read := v.readKey()
	for _, k := range []string{fromInforceKey, fromHoldingsKey} {
		if _, ok := m[k]; ok {
			if err := v.wrongSubject(k); err != nil {
				return fmt.Errorf("%s: %w", v.path, err)
			}
		}
	}
	for k := range m {
		if !slices.Contains([]string{read, "codes", "default", yamlx.ApplyKey}, k) {
			return fmt.Errorf("%s: unknown key %q with %s (the keys are %s, codes and default; to read the value for some %s only, use a rule list)", v.path, k, read, read, v.subjects())
		}
	}
	var attr string
	if d := m[read]; d != nil {
		if err := d.un(&attr); err != nil {
			return err
		}
	}
	attr = strings.TrimSpace(attr)
	codes, hasCodes := m["codes"]
	// A holding rule's codes may be a holding key's (rating, sector, ...)
	// as well as a holdings attribute's.
	if !(v.holdings && hasCodes && slices.Contains(holdingRuleKeys, attr)) {
		if err := v.checkReadName(attr); err != nil {
			return fmt.Errorf("%s: %s: %w", v.path, read, err)
		}
	}
	if !hasCodes {
		if err := v.takesFromInforce(); err != nil {
			return err
		}
		r := rule[T]{when: matchAll, from: attr}
		if d := m["default"]; d != nil {
			if err := d.un(&r.value); err != nil {
				return err
			}
			var raw any
			r.hasDefault = d.un(&raw) != nil || raw != nil
		}
		v.rules = []rule[T]{r}
		if d, ok := m[yamlx.ApplyKey]; ok && d != nil {
			ops, err := decodeApply(d)
			if err != nil {
				return fmt.Errorf("%s: %w", v.path, err)
			}
			v.setApply(ops)
		}
		return nil
	}
	if _, ok := m[yamlx.ApplyKey]; ok {
		return fmt.Errorf("%s: %s goes with %s without codes (codes' values are scaled in place)", v.path, yamlx.ApplyKey, read)
	}
	switch reflect.TypeFor[T]().Kind() {
	case reflect.String, reflect.Float64, reflect.Int, reflect.Bool:
	default:
		return &CodesFormError{Key: v.path}
	}
	var byCode map[yamlx.Code]*deferred
	if codes != nil {
		if err := codes.un(&byCode); err != nil {
			return err
		}
	}
	if len(byCode) == 0 {
		return fmt.Errorf("%s: codes is empty (give each code's value, {CODE: value, ...})", v.path)
	}
	names := make([]yamlx.Code, 0, len(byCode))
	for c := range byCode {
		names = append(names, c)
	}
	slices.Sort(names)
	var errs []error
	values := map[yamlx.Code]T{}
	v.rules = nil
	for _, c := range names {
		var x T
		if d := byCode[c]; d == nil {
			errs = append(errs, fmt.Errorf("codes.%s: no value", c))
		} else if err := d.un(&x); err != nil {
			errs = append(errs, fmt.Errorf("codes.%s: %w", c, err))
		}
		values[c] = x
		w := matchAll
		w.attrs = map[string][]string{attr: {string(c)}}
		if x, err := yamlx.ParseFinite(string(c)); err == nil {
			w.attrNums = map[string][]float64{attr: {x}} // a number attribute's code compares as a number
		}
		v.rules = append(v.rules, rule[T]{when: w, value: x})
	}
	if d := m["default"]; d != nil {
		// default names a code, or is a value.
		var code yamlx.Code
		var x T
		ok := false
		if d.un(&code) == nil {
			x, ok = values[code]
		}
		if !ok {
			if err := d.un(&x); err != nil {
				errs = append(errs, fmt.Errorf("default: %w", err))
			}
		}
		v.rules = append(v.rules, rule[T]{when: matchAll, value: x})
	} else {
		v.codesOf = attr
	}
	return errors.Join(errs...)
}

// CodesFormError is codes ({from_inforce: a, codes: {...}}) given for an
// assumption whose value is not one number or text (a table block such as
// a rider's {table, scalar}, a list): the loader maps codes only for those.
// A value of another type varies by an attribute's codes as a rule list,
// one rule per code ({a: CODE, value: ...}) and a catch-all for any other.
type CodesFormError struct {
	Key string // the assumption's path, riders[0].premium_per_1000
}

func (e *CodesFormError) Error() string {
	return e.Key + " " + CodesFormRule
}

// CodesFormRule is a CodesFormError's words after its key: what finds the
// refusal in a load's error where a decode kept its text but not its type
// (a file over a base, yamlx Node.Decode).
const CodesFormRule = "takes codes only for a value that is one number or text"

// CodesFormErrors are the code mappings in raw, a YAML file's own text
// (its extends not read, no table opened), whose codes or default are not
// one number or text (a mapping or a list): ones the loader refuses
// whatever the assumption (CodesFormError, each at its path), joined; nil
// when there are none or raw is not YAML. A code mapping to one number or
// text on an assumption that takes neither is left to the loader.
func CodesFormErrors(raw []byte) error {
	var doc any
	if yamlx.Unmarshal(raw, &doc) != nil {
		return nil
	}
	var errs []error
	var walk func(path string, x any)
	walk = func(path string, x any) {
		switch n := x.(type) {
		case map[string]any:
			if _, read := n[fromInforceKey]; read {
				if codes, ok := n["codes"]; ok && notOneValue(codes, n["default"]) {
					errs = append(errs, &CodesFormError{Key: path})
					return
				}
			}
			keys := make([]string, 0, len(n))
			for k := range n {
				keys = append(keys, k)
			}
			slices.Sort(keys)
			for _, k := range keys {
				p := k
				if path != "" {
					p = path + "." + k
				}
				if entries, ok := n[k].([]any); ok && (k == yamlx.ChangeByName || k == yamlx.ReplaceByName) {
					// Items given by name are the list's, said with their names.
					for i, e := range entries {
						item, _ := e.(map[string]any)
						walk(fmt.Sprintf("%s[%d] (%v)", path, i, item["name"]), e)
					}
					continue
				}
				walk(p, n[k])
			}
		case []any:
			for i, e := range n {
				walk(fmt.Sprintf("%s[%d]", path, i), e)
			}
		}
	}
	walk("", doc)
	return errors.Join(errs...)
}

// notOneValue is whether a code mapping's codes (a mapping of code to
// value) or its default hold a value that is a mapping or a list.
func notOneValue(codes, dflt any) bool {
	block := func(v any) bool {
		switch v.(type) {
		case map[string]any, []any:
			return true
		}
		return false
	}
	if block(dflt) {
		return true
	}
	m, ok := codes.(map[string]any)
	if !ok {
		return false
	}
	for _, v := range m {
		if block(v) {
			return true
		}
	}
	return false
}

// The keys of a range on a number attribute.
var rangeKeys = []string{"between", "at_least", "at_most"}

// decodeRange reads a rule's range on an attribute: {between: [lo, hi]},
// {at_least: x} or {at_most: x}. ok is false for a value that is not a
// mapping (one value or a list, decodeOneOrMany).
func decodeRange(d *deferred, key string) (g numRange, ok bool, err error) {
	var raw any
	if d.un(&raw) != nil {
		return g, false, nil
	}
	m, isMap := raw.(map[string]any)
	if !isMap {
		return g, false, nil
	}
	g = numRange{lo: math.Inf(-1), hi: math.Inf(1)}
	given := 0
	for k := range m {
		if !slices.Contains(rangeKeys, k) {
			return g, true, fmt.Errorf("%s: unknown key %q in a range (give one of %s)", key, k, strings.Join(rangeKeys, ", "))
		}
		given++
	}
	if given != 1 {
		return g, true, fmt.Errorf("%s: give one of %s in a range, not %d", key, strings.Join(rangeKeys, ", "), given)
	}
	switch {
	case hasKey(m, "between"):
		list, isList := m["between"].([]any)
		var lo, hi float64
		okLo, okHi := false, false
		if isList && len(list) == 2 {
			lo, okLo = yamlx.YAMLNumber(list[0])
			hi, okHi = yamlx.YAMLNumber(list[1])
		}
		if !okLo || !okHi {
			return g, true, fmt.Errorf("%s: between must be two numbers, [lowest, highest]", key)
		}
		if lo > hi {
			return g, true, fmt.Errorf("%s: between [%s, %s] has its lowest above its highest", key, yamlx.FormatNumber(lo), yamlx.FormatNumber(hi))
		}
		g.lo, g.hi = lo, hi
	case hasKey(m, "at_least"):
		x, ok := yamlx.YAMLNumber(m["at_least"])
		if !ok {
			return g, true, fmt.Errorf("%s: at_least must be a number", key)
		}
		g.lo = x
	default:
		x, ok := yamlx.YAMLNumber(m["at_most"])
		if !ok {
			return g, true, fmt.Errorf("%s: at_most must be a number", key)
		}
		g.hi = x
	}
	return g, true, nil
}

func hasKey(m map[string]any, k string) bool { _, ok := m[k]; return ok }

// decodeOneOrMany reads one value or a list of them, trimmed.
func decodeOneOrMany(d *deferred, key string) ([]string, error) {
	var o oneOrMany
	if err := d.un(&o); err != nil {
		return nil, fmt.Errorf("%s must be one value or a list of values", key)
	}
	return o, nil
}

// isRuleList reports whether a decoded YAML node is a list of mappings (rules)
// rather than a plain value or a plain list of numbers.
func isRuleList(raw any) bool {
	list, ok := raw.([]any)
	if !ok || len(list) == 0 {
		return false
	}
	first, ok := list[0].(map[string]any)
	if !ok {
		return false
	}
	// A value that is itself a list of maps (bonus declarations: {from,
	// rate}, or attained age bands: {to_age, share}) has a declaration's keys and neither a rule's value nor its
	// from_inforce.
	if _, ok := first["value"]; ok {
		return true
	}
	if _, ok := first[fromInforceKey]; ok {
		return true
	}
	if _, ok := first[fromHoldingsKey]; ok {
		return true
	}
	for _, k := range []string{"from", "rate", "rate_on_bonuses", "pct", "per_1000", "to_age", "share"} {
		if _, ok := first[k]; ok {
			return false
		}
	}
	return true
}

// oneOrMany is one value or a list of them, such as plan codes.
type oneOrMany []string

func (p *oneOrMany) UnmarshalYAML(unmarshal func(any) error) error {
	var one yamlx.Code
	if err := unmarshal(&one); err == nil {
		*p = oneOrMany{string(one)}
		return nil
	}
	var many []yamlx.Code
	if err := unmarshal(&many); err != nil {
		return errors.New("plan, uw_class and cohort must be one value or a list of values")
	}
	*p = make(oneOrMany, len(many))
	for i, code := range many {
		(*p)[i] = string(code)
	}
	return nil
}

// Named returns the assumption with its YAML key set, for error messages
// (as a loader in this package sets it); for loaders in other packages.
func (v Varying[T]) Named(name string) Varying[T] {
	v.name = name
	return v
}

// MapVarying converts each rule's value with f, keeping the rules, and names
// the result (see Named); for loaders in other packages.
func MapVarying[T, U any](v Varying[T], name string, f func(T) (U, error)) (Varying[U], error) {
	v.name = name
	return mapVarying(v, f)
}

// Attributes lists the policy attributes the rules match on, by their
// in-force field names (sex, issue_age, plan_code, uw_class, smoker,
// cohort), in that order, then the in-force attributes the rules match on
// or read a value from (from_inforce), in sorted order.
func (v Varying[T]) Attributes() []string {
	out := v.builtinNames()
	var attrs []string
	for _, u := range v.attributeUses() {
		if !slices.Contains(attrs, u.Attribute) {
			attrs = append(attrs, u.Attribute)
		}
	}
	sort.Strings(attrs)
	return append(out, attrs...)
}

// builtinNames lists the built-in characteristics the rules match on, by
// in-force field, in rule order.
func (v Varying[T]) builtinNames() []string {
	if v.holdings { // the holding keys, in their order
		var out []string
		for _, k := range holdingRuleKeys {
			if slices.ContainsFunc(v.rules, func(r rule[T]) bool { _, ok := r.when.attrs[k]; return ok }) {
				out = append(out, k)
			}
		}
		return out
	}
	var sex, age, plan, class, smoker, cohort bool
	for _, r := range v.rules {
		sex = sex || r.when.sex != nil
		age = age || r.when.ageMax >= 0
		plan = plan || len(r.when.plans) > 0
		class = class || len(r.when.classes) > 0
		smoker = smoker || r.when.smoker != nil
		cohort = cohort || len(r.when.cohorts) > 0
	}
	var out []string
	for _, a := range []struct {
		name string
		used bool
	}{{"sex", sex}, {"issue_age", age}, {"plan_code", plan}, {"uw_class", class}, {"smoker", smoker}, {"cohort", cohort}} {
		if a.used {
			out = append(out, a.name)
		}
	}
	return out
}

// builtinFields are the built-in policy characteristics a rule matches on,
// by in-force field, in rule order.
var builtinFields = []string{"sex", "issue_age", "plan_code", "uw_class", "smoker", "cohort"}

// builtinUses lists the built-in characteristics the rules match on, by
// key, in rule order: Attributes' first part.
func (v Varying[T]) builtinUses() []AttributeUse {
	var out []AttributeUse
	for _, a := range v.builtinNames() {
		out = append(out, AttributeUse{Key: v.key(), Attribute: a})
	}
	for _, r := range v.rules { // a value read from a standard table's key columns (TB5)
		for _, t := range standardTablesIn(r.value) {
			for _, u := range t.builtins() {
				if !slices.Contains(out, u) {
					out = append(out, u)
				}
			}
		}
	}
	return out
}

// attributeUses lists the in-force attributes the rules match on or read a
// value from, by key.
func (v Varying[T]) attributeUses() []AttributeUse {
	var out []AttributeUse
	add := func(u AttributeUse) {
		if !slices.Contains(out, u) {
			out = append(out, u)
		}
	}
	if v.table != nil { // one use per key column, naming its header
		for _, u := range v.table.uses() {
			add(u)
		}
	}
	for _, r := range v.rules { // a value read from a standard table (TB5): its key columns
		for _, t := range standardTablesIn(r.value) {
			for _, u := range t.uses() {
				add(u)
			}
		}
	}
	for _, r := range v.rules {
		if v.table != nil {
			break
		}
		for a := range r.when.attrs {
			if v.holdings && slices.Contains(holdingRuleKeys, a) {
				continue // a holding key: builtinNames
			}
			add(AttributeUse{Key: v.key(), Attribute: a})
		}
		for a := range r.when.ranges {
			add(AttributeUse{Key: v.key(), Attribute: a, Range: true})
		}
		if r.from != "" {
			add(AttributeUse{Key: v.key(), Attribute: r.from, FromInforce: true})
		}
		for _, l := range r.leaves {
			if l.table != nil || l.vtable != nil { // a leaf from a table: its key columns
				var uses []AttributeUse
				if l.table != nil {
					uses = l.table.attributeUses()
				} else {
					uses = l.vtable.attributeUses()
				}
				for _, u := range uses {
					add(u)
				}
				continue
			}
			add(AttributeUse{Key: v.key() + "." + l.key, Attribute: l.from, FromInforce: true})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Attribute != out[j].Attribute {
			return out[i].Attribute < out[j].Attribute
		}
		if out[i].FromInforce != out[j].FromInforce {
			return !out[i].FromInforce
		}
		if out[i].Range != out[j].Range {
			return !out[i].Range
		}
		return out[i].Key < out[j].Key
	})
	return out
}

// checkPolicy resolves the assumption for a policy when it reads an
// in-force attribute, for the error a record would give.
func (v Varying[T]) checkPolicy(p Policy) error {
	if len(v.attributeUses()) == 0 {
		return nil
	}
	if v.blankUnset {
		_, err := v.Given(p)
		return err
	}
	_, err := v.For(p)
	return err
}

// Check runs one of the shared checks (yamlx.NonNegative, yamlx.Unit,
// yamlx.Units ...) on every value the assumption takes, at key (Validate:
// also on each value read from an in-force attribute).
func Check[T any](v *Varying[T], key string, check func(string, T) error) []error {
	return v.Validate(func(x T) error { return check(key, x) })
}

// NonNegative checks a number assumption is 0 or more (Validate): "<key> =
// <x> must not be negative".
func NonNegative(v *Varying[float64], key string) []error {
	return Check(v, key, yamlx.NonNegative)
}

// InRange checks a number assumption is in [lo, hi] (Validate): "<key> =
// <x> is outside [lo, hi]".
func InRange(v *Varying[float64], key string, lo, hi float64) []error {
	return Check(v, key, func(k string, x float64) error { return yamlx.Within(k, x, lo, hi) })
}

// WholeAtLeast checks a whole-number assumption (a policy year, held as a
// float64 so it can vary by policy or be read from the in-force file) is a
// whole number of at least lo (Validate): "<key> = <x> must be a whole
// number", else yamlx.AtLeastInt's "<key> = <n> must be at least <lo>".
func WholeAtLeast(v *Varying[float64], key string, lo int) []error {
	return v.Validate(func(x float64) error {
		if x != math.Trunc(x) || math.Abs(x) > 1e9 {
			return yamlx.NotWhole(key, x, "")
		}
		return yamlx.AtLeastInt(key, int(x), lo)
	})
}

// yearFor resolves a whole-number assumption (WholeAtLeast) for a policy.
func yearFor(v Varying[float64], p Policy) (int, error) {
	x, err := v.For(p)
	return int(x), err
}

// operatorHolder is a Varying, as the walk of a decoded file finds it.
type operatorHolder interface{ operatorState() *pendingOps }

// unusedOperators walks a decoded file (a pointer to its struct) for the
// operators over an absent base: an error for each its loader gave no
// default to (NothingToApplyTo), and the run log's line for each it did,
// in the file's field order.
func unusedOperators(file any) (errs []error, notes []string) {
	seen := map[*pendingOps]bool{}
	var walk func(v reflect.Value)
	walk = func(v reflect.Value) {
		switch v.Kind() {
		case reflect.Pointer, reflect.Interface:
			if !v.IsNil() {
				walk(v.Elem())
			}
			return
		case reflect.Slice, reflect.Array:
			for i := 0; i < v.Len(); i++ {
				walk(v.Index(i))
			}
			return
		case reflect.Map:
			keys := v.MapKeys()
			sort.Slice(keys, func(i, j int) bool { return fmt.Sprint(keys[i]) < fmt.Sprint(keys[j]) })
			for _, k := range keys {
				walk(v.MapIndex(k))
			}
			return
		case reflect.Struct:
		default:
			return
		}
		addr := v
		if v.CanAddr() {
			addr = v.Addr()
		} else {
			addr = reflect.New(v.Type()) // a map's value: a copy shares its pending
			addr.Elem().Set(v)
		}
		if h, ok := addr.Interface().(operatorHolder); ok {
			if p := h.operatorState(); p != nil && !seen[p] {
				seen[p] = true
				if p.used {
					notes = append(notes, p.note)
				} else {
					errs = append(errs, yamlx.NothingToApplyTo(p.key, p.ops))
				}
			}
			return
		}
		for i := 0; i < v.NumField(); i++ {
			if v.Type().Field(i).IsExported() {
				walk(v.Field(i))
			}
		}
	}
	walk(reflect.ValueOf(file))
	return errs, notes
}
