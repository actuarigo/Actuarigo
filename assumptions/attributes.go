package assumptions

// In-force attributes: the columns a line's layout declares (attributes:),
// which rules can match on and from_inforce can read a number from (see
// Varying). The assumption file loads without knowing the layout, so the
// run checks, line by line, that the layout declares every attribute the
// line's basis and treaties use (AttributeUses).

import (
	"errors"
	"reflect"
	"slices"
	"sort"
	"strings"
)

// AttributeUse is one assumption's use of an in-force attribute: a rule
// matching on it (on a range: Range), or (FromInforce) a value read from
// it.
type AttributeUse struct {
	Key         string // the assumption's YAML key
	Attribute   string
	FromInforce bool
	// Range is a rule matching on a range (between, at_least, at_most),
	// which needs the layout to declare the attribute kind: number.
	Range bool
	// Table and Column are the rate table file and the header of the key
	// column the use comes from (ratetable.go); "" for a rule.
	Table, Column string
}

// attributed is a Varying, as the walk sees it.
type attributed interface {
	attributeUses() []AttributeUse
	builtinUses() []AttributeUse
	checkPolicy(Policy) error
}

// Attributes is what a set of assumptions (a basis, a treaties file) reads
// from the in-force attributes.
type Attributes struct {
	// Uses are every assumption's uses, in the order found.
	Uses []AttributeUse
	// Builtins are every assumption's rules on the built-in policy
	// characteristics, by in-force field (sex, issue_age, plan_code,
	// uw_class, smoker, cohort), in the order found: a layout that does
	// not map one leaves it blank, and rules naming it never match.
	Builtins []AttributeUse
	checks   []attributed
	// tables are the assumptions built from rate tables (TableMisses).
	tables []tabled
	// leftOut are the list items' leaves left out when blank
	// (ItemReads.LeaveOut), counted by TableMisses.
	leftOut []leftOutSource
}

// AttributeUsesOf walks x (a basis, a treaty, any struct holding Varying
// values in exported fields, through pointers, slices and maps) for the
// in-force attributes its assumptions use.
func AttributeUsesOf(x any) Attributes {
	var out Attributes
	walkAssumptions(x, func(h stdHolder) {
		for _, t := range h.standardTables() {
			out.Builtins = append(out.Builtins, t.builtins()...)
			out.tables = append(out.tables, t)
			if uses := t.uses(); len(uses) > 0 {
				out.Uses = append(out.Uses, uses...)
			}
		}
	}, func(a attributed) {
		out.Builtins = append(out.Builtins, a.builtinUses()...)
		if t, ok := a.(tableHolder); ok {
			out.tables = append(out.tables, t.readTables()...)
		}
		if l, ok := a.(leftOutHolder); ok {
			out.leftOut = append(out.leftOut, l.leftOutSources()...)
		}
		if uses := a.attributeUses(); len(uses) > 0 {
			out.Uses = append(out.Uses, uses...)
			out.checks = append(out.checks, a)
		}
	})
	return out
}

// walkAssumptions calls table with each input read from a standard table
// under x and found with each assumption, in AttributeUsesOf's order.
func walkAssumptions(x any, table func(stdHolder), found func(attributed)) {
	seen := map[uintptr]bool{}
	attr, std := reflect.TypeFor[attributed](), reflect.TypeFor[stdHolder]()
	var walk func(v reflect.Value)
	walk = func(v reflect.Value) {
		if !v.IsValid() {
			return
		}
		// (The type is asked first: boxing every struct to ask would
		// allocate a copy of each.)
		if v.CanInterface() && !(v.Kind() == reflect.Pointer && v.IsNil()) && (v.Kind() == reflect.Interface || v.Type().Implements(std)) {
			if h, ok := v.Interface().(stdHolder); ok { // an input's own type read from a standard table (TB5)
				table(h)
				return
			}
		}
		if v.Kind() != reflect.Pointer && v.Type().Implements(attr) && v.CanInterface() {
			found(v.Interface().(attributed))
			return
		}
		switch v.Kind() {
		case reflect.Pointer:
			if v.IsNil() || seen[v.Pointer()] {
				return
			}
			seen[v.Pointer()] = true
			walk(v.Elem())
		case reflect.Interface:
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
				return // numbers (a table's rates): nothing to find
			}
			for i := range v.Len() {
				walk(v.Index(i))
			}
		case reflect.Map:
			keys := v.MapKeys()
			sort.Slice(keys, func(i, j int) bool { return keys[i].String() < keys[j].String() })
			for _, k := range keys {
				walk(v.MapIndex(k))
			}
		}
	}
	walk(reflect.ValueOf(x))
}

