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
	"strconv"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/goccy/go-yaml"
)

// FieldRules is one in-force field's value per policy.
type FieldRules struct {
	text bool
	num  Varying[float64]
	str  Varying[string]
}

// NewFieldRules decodes raw (a rule list, or a {from_table, columns}
// mapping, as YAML decoded it) for the in-force field, at fields.<field>
// in the file format, reading a table relative to base (the format's
// path). text: the field is text, its values as written.
func NewFieldRules(raw any, field, base string, text bool) (*FieldRules, error) {
	key := "fields." + field
	doc, err := yaml.Marshal(map[string]any{"fields": map[string]any{field: raw}})
	if err != nil {
		return nil, fmt.Errorf("%s: %w", key, err)
	}
	r := &FieldRules{text: text}
	if text {
		err = decodeFieldRules(doc, field, base, &r.str)
	} else {
		err = decodeFieldRules(doc, field, base, &r.num)
	}
	if err != nil {
		return nil, err
	}
	return r, nil
}

func decodeFieldRules[T any](doc []byte, field, base string, v *Varying[T]) error {
	key := "fields." + field
	var w struct {
		Fields map[string]Varying[T] `yaml:"fields"`
	}
	if err := yamlx.Decode(doc, &w); err != nil {
		return err
	}
	*v = w.Fields[field]
	v.name, v.path = key, key
	if v.fromTable != nil {
		v.fromTable.key = key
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
