package runner

// A sales plan's mix built from parts (mix: in place of cells:): the fields
// every policy sold shares, independent splits crossed into one cell per
// combination, and exceptions that keep only some values of a split for the
// cells matching a condition:
//
//	mix:
//	  every_policy: {premium_mode: single, pay_years: 1}
//	  splits:
//	    plan_code: {SPDA7: 0.70, SPDA5: 0.30}
//	    sex: {M: 0.55, F: 0.45}
//	    issue_age: {45-49: 0.06, 50-54: 0.10, ...}
//	  only:
//	    - when: {plan_code: SPDA5}
//	      issue_age: [60-64, 65-69]
//
// Field names are the in-force catalog's; the crossed cells are written in
// the built-in standard layout (projection.BuiltinStandardLayout) and read by
// projection.ReadCells, so each value is read by its field's parser and each
// cell is checked as a cells file's row is. An issue_age key is an age or a
// band lo-hi, issued at its middle age rounded down. A cell's weight is the
// product of its shares; each exception, in order, removes the cells
// matching when whose value of its split is not listed, and rescales the
// matching cells left to the matching cells' total before it. A cell's row
// (its id's first part, and its number in errors) is its position in the
// crossing order: splits in file order, values in file order, the last split
// varying fastest.

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/layout"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/goccy/go-yaml"
	"github.com/goccy/go-yaml/ast"
)

// planMix is the mix: block of a plan.
type planMix struct {
	EveryPolicy mixValues `yaml:"every_policy"`
	Splits      mixSplits `yaml:"splits"`
	Only        []mixOnly `yaml:"only"`
}

// mixValues are field -> value, in the order written.
type mixValues []yamlx.KV

// mixSplit is one split: its field and its values' shares, in order.
type mixSplit struct {
	Field  string
	Values []string
	Shares []float64
}

// mixSplits are the splits, in the order written.
type mixSplits []mixSplit

// mixOnly is one exception: the cells matching When keep only the Keep
// values of Field.
type mixOnly struct {
	When  mixValues
	Field string
	Keep  []string
}

// scalarText is a YAML scalar's value as text.
func scalarText(v any) (string, bool) {
	switch v := v.(type) {
	case nil:
		return "", true
	case string:
		return strings.TrimSpace(v), true
	case bool:
		return strconv.FormatBool(v), true
	case float64:
		return strconv.FormatFloat(v, 'g', -1, 64), true
	case int, int64, uint64:
		return fmt.Sprint(v), true
	}
	return "", false
}

func orderedMap(raw []byte) (yaml.MapSlice, ast.Node, error) {
	var ms yaml.MapSlice
	if err := yamlx.Decode(raw, &ms, yaml.UseOrderedMap()); err != nil {
		return nil, nil, err
	}
	// The ordered view has normalized numbers (and stringified mapping
	// keys). Keep the source too for cells whose field holds text codes.
	var source ast.Node
	if err := yamlx.Decode(raw, &source); err != nil {
		return nil, nil, err
	}
	return ms, source, nil
}

func mixSourceEntries(source ast.Node) []*ast.MappingValueNode {
	switch s := source.(type) {
	case *ast.MappingNode:
		return s.Values
	case *ast.MappingValueNode:
		return []*ast.MappingValueNode{s}
	case *ast.AnchorNode:
		return mixSourceEntries(s.Value)
	case *ast.TagNode:
		return mixSourceEntries(s.Value)
	}
	return nil
}

func mixSourceValue(source ast.Node, key string) ast.Node {
	for _, entry := range mixSourceEntries(source) {
		if entry.Key.GetToken().Value == key {
			return entry.Value
		}
	}
	return nil
}

// A mix is shorthand for cells. Use the cells catalog to distinguish an
// identifier from a number, even if they have the same written spelling.
func mixValueText(field string, v any, source ast.Node) (string, bool) {
	catalog := projection.InforceCatalog()
	if i := catalog.Field(field); i >= 0 {
		switch catalog.Fields[i].Kind {
		case layout.Text:
			if source != nil {
				var code yamlx.Code
				if err := yamlx.Decode([]byte(source.String()), &code); err == nil {
					return string(code), true
				}
			}
		case layout.Integer, layout.Number:
			// Mapping keys in a merged file are written as text. Read
			// those choices as numbers too, so a split and its exception
			// select the same numeric cells in both file forms.
			if text, ok := v.(string); ok && !strings.ContainsAny(text, " \t\r\n") {
				var value any
				if err := yamlx.Decode([]byte(text), &value); err == nil {
					switch value.(type) {
					case int, int64, uint64:
						return scalarText(value)
					}
				}
			}
		}
	}
	return scalarText(v)
}

