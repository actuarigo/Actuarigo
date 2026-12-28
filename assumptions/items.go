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
	"math"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/goccy/go-yaml"
	"github.com/goccy/go-yaml/ast"
)

// ItemReads are a list item's number leaves read per policy; the zero
// value reads none. It is a file struct's field (yaml:"-"), so the tables
// it reads resolve with the file's (resolveTables).
type ItemReads struct{ leaves []leafRead }

// Any reports whether the item reads any leaf per policy.
func (r ItemReads) Any() bool { return len(r.leaves) > 0 }

// Reads reports whether the item reads the leaf at key (its dotted key in
// the item) per policy.
func (r ItemReads) Reads(key string) bool {
	for i := range r.leaves {
		if r.leaves[i].key == key {
			return true
		}
	}
	return false
}

// DecodeItem decodes a list item with un into dst (a struct type with no
// decoder of its own: the item type's plain twin), its number leaves read
// per policy as ItemReads.
func DecodeItem[T any](un func(any) error, dst *T) (ItemReads, error) {
	r, err := decodeItem(un, dst)
	if err == nil {
		var errs []error
		for i := range r.leaves {
			errs = append(errs, r.leaves[i].wholeDefault())
		}
		var n nodeOf
		if un(&n) == nil { // a fraction typed at a whole number: un skips yamlx.Decode's own check
			errs = append(errs, yamlx.WholeNumbersAt(n.n, dst))
		}
		err = errors.Join(errs...)
	}
	return r, err
}

// readBlock reads one value of a block that varies by policy from its YAML
// text, for the page's words: the value, and its number leaves read per
// policy.
func readBlock[T any](raw []byte) (T, ItemReads, error) {
	var b blockItem[T]
	err := yamlx.Decode(raw, &b)
	return b.File, b.Reads, err
}

type blockItem[T any] struct {
	File  T         `yaml:"-"`
	Reads ItemReads `yaml:"-"`
}

func (b *blockItem[T]) UnmarshalYAML(unmarshal func(any) error) error {
	var err error
	b.Reads, err = DecodeItem(unmarshal, &b.File)
	return err
}

// decodeItem is DecodeItem leaving a whole-number leaf's default that is
// not whole to the item's build to say (ItemReads.NotWhole: the secondary
// guarantee's end).
func decodeItem[T any](un func(any) error, dst *T) (ItemReads, error) {
	leaves, err := decodeLeaves(un, dst, true)
	return ItemReads{leaves}, err
}

