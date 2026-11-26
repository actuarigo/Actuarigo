package projection

// The rows a line uses (keep_records): rules on a line of the projection
// file that leave rows of its in-force file out before they are built or
// checked. The rules are the line's, not the layout's: two lines can read
// one file in one layout and use different rows.

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/internal/layout"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// The tests a keep rule can make.
const (
	KeepIn      = "in"
	KeepNotIn   = "not_in"
	KeepAbove   = "above"
	KeepAtLeast = "at_least"
	KeepBelow   = "below"
	KeepAtMost  = "at_most"
	KeepBetween = "between"
	KeepBlank   = "blank"
)

// KeepTests lists the tests, in the order the editor offers them.
var KeepTests = []string{KeepIn, KeepNotIn, KeepAbove, KeepAtLeast, KeepBelow, KeepAtMost, KeepBetween, KeepBlank}

// KeepRule is one rule of a line's keep_records: a row is kept when its
// field passes the test. Values are a value test's (in, not_in) values,
// compared exactly with the cell's text after the layout's codes ("" is a
// blank cell); LeftOut, with in only, the values seen and decided as left
// out. Number is a number test's bound (above, at_least, below, at_most),
// Low and High between's (inclusive). Blank is blank's: true keeps blank
// cells only, false non-blank ones.
type KeepRule struct {
	Field     string
	Test      string
	Values    []string
	LeftOut   []string
	Number    float64
	Low, High float64
	Blank     bool
}

// String is the rule in words, as the load report and run log give it:
// "status in ACT", "account_value above 0".
func (k KeepRule) String() string {
	switch k.Test {
	case KeepIn, KeepNotIn:
		vs := make([]string, len(k.Values))
		for i, v := range k.Values {
			vs[i] = keepValueText(v)
		}
		return fmt.Sprintf("%s %s %s", k.Field, strings.ReplaceAll(k.Test, "_", " "), strings.Join(vs, ", "))
	case KeepBetween:
		return fmt.Sprintf("%s between %s and %s", k.Field, numText(k.Low), numText(k.High))
	case KeepBlank:
		if k.Blank {
			return k.Field + " is blank"
		}
		return k.Field + " is not blank"
	}
	return fmt.Sprintf("%s %s %s", k.Field, strings.ReplaceAll(k.Test, "_", " "), numText(k.Number))
}

// KeepRulesText is the rules in words, joined by "; ".
func KeepRulesText(rules []KeepRule) string {
	out := make([]string, len(rules))
	for i, r := range rules {
		out[i] = r.String()
	}
	return strings.Join(out, "; ")
}

func keepValueText(v string) string {
	if v == "" {
		return "(blank)"
	}
	return v
}

func numText(x float64) string { return strconv.FormatFloat(x, 'g', -1, 64) }

// keepRuleFile is a keep_records rule as the projection file gives it:
// field and exactly one test.
type keepRuleFile struct {
	Field   *string   `yaml:"field"`
	In      []any     `yaml:"in"`
	NotIn   []any     `yaml:"not_in"`
	LeftOut []any     `yaml:"left_out"` // with in only: values seen and decided as left out
	Above   *float64  `yaml:"above" blank:"no bound" blankclass:"feature"`
	AtLeast *float64  `yaml:"at_least" blank:"no bound" blankclass:"feature"`
	Below   *float64  `yaml:"below" blank:"no bound" blankclass:"feature"`
	AtMost  *float64  `yaml:"at_most" blank:"no bound" blankclass:"feature"`
	Between []float64 `yaml:"between" blank:"no bound" blankclass:"feature"` // [low, high], inclusive
	Blank   *bool     `yaml:"blank"`
}

// keepValues reads a value list: scalars, as text.
func keepValues(where string, in []any) ([]string, error) {
	out := make([]string, 0, len(in))
	for _, v := range in {
		switch x := v.(type) {
		case nil:
			out = append(out, "")
		case string:
			out = append(out, x)
		case bool, int, int64, uint64, float64:
			out = append(out, fmt.Sprint(x))
		default:
			return nil, fmt.Errorf("%s: %v is not a value (give text or a number)", where, v)
		}
	}
	return out, nil
}