// UnmarshalYAML reads a mapping of fields to single values.
// splitTolerance is the rounding allowed on a split's shares' sum of 1
// (the GUI's TOLERANCE.planSplits mirrors it).
const splitTolerance = 1e-9

func (m *mixValues) UnmarshalYAML(raw []byte) error {
	ms, source, err := orderedMap(raw)
	if err != nil {
		return err
	}
	return m.from(ms, source)
}

func (m *mixValues) from(ms yaml.MapSlice, source ast.Node) error {
	out := mixValues{}
	for _, it := range ms {
		k := fmt.Sprint(it.Key)
		v, ok := mixValueText(k, it.Value, mixSourceValue(source, k))
		if !ok {
			return fmt.Errorf("%s: give one value (as a cells file's column holds it)", k)
		}
		out = append(out, yamlx.KV{Key: k, Value: v})
	}
	*m = out
	return nil
}

// UnmarshalYAML reads the splits: field -> {value: share}.
func (s *mixSplits) UnmarshalYAML(raw []byte) error {
	ms, source, err := orderedMap(raw)
	if err != nil {
		return err
	}
	out := mixSplits{}
	for _, it := range ms {
		sp := mixSplit{Field: fmt.Sprint(it.Key)}
		vals, ok := it.Value.(yaml.MapSlice)
		if !ok {
			return fmt.Errorf("%s: give each value's share, {value: share, ...}", sp.Field)
		}
		choices := mixSourceEntries(mixSourceValue(source, sp.Field))
		for j, v := range vals {
			var written ast.Node
			if len(choices) == len(vals) {
				written = choices[j].Key
			}
			key, _ := mixValueText(sp.Field, v.Key, written)
			share, ok := yamlx.YAMLNumber(v.Value)
			if !ok {
				return fmt.Errorf("%s.%s: the share %v is not a number", sp.Field, key, v.Value)
			}
			sp.Values, sp.Shares = append(sp.Values, key), append(sp.Shares, share)
		}
		out = append(out, sp)
	}
	*s = out
	return nil
}

// UnmarshalYAML reads an exception: when, and one split's values to keep.
func (o *mixOnly) UnmarshalYAML(raw []byte) error {
	ms, source, err := orderedMap(raw)
	if err != nil {
		return err
	}
	var fields []string
	for _, it := range ms {
		k := fmt.Sprint(it.Key)
		if k == "when" {
			when, ok := it.Value.(yaml.MapSlice)
			if !ok {
				return errors.New("when: give the cells it applies to, {field: value, ...}")
			}
			if err := o.When.from(when, mixSourceValue(source, k)); err != nil {
				return fmt.Errorf("when.%w", err)
			}
			continue
		}
		fields = append(fields, k)
		written := mixSourceValue(source, k)
		items, ok := it.Value.([]any)
		if !ok {
			items = []any{it.Value}
		}
		for i, v := range items {
			item := written
			if seq, ok := written.(*ast.SequenceNode); ok && i < len(seq.Values) {
				item = seq.Values[i]
			}
			s, ok := mixValueText(k, v, item)
			if !ok {
				return fmt.Errorf("%s: list the values to keep", k)
			}
			o.Keep = append(o.Keep, s)
		}
		o.Field = k
	}
	if len(fields) != 1 {
		return fmt.Errorf("give when and one split whose values to keep (has %d: %s)", len(fields), strings.Join(fields, ", "))
	}
	return nil
}

// mixNotAField are the fields a mix may not set: a cell has no id, issue
// date or count, its weight is the shares', and its state is at issue.
func mixNotAField(f string) string {
	switch {
	case f == "id", f == "issue_date", f == "policy_count":
		return "the plan sets each new issue's"
	case f == "weight":
		return "a cell's weight is the product of its shares, not a field"
	case slices.Contains(projection.CellStateFields, f):
		return "it describes a policy already in force; a cell is a policy at issue"
	}
	return ""
}

var ageBand = regexp.MustCompile(`^\s*(\d+)\s*-\s*(\d+)\s*$`)