// loadTable reads the item's leaves given as {from_table: file} (the
// file's folder at base): resolveTables finds it as it finds a Varying.
func (r *ItemReads) loadTable(base string) error {
	var errs []error
	for j := range r.leaves {
		l := &r.leaves[j]
		if err := l.loadRuleTables(base); err != nil {
			errs = append(errs, err)
		}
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

// Has reports whether the item reads the leaf at key per policy.
func (r ItemReads) Has(key string) bool {
	return slices.ContainsFunc(r.leaves, func(l leafRead) bool { return l.key == key })
}

// LeaveOut is the reads with the leaves named left out, the item's own
// blank meaning, for a policy whose read gives no value or 0 (a blank
// cell, no rule that matches, no table row): not an error. names are the
// leaves' keys, each with its words for the run log's count of such
// records (TableMisses: "To age of secondary guarantee nlg"), and meaning
// says what such a record has ("the guarantee does not cover them").
func (r ItemReads) LeaveOut(meaning string, names map[string]string) ItemReads {
	out := ItemReads{leaves: slices.Clone(r.leaves)}
	for i := range out.leaves {
		if w, ok := names[out.leaves[i].key]; ok {
			out.leaves[i].leaveOut, out.leaves[i].meaning, out.leaves[i].words = true, meaning, w
		}
	}
	return out
}

// Source is where the leaf at key is read from per policy; ok is false
// when the item does not read it per policy.
func (r ItemReads) Source(key string) (s ReadSource, ok bool) {
	i := slices.IndexFunc(r.leaves, func(l leafRead) bool { return l.key == key })
	if i < 0 {
		return ReadSource{}, false
	}
	l := r.leaves[i]
	switch {
	case l.rules:
		return l.table.Source(), true
	case l.table != nil:
		return ReadSource{Table: l.table.table.file}, true
	case l.vtable != nil:
		return ReadSource{Table: l.vtable.table.file}, true
	case l.pending != nil:
		return ReadSource{Table: l.pending.file.File}, true
	}
	return ReadSource{Column: l.from, Default: l.def, HasDefault: l.hasDefault}, true
}

// ReadSource is where a number read per policy comes from, for its words:
// an in-force attribute (Column, with Default for a blank cell when
// HasDefault), a table (Table, its file) or rules on the policy's
// characteristics (Rules, matching on Fields: in-force field and attribute
// names, as Varying.Attributes). The zero value is no read: one value.
type ReadSource struct {
	Column     string
	Default    float64
	HasDefault bool
	Table      string
	Rules      bool
	Fields     []string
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
// policy and of the reads to set from it (NewItemPolicy), so each kind of
// item keeps its own checks.
type ItemPolicy[T any] struct {
	key   string
	at    string // the key the build's own checks name the item by; "" for a leaf's key alone
	reads ItemReads
	build func(r ItemReads, p Policy) (T, error)
}

// NewItemPolicy is the per-policy build of an item at key that reads
// leaves; nil when it reads none. at is the key its build's checks name it
// by, before a leaf's own ("riders WAIVER" for riders[1]): an error is the
// leaf's when its key is exactly that (refusesLeaf).
func NewItemPolicy[T any](key, at string, reads ItemReads, build func(r ItemReads, p Policy) (T, error)) *ItemPolicy[T] {
	if !reads.Any() {
		return nil
	}
	return &ItemPolicy[T]{key: key, at: at, reads: reads, build: build}
}

// rename names the item after another block in its errors (an IUL's
// strategies and guarantees, read by the FIA and UL blocks: rekeyAll).
func (x *ItemPolicy[T]) rename(f func(string) string) {
	x.key, x.at = f(x.key), f(x.at)
	build := x.build
	x.build = func(r ItemReads, p Policy) (T, error) {
		t, err := build(r, p)
		if err != nil {
			var named *LeafError
			if errors.As(err, &named) { // names the item already (For)
				return t, &LeafError{rekey(named).Error()}
			}
			err = rekey(err)
		}
		return t, err
	}
}

// For is the item built for p.
func (x *ItemPolicy[T]) For(p Policy) (T, error) {
	t, err := x.build(x.reads, p)
	var named *LeafError
	if errors.As(err, &named) {
		return t, err // names the item, its leaf and the source already
	}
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

// GivenItem is a file item with a number in place of each read that has no
// default: stand's for the leaf's key. It is the item as a policy every
// read gives a value has it, for a check of the keys given together.
func GivenItem[F any](item F, r ItemReads, stand func(key string) float64) F {
	root := reflect.ValueOf(&item).Elem()
	for _, l := range r.leaves {
		switch {
		case l.hasDefault:
		case l.vector:
			setLeafList(root, l.path, []float64{stand(l.key)})
		default:
			setLeaf(root, l.path, stand(l.key))
		}
	}
	return item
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

// readTables are the tables the item's leaves read, but those of leaves
// left out when blank (LeaveOut): their records are counted by
// leftOutSources, once.
func (x ItemPolicy[T]) readTables() []tabled {
	return leafTables(slices.DeleteFunc(slices.Clone(x.reads.leaves), func(l leafRead) bool { return l.leaveOut }))
}

// Source is ItemReads.Source for the item's reads.
func (x *ItemPolicy[T]) Source(key string) (ReadSource, bool) {
	if x == nil {
		return ReadSource{}, false
	}
	return x.reads.Source(key)
}

// leftOutSources are the item's leaves left out when blank (LeaveOut),
// for the run log's count of the records each gives no value.
func (x ItemPolicy[T]) leftOutSources() []leftOutSource {
	var out []leftOutSource
	for _, l := range x.reads.leaves {
		if l.leaveOut {
			l := l
			out = append(out, leftOutSource{key: l.words, meaning: l.meaning, of: l.leftOut})
		}
	}
	return out
}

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

// leafFraction is a number with a fraction typed at a whole-number leaf:
// its key and its text as written.
type leafFraction struct{ key, text string }

// wholeValue is the ValueError of a fraction typed at the whole-number
// leaf key (text as typed): behind the loader's own words (yamlx.Worded),
// so a GUI save giving it is refused at its field (ACT-258).
func wholeValue(key, text string) *yamlx.ValueError {
	return &yamlx.ValueError{Key: key, Value: text, Rule: "must be a whole number"}
}

// fractionsAtWholeLeaves are the numbers with a fraction typed at a
// whole-number leaf of item type t (to_age: 92.5), which the decoder cuts
// down (92): the item's decoder callback un skips yamlx.Decode's own check,
// so the item's build says them at its key. A leaf read per policy is
// checked where its values are read (ItemReads.NotWhole).
func fractionsAtWholeLeaves(un func(any) error, t reflect.Type) []leafFraction {
	var node nodeOf
	if un(&node) != nil || node.n == nil {
		return nil
	}
	var out []leafFraction
	for _, e := range mappingEntries(node.n) {
		key := entryKey(e)
		idx := yamlFieldIndex(t, key)
		if idx == nil {
			continue
		}
		if _, integer := isNumberLeaf(t.FieldByIndex(idx).Type); !integer {
			continue
		}
		if f, ok := e.Value.(*ast.FloatNode); ok && f.Value != math.Trunc(f.Value) {
			out = append(out, leafFraction{key, strings.TrimSpace(f.GetToken().Value)})
		}
	}
	return out
}

// NotWhole is, for the whole-number leaf at key read by rules or from a
// table, the first value they give that is not a whole number, in words
// naming the source ("a Varies by… rule gives 1.5, not a whole number"),
// or for one read from the in-force file its fallback (default) that is
// not; "" when every one is whole or the leaf is not read so. A cell of
// the in-force file is checked per policy (notWholeFor).
func (r ItemReads) NotWhole(key string) string {
	i := slices.IndexFunc(r.leaves, func(l leafRead) bool { return l.key == key })
	if i < 0 {
		return ""
	}
	l := r.leaves[i]
	if l.wholeDefault() != nil { // a column's fallback
		return fmt.Sprintf("the fallback, %s, is not a whole number", yamlx.FormatNumber(l.def))
	}
	if l.table == nil {
		return ""
	}
	what := "a Varies by… rule"
	if !l.rules {
		what = "the table " + filepath.Base(l.table.table.file)
	}
	for _, x := range l.table.Values() {
		if x != math.Trunc(x) {
			return fmt.Sprintf("%s gives %s, not a whole number", what, yamlx.FormatNumber(x))
		}
	}
	return ""
}

// notWholeFor is, for the leaves at keys read from the in-force file, the
// first whose cell holds a number that is not whole for the policy: its key
// and the words naming the source ("the in-force column sg_end gives 92.5,
// not a whole number"); "" when none does. A cell that is not a number is
// the read's own error.
func (r ItemReads) notWholeFor(p Policy, keys []string) (key, words string) {
	for _, l := range r.leaves {
		if l.from == "" || l.table != nil || !slices.Contains(keys, l.key) {
			continue
		}
		s := strings.TrimSpace(p.Attrs[l.from])
		if s == "" {
			continue
		}
		x, err := yamlx.ParseFinite(s)
		if err != nil {
			continue
		}
		if x = yamlx.ApplyOps(x, l.ops); x != math.Trunc(x) {
			return l.key, fmt.Sprintf("the in-force column %s gives %s, not a whole number", l.from, yamlx.FormatNumber(x))
		}
	}
	return "", ""
}

// LeafError is an error a list item's build gives for a policy that names
// the item, the leaf and its source in full: ItemPolicy.For passes it on
// as it is.
type LeafError struct{ Msg string }

func (e *LeafError) Error() string { return e.Msg }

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

// decodeLeafRules reads a leaf given as a rule list into its Varying. A
// whole-number leaf's rules each give a whole number (or none).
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
