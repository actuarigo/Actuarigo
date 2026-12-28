package assumptions

// An in-force field given by a file format in place of a column (UI03,
// the balances: face, account value, loan balance, premiums paid ...):
// rules by in-force field, the rule list a Varying takes, or a table keyed
// by in-force fields, the from_table form, each record's value read for
// its policy as any assumption's is:
//
//	fields:
//	  face: [{plan: A, value: 1000}, {value: 500}]
//	  face: {from_table: faces.csv, columns: {SEG: issue_state}}
//
// The rules are decoded and the table read by the same code as an
// assumption's (Varying, loadTable), so their keys, ranges and messages
// are the assumptions'. A text field (a death benefit option) reads its
// table's value column as text.

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/goccy/go-yaml"
)

// FieldRules is one in-force field's value per policy, or (holdings) one
// holdings field's value per holding (NewHoldingFieldRules).
type FieldRules struct {
	text, holdings bool
	num            Varying[float64]
	str            Varying[string]
}

// NewFieldRules decodes raw (a rule list, or a {from_table, columns}
// mapping, as YAML decoded it) for the in-force field, at fields.<field>
// in the file format, reading a table relative to base (the format's
// path). text: the field is text, its values as written.
func NewFieldRules(raw any, field, base string, text bool) (*FieldRules, error) {
	return newFieldRules(raw, field, base, text, false)
}

// NewHoldingFieldRules is NewFieldRules for a field of a holdings record
// (an asset class's file format): its rules and table match holdings, as
// an asset class key's do (HoldingRules: rating, sector,
// statement_schedule, kind, portfolio and the holdings attributes), and
// HoldingText reads its value.
func NewHoldingFieldRules(raw any, field, base string, text bool) (*FieldRules, error) {
	return newFieldRules(raw, field, base, text, true)
}

func newFieldRules(raw any, field, base string, text, holdings bool) (*FieldRules, error) {
	key := "fields." + field
	doc, err := yaml.Marshal(map[string]any{"fields": map[string]any{field: raw}})
	if err != nil {
		return nil, fmt.Errorf("%s: %w", key, err)
	}
	r := &FieldRules{text: text, holdings: holdings}
	if text {
		err = decodeFieldRules(doc, field, base, holdings, &r.str)
	} else {
		err = decodeFieldRules(doc, field, base, holdings, &r.num)
	}
	if err != nil {
		return nil, err
	}
	return r, nil
}

func decodeFieldRules[T any](doc []byte, field, base string, holdings bool, v *Varying[T]) error {
	key := "fields." + field
	if holdings {
		var w struct {
			Fields map[string]HoldingRules[T] `yaml:"fields"`
		}
		if err := yamlx.Decode(doc, &w); err != nil {
			return holdingRulesError(err, key)
		}
		*v = w.Fields[field].v
	} else {
		var w struct {
			Fields map[string]Varying[T] `yaml:"fields"`
		}
		if err := yamlx.Decode(doc, &w); err != nil {
			return err
		}
		*v = w.Fields[field]
	}
	v.name, v.path = key, key
	if v.fromTable != nil {
		v.fromTable.key = key
	}
	if holdings {
		// A holdings field's table may step along any holding index
		// (HoldingIndexes): each holding takes its row on the valuation
		// date (FillHolding's at).
		v.declareIndexes(HoldingIndexes)
	}
	if err := v.loadTable(base); err != nil {
		return err
	}
	if err := errors.Join(v.pendingTables()...); err != nil {
		return err
	}
	if len(v.rules) == 0 {
		return fmt.Errorf("%s: give rules or a table", key)
	}
	return nil
}

// decodePosition is the decoder's place in the YAML a holdings field's
// rules are decoded from, which NewFieldRules builds: no line of the
// user's format.
var decodePosition = regexp.MustCompile(`(?m)^(?:\S+: )?(?:line \d+, column \d+: |\[\d+:\d+\] )`)