// parseKeepRules checks a line's keep_records and reads them; where names
// the line (lines_of_business[i]).
func parseKeepRules(where string, in []keepRuleFile) ([]KeepRule, []error) {
	var rules []KeepRule
	var errs []error
	for n, f := range in {
		at := fmt.Sprintf("%s: keep_records[%d]", where, n)
		var r KeepRule
		if f.Field == nil || strings.TrimSpace(*f.Field) == "" {
			errs = append(errs, yamlx.Missing(at+".field"))
		} else {
			r.Field = strings.TrimSpace(*f.Field)
		}
		var tests []string
		var err error
		if f.In != nil {
			tests = append(tests, KeepIn)
			if r.Values, err = keepValues(at+".in", f.In); err != nil {
				errs = append(errs, err)
			}
		}
		if f.NotIn != nil {
			tests = append(tests, KeepNotIn)
			if r.Values, err = keepValues(at+".not_in", f.NotIn); err != nil {
				errs = append(errs, err)
			}
		}
		for _, t := range []struct {
			name string
			v    *float64
		}{{KeepAbove, f.Above}, {KeepAtLeast, f.AtLeast}, {KeepBelow, f.Below}, {KeepAtMost, f.AtMost}} {
			if t.v != nil {
				tests = append(tests, t.name)
				r.Number = *t.v
			}
		}
		if f.Between != nil {
			tests = append(tests, KeepBetween)
			if len(f.Between) != 2 {
				errs = append(errs, fmt.Errorf("%s.between: give [low, high]", at))
			} else if r.Low, r.High = f.Between[0], f.Between[1]; r.Low > r.High {
				errs = append(errs, fmt.Errorf("%s.between: low %s is above high %s", at, numText(r.Low), numText(r.High)))
			}
		}
		if f.Blank != nil {
			tests = append(tests, KeepBlank)
			r.Blank = *f.Blank
		}
		switch len(tests) {
		case 0:
			errs = append(errs, fmt.Errorf("%s: give one test (%s)", at, strings.Join(KeepTests, ", ")))
		case 1:
			r.Test = tests[0]
		default:
			errs = append(errs, fmt.Errorf("%s: give one test, not %s", at, strings.Join(tests, " and ")))
		}
		if f.LeftOut != nil {
			if r.Test != KeepIn && len(tests) == 1 {
				errs = append(errs, fmt.Errorf("%s: left_out is allowed only with in", at))
			} else if r.LeftOut, err = keepValues(at+".left_out", f.LeftOut); err != nil {
				errs = append(errs, err)
			}
			for _, v := range r.LeftOut {
				if slices.Contains(r.Values, v) {
					errs = append(errs, fmt.Errorf("%s: %s is in both in and left_out", at, keepValueText(v)))
				}
			}
		}
		rules = append(rules, r)
	}
	return rules, errs
}

// ParseKeepRecords reads keep_records as a line of the projection file
// gives them (YAML, or JSON), checked as LoadSettings checks them: the
// GUI's rule editor previews the rules it builds with it.
func ParseKeepRecords(raw []byte) ([]KeepRule, error) {
	var in []keepRuleFile
	if err := yamlx.Decode(raw, &in); err != nil {
		return nil, fmt.Errorf("keep_records: %w", err)
	}
	rules, errs := parseKeepRules("line", in)
	return rules, errors.Join(errs...)
}

// keeper applies a line's keep rules to the rows of its in-force file
// (InforceReader.SetKeep): each rule's field resolved against the layout.
type keeper struct {
	line  string // the line's name, for messages
	rules []KeepRule
	// field is each rule's catalogue field number, -1 for an attribute.
	field []int
	tally *KeepTally
}

// newKeeper resolves rules against a layout: each rule's field is a
// catalogue field the layout maps, or an attribute it declares.
func newKeeper(line string, rules []KeepRule, l *InforceLayout) (*keeper, error) {
	k := &keeper{line: line, rules: rules, field: make([]int, len(rules)), tally: newKeepTally(rules, l)}
	var errs []error
	for i, r := range rules {
		switch {
		case l.Maps(r.Field):
			k.field[i] = fieldNumber(r.Field)
		case slices.Contains(l.Attributes(), r.Field):
			k.field[i] = -1
		default:
			errs = append(errs, fmt.Errorf("line %s: keep_records: field %s is not in layout %s; declare it as an attribute", line, r.Field, l.Name))
		}
	}
	return k, errors.Join(errs...)
}

// keep decides a row: kept, left out (by which rule, counted), or an error
// (an undecided value, a number test on a cell that is not a number). A
// rule whose field failed to convert keeps the row, which then fails on
// its conversion error.
func (k *keeper) keep(row *layout.Row) (bool, error) {
	for i := range k.rules {
		r := &k.rules[i]
		if row.Bad(r.Field) {
			k.tally.add(row, -1)
			return true, nil
		}
		v := k.value(row, i)
		ok, err := r.test(k.line, v)
		if err != nil {
			k.tally.add(row, -2)
			return true, err
		}
		if !ok {
			k.tally.add(row, i)
			return false, nil
		}
	}
	k.tally.add(row, -1)
	return true, nil
}

