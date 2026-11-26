package assumptions

// Numbers inside a list item read per policy (UI03). A list item (an index
// strategy, a GLWB design, a reinsurance treaty) is a file struct whose
// number leaves may each be given as the standard source field gives a
// number:
//
//	strategies:
//	  - name: SP500_CAP
//	    floor: {from_inforce: floor_rate, default: 0}   # In-force
//	    trigger_level: {from_table: levels.csv}          # Table
//	    term_months:                                     # Varies by…
//	      - {plan: A, value: 24}
//	      - {value: 12}
//
// The item decodes through DecodeItem: the block-leaf walk
// (blockleaves.go) finds the leaves, the item decodes with each leaf's
// default in its place, and ItemReads keeps them. The loader builds the
// item as before (the basis' strategy, with the defaults). Where the item
// is resolved for a policy (FIAStrategy.forPolicy, GLWB.For, Treaty.For),
// an item with reads is built again from the file with the policy's values
// set (ItemPolicy.For): once per policy, through the item's own build and
// checks, so the engine reads the policy's item exactly as it reads the
// basis' one. An item without reads costs nothing more.

import (
	"errors"
	"fmt"

	"github.com/goccy/go-yaml"
	"github.com/goccy/go-yaml/ast"
)

// ItemReads are a list item's number leaves read per policy; the zero
// value reads none. It is a file struct's field (yaml:"-"), so the tables
// it reads resolve with the file's (resolveTables).
type ItemReads struct{ leaves []leafRead }

// Any reports whether the item reads any leaf per policy.
func (r ItemReads) Any() bool { return len(r.leaves) > 0 }

// DecodeItem decodes a list item with un into dst (a struct type with no
// decoder of its own: the item type's plain twin), its number leaves read
// per policy as ItemReads.
func DecodeItem[T any](un func(any) error, dst *T) (ItemReads, error) {
	leaves, err := decodeLeaves(un, dst, true)
	return ItemReads{leaves}, err
}

// loadTable reads the item's leaves given as {from_table: file} (the
// file's folder at base): resolveTables finds it as it finds a Varying.
func (r *ItemReads) loadTable(base string) error {
	var errs []error
	for j := range r.leaves {
		l := &r.leaves[j]
		if l.pending == nil {
			continue
		}
		var lv Varying[float64]
		lv.fromTable = l.pending
		l.pending = nil
		if err := lv.loadTable(base); err != nil {
			errs = append(errs, err)
			continue
		}
		l.table = &lv
	}
	return errors.Join(errs...)
}

// LoadTables is loadTable for a file read outside the liability loader
// (the treaty file): its tables relative to the file at base.
func (r *ItemReads) LoadTables(base string) error { return r.loadTable(base) }

// ResolveTables reads every pending from_table under x (a file struct,
// by pointer), relative to the file at base: what the liability loader
// does for its file (resolveTables), for a file read elsewhere (the
// treaty file).
func ResolveTables(x any, base string) []error { return resolveTables(x, base) }

// ItemPolicy is a built item that reads leaves per policy: For builds the
// policy's own item. The item's build is given as a function of the
// policy (NewItemPolicy), so each kind of item keeps its own checks.
type ItemPolicy[T any] struct {
	key   string
	reads ItemReads
	build func(p Policy) (T, error)
}

// NewItemPolicy is the per-policy build of an item at key that reads
// leaves; nil when it reads none.
func NewItemPolicy[T any](key string, reads ItemReads, build func(p Policy) (T, error)) *ItemPolicy[T] {
	if !reads.Any() {
		return nil
	}
	return &ItemPolicy[T]{key: key, reads: reads, build: build}
}

// For is the item built for p.
func (x *ItemPolicy[T]) For(p Policy) (T, error) {
	t, err := x.build(p)
	if err != nil {
		return t, fmt.Errorf("%s, %s: %w", x.key, leafNote(x.reads.leaves, p), err)
	}
	return t, nil
}

// ReadItem is a file item with each leaf set from p (a blank cell takes
// the leaf's default): what an item's build reads for the policy.
func ReadItem[F any](item F, r ItemReads, p Policy) (F, error) {
	return readLeaves(item, r.leaves, p)
}

// attributeUses, builtinUses and checkPolicy make an item that reads
// leaves an assumption the attribute walk (AttributeUsesOf) finds: the
// attributes its leaves read are the line's, a record's error is found
// when the line loads.
func (x ItemPolicy[T]) attributeUses() []AttributeUse {
	var out []AttributeUse
	for _, l := range x.reads.leaves {
		if l.table != nil {
			out = append(out, l.table.attributeUses()...)
			continue
		}
		out = append(out, AttributeUse{Key: x.key + "." + l.key, Attribute: l.from, FromInforce: true})
	}
	return out
}

func (x ItemPolicy[T]) readTables() []tabled { return leafTables(x.reads.leaves) }

func (x ItemPolicy[T]) builtinUses() []AttributeUse {
	var out []AttributeUse
	for _, l := range x.reads.leaves {
		if l.table != nil {
			out = append(out, l.table.builtinUses()...)
		}
	}
	return out
}

func (x ItemPolicy[T]) checkPolicy(p Policy) error {
	_, err := x.For(p)
	return err
}

// isRuleSeq reports whether n is a rule list (a sequence of mappings): a
// leaf that varies by policy characteristics (Varies by…).
func isRuleSeq(n ast.Node) bool {
	s, ok := n.(*ast.SequenceNode)
	if !ok || len(s.Values) == 0 {
		return false
	}
	for _, v := range s.Values {
		if mappingEntries(v) == nil {
			return false
		}
	}
	return true
}

// decodeLeafRules reads a leaf given as a rule list into its Varying.
func decodeLeafRules(n ast.Node, key string, integer bool) (leafRead, error) {
	var v Varying[float64]
	if err := yaml.NodeToValue(n, &v, yaml.DisallowUnknownField()); err != nil {
		return leafRead{}, fmt.Errorf("%s: %w", key, err)
	}
	v = v.Named(key)
	return leafRead{key: key, integer: integer, table: &v, rules: true}, nil
}

// pendingTables are the item's leaves given as {from_table: file} still
// unread (PendingTables).
func (r *ItemReads) pendingTables() []error { return pendingLeaves(r.leaves) }