// holdingRulesError is a holdings field's rules' decode error with the
// built YAML's place left out and the rule's value said as one: "fields.par:
// a rule's value takes a number, not "abc"".
func holdingRulesError(err error, key string) error {
	msg := decodePosition.ReplaceAllString(err.Error(), "")
	msg = regexp.MustCompile(regexp.QuoteMeta(key)+`(?:\[\d+\])?\.value `).ReplaceAllString(msg, key+": a rule's value ")
	msg = regexp.MustCompile(regexp.QuoteMeta(key)+`\[(\d+)\]`).ReplaceAllString(msg, key+": rule $1")
	return errors.New(msg)
}

// loadTable reads the rules' pending from_table (tableLoader; the walks
// cannot reach the unexported Varyings). NewFieldRules has read it.
func (r *FieldRules) loadTable(base string) error {
	return errors.Join(r.num.loadTable(base), r.str.loadTable(base))
}

// pendingTables is the rules' from_table still unread (PendingTables).
func (r *FieldRules) pendingTables() []error {
	return append(r.num.pendingTables(), r.str.pendingTables()...)
}

// Attributes are the in-force fields and attributes the rules read
// (Varying.Attributes).
func (r *FieldRules) Attributes() []string {
	if r.text {
		return r.str.Attributes()
	}
	return r.num.Attributes()
}

// Text is the policy's value in the in-force reader's text form: a
// number as the shortest decimal, a text as given. A policy no rule
// matches (no row of the table) reads blank: the field's blank meaning,
// as a blank cell (nothing is required).
func (r *FieldRules) Text(p Policy) (string, error) {
	if r.text {
		if !r.str.matchesAny(p) {
			return "", nil
		}
		return r.str.For(p)
	}
	if !r.num.matchesAny(p) {
		return "", nil
	}
	x, err := r.num.For(p)
	if err != nil {
		return "", err
	}
	return strconv.FormatFloat(x, 'g', -1, 64), nil
}

// schedule is a number field's values along a table's index for holding h
// (rules read for holdings, a table with an index column), nil for none.
func (r *FieldRules) schedule(h Holding) *IndexSchedule {
	if r.text || !r.holdings {
		return nil
	}
	return (HoldingRules[float64]{v: r.num}).Schedule(h)
}

// scheduleText is a text field's table along an index for holding h: the
// schedule over its rows' positions and their texts; nil for none.
func (r *FieldRules) scheduleText(h Holding) (*IndexSchedule, []string) {
	if !r.text || !r.holdings {
		return nil, nil
	}
	return (HoldingRules[string]{v: r.str}).ScheduleText(h)
}

// indexes are the holding indexes a field's table steps along (rules read
// for holdings), nil for none.
func (r *FieldRules) indexes() []string {
	if r.text {
		return HoldingRules[string]{v: r.str}.Indexes()
	}
	return HoldingRules[float64]{v: r.num}.Indexes()
}

// checkDates is an error for each value of a date field's rules or table
// (every row along an index too) that is not a date; a blank is the field's
// blank meaning.
func (r *FieldRules) checkDates(key string) error {
	if t := r.str.table; t != nil {
		key += ": " + t.file
	}
	var errs []error
	seen := map[string]bool{}
	check := func(v string) {
		if strings.TrimSpace(v) == "" || seen[v] {
			return
		}
		seen[v] = true
		if _, err := yamlx.ParseDate(v); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", key, err))
		}
	}
	for _, v := range r.str.Values() {
		check(v)
	}
	if t := r.str.table; t != nil {
		for _, row := range t.textRows {
			for _, v := range row {
				check(v)
			}
		}
	}
	return errors.Join(capErrors(errs)...)
}

// HoldingText is Text for a holding, on rules read for holdings
// (NewHoldingFieldRules): a holding no rule matches (no row of the table)
// reads blank, the field's blank meaning, as a blank cell.
func (r *FieldRules) HoldingText(h Holding) (string, error) {
	if r.text {
		if !(HoldingRules[string]{v: r.str}).Matches(h) {
			return "", nil
		}
		return r.str.ForHolding(h)
	}
	if !(HoldingRules[float64]{v: r.num}).Matches(h) {
		return "", nil
	}
	x, err := r.num.ForHolding(h)
	if err != nil {
		return "", err
	}
	return strconv.FormatFloat(x, 'g', -1, 64), nil
}