// value is a row's text of rule i's field.
func (k *keeper) value(row *layout.Row, i int) string {
	if n := k.field[i]; n >= 0 {
		return row.Fields[n]
	}
	v, _ := row.Attribute(k.rules[i].Field)
	return v
}

// test applies the rule to a cell's text.
func (r *KeepRule) test(line, v string) (bool, error) {
	switch r.Test {
	case KeepIn:
		if slices.Contains(r.Values, v) {
			return true, nil
		}
		if slices.Contains(r.LeftOut, v) {
			return false, nil
		}
		return false, layout.FieldErr(fmt.Errorf("keep_records of line %s: %s value %s is in neither in nor left_out; decide it", line, r.Field, keepValueText(v)), r.Field)
	case KeepNotIn:
		return !slices.Contains(r.Values, v), nil
	case KeepBlank:
		return (v == "") == r.Blank, nil
	}
	x, err := yamlx.ParseFinite(v)
	if err != nil {
		if v == "" {
			return false, layout.FieldErr(fmt.Errorf("keep_records of line %s: %s is blank, and the rule %q tests a number", line, r.Field, r.String()), r.Field)
		}
		return false, layout.FieldErr(fmt.Errorf("keep_records of line %s: %s %q is not a %s, and the rule %q tests a number", line, r.Field, v, yamlx.Number(err), r.String()), r.Field)
	}
	switch r.Test {
	case KeepAbove:
		return x > r.Number, nil
	case KeepAtLeast:
		return x >= r.Number, nil
	case KeepBelow:
		return x < r.Number, nil
	case KeepAtMost:
		return x <= r.Number, nil
	}
	return x >= r.Low && x <= r.High, nil // between
}

// KeepTally counts what a line's keep rules did with the rows read: the
// rows each rule left out, the rows kept and the rows a rule could not
// decide (an undecided value, a number test on a cell that is not a
// number), and the totals of the numeric fields the layout maps over every
// row read (File) and over the rows kept (Kept). The load report and the
// GUI's preview both read it.
type KeepTally struct {
	Read      int
	LeftOut   []int // by rule
	Kept      int
	Undecided int
	// Fields are the numeric fields the layout maps, in catalogue order;
	// File and KeptTotals their totals, in that order. A cell that is not
	// a number adds nothing.
	Fields     []string
	File       []float64
	KeptTotals []float64
	num        []int // Fields' numbers
}

func newKeepTally(rules []KeepRule, l *InforceLayout) *KeepTally {
	t := &KeepTally{LeftOut: make([]int, len(rules))}
	for _, f := range l.Catalogue().Fields {
		if f.Kind == layout.Number && l.Maps(f.Name) {
			t.Fields = append(t.Fields, f.Name)
			t.num = append(t.num, fieldNumber(f.Name))
		}
	}
	t.File, t.KeptTotals = make([]float64, len(t.Fields)), make([]float64, len(t.Fields))
	return t
}

// add counts a row: left out by rule i (i ≥ 0), kept (-1) or undecided
// (-2).
func (t *KeepTally) add(row *layout.Row, i int) {
	t.Read++
	switch {
	case i >= 0:
		t.LeftOut[i]++
	case i == -1:
		t.Kept++
	default:
		t.Undecided++
	}
	for k, n := range t.num {
		x, err := yamlx.ParseFinite(row.Fields[n])
		if err != nil {
			continue
		}
		t.File[k] += x
		if i == -1 {
			t.KeptTotals[k] += x
		}
	}
}

// KeepPreview reads an in-force file in a layout through a line's keep
// rules, at most max rows (0: all), and tallies them: rows read, left out
// by each rule, kept and undecided, and the numeric fields' totals, file
// vs. kept. Rows are not built or checked. truncated says the file had
// more rows than max. The GUI's rule editor shows it.
func KeepPreview(r io.Reader, l *InforceLayout, line string, rules []KeepRule, max int) (t *KeepTally, truncated bool, err error) {
	k, err := newKeeper(line, rules, l)
	if err != nil {
		return nil, false, err
	}
	lr, err := layout.NewReader(r, l.Layout)
	if err != nil {
		return nil, false, err
	}
	// Every row is passed on once tallied, so each Next reads one row
	// (rows that fail to convert aside, which Reject drops).
	more := false
	lr.Keep = func(row *layout.Row) (bool, error) {
		if max > 0 && k.tally.Read >= max {
			more = true
			return true, nil
		}
		k.keep(row)
		return true, nil
	}
	lr.Reject = func(layout.Rejection) {}
	for !more {
		if err := lr.Next(); err == io.EOF {
			break
		} else if err != nil {
			return nil, false, err
		}
	}
	return k.tally, more, nil
}