// Names lists the attributes used, sorted.
func (a Attributes) Names() []string {
	var out []string
	for _, u := range a.Uses {
		if !slices.Contains(out, u.Attribute) {
			out = append(out, u.Attribute)
		}
	}
	sort.Strings(out)
	return out
}

// Ranges lists the uses that match an attribute on a range.
func (a Attributes) Ranges() []AttributeUse {
	var out []AttributeUse
	for _, u := range a.Uses {
		if u.Range {
			out = append(out, u)
		}
	}
	return out
}

// FromInforce lists the uses that read a value from an attribute.
func (a Attributes) FromInforce() []AttributeUse {
	var out []AttributeUse
	for _, u := range a.Uses {
		if u.FromInforce {
			out = append(out, u)
		}
	}
	return out
}

// Join is the attributes of a and b together.
func (a Attributes) Join(b Attributes) Attributes {
	return Attributes{Uses: append(slices.Clone(a.Uses), b.Uses...), Builtins: append(slices.Clone(a.Builtins), b.Builtins...), checks: append(slices.Clone(a.checks), b.checks...), tables: append(slices.Clone(a.tables), b.tables...), leftOut: append(slices.Clone(a.leftOut), b.leftOut...)}
}

// Check resolves, for a policy, every assumption that uses an attribute:
// the errors a record would give when projected (a blank or unparseable
// value, a value failing the loader's check, a code without a rule), so
// that the in-force reader can report them as the record's.
func (a Attributes) Check(p Policy) error {
	_, err := a.CheckNamed(p)
	return err
}

// CheckNamed is Check, with the attributes the failing assumptions use,
// sorted (for the in-force reader to name the fields a rejection is about).
func (a Attributes) CheckNamed(p Policy) ([]string, error) {
	var msgs, names []string
	for _, c := range a.checks {
		if err := c.checkPolicy(p); err != nil {
			msgs = append(msgs, err.Error())
			for _, u := range c.attributeUses() {
				if !slices.Contains(names, u.Attribute) {
					names = append(names, u.Attribute)
				}
			}
		}
	}
	if len(msgs) == 0 {
		return nil, nil
	}
	sort.Strings(names)
	return names, errors.New(strings.Join(msgs, "; "))
}

// Attributes lists the in-force attributes the basis uses, sorted.
func (b *Basis) Attributes() []string { return AttributeUsesOf(b).Names() }

// BuiltinNames lists the built-in characteristics the rules name, by
// in-force field, in rule order (sex, issue_age, plan_code, uw_class,
// smoker, cohort).
func (a Attributes) BuiltinNames() []string {
	var out []string
	for _, f := range builtinFields {
		if slices.ContainsFunc(a.Builtins, func(u AttributeUse) bool { return u.Attribute == f }) {
			out = append(out, f)
		}
	}
	return out
}

// BuiltinKeys lists the assumption keys whose rules name the built-in
// characteristic field, in the order found, each once.
func (a Attributes) BuiltinKeys(field string) []string {
	var out []string
	for _, u := range a.Builtins {
		if u.Attribute == field && !slices.Contains(out, u.Key) {
			out = append(out, u.Key)
		}
	}
	return out
}
