package assumptions

import (
	"fmt"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// block collects a YAML block's load errors under its key: each loader
// builds one (b := &block{key: key}), reads its keys through the helpers
// below, in the order it reports them, and joins b.errs as it reports them.
type block struct {
	key  string
	errs []error
}

// addf adds an error whose text starts with the block's key and a dot:
// format follows the dot.
func (b *block) addf(format string, a ...any) {
	if b.key == "" {
		b.errs = append(b.errs, fmt.Errorf(format, a...))
		return
	}
	b.errs = append(b.errs, fmt.Errorf("%s."+format, append([]any{b.key}, a...)...))
}

// errorf adds an error whose text starts with the block's key and a colon:
// format follows ": ".
func (b *block) errorf(format string, a ...any) {
	b.errs = append(b.errs, fmt.Errorf("%s: "+format, append([]any{b.key}, a...)...))
}

// add adds the errors that are not nil.
func (b *block) add(errs ...error) {
	for _, err := range errs {
		if err != nil {
			b.errs = append(b.errs, err)
		}
	}
}

// at is the full key of name in the block (name itself at the file's top
// level, whose block has no key).
func (b *block) at(name string) string {
	if b.key == "" {
		return name
	}
	return b.key + "." + name
}

// orNone reads an assumption whose blank (the key left out) loads as its
// none value: none for every policy, named key.name, else the file's value
// named key.name, with any operator over an absent base applied to none.
// No input is required (the project rules, "Nothing is required, nothing nags"):
// each key's blank meaning is the none value its loader passes here.
func orNone[T any](b *block, p *Varying[T], name string, none T) Varying[T] {
	return optional(b, p, name, none).Named(b.at(name))
}

// given reads an optional assumption without a default: the zero Varying
// when the file leaves it out, else the file's value named key.name.
func given[T any](b *block, p *Varying[T], name string) Varying[T] {
	if p == nil {
		return Varying[T]{}
	}
	p.name = b.at(name)
	if d, ok := NumericBlank(b.at(name)); ok && d.Class == yamlx.Multiplicative {
		if _, constant := d.Number(); constant {
			var zero T
			p.blankDefault(declaredNumericDefault(b.at(name), zero))
		}
	}
	return *p
}

// optional reads an optional assumption: def for every policy when the file
// leaves it out, else the file's value named key.name, with any operator
// over an absent base applied to def (orDefault).
func optional[T any](b *block, p *Varying[T], name string, def T) Varying[T] {
	def = declaredNumericDefault(b.at(name), def)
	if p == nil {
		return Flat(def)
	}
	p.name = b.at(name)
	p.blankDefault(def)
	p.orDefault(def)
	p.setBlank(def)
	return *p
}

// val is the file's value, or def when it leaves the key out.
func val[T any](p *T, def T) T {
	if p == nil {
		return def
	}
	return *p
}

// checked is the file's value (the zero T when it leaves the key out), with
// check's error at key.name added.
func checked[T any](b *block, p *T, name string, check func(string, T) error) T {
	var zero T
	if p == nil {
		return zero
	}
	b.add(check(b.at(name), *p))
	return *p
}

// choice reads an optional enum key at key.name (optionalChoice), adding
// its error: def when absent or not allowed.
func choice[T ~string](b *block, p *string, name string, def T, allowed ...T) T {
	v, err := optionalChoice(p, b.at(name), def, allowed...)
	b.add(err)
	return v
}

// optionalChoice reads an optional enum key through yamlx.Choice, typed: def
// when absent or not allowed (with Choice's error).
func optionalChoice[T ~string](p *string, name string, def T, allowed ...T) (T, error) {
	if p == nil {
		return def, nil
	}
	names := make([]string, len(allowed))
	for i, a := range allowed {
		names[i] = string(a)
	}
	v, err := yamlx.Choice(name, *p, names...)
	if err != nil {
		return def, err
	}
	return T(v), nil
}

// cached memoises load by resolved path: the returned func trims the path,
// resolves it against base (TablePath: a flat rate is kept as written) and
// loads each file once, however
// many rules name it. A file that failed is reported once, for the first
// rule that names it: the rules after it get what the load returned.
func cached[T any](base string, load func(string) (T, error)) func(string) (T, error) {
	seen := map[string]T{}
	return func(p string) (T, error) {
		p = TablePath(base, strings.TrimSpace(p))
		if t, ok := seen[p]; ok {
			return t, nil
		}
		t, err := load(p)
		seen[p] = t
		return t, err
	}
}

// blankNone is load with a blank path (a table key the assumption manager
// writes for one not used) loading as none, T's zero, without an error.
func blankNone[T any](load func(string) (T, error)) func(string) (T, error) {
	return func(p string) (T, error) {
		if strings.TrimSpace(p) == "" {
			var zero T
			return zero, nil
		}
		return load(p)
	}
}

// blankAs is load with a blank path (a table key the assumption manager
// writes blank) read as none() (a table of none: no charge, no cost).
func blankAs[T any](load func(string) (T, error), none func() T) func(string) (T, error) {
	return func(p string) (T, error) {
		if strings.TrimSpace(p) == "" {
			return none(), nil
		}
		return load(p)
	}
}