// mixAge is an issue_age key's age: an age, or a band lo-hi's middle age
// rounded down, with the band's ends.
func mixAge(key string) (age, lo, hi int, err error) {
	if m := ageBand.FindStringSubmatch(key); m != nil {
		lo, _ = strconv.Atoi(m[1])
		hi, _ = strconv.Atoi(m[2])
		if hi < lo {
			return 0, 0, 0, fmt.Errorf("band %q ends before it starts", key)
		}
		return (lo + hi) / 2, lo, hi, nil
	}
	a, err := strconv.Atoi(strings.TrimSpace(key))
	if err != nil {
		return 0, 0, 0, fmt.Errorf("%q is not an age or a band lo-hi", key)
	}
	return a, a, a, nil
}

// crossedCell is one cell of a mix: its position in the crossing order
// (1-based), each split's value index, and its weight.
type crossedCell struct {
	pos    int
	values []int
	weight float64
}

// mixCells crosses a mix into cells: the cells file it amounts to (in the
// built-in standard layout, with a weight column, the cells in crossing
// order less those the exceptions remove) and each written row's position
// in the crossing order. Errors name the key.
func (m *planMix) cells() (csvText []byte, rows []int, err error) {
	var errs []error
	fail := func(format string, a ...any) { errs = append(errs, fmt.Errorf(format, a...)) }
	known := map[string]bool{}
	for _, f := range projection.FieldNames() {
		known[f] = true
	}
	seen := map[string]bool{}
	field := func(key, f string) {
		switch {
		case mixNotAField(f) != "":
			fail("mix.%s: %s cannot be set in a mix: %s", key, f, mixNotAField(f))
		case !known[f]:
			fail("mix.%s: %s is not an in-force field", key, f)
		case seen[f]:
			fail("mix.%s: %s is set twice (each field is in every_policy or one split)", key, f)
		}
		seen[f] = true
	}
	for _, kv := range m.EveryPolicy {
		field("every_policy."+kv.Key, kv.Key)
	}
	split := map[string]int{}
	ages := map[int][]string{} // a split's index -> its issue ages as text
	n := 1
	for i, s := range m.Splits {
		key := "splits." + s.Field
		field(key, s.Field)
		split[s.Field] = i
		if len(s.Values) == 0 {
			fail("mix.%s: give at least one value", key)
		}
		sum := 0.0
		dup := map[string]bool{}
		for j, v := range s.Values {
			if s.Shares[j] < 0 {
				fail("mix.%s.%s: share %v must not be negative", key, v, s.Shares[j])
			}
			if dup[v] {
				fail("mix.%s: %s is listed twice", key, v)
			}
			dup[v] = true
			sum += s.Shares[j]
		}
		if len(s.Values) > 0 && math.Abs(sum-1) > splitTolerance {
			fail("mix.%s: the shares add up to %v, not 1", key, sum)
		}
		if s.Field == "issue_age" {
			type band struct {
				lo, hi int
				key    string
			}
			var bands []band
			for _, v := range s.Values {
				age, lo, hi, err := mixAge(v)
				if err != nil {
					fail("mix.%s: %v", key, err)
					continue
				}
				for _, b := range bands {
					if lo <= b.hi && b.lo <= hi {
						fail("mix.%s: %s overlaps %s", key, v, b.key)
					}
				}
				bands = append(bands, band{lo, hi, v})
				ages[i] = append(ages[i], strconv.Itoa(age))
			}
		}
		if n <= yamlx.MaxPlanCells {
			n *= max(len(s.Values), 1)
		}
	}
	if n > yamlx.MaxPlanCells {
		fail("%v", yamlx.OverLimit("mix.splits: the kinds of policy", fmt.Sprintf("more than %d", yamlx.MaxPlanCells), yamlx.MaxPlanCells, "split into fewer values, or give the cells as a table"))
	}
	for k, o := range m.Only {
		key := fmt.Sprintf("only[%d]", k)
		check := func(where, f string, vals []string) {
			i, ok := split[f]
			if !ok {
				fail("mix.%s.%s: %s is not one of the splits", key, where, f)
				return
			}
			for _, v := range vals {
				if !slices.Contains(m.Splits[i].Values, v) {
					fail("mix.%s.%s: %s is not one of the split's values (%s)", key, where, v, strings.Join(m.Splits[i].Values, ", "))
				}
			}
		}
		if len(o.When) == 0 {
			fail("mix.%s: give when, the cells it applies to", key)
		}
		for _, kv := range o.When {
			check("when."+kv.Key, kv.Key, []string{kv.Value})
			if kv.Key == o.Field {
				fail("mix.%s: %s is both in when and the split whose values it keeps", key, o.Field)
			}
		}
		check(o.Field, o.Field, o.Keep)
	}
	if err := errors.Join(errs...); err != nil {
		return nil, nil, err
	}

	// Cross: the first split outermost.
	cells := make([]crossedCell, 0, n)
	idx := make([]int, len(m.Splits))
	for pos := 1; pos <= n; pos++ {
		w := 1.0
		for i, j := range idx {
			w *= m.Splits[i].Shares[j]
		}
		cells = append(cells, crossedCell{pos: pos, values: slices.Clone(idx), weight: w})
		for i := len(idx) - 1; i >= 0; i-- {
			if idx[i]++; idx[i] < len(m.Splits[i].Values) {
				break
			}
			idx[i] = 0
		}
	}
	for k, o := range m.Only {
		matches := func(c crossedCell) bool {
			for _, kv := range o.When {
				i := split[kv.Key]
				if m.Splits[i].Values[c.values[i]] != kv.Value {
					return false
				}
			}
			return true
		}
		fi := split[o.Field]
		before, after := 0.0, 0.0
		matched, left := 0, 0
		kept := cells[:0:0]
		for _, c := range cells {
			if !matches(c) {
				kept = append(kept, c)
				continue
			}
			matched++
			before += c.weight
			if slices.Contains(o.Keep, m.Splits[fi].Values[c.values[fi]]) {
				left++
				after += c.weight
				kept = append(kept, c)
			}
		}
		if matched > 0 && (left == 0 || after == 0 && before > 0) {
			return nil, nil, fmt.Errorf("mix.only[%d]: it removes every policy where %s: keep at least one value of %s that has a share", k, whenText(o.When), o.Field)
		}
		for i := range kept {
			if after > 0 && matches(kept[i]) {
				kept[i].weight *= before / after
			}
		}
		cells = kept
	}

	var b bytes.Buffer
	w := csv.NewWriter(&b)
	header := []string{}
	for _, kv := range m.EveryPolicy {
		header = append(header, kv.Key)
	}
	for _, s := range m.Splits {
		header = append(header, s.Field)
	}
	header = append(header, "weight")
	_ = w.Write(header)
	for _, c := range cells {
		row := make([]string, 0, len(header))
		for _, kv := range m.EveryPolicy {
			row = append(row, kv.Value)
		}
		for i, j := range c.values {
			v := m.Splits[i].Values[j]
			if a, ok := ages[i]; ok {
				v = a[j]
			}
			row = append(row, v)
		}
		row = append(row, strconv.FormatFloat(c.weight, 'g', -1, 64))
		_ = w.Write(row)
		rows = append(rows, c.pos)
	}
	w.Flush()
	return b.Bytes(), rows, nil
}