// DerivedSpec is one field a record file's format gives by rules or a table
// in place of a column (the format reader's derived field): Num is its
// number in the record, Field its name, Spec its rule list or
// {from_table, columns} as YAML decoded it, Text whether its value is
// text (a text or switch field: its values as written), and Date whether it
// is a date (written YYYY-MM-DD, yamlx.ParseDate; a value that is not one
// is an error where the rules are read).
type DerivedSpec struct {
	Num   int
	Field string
	Spec  any
	Text  bool
	Date  bool
}

// DerivedFields are a format's derived fields, each one's rules or table
// read once, ready to fill each record (Fill): the step the in-force
// reader and the asset readers share.
type DerivedFields struct {
	fields []derivedField
}

// NewHoldingDerivedFields is NewDerivedFields for a holdings record's
// format: each field's rules and table match holdings
// (NewHoldingFieldRules), and FillHolding fills a record. keys are the
// holding keys a record's own fields give, each with the field it is read
// from (sector: asset_class), and the holding indexes a table steps along,
// each with the date field it is measured from (years_to_maturity:
// maturity_date): a field whose rules or table read a key or an index given
// by another derived field is filled after it, so it reads the value filled,
// the one the page shows. Rules that come back to their own field, through
// any number of others, are an error.
func NewHoldingDerivedFields(specs []DerivedSpec, source string, known func(name string) bool, what string, keys map[string]string) (*DerivedFields, error) {
	if len(specs) == 0 {
		return nil, nil
	}
	d, errs := buildDerivedFields(specs, source, known, what, true)
	// The fields that read are put in order even when others did not, so
	// every broken field is told at once.
	if err := d.order(keys); err != nil {
		errs = append(errs, err)
	}
	if len(errs) > 0 {
		for i, err := range errs { // each error names the format, so each line reads alone
			errs[i] = fmt.Errorf("%s: %w", source, err)
		}
		return nil, errors.Join(errs...)
	}
	return d, nil
}

// order puts the fields in the order they are filled: each after the
// derived fields whose values its rules or table read (keys: rule key or
// holding index -> field).
func (d *DerivedFields) order(keys map[string]string) error {
	at := map[string]int{}
	for i, f := range d.fields {
		at[f.name] = i
	}
	needs := func(f derivedField) []int {
		var out []int
		for _, a := range append(f.rules.Attributes(), f.rules.indexes()...) {
			if j, ok := at[keys[a]]; ok && keys[a] != "" {
				out = append(out, j)
			}
		}
		return out
	}
	const (
		unseen = iota
		visiting
		done
	)
	state := make([]int, len(d.fields))
	var sorted []derivedField
	var visit func(i int, path []string) error
	visit = func(i int, path []string) error {
		f := d.fields[i]
		switch state[i] {
		case done:
			return nil
		case visiting:
			cyc := path[slices.Index(path, f.name):]
			return fmt.Errorf("fields.%s: its rules read %s, which is given by rules or a table that read %s back (%s): give one of them from a column or a value",
				cyc[0], cyc[1], cyc[0], strings.Join(cyc, " → "))
		}
		state[i] = visiting
		for _, j := range needs(f) {
			if j == i {
				return fmt.Errorf("fields.%s: its rules read %s itself", f.name, f.name)
			}
			if err := visit(j, append(slices.Clone(path), d.fields[j].name)); err != nil {
				return err
			}
		}
		state[i] = done
		sorted = append(sorted, f)
		return nil
	}
	for i, f := range d.fields {
		if err := visit(i, []string{f.name}); err != nil {
			return err
		}
	}
	d.fields = sorted
	return nil
}

// derivedField is one derived field: its number, name and rules.
type derivedField struct {
	num   int
	name  string
	rules *FieldRules
	date  bool
}

// text is a value read for the field as the reader holds it: a date as
// YYYY-MM-DD, as a column's is (checkDates has read it), any other as given.
func (f derivedField) text(v string) string {
	if f.date {
		if t, err := yamlx.ParseDate(v); err == nil {
			return t.Format(yamlx.DateLayout)
		}
	}
	return v
}

// NewDerivedFields reads specs' rules and tables (a table relative to
// source, the format's file). known reports whether a name a rule reads is
// a field or attribute of the record; what names those in the message for
// one that is not. A field whose rules read itself is an error. Nil for no
// specs.
func NewDerivedFields(specs []DerivedSpec, source string, known func(name string) bool, what string) (*DerivedFields, error) {
	return newDerivedFields(specs, source, known, what, false)
}

func newDerivedFields(specs []DerivedSpec, source string, known func(name string) bool, what string, holdings bool) (*DerivedFields, error) {
	if len(specs) == 0 {
		return nil, nil
	}
	out, errs := buildDerivedFields(specs, source, known, what, holdings)
	if len(errs) > 0 {
		return nil, fmt.Errorf("%s: %w", source, errors.Join(errs...))
	}
	return out, nil
}

// buildDerivedFields reads each spec's rules or table: the fields that
// read, and an error for each problem found (a field that does not read is
// left out).
func buildDerivedFields(specs []DerivedSpec, source string, known func(name string) bool, what string, holdings bool) (*DerivedFields, []error) {
	out := &DerivedFields{}
	var errs []error
	for _, d := range specs {
		r, err := newFieldRules(d.Spec, d.Field, source, d.Text || d.Date, holdings)
		if err == nil && d.Date {
			err = r.checkDates("fields." + d.Field)
		}
		if err != nil {
			errs = append(errs, err)
			continue
		}
		bad := false
		for _, a := range r.Attributes() {
			if a == d.Field {
				errs, bad = append(errs, fmt.Errorf("fields.%s: its rules read %s itself", d.Field, a)), true
			} else if !known(a) {
				errs, bad = append(errs, fmt.Errorf("fields.%s: its rules read %s, which is not %s", d.Field, a, what)), true
			}
		}
		if !bad || !holdings {
			out.fields = append(out.fields, derivedField{d.Num, d.Field, r, d.Date})
		}
	}
	return out, errs
}

// Fill sets each derived field of rec, by its number, to its value for the
// policy p (FieldRules.Text). A field the policy does not resolve is an
// error, returned with that field's name.
func (d *DerivedFields) Fill(rec []string, p Policy) (field string, err error) {
	for _, f := range d.fields {
		v, err := f.rules.Text(p)
		if err != nil {
			return f.name, err
		}
		rec[f.num] = f.text(v)
	}
	return "", nil
}

// FillHolding is Fill for a holding (NewHoldingDerivedFields): each derived
// field of rec set to its value for h, in the order NewHoldingDerivedFields
// put them, set called after each (the field and its value) to give h the
// value where it is one of h's keys, before the next field is read. at,
// when not nil, reads a number field's table along an index for the
// holding (its schedule, HoldingRules.Schedule): its value, ok false to
// keep the table's first row.
func (d *DerivedFields) FillHolding(rec []string, h Holding, set func(h *Holding, field, value string), at func(*IndexSchedule) (float64, bool)) (field string, err error) {
	for _, f := range d.fields {
		v, err := f.rules.HoldingText(h)
		if err != nil {
			return f.name, err
		}
		if s := f.rules.schedule(h); s != nil && at != nil {
			if x, ok := at(s); ok {
				v = strconv.FormatFloat(x, 'g', -1, 64)
			}
		}
		if s, texts := f.rules.scheduleText(h); s != nil && at != nil {
			if x, ok := at(s); ok && int(x) >= 0 && int(x) < len(texts) {
				v = texts[int(x)] // the row the index places the holding on
			}
		}
		v = f.text(v)
		rec[f.num] = v
		if set != nil {
			set(&h, f.name, v)
		}
	}
	return "", nil
}