func whenText(when mixValues) string {
	var parts []string
	for _, kv := range when {
		parts = append(parts, kv.Key+" "+kv.Value)
	}
	return strings.Join(parts, " and ")
}

var cellsLine = regexp.MustCompile(`cells line (\d+)`)

// readMix crosses a plan's mix and reads its cells as a cells file in the
// built-in standard layout is read, against the line's product and basis;
// each cell's Row, and the row numbers in errors, are its position in the
// crossing order.
func readMix(m *planMix, product string, basis *assumptions.Basis, fill cellFill) ([]projection.Cell, []string, error) {
	text, rows, err := m.cells()
	if err != nil {
		return nil, nil, err
	}
	text, notes, err := fill.fillCells(text)
	if err != nil {
		return nil, nil, err
	}
	pos := func(line int) int { // a cells file's line (the header is 1) -> its position
		if line >= 2 && line-2 < len(rows) {
			return rows[line-2]
		}
		return line
	}
	cells, err := projection.ReadCells(bytes.NewReader(text), projection.StandardLayout(), product, basis)
	if err != nil {
		msg := cellsLine.ReplaceAllStringFunc(err.Error(), func(s string) string {
			l, _ := strconv.Atoi(cellsLine.FindStringSubmatch(s)[1])
			return fmt.Sprintf("mix cell %d", pos(l))
		})
		return nil, nil, errors.New(msg)
	}
	for i := range cells {
		cells[i].Row = rows[i]
	}
	return cells, notes, nil
}
